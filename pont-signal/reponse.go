package main

// Quoted replies: send and send_media with reply_to. Signal finds the quoted
// message by its author's ACI and its timestamp, both in our message id
// (events.go, msgID); the text and the first attachment's type come from the
// cache, for the clients that no longer have it. An unknown, expired or
// foreign id never stops the send: the message just goes out unquoted.

import (
	"strings"

	"github.com/google/uuid"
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

// ---- Received replies: the quote line ----

// attachmentLabel: an attachment's summary, as in the thread list.
func attachmentLabel(mime string) string {
	switch {
	case strings.HasPrefix(mime, "image/"):
		return "📷 Photo"
	case strings.HasPrefix(mime, "video/"):
		return "🎬 Vidéo"
	case strings.HasPrefix(mime, "audio/"):
		return "🎤 Message vocal"
	}
	return "📎 Pièce jointe"
}

// quotedOf: what a reply quotes of a cached message: its text, otherwise
// its first attachment's summary.
func quotedOf(r *msgRow) string {
	if strings.TrimSpace(r.Text) != "" {
		return r.Text
	}
	if len(r.Attachments) > 0 {
		return attachmentLabel(r.Attachments[0].Mime)
	}
	return ""
}

// setQuote: notes on r the message a received (or synced) Signal message
// quotes. The text comes from the cache when the message is known there,
// otherwise from the quote itself.
func (p *Pont) setQuote(r *msgRow, q *signalpb.DataMessage_Quote) {
	if q == nil {
		return
	}
	var author uuid.UUID
	if b := q.GetAuthorAciBinary(); len(b) == 16 {
		author = uuid.UUID(b)
	} else if u, err := uuid.Parse(q.GetAuthorAci()); err == nil {
		author = u
	}
	text := ""
	if author != uuid.Nil {
		if cached := p.getMsg(msgID(author, q.GetId())); cached != nil {
			text = quotedOf(cached)
		}
	}
	if text == "" {
		text = q.GetText()
	}
	if strings.TrimSpace(text) == "" && len(q.GetAttachments()) > 0 {
		text = attachmentLabel(q.GetAttachments()[0].GetContentType())
	}
	if strings.TrimSpace(text) == "" {
		return
	}
	if author != uuid.Nil {
		r.QuoteAuthor = author.String()
	}
	r.QuoteText = text
}

// quoteLine: a reply's first line, « ↪ Name : text » (« ↪ « text » » when the
// author is unknown): one line, the quoted message's own quote line left out,
// 80 characters at most; "" if there is nothing to quote.
func quoteLine(who, quoted string) string {
	if strings.HasPrefix(quoted, "↪ ") {
		if i := strings.IndexByte(quoted, '\n'); i >= 0 {
			quoted = quoted[i+1:]
		}
	}
	quoted = strings.Join(strings.Fields(quoted), " ")
	if quoted == "" {
		return ""
	}
	if rs := []rune(quoted); len(rs) > 80 {
		quoted = string(rs[:80]) + "…"
	}
	if who == "" {
		return "↪ « " + quoted + " »\n"
	}
	return "↪ " + who + " : " + quoted + "\n"
}

// quoteLineOf: the quote line of a cached message (call with p.mu).
func (p *Pont) quoteLineOf(r *msgRow) string {
	if r.QuoteText == "" || r.System == "deleted" {
		return ""
	}
	who := ""
	if r.QuoteAuthor != "" {
		if r.QuoteAuthor == p.me.String() {
			who = "Vous"
		} else {
			who = p.contactName(r.QuoteAuthor)
		}
	}
	return quoteLine(who, r.QuoteText)
}
