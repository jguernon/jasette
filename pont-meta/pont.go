package main

// The connection to Meta (messagix): cookie login, page
// loading, lightspeed socket, and all the interface's commands.

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.mau.fi/util/exhttp"
	"go.mau.fi/util/exsync"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	waTypes "go.mau.fi/whatsmeow/types"

	"go.mau.fi/mautrix-meta/pkg/messagix"
	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/dgw"
	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/mautrix-meta/pkg/messagix/methods"
	"go.mau.fi/mautrix-meta/pkg/messagix/securehistory"
	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
	"go.mau.fi/mautrix-meta/pkg/msgconv/mediadl"
)

type Pont struct {
	ctx context.Context

	db      *sql.DB
	waStore *sqlstore.Container

	mu       sync.Mutex
	sess     *Session
	cli      *messagix.Client
	e2ee     *whatsmeow.Client
	waDevice *store.Device
	me       int64
	myAvatar string

	convs    map[string]*convState
	contacts map[int64]*contact
	// The people whose profile was already asked (fils.go, completerContacts):
	// once per run, even if Meta gave nothing.
	fichesDemandees map[int64]bool
	fichesEnCours   atomic.Bool
	threadMap       map[int64]int64 // "hybrid" Facebook thread -> encrypted thread
	openThread      map[int64]int64 // (old) open thread -> encrypted thread that replaced it
	recus           compteurFils    // thread rows received since launch (diagnostics, fils.go)

	auteurs     map[int64]bool // author photos already requested (auteurs.go)
	fileAuteurs chan int64

	tableMu  sync.Mutex
	waiters  map[string][]chan struct{} // thread -> who's waiting for messages
	pending  map[string]string          // otid -> the interface's tmp_id
	loaded   map[string]int64           // thread -> oldest message shown to the interface
	fetching map[string]bool

	listDirty     bool
	listCount     int
	archiveWanted bool
	ready         bool
	connecting    bool
	loggingIn     bool
	lastFull      time.Time
	connCancel    context.CancelFunc

	e2eeReady      *exsync.Event
	e2eeRetried    bool
	historyBackup  *securehistory.Backup
	historyChecked bool

	// Contacts' presence (presence.go).
	presenceOn   bool
	presenceSeen bool
	presence     map[int64]presenceRow // online contacts
	presenceHors map[int64]int64       // last activity emitted for an offline contact
	flux         *fluxPresence

	// "Typing" in encrypted threads (ecrit.go).
	e2eeDispo      bool      // the encrypted device declared itself available
	e2eeVue        time.Time // the user's last action in an encrypted thread
	ecritVuFB      bool      // diagnostics: a non-encrypted "typing" received
	ecritVuE2EE    bool      // diagnostics: an encrypted "typing" received
	waPresenceTest func(waTypes.Presence) error

	// « Quoi de neuf ? » (notes.go).
	notes *notesPont

	// Contacts' Facebook stories (stories.go).
	stories storiesEtat
}

func newPont(ctx context.Context) *Pont {
	p := &Pont{
		presenceOn:      presenceEnv(),
		presence:        map[int64]presenceRow{},
		presenceHors:    map[int64]int64{},
		ctx:             ctx,
		convs:           map[string]*convState{},
		contacts:        map[int64]*contact{},
		fichesDemandees: map[int64]bool{},
		threadMap:       map[int64]int64{},
		openThread:      map[int64]int64{},
		waiters:         map[string][]chan struct{}{},
		pending:         map[string]string{},
		loaded:          map[string]int64{},
		fetching:        map[string]bool{},
		listCount:       50,
		e2eeReady:       exsync.NewEvent(),
		auteurs:         map[int64]bool{},
		fileAuteurs:     make(chan int64, 256),
		stories:         storiesEtat{on: storiesEnv(), now: make(chan struct{}, 1)},
	}
	mediadl.SetHTTP(exhttp.SensibleClientSettings)
	p.notes = nouvellesNotesFB(p)
	p.flux = p.newFluxPresence()
	go p.listLoop()
	go p.boucleAuteurs()
	go p.storiesLoop()
	return p
}

func (p *Pont) client() *messagix.Client {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cli
}

func (p *Pont) waClient() *whatsmeow.Client {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.e2ee
}

// ---- Startup and login ----

// Starts with the kept session, otherwise tells the interface it must log in.
func (p *Pont) start() {
	s := loadSession()
	if s == nil {
		emitState("unpaired")
		return
	}
	p.mu.Lock()
	p.sess = s
	p.me = s.UserID
	p.mu.Unlock()
	p.connect(s, nil, nil)
}

func platformFrom(name string) types.Platform {
	switch strings.ToLower(name) {
	case "facebook", "facebook.com", "fb":
		return types.Facebook
	case "instagram", "instagram.com", "ig":
		return types.Instagram
	default:
		return types.Messenger
	}
}

// Login with the cookies from the login window.
func (p *Pont) login(cmd Cmd) {
	p.mu.Lock()
	if p.loggingIn {
		p.mu.Unlock()
		emitErr("login", errors.New("une connexion est déjà en cours"))
		return
	}
	p.loggingIn = true
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.loggingIn = false
		p.mu.Unlock()
	}()

	if len(cmd.Cookies) == 0 {
		emitErr("login", errors.New("aucun cookie reçu de la fenêtre de connexion"))
		emitState("unpaired")
		return
	}
	plat := platformFrom(cmd.Platform)
	c := &cookies.Cookies{Platform: plat}
	vals := map[cookies.MetaCookieName]string{}
	for k, v := range cmd.Cookies {
		vals[cookies.MetaCookieName(k)] = v
	}
	c.UpdateValues(vals)
	if missing := c.GetMissingCookieNames(); len(missing) > 0 {
		names := make([]string, len(missing))
		for i, m := range missing {
			names[i] = string(m)
		}
		emitErr("login", fmt.Errorf("cookies manquants : %s (es-tu bien connecté ?)", strings.Join(names, ", ")))
		emitState("unpaired")
		return
	}
	p.disconnect()
	emitState("pairing")
	cli := p.newClient(c)
	user, tbl, err := cli.LoadMessagesPage(p.ctx)
	if err != nil {
		log.Err(err).Msg("connexion : chargement de la page")
		emitErr("login", explain(err))
		emitState("unpaired")
		return
	}
	if user.GetFBID() != c.GetUserID() {
		emitErr("login", errors.New("le compte connecté ne correspond pas aux cookies"))
		emitState("unpaired")
		return
	}
	// A different account than before: we start again from an empty cache.
	old := loadSessionAny()
	if old == nil || old.UserID != user.GetFBID() {
		p.forgetAccount()
	}
	s := &Session{Platform: plat, Cookies: c, UserID: user.GetFBID(), Name: user.GetName()}
	if old != nil && old.UserID == s.UserID {
		s.WADeviceID = old.WADeviceID
		s.HistoryDevice = old.HistoryDevice
		s.HistoryDeclined = old.HistoryDeclined
	}
	saveSession(s)
	p.mu.Lock()
	p.sess = s
	p.me = s.UserID
	p.mu.Unlock()
	emit("paired", nil)
	p.connect(s, cli, &loaded{user: user, tbl: tbl})
}

type loaded struct {
	user types.UserInfo
	tbl  *table.LSTable
}

func (p *Pont) newClient(c *cookies.Cookies) *messagix.Client {
	cli := messagix.NewClient(c, log.With().Str("c", "messagix").Logger(), &messagix.Config{
		ClientSettings: exhttp.SensibleClientSettings,
	})
	cli.SetEventHandler(p.onMetaEvent)
	return cli
}

// Meta's errors, in French.
func explain(err error) error {
	switch {
	case errors.Is(err, httpclient.ErrTokenInvalidated), errors.Is(err, httpclient.ErrUserIDIsZero),
		errors.Is(err, types.ErrPleaseLogIn):
		return errors.New("Messenger a fermé la session : reconnecte-toi")
	case errors.Is(err, httpclient.ErrCheckpointRequired):
		return errors.New("Facebook demande une vérification du compte : ouvre facebook.com dans un navigateur, puis reconnecte-toi")
	case errors.Is(err, httpclient.ErrChallengeRequired):
		return errors.New("Facebook demande de confirmer que c'est bien toi : ouvre facebook.com, puis reconnecte-toi")
	case errors.Is(err, httpclient.ErrConsentRequired):
		return errors.New("Facebook demande d'accepter ses conditions : ouvre facebook.com, puis reconnecte-toi")
	case errors.Is(err, httpclient.ErrAccountSuspended):
		return errors.New("compte Facebook suspendu")
	case errors.Is(err, httpclient.ErrRateLimited):
		return errors.New("Facebook limite les connexions : réessaie dans quelques minutes")
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("Messenger ne répond pas (délai dépassé)")
	}
	return fmt.Errorf("Messenger : %w", err)
}

func isAuthError(err error) bool {
	return errors.Is(err, httpclient.ErrTokenInvalidated) || errors.Is(err, httpclient.ErrUserIDIsZero) ||
		errors.Is(err, httpclient.ErrCheckpointRequired) || errors.Is(err, httpclient.ErrChallengeRequired) ||
		errors.Is(err, httpclient.ErrConsentRequired) || errors.Is(err, httpclient.ErrAccountSuspended) ||
		errors.Is(err, types.ErrPleaseLogIn)
}

// Loads the page (threads and recent messages), then opens the socket.
func (p *Pont) connect(s *Session, cli *messagix.Client, pre *loaded) {
	p.mu.Lock()
	if p.connecting {
		p.mu.Unlock()
		return
	}
	p.connecting = true
	ctx, cancel := context.WithCancel(p.ctx)
	if p.connCancel != nil {
		p.connCancel()
	}
	p.connCancel = cancel
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.connecting = false
		p.mu.Unlock()
	}()

	emitState("connecting")
	if cli == nil {
		cli = p.newClient(s.Cookies)
	}
	if pre == nil {
		for essai := 0; ; essai++ {
			user, tbl, err := cli.LoadMessagesPage(ctx)
			if err == nil {
				pre = &loaded{user: user, tbl: tbl}
				break
			}
			log.Err(err).Int("essai", essai).Msg("chargement de la page Messenger")
			if ctx.Err() != nil {
				return
			}
			if isAuthError(err) || essai >= 6 || errors.Is(err, httpclient.ErrVersionIDNotFound) {
				emitErr("connect", explain(err))
				if isAuthError(err) {
					p.dropCookies()
				}
				emitState("unpaired")
				return
			}
			emitState("reconnecting")
			select {
			case <-time.After(time.Duration(2<<essai) * time.Second):
			case <-ctx.Done():
				return
			}
		}
	}
	p.mu.Lock()
	p.cli = cli
	p.me = pre.user.GetFBID()
	p.myAvatar = pre.user.GetAvatarURL()
	s.Name = cmp.Or(pre.user.GetName(), s.Name)
	p.mu.Unlock()
	saveSession(s)
	emit("account", map[string]any{"service": serviceName(), "name": s.Name, "id": idStr(p.me), "email": ""})

	p.handleTable(pre.tbl, true)
	if err := cli.Connect(ctx); err != nil {
		emitErr("connect", explain(err))
		emitState("unpaired")
		return
	}
	go p.periodicSave(ctx)
}

// The cookies no longer work: keep the rest (cache, E2EE device).
func (p *Pont) dropCookies() {
	p.mu.Lock()
	s := p.sess
	p.mu.Unlock()
	if s != nil {
		b := *s
		b.Cookies = &cookies.Cookies{Platform: s.Platform}
		saveSession(&b)
	}
}

// Cookies change with Meta's replies: we save them from time to time.
func (p *Pont) periodicSave(ctx context.Context) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for tour := 1; ; tour++ {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if tour%6 == 0 {
				p.resumeAvertissements() // at most one line per hour
			}
			p.mu.Lock()
			s := p.sess
			p.mu.Unlock()
			if s != nil && s.Cookies != nil && s.Cookies.IsLoggedIn() {
				saveSession(s)
			}
		}
	}
}

func (p *Pont) disconnect() {
	p.mu.Lock()
	cli, wa := p.cli, p.e2ee
	p.cli, p.e2ee = nil, nil
	p.waDevice = nil
	p.ready = false
	if p.connCancel != nil {
		p.connCancel()
		p.connCancel = nil
	}
	p.mu.Unlock()
	p.flux.arreter()
	p.e2eeReady.Clear()
	if wa != nil {
		wa.Disconnect()
	}
	if cli != nil {
		cli.SetEventHandler(nil)
		cli.Disconnect()
	}
}

// Reloads everything (page + socket), at most once every two minutes.
func (p *Pont) fullReconnect() {
	p.mu.Lock()
	s := p.sess
	if s == nil || s.Cookies == nil || time.Since(p.lastFull) < 2*time.Minute {
		p.mu.Unlock()
		return
	}
	p.lastFull = time.Now()
	p.mu.Unlock()
	log.Info().Msg("reconnexion complète")
	p.disconnect()
	p.connect(s, nil, nil)
}

func (p *Pont) onMetaEvent(ctx context.Context, raw any) {
	switch evt := raw.(type) {
	case *table.LSTable:
		p.handleTable(evt, false)
		if cli := p.client(); cli != nil {
			cli.PostHandlePublishResponse(evt)
		}
	case *messagix.CookiesUpdatedEvent:
		p.mu.Lock()
		defer p.mu.Unlock()
		if s := p.sess; p.cli != nil && s != nil && s.Cookies != nil && s.Cookies.IsLoggedIn() {
			saveSession(s)
		}
	case *messagix.ConnectedEvent:
		log.Info().Msg("connecté au socket Messenger")
		p.mu.Lock()
		p.ready = true
		p.mu.Unlock()
		emitState("ready")
		p.emitList()
		p.setPresence(p.presenceWanted())
		go p.notes.annoncer()
		p.demanderStories()
		go p.connectE2EE()
		go p.threadBackfill()
		go p.myAvatarDownload()
	case *messagix.ReconnectedEvent:
		p.mu.Lock()
		p.ready = true
		p.mu.Unlock()
		emitState("ready")
		p.setPresence(p.presenceWanted())
		if p.waClient() == nil {
			go p.connectE2EE()
		}
	case *messagix.TransientDisconnectEvent:
		log.Warn().Err(evt.Err).Msg("socket Messenger coupé")
		p.mu.Lock()
		p.ready = false
		p.mu.Unlock()
		emitState("reconnecting")
		if errors.Is(evt.Err, messagix.ErrFatalSocketSyncError) {
			go p.fullReconnect()
		}
	case *messagix.PermanentErrorEvent:
		log.Err(evt.Err).Msg("socket Messenger : erreur permanente")
		if dgw.IsUnauthorized(evt.Err) {
			emitErr("listen", errors.New("Messenger a fermé la session : reconnecte-toi"))
			p.dropCookies()
			go p.disconnect()
			emitState("unpaired")
			return
		}
		emitErr("listen", fmt.Errorf("Messenger : %w", evt.Err))
		emitState("reconnecting")
		go func() {
			time.Sleep(30 * time.Second)
			p.fullReconnect()
		}()
	default:
		log.Debug().Type("type", raw).Msg("évènement messagix ignoré")
	}
}

// Fetches threads older than the first page (normal threads then
// encrypted), at one page per second. See fils.go for group 95.
func (p *Pont) threadBackfill() {
	cli := p.client()
	if cli == nil {
		return
	}
	fait := func(k string) bool {
		var raw []byte
		if p.db.QueryRowContext(p.ctx, "SELECT v FROM jasette_kv WHERE k=?", k).Scan(&raw) == nil {
			return string(raw) == "true"
		}
		return false
	}
	p.logBilan("cache")
	for _, groupe := range []int64{1, groupeChiffre} {
		cle := "threads_done"
		if groupe == groupeChiffre {
			cle = "threads95_done"
		}
		limite := 15
		if fait(cle) {
			limite = 2
		}
		if groupe == groupeChiffre {
			if p.client() != cli {
				return
			}
			p.instantaneChiffre(cli)
			time.Sleep(time.Second)
			if p.client() != cli {
				return
			}
			p.premierePageChiffree(cli)
			p.emitList()
			time.Sleep(time.Second)
		}
		var prev int64
		lots := 0
		var total bilanRecus
		for lot := 0; lot < limite; lot++ {
			if p.client() != cli {
				return
			}
			gen := cli.ThreadRangeGeneration(groupe)
			ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
			ks, tbl, err := cli.FetchMoreThreads(ctx, groupe)
			annule()
			if err != nil {
				log.Warn().Err(err).Int64("groupe", groupe).Msg("fils plus anciens")
				break
			}
			if tbl == nil {
				break
			}
			lots++
			b := compteFils(tbl)
			total.Chiffres += b.Chiffres
			total.Normaux += b.Normaux
			p.handleTable(tbl, false)
			if groupe == groupeChiffre {
				ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
				_ = cli.WaitForThreadRange(ctx, groupe, gen)
				annule()
			}
			if ks == nil || !ks.HasMoreBefore || ks.MinThreadKey == prev {
				break
			}
			prev = ks.MinThreadKey
			time.Sleep(time.Second)
		}
		ks := cli.GetSyncGroupKeyStore(groupe)
		log.Info().Int64("groupe", groupe).Int("pages", lots).
			Int("réponse_chiffrés", total.Chiffres).Int("réponse_normaux", total.Normaux).
			Bool("plage_connue", ks != nil && ks.MinThreadKey != 0).Bool("encore", ks != nil && ks.HasMoreBefore).
			Msg("fils Messenger : pages plus anciennes")
		p.saveKV(cle, true)
	}
	p.logBilan("démarrage")
	p.resumeAvertissements()
	p.emitList()
	p.mu.Lock()
	n := p.listCount
	p.mu.Unlock()
	p.completerContacts(cli, n, 25)
	// Rows pushed by the socket sometimes arrive after our requests.
	select {
	case <-time.After(2 * time.Minute):
	case <-p.ctx.Done():
		return
	}
	if p.client() == cli {
		p.logBilan("après 2 min")
		p.resumeAvertissements()
	}
}

// ---- Threads ----

// The thread to file a Meta key under (hybrid threads and old replaced threads).
func (p *Pont) canon(k int64) int64 {
	if t, ok := p.threadMap[k]; ok && t != 0 {
		return t
	}
	if t, ok := p.openThread[k]; ok && t != 0 {
		return t
	}
	return k
}

// An encrypted thread's original thread (for the earlier non-encrypted history).
func (p *Pont) openThreadOf(k int64) int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	for open, arm := range p.openThread {
		if arm == k && open != k {
			return open
		}
	}
	return 0
}

func (p *Pont) conv(id string) *convState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.convs[id]
}

// Call with p.mu held.
func (p *Pont) getOrMakeConv(key int64, tt table.ThreadType) *convState {
	id := idStr(key)
	c := p.convs[id]
	if c == nil {
		c = &convState{Key: key, Type: tt, Folder: "inbox"}
		p.convs[id] = c
	}
	// An encrypted thread stays encrypted (the former open thread often has the same key).
	if tt != table.UNKNOWN_THREAD_TYPE && (!c.Type.IsWhatsApp() || tt.IsWhatsApp()) {
		c.Type = tt
	}
	return c
}

func (p *Pont) contactName(id int64) string {
	if c := p.contacts[id]; c != nil {
		return c.Name
	}
	return ""
}

func isGroupType(tt table.ThreadType) bool {
	return tt != table.UNKNOWN_THREAD_TYPE && !tt.IsOneToOne()
}

// The preview of an encrypted thread for which we have no message yet.
const apercuChiffre = "🔒 Conversation chiffrée"

var hiddenFolders = map[string]bool{"hidden": true, "disabled": true, "montage": true, "legacy": true, "blocked": true}

// Call with p.mu held.
func (p *Pont) convOut(id string, c *convState) Conversation {
	group := isGroupType(c.Type)
	name := c.Name
	var members []string
	for _, m := range c.Members {
		if m == p.me {
			continue
		}
		if n := p.contactName(m); n != "" {
			members = append(members, n)
		}
	}
	if !group {
		if n := p.contactName(c.Key); n != "" {
			name = n
		}
		if len(members) == 0 && name != "" {
			members = []string{name}
		}
	}
	if name == "" && len(members) > 0 {
		var firsts []string
		for _, m := range c.Members {
			if m == p.me {
				continue
			}
			if ct := p.contacts[m]; ct != nil {
				firsts = append(firsts, cmp.Or(ct.First, ct.Name))
			}
		}
		name = strings.Join(firsts, ", ")
	}
	if name == "" {
		name = "Conversation Messenger"
	}
	preview, fromMe := c.Snippet, c.SnippetFrom == p.me && p.me != 0
	if c.LastText != "" && (c.LastTime >= c.LastActivity || preview == "") {
		preview, fromMe = c.LastText, c.LastFromMe
	}
	if preview == "" && c.Type.IsWhatsApp() {
		// Meta doesn't provide an encrypted thread's preview (the site derives it from
		// its decrypted messages): with no message received here, a neutral preview.
		preview, fromMe = apercuChiffre, false
	}
	t := max(c.LastActivity, c.LastTime)
	unread := !fromMe && t > c.ReadWM && c.ReadWM >= 0 && t > 0
	kind := kindOf(c.Type)
	archived := c.Folder != "" && c.Folder != "inbox"
	var parent, parentName string
	if kind != "" {
		// The "community" folder is not an archive: it's where
		// Messenger puts community chats.
		if c.Folder == "community" {
			archived = false
		}
		if c.Parent > 0 && c.Parent != c.Key {
			parent = idStr(c.Parent)
			if pc := p.convs[parent]; pc != nil {
				parentName = pc.Name
			}
		}
	}
	return Conversation{
		ID:         id,
		Name:       name,
		Preview:    preview,
		FromMe:     fromMe,
		Time:       t,
		Unread:     unread,
		Group:      group,
		Members:    orEmpty(members),
		ReadOnly:   c.ReadOnly,
		Archived:   archived,
		E2EE:       c.Type.IsWhatsApp(),
		Large:      kind != "",
		Kind:       kind,
		Parent:     parent,
		ParentName: parentName,
	}
}

// A thread's kind of large space (§5.13), empty for a person or an
// ordinary group. The types come from messagix (table.ThreadType).
func kindOf(tt table.ThreadType) string {
	switch tt {
	case table.COMMUNITY_GROUP, table.COMMUNITY_GROUP_UNJOINED, table.COMMUNITY_GROUP_INVITED_UNJOINED,
		table.COMMUNITY_SUB_THREAD,
		table.COMMUNITY_PRIVATE_HIDDEN_JOINED_THREAD, table.COMMUNITY_PRIVATE_HIDDEN_UNJOINED_THREAD,
		table.DISCOVERABLE_PUBLIC_CHAT, table.DISCOVERABLE_PUBLIC_CHAT_UNJOINED,
		table.DISCOVERABLE_PUBLIC_CHAT_V2, table.DISCOVERABLE_PUBLIC_CHAT_V2_UNJOINED:
		return "community_chat"
	case table.COMMUNITY_BROADCAST_JOINED_THREAD, table.COMMUNITY_BROADCAST_UNJOINED_THREAD,
		table.DISCOVERABLE_PUBLIC_BROADCAST_CHAT, table.DISCOVERABLE_PUBLIC_BROADCAST_CHAT_UNJOINED:
		return "broadcast"
	}
	return ""
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (p *Pont) markDirty() {
	p.mu.Lock()
	p.listDirty = true
	p.mu.Unlock()
}

// Sends the list back to the interface when it changed (at most every 2 s).
func (p *Pont) listLoop() {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-p.ctx.Done():
			return
		case <-t.C:
			p.mu.Lock()
			dirty := p.listDirty && p.ready
			p.mu.Unlock()
			if dirty {
				p.emitList()
			}
			p.completerNouveaux()
			p.presenceExpire()
			p.ecritExpire()
		}
	}
}

func (p *Pont) emitList() {
	p.mu.Lock()
	n, arch := p.listCount, p.archiveWanted
	p.listDirty = false
	p.mu.Unlock()
	p.sendList(n, false, true)
	if arch {
		p.sendList(n, true, false)
	}
}

func (p *Pont) listConversations(n int, archive bool) {
	p.mu.Lock()
	if archive {
		p.archiveWanted = true
	} else {
		p.listCount = max(n, p.listCount)
	}
	p.mu.Unlock()
	p.sendList(n, archive, true)
}

func (p *Pont) sendList(n int, archive, avatars bool) {
	p.mu.Lock()
	items := []Conversation{}
	var keys []string
	for id, c := range p.convs {
		if c.Hidden || hiddenFolders[c.Folder] {
			continue
		}
		co := p.convOut(id, c)
		if co.Archived != archive || co.Time == 0 && co.Preview == "" && !co.E2EE {
			continue
		}
		items = append(items, co)
	}
	p.mu.Unlock()
	slices.SortStableFunc(items, func(a, b Conversation) int { return cmp.Compare(b.Time, a.Time) })
	if len(items) > n {
		items = items[:n]
	}
	for _, it := range items {
		keys = append(keys, it.ID)
	}
	ev := map[string]any{"items": items}
	if archive {
		ev["folder"] = "archive"
	}
	emit("conversations", ev)
	if avatars {
		go p.avatars(keys)
	}
}

// ---- Messages ----

func (p *Pont) addWaiter(conv string) chan struct{} {
	ch := make(chan struct{}, 1)
	p.mu.Lock()
	p.waiters[conv] = append(p.waiters[conv], ch)
	p.mu.Unlock()
	return ch
}

func (p *Pont) removeWaiter(conv string, ch chan struct{}) {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.waiters[conv]
	for i, c := range l {
		if c == ch {
			p.waiters[conv] = append(l[:i], l[i+1:]...)
			break
		}
	}
	if len(p.waiters[conv]) == 0 {
		delete(p.waiters, conv)
	}
}

func (p *Pont) signal(conv string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, ch := range p.waiters[conv] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (p *Pont) messages(cmd Cmd) {
	count := int(cmd.Count)
	if count <= 0 {
		count = 50
	}
	conv := cmd.Conv
	c := p.conv(conv)
	if c == nil {
		emitErr("messages", fmt.Errorf("conversation inconnue : %s", conv))
		emit("messages", map[string]any{"conv": conv, "items": []Message{}, "older": cmd.Before != "", "more": false})
		return
	}
	// First time the thread is opened since (re)connecting: an encrypted thread may
	// have received messages while Jasette was closed. The local cache
	// doesn't have them; the most recent page of the encrypted history does.
	p.mu.Lock()
	_, dejaVu := p.loaded[conv]
	s := p.sess
	p.mu.Unlock()
	if cmd.Before == "" && !dejaVu && c.Type.IsWhatsApp() && s != nil && s.HistoryDevice != nil && s.HistoryDevice.ID != "" && p.client() != nil {
		if _, err := p.fetchSecureHistory(conv, c, 0, count); err != nil {
			log.Warn().Err(err).Str("fil", conv).Msg("historique chiffré récent")
		}
	}
	rows := p.queryMsgs(conv, cmd.BeforeT, cmd.Before, count)
	more := len(rows) >= count
	if len(rows) < count && p.client() != nil {
		oldestT, oldestID := cmd.BeforeT, cmd.Before
		if len(rows) > 0 {
			oldestT, oldestID = rows[0].Time, rows[0].ID
		}
		remoteMore := p.fetchHistory(conv, c, oldestT, oldestID, count-len(rows))
		rows = p.queryMsgs(conv, cmd.BeforeT, cmd.Before, count)
		more = len(rows) >= count || (remoteMore && len(rows) > 0)
	}
	items := make([]Message, 0, len(rows))
	p.mu.Lock()
	for _, r := range rows {
		items = append(items, p.msgOut(r))
	}
	if len(items) > 0 {
		if old, ok := p.loaded[conv]; !ok || items[0].Time < old {
			p.loaded[conv] = items[0].Time
		}
	} else if _, ok := p.loaded[conv]; !ok {
		p.loaded[conv] = time.Now().UnixMilli()
	}
	p.mu.Unlock()
	emit("messages", map[string]any{"conv": conv, "items": items, "older": cmd.Before != "", "more": more})
}

// Call with p.mu held: the interface format, with up-to-date names.
func (p *Pont) msgOut(r *msgRow) Message {
	m := r.Message
	if r.SenderID != 0 && !m.FromMe {
		if n := p.contactName(r.SenderID); n != "" {
			m.Sender = n
		}
	}
	p.noteAuteur(r, &m)
	for i := range m.Reactions {
		if n := p.contactName(m.Reactions[i].Actor); n != "" {
			m.Reactions[i].Sender = n
		}
	}
	if m.Attachments == nil {
		m.Attachments = nil
	}
	return m
}

// Asks Meta for older messages. True if more remain.
func (p *Pont) fetchHistory(conv string, c *convState, beforeT int64, beforeID string, count int) bool {
	p.mu.Lock()
	if p.fetching[conv] {
		p.mu.Unlock()
		return false
	}
	p.fetching[conv] = true
	s := p.sess
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.fetching, conv)
		p.mu.Unlock()
	}()
	if c.Type.IsWhatsApp() {
		if s != nil && s.HistoryDevice != nil && s.HistoryDevice.ID != "" {
			more, err := p.fetchSecureHistory(conv, c, beforeT, count)
			if err != nil {
				log.Warn().Err(err).Str("fil", conv).Msg("historique chiffré")
				emitErr("messages", fmt.Errorf("historique chiffré : %w", err))
			}
			if more || err != nil {
				return more
			}
		}
		// The old non-encrypted thread, if there is one.
		open := p.openThreadOf(c.Key)
		if open == 0 {
			return false
		}
		return p.fetchFB(conv, open, beforeT, beforeID)
	}
	return p.fetchFB(conv, c.Key, beforeT, beforeID)
}

// A normal thread's history: the reply arrives through the socket (tables).
func (p *Pont) fetchFB(conv string, key int64, beforeT int64, beforeID string) bool {
	cli := p.client()
	if cli == nil {
		return false
	}
	ch := p.addWaiter(conv)
	defer p.removeWaiter(conv, ch)
	var task socket.Task = &socket.FetchMessagesTask{
		ThreadKey:            key,
		Direction:            0,
		ReferenceTimestampMs: beforeT,
		ReferenceMessageId:   beforeID,
		SyncGroup:            1,
		Cursor:               cli.GetCursor(1),
	}
	if beforeID == "" || strings.HasPrefix(beforeID, "jasette_") || !strings.HasPrefix(beforeID, "mid.") {
		task = &socket.CreateThreadTask{ThreadFBID: key, SyncGroup: 1}
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	tbl, err := cli.ExecuteTasks(ctx, task)
	annule()
	if err != nil {
		log.Warn().Err(err).Str("fil", conv).Msg("historique")
		return false
	}
	if tbl != nil {
		p.handleTable(tbl, false)
	}
	select {
	case <-ch:
		// Other pieces may follow closely.
		deadline := time.After(1500 * time.Millisecond)
	encore:
		for {
			select {
			case <-ch:
			case <-deadline:
				break encore
			}
		}
	case <-time.After(10 * time.Second):
	case <-p.ctx.Done():
	}
	c := p.conv(conv)
	if c == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return c.MoreBefore == nil || *c.MoreBefore
}

func newOTID() int64 { return methods.GenerateEpochID() }

func tmpOr(tmp string, otid int64) string {
	if tmp != "" {
		return tmp
	}
	return "tmp_" + strconv.FormatInt(otid, 10)
}

// A sent message: announce it right away (Meta doesn't always send back
// the echo, and never for encrypted threads).
func (p *Pont) echoSent(conv, id, tmp, text string, kind string, atts []Attachment) {
	r := p.getMsg(id)
	if r == nil {
		r = &msgRow{Message: Message{ID: id, Conv: conv, Text: text, FromMe: true, Time: time.Now().UnixMilli(), Kind: kind, Attachments: atts}, SenderID: p.me}
	} else if strings.HasPrefix(text, "↪ ") && !strings.HasPrefix(r.Text, "↪ ") {
		r.Text = text
	}
	r.TmpID = tmp
	r.Status = "OUTGOING_COMPLETE"
	r.FromMe = true
	p.putMsg(r)
	p.noteLast(conv, r)
	p.mu.Lock()
	out := p.msgOut(r)
	p.mu.Unlock()
	emit("message", map[string]any{"item": out})
}

func (p *Pont) send(cmd Cmd) {
	text := strings.TrimSpace(cmd.Text)
	if text == "" {
		return
	}
	p.sendCommon(cmd, text, "", "")
}

// Shared text/file sending to a normal or encrypted thread.
func (p *Pont) sendCommon(cmd Cmd, text, path, mime string) {
	otid := newOTID()
	tmp := tmpOr(cmd.TmpID, otid)
	fail := func(err error) {
		log.Warn().Err(err).Str("fil", cmd.Conv).Msg("envoi")
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	c := p.conv(cmd.Conv)
	if c == nil {
		fail(fmt.Errorf("conversation inconnue : %s", cmd.Conv))
		return
	}
	if c.Type.IsWhatsApp() {
		cible := p.replyRow(cmd, true)
		id, atts, err := p.sendE2EE(cmd.Conv, c, otid, text, path, mime, p.quotedE2EE(cible))
		if err != nil {
			fail(err)
			return
		}
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true})
		// The echo of a reply carries its quote line, like a received one.
		echo := text
		if cible != nil && text != "" {
			echo = ligneCitation(firstOf(cible.Text, mediaSummary(cible.Attachments))) + text
		}
		p.echoSent(cmd.Conv, id, tmp, echo, "e2ee", atts)
		return
	}
	cli := p.client()
	if cli == nil {
		fail(errors.New("Messenger n'est pas connecté"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 3*time.Minute)
	defer annule()
	task := &socket.SendMessageTask{
		ThreadId:         c.Key,
		Otid:             otid,
		Source:           table.MESSENGER_INBOX_IN_THREAD,
		InitiatingSource: table.FACEBOOK_INBOX,
		SendType:         table.TEXT,
		SyncGroup:        1,
		Text:             text,
	}
	if c.Folder == "pending" {
		task.Source = table.MESSENGER_INBOX_PENDING_REQUESTS
	}
	task.ReplyMetaData = replyMeta(p.replyRow(cmd, false))
	if strings.Contains(text, "http://") || strings.Contains(text, "https://") {
		task.TextHasLinks = 1
	}
	var atts []Attachment
	if path != "" {
		id, a, err := p.uploadFB(ctx, cli, c.Key, path, mime)
		if err != nil {
			fail(fmt.Errorf("envoi du fichier : %w", err))
			return
		}
		task.SendType = table.MEDIA
		task.AttachmentFBIds = []int64{id}
		atts = a
	}
	otidStr := strconv.FormatInt(otid, 10)
	p.mu.Lock()
	p.pending[otidStr] = tmp
	p.mu.Unlock()
	readTask := &socket.ThreadMarkReadTask{ThreadId: c.Key, SyncGroup: 1, LastReadWatermarkTs: time.Now().UnixMilli()}
	var resp *table.LSTable
	var err error
	for essai := 0; essai < 4; essai++ {
		if err = cli.WaitUntilCanSendMessages(ctx, 15*time.Second); err == nil {
			resp, err = cli.ExecuteTasks(ctx, task, readTask)
			if err == nil {
				break
			}
		}
		if ctx.Err() != nil {
			break
		}
	}
	if err != nil {
		fail(explain(err))
		return
	}
	msgID := ""
	if resp != nil {
		for _, r := range resp.LSReplaceOptimsiticMessage {
			if r.OfflineThreadingId == otidStr {
				msgID = r.MessageId
			}
		}
		if msgID == "" {
			for _, f := range resp.LSMarkOptimisticMessageFailed {
				fail(fmt.Errorf("Messenger a refusé le message : %s", f.Message))
				return
			}
			for _, f := range resp.LSHandleFailedTask {
				fail(fmt.Errorf("Messenger n'a pas confirmé le message : %s", f.Message))
				return
			}
		}
		p.handleTable(resp, false)
	}
	if msgID == "" {
		fail(errors.New("Messenger n'a pas confirmé l'envoi"))
		return
	}
	emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true})
	p.echoSent(cmd.Conv, msgID, tmp, text, "messenger", atts)
}

// The encrypted channel uses the JID, while the inbox on Facebook uses
// the hybrid thread key. Never submit a JID as the Facebook thread ID.
// Called with p.mu held.
func (p *Pont) tacheLecture(c *convState, ts int64) *socket.ThreadMarkReadTask {
	key, group := c.Key, int64(1)
	if c.Type.IsWhatsApp() {
		key, group = p.fbKeyOf(c.Key), 95
		if key == 0 {
			return nil
		}
		// Encrypted message timestamps have only second precision.
		if ts%1000 == 0 {
			ts += 999
		}
	}
	return &socket.ThreadMarkReadTask{ThreadId: key, LastReadWatermarkTs: ts, SyncGroup: group}
}

func (p *Pont) markRead(cmd Cmd) {
	p.mu.Lock()
	c, cli := p.convs[cmd.Conv], p.cli
	if c == nil || cli == nil {
		p.mu.Unlock()
		return
	}
	snapshot := *c
	p.mu.Unlock()

	ts := time.Now().UnixMilli()
	if cmd.Msg != "" {
		if r := p.getMsg(cmd.Msg); r != nil {
			if r.Conv != cmd.Conv {
				return
			}
			if r.Time > 0 {
				ts = r.Time
			}
		}
	}
	p.mu.Lock()
	task := p.tacheLecture(&snapshot, ts)
	p.mu.Unlock()

	// Independent acknowledgements. A failed Facebook task should not
	// prevent the encrypted receipt, or advance the Facebook watermark.
	confirmed := false
	if task != nil {
		ctx, cancel := context.WithTimeout(p.ctx, 20*time.Second)
		resp, err := cli.ExecuteTasks(ctx, task)
		cancel()
		if err != nil {
			log.Warn().Err(err).Msg("lu")
		} else if resp != nil && len(resp.LSHandleFailedTask) != 0 {
			log.Warn().Msg("lecture refusée par Messenger")
		} else {
			confirmed = true
			if resp != nil {
				p.handleTable(resp, false)
			}
		}
	}
	if snapshot.Type.IsWhatsApp() {
		sent := p.markReadE2EE(cmd.Conv, &snapshot, ts)
		if task == nil {
			confirmed = sent
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cli != cli || p.convs[cmd.Conv] != c {
		return
	}
	// Use the same precision as Facebook's inbox for the local badge.
	if task != nil {
		ts = task.LastReadWatermarkTs
	}
	if confirmed && ts > c.ReadWM {
		c.ReadWM = ts
		p.saveConv(cmd.Conv, c)
		p.listDirty = true
	}
}

// New conversation: a Facebook id (digits), otherwise a search.
func (p *Pont) newChat(cmd Cmd) {
	q := strings.TrimSpace(cmd.Number)
	if q == "" {
		q = strings.TrimSpace(cmd.Text)
	}
	if q == "" {
		return
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(q, "+"), 10, 64)
	if err != nil || id <= 0 {
		p.search(q)
		return
	}
	cli := p.client()
	if cli == nil {
		emitErr("new", errors.New("Messenger n'est pas connecté"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	tbl, err := cli.ExecuteTasks(ctx, &socket.CreateThreadTask{ThreadFBID: id, SyncGroup: 1})
	if err != nil {
		emitErr("new", fmt.Errorf("nouvelle conversation : %w", explain(err)))
		return
	}
	if tbl != nil {
		p.handleTable(tbl, false)
	}
	// Like Messenger today: new conversations are encrypted.
	tt := table.ENCRYPTED_OVER_WA_ONE_TO_ONE
	if err := p.createWhatsAppDM(ctx, cli, id); err != nil {
		log.Warn().Err(err).Msg("fil chiffré")
		tt = table.ONE_TO_ONE
	}
	conv := idStr(id)
	p.mu.Lock()
	c := p.getOrMakeConv(id, tt)
	if c.LastActivity == 0 {
		c.LastActivity = time.Now().UnixMilli()
	}
	p.saveConv(conv, c)
	item := p.convOut(conv, c)
	p.mu.Unlock()
	emit("conversation", map[string]any{"item": item, "open": true})
	go p.avatars([]string{conv})
}

func (p *Pont) createWhatsAppDM(ctx context.Context, cli *messagix.Client, id int64) error {
	resp, err := cli.ExecuteTasks(ctx, &socket.CreateWhatsAppThreadTask{
		WAJID:            id,
		OfflineThreadKey: methods.GenerateEpochID(),
		ThreadType:       table.ENCRYPTED_OVER_WA_ONE_TO_ONE,
		FolderType:       table.INBOX,
		BumpTimestampMS:  time.Now().UnixMilli(),
	})
	if err != nil {
		return err
	}
	if len(resp.LSIssueNewTask) > 0 {
		tasks := make([]socket.Task, len(resp.LSIssueNewTask))
		for i, t := range resp.LSIssueNewTask {
			tasks[i] = t
		}
		if resp, err = cli.ExecuteTasks(ctx, tasks...); err != nil {
			return err
		}
	}
	if resp != nil {
		p.handleTable(resp, false)
	}
	return nil
}

// People search: "search{items:[{id,name,avatar}]}".
func (p *Pont) search(q string) {
	type item struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Avatar string `json:"avatar,omitempty"`
	}
	// First the already-known contacts (local cache), ignoring accents and case:
	// a person with no recent conversation is found even if Meta's search
	// doesn't return them. Sent right away, without waiting for the network.
	items := []item{}
	vus := map[int64]bool{}
	p.mu.Lock()
	moi := p.me
	p.mu.Unlock()
	if pq := plier(q); pq != "" {
		p.tableMu.Lock()
		for id, c := range p.contacts {
			if c != nil && c.Name != "" && strings.Contains(plier(c.Name), pq) && id != moi {
				vus[id] = true
				items = append(items, item{ID: idStr(id), Name: c.Name})
			}
		}
		p.tableMu.Unlock()
		sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
		if len(items) > 20 {
			items = items[:20]
		}
	}
	cli := p.client()
	if cli == nil || q == "" {
		emit("search", map[string]any{"query": q, "items": items})
		return
	}
	if len(items) > 0 {
		emit("search", map[string]any{"query": q, "items": items})
	}
	task := &socket.SearchUserTask{
		Query: q,
		SupportedTypes: []table.SearchType{
			table.SearchTypeContact, table.SearchTypeGroup, table.SearchTypePage, table.SearchTypeNonContact,
		},
		SurfaceType: 5,
	}
	ctx, annule := context.WithTimeout(p.ctx, 20*time.Second)
	defer annule()
	resp, err := cli.ExecuteTasks(ctx, task)
	if err != nil {
		emitErr("search", fmt.Errorf("recherche : %w", explain(err)))
		emit("search", map[string]any{"query": q, "items": items})
		return
	}
	for _, r := range resp.LSInsertSearchResult {
		id := r.GetFBID()
		if id == 0 || !r.ThreadType.IsOneToOne() {
			continue
		}
		if vus[id] {
			// Already found in the cache: keep Meta's photo.
			for i := range items {
				if items[i].ID == idStr(id) && items[i].Avatar == "" {
					items[i].Avatar = r.ProfilePicUrl
				}
			}
			continue
		}
		vus[id] = true
		items = append(items, item{ID: idStr(id), Name: r.DisplayName, Avatar: r.ProfilePicUrl})
	}
	emit("search", map[string]any{"query": q, "items": items})
}

// Forget the account: encrypted device, cache and session.
func (p *Pont) forgetAccount() {
	p.mu.Lock()
	p.convs = map[string]*convState{}
	p.contacts = map[int64]*contact{}
	p.fichesDemandees = map[int64]bool{}
	p.threadMap = map[int64]int64{}
	p.openThread = map[int64]int64{}
	p.loaded = map[string]int64{}
	p.mu.Unlock()
	if err := p.wipeStore(); err != nil {
		log.Warn().Err(err).Msg("effacement du cache")
	}
	if p.waStore != nil {
		devs, _ := p.waStore.GetAllDevices(context.WithoutCancel(p.ctx))
		for _, d := range devs {
			_ = d.Delete(context.WithoutCancel(p.ctx))
		}
	}
}

func (p *Pont) unpair() {
	p.disconnect()
	p.forgetAccount()
	p.mu.Lock()
	p.sess = nil
	p.me = 0
	p.mu.Unlock()
	_ = removeFile(sessionPath())
	emitState("unpaired")
}

func (p *Pont) shutdown() {
	p.mu.Lock()
	s := p.sess
	p.mu.Unlock()
	if s != nil && s.Cookies != nil && s.Cookies.IsLoggedIn() {
		saveSession(s)
	}
	p.disconnect()
	if p.db != nil {
		_ = p.db.Close()
	}
}
