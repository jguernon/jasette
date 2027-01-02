package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestJasetteVersion(t *testing.T) {
	cargo, err := os.ReadFile("../Cargo.toml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.SplitN(string(cargo), "[dependencies]", 2)[0], "\nversion = \""+jasetteVersion+"\"\n") {
		t.Fatal("Mettre à jour jasetteVersion dans identite.go")
	}
}

func TestJasetteUserAgent(t *testing.T) {
	orig := http.DefaultClient.Transport
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if v := r.Header.Values("User-Agent"); len(v) != 1 || v[0] != jasetteUA {
			t.Errorf("UA sur %s: %v", r.URL.Path, v)
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/media", 302)
			return
		}
		fmt.Fprint(w, "{}")
	}))
	defer srv.Close()
	for _, token := range []string{"", "test-only"} {
		s, err := sessionDiscord(token)
		if err != nil {
			t.Fatal(err)
		}
		if s.GatewayHTTPClient == http.DefaultClient || http.DefaultClient.Transport != orig {
			t.Fatal("client global modifié")
		}
		if _, err := s.RequestWithBucketID("GET", srv.URL+"/rest", nil, "test"); err != nil {
			t.Fatal(err)
		}
		for _, cli := range []*http.Client{s.Client, s.GatewayHTTPClient, (&Pont{}).httpClient(), {Transport: jasetteTransport{http.DefaultTransport}}} {
			req, _ := http.NewRequest("GET", srv.URL+"/redirect", nil)
			req.Header.Set("User-Agent", "old")
			res, err := cli.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			res.Body.Close()
			if req.UserAgent() != "old" {
				t.Fatal("requête d'origine modifiée")
			}
		}
	}
}

func TestRefusDiscord(t *testing.T) {
	for _, status := range []int{401, 403, 503} {
		err := &discordgo.RESTError{Response: &http.Response{StatusCode: status}}
		if refusDiscord(err) != (status != 503) {
			t.Fatal(status)
		}
	}
}
