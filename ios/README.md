# Jasette for iPhone and iPad

A **Jasette Server client**, in SwiftUI (iOS 17+, `ca.jasette.ios`).
iOS cannot run the bridges (background, long sessions):
the app only talks to the user's server, like Android or the desktop
in client mode. Protocol: `serveur/PROTOCOLE.md`.

> Client of a Jasette Server. Push notifications need a signed build (see
> « Push notifications »). App Store: see « App Store » below.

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

Not yet: stories, voice messages, sending files,
reactions, search, service login (done on desktop or on Android).

## Building

From the PC (the Mac: `ssh macminitc`, Xcode, folder `~/Developer/jasette-ios/`):

```sh
paquets/empaqueter-ios.sh              # .cache/paquets/jasette-<version>-ios.ipa (unsigned)
paquets/empaqueter-ios.sh simulateur   # Jasette.app (Debug) for the simulator
paquets/empaqueter-ios.sh appareil     # Jasette.app SIGNED (development), installed on the plugged iPhone
paquets/empaqueter-ios.sh appstore     # Release archive for App Store Connect, SENT to Apple (see « App Store »)
```

The script copies `ios/` to the Mac, waits until no other build is
running (`cargo`, `rustc`, `construire.sh`, `xcodebuild`), then runs
`construire-ios.sh` under `caffeinate -i` (`xcodebuild -jobs 4`). The Xcode
project is generated by **XcodeGen** from `project.yml` (not in git).
Version: the one from `Cargo.toml`; build: the number of commits; displayed as
« 1.0.6 (567) » (`CFBundleShortVersionString` (`CFBundleVersion`)).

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
2. Send `jasette-<version>-ios.ipa` to the iPhone (Files, AirDrop…),
   then AltStore/SideStore → **My Apps** → **+** → pick the `.ipa`.
3. Open Jasette, enter the server address (Tailscale e.g.) and a code
   from **Réglages > Serveur Jasette > Jumeler un appareil** on an already
   paired app (or `jasette-serveur --jumeler`), compare the verification code.

Apple's limits: with a **free Apple ID**, the app expires after **7 days**
(AltStore/SideStore renew it) and **3 apps** at most installed this way;
with a **paid developer account**, the signature lasts **1 year**.
iOS 16+ also requires enabling **Developer Mode** (Settings >
Privacy & Security).

## On a real iPhone, signed (push notifications)

`paquets/empaqueter-ios.sh appareil` builds Jasette.app in Debug **signed
for development** with the paid account (`xcodebuild -allowProvisioningUpdates
DEVELOPMENT_TEAM=424VAJ2F8A CODE_SIGN_STYLE=Automatic`): Xcode's account on
the Mac (Xcode > Settings > Accounts) creates the App ID `ca.jasette.ios`
with Push and the « iOS Team Provisioning Profile » (`aps-environment` =
`development`, from `Jasette/Jasette.entitlements`). Then
`xcrun devicectl device install app` installs it on the iPhone found by
`xcrun devicectl list devices` (the only paired iPhone/iPad, or
`JASETTE_APPAREIL=<identifier or name>`).

- Over ssh the Mac's login keychain is locked (codesign:
  `errSecInternalComponent`): the script asks for the **Mac's session
  password** (`security unlock-keychain`, in a terminal: `ssh -t`). Run it
  from an interactive terminal.
- The iPhone: plugged in (or on the same network) and trusted, **Developer
  Mode** on (Settings > Privacy & Security > Developer Mode, then restart),
  and registered in the account (Xcode does it on the first build when it
  is connected). The first launch may need Settings > General > VPN & Device
  Management > trust the developer.
- `JASETTE_INSTALLER=non paquets/empaqueter-ios.sh appareil`: build only.
- A development build lasts the profile's time (1 year with the paid
  account); its pushes go through APNs' **sandbox** (the app tells the
  server `env: "sandbox"`).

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

**In the app** (`Push.swift`, `Notifs.swift`, Réglages > Notifications, off
by default): while the app is connected, **local** notifications: in the
foreground for another conversation than the open one, and for about 25 s
after leaving it (a background task keeps the connection). At the end of
that task the app **closes its connection properly** (`NWConnection.cancel`:
TLS close_notify and FIN, the task kept 1 s more so that it is written),
since the server pushes only to a device **not connected** (a vanished
connection is seen only after 90 s). Without notifications, the
connection is closed as soon as the app leaves the foreground.

The **Jasette server sends** the rest **itself** through APNs, with the
user's APNs key (.p8), no third-party service (`serveur/apns.go`,
PROTOCOLE.md §11):

- **Server** (once): `jasette-serveur -apns-cle AuthKey_XXXXXXXXXX.p8
  -apns-id <Key ID> -apns-equipe <Team ID>` (paid developer account:
  Certificates, IDs & Profiles > Keys > Apple Push Notifications service).
  The key is copied into the server's data folder (0600); never in this
  repository. `jasette-serveur -apns etat` shows the state and the
  registered devices. Without a key, push is simply off.
- **App**: turning Notifications on asks iOS's permission, then
  `registerForRemoteNotifications()` (again at each launch while on); the
  token comes to `DelegueApp` (`didRegisterForRemoteNotificationsWithDeviceToken`).
  After each `{"auth":"ok"}` (main server and extra servers) and whenever the
  token changes, the frame
  `{"apns":{"jeton":"<hex>","env":"sandbox"|"production","langue":"fr"|"en"}}`.
  No token (simulator without APNs, AltStore/SideStore copy): **no frame**.
  The main server's answer is shown under the switch: « Notifications même
  app fermée : actives », or why not (no APNs key on the server, refused,
  no push entitlement in this copy, waiting for an old server). Turned off:
  `"jeton":""` (kept until a server acknowledges it) and
  `unregisterForRemoteNotifications()`.
- **`env`**: read from the `aps-environment` entitlement of the app's
  `embedded.mobileprovision` (`development` → `sandbox`, `production` →
  `production`). No embedded profile = App Store or TestFlight (Apple
  removes it) → `production`. Simulator → `sandbox`.
- **Entitlement**: `Jasette/Jasette.entitlements` (`aps-environment` =
  `development`) through `CODE_SIGN_ENTITLEMENTS` = `$(JASETTE_DROITS)` in
  `project.yml`. Only a signed build carries it; the unsigned `.ipa` and the
  simulator build are unchanged. An archive exported for ad hoc, TestFlight
  or the App Store gets `production` from Xcode.
- **Received**: `aps.alert` (`title` = conversation, `body` = preview),
  `thread-id` = `conv` = the prefixed conversation id, `badge`. A tap opens
  `conv` (the same path as the local notifications); in the foreground a
  push is not shown (the local notifications already announce). The badge
  goes back to 0 when the app opens; a conversation read removes its
  notifications.
- **Simulator test**: `xcrun simctl push <udid> ca.jasette.ios essai.apns`
  with the payload above (only shown once Jasette is allowed to notify).
- An app re-signed by AltStore/SideStore with a free Apple ID **cannot**
  receive push (no Push capability): it needs the paid account, so
  `empaqueter-ios.sh appareil`, ad hoc, TestFlight or the App Store.

## App Store

The listing, review notes and risks: `AppStore/FICHE.md`.

```sh
paquets/empaqueter-ios.sh appstore                     # archive, export, check, SEND to App Store Connect
JASETTE_ENVOYER=non paquets/empaqueter-ios.sh appstore # archive and export only, nothing sent
```

Run it from an interactive terminal: over ssh the Mac's login keychain is
locked, the script asks for the **Mac's session password** (`ssh -t`,
`security unlock-keychain`, as for `appareil`). On the Mac
(`construire-ios.sh appstore`):

1. `xcodebuild archive`, Release, `-allowProvisioningUpdates
   DEVELOPMENT_TEAM=424VAJ2F8A CODE_SIGN_STYLE=Automatic`: version from
   `Cargo.toml` (`CFBundleShortVersionString`), build = `git rev-list --count
   HEAD` (`CFBundleVersion`, must grow at each upload). Archive kept in
   `~/Developer/jasette-ios/sortie/Jasette-<version>-<build>.xcarchive`.
2. `xcodebuild -exportArchive` with `ExportOptions-export.plist` (`method`
   `app-store-connect`, `destination` `export`, `signingStyle` `automatic`,
   `teamID`): `sortie/appstore/Jasette.ipa`, signed for distribution by the
   App Store profile Xcode's account creates. The script checks its
   entitlements (`aps-environment` must be **production**) and its version;
   otherwise nothing is sent.
3. Unless `JASETTE_ENVOYER=non`: the same export with `destination`
   `upload`: Xcode sends the build to App Store Connect with the account
   connected on the Mac (Xcode > Settings > Accounts). It then shows in App
   Store Connect > TestFlight after processing (a few minutes to an hour),
   ready to attach to the 1.0.x version.

`aps-environment`: `Jasette/Jasette.entitlements` says `development` for
every configuration, because automatic signing signs the archive with the
development profile (a `production` value there would not match it). The
export re-signs with the App Store profile, whose `aps-environment` is
`production`: that is what reaches Apple, and step 2 refuses anything else.

Before the first upload: the App ID `ca.jasette.ios` (with Push) and the
app record in App Store Connect (« + » > New App, bundle `ca.jasette.ios`,
SKU e.g. `jasette-ios`). `Info.plist` declares
`ITSAppUsesNonExemptEncryption = NO` (TLS only); the usage descriptions
(camera, microphone, contacts, adding to Photos, local network) are in
`Info.plist` (French) and `Jasette/{fr,en}.lproj/InfoPlist.strings`.

The app shows only the services its servers announce: Settings › Accounts,
the service pages, New message, the chips, and the settings that name a
service (stories, contacts' notes and photos, avatars) name only served
ones; a reviewer paired with the demo server sees Telegram, Bluesky, IRC,
Matrix, Mastodon, XMPP and Zulip only. No standalone mode, no download link,
no mention of other app stores or platforms.
