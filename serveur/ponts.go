// The bridges: one child process per service, restarted if it dies.
//
// Each line of its standard output is a JSON event, wrapped in
// {"svc":...,"ev":...} and sent to all connected clients. We keep the
// last known state (hello, state, account, avatar_moi, qr, pair_code,
// history_pin, and for Telegram login_step and api) to replay it to arriving clients, then the
// conversation lists and the latest messages (cache.go, PROTOCOLE.md §5.8).
//
// The google, messenger and instagram services are the core services:
// without their bridge, the server reports it. The whatsapp, signal and x services
// (and telegram, bluesky, discord, reddit, linkedin, slack, groupme, irc, matrix,
// mastodon, xmpp, zulip) are optional: without their binary, they are simply omitted.
// imessage is macOS only (it reads the Mac's Messages database) and is never
// served by default: only when named in --services.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

type Pont struct {
	svc string
	bin string
	env []string
	srv *Serveur

	muEntree sync.Mutex
	entree   io.WriteCloser // nil when the bridge is stopped

	// Under srv.mu: the last event of each kind, already wrapped.
	dernier map[string][]byte

	// The cache of lists and messages (cache.go), and the preloading.
	cache         *Cache
	pret          bool               // under srv.mu: last « ready » state
	demandes      map[string]demande // under srv.mu: `messages` replies awaited by a client
	precharge     string             // under srv.mu: the conversation being preloaded
	prechargeFini chan struct{}
	aPrecharger   chan struct{}

	// Under srv.mu: the replies awaited by the MCP server (mcp.go).
	mcpAttentes []*attenteMCP

	// Under srv.mu: the last `presence` event of each conversation
	// (PROTOCOLE.md, §5.10), replayed to arriving clients.
	presence map[string][]byte
	// Under srv.mu: the last `avatar` of each conversation (« c:<conv> »)
	// and `sender_avatar` of each author (« s:<id> »), replayed to clients
	// arriving later: bridges announce them only once per session.
	avatars map[string][]byte

	// Under srv.mu: the pending `download` requests, per media: the
	// devices (token hash) waiting for the `media` reply (envoi.go).
	telechargements map[string]map[string]time.Time

	// Under srv.mu: the last `notes` list (contacts' notes, Instagram,
	// PROTOCOLE.md §5.12), replayed after presence.
	notes []byte

	// Under srv.mu: the last `stories` list (contacts' stories,
	// Instagram and Messenger, PROTOCOLE.md §5.15), replayed after the notes.
	stories []byte
}

// demande: clients are waiting for the `messages` reply of a conversation.
type demande struct {
	n      int
	depuis time.Time
}

// Replay order: first who we are, then where we stand.
// « pair_code »: WhatsApp's eight-character pairing code.
// « login_step »: the Telegram login step (code, password);
// « api »: whether its application (api_id, api_hash) is set.
// « note_moi »: my current note on this service (« Quoi de neuf ? », §5.12).
// « login_step » is also Mastodon's OAuth step (the authorize URL);
// « reseaux »: IRC's networks (and their state); « chiffrement »: Matrix's
// end-to-end encryption state (recovery key needed or not).
var sortesRejouees = []string{"hello", "state", "account", "avatar_moi", "note_moi", "api", "qr", "pair_code", "login_step", "history_pin", "reseaux", "chiffrement"}

// All known services, in the order they are presented to clients.
var ordreServices = []string{"google", "messenger", "instagram", "whatsapp", "signal", "x", "telegram", "bluesky", "discord", "reddit", "linkedin",
	"slack", "groupme", "irc", "matrix", "mastodon", "xmpp", "zulip", "imessage"}

// servicesSurDemande: services only served when named in --services
// (iMessage reads the owner's Messages on this Mac: an explicit choice).
var servicesSurDemande = map[string]bool{"imessage": true}

// servicesParDefaut: the --services default, every service but those on demand.
func servicesParDefaut() string {
	var l []string
	for _, svc := range ordreServices {
		if !servicesSurDemande[svc] {
			l = append(l, svc)
		}
	}
	return strings.Join(l, ",")
}

// errPlateforme: a service this system cannot offer (iMessage off macOS).
var errPlateforme = errors.New("service offert seulement sur macOS")

// Optional services: binary, environment variable that may
// point to it, and data directory (under <data>) the bridge uses.
var pontsFacultatifs = map[string]struct{ bin, variable, dossier string }{
	"whatsapp": {"jasette-wa", "JASETTE_WA", "whatsapp"},
	"signal":   {"jasette-signal", "JASETTE_SIGNAL", "signal"},
	"x":        {"jasette-x", "JASETTE_X", "x"},
	"telegram": {"jasette-telegram", "JASETTE_TELEGRAM", "telegram"},
	"bluesky":  {"jasette-bluesky", "JASETTE_BLUESKY", "bluesky"},
	"discord":  {"jasette-discord", "JASETTE_DISCORD", "discord"},
	"reddit":   {"jasette-reddit", "JASETTE_REDDIT", "reddit"},
	"linkedin": {"jasette-linkedin", "JASETTE_LINKEDIN", "linkedin"},
	"imessage": {"jasette-imessage", "JASETTE_IMESSAGE", "imessage"},
	"slack":    {"jasette-slack", "JASETTE_SLACK", "slack"},
	"groupme":  {"jasette-groupme", "JASETTE_GROUPME", "groupme"},
	"irc":      {"jasette-irc", "JASETTE_IRC", "irc"},
	"matrix":   {"jasette-matrix", "JASETTE_MATRIX", "matrix"},
	"mastodon": {"jasette-mastodon", "JASETTE_MASTODON", "mastodon"},
	"xmpp":     {"jasette-xmpp", "JASETTE_XMPP", "xmpp"},
	"zulip":    {"jasette-zulip", "JASETTE_ZULIP", "zulip"},
}

// errAbsent: an optional service's binary is not there; this is not
// an error, the service is omitted.
var errAbsent = errors.New("binaire absent")

// trouverPont looks for a service's program: environment variable,
// --bin directory, next to jasette-serveur, then the PATH.
func trouverPont(nom, variable, binDir string) string {
	if p := os.Getenv(variable); p != "" {
		return p
	}
	var essais []string
	if binDir != "" {
		essais = append(essais, filepath.Join(binDir, nom))
	}
	if exe, err := os.Executable(); err == nil {
		essais = append(essais, filepath.Join(filepath.Dir(exe), nom))
	}
	for _, e := range essais {
		if st, err := os.Stat(e); err == nil && st.Mode().IsRegular() {
			return e
		}
	}
	if p, err := exec.LookPath(nom); err == nil {
		return p
	}
	return ""
}

// nouveauPont prepares a service's bridge, as src/pont.rs would.
func nouveauPont(srv *Serveur, svc, binDir string) (*Pont, error) {
	p := &Pont{
		svc: svc, srv: srv, dernier: map[string][]byte{}, demandes: map[string]demande{}, presence: map[string][]byte{}, avatars: map[string][]byte{},
		prechargeFini: make(chan struct{}, 1), aPrecharger: make(chan struct{}, 1),
	}
	switch svc {
	case "google":
		p.bin = trouverPont("jasette-pont", "JASETTE_PONT", binDir)
	case "messenger":
		p.bin = trouverPont("jasette-meta", "JASETTE_META", binDir)
		p.env = append(p.env, "JASETTE_META_SERVICE=messenger")
	case "instagram":
		// Instagram has its own bridge if present, otherwise the Meta bridge.
		if b := trouverPont("jasette-ig", "JASETTE_IG", binDir); b != "" {
			p.bin = b
		} else {
			p.bin = trouverPont("jasette-meta", "JASETTE_META", binDir)
		}
		p.env = append(p.env, "JASETTE_META_SERVICE=instagram")
	case "whatsapp", "signal", "x", "telegram", "bluesky", "discord", "reddit", "linkedin", "imessage",
		"slack", "groupme", "irc", "matrix", "mastodon", "xmpp", "zulip":
		if svc == "imessage" && runtime.GOOS != "darwin" {
			return nil, errPlateforme
		}
		f := pontsFacultatifs[svc]
		p.bin = trouverPont(f.bin, f.variable, binDir)
		if p.bin == "" {
			return nil, errAbsent
		}
		// The bridge itself creates <data>/<dossier> as 0700; we also prepare
		// it here, so the permissions are right from the start.
		d := filepath.Join(dataDir(), f.dossier)
		if err := os.MkdirAll(d, 0o700); err != nil {
			return nil, fmt.Errorf("dossier de données de %s : %w", svc, err)
		}
		_ = os.Chmod(d, 0o700)
	default:
		return nil, errors.New("service inconnu : " + svc)
	}
	if p.bin == "" {
		return nil, errors.New("pont introuvable pour " + svc)
	}
	p.cache = chargerCache(svc)
	return p, nil
}

// boucle starts the bridge and restarts it when it dies, with a wait that
// doubles on each quick failure (1 s → 60 s).
func (p *Pont) boucle() {
	attente := time.Second
	for {
		debut := time.Now()
		err := p.executer()
		if err != nil {
			logf("[%s] pont arrêté : %v", p.svc, err)
		} else {
			logf("[%s] pont arrêté", p.svc)
		}
		p.signalerArret()
		if time.Since(debut) > time.Minute {
			attente = time.Second
		}
		logf("[%s] relance dans %s", p.svc, attente)
		time.Sleep(attente)
		attente = min(attente*2, time.Minute)
	}
}

func (p *Pont) executer() error {
	cmd := exec.Command(p.bin)
	cmd.Env = append(os.Environ(), p.env...)
	// « Afficher qui est en ligne » (show who's online, mark presence_en_ligne): the
	// Messenger, Instagram, WhatsApp and Telegram bridges read it at startup, then
	// receive the `presence` command on every change.
	p.srv.mu.Lock()
	presence := p.srv.marques.PresenceEnLigne
	notes := p.srv.marques.NotesContacts
	stories := p.srv.marques.Stories
	p.srv.mu.Unlock()
	cmd.Env = append(cmd.Env, envPresence(presence), envNotes(notes), envStories(stories))
	entree, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	sortie, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	erreurs, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	logf("[%s] pont lancé (%s, pid %d)", p.svc, filepath.Base(p.bin), cmd.Process.Pid)
	p.muEntree.Lock()
	p.entree = entree
	p.muEntree.Unlock()

	// The bridge's logs, prefixed with the service.
	go func() {
		lu := bufio.NewScanner(erreurs)
		lu.Buffer(make([]byte, 64<<10), 1<<20)
		for lu.Scan() {
			logf("[%s] %s", p.svc, masquerSecrets(lu.Text()))
		}
	}()

	lu := bufio.NewReader(sortie)
	for {
		ligne, err := lu.ReadBytes('\n')
		if len(ligne) > 0 {
			p.recu(ligne)
		}
		if err != nil {
			break
		}
	}
	p.muEntree.Lock()
	p.entree = nil
	p.muEntree.Unlock()
	_ = entree.Close()
	return cmd.Wait()
}

// recu handles a bridge event: update of the kept state, then sending
// to all clients.
func (p *Pont) recu(ligne []byte) {
	ligne = trimEspaces(ligne)
	if len(ligne) == 0 {
		return
	}
	var tete struct {
		Ev     string `json:"ev"`
		State  string `json:"state"`
		Needed bool   `json:"needed"`
		Folder string `json:"folder"`
		Conv   string `json:"conv"`
		Older  bool   `json:"older"`
		Where  string `json:"where"`
		Media  string `json:"media_id"`
		Path   string `json:"path"`
	}
	if err := json.Unmarshal(ligne, &tete); err != nil {
		logf("[%s] ligne illisible du pont : %v", p.svc, err)
		return
	}
	trame := emballer(p.svc, ligne)
	srv := p.srv
	srv.mu.Lock()
	defer srv.mu.Unlock()
	switch tete.Ev {
	case "hello", "account", "avatar_moi", "qr", "api", "note_moi", "reseaux", "chiffrement":
		p.dernier[tete.Ev] = trame
	case "login_step":
		// Telegram: the expected code or password replaces the QR.
		p.dernier["login_step"] = trame
		delete(p.dernier, "qr")
	case "pair_code":
		// WhatsApp: with a pairing code, the bridge stops showing
		// QRs; the old QR must no longer be replayed.
		p.dernier["pair_code"] = trame
		delete(p.dernier, "qr")
	case "state":
		p.dernier["state"] = trame
		if tete.State == "ready" || tete.State == "unpaired" {
			// Paired, or pairing abandoned: no more code to show.
			delete(p.dernier, "qr")
			delete(p.dernier, "pair_code")
			delete(p.dernier, "login_step")
		}
		avant := p.pret
		p.pret = tete.State == "ready"
		if p.pret && !avant {
			p.declencher()
		}
		if tete.State == "unpaired" {
			// No more account: its lists and messages go.
			delete(p.dernier, "chiffrement")
			p.cache.vider()
			p.avatars = map[string][]byte{}
		}
	case "paired":
		delete(p.dernier, "qr")
		delete(p.dernier, "pair_code")
		delete(p.dernier, "login_step")
	case "history_pin":
		if tete.Needed {
			p.dernier["history_pin"] = trame
		} else {
			delete(p.dernier, "history_pin")
		}
	case "message":
		// Jasette archives: a received message brings the conversation back to
		// the Inbox (the marks go out before the message).
		srv.desarchiverSiRecu(p.svc, ligne)
		p.cache.message(ligne)
	case "conversations":
		archive := tete.Folder == "archive"
		p.cache.liste(ligne, archive)
		if !archive {
			// The MCP was waiting for a fresh list; devices receive it too.
			p.livrerMCP("conversations", "inbox", ligne)
		}
		if !archive && p.pret {
			p.declencher()
		}
	case "avatar", "sender_avatar":
		var av struct {
			Conv string `json:"conv"`
			ID   string `json:"id"`
		}
		if json.Unmarshal(ligne, &av) != nil {
			return
		}
		cle := "c:" + av.Conv
		if tete.Ev == "sender_avatar" {
			cle = "s:" + av.ID
		}
		if cle == "c:" || cle == "s:" {
			break
		}
		if _, ok := p.avatars[cle]; ok || len(p.avatars) < avatarsMax {
			p.avatars[cle] = trame
		}
	case "presence":
		if !srv.marques.PresenceEnLigne {
			// Setting disabled: nothing passes (a bridge from before the command).
			return
		}
		var pr struct {
			Item struct {
				Conv string `json:"conv"`
			} `json:"item"`
		}
		if json.Unmarshal(ligne, &pr) != nil || pr.Item.Conv == "" {
			return
		}
		if _, ok := p.presence[pr.Item.Conv]; ok || len(p.presence) < presenceMax {
			p.presence[pr.Item.Conv] = trame
		}
	case "notes":
		// Contacts' notes: only if the setting is enabled (a bridge
		// from before the command could still send some).
		if !srv.marques.NotesContacts {
			return
		}
		p.notes = trame
	case "stories":
		// Contacts' stories: only if the setting is enabled (a
		// bridge from before the command could still send some).
		if !srv.marques.Stories || !lisStories(p.svc) {
			return
		}
		p.stories = trame
	case "conversation":
		p.cache.majConv(ligne)
	case "deleted":
		if tete.Conv != "" {
			p.cache.oublier(tete.Conv)
		}
	case "messages":
		p.cache.page(ligne)
		if tete.Older {
			if !p.prendreDemande(cleAncien(tete.Conv)) && p.livrerMCP("messages", cleMessages(tete.Conv, true), ligne) {
				// A page requested by the MCP: for it alone.
				return
			}
		} else if !p.prendreDemande(tete.Conv) {
			if p.livrerMCP("messages", cleMessages(tete.Conv, false), ligne) {
				// Neither the MCP's reply nor the preload's go to the
				// devices: their UI must not believe anything is « ouvert » (open).
				return
			}
			if !p.pourUnClient(tete.Conv) {
				// The preload reply goes only to the cache.
				return
			}
		}
	case "media":
		// A downloaded file: only to the devices that requested it
		// (the others would have downloaded it too, for nothing).
		srv.noterOrigine(tete.Path, p.svc)
		if p.routerMedia(tete.Media, trame) {
			return
		}
	case "search_messages":
		var q struct {
			Query string `json:"query"`
		}
		_ = json.Unmarshal(ligne, &q)
		if p.livrerMCP("search", q.Query, ligne) {
			return
		}
	case "sent":
		var s struct {
			TmpID string `json:"tmp_id"`
		}
		_ = json.Unmarshal(ligne, &s)
		if s.TmpID != "" {
			// The MCP awaits its send; devices see `sent` too.
			p.livrerMCP("sent", s.TmpID, ligne)
		}
	case "error":
		if !p.demandesEnCours() {
			switch tete.Where {
			case "messages", "search_messages":
				// The error of an MCP request: for it alone.
				sorte := map[string]string{"messages": "messages", "search_messages": "search"}[tete.Where]
				var e struct {
					Text string `json:"text"`
				}
				_ = json.Unmarshal(ligne, &e)
				if p.erreurMCP(sorte, cmpOr(e.Text, "erreur du service")) {
					logf("[%s] mcp : erreur du pont (%s)", p.svc, tete.Where)
					return
				}
			}
		}
		if tete.Where == "send" {
			if a := p.attendMCP("sent"); a != nil {
				var e struct {
					Text string `json:"text"`
				}
				_ = json.Unmarshal(ligne, &e)
				a.erreur = e.Text
			}
		}
		// Nor a preload failure (the command is not from a client).
		if tete.Where == "messages" && p.precharge != "" && !p.demandesEnCours() {
			logf("[%s] préchargement : erreur du pont", p.svc)
			p.finPrecharge()
			return
		}
	}
	srv.diffuserVerrouille(trame)
}

// signalerArret: the bridge died; clients see « reconnecting »
// until the new one says where it stands.
func (p *Pont) signalerArret() {
	trame := emballer(p.svc, []byte(`{"ev":"state","state":"reconnecting"}`))
	p.srv.mu.Lock()
	defer p.srv.mu.Unlock()
	delete(p.dernier, "qr")
	delete(p.dernier, "pair_code")
	delete(p.dernier, "login_step")
	delete(p.dernier, "history_pin")
	delete(p.dernier, "chiffrement")
	p.dernier["state"] = trame
	p.pret = false
	p.demandes = map[string]demande{}
	p.presence = map[string][]byte{}
	p.notes = nil
	p.stories = nil
	if p.precharge != "" {
		p.finPrecharge()
	}
	p.cache.nouvelleSession()
	p.srv.diffuserVerrouille(trame)
}

// rejeu: call under srv.mu. The state, then the kept lists
// (inbox, archives).
func (p *Pont) rejeu() [][]byte {
	var r [][]byte
	for _, s := range sortesRejouees {
		if t, ok := p.dernier[s]; ok {
			r = append(r, t)
		}
	}
	for _, l := range p.cache.listesRejeu() {
		r = append(r, emballer(p.svc, l))
	}
	// Avatars and presence, after the lists (the client then knows
	// the conversations).
	for _, t := range p.avatars {
		r = append(r, t)
	}
	for _, t := range p.presence {
		r = append(r, t)
	}
	if p.notes != nil {
		r = append(r, p.notes)
	}
	if p.stories != nil {
		r = append(r, p.stories)
	}
	return r
}

// avatarsMax: at most this many avatars kept for replay, per bridge.
const avatarsMax = 5000

// presenceMax: at most this many conversations tracked per bridge.
const presenceMax = 500

// The services whose bridge can track presence (PROTOCOLE.md, §5.10).
var servicesPresence = []string{"messenger", "instagram", "whatsapp", "telegram", "discord"}

func envPresence(on bool) string {
	if on {
		return "JASETTE_PRESENCE=1"
	}
	return "JASETTE_PRESENCE=0"
}

// presenceChangee: the presence_en_ligne mark just changed. The bridges
// receive the `presence` command (without restarting); when disabled, the
// kept presence is forgotten. Call under s.mu.
func (s *Serveur) presenceChangee(on bool) {
	cmd, _ := json.Marshal(map[string]any{"cmd": "presence", "on": on})
	for _, svc := range servicesPresence {
		p := s.ponts[svc]
		if p == nil {
			continue
		}
		if !on {
			p.presence = map[string][]byte{}
		}
		go func() {
			if err := p.envoyer(cmd); err != nil && !errors.Is(err, errPontArrete) {
				logf("[%s] presence : %v", p.svc, err)
			}
		}()
	}
}

var errPontArrete = errors.New("le pont redémarre")

func (p *Pont) envoyer(cmd []byte) error {
	p.muEntree.Lock()
	defer p.muEntree.Unlock()
	if p.entree == nil {
		return errPontArrete
	}
	_, err := p.entree.Write(append(append([]byte{}, cmd...), '\n'))
	return err
}

func emballer(svc string, ev []byte) []byte {
	s, _ := json.Marshal(svc)
	t := make([]byte, 0, len(ev)+len(s)+16)
	t = append(t, `{"svc":`...)
	t = append(t, s...)
	t = append(t, `,"ev":`...)
	t = append(t, ev...)
	t = append(t, '}')
	return t
}

func trimEspaces(b []byte) []byte {
	for len(b) > 0 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r' || b[len(b)-1] == ' ') {
		b = b[:len(b)-1]
	}
	return b
}

// Secrets a bridge could print by mistake on its error output (a command
// echoed in an error, a dumped request): passwords, API keys, tokens,
// recovery keys, OAuth codes, session cookies. The server itself never logs
// command contents; this masks them in the bridges' logs too.
var (
	reChampSecret = regexp.MustCompile(`(?i)("(?:password|passwd|pass|sasl_password|server_password|api_key|apikey|key|recovery_key|cle|login_token|token|access_token|refresh_token|client_secret|code|secret|d|d-s|jasette_equipes|cookie|cookies|session)"\s*:\s*)("(?:[^"\\]|\\.)*"|\{[^{}]*\})`)
	reJetonSlack  = regexp.MustCompile(`\bxox[a-z]-[A-Za-z0-9-]{6,}`)
	reBearer      = regexp.MustCompile(`(?i)\b(bearer|authorization:)\s+[A-Za-z0-9._~+/=-]{8,}`)
)

func masquerSecrets(ligne string) string {
	ligne = reChampSecret.ReplaceAllString(ligne, `${1}"***"`)
	ligne = reJetonSlack.ReplaceAllString(ligne, "xox*-***")
	return reBearer.ReplaceAllString(ligne, "${1} ***")
}
