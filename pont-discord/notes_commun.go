package main

// « Quoi de neuf ? »: the part shared by all bridges (PROTOCOLE.md, §5.12).
// This file is copied as is into every bridge that publishes a note
// (pont-ig, pont-meta, pont-wa, pont-telegram, pont-bluesky, pont-discord):
// change it
// everywhere at once.
//
// The bridge keeps my current note in <data>/<service>/notes-etat.json
// (0600): text, date, expiry, source (« main » or « musique »), the handwritten
// note set aside by music, the old bio (services where
// the note is a bio) and the dates of the last publications (safeguard:
// at most parHeure publications per sliding hour).
//
// One command = at most one request to the service: never a retry,
// never a loop. The text of the current note is not republished.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// etatNote: what the bridge knows about my note on its service.
type etatNote struct {
	Text     string `json:"text"`
	Time     int64  `json:"time"`    // ms
	Expires  int64  `json:"expires"` // ms, 0: no expiry
	Source   string `json:"source"`
	Audience int    `json:"audience"`
	// The note's id on the service (Instagram: inbox_tray_item_id;
	// Messenger: rich_status_id), to clear it.
	ID string `json:"id,omitempty"`

	// The handwritten note that music replaced.
	MainText     string `json:"main_text,omitempty"`
	MainTime     int64  `json:"main_time,omitempty"`
	MainAudience int    `json:"main_audience,omitempty"`

	// Ancienne: the bio from before the first note (WhatsApp, Telegram,
	// Bluesky), restored on clear. nil: nothing kept.
	Ancienne *string `json:"ancienne,omitempty"`

	// The dates (ms) of the publications in the last hour.
	Publications []int64 `json:"publications,omitempty"`
}

// erreurNote: a message already clear to the user, shown as is.
type erreurNote string

func (e erreurNote) Error() string { return string(e) }

// opsNote: what each service can do.
type opsNote struct {
	nom      string        // « Instagram », for messages
	limite   int           // characters (code points) at most
	parHeure int           // publications at most per sliding hour
	duree    time.Duration // lifetime of a note on the service (0: none)
	// publier sets `texte`; returns the note's id on the service (or "").
	// It may fill e.Ancienne (the previous bio) if it is nil.
	publier func(ctx context.Context, texte string, audience int, e *etatNote) (string, error)
	// effacer removes the note (or restores e.Ancienne).
	effacer func(ctx context.Context, e *etatNote) error
}

type notesPont struct {
	mu   sync.Mutex
	ops  opsNote
	etat etatNote
	lu   bool
	// maintenant: the clock (replaced in tests).
	maintenant func() time.Time
}

const dureeNoteMain = 24 * time.Hour

func nouvellesNotes(ops opsNote) *notesPont {
	return &notesPont{ops: ops, maintenant: time.Now}
}

func cheminEtatNote() string {
	return filepath.Join(dataDir(), serviceName(), "notes-etat.json")
}

// charger: call with n.mu held.
func (n *notesPont) charger() {
	if n.lu {
		return
	}
	n.lu = true
	if b, err := os.ReadFile(cheminEtatNote()); err == nil {
		_ = json.Unmarshal(b, &n.etat)
	}
}

func (n *notesPont) garder() {
	b, err := json.MarshalIndent(&n.etat, "", "  ")
	if err != nil {
		return
	}
	if err := writeWhole(cheminEtatNote(), append(b, '\n')); err != nil {
		log.Warn().Err(err).Msg("notes-etat.json")
	}
}

// echue: the current note is past its expiry (the service removed it).
// Call with n.mu held.
func (n *notesPont) echue(ms int64) bool {
	return n.etat.Text != "" && n.etat.Expires > 0 && ms >= n.etat.Expires
}

// noteMoi: the note_moi event for the state. Call with n.mu held.
func (n *notesPont) noteMoi() map[string]any {
	ms := n.maintenant().UnixMilli()
	if n.echue(ms) {
		n.etat.Text, n.etat.ID = "", ""
		n.etat.Expires = 0
		n.etat.Source = "main"
	}
	f := map[string]any{
		"text": n.etat.Text, "time": n.etat.Time, "expires": n.etat.Expires,
		"source": cmpOrNote(n.etat.Source, "main"), "audience": n.etat.Audience,
	}
	if n.mainValide(ms) {
		f["main_text"] = n.etat.MainText
		f["main_time"] = n.etat.MainTime
	}
	return f
}

// mainValide: a handwritten note is set aside and is less than 24 h old.
func (n *notesPont) mainValide(ms int64) bool {
	return n.etat.MainText != "" && ms-n.etat.MainTime < dureeNoteMain.Milliseconds()
}

// annoncer: my current note (when the bridge is ready).
func (n *notesPont) annoncer() {
	n.mu.Lock()
	n.charger()
	f := n.noteMoi()
	n.mu.Unlock()
	emit("note_moi", f)
}

func resultatNote(op, req string, err error) {
	f := map[string]any{"op": op, "ok": err == nil}
	if req != "" {
		f["req"] = req
	}
	if err != nil {
		f["error"] = err.Error()
	}
	emit("note_result", f)
}

// clair: the error to show, in French.
func (n *notesPont) clair(op string, err error) error {
	var e erreurNote
	if errors.As(err, &e) {
		return e
	}
	verbe := "publiée"
	if op == "clear" {
		verbe = "effacée"
	}
	return erreurNote(fmt.Sprintf("La note %s n'a pas pu être %s : %v", n.ops.nom, verbe, err))
}

// quota: true if one more publication is allowed. Call with n.mu held.
func (n *notesPont) quota(ms int64) bool {
	garde := n.etat.Publications[:0]
	for _, t := range n.etat.Publications {
		if ms-t < time.Hour.Milliseconds() {
			garde = append(garde, t)
		}
	}
	n.etat.Publications = garde
	return len(garde) < n.ops.parHeure
}

func (n *notesPont) tropDePublications() error {
	return erreurNote(fmt.Sprintf("Trop de publications sur %s en une heure : réessaie plus tard.", n.ops.nom))
}

// set: note_set. At most one request to the service.
func (n *notesPont) set(ctx context.Context, texte string, audience int, source, req string, pret bool) {
	texte = strings.TrimSpace(texte)
	if source != "musique" {
		source = "main"
	}
	if audience != 1 {
		audience = 0
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.charger()
	ms := n.maintenant().UnixMilli()
	switch {
	case texte == "":
		resultatNote("set", req, erreurNote("La note est vide."))
		return
	case !utf8.ValidString(texte) || utf8.RuneCountInString(texte) > n.ops.limite:
		resultatNote("set", req, erreurNote(fmt.Sprintf("%s : %d caractères au plus.", n.ops.nom, n.ops.limite)))
		return
	case !pret:
		resultatNote("set", req, erreurNote(fmt.Sprintf("%s n'est pas connecté.", n.ops.nom)))
		return
	}
	if n.echue(ms) {
		n.etat.Text, n.etat.ID = "", ""
	}
	if n.etat.Text == texte && cmpOrNote(n.etat.Source, "main") == source && n.etat.Audience == audience {
		// Already the current note: nothing to publish.
		resultatNote("set", req, nil)
		return
	}
	if !n.quota(ms) {
		resultatNote("set", req, n.tropDePublications())
		return
	}
	n.etat.Publications = append(n.etat.Publications, ms)
	id, err := n.ops.publier(ctx, texte, audience, &n.etat)
	if err != nil {
		n.garder()
		log.Warn().Err(err).Msg("note : publication")
		resultatNote("set", req, n.clair("set", err))
		return
	}
	if source == "musique" {
		// Music overrides a handwritten note: we set it
		// aside (to restore it when the music stops).
		if n.etat.Text != "" && cmpOrNote(n.etat.Source, "main") == "main" {
			n.etat.MainText, n.etat.MainTime, n.etat.MainAudience = n.etat.Text, n.etat.Time, n.etat.Audience
		}
	} else {
		n.etat.MainText, n.etat.MainTime, n.etat.MainAudience = "", 0, 0
	}
	n.etat.Text, n.etat.Time, n.etat.Source, n.etat.Audience, n.etat.ID = texte, ms, source, audience, id
	n.etat.Expires = 0
	if n.ops.duree > 0 {
		n.etat.Expires = ms + n.ops.duree.Milliseconds()
	}
	n.garder()
	f := n.noteMoi()
	emit("note_moi", f)
	resultatNote("set", req, nil)
}

// clear: note_clear. Source « musique »: only a music note; the
// handwritten note set aside comes back if it is less than 24 h old (a
// single request: it replaces the music note).
func (n *notesPont) clear(ctx context.Context, source, req string, pret bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.charger()
	ms := n.maintenant().UnixMilli()
	if n.echue(ms) {
		n.etat.Text, n.etat.ID = "", ""
	}
	musique := source == "musique"
	if musique && (n.etat.Text == "" || n.etat.Source != "musique") {
		// Nothing musical to remove: a handwritten note stays.
		resultatNote("clear", req, nil)
		return
	}
	if n.etat.Text == "" && n.etat.Ancienne == nil {
		n.etat.MainText = ""
		n.garder()
		resultatNote("clear", req, nil)
		return
	}
	if !pret {
		resultatNote("clear", req, erreurNote(fmt.Sprintf("%s n'est pas connecté.", n.ops.nom)))
		return
	}
	if !n.quota(ms) {
		resultatNote("clear", req, n.tropDePublications())
		return
	}
	n.etat.Publications = append(n.etat.Publications, ms)
	if musique && n.mainValide(ms) {
		id, err := n.ops.publier(ctx, n.etat.MainText, n.etat.MainAudience, &n.etat)
		if err != nil {
			n.garder()
			resultatNote("clear", req, n.clair("clear", err))
			return
		}
		n.etat.Text, n.etat.Time, n.etat.Source, n.etat.Audience, n.etat.ID =
			n.etat.MainText, n.etat.MainTime, "main", n.etat.MainAudience, id
		n.etat.MainText, n.etat.MainTime, n.etat.MainAudience = "", 0, 0
		n.etat.Expires = 0
		if n.ops.duree > 0 {
			n.etat.Expires = ms + n.ops.duree.Milliseconds()
		}
	} else {
		if err := n.ops.effacer(ctx, &n.etat); err != nil {
			n.garder()
			resultatNote("clear", req, n.clair("clear", err))
			return
		}
		n.etat.Text, n.etat.ID, n.etat.Source, n.etat.Expires = "", "", "main", 0
		n.etat.Time = ms
		n.etat.MainText, n.etat.MainTime, n.etat.MainAudience = "", 0, 0
		n.etat.Ancienne = nil
	}
	n.garder()
	emit("note_moi", n.noteMoi())
	resultatNote("clear", req, nil)
}

func cmpOrNote(a, b string) string {
	if a == "" {
		return b
	}
	return a
}
