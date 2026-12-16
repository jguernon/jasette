package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// A round with a function call: the model's turn goes back unchanged (its
// thought signature too), followed by the result under the call's name.
func TestGeminiOutils(t *testing.T) {
	var brut reponseBruteGemini
	if err := json.Unmarshal([]byte(`{
		"candidates": [{"content": {"role": "model", "parts": [
			{"functionCall": {"name": "lire_messages", "args": {"conversation": "m:1"}}, "thoughtSignature": "SIG"}
		]}, "finishReason": "STOP", "groundingMetadata": {"webSearchQueries": ["a", "b"]}}],
		"usageMetadata": {"promptTokenCount": 100, "cachedContentTokenCount": 40, "candidatesTokenCount": 20, "thoughtsTokenCount": 5},
		"modelVersion": "gemini-4-hydrogen"
	}`), &brut); err != nil {
		t.Fatal(err)
	}
	rep, err := assemblerGemini([]reponseBruteGemini{brut}, modeleGeminiAnalyse)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Appels) != 1 || rep.Appels[0].Nom != "lire_messages" || strings.ReplaceAll(rep.Appels[0].Arguments, " ", "") != `{"conversation":"m:1"}` {
		t.Fatalf("%+v", rep.Appels)
	}
	if rep.Entree != 100 || rep.Cache != 40 || rep.Sortie != 25 || rep.Recherches != 2 {
		t.Fatalf("usage %+v", rep)
	}
	d := demandeGrok{Systeme: "S", Utilisateur: "U", Schema: map[string]any{"type": "object"}, Web: true,
		Outils: []outilGrok{{Nom: "lire_messages", Parametres: map[string]any{"type": "object"}}},
		Tours:  []tourIA{{Appels: rep.Appels, Resultats: []resultatOutil{{ID: rep.Appels[0].ID, Sortie: "ok"}}, Suite: rep.Suite}}}
	b, err := corpsGemini(d, false)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, veut := range []string{`"thoughtSignature":"SIG"`, `"functionResponse":{"name":"lire_messages","response":{"output":"ok"}}`,
		`"googleSearch":{}`, `"responseJsonSchema"`, `"systemInstruction"`, `"parametersJsonSchema"`} {
		if !strings.Contains(s, veut) {
			t.Errorf("manque %s dans %s", veut, s)
		}
	}
	if b, _ := corpsGemini(d, true); strings.Contains(string(b), "responseJsonSchema") {
		t.Error("schéma gardé")
	}
}

func TestGeminiFluxEtRefus(t *testing.T) {
	flux := strings.NewReader("data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"Bon\"}]}}]}\n\n" +
		"data: {\"candidates\":[{\"content\":{\"role\":\"model\",\"parts\":[{\"text\":\"jour\"}]},\"finishReason\":\"STOP\"}],\"usageMetadata\":{\"promptTokenCount\":3,\"candidatesTokenCount\":2}}\n\n")
	var vus []string
	rep, err := lireFluxGemini(flux, modeleGeminiBrouillon, func(s string) { vus = append(vus, s) })
	if err != nil || rep.Texte != "Bonjour" || len(vus) == 0 || vus[len(vus)-1] != "Bonjour" || rep.Sortie != 2 {
		t.Fatalf("%+v %v %v", rep, err, vus)
	}
	rep, err = assemblerGemini([]reponseBruteGemini{{PromptFeedback: &struct {
		BlockReason string `json:"blockReason"`
	}{"SAFETY"}}}, modeleGeminiAnalyse)
	if err != nil || !rep.Refus {
		t.Fatalf("%+v %v", rep, err)
	}
	if e := erreurGemini(400, []byte(`{"error":{"status":"INVALID_ARGUMENT","details":[{"reason":"API_KEY_INVALID"}]}}`)).Error(); !strings.Contains(e, "refuse la clé") {
		t.Fatal(e)
	}
}
