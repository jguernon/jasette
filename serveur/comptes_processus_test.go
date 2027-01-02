//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Exercise the production subprocess launcher without contacting a provider.
func TestCompteProcessusIsole(t *testing.T) {
	d := t.TempDir()
	b := mcBancNeuf(t, d, "telegram")
	m := b.m
	m.lancer = mcLancer
	m.bin = filepath.Join(d, "pont-test")
	m.env = append(os.Environ(), "JASETTE_DATA="+d, "JASETTE_MEDIA="+d, "TEST_RACINE="+d)
	if err := os.MkdirAll(filepath.Join(d, "telegram"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "telegram", "api.json"), []byte("configuration"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(m.bin, []byte(`#!/bin/sh
set -eu
test "$JASETTE_COMPTE" = 2
test "$JASETTE_DATA" = "$TEST_RACINE/comptes/telegram/2"
test "$JASETTE_MEDIA" = "$TEST_RACINE/media/comptes/telegram-2"
test "$(cat "$JASETTE_DATA/telegram/api.json")" = configuration
while IFS= read -r line; do
 case "$line" in
 *'"cmd":"login"'*) echo '{"ev":"state","state":"ready"}'
 echo '{"ev":"account","id":"222","name":"B"}' ;;
 *'"cmd":"conversations"'*) echo '{"ev":"conversations","items":[{"id":"u123","time":10}]}' ;;
 *'"cmd":"read"'*) echo '{"ev":"echo","cmd":'"$line"'}' ;;
 esac
done
`), 0700); err != nil {
		t.Fatal(err)
	}
	b.dire("1", `{"ev":"account","id":"111","name":"A"}`)
	b.dire("1", `{"ev":"state","state":"ready"}`)
	b.cmd(`{"cmd":"login","compte":"nouveau","number":"+15550101"}`)
	b.sort(`{"ev":"conversations","items":[{"id":"2~u123","time":10,"account":"B"}]}`)
	b.cmd(`{"cmd":"read","conv":"2~u123"}`)
	b.sort(`{"ev":"echo","cmd":{"cmd":"read","conv":"u123"}}`)
}
