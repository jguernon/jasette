package main

// The Reddit session: the login (chat token), the /sync loop, and
// the in-memory state of rooms and messages.

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/id"
)

type reactionMem struct {
	conv, target, key, sender string
}

type Pont struct {
	ctx context.Context

	mu            sync.Mutex
	sf            *sessionFile
	cli           *mautrix.Client
	gen           int // the current session; an old session's /sync loop stops
	ready         bool
	stop          context.CancelFunc
	me            string // @t2_xxx:reddit.com
	monNom        string // the Reddit username
	salons        map[string]*salon
	msgs          map[string][]Message // per conversation, oldest to newest
	older         map[string]string    // conversation → token of the older page
	reacts        map[string]reactionMem
	noms          map[string]string // Matrix id → username (com.reddit.profile)
	icones        map[string]string // Matrix id → URL of their photo
	typing        map[string]map[string]bool
	avatars       map[string]string // conversation or person → address already announced
	inconnus      map[string]bool   // unknown room types already logged
	photos        *annuaire         // people's photos and subreddit icons (photos.go)
	auteursVoulus map[string]bool   // authors whose photo we're waiting for (sender_avatar)
	sale          bool              // salons.json needs rewriting

	refreshMu sync.Mutex // only one token renewal at a time

	rest throttle // matrix.redditspace.com and www.reddit.com
	cdn  throttle // images (i.redd.it…)

	httpCli *http.Client // /sync and REST, paced
	webCli  *http.Client // www.reddit.com (token), paced too
}

func newPont(ctx context.Context) *Pont {
	p := &Pont{
		ctx:           ctx,
		salons:        map[string]*salon{},
		msgs:          map[string][]Message{},
		older:         map[string]string{},
		reacts:        map[string]reactionMem{},
		noms:          map[string]string{},
		icones:        map[string]string{},
		typing:        map[string]map[string]bool{},
		avatars:       map[string]string{},
		inconnus:      map[string]bool{},
		photos:        nouvelAnnuaire(),
		auteursVoulus: map[string]bool{},
		rest:          throttle{gap: 350 * time.Millisecond},
		cdn:           throttle{gap: 200 * time.Millisecond},
	}
	p.httpCli = newHTTPClient(&p.rest, 75*time.Second)
	p.webCli = newHTTPClient(&p.rest, 45*time.Second)
	return p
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
	p.connect(false)
}

// login: the cookies from the login window (reddit.com).
func (p *Pont) login(raw map[string]string) {
	cookies := cleanCookies(raw)
	if cookies["reddit_session"] == "" && cookies["token_v2"] == "" {
		emitErr("login", errors.New("il manque le cookie reddit_session : connectez-vous sur reddit.com dans la fenêtre, puis réessayez"))
		emitState("unpaired")
		return
	}
	p.arreter()
	emitState("pairing")
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	tok, err := fetchToken(ctx, p.webCli, cookies)
	if err != nil {
		log.Warn().Str("err", err.Error()).Msg("connexion : pas de jeton de chat")
		emitErr("login", fmt.Errorf("Reddit : %v", err))
		emitState("unpaired")
		return
	}
	sf := &sessionFile{Cookies: cookies, Token: tok.Token, Expires: tok.Expires, UserID: matrixUserID(tok.Info.Account)}
	p.mu.Lock()
	if p.sf == nil || p.sf.UserID != sf.UserID {
		// Another account: we forget everything about the old one.
		p.salons = map[string]*salon{}
		p.msgs = map[string][]Message{}
		p.reacts = map[string]reactionMem{}
		p.avatars = map[string]string{}
	}
	p.sf = sf
	p.me = sf.UserID
	p.mu.Unlock()
	if err := saveSession(sf); err != nil {
		log.Warn().Err(err).Msg("session.json")
	}
	log.Info().Str("compte", tok.Info.Account).Time("echeance", tok.Expires).Msg("connexion : jeton de chat obtenu")
	emit("paired", nil)
	p.connect(true)
}

// newClient: the Matrix client (mautrix-go) with the token as Bearer.
func (p *Pont) newClient(sf *sessionFile) (*mautrix.Client, error) {
	cli, err := mautrix.NewClient(matrixBase, id.UserID(sf.UserID), sf.Token)
	if err != nil {
		return nil, err
	}
	cli.Client = p.httpCli
	cli.UserAgent = browserUA
	cli.DefaultHTTPRetries = 1
	// mautrix's logs: warnings only (never any content).
	cli.Log = log.With().Str("matrix", "client").Logger().Level(zerolog.WarnLevel)
	return cli, nil
}

// connect: Matrix client, account, then the /sync loop.
func (p *Pont) connect(fromLogin bool) {
	p.mu.Lock()
	sf := p.sf
	p.mu.Unlock()
	if sf == nil {
		emitState("unpaired")
		return
	}
	if aRenouveler(sf.Expires, time.Now()) {
		if err := p.refreshToken(p.ctx, sf.Token); err != nil {
			if p.sessionPerdue(err) {
				return
			}
			log.Warn().Str("err", err.Error()).Msg("jeton : renouvellement raté, essai avec l'ancien")
		}
		p.mu.Lock()
		sf = p.sf
		p.mu.Unlock()
		if sf == nil {
			return
		}
	}
	cli, err := p.newClient(sf)
	if err != nil {
		emitErr("login", err)
		emitState("unpaired")
		return
	}
	ctx, annule := context.WithCancel(p.ctx)
	p.mu.Lock()
	p.gen++
	gen := p.gen
	p.cli = cli
	p.stop = annule
	p.mu.Unlock()
	go p.syncLoop(ctx, gen, fromLogin)
	go p.boucleJeton(ctx, gen)
	go p.bouclePhotos(ctx)
}

// arreter: the current /sync loop stops.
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

// ---- The token ----

// refreshToken: a fresh token (only one renewal at a time). « vu »:
// the token the caller had; if someone else already replaced it, nothing to do.
func (p *Pont) refreshToken(ctx context.Context, vu string) error {
	p.refreshMu.Lock()
	defer p.refreshMu.Unlock()
	p.mu.Lock()
	sf := p.sf
	p.mu.Unlock()
	if sf == nil {
		return errSession
	}
	if sf.Token != vu && !aRenouveler(sf.Expires, time.Now()) {
		return nil
	}
	cookies := map[string]string{}
	for k, v := range sf.Cookies {
		cookies[k] = v
	}
	cctx, annule := context.WithTimeout(ctx, time.Minute)
	defer annule()
	tok, err := fetchToken(cctx, p.webCli, cookies)
	if err != nil {
		return err
	}
	if sf.UserID != "" && matrixUserID(tok.Info.Account) != sf.UserID {
		return fmt.Errorf("%w (le jeton neuf est celui d'un autre compte)", errSession)
	}
	neuf := *sf
	neuf.Cookies, neuf.Token, neuf.Expires = cookies, tok.Token, tok.Expires
	p.mu.Lock()
	p.sf = &neuf
	if p.cli != nil {
		p.cli.AccessToken = tok.Token
	}
	p.mu.Unlock()
	_ = saveSession(&neuf)
	log.Info().Time("echeance", tok.Expires).Msg("jeton de chat renouvelé")
	return nil
}

// boucleJeton: renews the token one hour before it expires.
func (p *Pont) boucleJeton(ctx context.Context, gen int) {
	for {
		p.mu.Lock()
		sf := p.sf
		cur := p.gen == gen
		p.mu.Unlock()
		if sf == nil || !cur {
			return
		}
		attente := time.Until(sf.Expires.Add(-refreshAvant))
		if attente < time.Minute {
			attente = time.Minute
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(attente):
		}
		if err := p.refreshToken(ctx, sf.Token); err != nil {
			if p.sessionPerdue(err) {
				return
			}
			log.Warn().Str("err", err.Error()).Msg("jeton : renouvellement raté, nouvel essai plus tard")
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Minute):
			}
		}
	}
}

// sessionPerdue: the cookies are worthless now → unpaired. Returns true if
// so (the caller stops).
func (p *Pont) sessionPerdue(err error) bool {
	if !errors.Is(err, errSession) {
		return false
	}
	log.Warn().Str("err", err.Error()).Msg("session Reddit perdue")
	emitErr("login", err)
	p.arreter()
	p.forget()
	emitState("unpaired")
	return true
}

// estErrJeton: Matrix rejects the token (expired or revoked).
func estErrJeton(err error) bool {
	if err == nil {
		return false
	}
	var he mautrix.HTTPError
	if errors.As(err, &he) {
		if he.Response != nil && he.Response.StatusCode == http.StatusUnauthorized {
			return true
		}
		if he.RespError != nil && strings.Contains(he.RespError.ErrCode, "TOKEN") {
			return true
		}
	}
	return errors.Is(err, mautrix.MUnknownToken) || errors.Is(err, mautrix.MMissingToken)
}

func estLimite(err error) bool {
	var he mautrix.HTTPError
	if errors.As(err, &he) && he.Response != nil && he.Response.StatusCode == http.StatusTooManyRequests {
		return true
	}
	return errors.Is(err, mautrix.MLimitExceeded)
}

// ---- Account ----

func (p *Pont) forget() {
	removeSession()
	p.mu.Lock()
	p.sf, p.cli, p.me, p.monNom = nil, nil, "", ""
	p.salons = map[string]*salon{}
	p.msgs = map[string][]Message{}
	p.older = map[string]string{}
	p.reacts = map[string]reactionMem{}
	p.noms = map[string]string{}
	p.icones = map[string]string{}
	p.avatars = map[string]string{}
	p.auteursVoulus = map[string]bool{}
	p.mu.Unlock()
	p.photos.oublier()
}

// unpair: forget the session. No /logout: the chat token belongs to the
// user's reddit.com session, which we don't want to close.
func (p *Pont) unpair() {
	p.arreter()
	p.forget()
	emitState("unpaired")
}

func (p *Pont) shutdown() {
	p.mu.Lock()
	sale := p.sale
	salons := p.salons
	p.mu.Unlock()
	if sale && p.sf != nil {
		saveSalons(salons)
	}
	p.arreter()
}

func (p *Pont) emitAccount() {
	p.mu.Lock()
	me, nom := p.me, p.monNom
	p.mu.Unlock()
	if me == "" {
		return
	}
	emit("account", map[string]any{"service": serviceName(), "name": firstOf(nom, nomCompte(me)), "id": me, "email": ""})
}

// api: the ready client, or a readable error.
func (p *Pont) api() (*mautrix.Client, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cli == nil || p.me == "" {
		return nil, errors.New("Reddit n'est pas connecté")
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
	list := trierConvs(p.salons, p.me, p.noms)
	p.mu.Unlock()
	emit("conversations", map[string]any{"items": list})
	go p.fetchAvatars(list)
}

func (p *Pont) emitConv(conv string) {
	p.mu.Lock()
	s := p.salons[conv]
	if s == nil || s.Hidden || s.Spam {
		p.mu.Unlock()
		return
	}
	item := s.convOut(p.me, p.noms)
	p.mu.Unlock()
	emit("conversation", map[string]any{"item": item})
}

// ---- Messages in memory ----

// remember keeps (or replaces) a message, sorted by time. Call with p.mu held.
func (p *Pont) remember(m Message) {
	l := p.msgs[m.Conv]
	for i := range l {
		if l[i].ID == m.ID {
			if m.Reactions == nil {
				m.Reactions = l[i].Reactions
			}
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

// noteLast: a room's last message, for its preview. Call with p.mu held.
func (p *Pont) noteLast(s *salon, m Message) bool {
	if m.Time < s.LastTS {
		return false
	}
	pre := apercu(m)
	changed := s.LastID != m.ID || s.Preview != pre || s.LastFromMe != m.FromMe
	s.LastID, s.LastTS, s.Preview, s.LastFromMe = m.ID, m.Time, pre, m.FromMe
	if m.FromMe {
		s.ReadTS = m.Time
		s.Unread = 0
	}
	if changed {
		p.sale = true
	}
	return changed
}

// jitter: a random delay around d (±20 %).
func jitter(d time.Duration) time.Duration {
	return d - d/5 + time.Duration(rand.Int64N(int64(d/5)*2+1))
}
