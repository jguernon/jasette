// jasette-hote — hosted Jasette servers, for people without an always-on
// computer: one jasette-serveur per person on a DigitalOcean droplet, at
// <nom>1234-srv.jasette.net (the same model as Ghosties, Jasette Kids hote/).
//
//   - POST https://hote.jasette.net/api/inscrire, then /api/verifier: a new
//     server once the person's e-mail is verified (inscription.go); the
//     answer carries a first pairing code, the desktop app pairs at once;
//   - POST /api/jumelage {adresse, cle}: another pairing code (one more device);
//   - GET /api/existe?nom=bob1234 → {"existe":true};
//   - TCP :47800 (sni.go): each connection goes, untouched, to the server
//     named in its TLS SNI (bob1234-srv.jasette.net). Each server keeps its own
//     certificate, pairing and fingerprint, as at home.
//
// DNS: only « A *.jasette.net → the droplet » at InMotion; jasette.net and www
// stay there. Servers live in <data>/serveurs/<nom>/ (JASETTE_DATA of that
// jasette-serveur); the list in <data>/serveurs.json. Each process is
// restarted if it stops; all stop with us. The administrator gets an e-mail
// for each new server (JASETTE_ADMIN_COURRIEL, set on the droplet only).
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

var journal = log.New(os.Stderr, "jasette-hote : ", log.LstdFlags)

func logf(f string, a ...any) { journal.Printf(f, a...) }

// Serveur: one person's hosted server.
type Serveur struct {
	Nom      string `json:"nom"` // « bob1234 »: the address is bob1234-srv.<domaine>
	Port     int    `json:"port"`
	PortMCP  int    `json:"port_mcp"`
	Cree     int64  `json:"cree"`
	Prenom   string `json:"prenom"`
	Courriel string `json:"courriel"`
	Langue   string `json:"langue"`
}

type Hote struct {
	data    string
	domaine string
	bin     string // the folder of jasette-serveur and its bridges
	max     int

	mu        sync.Mutex
	serveurs  map[string]*Serveur
	creations map[string][]time.Time  // address or e-mail → recent requests
	attente   map[string]*Inscription // request id → waiting person
	jour      []time.Time             // all recent creations
	ctx       context.Context
	fini      sync.WaitGroup
}

const (
	portServeurs = 50000 // jasette-serveur: 50000, 50002…; their MCP: 50001, 50003…
	suffixe      = "-srv"
)

var (
	reBase = regexp.MustCompile(`^[a-z]{2,16}$`)
	reNom  = regexp.MustCompile(`^[a-z]{2,16}[0-9]{4}$`)
)

func main() {
	data := flag.String("data", "/var/lib/jasette-hote", "le dossier des données")
	ecoute := flag.String("ecoute", "127.0.0.1:47700", "l'adresse HTTP locale (derrière Caddy)")
	ecouteTLS := flag.String("ecoute-tls", ":47800", "l'adresse des apps Jasette (aiguillage par SNI)")
	domaine := flag.String("domaine", "jasette.net", "le domaine")
	bin := flag.String("bin", "/opt/jasette", "le dossier de jasette-serveur et de ses ponts")
	max := flag.Int("max", 8, "le nombre maximal de serveurs (mémoire du droplet)")
	flag.Parse()

	ctx, arret := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer arret()
	h := &Hote{data: *data, domaine: *domaine, bin: *bin, max: *max,
		serveurs: map[string]*Serveur{}, creations: map[string][]time.Time{}, attente: map[string]*Inscription{}, ctx: ctx}
	if err := os.MkdirAll(filepath.Join(h.data, "serveurs"), 0o700); err != nil {
		logf("%v", err)
		os.Exit(1)
	}
	if b, err := os.ReadFile(h.liste()); err == nil {
		var l []*Serveur
		if err := json.Unmarshal(b, &l); err != nil {
			logf("serveurs.json illisible : %v", err)
			os.Exit(1)
		}
		for _, s := range l {
			h.serveurs[s.Nom] = s
		}
	}
	for _, s := range h.serveurs {
		h.lancer(s)
	}
	if err := h.aiguiller(*ecouteTLS); err != nil {
		logf("aiguillage TLS : %v", err)
		os.Exit(1)
	}
	srv := &http.Server{Addr: *ecoute, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		c, fin := context.WithTimeout(context.Background(), 3*time.Second)
		defer fin()
		_ = srv.Shutdown(c)
	}()
	logf("prêt : %d serveur(s), HTTP %s, apps %s", len(h.serveurs), *ecoute, *ecouteTLS)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logf("%v", err)
	}
	h.fini.Wait()
	logf("arrêt")
}

func (h *Hote) liste() string { return filepath.Join(h.data, "serveurs.json") }

func (h *Hote) dossier(s *Serveur) string { return filepath.Join(h.data, "serveurs", s.Nom) }

func (h *Hote) adresse(nom string) string { return nom + suffixe + "." + h.domaine }

func (h *Hote) enregistrer() error {
	l := make([]*Serveur, 0, len(h.serveurs))
	for _, s := range h.serveurs {
		l = append(l, s)
	}
	sort.Slice(l, func(a, b int) bool { return l[a].Nom < l[b].Nom })
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	tmp := h.liste() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, h.liste())
}

// environnement: that person's jasette-serveur sees only its own folder.
func (h *Hote) environnement(s *Serveur) []string {
	dir := h.dossier(s)
	return append(os.Environ(), "JASETTE_DATA="+dir, "HOME="+dir, "XDG_DATA_HOME="+dir, "XDG_CONFIG_HOME="+filepath.Join(dir, ".config"),
		"XDG_CACHE_HOME="+filepath.Join(dir, ".cache"))
}

// lancer: the person's jasette-serveur (only on 127.0.0.1), restarted when it stops.
func (h *Hote) lancer(s *Serveur) {
	h.fini.Add(1)
	go func() {
		defer h.fini.Done()
		attente := time.Second
		for h.ctx.Err() == nil {
			debut := time.Now()
			cmd := exec.CommandContext(h.ctx, filepath.Join(h.bin, "jasette-serveur"),
				"--ecoute", "127.0.0.1", "--port", fmt.Sprint(s.Port), "--mcp-port", fmt.Sprint(s.PortMCP), "--bin", h.bin)
			cmd.Env = h.environnement(s)
			cmd.Dir = h.dossier(s)
			cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
			cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM, Setpgid: true}
			cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
			cmd.WaitDelay = 15 * time.Second
			err := cmd.Run()
			if h.ctx.Err() != nil {
				return
			}
			logf("[%s] arrêté : %v", s.Nom, err)
			if time.Since(debut) > time.Minute {
				attente = time.Second
			} else if attente < time.Minute {
				attente *= 2
			}
			select {
			case <-h.ctx.Done():
				return
			case <-time.After(attente):
			}
		}
	}()
}

// codeJumelage: a pairing code (10 minutes, one device) from that person's
// server, and its verification code (what the app must see too).
func (h *Hote) codeJumelage(s *Serveur) (code, verification string, err error) {
	cmd := exec.Command(filepath.Join(h.bin, "jasette-serveur"), "--jumeler")
	cmd.Env = h.environnement(s)
	cmd.Dir = h.dossier(s)
	sortie, err := cmd.Output()
	if err != nil {
		return "", "", fmt.Errorf("--jumeler : %v", err)
	}
	for _, l := range strings.Split(string(sortie), "\n") {
		champ := func(prefixe string) string {
			if !strings.HasPrefix(l, prefixe) {
				return ""
			}
			_, v, _ := strings.Cut(l, ":")
			return strings.ReplaceAll(strings.TrimSpace(v), " ", "")
		}
		if v := champ("Code de jumelage"); v != "" {
			code = v
		}
		if v := champ("Vérification"); v != "" {
			verification = v
		}
	}
	if len(code) != 6 || len(verification) != 6 {
		return "", "", errors.New("code de jumelage introuvable")
	}
	return code, verification, nil
}

// ---- HTTP (behind Caddy, hote.<domaine>) ----

func (h *Hote) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	switch r.URL.Path {
	case "/api/inscrire":
		h.inscrire(w, r)
	case "/api/verifier":
		h.verifier(w, r)
	case "/api/jumelage":
		h.jumelage(w, r)
	case "/api/existe":
		h.existe(w, r)
	case "/api/etat":
		h.mu.Lock()
		plein := len(h.serveurs) >= h.max
		h.mu.Unlock()
		repondre(w, http.StatusOK, map[string]any{"ouvert": !plein, "domaine": h.domaine})
	default:
		http.NotFound(w, r)
	}
}

func repondre(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func clientDe(r *http.Request) string {
	if x := r.Header.Get("X-Forwarded-For"); x != "" {
		if a, err := netip.ParseAddr(strings.TrimSpace(strings.Split(x, ",")[0])); err == nil {
			a = a.Unmap()
			if a.Is6() {
				p, _ := a.Prefix(64) // one household = one /64
				return p.String()
			}
			return a.String()
		}
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

// nomDe: « bob1234 » from « bob1234 », « bob1234-srv » or « bob1234-srv.jasette.net ».
func (h *Hote) nomDe(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimSuffix(s, "."+h.domaine)
	return strings.TrimSuffix(s, suffixe)
}

func (h *Hote) existe(w http.ResponseWriter, r *http.Request) {
	nom := h.nomDe(r.URL.Query().Get("nom"))
	h.mu.Lock()
	_, ok := h.serveurs[nom]
	h.mu.Unlock()
	repondre(w, http.StatusOK, map[string]any{"existe": ok, "adresse": h.adresse(nom)})
}

// preparer: the person's folder and the SHA-256 of their key.
func (h *Hote) preparer(s *Serveur, cle string) error {
	dir := h.dossier(s)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	c := sha256.Sum256([]byte(cle))
	b, _ := json.Marshal(map[string]string{"cle_sha256": hex.EncodeToString(c[:]), "prenom": s.Prenom, "courriel": s.Courriel})
	return os.WriteFile(filepath.Join(dir, "hote.json"), b, 0o600)
}

func (h *Hote) cleValide(s *Serveur, cle string) bool {
	b, err := os.ReadFile(filepath.Join(h.dossier(s), "hote.json"))
	if err != nil {
		return false
	}
	var v struct {
		Cle string `json:"cle_sha256"`
	}
	if json.Unmarshal(b, &v) != nil || v.Cle == "" {
		return false
	}
	c := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(cle))))
	return hex.EncodeToString(c[:]) == v.Cle
}

// nouvelleCle: 20 random bytes, in groups easy to copy (XXXX-XXXX-…).
func nouvelleCle() (string, error) {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	s := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)
	var g []string
	for i := 0; i < len(s); i += 4 {
		g = append(g, s[i:min(i+4, len(s))])
	}
	return strings.Join(g, "-"), nil
}

func sansAccents(s string) string {
	r := strings.NewReplacer("à", "a", "â", "a", "ä", "a", "á", "a", "ç", "c", "é", "e", "è", "e", "ê", "e", "ë", "e",
		"î", "i", "ï", "i", "í", "i", "ô", "o", "ö", "o", "ó", "o", "ù", "u", "û", "u", "ü", "u", "ú", "u", "ÿ", "y", "ñ", "n",
		"À", "a", "Â", "a", "É", "e", "È", "e", "Ê", "e", "Î", "i", "Ô", "o", "Ù", "u", "Û", "u", "Ç", "c")
	return r.Replace(s)
}
