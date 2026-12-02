package main

import (
	"os"
	"path/filepath"
	"testing"
)

// refusDepot: send_media, create_group's and set_group_photo's photo only
// read uploads.
func TestRefusDepot(t *testing.T) {
	racine := t.TempDir()
	depots := filepath.Join(racine, "depots")
	if err := os.MkdirAll(depots, 0o700); err != nil {
		t.Fatal(err)
	}
	dedans := filepath.Join(depots, "a.jpg")
	dehors := filepath.Join(racine, "secret.jpg")
	for _, f := range []string{dedans, dehors} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cas := []struct {
		cmd, path, photo string
		refus            bool
	}{
		{"send_media", dedans, "", false},
		{"send_media", dehors, "", true},
		{"send_media", "", "", true},
		{"create_group", "", "", false},
		{"create_group", "", dedans, false},
		{"create_group", "", dehors, true},
		{"create_group", "", "a.jpg", true},
		{"create_group", "", depots + "/../secret.jpg", true},
		{"set_group_photo", "", dedans, false},
		{"set_group_photo", "", "", true},
		{"set_group_photo", "", dehors, true},
		{"set_group_photo", dehors, "", true},
		{"set_group_photo", "", depots + "/../secret.jpg", true},
		{"send", "", dehors, false},
	}
	for _, c := range cas {
		if got := refusDepot(depots, c.cmd, c.path, c.photo) != ""; got != c.refus {
			t.Errorf("%s path=%q photo=%q : refus=%v, attendu %v", c.cmd, c.path, c.photo, got, c.refus)
		}
	}
}
