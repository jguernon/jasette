package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func cleEssai(t *testing.T) (*ecdsa.PrivateKey, []byte) {
	t.Helper()
	cle, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(cle)
	if err != nil {
		t.Fatal(err)
	}
	return cle, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

// The decision: Android's exclusions, nothing else.
func TestRaisonSansPush(t *testing.T) {
	maintenant := time.UnixMilli(1_800_000_000_000)
	recent := maintenant.Add(-time.Minute).UnixMilli()
	m := &Marques{
		Privees:  []string{"m:prive"},
		Spam:     map[string]int64{"w:spam": 1},
		Sourdine: map[string]int64{"t:muet": 0, "t:muet-fini": maintenant.Add(-time.Hour).UnixMilli(), "t:muet-plus-tard": maintenant.Add(time.Hour).UnixMilli()},
		Poubelle: map[string]int64{"s:poubelle": maintenant.UnixMilli(), "s:videe": -(maintenant.Add(-time.Hour).UnixMilli())},
		Archives: []string{"i:archivee"},
	}
	cas := []struct {
		conv   string
		msg    msgPush
		info   infoConv
		raison string
	}{
		{"m:ami", msgPush{Time: recent}, infoConv{}, ""},
		{"m:ami", msgPush{Time: 0}, infoConv{}, ""},
		{"m:ami", msgPush{Time: recent, FromMe: true}, infoConv{}, "de moi"},
		{"m:ami", msgPush{Time: maintenant.Add(-time.Hour).UnixMilli()}, infoConv{}, "ancien"},
		{"m:prive", msgPush{Time: recent}, infoConv{}, "privée"},
		{"w:spam", msgPush{Time: recent}, infoConv{}, "spam"},
		{"t:muet", msgPush{Time: recent}, infoConv{}, "sourdine"},
		{"t:muet-plus-tard", msgPush{Time: recent}, infoConv{}, "sourdine"},
		{"t:muet-fini", msgPush{Time: recent}, infoConv{}, ""},
		// Trashed after this message: silent; emptied before it: it comes back and notifies.
		{"s:poubelle", msgPush{Time: recent}, infoConv{}, "poubelle"},
		{"s:videe", msgPush{Time: recent}, infoConv{}, ""},
		// Archives notify, as on Android (the message brings them back).
		{"i:archivee", msgPush{Time: recent}, infoConv{}, ""},
		{"d:salon", msgPush{Time: recent}, infoConv{Large: true}, "large"},
		{"w:groupe", msgPush{Time: recent}, infoConv{Group: true}, ""},
	}
	for _, c := range cas {
		if r := raisonSansPush(m, c.conv, c.msg, c.info, maintenant); r != c.raison {
			t.Errorf("%s : %q, attendu %q", c.conv, r, c.raison)
		}
	}
}

func TestTextesPush(t *testing.T) {
	titre, corps := textesPush("whatsapp", msgPush{Text: "Salut !", Sender: "Marie"}, infoConv{Nom: "Famille", Group: true}, "fr")
	if titre != "Famille" || corps != "Marie : Salut !" {
		t.Fatalf("groupe : %q / %q", titre, corps)
	}
	titre, corps = textesPush("whatsapp", msgPush{Text: "Hi", Sender: "Marie"}, infoConv{Nom: "Family", Group: true}, "en")
	if corps != "Marie: Hi" || titre != "Family" {
		t.Fatalf("en : %q / %q", titre, corps)
	}
	// Unknown conversation: the sender, else the service.
	if titre, _ = textesPush("signal", msgPush{Text: "x", Sender: "Paul"}, infoConv{}, "fr"); titre != "Paul" {
		t.Fatalf("expéditeur : %q", titre)
	}
	if titre, _ = textesPush("signal", msgPush{Text: "x"}, infoConv{}, "fr"); titre != "Signal" {
		t.Fatalf("service : %q", titre)
	}
	// A reply: its quote line is left out.
	if _, corps = textesPush("signal", msgPush{Text: "↪ Vous : on se voit ?\nOui !"}, infoConv{Nom: "Paul"}, "fr"); corps != "Oui !" {
		t.Fatalf("citation : %q", corps)
	}
	// Long texts are cut.
	if _, corps = textesPush("signal", msgPush{Text: strings.Repeat("é", 1000)}, infoConv{Nom: "Paul"}, "fr"); len([]rune(corps)) != apnsCorpsMax {
		t.Fatalf("coupé : %d", len([]rune(corps)))
	}
	type pj = struct {
		Name string `json:"name"`
		Mime string `json:"mime"`
	}
	for _, c := range []struct {
		m      msgPush
		langue string
		attend string
	}{
		{msgPush{Attachments: []pj{{Mime: "image/jpeg"}}}, "fr", "📷 Photo"},
		{msgPush{Attachments: []pj{{Mime: "image/jpeg"}, {Mime: "image/png"}}}, "fr", "📷 2 photos"},
		{msgPush{Attachments: []pj{{Mime: "video/mp4"}}}, "en", "🎬 Video"},
		{msgPush{Attachments: []pj{{Mime: "audio/ogg"}}}, "fr", "🎤 Message vocal"},
		{msgPush{Attachments: []pj{{Name: "facture.pdf", Mime: "application/pdf"}}}, "fr", "📎 facture.pdf"},
		{msgPush{Media: "abc"}, "en", "📎 Attachment"},
		{msgPush{}, "fr", "Nouveau message"},
	} {
		if r := resumePush(c.m, c.langue); r != c.attend {
			t.Errorf("résumé : %q, attendu %q", r, c.attend)
		}
	}
}

func TestPayloadAPNs(t *testing.T) {
	var p struct {
		Aps struct {
			Alert struct {
				Title string `json:"title"`
				Body  string `json:"body"`
			} `json:"alert"`
			Sound    string `json:"sound"`
			ThreadID string `json:"thread-id"`
			Badge    *int   `json:"badge"`
			Mutable  int    `json:"mutable-content"`
		} `json:"aps"`
		Conv string `json:"conv"`
		Svc  string `json:"svc"`
	}
	if err := json.Unmarshal(payloadAPNs("Alice", "Salut", "m:42", "messenger", 3), &p); err != nil {
		t.Fatal(err)
	}
	if p.Aps.Alert.Title != "Alice" || p.Aps.Alert.Body != "Salut" || p.Aps.Sound != "default" ||
		p.Aps.ThreadID != "m:42" || p.Aps.Badge == nil || *p.Aps.Badge != 3 || p.Aps.Mutable != 1 ||
		p.Conv != "m:42" || p.Svc != "messenger" {
		t.Fatalf("payload : %+v", p)
	}
	if b := payloadAPNs("A", "B", "x", "google", 0); strings.Contains(string(b), "badge") {
		t.Fatal("badge 0 envoyé")
	}
	if id := collapseID(strings.Repeat("x", 600)); len(id) > 64 || id != collapseID(strings.Repeat("x", 600)) {
		t.Fatal("collapse-id")
	}
}

func TestJWTAPNs(t *testing.T) {
	cle, _ := cleEssai(t)
	iat := time.Unix(1_800_000_000, 0)
	jwt, err := jwtAPNs(cle, "ABCDE12345", "TEAM123456", iat)
	if err != nil {
		t.Fatal(err)
	}
	tete, corps, ok := verifierJWT(&cle.PublicKey, jwt)
	if !ok {
		t.Fatal("signature refusée")
	}
	if tete["alg"] != "ES256" || tete["kid"] != "ABCDE12345" || corps["iss"] != "TEAM123456" || corps["iat"] != float64(iat.Unix()) {
		t.Fatalf("jwt : %v %v", tete, corps)
	}
	autre, _ := cleEssai(t)
	if _, _, ok := verifierJWT(&autre.PublicKey, jwt); ok {
		t.Fatal("une autre clé accepte la signature")
	}
	// Signed again after 50 minutes only.
	p := &Pousseur{cfg: ConfigAPNs{KeyID: "ABCDE12345", TeamID: "TEAM123456"}, cle: cle}
	a, _ := p.jwtActuel(iat)
	b, _ := p.jwtActuel(iat.Add(49 * time.Minute))
	c, _ := p.jwtActuel(iat.Add(51 * time.Minute))
	if a != b || a == c {
		t.Fatal("renouvellement du JWT")
	}
}

func TestInscriptionAPNs(t *testing.T) {
	jeton := strings.Repeat("ab", 32)
	if j, err := inscriptionAPNs(strings.ToUpper(jeton), "sandbox", "en"); err != nil || j.Jeton != jeton || j.Langue != "en" {
		t.Fatalf("valide : %+v %v", j, err)
	}
	if j, _ := inscriptionAPNs(jeton, "production", "de"); j.Langue != "fr" {
		t.Fatal("langue par défaut")
	}
	for _, c := range [][2]string{{"zz" + jeton, "production"}, {jeton, "dev"}, {"abc", "production"}} {
		if _, err := inscriptionAPNs(c[0], c[1], "fr"); err == nil {
			t.Errorf("accepté : %v", c)
		}
	}
	if j, err := inscriptionAPNs("", "", ""); err != nil || j.Jeton != "" {
		t.Fatal("désinscription")
	}
	l := avecJeton(nil, JetonAPNs{Appareil: "a", Jeton: "11"})
	l = avecJeton(l, JetonAPNs{Appareil: "b", Jeton: "22"})
	l = avecJeton(l, JetonAPNs{Appareil: "a", Jeton: "33"}) // replaced
	l = avecJeton(l, JetonAPNs{Appareil: "c", Jeton: "22"}) // paired again
	if len(l) != 2 || l[0].Appareil != "a" || l[0].Jeton != "33" || l[1].Appareil != "c" {
		t.Fatalf("liste : %+v", l)
	}
	if l = avecJeton(l, JetonAPNs{Appareil: "a"}); len(l) != 1 {
		t.Fatal("retrait")
	}
}

func TestInstallerAPNs(t *testing.T) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	if _, _, ok, probleme := lireConfigAPNs(); ok || probleme != "" {
		t.Fatal("non configuré : désactivé sans erreur")
	}
	_, p8 := cleEssai(t)
	src := filepath.Join(t.TempDir(), "AuthKey.p8")
	if err := os.WriteFile(src, p8, 0o644); err != nil {
		t.Fatal(err)
	}
	if installerAPNs(src, "court", "TEAM123456", "") == nil {
		t.Fatal("Key ID invalide accepté")
	}
	mauvaise := filepath.Join(t.TempDir(), "x.p8")
	_ = os.WriteFile(mauvaise, []byte("pas une clé"), 0o600)
	if installerAPNs(mauvaise, "ABCDE12345", "TEAM123456", "") == nil {
		t.Fatal("clé illisible acceptée")
	}
	if err := installerAPNs(src, "abcde12345", "TEAM123456", ""); err != nil {
		t.Fatal(err)
	}
	cfg, cle, ok, _ := lireConfigAPNs()
	if !ok || cle == nil || cfg.KeyID != "ABCDE12345" || cfg.Sujet != apnsSujetDefaut {
		t.Fatalf("config : %+v", cfg)
	}
	for _, f := range []string{apnsClePath(), apnsConfigPath()} {
		if st, err := os.Stat(f); err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("%s : %v", f, err)
		}
	}
}

type posteEssai struct {
	reqs chan *http.Request
	mu   sync.Mutex
	code int
	rais string
}

func (e *posteEssai) repondre(code int, raison string) {
	e.mu.Lock()
	e.code, e.rais = code, raison
	e.mu.Unlock()
}

func (e *posteEssai) poster(r *http.Request) (*http.Response, error) {
	e.mu.Lock()
	code, rais := e.code, e.rais
	e.mu.Unlock()
	e.reqs <- r
	corps := ""
	if rais != "" {
		corps = `{"reason":"` + rais + `"}`
	}
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(corps))}, nil
}

// The whole path: a bridge's message, the decision, the request to APNs.
func TestPushDeBoutEnBout(t *testing.T) {
	s, _ := serveurEssai(t)
	s.clients = map[*Client]struct{}{}
	_, p8 := cleEssai(t)
	src := filepath.Join(t.TempDir(), "k.p8")
	_ = os.WriteFile(src, p8, 0o600)
	if err := installerAPNs(src, "ABCDE12345", "TEAM123456", ""); err != nil {
		t.Fatal(err)
	}
	if err := ecrireAppareils([]Appareil{{Nom: "iPhone", Hachage: "h1"}}); err != nil {
		t.Fatal(err)
	}
	jeton := strings.Repeat("0f", 32)
	if _, err := changerJetonsAPNs(func(l []JetonAPNs) []JetonAPNs {
		return avecJeton(l, JetonAPNs{Appareil: "h1", Nom: "iPhone", Jeton: jeton, Env: "sandbox", Langue: "fr"})
	}); err != nil {
		t.Fatal(err)
	}
	p := nouveauPousseur(s)
	e := &posteEssai{reqs: make(chan *http.Request, 10), code: 200}
	p.poster = e.poster
	p.demarrer()
	s.push = p
	pont := &Pont{svc: "messenger", srv: s, cache: chargerCache("messenger")}
	pont.cache.liste([]byte(`{"ev":"conversations","items":[{"id":"42","name":"Alice"},{"id":"99","name":"Serveur","large":true}]}`), false)

	msg := func(conv, id, texte string) []byte {
		b, _ := json.Marshal(map[string]any{"ev": "message", "item": map[string]any{
			"id": id, "conv": conv, "text": texte, "sender": "Alice", "time": time.Now().UnixMilli(),
		}})
		return b
	}
	attendre := func() *http.Request {
		select {
		case r := <-e.reqs:
			return r
		case <-time.After(3 * time.Second):
			t.Fatal("aucun push")
		}
		return nil
	}
	rien := func(quoi string) {
		select {
		case <-e.reqs:
			t.Fatal("push inattendu : " + quoi)
		case <-time.After(150 * time.Millisecond):
		}
	}

	s.mu.Lock()
	p.surMessage(pont, msg("42", "m1", "Coucou"))
	s.mu.Unlock()
	r := attendre()
	if r.URL.String() != apnsHoteSandbox+"/3/device/"+jeton || r.Header.Get("apns-topic") != apnsSujetDefaut ||
		r.Header.Get("apns-push-type") != "alert" || !strings.HasPrefix(r.Header.Get("authorization"), "bearer ") ||
		r.Header.Get("apns-collapse-id") != collapseID("m:42") {
		t.Fatalf("requête : %s %v", r.URL, r.Header)
	}
	corps, _ := io.ReadAll(r.Body)
	if !strings.Contains(string(corps), `"title":"Alice"`) || !strings.Contains(string(corps), `"conv":"m:42"`) || !strings.Contains(string(corps), `"badge":1`) {
		t.Fatalf("corps : %s", corps)
	}

	// The same message again (an update): nothing. A large space: nothing.
	s.mu.Lock()
	p.surMessage(pont, msg("42", "m1", "Coucou"))
	p.surMessage(pont, msg("99", "m2", "@tous"))
	s.mu.Unlock()
	rien("doublon ou large")

	// Within 5 s in the same conversation: folded, sent later.
	s.mu.Lock()
	p.surMessage(pont, msg("42", "m3", "Encore"))
	s.mu.Unlock()
	rien("dans l'intervalle")
	p.mu.Lock()
	plie := p.attente["h1\x00m:42"] != nil
	// Its timer must not fire after the test (it finds nothing to send).
	delete(p.attente, "h1\x00m:42")
	p.mu.Unlock()
	if !plie {
		t.Fatal("pas mis en attente")
	}

	// Connected device: no push (the app notifies locally).
	c := &Client{srv: s, hachage: "h1", nom: "iPhone", evs: make(chan []byte, 16)}
	s.clients[c] = struct{}{}
	s.mu.Lock()
	p.surMessage(pont, msg("43", "m4", "Tu es là ?"))
	s.mu.Unlock()
	rien("appareil branché")
	delete(s.clients, c)

	// Private: nothing at all.
	s.marques.Privees = []string{"m:44"}
	s.mu.Lock()
	p.surMessage(pont, msg("44", "m5", "secret"))
	s.mu.Unlock()
	rien("privée")

	// APNs no longer knows the token: forgotten, in memory and on disk.
	e.repondre(410, "Unregistered")
	s.mu.Lock()
	p.surMessage(pont, msg("45", "m6", "Allô"))
	s.mu.Unlock()
	attendre()
	for i := 0; i < 50; i++ {
		p.mu.Lock()
		n := len(p.jetons)
		p.mu.Unlock()
		if n == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if l, _ := lireJetonsAPNs(); len(l) != 0 {
		t.Fatalf("jeton gardé : %+v", l)
	}

	// Revocation: the token goes with the device.
	_, _ = changerJetonsAPNs(func(l []JetonAPNs) []JetonAPNs {
		return avecJeton(l, JetonAPNs{Appareil: "h1", Jeton: jeton, Env: "production"})
	})
	if ok, _ := revoquer("iPhone"); !ok {
		t.Fatal("révocation")
	}
	purgerJetonsAPNs()
	if l, _ := lireJetonsAPNs(); len(l) != 0 {
		t.Fatal("jeton d'un appareil révoqué gardé")
	}
}
