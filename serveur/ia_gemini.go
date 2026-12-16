package main

// Gemini, a continuity provider (contexte.go). The user's own key, checked
// then kept in contexte.json next to service "gemini". Plain HTTP to the
// Gemini API (generateContent, streamGenerateContent with alt=sse):
//   https://generativelanguage.googleapis.com/v1beta/models/<model>:generateContent
// Models (aistudio.google.com/docs/models, Dec. 2026): gemini-4-hydrogen for
// analyses, summaries and provenance, gemini-4-carbon for drafts.
// The API keeps no state: each round sends the whole exchange again, the
// model's turns exactly as received (their thought signatures included).

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	geminiBase            = "https://generativelanguage.googleapis.com/v1beta/models"
	modeleGeminiAnalyse   = "gemini-4-hydrogen"
	modeleGeminiBrouillon = "gemini-4-carbon"
	// prefixeIDGemini marks a call id Jasette made up (the model gave none).
	prefixeIDGemini = "jasette-"
)

func modeleGemini(d demandeGrok) string {
	if d.Brouillon {
		return modeleGeminiBrouillon
	}
	return modeleGeminiAnalyse
}

type partGemini struct {
	Text             string          `json:"text,omitempty"`
	Thought          bool            `json:"thought,omitempty"`
	ThoughtSignature string          `json:"thoughtSignature,omitempty"`
	FunctionCall     *appelGemini    `json:"functionCall,omitempty"`
	FunctionResponse *reponseOutilGm `json:"functionResponse,omitempty"`
}

type appelGemini struct {
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}

type reponseOutilGm struct {
	ID       string         `json:"id,omitempty"`
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

type contenuGemini struct {
	Role  string       `json:"role,omitempty"`
	Parts []partGemini `json:"parts"`
}

// corpsGemini: the request. sansSchema drops the JSON schema (a model that
// refuses it next to tools still answers in JSON: the prompts ask for it).
func corpsGemini(d demandeGrok, sansSchema bool) ([]byte, error) {
	max := d.Max
	if max <= 0 {
		max = 16000
	}
	contenus := []any{contenuGemini{Role: "user", Parts: []partGemini{{Text: d.Utilisateur}}}}
	for _, tour := range d.Tours {
		brut, ok := tour.Suite.(json.RawMessage)
		if !ok || len(brut) == 0 {
			continue
		}
		contenus = append(contenus, brut)
		noms := map[string]string{}
		for _, a := range tour.Appels {
			noms[a.ID] = a.Nom
		}
		var parts []partGemini
		for _, r := range tour.Resultats {
			rep := &reponseOutilGm{Name: noms[r.ID], Response: map[string]any{"output": r.Sortie}}
			if r.Erreur {
				rep.Response = map[string]any{"error": r.Sortie}
			}
			if !strings.HasPrefix(r.ID, prefixeIDGemini) {
				rep.ID = r.ID
			}
			parts = append(parts, partGemini{FunctionResponse: rep})
		}
		if len(parts) > 0 {
			contenus = append(contenus, contenuGemini{Role: "user", Parts: parts})
		}
	}
	corps := map[string]any{"contents": contenus}
	if d.Systeme != "" {
		corps["systemInstruction"] = contenuGemini{Parts: []partGemini{{Text: d.Systeme}}}
	}
	var outils []any
	if len(d.Outils) > 0 {
		var decl []any
		for _, o := range d.Outils {
			decl = append(decl, map[string]any{"name": o.Nom, "description": o.Description, "parametersJsonSchema": o.Parametres})
		}
		outils = append(outils, map[string]any{"functionDeclarations": decl})
	}
	if d.Web {
		outils = append(outils, map[string]any{"googleSearch": map[string]any{}})
	}
	if len(outils) > 0 {
		corps["tools"] = outils
	}
	config := map[string]any{"maxOutputTokens": max}
	if d.Schema != nil && !sansSchema {
		config["responseMimeType"] = "application/json"
		config["responseJsonSchema"] = d.Schema
	}
	corps["generationConfig"] = config
	return json.Marshal(corps)
}

// reponseBruteGemini: one GenerateContentResponse (or one streamed chunk).
type reponseBruteGemini struct {
	Candidates []struct {
		Content           json.RawMessage `json:"content"`
		FinishReason      string          `json:"finishReason"`
		GroundingMetadata *struct {
			WebSearchQueries []string `json:"webSearchQueries"`
		} `json:"groundingMetadata"`
	} `json:"candidates"`
	PromptFeedback *struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	UsageMetadata *struct {
		PromptTokenCount        int64 `json:"promptTokenCount"`
		CachedContentTokenCount int64 `json:"cachedContentTokenCount"`
		CandidatesTokenCount    int64 `json:"candidatesTokenCount"`
		ThoughtsTokenCount      int64 `json:"thoughtsTokenCount"`
		ToolUsePromptTokenCount int64 `json:"toolUsePromptTokenCount"`
	} `json:"usageMetadata"`
	ModelVersion string `json:"modelVersion"`
}

func refusGemini(raison string) bool {
	switch raison {
	case "SAFETY", "PROHIBITED_CONTENT", "BLOCKLIST", "SPII", "RECITATION", "IMAGE_SAFETY", "OTHER":
		return true
	}
	return false
}

// assemblerGemini: the chunks (one when not streamed) made into one answer.
func assemblerGemini(morceaux []reponseBruteGemini, modele string) (*reponseGrok, error) {
	r := &reponseGrok{Modele: modele}
	var parts []json.RawMessage
	var texte strings.Builder
	fin := ""
	for _, m := range morceaux {
		if m.PromptFeedback != nil && m.PromptFeedback.BlockReason != "" {
			r.Refus = true
		}
		if m.ModelVersion != "" {
			r.Modele = m.ModelVersion
		}
		if u := m.UsageMetadata; u != nil {
			r.Entree = u.PromptTokenCount + u.ToolUsePromptTokenCount
			r.Cache = u.CachedContentTokenCount
			r.Sortie = u.CandidatesTokenCount + u.ThoughtsTokenCount
		}
		if len(m.Candidates) == 0 {
			continue
		}
		c := m.Candidates[0]
		if c.FinishReason != "" {
			fin = c.FinishReason
		}
		if g := c.GroundingMetadata; g != nil && int64(len(g.WebSearchQueries)) > r.Recherches {
			r.Recherches = int64(len(g.WebSearchQueries))
		}
		var contenu struct {
			Parts []json.RawMessage `json:"parts"`
		}
		if json.Unmarshal(c.Content, &contenu) != nil {
			continue
		}
		for _, brut := range contenu.Parts {
			parts = append(parts, brut)
			var p partGemini
			if json.Unmarshal(brut, &p) != nil {
				continue
			}
			switch {
			case p.FunctionCall != nil:
				id := p.FunctionCall.ID
				if id == "" {
					id = fmt.Sprintf("%s%d", prefixeIDGemini, len(r.Appels)+1)
				}
				r.Appels = append(r.Appels, appelOutil{ID: id, Nom: p.FunctionCall.Name, Arguments: argumentsTexte(p.FunctionCall.Args)})
			case !p.Thought:
				texte.WriteString(p.Text)
			}
		}
	}
	r.Texte = strings.TrimSpace(texte.String())
	if refusGemini(fin) {
		r.Refus = true
	}
	if r.Refus {
		return r, nil
	}
	if len(parts) == 0 {
		return nil, errors.New("Gemini n'a rien répondu")
	}
	if fin == "MAX_TOKENS" && r.Texte == "" && len(r.Appels) == 0 {
		return nil, errors.New("Gemini n'a pas terminé sa réponse")
	}
	suite, _ := json.Marshal(map[string]any{"role": "model", "parts": parts})
	r.Suite = json.RawMessage(suite)
	return r, nil
}

// verifierCleGemini: a key is kept only once Google accepts it.
func verifierCleGemini(ctx context.Context, cle string) error {
	if !strings.HasPrefix(cle, "AIza") || len(cle) < 30 {
		return errors.New("ce n'est pas une clé de l'API Gemini (elle commence par AIza)")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, geminiBase+"?pageSize=1", nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-goog-api-key", cle)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errors.New("Google n'a pas répondu à temps")
		}
		return errors.New("Google est injoignable")
	}
	defer resp.Body.Close()
	corps, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return erreurGemini(resp.StatusCode, corps)
	}
	return nil
}

// appelerGemini: one call. With partiel, streamed: the text so far, at most every 120 ms.
func appelerGemini(ctx context.Context, cle string, d demandeGrok, partiel func(string)) (*reponseGrok, error) {
	modele := modeleGemini(d)
	sansSchema := false
	var dernier error
	for essai := 0; essai < 3; essai++ {
		if essai > 0 {
			select {
			case <-ctx.Done():
				return nil, errors.New("Gemini n'a pas répondu à temps")
			case <-time.After(time.Duration(essai) * time.Second):
			}
		}
		corps, err := corpsGemini(d, sansSchema)
		if err != nil {
			return nil, err
		}
		url := geminiBase + "/" + modele + ":generateContent"
		if partiel != nil {
			url = geminiBase + "/" + modele + ":streamGenerateContent?alt=sse"
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(corps))
		if err != nil {
			return nil, err
		}
		req.Header.Set("x-goog-api-key", cle)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, errors.New("Gemini n'a pas répondu à temps")
			}
			dernier = errors.New("Gemini est injoignable")
			continue
		}
		if resp.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
			resp.Body.Close()
			// A schema the model refuses next to its tools: once more without it.
			if resp.StatusCode == http.StatusBadRequest && d.Schema != nil && !sansSchema && bytes.Contains(bytes.ToLower(b), []byte("schema")) {
				sansSchema = true
				continue
			}
			dernier = erreurGemini(resp.StatusCode, b)
			if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
				continue
			}
			return nil, dernier
		}
		if partiel != nil {
			rep, err := lireFluxGemini(resp.Body, modele, partiel)
			resp.Body.Close()
			return rep, err
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if err != nil {
			return nil, errors.New("Gemini est injoignable")
		}
		var brut reponseBruteGemini
		if json.Unmarshal(b, &brut) != nil {
			return nil, errors.New("réponse illisible de Gemini")
		}
		return assemblerGemini([]reponseBruteGemini{brut}, modele)
	}
	if dernier == nil {
		dernier = errors.New("Gemini est injoignable")
	}
	return nil, dernier
}

// lireFluxGemini: server-sent events, each one a GenerateContentResponse chunk.
func lireFluxGemini(r io.Reader, modele string, partiel func(string)) (*reponseGrok, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 8<<20)
	var morceaux []reponseBruteGemini
	var texte strings.Builder
	var envoye time.Time
	for sc.Scan() {
		ligne := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(ligne, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(ligne, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var m reponseBruteGemini
		if json.Unmarshal([]byte(data), &m) != nil {
			continue
		}
		morceaux = append(morceaux, m)
		if len(m.Candidates) > 0 {
			var contenu struct {
				Parts []partGemini `json:"parts"`
			}
			if json.Unmarshal(m.Candidates[0].Content, &contenu) == nil {
				for _, p := range contenu.Parts {
					if !p.Thought && p.FunctionCall == nil {
						texte.WriteString(p.Text)
					}
				}
			}
		}
		if partiel != nil && texte.Len() > 0 && time.Since(envoye) > 120*time.Millisecond {
			partiel(texte.String())
			envoye = time.Now()
		}
	}
	if err := sc.Err(); err != nil {
		return nil, errors.New("Gemini est injoignable")
	}
	if partiel != nil && texte.Len() > 0 {
		partiel(texte.String())
	}
	return assemblerGemini(morceaux, modele)
}

// erreurGemini: a short reason, in French, never the key and never the raw body.
func erreurGemini(statut int, corps []byte) error {
	bas := bytes.ToLower(corps)
	switch {
	case statut == http.StatusUnauthorized || statut == http.StatusForbidden ||
		(statut == http.StatusBadRequest && (bytes.Contains(bas, []byte("api_key_invalid")) || bytes.Contains(bas, []byte("api key not valid")))):
		return errors.New("Google refuse la clé Gemini (Réglages > Serveur Jasette)")
	case statut == http.StatusTooManyRequests && (bytes.Contains(bas, []byte("billing")) || bytes.Contains(bas, []byte("quota"))):
		return errors.New("quota de l'API Gemini atteint (facturation dans Google AI Studio)")
	case statut == http.StatusTooManyRequests:
		return errors.New("trop de demandes à Gemini pour l'instant")
	case bytes.Contains(bas, []byte("billing")):
		return errors.New("la facturation de l'API Gemini n'est pas activée (Google AI Studio)")
	case statut >= 400:
		return fmt.Errorf("Gemini : erreur %d", statut)
	}
	return errors.New("Gemini est injoignable")
}
