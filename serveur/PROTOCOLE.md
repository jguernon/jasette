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
- SNI: the client sends the host as typed when it is a DNS name, otherwise
  `jasette-serveur` (the server ignores it; Tailscale Funnel routes by it).
- **Without Tailscale on the other devices** (« moins sécuritaire », off by
  default; desktop app, Réglages > Serveur Jasette): the server machine's own
  Tailscale forwards a Funnel port (443, 8443 or 10000, the first one free)
  to the server, as raw TCP: `tailscale funnel --bg --proxy-protocol 1 --tcp
  PORT tcp://127.0.0.1:47800`. The server is then reachable from the whole
  Internet at `<machine>.<tailnet>.ts.net:PORT`; TLS is still ended by the
  server itself, so the pinned fingerprint is unchanged and pairing and
  tokens protect it as before. For a `….ts.net` name typed **without a
  port**, a client tries 47800 (through Tailscale) and then Funnel's ports
  (443, 8443, 10000), with short waits, so that the same address works with
  or without Tailscale; it keeps the first one that greets as a Jasette
  server (§2) and, once paired, shows the pinned fingerprint. Any other
  address is tried on its own port only (47800 by default).
- **PROXY line**: a connection from the server machine itself (loopback) may
  start with one PROXY protocol v1 line (`PROXY TCP4 <src> <dst> <sport>
  <dport>\r\n`) before the TLS bytes; its source becomes the client's
  address for the attempt limiter (§3.1). A local connection that starts
  with TLS is taken as is.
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
- **Demo mode only** (`-demo`, §12): a **permanent code** (`-demo-code`,
  `246810` by default) is also accepted, any number of times, and never
  expires; the proofs and the verification code are computed exactly as
  for a normal code, and the attempt limit applies. A normal server has no
  such code.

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
`google`, `messenger`, `instagram`, `threads`, `whatsapp`, `signal`, `x`, `telegram`,
`bluesky`, `discord`, `reddit`, `tiktok`, `linkedin`, `slack`, `groupme`, `irc`,
`matrix`, `mastodon`, `xmpp`, `zulip`, `snapchat`, `imessage`. All but the first three are **optional**: the server only launches them if their
binary is present (`jasette-threads`, `jasette-wa`, `jasette-signal`, `jasette-x`,
`jasette-telegram`, `jasette-bluesky`, `jasette-discord`, `jasette-reddit`, `jasette-tiktok`, `jasette-linkedin`,
`jasette-slack`, `jasette-groupme`, `jasette-irc`, `jasette-matrix`,
`jasette-mastodon`, `jasette-xmpp`, `jasette-zulip`, `jasette-snapchat`,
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

`svc`: `google`, `messenger`, `instagram`, `threads`, `whatsapp`, `signal`, `x`, `telegram`, `bluesky`, `discord`, `reddit`, `tiktok`, `linkedin`,
`slack`, `groupme`, `irc`, `matrix`, `mastodon`, `xmpp`, `zulip`, `snapchat` or `imessage`.
`cmd`: exactly the command one would write on the bridge's standard input
(see the header of `pont/main.go`, `pont-meta/main.go`, `pont-threads/main.go`, `pont-wa/main.go`,
`pont-signal/main.go`, `pont-x/main.go`, `pont-telegram/main.go`,
`pont-bluesky/main.go`, `pont-discord/main.go`, `pont-reddit/main.go`, `pont-tiktok/main.go`, `pont-linkedin/main.go`,
`pont-slack/main.go`, `pont-groupme/main.go`, `pont-irc/main.go`, `pont-matrix/main.go`,
`pont-mastodon/main.go`, `pont-xmpp/main.go`, `pont-zulip/main.go`, `pont-snapchat/main.go` and `pont-imessage/main.go`).
The server relays **any** command as is, known to it or not (the
channel directory of §5.13 bis, `edit`, `retirer`, `reseaux`,
`ajouter_reseau`, `retirer_reseau`, `membres`, `cle_recuperation`,
`contacts`, `login_code`…): there is no list of allowed commands. It never
logs a command's contents (passwords, API keys, tokens, recovery keys,
cookies), and masks such fields if a bridge prints them on its error
output. Particulars:

- `{"cmd":"quit"}` is **ignored**: the bridge belongs to the server.
- `{"cmd":"delete","conv":"<id>"}`: deletes the conversation (§5.6).
- `{"cmd":"create_group","members":[…],"name":"…","photo":"…"}`: creates a group (§5.6 bis).
- `{"cmd":"set_group_photo","conv":"<id>","photo":"…"}`: changes an
  existing group's photo (§5.6 ter).
- `send_media`: `path` must be a path **returned by an upload** (§6.2);
  any other path is refused. Likewise `photo` for `create_group` (when
  given) and `set_group_photo` (always).
- Service not offered, or bridge restarting: the server answers
  this client alone with an error event:
  `{"svc":"google","ev":{"ev":"error","where":"serveur","text":"…"}}`.

### 5.1 bis Replying to a message: `reply_to`

```json
{"svc":"signal","cmd":{"cmd":"send","conv":"<id>","text":"Oui !","tmp_id":"tmp_1","reply_to":"<message id>"}}
{"svc":"signal","cmd":{"cmd":"send_media","conv":"<id>","path":"<path returned by put>","reply_to":"<message id>"}}
```

`reply_to` is the `id` of a message of the same conversation, as the
bridge gave it (`message` / `messages` events). The server relays it
untouched. A bridge that can quote it sends a real reply on the service
(the quote shows in the official apps); an unknown or expired id, a message
of another conversation, or a service without replies: the message goes
out **without** the quote, never an error. Clients offer « Répondre » only
on the services marked yes below.

| `svc` | `send` | `send_media` | How |
|---|---|---|---|
| `google` | yes (RCS) | yes (RCS) | `ReplyPayload`; ignored for an SMS/MMS target or one not seen since the bridge started |
| `messenger` | yes | yes | `reply_metadata` (normal threads), `QuotedMessage` (encrypted threads) |
| `instagram` | yes | yes (the file; a caption goes unquoted) | `reply_to_message_id` |
| `threads` | yes | — (no files sent) | `replied_to_message_id` |
| `whatsapp` | yes | yes | `ContextInfo` quote |
| `signal` | yes | yes | `DataMessage.Quote` (author, timestamp, text from the bridge's cache) |
| `x` | yes | yes | XChat `replying_to_preview`; REST `reply_to_dm_id` |
| `telegram` | yes | yes | `reply_to` |
| `discord` | yes | yes | message reference |
| `matrix` | yes | yes | `m.in_reply_to` |
| `reddit` | yes | yes | `m.thread` reply |
| `tiktok` | yes | yes (the photo; a caption goes as its own message) | quoted reply |
| `linkedin` | yes | yes | quoted reply |
| `slack` | yes | yes | answers in the message's thread (`thread_ts`) |
| `groupme` | yes | yes | `reply` attachment |
| `mastodon` | yes | yes | `in_reply_to_id` |
| `xmpp` | yes | yes (the caption, sent first, else the file) | XEP-0461 |
| `zulip` | yes | yes | Zulip's « quote and reply » Markdown |
| `irc` | only with `message-tags` | — (no files) | `+draft/reply` tag; ignored on servers without it |
| `bluesky` | ignored | ignored | chat.bsky has no replies |
| `imessage` | ignored | ignored | AppleScript cannot reply |
| `snapchat` | ignored | ignored | read only |

**How a reply shows.** A reply's `text` (received, mine sent from another
app, and the echo of a `send` with `reply_to`) starts with **one quote
line**, then `\n`, then the message itself:

- `↪ Name : quoted text` (`↪ Vous : …` when the quoted message is mine)
  when the bridge knows the author;
- `↪ « quoted text »` when it does not.

The quoted text is on one line (whitespace flattened), without its own
quote line, 80 characters at most (then `…`); a quoted message with only an
attachment gives its summary (« 📷 Photo », « 🎬 Vidéo », « 🎤 Message
vocal », « 📎 name »). A quoted message the bridge cannot find: no line. An
update or edit of the reply keeps the line, never twice. Clients split it
off and show it above the bubble (`src/citation.rs`).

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

**Account.** `{"ev":"account","service","name","id","email","address"}`.
`address` is optional: who is signed in and on which server, ready to show
(`@me:matrix.org`, `@me@mastodon.social`, a JID, Zulip's email and host,
Slack's workspaces). Without it, a client shows an `id` that contains « @ ».

**Several accounts**. Messenger, Matrix, Mastodon, XMPP and Zulip manage
multiple accounts in their bridges. For Instagram, Threads, X, Reddit,
TikTok, LinkedIn, Bluesky, Discord, WhatsApp, Signal, Telegram, GroupMe
and Slack the server runs a separate bridge process per extra account,
with its own data and media directories. The first account keeps its
original storage and identifiers. A client that knows
nothing of this keeps working: one inbox, `state` = the best of the accounts.
`{"ev":"comptes","items":[{"id","name","address","state","needs_key","avatar"}]}`
lists them (an empty list: none signed in, but the bridge supports it; no event
at all: an older bridge, so don't offer « Add an account »).
- `login` (and `login_code`) with `"compte":"nouveau"` adds an account; with
  `"compte":"2"`, signs in again to that one, whose `state` is `unpaired`.
- For server-managed accounts, `pair`, `pair_phone`, `login_code` and
  `login_password` accept the same target as `login`. The server emits
  `compte_connecte` with the account ID on identification and clears
  temporary pairing steps without resetting the whole service.
- `unpair` with `"compte":"2"` removes that one; without `compte`, all of them.
  Messenger and server-managed services require an explicit target for `unpair`, `logout` and `history_pin`
  when multiple profiles are connected. An additional Messenger login updates
  `comptes` without a service-wide `paired` event. The profile name is the
  display fallback when no email address is available. Account IDs remain stable. The visible number is the current one-based
  position in the list of profiles.
- `cle_recuperation` takes `compte` too; without it, the account that waits for it.
- `paired`, `login_step`, `error` and `cle_recuperation` events carry the
  `compte` they are about when it isn't the only one.
- Conversations, `search` and `search_messages` results carry `"account"` (short,
  ready to show: its server, or its user if two are on the same one) once there are two accounts. The second account's ids
  start with « 2~ »: opaque, like every id, and sent back as received. So `new`
  writes from the account whose result was picked.
- Error codes: `compte_inconnu`, `comptes_melanges` (people of two accounts in
  one group), `deja_connecte`.

**Replay.** Right after `{"auth":"ok"}`, the server first sends the
marks (`{"marques":{…}}`, §5.5), then, for each service, the last
known state, in this order and if they exist: `hello`,
`state`, `account`, `comptes`, `avatar_moi`, `note_moi` (§5.12), `api` (Telegram: application set or
not), `qr` (only while linking),
`pair_code` (WhatsApp, only while linking by code),
`login_step` (Telegram, only while waiting for the code or the password;
Mastodon, only while waiting for the OAuth code),
`history_pin` (only if it is waiting for a PIN: `{"needed":true}`),
`reseaux` (IRC: the networks and their state, the latest list),
`chiffrement` (Matrix: whether the recovery key is needed; forgotten when
the bridge stops or the account is unlinked), then the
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

**Stop states** (`locked`, `relogin_required`, `unavailable`, Snapchat so
far, §5.4): the bridge stopped its session by itself and waits for the user.
The server relays the `state` (with its `reason` and bilingual `text`) and
keeps it for the replay like any state, until another one replaces it. If the
bridge process then exits, the server does **not** restart it on its own
(that would be an automatic retry) and does not broadcast `reconnecting`: the
stop state stays the one replayed. Only a user command restarts it: a `login`
(or `unpair`/`logout`) without `"auto"`, forwarded as is to the new bridge
process as its first command; any other command gets an `error`
(`where: serveur`, « service arrêté : reconnectez-vous / service stopped: log
in again »).

### 5.3 Heartbeats

- The server sends `{"ping":<nombre>}` every **25 s**; the client
  answers `{"pong":<le même nombre>}` (the same number).
- The client can also send `{"ping":n}`; answer `{"pong":n}`.
- The server disconnects a client from which it has received nothing for **90 s**; the
  client must do the same (no line for 90 s → connection lost).
- A client that is too slow (8192 pending events) is disconnected; it
  reconnects and receives the replay.
### 5.4 Logging in to Threads, WhatsApp, Signal, X, Telegram, Bluesky, Discord, Reddit, TikTok, LinkedIn, Slack, GroupMe, IRC, Matrix, Mastodon, XMPP, Zulip and Snapchat; iMessage

These bridges speak the same protocol as the others (same commands
`conversations`, `messages`, `send`, `send_media`, `react`, `read`,
`download`, `new`, `search`, `search_messages`, `unpair`…, same
events `hello`, `state`, `account`, `avatar`, `avatar_moi`,
`conversations`, `message`, `sent`, `media`, `typing`, `error`…). Only
the linking differs. States: `connecting`, `pairing`, `ready`,
`reconnecting`, `unpaired`; Snapchat adds `locked`, `relogin_required` and
`unavailable` (§5.2 « Stop states », and its paragraph below).

| Service | Binary | Data (0700) | Linking |
|---|---|---|---|
| `threads` | `jasette-threads` (or `JASETTE_THREADS`) | `<data>/threads/` | threads.com cookies (login window) |
| `whatsapp` | `jasette-wa` (or `JASETTE_WA`) | `<data>/whatsapp/` | QR or 8-character code |
| `signal` | `jasette-signal` (or `JASETTE_SIGNAL`) | `<data>/signal/` | QR (linked device) |
| `x` | `jasette-x` (or `JASETTE_X`) | `<data>/x/` | x.com cookies + X Chat code |
| `telegram` | `jasette-telegram` (or `JASETTE_TELEGRAM`) | `<data>/telegram/` | number + code (+ password), or QR |
| `bluesky` | `jasette-bluesky` (or `JASETTE_BLUESKY`) | `<data>/bluesky/` | handle + app password |
| `discord` | `jasette-discord` (or `JASETTE_DISCORD`) | `<data>/discord/` | QR (Discord app), or token |
| `reddit` | `jasette-reddit` (or `JASETTE_REDDIT`) | `<data>/reddit/` | reddit.com cookies (login window) |
| `tiktok` (**experimental**) | `jasette-tiktok` (or `JASETTE_TIKTOK`) | `<data>/tiktok/` | tiktok.com cookies (login window) |
| `linkedin` | `jasette-linkedin` (or `JASETTE_LINKEDIN`) | `<data>/linkedin/` | linkedin.com cookies (login window) |
| `slack` | `jasette-slack` (or `JASETTE_SLACK`) | `<data>/slack/` | app.slack.com window: `d` cookie + one `xoxc-` token per workspace |
| `groupme` | `jasette-groupme` (or `JASETTE_GROUPME`) | `<data>/groupme/` | web.groupme.com window (access token), or token pasted from dev.groupme.com |
| `irc` | `jasette-irc` (or `JASETTE_IRC`) | `<data>/irc/` | networks: preset or host/port/TLS + nick (+ alt nick, SASL PLAIN, server password) |
| `matrix` | `jasette-matrix` (or `JASETTE_MATRIX`) | `<data>/matrix/` | homeserver + user + password, or SSO (login window); recovery key |
| `mastodon` | `jasette-mastodon` (or `JASETTE_MASTODON`) | `<data>/mastodon/` | instance → OAuth window (out-of-band code) |
| `xmpp` | `jasette-xmpp` (or `JASETTE_XMPP`) | `<data>/xmpp/` | JID + password (+ optional server:port) |
| `zulip` | `jasette-zulip` (or `JASETTE_ZULIP`) | `<data>/zulip/` | server URL + email + API key (or password → API key) |
| `snapchat` (**experimental**) | `jasette-snapchat` (or `JASETTE_SNAPCHAT`), with `snapchat-helper/` next to it (or `JASETTE_SNAPCHAT_HELPER`) and Node.js ≥ 22 (`PATH` or `JASETTE_NODE`) | `<data>/snapchat/` | web.snapchat.com window: `__Host-sc-a-auth-session` cookie + the window's user agent, **after the user ticked the risk warning** (`accepte_risque`) |
| `imessage` | `jasette-imessage` (or `JASETTE_IMESSAGE`), macOS only | `<data>/imessage/` | none: the Mac's Messages account; two macOS permissions |

Conversation prefixes on the client side: `h:` Threads, `k:` Slack, `g:` GroupMe, `c:` IRC,
`e:` Matrix, `f:` Mastodon, `j:` XMPP, `z:` Zulip, `p:` Snapchat, `o:` TikTok, `a:` iMessage. The part
after the prefix is **opaque**: IRC, Zulip and Slack ids contain `/` or
`:`, Matrix and XMPP ids `!`, `@`, `:`; never split it after the first
`:`.

The binaries are looked up like the others: environment variable,
`--bin`, next to `jasette-serveur`, then the `PATH`. The server creates the
data folder as 0700 before launching the bridge.

**Google Messages** (pairing with the Google account):

```json
{"svc":"google","cmd":{"cmd":"google","cookies":{"SID":"…","OSID":"…"},"botguard":"{\"token\":\"…\",\"salt\":\"…\"}"}}
```

- `cookies`: those of the login window, once on messages.google.com.
- `botguard` (optional): the result of `connexion/botguard.js`, run by that
  page. Google may refuse a pairing without it (error 49); the bridge uses it
  only then. Absent or empty: the pairing goes on without it.
- Then `emoji`, to tap on the phone, `paired`, `state: ready`.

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
- Joining a group by its invite link: `rejoindre_salon` with `name`
  (§5.13 bis); no directory search.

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
- Channel directory (§5.13 bis): `contacts.search`, joining by result,
  `@name`, `t.me` link or invite link, leaving.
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

**Threads** (Meta's Threads app, direct messages only; the bridge speaks
threads.com's own web requests, `POST /api/graphql`, and its live socket
through mautrix-meta's `dgw` package; pure Go, no CGO). Meta's official
Threads API has no direct messages:

```json
{"svc":"threads","cmd":{"cmd":"login","cookies":{"sessionid":"…","csrftoken":"…","ds_user_id":"…","mid":"…","jasette_user_agent":"Mozilla/5.0 …"},"platform":"threads"}}
```

- `login`: the threads.com cookies, as returned by the login window
  (`connexion/jasette-connexion-threads.py` on desktop, a WebView on
  Android). `sessionid`, `csrftoken` and `ds_user_id` are required;
  `jasette_user_agent` is the window's browser, which the bridge reuses for
  every request. Refusal, or a verification Meta asks for on its site →
  `error` (`where`: `login`) and `state: unpaired`.
- Success: `paired`, `account` (`name`: the username), `state: ready`.
  Session closed by Threads later: the same `error` and `state: unpaired`.
- **Apart from Instagram**: its own cookies, its own window data and its own
  folder. `unpair` forgets `<data>/threads/` and calls no logout, so neither
  the web session nor the `instagram` service changes.
- Ids: a conversation is its `thread_fbid`, a message its `message_id`;
  `media_id` = `<message id>#<rank>`, `key` = a JSON object, never `null`.
- List: the 10 most recent conversations at login (what the page loads); the
  others appear as soon as something happens in them, and are kept in
  `convs.json`. A conversation outside Threads' inbox folder has
  `request: true`; `accept` and `ignore` act in Jasette only.
- Commands: `conversations`, `messages` (20 per page, older ones through
  `before`), `send` (1,000 characters; `reply_to`), `react` (one at a time),
  `edit` and `retirer` (my messages), `read` (only on user action, and only
  if unread), `download` (`full`: the original), `search`,
  `search_messages`, `new`.
- `search` answers up to twice for the same `query`, the second replacing the
  first: the known conversations at once, then, 0.45 s after the last
  keystroke (2 characters at least), the same followed by the people
  Threads' account search finds (10, those I follow first; kept 10 minutes
  in memory). A person without a conversation has the id
  `nouveau:<account id>`, the name `Full Name (@username)` and `avatar` (a
  remote address). A failure → `error` (`where`: `search`).
- `new` with such an id: Threads says whether this account may write to them;
  a refusal → `error` (`where`: `new`) with the reason. Otherwise
  `conversation` (`open: true`) `nouveau:<account id>`, which exists only
  here: it is created at Threads with its first message, then `deleted` for
  it and `conversation` (`open: true`) for the real one. Unused, it is
  forgotten when the bridge stops, or by `delete`.
- Live: new, edited and removed messages, reactions, read marks, names,
  photos, folders, deletions. Received photos, videos, GIFs, shared posts and
  links are shown.
- Clearly refused (`error`): `send_media`, `create_group`, `archive`,
  `delete` (of a conversation that exists at Threads), `pair`. `typing` and `presence` are
  ignored: never sent.
- Caution: 1.1 s at least (plus randomness) between two requests, no polling,
  a rest of 2 minutes to 1 hour when Threads limits reading, a message never
  sent twice. Files only from `*.cdninstagram.com`, `*.fbcdn.net`, Giphy and
  Tenor. `JASETTE_THREADS_LECTURE_SEULE=1`: nothing is written at Threads.

**TikTok** (**experimental**, direct messages only; no official API: the
bridge makes the unsigned protobuf requests of tiktok.com/messages):

```json
{"svc":"tiktok","cmd":{"cmd":"login","cookies":{"sessionid":"…","ttwid":"…","msToken":"…","jasette_user_agent":"Mozilla/5.0 …","jasette_wid":"…","jasette_region":"CA","jasette_langue":"fr-CA","jasette_fuseau":"America/Toronto"},"platform":"tiktok"}}
```

- `login`: the tiktok.com cookies, as returned by the login window
  (`connexion/jasette-connexion-tiktok.py` on desktop, a WebView on
  Android: `https://www.tiktok.com/login`, until `sessionid` exists outside
  `/login` and `/signup`). Only `sessionid` is required. The `jasette_*`
  fields are not cookies but what the window says about itself (all
  optional). `jasette_wid` is TikTok's « web id » for this browser, read
  from the page's `__UNIVERSAL_DATA_FOR_REHYDRATION__` (`webapp.app-context`):
  without it or `ttwid` there is no live socket and the bridge rereads the
  list every 40 s. Refusal → `error` (`where`: `login`) and `state: unpaired`.
- Success: `paired`, `account`, `state: ready`. Session closed by TikTok:
  `error` (`where`: `login`) and `state: unpaired`. `unpair` forgets the
  session on this machine only.
- Ids: `0:1:<a>:<b>` for a one-to-one conversation (so `o:0:1:…` in the
  clients), a number for a group; a message: its number at TikTok.
- Commands: `conversations`, `messages` (20 at most, `before`), `send`
  (6,000 characters, `reply_to`), `send_media` (PNG or JPEG photos, 10 MB;
  the caption goes as its own message), `react` (one at a time), `read`
  (only on user action), `download`, `new`, `search`, `search_messages`.
- `search` answers twice, the second event replacing the first one's results:
  the known conversations at once (id: the conversation's), then also the
  people I follow, mutual follows (« amis ») first (id: the person's, to pass
  to `new`; `avatar`: an address). They are read 30 at a time, only during a
  search of two letters or more, 400 ms after the last one, as far as needed
  (300 people at most) and kept in memory; the first page again after 5
  minutes. Searching all of TikTok is not offered: it answers nothing without
  a signature. If TikTok refuses the list: `error` (`where`: `search`).
- `new` with a person's id opens `nouveau:<person id>`, and nothing is created
  at TikTok: the first `send` or `send_media` creates the conversation, then
  sends. As for Mastodon: `sent`, `deleted` for `nouveau:…`, `conversation`
  (`open: true`) for the real one. A refusal (for instance a person who only
  accepts messages from friends) is an `error` (`where`: `send`) and the
  `nouveau:` conversation stays; unused, it leaves the list after an hour.
- Live: `message` (text, replies, photos, videos, stickers; a shared TikTok
  is a title and a link), removals, `typing`, « seen », reactions.
- Clearly refused (`error`): `edit`, `delete`, `archive`, `create_group`,
  `accept`, `ignore` (message requests stay in TikTok). `typing` is never
  sent. If TikTok asks for a verification, the bridge reports the refusal
  and goes no further: nothing is signed, forged or worked around.
- `JASETTE_TIKTOK_LECTURE_SEULE=1`: `send`, `send_media`, `react` and `read`
  are not sent.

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
**Slack** (direct messages, group DMs and channels of one or more
workspaces; a user session like app.slack.com, not a Slack app; pure Go):

```json
{"svc":"slack","cmd":{"cmd":"login","cookies":{"d":"xoxd-…","d-s":"…","jasette_equipes":"[{\"id\":\"T…\",\"token\":\"xoxc-…\",\"name\":\"…\",\"domain\":\"…\",\"url\":\"https://….slack.com/\"}]","jasette_user_agent":"Mozilla/5.0 …"},"platform":"slack"}}
```

- `login`: the `d` cookie (and `d-s`) of slack.com and, per workspace, the
  `xoxc-…` token the web client keeps in `localStorage.localConfig_v2`,
  captured by the login window (`connexion/jasette-connexion-slack.py`)
  where the user signed in themselves. `jasette_equipes` is not a cookie:
  the workspaces, as a JSON **string** (the window's output is a map of
  strings). → `paired`, `account` (the first workspace's user), `state:
  ready`; or `error` (`where: login`) and `state: unpaired`. Adding a
  workspace = a new `login` with all of them (the window collects them all).
- Web API (`https://<domain>.slack.com/api/…`), live events from one RTM
  websocket per workspace. At least 350 ms between two requests; one
  history page when a conversation is opened (plus the replies of its 3
  most recent threads). Never sends typing or presence.
- Ids: `<team>:<channel>` (`T0123:D0456`, so `k:T0123:D0456`); a message is
  its `ts` (`1700000000.123456`, also what `before` takes). Attachments:
  `media_id` `<team>:<file id>`.
- Channels (public and private) are large spaces (§5.13): `kind:
  "server"`, `parent` = the team id, `parent_name` the workspace's name
  (its icon via `avatar`). Direct messages and group DMs stay in the inbox.
  `mentions` from `client.counts`.
- Threads: a reply carries `reply_to` (the thread's root) and the quoted
  root; `send` with `reply_to` answers in that thread.
- `read` = `conversations.mark`, only on this command. `edit`
  (`chat.update`), `retirer` (`chat.delete`); received edits carry
  `edited: true`. Reactions: Jasette's one-per-user (the bridge removes my
  others when I react); custom emojis shown as `:name:`.
- No archives at Slack (Jasette's own), no notes, no presence, no
  `create_group`; `new` only opens a known conversation.

**GroupMe** (groups and direct messages; public API v3; pure Go):

```json
{"svc":"groupme","cmd":{"cmd":"login","cookies":{"token":"…"},"platform":"groupme"}}
{"svc":"groupme","cmd":{"cmd":"login","token":"…"}}
```

- `login`: the access token web.groupme.com keeps (login window
  `connexion/jasette-connexion-groupme.py`), or the token pasted from
  dev.groupme.com (« Access Token »). → `paired`, `account`, `state: ready`;
  or `error` (`where: login`) and `state: unpaired`.
- Requests to `https://api.groupme.com/v3`, live events from GroupMe's Faye
  push service, images through GroupMe's image service (20 MB). At least
  400 ms between two requests.
- Ids: a group's numeric id; a direct conversation `u<the other person's
  id>` (`g:123`, `g:u456`). `media_id` = the i.groupme.com address.
- Reactions: GroupMe's « like », shown as ❤️ (👍 and hearts are sent as a
  like, other emojis refused; newer `reactions` are read, not sent).
  Replies: GroupMe's `reply` attachment (`reply_to`). Only images can be sent.
- Unread: GroupMe gives no read mark for groups; the bridge keeps its own
  (`etat.json`), moved only by `read` and my own messages (GroupMe is told
  nothing). `retirer` = DELETE; no `edit`.
- No archives (Jasette's own), no presence, no notes.

**IRC** (networks, channels and private messages; ergochat/irc-go; pure Go):

```json
{"svc":"irc","cmd":{"cmd":"login","reseau":{"id":"libera","preset":"libera","nick":"jo","alt_nick":"jo_","sasl_user":"jo","sasl_password":"…"}}}
{"svc":"irc","cmd":{"cmd":"ajouter_reseau","reseau":{"id":"maison","name":"Maison","host":"irc.example.org","port":6697,"tls":true,"nick":"jo","server_password":"…"}}}
{"svc":"irc","cmd":{"cmd":"retirer_reseau","id":"oftc"}}
{"svc":"irc","cmd":{"cmd":"reseaux"}}
```

- The « account » is a list of networks (presets `libera`,
  irc.libera.chat:6697 TLS, and `oftc`, irc.oftc.net:6697 TLS, or any
  host), each with its nick, alternate nick, optional SASL PLAIN and server
  password. `login` and `ajouter_reseau` are the same command (same `id` =
  modify). The first network that connects: `paired`, `account`, `state:
  ready`. Failure: `error` (`where: login`), and a new network is not kept.
  `retirer_reseau`: QUIT, the network and its conversations are forgotten
  (`deleted`); the last one: `state: unpaired`.
- `{"ev":"reseaux","items":[{"id","name","host","port","tls","nick","current_nick","alt_nick","sasl","state","error"}],"presets":[…]}`
  (never a password), sent on `reseaux` and on every change of a network's
  state (`connexion`, `connecte`, `deconnecte`, `erreur`); the server keeps
  the latest and replays it (§5.2).
- IRCv3 when offered: server-time, message-tags, echo-message, batch,
  labeled-response, `draft/chathistory`, `draft/message-redaction`,
  `draft/read-marker`. ACTION is shown as « * nick fait… ».
- Ids: `<network>/<#channel>` and `<network>/<nick>` (lowercase per the
  network's CASEMAPPING). Channels are large (`kind: "irc_channel"`, parent
  `n:<network>`, optional `topic`). A message: its IRCv3 `msgid`, or a
  local id.
- Channel directory (§5.13 bis); joined channels are rejoined at each
  connection. `{"cmd":"membres","conv":"libera/#go"}` →
  `{"ev":"membres","conv","items":["nick",…]}`.
- `new`: `{"cmd":"new","number":"<network>/<nick>"}` (or `<nick>` on the
  first connected network); `<network>/#channel` joins that channel.
- History: `draft/chathistory` when the server has it; otherwise only what
  the bridge saw (bounded local log, 2000 messages per conversation).
- No files (`send_media`, `download`: error), no `edit`; `retirer` sends
  REDACT when offered; `react` sends a `+draft/react` TAGMSG when message
  tags are accepted. `read`: local, plus MARKREAD when offered.
  Mentions: my nickname as a word → `mentions_me` and the channel's
  `mentions` counter until `read`.
- SASL and server passwords are kept in `<data>/irc/reseaux.json` (0600):
  IRC has no tokens.

**Matrix** (any homeserver; mautrix-go, end-to-end encryption in pure Go —
built with the tag **`goolm`**):

```json
{"svc":"matrix","cmd":{"cmd":"login","server":"matrix.org","user":"@jo:matrix.org","password":"…"}}
{"svc":"matrix","cmd":{"cmd":"login","server":"matrix.org","login_token":"…"}}
{"svc":"matrix","cmd":{"cmd":"cle_recuperation","key":"EsT…"}}
```

- `login` with user and password (`number` accepted for `user`; `server`
  may be left out with a full Matrix id; `.well-known` is followed), or
  single sign-on: `connexion/jasette-connexion-matrix.py <homeserver>`
  gives the `login_token`. → `paired`, `account`, `state: ready`; or
  `error` (`where: login`) and `state: unpaired`. The bridge is one more
  device of the account (« Jasette »).
- Encryption: `{"ev":"chiffrement","needs_key":bool,"verified":bool}` (at
  ready; kept and replayed by the server). `cle_recuperation`: the
  account's recovery key; the bridge checks it against secret storage,
  cross-signs this device and restores the key backup, then
  `{"ev":"cle_recuperation","ok":true}` or `{"ok":false,"error":"…"}`. An
  undecryptable event: « 🔒 Message chiffré pas encore lisible », then
  « 🔒 Message chiffré illisible (clé manquante) » (`system:
  "undecryptable"`).
- Ids: the room id (`!abc:matrix.org`); a message: its event id (`$…`).
  Attachments: `media_id` = the `mxc://` URI, `key` = the EncryptedFileInfo
  JSON for an encrypted file.
- Direct chats and small private rooms stay in the inbox; rooms in a space,
  public rooms and rooms of more than 50 people are large (`kind: "room"`,
  parent = the top-level space, `section` = the sub-space, or
  `hs:<server>`). Spaces are not conversations.
- Invitations: `request: true`; `accept` joins, `ignore` declines.
- Channel directory (§5.13 bis): `/publicRooms`, at most one request per
  second; `rejoindre_salon` takes a room id or `#alias:server`.
- `edit` (`m.replace`), `retirer` (redaction); `edited: true`. Read receipts
  only on `read`; typing and presence never sent. No archives (Jasette's own).

**Mastodon** (direct messages only; GoToSocial, Akkoma… too; plain REST +
Server-Sent Events):

```json
{"svc":"mastodon","cmd":{"cmd":"login","server":"mastodon.social"}}
{"svc":"mastodon","ev":{"ev":"login_step","step":"oauth","url":"https://mastodon.social/oauth/authorize?…","server":"mastodon.social"}}
{"svc":"mastodon","cmd":{"cmd":"login_code","code":"…"}}
```

- `login` (OAuth 2, authorization code, out-of-band, PKCE): the bridge
  registers the « Jasette » application on the instance (once, kept in
  `apps.json`), `state: pairing`, then `login_step` with the authorize
  address (kept and replayed by the server until `ready`; `"retry":true`
  when it is given again). The client opens it
  (`connexion/jasette-connexion-mastodon.py <url>` on desktop, a WebView on
  Android); the instance shows the code on `/oauth/authorize/native?code=…`,
  which the window reads. `login_code` (the code, or the whole native page
  address) → `paired`, `account`, `state: ready`. Failure: `error`
  (`where: login` or `login_code`) and `state: unpaired`.
- A conversation is Mastodon's conversation (direct statuses only, one per
  thread); a message is the status id. A conversation started from Jasette
  (`new`, `create_group`) is `nouveau:<account id>[,<id>…]` until its first
  message: then `deleted` for it and `conversation` (`open: true`) for the
  real one.
- History: the thread of the last status, in one go (no paging).
- Reactions: a favourite is shown as ❤️; `react` with any emoji favourites,
  with an empty one unfavourites. `edit` (PUT) and `retirer` (DELETE) of my
  statuses; `delete` removes the conversation at Mastodon. `read` = POST
  `/api/v1/conversations/:id/read`, only on this command. Content warnings
  are prefixed « ⚠ ».
- No channels: the §5.13 bis commands answer `error` with `code:
  "non_pris_en_charge"`. No archives (Jasette's own).

**XMPP** (Jabber: one-to-one chats and group chats; mellium.im/xmpp; pure Go):

```json
{"svc":"xmpp","cmd":{"cmd":"login","jid":"jo@example.org","password":"…","server":"host:port"}}
{"svc":"xmpp","cmd":{"cmd":"contacts"}}
```

- `login` (`number` accepted for `jid`; `server` optional, otherwise DNS
  SRV, then the domain on 5222/5223; SCRAM with channel binding when
  offered) → `paired`, `account`, `state: ready`; or `error` (`where:
  login`) and `state: unpaired`. XMPP has no session token: the password is
  kept in `<data>/xmpp/session.json` (0600), like any desktop client.
- Ids: a contact's bare JID; a group chat (MUC) is the room's bare JID,
  large, `kind: "muc"`, parent `muc:<MUC service domain>`; a private message
  from a room occupant is its full JID. A message: its `id` (one-to-one) or
  the room's stanza-id (XEP-0359).
- `contacts` → `{"ev":"contacts","items":[{"id","name","path"}]}` (the
  roster).
- Channel directory (§5.13 bis); joined rooms are bookmarks (XEP-0402, or
  XEP-0048) with autojoin.
- History: MAM (XEP-0313), one page per `messages`; carbons (XEP-0280).
- `edit` (XEP-0308, last message only), `retirer` (XEP-0424), `react`
  (XEP-0444), `reply_to` (XEP-0461), `send_media` (XEP-0363 HTTP upload).
  `read`: the only command sending a read marker (XEP-0333, XEP-0184),
  one-to-one only. `typing`: XEP-0085, one-to-one, only on the command.
- OMEMO is not supported yet: « 🔒 message chiffré (OMEMO non pris en
  charge) » (`system: "omemo_unsupported"`); `aesgcm://` files cannot be
  downloaded. No archives, no deletion, no notes, no group creation.

**Zulip** (streams, topics, direct messages; REST + event queue; pure Go):

```json
{"svc":"zulip","cmd":{"cmd":"login","server":"https://chat.example.org","email":"jo@example.org","api_key":"…"}}
{"svc":"zulip","cmd":{"cmd":"login","server":"https://chat.example.org","email":"jo@example.org","password":"…"}}
```

- `login` with the API key (Zulip: Paramètres personnels > Compte et
  confidentialité > Clé API), or a password the bridge exchanges once
  (`/api/v1/fetch_api_key`) and never keeps. https only. → `paired`,
  `account`, `state: ready`; or `error` (`where: login`) and `state:
  unpaired`.
- A stream is a **parent** (`s<stream_id>`, `#<stream>`); each **topic** is
  one conversation `t<stream_id>:<topic>`, large, `kind: "topic"` (the 15
  most recent topics per stream, 400 in all). Direct messages:
  `d<user ids of the others, ascending, comma-joined>` (`d42`, `d42,57`),
  in the inbox. A message: its Zulip id.
- `new`: `{"cmd":"new","number":"<user id or email>[,…]"}` opens the
  direct conversation; `{"cmd":"new","conv":"s12","text":"topic"}` opens
  (locally) the topic `t12:topic`. `create_group` `{"members":["42","57"]}`
  opens the group DM (created with the first message).
- Channel directory (§5.13 bis: the organisation's streams; joining =
  subscribing; `quitter_salon` on a topic hides it, on the stream
  unsubscribes). `edit`, `retirer`; `edited: true`.
- `read`: POST `/messages/flags`, only on this command. No notes, no
  archives, no conversation deletion; typing and presence never sent.

**Snapchat** (**EXPERIMENTAL**, direct messages only; pure-Go bridge
supervising a Node helper built on snapcap-native, which runs Snap's own web
bundle; details in `pont-snapchat/INTEGRATION.md`). Snap's terms forbid
third-party clients: the account can be limited, locked or banned. Clients
show it only when the user turned on experimental services, and show the
warning (INTEGRATION.md §4, unticked checkbox) before every login.

```json
{"svc":"snapchat","cmd":{"cmd":"login","accepte_risque":true,"cookies":{"__Host-sc-a-auth-session":"…","…":"…","jasette_user_agent":"Mozilla/5.0 …","jasette_cookie_hosts":"{\"__Host-sc-a-auth-session\":\"accounts.snapchat.com\"}"},"platform":"snapchat"}}
```

- `login` without `"accepte_risque": true` → `error` (`where: login`) and
  `state: unpaired`; nothing is launched, nothing written. Without the
  session cookie or a `Mozilla/` user agent: same. Success: `paired`,
  `account` (`id: "snapchat"`, `experimental: true`), `state: ready`.
  A new `login` replaces the running session (one per account) and lifts a
  previous stop. The server forwards `accepte_risque` untouched and **never
  adds it** itself: it comes from the client, after the user ticked the box.
- At the first login (and at most once a day after), the bridge downloads
  Snap's web bundle (JS + WASM) **from Snap's servers**, on the server
  machine, into `<data>/snapchat/bundle/`; it is never shipped in Jasette's
  packages. The server needs outgoing HTTPS to Snap's hosts.
- `hello` carries `experimental: true`.
- `conversations`: from the cache; the list is reread from Snap at most
  every 15 min (20 most recent), never for an `auto` `conversations`.
  Group: Snap type 13. `e2ee: true`. `archive` folder: always empty.
- `messages`: **cache only** (what the helper decrypted at start-up: at most
  30 per conversation for the 20 backfill conversations, plus live ones);
  `more` is always `false`: older messages stay in the Snapchat app.
- `send` (4,000 characters), `send_media` (JPEG/PNG/WebP photo only, the
  text as a caption sent right after), `sent` with `tmp_id`; the echo
  `message` carries the same `tmp_id`. Refused with `"auto": true` (hence
  never through the MCP's `envoyer_message`, §9.2).
- `read`: only on the user's gesture, only if unread; marks the last
  received message; ignored with `"auto": true`. `typing`: only `on: true`
  without `auto`, at most every 5 s per conversation (Jasette's interface
  does not send it).
- `download`: `media` with an error — received photos/videos are **not
  supported**; such messages show « 📷 Média Snapchat — ouvrez Snapchat pour
  le voir / Snapchat media — open Snapchat to see it ».
- Refused (`error`): `react`, `edit`, `retirer`, `delete`, `archive`,
  `create_group`, `accept`, `ignore`, `stories`, `send_snap`, password or
  code logins, channel commands. `presence` ignored; notes → failed
  `note_result`. `new` only opens a known conversation. `search` and
  `search_messages` are local.
- `unpair`: forgets `<data>/snapchat/` (session, snapcap store, cache, stop
  marker) without telling Snap.
- Not received (snapcap limits): typing and read events from others,
  reactions, edits, deletions.
- **Stop states**, each with `reason` and a bilingual `text` (show it as
  is), kept and replayed by the server, never retried by it (§5.2):

  | `state` | `reason` | Meaning |
  |---|---|---|
  | `locked` | `locked` | Snap said « access temporarily disabled », rate limit, lock or ban. Everything stopped; `arret.json` blocks even the next launch until a new explicit `login`. |
  | `relogin_required` | `auth`, `helper_exit` | Cookie refused or expired, SSO/attestation failure, or the helper died. Never retried automatically. |
  | `unavailable` | `node_missing`, `helper`, `bundle_download`, `bundle_incompatible`, `bundle_missing`, `instance` | Node.js missing or older than 22, helper folder missing, Snap's web bundle could not be downloaded / no longer matches snapcap / is incomplete, or another bridge already holds this account's lock. |

  Clients show `text` in the account row and over Snapchat conversations and
  offer only « Se reconnecter / Log in again » (which shows the warning
  again).

### 5.5 Marks (Head, favorites, pinned, archives, private, moods, quick emojis, people, custom contacts, garder_archives, cacher_apres_jours, presence_en_ligne, sons_conversation, notes_*, ordre_services, groupes_auto, stories, stories_ouvertes, sourdine, spam)

The user's marks are kept by the server and shared between
all their devices. They are five **ordered** lists of conversation
ids, as the interface sees them (« m: » for Messenger,
« i: » for Instagram, « h: » for Threads, « w: » for WhatsApp, « s: » for Signal, « x: »
for X, « t: » for Telegram, « b: » for Bluesky, « d: » for Discord, « r: » for Reddit, « l: » for LinkedIn, « o: » for TikTok,
« k: » for Slack, « g: » for GroupMe, « c: » for IRC, « e: » for Matrix, « f: » for Mastodon,
« j: » for XMPP, « z: » for Zulip, « p: » for Snapchat, « a: » for iMessage, no prefix for Google):

- `head`: the grid at the top of the inbox;
- `favoris`: the star view (`etoiles` in the desktop settings);
- `epingles`: the conversations pinned at the top of the list;
- `archives`: **Jasette's own archiving**, for the services that cannot
  archive (Messenger, Instagram, Threads, Signal, X, Bluesky, Discord, Reddit, TikTok, LinkedIn, Slack, GroupMe,
  IRC, Matrix, Mastodon, XMPP, Zulip). Google, WhatsApp and
  Telegram archive for real (their bridge's `archive` command) and do not
  go there;
- `privees`: the **Private list** (see « Private rule » below).

An unknown field (for example `groupes_inbox`, tried then abandoned) is
ignored, from a client as from an old `marques.json`.

Three (optional) objects are added:

- `moods`: each conversation's **Mood**, `{id: name}` (see « Mood
  rule » below);
- `emojis`: each conversation's **quick emoji**, `{id: "👍"}` (see
  « Quick emoji rule » below). The reserved key `@double:<conversation id>`
  holds the independent double-tap/double-click reaction. Missing means off.
  The bridge receives the usual `react` command on the confirmed message.
  Older clients retain these entries when syncing the map.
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
  `instagram`, `threads`, `whatsapp`, `signal`, `x`, `telegram`, `bluesky`, `discord`,
  `reddit`, `tiktok`, `linkedin`, `slack`, `groupme`, `irc`, `matrix`, `mastodon`,
  `xmpp`, `zulip`, `snapchat`, `imessage`). The client orders its services this way everywhere they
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
- `poubelle` (object, **`{}`** by default): the **trash**, `{conversation
  id: time (ms since the epoch)}`. « Effacer » (the conversation's menu, or
  the « Poubelle » swipe on Android) sets a **positive** time: the
  conversation leaves the inbox, the automatic groups, the Head, favorites
  and pinned, makes no notification and does not count as unread; it is
  listed in **Réglages > Poubelle**, from where « Remettre » removes the
  key. « Vider » there turns every positive time into its **negative**
  (same moment): those conversations are listed nowhere any more. Unlike
  spam, which blocks for good, the trash only removes the conversation as
  it is: a conversation is hidden only while its last message is not newer
  than the absolute value of its time, so **a new message brings it back**
  (in the trash or emptied) and notifies as usual. A client may drop the
  entry of a conversation that came back. Nothing is deleted at the
  service and no command goes to a bridge.
  The server only keeps and shares this mark; a client from before the
  trash ignores it.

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
- `poubelle`: absent, `null` or malformed, nothing changes (a client from
  before the trash never clears it); present, it is the complete object (an
  absent key = put back). Entries with an empty or oversized id (512 bytes)
  or a zero time removed; no deadline; at most 5000 entries (the most
  recent). From a lagging client, no refusal: union by id, its entries win.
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
    visible). Messenger, Instagram, Threads, X, Bluesky, Discord, Reddit, TikTok and LinkedIn provide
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
  photo. Groups are never touched by a person's entry (a group's own
  entry: below).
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
- **A group's own photo**: a group's own id may also be a key of
  `contacts_perso`, for its photo only (its `nom` is ignored for a group):
  the group photo kept by Jasette alone, for the services that can't
  change a group's photo (Google Messages, Instagram, …; see
  `set_group_photo`, §5.6 ter). The clients show it instead of the
  service's group avatar. It is uploaded and shared like a person's
  (`put` with `"garder":"contact"`); « Rétablir » removes it.

**Mood rule.**

- A mood colors a conversation: my bubbles (color or gradient), a
  light tint of received bubbles and the thread background (gradient with blurry blobs,
  in a dark or light variant depending on the theme). The known names: `rose_bebe`,
  `amour`, `bleu_bebe`, `vert_pomme`, `lavande`, `peche`, `menthe`, `soleil`,
  `ocean`, `aurore`, `nuit`, `coucher`. The server does not check them; a
  client ignores a name it does not know (default colors).
- Custom moods use a compact value, for example
  `c1:326aff:303034:70:0:b:-`. The fields are the format version, sent
  and received sRGB colours (six lowercase hex digits each), photo opacity
  (0–100), blur (0–30), base colour (`b` black or `w` white), and either
  `-` for no wallpaper or a random 32-digit hexadecimal token. This fits
  the 64-byte mood limit. Unrecognised formats fall back to the default.
- A wallpaper uses the existing private photo upload (§6.2, `garder: contact`).
  The matching `contacts_perso` entry has the reserved key `@mood/<token>`,
  a photo path only and no Google synchronization. It is never a message.
  Publish the returned path and mood together after upload. Replacing or
  clearing a wallpaper removes the previous entry so that the existing
  server cleanup can reclaim orphaned photos. No image data goes into marks.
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
(`pont-ig`, and `pont-meta` when it serves Instagram). Clients request deletion
after a separate confirmation and wait for the bridge to send `deleted`.
Hiding the thread in Jasette is a separate trash mark and sends no delete command.
See the [bridge audit](SUPPRESSIONS.md) for per-service limits.

- **Google** emits `{"ev":"deleted","conv":"<id>"}` on a successful delete
  request or an explicit deleted/trash state from the phone. On failure it sends
  `{"ev":"error","where":"delete","text":"suppression : …"}`.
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
{"svc":"whatsapp","cmd":{"cmd":"create_group","members":["<id>","<id>"],"name":"Les amis","photo":"<path returned by put>"}}
```

All the people come from the **same service** (the frame's). The
`members` are identifiers returned by `search` (without prefix, as
always on the bridge side) or phone numbers; never a group. At least
two people, at most 50 (plus me); `name` and `photo` are optional.

`photo`: the group's image, seen by all the members. The client first
uploads it with `put` (§6.2) and gives the returned path; the server
refuses (`where: "serveur"`, « create_group : téléversez d'abord la
photo (put) ») a path outside its uploads folder, as for `send_media`.
Send a square JPEG of 640 px at most; the bridge re-encodes it anyway
(`groupe_photo.go`: JPEG/PNG/GIF read, centre crop, resized to the
service's size, white under transparency). The services that do not
apply it ignore it silently.

| Service | Bridge | Library | Name | Photo |
|---|---|---|---|---|
| `google` | `pont` | `GetOrCreateConversation` with several numbers (RCS if all have it, otherwise MMS), like mautrix-gmessages | RCS group only | no |
| `messenger` | `pont-meta` | `CreateGroupTask`, then `RenameThreadTask` for the name | yes | yes: upload, then `SetThreadImageTask` (640 px) |
| `instagram` | `pont-ig` | instameow's `CreateGroup` | no (ignored) | no |
| `whatsapp` | `pont-wa` | whatsmeow's `CreateGroup` | yes, 25 characters; without a name: the members' names | yes: `SetGroupPhoto` (JPEG 640×640) |
| `signal` | `pont-signal` | signalmeow's `CreateGroup` (PNIs are invited) | yes, 32 characters; without a name: the members' names | yes: `UploadGroupAvatar` before creation, the group carries it (640 px) |
| `telegram` | `pont-telegram` | `messages.createChat` (basic group) | yes, 128 characters; without a name: the members' names | yes: upload, then `messages.editChatPhoto` (640 px) |
| `discord` | `pont-discord` | `POST /users/@me/channels` (`recipients`, like the web client), then `PATCH` of the channel for the name; 9 people at most (10 with me) | yes, 100 characters; without a name: the members' names | yes: `PATCH` of the channel with `icon` (data URI, 512 px) |

X (mautrix-twitter cannot create an XChat group) and Bluesky (its
direct messages have no groups) do not offer it: the bridge answers
`commande inconnue`, and the interface does not offer « Créer un groupe ».

- Success: `{"ev":"conversation","item":{…},"open":true}`, like `new`:
  the interface opens the group.
- Failure: `{"ev":"error","where":"create_group","text":"…"}` (person
  not found, group refused by the service…).
- Photo: the group is created and opened even if its photo fails; the
  bridge then adds `{"ev":"error","where":"create_group","text":"Groupe
  créé, mais la photo n'a pas pu être mise : …"}` (after the
  `conversation`). When it succeeds, the image arrives as for any thread:
  `{"ev":"avatar","conv":"<id>","path":"…"}`.
- The server relays it as is; the MCP does not offer it.

### 5.6 ter Changing a group's photo: `set_group_photo`

```json
{"svc":"whatsapp","cmd":{"cmd":"set_group_photo","conv":"<group id>","photo":"<path returned by put>"}}
```

`conv`: the group's id, without prefix as always on the bridge side.
`photo`: as for `create_group` (§5.6 bis): uploaded first with `put`
(§6.2); the server refuses (`where: "serveur"`, « set_group_photo :
téléversez d'abord la photo (put) ») a missing path or one outside its
uploads folder. The bridge re-encodes it with the same `groupe_photo.go`
(same function as at creation). The new photo is seen by all the members.

| Service | Bridge | How | Accepted conversations |
|---|---|---|---|
| `whatsapp` | `pont-wa` | `SetGroupPhoto` (JPEG 640×640) | a group (`…@g.us`); WhatsApp refuses if only admins may change it |
| `telegram` | `pont-telegram` | upload, then `messages.editChatPhoto` (basic group, `g…`) or `channels.editPhoto` (supergroup or channel, `c…`) | a group or channel I'm still in; Telegram refuses without the right to change its info (admins) |
| `signal` | `pont-signal` | `UploadGroupAvatar`, then `UpdateGroup` with a `GroupChange` that modifies the avatar (like mautrix-signal) | a group I'm still in; only as an admin if the group keeps its info for admins |
| `discord` | `pont-discord` | `PATCH` of the channel with `icon` (data URI, 512 px) | a group DM only (not a one-to-one, not a server channel) |
| `messenger` | `pont-meta` | upload, then `SetThreadImageTask` (640 px) | a classic group thread (not encrypted, not a community chat) |

`instagram` (`pont-meta` too) refuses it with a short error. The other
bridges (Google Messages: libgm cannot set a group's icon; X, Bluesky…)
answer `commande inconnue`: for them, the client can keep a photo of its
own for the group in `contacts_perso` (« Custom contacts rule »).

- Refusal (a person, a server channel, a group I left, not an admin
  where needed…): `{"ev":"error","where":"set_group_photo","text":"…"}`
  with a short French reason.
- Failure: `{"ev":"error","where":"set_group_photo","text":"La photo du
  groupe n'a pas pu être changée : …"}`.
- Success: the image arrives as for any thread,
  `{"ev":"avatar","conv":"<id>","path":"…"}` (right away from our own
  JPEG for WhatsApp, Signal and Messenger; downloaded back from the
  service for Telegram and Discord).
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
pause. **Threads** (rate-limited by Meta): the same. **TikTok** (experimental): the same as LinkedIn. **Slack**: 8 conversations, 30 messages, 15 at most, 4 s pause (a
user session, Web API tier limits). **GroupMe**: 8, 30, 15, 2 s. **IRC**: 8,
40, 15, 1 s (most networks keep no history: the bridge answers with what it
saw; channels are `large` and never preloaded). **Matrix**, **XMPP**,
**Zulip**: 8, 30, 15, 2 s. **Mastodon** (instance rate limits): 5, 20, 10,
3 s. **Snapchat** (experimental; its bridge only answers from what its
helper decrypted at start-up): 20 conversations, 30 messages, 20 at most,
4 s pause. Preloading requests carry `"auto": true` (as do the MCP's): a
bridge may treat them as automatic (Snapchat ignores `read`/`typing` and
refuses `send` with `auto`, and never refreshes its list for them). These responses (and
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
  7 days for a preview, 6 hours for a failure, but only 2 minutes for a
  failure that may not last (network, timeout, HTTP 408, 429 or 5xx): a
  client that sees the link on screen again gets a fresh try. Two requests for the same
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
Previews are asked **as messages come on screen** (the open thread, while
scrolling), never for a whole history at once. A preview that failed is
asked again when its message is seen again: at most 3 more times per
address, 30 s, 2 min then 8 min after the previous failure.

### 5.10 Online presence

The Messenger, Instagram, WhatsApp, Telegram and Discord bridges announce who
is online, for the **one-to-one** conversations they know (Slack, GroupMe,
IRC, Matrix, Mastodon, XMPP and Zulip send none):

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
  - `"subreddit"`: a **subreddit chat** (Reddit; parent `sr:<name>`);
  - `"server"` is also a **Slack channel** (public or private; parent = the
    team id `T…`, `parent_name` the workspace's name);
  - `"irc_channel"`: an **IRC channel** (parent `n:<network>`); optional
    conversation field `topic` (the channel's topic, to show under its name);
  - `"room"`: a **Matrix room** in a space, public, or of more than 50
    people (parent = the top-level space's room id, `section` = the
    sub-space's name, or `hs:<server>` outside any space);
  - `"muc"`: an **XMPP group chat** (MUC; parent `muc:<MUC service domain>`);
  - `"topic"`: a **Zulip topic** (id `t<stream_id>:<topic>`; parent
    `s<stream_id>`, the stream, `parent_name` `#<stream>`).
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
  `@me`; WhatsApp: mention of my number or my LID; Slack: `<@me>`, `@here`,
  `@channel`, `@everyone`; IRC: my nickname as a word in a channel);
- `reply_to_me` (boolean): it replies to one of my messages (Slack: also a
  reply in a thread I started).
- `edited` (boolean): the message was edited (Slack, Matrix, XMPP, Zulip,
  Mastodon); the client shows « (modifié) ». See the annex in §5.13 bis.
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

### 5.13 bis Channel directory, join and leave (`chercher_salons`, `rejoindre_salon`, `quitter_salon`)

Shared by the IRC, Matrix, XMPP and Zulip bridges (`pont-irc`, `pont-matrix`,
`pont-xmpp`, `pont-zulip`), and Telegram (`pont-telegram`: search, join,
leave). WhatsApp (`pont-wa`) has no directory: it only joins a group by its
invite link (`rejoindre_salon` with `name`), and answers `chercher_salons` and
`quitter_salon` with `error` (`code`: `non_pris_en_charge`). Discord: none of
these commands (an account joining a server by invite meets captchas and
breaks the terms of service). Mastodon has no public channels: its bridge answers
these commands with `error` (`code`: `non_pris_en_charge`). This section (the
source is `pont-irc/SALONS.md`)
follows that document's conventions: one JSON line per command or event, ids
**without** the service prefix on the bridge side, unknown fields ignored,
texts in French.

Through the server, the frames are the usual ones:
`{"svc":"irc","cmd":{…}}` and `{"svc":"irc","ev":{…}}`. The server relays
them as is; it does not cache `salons` / `serveurs_salons` answers (they are
answers to one client, but go to every client like any event: a client
ignores a `req` it did not send).

#### 5.13 bis.1 Where the channels live

A joined channel is an ordinary conversation of the `conversations` list,
**large** (§5.13): `large: true`, a `kind`, and a `parent` that groups it
under its server, network or space in the Channels tab (« Groupes »).
Private conversations (IRC and XMPP 1:1, Matrix DMs and small private rooms,
Zulip DMs and group DMs) are **not** large: they stay in the inbox.

| Service | Channel conversation id | `kind` | `parent` (no prefix) | `parent_name` | `section` |
|---|---|---|---|---|---|
| `irc` | `<network>/<#channel>` (`libera/#go-nuts`; channel name lowercased per the network's CASEMAPPING) | `irc_channel` | `n:<network>` | network name (`Libera.Chat`) | — |
| `matrix` | the room id (`!abc:matrix.org`) | `room` | the top-level space's room id (`!space:matrix.org`), or `hs:<server>` for a public room outside any space | space name, or the server name | sub-space name (nested spaces) |
| `xmpp` | the room's bare JID (`go@conference.example.org`) | `muc` | `muc:<MUC service domain>` | the service domain | — |
| `zulip` | `t<stream_id>:<topic>` (one conversation per stream + topic) | `topic` | `s<stream_id>` | `#<stream name>` | — |
| `telegram` | `c<channel id>` (channel or supergroup); a basic group `g<chat id>` is not large | `channel` (broadcast) or `supergroup` | — | — | — |
| `whatsapp` | the group's JID (`120363…@g.us`) | `community`, `community_group`, or none (an ordinary group stays in the inbox) | the community's JID, for its groups | the community's name | — |

New `kind` values (`irc_channel`, `room`, `muc`, `topic`): an older client
shows them with the generic icon (§5.13 already says so).

The parent also gets its icon through the existing
`{"ev":"avatar","conv":"<parent>","path":…}` event when the service has one
(Matrix space avatar, Zulip has none: the initial).

#### 5.13 bis.2 Listing the places one can search: `serveurs_salons`

Optional, for the « Découvrir » sheet's server picker.

```json
{"cmd":"serveurs_salons","req":"r0"}
```

```json
{"ev":"serveurs_salons","req":"r0","items":[
  {"id":"libera","name":"Libera.Chat","default":true,"connected":true},
  {"id":"oftc","name":"OFTC","connected":false}
]}
```

- IRC: the account's networks (§ IRC login in `pont-irc/main.go`).
- Matrix: the user's homeserver (`default`), then the servers already seen in
  joined rooms' ids (other servers' `/publicRooms` go **through** the user's
  homeserver, `?server=`; a server may refuse).
- XMPP: the MUC services found by disco#items + disco#info on the account's
  server (`identity category="conference"`), and the services of joined rooms.
- Zulip: a single item, the organisation (realm).
- Telegram: a single item, `{"id":"telegram","name":"Telegram","default":true}`.
- WhatsApp: an empty list (the clients don't ask: no search).

#### 5.13 bis.3 Searching: `chercher_salons`

```json
{"cmd":"chercher_salons","text":"golang","server":"libera","limit":50,"cursor":"","req":"r1"}
```

| Field | Meaning |
|---|---|
| `text` | the query; empty = the most populated channels. Matched case- and accent-insensitively against the name, and the topic when the service allows it |
| `server` | optional: an `id` from `serveurs_salons` (IRC network, Matrix server, XMPP MUC service). Absent: the default one |
| `limit` | page size; default 50, at most 200 |
| `cursor` | absent or empty for the first page; otherwise the `next` of the previous answer (opaque) |
| `req` | optional; echoed in the answer and in errors |

Answer (one per command, even when nothing is found):

```json
{"ev":"salons","req":"r1","query":"golang","server":"libera","items":[
  {"id":"libera/#go-nuts","name":"#go-nuts","topic":"The Go programming language","members":1234,
   "joined":false,"kind":"irc_channel","parent":"n:libera","parent_name":"Libera.Chat"}
],"next":"50","total":87,"partial":false}
```

| Item field | Meaning |
|---|---|
| `id` | what `rejoindre_salon` takes; equals the future conversation id when the service allows it (IRC, XMPP, Zulip stream: `s<stream_id>`; Matrix: the room id, with `alias` beside it) |
| `name` | display name (`#go-nuts`, room name, stream name) |
| `alias` | optional: Matrix canonical alias (`#go:matrix.org`); XMPP: the JID |
| `topic` | optional, plain text, at most 300 characters |
| `members` | member count when the service gives it (`-1`: unknown) |
| `joined` | already joined (then the client offers « Ouvrir » / « Quitter » instead of « Rejoindre ») |
| `needs_key` | optional: a password / key is required (XMPP `muc_passwordprotected`, IRC `+k` when known) |
| `invite_only` | optional: joining needs an invitation (Matrix `join_rule: invite/knock`, Zulip invite-only stream, XMPP `muc_membersonly`) |
| `avatar` | optional: an `mxc://`/https address (never downloaded by the search) |
| `kind`, `parent`, `parent_name` | as in §1, so the client can show where it will land |

Envelope fields: `next` (empty: no more pages), `total` (optional, `-1`
unknown), `partial` (`true` when the service truncated the list, e.g. an
IRC server that stopped `LIST` early, or a Matrix server whose directory
answered only part).

Caution and limits (each bridge):

- **IRC**: one `LIST` per network at most every **10 minutes**; its result is
  cached in memory and filtered locally (so paging and new queries cost
  nothing). If the server advertises `ELIST` with `M` (masks) and the query is
  not empty, the bridge sends `LIST *<query>*` instead (not cached for other
  queries), and with `U` it adds `>2` to skip near-empty channels. A running
  `LIST` is never started twice: a second search waits for it. 60 s at most;
  after that the answer is what arrived, `partial: true`. Items sorted by
  members, descending.
- **Matrix**: `POST /_matrix/client/v3/publicRooms` (`filter.generic_search_term`,
  `limit`, `since` = cursor, `server` = the chosen server). At most one request
  per second. `next` = `next_batch`. `total` = `total_room_count_estimate`.
- **XMPP**: disco#items on the MUC service (XEP-0030, with RSM paging, XEP-0059,
  when the service supports it), filtered locally; disco#info for the
  page's rooms only (name, description, occupants, `muc_passwordprotected`,
  `muc_membersonly`), at most 10 at a time. The list of items is cached
  10 minutes per service.
- **Zulip**: `GET /api/v1/streams` (public streams, plus mine) once, cached
  5 minutes, filtered and paged locally. `members` = subscriber count when the
  server sends it (`subscriber_count`, Zulip 10+), otherwise `-1`.
- **Telegram**: `contacts.search` (the global search: my own results first,
  then the public ones), at most one request per second. Only channels and
  supergroups come back (basic groups have no public username): `id`
  `c<n>`, `alias` `@username`, `members` = `participants_count` when Telegram
  gives it (else `-1`), `joined`, `kind` `channel` / `supergroup`,
  `invite_only` when joining sends a request to the admins. No `topic` (it
  would cost one call per result). Telegram has no « most populated » list:
  an empty or one-letter query answers an empty `items` (the clients show a
  hint instead of asking). No paging: `next` is always empty, `total` `-1`.
- **WhatsApp**: `error`, `code: "non_pris_en_charge"`.

#### 5.13 bis.4 Joining: `rejoindre_salon`

```json
{"cmd":"rejoindre_salon","id":"libera/#go-nuts","req":"r2"}
{"cmd":"rejoindre_salon","name":"#go-nuts","server":"libera","password":"clé","req":"r3"}
```

- `id`: an item id from `salons`; or `name` (+ `server`): what the user typed
  (IRC `#chan` — a missing `#` is added; Matrix `#alias:server` or
  `!roomid:server`, optionally `via` servers in `server`; XMPP
  `room@service` or `room` + `server`; Zulip stream name; Telegram `@name`,
  `name`, `t.me/name` (also `https://`, `telegram.me/`, a message link
  `t.me/name/123`, `tg://resolve?domain=name`: resolved, then joined; a
  person or bot just opens), or a private invite link `t.me/+HASH`,
  `t.me/joinchat/HASH`, `tg://join?invite=HASH` (`messages.importChatInvite`);
  WhatsApp: an invite link `https://chat.whatsapp.com/CODE`, or the code
  alone (`GetGroupInfoFromLink`, then `JoinGroupWithLink`; communities and
  announcement groups too).
- `password`: optional (IRC channel key, XMPP room password).
- Success, in this order:
  1. `{"ev":"conversation","item":{…large conversation…},"open":true}` (the
     client opens it, as after `new`);
  2. `{"ev":"salon_rejoint","req":"r2","conv":"<conversation id>","id":"<id asked>"}`.
  Joining an already joined channel succeeds the same way (no request).
- Telegram: `channels.joinChannel` for a result or a resolved name; an
  invite link already used (`USER_ALREADY_PARTICIPANT`) just opens the chat.
  WhatsApp: when already a member (the group's info answers), it just opens.
- Zulip: joining a stream = subscribing to it; it adds one conversation per
  recent topic (§1), each through `conversation` (without `open`), then
  `salon_rejoint` with `conv` = `s<stream_id>` (the parent).
- Failure:

```json
{"ev":"error","where":"rejoindre_salon","req":"r2","id":"libera/#go-nuts","code":"banni","text":"Vous êtes banni de #go-nuts."}
```

| `code` | When | Example (IRC numeric / Matrix errcode / XMPP condition / Zulip) |
|---|---|---|
| `introuvable` | no such channel/room/stream | 403 `ERR_NOSUCHCHANNEL`, `M_NOT_FOUND`, `<item-not-found/>`, stream unknown |
| `sur_invitation` | invitation required | 473 `ERR_INVITEONLYCHAN`, `M_FORBIDDEN` on an invite-only room, `<registration-required/>` (members-only), invite-only stream |
| `banni` | banned | 474 `ERR_BANNEDFROMCHAN`, `M_FORBIDDEN` « banned », `<forbidden/>` |
| `inscription_requise` | the network requires a registered/identified nick | 477 `ERR_NEEDREGGEDNICK` (also 489/520 on some ircds) |
| `cle_requise` | wrong or missing key/password | 475 `ERR_BADCHANNELKEY`, `<not-authorized/>` |
| `complet` | channel full | 471 `ERR_CHANNELISFULL`, `<service-unavailable/>` (max users) |
| `limite` | too many channels joined / rate limited | 405 `ERR_TOOMANYCHANNELS`, `M_LIMIT_EXCEEDED`, HTTP 429 |
| `non_connecte` | the network/server is not connected | |
| `refuse` | any other refusal (the server's text is in `text`) | |
| `non_pris_en_charge` | the service has no channels (Mastodon), or not this command (WhatsApp search and leave) | |
| `demande_envoyee` | not joined yet: the request awaits an admin's approval | Telegram `INVITE_REQUEST_SENT`, WhatsApp group with admin approval |
| `lien_invalide` | invite link expired, revoked or malformed | Telegram `INVITE_HASH_EXPIRED` / `_INVALID`, WhatsApp `ErrInviteLinkRevoked` / `ErrInviteLinkInvalid` |

Telegram's `FLOOD_WAIT_N` is `limite` with the wait in seconds,
`"wait": N`, and the text « Telegram demande d'attendre N s. » (clients
show it in their language from `wait`). Other Telegram refusals:
`USERNAME_NOT_OCCUPIED` → `introuvable`, `CHANNEL_PRIVATE` →
`sur_invitation`, `USER_BANNED_IN_CHANNEL` → `banni`, `CHANNELS_TOO_MUCH` →
`limite`, `USERS_TOO_MUCH` → `complet`. WhatsApp's HTTP 429 → `limite`.

#### 5.13 bis.5 Leaving: `quitter_salon`

```json
{"cmd":"quitter_salon","conv":"libera/#go-nuts","req":"r4"}
```

- Success: `{"ev":"deleted","conv":"libera/#go-nuts"}` (the existing event:
  the client and the server's cache forget it), then
  `{"ev":"salon_quitte","req":"r4","conv":"libera/#go-nuts"}`.
- Zulip: `conv` may be a topic (`t12:hello`: only that conversation is
  hidden, locally, until a new message arrives) or the stream (`s12`:
  unsubscribe; every `t12:*` conversation gets `deleted`).
- Matrix: `/leave`, then `/forget` (it no longer comes back with `/sync`).
- IRC: `PART` with no message; the channel is removed from the auto-rejoin
  list and its local log is erased.
- Telegram: `channels.leaveChannel` (channel, supergroup) or
  `messages.deleteChatUser` of myself (basic group); the conversation stays
  hidden until I join again. WhatsApp: `non_pris_en_charge`.
- Failure: `error`, `where: "quitter_salon"`, same `code`s.

#### 5.13 bis.6 Messages in channels

Ordinary `message` / `messages` events. In channels, the bridges set
`sender_id` (IRC nick, Matrix user id, XMPP occupant nick, Zulip user id),
`mentions_me` (my nick / display name / `@**me**` / `@all`…), `reply_to_me`
when the service has replies, and `mentions` on the conversation (unread
messages that mention me, counted by the bridge itself when the service does
not count them).

#### 5.13 bis.7 Annex: editing and removing my messages (`edit`, `retirer`)

Not specific to channels, but new in these bridges (the existing bridges
answer `edit` with an error, and have no `retirer`):

```json
{"cmd":"edit","conv":"<id>","id":"<message id>","text":"nouveau texte"}
{"cmd":"retirer","conv":"<id>","id":"<message id>"}
```

- `edit` success: a `message` event with the same `id`, the new `text` and
  `"edited":true` (also on received edits). Matrix (`m.replace`), XMPP
  (XEP-0308, last message only), Zulip (`PATCH /messages/{id}`), Mastodon
  (`PUT /api/v1/statuses/{id}`). IRC: `error` (`where: "edit"`).
- On `retirer` success the message has the same `id` and `system: "deleted"`.
  The optional display text is for older clients (§5.14). Matrix (redaction), XMPP
  (XEP-0424 retraction, when the server advertises it), Zulip
  (`DELETE /messages/{id}`, when the realm allows it), Mastodon
  (`DELETE /api/v1/statuses/{id}`). IRC: `error`.
- Failure: `{"ev":"error","where":"edit"|"retirer","conv","id","text"}`.

Threads implements both (my own messages). Slack also implements `edit` (`chat.update`) and `retirer` (`chat.delete`);
GroupMe only `retirer` (`DELETE`); IRC sends `retirer` as IRCv3 `REDACT` when
the server offers `draft/message-redaction` (otherwise `error`). The other
bridges answer `edit` with an error and `retirer` with « commande inconnue »:
clients offer these actions per service only.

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
| `deleted` | Remove this ID from the thread | Explicit deletion marker, including in history pages. Older clients may show a placeholder. |
| `call` | 📞 Appel | Telegram |
| `history_cleared` | Historique effacé | Telegram |
| `safety_number_changed` | 🔐 Le numéro de sécurité de cette personne a changé | Signal |
| `decrypt_failed` | ⚠ Un message n'a pas pu être déchiffré : vérifie dans Signal sur le téléphone | Signal |
| `undecryptable` | 🔒 Message chiffré illisible (clé manquante) | Matrix |
| `omemo_unsupported` | 🔒 message chiffré (OMEMO non pris en charge) | XMPP |

New shapes (`kind` `admin`): IRC « {a} a changé le sujet : {b} », « {a} vous a
expulsé de {b} » / « … ({c}) »; Slack reuses « {a} a rejoint le groupe » /
« {a} a quitté le groupe » (its other channel events keep Slack's English text).
Fixed strings: « Fil de discussion » (Slack, thread root not in memory),
« Message » (GroupMe, quoted message not in memory), « 📍 Position »,
« Slackbot ». IRC `ACTION` is rendered « * nick texte »; Mastodon content
warnings are prefixed « ⚠ ».

Only final states: a provisional text (« ⏳ Message en
attente », « 🔒 Message chiffré pas encore lisible ») is replaced later
by the real message, and has no code (recognizing the string
is enough). Conversation previews (`preview`) have no code.

**Friendly preview line.** In the list, notifications and Android Auto (never
in a bubble), the clients turn a preview that is only a placeholder (« 📷 Photo »,
« 📎 Pièce jointe », Snapchat's bilingual texts…) or a bare address into
« <emoji> Vous avez reçu … / Vous avez envoyé … » (« 🎬 Vous avez reçu un Reel
Facebook », « 🔗 Vous avez reçu un lien · exemple.com »), in the UI language.
Same rule and tables: `src/resume.rs`, `Resume.kt`, `Resume.swift`. Clients
also write « 📷 3 photos », « 🎬 2 vidéos », « 📎 2 fichiers » as a preview
for several attachments without text (so does the Snapchat bridge).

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
### 5.16 Scheduled conversation cleanup

Paired clients use the usual service envelope with raw bridge identifiers.
The feature starts disabled. Query the conversation when opening it.

```json
{"svc":"google","cmd":{"cmd":"auto_clean","action":"get","conv":"123"}}
{"svc":"google","cmd":{"cmd":"auto_clean","action":"flag","conv":"123","id":"456","flagged":true}}
{"svc":"google","cmd":{"cmd":"auto_clean","action":"set","conv":"123","minutes":1440,"keep_flagged":true}}
{"svc":"google","ev":{"ev":"auto_clean","conv":"123","supported":true,"minutes":1440,"keep_flagged":true,"flags":["456"],"last":0,"next":1800086400000,"busy":false,"error":"","removed":[]}}
```

- Intervals in minutes are 0 (off), 5, 15, 30, 60, 360, 720, 1440, 2880, 10080 and 43200.
  Setting an interval resets the countdown. All accessible messages up to the
  deadline are eligible on each run. Messages arriving after an overdue
  deadline are left for the next run. Only the server dispatches jobs.
- Scope is the user's own copy on Google Messages, private and basic group
  chats on Telegram, and the history known to the WhatsApp bridge. Other
  conversations, demo sessions and old bridges do not offer this capability.
  No revocation for others, deletion of exported files or backup erasure.
- Flags are private to the paired devices and can be set before activation.
  They protect messages only with `keep_flagged`. Settings are persisted in
  `auto-clean-<service>.json` and cleared at unpairing. The limits are 500
  plans per service and 2000 flags per conversation.
- The server broadcasts settings, progress and completion, and replays stored
  plans on reconnect. All times are Unix milliseconds or 0. Clients show
  warnings from `next` and update `last` only after a successful cycle.
  Evict only confirmed IDs in `removed` (the latest 2000), including partial
  progress after a failure. Errors are `unsupported`, `invalid`, `busy`,
  `failure` or the empty string. Never assume success when a client times out.

### 5.17 Foreground voice and video calls

The common in-app WebRTC controller lives in `assets/appels/appel.html`.
Each native host loads only that bundled document, binds it to one conversation
and call ID, and passes JSON through a private channel. The bridge implements
the remote service's signalling. The first adapter is Matrix VoIP v1
(`m.call.*`), for direct rooms with two joined participants. This adapter
does not handle MatrixRTC group calls, renegotiation or push wake-up.

XMPP supports direct audio and video sessions for known contacts using Jingle
Message Initiation (XEP-0353), Jingle (XEP-0166), ICE-UDP, DTLS and RTP with
RTCP multiplexing. When the recipient has available resources, the bridge
checks disco#info. If a device advertises Jingle without XEP-0353 and none
advertises XEP-0353, the call is sent to that full JID. Otherwise it waits
for a resource to reply with `proceed` before sending an offer. Incoming calls also support a direct
`session-initiate`. Delayed proposals and calls from rooms are ignored.
STUN and TURN discovery uses XEP-0215 on the account's own server. Without
a relay some network combinations cannot establish media.

* A `call` command or event carries `conv`, `call_id` and `action`. Use normal
  account prefixes. Never cache or replay these frames across a disconnection.
* The client chooses a fresh random ID for `start`, with a `video` boolean.
  An incoming `ring` event carries the remote ID, display `name`, `video` and
  `remaining` time in milliseconds. No capture starts on receipt of a ring.
* The server replaces the command's `endpoint` with a random per-connection
  ID. The bridge accepts the first `accept` or `reject`. On acceptance it
  sends `taken` to the other devices using `except`. Only the owner can
  subsequently send session commands. A standalone bridge has one endpoint.
* The owner receives `prepare` with ICE servers (`ice`), media mode and an
  optional incoming SDP `offer`. It requests media access and replies with
  `sdp` after gathering candidates. The caller receives `answer` with `sdp`.
  Additional remote candidates arrive as `candidates`. The server forwards
  these events only to the connection named in `target`. Never log SDP,
  candidates or temporary TURN credentials. Media flows between the clients
  directly or via a TURN relay supplied by the account’s Matrix or XMPP server.
* The connected client sends `alive` every 15 seconds. The bridge expires
  abandoned sessions after 60 seconds. `hangup`, a remote end or timeout
  produces `end`. The controller stops all local tracks on termination.

Telegram and Signal also report short-lived incoming notifications with
`notice: true` on `ring` and `end`. Hosts derive the service name from the
conversation prefix. These are read-only alerts with a local dismiss button.
They never request capture, send call commands or acknowledge an invitation.
The media session still requires the service's calling engine.

Run `go -C pont-matrix test -tags goolm ./...` with `GOEXPERIMENT=jsonv2`
for the fake homeserver tests. On Linux with PyQt6 WebEngine, run
`python3 essais/appels.py` from the repository root to check audio packets
and decoded video frames between two offscreen windows using synthetic devices.
For the Jingle media round trip build the adapter with
`go -C pont-xmpp test -c -o "$PWD/.cache/testxmpp"` and run
`python3 essais/appels.py --jingle`. This simulates both devices locally.
To exercise an independent Jingle implementation in both directions, install
the test dependency with `npm install --prefix .cache/jingle-ref --ignore-scripts --no-save stanza@12.22.1`
and run `python3 essais/appels.py --stanza` and
`python3 essais/appels.py --stanza --reverse`. These tests exchange Jingle XML
locally. A live call across XMPP servers and networks needs separate testing.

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
Each bridge has its folder, as 0700: `<data>/threads/`, `<data>/whatsapp/`,
`<data>/signal/`, `<data>/x/`, `<data>/telegram/`, `<data>/bluesky/`, `<data>/discord/`, `<data>/reddit/`, `<data>/tiktok/` (`session.json`, `convs.json`), `<data>/linkedin/`, `<data>/imessage/`, `<data>/slack/` (`session.json`, `gens.json`),
`<data>/groupme/` (`session.json`, `etat.json`), `<data>/irc/` (`reseaux.json`,
`journal/`), `<data>/matrix/` (`session.json`, `matrix.db`, `salons.json`),
`<data>/mastodon/` (`apps.json`, `session.json`, `statuts.json`),
`<data>/xmpp/` (`session.json`, `etat.json`), `<data>/zulip/` (`session.json`,
`masques.json`), `<data>/snapchat/` (`session.json`, `snapcap.json`: the
cookie jar, `cache.json`, `arret.json`, `bundle/`: Snap's web bundle
downloaded from Snap, `.verrou`) (SQLite databases and session: never
served by `get`, §6.1). On a Mac, `<data>` follows the same rule
(`JASETTE_DATA`, otherwise `~/.local/share/jasette`); a LaunchAgent should
set `JASETTE_DATA` explicitly, and the command-line commands
(`--jumeler`…) must see the same value.
`<data>/serveur/` (0700) contains `cert.pem`, `cle.pem`,
`appareils.json` (names, SHA-256 of tokens, dates), `jumelage.json` (current
code), `marques.json` (§5.5, with `archives_depuis` in addition; written through a temporary file then rename,
the previous version in `marques.json.bak`; an unreadable file is set
aside, never overwritten), `cache-<service>.json` (lists and messages from §5.8;
an unreadable file is ignored), `apns.json`, `apns.p8` and `apns-jetons.json`
(iOS push, §11) and `depots/`, all as 0600. The logs (standard error) never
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
| C→S | `{"svc":…,"cmd":{"cmd":"serveurs_salons"[,"req"]}}` | places to search (§5.13 bis) |
| S→C | `{"svc":…,"ev":{"ev":"serveurs_salons","items":[…][,"req"]}}` | answer (not cached) |
| C→S | `{"svc":…,"cmd":{"cmd":"chercher_salons","text"[,"server","limit","cursor","req"]}}` | channel directory search (§5.13 bis) |
| S→C | `{"svc":…,"ev":{"ev":"salons","query","items":[…][,"server","next","req"]}}` | search results (not cached) |
| C→S | `{"svc":…,"cmd":{"cmd":"rejoindre_salon","id"|"name"[,"server","password","req"]}}` | join a channel (§5.13 bis) |
| S→C | `{"svc":…,"ev":{"ev":"salon_rejoint","conv","id"[,"req"]}}` | joined (after `conversation` with `open:true`) |
| C→S | `{"svc":…,"cmd":{"cmd":"quitter_salon","conv"[,"req"]}}` | leave a channel (§5.13 bis) |
| S→C | `{"svc":…,"ev":{"ev":"salon_quitte","conv"[,"req"]}}` | left (after `deleted`) |
| C→S | `{"svc":…,"cmd":{"cmd":"edit","conv","id","text"}}` / `{"cmd":"retirer","conv","id"}` | edit / remove my message (§5.13 bis annex) |
| S→C | `{"svc":"irc","ev":{"ev":"reseaux","items":[…],"presets":[…]}}` | IRC networks, also at replay |
| S→C | `{"svc":"matrix","ev":{"ev":"chiffrement","needs_key","verified"}}` | Matrix encryption state, also at replay |
| C→S | `{"svc":"snapchat","cmd":{"cmd":"login","accepte_risque":true,"cookies":{…}}}` | Snapchat login (experimental, §5.4), forwarded untouched |
| S→C | `{"svc":…,"ev":{"ev":"state","state":"locked"|"relogin_required"|"unavailable","reason","text"}}` | stop state (§5.2), kept and replayed; never retried by the server |
| C→S | `{"get":{"id","chemin","sha256"}}` | download |
| S→C | `{"fichier":{"id",…}}` | chunks or error |
| C→S | `{"put":{"id","nom","donnees","fin"}}` | upload |
| S→C | `{"depose":{"id","chemin"|"erreur"}}` | end of upload |
| C→S | `{"apercu":{"id","url"}}` | link preview (§5.9) |
| S→C | `{"apercu":{"id","url","title","description","site","image"|"erreur"}}` | response, to this client alone |
| C→S | `{"apns":{"jeton","env","langue"}}` | iOS: register the APNs device token (§11) |
| S→C | `{"apns":{"ok","actif"|"erreur"}}` | answer, to this device alone |
| C→S | `{"mcp":{"id","action"[,"envoi"]}}` | MCP connection for Claude, Grok, ChatGPT and Gemini (§9) |
| S→C | `{"mcp":{"id","ouvert","jeton","port","adresses",…}}` | MCP connection state |

### Assistant conversations in Recents

On service `claude`, the authenticated command `{"cmd":"assistant_add","conv":"dots"}`
takes a catalogue key. The mappings are `dots` → `assistant:dots`, `grok-bot`
→ `assistant:grok-bot`, `muse` → `assistant:muse` and `claude` → `claude`.
Clients prepend `y:` to conversation IDs. No arbitrary address or contact
is accepted. The bridge persists the first addition time independently
of the message list and broadcasts a normal `conversation` event without
`open`, unread or an artificial message. Repeated additions return the
same item. Reconnecting clients receive the conversation through replay.

The experimental Dot uses `dots_login` with a dedicated renewable session
acquired after consent. The private request must never be logged or replayed.
The server verifies the primary Dot, direct room and participants and keeps
the session in `serveur/dots-session.json` (0600). A different room cannot
replace an existing link. The command `dots_logout` removes the session.
The chat is read-only unless connected. Sends require a stable `tmp_id`.
Only confirmed text sends result in successful delivery events. A first
history page is stored without triggering notifications for earlier messages.
On login and then every five minutes, the verified profile supplies the
conversation name and the Dot member's image through the usual `avatar`
event. Only a resized JPEG is shared, never the source URL. A Dot message
has `kind: "dots"` or `"dots_request"` for a pending interaction. Clients
open the fixed Dots home URL on user action. Browser sign-ins with matching
HTTPS origins use `dots_browser` and the hostname alone as text. Resolved
or expired cards change to `dots_closed` under the same message ID.
No form fields, approval tokens or user-supplied URLs are used to
construct the button.

A `dots_activity` message carries the browser activity summary and an
optional preview, and `dots_photo` carries the original photo with its
caption. Images use ordinary `attachments`, `download` and `media` events.
A media ID is scoped to the room and checked against the saved thread.
Only verified room files up to 20 MiB and 40 megapixels are accepted.
The clients render linked labels in the caption without fetching a
duplicate website preview. The server refreshes the latest page on
reconnection to recover previously unsupported activity and photos.
Grok Bot and Muse are external links and remain read-only.

## 9. MCP connection (Claude, Grok, ChatGPT, Gemini)

The server can offer an **MCP server** (Model Context Protocol) so that
Claude (claude.ai, Claude Code) and Grok (grok.com, the Grok command line)
can read the user's messaging. One address and one token: any MCP client
uses the same ones. It is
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
| `envoyer_message` | **only if allowed** (separate checkbox, off by default, reset to off on closing): existing `conversation`, `texte` ≤ 4000 characters; 5 sends per minute and 30 per hour at most; never Snapchat (`p:`, experimental) |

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
{"mcp":{"id":3,"action":"assistants"}}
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

- `assistants` returns only `{"mcp":{"id":3,"assistants":["ChatGPT","Claude"]}}`, the distinct names of initialized MCP sessions, excluding private conversations. An empty array means no active session. Older servers omit this field.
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

Grok, on a machine that reaches the server:

```sh
grok mcp add --transport http jasette http://<hôte>:47810/mcp --header "Authorization: Bearer <jeton>"
```

Grok also loads MCP entries already written for Claude (`~/.claude.json`) and
for Cursor. grok.com (Connectors > New connector > Custom) reaches the server
from the Internet and uses the same public HTTPS secret URL as claude.ai,
`https://<public name>/mcp/<jeton>`.

ChatGPT: chatgpt.com > Plugins > + > Add custom MCP server, with the same
public secret URL and no authentication. Codex (`~/.codex/config.toml`):

```toml
[mcp_servers.jasette]
url = "http://<hôte>:47810/mcp"
http_headers = { Authorization = "Bearer <jeton>" }
```

Gemini CLI:

```sh
gemini mcp add --scope user --transport http --header "Authorization: Bearer <jeton>" jasette http://<hôte>:47810/mcp
```

Each assistant gets its own Jasette conversation when it writes to the user,
from the name its MCP client gives (`serveur/claude.go`, `idClaude`): a name
with « grok » or « xai » → `y:grok`; « chatgpt », « openai » or « codex » →
`y:chatgpt`; « gemini » or « antigravity » → `y:gemini`; Claude → `y:claude`, an unnamed client → `y:ia`,
any other client → `y:<its name>`. The MCP title takes precedence for routing.
The optional `source_ia` argument to `ecrire_dans_jasette` declares the provider
(`chatgpt`, `claude`, `grok`, `gemini`). Otherwise the server checks the MCP
implementation name, then the title. This is display metadata, not verified
identity. Each incoming message retains its source. Conversations expose the
source of the last incoming message, even after the user replies. The desktop
uses a generic AI badge for unknown providers and keeps custom avatars.

## 10. Conversation continuity (Claude, Grok, ChatGPT or Gemini)

When someone writes, the server asks the chosen model what was already said
elsewhere that helps answer: the same person on another network, a promise,
an open question, someone else's answer on the same subject. The user picks
the service in Settings, then pastes that service's key. Claude
(`claude-sonnet-5-5` for analyses, summaries and provenance,
`claude-opus-5-5` for drafts), Grok (`grok-4.7` for all of them), ChatGPT
(`gpt-6.2-sol`, drafts `gpt-6.3-astra`; OpenAI's Responses API, like Grok:
`serveur/ia_responses.go`) or Gemini (`gemini-4-hydrogen`, drafts
`gemini-4-carbon`; generateContent, the whole exchange sent again at each tool
round: `serveur/ia_gemini.go`). Clients
show it in a band at the top of the conversation, for the user only. Off
until a key is given (`<data>/serveur/contexte.json`, 0600, field `service`:
`claude`, `grok`, `chatgpt` or `gemini`). A file from before the choice, with
only a key, follows the key's prefix: `sk-ant-` Claude, `xai-` Grok, `AIza`
Gemini, another `sk-` ChatGPT.
Implementation: `serveur/contexte.go`; clients: `src/contexte.rs`,
`android/…/ui/Continuite.kt`.

`contexte` frame, client → server, reply with the same `id`:

| `action` | Fields | Reply (besides `id`, `action`, `actif`, `service` (`claude`, `grok`, `chatgpt` or `gemini`, when a key is stored), `cle` masked, `erreur`) |
|---|---|---|
| `etat` | | |
| `cle` | `service` (`claude`, `grok`, `chatgpt` or `gemini`; absent: guessed from the key's prefix), `cle` | the key is checked with that provider before being kept; the prefix must match (`sk-ant-`, `xai-`, `sk-`, `AIza`) |
| `retirer` | | |
| `analyser` | `conv`, `personne` (the person's other conversation ids), `langue` (`fr`/`en`) | `conv`, `msg` (last message analyzed), `pertinent`, `points` [{`genre` (`attend_ma_reponse`, `attend_sa_reponse`, `repondu`, `contexte`, `provenance`), `texte`, `conversation`, `heure`, `echeance` (optional: when it is due, see §10 bis), `contact_nom` and `contact_photo` (optional, `provenance` only)}] |
| `echeances` | | `echeances` (§10 bis) |
| `marquer` | `conv`, `texte` (a point's text), `etat` (`fait`, `plus_tard` for 3 h, `annuler`) | `conv`, `points` (the last analysis without it) |
| `retenir` | `conv`, `texte` (a message's text, at most 600 characters), `personne`, `langue` | like `analyser`: `conv`, `msg`, `pertinent`, `points` |
| `repondre` | `conv`, `langue`, `flux` (optional: true) | `conv`, `brouillon`; with `flux`, `partiel` frames first (same `id`, the text so far) |
| `resumer` | `conv` (a group), `langue`, `flux` (optional), `garde` (optional: true) | `conv`, `msg` (last message summarized), `resume` (plain text: the topic in a line, then `•` lines, maybe a `→` line for what's expected of the user); with `flux`, `partiel` frames first. With `garde`, never calls the model: the summary already kept for `conv` in that language (`msg` tells at which message), or empty |

`retenir` (« Se rappeler » on a message: Android's long press, the desktop's
⋮ menu) keeps the message with the conversation's marked points (as `etat`
`retenir`, 30 days) and analyses the conversation again at once: every
analysis of that conversation then asks the model to make a point of each
remembered message, even one it wouldn't have judged important, unless its
point is already done.

The model reads through the MCP's read-only `lire_messages` and
`chercher_messages` (§9.2), six rounds at most. An analysis is computed once
per conversation and last message (devices share it), whoever wrote it: the
recent questions are followed both ways, across the person's networks.
A Google SMS from an unknown number (the conversation's name is only a
number) gets a first point of `genre` `provenance` (`serveur/provenance.go`):
The model, with its web search tool, says where the message seems to come from.
When it is sure of the sending organisation (never a person, never a scam), the
point also has `contact_nom` (its public name) and maybe `contact_photo`: the
server path of its icon, found from the name and domain only (App Store app
icon, then Wikidata logo or Wikipedia image, then the site's own icons;
`serveur/icone.go`, same address guard as link previews), squared to 512 px
JPEG and kept in `<media>/contacts` like an uploaded contact photo (§6.2). Clients
offer « Ajouter « nom » à mes contacts »: it sets the conversation's
`contacts_perso` entry (« Custom contacts rule ») with that name and that path
as is, no upload. Not named by a mark, the icon goes a day after the last
`analyser` answer that offered it; an icon gone is no longer offered.

Points marked `fait` (kept 30 days) or `plus_tard` (until due) are left out of
`analyser`'s answers, on every device, and the model is told about them so it
doesn't bring them back reworded (`contexte_points.json`). Nothing is sent or marked read.

`resumer` (« Résumé du sujet en cours », `serveur/resume.go`) is for groups
and is never asked by itself: clients ask it when the ✨ button is touched
(and with `garde` on opening the group, which costs nothing). The model gets the
group's last 60 messages (one line each, 1000 characters at most) and no
tools. The summary is kept per conversation, last message and language:
devices share it, asking again without a new message costs nothing, and
concurrent requests share one call.


### 10 bis. Deadlines (« échéances »): the ✨ on the avatar

A point can have an `echeance`: the date it is due, when the messages give
one (« Jérémie te rembourse le 15 », « je te reviens demain », « on se voit
vendredi 14 h »), in either direction. Format: `2026-12-15` (that day) or
`2026-12-15T17:00` (local time of the server); absent when the point has no
date. Clients may show it on the point (« 📅 15 déc. », « 📅 demain 17 h »).

**Background analysis.** Nobody opens a conversation to see a promise in it,
so the server analyses by itself: a bridge `message` event (received or sent,
less than 6 h old) whose text speaks of a date, a time, money or a
commitment (`parleDeTemps`, French and English words) schedules
`analyser` for its conversation 90 s later (a burst of messages: one
analysis), in the last language a device asked in, with the hand-made person
links (`personnes` mark). 40 background analyses per hour at most. Same cache
as `analyser`: the device that opens the conversation next gets the result
without a new call to Claude. Nothing without a Claude key.

**The list.** Every analysis (asked or in the background) replaces its
conversation's deadlines (`contexte_echeances.json`, at most 4 per
conversation, forgotten a month after their date). The deadlines **shown**
are those due within the next 24 h and still worth a reminder, minus the
points marked `fait` or `plus_tard` (§10, by their text). « Worth a reminder »:
the analysis also gives each dated point `utile_jusqua` (same format), until
when a reminder still helps — a bedtime, a call or an appointment shortly
after their time, a promised reply a few days, a debt a week or two; empty or
unreadable: a week after the deadline, never more. Past it, the ✨ goes:

```json
{"contexte":{"id":0,"action":"echeances","actif":true,"echeances":[
  {"conv":"m:123","texte":"⟦Jérémie⟧ doit te rembourser 40 $.","genre":"attend_sa_reponse",
   "echeance":"2026-12-15","quand":1797397140000,"utile":1798606740000,"retard":true}]}}
```

`quand`: when it is due, in ms (a date alone: 23:59 that day); `utile`: until
when it is shown, in ms; `retard`:
already past; soonest first. The server broadcasts this frame (id 0) to every
device whenever the list changes (an analysis, a point marked, time passing:
checked every 5 minutes), and answers `{"action":"echeances"}` with the same
list (with the asked `id`): devices ask once after connecting.

**Clients.** A conversation of the list gets a small ✨ on its avatar, in
the list and the Head: top right in the list, top left in the Head grid
(top right is the unread dot there); red when `retard`. Opening the
conversation shows the continuity band as usual (§10), its point with
« Fait » / « Plus tard »: marking it removes the ✨ on every device (the
server broadcasts the new list).

## 11. iOS push notifications (APNs)

iOS does not let an app keep its connection in the background: the iOS app
notifies **locally** while it is connected (foreground, and about 25 s after
leaving it), and the **server itself** sends push notifications to Apple
(APNs) for the rest of the time, with the user's own APNs key. No third-party
service is involved. Code: `serveur/apns.go`.

### 11.1 Registering a device: `apns`

After `{"auth":"ok"}`, an iOS device that has its APNs device token
(`registerForRemoteNotifications`) sends, at every connection (the token can
change):

```json
{"apns":{"jeton":"<device token, hex>","env":"production","langue":"fr"}}
```

- `jeton`: the APNs device token in hexadecimal (64 characters today;
  32 to 200 accepted, case ignored). **Empty** (`""`): unregisters this
  device (notifications turned off in the app).
- `env`: `production` (TestFlight, App Store, ad hoc) or `sandbox` (a build
  run from Xcode, `aps-environment` = `development`). It picks
  `api.push.apple.com` or `api.sandbox.push.apple.com`.
- `langue`: `fr` (default) or `en`: the language of the few texts the server
  writes (« 📷 Photo », « Nouveau message »…, and « Name : » vs « Name: »).

Answer, to this device alone:

```json
{"apns":{"ok":true,"actif":true}}
{"apns":{"ok":false,"erreur":"jeton APNs invalide (hexadécimal attendu)"}}
```

`actif`: whether the server has an APNs key (§11.4); `false` means the token
is kept but nothing will be sent until the key is installed. An old server
ignores the frame (no answer).

**Storage**: one registration per **paired device** (the SHA-256 of its
Jasette token, as in `appareils.json`), in `<data>/serveur/apns-jetons.json`
(0600): device name, token, `env`, `langue`, date. A new registration of the
same device replaces the previous one; the same APNs token under another
device (paired again) is moved. The registration is **forgotten** when the
device is revoked (`--revoquer`, at once or at the next server start), and
when APNs answers `410`, `BadDeviceToken` or `Unregistered`.

### 11.2 When a push is sent

For each `message` event from a bridge that is **new** (not already in the
server's copy of the conversation, never seen since the server started: an
update, a reaction, an edit or a replayed message sends nothing), **not from
me**, and less than 10 minutes old, the server sends a push to each
registered device, with exactly the Android client's exclusions:

| Case | Push |
|---|---|
| private list (`privees`, §5.5) | **none at all**, not even a neutral one (nothing may give the conversation away), as on Android |
| `spam` | none |
| `sourdine` with a deadline still to come, or `0` | none |
| `poubelle`, and the message is not newer than the mark | none (a newer message brings it back, and notifies) |
| `large` conversation (server channel, supergroup, community… §5.13) | none (Android does not notify them) |
| archived (`archives`) | **yes** (the message brings it back to the inbox, as on Android) |

Not applied (they are client-side settings that the server does not know):
the grouped promotions of the inbox's automatic grouping (Android's
« Promotions » box) and the per-device notification switch (the app turns
its notifications off by sending an empty `jeton`).

**Connected device: no push.** As long as the device has a connection
open to the server, it gets **no** push at all: the app notifies locally
(another conversation) or already shows the message (the open one), so
nothing is doubled. The rule is per device: an iPhone in the background
gets its push while the iPad has the app open. The app must therefore close
its connection when it stops handling notifications itself (end of the
background task); a connection lost without closing is seen after 90 s
(§5.3).

**Rate**: at most **one push per conversation and device every 5 s**. The
messages received in between are folded into a single push, sent at the end
of the 5 s (the latest message wins), unless the device has connected
meanwhile.

### 11.3 What the device receives

```json
{"aps":{"alert":{"title":"Famille","body":"Marie : On mange à 18 h ?"},
        "sound":"default","thread-id":"w:1203…@g.us","badge":2,"mutable-content":1},
 "conv":"w:1203…@g.us","svc":"whatsapp"}
```

- `title`: the conversation's name (from the server's lists), else the
  sender's, else the service's name. 80 characters at most.
- `body`: the message's preview, as on Android: its text (without the quote
  line of a reply, §5.1 bis), else « 📷 Photo », « 📷 3 photos »,
  « 🎞️ GIF », « 🎬 Vidéo », « 🎤 Message vocal », « 📎 name », « 📎 Pièce
  jointe », « Nouveau message » (in English with `langue: "en"`); in a group,
  « Sender : » before it. 240 characters at most.
- `thread-id` and `conv`: the conversation's **prefixed id** (as in the
  marks, §5.5): the app groups the notifications by conversation and opens
  `conv` when one is tapped. `svc`: the service (§5.1).
- `badge`: the number of conversations notified to this device since it last
  connected (reset at each connection; the app sets its own badge while it
  runs). Absent when 0.
- Headers: `apns-push-type: alert`, `apns-priority: 10`, `apns-topic`: the
  app's bundle id, `apns-collapse-id`: a hash of the conversation id (a newer
  push of the same conversation **replaces** the previous one in the
  notification center, like Android's one notification per conversation),
  `apns-expiration`: 24 h.
- `mutable-content: 1`: a Notification Service Extension may rewrite the
  notification (it is ignored without one).

### 11.4 Configuration

The key is the user's (paid Apple developer account: Certificates, IDs &
Profiles > Keys > « Apple Push Notifications service »): a `.p8` file, its
**Key ID** (10 characters) and the account's **Team ID** (10 characters).
Never in the repository.

```
jasette-serveur -apns-cle AuthKey_XXXXXXXXXX.p8 -apns-id XXXXXXXXXX -apns-equipe YYYYYYYYYY [-apns-sujet ca.jasette.ios]
jasette-serveur -apns etat       # state, and the registered devices
jasette-serveur -apns retirer    # removes the key and the configuration
```

`-apns-cle` checks the key (PEM, PKCS #8, ECDSA P-256), copies it to
`<data>/serveur/apns.p8` (0600) and writes `<data>/serveur/apns.json` (0600:
`key_id`, `team_id`, `topic`, default `ca.jasette.ios`); the original file
can then be deleted. A running server picks it up at the next message (no
restart). Without these files, or with an unusable key, push is simply
**off**: one log line at start-up (« apns : notifications push iOS
désactivées (…) »), no error, and registrations are still accepted and kept.

The server signs an ES256 JWT (`{"alg":"ES256","kid":<Key ID>}`,
`{"iss":<Team ID>,"iat":…}`) with the key, renewed every 50 minutes (and at
once on `ExpiredProviderToken`), and posts over HTTP/2 to
`https://api.push.apple.com/3/device/<token>` (or `api.sandbox…`). The logs
name the device and APNs' reason on failure; they never contain a device
token, the key, the JWT or a message's content.

## 12. Demo mode (`-demo`)

For the app store reviewers and the screenshots: a complete server whose
bridges are **simulated** (`serveur/demo*.go`, how-to in `serveur/DEMO.md`).
For a client nothing changes: same TLS, greeting, pairing, authentication,
frames and events; only the content is made up.

- **Services**: `telegram`, `bluesky`, `irc`, `matrix`, `mastodon`, `xmpp`,
  `zulip` only (open protocols or official APIs for third-party clients);
  `-services` is ignored. `{"auth":"ok"}` lists exactly those.
- **Data**: its own folder (`-donnees`, default `$XDG_DATA_HOME/jasette-demo`),
  never `<data>` (§7): the server refuses the normal folder, anything inside
  it, and a non-empty folder without the `.jasette-demo` marker file. Default
  port 47900.
- **Pairing**: the normal codes (`-demo -jumeler`), plus the permanent code
  of §3.1.
- **Bridges**: inside the server, no process. Made-up conversations (groups,
  one-to-one, §5.13 spaces), drawn avatars and photos, a voice message,
  reactions, quoted replies, unread, presence, times counted back from the
  bridge's start (each bridge starts again from scratch after 24 h). `send`
  and `send_media` are echoed, then « typing » (§5.11) and a short automatic
  reply a few seconds later; `react`, `read`, `edit`, `retirer`, `delete`
  change the bridge's memory only. `login`, `logout`, `unpair`, `new`,
  `create_group` and the channel directory answer an `error` (« Mode démo :
  action indisponible / Demo mode: not available »).
- **Marks** (§5.5): Head, favorites, a pinned group, moods, quick emojis and
  the service order are written on the first start (then kept like any marks).
- **Continuity** (§10, §10 bis): `actif` is true without a key; `analyser`,
  `repondre`, `resumer` and `echeances` answer with points written in advance
  for a few conversations (one dated point gives a ✨); `cle` and `retirer`
  answer an `erreur`. Never a call to an AI provider.
- **No outgoing network**: link previews (§5.9) are written in advance for the
  demo's own link, an `erreur` otherwise; no MCP (§9), no Funnel, no APNs key.


### Optional server-side Grok Bot and Muse text sessions

The personal server runs the optional workers in `pont-assistants` next to
its executable. They use private session directories under `serveur/`.
No worker credentials, browser profiles or login URLs travel on the chat
protocol. A successful poll of the pinned thread enables the existing
composer via a `conversation` event with `read_only: false`. The ordinary
`send`, `sent`, `message` and `messages` commands and events apply.
A disconnected worker restores read-only mode. The server does not resend
an ambiguous failure. Muse checks the outgoing bubble in its dedicated
web page. Grok checks the delivery result from the SDK. See
`pont-assistants/README.md` for installation and limitations.

## 13. Android phone SMS relay

The server advertises `sms` in the authenticated service list outside demo mode.
The Android source must hold the system SMS role. The user enables the relay in
Accounts for the primary pairing and can turn it off there. Every client paired
with that server can then read SMS and MMS, including verification codes and media, and initiate
billable sends. The connection uses the existing pinned TLS session. There is
no public HTTP endpoint, MCP tool, or SMS provider running on the server.

1. The phone sends `{"sms_phone":{"ev":"start","mms":true}}`. The server accepts one
   authenticated source at a time, replying with `{"sms_phone":{"cmd":"active"}}`
   or `{"sms_phone":{"cmd":"busy"}}`. Reconnecting with the same device token
   supersedes the old socket. The server requests the conversation list.
2. A desktop subscribes with `{"rejouer":"sms"}` on each connection. It gets
   `state` events for `ready`, `phone_offline` or `unpaired` and uses the
   normal `svc` / `cmd` and `svc` / `ev` envelopes. The desktop ID prefix is
   `sms:`. The wire conversation ID contains an Android thread ID and a tag
   bound to the relay activation and recipient. The phone recomputes the tag
   before sending. Bare local Android thread IDs remain local.
3. The server forwards `conversations`, `messages`, `read`, `new` and
   `send` under `sms_phone`. The phone returns `conversations`, `conversation`,
   `messages`, `message`, `sent` or `error` through that same envelope.
   A new conversation takes a phone number. Sending takes a conversation ID,
   text and a unique `tmp_id`. The phone resolves the number again from Android.
   Short codes, groups and RCS sends are unavailable. RCS uses the Google bridge.
   A phone advertising `mms` accepts `send_media` for one photo or short video,
   with optional text, using a completed `put` from the same client. Android checks
   the SIM limit and resizes images before submission. A `download` names a part
   of a specific MMS in the tagged conversation. The phone rechecks membership
   and returns `media` via a temporary upload. Only the requesting sockets get
   a download grant for that file. The normal deposit cleanup still applies.
4. The phone observes its SMS provider and publishes live updates. The server
   keeps the latest list in memory for subscribers, and asks the phone for
   history pages using `count` and `before_time`. The desktop keeps its usual
   local cache. The server clears the relay on disconnect or explicit `stop`.
5. Neither end queues SMS sends across an outage. The phone records the most
   recent 256 request IDs before submission. A positive `sent` acknowledges
   submission to Android. The provider row gives the subsequent status.
   A disconnect or timeout before acknowledgement leaves delivery uncertain.
   Check the phone before manually retrying.
