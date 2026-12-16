package main

// Claude, one of the continuity providers (contexte.go; Grok and ChatGPT in
// ia_responses.go, Gemini in ia_gemini.go). The user's own key,
// checked then kept in contexte.json next to service "claude".
// Models (December 2026): analyses, summaries and provenance use
// claude-sonnet-5-5; drafts use claude-opus-5-5.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

const (
	modeleAnalyse   = "claude-sonnet-5-5"
	modeleBrouillon = "claude-opus-5-5"
)

func clientClaude(cle string) anthropic.Client {
	return anthropic.NewClient(option.WithAPIKey(cle), option.WithMaxRetries(2))
}

// verifierCleClaude: a key is kept only once Anthropic accepts it.
func verifierCleClaude(ctx context.Context, cle string) error {
	if !strings.HasPrefix(cle, "sk-ant-") {
		return errors.New("ce n'est pas une clé de l'API Claude (elle commence par sk-ant-)")
	}
	cl := clientClaude(cle)
	if _, err := cl.Models.Get(ctx, modeleAnalyse, anthropic.ModelGetParams{}); err != nil {
		return erreurClaude(err)
	}
	return nil
}

// servicesIA: the continuity providers, by the key the clients send.
var servicesIA = map[string]string{"claude": "Claude", "grok": "Grok", "chatgpt": "ChatGPT", "gemini": "Gemini"}

// serviceDeCle: the provider a key belongs to, from its prefix ("" if unknown).
func serviceDeCle(cle string) string {
	switch {
	case strings.HasPrefix(cle, "sk-ant-"):
		return "claude"
	case strings.HasPrefix(cle, "xai-"):
		return "grok"
	case strings.HasPrefix(cle, "AIza"):
		return "gemini"
	case strings.HasPrefix(cle, "sk-"):
		return "chatgpt"
	}
	return ""
}

func (c ConfigContexte) fournisseur() string {
	if _, ok := servicesIA[c.Service]; ok {
		return c.Service
	}
	if c.Cle == "" {
		return ""
	}
	if s := serviceDeCle(c.Cle); s != "" {
		return s
	}
	return "claude"
}

func (c ConfigContexte) nomIA() string {
	if n, ok := servicesIA[c.fournisseur()]; ok {
		return n
	}
	return "Claude"
}

// appelerIA: one call, the whole answer at once, on the provider the key belongs to.
func appelerIA(ctx context.Context, cfg ConfigContexte, d demandeGrok) (*reponseGrok, error) {
	switch cfg.fournisseur() {
	case "grok":
		return appelerOAI(ctx, iaGrok, cfg.Cle, d)
	case "chatgpt":
		return appelerOAI(ctx, iaChatGPT, cfg.Cle, d)
	case "gemini":
		return appelerGemini(ctx, cfg.Cle, d, nil)
	case "claude":
		return appelerClaude(ctx, cfg.Cle, d, nil)
	default:
		return nil, errors.New("continuité désactivée : aucune clé")
	}
}

// ecrireIA: one call. With partiel, the text so far, at most every 120 ms.
func ecrireIA(ctx context.Context, cfg ConfigContexte, d demandeGrok, partiel func(string)) (*reponseGrok, error) {
	switch cfg.fournisseur() {
	case "grok":
		return ecrireOAI(ctx, iaGrok, cfg.Cle, d, partiel)
	case "chatgpt":
		return ecrireOAI(ctx, iaChatGPT, cfg.Cle, d, partiel)
	case "gemini":
		return appelerGemini(ctx, cfg.Cle, d, partiel)
	case "claude":
		return appelerClaude(ctx, cfg.Cle, d, partiel)
	default:
		return nil, errors.New("continuité désactivée : aucune clé")
	}
}

func paramsClaude(d demandeGrok) anthropic.BetaMessageNewParams {
	max := int64(d.Max)
	if max <= 0 {
		max = 16000
	}
	modele := modeleAnalyse
	if d.Brouillon {
		modele = modeleBrouillon
	}
	p := anthropic.BetaMessageNewParams{
		Model:        modele,
		MaxTokens:    max,
		System:       []anthropic.BetaTextBlockParam{{Text: d.Systeme}},
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortLow},
		Betas:        []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
		Fallbacks:    anthropic.BetaFallbacksParamOfDefault(),
	}
	if d.Schema != nil {
		p.OutputConfig.Format = anthropic.BetaJSONOutputFormatParam{Schema: d.Schema}
	}
	var tools []anthropic.BetaToolUnionParam
	if d.Web {
		tools = append(tools, anthropic.BetaToolUnionParam{OfWebSearchTool20260209: &anthropic.BetaWebSearchTool20260209Param{MaxUses: anthropic.Int(3)}})
	}
	tools = append(tools, outilsClaude(d.Outils)...)
	if len(tools) > 0 {
		p.Tools = tools
	}
	p.Messages = messagesClaude(d)
	return p
}

func outilsClaude(outils []outilGrok) []anthropic.BetaToolUnionParam {
	var out []anthropic.BetaToolUnionParam
	for _, o := range outils {
		props, _ := o.Parametres["properties"].(map[string]any)
		var requis []string
		switch r := o.Parametres["required"].(type) {
		case []string:
			requis = r
		case []any:
			for _, x := range r {
				if s, ok := x.(string); ok {
					requis = append(requis, s)
				}
			}
		}
		p := new(anthropic.BetaToolParam)
		*p = anthropic.BetaToolParam{
			Name:        o.Nom,
			Description: anthropic.String(o.Description),
			InputSchema: anthropic.BetaToolInputSchemaParam{Properties: props, Required: requis},
		}
		out = append(out, anthropic.BetaToolUnionParam{OfTool: p})
	}
	return out
}

func messagesClaude(d demandeGrok) []anthropic.BetaMessageParam {
	msgs := []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(d.Utilisateur))}
	for _, tour := range d.Tours {
		msg, ok := tour.Suite.(*anthropic.BetaMessage)
		if !ok || msg == nil {
			continue
		}
		msgs = append(msgs, msg.ToParam())
		var blocs []anthropic.BetaContentBlockParamUnion
		for _, r := range tour.Resultats {
			blocs = append(blocs, anthropic.NewBetaToolResultBlock(r.ID, r.Sortie, r.Erreur))
		}
		if len(blocs) > 0 {
			msgs = append(msgs, anthropic.NewBetaUserMessage(blocs...))
		}
	}
	return msgs
}

func appelerClaude(ctx context.Context, cle string, d demandeGrok, partiel func(string)) (*reponseGrok, error) {
	cl := clientClaude(cle)
	p := paramsClaude(d)
	var msg *anthropic.BetaMessage
	for tour := 0; tour < 3; tour++ {
		var err error
		msg, err = recevoirClaude(ctx, cl, p, partiel)
		if err != nil {
			return nil, err
		}
		// pause_turn: the server's web search stopped mid-way; sent back, it resumes.
		if d.Web && msg.StopReason == anthropic.BetaStopReasonPauseTurn && tour < 2 {
			if d.Genre != "" {
				noterCout(d.Genre, depuisClaude(msg))
			}
			p.Messages = append(p.Messages, msg.ToParam())
			continue
		}
		break
	}
	return depuisClaude(msg), nil
}

func recevoirClaude(ctx context.Context, cl anthropic.Client, p anthropic.BetaMessageNewParams, partiel func(string)) (*anthropic.BetaMessage, error) {
	if partiel == nil {
		r, err := cl.Beta.Messages.New(ctx, p)
		if err != nil {
			return nil, erreurClaude(err)
		}
		return r, nil
	}
	flux := cl.Beta.Messages.NewStreaming(ctx, p)
	var msg anthropic.BetaMessage
	var texte strings.Builder
	var envoye time.Time
	for flux.Next() {
		ev := flux.Current()
		if err := msg.Accumulate(ev); err != nil {
			return nil, erreurClaude(err)
		}
		if ev.Type == "content_block_delta" {
			if delta := ev.AsContentBlockDelta().Delta; delta.Type == "text_delta" {
				texte.WriteString(delta.Text)
				if time.Since(envoye) > 120*time.Millisecond {
					partiel(texte.String())
					envoye = time.Now()
				}
			}
		}
	}
	if err := flux.Err(); err != nil {
		return nil, erreurClaude(err)
	}
	return &msg, nil
}

func depuisClaude(msg *anthropic.BetaMessage) *reponseGrok {
	var b strings.Builder
	var appels []appelOutil
	for _, bloc := range msg.Content {
		switch t := bloc.AsAny().(type) {
		case anthropic.BetaTextBlock:
			b.WriteString(t.Text)
		case anthropic.BetaToolUseBlock:
			appels = append(appels, appelOutil{ID: t.ID, Nom: t.Name, Arguments: t.JSON.Input.Raw()})
		}
	}
	u := msg.Usage
	return &reponseGrok{
		Modele:     string(msg.Model),
		Texte:      strings.TrimSpace(b.String()),
		Appels:     appels,
		Entree:     u.InputTokens,
		Cache:      u.CacheReadInputTokens,
		CacheEcrit: u.CacheCreationInputTokens,
		Sortie:     u.OutputTokens,
		Recherches: u.ServerToolUse.WebSearchRequests,
		Refus:      msg.StopReason == anthropic.BetaStopReasonRefusal || msg.StopReason == anthropic.BetaStopReasonPauseTurn,
		Suite:      msg,
	}
}

// erreurClaude: a short, readable reason (never the key).
func erreurClaude(err error) error {
	var e *anthropic.Error
	if errors.As(err, &e) {
		switch {
		case e.StatusCode == 401 || e.StatusCode == 403:
			return errors.New("Anthropic refuse la clé Claude (Réglages > Serveur Jasette)")
		case e.StatusCode == 429:
			return errors.New("trop de demandes à Claude pour l'instant")
		case e.StatusCode == 400 && strings.Contains(strings.ToLower(e.Error()), "credit"):
			return errors.New("plus de crédit sur le compte de l'API Claude")
		}
		return fmt.Errorf("Claude : erreur %d", e.StatusCode)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("Claude n'a pas répondu à temps")
	}
	return errors.New("Claude est injoignable")
}
