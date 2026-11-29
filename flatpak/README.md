# Jasette on Flathub

Everything needed to build Jasette as a Flatpak (`net.jasette.Jasette`) and to submit
it to Flathub.

| File | What it is |
| --- | --- |
| `net.jasette.Jasette.yml` | The Flatpak manifest (the file Flathub builds). |
| `net.jasette.Jasette.metainfo.xml` | AppStream metadata (store page: description, screenshots, releases). |
| `cargo-sources.json` | Generated: every crate in Jasette's `Cargo.lock`, for an offline build. |
| `libsignal-cargo-sources.json` | Generated: every crate in libsignal's `Cargo.lock` (Signal bridge). |
| `go/<bridge>/sources.json`, `go/<bridge>/modules.txt` | Generated: each Go bridge's modules (proxy.golang.org zips) and its `vendor/modules.txt`. |
| `generer-sources.sh` | Regenerates all the generated files above. |
| `construire-local.sh` | Builds, installs and lints locally from the working tree, like Flathub. |

The desktop file is not duplicated: the manifest installs `paquets/jasette.desktop`
as `net.jasette.Jasette.desktop` and sets `Icon=` and `StartupWMClass=` to the app id.

## How the Flatpak is put together

Runtime: **org.gnome.Platform 51** (on freedesktop 26.08). The GNOME runtime is
needed for the login windows (`connexion/*.py`: Python + PyGObject + GTK 4 +
WebKitGTK 6.0), and it also ships every command-line tool Jasette calls:
`ffmpeg` (voice-message waveforms), `ffplay` (voice-message playback),
`pw-record` (voice-message recording), `notify-send` (notifications) and
`xdg-open` (portal-backed). SDK extensions: `rust-stable`, `golang`, and
`llvm22` (libclang for BoringSSL's bindgen, inside libsignal).

Modules, in order:

1. `protobuf` (v29.3): only `protoc`, needed to build libsignal. Removed from the final app.
2. `libsignal-ffi`: libsignal at the tag mautrix-signal requires, built as a static
   library. Removed from the final app (linked into `jasette-signal`).
3. `jasette-ponts`: the eleven Go bridges, built with `-mod=vendor`, into `/app/lib/jasette/`.
4. `jasette`: the desktop app, the login scripts, the desktop file, icons, metainfo.

Layout: like the `.deb`, everything lives in `/app/lib/jasette/` (Jasette looks for
its bridges and login scripts next to its executable), with `/app/bin/jasette` a
symlink. `jasette-serveur` is **not** included: the desktop app works on its own,
and the server is a headless, always-on systemd user service that cannot be
installed from inside a sandbox; people who want one use the `.deb`/`.tar.gz` on
the machine that hosts it, and the Flatpak connects to it as a client.

### Sandbox permissions (`finish-args`)

| Permission | Why |
| --- | --- |
| `--share=network` | Talks to the messaging services (and an optional Jasette server). |
| `--socket=wayland`, `--socket=fallback-x11`, `--share=ipc` | GPUI window; X11 only when there is no Wayland. |
| `--device=dri` | GPUI renders with Vulkan. |
| `--socket=pulseaudio` | Conversation sounds and voice-message playback. |
| `--filesystem=xdg-run/pipewire-0:ro` | Voice-message recording with `pw-record` (needs the PipeWire socket; read-only bind is enough to connect). |
| `--talk-name=org.freedesktop.Notifications` | New-message notifications with an « Open » action (`notify-send -A`); the portal has no equivalent used by Jasette today. |
| `--talk-name=org.mpris.MediaPlayer2.spotify` | Opt-in « Share what I'm listening to »: reads Spotify's MPRIS metadata. |

No home or download folder access: attachments are picked with the file chooser
portal (GPUI uses `org.freedesktop.portal.FileChooser`), files and links are opened
with `xdg-open` (OpenURI portal). Data lives in `~/.var/app/net.jasette.Jasette/`.

### Behaviour differences inside the Flatpak

- The in-app updater is off (Flathub forbids self-updates): `src/maj.rs` detects
  Flatpak (`FLATPAK_ID` or `/.flatpak-info`), never checks, downloads or installs,
  and Settings > About shows « Mises à jour par Flathub. » / "Updates come from Flathub."
- The window's app id (Wayland `app_id`, X11 `WM_CLASS`) and the notifications'
  `desktop-entry` hint are `net.jasette.Jasette` (the value of `FLATPAK_ID`), so the
  shell matches the window to the right icon. Outside Flatpak they stay `jasette`.
- Known limitations (follow-ups, not blockers): « Start with the computer » writes an
  autostart file inside the sandbox, which no session reads (should use the Background
  portal); « Be a Jasette server » reports that `jasette-serveur` is missing.

## Regenerating the sources

Run after **any** change to `Cargo.lock`, a bridge's `go.mod`/`go.sum`, or when
mautrix-signal moves to another libsignal version:

```sh
flatpak/generer-sources.sh
```

It fetches the tools into `.cache/` (flatpak-builder-tools' `flatpak-cargo-generator`,
`github.com/dennwc/flatpak-go-mod`, a Python venv), rewrites every generated file,
and prints the libsignal tag and commit: if they changed, update the `libsignal-ffi`
module's `tag:` and `commit:` in the manifest.

## Building and testing locally

```sh
flatpak/construire-local.sh          # build (offline), install, lint
flatpak/construire-local.sh --lint   # lint only
FLATPAK_USER_DIR="$PWD/.cache/flatpak-user" flatpak run --user net.jasette.Jasette
```

The script copies the manifest to `.cache/flatpak-test/`, replacing the two
`jasette` git sources by the working tree (so uncommitted changes are built), and
keeps everything (runtimes, SDK, build state, repo, test install) under `.cache/`.
The build steps run without network access, like on Flathub, and the screenshots
are mirrored with `--mirror-screenshots-url=https://dl.flathub.org/media/
--compose-url-policy=full` like Flathub's builders do (without these two options,
`flatpak-builder-lint repo` reports `appstream-external-screenshot-url`, which is
expected for a plain local build). The first build takes
a while: libsignal and BoringSSL are big.

The test install uses its own data folder `~/.var/app/net.jasette.Jasette/`; delete
it after testing if you signed in to nothing you want to keep.

Lint by hand (the linter Flathub runs):

```sh
export FLATPAK_USER_DIR="$PWD/.cache/flatpak-user"
flatpak run --user --command=flatpak-builder-lint org.flatpak.Builder manifest flatpak/net.jasette.Jasette.yml
flatpak run --user --command=flatpak-builder-lint org.flatpak.Builder repo .cache/flatpak-repo
```

## Every release

1. Bump `version` in `Cargo.toml`, commit and push to `main`.
2. Add a `<release version="…" date="…">` at the top of `<releases>` in the metainfo.
3. In the manifest, set **both** `commit:` lines of the `jasette` git sources (modules
   `jasette-ponts` and `jasette`) to the new commit of `main`
   (`git rev-parse origin/main`). Optionally add `tag:` if you tag releases.
4. If `Cargo.lock`, a `go.mod`, or the libsignal version changed: `flatpak/generer-sources.sh`.
5. `flatpak/construire-local.sh`, then commit the `flatpak/` changes.
6. Copy the manifest and the generated files to the Flathub app repository
   (`flathub/net.jasette.Jasette`, see below) and open a pull request there; the
   Flathub bot builds it, and merging publishes the update.

The metainfo and the desktop file are read from the Jasette commit, so they must be
in the commit the manifest points to.

## Submitting to Flathub (one time)

Prerequisites: a GitHub account, and the Flatpak changes (`flatpak/` and the
`src/maj.rs` / `src/main.rs` Flatpak changes) committed and pushed to `main`, with
the manifest's two `commit:` lines set to that commit.

1. Read the requirements: <https://docs.flathub.org/docs/for-app-authors/requirements>
   and <https://docs.flathub.org/docs/for-app-authors/submission>.
2. Fork <https://github.com/flathub/flathub> **with all branches** (uncheck "Copy the
   master branch only").
3. Clone the `new-pr` branch and branch off it:
   ```sh
   git clone --branch=new-pr git@github.com:<you>/flathub.git
   cd flathub
   git checkout -b net.jasette.Jasette
   ```
4. Copy in, at the repository root: `net.jasette.Jasette.yml`, `cargo-sources.json`,
   `libsignal-cargo-sources.json` and the `go/` folder (the manifest's relative paths
   must still resolve). Do not copy the metainfo: it comes from the Jasette commit.
5. Commit, push, and open a pull request **against the `new-pr` base branch**, titled
   `Add net.jasette.Jasette`. Fill in the checklist of the PR template.
6. Reviewers comment on the PR; a test build is started by commenting `bot, build`.
   Answer their questions (see "Likely review questions" below).
7. Once merged, Flathub creates `github.com/flathub/net.jasette.Jasette` and invites
   you as maintainer (accept the invitation, enable 2FA on GitHub). Future updates
   are pull requests to that repository.
8. Verify the app so it gets the "verified" badge: log in at
   <https://flathub.org/> (same GitHub account), open the developer portal, choose
   the app, *Verification*, and pick the website `jasette.net`. Flathub shows a token:
   publish it as the plain-text file
   `https://jasette.net/.well-known/org.flathub.VerifiedApps.txt`
   (one token per line), then press *Verify*. The app id `net.jasette.Jasette` is
   what ties it to the `jasette.net` domain, so the file must be reachable over HTTPS
   at exactly that address.

### Likely review questions

- **Unofficial clients.** Some services are reached through reverse-engineered
  protocols (mautrix libraries). Flathub accepts such apps, but the metainfo must not
  suggest an affiliation (it says so explicitly) and the app must not use trademarked
  logos as its own icon. Expect a request to avoid service names in the summary; the
  current summary is generic.
- **`--talk-name=org.freedesktop.Notifications`**: needed for clickable
  notifications via `notify-send`; a future change could use the notification portal.
- **`xdg-run/pipewire-0`**: needed by `pw-record` for voice messages.
- **`--talk-name=org.mpris.MediaPlayer2.spotify`**: an opt-in feature.
- **Build time and size**: libsignal + BoringSSL make the first build long
  (tens of minutes on Flathub's builders).
- **Screenshots** are WebP files on jasette.net. The AppStream compose step
  (`--mirror-screenshots-url`, as on Flathub) accepts them and mirrors them as PNG;
  if a reviewer still asks for PNG, publish PNG copies on the website and update the
  `<image>` URLs. They show the services' logos next to demo conversations, which is
  fine for screenshots but may draw a comment.
