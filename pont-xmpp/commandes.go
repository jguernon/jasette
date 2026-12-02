package main

// The UI's commands: history (MAM), sending, corrections, retractions,
// reactions, read markers, typing, contacts and search. Each is a user
// action; the bridge does none of them on its own.

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"mellium.im/xmpp/jid"
)

// ---- History ----

// cachedPage: a page taken from memory (offline, no archive).
func (p *Pont) cachedPage(conv, before string, count int) ([]Message, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.msgs[conv]
	end := len(l)
	if before != "" {
		if t := p.retrouver(conv, before); t != nil {
			for end > 0 && l[end-1].Time >= t.Time {
				end--
			}
		}
	}
	start := max(0, end-count)
	return append([]Message{}, l[start:end]...), start > 0
}

// messages: one MAM page (XEP-0313), newest first; never marked as read
// (only "read" does that). Without an archive: what is in memory.
func (p *Pont) messages(cmd Cmd) {
	conv := cmd.Conv
	count := int(cmd.Count)
	if count <= 0 {
		count = 30
	}
	count = min(count, maxPage)
	older := cmd.Before != ""
	vide := func() {
		items, more := p.cachedPage(conv, cmd.Before, count)
		emit("messages", map[string]any{"conv": conv, "items": items, "older": older, "more": more})
	}
	p.mu.Lock()
	c := p.convs[conv]
	if c == nil {
		p.mu.Unlock()
		emit("messages", map[string]any{"conv": conv, "items": []Message{}, "older": older, "more": false})
		return
	}
	groupe := c.MUC
	prive := resourcePart(conv) != ""
	avant := ""
	if older {
		if t := p.retrouver(conv, cmd.Before); t != nil && t.idArchive != "" {
			avant = t.idArchive
		}
		if avant == "" {
			avant = p.mamAvant[conv]
		}
	}
	p.mu.Unlock()
	li, err := p.api()
	if err != nil || prive || (older && avant == "") {
		vide()
		return
	}
	qid := randomID(6)
	col := &[]resultatMAM{}
	p.mu.Lock()
	p.collectes[qid] = col
	p.mu.Unlock()
	to, with := "", conv
	if groupe {
		to, with = conv, ""
	}
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	raw, err := li.iq(ctx, iqSet("mam-"+qid, to, mamQuery(qid, with, count, avant)))
	annule()
	p.mu.Lock()
	delete(p.collectes, qid)
	resultats := *col
	p.mu.Unlock()
	if err == nil {
		err = iqErreur(raw)
	}
	if err != nil {
		log.Info().Str("fil", conv).Str("err", erreurCourte(err)).Msg("archive (MAM)")
		vide()
		return
	}
	var fin stMAMFin
	_ = xml.Unmarshal(raw, &fin)
	o := origineMsg{archive: true}
	if groupe {
		o.salon = conv
	}
	var ids []string
	for _, r := range resultats {
		o.archiveID, o.stamp = r.id, r.stamp
		if id := p.appliquer(r.msg, o); id != "" {
			ids = append(ids, id)
		}
	}
	items := []Message{}
	vus := map[string]bool{}
	changed := false
	p.mu.Lock()
	for _, id := range ids {
		if t := p.retrouver(conv, id); t != nil && !vus[t.ID] {
			vus[t.ID] = true
			items = append(items, *t)
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Time < items[j].Time })
	if len(resultats) > 0 {
		premier := firstOf(fin.Fin.Set.First, resultats[0].id)
		if !older || p.mamAvant[conv] == "" || avant == p.mamAvant[conv] {
			p.mamAvant[conv] = premier
		}
	}
	if c := p.convs[conv]; c != nil && !older && len(items) > 0 {
		changed = p.noteLast(c, items[len(items)-1])
	}
	p.mu.Unlock()
	more := fin.Fin.Complete != "true" && len(resultats) > 0
	emit("messages", map[string]any{"conv": conv, "items": items, "older": older, "more": more})
	if changed {
		p.emitConv(conv, false)
	}
}

// ---- Sending ----

// cible: where a message to this conversation goes. Call with p.mu held.
func (p *Pont) cible(conv string) (c *convState, typ string, prive bool, err error) {
	c = p.convs[conv]
	if c == nil {
		if j, e := jid.Parse(conv); e != nil || j.Localpart() == "" {
			return nil, "", false, errors.New("conversation XMPP inconnue")
		}
		c = p.conv(conv)
	}
	if c.MUC {
		if !c.present {
			return nil, "", false, errors.New("XMPP : vous n'êtes pas (encore) dans ce salon")
		}
		return c, "groupchat", false, nil
	}
	return c, "chat", resourcePart(conv) != "", nil
}

func (p *Pont) send(cmd Cmd) {
	text := strings.TrimSpace(cmd.Text)
	if text == "" {
		return
	}
	p.envoyerTexte(cmd, text, nil)
}

// envoyerTexte: a message, optionally with an uploaded file (its address
// in the body and in jabber:x:oob).
func (p *Pont) envoyerTexte(cmd Cmd, text string, piece *Attachment) {
	tmp := firstOf(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	fail := func(err error) {
		log.Warn().Str("err", err.Error()).Msg("envoi")
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	li, err := p.api()
	if err != nil {
		fail(err)
		return
	}
	id := randomID(8)
	p.mu.Lock()
	c, typ, prive, err := p.cible(cmd.Conv)
	if err != nil {
		p.mu.Unlock()
		fail(err)
		return
	}
	groupe := typ == "groupchat"
	s := sortant{to: cmd.Conv, typ: typ, id: id, body: text, muc: prive}
	if piece != nil {
		s.oob = piece.MediaID
	}
	m := Message{ID: id, idOrigine: id, Conv: cmd.Conv, Text: text, FromMe: true, Status: "OUTGOING_COMPLETE",
		Time: time.Now().UnixMilli(), Kind: "xmpp", TmpID: tmp}
	if piece != nil {
		m.Attachments = []Attachment{*piece}
		if text == piece.MediaID {
			m.Text = ""
		}
	}
	if cmd.ReplyTo != "" {
		if t := p.retrouver(cmd.Conv, cmd.ReplyTo); t != nil {
			if groupe {
				s.replyTo = firstOf(t.idArchive, t.ID)
				if t.SenderID != "" {
					s.replyJID = cmd.Conv + "/" + t.SenderID
				}
			} else {
				s.replyTo = firstOf(t.idOrigine, t.ID)
				if t.auteur != "" {
					s.replyJID = t.auteur
				}
			}
			citation := "> " + strings.SplitN(court(corps(*t), 100), "\n", 2)[0] + "\n"
			if corps(*t) == "" {
				citation = ""
			}
			s.body = citation + text
			s.replyLen = len([]rune(citation))
			m.ReplyTo = t.ID
			citer(&m, ligneCitation(citationDe(*t)))
		}
	}
	if groupe {
		p.envois[id] = &envoiEnCours{tmp: tmp, conv: cmd.Conv, msg: m}
	}
	_ = c
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	err = li.envoyer(ctx, s.xml())
	annule()
	if err != nil {
		p.mu.Lock()
		delete(p.envois, id)
		p.mu.Unlock()
		fail(fmt.Errorf("XMPP : %s", erreurCourte(err)))
		return
	}
	emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true})
	if groupe {
		// The room sends it back with its stanza-id (recu.go); if it does not
		// within 15 s, the message is shown with our id.
		go func() {
			select {
			case <-time.After(15 * time.Second):
			case <-p.ctx.Done():
				return
			}
			p.mu.Lock()
			e := p.envois[id]
			delete(p.envois, id)
			p.mu.Unlock()
			if e != nil {
				p.afficherEnvoi(e.msg)
			}
		}()
		return
	}
	p.afficherEnvoi(m)
}

// afficherEnvoi: my message, in memory and to the UI.
func (p *Pont) afficherEnvoi(m Message) {
	p.mu.Lock()
	p.remember(m)
	changed := false
	if c := p.convs[m.Conv]; c != nil {
		changed = p.noteLast(c, m)
	}
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
	if changed {
		p.emitConv(m.Conv, false)
		go p.sauverEtat()
	}
}

// referenceDe: how other clients name this message (XEP-0444, XEP-0424):
// the room's stanza-id in a room, the id attribute otherwise.
func referenceDe(t *Message, groupe bool) string {
	if groupe {
		return firstOf(t.idArchive, t.ID)
	}
	return firstOf(t.idOrigine, t.ID)
}

// react: one reaction at a time (the new one replaces mine; empty removes it).
func (p *Pont) react(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "react", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	li, err := p.api()
	if err != nil {
		fail(err)
		return
	}
	emoji := strings.TrimSpace(cmd.Emoji)
	p.mu.Lock()
	_, typ, prive, err := p.cible(cmd.Conv)
	t := p.retrouver(cmd.Conv, cmd.ID)
	if err != nil || t == nil {
		p.mu.Unlock()
		fail(firstErr(err, errors.New("message inconnu")))
		return
	}
	groupe := typ == "groupchat"
	s := sortant{to: cmd.Conv, typ: typ, id: randomID(8), reactionsID: referenceDe(t, groupe), muc: prive}
	if emoji != "" {
		s.reactions = []string{emoji}
	}
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	if err := li.envoyer(ctx, s.xml()); err != nil {
		fail(fmt.Errorf("XMPP : %s", erreurCourte(err)))
		return
	}
	if groupe {
		return // the room sends it back: recu.go updates the message
	}
	p.mu.Lock()
	var copie Message
	if t := p.retrouver(cmd.Conv, cmd.ID); t != nil {
		garde := t.Reactions[:0:0]
		for _, r := range t.Reactions {
			if !r.FromMe {
				garde = append(garde, r)
			}
		}
		if emoji != "" {
			garde = append(garde, Reaction{Emoji: emoji, FromMe: true, Actor: p.moi})
		}
		t.Reactions = garde
		copie = *t
	}
	p.mu.Unlock()
	if copie.ID != "" {
		emit("message", map[string]any{"item": copie})
	}
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// monDernier: my last message in the conversation. Call with p.mu held.
func (p *Pont) monDernier(conv string) *Message {
	l := p.msgs[conv]
	for i := len(l) - 1; i >= 0; i-- {
		if l[i].FromMe {
			return &l[i]
		}
	}
	return nil
}

// edit: XEP-0308 corrects only the last message (other clients ignore
// any other).
func (p *Pont) edit(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "edit", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	text := strings.TrimSpace(cmd.Text)
	li, err := p.api()
	if err != nil || text == "" {
		fail(firstErr(err, errors.New("texte vide")))
		return
	}
	p.mu.Lock()
	_, typ, prive, err := p.cible(cmd.Conv)
	t := p.retrouver(cmd.Conv, cmd.ID)
	if err == nil && (t == nil || !t.FromMe) {
		err = errors.New("seuls vos messages peuvent être modifiés")
	}
	if err == nil && p.monDernier(cmd.Conv) != t {
		err = errors.New("XMPP ne permet de corriger que votre dernier message")
	}
	if err != nil {
		p.mu.Unlock()
		fail(err)
		return
	}
	s := sortant{to: cmd.Conv, typ: typ, id: randomID(8), body: text, replace: firstOf(t.idOrigine, t.ID), muc: prive}
	groupe := typ == "groupchat"
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	if err := li.envoyer(ctx, s.xml()); err != nil {
		fail(fmt.Errorf("XMPP : %s", erreurCourte(err)))
		return
	}
	if groupe {
		return // the room's echo carries the correction
	}
	p.mu.Lock()
	var copie Message
	if t := p.retrouver(cmd.Conv, cmd.ID); t != nil {
		t.Text, t.Edited = text, true
		copie = *t
	}
	p.mu.Unlock()
	emit("message", map[string]any{"item": copie})
}

// retirer: XEP-0424 retraction of one of my messages.
func (p *Pont) retirer(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "retirer", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	li, err := p.api()
	if err != nil {
		fail(err)
		return
	}
	p.mu.Lock()
	_, typ, prive, err := p.cible(cmd.Conv)
	t := p.retrouver(cmd.Conv, cmd.ID)
	if err == nil && (t == nil || !t.FromMe) {
		err = errors.New("seuls vos messages peuvent être retirés")
	}
	if err != nil {
		p.mu.Unlock()
		fail(err)
		return
	}
	groupe := typ == "groupchat"
	s := sortant{to: cmd.Conv, typ: typ, id: randomID(8), retract: referenceDe(t, groupe), muc: prive,
		body: "Ce message a été retiré (votre application ne gère pas les retraits)."}
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	if err := li.envoyer(ctx, s.xml()); err != nil {
		fail(fmt.Errorf("XMPP : %s", erreurCourte(err)))
		return
	}
	if groupe {
		return
	}
	p.mu.Lock()
	var copie Message
	if t := p.retrouver(cmd.Conv, cmd.ID); t != nil {
		*t = retire(*t)
		copie = *t
	}
	p.mu.Unlock()
	emit("message", map[string]any{"item": copie})
}

// ---- Read ----

// markRead: the only command that tells the contact I have read (one-to-
// one chats: XEP-0333 "displayed", XEP-0184 receipt if asked for).
func (p *Pont) markRead(cmd Cmd) {
	p.mu.Lock()
	c := p.convs[cmd.Conv]
	if c == nil {
		p.mu.Unlock()
		return
	}
	avait := c.Unread > 0 || c.Mentions > 0
	c.Unread, c.Mentions = 0, 0
	var dernier *Message
	if !c.MUC {
		l := p.msgs[cmd.Conv]
		for i := len(l) - 1; i >= 0; i-- {
			if !l[i].FromMe {
				dernier = &l[i]
				break
			}
		}
	}
	var s *sortant
	if dernier != nil && (dernier.marquable || dernier.accuseDemande) {
		s = &sortant{to: firstOf(dernier.auteur, cmd.Conv), typ: "chat", id: randomID(8), muc: resourcePart(cmd.Conv) != ""}
		if resourcePart(cmd.Conv) != "" {
			s.to = cmd.Conv
		}
		if dernier.marquable {
			s.displayed = dernier.idOrigine
		}
		if dernier.accuseDemande {
			s.received = dernier.idOrigine
		}
		dernier.marquable, dernier.accuseDemande = false, false
	}
	p.mu.Unlock()
	if avait {
		p.emitConv(cmd.Conv, false)
		go p.sauverEtat()
	}
	if s == nil {
		return
	}
	if li, err := p.api(); err == nil {
		ctx, annule := context.WithTimeout(p.ctx, 20*time.Second)
		_ = li.envoyer(ctx, s.xml())
		annule()
	}
}

// sendTyping: XEP-0085, one-to-one chats only.
func (p *Pont) sendTyping(cmd Cmd) {
	p.mu.Lock()
	c := p.convs[cmd.Conv]
	ok := c != nil && !c.MUC
	p.mu.Unlock()
	li, err := p.api()
	if !ok || err != nil {
		return
	}
	etat := "paused"
	if cmd.On {
		etat = "composing"
	}
	s := sortant{to: cmd.Conv, typ: "chat", id: randomID(8), chatState: etat, noStore: true, muc: resourcePart(cmd.Conv) != ""}
	ctx, annule := context.WithTimeout(p.ctx, 10*time.Second)
	_ = li.envoyer(ctx, s.xml())
	annule()
}

// ---- New conversation, contacts, search ----

func (p *Pont) newChat(cmd Cmd) {
	q := strings.TrimSpace(firstOf(cmd.Number, cmd.Text, cmd.ID))
	q = strings.TrimPrefix(q, "xmpp:")
	if i := strings.IndexByte(q, '?'); i >= 0 {
		q = q[:i]
	}
	if q == "" {
		return
	}
	p.mu.Lock()
	if p.convs[q] != nil {
		p.mu.Unlock()
		p.emitConv(q, true)
		return
	}
	if b := bareJID(q); p.convs[b] != nil && !p.convs[b].MUC {
		p.mu.Unlock()
		p.emitConv(b, true)
		return
	}
	p.mu.Unlock()
	j, err := jid.Parse(q)
	if err != nil || j.Localpart() == "" {
		p.search(q)
		return
	}
	b := strings.ToLower(j.Bare().String())
	p.mu.Lock()
	c := p.conv(b)
	if c.Time == 0 {
		c.Time = time.Now().UnixMilli()
	}
	p.mu.Unlock()
	p.emitConv(b, true)
}

// listContacts: the roster.
func (p *Pont) listContacts() {
	p.mu.Lock()
	items := []map[string]any{}
	for j, it := range p.roster {
		items = append(items, map[string]any{"id": j, "name": firstOf(it.Name, localPart(j)), "path": ""})
	}
	p.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i]["name"].(string) < items[j]["name"].(string) })
	emit("contacts", map[string]any{"items": items})
}

// search: the roster and known one-to-one chats (the id goes to "new").
func (p *Pont) search(q string) {
	type item struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	items := []item{}
	defer func() { emit("search", map[string]any{"query": q, "items": items}) }()
	lq := plier(strings.TrimPrefix(q, "xmpp:"))
	if lq == "" {
		return
	}
	vus := map[string]bool{}
	p.mu.Lock()
	for j, it := range p.roster {
		if strings.Contains(plier(j), lq) || strings.Contains(plier(it.Name), lq) {
			vus[j] = true
			nom := firstOf(it.Name, localPart(j))
			items = append(items, item{ID: j, Name: nom + " (" + j + ")"})
		}
	}
	for id, c := range p.convs {
		if c.MUC || vus[id] {
			continue
		}
		if strings.Contains(plier(id), lq) || strings.Contains(plier(c.Nom), lq) {
			items = append(items, item{ID: id, Name: firstOf(c.Nom, p.nomContact(id)) + " (" + id + ")"})
		}
	}
	p.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	if len(items) > 30 {
		items = items[:30]
	}
	// A full address not in the roster: offer it as is.
	if j, err := jid.Parse(strings.TrimPrefix(q, "xmpp:")); err == nil && j.Localpart() != "" && !vus[strings.ToLower(j.Bare().String())] && len(items) == 0 {
		items = append(items, item{ID: strings.ToLower(j.Bare().String()), Name: j.Bare().String()})
	}
}

// searchMessages: the messages in memory whose text contains "text".
func (p *Pont) searchMessages(text string, limit int) {
	items := []map[string]any{}
	defer func() { emit("search_messages", map[string]any{"query": text, "items": items}) }()
	q := plier(text)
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
			if m.System == "" && strings.Contains(plier(m.Text), q) {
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
