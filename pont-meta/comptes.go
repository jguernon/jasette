// Several accounts in one bridge.
//
// Based on pont-matrix/comptes.go. Messenger also routes presence, senders,
// stories and encrypted history, and checks the Facebook identity on login.
// The first account (« 1 ») runs in this process, exactly as when there was
// only one: same folder, same ids. Each other account is this same program
// started again (JASETTE_COMPTE=<n>) with its own folders,
// <data>/comptes/<service>/<n>/ and <media>/comptes/<service>-<n>/. This
// process sits between them and the UI:
//
//   - ids: what comes from account n carries « n~ » in front (conversations,
//     parents, media, people found), and is stripped on the way back, so a
//     command goes to the right account by itself. Account 1 has no prefix.
//   - one state for the service (the best of the accounts'), one list of
//     conversations (merged), one answer per search.
//   - {"ev":"comptes","items":[{"id","name","address","state","needs_key",
//     "avatar"}]}: the known accounts, replayable. With two or more, each
//     conversation and each person found says whose it is (« account »).
//   - {"cmd":"login",…,"compte":"nouveau"} adds an account (or "compte":"2"
//     to sign in again to that one); {"cmd":"unpair","compte":"2"} removes
//     one. Messenger requires a target with multiple profiles. paired, login_step, error and
//     cle_recuperation carry « compte » when they come from one account.
//
// Passwords and tokens are never logged.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	mcPremier    = "1"
	mcNouveau    = "nouveau"
	mcVariable   = "JASETTE_COMPTE"
	mcAttenteMax = 4 * time.Second // answers of a search
)

// mcAlerte: something worth a line in the log (never a secret).
func mcAlerte(msg string, err error) {
	log.Warn().Err(err).Msg("comptes : " + msg)
}

// mcCompte: one account. Under mcMulti.mu, except envoi.
type mcCompte struct {
	profil  string
	attente string // Facebook profile being authenticated, never its cookies
	stories []map[string]any
	id      string
	nom     string
	adresse string
	avatar  string
	// connu: signed in at least once and not removed since: in the list.
	connu  bool
	etat   string
	besoin bool // Matrix: its recovery key is awaited
	compte map[string]any
	// retrait: the UI asked to remove it; the next « unpaired » does it.
	retrait bool
	// listes: its last conversation lists (« » inbox, « archive »), ids as
	// the UI sees them.
	listes map[string][]map[string]any

	envoi chan []byte
	fin   chan struct{} // closed: the process must stop
	mort  chan struct{} // closed: it has stopped
}

// mcReponse: a search sent to several accounts, its answers so far.
type mcReponse struct {
	ev     string
	champs map[string]any
	items  map[string][]any // per account
	manque int
	parti  bool // already sent once (late answers then complete it)
}

type mcProcessus struct {
	entree io.WriteCloser
	sortie io.Reader
	fin    func() error // waits for its end
	tuer   func()
}

type mcMulti struct {
	mu       sync.Mutex
	service  string
	data     string
	media    string
	sortie   io.Writer
	premier  *mcCompte   // account 1, in this process; never replaced
	comptes  []*mcCompte // ordered, the first one first
	suivant  int
	dernier  map[string]string // last state and comptes sent
	recherch map[string]*mcReponse
	// connexion: the account whose login is in progress (Mastodon's code).
	connexion string
	lancer    func(m *mcMulti, id string) (*mcProcessus, error)
}

// mcDemarrer: where this process's account reads its commands and writes its
// events. For an extra account, plainly stdin and stdout.
func mcDemarrer(service, data, media string) (io.Reader, io.Writer) {
	if os.Getenv(mcVariable) != "" {
		return os.Stdin, os.Stdout
	}
	m := mcNouvelle(service, data, media, os.Stdout)
	return m.demarrer(os.Stdin), mcEcrivain{m}
}

func mcNouvelle(service, data, media string, sortie io.Writer) *mcMulti {
	m := &mcMulti{service: service, data: data, media: media, sortie: sortie, suivant: 2,
		dernier: map[string]string{}, recherch: map[string]*mcReponse{}, lancer: mcLancer}
	m.premier = mcCompteNeuf(mcPremier)
	m.comptes = []*mcCompte{m.premier}
	m.charger()
	if service == "messenger" {
		if s := loadSession(); s != nil && s.UserID > 0 {
			m.premier.profil = idStr(s.UserID)
			m.premier.nom = s.Name
			m.premier.connu = true
		}
	}
	return m
}

func mcCompteNeuf(id string) *mcCompte {
	return &mcCompte{id: id, etat: "unpaired", listes: map[string][]map[string]any{},
		envoi: make(chan []byte, 256), fin: make(chan struct{}), mort: make(chan struct{})}
}

// demarrer starts the other accounts and routes stdin; returns the first
// account's commands.
func (m *mcMulti) demarrer(entree io.Reader) io.Reader {
	lecture, ecriture := io.Pipe()
	m.mu.Lock()
	premier := m.premier
	for _, c := range m.comptes[1:] {
		c.etat = "connecting"
		go m.boucle(c)
	}
	m.direComptes()
	m.mu.Unlock()
	go func() {
		for l := range premier.envoi {
			if _, err := ecriture.Write(append(l, '\n')); err != nil {
				return
			}
		}
		_ = ecriture.Close()
	}()
	go func() {
		lu := bufio.NewScanner(entree)
		lu.Buffer(make([]byte, 1<<20), 1<<20)
		for lu.Scan() {
			l := bytes.TrimSpace(lu.Bytes())
			if len(l) > 0 {
				m.commande(append([]byte{}, l...))
			}
		}
		// The UI is gone: everyone stops (an extra account sees its own
		// standard input close).
		m.mu.Lock()
		for _, c := range m.comptes[1:] {
			close(c.fin)
		}
		m.comptes = m.comptes[:1]
		m.mu.Unlock()
		close(premier.envoi)
	}()
	return lecture
}

// ---- On disk: which accounts there are ----

func (m *mcMulti) dossier() string { return filepath.Join(m.data, "comptes", m.service) }

func (m *mcMulti) dossiersDe(id string) (string, string) {
	return filepath.Join(m.dossier(), id), filepath.Join(m.media, "comptes", m.service+"-"+id)
}

type mcGarde struct {
	Profil  string `json:"profil,omitempty"`
	ID      string `json:"id"`
	Nom     string `json:"nom"`
	Adresse string `json:"adresse"`
}

type mcFichier struct {
	Suivant int       `json:"suivant"`
	Comptes []mcGarde `json:"comptes"`
}

// charger: comptes.json and the last lists (so that the merged list is whole
// before every account has answered). Folders of abandoned logins are erased.
func (m *mcMulti) charger() {
	var f mcFichier
	b, err := os.ReadFile(filepath.Join(m.dossier(), "comptes.json"))
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			mcAlerte("comptes.json illisible", err)
		}
		return // nothing erased without a readable list
	}
	m.suivant = max(2, f.Suivant)
	gardes := map[string]bool{}
	for _, g := range f.Comptes {
		n, err := strconv.Atoi(g.ID)
		if err != nil || n < 1 || gardes[g.ID] {
			continue
		}
		gardes[g.ID] = true
		c := m.comptes[0]
		if g.ID != mcPremier {
			c = mcCompteNeuf(g.ID)
			m.comptes = append(m.comptes, c)
			m.suivant = max(m.suivant, n+1)
		}
		c.nom, c.adresse, c.connu, c.profil = g.Nom, g.Adresse, true, g.Profil
	}
	listes := map[string]map[string][]map[string]any{}
	if b, err := os.ReadFile(filepath.Join(m.dossier(), "listes.json")); err == nil && mcLire(b, &listes) == nil {
		for _, c := range m.comptes {
			if l := listes[c.id]; l != nil {
				c.listes = l
			}
		}
	}
	entrees, _ := os.ReadDir(m.dossier())
	for _, e := range entrees {
		if n, err := strconv.Atoi(e.Name()); err == nil && n > 1 && e.IsDir() && !gardes[e.Name()] {
			m.effacer(e.Name())
		}
	}
}

// garder: call under m.mu.
func (m *mcMulti) garder() {
	if len(m.comptes) == 1 {
		// A single account: nothing to keep here, as before.
		if _, err := os.Stat(m.dossier()); err != nil {
			return
		}
	}
	f := mcFichier{Suivant: m.suivant, Comptes: []mcGarde{}}
	for _, c := range m.comptes {
		if c.connu {
			f.Comptes = append(f.Comptes, mcGarde{ID: c.id, Nom: c.nom, Adresse: c.adresse, Profil: c.profil})
		}
	}
	m.ecrire("comptes.json", f)
}

// garderListes: call under m.mu.
func (m *mcMulti) garderListes() {
	if !m.plusieurs() {
		_ = os.Remove(filepath.Join(m.dossier(), "listes.json"))
		return
	}
	l := map[string]map[string][]map[string]any{}
	for _, c := range m.comptes {
		if c.connu {
			l[c.id] = c.listes
		}
	}
	m.ecrire("listes.json", l)
}

func (m *mcMulti) ecrire(nom string, v any) {
	b, err := json.Marshal(v)
	if err == nil {
		err = os.MkdirAll(m.dossier(), 0o700)
	}
	if err == nil {
		err = writeWhole(filepath.Join(m.dossier(), nom), b)
	}
	if err != nil {
		mcAlerte("écriture de "+nom, err)
	}
}

// effacer: an extra account's own folders, nothing else.
func (m *mcMulti) effacer(id string) {
	if n, err := strconv.Atoi(id); err != nil || n < 2 {
		return
	}
	d, media := m.dossiersDe(id)
	for _, x := range []string{d, media} {
		if err := os.RemoveAll(x); err != nil {
			mcAlerte("dossier d'un compte retiré", err)
		}
	}
}

// ---- The other accounts' processes ----

func mcLancer(m *mcMulti, id string) (*mcProcessus, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	d, media := m.dossiersDe(id)
	for _, x := range []string{d, media} {
		if err := os.MkdirAll(x, 0o700); err != nil {
			return nil, err
		}
	}
	p := exec.Command(exe)
	// The last one wins: these replace the server's.
	p.Env = append(os.Environ(), mcVariable+"="+id, "JASETTE_DATA="+d, "JASETTE_MEDIA="+media)
	p.Stderr = os.Stderr
	entree, err := p.StdinPipe()
	if err != nil {
		return nil, err
	}
	sortie, err := p.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := p.Start(); err != nil {
		return nil, err
	}
	return &mcProcessus{entree: entree, sortie: sortie, fin: p.Wait, tuer: func() { _ = p.Process.Kill() }}, nil
}

// boucle: runs an extra account's process, restarted if it dies.
func (m *mcMulti) boucle(c *mcCompte) {
	defer close(c.mort)
	attente := time.Second
	for {
		debut := time.Now()
		err := m.executer(c)
		select {
		case <-c.fin:
			return
		default:
		}
		mcAlerte("le pont du compte "+c.id+" s'est arrêté, relance", err)
		m.recu(c, []byte(`{"ev":"state","state":"reconnecting"}`))
		if time.Since(debut) > time.Minute {
			attente = time.Second
		}
		select {
		case <-time.After(attente):
		case <-c.fin:
			return
		}
		attente = min(attente*2, time.Minute)
	}
}

func (m *mcMulti) executer(c *mcCompte) error {
	p, err := m.lancer(m, c.id)
	if err != nil {
		return err
	}
	fini := make(chan struct{})
	ecrit := make(chan struct{})
	go func() {
		defer close(ecrit)
		defer p.entree.Close()
		for {
			select {
			case l := <-c.envoi:
				if _, err := p.entree.Write(append(l, '\n')); err != nil {
					return
				}
			case <-fini:
				return
			case <-c.fin:
				// Its standard input closes: it stops cleanly, or is stopped.
				go func() {
					select {
					case <-fini:
					case <-time.After(5 * time.Second):
						p.tuer()
					}
				}()
				return
			}
		}
	}()
	lu := bufio.NewReader(p.sortie)
	for {
		l, err := lu.ReadBytes('\n')
		if l = bytes.TrimSpace(l); len(l) > 0 {
			m.recu(c, l)
		}
		if err != nil {
			break
		}
	}
	err = p.fin()
	close(fini)
	<-ecrit
	return err
}

// ---- Ids ----

func mcPrefixe(id, s string) string {
	if id == mcPremier || s == "" {
		return s
	}
	return id + "~" + s
}

// parId: call under m.mu.
func (m *mcMulti) parId(id string) *mcCompte {
	for _, c := range m.comptes {
		if c.id == id {
			return c
		}
	}
	return nil
}

// separer: « 2~!abc:matrix.org » → account 2 and « !abc:matrix.org ». Only an
// account that exists counts: anything else is the id itself. Under m.mu.
func (m *mcMulti) separer(s string) (*mcCompte, string) {
	if id, reste, ok := strings.Cut(s, "~"); ok && id != mcPremier {
		if c := m.parId(id); c != nil {
			return c, reste
		}
	}
	return nil, s
}

func mcLire(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	return d.Decode(v)
}

func mcTexte(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func mcObjets(v any) []map[string]any {
	l, _ := v.([]any)
	r := make([]map[string]any, 0, len(l))
	for _, x := range l {
		if o, ok := x.(map[string]any); ok {
			r = append(r, o)
		}
	}
	return r
}

// mcPrefixer: these fields of o, as the UI must see them.
func mcPrefixer(id string, o map[string]any, champs ...string) {
	for _, k := range champs {
		if s := mcTexte(o, k); s != "" {
			o[k] = mcPrefixe(id, s)
		}
	}
}

func mcPrefixerMessage(id string, o map[string]any) {
	mcPrefixer(id, o, "conv", "sender_id")
	for _, a := range mcObjets(o["attachments"]) {
		mcPrefixer(id, a, "media_id")
	}
}

// ---- The UI's commands ----

// defaut: the account of a command that names none: the first one signed in,
// otherwise account 1. Under m.mu.
func (m *mcMulti) defaut() *mcCompte {
	for _, c := range m.comptes {
		if c.connu && c.etat != "unpaired" {
			return c
		}
	}
	for _, c := range m.comptes {
		if c.connu {
			return c
		}
	}
	return m.comptes[0]
}

// plusieurs: more than one known account. Under m.mu.
func (m *mcMulti) plusieurs() bool {
	n := 0
	for _, c := range m.comptes {
		if c.connu {
			n++
		}
	}
	return n > 1
}

func (m *mcMulti) commande(brut []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var cmd map[string]any
	if err := mcLire(brut, &cmd); err != nil || cmd == nil {
		m.remettre(m.comptes[0], brut) // it says itself that it can't read it
		return
	}
	nom := mcTexte(cmd, "cmd")
	compte := mcTexte(cmd, "compte")
	delete(cmd, "compte")
	if nom == "quit" {
		m.remettre(m.comptes[0], brut)
		return
	}

	var vers *mcCompte
	var profil string
	if nom == "login" {
		if m.service == "messenger" {
			cookies, _ := cmd["cookies"].(map[string]any)
			profil = mcTexte(cookies, "c_user")
			cible := compte
			if cible == "" {
				cible = mcPremier
			}
			if profil == "" {
				m.refusCompte("login", "Identité Messenger manquante.")
				return
			}
			for _, c := range m.comptes {
				if c.attente != "" && (c.attente == profil || c.id == cible) {
					m.refusCompte("login", "Une connexion Messenger est déjà en cours.")
					return
				}
				if c.profil == profil && c.id != cible {
					m.refusCompte("login", "Ce compte Messenger est déjà connecté.")
					return
				}
				if c.id == cible && c.profil != "" && c.profil != profil && c.connu {
					m.refusCompte("login", "Ce profil ne correspond pas au compte choisi.")
					return
				}
			}
		}
		vers = m.pourConnexion(compte)
		if vers != nil {
			vers.attente = profil
		}
	} else if compte != "" {
		vers = m.parId(compte)
	}
	if compte != "" && vers == nil {
		m.emettre(map[string]any{"ev": "error", "where": nom, "text": "compte inconnu", "code": "compte_inconnu", "compte": compte})
		return
	}

	// The account in the ids: the conversation's first, it is never ambiguous.
	champs := []string{"conv", "media_id", "parent", "server"}
	switch nom {
	case "new", "rejoindre_salon", "quitter_salon":
		champs = append(champs, "number", "id")
		if nom == "new" {
			champs = append(champs, "text") // the person's id, for some clients
		}
	}
	melange := false
	prendre := func(s string) string {
		c, reste := m.separer(s)
		if c == nil && m.service == "messenger" {
			if prefixe, _, ok := strings.Cut(s, "~"); ok {
				if _, err := strconv.Atoi(prefixe); err == nil {
					melange = true
					return s
				}
			}
			c = m.premier
			if !c.connu && m.plusieurs() {
				melange = true
				return s
			}
		}
		if c == nil {
			return s
		}
		melange = melange || vers != nil && vers != c
		vers = c
		return reste
	}
	for _, k := range champs {
		if s := mcTexte(cmd, k); s != "" {
			cmd[k] = prendre(s)
		}
	}
	if l, ok := cmd["members"].([]any); ok {
		avec := 0
		for i, x := range l {
			if s, ok := x.(string); ok {
				r := prendre(s)
				if r != s {
					avec++
				}
				l[i] = r
			}
		}
		melange = melange || avec > 0 && avec < len(l)
	}
	if melange {
		m.emettre(map[string]any{"ev": "error", "where": nom, "code": "comptes_melanges",
			"text": "Ces personnes ne sont pas du même compte : choisis-les d'un seul compte."})
		return
	}

	if m.service == "messenger" && vers == nil && m.plusieurs() && (nom == "unpair" || nom == "logout" || nom == "history_pin") {
		m.refusCompte(nom, "Choisis le compte Messenger concerné.")
		return
	}
	if vers == nil {
		switch nom {
		case "unpair", "logout":
			for _, c := range append([]*mcCompte{}, m.comptes...) {
				if c.connu || c.id == mcPremier && m.service != "messenger" {
					m.deconnecter(c, cmd)
				}
			}
			return
		case "conversations", "presence", "stories":
			m.aTous(cmd)
			return
		case "search", "search_messages", "serveurs_salons", "contacts":
			m.demander(nom, cmd)
			return
		case "login_code":
			vers = m.parId(m.connexion)
		case "cle_recuperation":
			for _, c := range m.comptes {
				if c.besoin {
					vers = c
					break
				}
			}
		}
		if vers == nil {
			vers = m.defaut()
		}
	}
	if nom == "unpair" || nom == "logout" {
		m.deconnecter(vers, cmd)
		return
	}
	m.transmettre(vers, cmd)
}

// pourConnexion: the account a login is for. Under m.mu.
func (m *mcMulti) pourConnexion(compte string) *mcCompte {
	var c *mcCompte
	switch compte {
	case "":
		// An app that knows nothing of several accounts: the first one.
		c = m.comptes[0]
	case mcNouveau:
		for _, x := range m.comptes {
			if !x.connu && x.attente == "" {
				c = x // account 1 never signed in, or a login that failed
				break
			}
		}
		if c == nil {
			c = mcCompteNeuf(strconv.Itoa(m.suivant))
			m.suivant++
			m.comptes = append(m.comptes, c)
			go m.boucle(c)
		}
	default:
		c = m.parId(compte)
	}
	if c != nil {
		c.retrait = false
		m.connexion = c.id
	}
	return c
}

func (m *mcMulti) deconnecter(c *mcCompte, cmd map[string]any) {
	c.retrait = true
	m.transmettre(c, cmd)
}

func (m *mcMulti) transmettre(c *mcCompte, cmd map[string]any) {
	if b, err := json.Marshal(cmd); err == nil {
		m.remettre(c, b)
	}
}

// remettre: never blocks (m.mu is held).
func (m *mcMulti) remettre(c *mcCompte, l []byte) {
	select {
	case c.envoi <- l:
	default:
		mcAlerte("trop de commandes en attente pour le compte "+c.id, nil)
	}
}

func (m *mcMulti) aTous(cmd map[string]any) int {
	n := 0
	for _, c := range m.comptes {
		if c.connu || c.id == mcPremier {
			m.transmettre(c, cmd)
			n++
		}
	}
	return n
}

// ---- Searches: one question, several accounts, one answer ----

func mcCleReponse(ev string, o map[string]any) string {
	if ev == "serveurs_salons" {
		return ev + "\x00" + mcTexte(o, "req")
	}
	if ev == "contacts" {
		return ev
	}
	q := mcTexte(o, "query")
	if q == "" {
		q = mcTexte(o, "text")
	}
	return ev + "\x00" + strings.TrimSpace(q)
}

func (m *mcMulti) demander(nom string, cmd map[string]any) {
	if !m.plusieurs() {
		m.transmettre(m.defaut(), cmd)
		return
	}
	cle := mcCleReponse(nom, cmd)
	r := &mcReponse{ev: nom, items: map[string][]any{}}
	m.recherch[cle] = r
	for _, c := range m.comptes {
		// An account that isn't there answers with nothing, or late.
		if c.connu {
			m.transmettre(c, cmd)
			if c.etat == "ready" {
				r.manque++
			}
		}
	}
	time.AfterFunc(mcAttenteMax, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.recherch[cle] == r && !r.parti && r.champs != nil {
			m.direReponse(r)
		}
	})
	// Late answers are welcome for a while, then forgotten.
	time.AfterFunc(time.Minute, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.recherch[cle] == r {
			delete(m.recherch, cle)
		}
	})
}

func (m *mcMulti) repondu(c *mcCompte, ev string, o map[string]any) {
	items, _ := o["items"].([]any)
	r := m.recherch[mcCleReponse(ev, o)]
	if r == nil {
		m.emettre(o)
		return
	}
	if _, deja := r.items[c.id]; !deja && c.etat == "ready" {
		r.manque--
	}
	r.items[c.id] = items
	if r.champs == nil {
		r.champs = map[string]any{}
		for k, v := range o {
			if k != "items" {
				r.champs[k] = v
			}
		}
	}
	if r.manque <= 0 || r.parti {
		m.direReponse(r)
	}
}

func (m *mcMulti) direReponse(r *mcReponse) {
	r.parti = true
	tous := []any{}
	defaut := false
	for _, c := range m.comptes {
		for _, x := range r.items[c.id] {
			if o, ok := x.(map[string]any); ok && o["default"] == true {
				// Only one default room server.
				if defaut {
					delete(o, "default")
				}
				defaut = true
			}
			tous = append(tous, x)
		}
	}
	o := map[string]any{"items": tous}
	for k, v := range r.champs {
		o[k] = v
	}
	m.emettre(o)
}

// ---- The accounts' events ----

// mcEcrivain: the first account's events (emit writes one line at a time).
type mcEcrivain struct{ m *mcMulti }

func (e mcEcrivain) Write(b []byte) (int, error) {
	if l := bytes.TrimSpace(b); len(l) > 0 {
		e.m.recu(e.m.premier, append([]byte{}, l...))
	}
	return len(b), nil
}

func (m *mcMulti) emettre(o map[string]any) {
	if b, err := json.Marshal(o); err == nil {
		m.ecrireLigne(b)
	}
}

func (m *mcMulti) ecrireLigne(b []byte) {
	_, _ = m.sortie.Write(append(b, '\n'))
}

func (m *mcMulti) recu(c *mcCompte, ligne []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.parId(c.id) != c {
		return // removed meanwhile
	}
	var tete struct {
		Ev string `json:"ev"`
	}
	if err := json.Unmarshal(ligne, &tete); err != nil {
		mcAlerte("ligne illisible du compte "+c.id, err)
		return
	}
	premier := c.id == mcPremier
	var o map[string]any
	lire := func() bool {
		if err := mcLire(ligne, &o); err != nil {
			mcAlerte("ligne illisible du compte "+c.id, err)
			return false
		}
		return true
	}
	switch tete.Ev {
	case "hello":
		if premier {
			m.ecrireLigne(ligne)
		}
	case "state":
		if lire() {
			m.etat(c, mcTexte(o, "state"))
		}
	case "account":
		if lire() {
			m.identite(c, o)
		}
	case "avatar_moi":
		if lire() {
			c.avatar = mcTexte(o, "path")
			if m.defaut() == c {
				m.ecrireLigne(ligne)
			}
			m.direComptes()
		}
	case "chiffrement":
		if !lire() {
			return
		}
		c.besoin = o["needs_key"] == true
		o["needs_key"] = false
		for _, x := range m.comptes {
			if x.besoin {
				o["needs_key"] = true
			}
		}
		m.emettre(o)
		m.direComptes()
	case "conversations":
		if !lire() {
			return
		}
		dossier := mcTexte(o, "folder")
		l := mcObjets(o["items"])
		for _, x := range l {
			mcPrefixer(c.id, x, "id", "parent")
		}
		c.listes[dossier] = l
		if !m.plusieurs() {
			m.emettre(o)
			return
		}
		m.direListe(dossier)
		m.garderListes()
	case "conversation":
		if !lire() {
			return
		}
		if x, ok := o["item"].(map[string]any); ok {
			mcPrefixer(c.id, x, "id", "parent")
			c.retenir(x)
			m.signer(c, x)
		}
		m.emettre(o)
	case "search", "search_messages", "serveurs_salons", "contacts":
		if !lire() {
			return
		}
		for _, x := range mcObjets(o["items"]) {
			if tete.Ev == "search_messages" {
				mcPrefixerMessage(c.id, x)
				if i, ok := x["item"].(map[string]any); ok {
					mcPrefixerMessage(c.id, i)
				}
			} else {
				mcPrefixer(c.id, x, "id")
			}
			m.signer(c, x)
		}
		m.repondu(c, tete.Ev, o)
	case "paired":
		if !lire() {
			return
		}
		if c.attente != "" {
			c.profil, c.attente = c.attente, ""
		}
		m.connaitre(c)
		// The server treats paired as replacing the entire service and
		// clears its auto-clean rules. An additional login is account-local.
		if m.service == "messenger" && m.plusieurs() {
			m.direComptes()
			return
		}
		o["compte"] = c.id
		m.emettre(o)
		if m.dernier["state"] == "ready" {
			// The service stays as it was: an app takes « paired » for the
			// beginning of a connection, and no new state would follow.
			m.emettre(map[string]any{"ev": "state", "state": "ready"})
		}
	case "history_pin":
		if lire() {
			c.besoin = o["needed"] == true || c.besoin && o["ok"] != true && o["declined"] != true
			o["compte"] = c.id
			m.emettre(o)
			m.direComptes()
		}
	case "presence":
		if lire() {
			if item, ok := o["item"].(map[string]any); ok {
				mcPrefixer(c.id, item, "conv", "user")
			}
			m.emettre(o)
		}
	case "sender_avatar":
		if lire() {
			mcPrefixer(c.id, o, "id")
			m.emettre(o)
		}
	case "stories":
		if lire() {
			c.stories = mcObjets(o["items"])
			for _, item := range c.stories {
				mcPrefixer(c.id, item, "conv", "user")
			}
			m.direStories()
		}
	case "note_moi":
		if c == m.defaut() {
			m.ecrireLigne(ligne)
		}
	case "error", "login_step", "cle_recuperation":
		if !lire() {
			return
		}
		if mcTexte(o, "where") == "login" {
			c.attente = ""
		}
		o["compte"] = c.id
		mcPrefixer(c.id, o, "conv")
		if strings.Contains(mcTexte(o, "where"), "salon") {
			mcPrefixer(c.id, o, "id")
		}
		m.emettre(o)
	case "deleted":
		if !lire() {
			return
		}
		mcPrefixer(c.id, o, "conv")
		c.oublier(mcTexte(o, "conv"))
		m.emettre(o)
	default:
		if premier {
			m.ecrireLigne(ligne)
			return
		}
		if !lire() {
			return
		}
		mcPrefixer(c.id, o, "conv", "media_id")
		switch tete.Ev {
		case "message":
			if x, ok := o["item"].(map[string]any); ok {
				mcPrefixerMessage(c.id, x)
			}
		case "messages":
			for _, x := range mcObjets(o["items"]) {
				mcPrefixerMessage(c.id, x)
			}
		case "salons":
			mcPrefixer(c.id, o, "server")
			for _, x := range mcObjets(o["items"]) {
				mcPrefixer(c.id, x, "id", "parent")
			}
		case "salon_rejoint", "salon_quitte":
			mcPrefixer(c.id, o, "id")
		}
		m.emettre(o)
	}
}

// signer: whose it is, when there are several accounts.
func (m *mcMulti) signer(c *mcCompte, o map[string]any) {
	delete(o, "account")
	if m.plusieurs() {
		o["account"] = m.etiquette(c)
	}
}

// etiquette: short, what tells this account from the others: its server, or
// the user if another account is on the same server, or else the address.
func (m *mcMulti) etiquette(c *mcCompte) string {
	if c.adresse == "" {
		return c.nom
	}
	qui, ou := mcParties(c.adresse)
	seulOu, seulQui := ou != "", qui != ""
	for _, x := range m.comptes {
		if x == c || !x.connu || x.adresse == "" {
			continue
		}
		q, o := mcParties(x.adresse)
		seulOu = seulOu && !strings.EqualFold(o, ou)
		seulQui = seulQui && !strings.EqualFold(q, qui)
	}
	switch {
	case seulOu:
		return ou
	case seulQui:
		return qui
	}
	return c.adresse
}

// mcParties: the user and the server of an address: « @me:matrix.org »,
// « @me@mastodon.social », « me@jabber.org », « me@x.org · chat.x.org ».
func mcParties(adresse string) (qui, ou string) {
	if q, o, ok := strings.Cut(adresse, " · "); ok {
		return q, o
	}
	if i := strings.LastIndex(adresse, "@"); i > 0 {
		return adresse[:i], adresse[i+1:]
	}
	if q, o, ok := strings.Cut(adresse, ":"); ok && strings.HasPrefix(adresse, "@") {
		return q, o
	}
	return adresse, ""
}

// retenir: a new or changed conversation, in the kept list.
func (c *mcCompte) retenir(x map[string]any) {
	id := mcTexte(x, "id")
	c.oublier(id)
	dossier := ""
	if x["archived"] == true {
		dossier = "archive"
	}
	if l, ok := c.listes[dossier]; ok {
		c.listes[dossier] = append([]map[string]any{x}, l...)
	}
}

func (c *mcCompte) oublier(conv string) {
	for d, l := range c.listes {
		r := make([]map[string]any, 0, len(l))
		for _, x := range l {
			if mcTexte(x, "id") != conv {
				r = append(r, x)
			}
		}
		c.listes[d] = r
	}
}

func mcTemps(o map[string]any) int64 {
	n, _ := o["time"].(json.Number)
	t, _ := n.Int64()
	return t
}

// direListe: the accounts' conversations together, newest first.
func (m *mcMulti) direListe(dossier string) {
	tous := []map[string]any{}
	for _, c := range m.comptes {
		if !c.connu {
			continue
		}
		for _, x := range c.listes[dossier] {
			m.signer(c, x)
			tous = append(tous, x)
		}
	}
	sort.SliceStable(tous, func(i, j int) bool { return mcTemps(tous[i]) > mcTemps(tous[j]) })
	o := map[string]any{"ev": "conversations", "items": tous}
	if dossier != "" {
		o["folder"] = dossier
	}
	m.emettre(o)
}

func (m *mcMulti) direListes() {
	dossiers := map[string]bool{}
	for _, c := range m.comptes {
		for d := range c.listes {
			dossiers[d] = true
		}
	}
	for _, d := range []string{"", "archive"} {
		if dossiers[d] {
			m.direListe(d)
		}
	}
}

// ---- States and identities ----

func (m *mcMulti) etat(c *mcCompte, etat string) {
	c.etat = etat
	// « connecting » is said at startup, with a kept session: the first account
	// is signed in even while its server can't be reached.
	if etat == "ready" || etat == "connecting" && c == m.premier {
		m.connaitre(c)
	}
	if etat == "unpaired" && c.retrait {
		m.retirer(c)
	}
	m.direEtat()
	m.direComptes()
}

// direEtat: the service's state, the best of its accounts'.
func (m *mcMulti) direEtat() {
	rang := func(e string) int {
		for i, x := range []string{"unpaired", "pairing", "reconnecting", "connecting"} {
			if e == x {
				return i
			}
		}
		if e == "ready" {
			return 9
		}
		return 5
	}
	connus := false
	for _, c := range m.comptes {
		connus = connus || c.connu
	}
	meilleur := "unpaired"
	for _, c := range m.comptes {
		// A login in progress isn't the service's state, once it has accounts.
		if connus && !c.connu {
			continue
		}
		if rang(c.etat) > rang(meilleur) {
			meilleur = c.etat
		}
	}
	// A single account repeats its states as they come, as before.
	if m.plusieurs() && m.dernier["state"] == meilleur {
		return
	}
	m.dernier["state"] = meilleur
	m.emettre(map[string]any{"ev": "state", "state": meilleur})
}

// direComptes: only when something changed.
func (m *mcMulti) direComptes() {
	items := []map[string]any{}
	for _, c := range m.comptes {
		if !c.connu {
			continue
		}
		x := map[string]any{"id": c.id, "name": c.nom, "address": c.adresse, "state": c.etat}
		if c.besoin {
			x["needs_key"] = true
		}
		if c.avatar != "" {
			x["avatar"] = c.avatar
		}
		items = append(items, x)
	}
	b, err := json.Marshal(map[string]any{"ev": "comptes", "items": items})
	if err != nil || m.dernier["comptes"] == string(b) {
		return
	}
	m.dernier["comptes"] = string(b)
	m.ecrireLigne(b)
}

// connaitre: this account is signed in: it is in the list from now on.
func (m *mcMulti) connaitre(c *mcCompte) {
	if c.connu {
		return
	}
	avant := m.plusieurs()
	c.connu = true
	if m.connexion == c.id {
		m.connexion = ""
	}
	m.garder()
	if m.plusieurs() && !avant {
		// Conversations now say whose they are.
		m.direListes()
		m.garderListes()
	}
}

func (m *mcMulti) refusCompte(cmd, texte string) {
	m.emettre(map[string]any{"ev": "error", "where": cmd, "text": texte})
}

func (m *mcMulti) direStories() {
	items := []map[string]any{}
	for _, c := range m.comptes {
		if c.connu {
			items = append(items, c.stories...)
		}
	}
	m.emettre(map[string]any{"ev": "stories", "time": time.Now().UnixMilli(), "items": items})
}

func (m *mcMulti) identite(c *mcCompte, o map[string]any) {
	if m.service == "messenger" {
		c.profil, c.attente = mcTexte(o, "id"), ""
		if email := mcTexte(o, "email"); email != "" {
			o["address"] = email
		}
	}
	nom, adresse := mcTexte(o, "name"), mcTexte(o, "address")
	if adresse != "" {
		for _, x := range m.comptes {
			if x != c && x.connu && strings.EqualFold(x.adresse, adresse) && !strings.EqualFold(c.adresse, adresse) {
				// The same account twice: the newcomer goes away.
				m.emettre(map[string]any{"ev": "error", "where": "login", "code": "deja_connecte", "compte": c.id,
					"text": "Ce compte est déjà connecté : " + adresse})
				m.deconnecter(c, map[string]any{"cmd": "unpair"})
				return
			}
		}
	}
	m.connaitre(c)
	change := c.nom != nom || c.adresse != adresse
	c.nom, c.adresse, c.compte = nom, adresse, o
	if change {
		m.garder()
		if m.plusieurs() {
			m.direListes()
		}
	}
	if m.defaut() == c {
		m.emettre(o)
	}
	m.direComptes()
}

// retirer: the UI asked, and the bridge has signed out. Under m.mu.
func (m *mcMulti) retirer(c *mcCompte) {
	c.retrait = false
	c.profil, c.attente = "", ""
	c.stories = nil
	if m.service == "messenger" {
		m.direStories()
	}
	c.connu, c.nom, c.adresse, c.avatar, c.besoin, c.compte = false, "", "", "", false, nil
	if m.defaut().connu { // otherwise « unpaired » says it all
		for _, l := range c.listes {
			for _, x := range l {
				m.emettre(map[string]any{"ev": "deleted", "conv": mcTexte(x, "id")})
			}
		}
	}
	c.listes = map[string][]map[string]any{}
	if c.id != mcPremier {
		l := m.comptes[:0:0]
		for _, x := range m.comptes {
			if x != c {
				l = append(l, x)
			}
		}
		m.comptes = l
		close(c.fin)
		go func() {
			<-c.mort
			m.effacer(c.id)
		}()
	}
	m.garder()
	m.garderListes()
	if m.defaut().connu {
		m.direListes() // whose they are: said otherwise, or not at all if one is left
	}
	if d := m.defaut(); d.compte != nil {
		m.emettre(d.compte)
	}
}
