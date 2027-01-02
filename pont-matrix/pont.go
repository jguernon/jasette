package main

// The Matrix session: login, the /sync loop, and the in-memory state of
// rooms and messages.

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// In memory: at most this many messages per conversation.
const maxEnMem = 300

// One /messages page at most.
const maxPage = 50

// A reaction seen (to remove it on redaction, and to find mine).
type reactionMem struct {
	conv, target, key, sender string
}

// lotSync: what one /sync response changed, announced at its end.
type lotSync struct {
	direct    bool // an incremental sync (not the first): announce messages
	ordre     []string
	messages  map[string]Message
	convs     map[string]bool
	supprimes []string
}

func (l *lotSync) ajouter(m Message) {
	if _, ok := l.messages[m.ID]; !ok {
		l.ordre = append(l.ordre, m.ID)
	}
	l.messages[m.ID] = m
}

type Pont struct {
	call *matrixCall // protected by mu
	ctx  context.Context

	mu      sync.Mutex
	sf      *sessionFile
	cli     *mautrix.Client
	syncer  *mautrix.DefaultSyncer
	crypto  *chiffreur
	gen     int // the current session; an old session's /sync loop stops
	ready   bool
	stop    context.CancelFunc
	me      string
	monNom  string
	monAvat string
	ssss    bool // the account has secret storage (a recovery key exists)

	salons   map[string]*salon
	direct   map[string][]string  // m.direct: person → rooms
	msgs     map[string][]Message // per conversation, oldest to newest
	older    map[string]string    // conversation → token of the older page
	reacts   map[string]reactionMem
	chiffres map[string]*event.Event // encrypted events not readable (retried after cle_recuperation)
	avatars  map[string]string       // conversation or space → mxc already announced
	dlEnvol  map[string]bool
	sale     bool // salons.json needs rewriting
	lot      *lotSync

	annuaire   map[string]*mautrix.PublicRoomInfo // room id → last directory result
	rest       throttle                           // REST requests on user action
	annuaireT  throttle                           // /publicRooms: one per second
	httpCli    *http.Client
	decouverte string // « https » (tests: « http »)
}

func newPont(ctx context.Context) *Pont {
	p := &Pont{
		ctx:        ctx,
		rest:       throttle{gap: 150 * time.Millisecond},
		annuaireT:  throttle{gap: time.Second},
		httpCli:    &http.Client{Timeout: 90 * time.Second},
		decouverte: "https",
	}
	p.vider()
	return p
}

// vider: no account in memory.
func (p *Pont) vider() {
	if p.call != nil {
		p.finishCall("offline")
	}
	p.salons = map[string]*salon{}
	p.direct = map[string][]string{}
	p.msgs = map[string][]Message{}
	p.older = map[string]string{}
	p.reacts = map[string]reactionMem{}
	p.chiffres = map[string]*event.Event{}
	p.avatars = map[string]string{}
	p.dlEnvol = map[string]bool{}
	p.annuaire = map[string]*mautrix.PublicRoomInfo{}
}

// cx: the classification context. Call with p.mu held.
func (p *Pont) cx() contexte {
	return contexte{me: p.me, monServ: serveurDe(p.me), salons: p.salons}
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
	p.me = sf.UserID
	p.salons = loadSalons()
	p.mu.Unlock()
	emitState("connecting")
	if !p.connect(false) {
		go p.plusTard(false)
	}
}

// decouvrir: the client API base URL of a server name (.well-known/matrix/
// client), or the address given as is.
func (p *Pont) decouvrir(ctx context.Context, server string) (string, error) {
	server = strings.TrimSpace(server)
	if strings.HasPrefix(server, "https://") || strings.HasPrefix(server, "http://") {
		return strings.TrimRight(server, "/"), nil
	}
	server = strings.TrimRight(strings.TrimPrefix(server, "@"), "/")
	if server == "" || strings.ContainsAny(server, " /?#@") {
		return "", errors.New("adresse de serveur Matrix invalide")
	}
	base := p.decouverte + "://" + server
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/.well-known/matrix/client", nil)
	if err != nil {
		return "", err
	}
	resp, err := p.httpCli.Do(req)
	if err != nil {
		return base, nil // no .well-known: the server itself
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return base, nil
	}
	var wk struct {
		Homeserver struct {
			BaseURL string `json:"base_url"`
		} `json:"m.homeserver"`
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if json.Unmarshal(b, &wk) != nil || wk.Homeserver.BaseURL == "" {
		return base, nil
	}
	u, err := url.Parse(wk.Homeserver.BaseURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != p.decouverte) || u.Host == "" {
		return base, nil
	}
	return strings.TrimRight(wk.Homeserver.BaseURL, "/"), nil
}

// expliquerLogin: the homeserver's refusals, in plain words.
func expliquerLogin(err error) error {
	switch {
	case errors.Is(err, mautrix.MForbidden):
		return errors.New("Matrix : identifiant ou mot de passe incorrect")
	case errors.Is(err, mautrix.MUserDeactivated):
		return errors.New("Matrix : ce compte est désactivé")
	case errors.Is(err, mautrix.MLimitExceeded):
		return errors.New("Matrix : trop d'essais, réessayez dans quelques minutes")
	case errors.Is(err, mautrix.MUnknown) && strings.Contains(strings.ToLower(err.Error()), "token"):
		return errors.New("Matrix : jeton d'authentification unique invalide ou expiré, recommencez")
	}
	var he mautrix.HTTPError
	if errors.As(err, &he) && he.Response != nil && he.Response.StatusCode == http.StatusNotFound {
		return errors.New("Matrix : ce serveur ne répond pas comme un serveur Matrix")
	}
	return fmt.Errorf("Matrix : %s", erreurCourte(err))
}

// login: password or single sign-on token.
func (p *Pont) login(cmd Cmd) {
	user := strings.TrimSpace(firstOf(cmd.User, cmd.Number))
	server := strings.TrimSpace(cmd.Server)
	if server == "" && estMXID(user) {
		server = serveurDe(user)
	}
	fail := func(err error) {
		emitErr("login", err)
		emitState("unpaired")
	}
	if server == "" {
		fail(errors.New("indiquez le serveur Matrix (par exemple matrix.org) ou un identifiant complet @nom:serveur"))
		return
	}
	req := &mautrix.ReqLogin{InitialDeviceDisplayName: "Jasette"}
	switch {
	case cmd.LoginToken != "":
		req.Type, req.Token = mautrix.AuthTypeToken, strings.TrimSpace(cmd.LoginToken)
	case cmd.Password != "" && user != "":
		req.Type, req.Password = mautrix.AuthTypePassword, cmd.Password
		req.Identifier = mautrix.UserIdentifier{Type: mautrix.IdentifierTypeUser, User: user}
	default:
		fail(errors.New("il manque l'identifiant ou le mot de passe"))
		return
	}
	p.arreter()
	emitState("pairing")
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	base, err := p.decouvrir(ctx, server)
	if err != nil {
		fail(err)
		return
	}
	cli, err := mautrix.NewClient(base, "", "")
	if err != nil {
		fail(err)
		return
	}
	cli.Client = p.httpCli
	cli.Log = log.With().Str("matrix", "client").Logger().Level(zerolog.WarnLevel)
	resp, err := cli.Login(ctx, req)
	if err != nil {
		log.Warn().Str("err", erreurCourte(err)).Msg("connexion refusée")
		fail(expliquerLogin(err))
		return
	}
	if resp.WellKnown != nil && resp.WellKnown.Homeserver.BaseURL != "" {
		if u, e := url.Parse(resp.WellKnown.Homeserver.BaseURL); e == nil && (u.Scheme == "https" || u.Scheme == p.decouverte) {
			base = strings.TrimRight(resp.WellKnown.Homeserver.BaseURL, "/")
		}
	}
	cle := make([]byte, 32)
	_, _ = rand.Read(cle)
	sf := &sessionFile{
		Homeserver:  base,
		UserID:      string(resp.UserID),
		AccessToken: resp.AccessToken,
		DeviceID:    string(resp.DeviceID),
		PickleKey:   base64.StdEncoding.EncodeToString(cle),
	}
	// A new device: the old crypto database and rooms belong to another one.
	p.fermerCrypto()
	removeSession()
	p.mu.Lock()
	p.vider()
	p.sf = sf
	p.me = sf.UserID
	p.monNom = ""
	p.mu.Unlock()
	if err := saveSession(sf); err != nil {
		log.Warn().Err(err).Msg("session.json")
	}
	log.Info().Str("appareil", sf.DeviceID).Msg("connecté à Matrix")
	emit("paired", nil)
	if !p.connect(true) {
		go p.plusTard(true)
	}
}

// newClient: the Matrix client of a session.
func (p *Pont) newClient(sf *sessionFile) (*mautrix.Client, error) {
	cli, err := mautrix.NewClient(sf.Homeserver, id.UserID(sf.UserID), sf.AccessToken)
	if err != nil {
		return nil, err
	}
	cli.DeviceID = id.DeviceID(sf.DeviceID)
	cli.Client = p.httpCli
	cli.DefaultHTTPRetries = 1
	// mautrix's logs: warnings only (never any content).
	cli.Log = log.With().Str("matrix", "client").Logger().Level(zerolog.WarnLevel)
	return cli, nil
}

// connect: client, encryption, then the /sync loop. false: a transient
// failure (no network), the caller retries later (plusTard).
func (p *Pont) connect(fromLogin bool) bool {
	p.mu.Lock()
	sf := p.sf
	p.mu.Unlock()
	if sf == nil {
		emitState("unpaired")
		return true
	}
	cli, err := p.newClient(sf)
	if err != nil {
		emitErr("login", err)
		emitState("unpaired")
		return true
	}
	syncer := mautrix.NewDefaultSyncer()
	cli.Syncer = syncer
	ctx, annule := context.WithCancel(p.ctx)
	c, err := ouvrirChiffreur(ctx, cli, sf, syncer, p)
	if err != nil {
		if estErrJeton(err) {
			annule()
			p.sessionPerdue(err)
			return true
		}
		if transitoire(err) {
			// No network yet: the whole connection is retried later, never
			// a session without encryption by accident.
			annule()
			log.Warn().Str("err", erreurCourte(err)).Msg("connexion : nouvel essai plus tard")
			emitState("reconnecting")
			return false
		}
		// Without encryption the bridge still works for unencrypted rooms.
		log.Warn().Str("err", erreurCourte(err)).Msg("chiffrement indisponible")
		emitErr("chiffrement", fmt.Errorf("chiffrement de bout en bout indisponible : %s", erreurCourte(err)))
		c = nil
	}
	p.enregistrer(syncer)
	p.mu.Lock()
	p.gen++
	gen := p.gen
	p.cli = cli
	p.syncer = syncer
	p.crypto = c
	p.stop = annule
	p.mu.Unlock()
	go p.syncLoop(ctx, gen, fromLogin)
	return true
}

// transitoire: a network failure or a server error (retry), not a refusal.
func transitoire(err error) bool {
	var he mautrix.HTTPError
	if errors.As(err, &he) {
		return he.Response == nil || he.Response.StatusCode >= 500 || he.Response.StatusCode == http.StatusTooManyRequests
	}
	var ue *url.Error
	return errors.As(err, &ue) || errors.Is(err, context.DeadlineExceeded)
}

// plusTard: new connection attempts, with an increasing wait, until one
// works or the session changes (login, unpair).
func (p *Pont) plusTard(fromLogin bool) {
	p.mu.Lock()
	gen := p.gen
	p.mu.Unlock()
	attente := 30 * time.Second
	for {
		select {
		case <-time.After(attente):
		case <-p.ctx.Done():
			return
		}
		p.mu.Lock()
		meme := p.gen == gen && p.sf != nil
		p.mu.Unlock()
		if !meme || p.connect(fromLogin) {
			return
		}
		attente = min(attente*2, 10*time.Minute)
	}
}

// enregistrer: our sync handlers (after the crypto ones: to-device keys are
// processed before the timeline).
func (p *Pont) enregistrer(syncer *mautrix.DefaultSyncer) {
	syncer.OnSync(p.surSync)
	syncer.OnEvent(p.surEvenement)
}

// arreter: the current /sync loop stops.
func (p *Pont) arreter() {
	p.mu.Lock()
	if p.call != nil {
		p.finishCall("offline")
	}
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
	p.gen++
	p.ready = false
	p.mu.Unlock()
}

func (p *Pont) fermerCrypto() {
	p.mu.Lock()
	c := p.crypto
	p.crypto = nil
	p.mu.Unlock()
	if c != nil {
		c.fermer()
	}
}

// estErrJeton: the homeserver rejects the access token (logged out
// elsewhere, device deleted).
func estErrJeton(err error) bool {
	return errors.Is(err, mautrix.MUnknownToken) || errors.Is(err, mautrix.MMissingToken)
}

func estLimite(err error) bool {
	var he mautrix.HTTPError
	if errors.As(err, &he) && he.Response != nil && he.Response.StatusCode == http.StatusTooManyRequests {
		return true
	}
	return errors.Is(err, mautrix.MLimitExceeded)
}

func erreurCourte(err error) string {
	s := err.Error()
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// sessionPerdue: the token is worthless now → unpaired.
func (p *Pont) sessionPerdue(err error) {
	log.Warn().Str("err", erreurCourte(err)).Msg("session Matrix perdue")
	emitErr("login", errors.New("Matrix a fermé la session (appareil déconnecté ou mot de passe changé) : reconnectez Matrix"))
	p.arreter()
	p.fermerCrypto()
	p.forget()
	emitState("unpaired")
}

// ---- The /sync loop ----

// The sync filter: few timeline events per room on the first sync, members
// loaded as needed, no presence.
const filtreSync = `{"room":{"timeline":{"limit":20,"lazy_load_members":true},"state":{"lazy_load_members":true}},"presence":{"not_types":["*"]}}`

func (p *Pont) syncLoop(ctx context.Context, gen int, fromLogin bool) {
	premier := true
	echecs := 0
	for ctx.Err() == nil {
		p.mu.Lock()
		cli, cur := p.cli, p.gen == gen
		p.mu.Unlock()
		if !cur || cli == nil {
			return
		}
		since, _ := cli.Store.LoadNextBatch(ctx, cli.UserID)
		timeout := 30000
		if premier {
			timeout = 0
		}
		resp, err := cli.FullSyncRequest(ctx, mautrix.ReqSync{Timeout: timeout, Since: since, FilterID: filtreSync, SetPresence: event.PresenceOffline})
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if estErrJeton(err) {
				p.sessionPerdue(err)
				return
			}
			echecs++
			log.Warn().Str("err", erreurCourte(err)).Int("echecs", echecs).Msg("sync")
			if echecs >= 3 && p.isReady() {
				p.mu.Lock()
				p.ready = false
				p.mu.Unlock()
				emitState("reconnecting")
			}
			attente := 5 * time.Second
			for i := 1; i < echecs && attente < 5*time.Minute; i++ {
				attente *= 2
			}
			if estLimite(err) {
				attente = max(attente, 30*time.Second)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(min(attente, 5*time.Minute)):
			}
			continue
		}
		echecs = 0
		p.traiterReponse(ctx, resp, since)
		if err := cli.Store.SaveNextBatch(ctx, cli.UserID, resp.NextBatch); err != nil {
			log.Warn().Err(err).Msg("jeton de reprise")
		}
		p.mu.Lock()
		if p.gen != gen {
			p.mu.Unlock()
			return
		}
		pret := p.ready
		p.ready = true
		if p.sale {
			saveSalons(p.salons)
			p.sale = false
		}
		p.mu.Unlock()
		if !pret {
			if premier {
				p.chargerProfil(ctx, cli)
			}
			p.emitAccount()
			p.emitChiffrement()
			emitState("ready")
			p.listConversations(false)
			go p.photoMoi(ctx)
		}
		premier = false
	}
}

// traiterReponse: one /sync response through the syncer (crypto first, then
// our handlers), then what changed is announced.
func (p *Pont) traiterReponse(ctx context.Context, resp *mautrix.RespSync, since string) {
	p.mu.Lock()
	p.lot = &lotSync{direct: since != "", messages: map[string]Message{}, convs: map[string]bool{}}
	syncer := p.syncer
	p.mu.Unlock()
	if err := syncer.ProcessResponse(ctx, resp, since); err != nil {
		log.Warn().Str("err", erreurCourte(err)).Msg("traitement du sync")
	}
	p.mu.Lock()
	lot := p.lot
	p.lot = nil
	p.mu.Unlock()
	if lot == nil || !lot.direct {
		return
	}
	for _, conv := range lot.supprimes {
		emit("deleted", map[string]any{"conv": conv})
	}
	for _, mid := range lot.ordre {
		m := lot.messages[mid]
		emit("message", map[string]any{"item": m})
		lot.convs[m.Conv] = true
	}
	for conv := range lot.convs {
		p.emitConv(conv, false)
	}
}

// annoncer: a message changed outside a sync (late decryption, command):
// in the current batch if there is one, otherwise right away. Call with
// p.mu held; returns the function that emits after unlocking.
func (p *Pont) annoncer(m Message) func() {
	if p.lot != nil {
		p.lot.ajouter(m)
		return func() {}
	}
	return func() {
		emit("message", map[string]any{"item": m})
		p.emitConv(m.Conv, false)
	}
}

func (p *Pont) salonDe(rid string) *salon { // call with p.mu held
	s := p.salons[rid]
	if s == nil {
		s = nouveauSalon(rid)
		for u, rooms := range p.direct {
			for _, r := range rooms {
				if r == rid {
					s.Direct, s.DirectAvec = true, u
				}
			}
		}
		p.salons[rid] = s
		p.sale = true
	}
	return s
}

// surSync: the room-level part of a /sync response (state, summary, unread
// counts, invitations, departures, m.direct). Timeline events come through
// surEvenement (decrypted ones included).
func (p *Pont) surSync(ctx context.Context, resp *mautrix.RespSync, since string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	lot := p.lot
	marquer := func(rid string) {
		if lot != nil {
			lot.convs[rid] = true
		}
		p.sale = true
	}
	for _, ev := range resp.AccountData.Events {
		if ev.Type.Type == "m.direct" {
			p.noterDirect(ev)
			for rid := range p.salons {
				marquer(rid)
			}
		}
	}
	for rid, room := range resp.Rooms.Join {
		r := string(rid)
		s := p.salonDe(r)
		ch := false
		if s.Invite {
			s.Invite = false
			ch = true
		}
		etats := room.State.Events
		if room.StateAfter != nil {
			etats = room.StateAfter.Events
		}
		for _, ev := range etats {
			ch = s.noteState(ev, p.me) || ch
		}
		for _, ev := range room.Timeline.Events {
			if ev.StateKey != nil {
				ch = s.noteState(ev, p.me) || ch
			}
		}
		if n := room.Summary.JoinedMemberCount; n != nil && *n != s.Joined {
			s.Joined = *n
			ch = true
		}
		if len(room.Summary.Heroes) > 0 {
			h := make([]string, 0, len(room.Summary.Heroes))
			for _, u := range room.Summary.Heroes {
				h = append(h, string(u))
			}
			s.Heroes = h
		}
		if u := room.UnreadNotifications; u != nil {
			if u.NotificationCount != s.Unread || u.HighlightCount != s.Mentions {
				s.Unread, s.Mentions = u.NotificationCount, u.HighlightCount
				ch = true
			}
		}
		if room.Timeline.PrevBatch != "" && (room.Timeline.Limited || s.PrevBatch == "") {
			s.PrevBatch = room.Timeline.PrevBatch
		}
		if ch {
			marquer(r)
		}
	}
	for rid, room := range resp.Rooms.Invite {
		r := string(rid)
		s := p.salonDe(r)
		s.Invite = true
		for _, ev := range room.State.Events {
			s.noteState(ev, p.me)
			if ev.Type.Type == "m.room.member" && ev.StateKey != nil && *ev.StateKey == p.me && s.LastTS == 0 {
				s.LastTS = ev.Timestamp
			}
		}
		if s.LastTS == 0 {
			s.LastTS = time.Now().UnixMilli()
		}
		marquer(r)
	}
	for rid := range resp.Rooms.Leave {
		r := string(rid)
		if _, ok := p.salons[r]; ok {
			delete(p.salons, r)
			delete(p.msgs, r)
			delete(p.older, r)
			p.sale = true
			if lot != nil {
				lot.supprimes = append(lot.supprimes, r)
				delete(lot.convs, r)
			}
		}
	}
	return true
}

// noterDirect: the m.direct account data (person → rooms). Call with p.mu held.
func (p *Pont) noterDirect(ev *event.Event) {
	var d map[string][]string
	if json.Unmarshal(ev.Content.VeryRaw, &d) != nil {
		b, _ := json.Marshal(ev.Content.Raw)
		_ = json.Unmarshal(b, &d)
	}
	p.direct = map[string][]string{}
	avec := map[string]string{}
	for u, rooms := range d {
		p.direct[u] = rooms
		for _, r := range rooms {
			avec[r] = u
		}
	}
	for rid, s := range p.salons {
		if u, ok := avec[rid]; ok {
			s.Direct, s.DirectAvec = true, u
		} else if !s.Invite {
			s.Direct, s.DirectAvec = false, ""
		}
	}
}

// surEvenement: a timeline event (or a decrypted one).
func (p *Pont) surEvenement(ctx context.Context, ev *event.Event) {
	src := ev.Mautrix.EventSource
	if ev.RoomID == "" || ev.StateKey != nil {
		return
	}
	if src&event.SourceTimeline == 0 && src&event.SourceDecrypted == 0 {
		return
	}
	if src&event.SourceLeave != 0 {
		return
	}
	p.mu.Lock()
	s := p.salons[string(ev.RoomID)]
	if s == nil {
		p.mu.Unlock()
		return
	}
	// The decryption handler delivers the plaintext or reports a missing key.
	// Publishing a placeholder here would leave a fake message per call signal.
	if ev.Type.Type == "m.room.encrypted" && p.crypto != nil && !redige(ev) {
		p.mu.Unlock()
		return
	}
	if ev.Type.IsCall() {
		delete(p.chiffres, string(ev.ID))
		if !s.Encrypted || src&event.SourceDecrypted != 0 {
			p.callEvent(s, ev)
		}
		p.mu.Unlock()
		return
	}
	out := p.traiterEvenement(s, ev, true)
	var apres []func()
	for _, m := range out {
		apres = append(apres, p.annoncer(m))
	}
	p.mu.Unlock()
	for _, f := range apres {
		f()
	}
}

// traiterEvenement: one room event (live or history): the messages it
// creates or changes. live: it may change the preview. Call with p.mu held.
func (p *Pont) traiterEvenement(s *salon, ev *event.Event, live bool) []Message {
	conv := s.ID
	nom := func(uid string) string { return s.nomDe(uid) }
	switch ev.Type.Type {
	case "m.room.encrypted":
		if ev.Mautrix.EventSource&event.SourceDecrypted != 0 {
			return nil
		}
		if old := p.recalled(conv, string(ev.ID)); !redige(ev) && old != nil && !old.enAttente && old.System != "undecryptable" {
			if ev.Mautrix.EventSource&event.SourceTimeline == 0 {
				return []Message{*old}
			}
			return nil // already decrypted
		}
		p.garderChiffre(ev)
		// Live: not readable yet (the key may come). History: for good,
		// until the recovery key.
		definitif := p.crypto == nil || ev.Mautrix.EventSource&event.SourceTimeline == 0
		m := chiffre(ev, conv, p.me, nom, definitif)
		if redige(ev) {
			m = retire(m)
		}
		p.remember(m)
		if live {
			p.noteLast(s, m)
		}
		return []Message{m}
	case "m.room.message", "m.sticker":
		if cible := remplace(ev); cible != "" {
			return p.appliquerEdition(s, ev, cible)
		}
		m, ok := convertir(ev, conv, p.me, nom)
		if !ok {
			return nil
		}
		delete(p.chiffres, string(ev.ID))
		p.completer(s, &m)
		if old := p.recalled(conv, m.ID); old != nil {
			m.TmpID = firstOf(m.TmpID, old.TmpID)
			if m.Reactions == nil {
				m.Reactions = old.Reactions
			}
			if old.Edited && !m.Edited && old.System == "" {
				// An edit seen before the original (history): keep it.
				m.Text, m.Edited = old.Text, true
			}
		}
		p.remember(m)
		if live {
			p.noteLast(s, m)
		}
		return []Message{m}
	case "m.reaction":
		return p.reaction(s, ev)
	case "m.room.redaction":
		return p.redaction(s, ev)
	}
	return nil
}

// garderChiffre: keeps an unreadable encrypted event, to retry after the
// recovery key (bounded). Call with p.mu held.
func (p *Pont) garderChiffre(ev *event.Event) {
	if len(p.chiffres) >= 500 {
		for k := range p.chiffres {
			delete(p.chiffres, k)
			break
		}
	}
	p.chiffres[string(ev.ID)] = ev
}

// completer: reply (quoted text, to me?) and mention. Call with p.mu held.
func (p *Pont) completer(s *salon, m *Message) {
	if m.ReplyTo != "" && m.ReplyText == "" {
		if old := p.recalled(s.ID, m.ReplyTo); old != nil {
			m.ReplyText = citeDe(*old, s.nomDe)
			m.ReplyToMe = old.FromMe && !m.FromMe
		} else {
			// Not in memory: the fallback's quote, if the sender put one.
			m.ReplyText = m.citeRepli
		}
		if m.ReplyText != "" && m.Kind != "admin" {
			m.Text = quoteLine(m.ReplyText) + m.Text
		}
	}
	if !m.FromMe && !m.MentionsMe {
		m.MentionsMe = mentionne(m.Text, p.monNom, localpart(p.me), p.me)
	}
}

// appliquerEdition: an m.replace: the target gets the new text.
func (p *Pont) appliquerEdition(s *salon, ev *event.Event, cible string) []Message {
	c := contenuMessage(ev)
	old := p.recalled(s.ID, cible)
	if old == nil {
		return nil
	}
	if old.SenderID != "" && old.SenderID != string(ev.Sender) || old.FromMe && string(ev.Sender) != p.me {
		return nil // only the author edits
	}
	m := *old
	tmp := Message{}
	remplirContenu(&tmp, c.NewContent, false, s.nomDe(string(ev.Sender)))
	m.Text = tmp.Text
	if len(tmp.Attachments) > 0 {
		m.Attachments = tmp.Attachments
	}
	if m.ReplyText != "" {
		m.Text = quoteLine(m.ReplyText) + m.Text
	}
	m.Edited = true
	p.remember(m)
	if s.LastID == m.ID {
		s.Preview = apercu(m)
		p.sale = true
	}
	return []Message{m}
}

// reaction: a received reaction (or mine, echoed back by /sync).
func (p *Pont) reaction(s *salon, ev *event.Event) []Message {
	var c struct {
		RelatesTo event.RelatesTo `json:"m.relates_to"`
	}
	_ = json.Unmarshal(ev.Content.VeryRaw, &c)
	cible, cle := string(c.RelatesTo.EventID), c.RelatesTo.Key
	if c.RelatesTo.Type != event.RelAnnotation || cible == "" || cle == "" {
		return nil
	}
	if _, deja := p.reacts[string(ev.ID)]; deja {
		return nil
	}
	p.reacts[string(ev.ID)] = reactionMem{conv: s.ID, target: cible, key: cle, sender: string(ev.Sender)}
	old := p.recalled(s.ID, cible)
	if old == nil {
		return nil
	}
	m := *old
	fromMe := string(ev.Sender) == p.me
	nom := ""
	if !fromMe {
		nom = s.nomDe(string(ev.Sender))
	}
	m.Reactions = append(append([]Reaction(nil), m.Reactions...), Reaction{Emoji: cleReaction(cle), Sender: nom, FromMe: fromMe, Actor: string(ev.Sender)})
	p.remember(m)
	return []Message{m}
}

// redaction: a removed message or reaction.
func (p *Pont) redaction(s *salon, ev *event.Event) []Message {
	cible := string(ev.Redacts)
	if cible == "" {
		cible = chaine(contenu(ev), "redacts")
	}
	if cible == "" {
		return nil
	}
	if r, ok := p.reacts[cible]; ok {
		delete(p.reacts, cible)
		old := p.recalled(r.conv, r.target)
		if old == nil {
			return nil
		}
		m := *old
		garde := []Reaction{}
		retiree := false
		for _, x := range m.Reactions {
			if !retiree && x.Actor == r.sender && x.Emoji == cleReaction(r.key) {
				retiree = true
				continue
			}
			garde = append(garde, x)
		}
		m.Reactions = garde
		p.remember(m)
		return []Message{m}
	}
	old := p.recalled(s.ID, cible)
	if old == nil {
		return nil
	}
	m := retire(*old)
	p.remember(m)
	if s.LastID == m.ID {
		s.Preview = m.Text
		p.sale = true
	}
	return []Message{m}
}

// ---- Account ----

// chargerProfil: my display name and photo.
func (p *Pont) chargerProfil(ctx context.Context, cli *mautrix.Client) {
	cctx, annule := context.WithTimeout(ctx, 20*time.Second)
	defer annule()
	prof, err := cli.GetProfile(cctx, cli.UserID)
	if err != nil || prof == nil {
		return
	}
	p.mu.Lock()
	p.monNom = strings.TrimSpace(prof.DisplayName)
	p.monAvat = string(prof.AvatarURL.CUString())
	p.mu.Unlock()
}

func (p *Pont) forget() {
	removeSession()
	p.mu.Lock()
	p.sf, p.cli, p.me, p.monNom, p.monAvat = nil, nil, "", "", ""
	p.vider()
	p.mu.Unlock()
}

// unpair: logs this device out at the homeserver (the device disappears
// from the account) and forgets everything.
func (p *Pont) unpair() {
	p.mu.Lock()
	cli := p.cli
	p.mu.Unlock()
	p.arreter()
	if cli != nil {
		ctx, annule := context.WithTimeout(p.ctx, 15*time.Second)
		if _, err := cli.Logout(ctx); err != nil {
			log.Warn().Str("err", erreurCourte(err)).Msg("déconnexion")
		}
		annule()
	}
	p.fermerCrypto()
	p.forget()
	emitState("unpaired")
}

func (p *Pont) shutdown() {
	p.mu.Lock()
	if p.sale && p.sf != nil {
		saveSalons(p.salons)
		p.sale = false
	}
	p.mu.Unlock()
	p.arreter()
	p.fermerCrypto()
}

func (p *Pont) emitAccount() {
	p.mu.Lock()
	me, nom := p.me, p.monNom
	p.mu.Unlock()
	if me == "" {
		return
	}
	emit("account", map[string]any{"service": serviceName(), "name": firstOf(nom, localpart(me)), "id": me, "email": "", "address": me})
}

// emitChiffrement: whether the user should give the recovery key.
func (p *Pont) emitChiffrement() {
	p.mu.Lock()
	sf, c, ssss := p.sf, p.crypto, p.ssss
	if sf == nil {
		p.mu.Unlock()
		return
	}
	verified, restored := sf.Verified, sf.KeyRestored
	p.mu.Unlock()
	emit("chiffrement", map[string]any{
		"available":        c != nil,
		"needs_key":        c != nil && ssss && !restored,
		"verified":         verified,
		"history_restored": restored,
	})
}

// api: the ready client, or a readable error.
func (p *Pont) api() (*mautrix.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cli == nil || p.me == "" {
		return nil, errors.New("Matrix n'est pas connecté")
	}
	return p.cli, nil
}

func (p *Pont) isReady() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ready
}

// ---- Conversations ----

func (p *Pont) listConversations(archive bool) {
	if archive {
		emit("conversations", map[string]any{"items": []Conversation{}, "folder": "archive"})
		return
	}
	p.mu.Lock()
	list := trierConvs(p.cx())
	p.mu.Unlock()
	emit("conversations", map[string]any{"items": list})
	go p.fetchAvatars(list)
}

func (p *Pont) emitConv(conv string, open bool) {
	p.mu.Lock()
	s := p.salons[conv]
	if s == nil || s.Space {
		// A space changed: its rooms carry its name.
		if s != nil && s.Space {
			var enfants []string
			for rid, e := range p.salons {
				if !e.Space {
					for _, par := range p.cx().parentsConnus(rid) {
						if par == conv {
							enfants = append(enfants, rid)
						}
					}
				}
			}
			p.mu.Unlock()
			for _, e := range enfants {
				p.emitConv(e, false)
			}
			return
		}
		p.mu.Unlock()
		return
	}
	item := s.convOut(p.cx())
	p.mu.Unlock()
	ev := map[string]any{"item": item}
	if open {
		ev["open"] = true
	}
	emit("conversation", ev)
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

func (p *Pont) recalled(conv, mid string) *Message { // call with p.mu held
	l := p.msgs[conv]
	for i := len(l) - 1; i >= 0; i-- {
		if l[i].ID == mid {
			return &l[i]
		}
	}
	return nil
}

// noteLast: a room's last message, for its preview. Call with p.mu held.
func (p *Pont) noteLast(s *salon, m Message) bool {
	if m.Time < s.LastTS && s.LastID != m.ID {
		return false
	}
	pre := apercu(m)
	changed := s.LastID != m.ID || s.Preview != pre || s.LastFromMe != m.FromMe
	s.LastID, s.LastTS, s.Preview, s.LastFromMe = m.ID, m.Time, pre, m.FromMe
	if changed {
		p.sale = true
		if p.lot != nil {
			p.lot.convs[s.ID] = true
		}
	}
	return changed
}
