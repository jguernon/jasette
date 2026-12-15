// Push notifications for iOS (APNs), PROTOCOLE.md §11.
//
// iOS does not let the app keep its connection in the background: once it
// has left the foreground (and its ~25 s background task), only Apple's push
// service can wake the user. The server sends those notifications itself,
// with the user's own APNs key (.p8, paid developer account), over HTTP/2 to
// api.push.apple.com (or api.sandbox.push.apple.com for a development build),
// authenticated by an ES256 JWT (Key ID, Team ID) renewed every 50 minutes.
//
//   - An iOS device registers its APNs device token with the `apns` frame
//     (clients.go); kept per paired device (SHA-256 of its Jasette token) in
//     <data>/serveur/apns-jetons.json (0600). Revoking the device, or APNs
//     answering BadDeviceToken / Unregistered (410), forgets it.
//   - For each new incoming message (not mine), a push goes to every
//     registered device that is NOT connected right now (a connected app
//     notifies locally itself), with the same exclusions as the Android
//     client: private list (nothing at all), spam, mute, trash, `large`
//     spaces. At most one push per conversation and device every 5 s: the
//     messages in between are folded into one push a little later.
//   - Configuration: <data>/serveur/apns.json (key_id, team_id, topic) and
//     the key <data>/serveur/apns.p8 (0600), installed by
//     `jasette-serveur -apns-cle KEY.p8 -apns-id KEYID -apns-equipe TEAMID`.
//     Without them, the feature is off (one log line), never an error.
//
// No device token, key, JWT or message content is ever logged.
package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	apnsSujetDefaut   = "ca.jasette.ios"
	apnsHoteProd      = "https://api.push.apple.com"
	apnsHoteSandbox   = "https://api.sandbox.push.apple.com"
	apnsDureeJWT      = 50 * time.Minute // Apple: between 20 and 60 minutes
	apnsIntervalle    = 5 * time.Second  // one push per conversation and device, at most
	apnsAgeMax        = 10 * time.Minute // older messages (history sync): no push
	apnsVusMax        = 4096             // message ids remembered (no push twice)
	apnsAppareilsMax  = 20               // devices with a token
	apnsTitreMax      = 80               // characters
	apnsCorpsMax      = 240              // characters
	apnsEnvoisSimult  = 4
	apnsExpiration    = 24 * time.Hour // APNs keeps an undelivered push this long
	apnsDelaiRequeteS = 20 * time.Second
)

// ---- Configuration ----

type ConfigAPNs struct {
	KeyID  string `json:"key_id"`
	TeamID string `json:"team_id"`
	Sujet  string `json:"topic,omitempty"` // the app's bundle id; default ca.jasette.ios
}

func apnsConfigPath() string { return filepath.Join(serveurDir(), "apns.json") }
func apnsClePath() string    { return filepath.Join(serveurDir(), "apns.p8") }
func apnsJetonsPath() string { return filepath.Join(serveurDir(), "apns-jetons.json") }

var reIdApple = regexp.MustCompile(`^[A-Z0-9]{10}$`)

// lireCleP8: the ECDSA P-256 private key of an APNs .p8 file (PEM, PKCS #8).
func lireCleP8(data []byte) (*ecdsa.PrivateKey, error) {
	bloc, _ := pem.Decode(data)
	if bloc == nil {
		return nil, errors.New("fichier .p8 illisible (PEM attendu)")
	}
	cle, err := x509.ParsePKCS8PrivateKey(bloc.Bytes)
	if err != nil {
		return nil, errors.New("fichier .p8 illisible (PKCS #8 attendu)")
	}
	ec, ok := cle.(*ecdsa.PrivateKey)
	if !ok || ec.Curve != elliptic.P256() {
		return nil, errors.New("la clé .p8 n'est pas une clé ECDSA P-256")
	}
	return ec, nil
}

// lireConfigAPNs: the configuration and the key, or ok=false if APNs is not
// configured (or badly: `probleme` then says why, never the key).
func lireConfigAPNs() (cfg ConfigAPNs, cle *ecdsa.PrivateKey, ok bool, probleme string) {
	data, err := os.ReadFile(apnsConfigPath())
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil, false, ""
	}
	if err != nil || json.Unmarshal(data, &cfg) != nil {
		return cfg, nil, false, "apns.json illisible"
	}
	if !reIdApple.MatchString(cfg.KeyID) || !reIdApple.MatchString(cfg.TeamID) {
		return cfg, nil, false, "apns.json : key_id ou team_id invalide"
	}
	if cfg.Sujet == "" {
		cfg.Sujet = apnsSujetDefaut
	}
	brut, err := os.ReadFile(apnsClePath())
	if err != nil {
		return cfg, nil, false, "clé apns.p8 absente ou illisible"
	}
	cle, err = lireCleP8(brut)
	if err != nil {
		return cfg, nil, false, err.Error()
	}
	return cfg, cle, true, ""
}

// installerAPNs: copies the .p8 key into the data folder (0600) and writes
// apns.json. The key is checked first; nothing is written if it is unusable.
func installerAPNs(chemin, keyID, teamID, sujet string) error {
	keyID, teamID = strings.ToUpper(strings.TrimSpace(keyID)), strings.ToUpper(strings.TrimSpace(teamID))
	if !reIdApple.MatchString(keyID) {
		return errors.New("Key ID invalide (10 lettres majuscules ou chiffres, -apns-id)")
	}
	if !reIdApple.MatchString(teamID) {
		return errors.New("Team ID invalide (10 lettres majuscules ou chiffres, -apns-equipe)")
	}
	sujet = strings.TrimSpace(sujet)
	if sujet == "" {
		sujet = apnsSujetDefaut
	}
	brut, err := os.ReadFile(chemin)
	if err != nil {
		return fmt.Errorf("clé illisible : %w", err)
	}
	if _, err := lireCleP8(brut); err != nil {
		return err
	}
	cfg, _ := json.MarshalIndent(ConfigAPNs{KeyID: keyID, TeamID: teamID, Sujet: sujet}, "", "  ")
	return avecVerrou(func() error {
		if err := ecrireSecret(apnsClePath(), brut); err != nil {
			return err
		}
		return ecrireSecret(apnsConfigPath(), cfg)
	})
}

// cmdAPNs: `-apns etat|retirer`, and the installation (`-apns-cle`).
func cmdAPNs(action, cle, keyID, teamID, sujet string) int {
	if cle != "" {
		if err := installerAPNs(cle, keyID, teamID, sujet); err != nil {
			fmt.Fprintln(os.Stderr, "APNs :", err)
			return 1
		}
		fmt.Printf("APNs configuré (Key ID %s). La clé est copiée dans %s (0600) ;\n", strings.ToUpper(keyID), apnsClePath())
		fmt.Println("le fichier d'origine peut être effacé. Le serveur en marche la prend aussitôt.")
		return 0
	}
	switch action {
	case "etat":
		cfg, _, ok, probleme := lireConfigAPNs()
		switch {
		case ok:
			fmt.Printf("APNs actif : Key ID %s, Team ID %s, sujet %s\n", cfg.KeyID, cfg.TeamID, cfg.Sujet)
		case probleme != "":
			fmt.Println("APNs désactivé :", probleme)
		default:
			fmt.Println("APNs non configuré (jasette-serveur -apns-cle CLE.p8 -apns-id KEYID -apns-equipe TEAMID).")
		}
		jetons, _ := lireJetonsAPNs()
		for _, j := range jetons {
			fmt.Printf("  %-30s %s, %s, inscrit le %s\n", j.Nom, j.Env, cmpOr(j.Langue, "fr"), time.Unix(j.Maj, 0).Format("2006-01-02 15:04"))
		}
		if len(jetons) == 0 {
			fmt.Println("  Aucun appareil inscrit.")
		}
		return 0
	case "retirer":
		err := avecVerrou(func() error {
			for _, f := range []string{apnsClePath(), apnsConfigPath()} {
				if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
			}
			return nil
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println("APNs retiré : clé et configuration effacées.")
		return 0
	}
	fmt.Fprintln(os.Stderr, "action APNs inconnue : etat ou retirer")
	return 2
}

// ---- Device tokens ----

// JetonAPNs: one paired device's APNs registration.
type JetonAPNs struct {
	Appareil string `json:"appareil"` // SHA-256 of its Jasette token (appareils.json)
	Nom      string `json:"nom"`      // its name, for the logs and `-apns etat`
	Jeton    string `json:"jeton"`    // the APNs device token, lowercase hex
	Env      string `json:"env"`      // "production" or "sandbox"
	Langue   string `json:"langue"`   // "fr" or "en"
	Maj      int64  `json:"maj"`      // registered (s since the epoch)
}

func lireJetonsAPNs() ([]JetonAPNs, error) {
	data, err := os.ReadFile(apnsJetonsPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var l []JetonAPNs
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, errors.New("apns-jetons.json illisible")
	}
	return l, nil
}

// changerJetonsAPNs: read, change, write, under the shared lock; entries of
// devices no longer paired go at the same time.
func changerJetonsAPNs(f func([]JetonAPNs) []JetonAPNs) ([]JetonAPNs, error) {
	var r []JetonAPNs
	err := avecVerrou(func() error {
		l, err := lireJetonsAPNs()
		if err != nil {
			l = nil // unreadable: started again
		}
		appareils, err := lireAppareils()
		if err != nil {
			return err
		}
		valides := map[string]bool{}
		for _, a := range appareils {
			valides[a.Hachage] = true
		}
		avant := len(l)
		l = garderValides(f(l), valides)
		r = l
		if len(l) == 0 && avant == 0 {
			if _, err := os.Stat(apnsJetonsPath()); errors.Is(err, os.ErrNotExist) {
				return nil
			}
		}
		if l == nil {
			l = []JetonAPNs{}
		}
		data, _ := json.MarshalIndent(l, "", "  ")
		return ecrireSecret(apnsJetonsPath(), data)
	})
	return r, err
}

func garderValides(l []JetonAPNs, valides map[string]bool) []JetonAPNs {
	var r []JetonAPNs
	for _, j := range l {
		if valides[j.Appareil] {
			r = append(r, j)
		}
	}
	return r
}

// purgerJetonsAPNs: forgets the tokens of revoked devices (--revoquer).
func purgerJetonsAPNs() {
	_, _ = changerJetonsAPNs(func(l []JetonAPNs) []JetonAPNs { return l })
}

var reJetonAPNs = regexp.MustCompile(`^[0-9a-f]{32,200}$`)

// inscriptionAPNs: checks an `apns` frame; an empty token unregisters.
func inscriptionAPNs(jeton, env, langue string) (JetonAPNs, error) {
	jeton = strings.ToLower(strings.TrimSpace(jeton))
	if jeton == "" {
		return JetonAPNs{}, nil
	}
	if !reJetonAPNs.MatchString(jeton) || len(jeton)%2 != 0 {
		return JetonAPNs{}, errors.New("jeton APNs invalide (hexadécimal attendu)")
	}
	if env != "production" && env != "sandbox" {
		return JetonAPNs{}, errors.New("env : production ou sandbox")
	}
	if langue != "en" {
		langue = "fr"
	}
	return JetonAPNs{Jeton: jeton, Env: env, Langue: langue}, nil
}

// avecJeton: the list with this device's registration replaced (or removed
// if j.Jeton is empty). The same APNs token under another device (paired
// again) goes too.
func avecJeton(l []JetonAPNs, j JetonAPNs) []JetonAPNs {
	var r []JetonAPNs
	for _, x := range l {
		if x.Appareil == j.Appareil || (j.Jeton != "" && x.Jeton == j.Jeton) {
			continue
		}
		r = append(r, x)
	}
	if j.Jeton != "" {
		r = append(r, j)
	}
	if len(r) > apnsAppareilsMax {
		r = r[len(r)-apnsAppareilsMax:]
	}
	return r
}

// trameAPNs: a client's `apns` frame (clients.go). Answer to it alone.
func (c *Client) trameAPNs(jeton, env, langue string) {
	j, err := inscriptionAPNs(jeton, env, langue)
	if err != nil {
		c.envoyerA(map[string]any{"apns": map[string]any{"ok": false, "erreur": err.Error()}})
		return
	}
	j.Appareil, j.Nom, j.Maj = c.hachage, c.nom, time.Now().Unix()
	l, err := changerJetonsAPNs(func(l []JetonAPNs) []JetonAPNs { return avecJeton(l, j) })
	if err != nil {
		logf("apns : enregistrement impossible : %v", err)
		c.envoyerA(map[string]any{"apns": map[string]any{"ok": false, "erreur": "enregistrement impossible"}})
		return
	}
	actif := false
	if p := c.srv.push; p != nil {
		p.remplacerJetons(l)
		actif = p.actif()
	}
	if j.Jeton == "" {
		logf("apns : appareil %q désinscrit", c.nom)
	} else {
		logf("apns : appareil %q inscrit (%s)", c.nom, j.Env)
	}
	c.envoyerA(map[string]any{"apns": map[string]any{"ok": true, "actif": actif}})
}

// ---- Deciding ----

// msgPush: what a push needs from a bridge's `message` event.
type msgPush struct {
	ID          string `json:"id"`
	Conv        string `json:"conv"`
	Text        string `json:"text"`
	Media       string `json:"media"`
	FromMe      bool   `json:"from_me"`
	Sender      string `json:"sender"`
	Time        int64  `json:"time"`
	Kind        string `json:"kind"`
	Attachments []struct {
		Name string `json:"name"`
		Mime string `json:"mime"`
	} `json:"attachments"`
}

// infoConv: what the kept lists say of a conversation (it may be unknown).
type infoConv struct {
	Nom   string
	Group bool
	Large bool
}

// raisonSansPush: why this incoming message gets no push at all (whatever
// the device), "" if it gets one. The rules are the Android client's
// (Depot.kt, Sourdine.kt, Groupes.kt): conv is the prefixed id.
func raisonSansPush(m *Marques, conv string, msg msgPush, info infoConv, maintenant time.Time) string {
	switch {
	case msg.FromMe:
		return "de moi"
	case msg.Time > 0 && maintenant.Sub(time.UnixMilli(msg.Time)) > apnsAgeMax:
		return "ancien"
	case contient(m.Privees, conv):
		// Private list: no notification at all, not even a neutral one.
		return "privée"
	case hasKey(m.Spam, conv):
		return "spam"
	case enSourdine(m.Sourdine, conv, maintenant.UnixMilli()):
		return "sourdine"
	case dansPoubelle(m.Poubelle, conv, msg.Time):
		return "poubelle"
	case info.Large:
		// A server, a channel, a supergroup… (§5.13): Android does not notify.
		return "large"
	}
	return ""
}

func hasKey(m map[string]int64, k string) bool { _, ok := m[k]; return ok }

// dansPoubelle: trashed, and this message is not newer than that (a newer
// message brings the conversation back, and notifies).
func dansPoubelle(p map[string]int64, conv string, temps int64) bool {
	t, ok := p[conv]
	return ok && temps <= absolu(t)
}

// ---- Content ----

// resumePush: the notification's line for a message, like the clients'
// (« 📷 Photo » for a photo without text…). The quote line of a reply
// (§5.1 bis) is left out.
func resumePush(m msgPush, langue string) string {
	fr := francais(langue)
	texte := strings.TrimSpace(m.Text)
	if strings.HasPrefix(texte, "↪") {
		if i := strings.IndexByte(texte, '\n'); i >= 0 {
			texte = strings.TrimSpace(texte[i+1:])
		}
	}
	if texte != "" {
		return texte
	}
	choisir := func(f, e string) string {
		if fr {
			return f
		}
		return e
	}
	if n := len(m.Attachments); n > 0 {
		a := m.Attachments[0]
		mime := strings.ToLower(a.Mime)
		switch {
		case strings.HasPrefix(mime, "image/") && n > 1:
			return fmt.Sprintf("📷 %d photos", n)
		case strings.HasPrefix(mime, "image/gif"):
			return "🎞️ GIF"
		case strings.HasPrefix(mime, "image/"):
			return "📷 Photo"
		case strings.HasPrefix(mime, "video/"):
			return choisir("🎬 Vidéo", "🎬 Video")
		case strings.HasPrefix(mime, "audio/"):
			return choisir("🎤 Message vocal", "🎤 Voice message")
		case a.Name != "":
			return "📎 " + a.Name
		}
		return choisir("📎 Fichier", "📎 File")
	}
	if m.Media != "" {
		return choisir("📎 Pièce jointe", "📎 Attachment")
	}
	return choisir("Nouveau message", "New message")
}

func couperPush(s string, max int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max-1]) + "…"
}

// textesPush: title (the conversation's name, else the sender, else the
// service) and body (« Sender : preview » in a group), as on Android.
func textesPush(svc string, m msgPush, info infoConv, langue string) (titre, corps string) {
	titre = cmpOr(strings.TrimSpace(info.Nom), strings.TrimSpace(m.Sender), nomService(svc))
	corps = resumePush(m, langue)
	if info.Group && strings.TrimSpace(m.Sender) != "" {
		sep := " : "
		if !francais(langue) {
			sep = ": "
		}
		corps = strings.TrimSpace(m.Sender) + sep + corps
	}
	return couperPush(titre, apnsTitreMax), couperPush(corps, apnsCorpsMax)
}

func nomService(svc string) string {
	noms := map[string]string{
		"google": "Messages", "messenger": "Messenger", "instagram": "Instagram", "whatsapp": "WhatsApp",
		"signal": "Signal", "x": "X", "telegram": "Telegram", "bluesky": "Bluesky", "discord": "Discord",
		"reddit": "Reddit", "tiktok": "TikTok", "linkedin": "LinkedIn", "slack": "Slack", "groupme": "GroupMe", "irc": "IRC",
		"matrix": "Matrix", "mastodon": "Mastodon", "xmpp": "XMPP", "zulip": "Zulip", "snapchat": "Snapchat",
		"imessage": "iMessage", "threads": "Threads", "claude": "Claude",
	}
	return cmpOr(noms[svc], "Jasette")
}

// payloadAPNs: the JSON sent to APNs (4 KB at most: texts are cut before).
func payloadAPNs(titre, corps, conv, svc string, badge int) []byte {
	aps := map[string]any{
		"alert":           map[string]string{"title": titre, "body": corps},
		"sound":           "default",
		"thread-id":       conv,
		"mutable-content": 1,
	}
	if badge > 0 {
		aps["badge"] = badge
	}
	b, _ := json.Marshal(map[string]any{"aps": aps, "conv": conv, "svc": svc})
	return b
}

// collapseID: one notification per conversation (a newer one replaces it),
// like Android's; at most 64 bytes, hence a hash.
func collapseID(conv string) string {
	s := sha256.Sum256([]byte(conv))
	return hex.EncodeToString(s[:16])
}

// ---- JWT ----

func b64url(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// jwtAPNs: the provider token, ES256 ({"alg":"ES256","kid"}, {"iss","iat"}).
func jwtAPNs(cle *ecdsa.PrivateKey, keyID, teamID string, iat time.Time) (string, error) {
	tete, _ := json.Marshal(map[string]string{"alg": "ES256", "kid": keyID})
	corps, _ := json.Marshal(map[string]any{"iss": teamID, "iat": iat.Unix()})
	signe := b64url(tete) + "." + b64url(corps)
	h := sha256.Sum256([]byte(signe))
	r, s, err := ecdsa.Sign(rand.Reader, cle, h[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64) // r || s, 32 bytes each (JWS, not DER)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return signe + "." + b64url(sig), nil
}

// verifierJWT: for the tests: the signature and the claims.
func verifierJWT(pub *ecdsa.PublicKey, jwt string) (map[string]any, map[string]any, bool) {
	parts := strings.Split(jwt, ".")
	if len(parts) != 3 {
		return nil, nil, false
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil || len(sig) != 64 {
		return nil, nil, false
	}
	h := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(pub, h[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		return nil, nil, false
	}
	var tete, corps map[string]any
	t, _ := base64.RawURLEncoding.DecodeString(parts[0])
	c, _ := base64.RawURLEncoding.DecodeString(parts[1])
	if json.Unmarshal(t, &tete) != nil || json.Unmarshal(c, &corps) != nil {
		return nil, nil, false
	}
	return tete, corps, true
}

// ---- Sending ----

type pushPrevu struct {
	jeton JetonAPNs
	svc   string
	conv  string
	titre string
	corps string
}

// Pousseur: the push state of the running server.
type Pousseur struct {
	srv *Serveur

	mu       sync.Mutex
	jetons   []JetonAPNs
	cfg      ConfigAPNs
	cle      *ecdsa.PrivateKey
	ok       bool
	signe    string    // the config files' mtimes, to reload them when they change
	jwt      string    // the current provider token
	jwtQuand time.Time // when it was signed
	vus      map[string]bool
	vusOrdre []string
	derniers map[string]time.Time  // device+conv → last push sent
	attente  map[string]*pushPrevu // device+conv → folded push, sent at the end of the interval
	badges   map[string]map[string]bool

	client *http.Client
	envois chan struct{}
	// poster: the HTTP request (replaced in tests).
	poster func(*http.Request) (*http.Response, error)
}

func nouveauPousseur(s *Serveur) *Pousseur {
	p := &Pousseur{
		srv:      s,
		vus:      map[string]bool{},
		derniers: map[string]time.Time{},
		attente:  map[string]*pushPrevu{},
		badges:   map[string]map[string]bool{},
		envois:   make(chan struct{}, apnsEnvoisSimult),
		client: &http.Client{
			Timeout: apnsDelaiRequeteS,
			Transport: &http.Transport{
				ForceAttemptHTTP2: true, // APNs speaks HTTP/2 only
				TLSClientConfig:   &tls.Config{MinVersion: tls.VersionTLS12},
				IdleConnTimeout:   15 * time.Minute,
			},
		},
	}
	p.poster = p.client.Do
	return p
}

// demarrer: tokens of revoked devices go; one log line on the state.
func (p *Pousseur) demarrer() {
	l, err := changerJetonsAPNs(func(l []JetonAPNs) []JetonAPNs { return l })
	if err != nil {
		logf("apns : %v", err)
	}
	p.remplacerJetons(l)
	p.mu.Lock()
	p.rechargerVerrouille()
	ok, cfg := p.ok, p.cfg
	p.mu.Unlock()
	if ok {
		logf("apns : notifications push actives (Key ID %s, sujet %s), %d appareil(s) inscrit(s)", cfg.KeyID, cfg.Sujet, len(l))
	} else {
		_, _, _, probleme := lireConfigAPNs()
		logf("apns : notifications push iOS désactivées (%s)", cmpOr(probleme, "aucune clé : jasette-serveur -apns-cle"))
	}
}

func (p *Pousseur) remplacerJetons(l []JetonAPNs) {
	p.mu.Lock()
	p.jetons = append([]JetonAPNs(nil), l...)
	p.mu.Unlock()
}

func (p *Pousseur) actif() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rechargerVerrouille()
	return p.ok
}

// rechargerVerrouille: reads the configuration again if its files changed
// (installed or removed while the server runs). Under p.mu.
func (p *Pousseur) rechargerVerrouille() {
	signe := ""
	for _, f := range []string{apnsConfigPath(), apnsClePath()} {
		if st, err := os.Stat(f); err == nil {
			signe += fmt.Sprintf("%d/%d;", st.ModTime().UnixNano(), st.Size())
		} else {
			signe += "-;"
		}
	}
	if signe == p.signe {
		return
	}
	avant, premiere := p.ok, p.signe == ""
	p.signe = signe
	p.cfg, p.cle, p.ok, _ = lireConfigAPNs()
	p.jwt = ""
	if !premiere && p.ok != avant {
		if p.ok {
			logf("apns : configuration chargée, notifications push actives (Key ID %s)", p.cfg.KeyID)
		} else {
			logf("apns : configuration retirée ou illisible, notifications push désactivées")
		}
	}
}

// jwtActuel: the provider token, signed again after 50 minutes. Under p.mu.
func (p *Pousseur) jwtActuel(maintenant time.Time) (string, error) {
	if p.jwt != "" && maintenant.Sub(p.jwtQuand) < apnsDureeJWT {
		return p.jwt, nil
	}
	j, err := jwtAPNs(p.cle, p.cfg.KeyID, p.cfg.TeamID, maintenant)
	if err != nil {
		return "", err
	}
	p.jwt, p.jwtQuand = j, maintenant
	return j, nil
}

// brancheVerrouille: is this device connected right now? Under s.mu.
func (s *Serveur) brancheVerrouille(hachage string) bool {
	for c := range s.clients {
		if c.hachage == hachage {
			return true
		}
	}
	return false
}

// appareilBranche: a device connects: its badge count starts again (the
// app shows its own while it runs).
func (p *Pousseur) appareilBranche(hachage string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	delete(p.badges, hachage)
	p.mu.Unlock()
}

// connait: is this message already in the kept copy (an update, a reaction,
// an edit, a replayed message)? Before the cache takes it.
func (c *Cache) connait(conv, id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.convs[conv]
	if e == nil {
		return false
	}
	for _, x := range e.items {
		if x.id == id {
			return true
		}
	}
	return false
}

// infoConv: name, group and large of a conversation, from the kept lists.
func (c *Cache) infoConv(conv string) infoConv {
	for _, x := range c.convsGardees() {
		if x.ID == conv {
			return infoConv{Nom: x.Name, Group: x.Group, Large: x.Large}
		}
	}
	return infoConv{}
}

// nouveauVerrouille: first time this message is seen? Under p.mu.
func (p *Pousseur) nouveauVerrouille(cle string) bool {
	if p.vus[cle] {
		return false
	}
	p.vus[cle] = true
	p.vusOrdre = append(p.vusOrdre, cle)
	if len(p.vusOrdre) > apnsVusMax {
		for _, k := range p.vusOrdre[:len(p.vusOrdre)-apnsVusMax] {
			delete(p.vus, k)
		}
		p.vusOrdre = append([]string(nil), p.vusOrdre[len(p.vusOrdre)-apnsVusMax:]...)
	}
	return true
}

// surMessage: a bridge's `message` event (ponts.go, under s.mu, before the
// cache takes it). Decides, then sends in the background.
func (p *Pousseur) surMessage(pont *Pont, ligne []byte) {
	if p == nil {
		return
	}
	var ev struct {
		Item msgPush `json:"item"`
	}
	if json.Unmarshal(ligne, &ev) != nil || ev.Item.Conv == "" || ev.Item.ID == "" || ev.Item.FromMe {
		return
	}
	m := ev.Item
	prefixe, ok := prefixeService[pont.svc]
	if !ok {
		return
	}
	conv := prefixe + m.Conv
	p.mu.Lock()
	vide := len(p.jetons) == 0
	p.mu.Unlock()
	if vide {
		return
	}
	connu := pont.cache.connait(m.Conv, m.ID)
	p.mu.Lock()
	nouveau := p.nouveauVerrouille(pont.svc + "\x00" + m.Conv + "\x00" + m.ID)
	p.mu.Unlock()
	if connu || !nouveau {
		return
	}
	info := pont.cache.infoConv(m.Conv)
	if raisonSansPush(&p.srv.marques, conv, m, info, time.Now()) != "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rechargerVerrouille()
	if !p.ok {
		return
	}
	for _, j := range p.jetons {
		if p.srv.brancheVerrouille(j.Appareil) {
			// Connected: the app notifies locally (or shows the conversation).
			continue
		}
		titre, corps := textesPush(pont.svc, m, info, j.Langue)
		p.prevoirVerrouille(&pushPrevu{jeton: j, svc: pont.svc, conv: conv, titre: titre, corps: corps}, time.Now())
	}
}

// prevoirVerrouille: sends now, or folds into the push due at the end of the
// conversation's interval (the latest message wins). Under p.mu.
func (p *Pousseur) prevoirVerrouille(e *pushPrevu, maintenant time.Time) {
	cle := e.jeton.Appareil + "\x00" + e.conv
	if p.badges[e.jeton.Appareil] == nil {
		p.badges[e.jeton.Appareil] = map[string]bool{}
	}
	p.badges[e.jeton.Appareil][e.conv] = true
	if dernier, ok := p.derniers[cle]; ok && maintenant.Sub(dernier) < apnsIntervalle {
		if p.attente[cle] == nil {
			time.AfterFunc(apnsIntervalle-maintenant.Sub(dernier), func() { p.envoyerAttente(cle) })
		}
		p.attente[cle] = e
		return
	}
	p.derniers[cle] = maintenant
	p.nettoyerVerrouille(maintenant)
	go p.envoyer(e, len(p.badges[e.jeton.Appareil]))
}

// envoyerAttente: the folded push, unless the device connected meanwhile.
func (p *Pousseur) envoyerAttente(cle string) {
	p.srv.mu.Lock()
	defer p.srv.mu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	e := p.attente[cle]
	delete(p.attente, cle)
	if e == nil || p.srv.brancheVerrouille(e.jeton.Appareil) {
		return
	}
	p.derniers[cle] = time.Now()
	go p.envoyer(e, len(p.badges[e.jeton.Appareil]))
}

func (p *Pousseur) nettoyerVerrouille(maintenant time.Time) {
	if len(p.derniers) < 2000 {
		return
	}
	for k, t := range p.derniers {
		if maintenant.Sub(t) > apnsIntervalle {
			delete(p.derniers, k)
		}
	}
}

// envoyer: one push to APNs. Forgets the token on BadDeviceToken or
// Unregistered; signs a new JWT and tries once more if it has expired.
func (p *Pousseur) envoyer(e *pushPrevu, badge int) {
	p.envois <- struct{}{}
	defer func() { <-p.envois }()
	corps := payloadAPNs(e.titre, e.corps, e.conv, e.svc, badge)
	for essai := 0; essai < 2; essai++ {
		p.mu.Lock()
		if !p.ok {
			p.mu.Unlock()
			return
		}
		jwt, err := p.jwtActuel(time.Now())
		sujet := p.cfg.Sujet
		p.mu.Unlock()
		if err != nil {
			logf("apns : signature impossible : %v", err)
			return
		}
		statut, raison, err := p.requete(e.jeton, sujet, jwt, collapseID(e.conv), corps)
		if err != nil {
			logf("apns : %q : envoi impossible : %v", e.jeton.Nom, err)
			return
		}
		switch {
		case statut == http.StatusOK:
			return
		case statut == http.StatusGone || raison == "BadDeviceToken" || raison == "Unregistered":
			logf("apns : %q : %s, jeton oublié", e.jeton.Nom, cmpOr(raison, "410"))
			p.oublier(e.jeton)
			return
		case raison == "ExpiredProviderToken" && essai == 0:
			p.mu.Lock()
			p.jwt = ""
			p.mu.Unlock()
			continue
		default:
			logf("apns : %q : refus %d %s", e.jeton.Nom, statut, raison)
			return
		}
	}
}

func (p *Pousseur) requete(j JetonAPNs, sujet, jwt, collapse string, corps []byte) (int, string, error) {
	hote := apnsHoteProd
	if j.Env == "sandbox" {
		hote = apnsHoteSandbox
	}
	ctx, fin := context.WithTimeout(context.Background(), apnsDelaiRequeteS)
	defer fin()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hote+"/3/device/"+j.Jeton, bytes.NewReader(corps))
	if err != nil {
		return 0, "", errors.New("requête impossible")
	}
	req.Header.Set("authorization", "bearer "+jwt)
	req.Header.Set("apns-topic", sujet)
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("apns-priority", "10")
	req.Header.Set("apns-collapse-id", collapse)
	req.Header.Set("apns-expiration", fmt.Sprint(time.Now().Add(apnsExpiration).Unix()))
	req.Header.Set("content-type", "application/json")
	resp, err := p.poster(req)
	if err != nil {
		// Never the URL (it holds the device token).
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, "", err
	}
	defer resp.Body.Close()
	brut, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	var r struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(brut, &r)
	return resp.StatusCode, r.Reason, nil
}

// oublier: APNs no longer knows this token.
func (p *Pousseur) oublier(j JetonAPNs) {
	l, err := changerJetonsAPNs(func(l []JetonAPNs) []JetonAPNs {
		var r []JetonAPNs
		for _, x := range l {
			if !(x.Appareil == j.Appareil && x.Jeton == j.Jeton) {
				r = append(r, x)
			}
		}
		return r
	})
	if err == nil {
		p.remplacerJetons(l)
	}
}

// purger: devices revoked while the server runs (surveillerRevocations).
func (p *Pousseur) purger(valides map[string]bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	n := len(p.jetons)
	p.jetons = garderValides(p.jetons, valides)
	change := len(p.jetons) != n
	p.mu.Unlock()
	if change {
		purgerJetonsAPNs()
	}
}
