package main

// Offline tests: the login against an in-process server, and the stanzas
// fed by hand through a fake link (no network, no real account).

import (
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestSerialisationSansDoublons(t *testing.T) {
	raw, err := serialiser(lire(`<message xmlns="jabber:client" to="a@b"><body>a &amp; b</body><x xmlns="jabber:x:oob"><url>u</url></x></message>`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(raw), `xmlns="jabber:x:oob"`) != 2 || strings.Contains(string(raw), `xmlns="jabber:x:oob" xmlns=`) {
		t.Fatalf("xmlns en double : %s", raw)
	}
	m, err := decodeMessage(raw)
	if err != nil || len(m.OOB) != 1 || m.OOB[0].URL != "u" {
		t.Fatalf("relecture : %+v %v", m, err)
	}
	if b, _ := m.body(); b != "a & b" {
		t.Fatalf("corps : %q", b)
	}
}

func TestLoginEtRoster(t *testing.T) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	c := capturer(t)
	ctx, annule := context.WithCancel(context.Background())
	defer annule()
	p := newPont(ctx)
	p.connecter = connecteurTest(t, "secret")
	p.login("Jo@Exemple.org", "secret", "")
	c.attendre(t, "paired", ev("paired"))
	acc := c.attendre(t, "account", ev("account"))
	if acc["id"] != "jo@exemple.org" || acc["service"] != "xmpp" {
		t.Fatalf("account : %v", acc)
	}
	c.attendre(t, "ready", func(e map[string]any) bool { return e["ev"] == "state" && e["state"] == "ready" })
	// The session is on disk, 0600, with the password and the resource.
	st, err := os.Stat(sessionPath())
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("session.json : %v %v", st, err)
	}
	sf, err := loadSession()
	if err != nil || sf.Password != "secret" || !strings.HasPrefix(sf.Resource, "jasette-") {
		t.Fatalf("session : %+v %v", sf, err)
	}
	p.listContacts()
	ct := c.attendre(t, "contacts", ev("contacts"))
	items := ct["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != "ami@exemple.org" || items[0].(map[string]any)["name"] != "Ami" {
		t.Fatalf("contacts : %v", ct)
	}
	p.search("am")
	s := c.attendre(t, "search", ev("search"))
	if len(s["items"].([]any)) != 1 {
		t.Fatalf("recherche : %v", s)
	}
	p.unpair()
	c.attendre(t, "unpaired", func(e map[string]any) bool { return e["ev"] == "state" && e["state"] == "unpaired" })
	if _, err := os.Stat(sessionPath()); err == nil {
		t.Fatal("session.json gardé après unpair")
	}
}

func TestLoginRefuse(t *testing.T) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	c := capturer(t)
	ctx, annule := context.WithCancel(context.Background())
	defer annule()
	p := newPont(ctx)
	p.connecter = connecteurTest(t, "secret")
	p.login("jo@exemple.org", "mauvais", "")
	e := c.attendre(t, "error login", func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == "login" })
	if !strings.Contains(e["text"].(string), "mot de passe") {
		t.Fatalf("texte : %v", e)
	}
	c.attendre(t, "unpaired", func(e map[string]any) bool { return e["ev"] == "state" && e["state"] == "unpaired" })
	if _, err := os.Stat(sessionPath()); err == nil {
		t.Fatal("session écrite malgré le refus")
	}
	p.login("pas-une-adresse", "x", "")
	c.attendre(t, "adresse", func(e map[string]any) bool {
		return e["ev"] == "error" && strings.Contains(e["text"].(string), "adresse complète")
	})
}

func TestMessageUnAUn(t *testing.T) {
	p, f, c := pontConnecte(t)
	p.roster["ami@exemple.org"] = stRosterItem{JID: "ami@exemple.org", Name: "Ami"}
	p.recu(messageXML(`<message xmlns="jabber:client" from="ami@exemple.org/tel" to="moi@exemple.org/jasette-1" type="chat" id="m1"><body>salut</body><markable xmlns="urn:xmpp:chat-markers:0"/><request xmlns="urn:xmpp:receipts"/><stanza-id xmlns="urn:xmpp:sid:0" by="moi@exemple.org" id="arch1"/></message>`))
	m := c.attendre(t, "message", ev("message"))["item"].(map[string]any)
	if m["id"] != "m1" || m["conv"] != "ami@exemple.org" || m["text"] != "salut" || m["sender"] != "Ami" || m["from_me"] != false {
		t.Fatalf("message : %v", m)
	}
	conv := c.attendre(t, "conversation", ev("conversation"))["item"].(map[string]any)
	if conv["unread"] != true || conv["name"] != "Ami" || conv["large"] != nil {
		t.Fatalf("conversation : %v", conv)
	}
	// Read: the only command that sends markers.
	if len(f.tous()) != 0 {
		t.Fatalf("envoyé sans commande : %v", f.tous())
	}
	p.markRead(Cmd{Conv: "ami@exemple.org"})
	f.contient(t, `<displayed xmlns="urn:xmpp:chat-markers:0" id="m1"/>`, `<received xmlns="urn:xmpp:receipts" id="m1"/>`, `to="ami@exemple.org/tel"`)

	// Sending.
	c.vider()
	p.send(Cmd{Conv: "ami@exemple.org", Text: "ça va ?", TmpID: "t1"})
	st := f.contient(t, `<body>ça va ?</body>`, `type="chat"`, `to="ami@exemple.org"`)
	c.attendre(t, "sent", func(e map[string]any) bool { return e["ev"] == "sent" && e["ok"] == true && e["tmp_id"] == "t1" })
	m = c.attendre(t, "mon message", ev("message"))["item"].(map[string]any)
	if m["from_me"] != true || m["tmp_id"] != "t1" || m["id"] != idDe(st) {
		t.Fatalf("envoi : %v", m)
	}
	// A receipt then a displayed marker: delivered then read.
	c.vider()
	p.recu(messageXML(`<message from="ami@exemple.org/tel" type="chat"><received xmlns="urn:xmpp:receipts" id="%s"/></message>`, idDe(st)))
	m = c.attendre(t, "remis", ev("message"))["item"].(map[string]any)
	if m["status"] != "OUTGOING_DELIVERED" {
		t.Fatalf("statut : %v", m)
	}

	// Carbon of a message sent from my phone.
	c.vider()
	p.recu([]byte(`<message from="" to="moi@exemple.org/jasette-1"><sent xmlns="urn:xmpp:carbons:2"><forwarded xmlns="urn:xmpp:forward:0"><message xmlns="jabber:client" from="moi@exemple.org/tel" to="ami@exemple.org" type="chat" id="c1"><body>depuis le téléphone</body></message></forwarded></sent></message>`))
	m = c.attendre(t, "carbon", ev("message"))["item"].(map[string]any)
	if m["from_me"] != true || m["conv"] != "ami@exemple.org" || m["text"] != "depuis le téléphone" {
		t.Fatalf("carbon : %v", m)
	}
	// A forged carbon (from someone else) is ignored.
	c.vider()
	p.recu([]byte(`<message from="pirate@ailleurs.org" to="moi@exemple.org/jasette-1"><received xmlns="urn:xmpp:carbons:2"><forwarded xmlns="urn:xmpp:forward:0"><message xmlns="jabber:client" from="ami@exemple.org/x" to="moi@exemple.org" type="chat" id="f1"><body>faux</body></message></forwarded></received></message>`))
	time.Sleep(50 * time.Millisecond)
	for _, e := range c.evs() {
		if e["ev"] == "message" {
			t.Fatalf("carbon forgé accepté : %v", e)
		}
	}
	// Typing.
	p.recu([]byte(`<message from="ami@exemple.org/tel" type="chat"><composing xmlns="http://jabber.org/protocol/chatstates"/></message>`))
	c.attendre(t, "typing", func(e map[string]any) bool { return e["ev"] == "typing" && e["on"] == true })
}

func TestCorrectionRetraitReaction(t *testing.T) {
	p, f, c := pontConnecte(t)
	p.recu([]byte(`<message from="ami@exemple.org/tel" type="chat" id="m1"><body>bonjuor</body></message>`))
	c.attendre(t, "message", ev("message"))
	// Correction by the author.
	c.vider()
	p.recu([]byte(`<message from="ami@exemple.org/tel" type="chat" id="m2"><body>bonjour</body><replace xmlns="urn:xmpp:message-correct:0" id="m1"/></message>`))
	m := c.attendre(t, "corrigé", ev("message"))["item"].(map[string]any)
	if m["id"] != "m1" || m["text"] != "bonjour" || m["edited"] != true {
		t.Fatalf("correction : %v", m)
	}
	// A correction by someone else is refused.
	c.vider()
	p.recu([]byte(`<message from="autre@exemple.org/x" type="chat" id="m3"><body>pirate</body><replace xmlns="urn:xmpp:message-correct:0" id="m1"/></message>`))
	time.Sleep(30 * time.Millisecond)
	for _, e := range c.evs() {
		if e["ev"] == "message" && e["item"].(map[string]any)["id"] == "m1" {
			t.Fatalf("correction d'un autre acceptée : %v", e)
		}
	}
	// Reaction.
	c.vider()
	p.recu([]byte(`<message from="ami@exemple.org/tel" type="chat" id="r1"><reactions xmlns="urn:xmpp:reactions:0" id="m1"><reaction>👍</reaction></reactions></message>`))
	m = c.attendre(t, "réaction", ev("message"))["item"].(map[string]any)
	if r := m["reactions"].([]any); len(r) != 1 || r[0].(map[string]any)["emoji"] != "👍" || r[0].(map[string]any)["actor"] != "ami@exemple.org" {
		t.Fatalf("réaction : %v", m)
	}
	// Retraction (current form), then the old fastening form on another.
	c.vider()
	p.recu([]byte(`<message from="ami@exemple.org/tel" type="chat" id="x1"><retract xmlns="urn:xmpp:message-retract:1" id="m1"/><body>retiré</body></message>`))
	m = c.attendre(t, "retiré", ev("message"))["item"].(map[string]any)
	if m["system"] != "deleted" || m["text"] != "🚫 Message retiré" {
		t.Fatalf("retrait : %v", m)
	}
	p.recu([]byte(`<message from="ami@exemple.org/tel" type="chat" id="m4"><body>deux</body></message>`))
	c.vider()
	p.recu([]byte(`<message from="ami@exemple.org/tel" type="chat" id="x2"><apply-to xmlns="urn:xmpp:fasten:0" id="m4"><retract xmlns="urn:xmpp:message-retract:0"/></apply-to></message>`))
	m = c.attendre(t, "retiré v0", ev("message"))["item"].(map[string]any)
	if m["id"] != "m4" || m["system"] != "deleted" {
		t.Fatalf("retrait v0 : %v", m)
	}

	// Mine: react, edit (last only), retract.
	p.send(Cmd{Conv: "ami@exemple.org", Text: "premier", TmpID: "a"})
	p.send(Cmd{Conv: "ami@exemple.org", Text: "second", TmpID: "b"})
	premier := idDe(f.contient(t, "<body>premier</body>"))
	second := idDe(f.contient(t, "<body>second</body>"))
	c.vider()
	p.edit(Cmd{Conv: "ami@exemple.org", ID: premier, Text: "corrigé"})
	e := c.attendre(t, "refus", func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == "edit" })
	if !strings.Contains(e["text"].(string), "dernier") {
		t.Fatalf("edit : %v", e)
	}
	p.edit(Cmd{Conv: "ami@exemple.org", ID: second, Text: "second !"})
	f.contient(t, `<body>second !</body>`, `<replace xmlns="urn:xmpp:message-correct:0" id="`+second+`"/>`)
	c.attendre(t, "edited", func(e map[string]any) bool {
		return e["ev"] == "message" && e["item"].(map[string]any)["edited"] == true
	})
	p.react(Cmd{Conv: "ami@exemple.org", ID: "m4", Emoji: "❤️"})
	f.contient(t, `<reactions xmlns="urn:xmpp:reactions:0" id="m4"><reaction>❤️</reaction></reactions>`)
	p.react(Cmd{Conv: "ami@exemple.org", ID: "m4", Emoji: ""})
	f.contient(t, `<reactions xmlns="urn:xmpp:reactions:0" id="m4"></reactions>`)
	p.retirer(Cmd{Conv: "ami@exemple.org", ID: premier})
	f.contient(t, `<retract xmlns="urn:xmpp:message-retract:1" id="`+premier+`"/>`)
	p.retirer(Cmd{Conv: "ami@exemple.org", ID: "m4"})
	c.attendre(t, "refus retrait", func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == "retirer" })
}

func TestOMEMOEtPieces(t *testing.T) {
	p, _, c := pontConnecte(t)
	p.recu([]byte(`<message from="ami@exemple.org/tel" type="chat" id="o1"><body>I sent you an OMEMO encrypted message</body><encrypted xmlns="eu.siacs.conversations.axolotl"><header sid="1"/><payload>xx</payload></encrypted></message>`))
	m := c.attendre(t, "omemo", ev("message"))["item"].(map[string]any)
	if m["text"] != texteOMEMO || m["system"] != "omemo_unsupported" {
		t.Fatalf("OMEMO : %v", m)
	}
	c.vider()
	p.recu([]byte(`<message from="ami@exemple.org/tel" type="chat" id="f1"><body>https://up.exemple.org/abc/photo%201.jpg</body><x xmlns="jabber:x:oob"><url>https://up.exemple.org/abc/photo%201.jpg</url></x></message>`))
	m = c.attendre(t, "pièce", ev("message"))["item"].(map[string]any)
	a := m["attachments"].([]any)[0].(map[string]any)
	if m["text"] != "" || a["mime"] != "image/jpeg" || a["name"] != "photo 1.jpg" || a["key"] == nil {
		t.Fatalf("pièce : %v", m)
	}
	c.vider()
	p.recu([]byte(`<message from="ami@exemple.org/tel" type="chat" id="f2"><body>aesgcm://up.exemple.org/x/y.png#abcd</body></message>`))
	m = c.attendre(t, "aesgcm", ev("message"))["item"].(map[string]any)
	if m["text"] != "" || len(m["attachments"].([]any)) != 1 {
		t.Fatalf("aesgcm : %v", m)
	}
	p.download(Cmd{MediaID: "aesgcm://up.exemple.org/x/y.png#abcd"})
	c.attendre(t, "media refusé", func(e map[string]any) bool {
		return e["ev"] == "media" && strings.Contains(e["error"].(string), "OMEMO")
	})
}

func TestSalonMessagesEtMentions(t *testing.T) {
	p, f, c := pontConnecte(t)
	room := "go@conference.exemple.org"
	salonRejoint(p, room)
	p.recu([]byte(`<message from="go@conference.exemple.org/alice" type="groupchat" id="a1"><body>salut MOI, ça va ?</body><stanza-id xmlns="urn:xmpp:sid:0" by="go@conference.exemple.org" id="s1"/></message>`))
	m := c.attendre(t, "message salon", ev("message"))["item"].(map[string]any)
	if m["id"] != "s1" || m["sender"] != "alice" || m["sender_id"] != "alice" || m["mentions_me"] != true {
		t.Fatalf("salon : %v", m)
	}
	conv := c.attendre(t, "conversation", ev("conversation"))["item"].(map[string]any)
	if conv["large"] != true || conv["kind"] != "muc" || conv["parent"] != "muc:conference.exemple.org" || conv["mentions"].(float64) != 1 {
		t.Fatalf("conversation salon : %v", conv)
	}
	if mentionne("salut moitié", "moi") || !mentionne("@moi: hé", "moi") {
		t.Fatal("mentionne")
	}
	// My message comes back with the room's stanza-id: one message, with tmp_id.
	c.vider()
	p.send(Cmd{Conv: room, Text: "réponse", TmpID: "t9", ReplyTo: "s1"})
	st := f.contient(t, `type="groupchat"`, `<reply xmlns="urn:xmpp:reply:0" id="s1" to="go@conference.exemple.org/alice"/>`, `<fallback xmlns="urn:xmpp:fallback:0" for="urn:xmpp:reply:0"><body start="0" end=`)
	for _, e := range c.evs() {
		if e["ev"] == "message" {
			t.Fatalf("message affiché avant l'écho : %v", e)
		}
	}
	corps := regexp.MustCompile(`<body>([^<]*)</body>`).FindStringSubmatch(st)[1]
	p.recu(messageXML(`<message from="go@conference.exemple.org/moi" type="groupchat" id="%s"><body>%s</body><reply xmlns="urn:xmpp:reply:0" id="s1"/><fallback xmlns="urn:xmpp:fallback:0" for="urn:xmpp:reply:0"><body start="0" end="%d"/></fallback><stanza-id xmlns="urn:xmpp:sid:0" by="go@conference.exemple.org" id="s2"/></message>`,
		idDe(st), corps, len([]rune("> salut MOI, ça va ?\n"))))
	m = c.attendre(t, "écho", ev("message"))["item"].(map[string]any)
	if m["id"] != "s2" || m["tmp_id"] != "t9" || m["from_me"] != true || m["text"] != "↪ alice : salut MOI, ça va ?\nréponse" || m["reply_to"] != "s1" {
		t.Fatalf("écho : %v", m)
	}
	// Reaction in a room: by stanza-id, echoed by the room.
	p.react(Cmd{Conv: room, ID: "s1", Emoji: "🎉"})
	f.contient(t, `<reactions xmlns="urn:xmpp:reactions:0" id="s1">`)
	// Subject: no message.
	c.vider()
	p.recu([]byte(`<message from="go@conference.exemple.org" type="groupchat" id="sub"><subject>Le langage Go</subject></message>`))
	time.Sleep(30 * time.Millisecond)
	if p.convs[room].Sujet != "Le langage Go" {
		t.Fatal("sujet")
	}
	for _, e := range c.evs() {
		if e["ev"] == "message" {
			t.Fatalf("sujet affiché comme message : %v", e)
		}
	}
	// A message from an unknown room is ignored.
	p.recu([]byte(`<message from="autre@conference.exemple.org/x" type="groupchat" id="z"><body>?</body></message>`))
	if p.convs["autre@conference.exemple.org"] != nil {
		t.Fatal("salon inconnu accepté")
	}
}

// joinFaux: answers a join presence like a room would.
func joinFaux(p *Pont, reponse func(occupant string) string) func(string) {
	re := regexp.MustCompile(`<presence to="([^"]+)">`)
	return func(s string) {
		m := re.FindStringSubmatch(s)
		if m == nil {
			return
		}
		if r := reponse(m[1]); r != "" {
			go p.recu([]byte(r))
		}
	}
}

func TestRejoindreSalon(t *testing.T) {
	p, f, c := pontConnecte(t)
	p.servicesMUC = []string{"conference.exemple.org"}
	p.bookmarks2 = true
	f.repondre = func(s string) string {
		if strings.Contains(s, nsPubsub) {
			return `<iq type="result" id="` + idDe(s) + `"/>`
		}
		if strings.Contains(s, nsDiscoInfo) {
			return `<iq type="result" id="` + idDe(s) + `"><query xmlns="` + nsDiscoInfo + `"><identity category="conference" type="text" name="Gophers"/></query></iq>`
		}
		return ""
	}
	// The nick is taken once: "moi_" gets in.
	f.surEnvoi = joinFaux(p, func(occ string) string {
		if strings.HasSuffix(occ, "/moi") {
			return `<presence from="` + occ + `" type="error"><error type="cancel"><conflict xmlns="` + nsStanzas + `"/></error></presence>`
		}
		return `<presence from="` + occ + `"><x xmlns="` + nsMUCUser + `"><item affiliation="none" role="participant"/><status code="110"/></x></presence>`
	})
	p.rejoindreSalon(Cmd{Name: "go", Req: "r1"})
	ok := c.attendre(t, "salon_rejoint", ev("salon_rejoint"))
	if ok["conv"] != "go@conference.exemple.org" || ok["req"] != "r1" {
		t.Fatalf("salon_rejoint : %v", ok)
	}
	conv := c.attendre(t, "conversation ouverte", func(e map[string]any) bool { return e["ev"] == "conversation" && e["open"] == true })["item"].(map[string]any)
	if conv["name"] != "Gophers" || conv["large"] != true || conv["read_only"] != false {
		t.Fatalf("conversation : %v", conv)
	}
	f.contient(t, `<presence to="go@conference.exemple.org/moi_">`, `<history maxstanzas="0"/>`)
	f.contient(t, `<publish node="urn:xmpp:bookmarks:1"><item id="go@conference.exemple.org">`, `autojoin="true"`, `<nick>moi_</nick>`)

	// Each refusal and its SALONS.md code.
	cas := map[string]string{
		"item-not-found":        "introuvable",
		"registration-required": "sur_invitation",
		"forbidden":             "banni",
		"not-authorized":        "cle_requise",
		"service-unavailable":   "complet",
		"not-allowed":           "refuse",
	}
	for cond, code := range cas {
		c.vider()
		f.surEnvoi = joinFaux(p, func(occ string) string {
			return `<presence from="` + occ + `" type="error"><error type="cancel"><` + cond + ` xmlns="` + nsStanzas + `"/></error></presence>`
		})
		p.rejoindreSalon(Cmd{ID: "x@conference.exemple.org", Req: cond})
		e := c.attendre(t, cond, func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == "rejoindre_salon" })
		if e["code"] != code || e["req"] != cond || e["id"] != "x@conference.exemple.org" {
			t.Fatalf("%s : %v", cond, e)
		}
		if p.convs["x@conference.exemple.org"] != nil {
			t.Fatalf("%s : salon gardé", cond)
		}
	}
	// A room that would be created (status 201): left at once, "introuvable".
	c.vider()
	f.surEnvoi = joinFaux(p, func(occ string) string {
		return `<presence from="` + occ + `"><x xmlns="` + nsMUCUser + `"><status code="110"/><status code="201"/></x></presence>`
	})
	p.rejoindreSalon(Cmd{ID: "neuf@conference.exemple.org"})
	e := c.attendre(t, "201", func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == "rejoindre_salon" })
	if e["code"] != "introuvable" {
		t.Fatalf("201 : %v", e)
	}
	f.contient(t, `<presence type="unavailable" to="neuf@conference.exemple.org/moi"/>`)

	// Leaving.
	c.vider()
	p.quitterSalon(Cmd{Conv: "go@conference.exemple.org", Req: "q"})
	c.attendre(t, "deleted", func(e map[string]any) bool { return e["ev"] == "deleted" && e["conv"] == "go@conference.exemple.org" })
	c.attendre(t, "salon_quitte", func(e map[string]any) bool { return e["ev"] == "salon_quitte" && e["req"] == "q" })
	f.contient(t, `<presence type="unavailable" to="go@conference.exemple.org/moi_"/>`)
	f.contient(t, `<retract node="urn:xmpp:bookmarks:1" notify="true"><item id="go@conference.exemple.org"/>`)
}

func TestChercherSalons(t *testing.T) {
	p, f, c := pontConnecte(t)
	p.servicesMUC = []string{"conference.exemple.org"}
	salonRejoint(p, "golang@conference.exemple.org")
	pages := 0
	f.repondre = func(s string) string {
		id := idDe(s)
		switch {
		case strings.Contains(s, nsDiscoItems):
			pages++
			if !strings.Contains(s, "<after>") {
				return `<iq type="result" id="` + id + `"><query xmlns="` + nsDiscoItems + `">` +
					`<item jid="Golang@conference.exemple.org" name="Golang (40)"/>` +
					`<item jid="gopher-fr@conference.exemple.org" name="Gophers francophones (12)"/>` +
					`<item jid="rust@conference.exemple.org" name="Rust (99)"/>` +
					`<set xmlns="` + nsRSM + `"><first>a</first><last>p1</last><count>4</count></set></query></iq>`
			}
			return `<iq type="result" id="` + id + `"><query xmlns="` + nsDiscoItems + `"><item jid="go-éducation@conference.exemple.org" name="Éducation Go"/><set xmlns="` + nsRSM + `"><first>p1</first><last>p2</last></set></query></iq>`
		case strings.Contains(s, nsDiscoInfo) && strings.Contains(s, "gopher-fr@"):
			return `<iq type="result" id="` + id + `"><query xmlns="` + nsDiscoInfo + `"><identity category="conference" type="text" name="Gophers FR"/><feature var="muc_passwordprotected"/><feature var="muc_membersonly"/>` +
				`<x xmlns="jabber:x:data" type="result"><field var="FORM_TYPE"><value>http://jabber.org/protocol/muc#roominfo</value></field><field var="muc#roominfo_description"><value>On parle Go en français</value></field><field var="muc#roominfo_occupants"><value>15</value></field></x></query></iq>`
		}
		return ""
	}
	p.chercherSalons(Cmd{Text: "GO", Limit: 2, Req: "c1"})
	r := c.attendre(t, "salons", ev("salons"))
	items := r["items"].([]any)
	if r["req"] != "c1" || r["server"] != "conference.exemple.org" || r["total"].(float64) != 3 || r["next"] != "2" || len(items) != 2 || r["partial"] != false {
		t.Fatalf("salons : %v", r)
	}
	a, b := items[0].(map[string]any), items[1].(map[string]any)
	if a["id"] != "golang@conference.exemple.org" || a["members"].(float64) != 40 || a["joined"] != true || a["kind"] != "muc" || a["parent"] != "muc:conference.exemple.org" {
		t.Fatalf("premier : %v", a)
	}
	if b["name"] != "Gophers FR" || b["members"].(float64) != 15 || b["topic"] != "On parle Go en français" || b["needs_key"] != true || b["invite_only"] != true || b["joined"] != false {
		t.Fatalf("second : %v", b)
	}
	// Next page: from the cache (no new listing), accents folded.
	c.vider()
	avant := pages
	p.chercherSalons(Cmd{Text: "go", Limit: 2, Cursor: "2"})
	r = c.attendre(t, "page 2", ev("salons"))
	if pages != avant || len(r["items"].([]any)) != 1 || r["next"] != "" {
		t.Fatalf("page 2 : %v (%d requêtes)", r, pages-avant)
	}
	c.vider()
	p.chercherSalons(Cmd{Text: "education"})
	r = c.attendre(t, "accents", ev("salons"))
	if len(r["items"].([]any)) != 1 {
		t.Fatalf("accents : %v", r)
	}
	p.serveursSalons("s")
	s := c.attendre(t, "serveurs", ev("serveurs_salons"))
	if it := s["items"].([]any); len(it) != 1 || it[0].(map[string]any)["default"] != true {
		t.Fatalf("serveurs : %v", s)
	}
}

func TestMAM(t *testing.T) {
	p, f, c := pontConnecte(t)
	p.mu.Lock()
	p.conv("ami@exemple.org")
	p.mu.Unlock()
	reQ := regexp.MustCompile(`queryid="([^"]+)"`)
	f.repondre = func(s string) string {
		if !strings.Contains(s, nsMAM) {
			return ""
		}
		q := reQ.FindStringSubmatch(s)[1]
		if !strings.Contains(s, `<field var="with"><value>ami@exemple.org</value></field>`) || !strings.Contains(s, "<before/>") {
			t.Errorf("requête MAM : %s", s)
		}
		for i, corps := range []string{"un", "deux"} {
			p.recu(messageXML(`<message to="moi@exemple.org/jasette-1"><result xmlns="urn:xmpp:mam:2" queryid="%s" id="A%d"><forwarded xmlns="urn:xmpp:forward:0"><delay xmlns="urn:xmpp:delay" stamp="2026-11-0%dT10:00:00Z"/><message xmlns="jabber:client" from="ami@exemple.org/tel" to="moi@exemple.org" type="chat" id="m%d"><body>%s</body></message></forwarded></result></message>`, q, i, i+1, i, corps))
		}
		// A result for another query is not mixed in.
		p.recu([]byte(`<message><result xmlns="urn:xmpp:mam:2" queryid="autre" id="Z"><forwarded xmlns="urn:xmpp:forward:0"><message xmlns="jabber:client" from="ami@exemple.org/tel" type="chat" id="zz"><body>non</body></message></forwarded></result></message>`))
		return `<iq type="result" id="` + idDe(s) + `"><fin xmlns="urn:xmpp:mam:2"><set xmlns="` + nsRSM + `"><first>A0</first><last>A1</last></set></fin></iq>`
	}
	p.messages(Cmd{Conv: "ami@exemple.org", Count: 2})
	r := c.attendre(t, "messages", ev("messages"))
	items := r["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["text"] != "un" || items[1].(map[string]any)["id"] != "m1" || r["more"] != true {
		t.Fatalf("page : %v", r)
	}
	if items[0].(map[string]any)["time"].(float64) != float64(time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC).UnixMilli()) {
		t.Fatalf("heure : %v", items[0])
	}
	// No unread, no live event for archived messages.
	if p.convs["ami@exemple.org"].Unread != 0 {
		t.Fatal("archive comptée non lue")
	}
	for _, e := range c.evs() {
		if e["ev"] == "message" {
			t.Fatalf("archive émise en direct : %v", e)
		}
	}
	// Older page: before the oldest archive id.
	c.vider()
	f.repondre = func(s string) string {
		if !strings.Contains(s, "<before>A0</before>") {
			t.Errorf("page plus ancienne : %s", s)
		}
		return `<iq type="result" id="` + idDe(s) + `"><fin xmlns="urn:xmpp:mam:2" complete="true"><set xmlns="` + nsRSM + `"/></fin></iq>`
	}
	p.messages(Cmd{Conv: "ami@exemple.org", Count: 2, Before: "m0"})
	r = c.attendre(t, "plus anciens", ev("messages"))
	if r["older"] != true || r["more"] != false {
		t.Fatalf("plus anciens : %v", r)
	}
}

func TestTeleversement(t *testing.T) {
	permettreHTTP = true
	defer func() { permettreHTTP = false }()
	p, f, c := pontConnecte(t)
	p.mu.Lock()
	p.conv("ami@exemple.org")
	p.serviceUpload, p.tailleMaxUpload = "upload.exemple.org", 1000
	p.mu.Unlock()
	var recu []byte
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPut:
			recu, _ = io.ReadAll(r.Body)
			auth = r.Header.Get("Authorization")
			if r.Header.Get("X-Pirate") != "" {
				t.Error("en-tête non permis transmis")
			}
			w.WriteHeader(http.StatusCreated)
		case http.MethodGet:
			_, _ = w.Write([]byte("contenu"))
		}
	}))
	defer srv.Close()
	f.repondre = func(s string) string {
		if !strings.Contains(s, nsUpload) || !strings.Contains(s, `filename="note.txt"`) || !strings.Contains(s, `size="7"`) {
			return ""
		}
		return `<iq type="result" id="` + idDe(s) + `"><slot xmlns="urn:xmpp:http:upload:0"><put url="` + srv.URL + `/put/note.txt"><header name="Authorization">Basic abc</header><header name="X-Pirate">1</header></put><get url="` + srv.URL + `/get/note.txt"/></slot></iq>`
	}
	chemin := filepath.Join(t.TempDir(), "note.txt")
	_ = os.WriteFile(chemin, []byte("contenu"), 0o600)
	p.sendMedia(Cmd{Conv: "ami@exemple.org", Path: chemin, TmpID: "f1", Mime: "text/plain"})
	c.attendre(t, "sent", func(e map[string]any) bool { return e["ev"] == "sent" && e["tmp_id"] == "f1" && e["ok"] == true })
	if string(recu) != "contenu" || auth != "Basic abc" {
		t.Fatalf("PUT : %q %q", recu, auth)
	}
	f.contient(t, `<body>`+srv.URL+`/get/note.txt</body>`, `<x xmlns="jabber:x:oob"><url>`+srv.URL+`/get/note.txt</url></x>`)
	m := c.attendre(t, "message", ev("message"))["item"].(map[string]any)
	if m["text"] != "" || len(m["attachments"].([]any)) != 1 {
		t.Fatalf("message : %v", m)
	}
	// Too big for the server.
	_ = os.WriteFile(chemin, make([]byte, 2000), 0o600)
	c.vider()
	p.sendMedia(Cmd{Conv: "ami@exemple.org", Path: chemin, TmpID: "f2"})
	c.attendre(t, "trop gros", func(e map[string]any) bool { return e["ev"] == "sent" && e["tmp_id"] == "f2" && e["ok"] == false })
	// Download.
	c.vider()
	u := srv.URL + "/get/autre.txt"
	p.download(Cmd{MediaID: u})
	e := c.attendre(t, "media", ev("media"))
	b, err := os.ReadFile(e["path"].(string))
	if err != nil || string(b) != "contenu" {
		t.Fatalf("téléchargement : %v %v", e, err)
	}
	permettreHTTP = false
	c.vider()
	p.download(Cmd{MediaID: "http://exemple.org/x"})
	c.attendre(t, "http refusé", func(e map[string]any) bool { return e["ev"] == "media" && e["error"] != nil })
}

func TestFavorisEtReconnexion(t *testing.T) {
	p, f, c := pontConnecte(t)
	f.repondre = func(s string) string {
		if strings.Contains(s, `<items node="urn:xmpp:bookmarks:1"/>`) {
			return `<iq type="result" id="` + idDe(s) + `"><pubsub xmlns="` + nsPubsub + `"><items node="urn:xmpp:bookmarks:1">` +
				`<item id="go@conference.exemple.org"><conference xmlns="urn:xmpp:bookmarks:1" name="Go" autojoin="true"><nick>jo</nick></conference></item>` +
				`<item id="froid@conference.exemple.org"><conference xmlns="urn:xmpp:bookmarks:1" name="Froid"/></item>` +
				`</items></pubsub></iq>`
		}
		return ""
	}
	f.surEnvoi = joinFaux(p, func(occ string) string {
		return `<presence from="` + occ + `"><x xmlns="` + nsMUCUser + `"><status code="110"/></x></presence>`
	})
	p.rejoindreFavoris(f)
	f.contient(t, `<presence to="go@conference.exemple.org/jo">`)
	for _, s := range f.tous() {
		if strings.Contains(s, "froid@") {
			t.Fatalf("salon sans autojoin rejoint : %s", s)
		}
	}
	c.attendre(t, "conversation", func(e map[string]any) bool {
		return e["ev"] == "conversation" && e["item"].(map[string]any)["id"] == "go@conference.exemple.org" && e["item"].(map[string]any)["read_only"] == false
	})
	// The state on disk keeps the joined room.
	b, err := os.ReadFile(etatPath())
	if err != nil || !strings.Contains(string(b), `"go@conference.exemple.org"`) {
		t.Fatalf("etat.json : %s %v", b, err)
	}
	// XEP-0048 fallback when PEP bookmarks fail.
	p2, f2, _ := pontConnecte(t)
	f2.repondre = func(s string) string {
		if strings.Contains(s, nsPrivate) && strings.Contains(s, `type="get"`) {
			return `<iq type="result" id="` + idDe(s) + `"><query xmlns="jabber:iq:private"><storage xmlns="storage:bookmarks"><conference jid="vieux@muc.exemple.org" autojoin="1" name="Vieux"><nick>jo</nick></conference></storage></query></iq>`
		}
		if strings.Contains(s, nsPrivate) {
			return `<iq type="result" id="` + idDe(s) + `"/>`
		}
		return ""
	}
	favs, err := p2.lireFavoris(f2)
	if err != nil || len(favs) != 1 || favs[0].room != "vieux@muc.exemple.org" || !favs[0].autojoin {
		t.Fatalf("XEP-0048 : %+v %v", favs, err)
	}
	if err := p2.ecrireFavori(f2, favori{room: "neuf@muc.exemple.org", pseudo: "jo"}, true); err != nil {
		t.Fatal(err)
	}
	f2.contient(t, `type="set"`, `<conference jid="vieux@muc.exemple.org"`, `<conference jid="neuf@muc.exemple.org" autojoin="true">`)
}

func TestRepondreIQ(t *testing.T) {
	p, _, _ := pontConnecte(t)
	rep := p.recu([]byte(`<iq type="get" id="p1" from="exemple.org"><ping xmlns="urn:xmpp:ping"/></iq>`))
	if !strings.Contains(rep, `type="result"`) || !strings.Contains(rep, `id="p1"`) {
		t.Fatalf("ping : %s", rep)
	}
	rep = p.recu([]byte(`<iq type="get" id="d1" from="ami@exemple.org/tel"><query xmlns="http://jabber.org/protocol/disco#info"/></iq>`))
	var d stDiscoInfo
	if xml.Unmarshal([]byte(rep), &d) != nil || !d.feature(nsReactions) {
		t.Fatalf("disco : %s", rep)
	}
	// Roster push from my account; refused from someone else.
	p.recu([]byte(`<iq type="set" id="r1"><query xmlns="jabber:iq:roster"><item jid="neuve@exemple.org" name="Neuve" subscription="both"/></query></iq>`))
	if p.roster["neuve@exemple.org"].Name != "Neuve" {
		t.Fatal("push du roster")
	}
	if rep := p.recu([]byte(`<iq type="set" id="r2" from="pirate@ailleurs.org"><query xmlns="jabber:iq:roster"><item jid="x@y" subscription="both"/></query></iq>`)); rep != "" || p.roster["x@y"].JID != "" {
		t.Fatal("push forgé accepté")
	}
}

func TestCommandesRefusees(t *testing.T) {
	p, _, c := pontConnecte(t)
	p.commande(Cmd{Cmd: "note_set", Text: "x"})
	c.attendre(t, "note_result", func(e map[string]any) bool { return e["ev"] == "note_result" && e["ok"] == false })
	p.commande(Cmd{Cmd: "create_group"})
	c.attendre(t, "create_group", func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == "create_group" })
	p.commande(Cmd{Cmd: "pair"})
	c.attendre(t, "pair", func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == "pair" })
	if nom, n := nomEtMembres("Salon (12)"); nom != "Salon" || n != 12 {
		t.Fatal("nomEtMembres")
	}
	if nom, n := nomEtMembres("Salon (beta)"); nom != "Salon (beta)" || n != -1 {
		t.Fatal("nomEtMembres sans nombre")
	}
}
