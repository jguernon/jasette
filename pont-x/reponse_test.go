package main

import "testing"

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
