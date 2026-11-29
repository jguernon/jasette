package main

// The GroupMe session: login, loading the groups and direct
// conversations, read marks, and the in-memory state.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxConvs     = 300 // conversations in the list
	maxEnMem     = 400 // messages kept per conversation
	maxPage      = 100 // messages per group history page
	pageDirecte  = 20  // GroupMe's fixed page for direct messages
	maxPagesList = 5   // pages of /groups and /chats (100 each)
)

// conv: a group or a direct conversation.
type conv struct {
	ID       string // group id, or « u<other person> »
	Groupe   bool
	Nom      string
	Image    string
	Autre    string // direct: the other person
	ConvID   string // direct: GroupMe's « a+b »
	LastID   string
	LastTime int64 // ms
	Preview  string
	FromMe   bool
	Lu       int64 // ms: Jasette's read mark
	Created  int64 // ms
}

func (c *conv) unread() bool { return c.LastTime > c.Lu && !c.FromMe }

type Pont struct {
	ctx context.Context

	mu      sync.Mutex
	sf      *sessionFile
	api     *gmAPI
	gen     int
	stop    context.CancelFunc
	ready   bool
	convs   map[string]*conv
	msgs    map[string][]Message
	lus     map[string]int64 // etat.json: read marks
	avatars map[string]string
	envois  map[string]string // source_guid → tmp_id
	sale    bool              // etat.json to rewrite
	planif  bool

	rest throttle
	cdn  throttle
}

func newPont(ctx context.Context) *Pont {
	return &Pont{
		ctx:     ctx,
		convs:   map[string]*conv{},
		msgs:    map[string][]Message{},
		lus:     map[string]int64{},
		avatars: map[string]string{},
		envois:  map[string]string{},
		rest:    throttle{gap: 400 * time.Millisecond},
		cdn:     throttle{gap: 150 * time.Millisecond},
	}
}

// ---- Startup and login ----

func (p *Pont) start() {
	sf, err := loadSession()
	if err != nil {
		emitState("unpaired")
		return
	}
	p.mu.Lock()
	p.sf = sf
	p.lus = chargerLus()
	p.mu.Unlock()
	emitState("connecting")
	p.connect()
}

// login: the access token (login window or pasted by hand).
func (p *Pont) login(token string) {
	if !jetonValide(token) {
		emitErr("login", errors.New("jeton GroupMe illisible : connectez-vous dans la fenêtre de web.groupme.com, ou collez le jeton de dev.groupme.com"))
		emitState("unpaired")
		return
	}
	p.arreter()
	emitState("pairing")
	api := newAPI(token, &p.rest)
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	var moi gmMoi
	if err := api.call(ctx, "GET", "/users/me", nil, nil, &moi); err != nil {
		if errors.Is(err, errSession) {
			emitErr("login", errors.New("GroupMe refuse ce jeton : reconnectez-vous"))
		} else {
			emitErr("login", fmt.Errorf("GroupMe : %v", err))
		}
		emitState("unpaired")
		return
	}
	sf := &sessionFile{Token: token, Moi: firstOf(moi.ID, moi.UserID), Nom: moi.Name, Photo: moi.ImageURL}
	if sf.Moi == "" {
		emitErr("login", errors.New("GroupMe : compte illisible"))
		emitState("unpaired")
		return
	}
	p.mu.Lock()
	if p.sf == nil || p.sf.Moi != sf.Moi {
		p.convs = map[string]*conv{}
		p.msgs = map[string][]Message{}
		p.avatars = map[string]string{}
		p.lus = map[string]int64{}
	}
	p.sf = sf
	p.mu.Unlock()
	if err := saveSession(sf); err != nil {
		log.Warn().Err(err).Msg("session.json")
	}
	log.Info().Msg("connexion : jeton GroupMe accepté")
	emit("paired", nil)
	p.connect()
}

func (p *Pont) connect() {
	ctx, annule := context.WithCancel(p.ctx)
	p.mu.Lock()
	sf := p.sf
	if sf == nil {
		p.mu.Unlock()
		annule()
		emitState("unpaired")
		return
	}
	if p.stop != nil {
		p.stop()
	}
	p.gen++
	gen := p.gen
	p.stop = annule
	p.api = newAPI(sf.Token, &p.rest)
	p.mu.Unlock()
	go p.boucle(ctx, gen)
}

func (p *Pont) arreter() {
	p.mu.Lock()
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
	p.gen++
	p.ready = false
	p.mu.Unlock()
}

func (p *Pont) courant(gen int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.gen == gen
}

// boucle: loads the account and the lists (retrying on network errors),
// then listens to the push service.
func (p *Pont) boucle(ctx context.Context, gen int) {
	attente := 5 * time.Second
	for {
		err := p.charger(ctx, gen)
		if err == nil {
			break
		}
		if ctx.Err() != nil || !p.courant(gen) {
			return
		}
		if errors.Is(err, errSession) {
			p.sessionPerdue()
			return
		}
		log.Warn().Str("err", err.Error()).Dur("attente", attente).Msg("chargement raté, nouvel essai")
		emitState("reconnecting")
		select {
		case <-ctx.Done():
			return
		case <-time.After(jitter(attente)):
		}
		attente = min(attente*2, 5*time.Minute)
	}
	go p.pousser(ctx, gen)
}

// charger: me, then the lists; ready.
func (p *Pont) charger(ctx context.Context, gen int) error {
	api, err := p.client()
	if err != nil {
		return err
	}
	var moi gmMoi
	if err := api.call(ctx, "GET", "/users/me", nil, nil, &moi); err != nil {
		return err
	}
	p.mu.Lock()
	if p.sf != nil {
		p.sf.Nom, p.sf.Photo = moi.Name, moi.ImageURL
	}
	p.mu.Unlock()
	if err := p.chargerListes(ctx, api); err != nil {
		return err
	}
	p.mu.Lock()
	if p.gen != gen || p.sf == nil {
		p.mu.Unlock()
		return context.Canceled
	}
	p.ready = true
	sf := *p.sf
	p.mu.Unlock()
	_ = saveSession(&sf)
	p.sauverLus()
	p.emitAccount()
	emitState("ready")
	p.listConversations(false)
	go p.photoMoi()
	return nil
}

// chargerListes: /groups and /chats, merged into memory.
func (p *Pont) chargerListes(ctx context.Context, api *gmAPI) error {
	var groupes []gmGroupe
	for page := 1; page <= maxPagesList; page++ {
		var l []gmGroupe
		q := url.Values{"page": {fmt.Sprint(page)}, "per_page": {"100"}, "omit": {"memberships"}}
		if err := api.call(ctx, "GET", "/groups", q, nil, &l); err != nil {
			return err
		}
		groupes = append(groupes, l...)
		if len(l) < 100 {
			break
		}
	}
	var chats []gmChat
	for page := 1; page <= maxPagesList; page++ {
		var l []gmChat
		q := url.Values{"page": {fmt.Sprint(page)}, "per_page": {"100"}}
		if err := api.call(ctx, "GET", "/chats", q, nil, &l); err != nil {
			return err
		}
		chats = append(chats, l...)
		if len(l) < 100 {
			break
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	moi := p.moi()
	vus := map[string]bool{}
	for i := range groupes {
		g := &groupes[i]
		if g.ID == "" {
			continue
		}
		c := p.convDe(g.ID)
		c.Groupe, c.Nom, c.Image, c.Created = true, g.Name, g.ImageURL, g.CreatedAt*1000
		if t := g.Messages.LastMessageCreatedAt * 1000; t > c.LastTime || g.Messages.LastMessageID != c.LastID && t >= c.LastTime {
			c.LastID, c.LastTime = g.Messages.LastMessageID, t
			c.Preview = apercuGroupe(g)
			c.FromMe = false
			if pv := g.Messages.Preview.Nickname; pv != "" && p.sf != nil && pv == p.sf.Nom {
				// The preview only gives a nickname: mine (likely my message).
				c.FromMe = true
			}
		}
		p.lireMarque(c)
		vus[c.ID] = true
	}
	for i := range chats {
		ch := &chats[i]
		if ch.OtherUser.ID == "" {
			continue
		}
		c := p.convDe("u" + ch.OtherUser.ID)
		c.Groupe, c.Nom, c.Image, c.Autre, c.Created = false, ch.OtherUser.Name, ch.OtherUser.AvatarURL, ch.OtherUser.ID, ch.CreatedAt*1000
		c.ConvID = idConvDirecte(moi, ch.OtherUser.ID)
		if lm := ch.LastMessage; lm != nil && lm.ID != "" {
			if lm.ConversationID != "" {
				c.ConvID = lm.ConversationID
			}
			if t := lm.CreatedAt * 1000; t > c.LastTime || lm.ID != c.LastID && t >= c.LastTime {
				m, ok := convertir(lm, c.ID, moi)
				if ok {
					c.LastID, c.LastTime, c.Preview, c.FromMe = m.ID, m.Time, apercu(m), m.FromMe
				}
			}
		}
		p.lireMarque(c)
		vus[c.ID] = true
	}
	for id := range p.convs {
		if !vus[id] {
			delete(p.convs, id)
		}
	}
	return nil
}

// convDe: the conversation, created if needed. Call with p.mu held.
func (p *Pont) convDe(id string) *conv {
	c := p.convs[id]
	if c == nil {
		c = &conv{ID: id, Lu: -1}
		p.convs[id] = c
	}
	return c
}

// lireMarque: the read mark from etat.json; a conversation never seen is
// taken as read (no flood of « unread » on the first launch). Call with
// p.mu held.
func (p *Pont) lireMarque(c *conv) {
	if c.Lu >= 0 {
		return
	}
	if lu, ok := p.lus[c.ID]; ok {
		c.Lu = lu
		return
	}
	c.Lu = c.LastTime
	p.lus[c.ID] = c.Lu
	p.sale = true
}

// marquer: Jasette's read mark moves. Call with p.mu held.
func (p *Pont) marquer(c *conv, t int64) {
	if t > c.Lu {
		c.Lu = t
		p.lus[c.ID] = t
		p.sale = true
	}
}

func lusPath() string { return filepath.Join(gmDir(), "etat.json") }

func chargerLus() map[string]int64 {
	m := map[string]int64{}
	if b, err := os.ReadFile(lusPath()); err == nil {
		var e struct {
			Lus map[string]int64 `json:"lus"`
		}
		if json.Unmarshal(b, &e) == nil && e.Lus != nil {
			m = e.Lus
		}
	}
	return m
}

func (p *Pont) sauverLus() {
	p.mu.Lock()
	if !p.sale || p.sf == nil {
		p.mu.Unlock()
		return
	}
	b, err := json.Marshal(map[string]any{"lus": p.lus})
	p.sale = false
	p.mu.Unlock()
	if err == nil {
		_ = writeWhole(lusPath(), b)
	}
}

// ---- Losing the session ----

func (p *Pont) sessionPerdue() {
	log.Warn().Msg("session GroupMe perdue")
	emitErr("login", errors.New("GroupMe a refusé le jeton : reconnectez-vous"))
	p.arreter()
	p.forget()
	emitState("unpaired")
}

func (p *Pont) forget() {
	_ = os.Remove(sessionPath())
	_ = os.Remove(lusPath())
	p.mu.Lock()
	p.sf, p.api = nil, nil
	p.convs = map[string]*conv{}
	p.msgs = map[string][]Message{}
	p.lus = map[string]int64{}
	p.avatars = map[string]string{}
	p.envois = map[string]string{}
	p.sale = false
	p.mu.Unlock()
}

// unpair: forget the token on this machine (GroupMe keeps it valid: the
// user resets it on dev.groupme.com if they wish).
func (p *Pont) unpair() {
	p.arreter()
	p.forget()
	emitState("unpaired")
}

func (p *Pont) shutdown() {
	p.sauverLus()
	p.arreter()
}

// ---- Accessors ----

func (p *Pont) client() (*gmAPI, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.api == nil || p.sf == nil {
		return nil, errors.New("GroupMe n'est pas connecté")
	}
	return p.api, nil
}

func (p *Pont) moi() string { // call with p.mu held
	if p.sf == nil {
		return ""
	}
	return p.sf.Moi
}

func (p *Pont) emitAccount() {
	p.mu.Lock()
	sf := p.sf
	p.mu.Unlock()
	if sf == nil {
		return
	}
	emit("account", map[string]any{"service": serviceName(), "name": sf.Nom, "id": sf.Moi, "email": ""})
}

// ---- Conversations ----

func (p *Pont) convOut(c *conv) Conversation { // call with p.mu held
	out := Conversation{
		ID: c.ID, Name: c.Nom, Preview: c.Preview, FromMe: c.FromMe, Time: c.LastTime,
		Unread: c.unread(), Group: c.Groupe, Members: []string{},
	}
	if out.Time == 0 {
		out.Time = c.Created
	}
	return out
}

func (p *Pont) sortedConvs() []Conversation {
	p.mu.Lock()
	defer p.mu.Unlock()
	list := []Conversation{}
	for _, c := range p.convs {
		list = append(list, p.convOut(c))
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Time > list[j].Time })
	if len(list) > maxConvs {
		list = list[:maxConvs]
	}
	return list
}

func (p *Pont) listConversations(archive bool) {
	if archive {
		emit("conversations", map[string]any{"items": []Conversation{}, "folder": "archive"})
		return
	}
	list := p.sortedConvs()
	emit("conversations", map[string]any{"items": list})
	go p.fetchAvatars(list)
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

// planifierListe: the lists are read again a few seconds later (new group,
// new conversation), once for several events.
func (p *Pont) planifierListe() {
	p.mu.Lock()
	if p.planif {
		p.mu.Unlock()
		return
	}
	p.planif = true
	gen := p.gen
	p.mu.Unlock()
	go func() {
		select {
		case <-p.ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
		p.mu.Lock()
		p.planif = false
		cur := p.gen == gen
		p.mu.Unlock()
		if cur {
			p.recharger()
		}
	}()
}

// recharger: the lists again (after a push reconnection).
func (p *Pont) recharger() {
	api, err := p.client()
	if err != nil {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 2*time.Minute)
	defer annule()
	if err := p.chargerListes(ctx, api); err != nil {
		if errors.Is(err, errSession) {
			p.sessionPerdue()
			return
		}
		log.Warn().Str("err", err.Error()).Msg("liste : rechargement raté")
		return
	}
	p.sauverLus()
	p.listConversations(false)
}

// ---- Messages in memory ----

// convDeMessage: the conversation a message belongs to. Call with p.mu held.
func (p *Pont) convDeMessage(gm *gmMessage) string {
	if gm.GroupID != "" {
		return gm.GroupID
	}
	moi := p.moi()
	autre := gm.RecipientID
	if gm.auteur() != moi {
		autre = gm.auteur()
	}
	if autre == "" && gm.ConversationID != "" {
		a, b, _ := strings.Cut(gm.ConversationID, "+")
		autre = a
		if a == moi {
			autre = b
		}
	}
	if autre == "" {
		return ""
	}
	return "u" + autre
}

// remember keeps (or replaces) a message, sorted by time. Call with p.mu held.
func (p *Pont) remember(m Message) {
	l := p.msgs[m.Conv]
	for i := range l {
		if l[i].ID == m.ID {
			if m.TmpID == "" {
				m.TmpID = l[i].TmpID
			}
			l[i] = m
			p.msgs[m.Conv] = l
			return
		}
	}
	i := sort.Search(len(l), func(i int) bool { return l[i].Time > m.Time })
	l = append(l, Message{})
	copy(l[i+1:], l[i:])
	l[i] = m
	if len(l) > maxEnMem {
		l = l[len(l)-maxEnMem:]
	}
	p.msgs[m.Conv] = l
}

func (p *Pont) recalled(conv, id string) *Message { // call with p.mu held
	l := p.msgs[conv]
	for i := len(l) - 1; i >= 0; i-- {
		if l[i].ID == id {
			return &l[i]
		}
	}
	return nil
}

// noteLast: a conversation's last message, for its preview. Call with p.mu
// held. True if the list line changed.
func (p *Pont) noteLast(c *conv, m Message) bool {
	if m.Time < c.LastTime || (m.Time == c.LastTime && m.ID != c.LastID && c.LastID != "" && m.ID < c.LastID) {
		return false
	}
	pre := apercu(m)
	changed := c.LastID != m.ID || c.Preview != pre || c.FromMe != m.FromMe
	c.LastID, c.LastTime, c.Preview, c.FromMe = m.ID, m.Time, pre, m.FromMe
	if m.FromMe {
		p.marquer(c, m.Time)
	}
	return changed
}

// jitter: a random delay around d (±20 %).
func jitter(d time.Duration) time.Duration {
	return d - d/5 + time.Duration(rand.Int64N(int64(d/5)*2+1))
}
