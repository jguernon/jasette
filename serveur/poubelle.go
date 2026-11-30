// The trash (mark `poubelle`, PROTOCOLE.md §5.5): {conversation id: time
// (ms since the epoch)}. A positive time: « Effacer » put the conversation
// in the trash at that moment; it leaves the clients' inbox, no longer
// notifies, and is listed in Réglages > Poubelle, from where it can be put
// back. A negative time: the trash was emptied (« Vider »), same moment;
// listed nowhere. Either way, the clients hide the conversation only while
// its last message is not newer than that moment: a new message brings it
// back (unlike spam). The server only keeps and shares the mark: nothing is
// deleted at the service, and no conversation is touched.
package main

import (
	"encoding/json"
	"sort"
	"unicode/utf8"
)

// poubelleMax: at most this many entries (the most recent remain).
const poubelleMax = 5000

func absolu(t int64) int64 {
	if t < 0 {
		return -t
	}
	return t
}

// nettoyerPoubelle: clean ids, no zero time, bounded. Never nil.
func nettoyerPoubelle(m map[string]int64) map[string]int64 {
	r := make(map[string]int64, len(m))
	for id, t := range m {
		if id == "" || len(id) > tailleIdMax || !utf8.ValidString(id) || t == 0 || t == -t {
			continue
		}
		r[id] = t
	}
	if len(r) > poubelleMax {
		ids := make([]string, 0, len(r))
		for id := range r {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool {
			if a, b := absolu(r[ids[i]]), absolu(r[ids[j]]); a != b {
				return a > b
			}
			return ids[i] < ids[j]
		})
		for _, id := range ids[poubelleMax:] {
			delete(r, id)
		}
	}
	return r
}

// unirPoubelle: the entries of `dabord` win, `ensuite` adds the missing
// ids. Only used for a lagging client.
func unirPoubelle(dabord, ensuite map[string]int64) map[string]int64 {
	r := make(map[string]int64, len(dabord)+len(ensuite))
	for id, t := range ensuite {
		r[id] = t
	}
	for id, t := range dabord {
		r[id] = t
	}
	return nettoyerPoubelle(r)
}

func egalesPoubelle(a, b map[string]int64) bool {
	return egalesSourdine(a, b)
}

// lirePoubelle: absent, null or malformed: nothing (false).
func lirePoubelle(brute json.RawMessage) (map[string]int64, bool) {
	if len(brute) == 0 || string(brute) == "null" {
		return nil, false
	}
	var m map[string]int64
	if json.Unmarshal(brute, &m) != nil {
		return nil, false
	}
	return nettoyerPoubelle(m), true
}
