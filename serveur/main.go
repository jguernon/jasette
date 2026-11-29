// Jasette — the server.
//
// An always-on machine holds the sessions (Google Messages only allows
// one at a time) and the user's other devices connect to it. The
// server launches one bridge per service (jasette-pont,
// jasette-meta, jasette-ig, and if present jasette-wa, jasette-signal,
// jasette-x), as the interface does in local mode, and shares their
// JSON lines with the paired clients, over TLS.
//
// Usage:
//
//	jasette-serveur [--port 47800] [--ecoute ADRESSE] [--services google,messenger,instagram,whatsapp,signal,x,telegram,bluesky,discord,reddit,linkedin,slack,groupme,irc,matrix,mastodon,xmpp,zulip,snapchat] [--bin DOSSIER]
//	jasette-serveur --services imessage   macOS: iMessage only (never served unless named)
//	jasette-serveur --jumeler         shows a pairing code (10 minutes)
//	jasette-serveur --appareils       lists the paired devices
//	jasette-serveur --revoquer NOM    removes a device (disconnected at once)
//	jasette-serveur --empreinte       shows the certificate fingerprint
//	jasette-serveur --mcp ACTION      MCP connection for Claude: etat, ouvrir, fermer,
//	                                  regenerer, envoi-oui, envoi-non (mcp.go)
//	jasette-serveur --apercu URL      test: a link's preview (apercus.go)
//
// Data lives in <Jasette data>/serveur (JASETTE_DATA, otherwise
// ~/.local/share/jasette). Logs go to stderr; no token or cookie is
// ever written there. The protocol: PROTOCOLE.md.
package main

import (
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const portParDefaut = 47800

var journal = log.New(os.Stderr, "jasette-serveur : ", log.LstdFlags)

func logf(format string, args ...any) { journal.Printf(format, args...) }

func main() {
	port := flag.Int("port", portDefaut(), "port TCP d'écoute (TLS)")
	ecoute := flag.String("ecoute", "", "adresse d'écoute (défaut : toutes)")
	services := flag.String("services", servicesParDefaut(),
		"services à servir, séparés par des virgules (whatsapp, signal, x, telegram, bluesky, discord, reddit, linkedin, slack, groupme, irc, matrix, mastodon, xmpp, zulip, snapchat : omis sans leur binaire ; imessage : macOS seulement, jamais par défaut)")
	binDir := flag.String("bin", "", "dossier des ponts (défaut : à côté de jasette-serveur)")
	jumeler := flag.Bool("jumeler", false, "afficher un code de jumelage valable 10 minutes")
	appareils := flag.Bool("appareils", false, "lister les appareils jumelés")
	revoquerNom := flag.String("revoquer", "", "révoquer l'appareil de ce nom")
	empreinte := flag.Bool("empreinte", false, "afficher l'empreinte SHA-256 du certificat")
	mcpPort := flag.Int("mcp-port", portMCPDefaut(), "port HTTP du serveur MCP (s'il est ouvert)")
	mcpAction := flag.String("mcp", "", "connexion MCP : etat, ouvrir, fermer, regenerer, envoi-oui, envoi-non")
	apercu := flag.String("apercu", "", "essai : afficher l'aperçu (OpenGraph) d'une adresse")
	flag.Parse()

	switch {
	case *apercu != "":
		os.Exit(cmdApercu(*apercu))
	case *mcpAction != "":
		os.Exit(cmdMCP(*mcpAction, *mcpPort))
	case *jumeler:
		os.Exit(cmdJumeler())
	case *appareils:
		os.Exit(cmdAppareils())
	case *revoquerNom != "":
		os.Exit(cmdRevoquer(*revoquerNom))
	case *empreinte:
		_, fp, err := chargerCertificat()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println(fp)
		return
	}
	if err := lancerServeur(net.JoinHostPort(*ecoute, strconv.Itoa(*port)), *services, *binDir, *ecoute, *mcpPort); err != nil {
		logf("%v", err)
		os.Exit(1)
	}
}

func portDefaut() int {
	if p, err := strconv.Atoi(os.Getenv("JASETTE_SERVEUR_PORT")); err == nil && p > 0 {
		return p
	}
	return portParDefaut
}

func portMCPDefaut() int {
	if p, err := strconv.Atoi(os.Getenv("JASETTE_MCP_PORT")); err == nil && p > 0 {
		return p
	}
	return mcpPortParDefaut
}

func lancerServeur(adresse, services, binDir, hoteMCP string, portMCP int) error {
	cert, fp, err := chargerCertificat()
	if err != nil {
		return fmt.Errorf("certificat : %w", err)
	}
	srv := &Serveur{
		clients:   map[*Client]struct{}{},
		ponts:     map[string]*Pont{},
		empreinte: fp,
		depots:    depotsDir(),
		limiteur:  nouveauLimiteur(10, 10*time.Minute),
		marques:   chargerMarques(),
	}
	srv.interdit, _ = filepath.EvalSymlinks(serveurDir())
	for _, r := range []racine{{chemin: mediaDir()}, {chemin: dataDir(), mediasSeulement: true}} {
		_ = os.MkdirAll(r.chemin, 0o700)
		if reel, err := filepath.EvalSymlinks(r.chemin); err == nil {
			r.chemin = reel
			srv.racines = append(srv.racines, r)
		}
	}
	if reel, err := filepath.EvalSymlinks(srv.depots); err == nil {
		srv.depots = reel
	}

	for _, svc := range strings.Split(services, ",") {
		svc = strings.TrimSpace(svc)
		if svc == "" {
			continue
		}
		p, err := nouveauPont(srv, svc, binDir)
		if errors.Is(err, errAbsent) {
			logf("[%s] binaire absent : service omis", svc)
			continue
		}
		if errors.Is(err, errPlateforme) {
			logf("[%s] %v : service omis", svc, err)
			continue
		}
		if err != nil {
			logf("%v : service ignoré", err)
			continue
		}
		srv.ponts[svc] = p
	}
	if len(srv.ponts) == 0 {
		return fmt.Errorf("aucun pont à lancer")
	}

	config := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS13,
	}
	ln, err := tls.Listen("tcp", adresse, config)
	if err != nil {
		return err
	}
	logf("à l'écoute sur %s (TLS), empreinte %s", ln.Addr(), fp)
	logf("services : %s", strings.Join(srv.servicesTries(), ", "))

	for _, p := range srv.ponts {
		go p.boucle()
		go p.prechargeur()
	}
	srv.mcp = nouveauServiceMCP(srv, hoteMCP, portMCP)
	go srv.mcp.surveiller()
	go srv.surveillerRevocations()
	go srv.nettoyerDepots()

	for {
		conn, err := ln.Accept()
		if err != nil {
			logf("accept : %v", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go srv.servir(conn)
	}
}

func cmdJumeler() int {
	_, fp, err := chargerCertificat()
	if err != nil {
		fmt.Fprintln(os.Stderr, "certificat :", err)
		return 1
	}
	j, err := nouveauCode()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("Code de jumelage : %s %s\n", j.Code[:3], j.Code[3:])
	v := codeVerification(j.Code, fp)
	fmt.Printf("Vérification     : %s %s\n", v[:3], v[3:])
	fmt.Printf("Valable jusqu'à %s (un seul appareil).\n", time.Unix(j.Expire, 0).Format("15:04:05"))
	fmt.Println("Sur l'appareil, entrez le code ; il doit afficher le même code de vérification.")
	return 0
}

func cmdAppareils() int {
	liste, err := lireAppareils()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if len(liste) == 0 {
		fmt.Println("Aucun appareil jumelé.")
		return 0
	}
	for _, a := range liste {
		vu := "jamais"
		if a.Vu > 0 {
			vu = time.Unix(a.Vu, 0).Format("2006-01-02 15:04")
		}
		fmt.Printf("%-30s jumelé le %s, vu : %s\n", a.Nom, time.Unix(a.Cree, 0).Format("2006-01-02 15:04"), vu)
	}
	return 0
}

func cmdRevoquer(nom string) int {
	ok, err := revoquer(nom)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !ok {
		fmt.Fprintf(os.Stderr, "Aucun appareil nommé %q.\n", nom)
		return 1
	}
	fmt.Printf("Appareil %q révoqué.\n", nom)
	return 0
}
