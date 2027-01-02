package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func cacheEssai(t *testing.T) *Cache {
	t.Helper()
	t.Setenv("JASETTE_DATA", t.TempDir())
	return lireCache("essai")
}

func verifierReponse(t *testing.T, c *Cache, nombre int, suite bool, ids ...string) {
	t.Helper()
	b := c.reponse("a", nombre)
	var r struct {
		Ev, Conv           string
		Cache, Older, More bool
		Items              []teteMsg
	}
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatalf("réponse %s : %v", b, err)
	}
	var recus []string
	for _, m := range r.Items {
		recus = append(recus, m.ID)
	}
	if r.Ev != "messages" || r.Conv != "a" || !r.Cache || r.Older || r.More != suite || r.Items == nil || !slices.Equal(recus, ids) {
		t.Fatalf("messages attendus %v, more=%v, reçu %s", ids, suite, b)
	}
}

func TestCachePages(t *testing.T) {
	c := cacheEssai(t)
	c.page([]byte(`{"conv":"a","items":[{"id":"d","time":4},{"id":"a","time":1},{"id":"b","time":2},{"id":"supprime","time":3},{}]}`))
	verifierReponse(t, c, 0, false, "a", "b", "supprime", "d")
	// A live message arrived before the page. The page overlaps at b,
	// so we keep a, remove the deleted item and retain the live message.
	c.message([]byte(`{"item":{"conv":"a","id":"e","time":5}}`))
	c.page([]byte(`{"conv":"a","items":[{"id":"b","time":2},{"id":"c","time":3},{"id":"d","time":4}]}`))
	verifierReponse(t, c, 0, false, "a", "b", "c", "d", "e")
	verifierReponse(t, c, 2, true, "d", "e")
	c.page([]byte(`{"conv":"a","older":true,"items":[{"id":"ancien","time":0}]}`))
	verifierReponse(t, c, 0, false, "a", "b", "c", "d", "e")
	// Without overlap we cannot promise a continuous history.
	c.page([]byte(`{"conv":"a","more":true,"items":[{"id":"x","time":4}]}`))
	verifierReponse(t, c, 0, true, "x", "e")
	c.page([]byte(`{"conv":"a","items":[]}`))
	verifierReponse(t, c, 0, false)
}

func TestCacheMessagesIdentiques(t *testing.T) {
	c := cacheEssai(t)
	confirmation := []byte(`{"item":{"conv":"a","id":"recu","tmp_id":"1","time":3,"text":"OK"}}`)
	c.message(confirmation)
	if c.reponse("a", 0) != nil || c.sale {
		t.Fatal("message isolé mis en cache sans page initiale")
	}
	c.page([]byte(`{"conv":"a","items":[{"id":"local1","tmp_id":"1","time":1,"text":"OK"},{"id":"local2","tmp_id":"2","time":2,"text":"OK"}]}`))
	c.message(confirmation)
	c.message(confirmation)
	verifierReponse(t, c, 0, false, "local2", "recu")
	c.message([]byte(`{"item":{"conv":"a","id":"recu","time":1,"text":"édité"}}`))
	verifierReponse(t, c, 0, false, "recu", "local2")
	c.nouvelleSession()
	c.message(confirmation)
	if c.reponse("a", 0) != nil {
		t.Fatal("copie servie avant la première page de la session")
	}
}

func TestCacheBornes(t *testing.T) {
	c := cacheEssai(t)
	for i := range cacheConvsMax {
		c.convs[strconv.Itoa(i)] = &convCache{maj: int64(i)}
	}
	c.page([]byte(`{"conv":"a","items":[]}`))
	if len(c.convs) != cacheConvsMax || c.convs["0"] != nil {
		t.Fatal("la conversation la plus ancienne aurait dû être évincée")
	}
	for i := range cacheMsgsMax + 1 {
		c.message(fmt.Appendf(nil, `{"item":{"conv":"a","id":"%d","time":%d}}`, i, i))
	}
	var ids []string
	for i := 1; i <= cacheMsgsMax; i++ {
		ids = append(ids, strconv.Itoa(i))
	}
	verifierReponse(t, c, 0, true, ids...)
}

func TestCacheListes(t *testing.T) {
	c := cacheEssai(t)
	c.liste([]byte(`{"items":[{"id":"b","time":2}]}`), true)
	c.liste([]byte(`{"items":[{"id":"a","time":3},{"id":"c","time":1}]}`), false)
	verifier := func(inbox, archive string) {
		t.Helper()
		l := c.listesRejeu()
		if len(l) != 2 || string(l[0]) != inbox || string(l[1]) != archive {
			t.Fatalf("listes rejouées : %s", l)
		}
	}
	c.majConv([]byte(`{"item":{"id":"b","time":2}}`))
	verifier(`{"items":[{"id":"a","time":3},{"id":"b","time":2},{"id":"c","time":1}]}`, `{"items":[]}`)
	c.majConv([]byte(`{"item":{"id":"c","time":4,"archived":true}}`))
	verifier(`{"items":[{"id":"a","time":3},{"id":"b","time":2}]}`, `{"items":[{"id":"c","time":4,"archived":true}]}`)
	c.page([]byte(`{"conv":"a","items":[]}`))
	c.oublier("a")
	verifier(`{"items":[{"id":"b","time":2}]}`, `{"items":[{"id":"c","time":4,"archived":true}]}`)
	if c.reponse("a", 0) != nil {
		t.Fatal("conversation supprimée encore disponible")
	}
}

func TestCachePersistance(t *testing.T) {
	c := cacheEssai(t)
	inbox := `{"items":[{"id":"a","time":3}]}`
	c.liste([]byte(inbox), false)
	c.page([]byte(`{"conv":"a","items":[{"id":"x","time":1},{"id":"y","time":2}],"more":true}`))
	c.garder()
	info, err := os.Stat(c.chemin)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("droits du cache : %v", info.Mode())
	}
	d := lireCache(c.svc)
	if l := d.listesRejeu(); len(l) != 1 || string(l[0]) != inbox || d.reponse("a", 0) != nil {
		t.Fatal("au démarrage, seules les listes peuvent être rejouées")
	}
	if e := d.convs["a"]; e == nil || !e.more || e.maj != c.convs["a"].maj {
		t.Fatal("métadonnées perdues")
	}
	d.page([]byte(`{"conv":"a","items":[{"id":"y","time":2},{"id":"z","time":3}]}`))
	verifierReponse(t, d, 0, false, "x", "y", "z")
	d.vider()
	d.garder()
	if vide := lireCache(c.svc); len(vide.listes)+len(vide.convs) != 0 {
		t.Fatal("données conservées après déconnexion")
	}
	for _, contenu := range []string{`{"version":1,`, `{"version":42,"convs":{"a":{}}}`} {
		if err := os.WriteFile(c.chemin, []byte(contenu), 0600); err != nil {
			t.Fatal(err)
		}
		if vide := lireCache(c.svc); len(vide.convs) != 0 || vide.sale {
			t.Fatal("cache illisible ou incompatible accepté")
		}
	}
}

func TestDeletionRemovesCachedContent(t *testing.T) {
	c := cacheEssai(t)
	original := []byte(`{"conv":"a","items":[{"conv":"a","id":"1","time":100,"text":"keep"},{"conv":"a","id":"2","time":200,"text":"private"}]}`)
	c.page(original)
	c.message([]byte(`{"item":{"conv":"a","id":"2","system":"deleted","text":"secret","attachments":[{"name":"sensitive"}]}}`))
	check := func() {
		t.Helper()
		var res struct{ Items []map[string]any }
		if json.Unmarshal(c.reponse("a", 10), &res) != nil || len(res.Items) != 2 || res.Items[0]["text"] != "keep" || res.Items[1]["system"] != "deleted" || res.Items[1]["text"] != nil || res.Items[1]["attachments"] != nil || res.Items[1]["time"] != float64(200) {
			t.Fatalf("stale data after deletion: %v", res)
		}
	}
	check()
	c.message([]byte(`{"item":{"conv":"a","id":"2","time":200,"text":"late receipt"}}`))
	check()
	c.page(original)
	check()
}

func TestDeletionReconciledBeforeBroadcast(t *testing.T) {
	c := cacheEssai(t)
	c.page([]byte(`{"conv":"a","items":[{"id":"1","conv":"a","time":42,"system":"deleted"}]}`))
	for _, kind := range []string{"message", "messages"} {
		for _, conv := range []string{"a", "b"} {
			item := fmt.Sprintf(`{"conv":"%s","id":"1","time":42,"text":"private"}`, conv)
			event := `{"item":` + item + `}`
			if kind == "messages" {
				event = `{"items":[` + item + `]}`
			}
			out := string(c.reconcileRemovals([]byte(event), kind, conv))
			if strings.Contains(out, "private") != (conv == "b") {
				t.Fatal(out)
			}
		}
	}
}
