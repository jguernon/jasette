// Jasette — the Matrix bridge (any homeserver: matrix.org, a company's
// Synapse, Conduit, Dendrite…).
//
// Sibling of the WhatsApp, Signal, Telegram, Bluesky, Discord and Reddit
// bridges: a windowless program that the UI launches and talks to in JSON,
// one line per message:
//   - standard input: the UI's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error. Never a password, a token or a key.
//
// The bridge is an ordinary Matrix client (mautrix-go): /sync for live
// events, /messages for history, authenticated media (/_matrix/client/v1/
// media) for files. End-to-end encryption (Olm/Megolm) uses mautrix's
// crypto package in pure Go (build tag « goolm »: see build.sh and
// exige_goolm.go), with its stores in an SQLite database (modernc, pure Go).
// It is one more device of the account (« Jasette »).
//
// Events and commands are those of the other bridges: the UI uses the same
// code for all. Matrix-specific:
//
//   - login:
//     {"cmd":"login","server":"matrix.org","user":"@jo:matrix.org",
//     "password":"…"} (« number » is accepted for « user »; « server » may be
//     left out when « user » is a full Matrix id; .well-known is followed).
//     {"cmd":"login","server":"matrix.org","login_token":"…"}: single
//     sign-on, the token from connexion/jasette-connexion-matrix.py.
//     Success: paired, account, state ready. Failure: error (where: login)
//     and state unpaired.
//   - encryption: {"ev":"chiffrement","needs_key":bool,"verified":bool}
//     (sent at ready, replayable). {"cmd":"cle_recuperation","key":"EsT…"}:
//     the account's recovery key (security key): the bridge checks it
//     against secret storage (SSSS), cross-signs this device and restores the
//     server-side key backup, then answers {"ev":"cle_recuperation","ok":true}
//     or {"ev":"cle_recuperation","ok":false,"error":"…"}. An event that
//     cannot be decrypted shows « 🔒 Message chiffré pas encore lisible »,
//     then, if the key never comes, « 🔒 Message chiffré illisible (clé
//     manquante) » with system « undecryptable ».
//   - ids: the room's (« !abc:matrix.org »); a message: its event id
//     (« $… »). Attachments: media_id = the mxc:// URI, key = the
//     EncryptedFileInfo JSON for an encrypted file (otherwise empty).
//   - direct chats (m.direct) and small private rooms stay in the inbox;
//     rooms in a space, public rooms and rooms of more than 50 people are
//     large spaces (PROTOCOLE.md §5.13): kind « room », parent = the
//     top-level space's room id (section = the sub-space's name), or
//     « hs:<server> » outside any space. Spaces are not conversations.
//   - invitations: request:true; {"cmd":"accept","conv":…} joins,
//     {"cmd":"ignore","conv":…} declines (leave + forget).
//   - channel directory (pont-irc/SALONS.md): serveurs_salons,
//     chercher_salons (/publicRooms, at most one request per second),
//     rejoindre_salon (room id or #alias:server), quitter_salon (leave and
//     forget).
//   - edit (m.replace) and retirer (redaction) of my messages; received
//     edits carry « edited »: true.
//   - read receipts: only on « read »; typing and presence are never sent.
//   - no archives on Matrix: Jasette keeps them itself (marks).
//
// All state is kept in <data>/matrix/ (folder 700, files 600):
//   - session.json: homeserver address, Matrix id, access token, device id,
//     the crypto store's pickle key, whether this device is verified;
//   - matrix.db   : SQLite, the crypto store (Olm account, Megolm sessions,
//     device lists) and the state store (members, encryption), plus the
//     /sync resume token;
//   - salons.json : what the bridge knows about each room (name, kind,
//     spaces, last message), since /sync only sends what changes.
//
// Messages are not kept on disk: the homeserver keeps the history.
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

	// An invitation not yet accepted.
	Request bool `json:"request,omitempty"`

	// A room in the Groups tab (PROTOCOLE.md §5.13, pont-irc/SALONS.md §1).
	Large      bool   `json:"large,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Parent     string `json:"parent,omitempty"`
	ParentName string `json:"parent_name,omitempty"`
	Section    string `json:"section,omitempty"`
	Mentions   int    `json:"mentions,omitempty"`
}

type Message struct {
	ID   string `json:"id"`
	Conv string `json:"conv"`
	Text string `json:"text"`
	// A known service message ("deleted", "undecryptable"…): the client
	// shows its text in its own language (PROTOCOLE.md §5.14).
	System string `json:"system,omitempty"`
	FromMe bool   `json:"from_me"`
	Sender string `json:"sender"`
	Time   int64  `json:"time"` // milliseconds
	Status string `json:"status"`
	Kind   string `json:"kind"` // "matrix" or "admin"
	TmpID  string `json:"tmp_id,omitempty"`

	Attachments []Attachment `json:"attachments,omitempty"`
	Reactions   []Reaction   `json:"reactions,omitempty"`

	// The quoted message; the quoted text is also at the head of "text".
	ReplyTo   string `json:"reply_to,omitempty"`
	ReplyText string `json:"reply_text,omitempty"`

	// Edited (m.replace) at least once.
	Edited bool `json:"edited,omitempty"`

	// The message mentions me, or replies to one of mine (§5.13).
	MentionsMe bool `json:"mentions_me,omitempty"`
	ReplyToMe  bool `json:"reply_to_me,omitempty"`

	// The author's Matrix id (groups and rooms).
	SenderID string `json:"sender_id,omitempty"`

	// Not sent: the provisional « not yet readable » state of an encrypted
	// event (a later decryption replaces it).
	enAttente bool
	// Not sent: the quote taken from a reply's fallback (« > <@a:b> text »),
	// for when the quoted event isn't in memory.
	citeRepli string
}

type Attachment struct {
	MediaID string `json:"media_id"`      // the mxc:// URI
	Key     []byte `json:"key,omitempty"` // EncryptedFileInfo JSON (encrypted file), never null when set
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
	Actor  string `json:"actor"` // the person's Matrix id
}

type Cmd struct {
	CallCommand
	Cmd     string `json:"cmd"`
	Conv    string `json:"conv"`
	Text    string `json:"text"`
	Count   int64  `json:"count"`
	Limit   int64  `json:"limit"`
	Before  string `json:"before"`
	Msg     string `json:"msg"`
	TmpID   string `json:"tmp_id"`
	MediaID string `json:"media_id"`
	Path    string `json:"path"`
	Mime    string `json:"mime"`
	// download: the attachment key (base64 string, as the bridge gave it);
	// cle_recuperation: the recovery key (plain string). Raw, decoded by
	// cleBrute / cleTexte.
	Key     json.RawMessage `json:"key"`
	Full    bool            `json:"full"`
	Folder  string          `json:"folder"`
	On      bool            `json:"on"`
	ReplyTo string          `json:"reply_to"`
	ID      string          `json:"id"`
	Emoji   string          `json:"emoji"`
	Number  string          `json:"number"`
	Name    string          `json:"name"`

	// Login.
	Server     string `json:"server"`
	User       string `json:"user"`
	Password   string `json:"password"`
	LoginToken string `json:"login_token"`

	// cle_recuperation: the recovery key may also come as « recovery_key ».
	RecoveryKey string `json:"recovery_key"`

	// Channel directory (pont-irc/SALONS.md).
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

// The service this bridge serves: always Matrix.
func serviceName() string { return "matrix" }

// Everything specific to the service: <data>/matrix (700).
func mxDir() string {
	d := filepath.Join(dataDir(), serviceName())
	_ = os.MkdirAll(d, 0o700)
	_ = os.Chmod(d, 0o700)
	return d
}

// Downloaded photos and files: JASETTE_MEDIA, otherwise <data>/media.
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
	case strings.Contains(mime, "pdf"):
		return ".pdf"
	}
	if exts, _ := mimepkg.ExtensionsByType(mime); len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
}

// File name derived from an id. Prefixed « mx: » so it never collides with
// other bridges' files (same media folder).
func hashName(id string) string {
	h := sha256.Sum256([]byte("mx:" + id))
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

func main() {
	zerolog.TimeFieldFormat = time.RFC3339
	level := zerolog.InfoLevel
	if os.Getenv("JASETTE_DEBUG") != "" {
		level = zerolog.DebugLevel
	}
	log = zerolog.New(zerolog.ConsoleWriter{Out: os.Stderr, NoColor: true}).Level(level).With().Timestamp().Str("pont", "matrix").Logger()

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
		p.commande(cmd)
	}
	// "quit" or the UI is gone: we shut down cleanly.
	p.shutdown()
}

// commande: dispatches one command (each in its own goroutine, except the
// trivial ones).
func (p *Pont) commande(cmd Cmd) {
	switch cmd.Cmd {
	case "call":
		p.callCommand(cmd)
	case "login":
		go p.login(cmd)
	case "pair", "pair_phone", "google", "login_code", "login_password", "api":
		emitErr(cmd.Cmd, fmt.Errorf("Matrix se connecte par identifiant et mot de passe, ou par authentification unique (« login »)"))
	case "cle_recuperation":
		go p.cleRecuperation(firstOf(cmd.RecoveryKey, cmd.cleTexte(), cmd.Text))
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
	case "accept":
		go p.acceptInvite(cmd)
	case "ignore":
		go p.ignoreInvite(cmd)
	case "new":
		go p.newChat(cmd)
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
	case "create_group":
		emitErr(cmd.Cmd, fmt.Errorf("Matrix : créez le salon dans Element, il apparaîtra ici"))
	case "typing", "presence":
		// Jasette never announces « écrit… » or presence on our behalf.
	case "note_set", "note_clear":
		emit("note_result", map[string]any{"op": cmd.Cmd, "ok": false, "error": "Matrix n'a pas de note ni de statut", "req": cmd.Req})
	case "archive", "delete":
		emitErr(cmd.Cmd, fmt.Errorf("Matrix : pas d'archives ni de suppression de conversation (celles de Jasette s'en chargent ; « quitter_salon » quitte un salon)"))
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

// cleTexte: « key » as a plain string (the recovery key).
func (c Cmd) cleTexte() string {
	var s string
	if json.Unmarshal(c.Key, &s) != nil {
		return ""
	}
	return s
}

// cleBrute: « key » as bytes (base64 in the JSON, like the bridge sent it).
func (c Cmd) cleBrute() []byte {
	var b []byte
	if json.Unmarshal(c.Key, &b) != nil {
		return nil
	}
	return b
}
