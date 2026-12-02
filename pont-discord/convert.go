package main

// Conversion of Discord messages to Jasette's format. Nothing here
// talks to the network: these functions are tested alone (convert_test.go).

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// The epoch of Discord ids ("snowflakes"): 2015-01-01.
const discordEpoch = 1420070400000

// snowflakeTime: the moment (ms) the id was created; 0 if unreadable.
func snowflakeTime(id string) int64 {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil || n == 0 {
		return 0
	}
	return int64(n>>22) + discordEpoch
}

// compareIDs compares two snowflakes (-1, 0, 1); empty = the smallest.
func compareIDs(a, b string) int {
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

// generateNonce: a snowflake of the current time, as the web client (and
// mautrix-discord) puts in each send.
func generateNonce() string {
	return strconv.FormatInt((time.Now().UnixMilli()-discordEpoch)<<22, 10)
}

// resolver: the names known to the bridge (people, channels).
type resolver interface {
	userName(id string) string
	channelName(id string) string
	meID() string
}

var (
	reUser    = regexp.MustCompile(`<@!?(\d+)>`)
	reRole    = regexp.MustCompile(`<@&(\d+)>`)
	reChannel = regexp.MustCompile(`<#(\d+)>`)
	reEmoji   = regexp.MustCompile(`<a?:([A-Za-z0-9_~\-]+):\d+>`)
	reTime    = regexp.MustCompile(`<t:(-?\d+)(?::([tTdDfFR]))?>`)
	reCommand = regexp.MustCompile(`</([^:>]+):\d+>`)
)

// renderContent: a message's text, with mentions and server emojis
// replaced by their name. Formatting (**bold**, `code`…) stays as
// is, like in Discord's notifications.
func renderContent(s string, r resolver) string {
	if !strings.Contains(s, "<") {
		return s
	}
	s = reUser.ReplaceAllStringFunc(s, func(m string) string {
		id := reUser.FindStringSubmatch(m)[1]
		if n := r.userName(id); n != "" {
			return "@" + n
		}
		return "@quelqu'un"
	})
	s = reRole.ReplaceAllString(s, "@rôle")
	s = reChannel.ReplaceAllStringFunc(s, func(m string) string {
		id := reChannel.FindStringSubmatch(m)[1]
		if n := r.channelName(id); n != "" {
			return "#" + n
		}
		return "#salon"
	})
	s = reEmoji.ReplaceAllString(s, ":$1:")
	s = reCommand.ReplaceAllString(s, "/$1")
	s = reTime.ReplaceAllStringFunc(s, func(m string) string {
		sub := reTime.FindStringSubmatch(m)
		n, err := strconv.ParseInt(sub[1], 10, 64)
		if err != nil {
			return m
		}
		t := time.Unix(n, 0).Local()
		switch sub[2] {
		case "t":
			return t.Format("15:04")
		case "T":
			return t.Format("15:04:05")
		case "d", "D":
			return t.Format("2006-01-02")
		default:
			return t.Format("2006-01-02 15:04")
		}
	})
	return s
}

// emojiText: a reaction's emoji; ":name:" for a server emoji.
func emojiText(e *discordgo.Emoji) string {
	if e == nil {
		return ""
	}
	if e.ID != "" {
		return ":" + e.Name + ":"
	}
	return e.Name
}

// emojiAPI: the emoji as the API expects it in a reaction's URL.
func emojiAPI(e *discordgo.Emoji) string {
	if e.ID != "" {
		return e.Name + ":" + e.ID
	}
	return e.Name
}

// mediaKey: what's needed to find an attachment again (Attachment.Key).
type mediaKey struct {
	URL     string `json:"u"`
	Channel string `json:"c,omitempty"`
	Message string `json:"m,omitempty"`
	ID      string `json:"a,omitempty"`
	// Dimensions and size: what's needed to request a thumbnail (media.go).
	W    int `json:"w,omitempty"`
	H    int `json:"h,omitempty"`
	Size int `json:"s,omitempty"`
}

func attachmentsOf(m *discordgo.Message) []Attachment {
	var out []Attachment
	for _, a := range m.Attachments {
		if a == nil || a.URL == "" {
			continue
		}
		mime := a.ContentType
		if i := strings.IndexByte(mime, ';'); i > 0 {
			mime = strings.TrimSpace(mime[:i])
		}
		if mime == "" {
			mime = mimeFromName(a.Filename)
		}
		name := a.Filename
		if m.Flags&discordgo.MessageFlagsIsVoiceMessage != 0 && strings.HasPrefix(mime, "audio/") {
			name = "message vocal"
		}
		key, _ := json.Marshal(mediaKey{URL: a.URL, Channel: m.ChannelID, Message: m.ID, ID: a.ID, W: a.Width, H: a.Height, Size: a.Size})
		out = append(out, Attachment{
			MediaID: "dc:" + a.ID,
			Key:     key,
			Mime:    mime,
			Name:    name,
			Size:    int64(a.Size),
			W:       int64(a.Width),
			H:       int64(a.Height),
		})
	}
	return out
}

func mimeFromName(name string) string {
	ext := strings.ToLower(name[strings.LastIndexByte(name, '.')+1:])
	switch ext {
	case "jpg", "jpeg":
		return "image/jpeg"
	case "png":
		return "image/png"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	case "mp4":
		return "video/mp4"
	case "webm":
		return "video/webm"
	case "mov":
		return "video/quicktime"
	case "ogg":
		return "audio/ogg"
	case "mp3":
		return "audio/mpeg"
	case "pdf":
		return "application/pdf"
	}
	return "application/octet-stream"
}

func mediaSummary(atts []Attachment) string {
	if len(atts) == 0 {
		return ""
	}
	return firstOf(atts[0].Name, atts[0].Mime, "pièce jointe")
}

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

// linkPreviewOf: the first link's preview, as Discord built it
// (embed "link", "article", "video"…). The image is an https URL
// the UI fetches itself (same safeguards as its previews).
func linkPreviewOf(m *discordgo.Message) *LinkPreview {
	for _, e := range m.Embeds {
		if e == nil || e.URL == "" {
			continue
		}
		switch e.Type {
		case discordgo.EmbedTypeLink, discordgo.EmbedTypeArticle, discordgo.EmbedTypeVideo, discordgo.EmbedTypeImage, discordgo.EmbedTypeGifv:
		default:
			continue
		}
		title, desc := strings.TrimSpace(e.Title), strings.TrimSpace(e.Description)
		if title == "" && desc == "" {
			continue
		}
		lp := &LinkPreview{URL: e.URL, Title: title, Description: shorten(desc, 300)}
		if e.Provider != nil {
			lp.Site = e.Provider.Name
		}
		if lp.Site == "" {
			if u, err := url.Parse(e.URL); err == nil {
				lp.Site = u.Hostname()
			}
		}
		img := ""
		if e.Thumbnail != nil {
			img = e.Thumbnail.URL
		} else if e.Image != nil {
			img = e.Image.URL
		}
		if strings.HasPrefix(img, "https://") {
			lp.ImageURL = img
		}
		return lp
	}
	return nil
}

// embedText: the text of a message with no content, made only of a rich
// embed (an application's message, for example).
func embedText(m *discordgo.Message) string {
	for _, e := range m.Embeds {
		if e == nil {
			continue
		}
		parts := []string{}
		if e.Title != "" {
			parts = append(parts, e.Title)
		}
		if e.Description != "" {
			parts = append(parts, e.Description)
		}
		if len(parts) == 0 && e.URL != "" {
			parts = append(parts, e.URL)
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n")
		}
	}
	return ""
}

// systemText: the text of a service message (added to group, call…);
// empty for an ordinary message.
func systemText(m *discordgo.Message, who string, r resolver) string {
	target := func() string {
		if len(m.Mentions) > 0 && m.Mentions[0] != nil {
			if n := r.userName(m.Mentions[0].ID); n != "" {
				return n
			}
			return m.Mentions[0].DisplayName()
		}
		return "quelqu'un"
	}
	switch m.Type {
	case discordgo.MessageTypeRecipientAdd:
		return who + " a ajouté " + target()
	case discordgo.MessageTypeRecipientRemove:
		t := target()
		if m.Author != nil && len(m.Mentions) > 0 && m.Mentions[0] != nil && m.Mentions[0].ID == m.Author.ID {
			return who + " a quitté le groupe"
		}
		return who + " a retiré " + t
	case discordgo.MessageTypeCall:
		return "📞 " + who + " a lancé un appel"
	case discordgo.MessageTypeChannelNameChange:
		return who + " a renommé le groupe : " + m.Content
	case discordgo.MessageTypeChannelIconChange:
		return who + " a changé l'image du groupe"
	case discordgo.MessageTypeChannelPinnedMessage:
		return who + " a épinglé un message"
	}
	return ""
}

// reactionsOf: reactions as Discord gives them with a message
// (a count per emoji, and "me"): one entry per person, the others'
// without a name (Discord doesn't say who, only how many).
func reactionsOf(m *discordgo.Message) []Reaction {
	var out []Reaction
	for _, r := range m.Reactions {
		if r == nil || r.Emoji == nil {
			continue
		}
		e := emojiText(r.Emoji)
		n := r.Count
		if r.Me {
			out = append(out, Reaction{Emoji: e, FromMe: true})
			n--
		}
		for i := 0; i < n && i < 50; i++ {
			out = append(out, Reaction{Emoji: e})
		}
	}
	return out
}

// convertMessage: a Discord message for the UI. "reply" is the
// quoted message, if known (otherwise ReferencedMessage, if present).
func convertMessage(m *discordgo.Message, r resolver) Message {
	me := r.meID()
	fromMe := m.Author != nil && m.Author.ID == me
	who := ""
	if m.Author != nil {
		who = firstOf(r.userName(m.Author.ID), m.Author.DisplayName())
	}
	ts := m.Timestamp.UnixMilli()
	if m.Timestamp.IsZero() {
		ts = snowflakeTime(m.ID)
	}
	out := Message{
		ID:     m.ID,
		Conv:   m.ChannelID,
		FromMe: fromMe,
		Time:   ts,
		Kind:   "discord",
		Status: "INCOMING_COMPLETE",
	}
	if fromMe {
		out.Status = "OUTGOING_COMPLETE"
	} else {
		out.Sender = who
	}
	if sys := systemText(m, firstOf(who, "Quelqu'un"), r); sys != "" {
		out.Kind = "admin"
		out.Text = sys
		return out
	}
	body := renderContent(m.Content, r)
	atts := attachmentsOf(m)
	if body == "" && len(atts) == 0 {
		body = embedText(m)
	}
	for _, s := range m.StickerItems {
		if s != nil {
			body = strings.TrimSpace(body + "\n🏷️ " + s.Name)
		}
	}
	if body == "" && len(atts) == 0 && len(m.MessageSnapshots) > 0 {
		body = "↗️ Message transféré"
		if snap := m.MessageSnapshots[0].Message; snap != nil {
			fwd := renderContent(snap.Content, r)
			atts = attachmentsOf(&discordgo.Message{ID: m.ID, ChannelID: m.ChannelID, Attachments: snap.Attachments, Flags: snap.Flags})
			if fwd != "" {
				body += "\n" + fwd
			}
		}
	}
	if m.Poll != nil {
		body = strings.TrimSpace(body + "\n📊 " + m.Poll.Question.Text)
	}
	out.Text = body
	out.Attachments = atts
	out.Media = mediaSummary(atts)
	out.Reactions = reactionsOf(m)
	out.LinkPreview = linkPreviewOf(m)
	if m.MessageReference != nil && m.MessageReference.MessageID != "" && m.Type == discordgo.MessageTypeReply {
		out.ReplyTo = m.MessageReference.MessageID
		if ref := m.ReferencedMessage; ref != nil {
			qwho := "Vous"
			if ref.Author == nil || ref.Author.ID != me {
				qwho = ""
				if ref.Author != nil {
					qwho = firstOf(r.userName(ref.Author.ID), ref.Author.DisplayName())
				}
			}
			quoted := shorten(renderContent(ref.Content, r), 80)
			if quoted == "" {
				quoted = previewOf("", attachmentsOf(ref))
			}
			line := "« " + quoted + " »"
			if qwho != "" {
				line = qwho + " : " + quoted
			}
			out.ReplyText = line
			out.Text = quoteLine(line) + out.Text
		} else {
			out.ReplyText = "Message supprimé"
			out.Text = quoteLine(out.ReplyText) + out.Text
		}
	}
	return out
}

// keepQuote: an update without the quoted message (Discord doesn't always
// send referenced_message again) keeps the quote already known instead of
// turning it into « Message supprimé ».
func keepQuote(m *Message, dm *discordgo.Message, old *Message) {
	if dm.ReferencedMessage != nil || old == nil || old.ReplyText == "" || m.ReplyTo == "" || m.ReplyTo != old.ReplyTo {
		return
	}
	body := textBody(*m)
	m.ReplyText = old.ReplyText
	m.Text = quoteLine(old.ReplyText) + body
}

// retired: a removed message; it stays, struck through, like on the other services.
func retired(m Message) Message {
	m.Text, m.Media, m.Attachments, m.ReplyTo, m.ReplyText, m.Reactions, m.LinkPreview = "🚫 Message retiré", "", nil, "", "", nil, nil
	m.System = "deleted"
	return m
}

// textBody: a message's text without the quoted line (for previews).
func textBody(m Message) string {
	if m.ReplyText != "" {
		return strings.TrimPrefix(m.Text, quoteLine(m.ReplyText))
	}
	return m.Text
}

func errorText(err error) string {
	if re, ok := err.(*discordgo.RESTError); ok && re.Message != nil {
		return fmt.Sprintf("%s (code %d)", re.Message.Message, re.Message.Code)
	}
	return err.Error()
}
