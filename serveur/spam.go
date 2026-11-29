// Per-conversation spam (mark `spam`, PROTOCOLE.md §5.5): {conversation
// id: time (ms since the epoch) of marking}. A conversation in
// spam leaves the clients' inbox and never notifies again;
// it goes to the Spam folder (Réglages). The server only
// keeps and shares it: it sends no notification and touches
// no conversation.
package main

import (
	"encoding/json"
	"sort"
	"unicode/utf8"
)

// spamMax: at most this many spam conversations (the most recently
// marked remain).
const spamMax = 5000

// nettoyerSpam: clean ids, positive or zero times, bounded. Never nil.
func nettoyerSpam(m map[string]int64) map[string]int64 {
	r := make(map[string]int64, len(m))
	for id, t := range m {
		if id == "" || len(id) > tailleIdMax || !utf8.ValidString(id) || t < 0 {
			continue
		}
		r[id] = t
	}
	if len(r) > spamMax {
		ids := make([]string, 0, len(r))
		for id := range r {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool {
			if r[ids[i]] != r[ids[j]] {
				return r[ids[i]] > r[ids[j]]
			}
			return ids[i] < ids[j]
		})
		for _, id := range ids[spamMax:] {
			delete(r, id)
		}
	}
	return r
}

// unirSpam: the entries of `dabord` win, `ensuite` adds the missing
// ids. Only used for a lagging client.
func unirSpam(dabord, ensuite map[string]int64) map[string]int64 {
	r := make(map[string]int64, len(dabord)+len(ensuite))
	for id, t := range ensuite {
		r[id] = t
	}
	for id, t := range dabord {
		r[id] = t
	}
	return nettoyerSpam(r)
}

func egalesSpam(a, b map[string]int64) bool {
	return egalesSourdine(a, b)
}

// lireSpam: absent, null or malformed: nothing (false).
func lireSpam(brute json.RawMessage) (map[string]int64, bool) {
	if len(brute) == 0 || string(brute) == "null" {
		return nil, false
	}
	var m map[string]int64
	if json.Unmarshal(brute, &m) != nil {
		return nil, false
	}
	return nettoyerSpam(m), true
}
