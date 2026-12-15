// Jasette — the Zulip bridge (streams, topics, direct messages).
//
// Sibling of the Bluesky and Discord bridges: a windowless program that the
// UI launches and talks to in JSON, one line per message:
//   - standard input: the UI's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error. Never the API key, never a password.
//
// Zulip needs no library: its REST API (https://zulip.com/api/) with HTTP
// basic authentication (email:API key), and its event queue (POST
// /api/v1/register, then long polling of GET /api/v1/events) for live news.
//
// How Zulip maps into Jasette:
//
//   - a stream (« channel » in recent Zulip) is a **parent** (PROTOCOLE.md
//     §5.13): id "s<stream_id>", name "#<stream>";
//   - each **topic** of a stream is one conversation, id
//     "t<stream_id>:<topic>", large, kind "topic", parent "s<stream_id>".
//     Why per topic rather than per stream: a topic is Zulip's own unit of
//     conversation (unread counts, « mark as read », replies and
//     notifications are per topic; the web and mobile apps open a topic,
//     not a stream), and the Channels tab already groups children under a
//     parent row: stream → topics is exactly Discord's server → channels.
//     A conversation per stream would mix unrelated threads and would need
//     a topic picker on every send. Cap: the 15 most recent topics per
//     stream and 400 topic conversations in all (older topics come back
//     with a new message, or through "new");
//   - direct messages: id "d<user ids of the others, ascending, joined by
//     ','>" ("d42" with one person, "d42,57" for a group DM; "d<my id>" for
//     notes to self). They go to the inbox (not large).
//   - a message: its Zulip id (a decimal integer, as a string).
//
// Zulip-specific commands and fields:
//
//   - login: {"cmd":"login","server":"https://chat.example.org",
//     "email":"…","api_key":"…"} (API key from Zulip: Settings > Account &
//     privacy > API key), or with "password" instead of "api_key": the
//     bridge exchanges it once (POST /api/v1/fetch_api_key) and never keeps
//     it. → paired, account, state ready; or error (where: login) and state
//     unpaired. https only.
//   - new: {"cmd":"new","number":"<user id or email>[,<another>…]"} opens
//     the direct conversation; {"cmd":"new","conv":"s12","text":"topic"}
//     opens (locally) the topic conversation "t12:topic", to write a first
//     message in it.
//   - create_group: {"members":["42","57"]} opens the group DM "d42,57"
//     (Zulip creates it with the first message; the name is ignored).
//   - edit {"conv","id","text"} and retirer {"conv","id"}: pont-irc/SALONS.md §7.
//   - serveurs_salons, chercher_salons, rejoindre_salon, quitter_salon:
//     pont-irc/SALONS.md (the organisation's streams; joining = subscribing).
//   - read: marks the conversation's unread messages as read (POST
//     /messages/flags), only on this command.
//   - no notes, no archives, no conversation deletion at Zulip: refused (the
//     UI's own marks do that); typing and presence are never sent.
//
// All state is kept in <data>/zulip/ (folder 700, files 600):
//   - session.json: the server address, the email, the API key and my id;
//   - masques.json: the topics hidden by quitter_salon (until a new message).
//
// Messages are not kept on disk: Zulip keeps the history.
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

	// Topic of a stream (PROTOCOLE.md §5.13): large space in the Groups tab.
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
	FromMe bool   `json:"from_me"`
	Sender string `json:"sender"`
	Time   int64  `json:"time"` // milliseconds
	Status string `json:"status"`
	Kind   string `json:"kind"` // "zulip"
	TmpID  string `json:"tmp_id,omitempty"`
	Edited bool   `json:"edited,omitempty"`

	Attachments []Attachment `json:"attachments,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`

	// The quoted message; the quoted text is also at the head of "text".
	ReplyTo   string `json:"reply_to,omitempty"`
	ReplyText string `json:"reply_text,omitempty"`

	MentionsMe bool `json:"mentions_me,omitempty"`
	ReplyToMe  bool `json:"reply_to_me,omitempty"`

	// The author's Zulip user id (topics and group DMs).
	SenderID string `json:"sender_id,omitempty"`
}

type Attachment struct {
	MediaID string `json:"media_id"` // the "/user_uploads/…" path
	Mime    string `json:"mime"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
}

type Reaction struct {
	Emoji  string `json:"emoji"`
	Sender string `json:"sender"`
	FromMe bool   `json:"from_me"`
	Actor  string `json:"actor"` // the person's Zulip id
}

type Cmd struct {
	Cmd     string   `json:"cmd"`
	Conv    string   `json:"conv"`
	Text    string   `json:"text"`
	Count   int64    `json:"count"`
	Limit   int64    `json:"limit"`
	Before  string   `json:"before"`
	TmpID   string   `json:"tmp_id"`
	MediaID string   `json:"media_id"`
	Path    string   `json:"path"`
	Mime    string   `json:"mime"`
	Number  string   `json:"number"`
	Folder  string   `json:"folder"`
	Full    bool     `json:"full"`
	ReplyTo string   `json:"reply_to"`
	ID      string   `json:"id"`
	Emoji   string   `json:"emoji"`
	Members []string `json:"members"`
	Name    string   `json:"name"`
	// login
	Server   string `json:"server"`
	Email    string `json:"email"`
	APIKey   string `json:"api_key"`
	Password string `json:"password"`
	// SALONS.md
	Cursor string `json:"cursor"`
	Req    string `json:"req"`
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

// The service served by this bridge: always Zulip.
func serviceName() string { return "zulip" }

// Everything specific to the service: <data>/zulip (700).
func zuDir() string {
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
	case strings.Contains(mime, "pdf"):
		return ".pdf"
	}
	if exts, _ := mimepkg.ExtensionsByType(mime); len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}

// File name derived from an id. Prefixed "zu:" so it never collides with
// other bridges' files (same media folder).
func hashName(id string) string {
	h := sha256.Sum256([]byte("zu:" + id))
	return hex.EncodeToString(h[:12])
}

// Writes a whole file (0600), then renames it: never a half-written file.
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
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "zulip").Logger()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Several accounts (comptes.go): this one's commands and events.
	entree, sortie := mcDemarrer(serviceName(), dataDir(), mediaDir())
	out = json.NewEncoder(sortie)
	p := newPont(ctx)
	emit("hello", map[string]any{"version": 1, "service": serviceName()})
	go p.start()

	in := bufio.NewScanner(entree)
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

// dispatch: one command, on its own goroutine when it talks to Zulip.
func (p *Pont) dispatch(cmd Cmd) {
	switch cmd.Cmd {
	case "login":
		go p.login(cmd)
	case "pair", "pair_phone", "google", "login_code", "login_password", "api":
		emitErr(cmd.Cmd, fmt.Errorf("Zulip se connecte avec l'adresse du serveur, le courriel et la clé d'API (« login »)"))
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
	case "edit":
		go p.edit(cmd)
	case "retirer":
		go p.retirer(cmd)
	case "read":
		go p.markRead(cmd)
	case "download":
		go p.download(cmd)
	case "new":
		go p.newChat(cmd)
	case "create_group":
		go p.createGroup(cmd)
	case "search":
		go p.search(strings.TrimSpace(cmd.Text))
	case "search_messages":
		go p.searchMessages(cmd.Text, int(cmd.Limit))
	case "serveurs_salons":
		go p.serveursSalons(cmd)
	case "chercher_salons":
		go p.chercherSalons(cmd)
	case "rejoindre_salon":
		go p.rejoindreSalon(cmd)
	case "quitter_salon":
		go p.quitterSalon(cmd)
	case "typing", "presence":
		// Jasette never announces « écrit… » nor presence on Zulip.
	case "note_set", "note_clear":
		emit("note_result", map[string]any{"op": cmd.Cmd, "ok": false, "error": "Zulip n'a pas de note ni de statut dans Jasette"})
	case "archive", "delete":
		emitErr(cmd.Cmd, fmt.Errorf("Zulip : pas d'archives ni de suppression de conversation (celles de Jasette s'en chargent)"))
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
