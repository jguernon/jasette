// Jasette — the TikTok bridge (direct messages only). EXPERIMENTAL.
//
// Sibling of the X, Reddit and LinkedIn bridges: a windowless program that
// the interface launches and talks to in JSON, one line per message:
//   - standard input: the interface's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error. Never any cookie, token or message.
//
// TikTok has no official API for personal messages. This bridge makes the
// requests of the website's own messaging (tiktok.com/messages), with the
// cookies of the login window where the user signed in themselves. What is
// known of that protocol comes from open-source projects, all MIT (proto.go).
// Nothing is signed or forged and no captcha is worked around: if TikTok
// refuses a request, the bridge reports it.
//
// Caution: TikTok watches for automation. The bridge presents itself as the
// login window's browser (its User-Agent), spaces out its requests, loads one
// page of history at a time (20 messages, on demand), never sends « écrit… »
// (typing), and only marks read, sends or reacts at the user's request.
// JASETTE_TIKTOK_LECTURE_SEULE=1 forbids even those three.
//
// Events and commands are those of the other bridges. Specific to TikTok:
//
//   - login: {"cmd":"login","cookies":{"sessionid":"…",…,
//     "jasette_user_agent":"…","jasette_wid":"…"}} → paired, account, state
//     ready; or error (where: login) and state unpaired.
//   - ids: a one-on-one conversation « 0:1:<a>:<b> », a group: a number;
//     a message: its number at TikTok.
//   - live: the website's socket; while it is down (or without the « web id »
//     jasette_wid), the list is reread from time to time.
//   - files: PNG or JPEG photos are sent; photos, videos and stickers are
//     received. Shared TikToks show as a title and a link.
//   - search: the known conversations, then the accounts I follow; « new » on
//     one of them opens « nouveau:<person id> », created at TikTok by its
//     first message only (nouveau.go).
//   - no archiving, deletion, group creation or editing: clearly refused.
//     Message requests stay in TikTok.
//
// All state is kept in <data>/tiktok/ (folder 700, files 600):
//   - session.json: tiktok.com's cookies, the account identity and what the
//     login window says about itself;
//   - convs.json  : the known conversations and people.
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
	Kind   string `json:"kind"` // "tiktok" or "admin"
	TmpID  string `json:"tmp_id,omitempty"`

	Attachments []Attachment `json:"attachments,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`

	// The quoted message; the quoted text is also at the head of "text".
	ReplyTo   string `json:"reply_to,omitempty"`
	ReplyText string `json:"reply_text,omitempty"`

	// Groups: who read this message (received from the live feed).
	ReadBy []string `json:"read_by,omitempty"`

	// The author's TikTok id (groups): their photo arrives via « sender_avatar ».
	SenderID string `json:"sender_id,omitempty"`

	// The raw text and the index at TikTok (µs), for replying (not sent).
	corps string
	rang  uint64
}

type Attachment struct {
	MediaID string `json:"media_id"` // « <message>#<rank> »
	// What's needed to find the file again (address, thumbnail, message): JSON,
	// base64-encoded in the frame. Never null (the desktop stopped reading the
	// Reddit thread when it was).
	Key  []byte `json:"key"`
	Mime string `json:"mime"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	W    int64  `json:"w"`
	H    int64  `json:"h"`
}

type Reaction struct {
	Emoji  string `json:"emoji"`
	Sender string `json:"sender"`
	FromMe bool   `json:"from_me"`
	Actor  string `json:"actor"` // the person's TikTok id ("": unknown)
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
	Key     []byte            `json:"key"`
	Path    string            `json:"path"`
	Mime    string            `json:"mime"`
	Folder  string            `json:"folder"`
	Full    bool              `json:"full"`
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

// The service served by this bridge: always TikTok.
func serviceName() string { return "tiktok" }

// Everything specific to the service: <data>/tiktok (700).
func ttDir() string {
	d := filepath.Join(dataDir(), serviceName())
	_ = os.MkdirAll(d, 0o700)
	_ = os.Chmod(d, 0o700)
	return d
}

// Downloaded photos and attachments: JASETTE_MEDIA, otherwise <data>/media.
func mediaDir() string {
	if d := os.Getenv("JASETTE_MEDIA"); d != "" {
		return d
	}
	return filepath.Join(dataDir(), "media")
}

func extension(mime string, data []byte) string {
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
	}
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
		if strings.HasPrefix(mime, "audio/") {
			return ".m4a"
		}
		return ".mp4"
	case strings.Contains(mime, "pdf"):
		return ".pdf"
	}
	if exts, _ := mimepkg.ExtensionsByType(mime); len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}

// File name derived from an identifier. Prefixed « tt: » so as never to
// collide with the other bridges' files (same media folder).
func hashName(id string) string {
	h := sha256.Sum256([]byte("tt:" + id))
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

// lectureSeule: JASETTE_TIKTOK_LECTURE_SEULE=1 forbids everything that
// writes at TikTok (send, reaction, read). For a first trial on a
// real account.
func lectureSeule() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("JASETTE_TIKTOK_LECTURE_SEULE")))
	return v != "" && v != "0" && v != "non" && v != "false"
}

func main() {
	zerolog.TimeFieldFormat = time.RFC3339
	level := zerolog.InfoLevel
	if os.Getenv("JASETTE_DEBUG") != "" {
		level = zerolog.DebugLevel
	}
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "tiktok").Logger()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := newPont(ctx)
	emit("hello", map[string]any{"version": 1, "service": serviceName()})
	if p.lectureSeule {
		log.Info().Msg("mode lecture seule : ni envoi, ni réaction, ni « lu »")
	}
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

// dispatch: a command from the interface (each in its own goroutine).
func (p *Pont) dispatch(cmd Cmd) {
	switch cmd.Cmd {
	case "login":
		go p.login(cmd.Cookies)
	case "pair", "pair_phone", "google", "login_code", "login_password", "api":
		emitErr(cmd.Cmd, fmt.Errorf("TikTok se connecte par la fenêtre de tiktok.com (« login » avec ses cookies)"))
	case "conversations":
		go p.listConversations(cmd.Folder == "archive", int(cmd.Count))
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
	case "accept", "ignore":
		emitErr(cmd.Cmd, fmt.Errorf("TikTok : les demandes de message se gèrent dans TikTok"))
	case "search":
		go p.search(strings.TrimSpace(cmd.Text))
	case "search_messages":
		go p.searchMessages(cmd.Text, int(cmd.Limit))
	case "new":
		go p.newChat(cmd)
	case "create_group":
		emitErr(cmd.Cmd, fmt.Errorf("TikTok : créez le groupe dans TikTok, il apparaîtra ici"))
	case "edit":
		emitErr("edit", fmt.Errorf("TikTok : modifiez le message dans TikTok"))
	case "typing":
		// Jasette never announces « écrit… » (typing) on our behalf (caution).
	case "presence":
		// TikTok: nothing to follow.
	case "note_set", "note_clear":
		emit("note_result", map[string]any{"op": cmd.Cmd, "ok": false, "error": "TikTok n'a pas de note ni de statut"})
	case "archive", "delete":
		emitErr(cmd.Cmd, fmt.Errorf("TikTok : pas d'archives ni de suppression ici (celles de Jasette s'en chargent)"))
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
