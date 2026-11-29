// Jasette — the Reddit bridge (Reddit's chat).
//
// Sibling of the WhatsApp, Signal, Telegram, Bluesky and Discord bridges: a
// windowless program that the UI launches and talks to in JSON,
// one line per message:
//   - standard input: the UI's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error. Never a cookie or a token.
//
// Reddit's chat is a Matrix server (https://matrix.redditspace.com,
// IDs « @t2_xxx:reddit.com », no end-to-end encryption).
// The old private messages have been merged into it since August 2025. The bridge
// is an ordinary Matrix client (mautrix-go): /sync for live events, /messages
// for history, /media for images. Only the login is Reddit-specific
// (jeton.go): the reddit.com cookies, taken from the login window where
// the user signed in themselves, yield a chat token (a JWT of about
// 24 h), renewed one hour before it expires.
//
// Caution: Reddit offers no official chat API. The bridge presents itself
// as the browser (User-Agent), spaces out its requests, loads only one
// history page when a room is opened, marks read and sends only at the
// user's request, and never announces « écrit… » (typing).
//
// Events and commands are those of the other bridges. Reddit-specific:
//
//   - login: {"cmd":"login","cookies":{"reddit_session":"…",
//     "csrf_token":"…","token_v2":"…",…}} → paired, account, state ready;
//     or error (where: login) and state unpaired.
//   - ids: the Matrix room's (« !abc:reddit.com »); a message:
//     its Matrix event id (« $… »).
//   - community rooms (subreddit chats) are large spaces in the
//     Groups tab (PROTOCOLE.md §5.13): large, kind « subreddit »,
//     parent « sr:<name> », parent_name « r/<name> ».
//   - message requests (invitations): request:true in the list;
//     {"cmd":"accept","conv":…} accepts them, {"cmd":"ignore","conv":…}
//     declines them (we leave the room).
//   - images only (JPEG, PNG, GIF, WebP; 20 MB, 100 MB for a GIF);
//     no editing; reactions from Reddit's palette only.
//   - no archives at Reddit: Jasette keeps them itself (marks).
//
// No command marks a message as read, except « read ».
//
// All state is kept in <data>/reddit/ (folder 700, files 600):
//   - session.json: the reddit.com cookies, the chat token, its
//     expiry, the Matrix ID and the /sync resume token.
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

	// A message request (invitation not yet accepted).
	Request bool `json:"request,omitempty"`

	// Community room (PROTOCOLE.md, §5.13): a large space in the Groups tab.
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
	// A known service message ("deleted"…): the client shows its
	// text in its own language (PROTOCOLE.md §5.14).
	System string `json:"system,omitempty"`
	Media  string `json:"media,omitempty"`
	FromMe bool   `json:"from_me"`
	Sender string `json:"sender"`
	Time   int64  `json:"time"` // milliseconds
	Status string `json:"status"`
	Kind   string `json:"kind"` // "reddit" or "admin"
	TmpID  string `json:"tmp_id,omitempty"`

	Attachments []Attachment `json:"attachments,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`

	// The quoted message; the quoted text is also at the head of "text".
	ReplyTo   string `json:"reply_to,omitempty"`
	ReplyText string `json:"reply_text,omitempty"`

	// The message mentions me, or replies to one of mine (§5.13).
	MentionsMe bool `json:"mentions_me,omitempty"`
	ReplyToMe  bool `json:"reply_to_me,omitempty"`

	// The author's Matrix id (groups and rooms): their photo arrives via
	// « sender_avatar ».
	SenderID string `json:"sender_id,omitempty"`

	// The root of the m.thread it is in (to reply there); not sent.
	racine string
}

type Attachment struct {
	MediaID string `json:"media_id"`      // the image's mxc:// URL
	Key     []byte `json:"key,omitempty"` // unused, never null (Reddit doesn't encrypt)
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
	Actor  string `json:"actor"` // the person's Matrix id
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

// The service this bridge serves: always Reddit.
func serviceName() string { return "reddit" }

// Everything specific to the service: <data>/reddit (700).
func rdDir() string {
	d := filepath.Join(dataDir(), serviceName())
	_ = os.MkdirAll(d, 0o700)
	_ = os.Chmod(d, 0o700)
	return d
}

// Downloaded photos and avatars: JASETTE_MEDIA, otherwise <data>/media.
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
	}
	if exts, _ := mimepkg.ExtensionsByType(mime); len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}

// File name derived from an identifier. Prefixed « rd: » so it never
// collides with the other bridges' files (same media folder).
func hashName(id string) string {
	h := sha256.Sum256([]byte("rd:" + id))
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
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "reddit").Logger()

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
		switch cmd.Cmd {
		case "login":
			go p.login(cmd.Cookies)
		case "pair", "pair_phone", "google", "login_code", "login_password", "api":
			emitErr(cmd.Cmd, fmt.Errorf("Reddit se connecte par la fenêtre de reddit.com (« login » avec ses cookies)"))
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
		case "accept":
			go p.acceptRequest(cmd)
		case "ignore":
			go p.ignoreRequest(cmd)
		case "search":
			go p.search(strings.TrimSpace(cmd.Text))
		case "search_messages":
			go p.searchMessages(cmd.Text, int(cmd.Limit))
		case "new":
			go p.newChat(cmd)
		case "create_group":
			emitErr(cmd.Cmd, fmt.Errorf("Reddit : créez le groupe dans Reddit, il apparaîtra ici"))
		case "edit":
			emitErr("edit", fmt.Errorf("Reddit ne permet pas de modifier un message"))
		case "typing":
			// Jasette never announces « écrit… » (typing) on our behalf (caution).
		case "presence":
			// Reddit publishes no presence: nothing to track.
		case "note_set", "note_clear":
			emit("note_result", map[string]any{"op": cmd.Cmd, "ok": false, "error": "Reddit n'a pas de note ni de statut"})
		case "archive", "delete":
			emitErr(cmd.Cmd, fmt.Errorf("Reddit : pas d'archives ni de suppression de conversation (celles de Jasette s'en chargent)"))
		case "history_pin":
			// Specific to Messenger's encrypted threads: nothing to do here.
		case "unpair", "logout":
			go p.unpair()
		default:
			emitErr("cmd", fmt.Errorf("commande inconnue : %q", cmd.Cmd))
		}
	}
	// "quit" or the UI is gone: we shut down cleanly.
	p.shutdown()
}

func firstOf(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
