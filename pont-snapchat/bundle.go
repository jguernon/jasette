package main

// Snap's web bundle (JS + WASM: kameleon attestation, the chat engine,
// Fidelius), which snapcap runs in its sandbox. It is Snap's code: Jasette
// never ships it and never takes it from a third-party copy. It is fetched
// from Snap's own origin, on the user's machine, the way the browser does
// when it opens Snapchat for Web — and only inside a session the user opened
// (risk accepted + login): ouvrir() is the only caller.
//
//   - entry pages: accounts.snapchat.com/v2/login and www.snapchat.com/web,
//     with the login window's User-Agent and, only where a browser would
//     send them, its cookies (known at login only; a later check goes
//     without, like a logged-out browser);
//   - then the scripts/WASM they reference (and those referenced by the
//     scripts), on Snap's hosts only, bounded in number and size;
//   - plus the exact files snapcap's pinned commit loads by name (content-
//     hashed: they never change; if Snap no longer serves them, snapcap must
//     be updated: « bundle_incompatible »).
//
// Cache: <data>/snapchat/bundle/ (0700): one folder per version
// (<version>/<host>/<path>, snapcap's layout) and etat.json (version, ETags,
// last check). The « version » is a hash of the asset list the entry pages
// reference. Checked at login/start at most once a day; a new version is
// downloaded beside the old one, which stays in use if anything fails.

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/andybalholm/brotli"
)

var (
	// Entry pages (as upstream's refresh-bundle.sh, i.e. what a browser opens).
	bundleEntrees = []string{
		"https://accounts.snapchat.com/v2/login",
		"https://www.snapchat.com/web",
	}
	// The files snapcap's pinned commit (39b907cc) reads by name.
	bundleEpingles = []string{
		"https://static.snapchat.com/accounts/_next/static/chunks/webpack-5c0e3c9fd3281330.js",
		"https://static.snapchat.com/accounts/_next/static/chunks/polyfills-42372ed130431b0a.js",
		"https://static.snapchat.com/accounts/_next/static/chunks/framework-41b02394b273386f.js",
		"https://static.snapchat.com/accounts/_next/static/chunks/main-0ebbe566bb0a52ef.js",
		"https://static.snapchat.com/accounts/_next/static/chunks/pages/_app-7ccf4584432ba8ad.js",
		"https://static.snapchat.com/accounts/_next/static/media/kameleon.077113e1.wasm",
		"https://cf-st.sc-cdn.net/dw/9846a7958a5f0bee7197.js",
		"https://cf-st.sc-cdn.net/dw/9989a7c6c88a16ebf19d.js",
		"https://cf-st.sc-cdn.net/dw/e4fa90570c4c2d9e59c1.wasm",
		"https://cf-st.sc-cdn.net/dw/f16f14e3b729db223348.chunk.js",
		"https://cf-st.sc-cdn.net/dw/06c27f3bcaa1e5c47eea.chunk.js",
	}
	// Snap's hosts: nothing is fetched anywhere else (redirects included).
	bundleHotes = map[string]bool{
		"accounts.snapchat.com": true, "www.snapchat.com": true, "web.snapchat.com": true,
		"static.snapchat.com": true, "cf-st.sc-cdn.net": true,
	}
	reAsset     = regexp.MustCompile(`https://[A-Za-z0-9.-]+/[A-Za-z0-9./_-]+\.(?:js|wasm|json)`)
	reRelatif   = regexp.MustCompile(`["'(](/(?:accounts/)?_next/static/[A-Za-z0-9./_-]+\.(?:js|wasm|json))`)
	reRelatifDw = regexp.MustCompile(`["'(](/dw/[A-Za-z0-9./_-]+\.(?:js|wasm))`)
)

const (
	bundleMaxFichiers = 300
	bundleMaxFichier  = 40 << 20
	bundleMaxTotal    = 250 << 20
	bundleVerif       = 24 * time.Hour
)

// gapCDN: between two static files (Snap's CDNs); entry pages use gapAPI.
var gapCDN = 250 * time.Millisecond

// errBundle: the bundle could not be obtained (state unavailable).
type errBundle struct {
	raison string // bundle_download | bundle_incompatible
	err    error
}

func (e *errBundle) Error() string { return e.raison + ": " + e.err.Error() }
func (e *errBundle) Unwrap() error { return e.err }

type bundleFichier struct {
	ETag   string `json:"etag,omitempty"`
	Taille int64  `json:"taille"`
}

type bundleEtat struct {
	Version  string                   `json:"version"`
	Verifie  int64                    `json:"verifie"` // last check (ms), even a failed one
	Entrees  map[string]bundleFichier `json:"entrees"`
	Fichiers map[string]bundleFichier `json:"fichiers"`
}

type chargeur struct {
	dir     string // <data>/snapchat/bundle
	ua      string
	cookies []map[string]any // from the login window; nil after a restart
	client  *http.Client
	api     *throttle // entry pages: the bridge's pace
	cdn     throttle
	now     func() time.Time
	logf    func(string, ...any)
}

func newChargeur(dir, ua string, cookies []map[string]any, api *throttle, transport http.RoundTripper) *chargeur {
	c := &chargeur{dir: dir, ua: ua, cookies: cookies, api: api, now: time.Now, logf: logf}
	c.client = &http.Client{
		Transport: transport,
		Timeout:   2 * time.Minute,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("trop de redirections")
			}
			if req.URL.Scheme != "https" || !bundleHotes[req.URL.Hostname()] {
				return fmt.Errorf("redirection hors de Snap refusée : %s", req.URL.Host)
			}
			c.entetes(req)
			return nil
		},
	}
	return c
}

// pret: the folder snapcap must use (SNAPCAP_BUNDLE_DIR), downloading or
// refreshing first if needed. An existing usable version wins over any
// failure.
func (c *chargeur) pret(ctx context.Context) (string, error) {
	_ = os.MkdirAll(c.dir, 0o700)
	_ = os.Chmod(c.dir, 0o700)
	var et bundleEtat
	_ = readJSON(filepath.Join(c.dir, "etat.json"), &et)
	actuel := ""
	if et.Version != "" && bundleComplet(filepath.Join(c.dir, et.Version)) {
		actuel = filepath.Join(c.dir, et.Version)
	}
	if actuel != "" && c.now().Sub(time.UnixMilli(et.Verifie)) < bundleVerif {
		return actuel, nil // checked less than a day ago: no network
	}
	if actuel == "" && et.Verifie > 0 && c.now().Sub(time.UnixMilli(et.Verifie)) < time.Hour && len(c.cookies) == 0 {
		// A failed first download less than an hour ago, and no new login:
		// don't hammer Snap at each launch.
		return "", &errBundle{"bundle_download", errors.New("échec récent, réessayez en vous reconnectant / recent failure, log in again to retry")}
	}
	nouveau, err := c.telecharger(ctx, &et, actuel)
	et.Verifie = c.now().UnixMilli()
	_ = writeJSON(filepath.Join(c.dir, "etat.json"), et)
	if err != nil {
		if actuel != "" {
			c.logf("paquet web de Snap : vérification ratée (%v), on garde %s", err, et.Version)
			return actuel, nil
		}
		return "", err
	}
	c.nettoyer(et.Version)
	return nouveau, nil
}

// telecharger: reads the entry pages; same version → nothing else; else a
// new version folder (files of the old one reused when their URL — content-
// hashed — is the same).
func (c *chargeur) telecharger(ctx context.Context, et *bundleEtat, actuel string) (string, error) {
	var refs []string
	vus := map[string]bool{}
	entrees := map[string]bundleFichier{}
	for _, e := range bundleEntrees {
		corps, f, err := c.get(ctx, e, true)
		if err != nil {
			return "", &errBundle{"bundle_download", err}
		}
		entrees[e] = f
		for _, r := range liens(e, corps) {
			if !vus[r] {
				vus[r] = true
				refs = append(refs, r)
			}
		}
	}
	sort.Strings(refs)
	if len(refs) == 0 {
		return "", &errBundle{"bundle_download", errors.New("les pages de Snap ne référencent aucun script / Snap's pages reference no script")}
	}
	h := sha256.Sum256([]byte(strings.Join(refs, "\n")))
	version := hex.EncodeToString(h[:8])
	if actuel != "" && version == et.Version {
		et.Entrees = entrees
		return actuel, nil
	}
	c.logf("paquet web de Snap : nouvelle version %s (%d références)", version, len(refs))

	tmp := filepath.Join(c.dir, version+".tmp")
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return "", &errBundle{"bundle_download", err}
	}
	fichiers := map[string]bundleFichier{}
	file := append([]string(nil), refs...)
	for _, p := range bundleEpingles {
		if !vus[p] {
			vus[p] = true
			file = append(file, p)
		}
	}
	var total int64
	for i := 0; i < len(file); i++ {
		if len(fichiers) >= bundleMaxFichiers {
			break
		}
		u := file[i]
		dest, ok := cheminLocal(tmp, u)
		if !ok {
			continue
		}
		var corps []byte
		var f bundleFichier
		if actuel != "" {
			if ancien, ok := cheminLocal(actuel, u); ok {
				if b, err := os.ReadFile(ancien); err == nil {
					corps, f = b, et.Fichiers[u]
				}
			}
		}
		if corps == nil {
			var err error
			corps, f, err = c.get(ctx, u, false)
			if err != nil {
				var hs *errHTTP
				if errors.As(err, &hs) && hs.code == http.StatusNotFound {
					c.logf("paquet web de Snap : %s absent (404)", u)
					continue
				}
				_ = os.RemoveAll(tmp)
				return "", &errBundle{"bundle_download", err}
			}
		}
		total += int64(len(corps))
		if total > bundleMaxTotal {
			_ = os.RemoveAll(tmp)
			return "", &errBundle{"bundle_download", errors.New("paquet web trop gros / web bundle too big")}
		}
		if err := writeWhole(dest, corps); err != nil {
			_ = os.RemoveAll(tmp)
			return "", &errBundle{"bundle_download", err}
		}
		f.Taille = int64(len(corps))
		fichiers[u] = f
		if strings.HasSuffix(u, ".js") || strings.HasSuffix(u, ".json") {
			for _, r := range liens(u, corps) {
				if !vus[r] {
					vus[r] = true
					file = append(file, r)
				}
			}
		}
	}
	for _, p := range bundleEpingles {
		if _, ok := fichiers[p]; !ok {
			_ = os.RemoveAll(tmp)
			return "", &errBundle{"bundle_incompatible", fmt.Errorf("Snap ne sert plus %s", path.Base(p))}
		}
	}
	final := filepath.Join(c.dir, version)
	_ = os.RemoveAll(final)
	if err := os.Rename(tmp, final); err != nil {
		_ = os.RemoveAll(tmp)
		return "", &errBundle{"bundle_download", err}
	}
	et.Version, et.Entrees, et.Fichiers = version, entrees, fichiers
	return final, nil
}

// nettoyer: removes the other version folders.
func (c *chargeur) nettoyer(garde string) {
	l, _ := os.ReadDir(c.dir)
	for _, e := range l {
		if e.IsDir() && e.Name() != garde {
			_ = os.RemoveAll(filepath.Join(c.dir, e.Name()))
		}
	}
}

type errHTTP struct {
	code int
	url  string
}

func (e *errHTTP) Error() string {
	return fmt.Sprintf("Snap a répondu %d pour %s", e.code, path.Base(e.url))
}

// entetes: what the login window's browser would send to this host.
func (c *chargeur) entetes(req *http.Request) {
	req.Header.Set("User-Agent", c.ua)
	// Like a browser. Snap's CDN serves Brotli even when it isn't asked for,
	// so the body is always decoded by lire() (Go's transparent gzip is off
	// once this header is set).
	req.Header.Set("Accept-Encoding", "gzip, br")
	req.Header.Set("Accept-Language", langueNavigateur())
	req.Header.Del("Cookie")
	if v := cookiesPour(c.cookies, req.URL); v != "" {
		req.Header.Set("Cookie", v)
	}
}

func (c *chargeur) get(ctx context.Context, u string, entree bool) ([]byte, bundleFichier, error) {
	pu, err := url.Parse(u)
	if err != nil || pu.Scheme != "https" || !bundleHotes[pu.Hostname()] {
		return nil, bundleFichier{}, fmt.Errorf("adresse refusée : %s", u)
	}
	if entree {
		err = c.api.wait(ctx)
	} else {
		err = c.cdn.waitGap(ctx, gapCDN)
	}
	if err != nil {
		return nil, bundleFichier{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, bundleFichier{}, err
	}
	c.entetes(req)
	if entree {
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	} else {
		req.Header.Set("Accept", "*/*")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, bundleFichier{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, bundleFichier{}, &errHTTP{resp.StatusCode, u}
	}
	b, err := lireCorps(resp)
	if err != nil {
		return nil, bundleFichier{}, fmt.Errorf("%s : %w", path.Base(u), err)
	}
	if strings.HasSuffix(u, ".wasm") && !bytes.HasPrefix(b, []byte("\x00asm")) {
		return nil, bundleFichier{}, fmt.Errorf("WASM illisible (encodage %q) : %s", resp.Header.Get("Content-Encoding"), path.Base(u))
	}
	if len(b) > bundleMaxFichier {
		return nil, bundleFichier{}, fmt.Errorf("fichier trop gros : %s", path.Base(u))
	}
	return b, bundleFichier{ETag: resp.Header.Get("ETag"), Taille: int64(len(b))}, nil
}

// liens: the asset URLs a page or script references, on Snap's hosts.
func liens(base string, corps []byte) []string {
	bu, _ := url.Parse(base)
	var out []string
	add := func(s string) {
		u, err := url.Parse(s)
		if err != nil || u.Scheme != "https" || !bundleHotes[u.Hostname()] || strings.Contains(u.Path, "..") {
			return
		}
		u.RawQuery, u.Fragment = "", ""
		out = append(out, u.String())
	}
	for _, m := range reAsset.FindAll(corps, -1) {
		add(string(m))
	}
	if bu != nil {
		for _, m := range reRelatif.FindAllSubmatch(corps, -1) {
			if r, err := bu.Parse(string(m[1])); err == nil {
				add(r.String())
			}
		}
		if bu.Hostname() == "cf-st.sc-cdn.net" {
			for _, m := range reRelatifDw.FindAllSubmatch(corps, -1) {
				if r, err := bu.Parse(string(m[1])); err == nil {
					add(r.String())
				}
			}
		}
	}
	return out
}

// cheminLocal: <root>/<host>/<path>, snapcap's layout; never outside root.
func cheminLocal(root, u string) (string, bool) {
	pu, err := url.Parse(u)
	if err != nil || pu.Path == "" || pu.Path == "/" {
		return "", false
	}
	p := path.Clean("/" + pu.Path)
	if strings.Contains(p, "..") {
		return "", false
	}
	return filepath.Join(root, pu.Hostname(), filepath.FromSlash(p)), true
}

// bundleComplet: every file snapcap loads by name is there.
func bundleComplet(dir string) bool {
	for _, p := range bundleEpingles {
		l, ok := cheminLocal(dir, p)
		if !ok {
			return false
		}
		if st, err := os.Stat(l); err != nil || st.Size() == 0 {
			return false
		}
	}
	return true
}

// cookiesPour: the cookies a browser would send to u: https only, a host-
// only cookie to its exact host, a domain cookie (".snapchat.com") to it
// and its subdomains. Never to Snap's CDN on another domain.
func cookiesPour(cookies []map[string]any, u *url.URL) string {
	if u.Scheme != "https" {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	var parts []string
	for _, ck := range cookies {
		name, _ := ck["name"].(string)
		val, _ := ck["value"].(string)
		host, _ := ck["host"].(string)
		if name == "" || val == "" {
			continue
		}
		host = strings.ToLower(host)
		if dom, ok := strings.CutPrefix(host, "."); ok && !strings.HasPrefix(name, "__Host-") {
			if h != dom && !strings.HasSuffix(h, "."+dom) {
				continue
			}
		} else if h != strings.TrimPrefix(host, ".") {
			continue
		}
		parts = append(parts, name+"="+val)
	}
	return strings.Join(parts, "; ")
}

// langueNavigateur: like a browser's Accept-Language, from LANG.
func langueNavigateur() string {
	l := os.Getenv("LANG")
	l, _, _ = strings.Cut(l, ".")
	if len(l) >= 2 && l != "C" && l != "POSIX" {
		l = strings.ReplaceAll(l, "_", "-")
		lang := l[:2]
		if l != lang {
			return l + "," + lang + ";q=0.9,en;q=0.8"
		}
		return lang + ",en;q=0.8"
	}
	return "en-US,en;q=0.9"
}

// lireCorps reads a response body, decoded per Content-Encoding (br, gzip),
// at most bundleMaxFichier+1 bytes once decoded.
func lireCorps(resp *http.Response) ([]byte, error) {
	var r io.Reader = resp.Body
	switch strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding"))) {
	case "", "identity":
	case "br":
		r = brotli.NewReader(resp.Body)
	case "gzip", "x-gzip":
		z, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, err
		}
		defer z.Close()
		r = z
	default:
		return nil, fmt.Errorf("encodage inconnu %q", resp.Header.Get("Content-Encoding"))
	}
	return io.ReadAll(io.LimitReader(r, bundleMaxFichier+1))
}
