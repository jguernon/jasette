package main

// Contacts' online presence (PROTOCOLE.md, §5.10).
//
// « Afficher qui est en ligne » (Show who's online) setting: JASETTE_PRESENCE=1 at launch,
// then the command {"cmd":"presence","on":true|false}. Disabled (or absent),
// the bridge does nothing with it: no subscription, and the device stays
// « unavailable » outside moments of activity (the phone keeps its
// notifications). Enabled, the device declares itself « available » permanently
// (WhatsApp only passes on others' presence to an available device) and
// subscribes to the presence of the 50 most recent one-to-one conversations,
// on each connection (a subscription doesn't survive a disconnect).
//
// Ids: conversations are filed under the number (…@s.whatsapp.net)
// when known (canonical), and WhatsApp increasingly refers to
// people by their LID (…@lid). The subscription targets the LID when
// known (like WhatsApp Web, and whatsmeow stores the « tctoken » privacy
// token attached to the request under the LID), otherwise the number;
// received presence is mapped back to the number (canonical) to find the
// conversation. Without a token, WhatsApp may ignore the request: the log
// counts subscriptions with and without a token.

import (
	"cmp"
	"context"
	"errors"
	"os"
	"slices"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// How many one-to-one conversations to follow.
const presenceMax = 50

func presenceEnv() bool { return os.Getenv("JASETTE_PRESENCE") == "1" }

// Log counters (under p.mu): presences received since the last
// summary, and how many didn't find their conversation.
type presenceStats struct {
	premiere   bool
	recues     int
	sansConv   int
	lidSeul    int // LID with no known number
	depuis     time.Time
	dispoOK    bool // the last « available » declaration succeeded
	dispoEchec error
}

// setPresence: the « presence » command.
func (p *Pont) setPresence(on bool) {
	p.mu.Lock()
	was := p.presenceOn
	p.presenceOn = on
	cli := p.cli
	ready := p.ready
	if !on {
		p.subscribed = map[string]bool{}
	}
	p.mu.Unlock()
	if was == on || cli == nil || !ready {
		return
	}
	if on {
		p.presenceUp(cli)
	} else {
		// No more presence: the phone gets its notifications back.
		p.mu.Lock()
		p.online = false
		p.mu.Unlock()
		_ = cli.SendPresence(context.WithoutCancel(p.ctx), types.PresenceUnavailable)
	}
}

// presenceUp: declare ourselves available and subscribe to recent conversations.
// After each connection (subscriptions don't survive a disconnect).
func (p *Pont) presenceUp(cli *whatsmeow.Client) {
	p.mu.Lock()
	p.online = true
	p.lastActive = time.Now()
	p.subscribed = map[string]bool{}
	p.mu.Unlock()
	err := cli.SendPresence(context.WithoutCancel(p.ctx), types.PresenceAvailable)
	p.mu.Lock()
	p.pstats.dispoOK, p.pstats.dispoEchec = err == nil, err
	p.mu.Unlock()
	if err != nil {
		// Without « available », WhatsApp sends nobody's presence.
		msg := "présence WhatsApp : impossible de se déclarer disponible, aucune présence ne viendra"
		if errors.Is(err, whatsmeow.ErrNoPushName) {
			msg += " (nom de profil pas encore reçu : nouvel essai à sa réception)"
		}
		log.Warn().Err(err).Msg(msg)
	} else {
		log.Info().Msg("présence WhatsApp : appareil déclaré disponible")
	}
	p.subscribeRecent(cli)
}

// presenceNomRecu: the profile name just arrived; if the « available »
// declaration had failed for lack of a name, redo it.
func (p *Pont) presenceNomRecu(cli *whatsmeow.Client) {
	p.mu.Lock()
	refaire := p.presenceOn && p.ready && !p.pstats.dispoOK && errors.Is(p.pstats.dispoEchec, whatsmeow.ErrNoPushName)
	p.mu.Unlock()
	if refaire {
		p.presenceUp(cli)
	}
}

// subscribeRecent subscribes to the most recent one-to-one conversations
// not yet subscribed.
func (p *Pont) subscribeRecent(cli *whatsmeow.Client) {
	p.mu.Lock()
	if !p.presenceOn {
		p.mu.Unlock()
		return
	}
	type c struct {
		jid string
		t   int64
	}
	var all []c
	for id, cv := range p.convs {
		if cv.Group || cv.Hidden || p.isMe(cli, id) {
			continue
		}
		all = append(all, c{id, max(cv.LastTime, cv.LastActivity)})
	}
	slices.SortFunc(all, func(a, b c) int { return cmp.Compare(b.t, a.t) })
	if len(all) > presenceMax {
		all = all[:presenceMax]
	}
	var todo []types.JID
	for _, x := range all {
		if p.subscribed[x.jid] {
			continue
		}
		j, err := types.ParseJID(x.jid)
		if err != nil || j.Server != types.DefaultUserServer && j.Server != types.HiddenUserServer {
			continue
		}
		p.subscribed[x.jid] = true
		todo = append(todo, j)
	}
	p.mu.Unlock()
	var nLID, nJeton, nEchecs int
	for _, j := range todo {
		cible := p.presenceCible(cli, j)
		if cible.Server == types.HiddenUserServer {
			nLID++
		}
		if tok, err := cli.Store.PrivacyTokens.GetPrivacyToken(p.ctx, cible); err == nil && tok != nil && len(tok.Token) > 0 {
			nJeton++
		}
		ctx, annule := context.WithTimeout(p.ctx, 15*time.Second)
		if err := cli.SubscribePresence(ctx, cible); err != nil {
			nEchecs++
			log.Debug().Err(err).Msg("abonnement à la présence")
		}
		annule()
	}
	if len(todo) > 0 {
		log.Info().Int("contacts", len(todo)).Int("par_lid", nLID).Int("avec_jeton", nJeton).Int("échecs", nEchecs).Msg("abonné à la présence")
	}
}

// presenceCible: the person's LID if known, otherwise their JID.
func (p *Pont) presenceCible(cli *whatsmeow.Client, j types.JID) types.JID {
	if j.Server != types.DefaultUserServer {
		return j
	}
	lid, err := cli.Store.LIDs.GetLIDForPN(p.ctx, j)
	if err != nil || lid.IsEmpty() {
		return j
	}
	return lid.ToNonAD()
}

// handlePresence: a contact went online or offline.
func (p *Pont) handlePresence(cli *whatsmeow.Client, evt *events.Presence) {
	p.mu.Lock()
	on := p.presenceOn
	p.mu.Unlock()
	if !on {
		return
	}
	jid := p.canon(cli, evt.From)
	if skipChat(jid) || jid.Server == types.GroupServer {
		return
	}
	conv := jid.String()
	p.mu.Lock()
	cv := p.convs[conv]
	me := p.isMe(cli, conv)
	p.presenceCompter(jid, cv != nil && !cv.Group)
	p.mu.Unlock()
	if cv == nil || cv.Group || me {
		return
	}
	emit("presence", map[string]any{"item": presenceItem(conv, evt)})
}

// presenceItem: the event's item (conv = user = the conversation).
func presenceItem(conv string, evt *events.Presence) map[string]any {
	var last int64
	if !evt.LastSeen.IsZero() {
		last = evt.LastSeen.UnixMilli()
	}
	if !evt.Unavailable {
		last = time.Now().UnixMilli()
	}
	return map[string]any{"conv": conv, "user": conv, "online": !evt.Unavailable, "last_active": last}
}

// presenceCompter: the log, with no private content. Call with p.mu held.
func (p *Pont) presenceCompter(jid types.JID, rattache bool) {
	s := &p.pstats
	s.recues++
	if !rattache {
		s.sansConv++
		if jid.Server == types.HiddenUserServer {
			s.lidSeul++
		}
	}
	if !s.premiere {
		s.premiere = true
		s.depuis = time.Now()
		log.Info().Bool("rattachée", rattache).Bool("lid", jid.Server == types.HiddenUserServer).Msg("présence WhatsApp reçue (première fois)")
		return
	}
	if time.Since(s.depuis) >= time.Hour {
		log.Info().Int("reçues", s.recues).Int("sans_conversation", s.sansConv).Int("lid_sans_numéro", s.lidSeul).Msg("présence WhatsApp : bilan de l'heure")
		s.recues, s.sansConv, s.lidSeul, s.depuis = 0, 0, 0, time.Now()
	}
}
