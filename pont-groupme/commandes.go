package main

// The interface's commands: history, send, likes, read, search. Each is a
// user action; the bridge does none of them on its own.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

func (p *Pont) convConnue(id string) *conv {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c := p.convs[id]; c != nil {
		cp := *c
		return &cp
	}
	return nil
}

// ---- History ----

// messages: one page (groups: 100 at most; direct: GroupMe's 20), older
// ones through before_id. Never marked as read: only « read » does that.
func (p *Pont) messages(cmd Cmd) {
	id := cmd.Conv
	count := int(cmd.Count)
	if count <= 0 {
		count = 30
	}
	count = min(count, maxPage)
	older := cmd.Before != ""
	c := p.convConnue(id)
	if c == nil {
		emit("messages", map[string]any{"conv": id, "items": []Message{}, "older": older, "more": false})
		return
	}
	api, err := p.client()
	var page []gmMessage
	more := false
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	if err == nil {
		q := url.Values{}
		if older {
			q.Set("before_id", cmd.Before)
		}
		if c.Groupe {
			q.Set("limit", fmt.Sprint(count))
			var r struct {
				Messages []gmMessage `json:"messages"`
			}
			err = api.call(ctx, "GET", "/groups/"+url.PathEscape(c.ID)+"/messages", q, nil, &r)
			page, more = r.Messages, len(r.Messages) >= count
		} else {
			q.Set("other_user_id", c.Autre)
			var r struct {
				DirectMessages []gmMessage `json:"direct_messages"`
			}
			err = api.call(ctx, "GET", "/direct_messages", q, nil, &r)
			page, more = r.DirectMessages, len(r.DirectMessages) >= pageDirecte
		}
		if errors.Is(err, errPasDeMessages) {
			page, more, err = nil, false, nil
		}
		if err != nil {
			log.Warn().Str("err", err.Error()).Msg("historique")
		}
	}
	if err != nil {
		if errors.Is(err, errSession) {
			go p.sessionPerdue()
		}
		items, plus := p.cachedPage(id, cmd.Before, count)
		emit("messages", map[string]any{"conv": id, "items": items, "older": older, "more": plus})
		return
	}
	items := p.appliquerPage(id, page, older)
	emit("messages", map[string]any{"conv": id, "items": items, "older": older, "more": more})
	go p.auteursDe(id, items)
	if !older && len(items) > 0 {
		p.emitConv(id, false)
	}
}

// appliquerPage: a page's messages, oldest to newest, kept in memory.
func (p *Pont) appliquerPage(id string, page []gmMessage, older bool) []Message {
	sort.SliceStable(page, func(i, j int) bool {
		if page[i].CreatedAt != page[j].CreatedAt {
			return page[i].CreatedAt < page[j].CreatedAt
		}
		return page[i].ID < page[j].ID
	})
	p.mu.Lock()
	defer p.mu.Unlock()
	moi := p.moi()
	c := p.convs[id]
	items := []Message{}
	var retires []string
	for i := range page {
		gm := &page[i]
		if gm.Event != nil && gm.Event.Type == "message.deleted" && gm.Event.Data.MessageID != "" {
			retires = append(retires, gm.Event.Data.MessageID)
		}
		m, ok := convertir(gm, id, moi)
		if !ok {
			continue
		}
		if m.ReplyTo != "" {
			citer(&m, p.recalled(id, m.ReplyTo))
		}
		if c != nil && !c.Groupe && c.ConvID == "" && gm.ConversationID != "" {
			c.ConvID = gm.ConversationID
		}
		p.remember(m)
		if old := p.recalled(id, m.ID); old != nil {
			m = *old
		}
		items = append(items, m)
	}
	for _, r := range retires {
		for i := range items {
			if items[i].ID == r {
				items[i] = retired(items[i])
				p.remember(items[i])
			}
		}
	}
	if !older && c != nil && len(items) > 0 {
		p.noteLast(c, items[len(items)-1])
	}
	return items
}

func (p *Pont) cachedPage(conv, before string, count int) ([]Message, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.msgs[conv]
	end := len(l)
	if before != "" {
		for i, m := range l {
			if m.ID == before {
				end = i
				break
			}
		}
	}
	start := max(0, end-count)
	return append([]Message{}, l[start:end]...), start > 0
}

// ---- Sending ----

func explainSend(err error) error {
	switch statutDe(err) {
	case 0:
	case http.StatusUnauthorized:
		return errors.New("GroupMe refuse le jeton : reconnectez-vous")
	case http.StatusForbidden:
		return errors.New("GroupMe : vous ne pouvez pas écrire ici")
	case http.StatusNotFound:
		return errors.New("GroupMe : conversation ou message introuvable")
	case http.StatusTooManyRequests:
		return errors.New("GroupMe limite les envois pour l'instant : réessayez plus tard")
	case http.StatusRequestEntityTooLarge:
		return errors.New("GroupMe : fichier trop gros")
	default:
		return fmt.Errorf("GroupMe : %v", err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("GroupMe ne répond pas (délai dépassé)")
	}
	return fmt.Errorf("GroupMe : %v", err)
}

func nouveauGUID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "jasette-" + hex.EncodeToString(b)
}

// GroupMe's limit for a message's text.
const maxTexte = 1000

func (p *Pont) send(cmd Cmd) {
	text := strings.TrimSpace(cmd.Text)
	if text == "" {
		return
	}
	p.envoyer(cmd, text, nil)
}

// Images: GroupMe's image service accepts these, 20 MB.
const maxImage = 20 << 20

func (p *Pont) sendMedia(cmd Cmd) {
	tmp := firstOf(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	fail := func(err error) {
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	cmd.TmpID = tmp
	st, err := os.Stat(cmd.Path)
	if err != nil {
		fail(errors.New("fichier introuvable"))
		return
	}
	if st.Size() > maxImage {
		fail(errors.New("image trop grosse pour GroupMe (20 Mo au plus)"))
		return
	}
	data, err := os.ReadFile(cmd.Path)
	if err != nil {
		fail(err)
		return
	}
	mime := http.DetectContentType(data)
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		mime = mime[:i]
	}
	switch mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
	default:
		fail(errors.New("GroupMe : Jasette n'envoie que des images (JPEG, PNG, GIF, WebP)"))
		return
	}
	if p.convConnue(cmd.Conv) == nil {
		fail(errors.New("conversation GroupMe inconnue"))
		return
	}
	api, err := p.client()
	if err != nil {
		fail(err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 5*time.Minute)
	defer annule()
	u, err := api.televerserImage(ctx, data, mime)
	if err != nil {
		fail(explainSend(err))
		return
	}
	p.envoyer(cmd, strings.TrimSpace(cmd.Text), []map[string]any{{"type": "image", "url": u}})
}

// envoyer: a message (text, attachments) in a group or a direct conversation.
func (p *Pont) envoyer(cmd Cmd, text string, pieces []map[string]any) {
	tmp := firstOf(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	fail := func(err error) {
		log.Warn().Str("err", err.Error()).Msg("envoi")
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	c := p.convConnue(cmd.Conv)
	if c == nil {
		fail(errors.New("conversation GroupMe inconnue"))
		return
	}
	if len([]rune(text)) > maxTexte {
		fail(errors.New("GroupMe limite un message à 1 000 caractères"))
		return
	}
	api, err := p.client()
	if err != nil {
		fail(err)
		return
	}
	if cmd.ReplyTo != "" {
		p.mu.Lock()
		base := cmd.ReplyTo
		if old := p.recalled(cmd.Conv, cmd.ReplyTo); old != nil && old.baseReply != "" {
			base = old.baseReply
		}
		p.mu.Unlock()
		pieces = append(pieces, map[string]any{"type": "reply", "reply_id": cmd.ReplyTo, "base_reply_id": base})
	}
	if pieces == nil {
		pieces = []map[string]any{}
	}
	guid := nouveauGUID()
	p.mu.Lock()
	p.envois[guid] = tmp
	p.mu.Unlock()
	corps := map[string]any{"source_guid": guid, "text": text, "attachments": pieces}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	var gm gmMessage
	if c.Groupe {
		var r struct {
			Message gmMessage `json:"message"`
		}
		err = api.call(ctx, "POST", "/groups/"+url.PathEscape(c.ID)+"/messages", nil, map[string]any{"message": corps}, &r)
		gm = r.Message
	} else {
		corps["recipient_id"] = c.Autre
		var r struct {
			DirectMessage gmMessage `json:"direct_message"`
		}
		err = api.call(ctx, "POST", "/direct_messages", nil, map[string]any{"direct_message": corps}, &r)
		gm = r.DirectMessage
	}
	if err != nil {
		p.mu.Lock()
		delete(p.envois, guid)
		p.mu.Unlock()
		fail(explainSend(err))
		return
	}
	p.mu.Lock()
	delete(p.envois, guid)
	m, ok := convertir(&gm, cmd.Conv, p.moi())
	changed := false
	if ok {
		if m.ReplyTo != "" {
			citer(&m, p.recalled(cmd.Conv, m.ReplyTo))
		}
		m.TmpID = tmp
		p.remember(m)
		if k := p.convs[cmd.Conv]; k != nil {
			changed = p.noteLast(k, m)
		}
	}
	p.mu.Unlock()
	emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true})
	if ok {
		emit("message", map[string]any{"item": m})
	}
	if changed {
		p.emitConv(cmd.Conv, false)
	}
}

// ---- Likes ----

// estCoeur: the emojis sent as GroupMe's like (hearts, and 👍, the usual
// quick reaction).
func estCoeur(e string) bool {
	switch strings.TrimSuffix(strings.TrimSpace(e), "️") {
	case "❤", "♥", "💙", "💜", "💚", "💛", "🧡", "🖤", "🤍", "💕", "👍":
		return true
	}
	return false
}

// react: GroupMe's « like » (❤️). Empty: unlike.
func (p *Pont) react(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "react", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	c := p.convConnue(cmd.Conv)
	if c == nil || cmd.ID == "" {
		fail(errors.New("message inconnu"))
		return
	}
	aimer := strings.TrimSpace(cmd.Emoji) != ""
	if aimer && !estCoeur(cmd.Emoji) {
		fail(errors.New("GroupMe n'a que le « j'aime » (❤️)"))
		return
	}
	api, err := p.client()
	if err != nil {
		fail(err)
		return
	}
	cid := c.ID
	if !c.Groupe {
		p.mu.Lock()
		cid = firstOf(c.ConvID, idConvDirecte(p.moi(), c.Autre))
		p.mu.Unlock()
	}
	action := "like"
	if !aimer {
		action = "unlike"
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	if err := api.call(ctx, "POST", "/messages/"+url.PathEscape(cid)+"/"+url.PathEscape(cmd.ID)+"/"+action, nil, nil, nil); err != nil {
		fail(explainSend(err))
		return
	}
	// Push may not echo my own like: the message is updated here.
	p.mu.Lock()
	old := p.recalled(cmd.Conv, cmd.ID)
	if old == nil {
		p.mu.Unlock()
		return
	}
	m := *old
	moi := p.moi()
	var l []Reaction
	for _, r := range m.Reactions {
		if !r.FromMe {
			l = append(l, r)
		}
	}
	if aimer {
		l = append(l, Reaction{Emoji: "❤️", FromMe: true, Actor: moi})
	}
	m.Reactions = l
	p.remember(m)
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
}

// ---- Removing ----

// retirerMien: removes one of my messages for everyone (pont-irc/SALONS.md
// §7), as GroupMe's apps do: DELETE /conversations/<id>/messages/<id>.
func (p *Pont) retirerMien(cmd Cmd) {
	id := firstOf(cmd.ID, cmd.Msg)
	fail := func(err error) {
		emit("error", map[string]any{"where": "retirer", "text": err.Error(), "conv": cmd.Conv, "id": id})
	}
	c := p.convConnue(cmd.Conv)
	if c == nil || id == "" {
		fail(errors.New("message inconnu"))
		return
	}
	api, err := p.client()
	if err != nil {
		fail(err)
		return
	}
	cid := c.ID
	if !c.Groupe {
		p.mu.Lock()
		cid = firstOf(c.ConvID, idConvDirecte(p.moi(), c.Autre))
		p.mu.Unlock()
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	if err := api.call(ctx, "DELETE", "/conversations/"+url.PathEscape(cid)+"/messages/"+url.PathEscape(id), nil, nil, nil); err != nil {
		fail(explainSend(err))
		return
	}
	p.retirer(cmd.Conv, id)
}

// ---- Read ----

// markRead: Jasette's own read mark moves to the last message (GroupMe's
// API has none for groups; nothing is sent to GroupMe). Only on « read ».
func (p *Pont) markRead(cmd Cmd) {
	p.mu.Lock()
	c := p.convs[cmd.Conv]
	if c == nil || !c.unread() {
		p.mu.Unlock()
		return
	}
	p.marquer(c, c.LastTime)
	p.mu.Unlock()
	p.sauverLus()
	p.emitConv(cmd.Conv, false)
}

// ---- Search ----

// search: among known conversations; nothing is asked of GroupMe.
func (p *Pont) search(q string) {
	type item struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	items := []item{}
	defer func() { emit("search", map[string]any{"query": q, "items": items}) }()
	lq := plier(strings.TrimSpace(q))
	if lq == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.convs {
		if strings.Contains(plier(c.Nom), lq) {
			items = append(items, item{ID: c.ID, Name: c.Nom})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	if len(items) > 30 {
		items = items[:30]
	}
}

// newChat: a « search » result (a known conversation) opens. Jasette does
// not start new GroupMe conversations.
func (p *Pont) newChat(cmd Cmd) {
	q := strings.TrimPrefix(strings.TrimSpace(firstOf(cmd.Number, cmd.ID, cmd.Conv, cmd.Text)), "g:")
	p.mu.Lock()
	c := p.convs[q]
	var item Conversation
	if c != nil {
		item = p.convOut(c)
	}
	p.mu.Unlock()
	if c == nil {
		emitErr("new", errors.New("GroupMe : commencez la conversation dans GroupMe, elle apparaîtra ici"))
		return
	}
	emit("conversation", map[string]any{"item": item, "open": true})
}

func (p *Pont) searchMessages(text string, limit int) {
	items := []map[string]any{}
	defer func() {
		emit("search_messages", map[string]any{"query": text, "items": items})
	}()
	q := plier(strings.TrimSpace(text))
	if q == "" {
		return
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	p.mu.Lock()
	var hits []Message
	for _, l := range p.msgs {
		for _, m := range l {
			if m.Kind != "admin" && m.System == "" && strings.Contains(plier(m.Text), q) {
				hits = append(hits, m)
			}
		}
	}
	p.mu.Unlock()
	sort.Slice(hits, func(i, j int) bool { return hits[i].Time > hits[j].Time })
	for i, m := range hits {
		if i >= limit {
			break
		}
		items = append(items, map[string]any{
			"conv": m.Conv, "id": m.ID, "text": m.Text, "sender": m.Sender, "time": m.Time,
			"from_me": m.FromMe, "fromMe": m.FromMe,
		})
	}
}

func plier(s string) string {
	r := strings.NewReplacer("à", "a", "â", "a", "ä", "a", "á", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
		"î", "i", "ï", "i", "ô", "o", "ö", "o", "ù", "u", "û", "u", "ü", "u", "ç", "c", "œ", "oe", "æ", "ae")
	return r.Replace(strings.ToLower(s))
}
