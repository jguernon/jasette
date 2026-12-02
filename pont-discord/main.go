// Jasette — the Discord bridge (private messages and private groups).
//
// Sibling of the WhatsApp, Signal, Telegram and Bluesky bridges: a
// windowless program that the UI launches and talks to in JSON, one line
// per message:
//   - standard input: the UI's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error.
//
// This bridge relies on the mautrix-discord library (go.mau.fi/mautrix-
// discord, AGPL): its modified discordgo (github.com/beeper/
// discordgo), which presents itself as Discord's web client (headers,
// X-Super-Properties, a browser's IDENTIFY, Chrome's TLS fingerprint), and
// its remoteauth package (QR code login). Jasette is one more session
// of the account, like an open discord.com tab.
//
// Caution: Discord forbids "self-bots" (a user account driven
// by a program). This bridge only acts on a user action
// (read, send, react, mark as read), performs no automatic
// action, spaces out its requests (see throttle) and preloads only a little
// history. The risk remains: see the README.
//
// Events and commands are those of the other bridges: the UI
// uses the same code for all. Specific to Discord:
//
//   - login:
//     {"cmd":"pair"} → {"ev":"qr","code":"https://discord.com/ra/…"} events, to
//     scan in the phone's Discord app (Settings → Scan QR
//     Code); renewed on expiry (at most a few times).
//     {"cmd":"login","token":"…"} → the account token, pasted by hand.
//     Success: paired, account, state ready. Failure: error (where: pair or
//     login) and state unpaired.
//   - private messages and private groups, and the text and
//     announcement channels of servers I can see (serveurs.go), with the id
//     "g<guild>:<channel>"; for those, no history until they are
//     opened, and no server subscription (op 14).
//   - no archives on Discord: Jasette keeps them itself (marks).
//
// No command marks a message as read, except "read".
//
// All state is kept in <data>/discord/ (folder 700, files 600):
//   - session.json: the account token, its id, and the client's
//     "heartbeat" session (as the web client keeps it).
//
// Messages are not kept on disk: Discord keeps the history.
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

	// Server channel (PROTOCOLE.md, §5.13): large space in the Groups tab.
	Large        bool   `json:"large,omitempty"`
	Kind         string `json:"kind,omitempty"`
	Announce     bool   `json:"announce,omitempty"`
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
	Kind   string `json:"kind"` // "discord" or "admin"
	TmpID  string `json:"tmp_id,omitempty"`

	Attachments []Attachment `json:"attachments,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`

	// The quoted message; the quoted text is also at the head of "text".
	ReplyTo   string `json:"reply_to,omitempty"`
	ReplyText string `json:"reply_text,omitempty"`

	LinkPreview *LinkPreview `json:"link_preview,omitempty"`

	// The message mentions me, or replies to one of mine (§5.13).
	MentionsMe bool `json:"mentions_me,omitempty"`
	ReplyToMe  bool `json:"reply_to_me,omitempty"`

	// The author's Discord id (groups and channels): their photo arrives via
	// "sender_avatar" (avatars_auteurs.go).
	SenderID string `json:"sender_id,omitempty"`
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
	// The person's Discord id; empty when Discord only gives the count.
	Actor string `json:"actor"`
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
	Cmd     string `json:"cmd"`
	Conv    string `json:"conv"`
	Text    string `json:"text"`
	Count   int64  `json:"count"`
	Limit   int64  `json:"limit"` // search_messages: maximum number of results
	Before  string `json:"before"`
	BeforeT int64  `json:"before_time"`
	Msg     string `json:"msg"`
	TmpID   string `json:"tmp_id"`
	MediaID string `json:"media_id"`
	Path    string `json:"path"`
	Number  string `json:"number"`
	Folder  string `json:"folder"`
	Key     []byte `json:"key"`
	Mime    string `json:"mime"`
	// download: the original rather than the thumbnail (open, save).
	Full    bool   `json:"full"`
	On      bool   `json:"on"`
	ReplyTo string `json:"reply_to"`
	// react: the target message and the emoji (empty = remove my reaction).
	ID    string `json:"id"`
	Emoji string `json:"emoji"`
	// Token login ("token", or "password" like Bluesky).
	Token    string `json:"token"`
	Password string `json:"password"`
	// create_group: the people (Discord ids), the name and the photo,
	// optional (the photo: an upload's path, groupe_photo.go). The
	// photo is also set_group_photo's (with Conv, the group).
	Members []string `json:"members"`
	Name    string   `json:"name"`
	Photo   string   `json:"photo"`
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

// The service served by this bridge: always Discord.
func serviceName() string { return "discord" }

// Everything specific to the service: <data>/discord (700).
func dcDir() string {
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
	case strings.Contains(mime, "ogg"), strings.Contains(mime, "opus"):
		return ".ogg"
	case strings.Contains(mime, "aac"):
		return ".aac"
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

// File name derived from an id. Prefixed "dc:" so it never
// collides with other bridges' files (same media folder).
func hashName(id string) string {
	h := sha256.Sum256([]byte("dc:" + id))
	return hex.EncodeToString(h[:12])
}

// Writes a whole file, then renames it: never a half-written file.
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
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "discord").Logger()
	zerolog.DefaultContextLogger = &log

	ctx, cancel := context.WithCancel(log.WithContext(context.Background()))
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
		case "pair":
			go p.pairQR()
		case "login":
			go p.loginToken(strings.TrimSpace(firstOf(cmd.Token, cmd.Password)))
		case "pair_phone", "google", "login_code", "login_password", "api":
			emitErr(cmd.Cmd, fmt.Errorf("Discord se connecte par code QR (« pair ») ou par jeton (« login »)"))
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
		case "presence":
			p.setPresence(cmd.On)
		case "note_set":
			go p.notes.set(p.ctx, cmd.Text, cmd.Audience, cmd.Source, cmd.Req, p.estPret())
		case "note_clear":
			go p.notes.clear(p.ctx, cmd.Source, cmd.Req, p.estPret())
		case "archive", "delete":
			emitErr(cmd.Cmd, fmt.Errorf("Discord : pas d'archives ni de suppression de conversation (celles de Jasette s'en chargent)"))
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

func firstOf(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
