package main

// GroupMe → Jasette: messages, attachments, likes.

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

// clePiece: an attachment's addresses (in its « key »).
type clePiece struct {
	URL   string `json:"u"`
	Thumb string `json:"t,omitempty"`
}

// reTaille: « https://i.groupme.com/1024x768.jpeg.<hash> ».
var reTaille = regexp.MustCompile(`/(\d{1,5})x(\d{1,5})\.([a-z]{3,4})\.`)

// imageDe: an image attachment (its size and type are in the address).
func imageDe(u string) Attachment {
	a := Attachment{MediaID: u, Mime: "image/jpeg", Name: "image.jpg"}
	if m := reTaille.FindStringSubmatch(u); m != nil {
		a.W, _ = strconv.ParseInt(m[1], 10, 64)
		a.H, _ = strconv.ParseInt(m[2], 10, 64)
		switch m[3] {
		case "png":
			a.Mime, a.Name = "image/png", "image.png"
		case "gif":
			a.Mime, a.Name = "image/gif", "image.gif"
		case "webp":
			a.Mime, a.Name = "image/webp", "image.webp"
		}
	}
	cle := clePiece{URL: u}
	if a.Mime != "image/gif" {
		// GroupMe's image service: « .large » is a ~960 px version.
		cle.Thumb = u + ".large"
	}
	a.Key, _ = json.Marshal(cle)
	return a
}

// emojiDeCode: a reaction's code (a unicode emoji; GroupMe's own
// « powerup » emojis are [pack, index] pairs: shown as ❤️).
func emojiDeCode(r gmReaction) string {
	var s string
	if r.Type == "unicode" && json.Unmarshal(r.Code, &s) == nil && s != "" {
		return s
	}
	return "❤️"
}

// convertir: a GroupMe message for Jasette. ok is false for what is not
// shown (an event that only removes another message).
func convertir(gm *gmMessage, conv, moi string) (Message, bool) {
	if gm == nil || gm.ID == "" {
		return Message{}, false
	}
	if gm.Event != nil && gm.Event.Type == "message.deleted" {
		return Message{}, false
	}
	m := Message{ID: gm.ID, Conv: conv, Time: gm.CreatedAt * 1000, Kind: "groupme", Status: "INCOMING_COMPLETE", avatar: gm.AvatarURL}
	auteur := gm.auteur()
	if gm.System || gm.SenderType == "system" {
		m.Kind = "admin"
	} else if auteur != "" && auteur == moi {
		m.FromMe = true
		m.Status = "OUTGOING_COMPLETE"
	} else {
		m.Sender = firstOf(gm.Name, "GroupMe")
		m.SenderID = auteur
	}
	texte := gm.texte()
	for _, a := range gm.Attachments {
		switch a.Type {
		case "image", "linked_image":
			if hoteMediaSur(a.URL) {
				m.Attachments = append(m.Attachments, imageDe(a.URL))
			}
		case "video":
			if hoteMediaSur(a.URL) {
				k, _ := json.Marshal(clePiece{URL: a.URL})
				m.Attachments = append(m.Attachments, Attachment{MediaID: a.URL, Key: k, Mime: "video/mp4", Name: "video.mp4"})
			}
		case "reply":
			m.ReplyTo = a.ReplyID
			m.baseReply = firstOf(a.BaseReplyID, a.ReplyID)
		case "mentions":
			for _, u := range a.UserIDs {
				if u == moi && moi != "" {
					m.MentionsMe = !m.FromMe
				}
			}
		case "location":
			texte = strings.TrimSpace(texte + "\n📍 " + firstOf(a.Name, "Position"))
		case "file":
			texte = strings.TrimSpace(texte + "\n📎 Pièce jointe")
		}
	}
	m.Text = texte
	if len(m.Attachments) > 0 {
		m.Media = m.Attachments[0].Name
	}
	m.Reactions = reactionsDe(gm, moi)
	if gm.DeletedAt > 0 {
		m = retired(m)
	}
	return m, true
}

func reactionsDe(gm *gmMessage, moi string) []Reaction {
	var l []Reaction
	if len(gm.Reactions) > 0 {
		for _, r := range gm.Reactions {
			e := emojiDeCode(r)
			for _, u := range r.UserIDs {
				l = append(l, Reaction{Emoji: e, FromMe: u == moi, Actor: u})
			}
		}
		return l
	}
	for _, u := range gm.FavoritedBy {
		l = append(l, Reaction{Emoji: "❤️", FromMe: u == moi, Actor: u})
	}
	return l
}

// citer: puts the quoted message at the head of a reply. cite nil: not in
// memory.
func citer(m *Message, cite *Message) {
	if m.ReplyTo == "" || m.ReplyText != "" {
		return
	}
	ligne := "Message"
	if cite != nil {
		qui := "Vous"
		if !cite.FromMe {
			qui = cite.Sender
		}
		t := shorten(textBody(*cite), 80)
		if t == "" {
			t = apercu(*cite)
		}
		ligne = "« " + t + " »"
		if qui != "" {
			ligne = qui + " : " + t
		}
		m.ReplyToMe = cite.FromMe && !m.FromMe
	}
	m.ReplyText = ligne
	m.Text = quoteLine(ligne) + m.Text
}

// citerDans: citer with the quoted message from memory; when it has left
// memory, the quote already known for this message (an update) rather
// than « Message ». Call with p.mu held.
func (p *Pont) citerDans(m *Message, conv string) {
	cite := p.recalled(conv, m.ReplyTo)
	if cite == nil {
		if old := p.recalled(conv, m.ID); old != nil && old.ReplyTo == m.ReplyTo && old.ReplyText != "" && m.ReplyText == "" {
			m.ReplyText, m.ReplyToMe = old.ReplyText, old.ReplyToMe
			m.Text = quoteLine(old.ReplyText) + m.Text
			return
		}
	}
	citer(m, cite)
}

func quoteLine(s string) string { return "↪ " + s + "\n" }

func textBody(m Message) string {
	if m.ReplyText != "" {
		return strings.TrimPrefix(m.Text, quoteLine(m.ReplyText))
	}
	return m.Text
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if rs := []rune(s); len(rs) > n {
		return string(rs[:n-1]) + "…"
	}
	return s
}

// apercu: a message's preview in the list.
func apercu(m Message) string {
	if m.System == "deleted" {
		return m.Text
	}
	t := shorten(textBody(m), 140)
	if len(m.Attachments) == 0 {
		return t
	}
	if strings.HasPrefix(m.Attachments[0].Mime, "video/") {
		return firstOf(t, "🎬 Vidéo")
	}
	return firstOf(t, "📷 Photo")
}

// apercuGroupe: a group's preview from the list (messages.preview).
func apercuGroupe(g *gmGroupe) string {
	pv := g.Messages.Preview
	t := ""
	if pv.Text != nil {
		t = shorten(*pv.Text, 140)
	}
	if t == "" {
		for _, a := range pv.Attachments {
			if a.Type == "image" || a.Type == "linked_image" {
				t = "📷 Photo"
				break
			}
			if a.Type == "video" {
				t = "🎬 Vidéo"
				break
			}
		}
	}
	return t
}

// retired: a removed message; it stays, struck through.
func retired(m Message) Message {
	m.Text, m.Media, m.Attachments, m.ReplyTo, m.ReplyText, m.Reactions = "🚫 Message retiré", "", nil, "", "", nil
	m.System = "deleted"
	return m
}

// idConvDirecte: GroupMe's id of a direct conversation, « <small>+<large> ».
func idConvDirecte(a, b string) string {
	ia, ea := strconv.ParseUint(a, 10, 64)
	ib, eb := strconv.ParseUint(b, 10, 64)
	if ea == nil && eb == nil {
		if ia > ib {
			a, b = b, a
		}
	} else if a > b {
		a, b = b, a
	}
	return a + "+" + b
}
