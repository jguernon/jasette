package main

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestQuoteFor(t *testing.T) {
	author := uuid.MustParse("0b7e7a3c-1d1e-4f6b-9a8e-2c3d4e5f6a7b")
	r := &msgRow{Message: Message{ID: msgID(author, 1764000000123), Conv: "c", Text: "salut", Kind: "signal",
		Attachments: []Attachment{{Mime: "image/jpeg", Name: "photo.jpg"}}}}
	q := quoteFor(r, "c")
	if q.GetId() != 1764000000123 || string(q.GetAuthorAciBinary()) != string(author[:]) || q.GetText() != "salut" {
		t.Fatalf("quote: %v", q)
	}
	if len(q.GetAttachments()) != 1 || q.GetAttachments()[0].GetContentType() != "image/jpeg" {
		t.Fatalf("attachment: %v", q.GetAttachments())
	}
	if quoteFor(r, "other") != nil || quoteFor(nil, "c") != nil {
		t.Fatal("foreign or unknown message: no quote")
	}
	if quoteFor(&msgRow{Message: Message{ID: "bad", Conv: "c"}}, "c") != nil {
		t.Fatal("an unparsable id: no quote")
	}
}

func TestQuoteLine(t *testing.T) {
	if got := quoteLine("Vous", "↪ Marc : avant\nbonjour\n  toi"); got != "↪ Vous : bonjour toi\n" {
		t.Fatalf("known author: %q", got)
	}
	if got := quoteLine("", "📷 Photo"); got != "↪ « 📷 Photo »\n" {
		t.Fatalf("unknown author: %q", got)
	}
	long := quoteLine("A", strings.Repeat("é", 100))
	if want := "↪ A : " + strings.Repeat("é", 80) + "…\n"; long != want {
		t.Fatalf("long: %q", long)
	}
	if quoteLine("A", "  ") != "" {
		t.Fatal("nothing to quote: no line")
	}
	if quotedOf(&msgRow{Message: Message{Attachments: []Attachment{{Mime: "video/mp4"}}}}) != "🎬 Vidéo" {
		t.Fatal("attachment-only message: its summary")
	}
}
