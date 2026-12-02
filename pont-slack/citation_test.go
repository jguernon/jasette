package main

import (
	"context"
	"testing"
)

// An edited thread reply whose root has left memory keeps its quote.
func TestCiterGardeLaCitation(t *testing.T) {
	p := newPont(context.Background())
	p.remember(Message{ID: "2.0", Conv: "T:C", ReplyTo: "1.0", ReplyText: "Alice : la question", Text: "↪ Alice : la question\nla réponse"})
	m := Message{ID: "2.0", Conv: "T:C", ReplyTo: "1.0", Text: "la réponse corrigée"}
	p.citerDepuis(&m)
	if m.Text != "↪ Alice : la question\nla réponse corrigée" {
		t.Fatalf("got %q", m.Text)
	}
	// Root unknown, nothing known before: the generic line.
	n := Message{ID: "3.0", Conv: "T:C", ReplyTo: "1.0", Text: "x"}
	p.citerDepuis(&n)
	if n.Text != "↪ Fil de discussion\nx" {
		t.Fatalf("got %q", n.Text)
	}
}
