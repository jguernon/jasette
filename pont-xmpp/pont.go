package main

// The bridge's state: the account, the connection's life (login,
// reconnection, logout) and the conversations.

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxMsgsParConv = 500
	maxPage        = 50
	maxConvs       = 300
)

// convState: a conversation (one-to-one chat, room, or private message
// through a room).
type convState struct {
	ID       string `json:"id"`
	MUC      bool   `json:"muc,omitempty"`
	Nom      string `json:"nom,omitempty"`
	Preview  string `json:"preview,omitempty"`
	FromMe   bool   `json:"from_me,omitempty"`
	Time     int64  `json:"time,omitempty"`
	Unread   int    `json:"unread,omitempty"`
	Mentions int    `json:"mentions,omitempty"`
	LastID   string `json:"last_id,omitempty"`
	// Rooms: my nick, the password, joined (autojoin) or not.
	Pseudo     string `json:"pseudo,omitempty"`
	MotDePasse string `json:"mot_de_passe,omitempty"`
	Rejoint    bool   `json:"rejoint,omitempty"`
	Sujet      string `json:"sujet,omitempty"`

	present bool // in the room right now
}

// envoiEnCours: a message sent to a room, until it comes back (the room's
// echo carries the stanza-id that becomes its id).
type envoiEnCours struct {
	tmp  string
	conv string
	msg  Message
}

type Pont struct {
	resources map[string][]string
	call      *xmppCall
	ctx       context.Context
	mu        sync.Mutex

	sf      *sessionFile
	li      liaison
	gen     int
	pret    bool
	moi     string // my bare JID
	enLogin bool

	convs          map[string]*convState
	msgs           map[string][]Message
	roster         map[string]stRosterItem
	attentes       map[string]chan error // room → join in progress
	pseudosEssayes map[string]string
	collectes      map[string]*[]resultatMAM // MAM queryid → results
	envois         map[string]*envoiEnCours  // outgoing id → room send
	mamAvant       map[string]string         // conv → RSM "first" of the oldest page

	servicesMUC     []string
	serviceUpload   string
	tailleMaxUpload int64
	bookmarks2      bool // XEP-0402 works on this account

	annuaire *annuaire

	dlEnvol map[string]bool
	http    *http.Client

	// connecter: dials and opens a session (replaced by the tests).
	connecter func(ctx context.Context, sf *sessionFile, plus bool) (liaison, func(func([]byte) string) error, error)
	pause     time.Duration // between two automatic room joins
}

func newPont(ctx context.Context) *Pont {
	p := &Pont{
		ctx:            ctx,
		convs:          map[string]*convState{},
		msgs:           map[string][]Message{},
		roster:         map[string]stRosterItem{},
		attentes:       map[string]chan error{},
		pseudosEssayes: map[string]string{},
		collectes:      map[string]*[]resultatMAM{},
		envois:         map[string]*envoiEnCours{},
		mamAvant:       map[string]string{},
		dlEnvol:        map[string]bool{},
		http:           &http.Client{Timeout: 10 * time.Minute},
		annuaire:       newAnnuaire(),
		pause:          400 * time.Millisecond,
	}
	p.connecter = func(ctx context.Context, sf *sessionFile, plus bool) (liaison, func(func([]byte) string) error, error) {
		s, err := composer(ctx, sf, plus)
		if err != nil {
			return nil, nil, err
		}
		return liaisonMellium{s}, func(recu func([]byte) string) error { return servir(s, recu) }, nil
	}
	return p
}

// ---- etat.json: the known conversations ----

func etatPath() string { return filepath.Join(xmDir(), "etat.json") }

func (p *Pont) chargerEtat() {
	b, err := os.ReadFile(etatPath())
	if err != nil {
		return
	}
	var l []*convState
	if json.Unmarshal(b, &l) != nil {
		return
	}
	p.mu.Lock()
	for _, c := range l {
		if c != nil && c.ID != "" {
			p.convs[c.ID] = c
		}
	}
	p.mu.Unlock()
}

func (p *Pont) sauverEtat() {
	p.mu.Lock()
	if p.sf == nil {
		p.mu.Unlock()
		return
	}
	l := make([]*convState, 0, len(p.convs))
	for _, c := range p.convs {
		cp := *c
		l = append(l, &cp)
	}
	p.mu.Unlock()
	sort.Slice(l, func(i, j int) bool { return l[i].ID < l[j].ID })
	b, err := json.Marshal(l)
	if err == nil {
		err = writeWhole(etatPath(), b)
	}
	if err != nil {
		log.Warn().Err(err).Msg("état")
	}
}

// ---- Life of the connection ----

func (p *Pont) start() {
	sf, err := loadSession()
	if err != nil {
		emitState("unpaired")
		return
	}
	p.chargerEtat()
	p.mu.Lock()
	p.sf = sf
	p.moi = bareJID(sf.JID)
	p.mu.Unlock()
	emitState("connecting")
	p.emitAccount()
	go p.boucle(false)
}

// login: a new account (or the same with a new password).
func (p *Pont) login(j, password, server string) {
	j = strings.TrimPrefix(strings.TrimSpace(j), "xmpp:")
	if !strings.Contains(j, "@") || password == "" {
		emitErr("login", errors.New("XMPP : indiquez l'adresse complète (nom@serveur) et le mot de passe"))
		emitState("unpaired")
		return
	}
	if strings.Contains(j, "/") {
		j = j[:strings.Index(j, "/")]
	}
	p.mu.Lock()
	if p.li != nil {
		p.li.fermer()
		p.resources = nil
		p.finishCall("offline")
		p.li = nil
	}
	p.gen++
	res := "jasette-" + randomID(4)
	if p.sf != nil && strings.EqualFold(bareJID(p.sf.JID), bareJID(j)) && p.sf.Resource != "" {
		res = p.sf.Resource
	} else {
		p.convs = map[string]*convState{}
		p.msgs = map[string][]Message{}
	}
	p.sf = &sessionFile{JID: strings.ToLower(j), Password: password, Resource: res, Server: server}
	p.moi = bareJID(p.sf.JID)
	p.enLogin = true
	p.mu.Unlock()
	emitState("pairing")
	go p.boucle(true)
}

// boucle: connects, serves, and reconnects with an increasing wait, until
// the session is forgotten or the generation changes.
func (p *Pont) boucle(depuisLogin bool) {
	p.mu.Lock()
	gen := p.gen
	p.mu.Unlock()
	delai := 2 * time.Second
	for {
		p.mu.Lock()
		sf := p.sf
		vivant := p.gen == gen && sf != nil
		p.mu.Unlock()
		if !vivant || p.ctx.Err() != nil {
			return
		}
		cp := *sf
		li, serve, err := p.connecter(p.ctx, &cp, true)
		if err != nil && estRefusSASL(err) {
			// Perhaps a channel binding the server does not do: once more without.
			li, serve, err = p.connecter(p.ctx, &cp, false)
		}
		if err != nil {
			if estRefusSASL(err) {
				log.Warn().Str("err", err.Error()).Msg("authentification")
				p.mu.Lock()
				courant := p.gen == gen
				p.mu.Unlock()
				if !courant {
					return
				}
				if depuisLogin {
					emitErr("login", errors.New("XMPP : adresse ou mot de passe refusé par le serveur"))
				} else {
					emitErr("login", errors.New("XMPP : le serveur refuse maintenant le mot de passe (changé ?) : reconnectez le compte"))
				}
				p.forget()
				emitState("unpaired")
				return
			}
			log.Warn().Str("err", err.Error()).Msg("connexion")
			if depuisLogin {
				emitErr("login", fmt.Errorf("XMPP : connexion impossible au serveur : %s", erreurCourte(err)))
				p.mu.Lock()
				if p.gen == gen {
					p.sf = nil
				}
				p.mu.Unlock()
				emitState("unpaired")
				return
			}
			emitState("reconnecting")
			select {
			case <-time.After(delai):
			case <-p.ctx.Done():
				return
			}
			delai = min(delai*2, 5*time.Minute)
			continue
		}
		p.mu.Lock()
		if p.gen != gen {
			p.mu.Unlock()
			li.fermer()
			return
		}
		p.li = li
		p.mu.Unlock()
		fini := make(chan error, 1)
		go func() { fini <- serve(p.recu) }()
		if err := p.apresConnexion(li, depuisLogin); err != nil {
			log.Warn().Str("err", err.Error()).Msg("ouverture")
		}
		depuisLogin = false
		delai = 2 * time.Second
		go p.veille(li, gen)
		err = <-fini
		p.mu.Lock()
		courant := p.gen == gen
		if courant {
			p.resources = nil
			p.finishCall("offline")
			p.li = nil
			p.pret = false
			for _, c := range p.convs {
				c.present = false
			}
		}
		p.mu.Unlock()
		if !courant {
			return
		}
		log.Info().Str("err", erreurCourte(err)).Msg("flux fermé")
		emitState("reconnecting")
		select {
		case <-time.After(delai):
		case <-p.ctx.Done():
			return
		}
	}
}

// veille: an XMPP ping every 90 s; no answer in 30 s closes the stream (the
// loop reconnects).
func (p *Pont) veille(li liaison, gen int) {
	for {
		select {
		case <-time.After(90 * time.Second):
		case <-p.ctx.Done():
			return
		}
		p.mu.Lock()
		courant := p.gen == gen && p.li == li
		p.mu.Unlock()
		if !courant {
			return
		}
		ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
		_, err := li.iq(ctx, iqGet("ping-"+randomID(4), "", `<ping xmlns="`+nsPing+`"/>`))
		annule()
		if err != nil && errors.Is(err, context.DeadlineExceeded) {
			log.Warn().Msg("le serveur ne répond plus au ping")
			li.fermer()
			return
		}
	}
}

// apresConnexion: roster, carbons, presence, then the rooms.
func (p *Pont) apresConnexion(li liaison, depuisLogin bool) error {
	ctx, annule := context.WithTimeout(p.ctx, 60*time.Second)
	defer annule()
	if raw, err := li.iq(ctx, iqGet("roster-"+randomID(4), "", `<query xmlns="`+nsRoster+`"/>`)); err == nil && iqErreur(raw) == nil {
		var r stRoster
		if xml.Unmarshal(raw, &r) == nil {
			p.mu.Lock()
			p.roster = map[string]stRosterItem{}
			for _, it := range r.Query.Items {
				if it.JID != "" && it.Subscription != "remove" {
					p.roster[strings.ToLower(it.JID)] = it
				}
			}
			p.mu.Unlock()
		}
	}
	if raw, err := li.iq(ctx, iqSet("carbons-"+randomID(4), "", `<enable xmlns="`+nsCarbons+`"/>`)); err != nil || iqErreur(raw) != nil {
		log.Info().Msg("pas de carbons (XEP-0280) sur ce serveur")
	}
	if err := li.envoyer(ctx, `<presence/>`); err != nil {
		return err
	}
	p.mu.Lock()
	p.pret = true
	login := p.enLogin
	p.enLogin = false
	sf := *p.sf
	p.mu.Unlock()
	if login || depuisLogin {
		if err := saveSession(&sf); err != nil {
			log.Warn().Err(err).Msg("session")
		}
		emit("paired", nil)
	}
	p.emitAccount()
	emitState("ready")
	p.listConversations(false)
	go p.decouvrirServices(li)
	go p.rejoindreFavoris(li)
	return nil
}

func (p *Pont) emitAccount() {
	p.mu.Lock()
	moi := p.moi
	p.mu.Unlock()
	if moi == "" {
		return
	}
	emit("account", map[string]any{"service": serviceName(), "name": localPart(moi), "id": moi, "email": "", "address": moi})
}

// forget: no more account.
func (p *Pont) forget() {
	removeSession()
	p.mu.Lock()
	p.sf = nil
	p.moi = ""
	p.pret = false
	p.convs = map[string]*convState{}
	p.msgs = map[string][]Message{}
	p.roster = map[string]stRosterItem{}
	p.mamAvant = map[string]string{}
	p.mu.Unlock()
}

func (p *Pont) unpair() {
	p.mu.Lock()
	li := p.li
	p.resources = nil
	p.finishCall("offline")
	p.li = nil
	p.gen++
	p.mu.Unlock()
	if li != nil {
		ctx, annule := context.WithTimeout(p.ctx, 5*time.Second)
		_ = li.envoyer(ctx, `<presence type="unavailable"/>`)
		annule()
		li.fermer()
	}
	p.forget()
	emitState("unpaired")
}

func (p *Pont) shutdown() {
	p.mu.Lock()
	li := p.li
	p.resources = nil
	p.finishCall("offline")
	p.li = nil
	p.gen++
	p.mu.Unlock()
	p.sauverEtat()
	if li != nil {
		ctx, annule := context.WithTimeout(context.Background(), 3*time.Second)
		_ = li.envoyer(ctx, `<presence type="unavailable"/>`)
		annule()
		li.fermer()
	}
}

// api: the current link, or an error.
func (p *Pont) api() (liaison, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.li == nil || !p.pret {
		return nil, errors.New("XMPP n'est pas connecté")
	}
	return p.li, nil
}

// ---- Addresses ----

func bareJID(j string) string {
	if i := strings.IndexByte(j, '/'); i >= 0 {
		j = j[:i]
	}
	return strings.ToLower(j)
}

func resourcePart(j string) string {
	if i := strings.IndexByte(j, '/'); i >= 0 {
		return j[i+1:]
	}
	return ""
}

func localPart(j string) string {
	j = bareJID(j)
	if i := strings.IndexByte(j, '@'); i >= 0 {
		return j[:i]
	}
	return j
}

func domainPart(j string) string {
	j = bareJID(j)
	if i := strings.IndexByte(j, '@'); i >= 0 {
		return j[i+1:]
	}
	return j
}

func erreurCourte(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// ---- Conversations ----

// nomContact: the roster name, otherwise the JID's local part.
func (p *Pont) nomContact(j string) string { // call with p.mu held
	if it, ok := p.roster[bareJID(j)]; ok && it.Name != "" {
		return it.Name
	}
	return localPart(j)
}

func (p *Pont) convOut(c *convState) Conversation { // call with p.mu held
	out := Conversation{
		ID:       c.ID,
		Name:     c.Nom,
		Preview:  c.Preview,
		FromMe:   c.FromMe,
		Time:     c.Time,
		Unread:   c.Unread > 0,
		Members:  []string{},
		Mentions: c.Mentions,
	}
	switch {
	case c.MUC:
		out.Group, out.Large, out.Kind = true, true, "muc"
		out.Parent = "muc:" + domainPart(c.ID)
		out.ParentName = domainPart(c.ID)
		if out.Name == "" {
			out.Name = localPart(c.ID)
		}
		out.ReadOnly = !c.present
	case resourcePart(c.ID) != "":
		// Private message through a room: "nick (room)".
		if out.Name == "" {
			out.Name = resourcePart(c.ID) + " (" + localPart(c.ID) + ")"
		}
	default:
		if out.Name == "" {
			out.Name = p.nomContact(c.ID)
		}
	}
	if !out.Unread {
		out.Mentions = 0
	}
	return out
}

func (p *Pont) sortedConvs() []Conversation {
	p.mu.Lock()
	defer p.mu.Unlock()
	var list, salons []Conversation
	for _, c := range p.convs {
		if c.MUC {
			if c.Rejoint {
				salons = append(salons, p.convOut(c))
			}
			continue
		}
		list = append(list, p.convOut(c))
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Time > list[j].Time })
	if len(list) > maxConvs {
		list = list[:maxConvs]
	}
	sort.Slice(salons, func(i, j int) bool { return salons[i].Time > salons[j].Time })
	if list == nil {
		list = []Conversation{}
	}
	return append(list, salons...)
}

func (p *Pont) listConversations(archive bool) {
	if archive {
		emit("conversations", map[string]any{"items": []Conversation{}, "folder": "archive"})
		return
	}
	emit("conversations", map[string]any{"items": p.sortedConvs()})
}

func (p *Pont) emitConv(id string, open bool) {
	p.mu.Lock()
	c := p.convs[id]
	if c == nil {
		p.mu.Unlock()
		return
	}
	item := p.convOut(c)
	p.mu.Unlock()
	ev := map[string]any{"item": item}
	if open {
		ev["open"] = true
	}
	emit("conversation", ev)
}

// conv: the conversation, created if needed. Call with p.mu held.
func (p *Pont) conv(id string) *convState {
	c := p.convs[id]
	if c == nil {
		c = &convState{ID: id}
		p.convs[id] = c
	}
	return c
}

// ---- Messages in memory ----

// remember keeps (or replaces) a message, sorted by time. Call with p.mu held.
func (p *Pont) remember(m Message) {
	l := p.msgs[m.Conv]
	for i := range l {
		if l[i].ID == m.ID {
			l[i] = m
			p.msgs[m.Conv] = l
			return
		}
	}
	i := sort.Search(len(l), func(i int) bool { return l[i].Time > m.Time })
	l = append(l, Message{})
	copy(l[i+1:], l[i:])
	l[i] = m
	if len(l) > maxMsgsParConv {
		l = l[len(l)-maxMsgsParConv:]
	}
	p.msgs[m.Conv] = l
}

// retrouver: a message by any of its ids (ours, the id attribute, the
// archive's). Call with p.mu held.
func (p *Pont) retrouver(conv, id string) *Message {
	if id == "" {
		return nil
	}
	l := p.msgs[conv]
	for i := len(l) - 1; i >= 0; i-- {
		if l[i].ID == id || l[i].idOrigine == id || l[i].idArchive == id {
			return &l[i]
		}
	}
	return nil
}

// noteLast: the conversation's last message, for its preview. Call with p.mu held.
func (p *Pont) noteLast(c *convState, m Message) bool {
	if m.Time < c.Time {
		return false
	}
	preview := apercu(m)
	changed := c.LastID != m.ID || c.Preview != preview || c.FromMe != m.FromMe || c.Time != m.Time
	c.LastID, c.Preview, c.FromMe, c.Time = m.ID, preview, m.FromMe, m.Time
	if m.FromMe {
		c.Unread, c.Mentions = 0, 0
	}
	return changed
}

func apercu(m Message) string {
	t := strings.TrimSpace(corps(m))
	if t == "" {
		t = resumePieces(m.Attachments)
	}
	if m.Sender != "" && !m.FromMe && m.SenderID != "" && m.System == "" {
		// In a room: who wrote it.
		t = m.Sender + " : " + t
	}
	r := []rune(t)
	if len(r) > 120 {
		t = string(r[:119]) + "…"
	}
	return t
}

// resumePieces: an attachment-only message's summary.
func resumePieces(l []Attachment) string {
	if len(l) == 0 {
		return ""
	}
	if strings.HasPrefix(l[0].Mime, "image/") {
		return "📷 Photo"
	}
	return "📎 Pièce jointe"
}

// Replies: the clients show the quoted message from the first line of the
// text, « ↪ Name : quoted text » (« ↪ « quoted text » » when the author is
// unknown). ReplyText keeps that line without its "↪ ", to find the real
// text again (corps).

// ligneCitation: the quote line's content ("" if nothing to quote): one
// line, the quoted message's own quote line left out, 80 characters at most.
func ligneCitation(qui, cite string) string {
	if strings.HasPrefix(cite, "↪ ") {
		if i := strings.IndexByte(cite, '\n'); i >= 0 {
			cite = cite[i+1:]
		}
	}
	cite = strings.Join(strings.Fields(cite), " ")
	if cite == "" {
		return ""
	}
	if r := []rune(cite); len(r) > 80 {
		cite = string(r[:80]) + "…"
	}
	if qui == "" {
		return "« " + cite + " »"
	}
	return qui + " : " + cite
}

// citer: puts the quote line at the top of a reply's text.
func citer(m *Message, ligne string) {
	m.ReplyText = ligne
	if ligne != "" && m.System == "" {
		m.Text = "↪ " + ligne + "\n" + m.Text
	}
}

// corps: a message's text without its quote line.
func corps(m Message) string {
	if m.ReplyText != "" {
		return strings.TrimPrefix(m.Text, "↪ "+m.ReplyText+"\n")
	}
	return m.Text
}

// citationDe: what a reply quotes of a known message, and its author's name.
func citationDe(t Message) (qui, cite string) {
	qui = firstOf(t.Sender, t.SenderID)
	if t.FromMe {
		qui = "Vous"
	}
	cite = corps(t)
	if strings.TrimSpace(cite) == "" {
		cite = resumePieces(t.Attachments)
	}
	return qui, cite
}

// retire: a removed message (PROTOCOLE.md §5.14).
func retire(m Message) Message {
	m.ReplyText = ""
	m.Text = "🚫 Message retiré"
	m.System = "deleted"
	m.Attachments = nil
	m.Reactions = nil
	m.Edited = false
	return m
}
