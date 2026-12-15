package main

// What arrives on its own: the website's socket (messages, reactions, removed
// messages, « écrit » (typing), read), and, while it is down, the list reread
// from time to time.

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"math/rand/v2"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/coder/websocket"
)

const (
	battement     = 15 * time.Second // the website's « hi »
	sondageCoupe  = 40 * time.Second // the list, without the socket
	sondageDirect = 5 * time.Minute  // and with it, to miss nothing
	maxTrame      = 4 << 20
	maxDecompacte = 16 << 20
)

// ---- Message rows, wherever they come from ----

// recevoir: rows from the list, the feed or the socket, applied in order.
// depart: the first sync (nothing is announced, nothing becomes unread).
func (p *Pont) recevoir(ctx context.Context, gen int, cli *client, l []ligne, depart bool) {
	if !depart {
		// Names first: a message from a stranger would show without one.
		if ids := p.inconnus(l); len(ids) > 0 {
			c, annule := context.WithTimeout(ctx, 10*time.Second)
			p.chargerGens(c, gen, cli, ids)
			annule()
		}
	}
	l = append([]ligne(nil), l...)
	sort.SliceStable(l, func(i, j int) bool { return l[i].Rang < l[j].Rang })
	var sortants []Message
	var touchees []string
	toucher := func(id string) {
		for _, t := range touchees {
			if t == id {
				return
			}
		}
		touchees = append(touchees, id)
	}
	p.mu.Lock()
	if p.gen != gen {
		p.mu.Unlock()
		return
	}
	for _, lg := range l {
		m, chg := p.appliquerLigne(lg, depart)
		if chg {
			toucher(lg.Conv)
			sortants = append(sortants, m)
		}
	}
	annoncer := p.pret && !depart
	p.mu.Unlock()
	if !annoncer {
		return
	}
	for _, m := range sortants {
		emit("message", map[string]any{"item": m})
	}
	for _, id := range touchees {
		p.emitConv(id)
	}
	if len(sortants) > 0 {
		go p.auteursDe(sortants)
		go p.avatarsDe(touchees)
	}
}

// appliquerLigne: a row in memory; the message to announce, if it changes
// something. Call with p.mu held.
func (p *Pont) appliquerLigne(lg ligne, depart bool) (Message, bool) {
	sorte, id, mods := lg.sens()
	switch sorte {
	case ligneReaction:
		o := p.trouver(lg.Conv, id)
		if o == nil || o.Kind == "admin" {
			return Message{}, false
		}
		avant := o.Reactions
		for _, m := range mods {
			o.Reactions = changerReaction(o.Reactions, m, p.me, p.nomDe)
		}
		// The socket then the feed: the same change comes twice.
		return *o, !memesReactions(avant, o.Reactions)
	case ligneRetrait, ligneRetiree:
		o := p.trouver(lg.Conv, id)
		if o == nil || o.Kind == "admin" {
			return Message{}, false
		}
		*o = retire(*o)
		if c := p.convs[lg.Conv]; c != nil && c.LastID == id {
			p.noteLast(c, *o)
		}
		return *o, true
	case ligneMessage:
	default:
		return Message{}, false
	}
	c := p.convDe(lg.Conv, lg.Court)
	if o := p.trouver(lg.Conv, lg.ID); o != nil {
		// Already there (sent from here, or the socket then the list).
		o.rang = max(o.rang, lg.Rang)
		c.Rang = max(c.Rang, lg.Rang)
		return Message{}, false
	}
	p.ajouterMembre(c, lg.De)
	m := convertir(lg, p.me, p.nomDe)
	if e, ok := p.envois[lg.Tags["s:client_message_id"]]; ok && m.FromMe {
		m.TmpID = e.tmp
	}
	neuf := m.rang > c.Rang
	p.remember(m)
	p.noteLast(c, m)
	if neuf && !depart {
		c.Unread = !m.FromMe
	}
	// An old message seen for the first time isn't news.
	return m, neuf || time.Since(time.UnixMilli(m.Time)) < 10*time.Minute
}

// ---- The socket ----

// adresseDirect: the socket's address, "" without the window's « web id » or
// the ttwid cookie. The key is the website's public formula (matrix-tiktok,
// MIT): it identifies the browser, it isn't a signature.
func (c *client) adresseDirect() string {
	ttwid := c.cookie("ttwid")
	if c.fen.Wid == "" || ttwid == "" {
		return ""
	}
	if v, err := url.QueryUnescape(ttwid); err == nil {
		ttwid = v
	}
	cle := md5.Sum([]byte("9e1bd35ec9db7b8d846de66ed140b1ad9" + c.fen.Wid + "f8a69f1719916z"))
	return c.direct + "?" + url.Values{
		"device_platform": {"web"}, "version_code": {"fws_1.0.0"}, "access_key": {hex.EncodeToString(cle[:])},
		"fpid": {"9"}, "aid": {"1459"}, "ttwid": {ttwid}, "xsack": {"1"}, "xaack": {"1"}, "xsqos": {"0"},
	}.Encode()
}

// boucleDirect: the socket, opened again when it drops.
func (p *Pont) boucleDirect(ctx context.Context, gen int, cli *client) {
	if cli.adresseDirect() == "" {
		log.Info().Msg("direct : pas d'identifiant de navigateur, la liste sera relue de temps en temps")
		return
	}
	attente := 5 * time.Second
	for ctx.Err() == nil {
		debut := time.Now()
		err := p.ecouter(ctx, gen, cli)
		p.mu.Lock()
		if p.gen == gen {
			p.enDirect = false
		}
		p.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
		if time.Since(debut) > time.Minute {
			attente = 5 * time.Second
		}
		log.Info().Str("raison", err.Error()).Dur("reprise", attente).Msg("direct : coupé")
		select {
		case <-ctx.Done():
			return
		case <-time.After(attente + rand.N(attente/4)):
		}
		attente = min(2*attente, 10*time.Minute)
	}
}

// ecouter: one connection, until it drops.
func (p *Pont) ecouter(ctx context.Context, gen int, cli *client) error {
	ctx, annule := context.WithCancel(ctx)
	defer annule()
	cctx, fin := context.WithTimeout(ctx, 30*time.Second)
	ws, resp, err := websocket.Dial(cctx, cli.adresseDirect(), &websocket.DialOptions{
		HTTPClient: &http.Client{Transport: cli.http.Transport, CheckRedirect: cli.http.CheckRedirect},
		HTTPHeader: http.Header{"Cookie": {cli.enteteCookies()}, "User-Agent": {cli.agent()}, "Origin": {hoteWeb}},
	})
	fin()
	if err != nil {
		// Without the error itself: it carries the address.
		if resp != nil {
			return &errHTTP{resp.StatusCode}
		}
		return errors.New("réseau")
	}
	defer ws.CloseNow()
	ws.SetReadLimit(maxTrame)
	p.mu.Lock()
	if p.gen != gen {
		p.mu.Unlock()
		return errors.New("session remplacée")
	}
	p.enDirect = true
	// What came in while the socket was down: the poll reads it now.
	p.derniere = time.Time{}
	p.mu.Unlock()
	log.Info().Msg("direct : branché")
	go func() {
		for ws.Write(ctx, websocket.MessageText, []byte("hi")) == nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(battement):
			}
		}
		annule()
	}()
	for {
		// The server answers each « hi »: silence means a dead connection.
		lctx, f := context.WithTimeout(ctx, 5*battement)
		typ, b, err := ws.Read(lctx)
		f()
		if err != nil {
			if c := websocket.CloseStatus(err); c != -1 {
				return errors.New("fermé par TikTok (" + c.String() + ")")
			}
			return errors.New("connexion perdue")
		}
		if typ == websocket.MessageBinary {
			p.trame(ctx, gen, cli, b)
		}
	}
}

// trame: a binary frame of the socket.
func (p *Pont) trame(ctx context.Context, gen int, cli *client, b []byte) {
	ext, err := lireChamps(b)
	if err != nil {
		log.Debug().Int("octets", len(b)).Msg("direct : trame illisible")
		return
	}
	charge := ext.octets(8)
	if ext.s(6) == "__lz4" {
		if charge, err = lz4Bloc(charge, maxDecompacte); err != nil {
			log.Info().Msg("direct : trame compressée illisible")
			return
		}
	}
	if len(charge) == 0 {
		return // heartbeat
	}
	env, err := lireChamps(charge)
	if err != nil {
		return
	}
	cmds := env.m(6)
	switch env.u(1) {
	case 500: // a message, a reaction, a removal
		e := cmds.m(500)
		lg := lireLigne(e.m(5))
		lg.Conv = firstOf(e.s(2), lg.Conv)
		if lg.Conv != "" && lg.ID != "" {
			p.recevoir(ctx, gen, cli, []ligne{lg}, false)
		}
	case 501:
		e := cmds.m(501)
		p.vu(e.s(1), e.id(5), e.id(6))
	case 510:
		e := cmds.m(510)
		p.ecrit(e.s(2), e.id(1))
	case 705: // reactions
		e := cmds.m(705)
		lg := ligne{Conv: e.s(1), Tags: lireTags(e.l(6))}
		if s, _, _ := lg.sens(); s == ligneReaction && lg.Conv != "" {
			p.recevoir(ctx, gen, cli, []ligne{lg}, false)
		}
	}
}

// ecrit: someone is typing (no end: the client forgets it after a few seconds).
func (p *Pont) ecrit(cid, qui string) {
	p.mu.Lock()
	c := p.convs[cid]
	nom := p.nomDe(qui)
	moi := p.me
	p.mu.Unlock()
	if c == nil || qui == "" || qui == moi {
		return
	}
	ev := map[string]any{"conv": cid, "on": true}
	if nom != "" {
		ev["name"] = nom
	}
	emit("typing", ev)
}

// vu: a read receipt. Mine (read elsewhere): the conversation is read.
// Someone else's: my messages up to there become « lu » (read), or their name
// joins the readers (group).
func (p *Pont) vu(cid, qui, mid string) {
	p.mu.Lock()
	c := p.convs[cid]
	if c == nil || qui == "" {
		p.mu.Unlock()
		return
	}
	var aEmettre []Message
	if qui == p.me {
		chg := c.Unread
		c.Unread = false
		p.sale = p.sale || chg
		p.mu.Unlock()
		if chg {
			p.emitConv(cid)
		}
		return
	}
	if cible := p.trouver(cid, mid); cible != nil {
		l := p.msgs[cid]
		nom := p.nomDe(qui)
		for i := len(l) - 1; i >= 0 && len(aEmettre) < 30; i-- {
			if !l[i].FromMe || l[i].Time > cible.Time || l[i].Kind == "admin" {
				continue
			}
			if !c.Groupe {
				if l[i].Status == "OUTGOING_READ" {
					break
				}
				l[i].Status = "OUTGOING_READ"
				aEmettre = append(aEmettre, l[i])
				continue
			}
			if nom != "" && !contient(l[i].ReadBy, nom) {
				l[i].ReadBy = append(append([]string(nil), l[i].ReadBy...), nom)
				aEmettre = append(aEmettre, l[i])
			}
			break
		}
	}
	p.mu.Unlock()
	for _, m := range aEmettre {
		emit("message", map[string]any{"item": m})
	}
}

func contient(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// ---- Rereading the list ----

func (p *Pont) boucleSondage(ctx context.Context, gen int, cli *client) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(5*time.Second + rand.N(5*time.Second)):
		}
		p.mu.Lock()
		if p.gen != gen {
			p.mu.Unlock()
			return
		}
		pause := sondageCoupe
		if p.enDirect {
			pause = sondageDirect
		}
		du := time.Since(p.derniere) > pause
		p.mu.Unlock()
		if du && !p.sonder(ctx, gen, cli) {
			return
		}
	}
}

// sonder: what's new since last time. False: the session is over.
func (p *Pont) sonder(ctx context.Context, gen int, cli *client) bool {
	p.mu.Lock()
	p.sondages++
	// The feed has everything in one request; the list now and then, in case.
	liste := p.filRefus || p.sondages%5 == 0
	p.mu.Unlock()
	cctx, annule := context.WithTimeout(ctx, 2*time.Minute)
	defer annule()
	var err error
	if liste || !p.lireFil(cctx, gen, cli, false) {
		err = p.lireBoite(cctx, gen, cli, false)
	}
	if ctx.Err() != nil {
		return false
	}
	if err != nil && p.echouer(cctx, gen, cli, err) {
		return false
	}
	p.mu.Lock()
	if p.gen != gen {
		p.mu.Unlock()
		return false
	}
	p.derniere = time.Now()
	if err != nil {
		// Failed: wait twice as long before the next one.
		p.derniere = p.derniere.Add(sondageCoupe)
	}
	etat := ""
	coupe := err != nil && !p.enDirect
	if coupe != p.coupe {
		p.coupe = coupe
		etat = "ready"
		if coupe {
			etat = "reconnecting"
		}
	}
	p.mu.Unlock()
	if err != nil {
		log.Info().Str("err", err.Error()).Msg("liste : relecture ratée")
	}
	if etat != "" {
		emitState(etat)
	}
	return true
}
