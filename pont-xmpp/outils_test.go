package main

// Test helpers: captured events, a fake link (no network) and an
// in-process XMPP server (mellium's own server side, over net.Pipe).

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"mellium.im/sasl"
	"mellium.im/xmlstream"
	"mellium.im/xmpp"
	"mellium.im/xmpp/jid"
)

// ---- Captured events ----

type capture struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

type ecrivain struct{ c *capture }

func (e ecrivain) Write(b []byte) (int, error) {
	e.c.mu.Lock()
	defer e.c.mu.Unlock()
	return e.c.buf.Write(b)
}

func capturer(t *testing.T) *capture {
	t.Helper()
	c := &capture{}
	outMu.Lock()
	out = json.NewEncoder(ecrivain{c})
	outMu.Unlock()
	return c
}

func (c *capture) evs() []map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	var l []map[string]any
	for _, ligne := range strings.Split(c.buf.String(), "\n") {
		if ligne == "" {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(ligne), &m) == nil {
			l = append(l, m)
		}
	}
	return l
}

// attendre: the first event satisfying f (waits up to 5 s).
func (c *capture) attendre(t *testing.T, quoi string, f func(map[string]any) bool) map[string]any {
	t.Helper()
	fin := time.Now().Add(5 * time.Second)
	for time.Now().Before(fin) {
		for _, e := range c.evs() {
			if f(e) {
				return e
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("événement attendu absent : %s\n%s", quoi, c.buf.String())
	return nil
}

func ev(nom string) func(map[string]any) bool {
	return func(e map[string]any) bool { return e["ev"] == nom }
}

func (c *capture) vider() {
	c.mu.Lock()
	c.buf.Reset()
	c.mu.Unlock()
}

// ---- Fake link ----

type fausseLiaison struct {
	mu       sync.Mutex
	envoyes  []string
	surEnvoi func(stanza string)
	repondre func(stanza string) string // the response IQ, "" = service-unavailable
}

var reID = regexp.MustCompile(`id="([^"]*)"`)

func (f *fausseLiaison) envoyer(ctx context.Context, s string) error {
	f.mu.Lock()
	f.envoyes = append(f.envoyes, s)
	h := f.surEnvoi
	f.mu.Unlock()
	if h != nil {
		h(s)
	}
	return nil
}

func (f *fausseLiaison) iq(ctx context.Context, s string) ([]byte, error) {
	f.mu.Lock()
	f.envoyes = append(f.envoyes, s)
	r := f.repondre
	f.mu.Unlock()
	rep := ""
	if r != nil {
		rep = r(s)
	}
	if rep == "" {
		id := reID.FindStringSubmatch(s)[1]
		rep = `<iq type="error" id="` + id + `"><error type="cancel"><service-unavailable xmlns="` + nsStanzas + `"/></error></iq>`
	}
	return []byte(rep), nil
}

func (f *fausseLiaison) fermer() {}

func (f *fausseLiaison) tous() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.envoyes...)
}

func (f *fausseLiaison) contient(t *testing.T, morceaux ...string) string {
	t.Helper()
	for _, s := range f.tous() {
		ok := true
		for _, m := range morceaux {
			if !strings.Contains(s, m) {
				ok = false
				break
			}
		}
		if ok {
			return s
		}
	}
	t.Fatalf("aucune stanza envoyée avec %q :\n%s", morceaux, strings.Join(f.tous(), "\n"))
	return ""
}

func idDe(s string) string { return reID.FindStringSubmatch(s)[1] }

// pontConnecte: a bridge "connected" as moi@exemple.org through a fake link.
func pontConnecte(t *testing.T) (*Pont, *fausseLiaison, *capture) {
	t.Helper()
	t.Setenv("JASETTE_DATA", t.TempDir())
	t.Setenv("JASETTE_MEDIA", t.TempDir())
	c := capturer(t)
	ctx, annule := context.WithCancel(context.Background())
	t.Cleanup(annule)
	p := newPont(ctx)
	p.pause = 0
	f := &fausseLiaison{}
	p.li, p.pret, p.moi = f, true, "moi@exemple.org"
	p.sf = &sessionFile{JID: "moi@exemple.org", Password: "x", Resource: "jasette-1"}
	return p, f, c
}

// salonRejoint: a room already joined as "moi".
func salonRejoint(p *Pont, room string) {
	p.mu.Lock()
	c := p.conv(room)
	c.MUC, c.Rejoint, c.present, c.Pseudo = true, true, true, "moi"
	p.mu.Unlock()
}

// ---- In-process server ----

// serveurTest: mellium's server side, PLAIN only (the pipe counts as
// encrypted), with a roster of one contact.
func serveurTest(t *testing.T, conn net.Conn, motDePasse string) {
	perm := func(n *sasl.Negotiator) bool {
		u, pw, _ := n.Credentials()
		return string(u) == "jo" && string(pw) == motDePasse
	}
	s, err := xmpp.ReceiveSession(context.Background(), conn, xmpp.Secure, xmpp.NewNegotiator(func(*xmpp.Session, *xmpp.StreamConfig) xmpp.StreamConfig {
		return xmpp.StreamConfig{Features: []xmpp.StreamFeature{xmpp.SASLServer(perm, sasl.Plain), xmpp.BindResource()}}
	}))
	if err != nil {
		conn.Close()
		return
	}
	_ = s.Serve(xmpp.HandlerFunc(func(tr xmlstream.TokenReadEncoder, start *xml.StartElement) error {
		raw, err := serialiserElement(tr, *start)
		if err != nil {
			return err
		}
		if start.Name.Local != "iq" {
			return nil
		}
		var iq stIQ
		_ = xml.Unmarshal(raw, &iq)
		if strings.Contains(string(iq.Inner), nsRoster) {
			rep := `<iq type="result" id="` + esc(iq.ID) + `"><query xmlns="` + nsRoster + `"><item jid="Ami@Exemple.org" name="Ami" subscription="both"/></query></iq>`
			_, err := xmlstream.Copy(tr, lire(rep))
			return err
		}
		if strings.Contains(string(iq.Inner), nsCarbons) {
			_, err := xmlstream.Copy(tr, lire(`<iq type="result" id="`+esc(iq.ID)+`"/>`))
			return err
		}
		return nil // mellium answers service-unavailable
	}))
}

// connecteurTest: the bridge's connecter, towards serveurTest.
func connecteurTest(t *testing.T, motDePasse string) func(ctx context.Context, sf *sessionFile, plus bool) (liaison, func(func([]byte) string) error, error) {
	return func(ctx context.Context, sf *sessionFile, plus bool) (liaison, func(func([]byte) string) error, error) {
		cli, srv := net.Pipe()
		go serveurTest(t, srv, motDePasse)
		j, err := jid.Parse(sf.JID)
		if err != nil {
			return nil, nil, err
		}
		j, _ = j.WithResource(sf.Resource)
		nctx, annule := context.WithTimeout(ctx, 5*time.Second)
		defer annule()
		s, err := negocier(nctx, cli, j, sf.Password, nil, xmpp.Secure, plus)
		if err != nil {
			cli.Close()
			return nil, nil, err
		}
		return liaisonMellium{s}, func(recu func([]byte) string) error { return servir(s, recu) }, nil
	}
}

func messageXML(format string, args ...any) []byte { return []byte(fmt.Sprintf(format, args...)) }

func TestCitationReponse(t *testing.T) {
	// The fallback range: the quote leaves the text.
	m, err := decodeMessage([]byte(`<message><reply xmlns="urn:xmpp:reply:0" id="x"/><fallback xmlns="urn:xmpp:fallback:0" for="urn:xmpp:reply:0"><body start="0" end="9"/></fallback></message>`))
	if err != nil {
		t.Fatal(err)
	}
	if cite, texte := m.replique("> a\n> bc\nsalut"); cite != "a bc" || texte != "salut" {
		t.Fatalf("plage : %q %q", cite, texte)
	}
	// A XEP-0461 reply without a range: its leading "> " lines.
	m = &stMessage{Reply: &stReply{ID: "x"}}
	if cite, texte := m.replique("> bonjour\n>toi\n\nsalut"); cite != "bonjour toi" || texte != "salut" {
		t.Fatalf("sans plage : %q %q", cite, texte)
	}
	// Not a reply: the text as is.
	if cite, texte := (&stMessage{}).replique("> citation libre\nok"); cite != "" || texte != "> citation libre\nok" {
		t.Fatalf("pas une réponse : %q %q", cite, texte)
	}
	if l := ligneCitation("Vous", "↪ Bob : avant\nun  deux"); l != "Vous : un deux" {
		t.Fatalf("ligne : %q", l)
	}
	if l := ligneCitation("", strings.Repeat("é", 90)); l != "« "+strings.Repeat("é", 80)+"… »" {
		t.Fatalf("ligne longue : %q", l)
	}
	msg := Message{Text: "réponse"}
	citer(&msg, ligneCitation(citationDe(Message{FromMe: true, Attachments: []Attachment{{Mime: "image/png"}}})))
	if msg.Text != "↪ Vous : 📷 Photo\nréponse" || corps(msg) != "réponse" {
		t.Fatalf("citer : %q", msg.Text)
	}
}
