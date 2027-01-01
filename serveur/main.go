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
//	jasette-serveur [--port 47800] [--ecoute ADRESSE] [--services google,messenger,instagram,threads,whatsapp,signal,x,telegram,bluesky,discord,reddit,tiktok,linkedin,slack,groupme,irc,matrix,mastodon,xmpp,zulip,snapchat] [--bin DOSSIER]
//	jasette-serveur --services imessage   macOS: iMessage only (never served unless named)
//	jasette-serveur --services defaut,imessage   macOS: the default services and iMessage
//	jasette-serveur --jumeler         shows a pairing code (10 minutes)
//	jasette-serveur --appareils       lists the paired devices
//	jasette-serveur --revoquer NOM    removes a device (disconnected at once)
//	jasette-serveur --empreinte       shows the certificate fingerprint
//	jasette-serveur --mcp ACTION      MCP connection for Claude: etat, ouvrir, fermer,
//	                                  regenerer, envoi-oui, envoi-non (mcp.go)
//	jasette-serveur --apercu URL      test: a link's preview (apercus.go)
//	jasette-serveur --apns-cle KEY.p8 --apns-id KEYID --apns-equipe TEAMID
//	                                  installs the APNs key (iOS push, apns.go)
//	jasette-serveur --apns etat|retirer   APNs state / removes the key
//	jasette-serveur -demo [-donnees DOSSIER] [-demo-code 246810] [-demo-langue fr|en]
//	                                  demo server: simulated bridges (DEMO.md)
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
	"io"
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
		"services à servir, séparés par des virgules (threads, whatsapp, signal, x, telegram, bluesky, discord, reddit, tiktok, linkedin, slack, groupme, irc, matrix, mastodon, xmpp, zulip, snapchat : omis sans leur binaire ; imessage : macOS seulement, jamais par défaut ; defaut : ceux par défaut, p. ex. defaut,imessage)")
	binDir := flag.String("bin", "", "dossier des ponts (défaut : à côté de jasette-serveur)")
	jumeler := flag.Bool("jumeler", false, "afficher un code de jumelage valable 10 minutes")
	appareils := flag.Bool("appareils", false, "lister les appareils jumelés")
	revoquerNom := flag.String("revoquer", "", "révoquer l'appareil de ce nom")
	empreinte := flag.Bool("empreinte", false, "afficher l'empreinte SHA-256 du certificat")
	mcpPort := flag.Int("mcp-port", portMCPDefaut(), "port HTTP du serveur MCP (s'il est ouvert)")
	mcpAction := flag.String("mcp", "", "connexion MCP : etat, ouvrir, fermer, regenerer, envoi-oui, envoi-non")
	apercu := flag.String("apercu", "", "essai : afficher l'aperçu (OpenGraph) d'une adresse")
	apnsAction := flag.String("apns", "", "notifications push iOS : etat, retirer")
	apnsCle := flag.String("apns-cle", "", "installer la clé APNs (.p8) : copiée dans le dossier de données (0600), avec -apns-id et -apns-equipe")
	apnsID := flag.String("apns-id", "", "Key ID de la clé APNs (10 caractères)")
	apnsEquipe := flag.String("apns-equipe", "", "Team ID du compte développeur Apple (10 caractères)")
	apnsSujet := flag.String("apns-sujet", apnsSujetDefaut, "bundle id de l'app iOS (sujet APNs)")
	funnelAction := flag.String("funnel", "", "sans Tailscale sur les autres appareils (Tailscale Funnel, moins sécuritaire) : etat, ouvrir, fermer")
	couts := flag.Bool("couts", false, "coûts de l'IA (Claude ou Grok) par jour, en dollars US (ia-couts.jsonl)")
	demo := flag.Bool("demo", false, "mode démo : ponts simulés, conversations inventées, aucun accès réseau sortant (DEMO.md)")
	donnees := flag.String("donnees", "", "mode démo : dossier de données (défaut : <XDG data>/jasette-demo ; jamais celui de Jasette)")
	demoCodeFlag := flag.String("demo-code", codeDemoDefaut, "mode démo : code de jumelage permanent (6 chiffres)")
	demoLangue := flag.String("demo-langue", "fr", "mode démo : langue des conversations (fr ou en)")
	flag.Parse()

	if *demo {
		if err := preparerDemo(*donnees, *demoCodeFlag, *demoLangue); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		if *apercu != "" || *apnsCle != "" || *apnsAction != "" || *mcpAction != "" || *funnelAction != "" {
			fmt.Fprintln(os.Stderr, "mode démo : -apercu, -apns, -mcp et -funnel sont indisponibles (aucun accès réseau sortant)")
			os.Exit(2)
		}
		portDonne := false
		flag.Visit(func(f *flag.Flag) { portDonne = portDonne || f.Name == "port" })
		if !portDonne {
			*port = portDemo
		}
		*services = servicesDemoChaine()
	} else if *donnees != "" || *demoLangue != "fr" || *demoCodeFlag != codeDemoDefaut {
		fmt.Fprintln(os.Stderr, "-donnees, -demo-code et -demo-langue : seulement avec -demo")
		os.Exit(2)
	}

	switch {
	case *couts:
		os.Exit(cmdCouts())
	case *apercu != "":
		os.Exit(cmdApercu(*apercu))
	case *apnsCle != "" || *apnsAction != "":
		os.Exit(cmdAPNs(*apnsAction, *apnsCle, *apnsID, *apnsEquipe, *apnsSujet))
	case *mcpAction != "":
		os.Exit(cmdMCP(*mcpAction, *mcpPort))
	case *funnelAction != "":
		os.Exit(cmdFunnel(*funnelAction, *port))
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
	if modeDemo {
		// demo.go: the drawn files and the first marks, before the bridges.
		if err := demarrerDemo(); err != nil {
			return err
		}
	}
	srv := &Serveur{
		clients:   map[*Client]struct{}{},
		ponts:     map[string]*Pont{},
		empreinte: fp,
		depots:    depotsDir(),
		limiteur:  nouveauLimiteur(10, 10*time.Minute),
		marques:   chargerMarques(),
	}
	// iOS push (apns.go): ready before the bridges send anything.
	srv.push = nouveauPousseur(srv)
	srv.push.demarrer()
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

	for _, svc := range listeServices(services) {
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
		if !modeDemo {
			p.initClean()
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
	ln, err := net.Listen("tcp", adresse)
	if err != nil {
		return err
	}
	logf("à l'écoute sur %s (TLS), empreinte %s", ln.Addr(), fp)
	logf("services : %s", strings.Join(srv.servicesTries(), ", "))

	for _, p := range srv.ponts {
		go p.boucle()
		go p.prechargeur()
	}
	if !modeDemo {
		go srv.cleanLoop()
	}
	srv.mcp = nouveauServiceMCP(srv, hoteMCP, portMCP)
	if modeDemo {
		// No MCP in the demo (its tools would only read made-up messages).
		v := codeVerification(codeDemo, fp)
		logf("MODE DÉMO : données dans %s, aucun accès réseau sortant", dataDir())
		logf("MODE DÉMO : code de jumelage permanent %s %s (vérification %s %s)", codeDemo[:3], codeDemo[3:], v[:3], v[3:])
	} else {
		go srv.mcp.surveiller()
	}
	go srv.surveillerRevocations()
	go srv.nettoyerDepots()
	go srv.surveillerEcheances()

	for {
		conn, err := ln.Accept()
		if err != nil {
			logf("accept : %v", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go func() {
			c, err := lireMandataire(conn)
			if err != nil {
				_ = conn.Close()
				return
			}
			srv.servir(tls.Server(c, config))
		}()
	}
}

// connMandatee: a local connection whose real client address came in a
// PROXY line; `debut` holds the bytes already read to look for that line.
type connMandatee struct {
	net.Conn
	distant net.Addr
	debut   []byte
}

func (c *connMandatee) RemoteAddr() net.Addr { return c.distant }

func (c *connMandatee) Read(b []byte) (int, error) {
	if len(c.debut) > 0 {
		n := copy(b, c.debut)
		c.debut = c.debut[n:]
		return n, nil
	}
	return c.Conn.Read(b)
}

// lireMandataire: a connection from this machine may start with one PROXY
// protocol v1 line (« PROXY TCP4 <src> <dst> <sport> <dport>\r\n »), written
// before the TLS bytes by Tailscale Funnel's TCP forwarder (`tailscale funnel
// --proxy-protocol 1`, the « sans Tailscale » option of the desktop app).
// Its source becomes the connection's address, so that the attempt limiter
// (§3.1) counts per real client and not per « 127.0.0.1 ». A connection from
// elsewhere, or a local one that starts with TLS (the desktop app on this
// machine), is taken as is; a line that begins with « P » and is not a
// readable PROXY line is refused.
func lireMandataire(conn net.Conn) (net.Conn, error) {
	ip := net.ParseIP(hoteDe(conn.RemoteAddr()))
	if ip == nil || !ip.IsLoopback() {
		return conn, nil
	}
	_ = conn.SetReadDeadline(time.Now().Add(delaiAccueil))
	defer conn.SetReadDeadline(time.Time{})
	// Byte by byte: nothing of the TLS hello that follows may be swallowed.
	un := make([]byte, 1)
	if _, err := io.ReadFull(conn, un); err != nil {
		return nil, err
	}
	if un[0] != 'P' {
		// A TLS record (0x16): no line, the byte is handed back.
		return &connMandatee{Conn: conn, distant: conn.RemoteAddr(), debut: []byte{un[0]}}, nil
	}
	ligne := []byte{un[0]}
	for len(ligne) < 108 && un[0] != '\n' {
		if _, err := io.ReadFull(conn, un); err != nil {
			return nil, err
		}
		ligne = append(ligne, un[0])
	}
	champs := strings.Fields(string(ligne))
	if len(champs) != 6 || champs[0] != "PROXY" || !strings.HasSuffix(string(ligne), "\r\n") {
		return nil, errors.New("ligne PROXY attendue")
	}
	src := net.ParseIP(champs[2])
	port, err := strconv.Atoi(champs[4])
	if src == nil || err != nil {
		return nil, errors.New("ligne PROXY illisible")
	}
	return &connMandatee{Conn: conn, distant: &net.TCPAddr{IP: src, Port: port}}, nil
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
	purgerJetonsAPNs()
	fmt.Printf("Appareil %q révoqué.\n", nom)
	return 0
}
