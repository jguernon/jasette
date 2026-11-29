package main

import (
	"encoding/binary"
	"strings"
	"testing"
	"time"
)

// corpsSynthetique builds an attributedBody shaped like Messages' (header,
// class chain, '+' string, then the start of the attributes), around a
// synthetic text.
func corpsSynthetique(texte string, classe string) []byte {
	var b []byte
	b = append(b, 0x04, 0x0b)
	b = append(b, "streamtyped"...)
	b = append(b, 0x81, 0xe8, 0x03, 0x84, 0x01, '@', 0x84, 0x84, 0x84, 0x12)
	b = append(b, "NSAttributedString"...)
	b = append(b, 0x00, 0x84, 0x84, 0x08)
	b = append(b, "NSObject"...)
	b = append(b, 0x00, 0x85, 0x92, 0x84, 0x84, 0x84, byte(len(classe)))
	b = append(b, classe...)
	if classe == "NSMutableString" {
		b = append(b, 0x01, 0x84, 0x84, 0x08)
		b = append(b, "NSString"...)
	}
	b = append(b, 0x01, 0x94, 0x84, 0x01, '+')
	n := len(texte)
	switch {
	case n < 0x80:
		b = append(b, byte(n))
	case n < 0x8000:
		b = append(b, 0x81, 0, 0)
		binary.LittleEndian.PutUint16(b[len(b)-2:], uint16(n))
	default:
		b = append(b, 0x82, 0, 0, 0, 0)
		binary.LittleEndian.PutUint32(b[len(b)-4:], uint32(n))
	}
	b = append(b, texte...)
	b = append(b, 0x86, 0x84, 0x02, 'i', 'I', 0x01, 0x05, 0x92, 0x84, 0x84, 0x84, 0x0c)
	b = append(b, "NSDictionary"...)
	b = append(b, 0x00, 0x94, 0x84, 0x01, 'i', 0x01, 0x92, 0x84, 0x96, 0x96, 0x1d)
	b = append(b, "__kIMMessagePartAttributeName"...)
	b = append(b, 0x86, 0x92, 0x84, 0x84, 0x84, 0x08)
	b = append(b, "NSNumber"...)
	b = append(b, 0x00, 0x84, 0x84, 0x07)
	b = append(b, "NSValue"...)
	b = append(b, 0x00, 0x94, 0x84, 0x01, '*', 0x84, 0x99, 0x99, 0x00, 0x86, 0x86, 0x86)
	return b
}

func TestTexteAttribue(t *testing.T) {
	long := strings.Repeat("Bonjour à tous, ceci est un essai. ", 20) // > 127 bytes
	tres := strings.Repeat("x", 40000)                                // > 32767 bytes
	cas := []struct{ nom, texte, classe, attendu string }{
		{"court", "Allo 👋", "NSString", "Allo 👋"},
		{"vide", "", "NSString", ""},
		{"long", long, "NSString", strings.TrimSpace(long)},
		{"très long", tres, "NSString", tres},
		{"mutable", "Salut", "NSMutableString", "Salut"},
		{"pièce", "￼ Regarde ça", "NSString", "Regarde ça"},
	}
	for _, c := range cas {
		if got := texteAttribue(corpsSynthetique(c.texte, c.classe)); got != c.attendu {
			t.Errorf("%s : %q, attendu %q", c.nom, raccourcir(got, 40), raccourcir(c.attendu, 40))
		}
	}
	for _, mauvais := range [][]byte{nil, []byte("pas un typedstream du tout"), corpsSynthetique("abc", "NSString")[:60]} {
		if got := texteAttribue(mauvais); got != "" {
			t.Errorf("blob invalide : %q", got)
		}
	}
	// A truncated length must not panic or read past the end.
	b := corpsSynthetique("abcdef", "NSString")
	i := strings.Index(string(b), "abcdef")
	_ = texteAttribue(b[:i-1])
}

func TestDateApple(t *testing.T) {
	ref := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	secondes := ref.Unix() - 978307200
	if got := dateApple(secondes * 1e9); got != ref.UnixMilli() {
		t.Errorf("nanosecondes : %d, attendu %d", got, ref.UnixMilli())
	}
	if got := dateApple(secondes); got != ref.UnixMilli() {
		t.Errorf("secondes : %d, attendu %d", got, ref.UnixMilli())
	}
	if dateApple(0) != 0 {
		t.Error("0 doit rester 0")
	}
	if got := dateApple(versApple(ref.UnixMilli())); got != ref.UnixMilli() {
		t.Errorf("aller-retour : %d", got)
	}
	if dateApple(1) != 978307201000 {
		t.Error("une seconde après l'époque Apple")
	}
}

func TestCleHandle(t *testing.T) {
	egaux := [][]string{
		{"+1 (514) 555-1234", "15145551234", "514.555.1234", "+15145551234"},
		{"Alice@Example.COM", "alice@example.com"},
		{"+33 6 12 34 56 78", "0612345678"},
	}
	for _, g := range egaux {
		for _, h := range g[1:] {
			if cleHandle(g[0]) != cleHandle(h) {
				t.Errorf("%q et %q : %q ≠ %q", g[0], h, cleHandle(g[0]), cleHandle(h))
			}
		}
	}
	if cleHandle("+15145551234") == cleHandle("+15145559999") {
		t.Error("numéros différents confondus")
	}
	if cleHandle("Desjardins") != "desjardins" || cleHandle("  ") != "" || cleHandle("22") != "22" {
		t.Error("expéditeurs alphanumériques ou courts")
	}
}

func TestNumeroE164(t *testing.T) {
	cas := map[string]string{
		"+15145551234":      "+15145551234",
		"(514) 555-1234":    "+15145551234",
		"+33 6 12 34 56 78": "+33612345678",
		"a@b.c":             "",
		"Desjardins":        "",
		"12345":             "",
	}
	for h, attendu := range cas {
		if got := numeroE164(h); got != attendu {
			t.Errorf("%q : %q, attendu %q", h, got, attendu)
		}
	}
}

func TestTapback(t *testing.T) {
	if e, ajout, ok := tapback(2001, ""); !ok || !ajout || e != "👍" {
		t.Errorf("2001 : %q %v %v", e, ajout, ok)
	}
	if e, ajout, ok := tapback(3000, ""); !ok || ajout || e != "❤️" {
		t.Errorf("3000 : %q %v %v", e, ajout, ok)
	}
	if e, _, ok := tapback(2006, "🔥"); !ok || e != "🔥" {
		t.Errorf("2006 : %q %v", e, ok)
	}
	for _, typ := range []int{0, 1000, 2007, 2006} {
		if _, _, ok := tapback(typ, ""); ok {
			t.Errorf("%d ne doit pas être une réaction", typ)
		}
	}
	if guidCible("p:0/ABC-123") != "ABC-123" || guidCible("bp:ABC") != "ABC" || guidCible("XYZ") != "XYZ" {
		t.Error("guidCible")
	}
}

func TestGuids(t *testing.T) {
	if handleDuGuid("iMessage;-;+15145551234") != "+15145551234" || handleDuGuid("any;+;chat123") != "" {
		t.Error("handleDuGuid")
	}
	if serviceDuGuid("SMS;-;+1514") != "SMS" || serviceDuGuid("any;-;a@b.c") != "iMessage" {
		t.Error("serviceDuGuid")
	}
}

func TestExpliquerOsascript(t *testing.T) {
	if err := expliquerOsascript("execution error: Not authorized to send Apple events to Messages. (-1743)", nil); err != errAutomatisation {
		t.Errorf("-1743 : %v", err)
	}
	if err := expliquerOsascript("execution error: Messages got an error: Can’t get chat id \"x\". (-1728)", nil); err != errChatInconnu {
		t.Errorf("-1728 : %v", err)
	}
	// The message may quote the text sent: it must not appear in the error.
	err := expliquerOsascript("execution error: secret du message (-2700)", nil)
	if strings.Contains(err.Error(), "secret") || !strings.Contains(err.Error(), "-2700") {
		t.Errorf("erreur : %v", err)
	}
}
