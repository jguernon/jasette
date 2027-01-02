package main

// The Discord session: the gateway connection, the state of private
// messages (kept up to date by events) and the UI's commands.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
)

// At most this many conversations in the list (the most recent).
const maxConvs = 200

// At most this many messages kept in memory per conversation (reactions,
// quotes, search).
const maxMsgsPerConv = 200

// At most this many messages per history page (the web client asks for 50).
const maxPage = 50

type chanState struct {
	ch      *discordgo.Channel
	lastID  string // the last message (snowflake)
	readID  string // the last read message (read state)
	preview string
	fromMe  bool
	known   bool // preview and fromMe come from a real message

	// Server channel (serveurs.go): the guild, if I write in it, and the
	// unread mentions (read_state, then received messages).
	guild    string
	canSend  bool
	mentions int
}

type Pont struct {
	ctx context.Context

	mu        sync.Mutex
	sess      *discordgo.Session
	gen       int // the current session; events from an old one are ignored
	sf        *sessionFile
	me        *discordgo.User
	ready     bool
	login     bool // login in progress from "pair" or "login": emit paired
	users     map[string]*discordgo.User
	nicks     map[string]string // friends' nicknames
	friends   map[string]bool
	chans     map[string]*chanState // by conversation id ("g<guild>:<channel>" for a server channel)
	guilds    map[string]*guildState
	guildChan map[string]string    // bare channel → conversation, for server channels
	msgs      map[string][]Message // per conversation, oldest to newest
	pending   map[string]string    // nonce → tmp_id of sends in progress
	typing    map[string]*time.Timer
	typed     map[string]time.Time // last "typing" sent, per conversation
	avatars   map[string]string    // conversation → avatar already announced (URL)
	// The requested author photos (id → URL) and their queue.
	auteurs     map[string]string
	fileAuteurs chan demandeAuteur
	pairing     context.CancelFunc

	presenceOn bool
	presence   map[string]presenceState

	rest throttle // api discord.com
	cdn  throttle // cdn.discordapp.com (images, attachments)
	// Attachment downloads: at most dlSimultanes at a
	// time, and only one per file (media.go).
	dl      chan struct{}
	dlEnvol map[string]bool // under mu

	events chan any

	// « Quoi de neuf ? » ("What's new?", notes.go).
	notes *notesPont
}

func newPont(ctx context.Context) *Pont {
	p := &Pont{
		ctx:         ctx,
		users:       map[string]*discordgo.User{},
		nicks:       map[string]string{},
		friends:     map[string]bool{},
		chans:       map[string]*chanState{},
		guilds:      map[string]*guildState{},
		guildChan:   map[string]string{},
		msgs:        map[string][]Message{},
		pending:     map[string]string{},
		typing:      map[string]*time.Timer{},
		typed:       map[string]time.Time{},
		avatars:     map[string]string{},
		auteurs:     map[string]string{},
		fileAuteurs: make(chan demandeAuteur, 512),
		presenceOn:  presenceEnv(),
		presence:    map[string]presenceState{},
		rest:        throttle{gap: 400 * time.Millisecond},
		cdn:         throttle{gap: 150 * time.Millisecond},
		dl:          make(chan struct{}, dlSimultanes),
		dlEnvol:     map[string]bool{},
		events:      make(chan any, 8192),
	}
	p.notes = nouvellesNotesDiscord(p)
	go p.eventLoop()
	go p.boucleAuteurs()
	return p
}

// ---- resolver (convert.go) ----

func (p *Pont) userName(id string) string { // call with p.mu held
	if n := p.nicks[id]; n != "" {
		return n
	}
	if u := p.users[id]; u != nil {
		return u.DisplayName()
	}
	return ""
}

func (p *Pont) channelName(id string) string { // call with p.mu held
	if c := p.chans[p.convFor(id)]; c != nil {
		return p.convName(c)
	}
	return ""
}

func (p *Pont) meID() string { // call with p.mu held
	if p.me != nil {
		return p.me.ID
	}
	if p.sf != nil {
		return p.sf.UserID
	}
	return ""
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
	p.mu.Unlock()
	emitState("connecting")
	if err := p.connect(sf.Token, false); err != nil {
		log.Warn().Err(err).Msg("connexion")
		emitErr("connect", erreurConnexionDiscord(err, false))
		if refusDiscord(err) {
			emitState("unpaired")
			return
		}
		emitState("reconnecting")
		go p.retryLater()
	}
}

// retryLater: a new attempt after the first connection failed
// (no network at launch), with an increasing wait.
func (p *Pont) retryLater() {
	delay := 30 * time.Second
	for {
		select {
		case <-time.After(delay):
		case <-p.ctx.Done():
			return
		}
		p.mu.Lock()
		sf, live := p.sf, p.sess != nil
		p.mu.Unlock()
		if sf == nil || live {
			return
		}
		if err := p.connect(sf.Token, false); err == nil {
			return
		} else if refusDiscord(err) {
			emitErr("connect", erreurConnexionDiscord(err, false))
			emitState("unpaired")
			return
		}
		delay = min(delay*2, 10*time.Minute)
	}
}

// connect opens the gateway with this token, like the web client: the main
// page first (client version number), then IDENTIFY.
func (p *Pont) connect(token string, fromLogin bool) error {
	sess, err := sessionDiscord(token)
	if err != nil {
		return err
	}
	if !sess.IsUser {
		return errors.New("jeton refusé")
	}
	p.mu.Lock()
	if p.sess != nil {
		old := p.sess
		p.sess = nil
		go func() { _ = old.Close() }()
	}
	p.gen++
	gen := p.gen
	sf := p.sf
	if sf == nil || sf.Token != token {
		sf = &sessionFile{Token: token}
	}
	if sf.Heartbeat == nil || sf.Heartbeat.IsExpired() {
		hb := discordgo.NewHeartbeatSession()
		sf.Heartbeat = &hb
	}
	sf.Heartbeat.BumpLastUsed()
	if !fromLogin {
		p.sf = sf
		_ = saveSession(sf)
	}
	p.login = fromLogin
	p.ready = false
	p.mu.Unlock()

	sess.HeartbeatSession = *sf.Heartbeat
	sess.StateEnabled = false
	sess.LogLevel = discordgo.LogWarning
	if os.Getenv("JASETTE_DEBUG") != "" {
		sess.LogLevel = discordgo.LogInformational
	}
	sess.Logger = func(lvl, caller int, format string, a ...any) {
		msg := strings.TrimSpace(fmt.Sprintf(format, a...))
		switch lvl {
		case discordgo.LogError:
			log.Error().Str("discordgo", "").Msg(msg)
		case discordgo.LogWarning:
			log.Warn().Str("discordgo", "").Msg(msg)
		default:
			log.Debug().Str("discordgo", "").Msg(msg)
		}
	}
	sess.EventHandler = func(evt any) {
		select {
		case p.events <- genEvent{gen, evt, sf}:
		default:
			log.Warn().Msg("file d'événements pleine : événement perdu")
		}
	}
	if err := sess.LoadMainPage(p.ctx); err != nil {
		log.Warn().Err(err).Msg("page principale de Discord")
	}
	p.mu.Lock()
	if p.gen != gen {
		p.mu.Unlock()
		return errors.New("connexion remplacée")
	}
	p.sess = sess
	p.mu.Unlock()
	for i := 0; ; i++ {
		err = sess.Open()
		if errors.Is(err, discordgo.ErrImmediateDisconnect) && i < 3 {
			log.Warn().Err(err).Msg("nouvel essai dans 5 secondes")
			select {
			case <-time.After(5 * time.Second):
			case <-p.ctx.Done():
				return p.ctx.Err()
			}
			continue
		}
		break
	}
	if err != nil {
		p.mu.Lock()
		if p.gen == gen {
			p.sess = nil
		}
		p.mu.Unlock()
		return err
	}
	return nil
}

type genEvent struct {
	gen int
	evt any
	sf  *sessionFile
}

// Events, one at a time and in order (messages, reactions…).
func (p *Pont) eventLoop() {
	for {
		select {
		case <-p.ctx.Done():
			return
		case e := <-p.events:
			ge := e.(genEvent)
			p.mu.Lock()
			current := ge.gen == p.gen
			p.mu.Unlock()
			if current {
				p.safeHandle(ge)
			}
		}
	}
}

func (p *Pont) safeHandle(ge genEvent) {
	defer func() {
		if r := recover(); r != nil {
			log.Error().Any("panique", r).Msg("événement Discord")
		}
	}()
	p.handle(ge)
}

func (p *Pont) handle(ge genEvent) {
	switch evt := ge.evt.(type) {
	case *discordgo.Ready:
		p.onReady(evt, ge.sf)
	case *discordgo.ReadySupplemental:
		p.mu.Lock()
		for _, ch := range evt.LazyPrivateChannels {
			p.addChannel(ch)
		}
		// My roles in each server, if they weren't in READY.
		changed := false
		if len(evt.MergedMembers) == len(evt.Guilds) {
			for i, mg := range evt.Guilds {
				gs := p.guilds[mg.ID]
				if gs == nil || gs.member {
					continue
				}
				for _, m := range evt.MergedMembers[i] {
					if m != nil && m.UserID == p.meID() {
						gs.myRoles, gs.member = m.Roles, true
						p.refreshGuild(gs)
						changed = true
					}
				}
			}
		}
		p.mu.Unlock()
		if changed {
			emit("conversations", map[string]any{"items": p.sortedConvs()})
		}
	case *discordgo.GuildCreate:
		if evt.Guild != nil {
			p.onGuildCreate(evt.Guild)
		}
	case *discordgo.GuildUpdate:
		if evt.Guild != nil {
			p.onGuildCreate(evt.Guild)
		}
	case *discordgo.GuildDelete:
		if evt.Guild != nil {
			p.onGuildDelete(evt.Guild)
		}
	case *discordgo.GuildMemberUpdate:
		p.onMyRoles(evt.Member)
	case *discordgo.Resumed:
		p.mu.Lock()
		ok := p.me != nil
		p.ready = ok
		p.mu.Unlock()
		if ok {
			emitState("ready")
		}
	case *discordgo.Disconnect:
		p.mu.Lock()
		was := p.ready
		p.ready = false
		p.mu.Unlock()
		if was {
			emitState("reconnecting")
		}
	case *discordgo.InvalidAuth:
		p.onInvalidAuth()
	case *discordgo.ChannelCreate:
		if evt.Channel != nil && evt.GuildID != "" {
			p.onGuildChannel(evt.Channel, false)
			break
		}
		p.onChannel(evt.Channel)
	case *discordgo.ChannelUpdate:
		if evt.Channel != nil && evt.GuildID != "" {
			p.onGuildChannel(evt.Channel, false)
			break
		}
		p.onChannel(evt.Channel)
	case *discordgo.ChannelDelete:
		if evt.Channel != nil && evt.GuildID != "" {
			p.onGuildChannel(evt.Channel, true)
		} else if evt.Channel != nil {
			p.mu.Lock()
			_, ok := p.chans[evt.ID]
			delete(p.chans, evt.ID)
			delete(p.msgs, evt.ID)
			p.mu.Unlock()
			if ok {
				emit("deleted", map[string]any{"conv": evt.ID})
			}
		}
	case *discordgo.ChannelRecipientAdd:
		p.mu.Lock()
		c := p.chans[evt.ChannelID]
		if c != nil && evt.User != nil {
			p.users[evt.User.ID] = evt.User
			c.ch.Recipients = append(c.ch.Recipients, evt.User)
		}
		p.mu.Unlock()
		if c != nil {
			p.emitConv(evt.ChannelID, false)
		}
	case *discordgo.ChannelRecipientRemove:
		p.mu.Lock()
		c := p.chans[evt.ChannelID]
		if c != nil && evt.User != nil {
			kept := c.ch.Recipients[:0]
			for _, u := range c.ch.Recipients {
				if u != nil && u.ID != evt.User.ID {
					kept = append(kept, u)
				}
			}
			c.ch.Recipients = kept
		}
		p.mu.Unlock()
		if c != nil {
			p.emitConv(evt.ChannelID, false)
		}
	case *discordgo.MessageCreate:
		p.onMessage(evt.Message, false)
	case *discordgo.MessageUpdate:
		p.onMessage(evt.Message, true)
	case *discordgo.MessageDelete:
		p.onDelete(evt.ChannelID, evt.ID)
	case *discordgo.MessageDeleteBulk:
		for _, id := range evt.Messages {
			p.onDelete(evt.ChannelID, id)
		}
	case *discordgo.MessageReactionAdd:
		if evt.MessageReaction != nil {
			p.onReaction(evt.MessageReaction, true)
		}
	case *discordgo.MessageReactionRemove:
		if evt.MessageReaction != nil {
			p.onReaction(evt.MessageReaction, false)
		}
	case *discordgo.MessageAck:
		p.onAck(evt.ChannelID, evt.MessageID)
	case *discordgo.TypingStart:
		p.onTyping(evt)
	case *discordgo.PresenceUpdate:
		if evt.GuildID == "" && evt.User != nil {
			p.mu.Lock()
			p.notePresence(evt.User.ID, evt.Status)
			p.mu.Unlock()
		}
	case *discordgo.RelationshipAdd:
		p.onRelationship(evt.Relationship, true)
	case *discordgo.RelationshipUpdate:
		p.onRelationship(evt.Relationship, true)
	case *discordgo.RelationshipRemove:
		p.onRelationship(evt.Relationship, false)
	case *discordgo.UserUpdate:
		if evt.User != nil {
			p.mu.Lock()
			isMe := p.me != nil && evt.ID == p.me.ID
			if isMe {
				p.me = evt.User
			}
			p.mu.Unlock()
			if isMe {
				p.emitAccount()
			}
		}
	}
}

func (p *Pont) onReady(r *discordgo.Ready, sf *sessionFile) {
	if r.User == nil {
		return
	}
	p.mu.Lock()
	if p.sf != nil && p.sf.UserID != "" && p.sf.UserID != r.User.ID {
		// Another account: we forget everything about the old one.
		p.chans = map[string]*chanState{}
		p.msgs = map[string][]Message{}
		p.avatars = map[string]string{}
	}
	p.me = r.User

	p.users[r.User.ID] = r.User
	for _, u := range r.Users {
		if u != nil {
			p.users[u.ID] = u
		}
	}
	p.nicks, p.friends = map[string]string{}, map[string]bool{}
	for _, rel := range r.Relationships {
		p.noteRelationship(rel, true)
	}
	for _, ch := range r.PrivateChannels {
		p.addChannel(ch)
	}
	// Servers and their channels, as READY gives them (no request).
	present := map[string]bool{}
	for i, g := range r.Guilds {
		var mine *discordgo.Member
		if len(r.MergedMembers) == len(r.Guilds) {
			for _, m := range r.MergedMembers[i] {
				if m != nil && m.UserID == r.User.ID {
					mine = m
				}
			}
		}
		if mine == nil && g != nil {
			mine = p.myMember(g)
		}
		p.addGuild(g, mine)
		if g != nil {
			present[g.ID] = true
		}
	}
	// Servers left during a disconnection.
	for id := range p.guilds {
		if !present[id] {
			p.removeGuild(id)
		}
	}
	if r.ReadState != nil {
		for _, e := range r.ReadState.Entries {
			if c := p.chans[p.convFor(e.ID)]; c != nil {
				c.readID = string(e.LastMessageID)
				if c.guild != "" {
					c.mentions = e.MentionCount
				}
			}
		}
	}
	sf.UserID = r.User.ID
	// Discord may hand out a refreshed token in READY (discordgo already uses
	// it for this session): kept for the next launch, or the old one expires.
	if r.AuthToken != "" && r.AuthToken != sf.Token {
		sf.Token = r.AuthToken
	}
	p.sf = sf
	_ = saveSession(sf)
	login := p.login
	p.login = false
	p.ready = true
	if p.pairing != nil {
		p.pairing()
		p.pairing = nil
	}
	for _, pr := range r.Presences {
		if pr != nil && pr.User != nil {
			p.notePresence(pr.User.ID, pr.Status)
		}
	}
	p.mu.Unlock()
	if login {
		emit("paired", nil)
	}
	p.emitAccount()
	emitState("ready")
	p.notes.annoncer()
	go p.myAvatar()
}

func (p *Pont) onInvalidAuth() {
	p.mu.Lock()
	sess := p.sess
	p.sess = nil
	p.gen++
	p.ready = false
	login := p.login
	p.login = false
	p.mu.Unlock()
	if sess != nil {
		go func() { _ = sess.Close() }()
	}
	if login {
		emitErr("login", errors.New("Discord a refusé ce jeton (invalide ou expiré)"))
	} else {
		emitErr("login", errors.New("Discord a fermé la session (jeton expiré, mot de passe changé ou appareil déconnecté) : reconnectez Discord"))
	}
	p.forget()
	emitState("unpaired")
}

// forget: no more account (logout, token refused).
func (p *Pont) forget() {
	removeSession()
	p.mu.Lock()
	p.sf, p.me = nil, nil
	p.chans = map[string]*chanState{}
	p.guilds = map[string]*guildState{}
	p.guildChan = map[string]string{}
	p.msgs = map[string][]Message{}
	p.users = map[string]*discordgo.User{}
	p.nicks, p.friends = map[string]string{}, map[string]bool{}
	p.avatars = map[string]string{}
	p.auteurs = map[string]string{}
	p.presence = map[string]presenceState{}
	p.mu.Unlock()
}

func (p *Pont) emitAccount() {
	p.mu.Lock()
	me := p.me
	p.mu.Unlock()
	if me == nil {
		return
	}
	emit("account", map[string]any{"service": serviceName(), "name": me.DisplayName(), "id": me.ID, "email": ""})
}

func (p *Pont) unpair() {
	if p.cancelPairing() {
		emitState("unpaired")
		return
	}
	p.mu.Lock()
	sess := p.sess
	p.sess = nil
	p.gen++
	p.ready = false
	p.mu.Unlock()
	if sess != nil {
		// Like the web client's « Déconnexion » (Log Out): the session also disappears
		// from the account's device list.
		ctx, annule := context.WithTimeout(p.ctx, 15*time.Second)
		if p.rest.wait(ctx) == nil {
			if err := sess.Logout(); err != nil {
				log.Warn().Err(err).Msg("déconnexion")
			}
		}
		annule()
		_ = sess.Close()
	}
	p.forget()
	emitState("unpaired")
}

func (p *Pont) shutdown() {
	p.cancelPairing()
	p.mu.Lock()
	sess := p.sess
	p.sess = nil
	p.gen++
	p.mu.Unlock()
	if sess != nil {
		_ = sess.Close()
	}
}

// api: the ready session, or a readable error.
func (p *Pont) api() (*discordgo.Session, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sess == nil || p.me == nil {
		return nil, errors.New("Discord n'est pas connecté")
	}
	return p.sess, nil
}

// ---- Conversations ----

// addChannel keeps a private thread (private message or group). Call with p.mu held.
func (p *Pont) addChannel(ch *discordgo.Channel) {
	if ch == nil || ch.GuildID != "" || (ch.Type != discordgo.ChannelTypeDM && ch.Type != discordgo.ChannelTypeGroupDM) {
		return
	}
	// The recipients: in full (events), or by id (READY).
	if len(ch.Recipients) == 0 && len(ch.RecipientIDs) > 0 {
		for _, id := range ch.RecipientIDs {
			if u := p.users[id]; u != nil {
				ch.Recipients = append(ch.Recipients, u)
			} else {
				ch.Recipients = append(ch.Recipients, &discordgo.User{ID: id})
			}
		}
	}
	for _, u := range ch.Recipients {
		if u != nil && u.Username != "" {
			p.users[u.ID] = u
		}
	}
	c := p.chans[ch.ID]
	if c == nil {
		c = &chanState{}
		p.chans[ch.ID] = c
	}
	c.ch = ch
	if compareIDs(ch.LastMessageID, c.lastID) > 0 {
		c.lastID = ch.LastMessageID
		c.known = false
	}
}

func (p *Pont) onChannel(ch *discordgo.Channel) {
	if ch == nil || ch.GuildID != "" {
		return
	}
	p.mu.Lock()
	_, existed := p.chans[ch.ID]
	if existed && len(ch.Recipients) == 0 && len(ch.RecipientIDs) == 0 {
		ch.Recipients = p.chans[ch.ID].ch.Recipients
	}
	p.addChannel(ch)
	_, ok := p.chans[ch.ID]
	p.mu.Unlock()
	if ok {
		p.emitConv(ch.ID, false)
		if !existed {
			go p.fetchAvatars([]string{ch.ID})
		}
	}
}

// recipients: the thread's other members. Call with p.mu held.
func (p *Pont) recipients(c *chanState) []*discordgo.User {
	me := p.meID()
	var out []*discordgo.User
	for _, u := range c.ch.Recipients {
		if u != nil && u.ID != me {
			if full := p.users[u.ID]; full != nil {
				u = full
			}
			out = append(out, u)
		}
	}
	return out
}

// convName: a thread's displayed name. Call with p.mu held.
func (p *Pont) convName(c *chanState) string {
	if c.ch.Name != "" {
		return c.ch.Name
	}
	var names []string
	for _, u := range p.recipients(c) {
		names = append(names, firstOf(p.userName(u.ID), u.Username, "?"))
	}
	if len(names) == 0 {
		return "Discord"
	}
	return strings.Join(names, ", ")
}

// unread: a message from others newer than the last read one. Call with p.mu held.
func (c *chanState) unread() bool {
	if c.lastID == "" || compareIDs(c.lastID, c.readID) <= 0 {
		return false
	}
	return !(c.known && c.fromMe)
}

func (p *Pont) convOut(id string, c *chanState) Conversation { // call with p.mu held
	out := Conversation{
		ID:      id,
		Name:    p.convName(c),
		Preview: c.preview,
		FromMe:  c.known && c.fromMe,
		Time:    snowflakeTime(c.lastID),
		Unread:  c.unread(),
		Group:   c.ch.Type == discordgo.ChannelTypeGroupDM,
		Members: []string{},
	}
	if out.Time == 0 {
		out.Time = snowflakeTime(rawChannel(id))
	}
	if c.guild != "" {
		p.guildFields(&out, c)
		if !out.Unread {
			out.Mentions = 0
		}
		return out
	}
	if out.Group {
		for _, u := range p.recipients(c) {
			out.Members = append(out.Members, firstOf(p.userName(u.ID), u.Username))
		}
	}
	return out
}

func (p *Pont) sortedConvs() []Conversation {
	p.mu.Lock()
	defer p.mu.Unlock()
	var list, salons []Conversation
	for id, c := range p.chans {
		if c.guild != "" {
			salons = append(salons, p.convOut(id, c))
		} else {
			list = append(list, p.convOut(id, c))
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Time > list[j].Time })
	if len(list) > maxConvs {
		list = list[:maxConvs]
	}
	// Server channels have their own cap (Groups tab).
	sort.Slice(salons, func(i, j int) bool { return salons[i].Time > salons[j].Time })
	if len(salons) > maxSalons {
		salons = salons[:maxSalons]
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
	ids := make([]string, 0, len(list))
	for _, c := range list {
		if !c.Large { // no image for server channels
			ids = append(ids, c.ID)
		}
	}
	if len(ids) > 60 {
		ids = ids[:60]
	}
	go func() {
		p.fetchAvatars(ids)
		p.fetchGuildIcons()
	}()
}

func (p *Pont) emitConv(id string, open bool) {
	p.mu.Lock()
	c := p.chans[id]
	if c == nil {
		p.mu.Unlock()
		return
	}
	item := p.convOut(id, c)
	p.mu.Unlock()
	ev := map[string]any{"item": item}
	if open {
		ev["open"] = true
	}
	emit("conversation", ev)
}

// ---- Messages in memory ----

// remember keeps (or replaces) a message. Call with p.mu held.
func (p *Pont) remember(m Message) {
	l := p.msgs[m.Conv]
	i := sort.Search(len(l), func(i int) bool { return compareIDs(l[i].ID, m.ID) >= 0 })
	if i < len(l) && l[i].ID == m.ID {
		l[i] = m
	} else {
		l = append(l, Message{})
		copy(l[i+1:], l[i:])
		l[i] = m
	}
	if len(l) > maxMsgsPerConv {
		l = l[len(l)-maxMsgsPerConv:]
	}
	p.msgs[m.Conv] = l
}

func (p *Pont) recalled(conv, id string) *Message { // call with p.mu held
	l := p.msgs[conv]
	i := sort.Search(len(l), func(i int) bool { return compareIDs(l[i].ID, id) >= 0 })
	if i < len(l) && l[i].ID == id {
		return &l[i]
	}
	return nil
}

// noteLast: a thread's last message, for its preview. Call with p.mu held.
// Returns true if the conversation changed.
func (p *Pont) noteLast(c *chanState, m Message) bool {
	if compareIDs(m.ID, c.lastID) < 0 {
		return false
	}
	preview := shorten(previewOf(textBody(m), m.Attachments), 120)
	if m.Kind == "admin" {
		preview = m.Text
	}
	changed := c.lastID != m.ID || c.preview != preview || c.fromMe != m.FromMe || !c.known
	c.lastID, c.preview, c.fromMe, c.known = m.ID, preview, m.FromMe, true
	if m.FromMe {
		c.readID = m.ID
	}
	return changed
}

// ---- Message events ----

func (p *Pont) onMessage(dm *discordgo.Message, update bool) {
	if dm == nil {
		return
	}
	p.mu.Lock()
	conv := p.convFor(dm.ChannelID)
	c := p.chans[conv]
	p.mu.Unlock()
	if c == nil {
		// An unknown server channel (invisible, or beyond the cap):
		// ignored, without a request.
		if update || dm.GuildID != "" {
			return
		}
		// A private message in a thread not yet known: we ask for it once.
		ch, err := p.fetchChannel(dm.ChannelID)
		if err != nil || ch.GuildID != "" {
			return
		}
		p.mu.Lock()
		p.addChannel(ch)
		c = p.chans[dm.ChannelID]
		p.mu.Unlock()
		if c == nil {
			return
		}
		go p.fetchAvatars([]string{dm.ChannelID})
	}
	p.mu.Lock()
	if dm.Author != nil && dm.Author.Username != "" {
		p.users[dm.Author.ID] = dm.Author
	}
	var m Message
	old := p.recalled(conv, dm.ID)
	if update && (dm.Author == nil || dm.Timestamp.IsZero()) {
		// Partial update (a link's preview, usually).
		if old == nil {
			p.mu.Unlock()
			return
		}
		m = *old
		if lp := linkPreviewOf(dm); lp != nil {
			m.LinkPreview = lp
		}
	} else {
		m = convertMessage(dm, p)
		m.Conv = conv
		m.MentionsMe, m.ReplyToMe = p.mentionsMe(dm), p.replyToMe(dm, conv)
		p.noteAuteur(&m, dm, c)
		if old != nil {
			keepQuote(&m, dm, old)
			m.TmpID = old.TmpID
			if len(old.Reactions) == len(m.Reactions) {
				m.Reactions = old.Reactions
			}
		}
	}
	if tmp, ok := p.pending[string(dm.Nonce)]; ok && dm.Nonce != "" {
		m.TmpID = tmp
		delete(p.pending, string(dm.Nonce))
	}
	p.remember(m)
	changed := false
	if !update {
		changed = p.noteLast(c, m)
		if c.guild != "" && m.MentionsMe && !m.FromMe {
			c.mentions++
			changed = true
		}
	} else if c.lastID == m.ID {
		changed = p.noteLast(c, m)
	}
	var stopTyping string
	if dm.Author != nil && !update {
		if t := p.typing[dm.ChannelID+"/"+dm.Author.ID]; t != nil {
			t.Stop()
			delete(p.typing, dm.ChannelID+"/"+dm.Author.ID)
			stopTyping = dm.Author.ID
		}
	}
	p.mu.Unlock()
	if stopTyping != "" {
		emit("typing", map[string]any{"conv": conv, "on": false})
	}
	emit("message", map[string]any{"item": m})
	if changed {
		p.emitConv(conv, false)
	}
}

func (p *Pont) onDelete(channel, id string) {
	p.mu.Lock()
	conv := p.convFor(channel)
	if p.chans[conv] == nil {
		p.mu.Unlock()
		return
	}
	var m Message
	if old := p.recalled(conv, id); old != nil {
		m = retired(*old)
	} else {
		m = retired(Message{ID: id, Conv: conv, Time: snowflakeTime(id), Kind: "discord", Status: "INCOMING_COMPLETE"})
	}
	p.remember(m)
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
}

func (p *Pont) onReaction(r *discordgo.MessageReaction, add bool) {
	p.mu.Lock()
	old := p.recalled(p.convFor(r.ChannelID), r.MessageID)
	if old == nil {
		// A message we don't have in memory: nothing to update (no
		// request to go fetch it).
		p.mu.Unlock()
		return
	}
	m := *old
	emoji := emojiText(&r.Emoji)
	fromMe := r.UserID == p.meID()
	reacts := append([]Reaction(nil), m.Reactions...)
	if add {
		dup := false
		for _, x := range reacts {
			if x.Emoji == emoji && ((fromMe && x.FromMe) || (x.Actor != "" && x.Actor == r.UserID)) {
				dup = true
			}
		}
		if !dup {
			name := ""
			if !fromMe {
				name = p.userName(r.UserID)
			}
			reacts = append(reacts, Reaction{Emoji: emoji, Sender: name, FromMe: fromMe, Actor: r.UserID})
		}
	} else {
		idx := -1
		for i, x := range reacts {
			if x.Emoji != emoji {
				continue
			}
			if (fromMe && x.FromMe) || (x.Actor != "" && x.Actor == r.UserID) {
				idx = i
				break
			}
			if idx < 0 && !fromMe && x.Actor == "" && !x.FromMe {
				idx = i
			}
		}
		if idx >= 0 {
			reacts = append(reacts[:idx], reacts[idx+1:]...)
		}
	}
	m.Reactions = reacts
	p.remember(m)
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
}

func (p *Pont) onAck(channel, id string) {
	p.mu.Lock()
	conv := p.convFor(channel)
	c := p.chans[conv]
	changed := false
	if c != nil && compareIDs(id, c.readID) > 0 {
		was := c.unread()
		c.readID = id
		changed = was != c.unread()
		if !c.unread() && c.mentions > 0 {
			c.mentions = 0
			changed = true
		}
	}
	p.mu.Unlock()
	if changed {
		p.emitConv(conv, false)
	}
}

func (p *Pont) onTyping(t *discordgo.TypingStart) {
	if t.GuildID != "" {
		// Servers: no "…" (too much noise, and the UI only shows it
		// for the open thread).
		return
	}
	p.mu.Lock()
	if p.chans[t.ChannelID] == nil || t.UserID == p.meID() {
		p.mu.Unlock()
		return
	}
	name := p.userName(t.UserID)
	k := t.ChannelID + "/" + t.UserID
	if old := p.typing[k]; old != nil {
		old.Stop()
	}
	// Discord sends no end: the "…" drops after 10 seconds.
	var timer *time.Timer
	timer = time.AfterFunc(10*time.Second, func() {
		p.mu.Lock()
		cur := p.typing[k] == timer
		if cur {
			delete(p.typing, k)
		}
		p.mu.Unlock()
		if cur {
			emit("typing", map[string]any{"conv": t.ChannelID, "on": false})
		}
	})
	p.typing[k] = timer
	p.mu.Unlock()
	ev := map[string]any{"conv": t.ChannelID, "on": true}
	if name != "" {
		ev["name"] = name
	}
	emit("typing", ev)
}

func (p *Pont) noteRelationship(rel *discordgo.Relationship, present bool) { // call with p.mu held
	if rel == nil {
		return
	}
	if !present {
		delete(p.nicks, rel.ID)
		delete(p.friends, rel.ID)
		return
	}
	if rel.Nickname != "" {
		p.nicks[rel.ID] = rel.Nickname
	} else {
		delete(p.nicks, rel.ID)
	}
	p.friends[rel.ID] = rel.Type == discordgo.RelationshipFriend
}

func (p *Pont) onRelationship(rel *discordgo.Relationship, present bool) {
	if rel == nil {
		return
	}
	p.mu.Lock()
	p.noteRelationship(rel, present)
	var convs []string
	for id, c := range p.chans {
		if c.ch.Type == discordgo.ChannelTypeDM {
			for _, u := range c.ch.Recipients {
				if u != nil && u.ID == rel.ID {
					convs = append(convs, id)
				}
			}
		}
	}
	p.mu.Unlock()
	for _, id := range convs {
		p.emitConv(id, false)
	}
}

// fetchChannel: an unknown thread (first message from a new person).
func (p *Pont) fetchChannel(id string) (*discordgo.Channel, error) {
	sess, err := p.api()
	if err != nil {
		return nil, err
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	if err := p.rest.wait(ctx); err != nil {
		return nil, err
	}
	return sess.Channel(id, discordgo.WithContext(ctx))
}
