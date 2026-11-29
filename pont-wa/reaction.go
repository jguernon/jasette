package main

// Reactions sent from here (« react » command): only one per person
// per message; an empty emoji removes mine.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/types"
)

// My current reaction on a message ("" if there is none).
func myReaction(l []Reaction) string {
	for _, r := range l {
		if r.FromMe {
			return r.Emoji
		}
	}
	return ""
}

// Replaces my reaction (all those marked « me », whatever
// identifier they arrived under).
func setMyReaction(l []Reaction, actor, emoji string) []Reaction {
	out := make([]Reaction, 0, len(l)+1)
	for _, r := range l {
		if !r.FromMe && r.Actor != actor {
			out = append(out, r)
		}
	}
	if emoji != "" {
		out = append(out, Reaction{Emoji: emoji, Actor: actor, FromMe: true})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Two identical reaction lists (ignoring the displayed names)?
func sameReactions(a, b []Reaction) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Emoji != b[i].Emoji || a[i].Actor != b[i].Actor || a[i].FromMe != b[i].FromMe {
			return false
		}
	}
	return true
}

// Announces a message to the UI, unconditionally.
func (p *Pont) emitNow(r *msgRow) {
	p.mu.Lock()
	out := p.msgOut(r)
	p.mu.Unlock()
	emit("message", map[string]any{"item": out})
}

func reactErr(cmd Cmd, err error) {
	log.Warn().Err(err).Str("fil", cmd.Conv).Str("msg", cmd.ID).Msg("réaction")
	emit("error", map[string]any{"where": "react", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
}

func (p *Pont) sendReaction(cmd Cmd) {
	p.activity()
	emoji := strings.TrimSpace(cmd.Emoji)
	cli, err := p.readyClient()
	if err != nil {
		reactErr(cmd, err)
		return
	}
	r := p.getMsg(cmd.ID)
	if r == nil || strings.HasPrefix(r.ID, "tmp_") {
		reactErr(cmd, fmt.Errorf("message inconnu : %s", cmd.ID))
		return
	}
	conv := r.Conv
	if cmd.Conv != "" && cmd.Conv != conv {
		reactErr(cmd, errors.New("le message n'est pas dans cette conversation"))
		return
	}
	chat, err := types.ParseJID(conv)
	if err != nil {
		reactErr(cmd, fmt.Errorf("conversation illisible : %s", conv))
		return
	}
	me := cli.Store.ID.ToNonAD()
	old := myReaction(r.Reactions)
	if old == emoji {
		p.emitNow(r)
		return
	}
	// The sender of the target message (me for my messages).
	sender := me
	if !r.FromMe {
		if sender, err = types.ParseJID(r.SenderJID); err != nil || r.SenderJID == "" {
			sender = chat // one-to-one conversation: the other person
		}
	}

	// Shown right away; restored as before if WhatsApp refuses.
	r.Reactions = setMyReaction(r.Reactions, me.String(), emoji)
	p.putMsg(r)
	p.emitNow(r)

	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	// An empty emoji removes the reaction; another replaces the old one.
	_, err = cli.SendMessage(ctx, chat, cli.BuildReaction(chat, sender, r.ID, emoji))
	if err != nil {
		if cur := p.getMsg(r.ID); cur != nil {
			cur.Reactions = setMyReaction(cur.Reactions, me.String(), old)
			p.putMsg(cur)
			p.emitNow(cur)
		}
		reactErr(cmd, fmt.Errorf("WhatsApp : %w", err))
	}
}

// Adds someone to the list of those who have read one of my messages (groups).
func addReader(l []string, who string) ([]string, bool) {
	if who == "" {
		return l, false
	}
	for _, x := range l {
		if x == who {
			return l, false
		}
	}
	return append(l, who), true
}
