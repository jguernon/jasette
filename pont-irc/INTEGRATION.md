# Integrating the five open-protocol bridges (IRC, Matrix, Mastodon, XMPP, Zulip)

Phase 1 (done): the bridges `pont-irc/`, `pont-matrix/`, `pont-mastodon/`,
`pont-xmpp/`, `pont-zulip/`, the Mastodon (and Matrix SSO) login windows in
`connexion/`, offline tests, and the channel-directory spec
(`pont-irc/SALONS.md`). Nothing outside these folders was changed.
This note lists what phase 2 must touch.

## 1. Service ids, binaries, prefixes, colours

Prefixes already taken: none (Google), `m:` `i:` `w:` `s:` `x:` `t:` `b:`
`d:` `r:` `l:` `a:` (iMessage), and `k:` (Slack), `g:` (GroupMe) used by the
bridges being written in parallel.

| Service id | Binary | Env override | Data | Prefix | Colour | Login |
|---|---|---|---|---|---|---|
| `irc` | `jasette-irc` | `JASETTE_IRC` | `<data>/irc/` | `c:` (« chat ») | `#4E6E58` (muted green-grey; EGA: dark grey `#555555`/green `#55FF55`) | networks: preset or host/port/TLS + nick (+ alt nick, SASL PLAIN) |
| `matrix` | `jasette-matrix` | `JASETTE_MATRIX` | `<data>/matrix/` | `e:` (Element) | `#0DBD8B` | homeserver + user + password, or SSO (login window) ; recovery key |
| `mastodon` | `jasette-mastodon` | `JASETTE_MASTODON` | `<data>/mastodon/` | `f:` (fediverse) | `#6364FF` | instance → OAuth window (out-of-band code) |
| `xmpp` | `jasette-xmpp` | `JASETTE_XMPP` | `<data>/xmpp/` | `j:` (Jabber) | `#1D63ED` | JID + password |
| `zulip` | `jasette-zulip` | `JASETTE_ZULIP` | `<data>/zulip/` | `z:` | `#6492FE` | server URL + email + API key (or password → API key) |

Order in `ordreServices` / the clients: after `linkedin` (and the Slack /
GroupMe / iMessage additions): `irc`, `matrix`, `mastodon`, `xmpp`, `zulip`.

Bridge-side conversation ids (without prefix):

- IRC: `<network>/<#channel>` and `<network>/<nick>` (lowercase per the
  network's CASEMAPPING). Messages: IRCv3 `msgid`, or `local-…`.
- Matrix: the room id `!…:server`. Messages: event id `$…`.
- Mastodon: the Mastodon conversation id; a not-yet-created one is
  `nouveau:<account id>[,<id>…]` until the first send (then `deleted` +
  `conversation` with `open:true`). Messages: status ids.
- XMPP: the bare JID (1:1 and MUC); a private message through a room: the
  full occupant JID. Messages: the `id` attribute (1:1), the room's
  stanza-id (XEP-0359) in rooms.
- Zulip: `t<stream_id>:<topic>` (large), `d<user ids>` (DMs; `d42,57` group
  DM). Messages: Zulip ids.

Note: the IRC and Zulip ids contain `/` and `:`; Matrix/XMPP ids contain
`!`, `@`, `:`. The clients must treat the part after the prefix as opaque
(no splitting on `:` after the first one).

## 2. `serveur/`

- `ponts.go`: five entries in the binary table (name, env var, data folder),
  `ordreServices`, and the `case` that marks them optional (launched only if
  the binary exists). Matrix: also nothing special to pass (pure Go).
- `marques.go`: the prefix table (`"irc": "c:"`, `"matrix": "e:"`,
  `"mastodon": "f:"`, `"xmpp": "j:"`, `"zulip": "z:"`).
- `main.go`: `--services` help text.
- `cache.go` (§5.8 preloading): IRC and XMPP are cheap, but there is no
  server history for most IRC networks: preload only private conversations
  (never `large`, as today). Suggested: IRC `{nombre: 8, compte: 40,
  total: 15, pause: 1s}`; Matrix `{8, 30, 15, 2s}`; Mastodon `{5, 20, 10,
  3s}` (rate limits); XMPP `{8, 30, 15, 2s}`; Zulip `{8, 30, 15, 2s}`.
- Replay (§5.2): also keep and replay, per service, the latest
  `reseaux` (IRC network list) and `chiffrement` (Matrix: `available`, `needs_key`,
  `verified`) events, and `login_step` for Mastodon while waiting for the
  OAuth code (like Telegram's).
- Commands to relay as is (no special handling): `chercher_salons`,
  `rejoindre_salon`, `quitter_salon`, `serveurs_salons`, `edit`, `retirer`,
  `reseaux`, `ajouter_reseau`, `retirer_reseau`, `membres` (IRC),
  `cle_recuperation` (Matrix), `contacts` (XMPP). Never log `login`,
  `ajouter_reseau`, `cle_recuperation` payloads (passwords, keys, API keys):
  extend the existing redaction (`password`, `api_key`, `sasl_password`,
  `server_password`, `key`, `login_token`, `code`).
- Answers `salons` / `serveurs_salons` / `salon_rejoint` / `salon_quitte`:
  broadcast like any event (they carry `req`); not cached.
- `mcp.go`: add the five services to the `service` enums of the tools
  (read-only listing works unchanged).
- `PROTOCOLE.md`: §4 services list, §5.1 `svc` list, §5.4 table (five rows)
  and one paragraph per bridge (take them from each `main.go` header), new
  §5.13 bis = `pont-irc/SALONS.md`, §5.13 new `kind`s (`irc_channel`,
  `room`, `muc`, `topic`), §5.14 new `system` codes (below), §7 data folders,
  §8 frame summary (`chercher_salons`/`salons`, `rejoindre_salon`/
  `salon_rejoint`, `quitter_salon`/`salon_quitte`, `serveurs_salons`).

## 3. Build and packaging

All five are pure Go, no cgo (Android's cgo+NDK build also works).
**Matrix needs the build tag `goolm`** (mautrix's pure-Go olm; without it
mautrix links libolm through cgo): `go build -tags goolm`. A forgotten tag
fails loudly (libolm link error, or « build constraints exclude all Go files
in crypto/libolm »; `exige_goolm.go` adds an explanatory error);
`pont-matrix/build.sh` shows the command. Matrix does not use mautrix's
cryptohelper (it pulls go-sqlite3/cgo): `chiffrement.go` wires the olm
machine on modernc SQLite.

- `paquets/empaqueter.sh`: the five `pont-*:jasette-*` pairs (Matrix with
  `-tags goolm`), `EXECUTABLES`, and `SCRIPTS` += `jasette-connexion-mastodon.py`
  (and `jasette-connexion-matrix.py` if kept).
- `paquets/installer.sh`, `paquets/empaqueter-windows.sh`,
  `macos/construire.sh`, `snap/publier-snap.sh` (`PONTS`, `SCRIPTS`): same.
- `android/build-ponts.sh`: `construire pont-irc libjasette-irc.so` etc.;
  Matrix needs the tag: add an optional third argument to `construire`
  (`go build -tags goolm …`).
- `flatpak/generer-sources.sh`: add the five folders (vendored
  `modules.txt` + `sources.json` under `flatpak/go/pont-*/`), and
  `flatpak/net.jasette.Jasette.yml`: the build loop (Matrix: `-tags goolm`)
  and the five `go/pont-*/sources.json`.
- Windows login helper (`connexion/windows/src/main.rs`): a `Genre` for
  Mastodon (open the authorize URL given as argument, catch
  `/oauth/authorize/native?code=` on the same host, print
  `{"code":…,"platform":"mastodon"}`) and for Matrix SSO if kept. macOS:
  same in `macos/connexion/main.swift`. Android: a WebView doing the same.
- iOS: nothing runs bridges locally; only the client side (§4).

## 4. Clients (desktop `src/`, Android, iOS)

Common:

- `Service` enum: five variants, names, prefixes, colours, icons; settings
  rows (Comptes) and the « Groupes » tab sections (`src/groupes.rs`: they
  appear automatically from `large`/`parent`, but the service must be in
  the section order list).
- Icons: `assets/services/{irc,matrix,mastodon,xmpp,zulip}-{40,64,96,128}.png`
  and the `-ega-` variants; Android `drawable-nodpi/service_*.png`; iOS
  `service-*.imageset`. Matrix, Mastodon, XMPP and Zulip have official
  logos with permissive brand guidelines (check each); IRC has no logo:
  draw a generic « # » speech bubble.
- `src/ponts_langue.rs` and `Langue.kt` (§5.14): new texts and `system`
  codes:
  - `undecryptable`: « 🔒 Message chiffré illisible (clé manquante) »
    (Matrix, final); the provisional « 🔒 Message chiffré pas encore
    lisible » already exists;
  - `omemo_unsupported`: « 🔒 message chiffré (OMEMO non pris en charge) »
    (XMPP);
  - IRC admin shapes: « {a} a changé le sujet : {b} », « {a} vous a expulsé
    de {b} » / « … ({c}) »; ACTION is rendered « * nick texte » (no
    translation needed);
  - Mastodon content warnings: « ⚠ … » prefix.
- Message field `edited: true`: show « (modifié) ». Commands `edit` and
  `retirer` in the message menu, offered only for these services (and later
  others) — see SALONS.md §7.
- Conversation field `topic` (IRC, optional): show under the channel name.

Channels tab (« Groupes »):

- « Découvrir » button on each service section that supports it (IRC,
  Matrix, XMPP, Zulip): a search sheet. `serveurs_salons` fills a server
  picker (IRC network, Matrix server, XMPP MUC service, Zulip realm);
  the text field sends `chercher_salons` (debounced, 400 ms; `limit` 50;
  « Plus » sends `cursor` = `next`); rows show name, topic, member count,
  `invite_only`/`needs_key` badges and « Rejoindre » / « Ouvrir » /
  « Quitter » (`joined`). A « Rejoindre par nom » field sends
  `rejoindre_salon` with `name` (+ `server`), and asks for a password when
  the error code is `cle_requise`. Error codes map to French texts (the
  bridge already gives `text`).
- On a channel (and on a parent row): « Quitter le salon » →
  `quitter_salon` (Zulip: on a topic hides it, on the stream row unsubscribes).
- IRC: the channel header can show `membres` (command `membres`).

Login forms (Settings > Comptes):

- **IRC**: « Ajouter un réseau »: preset picker (Libera.Chat, OFTC, Autre),
  for Autre host / port / TLS switch, nick, alternate nick, optional SASL
  account + password, optional server password. Sends `login` (first
  network) or `ajouter_reseau` with `{"reseau":{…}}`. A list of networks
  from the `reseaux` event (state dot, current nick, error), with
  « Modifier » (same command, same `id`) and « Retirer » (`retirer_reseau`).
- **Matrix**: homeserver (default `matrix.org`), user, password; « Se
  connecter avec SSO » runs `jasette-connexion-matrix.py <homeserver>` and
  sends `login` with its `login_token`. After `ready`, if `chiffrement`
  says `needs_key`, a banner « Saisir la clé de récupération » → field →
  `cle_recuperation`.
- **Mastodon**: instance picker (text field with suggestions:
  mastodon.social, mstdn.ca, piaille.fr, mastodon.online…), `login` with
  `server` → on `login_step` `step:"oauth"`, run
  `jasette-connexion-mastodon.py <url>` (desktop) / WebView (Android) and
  send `login_code` with the printed `code`; fallback: show the URL and a
  code field (out-of-band copy/paste).
- **XMPP**: JID, password, optional « serveur:port » (advanced).
- **Zulip**: server URL, email, and either API key (Zulip: Paramètres
  personnels > Compte et confidentialité > Clé API) or password.

New conversation sheet (`src/nouveau.rs`): IRC (`network/nick`), Matrix
(`@user:server`), Mastodon (`@user@instance`, `create_group` allowed),
XMPP (JID), Zulip (person; or a topic in a stream via `new` with `conv`
= `s<id>` and `text` = topic).

## 5. Website and README

- README: the five services in the intro list and a paragraph each (what
  is supported, what is stored, e.g. « IRC : les mots de passe SASL sont
  gardés dans `<data>/irc/reseaux.json` (0600), IRC n'ayant pas de jeton »;
  « Matrix : chiffrement de bout en bout (clé de récupération) » ;
  « XMPP : OMEMO pas encore pris en charge »).
- jasette.net: services grid (five logos), FAQ entries (IRC networks,
  Matrix recovery key, Mastodon: direct messages only, XMPP: no OMEMO yet,
  Zulip: API key).

## 6. Protocol gaps and open questions

1. `edit` / `retirer` / `edited` are new to the protocol (SALONS.md §7);
   older bridges answer `edit` with an error and `retirer` with « commande
   inconnue ». The clients should only offer them per service.
2. New `system` codes `undecryptable`, `omemo_unsupported` (§5.14 tables).
3. No generic « account with several sub-accounts » concept: IRC's networks
   live inside one `irc` service (`reseaux` event). A later generic
   `comptes` event could replace it.
4. `serveurs_salons` / `salons` answers are broadcast to every client (as
   all events are); clients ignore a `req` they did not send.
5. Channel member lists: only IRC has a `membres` command; Matrix/XMPP/
   Zulip could adopt it (`{"ev":"membres","conv","items":[…]}`).
6. Read receipts are only sent on explicit `read` everywhere (Matrix
   receipts, XMPP markers, IRC MARKREAD, Zulip flags); no « read on open ».
7. The client has no « invitation to a channel » UI: Matrix invites come
   as `request: true` conversations (accept/ignore, like Reddit); IRC
   INVITE and XMPP MUC invitations are logged only.
8. History: IRC servers without `draft/chathistory` (Libera, OFTC) only
   have what the bridge saw while running; Mastodon has one thread per
   conversation without paging.
9. Mastodon conversation ids for unsent new conversations
   (`nouveau:…`) are replaced on first send (`deleted` + `conversation`
   `open:true`): the client must move a draft and keep the open view.

## 7. Per-bridge limits worth knowing (from phase 1)

- IRC: no TLS-certificate exception for self-signed servers; INVITE ignored;
  SASL EXTERNAL (client certificates) not offered.
- Matrix: no interactive SAS/emoji verification (recovery key only); no
  `sender_avatar` or group mosaics; threads shown flat; spaces cannot be
  joined from the directory (filtered out); others' typing not relayed.
- Mastodon: one thread per conversation, no paging; edits/deletes of
  others' DMs only seen on refresh; 500-character limit reported by the
  server's 422.
- XMPP: OMEMO not supported (placeholder, `aesgcm://` refused); no stream
  management (XEP-0198), no avatars, no MUC invitations; XEP-0048
  fallback rewrites the whole bookmark list.
- Zulip: topics only seen in the topic list have `time: 0` until opened; no
  thumbnails; joining a stream without topics opens nothing.
