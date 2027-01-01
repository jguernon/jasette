// Jasette — the WhatsApp bridge.
//
// Sibling of the Messenger (../pont-meta) and Instagram (../pont-ig) bridges: a
// windowless program the interface launches and talks to in JSON,
// one line per message:
//   - standard input: the interface's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error.
//
// This bridge uses whatsmeow (the library of the official mautrix-whatsapp bridge)
// as a « linked device »: it is paired with the phone via a QR code (« pair »
// command) or an eight-character code (« pair_phone » command), like
// WhatsApp Web. History then arrives from the phone (« history sync »),
// new messages live over the socket.
//
// Events and commands are the same as the Messenger and Instagram bridges':
// the interface uses the same code for all. In addition: « qr » and « pair_code »
// during pairing, « archive » to archive a thread.
//
// All state is kept in <data>/whatsapp/ (folder 700, files 600):
//   - whatsapp.db: SQLite (pure Go) with the linked device's keys (whatsmeow
//     tables: identity, Signal sessions, contacts, app state) and
//     Jasette's thread and message cache (jasette_* tables).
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
	// All of WhatsApp is end-to-end encrypted, but the field keeps the meaning
	// it has for Messenger (separate « secret » thread): always false here.
	E2EE bool `json:"e2ee"`

	// Groups tab (PROTOCOLE.md §5.13): a community (« community »)
	// and its attached groups (« community_group ») are large spaces;
	// an ordinary WhatsApp group has none of these fields.
	Large      bool   `json:"large,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Announce   bool   `json:"announce,omitempty"`
	Parent     string `json:"parent,omitempty"`
	ParentName string `json:"parent_name,omitempty"`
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
	// In a group, the author's JID; their photo arrives via « sender_avatar ».
	SenderID string `json:"sender_id,omitempty"`
	Time     int64  `json:"time"` // milliseconds
	Status   string `json:"status"`
	Kind     string `json:"kind"` // "whatsapp" or "admin"
	TmpID    string `json:"tmp_id,omitempty"`

	Attachments []Attachment `json:"attachments,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`

	// WhatsApp-specific (the interface may ignore it): the quoted message.
	// The quoted text is also put at the top of « text ».
	ReplyTo   string `json:"reply_to,omitempty"`
	ReplyText string `json:"reply_text,omitempty"`

	// My messages in a group: who has read them (names), according to receipts.
	ReadBy []string `json:"read_by,omitempty"`

	// The link preview, as WhatsApp sends it (apercu.go).
	LinkPreview *LinkPreview `json:"link_preview,omitempty"`

	// Mentions me (my number or my LID); replies to one of my messages (§5.13).
	MentionsMe bool `json:"mentions_me,omitempty"`
	ReplyToMe  bool `json:"reply_to_me,omitempty"`
}

type Attachment struct {
	MediaID string `json:"media_id"`
	Key     []byte `json:"key"` // base64 in the JSON: what's needed to find the file again (see media.go)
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
	// On WhatsApp, the author is a JID (text), not a number.
	Actor string `json:"actor"`
}

type Cmd struct {
	Run       int64    `json:"run"`
	Until     int64    `json:"until"`
	Protected []string `json:"protected"`
	Cmd       string   `json:"cmd"`
	Conv      string   `json:"conv"`
	Text      string   `json:"text"`
	Count     int64    `json:"count"`
	Limit     int64    `json:"limit"` // search_messages: maximum number of results
	Before    string   `json:"before"`
	BeforeT   int64    `json:"before_time"`
	Msg       string   `json:"msg"`
	TmpID     string   `json:"tmp_id"`
	MediaID   string   `json:"media_id"`
	Path      string   `json:"path"`
	Number    string   `json:"number"`
	Folder    string   `json:"folder"`
	Key       []byte   `json:"key"`
	Mime      string   `json:"mime"`
	Archived  bool     `json:"archived"`
	// create_group: the members' JIDs (or numbers), the name (optional)
	// and the photo (optional: an upload's path, groupe_photo.go). The
	// photo is also set_group_photo's (with Conv, the group).
	Members []string `json:"members"`
	Name    string   `json:"name"`
	Photo   string   `json:"photo"`
	// Optional: reply to a message (its identifier).
	ReplyTo string `json:"reply_to"`
	// react: the target message and the emoji (empty = remove my reaction).
	ID    string `json:"id"`
	Emoji string `json:"emoji"`
	// presence: the « Afficher qui est en ligne » (Show who's online) setting (presence.go).
	On bool `json:"on"`
	// note_set: the source ("main" or "musique") and the request id
	// (notes.go). The audience is only used by Instagram.
	Audience int    `json:"audience"`
	Source   string `json:"source"`
	Req      string `json:"req"`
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

// The service handled by this bridge: always WhatsApp.
func serviceName() string { return "whatsapp" }

// Everything service-specific: <data>/whatsapp (700).
func waDir() string {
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

// File name derived from an identifier. Prefixed « wa: » so it never
// collides with other bridges' files (same media folder).
func hashName(id string) string {
	h := sha256.Sum256([]byte("wa:" + id))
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
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "wa").Logger()
	zerolog.DefaultContextLogger = &log

	ctx, cancel := context.WithCancel(log.WithContext(context.Background()))
	defer cancel()
	p := newPont(ctx)
	emit("hello", map[string]any{"auto_clean": true, "version": 1, "service": serviceName()})
	if err := p.openStore(); err != nil {
		log.Err(err).Msg("base de données")
		emitErr("store", fmt.Errorf("base de données WhatsApp illisible : %w", err))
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
			emitErr(cmd.Cmd, fmt.Errorf("le pont WhatsApp n'a pas pu ouvrir sa base de données"))
			continue
		}
		switch cmd.Cmd {
		case "pair":
			go p.pair("")
		case "pair_phone":
			go p.pair(strings.TrimSpace(cmd.Number))
		case "login", "google":
			emitErr(cmd.Cmd, fmt.Errorf("WhatsApp s'associe avec un code QR (commande « pair ») ou un code (« pair_phone »)"))
		case "conversations":
			n := cmd.Count
			if n <= 0 {
				n = 50
			}
			go p.listConversations(int(n), cmd.Folder == "archive")
		case "auto_clean_run":
			go p.autoClean(cmd)
		case "messages":
			go p.messages(cmd)
		case "send":
			go p.send(cmd)
		case "send_media":
			go p.sendMedia(cmd)
		case "react":
			go p.sendReaction(cmd)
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
		case "archive":
			go p.archive(cmd)
		case "history_pin":
			// Specific to Messenger's encrypted threads: nothing to do here (and
			// above all no reply, the UI would take it for Messenger).
		case "presence":
			go p.setPresence(cmd.On)
		case "note_set":
			go p.notes.set(p.ctx, cmd.Text, cmd.Audience, cmd.Source, cmd.Req, p.estPret())
		case "note_clear":
			go p.notes.clear(p.ctx, cmd.Source, cmd.Req, p.estPret())
		case "rejoindre_salon":
			go p.rejoindreSalon(cmd)
		case "serveurs_salons":
			emit("serveurs_salons", map[string]any{"req": cmd.Req, "items": []any{}})
		case "chercher_salons", "quitter_salon":
			pasDAnnuaire(cmd)
		case "unpair", "logout":
			go p.unpair()
		default:
			emitErr("cmd", fmt.Errorf("commande inconnue : %q", cmd.Cmd))
		}
	}
	// "quit" or the UI is gone: we shut down cleanly.
	p.shutdown()
}
