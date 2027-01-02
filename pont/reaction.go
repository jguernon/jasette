package main

// Google Messages (RCS) reactions: those received with each message
// (libgm resends the whole message when they change, so the « message »
// event is re-emitted on its own), and the « react » command (only one
// reaction per person and per message; an empty emoji removes mine).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
)

type Reaction struct {
	Emoji  string `json:"emoji"`
	Sender string `json:"sender"`
	FromMe bool   `json:"from_me"`
	// The participant's id at Google Messages.
	Actor string `json:"actor"`
}

// Keeps the last known state of a message (for « react »). Call with p.mu held.
func (p *Pont) keepMsg(m *gmproto.Message) {
	if m.GetMessageID() == "" || removedMessage(m) {
		return
	}
	if len(p.msgs) > 20000 {
		clear(p.msgs)
	}
	p.msgs[m.GetMessageID()] = m
}

// The quoted reply for a send's reply_to: only for a known RCS message of
// the same conversation (Google Messages has no replies to SMS/MMS, like
// mautrix-gmessages). Unknown id: nil, the message goes out without a quote.
func (p *Pont) replyPayload(cmd Cmd) *gmproto.ReplyPayload {
	if cmd.ReplyTo == "" {
		return nil
	}
	p.mu.Lock()
	m := p.msgs[cmd.ReplyTo]
	p.mu.Unlock()
	r := replyFor(m, cmd.Conv)
	log.Info().Str("reply_to", cmd.ReplyTo).Bool("connu", m != nil).Int64("type", m.GetType()).Bool("cite", r != nil).Msg("envoi d'une réponse")
	return r
}

func replyFor(m *gmproto.Message, conv string) *gmproto.ReplyPayload {
	if m == nil || m.GetConversationID() != conv {
		return nil
	}
	switch m.GetType() {
	case 1, 2, 3: // SMS, MMS
		return nil
	}
	return &gmproto.ReplyPayload{MessageID: m.GetMessageID()}
}

// My participant ids in a conversation.
func myIDs(conv *gmproto.Conversation) []string {
	var ids []string
	if id := conv.GetDefaultOutgoingID(); id != "" {
		ids = append(ids, id)
	}
	for _, part := range conv.GetParticipants() {
		if id := part.GetID().GetParticipantID(); part.GetIsMe() && id != "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// A reaction's emoji, as the mautrix bridge does ("" if we can't display it).
func emojiOf(d *gmproto.ReactionData) string {
	switch d.GetType() {
	case gmproto.EmojiType_EMOTIFY:
		return ""
	case gmproto.EmojiType_CUSTOM:
		return d.GetUnicode()
	}
	if e := d.GetType().Unicode(); e != "" {
		return e
	}
	return d.GetUnicode()
}

func reactionsOut(m *gmproto.Message, conv *gmproto.Conversation, names map[string]string) []Reaction {
	if len(m.GetReactions()) == 0 {
		return nil
	}
	mine := myIDs(conv)
	var out []Reaction
	for _, re := range m.GetReactions() {
		emoji := emojiOf(re.GetData())
		if emoji == "" {
			continue
		}
		for _, pid := range re.GetParticipantIDs() {
			out = append(out, Reaction{Emoji: emoji, Sender: names[pid], FromMe: slices.Contains(mine, pid), Actor: pid})
		}
	}
	return out
}

func reactErr(cmd Cmd, err error) {
	log.Warn().Err(err).Str("fil", cmd.Conv).Str("msg", cmd.ID).Msg("réaction")
	emit("error", map[string]any{"where": "react", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
}

func (p *Pont) sendReaction(cmd Cmd) {
	emoji := strings.TrimSpace(cmd.Emoji)
	cli := p.client()
	if cli == nil {
		reactErr(cmd, errors.New("Google Messages n'est pas connecté"))
		return
	}
	p.mu.Lock()
	m := p.msgs[cmd.ID]
	p.mu.Unlock()
	if m == nil {
		reactErr(cmd, fmt.Errorf("message inconnu : %s", cmd.ID))
		return
	}
	convID := m.GetConversationID()
	if cmd.Conv != "" && cmd.Conv != convID {
		reactErr(cmd, errors.New("le message n'est pas dans cette conversation"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	p.mu.Lock()
	conv := p.convs[convID]
	p.mu.Unlock()
	if conv == nil {
		var err error
		if conv, err = cli.GetConversation(ctx, convID); err != nil {
			reactErr(cmd, err)
			return
		}
		p.remember(conv)
	}
	mine := myIDs(conv)
	if len(mine) == 0 {
		reactErr(cmd, errors.New("mon identifiant dans cette conversation est inconnu"))
		return
	}
	// My current reaction.
	var old *gmproto.ReactionData
	for _, re := range m.GetReactions() {
		for _, pid := range re.GetParticipantIDs() {
			if slices.Contains(mine, pid) {
				old = re.GetData()
			}
		}
	}
	oldEmoji := emojiOf(old)
	if old != nil && oldEmoji == emoji {
		emit("message", map[string]any{"item": p.msgOut(m)})
		return
	}
	req := &gmproto.SendReactionRequest{
		MessageID:  m.GetMessageID(),
		SIMPayload: conv.GetSimCard().GetSIMData().GetSIMPayload(),
	}
	switch {
	case emoji == "" && old == nil:
		emit("message", map[string]any{"item": p.msgOut(m)})
		return
	case emoji == "":
		req.Action, req.ReactionData = gmproto.SendReactionRequest_REMOVE, old
	case old == nil:
		req.Action, req.ReactionData = gmproto.SendReactionRequest_ADD, gmproto.MakeReactionData(emoji)
	default:
		req.Action, req.ReactionData = gmproto.SendReactionRequest_SWITCH, gmproto.MakeReactionData(emoji)
	}

	// Shown on screen right away (a copy of the message with my reaction); the
	// phone will then send back the updated message.
	opt := proto.Clone(m).(*gmproto.Message)
	var entries []*gmproto.ReactionEntry
	placed := false
	for _, re := range opt.GetReactions() {
		re.ParticipantIDs = slices.DeleteFunc(re.ParticipantIDs, func(pid string) bool { return slices.Contains(mine, pid) })
		if emoji != "" && emojiOf(re.GetData()) == emoji {
			re.ParticipantIDs = append(re.ParticipantIDs, mine[0])
			placed = true
		}
		if len(re.ParticipantIDs) > 0 {
			entries = append(entries, re)
		}
	}
	if emoji != "" && !placed {
		entries = append(entries, &gmproto.ReactionEntry{Data: gmproto.MakeReactionData(emoji), ParticipantIDs: []string{mine[0]}})
	}
	opt.Reactions = entries
	emit("message", map[string]any{"item": p.msgOut(opt)})

	resp, err := cli.SendReaction(ctx, req)
	if err == nil && !resp.GetSuccess() {
		err = errors.New("le téléphone a refusé la réaction")
	}
	if err != nil {
		// Restored as before, unless the phone has already sent the message back.
		p.mu.Lock()
		still := p.msgs[m.GetMessageID()] == opt
		p.mu.Unlock()
		if still {
			emit("message", map[string]any{"item": p.msgOut(m)})
		}
		reactErr(cmd, err)
	}
}
