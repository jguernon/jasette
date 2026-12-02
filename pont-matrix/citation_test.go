package main

import "testing"

func TestCitations(t *testing.T) {
	nom := func(uid string) string { return map[string]string{"@bob:hs.test": "Bob"}[uid] }
	// A stored reply quoted in turn: its own quote line doesn't come along.
	old := Message{ID: "$a", Text: "↪ Vous : avant\nla  suite\nici", ReplyText: "Vous : avant", Sender: "Bob", SenderID: "@bob:hs.test"}
	if got := citeDe(old, nom); got != "Bob : la suite ici" {
		t.Fatalf("citeDe: %q", got)
	}
	if got := citeDe(Message{FromMe: true, Attachments: []Attachment{{Mime: "image/png"}}}, nom); got != "Vous : 📷 Photo" {
		t.Fatalf("attachment: %q", got)
	}
	// The fallback, when the quoted event isn't in memory.
	if got := citationRepli("> <@bob:hs.test> on se voit ?\n> demain\n\noui", "@jo:hs.test", nom); got != "Bob : on se voit ? demain" {
		t.Fatalf("fallback: %q", got)
	}
	if got := citationRepli("> <@jo:hs.test> moi\n\noui", "@jo:hs.test", nom); got != "Vous : moi" {
		t.Fatalf("fallback, mine: %q", got)
	}
	if got := citationRepli("> cité\n\nnon", "@jo:hs.test", nom); got != "« cité »" {
		t.Fatalf("fallback, no author: %q", got)
	}
	if citationRepli("oui", "@jo:hs.test", nom) != "" {
		t.Fatal("no fallback")
	}
}
