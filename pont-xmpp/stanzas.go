package main

// The stanzas this bridge reads and writes, as plain encoding/xml
// structures and strings. mellium.im/xmpp only carries them (session.go):
// everything here can be tested without a server.

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Namespaces.
const (
	nsRoster     = "jabber:iq:roster"
	nsDiscoInfo  = "http://jabber.org/protocol/disco#info"
	nsDiscoItems = "http://jabber.org/protocol/disco#items"
	nsRSM        = "http://jabber.org/protocol/rsm"
	nsMUC        = "http://jabber.org/protocol/muc"
	nsMUCUser    = "http://jabber.org/protocol/muc#user"
	nsMAM        = "urn:xmpp:mam:2"
	nsForward    = "urn:xmpp:forward:0"
	nsCarbons    = "urn:xmpp:carbons:2"
	nsDelay      = "urn:xmpp:delay"
	nsSID        = "urn:xmpp:sid:0"
	nsCorrect    = "urn:xmpp:message-correct:0"
	nsRetract    = "urn:xmpp:message-retract:1"
	nsRetract0   = "urn:xmpp:message-retract:0"
	nsFasten     = "urn:xmpp:fasten:0"
	nsReactions  = "urn:xmpp:reactions:0"
	nsReply      = "urn:xmpp:reply:0"
	nsFallback   = "urn:xmpp:fallback:0"
	nsOOB        = "jabber:x:oob"
	nsOMEMO      = "eu.siacs.conversations.axolotl"
	nsOMEMO2     = "urn:xmpp:omemo:2"
	nsChatStates = "http://jabber.org/protocol/chatstates"
	nsMarkers    = "urn:xmpp:chat-markers:0"
	nsReceipts   = "urn:xmpp:receipts"
	nsUpload     = "urn:xmpp:http:upload:0"
	nsBookmarks2 = "urn:xmpp:bookmarks:1"
	nsBookmarks1 = "storage:bookmarks"
	nsPrivate    = "jabber:iq:private"
	nsPubsub     = "http://jabber.org/protocol/pubsub"
	nsPing       = "urn:xmpp:ping"
	nsReference  = "urn:xmpp:reference:0"
	nsStanzas    = "urn:ietf:params:xml:ns:xmpp-stanzas"
	nsData       = "jabber:x:data"
)

// esc: a value escaped for an XML attribute or text.
func esc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// ---- Serialization (incoming stanza → bytes, bytes → tokens) ----

// propre: an element's attributes without the namespace declarations
// (encoding/xml writes them again from Name.Space; keeping them would
// duplicate xmlns).
func propre(t xml.Token) xml.Token {
	se, ok := t.(xml.StartElement)
	if !ok {
		return xml.CopyToken(t)
	}
	attrs := make([]xml.Attr, 0, len(se.Attr))
	for _, a := range se.Attr {
		if a.Name.Space == "xmlns" || (a.Name.Space == "" && a.Name.Local == "xmlns") {
			continue
		}
		attrs = append(attrs, a)
	}
	se.Attr = attrs
	return se
}

// serialiser writes a token stream as bytes.
func serialiser(r xml.TokenReader) ([]byte, error) {
	var buf bytes.Buffer
	e := xml.NewEncoder(&buf)
	for {
		t, err := r.Token()
		if t != nil {
			if err2 := e.EncodeToken(propre(t)); err2 != nil {
				return nil, err2
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if err := e.Flush(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// lecteur: tokens of a stanza written as a string.
type lecteur struct{ d *xml.Decoder }

func lire(s string) lecteur { return lecteur{xml.NewDecoder(strings.NewReader(s))} }

func (l lecteur) Token() (xml.Token, error) {
	t, err := l.d.Token()
	if t != nil {
		t = propre(t)
	}
	return t, err
}

// ---- Errors ----

type anyElem struct {
	XMLName xml.Name
	Text    string `xml:",chardata"`
}

type stError struct {
	Type string    `xml:"type,attr"`
	Code string    `xml:"code,attr"`
	Any  []anyElem `xml:",any"`
}

// condition: the defined condition ("item-not-found"…) and the text.
func (e *stError) condition() (string, string) {
	if e == nil {
		return "", ""
	}
	cond, text := "", ""
	for _, a := range e.Any {
		if a.XMLName.Local == "text" {
			text = strings.TrimSpace(a.Text)
		} else if cond == "" && (a.XMLName.Space == nsStanzas || a.XMLName.Space == "") {
			cond = a.XMLName.Local
		}
	}
	return cond, text
}

// erreurXMPP: an error stanza in Go.
type erreurXMPP struct {
	Condition string
	Texte     string
}

func (e *erreurXMPP) Error() string {
	if e.Texte != "" {
		return e.Condition + " : " + e.Texte
	}
	return e.Condition
}

// ---- Message ----

type stBody struct {
	Lang string `xml:"http://www.w3.org/XML/1998/namespace lang,attr"`
	Text string `xml:",chardata"`
}

type stDelay struct {
	Stamp string `xml:"stamp,attr"`
}

type stStanzaID struct {
	ID string `xml:"id,attr"`
	By string `xml:"by,attr"`
}

type stRef struct {
	ID string `xml:"id,attr"`
}

type stApplyTo struct {
	ID      string    `xml:"id,attr"`
	Retract *struct{} `xml:"urn:xmpp:message-retract:0 retract"`
}

type stReactions struct {
	ID        string   `xml:"id,attr"`
	Reactions []string `xml:"reaction"`
}

type stReply struct {
	To string `xml:"to,attr"`
	ID string `xml:"id,attr"`
}

type stFallback struct {
	For    string `xml:"for,attr"`
	Bodies []struct {
		Start string `xml:"start,attr"`
		End   string `xml:"end,attr"`
	} `xml:"body"`
}

type stOOB struct {
	URL  string `xml:"url"`
	Desc string `xml:"desc"`
}

type stCarbon struct {
	Forwarded stForwarded `xml:"urn:xmpp:forward:0 forwarded"`
}

type stForwarded struct {
	Delay   *stDelay   `xml:"urn:xmpp:delay delay"`
	Message *stMessage `xml:"message"`
}

type stMAMResult struct {
	QueryID   string      `xml:"queryid,attr"`
	ID        string      `xml:"id,attr"`
	Forwarded stForwarded `xml:"urn:xmpp:forward:0 forwarded"`
}

type stMUCUser struct {
	Items []struct {
		Affiliation string `xml:"affiliation,attr"`
		Role        string `xml:"role,attr"`
		JID         string `xml:"jid,attr"`
		Nick        string `xml:"nick,attr"`
	} `xml:"item"`
	Status []struct {
		Code int `xml:"code,attr"`
	} `xml:"status"`
	Invite *struct {
		From string `xml:"from,attr"`
	} `xml:"invite"`
	Destroy *struct{} `xml:"destroy"`
}

func (u *stMUCUser) code(c int) bool {
	if u == nil {
		return false
	}
	for _, s := range u.Status {
		if s.Code == c {
			return true
		}
	}
	return false
}

type stReference struct {
	Type  string `xml:"type,attr"`
	URI   string `xml:"uri,attr"`
	Begin string `xml:"begin,attr"`
}

type stMessage struct {
	XMLName xml.Name
	From    string `xml:"from,attr"`
	To      string `xml:"to,attr"`
	ID      string `xml:"id,attr"`
	Type    string `xml:"type,attr"`

	Bodies  []stBody `xml:"body"`
	Subject *string  `xml:"subject"`

	Delay      *stDelay      `xml:"urn:xmpp:delay delay"`
	StanzaIDs  []stStanzaID  `xml:"urn:xmpp:sid:0 stanza-id"`
	OriginID   *stRef        `xml:"urn:xmpp:sid:0 origin-id"`
	Replace    *stRef        `xml:"urn:xmpp:message-correct:0 replace"`
	Retract    *stRef        `xml:"urn:xmpp:message-retract:1 retract"`
	ApplyTo    *stApplyTo    `xml:"urn:xmpp:fasten:0 apply-to"`
	Reactions  *stReactions  `xml:"urn:xmpp:reactions:0 reactions"`
	Reply      *stReply      `xml:"urn:xmpp:reply:0 reply"`
	Fallbacks  []stFallback  `xml:"urn:xmpp:fallback:0 fallback"`
	OOB        []stOOB       `xml:"jabber:x:oob x"`
	OMEMO      *struct{}     `xml:"eu.siacs.conversations.axolotl encrypted"`
	OMEMO2     *struct{}     `xml:"urn:xmpp:omemo:2 encrypted"`
	Composing  *struct{}     `xml:"http://jabber.org/protocol/chatstates composing"`
	Paused     *struct{}     `xml:"http://jabber.org/protocol/chatstates paused"`
	Active     *struct{}     `xml:"http://jabber.org/protocol/chatstates active"`
	Markable   *struct{}     `xml:"urn:xmpp:chat-markers:0 markable"`
	ReceiptReq *struct{}     `xml:"urn:xmpp:receipts request"`
	Displayed  *stRef        `xml:"urn:xmpp:chat-markers:0 displayed"`
	Delivered  *stRef        `xml:"urn:xmpp:receipts received"`
	Sent       *stCarbon     `xml:"urn:xmpp:carbons:2 sent"`
	Received   *stCarbon     `xml:"urn:xmpp:carbons:2 received"`
	MAM        *stMAMResult  `xml:"urn:xmpp:mam:2 result"`
	MUCUser    *stMUCUser    `xml:"http://jabber.org/protocol/muc#user x"`
	References []stReference `xml:"urn:xmpp:reference:0 reference"`
	Error      *stError      `xml:"error"`
}

// body: the message's text (the body without a language, otherwise the first).
func (m *stMessage) body() (string, bool) {
	if len(m.Bodies) == 0 {
		return "", false
	}
	for _, b := range m.Bodies {
		if b.Lang == "" {
			return b.Text, true
		}
	}
	return m.Bodies[0].Text, true
}

// stanzaID: the stanza-id given by "by" (the room, or my account).
func (m *stMessage) stanzaID(by string) string {
	for _, s := range m.StanzaIDs {
		if strings.EqualFold(s.By, by) {
			return s.ID
		}
	}
	return ""
}

// origine: the sender's own id (origin-id, otherwise the id attribute).
func (m *stMessage) origine() string {
	if m.OriginID != nil && m.OriginID.ID != "" {
		return m.OriginID.ID
	}
	return m.ID
}

// sansReplique: the body without the fallback quote of a reply (XEP-0461
// with XEP-0428 ranges, in Unicode code points).
func (m *stMessage) sansReplique(body string) string {
	_, texte := m.replique(body)
	return texte
}

// replique: splits a reply's body into the quote its sender included for
// the clients without XEP-0461 (the XEP-0428 fallback range or, for a
// XEP-0461 reply without one, its leading "> " lines), flattened to one
// line without the ">" marks, and the real text.
func (m *stMessage) replique(body string) (cite, texte string) {
	for _, f := range m.Fallbacks {
		if f.For != nsReply {
			continue
		}
		for _, b := range f.Bodies {
			start, e1 := strconv.Atoi(b.Start)
			end, e2 := strconv.Atoi(b.End)
			r := []rune(body)
			if e1 != nil || e2 != nil || start < 0 || end > len(r) || start >= end {
				continue
			}
			return sansChevrons(string(r[start:end])), strings.TrimLeft(string(r[:start])+string(r[end:]), "\n")
		}
	}
	if m.Reply == nil || !strings.HasPrefix(body, ">") {
		return "", body
	}
	lignes := strings.SplitAfter(body, "\n")
	n := 0
	for n < len(lignes) && strings.HasPrefix(lignes[n], ">") {
		n++
	}
	if n == len(lignes) {
		return "", body // only quoted lines: keep them, it is the text
	}
	return sansChevrons(strings.Join(lignes[:n], "")), strings.TrimLeft(strings.Join(lignes[n:], ""), "\n")
}

// sansChevrons: quoted lines ("> text") as one line of text.
func sansChevrons(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), ">"))
		if l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, " ")
}

func decodeMessage(raw []byte) (*stMessage, error) {
	var m stMessage
	if err := xml.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// heure: a XEP-0082 date in milliseconds (0 if unreadable).
func heure(stamp string) int64 {
	if stamp == "" {
		return 0
	}
	for _, f := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05Z0700"} {
		if t, err := time.Parse(f, stamp); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

// ---- Presence ----

type stPresence struct {
	XMLName xml.Name
	From    string     `xml:"from,attr"`
	To      string     `xml:"to,attr"`
	ID      string     `xml:"id,attr"`
	Type    string     `xml:"type,attr"`
	MUCUser *stMUCUser `xml:"http://jabber.org/protocol/muc#user x"`
	Error   *stError   `xml:"error"`
}

// ---- IQ ----

type stIQ struct {
	XMLName xml.Name
	ID      string   `xml:"id,attr"`
	Type    string   `xml:"type,attr"`
	From    string   `xml:"from,attr"`
	To      string   `xml:"to,attr"`
	Error   *stError `xml:"error"`
	Inner   []byte   `xml:",innerxml"`
}

// iqErreur: the response's error, if it is one.
func iqErreur(raw []byte) error {
	var iq stIQ
	if err := xml.Unmarshal(raw, &iq); err != nil {
		return err
	}
	if iq.Type == "error" {
		cond, text := iq.Error.condition()
		if cond == "" {
			cond = "undefined-condition"
		}
		return &erreurXMPP{Condition: cond, Texte: text}
	}
	return nil
}

// Roster (RFC 6121).
type stRoster struct {
	Query struct {
		Items []stRosterItem `xml:"item"`
	} `xml:"jabber:iq:roster query"`
}

type stRosterItem struct {
	JID          string   `xml:"jid,attr"`
	Name         string   `xml:"name,attr"`
	Subscription string   `xml:"subscription,attr"`
	Groups       []string `xml:"group"`
}

// Data forms (XEP-0004), as used in disco#info and upload.
type stForm struct {
	Type   string `xml:"type,attr"`
	Fields []struct {
		Var    string   `xml:"var,attr"`
		Values []string `xml:"value"`
	} `xml:"field"`
}

func (f stForm) valeur(v string) string {
	for _, x := range f.Fields {
		if x.Var == v && len(x.Values) > 0 {
			return x.Values[0]
		}
	}
	return ""
}

type stDiscoInfo struct {
	Query struct {
		Identities []struct {
			Category string `xml:"category,attr"`
			Type     string `xml:"type,attr"`
			Name     string `xml:"name,attr"`
		} `xml:"identity"`
		Features []struct {
			Var string `xml:"var,attr"`
		} `xml:"feature"`
		Forms []stForm `xml:"jabber:x:data x"`
	} `xml:"http://jabber.org/protocol/disco#info query"`
}

func (d *stDiscoInfo) feature(v string) bool {
	for _, f := range d.Query.Features {
		if f.Var == v {
			return true
		}
	}
	return false
}

func (d *stDiscoInfo) identite(cat, typ string) (string, bool) {
	for _, i := range d.Query.Identities {
		if i.Category == cat && (typ == "" || i.Type == typ) {
			return i.Name, true
		}
	}
	return "", false
}

func (d *stDiscoInfo) formulaire(formType string) (stForm, bool) {
	for _, f := range d.Query.Forms {
		if f.valeur("FORM_TYPE") == formType {
			return f, true
		}
	}
	return stForm{}, false
}

type stRSM struct {
	First string `xml:"first"`
	Last  string `xml:"last"`
	Count string `xml:"count"`
}

type stDiscoItems struct {
	Query struct {
		Items []struct {
			JID  string `xml:"jid,attr"`
			Name string `xml:"name,attr"`
			Node string `xml:"node,attr"`
		} `xml:"item"`
		Set *stRSM `xml:"http://jabber.org/protocol/rsm set"`
	} `xml:"http://jabber.org/protocol/disco#items query"`
}

type stMAMFin struct {
	Fin struct {
		Complete string `xml:"complete,attr"`
		Set      stRSM  `xml:"http://jabber.org/protocol/rsm set"`
	} `xml:"urn:xmpp:mam:2 fin"`
}

type stSlot struct {
	Slot struct {
		Put struct {
			URL     string `xml:"url,attr"`
			Headers []struct {
				Name  string `xml:"name,attr"`
				Value string `xml:",chardata"`
			} `xml:"header"`
		} `xml:"put"`
		Get struct {
			URL string `xml:"url,attr"`
		} `xml:"get"`
	} `xml:"urn:xmpp:http:upload:0 slot"`
}

// Bookmarks: XEP-0402 (PEP, one item per room) and XEP-0048 (private XML).
type stConference2 struct {
	Name     string `xml:"name,attr"`
	Autojoin string `xml:"autojoin,attr"`
	Nick     string `xml:"nick"`
	Password string `xml:"password"`
}

type stPubsubItems struct {
	Pubsub struct {
		Items struct {
			Items []struct {
				ID         string        `xml:"id,attr"`
				Conference stConference2 `xml:"urn:xmpp:bookmarks:1 conference"`
			} `xml:"item"`
		} `xml:"items"`
	} `xml:"http://jabber.org/protocol/pubsub pubsub"`
}

type stConference1 struct {
	JID      string `xml:"jid,attr"`
	Name     string `xml:"name,attr"`
	Autojoin string `xml:"autojoin,attr"`
	Nick     string `xml:"nick"`
	Password string `xml:"password"`
}

type stPrivate struct {
	Query struct {
		Storage struct {
			Conferences []stConference1 `xml:"conference"`
			Other       []byte          `xml:",innerxml"`
		} `xml:"storage:bookmarks storage"`
	} `xml:"jabber:iq:private query"`
}

// Bookmark notifications (PEP +notify): <event><items node=…><item id=…>.
type stPEPEvent struct {
	Event *struct {
		Items struct {
			Node  string `xml:"node,attr"`
			Items []struct {
				ID         string        `xml:"id,attr"`
				Conference stConference2 `xml:"urn:xmpp:bookmarks:1 conference"`
			} `xml:"item"`
			Retracts []struct {
				ID string `xml:"id,attr"`
			} `xml:"retract"`
		} `xml:"items"`
	} `xml:"http://jabber.org/protocol/pubsub#event event"`
}

// ---- Builders (outgoing) ----

func attrTo(to string) string {
	if to == "" {
		return ""
	}
	return ` to="` + esc(to) + `"`
}

func iqGet(id, to, payload string) string {
	return `<iq type="get" id="` + esc(id) + `"` + attrTo(to) + `>` + payload + `</iq>`
}

func iqSet(id, to, payload string) string {
	return `<iq type="set" id="` + esc(id) + `"` + attrTo(to) + `>` + payload + `</iq>`
}

// rsm: a RSM paging element (XEP-0059). before: "" = no before; "-" = last page.
func rsm(max int, after, before string) string {
	s := `<set xmlns="` + nsRSM + `"><max>` + strconv.Itoa(max) + `</max>`
	if after != "" {
		s += `<after>` + esc(after) + `</after>`
	}
	switch before {
	case "":
	case "-":
		s += `<before/>`
	default:
		s += `<before>` + esc(before) + `</before>`
	}
	return s + `</set>`
}

// mamQuery: one MAM page, newest first (before), optionally with a contact.
func mamQuery(queryID, with string, max int, before string) string {
	form := `<x xmlns="` + nsData + `" type="submit"><field var="FORM_TYPE" type="hidden"><value>` + nsMAM + `</value></field>`
	if with != "" {
		form += `<field var="with"><value>` + esc(with) + `</value></field>`
	}
	form += `</x>`
	if before == "" {
		before = "-"
	}
	return `<query xmlns="` + nsMAM + `" queryid="` + esc(queryID) + `">` + form + rsm(max, "", before) + `</query>`
}

// sortant: what goes in an outgoing message.
type sortant struct {
	to, typ, id string
	body        string
	oob         string
	replace     string // XEP-0308
	replyTo     string // XEP-0461: id
	replyJID    string
	replyLen    int    // fallback length in runes (the quote at the head of body)
	retract     string // XEP-0424
	reactionsID string // XEP-0444
	reactions   []string
	chatState   string // XEP-0085
	displayed   string // XEP-0333
	received    string // XEP-0184
	muc         bool   // private message through a room
	noStore     bool
}

func (s sortant) xml() string {
	var b strings.Builder
	b.WriteString(`<message to="` + esc(s.to) + `" type="` + esc(s.typ) + `" id="` + esc(s.id) + `">`)
	if s.body != "" {
		b.WriteString(`<body>` + esc(s.body) + `</body>`)
	}
	if s.id != "" && (s.body != "" || s.retract != "" || s.reactionsID != "") {
		b.WriteString(`<origin-id xmlns="` + nsSID + `" id="` + esc(s.id) + `"/>`)
	}
	if s.oob != "" {
		b.WriteString(`<x xmlns="` + nsOOB + `"><url>` + esc(s.oob) + `</url></x>`)
	}
	if s.replace != "" {
		b.WriteString(`<replace xmlns="` + nsCorrect + `" id="` + esc(s.replace) + `"/>`)
	}
	if s.replyTo != "" {
		b.WriteString(`<reply xmlns="` + nsReply + `" id="` + esc(s.replyTo) + `"`)
		if s.replyJID != "" {
			b.WriteString(` to="` + esc(s.replyJID) + `"`)
		}
		b.WriteString(`/>`)
		if s.replyLen > 0 {
			b.WriteString(`<fallback xmlns="` + nsFallback + `" for="` + nsReply + `"><body start="0" end="` + strconv.Itoa(s.replyLen) + `"/></fallback>`)
		}
	}
	if s.retract != "" {
		b.WriteString(`<retract xmlns="` + nsRetract + `" id="` + esc(s.retract) + `"/>`)
		b.WriteString(`<fallback xmlns="` + nsFallback + `" for="` + nsRetract + `"/>`)
		b.WriteString(`<store xmlns="urn:xmpp:hints"/>`)
	}
	if s.reactionsID != "" {
		b.WriteString(`<reactions xmlns="` + nsReactions + `" id="` + esc(s.reactionsID) + `">`)
		for _, r := range s.reactions {
			b.WriteString(`<reaction>` + esc(r) + `</reaction>`)
		}
		b.WriteString(`</reactions><store xmlns="urn:xmpp:hints"/>`)
	}
	if s.chatState != "" {
		b.WriteString(`<` + s.chatState + ` xmlns="` + nsChatStates + `"/>`)
	} else if s.body != "" && s.typ == "chat" {
		b.WriteString(`<active xmlns="` + nsChatStates + `"/><markable xmlns="` + nsMarkers + `"/><request xmlns="` + nsReceipts + `"/>`)
	}
	if s.displayed != "" {
		b.WriteString(`<displayed xmlns="` + nsMarkers + `" id="` + esc(s.displayed) + `"/>`)
	}
	if s.received != "" {
		b.WriteString(`<received xmlns="` + nsReceipts + `" id="` + esc(s.received) + `"/>`)
	}
	if s.muc {
		b.WriteString(`<x xmlns="` + nsMUCUser + `"/>`)
	}
	if s.noStore {
		b.WriteString(`<no-store xmlns="urn:xmpp:hints"/>`)
	}
	b.WriteString(`</message>`)
	return b.String()
}

// presenceSalon: joining a room (history: none, MAM gives it on opening).
func presenceSalon(occupant, password string) string {
	x := `<x xmlns="` + nsMUC + `"><history maxstanzas="0"/>`
	if password != "" {
		x += `<password>` + esc(password) + `</password>`
	}
	x += `</x>`
	return `<presence to="` + esc(occupant) + `">` + x + `</presence>`
}

func bookmark2(room, name, nick, password string) string {
	c := `<conference xmlns="` + nsBookmarks2 + `" autojoin="true"`
	if name != "" {
		c += ` name="` + esc(name) + `"`
	}
	c += `>`
	if nick != "" {
		c += `<nick>` + esc(nick) + `</nick>`
	}
	if password != "" {
		c += `<password>` + esc(password) + `</password>`
	}
	c += `</conference>`
	opts := `<publish-options><x xmlns="` + nsData + `" type="submit">` +
		`<field var="FORM_TYPE" type="hidden"><value>http://jabber.org/protocol/pubsub#publish-options</value></field>` +
		`<field var="pubsub#persist_items"><value>true</value></field>` +
		`<field var="pubsub#max_items"><value>max</value></field>` +
		`<field var="pubsub#send_last_published_item"><value>never</value></field>` +
		`<field var="pubsub#access_model"><value>whitelist</value></field></x></publish-options>`
	return `<pubsub xmlns="` + nsPubsub + `"><publish node="` + nsBookmarks2 + `"><item id="` + esc(room) + `">` + c + `</item></publish>` + opts + `</pubsub>`
}

func retraitBookmark2(room string) string {
	return `<pubsub xmlns="` + nsPubsub + `"><retract node="` + nsBookmarks2 + `" notify="true"><item id="` + esc(room) + `"/></retract></pubsub>`
}

func bookmarks1(confs []stConference1) string {
	var b strings.Builder
	b.WriteString(`<query xmlns="` + nsPrivate + `"><storage xmlns="` + nsBookmarks1 + `">`)
	for _, c := range confs {
		b.WriteString(`<conference jid="` + esc(c.JID) + `" autojoin="` + esc(firstOf(c.Autojoin, "false")) + `"`)
		if c.Name != "" {
			b.WriteString(` name="` + esc(c.Name) + `"`)
		}
		b.WriteString(`>`)
		if c.Nick != "" {
			b.WriteString(`<nick>` + esc(c.Nick) + `</nick>`)
		}
		if c.Password != "" {
			b.WriteString(`<password>` + esc(c.Password) + `</password>`)
		}
		b.WriteString(`</conference>`)
	}
	b.WriteString(`</storage></query>`)
	return b.String()
}

func requeteSlot(nom string, taille int64, mime string) string {
	return fmt.Sprintf(`<request xmlns="%s" filename="%s" size="%d" content-type="%s"/>`, nsUpload, esc(nom), taille, esc(mime))
}

// estVrai: an XML boolean.
func estVrai(s string) bool { return s == "true" || s == "1" }
