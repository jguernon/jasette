package main

import (
	"context"
	"database/sql"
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
	p.removeMessage("other", "m")
	if p.getMsg("m").Text != "secret" {
		t.Fatal("wrong conversation")
	}
	p.removeMessage("c", "m")
	m := p.getMsg("m")
	if m == nil || m.System != "deleted" || m.Text == "secret" || m.Media != "" || p.convs["c"].LastText == "secret" {
		t.Fatal("deleted content retained")
	}
}
func TestLateHistoryDoesNotRestoreBody(t *testing.T) {
	p := deletionFixture(t)
	old := p.getMsg("m")
	p.removeMessage("c", "m")
	if p.storeRow(old) || p.getMsg("m").Text == "secret" {
		t.Fatal("deleted body restored")
	}
}
