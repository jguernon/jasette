package main

import (
	"context"
	"testing"
)

func TestVerificationSansSauvegarde(t *testing.T) {
	o := capturer(t)
	p := newPont(context.Background())
	p.sf = &sessionFile{AccessToken: "test", UserID: "@test:hs.test", Homeserver: "https://hs.test"}
	p.crypto = &chiffreur{}
	p.ssss = true
	if err := p.resultatRecuperation(p.crypto, p.sf, true, false, nil); err == nil {
		t.Fatal("reported history restored without backup")
	}
	sf, err := loadSession()
	if err != nil || !sf.Verified || sf.KeyRestored {
		t.Fatal("incorrect session flags")
	}
	p.emitChiffrement()
	if o.attendre(t, "chiffrement", nil)["needs_key"] != true {
		t.Fatal("missing retry option")
	}
	if p.resultatRecuperation(p.crypto, p.sf, false, true, nil) != nil || !p.sf.KeyRestored || !p.sf.Verified {
		t.Fatal("restoration should keep previous verification")
	}
	if p.resultatRecuperation(&chiffreur{}, sf, true, true, nil) == nil {
		t.Fatal("accepted stale account")
	}
}
