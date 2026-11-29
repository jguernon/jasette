package main

// The bundle loader against a LOCAL fake of Snap's hosts (httptest): a
// transport sends every https://<host>/<path> to the test server as
// /<host>/<path>. Nothing leaves the machine.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fauxSnap struct {
	mu       sync.Mutex
	fichiers map[string]string // "/host/path" → body
	requetes []*http.Request
	panne    int // != 0: every request answers this status
	srv      *httptest.Server
}

func nouveauFauxSnap(t *testing.T) *fauxSnap {
	f := &fauxSnap{fichiers: map[string]string{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.requetes = append(f.requetes, r)
		corps, ok := f.fichiers[r.URL.Path]
		panne := f.panne
		f.mu.Unlock()
		if panne != 0 {
			w.WriteHeader(panne)
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("ETag", `"`+r.URL.Path+`"`)
		_, _ = w.Write([]byte(corps))
	}))
	t.Cleanup(f.srv.Close)
	const st = "/static.snapchat.com/accounts/_next/static/"
	f.fichiers["/accounts.snapchat.com/v2/login"] = `<html><script src="https://static.snapchat.com/accounts/_next/static/chunks/webpack-5c0e3c9fd3281330.js"></script>
<script src="https://static.snapchat.com/accounts/_next/static/chunks/polyfills-42372ed130431b0a.js"></script>
<script src="https://static.snapchat.com/accounts/_next/static/chunks/framework-41b02394b273386f.js"></script>
<script src="https://static.snapchat.com/accounts/_next/static/chunks/main-0ebbe566bb0a52ef.js"></script>
<script src="https://static.snapchat.com/accounts/_next/static/chunks/pages/_app-7ccf4584432ba8ad.js"></script>
<script src="https://static.snapchat.com/accounts/_next/static/chunks/123-aaaa.js"></script>
<a href="https://evil.example.com/x.js">x</a></html>`
	f.fichiers["/www.snapchat.com/web"] = `<html><script src="https://cf-st.sc-cdn.net/dw/9846a7958a5f0bee7197.js"></script></html>`
	for _, n := range []string{"webpack-5c0e3c9fd3281330.js", "polyfills-42372ed130431b0a.js", "framework-41b02394b273386f.js", "main-0ebbe566bb0a52ef.js", "pages/_app-7ccf4584432ba8ad.js"} {
		f.fichiers[st+"chunks/"+n] = "// " + n
	}
	f.fichiers[st+"chunks/123-aaaa.js"] = `x="https://static.snapchat.com/accounts/_next/static/media/kameleon.077113e1.wasm"`
	f.fichiers[st+"media/kameleon.077113e1.wasm"] = "\x00asm kameleon"
	f.fichiers["/cf-st.sc-cdn.net/dw/9846a7958a5f0bee7197.js"] = `a="/dw/9989a7c6c88a16ebf19d.js";b="https://cf-st.sc-cdn.net/dw/e4fa90570c4c2d9e59c1.wasm"`
	f.fichiers["/cf-st.sc-cdn.net/dw/9989a7c6c88a16ebf19d.js"] = `c="https://cf-st.sc-cdn.net/dw/f16f14e3b729db223348.chunk.js"`
	f.fichiers["/cf-st.sc-cdn.net/dw/e4fa90570c4c2d9e59c1.wasm"] = "\x00asm chat"
	f.fichiers["/cf-st.sc-cdn.net/dw/f16f14e3b729db223348.chunk.js"] = "// f16"
	f.fichiers["/cf-st.sc-cdn.net/dw/06c27f3bcaa1e5c47eea.chunk.js"] = "// 7818 (only through the pinned list)"
	return f
}

// RoundTrip: https://host/path → test server /host/path.
func (f *fauxSnap) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Hostname() == "evil.example.com" {
		return nil, errors.New("hors de Snap")
	}
	cible, _ := url.Parse(f.srv.URL)
	r2 := r.Clone(r.Context())
	r2.Header.Set("X-Hote", r.URL.Host)
	r2.URL.Scheme, r2.URL.Host = cible.Scheme, cible.Host
	r2.URL.Path = "/" + r.URL.Host + r.URL.Path
	r2.Host = cible.Host
	return http.DefaultTransport.RoundTrip(r2)
}

func (f *fauxSnap) chemins() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var l []string
	for _, r := range f.requetes {
		l = append(l, r.URL.Path)
	}
	return l
}

func (f *fauxSnap) raz() {
	f.mu.Lock()
	f.requetes = nil
	f.mu.Unlock()
}

func (f *fauxSnap) requete(chemin string) *http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.requetes {
		if r.URL.Path == chemin {
			return r
		}
	}
	return nil
}

var cookiesTest = []map[string]any{
	{"name": "__Host-sc-a-auth-session", "value": "SESSION", "host": "accounts.snapchat.com"},
	{"name": "sc-a-domaine", "value": "D", "host": ".snapchat.com"},
}

func chargeurTest(t *testing.T, f *fauxSnap, dir string, cookies []map[string]any, now *time.Time) *chargeur {
	gapAPI, gapCDN = time.Millisecond, 0
	c := newChargeur(dir, testUA, cookies, &throttle{}, f)
	c.now = func() time.Time { return *now }
	c.logf = t.Logf
	return c
}

func TestBundlePremierTelechargement(t *testing.T) {
	f := nouveauFauxSnap(t)
	dir := filepath.Join(t.TempDir(), "bundle")
	now := time.Now()
	c := chargeurTest(t, f, dir, cookiesTest, &now)
	got, err := c.pret(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !bundleComplet(got) {
		t.Fatalf("paquet incomplet dans %s", got)
	}
	// snapcap's layout.
	for _, p := range []string{
		"static.snapchat.com/accounts/_next/static/media/kameleon.077113e1.wasm",
		"static.snapchat.com/accounts/_next/static/chunks/123-aaaa.js",
		"cf-st.sc-cdn.net/dw/e4fa90570c4c2d9e59c1.wasm",
	} {
		if _, err := os.Stat(filepath.Join(got, p)); err != nil {
			t.Fatalf("manque %s", p)
		}
	}
	if st, _ := os.Stat(dir); st.Mode().Perm() != 0o700 {
		t.Fatalf("droits du dossier : %v", st.Mode().Perm())
	}
	var et bundleEtat
	if readJSON(filepath.Join(dir, "etat.json"), &et) != nil || et.Version == "" || filepath.Join(dir, et.Version) != got || et.Fichiers["https://cf-st.sc-cdn.net/dw/9846a7958a5f0bee7197.js"].ETag == "" {
		t.Fatalf("etat.json : %+v", et)
	}
	// Cookies only where a browser sends them; the window's user agent everywhere.
	login := f.requete("/accounts.snapchat.com/v2/login")
	if ck := login.Header.Get("Cookie"); !strings.Contains(ck, "__Host-sc-a-auth-session=SESSION") || !strings.Contains(ck, "sc-a-domaine=D") {
		t.Fatalf("cookies vers accounts : %q", ck)
	}
	if ck := f.requete("/www.snapchat.com/web").Header.Get("Cookie"); strings.Contains(ck, "SESSION") || !strings.Contains(ck, "sc-a-domaine=D") {
		t.Fatalf("cookies vers www : %q", ck)
	}
	if ck := f.requete("/cf-st.sc-cdn.net/dw/9846a7958a5f0bee7197.js").Header.Get("Cookie"); ck != "" {
		t.Fatalf("cookies vers le CDN : %q", ck)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.requetes {
		if r.Header.Get("User-Agent") != testUA {
			t.Fatalf("user agent : %q", r.Header.Get("User-Agent"))
		}
		if strings.Contains(r.URL.Path, "evil") {
			t.Fatal("hôte hors de Snap demandé")
		}
	}
}

func TestBundleCacheEtVerificationQuotidienne(t *testing.T) {
	f := nouveauFauxSnap(t)
	dir := filepath.Join(t.TempDir(), "bundle")
	now := time.Now()
	c := chargeurTest(t, f, dir, nil, &now)
	premier, err := c.pret(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	f.raz()
	if got, err := c.pret(context.Background()); err != nil || got != premier || len(f.chemins()) != 0 {
		t.Fatalf("même jour : %v %v %v", got, err, f.chemins())
	}
	now = now.Add(25 * time.Hour)
	if got, err := c.pret(context.Background()); err != nil || got != premier {
		t.Fatalf("lendemain : %v %v", got, err)
	}
	if l := f.chemins(); len(l) != 2 {
		t.Fatalf("lendemain, même version : seules les 2 pages d'entrée, eu %v", l)
	}
}

func TestBundleNouvelleVersion(t *testing.T) {
	f := nouveauFauxSnap(t)
	dir := filepath.Join(t.TempDir(), "bundle")
	now := time.Now()
	c := chargeurTest(t, f, dir, nil, &now)
	ancien, err := c.pret(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Snap ships a new build: one more chunk referenced.
	f.mu.Lock()
	f.fichiers["/www.snapchat.com/web"] += `<script src="https://cf-st.sc-cdn.net/dw/nouveau-1234.js"></script>`
	f.fichiers["/cf-st.sc-cdn.net/dw/nouveau-1234.js"] = "// new"
	f.mu.Unlock()
	f.raz()
	now = now.Add(25 * time.Hour)
	nouveau, err := c.pret(context.Background())
	if err != nil || nouveau == ancien {
		t.Fatalf("nouvelle version : %v %v", nouveau, err)
	}
	if _, err := os.Stat(filepath.Join(nouveau, "cf-st.sc-cdn.net/dw/nouveau-1234.js")); err != nil {
		t.Fatal("nouveau fichier absent")
	}
	if _, err := os.Stat(ancien); err == nil {
		t.Fatal("l'ancienne version n'est pas nettoyée")
	}
	// Content-hashed files already there are reused, not downloaded again.
	for _, p := range f.chemins() {
		if strings.Contains(p, "kameleon") || strings.Contains(p, "webpack-") {
			t.Fatalf("fichier inchangé retéléchargé : %s", p)
		}
	}
}

func TestBundleEchec(t *testing.T) {
	f := nouveauFauxSnap(t)
	dir := filepath.Join(t.TempDir(), "bundle")
	now := time.Now()
	c := chargeurTest(t, f, dir, cookiesTest, &now)
	f.panne = http.StatusTooManyRequests
	_, err := c.pret(context.Background())
	var eb *errBundle
	if !errors.As(err, &eb) || eb.raison != "bundle_download" {
		t.Fatalf("erreur : %v", err)
	}
	if n := len(f.chemins()); n != 1 {
		t.Fatalf("arrêt au premier refus attendu, %d requêtes", n)
	}
	// Restart without a new login, within the hour: no request at all.
	f.raz()
	c2 := chargeurTest(t, f, dir, nil, &now)
	if _, err := c2.pret(context.Background()); err == nil || len(f.chemins()) != 0 {
		t.Fatalf("réessai trop tôt : %v %v", err, f.chemins())
	}
	// Works, then a failed daily check keeps the version in use.
	f.panne = 0
	ok, err := c.pret(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	f.panne = http.StatusServiceUnavailable
	now = now.Add(25 * time.Hour)
	if got, err := c.pret(context.Background()); err != nil || got != ok {
		t.Fatalf("échec de vérification : %v %v", got, err)
	}
}

func TestBundleIncompatible(t *testing.T) {
	f := nouveauFauxSnap(t)
	delete(f.fichiers, "/cf-st.sc-cdn.net/dw/06c27f3bcaa1e5c47eea.chunk.js")
	dir := filepath.Join(t.TempDir(), "bundle")
	now := time.Now()
	_, err := chargeurTest(t, f, dir, nil, &now).pret(context.Background())
	var eb *errBundle
	if !errors.As(err, &eb) || eb.raison != "bundle_incompatible" {
		t.Fatalf("erreur : %v", err)
	}
	l, _ := os.ReadDir(dir)
	for _, e := range l {
		if e.IsDir() {
			t.Fatalf("dossier laissé : %s", e.Name())
		}
	}
}

func TestBundleRedirectionHorsSnap(t *testing.T) {
	f := nouveauFauxSnap(t)
	dir := filepath.Join(t.TempDir(), "bundle")
	now := time.Now()
	c := chargeurTest(t, f, dir, nil, &now)
	req, _ := http.NewRequest(http.MethodGet, "https://evil.example.com/", nil)
	if err := c.client.CheckRedirect(req, []*http.Request{{}}); err == nil {
		t.Fatal("redirection hors de Snap acceptée")
	}
	if liens("https://www.snapchat.com/web", []byte(`"https://evil.example.com/a.js" "https://static.snapchat.com/../x.js"`)) != nil {
		t.Fatal("liens hors de Snap retenus")
	}
}

// ---- In the bridge: gate and failure → unavailable ----

func TestBundleSeulementApresRisqueEtLogin(t *testing.T) {
	b := nouveauBanc(t, "ok")
	appels := 0
	b.p.bundle = func(ctx context.Context, ua string, cookies []map[string]any) (string, error) {
		appels++
		return t.TempDir(), nil
	}
	cmd := goodLogin()
	cmd.AccepteRisque = false
	b.p.login(cmd)
	b.p.start() // no session saved
	if appels != 0 {
		t.Fatal("paquet web téléchargé sans risque accepté ni connexion")
	}
	b.p.login(goodLogin())
	b.rec.wait(t, "ready", isState("ready"))
	if appels != 1 {
		t.Fatalf("appels : %d", appels)
	}
}

func TestBundleEchecIndisponible(t *testing.T) {
	for raison, texte := range map[string]string{"bundle_download": "télécharger", "bundle_incompatible": "changé"} {
		t.Run(raison, func(t *testing.T) {
			b := nouveauBanc(t, "ok")
			b.p.bundle = func(ctx context.Context, ua string, cookies []map[string]any) (string, error) {
				return "", &errBundle{raison, errors.New("non")}
			}
			b.p.login(goodLogin())
			e := b.rec.wait(t, "unavailable", isState("unavailable"))
			if e["reason"] != raison || !strings.Contains(e["text"].(string), texte) || b.nbLances() != 0 {
				t.Fatalf("%s : %v (lancés %d)", raison, e, b.nbLances())
			}
		})
	}
}
