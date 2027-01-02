// Jasette — the Telegram bridge.
//
// Sibling of the WhatsApp (../pont-wa) and Signal (../pont-signal) bridges: a
// windowless program that the UI launches and talks to in JSON,
// one line per message:
//   - standard input: the UI's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error.
//
// This bridge uses gotd/td (pure-Go MTProto, the library of the recent
// mautrix-telegram): Jasette is one more session of the Telegram
// account, like Telegram Desktop. There's no phone to keep on and no
// keys to receive: history is on Telegram's servers.
//
// The events and commands are those of the other bridges: the UI
// uses the same code for all of them. Specific to Telegram:
//
//   - the application: Telegram requires an api_id and an api_hash, those of an
//     application registered at https://my.telegram.org (« API development
//     tools »). The bridge takes them from JASETTE_TELEGRAM_API_ID and
//     JASETTE_TELEGRAM_API_HASH, otherwise from <data>/telegram/api.json
//     (0600), written when a login command brings them
//     (« api_id », « api_hash »). No default value is provided:
//     especially not the public ones of another application.
//   - login:
//     {"cmd":"login","number":"+15145551234","api_id":123,"api_hash":"…"}
//     → {"ev":"login_step","step":"code","via":"app|sms|…"}
//     {"cmd":"login_code","code":"12345"}
//     → ready, or {"ev":"login_step","step":"password","hint":"…"}
//     {"cmd":"login_password","password":"…"}
//     {"cmd":"pair","api_id":123,"api_hash":"…"} (QR code: Settings >
//     Devices > Link Desktop Device on the phone)
//     → renewed {"ev":"qr","code":"tg://login?token=…","data":"…"},
//     then maybe the password (login_step password).
//     Success: paired, account, state ready. Failure: error (where: login,
//     login_code, login_password or pair); the step stays open when we
//     can retry (wrong code or password).
//   - « archive » (conv, archived): Telegram's archives (folder 1).
//   - « api »: {"ev":"api","set":true|false} tells whether the application is set up.
//
// No command marks a message as read, except « read ».
//
// All state is kept in <data>/telegram/ (folder 700, files 600):
//   - session.json: the MTProto session key (gotd);
//   - updates.json: where the updates stand (to catch up on return);
//   - telegram.db : SQLite (pure Go), Jasette's cache (threads, people,
//     messages);
//   - api.json    : api_id and api_hash, if they don't come from the
//     environment.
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
	// Its meaning for Messenger (separate « secret » thread): always false
	// here (Telegram secret chats don't go through the API).
	E2EE bool `json:"e2ee"`

	// Groups tab (PROTOCOLE.md §5.13): a channel (« channel ») or a
	// supergroup (« supergroup ») is a large space; a basic group is not.
	Large bool   `json:"large,omitempty"`
	Kind  string `json:"kind,omitempty"`
	// Unread messages that mention me (Telegram's unread_mentions_count).
	Mentions int `json:"mentions,omitempty"` // The other person's number (one-to-one chat), if Telegram shows it
	// (address-book contact, or public number): for the person's profile card.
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
	// In a group, the author (« u<id> »); their photo arrives via « sender_avatar ».
	SenderID string `json:"sender_id,omitempty"`
	Time     int64  `json:"time"` // milliseconds
	Status   string `json:"status"`
	Kind     string `json:"kind"` // "telegram" or "admin"
	TmpID    string `json:"tmp_id,omitempty"`

	Attachments []Attachment `json:"attachments,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`

	// The quoted message (like WhatsApp); the quoted text also leads « text ».
	ReplyTo   string `json:"reply_to,omitempty"`
	ReplyText string `json:"reply_text,omitempty"`

	// The link preview, as Telegram sends it (apercu.go).
	LinkPreview *LinkPreview `json:"link_preview,omitempty"`

	// The message mentions me (Telegram's « mentioned » flag); it
	// replies to one of my messages (§5.13).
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
	// The person's thread (« u123 », or « c123 » for a channel); empty
	// when Telegram only gives the count.
	Actor string `json:"actor"`
}

type Cmd struct {
	CallID    string          `json:"call_id"`
	Action    string          `json:"action"`
	Endpoint  string          `json:"endpoint"`
	Video     bool            `json:"video"`
	Native    json.RawMessage `json:"native_data"`
	Run       int64           `json:"run"`
	Until     int64           `json:"until"`
	Protected []string        `json:"protected"`
	Cmd       string          `json:"cmd"`
	Conv      string          `json:"conv"`
	Text      string          `json:"text"`
	Count     int64           `json:"count"`
	Limit     int64           `json:"limit"` // search_messages: maximum number of results
	Before    string          `json:"before"`
	BeforeT   int64           `json:"before_time"`
	Msg       string          `json:"msg"`
	TmpID     string          `json:"tmp_id"`
	MediaID   string          `json:"media_id"`
	Path      string          `json:"path"`
	Number    string          `json:"number"`
	Folder    string          `json:"folder"`
	Key       []byte          `json:"key"`
	Mime      string          `json:"mime"`
	Archived  bool            `json:"archived"`
	On        bool            `json:"on"`
	ReplyTo   string          `json:"reply_to"`
	// note_set: the source ("main" or "musique") and the request id
	// (notes.go). The audience is only used by Instagram.
	Audience int    `json:"audience"`
	Source   string `json:"source"`
	Req      string `json:"req"`
	// create_group: the members' keys (u<n>) or numbers, the name (optional)
	// and the photo (optional: an upload's path, groupe_photo.go). The
	// photo is also set_group_photo's (with Conv, the group).
	Members []string `json:"members"`
	Name    string   `json:"name"`
	Photo   string   `json:"photo"`
	// react: the target message and the emoji (empty = remove my reaction).
	ID    string `json:"id"`
	Emoji string `json:"emoji"`
	// Channel directory (annuaire.go, pont-irc/SALONS.md).
	Server string `json:"server"`
	Cursor string `json:"cursor"`
	// Login.
	Code     string          `json:"code"`
	Password string          `json:"password"`
	APIID    json.RawMessage `json:"api_id"` // number or text
	APIHash  string          `json:"api_hash"`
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

// The service handled by this bridge: always Telegram.
func serviceName() string { return "telegram" }

// Everything service-specific: <data>/telegram (700).
func tgDir() string {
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

// File name derived from an identifier. Prefixed « tg: » so it never
// collides with other bridges' files (same media folder).
func hashName(id string) string {
	h := sha256.Sum256([]byte("tg:" + id))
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
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "telegram").Logger()
	zerolog.DefaultContextLogger = &log

	ctx, cancel := context.WithCancel(log.WithContext(context.Background()))
	defer cancel()
	p := newPont(ctx)
	emit("hello", map[string]any{"auto_clean": true, "version": 1, "service": serviceName()})
	if err := p.openStore(); err != nil {
		log.Err(err).Msg("base de données")
		emitErr("store", fmt.Errorf("base de données Telegram illisible : %w", err))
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
			emitErr(cmd.Cmd, fmt.Errorf("le pont Telegram n'a pas pu ouvrir sa base de données"))
			continue
		}
		switch cmd.Cmd {
		case "login":
			go p.loginPhone(cmd)
		case "login_code":
			go p.loginCode(strings.TrimSpace(cmd.Code))
		case "login_password":
			go p.loginPassword(cmd.Password)
		case "pair":
			go p.pairQR(cmd)
		case "api":
			// Sets up the application only (without logging in).
			go p.setAPI(cmd, "api")
		case "pair_phone", "google":
			emitErr(cmd.Cmd, fmt.Errorf("Telegram se connecte par numéro (« login ») ou code QR (« pair »)"))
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
		case "call":
			p.callCommand(cmd)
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
		case "typing":
			go p.sendTyping(cmd)
		case "presence":
			p.setPresence(cmd.On)
		case "note_set":
			go p.notes.set(p.ctx, cmd.Text, cmd.Audience, cmd.Source, cmd.Req, p.estPret())
		case "note_clear":
			go p.notes.clear(p.ctx, cmd.Source, cmd.Req, p.estPret())
		case "history_pin":
			// Specific to Messenger's encrypted threads: nothing to do here (and
			// above all no reply, the UI would take it for Messenger).
		case "serveurs_salons":
			p.serveursSalons(cmd)
		case "chercher_salons":
			go p.chercherSalons(cmd)
		case "rejoindre_salon":
			go p.rejoindreSalon(cmd)
		case "quitter_salon":
			go p.quitterSalon(cmd)
		case "unpair", "logout":
			go p.unpair()
		default:
			emitErr("cmd", fmt.Errorf("commande inconnue : %q", cmd.Cmd))
		}
	}
	// "quit" or the UI is gone: we shut down cleanly.
	p.shutdown()
}
