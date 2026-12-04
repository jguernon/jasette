package main

// The cost of each call to Claude, kept to follow what the AI features cost.
// One JSON line per call in <data>/serveur/ia-couts.jsonl (tokens and an
// estimate in US dollars, never any message content); `jasette-serveur
// -couts` sums it by day.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

// Prices in US dollars per million tokens (Anthropic list prices, Dec. 2026).
// Cache writes (5-minute) cost 1.25 × input; a web search costs $0.01.
type prixModele struct{ entree, sortie, cacheLu float64 }

var prixModeles = map[string]prixModele{
	"claude-opus-5-5":   {4, 20, 0.20},
	"claude-sonnet-5-5": {2, 10, 0.10},
	"claude-opus-5":     {5, 25, 0.50},
	"claude-sonnet-5":   {2, 10, 0.20},
	"claude-opus-4-8":   {5, 25, 0.50},
}

const prixRechercheWeb = 0.01

type LigneCout struct {
	Quand      string  `json:"quand"`
	Genre      string  `json:"genre"` // analyse, brouillon, resume, provenance
	Modele     string  `json:"modele"`
	Entree     int64   `json:"entree"`
	CacheEcrit int64   `json:"cache_ecrit,omitempty"`
	CacheLu    int64   `json:"cache_lu,omitempty"`
	Sortie     int64   `json:"sortie"`
	Recherches int64   `json:"recherches,omitempty"`
	Dollars    float64 `json:"dollars"`
}

var coutsMu sync.Mutex

func coutsPath() string { return filepath.Join(serveurDir(), "ia-couts.jsonl") }

func estimerCout(modele string, u anthropic.BetaUsage) float64 {
	p, ok := prixModeles[modele]
	if !ok {
		// An unknown model (a fallback, a new name): counted at Opus 5.5's price.
		p = prixModeles["claude-opus-5-5"]
	}
	d := float64(u.InputTokens)*p.entree + float64(u.CacheCreationInputTokens)*p.entree*1.25 +
		float64(u.CacheReadInputTokens)*p.cacheLu + float64(u.OutputTokens)*p.sortie
	return d/1e6 + float64(u.ServerToolUse.WebSearchRequests)*prixRechercheWeb
}

// noterCout: one line for one response (each round of a tool loop counts).
func noterCout(genre string, resp *anthropic.BetaMessage) {
	if resp == nil {
		return
	}
	u := resp.Usage
	l := LigneCout{
		Quand:      time.Now().Format(time.RFC3339),
		Genre:      genre,
		Modele:     string(resp.Model),
		Entree:     u.InputTokens,
		CacheEcrit: u.CacheCreationInputTokens,
		CacheLu:    u.CacheReadInputTokens,
		Sortie:     u.OutputTokens,
		Recherches: u.ServerToolUse.WebSearchRequests,
	}
	l.Dollars = estimerCout(l.Modele, u)
	b, _ := json.Marshal(l)
	coutsMu.Lock()
	defer coutsMu.Unlock()
	f, err := os.OpenFile(coutsPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		logf("contexte : coûts non notés : %v", err)
		return
	}
	defer f.Close()
	f.Write(append(b, '\n'))
}

// cmdCouts: the totals by day (local time), by kind and by model.
func cmdCouts() int {
	f, err := os.Open(coutsPath())
	if err != nil {
		fmt.Println("Aucun coût noté pour l'instant (" + coutsPath() + ").")
		return 0
	}
	defer f.Close()
	type total struct {
		appels  int
		dollars float64
	}
	jours := map[string]map[string]*total{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var l LigneCout
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		t, err := time.Parse(time.RFC3339, l.Quand)
		if err != nil {
			continue
		}
		jour := t.Local().Format("2006-01-02")
		if jours[jour] == nil {
			jours[jour] = map[string]*total{}
		}
		cle := l.Genre + " (" + strings.TrimPrefix(l.Modele, "claude-") + ")"
		if jours[jour][cle] == nil {
			jours[jour][cle] = &total{}
		}
		jours[jour][cle].appels++
		jours[jour][cle].dollars += l.Dollars
	}
	var liste []string
	for j := range jours {
		liste = append(liste, j)
	}
	sort.Strings(liste)
	for _, j := range liste {
		var cles []string
		somme := 0.0
		for c, t := range jours[j] {
			cles = append(cles, c)
			somme += t.dollars
		}
		sort.Strings(cles)
		fmt.Printf("%s  %7.2f $\n", j, somme)
		for _, c := range cles {
			fmt.Printf("    %-32s %4d appel(s)  %7.3f $\n", c, jours[j][c].appels, jours[j][c].dollars)
		}
	}
	return 0
}
