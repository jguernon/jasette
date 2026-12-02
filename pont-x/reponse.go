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
	"go.mau.fi/mautrix-twitter/pkg/twittermeow/data/types"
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
	return strings.TrimPrefix(text, quotePrefix(text))
}

// A reply's quote line, shown above its bubble by the clients. X doesn't
// name the quoted author, hence the « » form.
func quoteLine(q string) string { return "↪ « " + q + " »\n" }

// The quote line a text starts with (« ↪ …\n »), or "".
func quotePrefix(text string) string {
	if !strings.HasPrefix(text, "↪ ") {
		return ""
	}
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		return text[:i+1]
	}
	return ""
}

// The quote of a message: one line, without its own quote, 80 runes at
// most, or its attachment's kind when it has no text.
func quoteSnippet(text string, atts []Attachment) string {
	s := strings.Join(strings.Fields(quotedText(text)), " ")
	if rs := []rune(s); len(rs) > 80 {
		s = string(rs[:79]) + "…"
	}
	if s == "" && len(atts) > 0 {
		s = mediaWord(atts)
	}
	return s
}

// The kind of an attachment, as previews show it.
func mediaWord(atts []Attachment) string {
	switch m := atts[0].Mime; {
	case strings.HasPrefix(m, "image/"):
		return "📷 Photo"
	case strings.HasPrefix(m, "video/"):
		return "🎬 Vidéo"
	case strings.HasPrefix(m, "audio/"):
		return "🎤 Message vocal"
	}
	return "📎 Pièce jointe"
}

// The quote of a received reply: X's copy of the quoted text, or, for a
// quoted attachment (no text), the stored message's.
func (p *Pont) replyQuote(rd types.ReplyData) string {
	q := quoteSnippet(rd.Text, nil)
	if q == "" && rd.ID != "" {
		if o := p.getMsg(rd.ID); o != nil {
			q = quoteSnippet(o.Text, o.Attachments)
		}
	}
	return q
}

func replySeq(pv *payload.ReplyingToPreview) string {
	if pv == nil || pv.ReplyingToMessageSequenceId == nil {
		return ""
	}
	return *pv.ReplyingToMessageSequenceId
}
