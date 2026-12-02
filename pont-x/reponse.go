package main

// Quoted replies: send and send_media with reply_to, like the official
// bridge (connector/handlematrix.go, buildReplyingToPreview): XChat wants a
// preview of the quoted message (its ids, author and text); the old REST API
// only its id (reply_to_dm_id). An unknown, expired or foreign id never stops
// the send: the message just goes out unquoted.

import (
	"cmp"
	"strconv"
	"strings"

	"go.mau.fi/mautrix-twitter/pkg/twittermeow/data/payload"
)

func replyPreview(r *msgRow, conv string) *payload.ReplyingToPreview {
	if r == nil || r.Conv != conv || r.ID == "" || strings.HasPrefix(r.ID, "tmp_") {
		return nil
	}
	seq := r.ID
	pv := &payload.ReplyingToPreview{
		ReplyingToMessageSequenceId: &seq,
		ReplyingToMessageId:         ptrTo(cmp.Or(r.RequestID, seq)),
	}
	if id, err := strconv.ParseInt(r.SenderID, 10, 64); err == nil {
		pv.SenderId = &id
	}
	if r.Sender != "" {
		pv.SenderDisplayName = ptrTo(r.Sender)
	}
	if t := quotedText(r.Text); t != "" {
		pv.MessageText = &t
	}
	return pv
}

// The quoted message's own text: without the quote it may itself carry
// (events.go, « ↪ « … » »), and nothing for our notices about unreadable messages.
func quotedText(text string) string {
	if text == unsupportedText || text == undecryptableText {
		return ""
	}
	if strings.HasPrefix(text, "↪ « ") {
		if _, rest, ok := strings.Cut(text, " »\n"); ok {
			text = rest
		}
	}
	return text
}

func replySeq(pv *payload.ReplyingToPreview) string {
	if pv == nil || pv.ReplyingToMessageSequenceId == nil {
		return ""
	}
	return *pv.ReplyingToMessageSequenceId
}
