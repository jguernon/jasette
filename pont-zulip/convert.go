package main

// Zulip messages → Jasette messages: raw Markdown (apply_markdown=false)
// made readable (mentions, stream links), uploads turned into attachments,
// Zulip's quote-reply block turned into reply_to / reply_text, reactions.

import (
	mimepkg "mime"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var (
	// Zulip's web client quote: "@_**Name|12** [said](…/near/345):\n```quote\n…\n```".
	reCitation = regexp.MustCompile("(?s)^@_\\*\\*([^*|]+)(?:\\|(\\d+))?\\*\\* \\[[^\\]]*\\]\\(([^)]*)\\):[ \\t]*\\n(`{3,}|~{3,})quote\\n(.*?)\\n?(?:`{3,}|~{3,})[ \\t]*(?:\\n|$)")
	reNear     = regexp.MustCompile(`/near/(\d+)`)
	reUpload   = regexp.MustCompile(`\[([^\]]*)\]\((/user_uploads/[^)\s]+)\)`)
	reMention  = regexp.MustCompile(`@_?\*\*([^*|]+?)(?:\|\d+)?\*\*`)
	reGroupe   = regexp.MustCompile(`@_?\*([^*\s][^*]*?)\*`)
	reLienFlux = regexp.MustCompile(`#\*\*([^*>]+)(?:>([^*]+))?\*\*`)
)

func statut(fromMe bool) string {
	if fromMe {
		return "OUTGOING_COMPLETE"
	}
	return "INCOMING_COMPLETE"
}

// convertir: a Zulip message, in conversation conv. Call with p.mu held.
func (p *Pont) convertir(zm *zMessage, conv string) Message {
	m := Message{
		ID:     strconv.Itoa(zm.ID),
		Conv:   conv,
		Time:   zm.Timestamp * 1000,
		Kind:   "zulip",
		FromMe: zm.SenderID == p.me,
		Edited: zm.LastEdit > 0,
	}
	m.Status = statut(m.FromMe)
	if !m.FromMe {
		m.Sender = firstOf(zm.SenderName, p.userName(zm.SenderID))
		m.SenderID = strconv.Itoa(zm.SenderID)
	}
	for _, f := range zm.Flags {
		switch f {
		case "mentioned", "wildcard_mentioned", "stream_wildcard_mentioned", "topic_wildcard_mentioned":
			m.MentionsMe = !m.FromMe
		}
	}
	for _, r := range zm.Reactions {
		m.Reactions = append(m.Reactions, p.reaction(r))
	}
	return p.convertirTexte(m, zm.Content)
}

// convertirTexte: the message with a new raw content (edits). Call with p.mu held.
func (p *Pont) convertirTexte(m Message, content string) Message {
	m.ReplyTo, m.ReplyText, m.ReplyToMe, m.Attachments, m.System = "", "", false, nil, ""
	if p.a != nil {
		content = strings.ReplaceAll(content, p.a.base+"/user_uploads/", "/user_uploads/")
	}
	if sm := reCitation.FindStringSubmatch(content); sm != nil {
		if n := reNear.FindStringSubmatch(sm[3]); n != nil {
			m.ReplyTo = n[1]
		}
		m.ReplyText = p.ligneCitation(sm[1], sm[2], sm[5])
		if uid, err := strconv.Atoi(sm[2]); err == nil && uid == p.me && !m.FromMe {
			m.ReplyToMe = true
		}
		if m.ReplyTo != "" && !m.FromMe {
			if _, q := p.trouverID(m.ReplyTo); q != nil && q.FromMe {
				m.ReplyToMe = true
			}
		}
		content = content[len(sm[0]):]
	}
	for _, sm := range reUpload.FindAllStringSubmatch(content, -1) {
		name := firstOf(sm[1], path.Base(sm[2]))
		if u, err := url.PathUnescape(name); err == nil {
			name = u
		}
		mime := mimepkg.TypeByExtension(strings.ToLower(path.Ext(sm[2])))
		if i := strings.IndexByte(mime, ';'); i > 0 {
			mime = mime[:i]
		}
		m.Attachments = append(m.Attachments, Attachment{MediaID: sm[2], Mime: firstOf(mime, "application/octet-stream"), Name: name})
	}
	content = reUpload.ReplaceAllString(content, "")
	m.Text = strings.TrimSpace(lisible(content))
	if m.ReplyText != "" {
		m.Text = quoteLine(m.ReplyText) + m.Text
	}
	return m
}

// trouverID: a message in memory by its id string. Call with p.mu held.
func (p *Pont) trouverID(id string) (string, *Message) {
	n, err := strconv.Atoi(id)
	if err != nil {
		return "", nil
	}
	return p.trouver(n)
}

// lisible: Zulip's mention and link syntax, as one reads it.
func lisible(s string) string {
	s = reMention.ReplaceAllString(s, "@$1")
	s = reGroupe.ReplaceAllString(s, "@$1")
	s = reLienFlux.ReplaceAllStringFunc(s, func(x string) string {
		sm := reLienFlux.FindStringSubmatch(x)
		if sm[2] != "" {
			return "#" + sm[1] + " > " + sm[2]
		}
		return "#" + sm[1]
	})
	return s
}

// reaction: a Zulip reaction. Call with p.mu held.
func (p *Pont) reaction(r zReaction) Reaction {
	e := ":" + r.EmojiName + ":"
	if r.ReactionType == "" || r.ReactionType == "unicode_emoji" {
		if u := codeVersEmoji(r.EmojiCode); u != "" {
			e = u
		}
	}
	out := Reaction{Emoji: e, FromMe: r.UserID == p.me, Actor: strconv.Itoa(r.UserID)}
	if !out.FromMe {
		out.Sender = p.userName(r.UserID)
	}
	return out
}

// codeVersEmoji: "1f44d" or "1f468-200d-1f4bb" → the emoji.
func codeVersEmoji(code string) string {
	if code == "" {
		return ""
	}
	var b strings.Builder
	for _, h := range strings.Split(code, "-") {
		n, err := strconv.ParseUint(h, 16, 32)
		if err != nil || n > unicode.MaxRune {
			return ""
		}
		b.WriteRune(rune(n))
	}
	return b.String()
}

// emojiVersCode: the emoji → Zulip's emoji_code (hex code points, without
// the variation selector).
func emojiVersCode(e string) string {
	var parts []string
	for _, r := range e {
		if r == 0xFE0F {
			continue
		}
		parts = append(parts, strconv.FormatInt(int64(r), 16))
	}
	return strings.Join(parts, "-")
}

// Zulip needs the emoji's name with its code: the common ones (Zulip's
// names, from its emoji set).
var nomsEmoji = map[string]string{
	"1f44d": "+1", "1f44e": "-1", "2764": "heart", "1f602": "joy", "1f62e": "open_mouth",
	"1f622": "cry", "1f621": "rage", "1f389": "tada", "1f525": "fire", "1f600": "grinning",
	"1f603": "smiley", "1f604": "smile", "1f601": "grin", "1f606": "laughing", "1f605": "sweat_smile",
	"1f923": "rolling_on_the_floor_laughing", "1f60a": "blush", "1f609": "wink", "1f60d": "heart_eyes",
	"1f914": "thinking", "1f44f": "clap", "1f64f": "pray", "1f440": "eyes", "2705": "check",
	"274c": "cross_mark", "1f4af": "100", "1f680": "rocket", "1f642": "slight_smile", "1f62d": "sob",
	"1f631": "scream", "1f44b": "wave", "1f4aa": "muscle", "2b50": "star", "1f937": "shrug",
	"1f44c": "ok", "1f62c": "grimacing", "1f4a1": "light_bulb",
}

// emojiVersZulip: (emoji_name, emoji_code) of a unicode emoji, or ok false.
// A ":name:" from the UI (a reaction it received) is taken as is.
func emojiVersZulip(e string) (name, code, typ string, ok bool) {
	e = strings.TrimSpace(e)
	if len(e) > 2 && strings.HasPrefix(e, ":") && strings.HasSuffix(e, ":") {
		n := strings.Trim(e, ":")
		for c, nn := range nomsEmoji {
			if nn == n {
				return n, c, "unicode_emoji", true
			}
		}
		return n, "", "", true // realm emoji: Zulip finds it by its name
	}
	code = emojiVersCode(e)
	if n := nomsEmoji[code]; n != "" {
		return n, code, "unicode_emoji", true
	}
	return "", "", "", false
}

// ---- Shared helpers (same as the other bridges) ----

// previewOf: a message's preview in the list.
func previewOf(text string, atts []Attachment) string {
	if len(atts) == 0 {
		return text
	}
	switch mime := atts[0].Mime; {
	case strings.HasPrefix(mime, "image/"):
		return firstOf(text, "📷 Photo")
	case strings.HasPrefix(mime, "video/"):
		return firstOf(text, "🎬 Vidéo")
	case strings.HasPrefix(mime, "audio/"):
		return firstOf(text, "🎤 Message vocal")
	default:
		return firstOf(text, "📎 "+firstOf(atts[0].Name, "Pièce jointe"))
	}
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if rs := []rune(s); len(rs) > n {
		return string(rs[:n-1]) + "…"
	}
	return s
}

func quoteLine(s string) string { return "↪ " + s + "\n" }

// ligneCitation: the quote line (without « ↪ ») of Zulip's quote-reply
// block: « Name : text » (« Vous » if the quoted message is mine), on one
// line, without the quoted message's own quote, 80 runes at most; an
// attachment alone becomes its kind. Call with p.mu held.
func (p *Pont) ligneCitation(nom, uid, raw string) string {
	if sm := reCitation.FindStringSubmatch(raw); sm != nil {
		raw = raw[len(sm[0]):]
	}
	uploads := reUpload.FindAllStringSubmatch(raw, -1)
	cite := shorten(lisible(reUpload.ReplaceAllString(raw, "")), 80)
	if cite == "" && len(uploads) > 0 {
		cite = mediaWord(mimepkg.TypeByExtension(strings.ToLower(path.Ext(uploads[0][2]))), firstOf(uploads[0][1], path.Base(uploads[0][2])))
	}
	qui := strings.TrimSpace(nom)
	if n, err := strconv.Atoi(uid); err == nil && n == p.me {
		qui = "Vous"
	}
	if qui == "" {
		return "« " + cite + " »"
	}
	return qui + " : " + cite
}

// mediaWord: an attachment's kind, as quotes show it.
func mediaWord(mime, name string) string {
	switch {
	case strings.HasPrefix(mime, "image/"):
		return "📷 Photo"
	case strings.HasPrefix(mime, "video/"):
		return "🎬 Vidéo"
	case strings.HasPrefix(mime, "audio/"):
		return "🎤 Message vocal"
	}
	return "📎 " + firstOf(name, "Pièce jointe")
}

// textBody: the text without the quoted line.
func textBody(m Message) string {
	if m.ReplyText != "" {
		return strings.TrimPrefix(m.Text, quoteLine(m.ReplyText))
	}
	return m.Text
}

// retired: a removed message (PROTOCOLE.md §5.14).
func retired(m Message) Message {
	m.Text, m.Attachments, m.ReplyTo, m.ReplyText, m.Reactions, m.Edited = "🚫 Message retiré", nil, "", "", nil, false
	m.System = "deleted"
	return m
}

// plier: lowercase, without accents (like the UI's `plier`).
func plier(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		r = unicode.ToLower(r)
		switch r {
		case 'à', 'â', 'ä', 'á', 'ã', 'å':
			r = 'a'
		case 'é', 'è', 'ê', 'ë':
			r = 'e'
		case 'î', 'ï', 'í', 'ì':
			r = 'i'
		case 'ô', 'ö', 'ó', 'ò', 'õ':
			r = 'o'
		case 'ù', 'û', 'ü', 'ú':
			r = 'u'
		case 'ç':
			r = 'c'
		case 'ñ':
			r = 'n'
		case 'ÿ', 'ý':
			r = 'y'
		case 'œ':
			b.WriteString("oe")
			continue
		case 'æ':
			b.WriteString("ae")
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// encoderHash: Zulip's URL fragment encoding (percent-encoding with '.').
func encoderHash(s string) string {
	return strings.ReplaceAll(url.PathEscape(s), "%", ".")
}
