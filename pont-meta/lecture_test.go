package main

import (
	"errors"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"testing"
)

func TestLectureFilFacebook(t *testing.T) {
	p := pontDeTest(t)
	p.threadMap[500] = 50
	for _, tc := range []struct {
		typ                             table.ThreadType
		key, groupe, thread, horodatage int64
	}{
		{table.ENCRYPTED_OVER_WA_ONE_TO_ONE, 50, 95, 500, 1999},
		{table.ENCRYPTED_OVER_WA_GROUP, 50, 95, 500, 1999},
		{table.ONE_TO_ONE, 60, 1, 60, 1000},
	} {
		task := p.tacheLecture(&convState{Type: tc.typ, Key: tc.key}, 1000)
		if task == nil || task.ThreadId != tc.thread || task.SyncGroup != tc.groupe || task.LastReadWatermarkTs != tc.horodatage {
			t.Fatalf("mauvais fil ou horodatage: %+v", task)
		}
	}
	if p.tacheLecture(&convState{Type: table.ENCRYPTED_OVER_WA_ONE_TO_ONE, Key: 80}, 1000) != nil {
		t.Fatal("JID utilisé comme identifiant Facebook sans correspondance")
	}
}

func TestLecturePartielle(t *testing.T) {
	p := pontDeTest(t)
	for i, id := range []string{"a", "b", "c"} {
		p.putMsg(&msgRow{Message: Message{ID: id, Conv: "50", Kind: "e2ee", Time: int64(i+1) * 1000}, WASender: id})
	}
	ok := p.lireParAuteur(p.unreadIncoming("50", 2000), true, func(sender string, ids []string) error {
		if sender == "a" {
			return errors.New("essai hors ligne")
		}
		if sender != "b" || len(ids) != 1 || ids[0] != "b" {
			t.Fatal("accusé incorrect")
		}
		return nil
	})
	if ok || p.getMsg("a").Read || !p.getMsg("b").Read || p.getMsg("c").Read {
		t.Fatal("lecture enregistrée malgré un refus ou au-delà du message affiché")
	}
	ok = p.lireParAuteur(p.unreadIncoming("50", 2000), false, func(sender string, ids []string) error {
		if sender != "" || len(ids) != 1 || ids[0] != "a" {
			t.Fatal("reprise incorrecte")
		}
		return nil
	})
	if !ok || !p.getMsg("a").Read {
		t.Fatal("reprise de lecture perdue")
	}
}
