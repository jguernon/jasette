package main

import "testing"

func TestLigneCitation(t *testing.T) {
	for entree, attendu := range map[string]string{
		"":                               "",
		"Je fais le dîné":                "↪ « Je fais le dîné »\n",
		"↪ « vieux »\nla vraie\nréponse": "↪ « la vraie réponse »\n",
		"   deux   espaces  ":            "↪ « deux espaces »\n",
	} {
		if r := ligneCitation(entree); r != attendu {
			t.Errorf("ligneCitation(%q) = %q", entree, r)
		}
	}
}
