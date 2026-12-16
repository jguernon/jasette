package main

import (
	"strings"
	"testing"
)

func TestLireReponseGrok(t *testing.T) {
	rep, err := lireReponseOAI(iaGrok, []byte(`{
		"id": "resp_1",
		"model": "grok-4.7",
		"status": "completed",
		"output": [
			{"type": "web_search_call", "id": "ws_1"},
			{"type": "function_call", "call_id": "call_1", "name": "lire_messages", "arguments": "{\"conversation\":\"m:1\"}"},
			{"type": "message", "content": [{"type": "output_text", "text": "{\"pertinent\":true}"}]}
		],
		"usage": {"input_tokens": 100, "output_tokens": 20, "input_tokens_details": {"cached_tokens": 40}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Texte != `{"pertinent":true}` || len(rep.Appels) != 1 || rep.Appels[0].Nom != "lire_messages" {
		t.Fatalf("%+v", rep)
	}
	if rep.Appels[0].Arguments != `{"conversation":"m:1"}` || rep.Recherches != 1 {
		t.Fatalf("appel %+v recherches %d", rep.Appels[0], rep.Recherches)
	}
	if rep.Entree != 100 || rep.Cache != 40 || rep.Sortie != 20 {
		t.Fatalf("usage %+v", rep)
	}
}

func TestLireFluxGrok(t *testing.T) {
	flux := strings.NewReader("" +
		"event: response.output_text.delta\n" +
		"data: {\"type\":\"response.output_text.delta\",\"delta\":\"Bon\"}\n\n" +
		"data: {\"type\":\"response.output_text.delta\",\"delta\":\"jour\"}\n\n" +
		"data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp_2\",\"model\":\"grok-4.7\",\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":\"Bonjour\"}]}],\"usage\":{\"input_tokens\":3,\"output_tokens\":1}}}\n\n")
	var vus []string
	rep, err := lireFluxOAI(iaGrok, flux, func(s string) { vus = append(vus, s) })
	if err != nil {
		t.Fatal(err)
	}
	if rep.Texte != "Bonjour" || rep.ID != "resp_2" || rep.Sortie != 1 {
		t.Fatalf("%+v", rep)
	}
	if len(vus) == 0 || vus[len(vus)-1] != "Bonjour" {
		t.Fatalf("partiels %v", vus)
	}
}

func TestEstimerCoutGrok(t *testing.T) {
	// 1M fresh input at $2, 1M cached at $2, 1M output at $6.
	d := estimerCout("grok-4.7", 2_000_000, 0, 1_000_000, 1_000_000)
	if d < 9.99 || d > 10.01 {
		t.Fatalf("%v", d)
	}
}

func TestFournisseur(t *testing.T) {
	if (ConfigContexte{Cle: "sk-ant-abc"}).fournisseur() != "claude" {
		t.Fatal("ancienne clé Claude")
	}
	if (ConfigContexte{Cle: "xai-abc"}).fournisseur() != "grok" {
		t.Fatal("clé Grok sans service")
	}
	if (ConfigContexte{Service: "claude", Cle: "sk-ant-abc"}).fournisseur() != "claude" {
		t.Fatal("service claude")
	}
	if (ConfigContexte{Service: "grok", Cle: "xai-abc"}).fournisseur() != "grok" {
		t.Fatal("service grok")
	}
	if (ConfigContexte{}).fournisseur() != "" {
		t.Fatal("vide")
	}
}

func TestJsonDepuis(t *testing.T) {
	if jsonDepuis("```json\n{\"a\":1}\n```") != `{"a":1}` {
		t.Fatal(jsonDepuis("```json\n{\"a\":1}\n```"))
	}
}

func TestCorpsChatGPT(t *testing.T) {
	b, err := demandeGrok{Utilisateur: "a"}.corps(iaChatGPT)
	if err != nil || !strings.Contains(string(b), `"model":"gpt-6.2-sol"`) {
		t.Fatalf("%s %v", b, err)
	}
	b, _ = demandeGrok{Utilisateur: "a", Brouillon: true}.corps(iaChatGPT)
	if !strings.Contains(string(b), `"model":"gpt-6.3-astra"`) {
		t.Fatalf("%s", b)
	}
	if e := erreurOAI(iaChatGPT, 401, nil).Error(); e != "OpenAI refuse la clé ChatGPT (Réglages > Serveur Jasette)" {
		t.Fatal(e)
	}
}

func TestServiceDeCle(t *testing.T) {
	for cle, s := range map[string]string{"sk-ant-abc": "claude", "xai-abc": "grok", "sk-proj-abc": "chatgpt", "AIzaSyabc": "gemini", "bof": ""} {
		if got := serviceDeCle(cle); got != s {
			t.Errorf("%s : %q", cle, got)
		}
	}
	if (ConfigContexte{Cle: "AIzaSyabc"}).fournisseur() != "gemini" || (ConfigContexte{Service: "chatgpt", Cle: "x"}).nomIA() != "ChatGPT" {
		t.Error("fournisseur")
	}
}
