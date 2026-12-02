package main

import (
	"strings"
	"testing"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
)

func TestQuoteLine(t *testing.T) {
	cases := []struct{ who, cite, want string }{
		{"Ana", "salut\n  toi", "↪ Ana : salut toi\n"},
		{"", "salut", "↪ « salut »\n"},
		{"Vous", "↪ Ana : avant\nma réponse", "↪ Vous : ma réponse\n"},
		{"Ana", "  ", ""},
		{"", strings.Repeat("é", 90), "↪ « " + strings.Repeat("é", 80) + "… »\n"},
	}
	for _, c := range cases {
		if got := quoteLine(c.who, c.cite); got != c.want {
			t.Errorf("quoteLine(%q, %q) = %q, want %q", c.who, c.cite, got, c.want)
		}
	}
}

func text(s string) []*gmproto.MessageInfo {
	return []*gmproto.MessageInfo{{Data: &gmproto.MessageInfo_MessageContent{MessageContent: &gmproto.MessageContent{Content: s}}}}
}

func TestMsgOutReply(t *testing.T) {
	p := newPont(t.Context())
	p.remember(&gmproto.Conversation{ConversationID: "c1", Participants: []*gmproto.Participant{
		{ID: &gmproto.SmallInfo{ParticipantID: "1"}, IsMe: true},
		{ID: &gmproto.SmallInfo{ParticipantID: "2"}, FullName: "Ana"},
	}})
	in := func() *gmproto.MessageStatus {
		return &gmproto.MessageStatus{Status: gmproto.MessageStatusType_INCOMING_COMPLETE}
	}
	p.msgOut(&gmproto.Message{MessageID: "q1", ConversationID: "c1", ParticipantID: "2", MessageStatus: in(), MessageInfo: text("Tu viens ?")})
	p.msgOut(&gmproto.Message{MessageID: "q2", ConversationID: "c1", ParticipantID: "1", MessageStatus: &gmproto.MessageStatus{Status: gmproto.MessageStatusType_OUTGOING_COMPLETE},
		MessageInfo: []*gmproto.MessageInfo{{Data: &gmproto.MessageInfo_MediaContent{MediaContent: &gmproto.MediaContent{MediaID: "x", MimeType: "image/jpeg"}}}}})

	r := p.msgOut(&gmproto.Message{MessageID: "r1", ConversationID: "c1", ParticipantID: "2", MessageStatus: in(), MessageInfo: text("Oui"),
		ReplyMessage: &gmproto.ReplyMessage{MessageID: "q2"}})
	if r.Text != "↪ Vous : 📷 Photo\nOui" {
		t.Errorf("reply to my photo: %q", r.Text)
	}
	// Re-emitted (update): built from the raw message, never prefixed twice.
	r = p.msgOut(p.msgs["r1"])
	if r.Text != "↪ Vous : 📷 Photo\nOui" {
		t.Errorf("update: %q", r.Text)
	}
	// The echo of my reply sent from Jasette, without the reply field.
	p.noteReply("tmp_1", "q1")
	r = p.msgOut(&gmproto.Message{MessageID: "r2", TmpID: "tmp_1", ConversationID: "c1", ParticipantID: "1",
		MessageStatus: &gmproto.MessageStatus{Status: gmproto.MessageStatusType_OUTGOING_SENDING}, MessageInfo: text("J'arrive")})
	if r.Text != "↪ Ana : Tu viens ?\nJ'arrive" {
		t.Errorf("echo: %q", r.Text)
	}
	// Unknown quoted message: no line.
	r = p.msgOut(&gmproto.Message{MessageID: "r3", ConversationID: "c1", ParticipantID: "2", MessageStatus: in(), MessageInfo: text("?"),
		ReplyMessage: &gmproto.ReplyMessage{MessageID: "zz"}})
	if r.Text != "?" {
		t.Errorf("unknown: %q", r.Text)
	}
}
