package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The token in the path wins over any Authorization header; refusals carry
// no WWW-Authenticate; a valid token never gets 429.
func TestMCPJetonDuChemin(t *testing.T) {
	delaiRefusMCP = 0
	m := &ServiceMCP{
		cfg:   ConfigMCP{Ouvert: true, Jeton: "bonjeton"},
		refus: nouveauLimiteur(20, 10*time.Minute),
		handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "" || r.URL.Path != mcpChemin {
				t.Errorf("requête transmise : %q %q", r.URL.Path, r.Header.Get("Authorization"))
			}
			w.WriteHeader(200)
		}),
	}
	appel := func(chemin, bearer string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", chemin, nil)
		r.RemoteAddr = "127.0.0.1:5555"
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		w := httptest.NewRecorder()
		m.ServeHTTP(w, r)
		return w
	}
	if c := appel(mcpChemin+"/bonjeton", "").Code; c != 200 {
		t.Fatalf("sans Authorization : %d", c)
	}
	if c := appel(mcpChemin+"/bonjeton", "abc123autre").Code; c != 200 {
		t.Fatalf("Bearer étranger : %d", c)
	}
	if c := appel(mcpChemin, "bonjeton").Code; c != 200 {
		t.Fatalf("Bearer seul : %d", c)
	}
	w := appel(mcpChemin+"/mauvais", "")
	if w.Code != 401 || w.Header().Get("WWW-Authenticate") != "" {
		t.Fatalf("mauvais jeton : %d %q", w.Code, w.Header().Get("WWW-Authenticate"))
	}
	if c := appel(mcpChemin+"/mauvais", "bonjeton").Code; c != 401 {
		t.Fatalf("mauvais chemin + bon Bearer : %d", c)
	}
	for i := 0; i < 20; i++ {
		m.refus.permis("127.0.0.1")
	}
	if c := appel(mcpChemin+"/mauvais", "").Code; c != 429 {
		t.Fatalf("après 20 refus, mauvais jeton : %d", c)
	}
	if c := appel(mcpChemin+"/bonjeton", "abc123autre").Code; c != 200 {
		t.Fatalf("après 20 refus, bon jeton : %d", c)
	}
}

func TestClientMCPDerriereProxy(t *testing.T) {
	r := httptest.NewRequest("POST", "/mcp", nil)
	r.RemoteAddr = "127.0.0.1:1"
	r.Header.Set("X-Forwarded-For", "203.0.113.7, 10.0.0.1")
	if c := clientMCP(r); c != "203.0.113.7" {
		t.Fatal(c)
	}
	r.RemoteAddr = "198.51.100.2:1" // not loopback: XFF ignored
	if c := clientMCP(r); c != "198.51.100.2" {
		t.Fatal(c)
	}
}
