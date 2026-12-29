# Jasette

All your messaging apps in a single app — **22 services**:

| | |
|---|---|
| **Phone and social** | Google Messages (SMS/RCS), Messenger, Instagram, Threads, WhatsApp, Signal, X, Telegram, Bluesky, Discord, Reddit, TikTok (experimental), LinkedIn, Snapchat (experimental), iMessage (through a Mac) |
| **Work** | Slack, GroupMe, Zulip |
| **Open protocols** | IRC, Matrix, XMPP, Mastodon |

For Linux, Android, Windows, macOS and iPhone.

A free, open-source (AGPL-3.0) unified inbox — an alternative to all-in-one
chat apps such as Beeper, with no Jasette account and no ads: your sessions
live on your own devices, on your own always-on server, or on a server that
Jasette lends you.

Overview page and downloads: https://jasette.net/

## How it works

- **Desktop** (`src/`): the interface, in Rust with GPUI.
- **Bridges** (`pont*/`): a small Go program per service, which speaks the
  service's protocol on behalf of your account. They rely on the
  [mautrix](https://github.com/mautrix) libraries (gmessages, meta, whatsmeow,
  signalmeow), on [libsignal](https://github.com/signalapp/libsignal) and, for
  Telegram, on [gotd/td](https://github.com/gotd/td). The Bluesky bridge
  (direct messages) speaks AT Protocol's XRPC API directly. The
  Discord bridge follows the approach of
  [mautrix-discord](https://github.com/mautrix/discord) and its modified
  discordgo ([beeper/discordgo](https://github.com/beeper/discordgo)). The
  Reddit bridge talks to Reddit chat's Matrix server with
  [mautrix-go](https://github.com/mautrix/go). The LinkedIn bridge (messaging
  only) relies on linkedingo, the library from
  [mautrix-linkedin](https://github.com/mautrix/linkedin). The Threads bridge
  (direct messages only) speaks threads.com's own web requests, and its live
  feed through mautrix-meta's `dgw` package. The Matrix bridge
  uses [mautrix-go](https://github.com/mautrix/go) (built with `-tags goolm`,
  no libolm), the IRC bridge [irc-go](https://github.com/ergochat/irc-go), the
  XMPP bridge [mellium.im/xmpp](https://mellium.im/xmpp); Slack, GroupMe,
  Mastodon and Zulip speak their web APIs directly. The iMessage bridge runs
  on a Mac and reads Messages' database read-only (sending goes through
  AppleScript). The Snapchat bridge (experimental) drives a small Node.js
  helper built on [snapcap-native](https://github.com/codingbutter/snapcap-native)
  (MIT), which runs Snap's own web code, downloaded from Snap at sign-in. The
  TikTok bridge (experimental) makes the requests of tiktok.com/messages itself,
  from what [matrix-tiktok](https://github.com/httpjamesm/matrix-tiktok) and other
  MIT projects document (`pont-tiktok/proto.go`).
- **Jasette server** (`serveur/`): optional. It keeps the sessions on an
  always-on machine, and your other devices (desktop, Android) connect to
  it, over a pinned TLS link and code-based pairing. Protocol:
  `serveur/PROTOCOLE.md`.
  **Without Tailscale on the other devices** (Linux server, « moins
  sécuritaire », off by default): Settings > Serveur Jasette can open the
  server to the Internet through the machine's own Tailscale Funnel; the
  other devices then enter `<machine>.<tailnet>.ts.net` and need no
  Tailscale (the same address works with Tailscale too: a client tries
  47800, then Funnel's ports). Pairing and the pinned fingerprint still protect it.
  A server without the desktop app (the Mac that serves iMessage, macOS or
  Linux): `jasette-serveur --funnel etat|ouvrir|fermer` does the same
  (`serveur/funnel.go`; on macOS, the standalone Tailscale.app and an admin
  account).
  It can also open an **MCP connection** for Claude (claude.ai, Claude
  Code), Grok (grok.com, the Grok command line), ChatGPT (chatgpt.com,
  Codex) and Gemini (Gemini CLI): Settings > Serveur Jasette > « Ouvrir ma
  connexion MCP ». Same address and token. Closed by
  default, protected by a token, read-only (sending messages is a separate
  checkbox). See `serveur/PROTOCOLE.md`, §9.
  With your own Claude, Grok, ChatGPT or Gemini API key (Settings >
  Serveur Jasette: choose the assistant, then paste its key), it adds
  **continuity**: analyses and summaries use Claude Sonnet 5.5, Grok 4.7,
  GPT-6.2 Sol or Gemini 4 Hydrogen; drafts use Claude Opus 5.5, Grok 4.7,
  GPT-6.3 Astra or Gemini 4 Carbon. Each assistant's conversation and the
  assistants' tile wear its own mark (`src/ia.rs`). Each call is
  recorded, without message content, in the log file
  `<data>/serveur/ia-couts.jsonl` (tokens and an estimate in US dollars);
  `jasette-serveur -couts` prints the totals per day (`serveur/couts.go`).
- **Assistant conversations** on desktop, Android and iOS. Choose New
  message → All → Add an assistant. On the updated Jasette server the
  conversation appears in Recents on every paired device immediately.
  Adding an assistant never selects a person from your address book.
  - ChatGPT Dots uses the [experimental Beeper client](https://github.com/beeper/chatgpt-dots)
    for an existing primary Dot. Open the conversation on Linux and choose
    Connect my Dot. A separate sign-in asks permission to keep a renewable
    ChatGPT session on the paired server. The session can access more than
    the Dot. Only use a trusted server. The connector verifies the room
    before enabling text messages. Incoming photos appear in the conversation.
    Approvals and credential entry stay in the official ChatGPT interface.
    The server refreshes the verified Dot's name and photo every five minutes.
    On Linux, use **Open ChatGPT Dots** above the composer to handle a login or approval.
    The browser opens the Dots home page. You may have to sign in there
    and select the pending request. Never send passwords in a message.
    Browser activity cards display the summary and a preview when the
    provider supplies a downloadable image. The original photo and its
    linked source appear together without a second website preview.
    **Dot’s computer** opens the official device viewer on Linux. You decide when to take control and when to return it.
    Linux uses a dedicated Qt WebEngine profile for video and WebKit
    for sign-in cards. Each may require its own ChatGPT sign-in.
    On Android, **Open in ChatGPT** and the activity and sign-in cards
    open the Dots conversation in the official ChatGPT app. Select the
    request or computer there. iOS also opens the Dots section of ChatGPT.
    If the matching control cannot be found, open your Dot’s profile
    and select **Devices** and **View**.
    Run `jasette --deconnecter-dot` on Linux to remove the server session.
    Disconnecting retains the history in Jasette.
  - Claude uses its existing MCP thread. A reply waits for the MCP client
    to read it.
  - On Linux and Android, selecting Grok Bot or Muse in Recents opens
    the provider directly. Messages and account history stay with the
    provider. Jasette does not link these shortcuts to personal chats.
  - Without a server the Android and desktop catalogues use local shortcuts.
- **Android** (`android/`): Kotlin and Compose. It works on its own (embedded
  bridges) or as a client of your Jasette server. Android Auto (`Voiture.kt`),
  home-screen widgets (the Head, the AI's reminders).
- **iPhone and iPad** (`ios/`): SwiftUI, iOS 17+, a client of a Jasette
  server only (iOS cannot keep the bridges running in the background). App
  Store build with push notifications, or an unsigned `.ipa` for AltStore /
  SideStore. See `ios/README.md`.
- **Windows and macOS**: the same desktop app. Windows is standalone or
  client (no server mode); the macOS `.dmg` includes `jasette-serveur`, and a
  Mac server can serve iMessage.
- **Hosted servers** (`hote/`): for people without an always-on computer.
  In Settings > Serveur Jasette, « Serveur hébergé par Jasette » asks for a
  first name and an e-mail, sends a 6-digit code, then creates a
  `jasette-serveur` of your own at `<name>1234-srv.jasette.net` and pairs the
  app with it (`src/heberge.rs`). Each server keeps its own certificate,
  pairing and fingerprint; the host only forwards the TLS connection by its
  SNI (`hote/sni.go`), it never sees inside. Places are limited.

Four ways to use it: **Standalone** (everything on the device), **Server**
(this machine keeps the sessions), **Client** (goes through your server),
**Hosted** (a client of a server Jasette lends you).

## Features

- One inbox for every service, sorted by arrival; the **Groupes** tab for
  large spaces; the **Head** (your close people on top), favourites, pins and
  archives synced between devices.
- Global search across services; reactions, replies, read receipts,
  « typing », presence.
- A **card per person** links the same person across services; **« Empiler
  les profils »** (Stack profiles, a button above the list, on every client)
  then groups that person's conversations into a single row, with stacked
  cards behind the avatar.
- Photos, **videos shown in the thread** (first frame, real shape,
  downloaded as they appear), voice messages, files, link previews; on
  desktop, drag-and-drop or paste files to send them.
- Automatic sorting of automated senders (Codes, Promotions, Avis,
  Rendez-vous, Argent), mute, spam and « send STOP ».
- Private list behind a 6-digit code, Moods per conversation, themes
  (Sombre, Verre, EGA, RETRO), French or English.
- « Quoi de neuf ? » posts a note or status on several services at once.
- An optional **MCP connector** for Claude or any MCP client (read-only by
  default), and an optional Claude, Grok, ChatGPT or Gemini API key for summaries and drafts.
- Updates from inside the app on every platform (checksum verified), plus
  Snap, Flatpak, Google Play and the App Store.

## Building

All caches and build outputs go into the project's `.cache/`.

```sh
cargo build --release                       # the desktop app
export GOEXPERIMENT=jsonv2                 # required by mautrix-go 0.34
cd pont && go build -o ../.cache/bin/jasette-pont .   # one bridge (same for the others)
cd serveur && go build -o ../.cache/bin/jasette-serveur .
android/compiler.sh                          # the APK (arm64 bridges included)
```

The downloadable packages (`.deb`, `.tar.gz`, signed release APK, `SHA256SUMS`)
come out in `.cache/paquets/`:

```sh
paquets/empaqueter.sh            # everything; --sans-apk for Linux only
paquets/empaqueter.sh --apk-seul # only the release APK and version.json
android/compiler.sh --release    # the APK alone, signed with signing/ (never in git)
android/compiler.sh --aab        # the bundle for Google Play
paquets/empaqueter-windows.sh    # Windows installer and portable .zip
paquets/empaqueter-macos.sh --universel   # macOS .dmg (on the Mac)
paquets/empaqueter-ios.sh ipa|appstore    # iOS .ipa or App Store upload (on the Mac)
snap/publier-snap.sh             # Snap Store (see snap/README.md)
flatpak/publier-depot.sh         # jasette.net Flatpak repository (see flatpak/README.md)
hote/deployer.sh                 # the hosted-server droplet
```

**Updating from inside the Android app.** `empaqueter.sh` also writes
`version.json` (versionCode, versionName, URL and SHA-256 of the signed
release APK, notes from `paquets/notes-maj.json`), published with the APK in
the site's `jasette/telecharger/`. The app reads it at startup (at most every
6 hours) or through Settings > About > « Chercher une mise à jour »; it
downloads the APK only when you tap « Mettre à jour », checks its
SHA-256 and its certificate, then installs it (`MiseAJour.kt`). The versionCode
is 10,000 + the number of git commits: each release is newer than the
previous one. A debug build (adb) does not update itself.

**Updating from inside the desktop app** (`src/maj.rs`). `empaqueter.sh` also
writes `version-linux.json`: versionCode and versionName (read from the binary,
`jasette --version`; `build.rs` stamps 10,000 + the number of commits into it, like
Android), the notes, and for the `.deb` and the `.tar.gz` their URL, their
SHA-256 and their size. Publish it in `jasette/telecharger/` with both
packages. The app reads it at startup (at most every 6 hours) or through
Settings > About; « Mettre à jour » depends on the installation:

- `.deb` package (`/usr/lib/jasette`, known to `dpkg -S`): the `.deb` is
  downloaded into `<data>/maj/` (0600), its SHA-256 checked, then installed
  by `pkexec apt-get install -y` (or `pkexec dpkg -i`): it is the system's
  window that asks for the password, never Jasette;
- `.tar.gz` archive in a user folder (`~/.local/lib/jasette`):
  the archive is downloaded and checked, extracted alongside (no absolute path,
  `..` or link), then each executable is replaced by a rename; the old one
  stays as `<name>.ancien` (to roll back: rename it back into place).
  « Redémarrer maintenant » restarts Jasette. If `jasette-serveur` is running, you
  also need `systemctl --user restart jasette-serveur` (a button is offered in
  Server mode when it runs under systemd);
- development build (cargo's `target` folder): nothing automatic,
  the button only says whether a published version is newer.

HTTPS only, on `https://jonathanguernon.net` only, no redirects.
For testing, a debug build accepts `JASETTE_MAJ_URL` (a
`version-linux.json` served over HTTP on 127.0.0.1); a release build
ignores it.

Signal requires `libsignal_ffi.a`: see `pont-signal/build.sh` and
`android/build-libsignal.sh`.

Telegram requires the `api_id` and `api_hash` of **your own application**:
log in at https://my.telegram.org, open « API development tools » and
fill in the form (any name and short name). Then enter them in
Settings > Accounts > Telegram (or in `JASETTE_TELEGRAM_API_ID` and
`JASETTE_TELEGRAM_API_HASH`). Jasette provides none by default and
does not borrow those of another application (Telegram Desktop, for example):
the bridge keeps them in `<data>/telegram/api.json` (0600).

Bluesky (direct messages only) requires an **app password** with
access to messages: in Bluesky, Settings > Privacy and security >
App passwords > Add, checking « Allow access to your direct
messages ». Jasette keeps only the session tokens
(`<data>/bluesky/session.json`, 0600), never the password.

Discord: direct messages, private groups and, in the **Groupes** tab, the
servers' text channels, with caution: the list comes from the data that
Discord sends at login (no extra request, no subscription to
servers), and a channel only has history if you open it (50 messages at
most). Login by **QR code**, to scan in the Discord app
on the phone (Settings > Scan QR Code), or by pasting the account's
**token**. The bridge keeps the token in `<data>/discord/session.json` (0600).
Conversation ids carry the `d:` prefix.

Reddit: Reddit **chat** (conversations, private groups and, in the
**Groupes** tab, subreddit chats). Login in a reddit.com window
(desktop: `connexion/jasette-connexion-reddit.py`; Android: a
WebView), where captcha and two-factor authentication work as usual;
the window then goes through the chat page, then Jasette keeps the
useful cookies and the chat token in `<data>/reddit/session.json`
(0600). Message requests are accepted or ignored above the
input field. Images only (no video or file), no message
editing, reactions limited to Reddit's palette. Conversation ids
carry the `r:` prefix. Same caution as for Discord: no
official API for chat, no automatic action, « typing » never
sent, one page of history when opening; at your own
risk.

TikTok (**experimental**): **direct messages** only. Login in a tiktok.com
window (desktop: `connexion/jasette-connexion-tiktok.py`; Android: a WebView);
Jasette then keeps the site's cookies in `<data>/tiktok/session.json` (0600).
Text, replies, JPEG/PNG photos (10 MB) and reactions; photos, videos,
stickers, « typing » and « seen » received. No message editing or deletion, no
video, voice note or file sent, no new group; message requests
stay in TikTok. A new conversation can be started with your friends and the
accounts you follow (not with any TikTok user); it is created at TikTok only
when its first message is sent. Conversation ids carry the `o:` prefix. There is no official
API for personal messages and TikTok's terms don't allow this access: TikTok may ask
for a verification, close the session or restrict the account. Slow pace, small
pages, no automatic action, « typing » never sent; at your own risk.
`JASETTE_TIKTOK_LECTURE_SEULE=1` forbids sending, reacting and marking as read.

LinkedIn: **messaging** only (one-to-one and group conversations,
message requests, received InMails). Login in a linkedin.com window
(desktop: `connexion/jasette-connexion-linkedin.py`; Android: a
WebView), where captcha and two-factor authentication work as usual;
Jasette then keeps the `li_at` and `JSESSIONID` cookies in
`<data>/linkedin/session.json` (0600). Text, replies, photos,
videos, files (20 MB), reactions (one at a time), « read », « typing »
and « seen » received. No message editing or deletion, no
new conversation or group (start them in LinkedIn), no
Sales Navigator and no InMail sent. « Accepter » on a request moves it into
the inbox (LinkedIn accepts it on your first reply); « Ignorer » hides it
in Jasette. Conversation ids carry the `l:` prefix. LinkedIn
watches for automation: slow pace (one request per second at most),
small pages, no automatic action, never « typing » nor
read receipts sent; at your own risk. `JASETTE_LINKEDIN_LECTURE_SEULE=1`
forbids the bridge from sending, reacting and marking as read.

**Threads** (`h:`): Meta's Threads, **direct messages** only (one-to-one,
groups, message requests), on its own: connecting or disconnecting it leaves
the Instagram service alone. Login in a threads.com window (desktop:
`connexion/jasette-connexion-threads.py`; Android: a WebView) with the
Instagram account, codes and verification included; Jasette then keeps the
threads.com cookies in `<data>/threads/session.json` (0600). Text (1,000
characters), replies, reactions (one at a time), editing and unsending my
messages; photos, videos, GIFs and shared posts are received. « New message »
also finds people without a conversation (those you follow first); if Threads
lets you write to them, the conversation is created with the first message.
No files sent, no new group (create it in Threads), and the first sync
shows the 10 most recent conversations, the others as they move. Meta offers
no official API for these messages and may limit or block the account, and
the linked Instagram account: slow pace, no polling, no automatic action,
never « typing »; at your own risk. `JASETTE_THREADS_LECTURE_SEULE=1` forbids
the bridge from sending, reacting, editing and marking as read.

**Slack** (`k:`): workspaces signed in through an app.slack.com window
(desktop: `connexion/jasette-connexion-slack.py`); channels, DMs, threads,
edits. **GroupMe** (`g:`): web.groupme.com window or a dev.groupme.com
token; ❤️ is the only reaction. **Zulip** (`z:`): server, e-mail and API key
(or password); one conversation per stream and topic.

**IRC** (`c:`): Libera.Chat, OFTC or any network (TLS, SASL optional);
**Matrix** (`e:`): any homeserver, password or SSO, encrypted rooms once you
enter your recovery key; **XMPP** (`j:`): JID and password (no OMEMO);
**Mastodon** (`f:`): direct messages, OAuth with your instance. In the
**Groupes** tab, « Découvrir » searches and joins IRC, Matrix, XMPP and Zulip
rooms (`serveur/PROTOCOLE.md`, §5.13 bis).

Matrix, Mastodon, XMPP and Zulip accept several accounts at once (Settings >
Accounts > « Ajouter un autre compte »): one inbox, each conversation says
whose it is.

**iMessage** (`a:`): install the same Jasette server on a Mac, with only
iMessage checked; the other devices add it under Settings > Serveur Jasette >
« Autres serveurs ». No reactions, edits or group creation from Jasette.

**Snapchat** (`p:`, **experimental**): an unofficial client — Snap's terms
forbid it and the account can be limited, locked or banned; use a test
account. Jasette shows a warning that must be accepted before signing in
(snapchat.com window, `connexion/jasette-connexion-snapchat.py`). Text,
photos and videos both ways, live; needs Node.js ≥ 22 on the machine that
runs the bridge. The bridge paces its calls, never crawls history, and stops
for good (no automatic retry) when Snap refuses or locks the session. See
`pont-snapchat/INTEGRATION.md`.

**Groupes tab**: large spaces (Discord servers, subreddit chats, Telegram channels and
supergroups, WhatsApp communities, Messenger community chats and
broadcast channels) live there, never in the inbox
(it stays for chat); a mention or a reply to one of your messages
shows there as an « @ » badge and a notification. Groups of
people do not move. See
`serveur/PROTOCOLE.md`, §5.13.

**Risk**: Discord officially forbids third-party clients on a user
account (« self-bot »). The bridge imitates the web client (Chrome's TLS
fingerprint, same headers, invisible status), spaces out its requests, loads
history only in small pages, marks as read and writes only when you ask,
and the Jasette server preloads almost nothing from it. The risk of a
warning or an account suspension is not zero: at your own risk.

**« Quoi de neuf ? »** (« Moi » screen) posts a note or a status on
several services in one gesture: the Instagram and Messenger note, the WhatsApp
« About » text, the Telegram bio, the Bluesky profile description, the Discord
custom status.
Meta's GraphQL `doc_id`s have default values in the bridges; if they
go stale, they can be fixed without recompiling in
`<data>/instagram/notes-docs.json` and `<data>/messenger/notes-docs.json`
(see `serveur/PROTOCOLE.md`, §5.12). « Partager ce que j'écoute » reads the
device's Spotify player (MPRIS on desktop, notifications on Android),
without the Spotify API; the « Genre » format asks MusicBrainz for the
artist's genre.

## Privacy

Jasette talks directly to the services, from your devices or your own
server. No data goes through a third-party service. Sessions are
kept in private files (0600).

**Private list** (Settings > Liste privée, disabled by default): « Rendre
privée », in a conversation's ⋮ menu, hides it everywhere (lists,
search, media, unread, notifications, MCP). You find it again in the
Privées view, with a 6-digit code: Ctrl+Shift+P or `jasette --prive` on
desktop, the « Jasette privé » icon (with the padlock) on Android. The list of
private conversations is synced by the Jasette server; the code stays on each
device, hashed (PBKDF2).

## Disclaimer

Jasette is not affiliated with any of the services it connects (Google, Meta,
WhatsApp, Signal, X, Telegram, Bluesky, Discord, Reddit, TikTok, LinkedIn, Apple,
Slack, GroupMe, Snap, Zulip, Mastodon, the Matrix.org Foundation…; IRC and
XMPP are open protocols). For several services it uses their unofficial web
protocols: a service can change and break a connection at any time. Use it at your own risk, respecting the terms of
each service.

## License

GNU Affero General Public License v3.0 or any later version — see
`LICENSE`. © 2026 Jonathan Guernon.
