package main

import (
	"testing"
)

func TestPointsRegles(t *testing.T) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	a := AnalyseContexte{Pertinent: true, Points: []PointContexte{
		{Genre: "attend_sa_reponse", Texte: "Elle n'a pas répondu pour Will."},
		{Genre: "contexte", Texte: "Will va à l'école demain."},
	}}
	if got := filtrerPoints("21", a); len(got.Points) != 2 {
		t.Fatalf("sans règle : %d points", len(got.Points))
	}
	if err := marquerPoint("21", "Elle n'a pas répondu pour Will.", "fait"); err != nil {
		t.Fatal(err)
	}
	if err := marquerPoint("21", " Will va à l'école demain. ", "plus_tard"); err != nil {
		t.Fatal(err)
	}
	got := filtrerPoints("21", a)
	if len(got.Points) != 0 || got.Pertinent {
		t.Fatalf("fait et plus tard : %+v", got)
	}
	// Another conversation is not touched.
	if got := filtrerPoints("22", a); len(got.Points) != 2 {
		t.Fatalf("autre conversation : %d points", len(got.Points))
	}
	// Cancelled: back.
	if err := marquerPoint("21", "Elle n'a pas répondu pour Will.", "annuler"); err != nil {
		t.Fatal(err)
	}
	if got := filtrerPoints("21", a); len(got.Points) != 1 || got.Points[0].Genre != "attend_sa_reponse" {
		t.Fatalf("annulé : %+v", got)
	}
	if marquerPoint("21", "x", "nimporte") == nil || marquerPoint("", "x", "fait") == nil {
		t.Fatal("entrée invalide acceptée")
	}
}
