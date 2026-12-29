package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMenuDot(t *testing.T) {
	dir, err := os.MkdirTemp("", "jas-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	f := chargerFilClaude(dir)
	f.sortie = io.Discard
	stop := f.demarrerDot()
	defer stop()
	fermer := f.menuDot(context.Background(), dir)
	defer fermer()
	path := filepath.Join(dir, "dots.sock")
	if st, e := os.Stat(path); e != nil || st.Mode().Perm() != 0600 {
		t.Fatal("socket non privé")
	}
	appel := func(req string) map[string]bool {
		t.Helper()
		c, e := net.Dial("unix", path)
		if e != nil {
			t.Fatal(e)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(2 * time.Second))
		io.WriteString(c, req+"\n")
		var rep map[string]bool
		if e = json.NewDecoder(c).Decode(&rep); e != nil {
			t.Fatal(e)
		}
		return rep
	}
	if appel(`{"cmd":"dots_login","session":{}}`)["ok"] {
		t.Fatal("session vide acceptée")
	}
	f.etatDot(true)
	if !appel(`{"cmd":"status"}`)["ready"] {
		t.Fatal("état absent")
	}
	session := filepath.Join(dir, "dots-session.json")
	os.WriteFile(session, []byte("test"), 0600)
	if !appel(`{"cmd":"dots_logout"}`)["ok"] {
		t.Fatal("déconnexion")
	}
	if _, e := os.Stat(session); !os.IsNotExist(e) {
		t.Fatal("session conservée")
	}
	if appel(`{"cmd":"status"}`)["ready"] {
		t.Fatal("encore actif")
	}
	if _, err := os.Stat(f.chemin); err != nil {
		t.Fatal("historique absent")
	}
}
