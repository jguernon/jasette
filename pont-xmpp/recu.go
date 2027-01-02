package main

// What arrives from the server: messages (live, carbons, archive),
// presences (rooms), IQ requests (roster pushes, ping, disco#info).
// Nothing here sends a stanza (the stream is held while a stanza is
// handled): IQ responses are returned, everything else goes through emit.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	mimepkg "mime"
	"net/url"
	"path"
	"strings"
	"time"
	"unicode"
)

// Texts shown for what the bridge cannot read.
const texteOMEMO = "🔒 message chiffré (OMEMO non pris en charge)"

// origineMsg: where a message comes from.
type origineMsg struct {
	archive   bool   // a MAM result (no unread, no event)
	archiveID string // the archive's id
	stamp     string // XEP-0203 delay, from the forwarding element
	envoye    bool   // carbon "sent": written by me on another device
	salon     string // MAM of a room: that room
}

// resultatMAM: one archived message, kept until the page is complete.
type resultatMAM struct {
	msg   *stMessage
	id    string
	stamp string
}

// recu: one incoming stanza. Returns an IQ response to write, or "".
func (p *Pont) recu(raw []byte) string {
	var tete struct {
		XMLName xml.Name
		Type    string `xml:"type,attr"`
	}
	if xml.Unmarshal(raw, &tete) != nil {
		return ""
	}
	switch tete.XMLName.Local {
	case "iq":
		if tete.Type == "get" || tete.Type == "set" {
			return p.repondreIQ(raw)
		}
	case "message":
		if p.jmiMessage(raw) {
			return ""
		}
		m, err := decodeMessage(raw)
		if err != nil {
			log.Debug().Err(err).Msg("message illisible")
			return ""
		}
		var ev stPEPEvent
		if xml.Unmarshal(raw, &ev) == nil && ev.Event != nil {
			p.evenementPEP(m.From, &ev)
			return ""
		}
		p.traiterMessage(m, origineMsg{})
	case "presence":
		var pr stPresence
		if xml.Unmarshal(raw, &pr) == nil {
			p.traiterPresence(&pr)
		}
	}
	return ""
}

// ---- IQ requests ----

var mesFonctions = []string{
	nsDiscoInfo, nsPing, nsCarbons, nsChatStates, nsMarkers, nsReceipts,
	nsCorrect, nsRetract, nsReactions, nsReply, nsOOB, nsMUC,
	nsJingle, nsJMI, nsRTP, nsICE, nsDTLS, "urn:xmpp:jingle:apps:rtp:audio", "urn:xmpp:jingle:apps:rtp:video", "urn:xmpp:jingle:apps:grouping:0",
}

func (p *Pont) repondreIQ(raw []byte) string {
	var iq stIQ
	if xml.Unmarshal(raw, &iq) != nil {
		return ""
	}
	var q struct {
		XMLName xml.Name
	}
	_ = xml.Unmarshal(iq.Inner, &q)
	resultat := func(payload string) string {
		return `<iq type="result" id="` + esc(iq.ID) + `"` + attrTo(iq.From) + `>` + payload + `</iq>`
	}
	switch q.XMLName.Space + " " + q.XMLName.Local {
	case nsJingle + " jingle":
		if iq.Type == "set" && p.jingleIQ(iq) {
			return resultat("")
		}
		return `<iq type="error" id="` + esc(iq.ID) + `"` + attrTo(iq.From) + `><error type="cancel"><service-unavailable xmlns="` + nsStanzas + `"/></error></iq>`
	case nsPing + " ping":
		return resultat("")
	case nsDiscoInfo + " query":
		var b strings.Builder
		b.WriteString(`<query xmlns="` + nsDiscoInfo + `"><identity category="client" type="pc" name="Jasette"/>`)
		for _, f := range mesFonctions {
			b.WriteString(`<feature var="` + f + `"/>`)
		}
		b.WriteString(`</query>`)
		return resultat(b.String())
	case nsRoster + " query":
		// Roster push: only from my own account.
		if iq.Type != "set" || (iq.From != "" && bareJID(iq.From) != p.moiBare()) {
			return ""
		}
		var r struct {
			Items []stRosterItem `xml:"item"`
		}
		_ = xml.Unmarshal(iq.Inner, &r)
		p.mu.Lock()
		for _, it := range r.Items {
			j := strings.ToLower(it.JID)
			if it.Subscription == "remove" {
				delete(p.roster, j)
			} else if j != "" {
				p.roster[j] = it
			}
		}
		p.mu.Unlock()
		return resultat("")
	}
	return ""
}

func (p *Pont) moiBare() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.moi
}

// ---- Messages ----

// deMoi: the stanza comes from my own account (carbons, PEP).
func (p *Pont) deMoi(from string) bool {
	return from == "" || bareJID(from) == p.moiBare()
}

func (p *Pont) traiterMessage(m *stMessage, o origineMsg) {
	if m.Type == "error" {
		p.echecEnvoi(m)
		return
	}
	if m.Type == "headline" {
		return
	}
	// Carbons (XEP-0280): only those my own account sends.
	if (m.Sent != nil || m.Received != nil) && !o.archive {
		if !p.deMoi(m.From) {
			log.Warn().Msg("carbon refusé : il ne vient pas de mon compte")
			return
		}
		c, envoye := m.Sent, true
		if c == nil {
			c, envoye = m.Received, false
		}
		if c.Forwarded.Message == nil {
			return
		}
		o.envoye = envoye
		if c.Forwarded.Delay != nil {
			o.stamp = c.Forwarded.Delay.Stamp
		}
		p.traiterMessage(c.Forwarded.Message, o)
		return
	}
	// Archive results (XEP-0313): kept for the page being read.
	if m.MAM != nil && !o.archive {
		p.mu.Lock()
		col := p.collectes[m.MAM.QueryID]
		if col != nil && m.MAM.Forwarded.Message != nil {
			stamp := ""
			if m.MAM.Forwarded.Delay != nil {
				stamp = m.MAM.Forwarded.Delay.Stamp
			}
			*col = append(*col, resultatMAM{msg: m.MAM.Forwarded.Message, id: m.MAM.ID, stamp: stamp})
		}
		p.mu.Unlock()
		return
	}
	p.appliquer(m, o)
}

// echecEnvoi: an error bounced for a message I sent.
func (p *Pont) echecEnvoi(m *stMessage) {
	p.mu.Lock()
	e := p.envois[m.ID]
	delete(p.envois, m.ID)
	p.mu.Unlock()
	cond, text := m.Error.condition()
	if e != nil {
		emit("sent", map[string]any{"conv": e.conv, "tmp_id": e.tmp, "ok": false})
	}
	if cond != "" {
		emit("error", map[string]any{"where": "send", "conv": bareJID(m.From), "text": "XMPP : message refusé (" + firstOf(text, cond) + ")"})
	}
}

// identifier: the conversation, the author and whether it is me.
// Call with p.mu held. ok false: a message for no conversation of mine.
func (p *Pont) identifier(m *stMessage, o origineMsg) (conv, auteur, pseudo string, fromMe, ok bool) {
	from := m.From
	if from == "" {
		from = p.moi
	}
	if m.Type == "groupchat" {
		conv = bareJID(from)
		pseudo = resourcePart(from)
		c := p.convs[conv]
		if c == nil || !c.MUC {
			if o.salon != conv {
				return "", "", "", false, false
			}
			c = p.conv(conv)
			c.MUC = true
		}
		if pseudo == "" {
			return conv, "", "", false, true // the room itself (subject, notices)
		}
		fromMe = pseudo == c.Pseudo
		if !fromMe && p.envois[m.ID] != nil && p.envois[m.ID].conv == conv {
			fromMe = true
		}
		return conv, from, pseudo, fromMe, true
	}
	peer := from
	if o.envoye || bareJID(from) == p.moi {
		fromMe = true
		peer = m.To
	}
	if peer == "" {
		return "", "", "", false, false
	}
	b := bareJID(peer)
	if c := p.convs[b]; c != nil && c.MUC && resourcePart(peer) != "" {
		conv = b + "/" + resourcePart(peer)
		pseudo = resourcePart(peer)
	} else {
		conv = b
	}
	if conv == p.moi {
		return "", "", "", false, false
	}
	return conv, from, pseudo, fromMe, true
}

// appliquer: a message, live or from the archive.
func (p *Pont) appliquer(m *stMessage, o origineMsg) (nouveau string) {
	var aEmettre []Message
	var convChangee string
	typing := map[string]any(nil)
	defer func() {
		if typing != nil {
			emit("typing", typing)
		}
		for _, x := range aEmettre {
			emit("message", map[string]any{"item": x})
		}
		if convChangee != "" {
			p.emitConv(convChangee, false)
			go p.sauverEtat()
		}
	}()
	p.mu.Lock()
	defer p.mu.Unlock()
	conv, auteur, pseudo, fromMe, ok := p.identifier(m, o)
	if !ok {
		return
	}
	live := !o.archive
	groupe := m.Type == "groupchat"
	acteur := bareJID(auteur)
	if groupe {
		acteur = pseudo
	}

	// Chat states (XEP-0085): one-to-one only, live.
	if live && !fromMe && !groupe {
		switch {
		case m.Composing != nil:
			typing = map[string]any{"conv": conv, "on": true}
		case m.Paused != nil, m.Active != nil && len(m.Bodies) == 0:
			typing = map[string]any{"conv": conv, "on": false}
		}
	}
	// Markers and receipts: my messages were seen / received.
	if !fromMe && !groupe && (m.Displayed != nil || m.Delivered != nil) {
		statut, ref := "OUTGOING_READ", m.Displayed
		if ref == nil {
			statut, ref = "OUTGOING_DELIVERED", m.Delivered
		}
		if t := p.retrouver(conv, ref.ID); t != nil && t.FromMe && t.Status != "OUTGOING_READ" {
			t.Status = statut
			if live {
				aEmettre = append(aEmettre, *t)
			}
		}
	}
	// Reactions (XEP-0444): the author's whole set.
	if m.Reactions != nil {
		t := p.retrouver(conv, m.Reactions.ID)
		if t == nil {
			return
		}
		garde := t.Reactions[:0:0]
		for _, r := range t.Reactions {
			if r.Actor != acteur {
				garde = append(garde, r)
			}
		}
		nom := p.nomAuteur(groupe, pseudo, auteur, fromMe)
		for _, e := range m.Reactions.Reactions {
			if e = strings.TrimSpace(e); e != "" {
				garde = append(garde, Reaction{Emoji: e, Sender: nom, FromMe: fromMe, Actor: acteur})
			}
		}
		t.Reactions = garde
		if live {
			aEmettre = append(aEmettre, *t)
		}
		return
	}
	// Retraction (XEP-0424, and its older fastening form).
	cible := ""
	if m.Retract != nil {
		cible = m.Retract.ID
	} else if m.ApplyTo != nil && m.ApplyTo.Retract != nil {
		cible = m.ApplyTo.ID
	}
	if cible != "" {
		t := p.retrouver(conv, cible)
		if t == nil || !memeAuteur(t, fromMe, acteur, groupe) {
			return
		}
		*t = retire(*t)
		if live {
			aEmettre = append(aEmettre, *t)
			if c := p.convs[conv]; c != nil && c.LastID == t.ID {
				c.Preview = t.Text
				convChangee = conv
			}
		}
		return
	}
	body, aBody := m.body()
	// Correction (XEP-0308): the same author's message, by its id attribute.
	if m.Replace != nil && aBody {
		t := p.retrouver(conv, m.Replace.ID)
		if t == nil || !memeAuteur(t, fromMe, acteur, groupe) {
			return
		}
		t.Text = m.sansReplique(body)
		if l := t.ReplyText; l != "" {
			t.ReplyText = ""
			citer(t, l)
		}
		t.Edited = true
		if live {
			aEmettre = append(aEmettre, *t)
			if c := p.convs[conv]; c != nil && c.LastID == t.ID {
				c.Preview = apercu(*t)
				convChangee = conv
			}
		}
		return
	}
	// Room subject.
	if groupe && m.Subject != nil && !aBody {
		if c := p.convs[conv]; c != nil && c.Sujet != *m.Subject {
			c.Sujet = *m.Subject
		}
		return
	}
	omemo := m.OMEMO != nil || m.OMEMO2 != nil
	if !aBody && len(m.OOB) == 0 && !omemo {
		return
	}
	if groupe && pseudo == "" {
		return // notices from the room itself
	}

	msg := Message{Conv: conv, FromMe: fromMe, Kind: "xmpp", idOrigine: m.ID, auteur: auteur}
	citeEnvoyee := "" // the quote the sender put in the body (fallback)
	// Ids: the room's stanza-id in a room; the id attribute otherwise.
	if groupe {
		msg.ID = firstOf(m.stanzaID(conv), o.archiveID, m.origine())
		msg.idArchive = firstOf(m.stanzaID(conv), o.archiveID)
	} else {
		msg.ID = firstOf(m.ID, m.origine(), m.stanzaID(p.moi), o.archiveID)
		msg.idArchive = firstOf(o.archiveID, m.stanzaID(p.moi))
	}
	stamp := o.stamp
	if m.Delay != nil && stamp == "" {
		stamp = m.Delay.Stamp
	}
	msg.Time = heure(stamp)
	if msg.Time == 0 {
		msg.Time = time.Now().UnixMilli()
	}
	if msg.ID == "" {
		h := sha256.Sum256([]byte(conv + "|" + auteur + "|" + stamp + "|" + body))
		msg.ID = "h" + hex.EncodeToString(h[:8])
	}
	if e := p.envois[m.origine()]; e != nil && e.conv == conv {
		msg.TmpID = e.tmp
		msg.FromMe, fromMe = true, true
		delete(p.envois, m.origine())
	}
	msg.Sender = p.nomAuteur(groupe, pseudo, auteur, fromMe)
	if fromMe {
		msg.Status = "OUTGOING_COMPLETE"
	} else {
		msg.Status = "INCOMING_COMPLETE"
		if groupe {
			msg.SenderID = pseudo
		}
	}
	if omemo {
		msg.Text = texteOMEMO
		msg.System = "omemo_unsupported"
	} else {
		cite, texte := m.replique(body)
		citeEnvoyee = cite
		for _, x := range m.OOB {
			u := strings.TrimSpace(x.URL)
			if !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "aesgcm://") {
				continue
			}
			msg.Attachments = append(msg.Attachments, pieceDe(u))
			if strings.TrimSpace(texte) == u {
				texte = ""
			}
		}
		if t := strings.TrimSpace(texte); strings.HasPrefix(t, "aesgcm://") && !strings.ContainsAny(t, " \n") {
			msg.Attachments = append(msg.Attachments, pieceDe(t))
			texte = ""
		}
		msg.Text = texte
	}
	msg.marquable = m.Markable != nil
	msg.accuseDemande = m.ReceiptReq != nil
	// Reply (XEP-0461).
	if m.Reply != nil && m.Reply.ID != "" {
		msg.ReplyTo = m.Reply.ID
		qui, cite := "", citeEnvoyee
		if t := p.retrouver(conv, m.Reply.ID); t != nil {
			msg.ReplyTo = t.ID
			msg.ReplyToMe = t.FromMe && !fromMe
			qui, cite = citationDe(*t)
		} else if groupe {
			if c := p.convs[conv]; c != nil && c.Pseudo != "" && resourcePart(m.Reply.To) == c.Pseudo {
				msg.ReplyToMe = !fromMe
				qui = "Vous"
			} else {
				qui = resourcePart(m.Reply.To)
			}
		} else if to := bareJID(m.Reply.To); to != "" {
			if strings.EqualFold(to, p.moi) {
				qui = "Vous"
			} else if strings.EqualFold(to, conv) {
				qui = p.nomContact(to)
			}
		}
		citer(&msg, ligneCitation(qui, cite))
	}
	if groupe && !fromMe {
		if c := p.convs[conv]; c != nil {
			msg.MentionsMe = mentionne(corps(msg), c.Pseudo) || p.referenceMoi(m, conv, c.Pseudo)
		}
	}
	if old := p.retrouver(conv, msg.ID); old != nil {
		if msg.TmpID == "" {
			msg.TmpID = old.TmpID
		}
		msg.Reactions = old.Reactions
		if old.Status == "OUTGOING_READ" || old.Status == "OUTGOING_DELIVERED" {
			msg.Status = old.Status
		}
		if old.System == "deleted" {
			msg = retire(msg)
		}
		if old.Edited {
			msg.Text, msg.ReplyText, msg.Edited = old.Text, old.ReplyText, true
		}
	}
	p.remember(msg)
	nouveau = msg.ID
	c := p.conv(conv)
	changed := p.noteLast(c, msg)
	if live && !fromMe {
		c.Unread++
		if msg.MentionsMe || msg.ReplyToMe {
			c.Mentions++
		}
		changed = true
	}
	if live {
		if typing == nil && !fromMe && !groupe {
			typing = map[string]any{"conv": conv, "on": false}
		}
		aEmettre = append(aEmettre, msg)
		if changed {
			convChangee = conv
		}
	}
	return nouveau
}

// memeAuteur: a correction or retraction may only target its author's
// own message.
func memeAuteur(t *Message, fromMe bool, acteur string, groupe bool) bool {
	if t.FromMe != fromMe {
		return false
	}
	if fromMe {
		return true
	}
	if groupe {
		return t.SenderID == acteur
	}
	return bareJID(t.auteur) == acteur || t.auteur == ""
}

// nomAuteur: the name shown for the author. Call with p.mu held.
func (p *Pont) nomAuteur(groupe bool, pseudo, auteur string, fromMe bool) string {
	if fromMe {
		return ""
	}
	if groupe || pseudo != "" {
		return pseudo
	}
	return p.nomContact(auteur)
}

// referenceMoi: a XEP-0372 mention of me. Call with p.mu held.
func (p *Pont) referenceMoi(m *stMessage, room, pseudo string) bool {
	for _, r := range m.References {
		if r.Type != "mention" {
			continue
		}
		u := strings.TrimPrefix(r.URI, "xmpp:")
		if dec, err := url.PathUnescape(u); err == nil {
			u = dec
		}
		if strings.EqualFold(bareJID(u), p.moi) || (pseudo != "" && strings.EqualFold(u, room+"/"+pseudo)) {
			return true
		}
	}
	return false
}

// mentionne: my nick as a word in the text (case-insensitive).
func mentionne(texte, pseudo string) bool {
	if pseudo == "" || texte == "" {
		return false
	}
	t, n := strings.ToLower(texte), strings.ToLower(pseudo)
	for i := 0; ; {
		j := strings.Index(t[i:], n)
		if j < 0 {
			return false
		}
		debut, fin := i+j, i+j+len(n)
		avant := debut == 0 || !estMot(lastRune(t[:debut]))
		apres := fin == len(t) || !estMot(firstRune(t[fin:]))
		if avant && apres {
			return true
		}
		i = debut + 1
	}
}

func estMot(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' }

func lastRune(s string) rune {
	r := []rune(s)
	return r[len(r)-1]
}

func firstRune(s string) rune {
	for _, r := range s {
		return r
	}
	return 0
}

func court(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// pieceDe: an attachment from its address.
func pieceDe(u string) Attachment {
	nom := ""
	if pu, err := url.Parse(u); err == nil {
		nom = path.Base(pu.Path)
		if dec, err := url.PathUnescape(nom); err == nil {
			nom = dec
		}
	}
	if nom == "." || nom == "/" {
		nom = ""
	}
	mime := ""
	if ext := path.Ext(nom); ext != "" {
		mime = mimepkg.TypeByExtension(strings.ToLower(ext))
		if i := strings.IndexByte(mime, ';'); i >= 0 {
			mime = mime[:i]
		}
	}
	if mime == "" {
		mime = "application/octet-stream"
	}
	return Attachment{MediaID: u, Key: []byte{}, Mime: mime, Name: nom}
}

// ---- Presences (rooms) ----

func (p *Pont) traiterPresence(pr *stPresence) {
	room := bareJID(pr.From)
	pseudo := resourcePart(pr.From)
	p.mu.Lock()
	if pseudo != "" && pr.MUCUser == nil && room != p.moi {
		p.callPresence(pr)
	}
	ch := p.attentes[room]
	essai := p.pseudosEssayes[room]
	c := p.convs[room]
	var livrer error
	livre := false
	if ch != nil {
		switch {
		case pr.Type == "error":
			cond, text := pr.Error.condition()
			livrer, livre = &erreurXMPP{Condition: firstOf(cond, "undefined-condition"), Texte: text}, true
		case pr.Type != "unavailable" && (pr.MUCUser.code(110) || (essai != "" && pseudo == essai)):
			if pr.MUCUser.code(201) {
				livrer = errSalonCree
			}
			livre = true
		}
	}
	changed := false
	if c != nil && c.MUC && pr.Type == "unavailable" && (pr.MUCUser.code(110) || (pseudo != "" && pseudo == c.Pseudo)) {
		if c.present {
			c.present = false
			changed = true
		}
		if pr.MUCUser.code(301) {
			log.Info().Str("salon", room).Msg("banni du salon")
		} else if pr.MUCUser.code(307) {
			log.Info().Str("salon", room).Msg("expulsé du salon")
		}
	}
	p.mu.Unlock()
	if livre {
		select {
		case ch <- livrer:
		default:
		}
	}
	if changed {
		p.emitConv(room, false)
	}
}

// ---- PEP events (bookmarks changed on another device) ----

func (p *Pont) evenementPEP(from string, ev *stPEPEvent) {
	if !p.deMoi(from) || ev.Event.Items.Node != nsBookmarks2 {
		return
	}
	var nouveaux []string
	var partis []string
	p.mu.Lock()
	for _, it := range ev.Event.Items.Items {
		room := bareJID(it.ID)
		if room == "" || !estVrai(it.Conference.Autojoin) {
			continue
		}
		c := p.conv(room)
		c.MUC = true
		if !c.Rejoint {
			c.Rejoint = true
			c.Nom = firstOf(it.Conference.Name, c.Nom)
			c.Pseudo = firstOf(it.Conference.Nick, c.Pseudo)
			c.MotDePasse = firstOf(it.Conference.Password, c.MotDePasse)
			nouveaux = append(nouveaux, room)
		}
	}
	for _, r := range ev.Event.Items.Retracts {
		room := bareJID(r.ID)
		if c := p.convs[room]; c != nil && c.MUC && c.Rejoint {
			c.Rejoint = false
			partis = append(partis, room)
		}
	}
	p.mu.Unlock()
	for _, room := range partis {
		go p.partir(room, false)
	}
	for _, room := range nouveaux {
		go func() {
			if li, err := p.api(); err == nil {
				_ = p.rejoindre(li, room)
			}
		}()
	}
}
