package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// Exercises the common server path without authenticating or sending any
// destructive command to a live service. This does not test vendor delivery.
func TestDeletionFanout(t *testing.T) {
	for _, svc := range ordreServices {
		t.Run(svc, func(t *testing.T) {
			s := &Serveur{clients: map[*Client]struct{}{}}
			for range 2 {
				s.clients[&Client{srv: s, evs: make(chan []byte, 8)}] = struct{}{}
			}
			p := &Pont{svc: svc, srv: s, cache: cacheEssai(t)}
			p.cache.page([]byte(`{"conv":"a","items":[{"id":"1","conv":"a","text":"sensitive","time":10}]}`))
			p.cache.page([]byte(`{"conv":"b","items":[{"id":"1","conv":"b","text":"keep","time":11}]}`))
			p.recu([]byte(`{"ev":"message","item":{"conv":"a","id":"1","time":10,"system":"deleted","text":"sensitive","media":"sensitive"}}`))
			p.recu([]byte(`{"ev":"message","item":{"conv":"a","id":"1","time":10,"text":"sensitive"}}`))
			p.recu([]byte(`{"ev":"deleted","conv":"a"}`))
			for client := range s.clients {
				if len(client.evs) != 3 {
					t.Fatalf("unexpected event count %d", len(client.evs))
				}
				for _, want := range []string{"message", "message", "deleted"} {
					b := <-client.evs
					var frame struct {
						Svc string
						Ev  struct {
							Ev, Conv string
							Item     teteMsg
						}
					}
					if json.Unmarshal(b, &frame) != nil || frame.Svc != svc || frame.Ev.Ev != want || strings.Contains(string(b), "sensitive") {
						t.Fatal(string(b))
					}
					if want == "message" && (frame.Ev.Item.System != "deleted" || frame.Ev.Item.ID != "1" || frame.Ev.Item.Conv != "a") {
						t.Fatal(string(b))
					}
					if want == "deleted" && frame.Ev.Conv != "a" {
						t.Fatal(string(b))
					}
				}
			}
			if p.cache.reponse("a", 10) != nil || !strings.Contains(string(p.cache.reponse("b", 10)), "keep") {
				t.Fatal("incorrect conversation scope")
			}
		})
	}
}
