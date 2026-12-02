package main

// Networks: their configuration (reseaux.json), their connection
// (ircevent), the state shown to the UI, the outgoing pace.

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	stdlog "log"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ergochat/irc-go/ircevent"
	"github.com/ergochat/irc-go/ircmsg"
)

// reseauConf: one network as the UI describes it, and as reseaux.json
// keeps it (with the passwords: IRC has no tokens).
type reseauConf struct {
	ID         string      `json:"id"`
	Preset     string      `json:"preset,omitempty"`
	Nom        string      `json:"name,omitempty"`
	Hote       string      `json:"host,omitempty"`
	Port       int         `json:"port,omitempty"`
	TLS        *bool       `json:"tls,omitempty"`
	Nick       string      `json:"nick"`
	AltNick    string      `json:"alt_nick,omitempty"`
	User       string      `json:"username,omitempty"`
	RealName   string      `json:"realname,omitempty"`
	SASLUser   string      `json:"sasl_user,omitempty"`
	SASLPass   string      `json:"sasl_password,omitempty"`
	ServerPass string      `json:"server_password,omitempty"`
	Salons     []salonConf `json:"salons,omitempty"`
}

// salonConf: a joined channel, rejoined at each connection.
type salonConf struct {
	Nom string `json:"name"`
	Cle string `json:"key,omitempty"`
}

type preset struct {
	ID   string `json:"id"`
	Nom  string `json:"name"`
	Hote string `json:"host"`
	Port int    `json:"port"`
	TLS  bool   `json:"tls"`
}

var presets = []preset{
	{ID: "libera", Nom: "Libera.Chat", Hote: "irc.libera.chat", Port: 6697, TLS: true},
	{ID: "oftc", Nom: "OFTC", Hote: "irc.oftc.net", Port: 6697, TLS: true},
	// Known by their name only: typed as the address (« Undernet »), they
	// resolve to their host.
	{ID: "undernet", Nom: "Undernet", Hote: "irc.undernet.org", Port: 6667, TLS: false},
	{ID: "efnet", Nom: "EFnet", Hote: "irc.efnet.org", Port: 6697, TLS: true},
	{ID: "dalnet", Nom: "DALnet", Hote: "irc.dal.net", Port: 6697, TLS: true},
	{ID: "rizon", Nom: "Rizon", Hote: "irc.rizon.net", Port: 6697, TLS: true},
	{ID: "quakenet", Nom: "QuakeNet", Hote: "irc.quakenet.org", Port: 6667, TLS: false},
	{ID: "ircnet", Nom: "IRCnet", Hote: "open.ircnet.net", Port: 6667, TLS: false},
	{ID: "hackint", Nom: "hackint", Hote: "irc.hackint.org", Port: 6697, TLS: true},
}

func trouverPreset(id string) *preset {
	for i := range presets {
		if presets[i].ID == id {
			return &presets[i]
		}
	}
	return nil
}

// presetDeNom: a network typed by its name instead of an address
// (« Undernet », « Libera.Chat », « EFNet »), or nil.
func presetDeNom(nom string) *preset {
	n := strings.ToLower(strings.TrimSpace(nom))
	for i := range presets {
		if n == presets[i].ID || n == strings.ToLower(presets[i].Nom) {
			return &presets[i]
		}
	}
	return nil
}

func (c *reseauConf) avecTLS() bool { return c.TLS == nil || *c.TLS }

var (
	reIDReseau = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	reNick     = regexp.MustCompile(`^[A-Za-z\[\]\\` + "`" + `_^{|}][A-Za-z0-9\[\]\\` + "`" + `_^{|}-]{0,29}$`)
)

// normaliser: fills a network's description from its preset, and checks
// it. The id defaults to the preset's or to the host's first label.
func (c *reseauConf) normaliser() error {
	if p := trouverPreset(c.Preset); p != nil {
		if c.Hote == "" {
			c.Hote, c.Port = p.Hote, p.Port
			t := p.TLS
			c.TLS = &t
		}
		if c.Nom == "" {
			c.Nom = p.Nom
		}
		if c.ID == "" {
			c.ID = p.ID
		}
	} else if c.Preset != "" {
		return fmt.Errorf("réseau prédéfini inconnu : %q", c.Preset)
	}
	c.Hote = strings.TrimSpace(c.Hote)
	if c.Hote == "" {
		return errors.New("indiquez l'adresse du serveur IRC")
	}
	// A known network typed by its name (« Undernet »): its host; another
	// bare name (no dot) isn't an address.
	if p := presetDeNom(c.Hote); p != nil {
		c.Hote, c.Port = p.Hote, p.Port
		t := p.TLS
		c.TLS = &t
		if c.Nom == "" || strings.EqualFold(c.Nom, nomSaisi(p)) {
			c.Nom = p.Nom
		}
		if c.ID == "" {
			c.ID = p.ID
		}
	} else if !strings.Contains(c.Hote, ".") && net.ParseIP(c.Hote) == nil && !strings.EqualFold(c.Hote, "localhost") {
		return fmt.Errorf("« %s » n'est pas une adresse de serveur : indiquez l'adresse complète (par exemple irc.%s.org)", c.Hote, strings.ToLower(c.Hote))
	}
	if strings.ContainsAny(c.Hote, " /:@") && net.ParseIP(c.Hote) == nil {
		return fmt.Errorf("adresse de serveur invalide : %q", c.Hote)
	}
	if c.ID == "" {
		c.ID = strings.ToLower(strings.Split(strings.TrimPrefix(c.Hote, "irc."), ".")[0])
	}
	c.ID = strings.ToLower(strings.TrimSpace(c.ID))
	if !reIDReseau.MatchString(c.ID) {
		return fmt.Errorf("identifiant de réseau invalide : %q (lettres, chiffres, tirets)", c.ID)
	}
	if c.Port == 0 {
		if c.avecTLS() {
			c.Port = 6697
		} else {
			c.Port = 6667
		}
	}
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("port invalide : %d", c.Port)
	}
	if c.Nom == "" {
		c.Nom = c.Hote
	}
	c.Nick = strings.TrimSpace(c.Nick)
	if !reNick.MatchString(c.Nick) {
		return fmt.Errorf("pseudo IRC invalide : %q", c.Nick)
	}
	c.AltNick = strings.TrimSpace(c.AltNick)
	if c.AltNick != "" && !reNick.MatchString(c.AltNick) {
		return fmt.Errorf("pseudo de secours invalide : %q", c.AltNick)
	}
	if (c.SASLUser == "") != (c.SASLPass == "") {
		if c.SASLPass != "" && c.SASLUser == "" {
			c.SASLUser = c.Nick
		} else {
			return errors.New("SASL : il faut le compte et le mot de passe")
		}
	}
	return nil
}

// ---- reseaux.json ----

func cheminReseaux() string { return filepath.Join(ircDir(), "reseaux.json") }

func chargerReseaux() ([]reseauConf, error) {
	b, err := os.ReadFile(cheminReseaux())
	if err != nil {
		return nil, err
	}
	var l []reseauConf
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	return l, nil
}

// sauverReseaux: the configuration of every network, in their order.
func (p *Pont) sauverReseaux() {
	p.sauveMu.Lock()
	defer p.sauveMu.Unlock()
	p.mu.Lock()
	l := make([]reseauConf, 0, len(p.ordre))
	for _, id := range p.ordre {
		if r := p.reseaux[id]; r != nil {
			c := r.conf
			c.Salons = append([]salonConf(nil), r.conf.Salons...)
			l = append(l, c)
		}
	}
	p.mu.Unlock()
	b, _ := json.MarshalIndent(l, "", "  ")
	if err := writeWhole(cheminReseaux(), b); err != nil {
		log.Warn().Str("err", err.Error()).Msg("reseaux.json")
	}
}

// ---- A connected network ----

type reseau struct {
	p    *Pont
	conf reseauConf

	irc *ircevent.Connection

	// Under p.mu:
	etat     string // "connexion", "connecte", "deconnecte", "erreur"
	erreur   string
	nick     string
	casemap  string
	chantyps string
	statusp  string // STATUSMSG prefixes (@+…)
	caps     map[string]bool
	isupport map[string]string
	arrete   bool

	// Pending joins (folded channel name), chathistory waits (folded target),
	// sends waiting for their echo.
	joins  map[string]*attenteJoin
	histo  map[string]chan []Message
	echos  []echoAttendu
	liste  *listeEnCours
	cache  map[string]*cacheListe // "" = full LIST; otherwise the masked query
	listMu sync.Mutex             // one LIST at a time

	// Outgoing pace: a small burst, then one line per second.
	paceMu  sync.Mutex
	jetons  float64
	dernier time.Time
}

type echoAttendu struct {
	cible string // folded target
	texte string
	tmp   string
	quand time.Time
}

func (p *Pont) nouveauReseau(c reseauConf) *reseau {
	return &reseau{
		p: p, conf: c, etat: "connexion", casemap: "rfc1459", chantyps: "#&",
		caps: map[string]bool{}, isupport: map[string]string{},
		joins: map[string]*attenteJoin{}, histo: map[string]chan []Message{},
		cache: map[string]*cacheListe{}, jetons: 4,
	}
}

// Capabilities requested (refusal is harmless). sasl is added by
// ircevent when a SASL account is configured.
var capsVoulues = []string{
	"server-time", "message-tags", "echo-message", "batch", "labeled-response",
	"multi-prefix", "draft/chathistory", "draft/message-redaction",
	"draft/read-marker", "away-notify", "chghost", "account-tag",
}

// connecter: one connection attempt, until registration (or failure).
// On success, the library's Loop keeps it alive (reconnects included).
func (r *reseau) connecter() error {
	c := r.conf
	conn := &ircevent.Connection{
		Server:        net.JoinHostPort(c.Hote, strconv.Itoa(c.Port)),
		Nick:          c.Nick,
		User:          firstOf(c.User, strings.ToLower(c.Nick)),
		RealName:      firstOf(c.RealName, "Jasette"),
		Password:      c.ServerPass,
		RequestCaps:   append([]string(nil), capsVoulues...),
		SASLLogin:     c.SASLUser,
		SASLPassword:  c.SASLPass,
		UseTLS:        c.avecTLS(),
		EnableCTCP:    true,
		Version:       "Jasette",
		QuitMessage:   "Jasette",
		Timeout:       45 * time.Second,
		KeepAlive:     3 * time.Minute,
		ReconnectFreq: 30 * time.Second,
		FetchUserHost: true,
		// Never on standard output: it carries the protocol.
		Log: stdlog.New(logEcrivain{r.conf.ID}, "", 0),
	}
	if c.avecTLS() {
		conn.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, ServerName: c.Hote}
	}
	if os.Getenv("JASETTE_IRC_DEBUG") != "" {
		conn.Debug = true // lines are logged, passwords included: tests only
	}
	r.p.mu.Lock()
	r.irc = conn
	r.etat, r.erreur = "connexion", ""
	r.p.mu.Unlock()
	r.installer(conn)
	r.p.emitReseaux()
	if err := conn.Connect(); err != nil {
		r.p.mu.Lock()
		r.etat, r.erreur = "erreur", expliquerConnexion(err)
		r.p.mu.Unlock()
		r.p.emitReseaux()
		return errors.New(expliquerConnexion(err))
	}
	go conn.Loop()
	return nil
}

// logEcrivain: the library's log lines, to standard error.
type logEcrivain struct{ reseau string }

func (l logEcrivain) Write(b []byte) (int, error) {
	log.Debug().Str("reseau", l.reseau).Msg(strings.TrimSpace(string(b)))
	return len(b), nil
}

func expliquerConnexion(err error) string {
	s := err.Error()
	switch {
	case errors.Is(err, ircevent.SASLFailed), strings.Contains(s, "SASL"):
		return "le réseau a refusé le compte SASL (nom ou mot de passe)"
	case errors.Is(err, ircevent.ServerTimedOut):
		return "le serveur IRC ne répond pas"
	case strings.Contains(s, "certificate"), strings.Contains(s, "x509"):
		return "certificat TLS du serveur refusé : " + s
	case strings.Contains(s, "connection refused"):
		return "connexion refusée (adresse ou port ?)"
	case strings.Contains(s, "no such host"):
		return "serveur introuvable (adresse ?)"
	}
	return s
}

// envoyer: one line to the server, at the pace networks tolerate (four
// lines at once, then one per second). Blocks the caller, never the
// read loop: callbacks start a goroutine to send.
func (r *reseau) envoyer(tags map[string]string, commande string, params ...string) error {
	r.p.mu.Lock()
	conn := r.irc
	r.p.mu.Unlock()
	if conn == nil || !conn.Connected() {
		return errors.New("réseau IRC non connecté")
	}
	r.paceMu.Lock()
	now := time.Now()
	r.jetons = min(4, r.jetons+now.Sub(r.dernier).Seconds())
	r.dernier = now
	if r.jetons < 1 {
		attente := time.Duration((1 - r.jetons) * float64(time.Second))
		r.jetons = 0
		r.dernier = now.Add(attente)
		r.paceMu.Unlock()
		select {
		case <-time.After(attente):
		case <-r.p.ctx.Done():
			return r.p.ctx.Err()
		}
	} else {
		r.jetons--
		r.paceMu.Unlock()
	}
	if len(tags) > 0 {
		return conn.SendWithTags(tags, commande, params...)
	}
	return conn.Send(commande, params...)
}

// ---- Server features ----

// noterISupport: CASEMAPPING, CHANTYPES, STATUSMSG… once registered.
func (r *reseau) noterISupport() {
	r.p.mu.Lock()
	conn := r.irc
	r.p.mu.Unlock()
	if conn == nil {
		return
	}
	is := conn.ISupport()
	caps := conn.AcknowledgedCaps()
	nick := conn.CurrentNick()
	r.p.mu.Lock()
	defer r.p.mu.Unlock()
	r.isupport = is
	r.caps = map[string]bool{}
	for k := range caps {
		r.caps[k] = true
	}
	r.nick = nick
	if v := strings.ToLower(is["CASEMAPPING"]); v != "" {
		r.casemap = v
	}
	if v, ok := is["CHANTYPES"]; ok && v != "" {
		r.chantyps = v
	}
	r.statusp = is["STATUSMSG"]
}

func (r *reseau) estCanal(nom string) bool { // call with p.mu held
	return nom != "" && strings.ContainsRune(r.chantyps, rune(nom[0]))
}

func (r *reseau) plier(nom string) string { return plierCasse(r.casemap, nom) } // call with p.mu held

func (r *reseau) a(capacite string) bool { // call with p.mu held
	return r.caps[capacite]
}

// historiqueDispo: the server can give a channel's history.
func (r *reseau) historiqueDispo() bool { // call with p.mu held
	_, isup := r.isupport["CHATHISTORY"]
	return r.caps["batch"] && (r.caps["draft/chathistory"] || r.caps["chathistory"] || isup) && isup
}

// ---- Connection and state callbacks ----

func (r *reseau) installer(conn *ircevent.Connection) {
	conn.AddConnectCallback(func(ircmsg.Message) { go r.surConnexion() })
	conn.AddDisconnectCallback(func(ircmsg.Message) { r.surDeconnexion() })
	// The alternate nickname, while registering: ircevent answers 433
	// with nick_0, nick_1…; we prefer the one the user chose, once. Raw
	// callbacks run after the library's own: our NICK is the last one sent.
	conn.AddRawCallback(func(_ string, e ircmsg.Message, err error) {
		if err != nil || e.Command != ircevent.ERR_NICKNAMEINUSE || len(e.Params) < 2 {
			return
		}
		if conn.CurrentNick() == "" && r.conf.AltNick != "" && strings.EqualFold(e.Params[1], r.conf.Nick) {
			_ = conn.Send("NICK", r.conf.AltNick)
		}
	})
	r.installerMessages(conn)
	r.installerSalons(conn)
}

func (r *reseau) surConnexion() {
	r.noterISupport()
	r.p.mu.Lock()
	r.etat, r.erreur = "connecte", ""
	salons := append([]salonConf(nil), r.conf.Salons...)
	r.p.mu.Unlock()
	log.Info().Str("reseau", r.conf.ID).Msg("connecté")
	r.p.emitReseaux()
	r.p.unReseauConnecte()
	r.rejoindreTout(salons)
}

func (r *reseau) surDeconnexion() {
	r.p.mu.Lock()
	arrete := r.arrete
	if !arrete {
		r.etat = "deconnecte"
	}
	for _, c := range r.p.convs {
		if c.reseau == r.conf.ID && c.canal {
			c.rejoint = false
			c.membres = map[string]string{}
		}
	}
	r.p.mu.Unlock()
	if arrete {
		return
	}
	log.Info().Str("reseau", r.conf.ID).Msg("déconnecté")
	r.p.emitReseaux()
	r.p.aucunReseauConnecte()
}

// rejoindreTout: the saved channels, a few per JOIN line (keys aligned).
func (r *reseau) rejoindreTout(salons []salonConf) {
	sort.SliceStable(salons, func(i, j int) bool { return salons[i].Cle != "" && salons[j].Cle == "" })
	for i := 0; i < len(salons); i += 8 {
		lot := salons[i:min(i+8, len(salons))]
		var noms, cles []string
		for _, s := range lot {
			noms = append(noms, s.Nom)
			if s.Cle != "" {
				cles = append(cles, s.Cle)
			}
		}
		params := []string{strings.Join(noms, ",")}
		if len(cles) > 0 {
			params = append(params, strings.Join(cles, ","))
		}
		if err := r.envoyer(nil, "JOIN", params...); err != nil {
			return
		}
	}
}

// arreter: QUIT, and no reconnection.
func (r *reseau) arreter() {
	r.p.mu.Lock()
	r.arrete = true
	conn := r.irc
	r.p.mu.Unlock()
	if conn == nil {
		return
	}
	conn.Quit()
	// The server closes the link after QUIT; we wait for it a little.
	for i := 0; i < 60 && conn.Connected(); i++ {
		time.Sleep(50 * time.Millisecond)
	}
}

// ---- The bridge's view of all networks ----

func (p *Pont) emitReseaux() {
	type item struct {
		ID      string `json:"id"`
		Nom     string `json:"name"`
		Hote    string `json:"host"`
		Port    int    `json:"port"`
		TLS     bool   `json:"tls"`
		Nick    string `json:"nick"`
		Actuel  string `json:"current_nick,omitempty"`
		AltNick string `json:"alt_nick,omitempty"`
		SASL    bool   `json:"sasl"`
		Etat    string `json:"state"`
		Erreur  string `json:"error,omitempty"`
		Salons  int    `json:"channels"`
	}
	p.mu.Lock()
	items := []item{}
	for _, id := range p.ordre {
		r := p.reseaux[id]
		if r == nil {
			continue
		}
		items = append(items, item{
			ID: id, Nom: r.conf.Nom, Hote: r.conf.Hote, Port: r.conf.Port, TLS: r.conf.avecTLS(),
			Nick: r.conf.Nick, Actuel: r.nick, AltNick: r.conf.AltNick, SASL: r.conf.SASLUser != "",
			Etat: r.etat, Erreur: r.erreur, Salons: len(r.conf.Salons),
		})
	}
	p.mu.Unlock()
	emit("reseaux", map[string]any{"items": items, "presets": presets})
}

// unReseauConnecte: the first network registered after a start or an
// outage makes the bridge ready.
func (p *Pont) unReseauConnecte() {
	p.mu.Lock()
	deja := p.pret
	p.pret = true
	login := p.enLogin
	p.enLogin = false
	p.mu.Unlock()
	if deja {
		return
	}
	if login {
		emit("paired", nil)
	}
	p.emitAccount()
	emitState("ready")
}

func (p *Pont) aucunReseauConnecte() {
	p.mu.Lock()
	for _, r := range p.reseaux {
		if r.etat == "connecte" {
			p.mu.Unlock()
			return
		}
	}
	was := p.pret
	p.pret = false
	vide := len(p.reseaux) == 0
	p.mu.Unlock()
	if vide {
		emitState("unpaired")
	} else if was {
		emitState("reconnecting")
	}
}

func (p *Pont) emitAccount() {
	p.mu.Lock()
	var noms []string
	nick := ""
	for _, id := range p.ordre {
		if r := p.reseaux[id]; r != nil {
			noms = append(noms, r.conf.Nom)
			if nick == "" {
				nick = firstOf(r.nick, r.conf.Nick)
			}
		}
	}
	p.mu.Unlock()
	if nick == "" {
		return
	}
	emit("account", map[string]any{"service": serviceName(), "name": nick + " (" + strings.Join(noms, ", ") + ")", "id": nick, "email": ""})
}

// demarrerReseau: connects a known network, retrying with an increasing
// wait as long as the first attempt fails (no network at launch…).
func (p *Pont) demarrerReseau(r *reseau) {
	delay := 30 * time.Second
	for {
		err := r.connecter()
		if err == nil {
			return
		}
		log.Warn().Str("reseau", r.conf.ID).Str("err", err.Error()).Msg("connexion")
		p.aucunReseauConnecte()
		select {
		case <-time.After(delay):
		case <-p.ctx.Done():
			return
		}
		p.mu.Lock()
		arrete := r.arrete || p.reseaux[r.conf.ID] != r
		p.mu.Unlock()
		if arrete {
			return
		}
		delay = min(delay*2, 10*time.Minute)
	}
}

// ajouterReseau: "login" and "ajouter_reseau". A new network is only kept
// if it connects; an existing one is updated and reconnected.
func (p *Pont) ajouterReseau(cmd Cmd) {
	if cmd.Reseau == nil {
		emitErr("login", errors.New("IRC : indiquez un réseau (« reseau » : preset ou host, nick)"))
		return
	}
	c := *cmd.Reseau
	if err := c.normaliser(); err != nil {
		emitErr("login", err)
		return
	}
	p.mu.Lock()
	ancien := p.reseaux[c.ID]
	if ancien != nil && c.Salons == nil {
		c.Salons = ancien.conf.Salons
	}
	if ancien != nil && c.SASLPass == "" && c.SASLUser == ancien.conf.SASLUser {
		c.SASLPass = ancien.conf.SASLPass // unchanged account: keep its password
	}
	premier := len(p.reseaux) == 0
	if premier {
		p.enLogin = true
	}
	p.mu.Unlock()
	if ancien != nil {
		ancien.arreter()
	}
	if premier {
		emitState("pairing")
	}
	r := p.nouveauReseau(c)
	p.mu.Lock()
	p.reseaux[c.ID] = r
	if ancien == nil {
		p.ordre = append(p.ordre, c.ID)
	}
	p.mu.Unlock()
	if err := r.connecter(); err != nil {
		log.Warn().Str("reseau", c.ID).Str("err", err.Error()).Msg("login")
		emitErr("login", fmt.Errorf("%s : %s", c.Nom, err.Error()))
		if ancien == nil {
			p.mu.Lock()
			delete(p.reseaux, c.ID)
			p.ordre = sansElement(p.ordre, c.ID)
			p.enLogin = false
			vide := len(p.reseaux) == 0
			p.mu.Unlock()
			p.emitReseaux()
			if vide {
				emitState("unpaired")
			}
			return
		}
		go p.demarrerReseau(r) // an existing network keeps trying
	}
	p.sauverReseaux()
	p.emitAccount()
}

func sansElement(l []string, x string) []string {
	out := l[:0]
	for _, v := range l {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}

// retirerReseau: QUIT, then the network and its conversations are forgotten.
func (p *Pont) retirerReseau(id string) {
	p.mu.Lock()
	r := p.reseaux[id]
	p.mu.Unlock()
	if r == nil {
		emitErr("retirer_reseau", fmt.Errorf("réseau inconnu : %q", id))
		return
	}
	r.arreter()
	p.mu.Lock()
	delete(p.reseaux, id)
	p.ordre = sansElement(p.ordre, id)
	var parties []string
	for cid, c := range p.convs {
		if c.reseau == id {
			parties = append(parties, cid)
		}
	}
	p.mu.Unlock()
	for _, cid := range parties {
		p.oublierConv(cid)
		emit("deleted", map[string]any{"conv": cid})
	}
	p.sauverReseaux()
	p.emitReseaux()
	p.emitAccount()
	p.aucunReseauConnecte()
}

// reseauDe: the network of a conversation id ("libera/#go" → libera).
func (p *Pont) reseauDe(conv string) *reseau {
	i := strings.IndexByte(conv, '/')
	if i <= 0 {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reseaux[conv[:i]]
}

// reseauParDefaut: the asked one, otherwise the first connected one,
// otherwise the first one.
func (p *Pont) reseauParDefaut(id string) *reseau {
	p.mu.Lock()
	defer p.mu.Unlock()
	if id != "" {
		return p.reseaux[strings.TrimPrefix(id, "n:")]
	}
	for _, rid := range p.ordre {
		if r := p.reseaux[rid]; r != nil && r.etat == "connecte" {
			return r
		}
	}
	if len(p.ordre) > 0 {
		return p.reseaux[p.ordre[0]]
	}
	return nil
}

// nomSaisi: the name a client may have filled from the typed address.
func nomSaisi(p *preset) string { return p.ID }
