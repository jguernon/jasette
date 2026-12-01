package main

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDemandeResume(t *testing.T) {
	fil := MessagesMCP{Conversation: "m:1", Service: "messenger", Nom: "Souper", Messages: []MsgMCP{
		{ID: "1", De: "Marie", Texte: "On fait ça samedi?\nChez moi", Heure: "2026-12-01T10:00:00-05:00"},
		{ID: "2", De: "Paul", Heure: "2026-12-01T10:01:00-05:00"}, // nothing to say: left out
		{ID: "3", DeMoi: true, De: "moi", Texte: "Oui", Reactions: []string{"👍 Marie"}},
		{ID: "4", De: "Paul", PiecesJointes: []string{"photo.jpg"}},
		{ID: "5", De: "Luc", Texte: strings.Repeat("a", resumeTexteMax+50)},
	}}
	d := demandeResume(fil, "en", time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC))
	for _, attendu := range []string{
		"Groupe : Souper (messenger)",
		"Marie : On fait ça samedi? ⏎ Chez moi",
		"] moi : Oui (réactions : 👍 Marie)",
		"Paul :  (pièces jointes : photo.jpg)",
		strings.Repeat("a", resumeTexteMax) + "…",
		"Réponds en anglais.",
	} {
		if !strings.Contains(d, attendu) {
			t.Errorf("manque %q dans :\n%s", attendu, d)
		}
	}
	if strings.Contains(d, "10:01:00") {
		t.Errorf("message vide gardé :\n%s", d)
	}
	if !strings.Contains(demandeResume(fil, "fr", time.Now()), "Réponds en français.") {
		t.Error("langue")
	}
}

func TestGarderResume(t *testing.T) {
	ctx := context.Background()
	var appels atomic.Int32
	lent := func() (string, error) {
		appels.Add(1)
		time.Sleep(50 * time.Millisecond)
		return "Le souper de samedi.", nil
	}
	// Nothing kept yet: garde answers empty, without computing.
	if r, msg, err := garderResume(ctx, "test:g", "", "fr", true, nil); r != "" || msg != "" || err != nil {
		t.Fatalf("garde à vide : %q %q %v", r, msg, err)
	}
	// Two devices at once: one call.
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r, msg, err := garderResume(ctx, "test:g", "m1", "fr", false, lent); r != "Le souper de samedi." || msg != "m1" || err != nil {
				t.Errorf("résumé : %q %q %v", r, msg, err)
			}
		}()
	}
	wg.Wait()
	if n := appels.Load(); n != 1 {
		t.Fatalf("%d appels au lieu d'un", n)
	}
	// Kept: garde gives it with its message; another language, nothing.
	if r, msg, _ := garderResume(ctx, "test:g", "", "fr", true, nil); r == "" || msg != "m1" {
		t.Fatalf("garde : %q %q", r, msg)
	}
	if r, _, _ := garderResume(ctx, "test:g", "", "en", true, nil); r != "" {
		t.Fatalf("garde en anglais : %q", r)
	}
	// A new message: computed again.
	if _, msg, _ := garderResume(ctx, "test:g", "m2", "fr", false, lent); msg != "m2" || appels.Load() != 2 {
		t.Fatalf("nouveau message : %q, %d appels", msg, appels.Load())
	}
	if cleResume("a", "b", "fr") == cleResume("a", "b", "en") {
		t.Fatal("la langue n'est pas dans la clé")
	}
}
