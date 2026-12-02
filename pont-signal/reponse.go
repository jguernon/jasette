package main

// Quoted replies: send and send_media with reply_to. Signal finds the quoted
// message by its author's ACI and its timestamp, both in our message id
// (events.go, msgID); the text and the first attachment's type come from the
// cache, for the clients that no longer have it. An unknown, expired or
// foreign id never stops the send: the message just goes out unquoted.

import (
	"google.golang.org/protobuf/proto"

	"go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
)

func quoteFor(r *msgRow, conv string) *signalpb.DataMessage_Quote {
	if r == nil || r.Conv != conv || r.Kind == "admin" {
		return nil
	}
	author, ts, err := parseMsgID(r.ID)
	if err != nil {
		return nil
	}
	q := &signalpb.DataMessage_Quote{
		Id:              proto.Uint64(ts),
		AuthorAciBinary: author[:],
		Type:            signalpb.DataMessage_Quote_NORMAL.Enum(),
	}
	if r.Text != "" {
		q.Text = proto.String(r.Text)
	}
	if len(r.Attachments) > 0 {
		a := r.Attachments[0]
		qa := &signalpb.DataMessage_Quote_QuotedAttachment{}
		if a.Mime != "" {
			qa.ContentType = proto.String(a.Mime)
		}
		if a.Name != "" {
			qa.FileName = proto.String(a.Name)
		}
		q.Attachments = []*signalpb.DataMessage_Quote_QuotedAttachment{qa}
	}
	return q
}
