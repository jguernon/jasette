// Jasette — the Threads bridge (Meta's Threads app, direct messages only).
//
// Sibling of the Threads, X and Reddit bridges: a windowless program that
// the interface launches and talks to in JSON, one line per message:
//   - standard input: the interface's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error. Never any cookie, token or message text.
//
// Meta's official Threads API has no direct messages. This bridge speaks to
// threads.com like its web page does (threads.com/messages):
//   - login uses threads.com's cookies (sessionid, csrftoken, ds_user_id),
//     taken from the login window where the user signed in themselves;
//   - the list, the history and the actions are the page's persisted GraphQL
//     requests (POST /api/graphql; their numbers are all in requetes.go);
//   - the live feed is the page's « lightspeed » socket (gateway.threads.com),
//     through the dgw and mdCoreSync packages of mautrix-meta, the same ones
//     Instagram's web messages use.
//
// Threads and Instagram stay apart: this bridge has its own cookies and its
// own folder, and never calls Meta's logout (« unpair » only forgets the
// session here), so linking or unlinking one leaves the other alone.
//
// Caution: these requests are private and Meta watches for automation. The
// bridge presents itself as the login window's browser (its User-Agent),
// spaces out its requests (at least one second, plus randomness), never polls
// (the socket brings the news), reads one page of history at a time on
// demand, rests when Threads says « slow down », never sends « écrit… »
// (typing), and only marks read, sends or reacts at the user's request.
// JASETTE_THREADS_LECTURE_SEULE=1 forbids even those.
//
// Events and commands are those of the other bridges. Specific to Threads:
//
//   - login: {"cmd":"login","cookies":{"sessionid":"…","csrftoken":"…",
//     "ds_user_id":"…",…,"jasette_user_agent":"…"}} → paired, account, state
//     ready; or error (where: login) and state unpaired.
//   - ids: a conversation is its thread_fbid, a message its message_id.
//   - the first sync brings the 10 most recent conversations (what the page
//     loads); the others appear when they move, and are then kept.
//   - edit and retirer (unsend) act on my own messages.
//   - send_media: clearly refused (Threads' upload of private attachments is
//     not known); received photos, videos and GIFs work.
//   - search: the known conversations at once, then (second « search » for the
//     same text) the people Threads' account search finds, followed ones
//     first; their id is « nouveau:<account id> ».
//   - new with such an id: Threads says whether we may write to them, then the
//     conversation opens here only; it is created at Threads with its first
//     message: « deleted » for it, then the real one (open).
//   - no group creation, archive or deletion: refused.
//
// All state is kept in <data>/threads/ (folder 700, files 600):
//   - session.json: threads.com's cookies, the account identity and the
//     login window's User-Agent;
//   - convs.json  : the known conversations (never the message history).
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

	// A message request (not accepted yet).
	Request bool `json:"request,omitempty"`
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
	Kind   string `json:"kind"` // "threads" or "admin"
	TmpID  string `json:"tmp_id,omitempty"`

	Attachments []Attachment `json:"attachments,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`

	// Edited by its author (« (modifié) »).
	Edited bool `json:"edited,omitempty"`

	// The quoted message; the quoted text is also at the head of "text".
	ReplyTo   string `json:"reply_to,omitempty"`
	ReplyText string `json:"reply_text,omitempty"`

	// Groups: who read this message (received from the live feed).
	ReadBy []string `json:"read_by,omitempty"`

	// The author's Threads id (groups): their photo arrives via « sender_avatar ».
	SenderID string `json:"sender_id,omitempty"`

	// The raw text, for replies (not sent).
	corps string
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
	Actor  string `json:"actor"` // the person's Threads id ("": unknown)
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

// The service served by this bridge: always Threads.
func serviceName() string { return "threads" }

// Everything specific to the service: <data>/threads (700).
func thDir() string {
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

// File name derived from an identifier. Prefixed « th: » so as never to
// collide with the other bridges' files (same media folder).
func hashName(id string) string {
	h := sha256.Sum256([]byte("th:" + id))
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

// lectureSeule: JASETTE_THREADS_LECTURE_SEULE=1 forbids everything that
// writes at Threads (send, reaction, read). For a first trial on a
// real account.
func lectureSeule() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("JASETTE_THREADS_LECTURE_SEULE")))
	return v != "" && v != "0" && v != "non" && v != "false"
}

func main() {
	zerolog.TimeFieldFormat = time.RFC3339
	level := zerolog.InfoLevel
	if os.Getenv("JASETTE_DEBUG") != "" {
		level = zerolog.DebugLevel
	}
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "threads").Logger()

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
		emitErr(cmd.Cmd, fmt.Errorf("Threads se connecte par la fenêtre de threads.com (« login » avec ses cookies)"))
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
	case "accept":
		go p.acceptRequest(cmd)
	case "ignore":
		go p.ignoreRequest(cmd)
	case "search":
		p.search(strings.TrimSpace(cmd.Text)) // in order: the last text typed wins
	case "search_messages":
		go p.searchMessages(cmd.Text, int(cmd.Limit))
	case "new":
		go p.newChat(cmd)
	case "create_group":
		emitErr(cmd.Cmd, fmt.Errorf("Threads : créez le groupe dans Threads, il apparaîtra ici"))
	case "edit":
		go p.edit(cmd)
	case "retirer":
		go p.retirerMien(cmd)
	case "typing":
		// Jasette never announces « écrit… » (typing) on our behalf (caution).
	case "presence":
		// Threads: nothing to follow.
	case "note_set", "note_clear":
		emit("note_result", map[string]any{"op": cmd.Cmd, "ok": false, "error": "Threads n'a pas de note ni de statut"})
	case "delete":
		p.supprimer(cmd)
	case "archive":
		emitErr(cmd.Cmd, fmt.Errorf("Threads : pas d'archives ni de suppression ici (celles de Jasette s'en chargent)"))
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
