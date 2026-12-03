package main

import (
	"testing"
	"time"
)

func TestLireDateEcheance(t *testing.T) {
	jour, ok := lireDateEcheance("2026-12-15")
	if !ok || jour.Format("2006-01-02 15:04") != "2026-12-15 23:59" {
		t.Fatalf("date seule : %v %v", jour, ok)
	}
	h, ok := lireDateEcheance("2026-12-15T17:00")
	if !ok || h.Format("2006-01-02 15:04") != "2026-12-15 17:00" {
		t.Fatalf("date et heure : %v %v", h, ok)
	}
	if _, ok := lireDateEcheance("2026-12-15T17:00:00-05:00"); !ok {
		t.Fatal("RFC 3339 refusé")
	}
	for _, mauvais := range []string{"", "demain", "15 décembre", "2026-13-40"} {
		if _, ok := lireDateEcheance(mauvais); ok {
			t.Fatalf("%q accepté", mauvais)
		}
	}
}

func TestParleDeTemps(t *testing.T) {
	oui := []string{
		"Je te rembourse le 15", "je te reviens demain", "On se voit vendredi à 14h",
		"Ça fait 40 $ chacun", "I'll pay you back tomorrow", "rdv à 9 h", "Envoie-moi ça avant le 3",
	}
	non := []string{"ok", "Haha trop drôle", "Merci beaucoup !", "👍", "Bonne idée", "Ça marche", "je vais bien", "C'est dans la maison"}
	for _, m := range oui {
		if !parleDeTemps(m) {
			t.Errorf("manqué : %q", m)
		}
	}
	for _, m := range non {
		if parleDeTemps(m) {
			t.Errorf("de trop : %q", m)
		}
	}
}

func TestListeEcheances(t *testing.T) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	s := &Serveur{clients: map[*Client]struct{}{}}
	maintenant := time.Now()
	f := func(d time.Duration) string { return maintenant.Add(d).Format("2006-01-02T15:04") }
	s.garderEcheances("m:1", []PointContexte{
		{Genre: "attend_sa_reponse", Texte: "⟦Jérémie⟧ doit te rembourser 40 $.", Echeance: f(3 * time.Hour)},
		{Genre: "attend_ma_reponse", Texte: "Tu dois envoyer les photos.", Echeance: f(-2 * time.Hour)},
		{Genre: "contexte", Texte: "Souper dans dix jours.", Echeance: f(10 * 24 * time.Hour)},
		{Genre: "contexte", Texte: "Sans date."},
		{Genre: "repondu", Texte: "Répondu ailleurs.", Echeance: f(time.Hour)},
	})
	l := listeEcheances()
	if len(l) != 2 || l[0].Texte != "Tu dois envoyer les photos." || !l[0].Retard || l[1].Retard || l[1].Conv != "m:1" {
		t.Fatalf("liste : %+v", l)
	}
	// Done: no longer shown.
	if err := marquerPoint("m:1", "Tu dois envoyer les photos.", "fait"); err != nil {
		t.Fatal(err)
	}
	if l := listeEcheances(); len(l) != 1 || l[0].Retard {
		t.Fatalf("après fait : %+v", l)
	}
	// A bedtime at 21:30 is no use an hour later; a debt still is.
	s.garderEcheances("w:2", []PointContexte{
		{Genre: "contexte", Texte: "⟦Thomas⟧ se couche.", Echeance: f(-time.Hour), UtileJusqua: f(-30 * time.Minute)},
		{Genre: "attend_sa_reponse", Texte: "⟦Zoé⟧ doit te rembourser.", Echeance: f(-time.Hour), UtileJusqua: f(5 * 24 * time.Hour)},
	})
	if l := listeEcheances(); len(l) != 2 || l[0].Conv != "w:2" || l[0].Texte != "⟦Zoé⟧ doit te rembourser." {
		t.Fatalf("utile jusqu'à : %+v", l)
	}
	s.garderEcheances("w:2", nil)
	// A new analysis without the promise: gone.
	s.garderEcheances("m:1", nil)
	if l := listeEcheances(); len(l) != 0 {
		t.Fatalf("après nouvelle analyse : %+v", l)
	}
}
