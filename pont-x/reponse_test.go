package main

import (
	"strings"
	"testing"
)

func TestReplyPreview(t *testing.T) {
	r := &msgRow{Message: Message{ID: "1890", Conv: "1-2", Text: "↪ « avant »\nbonjour", Sender: "Ana"}, SenderID: "42", RequestID: "uuid-1"}
	pv := replyPreview(r, "1-2")
	if pv == nil || *pv.ReplyingToMessageSequenceId != "1890" || *pv.ReplyingToMessageId != "uuid-1" {
		t.Fatalf("ids: %+v", pv)
	}
	if *pv.SenderId != 42 || *pv.SenderDisplayName != "Ana" || *pv.MessageText != "bonjour" {
		t.Fatalf("content: %+v", pv)
	}
	if replySeq(pv) != "1890" || replySeq(nil) != "" {
		t.Fatal("REST id")
	}
	r.RequestID = ""
	if pv := replyPreview(r, "1-2"); *pv.ReplyingToMessageId != "1890" {
		t.Fatal("no request id: the sequence id")
	}
	if replyPreview(r, "other") != nil || replyPreview(nil, "1-2") != nil {
		t.Fatal("foreign or unknown message: no quote")
	}
	if quotedText(unsupportedText) != "" {
		t.Fatal("a notice is not quoted text")
	}
}

func TestQuoteSnippet(t *testing.T) {
	long := "↪ « avant »\n" + strings.Repeat("é", 100)
	q := quoteSnippet(long, nil)
	if rs := []rune(q); len(rs) != 80 || rs[79] != '…' || strings.Contains(q, "avant") {
		t.Fatalf("long: %q", q)
	}
	if q := quoteSnippet("a\n  b", nil); q != "a b" {
		t.Fatalf("one line: %q", q)
	}
	if q := quoteSnippet("", []Attachment{{Mime: "image/jpeg"}}); q != "📷 Photo" {
		t.Fatalf("attachment: %q", q)
	}
	text := quoteLine("salut") + "oui"
	if text != "↪ « salut »\noui" || quotePrefix(text) != "↪ « salut »\n" || quotePrefix("oui") != "" {
		t.Fatalf("line: %q", text)
	}
}
