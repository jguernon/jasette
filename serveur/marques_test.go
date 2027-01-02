package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// A test server, its data in a test temporary directory, and
// a client whose frames we read.
func serveurEssai(t *testing.T) (*Serveur, *Client) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	s := &Serveur{clients: map[*Client]struct{}{}}
	s.marques = chargerMarques()
	c := &Client{srv: s, nom: "essai", evs: make(chan []byte, 16)}
	s.clients[c] = struct{}{}
	return s, c
}

type trameEssai struct {
	Marques struct {
		Privees     []string          `json:"privees"`
		Moods       map[string]string `json:"moods"`
		Emojis      map[string]string `json:"emojis"`
		GroupesAuto map[string]string `json:"groupes_auto"`
		Archives    []string          `json:"archives"`
		Garder      *bool             `json:"garder_archives"`
		Cacher      *int              `json:"cacher_apres_jours"`
		Version     int64             `json:"version"`
		Refus       string            `json:"refus"`
	} `json:"marques"`
}

func lireTrame(t *testing.T, c *Client) trameEssai {
	t.Helper()
	var tr trameEssai
	select {
	case b := <-c.evs:
		if err := json.Unmarshal(b, &tr); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("aucune trame")
	}
	return tr
}

func TestMoods(t *testing.T) {
	s, c := serveurEssai(t)

	// A mood set: saved, broadcast, always an object.
	s.recevoirMarques(c, json.RawMessage(`{"privees":["w:1"],"moods":{"m:9":"amour","":"x","w:1":""},"version":0}`))
	tr := lireTrame(t, c)
	if tr.Marques.Version != 1 || len(tr.Marques.Moods) != 1 || tr.Marques.Moods["m:9"] != "amour" {
		t.Fatalf("après pose : %+v", tr.Marques)
	}

	// An old client (without `moods`) does not erase them.
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"privees":["w:1"],"version":1}`))
	tr = lireTrame(t, c)
	if tr.Marques.Version != 2 || tr.Marques.Moods["m:9"] != "amour" {
		t.Fatalf("ancien client : %+v", tr.Marques)
	}

	// An up-to-date client changes one mood and removes another (object without the key).
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"privees":["w:1"],"moods":{"m:9":"ocean","s:+1":"soleil"},"version":2}`))
	tr = lireTrame(t, c)
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"privees":["w:1"],"moods":{"s:+1":"soleil"},"version":3}`))
	tr = lireTrame(t, c)
	if tr.Marques.Version != 4 || len(tr.Marques.Moods) != 1 || tr.Marques.Moods["s:+1"] != "soleil" {
		t.Fatalf("retrait : %+v", tr.Marques)
	}

	// Lagging client: its moods win for its ids, the server's remain.
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"privees":["w:1"],"moods":{"s:+1":"menthe","i:5":"aurore"},"version":1}`))
	tr = lireTrame(t, c)
	if tr.Marques.Version != 5 || tr.Marques.Moods["s:+1"] != "menthe" || tr.Marques.Moods["i:5"] != "aurore" {
		t.Fatalf("union : %+v", tr.Marques)
	}

	// Lagging client that would empty the moods: refused.
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"privees":["w:1"],"moods":{},"version":2}`))
	tr = lireTrame(t, c)
	if tr.Marques.Refus == "" || len(tr.Marques.Moods) != 2 {
		t.Fatalf("garde-fou : %+v", tr.Marques)
	}

	// Saved on disk, read back on restart.
	m := chargerMarques()
	if m.Version != 5 || m.Moods["i:5"] != "aurore" || len(m.Privees) != 1 {
		t.Fatalf("relu : %+v", m)
	}

	// A received message that unarchives keeps the moods.
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"archives":["m:7"],"privees":["w:1"],"moods":{"s:+1":"menthe","i:5":"aurore"},"version":5}`))
	lireTrame(t, c)
	s.desarchiverSiRecu("messenger", []byte(`{"item":{"conv":"7","time":99999999999999}}`))
	if len(s.marques.Archives) != 0 || len(s.marques.Moods) != 2 {
		t.Fatalf("désarchivage : %+v", s.marques)
	}
}

// A file from before moods is readable (empty moods, never nil).
func TestMoodsAncienFichier(t *testing.T) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	if err := ecrireAtomique(marquesPath(), []byte(`{"head":["a"],"favoris":[],"epingles":[],"archives":[],"privees":[],"version":3}`)); err != nil {
		t.Fatal(err)
	}
	m := chargerMarques()
	if m.Version != 3 || m.Moods == nil || len(m.Moods) != 0 {
		t.Fatalf("%+v", m)
	}
	b, _ := json.Marshal(trameMarques(m, nil, ""))
	if len(b) == 0 {
		t.Fatal("trame vide")
	}
}

// The quick emoji: set, kept by an old client, bounded to 32 bytes,
// removed, protected from a lagging client, read back from disk.
func TestReactionDouble(t *testing.T) {
	s, c := serveurEssai(t)
	s.recevoirMarques(c, json.RawMessage(`{"emojis":{"m:9":"👍","@double:m:9":"🔥"},"version":0}`))
	tr := lireTrame(t, c)
	if tr.Marques.Emojis["m:9"] != "👍" || tr.Marques.Emojis["@double:m:9"] != "🔥" {
		t.Fatalf("envoi et réaction indépendants : %+v", tr.Marques.Emojis)
	}
	s.recevoirMarques(c, json.RawMessage(`{"emojis":{"m:9":"👍"},"version":1}`))
	tr = lireTrame(t, c)
	if len(tr.Marques.Emojis) != 1 || tr.Marques.Emojis["m:9"] != "👍" {
		t.Fatalf("réaction désactivée : %+v", tr.Marques.Emojis)
	}
}

func TestEmojis(t *testing.T) {
	s, c := serveurEssai(t)

	long := `"w:2":"` + strings.Repeat("😀", 9) + `"` // 36 bytes: refused
	s.recevoirMarques(c, json.RawMessage(`{"emojis":{"m:9":"👍","":"x","s:1":"",`+long+`},"version":0}`))
	tr := lireTrame(t, c)
	if tr.Marques.Version != 1 || len(tr.Marques.Emojis) != 1 || tr.Marques.Emojis["m:9"] != "👍" {
		t.Fatalf("après pose : %+v", tr.Marques)
	}
	if tr.Marques.Moods == nil {
		t.Fatalf("moods nul : %+v", tr.Marques)
	}

	// An old client (without `emojis`) does not erase them.
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"moods":{"m:9":"amour"},"version":1}`))
	tr = lireTrame(t, c)
	if tr.Marques.Version != 2 || tr.Marques.Emojis["m:9"] != "👍" || tr.Marques.Moods["m:9"] != "amour" {
		t.Fatalf("ancien client : %+v", tr.Marques)
	}

	// A composite emoji (family, 25 bytes) passes; the other is removed.
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"emojis":{"i:5":"👨‍👩‍👧"},"version":2}`))
	tr = lireTrame(t, c)
	if tr.Marques.Version != 3 || len(tr.Marques.Emojis) != 1 || tr.Marques.Emojis["i:5"] != "👨‍👩‍👧" {
		t.Fatalf("retrait : %+v", tr.Marques)
	}

	// Lagging client: merge, its emojis win for its ids.
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"emojis":{"i:5":"🔥","x:1":"🎉"},"version":1}`))
	tr = lireTrame(t, c)
	if tr.Marques.Version != 4 || tr.Marques.Emojis["i:5"] != "🔥" || tr.Marques.Emojis["x:1"] != "🎉" {
		t.Fatalf("union : %+v", tr.Marques)
	}

	// Lagging client that would empty them: refused.
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"emojis":{},"version":2}`))
	tr = lireTrame(t, c)
	if tr.Marques.Refus == "" || len(tr.Marques.Emojis) != 2 {
		t.Fatalf("garde-fou : %+v", tr.Marques)
	}

	// Saved on disk; a file from before emojis is readable too.
	if m := chargerMarques(); m.Version != 4 || m.Emojis["x:1"] != "🎉" {
		t.Fatalf("relu : %+v", m)
	}
	t.Setenv("JASETTE_DATA", t.TempDir())
	if err := ecrireAtomique(marquesPath(), []byte(`{"head":["a"],"moods":{},"version":3}`)); err != nil {
		t.Fatal(err)
	}
	if m := chargerMarques(); m.Emojis == nil || len(m.Emojis) != 0 {
		t.Fatalf("ancien fichier : %+v", m)
	}
}

// garder_archives: false by default (and for an old file); true, a
// received message no longer unarchives; an old client (without the field)
// does not reset it to false; saved on disk.
func TestGarderArchives(t *testing.T) {
	s, c := serveurEssai(t)
	recu := []byte(`{"item":{"conv":"7","time":99999999999999}}`)

	s.recevoirMarques(c, json.RawMessage(`{"archives":["m:7","s:1"],"version":0}`))
	tr := lireTrame(t, c)
	if tr.Marques.Garder == nil || *tr.Marques.Garder {
		t.Fatalf("défaut : %+v", tr.Marques)
	}

	// Enabled: the conversation stays in the archives, no new version.
	s.recevoirMarques(c, json.RawMessage(`{"archives":["m:7","s:1"],"garder_archives":true,"version":1}`))
	tr = lireTrame(t, c)
	if tr.Marques.Version != 2 || tr.Marques.Garder == nil || !*tr.Marques.Garder {
		t.Fatalf("activé : %+v", tr.Marques)
	}
	s.desarchiverSiRecu("messenger", recu)
	if len(s.marques.Archives) != 2 || s.marques.Version != 2 {
		t.Fatalf("gardée : %+v", s.marques)
	}

	// An old client (without the field) does not disable it.
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"archives":["m:7","s:1"],"version":2}`))
	tr = lireTrame(t, c)
	if tr.Marques.Version != 3 || !*tr.Marques.Garder {
		t.Fatalf("ancien client : %+v", tr.Marques)
	}

	// Read back from disk.
	if m := chargerMarques(); !m.GarderArchives || m.Version != 3 {
		t.Fatalf("relu : %+v", m)
	}

	// Disabled: the previous rule is back.
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"archives":["m:7","s:1"],"garder_archives":false,"version":3}`))
	tr = lireTrame(t, c)
	if tr.Marques.Version != 4 || *tr.Marques.Garder {
		t.Fatalf("désactivé : %+v", tr.Marques)
	}
	s.desarchiverSiRecu("messenger", recu)
	if len(s.marques.Archives) != 1 || s.marques.Archives[0] != "s:1" || s.marques.GarderArchives {
		t.Fatalf("désarchivage : %+v", s.marques)
	}

	// A file from before this setting: false.
	t.Setenv("JASETTE_DATA", t.TempDir())
	if err := ecrireAtomique(marquesPath(), []byte(`{"head":["a"],"archives":["m:7"],"version":3}`)); err != nil {
		t.Fatal(err)
	}
	if m := chargerMarques(); m.GarderArchives {
		t.Fatalf("ancien fichier : %+v", m)
	}
}

// cacher_apres_jours: 0 by default (and for an old file); shared;
// an old client (without the field) does not reset it to 0; bounded; saved on
// disk. The server filters nothing itself.
func TestCacherApresJours(t *testing.T) {
	s, c := serveurEssai(t)

	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"version":0}`))
	tr := lireTrame(t, c)
	if tr.Marques.Cacher == nil || *tr.Marques.Cacher != 0 {
		t.Fatalf("défaut : %+v", tr.Marques)
	}

	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"cacher_apres_jours":30,"version":1}`))
	tr = lireTrame(t, c)
	if tr.Marques.Version != 2 || tr.Marques.Cacher == nil || *tr.Marques.Cacher != 30 {
		t.Fatalf("30 jours : %+v", tr.Marques)
	}

	// An old client (without the field) does not reset it to 0.
	s.recevoirMarques(c, json.RawMessage(`{"head":["a","b"],"version":2}`))
	tr = lireTrame(t, c)
	if tr.Marques.Version != 3 || *tr.Marques.Cacher != 30 {
		t.Fatalf("ancien client : %+v", tr.Marques)
	}

	// Read back from disk.
	if m := chargerMarques(); m.CacherApresJours != 30 || m.Version != 3 {
		t.Fatalf("relu : %+v", m)
	}

	// Only the setting changes: that is a change (new version).
	s.recevoirMarques(c, json.RawMessage(`{"head":["a","b"],"cacher_apres_jours":365,"version":3}`))
	tr = lireTrame(t, c)
	if tr.Marques.Version != 4 || *tr.Marques.Cacher != 365 {
		t.Fatalf("1 an : %+v", tr.Marques)
	}

	// An absurd value: 0 (show everything).
	s.recevoirMarques(c, json.RawMessage(`{"head":["a","b"],"cacher_apres_jours":-5,"version":4}`))
	tr = lireTrame(t, c)
	if tr.Marques.Version != 5 || *tr.Marques.Cacher != 0 {
		t.Fatalf("négatif : %+v", tr.Marques)
	}

	// A file from before this setting: 0.
	t.Setenv("JASETTE_DATA", t.TempDir())
	if err := ecrireAtomique(marquesPath(), []byte(`{"head":["a"],"garder_archives":true,"version":3}`)); err != nil {
		t.Fatal(err)
	}
	if m := chargerMarques(); m.CacherApresJours != 0 || !m.GarderArchives {
		t.Fatalf("ancien fichier : %+v", m)
	}
}

// groupes_inbox (an abandoned mark): ignored without error, from a client
// as from an old marques.json.
func TestGroupesInboxIgnoree(t *testing.T) {
	s, c := serveurEssai(t)
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"groupes_inbox":["d:g5:11"],"version":0}`))
	tr := lireTrame(t, c)
	if tr.Marques.Version != 1 || len(s.marques.Head) != 1 {
		t.Fatalf("marques : %+v", s.marques)
	}
	if err := ecrireAtomique(marquesPath(), []byte(`{"head":["a"],"groupes_inbox":["d:g5:11"],"version":3}`)); err != nil {
		t.Fatal(err)
	}
	if m := chargerMarques(); m.Version != 3 || len(m.Head) != 1 {
		t.Fatalf("ancien fichier : %+v", m)
	}
}

// groupes_auto: set (unknown values dropped), kept by an old
// client, merged from a lagging client, protected from a client that would empty it,
// read back from disk; an older file is readable (empty, never nil).
func TestGroupesAuto(t *testing.T) {
	s, c := serveurEssai(t)

	s.recevoirMarques(c, json.RawMessage(`{"groupes_auto":{"12345":"codes","s:1":"pub","":"avis","x:2":"","w:5":"rdv","b:6":"argent"},"version":0}`))
	tr := lireTrame(t, c)
	if tr.Marques.Version != 1 || len(tr.Marques.GroupesAuto) != 3 || tr.Marques.GroupesAuto["12345"] != "codes" ||
		tr.Marques.GroupesAuto["w:5"] != "rdv" || tr.Marques.GroupesAuto["b:6"] != "argent" {
		t.Fatalf("après pose : %+v", tr.Marques)
	}

	// An old client (without `groupes_auto`) does not erase them.
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"version":1}`))
	tr = lireTrame(t, c)
	if tr.Marques.Version != 2 || tr.Marques.GroupesAuto["12345"] != "codes" {
		t.Fatalf("ancien client : %+v", tr.Marques)
	}

	// A correction changes: « Ce n'est pas un code » (not a code).
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"groupes_auto":{"12345":"aucun","t:7":"promos"},"version":2}`))
	tr = lireTrame(t, c)
	if tr.Marques.Version != 3 || tr.Marques.GroupesAuto["12345"] != "aucun" || tr.Marques.GroupesAuto["t:7"] != "promos" {
		t.Fatalf("correction : %+v", tr.Marques)
	}

	// Lagging client: merge, its own win for its ids.
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"groupes_auto":{"t:7":"avis","m:4":"promos"},"version":1}`))
	tr = lireTrame(t, c)
	g := tr.Marques.GroupesAuto
	if tr.Marques.Version != 4 || g["t:7"] != "avis" || g["m:4"] != "promos" || g["12345"] != "aucun" {
		t.Fatalf("union : %+v", tr.Marques)
	}

	// Lagging client that would empty them: refused.
	s.recevoirMarques(c, json.RawMessage(`{"head":["a"],"groupes_auto":{},"version":2}`))
	tr = lireTrame(t, c)
	if tr.Marques.Refus == "" || len(tr.Marques.GroupesAuto) != 3 {
		t.Fatalf("garde-fou : %+v", tr.Marques)
	}

	if m := chargerMarques(); m.Version != 4 || m.GroupesAuto["m:4"] != "promos" {
		t.Fatalf("relu : %+v", m)
	}
	t.Setenv("JASETTE_DATA", t.TempDir())
	if err := ecrireAtomique(marquesPath(), []byte(`{"head":["a"],"version":3}`)); err != nil {
		t.Fatal(err)
	}
	if m := chargerMarques(); m.GroupesAuto == nil || len(m.GroupesAuto) != 0 {
		t.Fatalf("ancien fichier : %+v", m)
	}
}
