package main

// messagix decoding warnings (zerolog global log): hundreds per
// startup ("Failed to set int64" when Meta adds a column to a table,
// "Skipping dependency…" for procedures messagix doesn't know).
// They say nothing new from one time to the next: we count them,
// and a single summary line replaces them.

import (
	"encoding/json"
	"io"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/rs/zerolog"
	zlog "github.com/rs/zerolog/log"
)

var bruitMessagix = map[string]bool{
	"Failed to set int64":                        true,
	"Failed to set string":                       true,
	"Failed to set bool":                         true,
	"Failed to set int":                          true,
	"Failed to set float64":                      true,
	"Unknown dependency in sp":                   true,
	"Skipping dependency with no reference":      true,
	"Skipping dependency with unrecognized type": true,
	"Struct has more fields than the data slice": true,
}

// filtreBruit passes the rest of the global log through unchanged.
type filtreBruit struct {
	sortie io.Writer
	mu     sync.Mutex
	// "table.field" (or the procedure) -> count, since the last summary.
	comptes map[string]int
	total   int
}

func (f *filtreBruit) Write(b []byte) (int, error) {
	var ligne struct {
		Message    string `json:"message"`
		Struct     string `json:"struct_name"`
		Champ      string `json:"field_name"`
		Index      *int   `json:"field_index"`
		Reference  string `json:"reference_name"`
		Dependance string `json:"dependency"`
	}
	if json.Unmarshal(b, &ligne) == nil && bruitMessagix[ligne.Message] {
		cle := ligne.Message
		switch {
		case ligne.Struct != "" && ligne.Champ != "":
			cle = ligne.Struct + "." + ligne.Champ
		case ligne.Struct != "":
			cle = ligne.Struct
		case ligne.Reference != "":
			cle = "procédure inconnue"
		case ligne.Dependance != "":
			cle = "dépendance inconnue"
		}
		f.mu.Lock()
		f.comptes[cle]++
		f.total++
		f.mu.Unlock()
		return len(b), nil
	}
	return f.sortie.Write(b)
}

// The summary since the last call: total, and the five most frequent keys.
func (f *filtreBruit) resume() (int, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	total, comptes := f.total, f.comptes
	f.total, f.comptes = 0, map[string]int{}
	cles := slices.Collect(maps.Keys(comptes))
	slices.SortFunc(cles, func(a, b string) int {
		if comptes[a] != comptes[b] {
			return comptes[b] - comptes[a]
		}
		return strings.Compare(a, b)
	})
	var parts []string
	for i, k := range cles {
		if i == 5 {
			parts = append(parts, "…")
			break
		}
		parts = append(parts, k+"×"+itoa(comptes[k]))
	}
	return total, strings.Join(parts, ", ")
}

func itoa(n int) string { return idStr(int64(n)) }

var bruit *filtreBruit

// Hooks the filter onto the global log (messagix's).
func filtrerBruitMessagix(sortie io.Writer) {
	bruit = &filtreBruit{sortie: sortie, comptes: map[string]int{}}
	zlog.Logger = zerolog.New(bruit).With().Timestamp().Logger()
}

func (p *Pont) resumeAvertissements() {
	if bruit == nil {
		return
	}
	if n, detail := bruit.resume(); n > 0 {
		log.Info().Int("tus", n).Str("principaux", detail).Msg("avertissements de décodage messagix")
	}
}
