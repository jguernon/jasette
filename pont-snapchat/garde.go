package main

// The guards: pace, dedupe, the stop marker, the session file and the
// bilingual texts. Everything here is about not getting the account locked.

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Limits (see INTEGRATION.md). Variables so the tests can shrink the gap.
var (
	gapAPI = 1500 * time.Millisecond // at least, between two calls reaching Snap
	// History is held back until this long without a new history message.
	pauseHistorique = 1500 * time.Millisecond
	// The longest a login/start may take (bundle boot + Snap's SSO + the
	// messaging session); past it: unavailable/internal, login kept.
	delaiOuverture = 3 * time.Minute
	// A live message from a conversation without a name (new, or a
	// non-friend): the list is reread after this pause (several new
	// conversations share one reading), at most once a minute per
	// conversation.
	pauseNom = 5 * time.Second
	nomMin   = time.Minute
)

const (
	backfillConvs   = 20               // conversations kept from the first list
	backfillMsgs    = 30               // messages kept per conversation from history
	keepMsgs        = 200              // messages kept per conversation in memory (live ones)
	refreshListe    = 15 * time.Minute // the list is reread at most this often
	typingMin       = 5 * time.Second  // one « typing » per conversation at most this often
	dedupeMax       = 20000
	sendEchoTimeout = 60 * time.Second
	maxTexte        = 4000
)

// ---- Texts (FR / EN) ----

var (
	errRisque = errors.New("Snapchat est expérimental : acceptez d'abord l'avertissement (client non officiel, risque de blocage du compte) / " +
		"Snapchat is experimental: accept the warning first (unofficial client, account lock risk)")
	errCookie = errors.New("cookie de session Snapchat absent : connectez-vous sur web.snapchat.com dans la fenêtre, puis réessayez / " +
		"Snapchat session cookie missing: log in on web.snapchat.com in the window, then try again")
	errUA = errors.New("navigateur de la fenêtre de connexion inconnu (user agent) : refaites la connexion / " +
		"login window's browser unknown (user agent): log in again")
	errMediaRecu = errors.New("Snapchat : impossible d'afficher ce média, ouvrez Snapchat / " +
		"Snapchat: this media could not be shown, open Snapchat")
	errPasPret = errors.New("Snapchat n'est pas connecté / Snapchat is not connected")
)

const (
	texteLocked = "Snapchat a refusé l'accès (accès temporairement désactivé, limite ou blocage du compte). " +
		"Jasette a tout arrêté et ne réessaiera pas : vérifiez le compte dans l'appli Snapchat, attendez, puis reconnectez-vous vous-même. / " +
		"Snapchat refused access (access temporarily disabled, rate limit or account lock). " +
		"Jasette stopped everything and will not retry: check the account in the Snapchat app, wait, then log in again yourself."
	texteRelogin = "La session Snapchat a expiré ou a été refusée. Jasette s'est arrêté et ne se reconnecte pas tout seul : " +
		"reconnectez-vous dans Réglages > Comptes > Snapchat. / " +
		"The Snapchat session expired or was refused. Jasette stopped and does not log in again by itself: " +
		"log in again in Settings > Accounts > Snapchat."
	texteCrash = "Le module Snapchat s'est arrêté. Jasette ne le relance pas tout seul : reconnectez-vous dans Réglages > Comptes > Snapchat. / " +
		"The Snapchat helper stopped. Jasette does not restart it by itself: log in again in Settings > Accounts > Snapchat."
	texteInstance = "Snapchat est déjà ouvert par une autre instance de Jasette (une seule session par compte). / " +
		"Snapchat is already open in another Jasette instance (one session per account)."
	texteBundle = "Impossible de télécharger l'application web de Snapchat (réseau ou refus de Snap). Reconnectez-vous plus tard pour réessayer. / " +
		"Could not download Snapchat's web app (network, or Snap refused). Log in again later to retry."
	texteIncompatible = "Snapchat a changé son application web : cette version de Jasette ne la reconnaît plus. Attendez une mise à jour de Jasette. / " +
		"Snapchat changed its web app: this Jasette version no longer recognizes it. Wait for a Jasette update."
	texteInterne = "Le module Snapchat n'a pas pu ouvrir la session (erreur interne ou délai dépassé). Votre connexion est gardée : réessayez plus tard. / " +
		"The Snapchat module could not open the session (internal error or timeout). Your login is kept: try again later."
)

// ---- Pace ----

type throttle struct {
	mu   sync.Mutex
	next time.Time
}

// wait: at least gapAPI (plus up to half of it, random) since the last call.
func (t *throttle) wait(ctx context.Context) error { return t.waitGap(ctx, gapAPI) }

// waitGap: the same with another gap (Snap's static files).
func (t *throttle) waitGap(ctx context.Context, gap time.Duration) error {
	t.mu.Lock()
	now := time.Now()
	at := t.next
	if at.Before(now) {
		at = now
	}
	jitter := time.Duration(0)
	if gap > 1 {
		jitter = time.Duration(rand.Int64N(int64(gap/2) + 1))
	}
	t.next = at.Add(gap + jitter)
	t.mu.Unlock()
	if d := time.Until(at); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return ctx.Err()
}

// ---- Dedupe ----

type dedupe struct {
	seen  map[string]bool
	order []string
}

func newDedupe() *dedupe { return &dedupe{seen: map[string]bool{}} }

// add: true the first time (conv, id) is seen.
func (d *dedupe) add(conv, id string) bool {
	k := conv + "\x00" + id
	if d.seen[k] {
		return false
	}
	d.seen[k] = true
	d.order = append(d.order, k)
	if len(d.order) > dedupeMax {
		drop := d.order[:len(d.order)-dedupeMax]
		for _, o := range drop {
			delete(d.seen, o)
		}
		d.order = append([]string(nil), d.order[len(drop):]...)
	}
	return true
}

// ---- Files ----

// writeWhole: write in full (0600), then rename: never half a file.
func writeWhole(path string, data []byte) error {
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Chmod(tmp, 0o600)
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return writeWhole(path, b)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// vieVivante: a helper that dies after running this long is restarted (the
// bridge exits, the Jasette server restarts it); sooner, it is a start-up
// failure and waits for the user (no login loop against Snap).
var vieVivante = 10 * time.Minute

// sortir: the bridge's exit (tests replace it).
var sortir = func(code int) { os.Exit(code) }

// sessionFile: never a cookie (they live in snapcap.json, owned by the helper).
type sessionFile struct {
	UserAgent     string `json:"user_agent"`
	AccepteRisque bool   `json:"accepte_risque"`
	AccepteLe     int64  `json:"accepte_le"` // ms
	BackfillFait  bool   `json:"backfill_fait"`
}

// arret: written on lock/auth failure; while present, nothing starts by itself.
type arret struct {
	Etat   string `json:"etat"` // locked | relogin_required
	Raison string `json:"raison"`
	Quand  int64  `json:"quand"`
}
