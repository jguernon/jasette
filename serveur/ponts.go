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
// (and telegram, bluesky, discord, reddit, tiktok, linkedin, slack, groupme, irc, matrix,
// mastodon, xmpp, zulip, snapchat, and threads) are optional: without their binary, they are simply omitted.
// snapchat is EXPERIMENTAL (pont-snapchat/INTEGRATION.md): its bridge may stop
// itself (locked, relogin_required, unavailable); the server then never
// restarts it on its own, only on the user's next login (stopVoulu).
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
	clean     map[string]cleanPlan // under srv.mu
	cleanPath string
	cleanCap  bool
	svc       string
	bin       string
	env       []string
	srv       *Serveur
	// interne: the bridge runs inside the server (claude.go), not as a process.
	interne bool
	// demo: a simulated bridge (demo mode, demo_pont.go), also inside.
	demo bool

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

	// Under srv.mu: the bridge said it stopped by itself and waits for the
	// user (states locked, relogin_required, unavailable: Snapchat). If it
	// then exits, it is NOT restarted automatically (that would be a
	// retry): boucle waits for a user command (reveil). « » otherwise.
	stopVoulu string
	// The bridge has exited after such a stop: envoyer hands a user's
	// login (or unpair) to reveil instead of refusing it.
	enAttente bool
	reveil    chan []byte
	// The command that woke the bridge up, written as soon as it runs.
	premiere []byte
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
// « comptes »: the profiles of a multi-account service.
var sortesRejouees = []string{"hello", "state", "account", "comptes", "avatar_moi", "note_moi", "api", "qr", "pair_code", "login_step", "history_pin", "reseaux", "chiffrement"}

// All known services, in the order they are presented to clients.
var ordreServices = []string{"google", "messenger", "instagram", "threads", "whatsapp", "signal", "x", "telegram", "bluesky", "discord", "reddit", "tiktok", "linkedin",
	"slack", "groupme", "irc", "matrix", "mastodon", "xmpp", "zulip", "snapchat", "imessage", "claude"}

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

// listeServices: the --services list, « defaut » standing for
// servicesParDefaut() (e.g. « defaut,imessage »: everything, iMessage too, as
// the LaunchAgent the macOS app writes asks for); empty names and repeats dropped.
func listeServices(services string) []string {
	var l []string
	vus := map[string]bool{}
	for _, svc := range strings.Split(services, ",") {
		svc = strings.TrimSpace(svc)
		noms := []string{svc}
		if svc == "defaut" {
			noms = strings.Split(servicesParDefaut(), ",")
		}
		for _, n := range noms {
			if n != "" && !vus[n] {
				vus[n] = true
				l = append(l, n)
			}
		}
	}
	return l
}

// errPlateforme: a service this system cannot offer (iMessage off macOS).
var errPlateforme = errors.New("service offert seulement sur macOS")

// Optional services: binary, environment variable that may
// point to it, and data directory (under <data>) the bridge uses.
var pontsFacultatifs = map[string]struct{ bin, variable, dossier string }{
	"threads":  {"jasette-threads", "JASETTE_THREADS", "threads"},
	"whatsapp": {"jasette-wa", "JASETTE_WA", "whatsapp"},
	"signal":   {"jasette-signal", "JASETTE_SIGNAL", "signal"},
	"x":        {"jasette-x", "JASETTE_X", "x"},
	"telegram": {"jasette-telegram", "JASETTE_TELEGRAM", "telegram"},
	"bluesky":  {"jasette-bluesky", "JASETTE_BLUESKY", "bluesky"},
	"discord":  {"jasette-discord", "JASETTE_DISCORD", "discord"},
	"reddit":   {"jasette-reddit", "JASETTE_REDDIT", "reddit"},
	"tiktok":   {"jasette-tiktok", "JASETTE_TIKTOK", "tiktok"},
	"linkedin": {"jasette-linkedin", "JASETTE_LINKEDIN", "linkedin"},
	"imessage": {"jasette-imessage", "JASETTE_IMESSAGE", "imessage"},
	"slack":    {"jasette-slack", "JASETTE_SLACK", "slack"},
	"groupme":  {"jasette-groupme", "JASETTE_GROUPME", "groupme"},
	"irc":      {"jasette-irc", "JASETTE_IRC", "irc"},
	"matrix":   {"jasette-matrix", "JASETTE_MATRIX", "matrix"},
	"mastodon": {"jasette-mastodon", "JASETTE_MASTODON", "mastodon"},
	"xmpp":     {"jasette-xmpp", "JASETTE_XMPP", "xmpp"},
	"zulip":    {"jasette-zulip", "JASETTE_ZULIP", "zulip"},
	"snapchat": {"jasette-snapchat", "JASETTE_SNAPCHAT", "snapchat"},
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
		reveil: make(chan []byte, 1),
	}
	if modeDemo {
		// demo_pont.go: made-up conversations, no binary, no network.
		if !contient(servicesDemo, svc) {
			return nil, errors.New("service absent de la démo : " + svc)
		}
		p.interne, p.demo, p.bin = true, true, "(démo)"
		p.cache = chargerCache(svc)
		return p, nil
	}
	switch svc {
	case "claude":
		// claude.go: inside the server, no binary.
		p.interne, p.bin = true, "(interne)"
		if err := os.MkdirAll(dossierClaude(), 0o700); err != nil {
			return nil, fmt.Errorf("dossier de données de claude : %w", err)
		}
		_ = os.Chmod(dossierClaude(), 0o700)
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
	case "threads", "whatsapp", "signal", "x", "telegram", "bluesky", "discord", "reddit", "tiktok", "linkedin", "imessage",
		"slack", "groupme", "irc", "matrix", "mastodon", "xmpp", "zulip", "snapchat":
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
		if svc == "snapchat" {
			p.env = append(p.env, envSnapchat(p.bin, binDir)...)
		}
	default:
		return nil, errors.New("service inconnu : " + svc)
	}
	if p.bin == "" {
		return nil, errors.New("pont introuvable pour " + svc)
	}
	p.cache = chargerCache(svc)
	return p, nil
}

// envSnapchat: the Snapchat bridge looks for its Node helper
// (snapchat-helper/) next to its own binary. When the bridge was found
// elsewhere (--bin, PATH) and the helper sits in --bin or next to
// jasette-serveur instead, point it there (JASETTE_SNAPCHAT_HELPER).
// JASETTE_SNAPCHAT_HELPER and JASETTE_NODE set by the user pass as is.
func envSnapchat(bin, binDir string) []string {
	if os.Getenv("JASETTE_SNAPCHAT_HELPER") != "" {
		return nil
	}
	helper := func(d string) bool {
		st, err := os.Stat(filepath.Join(d, "snapchat-helper", "index.mjs"))
		return err == nil && st.Mode().IsRegular()
	}
	b := bin
	if r, err := filepath.EvalSymlinks(bin); err == nil {
		b = r
	}
	if helper(filepath.Dir(b)) {
		return nil
	}
	var essais []string
	if binDir != "" {
		essais = append(essais, binDir)
	}
	if exe, err := os.Executable(); err == nil {
		essais = append(essais, filepath.Dir(exe))
	}
	for _, d := range essais {
		if helper(d) {
			return []string{"JASETTE_SNAPCHAT_HELPER=" + filepath.Join(d, "snapchat-helper")}
		}
	}
	return nil
}

// boucle starts the bridge and restarts it when it dies, with a wait that
// doubles on each quick failure (1 s → 60 s). Except after a stop the bridge
// announced itself (stopVoulu): then it waits for the user's next login.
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
		if p.attendreUtilisateur() {
			attente = time.Second
			continue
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
	if p.interne {
		return p.executerInterne()
	}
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
	entree, recevoir, attendre := p.mcBrancher(cmd, entree)
	p.muEntree.Lock()
	p.entree = entree
	premiere := p.premiere
	p.premiere = nil
	if premiere != nil {
		// The user's command that woke the bridge up (after a stop).
		_, _ = entree.Write(append(premiere, '\n'))
	}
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
			recevoir(ligne)
		}
		if err != nil {
			break
		}
	}
	p.muEntree.Lock()
	p.entree = nil
	p.muEntree.Unlock()
	_ = entree.Close()
	attendre()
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
	srv := p.srv
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if tete.Ev == "call" {
		// Never cache, replay or log signalling. Only a ring/end event
		// may reach every device. SDP, ICE and TURN are private to one.
		var call struct{ Action, Target, Except string }
		if json.Unmarshal(ligne, &call) != nil {
			return
		}
		if call.Target == "" && call.Action != "ring" && call.Action != "end" && call.Action != "taken" {
			return
		}
		frame := emballer(p.svc, ligne)
		for c := range srv.clients {
			if (call.Target != "" && c.callEndpoint != call.Target) || (call.Except != "" && c.callEndpoint == call.Except) {
				continue
			}
			select {
			case c.evs <- frame:
			default:
				c.fermer()
			}
		}
		return
	}
	if tete.Ev == "message" || tete.Ev == "messages" {
		ligne = p.cache.reconcileRemovals(ligne, tete.Ev, tete.Conv)
	}
	trame := emballer(p.svc, ligne)
	switch tete.Ev {
	case "auto_clean_result":
		var result struct {
			Progress bool
			Run      int64
			OK       bool
			Removed  []string
		}
		if json.Unmarshal(ligne, &result) == nil {
			p.handleClean(tete.Conv, result.Run, result.OK, result.Progress, result.Removed, time.Now().UnixMilli())
		}
		return
	case "hello":
		var caps struct {
			Auto bool `json:"auto_clean"`
		}
		_ = json.Unmarshal(ligne, &caps)
		p.cleanCap = caps.Auto
		for conv := range p.clean {
			srv.diffuserVerrouille(p.cleanFrame(conv, ""))
		}
		p.dernier[tete.Ev] = trame
	case "account", "comptes", "avatar_moi", "qr", "api", "note_moi", "reseaux", "chiffrement":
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
		if etatsStop[tete.State] {
			// Kept and replayed as is (reason, text) until another state.
			p.stopVoulu = tete.State
		} else {
			p.stopVoulu = ""
		}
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
			p.forgetClean()
			// No more account: its lists and messages go.
			delete(p.dernier, "chiffrement")
			p.cache.vider()
			p.avatars = map[string][]byte{}
		}
	case "paired":
		p.forgetClean()
		fallthrough
	case "compte_connecte":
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
		// A retraction must not notify, unarchive, or create a reminder.
		var update struct{ Item struct{ System string } }
		if json.Unmarshal(ligne, &update) == nil && update.Item.System == "deleted" {
			p.cache.message(ligne)
			break
		}
		// Jasette archives: a received message brings the conversation back to
		// the Inbox (the marks go out before the message).
		srv.desarchiverSiRecu(p.svc, ligne)
		// Speaks of a date, money or a promise: its analysis, a little later (echeances.go).
		srv.surMessage(p.svc, ligne)
		// iOS push (apns.go): before the cache, which tells an update from a new message.
		srv.push.surMessage(p, ligne)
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
	p.stopClean()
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
	for conv := range p.clean {
		r = append(r, p.cleanFrame(conv, ""))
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

// errPontStoppe: the bridge stopped itself (locked, relogin_required,
// unavailable) and only a new login restarts it.
var errPontStoppe = errors.New("service arrêté : reconnectez-vous / service stopped: log in again")

// etatsStop: the states in which a bridge stops by itself and waits for the
// user (Snapchat, pont-snapchat/INTEGRATION.md §2). Never retried by the
// server.
var etatsStop = map[string]bool{"locked": true, "relogin_required": true, "unavailable": true}

// commandesReveil: what a user may send to a bridge stopped that way to
// start it again: a new login, or forgetting the account.
var commandesReveil = map[string]bool{"login": true, "unpair": true, "logout": true}

// attendreUtilisateur: after the bridge exited. If its last state was a stop
// of its own, keep that state (clients still see why), don't restart, and
// wait for a user's login/unpair (envoyer → reveil); true then. Otherwise
// false at once (normal restart).
func (p *Pont) attendreUtilisateur() bool {
	p.srv.mu.Lock()
	etat := p.stopVoulu
	if etat == "" {
		p.srv.mu.Unlock()
		return false
	}
	// Like signalerArret, but the stop state stays the one replayed.
	delete(p.dernier, "qr")
	delete(p.dernier, "pair_code")
	delete(p.dernier, "login_step")
	delete(p.dernier, "history_pin")
	p.pret = false
	p.stopClean()
	p.demandes = map[string]demande{}
	p.presence = map[string][]byte{}
	if p.precharge != "" {
		p.finPrecharge()
	}
	p.cache.nouvelleSession()
	p.srv.mu.Unlock()
	logf("[%s] pont arrêté après « %s » : pas de relance automatique, en attente d'une nouvelle connexion", p.svc, etat)
	p.muEntree.Lock()
	p.enAttente = true
	p.muEntree.Unlock()
	cmd := <-p.reveil
	p.muEntree.Lock()
	p.enAttente = false
	p.premiere = cmd
	p.muEntree.Unlock()
	p.srv.mu.Lock()
	p.stopVoulu = ""
	p.srv.mu.Unlock()
	logf("[%s] relance demandée par l'utilisateur", p.svc)
	return true
}

func (p *Pont) envoyer(cmd []byte) error {
	p.muEntree.Lock()
	defer p.muEntree.Unlock()
	if p.entree == nil {
		if p.enAttente {
			var tete struct {
				Cmd  string `json:"cmd"`
				Auto bool   `json:"auto"`
			}
			if json.Unmarshal(cmd, &tete) == nil && commandesReveil[tete.Cmd] && !tete.Auto {
				select {
				case p.reveil <- append([]byte{}, cmd...):
				default:
				}
				return nil
			}
			return errPontStoppe
		}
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
	reChampSecret = regexp.MustCompile(`(?i)("(?:password|passwd|pass|sasl_password|server_password|api_key|apikey|key|recovery_key|cle|login_token|token|access_token|refresh_token|client_secret|code|secret|d|d-s|jasette_equipes|cookie|cookies|session)"\s*:\s*)("(?:[^"\\]|\\.)*"|\{(?:[^{}"]|"(?:[^"\\]|\\.)*")*\})`)
	reJetonSlack  = regexp.MustCompile(`\bxox[a-z]-[A-Za-z0-9-]{6,}`)
	reBearer      = regexp.MustCompile(`(?i)\b(bearer|authorization:)\s+[A-Za-z0-9._~+/=-]{8,}`)
	// Snapchat's session cookies (__Host-sc-a-auth-session, sc-a-nonce,
	// __Host-sc-a-session…), as JSON fields or in a Cookie header.
	reCookieSnap   = regexp.MustCompile(`(?i)\b((?:__Host-|__Secure-)?sc-a-[A-Za-z0-9_-]*|__Host-sc-[A-Za-z0-9_-]*)("\s*:\s*"|=)(?:\\.|[^"\\;,\s])+`)
	reEnteteCookie = regexp.MustCompile(`(?i)\b((?:set-)?cookie:)[ \t]*[^\r\n]+`)
)

func masquerSecrets(ligne string) string {
	ligne = reChampSecret.ReplaceAllString(ligne, `${1}"***"`)
	ligne = reJetonSlack.ReplaceAllString(ligne, "xox*-***")
	ligne = reEnteteCookie.ReplaceAllString(ligne, "${1} ***")
	ligne = reCookieSnap.ReplaceAllString(ligne, "${1}${2}***")
	return reBearer.ReplaceAllString(ligne, "${1} ***")
}
