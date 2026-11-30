package main

// The Snapchat session: start, login, the helper's supervision, the stop on
// any lock/auth failure, and the in-memory state.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type conv struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Group   bool     `json:"group"`
	Members []string `json:"members"`
	Time    int64    `json:"time"`
	Preview string   `json:"preview"`
	FromMe  bool     `json:"from_me"`
	Unread  bool     `json:"unread"`
	LastIn  string   `json:"last_in"` // the last received message (for « read »)
}

func (c *conv) out() Conversation {
	name := c.Name
	if name == "" {
		name = "Snapchat"
	}
	return Conversation{
		ID: c.ID, Name: name, Preview: c.Preview, FromMe: c.FromMe, Time: c.Time,
		Unread: c.Unread, Group: c.Group, Color: "#FFFC00", Members: nonNil(c.Members), E2EE: true,
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// helperMsg: a message item from the helper (helper/normaliser.mjs).
type helperMsg struct {
	Conv       string `json:"conv"`
	ID         string `json:"id"`
	Sender     string `json:"sender"`
	SenderName string `json:"sender_name"`
	FromMe     bool   `json:"from_me"`
	Time       int64  `json:"time"`
	Text       string `json:"text"`
	Kind       string `json:"kind"`
	Media      []struct {
		Kind string `json:"kind"`
		Mime string `json:"mime"`
		Ref  string `json:"ref"`
	} `json:"media"`
}

type helperConvItem struct {
	ID      string `json:"id"`
	Group   bool   `json:"group"`
	Name    string `json:"name"`
	Members []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"members"`
}

type envoi struct {
	tmp, texte string
	quand      time.Time
}

type cacheFile struct {
	Convs map[string]*conv     `json:"convs"`
	Msgs  map[string][]Message `json:"msgs"`
}

type Pont struct {
	ctx context.Context
	dir string

	mu         sync.Mutex
	nom        string // our Snap display name and username (from the helper)
	pseudo     string
	sf         *sessionFile
	h          helperConn
	gen        int
	pret       bool
	debut      time.Time // when the current session became ready
	convs      map[string]*conv
	msgs       map[string][]Message
	vus        *dedupe
	envois     map[string][]envoi
	backfill   map[string]bool // the conversations whose history is kept
	derListe   time.Time
	derTyp     map[string]time.Time
	derNom     map[string]time.Time // last name lookup per conversation
	nomTimer   *time.Timer          // pending name lookup (debounced)
	amis       map[string]ami       // friends by user id (amis.go)
	dmDe       map[string]string    // friend user id → 1:1 conversation
	demandes   map[string]*demande  // received friend requests by user id
	suivi      suiviDemandes        // demandes.json: accepted, first seen
	douteLogge map[string]bool      // accepted but not a friend: logged once
	// Snap's user search (amis.go): users found this session, requests
	// sent, the rationing.
	trouves          map[string]ami
	demandesEnvoyees map[string]bool
	ajouts           []time.Time
	derRecherche     time.Time
	attente          map[string][]Message // history held back until the burst ends
	minuteur         *time.Timer
	sale             bool
	verrou           func() // releases the one-instance lock

	api throttle

	// lancer: starts a helper (tests replace it).
	lancer func(ctx context.Context, store, bundle string) (helperConn, error)
	// bundle: Snap's web bundle, fetched from Snap at login/start (tests replace it).
	bundle func(ctx context.Context, ua string, cookies []map[string]any) (string, error)
	// prendreVerrou: the one-instance lock (tests may replace it).
	prendreVerrou func(path string) (func(), error)
}

func newPont(ctx context.Context, dir string) *Pont {
	p := &Pont{
		ctx:              ctx,
		dir:              dir,
		convs:            map[string]*conv{},
		msgs:             map[string][]Message{},
		vus:              newDedupe(),
		envois:           map[string][]envoi{},
		backfill:         map[string]bool{},
		derTyp:           map[string]time.Time{},
		derNom:           map[string]time.Time{},
		amis:             map[string]ami{},
		dmDe:             map[string]string{},
		demandes:         map[string]*demande{},
		suivi:            suiviDemandes{Traitees: map[string]demandeTraitee{}, Vues: map[string]int64{}},
		douteLogge:       map[string]bool{},
		trouves:          map[string]ami{},
		demandesEnvoyees: map[string]bool{},
		attente:          map[string][]Message{},
		lancer:           launchProcess,
		prendreVerrou:    lockFile,
	}
	p.bundle = func(ctx context.Context, ua string, cookies []map[string]any) (string, error) {
		if os.Getenv("JASETTE_SNAPCHAT_FAKE") == "1" {
			return "", nil // the helper's offline fake: nothing to download
		}
		return newChargeur(p.path("bundle"), ua, cookies, &p.api, nil).pret(ctx)
	}
	return p
}

func (p *Pont) path(name string) string { return filepath.Join(p.dir, name) }

// ---- Startup ----

func (p *Pont) start() {
	if !p.verrouiller() {
		return
	}
	p.chargerCache()
	p.chargerSuivi()
	var a arret
	if readJSON(p.path("arret.json"), &a) == nil && a.Etat != "" {
		// Stopped after a lock or a refused session: wait for the user.
		logf("arrêt enregistré (%s) : rien ne démarre avant une nouvelle connexion", a.Etat)
		p.emitArret(a.Etat)
		return
	}
	var sf sessionFile
	if readJSON(p.path("session.json"), &sf) != nil || !sf.AccepteRisque || sf.UserAgent == "" {
		emitState("unpaired")
		return
	}
	if _, err := os.Stat(p.path("snapcap.json")); err != nil {
		emitState("unpaired")
		return
	}
	p.mu.Lock()
	p.sf = &sf
	p.mu.Unlock()
	emitState("connecting")
	p.emitAccount()
	p.ouvrir("start", sf.UserAgent, nil)
}

// verrouiller: one session per account (per data folder).
func (p *Pont) verrouiller() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.verrou != nil {
		return true
	}
	rel, err := p.prendreVerrou(p.path(".verrou"))
	if err != nil {
		logf("verrou : %v", err)
		emitStop("unavailable", "instance", texteInstance)
		return false
	}
	p.verrou = rel
	return true
}

func (p *Pont) emitArret(etat string) {
	if etat == "locked" {
		emitStop("locked", "locked", texteLocked)
	} else {
		emitStop("relogin_required", "auth", texteRelogin)
	}
}

// cookiesValides: the window's cookies → the helper's list, and the user agent.
func cookiesValides(raw map[string]string) ([]map[string]any, string) {
	ua := strings.TrimSpace(raw["jasette_user_agent"])
	if !strings.HasPrefix(ua, "Mozilla/") || len(ua) > 400 {
		ua = ""
	}
	hosts := map[string]string{}
	if h := raw["jasette_cookie_hosts"]; h != "" {
		_ = json.Unmarshal([]byte(h), &hosts)
	}
	var out []map[string]any
	for name, val := range raw {
		if strings.HasPrefix(name, "jasette_") || val == "" || len(name) > 128 || len(val) > 8192 {
			continue
		}
		host := hosts[name]
		h := strings.TrimPrefix(host, ".")
		if host == "" || !(h == "snapchat.com" || strings.HasSuffix(h, ".snapchat.com")) {
			if strings.HasPrefix(name, "__Host-") {
				host = "accounts.snapchat.com"
			} else {
				host = ".snapchat.com"
			}
		}
		out = append(out, map[string]any{"name": name, "value": val, "host": host})
	}
	sort.Slice(out, func(i, j int) bool { return out[i]["name"].(string) < out[j]["name"].(string) })
	return out, ua
}

func aCookieSession(l []map[string]any) bool {
	for _, c := range l {
		if c["name"] == "__Host-sc-a-auth-session" {
			return true
		}
	}
	return false
}

// login: the cookies from the login window, only once the risk is accepted.
func (p *Pont) login(cmd Cmd) {
	if !cmd.AccepteRisque {
		emitErr("login", errRisque)
		emitState("unpaired")
		return
	}
	cookies, ua := cookiesValides(cmd.Cookies)
	if !aCookieSession(cookies) {
		emitErr("login", errCookie)
		emitState("unpaired")
		return
	}
	if ua == "" {
		emitErr("login", errUA)
		emitState("unpaired")
		return
	}
	if !p.verrouiller() {
		return
	}
	// One session: the old one stops first. A new explicit login lifts a stop.
	p.arreter()
	_ = os.Remove(p.path("arret.json"))
	_ = os.Remove(p.path("snapcap.json"))
	// Maybe another account: the old one's handled requests go.
	_ = os.Remove(p.path("demandes.json"))
	p.chargerSuivi()
	sf := &sessionFile{UserAgent: ua, AccepteRisque: true, AccepteLe: time.Now().UnixMilli()}
	if err := writeJSON(p.path("session.json"), sf); err != nil {
		emitErr("login", err)
		emitState("unpaired")
		return
	}
	p.mu.Lock()
	p.sf = sf
	p.mu.Unlock()
	emitState("pairing")
	p.ouvrir("login", ua, cookies)
}

// ouvrir: fetches/refreshes Snap's web bundle, launches the helper and opens
// the session (login or start). Only reached with the risk accepted and a
// login (now, or saved). Never retried: any failure ends in a state the
// user has to act on.
func (p *Pont) ouvrir(cmd, ua string, cookies []map[string]any) {
	fields := map[string]any{"user_agent": ua}
	if cmd == "login" {
		fields["cookies"] = cookies
	}
	bctx, bcancel := context.WithTimeout(p.ctx, 15*time.Minute)
	bdir, err := p.bundle(bctx, ua, cookies)
	bcancel()
	if err != nil {
		var eb *errBundle
		raison, texte := "bundle_download", texteBundle
		if errors.As(err, &eb) && eb.raison == "bundle_incompatible" {
			raison, texte = "bundle_incompatible", texteIncompatible
		}
		logf("paquet web de Snap : %v", err)
		emitStop("unavailable", raison, texte)
		return
	}
	h, err := p.lancer(p.ctx, p.path("snapcap.json"), bdir)
	if err != nil {
		p.indisponible(err)
		return
	}
	p.mu.Lock()
	p.gen++
	gen := p.gen
	p.h = h
	p.mu.Unlock()
	go p.ecouter(gen, h)

	ctx, cancel := context.WithTimeout(p.ctx, delaiOuverture)
	defer cancel()
	if _, err := h.Call(ctx, "hello", nil); err != nil {
		p.echec(gen, cmd, err)
		return
	}
	if err := p.api.wait(ctx); err != nil {
		return
	}
	if _, err := h.Call(ctx, cmd, fields); err != nil {
		p.echec(gen, cmd, err)
		return
	}
	p.mu.Lock()
	if p.gen != gen {
		p.mu.Unlock()
		return
	}
	p.pret = true
	p.debut = time.Now()
	backfill := p.sf != nil && !p.sf.BackfillFait
	p.mu.Unlock()
	logf("session Snapchat ouverte (%s)", cmd)
	if cmd == "login" {
		emit("paired", nil)
		p.emitAccount()
	}
	emitState("ready")
	if backfill {
		p.rafraichirListe(true)
	}
	// Friends and friend requests once at start (Snap's state, no sync).
	p.lireAmis(false)
}

func (p *Pont) indisponible(err error) {
	reason := "helper"
	if errors.Is(err, errNode) {
		reason = "node_missing"
	}
	logf("module Snapchat indisponible : %v", err)
	emitStop("unavailable", reason, err.Error())
}

// echec: what to do with a helper error. auth/locked (Snap refused the
// session): stop for good and forget it. Anything else during login/start
// (timeout, internal error): unavailable, the session is kept.
func (p *Pont) echec(gen int, where string, err error) {
	var he *helperErr
	if errors.As(err, &he) {
		switch he.Code {
		case "auth", "locked":
			p.stopper(gen, he.Code, he.Message)
			return
		case "bundle_missing":
			p.arreterGen(gen)
			emitStop("unavailable", "bundle_missing", texteBundle)
			return
		case "not_logged_in":
			p.arreterGen(gen)
			emitState("unpaired")
			return
		}
		emitErr(where, errors.New(he.Message))
		if where == "login" || where == "start" {
			p.interne(gen, where, he.Message)
		}
		return
	}
	if errors.Is(err, errHelperGone) {
		p.crash(gen)
		return
	}
	emitErr(where, err)
	if where == "login" || where == "start" {
		p.interne(gen, where, err.Error())
	}
}

// interne: the session did not open for a reason that is not Snap refusing
// it (timeout, bundle or helper bug). The helper is stopped, nothing is
// retried on our own, but the login is kept: snapcap.json stays, no stop
// marker, so a later explicit start (user or server) may try again.
func (p *Pont) interne(gen int, where, msg string) {
	p.mu.Lock()
	if gen != 0 && p.gen != gen {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	logf("session Snapchat non ouverte (%s, interne) : %s", where, msg)
	p.arreterGen(gen)
	emitStop("unavailable", "internal", texteInterne)
}

// stopper: lock or refused session. Stops the helper, writes the stop marker,
// forgets snapcap's store (the cookie) and tells the user. Never retried.
func (p *Pont) stopper(gen int, code, msg string) {
	p.mu.Lock()
	if gen != 0 && p.gen != gen {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	etat := "relogin_required"
	if code == "locked" {
		etat = "locked"
	}
	logf("ARRÊT Snapchat (%s) : %s", etat, msg)
	if h := p.helperCourant(); h != nil {
		ctx, cancel := context.WithTimeout(p.ctx, 3*time.Second)
		_, _ = h.Call(ctx, "stop", nil)
		cancel()
	}
	p.arreter()
	_ = writeJSON(p.path("arret.json"), arret{Etat: etat, Raison: code, Quand: time.Now().UnixMilli()})
	// The session is never reused, but its last state is kept (one copy, 600)
	// to find out afterwards why Snap refused it.
	if err := os.Rename(p.path("snapcap.json"), p.path("snapcap.json.arret")); err != nil {
		_ = os.Remove(p.path("snapcap.json"))
	}
	p.emitArret(etat)
}

func (p *Pont) crash(gen int) {
	p.mu.Lock()
	if p.gen != gen || p.h == nil {
		p.mu.Unlock()
		return
	}
	vecu := p.pret && time.Since(p.debut) >= vieVivante
	// Claimed here, once: appel and ecouter may both see the helper gone.
	h := p.h
	p.h = nil
	p.pret = false
	p.gen++
	p.mu.Unlock()
	_ = h.Close()
	logf("le module Snapchat s'est arrêté")
	if vecu {
		// It had been running a while: not a start-up failure. The bridge
		// exits (code 3) and the Jasette server restarts it with its backoff;
		// the session (cookies) is kept and the restart is a normal start
		// (fresh token). Never after a stop state (those are emitted, not
		// exits) and never a new login.
		logf("relance par le serveur Jasette (session gardée) / restart by the Jasette server (session kept)")
		p.shutdown()
		sortir(3)
		return
	}
	emitStop("relogin_required", "helper_exit", texteCrash)
}

func (p *Pont) helperCourant() helperConn {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.h
}

// arreter: stops the current helper (if any).
func (p *Pont) arreter() { p.arreterGen(0) }

func (p *Pont) arreterGen(gen int) {
	p.mu.Lock()
	if gen != 0 && p.gen != gen {
		p.mu.Unlock()
		return
	}
	h := p.h
	p.h = nil
	p.pret = false
	p.gen++
	p.mu.Unlock()
	if h != nil {
		_ = h.Close()
	}
}

// ecouter: the helper's events, until it is gone.
func (p *Pont) ecouter(gen int, h helperConn) {
	for ev := range h.Events() {
		switch ev.Ev {
		case "message":
			var m helperMsg
			if json.Unmarshal(ev.Item, &m) == nil {
				p.recu(gen, m)
			}
		case "self":
			var me struct {
				Name     string `json:"name"`
				Username string `json:"username"`
			}
			if json.Unmarshal(ev.Item, &me) == nil && (me.Name != "" || me.Username != "") {
				p.mu.Lock()
				p.nom, p.pseudo = me.Name, me.Username
				p.mu.Unlock()
				p.emitAccount()
			}
		case "friend_request":
			var d demande
			if json.Unmarshal(ev.Item, &d) == nil {
				p.demandeRecue(d)
			}
		case "live":
			// Snap refused the live-push socket: history and sending still
			// work, new messages only come with the next session start.
			logf("réception en direct indisponible (refus du duplex Snap) / live push unavailable")
		case "error":
			if ev.Code == "auth" || ev.Code == "locked" {
				p.stopper(gen, ev.Code, ev.Message)
				return
			}
			logf("helper : %s %s", ev.Code, ev.Message)
		}
	}
	p.crash(gen)
}

func (p *Pont) unpair() {
	p.arreter()
	p.forget()
	emitState("unpaired")
}

// forget: everything of this session on this machine (Snap is not told).
func (p *Pont) forget() {
	for _, f := range []string{"session.json", "snapcap.json", "snapcap.json.arret", "cache.json", "arret.json", "demandes.json"} {
		_ = os.Remove(p.path(f))
	}
	p.mu.Lock()
	p.sf = nil
	p.convs = map[string]*conv{}
	p.msgs = map[string][]Message{}
	p.vus = newDedupe()
	p.backfill = map[string]bool{}
	p.suivi = suiviDemandes{Traitees: map[string]demandeTraitee{}, Vues: map[string]int64{}}
	p.demandes = map[string]*demande{}
	p.mu.Unlock()
}

func (p *Pont) shutdown() {
	p.mu.Lock()
	sale := p.sale
	p.mu.Unlock()
	if sale {
		p.sauverCache()
	}
	if h := p.helperCourant(); h != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = h.Call(ctx, "shutdown", nil)
		cancel()
	}
	p.arreter()
	p.mu.Lock()
	rel := p.verrou
	p.verrou = nil
	p.mu.Unlock()
	if rel != nil {
		rel()
	}
}

func (p *Pont) emitAccount() {
	p.mu.Lock()
	nom, pseudo := p.nom, p.pseudo
	p.mu.Unlock()
	if nom == "" {
		nom = pseudo
	}
	if nom == "" {
		nom = "Snapchat"
	}
	compte := ""
	if pseudo != "" {
		compte = "@" + pseudo
	}
	emit("account", map[string]any{"service": serviceName(), "name": nom, "id": "snapchat", "email": compte, "experimental": true})
}

// appel: one call that reaches Snap: paced, and stopped on lock/auth.
func (p *Pont) appel(where, cmd string, fields map[string]any) (json.RawMessage, error) {
	p.mu.Lock()
	h, gen, pret := p.h, p.gen, p.pret
	p.mu.Unlock()
	if h == nil || !pret {
		return nil, errPasPret
	}
	ctx, cancel := context.WithTimeout(p.ctx, 3*time.Minute)
	defer cancel()
	if err := p.api.wait(ctx); err != nil {
		return nil, err
	}
	// Recheck after the wait: a stop may have happened meanwhile.
	p.mu.Lock()
	same := p.gen == gen && p.pret
	p.mu.Unlock()
	if !same {
		return nil, errPasPret
	}
	res, err := h.Call(ctx, cmd, fields)
	if err != nil {
		var he *helperErr
		if errors.As(err, &he) && (he.Code == "auth" || he.Code == "locked") {
			p.stopper(gen, he.Code, he.Message)
			return nil, fmt.Errorf("%s", map[bool]string{true: texteLocked, false: texteRelogin}[he.Code == "locked"])
		}
		if errors.Is(err, errHelperGone) {
			p.crash(gen)
		}
		if errors.As(err, &he) {
			return nil, errors.New(he.Message)
		}
		return nil, err
	}
	return res, nil
}
