package main

import (
	"context"
	"database/sql"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/events"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
	"google.golang.org/protobuf/proto"
	"testing"
)

func deletionFixture(t *testing.T) *Pont {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	if _, err = db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	p := &Pont{ctx: context.Background(), db: db, convs: map[string]*convState{"c": {LastTime: 42, LastText: "secret"}}}
	p.putMsg(&msgRow{Message: Message{ID: "m", Conv: "c", Time: 42, Text: "secret", Media: "photo"}})
	return p
}

func TestNativeThreadDeletion(t *testing.T) {
	p := deletionFixture(t)
	p.removeThread("c", 41)
	if p.getMsg("m") == nil || p.convs["c"].Hidden {
		t.Fatal("late deletion removed newer content")
	}
	p.removeThread("c", 42)
	if p.getMsg("m") != nil || !p.convs["c"].Hidden || p.convs["c"].LastText != "" {
		t.Fatal("conversation retained after delete")
	}
}

func TestNativeSingleDeletion(t *testing.T) {
	p := deletionFixture(t)
	p.handleDelete("other", "m")
	if p.getMsg("m").Text != "secret" {
		t.Fatal("wrong conversation")
	}
	p.handleDelete("c", "m")
	m := p.getMsg("m")
	if m == nil || m.System != "deleted" || m.Text == "secret" || m.Media != "" || p.convs["c"].LastText == "secret" {
		t.Fatal("deleted content retained")
	}
}

func TestDeleteForMeUsesAuthorTimestampAndThread(t *testing.T) {
	p := deletionFixture(t)
	const aci = "a4e68e1b-04e5-470c-9752-97c37e648af7"
	const id = aci + "|42"
	p.putMsg(&msgRow{Message: Message{ID: id, Conv: aci, Time: 42, Text: "secret"}})
	thread := &signalpb.ConversationIdentifier{Identifier: &signalpb.ConversationIdentifier_ThreadServiceId{ThreadServiceId: aci}}
	target := &signalpb.AddressableMessage{Author: &signalpb.AddressableMessage_AuthorServiceId{AuthorServiceId: aci}, SentTimestamp: proto.Uint64(42)}
	p.deleteForMe(&events.DeleteForMe{SyncMessage_DeleteForMe: &signalpb.SyncMessage_DeleteForMe{
		MessageDeletes: []*signalpb.SyncMessage_DeleteForMe_MessageDeletes{{Conversation: thread, Messages: []*signalpb.AddressableMessage{target}}},
	}})
	if p.getMsg(id).System != "deleted" || p.getMsg("m").Text != "secret" {
		t.Fatal("wrong sync target")
	}
}
