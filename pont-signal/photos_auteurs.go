package main

// Author photos in groups (PROTOCOLE.md §5.13), with care.
// Same file in pont-wa, pont-signal and pont-telegram.
//
// Each message from someone else in a group carries « sender_id », and
// {"ev":"sender_avatar","service":…,"id":<sender_id>,"path":…} gives their photo.
// The rules, as requested by Jonathan:
//   - lazy: only for authors of messages actually loaded
//     or received in a group (noter);
//   - once per person per day, with state on disk
//     (<data>/<service>/auteurs.json): an already-known photo is given again
//     without network;
//   - at most auteursParMinute requests per minute, spread out (one every
//     six seconds), and auteursParJour per day;
//   - never a burst: a single, small queue (auteursFile); what doesn't
//     fit waits until the author is seen again;
//   - a refusal from the service (limit, privacy, no photo) keeps the
//     initials, with no new attempt before the next day.

import (
	"context"
	"encoding/json"
	"os"
	"sync"
	"time"
)

const (
	auteursParMinute = 10
	auteursParJour   = 200
	auteursFile      = 32
)

// What we know about an author: their photo on disk (empty: the
// initials) and the day of the last request.
type entreeAuteur struct {
	Path  string `json:"path,omitempty"`
	Jour  string `json:"jour"`
	Refus bool   `json:"refus,omitempty"`
}

// The state kept on disk: the day's count and each author.
type etatAuteurs struct {
	Jour   string                  `json:"jour"`
	Compte int                     `json:"compte"`
	Gens   map[string]entreeAuteur `json:"gens"`
}

type photosAuteurs struct {
	mu       sync.Mutex
	fichier  string
	etat     etatAuteurs
	annonces map[string]string // id → path already announced to clients (this session)
	enFile   map[string]bool
	file     chan string
	dernier  time.Time

	// charger: the request to the service (downloads and returns the path; ""
	// without error: no photo). refus: the error is a refusal from the service
	// (nothing before tomorrow) rather than a transient failure.
	charger func(ctx context.Context, id string) (string, error)
	refus   func(error) bool
	// Replaceable by the tests.
	horloge  func() time.Time
	attendre func(ctx context.Context, d time.Duration) error
	emettre  func(id, path string)
}

func nouvellesPhotosAuteurs(fichier string, charger func(context.Context, string) (string, error), refus func(error) bool) *photosAuteurs {
	a := &photosAuteurs{
		fichier:  fichier,
		annonces: map[string]string{},
		enFile:   map[string]bool{},
		file:     make(chan string, auteursFile),
		charger:  charger,
		refus:    refus,
		horloge:  time.Now,
		attendre: dormir,
		emettre: func(id, path string) {
			emit("sender_avatar", map[string]any{"service": serviceName(), "id": id, "path": path})
		},
	}
	if b, err := os.ReadFile(fichier); err == nil {
		_ = json.Unmarshal(b, &a.etat)
	}
	if a.etat.Gens == nil {
		a.etat.Gens = map[string]entreeAuteur{}
	}
	return a
}

func dormir(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *photosAuteurs) jour() string { return a.horloge().Format("2006-01-02") }

func surDisque(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Size() > 0
}

// noter: a message from someone else in a group, loaded or received. Gives back
// their known photo (once per session) and requests it at most once per
// day. Never blocks.
func (a *photosAuteurs) noter(id string) {
	if a == nil || id == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	e, ok := a.etat.Gens[id]
	if ok && e.Path != "" && a.annonces[id] != e.Path && surDisque(e.Path) {
		a.annonces[id] = e.Path
		a.emettre(id, e.Path)
	}
	if (ok && e.Jour == a.jour()) || a.enFile[id] {
		return
	}
	select {
	case a.file <- id:
		a.enFile[id] = true
	default:
		// Queue full: we'll ask again when we see the author again.
	}
}

// connue: an author's photo already on disk, without a request ("" otherwise).
func (a *photosAuteurs) connue(id string) string {
	if a == nil {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if e := a.etat.Gens[id]; e.Path != "" && surDisque(e.Path) {
		return e.Path
	}
	return ""
}

// boucle: the requests, one at a time.
func (a *photosAuteurs) boucle(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case id := <-a.file:
			if a.traiter(ctx, id) != nil {
				return
			}
		}
	}
}

// traiter: one request, if the day and the caps allow it. Returns
// only the context's error (end of the bridge).
func (a *photosAuteurs) traiter(ctx context.Context, id string) error {
	a.mu.Lock()
	delete(a.enFile, id)
	jour := a.jour()
	if a.etat.Gens[id].Jour == jour {
		a.mu.Unlock()
		return nil
	}
	if a.etat.Jour != jour {
		a.etat.Jour, a.etat.Compte = jour, 0
	}
	if a.etat.Compte >= auteursParJour {
		a.mu.Unlock()
		return nil // daily cap: we'll ask again tomorrow, when we see the author again
	}
	attente := time.Minute/auteursParMinute - a.horloge().Sub(a.dernier)
	a.mu.Unlock()
	if !a.dernier.IsZero() && attente > 0 {
		if err := a.attendre(ctx, attente); err != nil {
			return err
		}
	}
	a.mu.Lock()
	a.dernier = a.horloge()
	a.etat.Compte++
	a.mu.Unlock()

	path, err := a.charger(ctx, id)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil && !a.refus(err) {
		log.Debug().Err(err).Str("auteur", id).Msg("photo d'un auteur : panne passagère")
		a.garder()
		return nil
	}
	e := entreeAuteur{Path: path, Jour: jour, Refus: err != nil}
	if err != nil {
		e.Path = "" // refusal: initials until tomorrow
	}
	a.etat.Gens[id] = e
	a.garder()
	if e.Path != "" && a.annonces[id] != e.Path {
		a.annonces[id] = e.Path
		a.emettre(id, e.Path)
	}
	return nil
}

// garder: the state on disk (with a.mu).
func (a *photosAuteurs) garder() {
	if a.fichier == "" {
		return
	}
	b, err := json.Marshal(&a.etat)
	if err == nil {
		err = writeWhole(a.fichier, b)
	}
	if err != nil {
		log.Debug().Err(err).Msg("état des photos d'auteurs")
	}
}
