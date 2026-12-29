package main

import "testing"

func TestAdresseNouveauChat(t *testing.T) {
	for _, id := range []string{"15145550123@s.whatsapp.net", "123456789012345@lid"} {
		if j, ok := personneWA(id); !ok || j.String() != id {
			t.Fatal(id)
		}
	}
	for _, id := range []string{"15145550123", "@lid", "test@lid", "123@g.us", "123@newsletter", "123@unknown", "15145550123:2@s.whatsapp.net"} {
		if _, ok := personneWA(id); ok {
			t.Fatal(id)
		}
	}
}
