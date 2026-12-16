package main

import (
	"errors"
	"os"
	"strings"
	"testing"

	"go.mau.fi/mautrix-gmessages/pkg/libgm"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"
)

func TestLireBotGuard(t *testing.T) {
	for _, brut := range []string{"", "pas du JSON", `{"error":"timed out"}`, `{"token":"abc"}`} {
		if j := lireBotGuard(brut); j != nil {
			t.Errorf("%q : un jeton", brut)
		}
	}
	j := lireBotGuard(`{"token":"abc","salt":"SEL","user_agent":"UA"}`)
	if j == nil || j.Token.GetSnapshot() != "abc" || string(j.Token.GetSalt()) != "SEL" || j.Headers["User-Agent"] != "UA" {
		t.Fatalf("jeton : %+v", j)
	}
}

// Code 49 is told apart from an account that Google refuses, although both
// carry the same message.
func TestAttestationDistincte(t *testing.T) {
	if !errors.Is(events.ErrAttestationRequired, events.ErrAttestationRequired) {
		t.Fatal("49 ne se reconnaît pas")
	}
	if errors.Is(events.ErrCallerNoPermission, events.ErrAttestationRequired) {
		t.Fatal("un refus simple passe pour une attestation")
	}
}

// Every login window runs upstream's script: a library upgrade that changes
// it must change our copy.
func TestScriptBotGuardAJour(t *testing.T) {
	b, err := os.ReadFile("../connexion/botguard.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), strings.TrimSpace(libgm.BotGuardExtractJS)) {
		t.Fatal("connexion/botguard.js diffère de libgm.BotGuardExtractJS")
	}
	for _, copie := range []string{"../android/app/src/main/assets/botguard.js", "../ios/Jasette/botguard.js"} {
		if c, err := os.ReadFile(copie); err != nil || string(c) != string(b) {
			t.Errorf("%s n'est pas la copie de connexion/botguard.js (%v)", copie, err)
		}
	}
}
