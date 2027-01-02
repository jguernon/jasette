// Jasette — the XMPP bridge (Jabber: one-to-one chats and group chats).
//
// Sibling of the WhatsApp, Signal, Telegram, Bluesky and Discord bridges: a
// windowless program that the UI launches and talks to in JSON, one line
// per message:
//   - standard input: the UI's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error. Never a password.
//
// XMPP is an open standard: the bridge is an ordinary client of the user's
// own server. The connection (SRV lookup, direct TLS or StartTLS, SASL
// SCRAM-SHA-256/SCRAM-SHA-1, with channel binding "-PLUS" when offered,
// resource binding) comes from mellium.im/xmpp; the stanzas themselves
// (roster, MUC, MAM, carbons, bookmarks, HTTP upload, corrections,
// retractions, reactions, replies) are written and read by this bridge
// (stanzas.go), so they can be tested without a server.
//
// Events and commands are those of the other bridges: the UI uses the same
// code for all. XMPP-specific:
//
//   - login: {"cmd":"login","jid":"jo@example.org","password":"…",
//     "server":"host:port"} ("number" is accepted for "jid"; "server" is
//     optional, otherwise DNS SRV, then the domain on 5222/5223).
//     → paired, account, state ready; or error (where: login) and state
//     unpaired. XMPP has no session token: the password is kept in
//     <data>/xmpp/session.json (0600), like any desktop XMPP client.
//   - ids: a one-to-one chat is the contact's bare JID ("ami@example.org");
//     a group chat (MUC, XEP-0045) is the room's bare JID
//     ("go@conference.example.org"), large, kind "muc", parent
//     "muc:<MUC service domain>" (PROTOCOLE.md §5.13); a private message
//     from a room occupant is its full JID ("go@conference…/nick").
//     A message: its id attribute (one-to-one) or the room's stanza-id
//     (XEP-0359, group chats).
//   - contacts: {"cmd":"contacts"} → {"ev":"contacts","items":[{"id":jid,
//     "name":…,"path":""}]} (the roster); search looks in the roster and
//     known conversations.
//   - channel directory (pont-irc/SALONS.md): serveurs_salons,
//     chercher_salons, rejoindre_salon, quitter_salon. Joined rooms are
//     kept as bookmarks (XEP-0402, or XEP-0048 private storage on older
//     servers) with autojoin, and rejoined at each connection.
//   - history: MAM (XEP-0313), one page per "messages" command; carbons
//     (XEP-0280) so messages sent from other devices show up.
//   - edit (XEP-0308), retirer (XEP-0424), react (XEP-0444, one reaction at
//     a time), reply_to (XEP-0461), send_media (XEP-0363 HTTP upload, the
//     link in the body and in jabber:x:oob).
//   - read: the only command that sends a read marker (XEP-0333
//     "displayed", and a XEP-0184 receipt when the message asked for one),
//     one-to-one chats only.
//   - typing: XEP-0085 "composing"/"paused", one-to-one chats only, only
//     when the UI sends the command (the user is typing).
//   - OMEMO is not supported yet (no mature Go implementation): an
//     encrypted message shows « 🔒 message chiffré (OMEMO non pris en
//     charge) » with system "omemo_unsupported"; aesgcm:// files cannot be
//     downloaded.
//   - no archives, no deletion, no notes, no group creation.
//
// All state is kept in <data>/xmpp/ (folder 700, files 600):
//   - session.json: JID, password, resource, optional server address;
//   - etat.json   : the known conversations (names, previews, unread and
//     mention counts, rooms joined with their nick and password).
//
// Messages are not kept on disk: the server's archive (MAM) keeps them.
package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	mimepkg "mime"
	"net/http"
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

	// Group chat (PROTOCOLE.md §5.13, pont-irc/SALONS.md): a large space in
	// the Groups tab.
	Large      bool   `json:"large,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Parent     string `json:"parent,omitempty"`
	ParentName string `json:"parent_name,omitempty"`
	Mentions   int    `json:"mentions,omitempty"`
}

type Message struct {
	ID   string `json:"id"`
	Conv string `json:"conv"`
	Text string `json:"text"`
	// A known service message ("deleted", "omemo_unsupported"): the client
	// shows its text in its own language (PROTOCOLE.md §5.14).
	System string `json:"system,omitempty"`
	FromMe bool   `json:"from_me"`
	Sender string `json:"sender"`
	Time   int64  `json:"time"` // milliseconds
	Status string `json:"status"`
	Kind   string `json:"kind"` // "xmpp"
	TmpID  string `json:"tmp_id,omitempty"`
	Edited bool   `json:"edited,omitempty"`

	Attachments []Attachment `json:"attachments,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`

	ReplyTo   string `json:"reply_to,omitempty"`
	ReplyText string `json:"reply_text,omitempty"`

	MentionsMe bool `json:"mentions_me,omitempty"`
	ReplyToMe  bool `json:"reply_to_me,omitempty"`

	// The author: occupant nick in a room.
	SenderID string `json:"sender_id,omitempty"`

	// Not sent: the stanza's id attribute (corrections, one-to-one
	// references), the archive id (MAM paging), the author's full address,
	// and the read markers the sender asked for.
	idOrigine     string
	idArchive     string
	auteur        string
	marquable     bool
	accuseDemande bool
}

type Attachment struct {
	MediaID string `json:"media_id"` // the file's https address
	Key     []byte `json:"key"`      // unused, never null
	Mime    string `json:"mime"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	W       int64  `json:"w"`
	H       int64  `json:"h"`
}

type Reaction struct {
	Emoji  string `json:"emoji"`
	Sender string `json:"sender"`
	FromMe bool   `json:"from_me"`
	Actor  string `json:"actor"` // bare JID, or occupant nick in a room
}

type Cmd struct {
	CallCommand
	Cmd      string   `json:"cmd"`
	Conv     string   `json:"conv"`
	Text     string   `json:"text"`
	Count    int64    `json:"count"`
	Limit    int64    `json:"limit"`
	Before   string   `json:"before"`
	TmpID    string   `json:"tmp_id"`
	MediaID  string   `json:"media_id"`
	Path     string   `json:"path"`
	Mime     string   `json:"mime"`
	Folder   string   `json:"folder"`
	Key      []byte   `json:"key"`
	Full     bool     `json:"full"`
	On       bool     `json:"on"`
	ReplyTo  string   `json:"reply_to"`
	ID       string   `json:"id"`
	Emoji    string   `json:"emoji"`
	Number   string   `json:"number"`
	JID      string   `json:"jid"`
	Password string   `json:"password"`
	Server   string   `json:"server"`
	Name     string   `json:"name"`
	Members  []string `json:"members"`
	Cursor   string   `json:"cursor"`
	Req      string   `json:"req"`
	Source   string   `json:"source"`
}

var (
	outMu sync.Mutex
	out                  = json.NewEncoder(os.Stdout)
	log   zerolog.Logger = zerolog.Nop()
)

func emit(ev string, fields map[string]any) {
	if fields == nil {
		fields = map[string]any{}
	}
	fields["ev"] = ev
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

// The service this bridge serves: always XMPP.
func serviceName() string { return "xmpp" }

// Everything specific to the service: <data>/xmpp (700).
func xmDir() string {
	d := filepath.Join(dataDir(), serviceName())
	_ = os.MkdirAll(d, 0o700)
	_ = os.Chmod(d, 0o700)
	return d
}

// Downloaded files: JASETTE_MEDIA, otherwise <data>/media.
func mediaDir() string {
	if d := os.Getenv("JASETTE_MEDIA"); d != "" {
		return d
	}
	return filepath.Join(dataDir(), "media")
}

func extension(mime string, data []byte) string {
	if mime == "" || mime == "application/octet-stream" {
		mime = http.DetectContentType(data)
	}
	switch {
	case strings.Contains(mime, "jpeg"):
		return ".jpg"
	case strings.Contains(mime, "png"):
		return ".png"
	case strings.Contains(mime, "gif"):
		return ".gif"
	case strings.Contains(mime, "webp"):
		return ".webp"
	case strings.Contains(mime, "mp4"):
		return ".mp4"
	case strings.Contains(mime, "ogg"), strings.Contains(mime, "opus"):
		return ".ogg"
	case strings.Contains(mime, "pdf"):
		return ".pdf"
	}
	if exts, _ := mimepkg.ExtensionsByType(mime); len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}

// File name derived from an id. Prefixed "xm:" so it never collides with
// other bridges' files (same media folder).
func hashName(id string) string {
	h := sha256.Sum256([]byte("xm:" + id))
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
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "xmpp").Logger()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Several accounts (comptes.go): this one's commands and events.
	entree, sortie := mcDemarrer(serviceName(), dataDir(), mediaDir())
	out = json.NewEncoder(sortie)
	p := newPont(ctx)
	emit("hello", map[string]any{"version": 1, "service": serviceName()})
	go p.start()

	in := bufio.NewScanner(entree)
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
		p.commande(cmd)
	}
	// "quit" or the UI is gone: we shut down cleanly.
	p.shutdown()
}

// commande dispatches one command (separate from main for the tests).
func (p *Pont) commande(cmd Cmd) {
	switch cmd.Cmd {
	case "login":
		go p.login(strings.TrimSpace(firstOf(cmd.JID, cmd.Number)), cmd.Password, strings.TrimSpace(cmd.Server))
	case "pair", "pair_phone", "google", "login_code", "login_password", "api":
		emitErr(cmd.Cmd, fmt.Errorf("XMPP se connecte avec l'adresse (JID) et le mot de passe (« login »)"))
	case "conversations":
		go p.listConversations(cmd.Folder == "archive")
	case "messages":
		go p.messages(cmd)
	case "call":
		p.callCommand(cmd)
	case "send":
		go p.send(cmd)
	case "send_media":
		go p.sendMedia(cmd)
	case "react":
		go p.react(cmd)
	case "edit":
		go p.edit(cmd)
	case "retirer":
		go p.retirer(cmd)
	case "read":
		go p.markRead(cmd)
	case "download":
		go p.download(cmd)
	case "new":
		go p.newChat(cmd)
	case "contacts":
		go p.listContacts()
	case "search":
		go p.search(strings.TrimSpace(cmd.Text))
	case "search_messages":
		go p.searchMessages(cmd.Text, int(cmd.Limit))
	case "typing":
		go p.sendTyping(cmd)
	case "serveurs_salons":
		go p.serveursSalons(cmd.Req)
	case "chercher_salons":
		go p.chercherSalons(cmd)
	case "rejoindre_salon":
		go p.rejoindreSalon(cmd)
	case "quitter_salon":
		go p.quitterSalon(cmd)
	case "presence":
		// Jasette stays "available" while connected: nothing to change.
	case "create_group":
		emitErr(cmd.Cmd, fmt.Errorf("XMPP : créez le salon dans un client XMPP, puis rejoignez-le ici (« Découvrir »)"))
	case "note_set", "note_clear":
		emit("note_result", map[string]any{"op": cmd.Cmd, "ok": false, "error": "XMPP n'a pas de note ni de statut dans Jasette", "req": cmd.Req})
	case "archive", "delete":
		emitErr(cmd.Cmd, fmt.Errorf("XMPP : pas d'archives ni de suppression de conversation (celles de Jasette s'en chargent)"))
	case "history_pin":
		// Specific to Messenger's encrypted threads: nothing to do here.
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
