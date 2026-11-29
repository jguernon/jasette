// The person card: the `personnes` and `personnes_refus` marks
// (PROTOCOLE.md, §5.5, « Règle des personnes »).
//
// A person manually links one-to-one conversations from different
// services (« Mon Amour » on Google, « Stephanie Legendre » on
// Messenger). Automatic matching (same number, similar name) happens
// on the clients, without asking the services anything: the server keeps
// only the hand-picked links and the refusals (« Pas la même personne »).
package main

import (
	"encoding/json"
	"unicode/utf8"
)

const (
	personnesMax      = 2000 // max people
	convsParPersonne  = 32   // max conversations per person
	tailleIdPersonne  = 64   // max bytes per person id
	personnesRefusMax = 5000 // max refusals
)

// Personne: conversations (prefixed ids, like the other marks) that
// are the same person. Principal (optional): the conversation whose name
// is the person's; one of Convs, otherwise ignored.
type Personne struct {
	ID        string   `json:"id"`
	Convs     []string `json:"convs"`
	Principal string   `json:"principal,omitempty"`
}

// idValide: a clean conversation id (non-empty, UTF-8, bounded).
func idValide(id string) bool {
	return id != "" && len(id) <= tailleIdMax && utf8.ValidString(id)
}

// nettoyerPersonnes: never nil; unique, bounded person ids;
// each conversation in a single person (the first that names it);
// at most 32 conversations per person; a person with fewer than two
// conversations links nothing and disappears; Principal only if it is
// one of its conversations.
func nettoyerPersonnes(l []Personne) []Personne {
	r := make([]Personne, 0, len(l))
	idsVus := map[string]bool{}
	convsVues := map[string]bool{}
	for _, p := range l {
		if p.ID == "" || len(p.ID) > tailleIdPersonne || !utf8.ValidString(p.ID) || idsVus[p.ID] {
			continue
		}
		convs := make([]string, 0, len(p.Convs))
		ici := map[string]bool{}
		for _, id := range p.Convs {
			if !idValide(id) || convsVues[id] || ici[id] {
				continue
			}
			ici[id] = true
			if len(convs) >= convsParPersonne {
				break
			}
			convs = append(convs, id)
		}
		if len(convs) < 2 {
			continue
		}
		for _, id := range convs {
			convsVues[id] = true
		}
		idsVus[p.ID] = true
		principal := ""
		for _, id := range convs {
			if id == p.Principal {
				principal = id
			}
		}
		r = append(r, Personne{ID: p.ID, Convs: convs, Principal: principal})
		if len(r) >= personnesMax {
			break
		}
	}
	return r
}

// nettoyerRefus: pairs of two different conversations, sorted
// (smallest first), no duplicates, bounded. Never nil.
func nettoyerRefus(l [][]string) [][]string {
	r := make([][]string, 0, len(l))
	vus := map[[2]string]bool{}
	for _, p := range l {
		if len(p) != 2 || !idValide(p[0]) || !idValide(p[1]) || p[0] == p[1] {
			continue
		}
		a, b := p[0], p[1]
		if b < a {
			a, b = b, a
		}
		if vus[[2]string{a, b}] {
			continue
		}
		vus[[2]string{a, b}] = true
		r = append(r, []string{a, b})
		if len(r) >= personnesRefusMax {
			break
		}
	}
	return r
}

// lirePersonnes: the value of `personnes` in a frame, leniently (a
// malformed element is skipped, not the whole frame). False if it is absent
// or null (nothing changes) or not a list.
func lirePersonnes(brute json.RawMessage) ([]Personne, bool) {
	if len(brute) == 0 || string(brute) == "null" {
		return nil, false
	}
	var elems []json.RawMessage
	if json.Unmarshal(brute, &elems) != nil {
		return nil, false
	}
	r := make([]Personne, 0, len(elems))
	for _, e := range elems {
		var p struct {
			ID        string            `json:"id"`
			Convs     []json.RawMessage `json:"convs"`
			Principal json.RawMessage   `json:"principal"`
		}
		if json.Unmarshal(e, &p) != nil {
			continue
		}
		var convs []string
		for _, c := range p.Convs {
			var s string
			if json.Unmarshal(c, &s) == nil {
				convs = append(convs, s)
			}
		}
		var principal string
		_ = json.Unmarshal(p.Principal, &principal)
		r = append(r, Personne{ID: p.ID, Convs: convs, Principal: principal})
	}
	return nettoyerPersonnes(r), true
}

// lireRefus: the value of `personnes_refus` in a frame, with the same
// leniency. False if absent, null or not a list.
func lireRefus(brute json.RawMessage) ([][]string, bool) {
	if len(brute) == 0 || string(brute) == "null" {
		return nil, false
	}
	var elems []json.RawMessage
	if json.Unmarshal(brute, &elems) != nil {
		return nil, false
	}
	r := make([][]string, 0, len(elems))
	for _, e := range elems {
		var p []string
		if json.Unmarshal(e, &p) == nil {
			r = append(r, p)
		}
	}
	return nettoyerRefus(r), true
}

func egalesPersonnes(a, b []Personne) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Principal != b[i].Principal || !egales(a[i].Convs, b[i].Convs) {
			return false
		}
	}
	return true
}

func egalesRefus(a, b [][]string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !egales(a[i], b[i]) {
			return false
		}
	}
	return true
}

// unirPersonnes: the people of `dabord` as they are (same id: the one
// from `dabord` wins, whole), then those of `ensuite` it lacks, minus
// the conversations `dabord` already links elsewhere (a conversation belongs
// to only one person). A person left with fewer than two conversations drops.
func unirPersonnes(dabord, ensuite []Personne) []Personne {
	r := append([]Personne{}, dabord...)
	ids := map[string]bool{}
	convs := map[string]bool{}
	for _, p := range dabord {
		ids[p.ID] = true
		for _, c := range p.Convs {
			convs[c] = true
		}
	}
	for _, p := range ensuite {
		if ids[p.ID] {
			continue
		}
		reste := make([]string, 0, len(p.Convs))
		for _, c := range p.Convs {
			if !convs[c] {
				reste = append(reste, c)
			}
		}
		r = append(r, Personne{ID: p.ID, Convs: reste, Principal: p.Principal})
	}
	return nettoyerPersonnes(r)
}

// unirRefus: the refusals of `dabord`, then those of `ensuite` it lacks.
func unirRefus(dabord, ensuite [][]string) [][]string {
	return nettoyerRefus(append(append([][]string{}, dabord...), ensuite...))
}
