package main

// Live events: Slack's RTM websocket (rtm.connect), one per workspace, as
// the web client opens it. The bridge only listens: it sends nothing but
// pings.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// wsEssai: tests accept a ws:// address from the fake server.
var wsEssai bool

// adresseRTMSure: Slack's websocket hosts only.
func adresseRTMSure(u string) bool {
	pu, err := url.Parse(u)
	if err != nil {
		return false
	}
	if wsEssai && (pu.Scheme == "ws" || pu.Scheme == "wss") {
		return true
	}
	h := strings.ToLower(pu.Hostname())
	return pu.Scheme == "wss" && (h == "slack.com" || strings.HasSuffix(h, ".slack.com") || strings.HasSuffix(h, ".slack-msgs.com"))
}

// rtm: a workspace's socket, reconnected (2 s → 5 min) until the session
// stops.
func (p *Pont) rtm(ctx context.Context, gen int, team string) {
	attente := 2 * time.Second
	premier := true
	for ctx.Err() == nil && p.courant(gen) {
		debut := time.Now()
		err := p.sessionRTM(ctx, team, !premier)
		if ctx.Err() != nil || !p.courant(gen) {
			return
		}
		if errors.Is(err, errSession) {
			p.equipePerdue(team, err)
			return
		}
		premier = false
		if time.Since(debut) > 2*time.Minute {
			attente = 2 * time.Second
		}
		msg := "rtm : déconnecté"
		if err != nil {
			msg = "rtm : " + erreurCourte(err)
		}
		log.Info().Str("equipe", team).Dur("attente", attente).Msg(msg)
		select {
		case <-ctx.Done():
			return
		case <-time.After(jitter(attente)):
		}
		attente = min(attente*2, 5*time.Minute)
	}
}

// sessionRTM: one connection, until it closes. rattrapage: a reconnection,
// the list and the counts are read again.
func (p *Pont) sessionRTM(ctx context.Context, team string, rattrapage bool) error {
	e, api, err := p.equipeDe(team)
	if err != nil {
		return err
	}
	var r struct {
		URL string `json:"url"`
	}
	if err := api.call(ctx, e, "rtm.connect", url.Values{"batch_presence_aware": {"1"}, "presence_sub": {"false"}}, &r); err != nil {
		return err
	}
	if !adresseRTMSure(r.URL) {
		return errors.New("adresse de socket refusée")
	}
	h := http.Header{}
	h.Set("Cookie", api.cookie())
	h.Set("User-Agent", api.ua)
	h.Set("Origin", "https://app.slack.com")
	dctx, annuleDial := context.WithTimeout(ctx, 30*time.Second)
	conn, _, err := websocket.Dial(dctx, r.URL, &websocket.DialOptions{HTTPHeader: h})
	annuleDial()
	if err != nil {
		return fmt.Errorf("socket : %w", errReseau(err))
	}
	defer conn.CloseNow()
	conn.SetReadLimit(16 << 20)
	cctx, annule := context.WithCancel(ctx)
	defer annule()
	var dernier atomic.Int64
	dernier.Store(time.Now().UnixMilli())
	go func() {
		// A ping every 30 s; nothing received for 100 s: the socket is dead.
		n := 0
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-cctx.Done():
				return
			case <-t.C:
			}
			if time.Since(time.UnixMilli(dernier.Load())) > 100*time.Second {
				annule()
				return
			}
			n++
			b, _ := json.Marshal(map[string]any{"id": n, "type": "ping"})
			wctx, wa := context.WithTimeout(cctx, 10*time.Second)
			err := conn.Write(wctx, websocket.MessageText, b)
			wa()
			if err != nil {
				annule()
				return
			}
		}
	}()
	if rattrapage {
		go p.rechargerEquipe(team)
	}
	for {
		_, data, err := conn.Read(cctx)
		if err != nil {
			if cctx.Err() != nil && ctx.Err() == nil {
				return errors.New("socket muette")
			}
			return err
		}
		dernier.Store(time.Now().UnixMilli())
		if p.surEvenement(team, data) {
			conn.Close(websocket.StatusNormalClosure, "")
			return nil
		}
	}
}

// surEvenement: one RTM event. True: Slack asks us to reconnect (goodbye).
func (p *Pont) surEvenement(team string, data []byte) bool {
	var tete struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(data, &tete) != nil {
		return false
	}
	switch tete.Type {
	case "goodbye":
		return true
	case "hello", "pong", "reconnect_url", "presence_change", "desktop_notification", "pref_change":
	case "message":
		var m slackMsg
		if json.Unmarshal(data, &m) == nil {
			p.surMessage(team, &m)
		}
	case "reaction_added", "reaction_removed":
		var r struct {
			User     string `json:"user"`
			Reaction string `json:"reaction"`
			Item     struct {
				Type    string `json:"type"`
				Channel string `json:"channel"`
				TS      string `json:"ts"`
			} `json:"item"`
		}
		if json.Unmarshal(data, &r) == nil && r.Item.Type == "message" {
			p.surReaction(team, r.Item.Channel, r.Item.TS, r.User, r.Reaction, tete.Type == "reaction_added")
		}
	case "user_typing":
		var t struct {
			Channel string `json:"channel"`
			User    string `json:"user"`
		}
		if json.Unmarshal(data, &t) == nil {
			p.surFrappe(team, t.Channel, t.User)
		}
	case "channel_marked", "group_marked", "im_marked", "mpim_marked":
		var m struct {
			Channel      string `json:"channel"`
			TS           string `json:"ts"`
			MentionCount *int   `json:"mention_count"`
		}
		if json.Unmarshal(data, &m) == nil {
			p.surLu(team, m.Channel, m.TS, m.MentionCount)
		}
	case "channel_joined", "group_joined", "mpim_joined", "im_created", "im_open", "mpim_open", "group_open",
		"channel_unarchive", "group_unarchive", "member_joined_channel":
		p.planifierListe(team)
	case "channel_left", "group_left", "channel_deleted", "group_deleted", "channel_archive", "group_archive", "mpim_close", "group_close":
		var c struct {
			Channel json.RawMessage `json:"channel"`
		}
		if json.Unmarshal(data, &c) == nil {
			var id string
			if json.Unmarshal(c.Channel, &id) != nil {
				var o struct {
					ID string `json:"id"`
				}
				_ = json.Unmarshal(c.Channel, &o)
				id = o.ID
			}
			p.surDepart(team, id)
		}
	case "channel_rename", "group_rename":
		var c struct {
			Channel struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"channel"`
		}
		if json.Unmarshal(data, &c) == nil {
			p.surRenommage(team, c.Channel.ID, c.Channel.Name)
		}
	case "user_change", "team_join":
		var u struct {
			User slackUser `json:"user"`
		}
		if json.Unmarshal(data, &u) == nil && p.noterPersonne(team, &u.User) {
			p.mu.Lock()
			var convs []string
			for id, c := range p.canaux {
				if c.Equipe == team && c.Sorte == sorteIM && c.User == u.User.ID {
					convs = append(convs, id)
				}
			}
			p.mu.Unlock()
			for _, id := range convs {
				p.emitConv(id, false)
			}
		}
	case "error":
		log.Info().Msg("rtm : erreur signalée par Slack")
	default:
		log.Debug().Str("type", tete.Type).Msg("rtm : événement ignoré")
	}
	return false
}

// surMessage: a new, edited or removed message.
func (p *Pont) surMessage(team string, sm *slackMsg) {
	if sm.Channel == "" {
		return
	}
	conv := team + ":" + sm.Channel
	switch sm.Subtype {
	case "message_changed":
		if sm.Message == nil {
			return
		}
		nm := *sm.Message
		if nm.Subtype == "tombstone" {
			p.retirer(conv, nm.TS)
			return
		}
		p.connaitre(p.ctx, team, uidsDe([]slackMsg{nm}), 5)
		p.mu.Lock()
		old := p.recalled(conv, nm.TS)
		m, ok := convertir(&nm, team, conv, p.moiDans(team), resolveurPont{p})
		if !ok {
			p.mu.Unlock()
			return
		}
		p.citerDepuis(&m)
		if old != nil {
			m.TmpID = old.TmpID
		}
		p.remember(m)
		changed := false
		if c := p.canaux[conv]; c != nil && c.LastTS == m.ID {
			changed = noteLast(c, m)
		}
		p.mu.Unlock()
		emit("message", map[string]any{"item": m})
		if changed {
			p.emitConv(conv, false)
		}
		return
	case "message_deleted":
		p.retirer(conv, sm.DeletedTS)
		return
	case "message_replied":
		return
	}
	if sm.Hidden {
		return
	}
	p.connaitre(p.ctx, team, uidsDe([]slackMsg{*sm}), 5)
	p.mu.Lock()
	moi := p.moiDans(team)
	m, ok := convertir(sm, team, conv, moi, resolveurPont{p})
	if !ok {
		p.mu.Unlock()
		return
	}
	p.citerDepuis(&m)
	// A file sent from Jasette: its tmp_id.
	for _, f := range sm.Files {
		if tmp, ok := p.envois[f.ID]; ok {
			m.TmpID = tmp
			delete(p.envois, f.ID)
		}
	}
	p.remember(m)
	c := p.canaux[conv]
	changed := false
	if c != nil {
		changed = noteLast(c, m)
		if c.grand() && (m.MentionsMe || m.ReplyToMe) && !m.FromMe {
			c.Mentions++
			changed = true
		}
	}
	var stop bool
	if t := p.typing[conv+"/"+sm.User]; t != nil {
		t.Stop()
		delete(p.typing, conv+"/"+sm.User)
		stop = true
	}
	p.mu.Unlock()
	if c == nil {
		// A conversation the list doesn't know yet (new DM, channel joined).
		p.planifierListe(team)
	}
	if stop {
		emit("typing", map[string]any{"conv": conv, "on": false})
	}
	emit("message", map[string]any{"item": m})
	if changed {
		p.emitConv(conv, false)
	}
	if m.SenderID != "" && !m.FromMe {
		go p.auteursDe(conv, []Message{m})
	}
}

// citerDepuis: quotes a thread reply's root, if it is in memory. Call with
// p.mu held.
func (p *Pont) citerDepuis(m *Message) {
	if m.ReplyTo == "" {
		return
	}
	racine := p.recalled(m.Conv, m.ReplyTo)
	if racine == nil {
		// The root has left memory (an edit, a page again): keep the
		// quote already known rather than « Fil de discussion ».
		if old := p.recalled(m.Conv, m.ID); old != nil && old.ReplyTo == m.ReplyTo && old.ReplyText != "" && m.ReplyText == "" {
			m.ReplyText = old.ReplyText
			m.Text = quoteLine(old.ReplyText) + m.Text
			return
		}
	}
	citer(m, racine)
}

// retirer: a removed message, struck through.
func (p *Pont) retirer(conv, ts string) {
	if ts == "" {
		return
	}
	p.mu.Lock()
	var m Message
	if old := p.recalled(conv, ts); old != nil {
		m = retired(*old)
	} else {
		m = retired(Message{ID: ts, Conv: conv, Time: tsMillis(ts), Kind: "slack", Status: "INCOMING_COMPLETE"})
	}
	p.remember(m)
	changed := false
	if c := p.canaux[conv]; c != nil && c.LastTS == ts {
		c.Preview = m.Text
		changed = true
	}
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
	if changed {
		p.emitConv(conv, false)
	}
}

// surReaction: a reaction added or removed, on a message in memory (no
// request to fetch the others).
func (p *Pont) surReaction(team, ch, ts, user, nom string, add bool) {
	conv := team + ":" + ch
	p.mu.Lock()
	old := p.recalled(conv, ts)
	if old == nil {
		p.mu.Unlock()
		return
	}
	m := *old
	emoji := emojiDe(nom)
	fromMe := user == p.moiDans(team)
	reacts := append([]Reaction(nil), m.Reactions...)
	if add {
		dup := false
		for _, x := range reacts {
			if x.Emoji == emoji && x.Actor == user {
				dup = true
			}
		}
		if !dup {
			r := Reaction{Emoji: emoji, FromMe: fromMe, Actor: user}
			if !fromMe {
				r.Sender = resolveurPont{p}.nomPersonne(team, user)
			}
			reacts = append(reacts, r)
		}
	} else {
		idx := -1
		for i, x := range reacts {
			if x.Emoji != emoji {
				continue
			}
			if x.Actor == user {
				idx = i
				break
			}
			if idx < 0 && x.Actor == "" {
				idx = i
			}
		}
		if idx >= 0 {
			reacts = append(reacts[:idx], reacts[idx+1:]...)
		}
	}
	m.Reactions = reacts
	p.remember(m)
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
}

// surFrappe: someone is typing, in a DM or a group DM only (channels:
// too much noise). Slack sends no end: the « … » drops after 6 seconds.
func (p *Pont) surFrappe(team, ch, user string) {
	conv := team + ":" + ch
	p.mu.Lock()
	c := p.canaux[conv]
	if c == nil || c.grand() || user == p.moiDans(team) {
		p.mu.Unlock()
		return
	}
	nom := resolveurPont{p}.nomPersonne(team, user)
	k := conv + "/" + user
	if old := p.typing[k]; old != nil {
		old.Stop()
	}
	var t *time.Timer
	t = time.AfterFunc(6*time.Second, func() {
		p.mu.Lock()
		cur := p.typing[k] == t
		if cur {
			delete(p.typing, k)
		}
		p.mu.Unlock()
		if cur {
			emit("typing", map[string]any{"conv": conv, "on": false})
		}
	})
	p.typing[k] = t
	p.mu.Unlock()
	ev := map[string]any{"conv": conv, "on": true}
	if nom != "" {
		ev["name"] = nom
	}
	emit("typing", ev)
}

// surLu: a conversation read elsewhere (Slack on the phone, the browser).
func (p *Pont) surLu(team, ch, ts string, mentions *int) {
	conv := team + ":" + ch
	p.mu.Lock()
	c := p.canaux[conv]
	changed := false
	if c != nil && compareTS(ts, c.LastRead) > 0 {
		was := c.unread()
		c.LastRead = ts
		changed = was != c.unread()
		n := 0
		if mentions != nil {
			n = *mentions
		} else if c.unread() {
			n = c.Mentions
		}
		if n != c.Mentions {
			c.Mentions = n
			changed = true
		}
	}
	p.mu.Unlock()
	if changed {
		p.emitConv(conv, false)
	}
}

// surDepart: a channel left, archived or deleted.
func (p *Pont) surDepart(team, ch string) {
	if ch == "" {
		return
	}
	conv := team + ":" + ch
	p.mu.Lock()
	_, ok := p.canaux[conv]
	delete(p.canaux, conv)
	p.mu.Unlock()
	if ok {
		emit("deleted", map[string]any{"conv": conv})
	}
}

func (p *Pont) surRenommage(team, ch, nom string) {
	conv := team + ":" + ch
	p.mu.Lock()
	c := p.canaux[conv]
	ok := c != nil && nom != "" && c.Nom != nom
	if ok {
		c.Nom = nom
	}
	p.mu.Unlock()
	if ok {
		p.emitConv(conv, false)
	}
}

// erreurCourte: an error's text, without any address (it may carry a token).
func erreurCourte(err error) string {
	s := err.Error()
	if i := strings.Index(s, "http"); i >= 0 {
		s = s[:i] + "…"
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}
