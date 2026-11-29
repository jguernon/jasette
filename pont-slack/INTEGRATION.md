# Integrating the Slack and GroupMe bridges

Phase 1 (done): `pont-slack/` (`jasette-slack`), `pont-groupme/`
(`jasette-groupme`), their login windows `connexion/jasette-connexion-slack.py`
and `connexion/jasette-connexion-groupme.py`, offline tests (httptest fakes of
the Slack Web API + RTM socket, and of the GroupMe API + image service + Faye
push). Nothing outside these files was changed. This note lists what phase 2
must touch. It is shared by both bridges (`pont-groupme/` has no copy).

## 1. Service ids, binaries, prefixes, colours

| Service id | Binary | Env override | Data (0700) | Prefix | Colour | Login |
|---|---|---|---|---|---|---|
| `slack` | `jasette-slack` | `JASETTE_SLACK` | `<data>/slack/` | `k:` | `#4A154B` (aubergine) | app.slack.com window: `d` cookie + one `xoxc-` token per workspace |
| `groupme` | `jasette-groupme` | `JASETTE_GROUPME` | `<data>/groupme/` | `g:` | `#00AFF0` | web.groupme.com window (access token), or token pasted from dev.groupme.com |

Prefixes: `s:` is Signal, so Slack takes `k:` (« slacK »); `g:` is free
(Google has no prefix, iMessage is `a:`, the open-protocol bridges of
`pont-irc/INTEGRATION.md` take `c: e: f: j: z:`). Neither collides.

Order (`ordreServices`, clients' default order): after `linkedin`:
`slack`, `groupme` (then iMessage / the open-protocol ones as decided there).

Bridge-side ids (without prefix):

- Slack: conversation `<team>:<channel>` (`T0123:D0456`, `T0123:C0789`;
  so `k:T0123:C0789` in marks and clients: the part after the prefix is
  opaque, never split it on `:`). Parent of channels: the team id `T0123`
  (avatar event `{"ev":"avatar","conv":"T0123",…}`). Message: Slack `ts`
  (`1700000000.123456`, also what `before` takes). Attachment `media_id`:
  `<team>:<file id>`; `key`: JSON `{team,u,t}`.
- GroupMe: group = its numeric id; direct conversation = `u<other user id>`
  (so `g:123`, `g:u456`). Message: GroupMe id. `media_id` = the
  i.groupme.com address; `key`: JSON `{u,t}`.

## 2. `serveur/`

- `ponts.go`: `pontsFacultatifs` += `"slack": {"jasette-slack", "JASETTE_SLACK", "slack"}`,
  `"groupme": {"jasette-groupme", "JASETTE_GROUPME", "groupme"}`; the
  optional `case` list in `nouveauPont`; `ordreServices`; header comment.
- `marques.go`: `prefixeService` += `"slack": "k:"`, `"groupme": "g:"`;
  `precharge_test.go`: a check of each prefix like Reddit's/LinkedIn's.
- `cache.go` (§5.8 preloading, per-service table next to `linkedin`):
  Slack like Discord `{nombre: 8, compte: 30, total: 15, pause: 4 * time.Second}`
  (user session, Web API tier limits; never `large` channels, as for all);
  GroupMe `{nombre: 8, compte: 30, total: 15, pause: 2 * time.Second}`
  (public API, generous).
- `main.go`: `--services` help text; `mcp.go`: the two `service` enums
  (`jsonschema` strings) and the MCP server instructions' prefix list
  (« k: » Slack, « g: » GroupMe).
- The `login` command carries secrets (Slack: `d`, and `jasette_equipes`
  holds the tokens; GroupMe: `token`): the server logs no command content
  today; keep it that way (and keep them out of any future redaction gap).
- Commands relayed as is (nothing new for the server): `edit`, `retirer`
  (pont-irc/SALONS.md §7; Slack implements both, GroupMe only `retirer`).
- `PROTOCOLE.md`:
  - §4 and §5.1: the services lists (`…, linkedin, slack, groupme`);
  - §5.4 table: two rows (above), and one paragraph each (take them from
    each bridge's `main.go` header): Slack = workspaces, login cookies
    (`d`, `d-s`, `jasette_equipes` JSON string, `jasette_user_agent`), RTM
    socket, channels as large spaces (`kind: "server"`, `parent` = team),
    threads as `reply_to`, `read` = `conversations.mark` only on command,
    `edit`/`retirer`, `edited`, no presence, never sends typing, 350 ms
    between requests, history: one page + the replies of its 3 most recent
    threads; GroupMe = token, Faye push, likes as ❤️ (👍 and hearts sent as a
    like, other emojis refused), `reply` attachments, images only for
    sending (image service, 20 MB), **local** read marks (`etat.json`),
    `retirer` = DELETE, no `edit`, 400 ms between requests;
  - §5.5 marks: the prefix list and the `archives` services list
    (Slack and GroupMe use Jasette's archives);
  - §5.13 « What each bridge exposes »: Slack (channels of each workspace,
    `mentions` from `client.counts`, `mentions_me` for `<@me>`, `@here`,
    `@channel`, `@everyone`; `reply_to_me` for replies in a thread I
    started); GroupMe: only groups of people, nothing new;
  - §5.10 presence: Slack and GroupMe send none;
  - §7 data folders (`slack/session.json`, `slack/gens.json` = people's
    names and photo addresses; `groupme/session.json`, `groupme/etat.json`).

## 3. Build and packaging

Both are pure Go (no cgo needed; Android's cgo+NDK build works too).
Dependencies: zerolog, plus coder/websocket for Slack. Checked: linux/amd64,
windows/amd64, darwin/amd64 + arm64, android/arm64 builds.

- `paquets/empaqueter.sh`: pairs `pont-slack:jasette-slack pont-groupme:jasette-groupme`,
  `EXECUTABLES` += both, `SCRIPTS` += `jasette-connexion-slack.py
  jasette-connexion-groupme.py`.
- `paquets/installer.sh`: the binaries loop and the scripts list.
- `paquets/empaqueter-windows.sh`: the pairs loop (`.exe`) and `EXECUTABLES`.
- `macos/construire.sh` (used by `paquets/empaqueter-macos.sh`): the pairs loop.
- `paquets/empaqueter-ios.sh`: nothing (iOS runs no bridge).
- `snap/publier-snap.sh`: `PONTS` and `SCRIPTS`; `snap/snapcraft.yaml` if it
  lists binaries.
- `flatpak/generer-sources.sh`: add `pont-slack pont-groupme` to the Go
  loop (generates `flatpak/go/pont-*/modules.txt` + `sources.json`);
  `flatpak/net.jasette.Jasette.yml`: the build loop pairs and the two
  `go/pont-*/sources.json` entries.
- `android/build-ponts.sh`: `construire pont-slack libjasette-slack.so` and
  `construire pont-groupme libjasette-groupme.so` (Android runs the bridges
  as executables named `lib*.so` from `nativeLibraryDir`; `Depot.kt` maps
  `Service.SLACK -> executable("libjasette-slack.so")`, same for GroupMe).
- `src/pont.rs` (standalone desktop mode): `"slack" => lancer_nomme("jasette-slack", "JASETTE_SLACK", None)`,
  `"groupme" => lancer_nomme("jasette-groupme", "JASETTE_GROUPME", None)`.

## 4. Login windows on the other platforms

The Linux scripts print `{"cookies":{…},"platform":"slack"|"groupme"}`;
`src/main.rs` already forwards `cookies` + `platform` to `login` (the
Reddit/LinkedIn path: add `Service::Slack | Service::GroupMe` there, with
`("jasette-connexion-slack.py", "--slack")` and
`("jasette-connexion-groupme.py", "--groupme")`).

- Windows (`connexion/windows/src/main.rs`) and macOS
  (`macos/connexion/main.swift`): a `Genre` each.
  - Slack: start `https://app.slack.com/`; hosts `app.slack.com`,
    `*.slack.com`; read `localStorage.localConfig_v2` → `teams` (keep
    `id, token (xoxc-…), name, domain, url`) by JS, cookies `d` and `d-s`
    of `.slack.com`; let the user open several workspaces and finish with a
    « Terminer » button (the Linux window does this); output
    `jasette_equipes` as a JSON **string** (cookies are a string map).
  - GroupMe: start `https://web.groupme.com/`; read
    `localStorage.access_token` (fallback: cookie `token` of `.groupme.com`);
    finish as soon as it exists; a field to paste a dev.groupme.com token.
- Android (`ui/Connexion.kt`): a WebView page each, same reads (the
  WebView's `evaluateJavascript` for localStorage, `CookieManager` for
  `d`), then `Depot.connecterMeta(Service.SLACK, cookies, "slack")`-style
  call; GroupMe also accepts `{"cmd":"login","token":"…"}` (a paste field
  in Settings, like Discord's token field).

## 5. Clients (desktop `src/`, Android, iOS)

- `Service` enum: `Slack` / `GroupMe` (`SLACK("Slack","Slack","k:","slack")`,
  `GROUPME("GroupMe","GroupMe","g:","groupme")` on Android; iOS
  `Modeles.swift` cases, `prefixe`, `couleur` 0x4A154B / 0x00AFF0), optional
  services list, settings row (« Se connecter »), loading/choice ids,
  account avatars row (`av-slack` « S » `#4A154B`, `av-groupme` « G »
  `#00AFF0`), the « about » libraries line (Slack: « API web de Slack
  (comme app.slack.com) »; GroupMe: « API publique GroupMe v3, Faye »).
- `src/groupes.rs`: add `Service::Slack` to the sections order (its
  channels arrive as `large` + `parent`, so the Groupes tab works without
  more code; parent rows show the workspace icon from `avatar`).
- `src/nouveau.rs`: neither bridge starts conversations (`new` only opens
  a known one, `create_group` is refused): add both to the « cannot create »
  list.
- Icons: `assets/services/{slack,groupme}-{40,64,96,128}.png` and the
  `-ega-` variants; Android `drawable-nodpi/service_slack.png`,
  `service_groupme.png`; iOS `service-slack.imageset`,
  `service-groupme.imageset`. Use each brand's official mark within its
  guidelines (Slack's hash, GroupMe's speech bubble), EGA variants drawn in
  the EGA palette.
- `src/ponts_langue.rs` / `Langue.kt` (§5.14): Slack reuses the existing
  shapes « {a} a rejoint le groupe » / « {a} a quitté le groupe »; other
  Slack channel events (topic, purpose, rename, pinned) keep Slack's own
  English text with `kind: "admin"`; new fixed strings to add: « Fil de
  discussion » (quoted root not in memory) and « Message » (GroupMe, quoted
  message not in memory), « 📍 Position », « Slackbot ».
- Message field `edited: true` (Slack): « (modifié) », as for the
  open-protocol bridges; `edit` / `retirer` in the message menu only for
  services that support them (Slack: both; GroupMe: `retirer`).

## 6. Website and README

- README: the two services in the intro list, a paragraph each (what is
  supported; what is stored: Slack `d` cookie + workspace tokens in
  `<data>/slack/session.json` 0600, GroupMe token in
  `<data>/groupme/session.json` 0600; GroupMe read marks are Jasette's
  own).
- jasette.net: services grid (two logos) and FAQ (Slack: « plusieurs
  espaces de travail », a user session like the browser, admins may forbid
  third-party clients; GroupMe: token from dev.groupme.com as a fallback).
  The site's sources are not in this repo (copies in `.cache/index-*.html`).

## 7. Protocol gaps

1. **Several accounts in one service**: Slack's workspaces all live in one
   `slack` service (one `d` cookie, one token each); `account` names the
   first workspace's user. There is no event listing the workspaces or
   their state; adding a workspace means a new `login` with all of them
   (the window collects them all). A generic `comptes` event (also wanted by
   IRC's networks) would fix it.
2. **No `unread` from GroupMe** for groups: the bridge keeps its own marks;
   a conversation first seen is taken as read. Read state does not sync
   with GroupMe's apps.
3. **Threads**: the protocol has no thread view; Slack replies are shown
   inline as `reply_to` (live, and for the 3 most recent threads of each
   history page). A `thread` field + « open thread » command would be the
   proper fix.
4. **Reactions are one per user per message** in Jasette; Slack allows
   several (the bridge removes my others when I react; received ones are
   all shown). Custom Slack emojis are shown as `:name:` text (no image).
5. **GroupMe likes**: only ❤️ (plus 👍 and other hearts, sent as a like);
   GroupMe's newer emoji reactions are read (`reactions`) but not sent,
   their write API is undocumented.
6. No `presence` (Slack would need a per-user subscription), no notes /
   status (`note_set` → failed `note_result`), no typing sent.
7. Slack Enterprise Grid org-wide channels and Slack Connect work only as
   far as `users.conversations` lists them for each workspace token.
