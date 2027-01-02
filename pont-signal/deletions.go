package main

import (
	"encoding/base64"
	"go.mau.fi/mautrix-signal/pkg/libsignalgo"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/events"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
)

func deletionServiceID(s string, raw []byte) (libsignalgo.ServiceID, error) {
	if len(raw) > 0 {
		return libsignalgo.ServiceIDFromBytes(raw)
	}
	return libsignalgo.ServiceIDFromString(s)
}

func deletionThread(c *signalpb.ConversationIdentifier) string {
	if group := c.GetThreadGroupId(); len(group) == libsignalgo.GroupIdentifierLength {
		return base64.StdEncoding.EncodeToString(group)
	}
	sid, err := deletionServiceID(c.GetThreadServiceId(), c.GetThreadServiceIdBinary())
	if err != nil {
		return ""
	}
	return sid.String()
}

// Only consume sync messages for our own copy. Never infer an author from a name
// or delete a conversation on an ambiguous phone-number match.
func (p *Pont) deleteForMe(e *events.DeleteForMe) {
	for _, d := range e.GetMessageDeletes() {
		conv := deletionThread(d.GetConversation())
		if conv == "" {
			continue
		}
		for _, m := range d.GetMessages() {
			sid, err := deletionServiceID(m.GetAuthorServiceId(), m.GetAuthorServiceIdBinary())
			if err != nil || m.GetSentTimestamp() == 0 || sid.String() != sid.UUID.String() {
				continue
			}
			p.handleDelete(conv, msgID(sid.UUID, m.GetSentTimestamp()))
		}
	}
	for _, d := range e.GetConversationDeletes() {
		if !d.GetIsFullDelete() {
			continue
		}
		conv := deletionThread(d.GetConversation())
		until := e.Timestamp
		for _, m := range d.GetMostRecentMessages() {
			until = max(until, m.GetSentTimestamp())
		}
		for _, m := range d.GetMostRecentNonExpiringMessages() {
			until = max(until, m.GetSentTimestamp())
		}
		p.removeThread(conv, int64(until))
	}
}

// A delayed delete must not erase a later conversation with the same contact.
func (p *Pont) removeThread(conv string, until int64) {
	if conv == "" || until <= 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.convs[conv]
	if c == nil || c.LastTime > until || c.RemovedThrough >= until {
		return
	}
	if _, err := p.db.ExecContext(p.ctx, "DELETE FROM jasette_msg WHERE conv=$1 AND time<=$2", conv, until); err != nil {
		return
	}
	c.RemovedThrough = until
	c.Hidden, c.LastText, c.LastTime, c.LastFromMe = true, "", 0, false
	p.saveConv(conv, c)
	p.listDirty = true
	emit("deleted", map[string]any{"conv": conv})
}
