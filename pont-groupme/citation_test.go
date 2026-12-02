package main

import (
	"context"
	"testing"
)

// An update of a reply whose quoted message has left memory keeps its quote.
func TestCiterDansGardeLaCitation(t *testing.T) {
	p := newPont(context.Background())
	p.remember(Message{ID: "m2", Conv: "1", ReplyTo: "m1", ReplyText: "Vous : samedi ?", ReplyToMe: true, Text: "↪ Vous : samedi ?\noui"})
	m := Message{ID: "m2", Conv: "1", ReplyTo: "m1", Text: "oui"}
	p.citerDans(&m, "1")
	if m.Text != "↪ Vous : samedi ?\noui" || !m.ReplyToMe {
		t.Fatalf("got %+v", m)
	}
	// Quoted message without a known author: « text ».
	q := Message{ReplyTo: "m1", Text: "ok"}
	citer(&q, &Message{ID: "m1", Text: "salut"})
	if q.Text != "↪ « salut »\nok" {
		t.Fatalf("got %q", q.Text)
	}
}
