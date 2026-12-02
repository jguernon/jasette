package main

import "testing"

// A reply to my own message: « Vous », and the quoted reply's own quote
// line doesn't come along.
func TestReplyQuoteLine(t *testing.T) {
	r := &msgRow{Body: "oui"}
	setReply(r, "A1", meLabel, snippet("↪ Ana : avant\nma photo", nil))
	if r.Text != "↪ Vous : ma photo\noui" || r.ReplyText != "Vous : ma photo" {
		t.Fatalf("got %q / %q", r.Text, r.ReplyText)
	}
	if got := snippet("↪ Ana : avant\n", []Attachment{{Mime: "image/jpeg"}}); got != "📷 Photo" {
		t.Fatalf("attachment-only quoted reply: %q", got)
	}
}
