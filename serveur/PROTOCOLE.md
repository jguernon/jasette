# Jasette server protocol (version 1)

The server (`jasette-serveur`) holds the services' sessions and launches
their bridges. The user's devices (desktop, Android) connect to it
for one or more services. This document describes everything a client needs to
know. The client-side reference is `src/distant.rs` (Rust).

## 1. Transport

- TCP, port **47800** by default (`--port`). The address entered by
  the user is `host`, `host:port` or `[ipv6]:port`.
- **TLS 1.3** only. The certificate is **self-signed** (ECDSA P-256),
  created on first launch and kept. The client uses **no** certificate
  authority and does not check the host name: it pins the fingerprint.
- **Fingerprint** = SHA-256 of the leaf certificate **encoded in DER**, in
  **lowercase** hexadecimal (64 characters). Example:
  `468e2bbec1c879a076bf15d769a2dead300b4a4897ec60d7c2f92b50bf2a42f4`.
  `jasette-serveur --empreinte` prints it.
- SNI: the client may send `jasette-serveur` (the server ignores it).
- **Frames**: one JSON line (UTF-8) per message, terminated by `\n`, in
  both directions. No other framing. Maximum line size:
  4 MiB towards the server; the client must accept at least 8 MiB.
- An unknown field is ignored, on both sides.

In Kotlin: an `X509TrustManager` that computes
`MessageDigest.getInstance("SHA-256").digest(chain[0].encoded)` and compares it to
the pinned fingerprint (or records it, at the pairing verification
step); `SSLContext.getInstance("TLSv1.3")`; and a `HostnameVerifier`
is unnecessary since an `SSLSocket` is opened directly.

## 2. Greeting

As soon as the TLS handshake is done, the server sends:

```json
{"jasette":"serveur","version":1,"nonce":"<base64 standard de 32 octets>"}
```

(`nonce`: 32 bytes in standard base64.)

The client answers with **one** frame: `jumeler` (§3) or `auth` (§4). The
server disconnects if it has received nothing within **20 s**.

Errors, at this stage, all have the following form, followed by
closing:

```json
{"erreur":"code|jeton|limite|trame|interne","texte":"message lisible, en français"}
```

(`texte`: a human-readable message, in French.)

## 3. Pairing

### 3.1 Server side

`jasette-serveur --jumeler` prints, for example:

```
Code de jumelage : 219 229
Vérification     : 388 261
Valable jusqu'à 12:15:51 (un seul appareil).
```

- The **code** has 6 digits. It is valid for **10 minutes** and **a single**
  successful pairing. After **5** wrong proofs, it is cancelled. It is kept in
  `<data>/serveur/jumelage.json` (0600), so that the command works
  whether the server is running or not, and the running server sees it immediately.
  A new `--jumeler` replaces the previous code.
- The server also limits attempts to **10 per IP address over 10 minutes**
  (failed pairings and authentications). Beyond that: `{"erreur":"limite"}`.
  Each failure is answered after 1 s.

### 3.2 Why a verification code

A 6-digit code is too short for a proof that depends on it to
withstand an offline exhaustive search: an intermediary who
received such a proof would recover the code in a fraction of a second.
The client must therefore send **nothing** that depends on the code before being sure
of the certificate.

The **verification code** binds the code to the certificate's fingerprint:

```
verification = SHA-256( "jasette/1/verification|" + code + "|" + empreinte )
               → first 4 bytes, unsigned big-endian integer, modulo 1,000,000,
                 written as 6 digits (leading zeros)
```

(`code` = the 6 digits without spaces; `empreinte` = lowercase hexadecimal fingerprint.)

The server prints it with the code, for **its** fingerprint. The client
computes it with the fingerprint **it sees**, before sending anything.
An intermediary must present its certificate before knowing the code:
it has only a one-in-a-million chance of landing on the same verification
code. The user compares the two numbers (or enters both,
and the client compares them itself).

### 3.3 Client-side flow

1. **Verify.** Open a TLS connection without pinning, record the
   fingerprint `E`, read the greeting, close. Compute
   `verification(code, E)` and display it: « Le serveur affiche-t-il
   388 261 ? » (Does the server show 388 261?). Send nothing.
2. If the user confirms, **pair** on a new connection,
   requiring fingerprint `E` (reject any other certificate). Read the greeting:
   server nonce `NS` (the base64 string as is). Draw 32 random
   bytes, in standard base64: `NC`. Send:

   ```json
   {"jumeler":{"nom":"Pixel de Jonathan","nonce":"<NC>","preuve":"<hex>"}}
   ```

   with

   ```
   preuve = HMAC-SHA256( key = code (6 ASCII bytes),
                         message = "jasette/1/client|" + E + "|" + NS + "|" + NC )
   ```

   in lowercase hexadecimal. `nom`: the device name (60 characters at
   most); if it is already taken, the server appends « (2) », « (3) »…
3. Response on success:

   ```json
   {"jumele":{"jeton":"<jeton>","nom":"<nom retenu>","preuve":"<hex>"}}
   ```

   The client checks the server's proof:
   `HMAC-SHA256(code, "jasette/1/serveur|" + E + "|" + NS + "|" + NC)`. If
   it is wrong, it discards the token.
   Failure: `{"erreur":"code","texte":"code de jumelage invalide ou expiré"}`.
4. The client keeps **address, fingerprint E, token, name** (the token like a
   password: encrypted storage on Android). The server keeps only the
   SHA-256 of the token.

The server checks the proof with **its own** fingerprint: an intermediary
relaying the frame of a deceived client would fail, and the attempt would count.

## 4. Authentication

On a pinned connection (certificate ≠ stored fingerprint → refuse, and
tell the user: « le certificat du serveur a changé ; s'il a été
réinstallé, jumelez de nouveau » (the server's certificate changed; if it was
reinstalled, pair again)), after the greeting:

```json
{"auth":{"jeton":"<jeton>"}}
```

Responses:

```json
{"auth":"ok","nom":"Pixel de Jonathan","services":["google","messenger","instagram"]}
{"erreur":"jeton","texte":"appareil inconnu ou révoqué : jumelez-le de nouveau"}
```

`services`: those this server runs (`--services`), in the order
`google`, `messenger`, `instagram`, `whatsapp`, `signal`, `x`, `telegram`,
`bluesky`, `discord`, `reddit`, `linkedin`, `imessage`. The last nine are **optional**: the server only launches them if their
binary is present (`jasette-wa`, `jasette-signal`, `jasette-x`,
`jasette-telegram`, `jasette-bluesky`, `jasette-discord`, `jasette-reddit`, `jasette-linkedin`,
`jasette-imessage`, see §5.4); otherwise
they are simply absent from the list. `imessage` is **macOS only** and
**never served by default**: only when named in `--services` (for example
`--services imessage` on a Mac that serves iMessage alone); elsewhere the
server omits it with a log line. The client only shows the
services in this list. After `ok`, the connection switches to the §5 regime,
with no time limit.

Revocation: `jasette-serveur --appareils` lists the devices,
`--revoquer <nom>` removes one; if it is connected, it is disconnected within
3 seconds, and its later connections receive `{"erreur":"jeton"}`.

## 5. Multiplexing

### 5.1 Commands (client → server)

```json
{"svc":"google","cmd":{"cmd":"messages","conv":"123","count":30}}
```

`svc`: `google`, `messenger`, `instagram`, `whatsapp`, `signal`, `x`, `telegram`, `bluesky`, `discord`, `reddit`, `linkedin` or `imessage`.
`cmd`: exactly the command one would write on the bridge's standard input
(see the header of `pont/main.go`, `pont-meta/main.go`, `pont-wa/main.go`,
`pont-signal/main.go`, `pont-x/main.go`, `pont-telegram/main.go`,
`pont-bluesky/main.go`, `pont-discord/main.go`, `pont-reddit/main.go`, `pont-linkedin/main.go` and `pont-imessage/main.go`). Particulars:

- `{"cmd":"quit"}` is **ignored**: the bridge belongs to the server.
- `{"cmd":"delete","conv":"<id>"}`: deletes the conversation (§5.6).
- `{"cmd":"create_group","members":[…],"name":"…"}`: creates a group (§5.6 bis).
- `send_media`: `path` must be a path **returned by an upload** (§6.2);
  any other path is refused.
- Service not offered, or bridge restarting: the server answers
  this client alone with an error event:
  `{"svc":"google","ev":{"ev":"error","where":"serveur","text":"…"}}`.

### 5.2 Events (server → client)

```json
{"svc":"google","ev":{"ev":"message","item":{…}}}
```

`ev`: exactly the bridge's line. Every event from every bridge goes to
**all** connected clients, including responses to another client's
commands. One exception: the `media` response to a `download` only goes
to the devices (all connections of the same token) that requested it
less than 15 min ago; if nobody is waiting for it, it goes to everyone.

**Priority.** For each client, events and responses (pong,
errors, `depose`, `mcp`, `apercu`) **always go before** file
chunks (`fichier`, §6.1); those have a capped rate (4 MB/s per
client) and the TCP send buffer is small (256 KiB): a message never waits
for more than one chunk. Above 1 MB/s on average over 10 s towards a
device, the server log says so, one line per minute at most:
`appareil "…" : 4.8 Mo/s envoyés sur 10 s (fichiers/discord 97 %, discord/messages 2 %, …)`
(service and kind of event only, never content).

**Replay.** Right after `{"auth":"ok"}`, the server first sends the
marks (`{"marques":{…}}`, §5.5), then, for each service, the last
known state, in this order and if they exist: `hello`,
`state`, `account`, `avatar_moi`, `note_moi` (§5.12), `api` (Telegram: application set or
not), `qr` (only while linking),
`pair_code` (WhatsApp, only while linking by code),
`login_step` (Telegram, only while waiting for the code or the password),
`history_pin` (only if it is waiting for a PIN: `{"needed":true}`), then the
last kept `conversations` lists (inbox, then archives:
§5.8), then online presence (§5.10) and contacts' notes
(`notes`, §5.12), and contacts' stories (`stories`, §5.15). The kept `qr` and
`pair_code` (and `login_step`) are forgotten as soon as `paired`, `state` `ready` or
`unpaired` arrives, or if the bridge stops; a `pair_code` replaces the `qr` (the
WhatsApp bridge then stops showing QR codes). A client
that adds a service along the way can request this replay again:

```json
{"rejouer":"messenger"}
```

**Dead bridge.** If a bridge stops, the server restarts it (progressive
wait from 1 s to 60 s) and immediately broadcasts
`{"svc":…,"ev":{"ev":"state","state":"reconnecting"}}`; the restarted bridge
then sends `hello` then its state. The client never sees `pont_ferme`.

### 5.3 Heartbeats

- The server sends `{"ping":<nombre>}` every **25 s**; the client
  answers `{"pong":<le même nombre>}` (the same number).
- The client can also send `{"ping":n}`; answer `{"pong":n}`.
- The server disconnects a client from which it has received nothing for **90 s**; the
  client must do the same (no line for 90 s → connection lost).
- A client that is too slow (8192 pending events) is disconnected; it
  reconnects and receives the replay.
### 5.4 Logging in to WhatsApp, Signal, X, Telegram, Bluesky, Discord, Reddit and LinkedIn; iMessage

These eight bridges speak the same protocol as the others (same commands
`conversations`, `messages`, `send`, `send_media`, `react`, `read`,
`download`, `new`, `search`, `search_messages`, `unpair`…, same
events `hello`, `state`, `account`, `avatar`, `avatar_moi`,
`conversations`, `message`, `sent`, `media`, `typing`, `error`…). Only
the linking differs. States: `connecting`, `pairing`, `ready`,
`reconnecting`, `unpaired`.

| Service | Binary | Data (0700) | Linking |
|---|---|---|---|
| `whatsapp` | `jasette-wa` (or `JASETTE_WA`) | `<data>/whatsapp/` | QR or 8-character code |
| `signal` | `jasette-signal` (or `JASETTE_SIGNAL`) | `<data>/signal/` | QR (linked device) |
| `x` | `jasette-x` (or `JASETTE_X`) | `<data>/x/` | x.com cookies + X Chat code |
| `telegram` | `jasette-telegram` (or `JASETTE_TELEGRAM`) | `<data>/telegram/` | number + code (+ password), or QR |
| `bluesky` | `jasette-bluesky` (or `JASETTE_BLUESKY`) | `<data>/bluesky/` | handle + app password |
| `discord` | `jasette-discord` (or `JASETTE_DISCORD`) | `<data>/discord/` | QR (Discord app), or token |
| `reddit` | `jasette-reddit` (or `JASETTE_REDDIT`) | `<data>/reddit/` | reddit.com cookies (login window) |
| `linkedin` | `jasette-linkedin` (or `JASETTE_LINKEDIN`) | `<data>/linkedin/` | linkedin.com cookies (login window) |
| `imessage` | `jasette-imessage` (or `JASETTE_IMESSAGE`), macOS only | `<data>/imessage/` | none: the Mac's Messages account; two macOS permissions |

The binaries are looked up like the others: environment variable,
`--bin`, next to `jasette-serveur`, then the `PATH`. The server creates the
data folder as 0700 before launching the bridge.

**WhatsApp** (linked device, like WhatsApp Web):

```json
{"svc":"whatsapp","cmd":{"cmd":"pair"}}
{"svc":"whatsapp","cmd":{"cmd":"pair_phone","number":"+15145551234"}}
```

- `pair` → `state: pairing`, then renewed `{"ev":"qr","code":"…","data":"…"}`
  (same text in `code` and `data`), to display as a QR code and
  scan in WhatsApp (Linked devices).
- `pair_phone` (number with the country code) → `{"ev":"pair_code","code":"ABCD-EFGH"}`,
  to type on the phone (Link with phone number). QR codes stop.
- Success: `paired`, then `account`, `state: ready`. Failure or timeout
  (10 min): `error` (`where`: `pair` or `pair_phone`) and `state: unpaired`.
- `login` is refused (error); `archive` (`conv`, `archived`) is specific to
  WhatsApp.

**Signal** (linked device, like Signal Desktop):

```json
{"svc":"signal","cmd":{"cmd":"pair"}}
```

- → `state: pairing`, then `{"ev":"qr","code":"sgnl://linkdevice?…","data":"…"}`,
  renewed on expiry; to scan in Signal (Settings > Linked
  devices). A new `pair` starts over with a new code.
- Success: `paired`, then `account`, `state: ready`. Failure: `error`
  (`where`: `pair`) and `state: unpaired`. No old history: only
  messages received after linking. `typing` (`conv`, `on`) is accepted.

**X** (XChat direct messages, encrypted):

```json
{"svc":"x","cmd":{"cmd":"login","cookies":{"auth_token":"…","ct0":"…","twid":"u%3D…"},"pin":"1234"}}
```

- `cookies`: those of x.com after logging in through the login window
  (`auth_token` and `ct0` required, `twid` recommended). `pin`: the 4-digit
  X Chat passcode (it can also come in the cookies under the
  name `jasette_pin`). **A single attempt per `login`**: X locks X Chat
  after a few wrong codes.
- → `state: pairing`, then `paired`, `account`, `state: ready`; failure:
  `error` (`where`: `login`) and `state: unpaired`. `pair` is refused.
- The cookies and the code only travel in the command; the server never
  writes them to its logs.

**Telegram** (one more session of the account, like Telegram Desktop):

Telegram requires the `api_id` and `api_hash` of an application registered by
the user on https://my.telegram.org. The bridge takes them from
`JASETTE_TELEGRAM_API_ID` and `JASETTE_TELEGRAM_API_HASH`, otherwise from
`<data>/telegram/api.json` (0600), which it writes when a command
brings them. No default value. `{"ev":"api","set":true|false}` says whether they
are set (replayed).

```json
{"svc":"telegram","cmd":{"cmd":"api","api_id":"123456","api_hash":"<32 hex>"}}
{"svc":"telegram","cmd":{"cmd":"login","number":"+15145551234"}}
{"svc":"telegram","cmd":{"cmd":"login_code","code":"12345"}}
{"svc":"telegram","cmd":{"cmd":"login_password","password":"…"}}
{"svc":"telegram","cmd":{"cmd":"pair"}}
```

- `login` → `state: pairing`, then `{"ev":"login_step","step":"code","via":"app|sms|call|email"}`.
- `login_code` → success, or `{"ev":"login_step","step":"password","hint":"…"}`
  (two-step verification). A wrong code or password: `error`
  (`where`: `login_code`, `login_password`) then the same step, with
  `"retry":true`.
- `pair` → `{"ev":"qr","code":"tg://login?token=…","data":"…"}`, renewed;
  to scan in Telegram (Settings > Devices > Link Desktop Device).
  May then ask for the password (`login_step`).
- `login` and `pair` also accept `api_id` and `api_hash`.
- Success: `paired`, then `account`, `state: ready`. Failure: `error` and
  `state: unpaired`.
- `archive` (`conv`, `archived`): Telegram's archives. The ids:
  `u<n>` (person), `g<n>` (basic group), `c<n>` (channel or
  supergroup); a message: `<thread>/<number>`.
- The password and the code only travel in the command; the server never
  writes them to its logs.

**Bluesky** (direct messages only, `chat.bsky.convo.*` through the account's
PDS and the `did:web:api.bsky.chat` relay):

```json
{"svc":"bluesky","cmd":{"cmd":"login","number":"nom.bsky.social","password":"xxxx-xxxx-xxxx-xxxx"}}
```

- `number`: the handle (or the email, or the DID); `password`:
  an **app password** with access to direct messages (Bluesky:
  Settings > Privacy and security > App passwords, checkbox
  « Allow access to your direct messages »). An app password without
  this access is refused with an error that explains it.
- Success: `paired`, `account`, `state: ready`. Failure: `error`
  (`where`: `login`) and `state: unpaired`.
- The bridge keeps only the tokens (`accessJwt`, `refreshJwt`) in
  `<data>/bluesky/session.json` (0600) and refreshes them; never the
  password. Updates: `chat.bsky.convo.getLog` every 5 seconds.
- No attachments (`send_media` answers with an error), no
  archives at Bluesky (Jasette's own, §5.5). The ids: the Bluesky
  conversation's; a message: `<conversation>/<id>`. `search` results
  have the person's DID as id (to pass to `new`).

**Discord** (direct messages, private groups and server channels; one more
session of the account, which presents itself as the web client, through
mautrix-discord's modified discordgo):

```json
{"svc":"discord","cmd":{"cmd":"pair"}}
{"svc":"discord","cmd":{"cmd":"login","token":"…"}}
```

- `pair` → `state: pairing`, then `{"ev":"qr","code":"https://discordapp.com/ra/…","data":"…"}`,
  to scan in the Discord app on the phone (Settings → Scan QR
  Code); renewed on expiry (three codes at most). Once scanned:
  `{"ev":"qr_scanned","name":"…"}` (to confirm on the phone; not
  replayed). Refused on the phone: `error` (`where`: `pair`) and
  `state: unpaired`.
- `login`: the account token, pasted by hand (`token`, or `password`).
  A bot token (`Bot …`) is refused.
- Success: `paired`, `account`, `state: ready`. Failure: `error`
  (`where`: `pair` or `login`) and `state: unpaired`. A token revoked
  later (password changed, device logged out): `error` then
  `state: unpaired`.
- The bridge keeps the token in `<data>/discord/session.json` (0600);
  the server never writes it to its logs. `unpair` also logs
  the session out at Discord.
- The ids: the private channel's (snowflake); a server channel:
  `g<guild>:<channel>` (so `d:g<guild>:<channel>` in the marks and in
  the clients); a message: its snowflake.
  `search` results (friends and people from known conversations, without
  a request) have the person's Discord id as id (to pass to `new`).
  `search_messages` only searches messages seen since the
  bridge was launched.
- **Servers** (§5.13): the text and announcement channels I can see
  (permissions computed from my roles), taken from READY and the events
  that follow (server joined or left, channel created, edited, deleted,
  my roles changed), **without REST requests** and **without « lazy
  guild » subscription (op 14)**. They arrive in the `conversations` list after
  direct messages (200 at most), with `large`, `kind: "server"`,
  `parent: "g<guild>"`, `parent_name`, `section`, `section_order`,
  `order`, `announce` (announcement channel), `read_only` (no permission
  to write) and `mentions` (`mention_count` from the `read_state`). 150 channels
  at most per server, 2000 in total. No channel image, no « … ».
  A channel without a read state is taken as read. **No history** until
  the user opens it (`messages`: a page of 50 at most);
  the last message and unread counts come from READY (`last_message_id`,
  without text: the preview stays empty) and from the messages the gateway
  pushes on its own. Discord does not push everything for very large
  servers without op 14: those channels update when opened.
  `send`, `send_media`, `react`, `read` and `typing`: the same path as for
  a direct message. Messages carry `mentions_me` (`@me`,
  `@everyone`, `@here`, one of my roles) and `reply_to_me`.
- Discord forbids « self-bots »: the bridge only acts on command,
  spaces out its requests (400 ms at least) and the server preloads less of it
  (§5.8). No archives at Discord (Jasette's own, §5.5); 10 MB at
  most per sent file.
- **Attachments** (`download`): for display, a WebP **thumbnail**
  (1024 px wide and 2048 high at most, through the
  `media.discordapp.net` proxy with `width`, `height`, `format=webp`, the
  address signature kept) as soon as the image is larger or weighs more than
  300 KiB; GIFs, videos, sounds and documents: the original. An image's
  original only on request: `{"cmd":"download",…,"full":true}` (open
  full size, save). The `media` response carries `full` (true: it is
  the original; the other bridges only send originals, without this field).
  At most 3 downloads at a time, one per file (a single
  `media` response for all who are waiting for it), at the CDN's pace (150 ms
  between requests). Thumbnails: `<media>/pieces/<hash>-v.webp`.

**Reddit** (Reddit chat: conversations, private groups and subreddit
chats; Reddit chat is a Matrix server, `matrix.redditspace.com`,
which the bridge speaks with mautrix-go like the web client):

```json
{"svc":"reddit","cmd":{"cmd":"login","cookies":{"reddit_session":"…","csrf_token":"…","token_v2":"…","loid":"…"},"platform":"reddit"}}
```

- `login`: the reddit.com cookies, as returned by the login
  window (`connexion/jasette-connexion-reddit.py` on desktop, a WebView
  on Android: `https://www.reddit.com/login/`, then `/chat/`).
  `reddit_session` is required. The bridge derives the **chat token** (a JWT)
  from it via `POST https://www.reddit.com/svc/shreddit/token` (`csrf_token`,
  browser headers), otherwise via the `/chat/` page (`token_v2` cookie).
  The token is used as `Bearer` on Matrix; the Matrix id is
  `@t2_<id>:reddit.com`. It is refreshed one hour before it expires,
  or on a 401 / `M_UNKNOWN_TOKEN`. Cookies refused or session lost:
  `error` (`where`: `login`) and `state: unpaired`.
- Success: `paired`, `account`, `state: ready`.
- The bridge keeps the useful cookies and the token in
  `<data>/reddit/session.json` (0600; folder 0700), and the known state
  of rooms in `<data>/reddit/salons.json`. None of this is written
  to the logs. `unpair` forgets the session on this machine without
  calling `/logout` (the reddit.com web session stays the same).
- The ids: the Matrix room's (`!…:reddit.com`, so `r:!…:reddit.com`
  in the clients); a message: its `event_id` (`$…`). Attachments:
  `media_id` = the `mxc://…` URI (downloaded through
  `/_matrix/media/v3/download`, which redirects to `i.redd.it`; on a 401,
  403 or 404, a second time through `/_matrix/client/v1/media/download`
  with the same Bearer).
- **Photos**: Reddit's Matrix server provides none (neither
  `avatar_url` in `m.room.member`, nor profile). The bridge asks
  reddit.com for them, like the web client: people through
  `POST /svc/shreddit/graphql` (`ChatRedditors` operation, `t2_…` ids,
  CSRF token and cookies; 25 people at most per request),
  subreddits through `GET /r/<name>/about.json` (`community_icon`, otherwise
  `icon_img`). Only for the people in one-to-one conversations in the
  list (first 60), the authors of loaded messages in a group or
  a room, and me; each person or subreddit **once a day at
  most** (cache `<data>/reddit/photos.json`, 0600, « no photo »
  included); **10 requests per minute at most**; after a refusal, a pause
  of 5 min that doubles up to 1 h. They arrive through `avatar` (one-to-one
  conversation; `sr:<name>` for a subreddit), `sender_avatar` and `avatar_moi`.
  The log gives a summary (Info) per request, without address or token.
- Kinds of rooms (`com.reddit.chat.type` state): `direct` and
  `reddit_titled_direct` → one-to-one conversation; `private_group` → group;
  `reddit_modmail` (a subreddit's moderation mail: join
  request, exchange with the team) → group in the inbox,
  since it is a conversation awaiting a reply, not a public room;
  **subreddit chat** → `large`, `kind: "subreddit"`,
  `parent: "sr:<lowercase subreddit name>"`, `parent_name: "r/<Name>"`
  (§5.13), never in the inbox. Recognizing subreddit
  chats is **assumed** (type containing `subreddit`, `community`,
  `channel` or `public`, or a `com.reddit.*` state that names a subreddit):
  an unknown type is noted once in the log
  (« type de salon Reddit peu connu »).
- **Message requests** (invitations, and Reddit's own `peek`
  section): in the list with `request: true` and the preview « Demande de
  message ». `{"cmd":"accept","conv":…}` joins the room (the sender
  sees it); `{"cmd":"ignore","conv":…}` hides a one-to-one conversation
  (`com.reddit.hidden_chat`, without telling the sender) or leaves a
  group. Replying (`send`) also accepts. Requests marked as spam
  (`com.reddit.invite_spam_status`) and hidden conversations are not there.
- Commands: `conversations` (200 conversations, 300 rooms at most),
  `messages` (a page of 50 at most; older ones through `before`), `send`
  (10,000 characters; `reply_to`: threaded `m.thread` reply like the
  web client), `send_media` (**images only**: JPEG, PNG, GIF, WebP;
  20 MB, 100 MB for a GIF; the text goes as a separate message), `react`,
  `read` (only on user action, and only if unread), `download`, `new`
  (opens a known conversation; a new conversation or a group is
  started in Reddit), `search` (known conversations),
  `search_messages` (messages seen since launch).
- **Reactions**: Reddit only accepts its palette of images; the bridge maps
  about forty common emojis (👍 ❤️ 😂 😮 😢 😡 🔥 🎉 …)
  and refuses the others with `error` (`where`: `react`) « Reddit n'a pas
  cette réaction : sa palette est fixe ». Reactions on history
  messages are not loaded (only those seen live). Received reactions are rendered as emoji when
  possible, otherwise by the image's name.
- Clearly refused (`error`): `edit` (Reddit does not edit a sent
  message), `create_group`, `archive`, `delete`, notes (`note_set` →
  failed `note_result`). `typing` and `presence` are ignored: the bridge
  **never sends** « typing » or presence; it receives those of
  others (`typing`, except in a subreddit chat).
- Caution: Chrome user agent, 350 ms at least between two REST requests,
  unfiltered `/sync` with `set_presence=offline`, **no history
  catch-up** (one page when opening), no automatic action. No
  archives at Reddit (Jasette's own, §5.5).

**LinkedIn** (messaging only; the bridge speaks linkedin.com's
`voyagerMessagingGraphQL` web API and `realtime` stream with
linkedingo, the mautrix-linkedin library; pure Go, no CGO):

```json
{"svc":"linkedin","cmd":{"cmd":"login","cookies":{"li_at":"…","JSESSIONID":"\"ajax:…\"","bcookie":"…","jasette_user_agent":"Mozilla/5.0 …"},"platform":"linkedin"}}
```

- `login`: the linkedin.com cookies, as returned by the login
  window (`connexion/jasette-connexion-linkedin.py` on desktop, a
  WebView on Android: `https://www.linkedin.com/login`, until
  `li_at` and `JSESSIONID` exist outside the `/login`, `/checkpoint`
  and `/uas/` pages). `li_at` and `JSESSIONID` are required; the other
  linkedin.com cookies are kept as is. `jasette_user_agent` (optional)
  is not a cookie: the window's browser user agent, which the bridge
  reuses (with a Chrome's `Sec-Ch-Ua*`) to look like the same
  session. The bridge checks the account (`/voyager/api/me`): refusal →
  `error` (`where`: `login`) and `state: unpaired`.
- Success: `paired`, `account` (`id`: the `ACoAA…` profile id),
  `state: ready`. Session closed by LinkedIn (cookies cleared, 401):
  `error` (`where`: `login`) and `state: unpaired`.
- The bridge keeps the cookies (renewed by LinkedIn), the profile, the user agent
  and the sync token in `<data>/linkedin/session.json`
  (0600; folder 0700), and the known list in
  `<data>/linkedin/convs.json`. None of this is written to the
  logs. `unpair` forgets the session on this machine without calling
  `/uas/logout` (the linkedin.com web session stays the same).
- The ids: the URN's own part (`urn:li:msg_conversation:(urn:li:fsd_profile:<me>,<id>)`
  → `<id>`, so `l:2-…` in the clients; a message: likewise with
  `msg_message`). A URN of another form keeps the whole URN. Attachments:
  `media_id` = `<message id>#<rank>`, `key` = a JSON object
  (address, thumbnail, conversation, message, time, rank), never `null`.
- List: at launch, what changed since the last sync
  token (one request); the first time, two more pages of 20,
  spaced out. An older page is read when `conversations` asks for more
  than what is known, at most once every two minutes. LinkedIn's
  categories: `ARCHIVE` → `archived` (`archive` folder),
  `SPAM` → absent, `INMAIL`: the InMail's subject precedes its text.
- **Message requests** (`PENDING` state, with no message from me):
  `request: true`, preview « Demande de message · … ». LinkedIn has no
  separate « accept » gesture: `accept` moves it into Jasette's inbox,
  and `send` accepts it at LinkedIn (`ACCEPTED`, like the website); `ignore`
  hides it in Jasette only (`deleted`), without telling LinkedIn or
  the sender; a new message brings it back.
- Commands: `conversations`, `messages` (a page of 20 at most; older
  ones through `before`, via LinkedIn's cursor), `send` (8,000
  characters; `reply_to`: quoted reply like the website), `send_media`
  (photo, video, file; 20 MB; the text goes with it), `react`, `read`
  (only on user action, and only if unread), `download` (`full`:
  the original; otherwise the ~1024 px thumbnail for an image; an
  expired address is renewed by re-reading the message), `new` (opens a
  known conversation; a new one is started in LinkedIn), `search`
  (known conversations), `search_messages` (messages seen since
  launch).
- **Reactions**: one at a time, as elsewhere in Jasette (the new one
  replaces mine; an empty `emoji` removes it). History only gives the
  count per emoji (anonymous reactions, except mine); live events name
  who reacts.
- Live: `message` (new, edited, removed → `system: "deleted"`),
  `typing` (no end: the client forgets it after a few seconds), « seen »
  (one-to-one conversation: my messages switch to `OUTGOING_READ`; group:
  `read_by`), reactions, conversations changed or deleted.
- Clearly refused (`error`): `edit`, `delete`, `archive`,
  `create_group`, `pair`, notes (`note_set` → failed `note_result`).
  `typing` and `presence` are ignored: the bridge **never sends** « typing »,
  presence or read receipts.
- Caution: 1.1 s at least (plus a bit of randomness) between two API
  requests, 300 ms between two files, 3 downloads at a time at most,
  no history catch-up, no automatic action. Files
  downloaded only from linkedin.com and `*.licdn.com` (and GIFs
  from Giphy and Tenor). `JASETTE_LINKEDIN_LECTURE_SEULE=1`: `send`,
  `send_media`, `react` and `read` are not sent (`error` / ignored). No
  Sales Navigator, no InMail sent, no company pages.

**iMessage** (macOS server only; reads what Messages keeps on the Mac):

- Service id `imessage`, conversation prefix **`a:`** (client side, as
  for the others: the bridge's ids have no prefix and it accepts both).
  Display name « iMessage ». Only served when named in `--services`
  (§4); a Linux server never offers it.
- No login. The bridge reads `~/Library/Messages/chat.db` **read-only**
  (SQLite `mode=ro`, `query_only`; never written, WAL followed), names
  people from the macOS address book (`~/Library/Application
  Support/AddressBook/…/AddressBook-v22.abcddb`, read-only; unknown: the
  handle, phone or email), and sends through Messages with AppleScript
  (`osascript`).
- **macOS permissions**, granted by the owner in System Settings ›
  Privacy & Security: **Full Disk Access** for `jasette-serveur` (the
  bridge is its child; adding `jasette-imessage` too does no harm), to
  read chat.db and the attachments; **Automation › Messages** for
  `jasette-serveur`, to send. Without Full Disk Access the bridge sends a
  new state, replayed like the others, and tries again every 10 s (it
  becomes `ready` by itself once access is granted):

  ```json
  {"ev":"state","state":"permission","need":"full_disk_access","text":"Jasette doit pouvoir lire les messages de ce Mac : …","text_en":"Jasette needs to read this Mac's messages: …"}
  ```

  `need`: `full_disk_access`, or `messages` (no chat.db: Messages never
  set up on this Mac). `text` is French, `text_en` English; a client
  that does not know `permission` keeps its previous state. Without
  Automation, `send` fails with an `error` (`where`: `send`) whose text
  says where to allow it (French, then English in parentheses).
- Ids: conversation = the chat guid (`iMessage;-;+15145551234`,
  `SMS;-;…`, `any;-;…`, groups `…;+;chat…`); message = message guid;
  `media_id` = attachment guid. Conversations carry `group`, `members`
  (names), `number` (E.164, one-to-one), `sms: true` for SMS relayed by
  the iPhone. A group without a name is named after its members.
- Commands: `conversations` (300 most recent; `folder: "archive"` →
  empty list), `messages` (`count` ≤ 200, `before` = message id or
  `before_time`), `send` (text), `send_media` (a file, then the text
  if any), `download` (attachment copied to `<media>/pieces/`; HEIC/TIFF
  converted to JPEG, announced as `image/jpeg`; an attachment still in
  iCloud fails with a clear text), `new` (`number` = phone or email:
  the existing one-to-one conversation, otherwise a provisional
  `iMessage;-;<handle>` created by the first message), `search` (address
  book and known handles; `id` = handle), `search_messages` (all of
  chat.db, folded, text and `attributedBody`).
- Messages: text (on recent macOS, decoded from `attributedBody` when
  `text` is empty), `attachments`, `reactions` (tapbacks ❤️ 👍 👎 😂 ‼️ ❓
  and emoji tapbacks; **shown only**), status `OUTGOING_COMPLETE` /
  `OUTGOING_DELIVERED` / `OUTGOING_READ` / `OUTGOING_FAILED`, `edited`,
  `sms`, retracted → `system: "deleted"`, group events as `kind`
  `admin` (« {a} a ajouté {b} », « {a} a renommé le groupe « {b} » »,
  « {a} a quitté le groupe »…). A Messages extension (Apple Pay, game…)
  → « (message non pris en charge : ouvre Messages) ».
- Live: chat.db polled every 1.5 s: new messages, tapbacks (the target
  message is sent again), and every 6 s the last 300 messages for
  changes (delivered, read, edited, retracted) and unread counts (a
  conversation read on the iPhone or the Mac updates).
- **Reading changes nothing**: `read` is ignored (Messages offers no way
  to mark as read from outside), `messages` marks nothing.
- Refused (`error`): `react` (tapbacks are sent from Messages only),
  `delete`, `archive`, `create_group`, `login`/`pair`, `unpair`,
  notes. `typing` and `presence` are ignored. No avatars.
- Sending a file goes through a copy in `<data>/imessage/envoi/` (erased
  after a day); Messages may refuse files from some folders: best
  effort.
### 5.5 Marks (Head, favorites, pinned, archives, private, moods, quick emojis, people, custom contacts, garder_archives, cacher_apres_jours, presence_en_ligne, sons_conversation, notes_*, ordre_services, groupes_auto, stories, stories_ouvertes, sourdine, spam)

The user's marks are kept by the server and shared between
all their devices. They are five **ordered** lists of conversation
ids, as the interface sees them (« m: » for Messenger,
« i: » for Instagram, « w: » for WhatsApp, « s: » for Signal, « x: »
for X, « t: » for Telegram, « b: » for Bluesky, « d: » for Discord, « r: » for Reddit, « l: » for LinkedIn, no prefix for Google):

- `head`: the grid at the top of the inbox;
- `favoris`: the star view (`etoiles` in the desktop settings);
- `epingles`: the conversations pinned at the top of the list;
- `archives`: **Jasette's own archiving**, for the services that cannot
  archive (Messenger, Instagram, Signal, X, Bluesky, Discord, Reddit, LinkedIn). Google, WhatsApp and
  Telegram archive for real (their bridge's `archive` command) and do not
  go there;
- `privees`: the **Private list** (see « Private rule » below).

An unknown field (for example `groupes_inbox`, tried then abandoned) is
ignored, from a client as from an old `marques.json`.

Three (optional) objects are added:

- `moods`: each conversation's **Mood**, `{id: name}` (see « Mood
  rule » below);
- `emojis`: each conversation's **quick emoji**, `{id: "👍"}` (see
  « Quick emoji rule » below);
- `groupes_auto`: the **manual correction of the inbox's automatic
  grouping**, `{id: "codes"|"promos"|"rdv"|"argent"|"avis"|"aucun"}` (see « Automatic
  grouping rule » below).

And two lists for the **person card** (see « People
rule » below):

- `personnes`: conversations linked **by hand**,
  `[{"id":"p…","convs":["<id>","m:<id>"],"principal":"<id>"}]`;
- `personnes_refus`: the « Not the same person » pairs,
  `[["<id A>","<id B>"]]`.

And one object for the **name and photo chosen by hand** in the card
(see « Custom contacts rule » below):

- `contacts_perso`: `{"<id>":{"nom":"Maman","photo":"/…/media/contacts/9f3c….jpg","google":true}}`.

And settings (optional):

- `garder_archives` (boolean, **false** by default): « Garder les
  conversations archivées hors de la boîte de réception » (keep archived
  conversations out of the inbox). True: a received message
  no longer brings a conversation from `archives` back to the Inbox (see
  « Archive rule » below).
- `cacher_apres_jours` (integer, **0** by default = show everything): « Cacher
  les conversations plus anciennes de la boîte de réception » (hide older
  conversations from the inbox), in days
  (client steps: 0, 7, 15, 30, 60, 90, 182, 365). Only the clients
  filter, at display time: the Inbox view (« Tout ») no longer shows a
  conversation whose last message is older than this duration, unless
  it is pinned or has unread messages. It stays in Favorites, Archives,
  the per-service views, Private, search and the Head; a new
  message brings it back by itself. The server filters nothing, nor does the MCP
  (`lister_conversations` has its own filters and its `limite`).
- `presence_en_ligne` (boolean, **true** by default): « Afficher qui est en
  ligne et qui écrit » (show who is online and who is typing) (green dot, « Actif il y a 12 min », §5.10; « … »
  when someone is typing to you, §5.11). The server
  passes it to the bridges; false, the bridges track no presence and the
  server no longer relays the `presence` event.
- `sons_conversation` (string, **`"bulle"`** by default): the conversation
  sound set, `"bulle"`, `"bois"`, `"verre"` or `"aucun"` (no sound).
  Only the clients play: in the open and visible conversation, with the app
  in the foreground, a sound when sending (or the quick emoji's), on
  receiving a message (at most one per 400 ms; no history, no
  sync, no reaction) and when « … » appears (§5.11).
- `notes_contacts` (boolean, **true** by default): « Afficher les notes de
  mes contacts » (show my contacts' notes) (Head bubbles, §5.12). The server passes it to the
  Instagram bridge (`JASETTE_NOTES`, `notes_contacts` command); false, the bridge no
  longer reads the notes tray and the server no longer relays `notes`.
- `notes_musique` (string, **`""`** by default): « Partager ce que
  j'écoute sur Spotify » (share what I'm listening to on Spotify): the name of **the device** that publishes the music
  (§5.12), `""` = disabled. One device at a time: enabling it on
  another device hands it over. 128 bytes at most.
- `notes_musique_format` (string, **`"artiste"`** by default): what
  the music note says: `"artiste"` (« 🎵 Écoute Daft Punk », « 🎙️ Écoute
  Joe Rogan »), `"genre"` (« 🎵 Écoute du rock ! », « 🎙️ Écoute un
  podcast ») or `"titre"` (« 🎵 Titre — Artiste »).
- `notes_services` (list of strings, **`["tout"]`** by default): the
  services where « Quoi de neuf ? » publishes (« Moi » screen, Settings > Quoi de
  neuf, music). `["tout"]`: all connected compatible services, including
  those connected later; otherwise a precise list of service
  names (`instagram`, `messenger`, `whatsapp`, `telegram`, `bluesky`,
  `discord`…).
- `ordre_services` (list of strings, **`[]`** by default): the **order of
  services** chosen with the ↑↓ arrows in Settings → Accounts → « Dans la
  boîte de réception », shared between devices like the order of
  favorites. These are the service keys (`google`, `messenger`,
  `instagram`, `whatsapp`, `signal`, `x`, `telegram`, `bluesky`, `discord`,
  `reddit`, `linkedin`). The client orders its services this way everywhere they
  are listed (rail, filters, New, settings…): those in the list
  first, then those not in it (a service added later) in its
  default order; an unknown key is ignored. `[]`: the default order.
- `stories` (boolean, **false** by default): « Afficher les stories
  Facebook et Instagram » (show Facebook and Instagram stories) (ring around avatars, §5.15). The server
  passes it to the Instagram and Messenger bridges (`JASETTE_STORIES`, `stories`
  command); false, no bridge reads stories and the server no longer relays
  `stories`.
- `stories_ouvertes` (object, **`{}`** by default): `{conversation id:
  time (ms) of the most recent story opened from Jasette}` (§5.15).
- `sourdine` (object, **`{}`** by default): the per-conversation **mute**,
  `{conversation id: deadline}`, the deadline in ms since
  the epoch (UTC), **`0` = « Jusqu'à ce que je la réactive »** (until I turn it back on). Set by
  « Mettre en sourdine » (the conversation's « … » menu, right-click or long
  press in the list, person card: then for all their
  linked conversations), for 1 h, 8 h, 24 h, 1 week or forever;
  « Réactiver les notifications » removes the key. A muted
  conversation makes **no system notification** on any client (no
  bubble, no notification sound, no vibration, nothing on Android
  Auto); in the app, everything stays the same (messages, unread, list
  order, sounds of the open thread), except a crossed-out bell next to the time, in
  the thread header and on the card. A past deadline is no longer
  muted: each client stops applying it on its own, without waiting for
  the server. The server, for its part, sends no notification.
- `spam` (object, **`{}`** by default): conversations **marked as
  spam**, `{conversation id: time (ms since the epoch) of marking}`.
  Set by « Marquer comme spam » (the conversation's menu, just below
  « Classer… »); « Ce n'est pas du spam » removes the key. The client
  at the same time sets an endless mute (`sourdine`, `0`) and removes it with « Ce
  n'est pas du spam ». A spam conversation leaves the
  inbox, the automatic groups, the Head, favorites and
  pinned; it **never** makes a notification (no sound, no Android
  Auto), even for a new message, and does not count in the inbox's
  or the icon's unread counts. It goes into the **Spam folder** (Settings),
  from where « Ce n'est pas du spam » or « Supprimer » (where the service can
  delete a conversation). For a one-to-one Google Messages conversation,
  the client can also send `STOP` through the ordinary `send` command, on
  explicit click only. The server only keeps and shares this
  mark; a client from before spam ignores it.

It is a separate frame, like `ping`: it does not go through the bridges.

**Server → client** (replay, right after `{"auth":"ok"}`, then on every
change, to **all** clients):

```json
{"marques":{"head":["i:42"],"favoris":["123","m:99"],"epingles":[],"archives":["m:77","s:+15145551234"],"privees":["w:5551"],"moods":{"m:99":"amour"},"emojis":{"m:99":"👍"},"groupes_auto":{"72345":"codes","t:93372553":"aucun"},"garder_archives":false,"cacher_apres_jours":0,"presence_en_ligne":true,"sons_conversation":"bulle","notes_contacts":true,"notes_musique":"","notes_musique_format":"artiste","notes_services":["tout"],"ordre_services":["google","signal","messenger"],"personnes":[{"id":"p1764160000000a3f","convs":["123","m:99"],"principal":"123"}],"personnes_refus":[["i:42","m:99"]],"contacts_perso":{"123":{"nom":"Maman","photo":"/srv/jasette/media/contacts/9f3c0a.jpg"}},"sourdine":{"m:99":0,"w:5551":1764370800000},"spam":{"15145550000":1764370800000},"version":7}}
```

`version`: incremented on every accepted change. **0** = the server has
not received anything yet (empty lists).

**Client → server**:

```json
{"marques":{"head":[…],"favoris":[…],"epingles":[…],"archives":[…],"privees":[…],"moods":{…},"emojis":{…},"groupes_auto":{…},"garder_archives":false,"cacher_apres_jours":0,"presence_en_ligne":true,"sons_conversation":"bulle","notes_contacts":true,"notes_musique":"","notes_musique_format":"artiste","notes_services":["tout"],"ordre_services":[…],"personnes":[…],"personnes_refus":[…],"contacts_perso":{…},"sourdine":{…},"spam":{…},"version":7,"id":12}}
```

- `version`: the last version received from the server (0 if none).
- `id` (optional, integer): returned as is in the response **to this client
  only**, so it can recognize the response to its own frame.
- An absent list does not change. Empty or duplicate ids removed; at most
  5000 ids per list, 512 bytes per id. A client from before `archives` or
  `privees` (which does not send that field) therefore never empties them: the server
  keeps them. Likewise for `moods`: absent, nothing changes; present, it is
  the complete object (an absent key = no more mood for that conversation).
  Entries with an empty id or name removed; at most 5000 entries, 512 bytes per
  id, 64 per name. The server always sends `moods` (object, never `null`).
  Same rule for `emojis`, with at most **32 bytes** per emoji (one
  grapheme: 👍, ❤️, 👨‍👩‍👧…); longer, the entry is removed.
  Same rule for `groupes_auto` (absent, `null` or malformed: nothing
  changes; present, it is the complete object), but only the values
  `"codes"`, `"promos"`, `"rdv"`, `"argent"`, `"avis"` and `"aucun"` remain: any other entry
  is removed. Always sent (object, never `null`); absent from
  `marques.json`: `{}`.
- `garder_archives`: absent, nothing changes (a client from before this setting
  never resets it to false); present, it is taken as is, even from a
  lagging client (a yes/no: nothing to merge, no safeguard). The server
  always sends it; absent from `marques.json` (older file): false.
- `cacher_apres_jours`: same rule (absent, nothing changes; present, taken
  as is). Negative or above 3650: brought back to 0. Always sent;
  absent from `marques.json`: 0.
- `presence_en_ligne`: same rule, but **absent means true**: absent
  from `marques.json` (older file), the server takes it as true; a client
  that receives marks without this field (older server) keeps its own.
- `sons_conversation`: absent or `null`, nothing changes; an unknown
  string becomes `"bulle"`; a boolean (first clients): `true` gives
  `"bulle"`, `false` gives `"aucun"`. Always sent (a string); absent
  from `marques.json`: `"bulle"`. A client that receives marks without this
  field (older server) keeps its own.
- `notes_contacts`: like `presence_en_ligne` (absent means true).
- `stories`: absent or `null`, nothing changes; present, taken as is.
  Absent from `marques.json`: false. Always sent.
- `stories_ouvertes`: absent, `null` or malformed, nothing changes;
  present, **always merged** with the server's, even from an up-to-date client
  (for each id, the largest time): a client never removes
  anything from it (an empty object changes nothing). The server **purges** times
  older than 48 h (a story lasts 24 h) on every write and at load, and
  keeps 2000 at most (the most recent). Always sent (object, never
  `null`).
- `sourdine`: absent, `null` or malformed, nothing changes (a client from before
  mute never clears it); present, it is the complete object (an absent
  key = notifications turned back on). Entries with an empty or oversized id (512
  bytes), a negative or **past** deadline removed: the server **prunes**
  past deadlines on every write, at load and on every send;
  at most 5000 entries (the « until turned back on » ones, then the furthest
  ones). From a lagging client (other `version`), no refusal:
  union, its entries win and the server's that it does not have remain.
  Always sent (object, never `null`); absent from `marques.json`: `{}`.
- `spam`: absent, `null` or malformed, nothing changes (a client from before
  spam never clears it); present, it is the complete object (an absent key
  = « Ce n'est pas du spam »). Entries with an empty or oversized id (512 bytes) or
  a negative time removed; no deadline; at most 5000 entries (the
  most recently marked). From a lagging client, no refusal: union, its
  entries win. Always sent (object, never `null`); absent from
  `marques.json`: `{}`.
- `notes_musique`: absent or `null`, nothing changes; a string is taken
  as is (truncated to 128 bytes). Always sent; absent from
  `marques.json`: `""`.
- `notes_musique_format`: absent or `null`, nothing changes; an unknown
  value becomes `"artiste"`. Always sent.
- `notes_services`: absent or `null`, nothing changes; a list is taken
  as is (no duplicates or empty names, 32 names of 32 bytes at most);
  empty, or containing `"tout"`: `["tout"]`. No union: it is a setting.
  Always sent; absent from `marques.json`: `["tout"]`.
- `ordre_services`: absent, `null` or anything other than a list of strings,
  nothing changes (a client from before this setting does not clear it; the rest of
  the frame counts); a list is taken as is, without union (it is a
  setting), even from a lagging client (no duplicates or empty names, 32 names of
  32 bytes at most; the server does not check the names). Exception: an
  **empty** list from a lagging client is ignored (it probably never
  received the server's order); from an up-to-date client, it restores the default
  order. Always sent (list, never `null`); absent from `marques.json`:
  `[]`.
- `personnes`: absent or `null`, nothing changes (a client from before the person
  card does not clear them); present, it is the complete list. A
  malformed element is skipped (not the whole frame). Cleanup: person id
  non-empty, unique, 64 bytes at most; each conversation in
  **a single** person (the first that names it); 32 conversations at
  most per person; a person with fewer than **two** conversations
  disappears; `principal` kept only if it is one of their `convs`;
  2000 people at most. Always sent (list, never `null`); absent
  from `marques.json`: `[]`.
- `personnes_refus`: same rule (absent or `null`, nothing changes). Each
  refusal is a pair of two different ids, sorted (the smaller
  first), without duplicates; 5000 pairs at most. Always sent; absent from
  `marques.json`: `[]`.
- `contacts_perso`: like `moods` (absent or `null`, nothing changes;
  present, it is the complete object: an absent key means « Rétablir » (restore)).
  A malformed entry is skipped. Cleanup: id of 512 bytes at most;
  `nom` trimmed, 256 bytes at most, without line breaks (otherwise
  emptied); `photo`: a path of 1024 bytes at most, kept **as is**
  (the server does not check it: `get` only serves its
  roots anyway, §6.1); `google`: true or absent. An entry without name or photo
  disappears; 5000 entries at most. Always sent (object, never `null`);
  absent from `marques.json`: `{}`.

Server rules:

1. `version` = its own: the lists are taken as is (an empty list
   is intentional: that is how an up-to-date client empties a list).
2. `version` ≠ its own (lagging client):
   - **safeguard**: if a received list is empty while the server's
     is not, the frame is **refused**; the client receives the server's
     marks, with `"refus":"<texte>"` (and its `id`);
   - otherwise, union: the client's lists in their order, then the server's
     ids they lack. For `moods` (same safeguard if it is empty
     while the server's is not): the client's entries, then
     the server's for the ids the client does not have. Likewise for
     `emojis` and `groupes_auto`. For `personnes` (same safeguard): the client's people
     as is (same id: the client's wins, whole), then
     the server's that it does not have, **minus** the conversations the client
     already links to another person (a person who no longer has two
     conversations drops). For `personnes_refus` (same safeguard): the union
     of the pairs. For `contacts_perso` (same safeguard): like `moods`, the
     client's entries, then the server's for the ids it does not have.
3. If nothing changes, only the sender receives the current state (with its
   `id`). Otherwise the server writes `marques.json`, moves to `version+1` and
   broadcasts the new marks to everyone (the sender receives them with its `id`).

Client side (`src/distant.rs`, `SuiviMarques`; `Marques.kt` on Android):
the received marks replace the local copy, which also keeps the last
`version` received and a « changed here, not yet confirmed » flag. A single
frame in flight at a time; changes made in the meantime go out with the
response. On reception:

- version 0 (empty server): the client sends its local marks, if it has any;
- never synced with this server (first connection, or another server),
  or changed here while the version moved: **union** — the server's
  order, then the missing local ids — sent back to the server if it
  differs;
- changed here and version unchanged: the local copy is sent back;
- otherwise: the server's marks replace the local copy.

`ordre_services` empty on the server while the client has one (the order
from before sharing, kept on the device: `ordre_services` in
reglages.json on desktop, « affichage » preferences on Android): the client
keeps its own and sends it (only once: afterwards the mark is authoritative, and
the other devices take the server's). A server from before this
mark does not send it: the client then keeps its order to itself;
likewise, without a server (standalone mode), the order stays on the device.

Nothing is queued during a disconnection: on reconnection, the replay
gives the server's state and the rule above applies. A server from before
`archives` (or `privees`) does not send that field: the client then keeps its
archives (or its private list) to itself, without emptying them. Likewise for
`garder_archives`: a server from before this setting does not send it, and the
client keeps its own to itself (it then applies it itself). Union of two
copies: `garder_archives` from the one that goes first. Same for
`cacher_apres_jours`, `presence_en_ligne`, `sons_conversation`,
`notes_contacts`, `notes_musique`, `notes_musique_format`,
`notes_services` and `stories` (`stories_ouvertes`: the largest time
on each side). For `personnes` and `personnes_refus`, the union follows the
server's rule (people by id, those of the copy that goes first
win; union of refusals); a server from before these fields does not send them,
and the client keeps its own to itself. Likewise for `contacts_perso`
(union by id, the one from the copy that goes first wins; a server from before
this field: the client keeps its own to itself). For `sourdine`: union by
id, the entry from the copy that goes first wins, past deadlines
drop; a server from before this field does not send it, and the client keeps its
mute to itself (in standalone mode, it also stays on the device). Same
rule for `spam` (union by id).

**People rule** (person card).

- Tapping the name or avatar in the header of a **one-to-one** conversation
  opens the person card: large avatar (the best photo among
  the linked conversations), presence, name (and the name on each service
  if it differs), their **thought** (the §5.12 note, with the time left),
  and one row per linked conversation (service, name, last message,
  unread, presence). Tapping a row opens that conversation
  (« switch service »); the current conversation is marked active.
  The conversations stay **separate** everywhere else (inbox,
  unread, marks): the card only shows them together.
- **Automatic matching**, done by each client, **locally**,
  without any request to the services, with data already received
  (`conversations` lists, phone contacts, notes, presence):
  - **certain**: the same phone number (key: the last 10 digits,
    7 at least; `(418) 555-1234`, `+1 418 555 1234` and `1-418-555-1234`
    are the same). The known numbers: Google (`number` of a one-to-one
    conversation, otherwise its member or its name if it is a number), WhatsApp (the
    `<number>@s.whatsapp.net` id; an `@lid` has none), Signal and Telegram
    (`number` field of the one-to-one conversation, when the bridge knows it:
    Signal contact with their E.164, Telegram contact whose number is
    visible). Messenger, Instagram, X, Bluesky, Discord, Reddit and LinkedIn provide
    none;
  - only **suggested**, never certain: a very close name (ignoring accents,
    case and punctuation, whatever the first/last name order; one typo
    tolerated on long names), or the exact name of a phone contact
    who has the number of one of the person's conversations. The
    card asks « Est-ce la même personne ? Oui / Non » (Is this the same person? Yes / No).
- **Manual matching**: « Lier une autre conversation… » (link another
  conversation: a one-to-one conversation from any service, chosen with a search
  and per-service chips); « Oui » on a suggestion does the same. The
  conversation is added to the card's person (created if needed, with
  a fresh id `p<ms><random>`), removed from any other person, and its refusals
  with the card's conversations are cleared.
- « **Délier** » (unlink) a row: removes it from its person and adds a refusal
  between it and each other conversation of the card (so the same number does not
  bring it back). « **Pas la même personne** » (not the same person) on a suggestion: a
  refusal between it and each conversation of the card. A refusal wins
  over a shared number; a manual link wins over a refusal (linking
  clears the refusals involved).
- `principal`: « Utiliser ce nom et cette photo » (use this name and photo) on a row: the name
  and avatar of that conversation (its photo as the client knows it,
  phone contact included) become the person's, and all their
  conversations show them everywhere (lists, Head, thread header,
  notifications, search, New message, sharing); the service logo
  stays as a badge. If the principal has no photo, each keeps its own.
  Search also finds the original name. An unlinked conversation
  gets its own back. Groups are never touched. Without `principal`,
  nothing changes, and the card takes the name of the conversation it was
  opened from.
- The server does **no** matching: it keeps, cleans, merges and
  broadcasts both lists.

**Custom contacts rule** (pencil on the card's large avatar).

- The pencil opens a small window: the **Nom** field, « Changer la
  photo » (the system photo picker on Android, file picker
  on desktop; center-cropped to a square, reduced to 512 px, JPEG) and
  the preview; « Enregistrer », « Rétablir » (if an entry exists), « Annuler ».
- **The key**: the id of a one-to-one conversation. To find a
  conversation's entry, the client takes the one for its id, otherwise the one for the
  principal of its person (`personnes`), otherwise one for another of its
  conversations (in `convs` order). When saving, it keeps the key
  of the entry found, otherwise takes the principal, otherwise the conversation from which
  the card is opened; and if the card shows several conversations (same
  number), it links them by hand into a person (created if needed, without
  touching `principal`), so that the name applies to all.
- **The effect**: like `principal`, but stronger. The `nom` (non-empty) and the
  `photo` (non-empty and readable) replace the service's and the
  principal's **everywhere**: lists, Head, thread header, card,
  notifications, shortcuts, search (the original name is also found),
  New message, sharing. The card's rows keep each service's name and
  photo. Groups are never touched.
- « **Rétablir** » removes the entry: the service's name and photo come back
  (a phone contact photo too, if the setting is on).
- **The photo**: in server mode, the client uploads it through `put` with
  `"garder":"contact"` (§6.2) and puts the returned path in `photo`; the
  other devices download it through `get` when they receive the marks (and
  at replay, for a device that arrives later). Without a server, `photo` is a
  local path on the device, and the mark stays local like the others.
- **Google Contacts** (Android only, `WRITE_CONTACTS` permission
  requested at save time, with an explanation): for a person
  who has a phone number (Google Messages, WhatsApp, Signal, Telegram,
  or a conversation linked to one of them), the « Enregistrer aussi dans
  les Contacts Google » checkbox (checked by default if the permission is already
  granted). After confirmation, the phone updates the display name and
  the photo of the contact that has this number, otherwise creates a contact in the
  phone's main Google account (`com.google`, the one with the most
  contacts); the address book syncs with Google by itself. Without a number,
  without a Google account, or if the permission is denied: the Jasette mark
  only, and the app says so. The entry then carries `"google":true`.
- **From the desktop**: the « Aussi dans les Contacts Google (par le
  téléphone) » checkbox sets `"google":true`. A phone paired with the same server that
  **already** has the `WRITE_CONTACTS` permission applies such an entry once
  (it keeps to itself the name + photo signature of entries already applied;
  on its very first sync, it marks existing entries as
  applied without writing anything). It never asks for the permission for an
  entry that came from elsewhere.

**Mood rule.**

- A mood colors a conversation: my bubbles (color or gradient), a
  light tint of received bubbles and the thread background (gradient with blurry blobs,
  in a dark or light variant depending on the theme). The known names: `rose_bebe`,
  `amour`, `bleu_bebe`, `vert_pomme`, `lavande`, `peche`, `menthe`, `soleil`,
  `ocean`, `aurore`, `nuit`, `coucher`. The server does not check them; a
  client ignores a name it does not know (default colors).
- « Par défaut » removes the entry. The EGA theme has no mood: it ignores
  those that are set, without clearing them.
- Each device also keeps its moods to itself (desktop: `moods` in
  `reglages.json`; Android: the app's private preferences): without a server,
  they stay local. Union of two copies: the one that goes first wins
  for each id, the other adds the missing ids.
- Compatibility: a client from before `moods` does not send it (the server
  keeps the moods); a server from before `moods` does not send it (the client
  keeps its own to itself, without emptying them). A private conversation keeps
  its mood.

**Quick emoji rule.**

- Optional, none by default. Chosen in the Mood sheet (« Emoji rapide »
  row; in EGA, the « Emoji rapide » item of the ⋮ menu, since EGA has
  no mood); « Aucun » removes the entry.
- The client then shows a round button with the emoji to the right of the
  input area, in place of the send button while the field is empty. A
  tap sends it alone, like an ordinary text message (`send`, with its
  `tmp_id`): nothing new for the bridges.
- Like moods: kept on each device (desktop: `emojis` in
  `reglages.json`; Android: private preferences), union by id, and
  compatibility both ways (`emojis` absent: nothing is cleared;
  server from before `emojis`: the client keeps its own). The server only
  checks the length.

**Automatic grouping rule.**

- Settings → « Regrouper automatiquement »: five checkboxes, **unchecked by
  default** and specific to each device (never in the marks): 🔐 Codes
  (verification codes), 🏷️ Promotions, 📅 Rendez-vous (confirmations,
  reminders), 💵 Argent (transfers, deposits, purchases, balance, pay), 📦 Avis
  (deliveries, invoices, alerts). Each checked group becomes **a single
  row** of the inbox, which opens onto its conversations.
  Rendez-vous and Argent were split out of Avis (2026-11): on a device where
  Avis was checked, they arrive checked, once.
- **Detection** is done by each client, locally, without AI or
  external service, per sender (desktop: src/groupes_auto.rs; Android:
  GroupesAuto.kt; same tests: assets/essais/groupes-auto.txt). Never
  classified: contacts, favorites, Head, pinned, groups, large spaces,
  private, and conversations where I have written.
- The **manual correction** (a conversation's menu: « Ce n'est pas une
  promo », « Classer… ») is the `groupes_auto` mark, shared
  between devices; it always wins over detection. Values:
  `"codes"`, `"promos"`, `"rdv"`, `"argent"`, `"avis"`; `"aucun"`:
  never grouped. The server only keeps it, cleans it and merges it
  like `emojis`; an unknown value is removed. A client that receives
  marks without this field (older server) keeps its own.
- **Backward compatibility of `"rdv"` and `"argent"`** (added in 2026-11): an
  older client does not crash, it ignores these values (Android:
  detection takes over; desktop: dropped on read). But an older server
  removes them, and an older client that sends back the complete object
  loses them: update the server and the clients together.
- Promotions do not notify and do not count in unread (nor
  in Android Auto); Codes, Rendez-vous, Argent and Avis notify
  as before.

**Archive rule.**

- A conversation in `archives` leaves the inbox (and the
  Favorites and per-service views) and goes into the Archives view, with the services'
  archives (`{"cmd":"conversations","folder":"archive"}`).
- Archiving adds it at the end of the list; Unarchiving removes it (« Annuler »
  does the reverse, the same way).
- **A new received message brings it back to the Inbox**: the server, on every
  `message` event from a bridge whose `item.from_me` is false and whose
  `item.time` (ms) is more recent than the moment the id entered
  `archives` (server clock, kept in `marques.json` under
  `archives_depuis`, never sent), removes the id, moves to `version+1` and
  broadcasts the new marks to everyone, **before** the `message` event
  itself. Idempotent: an id that is no longer there changes nothing. A message
  sent by me (`from_me`), a reaction or the update of a message
  older than the archiving do not bring it back.
- **Except with `garder_archives`**: the server then removes nothing
  from `archives` (no new version); the conversation stays in the
  Archives view. The `message` event goes out as usual: in the clients,
  it becomes unread (Archives view badge) and notifies as
  before (desktop: `notify-send` bubble; Android: ordinary notification,
  without a conversation shortcut, as for any archived one). Disabled, the
  rule resumes for the following messages (those in between bring
  nothing back after the fact).
- Without a server (local bridges), the client applies the same rule itself, on
  receiving the message (Android: `Marques.desarchiverSiRecu`, with the time when
  the id entered its list; desktop: `desarchiver_si_recu`), taking
  its local `garder_archives` into account. In client mode, it may do it
  too: the server's broadcast arrives first, and the id is already gone.

**Private rule.**

- A conversation in `privees` no longer appears **anywhere** in the normal
  app: inbox, Head, favorites, pinned, archives, per-service
  views, global search, media, unread counters and badges. It
  keeps its other marks, which are not visible while it is private.
- It is only visible in the **Privées** view, opened by a **6-digit
  code** specific to each device (Settings > Liste privée). The code
  is **never** sent to the server or synced: each device keeps
  its hash (PBKDF2-HMAC-SHA256, random salt; desktop:
  `<data>/prive.json` as 0600; Android: the app's private preferences).
  A device where the Private list is not enabled still hides the
  `privees` conversations (it says so in its settings).
- **No notification** for a private conversation (neither its name, nor its
  text, nor a neutral bubble).
- The **MCP** (§9) never shows them: not in `lister_conversations`, nor
  `etat_services`, nor `chercher_messages`; `lire_messages` and
  `envoyer_message` answer « conversation inconnue ».
- « Rendre privée » adds it at the end of the list; « Retirer des privées »
  removes it. Disabling the Private list on a device offers to
  put them back in the app (the list is then emptied, for all devices) or
  to keep them hidden.
- Compatibility: a client from before `privees` does not send this field (the
  server keeps the list) and ignores the one it receives: it shows the
  private conversations as normal ones. Update all devices.
### 5.6 Deleting a conversation

```json
{"svc":"messenger","cmd":{"cmd":"delete","conv":"<id sans préfixe>"}}
```

(`conv`: the id without prefix.)

Offered by Google (`pont`), Messenger (`pont-meta`) and Instagram
(`pont-ig`, and `pont-meta` when it serves Instagram). The client removes the
conversation right away (list, archives, messages, marks).

- **Google**: nothing special on success (the conversation
  disappears from the following lists); failure: `{"ev":"error","where":"delete","text":"suppression : …"}`.
- **Messenger** (`DeleteThreadTask`, like mautrix-meta: `remove_type` 0,
  sync group 1; for an encrypted thread, the key of its original Facebook
  thread and group 95) and **Instagram** (instameow's
  `ig_direct_hide_thread` mutation, with the thread's short identifier):
  - success: `{"ev":"deleted","conv":"<id>"}` (id without prefix, as
    always on the bridge side), then a new `conversations` list (and the
    archives one if it was requested) without it;
  - the same `deleted` arrives when the conversation is deleted elsewhere
    (the app, another device);
  - failure: `{"ev":"error","where":"delete","text":"…"}`, then the renewed
    list, where the conversation reappears. An encrypted Messenger thread
    without a known Facebook thread cannot be deleted through this channel:
    the error says so (« supprime-le dans l'app Messenger »).
- This is « Delete chat »: only for me, on all my
  devices; a group is **not** left.

### 5.6 bis Creating a group: `create_group`

```json
{"svc":"whatsapp","cmd":{"cmd":"create_group","members":["<id>","<id>"],"name":"Les amis"}}
```

All the people come from the **same service** (the frame's). The
`members` are identifiers returned by `search` (without prefix, as
always on the bridge side) or phone numbers; never a group. At least
two people, at most 50 (plus me); `name` is optional.

| Service | Bridge | Library | Name |
|---|---|---|---|
| `google` | `pont` | `GetOrCreateConversation` with several numbers (RCS if all have it, otherwise MMS), like mautrix-gmessages | RCS group only |
| `messenger` | `pont-meta` | `CreateGroupTask`, then `RenameThreadTask` for the name | yes |
| `instagram` | `pont-ig` | instameow's `CreateGroup` | no (ignored) |
| `whatsapp` | `pont-wa` | whatsmeow's `CreateGroup` | yes, 25 characters; without a name: the members' names |
| `signal` | `pont-signal` | signalmeow's `CreateGroup` (PNIs are invited) | yes, 32 characters; without a name: the members' names |
| `telegram` | `pont-telegram` | `messages.createChat` (basic group) | yes, 128 characters; without a name: the members' names |
| `discord` | `pont-discord` | `POST /users/@me/channels` (`recipients`, like the web client), then `PATCH` of the channel for the name; 9 people at most (10 with me) | yes, 100 characters; without a name: the members' names |

X (mautrix-twitter cannot create an XChat group) and Bluesky (its
direct messages have no groups) do not offer it: the bridge answers
`commande inconnue`, and the interface does not offer « Créer un groupe ».

- Success: `{"ev":"conversation","item":{…},"open":true}`, like `new`:
  the interface opens the group.
- Failure: `{"ev":"error","where":"create_group","text":"…"}` (person
  not found, group refused by the service…).
- The server relays it as is; the MCP does not offer it.

### 5.7 Reconnection (client side)

A single connection per server, shared by all services. If it
drops: show `state: reconnecting` for each connected service, then
retry with a progressive wait (1, 2, 4… 30 s; 60 s after a token
or fingerprint refusal). If the server has never answered since
launch: `state: connecting`. Commands sent during the outage
can be kept and sent after the next `auth`.

### 5.8 List and message cache

The server keeps, per service, the bridge's last `conversations` list
(inbox, and archives if a client requested them) and the
latest messages of recent conversations. The goal: a client should never
have to wait for the bridge to show a conversation.

**List replay.** After the service state (§5.2), to each client that
connects or sends `{"rejouer":…}`, the server sends back the kept
`conversations` lines, **as the bridge wrote them**, in this
order: the inbox, then the archives (the one that carries
`"folder":"archive"`):

```json
{"svc":"google","ev":{"ev":"conversations","items":[{"id":"123","name":"…","time":1764000000000,…},…]}}
{"svc":"google","ev":{"ev":"conversations","folder":"archive","items":[…]}}
```

Nothing new for the client: these are ordinary lists. They are
kept up to date by the `conversation` events (addition, move between
inbox and archives) and `deleted`; the client can always request
`{"cmd":"conversations",…}` again, forwarded to the bridge as before. Kept on
disk, they are replayed even before the restarted bridge has answered.
Forgotten on `state: unpaired`.

**Preloading.** When a service switches to `ready`, then on every new
inbox list, the server itself asks the bridge for
`{"cmd":"messages","conv":"<id>","count":40}` for the **30**
most recent conversations of the inbox and for those of the
Head, favorites and pinned (§5.5) that are in its lists. One at a
time (it waits for the answer, 45 s at most), with a 1.5 s pause between two;
only those whose copy is missing, dates from before the bridge's launch, or
lacks the last message announced by the list (`time`). Never a
`large` conversation (§5.13), even if marked. **Discord**:
8 recent conversations, 30 messages each, 15 conversations at most
(marked ones included), 4 s pause. **Reddit**: the same measure (8 conversations, 30 messages,
15 at most, 4 s pause), never a subreddit chat. **LinkedIn**, which
watches for automation: 5 conversations, 20 messages, 10 at most, 6 s
pause. These responses (and
their `where: "messages"` errors) go **only to the cache**: no client
receives them. No bridge marks a conversation as read on `messages`
(only on `read`, which the server never sends on its own).

**The message cache.** At most **200** conversations × **60** messages
per service, in `<data>/serveur/cache-<service>.json` (0600). A
`messages` page from the bridge (not `older`) is authoritative within its range; the
`message` events (new messages, reactions, edits, removals, receipts:
same `id`, or same `tmp_id` for a confirmed send) update an
already kept conversation; `deleted` erases it.

**Immediate response.** When a client sends `messages` **without** `before`
for a conversation of which the server has an up-to-date copy (received from the bridge
since its launch, then followed by events), it answers it
**immediately, to it alone**, with a `messages` event in the usual format,
marked `"cache":true`:

```json
{"svc":"google","ev":{"ev":"messages","conv":"123","items":[{"id":"…","conv":"123","text":"…","time":1764000000000,…},…],"older":false,"more":true,"cache":true}}
```

- `items`: the kept messages, from oldest to newest, as the
  bridge wrote them (at most `count` if the command gives one); `more`:
  there are older ones (at the bridge).
- Then it forwards the command to the bridge as before; the bridge's response
  arrives afterwards, **without** `cache`, to all clients. The copy always
  goes **before** that response (same send queue).
- No copy (conversation unknown to the cache, or server freshly
  restarted): only the bridge's response, as before.

Client side (reference: `fusionner_copie` and `fusionner_page` in
`src/cache.rs`), by message **id**:

- `cache:true`: each message replaces the one with the same `id` (or same
  `tmp_id`) already there, the others are added, nothing is removed; sort
  by `time`. Do not mark the conversation as read on the copy: it is
  the bridge's response that does it. The loading indicator can go away.
- the bridge's response (without `cache`, not `older`) is authoritative within its range:
  keep from the existing ones the local sends not yet confirmed, the messages
  more recent than the page and, if the page's oldest message is already
  there, those older than it (pages already scrolled back); the rest is
  replaced by the page.

**Older clients.** Nothing changes for them: a client that ignores `cache`
replaces its list with the copy, then with the bridge's response; the replayed
lists are ordinary `conversations`.

### 5.9 Link previews

**Provided by the service.** A message may carry an optional
`link_preview` field, which the bridge fills when the service sends the preview with the
message (WhatsApp, Signal, Telegram, Discord, Messenger and Instagram; Google Messages,
X and Bluesky send none):

```json
{"id":"…","conv":"…","text":"Regarde https://exemple.com/page",
 "link_preview":{"url":"https://exemple.com/page","title":"…","description":"…","site":"…",
                 "image":"/…/media/apercus/ab12….jpg"}}
```

- `url` (required), `title`, `description`, `site`: plain text.
- The thumbnail, at most one of three: `image`, a file in the media
  folder written by the bridge (WhatsApp, Signal: rewritten like any path,
  §6); `image_url`, an https address the client fetches itself
  (same safeguards as below); `image_media`, an attachment in the
  `attachments` format (`media_id`, `key`, `mime`…), to request from the bridge
  through `download` (Telegram, Messenger, Instagram).
- A client that ignores the field only loses the card: the address stays in
  `text` (Messenger and Instagram add it there if it was not).

**Requested from the server.** For an address in the text without `link_preview`, the
client can ask the server for the preview (a separate frame, like `mcp`):

```json
{"apercu":{"id":12,"url":"https://fr.wikipedia.org/wiki/Cornichon"}}
```

Response, **to this client only** (the same `id`, the `url` as received):

```json
{"apercu":{"id":12,"url":"…","title":"Cornichon — Wikipédia","description":"…","site":"fr.wikipedia.org","image":"/…/media/apercus/d171….jpg"}}
{"apercu":{"id":12,"url":"…","erreur":"HTTP 400"}}
```

- `url`: `http`, `https`, or without a scheme (`www.exemple.com` → `https://`).
- The server reads the page: **5 s** at most per request, **2 MiB** of HTML at
  most, **5** redirects at most, the User-Agent of a common browser. It
  takes `og:title`, `og:description`, `og:site_name`, `og:image`, then the
  `twitter:*`, then `<title>` and `<meta name="description">`; without a title
  or description: no preview (`erreur`). A site that refuses (Facebook,
  Instagram…) gives an `erreur`, nothing else.
- **Never a private or local address**: 127.0.0.0/8, 10.0.0.0/8,
  172.16.0.0/12, 192.168.0.0/16, 169.254.0.0/16, 100.64.0.0/10, 0.0.0.0/8,
  ::1, fc00::/7, fe80::/10 and the other reserved ranges, `localhost`,
  `*.local`, `*.internal`. Checked on the address actually reached, after
  name resolution and on every redirect: a name that resolves to
  such an address is refused.
- The image (`og:image`, 8 MiB at most) is reduced to **640 px** wide and
  kept as JPEG in `<media>/apercus/`: a server path, to
  download through `get` (§6.1). Absent if it could not be read.
- **Cache** on disk: `<data>/serveur/apercus/<key>.json` (0600),
  7 days for a preview, 6 hours for a failure. Two requests for the same
  address at the same time make only one; 4 pages at most at the same time.
- A server from before this frame does not answer: the client waits 12 s at
  most, then behaves as without a server.
- `jasette-serveur --apercu <url>` prints an address's preview (testing).

**Client side.** Addresses in the text are clickable (`http(s)://…` and
`www.…`, without the trailing punctuation `.`, `,`, `)`, `!`, `?`…). The
service's preview comes first; otherwise, if the « Aperçus des liens » setting is
enabled (it is by default), the client asks the server for the one of the **first**
address, or, without a server, fetches the page itself with the
same safeguards. Nothing waits: the card appears when the preview arrives.

### 5.10 Online presence

The Messenger, Instagram, WhatsApp, Telegram and Discord bridges announce who
is online, for the **one-to-one** conversations they know:

```json
{"ev":"presence","item":{"conv":"4155551234@s.whatsapp.net","user":"4155551234@s.whatsapp.net","online":true,"last_active":1764160000000}}
```

- `conv`: the one-to-one conversation (bridge id, without prefix; the
  client adds its own); `user`: the person, in the service's ids.
- `online`: online now. `last_active` (ms): last known
  activity; **0** = unknown (hidden status, « recently »…).
- One line per change. Nothing is replayed by the bridge itself.

**The setting.** The `presence_en_ligne` mark (§5.5, true by default) is
passed to the bridges: environment variable `JASETTE_PRESENCE=1` (or `0`)
at launch, then the command `{"cmd":"presence","on":true|false}` on
every change, without a restart. Without the variable, a bridge assumes it is
disabled. Disabled, the bridge does **nothing**: no subscription, no
request, no event.

**The server** relays `presence` to all clients, keeps the last one for
each conversation (500 at most per service) and replays it after the
`conversations` lists (§5.2). It forgets everything if the bridge stops or if the
setting is disabled; disabled, it no longer relays anything.

**The clients** show a green dot at the bottom right of the avatar
(list, Head, conversation header) and, under the name in the header,
« Actif maintenant » or « Actif il y a 12 min » (nothing beyond 24 h). In
standalone mode (local bridges), they pass the variable and the
command to their bridges themselves.

Per service:

- **WhatsApp** (whatsmeow): enabled, the linked device declares itself **available**
  (`PresenceAvailable`) permanently and subscribes (`SubscribePresence`) to the
  50 most recent one-to-one conversations, on each connection;
  WhatsApp only passes others' presence to an available device.
  The subscription targets the person's LID when known (otherwise their
  number); the received presence is mapped back to the conversation's number.
  Consequences: contacts see you « online » while the bridge
  runs, and the phone no longer rings for WhatsApp messages while
  a linked device is available (WhatsApp Web behavior).
  Disabled: « unavailable », as before (available only for
  3 minutes after an action in Jasette).
- **Messenger** and **Instagram**: the « PresenceUnifiedJSON » stream that
  the facebook.com and instagram.com websites open on the
  « streamcontroller » socket of their gateway (gateway.facebook.com,
  gateway.instagram.com), next to the messagix or instameow socket
  (presence_flux.go, shared by both bridges). The bridge listens without announcing
  its own presence, and every 2.5 minutes asks for that of the people
  in its recent one-to-one conversations (like the website). Disconnection:
  retry from 5 s to 5 min; five failures in a row, 30-minute pause;
  session refused, stop until the next connection. Messenger also reads
  the lightspeed table `LSDeleteThenInsertContactPresence` if Meta still
  pushes it. Instagram's old `GET /api/v1/direct_v2/get_presence/`
  answers 404: it is no longer called.
- **Telegram**: each person's `status` (`userStatusOnline`,
  `userStatusOffline` with `was_online`, otherwise unknown time) and
  `updateUserStatus`. The bridge never declares itself online.
- **Discord**: the presences Discord already pushes to the account (READY, then
  `PRESENCE_UPDATE`, for friends); no extra request. `online`,
  `idle` and `dnd` count as online; `last_active` is the moment
  the bridge saw the person go offline, otherwise 0. The bridge always
  declares itself « invisible ».

### 5.11 « Typing »

All bridges announce that a person is typing in a conversation:

```json
{"ev":"typing","conv":"4155551234@s.whatsapp.net","on":true,"name":"Camille","audio":false}
```

- `conv`: the conversation (bridge id, without prefix); `on`: true, they
  are typing; false, they stopped.
- `name` (optional; WhatsApp, Telegram): who is typing, for groups.
  `audio` (optional): they are recording a voice message.
- Messenger, Instagram, Google Messages and Signal send `on:false`; X and
  some services do not always: the client forgets the bubble
  after **6 s** without a new event, or when a message from that
  conversation arrives.
- WhatsApp only passes « typing » to an available
  device: see §5.10.
- Messenger, **encrypted** threads (padlock): they go through WhatsApp's
  infrastructure, which only passes them to an available device. Like
  mautrix-meta, the bridge declares itself available when the user opens an
  encrypted thread (`messages` without `before`, `read`, `send`, `send_media`) and
  becomes unavailable again 5 minutes after the last of these commands. With the
  setting disabled: never. Unencrypted threads: the lightspeed table
  `LSUpdateTypingIndicator`, without asking anything. The bridge logs
  the first « typing » received of each kind (« premier
  « en train d'écrire » Messenger reçu », encrypted or unencrypted thread) and
  each availability change (« canal chiffré : disponible… »).
- The commands the server itself sends to the bridges (preloading
  §5.8, MCP tools §9) carry `"auto":true`: it is not the user
  opening the thread, so the Messenger bridge does not declare itself available.

The server relays it to all clients, without keeping or replaying it. The
clients show it (a received bubble with three bouncing dots at the bottom of the
thread, « écrit… » in the list and under the name in the header) if the
`presence_en_ligne` mark is true: « Afficher qui est en ligne et qui écrit ».
Jasette never sends its own « typing » (the
`typing` command of the Signal and Telegram bridges exists, the interface does not use it).
### 5.12 « Quoi de neuf ? »: notes and statuses

A short **note** (or status), published in one gesture on several
services: the Instagram and Messenger inbox note, the WhatsApp
« About » text, the Telegram bio, the Bluesky profile
description, the Discord custom status. Google Messages and X do not
offer it; neither does Signal for now (signalmeow cannot
write the profile).

| Service | Bridge | What changes | Limit | Duration |
|---|---|---|---|---|
| `instagram` | `pont-ig` | inbox note (`usePolarisCreateInboxTrayItemSubmitMutation`) | 60 characters | 24 h (Instagram) |
| `messenger` | `pont-meta` | Messenger note (`useMWInboxTrayCreateNoteMutation`, privacy `FRIENDS`) | 60 characters | 24 h (Facebook) |
| `whatsapp` | `pont-wa` | « About » (`SetStatusMessage`, ephemeral 24 h) | 139 characters | 24 h |
| `telegram` | `pont-telegram` | bio (`account.updateProfile about`) | 70 characters | until cleared |
| `bluesky` | `pont-bluesky` | profile description (`app.bsky.actor.profile`) | 256 characters | until cleared |
| `discord` | `pont-discord` | custom status (`PATCH /users/@me/settings`, `custom_status`) | 128 characters | until cleared |

(characters = Unicode code points.) For services where it is a lasting bio
or status (WhatsApp, Telegram, Bluesky, Discord), the bridge **keeps the old value** before the
first note and **restores** it when cleared.

**Commands** (to each chosen service, one frame per service; the client
only sends to compatible services that are **ready**):

```json
{"svc":"instagram","cmd":{"cmd":"note_set","text":"Au chalet ce weekend 🏔️","audience":0,"source":"main","req":"n17"}}
{"svc":"instagram","cmd":{"cmd":"note_clear","req":"n18"}}
{"svc":"instagram","cmd":{"cmd":"notes_list"}}
{"svc":"instagram","cmd":{"cmd":"notes_contacts","on":true}}
```

- `text`: the note, 1 character at least, the service's limit at most
  (beyond: error, never silent truncation by the bridge).
- `audience` (Instagram only): **0** followers I follow back
  (default), **1** close friends. Messenger: always `FRIENDS`.
- `source`: `"main"` (written by hand, default) or `"musique"` (§ below).
  A `musique` note **replaces** a hand-written note, which the
  bridge **sets aside** (text and date, in `notes-etat.json`).
  `note_clear` with `"source":"musique"` only touches a music note:
  if a hand-written note is set aside and is less than 24 h old, the bridge
  **restores** it (a single publication: it replaces the music note);
  otherwise it clears. A current hand-written note is never cleared
  by music. An ordinary `note_clear` (`main`) clears everything, including
  the note set aside.
- `req` (optional): returned as is in `note_result`.
- **One action, one publication per service.** The bridge never tries
  twice, never loops; it answers `ok` without sending anything if the text is
  that of the current note (and `note_clear` without a current note). Extra
  safeguard: at most **6** publications (creation or clearing) per sliding
  hour for Instagram and Messenger, 20 for the others; beyond that,
  a « trop de publications » error.

**Bridge events**:

```json
{"ev":"note_moi","text":"Au chalet ce weekend 🏔️","time":1764160000000,"expires":1764246400000,"source":"main","audience":0}
{"ev":"note_moi","text":"🎵 Écoute Daft Punk","time":1764163000000,"expires":1764249400000,"source":"musique","audience":0,"main_text":"Au chalet ce weekend 🏔️","main_time":1764160000000}
{"ev":"note_result","op":"set","ok":true,"req":"n17"}
{"ev":"note_result","op":"set","ok":false,"error":"La note Instagram n'a pas pu être publiée (requête périmée).","req":"n17"}
{"ev":"notes","items":[{"conv":"340282366841710300949128","user":"1784…","username":"camille.t","text":"🎂 30 ans !","time":1764150000000}],"time":1764160000000}
```

- `note_moi`: **my current note** on this service (empty `text`: none;
  `expires` 0: no expiry). Emitted as soon as the bridge is ready (the bridge
  keeps it in `<data>/<service>/notes-etat.json`, 0600; an expired note
  is no longer announced), then on every change. `main_text` and
  `main_time` (optional): the hand-written note set aside by the
  music. The **server keeps the
  last one** of each service and **replays** it (§5.2, after `avatar_moi`).
- `note_result`: the result of a command (`op`: `set` or `clear`),
  `ok`, or `error`: a clear text, in French, for the user. A
  stale `doc_id` or a GraphQL error give an error, never a
  crash. Not replayed.
- `notes` (Instagram): the **contacts' notes**, one per author, complete
  list every time (replaces the previous one). `conv`: the author's one-to-one
  conversation if the bridge knows it (otherwise absent); `user`:
  their Instagram id; `time` (ms): its date. My own note is not in it.

**Reading contacts' notes.** Only if the
`notes_contacts` mark is true (passed like `presence_en_ligne`:
`JASETTE_NOTES=1|0` at launch, then `notes_contacts`). The bridge then reads
the tray (`IGDInboxTrayQuery`) as soon as it is ready, then **at most every
15 minutes**; `notes_list` returns the last read if it is less than
15 minutes old, otherwise does a new one. Three failures in a row: one-hour pause.
Disabled: no reading, no event; the server forgets `notes` and no longer
relays it.

**The server** relays the commands to the service's bridge, keeps the last
`note_moi` of each service and the last `notes` list (replayed), and
relays `note_result` to all clients.

Discord: the bridge stays « invisible » (no presence sent); the custom
status shows when the account is online elsewhere (phone,
computer).

**Meta's `doc_id`s** (Instagram, Messenger): default values in
the code, replaceable **without recompiling** through
`<data>/instagram/notes-docs.json` and `<data>/messenger/notes-docs.json`
(read on every request), `{"request name":"doc_id"}`:

```json
{"IGDInboxTrayQuery":"29231580869776032",
 "usePolarisCreateInboxTrayItemSubmitMutation":"28592645767037889",
 "usePolarisDeleteInboxTrayItemSubmitMutation":"28419182984337833"}
```

```json
{"MWInboxTrayNoteCreationDialogQuery":"30899655739648624",
 "useMWInboxTrayCreateNoteMutation":"25742693715382390",
 "MWInboxTrayNoteCreationDialogCreationStepContentMutation":"24060573783603122",
 "useMWInboxTrayDeleteNoteMutation":"9532619970198958"}
```

The requests go through the bridge session's **web** path (Instagram:
`POST https://www.instagram.com/api/graphql`, header
`X-Root-Field-Name`; Messenger: `POST /api/graphql/` on the session's
domain, `www.facebook.com` for a Facebook session), only once,
without automatic retry. Messenger only tries the fallback mutation
(`…CreationStepContentMutation`) if Facebook says it does not know the
first one (unknown document): never two creations.

**The clients.**

- « Moi » screen (desktop and Android): the « Quoi de neuf ? » bubble shows
  the current note (the most recent of the `note_moi`), a field, Publier and
  Effacer, the number of characters left for the **most
  limiting** service among those chosen; « Publier sur : Tout ▸ » (collapsed: a
  « Tout » checkbox, then one per connected compatible service; the Instagram
  audience) changes the `notes_services` mark, like the same selector in
  Settings > Quoi de neuf. After publishing, a ✓ or the error per
  service (`note_result`).
- Head: a contact's Instagram note, as a small bubble above their
  avatar (truncated text), if `notes_contacts`.
- Without a server (local bridges), the client does the server's work:
  `JASETTE_NOTES` variables, `notes_contacts` command.

**« What I'm listening to » (Spotify).** No Spotify API: the device reads its
local player (Linux desktop: MPRIS `org.mpris.MediaPlayer2.spotify`, title,
artist and `PlaybackStatus`; Android: `MediaSessionManager` for the
`com.spotify.music` package, with notification access). Only the device
named by `notes_musique` publishes, to the services in `notes_services`, with
`"source":"musique"`, a text truncated (…) to the limit of the most
limiting service, according to `notes_musique_format`:

- `artiste`: « 🎵 Écoute <artiste> »; a podcast: « 🎙️ Écoute
  <émission> » (the show's name, not the episode's);
- `genre`: « 🎵 Écoute du rock ! »; a podcast: « 🎙️ Écoute un
  podcast ». Unknown genre: like `artiste`. The genre comes from
  **MusicBrainz** (public API without a key, `GET
  https://musicbrainz.org/ws/2/artist/?query=artist:"<nom>"&fmt=json`:
  the `tags` of the first artist, the most voted; translated for common
  genres, otherwise as is), **only** with this format, at most one
  request per second, User-Agent `Jasette/0.1
  (https://jonathanguernon.net/jasette)` without any personal data, and
  a local artist → genre cache (never the same artist twice);
- `titre`: « 🎵 Titre — Artiste ».

In English: « Listening to Daft Punk », « Listening to rock! »,
« Listening to a podcast ». A podcast is recognized by `mpris:trackid`
containing `spotify:episode:` or `/episode/` (a song:
`spotify:track:`), the show being in `xesam:album` (otherwise
`xesam:artist`); on Android, by the media id (`METADATA_KEY_MEDIA_ID`)
containing `episode`, the show in the album, otherwise the artist (assumed, to
check on the first try).

The artist (or genre) chosen for a 15-minute period is the one that
**played the longest** during that period, not just the
last one. Anti-burst, on the device:

- at most **one** publication every **15 minutes**, and only if the
  text has changed since the last music publication (or if the current
  note is not a music note);
- **music goes over the hand-written note** while it
  plays (the bridge sets it aside); the « Moi » screen says so: « 🎵 La
  musique remplace ta note pendant que tu écoutes »;
- a pause clears nothing: after **20 minutes** without playback, only
  once, `note_clear` with `"source":"musique"`; the bridge restores the
  hand-written note if it is less than 24 h old, otherwise it clears.
### 5.13 Groupes: channels, servers and communities

The **Groupes** tab (Android: bottom bar `Inbox · Favoris · Groupes ·
Archives · Moi`; desktop: an entry in the left column) gathers
**only large spaces** of the channel or community kind. Groups of
people (Messenger, WhatsApp, Signal, Instagram, Google RCS/MMS, X,
Bluesky, ordinary Telegram groups, Discord private groups) do **not**
go there: they stay in the inbox, as before.

**Conversation fields** (`conversations` and
`conversation` events, all optional; an older bridge does not send them and
everything stays as before):

- `large` (boolean): a large space (see `kind`). Only this field decides
  the classification in the clients.
- `kind` (string): the kind of large space, for the icon and
  grouping:
  - `"server"`: a text or announcement channel of a **Discord server**;
  - `"channel"`: a Telegram **channel** (broadcast);
  - `"supergroup"`: a Telegram **supergroup**;
  - `"community"`: a WhatsApp **community** (the parent group);
  - `"community_group"`: a group attached to a WhatsApp community (including
    its announcement group: see `announce`);
  - `"newsletter"`: a WhatsApp **channel**;
  - `"community_chat"`: a community chat of a Facebook Group
    (Messenger);
  - `"broadcast"`: a **broadcast channel** (Instagram, Messenger);
  - `"subreddit"`: a **subreddit chat** (Reddit; parent `sr:<name>`).
  A client ignores a value it does not know (generic icon).
- `announce` (boolean): only administrators write there (WhatsApp announcement
  group, Discord announcement channel).
- `parent` (string): the id, specific to the service and **without prefix**, of
  the space that contains it: the Discord server (`g<guild>`), the
  WhatsApp community (the id of the parent conversation, if it is in
  the list). `parent_name`: its name.
- `section` (string): the channel's category (Discord); `section_order`
  (integer): its position; `order` (integer): the channel's position within its
  category. Clients sort by `section_order`, then `order`, then
  name; a channel without a category comes first.
- `mentions` (integer): the unread messages that mention me, when the service
  counts them itself (Discord: `mention_count` from the `read_state`;
  Telegram: `unread_mentions_count`).

**Message fields** (`message` and `messages` events, optional):

- `mentions_me` (boolean): the message mentions me (Discord: `@me`,
  `@everyone`, `@here`, one of my roles; Telegram: mention or
  `@me`; WhatsApp: mention of my number or my LID);
- `reply_to_me` (boolean): it replies to one of my messages.
- `sender_id` (string): the author's id at the service, without prefix
  (Discord: channels and private groups; Messenger, Instagram: FBID;
  WhatsApp: JID; Signal: ACI; Telegram: `u<id>`), on other people's
  messages in a group. Their photo arrives separately, through `sender_avatar`.

**Images** (optional events; `path` is rewritten in server mode
like any `path` key, §6):

- `{"ev":"avatar","conv":"<parent>","path":…}`: the icon of a **parent**
  (Discord server `g<guild>`…), like a conversation's avatar; the
  client prefixes `conv` as usual. Clients show it on the
  parent's row, in its header, and for its channels without their own image.
  Without an icon: the name's initial.
- `{"ev":"sender_avatar","service":"discord","id":"<sender_id>","path":…}`:
  an author's photo, shown next to their messages in a space or a
  group. The Discord bridge downloads it **lazily**: only
  for loaded or received messages, once per address, at most 20 per
  minute (on top of the CDN pace); a photo already on disk is
  given again without network with each history page. The
  server-specific avatar (`member.avatar`) first, otherwise the account's; without an avatar,
  nothing: the clients use the initial.
  The Messenger and Instagram bridges do the same in groups (encrypted
  or not): `sender_id` is the author's FBID, `service` is
  `messenger` or `instagram`; once per person and per session, at
  most 20 downloads per minute, photos taken from the one-to-one threads'
  cache.
  The WhatsApp, Signal and Telegram bridges too, with more caution
  (`photos_auteurs.go`, same file in all three):
  - WhatsApp: the author's `GetProfilePictureInfo` (same files as
    one-to-one thread photos); Signal: the photo from the phone's address book
    if we have it, otherwise the author's profile and their encrypted
    photo (profile key); Telegram: the user's small profile
    photo;
  - lazy: only for the authors of messages actually
    loaded or received in a group;
  - once per person per day, with state on disk
    (`<data>/<service>/auteurs.json`): an already known photo is
    given again without network (once per session, the server replays it);
  - at most 10 requests per minute per service, spread out (one every
    6 s), and 200 per day; a single small queue (32), never a
    burst when opening a large group: an author who does not get in
    waits to be seen again;
  - a refusal from the service (rate limit, privacy, no photo,
    server error) keeps the initials, with no new attempt before the
    next day; a transient failure (network, bridge not connected) is not
    recorded.
- `{"ev":"avatars_groupe","conv":…,"members":[{"name":…,"color":…,"path":…},…]}`:
  for a **group without its own image**, the photos of its first members
  (2 to 4). Desktop and Android compose the same mosaic from them (two
  diagonally, three in a triangle, four in a grid; Android also in
  notifications). Any bridge may send it (Google, Messenger,
  Instagram, WhatsApp, Signal, Telegram): `color` may be empty
  (default color), `path` empty (initials). The
  Messenger bridge sends it with each list, for the groups shown, with
  member photos from the same cache as one-to-one threads (once per
  person per day). WhatsApp and Signal send it after the thread
  images of each list, for their groups without an image, with the
  known members and **only the photos already on disk** (one-to-one
  threads, authors): no extra request. Telegram, which does not give the
  member list without a request, takes the group's last kept
  authors. No mosaic without at least two members and one photo.

**How a bridge makes spaces appear in Groupes**: the clients
know no particular service in the Groupes tab; everything
relies on the fields above. A bridge (Telegram, WhatsApp, Messenger,
a future Reddit bridge…) that emits them appears there without changing the clients.

1. `large: true`: the conversation goes into Groupes, in its
   service's section (one per service, collapsible).
2. Without `parent`: its own row in the section (photo, name, preview),
   with its kind's icon (`kind`).
3. With `parent`: conversations with the same `parent` are grouped under
   **a parent row** (name `parent_name`, icon from the parent's `avatar`
   event, number of unread and mentions). Tapping it opens
   the parent: its channels sorted by `section` / `section_order` / `order`
   / name. If the parent is itself a conversation in the list (a
   WhatsApp community), it comes first among its channels, without a separate
   row.
4. Mentions (`mentions`, `mentions_me`, `reply_to_me`) are counted on
   the channel and on the parent, once each.

**Mark all as read**: each service section's header and
an open parent's header carry an « open envelope » button
(hidden without unread). It opens a confirmation (« Tout marquer comme
lu ? »; « Les 12 salons non lus de Discord seront marqués comme lus. » or
« Les 4 salons non lus de *Pixel Nord*… »). Once confirmed, the client marks as read
right away, locally, the unread spaces (or those with mentions) of the
section or the parent, and sends an ordinary `read` for **each
of them only** (never for an already read space). The bridges spread them out:
Discord sends them at the REST pace (400 ms between requests; no bulk ack,
`/read-states/ack-bulk` is not in discordgo) and only acks a channel that
has unread messages; Telegram does nothing for a dialog without unread or
mentions, and otherwise spaces its `read`s by at least 400 ms.

**Inbox rule** (client side; the server filters
nothing): « the inbox is for chat ».

1. A conversation without `large` goes into the inbox, as
   before, and **never** into Groupes.
2. A `large` conversation goes **only** into Groupes, **never** into
   the inbox nor the per-service views, even with a
   mention, a reply to me or a pin. Favorites, Head and Private
   keep their own rules.
3. Mentions are visible **in Groupes**: an `@N` badge on the channel and
   on the server (`mentions`, plus messages received with `mentions_me`
   or `reply_to_me` since the last read, kept in memory by
   each client), and the Groupes tab badge (red if there is a
   mention). The Inbox badges do not count `large` spaces.
4. Notifications: a `large` conversation only notifies on a mention
   or a reply to me. Tapping the notification opens the space through
   the Groupes tab (on desktop: the Discord server that contains it).

**Presentation**: one collapsible section per service (service badge,
number of unread spaces; the collapsed state is kept on the device), then
the generic rules above: Discord shows its servers, WhatsApp
its communities, Messenger the Facebook Groups of its community
chats, Telegram its channels and supergroups (without parent), Reddit
its chats grouped by subreddit.

**Preloading**: the server **never** preloads the messages of a
`large` conversation (§5.8); history is only requested when opening.

**What each bridge exposes**:

- Discord: servers' text and announcement channels (§5.4), `mentions`,
  `mentions_me`, `reply_to_me`.
- Reddit: subreddit chats (`subreddit`, parent `sr:<name>` with its
  icon through `avatar`), `mentions_me` (my `u/…` name or a Matrix mention),
  `reply_to_me`. Assumed recognition (§5.4).
- Telegram: channels (`channel`) and supergroups (`supergroup`);
  `mentions` (`unread_mentions_count` of dialogs); `mentions_me`
  (`mentioned` flag, also raised for a reply to me); `reply_to_me`
  if the quoted message is in the bridge's database. `read` also reads the
  mentions (`messages.readMentions`) when there are some, otherwise Telegram would
  return them with the next list.
- WhatsApp: communities (`community`) and their groups
  (`community_group`, `parent` = the parent's JID), `announce`;
  `mentions_me` (my number or my LID), `reply_to_me`. **Not channels**
  (`newsletter`): the bridge leaves them out; it would need
  `GetSubscribedNewsletters` at connection and `GetNewsletterMessages` for
  history (GraphQL requests with changing identifiers), and to avoid
  any read or view receipt.
- Messenger: community chats (`community_chat`:
  `COMMUNITY_GROUP`, `COMMUNITY_SUB_THREAD`, `DISCOVERABLE_PUBLIC_CHAT`…)
  and broadcast channels (`broadcast`: `COMMUNITY_BROADCAST_*`,
  `DISCOVERABLE_PUBLIC_BROADCAST_CHAT*`), `parent` = the Facebook Group's
  thread. Only those that messagix syncs (sync groups 1
  and 95): a never-opened chat may be missing. They no longer go
  into the archives (« community » folder).
- Instagram: **nothing** for now; instameow's types do not
  distinguish broadcast channels (the bridge logs
  `sous_type` and `diffusion` at debug level to recognize them later).
- Google Messages, Signal, X, Bluesky: only groups of
  people; nothing new.

### 5.14 Bridge texts and language: `system`

The bridges write some texts themselves, **in French**: removed
message (« 🚫 Message retiré »), attachment (« 📷 Photo », « 📎 Pièce
jointe »), forwarded message (« ↗️ Message transféré »), preview
(« 🔒 Conversation chiffrée », « Demande de message · … »), service
messages (`kind` `admin`: « Alice a ajouté Bob », « 📞 Appel »…). They do not
know the interface's language, and the server caches these texts
as is.

**The client translates them at display time** (bubble, list preview,
notification, search): it recognizes a row's exact string, its
start (« ↗️ Message transféré … », « 📊 Sondage : … ») or its shape
(« {a} a quitté le groupe »; the open-ended shapes, « {a} a ajouté {b} »,
only in a `kind` `admin` message). Tables: `src/ponts_langue.rs`
(desktop) and `Langue.kt` (Android), identical (a desktop test checks it).
Old bridges and old caches are therefore translated too. A bridge that
adds a text must add it to both tables.

**Neutral `system` field** (optional, recent bridges): on a message whose
**entire text** is a fixed service message, a code; the client then shows
the code's text in its language, and `text` otherwise (unknown code, old
client). `text` stays filled in, in French, for old clients.

```json
{"id":"…","conv":"…","text":"🚫 Message retiré","system":"deleted","kind":"discord",…}
```

| `system` | French text | bridges |
|---|---|---|
| `deleted` | 🚫 Message retiré | all (X, Signal used to write « 🚫 Message supprimé », Reddit « Message retiré ») |
| `call` | 📞 Appel | Telegram |
| `history_cleared` | Historique effacé | Telegram |
| `safety_number_changed` | 🔐 Le numéro de sécurité de cette personne a changé | Signal |
| `decrypt_failed` | ⚠ Un message n'a pas pu être déchiffré : vérifie dans Signal sur le téléphone | Signal |

Only final states: a provisional text (« ⏳ Message en
attente », « 🔒 Message chiffré pas encore lisible ») is replaced later
by the real message, and has no code (recognizing the string
is enough). Conversation previews (`preview`) have no code.

### 5.15 Contacts' stories

A **ring** around the avatar of a contact who has an active Instagram or
Facebook story; tapping it opens the story **outside Jasette** (browser
or official app). Jasette does not display the story, downloads no
media and **never** marks a story as seen at Meta.

**Bridge event** (complete list every time, it replaces the
previous one for that service):

```json
{"ev":"stories","items":[{"conv":"340282366841710300949128","user":"1784…","username":"camille.t","latest":1764160000000,"until":1764246400000,"seen":false,"link":"https://www.instagram.com/stories/camille.t/","service":"instagram"}],"time":1764160500000}
{"ev":"stories","items":[{"conv":"100004…","user":"100004…","latest":1764160000000,"until":1764246400000,"seen":false,"link":"https://www.facebook.com/stories/100004…","service":"facebook"}],"time":1764160500000}
{"ev":"stories","items":[],"time":1764160500000,"indispo":"Pour les stories Facebook, reconnecte Messenger « Avec Facebook »."}
```

- `conv`: the contact's one-to-one conversation at this bridge (like
  `notes`); a contact without a conversation is not announced.
- `latest` (ms): their most recent story (0: unknown); `until` (ms):
  its expiry; `seen`: already seen (in the official app or elsewhere);
  `link`: to open; `service`: `instagram` or `facebook`.
- `indispo` (optional): why this service gives nothing, in French,
  for the user (under the setting's checkbox).

**Reading.** Only if the `stories` mark is true (passed like
`notes_contacts`: `JASETTE_STORIES=1|0` at launch, then the
`stories` command). As soon as the bridge is ready, then **at most every 20
minutes**, a single read request; three failures in a row: one-hour
pause.

- Instagram (`pont-ig`): `GET https://www.instagram.com/api/v1/feed/reels_tray/`
  with the bridge's web session (the website's story tray: `user.pk`,
  `username`, `latest_reel_media`, `expiring_at`, `seen`). Muted
  accounts are left out. Never `media/seen`, never any media.
- Facebook (`pont-meta`): Messenger's sync does not provide them
  (`storyContactSyncFromBucket` arrives empty). It needs facebook.com's story
  tray, a web GraphQL request (`POST
  /api/graphql/`) with a **« Avec Facebook »** session
  (messenger.com's session has no access to it: `indispo` says so). Its `doc_id` changes
  with the website: no default value, it is set without recompiling in
  `<data>/messenger/stories-docs.json`, `{"nom":"<x-fb-friendly-name>",
  "doc_id":"…","variables":{…}}` (read from the browser's dev tools on
  facebook.com). The response is read without depending on its exact shape: any
  node with `story_bucket_owner.id` (or `__typename` `StoryBucket` and
  `owner.id`) is a person; beneath it, the largest `creation_time`,
  `expiration_time`, and `is_bucket_seen_by_viewer` (or `is_seen_by_viewer`,
  `seen_by_viewer`). The link: `https://www.facebook.com/stories/<id>`.

**The server** keeps each bridge's last `stories` list and
replays it (after `notes`); it forgets it and no longer relays anything when the
setting is disabled. Without a server (local bridges), the client does this
work: `JASETTE_STORIES` at launch, `stories` command.

**The clients.** The ring shows if `until` is in the future, `seen` is
false, and `latest` is greater than `stories_ouvertes[id]` (the client's
id, with the service prefix); otherwise nothing (no grey ring).
Tapping the ring opens `link` (Android: `ACTION_VIEW`, the official app
takes it if installed; desktop: like other links) and sets
`stories_ouvertes[id] = latest` (shared mark: the ring disappears on
all devices, and comes back with a more recent story). Instagram
ring: gradient yellow #feda75 → orange #fa7e1e → pink #d62976 →
purple #962fbf → #4f5bd5, a small gap between the ring and the photo;
Facebook: gradient blue #1877f2 → #00c6ff. Everywhere the contact's avatar
appears (inbox, archives, open groups, Head, favorites, search, card,
conversation header); not on an automatic group's icon.
Where tapping the avatar already does something else (opening the card, changing the
photo), that gesture is kept: the story opens through the card's « Voir la
story » button.
## 6. Files

Events contain **server** file paths:
`avatar.path`, `avatar_moi.path`, `avatars_groupe.members[].path`,
`media.path`… (the WhatsApp, Signal and X bridges only use `path`:
`avatar`, `avatar_moi`, `media`; their files are under
`<media>/avatars/` and `<media>/pieces/`). The client downloads them into a local cache and rewrites the
paths before passing the event to the interface. `distant.rs` rule:
any string value that **starts with `/`** under a `path`, `avatar`,
`photo`, `image`, `thumb` or `fichier` key, at any depth. If the
download fails, the event goes through as is; except `media`, which
becomes a failure (`path` removed, `error`). `media` events are handled on their
own thread: other events never wait for them.

Clients only request (`download`) the images **on screen**, or
nearly, of the open thread (and the first ones of the gallery): nothing for
closed threads nor for off-screen history; a failed media is
requested again only on a user gesture.

### 6.1 Downloading: `get`

```json
{"get":{"id":7,"chemin":"/home/…/media/avatars/ab12.jpg","sha256":"<hex ou vide>"}}
```

- `id`: integer chosen by the client, unique among its pending requests.
- `sha256`: that of the local copy, if it exists (hex, or empty); if the file has not
  changed, the server answers without resending it.

Responses (`fichier` frames, interleaved with events):

```json
{"fichier":{"id":7,"taille":51234,"sha256":"…","donnees":"<base64>","fin":false}}
{"fichier":{"id":7,"donnees":"<base64>","fin":false}}
{"fichier":{"id":7,"donnees":"<base64>","fin":true}}
{"fichier":{"id":7,"inchange":true,"taille":51234,"sha256":"…","fin":true}}
{"fichier":{"id":7,"erreur":"chemin refusé","fin":true}}
```

Chunks of 192 KiB at most (before base64), in order; the last one carries
`fin: true` (it may be empty). Write to a temporary file, then
rename.

A client's `get`s are queued (reading its commands is
never blocked) and served 2 at a time. Beyond 48 pending, or
after 90 s of waiting, the oldest are dropped:
`{"fichier":{"id":7,"erreur":"abandonné : trop de fichiers en attente","fin":true}}`;
the client will ask again if it still needs it.

The server only serves regular files:

- under the media folder (`JASETTE_MEDIA`, otherwise `<data>/media`);
- or under Jasette's data folder, but only images,
  sounds, videos, PDFs and vCards (by extension) — never `session.json`, the
  databases or the cookies;
- never under `<data>/serveur` (key, certificate, tokens, uploads);
- absolute path, without any `..` segment; symbolic links are
  resolved and the target must stay within these roots; the last element is
  opened without following links.

### 6.2 Uploading: `put` (for `send_media`)

```json
{"put":{"id":8,"nom":"photo.jpg","donnees":"<base64>","fin":false}}
{"put":{"id":8,"donnees":"<base64>","fin":false}}
{"put":{"id":8,"donnees":"<base64>","fin":true}}
```

- `nom` in the first frame (cleaned by the server: base name, without
  `/` or leading `.`). Chunks of any size (one line ≤ 4 MiB; 256 KiB
  recommended). An empty file: a single frame, empty `donnees`, `fin: true`.
- 200 MiB at most per file, 8 uploads in progress at most per connection.
- Response, at the end (or as soon as there is an error):

  ```json
  {"depose":{"id":8,"chemin":"/…/serveur/depots/9f3c…/photo.jpg","taille":123456}}
  {"depose":{"id":8,"erreur":"fichier trop gros"}}
  ```

- Then: `{"svc":"google","cmd":{"cmd":"send_media","path":"<chemin>",…}}`.
  Uploads are erased after one hour, or if the connection drops
  mid-upload.
- **Custom contact photo** (§5.5, « Custom contacts rule »): the
  first frame also carries `"garder":"contact"`. At the end, the server
  keeps the file (jpg, png or webp, 8 MiB at most) under
  `<media>/contacts/<SHA-256, 32 hex>.<ext>` (same content, same
  file), erases the upload and returns that path in `depose.chemin`; it
  is served by `get` like the other media. A photo that no
  `contacts_perso` entry names anymore is erased after one day.

## 7. Server data

`<data>` = `JASETTE_DATA`, otherwise `$XDG_DATA_HOME/jasette`, otherwise
`~/.local/share/jasette` (the same folder as the bridges).
Each bridge has its folder, as 0700: `<data>/whatsapp/`,
`<data>/signal/`, `<data>/x/`, `<data>/telegram/`, `<data>/bluesky/`, `<data>/discord/`, `<data>/reddit/`, `<data>/linkedin/`, `<data>/imessage/` (SQLite databases and session: never
served by `get`, §6.1). On a Mac, `<data>` follows the same rule
(`JASETTE_DATA`, otherwise `~/.local/share/jasette`); a LaunchAgent should
set `JASETTE_DATA` explicitly, and the command-line commands
(`--jumeler`…) must see the same value.
`<data>/serveur/` (0700) contains `cert.pem`, `cle.pem`,
`appareils.json` (names, SHA-256 of tokens, dates), `jumelage.json` (current
code), `marques.json` (§5.5, with `archives_depuis` in addition; written through a temporary file then rename,
the previous version in `marques.json.bak`; an unreadable file is set
aside, never overwritten), `cache-<service>.json` (lists and messages from §5.8;
an unreadable file is ignored) and `depots/`, all as 0600. The logs (standard error) never
contain a token, a code or a cookie.

## 8. Frame summary

| Direction | Frame | When |
|---|---|---|
| S→C | `{"jasette":"serveur","version":1,"nonce":…}` | greeting |
| C→S | `{"jumeler":{"nom","nonce","preuve"}}` | pairing |
| S→C | `{"jumele":{"jeton","nom","preuve"}}` | pairing succeeded |
| C→S | `{"auth":{"jeton"}}` | connection |
| S→C | `{"auth":"ok","nom","services":[…]}` | connection accepted |
| S→C | `{"erreur":…,"texte":…}` | refusal, then closing |
| C→S | `{"svc":…,"cmd":{…}}` | command for a bridge |
| S→C | `{"svc":…,"ev":{…}}` | event from a bridge |
| S→C | `{"svc":…,"ev":{"ev":"messages",…,"cache":true}}` | cache copy, before the bridge's response (§5.8) |
| C→S | `{"rejouer":"<svc>"}` | request a service's state again |
| ↔ | `{"ping":n}` / `{"pong":n}` | heartbeats |
| S→C | `{"marques":{"head","favoris","epingles","archives","privees","moods","emojis","groupes_auto","garder_archives","cacher_apres_jours","presence_en_ligne","sons_conversation","notes_contacts","notes_musique","notes_musique_format","notes_services","stories","stories_ouvertes","sourdine","spam","version"[,"id","refus"]}}` | replay, change |
| C→S | `{"marques":{"head","favoris","epingles","archives","privees","moods","emojis","groupes_auto","garder_archives","cacher_apres_jours","presence_en_ligne","sons_conversation","notes_contacts","notes_musique","notes_musique_format","notes_services","stories","stories_ouvertes","sourdine","spam","version"[,"id"]}}` | local change |
| S→C | `{"svc":…,"ev":{"ev":"presence","item":{"conv","user","online","last_active"}}}` | presence (§5.10), also at replay |
| S→C | `{"svc":…,"ev":{"ev":"typing","conv","on"[,"name","audio"]}}` | « typing » (§5.11) |
| C→S | `{"svc":…,"cmd":{"cmd":"note_set","text","audience","source"[,"req"]}}` | publish my note (§5.12) |
| C→S | `{"svc":…,"cmd":{"cmd":"note_clear"[,"source","req"]}}` | clear my note (§5.12) |
| S→C | `{"svc":…,"ev":{"ev":"note_moi","text","time","expires","source","audience"}}` | my current note (§5.12), also at replay |
| S→C | `{"svc":…,"ev":{"ev":"note_result","op","ok"[,"error","req"]}}` | result of a publication (§5.12) |
| S→C | `{"svc":"instagram","ev":{"ev":"notes","items":[…],"time"}}` | contacts' notes (§5.12), also at replay |
| C→S | `{"svc":"instagram"|"messenger","cmd":{"cmd":"stories","on"}}` | read stories or not (local bridges, §5.15) |
| S→C | `{"svc":"instagram"|"messenger","ev":{"ev":"stories","items":[…],"time"[,"indispo"]}}` | contacts' stories (§5.15), also at replay |
| C→S | `{"get":{"id","chemin","sha256"}}` | download |
| S→C | `{"fichier":{"id",…}}` | chunks or error |
| C→S | `{"put":{"id","nom","donnees","fin"}}` | upload |
| S→C | `{"depose":{"id","chemin"|"erreur"}}` | end of upload |
| C→S | `{"apercu":{"id","url"}}` | link preview (§5.9) |
| S→C | `{"apercu":{"id","url","title","description","site","image"|"erreur"}}` | response, to this client alone |
| C→S | `{"mcp":{"id","action"[,"envoi"]}}` | MCP connection for Claude (§9) |
| S→C | `{"mcp":{"id","ouvert","jeton","port","adresses",…}}` | MCP connection state |

## 9. MCP connection (Claude)

The server can offer an **MCP server** (Model Context Protocol) so that
Claude (claude.ai, Claude Code) can read the user's messaging. It is
**closed by default** and only opens on request (the « Ouvrir ma
connexion MCP » button in the settings, or `jasette-serveur --mcp ouvrir`).

### 9.1 Transport and token

- **Streamable HTTP** (official Go SDK `github.com/modelcontextprotocol/go-sdk`),
  over plain HTTP, on its **own port**: **47810** by default
  (`--mcp-port`, or `JASETTE_MCP_PORT`), on the same interfaces as the
  server (all, or `--ecoute`), so also `127.0.0.1`. Endpoint:
  `http://<host>:47810/mcp`.
- Each request requires the **token**: `Authorization: Bearer <jeton>`, or,
  for a client that cannot send a header (claude.ai), the secret
  URL `/mcp/<jeton>`. Otherwise: `401`; after 20 wrong tokens in
  10 minutes from one address: `429`. Closed: nothing listens.
- The token: 32 random bytes in base64url (43 characters), created at
  opening, kept in `<data>/serveur/mcp.json` (0600). **Closing
  revokes it** (reopening creates another one); « regenerate » replaces it:
  the old one's sessions drop immediately. It is never written to the
  logs (nor the URL that may carry it).
- The SDK's « local host » DNS-rebinding protection is disabled: behind
  a tunnel or a proxy, requests arrive on 127.0.0.1 with the public name
  in `Host`. The token protects each request.
- Plain HTTP: on the local network, the token travels in the clear. For claude.ai,
  a **public HTTPS** URL in front of port 47810 is needed anyway
  (Tailscale Funnel, Cloudflare Tunnel, reverse proxy with a certificate).

### 9.2 Tools

Conversation ids prefixed like the marks (§5.5). The data comes
from the server's cache (§5.8) and, if needed, from the bridge.

| Tool | Role |
|---|---|
| `lister_conversations` | conversations, most recent first: `service`, `nom`, `dernier_message`, `non_lu`, `marques`, `archivee`; filters `service`, `marque` (`head`, `favoris`, `epingles`, `archives`), `non_lus_seulement`, `inclure_archives`, `limite` |
| `lire_messages` | messages of a conversation (`conversation`, `nombre` ≤ 100); older ones: pass `suite` back in `avant` |
| `chercher_messages` | `texte` (ignoring accents and case) in the server's copy and, except Google, through the bridges' `search_messages` |
| `etat_services` | state, account, conversations and unread of each service |
| `envoyer_message` | **only if allowed** (separate checkbox, off by default, reset to off on closing): existing `conversation`, `texte` ≤ 4000 characters; 5 sends per minute and 30 per hour at most |

Nothing else: no tool marks as read, archives, deletes or
reacts.

- **Private conversations** (`privees` mark, §5.5) are excluded from
  all tools: absent from lists, counts and search
  results; `lire_messages` and `envoyer_message` report them as unknown.

- **Nothing is marked as read.** The server never sends `read`, and the
  bridges' `messages` command marks nothing. The bridges' responses to the
  MCP's requests (`messages`, `search_messages`, and their `error`) go
  **only to the MCP** (and the cache), never to the devices: their interface does not
  take them for an open conversation. If there is at the same time a
  request from a device for the same conversation, the response goes to it
  first. A `conversations` list requested again by the MCP (when the
  cached one is more than a minute old) goes to everyone, as usual, and sending
  (`sent`, `message`) too.
- **Log**: each tool call (name, service or conversation, number
  of characters, result, duration), never a message's content nor the
  searched text.

### 9.3 Device control: `mcp` frame

C→S (an authenticated connection, §4):

```json
{"mcp":{"id":4,"action":"etat"}}
{"mcp":{"id":5,"action":"ouvrir"}}
{"mcp":{"id":6,"action":"fermer"}}
{"mcp":{"id":7,"action":"regenerer"}}
{"mcp":{"id":8,"action":"envoi","envoi":true}}
```

S→C, **to this client only**, after the action:

```json
{"mcp":{"id":5,"ouvert":true,"jeton":"<43 caractères>","envoi":false,"port":47810,"chemin":"/mcp","adresses":["192.168.1.20","127.0.0.1"],"ecoute":true}}
```

- `jeton`: only if `ouvert` (43 characters). `adresses`: the server's IPv4 addresses (without
  Docker), then `127.0.0.1`; the client first shows the host through which it
  reaches the server itself. `ecoute`: false if the port could not be
  opened (`erreur` says why).
- Failure: the same fields, plus `"erreur":"…"` (unknown action,
  `regenerer` or `envoi` while the connection is closed).

From the command line (on the server): `jasette-serveur --mcp etat|ouvrir|fermer|regenerer|envoi-oui|envoi-non`
(the running server applies the change within 2 seconds).

### 9.4 Connecting Claude

Claude Code:

```sh
claude mcp add --transport http jasette http://<hôte>:47810/mcp --header "Authorization: Bearer <jeton>"
```

claude.ai (Settings > Connectors > Add custom connector):
claude.ai reaches the server from the Internet and does not send a custom
header: it needs a **public HTTPS** URL to port 47810, and the secret
URL `https://<public name>/mcp/<jeton>`. Your choice (nothing is installed
by Jasette): `tailscale funnel 47810` (`*.ts.net` name), Cloudflare Tunnel
(`cloudflared tunnel --url http://localhost:47810`, or a named tunnel), or
a reverse proxy (Caddy, nginx) with a certificate, in front of
`http://127.0.0.1:47810`. Regenerating the token changes the secret URL.
