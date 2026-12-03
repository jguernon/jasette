package main

// The demo's simulated bridges (demo mode, demo.go): one per service of
// servicesDemo, inside the server like the Claude bridge (claude.go), over
// in-memory pipes, speaking the bridges' protocol. They serve the made-up
// conversations of demo_donnees.go and never touch the network.
//
// Sending works: the message is echoed (`message` + `sent`), then, a few
// seconds later, the other person « types » and answers with a short
// plausible reply. Reactions, read, edit, removal and deletion change the
// bridge's memory only. Everything goes back to the start when the bridge
// restarts: it stops by itself after a day (the server restarts it at once),
// so « today » stays today on a demo server left running.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"mime"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// dureePontDemo: the bridge starts again from scratch after this long.
var dureePontDemo = 24 * time.Hour

// Delays of the automatic reply (variables: the tests shorten them).
var (
	delaiFrappeDemo  = 1500 * time.Millisecond
	delaiReponseDemo = 3 * time.Second
)

type pontDemoEtat struct {
	svc        string
	fr         bool
	d          demoDonnees
	maintenant int64 // ms: the time the made-up times count back from

	mu     sync.Mutex
	convs  []*demoConv
	items  map[string][]map[string]any // conv → messages, oldest first
	envois int

	muOut  sync.Mutex
	sortie io.Writer
}

type cmdDemo struct {
	Cmd     string `json:"cmd"`
	Conv    string `json:"conv"`
	Text    string `json:"text"`
	TmpID   string `json:"tmp_id"`
	ReplyTo string `json:"reply_to"`
	Before  string `json:"before"`
	Count   int    `json:"count"`
	Limit   int    `json:"limit"`
	Folder  string `json:"folder"`
	MediaID string `json:"media_id"`
	Path    string `json:"path"`
	ID      string `json:"id"`
	Emoji   string `json:"emoji"`
	Auto    bool   `json:"auto"`
}

// pontDemo runs the bridge of `svc`: commands on entree, events on sortie,
// until entree closes or dureePontDemo has passed.
func pontDemo(svc string, entree io.Reader, sortie io.Writer) {
	p := nouveauPontDemo(svc, langueDemo == "fr", time.Now())
	p.sortie = sortie
	p.demarrer()

	lignes := make(chan []byte)
	fini := make(chan struct{})
	defer close(fini)
	go func() {
		defer close(lignes)
		lu := bufio.NewScanner(entree)
		lu.Buffer(make([]byte, 1<<20), 1<<20)
		for lu.Scan() {
			select {
			case lignes <- append([]byte{}, lu.Bytes()...):
			case <-fini:
				return
			}
		}
	}()
	fin := time.NewTimer(dureePontDemo)
	defer fin.Stop()
	for {
		select {
		case l, ok := <-lignes:
			if !ok {
				return
			}
			var c cmdDemo
			if json.Unmarshal(l, &c) != nil {
				p.emit("error", map[string]any{"where": "cmd", "text": "commande illisible"})
				continue
			}
			p.commande(c)
		case <-fin.C:
			logf("[%s] démo : remise à neuf quotidienne", svc)
			return
		}
	}
}

func nouveauPontDemo(svc string, fr bool, maintenant time.Time) *pontDemoEtat {
	p := &pontDemoEtat{svc: svc, fr: fr, d: donneesDemo(fr), maintenant: maintenant.UnixMilli(), items: map[string][]map[string]any{}}
	p.convs = p.d.convs[svc]
	for _, c := range p.convs {
		for _, m := range c.msgs {
			p.items[c.id] = append(p.items[c.id], p.item(c, m))
		}
	}
	return p
}

func (p *pontDemoEtat) t(fr, en string) string {
	if p.fr {
		return fr
	}
	return en
}

func (p *pontDemoEtat) emit(ev string, champs map[string]any) {
	if champs == nil {
		champs = map[string]any{}
	}
	champs["ev"] = ev
	b, err := json.Marshal(champs)
	if err != nil {
		return
	}
	p.muOut.Lock()
	defer p.muOut.Unlock()
	if p.sortie != nil {
		_, _ = p.sortie.Write(append(b, '\n'))
	}
}

func (p *pontDemoEtat) demarrer() {
	cpt := p.d.comptes[p.svc]
	p.emit("hello", map[string]any{"version": 1, "service": p.svc})
	p.emit("state", map[string]any{"state": "connecting"})
	p.emit("account", map[string]any{"service": p.svc, "name": cpt.nom, "id": cpt.id, "email": cpt.email})
	p.emit("avatar_moi", map[string]any{"service": p.svc, "path": avatarDemo("alex")})
	switch p.svc {
	case "telegram":
		p.emit("api", map[string]any{"set": true})
	case "matrix":
		p.emit("chiffrement", map[string]any{"available": true, "needs_key": false, "verified": true})
	case "irc":
		p.emitReseaux()
	}
	p.emit("state", map[string]any{"state": "ready"})
	p.envoyerListe()
}

func (p *pontDemoEtat) emitReseaux() {
	p.emit("reseaux", map[string]any{"items": []map[string]any{{
		"id": "exemple", "name": p.t("Réseau Exemple", "Example Network"), "host": "irc.example.org", "port": 6697, "tls": true,
		"nick": "alex", "current_nick": "alex", "alt_nick": "alex_", "sasl": false, "state": "connecte", "error": "",
	}}, "presets": []any{}})
}

// ---- Items ----

func (p *pontDemoEtat) quand(avant float64) int64 { return p.maintenant - int64(avant*60_000) }

func (p *pontDemoEtat) piece(piece string) map[string]any {
	chemin := photoDemo(piece)
	var taille int64
	if st, err := os.Stat(chemin); err == nil {
		taille = st.Size()
	}
	a := map[string]any{"media_id": "demo:" + piece, "key": "", "size": taille}
	switch piece {
	case "vocal":
		a["mime"], a["name"] = "audio/wav", "vocal.wav"
		a["duration"] = dureeVocalDemo
	case "tableau":
		a["mime"], a["name"], a["w"], a["h"] = "image/jpeg", piece+".jpg", 1000, 1000
	default:
		a["mime"], a["name"], a["w"], a["h"] = "image/jpeg", piece+".jpg", 1200, 800
	}
	return a
}

// ligneCitation: the quote line of a reply (PROTOCOLE.md §5.1 bis).
func ligneCitation(qui, texte string) string {
	texte = strings.Join(strings.Fields(texte), " ")
	if r := []rune(texte); len(r) > 80 {
		texte = string(r[:80]) + "…"
	}
	if qui == "" {
		qui = "Vous"
	}
	return "↪ " + qui + " : " + texte
}

// texteSansCitation: a message's own text (its quote line removed).
func texteSansCitation(it map[string]any) string {
	s, _ := it["text"].(string)
	if strings.HasPrefix(s, "↪ ") {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
	}
	if s == "" {
		if pcs, ok := it["attachments"].([]map[string]any); ok && len(pcs) > 0 {
			if m, _ := pcs[0]["mime"].(string); strings.HasPrefix(m, "audio/") {
				return "🎤 Message vocal"
			}
			return "📷 Photo"
		}
	}
	return s
}

func (p *pontDemoEtat) trouver(conv, id string) map[string]any {
	for _, it := range p.items[conv] {
		if it["id"] == id {
			return it
		}
	}
	return nil
}

func (p *pontDemoEtat) item(c *demoConv, m demoMsg) map[string]any {
	moi := m.de == ""
	texte := m.texte
	it := map[string]any{
		"id": m.id, "conv": c.id, "from_me": moi, "sender": m.de, "time": p.quand(m.avant),
		"kind": p.svc, "reactions": p.reactions(m.reactions),
	}
	if moi {
		it["status"] = "OUTGOING_DISPLAYED"
	} else {
		it["status"] = "INCOMING_COMPLETE"
		if c.groupe {
			it["sender_id"] = strings.ToLower(m.de)
		}
	}
	if m.repondA != "" {
		if q := p.trouver(c.id, m.repondA); q != nil {
			qui, _ := q["sender"].(string)
			texte = ligneCitation(qui, texteSansCitation(q)) + "\n" + texte
			it["reply_to"] = m.repondA
		}
	}
	if m.piece != "" {
		it["attachments"] = []map[string]any{p.piece(m.piece)}
	}
	if m.mentionne {
		it["mentions_me"] = true
	}
	it["text"] = texte
	return it
}

func (p *pontDemoEtat) reactions(l [][2]string) []map[string]any {
	r := []map[string]any{}
	for _, x := range l {
		r = append(r, map[string]any{"emoji": x[0], "sender": x[1], "from_me": x[1] == "", "actor": x[1]})
	}
	return r
}

// convItem: a conversation as in `conversations` (under p.mu).
func (p *pontDemoEtat) convItem(c *demoConv) map[string]any {
	it := map[string]any{
		"id": c.id, "name": c.nom, "unread": c.nonLu, "group": c.groupe, "rcs": false, "color": "",
		"members": append([]string{}, c.membres...), "read_only": c.lecture, "archived": false, "e2ee": false,
		"preview": "", "from_me": false, "time": p.maintenant,
	}
	if c.membres == nil {
		it["members"] = []string{}
	}
	if l := p.items[c.id]; len(l) > 0 {
		dernier := l[len(l)-1]
		apercu := texteSansCitation(dernier)
		qui, _ := dernier["sender"].(string)
		moi, _ := dernier["from_me"].(bool)
		if c.groupe && !moi && qui != "" {
			apercu = qui + p.t(" : ", ": ") + apercu
		}
		it["preview"], it["from_me"], it["time"] = apercu, moi, dernier["time"]
	}
	for k, v := range c.extra {
		it[k] = v
	}
	if !c.nonLu {
		delete(it, "mentions")
	}
	return it
}

func (p *pontDemoEtat) conv(id string) *demoConv {
	for _, c := range p.convs {
		if c.id == id {
			return c
		}
	}
	return nil
}

func (p *pontDemoEtat) envoyerListe() {
	p.mu.Lock()
	var l []map[string]any
	for _, c := range p.convs {
		l = append(l, p.convItem(c))
	}
	sort.SliceStable(l, func(i, j int) bool { return l[i]["time"].(int64) > l[j]["time"].(int64) })
	type av struct{ conv, chemin string }
	var avs []av
	var pres []map[string]any
	for _, c := range p.convs {
		if c.avatar != "" {
			avs = append(avs, av{c.id, avatarDemo(c.avatar)})
		}
		if c.presence >= 0 && !c.groupe {
			pres = append(pres, map[string]any{"conv": c.id, "user": c.id, "online": c.presence == 0, "last_active": p.quand(c.presence)})
		}
	}
	for parent, nom := range p.d.parents[p.svc] {
		avs = append(avs, av{parent, avatarDemo(nom)})
	}
	p.mu.Unlock()
	if l == nil {
		l = []map[string]any{}
	}
	p.emit("conversations", map[string]any{"items": l})
	for _, a := range avs {
		p.emit("avatar", map[string]any{"conv": a.conv, "path": a.chemin})
	}
	for _, it := range pres {
		p.emit("presence", map[string]any{"item": it})
	}
}

// ---- Commands ----

func (p *pontDemoEtat) erreurDemo(ou string) {
	p.emit("error", map[string]any{"where": ou, "text": "Mode démo : action indisponible / Demo mode: not available"})
}

func (p *pontDemoEtat) commande(c cmdDemo) {
	switch c.Cmd {
	case "conversations":
		if c.Folder == "archive" {
			p.emit("conversations", map[string]any{"items": []any{}, "folder": "archive"})
			return
		}
		p.envoyerListe()
	case "messages":
		p.mu.Lock()
		items := []map[string]any{}
		if c.Before == "" {
			l := p.items[c.Conv]
			n := c.Count
			if n <= 0 {
				n = 30
			}
			if len(l) > n {
				l = l[len(l)-n:]
			}
			items = append(items, l...)
		}
		p.mu.Unlock()
		p.emit("messages", map[string]any{"conv": c.Conv, "items": items, "older": c.Before != "", "more": false})
	case "read":
		p.mu.Lock()
		cv := p.conv(c.Conv)
		var it map[string]any
		if cv != nil && cv.nonLu {
			cv.nonLu = false
			it = p.convItem(cv)
		}
		p.mu.Unlock()
		if it != nil {
			p.emit("conversation", map[string]any{"item": it})
		}
	case "send", "send_media":
		p.envoyer(c)
	case "react":
		p.mu.Lock()
		it := p.trouver(c.Conv, c.ID)
		if it != nil {
			garde := []map[string]any{}
			for _, r := range it["reactions"].([]map[string]any) {
				if r["from_me"] != true {
					garde = append(garde, r)
				}
			}
			if e := strings.TrimSpace(c.Emoji); e != "" {
				garde = append(garde, map[string]any{"emoji": e, "sender": "", "from_me": true, "actor": ""})
			}
			it["reactions"] = garde
		}
		p.mu.Unlock()
		if it == nil {
			p.emit("error", map[string]any{"where": "react", "text": "message inconnu", "conv": c.Conv, "id": c.ID})
			return
		}
		p.emitMessage(c.Conv, it)
	case "edit", "retirer":
		p.mu.Lock()
		it := p.trouver(c.Conv, c.ID)
		if it != nil && it["from_me"] == true {
			if c.Cmd == "edit" {
				it["text"], it["edited"] = c.Text, true
			} else {
				it["text"], it["system"] = "🚫 Message retiré", "deleted"
				delete(it, "attachments")
			}
		} else {
			it = nil
		}
		p.mu.Unlock()
		if it == nil {
			p.emit("error", map[string]any{"where": c.Cmd, "text": "message inconnu"})
			return
		}
		p.emitMessage(c.Conv, it)
	case "delete":
		p.mu.Lock()
		garde := p.convs[:0:0]
		for _, x := range p.convs {
			if x.id != c.Conv {
				garde = append(garde, x)
			}
		}
		p.convs = garde
		delete(p.items, c.Conv)
		p.mu.Unlock()
		p.emit("deleted", map[string]any{"conv": c.Conv})
	case "download":
		if chemin := p.cheminMedia(c.MediaID); chemin != "" {
			p.emit("media", map[string]any{"media_id": c.MediaID, "path": chemin})
		} else {
			p.emit("error", map[string]any{"where": "download", "text": "média inconnu", "media_id": c.MediaID})
		}
	case "search_messages":
		p.chercher(c)
	case "search":
		p.emit("search", map[string]any{"query": c.Text, "items": []any{}})
	case "reseaux":
		if p.svc == "irc" {
			p.emitReseaux()
		}
	case "membres":
		p.mu.Lock()
		var m []string
		if cv := p.conv(c.Conv); cv != nil {
			m = append(m, cv.membres...)
			for _, it := range p.items[c.Conv] {
				if s, _ := it["sender"].(string); s != "" && !contient(m, s) {
					m = append(m, s)
				}
			}
		}
		p.mu.Unlock()
		if m == nil {
			m = []string{}
		}
		p.emit("membres", map[string]any{"conv": c.Conv, "items": m})
	case "presence", "notes", "stories", "typing", "quit", "contacts":
		// Nothing to do in the demo.
	default:
		// login, logout, unpair, new, create_group, channel directory…
		p.erreurDemo(c.Cmd)
	}
}

func (p *pontDemoEtat) emitMessage(conv string, it map[string]any) {
	p.mu.Lock()
	b, _ := json.Marshal(it)
	var copie map[string]any
	_ = json.Unmarshal(b, &copie)
	var ci map[string]any
	if cv := p.conv(conv); cv != nil {
		ci = p.convItem(cv)
	}
	p.mu.Unlock()
	p.emit("message", map[string]any{"item": copie})
	if ci != nil {
		p.emit("conversation", map[string]any{"item": ci})
	}
}

// cheminMedia: the file of a demo media id ("demo:lac", "demo:envoi:3.jpg").
func (p *pontDemoEtat) cheminMedia(id string) string {
	nom, ok := strings.CutPrefix(id, "demo:")
	if !ok {
		return ""
	}
	if e, ok := strings.CutPrefix(nom, "envoi:"); ok {
		if e == "" || e != filepath.Base(e) || strings.HasPrefix(e, ".") {
			return ""
		}
		return filepath.Join(dossierFichiersDemo(), "envois", e)
	}
	switch nom {
	case "lac", "coucher", "tableau", "vocal":
		return photoDemo(nom)
	}
	return ""
}

// envoyer: the echo of my message, then maybe an automatic reply.
func (p *pontDemoEtat) envoyer(c cmdDemo) {
	p.mu.Lock()
	cv := p.conv(c.Conv)
	if cv == nil {
		p.mu.Unlock()
		p.emit("error", map[string]any{"where": c.Cmd, "text": "conversation inconnue", "conv": c.Conv, "tmp_id": c.TmpID})
		return
	}
	p.envois++
	n := p.envois
	id := fmt.Sprintf("demo-%x-%d", p.maintenant, n)
	texte := c.Text
	it := map[string]any{
		"id": id, "conv": c.Conv, "from_me": true, "sender": "", "time": time.Now().UnixMilli(),
		"status": "OUTGOING_DELIVERED", "kind": p.svc, "reactions": []map[string]any{}, "tmp_id": c.TmpID,
	}
	if c.Cmd == "send_media" {
		texte = ""
		ext := strings.ToLower(filepath.Ext(c.Path))
		nom := fmt.Sprintf("%d%s", n, ext)
		dst := filepath.Join(dossierFichiersDemo(), "envois", nom)
		if err := copierFichier(c.Path, dst); err != nil {
			p.mu.Unlock()
			p.emit("error", map[string]any{"where": "send_media", "text": "fichier illisible", "conv": c.Conv, "tmp_id": c.TmpID})
			return
		}
		typ := mime.TypeByExtension(ext)
		if typ == "" {
			typ = "application/octet-stream"
		}
		var taille int64
		if st, err := os.Stat(dst); err == nil {
			taille = st.Size()
		}
		it["attachments"] = []map[string]any{{"media_id": "demo:envoi:" + nom, "key": "", "mime": typ, "name": filepath.Base(c.Path), "size": taille}}
	}
	if c.ReplyTo != "" {
		if q := p.trouver(c.Conv, c.ReplyTo); q != nil {
			qui, _ := q["sender"].(string)
			texte = ligneCitation(qui, texteSansCitation(q)) + "\n" + texte
			it["reply_to"] = c.ReplyTo
		}
	}
	it["text"] = texte
	p.items[c.Conv] = append(p.items[c.Conv], it)
	cv.nonLu = false
	repond := p.repondant(cv)
	p.mu.Unlock()

	p.emitMessage(c.Conv, it)
	p.emit("sent", map[string]any{"conv": c.Conv, "tmp_id": c.TmpID, "ok": true, "id": id})
	if repond != "" && !c.Auto {
		go p.repondre(c.Conv, repond, n)
	}
}

// repondant: who answers a message of mine in this conversation ("" nobody:
// a read-only channel). Under p.mu.
func (p *pontDemoEtat) repondant(cv *demoConv) string {
	if cv.lecture {
		return ""
	}
	if !cv.groupe {
		return cv.nom
	}
	l := p.items[cv.id]
	for i := len(l) - 1; i >= 0; i-- {
		if s, _ := l[i]["sender"].(string); s != "" {
			return s
		}
	}
	if len(cv.membres) > 0 {
		return cv.membres[0]
	}
	return ""
}

// repondre: « typing », then a short reply.
func (p *pontDemoEtat) repondre(conv, qui string, n int) {
	time.Sleep(delaiFrappeDemo)
	p.emit("typing", map[string]any{"conv": conv, "on": true, "name": qui})
	time.Sleep(delaiReponseDemo)
	h := fnv.New32a()
	fmt.Fprintf(h, "%s|%d", conv, n)
	texte := p.d.reponses[int(h.Sum32()%uint32(len(p.d.reponses)))]
	p.mu.Lock()
	cv := p.conv(conv)
	if cv == nil {
		p.mu.Unlock()
		return
	}
	// My message has been seen.
	for _, it := range p.items[conv] {
		if it["from_me"] == true && it["status"] == "OUTGOING_DELIVERED" {
			it["status"] = "OUTGOING_DISPLAYED"
		}
	}
	it := map[string]any{
		"id": fmt.Sprintf("demo-%x-%d-r", p.maintenant, n), "conv": conv, "from_me": false, "sender": qui, "time": time.Now().UnixMilli(),
		"status": "INCOMING_COMPLETE", "kind": p.svc, "reactions": []map[string]any{}, "text": texte,
	}
	if cv.groupe {
		it["sender_id"] = strings.ToLower(qui)
	}
	p.items[conv] = append(p.items[conv], it)
	cv.nonLu = true
	p.mu.Unlock()
	p.emit("typing", map[string]any{"conv": conv, "on": false, "name": qui})
	p.emitMessage(conv, it)
}

func (p *pontDemoEtat) chercher(c cmdDemo) {
	q := plierTexte(strings.TrimSpace(c.Text))
	limite := c.Limit
	if limite <= 0 {
		limite = 50
	}
	items := []map[string]any{}
	p.mu.Lock()
	for _, cv := range p.convs {
		for _, it := range p.items[cv.id] {
			texte := texteSansCitation(it)
			if q == "" || !strings.Contains(plierTexte(texte), q) || len(items) >= limite {
				continue
			}
			qui, _ := it["sender"].(string)
			if qui == "" {
				qui = "Alex"
			}
			items = append(items, map[string]any{"conv": cv.id, "id": it["id"], "text": texte, "sender": qui, "time": it["time"], "from_me": it["from_me"]})
		}
	}
	p.mu.Unlock()
	p.emit("search_messages", map[string]any{"query": c.Text, "items": items})
}

func copierFichier(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
