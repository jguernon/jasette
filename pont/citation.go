package main

// Replies: a reply's text starts with one quote line, « ↪ Name : quoted
// text » (« Vous » for mine), or « ↪ « quoted text » » when the author is
// unknown, then the message itself. The quoted message comes from the
// messages seen since the bridge started (p.msgs, filled by live messages
// and history pages); an unknown one gives no line.

import (
	"strings"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
)

// The quote line of a reply ("" if m is not a reply or the quoted message is unknown).
func (p *Pont) quoteFor(m *gmproto.Message, conv *gmproto.Conversation, names map[string]string) string {
	id := m.GetReplyMessage().GetMessageID()
	p.mu.Lock()
	if id == "" && m.GetTmpID() != "" {
		// My reply sent from Jasette, echoed without its reply field.
		id = p.replies[m.GetTmpID()]
	}
	q := p.msgs[id]
	p.mu.Unlock()
	if id != "" && q == nil {
		log.Info().Str("msg", m.GetMessageID()).Str("cite", id).Msg("réponse : message cité inconnu")
	}
	if id == "" || q == nil {
		return ""
	}
	text, media, atts := contentOf(q)
	if len(atts) == 0 && media != "" {
		atts = []Attachment{{Name: media}}
	}
	who := ""
	if isFromMe(q, conv) {
		who = "Vous"
	} else if who = q.GetSenderParticipant().GetFullName(); who == "" {
		who = names[q.GetParticipantID()]
	}
	return quoteLine(who, firstOf(text, mediaSummary(atts)))
}

// Remembers the message a send from Jasette replies to, until its echo.
func (p *Pont) noteReply(tmp, replyTo string) {
	if tmp == "" || replyTo == "" {
		return
	}
	p.mu.Lock()
	if len(p.replies) > 1000 {
		clear(p.replies)
	}
	p.replies[tmp] = replyTo
	p.mu.Unlock()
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
func mediaSummary(atts []Attachment) string {
	if len(atts) == 0 {
		return ""
	}
	switch mime := atts[0].Mime; {
	case strings.HasPrefix(mime, "image/"):
		return "📷 Photo"
	case strings.HasPrefix(mime, "video/"):
		return "🎬 Vidéo"
	case strings.HasPrefix(mime, "audio/"):
		return "🎤 Message vocal"
	}
	return "📎 " + firstOf(atts[0].Name, "Pièce jointe")
}

// The first non-empty string.
func firstOf(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}
