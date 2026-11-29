package main

// The interface's commands, the received messages and the cache.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const texteSnap = "👻 Snap — ouvrez Snapchat pour le voir / Snap — open Snapchat to see it"

const texteMedia = "📷 Média Snapchat — ouvrez Snapchat pour le voir / Snapchat media — open Snapchat to see it"

// ---- Cache ----

func (p *Pont) chargerCache() {
	var cf cacheFile
	if readJSON(p.path("cache.json"), &cf) != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for id, c := range cf.Convs {
		if c != nil && id != "" {
			p.convs[id] = c
			p.backfill[id] = true
		}
	}
	for id, l := range cf.Msgs {
		p.msgs[id] = l
		for _, m := range l {
			p.vus.add(id, m.ID)
		}
	}
}

func (p *Pont) sauverCache() {
	p.mu.Lock()
	cf := cacheFile{Convs: map[string]*conv{}, Msgs: map[string][]Message{}}
	for id, c := range p.convs {
		cc := *c
		cf.Convs[id] = &cc
		l := p.msgs[id]
		if len(l) > backfillMsgs {
			l = l[len(l)-backfillMsgs:]
		}
		cf.Msgs[id] = append([]Message(nil), l...)
	}
	p.sale = false
	p.mu.Unlock()
	if err := writeJSON(p.path("cache.json"), cf); err != nil {
		logf("cache : %v", err)
	}
}

// ---- The list ----

// rafraichirListe: the conversation list from Snap (20 most recent), at most
// every refreshListe. backfill: the first time after a login.
func (p *Pont) rafraichirListe(backfill bool) { p.lireListe(backfill, false) }

// lireListe: force skips the 15-minute limit (names of new conversations,
// already limited by nommerPlusTard).
func (p *Pont) lireListe(backfill, force bool) {
	p.mu.Lock()
	if !backfill && !force && time.Since(p.derListe) < refreshListe {
		p.mu.Unlock()
		return
	}
	p.derListe = time.Now()
	p.mu.Unlock()
	res, err := p.appel("conversations", "conversations", map[string]any{"limit": backfillConvs})
	if err != nil {
		logf("liste : %v", err)
		return
	}
	var r struct {
		Items []helperConvItem `json:"items"`
	}
	if json.Unmarshal(res, &r) != nil {
		return
	}
	var renommees []string
	p.mu.Lock()
	for i, it := range r.Items {
		if it.ID == "" || i >= backfillConvs {
			continue
		}
		c := p.convs[it.ID]
		if c == nil {
			c = &conv{ID: it.ID}
			p.convs[it.ID] = c
		}
		c.Group = it.Group
		if it.Name != "" {
			if c.Name != it.Name {
				renommees = append(renommees, it.ID)
			}
			c.Name = it.Name
		}
		c.Members = c.Members[:0]
		for _, m := range it.Members {
			c.Members = append(c.Members, firstOf(m.Name, m.ID))
		}
		if !it.Group && len(it.Members) == 1 && it.Members[0].ID != "" {
			p.dmDe[it.Members[0].ID] = it.ID
		}
		if backfill {
			p.backfill[it.ID] = true
		}
	}
	if backfill && p.sf != nil {
		p.sf.BackfillFait = true
		_ = writeJSON(p.path("session.json"), p.sf)
	}
	p.sale = true
	p.mu.Unlock()
	p.sauverCache()
	p.emitListe(100)
	// Clients that only patch single conversations get the new names too.
	if !backfill {
		for _, id := range renommees {
			p.emitConv(id)
		}
	}
	// Friend requests ride the same paced refresh (Snap's SyncFriends).
	if !backfill && !force {
		p.lireAmis(true)
	}
}

func firstOf(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

func (p *Pont) emitListe(count int) {
	if count <= 0 {
		count = 100
	}
	p.mu.Lock()
	l := make([]*conv, 0, len(p.convs))
	for _, c := range p.convs {
		l = append(l, c)
	}
	sort.Slice(l, func(i, j int) bool {
		if l[i].Time != l[j].Time {
			return l[i].Time > l[j].Time
		}
		return l[i].ID < l[j].ID
	})
	if len(l) > count {
		l = l[:count]
	}
	items := make([]Conversation, 0, len(l)+len(p.demandes))
	for _, c := range l {
		items = append(items, c.out())
	}
	for _, d := range p.demandes {
		items = append(items, d.out())
	}
	p.mu.Unlock()
	emit("conversations", map[string]any{"items": items})
}

func (p *Pont) listConversations(cmd Cmd) {
	if cmd.Folder == "archive" {
		emit("conversations", map[string]any{"items": []Conversation{}, "folder": "archive"})
		return
	}
	p.emitListe(int(cmd.Count))
	p.mu.Lock()
	pret := p.pret
	p.mu.Unlock()
	if pret && !cmd.Auto {
		p.rafraichirListe(false)
	}
}

func (p *Pont) emitConv(id string) {
	p.mu.Lock()
	c := p.convs[id]
	var item Conversation
	if c != nil {
		item = c.out()
	}
	p.mu.Unlock()
	if c != nil {
		emit("conversation", map[string]any{"item": item})
	}
}

// ---- Received messages ----

// recu: a message from the helper (history at start-up, or live).
func (p *Pont) recu(gen int, hm helperMsg) {
	if hm.Conv == "" || hm.ID == "" || hm.Kind == "status" {
		return
	}
	p.mu.Lock()
	if p.gen != gen {
		p.mu.Unlock()
		return
	}
	// History (older than this session): only for the backfill conversations,
	// and only their 30 most recent messages.
	historique := p.debut.IsZero() || (hm.Time > 0 && hm.Time < p.debut.Add(-time.Minute).UnixMilli())
	if historique && !p.backfill[hm.Conv] && len(p.backfill) >= backfillConvs {
		p.mu.Unlock()
		return
	}
	// A full backfill: an older history message is not shown (no crawl back).
	if l := p.msgs[hm.Conv]; historique && len(l) >= backfillMsgs && hm.Time < l[0].Time {
		p.mu.Unlock()
		return
	}
	if !p.vus.add(hm.Conv, hm.ID) {
		p.mu.Unlock()
		return
	}
	m := Message{
		ID: hm.ID, Conv: hm.Conv, FromMe: hm.FromMe, Sender: hm.SenderName, SenderID: hm.Sender,
		Time: hm.Time, Status: "sent", Kind: "snapchat", Text: hm.Text,
	}
	if m.Time <= 0 {
		m.Time = time.Now().UnixMilli()
	}
	switch {
	case hm.Kind == "media" && len(hm.Media) > 0:
		// Photos/videos: downloaded only when the client asks (download).
		m.Text = ""
		for i, md := range hm.Media {
			if i >= maxPieces || md.Ref == "" || len(md.Ref) > 16384 {
				break
			}
			mime := md.Mime
			if mime == "" {
				mime = "image/jpeg"
			}
			m.Attachments = append(m.Attachments, Attachment{
				MediaID: fmt.Sprintf("%s#%d", m.ID, i), Key: []byte(md.Ref), Mime: mime,
				Name: fmt.Sprintf("snapchat-%d%s", i+1, map[bool]string{true: ".mp4", false: ".jpg"}[md.Kind == "video"]),
			})
		}
	case hm.Kind == "snap":
		m.Text = texteSnap
	case hm.Kind == "media" || (hm.Kind == "other" && hm.Text == ""):
		m.Text = texteMedia
	}
	if m.FromMe {
		m.Sender = ""
		// The echo of a message sent from Jasette: give back its tmp_id.
		l := p.envois[m.Conv]
		for i, e := range l {
			if e.texte == hm.Text && time.Since(e.quand) < sendEchoTimeout {
				m.TmpID = e.tmp
				p.envois[m.Conv] = append(l[:i:i], l[i+1:]...)
				break
			}
		}
	}
	if historique {
		// History comes in a burst, in any order: held back, then only the 30
		// most recent per conversation reach the client (attendre → vider).
		p.attente[m.Conv] = append(p.attente[m.Conv], m)
		if p.minuteur == nil {
			p.minuteur = time.AfterFunc(pauseHistorique, func() { p.vider(gen) })
		} else {
			p.minuteur.Reset(pauseHistorique)
		}
		p.mu.Unlock()
		return
	}
	// A DM: the sender is the other member (Snap's decrypted records carry
	// no sender id).
	if c := p.convs[m.Conv]; !m.FromMe && m.Sender == "" && c != nil && !c.Group && len(c.Members) == 1 {
		m.Sender = c.Members[0]
	}
	p.integrer(m, false)
	sansNom := p.convs[m.Conv] == nil || p.convs[m.Conv].Name == ""
	if sansNom {
		p.nommerPlusTard(m.Conv)
	}
	p.mu.Unlock()
	// The conversation first, so clients do not create it from the message.
	p.emitConv(m.Conv)
	emit("message", map[string]any{"item": m})
}

// nommerPlusTard: a conversation without a name (new, or a non-friend):
// reread the list (names through the helper's getUsers) after pauseNom, at
// most once per nomMin per conversation (p.mu held).
func (p *Pont) nommerPlusTard(id string) {
	if time.Since(p.derNom[id]) < nomMin {
		return
	}
	p.derNom[id] = time.Now()
	if p.nomTimer != nil {
		return // already planned: one reading for all
	}
	gen := p.gen
	p.nomTimer = time.AfterFunc(pauseNom, func() {
		p.mu.Lock()
		p.nomTimer = nil
		same := p.gen == gen && p.pret
		p.mu.Unlock()
		if same {
			p.lireListe(false, true)
		}
	})
}

// integrer: stores a message and updates its conversation (p.mu held).
// true if the conversation is new.
func (p *Pont) integrer(m Message, historique bool) bool {
	c := p.convs[m.Conv]
	nouvelle := c == nil
	if nouvelle {
		c = &conv{ID: m.Conv}
		p.convs[m.Conv] = c
		if len(p.backfill) < backfillConvs {
			p.backfill[m.Conv] = true
		}
	}
	l := append(p.msgs[m.Conv], m)
	sort.SliceStable(l, func(i, j int) bool { return l[i].Time < l[j].Time })
	if len(l) > keepMsgs {
		l = l[len(l)-keepMsgs:]
	}
	p.msgs[m.Conv] = l
	if m.Time >= c.Time {
		c.Time = m.Time
		c.Preview = previewOf(m)
		c.FromMe = m.FromMe
		if !m.FromMe {
			c.LastIn = m.ID
			c.Unread = !historique
		} else {
			c.Unread = false
		}
	}
	p.sale = true
	return nouvelle
}

// vider: the held-back history, once the burst is over: per conversation,
// only what is among its 30 most recent known messages.
func (p *Pont) vider(gen int) {
	p.mu.Lock()
	p.minuteur = nil
	attente := p.attente
	p.attente = map[string][]Message{}
	if p.gen != gen {
		p.mu.Unlock()
		return
	}
	// Which conversations get history: the backfill ones, then the most
	// recent others, up to 20 in all.
	ids := make([]string, 0, len(attente))
	recent := map[string]int64{}
	for id, l := range attente {
		ids = append(ids, id)
		for _, m := range l {
			recent[id] = max(recent[id], m.Time)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		bi, bj := p.backfill[ids[i]], p.backfill[ids[j]]
		if bi != bj {
			return bi
		}
		if recent[ids[i]] != recent[ids[j]] {
			return recent[ids[i]] > recent[ids[j]]
		}
		return ids[i] < ids[j]
	})
	var sortants []Message
	var convs []string
	for _, id := range ids {
		if !p.backfill[id] {
			if len(p.backfill) >= backfillConvs {
				continue
			}
			p.backfill[id] = true
		}
		l := attente[id]
		connus := p.msgs[id]
		tous := append(append([]Message(nil), connus...), l...)
		sort.SliceStable(tous, func(i, j int) bool { return tous[i].Time < tous[j].Time })
		if len(tous) > backfillMsgs {
			tous = tous[len(tous)-backfillMsgs:]
		}
		garde := map[string]bool{}
		for _, m := range tous {
			garde[m.ID] = true
		}
		sort.SliceStable(l, func(i, j int) bool { return l[i].Time < l[j].Time })
		pris := false
		for _, m := range l {
			if garde[m.ID] {
				p.integrer(m, true)
				sortants = append(sortants, m)
				pris = true
			}
		}
		if pris {
			convs = append(convs, id)
		}
	}
	p.mu.Unlock()
	for _, m := range sortants {
		emit("message", map[string]any{"item": m})
	}
	sort.Strings(convs)
	for _, id := range convs {
		p.emitConv(id)
	}
	if len(sortants) > 0 {
		p.sauverCache()
	}
}

func previewOf(m Message) string {
	t := strings.TrimSpace(strings.ReplaceAll(m.Text, "\n", " "))
	if t == "" && len(m.Attachments) > 0 {
		// Photos/videos without text: the clients' preview words (src/resume.rs).
		videos := 0
		for _, a := range m.Attachments {
			if strings.HasPrefix(a.Mime, "video/") || strings.HasSuffix(a.Name, ".mp4") {
				videos++
			}
		}
		n := len(m.Attachments)
		switch {
		case videos == n && n == 1:
			return "🎬 Vidéo"
		case videos == n:
			return fmt.Sprintf("🎬 %d vidéos", n)
		case videos == 0 && n == 1:
			return "📷 Photo"
		case videos == 0:
			return fmt.Sprintf("📷 %d photos", n)
		default:
			return fmt.Sprintf("📎 %d fichiers", n)
		}
	}
	if r := []rune(t); len(r) > 120 {
		t = string(r[:120]) + "…"
	}
	return t
}

// messages: from the cache only (never a history request to Snap).
func (p *Pont) messages(cmd Cmd) {
	count := int(cmd.Count)
	if count <= 0 {
		count = int(cmd.Limit)
	}
	if count <= 0 || count > backfillMsgs*2 {
		count = backfillMsgs
	}
	older := cmd.Before != "" || cmd.BeforeT > 0
	p.mu.Lock()
	l := p.msgs[cmd.Conv]
	end := len(l)
	if cmd.Before != "" {
		for i, m := range l {
			if m.ID == cmd.Before {
				end = i
				break
			}
		}
	} else if cmd.BeforeT > 0 {
		end = sort.Search(len(l), func(i int) bool { return l[i].Time >= cmd.BeforeT })
	}
	start := max(0, end-count)
	items := append([]Message{}, l[start:end]...)
	p.mu.Unlock()
	// "more": false — older messages are only in the Snapchat app (no crawl).
	emit("messages", map[string]any{"conv": cmd.Conv, "items": items, "older": older, "more": false})
}

// ---- Sending ----

func (p *Pont) knownConv(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.convs[id] != nil
}

func (p *Pont) send(cmd Cmd) {
	tmp := firstOf(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	text := strings.TrimSpace(cmd.Text)
	fail := func(err error) {
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	if cmd.Auto {
		fail(errors.New("Snapchat : envoi automatique refusé / automatic send refused"))
		return
	}
	if text == "" {
		fail(errors.New("message vide / empty message"))
		return
	}
	if utf8.RuneCountInString(text) > maxTexte {
		fail(fmt.Errorf("Snapchat : %d caractères au plus / at most %d characters", maxTexte, maxTexte))
		return
	}
	if !p.knownConv(cmd.Conv) {
		fail(errors.New("conversation Snapchat inconnue / unknown Snapchat conversation"))
		return
	}
	p.mu.Lock()
	p.envois[cmd.Conv] = append(p.envois[cmd.Conv], envoi{tmp: tmp, texte: text, quand: time.Now()})
	p.mu.Unlock()
	res, err := p.appel("send", "send_text", map[string]any{"conv": cmd.Conv, "text": text})
	if err != nil {
		fail(err)
		return
	}
	var r struct {
		MessageID string `json:"message_id"`
	}
	_ = json.Unmarshal(res, &r)
	emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true, "id": r.MessageID})
}

func (p *Pont) sendMedia(cmd Cmd) {
	tmp := firstOf(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	fail := func(err error) {
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	if cmd.Auto {
		fail(errors.New("Snapchat : envoi automatique refusé / automatic send refused"))
		return
	}
	mime := strings.ToLower(cmd.Mime)
	if mime == "" {
		switch strings.ToLower(filepath.Ext(cmd.Path)) {
		case ".jpg", ".jpeg":
			mime = "image/jpeg"
		case ".png":
			mime = "image/png"
		case ".webp":
			mime = "image/webp"
		}
	}
	if mime != "image/jpeg" && mime != "image/png" && mime != "image/webp" {
		fail(errors.New("Snapchat (expérimental) : photos JPEG, PNG ou WebP seulement / JPEG, PNG or WebP photos only"))
		return
	}
	if st, err := os.Stat(cmd.Path); err != nil || st.IsDir() {
		fail(errors.New("fichier illisible / unreadable file"))
		return
	}
	if !p.knownConv(cmd.Conv) {
		fail(errors.New("conversation Snapchat inconnue / unknown Snapchat conversation"))
		return
	}
	fields := map[string]any{"conv": cmd.Conv, "path": cmd.Path, "mime": mime}
	if t := strings.TrimSpace(cmd.Text); t != "" {
		fields["caption"] = t
	}
	if _, err := p.appel("send", "send_image", fields); err != nil {
		fail(err)
		return
	}
	emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true})
}

// markRead: only on the user's explicit gesture (never "auto"), only if unread.
func (p *Pont) markRead(cmd Cmd) {
	if cmd.Auto {
		return
	}
	p.mu.Lock()
	c := p.convs[cmd.Conv]
	if c == nil || !c.Unread || c.LastIn == "" {
		p.mu.Unlock()
		return
	}
	msg := c.LastIn
	c.Unread = false
	p.sale = true
	p.mu.Unlock()
	p.emitConv(cmd.Conv)
	if !idServeur(msg) {
		// A local id (content hash, no server id seen): nothing Snap can
		// mark; read here only.
		return
	}
	if _, err := p.appel("read", "read", map[string]any{"conv": cmd.Conv, "msg": msg}); err != nil {
		logf("lu : %v", err)
	}
}

// idServeur: Snap's message ids are unsigned 64-bit decimal numbers.
func idServeur(id string) bool {
	if id == "" || len(id) > 20 {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// typing: only when the user types (on:true, not auto), at most every 5 s.
func (p *Pont) typing(cmd Cmd) {
	if cmd.Auto || !cmd.On || cmd.Conv == "" {
		return
	}
	p.mu.Lock()
	if p.convs[cmd.Conv] == nil || time.Since(p.derTyp[cmd.Conv]) < typingMin {
		p.mu.Unlock()
		return
	}
	p.derTyp[cmd.Conv] = time.Now()
	p.mu.Unlock()
	if _, err := p.appel("typing", "typing", map[string]any{"conv": cmd.Conv, "ms": 3000}); err != nil {
		logf("écrit… : %v", err)
	}
}

// ---- Local search and « new » ----

func (p *Pont) search(query string) {
	q := strings.ToLower(query)
	p.mu.Lock()
	var items []Conversation
	for _, c := range p.convs {
		if q == "" || strings.Contains(strings.ToLower(c.Name), q) || strings.Contains(strings.ToLower(strings.Join(c.Members, " ")), q) {
			items = append(items, c.out())
		}
	}
	items = append(items, p.amisTrouves(q)...)
	p.mu.Unlock()
	// The query as the client typed it (it compares it to its own).
	emit("search", map[string]any{"query": query, "items": nonNilConvs(items)})
}

func nonNilConvs(l []Conversation) []Conversation {
	if l == nil {
		return []Conversation{}
	}
	return l
}

func (p *Pont) searchMessages(q string, limit int) {
	q = strings.ToLower(strings.TrimSpace(q))
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	p.mu.Lock()
	var items []Message
	if q != "" {
		for _, l := range p.msgs {
			for _, m := range l {
				if strings.Contains(strings.ToLower(m.Text), q) {
					items = append(items, m)
				}
			}
		}
	}
	p.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].Time > items[j].Time })
	if len(items) > limit {
		items = items[:limit]
	}
	if items == nil {
		items = []Message{}
	}
	emit("search_messages", map[string]any{"query": q, "items": items})
}

func (p *Pont) newChat(cmd Cmd) {
	id := strings.TrimPrefix(firstOf(cmd.Number, cmd.Conv, cmd.ID), "p:")
	p.mu.Lock()
	c := p.convs[id]
	var item Conversation
	if c != nil {
		item = c.out()
	}
	d := p.demandes[strings.TrimPrefix(id, prefixeDemande)]
	if c == nil && d != nil && strings.HasPrefix(id, prefixeDemande) {
		item = d.out()
	}
	_, estAmi := p.amis[id]
	p.mu.Unlock()
	switch {
	case c != nil || (d != nil && strings.HasPrefix(id, prefixeDemande)):
		emit("conversation", map[string]any{"item": item, "open": true})
	case estAmi:
		// A friend found by `search`: their 1:1 conversation (amis.go).
		p.ouvrirDM("new", id)
	default:
		emitErr("new", errors.New("Snapchat : choisissez un ami de votre liste / pick one of your Snapchat friends"))
	}
}
