package main

// Matrix events as Jasette messages: text, media, replies, edits,
// redactions, encrypted events not (yet) readable.

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"maunium.net/go/mautrix/event"
)

// Fixed texts (PROTOCOLE.md §5.14: the clients translate them).
const (
	texteRetire      = "🚫 Message retiré"
	texteEnAttente   = "🔒 Message chiffré pas encore lisible"
	texteIndechiffre = "🔒 Message chiffré illisible (clé manquante)"
)

// The longest text sent at once (Matrix has no hard limit, servers cap
// events at 64 KiB).
const maxTexte = 30000

func itoa(n int) string { return strconv.Itoa(n) }

func shorten(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

func quoteLine(s string) string { return "↪ " + s + "\n" }

// ligneCitation: a reply's quote line (without « ↪ »): « Name : text », or
// « « text » » when the author is unknown.
func ligneCitation(qui, cite string) string {
	if qui == "" {
		return "« " + cite + " »"
	}
	return qui + " : " + cite
}

// citeDe: the quote of a stored message: its author (« Vous » if mine) and
// its text, without its own quote line, on one line.
func citeDe(old Message, nom func(string) string) string {
	qui := "Vous"
	if !old.FromMe {
		qui = firstOf(old.Sender, nom(old.SenderID))
	}
	cite := old.Text
	if old.ReplyText != "" {
		cite = strings.TrimPrefix(cite, quoteLine(old.ReplyText))
	}
	cite = shorten(strings.Join(strings.Fields(cite), " "), 80)
	if cite == "" {
		cite = apercu(old)
	}
	if cite == "" {
		return ""
	}
	return ligneCitation(qui, cite)
}

// citationRepli: the quote carried by a reply's fallback (« > <@a:b> text »,
// older clients), for when the quoted event isn't in memory. Empty if none.
func citationRepli(body, me string, nom func(string) string) string {
	if !strings.HasPrefix(body, "> ") {
		return ""
	}
	var lignes []string
	for _, l := range strings.Split(body, "\n") {
		if !strings.HasPrefix(l, ">") {
			break
		}
		lignes = append(lignes, strings.TrimSpace(strings.TrimPrefix(l, ">")))
	}
	if len(lignes) == 0 {
		return ""
	}
	qui := ""
	premiere := strings.TrimPrefix(lignes[0], "* ")
	if strings.HasPrefix(premiere, "<") {
		if uid, reste, ok := strings.Cut(premiere[1:], ">"); ok && strings.HasPrefix(uid, "@") {
			if uid == me {
				qui = "Vous"
			} else {
				qui = nom(uid)
			}
			lignes[0] = reste
		}
	}
	cite := shorten(strings.Join(strings.Fields(strings.Join(lignes, " ")), " "), 80)
	if cite == "" {
		return ""
	}
	return ligneCitation(qui, cite)
}

// estMessage: the kinds of events shown as messages.
func estMessage(t string) bool { return t == "m.room.message" || t == "m.sticker" }

// contenuMessage: an event's m.room.message content.
func contenuMessage(ev *event.Event) *event.MessageEventContent {
	var c event.MessageEventContent
	_ = json.Unmarshal(ev.Content.VeryRaw, &c)
	if len(ev.Content.VeryRaw) == 0 && ev.Content.Raw != nil {
		b, _ := json.Marshal(ev.Content.Raw)
		_ = json.Unmarshal(b, &c)
	}
	return &c
}

// remplace: the event id an edit (m.replace) targets, empty otherwise.
func remplace(ev *event.Event) string {
	c := contenuMessage(ev)
	if c.RelatesTo != nil && c.RelatesTo.Type == event.RelReplace && c.NewContent != nil {
		return string(c.RelatesTo.EventID)
	}
	return ""
}

// base: the common fields of a message from this event.
func base(ev *event.Event, conv, me string, nom func(string) string) Message {
	m := Message{
		ID:     string(ev.ID),
		Conv:   conv,
		FromMe: string(ev.Sender) == me,
		Time:   ev.Timestamp,
		Kind:   "matrix",
		Status: "INCOMING_COMPLETE",
	}
	if m.FromMe {
		m.Status = "OUTGOING_COMPLETE"
	} else {
		m.Sender = nom(string(ev.Sender))
		m.SenderID = string(ev.Sender)
	}
	return m
}

// redige: the event was redacted (its content is gone).
func redige(ev *event.Event) bool {
	return ev.Unsigned.RedactedBecause != nil
}

// convertir: an m.room.message (or m.sticker) event as a Jasette message.
// nom: a person's name. ok is false if the event is not shown on its own
// (an edit, an unknown or empty type).
func convertir(ev *event.Event, conv, me string, nom func(string) string) (Message, bool) {
	if !estMessage(ev.Type.Type) {
		return Message{}, false
	}
	m := base(ev, conv, me, nom)
	if redige(ev) {
		return retire(m), true
	}
	c := contenuMessage(ev)
	if c.RelatesTo != nil && c.RelatesTo.Type == event.RelReplace && c.NewContent != nil {
		return Message{}, false
	}
	remplirContenu(&m, c, ev.Type.Type == "m.sticker", nom(string(ev.Sender)))
	if m.Text == "" && len(m.Attachments) == 0 {
		return Message{}, false
	}
	if c.RelatesTo != nil {
		if r := c.RelatesTo.GetNonFallbackReplyTo(); r != "" {
			m.ReplyTo = string(r)
			m.citeRepli = citationRepli(c.Body, me, nom)
		}
	}
	if c.Mentions != nil && !m.FromMe {
		if c.Mentions.Room {
			m.MentionsMe = true
		}
		for _, u := range c.Mentions.UserIDs {
			if string(u) == me {
				m.MentionsMe = true
			}
		}
	}
	return m, true
}

// remplirContenu: text and attachment of a message content (also used for
// an edit's m.new_content).
func remplirContenu(m *Message, c *event.MessageEventContent, sticker bool, auteur string) {
	body := c.Body
	if c.RelatesTo != nil && c.RelatesTo.GetReplyTo() != "" {
		body = event.TrimReplyFallbackText(body)
	}
	m.Attachments = nil
	switch {
	case sticker || c.MsgType == event.MsgImage || c.MsgType == event.MsgVideo || c.MsgType == event.MsgAudio || c.MsgType == event.MsgFile:
		a := Attachment{}
		if c.File != nil {
			a.MediaID = string(c.File.URL)
			a.Key, _ = json.Marshal(c.File)
		} else {
			a.MediaID = string(c.URL)
		}
		if c.Info != nil {
			a.Mime = c.Info.MimeType
			a.Size = int64(c.Info.Size)
			a.W, a.H = int64(c.Info.Width), int64(c.Info.Height)
		}
		a.Name = firstOf(c.FileName, body)
		if a.Mime == "" {
			switch {
			case sticker || c.MsgType == event.MsgImage:
				a.Mime = "image/png"
			case c.MsgType == event.MsgVideo:
				a.Mime = "video/mp4"
			case c.MsgType == event.MsgAudio:
				a.Mime = "audio/ogg"
			default:
				a.Mime = "application/octet-stream"
			}
		}
		if a.MediaID != "" {
			m.Attachments = []Attachment{a}
		}
		// A caption (MSC2530): body differs from the file name.
		m.Text = ""
		if c.FileName != "" && body != c.FileName {
			m.Text = body
		}
		if len(m.Attachments) == 0 {
			m.Text = firstOf(body, "📎 Pièce jointe")
		}
	case c.MsgType == event.MsgEmote:
		m.Text = "* " + auteur + " " + body
	case c.MsgType == event.MsgLocation:
		m.Text = "📍 " + firstOf(body, c.GeoURI)
	default:
		m.Text = body
	}
}

// retire: a removed message (§5.14 « deleted »).
func retire(m Message) Message {
	m.Text, m.System = texteRetire, "deleted"
	m.Kind = "admin"
	m.Attachments = nil
	m.Reactions = nil
	m.ReplyTo, m.ReplyText = "", ""
	m.Edited = false
	m.enAttente = false
	return m
}

// chiffre: an encrypted event we cannot read (yet: enAttente; or for good:
// system « undecryptable »).
func chiffre(ev *event.Event, conv, me string, nom func(string) string, definitif bool) Message {
	m := base(ev, conv, me, nom)
	if definitif {
		m.Text, m.System = texteIndechiffre, "undecryptable"
	} else {
		m.Text, m.enAttente = texteEnAttente, true
	}
	return m
}

// apercu: the list text for a message.
func apercu(m Message) string {
	if m.Kind == "admin" {
		return m.Text
	}
	t := strings.TrimSpace(m.Text)
	if t == "" && len(m.Attachments) > 0 {
		switch mime := m.Attachments[0].Mime; {
		case strings.HasPrefix(mime, "image/"):
			t = "📷 Photo"
		case strings.HasPrefix(mime, "video/"):
			t = "🎬 Vidéo"
		case strings.HasPrefix(mime, "audio/"):
			t = "🎤 Audio"
		default:
			t = "📎 Pièce jointe"
		}
	}
	return shorten(t, 120)
}

// mentionne: the text names me (my display name or my localpart, as a
// whole word).
func mentionne(text string, noms ...string) bool {
	l := strings.ToLower(text)
	for _, n := range noms {
		n = strings.ToLower(strings.TrimSpace(n))
		if utf8.RuneCountInString(n) < 2 {
			continue
		}
		for i := strings.Index(l, n); i >= 0; {
			debut := i == 0 || !estCarNom(lastRune(l[:i]))
			fin := i+len(n) >= len(l) || !estCarNom(firstRune(l[i+len(n):]))
			if debut && fin {
				return true
			}
			j := strings.Index(l[i+1:], n)
			if j < 0 {
				break
			}
			i += 1 + j
		}
	}
	return false
}

func estCarNom(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '.'
}

func lastRune(s string) rune {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}

func firstRune(s string) rune {
	r, _ := utf8.DecodeRuneInString(s)
	return r
}

// cleReaction: an annotation's key as shown (emoji, or :shortcode: for a
// custom image reaction).
func cleReaction(key string) string {
	if strings.HasPrefix(key, "mxc://") {
		return ":image:"
	}
	return key
}

// estMXID: « @local:server ».
func estMXID(s string) bool {
	return strings.HasPrefix(s, "@") && strings.Contains(s, ":") && !strings.ContainsAny(s, " \t\n")
}

// idSalon: a room id or alias as given (« !…», « #…:server »).
func estIDSalon(s string) bool { return strings.HasPrefix(s, "!") }
func estAlias(s string) bool   { return strings.HasPrefix(s, "#") && strings.Contains(s, ":") }
