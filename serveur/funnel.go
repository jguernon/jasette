package main

// « Sans Tailscale sur les autres appareils » (moins sécuritaire), from the
// server itself: `jasette-serveur --funnel etat|ouvrir|fermer`. For a server
// without the desktop app (the Mac that serves iMessage, launched by launchd);
// the desktop app on Linux does the same from Réglages > Serveur Jasette
// (src/funnel.rs), and both see the same state: Tailscale's own serve
// configuration, nothing is kept by Jasette.
//
// This machine's Tailscale forwards one Funnel port (443, 8443 or 10000) to
// the Jasette server as raw TCP with a PROXY v1 line (lireMandataire). TLS is
// still ended here (same pinned fingerprint), pairing and tokens protect it as
// before; but the port is open to the whole Internet, hence off by default.
//
// Everything goes through tailscaled's local API (/localapi/v0/status and
// /localapi/v0/serve-config), not the `tailscale` command: on macOS that
// command lives inside Tailscale.app, and `tailscale funnel --tcp=PORT off`
// (1.104) leaves the port marked « open to the Internet » for whatever is
// served there next. Writes carry the ETag read just before: a configuration
// changed meanwhile is refused rather than overwritten.
//   Linux: the Unix socket /var/run/tailscale/tailscaled.sock.
//   macOS (standalone Tailscale.app): 127.0.0.1:<port of /Library/Tailscale/ipnport>,
//   with the token of /Library/Tailscale/sameuserproof-<port> (readable by admins).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// portsFunnel: the ports Funnel serves when the tailnet says nothing else.
var portsFunnel = []int{443, 8443, 10000}

type apiTailscale struct {
	client *http.Client
	hote   string // the URL's host
	jeton  string // macOS: basic auth password
}

var errSansTailscale = errors.New("Tailscale n'est pas installé ou ne répond pas sur cette machine")

func ouvrirAPITailscale() (*apiTailscale, error) {
	if runtime.GOOS == "darwin" {
		cible, err := os.Readlink("/Library/Tailscale/ipnport")
		if err != nil {
			return nil, errors.New("Tailscale (l'app autonome de tailscale.com) n'est pas trouvé sur ce Mac ; la version de l'App Store n'est pas prise en charge")
		}
		port, err := strconv.Atoi(strings.TrimSpace(cible))
		if err != nil {
			return nil, errSansTailscale
		}
		jeton, err := os.ReadFile(filepath.Join("/Library/Tailscale", "sameuserproof-"+strconv.Itoa(port)))
		if err != nil {
			return nil, errors.New("le jeton de Tailscale (/Library/Tailscale/sameuserproof-*) n'est pas lisible : il faut un compte administrateur du Mac")
		}
		adresse := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
		return &apiTailscale{
			client: &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, "tcp", adresse)
				},
			}},
			hote:  "local-tailscaled.sock",
			jeton: strings.TrimSpace(string(jeton)),
		}, nil
	}
	for _, s := range []string{"/var/run/tailscale/tailscaled.sock", "/run/tailscale/tailscaled.sock"} {
		if _, err := os.Stat(s); err != nil {
			continue
		}
		sock := s
		return &apiTailscale{
			client: &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, "unix", sock)
				},
			}},
			hote: "local-tailscaled.sock",
		}, nil
	}
	return nil, errSansTailscale
}

// appel: one local API request; the body and the ETag of the answer.
func (a *apiTailscale) appel(methode, chemin string, corps []byte, etag string) ([]byte, string, error) {
	var lecteur io.Reader
	if corps != nil {
		lecteur = bytes.NewReader(corps)
	}
	req, err := http.NewRequest(methode, "http://"+a.hote+chemin, lecteur)
	if err != nil {
		return nil, "", err
	}
	if a.jeton != "" {
		req.SetBasicAuth("", a.jeton)
	}
	if corps != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("If-Match", etag)
	}
	rep, err := a.client.Do(req)
	if err != nil {
		return nil, "", errSansTailscale
	}
	defer rep.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(rep.Body, 4<<20))
	if rep.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0])
		if rep.StatusCode == http.StatusPreconditionFailed {
			msg = "la configuration de Tailscale a changé entre-temps ; réessayez"
		}
		return nil, "", fmt.Errorf("Tailscale : %s", msg)
	}
	return b, rep.Header.Get("Etag"), nil
}

// statutFunnel: this machine's `….ts.net` name and the ports Funnel may use,
// or why the option can't work.
func statutFunnel(statut []byte) (string, []int, error) {
	var s struct {
		BackendState string
		Self         struct {
			DNSName string
			CapMap  map[string]json.RawMessage
		}
	}
	if err := json.Unmarshal(statut, &s); err != nil {
		return "", nil, fmt.Errorf("Tailscale : %v", err)
	}
	if s.BackendState != "Running" {
		return "", nil, errors.New("Tailscale n'est pas connecté sur cette machine")
	}
	nom := strings.ToLower(strings.TrimSuffix(s.Self.DNSName, "."))
	permis := false
	var ports []int
	for k := range s.Self.CapMap {
		if k == "funnel" || strings.HasSuffix(k, "/cap/funnel") {
			permis = true
		}
		_, liste, ok := strings.Cut(k, "funnel-ports?ports=")
		if !ok {
			continue
		}
		for _, m := range strings.Split(liste, ",") {
			// A wide range: only its ends matter here.
			a, b, plage := strings.Cut(m, "-")
			for _, x := range []string{a, b} {
				if p, err := strconv.Atoi(strings.TrimSpace(x)); err == nil && p > 0 && p < 65536 {
					ports = append(ports, p)
				}
				if !plage {
					break
				}
			}
		}
	}
	if nom == "" || !permis {
		return "", nil, errors.New("Funnel n'est pas permis pour cette machine : activez HTTPS et Funnel dans la console d'administration Tailscale, puis réessayez")
	}
	if len(ports) == 0 {
		ports = append(ports, portsFunnel...)
	}
	sort.Ints(ports)
	return nom, ports, nil
}

// versServeur: does this TCP forward lead to the Jasette server here?
func versServeur(cible string, portServeur int) bool {
	c := strings.TrimPrefix(cible, "tcp://")
	p := strconv.Itoa(portServeur)
	return c == "127.0.0.1:"+p || c == "localhost:"+p
}

// configServe: a serve configuration as tailscaled gives it, kept whole
// (fields this code does not know are written back untouched).
type configServe map[string]json.RawMessage

func (c configServe) objet(cle string) map[string]json.RawMessage {
	m := map[string]json.RawMessage{}
	if v, ok := c[cle]; ok {
		_ = json.Unmarshal(v, &m)
	}
	return m
}

func (c configServe) poser(cle string, m map[string]json.RawMessage) {
	if len(m) == 0 {
		delete(c, cle)
		return
	}
	b, _ := json.Marshal(m)
	c[cle] = b
}

func cibleTCP(h json.RawMessage) string {
	var v struct{ TCPForward string }
	_ = json.Unmarshal(h, &v)
	return v.TCPForward
}

func ouvertFunnel(c configServe, nom string, port string) bool {
	var v bool
	_ = json.Unmarshal(c.objet("AllowFunnel")[nom+":"+port], &v)
	return v
}

// portActifFunnel: the Funnel port open to the Internet that leads here, or 0.
func portActifFunnel(c configServe, nom string, portServeur int) int {
	var ports []int
	for port, h := range c.objet("TCP") {
		if versServeur(cibleTCP(h), portServeur) && ouvertFunnel(c, nom, port) {
			if p, err := strconv.Atoi(port); err == nil {
				ports = append(ports, p)
			}
		}
	}
	if len(ports) == 0 {
		return 0
	}
	sort.Ints(ports)
	return ports[0]
}

// portPourFunnel: a port already forwarded here but only inside the tailnet
// (a half-done setup) is reused; otherwise the first permitted port Tailscale
// serves nothing on yet (never taken from another program's serve).
func portPourFunnel(c configServe, permis []int, portServeur int) int {
	tcp := c.objet("TCP")
	for _, p := range permis {
		if h, ok := tcp[strconv.Itoa(p)]; ok && versServeur(cibleTCP(h), portServeur) {
			return p
		}
	}
	for _, p := range permis {
		if _, pris := tcp[strconv.Itoa(p)]; !pris {
			return p
		}
	}
	return 0
}

// avecFunnel: the configuration with port forwarded here and open to the Internet.
func avecFunnel(c configServe, nom string, port, portServeur int) configServe {
	n := configServe{}
	for k, v := range c {
		n[k] = v
	}
	tcp := n.objet("TCP")
	tcp[strconv.Itoa(port)], _ = json.Marshal(map[string]any{"TCPForward": "127.0.0.1:" + strconv.Itoa(portServeur), "ProxyProtocol": 1})
	n.poser("TCP", tcp)
	ouverts := n.objet("AllowFunnel")
	ouverts[nom+":"+strconv.Itoa(port)] = json.RawMessage("true")
	n.poser("AllowFunnel", ouverts)
	return n
}

// sansFunnel: the configuration without what leads here (its TCP forwards and
// their « open to the Internet » marks); nil if nothing is ours.
func sansFunnel(c configServe, portServeur int) configServe {
	tcp := c.objet("TCP")
	var nous []string
	for port, h := range tcp {
		if versServeur(cibleTCP(h), portServeur) {
			nous = append(nous, port)
		}
	}
	if len(nous) == 0 {
		return nil
	}
	n := configServe{}
	for k, v := range c {
		n[k] = v
	}
	ouverts := n.objet("AllowFunnel")
	for _, p := range nous {
		delete(tcp, p)
		for k := range ouverts {
			if strings.HasSuffix(k, ":"+p) {
				delete(ouverts, k)
			}
		}
	}
	n.poser("TCP", tcp)
	n.poser("AllowFunnel", ouverts)
	return n
}

func lireServe(a *apiTailscale) (configServe, string, error) {
	b, etag, err := a.appel("GET", "/localapi/v0/serve-config", nil, "")
	if err != nil {
		return nil, "", err
	}
	c := configServe{}
	if t := bytes.TrimSpace(b); len(t) > 0 && !bytes.Equal(t, []byte("null")) {
		if err := json.Unmarshal(t, &c); err != nil {
			return nil, "", fmt.Errorf("Tailscale : %v", err)
		}
	}
	return c, etag, nil
}

func ecrireServe(a *apiTailscale, c configServe, etag string) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, _, err = a.appel("POST", "/localapi/v0/serve-config", b, etag)
	return err
}

// actionFunnel: etat, ouvrir or fermer; this machine's name and the open
// port (0: closed).
func actionFunnel(action string, portServeur int) (string, int, error) {
	a, err := ouvrirAPITailscale()
	if err != nil {
		return "", 0, err
	}
	statut, _, err := a.appel("GET", "/localapi/v0/status?peers=false", nil, "")
	if err != nil {
		return "", 0, err
	}
	nom, permis, err := statutFunnel(statut)
	if err != nil && action != "fermer" {
		return "", 0, err
	}
	c, etag, err := lireServe(a)
	if err != nil {
		return nom, 0, err
	}
	switch action {
	case "etat":
	case "ouvrir":
		if p := portActifFunnel(c, nom, portServeur); p != 0 {
			return nom, p, nil
		}
		p := portPourFunnel(c, permis, portServeur)
		if p == 0 {
			return nom, 0, errors.New("tous les ports de Funnel servent déjà à autre chose sur cette machine (voir : tailscale funnel status)")
		}
		if err := ecrireServe(a, avecFunnel(c, nom, p, portServeur), etag); err != nil {
			return nom, 0, err
		}
	case "fermer":
		if n := sansFunnel(c, portServeur); n != nil {
			if err := ecrireServe(a, n, etag); err != nil {
				return nom, 0, err
			}
		}
	default:
		return "", 0, fmt.Errorf("action inconnue : %s (etat, ouvrir, fermer)", action)
	}
	c, _, err = lireServe(a)
	if err != nil {
		return nom, 0, err
	}
	p := portActifFunnel(c, nom, portServeur)
	if action == "ouvrir" && p == 0 {
		return nom, 0, errors.New("Tailscale n'a pas ouvert le port")
	}
	if action == "fermer" && p != 0 {
		return nom, p, errors.New("Tailscale n'a pas fermé le port")
	}
	return nom, p, nil
}

func cmdFunnel(action string, portServeur int) int {
	nom, p, err := actionFunnel(action, portServeur)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if p == 0 {
		fmt.Println("Sans Tailscale sur les autres appareils : désactivé")
		return 0
	}
	adresse := nom
	if p != 443 {
		adresse = net.JoinHostPort(nom, strconv.Itoa(p))
	}
	fmt.Println("Sans Tailscale sur les autres appareils : ACTIVÉ (moins sécuritaire : le serveur est joignable depuis tout Internet)")
	fmt.Println("Adresse à entrer sur les autres appareils :", adresse)
	return 0
}
