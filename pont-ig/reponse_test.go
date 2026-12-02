package main

import "testing"

func TestReplyID(t *testing.T) {
	r := &msgRow{Message: Message{ID: "mid.$x", Conv: "1", Kind: "instagram"}}
	if id := replyID(r, "1"); id == nil || *id != "mid.$x" {
		t.Fatalf("known message: %v", id)
	}
	if replyID(r, "2") != nil || replyID(nil, "1") != nil {
		t.Fatal("foreign or unknown message: no quote")
	}
	if replyID(&msgRow{Message: Message{ID: "tmp_1", Conv: "1"}}, "1") != nil {
		t.Fatal("an unconfirmed send is not quoted")
	}
	if replyID(&msgRow{Message: Message{ID: "a", Conv: "1", Kind: "admin"}}, "1") != nil {
		t.Fatal("a service line is not quoted")
	}
}
