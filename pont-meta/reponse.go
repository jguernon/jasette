package main

// Quoted replies: send and send_media with reply_to, like mautrix-meta
// (msgconv/from-matrix.go and to-whatsapp.go). An unknown, expired or
// foreign id never stops the send: the message just goes out unquoted.

import (
	"google.golang.org/protobuf/proto"

	waTypes "go.mau.fi/whatsmeow/types"

	"go.mau.fi/whatsmeow/proto/waMsgApplication"

	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
)

// The cached message a send answers, when it belongs to the same thread and
// to the right channel (encrypted or not); nil otherwise.
func (p *Pont) replyRow(cmd Cmd, e2ee bool) *msgRow {
	if cmd.ReplyTo == "" {
		return nil
	}
	return replyTarget(p.getMsg(cmd.ReplyTo), cmd.Conv, e2ee)
}

func replyTarget(r *msgRow, conv string, e2ee bool) *msgRow {
	if r == nil || r.Conv != conv || r.Kind == "admin" || (r.Kind == "e2ee") != e2ee {
		return nil
	}
	return r
}

// A normal thread: the reply metadata of the lightspeed task.
func replyMeta(r *msgRow) *socket.ReplyMetaData {
	if r == nil {
		return nil
	}
	return &socket.ReplyMetaData{ReplyMessageId: r.ID, ReplySourceType: 1, ReplyType: 0}
}

// An encrypted thread: the quoted message of the MessageApplication metadata.
func (p *Pont) quotedE2EE(r *msgRow) *waMsgApplication.MessageApplication_Metadata_QuotedMessage {
	if r == nil {
		return nil
	}
	p.mu.Lock()
	me := p.me
	p.mu.Unlock()
	return quotedFor(r, me)
}

func quotedFor(r *msgRow, me int64) *waMsgApplication.MessageApplication_Metadata_QuotedMessage {
	sender := r.WASender
	switch {
	case r.FromMe:
		sender = waTypes.NewJID(idStr(me), waTypes.MessengerServer).String()
	case sender == "":
		sender = waTypes.NewJID(idStr(r.SenderID), waTypes.MessengerServer).String()
	}
	return &waMsgApplication.MessageApplication_Metadata_QuotedMessage{
		StanzaID:    proto.String(r.ID),
		Participant: proto.String(sender),
	}
}
