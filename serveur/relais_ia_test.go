package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRelaisIA(t *testing.T) {
	for _, cle := range []string{"grok-bot", "muse"} {
		a := catalogueIA[cle]
		d := t.TempDir()
		f := chargerFilClaude(d)
		var out bytes.Buffer
		f.sortie = &out
		f.pretIA = map[string]bool{}
		f.ajouterAssistant(cle)
		var r reponseIA
		json.Unmarshal([]byte(`{"room":"ici","messages":[{"id":"1","text":"bonjour"}]}`), &r)
		if err := f.integrerIA(a, r, cmdClaude{}); err != nil {
			t.Fatal(err)
		}
		if f.item(a.id)["read_only"] != false || !f.conv[a.id].NonLu {
			t.Fatal("réception")
		}
		out.Reset()
		f.integrerIA(a, r, cmdClaude{})
		if out.Len() > 0 || len(f.conv[a.id].Messages) != 1 {
			t.Fatal("doublon")
		}
		r.ID = "2"
		f.integrerIA(a, r, cmdClaude{Cmd: "send", Text: "salut", TmpID: "tmp"})
		if !bytes.Contains(out.Bytes(), []byte(`"ok":true`)) {
			t.Fatal("accusé")
		}
		f = chargerFilClaude(d)
		if f.item(a.id)["read_only"] != true || len(f.conv[a.id].Messages) != 2 {
			t.Fatal("redémarrage")
		}
		r.Room = "ailleurs"
		if f.integrerIA(a, r, cmdClaude{}) == nil {
			t.Fatal("substitution")
		}
	}
}
func TestTravailleurIA(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip()
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "test.mjs")
	os.WriteFile(script, []byte(`import {createInterface} from 'node:readline'
 for await (const l of createInterface({input:process.stdin})) {
 const r=JSON.parse(l)
 console.log(JSON.stringify({room:'ici',ok:true,id:r.text==='oui'?'1':''}))
 }`), 0600)
	w, err := lancerIA(context.Background(), script, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.fermer()
	for _, c := range []struct {
		room, text string
		ok         bool
	}{{"", "", true}, {"ici", "oui", true}, {"ici", "non", false}, {"ailleurs", "", false}} {
		if _, err := w.appeler(c.room, c.text, ""); (err == nil) != c.ok {
			t.Fatal(c)
		}
	}
}
