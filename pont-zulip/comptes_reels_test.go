package main

// The real program, started for real, with two organisations: the second
// account is a second process (comptes.go).

import (
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fauxTLS: a fake organisation over https, and its certificate in <dir>.
func fauxTLS(t *testing.T, dir string) *fauxZulip {
	f := &fauxZulip{t: t, evs: make(chan []map[string]any, 16), abonnes: map[int]bool{12: true}}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(f.servir))
	t.Cleanup(f.srv.CloseClientConnections)
	b := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.srv.Certificate().Raw})
	if err := os.WriteFile(filepath.Join(dir, "ca.pem"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

type programme struct {
	cmd    *exec.Cmd
	entree io.WriteCloser
	c      *capture
}

func lancerPont(t *testing.T, bin, dir string) *programme {
	t.Helper()
	p := &programme{cmd: exec.Command(bin), c: &capture{}}
	p.cmd.Env = append(os.Environ(), "JASETTE_DATA="+filepath.Join(dir, "data"), "JASETTE_MEDIA="+filepath.Join(dir, "media"),
		"SSL_CERT_FILE="+filepath.Join(dir, "ca.pem"))
	p.cmd.Stdout = p.c
	p.entree, _ = p.cmd.StdinPipe()
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.cmd.Process.Kill() })
	return p
}

func (p *programme) dire(v map[string]any) {
	b, _ := json.Marshal(v)
	_, _ = p.entree.Write(append(b, '\n'))
}

func (p *programme) finir(t *testing.T) {
	t.Helper()
	_ = p.entree.Close()
	fini := make(chan struct{})
	go func() { _ = p.cmd.Wait(); close(fini) }()
	select {
	case <-fini:
	case <-time.After(15 * time.Second):
		t.Fatal("le pont ne s'arrête pas quand l'application se ferme")
	}
}

func nComptes(n int, etat string) func(map[string]any) bool {
	return func(m map[string]any) bool {
		l, _ := m["items"].([]any)
		if m["ev"] != "comptes" || len(l) != n {
			return false
		}
		for _, x := range l {
			if x.(map[string]any)["state"] != etat {
				return false
			}
		}
		return true
	}
}

func TestDeuxVraisProcessus(t *testing.T) {
	if testing.Short() {
		t.Skip("lance de vrais processus")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "jasette-zulip")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	un, deux := fauxTLS(t, dir), fauxTLS(t, dir)
	p := lancerPont(t, bin, dir)
	p.c.attendre(t, "hello", ev("hello"))

	p.dire(map[string]any{"cmd": "login", "server": un.srv.URL, "email": "jo@x.org", "password": "bon"})
	p.c.attendre(t, "un compte", nComptes(1, "ready"))
	p.dire(map[string]any{"cmd": "login", "compte": "nouveau", "server": deux.srv.URL, "email": "jo@x.org", "password": "mauvais"})
	p.c.attendre(t, "refus", ev("error"))
	p.dire(map[string]any{"cmd": "login", "compte": "nouveau", "server": deux.srv.URL, "email": "jo@x.org", "password": "bon"})
	p.c.attendre(t, "deux comptes", nComptes(2, "ready"))

	// Both organisations have the same ids: the lists must not mix them up.
	var id1, id2 string
	p.c.attendre(t, "les conversations des deux", func(m map[string]any) bool {
		if m["ev"] != "conversations" {
			return false
		}
		id1, id2 = "", ""
		for _, x := range m["items"].([]any) {
			c := x.(map[string]any)
			if c["account"] == nil {
				return false
			}
			if id := c["id"].(string); strings.Contains(id, "~") {
				id2 = id
			} else {
				id1 = id
			}
		}
		return id1 != "" && id2 != ""
	})
	avant1, avant2 := len(un.vues("POST", "/api/v1/messages")), len(deux.vues("POST", "/api/v1/messages"))
	p.dire(map[string]any{"cmd": "send", "conv": id2, "text": "allo", "tmp_id": "t1"})
	for i := 0; i < 300 && len(deux.vues("POST", "/api/v1/messages")) == avant2; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if len(deux.vues("POST", "/api/v1/messages")) != avant2+1 || len(un.vues("POST", "/api/v1/messages")) != avant1 {
		t.Fatal("le message n'est pas parti du deuxième compte")
	}
	p.finir(t)

	// Started again: both come back by themselves.
	p = lancerPont(t, bin, dir)
	p.c.attendre(t, "les deux comptes de retour", nComptes(2, "ready"))
	p.dire(map[string]any{"cmd": "unpair", "compte": "2"})
	p.c.attendre(t, "un seul compte", nComptes(1, "ready"))
	p.c.attendre(t, "ses conversations retirées", func(m map[string]any) bool {
		c, _ := m["conv"].(string)
		return m["ev"] == "deleted" && strings.HasPrefix(c, "2~")
	})
	p.finir(t)
	if _, err := os.Stat(filepath.Join(dir, "data", "comptes", "zulip", "2")); !os.IsNotExist(err) {
		t.Fatal("le dossier du compte retiré reste")
	}
}

// JASETTE_FAUX_ZULIP=<dir>: two fake organisations that stay up, to see the
// apps by hand. Their addresses go to <dir>/adresses.
func TestFauxQuiRestent(t *testing.T) {
	dir := os.Getenv("JASETTE_FAUX_ZULIP")
	if dir == "" {
		t.Skip("à la main seulement")
	}
	un, deux := fauxTLS(t, dir), fauxTLS(t, dir)
	_ = os.WriteFile(filepath.Join(dir, "adresses"), []byte(un.srv.URL+"\n"+deux.srv.URL+"\n"), 0o600)
	time.Sleep(9 * time.Minute)
}
