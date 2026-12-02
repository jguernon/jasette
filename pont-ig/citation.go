package main

// Replies: a reply's text starts with one quote line, « ↪ Name : quoted
// text » (« Vous » for mine), or « ↪ « quoted text » » when the author is
// unknown, then the message itself. The quoted message comes from the cache
// (jasette_msg), else from the copy Instagram sends with the reply.

import (
	"strings"

	"go.mau.fi/mautrix-meta/pkg/instameow/slidetypes"
)

// The quote line of a reply ("" if m is not a reply or there is nothing to quote).
func (p *Pont) quoteOf(conv string, m *slidetypes.Message) string {
	if m.RepliedToMessageID == "" && m.RepliedToMessage == nil {
		return ""
	}
	if q := p.getMsg(m.RepliedToMessageID); q != nil && m.RepliedToMessageID != "" {
		return p.quoteRow(q)
	}
	if sub := m.RepliedToMessage; sub != nil {
		// The copy, converted without its own quote nor its reactions.
		cp := *sub
		cp.RepliedToMessage, cp.RepliedToMessageID, cp.Reactions = nil, "", nil
		if cp.ID == "" && cp.MessageID == "" {
			cp.ID = m.RepliedToMessageID + "#quote" // igRow wants an id
		}
		if q := p.igRow(conv, &cp); q != nil && q.Kind != "admin" {
			return p.quoteRow(q)
		}
	}
	return ""
}

// The quote line for a known message.
func (p *Pont) quoteRow(q *msgRow) string {
	who := ""
	if q.FromMe {
		who = "Vous"
	} else if q.SenderID != 0 {
		p.mu.Lock()
		who = p.contactName(q.SenderID)
		p.mu.Unlock()
	}
	return quoteLine(who, firstOf(q.Text, quoteSummary(q.Attachments)))
}

// A reply's first line: « ↪ who : text », or « ↪ « text » » without an
// author. The quoted text on one line, its own quote line left out, 80
// characters at most; "" if nothing to quote.
func quoteLine(who, cite string) string {
	if strings.HasPrefix(cite, "↪ ") {
		if i := strings.IndexByte(cite, '\n'); i >= 0 {
			cite = cite[i+1:]
		}
	}
	cite = strings.Join(strings.Fields(cite), " ")
	if cite == "" {
		return ""
	}
	if r := []rune(cite); len(r) > 80 {
		cite = string(r[:80]) + "…"
	}
	if who = strings.Join(strings.Fields(who), " "); who != "" {
		return "↪ " + who + " : " + cite + "\n"
	}
	return "↪ « " + cite + " »\n"
}

// An attachment-only message, in a few words.
func quoteSummary(atts []Attachment) string {
	if len(atts) == 0 {
		return ""
	}
	switch mime := atts[0].Mime; {
	case atts[0].Name == "autocollant":
		return "Autocollant"
	case strings.HasPrefix(mime, "image/"):
		return "📷 Photo"
	case strings.HasPrefix(mime, "video/"):
		return "🎬 Vidéo"
	case strings.HasPrefix(mime, "audio/"):
		return "🎤 Message vocal"
	}
	return "📎 " + firstOf(atts[0].Name, "Pièce jointe")
}
