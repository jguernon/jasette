package main

import (
	"strings"
	"testing"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/securehistory"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waArmadilloApplication"
	"go.mau.fi/whatsmeow/proto/waArmadilloBackupCommon"
	"go.mau.fi/whatsmeow/proto/waArmadilloBackupMessage"
	"go.mau.fi/whatsmeow/proto/waArmadilloXMA"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waConsumerApplication"
	waTypes "go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

const storyURL = "https://www.facebook.com/stories/111/abc="
const storyComment = "Quelle vue ! 🏞️\nBravo"

func storyReplyTest(t *testing.T) *waArmadilloXMA.ExtendedContentMessage {
	t.Helper()
	comment, err := marshalSentFBMessage(&waConsumerApplication.ConsumerApplication{
		Payload: &waConsumerApplication.ConsumerApplication_Payload{
			Payload: &waConsumerApplication.ConsumerApplication_Payload_Content{
				Content: &waConsumerApplication.ConsumerApplication_Content{
					Content: &waConsumerApplication.ConsumerApplication_Content_MessageText{
						MessageText: &waCommon.MessageText{Text: proto.String(storyComment)},
					},
				},
			},
		},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &waArmadilloXMA.ExtendedContentMessage{
		TargetType:        waArmadilloXMA.ExtendedContentMessage_FB_STORY_REPLY.Enum(),
		AssociatedMessage: &waCommon.SubProtocol{Version: proto.Int32(whatsmeow.FBMessageApplicationVersion), Payload: comment},
		Ctas:              []*waArmadilloXMA.ExtendedContentMessage_CTA{{NativeURL: proto.String(storyURL)}},
	}
}

func storyMessageTest(x *waArmadilloXMA.ExtendedContentMessage) *waArmadilloApplication.Armadillo {
	return &waArmadilloApplication.Armadillo{
		Payload: &waArmadilloApplication.Armadillo_Payload{
			Payload: &waArmadilloApplication.Armadillo_Payload_Content{
				Content: &waArmadilloApplication.Armadillo_Content{
					Content: &waArmadilloApplication.Armadillo_Content_ExtendedContentMessage{ExtendedContentMessage: x},
				},
			},
		},
	}
}

func TestStoryReplyBothDirections(t *testing.T) {
	p := pontDeTest(t)
	for _, sender := range []string{"1", "2"} {
		x := storyReplyTest(t)
		evt := &events.FBMessage{
			Message: storyMessageTest(x),
			Info: waTypes.MessageInfo{
				MessageSource: waTypes.MessageSource{
					Chat:   waTypes.NewJID("2", waTypes.MessengerServer),
					Sender: waTypes.NewJID(sender, waTypes.MessengerServer),
				},
				ID:        "story" + sender,
				Timestamp: time.Now(),
			},
		}
		got := p.handleWAMessage(evt, false)
		if got == nil || got.Text != "↪ « Story Facebook »\n"+storyComment || got.LinkPreview != nil || got.FromMe != (sender == "1") {
			t.Fatalf("sender %s: %+v", sender, got)
		}
	}
}

func TestStoryReactionNested(t *testing.T) {
	p := &Pont{}
	x := storyReplyTest(t)
	x.TargetType = waArmadilloXMA.ExtendedContentMessage_FB_PRODUCER_STORY_REPLY.Enum()
	msg := messageReponseStory(x)
	msg.GetPayload().GetContent().Content = &waConsumerApplication.ConsumerApplication_Content_ReactionMessage{
		ReactionMessage: &waConsumerApplication.ConsumerApplication_ReactionMessage{Text: proto.String("❤️")},
	}
	payload, err := marshalSentFBMessage(msg, nil)
	if err != nil {
		t.Fatal(err)
	}
	x.AssociatedMessage.Payload = payload
	row := &msgRow{}
	p.waArmadillo(row, storyMessageTest(x).GetPayload().GetContent())
	if row.Text != "↪ « Story Facebook »\n❤️" || row.LinkPreview != nil {
		t.Fatal(row.Text)
	}
}

func TestStoryReplyFallbackAndOrdinaryShares(t *testing.T) {
	p := &Pont{}
	x := storyReplyTest(t)
	x.AssociatedMessage.Payload = []byte{0xff}
	x.MessageText = proto.String("😊")
	row := &msgRow{}
	p.waArmadillo(row, storyMessageTest(x).GetPayload().GetContent())
	if row.Text != "↪ « Story Facebook »\n😊" || row.LinkPreview != nil {
		t.Fatal(row.Text)
	}
	x.AssociatedMessage = nil
	x.MessageText = proto.String(storyURL)
	row = &msgRow{}
	p.waArmadillo(row, storyMessageTest(x).GetPayload().GetContent())
	if row.Text == "" || strings.Contains(row.Text, storyURL) || row.LinkPreview != nil {
		t.Fatal(row.Text)
	}
	x = storyReplyTest(t)
	x.TargetType = waArmadilloXMA.ExtendedContentMessage_FB_STORY_SHARE.Enum()
	row = &msgRow{}
	p.waArmadillo(row, storyMessageTest(x).GetPayload().GetContent())
	if row.Text != storyURL {
		t.Fatal(row.Text)
	}
}

func TestStoryReplySecureHistoryRepairsOnlyURL(t *testing.T) {
	p := pontDeTest(t)
	chat := waTypes.NewJID("2", waTypes.MessengerServer)
	raw, err := marshalSentFBMessage(storyMessageTest(storyReplyTest(t)), nil)
	if err != nil {
		t.Fatal(err)
	}
	dm := &securehistory.DecryptedMessage{
		Message: &securehistory.DecryptedProtobuf{
			TimestampMS: 12345,
			Message: &waArmadilloBackupMessage.BackupMessage{
				Metadata: &waArmadilloBackupCommon.Metadata{SenderID: proto.String("2"), MessageID: proto.String("story")},
				Payload:  &waArmadilloBackupMessage.BackupMessage_EncryptedTransportMessage{EncryptedTransportMessage: raw},
			},
		},
	}
	if !p.archiveMessage(chat, dm) {
		t.Fatal("initial restore failed")
	}
	old := p.getMsg("story")
	if old.Text != "↪ « Story Facebook »\n"+storyComment {
		t.Fatal(old.Text)
	}
	old.Text = storyURL
	old.LinkPreview = &LinkPreview{URL: storyURL, Title: "Se connecter à Facebook"}
	old.Reactions = []Reaction{{Emoji: "♥"}}
	old.Read = true
	p.putMsg(old)
	if !p.archiveMessage(chat, dm) {
		t.Fatal("missed stale URL")
	}
	got := p.getMsg("story")
	if got.Text != "↪ « Story Facebook »\n"+storyComment || !got.Read || len(got.Reactions) != 1 || got.LinkPreview != nil {
		t.Fatalf("%+v", got)
	}
	if p.archiveMessage(chat, dm) {
		t.Fatal("replayed a repaired reply")
	}
	for _, s := range []string{"https://www.facebook.com/stories/1/other", "modifié", "🚫 Message retiré"} {
		got.Text = s
		p.putMsg(got)
		if p.archiveMessage(chat, dm) || p.getMsg("story").Text != s {
			t.Fatalf("overwrote %s", s)
		}
	}
}
