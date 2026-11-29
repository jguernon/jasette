// Jasette — the IRC bridge (networks, channels and private messages).
//
// Sibling of the Discord, Telegram and Bluesky bridges: a windowless program
// that the UI launches and talks to in JSON, one line per message:
//   - standard input: the UI's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error. Never a password.
//
// IRC has no account in the usual sense: the "account" is a list of
// networks (Libera.Chat, OFTC, or any host), each with its nickname, an
// alternate nickname and optionally SASL PLAIN (the NickServ account). The
// bridge speaks IRC itself through ergochat/irc-go (ircevent): TLS, IRCv3
// capabilities when the server offers them (server-time, message-tags,
// echo-message, batch, labeled-response, draft/chathistory,
// draft/message-redaction, draft/read-marker), CTCP VERSION/PING/TIME
// answered by the library, ACTION shown as « * nick fait… ».
//
// Events and commands are those of the other bridges: the UI uses the same
// code for all. Specific to IRC:
//
//   - login / adding a network:
//     {"cmd":"login","reseau":{"id":"libera","preset":"libera","nick":"jo",
//     "alt_nick":"jo_","sasl_user":"jo","sasl_password":"…"}}
//     or, for any server: {"reseau":{"id":"maison","name":"Maison",
//     "host":"irc.example.org","port":6697,"tls":true,"nick":"jo",
//     "server_password":"…"}}. "ajouter_reseau" is the same command.
//     The first network that connects: paired, account, state ready.
//     Failure (refused, SASL refused, unreachable): error (where: login),
//     and the network is not kept if it was new.
//     Presets: "libera" (irc.libera.chat:6697, TLS) and "oftc"
//     (irc.oftc.net:6697, TLS).
//   - {"cmd":"reseaux"} → {"ev":"reseaux","items":[{"id","name","host",
//     "port","tls","nick","current_nick","alt_nick","sasl","state",
//     "error"}],"presets":[…]} (never a password); also sent on every
//     change of a network's state ("connexion", "connecte", "deconnecte",
//     "erreur").
//   - {"cmd":"retirer_reseau","id":"oftc"}: QUIT, the network and its
//     conversations are forgotten (deleted events). The last one:
//     state unpaired.
//   - ids: a channel "<network>/<#channel>" (lowercase per the network's
//     CASEMAPPING), a private conversation "<network>/<nick>" (likewise).
//     Channels are large spaces (PROTOCOLE.md §5.13): kind "irc_channel",
//     parent "n:<network>", parent_name the network's name. A message: its
//     IRCv3 msgid when the server gives one, otherwise a local id.
//   - channel directory, join and leave: chercher_salons, rejoindre_salon,
//     quitter_salon, serveurs_salons (pont-irc/SALONS.md). Joined channels
//     are rejoined automatically at each connection.
//   - {"cmd":"membres","conv":"libera/#go"} → {"ev":"membres","conv",
//     "items":["nick",…]} (the channel's members, from NAMES/JOIN/PART).
//   - new: {"cmd":"new","number":"<network>/<nick>"} (or just "<nick>"
//     on the first connected network) opens a private conversation;
//     "<network>/#channel" joins that channel.
//   - history: draft/chathistory when the server has it; otherwise only
//     what the bridge has seen, kept in a bounded local log.
//   - no files (send_media, download: error), no edits (edit: error);
//     retirer sends REDACT when the server offers
//     draft/message-redaction; react sends a +draft/react TAGMSG when the
//     server accepts message tags.
//   - read: local, plus MARKREAD when the server offers draft/read-marker.
//     Only on this command.
//   - mentions: my nickname as a word in a channel message → mentions_me,
//     and the channel's "mentions" counter until "read".
//
// All state is kept in <data>/irc/ (folder 700, files 600):
//   - reseaux.json: the networks, their nicknames, their passwords (SASL,
//     server: IRC has no tokens) and the joined channels with their keys;
//   - journal/<hash>.jsonl: the last messages of each conversation (2000 at
//     most), so that history survives a restart.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

// ---- What goes out to the UI (same formats as the other bridges) ----

type Conversation struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Preview  string   `json:"preview"`
	FromMe   bool     `json:"from_me"`
	Time     int64    `json:"time"` // milliseconds
	Unread   bool     `json:"unread"`
	Group    bool     `json:"group"`
	RCS      bool     `json:"rcs"`
	Color    string   `json:"color"`
	Members  []string `json:"members"`
	ReadOnly bool     `json:"read_only"`
	Archived bool     `json:"archived"`
	E2EE     bool     `json:"e2ee"`

	// Channel (PROTOCOLE.md §5.13): a large space in the Groups tab.
	Large      bool   `json:"large,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Parent     string `json:"parent,omitempty"`
	ParentName string `json:"parent_name,omitempty"`
	Mentions   int    `json:"mentions,omitempty"`
	// The channel's topic (shown under its name; optional for clients).
	Topic string `json:"topic,omitempty"`
}

type Message struct {
	ID   string `json:"id"`
	Conv string `json:"conv"`
	Text string `json:"text"`
	// A known service message ("deleted"…): the client shows its text in
	// its own language (PROTOCOLE.md §5.14).
	System string `json:"system,omitempty"`
	FromMe bool   `json:"from_me"`
	Sender string `json:"sender"`
	Time   int64  `json:"time"` // milliseconds
	Status string `json:"status"`
	Kind   string `json:"kind"` // "irc", "notice", "action" or "admin"
	TmpID  string `json:"tmp_id,omitempty"`

	Reactions []Reaction `json:"reactions,omitempty"`

	// The quoted message (IRCv3 +draft/reply), when known.
	ReplyTo   string `json:"reply_to,omitempty"`
	ReplyText string `json:"reply_text,omitempty"`

	MentionsMe bool `json:"mentions_me,omitempty"`
	ReplyToMe  bool `json:"reply_to_me,omitempty"`

	// The author's nickname (channels).
	SenderID string `json:"sender_id,omitempty"`
}

type Reaction struct {
	Emoji  string `json:"emoji"`
	Sender string `json:"sender"`
	FromMe bool   `json:"from_me"`
	Actor  string `json:"actor"` // the nickname
}

type Cmd struct {
	Cmd     string `json:"cmd"`
	Conv    string `json:"conv"`
	Text    string `json:"text"`
	Count   int64  `json:"count"`
	Limit   int64  `json:"limit"`
	Before  string `json:"before"`
	TmpID   string `json:"tmp_id"`
	MediaID string `json:"media_id"`
	Number  string `json:"number"`
	Folder  string `json:"folder"`
	ReplyTo string `json:"reply_to"`
	ID      string `json:"id"`
	Emoji   string `json:"emoji"`
	Source  string `json:"source"`
	Req     string `json:"req"`

	// Networks (login, ajouter_reseau, retirer_reseau).
	Reseau *reseauConf `json:"reseau"`

	// Channel directory (SALONS.md).
	Name     string `json:"name"`
	Server   string `json:"server"`
	Cursor   string `json:"cursor"`
	Password string `json:"password"`
}

var (
	outMu sync.Mutex
	out   = json.NewEncoder(os.Stdout)
	log   zerolog.Logger
	// Tests capture the events here instead of standard output.
	emitHook func(map[string]any)
)

func emit(ev string, fields map[string]any) {
	if fields == nil {
		fields = map[string]any{}
	}
	fields["ev"] = ev
	if h := emitHook; h != nil {
		h(fields)
		return
	}
	outMu.Lock()
	defer outMu.Unlock()
	_ = out.Encode(fields)
}

func emitErr(where string, err error) {
	emit("error", map[string]any{"where": where, "text": err.Error()})
}

func emitState(state string) {
	emit("state", map[string]any{"state": state})
}

// ---- Folders ----

func dataDir() string {
	if d := os.Getenv("JASETTE_DATA"); d != "" {
		return d
	}
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "jasette")
}

// The service this bridge serves: always IRC.
func serviceName() string { return "irc" }

// Everything specific to the service: <data>/irc (700).
func ircDir() string {
	d := filepath.Join(dataDir(), serviceName())
	_ = os.MkdirAll(d, 0o700)
	_ = os.Chmod(d, 0o700)
	return d
}

// File name derived from an id. Prefixed "irc:" so it never collides with
// other bridges' files.
func hashName(id string) string {
	h := sha256.Sum256([]byte("irc:" + id))
	return hex.EncodeToString(h[:12])
}

// Writes a whole file (0600), then renames it: never a half-written file.
func writeWhole(path string, data []byte) error {
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Chmod(tmp, 0o600)
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

func main() {
	zerolog.TimeFieldFormat = time.RFC3339
	level := zerolog.InfoLevel
	if os.Getenv("JASETTE_DEBUG") != "" {
		level = zerolog.DebugLevel
	}
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "irc").Logger()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := newPont(ctx)
	emit("hello", map[string]any{"version": 1, "service": serviceName()})
	go p.start()

	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	for in.Scan() {
		var cmd Cmd
		if err := json.Unmarshal(in.Bytes(), &cmd); err != nil {
			emitErr("cmd", fmt.Errorf("commande illisible : %w", err))
			continue
		}
		if cmd.Cmd == "quit" {
			break
		}
		p.dispatch(cmd)
	}
	// "quit" or the UI is gone: we shut down cleanly.
	p.shutdown()
}

// dispatch: one command from the UI. Separate from main for the tests.
func (p *Pont) dispatch(cmd Cmd) {
	switch cmd.Cmd {
	case "login", "ajouter_reseau":
		go p.ajouterReseau(cmd)
	case "retirer_reseau":
		go p.retirerReseau(firstOf(cmd.ID, cmd.Server))
	case "reseaux":
		p.emitReseaux()
	case "pair", "pair_phone", "google", "login_code", "login_password", "api":
		emitErr(cmd.Cmd, fmt.Errorf("IRC se connecte par réseau (« login » avec un réseau, un pseudo et, au besoin, un mot de passe SASL)"))
	case "conversations":
		go p.listConversations(cmd.Folder == "archive")
	case "messages":
		go p.messages(cmd)
	case "send":
		go p.send(cmd)
	case "send_media":
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": cmd.TmpID, "ok": false})
		emitErr("send_media", fmt.Errorf("IRC ne transporte pas de fichiers"))
	case "download":
		emit("media", map[string]any{"media_id": cmd.MediaID, "error": "IRC ne transporte pas de fichiers"})
	case "react":
		go p.react(cmd)
	case "read":
		go p.markRead(cmd)
	case "edit":
		emit("error", map[string]any{"where": "edit", "conv": cmd.Conv, "id": cmd.ID, "text": "IRC ne permet pas de modifier un message envoyé"})
	case "retirer":
		go p.retirer(cmd)
	case "new":
		go p.newChat(cmd)
	case "search":
		go p.search(strings.TrimSpace(cmd.Text))
	case "search_messages":
		go p.searchMessages(cmd.Text, int(cmd.Limit))
	case "membres":
		p.membres(cmd.Conv)
	case "serveurs_salons":
		p.serveursSalons(cmd.Req)
	case "chercher_salons":
		go p.chercherSalons(cmd)
	case "rejoindre_salon":
		go p.rejoindreSalon(cmd)
	case "quitter_salon":
		go p.quitterSalon(cmd)
	case "delete":
		go p.supprimerConv(cmd.Conv)
	case "create_group":
		emitErr(cmd.Cmd, fmt.Errorf("IRC : créez un salon (« rejoindre_salon » avec un nom nouveau) plutôt qu'un groupe"))
	case "archive":
		emitErr(cmd.Cmd, fmt.Errorf("IRC : pas d'archives (celles de Jasette s'en chargent)"))
	case "typing", "presence", "history_pin", "stories":
		// Jasette never announces « écrit… » on IRC; no presence to track.
	case "note_set", "note_clear":
		emit("note_result", map[string]any{"op": cmd.Cmd, "ok": false, "error": "IRC n'a pas de note ni de statut", "req": cmd.Req})
	case "unpair", "logout":
		go p.unpair()
	default:
		emitErr("cmd", fmt.Errorf("commande inconnue : %q", cmd.Cmd))
	}
}

func firstOf(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
