package main

import (
	"io"
	"net"
	"testing"
)

// lireMandataire: the PROXY line gives the real address, a TLS start is
// handed back whole, anything else beginning with « P » is refused.
func TestLireMandataire(t *testing.T) {
	essai := func(envoi string) (net.Conn, error, func()) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			c, err := net.Dial("tcp", ln.Addr().String())
			if err != nil {
				return
			}
			_, _ = c.Write([]byte(envoi))
			_ = c.Close()
		}()
		brut, err := ln.Accept()
		if err != nil {
			t.Fatal(err)
		}
		c, err := lireMandataire(brut)
		return c, err, func() { _ = brut.Close(); _ = ln.Close() }
	}

	c, err, fin := essai("PROXY TCP4 203.0.113.7 127.0.0.1 51234 47800\r\n\x16suite")
	if err != nil {
		t.Fatalf("ligne PROXY refusée : %v", err)
	}
	if h := hoteDe(c.RemoteAddr()); h != "203.0.113.7" {
		t.Errorf("adresse = %q, attendu 203.0.113.7", h)
	}
	if reste, _ := io.ReadAll(c); string(reste) != "\x16suite" {
		t.Errorf("après la ligne : %q", reste)
	}
	fin()

	c, err, fin = essai("\x16\x03\x01bonjour")
	if err != nil {
		t.Fatalf("début TLS refusé : %v", err)
	}
	if h := hoteDe(c.RemoteAddr()); h != "127.0.0.1" {
		t.Errorf("adresse = %q, attendu 127.0.0.1", h)
	}
	if reste, _ := io.ReadAll(c); string(reste) != "\x16\x03\x01bonjour" {
		t.Errorf("octets rendus : %q", reste)
	}
	fin()

	for _, mauvais := range []string{"PROXY n'importe quoi\r\n", "PROXY TCP4 pasuneip 127.0.0.1 1 2\r\n", "POST / HTTP/1.1\r\n"} {
		if _, err, fin := essai(mauvais); err == nil {
			t.Errorf("%q aurait dû être refusé", mauvais)
			fin()
		} else {
			fin()
		}
	}
}
