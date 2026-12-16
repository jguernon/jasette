package main

// Calls to Grok for conversation continuity (contexte.go, resume.go,
// provenance.go). The user's own key, checked then kept in contexte.json.
// HTTP to the Responses API: https://api.x.ai/v1/responses
// Model: grok-4.7 (docs.x.ai, December 2026).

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
	grokURL     = "https://api.x.ai/v1/responses"
	grokModeles = "https://api.x.ai/v1/models"
	modeleGrok  = "grok-4.7"
)

// outilGrok: a function the model may call; Jasette runs it and sends the result back.
type outilGrok struct {
	Nom         string
	Description string
	Parametres  map[string]any
}

// resultatOutil: one function result, tied to the call id the model sent.
// Erreur: the tool failed (Claude marks the block as an error).
type resultatOutil struct {
	ID     string
	Sortie string
	Erreur bool
}

// demandeGrok: one call, for Grok or Claude (claude_ia.go). A first turn is
// Systeme + Utilisateur. Grok follow-ups send Precedente + Resultats only.
// Claude follow-ups replay Tours (each assistant message and its tool
// results). Schema, when set, asks for JSON. Web turns on the provider's
// own web search. Brouillon picks Claude's draft model.
type demandeGrok struct {
	Systeme     string
	Utilisateur string
	Outils      []outilGrok
	Schema      map[string]any
	SchemaNom   string
	Web         bool
	Brouillon   bool
	Max         int
	Flux        bool
	Genre       string
	Precedente  string
	Resultats   []resultatOutil
	Tours       []tourIA
}

// tourIA: one round already done (the assistant's text and tool calls, the
// results Jasette sent back). Suite keeps Claude's raw message so the next
// call can send it back unchanged; Grok does not use it.
type tourIA struct {
	Texte     string
	Appels    []appelOutil
	Resultats []resultatOutil
	Suite     any
}

// appelOutil: a function Grok wants run here.
type appelOutil struct {
	ID        string
	Nom       string
	Arguments string
}

// reponseGrok: the text, the function calls still to run, and the tokens billed.
type reponseGrok struct {
	ID         string
	Modele     string
	Texte      string
	Appels     []appelOutil
	Entree     int64
	Cache      int64
	CacheEcrit int64
	Sortie     int64
	Recherches int64
	Refus      bool
	// Suite: Claude's raw message (*anthropic.BetaMessage), for the next turn.
	Suite any
}

func (d demandeGrok) corps() ([]byte, error) {
	max := d.Max
	if max <= 0 {
		max = 16000
	}
	corps := map[string]any{
		"model":             modeleGrok,
		"max_output_tokens": max,
	}
	if d.Precedente != "" {
		corps["previous_response_id"] = d.Precedente
		var in []any
		for _, r := range d.Resultats {
			in = append(in, map[string]any{
				"type":    "function_call_output",
				"call_id": r.ID,
				"output":  r.Sortie,
			})
		}
		corps["input"] = in
	} else {
		var in []any
		if d.Systeme != "" {
			in = append(in, map[string]any{"role": "system", "content": d.Systeme})
		}
		in = append(in, map[string]any{"role": "user", "content": d.Utilisateur})
		corps["input"] = in
	}
	if len(d.Outils) > 0 || d.Web {
		var tools []any
		if d.Web {
			tools = append(tools, map[string]any{"type": "web_search"})
		}
		for _, o := range d.Outils {
			tools = append(tools, map[string]any{
				"type":        "function",
				"name":        o.Nom,
				"description": o.Description,
				"parameters":  o.Parametres,
			})
		}
		corps["tools"] = tools
	}
	if d.Schema != nil {
		nom := d.SchemaNom
		if nom == "" {
			nom = "reponse"
		}
		corps["text"] = map[string]any{
			"format": map[string]any{
				"type":   "json_schema",
				"name":   nom,
				"schema": d.Schema,
			},
		}
	}
	if d.Flux {
		corps["stream"] = true
	}
	return json.Marshal(corps)
}

// verifierCleGrok: a key is kept only once xAI accepts it.
func verifierCleGrok(ctx context.Context, cle string) error {
	if !strings.HasPrefix(cle, "xai-") || len(cle) < 16 {
		return errors.New("ce n'est pas une clé de l'API Grok (elle commence par xai-)")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, grokModeles, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cle)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errors.New("xAI n'a pas répondu à temps")
		}
		return errors.New("xAI est injoignable")
	}
	defer resp.Body.Close()
	corps, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK {
		return erreurGrok(resp.StatusCode, corps)
	}
	return nil
}

// appelerGrok: one call, the whole answer at once.
func appelerGrok(ctx context.Context, cle string, d demandeGrok) (*reponseGrok, error) {
	d.Flux = false
	return appelerGrokFlux(ctx, cle, d, nil)
}

// ecrireGrok: one call. With partiel, the text so far, at most every 120 ms.
func ecrireGrok(ctx context.Context, cle string, d demandeGrok, partiel func(string)) (*reponseGrok, error) {
	if partiel == nil {
		return appelerGrok(ctx, cle, d)
	}
	d.Flux = true
	return appelerGrokFlux(ctx, cle, d, partiel)
}

func appelerGrokFlux(ctx context.Context, cle string, d demandeGrok, partiel func(string)) (*reponseGrok, error) {
	corps, err := d.corps()
	if err != nil {
		return nil, err
	}
	var dernier error
	for essai := 0; essai < 3; essai++ {
		if essai > 0 {
			select {
			case <-ctx.Done():
				return nil, erreurGrok(0, nil)
			case <-time.After(time.Duration(essai) * time.Second):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, grokURL, bytes.NewReader(corps))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+cle)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			dernier = errors.New("Grok est injoignable")
			if ctx.Err() != nil {
				return nil, errors.New("Grok n'a pas répondu à temps")
			}
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			dernier = erreurGrok(resp.StatusCode, b)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			return nil, erreurGrok(resp.StatusCode, b)
		}
		if d.Flux {
			rep, err := lireFluxGrok(resp.Body, partiel)
			resp.Body.Close()
			return rep, err
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		resp.Body.Close()
		if err != nil {
			return nil, errors.New("Grok est injoignable")
		}
		return lireReponseGrok(b)
	}
	if ctx.Err() != nil {
		return nil, errors.New("Grok n'a pas répondu à temps")
	}
	if dernier == nil {
		dernier = errors.New("Grok est injoignable")
	}
	return nil, dernier
}

// lireReponseGrok: a Responses API body (a completed response, or the
// `response` object of a response.completed event).
func lireReponseGrok(data []byte) (*reponseGrok, error) {
	var brut struct {
		ID     string            `json:"id"`
		Model  string            `json:"model"`
		Status string            `json:"status"`
		Output []json.RawMessage `json:"output"`
		Usage  struct {
			InputTokens        int64 `json:"input_tokens"`
			OutputTokens       int64 `json:"output_tokens"`
			InputTokensDetails struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"input_tokens_details"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &brut); err != nil {
		return nil, errors.New("réponse illisible de Grok")
	}
	if brut.Error != nil && brut.Error.Message != "" && brut.ID == "" {
		return nil, errors.New("Grok est injoignable")
	}
	r := &reponseGrok{
		ID:     brut.ID,
		Modele: brut.Model,
		Entree: brut.Usage.InputTokens,
		Cache:  brut.Usage.InputTokensDetails.CachedTokens,
		Sortie: brut.Usage.OutputTokens,
	}
	if r.Modele == "" {
		r.Modele = modeleGrok
	}
	var texte strings.Builder
	for _, raw := range brut.Output {
		var item struct {
			Type      string          `json:"type"`
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
			CallID    string          `json:"call_id"`
			ID        string          `json:"id"`
			Content   []struct {
				Type    string `json:"type"`
				Text    string `json:"text"`
				Refusal string `json:"refusal"`
			} `json:"content"`
		}
		if json.Unmarshal(raw, &item) != nil {
			continue
		}
		switch item.Type {
		case "function_call":
			id := item.CallID
			if id == "" {
				id = item.ID
			}
			r.Appels = append(r.Appels, appelOutil{ID: id, Nom: item.Name, Arguments: argumentsTexte(item.Arguments)})
		case "web_search_call":
			r.Recherches++
		case "message":
			for _, c := range item.Content {
				switch c.Type {
				case "output_text", "text":
					texte.WriteString(c.Text)
				case "refusal":
					r.Refus = true
				}
			}
		}
	}
	r.Texte = strings.TrimSpace(texte.String())
	if r.Refus {
		return r, nil
	}
	if brut.Status == "failed" || (brut.Status == "incomplete" && r.Texte == "" && len(r.Appels) == 0) {
		return nil, errors.New("Grok n'a pas terminé sa réponse")
	}
	return r, nil
}

func argumentsTexte(raw json.RawMessage) string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return "{}"
	}
	if raw[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			return s
		}
	}
	return string(raw)
}

// lireFluxGrok: server-sent events. Text deltas feed partiel; the completed
// event carries the usage and any function calls.
func lireFluxGrok(r io.Reader, partiel func(string)) (*reponseGrok, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 8<<20)
	var texte strings.Builder
	var finale *reponseGrok
	var envoye time.Time
	var echec string
	for sc.Scan() {
		ligne := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(ligne, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(ligne, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var ev struct {
			Type     string          `json:"type"`
			Delta    string          `json:"delta"`
			Response json.RawMessage `json:"response"`
			Error    *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		if ev.Type == "response.output_text.delta" && ev.Delta != "" {
			texte.WriteString(ev.Delta)
			if partiel != nil && time.Since(envoye) > 120*time.Millisecond {
				partiel(texte.String())
				envoye = time.Now()
			}
		}
		if (ev.Type == "response.completed" || ev.Type == "response.incomplete") && len(ev.Response) > 0 {
			if rep, err := lireReponseGrok(ev.Response); err == nil {
				finale = rep
			}
		}
		if ev.Type == "error" && ev.Error != nil {
			echec = ev.Error.Message
		}
	}
	if err := sc.Err(); err != nil {
		return nil, errors.New("Grok est injoignable")
	}
	if partiel != nil && texte.Len() > 0 {
		partiel(texte.String())
	}
	if finale != nil {
		if finale.Texte == "" {
			finale.Texte = strings.TrimSpace(texte.String())
		}
		return finale, nil
	}
	if echec != "" {
		return nil, errors.New("Grok est injoignable")
	}
	if texte.Len() > 0 {
		return &reponseGrok{Modele: modeleGrok, Texte: strings.TrimSpace(texte.String())}, nil
	}
	return nil, errors.New("Grok n'a rien répondu")
}

// erreurGrok: a short reason, in French, never the key and never the raw body.
func erreurGrok(statut int, corps []byte) error {
	switch statut {
	case http.StatusUnauthorized, http.StatusForbidden:
		return errors.New("xAI refuse la clé Grok (Réglages > Serveur Jasette)")
	case http.StatusTooManyRequests:
		return errors.New("trop de demandes à Grok pour l'instant")
	case http.StatusPaymentRequired:
		return errors.New("plus de crédit sur le compte de l'API Grok")
	}
	if statut == http.StatusBadRequest && bytes.Contains(bytes.ToLower(corps), []byte("credit")) {
		return errors.New("plus de crédit sur le compte de l'API Grok")
	}
	if statut >= 400 {
		return fmt.Errorf("Grok : erreur %d", statut)
	}
	return errors.New("Grok est injoignable")
}
