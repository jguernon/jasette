package main

import (
	"bufio"
	"encoding/json"
	"io"
	"testing"
	"time"
)

func TestIdClaude(t *testing.T) {
	for _, c := range []struct{ client, id, nom string }{
		{"", "ia", "IA"},
		{"claude-ai", "claude", "Claude"},
		{"Claude Code", "claude", "Claude"},
		{"Anthropic/ClaudeAI", "claude", "Claude"},
		{"Mon Agent Été", "mon-agent-ete", "Mon Agent Été"},
		{"!!!", "ia", "IA"},
		{"grok-cli", "grok", "Grok"},
		{"Grok", "grok", "Grok"},
		{"openai-mcp", "chatgpt", "ChatGPT"},
		{"codex-mcp-client", "chatgpt", "ChatGPT"},
		{"ChatGPT", "chatgpt", "ChatGPT"},
		{"gemini-cli-mcp-client", "gemini", "Gemini"},
	} {
		id, nom := idClaude(c.client)
		if id != c.id || nom != c.nom {
			t.Errorf("%q → %q %q", c.client, id, nom)
		}
	}
}

// The internal bridge: a message from Claude, the user's reply, persistence.
func TestPontClaude(t *testing.T) {
	dossier := t.TempDir()
	// Events are read all the time, as Pont.executerInterne does.
	lancer := func() (io.WriteCloser, chan map[string]any, chan struct{}) {
		entreeL, entreeE := io.Pipe()
		sortieL, sortieE := io.Pipe()
		fini := make(chan struct{})
		evs := make(chan map[string]any, 100)
		go func() { pontClaude(entreeL, sortieE, dossier); _ = sortieE.Close(); close(fini) }()
		go func() {
			sc := bufio.NewScanner(sortieL)
			for sc.Scan() {
				var v map[string]any
				_ = json.Unmarshal(sc.Bytes(), &v)
				evs <- v
			}
			close(evs)
		}()
		return entreeE, evs, fini
	}
	attendre := func(evs chan map[string]any, ev string) map[string]any {
		t.Helper()
		limite := time.After(5 * time.Second)
		for {
			select {
			case v, ok := <-evs:
				if !ok {
					t.Fatalf("pas de %s", ev)
				}
				if v["ev"] == ev {
					return v
				}
			case <-limite:
				t.Fatalf("pas de %s (délai)", ev)
			}
		}
	}
	ecrire := func(w io.Writer, v any) { b, _ := json.Marshal(v); _, _ = w.Write(append(b, '\n')) }

	e, sc, fini := lancer()
	if l := attendre(sc, "conversations"); len(l["items"].([]any)) != 0 {
		t.Fatalf("liste de départ : %v", l)
	}
	ecrire(e, map[string]any{"cmd": "deposer", "conv": "claude", "nom": "Claude", "text": "Bonjour !"})
	m := attendre(sc, "message")["item"].(map[string]any)
	if m["text"] != "Bonjour !" || m["from_me"] != false || m["sender"] != "Claude" || m["conv"] != "claude" {
		t.Fatalf("message : %v", m)
	}
	c := attendre(sc, "conversation")["item"].(map[string]any)
	if c["unread"] != true || c["name"] != "Claude" || c["preview"] != "Bonjour !" {
		t.Fatalf("conversation : %v", c)
	}
	time.Sleep(2 * time.Millisecond)
	ecrire(e, map[string]any{"cmd": "send", "conv": "claude", "text": "Merci", "tmp_id": "t1"})
	if s := attendre(sc, "sent"); s["ok"] != true || s["tmp_id"] != "t1" {
		t.Fatalf("sent : %v", s)
	}
	// Claude writes again: the reply it had not seen comes back with the `sent`.
	ecrire(e, map[string]any{"cmd": "deposer", "conv": "claude", "nom": "Claude", "text": "Suite", "tmp_id": "d1"})
	s := attendre(sc, "sent")
	if r, _ := s["reponses"].([]any); s["tmp_id"] != "d1" || len(r) != 1 || r[0].(map[string]any)["texte"] != "Merci" {
		t.Fatalf("réponses : %v", s)
	}
	ecrire(e, map[string]any{"cmd": "deposer", "conv": "claude", "nom": "Claude", "text": "Encore", "tmp_id": "d2"})
	if r, _ := attendre(sc, "sent")["reponses"].([]any); len(r) != 0 {
		t.Fatalf("réponses déjà vues : %v", r)
	}
	ecrire(e, map[string]any{"cmd": "send", "conv": "claude", "text": "Merci", "tmp_id": "t3"})
	attendre(sc, "sent")
	ecrire(e, map[string]any{"cmd": "send", "conv": "inconnue", "text": "x", "tmp_id": "t2"})
	if s := attendre(sc, "sent"); s["ok"] != false {
		t.Fatalf("envoi dans une conversation inconnue : %v", s)
	}
	_ = e.Close()
	<-fini

	// Restarted: the conversation and both messages are still there.
	e, sc, fini = lancer()
	l := attendre(sc, "conversations")["items"].([]any)
	if len(l) != 1 || l[0].(map[string]any)["preview"] != "Merci" || l[0].(map[string]any)["from_me"] != true {
		t.Fatalf("liste gardée : %v", l)
	}
	ecrire(e, map[string]any{"cmd": "messages", "conv": "claude", "count": 30})
	ms := attendre(sc, "messages")["items"].([]any)
	if len(ms) != 4+1 || ms[0].(map[string]any)["text"] != "Bonjour !" || ms[4].(map[string]any)["text"] != "Merci" {
		t.Fatalf("messages gardés : %v", ms)
	}
	_ = e.Close()
	<-fini
}

func TestSourceIA(t *testing.T) {
	for _, c := range []struct{ declaree, client, titre, attendu string }{
		{"", "codex-mcp-client", "Eero", "chatgpt"},
		{"", "OpenAI", "Wait for me", "chatgpt"},
		{"", "Eero", "Eero", ""},
		{"", "custom", "Claude", "claude"},
		{"gemini", "codex", "Eero", "gemini"},
		{"chatgpt", "Wait for me", "", "chatgpt"},
		{"", "", "", ""},
	} {
		if got := sourceIA(c.declaree, c.client, c.titre); got != c.attendu {
			t.Errorf("%+v: %q", c, got)
		}
	}
	d := t.TempDir()
	f := chargerFilClaude(d)
	f.sortie = io.Discard
	f.deposer(cmdClaude{Conv: "eero", Nom: "Eero", Text: "a", SourceIA: "chatgpt"})
	f.envoyer(cmdClaude{Conv: "eero", Text: "b"})
	f = chargerFilClaude(d)
	f.sortie = io.Discard
	if f.item("eero")["source_ia"] != "chatgpt" {
		t.Fatal("source perdue après réponse")
	}
	f.deposer(cmdClaude{Conv: "eero", Nom: "Eero", Text: "c", SourceIA: "gemini"})
	if f.item("eero")["source_ia"] != "gemini" || f.item("eero")["name"] != "Eero" || f.conv["eero"].Messages[0].SourceIA != "chatgpt" {
		t.Fatal("source ou nom modifié")
	}
	f.deposer(cmdClaude{Conv: "eero", Nom: "Eero", Text: "d"})
	if _, ok := f.item("eero")["source_ia"]; ok {
		t.Fatal("source précédente conservée sans attribution")
	}
}
