package main

// The live feed: threads.com's « lightspeed » socket (messages, reactions,
// edits, removals, read marks, conversation changes). Nothing is sent back.

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/instameow/mdCoreSync"
	"go.mau.fi/mautrix-meta/pkg/messagix/dgw"
)

// agePosition: older than that, Threads no longer replays the changes: the
// inbox is read again (like the page does).
const agePosition = 12 * time.Hour

// errInstantane: Threads asks to read the inbox again.
var errInstantane = errors.New("liste à relire")

// attenteDirect: the pause before reconnecting (tests shorten it).
var attenteDirect = func(echecs int) time.Duration {
	d := min(time.Second<<min(echecs, 7), 2*time.Minute)
	return d + time.Duration(rand.Int64N(int64(d/2)+1))
}

// boucleDirect: the inbox, then the live feed, again and again until the
// session ends. Between two connections, Threads replays what was missed.
func (p *Pont) boucleDirect(ctx context.Context, gen int) {
	echecs := 0
	for ctx.Err() == nil && p.courant(gen) {
		p.mu.Lock()
		relire := !p.pret || p.seq == 0 || time.Since(p.instantane) > agePosition
		p.mu.Unlock()
		var err error
		abonne := false
		if relire {
			err = p.synchro(ctx, gen)
		}
		if err == nil {
			err = p.unDirect(ctx, gen, echecs, func() { abonne = true })
		}
		if ctx.Err() != nil || !p.courant(gen) {
			return
		}
		if abonne {
			echecs = 0
		}
		if dgw.IsUnauthorized(err) || (err != nil && strings.Contains(err.Error(), "status code 401")) {
			// The page says whether the session is over.
			if cli, _, e := p.client(); e == nil {
				if _, e = cli.amorcer(ctx); e != nil {
					err = e
				}
			}
		}
		if finDeSession(err) {
			p.sessionPerdue(gen, err)
			return
		}
		p.mu.Lock()
		if errors.Is(err, errInstantane) {
			p.seq = 0
		}
		echecs++
		// A single drop is ordinary (Meta moves its servers): said only when
		// it lasts.
		annonce := p.pret && !p.coupe && echecs > 2
		p.coupe = p.coupe || annonce
		p.mu.Unlock()
		log.Info().Str("raison", erreurCourte(err)).Int("essai", echecs).Msg("direct : coupé, reprise")
		if annonce {
			emitState("reconnecting")
		}
		select {
		case <-ctx.Done():
		case <-time.After(attenteDirect(echecs)):
		}
	}
}

func (p *Pont) unDirect(ctx context.Context, gen, echecs int, abonne func()) error {
	cli, g, err := p.client()
	if err != nil || g != gen {
		return err
	}
	p.mu.Lock()
	seq, t := p.seq, p.instantane.UnixMilli()
	p.mu.Unlock()
	return cli.direct(ctx, seq, t, echecs, func(op *mdCoreSync.Operation) error {
		if !p.courant(gen) {
			return context.Canceled
		}
		switch o := op.Operation.(type) {
		case *mdCoreSync.Operation_Subscribe:
			abonne()
			p.mu.Lock()
			revient := p.coupe
			p.coupe = false
			p.mu.Unlock()
			if revient {
				emitState("ready")
			}
			log.Info().Msg("direct : en marche")
		case *mdCoreSync.Operation_Resnapshot:
			return errInstantane
		case *mdCoreSync.Operation_Failure:
			return errors.New("Threads interrompt la synchronisation")
		case *mdCoreSync.Operation_Delta:
			l, err := lireDeltas(o.Delta.GetDelta())
			if err != nil {
				// Unreadable once, unreadable always: read the inbox again
				// rather than replaying it forever.
				log.Warn().Msg("direct : changements illisibles")
				return errInstantane
			}
			for _, d := range l {
				p.changement(d)
			}
		}
		return nil
	})
}

// changement: one change from the live feed, in order (an older one is
// ignored).
func (p *Pont) changement(d *thDelta) {
	p.mu.Lock()
	if int64(d.Seq) < p.seq {
		p.mu.Unlock()
		return
	}
	p.seq, p.instantane = int64(d.Seq), time.Now()
	p.mu.Unlock()
	if d.NonJoint { // a public chat only looked at, not mine
		return
	}
	id := string(d.Fil)
	if id == "" && d.Message != nil && d.Message.Micg != nil {
		id = string(d.Message.Micg.Fil)
	}
	if id == "" {
		return
	}
	switch strings.TrimPrefix(d.Typename, "SlideUQPP") {
	case "NewMessage", "NewRavenMessage", "AdminTextMessage":
		p.messageDirect(id, d.Message)
	case "ParticipantLeftGroupThread", "ParticipantsAddedToGroupThread":
		p.messageDirect(id, d.Message)
		p.completer(id)
	case "CreateReaction", "DeleteReaction":
		if d.Reaction != nil {
			p.changerMessage(id, string(d.MessageID), func(c *conv, m Message) Message {
				m.Reactions = poserReaction(m.Reactions, reactionDe(*d.Reaction, p.moi, p.nomDe(c)), strings.HasSuffix(d.Typename, "CreateReaction"))
				return m
			})
		}
	case "DeleteMessage":
		p.changerMessage(id, string(d.MessageID), func(_ *conv, m Message) Message { return retire(m) })
	case "EditMessage":
		if d.Edition != nil {
			p.changerMessage(id, string(d.MessageID), func(_ *conv, m Message) Message { return modifie(m, d.Edition.Corps) })
		}
	case "ReadReceipt":
		if d.Recu != nil {
			p.recu(id, string(d.Recu.Qui), int64(d.Recu.Jusquau))
		}
	case "MarkRead", "MarkUnread":
		p.changerConv(id, func(c *conv) { c.Unread = strings.HasSuffix(d.Typename, "MarkUnread") })
	case "ThreadName":
		p.changerConv(id, func(c *conv) { c.Titre = d.Nom })
	case "ThreadImage":
		if d.Image != nil {
			p.changerConv(id, func(c *conv) { c.Photo = firstOf(d.Image.URI, d.Image.URL) })
			go p.fetchAvatars([]Conversation{{ID: id}})
		}
	case "UpdateThreadFolder":
		p.changerConv(id, func(c *conv) { c.Dossier = d.Dossier })
	case "DeleteThread":
		p.supprimee(id)
	}
}

// messageDirect: a new message.
func (p *Pont) messageDirect(id string, n *thNoeudMsg) {
	if n == nil || n.Micg == nil || (n.Micg.Contenu != nil && n.Micg.Contenu.Cache) {
		return
	}
	p.mu.Lock()
	c := p.convs[id]
	inconnue := c == nil
	if inconnue {
		// Its people and name come right after; meanwhile, the author's.
		c = &conv{ID: id}
		if a := n.Micg.Auteur; a != nil && !p.moi[string(n.Micg.De)] {
			c.Membres = []personne{{ID: firstOf(string(n.Micg.De), string(a.ID)), Nom: nomPersonne(a), Pseudo: a.Pseudo, Photo: a.Photo}}
		}
		p.convs[id] = c
	}
	m := convertir(n, id, p.moi, p.nomDe(c))
	if m.ID == "" {
		p.mu.Unlock()
		return
	}
	neuf := p.trouver(id, m.ID) == nil
	if m.FromMe {
		// The echo of a message sent from here: the same tmp_id.
		m.TmpID = p.echo(id, string(n.Micg.OTID))
	}
	m = p.remember(m)
	p.noteLast(c, m)
	if neuf && !m.FromMe && m.Kind != "admin" {
		c.Unread = true
		c.Ignoree = false // a new message brings a hidden conversation back
	}
	if m.FromMe {
		c.Unread = false
	}
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
	p.emitConv(id)
	if inconnue {
		p.completer(id)
	}
	if !m.FromMe {
		go p.auteursDe(id, []Message{m})
	}
}

// echo: the tmp_id of a message sent from here, by its sending number. Call
// with p.mu held.
func (p *Pont) echo(conv, numero string) string {
	tmp := ""
	var reste []envoi
	for _, e := range p.envois[conv] {
		if numero != "" && e.numero == numero {
			tmp = e.tmp
		} else if time.Since(e.quand) < 5*time.Minute {
			reste = append(reste, e)
		}
	}
	p.envois[conv] = reste
	return tmp
}

// changerMessage: a known message changes (unknown: nothing, its page will
// say).
func (p *Pont) changerMessage(cid, id string, f func(*conv, Message) Message) {
	p.mu.Lock()
	c, m := p.convs[cid], p.trouver(cid, id)
	if c == nil || m == nil {
		p.mu.Unlock()
		return
	}
	*m = f(c, *m)
	out := *m
	dernier := c.LastID == id
	if dernier {
		p.noteLast(c, out)
	}
	p.mu.Unlock()
	emit("message", map[string]any{"item": out})
	if dernier {
		p.emitConv(cid)
	}
}

func (p *Pont) changerConv(id string, f func(*conv)) {
	p.mu.Lock()
	c := p.convs[id]
	if c == nil {
		p.mu.Unlock()
		p.completer(id)
		return
	}
	f(c)
	p.sale = true
	p.mu.Unlock()
	p.emitConv(id)
}

// recu: a read mark: mine (read elsewhere), or someone else's.
func (p *Pont) recu(cid, qui string, jusquau int64) {
	p.mu.Lock()
	c := p.convs[cid]
	if c == nil {
		p.mu.Unlock()
		return
	}
	if p.moi[qui] {
		lu := c.Unread && jusquau >= c.Time
		p.mu.Unlock()
		if lu {
			p.changerConv(cid, func(c *conv) { c.Unread = false })
		}
		return
	}
	l := p.luPar(c, qui, jusquau)
	p.mu.Unlock()
	for _, m := range l {
		emit("message", map[string]any{"item": m})
	}
}

// supprimee: the conversation no longer exists at Threads.
func (p *Pont) supprimee(id string) {
	p.mu.Lock()
	_, connue := p.convs[id]
	delete(p.convs, id)
	delete(p.msgs, id)
	delete(p.prev, id)
	p.sale = true
	p.mu.Unlock()
	if connue {
		emit("deleted", map[string]any{"conv": id})
	}
}
