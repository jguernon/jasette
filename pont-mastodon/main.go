// Jasette — the Mastodon bridge (direct messages only).
//
// Sibling of the Bluesky and Discord bridges: a windowless program that
// the UI launches and talks to in JSON, one line per message:
//   - standard input: the UI's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error. Never a token, a code or a secret.
//
// Mastodon (and compatible servers: GoToSocial, Akkoma…) needs no library:
// plain REST over HTTPS (api.go), Server-Sent Events for live news
// (flux.go). A "direct message" is a status with visibility "direct"; the
// server groups them into conversations (/api/v1/conversations), one per
// thread. Jasette shows those conversations and nothing else (no home
// timeline, no public posts).
//
// Mastodon-specific:
//
//   - login (OAuth 2, authorization code, out-of-band, PKCE S256; oauth.go):
//     {"cmd":"login","server":"mastodon.social"} → the bridge registers the
//     "Jasette" application on that instance (once per instance, kept in
//     apps.json), state pairing, then
//     {"ev":"login_step","step":"oauth","url":"https://…/oauth/authorize?…","server":"mastodon.social"}.
//     The UI opens that address (connexion/jasette-connexion-mastodon.py on
//     desktop, a WebView on Android): the user logs in on their instance and
//     authorizes Jasette; the instance then shows the code on
//     /oauth/authorize/native?code=…, which the window reads.
//     {"cmd":"login_code","code":"…"} (or the whole native page address)
//     → paired, account, state ready. Failure: error (where: login or
//     login_code) and state unpaired.
//   - ids: a conversation is Mastodon's conversation id; a message is
//     the status id. A conversation started from Jasette ("new",
//     "create_group") first has the local id "nouveau:<account id>[,<id>…]"
//     until its first message: then "deleted" for the local id and
//     "conversation" (open) for the real one.
//   - history: the thread of the conversation's last status
//     (/api/v1/statuses/:id/context), direct statuses only, in one go.
//   - reactions: a favourite is shown as ❤️. "react" with any emoji
//     favourites the status; with an empty emoji, unfavourites it.
//   - "edit" and "retirer" (pont-irc/SALONS.md §7): PUT and DELETE of my
//     status.
//   - "delete": removes the conversation at Mastodon (its statuses stay).
//   - no channels: serveurs_salons, chercher_salons, rejoindre_salon and
//     quitter_salon answer error with code "non_pris_en_charge".
//   - no archives at Mastodon: Jasette keeps them itself (marks).
//
// No command marks a conversation as read, except "read"
// (POST /api/v1/conversations/:id/read).
//
// All state is kept in <data>/mastodon/ (folder 700, files 600):
//   - apps.json   : the client id and secret of the application registered on
//     each instance (they identify Jasette, not the user);
//   - session.json: the instance, the account and its access token;
//   - statuts.json: which conversation each known status belongs to
//     (bounded), to place reactions and favourites after a restart.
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
	FromMe bool   `json:"from_me"`
	Sender string `json:"sender"`
	Time   int64  `json:"time"` // milliseconds
	Status string `json:"status"`
	Kind   string `json:"kind"` // "mastodon"
	TmpID  string `json:"tmp_id,omitempty"`

	Attachments []Attachment `json:"attachments,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`

	// The status this one answers (inside the same thread).
	ReplyTo string `json:"reply_to,omitempty"`
	// Edited at least once (pont-irc/SALONS.md §7).
	Edited bool `json:"edited,omitempty"`
	// The author's Mastodon account id (groups).
	SenderID string `json:"sender_id,omitempty"`
}

type Attachment struct {
	MediaID string `json:"media_id"`
	Key     []byte `json:"key"` // base64 in the JSON: a cleJSON (media.go)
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
	// The person's Mastodon account id; empty when only the count is known.
	Actor string `json:"actor"`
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
	Number  string   `json:"number"`
	Folder  string   `json:"folder"`
	Key     []byte   `json:"key"`
	Mime    string   `json:"mime"`
	Full    bool     `json:"full"`
	ReplyTo string   `json:"reply_to"`
	ID      string   `json:"id"`
	Emoji   string   `json:"emoji"`
	Server  string   `json:"server"`
	Code    string   `json:"code"`
	Members []string `json:"members"`
	Name    string   `json:"name"`
	Req     string   `json:"req"`
	Source  string   `json:"source"`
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

// The service served by this bridge: always Mastodon.
func serviceName() string { return "mastodon" }

// Everything specific to the service: <data>/mastodon (700).
func mdDir() string {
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
	case strings.Contains(mime, "webm"):
		return ".webm"
	case strings.Contains(mime, "ogg"), strings.Contains(mime, "opus"):
		return ".ogg"
	case strings.Contains(mime, "mpeg") && strings.HasPrefix(mime, "audio/"):
		return ".mp3"
	}
	if exts, _ := mimepkg.ExtensionsByType(mime); len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}

// File name derived from an id. Prefixed "md:" so it never
// collides with other bridges' files (same media folder).
func hashName(id string) string {
	h := sha256.Sum256([]byte("md:" + id))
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

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return writeWhole(path, b)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func main() {
	zerolog.TimeFieldFormat = time.RFC3339
	level := zerolog.InfoLevel
	if os.Getenv("JASETTE_DEBUG") != "" {
		level = zerolog.DebugLevel
	}
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "mastodon").Logger()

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

func (p *Pont) dispatch(cmd Cmd) {
	switch cmd.Cmd {
	case "login":
		go p.login(firstOf(cmd.Server, cmd.Number))
	case "login_code":
		go p.loginCode(cmd.Code)
	case "pair", "pair_phone", "google", "login_password", "api":
		emitErr(cmd.Cmd, fmt.Errorf("Mastodon se connecte par son instance (« login » avec « server », puis « login_code »)"))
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
	case "delete":
		go p.deleteConv(cmd)
	case "serveurs_salons", "chercher_salons", "rejoindre_salon", "quitter_salon":
		emit("error", map[string]any{"where": cmd.Cmd, "code": "non_pris_en_charge", "req": cmd.Req,
			"text": "Mastodon n'a pas de salons : seulement des messages directs"})
	case "note_set", "note_clear":
		emit("note_result", map[string]any{"op": cmd.Cmd, "ok": false, "req": cmd.Req, "error": "Mastodon : pas de note dans Jasette"})
	case "typing", "presence":
		// Mastodon has neither « typing » nor presence.
	case "archive":
		emitErr(cmd.Cmd, fmt.Errorf("Mastodon : pas d'archives (celles de Jasette s'en chargent)"))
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
