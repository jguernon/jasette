package main

// Creating a hosted server: the desktop app's form (first name, e-mail), a
// 6-digit code e-mailed to the person (through the relay), then the server
// once the code matches, with a first pairing code: the app pairs at once.
//   POST /api/inscrire {"prenom":"Bob","courriel":"bob@example.com","langue":"fr"}
//        → {"demande":"<id>"}
//   POST /api/verifier {"demande":"<id>","code":"123456"}
//        → {"nom":"bob1234","adresse":"bob1234-srv.jasette.net","cle":"XXXX-…",
//           "jumelage":"123456","verification":"654321"}
//   POST /api/jumelage {"adresse":"bob1234-srv.jasette.net","cle":"XXXX-…"}
//        → {"jumelage":"123456","verification":"654321"} (one more device)
// At most 3 requests per address and 3 per e-mail per day, 30 per day in
// all, and -max servers; a code lasts 30 minutes, 5 wrong codes cancel the
// request. Each new server: an e-mail to the administrator.

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"math/big"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

// Inscription: a person waiting for their e-mail code.
type Inscription struct {
	Base, Prenom, Courriel string
	Langue                 string // « fr » or « en »
	Code                   string
	Fin                    time.Time
	Essais                 int
}

var reCourriel = regexp.MustCompile(`^[^@\s"<>]{1,64}@[A-Za-z0-9.-]{1,190}\.[A-Za-z]{2,24}$`)

func garder(l []time.Time, now time.Time) []time.Time {
	var r []time.Time
	for _, t := range l {
		if now.Sub(t) < 24*time.Hour {
			r = append(r, t)
		}
	}
	return r
}

func lireJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if r.Method != http.MethodPost || r.Header.Get("X-Jasette") != "1" {
		repondre(w, http.StatusMethodNotAllowed, map[string]string{"erreur": "refusé"})
		return false
	}
	if json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(v) != nil {
		repondre(w, http.StatusBadRequest, map[string]string{"erreur": "demande illisible / unreadable request"})
		return false
	}
	return true
}

func traduire(en bool) func(fr, an string) string {
	return func(fr, an string) string {
		if en {
			return an
		}
		return fr
	}
}

func (h *Hote) inscrire(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Prenom   string `json:"prenom"`
		Courriel string `json:"courriel"`
		Langue   string `json:"langue"`
	}
	if !lireJSON(w, r, &q) {
		return
	}
	en := q.Langue == "en"
	tr := traduire(en)
	langue := tr("fr", "en")
	prenom := strings.TrimSpace(q.Prenom)
	courriel := strings.ToLower(strings.TrimSpace(q.Courriel))
	base := strings.ToLower(strings.Map(func(c rune) rune {
		if c == ' ' || c == '-' || c == '\'' {
			return -1
		}
		return c
	}, sansAccents(prenom)))
	if !reBase.MatchString(base) || base == "hote" || base == "www" {
		repondre(w, http.StatusBadRequest, map[string]string{"erreur": tr("Nom : 2 à 16 lettres", "Name: 2 to 16 letters")})
		return
	}
	if !reCourriel.MatchString(courriel) {
		repondre(w, http.StatusBadRequest, map[string]string{"erreur": tr("Courriel invalide", "Invalid e-mail")})
		return
	}
	client := clientDe(r)
	now := time.Now()
	h.mu.Lock()
	if len(h.serveurs) >= h.max {
		h.mu.Unlock()
		repondre(w, http.StatusServiceUnavailable, map[string]string{"erreur": tr("Les serveurs hébergés sont complets pour l'instant : réessayez plus tard.", "Hosted servers are full for now: try again later.")})
		return
	}
	h.creations[client] = garder(h.creations[client], now)
	h.creations[courriel] = garder(h.creations[courriel], now)
	h.jour = garder(h.jour, now)
	if len(h.creations[client]) >= 3 || len(h.creations[courriel]) >= 3 || len(h.jour) >= 30 {
		h.mu.Unlock()
		repondre(w, http.StatusTooManyRequests, map[string]string{"erreur": tr("Trop de demandes aujourd'hui : réessayez demain.", "Too many requests today: try again tomorrow.")})
		return
	}
	for id, i := range h.attente {
		if now.After(i.Fin) {
			delete(h.attente, id)
		}
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(1000000))
	code := fmt.Sprintf("%06d", n.Int64())
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	id := hex.EncodeToString(b)
	h.attente[id] = &Inscription{Base: base, Prenom: prenom, Courriel: courriel, Langue: langue, Code: code, Fin: now.Add(30 * time.Minute)}
	h.creations[client] = append(h.creations[client], now)
	h.creations[courriel] = append(h.creations[courriel], now)
	h.jour = append(h.jour, now)
	h.mu.Unlock()

	joli := code[:3] + " " + code[3:]
	texte := fmt.Sprintf(tr("Bonjour %s,\n\nVotre code de vérification Jasette : %s\n"+
		"Entrez-le dans l'app Jasette pour créer votre serveur hébergé. Il est valable 30 minutes.\n\n"+
		"Si vous n'avez rien demandé, ignorez ce courriel.\n",
		"Hello %s,\n\nYour Jasette verification code: %s\n"+
			"Enter it in the Jasette app to create your hosted server. It is valid for 30 minutes.\n\n"+
			"If you didn't ask for anything, ignore this e-mail.\n"), prenom, joli)
	page := fmt.Sprintf(`<!doctype html><html lang="`+langue+`"><body style="margin:0;background:#1c1c1e;font-family:system-ui,sans-serif;color:#ffffff">`+
		`<div style="max-width:480px;margin:0 auto;padding:32px 24px">`+
		`<div style="font-size:24px;font-weight:800;color:#2f6bff">Jasette</div>`+
		`<p>`+tr("Bonjour %s,", "Hello %s,")+`</p><p>`+tr("Votre code de vérification :", "Your verification code:")+`</p>`+
		`<div style="font:800 36px ui-monospace,monospace;letter-spacing:4px;color:#ffffff;background:#2c2c2e;border-radius:14px;padding:16px;text-align:center">%s</div>`+
		`<p>`+tr("Entrez-le dans l'app Jasette pour créer votre serveur hébergé. Il est valable 30 minutes.", "Enter it in the Jasette app to create your hosted server. It is valid for 30 minutes.")+`</p>`+
		`<p style="color:#a9a9b3;font-size:14px">`+tr("Si vous n'avez rien demandé, ignorez ce courriel.", "If you didn't ask for anything, ignore this e-mail.")+`</p>`+
		`</div></body></html>`, html.EscapeString(prenom), joli)
	if err := envoyerRelais([]string{courriel}, tr("Jasette : votre code ", "Jasette: your code ")+joli, texte, page); err != nil {
		logf("inscription : courriel non envoyé : %v", err)
		h.mu.Lock()
		delete(h.attente, id)
		h.mu.Unlock()
		repondre(w, http.StatusBadGateway, map[string]string{"erreur": tr("Le courriel n'a pas pu partir : réessayez plus tard.", "The e-mail could not be sent: try again later.")})
		return
	}
	logf("inscription : code envoyé (%s)", base)
	repondre(w, http.StatusOK, map[string]string{"demande": id})
}

func (h *Hote) verifier(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Demande string `json:"demande"`
		Code    string `json:"code"`
	}
	if !lireJSON(w, r, &q) {
		return
	}
	code := strings.ReplaceAll(strings.TrimSpace(q.Code), " ", "")
	h.mu.Lock()
	i := h.attente[q.Demande]
	if i == nil || time.Now().After(i.Fin) {
		delete(h.attente, q.Demande)
		h.mu.Unlock()
		repondre(w, http.StatusBadRequest, map[string]string{"erreur": "Demande expirée : recommencez / Request expired: start again"})
		return
	}
	tr := traduire(i.Langue == "en")
	if subtle.ConstantTimeCompare([]byte(code), []byte(i.Code)) != 1 {
		i.Essais++
		reste := 5 - i.Essais
		if reste <= 0 {
			delete(h.attente, q.Demande)
		}
		h.mu.Unlock()
		time.Sleep(time.Second)
		if reste <= 0 {
			repondre(w, http.StatusBadRequest, map[string]string{"erreur": tr("Trop d'essais : recommencez.", "Too many tries: start again.")})
		} else {
			repondre(w, http.StatusBadRequest, map[string]string{"erreur": tr("Code incorrect", "Wrong code")})
		}
		return
	}
	if len(h.serveurs) >= h.max {
		h.mu.Unlock()
		repondre(w, http.StatusServiceUnavailable, map[string]string{"erreur": tr("Les serveurs hébergés sont complets pour l'instant : réessayez plus tard.", "Hosted servers are full for now: try again later.")})
		return
	}
	delete(h.attente, q.Demande)
	var nom string
	for range 50 {
		n, _ := rand.Int(rand.Reader, big.NewInt(9000))
		if c := fmt.Sprintf("%s%04d", i.Base, 1000+n.Int64()); h.serveurs[c] == nil {
			nom = c
			break
		}
	}
	if nom == "" {
		h.mu.Unlock()
		repondre(w, http.StatusConflict, map[string]string{"erreur": tr("Ce nom est très demandé : essayez-en un autre.", "This name is taken: try another.")})
		return
	}
	pris := map[int]bool{}
	for _, s := range h.serveurs {
		pris[s.Port] = true
	}
	port := portServeurs
	for pris[port] {
		port += 2
	}
	s := &Serveur{Nom: nom, Port: port, PortMCP: port + 1, Cree: time.Now().Unix(), Prenom: i.Prenom, Courriel: i.Courriel, Langue: i.Langue}
	cle, err := nouvelleCle()
	if err == nil {
		err = h.preparer(s, cle)
	}
	if err == nil {
		h.serveurs[nom] = s
		if err = h.enregistrer(); err != nil {
			delete(h.serveurs, nom)
		}
	}
	h.mu.Unlock()
	var jumelage, verification string
	if err == nil {
		// The certificate and the first code, before the server starts (it reads them).
		jumelage, verification, err = h.codeJumelage(s)
	}
	if err != nil {
		logf("création de %s : %v", nom, err)
		repondre(w, http.StatusInternalServerError, map[string]string{"erreur": tr("Création impossible pour l'instant.", "Creation failed for now.")})
		return
	}
	h.lancer(s)
	logf("serveur créé : %s (port %d)", nom, port)
	go h.avertirAdmin(s)
	go h.accueillir(s, cle)
	repondre(w, http.StatusOK, map[string]string{"nom": nom, "adresse": h.adresse(nom), "cle": cle,
		"jumelage": jumelage, "verification": verification})
}

// jumelage: another pairing code for a server, with its key.
func (h *Hote) jumelage(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Adresse string `json:"adresse"`
		Cle     string `json:"cle"`
	}
	if !lireJSON(w, r, &q) {
		return
	}
	h.mu.Lock()
	s := h.serveurs[h.nomDe(q.Adresse)]
	h.mu.Unlock()
	if s == nil || !h.cleValide(s, q.Cle) {
		time.Sleep(time.Second)
		repondre(w, http.StatusForbidden, map[string]string{"erreur": "Adresse ou clé incorrecte / Wrong address or key"})
		return
	}
	code, verification, err := h.codeJumelage(s)
	if err != nil {
		logf("[%s] jumelage : %v", s.Nom, err)
		repondre(w, http.StatusInternalServerError, map[string]string{"erreur": "Code impossible pour l'instant / No code for now"})
		return
	}
	repondre(w, http.StatusOK, map[string]string{"jumelage": code, "verification": verification})
}

// avertirAdmin: an e-mail to the host's administrator for each new server
// (JASETTE_ADMIN_COURRIEL, set on the droplet only; nothing if empty).
func (h *Hote) avertirAdmin(s *Serveur) {
	admin := strings.TrimSpace(os.Getenv("JASETTE_ADMIN_COURRIEL"))
	if admin == "" || !reCourriel.MatchString(admin) {
		return
	}
	h.mu.Lock()
	total := len(h.serveurs)
	h.mu.Unlock()
	libres := h.max - total
	alerte := ""
	switch {
	case libres <= 0:
		alerte = "⚠ COMPLET : les nouvelles inscriptions sont refusées.\n\n"
	case libres <= 2:
		alerte = fmt.Sprintf("⚠ Presque complet : plus que %d place(s).\n\n", libres)
	}
	texte := fmt.Sprintf("PLACES UTILISÉES : %d / %d  (%d libre(s))\n\n%s"+
		"Nouveau serveur Jasette hébergé\n\n"+
		"Adresse : %s\nPrénom : %s\nCourriel : %s\nLangue : %s\nCréé : %s\n",
		total, h.max, max(libres, 0), alerte, h.adresse(s.Nom), s.Prenom, s.Courriel, s.Langue,
		time.Unix(s.Cree, 0).Format("2006-01-02 15:04 MST"))
	sujet := fmt.Sprintf("Jasette [%d/%d] : nouveau serveur %s", total, h.max, h.adresse(s.Nom))
	if err := envoyerRelais([]string{admin}, sujet, texte, ""); err != nil {
		logf("avis à l'administrateur non envoyé (%s) : %v", s.Nom, err)
	}
}

// accueillir: the person's welcome e-mail, with the address and key (to
// connect again from another device or after a reinstall).
func (h *Hote) accueillir(s *Serveur, cle string) {
	en := s.Langue == "en"
	var sujet, texte string
	if en {
		sujet = "Your Jasette server: " + h.adresse(s.Nom)
		texte = fmt.Sprintf("Hi %s,\n\nYour Jasette server is ready.\n\nAddress: %s\nKey: %s\n\n"+
			"Keep this key like a password: with the address, it connects any of your devices to your server "+
			"(Jasette > Settings > Jasette server > Server hosted by Jasette > I already have a hosted server).\n\n"+
			"Connect your services in Settings > Accounts.\n\n— Jasette\n", s.Prenom, h.adresse(s.Nom), cle)
	} else {
		sujet = "Votre serveur Jasette : " + h.adresse(s.Nom)
		texte = fmt.Sprintf("Bonjour %s,\n\nVotre serveur Jasette est prêt.\n\nAdresse : %s\nClé : %s\n\n"+
			"Gardez cette clé comme un mot de passe : avec l'adresse, elle branche n'importe lequel de vos appareils à votre serveur "+
			"(Jasette > Réglages > Serveur Jasette > Serveur hébergé par Jasette > J'ai déjà un serveur hébergé).\n\n"+
			"Connectez vos services dans Réglages > Comptes.\n\n— Jasette\n", s.Prenom, h.adresse(s.Nom), cle)
	}
	if err := envoyerRelais([]string{s.Courriel}, sujet, texte, ""); err != nil {
		logf("courriel de bienvenue non envoyé (%s) : %v", s.Nom, err)
	}
}
