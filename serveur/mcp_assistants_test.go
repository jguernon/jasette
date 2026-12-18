package main

import (
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestAssistantsMCP(t *testing.T) {
	m := nouveauServiceMCP(&Serveur{}, "127.0.0.1", 0)
	srv := httptest.NewServer(m.construire(false))
	defer srv.Close()
	verifier := func(attendus ...string) {
		t.Helper()
		if noms := m.assistants(); !slices.Equal(noms, attendus) {
			t.Fatalf("sessions %v, attendu %v", noms, attendus)
		}
	}
	ouvrir := func(nom, titre string) *mcp.ClientSession {
		t.Helper()
		client := mcp.NewClient(&mcp.Implementation{Name: nom, Title: titre, Version: "1"}, nil)
		s, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: srv.URL, DisableStandaloneSSE: true}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	verifier()
	a := ouvrir("codex", "")
	b := ouvrir("openai", "ChatGPT")
	c := ouvrir("custom", "Eero")
	verifier("ChatGPT", "Eero")
	m.srv.marques.Privees = []string{"y:eero"}
	verifier("ChatGPT")
	m.srv.marques.Privees = nil
	a.Close()
	verifier("ChatGPT", "Eero")
	b.Close()
	verifier("Eero")
	c.Close()
	verifier()
}
