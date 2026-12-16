package main

import (
	"fmt"
	"strings"
	"testing"
)

func msgsTest(n int) []MsgMCP {
	var m []MsgMCP
	for i := 0; i < n; i++ {
		m = append(m, MsgMCP{ID: fmt.Sprint(i)})
	}
	return m
}

// The window keeps its first message while new ones arrive, up to 45, then
// starts again from the last 30.
func TestFenetreStable(t *testing.T) {
	tous := msgsTest(100)
	f := fenetreStable("c", tous[:60])
	if len(f) != 30 || f[0].ID != "30" {
		t.Fatalf("départ : %d messages depuis %s", len(f), f[0].ID)
	}
	f = fenetreStable("c", tous[15:72]) // 12 new ones, the bridge sends a window
	if f[0].ID != "30" || len(f) != 42 {
		t.Fatalf("ancre perdue : %d depuis %s", len(f), f[0].ID)
	}
	f = fenetreStable("c", tous[30:76])
	if f[0].ID != "46" || len(f) != 30 {
		t.Fatalf("nouvelle ancre : %d depuis %s", len(f), f[0].ID)
	}
	texte := blocsConversation(MessagesMCP{Conversation: "c"}, f)
	if !strings.Contains(texte, `"id":"46"`) || !strings.Contains(texte, `"id":"75"`) {
		t.Fatalf("conversation illisible : %s", texte)
	}
	suite := append(append([]MsgMCP{}, f...), MsgMCP{ID: "76"})
	if !strings.HasPrefix(blocsConversation(MessagesMCP{Conversation: "c"}, suite), texte) {
		t.Fatal("un message de plus a changé le début")
	}
}
