package main

// The interface's commands: history, send, reactions, edit, removal, read,
// message requests, search. Each is a user action; the bridge does none of
// them on its own.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	errLectureSeule = errors.New("Threads : mode lecture seule (JASETTE_THREADS_LECTURE_SEULE), rien n'est envoyé")
	errInconnue     = errors.New("conversation Threads inconnue")
)

func (p *Pont) knownConv(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.convs[id] != nil
}

// ---- History ----

// messages: one page of history (20 messages, never marked as read: only
// « read » does that). One page per request. When offline: what we have in
// memory.
func (p *Pont) messages(cmd Cmd) {
	id := cmd.Conv
	older := cmd.Before != "" || cmd.BeforeT > 0
	if !p.knownConv(id) {
		emit("messages", map[string]any{"conv": id, "items": []Message{}, "older": older, "more": false})
		return
	}
	items, more, err := p.pageHistorique(id, older)
	if err != nil {
		items, more = p.cachedPage(id, cmd.Before, int(cmd.Count))
	}
	emit("messages", map[string]any{"conv": id, "items": items, "older": older, "more": more})
	go p.auteursDe(id, items)
	if !older && len(items) > 0 {
		p.emitConv(id)
	}
}

func (p *Pont) pageHistorique(id string, older bool) ([]Message, bool, error) {
	cli, gen, err := p.client()
	if err != nil {
		return nil, false, err
	}
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	defer annule()
	p.mu.Lock()
	noeud, curseur := p.convs[id].noeudDe(), p.prev[id]
	p.mu.Unlock()
	var page *thMessages
	var f *thFil
	if older {
		if curseur == "" {
			// Nothing older known by Threads (or no page read yet).
			return nil, false, errors.New("pas de page plus ancienne")
		}
		page, err = cli.messagesAvant(ctx, noeud, curseur)
	} else if f, err = cli.messages(ctx, id); err == nil {
		page = f.Messages
	}
	if err != nil {
		p.noter(gen, "historique", err)
		return nil, false, err
	}
	items, more := p.appliquerPage(id, f, page, older)
	return items, more, nil
}

func (c *conv) noeudDe() string {
	if c == nil {
		return ""
	}
	return firstOf(c.Noeud, "SlideThread:"+c.ID)
}

// appliquerPage: a page's messages, oldest to newest, kept in memory.
func (p *Pont) appliquerPage(id string, f *thFil, page *thMessages, older bool) ([]Message, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	items := []Message{}
	c := p.convs[id]
	if c == nil {
		return items, false
	}
	if f != nil && f.ID != "" {
		c.Noeud = string(f.ID)
	}
	more := page.Page.Suite && page.Page.Fin != ""
	p.prev[id] = ""
	if more {
		p.prev[id] = page.Page.Fin
	}
	for _, e := range page.Edges {
		if e.Node == nil || (e.Node.Micg != nil && e.Node.Micg.Contenu != nil && e.Node.Micg.Contenu.Cache) {
			continue
		}
		if m := convertir(e.Node, id, p.moi, p.nomDe(c)); m.ID != "" {
			items = append(items, p.remember(m))
		}
	}
	slices.SortStableFunc(items, func(a, b Message) int { return int(a.Time - b.Time) })
	if !older && len(items) > 0 {
		p.noteLast(c, items[len(items)-1])
	}
	return items, more
}

// cachedPage: a page taken from memory (offline).
func (p *Pont) cachedPage(id, before string, count int) ([]Message, bool) {
	if count <= 0 || count > maxPage {
		count = maxPage
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.msgs[id]
	end := len(l)
	if before != "" {
		if i := slices.IndexFunc(l, func(m Message) bool { return m.ID == before }); i >= 0 {
			end = i
		}
	}
	start := max(0, end-count)
	return append([]Message{}, l[start:end]...), start > 0
}

// ---- Sending ----

func (p *Pont) send(cmd Cmd) {
	text := strings.TrimSpace(cmd.Text)
	if text == "" {
		return
	}
	tmp := firstOf(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	fail := func(err error) {
		log.Warn().Str("err", erreurCourte(err)).Msg("envoi")
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	if p.lectureSeule {
		fail(errLectureSeule)
		return
	}
	if !p.knownConv(cmd.Conv) {
		fail(errInconnue)
		return
	}
	if utf8.RuneCountInString(text) > maxTexte {
		fail(errors.New("Threads limite un message à 1 000 caractères"))
		return
	}
	cli, gen, err := p.client()
	if err != nil {
		fail(err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	numero := numeroEnvoi()
	p.mu.Lock()
	p.envois[cmd.Conv] = append(p.envois[cmd.Conv], envoi{tmp: tmp, numero: numero, quand: time.Now()})
	cite := ""
	if o := p.trouver(cmd.Conv, cmd.ReplyTo); o != nil && o.Kind != "admin" {
		cite = citeDe(o)
	} else {
		cmd.ReplyTo = ""
	}
	p.mu.Unlock()
	n, err := cli.envoyer(ctx, cmd.Conv, text, cmd.ReplyTo, numero)
	if err != nil {
		if finDeSession(err) {
			p.sessionPerdue(gen, err)
		}
		fail(expliquer(err))
		return
	}
	emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true})
	p.mu.Lock()
	c := p.convs[cmd.Conv]
	if c == nil {
		p.mu.Unlock()
		return
	}
	m := convertir(n, cmd.Conv, p.moi, p.nomDe(c))
	if m.ID == "" {
		p.mu.Unlock() // no id in the response: the live feed will bring it
		return
	}
	// The response may be partial: what we know of our own message wins.
	m.FromMe, m.Sender, m.SenderID, m.Status, m.Kind = true, "", "", "OUTGOING_DELIVERED", "threads"
	m.corps, m.Text, m.TmpID = text, text, tmp
	m.ReplyTo, m.ReplyText = cmd.ReplyTo, cite
	citer(&m)
	if m.Time == 0 {
		m.Time = time.Now().UnixMilli()
	}
	p.echo(cmd.Conv, numero) // the live feed won't attach it anymore
	m = p.remember(m)
	p.noteLast(c, m)
	c.Unread = false
	if c.request() {
		c.Acceptee = true // answering a request accepts it
	}
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
	p.emitConv(cmd.Conv)
}

// sendMedia: refused: how Threads uploads a private attachment is not known.
func (p *Pont) sendMedia(cmd Cmd) {
	emitErr("send", errors.New("Threads : l'envoi de photos et de fichiers n'est pas encore pris en charge, envoyez-les depuis Threads"))
	emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": cmd.TmpID, "ok": false})
}

// ---- On a message ----

// agir: an action on a known message, on the user's request; on success the
// change shows right away (the live feed will confirm).
func (p *Pont) agir(ou string, cmd Cmd, mien bool, faire func(context.Context, *client, Message) error, apres func(Message) Message) {
	fail := func(err error) {
		emit("error", map[string]any{"where": ou, "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	if p.lectureSeule {
		fail(errLectureSeule)
		return
	}
	cli, gen, err := p.client()
	if err != nil {
		fail(err)
		return
	}
	p.mu.Lock()
	var m Message
	connu := p.trouver(cmd.Conv, cmd.ID)
	if connu != nil {
		m = *connu
	}
	p.mu.Unlock()
	if connu == nil || m.Kind == "admin" {
		fail(errors.New("message inconnu"))
		return
	}
	if mien && !m.FromMe {
		fail(errors.New("Threads : seuls vos propres messages se modifient ou se retirent"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	defer annule()
	if err := faire(ctx, cli, m); err != nil {
		if finDeSession(err) {
			p.sessionPerdue(gen, err)
		}
		fail(expliquer(err))
		return
	}
	p.changerMessage(cmd.Conv, cmd.ID, func(_ *conv, m Message) Message { return apres(m) })
}

// react: like Jasette's other services, one reaction at a time: the new one
// replaces mine; empty, mine is removed.
func (p *Pont) react(cmd Cmd) {
	emoji := emojiEntier(strings.TrimSpace(cmd.Emoji))
	p.agir("react", cmd, false, func(ctx context.Context, cli *client, m Message) error {
		deja := false
		for _, r := range m.Reactions {
			if !r.FromMe {
				continue
			}
			if r.Emoji == emoji {
				deja = true
			} else if err := cli.oterReaction(ctx, m.ID, r.Emoji); err != nil {
				return err
			}
		}
		if emoji == "" || deja {
			return nil
		}
		return cli.reagir(ctx, m.ID, emoji)
	}, func(m Message) Message {
		m.Reactions = poserReaction(m.Reactions, Reaction{FromMe: true}, false)
		m.Reactions = poserReaction(m.Reactions, Reaction{FromMe: true, Emoji: emoji}, true)
		return m
	})
}

func (p *Pont) edit(cmd Cmd) {
	texte := strings.TrimSpace(cmd.Text)
	if n := utf8.RuneCountInString(texte); n == 0 || n > maxTexte {
		emit("error", map[string]any{"where": "edit", "text": "Threads : un message a de 1 à 1 000 caractères", "conv": cmd.Conv, "id": cmd.ID})
		return
	}
	p.agir("edit", cmd, true, func(ctx context.Context, cli *client, m Message) error {
		return cli.modifier(ctx, m.ID, texte)
	}, func(m Message) Message { return modifie(m, texte) })
}

// retirerMien: unsend one of my messages, for everyone.
func (p *Pont) retirerMien(cmd Cmd) {
	p.agir("retirer", cmd, true, func(ctx context.Context, cli *client, m Message) error {
		return cli.retirer(ctx, m.ID)
	}, retire)
}

// ---- Read ----

// markRead: the conversation marked read at Threads. The only command that
// marks read, on a user action, and only if it is unread.
func (p *Pont) markRead(cmd Cmd) {
	p.mu.Lock()
	c := p.convs[cmd.Conv]
	if c == nil || !c.Unread {
		p.mu.Unlock()
		return
	}
	if p.lectureSeule {
		p.mu.Unlock()
		log.Info().Msg("lu : ignoré (mode lecture seule)")
		return
	}
	c.Unread = false
	t := c.Time
	p.sale = true
	p.mu.Unlock()
	p.emitConv(cmd.Conv)
	cli, gen, err := p.client()
	if err != nil {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	if err := cli.marquerLu(ctx, cmd.Conv, t); err != nil {
		p.noter(gen, "lu", err)
	}
}

// ---- Message requests ----

// acceptRequest: « Accepter »: the conversation moves to Jasette's inbox.
// Threads itself only hears of it with the first reply.
func (p *Pont) acceptRequest(cmd Cmd) {
	if !p.knownConv(cmd.Conv) {
		emitErr("accept", errInconnue)
		return
	}
	p.changerConv(cmd.Conv, func(c *conv) { c.Acceptee = true })
}

// ignoreRequest: « Ignorer »: hidden in Jasette (nothing is told to Threads
// or the sender); a new message brings it back.
func (p *Pont) ignoreRequest(cmd Cmd) {
	if !p.knownConv(cmd.Conv) {
		emitErr("ignore", errInconnue)
		return
	}
	p.changerConv(cmd.Conv, func(c *conv) { c.Ignoree = true })
	emit("deleted", map[string]any{"conv": cmd.Conv})
}

// ---- Search ----

// search: among the known conversations (nothing is asked of Threads).
func (p *Pont) search(q string) {
	type item struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	items := []item{}
	if lq := plier(q); lq != "" {
		p.mu.Lock()
		for _, c := range p.convs {
			trouve := strings.Contains(plier(c.nom()), lq)
			for _, m := range c.Membres {
				trouve = trouve || strings.Contains(plier(m.Pseudo), lq)
			}
			if c.visible() && trouve {
				items = append(items, item{ID: c.ID, Name: c.nom()})
			}
		}
		p.mu.Unlock()
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	emit("search", map[string]any{"query": q, "items": items[:min(len(items), 30)]})
}

// newChat: a « search » result (a known conversation) opens. Jasette does
// not start Threads conversations.
func (p *Pont) newChat(cmd Cmd) {
	q := strings.TrimPrefix(strings.TrimSpace(firstOf(cmd.Number, cmd.ID, cmd.Conv, cmd.Text)), "h:")
	p.mu.Lock()
	c := p.convs[q]
	var item Conversation
	if c != nil {
		c.Ignoree = false
		item = c.out()
	}
	p.mu.Unlock()
	if c == nil {
		emitErr("new", errors.New("Threads : commencez la conversation dans Threads, elle apparaîtra ici"))
		return
	}
	emit("conversation", map[string]any{"item": item, "open": true})
}

// searchMessages: the in-memory messages whose text contains « text ».
func (p *Pont) searchMessages(text string, limit int) {
	items := []map[string]any{}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if q := plier(strings.TrimSpace(text)); q != "" {
		var hits []Message
		p.mu.Lock()
		for _, l := range p.msgs {
			for _, m := range l {
				if m.Kind != "admin" && strings.Contains(plier(m.Text), q) {
					hits = append(hits, m)
				}
			}
		}
		p.mu.Unlock()
		sort.Slice(hits, func(i, j int) bool { return hits[i].Time > hits[j].Time })
		for _, m := range hits[:min(len(hits), limit)] {
			items = append(items, map[string]any{
				"conv": m.Conv, "id": m.ID, "text": m.Text, "sender": m.Sender, "time": m.Time,
				"from_me": m.FromMe, "fromMe": m.FromMe,
			})
		}
	}
	emit("search_messages", map[string]any{"query": text, "items": items})
}

// plier: lowercase, without accents (like the UI's `plier`).
func plier(s string) string {
	r := strings.NewReplacer("à", "a", "â", "a", "ä", "a", "á", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
		"î", "i", "ï", "i", "ô", "o", "ö", "o", "ù", "u", "û", "u", "ü", "u", "ç", "c", "œ", "oe", "æ", "ae")
	return r.Replace(strings.ToLower(s))
}
