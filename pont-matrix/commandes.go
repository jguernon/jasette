package main

// The interface's commands: history, send, reactions, edits, removals,
// read, invitations, new chats, search. Each is a user action; the bridge
// does none of them on its own.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

func (p *Pont) knownConv(conv string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.salons[conv]
	return s != nil && !s.Space
}

// ---- History ----

// The history filter: members loaded as needed.
var filtreHistorique = &mautrix.FilterPart{LazyLoadMembers: true}

// messages: one page of history (never marked as read: only « read » does
// that). When offline: what we have in memory.
func (p *Pont) messages(cmd Cmd) {
	conv := cmd.Conv
	count := int(cmd.Count)
	if count <= 0 {
		count = 30
	}
	count = min(count, maxPage)
	older := cmd.Before != ""
	if !p.knownConv(conv) {
		emit("messages", map[string]any{"conv": conv, "items": []Message{}, "older": older, "more": false})
		return
	}
	from := ""
	if older {
		p.mu.Lock()
		from = p.older[conv]
		p.mu.Unlock()
		if from == "" {
			items, more := p.cachedPage(conv, cmd.Before, count)
			emit("messages", map[string]any{"conv": conv, "items": items, "older": older, "more": more})
			return
		}
	}
	cli, err := p.api()
	var page *mautrix.RespMessages
	if err == nil {
		ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
		page, err = cli.Messages(ctx, id.RoomID(conv), from, "", mautrix.DirectionBackward, filtreHistorique, count)
		annule()
		if err != nil {
			log.Warn().Str("fil", conv).Str("err", erreurCourte(err)).Msg("historique")
		}
	}
	if err != nil {
		items, more := p.cachedPage(conv, cmd.Before, count)
		emit("messages", map[string]any{"conv": conv, "items": items, "older": older, "more": more})
		return
	}
	items := p.appliquerPage(conv, page, older)
	emit("messages", map[string]any{"conv": conv, "items": items, "older": older, "more": page.End != "" && len(page.Chunk) > 0})
	if !older && len(items) > 0 {
		p.emitConv(conv, false)
	}
}

// appliquerPage: the messages of a /messages page, oldest to newest, kept
// in memory. Edits, reactions and redactions of the page apply to its
// messages.
func (p *Pont) appliquerPage(conv string, page *mautrix.RespMessages, older bool) []Message {
	p.mu.Lock()
	c := p.crypto
	p.mu.Unlock()
	// Decryption first, without the lock.
	evs := make([]*event.Event, 0, len(page.Chunk))
	for i := len(page.Chunk) - 1; i >= 0; i-- {
		ev := page.Chunk[i]
		if ev == nil {
			continue
		}
		ev.RoomID = id.RoomID(conv)
		evs = append(evs, p.dechiffrerHistorique(p.ctx, c, ev))
	}
	sort.SliceStable(evs, func(i, j int) bool { return evs[i].Timestamp < evs[j].Timestamp })

	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.salons[conv]
	if s == nil {
		return []Message{}
	}
	for _, ev := range page.State {
		s.noteState(ev, p.me)
	}
	p.older[conv] = page.End
	var ordre []string
	vus := map[string]bool{}
	for _, ev := range evs {
		if ev.StateKey != nil {
			s.noteState(ev, p.me)
			continue
		}
		est := estMessage(ev.Type.Type) && remplace(ev) == "" || ev.Type.Type == "m.room.encrypted"
		out := p.traiterEvenement(s, ev, !older)
		if est && len(out) > 0 && !vus[out[0].ID] {
			vus[out[0].ID] = true
			ordre = append(ordre, out[0].ID)
		}
	}
	items := []Message{}
	for _, mid := range ordre {
		if m := p.recalled(conv, mid); m != nil {
			items = append(items, *m)
		}
	}
	return items
}

// cachedPage: a page taken from memory (offline, or no older token).
func (p *Pont) cachedPage(conv, before string, count int) ([]Message, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.msgs[conv]
	end := len(l)
	if before != "" {
		for i := range l {
			if l[i].ID == before {
				end = i
				break
			}
		}
	}
	start := max(0, end-count)
	return append([]Message{}, l[start:end]...), start > 0
}

// ---- Sending ----

// expliquerEnvoi: the homeserver's common refusals, in plain words.
func expliquerEnvoi(err error) error {
	switch {
	case errors.Is(err, mautrix.MForbidden):
		return errors.New("Matrix refuse : vous n'avez pas le droit d'écrire dans ce salon")
	case errors.Is(err, mautrix.MTooLarge):
		return errors.New("fichier ou message trop gros pour ce serveur Matrix")
	case estLimite(err):
		return errors.New("Matrix limite les envois pour l'instant : réessayez plus tard")
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("Matrix ne répond pas (délai dépassé)")
	}
	return fmt.Errorf("Matrix : %s", erreurCourte(err))
}

// pretAEnvoyer: the client, and whether the room can take a message (an
// encrypted room needs the crypto machine).
func (p *Pont) pretAEnvoyer(conv string) (*mautrix.Client, error) {
	cli, err := p.api()
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.salons[conv]
	if s == nil || s.Space {
		return nil, errors.New("conversation Matrix inconnue")
	}
	if s.Encrypted && p.crypto == nil {
		return nil, errors.New("salon chiffré, mais le chiffrement de bout en bout n'est pas disponible")
	}
	if s.Invite {
		return nil, errors.New("acceptez d'abord l'invitation")
	}
	return cli, nil
}

func (p *Pont) send(cmd Cmd) {
	text := strings.TrimSpace(cmd.Text)
	if text == "" {
		return
	}
	content := &event.MessageEventContent{MsgType: event.MsgText, Body: text, Mentions: &event.Mentions{}}
	p.envoyer(cmd, content, nil)
}

// envoyer: sends a message content; « local »: attachments as the UI already
// has them (the sent file).
func (p *Pont) envoyer(cmd Cmd, content *event.MessageEventContent, local []Attachment) {
	tmp := firstOf(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	fail := func(err error) {
		log.Warn().Str("err", err.Error()).Str("fil", cmd.Conv).Msg("envoi")
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	if len([]rune(content.Body)) > maxTexte {
		fail(fmt.Errorf("message trop long pour Matrix (%d caractères au plus)", maxTexte))
		return
	}
	cli, err := p.pretAEnvoyer(cmd.Conv)
	if err != nil {
		fail(err)
		return
	}
	if cmd.ReplyTo != "" {
		content.RelatesTo = (&event.RelatesTo{}).SetReplyTo(id.EventID(cmd.ReplyTo))
		p.mu.Lock()
		if old := p.recalled(cmd.Conv, cmd.ReplyTo); old != nil && old.SenderID != "" {
			content.Mentions.UserIDs = append(content.Mentions.UserIDs, id.UserID(old.SenderID))
		}
		p.mu.Unlock()
	}
	ctx, annule := context.WithTimeout(p.ctx, 5*time.Minute)
	defer annule()
	if err := p.rest.wait(ctx); err != nil {
		fail(err)
		return
	}
	resp, err := cli.SendMessageEvent(ctx, id.RoomID(cmd.Conv), event.EventMessage, content, mautrix.ReqSendEvent{TransactionID: "jasette" + tmp})
	if err != nil {
		fail(expliquerEnvoi(err))
		return
	}
	emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true})
	p.mu.Lock()
	s := p.salons[cmd.Conv]
	if s == nil {
		p.mu.Unlock()
		return
	}
	m := Message{ID: string(resp.EventID), Conv: cmd.Conv, FromMe: true, Time: time.Now().UnixMilli(), Kind: "matrix", Status: "OUTGOING_COMPLETE", TmpID: tmp}
	remplirContenu(&m, content, false, "")
	if len(local) > 0 {
		m.Attachments = local
	}
	if content.RelatesTo != nil {
		m.ReplyTo = cmd.ReplyTo
	}
	if old := p.recalled(cmd.Conv, m.ID); old != nil {
		// /sync was faster: keep its version, with our tmp_id.
		m = *old
		m.TmpID = tmp
	} else {
		p.completer(s, &m)
	}
	p.remember(m)
	p.noteLast(s, m)
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
	p.emitConv(cmd.Conv, false)
}

// ---- Reactions ----

// react: one reaction at a time, like Jasette's other services: the new one
// replaces mine (mine are redacted); empty, mine is removed.
func (p *Pont) react(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "react", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	if cmd.ID == "" {
		fail(errors.New("message inconnu"))
		return
	}
	cli, err := p.pretAEnvoyer(cmd.Conv)
	if err != nil {
		fail(err)
		return
	}
	emoji := strings.TrimSpace(cmd.Emoji)
	var miennes []string
	deja := false
	p.mu.Lock()
	for rid, r := range p.reacts {
		if r.conv == cmd.Conv && r.target == cmd.ID && r.sender == p.me {
			if r.key == emoji {
				deja = true
				continue
			}
			miennes = append(miennes, rid)
		}
	}
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	for _, rid := range miennes {
		if err := p.rest.wait(ctx); err != nil {
			fail(err)
			return
		}
		if _, err := cli.RedactEvent(ctx, id.RoomID(cmd.Conv), id.EventID(rid)); err != nil {
			log.Warn().Str("err", erreurCourte(err)).Msg("retrait de réaction")
		}
	}
	if emoji == "" || deja {
		return
	}
	if err := p.rest.wait(ctx); err != nil {
		fail(err)
		return
	}
	if _, err := cli.SendReaction(ctx, id.RoomID(cmd.Conv), id.EventID(cmd.ID), emoji); err != nil {
		fail(expliquerEnvoi(err))
	}
	// /sync sends the reaction back: the UI updates from that.
}

// ---- Edit and remove my messages ----

// contenuEdition: the m.replace event for a new text (pont-irc/SALONS.md §7).
func contenuEdition(cible, texte string) *event.MessageEventContent {
	return &event.MessageEventContent{
		MsgType:    event.MsgText,
		Body:       "* " + texte,
		Mentions:   &event.Mentions{},
		NewContent: &event.MessageEventContent{MsgType: event.MsgText, Body: texte, Mentions: &event.Mentions{}},
		RelatesTo:  (&event.RelatesTo{}).SetReplace(id.EventID(cible)),
	}
}

func (p *Pont) edit(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "edit", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	texte := strings.TrimSpace(cmd.Text)
	if texte == "" || cmd.ID == "" {
		fail(errors.New("il manque le message ou le nouveau texte"))
		return
	}
	cli, err := p.pretAEnvoyer(cmd.Conv)
	if err != nil {
		fail(err)
		return
	}
	p.mu.Lock()
	old := p.recalled(cmd.Conv, cmd.ID)
	mien := old != nil && old.FromMe && old.System == ""
	p.mu.Unlock()
	if !mien {
		fail(errors.New("on ne peut modifier que ses propres messages"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	if err := p.rest.wait(ctx); err != nil {
		fail(err)
		return
	}
	if _, err := cli.SendMessageEvent(ctx, id.RoomID(cmd.Conv), event.EventMessage, contenuEdition(cmd.ID, texte)); err != nil {
		fail(expliquerEnvoi(err))
		return
	}
	p.mu.Lock()
	old = p.recalled(cmd.Conv, cmd.ID)
	if old == nil {
		p.mu.Unlock()
		return
	}
	m := *old
	m.Text, m.Edited = texte, true
	if m.ReplyText != "" {
		m.Text = quoteLine(m.ReplyText) + texte
	}
	p.remember(m)
	if s := p.salons[cmd.Conv]; s != nil && s.LastID == m.ID {
		s.Preview = apercu(m)
		p.sale = true
	}
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
}

func (p *Pont) retirer(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "retirer", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	if cmd.ID == "" {
		fail(errors.New("message inconnu"))
		return
	}
	cli, err := p.api()
	if err != nil {
		fail(err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	if err := p.rest.wait(ctx); err != nil {
		fail(err)
		return
	}
	if _, err := cli.RedactEvent(ctx, id.RoomID(cmd.Conv), id.EventID(cmd.ID)); err != nil {
		if errors.Is(err, mautrix.MForbidden) {
			fail(errors.New("Matrix refuse : vous ne pouvez pas retirer ce message"))
		} else {
			fail(expliquerEnvoi(err))
		}
		return
	}
	p.mu.Lock()
	old := p.recalled(cmd.Conv, cmd.ID)
	if old == nil {
		p.mu.Unlock()
		return
	}
	m := retire(*old)
	p.remember(m)
	if s := p.salons[cmd.Conv]; s != nil && s.LastID == m.ID {
		s.Preview = m.Text
		p.sale = true
	}
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
}

// ---- Read ----

// markRead: a read receipt on the room's last message. The only command
// that sends one, on a user action, and only if the room is unread.
func (p *Pont) markRead(cmd Cmd) {
	p.mu.Lock()
	s := p.salons[cmd.Conv]
	if s == nil || s.LastID == "" || (s.Unread == 0 && s.Mentions == 0) || s.Invite {
		p.mu.Unlock()
		return
	}
	last := s.LastID
	s.Unread, s.Mentions = 0, 0
	p.sale = true
	p.mu.Unlock()
	p.emitConv(cmd.Conv, false)
	cli, err := p.api()
	if err != nil {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 20*time.Second)
	defer annule()
	if p.rest.wait(ctx) != nil {
		return
	}
	if err := cli.SendReceipt(ctx, id.RoomID(cmd.Conv), id.EventID(last), event.ReceiptTypeRead, nil); err != nil {
		log.Warn().Str("err", erreurCourte(err)).Str("fil", cmd.Conv).Msg("lu")
	}
}

// ---- Invitations ----

func (p *Pont) acceptInvite(cmd Cmd) {
	p.mu.Lock()
	s := p.salons[cmd.Conv]
	invite := s != nil && s.Invite
	direct, avec := false, ""
	if s != nil {
		direct, avec = s.Direct, s.DirectAvec
	}
	p.mu.Unlock()
	if !invite {
		return
	}
	cli, err := p.api()
	if err != nil {
		emitErr("accept", err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	if _, err := cli.JoinRoomByID(ctx, id.RoomID(cmd.Conv)); err != nil {
		code, texte := codeErreurSalon(err, cmd.Conv)
		emit("error", map[string]any{"where": "accept", "conv": cmd.Conv, "code": code, "text": texte})
		return
	}
	p.mu.Lock()
	if s := p.salons[cmd.Conv]; s != nil {
		s.Invite = false
		if s.Members[p.me] != nil {
			s.Members[p.me].Membership = "join"
		}
	}
	p.sale = true
	p.mu.Unlock()
	if direct && avec != "" {
		p.ajouterDirect(ctx, cli, avec, cmd.Conv)
	}
	p.emitConv(cmd.Conv, false)
}

func (p *Pont) ignoreInvite(cmd Cmd) {
	if !p.knownConv(cmd.Conv) {
		return
	}
	cli, err := p.api()
	if err != nil {
		emitErr("ignore", err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	if _, err := cli.LeaveRoom(ctx, id.RoomID(cmd.Conv)); err != nil && !errors.Is(err, mautrix.MNotFound) {
		emitErr("ignore", expliquerEnvoi(err))
		return
	}
	_, _ = cli.ForgetRoom(ctx, id.RoomID(cmd.Conv))
	p.oublierSalon(cmd.Conv)
	emit("deleted", map[string]any{"conv": cmd.Conv})
}

func (p *Pont) oublierSalon(conv string) {
	p.mu.Lock()
	delete(p.salons, conv)
	delete(p.msgs, conv)
	delete(p.older, conv)
	p.sale = true
	p.mu.Unlock()
}

// ajouterDirect: records the room as a direct chat with this person
// (m.direct account data, like Element).
func (p *Pont) ajouterDirect(ctx context.Context, cli *mautrix.Client, avec, room string) {
	p.mu.Lock()
	d := map[string][]string{}
	for u, l := range p.direct {
		d[u] = append([]string(nil), l...)
	}
	d[avec] = ajouter(d[avec], room)
	p.direct = d
	if s := p.salons[room]; s != nil {
		s.Direct, s.DirectAvec = true, avec
	}
	p.mu.Unlock()
	if err := cli.SetAccountData(ctx, "m.direct", d); err != nil {
		log.Warn().Str("err", erreurCourte(err)).Msg("m.direct")
	}
}

// ---- New chat ----

// newChat: opens a known room, or the direct chat with a person (an
// existing one, otherwise a new encrypted one).
func (p *Pont) newChat(cmd Cmd) {
	q := strings.TrimSpace(firstOf(cmd.Number, cmd.Text, cmd.ID, cmd.Conv))
	if q == "" {
		return
	}
	if p.knownConv(q) {
		p.emitConv(q, true)
		return
	}
	if !estMXID(q) {
		p.search(q)
		return
	}
	p.mu.Lock()
	for _, r := range p.direct[q] {
		if s := p.salons[r]; s != nil && !s.Space {
			p.mu.Unlock()
			p.emitConv(r, true)
			return
		}
	}
	for rid, s := range p.salons {
		if s.Direct && s.DirectAvec == q {
			p.mu.Unlock()
			p.emitConv(rid, true)
			return
		}
	}
	chiffre := p.crypto != nil
	p.mu.Unlock()
	cli, err := p.api()
	if err != nil {
		emitErr("new", err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	req := &mautrix.ReqCreateRoom{Preset: "trusted_private_chat", IsDirect: true, Invite: []id.UserID{id.UserID(q)}}
	if chiffre {
		req.InitialState = []*event.Event{{
			Type:    event.StateEncryption,
			Content: event.Content{Parsed: &event.EncryptionEventContent{Algorithm: id.AlgorithmMegolmV1}},
		}}
	}
	resp, err := cli.CreateRoom(ctx, req)
	if err != nil {
		emitErr("new", expliquerEnvoi(err))
		return
	}
	rid := string(resp.RoomID)
	p.mu.Lock()
	s := p.salonDe(rid)
	s.Direct, s.DirectAvec, s.Encrypted = true, q, chiffre
	s.Members[p.me] = &membre{Membership: "join", Name: p.monNom}
	s.Members[q] = &membre{Membership: "invite"}
	s.LastTS = time.Now().UnixMilli()
	p.mu.Unlock()
	p.ajouterDirect(ctx, cli, q, rid)
	p.emitConv(rid, true)
}

// ---- Search ----

func plier(s string) string {
	s = strings.ToLower(s)
	r := strings.NewReplacer("é", "e", "è", "e", "ê", "e", "ë", "e", "à", "a", "â", "a", "ä", "a",
		"î", "i", "ï", "i", "ô", "o", "ö", "o", "ù", "u", "û", "u", "ü", "u", "ç", "c")
	return r.Replace(s)
}

// search: known people and rooms, then the homeserver's user directory.
// The returned id goes to « new ».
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
	vus := map[string]bool{}
	p.mu.Lock()
	me := p.me
	for rid, s := range p.salons {
		if s.Space || s.Invite {
			continue
		}
		nom := s.nomSalon(me)
		if strings.Contains(plier(nom), lq) || strings.Contains(plier(s.Alias), lq) {
			items = append(items, item{ID: rid, Name: nom})
			vus[rid] = true
		}
		for uid, m := range s.Members {
			if uid == me || vus[uid] {
				continue
			}
			if strings.Contains(plier(m.Name), lq) || strings.Contains(strings.ToLower(uid), lq) {
				vus[uid] = true
				items = append(items, item{ID: uid, Name: firstOf(m.Name, localpart(uid)) + " (" + uid + ")"})
			}
		}
	}
	p.mu.Unlock()
	if estMXID(q) && !vus[q] {
		items = append(items, item{ID: q, Name: q})
		vus[q] = true
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	if len(items) > 30 {
		items = items[:30]
	}
	if len([]rune(lq)) < 3 {
		return
	}
	cli, err := p.api()
	if err != nil {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 15*time.Second)
	defer annule()
	if p.rest.wait(ctx) != nil {
		return
	}
	r, err := cli.SearchUserDirectory(ctx, q, 20)
	if err != nil || r == nil {
		return
	}
	for _, u := range r.Results {
		uid := string(u.UserID)
		if uid == me || vus[uid] {
			continue
		}
		vus[uid] = true
		items = append(items, item{ID: uid, Name: firstOf(u.DisplayName, localpart(uid)) + " (" + uid + ")"})
	}
}

// searchMessages: the in-memory messages whose text contains « text »,
// newest first, at most « limit ».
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
			if m.Kind != "admin" && strings.Contains(plier(m.Text), q) {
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
