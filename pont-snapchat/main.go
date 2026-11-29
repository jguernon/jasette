// Jasette — the Snapchat bridge (EXPERIMENTAL, direct messages only).
//
// Sibling of the other bridges: a windowless program that the interface (or
// jasette-serveur) launches and talks to in JSON, one line per message:
//   - standard input: the interface's commands ({"cmd": ...});
//   - standard output: replies and news ({"ev": ...}).
//
// Logs go to standard error. Never any cookie or token.
//
// Snapchat has no API for third parties: this bridge supervises a small Node
// helper (helper/, « snapchat-helper ») built on snapcap-native (MIT), which
// runs Snap's own web bundle and WASM (Fidelius end-to-end encryption) in a
// Node sandbox. Snap's terms forbid third-party clients: the account can be
// locked or banned. Hence the guards, all enforced HERE (not only in docs):
//
//   - the session never starts unless the login carries "accepte_risque":true
//     (the client shows the warning first; see INTEGRATION.md);
//   - cookie only (the login window's __Host-sc-a-auth-session), never a
//     password; the user's own User-Agent, from that same window;
//   - one session per account: one helper, one lock file per data folder;
//   - at least 1.5 s (plus randomness) between two calls that reach Snap;
//   - backfill once: the 20 most recent conversations × the 30 most recent
//     messages that the helper decrypts at start-up; never a history crawl;
//   - dedupe on (conversation, message);
//   - read receipts only on an explicit user « read », « typing » only when
//     the user types (never "auto"); no stories, no snaps, no reactions;
//   - any auth/attestation failure or « access temporarily disabled »: stop
//     at once, state relogin_required or locked (bilingual text), and NEVER
//     log in again by itself (a marker file blocks even the next launch).
//
// Events and commands are those of the other bridges, plus:
//   - login: {"cmd":"login","accepte_risque":true,"cookies":{
//     "__Host-sc-a-auth-session":"…", …, "jasette_user_agent":"Mozilla/5.0 …",
//     "jasette_cookie_hosts":"{\"__Host-sc-a-auth-session\":\"accounts.snapchat.com\",…}"}}
//   - states: connecting, pairing, ready, unpaired, and three new ones, each
//     with "reason" and a bilingual "text": locked, relogin_required,
//     unavailable (Node.js or the helper missing, Snap's web bundle not
//     downloadable or incompatible, another instance running).
//
// Snap's web bundle (JS + WASM) is downloaded from Snap's own servers at the
// first login, like a browser, never shipped (bundle.go).
//
// State in <data>/snapchat/ (folder 700, files 600):
//   - session.json     : User-Agent, risk accepted (when), backfill done
//   - snapcap.json     : snapcap's DataStore (cookies + Snap's web storage)
//   - cache.json       : known conversations and their recent messages
//   - arret.json       : present after a lock/auth failure: blocks any start
//   - bundle/          : Snap's web bundle (<version>/…, etat.json), 0700
//   - .verrou          : the one-instance lock
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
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
	Request  bool     `json:"request,omitempty"` // a friend request (amis.go)
}

type Message struct {
	ID       string `json:"id"`
	Conv     string `json:"conv"`
	Text     string `json:"text"`
	FromMe   bool   `json:"from_me"`
	Sender   string `json:"sender"`
	SenderID string `json:"sender_id,omitempty"`
	Time     int64  `json:"time"` // milliseconds
	Status   string `json:"status"`
	Kind     string `json:"kind"` // "snapchat"
	TmpID    string `json:"tmp_id,omitempty"`

	Attachments []Attachment `json:"attachments,omitempty"`
}

// Attachment: a received photo/video (PROTOCOLE.md attachments format).
// key: the helper's media reference (JSON, base64 in the JSON), echoed back
// by the client in `download`.
type Attachment struct {
	MediaID string `json:"media_id"` // <message id>#<rank>
	Key     []byte `json:"key"`
	Mime    string `json:"mime"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	W       int64  `json:"w"`
	H       int64  `json:"h"`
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
	Full    bool              `json:"full"`
	Path    string            `json:"path"`
	Mime    string            `json:"mime"`
	Folder  string            `json:"folder"`
	ID      string            `json:"id"`
	Number  string            `json:"number"` // `new`: a friend's user id (search result)
	Cookies map[string]string `json:"cookies"`
	Auto    bool              `json:"auto"`
	On      bool              `json:"on"`

	// The user saw and accepted the warning (unofficial client, lock risk).
	AccepteRisque bool `json:"accepte_risque"`
}

// ---- Output ----

var (
	outMu sync.Mutex
	out   = json.NewEncoder(os.Stdout)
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

// emitStop: one of the three experimental states, with a reason and a
// bilingual text the client shows as is.
func emitStop(state, reason, text string) {
	emit("state", map[string]any{"state": state, "reason": reason, "text": text})
}

func logf(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "%s [pont snapchat] %s\n", time.Now().Format(time.RFC3339), fmt.Sprintf(format, a...))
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

func serviceName() string { return "snapchat" }

// <data>/snapchat (700).
func scDir() string {
	d := filepath.Join(dataDir(), serviceName())
	_ = os.MkdirAll(d, 0o700)
	_ = os.Chmod(d, 0o700)
	return d
}

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := newPont(ctx, scDir())
	emit("hello", map[string]any{"version": 1, "service": serviceName(), "experimental": true})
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
	p.shutdown()
}

// dispatch: a command from the interface (each in its own goroutine).
func (p *Pont) dispatch(cmd Cmd) {
	switch cmd.Cmd {
	case "login":
		go p.login(cmd)
	case "pair", "pair_phone", "google", "login_code", "login_password", "api":
		emitErr(cmd.Cmd, fmt.Errorf("Snapchat se connecte par la fenêtre de web.snapchat.com (« login » avec ses cookies), jamais par mot de passe / Snapchat logs in through the web.snapchat.com window (cookies), never with a password"))
	case "conversations":
		go p.listConversations(cmd)
	case "messages":
		go p.messages(cmd)
	case "send":
		go p.send(cmd)
	case "send_media":
		go p.sendMedia(cmd)
	case "read":
		go p.markRead(cmd)
	case "typing":
		go p.typing(cmd)
	case "download":
		go p.download(cmd)
	case "search":
		go p.search(strings.TrimSpace(cmd.Text))
	case "search_messages":
		go p.searchMessages(cmd.Text, int(cmd.Limit))
	case "new":
		go p.newChat(cmd)
	case "accept":
		go p.accepterDemande(cmd)
	case "search_users":
		go p.chercherUtilisateurs(cmd)
	case "add_friend":
		go p.ajouterAmi(cmd)
	case "presence", "history_pin":
		// Nothing to follow; never any presence sent.
	case "note_set", "note_clear":
		emit("note_result", map[string]any{"op": cmd.Cmd, "ok": false, "error": "Snapchat : pas de note ni de statut ici / no notes or statuses"})
	case "react", "edit", "retirer", "archive", "delete", "create_group", "ignore",
		"stories", "story", "send_snap", "chercher_salons", "rejoindre_salon", "quitter_salon":
		emitErr(cmd.Cmd, fmt.Errorf("Snapchat (expérimental) : non pris en charge — faites-le dans Snapchat / Snapchat (experimental): not supported, use the Snapchat app"))
	case "unpair", "logout":
		go p.unpair()
	default:
		emitErr("cmd", fmt.Errorf("commande inconnue : %q", cmd.Cmd))
	}
}
