# Jasette server: demo mode

`jasette-serveur -demo` runs a complete Jasette server whose bridges are
**simulated**: the app shows full conversation lists, threads, groups and
spaces, but every person, message and picture is made up, and the server
never goes out on the Internet. It is meant for the Google Play and App
Store reviewers (the store builds are clients of a Jasette server) and for
the screenshots.

Only services with open protocols or official APIs for third-party clients
appear: **Telegram, Bluesky, IRC, Matrix, Mastodon, XMPP, Zulip**. No other
service exists in demo mode, whatever `-services` says.

Code: `demo.go` (setup, marks), `demo_pont.go` (the simulated bridges),
`demo_donnees.go` (the conversations), `demo_images.go` (drawn avatars,
photos, voice message), `demo_ia.go` (AI points and link preview written in
advance), `demo_test.go`. Protocol: `PROTOCOLE.md` §12.

## Running it

```sh
jasette-serveur -demo                              # FR conversations, port 47900
jasette-serveur -demo -demo-langue en              # EN conversations
jasette-serveur -demo -donnees /srv/jasette-demo -port 47900 -demo-code 246810
```

| Option | Default | |
|---|---|---|
| `-demo` | off | demo mode |
| `-donnees DIR` | `$XDG_DATA_HOME/jasette-demo` (`~/.local/share/jasette-demo`) | the demo's own data folder |
| `-port N` | **47900** in demo mode | TLS port |
| `-ecoute ADDR` | all | listen address |
| `-demo-code NNNNNN` | `246810` | permanent pairing code |
| `-demo-langue fr\|en` | `fr` | language of the conversations, AI points and preview |

The data folder is never the user's: the server refuses the normal Jasette
folder (`JASETTE_DATA` or `~/.local/share/jasette`), anything inside it, and
any non-empty folder that does not hold the `.jasette-demo` marker file it
writes itself. `JASETTE_DATA` and `JASETTE_MEDIA` are set to the demo folder
before anything is read. Inside: `serveur/` (certificate, paired devices,
marks, caches) and `media/demo/` (drawn files). To start from scratch, stop
the server and delete the folder.

At start-up the log shows the permanent code and its verification code:

```
MODE DÉMO : données dans /srv/jasette-demo, aucun accès réseau sortant
MODE DÉMO : code de jumelage permanent 246 810 (vérification 973 254)
```

The usual commands work on the demo folder when given `-demo` (and the same
`-donnees`): `-demo -jumeler` (a normal 10-minute code), `-demo -appareils`,
`-demo -revoquer NAME`, `-demo -empreinte`. `-apercu`, `-apns`, `-mcp` and
`-funnel` are refused in demo mode.

## Pairing (the reviewer)

In the app: « Client » / connect to a Jasette server, then:

1. address: the demo server's host name or IP, port 47900 (or the one chosen);
2. code: **246 810** (or the `-demo-code`);
3. the app shows a verification code: it must match the one in the server's
   log (it depends on the server's certificate, so it is the same for every
   reviewer as long as the folder is kept).

The permanent code never expires and works for any number of devices; the
normal limit of 10 failed attempts per IP address over 10 minutes still
applies. It exists only in demo mode: a normal server never accepts it.
Paired devices can be listed and removed with `-demo -appareils` /
`-demo -revoquer`.

## What the demo contains

About twenty conversations across the seven services, dated today, yesterday
and last week, counted back from the bridge's start:

- **Telegram**: Maya (one-to-one, online now, a lake photo with reactions, a
  quoted reply, unread), « Randonnée du samedi 🥾 » (group: car pooling, a
  voice message, reactions, unread, pinned), « Club photo · Nouvelles »
  (channel, in Groupes, a sunset photo).
- **Matrix**: Noah (encrypted one-to-one), « Famille 🏡 » (group, a painting
  photo, unread), the « Collectif du quartier » space with
  `#jardin-communautaire` (a mention of me) and `#annonces` (read-only).
- **Bluesky**: Léa (a link with its preview), Camille.
- **Mastodon**: Inès, the neighbourhood library.
- **XMPP**: Jules (a quoted reply), « Recettes du dimanche » (MUC).
- **Zulip**: Sam (a promise for tonight: the ✨ deadline), two topics of
  `#atelier-vélo`.
- **IRC**: `#cafe-linux` on « Réseau Exemple » (topic, a mention), a
  private conversation with robin.

Me: « Alex ». All names are first names only and invented; all addresses use
`example.org`; no phone number. Avatars are initials on colored gradients;
photos are drawn (a lake, a sunset, an abstract painting); the voice message
is a few soft notes.

**Home screen**, written on the first start: Head (Maya, Léa, Noah, Jules,
Inès, Sam), favorites (Maya, Famille, Léa), « Randonnée du samedi » pinned,
moods (Maya: Océan, Famille: Soleil, Léa: Lavande), quick emojis (Maya ❤️,
the hike group 🥾), the service order Telegram, Matrix, Bluesky, Mastodon,
XMPP, Zulip, IRC. Changes made by a device are kept like normal marks.

**Sending** works: the message appears, the other person « types » and
answers a few seconds later with a short reply. Reactions, read, edit,
removal and deletion change only the bridge's memory. Logging out, adding an
account, creating a group or joining a channel answer « Mode démo : action
indisponible ». Every bridge starts again from scratch after 24 h, so
« today » stays today on a server left running (or restart it).

**AI (continuity)**: shown as on, without any key and without ever calling
Claude or Grok. Written points for Maya (Telegram), Léa (Bluesky), Famille
(Matrix) and Sam (Zulip, dated tonight: the ✨ on his avatar); summaries for
the hike group, Famille and `#cafe-linux`; drafts for « Répondre avec le
contexte ». Marking a point done or later works (kept in the demo folder).

**No outgoing network**: no bridge process, link previews only for the demo's
own link (`https://example.org/sentiers-d-hiver`), no MCP, no Funnel, no
push notifications.

## Hosted for the reviewers (since 2026-12-03)

On ThinkCentreTC, apart from the real server and its data:

- binary `~/.local/lib/jasette-demo/jasette-serveur`, data
  `~/.local/share/jasette-demo`, user service `jasette-demo`
  (`-demo -donnees … -port 47900 -demo-langue en`), lingering on;
- public through Tailscale Funnel, TCP port **10000** only, with the PROXY
  line: `tailscale funnel --bg --tcp 10000 --proxy-protocol 1
  tcp://127.0.0.1:47900` (off: `tailscale funnel --tcp=10000 off`);
- for the reviewer: address `thinkcentretc.tail14026a.ts.net`, port `10000`,
  code `246810`, verification `043 689` (stays as long as the folder's
  certificate is kept).
- Update: build, scp to `jasette-serveur.neuf`, `mv`,
  `systemctl --user restart jasette-demo`. Clear the reviewers' devices with
  `-demo -donnees ~/.local/share/jasette-demo -appareils` / `-revoquer`.

### Two-device testing

The demo service accepts a second permanent pairing code when
`JASETTE_DEMO_CODE_2` is set in its private systemd environment file
(`~/.local/lib/jasette-demo/demo.env`, mode 0600). It must be six digits
and differ from the first code. Both codes pair devices with the same
simulated inbox. Each device receives its own revocable token. Each code
has its own verification number. Update the corresponding Google Play
Sign in details whenever a code or the demo certificate changes.
The normal server ignores this environment variable.

## Hosting it elsewhere

1. A small always-on machine or VPS, **separate** from the real server and
   its data (or at least another user account). Build `jasette-serveur`
   (`cd serveur && go build`); the bridges are not needed.
2. A dedicated folder and a service, for example a systemd unit running
   `jasette-serveur -demo -donnees /srv/jasette-demo -demo-langue en`
   as an unprivileged user, restarted on failure (a daily restart is optional:
   the bridges refresh themselves every 24 h).
3. Open TCP 47900 (or put it behind the same reverse path as the real server:
   it accepts a PROXY v1 line from localhost, `main.go`). A DNS name such as
   `demo.<domain>` is easier for the reviewer than an IP.
4. Note the verification code from the first start (it stays the same as long
   as `serveur/cert.pem` is kept) and put the address, port, code 246 810 and
   the verification code in the store's « App access » / « Sign-in
   information » fields.
5. From time to time, `-demo -appareils` and `-demo -revoquer` to clear the
   reviewers' devices, or delete the folder to start over.
