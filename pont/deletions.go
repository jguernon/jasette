package main

import "go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"

func removedConversation(c *gmproto.Conversation) bool {
	switch c.GetStatus() {
	case gmproto.ConversationStatus_DELETED, gmproto.ConversationStatus_TRASH_FOLDER:
		return true
	}
	return false
}

func removedMessage(m *gmproto.Message) bool {
	switch m.GetMessageStatus().GetStatus() {
	case gmproto.MessageStatusType_MESSAGE_DELETED, gmproto.MessageStatusType_INCOMING_DELETED, gmproto.MessageStatusType_OUTGOING_DELETED:
		return true
	}
	return false
}

// A deletion update can carry just the message ID. Never reuse its old content.
func (p *Pont) tombstone(m *gmproto.Message) Message {
	p.mu.Lock()
	defer p.mu.Unlock()
	id := m.GetMessageID()
	conv, ts := m.GetConversationID(), m.GetTimestamp()
	if old := p.msgs[id]; old != nil {
		if conv == "" {
			conv = old.GetConversationID()
		}
		if conv == old.GetConversationID() {
			ts = old.GetTimestamp()
			delete(p.msgs, id)
		}
	}
	return Message{ID: id, Conv: conv, Time: ts / 1000, System: "deleted"}
}

func (p *Pont) forgetThread(id string) {
	if id == "" {
		return
	}
	p.mu.Lock()
	delete(p.convs, id)
	delete(p.names, id)
	for key, m := range p.msgs {
		if m.GetConversationID() == id {
			delete(p.msgs, key)
		}
	}
	p.mu.Unlock()
	emit("deleted", map[string]any{"conv": id})
}
