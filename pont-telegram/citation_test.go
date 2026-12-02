package main

import "testing"

func TestReplyQuoteLine(t *testing.T) {
	r := &msgRow{Body: "oui"}
	setReply(r, "u1:5", "", "avant")
	if r.Text != "↪ « avant »\noui" {
		t.Fatalf("unknown author: %q", r.Text)
	}
	// An edit whose original has left the cache keeps the quote.
	old := &msgRow{Message: Message{ReplyTo: "u1:5", ReplyText: "Vous : avant"}}
	n := &msgRow{Message: Message{ReplyTo: "u1:5", Text: "oui !"}, Body: "oui !"}
	mergeOld(n, old)
	if n.Text != "↪ Vous : avant\noui !" || n.ReplyText != "Vous : avant" {
		t.Fatalf("edit: %q", n.Text)
	}
}
