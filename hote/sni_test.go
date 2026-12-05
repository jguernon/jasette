package main

import (
	"crypto/tls"
	"net"
	"testing"
	"time"
)

// The SNI is read from a real ClientHello, and the bytes read are given back.
func TestLireSNI(t *testing.T) {
	a, b := net.Pipe()
	go func() {
		c := tls.Client(a, &tls.Config{ServerName: "bob1234-srv.jasette.net", InsecureSkipVerify: true})
		_ = c.SetDeadline(time.Now().Add(2 * time.Second))
		_ = c.Handshake()
	}()
	_ = b.SetDeadline(time.Now().Add(2 * time.Second))
	nom, lus, err := lireSNI(b)
	if err != nil || nom != "bob1234-srv.jasette.net" {
		t.Fatalf("nom %q, err %v", nom, err)
	}
	if len(lus) < 5 || lus[0] != 0x16 {
		t.Fatalf("ClientHello non conservé (%d octets)", len(lus))
	}
}
