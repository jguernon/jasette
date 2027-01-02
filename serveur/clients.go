// Clients: TLS connection, pairing or authentication, then exchange of
// JSON lines (commands to bridges, events, files, ping).
// Frame details are in PROTOCOLE.md.
package main

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	tailleLigneMax  = 4 << 20   // one frame, file chunks included
	tailleDepotMax  = 200 << 20 // one uploaded file
	tailleMorceau   = 192 << 10 // file chunk sent (before base64)
	intervallePing  = 25 * time.Second
	delaiSilence    = 90 * time.Second // with nothing received: client lost
	delaiAccueil    = 20 * time.Second // TLS handshake + auth/pairing
	dureeDepots     = time.Hour
	getsSimultanes  = 2
	depotsSimultane = 8
)

type racine struct {
	chemin          string
	mediasSeulement bool // in the data folder: only images, sounds, videos, PDFs
}

type Serveur struct {
	sms     relaisSMS // guarded by mu
	mu      sync.Mutex
	clients map[*Client]struct{}
	ponts   map[string]*Pont
	marques Marques // under mu; see marques.go

	empreinte string
	racines   []racine
	interdit  string // the server's own folder: never served
	depots    string
	limiteur  *Limiteur
	mcp       *ServiceMCP // the MCP server (mcp.go)
	push      *Pousseur   // iOS push notifications (apns.go); nil in tests

	// Under mu: the bridge each file announced by `media` comes from (trace).
	origines map[string]string
}

type Client struct {
	callEndpoint string                // server-assigned per TLS connection, under srv.mu
	smsAbonne    bool                  // under srv.mu
	deposesMMS   map[string]fichierMMS // reader only
	lecturesMMS  map[string]fichierMMS // under srv.mu
	srv          *Serveur
	conn         net.Conn // *tls.Conn; another connection in tests
	nom          string
	hachage      string
	adresse      string

	// The send queues (envoi.go): evs and reponses go before fichiers.
	evs      chan []byte // broadcast events: never blocking
	reponses chan envoi  // replies to this client only: blocking
	fichiers chan envoi  // file chunks: blocking, rate-capped
	fini     chan struct{}
	unique   sync.Once

	filesGets                  // pending `get`s (envoi.go)
	depots    map[int64]*depot // read and written by the reader goroutine only
}

type depot struct {
	f      *os.File
	chemin string
	taille int64
	// contact: a custom contact photo (`"garder":"contact"`).
	contact bool
}

// ---- Broadcast ----

// diffuserVerrouille sends a frame to all clients (under srv.mu).
// A client too slow to keep up is disconnected; it will reconnect.
func (s *Serveur) diffuserVerrouille(trame []byte) {
	for c := range s.clients {
		select {
		case c.evs <- trame:
		default:
			logf("client %q trop lent, débranché", c.nom)
			c.fermer()
		}
	}
}

// inscrire adds a client and replays the marks to it, then each bridge's
// state, with no gap or duplicate relative to the broadcast.
func (s *Serveur) inscrire(c *Client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.evs <- trameMarques(s.marques, nil, "")
	for _, svc := range s.servicesTries() {
		for _, t := range s.ponts[svc].rejeu() {
			c.evs <- t
		}
	}
	s.clients[c] = struct{}{}
}

func (s *Serveur) rejouer(c *Client, svc string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if svc == "sms" && !modeDemo {
		s.abonnerSMS(c)
		return
	}
	if p := s.ponts[svc]; p != nil {
		for _, t := range p.rejeu() {
			select {
			case c.evs <- t:
			default:
			}
		}
	}
}

func (s *Serveur) desinscrire(c *Client) {
	s.mu.Lock()
	delete(s.clients, c)
	if s.sms.tel == c {
		s.arreterSMS(false)
	}
	s.mu.Unlock()
}

func (s *Serveur) servicesTries() []string {
	var r []string
	for _, svc := range ordreServices {
		if s.ponts[svc] != nil {
			r = append(r, svc)
		}
	}
	return r
}

// surveillerRevocations disconnects devices removed from appareils.json
// (by --revoquer, while the server is running).
func (s *Serveur) surveillerRevocations() {
	var vu time.Time
	for range time.Tick(3 * time.Second) {
		st, err := os.Stat(appareilsPath())
		var mod time.Time
		if err == nil {
			mod = st.ModTime()
		}
		if mod.Equal(vu) {
			continue
		}
		vu = mod
		liste, err := lireAppareils()
		if err != nil {
			continue
		}
		valides := map[string]bool{}
		for _, a := range liste {
			valides[a.Hachage] = true
		}
		s.push.purger(valides)
		s.mu.Lock()
		for c := range s.clients {
			if !valides[c.hachage] {
				logf("appareil %q révoqué : débranché", c.nom)
				c.fermer()
			}
		}
		s.mu.Unlock()
	}
}

// nettoyerDepots deletes uploads older than an hour.
func (s *Serveur) nettoyerDepots() {
	for {
		entrees, _ := os.ReadDir(s.depots)
		for _, e := range entrees {
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > dureeDepots {
				_ = os.RemoveAll(filepath.Join(s.depots, e.Name()))
			}
		}
		time.Sleep(10 * time.Minute)
	}
}

// ---- Accepting a connection ----

type accueil struct {
	Jumeler *struct {
		Nom    string `json:"nom"`
		Nonce  string `json:"nonce"`
		Preuve string `json:"preuve"`
	} `json:"jumeler"`
	Auth *struct {
		Jeton string `json:"jeton"`
	} `json:"auth"`
}

func (s *Serveur) servir(brute net.Conn) {
	conn := brute.(*tls.Conn)
	adresse := hoteDe(brute.RemoteAddr())
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(delaiAccueil))
	if err := conn.Handshake(); err != nil {
		return
	}
	lu := bufio.NewReaderSize(conn, 64<<10)

	nonce := aleatoire(32)
	if ecrireJSON(conn, map[string]any{"jasette": "serveur", "version": 1, "nonce": nonce}) != nil {
		return
	}
	ligne, err := lireLigne(lu, 64<<10)
	if err != nil {
		return
	}
	var a accueil
	if json.Unmarshal(ligne, &a) != nil {
		_ = ecrireJSON(conn, map[string]any{"erreur": "trame", "texte": "trame illisible"})
		return
	}
	switch {
	case a.Jumeler != nil:
		if !s.limiteur.permis("j" + adresse) {
			logf("jumelage refusé pour %s : trop d'essais", adresse)
			_ = ecrireJSON(conn, map[string]any{"erreur": "limite", "texte": "trop d'essais, réessayez dans quelques minutes"})
			return
		}
		srvPreuve, err := verifierJumelage(s.empreinte, nonce, a.Jumeler.Nonce, a.Jumeler.Preuve)
		if err != nil || len(a.Jumeler.Nonce) < 16 {
			logf("jumelage raté depuis %s", adresse)
			time.Sleep(time.Second)
			_ = ecrireJSON(conn, map[string]any{"erreur": "code", "texte": errCode.Error()})
			return
		}
		jeton, nom, err := nouvelAppareil(a.Jumeler.Nom)
		if err != nil {
			logf("jumelage : %v", err)
			_ = ecrireJSON(conn, map[string]any{"erreur": "interne", "texte": "impossible d'enregistrer l'appareil"})
			return
		}
		logf("appareil %q jumelé depuis %s", nom, adresse)
		_ = ecrireJSON(conn, map[string]any{"jumele": map[string]any{
			"jeton": jeton, "nom": nom, "preuve": hex.EncodeToString(srvPreuve),
		}})
		return
	case a.Auth != nil:
		if !s.limiteur.permis("a" + adresse) {
			_ = ecrireJSON(conn, map[string]any{"erreur": "limite", "texte": "trop d'essais"})
			return
		}
		nom, ok := authentifier(a.Auth.Jeton)
		if !ok {
			logf("jeton refusé depuis %s", adresse)
			time.Sleep(time.Second)
			_ = ecrireJSON(conn, map[string]any{"erreur": "jeton", "texte": "appareil inconnu ou révoqué : jumelez-le de nouveau"})
			return
		}
		s.limiteur.oublier("a" + adresse)
		c := nouveauClient(s, conn, nom, hacherJeton(a.Auth.Jeton), adresse)
		reglerTampon(conn)
		services := s.servicesTries()
		if !modeDemo {
			services = append(services, "sms")
		}
		if ecrireJSON(conn, map[string]any{"auth": "ok", "nom": nom, "services": services}) != nil {
			return
		}
		_ = conn.SetDeadline(time.Time{})
		c.boucle(lu)
	default:
		_ = ecrireJSON(conn, map[string]any{"erreur": "trame", "texte": "attendu : jumeler ou auth"})
	}
}

func nouveauClient(s *Serveur, conn net.Conn, nom, hachage, adresse string) *Client {
	c := &Client{
		srv: s, conn: conn, nom: nom, hachage: hachage, adresse: adresse,
		evs: make(chan []byte, 8192), reponses: make(chan envoi, 256), fichiers: make(chan envoi, 2),
		fini: make(chan struct{}), depots: map[int64]*depot{},
	}
	c.signalGets = make(chan struct{}, 1)
	return c
}

func (c *Client) fermer() {
	c.unique.Do(func() {
		close(c.fini)
		_ = c.conn.Close()
	})
}

func (c *Client) boucle(lu *bufio.Reader) {
	logf("appareil %q branché depuis %s", c.nom, c.adresse)
	c.srv.inscrire(c)
	c.srv.push.appareilBranche(c.hachage)
	go c.ecrivain()
	for range getsSimultanes {
		go c.ouvrierGets()
	}
	defer func() {
		c.srv.desinscrire(c)
		c.fermer()
		for _, d := range c.depots {
			_ = d.f.Close()
			_ = os.RemoveAll(filepath.Dir(d.chemin))
		}
		logf("appareil %q débranché", c.nom)
	}()
	for {
		_ = c.conn.SetReadDeadline(time.Now().Add(delaiSilence))
		ligne, err := lireLigne(lu, tailleLigneMax)
		if err != nil {
			return
		}
		if len(ligne) > 0 {
			c.trame(ligne)
		}
	}
}

// envoyerA: a reply for this client only (blocks if its queue is full).
func (c *Client) envoyerA(v any) {
	t, err := json.Marshal(v)
	if err != nil {
		return
	}
	select {
	case c.reponses <- envoi{t, "réponses"}:
	case <-c.fini:
	}
}

type trame struct {
	Telephone json.RawMessage `json:"sms_phone"`
	Svc       string          `json:"svc"`
	Cmd       json.RawMessage `json:"cmd"`
	Ping      json.RawMessage `json:"ping"`
	Pong      json.RawMessage `json:"pong"`
	Rejouer   string          `json:"rejouer"`
	Marques   json.RawMessage `json:"marques"`
	Mcp       *struct {
		ID     int64  `json:"id"`
		Action string `json:"action"`
		Envoi  *bool  `json:"envoi"`
	} `json:"mcp"`
	// « Continuité de conversation » (contexte.go).
	Contexte json.RawMessage `json:"contexte"`
	Apercu   *struct {
		ID  int64  `json:"id"`
		URL string `json:"url"`
	} `json:"apercu"`
	// An iOS device's APNs registration (apns.go, PROTOCOLE.md §11).
	Apns *struct {
		Jeton  string `json:"jeton"`
		Env    string `json:"env"`
		Langue string `json:"langue"`
	} `json:"apns"`
	Get *struct {
		ID     int64  `json:"id"`
		Chemin string `json:"chemin"`
		Sha256 string `json:"sha256"`
	} `json:"get"`
	Put *struct {
		ID      int64  `json:"id"`
		Nom     string `json:"nom"`
		Donnees string `json:"donnees"`
		Fin     bool   `json:"fin"`
		// Garder: "contact" for a custom contact photo (kept under
		// <media>/contacts, not deleted after an hour).
		Garder string `json:"garder"`
	} `json:"put"`
}

func (c *Client) trame(ligne []byte) {
	var t trame
	if err := json.Unmarshal(ligne, &t); err != nil {
		return
	}
	switch {
	case t.Telephone != nil && !modeDemo:
		c.telephoneSMS(t.Telephone)
	case t.Cmd != nil:
		c.commande(t.Svc, t.Cmd)
	case t.Ping != nil:
		c.envoyerA(map[string]json.RawMessage{"pong": t.Ping})
	case t.Pong != nil:
		// sign of life: the read deadline is already pushed back
	case t.Marques != nil:
		c.srv.recevoirMarques(c, t.Marques)
	case t.Mcp != nil:
		m := *t.Mcp
		go c.trameMCP(m.ID, m.Action, m.Envoi)
	case t.Contexte != nil:
		go c.trameContexte(t.Contexte)
	case t.Apercu != nil:
		a := *t.Apercu
		go c.trameApercu(a.ID, a.URL)
	case t.Apns != nil:
		a := *t.Apns
		go c.trameAPNs(a.Jeton, a.Env, a.Langue)
	case t.Rejouer != "":
		c.srv.rejouer(c, t.Rejouer)
	case t.Get != nil:
		// Queued, without blocking reading: a command (`send`…) must
		// never wait behind files.
		c.demanderGet(t.Get.ID, t.Get.Chemin, t.Get.Sha256)
	case t.Put != nil:
		c.deposer(t.Put.ID, t.Put.Nom, t.Put.Donnees, t.Put.Fin, t.Put.Garder)
	}
}

func (c *Client) erreurSvc(svc, texte string) {
	ev, _ := json.Marshal(map[string]string{"ev": "error", "where": "serveur", "text": texte})
	c.envoyerA(json.RawMessage(emballer(svc, ev)))
}

func (c *Client) commande(svc string, brute json.RawMessage) {
	if svc == "sms" && !modeDemo {
		c.commandeSMS(brute)
		return
	}
	p := c.srv.ponts[svc]
	if p == nil {
		c.erreurSvc(svc, "service non offert par ce serveur : "+svc)
		return
	}
	var tete struct {
		Cmd    string          `json:"cmd"`
		Path   string          `json:"path"`
		Conv   string          `json:"conv"`
		Before json.RawMessage `json:"before"`
		Count  int             `json:"count"`
		Media  string          `json:"media_id"`
		Photo  string          `json:"photo"`
	}
	if json.Unmarshal(brute, &tete) != nil {
		return
	}
	switch tete.Cmd {
	case "call":
		// Never trust a caller-supplied device ID. It would allow one paired
		// device to take over the media session of another.
		if (svc != "matrix" && svc != "xmpp" && svc != "telegram" && svc != "signal") || len(brute) > 96<<10 {
			return
		}
		var call map[string]any
		if json.Unmarshal(brute, &call) != nil {
			return
		}
		c.srv.mu.Lock()
		if c.callEndpoint == "" {
			c.callEndpoint = rand.Text()
		}
		call["endpoint"] = c.callEndpoint
		c.srv.mu.Unlock()
		brute, _ = json.Marshal(call)
	case "auto_clean":
		p.configureClean(c, brute, time.Now().UnixMilli())
		return
	case "auto_clean_run":
		c.erreurSvc(svc, "commande réservée au serveur")
		return
	case "messages":
		if tete.Conv == "" {
			break
		}
		ancien := len(tete.Before) > 0 && string(tete.Before) != `""` && string(tete.Before) != "null"
		if !ancien {
			// Immediate reply from the cache, to this client only, before
			// the bridge's (same queue: order is guaranteed).
			if t := p.cache.reponse(tete.Conv, tete.Count); t != nil {
				select {
				case c.evs <- emballer(svc, t):
				default:
				}
			}
		}
		c.srv.mu.Lock()
		if ancien {
			p.noterDemande(cleAncien(tete.Conv))
		} else {
			p.noterDemande(tete.Conv)
		}
		c.srv.mu.Unlock()
	case "download":
		// The `media` reply will come back to this device only (envoi.go).
		c.srv.mu.Lock()
		p.noterTelechargement(tete.Media, c.hachage)
		c.srv.mu.Unlock()
	case "quit":
		// The bridge belongs to the server: a client leaving doesn't stop it.
		return
	case "send_media", "create_group", "set_group_photo":
		// The bridge will read this file: only what a client uploaded.
		if texte := refusDepot(c.srv.depots, tete.Cmd, tete.Path, tete.Photo); texte != "" {
			c.erreurSvc(svc, texte)
			return
		}
	}
	if err := p.envoyer(compacter(brute)); err != nil {
		c.erreurSvc(svc, err.Error())
	}
}

// refusDepot: the refusal text when a command names a file the bridge
// would read that is not an upload (under `depots`), or "".
// send_media and set_group_photo always name one; create_group only
// with a photo.
func refusDepot(depots, cmd, path, photo string) string {
	switch cmd {
	case "send_media":
		if !sousRacine(depots, path) {
			return "send_media : téléversez d'abord le fichier (put)"
		}
	case "create_group":
		if photo != "" && !sousRacine(depots, photo) {
			return "create_group : téléversez d'abord la photo (put)"
		}
	case "set_group_photo":
		if !sousRacine(depots, photo) {
			return "set_group_photo : téléversez d'abord la photo (put)"
		}
	}
	return ""
}

// compacter: a single line, whatever the client sent.
func compacter(b []byte) []byte {
	var v any
	if json.Unmarshal(b, &v) != nil {
		return b
	}
	out, _ := json.Marshal(v)
	return out
}

// ---- Files ----

var extensionsMedias = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".heic": true, ".bmp": true,
	".mp4": true, ".mov": true, ".webm": true, ".3gp": true, ".mkv": true,
	".mp3": true, ".m4a": true, ".aac": true, ".ogg": true, ".opus": true, ".amr": true, ".wav": true,
	".pdf": true, ".vcf": true,
}

// cheminPermis: the real path (links resolved) of a file that may be
// served, or an error. Only under the media and data roots, never the
// server folder, and in the data folder only media
// files.
func (s *Serveur) cheminPermis(demande string) (string, error) {
	refus := errors.New("chemin refusé")
	if demande == "" || !filepath.IsAbs(demande) || strings.ContainsRune(demande, 0) {
		return "", refus
	}
	for _, morceau := range strings.Split(demande, "/") {
		if morceau == ".." {
			return "", refus
		}
	}
	reel, err := filepath.EvalSymlinks(filepath.Clean(demande))
	if err != nil {
		return "", errors.New("fichier introuvable")
	}
	if s.interdit != "" && sousRacine(s.interdit, reel) {
		return "", refus
	}
	for _, r := range s.racines {
		if !sousRacine(r.chemin, reel) {
			continue
		}
		if r.mediasSeulement && !extensionsMedias[strings.ToLower(filepath.Ext(reel))] {
			continue
		}
		return reel, nil
	}
	return "", refus
}

// sousRacine: is `chemin` (already cleaned, links resolved if possible)
// strictly under `racine`?
func sousRacine(racine, chemin string) bool {
	if racine == "" || chemin == "" || !filepath.IsAbs(chemin) {
		return false
	}
	if r, err := filepath.EvalSymlinks(chemin); err == nil {
		chemin = r
	}
	rel, err := filepath.Rel(racine, filepath.Clean(chemin))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, "../") || filepath.IsAbs(rel) {
		return false
	}
	return true
}

func (c *Client) servirFichier(id int64, demande, shaConnu string) {
	echec := func(texte string) {
		c.envoyerA(map[string]any{"fichier": map[string]any{"id": id, "erreur": texte, "fin": true}})
	}
	reel, err := c.srv.cheminPermis(demande)
	if err != nil && c.lectureMMS(demande) {
		reel, err = demande, nil
	}
	if err != nil {
		echec(err.Error())
		return
	}
	// O_NOFOLLOW: the last element can't become a link in the meantime.
	f, err := os.OpenFile(reel, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		echec("fichier illisible")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		echec("pas un fichier")
		return
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		echec("fichier illisible")
		return
	}
	somme := hex.EncodeToString(h.Sum(nil))
	if shaConnu != "" && strings.EqualFold(shaConnu, somme) {
		c.envoyerA(map[string]any{"fichier": map[string]any{"id": id, "inchange": true, "taille": st.Size(), "sha256": somme, "fin": true}})
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		echec("fichier illisible")
		return
	}
	sorte := c.srv.origine(demande)
	buf := make([]byte, tailleMorceau)
	premier := true
	for {
		n, err := io.ReadFull(f, buf)
		fin := err != nil
		if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			echec("lecture interrompue")
			return
		}
		m := map[string]any{"id": id, "donnees": base64.StdEncoding.EncodeToString(buf[:n]), "fin": fin}
		if premier {
			m["taille"], m["sha256"] = st.Size(), somme
			premier = false
		}
		t, _ := json.Marshal(map[string]any{"fichier": m})
		if !c.envoyerFichier(t, sorte) || fin {
			return
		}
		select {
		case <-c.fini:
			return
		default:
		}
	}
}

func (c *Client) deposer(id int64, nom, donnees string, fin bool, garder string) {
	echec := func(texte string) {
		if d := c.depots[id]; d != nil {
			_ = d.f.Close()
			_ = os.RemoveAll(filepath.Dir(d.chemin))
			delete(c.depots, id)
		}
		c.envoyerA(map[string]any{"depose": map[string]any{"id": id, "erreur": texte}})
	}
	d := c.depots[id]
	if d == nil {
		if len(c.depots) >= depotsSimultane {
			echec("trop de téléversements en même temps")
			return
		}
		dossier := filepath.Join(c.srv.depots, hex.EncodeToString([]byte(aleatoireBrut(12))))
		if err := os.MkdirAll(dossier, 0o700); err != nil {
			echec("dossier de dépôt impossible")
			return
		}
		chemin := filepath.Join(dossier, nomDeFichier(nom))
		f, err := os.OpenFile(chemin, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			echec("fichier de dépôt impossible")
			return
		}
		d = &depot{f: f, chemin: chemin, contact: garder == "contact"}
		c.depots[id] = d
	}
	brut, err := base64.StdEncoding.DecodeString(donnees)
	if err != nil {
		echec("base64 illisible")
		return
	}
	d.taille += int64(len(brut))
	if d.taille > tailleDepotMax {
		echec("fichier trop gros")
		return
	}
	if _, err := d.f.Write(brut); err != nil {
		echec("écriture impossible")
		return
	}
	if fin {
		if err := d.f.Close(); err != nil {
			echec("écriture impossible")
			return
		}
		delete(c.depots, id)
		if d.contact {
			// A custom contact photo: kept for good, under the media folder.
			garde, err := garderPhotoContact(d.chemin)
			if err != nil {
				c.envoyerA(map[string]any{"depose": map[string]any{"id": id, "erreur": err.Error()}})
				return
			}
			c.envoyerA(map[string]any{"depose": map[string]any{"id": id, "chemin": garde, "taille": d.taille}})
			return
		}
		noterMMS(&c.deposesMMS, d.chemin, d.taille)
		c.envoyerA(map[string]any{"depose": map[string]any{"id": id, "chemin": d.chemin, "taille": d.taille}})
	}
}

func nomDeFichier(nom string) string {
	nom = filepath.Base(strings.ReplaceAll(nom, "\\", "/"))
	nom = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '/' {
			return '_'
		}
		return r
	}, nom)
	nom = strings.TrimLeft(nom, ".")
	if nom == "" {
		nom = "fichier"
	}
	if len(nom) > 120 {
		nom = nom[len(nom)-120:]
	}
	return nom
}

// ---- Utilities ----

func lireLigne(lu *bufio.Reader, max int) ([]byte, error) {
	var ligne []byte
	for {
		morceau, estPrefixe, err := lu.ReadLine()
		if err != nil {
			return nil, err
		}
		ligne = append(ligne, morceau...)
		if len(ligne) > max {
			return nil, errors.New("trame trop longue")
		}
		if !estPrefixe {
			return ligne, nil
		}
	}
}

func ecrireJSON(w io.Writer, v any) error {
	t, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(t, '\n'))
	return err
}

func aleatoireBrut(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return string(b)
}

func aleatoire(n int) string { return base64.StdEncoding.EncodeToString([]byte(aleatoireBrut(n))) }

func hoteDe(a net.Addr) string {
	if h, _, err := net.SplitHostPort(a.String()); err == nil {
		return h
	}
	return a.String()
}

// ---- Attempt limiter (anti brute force) ----

// Limiteur: at most `max` attempts per key (address) over a sliding window.
type Limiteur struct {
	mu      sync.Mutex
	max     int
	fenetre time.Duration
	essais  map[string][]time.Time
}

func nouveauLimiteur(max int, fenetre time.Duration) *Limiteur {
	return &Limiteur{max: max, fenetre: fenetre, essais: map[string][]time.Time{}}
}

func (l *Limiteur) permis(cle string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	garde := l.essais[cle][:0]
	for _, t := range l.essais[cle] {
		if now.Sub(t) < l.fenetre {
			garde = append(garde, t)
		}
	}
	if len(garde) >= l.max {
		l.essais[cle] = garde
		return false
	}
	l.essais[cle] = append(garde, now)
	if len(l.essais) > 10000 { // cleanup
		for k, v := range l.essais {
			if len(v) == 0 || now.Sub(v[len(v)-1]) > l.fenetre {
				delete(l.essais, k)
			}
		}
	}
	return true
}

// depasse: has the key already used up its attempts (without counting one)?
func (l *Limiteur) depasse(cle string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, t := range l.essais[cle] {
		if time.Since(t) < l.fenetre {
			n++
		}
	}
	return n >= l.max
}

func (l *Limiteur) oublier(cle string) {
	l.mu.Lock()
	delete(l.essais, cle)
	l.mu.Unlock()
}
