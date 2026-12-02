package main

import "testing"

func TestCiteDe(t *testing.T) {
	nom := func(string) string { return "u/ana" }
	old := Message{Text: "↪ Vous : avant\nla  réponse", ReplyText: "Vous : avant", SenderID: "@t2_a:reddit.com"}
	if got := citeDe(old, nom); got != "u/ana : la réponse" {
		t.Fatalf("got %q", got)
	}
	if got := citeDe(Message{FromMe: true, Attachments: []Attachment{{Mime: "image/png"}}}, nom); got != "Vous : 📷 Photo" {
		t.Fatalf("attachment: %q", got)
	}
}
