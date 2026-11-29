package main

import (
	"errors"
	"fmt"
	"strings"
)

// The shared rules for « create_group » (same file in every bridge
// that can create a group): cleaned-up members, default name.

// A group created by Jasette has at most this many people (plus me).
const maxMembresGroupe = 50

// membresGroupe: the requested identifiers, without spaces or duplicates, in
// order. A group brings together at least two other people (with only one,
// it is an ordinary conversation: command « new »).
func membresGroupe(brut []string) ([]string, error) {
	vus := map[string]bool{}
	out := []string{}
	for _, m := range brut {
		m = strings.TrimSpace(m)
		if m == "" || vus[m] {
			continue
		}
		vus[m] = true
		out = append(out, m)
	}
	if len(out) < 2 {
		return nil, errors.New("un groupe demande au moins deux personnes")
	}
	if len(out) > maxMembresGroupe {
		return nil, fmt.Errorf("un groupe compte au plus %d personnes", maxMembresGroupe)
	}
	return out, nil
}

// nomGroupe: the chosen name, otherwise the members' names (« Ana, Bob, Cy »),
// cut to max characters (0: no limit) for services that require a name.
func nomGroupe(nom string, noms []string, max int) string {
	nom = strings.Join(strings.Fields(nom), " ")
	if nom == "" {
		parts := []string{}
		for _, n := range noms {
			if n = strings.TrimSpace(n); n != "" {
				parts = append(parts, n)
			}
		}
		nom = strings.Join(parts, ", ")
	}
	if r := []rune(nom); max > 0 && len(r) > max {
		nom = strings.TrimSpace(string(r[:max-1])) + "…"
	}
	return nom
}
