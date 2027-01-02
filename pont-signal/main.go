// Jasette — the Signal bridge.
//
// Sibling of the Messenger (../pont-meta) and Instagram (../pont-ig) bridges: a
// windowless program that the UI launches and talks to in JSON,
// one line per message:
//   - standard input: the UI's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error.
//
// This bridge uses signalmeow, mautrix-signal's library: Jasette
// becomes a "linked device" of the Signal account (like Signal Desktop). The
// « pair » command gives a QR code (sgnl://linkdevice?...) to scan in
// Signal on the phone (Settings > Linked devices). Then: the
// sync of contacts and groups, then new messages.
//
// Signal does not transfer old history to linked devices: the bridge
// simply keeps everything that arrives since linking.
//
// signalmeow needs libsignal-ffi (Rust, linked via cgo): see build.sh.
//
// The events and commands are exactly those of the other bridges:
// the UI uses the same code for all of them.
//
// All state is kept in <data>/signal/ (folder 700, files 600):
//   - signal.db: SQLite (pure Go) with signalmeow's state (keys, sessions,
//     contacts, groups) and Jasette's cache (threads, contacts, messages).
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
	// Always true on Signal: everything is end-to-end encrypted.
	E2EE bool `json:"e2ee"`
	// The other person's number (one-to-one conversation), if known (E.164):
	// the person's card thus links Google, WhatsApp and Signal.
	Number string `json:"number,omitempty"`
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
	// In a group, the author's ACI; their photo arrives via « sender_avatar ».
	SenderID string `json:"sender_id,omitempty"`
	Time     int64  `json:"time"` // milliseconds
	Status   string `json:"status"`
	Kind     string `json:"kind"` // "signal" or "admin"
	TmpID    string `json:"tmp_id,omitempty"`

	Attachments []Attachment `json:"attachments,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`

	// My messages in a group: who has read them (names), according to receipts.
	ReadBy []string `json:"read_by,omitempty"`

	// The link preview, as Signal sends it (apercu.go).
	LinkPreview *LinkPreview `json:"link_preview,omitempty"`
}

type Attachment struct {
	MediaID string `json:"media_id"`
	Key     []byte `json:"key"` // base64 in the JSON: Signal's « AttachmentPointer » (see media.go)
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
	// The person's ACI (Signal identifies people by a UUID).
	Actor string `json:"actor"`
}

type Cmd struct {
	CallID   string          `json:"call_id"`
	Action   string          `json:"action"`
	Endpoint string          `json:"endpoint"`
	Video    bool            `json:"video"`
	Native   json.RawMessage `json:"native_data"`
	Cmd      string          `json:"cmd"`
	Conv     string          `json:"conv"`
	Text     string          `json:"text"`
	Count    int64           `json:"count"`
	Limit    int64           `json:"limit"` // search_messages: maximum number of results
	Before   string          `json:"before"`
	BeforeT  int64           `json:"before_time"`
	Msg      string          `json:"msg"`
	TmpID    string          `json:"tmp_id"`
	MediaID  string          `json:"media_id"`
	Path     string          `json:"path"`
	Number   string          `json:"number"`
	Folder   string          `json:"folder"`
	Key      []byte          `json:"key"`
	Mime     string          `json:"mime"`
	On       bool            `json:"on"`
	// create_group: the members' identifiers (ACI, PNI:… or numbers), the name
	// (optional) and the photo (optional: an upload's path, groupe_photo.go). The
	// photo is also set_group_photo's (with Conv, the group).
	Members []string `json:"members"`
	Name    string   `json:"name"`
	Photo   string   `json:"photo"`
	// react: the target message and the emoji (empty = remove my reaction).
	ID    string `json:"id"`
	Emoji string `json:"emoji"`
	// send, send_media: the message answered (a quote, reponse.go).
	ReplyTo string `json:"reply_to"`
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

// The service served by this bridge: always Signal.
func serviceName() string { return "signal" }

// Everything specific to the service: <data>/signal (700).
func sgDir() string {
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
	case strings.Contains(mime, "mp4"):
		return ".mp4"
	case strings.Contains(mime, "aac"):
		return ".aac"
	case strings.Contains(mime, "ogg"):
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

// File name derived from an identifier. Prefixed « sg: » so it never
// collides with other bridges' files (same media folder).
func hashName(id string) string {
	h := sha256.Sum256([]byte("sg:" + id))
	return hex.EncodeToString(h[:12])
}

// Writes a whole file, then renames it: never a half-written file.
func writeWhole(path string, data []byte) error {
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	// A unique temporary name: two downloads of the same file may overlap.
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
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "signal").Logger()
	// Some parts of signalmeow log with the default logger.
	zerolog.DefaultContextLogger = &log

	ctx, cancel := context.WithCancel(log.WithContext(context.Background()))
	defer cancel()
	p := newPont(ctx)
	emit("hello", map[string]any{"version": 1, "service": serviceName()})
	if err := p.openStore(); err != nil {
		log.Err(err).Msg("base de données")
		emitErr("store", fmt.Errorf("base de données Signal illisible : %w", err))
		emitState("unpaired")
	} else {
		go p.start()
	}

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
		if p.db == nil {
			emitErr(cmd.Cmd, fmt.Errorf("le pont Signal n'a pas pu ouvrir sa base de données"))
			continue
		}
		switch cmd.Cmd {
		case "pair":
			go p.pair()
		case "login", "google":
			emitErr(cmd.Cmd, fmt.Errorf("Signal se lie avec un code QR (commande « pair »)"))
		case "conversations":
			n := cmd.Count
			if n <= 0 {
				n = 50
			}
			go p.listConversations(int(n), cmd.Folder == "archive")
		case "messages":
			go p.messages(cmd)
		case "react":
			go p.sendReaction(cmd)
		case "call":
			p.callCommand(cmd)
		case "send":
			go p.send(cmd)
		case "send_media":
			go p.sendMedia(cmd)
		case "read":
			go p.markRead(cmd)
		case "download":
			go p.download(cmd)
		case "new":
			go p.newChat(cmd)
		case "create_group":
			go p.createGroup(cmd)
		case "set_group_photo":
			go p.setGroupPhoto(cmd)
		case "search":
			go p.search(strings.TrimSpace(cmd.Text))
		case "search_messages":
			go p.searchMessages(cmd.Text, int(cmd.Limit))
		case "typing":
			go p.sendTyping(cmd)
		case "history_pin":
			// Specific to Messenger's encrypted threads: nothing to do here (and
			// above all no reply, the UI would take it for Messenger).
		case "unpair", "logout":
			go p.unpair()
		default:
			emitErr("cmd", fmt.Errorf("commande inconnue : %q", cmd.Cmd))
		}
	}
	// "quit" or the UI is gone: we shut down cleanly.
	p.shutdown()
}
