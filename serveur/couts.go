package main

// The cost of each call to Claude, Grok, ChatGPT or Gemini, kept to follow what the AI features cost.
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
)

// Prices in US dollars per million tokens (list prices of Anthropic, xAI,
// OpenAI and Google, Dec. 2026; Gemini 3.8 and 4 prices change in January).
// A cached input token is billed as a normal input token: the models page
// gives one input price. Older Claude lines stay so a log from before the
// switch still adds up.
type prixModele struct{ entree, sortie, cacheLu float64 }

var prixModeles = map[string]prixModele{
	"grok-4.7":          {2, 6, 2},
	"gpt-6.2-sol":       {2, 10, 0.10},
	"gpt-6.3-astra":     {8, 40, 0.40},
	"gemini-4-hydrogen": {1.50, 7.50, 0.075},
	"gemini-4-carbon":   {4, 20, 0.20},
	"claude-opus-5-5":   {4, 20, 0.20},
	"claude-sonnet-5-5": {2, 10, 0.10},
	"claude-opus-5":     {5, 25, 0.50},
	"claude-sonnet-5":   {2, 10, 0.20},
	"claude-opus-4-8":   {5, 25, 0.50},
}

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

func estimerCout(modele string, entree, cacheEcrit, cacheLu, sortie int64) float64 {
	p, ok := prixModeles[modele]
	for nom, prix := range prixModeles {
		// A dated version (gemini-4-hydrogen-001) costs what its model costs.
		if !ok && strings.HasPrefix(modele, nom+"-") {
			p, ok = prix, true
		}
	}
	if !ok {
		switch {
		case strings.HasPrefix(modele, "claude-"):
			p = prixModeles["claude-opus-5-5"]
		case strings.HasPrefix(modele, "gpt-"):
			p = prixModeles["gpt-6.3-astra"]
		case strings.HasPrefix(modele, "gemini-"):
			p = prixModeles["gemini-4-carbon"]
		default:
			p = prixModeles[modeleGrok]
		}
	}
	frais := entree - cacheLu
	if frais < 0 {
		frais = 0
	}
	d := float64(frais)*p.entree + float64(cacheEcrit)*p.entree*1.25 + float64(cacheLu)*p.cacheLu + float64(sortie)*p.sortie
	return d / 1e6
}

// noterCout: one line for one response (each round of a tool loop counts).
func noterCout(genre string, resp *reponseGrok) {
	if resp == nil {
		return
	}
	l := LigneCout{
		Quand:      time.Now().Format(time.RFC3339),
		Genre:      genre,
		Modele:     resp.Modele,
		Entree:     resp.Entree,
		CacheEcrit: resp.CacheEcrit,
		CacheLu:    resp.Cache,
		Sortie:     resp.Sortie,
		Recherches: resp.Recherches,
	}
	l.Dollars = estimerCout(l.Modele, l.Entree, l.CacheEcrit, l.CacheLu, l.Sortie)
	if strings.HasPrefix(l.Modele, "claude-") {
		l.Dollars += float64(l.Recherches) * 0.01
	}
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
