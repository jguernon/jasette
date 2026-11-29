// Jasette — the Slack bridge (direct messages, group DMs and channels of
// one or more workspaces).
//
// Sibling of the Discord, Reddit and LinkedIn bridges: a windowless program
// that the UI launches and talks to in JSON, one line per message:
//   - standard input: the UI's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error. Never a cookie or a token.
//
// Slack is reached like its web client (app.slack.com): the « d » cookie
// of slack.com and, per workspace, the « xoxc-… » token the web client keeps
// in localStorage (localConfig_v2). Both are captured by the login window
// (connexion/jasette-connexion-slack.py), where the user signed in
// themselves. Requests go to the Web API (https://<domain>.slack.com/api/…,
// api.go), live events come from the RTM websocket (rtm.connect, rtm.go),
// one per workspace. Same approach as mautrix-slack, without its library:
// the bridge only needs a dozen methods.
//
// Caution: this is a user session, not a Slack app. The bridge only acts
// on a user action (send, react, mark as read), spaces its requests out
// (350 ms at least between two), loads one history page when a
// conversation is opened, and never announces « typing » or presence.
//
// Events and commands are those of the other bridges. Slack-specific:
//
//   - login: {"cmd":"login","cookies":{"d":"xoxd-…","d-s":"…",
//     "jasette_equipes":"[{\"id\":\"T…\",\"token\":\"xoxc-…\",\"name\":\"…\",
//     \"domain\":\"…\",\"url\":\"https://….slack.com/\"}]",
//     "jasette_user_agent":"Mozilla/5.0 …"}} → paired, account, state ready;
//     or error (where: login) and state unpaired. « jasette_equipes » is
//     not a cookie: the workspaces read from localConfig_v2, as a JSON string
//     (the login window's output is a map of strings).
//   - ids: « <team>:<channel> » (T0123:D0456), so « k:T0123:D0456 » in the
//     clients; a message: its « ts » (1700000000.123456).
//   - channels (public and private) are large spaces in the Groups tab
//     (PROTOCOLE.md §5.13): large, kind « server », parent « <team> »,
//     parent_name the workspace's name (its icon via « avatar »). Direct
//     messages and group DMs stay in the inbox.
//   - threads: a reply in a thread carries reply_to (the thread's root) and
//     the quoted root; « send » with reply_to answers in that thread.
//   - no archives at Slack: Jasette keeps them itself (marks).
//
// No command marks a message as read, except « read » (conversations.mark).
//
// All state is kept in <data>/slack/ (folder 700, files 600):
//   - session.json: the d cookie, the user agent and each workspace's token,
//     user id and name.
//
// Messages are not kept on disk: Slack keeps the history.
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

	// Workspace channel (PROTOCOLE.md, §5.13): large space in the Groups tab.
	Large        bool   `json:"large,omitempty"`
	Kind         string `json:"kind,omitempty"`
	Parent       string `json:"parent,omitempty"`
	ParentName   string `json:"parent_name,omitempty"`
	Section      string `json:"section,omitempty"`
	SectionOrder int    `json:"section_order,omitempty"`
	Order        int    `json:"order,omitempty"`
	Mentions     int    `json:"mentions,omitempty"`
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
	Kind   string `json:"kind"` // "slack" or "admin"
	TmpID  string `json:"tmp_id,omitempty"`

	Attachments []Attachment `json:"attachments,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`

	// The quoted message (a thread's root); the quoted text is also at the
	// head of "text".
	ReplyTo   string `json:"reply_to,omitempty"`
	ReplyText string `json:"reply_text,omitempty"`

	LinkPreview *LinkPreview `json:"link_preview,omitempty"`

	// Edited after sending (pont-irc/SALONS.md §7).
	Edited bool `json:"edited,omitempty"`

	// The message mentions me, or replies in a thread I started (§5.13).
	MentionsMe bool `json:"mentions_me,omitempty"`
	ReplyToMe  bool `json:"reply_to_me,omitempty"`

	// The author's Slack id (group DMs and channels): their photo arrives
	// via "sender_avatar".
	SenderID string `json:"sender_id,omitempty"`

	// The thread's root ts (to answer there); not sent.
	racine string
}

type Attachment struct {
	MediaID string `json:"media_id"` // « <team>:<file id> »
	Key     []byte `json:"key"`      // base64 in the JSON: the file's addresses (media.go), never null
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
	Actor  string `json:"actor"` // the person's Slack id
}

// LinkPreview: a message's "link_preview" field (PROTOCOLE.md, §5.9).
type LinkPreview struct {
	URL         string `json:"url"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Site        string `json:"site,omitempty"`
	ImageURL    string `json:"image_url,omitempty"`
}

type Cmd struct {
	Cmd     string            `json:"cmd"`
	Conv    string            `json:"conv"`
	Text    string            `json:"text"`
	Count   int64             `json:"count"`
	Limit   int64             `json:"limit"`
	Before  string            `json:"before"`
	BeforeT int64             `json:"before_time"`
	Msg     string            `json:"msg"`
	TmpID   string            `json:"tmp_id"`
	MediaID string            `json:"media_id"`
	Path    string            `json:"path"`
	Mime    string            `json:"mime"`
	Key     []byte            `json:"key"`
	Full    bool              `json:"full"`
	Folder  string            `json:"folder"`
	On      bool              `json:"on"`
	ReplyTo string            `json:"reply_to"`
	ID      string            `json:"id"`
	Emoji   string            `json:"emoji"`
	Number  string            `json:"number"`
	Cookies map[string]string `json:"cookies"`
	Auto    bool              `json:"auto"`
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

// The service this bridge serves: always Slack.
func serviceName() string { return "slack" }

// Everything specific to the service: <data>/slack (700).
func skDir() string {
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
	case strings.Contains(mime, "ogg"), strings.Contains(mime, "opus"):
		return ".ogg"
	case strings.Contains(mime, "mpeg") && strings.HasPrefix(mime, "audio/"):
		return ".mp3"
	case strings.Contains(mime, "pdf"):
		return ".pdf"
	}
	if exts, _ := mimepkg.ExtensionsByType(mime); len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}

// File name derived from an id. Prefixed « sk: » so it never collides
// with the other bridges' files (same media folder).
func hashName(id string) string {
	h := sha256.Sum256([]byte("sk:" + id))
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
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "slack").Logger()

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

// commande: one command from the UI (each in its own goroutine when it
// talks to Slack).
func (p *Pont) commande(cmd Cmd) {
	switch cmd.Cmd {
	case "login":
		go p.login(cmd.Cookies)
	case "pair", "pair_phone", "google", "login_code", "login_password", "api":
		emitErr(cmd.Cmd, fmt.Errorf("Slack se connecte par la fenêtre de app.slack.com (« login » avec ses cookies)"))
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
	case "edit":
		go p.edit(cmd)
	case "retirer":
		go p.retirerMien(cmd)
	case "search":
		go p.search(strings.TrimSpace(cmd.Text))
	case "search_messages":
		go p.searchMessages(cmd.Text, int(cmd.Limit))
	case "new":
		go p.newChat(cmd)
	case "create_group":
		emitErr(cmd.Cmd, fmt.Errorf("Slack : créez la conversation dans Slack, elle apparaîtra ici"))
	case "typing":
		// Jasette never announces « typing » on our behalf (caution).
	case "presence":
		// Slack presence is not tracked (optional, and a subscription per
		// person): nothing to do.
	case "note_set", "note_clear":
		emit("note_result", map[string]any{"op": cmd.Cmd, "ok": false, "error": "Slack : le statut n'est pas encore pris en charge"})
	case "archive", "delete":
		emitErr(cmd.Cmd, fmt.Errorf("Slack : pas d'archives ni de suppression de conversation (celles de Jasette s'en chargent)"))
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
