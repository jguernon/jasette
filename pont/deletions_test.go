package main

import (
	"context"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
	"testing"
)

func TestNativeDeletion(t *testing.T) {
	p := newPont(context.Background())
	for _, status := range []gmproto.MessageStatusType{23, 117, 300} {
		p.keepMsg(&gmproto.Message{MessageID: "17", ConversationID: "77", Timestamp: 42000})
		got := p.msgOut(&gmproto.Message{MessageID: "17", MessageStatus: &gmproto.MessageStatus{Status: status}})
		if got.Conv != "77" || got.ID != "17" || got.System != "deleted" || got.Time != 42 || p.msgs["17"] != nil {
			t.Fatal(got)
		}
	}
	if !removedConversation(&gmproto.Conversation{Status: gmproto.ConversationStatus_TRASH_FOLDER}) || removedConversation(&gmproto.Conversation{Status: gmproto.ConversationStatus_ARCHIVED}) {
		t.Fatal("trash and archive must differ")
	}
}
