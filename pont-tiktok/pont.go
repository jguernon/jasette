package main

// The TikTok session: login (cookies), the conversation list, people, and
// the in-memory state.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	gapREST = 900 * time.Millisecond
	gapCDN  = 250 * time.Millisecond
	// The first list: the last month's messages, 50 at a time per kind of
	// conversation (TikTok's list only gives the ten most recent ones).
	joursDepart  = 30
	pagesDepart  = 12
	parPage      = 50
	dlSimultanes = 3
	maxGens      = 200 // profiles refreshed at launch
)

// envoi: a message sent from Jasette; its client id comes back with the echo.
type envoi struct {
	tmp   string
	quand time.Time
}

type Pont struct {
	ctx context.Context

	mu       sync.Mutex
	sf       *sessionFile
	api      *client
	gen      int // the current session; what an old one brings is ignored
	stop     context.CancelFunc
	pret     bool
	coupe    bool // « reconnecting » announced
	me       string
	convs    map[string]*conv
	gens     map[string]personne
	msgs     map[string][]Message // per conversation, oldest to newest
	prev     map[string]uint64    // conversation → cursor of the older page
	avatars  map[string]string    // conversation or « @person » → photo announced
	envois   map[string]envoi     // client id → send
	dlEnvol  map[string]bool
	fil      fil  // how far the messages feed was read
	filRefus bool // the feed is refused: the list instead
	enDirect bool // the socket is open
	sondages int
	derniere time.Time // last reading of the list
	sale     bool      // convs.json to rewrite

	// New conversations (nouveau.go).
	contacts  contacts
	nouvelles map[string]time.Time // « nouveau:<person> », waiting for a first message
	recherche int                  // the last people search
	lecture   sync.Mutex           // one reading of the contacts at a time
	creation  sync.Mutex           // one creation at a time
	pause     time.Duration

	lectureSeule bool
	rest, cdn    throttle
	dl           chan struct{}

	// nouveau: a session's client (tests replace it).
	nouveau func(sf *sessionFile) *client
}

func newPont(ctx context.Context) *Pont {
	p := &Pont{
		ctx:          ctx,
		dlEnvol:      map[string]bool{},
		lectureSeule: lectureSeule(),
		rest:         throttle{gap: gapREST},
		cdn:          throttle{gap: gapCDN},
		dl:           make(chan struct{}, dlSimultanes),
		pause:        pauseRecherche,
	}
	p.vider()
	p.nouveau = func(sf *sessionFile) *client { return nouveauClient(sf, &p.rest, &p.cdn) }
	return p
}

// vider: forgets everything about an account. Call with p.mu held.
func (p *Pont) vider() {
	p.convs = map[string]*conv{}
	p.gens = map[string]personne{}
	p.msgs = map[string][]Message{}
	p.prev = map[string]uint64{}
	p.avatars = map[string]string{}
	p.envois = map[string]envoi{}
	p.contacts, p.nouvelles = contacts{}, map[string]time.Time{}
	p.fil, p.filRefus, p.sale = fil{}, false, false
}

// ---- Startup and login ----

func (p *Pont) start() {
	sf, err := loadSession()
	if err != nil {
		emitState("unpaired")
		return
	}
	p.mu.Lock()
	p.sf, p.me = sf, sf.Moi
	p.chargerConvs()
	p.mu.Unlock()
	emitState("connecting")
	p.emitAccount()
	p.connect()
}

// login: the cookies from the login window (tiktok.com).
func (p *Pont) login(raw map[string]string) {
	echec := func(err error) {
		emitErr("login", err)
		emitState("unpaired")
	}
	cookies, fen := cookiesValides(raw)
	if cookies["sessionid"] == "" {
		echec(errors.New("il manque le cookie sessionid : connectez-vous sur tiktok.com dans la fenêtre, puis réessayez"))
		return
	}
	p.arreter()
	emitState("pairing")
	sf := &sessionFile{Cookies: cookies, Fenetre: fen}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	cli := p.nouveau(sf)
	moi, err := cli.compte(ctx)
	if err != nil {
		log.Warn().Str("err", err.Error()).Msg("connexion : compte illisible")
		if errors.Is(err, errSession) {
			err = errors.New("TikTok refuse ces cookies : reconnectez-vous dans la fenêtre")
		} else {
			err = expliquer(err)
		}
		echec(err)
		return
	}
	// The display name and a better photo (not essential).
	if l, err := cli.profils(ctx, []string{moi.ID}); err == nil && len(l) == 1 && l[0].ID == moi.ID {
		moi.Nom, moi.Pseudo, moi.Photo = firstOf(l[0].Nom, moi.Nom), firstOf(l[0].Pseudo, moi.Pseudo), firstOf(l[0].Photo, moi.Photo)
	}
	sf.Moi, sf.Nom, sf.Pseudo, sf.Photo = moi.ID, moi.Nom, moi.Pseudo, moi.Photo
	if c, ok := cli.cookiesRenouveles(); ok {
		sf.Cookies = c
	}
	p.mu.Lock()
	if p.me != moi.ID {
		p.vider()
		_ = os.Remove(convsPath())
	}
	p.sf, p.me = sf, moi.ID
	p.mu.Unlock()
	if err := saveSession(sf); err != nil {
		log.Warn().Err(err).Msg("session.json")
	}
	log.Info().Bool("direct", fen.Wid != "" && cookies["ttwid"] != "").Msg("connexion : compte TikTok reconnu")
	emit("paired", nil)
	p.emitAccount()
	p.connect()
}

// connect: the session's client, then the first sync.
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
	p.api = p.nouveau(p.sf)
	p.mu.Unlock()
	go p.premiereSync(ctx, gen)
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
	defer p.mu.Unlock()
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
	p.api = nil
	p.gen++
	p.pret, p.coupe, p.enDirect = false, false, false
}

// sessionFinie: is this error the end of the session? A messaging refusal
// alone doesn't say: the account page confirms.
func (p *Pont) sessionFinie(ctx context.Context, cli *client, err error) bool {
	if errors.Is(err, errSession) {
		return true
	}
	var es *errStatut
	var eh *errHTTP
	if !(errors.As(err, &es) && es.statut == statutSansSession) && !(errors.As(err, &eh) && eh.code == 403) {
		return false
	}
	_, e := cli.compte(ctx)
	return errors.Is(e, errSession)
}

// echouer: handles a failed request; true if the session is over.
func (p *Pont) echouer(ctx context.Context, gen int, cli *client, err error) bool {
	if ctx.Err() != nil || !p.sessionFinie(ctx, cli, err) {
		return false
	}
	p.sessionPerdue(gen)
	return true
}

// sessionPerdue: TikTok closed the session → unpaired, cookies forgotten.
func (p *Pont) sessionPerdue(gen int) {
	if !p.courant(gen) {
		return
	}
	log.Warn().Msg("session TikTok perdue")
	p.arreter()
	p.forget()
	emitErr("login", errors.New("TikTok a fermé la session : reconnectez-vous dans la fenêtre de tiktok.com"))
	emitState("unpaired")
}

// expliquer: TikTok's refusals, in plain words (never an address).
func expliquer(err error) error {
	var es *errStatut
	var eh *errHTTP
	switch {
	case errors.Is(err, errSession):
		return errors.New("TikTok a fermé la session : reconnectez-vous")
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("TikTok ne répond pas (délai dépassé)")
	case errors.As(err, &eh) && eh.code == 429:
		return errors.New("TikTok limite les demandes pour l'instant : réessayez plus tard")
	case errors.As(err, &eh) && eh.code == 403:
		return errors.New("TikTok refuse la demande (HTTP 403)")
	case errors.As(err, &es) && raisonRefus(es.statut) != "":
		return fmt.Errorf("TikTok : %s (code %d)", raisonRefus(es.statut), es.statut)
	case errors.As(err, &es):
		return fmt.Errorf("TikTok refuse (code %d) : essayez dans TikTok", es.statut)
	}
	return fmt.Errorf("TikTok : %w", err)
}

// ---- Account ----

func (p *Pont) forget() {
	removeSession()
	p.mu.Lock()
	p.sf, p.api, p.me = nil, nil, ""
	p.vider()
	p.mu.Unlock()
}

// unpair: we forget the session on this machine; the session stays open at
// TikTok (Settings > Security > Manage devices closes it).
func (p *Pont) unpair() {
	p.arreter()
	p.forget()
	emitState("unpaired")
}

func (p *Pont) shutdown() {
	p.mu.Lock()
	if p.sale && p.sf != nil {
		p.sauverConvs()
	}
	p.sauverCookies()
	p.mu.Unlock()
	p.arreter()
}

// sauverCookies: those TikTok renewed. Call with p.mu held.
func (p *Pont) sauverCookies() {
	if p.sf == nil || p.api == nil {
		return
	}
	if c, ok := p.api.cookiesRenouveles(); ok {
		p.sf.Cookies = c
		_ = saveSession(p.sf)
	}
}

func (p *Pont) emitAccount() {
	p.mu.Lock()
	me, nom := p.me, ""
	if p.sf != nil {
		nom = firstOf(p.sf.Nom, p.sf.Pseudo)
	}
	p.mu.Unlock()
	if me == "" {
		return
	}
	emit("account", map[string]any{"service": serviceName(), "name": firstOf(nom, "TikTok"), "id": me, "email": ""})
}

// client: access to TikTok and the session's number, or a readable error.
func (p *Pont) client() (*client, int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.api == nil || p.me == "" {
		return nil, 0, errors.New("TikTok n'est pas connecté")
	}
	return p.api, p.gen, nil
}

// ---- convs.json ----

type fichierConvs struct {
	Convs map[string]*conv    `json:"convs"`
	Gens  map[string]personne `json:"gens"`
	Fil   fil                 `json:"fil"`
}

func convsPath() string { return filepath.Join(ttDir(), "convs.json") }

// chargerConvs: call with p.mu held.
func (p *Pont) chargerConvs() {
	b, err := os.ReadFile(convsPath())
	if err != nil {
		return
	}
	var f fichierConvs
	if json.Unmarshal(b, &f) != nil || f.Convs == nil {
		return
	}
	for id, c := range f.Convs {
		if c == nil || c.ID != id {
			delete(f.Convs, id)
			continue
		}
		if strings.Contains(c.Preview, nonPris) && !strings.HasPrefix(c.Preview, "🎤") {
			// Up to 1.0.7, a reaction or a notice could pass for the last message.
			c.LastID, c.Preview, c.LastFromMe, c.Rang, c.Unread = "", "", false, 0, false
		}
	}
	p.convs, p.fil = f.Convs, f.Fil
	if f.Gens != nil {
		p.gens = f.Gens
	}
}

// sauverConvs: call with p.mu held.
func (p *Pont) sauverConvs() {
	b, err := json.Marshal(fichierConvs{Convs: p.convs, Gens: p.gens, Fil: p.fil})
	if err == nil && writeWhole(convsPath(), b) == nil {
		p.sale = false
	}
}

// boucleSauvegarde: convs.json and the renewed cookies, from time to time.
func (p *Pont) boucleSauvegarde(ctx context.Context, gen int) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		p.mu.Lock()
		if p.gen != gen || p.sf == nil {
			p.mu.Unlock()
			return
		}
		if p.sale {
			p.sauverConvs()
		}
		p.sauverCookies()
		p.mu.Unlock()
	}
}

// ---- The first sync ----

func (p *Pont) premiereSync(ctx context.Context, gen int) {
	p.mu.Lock()
	cli, connues := p.api, len(p.convs)
	p.mu.Unlock()
	if cli == nil {
		return
	}
	if connues > 0 {
		p.listConversations(false, 0) // what we already know, right away
	}
	attente := 5 * time.Second
	for {
		err := p.lireBoite(ctx, gen, cli, true)
		if err == nil {
			break
		}
		if ctx.Err() != nil || p.echouer(ctx, gen, cli, err) {
			return
		}
		log.Warn().Str("err", err.Error()).Msg("liste : lecture ratée")
		p.mu.Lock()
		annonce := p.gen == gen && !p.coupe
		p.coupe = p.coupe || annonce
		p.mu.Unlock()
		if annonce {
			// Refused, not a mere network failure: say it once.
			if !errors.Is(err, context.DeadlineExceeded) && err.Error() != "réseau" {
				emitErr("conversations", expliquer(err))
			}
			emitState("reconnecting")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(attente):
		}
		attente = min(2*attente, 5*time.Minute)
	}
	p.lireFil(ctx, gen, cli, true)
	p.chargerGens(ctx, gen, cli, p.gensVisibles())
	p.mu.Lock()
	if p.gen != gen {
		p.mu.Unlock()
		return
	}
	p.pret, p.coupe = true, false
	p.derniere = time.Now()
	p.sauverConvs()
	p.mu.Unlock()
	emitState("ready")
	p.listConversations(false, 0)
	go p.photoMoi()
	go p.boucleDirect(ctx, gen, cli)
	go p.boucleSondage(ctx, gen, cli)
}

// lireBoite: the list's ten most recent conversations, then groups.
// depart: at launch, what was read elsewhere is read here too.
func (p *Pont) lireBoite(ctx context.Context, gen int, cli *client, depart bool) error {
	for _, groupes := range []bool{false, true} {
		infos, lignes, err := cli.boite(ctx, groupes)
		if err != nil {
			if groupes && !errors.Is(err, errSession) && ctx.Err() == nil {
				log.Info().Str("err", err.Error()).Msg("liste : groupes non lus")
				return nil
			}
			return err
		}
		if !p.courant(gen) {
			return nil
		}
		p.mu.Lock()
		for _, ic := range infos {
			p.appliquerInfo(ic)
		}
		p.mu.Unlock()
		p.recevoir(ctx, gen, cli, lignes, depart)
		var chg []string
		p.mu.Lock()
		for _, ic := range infos {
			c := p.convs[ic.ID]
			if c == nil || c.Rang == 0 || ic.LuRang == 0 {
				continue
			}
			nonLu := !c.LastFromMe && c.Rang > ic.LuRang
			if depart && c.Unread != nonLu {
				c.Unread = nonLu
				chg = append(chg, c.ID)
			}
		}
		p.sale = p.sale || len(chg) > 0
		p.mu.Unlock()
	}
	return nil
}

// appliquerInfo: what the list says about a conversation. Call with p.mu held.
func (p *Pont) appliquerInfo(ic infoConv) *conv {
	c := p.convDe(ic.ID, ic.Court)
	c.Groupe = ic.Groupe
	c.Ticket = firstOf(ic.Ticket, c.Ticket)
	if c.Groupe {
		c.Titre, c.Photo = firstOf(ic.Titre, c.Titre), firstOf(ic.Photo, c.Photo)
		for _, id := range ic.Membres {
			p.ajouterMembre(c, id)
		}
	}
	p.sale = true
	return c
}

// convDe: the conversation, created if needed. Call with p.mu held.
func (p *Pont) convDe(id string, court uint64) *conv {
	c := p.convs[id]
	if c == nil {
		c = &conv{ID: id, Groupe: !estDirecte(id)}
		if a := autre(id, p.me); a != "" {
			c.Membres = []string{a}
		}
		p.convs[id] = c
		p.sale = true
	}
	if court != 0 {
		c.Court = court
	}
	return c
}

func (p *Pont) ajouterMembre(c *conv, id string) {
	if id == "" || id == p.me {
		return
	}
	for _, m := range c.Membres {
		if m == id {
			return
		}
	}
	c.Membres = append(c.Membres, id)
	p.sale = true
}

// lireFil: the messages since last time (the last month, the first time).
// Not essential: without it, the list is enough.
func (p *Pont) lireFil(ctx context.Context, gen int, cli *client, depart bool) bool {
	p.mu.Lock()
	f, refus := p.fil, p.filRefus
	p.mu.Unlock()
	if refus {
		return false
	}
	debut := uint64(time.Now().AddDate(0, 0, -joursDepart).UnixMicro())
	for i := range f {
		f[i] = max(f[i], debut)
	}
	for range pagesDepart {
		l, suite, encore, err := cli.depuis(ctx, f, parPage)
		if err != nil {
			if ctx.Err() == nil {
				log.Info().Str("err", err.Error()).Msg("fil des messages : non lu")
				var es *errStatut
				if errors.As(err, &es) || errors.Is(err, errProto) {
					p.mu.Lock()
					p.filRefus = true
					p.mu.Unlock()
				}
			}
			return false
		}
		if !p.courant(gen) {
			return false
		}
		p.recevoir(ctx, gen, cli, l, depart)
		f = suite
		p.mu.Lock()
		p.fil, p.sale = f, true
		p.mu.Unlock()
		if !encore {
			break
		}
	}
	return true
}

// ---- People ----

// gensVisibles: the people of the most recent conversations.
func (p *Pont) gensVisibles() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	vus := map[string]bool{p.me: true}
	var l []string
	for _, c := range p.triees() {
		for _, m := range c.Membres {
			if !vus[m] && len(l) < maxGens {
				vus[m] = true
				l = append(l, m)
			}
		}
	}
	return l
}

// chargerGens: names and photos, 20 people per request.
func (p *Pont) chargerGens(ctx context.Context, gen int, cli *client, ids []string) {
	for len(ids) > 0 && ctx.Err() == nil {
		n := min(20, len(ids))
		l, err := cli.profils(ctx, ids[:n])
		ids = ids[n:]
		if err != nil {
			log.Info().Str("err", err.Error()).Msg("profils : non lus")
			return
		}
		p.mu.Lock()
		if p.gen == gen {
			for _, pe := range l {
				p.gens[pe.ID] = pe
			}
			p.nommerMessages()
			p.sale = true
		}
		p.mu.Unlock()
	}
}

// nommerMessages: the messages that came in before their author's name.
// Call with p.mu held.
func (p *Pont) nommerMessages() {
	for _, l := range p.msgs {
		for i := range l {
			if l[i].Sender == "" && !l[i].FromMe {
				l[i].Sender = p.nomDe(l[i].SenderID)
			}
		}
	}
}

// inconnus: the people of these rows without a name.
func (p *Pont) inconnus(l []ligne) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	vus := map[string]bool{"": true, p.me: true}
	var r []string
	for _, lg := range l {
		for _, id := range []string{lg.De, autre(lg.Conv, p.me)} {
			if !vus[id] {
				vus[id] = true
				if _, connu := p.gens[id]; !connu {
					r = append(r, id)
				}
			}
		}
	}
	return r
}

// nomDe: a person's name. Call with p.mu held.
func (p *Pont) nomDe(id string) string { return p.gens[id].Nom }

// ---- The list ----

// nomConv: call with p.mu held.
func (p *Pont) nomConv(c *conv) string {
	if c.Titre != "" {
		return c.Titre
	}
	var noms []string
	for _, m := range c.Membres {
		if n := p.nomDe(m); n != "" {
			noms = append(noms, n)
		}
	}
	if len(noms) == 0 {
		return "Conversation TikTok"
	}
	if len(noms) > 4 {
		noms = append(noms[:4], "…")
	}
	return strings.Join(noms, ", ")
}

// out: call with p.mu held.
func (p *Pont) out(c *conv) Conversation {
	o := Conversation{
		ID: c.ID, Name: p.nomConv(c), Preview: c.Preview, FromMe: c.LastFromMe, Time: c.Time,
		Unread: c.Unread, Group: c.Groupe, Members: []string{},
	}
	for _, m := range c.Membres {
		if n := p.nomDe(m); n != "" {
			o.Members = append(o.Members, n)
		}
	}
	return o
}

// triees: the conversations with a message, newest first. Call with p.mu held.
func (p *Pont) triees() []*conv {
	var l []*conv
	for _, c := range p.convs {
		if c.Time > 0 {
			l = append(l, c)
		}
	}
	sort.Slice(l, func(i, j int) bool {
		if l[i].Time != l[j].Time {
			return l[i].Time > l[j].Time
		}
		return l[i].ID < l[j].ID
	})
	return l
}

func (p *Pont) listConversations(archive bool, count int) {
	if count <= 0 {
		count = 100
	}
	count = min(count, 300)
	items := []Conversation{}
	ev := map[string]any{}
	if archive {
		ev["folder"] = "archive" // none at TikTok (Jasette's own)
	} else {
		p.mu.Lock()
		items = append(items, p.outNouvelles()...)
		for _, c := range p.triees() {
			if len(items) < count {
				items = append(items, p.out(c))
			}
		}
		p.mu.Unlock()
	}
	ev["items"] = items
	emit("conversations", ev)
	if !archive {
		go p.fetchAvatars(items)
	}
}

func (p *Pont) emitConv(id string) {
	p.mu.Lock()
	c := p.convs[id]
	if c == nil || c.Time == 0 {
		p.mu.Unlock()
		return
	}
	item := p.out(c)
	p.mu.Unlock()
	emit("conversation", map[string]any{"item": item})
}

// ---- Messages in memory ----

// remember keeps (or replaces) a message, sorted by time. Call with p.mu held.
func (p *Pont) remember(m Message) {
	l := p.msgs[m.Conv]
	for i := range l {
		if l[i].ID == m.ID {
			old := l[i]
			m.TmpID = firstOf(m.TmpID, old.TmpID)
			if m.FromMe && old.Status == "OUTGOING_READ" {
				m.Status = old.Status
			}
			l[i] = m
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
	if c.LastID != "" && c.LastID != m.ID && m.rang < c.Rang {
		return
	}
	c.LastID, c.Preview, c.LastFromMe = m.ID, apercu(m), m.FromMe
	c.Time, c.Rang = m.Time, max(c.Rang, m.rang)
	p.sale = true
}
