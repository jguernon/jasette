package main

// The bridge's state: login, the event queue (register + long poll),
// streams, topics and direct conversations, the conversation list.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxTopicsParFlux = 15  // most recent topics listed per stream
	maxTopics        = 400 // topic conversations listed in all
	maxDirects       = 200 // direct conversations listed
	maxMsgsParConv   = 300 // messages kept in memory per conversation
	maxPage          = 100
)

// ---- What Zulip sends ----

type zUser struct {
	ID       int    `json:"user_id"`
	Email    string `json:"email"`
	FullName string `json:"full_name"`
	Avatar   string `json:"avatar_url"`
	IsBot    bool   `json:"is_bot"`
}

type zStream struct {
	ID          int    `json:"stream_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	InviteOnly  bool   `json:"invite_only"`
	Color       string `json:"color"`
	// Zulip 10+ (feature level 0+ for /streams? only recent servers).
	SubscriberCount *int `json:"subscriber_count"`
}

type zRecipient struct {
	ID       int    `json:"id"`
	Email    string `json:"email"`
	FullName string `json:"full_name"`
}

type zReaction struct {
	EmojiName    string `json:"emoji_name"`
	EmojiCode    string `json:"emoji_code"`
	ReactionType string `json:"reaction_type"`
	UserID       int    `json:"user_id"`
}

type zMessage struct {
	ID          int    `json:"id"`
	SenderID    int    `json:"sender_id"`
	SenderName  string `json:"sender_full_name"`
	SenderEmail string `json:"sender_email"`
	Content     string `json:"content"`
	Timestamp   int64  `json:"timestamp"`
	Type        string `json:"type"` // "stream" or "private"
	StreamID    int    `json:"stream_id"`
	Subject     string `json:"subject"`
	// A stream's name (string) or the DM's people (list).
	DisplayRecipient any         `json:"display_recipient"`
	Reactions        []zReaction `json:"reactions"`
	Flags            []string    `json:"flags"`
	LastEdit         int64       `json:"last_edit_timestamp"`
}

// destinataires: the people of a direct message (display_recipient).
func (m *zMessage) destinataires() []zRecipient {
	l, ok := m.DisplayRecipient.([]any)
	if !ok {
		return nil
	}
	var out []zRecipient
	for _, x := range l {
		o, _ := x.(map[string]any)
		if o == nil {
			continue
		}
		r := zRecipient{}
		if f, ok := o["id"].(float64); ok {
			r.ID = int(f)
		}
		r.Email, _ = o["email"].(string)
		r.FullName, _ = o["full_name"].(string)
		out = append(out, r)
	}
	return out
}

// ---- Conversations ----

type convState struct {
	id      string
	stream  int    // topic: its stream
	topic   string // topic: its name
	autres  []int  // direct: the other people (ascending); [me] for notes to self
	lastID  int    // last known message
	maxID   int    // topic: the last message id given by /topics
	time    int64  // ms, 0: unknown
	preview string
	fromMe  bool
	unread  map[int]bool
	mention map[int]bool
	ouvert  bool // opened by the user (new): listed beyond the caps
}

func (c *convState) recent() int { return max(c.lastID, c.maxID) }

func topicID(stream int, topic string) string { return "t" + strconv.Itoa(stream) + ":" + topic }

func directID(autres []int) string {
	s := make([]string, len(autres))
	for i, id := range autres {
		s[i] = strconv.Itoa(id)
	}
	return "d" + strings.Join(s, ",")
}

// parseConv: "t12:topic" → (12, "topic", nil); "d4,7" → (0, "", [4 7]).
func parseConv(conv string) (stream int, topic string, autres []int, ok bool) {
	switch {
	case strings.HasPrefix(conv, "t"):
		i := strings.IndexByte(conv, ':')
		if i < 2 {
			return 0, "", nil, false
		}
		n, err := strconv.Atoi(conv[1:i])
		if err != nil || n <= 0 {
			return 0, "", nil, false
		}
		return n, conv[i+1:], nil, true
	case strings.HasPrefix(conv, "d"):
		for _, s := range strings.Split(conv[1:], ",") {
			n, err := strconv.Atoi(strings.TrimSpace(s))
			if err != nil || n <= 0 {
				return 0, "", nil, false
			}
			autres = append(autres, n)
		}
		sort.Ints(autres)
		return 0, "", autres, len(autres) > 0
	}
	return 0, "", nil, false
}

// parseFlux: "s12" → 12.
func parseFlux(id string) int {
	if !strings.HasPrefix(id, "s") {
		return 0
	}
	n, err := strconv.Atoi(id[1:])
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

// ---- The bridge ----

type Pont struct {
	ctx context.Context

	mu      sync.Mutex
	a       *api
	sf      *sessionFile
	me      int
	meName  string
	meAva   string
	realm   string // the organisation's name
	ready   bool
	gen     int // incremented on every (dis)connection: old loops stop
	queue   string
	lastEv  int
	users   map[int]*zUser
	streams map[int]*zStream // my subscriptions
	convs   map[string]*convState
	msgs    map[string][]Message
	masques map[string]int
	avatars map[int]string // user → photo on disk, once per session

	annuaire   []zStream // chercher_salons: /streams, cached
	annuaireAt time.Time
	topicsMu   sync.Mutex // one /topics walk at a time
}

func newPont(ctx context.Context) *Pont {
	p := &Pont{ctx: ctx}
	p.reset()
	return p
}

func (p *Pont) reset() { // call with p.mu held (or before use)
	p.users = map[int]*zUser{}
	p.streams = map[int]*zStream{}
	p.convs = map[string]*convState{}
	p.msgs = map[string][]Message{}
	p.masques = map[string]int{}
	p.avatars = map[int]string{}
	p.annuaire, p.annuaireAt = nil, time.Time{}
}

func (p *Pont) estPret() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ready && p.a != nil
}

func (p *Pont) api() (*api, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.a == nil || !p.ready {
		return nil, errors.New("Zulip n'est pas connecté")
	}
	return p.a, nil
}

// apprendre: someone outside realm_users (cross-realm bots like
// notification-bot, deactivated accounts) is known by the name the message
// carries, instead of « Utilisateur N ». Call with p.mu held.
func (p *Pont) apprendre(id int, nom, email string) {
	if id == 0 || nom == "" || p.users[id] != nil {
		return
	}
	p.users[id] = &zUser{ID: id, FullName: nom, Email: email}
}

func (p *Pont) userName(id int) string { // call with p.mu held
	if u := p.users[id]; u != nil && u.FullName != "" {
		return u.FullName
	}
	if id == p.me && p.meName != "" {
		return p.meName
	}
	return "Utilisateur " + strconv.Itoa(id)
}

// ---- Lifecycle ----

func (p *Pont) start() {
	sf, err := loadSession()
	if err != nil {
		emitState("unpaired")
		return
	}
	emitState("connecting")
	p.mu.Lock()
	p.sf = sf
	p.mu.Unlock()
	delay := 15 * time.Second
	for {
		err := p.connect(sf, false)
		if err == nil || p.ctx.Err() != nil {
			return
		}
		log.Warn().Str("err", err.Error()).Msg("connexion")
		if !erreurReseau(err) {
			emitErr("connect", expliquerLogin(err))
		}
		emitState("reconnecting")
		select {
		case <-time.After(delay):
		case <-p.ctx.Done():
			return
		}
		delay = min(delay*2, 10*time.Minute)
		p.mu.Lock()
		gone := p.sf != sf
		p.mu.Unlock()
		if gone {
			return
		}
	}
}

// login: {"cmd":"login","server","email","api_key"} or with "password".
func (p *Pont) login(cmd Cmd) {
	fail := func(err error) {
		emitErr("login", err)
		emitState("unpaired")
	}
	base, err := normaliserServeur(cmd.Server)
	if err != nil {
		fail(err)
		return
	}
	email := strings.TrimSpace(firstOf(cmd.Email, cmd.Number))
	if email == "" {
		fail(errors.New("courriel du compte Zulip manquant"))
		return
	}
	emitState("pairing")
	key := strings.TrimSpace(cmd.APIKey)
	if key == "" {
		if cmd.Password == "" {
			fail(errors.New("clé d'API ou mot de passe Zulip manquant"))
			return
		}
		ctx, annule := context.WithTimeout(p.ctx, 60*time.Second)
		var r struct {
			APIKey string `json:"api_key"`
			Email  string `json:"email"`
		}
		err := newAPI(base, "", "").call(ctx, http.MethodPost, "/api/v1/fetch_api_key",
			url.Values{"username": {email}, "password": {cmd.Password}}, &r)
		annule()
		if err != nil {
			fail(expliquerLogin(err))
			return
		}
		key, email = r.APIKey, firstOf(r.Email, email)
	}
	sf := &sessionFile{Server: base, Email: email, APIKey: key}
	if err := p.connect(sf, true); err != nil {
		fail(expliquerLogin(err))
	}
}

func expliquerLogin(err error) error {
	var z *zErr
	if errors.As(err, &z) {
		switch {
		case z.Status == http.StatusUnauthorized || z.Status == http.StatusForbidden:
			return errors.New("Zulip a refusé ces identifiants (courriel, clé d'API ou mot de passe)")
		case z.Code == "USER_DEACTIVATED":
			return errors.New("ce compte Zulip est désactivé")
		case z.Code == "REALM_DEACTIVATED":
			return errors.New("cette organisation Zulip est désactivée")
		case z.Code == "PASSWORD_AUTH_DISABLED" || strings.Contains(z.Msg, "Password auth is disabled"):
			return errors.New("cette organisation n'accepte pas de mot de passe : utilisez la clé d'API (Paramètres > Compte et confidentialité)")
		case z.Status == http.StatusNotFound:
			return errors.New("ce serveur ne semble pas être un serveur Zulip")
		}
		return fmt.Errorf("Zulip : %s", z.Error())
	}
	return fmt.Errorf("Zulip : %s", err.Error())
}

// connect: who am I, the organisation, then the event queue.
func (p *Pont) connect(sf *sessionFile, fromLogin bool) error {
	a := newAPI(sf.Server, sf.Email, sf.APIKey)
	ctx, annule := context.WithTimeout(p.ctx, 90*time.Second)
	defer annule()
	var me zUser
	if err := a.call(ctx, http.MethodGet, "/api/v1/users/me", nil, &me); err != nil {
		if s := statutDe(err); !fromLogin && (s == http.StatusUnauthorized || s == http.StatusForbidden) {
			emitErr("login", errors.New("Zulip a refusé la clé d'API (révoquée ou compte désactivé) : reconnectez Zulip"))
			p.forget()
			emitState("unpaired")
			return nil
		}
		return err
	}
	var reglages struct {
		RealmName string `json:"realm_name"`
	}
	if err := a.call(ctx, http.MethodGet, "/api/v1/server_settings", nil, &reglages); err != nil {
		log.Warn().Str("err", err.Error()).Msg("server_settings")
	}
	sf.UserID = me.ID
	if err := saveSession(sf); err != nil {
		return err
	}
	p.mu.Lock()
	if p.sf != nil && p.sf != sf && p.sf.Server != sf.Server {
		p.reset() // another organisation: nothing from the old one
	}
	p.a, p.sf, p.me = a, sf, me.ID
	p.meName, p.meAva = me.FullName, me.Avatar
	p.realm = firstOf(reglages.RealmName, hoteDe(sf.Server))
	p.masques = loadMasques()
	p.gen++
	gen := p.gen
	p.mu.Unlock()
	if err := p.register(ctx); err != nil {
		p.mu.Lock()
		p.a = nil
		p.mu.Unlock()
		return err
	}
	p.mu.Lock()
	p.ready = true
	p.mu.Unlock()
	if fromLogin {
		emit("paired", nil)
	}
	p.emitAccount()
	emitState("ready")
	go p.boucle(gen)
	go func() {
		p.recentes()
		p.listConversations(false)
		p.chargerTopics(gen)
	}()
	go p.monAvatar()
	return nil
}

func hoteDe(base string) string {
	if u, err := url.Parse(base); err == nil {
		return u.Host
	}
	return base
}

func (p *Pont) emitAccount() {
	p.mu.Lock()
	sf, name, me := p.sf, p.meName, p.me
	p.mu.Unlock()
	if sf == nil {
		return
	}
	emit("account", map[string]any{"service": serviceName(), "name": firstOf(name, sf.Email), "id": strconv.Itoa(me), "email": sf.Email,
		"address": sf.Email + " · " + hoteDe(sf.Server)})
}

// forget: no more account (logout, key refused).
func (p *Pont) forget() {
	removeSession()
	p.mu.Lock()
	p.a, p.sf, p.me, p.meName, p.meAva = nil, nil, 0, "", ""
	p.ready = false
	p.gen++
	p.queue = ""
	p.reset()
	p.mu.Unlock()
}

func (p *Pont) unpair() {
	p.mu.Lock()
	a, queue := p.a, p.queue
	p.mu.Unlock()
	if a != nil && queue != "" {
		// Frees the event queue at Zulip (the API key stays valid: it is the
		// account's, Jasette did not create it).
		ctx, annule := context.WithTimeout(p.ctx, 10*time.Second)
		_ = a.call(ctx, http.MethodDelete, "/api/v1/events", url.Values{"queue_id": {queue}}, nil)
		annule()
	}
	p.forget()
	emitState("unpaired")
}

func (p *Pont) shutdown() {
	p.mu.Lock()
	p.gen++
	p.mu.Unlock()
}

// ---- Event queue ----

var typesEvenements = []string{"message", "update_message", "delete_message", "reaction",
	"subscription", "update_message_flags", "realm_user", "typing"}

type reponseRegister struct {
	QueueID       string    `json:"queue_id"`
	LastEventID   int       `json:"last_event_id"`
	Subscriptions []zStream `json:"subscriptions"`
	RealmUsers    []zUser   `json:"realm_users"`
	UnreadMsgs    struct {
		PMs []struct {
			OtherUserID int   `json:"other_user_id"`
			SenderID    int   `json:"sender_id"`
			IDs         []int `json:"unread_message_ids"`
		} `json:"pms"`
		Streams []struct {
			StreamID int    `json:"stream_id"`
			Topic    string `json:"topic"`
			IDs      []int  `json:"unread_message_ids"`
		} `json:"streams"`
		Huddles []struct {
			UserIDs string `json:"user_ids_string"`
			IDs     []int  `json:"unread_message_ids"`
		} `json:"huddles"`
		Mentions []int `json:"mentions"`
	} `json:"unread_msgs"`
	RecentPMs []struct {
		MaxID   int   `json:"max_message_id"`
		UserIDs []int `json:"user_ids"`
	} `json:"recent_private_conversations"`
}

// register: a new event queue, with the state that goes with it.
func (p *Pont) register(ctx context.Context) error {
	p.mu.Lock()
	a := p.a
	p.mu.Unlock()
	if a == nil {
		return errors.New("Zulip n'est pas connecté")
	}
	var r reponseRegister
	err := a.call(ctx, http.MethodPost, "/api/v1/register", url.Values{
		"event_types":         {jsonParam(typesEvenements)},
		"fetch_event_types":   {jsonParam([]string{"message", "subscription", "realm_user", "update_message_flags", "recent_private_conversations"})},
		"apply_markdown":      {"false"},
		"client_gravatar":     {"true"},
		"include_subscribers": {"false"},
		"slim_presence":       {"true"},
	}, &r)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.appliquerRegister(&r)
	return nil
}

func (p *Pont) appliquerRegister(r *reponseRegister) { // call with p.mu held
	p.queue, p.lastEv = r.QueueID, r.LastEventID
	if len(r.RealmUsers) > 0 {
		p.users = map[int]*zUser{}
		for i := range r.RealmUsers {
			u := r.RealmUsers[i]
			p.users[u.ID] = &u
		}
	}
	p.streams = map[int]*zStream{}
	for i := range r.Subscriptions {
		s := r.Subscriptions[i]
		p.streams[s.ID] = &s
	}
	// Topics of streams I left: gone.
	for id, c := range p.convs {
		if c.stream != 0 && p.streams[c.stream] == nil {
			delete(p.convs, id)
			delete(p.msgs, id)
		}
	}
	for _, c := range p.convs {
		c.unread, c.mention = map[int]bool{}, map[int]bool{}
	}
	mentions := map[int]bool{}
	for _, id := range r.UnreadMsgs.Mentions {
		mentions[id] = true
	}
	marquer := func(c *convState, ids []int) {
		for _, id := range ids {
			c.unread[id] = true
			if mentions[id] {
				c.mention[id] = true
			}
			c.lastID = max(c.lastID, id)
		}
	}
	for _, s := range r.UnreadMsgs.Streams {
		if p.streams[s.StreamID] == nil {
			continue
		}
		marquer(p.convTopic(s.StreamID, s.Topic), s.IDs)
	}
	for _, pm := range r.UnreadMsgs.PMs {
		autre := firstNonZero(pm.OtherUserID, pm.SenderID)
		if autre == 0 {
			continue
		}
		marquer(p.convDirect([]int{autre}), pm.IDs)
	}
	for _, h := range r.UnreadMsgs.Huddles {
		var autres []int
		for _, s := range strings.Split(h.UserIDs, ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n != p.me {
				autres = append(autres, n)
			}
		}
		if len(autres) > 0 {
			marquer(p.convDirect(autres), h.IDs)
		}
	}
	for _, rp := range r.RecentPMs {
		c := p.convDirect(rp.UserIDs)
		c.lastID = max(c.lastID, rp.MaxID)
	}
}

func firstNonZero(v ...int) int {
	for _, x := range v {
		if x != 0 {
			return x
		}
	}
	return 0
}

// convTopic: the conversation of a stream's topic (created if needed).
// Topics are case-insensitive at Zulip: the first spelling seen wins.
// Call with p.mu held.
func (p *Pont) convTopic(stream int, topic string) *convState {
	low := strings.ToLower(topic)
	prefixe := "t" + strconv.Itoa(stream) + ":"
	if c := p.convs[prefixe+topic]; c != nil {
		return c
	}
	for id, c := range p.convs {
		if strings.HasPrefix(id, prefixe) && strings.ToLower(c.topic) == low {
			return c
		}
	}
	c := &convState{id: topicID(stream, topic), stream: stream, topic: topic, unread: map[int]bool{}, mention: map[int]bool{}}
	p.convs[c.id] = c
	return c
}

// convDirect: the direct conversation with these people (me excluded; an
// empty list is a conversation with myself). Call with p.mu held.
func (p *Pont) convDirect(ids []int) *convState {
	var autres []int
	vus := map[int]bool{}
	for _, id := range ids {
		if id != p.me && id > 0 && !vus[id] {
			vus[id] = true
			autres = append(autres, id)
		}
	}
	if len(autres) == 0 {
		autres = []int{p.me}
	}
	sort.Ints(autres)
	id := directID(autres)
	if c := p.convs[id]; c != nil {
		return c
	}
	c := &convState{id: id, autres: autres, unread: map[int]bool{}, mention: map[int]bool{}}
	p.convs[id] = c
	return c
}

// convDe: the conversation of a message. Call with p.mu held.
func (p *Pont) convDe(m *zMessage) *convState {
	if m.Type == "stream" {
		return p.convTopic(m.StreamID, m.Subject)
	}
	var ids []int
	for _, r := range m.destinataires() {
		ids = append(ids, r.ID)
		p.apprendre(r.ID, r.FullName, r.Email)
	}
	p.apprendre(m.SenderID, m.SenderName, m.SenderEmail)
	return p.convDirect(ids)
}

type evenement struct {
	ID   int    `json:"id"`
	Type string `json:"type"`
	Op   string `json:"op"`
	// message
	Message *zMessage `json:"message"`
	Flags   []string  `json:"flags"`
	// update_message / delete_message / reaction / update_message_flags
	MessageID    int     `json:"message_id"`
	MessageIDs   []int   `json:"message_ids"`
	Messages     []int   `json:"messages"`
	Content      *string `json:"content"`
	StreamID     int     `json:"stream_id"`
	NewStreamID  int     `json:"new_stream_id"`
	Subject      *string `json:"subject"`
	OrigSubject  string  `json:"orig_subject"`
	Topic        string  `json:"topic"`
	Flag         string  `json:"flag"`
	Operation    string  `json:"operation"`
	All          bool    `json:"all"`
	UserID       int     `json:"user_id"`
	EmojiName    string  `json:"emoji_name"`
	EmojiCode    string  `json:"emoji_code"`
	ReactionType string  `json:"reaction_type"`
	EditTS       int64   `json:"edit_timestamp"`
	// subscription
	Subscriptions []zStream `json:"subscriptions"`
	Property      string    `json:"property"`
	Value         any       `json:"value"`
	// realm_user
	Person *zUser `json:"person"`
	// typing
	MessageType string `json:"message_type"`
	Sender      *struct {
		UserID int `json:"user_id"`
	} `json:"sender"`
	Recipients []struct {
		UserID int `json:"user_id"`
	} `json:"recipients"`
}

// boucle: the long poll of /events, as long as this connection lives.
func (p *Pont) boucle(gen int) {
	attente := 2 * time.Second
	enPanne := false
	for {
		p.mu.Lock()
		a, queue, last, vivant := p.a, p.queue, p.lastEv, p.gen == gen
		p.mu.Unlock()
		if !vivant || a == nil || p.ctx.Err() != nil {
			return
		}
		var r struct {
			Events []evenement `json:"events"`
		}
		err := a.do(p.ctx, a.poll, false, http.MethodGet, "/api/v1/events",
			url.Values{"queue_id": {queue}, "last_event_id": {strconv.Itoa(last)}}, &r)
		p.mu.Lock()
		vivant = p.gen == gen
		p.mu.Unlock()
		if !vivant {
			return
		}
		if err != nil {
			if codeDe(err) == "BAD_EVENT_QUEUE_ID" {
				// The queue expired (asleep, server restarted): a new one, and
				// the lists again (what changed meanwhile is in register).
				log.Info().Msg("file d'événements expirée : nouvelle inscription")
				ctx, annule := context.WithTimeout(p.ctx, 90*time.Second)
				err = p.register(ctx)
				annule()
				if err == nil {
					go func() {
						p.recentes()
						p.listConversations(false)
					}()
					continue
				}
			}
			if s := statutDe(err); s == http.StatusUnauthorized || s == http.StatusForbidden {
				emitErr("login", errors.New("Zulip a refusé la clé d'API (révoquée ou compte désactivé) : reconnectez Zulip"))
				p.forget()
				emitState("unpaired")
				return
			}
			if p.ctx.Err() != nil {
				return
			}
			log.Warn().Str("err", err.Error()).Dur("attente", attente).Msg("événements")
			if !enPanne {
				enPanne = true
				emitState("reconnecting")
			}
			select {
			case <-time.After(attente):
			case <-p.ctx.Done():
				return
			}
			attente = min(attente*2, time.Minute)
			continue
		}
		if enPanne {
			enPanne = false
			emitState("ready")
		}
		attente = 2 * time.Second
		for i := range r.Events {
			ev := &r.Events[i]
			p.mu.Lock()
			if ev.ID > p.lastEv {
				p.lastEv = ev.ID
			}
			p.mu.Unlock()
			p.traiter(ev)
		}
	}
}

func (p *Pont) traiter(ev *evenement) {
	switch ev.Type {
	case "heartbeat":
	case "message":
		if ev.Message != nil {
			ev.Message.Flags = ev.Flags
			p.onMessage(ev.Message)
		}
	case "update_message":
		p.onUpdate(ev)
	case "delete_message":
		p.onDelete(ev)
	case "reaction":
		p.onReaction(ev)
	case "subscription":
		p.onSubscription(ev)
	case "update_message_flags":
		p.onFlags(ev)
	case "realm_user":
		if ev.Person != nil && ev.Person.ID != 0 {
			p.mu.Lock()
			if ev.Op == "remove" {
				// Deactivated: keep the name for old messages.
			} else if u := p.users[ev.Person.ID]; u != nil && ev.Op == "update" {
				if ev.Person.FullName != "" {
					u.FullName = ev.Person.FullName
				}
				if ev.Person.Avatar != "" {
					u.Avatar = ev.Person.Avatar
				}
			} else {
				u := *ev.Person
				p.users[u.ID] = &u
			}
			p.mu.Unlock()
		}
	case "typing":
		p.onTyping(ev)
	}
}

// ---- Live messages ----

func (p *Pont) onMessage(zm *zMessage) {
	p.mu.Lock()
	c := p.convDe(zm)
	if _, cache := p.masques[c.id]; cache {
		delete(p.masques, c.id)
		go saveMasques(copieMasques(p.masques))
	}
	m := p.convertir(zm, c.id)
	if old := p.recalled(c.id, m.ID); old != nil && old.TmpID != "" {
		m.TmpID = old.TmpID
	}
	if !m.FromMe && !aDrapeau(zm.Flags, "read") {
		c.unread[zm.ID] = true
		if m.MentionsMe {
			c.mention[zm.ID] = true
		}
	}
	p.remember(m)
	p.noteLast(c, m)
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
	p.emitConv(c.id, false)
}

func copieMasques(m map[string]int) map[string]int {
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func aDrapeau(flags []string, f string) bool {
	for _, x := range flags {
		if x == f {
			return true
		}
	}
	return false
}

// trouver: a message in memory, whatever its conversation. Call with p.mu held.
func (p *Pont) trouver(id int) (string, *Message) {
	sid := strconv.Itoa(id)
	for conv := range p.msgs {
		if m := p.recalled(conv, sid); m != nil {
			return conv, m
		}
	}
	return "", nil
}

func (p *Pont) onUpdate(ev *evenement) {
	ids := ev.MessageIDs
	if len(ids) == 0 && ev.MessageID != 0 {
		ids = []int{ev.MessageID}
	}
	var sortie []Message
	var changees []string
	p.mu.Lock()
	// Content edited (only message_id's content changes).
	if ev.Content != nil && ev.MessageID != 0 {
		if conv, m := p.trouver(ev.MessageID); m != nil {
			n := p.convertirTexte(*m, *ev.Content)
			n.Edited = true
			p.remember(n)
			sortie = append(sortie, n)
			if c := p.convs[conv]; c != nil && c.lastID == ev.MessageID {
				p.noteLast(c, n)
				changees = append(changees, conv)
			}
		}
	}
	// Topic or stream changed: the messages move to the new conversation.
	if ev.Subject != nil || ev.NewStreamID != 0 {
		for _, id := range ids {
			conv, m := p.trouver(id)
			if m == nil {
				continue
			}
			old := p.convs[conv]
			if old == nil || old.stream == 0 {
				continue
			}
			stream, topic := old.stream, old.topic
			if ev.NewStreamID != 0 {
				stream = ev.NewStreamID
			}
			if ev.Subject != nil {
				topic = *ev.Subject
			}
			if p.streams[stream] == nil {
				continue
			}
			c := p.convTopic(stream, topic)
			n := *m
			p.oublier(conv, n.ID)
			n.Conv = c.id
			if old.unread[id] {
				delete(old.unread, id)
				c.unread[id] = true
			}
			if old.mention[id] {
				delete(old.mention, id)
				c.mention[id] = true
			}
			p.remember(n)
			p.noteLast(c, n)
			sortie = append(sortie, n)
			changees = append(changees, conv, c.id)
		}
	}
	p.mu.Unlock()
	for _, m := range sortie {
		emit("message", map[string]any{"item": m})
	}
	for _, c := range uniques(changees) {
		p.emitConv(c, false)
	}
}

func uniques(l []string) []string {
	vus := map[string]bool{}
	var out []string
	for _, s := range l {
		if !vus[s] {
			vus[s] = true
			out = append(out, s)
		}
	}
	return out
}

func (p *Pont) onDelete(ev *evenement) {
	ids := ev.MessageIDs
	if len(ids) == 0 && ev.MessageID != 0 {
		ids = []int{ev.MessageID}
	}
	var sortie []Message
	p.mu.Lock()
	for _, id := range ids {
		conv, m := p.trouver(id)
		if m == nil {
			continue
		}
		n := retired(*m)
		p.remember(n)
		if c := p.convs[conv]; c != nil {
			delete(c.unread, id)
			delete(c.mention, id)
		}
		sortie = append(sortie, n)
	}
	p.mu.Unlock()
	for _, m := range sortie {
		emit("message", map[string]any{"item": m})
	}
}

func (p *Pont) onReaction(ev *evenement) {
	p.mu.Lock()
	_, m := p.trouver(ev.MessageID)
	if m == nil {
		p.mu.Unlock()
		return
	}
	n := *m
	r := p.reaction(zReaction{EmojiName: ev.EmojiName, EmojiCode: ev.EmojiCode, ReactionType: ev.ReactionType, UserID: ev.UserID})
	var l []Reaction
	for _, x := range n.Reactions {
		if !(x.Actor == r.Actor && x.Emoji == r.Emoji) {
			l = append(l, x)
		}
	}
	if ev.Op == "add" {
		l = append(l, r)
	}
	n.Reactions = l
	p.remember(n)
	p.mu.Unlock()
	emit("message", map[string]any{"item": n})
}

func (p *Pont) onSubscription(ev *evenement) {
	switch ev.Op {
	case "add":
		p.mu.Lock()
		var nouveaux []int
		for i := range ev.Subscriptions {
			s := ev.Subscriptions[i]
			if p.streams[s.ID] == nil {
				nouveaux = append(nouveaux, s.ID)
			}
			p.streams[s.ID] = &s
		}
		gen := p.gen
		p.mu.Unlock()
		for _, id := range nouveaux {
			go p.topicsDe(gen, id, true)
		}
	case "remove":
		for _, s := range ev.Subscriptions {
			p.retirerFlux(s.ID)
		}
	case "update":
		p.mu.Lock()
		s := p.streams[ev.StreamID]
		if s != nil && ev.Property == "name" {
			if v, ok := ev.Value.(string); ok {
				s.Name = v
			}
		}
		var convs []string
		if s != nil {
			for id, c := range p.convs {
				if c.stream == s.ID {
					convs = append(convs, id)
				}
			}
		}
		p.mu.Unlock()
		for _, id := range convs {
			p.emitConv(id, false)
		}
	}
}

// retirerFlux: I left a stream: its topics disappear.
func (p *Pont) retirerFlux(stream int) []string {
	p.mu.Lock()
	delete(p.streams, stream)
	var partis []string
	for id, c := range p.convs {
		if c.stream == stream {
			delete(p.convs, id)
			delete(p.msgs, id)
			partis = append(partis, id)
		}
	}
	p.mu.Unlock()
	sort.Strings(partis)
	for _, id := range partis {
		emit("deleted", map[string]any{"conv": id})
	}
	return partis
}

func (p *Pont) onFlags(ev *evenement) {
	op := firstOf(ev.Op, ev.Operation)
	if ev.Flag != "read" {
		return
	}
	var changees []string
	p.mu.Lock()
	if op == "add" && ev.All {
		for id, c := range p.convs {
			if len(c.unread) > 0 {
				c.unread, c.mention = map[int]bool{}, map[int]bool{}
				changees = append(changees, id)
			}
		}
	}
	for _, mid := range ev.Messages {
		for id, c := range p.convs {
			switch op {
			case "add":
				if c.unread[mid] {
					delete(c.unread, mid)
					delete(c.mention, mid)
					changees = append(changees, id)
				}
			case "remove":
				if m := p.recalled(id, strconv.Itoa(mid)); m != nil && !m.FromMe {
					c.unread[mid] = true
					if m.MentionsMe {
						c.mention[mid] = true
					}
					changees = append(changees, id)
				}
			}
		}
	}
	p.mu.Unlock()
	for _, id := range uniques(changees) {
		p.emitConv(id, false)
	}
}

func (p *Pont) onTyping(ev *evenement) {
	if ev.Sender == nil {
		return
	}
	p.mu.Lock()
	if ev.Sender.UserID == p.me {
		p.mu.Unlock()
		return
	}
	var conv string
	if ev.MessageType == "stream" {
		if p.streams[ev.StreamID] == nil {
			p.mu.Unlock()
			return
		}
		prefixe := "t" + strconv.Itoa(ev.StreamID) + ":"
		low := strings.ToLower(ev.Topic)
		for id, c := range p.convs {
			if strings.HasPrefix(id, prefixe) && strings.ToLower(c.topic) == low {
				conv = id
			}
		}
	} else {
		var ids []int
		for _, r := range ev.Recipients {
			ids = append(ids, r.UserID)
		}
		var autres []int
		for _, id := range ids {
			if id != p.me {
				autres = append(autres, id)
			}
		}
		sort.Ints(autres)
		if len(autres) > 0 && p.convs[directID(autres)] != nil {
			conv = directID(autres)
		}
	}
	name := p.userName(ev.Sender.UserID)
	p.mu.Unlock()
	if conv != "" {
		emit("typing", map[string]any{"conv": conv, "on": ev.Op == "start", "name": name})
	}
}

// ---- Memory ----

// remember keeps (or replaces) a message, sorted by id. Call with p.mu held.
func (p *Pont) remember(m Message) {
	l := p.msgs[m.Conv]
	n, _ := strconv.Atoi(m.ID)
	i := sort.Search(len(l), func(i int) bool { k, _ := strconv.Atoi(l[i].ID); return k >= n })
	if i < len(l) && l[i].ID == m.ID {
		l[i] = m
	} else {
		l = append(l, Message{})
		copy(l[i+1:], l[i:])
		l[i] = m
	}
	if len(l) > maxMsgsParConv {
		l = l[len(l)-maxMsgsParConv:]
	}
	p.msgs[m.Conv] = l
}

func (p *Pont) oublier(conv, id string) { // call with p.mu held
	l := p.msgs[conv]
	for i := range l {
		if l[i].ID == id {
			p.msgs[conv] = append(l[:i:i], l[i+1:]...)
			return
		}
	}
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

// noteLast: the conversation's last message, for its preview. Call with p.mu held.
func (p *Pont) noteLast(c *convState, m Message) {
	n, _ := strconv.Atoi(m.ID)
	if n < c.lastID && c.time != 0 {
		return
	}
	c.lastID, c.time = n, m.Time
	c.preview = shorten(previewOf(textBody(m), m.Attachments), 120)
	if m.System != "" {
		c.preview = m.Text
	}
	c.fromMe = m.FromMe
}

// ---- The list ----

func (p *Pont) convOut(c *convState) Conversation { // call with p.mu held
	out := Conversation{
		ID: c.id, Preview: c.preview, FromMe: c.fromMe, Time: c.time,
		Unread: len(c.unread) > 0, Members: []string{},
	}
	if c.stream != 0 {
		out.Name = firstOf(c.topic, "(sans sujet)")
		out.Group, out.Large, out.Kind = true, true, "topic"
		out.Parent = "s" + strconv.Itoa(c.stream)
		if s := p.streams[c.stream]; s != nil {
			out.ParentName = "#" + s.Name
			out.Color = s.Color
		}
		out.Mentions = len(c.mention)
		return out
	}
	var noms []string
	for _, id := range c.autres {
		noms = append(noms, p.userName(id))
	}
	out.Name = strings.Join(noms, ", ")
	if len(c.autres) > 1 {
		out.Group = true
		out.Members = noms
	}
	return out
}

func (p *Pont) sortedConvs() []Conversation {
	p.mu.Lock()
	defer p.mu.Unlock()
	var directs []*convState
	parFlux := map[int][]*convState{}
	for id, c := range p.convs {
		if _, cache := p.masques[id]; cache {
			continue
		}
		if c.stream == 0 {
			if c.lastID > 0 || c.ouvert {
				directs = append(directs, c)
			}
			continue
		}
		if p.streams[c.stream] != nil {
			parFlux[c.stream] = append(parFlux[c.stream], c)
		}
	}
	plusRecent := func(l []*convState) {
		sort.Slice(l, func(i, j int) bool {
			if l[i].recent() != l[j].recent() {
				return l[i].recent() > l[j].recent()
			}
			return l[i].id < l[j].id
		})
	}
	plusRecent(directs)
	list := []Conversation{}
	for i, c := range directs {
		if i >= maxDirects && !c.ouvert {
			continue
		}
		list = append(list, p.convOut(c))
	}
	var topics []*convState
	for _, l := range parFlux {
		plusRecent(l)
		for i, c := range l {
			if i < maxTopicsParFlux || c.ouvert || len(c.unread) > 0 {
				topics = append(topics, c)
			}
		}
	}
	plusRecent(topics)
	for i, c := range topics {
		if i >= maxTopics && !c.ouvert {
			continue
		}
		list = append(list, p.convOut(c))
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
	go p.avatarsDirects(list)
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

// ---- Start-up: recent messages, then topics ----

// recentes: the last messages (all my streams, then direct messages), for
// previews and times. Two requests.
func (p *Pont) recentes() {
	a, err := p.api()
	if err != nil {
		return
	}
	for _, narrow := range []any{[]any{}, []map[string]any{{"operator": "is", "operand": "dm"}}} {
		ctx, annule := context.WithTimeout(p.ctx, 60*time.Second)
		var r reponseMessages
		err := a.call(ctx, http.MethodGet, "/api/v1/messages", url.Values{
			"anchor": {"newest"}, "num_before": {"200"}, "num_after": {"0"},
			"narrow": {jsonParam(narrow)}, "apply_markdown": {"false"}, "client_gravatar": {"true"},
		}, &r)
		annule()
		if err != nil {
			log.Warn().Str("err", err.Error()).Msg("messages récents")
			return
		}
		p.mu.Lock()
		for i := range r.Messages {
			zm := &r.Messages[i]
			if zm.Type == "stream" && p.streams[zm.StreamID] == nil {
				continue
			}
			c := p.convDe(zm)
			m := p.convertir(zm, c.id)
			if old := p.recalled(c.id, m.ID); old != nil {
				m.TmpID = old.TmpID
			}
			p.remember(m)
			p.noteLast(c, m)
		}
		p.mu.Unlock()
	}
}

// chargerTopics: each stream's recent topics, one stream per second at
// most, then the list again.
func (p *Pont) chargerTopics(gen int) {
	p.mu.Lock()
	var ids []int
	for id := range p.streams {
		ids = append(ids, id)
	}
	p.mu.Unlock()
	sort.Ints(ids)
	for i, id := range ids {
		if !p.topicsDe(gen, id, false) {
			return
		}
		if i%10 == 9 {
			p.listConversations(false)
		}
		select {
		case <-time.After(time.Second):
		case <-p.ctx.Done():
			return
		}
	}
	p.listConversations(false)
}

// topicsDe: one stream's recent topics (GET /users/me/{id}/topics). annonce:
// each new topic is announced (stream joined live). false: connection gone.
func (p *Pont) topicsDe(gen, stream int, annonce bool) bool {
	p.topicsMu.Lock()
	defer p.topicsMu.Unlock()
	p.mu.Lock()
	a, vivant := p.a, p.gen == gen
	p.mu.Unlock()
	if !vivant || a == nil {
		return false
	}
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	defer annule()
	var r struct {
		Topics []struct {
			Name  string `json:"name"`
			MaxID int    `json:"max_id"`
		} `json:"topics"`
	}
	if err := a.call(ctx, http.MethodGet, "/api/v1/users/me/"+strconv.Itoa(stream)+"/topics", nil, &r); err != nil {
		log.Warn().Str("err", err.Error()).Int("flux", stream).Msg("sujets")
		return true
	}
	sort.Slice(r.Topics, func(i, j int) bool { return r.Topics[i].MaxID > r.Topics[j].MaxID })
	var nouveaux []string
	p.mu.Lock()
	if p.streams[stream] == nil {
		p.mu.Unlock()
		return true
	}
	for i, t := range r.Topics {
		if i >= maxTopicsParFlux {
			break
		}
		_, existait := p.convs[topicID(stream, t.Name)]
		c := p.convTopic(stream, t.Name)
		c.maxID = max(c.maxID, t.MaxID)
		if !existait {
			nouveaux = append(nouveaux, c.id)
		}
	}
	p.mu.Unlock()
	if annonce {
		for _, id := range nouveaux {
			p.emitConv(id, false)
		}
	}
	return true
}
