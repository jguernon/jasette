package main

import "testing"

func TestNomDeReseauCommeAdresse(t *testing.T) {
	c := reseauConf{Hote: "Undernet", Nick: "jo"}
	if err := c.normaliser(); err != nil {
		t.Fatal(err)
	}
	if c.Hote != "irc.undernet.org" || c.ID != "undernet" || c.Nom != "Undernet" || c.Port != 6667 || c.avecTLS() {
		t.Fatalf("%+v", c)
	}
	c = reseauConf{Hote: "Libera.Chat", Nick: "jo"}
	if err := c.normaliser(); err != nil || c.Hote != "irc.libera.chat" {
		t.Fatalf("%+v %v", c, err)
	}
	c = reseauConf{Hote: "Inconnu", Nick: "jo"}
	if err := c.normaliser(); err == nil {
		t.Fatal("un nom inconnu sans point doit être refusé")
	}
	c = reseauConf{Hote: "irc.example.org", Nick: "jo"}
	if err := c.normaliser(); err != nil || c.Hote != "irc.example.org" {
		t.Fatalf("%+v %v", c, err)
	}
}
