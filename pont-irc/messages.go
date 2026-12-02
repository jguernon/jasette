package main

// Messages: what arrives (PRIVMSG, NOTICE, ACTION, reactions, removals,
// read markers, chathistory batches) and the commands that send.

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ergochat/irc-go/ircevent"
	"github.com/ergochat/irc-go/ircmsg"
)

func (r *reseau) installerMessages(conn *ircevent.Connection) {
	conn.AddCallback("PRIVMSG", func(e ircmsg.Message) { r.surMessage(e, "") })
	conn.AddCallback("NOTICE", func(e ircmsg.Message) { r.surMessage(e, "notice") })
	conn.AddCallback("CTCP_ACTION", func(e ircmsg.Message) { r.surMessage(e, "action") })
	conn.AddCallback("TAGMSG", r.surTagmsg)
	conn.AddCallback("REDACT", r.surRedact)
	conn.AddCallback("MARKREAD", r.surMarkread)
	conn.AddBatchCallback(r.surBatch)
}

// convertir: an IRC message as a Jasette message. ok is false for what is
// not shown (server notices, CTCP requests, empty lines).
// Call with p.mu held.
func (r *reseau) convertir(e ircmsg.Message, genre string) (c *conv, m Message, ok bool) {
	if len(e.Params) < 2 {
		return nil, m, false
	}
	source := e.Nick()
	cible := e.Params[0]
	texte := e.Params[1]
	if genre == "" && strings.HasPrefix(texte, "\x01") {
		// A CTCP the library did not rewrite (history, or EnableCTCP off).
		inner := strings.Trim(texte, "\x01")
		if !strings.HasPrefix(inner, "ACTION") {
			return nil, m, false
		}
		genre = "action"
		texte = strings.TrimPrefix(strings.TrimPrefix(inner, "ACTION"), " ")
	}
	if source == "" || (!strings.Contains(e.Source, "!") && strings.Contains(source, ".")) {
		return nil, m, false // the server itself
	}
	// STATUSMSG: "@#chan" is addressed to the channel's operators.
	for cible != "" && strings.ContainsRune(r.statusp, rune(cible[0])) && len(cible) > 1 && r.estCanal(cible[1:]) {
		cible = cible[1:]
	}
	moi := r.nick != "" && r.plier(source) == r.plier(r.nick)
	if genre == "notice" && !r.estCanal(cible) && r.nick == "" {
		return nil, m, false // notices before registration (AUTH)
	}
	switch {
	case r.estCanal(cible):
		c = r.p.convPour(r, cible, true)
	case moi:
		c = r.p.convPour(r, cible, false) // my message to someone (echo, bouncer)
	default:
		c = r.p.convPour(r, source, false)
		if c.Nom != source {
			c.Nom = source // the nick's current case
		}
	}
	texte = texteNet(texte)
	if strings.TrimSpace(texte) == "" {
		return nil, m, false
	}
	if genre == "action" {
		texte = "* " + source + " " + texte
	}
	present, msgid := e.GetTag("msgid")
	id := msgid
	if !present || id == "" {
		id = r.p.nouvelID()
	}
	m = Message{
		ID: id, Conv: c.ID, Text: texte, FromMe: moi, Sender: source,
		Time: heureTag(e.GetTag("time")), Status: "", Kind: "irc",
	}
	if moi {
		m.Status = "OUTGOING_COMPLETE"
	}
	if c.canal {
		m.SenderID = source
		if !moi && genre != "notice" {
			m.MentionsMe = mentionne(r.casemap, texte, r.nick)
		}
	}
	if ok, rep := e.GetTag("+draft/reply"); ok && rep != "" {
		m.ReplyTo = rep
		if q := r.p.retrouver(c.ID, rep); q != nil {
			citer(&m, ligneCitation(citationDe(*q)))
			m.ReplyToMe = q.FromMe && !moi
		}
	}
	return c, m, true
}

func (r *reseau) surMessage(e ircmsg.Message, genre string) {
	p := r.p
	p.mu.Lock()
	c, m, ok := r.convertir(e, genre)
	if !ok {
		p.mu.Unlock()
		return
	}
	if m.FromMe {
		// The echo of what we sent: it takes its tmp_id.
		cible := r.plier(e.Params[0])
		for i, att := range r.echos {
			if att.cible == cible && att.texte == e.Params[1] {
				m.TmpID = att.tmp
				r.echos = append(r.echos[:i], r.echos[i+1:]...)
				break
			}
		}
	}
	if p.retrouver(c.ID, m.ID) != nil {
		p.mu.Unlock()
		return // already known (replay)
	}
	p.garder(m)
	noterDernier(c, m)
	if !m.FromMe {
		c.NonLus++
		if m.MentionsMe || m.ReplyToMe {
			c.Mentions++
		}
	} else {
		c.NonLus, c.Mentions = 0, 0
	}
	p.sale = true
	p.mu.Unlock()
	p.journaliser(m)
	emit("message", map[string]any{"item": m})
	p.emitConv(c.ID, false)
}

// noterDernier: the conversation's preview. Call with p.mu held.
func noterDernier(c *conv, m Message) {
	if m.Time < c.Dernier {
		return
	}
	c.Dernier = m.Time
	c.Apercu = shorten(corps(m), 120)
	if c.canal && !m.FromMe && m.Kind != "admin" {
		c.Apercu = shorten(m.Sender+" : "+corps(m), 120)
	}
	c.DeMoi = m.FromMe
}

// surTagmsg: IRCv3 reactions (+draft/react on +draft/reply).
func (r *reseau) surTagmsg(e ircmsg.Message) {
	okR, emoji := e.GetTag("+draft/react")
	okU, retire := e.GetTag("+draft/unreact")
	okC, cibleID := e.GetTag("+draft/reply")
	if !okC || cibleID == "" || (!okR && !okU) || len(e.Params) < 1 {
		return
	}
	p := r.p
	p.mu.Lock()
	source := e.Nick()
	cible := e.Params[0]
	moi := r.nick != "" && r.plier(source) == r.plier(r.nick)
	var convID string
	switch {
	case r.estCanal(cible):
		convID = r.convID(cible)
	case moi:
		convID = r.convID(cible)
	default:
		convID = r.convID(source)
	}
	m := p.retrouver(convID, cibleID)
	if m == nil {
		p.mu.Unlock()
		return
	}
	if okU {
		emoji = retire
	}
	changed := appliquerReaction(m, source, emoji, moi, okR)
	copie := *m
	p.mu.Unlock()
	if changed {
		p.journaliser(copie)
		emit("message", map[string]any{"item": copie})
	}
}

// appliquerReaction adds or removes one person's reaction.
func appliquerReaction(m *Message, qui, emoji string, moi, ajout bool) bool {
	for i, x := range m.Reactions {
		if strings.EqualFold(x.Actor, qui) && x.Emoji == emoji {
			if ajout {
				return false
			}
			m.Reactions = append(m.Reactions[:i], m.Reactions[i+1:]...)
			return true
		}
	}
	if !ajout {
		return false
	}
	m.Reactions = append(m.Reactions, Reaction{Emoji: emoji, Sender: qui, FromMe: moi, Actor: qui})
	return true
}

// surRedact: draft/message-redaction — "REDACT <target> <msgid> [:reason]".
func (r *reseau) surRedact(e ircmsg.Message) {
	if len(e.Params) < 2 {
		return
	}
	p := r.p
	p.mu.Lock()
	cible := e.Params[0]
	var convID string
	if r.estCanal(cible) || r.plier(e.Nick()) == r.plier(r.nick) {
		convID = r.convID(cible)
	} else {
		convID = r.convID(e.Nick())
	}
	m := p.retrouver(convID, e.Params[1])
	if m == nil {
		p.mu.Unlock()
		return
	}
	retirerTexte(m)
	copie := *m
	p.mu.Unlock()
	p.journaliser(copie)
	emit("message", map[string]any{"item": copie})
}

func retirerTexte(m *Message) {
	m.Text, m.System, m.Reactions, m.ReplyText = "🚫 Message retiré", "deleted", nil, ""
}

// surMarkread: draft/read-marker — another client of mine read up to here.
func (r *reseau) surMarkread(e ircmsg.Message) {
	if len(e.Params) < 2 {
		return
	}
	ts := strings.TrimPrefix(e.Params[1], "timestamp=")
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return
	}
	p := r.p
	p.mu.Lock()
	c := p.convs[r.convID(e.Params[0])]
	if c == nil || c.NonLus == 0 || t.UnixMilli() < c.Dernier {
		p.mu.Unlock()
		return
	}
	c.NonLus, c.Mentions = 0, 0
	p.sale = true
	id := c.ID
	p.mu.Unlock()
	p.emitConv(id, false)
}

// surBatch: a chathistory batch goes to whoever asked for it; other
// batches are handled line by line by the library.
func (r *reseau) surBatch(b *ircevent.Batch) bool {
	if b == nil || b.Command != "BATCH" || len(b.Params) < 3 {
		return false
	}
	if t := b.Params[1]; t != "chathistory" && t != "draft/chathistory" {
		return false
	}
	p := r.p
	p.mu.Lock()
	cle := r.plier(b.Params[2])
	attente := r.histo[cle]
	delete(r.histo, cle)
	var l []Message
	for _, it := range b.Items {
		if it == nil {
			continue
		}
		genre := ""
		switch it.Command {
		case "PRIVMSG":
		case "NOTICE":
			genre = "notice"
		default:
			continue
		}
		if _, m, ok := r.convertir(it.Message, genre); ok {
			l = append(l, m)
		}
	}
	p.mu.Unlock()
	if attente != nil {
		attente <- l
	}
	return true
}

// ---- Commands ----

// messages: a page of history. The local log first; when it runs out and
// the server has chathistory, one CHATHISTORY request (10 s at most).
func (p *Pont) messages(cmd Cmd) {
	conv := cmd.Conv
	count := int(cmd.Count)
	if count <= 0 {
		count = 50
	}
	count = min(count, maxPage)
	older := cmd.Before != ""
	p.mu.Lock()
	_, connu := p.convs[conv]
	p.mu.Unlock()
	if !connu {
		emit("messages", map[string]any{"conv": conv, "items": []Message{}, "older": older, "more": false})
		return
	}
	p.chargerJournal(conv)
	items, more := p.page(conv, cmd.Before, count)
	if len(items) < count {
		if r := p.reseauDe(conv); r != nil && r.demanderHistorique(conv, items, cmd.Before, count) {
			items, more = p.page(conv, cmd.Before, count)
		}
	}
	emit("messages", map[string]any{"conv": conv, "items": items, "older": older, "more": more})
}

// demanderHistorique: CHATHISTORY BEFORE the oldest known message.
// Returns true if messages were added.
func (r *reseau) demanderHistorique(convID string, deja []Message, before string, count int) bool {
	p := r.p
	p.mu.Lock()
	c := p.convs[convID]
	if c == nil || !r.historiqueDispo() || r.etat != "connecte" {
		p.mu.Unlock()
		return false
	}
	cle := r.plier(c.Nom)
	if r.histo[cle] != nil {
		p.mu.Unlock()
		return false // one request at a time per target
	}
	ancre := time.Now().UnixMilli()
	if len(deja) > 0 {
		ancre = deja[0].Time
	} else if before != "" {
		if m := p.retrouver(convID, before); m != nil {
			ancre = m.Time
		}
	}
	ch := make(chan []Message, 1)
	r.histo[cle] = ch
	nom := c.Nom
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		if r.histo[cle] == ch {
			delete(r.histo, cle)
		}
		p.mu.Unlock()
	}()
	if err := r.envoyer(nil, "CHATHISTORY", "BEFORE", nom, "timestamp="+horodatage(ancre), itoa(count)); err != nil {
		return false
	}
	var l []Message
	select {
	case l = <-ch:
	case <-time.After(10 * time.Second):
		return false
	case <-p.ctx.Done():
		return false
	}
	ajout := false
	p.mu.Lock()
	for _, m := range l {
		m.Conv = convID
		if p.retrouver(convID, m.ID) == nil {
			p.garder(m)
			ajout = true
			defer p.journaliser(m)
		}
	}
	p.mu.Unlock()
	return ajout
}

// send: PRIVMSG, one per line of the text (cut to the server's limit).
// "/me fait…" sends an ACTION.
func (p *Pont) send(cmd Cmd) {
	tmp := firstOf(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	fail := func(err error) {
		log.Warn().Str("err", err.Error()).Str("fil", cmd.Conv).Msg("envoi")
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	texte := strings.TrimRight(cmd.Text, " \n")
	if strings.TrimSpace(texte) == "" {
		return
	}
	r := p.reseauDe(cmd.Conv)
	p.mu.Lock()
	c := p.convs[cmd.Conv]
	if r == nil || c == nil {
		p.mu.Unlock()
		fail(errors.New("conversation IRC inconnue"))
		return
	}
	if r.etat != "connecte" {
		p.mu.Unlock()
		fail(fmt.Errorf("%s n'est pas connecté", r.conf.Nom))
		return
	}
	if c.canal && !c.rejoint {
		p.mu.Unlock()
		fail(fmt.Errorf("vous n'êtes pas dans %s", c.Nom))
		return
	}
	cible := c.Nom
	echo := r.a("echo-message")
	tags := r.a("message-tags")
	moi := r.nick
	conn := r.irc
	p.mu.Unlock()
	limite := 400
	if conn != nil {
		if n := conn.MaxMessageLength(cible); n > 32 && n < limite {
			limite = n
		}
	}

	action := false
	if strings.HasPrefix(texte, "/me ") {
		action, texte = true, strings.TrimPrefix(texte, "/me ")
		limite -= 9
	} else if strings.HasPrefix(texte, "//") {
		texte = texte[1:] // "//" escapes a leading slash
	}
	lignes := decouper(texte, limite)
	if len(lignes) == 0 {
		return
	}
	if len(lignes) > 15 {
		fail(errors.New("message trop long pour IRC (15 lignes au plus)"))
		return
	}
	var etiquettes map[string]string
	if cmd.ReplyTo != "" && tags && !strings.HasPrefix(cmd.ReplyTo, "local-") {
		etiquettes = map[string]string{"+draft/reply": cmd.ReplyTo}
	}
	for i, l := range lignes {
		brut, attendu := l, l // the library gives an ACTION's echo without its \x01
		if action {
			brut = "\x01ACTION " + l + "\x01"
		}
		if echo {
			p.mu.Lock()
			t := ""
			if i == 0 {
				t = tmp
			}
			r.echos = append(r.echos, echoAttendu{cible: r.plier(cible), texte: attendu, tmp: t, quand: time.Now()})
			if len(r.echos) > 50 {
				r.echos = r.echos[len(r.echos)-50:]
			}
			p.mu.Unlock()
		}
		var err error
		if i == 0 {
			err = r.envoyer(etiquettes, "PRIVMSG", cible, brut)
		} else {
			err = r.envoyer(nil, "PRIVMSG", cible, brut)
		}
		if err != nil {
			if i == 0 {
				fail(err)
				return
			}
			emitErr("send", fmt.Errorf("envoi interrompu : %w", err))
			return
		}
		if !echo {
			// No echo from the server: our own copy.
			p.mu.Lock()
			m := Message{ID: p.nouvelID(), Conv: cmd.Conv, Text: l, FromMe: true, Sender: moi,
				Time: time.Now().UnixMilli(), Status: "OUTGOING_COMPLETE", Kind: "irc"}
			if action {
				m.Text = "* " + moi + " " + l
			}
			if c.canal {
				m.SenderID = moi
			}
			if i == 0 {
				m.TmpID = tmp
				if etiquettes != nil {
					m.ReplyTo = cmd.ReplyTo
					if q := p.retrouver(cmd.Conv, cmd.ReplyTo); q != nil {
						citer(&m, ligneCitation(citationDe(*q)))
					}
				}
			}
			p.garder(m)
			noterDernier(c, m)
			c.NonLus, c.Mentions = 0, 0
			p.sale = true
			p.mu.Unlock()
			p.journaliser(m)
			if i == 0 {
				emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true})
			}
			emit("message", map[string]any{"item": m})
		} else if i == 0 {
			emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true})
		}
	}
	if !echo {
		p.emitConv(cmd.Conv, false)
	}
}

// react: an IRCv3 +draft/react TAGMSG (one reaction at a time: the
// previous one is withdrawn with +draft/unreact).
func (p *Pont) react(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "react", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	r := p.reseauDe(cmd.Conv)
	p.mu.Lock()
	c := p.convs[cmd.Conv]
	if r == nil || c == nil || cmd.ID == "" {
		p.mu.Unlock()
		fail(errors.New("message inconnu"))
		return
	}
	if !r.a("message-tags") || strings.HasPrefix(cmd.ID, "local-") {
		p.mu.Unlock()
		fail(errors.New("ce serveur IRC ne transmet pas les réactions"))
		return
	}
	emoji := strings.TrimSpace(cmd.Emoji)
	var anciennes []string
	if m := p.retrouver(cmd.Conv, cmd.ID); m != nil {
		for _, x := range m.Reactions {
			if x.FromMe && x.Emoji != emoji {
				anciennes = append(anciennes, x.Emoji)
			}
		}
	}
	cible, echo, moi := c.Nom, r.a("echo-message"), r.nick
	p.mu.Unlock()
	appliquer := func(e string, ajout bool) {
		if echo {
			return // the server sends it back
		}
		p.mu.Lock()
		m := p.retrouver(cmd.Conv, cmd.ID)
		var copie Message
		ok := m != nil && appliquerReaction(m, moi, e, true, ajout)
		if ok {
			copie = *m
		}
		p.mu.Unlock()
		if ok {
			p.journaliser(copie)
			emit("message", map[string]any{"item": copie})
		}
	}
	for _, e := range anciennes {
		if err := r.envoyer(map[string]string{"+draft/unreact": e, "+draft/reply": cmd.ID}, "TAGMSG", cible); err != nil {
			fail(err)
			return
		}
		appliquer(e, false)
	}
	if emoji == "" {
		return
	}
	if err := r.envoyer(map[string]string{"+draft/react": emoji, "+draft/reply": cmd.ID}, "TAGMSG", cible); err != nil {
		fail(err)
		return
	}
	appliquer(emoji, true)
}

// retirer: REDACT, when the server offers draft/message-redaction.
func (p *Pont) retirer(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "retirer", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	r := p.reseauDe(cmd.Conv)
	p.mu.Lock()
	c := p.convs[cmd.Conv]
	m := p.retrouver(cmd.Conv, cmd.ID)
	if r == nil || c == nil || m == nil {
		p.mu.Unlock()
		fail(errors.New("message inconnu"))
		return
	}
	if !m.FromMe {
		p.mu.Unlock()
		fail(errors.New("on ne retire que ses propres messages"))
		return
	}
	if !r.a("draft/message-redaction") || strings.HasPrefix(cmd.ID, "local-") {
		p.mu.Unlock()
		fail(errors.New("ce serveur IRC ne permet pas de retirer un message"))
		return
	}
	cible, echo := c.Nom, r.a("echo-message")
	p.mu.Unlock()
	if err := r.envoyer(nil, "REDACT", cible, cmd.ID); err != nil {
		fail(err)
		return
	}
	if !echo {
		p.mu.Lock()
		var copie Message
		if m := p.retrouver(cmd.Conv, cmd.ID); m != nil {
			retirerTexte(m)
			copie = *m
		}
		p.mu.Unlock()
		if copie.ID != "" {
			p.journaliser(copie)
			emit("message", map[string]any{"item": copie})
		}
	}
}

// markRead: local, plus MARKREAD (draft/read-marker) when offered. Only
// on this command.
func (p *Pont) markRead(cmd Cmd) {
	r := p.reseauDe(cmd.Conv)
	p.mu.Lock()
	c := p.convs[cmd.Conv]
	if r == nil || c == nil || c.NonLus == 0 {
		p.mu.Unlock()
		return
	}
	c.NonLus, c.Mentions = 0, 0
	p.sale = true
	marque := r.a("draft/read-marker") && r.etat == "connecte"
	cible, quand := c.Nom, c.Dernier
	p.mu.Unlock()
	p.emitConv(cmd.Conv, false)
	if marque && quand > 0 {
		_ = r.envoyer(nil, "MARKREAD", cible, "timestamp="+horodatage(quand))
	}
}

// newChat: a private conversation with a nick ("network/nick" or "nick"),
// or a channel to join ("network/#channel").
func (p *Pont) newChat(cmd Cmd) {
	q := strings.TrimPrefix(strings.TrimSpace(firstOf(cmd.Number, cmd.Text, cmd.ID, cmd.Conv)), "c:")
	if q == "" {
		return
	}
	reseauID, nom := "", q
	if i := strings.IndexByte(q, '/'); i > 0 {
		reseauID, nom = q[:i], q[i+1:]
	}
	r := p.reseauParDefaut(reseauID)
	if r == nil {
		emitErr("new", errors.New("aucun réseau IRC"))
		return
	}
	p.mu.Lock()
	if c := p.convs[r.convID(nom)]; c != nil {
		id := c.ID
		p.mu.Unlock()
		p.emitConv(id, true)
		return
	}
	canal := r.estCanal(nom)
	p.mu.Unlock()
	if canal {
		p.rejoindreSalon(Cmd{Name: nom, Server: r.conf.ID, Req: cmd.Req})
		return
	}
	if !reNick.MatchString(nom) {
		emitErr("new", fmt.Errorf("pseudo IRC invalide : %q", nom))
		return
	}
	p.mu.Lock()
	c := p.convPour(r, nom, false)
	c.Dernier = time.Now().UnixMilli()
	id := c.ID
	p.mu.Unlock()
	p.emitConv(id, true)
}

// supprimerConv: a private conversation disappears (with its log); a
// channel is left.
func (p *Pont) supprimerConv(id string) {
	p.mu.Lock()
	c := p.convs[id]
	p.mu.Unlock()
	if c == nil {
		return
	}
	if c.canal {
		p.quitterSalon(Cmd{Conv: id})
		return
	}
	p.oublierConv(id)
	emit("deleted", map[string]any{"conv": id})
}

// search: the nicks seen (channel members, private conversations); the
// id is "network/nick", to pass to "new". A valid nick typed in full is
// offered too, on the default network.
func (p *Pont) search(q string) {
	type item struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	items := []item{}
	defer func() { emit("search", map[string]any{"query": q, "items": items}) }()
	lq := plier(strings.TrimPrefix(q, "@"))
	if lq == "" {
		return
	}
	vus := map[string]bool{}
	p.mu.Lock()
	for _, c := range p.convs {
		r := p.reseaux[c.reseau]
		if r == nil {
			continue
		}
		ajouter := func(nick string) {
			id := r.convID(nick)
			if vus[id] || !strings.Contains(plier(nick), lq) || (r.nick != "" && r.plier(nick) == r.plier(r.nick)) {
				return
			}
			vus[id] = true
			items = append(items, item{ID: id, Name: nick + " (" + r.conf.Nom + ")"})
		}
		if !c.canal {
			ajouter(c.Nom)
			continue
		}
		for _, n := range c.membres {
			ajouter(n)
		}
	}
	p.mu.Unlock()
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	if len(items) > 30 {
		items = items[:30]
	}
	nick := strings.TrimPrefix(strings.TrimSpace(q), "@")
	if reNick.MatchString(nick) {
		if r := p.reseauParDefaut(""); r != nil {
			p.mu.Lock()
			id := r.convID(nick)
			p.mu.Unlock()
			if !vus[id] {
				items = append([]item{{ID: id, Name: nick + " (" + r.conf.Nom + ")"}}, items...)
			}
		}
	}
}

// searchMessages: the messages in memory (and the logs of known
// conversations) whose text contains "text", newest first.
func (p *Pont) searchMessages(text string, limit int) {
	items := []map[string]any{}
	defer func() { emit("search_messages", map[string]any{"query": text, "items": items}) }()
	q := plier(strings.TrimSpace(text))
	if q == "" {
		return
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	p.mu.Lock()
	ids := make([]string, 0, len(p.convs))
	for id := range p.convs {
		ids = append(ids, id)
	}
	p.mu.Unlock()
	for _, id := range ids {
		p.chargerJournal(id)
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
