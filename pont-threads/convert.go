package main

// From Threads to Jasette: people, conversations and messages (text, photos,
// videos, GIFs, shared posts and links, replies, reactions).

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	maxTexte  = 1000 // characters in a message (like the website)
	maxPage   = 20   // messages per history page (like the website)
	maxEnMem  = 300  // messages kept in memory per conversation
	maxDlFile = 200 << 20
	maxAvatar = 4 << 20
)

// ---- People and conversations ----

type personne struct {
	ID     string `json:"id"`
	Nom    string `json:"nom"`
	Pseudo string `json:"pseudo,omitempty"`
	Photo  string `json:"photo,omitempty"`
}

func nomPersonne(p *thPersonne) string {
	if p == nil {
		return ""
	}
	return firstOf(strings.TrimSpace(p.Nom), p.Pseudo)
}

// conv: what the bridge knows about a conversation (kept in convs.json).
type conv struct {
	ID         string     `json:"id"`
	Noeud      string     `json:"noeud,omitempty"` // its GraphQL node, for older pages
	Titre      string     `json:"titre,omitempty"`
	Photo      string     `json:"photo,omitempty"` // a group's
	Groupe     bool       `json:"groupe,omitempty"`
	EnDirect   bool       `json:"en_direct,omitempty"` // a public « live chat »
	Membres    []personne `json:"membres,omitempty"`   // without me
	Time       int64      `json:"time"`
	Unread     bool       `json:"unread,omitempty"`
	Preview    string     `json:"preview,omitempty"`
	LastFromMe bool       `json:"last_from_me,omitempty"`
	LastID     string     `json:"last_id,omitempty"`
	Dossier    string     `json:"dossier,omitempty"`  // Threads' folder (INBOX, PENDING…)
	Acceptee   bool       `json:"acceptee,omitempty"` // a request accepted in Jasette
	Ignoree    bool       `json:"ignoree,omitempty"`  // hidden in Jasette
}

func (c *conv) request() bool {
	return c.Dossier != "" && c.Dossier != "INBOX" && !c.Acceptee
}

func (c *conv) visible() bool { return !c.Ignoree }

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
		return "Conversation Threads"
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
		Unread: c.Unread, Group: c.Groupe, Request: c.request(), Members: []string{},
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

// idFil: a conversation's thread_fbid. The node's id is « SlideThread:<fbid> »
// or the fbid itself; otherwise its messages say it.
func idFil(f *thFil) string {
	id := strings.TrimPrefix(string(f.ID), "SlideThread:")
	if id != "" && strings.Trim(id, "0123456789") == "" {
		return id
	}
	if f.Messages != nil {
		for _, e := range f.Messages.Edges {
			if e.Node != nil && e.Node.Micg != nil && e.Node.Micg.Fil != "" {
				return string(e.Node.Micg.Fil)
			}
		}
	}
	return id
}

// ---- Messages ----

// moiSet: the ids that are me.
type moiSet map[string]bool

// mediaKey: an attachment's key (as JSON in « key »).
type mediaKey struct {
	URL  string `json:"u"`           // the original
	Vign string `json:"t,omitempty"` // a reduced version (images)
	Conv string `json:"c"`
	Msg  string `json:"m"`
	Rang int    `json:"i"`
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

// citeDe: the quote line for a reply to a message in memory.
func citeDe(o *Message) string {
	qui := "Vous"
	if !o.FromMe {
		qui = o.Sender
	}
	return ligneCitation(qui, firstOf(strings.TrimSpace(o.corps), apercuPiece(o.Attachments)))
}

// emojiEntier: the emoji with its variation selector, as Threads normalizes it.
func emojiEntier(e string) string {
	r := []rune(e)
	switch {
	case len(r) == 1 && (r[0] == '❤' || r[0] == '‼' || r[0] == '⁉'):
		return e + "️"
	case len(r) == 2 && r[0] >= '0' && r[0] <= '9' && r[1] == '⃣':
		return string(r[0]) + "️⃣"
	}
	return e
}

// pieces: a message's attachments.
func pieces(c *thContenu, convID, msg string) []Attachment {
	if c == nil {
		return nil
	}
	var l []Attachment
	ajouter := func(a Attachment, k mediaKey) {
		if k.URL == "" {
			return
		}
		if k.Vign == k.URL {
			k.Vign = ""
		}
		k.Conv, k.Msg, k.Rang = convID, msg, len(l)
		a.MediaID = fmt.Sprintf("%s#%d", msg, k.Rang)
		a.Key = k.bytes()
		l = append(l, a)
	}
	image := func(i thImage) {
		ajouter(Attachment{Mime: "image/jpeg", Name: "image.jpg", W: int64(max(i.W, i.PW)), H: int64(max(i.H, i.PH))}, mediaKey{URL: firstOf(i.URL, i.Apercu), Vign: i.Apercu})
	}
	video := func(i thImage) {
		ajouter(Attachment{Mime: "video/mp4", Name: "video.mp4", W: int64(i.PW), H: int64(i.PH)}, mediaKey{URL: firstOf(i.URL, i.Secours)})
	}
	for _, i := range c.Images {
		image(i)
	}
	for _, v := range c.Videos {
		video(v)
	}
	for _, m := range c.Melange {
		if strings.Contains(m.Typename, "Video") {
			video(m)
		} else {
			image(m)
		}
	}
	for _, g := range c.GIFs {
		if g.WebP != "" {
			ajouter(Attachment{Mime: "image/webp", Name: "gif.webp", W: int64(g.W), H: int64(g.H)}, mediaKey{URL: g.WebP})
		} else {
			ajouter(Attachment{Mime: "video/mp4", Name: "gif.mp4", W: int64(g.W), H: int64(g.H)}, mediaKey{URL: g.MP4})
		}
	}
	return l
}

func resume(atts []Attachment) string {
	if len(atts) == 0 {
		return ""
	}
	return atts[0].Name
}

// apercuPiece: the list text for a message without text.
func apercuPiece(atts []Attachment) string {
	if len(atts) == 0 {
		return ""
	}
	if strings.HasPrefix(atts[0].Mime, "video/") {
		return "🎬 Vidéo"
	}
	return "📷 Photo"
}

// texteContenu: a message's text: what was written, then the shared post or
// link, as lines.
func texteContenu(c *thContenu) (corps, tout string) {
	if c == nil {
		return "", ""
	}
	corps = strings.TrimSpace(firstOf(c.Corps, c.CorpsCarte, c.CorpsPartage))
	if corps == "" {
		var b strings.Builder
		for _, f := range c.Fragments {
			b.WriteString(f.Texte)
		}
		corps = strings.TrimSpace(b.String())
	}
	var lignes []string
	if corps != "" {
		lignes = append(lignes, corps)
	}
	lien, auteur, legende := "", "", ""
	if c.Publication != "" {
		var pub struct {
			Code string `json:"code"`
			User struct {
				Pseudo string `json:"username"`
			} `json:"user"`
			Legende *struct {
				Texte string `json:"text"`
			} `json:"caption"`
		}
		if json.Unmarshal([]byte(c.Publication), &pub) == nil {
			auteur = pub.User.Pseudo
			if pub.Legende != nil {
				legende = pub.Legende.Texte
			}
			if pub.Code != "" && auteur != "" {
				lien = "https://www.threads.com/@" + auteur + "/post/" + pub.Code
			}
		}
	}
	if x := c.Carte; x != nil {
		auteur = firstOf(auteur, x.Entete)
		legende = firstOf(legende, x.Legende, x.Titre, x.SousTitre)
		lien = firstOf(lien, x.Cible)
	}
	if entete := strings.TrimSpace(strings.Trim(auteur+" : "+strings.TrimSpace(legende), " :")); entete != "" && entete != corps {
		lignes = append(lignes, shorten(entete, 300))
	}
	if strings.HasPrefix(lien, "https://") && !strings.Contains(corps, lien) {
		lignes = append(lignes, lien)
	}
	if a := c.Absent; len(lignes) == 0 && a != nil {
		lignes = append(lignes, firstOf(a.Corps, strings.TrimSpace(a.Titre+"\n"+a.Description)))
	}
	return corps, strings.TrimSpace(strings.Join(lignes, "\n"))
}

// convertir: a Threads message into a Jasette message. noms: the known name
// of a person (by id), when the message doesn't carry it.
func convertir(n *thNoeudMsg, convID string, moi moiSet, noms func(string) string) Message {
	m := n.Micg
	if m == nil {
		return Message{}
	}
	de := string(m.De)
	if de == "" && m.Auteur != nil {
		de = string(m.Auteur.ID)
	}
	r := Message{ID: string(m.ID), Conv: convID, FromMe: moi[de], Time: int64(m.Temps), Kind: "threads"}
	if r.ID == "" {
		r.ID = strings.TrimPrefix(string(n.ID), "SlideMessage:")
	}
	if r.FromMe {
		r.Status = "OUTGOING_DELIVERED"
	} else {
		r.Status = "INCOMING_COMPLETE"
		r.Sender = firstOf(nomPersonne(m.Auteur), noms(de))
		r.SenderID = de
	}
	r.corps, r.Text = texteContenu(m.Contenu)
	if c := m.Contenu; c != nil && len(c.Fragments) > 0 && c.Corps == "" {
		// « X added Y »…: Threads' own words, in the account's language.
		r.Kind = "admin"
		return r
	}
	r.Edited = len(m.Versions) > 0
	r.Attachments = pieces(m.Contenu, convID, r.ID)
	r.Media = resume(r.Attachments)
	if m.Transfere {
		r.Text = strings.TrimSpace("↗️ Message transféré\n" + r.Text)
	}
	if o := m.Repond; o != nil {
		r.ReplyTo = string(o.ID)
		_, cite := texteContenu(o.Contenu)
		qui := "Vous"
		if !moi[string(o.De)] {
			qui = firstOf(nomPersonne(o.Auteur), noms(string(o.De)))
		}
		r.ReplyText = ligneCitation(qui, firstOf(cite, apercuPiece(pieces(o.Contenu, "", ""))))
	}
	citer(&r)
	if r.Text == "" && len(r.Attachments) == 0 {
		r.Text = "(pièce jointe non prise en charge)"
	}
	for _, x := range m.Reactions {
		r.Reactions = poserReaction(r.Reactions, reactionDe(x, moi, noms), true)
	}
	for _, x := range m.Comptes {
		n := int(x.Nombre)
		if x.Moi {
			r.Reactions = append(r.Reactions, Reaction{Emoji: emojiEntier(x.Emoji), FromMe: true})
			n--
		}
		for range min(n, 50) {
			r.Reactions = append(r.Reactions, Reaction{Emoji: emojiEntier(x.Emoji)})
		}
	}
	return r
}

// citer: the quoted text at the head of the text (like the other bridges).
func citer(r *Message) {
	if r.ReplyText != "" {
		r.Text = "↪ " + r.ReplyText + "\n" + r.Text
	}
}

func reactionDe(x thReaction, moi moiSet, noms func(string) string) Reaction {
	q := string(x.Qui)
	if moi[q] {
		return Reaction{Emoji: emojiEntier(x.Emoji), FromMe: true}
	}
	return Reaction{Emoji: emojiEntier(x.Emoji), Actor: q, Sender: noms(q)}
}

// poserReaction: someone's reaction added (once) or removed; an empty emoji
// removes all of theirs.
func poserReaction(l []Reaction, r Reaction, ajout bool) []Reaction {
	l = slices.DeleteFunc(slices.Clone(l), func(x Reaction) bool {
		return x.FromMe == r.FromMe && x.Actor == r.Actor && (x.Emoji == r.Emoji || (r.Emoji == "" && !ajout))
	})
	if ajout && r.Emoji != "" {
		l = append(l, r)
	}
	if len(l) == 0 {
		return nil
	}
	return l
}

// retire: the message removed by its author.
func retire(m Message) Message {
	m.Text, m.System = "🚫 Message retiré", "deleted"
	m.Kind, m.Media, m.corps = "admin", "", ""
	m.Attachments, m.Reactions = nil, nil
	m.ReplyTo, m.ReplyText, m.Edited = "", "", false
	return m
}

// modifie: the message with its new text.
func modifie(m Message, texte string) Message {
	m.corps, m.Text, m.Edited = texte, texte, true
	citer(&m)
	return m
}

// apercu: the list text for a message.
func apercu(m Message) string {
	t := m.Text
	if m.ReplyText != "" {
		_, t, _ = strings.Cut(t, "\n")
	}
	return shorten(firstOf(strings.TrimSpace(t), apercuPiece(m.Attachments)), 120)
}
