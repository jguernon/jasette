package main

import "testing"

func TestInconnu(t *testing.T) {
	for nom, attendu := range map[string]bool{
		"+1 514-555-1234": true, "72345": true, "": true,
		"Marc Tremblay": false, "Desjardins": false, "12": false,
	} {
		if inconnu(nom) != attendu {
			t.Errorf("inconnu(%q) != %v", nom, attendu)
		}
	}
}

func TestProvenanceAPropos(t *testing.T) {
	recu := []MsgMCP{{ID: "1", Texte: "Votre code est 1234"}}
	cas := []struct {
		fil     MessagesMCP
		attendu bool
	}{
		{MessagesMCP{Service: "google", Nom: "72345", Messages: recu}, true},
		{MessagesMCP{Service: "google", Nom: "Marc", Messages: recu}, false},
		{MessagesMCP{Service: "whatsapp", Nom: "+15145551234", Messages: recu}, false},
		{MessagesMCP{Service: "google", Nom: "5145551234, 4385551234", Messages: recu}, false},
		{MessagesMCP{Service: "google", Nom: "72345", Messages: []MsgMCP{{ID: "1", DeMoi: true, Texte: "allo"}}}, false},
	}
	for i, c := range cas {
		if provenanceAPropos(c.fil) != c.attendu {
			t.Errorf("cas %d : %v attendu", i, c.attendu)
		}
	}
}

func TestNettoyerProvenance(t *testing.T) {
	for entree, attendu := range map[string]string{
		"RIEN": "", " rien. ": "", "": "",
		"Selon le numéro,\n ce message semble venir de Hydro-Québec.": "Selon le numéro, ce message semble venir de Hydro-Québec.",
	} {
		if r := nettoyerProvenance(entree); r != attendu {
			t.Errorf("nettoyerProvenance(%q) = %q", entree, r)
		}
	}
}

func TestLireProvenance(t *testing.T) {
	p := lireProvenance("Selon le numéro et le contenu, ce message semble venir de Desjardins\n(numéro de ses alertes).\n\nNOM : Desjardins\n**SITE :** https://www.desjardins.com/fr/\n")
	if p.Texte != "Selon le numéro et le contenu, ce message semble venir de Desjardins (numéro de ses alertes)." || p.Nom != "Desjardins" || p.Site != "www.desjardins.com" {
		t.Fatalf("%+v", p)
	}
	// A scam: nothing proposed, even if named.
	if p := lireProvenance("⚠️ Arnaque : ce numéro imite Postes Canada.\nNOM : Postes Canada"); p.Nom != "" || p.Texte == "" {
		t.Fatalf("arnaque : %+v", p)
	}
	// Without NOM, no SITE either; a bad domain is dropped.
	if p := lireProvenance("Une déduction du contenu.\nSITE : exemple.com"); p.Nom != "" || p.Site != "" {
		t.Fatalf("sans nom : %+v", p)
	}
	if p := lireProvenance("Hydro-Québec.\nNOM : Hydro-Québec\nSITE : 127.0.0.1"); p.Nom != "Hydro-Québec" || p.Site != "" {
		t.Fatalf("domaine : %+v", p)
	}
	if p := lireProvenance("RIEN"); p.Texte != "" || p.Nom != "" {
		t.Fatalf("rien : %+v", p)
	}
	for v, attendu := range map[string]string{
		"desjardins.com": "desjardins.com", "localhost": "", "intranet.local": "", "a b.com": "", "exemple.com/chemin?x": "exemple.com",
	} {
		if r := domaineOrganisation(v); r != attendu {
			t.Errorf("domaineOrganisation(%q) = %q", v, r)
		}
	}
}
