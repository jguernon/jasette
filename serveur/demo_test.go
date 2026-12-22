package main

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pontDemoEssai: a demo bridge over pipes, its events on a channel.
type pontDemoEssai struct {
	entree io.WriteCloser
	evs    chan map[string]any
}

func lancerPontDemoEssai(t *testing.T, svc string) *pontDemoEssai {
	t.Helper()
	entreeL, entreeE := io.Pipe()
	sortieL, sortieE := io.Pipe()
	go func() {
		pontDemo(svc, entreeL, sortieE)
		_ = sortieE.Close()
	}()
	e := &pontDemoEssai{entree: entreeE, evs: make(chan map[string]any, 1000)}
	go func() {
		lu := bufio.NewScanner(sortieL)
		lu.Buffer(make([]byte, 1<<20), 1<<20)
		for lu.Scan() {
			var m map[string]any
			if json.Unmarshal(lu.Bytes(), &m) == nil {
				e.evs <- m
			}
		}
		close(e.evs)
	}()
	t.Cleanup(func() { _ = entreeE.Close() })
	return e
}

func (e *pontDemoEssai) envoyer(t *testing.T, cmd map[string]any) {
	t.Helper()
	b, _ := json.Marshal(cmd)
	if _, err := e.entree.Write(append(b, '\n')); err != nil {
		t.Fatal(err)
	}
}

// attendre: the next event of this kind (others skipped).
func (e *pontDemoEssai) attendre(t *testing.T, ev string) map[string]any {
	t.Helper()
	limite := time.After(10 * time.Second)
	for {
		select {
		case m, ok := <-e.evs:
			if !ok {
				t.Fatalf("pont fermé avant %q", ev)
			}
			if m["ev"] == ev {
				return m
			}
		case <-limite:
			t.Fatalf("pas de %q", ev)
		}
	}
}

func dossierDemoEssai(t *testing.T) {
	t.Helper()
	d := t.TempDir()
	t.Setenv("JASETTE_DATA", d)
	t.Setenv("JASETTE_MEDIA", filepath.Join(d, "media"))
	if err := genererFichiersDemo(); err != nil {
		t.Fatal(err)
	}
}

// Every demo service is ready at once with its made-up conversations, and
// only the allowed services exist.
func TestPontDemoServices(t *testing.T) {
	dossierDemoEssai(t)
	permis := map[string]bool{"irc": true, "matrix": true, "mastodon": true, "xmpp": true, "zulip": true, "telegram": true, "bluesky": true}
	if len(servicesDemo) != len(permis) {
		t.Fatalf("services de la démo : %v", servicesDemo)
	}
	for _, langue := range []string{"fr", "en"} {
		d := donneesDemo(langue == "fr")
		for svc := range d.convs {
			if !permis[svc] {
				t.Fatalf("service interdit dans la démo : %s", svc)
			}
		}
		for _, svc := range servicesDemo {
			if !permis[svc] {
				t.Fatalf("service interdit : %s", svc)
			}
			langueDemo = langue
			e := lancerPontDemoEssai(t, svc)
			if st := e.attendre(t, "state"); st["state"] != "connecting" {
				t.Fatalf("%s : %v", svc, st)
			}
			if st := e.attendre(t, "state"); st["state"] != "ready" {
				t.Fatalf("%s : %v", svc, st)
			}
			l := e.attendre(t, "conversations")
			items := l["items"].([]any)
			if len(items) < 2 {
				t.Fatalf("%s : %d conversations", svc, len(items))
			}
			vus := map[string]bool{}
			for _, x := range items {
				c := x.(map[string]any)
				id := c["id"].(string)
				if vus[id] || c["name"] == "" || c["preview"] == "" {
					t.Fatalf("%s : conversation %v", svc, c)
				}
				vus[id] = true
				e.envoyer(t, map[string]any{"cmd": "messages", "conv": id, "count": 30})
				m := e.attendre(t, "messages")
				if m["conv"] != id || len(m["items"].([]any)) == 0 {
					t.Fatalf("%s : messages de %s : %v", svc, id, m)
				}
			}
			_ = e.entree.Close()
		}
	}
	langueDemo = "fr"
}

// Sending: the echo, then « typing » and an automatic reply. A reaction and
// a download work without any network.
func TestPontDemoEnvoi(t *testing.T) {
	dossierDemoEssai(t)
	vieux1, vieux2 := delaiFrappeDemo, delaiReponseDemo
	delaiFrappeDemo, delaiReponseDemo = 10*time.Millisecond, 10*time.Millisecond
	defer func() { delaiFrappeDemo, delaiReponseDemo = vieux1, vieux2 }()

	e := lancerPontDemoEssai(t, "telegram")
	e.attendre(t, "conversations")
	e.envoyer(t, map[string]any{"cmd": "send", "conv": "u201", "text": "Je prends la tente !", "tmp_id": "tmp_1", "reply_to": "5"})
	m := e.attendre(t, "message")["item"].(map[string]any)
	if m["from_me"] != true || !strings.HasPrefix(m["text"].(string), "↪ Maya : ") || !strings.HasSuffix(m["text"].(string), "\nJe prends la tente !") {
		t.Fatalf("écho : %v", m)
	}
	if s := e.attendre(t, "sent"); s["tmp_id"] != "tmp_1" || s["ok"] != true {
		t.Fatalf("sent : %v", s)
	}
	if ty := e.attendre(t, "typing"); ty["conv"] != "u201" || ty["on"] != true {
		t.Fatalf("typing : %v", ty)
	}
	r := e.attendre(t, "message")["item"].(map[string]any)
	if r["from_me"] != false || r["sender"] != "Maya" || r["text"] == "" {
		t.Fatalf("réponse : %v", r)
	}

	e.envoyer(t, map[string]any{"cmd": "react", "conv": "u201", "id": "5", "emoji": "👍"})
	m = e.attendre(t, "message")["item"].(map[string]any)
	if rs := m["reactions"].([]any); len(rs) != 1 || rs[0].(map[string]any)["from_me"] != true {
		t.Fatalf("réaction : %v", m)
	}
	e.envoyer(t, map[string]any{"cmd": "download", "media_id": "demo:lac"})
	md := e.attendre(t, "media")
	if f, err := os.Open(md["path"].(string)); err != nil {
		t.Fatal(err)
	} else {
		if _, err := jpeg.Decode(f); err != nil {
			t.Fatalf("photo : %v", err)
		}
		f.Close()
	}
	e.envoyer(t, map[string]any{"cmd": "download", "media_id": "demo:../../serveur/cle.pem"})
	if er := e.attendre(t, "error"); er["where"] != "download" {
		t.Fatalf("téléchargement hors démo : %v", er)
	}
	e.envoyer(t, map[string]any{"cmd": "logout"})
	if er := e.attendre(t, "error"); er["where"] != "logout" {
		t.Fatalf("logout : %v", er)
	}
}

func TestFichiersDemo(t *testing.T) {
	dossierDemoEssai(t)
	for nom := range avatarsDemo {
		f, err := os.Open(avatarDemo(nom))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := png.Decode(f); err != nil {
			t.Fatalf("%s : %v", nom, err)
		}
		f.Close()
	}
	for _, d := range donneesDemo(true).convs {
		for _, c := range d {
			if _, ok := avatarsDemo[c.avatar]; c.avatar != "" && !ok {
				t.Fatalf("avatar inconnu : %s", c.avatar)
			}
		}
	}
	b, err := os.ReadFile(photoDemo("vocal"))
	if err != nil || !strings.HasPrefix(string(b), "RIFF") || len(b) < 10000 {
		t.Fatalf("vocal : %d octets, %v", len(b), err)
	}
}

// The demo never takes the user's data folder.
func TestDossierDemo(t *testing.T) {
	racine := t.TempDir()
	normal := filepath.Join(racine, "jasette")
	if err := os.MkdirAll(normal, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{normal, filepath.Join(normal, "demo"), racine} {
		if err := verifierDossierDemo(d, normal); err == nil {
			t.Fatalf("%s accepté", d)
		}
	}
	demo := filepath.Join(racine, "jasette-demo")
	if err := verifierDossierDemo(demo, normal); err != nil {
		t.Fatalf("dossier neuf : %v", err)
	}
	autre := filepath.Join(racine, "autre")
	_ = os.MkdirAll(autre, 0o700)
	_ = os.WriteFile(filepath.Join(autre, "x"), []byte("x"), 0o600)
	if err := verifierDossierDemo(autre, normal); err == nil {
		t.Fatal("dossier non vide accepté")
	}
	_ = os.WriteFile(filepath.Join(autre, temoinDemo), nil, 0o600)
	if err := verifierDossierDemo(autre, normal); err != nil {
		t.Fatalf("dossier de démo : %v", err)
	}
}

// The permanent code works only in demo mode, and more than once.
func TestCodeDemo(t *testing.T) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	ns, nc, fp := "ns-serveur-0123456789", "nc-client-0123456789", "abcdef"
	p := hex.EncodeToString(preuve("246810", "client", fp, ns, nc))
	if _, err := verifierJumelage(fp, ns, nc, p); err == nil {
		t.Fatal("code de démo accepté hors démo")
	}
	t.Setenv("JASETTE_DEMO_CODE_2", "135790")
	second := hex.EncodeToString(preuve("135790", "client", fp, ns, nc))
	if _, err := verifierJumelage(fp, ns, nc, second); err == nil {
		t.Fatal("deuxième code accepté hors démo")
	}
	ancienMode, avant, autre := modeDemo, codeDemo, codeDemoBis
	defer func() { modeDemo, codeDemo, codeDemoBis = ancienMode, avant, autre }()
	modeDemo, codeDemo, codeDemoBis = true, "246810", "135790"
	for i := 0; i < 3; i++ {
		r2, err2 := verifierJumelage(fp, ns, nc, second)
		if err2 != nil || !hmac.Equal(r2, preuve("135790", "serveur", fp, ns, nc)) {
			t.Fatalf("deuxième accès, essai %d : %v", i, err2)
		}
		r, err := verifierJumelage(fp, ns, nc, p)
		if err != nil || !hmac.Equal(r, preuve("246810", "serveur", fp, ns, nc)) {
			t.Fatalf("essai %d : %v", i, err)
		}
	}
	mauvais := hex.EncodeToString(preuve("111111", "client", fp, ns, nc))
	if _, err := verifierJumelage(fp, ns, nc, mauvais); err == nil {
		t.Fatal("mauvais code accepté")
	}
}

func TestMarquesDemo(t *testing.T) {
	m := marquesDemo()
	ids := append(append(append([]string{}, m.Head...), m.Favoris...), m.Epingles...)
	for id := range m.Moods {
		ids = append(ids, id)
	}
	for id := range m.Emojis {
		ids = append(ids, id)
	}
	convs := map[string]bool{}
	for svc, l := range donneesDemo(true).convs {
		for _, c := range l {
			convs[prefixeService[svc]+c.id] = true
		}
	}
	for _, id := range ids {
		if !convs[id] {
			t.Fatalf("marque sur une conversation inconnue : %s", id)
		}
	}
	for _, svc := range m.OrdreServices {
		if !contient(servicesDemo, svc) {
			t.Fatalf("ordre : %s", svc)
		}
	}
}

func TestIADemo(t *testing.T) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	langueDemo = "en"
	defer func() { langueDemo = "fr" }()
	l := echeancesDemo()
	if len(l) != 1 || l[0].Conv != "z:d42" || l[0].Retard {
		t.Fatalf("échéances : %+v", l)
	}
	if err := marquerPoint("z:d42", l[0].Texte, "fait"); err != nil {
		t.Fatal(err)
	}
	if l := echeancesDemo(); len(l) != 0 {
		t.Fatalf("point fait toujours là : %+v", l)
	}
	for _, conv := range []string{"t:u201", "b:conv-lea", "e:!famille:example.org"} {
		ia, ok := iaDemoDe(conv, false, time.Now())
		if !ok || len(ia.points) == 0 || ia.brouillon == "" {
			t.Fatalf("%s : %+v", conv, ia)
		}
	}
	if a := apercuDemo("https://example.org/sentiers-d-hiver"); a.Title == "" || a.Erreur != "" {
		t.Fatalf("aperçu : %+v", a)
	}
	if a := apercuDemo("https://example.com/"); a.Erreur == "" {
		t.Fatalf("aperçu hors démo : %+v", a)
	}
}

// TestClientDemo: a real client against a running demo server
// (JASETTE_DEMO_ADRESSE=127.0.0.1:47900, optional JASETTE_DEMO_CODE): it
// pairs with the permanent code, authenticates, and receives the
// conversations of the seven services. Skipped otherwise.
func TestClientDemo(t *testing.T) {
	adresse := os.Getenv("JASETTE_DEMO_ADRESSE")
	if adresse == "" {
		t.Skip("JASETTE_DEMO_ADRESSE non défini")
	}
	code := cmpOr(os.Getenv("JASETTE_DEMO_CODE"), codeDemoDefaut)
	ouvrir := func() (*tls.Conn, *bufio.Reader, string, map[string]any) {
		c, err := tls.Dial("tcp", adresse, &tls.Config{InsecureSkipVerify: true})
		if err != nil {
			t.Fatal(err)
		}
		s := sha256.Sum256(c.ConnectionState().PeerCertificates[0].Raw)
		lu := bufio.NewReaderSize(c, 1<<20)
		var accueil map[string]any
		ligne, _ := lu.ReadBytes('\n')
		if err := json.Unmarshal(ligne, &accueil); err != nil {
			t.Fatalf("accueil : %q", ligne)
		}
		return c, lu, hex.EncodeToString(s[:]), accueil
	}
	// Pairing (§3.3), with the permanent code.
	c, lu, fp, accueil := ouvrir()
	t.Logf("vérification : %s", codeVerification(code, fp))
	brut := make([]byte, 32)
	_, _ = rand.Read(brut)
	nc := base64.StdEncoding.EncodeToString(brut)
	ns := accueil["nonce"].(string)
	m := hmac.New(sha256.New, []byte(code))
	m.Write([]byte("jasette/1/client|" + fp + "|" + ns + "|" + nc))
	b, _ := json.Marshal(map[string]any{"jumeler": map[string]any{"nom": "Client d'essai", "nonce": nc, "preuve": hex.EncodeToString(m.Sum(nil))}})
	_, _ = c.Write(append(b, '\n'))
	ligne, _ := lu.ReadBytes('\n')
	c.Close()
	var j struct {
		Jumele struct{ Jeton, Nom, Preuve string } `json:"jumele"`
	}
	if json.Unmarshal(ligne, &j) != nil || j.Jumele.Jeton == "" {
		t.Fatalf("jumelage : %s", ligne)
	}
	if want := hex.EncodeToString(preuve(code, "serveur", fp, ns, nc)); want != j.Jumele.Preuve {
		t.Fatal("preuve du serveur fausse")
	}
	// Authentication, then the replay.
	c, lu, _, _ = ouvrir()
	defer c.Close()
	b, _ = json.Marshal(map[string]any{"auth": map[string]any{"jeton": j.Jumele.Jeton}})
	_, _ = c.Write(append(b, '\n'))
	ligne, _ = lu.ReadBytes('\n')
	var auth struct {
		Auth     string   `json:"auth"`
		Services []string `json:"services"`
	}
	if json.Unmarshal(ligne, &auth) != nil || auth.Auth != "ok" {
		t.Fatalf("auth : %s", ligne)
	}
	t.Logf("services : %v", auth.Services)
	if len(auth.Services) != len(servicesDemo) {
		t.Fatalf("services : %v", auth.Services)
	}
	vus := map[string]int{}
	marques := false
	_ = c.SetReadDeadline(time.Now().Add(10 * time.Second))
	for len(vus) < len(servicesDemo) || !marques {
		ligne, err := lu.ReadBytes('\n')
		if err != nil {
			t.Fatalf("après %v : %v", vus, err)
		}
		var tr struct {
			Svc     string          `json:"svc"`
			Ev      json.RawMessage `json:"ev"`
			Marques *Marques        `json:"marques"`
		}
		if json.Unmarshal(ligne, &tr) != nil {
			continue
		}
		if tr.Marques != nil {
			marques = len(tr.Marques.Head) > 0
			continue
		}
		var ev struct {
			Ev     string `json:"ev"`
			Folder string `json:"folder"`
			Items  []struct {
				ID, Name string
			} `json:"items"`
		}
		if json.Unmarshal(tr.Ev, &ev) == nil && ev.Ev == "conversations" && ev.Folder == "" {
			vus[tr.Svc] = len(ev.Items)
			for _, it := range ev.Items {
				t.Logf("%-9s %-32s %s", tr.Svc, it.ID, it.Name)
			}
		}
	}
	for _, svc := range servicesDemo {
		if vus[svc] == 0 {
			t.Fatalf("%s : aucune conversation (%v)", svc, vus)
		}
	}
	// A message sent, its echo and the automatic reply; the AI's written
	// points; a link preview without network.
	for _, tr := range []map[string]any{
		{"svc": "matrix", "cmd": map[string]any{"cmd": "send", "conv": "!noah:example.org", "text": "Essai de la démo", "tmp_id": "tmp_essai"}},
		{"contexte": map[string]any{"id": 5, "action": "analyser", "conv": "t:u201", "langue": "fr"}},
		{"contexte": map[string]any{"id": 6, "action": "echeances"}},
		{"apercu": map[string]any{"id": 7, "url": "https://example.org/sentiers-d-hiver"}},
	} {
		b, _ := json.Marshal(tr)
		_, _ = c.Write(append(b, '\n'))
	}
	attendus := map[string]bool{"sent": false, "reponse": false, "analyse": false, "echeances": false, "apercu": false}
	_ = c.SetReadDeadline(time.Now().Add(15 * time.Second))
	for {
		fini := true
		for _, v := range attendus {
			fini = fini && v
		}
		if fini {
			break
		}
		ligne, err := lu.ReadBytes('\n')
		if err != nil {
			t.Fatalf("attendus %v : %v", attendus, err)
		}
		var tr struct {
			Svc string `json:"svc"`
			Ev  struct {
				Ev   string         `json:"ev"`
				Item map[string]any `json:"item"`
			} `json:"ev"`
			Contexte map[string]any `json:"contexte"`
			Apercu   map[string]any `json:"apercu"`
		}
		if json.Unmarshal(ligne, &tr) != nil {
			continue
		}
		switch {
		case tr.Ev.Ev == "sent":
			attendus["sent"] = true
		case tr.Ev.Ev == "message" && tr.Ev.Item["conv"] == "!noah:example.org" && tr.Ev.Item["from_me"] == false:
			t.Logf("réponse automatique : %v", tr.Ev.Item["text"])
			attendus["reponse"] = true
		case tr.Contexte != nil && tr.Contexte["action"] == "analyser":
			t.Logf("analyse : %v", tr.Contexte["points"])
			attendus["analyse"] = tr.Contexte["pertinent"] == true
		case tr.Contexte != nil && tr.Contexte["action"] == "echeances":
			attendus["echeances"] = len(tr.Contexte["echeances"].([]any)) > 0
		case tr.Apercu != nil:
			t.Logf("aperçu : %v", tr.Apercu)
			attendus["apercu"] = tr.Apercu["title"] != nil
		}
	}
	// Removes the test device (it stays in appareils.json otherwise).
	if os.Getenv("JASETTE_DATA") != "" {
		_, _ = revoquer(j.Jumele.Nom)
	}
}

// The initials of the drawn avatars follow the names in the demo's language.
func TestAvatarsDemoLangue(t *testing.T) {
	defer func() { langueDemo = "fr" }()
	langueDemo = "fr"
	fr := avatarDemo("rando")
	if l, _ := lettresDemo("rando"); l != "RS" {
		t.Fatalf("fr : %q", l)
	}
	langueDemo = "en"
	if l, _ := lettresDemo("rando"); l != "SH" {
		t.Fatalf("en : %q", l)
	}
	if avatarDemo("rando") == fr {
		t.Fatal("en : même fichier que fr")
	}
	if l, en := lettresDemo("maya"); l != "M" || en {
		t.Fatalf("maya en : %q %v", l, en)
	}
}
