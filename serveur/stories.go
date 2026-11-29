// Contacts' stories (PROTOCOLE.md, §5.15): a ring around the
// avatar of a contact who has an active Instagram or Facebook story.
//
// The `stories` setting (shared mark, false by default) is passed to the
// Instagram and Messenger bridges like notes_contacts: JASETTE_STORIES=1|0 at
// startup, then the `stories` command. The server keeps each bridge's last
// `stories` list to replay it, and forgets it when the setting is
// disabled. The `stories_ouvertes` mark remembers, per conversation, the time
// of the most recent story opened from Jasette (the ring then disappears,
// on all devices, until a more recent story): nothing is ever
// marked « vu » (seen) at Meta.
package main

import (
	"encoding/json"
	"errors"
	"time"
	"unicode/utf8"
)

// The bridges that read stories.
var servicesStories = []string{"instagram", "messenger"}

func envStories(on bool) string {
	if on {
		return "JASETTE_STORIES=1"
	}
	return "JASETTE_STORIES=0"
}

func lisStories(svc string) bool {
	for _, s := range servicesStories {
		if s == svc {
			return true
		}
	}
	return false
}

// storiesChange: the `stories` mark just changed. The bridges receive
// the command (without restarting); when disabled, the kept lists are
// forgotten. Call under s.mu.
func (s *Serveur) storiesChange(on bool) {
	for _, svc := range servicesStories {
		p := s.ponts[svc]
		if p == nil {
			continue
		}
		if !on {
			p.stories = nil
		}
		cmd, _ := json.Marshal(map[string]any{"cmd": "stories", "on": on})
		go func() {
			if err := p.envoyer(cmd); err != nil && !errors.Is(err, errPontArrete) {
				logf("[%s] stories : %v", p.svc, err)
			}
		}()
	}
}

const (
	// A story lasts 24 h: beyond 48 h, the entry is useless.
	storiesOuvertesDuree = 48 * time.Hour
	storiesOuvertesMax   = 2000
)

// nettoyerStoriesOuvertes: clean ids, positive times, nothing expired
// (purged on every write), bounded (the most recent remain).
func nettoyerStoriesOuvertes(m map[string]int64) map[string]int64 {
	limite := time.Now().Add(-storiesOuvertesDuree).UnixMilli()
	r := make(map[string]int64, len(m))
	for id, t := range m {
		if id == "" || len(id) > tailleIdMax || !utf8.ValidString(id) || t <= limite {
			continue
		}
		r[id] = t
	}
	for len(r) > storiesOuvertesMax {
		var plusVieux string
		for id, t := range r {
			if plusVieux == "" || t < r[plusVieux] || (t == r[plusVieux] && id < plusVieux) {
				plusVieux = id
			}
		}
		delete(r, plusVieux)
	}
	return r
}

// unirStoriesOuvertes: the most recent time from either side. An entry
// is never removed by a client (only by the purge): opening a
// story on one device cannot be undone by another lagging one.
func unirStoriesOuvertes(a, b map[string]int64) map[string]int64 {
	r := make(map[string]int64, len(a)+len(b))
	for id, t := range b {
		r[id] = t
	}
	for id, t := range a {
		if t > r[id] {
			r[id] = t
		}
	}
	return nettoyerStoriesOuvertes(r)
}

func egalesStoriesOuvertes(a, b map[string]int64) bool {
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

// lireStoriesOuvertes: absent, null or malformed: nothing (false).
func lireStoriesOuvertes(brute json.RawMessage) (map[string]int64, bool) {
	if len(brute) == 0 || string(brute) == "null" {
		return nil, false
	}
	var m map[string]int64
	if json.Unmarshal(brute, &m) != nil {
		return nil, false
	}
	return nettoyerStoriesOuvertes(m), true
}
