package main

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestAjoutAssistant(t *testing.T) {
	dir := t.TempDir()
	var b bytes.Buffer
	f := chargerFilClaude(dir)
	f.sortie = &b
	for cle, a := range catalogueIA {
		b.Reset()
		f.commande(cmdClaude{Cmd: "assistant_add", Conv: cle})
		var ev map[string]any
		if json.Unmarshal(b.Bytes(), &ev) != nil || ev["ev"] != "conversation" || ev["open"] != nil {
			t.Fatal(b.String())
		}
		item := ev["item"].(map[string]any)
		if item["unread"] != false || item["id"] != a.id || item["time"].(float64) <= 0 {
			t.Fatal(item)
		}
		first := f.conv[a.id].Ajout
		f.commande(cmdClaude{Cmd: "assistant_add", Conv: cle})
		if f.conv[a.id].Ajout != first || len(f.conv[a.id].Messages) != 0 {
			t.Fatal("duplicate")
		}
	}
	f.commande(cmdClaude{Cmd: "assistant_add", Conv: "x:1:2"})
	g := chargerFilClaude(dir)
	if len(g.conv) != 4 || g.conv["assistant:dots"].Ajout == 0 {
		t.Fatal(g.liste())
	}
	g.sortie = &b
	g.commande(cmdClaude{Cmd: "deposer", Conv: "claude", Nom: "Claude", Text: "déjà reçu"})
	g.commande(cmdClaude{Cmd: "assistant_add", Conv: "claude"})
	if len(g.conv["claude"].Messages) != 1 || !g.conv["claude"].NonLu {
		t.Fatal("history was modified")
	}
	b.Reset()
	g.commande(cmdClaude{Cmd: "send", Conv: "assistant:dots", Text: "ne pas envoyer"})
	if !bytes.Contains(b.Bytes(), []byte(`"ok":false`)) {
		t.Fatal("false delivery")
	}
}

func TestNomsAssistants(t *testing.T) {
	for cle, defaut := range map[string]string{"dots": "Blip", "grok-bot": "Nova", "muse": "Milo"} {
		a := catalogueIA[cle]
		for nom, attendu := range map[string]string{"": defaut, a.nom: defaut, "Luna": "Luna"} {
			f := filClaude{conv: map[string]*convClaude{a.id: {Nom: nom}}}
			it := f.item(a.id)
			if it["name"] != attendu || it["members"].([]string)[0] != attendu || f.conv[a.id].Nom != nom {
				t.Fatal(cle, nom)
			}
		}
	}
}
