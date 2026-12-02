package main

import "testing"

func TestCitation(t *testing.T) {
	if got := ligneCitation("", "a\n  b"); got != "« a b »" {
		t.Fatalf("no author: %q", got)
	}
	// My send's echo, replying to a reply: without its own quote line.
	o := &Message{Text: "↪ Vous : avant\nla réponse", ReplyText: "Vous : avant", Sender: "Bob B"}
	if got := citeDe(o); got != "Bob B : la réponse" {
		t.Fatalf("got %q", got)
	}
	if got := citeDe(&Message{FromMe: true, corps: "le mien"}); got != "Vous : le mien" {
		t.Fatalf("mine: %q", got)
	}
}
