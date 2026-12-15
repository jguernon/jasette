package main

// The Slack session: login, loading the workspaces, and the in-memory
// state of conversations, people and messages.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxConvs   = 200  // direct messages and group DMs in the list
	maxCanaux  = 2000 // channels in the list, all workspaces
	maxEnMem   = 400  // messages kept per conversation
	maxPage    = 100  // messages per history page
	maxPages   = 10   // pages of users.conversations per workspace
	maxApercus = 15   // DM previews read after loading
	maxNoms    = 60   // DM partners named after loading
)

// Kinds of conversations.
const (
	sorteIM     = "im"
	sorteMPIM   = "mpim"
	sortePublic = "public"
	sortePrive  = "private"
)

// canal: a conversation (DM, group DM or channel) of a workspace.
type canal struct {
	Equipe   string
	ID       string
	Sorte    string
	Nom      string
	User     string   // im: the other person
	Membres  []string // mpim: the handles in its name
	Created  int64
	LastTS   string
	Preview  string
	Connu    bool // the last message's preview is known
	FromMe   bool // the last message is mine
	LastRead string
	Mentions int
}

func (c *canal) conv() string { return c.Equipe + ":" + c.ID }

func (c *canal) grand() bool { return c.Sorte == sortePublic || c.Sorte == sortePrive }

func (c *canal) unread() bool {
	return c.LastTS != "" && !c.FromMe && compareTS(c.LastTS, c.LastRead) > 0
}

// personne: what we know about someone (gens.json).
type personne struct {
	Nom    string `json:"name"`
	Avatar string `json:"avatar,omitempty"`
	Bot    bool   `json:"bot,omitempty"`
	Vu     int64  `json:"seen"` // ms: when Slack was last asked
}

type reactionMem struct{ conv, target, key, sender string }

type Pont struct {
	ctx context.Context

	mu      sync.Mutex
	sf      *sessionFile
	api     *slackAPI
	gen     int // the current session; an old session's loops stop
	stop    context.CancelFunc
	ready   bool
	canaux  map[string]*canal    // conversation id → channel
	msgs    map[string][]Message // per conversation, oldest to newest
	gens    map[string]*personne // « team:user » → person
	essais  map[string]bool      // people asked of Slack this session
	avatars map[string]string    // conversation, author or workspace → address announced
	typing  map[string]*time.Timer
	envois  map[string]string // file id being sent → tmp_id
	planif  map[string]bool   // workspaces whose list is to be reloaded
	salesG  bool              // gens.json to rewrite

	rest throttle // the Web API
	cdn  throttle // files and photos
}

func newPont(ctx context.Context) *Pont {
	return &Pont{
		ctx:     ctx,
		canaux:  map[string]*canal{},
		msgs:    map[string][]Message{},
		gens:    map[string]*personne{},
		essais:  map[string]bool{},
		avatars: map[string]string{},
		typing:  map[string]*time.Timer{},
		envois:  map[string]string{},
		planif:  map[string]bool{},
		rest:    throttle{gap: 350 * time.Millisecond},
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
	p.gens = chargerGens()
	p.mu.Unlock()
	emitState("connecting")
	p.connect()
}

// login: the cookies and workspaces from the login window.
func (p *Pont) login(cookies map[string]string) {
	sf, err := lireConnexion(cookies)
	if err != nil {
		emitErr("login", err)
		emitState("unpaired")
		return
	}
	p.arreter()
	emitState("pairing")
	api := newSlackAPI(sf, &p.rest)
	ctx, annule := context.WithTimeout(p.ctx, 2*time.Minute)
	defer annule()
	var gardees []equipe
	var derniere error
	for _, e := range sf.Equipes {
		if err := p.verifier(ctx, api, &e); err != nil {
			log.Warn().Str("equipe", e.ID).Str("err", err.Error()).Msg("connexion : espace refusé")
			derniere = err
			continue
		}
		gardees = append(gardees, e)
	}
	if len(gardees) == 0 {
		if errors.Is(derniere, errSession) || derniere == nil {
			emitErr("login", errors.New("Slack refuse la session : reconnectez-vous dans la fenêtre, puis réessayez"))
		} else {
			emitErr("login", fmt.Errorf("Slack : %v", derniere))
		}
		emitState("unpaired")
		return
	}
	sf.Equipes = gardees
	p.mu.Lock()
	if p.sf == nil || !memesEquipes(p.sf, sf) {
		p.canaux = map[string]*canal{}
		p.msgs = map[string][]Message{}
		p.avatars = map[string]string{}
	}
	p.sf = sf
	if len(p.gens) == 0 {
		p.gens = chargerGens()
	}
	p.mu.Unlock()
	if err := saveSession(sf); err != nil {
		log.Warn().Err(err).Msg("session.json")
	}
	log.Info().Int("espaces", len(gardees)).Msg("connexion : session Slack acceptée")
	emit("paired", nil)
	p.connect()
}

func memesEquipes(a, b *sessionFile) bool {
	if len(a.Equipes) != len(b.Equipes) {
		return false
	}
	for i := range a.Equipes {
		if a.Equipes[i].ID != b.Equipes[i].ID || a.Equipes[i].Moi != b.Equipes[i].Moi {
			return false
		}
	}
	return true
}

// verifier: auth.test, which gives my user id in the workspace.
func (p *Pont) verifier(ctx context.Context, api *slackAPI, e *equipe) error {
	var r reponseAuth
	if err := api.call(ctx, e, "auth.test", nil, &r); err != nil {
		return err
	}
	if r.UserID == "" {
		return errors.New("auth.test sans utilisateur")
	}
	if r.TeamID != "" && r.TeamID != e.ID {
		// An Enterprise Grid workspace answers with its own id: keep the
		// one that comes with the token.
		log.Info().Str("equipe", e.ID).Msg("auth.test : autre identifiant d'espace")
	}
	e.Moi, e.MonNom = r.UserID, r.User
	e.Nom = firstOf(e.Nom, r.Team)
	if e.URL == "" {
		e.URL = r.URL
	}
	return nil
}

// connect: the loading loop, then one RTM socket per workspace.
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
	p.api = newSlackAPI(sf, &p.rest)
	p.mu.Unlock()
	go p.boucle(ctx, gen)
}

// arreter: the current session's loops stop.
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

// boucle: loads the workspaces (retrying on network errors), then starts
// their RTM sockets.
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
			p.sessionPerdue(err)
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
	for _, e := range p.equipes() {
		go p.rtm(ctx, gen, e.ID)
	}
	go p.apresChargement(ctx, gen)
}

// charger: every workspace's identity and conversations, then ready.
func (p *Pont) charger(ctx context.Context, gen int) error {
	p.mu.Lock()
	api := p.api
	p.mu.Unlock()
	var gardees []equipe
	var derniere error
	for _, e := range p.equipes() {
		if err := p.verifier(ctx, api, &e); err != nil {
			if errors.Is(err, errSession) {
				log.Warn().Str("equipe", e.ID).Msg("espace : session refusée, retiré")
				derniere = err
				p.oublierEquipe(e.ID)
				continue
			}
			return err
		}
		gardees = append(gardees, e)
	}
	if len(gardees) == 0 {
		return firstErr(derniere, errSession)
	}
	for i := range gardees {
		e := &gardees[i]
		var ti struct {
			Team struct {
				Name string `json:"name"`
				Icon struct {
					Image88     string `json:"image_88"`
					Image132    string `json:"image_132"`
					ImageDefalt bool   `json:"image_default"`
				} `json:"icon"`
			} `json:"team"`
		}
		if err := api.call(ctx, e, "team.info", nil, &ti); err == nil {
			e.Nom = firstOf(ti.Team.Name, e.Nom)
			if !ti.Team.Icon.ImageDefalt {
				e.Icone = firstOf(ti.Team.Icon.Image132, ti.Team.Icon.Image88)
			}
		} else if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := p.chargerCanaux(ctx, api, e); err != nil {
			return err
		}
	}
	p.mu.Lock()
	if p.gen != gen || p.sf == nil {
		p.mu.Unlock()
		return context.Canceled
	}
	p.sf.Equipes = gardees
	sf := *p.sf
	p.ready = true
	p.mu.Unlock()
	_ = saveSession(&sf)
	p.emitAccount()
	emitState("ready")
	p.listConversations(false)
	return nil
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// chargerCanaux: users.conversations (my channels, DMs and group DMs) and
// client.counts (read marks, mentions), merged into memory.
func (p *Pont) chargerCanaux(ctx context.Context, api *slackAPI, e *equipe) error {
	var tous []slackCanal
	curseur := ""
	for page := 0; page < maxPages; page++ {
		v := url.Values{"types": {"public_channel,private_channel,mpim,im"}, "exclude_archived": {"true"}, "limit": {"200"}}
		if curseur != "" {
			v.Set("cursor", curseur)
		}
		var r struct {
			Channels []slackCanal `json:"channels"`
			Meta     struct {
				NextCursor string `json:"next_cursor"`
			} `json:"response_metadata"`
		}
		if err := api.call(ctx, e, "users.conversations", v, &r); err != nil {
			return err
		}
		tous = append(tous, r.Channels...)
		curseur = r.Meta.NextCursor
		if curseur == "" {
			break
		}
	}
	var comptes reponseComptes
	if err := api.call(ctx, e, "client.counts", url.Values{"thread_counts_by_channel": {"false"}, "org_wide_aware": {"false"}}, &comptes); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Without counts: everything is taken as read.
		log.Info().Str("err", err.Error()).Msg("client.counts indisponible")
	}
	parID := map[string]compte{}
	for _, l := range [][]compte{comptes.Channels, comptes.MpIMs, comptes.IMs} {
		for _, c := range l {
			parID[c.ID] = c
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	vus := map[string]bool{}
	for _, sc := range tous {
		if sc.ID == "" || sc.IsArchived {
			continue
		}
		c := nouveauCanal(e.ID, sc)
		if old := p.canaux[c.conv()]; old != nil {
			c.LastTS, c.Preview, c.Connu, c.FromMe = old.LastTS, old.Preview, old.Connu, old.FromMe
		}
		if n, ok := parID[sc.ID]; ok {
			if compareTS(n.Latest, c.LastTS) > 0 {
				c.LastTS, c.Connu, c.Preview, c.FromMe = n.Latest, false, "", false
			}
			c.LastRead = n.LastRead
			c.Mentions = n.MentionCount
			if !n.HasUnreads && compareTS(c.LastRead, c.LastTS) < 0 {
				c.LastRead = c.LastTS
			}
		} else {
			c.LastRead = firstOf(sc.LastRead, c.LastTS)
		}
		// Messages received before the list knew the conversation.
		if l := p.msgs[c.conv()]; len(l) > 0 {
			noteLast(c, l[len(l)-1])
		}
		p.canaux[c.conv()] = c
		vus[c.conv()] = true
	}
	for id, c := range p.canaux {
		if c.Equipe == e.ID && !vus[id] {
			delete(p.canaux, id)
		}
	}
	return nil
}

var reMpim = regexp.MustCompile(`^mpdm-(.+)-\d+$`)

func nouveauCanal(team string, sc slackCanal) *canal {
	c := &canal{Equipe: team, ID: sc.ID, Nom: sc.Name, Created: sc.Created}
	switch {
	case sc.IsIM:
		c.Sorte, c.User = sorteIM, sc.User
	case sc.IsMpIM:
		c.Sorte = sorteMPIM
		if m := reMpim.FindStringSubmatch(sc.Name); m != nil {
			c.Membres = strings.Split(m[1], "--")
		}
	case sc.IsPrivate || (sc.IsGroup && !sc.IsChannel):
		c.Sorte = sortePrive
	default:
		c.Sorte = sortePublic
	}
	return c
}

// ---- Losing the session ----

// sessionPerdue: Slack no longer accepts the session → unpaired.
func (p *Pont) sessionPerdue(err error) {
	log.Warn().Str("err", err.Error()).Msg("session Slack perdue")
	emitErr("login", errors.New("Slack a fermé la session : reconnectez-vous"))
	p.arreter()
	p.forget()
	emitState("unpaired")
}

// oublierEquipe: a workspace that refuses the session leaves (its
// conversations too); the others stay.
func (p *Pont) oublierEquipe(team string) {
	p.mu.Lock()
	var partis []string
	if p.sf != nil {
		var l []equipe
		for _, e := range p.sf.Equipes {
			if e.ID != team {
				l = append(l, e)
			}
		}
		p.sf.Equipes = l
	}
	for id, c := range p.canaux {
		if c.Equipe == team {
			delete(p.canaux, id)
			partis = append(partis, id)
		}
	}
	var sf *sessionFile
	if p.sf != nil && len(p.sf.Equipes) > 0 {
		cp := *p.sf
		sf = &cp
	}
	p.mu.Unlock()
	if sf != nil {
		_ = saveSession(sf)
	}
	for _, id := range partis {
		emit("deleted", map[string]any{"conv": id})
	}
}

// equipePerdue: from an RTM loop, a workspace's session was refused.
func (p *Pont) equipePerdue(team string, err error) {
	p.mu.Lock()
	reste := 0
	if p.sf != nil {
		reste = len(p.sf.Equipes)
	}
	p.mu.Unlock()
	if reste <= 1 {
		p.sessionPerdue(err)
		return
	}
	emitErr("login", errors.New("Slack : un espace de travail a fermé la session ; reconnectez-vous pour le retrouver"))
	p.oublierEquipe(team)
}

func (p *Pont) forget() {
	removeSession()
	_ = os.Remove(gensPath())
	p.mu.Lock()
	p.sf, p.api = nil, nil
	p.canaux = map[string]*canal{}
	p.msgs = map[string][]Message{}
	p.gens = map[string]*personne{}
	p.essais = map[string]bool{}
	p.avatars = map[string]string{}
	p.envois = map[string]string{}
	p.mu.Unlock()
}

// unpair: forget the session on this machine. No auth.signout: the token
// belongs to the user's browser session, which we don't want to close.
func (p *Pont) unpair() {
	p.arreter()
	p.forget()
	emitState("unpaired")
}

func (p *Pont) shutdown() {
	p.sauverGens()
	p.arreter()
}

// ---- Accessors ----

func (p *Pont) equipes() []equipe {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sf == nil {
		return nil
	}
	return append([]equipe(nil), p.sf.Equipes...)
}

// equipeDe: a workspace (copy) and the API, or an error.
func (p *Pont) equipeDe(team string) (*equipe, *slackAPI, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sf == nil || p.api == nil {
		return nil, nil, errors.New("Slack n'est pas connecté")
	}
	for _, e := range p.sf.Equipes {
		if e.ID == team {
			cp := e
			return &cp, p.api, nil
		}
	}
	return nil, nil, errors.New("espace de travail Slack inconnu")
}

// moiDans: my user id in a workspace. Call with p.mu held.
func (p *Pont) moiDans(team string) string {
	if p.sf == nil {
		return ""
	}
	for _, e := range p.sf.Equipes {
		if e.ID == team {
			return e.Moi
		}
	}
	return ""
}

func (p *Pont) nomEquipe(team string) string { // call with p.mu held
	if p.sf != nil {
		for _, e := range p.sf.Equipes {
			if e.ID == team {
				return firstOf(e.Nom, e.Domaine, team)
			}
		}
	}
	return team
}

// decouper: « T…:C… » → team, channel.
func decouper(conv string) (string, string, bool) {
	t, c, ok := strings.Cut(conv, ":")
	if !ok || t == "" || c == "" {
		return "", "", false
	}
	return t, c, true
}

func (p *Pont) isReady() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ready
}

func (p *Pont) emitAccount() {
	eqs := p.equipes()
	if len(eqs) == 0 {
		return
	}
	e := eqs[0]
	p.mu.Lock()
	// Every workspace signed in to, not only the first one's name.
	var espaces []string
	for _, x := range eqs {
		if x.Nom != "" {
			espaces = append(espaces, x.Nom)
		}
	}
	nom := e.MonNom
	if g := p.gens[e.ID+":"+e.Moi]; g != nil && g.Nom != "" {
		nom = g.Nom
	}
	p.mu.Unlock()
	emit("account", map[string]any{"service": serviceName(), "name": nom, "id": e.ID + ":" + e.Moi, "email": "",
		"address": strings.Join(espaces, ", ")})
}

// ---- The resolver (names), with p.mu held ----

type resolveurPont struct{ p *Pont }

func (r resolveurPont) nomPersonne(team, uid string) string {
	if uid == "USLACKBOT" {
		return "Slackbot"
	}
	if g := r.p.gens[team+":"+uid]; g != nil {
		return g.Nom
	}
	return ""
}

func (r resolveurPont) nomCanal(team, cid string) string {
	if c := r.p.canaux[team+":"+cid]; c != nil && c.grand() {
		return c.Nom
	}
	return ""
}

// ---- Conversations ----

// nomConv: a conversation's name. Call with p.mu held.
func (p *Pont) nomConv(c *canal) string {
	r := resolveurPont{p}
	switch c.Sorte {
	case sorteIM:
		if c.User == p.moiDans(c.Equipe) {
			return firstOf(r.nomPersonne(c.Equipe, c.User), "Moi")
		}
		return firstOf(r.nomPersonne(c.Equipe, c.User), c.User)
	case sorteMPIM:
		return strings.Join(p.membres(c), ", ")
	}
	return c.Nom
}

// membres: a group DM's people (without me), by name when known. Call
// with p.mu held.
func (p *Pont) membres(c *canal) []string {
	moi := ""
	if g := p.gens[c.Equipe+":"+p.moiDans(c.Equipe)]; g != nil {
		moi = g.Nom
	}
	var moiHandle string
	if p.sf != nil {
		for _, e := range p.sf.Equipes {
			if e.ID == c.Equipe {
				moiHandle = e.MonNom
			}
		}
	}
	l := []string{}
	for _, h := range c.Membres {
		if h == moiHandle || (moi != "" && h == moi) {
			continue
		}
		l = append(l, h)
	}
	return l
}

func (p *Pont) convOut(c *canal) Conversation { // call with p.mu held
	out := Conversation{
		ID: c.conv(), Name: p.nomConv(c), Preview: c.Preview, FromMe: c.Connu && c.FromMe,
		Time: tsMillis(c.LastTS), Unread: c.unread(), Members: []string{},
	}
	if out.Time == 0 {
		out.Time = c.Created * 1000
	}
	switch c.Sorte {
	case sorteMPIM:
		out.Group = true
		out.Members = p.membres(c)
	case sortePublic, sortePrive:
		out.Group = true
		out.Large = true
		out.Kind = "server"
		out.Parent = c.Equipe
		out.ParentName = p.nomEquipe(c.Equipe)
		if out.Unread || c.Mentions > 0 {
			out.Mentions = c.Mentions
		}
	}
	return out
}

func (p *Pont) sortedConvs() []Conversation {
	p.mu.Lock()
	defer p.mu.Unlock()
	var list, salons []Conversation
	for _, c := range p.canaux {
		if c.grand() {
			salons = append(salons, p.convOut(c))
		} else {
			list = append(list, p.convOut(c))
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Time > list[j].Time })
	if len(list) > maxConvs {
		list = list[:maxConvs]
	}
	sort.Slice(salons, func(i, j int) bool {
		if salons[i].Parent != salons[j].Parent {
			return salons[i].Parent < salons[j].Parent
		}
		return salons[i].Name < salons[j].Name
	})
	if len(salons) > maxCanaux {
		salons = salons[:maxCanaux]
	}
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
	list := p.sortedConvs()
	emit("conversations", map[string]any{"items": list})
	go p.fetchAvatars(list)
}

func (p *Pont) emitConv(conv string, open bool) {
	p.mu.Lock()
	c := p.canaux[conv]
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

// planifierListe: a workspace's list is reloaded a few seconds later
// (channel joined, DM opened…), once for several events.
func (p *Pont) planifierListe(team string) {
	p.mu.Lock()
	if p.planif[team] {
		p.mu.Unlock()
		return
	}
	p.planif[team] = true
	gen := p.gen
	p.mu.Unlock()
	go func() {
		select {
		case <-p.ctx.Done():
			return
		case <-time.After(3 * time.Second):
		}
		p.mu.Lock()
		delete(p.planif, team)
		cur := p.gen == gen
		p.mu.Unlock()
		if cur {
			p.rechargerEquipe(team)
		}
	}()
}

// rechargerEquipe: a workspace's conversations and counts again (after an
// RTM reconnection, or a channel joined).
func (p *Pont) rechargerEquipe(team string) {
	e, api, err := p.equipeDe(team)
	if err != nil {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 2*time.Minute)
	defer annule()
	if err := p.chargerCanaux(ctx, api, e); err != nil {
		if errors.Is(err, errSession) {
			p.equipePerdue(team, err)
			return
		}
		log.Warn().Str("err", err.Error()).Msg("liste : rechargement raté")
		return
	}
	// A DM that appeared live (im_created, or opened elsewhere without the other
	// person writing): its partner's name is asked too, not only at startup
	// (connaitre: once per person and per run).
	p.mu.Lock()
	var inconnus []string
	for _, c := range p.canaux {
		if c.Equipe == team && c.Sorte == sorteIM && c.User != "" && p.gens[team+":"+c.User] == nil {
			inconnus = append(inconnus, c.User)
		}
	}
	p.mu.Unlock()
	if len(inconnus) > 0 {
		p.connaitre(ctx, team, inconnus, 10)
	}
	p.listConversations(false)
}

// apresChargement: the names of DM partners, then the previews of the most
// recent DMs (one message each), at the API's pace.
func (p *Pont) apresChargement(ctx context.Context, gen int) {
	p.mu.Lock()
	var dms []*canal
	for _, c := range p.canaux {
		if !c.grand() {
			dms = append(dms, c)
		}
	}
	sort.Slice(dms, func(i, j int) bool { return compareTS(dms[i].LastTS, dms[j].LastTS) > 0 })
	parEquipe := map[string][]string{}
	n := 0
	for _, c := range dms {
		if c.Sorte == sorteIM && n < maxNoms {
			parEquipe[c.Equipe] = append(parEquipe[c.Equipe], c.User)
			n++
		}
	}
	if p.sf != nil {
		for _, e := range p.sf.Equipes {
			parEquipe[e.ID] = append(parEquipe[e.ID], e.Moi)
		}
	}
	var apercus []*canal
	for _, c := range dms {
		if len(apercus) >= maxApercus {
			break
		}
		if !c.Connu && c.LastTS != "" {
			apercus = append(apercus, c)
		}
	}
	p.mu.Unlock()
	for team, uids := range parEquipe {
		p.connaitre(ctx, team, uids, maxNoms)
	}
	if !p.courant(gen) {
		return
	}
	p.emitAccount()
	p.photoMoi(ctx)
	p.listConversations(false)
	for _, c := range apercus {
		if ctx.Err() != nil || !p.courant(gen) {
			return
		}
		p.lireDernier(ctx, c.Equipe, c.ID)
	}
	if len(apercus) > 0 {
		p.listConversations(false)
	}
	p.sauverGens()
}

// lireDernier: a conversation's last message, for its preview.
func (p *Pont) lireDernier(ctx context.Context, team, ch string) {
	e, api, err := p.equipeDe(team)
	if err != nil {
		return
	}
	var r struct {
		Messages []slackMsg `json:"messages"`
	}
	if err := api.call(ctx, e, "conversations.history", url.Values{"channel": {ch}, "limit": {"1"}}, &r); err != nil {
		log.Info().Str("err", err.Error()).Msg("aperçu")
		return
	}
	if len(r.Messages) == 0 {
		return
	}
	p.connaitre(ctx, team, uidsDe(r.Messages), 5)
	conv := team + ":" + ch
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.canaux[conv]
	if c == nil {
		return
	}
	m, ok := convertir(&r.Messages[0], team, conv, p.moiDans(team), resolveurPont{p})
	if ok {
		p.remember(m)
		noteLast(c, m)
	}
}

// ---- People ----

var reMention = regexp.MustCompile(`<@([UW][A-Z0-9]+)`)

// uidsDe: the people a page needs (authors, mentions, reactions).
func uidsDe(ms []slackMsg) []string {
	var l []string
	for i := range ms {
		m := &ms[i]
		if m.User != "" {
			l = append(l, m.User)
		}
		for _, x := range reMention.FindAllStringSubmatch(m.Text, -1) {
			l = append(l, x[1])
		}
		for _, r := range m.Reactions {
			if len(r.Users) > 0 {
				l = append(l, r.Users[0])
			}
		}
	}
	return l
}

// connaitre: asks Slack (users.info, one by one, at the API's pace) for the
// people not known yet, or known for more than a day; at most « max ».
func (p *Pont) connaitre(ctx context.Context, team string, uids []string, max int) {
	e, api, err := p.equipeDe(team)
	if err != nil {
		return
	}
	var manquent []string
	p.mu.Lock()
	vus := map[string]bool{}
	hier := time.Now().Add(-24 * time.Hour).UnixMilli()
	for _, u := range uids {
		k := team + ":" + u
		if u == "" || u == "USLACKBOT" || vus[k] || p.essais[k] {
			continue
		}
		vus[k] = true
		if g := p.gens[k]; g != nil && g.Vu > hier {
			continue
		}
		p.essais[k] = true
		manquent = append(manquent, u)
		if len(manquent) >= max {
			break
		}
	}
	p.mu.Unlock()
	for _, u := range manquent {
		if ctx.Err() != nil {
			return
		}
		var r struct {
			User slackUser `json:"user"`
		}
		if err := api.call(ctx, e, "users.info", url.Values{"user": {u}}, &r); err != nil {
			log.Info().Str("err", err.Error()).Msg("personne : users.info raté")
			continue
		}
		p.noterPersonne(team, &r.User)
	}
}

// noterPersonne: a person seen (users.info, user_change). True if their
// name or photo changed.
func (p *Pont) noterPersonne(team string, u *slackUser) bool {
	if u.ID == "" {
		return false
	}
	g := &personne{Nom: u.nomAffiche(), Avatar: firstOf(u.Profile.Image192, u.Profile.Image72), Bot: u.IsBot, Vu: time.Now().UnixMilli()}
	p.mu.Lock()
	defer p.mu.Unlock()
	old := p.gens[team+":"+u.ID]
	p.gens[team+":"+u.ID] = g
	p.salesG = true
	return old == nil || old.Nom != g.Nom || old.Avatar != g.Avatar
}

func gensPath() string { return filepath.Join(skDir(), "gens.json") }

func chargerGens() map[string]*personne {
	m := map[string]*personne{}
	if b, err := os.ReadFile(gensPath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (p *Pont) sauverGens() {
	p.mu.Lock()
	if !p.salesG || p.sf == nil {
		p.mu.Unlock()
		return
	}
	b, err := json.Marshal(p.gens)
	p.salesG = false
	p.mu.Unlock()
	if err == nil {
		_ = writeWhole(gensPath(), b)
	}
}

// ---- Messages in memory ----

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

// noteLast: a conversation's last message, for its preview. True if the
// list line changed.
func noteLast(c *canal, m Message) bool {
	if compareTS(m.ID, c.LastTS) < 0 {
		return false
	}
	pre := apercu(m)
	changed := c.LastTS != m.ID || c.Preview != pre || c.FromMe != m.FromMe || !c.Connu
	c.LastTS, c.Preview, c.FromMe, c.Connu = m.ID, pre, m.FromMe, true
	if m.FromMe && compareTS(c.LastRead, m.ID) < 0 {
		// Writing reads the conversation (Slack does the same).
		c.LastRead = m.ID
		c.Mentions = 0
	}
	return changed
}

// jitter: a random delay around d (±20 %).
func jitter(d time.Duration) time.Duration {
	return d - d/5 + time.Duration(rand.Int64N(int64(d/5)*2+1))
}
