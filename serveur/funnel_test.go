package main

import (
	"encoding/json"
	"testing"
)

// The serve configuration of a machine that already serves other things
// on 443 (HTTPS handlers), like the one that runs the MCP connectors.
const serveAutres = `{
 "TCP": {"443": {"HTTPS": true}},
 "Web": {"m.t.ts.net:443": {"Handlers": {"/": {"Proxy": "http://127.0.0.1:8765"}}}},
 "AllowFunnel": {"m.t.ts.net:443": true}
}`

func lireConfig(t *testing.T, s string) configServe {
	t.Helper()
	c := configServe{}
	if err := json.Unmarshal([]byte(s), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStatutFunnel(t *testing.T) {
	nom, ports, err := statutFunnel([]byte(`{"BackendState":"Running","Self":{"DNSName":"M.t.ts.net.","CapMap":{"funnel":null,"https://tailscale.com/cap/funnel-ports?ports=443,8443,10000":null}}}`))
	if err != nil || nom != "m.t.ts.net" || len(ports) != 3 || ports[1] != 8443 {
		t.Fatalf("%q %v %v", nom, ports, err)
	}
	if _, _, err := statutFunnel([]byte(`{"BackendState":"Running","Self":{"DNSName":"m.t.ts.net.","CapMap":{"https":null}}}`)); err == nil {
		t.Fatal("Funnel non permis accepté")
	}
	if _, _, err := statutFunnel([]byte(`{"BackendState":"Stopped"}`)); err == nil {
		t.Fatal("Tailscale arrêté accepté")
	}
	_, ports, _ = statutFunnel([]byte(`{"BackendState":"Running","Self":{"DNSName":"m.t.ts.net.","CapMap":{"funnel":null}}}`))
	if len(ports) != 3 || ports[0] != 443 {
		t.Fatalf("ports par défaut : %v", ports)
	}
}

func TestFunnelOuvrirFermerGardeLeReste(t *testing.T) {
	c := lireConfig(t, serveAutres)
	if p := portActifFunnel(c, "m.t.ts.net", 47800); p != 0 {
		t.Fatalf("actif au départ : %d", p)
	}
	p := portPourFunnel(c, portsFunnel, 47800)
	if p != 8443 {
		t.Fatalf("port choisi : %d (443 est pris)", p)
	}
	ouvert := avecFunnel(c, "m.t.ts.net", p, 47800)
	if got := portActifFunnel(ouvert, "m.t.ts.net", 47800); got != 8443 {
		t.Fatalf("après ouverture : %d", got)
	}
	var h struct {
		TCPForward    string
		ProxyProtocol int
	}
	_ = json.Unmarshal(ouvert.objet("TCP")["8443"], &h)
	if h.TCPForward != "127.0.0.1:47800" || h.ProxyProtocol != 1 {
		t.Fatalf("renvoi : %+v", h)
	}
	ferme := sansFunnel(ouvert, 47800)
	if ferme == nil || portActifFunnel(ferme, "m.t.ts.net", 47800) != 0 {
		t.Fatal("pas fermé")
	}
	// The other program's 443 is left exactly as it was.
	if _, ok := ferme.objet("TCP")["443"]; !ok || !ouvertFunnel(ferme, "m.t.ts.net", "443") || string(ferme["Web"]) != string(c["Web"]) {
		t.Fatalf("le reste a changé : %s", ferme)
	}
	if _, ok := ferme.objet("AllowFunnel")["m.t.ts.net:8443"]; ok {
		t.Fatal("la marque « ouvert à Internet » de 8443 est restée")
	}
	if sansFunnel(c, 47800) != nil {
		t.Fatal("rien à nous, mais une écriture")
	}
}

func TestFunnelConfigVide(t *testing.T) {
	c := configServe{}
	if p := portPourFunnel(c, portsFunnel, 47800); p != 443 {
		t.Fatalf("port choisi : %d", p)
	}
	ferme := sansFunnel(avecFunnel(c, "m.t.ts.net", 443, 47800), 47800)
	if len(ferme) != 0 {
		t.Fatalf("restes : %v", ferme)
	}
}

func TestFunnelReprendUnRenvoiSansFunnel(t *testing.T) {
	c := lireConfig(t, `{"TCP": {"443": {"HTTPS": true}, "10000": {"TCPForward": "127.0.0.1:47800"}}}`)
	if p := portPourFunnel(c, portsFunnel, 47800); p != 10000 {
		t.Fatalf("port choisi : %d", p)
	}
	if portActifFunnel(c, "m.t.ts.net", 47800) != 0 {
		t.Fatal("un renvoi limité au tailnet compté comme ouvert")
	}
}
