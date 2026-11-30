package main

import (
	"encoding/json"
	"testing"
)

type tramePoubelle struct {
	Marques struct {
		Poubelle map[string]int64  `json:"poubelle"`
		Spam     map[string]int64  `json:"spam"`
		Moods    map[string]string `json:"moods"`
		Version  int64             `json:"version"`
	} `json:"marques"`
}

func lireTramePoubelle(t *testing.T, c *Client) tramePoubelle {
	t.Helper()
	var tr tramePoubelle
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

func TestNettoyerPoubelle(t *testing.T) {
	// In the trash (positive), emptied (negative); no zero time, no empty id.
	r := nettoyerPoubelle(map[string]int64{"a": 5, "b": -7, "c": 0, "": 3})
	if len(r) != 2 || r["a"] != 5 || r["b"] != -7 {
		t.Fatalf("nettoyage : %v", r)
	}
	if nettoyerPoubelle(nil) == nil {
		t.Fatal("jamais nul")
	}
	u := unirPoubelle(map[string]int64{"a": -9}, map[string]int64{"a": 1, "z": 2})
	if len(u) != 2 || u["a"] != -9 || u["z"] != 2 {
		t.Fatalf("union : %v", u)
	}
}

// The `poubelle` mark: empty by default; present, it is the full object (a
// missing key: put back); absent, nothing changes (an old client does not
// erase it); « Vider » turns the times negative and they are kept; from a
// lagging client, merged without refusal; saved on disk.
func TestMarquesPoubelle(t *testing.T) {
	s, c := serveurEssai(t)
	s.recevoirMarques(c, json.RawMessage(`{"version":0}`))
	m := lireTramePoubelle(t, c).Marques
	if m.Poubelle == nil || len(m.Poubelle) != 0 {
		t.Fatalf("défaut : %+v", m)
	}
	s.recevoirMarques(c, json.RawMessage(`{"version":`+itoa(m.Version)+`,"poubelle":{"15145551234":1764370800000,"m:1":5,"":4,"x:0":0}}`))
	m = lireTramePoubelle(t, c).Marques
	if len(m.Poubelle) != 2 || m.Poubelle["15145551234"] != 1764370800000 || m.Poubelle["m:1"] != 5 {
		t.Fatalf("effacées : %+v", m)
	}
	s.recevoirMarques(c, json.RawMessage(`{"version":`+itoa(m.Version)+`,"moods":{"m:1":"amour"}}`))
	m = lireTramePoubelle(t, c).Marques
	if len(m.Poubelle) != 2 || m.Moods["m:1"] != "amour" {
		t.Fatalf("ancien client : %+v", m)
	}
	// « Vider »: hidden for good, still kept by the server.
	s.recevoirMarques(c, json.RawMessage(`{"version":`+itoa(m.Version)+`,"poubelle":{"15145551234":-1764370900000,"m:1":-6}}`))
	m = lireTramePoubelle(t, c).Marques
	if len(m.Poubelle) != 2 || m.Poubelle["15145551234"] != -1764370900000 || m.Poubelle["m:1"] != -6 {
		t.Fatalf("vidée : %+v", m)
	}
	// Put back: the key leaves.
	s.recevoirMarques(c, json.RawMessage(`{"version":`+itoa(m.Version)+`,"poubelle":{"m:1":-6}}`))
	m = lireTramePoubelle(t, c).Marques
	if len(m.Poubelle) != 1 || m.Poubelle["m:1"] != -6 {
		t.Fatalf("remise : %+v", m)
	}
	s.recevoirMarques(c, json.RawMessage(`{"version":0,"poubelle":{"t:9":7}}`))
	m = lireTramePoubelle(t, c).Marques
	if len(m.Poubelle) != 2 || m.Poubelle["t:9"] != 7 || m.Poubelle["m:1"] != -6 {
		t.Fatalf("union : %+v", m)
	}
	if d := chargerMarques(); len(d.Poubelle) != 2 {
		t.Fatalf("disque : %+v", d.Poubelle)
	}
}
