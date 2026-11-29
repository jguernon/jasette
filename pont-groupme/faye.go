package main

// Live events: GroupMe's Faye push service (Bayeux protocol, long-polling),
// channel /user/<my id>, as web.groupme.com subscribes to it (the token goes
// in each message's « ext »). The bridge only listens.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

type fayeMsg struct {
	Channel                  string          `json:"channel"`
	ClientID                 string          `json:"clientId,omitempty"`
	ID                       string          `json:"id,omitempty"`
	Version                  string          `json:"version,omitempty"`
	SupportedConnectionTypes []string        `json:"supportedConnectionTypes,omitempty"`
	ConnectionType           string          `json:"connectionType,omitempty"`
	Subscription             string          `json:"subscription,omitempty"`
	Successful               *bool           `json:"successful,omitempty"`
	Error                    string          `json:"error,omitempty"`
	Ext                      map[string]any  `json:"ext,omitempty"`
	Data                     json.RawMessage `json:"data,omitempty"`
	Advice                   *struct {
		Reconnect string `json:"reconnect"`
		Interval  int    `json:"interval"`
	} `json:"advice,omitempty"`
}

func (m *fayeMsg) ok() bool { return m.Successful != nil && *m.Successful }

// faye: one Bayeux client (handshake, subscribe, connect).
type faye struct {
	cli      *http.Client
	token    string
	clientID string
	n        int
}

func (f *faye) envoyer(ctx context.Context, msgs []fayeMsg) ([]fayeMsg, error) {
	for i := range msgs {
		f.n++
		msgs[i].ID = strconv.Itoa(f.n)
		if f.clientID != "" && msgs[i].Channel != "/meta/handshake" {
			msgs[i].ClientID = f.clientID
		}
	}
	b, _ := json.Marshal(msgs)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, basePush, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Origin", "https://web.groupme.com")
	resp, err := f.cli.Do(req)
	if err != nil {
		return nil, fmt.Errorf("push : %w", errReseau(err))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("push : HTTP %d", resp.StatusCode)
	}
	var r []fayeMsg
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, errors.New("push : réponse illisible")
	}
	return r, nil
}

func (f *faye) ext() map[string]any {
	return map[string]any{"access_token": f.token, "timestamp": time.Now().Unix()}
}

// ouvrir: handshake, then the /user/<id> subscription.
func (f *faye) ouvrir(ctx context.Context, moi string) error {
	f.clientID = ""
	r, err := f.envoyer(ctx, []fayeMsg{{Channel: "/meta/handshake", Version: "1.0", SupportedConnectionTypes: []string{"long-polling"}}})
	if err != nil {
		return err
	}
	for _, m := range r {
		if m.Channel == "/meta/handshake" && m.ok() {
			f.clientID = m.ClientID
		}
	}
	if f.clientID == "" {
		return errors.New("push : poignée de main refusée")
	}
	r, err = f.envoyer(ctx, []fayeMsg{{Channel: "/meta/subscribe", Subscription: "/user/" + moi, Ext: f.ext()}})
	if err != nil {
		return err
	}
	for _, m := range r {
		if m.Channel == "/meta/subscribe" {
			if m.ok() {
				return nil
			}
			if m.Error != "" && (bytes.Contains([]byte(m.Error), []byte("401")) || bytes.Contains([]byte(m.Error), []byte("nauthorized"))) {
				return errSession
			}
			return errors.New("push : abonnement refusé")
		}
	}
	return errors.New("push : abonnement sans réponse")
}

// pousser: the push loop, reopened (5 s → 5 min) until the session stops.
// Each reopening reads the lists again (what was missed meanwhile).
func (p *Pont) pousser(ctx context.Context, gen int) {
	attente := 5 * time.Second
	premier := true
	for ctx.Err() == nil && p.courant(gen) {
		p.mu.Lock()
		sf := p.sf
		p.mu.Unlock()
		if sf == nil {
			return
		}
		f := &faye{cli: &http.Client{Timeout: 3 * time.Minute}, token: sf.Token}
		debut := time.Now()
		err := f.ouvrir(ctx, sf.Moi)
		if err == nil {
			if !premier {
				go p.recharger()
			}
			premier = false
			err = p.ecouter(ctx, gen, f)
		}
		if ctx.Err() != nil || !p.courant(gen) {
			return
		}
		if errors.Is(err, errSession) {
			// The API decides: the token may still be good for it.
			p.planifierListe()
		}
		if time.Since(debut) > 2*time.Minute {
			attente = 5 * time.Second
		}
		if err != nil {
			log.Info().Str("err", err.Error()).Dur("attente", attente).Msg("push : coupé")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(jitter(attente)):
		}
		attente = min(attente*2, 5*time.Minute)
	}
}

// ecouter: /meta/connect, again and again, until the server asks for a new
// handshake or the network fails.
func (p *Pont) ecouter(ctx context.Context, gen int, f *faye) error {
	for ctx.Err() == nil && p.courant(gen) {
		r, err := f.envoyer(ctx, []fayeMsg{{Channel: "/meta/connect", ConnectionType: "long-polling"}})
		if err != nil {
			return err
		}
		for i := range r {
			m := &r[i]
			switch {
			case m.Channel == "/meta/connect":
				if !m.ok() || (m.Advice != nil && m.Advice.Reconnect == "handshake") {
					return errors.New("push : nouvelle poignée de main demandée")
				}
				if m.Advice != nil && m.Advice.Reconnect == "none" {
					return errors.New("push : le serveur refuse de continuer")
				}
				if m.Advice != nil && m.Advice.Interval > 0 {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(time.Duration(min(m.Advice.Interval, 60000)) * time.Millisecond):
					}
				}
			case len(m.Data) > 0:
				p.surPoussee(m.Data)
			}
		}
	}
	return ctx.Err()
}

// surPoussee: one pushed event (« line.create », « direct_message.create »,
// « like.create »…).
func (p *Pont) surPoussee(data json.RawMessage) {
	var ev struct {
		Type    string          `json:"type"`
		Subject json.RawMessage `json:"subject"`
	}
	if json.Unmarshal(data, &ev) != nil {
		return
	}
	switch ev.Type {
	case "line.create", "direct_message.create":
		var gm gmMessage
		if json.Unmarshal(ev.Subject, &gm) == nil {
			p.surMessage(&gm)
		}
	case "like.create", "like.delete", "favorite", "unfavorite", "reaction.create", "reaction.delete":
		var s struct {
			Line          *gmMessage `json:"line"`
			DirectMessage *gmMessage `json:"direct_message"`
		}
		if json.Unmarshal(ev.Subject, &s) == nil {
			if l := firstMsg(s.Line, s.DirectMessage); l != nil {
				p.surMiseAJour(l)
			}
		}
	case "line.update", "direct_message.update", "line.delete", "message.deleted", "direct_message.delete":
		var gm gmMessage
		if json.Unmarshal(ev.Subject, &gm) == nil {
			if ev.Type == "line.delete" || ev.Type == "message.deleted" || ev.Type == "direct_message.delete" {
				p.mu.Lock()
				c := p.convDeMessage(&gm)
				p.mu.Unlock()
				p.retirer(c, gm.ID)
			} else {
				p.surMiseAJour(&gm)
			}
		}
	case "membership.create", "membership.destroy", "group.create", "group.update", "chat.create":
		p.planifierListe()
	case "ping", "typing":
	default:
		log.Debug().Str("type", ev.Type).Msg("push : événement ignoré")
	}
}

func firstMsg(l ...*gmMessage) *gmMessage {
	for _, m := range l {
		if m != nil && m.ID != "" {
			return m
		}
	}
	return nil
}

// surMessage: a new message.
func (p *Pont) surMessage(gm *gmMessage) {
	p.mu.Lock()
	cid := p.convDeMessage(gm)
	c := p.convs[cid]
	if cid == "" {
		p.mu.Unlock()
		return
	}
	// A system message that removes another one.
	if gm.Event != nil && gm.Event.Type == "message.deleted" && gm.Event.Data.MessageID != "" {
		p.mu.Unlock()
		p.retirer(cid, gm.Event.Data.MessageID)
		return
	}
	m, ok := convertir(gm, cid, p.moi())
	if !ok {
		p.mu.Unlock()
		return
	}
	if m.ReplyTo != "" {
		citer(&m, p.recalled(cid, m.ReplyTo))
	}
	if tmp, ok := p.envois[gm.SourceGUID]; ok && gm.SourceGUID != "" {
		m.TmpID = tmp
		delete(p.envois, gm.SourceGUID)
	}
	p.remember(m)
	changed := false
	if c != nil {
		if c.ConvID == "" && gm.ConversationID != "" {
			c.ConvID = gm.ConversationID
		}
		changed = p.noteLast(c, m)
	}
	p.mu.Unlock()
	if c == nil {
		p.planifierListe()
	}
	emit("message", map[string]any{"item": m})
	if changed {
		p.emitConv(cid, false)
	}
	if m.SenderID != "" && m.avatar != "" {
		go p.auteursDe(cid, []Message{m})
	}
}

// surMiseAJour: a known message changed (likes, reactions).
func (p *Pont) surMiseAJour(gm *gmMessage) {
	p.mu.Lock()
	cid := p.convDeMessage(gm)
	old := p.recalled(cid, gm.ID)
	if old == nil {
		p.mu.Unlock()
		return
	}
	m, ok := convertir(gm, cid, p.moi())
	if !ok {
		p.mu.Unlock()
		return
	}
	if m.ReplyTo != "" {
		citer(&m, p.recalled(cid, m.ReplyTo))
	}
	m.TmpID = old.TmpID
	p.remember(m)
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
}

// retirer: a removed message, struck through.
func (p *Pont) retirer(cid, id string) {
	if cid == "" || id == "" {
		return
	}
	p.mu.Lock()
	old := p.recalled(cid, id)
	if old == nil {
		p.mu.Unlock()
		return
	}
	m := retired(*old)
	p.remember(m)
	changed := false
	if c := p.convs[cid]; c != nil && c.LastID == id {
		c.Preview = m.Text
		changed = true
	}
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
	if changed {
		p.emitConv(cid, false)
	}
}
