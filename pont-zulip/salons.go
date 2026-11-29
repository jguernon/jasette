package main

// The channel directory (pont-irc/SALONS.md): the organisation's streams.
// serveurs_salons gives the organisation; chercher_salons filters
// GET /api/v1/streams (cached 5 minutes) locally; rejoindre_salon subscribes;
// quitter_salon hides a topic (locally) or unsubscribes from a stream.

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const dureeAnnuaire = 5 * time.Minute

func (p *Pont) serveursSalons(cmd Cmd) {
	p.mu.Lock()
	items := []map[string]any{}
	if p.sf != nil {
		items = append(items, map[string]any{"id": hoteDe(p.sf.Server), "name": firstOf(p.realm, hoteDe(p.sf.Server)), "default": true, "connected": p.ready})
	}
	p.mu.Unlock()
	emit("serveurs_salons", map[string]any{"req": cmd.Req, "items": items})
}

func erreurSalon(where string, cmd Cmd, code string, err error) {
	ev := map[string]any{"where": where, "code": code, "text": err.Error()}
	if cmd.Req != "" {
		ev["req"] = cmd.Req
	}
	if cmd.ID != "" {
		ev["id"] = cmd.ID
	}
	if cmd.Conv != "" {
		ev["conv"] = cmd.Conv
	}
	emit("error", ev)
}

// codeSalon: the SALONS.md code of a Zulip error.
func codeSalon(err error) string {
	var z *zErr
	if errors.As(err, &z) {
		switch {
		case z.Status == http.StatusTooManyRequests:
			return "limite"
		case z.Code == "STREAM_DOES_NOT_EXIST" || strings.Contains(strings.ToLower(z.Msg), "does not exist") || strings.Contains(z.Msg, "Invalid channel") || strings.Contains(z.Msg, "Invalid stream"):
			return "introuvable"
		}
	}
	return "refuse"
}

// streams: the directory, from the cache when it is fresh (force: renew it).
func (p *Pont) streamsAnnuaire(ctx context.Context, force bool) ([]zStream, error) {
	p.mu.Lock()
	if !force && p.annuaire != nil && time.Since(p.annuaireAt) < dureeAnnuaire {
		l := p.annuaire
		p.mu.Unlock()
		return l, nil
	}
	p.mu.Unlock()
	a, err := p.api()
	if err != nil {
		return nil, err
	}
	var r struct {
		Streams []zStream `json:"streams"`
	}
	if err := a.call(ctx, http.MethodGet, "/api/v1/streams", url.Values{
		"include_public": {"true"}, "include_subscribed": {"true"},
	}, &r); err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.annuaire, p.annuaireAt = r.Streams, time.Now()
	p.mu.Unlock()
	return r.Streams, nil
}

func membres(s zStream) int {
	if s.SubscriberCount != nil {
		return *s.SubscriberCount
	}
	return -1
}

func (p *Pont) itemSalon(s zStream) map[string]any { // call with p.mu held
	it := map[string]any{
		"id": "s" + strconv.Itoa(s.ID), "name": s.Name, "members": membres(s),
		"joined": p.streams[s.ID] != nil, "kind": "topic",
		"parent": "s" + strconv.Itoa(s.ID), "parent_name": "#" + s.Name,
	}
	if d := shorten(s.Description, 300); d != "" {
		it["topic"] = d
	}
	if s.InviteOnly {
		it["invite_only"] = true
	}
	return it
}

// filtrerFlux: the streams matching the query, most populated first, then by name.
func filtrerFlux(l []zStream, q string) []zStream {
	lq := plier(strings.TrimPrefix(strings.TrimSpace(q), "#"))
	var out []zStream
	for _, s := range l {
		if lq == "" || strings.Contains(plier(s.Name), lq) || strings.Contains(plier(s.Description), lq) {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if membres(out[i]) != membres(out[j]) {
			return membres(out[i]) > membres(out[j])
		}
		return plier(out[i].Name) < plier(out[j].Name)
	})
	return out
}

func (p *Pont) chercherSalons(cmd Cmd) {
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	defer annule()
	l, err := p.streamsAnnuaire(ctx, false)
	if err != nil {
		code := codeSalon(err)
		if !p.estPret() {
			code = "non_connecte"
		}
		erreurSalon("chercher_salons", cmd, code, err)
		return
	}
	trouves := filtrerFlux(l, cmd.Text)
	limit := int(cmd.Limit)
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)
	debut, _ := strconv.Atoi(cmd.Cursor)
	debut = max(0, min(debut, len(trouves)))
	fin := min(debut+limit, len(trouves))
	items := []map[string]any{}
	p.mu.Lock()
	for _, s := range trouves[debut:fin] {
		items = append(items, p.itemSalon(s))
	}
	server := ""
	if p.sf != nil {
		server = hoteDe(p.sf.Server)
	}
	p.mu.Unlock()
	next := ""
	if fin < len(trouves) {
		next = strconv.Itoa(fin)
	}
	emit("salons", map[string]any{"req": cmd.Req, "query": cmd.Text, "server": server, "items": items,
		"next": next, "total": len(trouves), "partial": false})
}

// rejoindreSalon: subscribing to a stream. Only an existing stream: a
// subscription by name to an unknown stream would create it at Zulip.
func (p *Pont) rejoindreSalon(cmd Cmd) {
	where := "rejoindre_salon"
	a, err := p.api()
	if err != nil {
		erreurSalon(where, cmd, "non_connecte", err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 60*time.Second)
	defer annule()
	id := parseFlux(cmd.ID)
	nom := strings.TrimPrefix(strings.TrimSpace(firstOf(cmd.Name, cmd.Text)), "#")
	if id == 0 && nom == "" && cmd.ID != "" {
		nom = strings.TrimPrefix(strings.TrimSpace(cmd.ID), "#")
	}
	trouver := func(l []zStream) *zStream {
		for i := range l {
			if (id != 0 && l[i].ID == id) || (id == 0 && nom != "" && strings.EqualFold(l[i].Name, nom)) {
				return &l[i]
			}
		}
		return nil
	}
	l, err := p.streamsAnnuaire(ctx, false)
	if err != nil {
		erreurSalon(where, cmd, codeSalon(err), err)
		return
	}
	s := trouver(l)
	if s == nil {
		if l, err = p.streamsAnnuaire(ctx, true); err == nil {
			s = trouver(l)
		}
	}
	if s == nil {
		erreurSalon(where, cmd, "introuvable", errors.New("Zulip : aucun canal de ce nom dans cette organisation"))
		return
	}
	conv := "s" + strconv.Itoa(s.ID)
	p.mu.Lock()
	deja := p.streams[s.ID] != nil
	gen := p.gen
	p.mu.Unlock()
	if !deja {
		var r struct {
			Unauthorized []string `json:"unauthorized"`
		}
		err := a.call(ctx, http.MethodPost, "/api/v1/users/me/subscriptions", url.Values{
			"subscriptions": {jsonParam([]map[string]string{{"name": s.Name}})},
		}, &r)
		if err != nil {
			erreurSalon(where, cmd, codeSalon(err), expliquerEnvoi(err))
			return
		}
		if len(r.Unauthorized) > 0 {
			erreurSalon(where, cmd, "sur_invitation", errors.New("Zulip : ce canal est privé, il faut y être invité"))
			return
		}
		p.mu.Lock()
		if p.streams[s.ID] == nil {
			c := *s
			p.streams[s.ID] = &c
		}
		p.mu.Unlock()
	}
	p.topicsDe(gen, s.ID, false)
	p.mu.Lock()
	var convs []string
	for cid, c := range p.convs {
		if c.stream == s.ID {
			convs = append(convs, cid)
		}
	}
	p.mu.Unlock()
	sort.Strings(convs)
	for _, cid := range convs {
		p.emitConv(cid, false)
	}
	emit("salon_rejoint", map[string]any{"req": cmd.Req, "conv": conv, "id": firstOf(cmd.ID, conv)})
}

// quitterSalon: a topic is hidden here only (until a new message); a
// stream is unsubscribed.
func (p *Pont) quitterSalon(cmd Cmd) {
	where := "quitter_salon"
	conv := cmd.Conv
	if stream, _, _, ok := parseConv(conv); ok && stream != 0 {
		p.mu.Lock()
		c := p.convs[conv]
		if c == nil {
			p.mu.Unlock()
			erreurSalon(where, cmd, "introuvable", errors.New("sujet inconnu"))
			return
		}
		p.masques[conv] = c.recent()
		c.ouvert = false
		m := copieMasques(p.masques)
		p.mu.Unlock()
		saveMasques(m)
		emit("deleted", map[string]any{"conv": conv})
		emit("salon_quitte", map[string]any{"req": cmd.Req, "conv": conv})
		return
	}
	stream := parseFlux(conv)
	if stream == 0 {
		erreurSalon(where, cmd, "introuvable", errors.New("canal Zulip inconnu"))
		return
	}
	a, err := p.api()
	if err != nil {
		erreurSalon(where, cmd, "non_connecte", err)
		return
	}
	p.mu.Lock()
	s := p.streams[stream]
	nom := ""
	if s != nil {
		nom = s.Name
	}
	p.mu.Unlock()
	if s == nil {
		erreurSalon(where, cmd, "introuvable", errors.New("vous n'êtes pas abonné à ce canal Zulip"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 60*time.Second)
	defer annule()
	var r struct {
		NotRemoved []string `json:"not_removed"`
	}
	if err := a.call(ctx, http.MethodDelete, "/api/v1/users/me/subscriptions", url.Values{
		"subscriptions": {jsonParam([]string{nom})},
	}, &r); err != nil {
		erreurSalon(where, cmd, codeSalon(err), expliquerEnvoi(err))
		return
	}
	if len(r.NotRemoved) > 0 {
		erreurSalon(where, cmd, "refuse", errors.New("Zulip n'a pas retiré l'abonnement à ce canal"))
		return
	}
	p.retirerFlux(stream)
	emit("salon_quitte", map[string]any{"req": cmd.Req, "conv": conv})
}
