package main

// The bridge's state: the session, the known conversations and their
// messages (in memory), the start and the end of a session.

import (
	"context"
	"errors"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxConvs       = 200
	pagesConvs     = 3 // pages of /api/v1/conversations at start (40 each)
	maxMsgsPerConv = 400
	maxStatuts     = 5000 // statuts.json
)

// ---- Mastodon's entities (only the fields used) ----

type compte struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	Acct         string `json:"acct"`
	DisplayName  string `json:"display_name"`
	Avatar       string `json:"avatar"`
	AvatarStatic string `json:"avatar_static"`
	Bot          bool   `json:"bot"`
}

func (c compte) nom() string {
	if n := strings.TrimSpace(c.DisplayName); n != "" {
		return n
	}
	return firstOf(c.Username, c.Acct)
}

type mention struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Acct     string `json:"acct"`
}

type piece struct {
	ID          string `json:"id"`
	Type        string `json:"type"` // image, gifv, video, audio, unknown
	URL         string `json:"url"`
	PreviewURL  string `json:"preview_url"`
	RemoteURL   string `json:"remote_url"`
	Description string `json:"description"`
	Meta        struct {
		Original struct {
			Width  int64 `json:"width"`
			Height int64 `json:"height"`
		} `json:"original"`
	} `json:"meta"`
}

type statut struct {
	ID              string    `json:"id"`
	CreatedAt       string    `json:"created_at"`
	EditedAt        *string   `json:"edited_at"`
	InReplyToID     string    `json:"in_reply_to_id"`
	Visibility      string    `json:"visibility"`
	Content         string    `json:"content"`
	SpoilerText     string    `json:"spoiler_text"`
	Account         compte    `json:"account"`
	Media           []piece   `json:"media_attachments"`
	Mentions        []mention `json:"mentions"`
	Favourited      bool      `json:"favourited"`
	FavouritesCount int       `json:"favourites_count"`
}

type convM struct {
	ID         string   `json:"id"`
	Unread     bool     `json:"unread"`
	Accounts   []compte `json:"accounts"`
	LastStatus *statut  `json:"last_status"`
}

type notif struct {
	ID      string  `json:"id"`
	Type    string  `json:"type"`
	Account compte  `json:"account"`
	Status  *statut `json:"status"`
}

// ---- The bridge ----

type Pont struct {
	ctx context.Context

	mu      sync.Mutex
	a       *api
	sess    *session
	moi     compte
	pret    bool
	gen     int
	annule  context.CancelFunc // the session's streams and poller
	attente *attenteLogin

	convs     map[string]*convM
	nouvelles map[string][]compte // local conversations not started yet ("nouveau:…")
	msgs      map[string][]Message
	bruts     map[string]*statut  // status id → the last version seen
	statConv  map[string]string   // status id → conversation
	favoris   map[string][]compte // status id → who favourited it (notifications)
	comptes   map[string]compte   // known accounts (search, new)
	avatars   map[string]string   // account id → file
	hotes     map[string]bool     // trusted media hosts
	medias    map[string]cleMedia // attachment id → addresses
	sale      bool                // statConv to write

	fluxOK atomic.Int32 // streams currently open
	dl     chan struct{}
}

func newPont(ctx context.Context) *Pont {
	p := &Pont{ctx: ctx, dl: make(chan struct{}, 3)}
	p.reset()
	return p
}

func (p *Pont) reset() {
	p.convs = map[string]*convM{}
	p.nouvelles = map[string][]compte{}
	p.msgs = map[string][]Message{}
	p.bruts = map[string]*statut{}
	p.statConv = map[string]string{}
	p.favoris = map[string][]compte{}
	p.comptes = map[string]compte{}
	p.avatars = map[string]string{}
	p.hotes = map[string]bool{}
	p.medias = map[string]cleMedia{}
}

func (p *Pont) estPret() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pret
}

// api: the client, if connected.
func (p *Pont) api() (*api, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.a == nil {
		return nil, errors.New("Mastodon n'est pas connecté")
	}
	return p.a, nil
}

func (p *Pont) start() {
	s, err := loadSession()
	if err != nil {
		emitState("unpaired")
		return
	}
	emitState("connecting")
	a := newAPI(s.Base, s.Token)
	delay := 15 * time.Second
	for {
		ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
		var moi compte
		_, err = a.get(ctx, "/api/v1/accounts/verify_credentials", nil, &moi)
		annule()
		if err == nil && moi.ID != "" {
			p.begin(s, a, &moi)
			return
		}
		if st := statusOf(err); st == 401 || st == 403 {
			emitErr("login", errors.New("Mastodon a refusé la session (jeton révoqué) : reconnectez Mastodon"))
			p.forget()
			emitState("unpaired")
			return
		}
		log.Warn().Str("err", erreurCourte(err)).Msg("connexion")
		emitState("reconnecting")
		select {
		case <-time.After(delay):
		case <-p.ctx.Done():
			return
		}
		delay = min(delay*2, 10*time.Minute)
	}
}

// begin: the session is valid; list, streams, poller.
func (p *Pont) begin(s *session, a *api, moi *compte) {
	ctx, annule := context.WithCancel(p.ctx)
	p.mu.Lock()
	if p.annule != nil {
		p.annule()
	}
	p.gen++
	g := p.gen
	p.a, p.sess, p.moi, p.pret, p.annule = a, s, *moi, true, annule
	for _, h := range s.HotesMedia {
		p.hotes[h] = true
	}
	p.hotes[hoteDe(s.Base)] = true
	p.mu.Unlock()
	p.chargerStatuts()
	p.emitAccount()
	emitState("ready")
	go p.monAvatar()
	if err := p.chargerConvs(ctx); err != nil {
		log.Warn().Str("err", erreurCourte(err)).Msg("liste")
		p.authPerdue(err)
	}
	p.emitList()
	go p.avatarsConvs()
	go p.flux(ctx, g, "/api/v1/streaming/direct")
	go p.flux(ctx, g, "/api/v1/streaming/user/notification")
	go p.sondage(ctx, g)
}

func (p *Pont) isGen(g int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.gen == g && p.pret
}

// authPerdue: a 401 means the token was revoked (on the instance's
// « Authorized apps » page, for example).
func (p *Pont) authPerdue(err error) bool {
	if statusOf(err) != 401 {
		return false
	}
	p.stop()
	emitErr("login", errors.New("Mastodon a fermé la session (jeton révoqué) : reconnectez Mastodon"))
	p.forget()
	emitState("unpaired")
	return true
}

func (p *Pont) stop() {
	p.mu.Lock()
	if p.annule != nil {
		p.annule()
		p.annule = nil
	}
	p.gen++
	p.pret = false
	p.mu.Unlock()
}

func (p *Pont) forget() {
	removeSession()
	p.mu.Lock()
	p.a, p.sess, p.moi = nil, nil, compte{}
	p.reset()
	p.mu.Unlock()
	_ = writeJSON(filepath.Join(mdDir(), "statuts.json"), map[string]string{})
}

func (p *Pont) shutdown() {
	p.stop()
	p.sauverStatuts()
}

func (p *Pont) emitAccount() {
	p.mu.Lock()
	moi, s := p.moi, p.sess
	p.mu.Unlock()
	if s == nil {
		return
	}
	emit("account", map[string]any{"service": serviceName(), "name": moi.nom(), "id": "@" + s.Acct, "email": "", "address": "@" + s.Acct})
}

// ---- statuts.json: status → conversation ----

func (p *Pont) chargerStatuts() {
	m := map[string]string{}
	_ = readJSON(filepath.Join(mdDir(), "statuts.json"), &m)
	p.mu.Lock()
	for k, v := range m {
		if _, ok := p.statConv[k]; !ok {
			p.statConv[k] = v
		}
	}
	p.mu.Unlock()
}

func (p *Pont) sauverStatuts() {
	p.mu.Lock()
	if !p.sale || p.sess == nil {
		p.mu.Unlock()
		return
	}
	p.sale = false
	ids := make([]string, 0, len(p.statConv))
	for k := range p.statConv {
		ids = append(ids, k)
	}
	// Mastodon ids are snowflake-like: the largest are the most recent.
	sort.Slice(ids, func(i, j int) bool { return compareIDs(ids[i], ids[j]) > 0 })
	if len(ids) > maxStatuts {
		for _, k := range ids[maxStatuts:] {
			delete(p.statConv, k)
		}
	}
	cp := make(map[string]string, len(p.statConv))
	for k, v := range p.statConv {
		cp[k] = v
	}
	p.mu.Unlock()
	_ = writeJSON(filepath.Join(mdDir(), "statuts.json"), cp)
}

// compareIDs: numeric ids of any length (longer = larger).
func compareIDs(a, b string) int {
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

func parseTime(s string) int64 {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return 0
	}
	return t.UnixMilli()
}

// ---- Conversations ----

func (p *Pont) chargerConvs(ctx context.Context) error {
	a, err := p.api()
	if err != nil {
		return err
	}
	q := url.Values{"limit": {"40"}}
	for page := 0; page < pagesConvs && q != nil; page++ {
		var l []convM
		h, err := a.get(ctx, "/api/v1/conversations", q, &l)
		if err != nil {
			return err
		}
		for i := range l {
			_, _ = p.noterConv(&l[i], false)
		}
		if len(l) == 0 {
			break
		}
		q = lienSuivant(h)
	}
	return nil
}

// noterConv: a conversation from the list or the stream. With live, its
// new (or edited) last status is returned, to go out as a "message";
// changed says whether the conversation's row changed.
func (p *Pont) noterConv(c *convM, live bool) (nouveau *Message, changed bool) {
	if c == nil || c.ID == "" {
		return nil, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	ancien := p.convs[c.ID]
	p.convs[c.ID] = c
	for _, a := range c.Accounts {
		p.comptes[a.ID] = a
	}
	changed = ancien == nil || ancien.Unread != c.Unread || len(ancien.Accounts) != len(c.Accounts)
	if s := c.LastStatus; s != nil {
		avant := p.bruts[s.ID]
		neuf := avant == nil || avant.Content != s.Content || ptrStr(avant.EditedAt) != ptrStr(s.EditedAt) ||
			avant.FavouritesCount != s.FavouritesCount || avant.Favourited != s.Favourited
		m := p.convertir(c.ID, s)
		p.remember(m)
		if neuf {
			changed = true
			if live {
				nouveau = &m
			}
		}
	}
	return nouveau, changed
}

func ptrStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// autres: the participants other than me.
func (p *Pont) autres(c []compte) []compte {
	var out []compte
	for _, a := range c {
		if a.ID != p.moi.ID {
			out = append(out, a)
		}
	}
	return out
}

func (p *Pont) convOut(c *convM) Conversation { // call with p.mu held
	autres := p.autres(c.Accounts)
	out := Conversation{ID: c.ID, Unread: c.Unread, Members: []string{}, Group: len(autres) > 1}
	noms := make([]string, 0, len(autres))
	for _, a := range autres {
		noms = append(noms, a.nom())
	}
	out.Name = strings.Join(noms, ", ")
	if out.Name == "" {
		out.Name = p.moi.nom() // a note to myself
	}
	if out.Group {
		out.Members = noms
	}
	if s := c.LastStatus; s != nil {
		out.Time = parseTime(s.CreatedAt)
		out.FromMe = s.Account.ID == p.moi.ID
		if m := p.recalled(c.ID, s.ID); m != nil {
			out.Preview = shorten(previewOf(sansCitation(*m), m.Attachments), 120)
			if m.System != "" {
				out.Preview = m.Text
			}
		}
	}
	return out
}

func (p *Pont) nouvelleOut(id string, cs []compte) Conversation { // call with p.mu held
	noms := make([]string, 0, len(cs))
	for _, a := range cs {
		noms = append(noms, a.nom())
	}
	out := Conversation{ID: id, Name: strings.Join(noms, ", "), Members: []string{}, Group: len(cs) > 1, Time: time.Now().UnixMilli()}
	if out.Group {
		out.Members = noms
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

func (p *Pont) emitList() {
	emit("conversations", map[string]any{"items": p.sortedConvs()})
}

func (p *Pont) listConversations(archive bool) {
	if archive {
		emit("conversations", map[string]any{"items": []Conversation{}, "folder": "archive"})
		return
	}
	p.emitList()
	go p.avatarsConvs()
}

func (p *Pont) emitConv(id string, open bool) {
	p.mu.Lock()
	var item Conversation
	if c := p.convs[id]; c != nil {
		item = p.convOut(c)
	} else if cs, ok := p.nouvelles[id]; ok {
		item = p.nouvelleOut(id, cs)
	} else {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	ev := map[string]any{"item": item}
	if open {
		ev["open"] = true
	}
	emit("conversation", ev)
}

// ---- Messages ----

// convertir: a status for the UI. Call with p.mu held.
func (p *Pont) convertir(conv string, s *statut) Message {
	p.bruts[s.ID] = s
	if p.statConv[s.ID] != conv {
		p.statConv[s.ID] = conv
		p.sale = true
	}
	fromMe := s.Account.ID == p.moi.ID
	m := Message{
		ID: s.ID, Conv: conv, FromMe: fromMe, Time: parseTime(s.CreatedAt),
		Kind: "mastodon", Status: "INCOMING_COMPLETE", Edited: s.EditedAt != nil,
	}
	if fromMe {
		m.Status = "OUTGOING_COMPLETE"
	} else {
		m.Sender = s.Account.nom()
		m.SenderID = s.Account.ID
	}
	m.Text = texteDe(s)
	for _, pc := range s.Media {
		att := p.pieceOut(pc)
		m.Attachments = append(m.Attachments, att)
	}
	if parent, ok := p.bruts[s.InReplyToID]; ok && s.InReplyToID != "" {
		m.ReplyTo = s.InReplyToID
		// Every status of a direct thread answers the one before it: only
		// a reply to an older status gets the quote line.
		if !p.suitDirectement(conv, parent.ID, s.ID) {
			qui := parent.Account.nom()
			if parent.Account.ID == p.moi.ID {
				qui = "Vous"
			}
			var atts []Attachment
			for _, pc := range parent.Media {
				atts = append(atts, Attachment{Mime: mimeDe(pc)})
			}
			m.Text = ligneCitation(qui, previewOf(texteDe(parent), atts)) + m.Text
		}
	}
	m.Reactions = p.reactionsDe(s)
	return m
}

// texteDe: a status's text as shown, without the mentions that address it.
func texteDe(s *statut) string {
	noms := map[string]bool{}
	for _, mn := range s.Mentions {
		noms[strings.ToLower(mn.Username)] = true
		noms[strings.ToLower(mn.Acct)] = true
	}
	texte := sansMentionsInitiales(htmlEnTexte(s.Content), noms)
	if sp := strings.TrimSpace(s.SpoilerText); sp != "" {
		texte = "⚠ " + sp + "\n\n" + texte
	}
	return texte
}

// suitDirectement: no other known status of the conversation between the
// parent and its reply. Call with p.mu held.
func (p *Pont) suitDirectement(conv, parent, id string) bool {
	for autre := range p.bruts {
		if compareIDs(autre, parent) > 0 && compareIDs(autre, id) < 0 && p.statConv[autre] == conv {
			return false
		}
	}
	return true
}

// reactionsDe: favourites as ❤️ (named when a notification told us who).
func (p *Pont) reactionsDe(s *statut) []Reaction {
	var out []Reaction
	if s.Favourited {
		out = append(out, Reaction{Emoji: "❤️", FromMe: true, Sender: p.moi.nom(), Actor: p.moi.ID})
	}
	nommes := 0
	for _, c := range p.favoris[s.ID] {
		if c.ID == p.moi.ID {
			continue
		}
		out = append(out, Reaction{Emoji: "❤️", Sender: c.nom(), Actor: c.ID})
		nommes++
	}
	reste := s.FavouritesCount - nommes
	if s.Favourited {
		reste--
	}
	for i := 0; i < reste && i < 50; i++ {
		out = append(out, Reaction{Emoji: "❤️"})
	}
	return out
}

// remember keeps (or replaces) a message, sorted by id. Call with p.mu held.
func (p *Pont) remember(m Message) {
	l := p.msgs[m.Conv]
	i := sort.Search(len(l), func(i int) bool { return compareIDs(l[i].ID, m.ID) >= 0 })
	if i < len(l) && l[i].ID == m.ID {
		if m.TmpID == "" {
			m.TmpID = l[i].TmpID
		}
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

func retired(m Message) Message {
	m.Text, m.Attachments, m.Reactions, m.ReplyTo = "🚫 Message retiré", nil, nil, ""
	m.System = "deleted"
	return m
}

// messages: the thread of the conversation's last status, direct statuses
// only (never marked as read: only "read" does that).
func (p *Pont) messages(cmd Cmd) {
	conv := cmd.Conv
	count := int(cmd.Count)
	if count <= 0 {
		count = 30
	}
	older := cmd.Before != ""
	p.mu.Lock()
	c := p.convs[conv]
	var dernier string
	if c != nil && c.LastStatus != nil {
		dernier = c.LastStatus.ID
	}
	p.mu.Unlock()
	if c == nil || dernier == "" || older {
		items, more := p.cachedPage(conv, cmd.Before, count)
		emit("messages", map[string]any{"conv": conv, "items": items, "older": older, "more": more})
		return
	}
	a, err := p.api()
	var ctxR struct {
		Ancestors   []statut `json:"ancestors"`
		Descendants []statut `json:"descendants"`
	}
	if err == nil {
		ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
		_, err = a.get(ctx, "/api/v1/statuses/"+url.PathEscape(dernier)+"/context", nil, &ctxR)
		annule()
	}
	if err != nil {
		log.Warn().Str("fil", conv).Str("err", erreurCourte(err)).Msg("historique")
		if p.authPerdue(err) {
			return
		}
		items, more := p.cachedPage(conv, "", count)
		emit("messages", map[string]any{"conv": conv, "items": items, "older": false, "more": more})
		return
	}
	fil := append(append(ctxR.Ancestors, *c.LastStatus), ctxR.Descendants...)
	sort.SliceStable(fil, func(i, j int) bool { return compareIDs(fil[i].ID, fil[j].ID) < 0 })
	p.mu.Lock()
	for i := range fil {
		s := &fil[i]
		if s.Visibility != "direct" {
			continue
		}
		p.bruts[s.ID] = s // so that replies inside the thread are recognized
	}
	for i := range fil {
		s := &fil[i]
		if s.Visibility != "direct" {
			continue
		}
		p.remember(p.convertir(conv, s))
	}
	p.mu.Unlock()
	p.sauverStatuts()
	items, more := p.cachedPage(conv, "", count)
	emit("messages", map[string]any{"conv": conv, "items": items, "older": false, "more": more})
}

// cachedPage: a page taken from memory.
func (p *Pont) cachedPage(conv, before string, count int) ([]Message, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.msgs[conv]
	end := len(l)
	if before != "" {
		for end > 0 && compareIDs(l[end-1].ID, before) >= 0 {
			end--
		}
	}
	start := max(0, end-count)
	return append([]Message{}, l[start:end]...), start > 0
}
