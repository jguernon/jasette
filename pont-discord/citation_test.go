package main

import (
	"testing"

	"github.com/bwmarrin/discordgo"
)

// An update without referenced_message keeps the known quote instead of
// « Message supprimé ».
func TestKeepQuote(t *testing.T) {
	old := &Message{ReplyTo: "10", ReplyText: "Vous : la démo", Text: "↪ Vous : la démo\nbravo"}
	m := Message{ReplyTo: "10", ReplyText: "Message supprimé", Text: "↪ Message supprimé\nbravo !"}
	keepQuote(&m, &discordgo.Message{}, old)
	if m.ReplyText != "Vous : la démo" || m.Text != "↪ Vous : la démo\nbravo !" {
		t.Fatalf("got %+v", m)
	}
	m2 := Message{ReplyTo: "10", ReplyText: "Ana : neuf", Text: "↪ Ana : neuf\nx"}
	keepQuote(&m2, &discordgo.Message{ReferencedMessage: &discordgo.Message{}}, old)
	if m2.ReplyText != "Ana : neuf" {
		t.Fatalf("a fresh quote stays: %+v", m2)
	}
}
