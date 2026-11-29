package main

// The interface's commands: history, send, reactions, read, edit, search.
// Each is a user action; the bridge does none of them on its own.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Threads whose replies are read with a history page (the most recent ones).
const maxFilsParPage = 3

func (p *Pont) canalDe(conv string) *canal {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.canaux[conv]
}

// ---- History ----

// messages: one page of conversations.history (never marked as read: only
// « read » does that), plus the replies of the page's few most recent
// threads, shown inline as replies to their root. Offline: what we have
// in memory.
func (p *Pont) messages(cmd Cmd) {
	conv := cmd.Conv
	count := int(cmd.Count)
	if count <= 0 {
		count = 30
	}
	count = min(count, maxPage)
	older := cmd.Before != ""
	team, ch, ok := decouper(conv)
	if !ok || p.canalDe(conv) == nil {
		emit("messages", map[string]any{"conv": conv, "items": []Message{}, "older": older, "more": false})
		return
	}
	e, api, err := p.equipeDe(team)
	var page struct {
		Messages []slackMsg `json:"messages"`
		HasMore  bool       `json:"has_more"`
	}
	ctx, annule := context.WithTimeout(p.ctx, 90*time.Second)
	defer annule()
	if err == nil {
		v := url.Values{"channel": {ch}, "limit": {fmt.Sprint(count)}, "inclusive": {"false"}}
		if older {
			v.Set("latest", cmd.Before)
		}
		err = api.call(ctx, e, "conversations.history", v, &page)
		if err != nil {
			log.Warn().Str("err", erreurCourte(err)).Msg("historique")
		}
	}
	if err != nil {
		items, more := p.cachedPage(conv, cmd.Before, count)
		emit("messages", map[string]any{"conv": conv, "items": items, "older": older, "more": more})
		return
	}
	// The replies of the most recent threads of the page.
	var reponses []slackMsg
	fils := 0
	for i := range page.Messages {
		m := &page.Messages[i]
		if m.ReplyCount == 0 || m.ThreadTS != m.TS || fils >= maxFilsParPage {
			continue
		}
		fils++
		var r struct {
			Messages []slackMsg `json:"messages"`
		}
		if err := api.call(ctx, e, "conversations.replies", url.Values{"channel": {ch}, "ts": {m.TS}, "limit": {"50"}}, &r); err != nil {
			log.Info().Str("err", erreurCourte(err)).Msg("fil de discussion")
			continue
		}
		for _, x := range r.Messages {
			if x.TS != m.TS && x.Subtype != "thread_broadcast" {
				x.Channel = ch
				reponses = append(reponses, x)
			}
		}
	}
	tous := append(append([]slackMsg(nil), page.Messages...), reponses...)
	p.connaitre(ctx, team, uidsDe(tous), 30)
	items := p.appliquerPage(team, conv, tous, older)
	emit("messages", map[string]any{"conv": conv, "items": items, "older": older, "more": page.HasMore})
	go p.auteursDe(conv, items)
	if !older && len(items) > 0 {
		p.emitConv(conv, false)
	}
}

// appliquerPage: a page's messages, oldest to newest, kept in memory.
func (p *Pont) appliquerPage(team, conv string, sms []slackMsg, older bool) []Message {
	sort.SliceStable(sms, func(i, j int) bool { return compareTS(sms[i].TS, sms[j].TS) < 0 })
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.canaux[conv]
	moi := p.moiDans(team)
	items := []Message{}
	for i := range sms {
		m, ok := convertir(&sms[i], team, conv, moi, resolveurPont{p})
		if !ok {
			continue
		}
		p.citerDepuis(&m)
		p.remember(m)
		if old := p.recalled(conv, m.ID); old != nil {
			m = *old
		}
		items = append(items, m)
	}
	if !older && c != nil && len(items) > 0 {
		// The last channel message (a thread reply can be more recent).
		for i := len(items) - 1; i >= 0; i-- {
			if items[i].ReplyTo == "" {
				noteLast(c, items[i])
				break
			}
		}
	}
	return items
}

// cachedPage: a page taken from memory (offline).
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

// explainSend: Slack's common refusals, in plain words.
func explainSend(err error) error {
	switch codeSlack(err) {
	case "":
	case "ratelimited", "rate_limited":
		return errors.New("Slack limite les envois pour l'instant : réessayez plus tard")
	case "not_in_channel", "channel_not_found":
		return errors.New("Slack : vous n'êtes pas membre de ce canal")
	case "is_archived":
		return errors.New("Slack : ce canal est archivé")
	case "restricted_action", "restricted_action_read_only_channel", "restricted_action_thread_only_channel", "cant_post_in_channel":
		return errors.New("Slack : vous ne pouvez pas écrire dans ce canal")
	case "msg_too_long":
		return errors.New("Slack : message trop long")
	case "file_too_large", "too_large":
		return errors.New("Slack : fichier trop gros")
	case "invalid_name":
		return errors.New("Slack ne connaît pas cette réaction")
	case "too_many_reactions":
		return errors.New("Slack : trop de réactions sur ce message")
	case "cant_update_message", "edit_window_closed":
		return errors.New("Slack ne permet plus de modifier ce message")
	case "message_not_found":
		return errors.New("Slack : message introuvable")
	default:
		return fmt.Errorf("Slack : %s", codeSlack(err))
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("Slack ne répond pas (délai dépassé)")
	}
	return fmt.Errorf("Slack : %s", erreurCourte(err))
}

// echapper: what mrkdwn needs escaped in a sent text.
func echapper(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// filDe: the thread to answer in when replying to « cible »: its root if
// it is itself a thread reply, otherwise itself.
func (p *Pont) filDe(conv, cible string) string {
	if cible == "" {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if old := p.recalled(conv, cible); old != nil && old.ReplyTo != "" {
		return old.ReplyTo
	}
	return cible
}

func (p *Pont) send(cmd Cmd) {
	text := strings.TrimSpace(cmd.Text)
	if text == "" {
		return
	}
	tmp := firstOf(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	fail := func(err error) {
		log.Warn().Str("err", err.Error()).Msg("envoi")
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	team, ch, ok := decouper(cmd.Conv)
	if !ok || p.canalDe(cmd.Conv) == nil {
		fail(errors.New("conversation Slack inconnue"))
		return
	}
	if len([]rune(text)) > 40000 {
		fail(errors.New("Slack limite un message à 40 000 caractères"))
		return
	}
	e, api, err := p.equipeDe(team)
	if err != nil {
		fail(err)
		return
	}
	v := url.Values{"channel": {ch}, "text": {echapper(text)}}
	if fil := p.filDe(cmd.Conv, cmd.ReplyTo); fil != "" {
		v.Set("thread_ts", fil)
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	var r struct {
		TS      string   `json:"ts"`
		Message slackMsg `json:"message"`
	}
	if err := api.call(ctx, e, "chat.postMessage", v, &r); err != nil {
		fail(explainSend(err))
		return
	}
	sm := r.Message
	sm.Channel = ch
	if sm.TS == "" {
		sm.TS = r.TS
	}
	p.mu.Lock()
	m, ok := convertir(&sm, team, cmd.Conv, p.moiDans(team), resolveurPont{p})
	changed := false
	if ok {
		p.citerDepuis(&m)
		m.TmpID = tmp
		p.remember(m)
		if c := p.canaux[cmd.Conv]; c != nil {
			changed = noteLast(c, m)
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

// Files: Slack accepts up to 1 GB; Jasette stops at 100 MB.
const maxEnvoi = 100 << 20

// sendMedia: files.getUploadURLExternal, the bytes, then
// files.completeUploadExternal (the text goes with it as its comment). The
// message arrives through RTM, which carries the tmp_id (envois).
func (p *Pont) sendMedia(cmd Cmd) {
	tmp := firstOf(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	fail := func(err error) {
		log.Warn().Str("err", err.Error()).Msg("envoi de fichier")
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	team, ch, ok := decouper(cmd.Conv)
	if !ok || p.canalDe(cmd.Conv) == nil {
		fail(errors.New("conversation Slack inconnue"))
		return
	}
	st, err := os.Stat(cmd.Path)
	if err != nil {
		fail(errors.New("fichier introuvable"))
		return
	}
	if st.Size() > maxEnvoi {
		fail(errors.New("fichier trop gros pour Jasette (100 Mo au plus)"))
		return
	}
	data, err := os.ReadFile(cmd.Path)
	if err != nil {
		fail(err)
		return
	}
	nom := filepath.Base(cmd.Path)
	mime := firstOf(cmd.Mime, http.DetectContentType(data))
	if filepath.Ext(nom) == "" {
		nom += extension(mime, data)
	}
	e, api, err := p.equipeDe(team)
	if err != nil {
		fail(err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 10*time.Minute)
	defer annule()
	var u struct {
		UploadURL string `json:"upload_url"`
		FileID    string `json:"file_id"`
	}
	if err := api.call(ctx, e, "files.getUploadURLExternal", url.Values{"filename": {nom}, "length": {fmt.Sprint(len(data))}}, &u); err != nil {
		fail(explainSend(err))
		return
	}
	if err := api.televerser(ctx, u.UploadURL, nom, mime, data); err != nil {
		fail(err)
		return
	}
	p.mu.Lock()
	p.envois[u.FileID] = tmp
	p.mu.Unlock()
	fichiers, _ := json.Marshal([]map[string]string{{"id": u.FileID, "title": nom}})
	v := url.Values{"files": {string(fichiers)}, "channel_id": {ch}}
	if t := strings.TrimSpace(cmd.Text); t != "" {
		v.Set("initial_comment", echapper(t))
	}
	if fil := p.filDe(cmd.Conv, cmd.ReplyTo); fil != "" {
		v.Set("thread_ts", fil)
	}
	if err := api.call(ctx, e, "files.completeUploadExternal", v, nil); err != nil {
		p.mu.Lock()
		delete(p.envois, u.FileID)
		p.mu.Unlock()
		fail(explainSend(err))
		return
	}
	emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true})
}

// edit: chat.update of one of my messages (pont-irc/SALONS.md §7). Success:
// the message again, with « edited ».
func (p *Pont) edit(cmd Cmd) {
	id := firstOf(cmd.ID, cmd.Msg)
	fail := func(err error) {
		emit("error", map[string]any{"where": "edit", "text": err.Error(), "conv": cmd.Conv, "id": id})
	}
	team, ch, ok := decouper(cmd.Conv)
	text := strings.TrimSpace(cmd.Text)
	if !ok || id == "" || text == "" {
		fail(errors.New("message inconnu"))
		return
	}
	e, api, err := p.equipeDe(team)
	if err != nil {
		fail(err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	var r struct {
		Message slackMsg `json:"message"`
	}
	if err := api.call(ctx, e, "chat.update", url.Values{"channel": {ch}, "ts": {id}, "text": {echapper(text)}}, &r); err != nil {
		fail(explainSend(err))
		return
	}
	p.mu.Lock()
	old := p.recalled(cmd.Conv, id)
	if old == nil {
		p.mu.Unlock()
		return // RTM's message_changed will bring it
	}
	m := *old
	sm := r.Message
	sm.Channel, sm.TS = ch, id
	if nm, ok := convertir(&sm, team, cmd.Conv, p.moiDans(team), resolveurPont{p}); ok && sm.User != "" {
		nm.TmpID, nm.Reactions = old.TmpID, old.Reactions
		p.citerDepuis(&nm)
		m = nm
	} else {
		m.Text = rendre(echapper(text), team, resolveurPont{p})
		if m.ReplyText != "" {
			m.Text = quoteLine(m.ReplyText) + m.Text
		}
	}
	m.Edited = true
	p.remember(m)
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
}

// retirer: chat.delete of one of my messages (pont-irc/SALONS.md §7).
func (p *Pont) retirerMien(cmd Cmd) {
	id := firstOf(cmd.ID, cmd.Msg)
	fail := func(err error) {
		emit("error", map[string]any{"where": "retirer", "text": err.Error(), "conv": cmd.Conv, "id": id})
	}
	team, ch, ok := decouper(cmd.Conv)
	if !ok || id == "" {
		fail(errors.New("message inconnu"))
		return
	}
	e, api, err := p.equipeDe(team)
	if err != nil {
		fail(err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	if err := api.call(ctx, e, "chat.delete", url.Values{"channel": {ch}, "ts": {id}}, nil); err != nil {
		if codeSlack(err) == "cant_delete_message" {
			fail(errors.New("Slack ne permet pas de retirer ce message"))
			return
		}
		fail(explainSend(err))
		return
	}
	p.retirer(cmd.Conv, id)
}

// ---- Reactions ----

// react: one reaction at a time, like Jasette's other services: the new
// one replaces mine; empty, mine is removed.
func (p *Pont) react(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "react", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	team, ch, ok := decouper(cmd.Conv)
	if !ok || cmd.ID == "" || p.canalDe(cmd.Conv) == nil {
		fail(errors.New("message inconnu"))
		return
	}
	nom := ""
	if strings.TrimSpace(cmd.Emoji) != "" {
		if nom = nomEmoji(cmd.Emoji); nom == "" {
			fail(errors.New("Slack ne connaît pas cette réaction"))
			return
		}
	}
	e, api, err := p.equipeDe(team)
	if err != nil {
		fail(err)
		return
	}
	var miennes []string
	p.mu.Lock()
	moi := p.moiDans(team)
	if old := p.recalled(cmd.Conv, cmd.ID); old != nil {
		for _, r := range old.Reactions {
			if r.FromMe || (r.Actor != "" && r.Actor == moi) {
				if n := nomEmoji(r.Emoji); n != "" && n != nom {
					miennes = append(miennes, n)
				}
			}
		}
	}
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	for _, n := range miennes {
		if err := api.call(ctx, e, "reactions.remove", url.Values{"channel": {ch}, "timestamp": {cmd.ID}, "name": {n}}, nil); err != nil && codeSlack(err) != "no_reaction" {
			log.Info().Str("err", erreurCourte(err)).Msg("retrait de réaction")
		}
	}
	if nom == "" {
		return
	}
	if err := api.call(ctx, e, "reactions.add", url.Values{"channel": {ch}, "timestamp": {cmd.ID}, "name": {nom}}, nil); err != nil && codeSlack(err) != "already_reacted" {
		fail(explainSend(err))
	}
	// RTM sends reaction_added back: the interface updates from that.
}

// ---- Read ----

// markRead: conversations.mark on the last message. The only command that
// marks read, on a user action, and only if something is unread.
func (p *Pont) markRead(cmd Cmd) {
	team, ch, ok := decouper(cmd.Conv)
	if !ok {
		return
	}
	p.mu.Lock()
	c := p.canaux[cmd.Conv]
	if c == nil || c.LastTS == "" || (!c.unread() && c.Mentions == 0) {
		p.mu.Unlock()
		return
	}
	last := c.LastTS
	c.LastRead = last
	c.Mentions = 0
	p.mu.Unlock()
	p.emitConv(cmd.Conv, false)
	e, api, err := p.equipeDe(team)
	if err != nil {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	if err := api.call(ctx, e, "conversations.mark", url.Values{"channel": {ch}, "ts": {last}}, nil); err != nil {
		log.Warn().Str("err", erreurCourte(err)).Msg("lu")
	}
}

// ---- Search ----

// search: among known conversations (people and channels); nothing is asked
// of Slack. The results open the existing conversation.
func (p *Pont) search(q string) {
	type item struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	items := []item{}
	defer func() { emit("search", map[string]any{"query": q, "items": items}) }()
	lq := plier(strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(q), "@"), "#"))
	if lq == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.canaux {
		n := p.nomConv(c)
		if strings.Contains(plier(n), lq) {
			items = append(items, item{ID: c.conv(), Name: n})
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	if len(items) > 30 {
		items = items[:30]
	}
}

// newChat: a « search » result (a known conversation's id) opens. Jasette
// does not start new Slack conversations.
func (p *Pont) newChat(cmd Cmd) {
	q := strings.TrimPrefix(strings.TrimSpace(firstOf(cmd.Number, cmd.ID, cmd.Conv, cmd.Text)), "k:")
	p.mu.Lock()
	c := p.canaux[q]
	var item Conversation
	if c != nil {
		item = p.convOut(c)
	}
	p.mu.Unlock()
	if c == nil {
		emitErr("new", errors.New("Slack : commencez la conversation dans Slack, elle apparaîtra ici"))
		return
	}
	emit("conversation", map[string]any{"item": item, "open": true})
}

// searchMessages: the in-memory messages whose text contains « text ».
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

// plier: lowercase, without accents (like the UI's `plier`).
func plier(s string) string {
	r := strings.NewReplacer("à", "a", "â", "a", "ä", "a", "á", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
		"î", "i", "ï", "i", "ô", "o", "ö", "o", "ù", "u", "û", "u", "ü", "u", "ç", "c", "œ", "oe", "æ", "ae")
	return r.Replace(strings.ToLower(s))
}
