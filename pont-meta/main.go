// Jasette — the Facebook Messenger bridge.
//
// Sibling of the Google Messages bridge (../pont): a windowless program that
// the interface launches and talks to in JSON, one line per message:
//   - standard input: the interface's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error.
//
// It uses messagix, mautrix-meta's library: the same channel as
// messenger.com / facebook.com/messages (the "lightspeed" socket), plus the
// end-to-end encrypted channel (whatsmeow) for E2EE conversations.
// All state is kept in <data>/messenger/ (folder 700, files 600):
//   - session.json   : the cookies, the E2EE device, the secure history;
//   - messenger.db   : SQLite (pure Go) with whatsmeow's Signal keys and
//     the cache of threads, contacts and messages.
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

// ---- What goes to the interface (same formats as the Google bridge) ----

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
	// Messenger-specific: the conversation is end-to-end encrypted.
	E2EE bool `json:"e2ee"`

	// Groups tab (PROTOCOLE.md §5.13): a community chat of a
	// Facebook Group ("community_chat") or a broadcast channel
	// ("broadcast"); parent: the thread of the Facebook Group that contains it.
	Large      bool   `json:"large,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Parent     string `json:"parent,omitempty"`
	ParentName string `json:"parent_name,omitempty"`
}

type Message struct {
	ID   string `json:"id"`
	Conv string `json:"conv"`
	Text string `json:"text"`
	// A known service message (« deleted »…): the client shows its
	// text in its own language (PROTOCOLE.md §5.14).
	System string `json:"system,omitempty"`
	Media  string `json:"media,omitempty"`
	FromMe bool   `json:"from_me"`
	Sender string `json:"sender"`
	// The author's id (groups, no prefix): their photo arrives via
	// « sender_avatar » (auteurs.go). Not in the cache (msgRow.SenderID).
	Auteur string `json:"sender_id,omitempty"`
	Time   int64  `json:"time"` // milliseconds
	Status string `json:"status"`
	Kind   string `json:"kind"` // "messenger", "e2ee" or "admin"
	TmpID  string `json:"tmp_id,omitempty"`

	Attachments []Attachment `json:"attachments,omitempty"`
	// Messenger-specific: reactions (emoji + who).
	Reactions []Reaction `json:"reactions,omitempty"`
	// The link preview, as Messenger sends it (apercu.go).
	LinkPreview *LinkPreview `json:"link_preview,omitempty"`

	// Mentions me (MentionIds); replies to one of my messages (ReplyToUserId).
	MentionsMe bool `json:"mentions_me,omitempty"`
	ReplyToMe  bool `json:"reply_to_me,omitempty"`
}

type Attachment struct {
	MediaID string `json:"media_id"`
	Key     []byte `json:"key"` // base64 in the JSON: what is needed to find the file again (see media.go)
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
	Actor  int64  `json:"actor"`
}

type Cmd struct {
	Cmd      string            `json:"cmd"`
	Conv     string            `json:"conv"`
	Text     string            `json:"text"`
	Count    int64             `json:"count"`
	Limit    int64             `json:"limit"` // search_messages: maximum number of results
	Before   string            `json:"before"`
	BeforeT  int64             `json:"before_time"`
	Msg      string            `json:"msg"`
	TmpID    string            `json:"tmp_id"`
	Cookies  map[string]string `json:"cookies"`
	Platform string            `json:"platform"` // "messenger" (default) or "facebook"
	MediaID  string            `json:"media_id"`
	Path     string            `json:"path"`
	Number   string            `json:"number"`
	Folder   string            `json:"folder"`
	Key      []byte            `json:"key"`
	Mime     string            `json:"mime"`
	Pin      string            `json:"pin"`
	// create_group: the members' Facebook ids, the name (optional) and the
	// photo (optional, Messenger only: an upload's path, groupe_photo.go). The
	// photo is also set_group_photo's (with Conv, the group).
	Members []string `json:"members"`
	Name    string   `json:"name"`
	Photo   string   `json:"photo"`
	// react: the target message and the emoji (empty = remove my reaction).
	ID    string `json:"id"`
	Emoji string `json:"emoji"`
	// send, send_media: the message answered (a quoted reply, reponse.go).
	ReplyTo string `json:"reply_to"`
	// presence: the "Show who's online" setting (presence.go).
	On bool `json:"on"`
	// messages: request from the server itself (preloading, MCP), not from a
	// user opening the thread (ecrit.go).
	Auto bool `json:"auto"`
	// note_set: the audience (ignored: FRIENDS), the source ("main" or
	// "musique") and the request id (notes.go).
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

// The service served by this bridge: "messenger" (default) or "instagram"
// (JASETTE_META_SERVICE). The same program serves both, each with its
// own data folder.
func serviceName() string {
	if os.Getenv("JASETTE_META_SERVICE") == "instagram" {
		return "instagram"
	}
	return "messenger"
}

// Everything service-specific: <data>/messenger or /instagram (700).
func metaDir() string {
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
	case strings.Contains(mime, "pdf"):
		return ".pdf"
	}
	if exts, _ := mimepkg.ExtensionsByType(mime); len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}

func hashName(id string) string {
	h := sha256.Sum256([]byte(id))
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
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "meta").Logger()
	// Some parts of messagix log with the default logger.
	zerolog.DefaultContextLogger = &log
	filtrerBruitMessagix(os.Stderr)

	ctx, cancel := context.WithCancel(log.WithContext(context.Background()))
	defer cancel()
	entree := bufio.NewScanner(os.Stdin)
	if serviceName() == "messenger" {
		lecteur, sortie := mcDemarrer(serviceName(), dataDir(), mediaDir())
		entree = bufio.NewScanner(lecteur)
		out = json.NewEncoder(sortie)
	}
	p := newPont(ctx)
	emit("hello", map[string]any{"version": 1, "service": serviceName()})
	if err := p.openStore(); err != nil {
		log.Err(err).Msg("base de données")
		emitErr("store", fmt.Errorf("base de données Messenger illisible : %w", err))
		emitState("unpaired")
	} else {
		go p.start()
	}

	in := entree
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
			emitErr(cmd.Cmd, fmt.Errorf("le pont Messenger n'a pas pu ouvrir sa base de données"))
			continue
		}
		switch cmd.Cmd {
		case "login":
			go p.login(cmd)
		case "pair", "google":
			emitErr(cmd.Cmd, fmt.Errorf("Messenger se connecte avec la fenêtre de connexion (commande « login »)"))
		case "conversations":
			n := cmd.Count
			if n <= 0 {
				n = 50
			}
			go p.listConversations(int(n), cmd.Folder == "archive")
		case "messages":
			if cmd.Before == "" && cmd.BeforeT == 0 {
				go p.vueChiffree(cmd.Conv, cmd.Auto)
			}
			go p.messages(cmd)
		case "react":
			go p.sendReaction(cmd)
		case "send":
			go p.vueChiffree(cmd.Conv, cmd.Auto)
			go p.send(cmd)
		case "send_media":
			go p.vueChiffree(cmd.Conv, cmd.Auto)
			go p.sendMedia(cmd)
		case "read":
			go p.vueChiffree(cmd.Conv, cmd.Auto)
			go p.markRead(cmd)
		case "delete":
			go p.deleteConv(cmd)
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
		case "history_pin":
			go p.historyPIN(cmd.Pin)
		case "presence":
			p.setPresence(cmd.On)
		case "stories":
			p.setStories(cmd.On)
		case "note_set":
			go p.notes.set(p.ctx, cmd.Text, cmd.Audience, cmd.Source, cmd.Req, p.estPret())
		case "note_clear":
			go p.notes.clear(p.ctx, cmd.Source, cmd.Req, p.estPret())
		case "unpair", "logout":
			go p.unpair()
		default:
			emitErr("cmd", fmt.Errorf("commande inconnue : %q", cmd.Cmd))
		}
	}
	// « quit » or the interface is gone: we shut down cleanly.
	p.shutdown()
}
