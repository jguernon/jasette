# Jasette as a snap

Everything needed to package Jasette as a **strictly confined snap** named `jasette`
for the Snap Store (the name is registered to the owner's account).

| File | What it is |
| --- | --- |
| `snapcraft.yaml` | The snap's definition (base `core26`, `confinement: strict`). |
| `publier-snap.sh` | Builds the `.snap` from the release binaries, checks it, and uploads **only** with `--envoyer`. |

There is no `snap/gui/` folder in git: the script copies `assets/jasette.svg` as the
icon and derives the desktop file from `paquets/jasette.desktop` (`Icon=${SNAP}/meta/gui/icon.svg`,
`StartupWMClass=jasette_jasette`).

## How the snap is put together

**No compiling inside snapcraft.** `paquets/empaqueter.sh` already builds the
release binaries on Ubuntu 26.04 (glibc 2.43): the desktop app, the eleven Go bridges
and libsignal. `core26` *is* Ubuntu 26.04, so those binaries are ABI-compatible with
the base and are simply dumped into the snap (the Store accepts prebuilt binaries).
`publier-snap.sh` lays them out in a work folder (`racine/` next to a copy of
`snapcraft.yaml`) and packs from there, so snapcraft's `parts/`, `stage/` and `prime/`
never land in the repository. craft-parts (snapcraft's builder) breaks on a project
path or `TMPDIR` containing spaces, and this repository lives under « Projects CODE 2 »:
the work folder is therefore the deepest ancestor without spaces, on the same disk
(`/media/jonathan-guernon/2TBTC/.jasette-snap-travail`, override with
`JASETTE_SNAP_TRAVAIL`), and it is deleted after the pack. Without spaces in the path
it would be `.cache/snap/projet`. The `.snap`, snapcraft's cache and its logs stay in
`.cache/snap/`.

Layout: like the `.deb`, everything lives in `$SNAP/usr/lib/jasette/` (Jasette looks
for its bridges and login scripts next to its executable). `jasette-serveur` is **not**
included (same as the Flatpak): the server is a systemd user service, which a snap
cannot install.

**GNOME stack.** The login windows (`connexion/*.py`) need Python 3, PyGObject,
GTK 4 and WebKitGTK 6.0: they all come from the **gnome-core26** content snap
(checked in `/snap/gnome-core26/current`: `usr/bin/python3` 3.14,
`usr/lib/python3/dist-packages/gi`, `libwebkitgtk-6.0.so.4`, `WebKit-6.0.typelib`,
`Gtk-4.0.typelib`). WebKitGTK knows it runs in a snap and skips its bubblewrap
sandbox there (as in Foliate's snap). `pw-record` also comes from gnome-core26;
`ffmpeg`, `ffplay`, `notify-send` and `libxkbcommon-x11` are `stage-packages`.
Libraries already provided by gnome-core26, gtk-common-themes or mesa-2604 are
removed from the snap at prime time.

`snapcraft.yaml` is the **`gnome` extension written out by hand** (what
`snapcraft expand-extensions` prints for `extensions: [gnome]` on core26): same
content plugs (`gnome-core26`, `gpu-2604` → `mesa-2604`, the gtk-common-themes
plugs), same layouts, same launchers (`desktop-launch`, `gpu-2604-wrapper`, the fonts
configure hook). The only thing left out is the extension's `gnome-core26-sdk`
*build* snap: nothing is compiled, and installing it needs root. To go back to the
extension instead, replace the `command-chain`, top-level `plugs`, `environment`,
`hooks`, `layout` and the `desktop-launch`, `gpu-wrapper`, `gpu-cleanup`,
`gnome-cleanup` parts by `extensions: [gnome]` on the app, and run
`sudo snap install gnome-core26-sdk` once on the build machine.

### Interfaces (plugs)

| Plug | Why | Connection |
| --- | --- | --- |
| `network` | The messaging services, link previews, an optional Jasette server. | automatic |
| `wayland`, `x11` | GPUI window (Wayland, or X11). | automatic |
| `opengl` (+ `gpu-2604` content) | GPUI renders with Vulkan; Mesa comes from `mesa-2604`. | automatic |
| `desktop`, `desktop-legacy` | Portals (file chooser, `xdg-open`/OpenURI), notifications (`notify-send -A`), fonts, cursor/theme, input methods. | automatic |
| `audio-playback` | Conversation sounds (ALSA via PulseAudio/PipeWire), voice-message playback (`ffplay`). | automatic |
| `audio-record` | Voice-message recording (`pw-record`). | **manual**: `snap connect jasette:audio-record` (or Settings > Apps > Jasette > Microphone) |
| `gnome-core26`, `gtk-3-themes`, `icon-themes`, `sound-themes` (content) | Runtime and themes, from the extension. | automatic (default providers) |

Not requested, on purpose:

- `network-bind`: nothing listens (the bridges talk to Jasette over stdio; only
  `jasette-serveur` listens, and it isn't in the snap).
- `home`: attachments come through the file chooser portal; files are opened with
  `xdg-open` (portal).
- `password-manager-service`: Jasette doesn't use libsecret.
- `mpris` / a `dbus` plug for `org.mpris.MediaPlayer2.spotify`: reading another
  app's MPRIS name from a strict snap needs a store-approved D-Bus plug, so « Partager
  ce que j'écoute sur Spotify » is **turned off and hidden** in the snap.

Store review: none of the plugs above is a « super-privileged » interface, so the
automatic review should pass; `audio-record` is allowed but not auto-connected
(users connect it). Nothing here needs a manual review request. If the automatic
review flags anything (for example the prebuilt binaries or the `autostart` key),
the upload stays « needs manual review » and a reviewer answers on the forum.

### Behaviour differences inside the snap

Detected by `SNAP` and `SNAP_NAME` (set by snapd): `src/maj.rs` `dans_snap()`,
`Installation::Snap`; `src/main.rs` `dans_snap()`, `paquet_confine()` (Flatpak or snap).
Outside a snap nothing changes; the Flatpak behaves as before.

- The in-app updater is off: never checks, downloads or installs. Settings > About
  shows « Installé par : Snap Store » and « Mises à jour par le Snap Store
  (automatiques, ou snap refresh jasette). » (English: « Updates come from the Snap
  Store (automatic, or snap refresh jasette). »).
- Window app id (Wayland `app_id`, X11 `WM_CLASS`) and the notifications'
  `desktop-entry` are `jasette_jasette`, the name snapd gives the installed desktop
  file (`/var/lib/snapd/desktop/applications/jasette_jasette.desktop`); the snap's
  desktop file also has `StartupWMClass=jasette_jasette`. Outside a snap they stay `jasette`.
- « Ouvrir avec l'ordinateur »: Jasette writes
  `$SNAP_USER_DATA/.config/autostart/jasette.desktop` (`Exec=jasette`), and snapd's
  user session agent starts the app at login because the app declares
  `autostart: jasette.desktop`. (The XDG Background portal only handles autostart for
  Flatpak apps, so it isn't used here.)
- « Je suis le serveur Jasette » is hidden, with the same note as in the Flatpak
  (« … un snap ne peut pas installer le service … ») and the link to
  <https://jasette.net/#telecharger> for the `.deb`. Client mode works.
- The app icon switch (dark / white) is hidden: the icon comes from the package.
- « Partager ce que j'écoute sur Spotify » is hidden (see above).

Data lives in `~/snap/jasette/<revision>/` (snapd copies it on every refresh), so a
snap install starts empty even if the `.deb` was used before.

## Building

```sh
snap/publier-snap.sh                 # build .cache/snap/jasette_<version>+<build>_amd64.snap
snap/publier-snap.sh --reconstruire  # rerun paquets/empaqueter.sh --sans-apk first
```

The script reuses `.cache/paquets-build/bin/` when its `jasette --version` matches
`Cargo.toml`, otherwise it runs `paquets/empaqueter.sh --sans-apk`. It packs with
`snapcraft pack --destructive-mode` (this host is Ubuntu 26.04 like core26; no LXD,
no Multipass, no root), with snapcraft's cache and logs in `.cache/snap/xdg-*`. Then it
checks that the `.snap` contains the app, the eleven bridges, the five login scripts,
`ffmpeg`, `ffplay`, `notify-send`, the icon, desktop file and launchers, and runs
`review-tools.snap-review` if installed. snapcraft's own linters run during the pack
(`snapcraft lint <file>` alone would need LXD); they only warn about a few unused
libraries pulled in by ffmpeg's packages (fftw3 threads, flite voices, jack, zvbi,
cjson), harmless. The snap's version is `<Cargo version>+<build number>` from
`jasette --version`, e.g. `1.0.1+339`, and the file is
`.cache/snap/jasette_<that version>_amd64.snap` (about 150 MB).

Requirements on the build machine: the `snapcraft` snap, and the runtime snaps the
cleanup steps compare against (`gnome-core26`, `gtk-common-themes`, `mesa-2604`),
all already installed here. The full review tool, optional:
`sudo snap install review-tools`, then `review-tools.snap-review <file>.snap`.

## Testing locally

```sh
sudo snap install --dangerous .cache/snap/jasette_1.0.1+339_amd64.snap
snap connections jasette        # content plugs should show gnome-core26, mesa-2604, gtk-common-themes
# If a content plug is not connected (sideloaded snaps sometimes aren't):
sudo snap connect jasette:gnome-core26 gnome-core26
sudo snap connect jasette:gpu-2604 mesa-2604:gpu-2604
sudo snap connect jasette:gtk-3-themes gtk-common-themes
sudo snap connect jasette:icon-themes gtk-common-themes
sudo snap connect jasette:sound-themes gtk-common-themes
sudo snap connect jasette:audio-record
snap run jasette                # or from the app grid
```

Check: window icon in the dock, a login window (Settings > Services > connect, e.g.
Messenger), a notification and its « Open » action, voice-message recording and
playback, attaching a file, About (« Snap Store »), « Ouvrir avec l'ordinateur »
(log out and in), the server section (note + link). Remove with `sudo snap remove --purge jasette`.

## Publishing to the Snap Store

Log in once with `snapcraft login` (or `snapcraft whoami` to check). Then either:

```sh
snap/publier-snap.sh --envoyer           # build, upload, release on edge
snap/publier-snap.sh --envoyer beta      # … on beta
```

or by hand:

```sh
snapcraft upload --release=edge .cache/snap/jasette_<version>_amd64.snap
snapcraft status jasette                       # revisions per channel
snapcraft release jasette <revision> candidate # after testing edge
snapcraft release jasette <revision> stable    # when ready for everyone
```

Channels: start on **edge** (only people who ask for it get it: `snap install jasette
--edge`), install it from the store on a clean machine and test, then promote the same
revision to **candidate** and **stable**. The first upload also needs the store page
filled in on <https://snapcraft.io/jasette/listing> (screenshots: reuse
<https://jasette.net/img/verre-en.webp>, `sombre-en`, `groupe-en`, `ega-en`; category
« Social »; the description comes from `snapcraft.yaml`). Nothing is public until a
revision is released to a channel.

### In the « publish everywhere » routine

After `paquets/empaqueter.sh` (which builds the binaries the snap reuses) and the
version bump are done:

```sh
snap/publier-snap.sh --envoyer edge
```

then, once the edge revision is tested, `snapcraft release jasette <revision> stable`.
It needs the snapcraft login, so it runs on the PC.
