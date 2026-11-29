# Snapchat bridge (EXPERIMENTAL) — integration notes

Status: **phase 2 passed once** (2026-11-29, live on the ThinkCentre with a
throwaway account: login, bundle download from Snap, ready, conversations and
decrypted messages). Integrated in the server and every package, but still
**experimental**: hidden behind the clients' "experimental services" toggle.

| | |
|---|---|
| Service id | `snapchat` |
| Display name | Snapchat |
| Colour | `#FFFC00` (black text/icon on it) |
| Conversation prefix (clients) | `p:` (unused so far; the part after it is a UUID) |
| Binary | `jasette-snapchat` (or `JASETTE_SNAPCHAT`) |
| Helper | folder `snapchat-helper/` next to the binary (macOS: `../Resources/snapchat-helper`; or `JASETTE_SNAPCHAT_HELPER`), run with `node` ≥ 22: `JASETTE_NODE`, else the `PATH`, else `node/bin/node` next to the binary, `/usr/local/bin`, `/opt/homebrew/bin`, `/usr/bin`, nvm, `%ProgramFiles%\nodejs` |
| Data | `<data>/snapchat/` (0700) |
| Login | web.snapchat.com window: `__Host-sc-a-auth-session` cookie + the window's user agent |
| Licences | Jasette AGPL-3.0; snapcap-native MIT (`helper/LICENSE-snapcap-native`, shipped as is in `snapchat-helper/` and `vendor/snapcap-native/LICENSE`); Snap's web bundle is **Snap's code**: never shipped, downloaded from Snap on the user's machine (§1 bis) |

## 1. How it works

```
client ──JSON lines──> jasette-snapchat (Go) ──JSON lines──> node snapchat-helper/index.mjs
                         guards, cache,                       snapcap-native (pinned commit
                         states, pace                         39b907cc…, built from source)
                                                              + Snap's web bundle/WASM
```

- `pont-snapchat/*.go`: the bridge. All the safety rules are **enforced
  here** (and again in the helper): see `main.go`'s header.
- `pont-snapchat/helper/`: the Node helper (`index.mjs`, `protocole.mjs`,
  `normaliser.mjs`, `faux.mjs` = offline fake). Its protocol is described
  at the top of `protocole.mjs`.
- `pont-snapchat/helper/preparer.sh`: assembles the shippable
  `snapchat-helper/` folder in `.cache/snapchat/snapchat-helper`
  (`npm ci` from the committed `package-lock.json`, snapcap-native cloned
  at the pinned commit and compiled with the pinned TypeScript, dev
  dependencies pruned). It also patches snapcap so that every place it
  computes `vendor/snap-bundle` reads `SNAPCAP_BUNDLE_DIR` first (5 sites,
  checked). `--out DIR` to put it elsewhere. `--bundle` is **development
  only** (snapcap's own GitHub snapshot of the bundle, to run the helper by
  hand); never use it for packages. Network: github.com and
  registry.npmjs.org only.
- `connexion/jasette-connexion-snapchat.py`: the WebKitGTK login window.

### 1 bis. Snap's web bundle: downloaded from Snap at the first login

`bundle.go`. snapcap runs Snap's own web JS + WASM (kameleon, the chat
engine, Fidelius; ~15 MB). It is fetched **from Snap's own servers, on the
user's machine**, the way a browser opening Snapchat for Web does — never
from snapcap's GitHub copy, never in our packages:

- Only inside `ouvrir()`, i.e. after a `login` with `accepte_risque: true`,
  or a `start` from a saved session that had it. No download otherwise.
- Entry pages `https://accounts.snapchat.com/v2/login` and
  `https://www.snapchat.com/web` (paced like the other calls, ≥ 1.5 s),
  then the scripts/WASM they and their scripts reference, on Snap's hosts
  only (`*.snapchat.com` listed hosts, `cf-st.sc-cdn.net`; redirects
  elsewhere refused), ≥ 250 ms apart, 300 files / 40 MB each / 250 MB in
  all at most. Plus the 11 content-hashed files snapcap's pinned commit
  loads by name (`bundleEpingles`).
- Headers: the login window's User-Agent, an Accept-Language from `LANG`,
  and cookies **only where a browser would send them** (host-only
  `__Host-` cookie to accounts.snapchat.com only; `.snapchat.com` cookies
  to snapchat.com hosts; nothing to the CDN). The cookies are known only
  at login; a later check goes without them (like a logged-out page load).
  Go's client asks for gzip, not Brotli (a small difference from a browser).
- Cache: `<data>/snapchat/bundle/` (0700): `<version>/<host>/<path>`
  (snapcap's layout) and `etat.json` (version, ETags, sizes, last check).
  Version = hash of the asset list the entry pages reference. Checked at
  login/start **at most once a day**; a new version is downloaded beside
  the old one (unchanged content-hashed files reused), then the old one is
  removed. A failed check keeps the version in use. A failed first
  download is not retried at launch within the hour, only on a new login.
- Failures → `state: unavailable` with `reason: bundle_download` (network,
  Snap refused, 429…) or `bundle_incompatible` (Snap no longer serves a
  file snapcap's pinned commit needs: Jasette must be updated). The helper
  gets the folder with `--bundle` (→ `SNAPCAP_BUNDLE_DIR`) and still
  refuses to start if it is incomplete, so snapcap never fetches anything
  by itself.
- Caveat: snapcap's pinned commit matches Snap's build of 2026-05-05. If
  Snap still serves those content-hashed files, fine; numbered chunks from
  a newer build may be mixed in by the crawl (as upstream's own
  `refresh-bundle.sh` does). Phase 2 will tell.

Why build snapcap-native from source: it is **not published on npm** (the
README's `@snapcap/native` 404s). Its source is TypeScript with `.ts`
imports; `preparer.sh` compiles it (`noCheck`, `rewriteRelativeImportExtensions`).

Bridge commands (beyond the usual): see §3. Dev run without Snap:
`JASETTE_SNAPCHAT_FAKE=1 JASETTE_SNAPCHAT_HELPER=$PWD/pont-snapchat/helper jasette-snapchat`
(the helper's offline fake: three conversations, a few messages; in this
mode the bridge does not download Snap's bundle).

## 2. What the server must add (`serveur/`, PROTOCOLE.md)

- Service `snapchat` → binary `jasette-snapchat` / `JASETTE_SNAPCHAT`,
  looked up like the others; data folder `<data>/snapchat/` created 0700.
  Also pass `JASETTE_SNAPCHAT_HELPER` if the helper is not next to the
  binary, and make sure `node` is in the bridge's `PATH` (systemd user
  units often have a minimal `PATH`: document `Environment=JASETTE_NODE=…`).
- Prefix `p:` ↔ `snapchat`.
- Forward `accepte_risque` in `login` untouched. The server must **not**
  add it by itself: it comes from the client after the user ticked the
  warning.
- New states to relay and **keep** (replay to clients that connect later,
  like `unpaired`): `locked`, `relogin_required`, `unavailable`. Each has
  `reason` and a bilingual `text` (show it as is):
  - `locked` (`reason: locked`): Snap said "access temporarily disabled",
    rate limit, lock or ban. Everything stopped; `arret.json` blocks even
    the next launch until a new explicit `login`.
  - `relogin_required` (`reason: auth` | `helper_exit`): cookie refused or
    expired, SSO/attestation failure, or the helper died. Never retried
    automatically.
  - `unavailable` (`reason: node_missing` | `helper` | `bundle_download` |
    `bundle_incompatible` | `bundle_missing` | `instance` | `internal`):
    Node.js missing/too old, helper folder missing, Snap's web bundle could
    not be downloaded / no longer matches snapcap / is incomplete, another
    bridge already holds this account's lock, or (`internal`) the session
    did not open for a reason that is not Snap refusing it (timeout, network
    error, snapcap/bundle bug). With `internal` the login is **kept**
    (`snapcap.json` stays, no `arret.json`): a later explicit `start`
    (user action, or the server's next launch) may try again; the bridge
    never retries on its own.
- Preloading (§5.8) and MCP tools must send `"auto": true`: the bridge
  **ignores** `read` and `typing` with `auto`, refuses `send`/`send_media`
  with `auto`, and does not refresh the list for an `auto` `conversations`.
  Recommendation: keep `snapchat` out of the MCP "send" tool entirely.
- Don't restart the bridge in a loop when it emits one of the three states
  above (that would be an automatic retry). Restart only on user action.
- PROTOCOLE.md §5.4: add the row and a **Snapchat** paragraph (copy §3 here).

## 3. Bridge protocol (for PROTOCOLE.md)

```json
{"svc":"snapchat","cmd":{"cmd":"login","accepte_risque":true,"cookies":{"__Host-sc-a-auth-session":"…","…":"…","jasette_user_agent":"Mozilla/5.0 …","jasette_cookie_hosts":"{\"__Host-sc-a-auth-session\":\"accounts.snapchat.com\"}"},"platform":"snapchat"}}
```

- `login` without `"accepte_risque": true` → `error` (`where: login`) and
  `state: unpaired`; nothing is launched, nothing written. Without the
  session cookie or a `Mozilla/` user agent: same. Success: `paired`,
  `account` (`id: "snapchat"`, `experimental: true`), `state: ready`.
  A new `login` replaces the running session (one per account) and lifts a
  previous stop.
- `hello` carries `experimental: true`.
- `conversations`: from the cache; the list is reread from Snap at most
  every 15 min (20 most recent). Group: Snap type 13. `e2ee: true`.
  `archive` folder: always empty.
- `messages`: **cache only** (what the helper decrypted at start-up: at most
  30 per conversation for the 20 backfill conversations, plus live ones);
  `more` is always `false`: older messages stay in the Snapchat app.
- `send` (4,000 characters), `send_media` (JPEG/PNG/WebP photo only, the
  text as a caption sent right after), `sent` with `tmp_id`; the echo
  `message` carries the same `tmp_id`.
- `read`: only on the user's gesture, only if unread; marks the last
  received message. `typing`: only `on: true` without `auto`, at most every
  5 s per conversation (Jasette's interface does not send it today: keep it
  that way unless the owner decides otherwise).
- Received photos/videos (content types 3 « chat media » and 1 « snap »:
  a photo sent from the phone's chat arrives as a snap): the `message` has
  `text: ""` and `attachments: [{media_id: "<message id>#<n>", key, mime,
  name}]` (`key`: the helper's media reference, JSON, base64 in the JSON;
  the client echoes it in `download`). `download` (only on demand, one at a
  time, paced ≥ 1.5 s) → `media` with `path` (`<media>/pieces/<hash>.<ext>`,
  reused afterwards), `full: true`, `mime`; on failure `media` with
  `error` « Snapchat : impossible d'afficher ce média, ouvrez Snapchat … ».
  How (Snap's web client, mirrored in `helper/media.mjs`): the key and IV
  (AES-256-CBC) are in the end-to-end decrypted content (twice: base64
  strings and raw bytes); the media reference (`contentObject`, or a direct
  CDN `url`) is in the content when present, else in the message's
  MessageContent (`mediaReferenceLists`), read with **one** BatchDeltaSync
  of that conversation (the same call Snap's page makes), matched by time;
  `contentObject` → `https://web.snapchat.com/bolt-http/resolve?co=<base64url>`
  → redirect to Snap's CDN (hosts allowed: `*.snapchat.com`, `*.sc-cdn.net`,
  `*.snapcdn.io`, `*.amazonaws.com`, `storage.googleapis.com`), plain GET
  without cookie or token like Snap's page; ≤ 100 MB; snap zips
  (`media~` + `overlay~`) give the media (overlay dropped). Opening a snap
  in Jasette sends nothing to Snap (no « opened » receipt). Status messages
  (type 7: saved, screenshot…) are not shown. Without a usable reference:
  « 📷 Média Snapchat — ouvrez Snapchat pour le voir ».
- A live message from a conversation without a name (new, non-friend):
  the `conversation` goes out before the message; the list is reread
  (names through `getUsers`) 5 s later, at most once a minute per
  conversation, then `conversations` and the renamed `conversation`.
- Refused (`error`): `react`, `edit`, `retirer`, `delete`, `archive`,
  `create_group`, `ignore`, `stories`, `send_snap`, password or
  code logins, channel commands. `presence` ignored; notes → failed
  `note_result`. `search_messages` is local.
- Snap's bearer lives ~1 h (Snap's page renews it; snapcap never did → a
  401 on BatchDeltaSync after an hour wiped the session). The helper
  (jeton.mjs) renews it at 50 min (checked every minute, at most once per
  50 min; 5 min pause after a failed try) with snapcap's own cookie → SSO
  ticket → auth.initialize path, and hands it to the messaging realm's gRPC
  and the duplex (preparer.sh patches 4 and 6). A call refused with 401 →
  ONE renewal and that call once more; a renewal Snap refuses (no ticket)
  is the genuine `auth` (relogin_required). Never a loop. At start the
  token is always freshly minted from the cookies (nothing to age); the
  token is not written to disk, only the cookies (snapcap.json) are.
- « Nouveau message » (amis.go): `search` = the known conversations plus the
  account's FRIENDS (Snap's friend list, read once at start and with the
  15-minute list refresh), filtered here by display name / username; never
  Snap's user search. A friend's result has their user id; `new`
  (`number` = that id) opens their 1:1 conversation: a known one, otherwise
  the helper does what Snap's web client does (module 56639:
  fetchConversationByParticipants([friend, me]), and only if none,
  createConversation(…, "", ONEONONE, ONEONONE)) → `conversation` with
  `open: true`; `send` then works. A non-friend: `error` (`where: new`).
- « Trouver de nouveaux amis » (amis.go, ported from Ghosties):
  `search_users` {text} = Snap's own user search (snapcap friends.search,
  the web's « Add Friends » box), only on the user's tap (`auto` refused),
  3 to 40 characters, one every 3 s → `users` {query, items: [{id, name,
  username, friend, requested}]}. `add_friend` {number: a user of that
  search} = a friend request (snapcap sendRequest), on a tap, one every 5 s,
  20 a day, never to a friend or twice → `friend_added` {user, ok}.
  `friends` also gives the requests already sent.
- Friend requests received: conversations `ami:<user id>`, `request: true`,
  name = display name, preview « 👋 Voudrait discuter avec vous · @pseudo »
  (the clients' resume modules translate it), photo = the requester's
  Bitmoji (`avatar` event; images.bitmoji.com, like Snap's page, once per
  requester; none → the clients' initials). Read with the list refresh
  (SyncFriends at most every 15 min, Snap's state at start) and when Snap's
  state pushes one (`friend_request` from the helper). `accept` (the user's
  click only) = Snap's accept mutation (snapcap `acceptRequest`, what the
  web's « Accept » sends), then `deleted` for `ami:…` and the friend's 1:1
  conversation opens. « Ignorer » is not sent: the clients put the request
  in Jasette's archives (still acceptable from there); nothing reaches Snap.
  Accepted or withdrawn elsewhere: `deleted` at the next refresh (only a
  full SyncFriends removes a request; a start-up snapshot never does).
  `<data>/snapchat/demandes.json` (0600): requests accepted from Jasette
  (never shown again, even while Snap's state still lists them incoming;
  nor anyone already a friend) and when each pending one was first seen
  (stable time across restarts). Accepted but still not a friend after a
  full sync: kept hidden, one log line (the accept may not have taken).
- `unpair`: forgets `<data>/snapchat/` (session, snapcap store, cache, stop
  marker) without telling Snap.
- Not received (snapcap limits): typing and read events from others,
  reactions, edits, deletions.

Files (0600): `session.json` (user agent, risk accepted + when, backfill
done; **never a cookie**), `snapcap.json` (snapcap's DataStore: the cookie
jar and Snap's web storage — the only place the cookie lives), `cache.json`,
`arret.json`, `.verrou`.

## 4. Clients (`src/`, `android/app/src/`, `ios/`)

- Service entry: id `snapchat`, name Snapchat, colour `#FFFC00`, prefix
  `p:`, marked « Expérimental / Experimental ». Hidden unless the user turns
  on experimental services.
- Before opening the login window, show the warning below with an
  **unticked** checkbox; the « Continuer / Continue » button stays disabled
  until it is ticked. Then send `login` with `"accepte_risque": true`.
  Show it again at every new login.
- Desktop: `jasette-connexion-snapchat.py` (`--snapchat` like the others).
  Android/iOS: a WebView on `https://web.snapchat.com/` doing the same
  (wait for `__Host-sc-a-auth-session` on `accounts.snapchat.com` and a page
  back on `web.snapchat.com` or `www.snapchat.com/web`; send the cookies,
  their hosts and the WebView's user agent). Never a password field.
- States `locked`, `relogin_required`, `unavailable`: show `text` in the
  account row and in a banner over Snapchat conversations; offer only
  « Se reconnecter / Log in again » (which shows the warning again).
- Never send `read` or `typing` without a user gesture; mark `read` only
  when the user opens the conversation.

### In-app warning text

> **Snapchat (expérimental)**
> Jasette n'est pas une application officielle de Snapchat. Les conditions
> d'utilisation de Snap interdisent les clients tiers : votre compte peut
> être limité, verrouillé temporairement ou banni. Utilisez de préférence
> un compte de test. Jasette ne voit jamais votre mot de passe : vous vous
> connectez vous-même sur web.snapchat.com. Les stories ne sont pas prises
> en charge. Si Snapchat refuse l'accès,
> Jasette s'arrête et ne réessaie jamais tout seul.
> ☐ J'ai compris les risques et je veux continuer.

> **Snapchat (experimental)**
> Jasette is not an official Snapchat app. Snap's terms of service forbid
> third-party clients: your account can be limited, temporarily locked or
> banned. Preferably use a test account. Jasette never sees your password:
> you log in yourself on web.snapchat.com. Stories are not supported. If Snapchat refuses access, Jasette stops and
> never retries on its own.
> ☐ I understand the risks and want to continue.

## 5. Packaging (`paquets/`, `flatpak/`, `snap/`, Android, Windows, macOS)

**Done (2026-11-29)** — what was chosen:

| Package | Bridge + helper | Node.js |
|---|---|---|
| `.deb` | `/usr/lib/jasette/jasette-snapchat`, `/usr/lib/jasette/snapchat-helper/`, the login window | **not shipped**: `Recommends: nodejs (>= 22)` (Ubuntu 26.04 has 22.22, Debian 14 too; the packages already need their glibc). Without it: state `unavailable` / `node_missing`. |
| `.tar.gz` | same, next to `jasette`; `installer.sh` swaps `snapchat-helper/` as a whole | not shipped; `installer.sh` and `LISEZMOI.txt` say `sudo apt install nodejs` |
| Windows zip/setup | `jasette-snapchat.exe`, `snapchat-helper\` | not shipped: nodejs.org (the bridge looks in `%ProgramFiles%\nodejs`) |
| macOS | `Contents/MacOS/jasette-snapchat`, `Contents/Resources/snapchat-helper/` (prepared on the PC by `empaqueter-macos.sh`) | not shipped: nodejs.org's `/usr/local/bin/node` or Homebrew's |
| Flatpak | built in the `jasette-ponts` module (`preparer.sh --src`, offline npm cache from `flatpak/node/snapchat-helper-sources.json`, snapcap as a pinned `git` source) | `node22` SDK extension, its `node` copied to `/app/bin/node` (~69 MB) |
| Snap | from `empaqueter.sh`'s build, in `usr/lib/jasette/` | `nodejs` stage-package (core26: 22.x) |
| Android, iOS | nothing (server-only service) | — |

Why not ship Node in the .deb/.tar.gz: the official binary is +29 MB (xz) /
+44 MB (gzip) on every download, for a hidden experimental service, while the
distributions these packages target already have nodejs ≥ 22 (the helper
itself adds ~5 MB). The in-app updaters (`src/maj*.rs`) must replace
`snapchat-helper/` as a whole.

The notes below were the plan.

The binary is pure Go (no CGO, no dependency outside the standard library):
`cd pont-snapchat && go build -o ../.cache/bin/jasette-snapchat .`
It needs, next to it, `snapchat-helper/` from
`pont-snapchat/helper/preparer.sh --out <dest>/snapchat-helper`, and Node ≥ 22.

**Snap's bundle is not packaged** (§1 bis): packages contain only the
binary, `snapchat-helper/` (without `vendor/snapcap-native/vendor/`) and
the login window. Never run `preparer.sh --bundle` for a package.
The bridge needs outgoing HTTPS to Snap's hosts at the first login.

- **.deb**: `jasette-snapchat` in `/usr/lib/jasette/`, the helper in
  `/usr/lib/jasette/snapchat-helper/`, `Recommends: nodejs (>= 22)`
  (Debian/Ubuntu's `nodejs` may be older: then the state says
  « Node.js manquant / missing »; document NodeSource). Add
  `jasette-connexion-snapchat.py` to `SCRIPTS`.
- **.tar.gz**: same layout under `~/.local/lib/jasette/`; the in-app updater
  must replace the `snapchat-helper/` folder as a whole (rename the old one
  to `snapchat-helper.ancien`), not file by file.
- **Flatpak**: add `org.freedesktop.Sdk.Extension.node22` (or `node24`) to
  `sdk-extensions`, and copy its runtime into the app
  (`/usr/lib/sdk/node22/bin/node` → `/app/bin/node`, as the extension's
  docs describe for runtime use; or `install-sdk.sh`) so `node` is in the
  `PATH`. Offline build: generate npm sources with
  `flatpak-node-generator npm pont-snapchat/helper/package-lock.json`; the
  snapcap source as a `git` source pinned to commit
  `39b907cc282cc019a544b4d513ada4fcf658366e`; run `tsc` from the npm
  sources (replicate `preparer.sh` without network). The Go part depends on
  `github.com/andybalholm/brotli`: `flatpak/go/pont-snapchat/sources.json`.
- **Snap (snapcraft)**: a `node` part (`plugin: npm` with
  `npm-node-version: "22.x"`, or `stage-packages`) plus a `dump` of the
  prepared `snapchat-helper/`; `node` must be in the snap's `PATH`.
- **Android**: **server-only service**. Do not embed it in the APK (no
  Node on Android; nodejs-mobile would be a big, fragile addition). The
  Android client shows Snapchat only in Client mode, through the user's
  Jasette server; in Standalone mode, the service is hidden (or greyed out
  with « Nécessite un serveur Jasette / Requires a Jasette server »).
  Nothing to add to `android/build-ponts.sh`. The login WebView (§4) can
  still run on the phone and send the cookies to the server.
- **Windows** (`paquets/empaqueter-windows.sh`): `GOOS=windows` build works;
  ship `snapchat-helper\` next to `jasette-snapchat.exe` and either require
  Node from nodejs.org or bundle `node.exe` (≈ 80 MB) and point
  `JASETTE_NODE` at it. The one-instance lock is an exclusive file there
  (removed on exit; a stale one from a crash is taken over).
- **macOS** (`paquets/empaqueter-macos.sh`): `GOOS=darwin` builds; put
  `snapchat-helper/` in `Contents/MacOS/` next to the binary; Homebrew's
  `node` is not in a GUI app's `PATH`: look in `/opt/homebrew/bin` and
  `/usr/local/bin` (set `JASETTE_NODE`), or bundle `node`. Code-sign `node`
  if bundled (hardened runtime needs `com.apple.security.cs.allow-jit`).
- iOS: nothing (client of the server, like Android).
- Licences: add snapcap-native (MIT, © 2026 codingbutter) and the npm
  dependencies (happy-dom MIT, tough-cookie BSD-3-Clause, tldts MIT, ws
  MIT, entities BSD-2-Clause, webidl-conversions BSD-2-Clause,
  whatwg-mimetype MIT) to the about/credits screen and packages' copyright.

## 6. Known limits and risks (be honest in the UI)

- snapcap brings up Snap's messaging session by entering **every**
  conversation and pumping their history (that is how Snap's own web client
  works and how decryption keys load). The bridge keeps only 20
  conversations × 30 messages from it and never asks for more, but the
  pump itself is snapcap's, not ours.
- Order of the "20 most recent": the order of Snap's `SyncConversations`
  (the web client's left panel); not re-sorted by snapcap.
- Message ids come from the bundle's message record
  (`raw.descriptor.messageId`, a 64-bit server id, the one `read` needs);
  when absent, a content hash (`h…`) is used so dedupe still works, and
  `read` on such a message is local only (nothing sent to Snap).
- Only Snap refusing the session (`auth`: SSO without ticket, 401/403 on
  an explicit call, refused attestation) or a lock (`locked`, incl. 429)
  wipes it. Timeouts, network errors and snapcap bugs during `start` →
  `unavailable`/`internal`, session kept. Background (unhandled) errors
  stop the session only for a lock.
- snapcap's main-realm chat WASM never boots with Snap's current bundle
  (Snap starts it from its web worker; snapcap's messaging uses its own
  realm instead). The log line « chat WASM boot failed … » is expected;
  our build waits 3 s for it instead of 30 s. The line « known snapcap
  noise … setAttribute » is also expected (React's DOM module evaluated in
  snapcap's messaging realm).
- Live push rides Snap's duplex WebSocket (`aws.duplex.snapchat.com`). If
  Snap refuses its handshake, history and sending still work but nothing
  arrives live until the next session start; the bridge logs « réception
  en direct indisponible ». The handshake is sent as browsers send it
  (`Sec-WebSocket-Protocol: snap-ws-auth, <token>` with ", ", Origin
  `https://www.snapchat.com`, no-cache headers). Snap's web client takes
  that token from `state.auth.authToken.token` (module 85997, refreshed
  after 1 h), the same token snapcap passes; cookies `_scid`/`sc_at` are
  ad cookies a real browser does not have either. If the first handshake
  is refused (401), the helper makes **one** more try 20 s later: it takes
  a token the way Snap's page does at load (`POST
  accounts.snapchat.com/accounts/sso?client_id=web-calling-corp--prod`
  with the session cookies, body = token), hands it to the duplex token
  getter, and Snap's client reconnects once. Logs: « réception en direct
  active » or « … refusée ». Never more than these two handshakes and one
  extra SSO request per session. The helper logs a diagnostic of that handshake:
  cookie **names** sent (and which of `sc-a-nonce`, `_scid`, `sc_at` are
  missing), bearer length/shape only, and on refusal the status, a few
  response headers and 300 bytes of body.
- Own user id: learned from our own messages, or guessed as the participant
  common to all conversations; a DM may show "Snapchat" as its name until a
  friend name is known.
- `typing` relies on snapcap's presence path, marked "planned/partial"
  upstream. The helper keeps presence "Away" except during an explicit
  typing pulse.
- Send image is "experimental, not wire-tested" upstream; snaps and
  stories are not exposed at all.
- Snap re-minifies its bundle often: snapcap's module ids and file names
  break. Missing pinned files → `unavailable` / `bundle_incompatible`;
  otherwise the helper fails at login with an internal error, and the
  bridge reports `unavailable`/`internal` (session kept, not retried). Updating = bump the
  pinned commit in `helper/package.json` and the file list
  `bundleEpingles` in `bundle.go`, re-run `preparer.sh`, redo phase 2.

## 7. PHASE 2 — live test checklist (owner, throwaway account)

Prerequisites: a **new throwaway Snapchat account** created on a phone
(not your main one; never linked to your main phone number if avoidable),
added as a friend by a second test account you control; a machine with
Node ≥ 22; `preparer.sh` done (without `--bundle`). Use a residential connection you
normally use, not a VPN or datacenter IP.

1. `cd pont-snapchat && go vet ./... && go test ./...`;
   `cd helper && npm run check && npm test` — all green.
2. `helper/preparer.sh` → `.cache/snapchat/snapchat-helper`, with no
   `vendor/snapcap-native/vendor/snap-bundle/`; `node index.mjs --store
   /dev/null` in it then `{"id":1,"cmd":"hello"}` → `bundle: false`.
3. Login window: `python3 connexion/jasette-connexion-snapchat.py`. Check:
   the yellow banner is visible; Snapchat for Web loads in WebKitGTK (if
   it says the browser is unsupported, retry with
   `JASETTE_SNAPCHAT_AGENT=safari`, then `chrome`, and note which one
   works); you log in yourself (2FA/captcha); the window prints one JSON
   line with `__Host-sc-a-auth-session`, `jasette_user_agent`,
   `jasette_cookie_hosts`, then closes. Save the line to a 0600 file in
   `.cache/` only; delete it at the end.
4. Run the bridge by hand with `JASETTE_DATA=.cache/snapchat/live`,
   `JASETTE_SNAPCHAT_HELPER=.cache/snapchat/snapchat-helper`; send `login`
   **without** `accepte_risque` → refused, nothing launched, **no bundle
   download** (`<data>/snapchat/bundle/` absent). Then with it: first the
   bundle download from Snap (stderr: « nouvelle version … »; a few
   minutes at most) → `<data>/snapchat/bundle/<version>/` (0700) with
   `static.snapchat.com/…/kameleon.077113e1.wasm` and
   `cf-st.sc-cdn.net/dw/e4fa90570c4c2d9e59c1.wasm`, `etat.json` filled;
   then `paired`, `ready`. If you get `bundle_incompatible`: Snap no longer
   serves the files snapcap 39b907cc needs — stop there, note it (snapcap
   must be updated). If login then fails with an internal error, note the
   message: the crawled bundle may not match snapcap.
5. Watch stderr: no cookie or bearer ever printed; snapchat.com calls
   spaced ≥ 1.5 s (`SNAP_NETLOG=1` in the helper's environment shows
   sizes only).
6. `conversations` → ≤ 20 items, names right for the friend; DMs not
   marked as groups; a group (type 13) shows as a group.
7. `messages` on the friend's DM → ≤ 30 recent, texts correct
   (accents, emoji), `from_me` right, no duplicates; `more: false`.
8. From the second account, send a text → a live `message` arrives once.
   Send a photo → a message with one attachment; open it → `download` →
   `media` with a path, the photo shows (see the media checks below).
9. `send` « test Jasette » → `sent ok` and the echo with `tmp_id`; check on
   the phone that it arrived, once. `send_media` a JPEG → arrives on the
   phone (upstream: not wire-tested).
10. `read` on the DM after a new incoming message → the phone shows "Opened"
    for it; with `"auto":true` → nothing on the phone.
11. `typing` `on:true` → phone shows typing (may not work: note it).
12. Quit (`quit`), relaunch the bridge → `start` from the saved store,
    `ready` without the window, no second backfill (`backfill_fait`), no
    duplicate messages, and **no bundle request** (checked < 24 h ago).
    Then set `verifie` in `bundle/etat.json` to 0 and relaunch: only the two
    entry pages are fetched, same version kept.
13. Launch a second bridge on the same `JASETTE_DATA` → `unavailable`
    (`instance`).
14. Lock drill (no real lock needed): in the Snapchat app, log out "all
    devices" (or change the password) → within the next call the bridge
    must emit `relogin_required`, write `arret.json`, delete
    `snapcap.json`, and relaunching the bridge must **not** reconnect.
15. Leave it running 24–48 h with light use (a few messages a day). Any
    `locked` or a warning e-mail/in-app notice from Snap = stop the
    experiment; note the time and what was being done.
16. `unpair` → `<data>/snapchat/` emptied. In the Snapchat app, check
    Settings > Devices / login history; remove the session.
17. Clean up: delete the saved login line, `.cache/snapchat/live`, and the
    window's profile `~/.local/share/jasette/connexion-snapchat` if wanted.

Write down per step: OK / KO / notes, the snapcap commit, the bundle version (`etat.json`),
the user agent used. Only after a clean run (and ideally a second account,
a week later) consider showing Snapchat to anyone else.
