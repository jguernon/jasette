package main

// The UI's commands: history, sending, reactions, edits, removal, read,
// files, new conversations, search. Each is a user action; the bridge
// does none of them on its own.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type reponseMessages struct {
	Messages    []zMessage `json:"messages"`
	FoundOldest bool       `json:"found_oldest"`
	FoundAnchor bool       `json:"found_anchor"`
}

// narrowDe: the Zulip narrow of a conversation.
func (p *Pont) narrowDe(conv string) ([]map[string]any, error) {
	stream, topic, autres, ok := parseConv(conv)
	if !ok {
		return nil, errors.New("conversation Zulip inconnue")
	}
	if stream != 0 {
		return []map[string]any{{"operator": "stream", "operand": stream}, {"operator": "topic", "operand": topic}}, nil
	}
	return []map[string]any{{"operator": "dm", "operand": autres}}, nil
}

func (p *Pont) knownConv(conv string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.convs[conv] != nil
}

// ---- History ----

// messages: one page (never marked as read: only « read » does that).
func (p *Pont) messages(cmd Cmd) {
	conv := cmd.Conv
	count := int(cmd.Count)
	if count <= 0 {
		count = 30
	}
	count = min(count, maxPage)
	older := cmd.Before != ""
	vide := func() {
		emit("messages", map[string]any{"conv": conv, "items": []Message{}, "older": older, "more": false})
	}
	narrow, err := p.narrowDe(conv)
	if err != nil || !p.knownConv(conv) {
		vide()
		return
	}
	a, err := p.api()
	var r reponseMessages
	if err == nil {
		q := url.Values{
			"anchor": {"newest"}, "num_before": {strconv.Itoa(count)}, "num_after": {"0"},
			"narrow": {jsonParam(narrow)}, "apply_markdown": {"false"}, "client_gravatar": {"true"},
		}
		if older {
			q.Set("anchor", cmd.Before)
			q.Set("include_anchor", "false")
		}
		ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
		err = a.call(ctx, http.MethodGet, "/api/v1/messages", q, &r)
		annule()
		if err != nil {
			log.Warn().Str("fil", conv).Str("err", err.Error()).Msg("historique")
		}
	}
	if err != nil {
		items, more := p.cachedPage(conv, cmd.Before, count)
		emit("messages", map[string]any{"conv": conv, "items": items, "older": older, "more": more})
		return
	}
	items := make([]Message, 0, len(r.Messages))
	changed := false
	p.mu.Lock()
	c := p.convs[conv]
	for i := range r.Messages {
		zm := &r.Messages[i]
		m := p.convertir(zm, conv)
		if old := p.recalled(conv, m.ID); old != nil {
			m.TmpID = old.TmpID
		}
		p.remember(m)
		items = append(items, m)
	}
	if c != nil && !older && len(items) > 0 {
		last := items[len(items)-1]
		if n, _ := strconv.Atoi(last.ID); n >= c.lastID || c.time == 0 {
			p.noteLast(c, last)
			changed = true
		}
	}
	p.mu.Unlock()
	emit("messages", map[string]any{"conv": conv, "items": items, "older": older, "more": !r.FoundOldest && len(items) > 0})
	if changed {
		p.emitConv(conv, false)
	}
}

// cachedPage: a page taken from memory (offline).
func (p *Pont) cachedPage(conv, before string, count int) ([]Message, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.msgs[conv]
	end := len(l)
	if before != "" {
		b, _ := strconv.Atoi(before)
		for end > 0 {
			n, _ := strconv.Atoi(l[end-1].ID)
			if n < b {
				break
			}
			end--
		}
	}
	start := max(0, end-count)
	return append([]Message{}, l[start:end]...), start > 0
}

// ---- Sending ----

const maxTexte = 10000

func expliquerEnvoi(err error) error {
	var z *zErr
	if errors.As(err, &z) {
		switch {
		case z.Status == http.StatusTooManyRequests:
			return errors.New("Zulip limite les envois pour l'instant : réessayez plus tard")
		case z.Code == "STREAM_DOES_NOT_EXIST":
			return errors.New("Zulip : ce canal n'existe plus")
		case z.Msg != "":
			return fmt.Errorf("Zulip a refusé le message : %s", z.Msg)
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("Zulip ne répond pas (délai dépassé)")
	}
	return fmt.Errorf("Zulip : %s", err.Error())
}

// citation: Zulip's quote-reply block for message id (like the web client).
// Call with p.mu held.
func (p *Pont) citation(conv, id string) string {
	q := p.recalled(conv, id)
	if q == nil {
		return ""
	}
	stream, topic, autres, _ := parseConv(conv)
	auteur := p.me
	if !q.FromMe {
		auteur, _ = strconv.Atoi(q.SenderID)
	}
	lien := ""
	if stream != 0 {
		nom := ""
		if s := p.streams[stream]; s != nil {
			nom = s.Name
		}
		lien = "#narrow/channel/" + strconv.Itoa(stream) + "-" + encoderHash(nom) + "/topic/" + encoderHash(topic) + "/near/" + id
	} else {
		ids := append([]int{p.me}, autres...)
		sort.Ints(ids)
		s := make([]string, len(ids))
		for i, x := range ids {
			s[i] = strconv.Itoa(x)
		}
		lien = "#narrow/dm/" + strings.Join(s, ",") + "-dm/near/" + id
	}
	if p.a != nil {
		lien = p.a.base + "/" + lien
	}
	return fmt.Sprintf("@_**%s|%d** [a dit](%s):\n```quote\n%s\n```\n", p.userName(auteur), auteur, lien, textBody(*q))
}

func (p *Pont) send(cmd Cmd) {
	text := strings.TrimSpace(cmd.Text)
	if text == "" {
		return
	}
	p.sendCommon(cmd, text, "")
}

func (p *Pont) sendMedia(cmd Cmd) {
	p.sendCommon(cmd, strings.TrimSpace(cmd.Text), cmd.Path)
}

func (p *Pont) sendCommon(cmd Cmd, text, path string) {
	tmp := firstOf(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	fail := func(err error) {
		log.Warn().Str("err", err.Error()).Str("fil", cmd.Conv).Msg("envoi")
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	stream, topic, autres, ok := parseConv(cmd.Conv)
	if !ok || !p.knownConv(cmd.Conv) {
		fail(errors.New("conversation Zulip inconnue"))
		return
	}
	a, err := p.api()
	if err != nil {
		fail(err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 5*time.Minute)
	defer annule()
	if path != "" {
		st, err := os.Stat(path)
		if err != nil {
			fail(fmt.Errorf("fichier illisible : %w", err))
			return
		}
		if st.Size() > maxUpload {
			fail(errors.New("fichier trop gros pour Zulip (25 Mo au plus)"))
			return
		}
		name := filepath.Base(path)
		lien, err := a.upload(ctx, path, name)
		if err != nil {
			fail(expliquerEnvoi(err))
			return
		}
		text = strings.TrimSpace(text + "\n[" + strings.NewReplacer("[", "(", "]", ")").Replace(name) + "](" + lien + ")")
	}
	if cmd.ReplyTo != "" {
		p.mu.Lock()
		text = p.citation(cmd.Conv, cmd.ReplyTo) + text
		p.mu.Unlock()
	}
	if len([]rune(text)) > maxTexte {
		fail(errors.New("Zulip limite un message à 10 000 caractères"))
		return
	}
	q := url.Values{"content": {text}}
	if stream != 0 {
		q.Set("type", "stream")
		q.Set("to", strconv.Itoa(stream))
		q.Set("topic", topic)
	} else {
		q.Set("type", "private")
		q.Set("to", jsonParam(autres))
	}
	var r struct {
		ID int `json:"id"`
	}
	if err := a.call(ctx, http.MethodPost, "/api/v1/messages", q, &r); err != nil {
		fail(expliquerEnvoi(err))
		return
	}
	emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true})
	// The message also comes back through the event queue; meanwhile, the
	// UI gets it now, with its tmp_id.
	p.mu.Lock()
	m := p.recalled(cmd.Conv, strconv.Itoa(r.ID))
	var out Message
	if m != nil {
		out = *m
	} else {
		zm := &zMessage{ID: r.ID, SenderID: p.me, Content: text, Timestamp: time.Now().Unix()}
		out = p.convertir(zm, cmd.Conv)
	}
	out.TmpID = tmp
	p.remember(out)
	var changed bool
	if c := p.convs[cmd.Conv]; c != nil {
		p.noteLast(c, out)
		changed = true
	}
	p.mu.Unlock()
	emit("message", map[string]any{"item": out})
	if changed {
		p.emitConv(cmd.Conv, false)
	}
}

// ---- Reactions ----

// react: one reaction at a time, like Jasette's other services: the new
// one replaces mine; empty, mine is removed.
func (p *Pont) react(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "react", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	if !p.knownConv(cmd.Conv) || cmd.ID == "" {
		fail(errors.New("message inconnu"))
		return
	}
	a, err := p.api()
	if err != nil {
		fail(err)
		return
	}
	emoji := strings.TrimSpace(cmd.Emoji)
	var name, code, typ string
	if emoji != "" {
		var ok bool
		if name, code, typ, ok = emojiVersZulip(emoji); !ok {
			fail(errors.New("Zulip : cet émoji n'est pas reconnu par Jasette, choisissez-en un plus courant"))
			return
		}
	}
	var mine []string
	p.mu.Lock()
	if m := p.recalled(cmd.Conv, cmd.ID); m != nil {
		for _, r := range m.Reactions {
			if r.FromMe && r.Emoji != emoji {
				mine = append(mine, r.Emoji)
			}
		}
	}
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	chemin := "/api/v1/messages/" + cmd.ID + "/reactions"
	for _, e := range mine {
		n, c, t, ok := emojiVersZulip(e)
		if !ok {
			continue
		}
		q := url.Values{"emoji_name": {n}}
		if c != "" {
			q.Set("emoji_code", c)
			q.Set("reaction_type", t)
		}
		if err := a.call(ctx, http.MethodDelete, chemin, q, nil); err != nil {
			log.Warn().Str("err", err.Error()).Msg("retrait de réaction")
		}
	}
	if emoji == "" {
		return
	}
	q := url.Values{"emoji_name": {name}}
	if code != "" {
		q.Set("emoji_code", code)
		q.Set("reaction_type", typ)
	}
	if err := a.call(ctx, http.MethodPost, chemin, q, nil); err != nil {
		fail(expliquerEnvoi(err))
	}
	// The event queue sends the reaction back: the UI updates from that.
}

// ---- Edit and removal (SALONS.md §7) ----

func (p *Pont) edit(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "edit", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	text := strings.TrimSpace(cmd.Text)
	if !p.knownConv(cmd.Conv) || cmd.ID == "" || text == "" {
		fail(errors.New("message inconnu"))
		return
	}
	a, err := p.api()
	if err != nil {
		fail(err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	if err := a.call(ctx, http.MethodPatch, "/api/v1/messages/"+cmd.ID, url.Values{"content": {text}}, nil); err != nil {
		fail(expliquerEnvoi(err))
		return
	}
	p.mu.Lock()
	m := p.recalled(cmd.Conv, cmd.ID)
	var out Message
	if m != nil {
		out = p.convertirTexte(*m, text)
		out.Edited = true
		p.remember(out)
	}
	p.mu.Unlock()
	if m != nil {
		emit("message", map[string]any{"item": out})
	}
}

func (p *Pont) retirer(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "retirer", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	if !p.knownConv(cmd.Conv) || cmd.ID == "" {
		fail(errors.New("message inconnu"))
		return
	}
	a, err := p.api()
	if err != nil {
		fail(err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	if err := a.call(ctx, http.MethodDelete, "/api/v1/messages/"+cmd.ID, nil, nil); err != nil {
		fail(expliquerEnvoi(err))
		return
	}
	p.mu.Lock()
	m := p.recalled(cmd.Conv, cmd.ID)
	out := Message{ID: cmd.ID, Conv: cmd.Conv, FromMe: true, Kind: "zulip", Status: statut(true), Time: time.Now().UnixMilli()}
	if m != nil {
		out = *m
	}
	out = retired(out)
	p.remember(out)
	p.mu.Unlock()
	emit("message", map[string]any{"item": out})
}

// ---- Read ----

// markRead: the conversation's unread messages, read at Zulip (and so on
// the other devices). The only command that does.
func (p *Pont) markRead(cmd Cmd) {
	p.mu.Lock()
	c := p.convs[cmd.Conv]
	if c == nil || len(c.unread) == 0 {
		p.mu.Unlock()
		return
	}
	ids := make([]int, 0, len(c.unread))
	for id := range c.unread {
		ids = append(ids, id)
	}
	c.unread, c.mention = map[int]bool{}, map[int]bool{}
	p.mu.Unlock()
	sort.Ints(ids)
	p.emitConv(cmd.Conv, false)
	a, err := p.api()
	if err != nil {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	for len(ids) > 0 {
		n := min(len(ids), 1000)
		if err := a.call(ctx, http.MethodPost, "/api/v1/messages/flags", url.Values{
			"messages": {jsonParam(ids[:n])}, "op": {"add"}, "flag": {"read"},
		}, nil); err != nil {
			log.Warn().Str("err", err.Error()).Str("fil", cmd.Conv).Msg("lu")
			return
		}
		ids = ids[n:]
	}
}

// ---- New conversations ----

// trouverPersonne: a user by id or email. Call with p.mu held.
func (p *Pont) trouverPersonne(q string) int {
	q = strings.TrimSpace(q)
	if n, err := strconv.Atoi(q); err == nil && n > 0 {
		return n
	}
	lq := strings.ToLower(q)
	for id, u := range p.users {
		if strings.ToLower(u.Email) == lq {
			return id
		}
	}
	return 0
}

func (p *Pont) newChat(cmd Cmd) {
	// A topic: {"conv":"s12","text":"topic"} (or an existing conversation id).
	if stream := parseFlux(cmd.Conv); stream != 0 {
		topic := strings.TrimSpace(cmd.Text)
		if topic == "" {
			emitErr("new", errors.New("nom du sujet manquant"))
			return
		}
		if len([]rune(topic)) > 60 {
			emitErr("new", errors.New("Zulip limite un sujet à 60 caractères"))
			return
		}
		p.mu.Lock()
		if p.streams[stream] == nil {
			p.mu.Unlock()
			emitErr("new", errors.New("vous n'êtes pas abonné à ce canal Zulip"))
			return
		}
		c := p.convTopic(stream, topic)
		c.ouvert = true
		delete(p.masques, c.id)
		p.mu.Unlock()
		p.emitConv(c.id, true)
		return
	}
	q := strings.TrimPrefix(strings.TrimSpace(firstOf(cmd.Conv, cmd.Number, cmd.Text, cmd.ID)), "z:")
	if q == "" {
		return
	}
	p.mu.Lock()
	if c := p.convs[q]; c != nil {
		c.ouvert = true
		p.mu.Unlock()
		p.emitConv(q, true)
		return
	}
	var ids []int
	if _, _, autres, ok := parseConv(q); ok && len(autres) > 0 {
		ids = autres
	} else {
		for _, part := range strings.Split(q, ",") {
			id := p.trouverPersonne(part)
			if id == 0 {
				ids = nil
				break
			}
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		p.mu.Unlock()
		p.search(q)
		return
	}
	c := p.convDirect(ids)
	c.ouvert = true
	p.mu.Unlock()
	p.emitConv(c.id, true)
}

// createGroup: a group DM is created by its first message: the bridge only
// opens the conversation (the name is ignored: Zulip has none).
func (p *Pont) createGroup(cmd Cmd) {
	p.mu.Lock()
	var ids []int
	for _, m := range cmd.Members {
		if id := p.trouverPersonne(m); id != 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) < 2 {
		p.mu.Unlock()
		emitErr("create_group", errors.New("il faut au moins deux personnes de cette organisation Zulip"))
		return
	}
	c := p.convDirect(ids)
	c.ouvert = true
	p.mu.Unlock()
	p.emitConv(c.id, true)
}

// ---- Search ----

// search: people of the organisation (the returned id is to pass to "new").
func (p *Pont) search(q string) {
	type item struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	items := []item{}
	defer func() { emit("search", map[string]any{"query": q, "items": items}) }()
	lq := plier(strings.TrimPrefix(strings.TrimSpace(q), "@"))
	if lq == "" {
		return
	}
	p.mu.Lock()
	for id, u := range p.users {
		if id == p.me {
			continue
		}
		if strings.Contains(plier(u.FullName), lq) || strings.Contains(strings.ToLower(u.Email), lq) {
			items = append(items, item{ID: strconv.Itoa(id), Name: u.FullName + " (" + u.Email + ")"})
		}
	}
	p.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	if len(items) > 30 {
		items = items[:30]
	}
}

// searchMessages: Zulip's own search (one request), otherwise memory.
func (p *Pont) searchMessages(text string, limit int) {
	items := []map[string]any{}
	defer func() {
		emit("search_messages", map[string]any{"query": text, "items": items})
	}()
	q := strings.TrimSpace(text)
	if q == "" {
		return
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var hits []Message
	if a, err := p.api(); err == nil {
		ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
		var r reponseMessages
		err = a.call(ctx, http.MethodGet, "/api/v1/messages", url.Values{
			"anchor": {"newest"}, "num_before": {strconv.Itoa(limit)}, "num_after": {"0"},
			"narrow":         {jsonParam([]map[string]any{{"operator": "search", "operand": q}})},
			"apply_markdown": {"false"}, "client_gravatar": {"true"},
		}, &r)
		annule()
		if err == nil {
			p.mu.Lock()
			for i := range r.Messages {
				zm := &r.Messages[i]
				if zm.Type == "stream" && p.streams[zm.StreamID] == nil {
					continue
				}
				c := p.convDe(zm)
				hits = append(hits, p.convertir(zm, c.id))
			}
			p.mu.Unlock()
		} else {
			log.Warn().Str("err", err.Error()).Msg("recherche")
		}
	}
	if hits == nil {
		lq := plier(q)
		p.mu.Lock()
		for _, l := range p.msgs {
			for _, m := range l {
				if m.System == "" && strings.Contains(plier(m.Text), lq) {
					hits = append(hits, m)
				}
			}
		}
		p.mu.Unlock()
	}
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
