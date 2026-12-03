package main

// Time-sensitive points (« échéances », PROTOCOLE.md §10 bis). The
// continuity's analysis (contexte.go) gives a point a deadline when it has one
// (« Jérémie te rembourse le 15 », « je te reviens demain »). Clients put a ✨
// on the avatar of a conversation whose deadline is near or past, so it shows
// without opening the conversation.
//
// Since nobody opens the conversation, the server analyses it by itself: a
// message (received or sent) that speaks of time, money or a commitment
// (parleDeTemps) starts an analysis of its conversation a little later
// (several messages in a row: one analysis). Every analysis, asked by a
// device or not, refreshes that conversation's deadlines in
// contexte_echeances.json; the near ones go to all devices in a `contexte`
// frame `action: "echeances"` (id 0) whenever the list changes, and on demand.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	echeanceProche      = 24 * time.Hour      // shown from a day before
	echeanceGardee      = 7 * 24 * time.Hour  // and up to a week after
	echeanceOubli       = 30 * 24 * time.Hour // forgotten a month after
	echeanceDelai       = 90 * time.Second    // analysis after the last message of a burst
	echeanceRecent      = 6 * time.Hour       // older messages (history sync): ignored
	echeanceParHeure    = 40                  // background analyses per hour at most
	echeancesConvsMax   = 500
	echeancesParConv    = 4
	echeanceTexteMax    = 600
	echeancesIntervalle = 5 * time.Minute // the list is checked again (time passes)
)

// Echeance: a point with a deadline, as kept.
type Echeance struct {
	Conv     string `json:"conv"`
	Texte    string `json:"texte"`
	Genre    string `json:"genre"`
	Echeance string `json:"echeance"` // as Claude gave it: 2026-12-15 or 2026-12-15T17:00
	Quand    int64  `json:"quand"`    // ms: when it is due (a date alone: the end of that day)
	// Utile: until when a reminder is worth it (ms; Claude's utile_jusqua,
	// otherwise a week after Quand): no ✨ after that.
	Utile  int64 `json:"utile,omitempty"`
	Retard bool  `json:"retard,omitempty"`
}

var echeancesEtat struct {
	mu        sync.Mutex
	annoncee  string // the list last broadcast (JSON)
	minuteurs map[string]*time.Timer
	langue    string // the last language a device asked an analysis in
	limiteur  *Limiteur
}

func echeancesPath() string { return filepath.Join(serveurDir(), "contexte_echeances.json") }

func lireEcheances() map[string][]Echeance {
	r := map[string][]Echeance{}
	if data, err := os.ReadFile(echeancesPath()); err == nil {
		_ = json.Unmarshal(data, &r)
	}
	return r
}

// lireDateEcheance: « 2026-12-15 » (the end of that day), « 2026-12-15T17:00 »,
// « 2026-12-15 17:00 » or RFC 3339, in the server's time zone.
func lireDateEcheance(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	for _, f := range []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04"} {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			return t, true
		}
	}
	if t, err := time.ParseInLocation("2006-01-02", s, time.Local); err == nil {
		return t.Add(24*time.Hour - time.Minute), true
	}
	return time.Time{}, false
}

// garderEcheances: the conversation's deadlines become those of its last
// analysis (a promise kept or no longer mentioned goes away).
func (s *Serveur) garderEcheances(conv string, points []PointContexte) {
	if !idValide(conv) {
		return
	}
	var l []Echeance
	for _, p := range points {
		t, ok := lireDateEcheance(p.Echeance)
		texte := strings.TrimSpace(p.Texte)
		if !ok || texte == "" || len(texte) > echeanceTexteMax || p.Genre == "repondu" || p.Genre == "provenance" {
			continue
		}
		utile := t.Add(echeanceGardee)
		if u, ok := lireDateEcheance(p.UtileJusqua); ok && u.After(t.Add(-time.Minute)) && u.Before(utile) {
			utile = u
		}
		if len(l) < echeancesParConv {
			l = append(l, Echeance{Conv: conv, Texte: texte, Genre: p.Genre, Echeance: p.Echeance, Quand: t.UnixMilli(), Utile: utile.UnixMilli()})
		}
	}
	err := avecVerrou(func() error {
		toutes := lireEcheances()
		if len(l) == 0 && len(toutes[conv]) == 0 {
			return nil
		}
		if len(l) == 0 {
			delete(toutes, conv)
		} else {
			toutes[conv] = l
		}
		limite := time.Now().Add(-echeanceOubli).UnixMilli()
		for k, v := range toutes {
			v = slices.DeleteFunc(v, func(e Echeance) bool { return e.Quand < limite })
			if len(v) == 0 {
				delete(toutes, k)
			} else {
				toutes[k] = v
			}
		}
		// Bounded: the deadlines furthest in the past go first.
		for len(toutes) > echeancesConvsMax {
			vieille, quand := "", int64(1<<62)
			for k, v := range toutes {
				if v[0].Quand < quand {
					vieille, quand = k, v[0].Quand
				}
			}
			delete(toutes, vieille)
		}
		data, _ := json.Marshal(toutes)
		return ecrireSecret(echeancesPath(), data)
	})
	if err != nil {
		logf("contexte : échéances : %v", err)
		return
	}
	s.annoncerEcheances(false)
}

// listeEcheances: the deadlines to show now (within a day, or past by less
// than a week), without the points marked done or put off; soonest first.
func listeEcheances() []Echeance {
	if modeDemo {
		return echeancesDemo()
	}
	maintenant := time.Now()
	r := []Echeance{}
	for conv, l := range lireEcheances() {
		regles := reglesDe(conv)
		for _, e := range l {
			t := time.UnixMilli(e.Quand)
			utile := t.Add(echeanceGardee)
			if e.Utile > 0 {
				utile = time.UnixMilli(e.Utile)
			}
			// Too early, or too late for a reminder to be worth it (a bedtime an hour ago).
			if t.After(maintenant.Add(echeanceProche)) || maintenant.After(utile) {
				continue
			}
			if slices.ContainsFunc(regles, func(r PointRegle) bool { return r.Etat != "retenir" && r.Texte == e.Texte }) {
				continue
			}
			e.Conv = conv
			e.Retard = t.Before(maintenant)
			r = append(r, e)
		}
	}
	slices.SortFunc(r, func(a, b Echeance) int {
		if a.Quand != b.Quand {
			return int(min(max(a.Quand-b.Quand, -1), 1))
		}
		return strings.Compare(a.Conv+a.Texte, b.Conv+b.Texte)
	})
	return r
}

// annoncerEcheances: the list to all devices, when it changed (or always).
func (s *Serveur) annoncerEcheances(toujours bool) {
	l := listeEcheances()
	data, _ := json.Marshal(l)
	echeancesEtat.mu.Lock()
	pareille := string(data) == echeancesEtat.annoncee
	echeancesEtat.annoncee = string(data)
	echeancesEtat.mu.Unlock()
	if pareille && !toujours {
		return
	}
	trame, _ := json.Marshal(map[string]any{"contexte": map[string]any{"id": 0, "action": "echeances", "echeances": l, "actif": modeDemo || lireConfigContexte().Cle != ""}})
	s.mu.Lock()
	s.diffuserVerrouille(append(trame, '\n'))
	s.mu.Unlock()
}

// surveillerEcheances: time passes (a deadline becomes near, or past).
func (s *Serveur) surveillerEcheances() {
	for range time.Tick(echeancesIntervalle) {
		s.annoncerEcheances(false)
	}
}

// parleDeTemps: a message that may carry a deadline or a commitment
// (French and English). Only those start a background analysis.
var motsDeTemps = regexp.MustCompile(`(?i)demain|ce soir|à soir|cette semaine|semaine prochaine|fin de semaine|lundi|mardi|mercredi|jeudi|vendredi|samedi|dimanche|aujourd'hui|tantôt|tout à l'heure|d'ici |avant le |au plus tard|janvier|février|fevrier|\bmars\b|avril|mai |juin|juillet|août|aout|septembre|octobre|novembre|décembre|decembre|rembours|je te dois|je vous dois|tu me dois|me dois|payer|paye |virement|interac|promis|promets|j'vais te|je vais te|je vais vous|je te reviens|je vous reviens|je t'envoie|je t'enverrai|je te l'envoie|rendez-vous|\brdv\b|échéance|date limite|\b(?:le|du|au) \d{1,2}\b|\b\d{1,2} ?h ?\d{0,2}\b|\d ?\$|\$ ?\d|tomorrow|tonight|this week|next week|weekend|monday|tuesday|wednesday|thursday|friday|saturday|sunday|today|deadline|\bdue\b|pay you back|\bowe\b|i'll send|i'll get back|i will send|promise|appointment|\b\d{1,2} ?(?:am|pm)\b|january|february|\bmarch\b|april|june|july|august|september|october|november|december`)

func parleDeTemps(texte string) bool { return motsDeTemps.MatchString(texte) }

// surMessage: a bridge's `message` event (under s.mu: nothing slow here). A
// recent message that speaks of time schedules its conversation's analysis.
func (s *Serveur) surMessage(svc string, ligne []byte) {
	var ev struct {
		Item struct {
			Conv string `json:"conv"`
			Text string `json:"text"`
			Time int64  `json:"time"`
		} `json:"item"`
	}
	if json.Unmarshal(ligne, &ev) != nil || ev.Item.Conv == "" || !parleDeTemps(ev.Item.Text) {
		return
	}
	if ev.Item.Time > 0 && time.Since(time.UnixMilli(ev.Item.Time)) > echeanceRecent {
		return
	}
	prefixe, ok := prefixeService[svc]
	if !ok || svc == "claude" {
		return
	}
	conv := prefixe + ev.Item.Conv
	if !idValide(conv) {
		return
	}
	echeancesEtat.mu.Lock()
	defer echeancesEtat.mu.Unlock()
	if echeancesEtat.minuteurs == nil {
		echeancesEtat.minuteurs = map[string]*time.Timer{}
	}
	if m := echeancesEtat.minuteurs[conv]; m != nil {
		m.Reset(echeanceDelai)
		return
	}
	echeancesEtat.minuteurs[conv] = time.AfterFunc(echeanceDelai, func() { s.analyserEnFond(conv) })
}

// analyserEnFond: the conversation's analysis, as if a device had opened it
// (same cache: the device that opens it next gets it without a new call).
func (s *Serveur) analyserEnFond(conv string) {
	echeancesEtat.mu.Lock()
	delete(echeancesEtat.minuteurs, conv)
	if echeancesEtat.limiteur == nil {
		echeancesEtat.limiteur = nouveauLimiteur(echeanceParHeure, time.Hour)
	}
	limiteur := echeancesEtat.limiteur
	langue := cmpOr(echeancesEtat.langue, "fr")
	echeancesEtat.mu.Unlock()
	if lireConfigContexte().Cle == "" {
		return
	}
	if !limiteur.permis("fond") {
		logf("contexte : analyse en arrière-plan sautée (plus de %d par heure)", echeanceParHeure)
		return
	}
	s.mu.Lock()
	var personne []string
	for _, p := range s.marques.Personnes {
		if slices.Contains(p.Convs, conv) {
			personne = slices.Clone(p.Convs)
			break
		}
	}
	s.mu.Unlock()
	ctx, fin := context.WithTimeout(context.Background(), 3*time.Minute)
	defer fin()
	if _, _, err := s.analyserContexte(ctx, conv, personne, langue); err != nil {
		logf("contexte : analyse en arrière-plan : %v", err)
	}
}

// retenirLangue: the language devices ask in, for the background analyses.
func retenirLangue(langue string) {
	if langue != "fr" && langue != "en" {
		return
	}
	echeancesEtat.mu.Lock()
	echeancesEtat.langue = langue
	echeancesEtat.mu.Unlock()
}
