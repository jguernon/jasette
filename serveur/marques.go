// Marks: the Head, favorites, pinned, archived, private
// conversations, moods, quick emojis, corrections to the automatic
// grouping (groupes_auto), people and custom contacts (the person's
// profile, personnes.go), per-conversation mute (sourdine.go), spam (spam.go), the service order and Jasette's garder_archives and
// cacher_apres_jours settings, shared across all the user's devices (see
// PROTOCOLE.md, §5.5).
//
// The server keeps the reference copy in <data>/serveur/marques.json
// (0600, written by rename, with a marques.json.bak copy of the previous
// version). Each accepted change increments `version` and is broadcast
// to all clients; the replay sends its state right after {"auth":"ok"}.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unicode/utf8"
)

const (
	marquesParListe = 5000 // max ids per list
	tailleIdMax     = 512  // max bytes per id
	tailleMoodMax   = 64   // max bytes per mood name
	tailleEmojiMax  = 32   // max bytes per quick emoji (one grapheme)
)

// Marques: five ordered lists of conversation ids (prefixed « m: »
// for Messenger, « i: » for Instagram, « w: », « s: », « x: », « t: »,
// « b: », « d: », « r: », « l: », « a: » for WhatsApp, Signal, X, Telegram, Bluesky, Discord,
// Reddit, LinkedIn and iMessage, « k: », « g: », « c: », « e: », « f: »,
// « j: », « z: » for Slack, GroupMe, IRC, Matrix, Mastodon, XMPP and Zulip,
// « p: » for Snapchat, « h: » for Threads, « o: » for TikTok,
// no prefix for Google).
// Version 0: the server hasn't received anything yet.
//
// Archives: Jasette's own archiving, for services that can't
// archive (Messenger, Instagram, Signal, X). A new message received
// in one of these conversations removes it from there (desarchiverSiRecu),
// unless GarderArchives is true.
type Marques struct {
	Head     []string `json:"head"`
	Favoris  []string `json:"favoris"`
	Epingles []string `json:"epingles"`
	Archives []string `json:"archives"`
	// Privees: the conversations of the private list (PROTOCOLE.md, §5.5):
	// hidden everywhere except in the clients' Private view, and
	// excluded from the MCP. The code that opens this view stays on each device.
	Privees []string `json:"privees"`
	// Moods: the « Mood » chosen for a conversation (bubble colors and
	// thread background), {id: name}. The server doesn't know the names: it
	// keeps them as is; a client ignores a name it doesn't know.
	Moods map[string]string `json:"moods"`
	// Emojis: a conversation's « emoji rapide » (quick emoji), {id: emoji}, sent
	// with one tap by the button right of the input. Absent: none.
	Emojis map[string]string `json:"emojis"`
	// GroupesAuto: the manual correction of the inbox's automatic grouping
	// (« Ce n'est pas une promo », « Classer… »), {id:
	// "codes"|"promos"|"rdv"|"argent"|"avis"|"aucun"}. It always wins over detection,
	// done by each client. Absent (old file): empty.
	GroupesAuto map[string]string `json:"groupes_auto"`
	// GarderArchives: « Garder les conversations archivées hors de la boîte
	// de réception » (keep archived conversations out of the inbox). True: a received message no longer unarchives. Absent (old
	// file): false.
	GarderArchives bool `json:"garder_archives"`
	// CacherApresJours: « Cacher les conversations plus anciennes de la boîte
	// de réception » (hide older inbox conversations), in days (0: show all). Only clients filter
	// (when displaying); the server only keeps and shares it.
	// Absent (old file): 0.
	CacherApresJours int `json:"cacher_apres_jours"`
	// PresenceEnLigne: « Afficher qui est en ligne » (green dot, « Actif il
	// y a 12 min »). True by default, and for an old file without this field.
	// The server passes it on to the bridges (presence.go).
	PresenceEnLigne bool `json:"presence_en_ligne"`
	// SonsConversation: the conversation sound set, "bulle" (default),
	// "bois", "verre" or "aucun" (jeuSons). Only clients play them.
	SonsConversation string `json:"sons_conversation"`
	// NotesContacts: « Afficher les notes de mes contacts » (Head bubbles,
	// PROTOCOLE.md §5.12). True by default, and for an old file. The
	// server passes it on to the Instagram bridge (notes.go).
	NotesContacts bool `json:"notes_contacts"`
	// Stories: « Afficher les stories Facebook et Instagram » (ring around
	// avatars, PROTOCOLE.md §5.15). False by default. The server passes it
	// on to the Instagram and Messenger bridges (stories.go).
	Stories bool `json:"stories"`
	// StoriesOuvertes: {conversation id: time (ms) of the most recent story
	// opened from Jasette}. That contact's ring stays hidden until a
	// newer story. Purged after 48 h. Absent: empty.
	StoriesOuvertes map[string]int64 `json:"stories_ouvertes"`
	// Sourdine: {conversation id: deadline (ms), 0 = until
	// unmuted} (sourdine.go). Only silences the clients' system
	// notifications. Pruned once the deadline has passed. Absent: empty.
	Sourdine map[string]int64 `json:"sourdine"`
	// Spam: {conversation id: time (ms) it was marked} (spam.go). The
	// conversation leaves the clients' inbox and no longer notifies. Absent:
	// empty.
	Spam map[string]int64 `json:"spam"`
	// Poubelle: {conversation id: time (ms)} (poubelle.go). Positive: in
	// the trash (hidden, listed in Réglages > Poubelle); negative: the
	// trash was emptied, hidden for good. Absent: empty.
	Poubelle map[string]int64 `json:"poubelle"`
	// NotesMusique: the device that publishes « ce que j'écoute » (what I'm listening to; "": nobody).
	NotesMusique string `json:"notes_musique"`
	// NotesMusiqueFormat: what the music note says, "artiste" (default),
	// "genre" or "titre" (formatMusique).
	NotesMusiqueFormat string `json:"notes_musique_format"`
	// NotesServices: where « Quoi de neuf ? » publishes, ["tout"] or a list.
	NotesServices []string `json:"notes_services"`
	// OrdreServices: the service order chosen in « Dans la boîte de
	// réception » (their keys: "google", "messenger"…), shared like
	// the favorites order. Empty: each client's default order. The
	// server doesn't know the names: a client ignores an unknown key and
	// puts a missing service at the end. Absent (old file): empty.
	OrdreServices []string `json:"ordre_services"`
	// Personnes: conversations linked by hand (the person's profile,
	// personnes.go). PersonnesRefus: the « Pas la même personne » pairs.
	// Absent (old file): empty.
	Personnes      []Personne `json:"personnes"`
	PersonnesRefus [][]string `json:"personnes_refus"`
	// ContactsPerso: the name and photo chosen by hand in the profile
	// (contacts_perso.go), {id: {nom, photo, google}}. Absent: empty.
	ContactsPerso map[string]ContactPerso `json:"contacts_perso"`
	Version       int64                   `json:"version"`
	// Server-only, never sent to clients: since when (ms, server
	// clock) each id has been in Archives. Only a message received after
	// that time brings the conversation back to the Inbox (a reaction or an
	// update to an old message does not).
	ArchivesDepuis map[string]int64 `json:"archives_depuis,omitempty"`
}

func marquesPath() string { return filepath.Join(serveurDir(), "marques.json") }

// listes returns the five lists, in order (for loops).
func (m *Marques) listes() []*[]string {
	return []*[]string{&m.Head, &m.Favoris, &m.Epingles, &m.Archives, &m.Privees}
}

// normaliser: never a nil list (it would be written `null`), clean ids,
// an archive time for each archive (now, if missing) and
// none for an id no longer there.
func (m *Marques) normaliser() {
	for _, l := range m.listes() {
		*l = nettoyerIds(*l)
	}
	m.Moods = nettoyerMoods(m.Moods)
	m.Emojis = nettoyerEmojis(m.Emojis)
	m.GroupesAuto = nettoyerGroupesAuto(m.GroupesAuto)
	m.CacherApresJours = bornerJours(m.CacherApresJours)
	m.SonsConversation = jeuSons(m.SonsConversation)
	m.NotesMusique = bornerAppareil(m.NotesMusique)
	m.NotesMusiqueFormat = formatMusique(m.NotesMusiqueFormat)
	m.NotesServices = nettoyerServicesNotes(m.NotesServices)
	m.OrdreServices = nettoyerOrdreServices(m.OrdreServices)
	m.Personnes = nettoyerPersonnes(m.Personnes)
	m.PersonnesRefus = nettoyerRefus(m.PersonnesRefus)
	m.ContactsPerso = nettoyerContactsPerso(m.ContactsPerso)
	m.StoriesOuvertes = nettoyerStoriesOuvertes(m.StoriesOuvertes)
	m.Sourdine = nettoyerSourdine(m.Sourdine)
	m.Spam = nettoyerSpam(m.Spam)
	m.Poubelle = nettoyerPoubelle(m.Poubelle)
	depuis := make(map[string]int64, len(m.Archives))
	maintenant := time.Now().UnixMilli()
	for _, id := range m.Archives {
		if t, ok := m.ArchivesDepuis[id]; ok && t > 0 {
			depuis[id] = t
		} else {
			depuis[id] = maintenant
		}
	}
	m.ArchivesDepuis = depuis
}

func (m *Marques) memesListes(n *Marques) bool {
	a, b := m.listes(), n.listes()
	for i := range a {
		if !egales(*a[i], *b[i]) {
			return false
		}
	}
	return egalesMoods(m.Moods, n.Moods) && egalesMoods(m.Emojis, n.Emojis) && egalesMoods(m.GroupesAuto, n.GroupesAuto) && m.GarderArchives == n.GarderArchives &&
		m.CacherApresJours == n.CacherApresJours && m.PresenceEnLigne == n.PresenceEnLigne &&
		m.SonsConversation == n.SonsConversation && m.NotesContacts == n.NotesContacts &&
		m.NotesMusique == n.NotesMusique && m.NotesMusiqueFormat == n.NotesMusiqueFormat && egales(m.NotesServices, n.NotesServices) &&
		egales(m.OrdreServices, n.OrdreServices) &&
		egalesPersonnes(m.Personnes, n.Personnes) && egalesRefus(m.PersonnesRefus, n.PersonnesRefus) &&
		egalesContactsPerso(m.ContactsPerso, n.ContactsPerso) &&
		m.Stories == n.Stories && egalesStoriesOuvertes(m.StoriesOuvertes, n.StoriesOuvertes) &&
		egalesSourdine(m.Sourdine, n.Sourdine) && egalesSpam(m.Spam, n.Spam) &&
		egalesPoubelle(m.Poubelle, n.Poubelle)
}

// cacherApresJoursMax: beyond ten years, might as well show everything.
const cacherApresJoursMax = 3650

// bornerJours: cacher_apres_jours between 0 (show all) and
// cacherApresJoursMax; negative or oversized: 0.
func bornerJours(j int) int {
	if j < 0 || j > cacherApresJoursMax {
		return 0
	}
	return j
}

// nettoyerMoods: never nil, no empty or oversized id or name, bounded.
func nettoyerMoods(m map[string]string) map[string]string {
	return nettoyerObjet(m, tailleMoodMax)
}

// nettoyerEmojis: likewise, an emoji of at most 32 bytes.
func nettoyerEmojis(m map[string]string) map[string]string {
	return nettoyerObjet(m, tailleEmojiMax)
}

// nettoyerObjet: {id: value}, never nil, no empty or oversized id or value
// (values of at most `max` bytes), bounded.
func nettoyerObjet(m map[string]string, max int) map[string]string {
	r := make(map[string]string, len(m))
	for id, nom := range m {
		if id == "" || len(id) > tailleIdMax || !utf8.ValidString(id) ||
			nom == "" || len(nom) > max || !utf8.ValidString(nom) {
			continue
		}
		if len(r) >= marquesParListe {
			break
		}
		r[id] = nom
	}
	return r
}

func egalesMoods(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for id, nom := range a {
		if v, ok := b[id]; !ok || v != nom {
			return false
		}
	}
	return true
}

// unirMoods: the moods of `dabord`, then those of `ensuite` for the ids
// it lacks.
func unirMoods(dabord, ensuite map[string]string) map[string]string {
	return nettoyerMoods(unirObjets(dabord, ensuite))
}

// unirEmojis: same, for the quick emojis.
func unirEmojis(dabord, ensuite map[string]string) map[string]string {
	return nettoyerEmojis(unirObjets(dabord, ensuite))
}

// nettoyerGroupesAuto: like the emojis, but only known values
// remain.
func nettoyerGroupesAuto(m map[string]string) map[string]string {
	r := nettoyerObjet(m, 16)
	for id, g := range r {
		if !groupeAutoConnu(g) {
			delete(r, id)
		}
	}
	return r
}

func groupeAutoConnu(g string) bool {
	switch g {
	case "codes", "promos", "rdv", "argent", "avis", "aucun":
		return true
	}
	return false
}

// unirGroupesAuto: same, for the automatic grouping corrections.
func unirGroupesAuto(dabord, ensuite map[string]string) map[string]string {
	return nettoyerGroupesAuto(unirObjets(dabord, ensuite))
}

func unirObjets(dabord, ensuite map[string]string) map[string]string {
	r := make(map[string]string, len(dabord)+len(ensuite))
	for id, nom := range ensuite {
		r[id] = nom
	}
	for id, nom := range dabord {
		r[id] = nom
	}
	return r
}

// nettoyerIds: no duplicates, no empty or oversized ids, bounded.
func nettoyerIds(l []string) []string {
	r := make([]string, 0, len(l))
	vus := map[string]bool{}
	for _, id := range l {
		if id == "" || len(id) > tailleIdMax || !utf8.ValidString(id) || vus[id] {
			continue
		}
		vus[id] = true
		r = append(r, id)
		if len(r) >= marquesParListe {
			break
		}
	}
	return r
}

func egales(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// unir: `d'abord` in its order, then the ids of `ensuite` not already in it.
func unir(dabord, ensuite []string) []string {
	r := append([]string{}, dabord...)
	vus := map[string]bool{}
	for _, id := range dabord {
		vus[id] = true
	}
	for _, id := range ensuite {
		if !vus[id] {
			vus[id] = true
			r = append(r, id)
		}
	}
	return nettoyerIds(r)
}

// lireMarquesFichier reads a marks file; error if it is unreadable.
func lireMarquesFichier(chemin string) (Marques, error) {
	// Settings that default to true: a file from before them lacks them.
	m := Marques{PresenceEnLigne: true, NotesContacts: true}
	data, err := os.ReadFile(chemin)
	if err != nil {
		return m, err
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, err
	}
	if m.Version < 0 {
		return m, errors.New("version négative")
	}
	m.normaliser()
	return m, nil
}

// chargerMarques: marques.json, else its .bak copy. An unreadable file is
// never overwritten: it is set aside (marques.json.illisible-<date>).
func chargerMarques() Marques {
	chemin := marquesPath()
	m, err := lireMarquesFichier(chemin)
	if err == nil {
		return m
	}
	if !errors.Is(err, os.ErrNotExist) {
		cote := fmt.Sprintf("%s.illisible-%s", chemin, time.Now().Format("20060102-150405"))
		logf("marques.json illisible (%v) : mis de côté sous %s", err, filepath.Base(cote))
		_ = os.Rename(chemin, cote)
	}
	if b, errB := lireMarquesFichier(chemin + ".bak"); errB == nil {
		if !errors.Is(err, os.ErrNotExist) {
			logf("marques reprises de marques.json.bak (version %d)", b.Version)
		}
		return b
	}
	m = Marques{PresenceEnLigne: true, NotesContacts: true}
	m.normaliser()
	return m
}

// garderMarques writes marques.json atomically (synced temporary file,
// then rename), after copying the old one, if readable,
// to marques.json.bak.
func garderMarques(m Marques) error {
	chemin := marquesPath()
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if _, err := lireMarquesFichier(chemin); err == nil {
		if ancien, err := os.ReadFile(chemin); err == nil {
			_ = ecrireAtomique(chemin+".bak", ancien)
		}
	}
	return ecrireAtomique(chemin, append(data, '\n'))
}

// ecrireAtomique: 0600, temporary file synced to disk, then
// rename (never a half-written file, even after a power cut).
func ecrireAtomique(chemin string, data []byte) error {
	tmp := chemin + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if errF := f.Close(); err == nil {
		err = errF
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Chmod(tmp, 0o600)
	if err := os.Rename(tmp, chemin); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(chemin)); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// trameMarques: {"marques":{…}}, with the request id and the refusal for
// the one client that sent it.
func trameMarques(m Marques, id json.RawMessage, refus string) []byte {
	corps := map[string]any{
		"head": m.Head, "favoris": m.Favoris, "epingles": m.Epingles, "archives": m.Archives,
		"privees": m.Privees, "moods": m.Moods, "emojis": m.Emojis, "groupes_auto": m.GroupesAuto, "garder_archives": m.GarderArchives,
		"cacher_apres_jours": m.CacherApresJours, "presence_en_ligne": m.PresenceEnLigne,
		"sons_conversation": jeuSons(m.SonsConversation), "notes_contacts": m.NotesContacts,
		"notes_musique": m.NotesMusique, "notes_musique_format": formatMusique(m.NotesMusiqueFormat), "notes_services": nettoyerServicesNotes(m.NotesServices),
		"ordre_services": nettoyerOrdreServices(m.OrdreServices), "personnes": nettoyerPersonnes(m.Personnes), "personnes_refus": nettoyerRefus(m.PersonnesRefus),
		"contacts_perso": nettoyerContactsPerso(m.ContactsPerso), "stories": m.Stories,
		"stories_ouvertes": nettoyerStoriesOuvertes(m.StoriesOuvertes), "sourdine": nettoyerSourdine(m.Sourdine),
		"spam":     nettoyerSpam(m.Spam),
		"poubelle": nettoyerPoubelle(m.Poubelle),
		"version":  m.Version,
	}
	if len(id) > 0 {
		corps["id"] = id
	}
	if refus != "" {
		corps["refus"] = refus
	}
	t, _ := json.Marshal(map[string]any{"marques": corps})
	return t
}

// recevoirMarques handles a {"marques":{…}} frame from a client.
//
//   - version equal to the server's: the lists are taken as they
//     are (an empty list is empty on purpose);
//   - different version (lagging client): if it would empty a list
//     the server has, refusal, and the client receives the server's marks;
//     otherwise the client's lists, in its order, plus the server's ids
//     it lacks (nobody loses anything).
//
// An accepted change is saved, then broadcast to all with version+1.
func (s *Serveur) recevoirMarques(c *Client, brute json.RawMessage) {
	var d struct {
		Head     *[]string          `json:"head"`
		Favoris  *[]string          `json:"favoris"`
		Epingles *[]string          `json:"epingles"`
		Archives *[]string          `json:"archives"`
		Privees  *[]string          `json:"privees"`
		Moods    *map[string]string `json:"moods"`
		Emojis   *map[string]string `json:"emojis"`
		Groupes  json.RawMessage    `json:"groupes_auto"`
		Garder   *bool              `json:"garder_archives"`
		Cacher   *int               `json:"cacher_apres_jours"`
		Presence *bool              `json:"presence_en_ligne"`
		Sons     json.RawMessage    `json:"sons_conversation"`
		NotesC   *bool              `json:"notes_contacts"`
		NotesM   *string            `json:"notes_musique"`
		NotesF   *string            `json:"notes_musique_format"`
		NotesS   *[]string          `json:"notes_services"`
		Ordre    json.RawMessage    `json:"ordre_services"`
		Pers     json.RawMessage    `json:"personnes"`
		PersR    json.RawMessage    `json:"personnes_refus"`
		Perso    json.RawMessage    `json:"contacts_perso"`
		Stories  *bool              `json:"stories"`
		StoriesO json.RawMessage    `json:"stories_ouvertes"`
		Sourdine json.RawMessage    `json:"sourdine"`
		Spam     json.RawMessage    `json:"spam"`
		Poubelle json.RawMessage    `json:"poubelle"`
		Version  int64              `json:"version"`
		ID       json.RawMessage    `json:"id"`
	}
	if json.Unmarshal(brute, &d) != nil {
		return
	}
	if len(d.ID) > 64 {
		d.ID = nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.marques
	// A copy: each field the frame carries is replaced below,
	// never modified in place.
	nouv := cur
	// A list absent from the frame does not change (an old client, which does
	// not know `archives` or `privees`, therefore never empties them).
	for i, l := range []*[]string{d.Head, d.Favoris, d.Epingles, d.Archives, d.Privees} {
		if l != nil {
			*nouv.listes()[i] = nettoyerIds(*l)
		}
	}
	// Same for `moods` (a client from before moods does not erase them).
	if d.Moods != nil {
		nouv.Moods = nettoyerMoods(*d.Moods)
	}
	// And for `emojis` (a client from before quick emojis does not erase them).
	if d.Emojis != nil {
		nouv.Emojis = nettoyerEmojis(*d.Emojis)
	}
	// And for `groupes_auto`: absent, null or malformed, nothing changes (a
	// client from before automatic grouping does not erase it).
	if g, ok := lireGroupesAuto(d.Groupes); ok {
		nouv.GroupesAuto = g
	}
	// And for `garder_archives`: absent, the setting does not change (a client
	// from before this setting never resets it to false). Present, it is taken as
	// is, even from a lagging client (a simple yes/no: nothing to merge).
	if d.Garder != nil {
		nouv.GarderArchives = *d.Garder
	}
	// Same for `cacher_apres_jours` (a number of days, bounded).
	if d.Cacher != nil {
		nouv.CacherApresJours = bornerJours(*d.Cacher)
	}
	// And for `presence_en_ligne`: absent, nothing changes (a client from before
	// this setting never disables it).
	if d.Presence != nil {
		nouv.PresenceEnLigne = *d.Presence
	}
	// And for `sons_conversation`: absent (or null), nothing changes; a
	// boolean (early clients): true "bulle", false "aucun".
	if j, ok := lireJeuSons(d.Sons); ok {
		nouv.SonsConversation = j
	}
	// The « Quoi de neuf ? » (What's new?) settings: absent, nothing changes;
	// present, taken as is (settings: nothing to merge).
	if d.NotesC != nil {
		nouv.NotesContacts = *d.NotesC
	}
	if d.NotesM != nil {
		nouv.NotesMusique = *d.NotesM
	}
	if d.NotesF != nil {
		nouv.NotesMusiqueFormat = *d.NotesF
	}
	if d.NotesS != nil {
		nouv.NotesServices = *d.NotesS
	}
	// The service order: absent, null or malformed, nothing changes (a
	// client from before this setting does not erase it); present, it is the full
	// order, no merge (a setting). Empty from a lagging client: ignored
	// (it has probably never received the server's).
	if l, ok := lireOrdreServices(d.Ordre); ok && (len(l) > 0 || d.Version == cur.Version) {
		nouv.OrdreServices = l
	}
	// People and their refusals: absent (or null), nothing changes (a
	// client from before the person card does not erase them); present,
	// it is the full list.
	if l, ok := lirePersonnes(d.Pers); ok {
		nouv.Personnes = l
	}
	if l, ok := lireRefus(d.PersR); ok {
		nouv.PersonnesRefus = l
	}
	// And custom contacts: absent (or null), nothing changes; present,
	// it is the full object (a missing key: « Rétablir », restore).
	if m, ok := lireContactsPerso(d.Perso); ok {
		nouv.ContactsPerso = m
	}
	// Stories: absent, nothing changes. Opened stories are always merged
	// (the most recent time wins): nothing is ever removed by
	// a client, only by the purge.
	if d.Stories != nil {
		nouv.Stories = *d.Stories
	}
	if m, ok := lireStoriesOuvertes(d.StoriesO); ok {
		nouv.StoriesOuvertes = unirStoriesOuvertes(m, cur.StoriesOuvertes)
	}
	// Mute: absent, null or malformed, nothing changes (a client
	// from before mute does not erase it); present, it is the full object
	// (a missing key: « Réactiver les notifications », unmute).
	sourdineRecue := false
	if m, ok := lireSourdine(d.Sourdine); ok {
		nouv.Sourdine = m
		sourdineRecue = true
	}
	// Spam: same rule (absent, nothing changes; present, the full object,
	// a missing key: « Ce n'est pas du spam », not spam).
	spamRecu := false
	if m, ok := lireSpam(d.Spam); ok {
		nouv.Spam = m
		spamRecu = true
	}
	// Trash: same rule (absent, nothing changes; present, the full object,
	// a missing key: put back in the inbox).
	poubelleRecue := false
	if m, ok := lirePoubelle(d.Poubelle); ok {
		nouv.Poubelle = m
		poubelleRecue = true
	}
	repondre := func(m Marques, refus string) {
		select {
		case c.evs <- trameMarques(m, d.ID, refus):
		default:
		}
	}
	if d.Version != cur.Version {
		for i, l := range nouv.listes() {
			if len(*l) == 0 && len(*cur.listes()[i]) > 0 {
				logf("marques de %q refusées : listes vides, version %d < %d", c.nom, d.Version, cur.Version)
				repondre(cur, "version périmée : une liste du serveur serait vidée")
				return
			}
		}
		if len(nouv.Moods) == 0 && len(cur.Moods) > 0 {
			logf("marques de %q refusées : moods vides, version %d < %d", c.nom, d.Version, cur.Version)
			repondre(cur, "version périmée : les moods du serveur seraient vidés")
			return
		}
		if len(nouv.Emojis) == 0 && len(cur.Emojis) > 0 {
			logf("marques de %q refusées : emojis vides, version %d < %d", c.nom, d.Version, cur.Version)
			repondre(cur, "version périmée : les emojis rapides du serveur seraient vidés")
			return
		}
		if len(nouv.GroupesAuto) == 0 && len(cur.GroupesAuto) > 0 {
			logf("marques de %q refusées : groupes_auto vides, version %d < %d", c.nom, d.Version, cur.Version)
			repondre(cur, "version périmée : les corrections du regroupement automatique du serveur seraient vidées")
			return
		}
		if len(nouv.Personnes) == 0 && len(cur.Personnes) > 0 {
			logf("marques de %q refusées : personnes vides, version %d < %d", c.nom, d.Version, cur.Version)
			repondre(cur, "version périmée : les personnes du serveur seraient vidées")
			return
		}
		if len(nouv.PersonnesRefus) == 0 && len(cur.PersonnesRefus) > 0 {
			logf("marques de %q refusées : refus vides, version %d < %d", c.nom, d.Version, cur.Version)
			repondre(cur, "version périmée : les refus de personnes du serveur seraient vidés")
			return
		}
		if len(nouv.ContactsPerso) == 0 && len(cur.ContactsPerso) > 0 {
			logf("marques de %q refusées : contacts perso vides, version %d < %d", c.nom, d.Version, cur.Version)
			repondre(cur, "version périmée : les contacts perso du serveur seraient vidés")
			return
		}
		for i, l := range nouv.listes() {
			*l = unir(*l, *cur.listes()[i])
		}
		nouv.ContactsPerso = unirContactsPerso(nouv.ContactsPerso, cur.ContactsPerso)
		nouv.Personnes = unirPersonnes(nouv.Personnes, cur.Personnes)
		nouv.PersonnesRefus = unirRefus(nouv.PersonnesRefus, cur.PersonnesRefus)
		nouv.Moods = unirMoods(nouv.Moods, cur.Moods)
		nouv.Emojis = unirEmojis(nouv.Emojis, cur.Emojis)
		nouv.GroupesAuto = unirGroupesAuto(nouv.GroupesAuto, cur.GroupesAuto)
		// A lagging client's mute is merged without refusal (its own entries
		// win): an expired mute may have vanished on both sides.
		if sourdineRecue {
			nouv.Sourdine = unirSourdine(nouv.Sourdine, cur.Sourdine)
		}
		if spamRecu {
			nouv.Spam = unirSpam(nouv.Spam, cur.Spam)
		}
		if poubelleRecue {
			nouv.Poubelle = unirPoubelle(nouv.Poubelle, cur.Poubelle)
		}
	}
	nouv.normaliser()
	if nouv.memesListes(&cur) {
		// Nothing changes: the client only receives the current state.
		repondre(cur, "")
		return
	}
	nouv.Version = cur.Version + 1
	if err := garderMarques(nouv); err != nil {
		logf("marques : écriture impossible : %v", err)
		repondre(cur, "le serveur n'a pas pu enregistrer les marques")
		return
	}
	s.marques = nouv
	logf("marques version %d (de %q) : head %d, favoris %d, épinglées %d, archives %d, privées %d, moods %d, emojis %d, groupes_auto %d, garder_archives %v, cacher_apres_jours %d, presence_en_ligne %v, sons_conversation %s, notes_contacts %v, notes_services %v, ordre_services %v, personnes %d, refus %d, contacts perso %d, stories %v (ouvertes %d), sourdine %d, spam %d",
		nouv.Version, c.nom, len(nouv.Head), len(nouv.Favoris), len(nouv.Epingles), len(nouv.Archives), len(nouv.Privees), len(nouv.Moods), len(nouv.Emojis), len(nouv.GroupesAuto), nouv.GarderArchives, nouv.CacherApresJours, nouv.PresenceEnLigne, nouv.SonsConversation, nouv.NotesContacts, nouv.NotesServices, nouv.OrdreServices, len(nouv.Personnes), len(nouv.PersonnesRefus), len(nouv.ContactsPerso), nouv.Stories, len(nouv.StoriesOuvertes), len(nouv.Sourdine), len(nouv.Spam))
	if nouv.PresenceEnLigne != cur.PresenceEnLigne {
		s.presenceChangee(nouv.PresenceEnLigne)
	}
	if nouv.NotesContacts != cur.NotesContacts {
		s.notesContactsChange(nouv.NotesContacts)
	}
	if nouv.Stories != cur.Stories {
		s.storiesChange(nouv.Stories)
	}
	if !egalesContactsPerso(nouv.ContactsPerso, cur.ContactsPerso) {
		perso := nouv.ContactsPerso
		go menagePhotosContacts(perso)
	}
	tous := trameMarques(nouv, nil, "")
	for autre := range s.clients {
		if autre == c {
			continue
		}
		select {
		case autre.evs <- tous:
		default:
			logf("client %q trop lent, débranché", autre.nom)
			autre.fermer()
		}
	}
	repondre(nouv, "")
}

// The id prefix of a service, as clients see them.
var prefixeService = map[string]string{
	"sms":    "sms:",
	"google": "", "messenger": "m:", "instagram": "i:", "whatsapp": "w:", "signal": "s:", "x": "x:", "telegram": "t:", "bluesky": "b:", "discord": "d:", "reddit": "r:", "tiktok": "o:", "linkedin": "l:", "imessage": "a:", "threads": "h:",
	"slack": "k:", "groupme": "g:", "irc": "c:", "matrix": "e:", "mastodon": "f:", "xmpp": "j:", "zulip": "z:", "snapchat": "p:",
	"claude": "y:",
}

// desarchiverSiRecu: a `message` event from a bridge. A received message (not
// sent by me) newer than the archiving of a conversation in
// `archives` removes it from there: new marks, saved then broadcast to all,
// before the event itself. Idempotent: a conversation no longer
// in `archives` changes nothing. With `garder_archives`, nothing leaves the
// archives (clients' unread counts and notifications go their own
// way). Call under s.mu.
func (s *Serveur) desarchiverSiRecu(svc string, ligne []byte) {
	if len(s.marques.Archives) == 0 || s.marques.GarderArchives {
		return
	}
	var ev struct {
		Item struct {
			Conv   string `json:"conv"`
			FromMe bool   `json:"from_me"`
			Time   int64  `json:"time"`
		} `json:"item"`
	}
	if json.Unmarshal(ligne, &ev) != nil || ev.Item.Conv == "" || ev.Item.FromMe {
		return
	}
	prefixe, ok := prefixeService[svc]
	if !ok {
		return
	}
	id := prefixe + ev.Item.Conv
	depuis, archivee := s.marques.ArchivesDepuis[id]
	if !archivee || ev.Item.Time <= depuis {
		return
	}
	cur := s.marques
	// Everything but `archives`, rebuilt below.
	nouv := cur
	nouv.Archives = nil
	for _, a := range cur.Archives {
		if a != id {
			nouv.Archives = append(nouv.Archives, a)
		}
	}
	nouv.normaliser()
	nouv.Version = cur.Version + 1
	if err := garderMarques(nouv); err != nil {
		logf("marques : écriture impossible : %v", err)
		return
	}
	s.marques = nouv
	logf("marques version %d : une conversation %s sort des archives (message reçu)", nouv.Version, svc)
	s.diffuserVerrouille(trameMarques(nouv, nil, ""))
}

// jeuSons: a known sound set, else "bulle" (the default).
func jeuSons(j string) string {
	switch j {
	case "bulle", "bois", "verre", "aucun":
		return j
	}
	return "bulle"
}

// lireJeuSons: the value of `sons_conversation` in a frame. False if it
// is absent or null (nothing changes); a boolean (early clients):
// true "bulle", false "aucun"; an unknown string: "bulle".
func lireJeuSons(brute json.RawMessage) (string, bool) {
	if len(brute) == 0 || string(brute) == "null" {
		return "", false
	}
	var b bool
	if json.Unmarshal(brute, &b) == nil {
		if b {
			return "bulle", true
		}
		return "aucun", true
	}
	var j string
	if json.Unmarshal(brute, &j) == nil {
		return jeuSons(j), true
	}
	return "", false
}

const (
	tailleAppareilMax = 128 // max bytes for notes_musique
	servicesNotesMax  = 32  // max names in notes_services
	tailleServiceMax  = 32  // max bytes per service name
)

// bornerAppareil: the device name for notes_musique, valid and bounded.
func bornerAppareil(a string) string {
	if !utf8.ValidString(a) {
		return ""
	}
	for len(a) > tailleAppareilMax {
		_, n := utf8.DecodeLastRuneInString(a)
		a = a[:len(a)-n]
	}
	return a
}

// nettoyerServicesNotes: ["tout"] (the default), or a clean list of service
// names. Empty, or containing « tout » (all): ["tout"].
func nettoyerServicesNotes(l []string) []string {
	r := make([]string, 0, len(l))
	vus := map[string]bool{}
	for _, svc := range l {
		if svc == "tout" {
			return []string{"tout"}
		}
		if svc == "" || len(svc) > tailleServiceMax || !utf8.ValidString(svc) || vus[svc] {
			continue
		}
		vus[svc] = true
		r = append(r, svc)
		if len(r) >= servicesNotesMax {
			break
		}
	}
	if len(r) == 0 {
		return []string{"tout"}
	}
	return r
}

// formatMusique: a known music note format, else "artiste".
func formatMusique(f string) string {
	switch f {
	case "artiste", "genre", "titre":
		return f
	}
	return "artiste"
}

// nettoyerOrdreServices: the service order, with no duplicate or empty,
// invalid or oversized name (32 names of at most 32 bytes); never nil.
func nettoyerOrdreServices(l []string) []string {
	r := make([]string, 0, len(l))
	vus := map[string]bool{}
	for _, svc := range l {
		if svc == "" || len(svc) > tailleServiceMax || !utf8.ValidString(svc) || vus[svc] {
			continue
		}
		vus[svc] = true
		r = append(r, svc)
		if len(r) >= servicesNotesMax {
			break
		}
	}
	return r
}

// lireOrdreServices: the value of `ordre_services` in a frame, cleaned.
// False if it is absent, null or not a list of strings (nothing
// changes, the rest of the frame counts).
func lireOrdreServices(brute json.RawMessage) ([]string, bool) {
	if len(brute) == 0 || string(brute) == "null" {
		return nil, false
	}
	var l []string
	if json.Unmarshal(brute, &l) != nil {
		return nil, false
	}
	return nettoyerOrdreServices(l), true
}

// lireGroupesAuto: the value of `groupes_auto` in a frame, cleaned. False
// if it is absent, null or not an object of strings (nothing
// changes, the rest of the frame counts).
func lireGroupesAuto(brute json.RawMessage) (map[string]string, bool) {
	if len(brute) == 0 || string(brute) == "null" {
		return nil, false
	}
	var m map[string]string
	if json.Unmarshal(brute, &m) != nil {
		return nil, false
	}
	return nettoyerGroupesAuto(m), true
}
