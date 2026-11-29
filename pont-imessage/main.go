// Jasette — the iMessage bridge (macOS only).
//
// A sibling of the other bridges: a windowless program that the interface
// or the Jasette server launches and talks to in JSON, one line per message:
//   - standard input: commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error; never a message, a name or a number.
//
// There is no iMessage protocol to speak: the bridge reads what Messages
// itself keeps on the Mac (~/Library/Messages/chat.db, read-only, chatdb.go),
// names people from the address book (contacts.go), and sends through
// Messages with AppleScript (envoi.go). News: chat.db is polled every
// 1.5 s for new rows (pont.go).
//
// iMessage-specific:
//
//   - no login: the Mac's Messages account is used. Instead, two macOS
//     permissions, granted by the owner (System Settings › Privacy &
//     Security): Full Disk Access (reading chat.db and the attachments)
//     and Automation › Messages (sending). Without Full Disk Access, the
//     bridge reports {"ev":"state","state":"permission","need":
//     "full_disk_access","text":"…","text_en":"…"} and tries again every
//     10 s; it becomes « ready » as soon as access is granted.
//   - reading changes nothing: the bridge never writes to chat.db, and
//     « read » does nothing (Messages offers no way to mark as read without
//     opening the conversation on screen).
//   - reactions (tapbacks) are shown, but cannot be sent; no « typing »,
//     no deletion, no archives (Jasette keeps its own), no group creation.
//
// Conversation ids are chat guids (« iMessage;-;+15145551234 »,
// « any;+;chat123… »); clients prefix them with « a: ». Message ids are
// message guids. Media ids are attachment guids.
//
// State kept in <data>/imessage/ (folder 700): only copies of files being
// sent (envoi/, erased after a day). Downloaded attachments go to
// <media>/pieces/ (HEIC converted to JPEG with sips).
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

// ---- What goes to the interface (same formats as the other bridges) ----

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
	// The other person's number (one-to-one conversation, E.164), so the
	// person's card links Google, WhatsApp, Signal and iMessage.
	Number string `json:"number,omitempty"`
	// SMS: a conversation carried by the iPhone's SMS relay, not iMessage.
	SMS bool `json:"sms,omitempty"`
}

type Message struct {
	ID   string `json:"id"`
	Conv string `json:"conv"`
	Text string `json:"text"`
	// A known service message (« deleted »…): the client shows its
	// text in its own language (PROTOCOLE.md §5.14).
	System      string       `json:"system,omitempty"`
	FromMe      bool         `json:"from_me"`
	Sender      string       `json:"sender"`
	SenderID    string       `json:"sender_id,omitempty"` // the handle
	Time        int64        `json:"time"`                // milliseconds
	Status      string       `json:"status"`
	Kind        string       `json:"kind"` // "imessage" or "admin"
	SMS         bool         `json:"sms,omitempty"`
	Edited      bool         `json:"edited,omitempty"`
	TmpID       string       `json:"tmp_id,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`
}

type Attachment struct {
	MediaID string `json:"media_id"`
	Mime    string `json:"mime"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
}

type Reaction struct {
	Emoji  string `json:"emoji"`
	Sender string `json:"sender"`
	FromMe bool   `json:"from_me"`
	Actor  string `json:"actor"` // the person's handle
}

type Cmd struct {
	Cmd     string `json:"cmd"`
	Conv    string `json:"conv"`
	Text    string `json:"text"`
	Count   int64  `json:"count"`
	Limit   int64  `json:"limit"`
	Before  string `json:"before"`
	BeforeT int64  `json:"before_time"`
	TmpID   string `json:"tmp_id"`
	MediaID string `json:"media_id"`
	Path    string `json:"path"`
	Number  string `json:"number"`
	Folder  string `json:"folder"`
	ID      string `json:"id"`
	Emoji   string `json:"emoji"`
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

func serviceName() string { return "imessage" }

// Everything specific to the service: <data>/imessage (700).
func imDir() string {
	d := filepath.Join(dataDir(), serviceName())
	_ = os.MkdirAll(d, 0o700)
	_ = os.Chmod(d, 0o700)
	return d
}

// Downloaded attachments: JASETTE_MEDIA, otherwise <data>/media.
func mediaDir() string {
	if d := os.Getenv("JASETTE_MEDIA"); d != "" {
		return d
	}
	return filepath.Join(dataDir(), "media")
}

// cheminChatDB: Messages' database (JASETTE_IMESSAGE_DB for tests).
func cheminChatDB() string {
	if d := os.Getenv("JASETTE_IMESSAGE_DB"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Messages", "chat.db")
}

// File name derived from an identifier, prefixed « im: » so it never
// collides with the other bridges' files.
func hashName(id string) string {
	h := sha256.Sum256([]byte("im:" + id))
	return hex.EncodeToString(h[:12])
}

func main() {
	zerolog.TimeFieldFormat = time.RFC3339
	level := zerolog.InfoLevel
	if os.Getenv("JASETTE_DEBUG") != "" {
		level = zerolog.DebugLevel
	}
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "imessage").Logger()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := newPont(ctx, cheminChatDB())
	emit("hello", map[string]any{"version": 1, "service": serviceName()})
	go p.demarrer()

	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	for in.Scan() {
		var cmd Cmd
		if err := json.Unmarshal(in.Bytes(), &cmd); err != nil {
			emitErr("cmd", fmt.Errorf("commande illisible : %w", err))
			continue
		}
		cmd.Conv = strings.TrimPrefix(cmd.Conv, "a:")
		switch cmd.Cmd {
		case "quit":
			cancel()
			return
		case "conversations":
			go p.listConversations(cmd.Folder == "archive")
		case "messages":
			go p.messages(cmd)
		case "send":
			go p.send(cmd)
		case "send_media":
			go p.sendMedia(cmd)
		case "download":
			go p.download(cmd)
		case "new":
			go p.newChat(cmd)
		case "search":
			go p.search(strings.TrimSpace(cmd.Text))
		case "search_messages":
			go p.searchMessages(cmd.Text, int(cmd.Limit))
		case "read", "typing", "history_pin", "presence", "notes", "stories":
			// « read »: reading never changes anything on the owner's side
			// (and Messages has no way to mark as read from outside).
			// No typing indicator, presence, notes or stories on iMessage.
		case "react":
			emit("error", map[string]any{"where": "react", "conv": cmd.Conv, "id": cmd.ID,
				"text": "iMessage : les réactions s'envoient seulement depuis Messages (reactions can only be sent from Messages)"})
		case "login", "pair", "pair_phone", "google":
			emitErr(cmd.Cmd, fmt.Errorf("iMessage utilise le compte de Messages sur ce Mac : aucune connexion à faire (iMessage uses this Mac's Messages account)"))
		case "unpair", "logout":
			emitErr(cmd.Cmd, fmt.Errorf("iMessage : déconnectez le compte dans Messages sur le Mac (sign out in Messages on the Mac)"))
		case "archive", "delete", "create_group", "note_set", "note_clear":
			emitErr(cmd.Cmd, fmt.Errorf("pas offert par iMessage dans Jasette (not available for iMessage)"))
		default:
			emitErr("cmd", fmt.Errorf("commande inconnue : %q", cmd.Cmd))
		}
	}
}
