package main

// The « Claude » service: a bridge inside the server, with no process and no
// account. Claude (or any MCP client) writes to the user through the MCP tool
// `ecrire_dans_jasette` (mcp.go); the message arrives in a conversation named
// after the client (« Claude » for claude.ai, Claude Desktop, Claude Code),
// on every device, like a message from a contact. The user's replies stay
// in that conversation, where Claude reads them with `lire_messages`.
//
// It speaks the bridges' protocol (one JSON line per command and event)
// over in-memory pipes, so everything else (cache, replay, MCP lists,
// marks) treats it like any bridge. Ids: « y:<conv> » in clients.
//
// Kept in <data>/claude/fil.json (folder 700, file 600): the conversations
// and their last 500 messages.

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const (
	claudeMessagesMax = 500
	claudeTexteMax    = 8000
)

type messageClaude struct {
	Pieces   []pieceDot `json:"attachments,omitempty"`
	SourceIA string     `json:"source_ia,omitempty"`
	ID       string     `json:"id"`
	Conv     string     `json:"conv"`
	Text     string     `json:"text"`
	FromMe   bool       `json:"from_me"`
	Sender   string     `json:"sender"`
	Time     int64      `json:"time"`
	Status   string     `json:"status"`
	Kind     string     `json:"kind"`
	TmpID    string     `json:"tmp_id,omitempty"`
}

type convClaude struct {
	FilIA    string          `json:"fil_ia,omitempty"`
	Room     string          `json:"dot_room,omitempty"`
	Curseur  string          `json:"dot_cursor,omitempty"`
	Ajout    int64           `json:"ajout,omitempty"`
	SourceIA string          `json:"source_ia,omitempty"`
	Nom      string          `json:"nom"`
	NonLu    bool            `json:"non_lu"`
	Messages []messageClaude `json:"messages"`
}

type filClaude struct {
	relais  map[string]chan cmdClaude
	pretIA  map[string]bool
	dots    chan cmdClaude
	dotPret bool

	mu       sync.Mutex
	conv     map[string]*convClaude
	sortie   io.Writer
	muOut    sync.Mutex
	chemin   string
	dernierT int64
}

func dossierClaude() string { return filepath.Join(dataDir(), "claude") }

// idClaude: the conversation of an MCP client name. Every Claude client
// (claude.ai, « claude-ai », Claude Desktop, Claude Code…) shares « claude »;
// another client gets its own, from its name.
func idClaude(client string) (id, nom string) {
	client = strings.TrimSpace(client)
	bas := strings.ToLower(client)
	if client == "" {
		return "ia", "IA"
	}
	if strings.Contains(bas, "claude") || strings.Contains(bas, "anthropic") {
		return "claude", "Claude"
	}
	// The other assistants, whatever their app calls itself (« grok-cli »,
	// « openai-mcp », « codex-mcp-client », « gemini-cli-mcp-client »):
	// one conversation each, which the apps show with that assistant's mark.
	for _, a := range []struct {
		mots    []string
		id, nom string
	}{
		{[]string{"grok", "xai"}, "grok", "Grok"},
		{[]string{"chatgpt", "openai", "codex"}, "chatgpt", "ChatGPT"},
		{[]string{"gemini", "antigravity"}, "gemini", "Gemini"},
	} {
		for _, m := range a.mots {
			if strings.Contains(bas, m) {
				return a.id, a.nom
			}
		}
	}
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(client)) {
		if b.Len() >= 40 {
			break
		}
		switch {
		case unicode.Is(unicode.Mn, r):
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	id = strings.Trim(b.String(), "-")
	if id == "" {
		return "ia", "IA"
	}
	nom = client
	if len([]rune(nom)) > 60 {
		nom = string([]rune(nom)[:60])
	}
	return id, nom
}

func chargerFilClaude(dossier string) *filClaude {
	f := &filClaude{conv: map[string]*convClaude{}, chemin: filepath.Join(dossier, "fil.json")}
	if b, err := os.ReadFile(f.chemin); err == nil {
		if err := json.Unmarshal(b, &f.conv); err != nil {
			logf("[claude] fil.json illisible : %v", err)
			f.conv = map[string]*convClaude{}
		}
	}
	for id, c := range f.conv {
		if c == nil {
			delete(f.conv, id)
		}
	}
	return f
}

// sauver: under f.mu.
func (f *filClaude) sauver() error {
	b, err := json.Marshal(f.conv)
	if err == nil {
		_ = os.MkdirAll(filepath.Dir(f.chemin), 0o700)
		err = ecrireAtomique(f.chemin, b)
	}
	if err != nil {
		logf("[claude] fil.json : %v", err)
	}
	return err
}

func (f *filClaude) emit(ev string, champs map[string]any) {
	if champs == nil {
		champs = map[string]any{}
	}
	champs["ev"] = ev
	b, _ := json.Marshal(champs)
	f.muOut.Lock()
	defer f.muOut.Unlock()
	_, _ = f.sortie.Write(append(b, '\n'))
}

// horodater: a strictly increasing time (ms), so ids and order never collide.
func (f *filClaude) horodater() int64 {
	t := time.Now().UnixMilli()
	if t <= f.dernierT {
		t = f.dernierT + 1
	}
	f.dernierT = t
	return t
}

// item: a conversation as the bridges list it. Under f.mu.
func (f *filClaude) item(id string) map[string]any {
	c := f.conv[id]
	nom := nomAssistant(id, c.Nom)
	it := map[string]any{
		"id": id, "name": nom, "preview": "", "from_me": false, "time": int64(0), "unread": c.NonLu,
		"group": false, "rcs": false, "color": "#d97757", "members": []string{nom}, "read_only": false,
		"archived": false, "e2ee": false,
	}
	if c.SourceIA != "" {
		it["source_ia"] = c.SourceIA
	}
	if n := len(c.Messages); n > 0 {
		m := c.Messages[n-1]
		it["preview"], it["from_me"], it["time"] = apercuClaude(m.Text), m.FromMe, m.Time
	}
	if c.Ajout > it["time"].(int64) {
		it["time"] = c.Ajout
	}
	if strings.HasPrefix(id, "assistant:") && !f.pretIA[id] && !(id == filDot && f.dotPret) {
		it["read_only"] = true
		if id == filDot {
			it["preview"] = "Connexion requise"
		} else {
			it["preview"] = "Application externe"
		}
	}
	return it
}

func apercuClaude(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 160 {
		s = string(r[:160]) + "…"
	}
	return s
}

// liste: under f.mu, most recent first.
func (f *filClaude) liste() []map[string]any {
	l := make([]map[string]any, 0, len(f.conv))
	for id := range f.conv {
		l = append(l, f.item(id))
	}
	sort.Slice(l, func(i, j int) bool {
		ti, tj := l[i]["time"].(int64), l[j]["time"].(int64)
		if ti != tj {
			return ti > tj
		}
		return l[i]["id"].(string) < l[j]["id"].(string)
	})
	return l
}

// ajouter: under f.mu; keeps the last claudeMessagesMax.
func (f *filClaude) ajouter(id, nom string, m messageClaude) {
	c := f.conv[id]
	if c == nil {
		c = &convClaude{Nom: nom}
		f.conv[id] = c
	}
	if nom != "" {
		c.Nom = nom
	}
	c.Messages = append(c.Messages, m)
	if n := len(c.Messages); n > claudeMessagesMax {
		c.Messages = append([]messageClaude(nil), c.Messages[n-claudeMessagesMax:]...)
	}
	if !m.FromMe {
		c.SourceIA = m.SourceIA
		c.NonLu = true
	}
}

type cmdClaude struct {
	resultatMenu chan bool
	MediaID      string          `json:"media_id"`
	Session      json.RawMessage `json:"session,omitempty"`

	SourceIA string `json:"source_ia,omitempty"`
	Cmd      string `json:"cmd"`
	Conv     string `json:"conv"`
	Text     string `json:"text"`
	Nom      string `json:"nom"`
	TmpID    string `json:"tmp_id"`
	Folder   string `json:"folder"`
	Count    int    `json:"count"`
	Before   string `json:"before"`
}

// pontClaude runs the bridge: commands on entree, events on sortie, until
// entree closes.
func pontClaude(entree io.Reader, sortie io.Writer, dossier string) {
	f := chargerFilClaude(dossier)
	f.sortie = sortie
	f.emit("hello", map[string]any{"version": 1, "service": "claude"})
	f.emit("account", map[string]any{"service": "claude", "name": "Claude", "id": "claude", "email": ""})
	f.emit("state", map[string]any{"state": "ready"})
	f.mu.Lock()
	l := f.liste()
	f.mu.Unlock()
	f.emit("conversations", map[string]any{"items": l})

	stopRelais := f.demarrerRelais()
	defer stopRelais()
	arret := f.demarrerDot()
	defer arret()
	lu := bufio.NewScanner(entree)
	lu.Buffer(make([]byte, 1<<20), 1<<20)
	for lu.Scan() {
		var c cmdClaude
		if json.Unmarshal(lu.Bytes(), &c) != nil {
			f.emit("error", map[string]any{"where": "cmd", "text": "commande illisible"})
			continue
		}
		f.commande(c)
	}
}

func (f *filClaude) commande(c cmdClaude) {
	if ch := f.relais[c.Conv]; c.Cmd == "send" && ch != nil {
		select {
		case ch <- c:
		default:
			f.recuIA(c, false)
		}
		return
	}
	if (c.Cmd == "send" && c.Conv == filDot) || c.Cmd == "dots_login" || c.Cmd == "dots_logout" {
		select {
		case f.dots <- c:
		default:
			f.refusDot(c)
		}
		return
	}
	switch c.Cmd {
	case "download":
		f.telechargerDot(c.MediaID)
	case "assistant_add":
		f.ajouterAssistant(c.Conv)
	case "conversations":
		if c.Folder == "archive" {
			f.emit("conversations", map[string]any{"items": []any{}, "folder": "archive"})
			return
		}
		f.mu.Lock()
		l := f.liste()
		f.mu.Unlock()
		f.emit("conversations", map[string]any{"items": l})
	case "messages":
		f.messages(c)
	case "send":
		f.envoyer(c)
	case "deposer":
		if !strings.HasPrefix(c.Conv, "assistant:") {
			f.deposer(c)
		}
	case "read":
		f.mu.Lock()
		cv := f.conv[c.Conv]
		var it map[string]any
		if cv != nil && cv.NonLu {
			cv.NonLu = false
			f.sauver()
			it = f.item(c.Conv)
		}
		f.mu.Unlock()
		if it != nil {
			f.emit("conversation", map[string]any{"item": it})
		}
	case "delete":
		if c.Conv == filDot {
			return
		}
		// Clients put conversations in Jasette's trash instead; a direct
		// delete forgets the conversation here.
		f.mu.Lock()
		_, ok := f.conv[c.Conv]
		if ok {
			delete(f.conv, c.Conv)
			f.sauver()
		}
		f.mu.Unlock()
		if ok {
			f.emit("deleted", map[string]any{"conv": c.Conv})
		}
	case "typing", "presence", "archive", "note_set", "note_clear", "search", "login", "logout", "unpair":
		// Nothing to do: no account, no presence, archives are Jasette's.
	default:
		f.emit("error", map[string]any{"where": c.Cmd, "text": "Claude : non offert / not available"})
	}
}

func (f *filClaude) messages(c cmdClaude) {
	n := c.Count
	if n <= 0 || n > 200 {
		n = 50
	}
	f.mu.Lock()
	var tous []messageClaude
	if cv := f.conv[c.Conv]; cv != nil {
		tous = cv.Messages
	}
	fin := len(tous)
	if c.Before != "" {
		for i, m := range tous {
			if m.ID == c.Before {
				fin = i
				break
			}
		}
	}
	debut := max(0, fin-n)
	items := append([]messageClaude{}, tous[debut:fin]...)
	f.mu.Unlock()
	f.emit("messages", map[string]any{"conv": c.Conv, "items": items, "older": c.Before != "", "more": debut > 0})
}

// envoyer: the user's reply, kept for Claude to read.
func (f *filClaude) envoyer(c cmdClaude) {
	texte := strings.TrimSpace(c.Text)
	f.mu.Lock()
	cv := f.conv[c.Conv]
	if cv == nil || texte == "" || strings.HasPrefix(c.Conv, "assistant:") {
		f.mu.Unlock()
		f.emit("sent", map[string]any{"conv": c.Conv, "tmp_id": c.TmpID, "ok": false})
		return
	}
	if r := []rune(texte); len(r) > claudeTexteMax {
		texte = string(r[:claudeTexteMax])
	}
	t := f.horodater()
	m := messageClaude{ID: "y" + strconv.FormatInt(t, 10), Conv: c.Conv, Text: texte, FromMe: true, Time: t, Status: "sent", Kind: "claude", TmpID: c.TmpID}
	f.ajouter(c.Conv, "", m)
	cv.NonLu = false
	f.sauver()
	it := f.item(c.Conv)
	f.mu.Unlock()
	f.emit("sent", map[string]any{"conv": c.Conv, "tmp_id": c.TmpID, "ok": true})
	f.emit("message", map[string]any{"item": m})
	f.emit("conversation", map[string]any{"item": it})
}

// reponseClaude: a reply of the user, handed back to the MCP client.
type reponseClaude struct {
	Texte string `json:"texte"`
	Heure string `json:"heure"`
}

// reponsesDepuis: the user's replies after the client's last message
// (what it has not seen yet). Under f.mu.
func (f *filClaude) reponsesDepuis(id string) []reponseClaude {
	r := []reponseClaude{}
	cv := f.conv[id]
	if cv == nil {
		return r
	}
	i := len(cv.Messages)
	for i > 0 && cv.Messages[i-1].FromMe {
		i--
	}
	for _, m := range cv.Messages[i:] {
		r = append(r, reponseClaude{Texte: m.Text, Heure: time.UnixMilli(m.Time).Format(time.RFC3339)})
	}
	return r
}

// deposer: a message from the MCP client (« ecrire_dans_jasette »). With a
// tmp_id, a `sent` answers it first, with the user's replies it had not seen.
func (f *filClaude) deposer(c cmdClaude) {
	texte := strings.TrimSpace(c.Text)
	if texte == "" || c.Conv == "" {
		if c.TmpID != "" {
			f.emit("sent", map[string]any{"conv": c.Conv, "tmp_id": c.TmpID, "ok": false})
		}
		return
	}
	f.mu.Lock()
	reponses := f.reponsesDepuis(c.Conv)
	t := f.horodater()
	nom := c.Nom
	if nom == "" {
		nom = "IA"
	}
	m := messageClaude{SourceIA: c.SourceIA, ID: "y" + strconv.FormatInt(t, 10), Conv: c.Conv, Text: texte, Sender: nom, Time: t, Status: "received", Kind: "claude"}
	f.ajouter(c.Conv, nom, m)
	f.sauver()
	it := f.item(c.Conv)
	f.mu.Unlock()
	if c.TmpID != "" {
		f.emit("sent", map[string]any{"conv": c.Conv, "tmp_id": c.TmpID, "ok": true, "reponses": reponses})
	}
	f.emit("message", map[string]any{"item": m})
	f.emit("conversation", map[string]any{"item": it})
}

// executerInterne: Pont.executer for the bridge inside the server, over
// in-memory pipes; it returns when the bridge's input is closed.
func (p *Pont) executerInterne() error {
	// A process's pipe has a kernel buffer: a command written while the
	// caller holds srv.mu never waits for the bridge. The same here, with a
	// queue in front of the in-memory pipe.
	entreeL, tuyau := io.Pipe()
	entreeE := &fileEntree{c: make(chan []byte, 1024)}
	go func() {
		for b := range entreeE.c {
			if _, err := tuyau.Write(b); err != nil {
				break
			}
		}
		_ = tuyau.Close()
	}()
	sortieL, sortieE := io.Pipe()
	go func() {
		if p.demo {
			pontDemo(p.svc, entreeL, sortieE)
		} else {
			pontClaude(entreeL, sortieE, dossierClaude())
		}
		_ = sortieE.Close()
	}()
	logf("[%s] pont lancé (interne)", p.svc)
	p.muEntree.Lock()
	p.entree = entreeE
	p.premiere = nil
	p.muEntree.Unlock()
	lu := bufio.NewReader(sortieL)
	for {
		ligne, err := lu.ReadBytes('\n')
		if len(ligne) > 0 {
			p.recu(ligne)
		}
		if err != nil {
			break
		}
	}
	p.muEntree.Lock()
	p.entree = nil
	p.muEntree.Unlock()
	_ = entreeE.Close()
	return nil
}

// fileEntree: the internal bridge's input, never blocking the writer (a full
// queue refuses the command, as a dead bridge would).
type fileEntree struct {
	mu    sync.Mutex
	c     chan []byte
	ferme bool
}

func (f *fileEntree) Write(b []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ferme {
		return 0, io.ErrClosedPipe
	}
	select {
	case f.c <- append([]byte{}, b...):
		return len(b), nil
	default:
		return 0, errors.New("pont claude : file pleine")
	}
}

func (f *fileEntree) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.ferme {
		f.ferme = true
		close(f.c)
	}
	return nil
}
