package main

import (
	"testing"

	"go.mau.fi/mautrix-meta/pkg/messagix/table"
)

func TestReplyTarget(t *testing.T) {
	fb := &msgRow{Message: Message{ID: "mid.$a", Conv: "1", Kind: "messenger"}}
	if replyTarget(fb, "1", false) != fb || replyTarget(fb, "1", true) != nil || replyTarget(fb, "2", false) != nil {
		t.Fatal("normal thread")
	}
	if m := replyMeta(fb); m.ReplyMessageId != "mid.$a" || m.ReplySourceType != 1 {
		t.Fatalf("metadata: %+v", m)
	}
	if replyMeta(nil) != nil || replyTarget(nil, "1", false) != nil {
		t.Fatal("unknown message: no quote")
	}
	admin := &msgRow{Message: Message{ID: "x", Conv: "1", Kind: "admin"}}
	if replyTarget(admin, "1", false) != nil {
		t.Fatal("a service message is not quoted")
	}
}

func TestQuotedFor(t *testing.T) {
	mine := &msgRow{Message: Message{ID: "3EB0", Conv: "1", Kind: "e2ee", FromMe: true}}
	if q := quotedFor(mine, 42); q.GetStanzaID() != "3EB0" || q.GetParticipant() != "42@msgr" {
		t.Fatalf("mine: %v", q)
	}
	theirs := &msgRow{Message: Message{ID: "3EB1", Conv: "1", Kind: "e2ee"}, SenderID: 7}
	if q := quotedFor(theirs, 42); q.GetParticipant() != "7@msgr" {
		t.Fatalf("theirs: %v", q)
	}
	theirs.WASender = "7.0:3@msgr"
	if q := quotedFor(theirs, 42); q.GetParticipant() != "7.0:3@msgr" {
		t.Fatalf("WASender: %v", q)
	}
}

func TestStoryReplyNonEncrypted(t *testing.T) {
	p := pontDeTest(t)
	for _, sender := range []int64{1, 2} {
		wm := &table.WrappedMessage{
			LSInsertMessage: &table.LSInsertMessage{
				ThreadKey: 2, SenderId: sender, MessageId: "m", Text: storyComment, ReplySourceTypeV2: table.ReplySourceTypeStory,
			},
			XMAAttachments: []*table.WrappedXMA{{LSInsertXmaAttachment: &table.LSInsertXmaAttachment{ActionUrl: storyURL, TitleText: "Story"}}},
		}
		r := p.fbRow(wm)
		if r.Text != "↪ « Story Facebook »\n"+storyComment || r.LinkPreview != nil || r.FromMe != (sender == 1) {
			t.Fatalf("%+v", r)
		}
		wm.ReplySourceTypeV2 = table.ReplySourceTypeFBStoryShare
		if r = p.fbRow(wm); r.Text != storyComment+"\n\n"+storyURL || r.LinkPreview == nil {
			t.Fatalf("share: %+v", r)
		}
	}
}
