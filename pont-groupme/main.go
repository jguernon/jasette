// Jasette — the GroupMe bridge (groups and direct messages).
//
// Sibling of the Bluesky, Discord and Reddit bridges: a windowless program
// that the UI launches and talks to in JSON, one line per message:
//   - standard input: the UI's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error. Never the token.
//
// GroupMe has a public API (https://dev.groupme.com/docs/v3) that takes the
// account's access token, the same one web.groupme.com keeps (localStorage
// « access_token », formerly the « token » cookie). The login window
// (connexion/jasette-connexion-groupme.py) captures it once the user has
// signed in themselves; or the user pastes the token shown on
// dev.groupme.com (« Access Token »). Requests: https://api.groupme.com/v3
// (api.go); live events: GroupMe's Faye push service
// (https://push.groupme.com/faye, channel /user/<my id>, faye.go), as the web
// client subscribes to it; images: GroupMe's image service.
//
// Events and commands are those of the other bridges. GroupMe-specific:
//
//   - login: {"cmd":"login","cookies":{"token":"…"}} (login window) or
//     {"cmd":"login","token":"…"} (pasted by hand) → paired, account, state
//     ready; or error (where: login) and state unpaired.
//   - ids: a group's id (digits); a direct conversation: « u<the other
//     person's id> »; so « g:123 » and « g:u456 » in the clients. A message:
//     its GroupMe id.
//   - reactions: GroupMe's « like », shown and sent as ❤️ (other emojis
//     received through the newer « reactions » field are shown too).
//   - replies: GroupMe's « reply » attachment (reply_to).
//   - images only for sending (GroupMe's image service); received videos and
//     images are downloaded on demand.
//   - unread: GroupMe's API gives no read mark for groups: the bridge keeps
//     its own (etat.json), moved only by « read » and by my own messages.
//   - no archives at GroupMe: Jasette keeps them itself (marks).
//
// No command marks a message as read, except « read » (and it only moves
// Jasette's mark: GroupMe is told nothing).
//
// All state is kept in <data>/groupme/ (folder 700, files 600):
//   - session.json: the access token, my id and name;
//   - etat.json: the read mark of each conversation.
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
}

type Message struct {
	ID   string `json:"id"`
	Conv string `json:"conv"`
	Text string `json:"text"`
	// A known service message ("deleted"…): the client shows its
	// text in its own language (PROTOCOLE.md §5.14).
	System string `json:"system,omitempty"`
	Media  string `json:"media,omitempty"`
	FromMe bool   `json:"from_me"`
	Sender string `json:"sender"`
	Time   int64  `json:"time"` // milliseconds
	Status string `json:"status"`
	Kind   string `json:"kind"` // "groupme" or "admin"
	TmpID  string `json:"tmp_id,omitempty"`

	Attachments []Attachment `json:"attachments,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`

	// The quoted message; the quoted text is also at the head of "text".
	ReplyTo   string `json:"reply_to,omitempty"`
	ReplyText string `json:"reply_text,omitempty"`

	MentionsMe bool `json:"mentions_me,omitempty"`
	ReplyToMe  bool `json:"reply_to_me,omitempty"`

	// The author's GroupMe id (groups): their photo arrives via
	// "sender_avatar".
	SenderID string `json:"sender_id,omitempty"`

	// Not sent: the thread of replies it belongs to, and the author's photo.
	baseReply string
	avatar    string
}

type Attachment struct {
	MediaID string `json:"media_id"` // the file's address (i.groupme.com…)
	Key     []byte `json:"key"`      // base64 in the JSON: original and thumbnail (media.go), never null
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
	Actor  string `json:"actor"` // the person's GroupMe id
}

type Cmd struct {
	Cmd      string            `json:"cmd"`
	Conv     string            `json:"conv"`
	Text     string            `json:"text"`
	Count    int64             `json:"count"`
	Limit    int64             `json:"limit"`
	Before   string            `json:"before"`
	BeforeT  int64             `json:"before_time"`
	Msg      string            `json:"msg"`
	TmpID    string            `json:"tmp_id"`
	MediaID  string            `json:"media_id"`
	Path     string            `json:"path"`
	Mime     string            `json:"mime"`
	Key      []byte            `json:"key"`
	Full     bool              `json:"full"`
	Folder   string            `json:"folder"`
	On       bool              `json:"on"`
	ReplyTo  string            `json:"reply_to"`
	ID       string            `json:"id"`
	Emoji    string            `json:"emoji"`
	Number   string            `json:"number"`
	Token    string            `json:"token"`
	Password string            `json:"password"`
	Cookies  map[string]string `json:"cookies"`
	Auto     bool              `json:"auto"`
}

var (
	outMu sync.Mutex
	out   = json.NewEncoder(os.Stdout)
	log   zerolog.Logger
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

// The service this bridge serves: always GroupMe.
func serviceName() string { return "groupme" }

// Everything specific to the service: <data>/groupme (700).
func gmDir() string {
	d := filepath.Join(dataDir(), serviceName())
	_ = os.MkdirAll(d, 0o700)
	_ = os.Chmod(d, 0o700)
	return d
}

// Downloaded files and avatars: JASETTE_MEDIA, otherwise <data>/media.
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
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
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
	}
	if exts, _ := mimepkg.ExtensionsByType(mime); len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}

// File name derived from an id. Prefixed « gm: » so it never collides with
// the other bridges' files (same media folder).
func hashName(id string) string {
	h := sha256.Sum256([]byte("gm:" + id))
	return hex.EncodeToString(h[:12])
}

// Writes a file in full (0600), then renames it: never a half-written file.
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
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "groupme").Logger()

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
		p.commande(cmd)
	}
	// "quit" or the UI is gone: we shut down cleanly.
	p.shutdown()
}

// commande: one command from the UI.
func (p *Pont) commande(cmd Cmd) {
	switch cmd.Cmd {
	case "login":
		go p.login(strings.TrimSpace(firstOf(cmd.Cookies["token"], cmd.Cookies["access_token"], cmd.Token, cmd.Password)))
	case "pair", "pair_phone", "google", "login_code", "login_password", "api":
		emitErr(cmd.Cmd, fmt.Errorf("GroupMe se connecte par la fenêtre de web.groupme.com, ou par jeton (« login »)"))
	case "conversations":
		go p.listConversations(cmd.Folder == "archive")
	case "messages":
		go p.messages(cmd)
	case "send":
		go p.send(cmd)
	case "send_media":
		go p.sendMedia(cmd)
	case "react":
		go p.react(cmd)
	case "read":
		go p.markRead(cmd)
	case "download":
		go p.download(cmd)
	case "search":
		go p.search(strings.TrimSpace(cmd.Text))
	case "search_messages":
		go p.searchMessages(cmd.Text, int(cmd.Limit))
	case "new":
		go p.newChat(cmd)
	case "create_group":
		emitErr(cmd.Cmd, fmt.Errorf("GroupMe : créez le groupe dans GroupMe, il apparaîtra ici"))
	case "edit":
		emitErr("edit", fmt.Errorf("GroupMe ne permet pas de modifier un message"))
	case "retirer":
		go p.retirerMien(cmd)
	case "typing", "presence":
		// Jasette never announces « typing », and GroupMe has no presence.
	case "note_set", "note_clear":
		emit("note_result", map[string]any{"op": cmd.Cmd, "ok": false, "error": "GroupMe n'a pas de note ni de statut"})
	case "archive", "delete":
		emitErr(cmd.Cmd, fmt.Errorf("GroupMe : pas d'archives ni de suppression de conversation (celles de Jasette s'en chargent)"))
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
