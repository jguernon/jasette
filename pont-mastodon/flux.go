package main

// Live news: Mastodon's streaming API as Server-Sent Events
// (GET /api/v1/streaming/direct and /api/v1/streaming/user/notification),
// on the streaming server the instance announces (/api/v2/instance,
// configuration.urls.streaming), otherwise on the instance itself.
// Reconnection with an increasing wait; while a stream is down, the list is
// polled every 60 seconds instead.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// The polling interval while streaming does not work (variable for tests).
var intervalleSondage = 60 * time.Second

// lireSSE reads an event stream: "event:" and "data:" lines (several
// "data:" lines are joined with \n), dispatched on an empty line;
// ":" lines are heartbeats (ignored).
func lireSSE(r io.Reader, fn func(event, data string)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 8<<20)
	event := ""
	var data []string
	for sc.Scan() {
		ligne := strings.TrimSuffix(sc.Text(), "\r")
		switch {
		case ligne == "":
			if len(data) > 0 {
				fn(firstOf(event, "message"), strings.Join(data, "\n"))
			}
			event, data = "", nil
		case strings.HasPrefix(ligne, ":"):
		default:
			champ, val, _ := strings.Cut(ligne, ":")
			val = strings.TrimPrefix(val, " ")
			switch champ {
			case "event":
				event = val
			case "data":
				data = append(data, val)
			}
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return io.EOF
}

// baseStreaming: where the streaming server is (cached for the session).
func (p *Pont) baseStreaming(ctx context.Context) string {
	a, err := p.api()
	if err != nil {
		return ""
	}
	var inst struct {
		Configuration struct {
			URLs struct {
				Streaming string `json:"streaming"`
			} `json:"urls"`
		} `json:"configuration"`
	}
	if _, err := a.get(ctx, "/api/v2/instance", nil, &inst); err == nil {
		s := inst.Configuration.URLs.Streaming
		s = strings.Replace(s, "wss://", "https://", 1)
		if autoriserHTTP {
			s = strings.Replace(s, "ws://", "http://", 1)
		}
		if strings.HasPrefix(s, "https://") || (autoriserHTTP && strings.HasPrefix(s, "http://")) {
			return strings.TrimRight(s, "/")
		}
	}
	return a.base
}

// flux keeps one stream open as long as the session lives.
func (p *Pont) flux(ctx context.Context, g int, chemin string) {
	attente := 2 * time.Second
	base := ""
	for p.isGen(g) {
		if base == "" {
			base = p.baseStreaming(ctx)
		}
		debut := time.Now()
		err := p.unFlux(ctx, base, chemin)
		if ctx.Err() != nil || !p.isGen(g) {
			return
		}
		if p.authPerdue(err) {
			return
		}
		log.Debug().Str("flux", chemin).Str("err", fmt.Sprint(err)).Msg("flux interrompu")
		if time.Since(debut) > 5*time.Minute {
			attente = 2 * time.Second
		}
		select {
		case <-time.After(attente):
		case <-ctx.Done():
			return
		}
		attente = min(attente*2, 5*time.Minute)
	}
}

func (p *Pont) unFlux(ctx context.Context, base, chemin string) error {
	a, err := p.api()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "GET", base+chemin, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("User-Agent", "Jasette (+https://jasette.net)")
	cli := &http.Client{} // no timeout: the stream stays open
	resp, err := cli.Do(req)
	if err != nil {
		return errors.New(erreurCourte(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return &apiErr{Status: resp.StatusCode, Msg: messageErreur(b)}
	}
	p.fluxOK.Add(1)
	defer p.fluxOK.Add(-1)
	// A stream that says nothing (not even a heartbeat) for 3 minutes is dead.
	vivant := make(chan struct{}, 1)
	ctx2, annule := context.WithCancel(ctx)
	defer annule()
	go func() {
		t := time.NewTimer(3 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-vivant:
				t.Reset(3 * time.Minute)
			case <-t.C:
				resp.Body.Close()
				return
			case <-ctx2.Done():
				return
			}
		}
	}()
	return lireSSE(&lecteurVivant{r: resp.Body, vivant: vivant}, p.evenement)
}

type lecteurVivant struct {
	r      io.Reader
	vivant chan struct{}
}

func (l *lecteurVivant) Read(b []byte) (int, error) {
	n, err := l.r.Read(b)
	if n > 0 {
		select {
		case l.vivant <- struct{}{}:
		default:
		}
	}
	return n, err
}

// evenement: one streaming event.
func (p *Pont) evenement(event, data string) {
	switch event {
	case "conversation":
		var c convM
		if json.Unmarshal([]byte(data), &c) != nil {
			return
		}
		p.convLive(&c)
	case "notification":
		var n notif
		if json.Unmarshal([]byte(data), &n) != nil {
			return
		}
		p.notification(&n)
	case "delete":
		p.statutRetire(strings.Trim(data, `" `))
	case "status.update":
		var s statut
		if json.Unmarshal([]byte(data), &s) != nil || s.Visibility != "direct" {
			return
		}
		p.statutMisAJour(&s)
	}
}

// convLive: a conversation's news (new status, edit, unread).
func (p *Pont) convLive(c *convM) {
	m, changed := p.noterConv(c, true)
	if m != nil {
		emit("message", map[string]any{"item": *m})
	}
	if changed {
		p.emitConv(c.ID, false)
	}
	p.sauverStatuts()
}

// notification: a favourite on one of my statuses becomes a ❤️ reaction.
func (p *Pont) notification(n *notif) {
	if n.Type != "favourite" || n.Status == nil {
		return
	}
	p.mu.Lock()
	conv := p.statConv[n.Status.ID]
	l := p.favoris[n.Status.ID]
	deja := false
	for _, c := range l {
		if c.ID == n.Account.ID {
			deja = true
		}
	}
	if !deja {
		p.favoris[n.Status.ID] = append(l, n.Account)
	}
	if conv == "" {
		p.mu.Unlock()
		return
	}
	m := p.convertir(conv, n.Status)
	p.remember(m)
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
}

func (p *Pont) statutMisAJour(s *statut) {
	p.mu.Lock()
	conv := p.statConv[s.ID]
	if conv == "" {
		p.mu.Unlock()
		return
	}
	m := p.convertir(conv, s)
	p.remember(m)
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
}

func (p *Pont) statutRetire(id string) {
	p.mu.Lock()
	conv := p.statConv[id]
	var m Message
	ok := false
	if old := p.recalled(conv, id); old != nil {
		m, ok = retired(*old), true
		p.remember(m)
	}
	p.mu.Unlock()
	if ok {
		emit("message", map[string]any{"item": m})
	}
}

// sondage: while a stream is down, the list's first page every minute.
func (p *Pont) sondage(ctx context.Context, g int) {
	t := time.NewTicker(intervalleSondage)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-ctx.Done():
			return
		}
		if !p.isGen(g) {
			return
		}
		if p.fluxOK.Load() >= 2 {
			continue
		}
		a, err := p.api()
		if err != nil {
			continue
		}
		var l []convM
		c2, annule := context.WithTimeout(ctx, 45*time.Second)
		_, err = a.get(c2, "/api/v1/conversations", url.Values{"limit": {"20"}}, &l)
		annule()
		if err != nil {
			if p.authPerdue(err) {
				return
			}
			continue
		}
		for i := range l {
			p.convLive(&l[i])
		}
	}
}
