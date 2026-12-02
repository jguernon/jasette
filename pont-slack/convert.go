package main

// Slack → Jasette: timestamps, mrkdwn text, messages.

import (
	"encoding/json"
	"strconv"
	"strings"
)

// ---- Timestamps (« 1700000000.123456 ») ----

// tsParts: seconds and microseconds of a Slack ts.
func tsParts(ts string) (int64, int64) {
	sec, frac, _ := strings.Cut(ts, ".")
	s, _ := strconv.ParseInt(sec, 10, 64)
	if len(frac) > 6 {
		frac = frac[:6]
	}
	for len(frac) < 6 {
		frac += "0"
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	return s, f
}

// tsMillis: a ts in milliseconds.
func tsMillis(ts string) int64 {
	if ts == "" {
		return 0
	}
	s, f := tsParts(ts)
	return s*1000 + f/1000
}

// compareTS: -1, 0 or 1 (an empty ts comes first).
func compareTS(a, b string) int {
	if a == b {
		return 0
	}
	if a == "" {
		return -1
	}
	if b == "" {
		return 1
	}
	as, af := tsParts(a)
	bs, bf := tsParts(b)
	switch {
	case as < bs || (as == bs && af < bf):
		return -1
	case as > bs || (as == bs && af > bf):
		return 1
	}
	return 0
}

// ---- mrkdwn → plain text ----

// resolveur: what the text needs to know (names of people and channels).
type resolveur interface {
	nomPersonne(team, uid string) string
	nomCanal(team, cid string) string
}

// rendre: Slack's mrkdwn as Jasette shows it: mentions by name, links
// « label (address) », entities decoded, known :codes: as emojis.
func rendre(texte, team string, r resolveur) string {
	var b strings.Builder
	s := texte
	for {
		i := strings.IndexByte(s, '<')
		if i < 0 {
			b.WriteString(decoder(s))
			break
		}
		j := strings.IndexByte(s[i:], '>')
		if j < 0 {
			b.WriteString(decoder(s))
			break
		}
		b.WriteString(decoder(s[:i]))
		b.WriteString(lien(s[i+1:i+j], team, r))
		s = s[i+j+1:]
	}
	return remplacerCodes(b.String())
}

// lien: one « <…> » element.
func lien(x, team string, r resolveur) string {
	cible, etiquette, aEtiquette := strings.Cut(x, "|")
	etiquette = decoder(etiquette)
	switch {
	case strings.HasPrefix(cible, "@"):
		uid := cible[1:]
		if n := r.nomPersonne(team, uid); n != "" {
			return "@" + n
		}
		if aEtiquette && etiquette != "" {
			return "@" + strings.TrimPrefix(etiquette, "@")
		}
		return "@" + uid
	case strings.HasPrefix(cible, "#"):
		cid := cible[1:]
		if aEtiquette && etiquette != "" {
			return "#" + etiquette
		}
		if n := r.nomCanal(team, cid); n != "" {
			return "#" + n
		}
		return "#" + cid
	case strings.HasPrefix(cible, "!"):
		cmd := cible[1:]
		switch {
		case cmd == "here" || cmd == "channel" || cmd == "everyone":
			return "@" + cmd
		case aEtiquette && etiquette != "":
			return etiquette
		case strings.HasPrefix(cmd, "subteam^"):
			return "@groupe"
		}
		return "@" + cmd
	}
	adresse := decoder(cible)
	if strings.HasPrefix(adresse, "mailto:") {
		return firstOf(etiquette, strings.TrimPrefix(adresse, "mailto:"))
	}
	if !aEtiquette || etiquette == "" || etiquette == adresse {
		return adresse
	}
	return etiquette + " (" + adresse + ")"
}

func decoder(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(s)
}

// mentionneMoi: « <@me> », or @here/@channel/@everyone.
func mentionneMoi(texte, moi string) bool {
	if moi != "" && (strings.Contains(texte, "<@"+moi+">") || strings.Contains(texte, "<@"+moi+"|")) {
		return true
	}
	return strings.Contains(texte, "<!here") || strings.Contains(texte, "<!channel") || strings.Contains(texte, "<!everyone")
}

// ---- Messages ----

// clePiece: what is needed to find a file again (in the attachment's « key »).
type clePiece struct {
	Team  string `json:"team"`
	URL   string `json:"u"`           // the original (url_private_download)
	Thumb string `json:"t,omitempty"` // an image's thumbnail (~1024 px)
}

func piecesDe(team string, fs []slackFichier) []Attachment {
	var l []Attachment
	for _, f := range fs {
		if f.ID == "" || f.Mode == "tombstone" || f.Mode == "hidden_by_limit" {
			continue
		}
		u := firstOf(f.URLDownload, f.URLPrivate)
		if u == "" {
			continue
		}
		cle := clePiece{Team: team, URL: u}
		if strings.HasPrefix(f.Mimetype, "image/") && f.Mimetype != "image/gif" {
			cle.Thumb = firstOf(f.Thumb1024, f.Thumb720, f.Thumb480)
		}
		k, _ := json.Marshal(cle)
		l = append(l, Attachment{
			MediaID: team + ":" + f.ID, Key: k, Mime: firstOf(f.Mimetype, "application/octet-stream"),
			Name: firstOf(f.Name, f.Title, "fichier"), Size: f.Size, W: f.OriginalW, H: f.OriginalH,
		})
	}
	return l
}

func mediaSummary(atts []Attachment) string {
	if len(atts) == 0 {
		return ""
	}
	return firstOf(atts[0].Name, atts[0].Mime, "pièce jointe")
}

// apercu: a message's preview in the list.
func apercu(m Message) string {
	if m.System == "deleted" {
		return m.Text
	}
	text := textBody(m)
	if len(m.Attachments) == 0 {
		return shorten(text, 140)
	}
	switch mime := m.Attachments[0].Mime; {
	case strings.HasPrefix(mime, "image/"):
		return firstOf(shorten(text, 140), "📷 Photo")
	case strings.HasPrefix(mime, "video/"):
		return firstOf(shorten(text, 140), "🎬 Vidéo")
	case strings.HasPrefix(mime, "audio/"):
		return firstOf(shorten(text, 140), "🎤 Message vocal")
	}
	return firstOf(shorten(text, 140), "📎 "+firstOf(m.Attachments[0].Name, "Pièce jointe"))
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if rs := []rune(s); len(rs) > n {
		return string(rs[:n-1]) + "…"
	}
	return s
}

func quoteLine(s string) string { return "↪ " + s + "\n" }

// textBody: a message's text without the quoted line.
func textBody(m Message) string {
	if m.ReplyText != "" {
		return strings.TrimPrefix(m.Text, quoteLine(m.ReplyText))
	}
	return m.Text
}

// retired: a removed message; it stays, struck through, like on the other services.
func retired(m Message) Message {
	m.Text, m.Media, m.Attachments, m.ReplyTo, m.ReplyText, m.Reactions, m.LinkPreview = "🚫 Message retiré", "", nil, "", "", nil, nil
	m.System, m.Edited = "deleted", false
	return m
}

// apercuLien: the first link unfurl Slack attached.
func apercuLien(ps []slackPiece) *LinkPreview {
	for _, a := range ps {
		u := firstOf(a.FromURL, a.OriginalURL, a.TitleLink)
		if u == "" || a.IsMsgUnfurl || !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
			continue
		}
		lp := &LinkPreview{URL: u, Title: a.Title, Description: shorten(a.Text, 300), Site: a.ServiceName}
		if img := firstOf(a.ImageURL, a.ThumbURL); strings.HasPrefix(img, "https://") {
			lp.ImageURL = img
		}
		if lp.Title == "" && lp.Description == "" {
			continue
		}
		return lp
	}
	return nil
}

// texteAdmin: whether a subtype is a channel event (kind « admin »), and its
// French text when Slack's own (English) one is replaced (the clients
// translate these shapes, PROTOCOLE.md §5.14).
func texteAdmin(m *slackMsg, qui string) (string, bool) {
	switch m.Subtype {
	case "channel_join", "group_join":
		return qui + " a rejoint le groupe", true
	case "channel_leave", "group_leave":
		return qui + " a quitté le groupe", true
	case "channel_name", "group_name", "channel_topic", "group_topic", "channel_purpose", "group_purpose", "pinned_item", "channel_archive", "channel_unarchive", "bot_add", "bot_remove":
		return "", true
	}
	return "", false
}

// convertir: a Slack message for Jasette. « team » and « conv » locate it;
// r names people and channels. ok is false for what is not shown.
func convertir(sm *slackMsg, team, conv, moi string, r resolveur) (Message, bool) {
	if sm == nil || sm.TS == "" || sm.Hidden {
		return Message{}, false
	}
	switch sm.Subtype {
	case "message_changed", "message_deleted", "message_replied", "channel_marked", "group_marked", "im_marked", "mpim_marked":
		return Message{}, false
	}
	m := Message{ID: sm.TS, Conv: conv, Time: tsMillis(sm.TS), Kind: "slack", Status: "INCOMING_COMPLETE"}
	auteur := sm.User
	m.FromMe = auteur != "" && auteur == moi
	switch {
	case m.FromMe:
		m.Status = "OUTGOING_COMPLETE"
	case auteur != "":
		m.Sender = firstOf(r.nomPersonne(team, auteur), auteur)
		m.SenderID = auteur
	default: // a bot or an integration
		m.Sender = firstOf(sm.Username, func() string {
			if sm.BotProfile != nil {
				return sm.BotProfile.Name
			}
			return ""
		}(), "Slack")
		m.SenderID = firstOf(sm.BotID, "")
	}
	texte := rendre(sm.Text, team, r)
	if sm.Subtype == "me_message" {
		texte = "_" + texte + "_"
	}
	if adm, est := texteAdmin(sm, firstOf(m.Sender, "Vous")); est {
		m.Kind = "admin"
		if adm != "" {
			texte = adm
		}
	}
	if texte == "" && len(sm.Attachments) > 0 && len(sm.Files) == 0 {
		// An integration's message: its attachments are the text.
		var parts []string
		for _, a := range sm.Attachments {
			if t := firstOf(strings.TrimSpace(a.Pretext+"\n"+a.Text), strings.TrimSpace(a.Fallback), strings.TrimSpace(a.Title)); t != "" {
				parts = append(parts, rendre(t, team, r))
			}
		}
		texte = strings.Join(parts, "\n")
	}
	m.Text = texte
	m.Attachments = piecesDe(team, sm.Files)
	m.Media = mediaSummary(m.Attachments)
	m.Reactions = reactionsDe(sm.Reactions, team, moi, r)
	m.LinkPreview = apercuLien(sm.Attachments)
	m.MentionsMe = !m.FromMe && mentionneMoi(sm.Text, moi)
	m.Edited = sm.Edited != nil
	if sm.ThreadTS != "" && sm.ThreadTS != sm.TS {
		m.racine = sm.ThreadTS
		m.ReplyTo = sm.ThreadTS
		m.ReplyToMe = !m.FromMe && moi != "" && sm.ParentUser == moi
	} else if sm.ReplyCount > 0 {
		m.racine = sm.TS
	}
	return m, true
}

// citer: puts the quoted root (« Alice : the root's text ») at the head of a
// thread reply. root nil: the root is not in memory.
func citer(m *Message, racine *Message) {
	if m.ReplyTo == "" || m.ReplyText != "" {
		return
	}
	ligne := "Fil de discussion"
	if racine != nil {
		qui := "Vous"
		if !racine.FromMe {
			qui = racine.Sender
		}
		cite := shorten(textBody(*racine), 80)
		if cite == "" {
			cite = apercu(*racine)
		}
		if racine.System == "deleted" {
			cite = "Message supprimé"
		}
		ligne = "« " + cite + " »"
		if qui != "" {
			ligne = qui + " : " + cite
		}
	}
	m.ReplyText = ligne
	m.Text = quoteLine(ligne) + m.Text
}

func reactionsDe(rs []slackReaction, team, moi string, r resolveur) []Reaction {
	var l []Reaction
	for _, x := range rs {
		e := emojiDe(x.Name)
		for _, u := range x.Users {
			if u == moi {
				l = append(l, Reaction{Emoji: e, FromMe: true, Actor: u})
			} else {
				l = append(l, Reaction{Emoji: e, Sender: r.nomPersonne(team, u), Actor: u})
			}
		}
		// Slack lists at most a few users per reaction: the rest anonymously.
		for i := len(x.Users); i < x.Count && i < 50; i++ {
			l = append(l, Reaction{Emoji: e})
		}
	}
	return l
}
