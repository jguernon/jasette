package main

import (
	"testing"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
)

func TestReplyFor(t *testing.T) {
	rcs := &gmproto.Message{MessageID: "m1", ConversationID: "c1"}
	if r := replyFor(rcs, "c1"); r.GetMessageID() != "m1" {
		t.Fatalf("RCS: %v", r)
	}
	if r := replyFor(rcs, "c2"); r != nil {
		t.Fatal("another conversation must not be quoted")
	}
	if r := replyFor(&gmproto.Message{MessageID: "m2", ConversationID: "c1", Type: 1}, "c1"); r != nil {
		t.Fatal("an SMS cannot be replied to")
	}
	if r := replyFor(nil, "c1"); r != nil {
		t.Fatal("unknown message: no quote")
	}
}
