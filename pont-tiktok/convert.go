package main

// From TikTok to Jasette: people, conversations and messages (text, replies,
// photos, videos, stickers, shared TikToks, reactions, removed messages).

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"
)

// ---- Limits ----

const (
	maxTexte  = 6000     // characters in a message
	maxEnvoi  = 10 << 20 // bytes of a sent photo
	maxPage   = 20       // messages per history page
	maxEnMem  = 300      // messages kept in memory per conversation
	maxDlFile = 200 << 20
	maxAvatar = 4 << 20
)

// ---- People ----

type personne struct {
	ID     string `json:"id"` // numeric
	Nom    string `json:"nom"`
	Pseudo string `json:"pseudo,omitempty"`
	Photo  string `json:"photo,omitempty"`
}

// ---- Conversations ----

// conv: what the bridge knows about a conversation (kept in convs.json).
type conv struct {
	ID         string   `json:"id"`              // « 0:1:<a>:<b> », or a number (group)
	Court      uint64   `json:"court,omitempty"` // the short id TikTok's commands want
	Ticket     string   `json:"ticket,omitempty"`
	Titre      string   `json:"titre,omitempty"`
	Photo      string   `json:"photo,omitempty"` // group photo
	Groupe     bool     `json:"groupe,omitempty"`
	Membres    []string `json:"membres,omitempty"` // ids, without me
	Time       int64    `json:"time"`
	Rang       uint64   `json:"rang,omitempty"` // the last message's index (µs)
	Unread     bool     `json:"unread,omitempty"`
	Preview    string   `json:"preview,omitempty"`
	LastFromMe bool     `json:"last_from_me,omitempty"`
	LastID     string   `json:"last_id,omitempty"`
}

func (c *conv) cible() cible {
	return cible{ID: c.ID, Court: c.Court, Groupe: c.Groupe, Ticket: c.Ticket}
}

// autre: the other person of a one-on-one conversation (« 0:1:<a>:<b> »).
func autre(id, moi string) string {
	l := strings.Split(id, ":")
	if len(l) != 4 || l[0] != "0" {
		return ""
	}
	switch moi {
	case l[2]:
		return l[3]
	case l[3]:
		return l[2]
	}
	return ""
}

func estDirecte(id string) bool { return strings.HasPrefix(id, "0:") }

// infoConv: a conversation as the list gives it.
type infoConv struct {
	ID      string
	Court   uint64
	Groupe  bool
	Ticket  string
	Titre   string
	Photo   string
	Membres []string
	LuRang  uint64 // read up to this index (µs)
}

func lireConv(c champs) infoConv {
	ic := infoConv{ID: c.s(1), Court: c.u(2), Groupe: c.u(3) == 2, Ticket: c.s(4)}
	ic.Groupe = ic.Groupe || (ic.ID != "" && !estDirecte(ic.ID))
	for _, m := range c.m(6).l(1) {
		if id := m.id(1); id != "" {
			ic.Membres = append(ic.Membres, id)
		}
	}
	noyau := c.m(50)
	ic.Titre, ic.Photo = strings.TrimSpace(noyau.s(5)), noyau.s(7)
	ic.LuRang = c.m(51).u(5)
	return ic
}

// ---- Message rows ----

// ligne: a message row (list, history, feed and live: the same fields).
type ligne struct {
	Conv      string
	ID        string
	Rang      uint64 // index, µs
	Court     uint64
	Type      uint64 // 7: text, 8: a TikTok… (field 6)
	De        string
	Contenu   []byte
	Tags      map[string]string
	Reactions []reac
	Cite      *citation
	Sous      string // « private_image », « private_video », « sticker »…
	Media     *media
	Sticker   *media
	Curseur   uint64
	Quand     int64 // ms
}

type reac struct{ emoji, qui string }

type citation struct {
	ID, De, Texte string
}

type media struct {
	URL, Vign string
	Cle       string // hex AES key ("": not encrypted)
	W, H      int64
}

func lireLignes(l []champs) []ligne {
	var r []ligne
	for _, c := range l {
		if lg := lireLigne(c); lg.Conv != "" && lg.ID != "" {
			r = append(r, lg)
		}
	}
	return r
}

func lireLigne(c champs) ligne {
	l := ligne{
		Conv: c.s(1), ID: c.id(3), Rang: c.u(4), Court: c.u(5), Type: c.u(6), De: c.id(7), Contenu: c.octets(8),
		Tags: lireTags(c.l(9)), Sous: c.s(21), Curseur: c.u(25),
	}
	l.Quand = enMillis(l.Rang)
	if l.Quand == 0 {
		l.Quand = enMillis(c.u(10))
	}
	for _, r := range c.l(15) {
		cle, ok := strings.CutPrefix(r.s(1), "e:")
		if !ok || !estEmoji(cle) {
			continue // the same reaction under its name (« heart »)
		}
		for _, q := range r.m(2).l(1) {
			if qui := firstOf(q.id(1), q.id(4)); qui != "" {
				l.Reactions = append(l.Reactions, reac{cle, qui})
			}
		}
	}
	if r := c.m(18); r.id(1) != "" {
		l.Cite = &citation{ID: r.id(1), De: r.id(7), Texte: texteCite(r.octets(2))}
	}
	if m := c.m(24); len(m) > 0 {
		l.Media = lireMedia(m, l.Sous)
	}
	if a := c.m(20).m(7).m(1); len(a) > 0 {
		t := a.m(5)
		l.Sticker = &media{URL: a.s(2), Cle: a.s(6), W: int64(t.u(1)), H: int64(t.u(2))}
	}
	return l
}

// enMillis: a time in µs, ms or s, in ms (0: not a time).
func enMillis(v uint64) int64 {
	for _, d := range []struct{ div, mul uint64 }{{1000, 1}, {1, 1}, {1, 1000}} {
		if t := v / d.div * d.mul; t > 1e12 && t < 1e13 {
			return int64(t)
		}
	}
	return 0
}

func lireTags(l []champs) map[string]string {
	t := map[string]string{}
	for _, m := range l {
		if k := m.s(1); k != "" {
			t[k] = m.s(2)
		}
	}
	return t
}

// estEmoji: a glyph, not a name in plain letters.
func estEmoji(s string) bool {
	for _, r := range s {
		if r > 127 {
			return true
		}
	}
	return false
}

// lireMedia: the versions of a private photo or video.
func lireMedia(c champs, sous string) *media {
	m := &media{Cle: c.s(3)}
	premiere := ""
	for _, v := range c.l(20) {
		u := v.s(2)
		if u == "" {
			continue
		}
		w, h := int64(v.u(20)), int64(v.u(21))
		if premiere == "" {
			premiere = u
			m.W, m.H = w, h
		}
		switch etiquette := strings.ToLower(v.s(1)); {
		case sous == "private_video" && etiquette == "play", sous != "private_video" && etiquette == "full":
			if m.URL == "" {
				m.URL = u
				if w > 0 && h > 0 {
					m.W, m.H = w, h
				}
			}
		case sous != "private_video" && etiquette == "view":
			m.Vign = u
		}
	}
	if m.URL == "" {
		m.URL = premiere
	}
	return m
}

// contenuJSON: a message's content. TikTok sometimes puts the JSON inside a
// JSON string.
func contenuJSON(b []byte) map[string]any {
	for range 2 {
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber() // 64-bit ids
		var v any
		if d.Decode(&v) != nil {
			return nil
		}
		switch x := v.(type) {
		case map[string]any:
			return x
		case string:
			b = []byte(x)
		default:
			return nil
		}
	}
	return nil
}

func champTexte(m map[string]any, cle string) string {
	switch x := m[cle].(type) {
	case string:
		return x
	case json.Number:
		return x.String()
	}
	return ""
}

// texteCite: the quoted message's text (a reply's field 18).
func texteCite(b []byte) string {
	m := contenuJSON(b)
	for _, cle := range []string{"refmsg_content", "content"} {
		v := champTexte(m, cle)
		if v == "" {
			continue
		}
		if d := contenuJSON([]byte(v)); d != nil {
			if t := texteSimple(d); t != "" {
				return t
			}
			continue
		}
		return v
	}
	return ""
}

// texteSimple: a content's text, or the line of a shared TikTok.
func texteSimple(m map[string]any) string {
	if t := strings.TrimSpace(champTexte(m, "text")); t != "" {
		return t
	}
	if id := champTexte(m, "itemId"); formeNumeros.MatchString(id) {
		return strings.TrimSpace("🎬 " + firstOf(strings.TrimSpace(champTexte(m, "content_title")), "TikTok"))
	}
	return ""
}

// ---- What a row means ----

type sorteLigne int

const (
	ligneMessage  sorteLigne = iota
	ligneIgnoree             // nothing to show
	ligneRetiree             // this very message was removed (placeholder)
	ligneRetrait             // removes another message (cibleID)
	ligneReaction            // changes a message's reactions (cibleID)
)

// modif: a reaction added or removed. Removed without an emoji: all of that
// person's.
type modif struct {
	qui, emoji string
	ajout      bool
}

// Row types (field 6) that aren't messages.
const (
	typeAvis        = 1     // a system notice (streaks…)
	typeSubstitut   = 15    // a placeholder
	typeCommandes   = 50000 // from here on: read receipts, moderation, streaks…
	typeEtatMessage = 70002 // a message's current reactions, after a change
)

// sens: what a row is for, the message it's about, and the reaction changes.
func (l ligne) sens() (sorteLigne, string, []modif) {
	if j := l.Tags["s:property_modify"]; j != "" {
		m := contenuJSON([]byte(j))
		cibleID, qui := champTexte(m, "ServerMessageId"), firstOf(champTexte(m, "UserId"), l.De)
		var mods []modif
		liste, _ := m["Modifys"].([]any)
		for _, x := range liste {
			o, _ := x.(map[string]any)
			if e, ok := strings.CutPrefix(champTexte(o, "Key"), "e:"); ok && estEmoji(e) {
				op := champTexte(o, "Op")
				mods = append(mods, modif{qui, e, op == "" || op == "0"})
			}
		}
		return ligneReaction, cibleID, mods
	}
	if l.Type == typeEtatMessage {
		id := l.Tags["s:server_message_id"]
		if !formeNumeros.MatchString(id) || l.De == "" {
			return ligneIgnoree, "", nil
		}
		// The person who changed something, and what they have now.
		mods := []modif{{qui: l.De}}
		for _, x := range l.Reactions {
			mods = append(mods, modif{x.qui, x.emoji, true})
		}
		return ligneReaction, id, mods
	}
	if _, ok := l.Tags["s:recall_uid"]; ok {
		if id := l.Tags["s:server_message_id"]; formeNumeros.MatchString(id) {
			return ligneRetrait, id, nil
		}
	}
	if l.Tags["s:is_recalled"] == "1" {
		return ligneRetiree, l.ID, nil
	}
	if l.Tags["s:invisible"] != "" {
		return ligneIgnoree, "", nil
	}
	if m := contenuJSON(l.Contenu); champTexte(m, "command_type") != "" {
		// A command between my devices; 2: « delete for me ».
		if champTexte(m, "command_type") == "2" {
			return ligneRetrait, champTexte(m, "message_id"), nil
		}
		return ligneIgnoree, "", nil
	}
	if l.Type == typeAvis || l.Type == typeSubstitut || l.Type >= typeCommandes {
		return ligneIgnoree, "", nil
	}
	return ligneMessage, l.ID, nil
}

// ---- Messages ----

// mediaKey: an attachment's key (as JSON in « key »).
type mediaKey struct {
	URL  string `json:"u"`
	Vign string `json:"t,omitempty"` // a reduced version (photos)
	Cle  string `json:"k,omitempty"` // the file's own AES key, hex
	Conv string `json:"c"`
	Msg  string `json:"m"`
	Rang uint64 `json:"r"`
}

func (k mediaKey) bytes() []byte {
	b, _ := json.Marshal(k)
	return b
}

const nonPris = "(message non pris en charge : ouvre TikTok)" // translated by the clients

// convertir: a row as a Jasette message. noms: a person's name.
func convertir(l ligne, moi string, noms func(string) string) Message {
	r := Message{
		ID: l.ID, Conv: l.Conv, FromMe: l.De == moi && moi != "", Time: l.Quand,
		Kind: serviceName(), Status: "INCOMING_COMPLETE", rang: l.Rang,
	}
	if r.FromMe {
		r.Status = "OUTGOING_DELIVERED"
	} else {
		r.Sender, r.SenderID = noms(l.De), l.De
	}
	m := contenuJSON(l.Contenu)
	corps := strings.TrimSpace(champTexte(m, "text"))
	switch {
	case l.Media != nil && l.Media.URL != "":
		r.Attachments = []Attachment{piece(l, *l.Media)}
	case l.Sticker != nil:
		if l.Sticker.URL != "" && l.Sticker.Cle == "" {
			r.Attachments = []Attachment{piece(l, *l.Sticker)}
		} else if corps == "" {
			corps = "Autocollant"
		}
	case champTexte(m, "aweType") == "500":
		if u := adresseSticker(m); u != "" {
			r.Attachments = []Attachment{piece(l, media{URL: u})}
		} else if corps == "" {
			corps = "Autocollant"
		}
	case formeNumeros.MatchString(champTexte(m, "itemId")):
		// A shared TikTok: its title and its address (« @ » alone: TikTok finds the author).
		corps = texteSimple(m) + "\nhttps://www.tiktok.com/@/video/" + champTexte(m, "itemId")
	case corps == "" && champTexte(m, "secUID") != "" && formePseudo.MatchString(champTexte(m, "desc")):
		// A shared profile.
		corps = "👤 " + firstOf(strings.TrimSpace(champTexte(m, "name")), champTexte(m, "desc")) + "\nhttps://www.tiktok.com/@" + champTexte(m, "desc")
	case corps == "" && (strings.Contains(l.Sous, "audio") || strings.Contains(l.Sous, "voice")):
		corps = "🎤 Message vocal\n" + nonPris
	case corps == "":
		corps = nonPris
	}
	r.corps = corps
	r.Media = resume(r.Attachments)
	r.Text = corps
	if l.Cite != nil {
		qui := ""
		if l.Cite.De == moi && moi != "" {
			qui = "Vous"
		} else if l.Cite.De != "" {
			qui = noms(l.Cite.De)
		}
		r.ReplyTo = l.Cite.ID
		if r.ReplyText = ligneCitation(qui, l.Cite.Texte); r.ReplyText != "" {
			r.Text = "↪ " + r.ReplyText + "\n" + r.Text
		}
	}
	for _, x := range l.Reactions {
		r.Reactions = changerReaction(r.Reactions, modif{x.qui, x.emoji, true}, moi, noms)
	}
	return r
}

// adresseSticker: an older sticker's address ({"aweType":500,"url":{"url_list":[…]}}).
func adresseSticker(m map[string]any) string {
	o, _ := m["url"].(map[string]any)
	l, _ := o["url_list"].([]any)
	for _, x := range l {
		if u, ok := x.(string); ok && hoteSur(u) {
			return u
		}
	}
	return ""
}

// piece: the attachment of a photo, a video or a sticker.
func piece(l ligne, m media) Attachment {
	a := Attachment{MediaID: l.ID + "#0", Mime: "image/jpeg", Name: "photo.jpg", W: m.W, H: m.H}
	switch {
	case l.Sous == "private_video":
		a.Mime, a.Name = "video/mp4", "video.mp4"
	case l.Media == nil:
		a.Mime, a.Name = "image/webp", "autocollant"
	}
	a.Key = mediaKey{URL: m.URL, Vign: m.Vign, Cle: m.Cle, Conv: l.Conv, Msg: l.ID, Rang: l.Rang}.bytes()
	return a
}

// memesReactions: the same people with the same reactions, in any order.
func memesReactions(a, b []Reaction) bool {
	if len(a) != len(b) {
		return false
	}
	for _, x := range a {
		if !slices.ContainsFunc(b, func(y Reaction) bool { return x.Actor == y.Actor && x.Emoji == y.Emoji }) {
			return false
		}
	}
	return true
}

// changerReaction: a person's reaction added or removed.
func changerReaction(l []Reaction, m modif, moi string, noms func(string) string) []Reaction {
	var r []Reaction
	for _, x := range l {
		if x.Actor != m.qui || (x.Emoji != m.emoji && m.emoji != "") {
			r = append(r, x)
		}
	}
	if m.ajout && m.qui != "" {
		x := Reaction{Emoji: m.emoji, Actor: m.qui, FromMe: m.qui == moi}
		if !x.FromMe {
			x.Sender = noms(m.qui)
		}
		r = append(r, x)
	}
	return r
}

// retire: the message removed by its author.
func retire(m Message) Message {
	m.Text, m.System = "🚫 Message retiré", "deleted"
	m.Kind = "admin"
	m.Attachments = nil
	m.Reactions = nil
	m.Media = ""
	m.corps = ""
	m.ReplyTo, m.ReplyText = "", ""
	return m
}

func resume(atts []Attachment) string {
	if len(atts) == 0 {
		return ""
	}
	return firstOf(atts[0].Name, atts[0].Mime)
}

// apercuPiece: the list text for a message without text.
func apercuPiece(atts []Attachment) string {
	if len(atts) == 0 {
		return ""
	}
	switch {
	case atts[0].Name == "autocollant":
		return "Autocollant"
	case strings.HasPrefix(atts[0].Mime, "image/"):
		return "📷 Photo"
	case strings.HasPrefix(atts[0].Mime, "video/"):
		return "🎬 Vidéo"
	}
	return "📎 Fichier"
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
	if strings.TrimSpace(t) == "" {
		t = apercuPiece(o.Attachments)
	}
	qui := "Vous"
	if !o.FromMe {
		qui = o.Sender
	}
	return ligneCitation(qui, t)
}
