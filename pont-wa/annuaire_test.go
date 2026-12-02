package main

import (
	"errors"
	"testing"

	"go.mau.fi/whatsmeow"
)

func TestCodeInvitation(t *testing.T) {
	cas := map[string]string{
		"https://chat.whatsapp.com/AbCdEfGhIjKlMnOpQrStUv":          "AbCdEfGhIjKlMnOpQrStUv",
		"  chat.whatsapp.com/AbCdEfGhIjKlMnOpQrStUv  ":              "AbCdEfGhIjKlMnOpQrStUv",
		"http://www.chat.whatsapp.com/AbCdEfGhIjKlMnOpQrStUv/":      "AbCdEfGhIjKlMnOpQrStUv",
		"https://chat.whatsapp.com/invite/AbCdEfGhIjKlMnOpQrStUv":   "AbCdEfGhIjKlMnOpQrStUv",
		"https://chat.whatsapp.com/AbCdEfGhIjKlMnOpQrStUv?mode=r_c": "AbCdEfGhIjKlMnOpQrStUv",
		"AbCdEfGhIjKlMnOpQrStUv":                                    "AbCdEfGhIjKlMnOpQrStUv",
		"https://whatsapp.com/channel/0029VaAbCdEfGhIjKlMnOp":       "",
		"https://example.org/AbCdEfGhIjKlMnOpQrStUv":                "",
		"":                    "",
		"court":               "",
		"deux mots ici aussi": "",
	}
	for brut, attendu := range cas {
		if got := codeInvitation(brut); got != attendu {
			t.Errorf("codeInvitation(%q) = %q, attendu %q", brut, got, attendu)
		}
	}
}

func TestCodeErreurSalon(t *testing.T) {
	if c, _ := codeErreurSalon(whatsmeow.ErrInviteLinkRevoked); c != "lien_invalide" {
		t.Errorf("révoqué : %s", c)
	}
	if c, _ := codeErreurSalon(&whatsmeow.IQError{Code: 429}); c != "limite" {
		t.Errorf("429 : %s", c)
	}
	if c, _ := codeErreurSalon(errors.New("x")); c != "refuse" {
		t.Errorf("autre : %s", c)
	}
}
