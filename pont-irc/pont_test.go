package main

// Offline tests: the bridge against the in-process IRC server
// (faux_serveur_test.go), and the text helpers.

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

// capture: the events the bridge emits, in order.
type capture struct {
	mu  sync.Mutex
	evs []map[string]any
	vu  int
}

func nouvelleCapture(t *testing.T) *capture {
	c := &capture{}
	emitHook = func(f map[string]any) {
		// Through JSON, like the UI sees them.
		b, _ := json.Marshal(f)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		c.mu.Lock()
		c.evs = append(c.evs, m)
		c.mu.Unlock()
	}
	t.Cleanup(func() { emitHook = nil })
	return c
}

// attendre: the next event (after those already consumed) that matches.
func (c *capture) attendre(t *testing.T, quoi string, ok func(map[string]any) bool) map[string]any {
	t.Helper()
	limite := time.Now().Add(8 * time.Second)
	for time.Now().Before(limite) {
		c.mu.Lock()
		for i := c.vu; i < len(c.evs); i++ {
			if ok(c.evs[i]) {
				c.vu = i + 1
				e := c.evs[i]
				c.mu.Unlock()
				return e
			}
		}
		c.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	b, _ := json.Marshal(c.evs[c.vu:])
	t.Fatalf("événement %s jamais reçu ; reçus : %s", quoi, b)
	return nil
}

func ev(nom string) func(map[string]any) bool {
	return func(m map[string]any) bool { return m["ev"] == nom }
}

func etat(s string) func(map[string]any) bool {
	return func(m map[string]any) bool { return m["ev"] == "state" && m["state"] == s }
}

func preparer(t *testing.T) (*Pont, *capture, *fauxServeur) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	log = zerolog.New(os.Stderr).Level(zerolog.WarnLevel)
	c := nouvelleCapture(t)
	s := nouveauFauxServeur(t)
	ctx, annule := context.WithCancel(context.Background())
	p := newPont(ctx)
	t.Cleanup(func() { p.shutdown(); annule() })
	return p, c, s
}

func faux(b bool) *bool { return &b }

func loginTest(p *Pont, s *fauxServeur, nick, mdp string) {
	p.dispatch(Cmd{Cmd: "login", Reseau: &reseauConf{
		ID: "test", Nom: "Réseau test", Hote: "127.0.0.1", Port: s.port(), TLS: faux(false),
		Nick: nick, AltNick: "jo2", SASLUser: "jo", SASLPass: mdp,
	}})
}

func TestLoginSalonMessages(t *testing.T) {
	p, c, s := preparer(t)
	loginTest(p, s, "jo", "bon")
	c.attendre(t, "paired", ev("paired"))
	c.attendre(t, "account", ev("account"))
	c.attendre(t, "ready", etat("ready"))
	s.attendreRecu(t, "AUTHENTICATE PLAIN")
	if _, err := os.Stat(cheminReseaux()); err != nil {
		t.Fatal("reseaux.json absent après la connexion")
	}

	// Join a channel.
	p.dispatch(Cmd{Cmd: "rejoindre_salon", Name: "go-nuts", Server: "test", Req: "r1"})
	conv := c.attendre(t, "conversation", func(m map[string]any) bool { return m["ev"] == "conversation" && m["open"] == true })
	item := conv["item"].(map[string]any)
	if item["id"] != "test/#go-nuts" || item["large"] != true || item["kind"] != "irc_channel" || item["parent"] != "n:test" || item["parent_name"] != "Réseau test" {
		t.Fatalf("conversation de salon : %v", item)
	}
	rj := c.attendre(t, "salon_rejoint", ev("salon_rejoint"))
	if rj["req"] != "r1" || rj["conv"] != "test/#go-nuts" {
		t.Fatalf("salon_rejoint : %v", rj)
	}
	time.Sleep(100 * time.Millisecond)
	p.mu.Lock()
	cv := p.convs["test/#go-nuts"]
	sujet, nMembres := cv.Sujet, len(cv.membres)
	p.mu.Unlock()
	if sujet != "Le sujet de #go-nuts" || nMembres != 3 {
		t.Fatalf("sujet %q, membres %d", sujet, nMembres)
	}

	// A message that names me: a mention.
	fc := s.dernierClient()
	fc.ecrire("@msgid=x1;time=2026-11-29T12:00:00.000Z :emma!e@h PRIVMSG #go-nuts :jo: tu as vu \x0304ça\x03 ?")
	msg := c.attendre(t, "message", ev("message"))["item"].(map[string]any)
	if msg["id"] != "x1" || msg["mentions_me"] != true || msg["sender_id"] != "emma" || msg["text"] != "jo: tu as vu ça ?" {
		t.Fatalf("message reçu : %v", msg)
	}
	if msg["time"].(float64) != float64(time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC).UnixMilli()) {
		t.Fatalf("server-time ignoré : %v", msg["time"])
	}
	cvEv := c.attendre(t, "conversation", ev("conversation"))["item"].(map[string]any)
	if cvEv["mentions"].(float64) != 1 || cvEv["unread"] != true {
		t.Fatalf("mentions : %v", cvEv)
	}
	// A message that does not name me (« joseph » is not « jo »).
	fc.ecrire("@msgid=x2 :bob!b@h PRIVMSG #go-nuts :salut joseph")
	if m := c.attendre(t, "message", ev("message"))["item"].(map[string]any); m["mentions_me"] == true {
		t.Fatalf("fausse mention : %v", m)
	}

	// Sending: echo-message brings the tmp_id back.
	p.dispatch(Cmd{Cmd: "send", Conv: "test/#go-nuts", Text: "bonjour à tous", TmpID: "t1", ReplyTo: "x1"})
	sent := c.attendre(t, "sent", ev("sent"))
	if sent["ok"] != true || sent["tmp_id"] != "t1" {
		t.Fatalf("sent : %v", sent)
	}
	mien := c.attendre(t, "mon message", func(m map[string]any) bool {
		it, _ := m["item"].(map[string]any)
		return m["ev"] == "message" && it["from_me"] == true
	})["item"].(map[string]any)
	if mien["tmp_id"] != "t1" || mien["text"] != "bonjour à tous" {
		t.Fatalf("écho : %v", mien)
	}
	s.attendreRecu(t, "@+draft/reply=x1 PRIVMSG #go-nuts :bonjour à tous")

	// Reaction: a TAGMSG, echoed back.
	p.dispatch(Cmd{Cmd: "react", Conv: "test/#go-nuts", ID: "x1", Emoji: "👍"})
	s.attendreRecu(t, "@+draft/r")
	re := c.attendre(t, "réaction", func(m map[string]any) bool {
		it, _ := m["item"].(map[string]any)
		return m["ev"] == "message" && it["id"] == "x1" && it["reactions"] != nil
	})["item"].(map[string]any)
	r0 := re["reactions"].([]any)[0].(map[string]any)
	if r0["emoji"] != "👍" || r0["from_me"] != true {
		t.Fatalf("réaction : %v", re)
	}

	// Removing my message: REDACT.
	p.dispatch(Cmd{Cmd: "retirer", Conv: "test/#go-nuts", ID: mien["id"].(string)})
	s.attendreRecu(t, "REDACT #go-nuts "+mien["id"].(string))
	ret := c.attendre(t, "retiré", func(m map[string]any) bool {
		it, _ := m["item"].(map[string]any)
		return m["ev"] == "message" && it["system"] == "deleted"
	})["item"].(map[string]any)
	if ret["id"] != mien["id"] {
		t.Fatalf("retrait : %v", ret)
	}

	// History: the local page, then CHATHISTORY for older ones.
	p.dispatch(Cmd{Cmd: "messages", Conv: "test/#go-nuts", Count: 10})
	page := c.attendre(t, "messages", ev("messages"))
	items := page["items"].([]any)
	if len(items) < 5 {
		t.Fatalf("page : %d messages", len(items))
	}
	s.attendreRecu(t, "CHATHISTORY BEFORE #go-nuts")
	if items[0].(map[string]any)["id"] != "vieux1" {
		t.Fatalf("chathistory non fusionné : %v", items[0])
	}

	// Read: local (no read-marker capability here).
	fc.ecrire("@msgid=x3 :bob!b@h PRIVMSG #go-nuts :encore un")
	c.attendre(t, "non lu", func(m map[string]any) bool {
		it, _ := m["item"].(map[string]any)
		return m["ev"] == "conversation" && it["unread"] == true
	})
	p.dispatch(Cmd{Cmd: "read", Conv: "test/#go-nuts"})
	lu := c.attendre(t, "lu", ev("conversation"))["item"].(map[string]any)
	if lu["unread"] != false {
		t.Fatalf("lu : %v", lu)
	}

	// The list: the channel, large.
	p.dispatch(Cmd{Cmd: "conversations"})
	l := c.attendre(t, "conversations", ev("conversations"))["items"].([]any)
	if len(l) != 1 || l[0].(map[string]any)["id"] != "test/#go-nuts" {
		t.Fatalf("liste : %v", l)
	}

	// A private message arrives: a private conversation in the inbox.
	fc.ecrire(":emma!e@h PRIVMSG jo :coucou en privé")
	pm := c.attendre(t, "privé", ev("message"))["item"].(map[string]any)
	if pm["conv"] != "test/emma" || pm["mentions_me"] == true {
		t.Fatalf("message privé : %v", pm)
	}

	// Leave.
	p.dispatch(Cmd{Cmd: "quitter_salon", Conv: "test/#go-nuts", Req: "r9"})
	c.attendre(t, "deleted", func(m map[string]any) bool { return m["ev"] == "deleted" && m["conv"] == "test/#go-nuts" })
	c.attendre(t, "salon_quitte", ev("salon_quitte"))
	s.attendreRecu(t, "PART #go-nuts")
	confs, _ := chargerReseaux()
	if len(confs) != 1 || len(confs[0].Salons) != 0 {
		t.Fatalf("salons gardés après le départ : %+v", confs)
	}
	// The password stays on disk, never in "reseaux".
	p.dispatch(Cmd{Cmd: "reseaux"})
	rs := c.attendre(t, "reseaux", ev("reseaux"))
	b, _ := json.Marshal(rs)
	if strings.Contains(string(b), "bon") && strings.Contains(string(b), "password") {
		t.Fatalf("mot de passe dans reseaux : %s", b)
	}
}

func TestErreursRejoindre(t *testing.T) {
	p, c, s := preparer(t)
	loginTest(p, s, "jo", "bon")
	c.attendre(t, "ready", etat("ready"))
	cas := map[string]string{
		"#banni": "banni", "#invite": "sur_invitation", "#inscrit": "inscription_requise",
		"#absent": "introuvable", "#plein": "complet", "#cle": "cle_requise",
	}
	for nom, code := range cas {
		p.dispatch(Cmd{Cmd: "rejoindre_salon", ID: "test/" + nom, Req: nom})
		e := c.attendre(t, "erreur "+nom, func(m map[string]any) bool { return m["ev"] == "error" && m["req"] == nom })
		if e["code"] != code || e["where"] != "rejoindre_salon" || e["id"] != "test/"+nom {
			t.Errorf("%s : %v", nom, e)
		}
	}
	// With the right key.
	p.dispatch(Cmd{Cmd: "rejoindre_salon", Name: "#cle", Server: "test", Password: "secret", Req: "k"})
	if e := c.attendre(t, "#cle", func(m map[string]any) bool { return m["req"] == "k" }); e["ev"] != "salon_rejoint" {
		t.Fatalf("clé : %v", e)
	}
	confs, _ := chargerReseaux()
	if len(confs[0].Salons) != 1 || confs[0].Salons[0].Cle != "secret" {
		t.Fatalf("clé non gardée : %+v", confs[0].Salons)
	}
	// A forward (470): the joined channel is the new one.
	p.dispatch(Cmd{Cmd: "rejoindre_salon", Name: "#ancien", Server: "test", Req: "f"})
	e := c.attendre(t, "#ancien", func(m map[string]any) bool { return m["req"] == "f" })
	if e["ev"] != "salon_rejoint" || e["conv"] != "test/#nouveau" {
		t.Fatalf("redirection : %v", e)
	}
	// A network that does not exist.
	p.dispatch(Cmd{Cmd: "chercher_salons", Server: "inconnu", Req: "z"})
	if e := c.attendre(t, "z", func(m map[string]any) bool { return m["req"] == "z" }); e["code"] != "non_connecte" {
		t.Fatalf("réseau inconnu : %v", e)
	}
}

func TestAnnuaire(t *testing.T) {
	p, c, s := preparer(t)
	loginTest(p, s, "jo", "bon")
	c.attendre(t, "ready", etat("ready"))
	p.dispatch(Cmd{Cmd: "rejoindre_salon", Name: "#rust", Server: "test", Req: "j"})
	c.attendre(t, "j", ev("salon_rejoint"))

	// Empty query: the full list, ">2" since the server has ELIST U.
	p.dispatch(Cmd{Cmd: "chercher_salons", Req: "a", Limit: 2})
	r := c.attendre(t, "salons", ev("salons"))
	s.attendreRecu(t, "LIST >2")
	items := r["items"].([]any)
	if len(items) != 2 || r["next"] != "2" || r["total"].(float64) != 3 || r["req"] != "a" {
		t.Fatalf("page 1 : %v", r)
	}
	premier := items[0].(map[string]any)
	if premier["name"] != "#go-nuts" || premier["members"].(float64) != 1234 || premier["topic"] != "Le langage Go" {
		t.Fatalf("tri ou sujet : %v", premier)
	}
	if items[1].(map[string]any)["joined"] != true {
		t.Fatalf("#rust devrait être marqué rejoint : %v", items[1])
	}
	p.dispatch(Cmd{Cmd: "chercher_salons", Cursor: "2", Limit: 2})
	r = c.attendre(t, "page 2", ev("salons"))
	if len(r["items"].([]any)) != 1 || r["next"] != "" {
		t.Fatalf("page 2 : %v", r)
	}
	// A query: the cached list answers (no new LIST), accents ignored.
	p.dispatch(Cmd{Cmd: "chercher_salons", Text: "FRANÇAIS"})
	r = c.attendre(t, "requête", ev("salons"))
	if l := r["items"].([]any); len(l) != 1 || l[0].(map[string]any)["id"] != "test/#golang-fr" {
		t.Fatalf("filtre : %v", r)
	}
	s.mu.Lock()
	n := s.listes
	s.mu.Unlock()
	if n != 1 {
		t.Fatalf("%d LIST envoyés, 1 attendu (cache)", n)
	}
	p.dispatch(Cmd{Cmd: "serveurs_salons", Req: "s"})
	sv := c.attendre(t, "serveurs", ev("serveurs_salons"))
	if it := sv["items"].([]any); len(it) != 1 || it[0].(map[string]any)["id"] != "test" || it[0].(map[string]any)["default"] != true {
		t.Fatalf("serveurs_salons : %v", sv)
	}
}

func TestAnnuaireMasque(t *testing.T) {
	p, c, s := preparer(t)
	loginTest(p, s, "jo", "bon")
	c.attendre(t, "ready", etat("ready"))
	// No full list in cache: ELIST M lets the server filter.
	p.dispatch(Cmd{Cmd: "chercher_salons", Text: "#rust"})
	r := c.attendre(t, "salons", ev("salons"))
	s.attendreRecu(t, "LIST *rust*")
	if l := r["items"].([]any); len(l) != 1 {
		t.Fatalf("masque : %v", r)
	}
}

func TestSASLRefuse(t *testing.T) {
	p, c, s := preparer(t)
	loginTest(p, s, "jo", "mauvais")
	e := c.attendre(t, "erreur", ev("error"))
	if e["where"] != "login" || !strings.Contains(e["text"].(string), "SASL") {
		t.Fatalf("erreur : %v", e)
	}
	c.attendre(t, "unpaired", etat("unpaired"))
	if _, err := os.Stat(cheminReseaux()); err == nil {
		t.Fatal("réseau refusé gardé sur disque")
	}
}

func TestPseudoDeSecoursEtRejoindreAuDemarrage(t *testing.T) {
	p, c, s := preparer(t)
	loginTest(p, s, "pris", "bon")
	c.attendre(t, "ready", etat("ready"))
	time.Sleep(100 * time.Millisecond)
	p.mu.Lock()
	nick := p.reseaux["test"].nick
	p.mu.Unlock()
	if nick != "jo2" {
		t.Fatalf("pseudo de secours : %q", nick)
	}
	p.dispatch(Cmd{Cmd: "rejoindre_salon", Name: "#go-nuts", Server: "test"})
	c.attendre(t, "rejoint", ev("salon_rejoint"))
	fc := s.dernierClient()
	fc.ecrire("@msgid=h1 :emma!e@h PRIVMSG #go-nuts :gardé dans le journal")
	c.attendre(t, "message", ev("message"))
	p.shutdown()
	time.Sleep(200 * time.Millisecond)

	// A new bridge: the network reconnects by itself and rejoins.
	p2 := newPont(context.Background())
	p2.start()
	c.attendre(t, "connecting", etat("connecting"))
	c.attendre(t, "ready", etat("ready"))
	defer p2.shutdown()
	limite := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		n := 0
		for _, l := range s.recus {
			if l == "JOIN #go-nuts" {
				n++
			}
		}
		s.mu.Unlock()
		if n >= 2 {
			break
		}
		if time.Now().After(limite) {
			t.Fatal("salon pas rejoint au démarrage")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// The local log survived.
	p2.dispatch(Cmd{Cmd: "messages", Conv: "test/#go-nuts", Count: 5})
	page := c.attendre(t, "messages", ev("messages"))
	trouve := false
	for _, it := range page["items"].([]any) {
		if it.(map[string]any)["id"] == "h1" {
			trouve = true
		}
	}
	if !trouve {
		t.Fatalf("journal perdu : %v", page)
	}
}

// ---- Text helpers ----

func TestPlierCasse(t *testing.T) {
	if plierCasse("rfc1459", "Jo[Bot]~") != "jo{bot}^" {
		t.Fatal(plierCasse("rfc1459", "Jo[Bot]~"))
	}
	if plierCasse("ascii", "Jo[Bot]") != "jo[bot]" {
		t.Fatal("ascii")
	}
	if plierCasse("strict-rfc1459", "a~") != "a~" {
		t.Fatal("strict")
	}
}

func TestMentionne(t *testing.T) {
	oui := []string{"jo: salut", "salut @Jo", "hé jo, ça va", "JO!", "jo"}
	non := []string{"joseph", "bonjour", "jo_bot est là", "majo"}
	for _, s := range oui {
		if !mentionne("rfc1459", s, "jo") {
			t.Errorf("%q devrait mentionner jo", s)
		}
	}
	for _, s := range non {
		if mentionne("rfc1459", s, "jo") {
			t.Errorf("%q ne devrait pas mentionner jo", s)
		}
	}
}

func TestDecouper(t *testing.T) {
	l := decouper("un\n\ndeux trois quatre cinq six sept huit neuf dix", 20)
	if l[0] != "un" || len(l) != 4 {
		t.Fatalf("%q", l)
	}
	for _, x := range l {
		if len(x) > 20 {
			t.Fatalf("ligne trop longue : %q", x)
		}
	}
	// Never split a character.
	for _, x := range decouper(strings.Repeat("é", 30), 21) {
		if !utf8Valide(x) {
			t.Fatalf("caractère coupé : %q", x)
		}
	}
}

func utf8Valide(s string) bool { return strings.ToValidUTF8(s, "�") == s }

func TestSujetListe(t *testing.T) {
	if s := sujetListe("[+nt] \x02Gras\x02 et \x0304rouge"); s != "Gras et rouge" {
		t.Fatalf("%q", s)
	}
}

func TestNormaliserPreset(t *testing.T) {
	c := reseauConf{Preset: "libera", Nick: "jo"}
	if err := c.normaliser(); err != nil {
		t.Fatal(err)
	}
	if c.ID != "libera" || c.Hote != "irc.libera.chat" || c.Port != 6697 || !c.avecTLS() || c.Nom != "Libera.Chat" {
		t.Fatalf("%+v", c)
	}
	c = reseauConf{Preset: "oftc", Nick: "jo", SASLPass: "x"}
	if err := c.normaliser(); err != nil || c.SASLUser != "jo" || c.Hote != "irc.oftc.net" {
		t.Fatalf("oftc : %+v %v", c, err)
	}
	for _, mauvais := range []reseauConf{
		{Hote: "irc.example.org", Nick: "1jo"},
		{Hote: "irc example", Nick: "jo"},
		{Preset: "inconnu", Nick: "jo"},
		{Hote: "irc.example.org", Nick: "jo", Port: 70000},
	} {
		if err := mauvais.normaliser(); err == nil {
			t.Errorf("accepté : %+v", mauvais)
		}
	}
	c = reseauConf{Hote: "irc.example.org", Nick: "jo", TLS: faux(false)}
	if err := c.normaliser(); err != nil || c.ID != "example" || c.Port != 6667 {
		t.Fatalf("défauts : %+v %v", c, err)
	}
}

func TestCommandesRefusees(t *testing.T) {
	p, c, _ := preparer(t)
	p.dispatch(Cmd{Cmd: "edit", Conv: "x/y", ID: "1", Text: "a"})
	if e := c.attendre(t, "edit", ev("error")); e["where"] != "edit" {
		t.Fatal(e)
	}
	p.dispatch(Cmd{Cmd: "note_set", Text: "x"})
	if e := c.attendre(t, "note", ev("note_result")); e["ok"] != false {
		t.Fatal(e)
	}
	p.dispatch(Cmd{Cmd: "download", MediaID: "m"})
	if e := c.attendre(t, "media", ev("media")); e["error"] == nil {
		t.Fatal(e)
	}
}

func TestCitationReponse(t *testing.T) {
	q := Message{Sender: "alice", Text: "↪ bob : avant\nla  réponse"}
	m := Message{Text: "merci"}
	citer(&m, ligneCitation(citationDe(q)))
	if m.Text != "↪ alice : la réponse\nmerci" || corps(m) != "merci" {
		t.Fatalf("citer : %q", m.Text)
	}
	if l := ligneCitation(citationDe(Message{FromMe: true, Text: strings.Repeat("x", 90)})); l != "Vous : "+strings.Repeat("x", 80)+"…" {
		t.Fatalf("longue : %q", l)
	}
	if ligneCitation("bob", " ") != "" {
		t.Fatal("rien à citer")
	}
}
