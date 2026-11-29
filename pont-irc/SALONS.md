# Channel directory, join and leave (`chercher_salons`, `rejoindre_salon`, `quitter_salon`)

Shared by the IRC, Matrix, XMPP and Zulip bridges (`pont-irc`, `pont-matrix`,
`pont-xmpp`, `pont-zulip`). Mastodon has no public channels: its bridge answers
these commands with `error` (`code`: `non_pris_en_charge`). This text is meant
to be copied into `serveur/PROTOCOLE.md` (§5.13 bis) at integration time; it
follows that document's conventions: one JSON line per command or event, ids
**without** the service prefix on the bridge side, unknown fields ignored,
texts in French.

Through the server, the frames are the usual ones:
`{"svc":"irc","cmd":{…}}` and `{"svc":"irc","ev":{…}}`. The server relays
them as is; it does not cache `salons` / `serveurs_salons` answers (they are
answers to one client, but go to every client like any event: a client
ignores a `req` it did not send).

## 1. Where the channels live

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

New `kind` values (`irc_channel`, `room`, `muc`, `topic`): an older client
shows them with the generic icon (§5.13 already says so).

The parent also gets its icon through the existing
`{"ev":"avatar","conv":"<parent>","path":…}` event when the service has one
(Matrix space avatar, Zulip has none: the initial).

## 2. Listing the places one can search: `serveurs_salons`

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

## 3. Searching: `chercher_salons`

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

## 4. Joining: `rejoindre_salon`

```json
{"cmd":"rejoindre_salon","id":"libera/#go-nuts","req":"r2"}
{"cmd":"rejoindre_salon","name":"#go-nuts","server":"libera","password":"clé","req":"r3"}
```

- `id`: an item id from `salons`; or `name` (+ `server`): what the user typed
  (IRC `#chan` — a missing `#` is added; Matrix `#alias:server` or
  `!roomid:server`, optionally `via` servers in `server`; XMPP
  `room@service` or `room` + `server`; Zulip stream name).
- `password`: optional (IRC channel key, XMPP room password).
- Success, in this order:
  1. `{"ev":"conversation","item":{…large conversation…},"open":true}` (the
     client opens it, as after `new`);
  2. `{"ev":"salon_rejoint","req":"r2","conv":"<conversation id>","id":"<id asked>"}`.
  Joining an already joined channel succeeds the same way (no request).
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
| `non_pris_en_charge` | the service has no channels (Mastodon) | |

## 5. Leaving: `quitter_salon`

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
- Failure: `error`, `where: "quitter_salon"`, same `code`s.

## 6. Messages in channels

Ordinary `message` / `messages` events. In channels, the bridges set
`sender_id` (IRC nick, Matrix user id, XMPP occupant nick, Zulip user id),
`mentions_me` (my nick / display name / `@**me**` / `@all`…), `reply_to_me`
when the service has replies, and `mentions` on the conversation (unread
messages that mention me, counted by the bridge itself when the service does
not count them).

## 7. Annex: editing and removing my messages (`edit`, `retirer`)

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
- `retirer` success: a `message` event with the same `id`, `system: "deleted"`
  and the text « 🚫 Message retiré » (§5.14). Matrix (redaction), XMPP
  (XEP-0424 retraction, when the server advertises it), Zulip
  (`DELETE /messages/{id}`, when the realm allows it), Mastodon
  (`DELETE /api/v1/statuses/{id}`). IRC: `error`.
- Failure: `{"ev":"error","where":"edit"|"retirer","conv","id","text"}`.
