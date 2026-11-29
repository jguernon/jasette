package main

// The UI's commands: sending, editing, removing, reactions (favourites),
// read, new conversation, search. Each is a user action; the bridge does
// none of them on its own.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

const prefixeNouvelle = "nouveau:"

// participants: who a status in this conversation must mention, and
// the status to answer. Call with p.mu held.
func (p *Pont) participants(conv string) (autres []compte, dernier string, ok bool) {
	if c := p.convs[conv]; c != nil {
		if c.LastStatus != nil {
			dernier = c.LastStatus.ID
		}
		return p.autres(c.Accounts), dernier, true
	}
	if cs, existe := p.nouvelles[conv]; existe {
		return cs, "", true
	}
	return nil, "", false
}

// avecMentions: the text preceded by the @acct of the people not yet
// mentioned in it (a direct status only reaches the people it mentions).
func avecMentions(texte string, autres []compte) string {
	bas := strings.ToLower(texte)
	var pre []string
	for _, a := range autres {
		acct := firstOf(a.Acct, a.Username)
		if acct == "" {
			continue
		}
		m := "@" + strings.ToLower(acct)
		if i := strings.Index(bas, m); i >= 0 {
			fin := i + len(m)
			if fin == len(bas) || !strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789_@.-", rune(bas[fin])) {
				continue
			}
		}
		pre = append(pre, "@"+acct)
	}
	if len(pre) == 0 {
		return texte
	}
	return strings.Join(pre, " ") + " " + texte
}

func explainSend(err error) error {
	switch statusOf(err) {
	case 422:
		return fmt.Errorf("Mastodon a refusé le message : %s", err)
	case 429:
		return errors.New("Mastodon limite les envois pour l'instant : réessayez plus tard")
	case 403:
		return errors.New("Mastodon refuse : vous ne pouvez pas écrire à cette personne")
	}
	return err
}

func (p *Pont) send(cmd Cmd) {
	text := strings.TrimSpace(cmd.Text)
	if text == "" {
		return
	}
	p.sendCommon(cmd, text, "", "")
}

func (p *Pont) sendMedia(cmd Cmd) {
	p.sendCommon(cmd, strings.TrimSpace(cmd.Text), cmd.Path, cmd.Mime)
}

func (p *Pont) sendCommon(cmd Cmd, text, path, mime string) {
	tmp := firstOf(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	fail := func(err error) {
		log.Warn().Str("err", err.Error()).Str("fil", cmd.Conv).Msg("envoi")
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	a, err := p.api()
	if err != nil {
		fail(err)
		return
	}
	p.mu.Lock()
	autres, dernier, ok := p.participants(cmd.Conv)
	p.mu.Unlock()
	if !ok {
		fail(errors.New("conversation Mastodon inconnue"))
		return
	}
	if len(autres) == 0 && strings.HasPrefix(cmd.Conv, prefixeNouvelle) {
		fail(errors.New("personne à qui écrire"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 5*time.Minute)
	defer annule()
	corps := map[string]any{"status": avecMentions(text, autres), "visibility": "direct"}
	if r := firstOf(cmd.ReplyTo, dernier); r != "" {
		corps["in_reply_to_id"] = r
	}
	if path != "" {
		id, err := p.televerser(ctx, a, path, mime, "")
		if err != nil {
			fail(err)
			return
		}
		corps["media_ids"] = []string{id}
	}
	var s statut
	if _, err := a.requete(ctx, "POST", "/api/v1/statuses", nil, corps, map[string]string{"Idempotency-Key": tmp}, &s); err != nil || s.ID == "" {
		if err == nil {
			err = errors.New("Mastodon n'a pas confirmé l'envoi")
		}
		if p.authPerdue(err) {
			return
		}
		fail(explainSend(err))
		return
	}
	emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true})
	conv := cmd.Conv
	if strings.HasPrefix(conv, prefixeNouvelle) {
		// The conversation exists at Mastodon now: find it.
		if c := p.trouverConv(ctx, a, s.ID); c != nil {
			_, _ = p.noterConv(c, false)
			p.mu.Lock()
			delete(p.nouvelles, conv)
			p.mu.Unlock()
			emit("deleted", map[string]any{"conv": conv})
			conv = c.ID
			p.emitConv(conv, true)
		}
	}
	p.mu.Lock()
	m := p.convertir(conv, &s)
	m.TmpID = tmp
	p.remember(m)
	if c := p.convs[conv]; c != nil {
		c.LastStatus = &s
	}
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
	p.emitConv(conv, false)
	p.sauverStatuts()
}

// trouverConv: the conversation whose last status is this one (the
// instance may take a moment to create it).
func (p *Pont) trouverConv(ctx context.Context, a *api, statutID string) *convM {
	for essai := 0; essai < 3; essai++ {
		if essai > 0 {
			select {
			case <-time.After(2 * time.Second):
			case <-ctx.Done():
				return nil
			}
		}
		var l []convM
		if _, err := a.get(ctx, "/api/v1/conversations", url.Values{"limit": {"10"}}, &l); err != nil {
			continue
		}
		for i := range l {
			if l[i].LastStatus != nil && l[i].LastStatus.ID == statutID {
				return &l[i]
			}
		}
	}
	return nil
}

// ---- Editing and removing my statuses (pont-irc/SALONS.md §7) ----

func (p *Pont) monStatut(cmd Cmd, where string) (*api, *statut, bool) {
	fail := func(err error) {
		emit("error", map[string]any{"where": where, "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	a, err := p.api()
	if err != nil {
		fail(err)
		return nil, nil, false
	}
	p.mu.Lock()
	s := p.bruts[cmd.ID]
	moi := p.moi.ID
	p.mu.Unlock()
	if s == nil {
		fail(errors.New("message inconnu"))
		return nil, nil, false
	}
	if s.Account.ID != moi {
		fail(errors.New("seuls vos propres messages peuvent être modifiés ou retirés"))
		return nil, nil, false
	}
	return a, s, true
}

func (p *Pont) edit(cmd Cmd) {
	text := strings.TrimSpace(cmd.Text)
	a, s, ok := p.monStatut(cmd, "edit")
	if !ok {
		return
	}
	if text == "" {
		emit("error", map[string]any{"where": "edit", "text": "texte vide", "conv": cmd.Conv, "id": cmd.ID})
		return
	}
	// The mentions that addressed the status stay (otherwise the people
	// would lose access to it).
	var autres []compte
	for _, mn := range s.Mentions {
		autres = append(autres, compte{ID: mn.ID, Acct: mn.Acct, Username: mn.Username})
	}
	corps := map[string]any{"status": avecMentions(text, autres)}
	if len(s.Media) > 0 {
		ids := make([]string, 0, len(s.Media))
		for _, pc := range s.Media {
			ids = append(ids, pc.ID)
		}
		corps["media_ids"] = ids
	}
	if s.SpoilerText != "" {
		corps["spoiler_text"] = s.SpoilerText
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	var n statut
	if _, err := a.requete(ctx, "PUT", "/api/v1/statuses/"+url.PathEscape(cmd.ID), nil, corps, nil, &n); err != nil || n.ID == "" {
		if err == nil {
			err = errors.New("réponse vide")
		}
		emit("error", map[string]any{"where": "edit", "text": explainSend(err).Error(), "conv": cmd.Conv, "id": cmd.ID})
		return
	}
	p.mu.Lock()
	conv := firstOf(p.statConv[n.ID], cmd.Conv)
	m := p.convertir(conv, &n)
	m.Edited = true
	p.remember(m)
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
}

func (p *Pont) retirer(cmd Cmd) {
	a, s, ok := p.monStatut(cmd, "retirer")
	if !ok {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	if _, err := a.requete(ctx, "DELETE", "/api/v1/statuses/"+url.PathEscape(s.ID), nil, nil, nil, nil); err != nil && statusOf(err) != 404 {
		emit("error", map[string]any{"where": "retirer", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
		return
	}
	p.statutRetire(s.ID)
}

// ---- Reactions: favourites ----

// react: any emoji favourites the status (Mastodon only has ❤️); an empty
// emoji unfavourites it.
func (p *Pont) react(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "react", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	a, err := p.api()
	if err != nil {
		fail(err)
		return
	}
	if cmd.ID == "" {
		fail(errors.New("message inconnu"))
		return
	}
	action := "favourite"
	if strings.TrimSpace(cmd.Emoji) == "" {
		action = "unfavourite"
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	var s statut
	if _, err := a.requete(ctx, "POST", "/api/v1/statuses/"+url.PathEscape(cmd.ID)+"/"+action, nil, nil, nil, &s); err != nil {
		fail(explainSend(err))
		return
	}
	if s.ID == "" {
		return
	}
	p.mu.Lock()
	conv := firstOf(p.statConv[s.ID], cmd.Conv)
	m := p.convertir(conv, &s)
	p.remember(m)
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
}

// ---- Read ----

func (p *Pont) markRead(cmd Cmd) {
	p.mu.Lock()
	c := p.convs[cmd.Conv]
	if c == nil || !c.Unread {
		p.mu.Unlock()
		return
	}
	c.Unread = false
	p.mu.Unlock()
	p.emitConv(cmd.Conv, false)
	a, err := p.api()
	if err != nil {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 20*time.Second)
	defer annule()
	if _, err := a.requete(ctx, "POST", "/api/v1/conversations/"+url.PathEscape(cmd.Conv)+"/read", nil, nil, nil, nil); err != nil {
		log.Warn().Str("err", err.Error()).Str("fil", cmd.Conv).Msg("lu")
	}
}

// ---- Deleting a conversation ----

func (p *Pont) deleteConv(cmd Cmd) {
	conv := cmd.Conv
	if strings.HasPrefix(conv, prefixeNouvelle) {
		p.mu.Lock()
		delete(p.nouvelles, conv)
		p.mu.Unlock()
		emit("deleted", map[string]any{"conv": conv})
		return
	}
	a, err := p.api()
	if err != nil {
		emitErr("delete", err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	if _, err := a.requete(ctx, "DELETE", "/api/v1/conversations/"+url.PathEscape(conv), nil, nil, nil, nil); err != nil && statusOf(err) != 404 {
		emitErr("delete", fmt.Errorf("suppression : %s", err))
		return
	}
	p.mu.Lock()
	delete(p.convs, conv)
	delete(p.msgs, conv)
	p.mu.Unlock()
	emit("deleted", map[string]any{"conv": conv})
}

// ---- Search and new conversations ----

var handleComplet = regexp.MustCompile(`^@?[^@\s]+@[^@\s]+\.[^@\s]+$`)

// chercherComptes: GET /api/v2/search (accounts). resolve asks the
// instance to look up a remote handle (only for a full handle).
func (p *Pont) chercherComptes(ctx context.Context, q string, limite int) ([]compte, error) {
	a, err := p.api()
	if err != nil {
		return nil, err
	}
	resolve := handleComplet.MatchString(q)
	var r struct {
		Accounts []compte `json:"accounts"`
	}
	_, err = a.get(ctx, "/api/v2/search", url.Values{
		"q": {q}, "type": {"accounts"}, "limit": {fmt.Sprint(limite)}, "resolve": {fmt.Sprint(resolve)},
	}, &r)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	for _, c := range r.Accounts {
		p.comptes[c.ID] = c
	}
	p.mu.Unlock()
	return r.Accounts, nil
}

// search: the returned id is the account's (to pass to "new").
func (p *Pont) search(q string) {
	type item struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	items := []item{}
	defer func() { emit("search", map[string]any{"query": q, "items": items}) }()
	if strings.TrimSpace(strings.TrimPrefix(q, "@")) == "" {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	l, err := p.chercherComptes(ctx, q, 20)
	if err != nil {
		log.Warn().Str("err", err.Error()).Msg("recherche")
		return
	}
	for _, c := range l {
		items = append(items, item{ID: c.ID, Name: c.nom() + " (@" + c.Acct + ")"})
	}
}

// resoudre: an account id already seen, or a handle.
func (p *Pont) resoudre(ctx context.Context, q string) (compte, error) {
	q = strings.TrimSpace(q)
	p.mu.Lock()
	c, ok := p.comptes[q]
	p.mu.Unlock()
	if ok {
		return c, nil
	}
	l, err := p.chercherComptes(ctx, q, 5)
	if err != nil {
		return compte{}, err
	}
	want := strings.ToLower(strings.TrimPrefix(q, "@"))
	for _, c := range l {
		if strings.ToLower(c.Acct) == want || strings.ToLower(c.Username) == want {
			return c, nil
		}
	}
	if len(l) == 1 {
		return l[0], nil
	}
	return compte{}, fmt.Errorf("compte Mastodon introuvable : %s", q)
}

// ouvrirAvec: the existing conversation with exactly these people, or a
// local one until the first message.
func (p *Pont) ouvrirAvec(cs []compte) {
	want := map[string]bool{}
	ids := make([]string, 0, len(cs))
	for _, c := range cs {
		want[c.ID] = true
		ids = append(ids, c.ID)
	}
	sort.Strings(ids)
	p.mu.Lock()
	var trouve string
	var plusRecent string
	for id, c := range p.convs {
		autres := p.autres(c.Accounts)
		if len(autres) != len(want) {
			continue
		}
		tous := true
		for _, a := range autres {
			if !want[a.ID] {
				tous = false
			}
		}
		if tous && (trouve == "" || compareIDs(id, plusRecent) > 0) {
			trouve, plusRecent = id, id
		}
	}
	if trouve == "" {
		trouve = prefixeNouvelle + strings.Join(ids, ",")
		p.nouvelles[trouve] = cs
	}
	p.mu.Unlock()
	p.emitConv(trouve, true)
}

// newChat: {"cmd":"new","number":"@user@instance"} (or an account id from
// "search").
func (p *Pont) newChat(cmd Cmd) {
	q := strings.TrimSpace(firstOf(cmd.Number, cmd.Text, cmd.ID))
	if q == "" {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	c, err := p.resoudre(ctx, q)
	if err != nil {
		emitErr("new", err)
		return
	}
	p.ouvrirAvec([]compte{c})
}

// createGroup: a conversation with several people (a direct status
// mentioning them all, at the first message). The name is ignored.
func (p *Pont) createGroup(cmd Cmd) {
	if len(cmd.Members) < 2 || len(cmd.Members) > 50 {
		emitErr("create_group", errors.New("un groupe Mastodon : de 2 à 50 personnes"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	var cs []compte
	vus := map[string]bool{}
	for _, m := range cmd.Members {
		c, err := p.resoudre(ctx, m)
		if err != nil {
			emitErr("create_group", err)
			return
		}
		if !vus[c.ID] {
			vus[c.ID] = true
			cs = append(cs, c)
		}
	}
	p.ouvrirAvec(cs)
}

// searchMessages: the in-memory messages whose text contains "text",
// newest first, at most "limit".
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
