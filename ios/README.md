# Jasette for iPhone and iPad (limited version, alpha)

A **Jasette Server client**, in SwiftUI (iOS 17+, `ca.jasette.ios`).
iOS cannot run the bridges (background, long sessions):
the app only talks to the user's server, like Android or the desktop
in client mode. Protocol: `serveur/PROTOCOLE.md`.

> Limited version (alpha): client of a Jasette Server, without push
> notifications or service login.

## What this version does

- **Pairing** (§3): address + 6-digit code, then the verification
  code to compare before sending anything that depends on the
  code. Address, fingerprint, token and name go into the **iOS Keychain**
  (`kSecAttrAccessibleAfterFirstUnlock`).
- **Connection** (§1, §4, §5): TLS 1.3 pinned to the fingerprint (Network.framework),
  `auth`, heartbeats, progressive reconnection (1 → 30 s, 60 s after a refusal),
  only **in the foreground** (disconnected when leaving the app).
- **List** of all conversations from the server's services (service logo,
  avatar, preview, unread, pinned on top), filters by service and « Groupes »
  (large spaces, §5.13). Marks are read, never written: **private** conversations
  appear nowhere, Jasette archives and `cacher_apres_jours` are respected.
- **Conversation**: thread (server cache then bridge response, §5.8),
  older messages, images (`download` then `get`, §6.1, only when
  on screen), sending text (only on a user gesture). Opening an unread
  conversation sends `read`, like the other clients.
- **Settings**: server and service status, language (auto / français /
  English), About, Disconnect (forgets everything on the device; the server
  keeps its services).
- **Other servers** (Settings › Autres serveurs): extra servers, each paired
  with the same flow (address + code, verification code, pinned fingerprint).
  Credentials in the Keychain (account `serveur.<uuid>`, same service as the
  main one); display name, advertised services (`offerts`) and routed services
  (`routes`) in UserDefaults (`serveursSupp`). Each service goes through one
  connection: the extra server routing it (if it advertises it), otherwise the
  main server; the other servers' events for it are ignored. One connection per
  server, each reconnecting on its own. Marks are read from the main server only.
  A new server is pre-enabled for the services the main one does not offer.
  Routing is in `Routage.swift` (pure functions).
- **iMessage** (`imessage`, ids `a:`), when a server advertises it: list,
  thread, images, sending text. No `read`, `typing`, `react`, `edit`,
  `unsend`, `delete` or `create_group` (`Service.commandesRefusees`).
- Android's dark theme (`ui/Theme.kt`, `sombre()` palette), icon taken from
  `assets/jasette.svg` (`outils/icone-ios.svg`: full tile, iOS rounds it).

- **Slack, GroupMe, IRC, Matrix, Mastodon, XMPP, Zulip** (`k:` `g:` `c:` `e:`
  `f:` `j:` `z:`), when a server offers them. Settings › Services › the service
  (`CompteServiceView.swift`): the logins that are plain protocol commands,
  sent through the server — IRC networks (Libera.Chat / OFTC / other host,
  nick, alternate nick, SASL; `login` / `ajouter_reseau`, list from `reseaux`,
  « Retirer » → `retirer_reseau`), Matrix (homeserver + user + password;
  recovery key `cle_recuperation` when `chiffrement` says `needs_key`), XMPP,
  Zulip (API key or password), Mastodon (`login`, then the `login_step` OAuth
  page opened in Safari and the code pasted → `login_code`), GroupMe (pasted
  token). Slack (and GroupMe's login window): from Jasette on a computer.
  Nothing secret is kept on the device.
- **Channels**: « Groupes » is grouped by parent (workspace, network, space,
  stream…). « Découvrir » (top-left button, `DecouvrirView.swift`,
  `Salons.swift`) for IRC, Matrix, XMPP and Zulip: server picker
  (`serveurs_salons`), debounced search (`chercher_salons`, 50 per page,
  « Plus »), « Rejoindre » (key prompt on `cle_requise`), « Ouvrir »,
  « Quitter le salon » (also on a channel's row). Answers carry a `req`;
  those this device did not send are ignored.
- **Messages**: « (modifié) » (`edited`), and in the message menu « Modifier »
  (`edit`) / « Retirer » (`retirer`) on my messages where the bridge does it
  (`Service.peutModifier`, `peutRetirer`), ❤️ for GroupMe and Mastodon.
- **Replies** (§5.1 bis, `Citation.swift`): a reply's quote line is shown
  above its bubble like Messenger (« X t'a répondu », dimmed quote; a small
  card for a quoted link, a thumbnail for « 📷 Photo »). « Répondre » in the
  message menu sends `reply_to` where the bridge takes it
  (`Service.repondable`, not on a Google SMS/MMS). « Enregistrer » saves a
  message's images into Photos (add-only access, `Enregistrer.swift`).

Not yet: push notifications, stories, voice messages, sending files,
reactions, search, service login (done on desktop or on Android).

## Building

From the PC (the Mac: `ssh macminitc`, Xcode, folder `~/Developer/jasette-ios/`):

```sh
paquets/empaqueter-ios.sh              # .cache/paquets/jasette-<version>-ios.ipa (unsigned)
paquets/empaqueter-ios.sh simulateur   # Jasette.app (Debug) for the simulator
```

The script copies `ios/` to the Mac, waits until no other build is
running (`cargo`, `rustc`, `construire.sh`, `xcodebuild`), then runs
`construire-ios.sh` under `caffeinate -i` (`xcodebuild -jobs 4`). The Xcode
project is generated by **XcodeGen** from `project.yml` (not in git).
Version: the one from `Cargo.toml`; build: the number of commits; displayed as
« 1.0.1 alpha (306) ».

XcodeGen, without sudo, once:

```sh
ssh macminitc 'mkdir -p ~/Developer/jasette-ios/outils && cd ~/Developer/jasette-ios/outils &&
  curl -sSLO https://github.com/yonaskolb/XcodeGen/releases/download/2.46.0/xcodegen.zip &&
  unzip -q xcodegen.zip && rm xcodegen.zip'
```

The `.ipa` is `Payload/Jasette.app` zipped, **unsigned**: AltStore and
SideStore re-sign it with the user's Apple ID.

## Installing (AltStore / SideStore)

1. Install AltStore (altstore.io, with AltServer on a computer) or
   SideStore (sidestore.io, no computer after the first time).
2. Send `jasette-1.0.1-ios.ipa` to the iPhone (Files, AirDrop…),
   then AltStore/SideStore → **My Apps** → **+** → pick the `.ipa`.
3. Open Jasette, enter the server address (Tailscale e.g.) and a code
   from **Réglages > Serveur Jasette > Jumeler un appareil** on an already
   paired app (or `jasette-serveur --jumeler`), compare the verification code.

Apple's limits: with a **free Apple ID**, the app expires after **7 days**
(AltStore/SideStore renew it) and **3 apps** at most installed this way;
with a **paid developer account**, the signature lasts **1 year**.
iOS 16+ also requires enabling **Developer Mode** (Settings >
Privacy & Security).

## Trying it without a real account

`essai/pont-factice` imitates a bridge (conversations, messages, avatars, a
photo, echo of sent messages): nothing leaves the machine.

```sh
# On the PC: macOS arm64 binaries (GOCACHE in .cache/)
(cd ios/essai/pont-factice && GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -o ../../../.cache/ios/essai/pont-factice .)
(cd serveur && GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -o ../.cache/ios/essai/jasette-serveur .)
rsync -a .cache/ios/essai/ macminitc:Developer/jasette-ios/essai/
# On the Mac (~/Developer/jasette-ios/essai):
export JASETTE_DATA=$PWD/donnees JASETTE_PONT=$PWD/pont-factice JASETTE_META=$PWD/pont-factice JASETTE_MCP_PORT=47901
./jasette-serveur --port 47900 --ecoute 127.0.0.1 --services google,messenger,instagram &
./jasette-serveur --jumeler
```

In the simulator, the **Debug** build accepts test arguments (never
compiled into the `.ipa`): `-essaiAdresse 127.0.0.1:47900 -essaiCode 123456`
(pairing without a gesture), `-essaiArret verification`, `-essaiOuvrir m:201`,
`-essaiTexte "…"`, `-essaiEcran reglages`, `-essaiSuppAdresse … -essaiSuppCode …`
(with `-essaiEcran reglages`: pairs an extra server); and `-AppleLanguages "(fr)"`.

```sh
U=<udid> ; xcrun simctl boot $U ; xcrun simctl install $U ~/Developer/jasette-ios/derive/Build/Products/Debug-iphonesimulator/Jasette.app
xcrun simctl launch $U ca.jasette.ios -essaiAdresse 127.0.0.1:47900 -essaiCode 123456
xcrun simctl io $U screenshot ios-liste.png ; xcrun simctl shutdown $U
```

## Push notifications (APNs)

Today (Notifs.swift, Réglages > Notifications, off by default): **local**
notifications only, while the app is connected: in the foreground for
another conversation than the open one, and for about 25 s after leaving
it (a background task keeps the connection, then closes it). Muted,
private and spam conversations never notify. Nothing arrives once the
app has been in the background longer, or when it is closed.

iOS does not let an app keep a connection in the background: the rest
must come from **APNs**. The **Jasette server sends** them **itself**, with
the **user's APNs key (.p8)**, no third-party service. The server side is
done (`serveur/apns.go`, PROTOCOLE.md §11); the app side is still to do.

- **Server** (once): `jasette-serveur -apns-cle AuthKey_XXXXXXXXXX.p8
  -apns-id <Key ID> -apns-equipe <Team ID>` (paid developer account:
  Certificates, IDs & Profiles > Keys > Apple Push Notifications service).
  The key is copied into the server's data folder (0600); never in this
  repository. `jasette-serveur -apns etat` shows the state and the
  registered devices. Without a key, push is simply off.
- **App**: the Push Notifications capability (`aps-environment`
  entitlement: `development` for Xcode builds, `production` otherwise),
  `registerForRemoteNotifications()`, then, after each `{"auth":"ok"}`,
  the frame
  `{"apns":{"jeton":"<device token, hex>","env":"production"|"sandbox","langue":"fr"|"en"}}`
  (answer `{"apns":{"ok":true,"actif":…}}`); `"jeton":""` when the user
  turns notifications off.
- **What the server sends**: for each new incoming message, to each
  registered device that is **not connected** right now (a connected app
  notifies locally; so the app must close its connection when its
  background task ends), with Android's exclusions (private list: nothing
  at all; spam, mute, trash, `large` spaces: nothing), at most one push per
  conversation every 5 s. Payload: `aps.alert` (`title` = conversation
  name, `body` = preview, « Sender : » in a group), `sound: default`,
  `thread-id` = prefixed conversation id, `badge` = conversations notified
  since the last connection, `mutable-content: 1`, and `conv` / `svc` at
  the top level: open `conv` when the notification is tapped.
- An app re-signed by AltStore/SideStore with a free Apple ID **cannot**
  receive push: it needs the paid account (and the app signed with
  the App ID that carries the Push capability), so TestFlight, App Store or ad hoc.
