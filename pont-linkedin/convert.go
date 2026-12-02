package main

// From LinkedIn to Jasette: ids, people, conversations and
// messages (text, InMail, images, videos, voice notes, files, GIFs, forwarded
// messages, shared posts, replies, reactions).

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"go.mau.fi/mautrix-linkedin/pkg/linkedingo"
)

// ---- Limits ----

const (
	maxTexte   = 8000     // characters in a message (like the website)
	maxEnvoi   = 20 << 20 // bytes of a sent attachment
	maxPage    = 20       // messages per history page (like the website)
	maxEnMem   = 300      // messages kept in memory per conversation
	maxDlFile  = 200 << 20
	maxAvatar  = 4 << 20
	tailleAvat = 200 // desired width of a profile photo
	largVign   = 1024
)

// ---- Ids ----

const (
	prefConv = "urn:li:msg_conversation:(urn:li:fsd_profile:"
	prefMsg  = "urn:li:msg_message:(urn:li:fsd_profile:"
)

// court: the meaningful part of a conversation or message URN from my
// inbox (« urn:li:msg_conversation:(urn:li:fsd_profile:<moi>,<id>) » →
// « <id> »); any other URN stays whole.
func court(urn linkedingo.URN, me string) string {
	s := urn.String()
	if urn.IsEmpty() {
		return ""
	}
	for _, pre := range []string{prefConv, prefMsg} {
		if rest, ok := strings.CutPrefix(s, pre+me+","); ok && strings.HasSuffix(rest, ")") && me != "" {
			id := strings.TrimSuffix(rest, ")")
			if id != "" && !strings.ContainsAny(id, "(),") {
				return id
			}
		}
	}
	return s
}

// urnConv, urnMsg: the full URN of a short id.
func urnConv(id, me string) linkedingo.URN {
	if strings.HasPrefix(id, "urn:") {
		return linkedingo.NewURN(id)
	}
	return linkedingo.NewURN(prefConv + me + "," + id + ")")
}

func urnMsg(id, me string) linkedingo.URN {
	if strings.HasPrefix(id, "urn:") {
		return linkedingo.NewURN(id)
	}
	return linkedingo.NewURN(prefMsg + me + "," + id + ")")
}

// convDe: a message's conversation (depending on what LinkedIn filled in).
func convDe(m linkedingo.Message) linkedingo.URN {
	for _, u := range []linkedingo.URN{m.Conversation.EntityURN, m.ConversationURN, m.BackendConversationURN} {
		if !u.IsEmpty() && strings.HasPrefix(u.String(), "urn:li:msg_conversation:") {
			return u
		}
	}
	return linkedingo.URN{}
}

// ---- People ----

type personne struct {
	ID    string `json:"id"` // the LinkedIn id (last part of the URN)
	URN   string `json:"urn"`
	Nom   string `json:"nom"`
	Photo string `json:"photo,omitempty"` // address of a small version
	Org   bool   `json:"org,omitempty"`
}

// adresseImage: the address of a version of the image, the smallest one
// that is at least « largeur » px wide (0: the largest).
func adresseImage(vi *linkedingo.VectorImage, largeur int) (string, int, int) {
	if vi == nil || len(vi.Artifacts) == 0 {
		return "", 0, 0
	}
	var choix *linkedingo.VectorArtifact
	for i := range vi.Artifacts {
		a := &vi.Artifacts[i]
		if a.FileIdentifyingURLPathSegment == "" {
			continue
		}
		switch {
		case choix == nil:
			choix = a
		case largeur == 0:
			if a.Width > choix.Width {
				choix = a
			}
		case choix.Width < largeur && a.Width > choix.Width:
			choix = a
		case a.Width >= largeur && a.Width < choix.Width:
			choix = a
		}
	}
	if choix == nil {
		return "", 0, 0
	}
	u := choix.FileIdentifyingURLPathSegment
	if !strings.HasPrefix(u, "https://") {
		u = vi.RootURL + u
	}
	return u, choix.Width, choix.Height
}

func texteDe(t linkedingo.AttributedText) string { return strings.TrimSpace(t.Text) }

// personneDe: name and photo of a participant (member, page, other).
func personneDe(p linkedingo.MessagingParticipant) personne {
	r := personne{ID: p.EntityURN.ID(), URN: p.EntityURN.String()}
	pt := p.ParticipantType
	switch {
	case pt.Member != nil:
		r.Nom = strings.TrimSpace(texteDe(pt.Member.FirstName) + " " + texteDe(pt.Member.LastName))
		r.Photo, _, _ = adresseImage(pt.Member.ProfilePicture, tailleAvat)
	case pt.Organization != nil:
		r.Nom, r.Org = texteDe(pt.Organization.Name), true
		r.Photo, _, _ = adresseImage(pt.Organization.Logo, tailleAvat)
	case pt.Custom != nil:
		r.Nom = texteDe(pt.Custom.Name)
		r.Photo, _, _ = adresseImage(pt.Custom.Image, tailleAvat)
	case pt.Agent != nil:
		r.Nom = texteDe(pt.Agent.Name)
		r.Photo, _, _ = adresseImage(pt.Agent.ProfilePicture, tailleAvat)
	}
	return r
}

// ---- Conversations ----

// conv: what the bridge knows about a conversation (kept in convs.json).
type conv struct {
	ID         string     `json:"id"`
	Titre      string     `json:"titre,omitempty"`
	Groupe     bool       `json:"groupe,omitempty"`
	Membres    []personne `json:"membres,omitempty"` // without me
	Time       int64      `json:"time"`
	Unread     bool       `json:"unread,omitempty"`
	Preview    string     `json:"preview,omitempty"`
	LastFromMe bool       `json:"last_from_me,omitempty"`
	LastID     string     `json:"last_id,omitempty"`
	Pending    bool       `json:"pending,omitempty"`  // message request on LinkedIn
	Acceptee   bool       `json:"acceptee,omitempty"` // accepted in Jasette (the reply will accept it at LinkedIn)
	Ignoree    bool       `json:"ignoree,omitempty"`  // hidden in Jasette
	Archivee   bool       `json:"archivee,omitempty"`
	Spam       bool       `json:"spam,omitempty"`
	Partie     bool       `json:"partie,omitempty"` // I'm no longer a member
	InMail     bool       `json:"inmail,omitempty"`
}

func (c *conv) request() bool { return c.Pending && !c.Acceptee }

func (c *conv) visible() bool { return !c.Ignoree && !c.Spam && !c.Partie }

func (c *conv) nom() string {
	if c.Titre != "" {
		return c.Titre
	}
	var noms []string
	for _, m := range c.Membres {
		if m.Nom != "" {
			noms = append(noms, m.Nom)
		}
	}
	if len(noms) == 0 {
		return "Conversation LinkedIn"
	}
	if c.Groupe && len(noms) > 1 {
		for i, n := range noms {
			noms[i], _, _ = strings.Cut(n, " ")
		}
	}
	return strings.Join(noms, ", ")
}

func (c *conv) out() Conversation {
	o := Conversation{
		ID: c.ID, Name: c.nom(), Preview: c.Preview, FromMe: c.LastFromMe, Time: c.Time,
		Unread: c.Unread, Group: c.Groupe, Archived: c.Archivee, Request: c.request(), Members: []string{},
	}
	for _, m := range c.Membres {
		o.Members = append(o.Members, m.Nom)
	}
	if o.Request && o.Preview != "" {
		o.Preview = "Demande de message · " + o.Preview
	} else if o.Request {
		o.Preview = "Demande de message"
	}
	return o
}

func (c *conv) membre(id string) *personne {
	for i := range c.Membres {
		if c.Membres[i].ID == id {
			return &c.Membres[i]
		}
	}
	return nil
}

// appliquerConv: a LinkedIn conversation applied to what the bridge knows.
// Returns the last message known from LinkedIn (for the preview), if any.
func appliquerConv(c *conv, lc linkedingo.Conversation, me string) *linkedingo.Message {
	if lc.Title != "" {
		c.Titre = lc.Title
	}
	c.Groupe = lc.GroupChat
	if len(lc.ConversationParticipants) > 0 {
		var membres []personne
		moi := false
		for _, part := range lc.ConversationParticipants {
			pe := personneDe(part)
			if pe.ID == me {
				moi = true
				continue
			}
			if pe.Nom == "" {
				if old := c.membre(pe.ID); old != nil {
					pe.Nom = old.Nom
				}
			}
			membres = append(membres, pe)
		}
		c.Membres = membres
		c.Partie = !moi
	}
	if !lc.LastActivityAt.IsZero() && lc.LastActivityAt.UnixMilli() > c.Time {
		c.Time = lc.LastActivityAt.UnixMilli()
	}
	if lc.Categories != nil {
		c.Spam = contient(lc.Categories, "SPAM")
		c.Archivee = contient(lc.Categories, "ARCHIVE")
		c.InMail = contient(lc.Categories, "INMAIL")
	}
	var dernier *linkedingo.Message
	for i := range lc.Messages.Elements {
		m := &lc.Messages.Elements[i]
		if dernier == nil || m.DeliveredAt.After(dernier.DeliveredAt.Time) {
			dernier = m
		}
	}
	if lc.State != "" {
		mien := false
		for _, m := range lc.Messages.Elements {
			mien = mien || m.Sender.EntityURN.ID() == me
		}
		c.Pending = lc.State == linkedingo.ConversationStatePending && !mien
	}
	// « read » is only reliable in a full conversation (a partial
	// event leaves it false).
	if lc.LastActivityAt.UnixMilli() > 0 || len(lc.ConversationParticipants) > 0 {
		c.Unread = !lc.Read
		if dernier != nil && dernier.Sender.EntityURN.ID() == me {
			c.Unread = false
		}
	}
	return dernier
}

func contient(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// ---- Messages ----

// mediaKey: an attachment's key (as JSON in « key »).
type mediaKey struct {
	URL   string `json:"u"`           // the original
	Vign  string `json:"t,omitempty"` // a reduced version (images)
	Conv  string `json:"c"`
	Msg   string `json:"m"`
	Time  int64  `json:"ts"`
	Rang  int    `json:"i"`
	Large bool   `json:"g,omitempty"` // the original is larger than the thumbnail
}

func (k mediaKey) bytes() []byte {
	b, _ := json.Marshal(k)
	return b
}

func shorten(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// ligneCitation: a reply's quote line (without « ↪ »): « Name : text », or
// « « text » » when the author is unknown; the text on one line, 80 runes at
// most. Empty without text.
func ligneCitation(qui, cite string) string {
	cite = shorten(strings.Join(strings.Fields(cite), " "), 80)
	switch {
	case cite == "":
		return ""
	case qui == "":
		return "« " + cite + " »"
	}
	return qui + " : " + cite
}

// citeDe: the quote line for a reply to a message in memory (my send's echo).
func citeDe(o *Message) string {
	t := o.corps
	if t == "" {
		t = o.Text
		if o.ReplyText != "" {
			if _, reste, ok := strings.Cut(t, "\n"); ok {
				t = reste
			}
		}
	}
	if strings.TrimSpace(t) == "" {
		t = apercuPiece(o.Attachments)
	}
	qui := "Vous"
	if !o.FromMe {
		qui = o.Sender
	}
	return ligneCitation(qui, t)
}

// nomParticipant: a participant's « Prénom Nom » (first and last name), or "".
func nomParticipant(p linkedingo.MessagingParticipant) string { return personneDe(p).Nom }

// adresseFil: the web address of a shared post (fsd_update).
func adresseFil(h *linkedingo.HostURNData) string {
	if h == nil || h.Type != "FEED_UPDATE" || h.HostURN.IsEmpty() {
		return ""
	}
	// urn:li:fsd_update:(urn:li:activity:123,MESSAGING_RESHARE,EMPTY,DEFAULT,false)
	id := h.HostURN.String()
	if i := strings.Index(id, "("); i >= 0 {
		id = id[i+1:]
	}
	if i := strings.Index(id, ","); i >= 0 {
		id = id[:i]
	}
	if !strings.HasPrefix(id, "urn:li:") {
		return ""
	}
	return "https://www.linkedin.com/feed/update/" + id + "/"
}

// pieces: a message's attachments (images, videos, voice notes,
// files, GIFs). Also returns the preview (« Photo »…).
func pieces(rc []linkedingo.RenderContent, conv, msg string, ts int64) []Attachment {
	var l []Attachment
	ajouter := func(a Attachment, k mediaKey) {
		if k.URL == "" {
			return
		}
		k.Conv, k.Msg, k.Time, k.Rang = conv, msg, ts, len(l)
		a.MediaID = fmt.Sprintf("%s#%d", msg, k.Rang)
		a.Key = k.bytes()
		l = append(l, a)
	}
	for _, r := range rc {
		switch {
		case r.VectorImage != nil:
			u, w, h := adresseImage(r.VectorImage, 0)
			v, vw, _ := adresseImage(r.VectorImage, largVign)
			k := mediaKey{URL: u}
			if v != "" && v != u && vw < w {
				k.Vign, k.Large = v, true
			}
			ajouter(Attachment{Mime: "image/jpeg", Name: "image.jpg", W: int64(w), H: int64(h)}, k)
		case r.Video != nil:
			var meilleur *linkedingo.ProgressiveDownloadMetadata
			for i := range r.Video.ProgressiveStreams {
				s := &r.Video.ProgressiveStreams[i]
				if len(s.StreamingLocations) == 0 {
					continue
				}
				if meilleur == nil || s.BitRate > meilleur.BitRate {
					meilleur = s
				}
			}
			if meilleur == nil {
				continue
			}
			mime := firstOf(meilleur.MediaType, "video/mp4")
			ajouter(Attachment{Mime: mime, Name: "video.mp4", Size: int64(meilleur.Size), W: int64(meilleur.Width), H: int64(meilleur.Height)},
				mediaKey{URL: meilleur.StreamingLocations[0].URL})
		case r.Audio != nil:
			ajouter(Attachment{Mime: "audio/mp4", Name: "message vocal.m4a"}, mediaKey{URL: r.Audio.URL})
		case r.File != nil:
			ajouter(Attachment{Mime: firstOf(r.File.MediaType, "application/octet-stream"), Name: firstOf(r.File.Name, "fichier"), Size: int64(r.File.ByteSize)},
				mediaKey{URL: r.File.URL})
		case r.ExternalMedia != nil:
			m := r.ExternalMedia.Media
			k := mediaKey{URL: m.URL}
			if pv := r.ExternalMedia.PreviewMedia.URL; pv != "" && pv != m.URL {
				k.Vign = pv
			}
			ajouter(Attachment{Mime: "image/gif", Name: firstOf(r.ExternalMedia.Title, "GIF") + ".gif", W: int64(m.OriginalWidth), H: int64(m.OriginalHeight)}, k)
		}
	}
	return l
}

func resume(atts []Attachment) string {
	if len(atts) == 0 {
		return ""
	}
	return firstOf(atts[0].Name, atts[0].Mime, "pièce jointe")
}

// apercuPiece: the list text for a message without text.
func apercuPiece(atts []Attachment) string {
	if len(atts) == 0 {
		return ""
	}
	switch m := atts[0].Mime; {
	case strings.HasPrefix(m, "image/"):
		return "📷 Photo"
	case strings.HasPrefix(m, "video/"):
		return "🎬 Vidéo"
	case strings.HasPrefix(m, "audio/"):
		return "🎤 Message vocal"
	}
	return "📎 Fichier"
}

// convertir: a LinkedIn message into a Jasette message. noms: the known
// name of a person (by id), when the message doesn't carry it.
func convertir(m linkedingo.Message, convID, me string, noms func(string) string) Message {
	id := court(m.EntityURN, me)
	auteur := m.Sender.EntityURN.ID()
	r := Message{
		ID:        id,
		Conv:      convID,
		FromMe:    auteur != "" && auteur == me,
		Time:      m.DeliveredAt.UnixMilli(),
		Kind:      "linkedin",
		senderURN: m.Sender.EntityURN.String(),
	}
	if r.FromMe {
		r.Status = "OUTGOING_DELIVERED"
	} else {
		r.Status = "INCOMING_COMPLETE"
		r.Sender = firstOf(nomParticipant(m.Sender), noms(auteur))
		r.SenderID = auteur
	}
	switch m.MessageBodyRenderFormat {
	case linkedingo.MessageBodyRenderFormatRecalled:
		return retire(r)
	case linkedingo.MessageBodyRenderFormatSystem:
		r.Kind = "admin"
		r.Text = texteDe(m.Body)
		return r
	}
	var lignes []string
	if s := strings.TrimSpace(m.Subject); s != "" {
		// InMail: the subject at the top.
		lignes = append(lignes, s, "")
	}
	corps := texteDe(m.Body)
	r.corps = corps
	if corps != "" {
		lignes = append(lignes, corps)
	}
	for _, rc := range m.RenderContent {
		switch {
		case rc.ForwardedMessage != nil:
			f := rc.ForwardedMessage
			bloc := "↗️ Message transféré"
			if qui := nomParticipant(f.OriginalSender); qui != "" {
				bloc += "\n" + qui + " :"
			}
			if t := texteDe(f.ForwardedBody); t != "" {
				bloc += "\n" + t
			}
			if t := texteDe(f.FooterText); t != "" {
				bloc += "\n" + t
			}
			lignes = append(lignes, bloc)
		case rc.HostURNData != nil:
			if u := adresseFil(rc.HostURNData); u != "" && !strings.Contains(corps, u) {
				lignes = append(lignes, u)
			}
		case rc.RepliedMessageContent != nil:
			o := rc.RepliedMessageContent.OriginalMessage
			r.ReplyTo = court(o.EntityURN, me)
			cite := texteDe(o.Body)
			if cite == "" {
				cite = apercuPiece(pieces(o.RenderContent, convID, r.ReplyTo, 0))
			}
			qui := ""
			if id := o.Sender.EntityURN.ID(); id == me && id != "" {
				qui = "Vous"
			} else if id != "" {
				qui = firstOf(nomParticipant(o.Sender), noms(id))
			}
			r.ReplyText = ligneCitation(qui, cite)
		}
	}
	r.Attachments = pieces(m.RenderContent, convID, id, r.Time)
	r.Media = resume(r.Attachments)
	r.Text = strings.TrimSpace(strings.Join(lignes, "\n"))
	if r.ReplyText != "" {
		r.Text = "↪ " + r.ReplyText + "\n" + r.Text
	}
	if r.Text == "" && len(r.Attachments) == 0 {
		r.Text = "(pièce jointe non prise en charge)"
	}
	r.Reactions = reactionsDe(m.ReactionSummaries)
	return r
}

// reactionsDe: a message's reactions, from its summaries (LinkedIn doesn't say
// who, except me: asking for each person would be a burst). The
// others are anonymous, one per person; the live feed names them later.
func reactionsDe(rs []linkedingo.ReactionSummary) []Reaction {
	var l []Reaction
	for _, s := range rs {
		if s.Emoji == "" || s.Count <= 0 {
			continue
		}
		autres := s.Count
		if s.ViewerReacted {
			l = append(l, Reaction{Emoji: s.Emoji, FromMe: true})
			autres--
		}
		for i := 0; i < autres && i < 50; i++ {
			l = append(l, Reaction{Emoji: s.Emoji})
		}
	}
	return l
}

// retire: the message removed by its author.
func retire(m Message) Message {
	m.Text, m.System = "🚫 Message retiré", "deleted"
	m.Kind = "admin"
	m.Attachments = nil
	m.Reactions = nil
	m.Media = ""
	m.ReplyTo, m.ReplyText = "", ""
	return m
}

// apercu: the list text for a message.
func apercu(m Message) string {
	if m.Kind == "admin" {
		return shorten(m.Text, 120)
	}
	t := strings.TrimSpace(m.Text)
	if m.ReplyText != "" {
		if _, reste, ok := strings.Cut(t, "\n"); ok {
			t = strings.TrimSpace(reste)
		}
	}
	if t == "" {
		t = apercuPiece(m.Attachments)
	}
	return shorten(t, 120)
}
