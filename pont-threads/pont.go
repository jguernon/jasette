package main

// The Threads session: login (cookies), the conversation list and the
// in-memory state.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/dgw"
)

// Paces: the API (at least one second between two requests, plus
// randomness) and files (photos, attachments).
const (
	gapREST      = 1100 * time.Millisecond
	gapCDN       = 300 * time.Millisecond
	dlSimultanes = 3
)

// envoi: a message sent from Jasette, not yet echoed back by the live feed.
type envoi struct {
	tmp, numero string
	quand       time.Time
}

type Pont struct {
	ctx context.Context

	mu           sync.Mutex
	sf           *sessionFile
	api          *client
	gen          int // the current session; callbacks from an old one are ignored
	stop         context.CancelFunc
	pret         bool
	coupe        bool // « reconnecting » announced
	moi          moiSet
	convs        map[string]*conv
	msgs         map[string][]Message // per conversation, oldest to newest
	prev         map[string]string    // conversation → cursor of the older page
	avatars      map[string]string    // conversation or person → photo already announced
	envois       map[string][]envoi
	dlEnvol      map[string]bool
	aCompleter   map[string]bool      // conversations being asked for (people, name)
	nouvelles    map[string]*nouvelle // conversations not started yet (« nouveau:… »)
	rech         recherches
	seq          int64     // the last change applied
	instantane   time.Time // when « seq » was true
	sale         bool      // convs.json to rewrite
	lectureSeule bool
	frappe       time.Duration

	rest throttle
	cdn  throttle
	dl   chan struct{}

	nouveauClient func(sf *sessionFile) *client // tests replace it
}

func newPont(ctx context.Context) *Pont {
	p := &Pont{
		ctx:          ctx,
		lectureSeule: lectureSeule(),
		frappe:       pauseFrappe,
		rest:         throttle{gap: gapREST},
		cdn:          throttle{gap: gapCDN},
		dl:           make(chan struct{}, dlSimultanes),
		dlEnvol:      map[string]bool{},
	}
	p.vider()
	p.nouveauClient = func(sf *sessionFile) *client { return newClient(sf, &p.rest, &p.cdn) }
	return p
}

// vider: everything known about an account. Call with p.mu held.
func (p *Pont) vider() {
	p.convs = map[string]*conv{}
	p.msgs = map[string][]Message{}
	p.prev = map[string]string{}
	p.avatars = map[string]string{}
	p.envois = map[string][]envoi{}
	p.aCompleter = map[string]bool{}
	p.nouvelles = map[string]*nouvelle{}
	if p.rech.annule != nil {
		p.rech.annule()
	}
	p.rech = recherches{num: p.rech.num + 1, gardees: map[string]rechercheGardee{}, trouves: map[string]trouve{}}
	p.seq, p.instantane, p.sale = 0, time.Time{}, false
}

// prendre: the session's identity. Call with p.mu held.
func (p *Pont) prendre(sf *sessionFile) {
	p.sf = sf
	p.moi = moiSet{sf.Moi: true}
	for _, id := range sf.MoiAussi {
		p.moi[id] = true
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
	p.prendre(sf)
	p.chargerConvs()
	p.mu.Unlock()
	emitState("connecting")
	p.emitAccount()
	p.connect()
}

// login: the cookies from the login window (threads.com).
func (p *Pont) login(raw map[string]string) {
	echec := func(err error) {
		emitErr("login", err)
		emitState("unpaired")
	}
	cookies, ua := cookiesValides(raw)
	for _, k := range requis {
		if cookies[k] == "" {
			echec(errors.New("il manque les cookies de threads.com : connectez-vous dans la fenêtre, puis réessayez"))
			return
		}
	}
	p.arreter()
	emitState("pairing")
	sf := &sessionFile{Cookies: cookies, UserAgent: ua}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	essai := p.nouveauClient(sf)
	defer essai.fermer()
	c, err := essai.amorcer(ctx)
	if err != nil {
		log.Warn().Str("err", erreurCourte(err)).Msg("connexion refusée")
		switch {
		case errors.Is(err, errSession):
			err = errors.New("Threads refuse ces cookies : reconnectez-vous dans la fenêtre")
		case !errors.Is(err, errVerif):
			err = expliquer(err)
		}
		echec(err)
		return
	}
	sf.Moi, sf.Pseudo, sf.Photo, sf.Appareil = c.moi, c.pseudo, c.photo, essai.appareil()
	if neufs, ok := essai.cookiesNeufs(); ok {
		sf.Cookies = neufs
	}
	p.mu.Lock()
	if p.sf == nil || p.sf.Moi != sf.Moi {
		// Another account: we forget everything about the old one.
		p.vider()
		_ = os.Remove(convsPath())
	} else {
		sf.MoiAussi = p.sf.MoiAussi
	}
	p.prendre(sf)
	p.mu.Unlock()
	if err := saveSession(sf); err != nil {
		log.Warn().Err(err).Msg("session.json")
	}
	log.Info().Msg("connexion : compte Threads reconnu")
	emit("paired", nil)
	p.emitAccount()
	p.connect()
}

// connect: the session's client, then the list and the live feed.
func (p *Pont) connect() {
	p.mu.Lock()
	if p.sf == nil {
		p.mu.Unlock()
		emitState("unpaired")
		return
	}
	p.gen++
	gen := p.gen
	ctx, annule := context.WithCancel(p.ctx)
	p.stop = annule
	p.api = p.nouveauClient(p.sf)
	p.seq, p.instantane = 0, time.Time{}
	connues := len(p.convs)
	p.mu.Unlock()
	if connues > 0 {
		p.listConversations(false, 0) // what we already know, right away
	}
	go p.boucleDirect(ctx, gen)
	go p.boucleSauvegarde(ctx, gen)
}

// courant: is this session generation still the right one?
func (p *Pont) courant(gen int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.gen == gen
}

// arreter: the current session stops (live feed included).
func (p *Pont) arreter() {
	p.mu.Lock()
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
	api := p.api
	p.api = nil
	p.gen++
	p.pret, p.coupe = false, false
	p.mu.Unlock()
	if api != nil {
		api.fermer()
	}
}

// finDeSession: does this error mean the user must sign in again?
func finDeSession(err error) bool {
	return errors.Is(err, errSession) || errors.Is(err, errVerif)
}

// sessionPerdue: Threads closed the session → unpaired, said clearly. The
// conversations stay on disk for the same account's next login.
func (p *Pont) sessionPerdue(gen int, err error) {
	p.mu.Lock()
	ok := p.gen == gen
	p.mu.Unlock()
	if !ok {
		return // already handled
	}
	log.Warn().Str("err", erreurCourte(err)).Msg("session Threads perdue")
	p.arreter()
	if errors.Is(err, errVerif) {
		emitErr("login", errVerif)
	} else {
		emitErr("login", errors.New("Threads a fermé la session : reconnectez-vous dans la fenêtre de threads.com"))
	}
	emitState("unpaired")
}

// erreurCourte: an error without an address (they carry ids and signatures).
func erreurCourte(err error) string {
	if err == nil {
		return ""
	}
	if dgw.IsUnauthorized(err) {
		return "flux refusé"
	}
	s := err.Error()
	for _, pre := range []string{"https://", "wss://", "http://", "ws://"} {
		if i := strings.Index(s, pre); i >= 0 {
			s = s[:i] + "…"
		}
	}
	return shorten(s, 200)
}

// expliquer: Threads' common refusals, in plain words.
func expliquer(err error) error {
	var h *errHTTP
	var m *errMeta
	switch {
	case finDeSession(err):
		return err
	case limite(err):
		return errors.New("Threads limite les demandes pour l'instant : réessayez plus tard")
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("Threads ne répond pas (délai dépassé)")
	case errors.As(err, &h), errors.As(err, &m):
		return fmt.Errorf("Threads refuse : %s", err.Error())
	}
	return fmt.Errorf("Threads : %s", erreurCourte(err))
}

// ---- Account ----

// unpair: we forget the session on this machine only. No logout request: it
// would also close the user's web session, and Instagram must not notice.
func (p *Pont) unpair() {
	p.arreter()
	removeSession()
	p.mu.Lock()
	p.sf, p.moi = nil, nil
	p.vider()
	p.mu.Unlock()
	emitState("unpaired")
}

func (p *Pont) shutdown() {
	p.sauver()
	p.arreter()
}

func (p *Pont) emitAccount() {
	p.mu.Lock()
	sf := p.sf
	p.mu.Unlock()
	if sf == nil {
		return
	}
	emit("account", map[string]any{"service": serviceName(), "name": firstOf(sf.Pseudo, "Threads"), "id": sf.Moi, "email": ""})
}

// client: access to Threads, or a readable error.
func (p *Pont) client() (*client, int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.api == nil || p.sf == nil {
		return nil, 0, errors.New("Threads n'est pas connecté")
	}
	return p.api, p.gen, nil
}

// ---- convs.json ----

func convsPath() string { return filepath.Join(thDir(), "convs.json") }

// chargerConvs: call with p.mu held.
func (p *Pont) chargerConvs() {
	b, err := os.ReadFile(convsPath())
	if err != nil {
		return
	}
	var m map[string]*conv
	if json.Unmarshal(b, &m) != nil {
		return
	}
	for id, c := range m {
		if c != nil && id != "" {
			c.ID = id
			p.convs[id] = c
		}
	}
}

// sauver: convs.json and the cookies Threads renewed.
func (p *Pont) sauver() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sf == nil {
		return
	}
	if p.sale {
		if b, err := json.Marshal(p.convs); err == nil && writeWhole(convsPath(), b) == nil {
			p.sale = false
		}
	}
	if p.api != nil {
		if neufs, ok := p.api.cookiesNeufs(); ok {
			p.sf.Cookies = neufs
			_ = saveSession(p.sf)
		}
	}
}

func (p *Pont) boucleSauvegarde(ctx context.Context, gen int) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if !p.courant(gen) {
			return
		}
		p.sauver()
	}
}

// ---- The conversation list ----

// appliquerFil: a Threads conversation applied to what the bridge knows.
// Call with p.mu held. Returns nil without a usable id.
func (p *Pont) appliquerFil(f *thFil) *conv {
	id := idFil(f)
	if id == "" {
		return nil
	}
	c := p.convs[id]
	if c == nil {
		c = &conv{ID: id}
		p.convs[id] = c
	}
	p.sale = true
	if f.ID != "" {
		c.Noeud = string(f.ID)
	}
	var membres []personne
	for _, n := range f.Membres.Nodes {
		m := n.Micg
		if m == nil {
			continue
		}
		q := firstOf(string(m.ID), string(n.ID))
		if p.estMoi(q, m) {
			continue
		}
		pe := personne{ID: q, Nom: nomPersonne(m), Pseudo: m.Pseudo, Photo: m.Photo}
		if old := c.membre(q); old != nil {
			pe.Nom, pe.Photo = firstOf(pe.Nom, old.Nom), firstOf(pe.Photo, old.Photo)
		}
		membres = append(membres, pe)
	}
	if len(f.Membres.Nodes) > 0 {
		c.Membres = membres
	}
	m := f.Micg
	if m == nil {
		return c
	}
	if sorte := m.Typename + " " + strings.ToUpper(m.Sorte); sorte != " " {
		c.EnDirect = strings.Contains(sorte, "LiveChat")
		c.Groupe = c.EnDirect || strings.Contains(sorte, "Group") || strings.Contains(sorte, "GROUP") || len(c.Membres) > 1
	}
	if m.Nom != "" {
		c.Titre = m.Nom
	}
	if m.Image != nil && c.Groupe {
		c.Photo = firstOf(m.Image.URI, m.Image.URL, c.Photo)
	}
	c.Dossier = firstOf(m.Dossier, c.Dossier)
	var dernier *Message
	if f.Messages != nil {
		for _, e := range f.Messages.Edges {
			if e.Node == nil {
				continue
			}
			if x := convertir(e.Node, id, p.moi, p.nomDe(c)); x.ID != "" {
				p.remember(x)
				p.noteLast(c, x)
				if dernier == nil || x.Time > dernier.Time {
					dernier = &x
				}
			}
		}
	}
	// Read: said outright, or told by my own read mark.
	if m.NonLu != nil {
		c.Unread = *m.NonLu
	} else {
		for _, r := range m.Recus {
			if p.moi[string(r.Qui)] && dernier != nil {
				c.Unread = !dernier.FromMe && dernier.Time > int64(r.Jusquau)
			}
		}
	}
	if dernier != nil && dernier.FromMe {
		c.Unread = false
	}
	c.Time = max(c.Time, int64(m.Temps))
	for _, r := range m.Recus {
		p.luPar(c, string(r.Qui), int64(r.Jusquau))
	}
	return c
}

// estMoi: a member who is me, known by messaging id or by Instagram id (the
// ds_user_id cookie); another id of mine is learned on the way. Call with
// p.mu held.
func (p *Pont) estMoi(id string, m *thPersonne) bool {
	if p.moi[id] {
		return true
	}
	ds := ""
	if p.sf != nil {
		ds = p.sf.Cookies["ds_user_id"]
	}
	if ds == "" || id == "" || (string(m.IGID) != ds && (m.UserDict == nil || string(m.UserDict.ID) != ds)) {
		return false
	}
	p.moi[id] = true
	p.sf.MoiAussi = append(p.sf.MoiAussi, id)
	_ = saveSession(p.sf)
	return true
}

// synchro: the inbox's most recent conversations, and where the live feed
// starts from.
func (p *Pont) synchro(ctx context.Context, gen int) error {
	cli, g, err := p.client()
	if err != nil || g != gen {
		return err
	}
	b, err := cli.boite(ctx)
	if err != nil {
		return err
	}
	p.mu.Lock()
	if p.gen != gen {
		p.mu.Unlock()
		return nil
	}
	for _, e := range b.Fils.Edges {
		if e.Node != nil {
			p.appliquerFil(e.Node)
		}
	}
	p.seq, p.instantane = int64(b.Seq), time.UnixMilli(int64(b.Instantane))
	if b.Instantane == 0 {
		p.instantane = time.Now()
	}
	annonce := !p.pret || p.coupe
	p.pret, p.coupe = true, false
	p.mu.Unlock()
	if annonce {
		emitState("ready")
	}
	p.listConversations(false, 0)
	p.sauver()
	go p.photoMoi()
	return nil
}

// completer: a conversation the live feed mentions without its people and
// name: asked for once.
func (p *Pont) completer(id string) {
	p.mu.Lock()
	if p.aCompleter[id] {
		p.mu.Unlock()
		return
	}
	p.aCompleter[id] = true
	p.mu.Unlock()
	go func() {
		defer func() {
			p.mu.Lock()
			delete(p.aCompleter, id)
			p.mu.Unlock()
		}()
		cli, gen, err := p.client()
		if err != nil {
			return
		}
		ctx, annule := context.WithTimeout(p.ctx, time.Minute)
		defer annule()
		f, err := cli.fil(ctx, id)
		if err != nil {
			p.noter(gen, "conversation", err)
			return
		}
		p.mu.Lock()
		if p.gen != gen {
			p.mu.Unlock()
			return
		}
		nonLu := false
		if c := p.convs[id]; c != nil {
			nonLu = c.Unread
		}
		c := p.appliquerFil(f)
		if c != nil && nonLu && !c.LastFromMe {
			c.Unread = true
		}
		p.mu.Unlock()
		if c != nil {
			p.emitConv(c.ID)
			p.fetchAvatars([]Conversation{{ID: c.ID}})
		}
	}()
}

// noter: a failure in the background: the session's end is announced, the
// rest is only logged.
func (p *Pont) noter(gen int, quoi string, err error) {
	if finDeSession(err) {
		p.sessionPerdue(gen, err)
		return
	}
	log.Warn().Str("err", erreurCourte(err)).Msg(quoi)
}

// nomDe: the name of a person in a conversation. Call with p.mu held.
func (p *Pont) nomDe(c *conv) func(string) string {
	return func(id string) string {
		if c != nil {
			if m := c.membre(id); m != nil {
				return m.Nom
			}
		}
		return ""
	}
}

func (p *Pont) listConversations(archive bool, count int) {
	if archive { // none here: Jasette's own archives
		emit("conversations", map[string]any{"items": []Conversation{}, "folder": "archive"})
		return
	}
	if count <= 0 {
		count = 100
	}
	p.mu.Lock()
	l := slices.Collect(maps.Values(p.convs))
	l = slices.DeleteFunc(l, func(c *conv) bool { return !c.visible() || (c.Time == 0 && c.LastID == "") })
	for _, n := range p.nouvelles { // opened here, nothing sent yet
		if n.devenue == "" {
			l = append(l, n.conv)
		}
	}
	sort.Slice(l, func(i, j int) bool {
		if l[i].Time != l[j].Time {
			return l[i].Time > l[j].Time
		}
		return l[i].ID < l[j].ID
	})
	items := make([]Conversation, 0, len(l))
	for _, c := range l[:min(len(l), count, 300)] {
		items = append(items, c.out())
	}
	p.mu.Unlock()
	emit("conversations", map[string]any{"items": items})
	go p.fetchAvatars(items)
}

func (p *Pont) emitConv(id string) {
	p.mu.Lock()
	c := p.convs[id]
	if c == nil || !c.visible() {
		p.mu.Unlock()
		return
	}
	item := c.out()
	p.mu.Unlock()
	emit("conversation", map[string]any{"item": item})
}

// ---- Messages in memory ----

// remember keeps (or replaces) a message, sorted by time, and returns it as
// kept. Call with p.mu held.
func (p *Pont) remember(m Message) Message {
	l := p.msgs[m.Conv]
	for i := range l {
		if l[i].ID == m.ID {
			old := l[i]
			m.TmpID = firstOf(m.TmpID, old.TmpID)
			if len(m.ReadBy) == 0 {
				m.ReadBy = old.ReadBy
			}
			if m.FromMe && old.Status == "OUTGOING_READ" {
				m.Status = old.Status
			}
			l[i] = m
			return m
		}
	}
	i := sort.Search(len(l), func(i int) bool { return l[i].Time > m.Time })
	l = slices.Insert(l, i, m)
	if len(l) > maxEnMem {
		l = l[len(l)-maxEnMem:]
	}
	p.msgs[m.Conv] = l
	return m
}

// trouver: a message in memory. Call with p.mu held.
func (p *Pont) trouver(conv, id string) *Message {
	l := p.msgs[conv]
	for i := len(l) - 1; i >= 0; i-- {
		if l[i].ID == id {
			return &l[i]
		}
	}
	return nil
}

// noteLast: a conversation's last message, for its preview. Call with p.mu held.
func (p *Pont) noteLast(c *conv, m Message) {
	if m.Time < c.Time && c.LastID != "" && c.LastID != m.ID {
		return
	}
	c.LastID, c.Preview, c.LastFromMe = m.ID, apercu(m), m.FromMe
	c.Time = max(c.Time, m.Time)
	p.sale = true
}

// luPar: someone read up to a moment: my messages up to there become « lu »
// (one-on-one), or their name joins the readers of the last one (group).
// Returns the changed messages. Call with p.mu held.
func (p *Pont) luPar(c *conv, qui string, jusquau int64) []Message {
	if qui == "" || p.moi[qui] || c.EnDirect {
		return nil
	}
	var l []Message
	msgs := p.msgs[c.ID]
	for i := len(msgs) - 1; i >= 0 && len(l) < 30; i-- {
		m := &msgs[i]
		if !m.FromMe || m.Kind == "admin" || m.Time > jusquau {
			continue
		}
		if c.Groupe {
			if nom := p.nomDe(c)(qui); nom != "" && !slices.Contains(m.ReadBy, nom) {
				m.ReadBy = append(slices.Clone(m.ReadBy), nom)
				l = append(l, *m)
			}
			break
		}
		if m.Status == "OUTGOING_READ" {
			break
		}
		m.Status = "OUTGOING_READ"
		l = append(l, *m)
	}
	return l
}
