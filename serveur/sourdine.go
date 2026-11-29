// Per-conversation mute (mark `sourdine`, PROTOCOLE.md §5.5):
// {conversation id: expiry in ms since the epoch, 0 = until the
// user unmutes}. It only silences the clients' system notifications
// (no banner, no notification sound, no vibration);
// the server itself sends no notification: it only
// keeps, prunes and shares it.
package main

import (
	"encoding/json"
	"sort"
	"time"
	"unicode/utf8"
)

// sourdineMax: at most this many muted conversations (the furthest
// expiries remain, « jusqu'à réactivation » (until unmuted) first).
const sourdineMax = 5000

// nettoyerSourdine: clean ids, positive or zero expiries, nothing
// expired (pruned on every write, on load and on every send),
// bounded. Never nil.
func nettoyerSourdine(m map[string]int64) map[string]int64 {
	return nettoyerSourdineA(m, time.Now().UnixMilli())
}

func nettoyerSourdineA(m map[string]int64, maintenant int64) map[string]int64 {
	r := make(map[string]int64, len(m))
	for id, t := range m {
		if id == "" || len(id) > tailleIdMax || !utf8.ValidString(id) || t < 0 || (t > 0 && t <= maintenant) {
			continue
		}
		r[id] = t
	}
	if len(r) > sourdineMax {
		ids := make([]string, 0, len(r))
		for id := range r {
			ids = append(ids, id)
		}
		// « Jusqu'à réactivation » (0) first, then the furthest.
		cle := func(t int64) int64 {
			if t == 0 {
				return 1<<63 - 1
			}
			return t
		}
		sort.Slice(ids, func(i, j int) bool {
			a, b := cle(r[ids[i]]), cle(r[ids[j]])
			if a != b {
				return a > b
			}
			return ids[i] < ids[j]
		})
		for _, id := range ids[sourdineMax:] {
			delete(r, id)
		}
	}
	return r
}

// unirSourdine: the entries of `dabord` win, `ensuite` adds the missing
// ids (like moods). Only used for a lagging client.
func unirSourdine(dabord, ensuite map[string]int64) map[string]int64 {
	r := make(map[string]int64, len(dabord)+len(ensuite))
	for id, t := range ensuite {
		r[id] = t
	}
	for id, t := range dabord {
		r[id] = t
	}
	return nettoyerSourdine(r)
}

func egalesSourdine(a, b map[string]int64) bool {
	if len(a) != len(b) {
		return false
	}
	for id, t := range a {
		if v, ok := b[id]; !ok || v != t {
			return false
		}
	}
	return true
}

// lireSourdine: absent, null or malformed: nothing (false).
func lireSourdine(brute json.RawMessage) (map[string]int64, bool) {
	if len(brute) == 0 || string(brute) == "null" {
		return nil, false
	}
	var m map[string]int64
	if json.Unmarshal(brute, &m) != nil {
		return nil, false
	}
	return nettoyerSourdine(m), true
}

// enSourdine: is conversation `id` muted at `maintenant` (ms)?
func enSourdine(m map[string]int64, id string, maintenant int64) bool {
	t, ok := m[id]
	return ok && (t == 0 || t > maintenant)
}
