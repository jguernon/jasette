package main

import (
	"strings"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

// A reply to my own message: « Vous », and the quoted reply's own quote
// line doesn't come along.
func TestReplyQuoteLine(t *testing.T) {
	r := &msgRow{Body: "oui"}
	setReply(r, "A1", meLabel, snippet("↪ Ana : avant\nma photo", nil))
	if r.Text != "↪ Vous : ma photo\noui" || r.ReplyText != "Vous : ma photo" {
		t.Fatalf("got %q / %q", r.Text, r.ReplyText)
	}
	if got := snippet("↪ Ana : avant\n", []Attachment{{Mime: "image/jpeg"}}); got != "📷 Photo" {
		t.Fatalf("attachment-only quoted reply: %q", got)
	}
}

func TestStatusReplyKeepsBody(t *testing.T) {
	p := deletionFixture(t)
	me := types.NewJID("1", types.DefaultUserServer)
	peer := types.NewJID("2", types.DefaultUserServer)
	cli := &whatsmeow.Client{Store: &store.Device{ID: &me}}
	for _, fromMe := range []bool{false, true} {
		sender, owner := peer, me
		if fromMe {
			sender, owner = me, peer
		}
		evt := &events.Message{
			Info: types.MessageInfo{
				MessageSource: types.MessageSource{Chat: peer, Sender: sender, IsFromMe: fromMe},
				ID:            "reply",
			},
			Message: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
				Text: proto.String("Wow 🥳"),
				ContextInfo: &waE2E.ContextInfo{
					StanzaID: proto.String("status1"), Participant: proto.String(owner.String()),
					RemoteJID:     proto.String(types.StatusBroadcastJID.String()),
					QuotedMessage: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String("Voyage")}},
				},
			}},
		}
		got := p.waRow(cli, peer.String(), evt)
		if got.Body != "Wow 🥳" || got.FromMe != fromMe || !strings.HasSuffix(got.Text, "\nWow 🥳") || got.ReplyTo != "status1" {
			t.Fatal(got.Text)
		}
	}
}
