package main

// Offline tests: a fake instance (httptest), never a real server.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---- Captured output ----

type sortie struct{ buf bytes.Buffer }

func capturer(t *testing.T) *sortie {
	t.Helper()
	s := &sortie{}
	outMu.Lock()
	out = json.NewEncoder(&s.buf)
	outMu.Unlock()
	t.Cleanup(func() {
		outMu.Lock()
		out = json.NewEncoder(os.Stdout)
		outMu.Unlock()
	})
	return s
}

func (s *sortie) evs() []map[string]any {
	outMu.Lock()
	defer outMu.Unlock()
	var l []map[string]any
	for _, ligne := range strings.Split(s.buf.String(), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(ligne), &m) == nil {
			l = append(l, m)
		}
	}
	return l
}

// attendre: the first event "ev" for which ok is true.
func (s *sortie) attendre(t *testing.T, ev string, ok func(map[string]any) bool) map[string]any {
	t.Helper()
	fin := time.Now().Add(5 * time.Second)
	for time.Now().Before(fin) {
		for _, m := range s.evs() {
			if m["ev"] == ev && (ok == nil || ok(m)) {
				return m
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("événement %q jamais reçu ; reçus : %v", ev, s.evs())
	return nil
}

func preparer(t *testing.T) {
	t.Helper()
	t.Setenv("JASETTE_DATA", t.TempDir())
	t.Setenv("JASETTE_MEDIA", filepath.Join(t.TempDir(), "media"))
	espacement, autoriserHTTP = 0, true
	t.Cleanup(func() { espacement, autoriserHTTP = 300*time.Millisecond, false })
}

// ---- Pure functions ----

func TestNormaliserInstance(t *testing.T) {
	for in, want := range map[string]string{
		"mastodon.social":           "https://mastodon.social",
		" https://Mastodon.Social/": "https://mastodon.social",
		"@moi@fosstodon.org":        "https://fosstodon.org",
		"moi@piaille.fr/about":      "https://piaille.fr",
	} {
		if got, err := normaliserInstance(in); err != nil || got != want {
			t.Errorf("%q → %q, %v (voulu %q)", in, got, err, want)
		}
	}
	for _, in := range []string{"", "http://mastodon.social", "pas une adresse", "localhost"} {
		if _, err := normaliserInstance(in); err == nil {
			t.Errorf("%q accepté", in)
		}
	}
}

func TestHTMLEnTexte(t *testing.T) {
	in := `<p><span class="h-card" translate="no"><a href="https://ex.org/@emma" class="u-url mention">@<span>emma</span></a></span> Salut&nbsp;! Regarde <a href="https://exemple.com/un/long/chemin" target="_blank" rel="nofollow noopener"><span class="invisible">https://</span><span class="ellipsis">exemple.com/un/lo</span><span class="invisible">ng/chemin</span></a><br>ligne 2 <a href="https://ex.org/tags/go" class="mention hashtag" rel="tag">#<span>go</span></a></p><p>Paragraphe &amp; fin</p>`
	got := htmlEnTexte(in)
	want := "@emma Salut ! Regarde https://exemple.com/un/long/chemin\nligne 2 #go\n\nParagraphe & fin"
	if got != want {
		t.Fatalf("htmlEnTexte :\n%q\nvoulu\n%q", got, want)
	}
	if htmlEnTexte("a &lt; b") != "a < b" {
		t.Fatal("texte brut")
	}
}

func TestSansMentionsInitiales(t *testing.T) {
	noms := map[string]bool{"emma": true, "bob@ex.org": true}
	if got := sansMentionsInitiales("@emma @bob@ex.org Salut @emma", noms); got != "Salut @emma" {
		t.Fatalf("%q", got)
	}
	if got := sansMentionsInitiales("@inconnu bonjour", noms); got != "@inconnu bonjour" {
		t.Fatalf("%q", got)
	}
}

func TestAvecMentions(t *testing.T) {
	autres := []compte{{Acct: "emma"}, {Acct: "bob@ex.org"}}
	if got := avecMentions("Salut @emma !", autres); got != "@bob@ex.org Salut @emma !" {
		t.Fatalf("%q", got)
	}
	if got := avecMentions("Salut @emmanuel", autres[:1]); got != "@emma Salut @emmanuel" {
		t.Fatalf("%q", got)
	}
}

func TestLireSSE(t *testing.T) {
	flux := ":thump\n\nevent: conversation\ndata: {\"a\":\ndata: 1}\n\n:)\nevent: delete\ndata: 42\r\n\r\ndata: sans type\n\n"
	var got []string
	err := lireSSE(strings.NewReader(flux), func(e, d string) { got = append(got, e+"|"+d) })
	if err != io.EOF {
		t.Fatalf("err %v", err)
	}
	want := []string{"conversation|{\"a\":\n1}", "delete|42", "message|sans type"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("%q", got)
	}
}

func TestLienSuivant(t *testing.T) {
	h := http.Header{}
	h.Set("Link", `<https://ex.org/api/v1/conversations?limit=40&max_id=99>; rel="next", <https://ex.org/api/v1/conversations?min_id=120>; rel="prev"`)
	q := lienSuivant(h)
	if q.Get("max_id") != "99" || q.Get("limit") != "40" {
		t.Fatalf("%v", q)
	}
	if lienSuivant(http.Header{}) != nil {
		t.Fatal("sans Link")
	}
}

func TestReactionsFavoris(t *testing.T) {
	p := newPont(context.Background())
	p.moi = compte{ID: "1", DisplayName: "Moi"}
	p.favoris["s1"] = []compte{{ID: "2", DisplayName: "Emma"}}
	r := p.reactionsDe(&statut{ID: "s1", Favourited: true, FavouritesCount: 3})
	if len(r) != 3 || !r[0].FromMe || r[1].Actor != "2" || r[2].Actor != "" {
		t.Fatalf("%+v", r)
	}
	for _, x := range r {
		if x.Emoji != "❤️" {
			t.Fatal(x.Emoji)
		}
	}
}

func TestRateLimit(t *testing.T) {
	a := newAPI("https://ex.org", "")
	h := http.Header{}
	h.Set("X-RateLimit-Remaining", "0")
	h.Set("X-RateLimit-Reset", time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano))
	if d := a.noterLimite(h, 200); d < 14*time.Minute || d > 15*time.Minute {
		t.Fatalf("attente %v (plafonnée à 15 min)", d)
	}
}

// ---- The fake instance ----

type faux struct {
	t        *testing.T
	srv      *httptest.Server
	mu       sync.Mutex
	defi     string // PKCE challenge seen on /oauth/authorize (from the URL)
	statuts  []map[string]any
	idem     []string
	mediaGet int
	favori   bool
	flux     chan string
}

const jeton = "jeton-secret"

func compteJSON(id, user string) map[string]any {
	return map[string]any{"id": id, "username": user, "acct": user, "display_name": strings.ToUpper(user[:1]) + user[1:], "avatar": ""}
}

func statutJSON(id, auteur, html, reply string) map[string]any {
	m := map[string]any{"id": id, "created_at": fmt.Sprintf("2026-11-29T10:%02d:00.000Z", atoi(id)%60), "visibility": "direct",
		"content": html, "spoiler_text": "", "account": compteJSON(auteur, map[string]string{"1": "moi", "2": "emma"}[auteur]),
		"media_attachments": []any{}, "mentions": []any{map[string]any{"id": "2", "username": "emma", "acct": "emma"}},
		"favourited": false, "favourites_count": 0, "edited_at": nil}
	if reply != "" {
		m["in_reply_to_id"] = reply
	}
	return m
}

func nouveauFaux(t *testing.T) *faux {
	f := &faux{t: t, flux: make(chan string, 4)}
	mux := http.NewServeMux()
	js := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	auth := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer "+jeton {
			w.WriteHeader(401)
			js(w, map[string]string{"error": "The access token is invalid"})
			return false
		}
		return true
	}
	mux.HandleFunc("POST /api/v1/apps", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("redirect_uris") != redirectOOB || r.Form.Get("client_name") != "Jasette" || !strings.Contains(r.Form.Get("scopes"), "write:statuses") {
			w.WriteHeader(422)
			return
		}
		js(w, map[string]string{"client_id": "cid", "client_secret": "csecret"})
	})
	mux.HandleFunc("POST /oauth/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		f.mu.Lock()
		defi := f.defi
		f.mu.Unlock()
		if r.Form.Get("code") != "CODE" || r.Form.Get("client_secret") != "csecret" || defiPKCE(r.Form.Get("code_verifier")) != defi {
			w.WriteHeader(400)
			js(w, map[string]string{"error": "invalid_grant"})
			return
		}
		js(w, map[string]string{"access_token": jeton, "scope": r.Form.Get("scope")})
	})
	mux.HandleFunc("POST /oauth/revoke", func(w http.ResponseWriter, r *http.Request) { js(w, map[string]any{}) })
	mux.HandleFunc("GET /api/v1/accounts/verify_credentials", func(w http.ResponseWriter, r *http.Request) {
		if auth(w, r) {
			js(w, compteJSON("1", "moi"))
		}
	})
	mux.HandleFunc("GET /api/v2/instance", func(w http.ResponseWriter, r *http.Request) {
		js(w, map[string]any{"configuration": map[string]any{"urls": map[string]any{"streaming": strings.Replace(f.srv.URL, "http://", "ws://", 1)}}})
	})
	mux.HandleFunc("GET /api/v1/conversations", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		if r.URL.Query().Get("max_id") == "" {
			w.Header().Set("Link", fmt.Sprintf(`<%s/api/v1/conversations?limit=40&max_id=10>; rel="next"`, f.srv.URL))
			last := statutJSON("13", "2", `<p><span class="h-card"><a href="x" class="u-url mention">@<span>moi</span></a></span> ça va ?</p>`, "12")
			last["mentions"] = []any{map[string]any{"id": "1", "username": "moi", "acct": "moi"}}
			f.mu.Lock()
			for _, s := range f.statuts { // a conversation started from Jasette
				js(w, []any{map[string]any{"id": "c2", "unread": false, "accounts": []any{compteJSON("2", "emma")}, "last_status": s}})
				f.mu.Unlock()
				return
			}
			f.mu.Unlock()
			js(w, []any{map[string]any{"id": "c1", "unread": true, "accounts": []any{compteJSON("2", "emma")}, "last_status": last}})
			return
		}
		js(w, []any{map[string]any{"id": "c0", "unread": false, "accounts": []any{compteJSON("2", "emma"), compteJSON("3", "bob")}, "last_status": statutJSON("5", "1", "<p>vieux</p>", "")}})
	})
	mux.HandleFunc("GET /api/v1/statuses/{id}/context", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) || r.PathValue("id") != "13" {
			w.WriteHeader(404)
			return
		}
		pub := statutJSON("11", "2", "<p>public</p>", "")
		pub["visibility"] = "public"
		js(w, map[string]any{"ancestors": []any{pub, statutJSON("12", "1", `<p><span class="h-card"><a href="x" class="u-url mention">@<span>emma</span></a></span> Coucou</p>`, "11")}, "descendants": []any{}})
	})
	mux.HandleFunc("POST /api/v1/statuses", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		var corps map[string]any
		_ = json.NewDecoder(r.Body).Decode(&corps)
		f.mu.Lock()
		f.idem = append(f.idem, r.Header.Get("Idempotency-Key"))
		id := fmt.Sprintf("2%d", len(f.idem))
		s := statutJSON(id, "1", "<p>"+corps["status"].(string)+"</p>", fmt.Sprint(corps["in_reply_to_id"]))
		s["_corps"] = corps
		f.statuts = append(f.statuts, s)
		f.mu.Unlock()
		js(w, s)
	})
	mux.HandleFunc("POST /api/v2/media", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		fichier, _, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(422)
			return
		}
		b, _ := io.ReadAll(fichier)
		if string(b) != "image" {
			w.WriteHeader(422)
			return
		}
		w.WriteHeader(202)
		js(w, map[string]any{"id": "m1", "url": nil})
	})
	mux.HandleFunc("GET /api/v1/media/m1", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.mediaGet++
		n := f.mediaGet
		f.mu.Unlock()
		if n < 2 {
			w.WriteHeader(206)
			js(w, map[string]any{"id": "m1", "url": nil})
			return
		}
		js(w, map[string]any{"id": "m1", "url": f.srv.URL + "/m1.png"})
	})
	mux.HandleFunc("POST /api/v1/statuses/{id}/favourite", func(w http.ResponseWriter, r *http.Request) {
		s := statutJSON(r.PathValue("id"), "2", "<p>ça va ?</p>", "")
		s["favourited"], s["favourites_count"] = true, 1
		f.mu.Lock()
		f.favori = true
		f.mu.Unlock()
		js(w, s)
	})
	sse := func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		fl := w.(http.Flusher)
		_, _ = io.WriteString(w, ":)\n\n")
		fl.Flush()
		if !strings.HasSuffix(r.URL.Path, "/direct") {
			<-r.Context().Done()
			return
		}
		for {
			select {
			case ev := <-f.flux:
				_, _ = io.WriteString(w, ev)
				fl.Flush()
			case <-r.Context().Done():
				return
			}
		}
	}
	mux.HandleFunc("GET /api/v1/streaming/direct", sse)
	mux.HandleFunc("GET /api/v1/streaming/user/notification", sse)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func TestLoginEtConversations(t *testing.T) {
	preparer(t)
	s := capturer(t)
	f := nouveauFaux(t)
	ctx, annule := context.WithCancel(context.Background())
	defer annule()
	p := newPont(ctx)
	defer p.stop()

	p.dispatch(Cmd{Cmd: "login", Server: f.srv.URL})
	step := s.attendre(t, "login_step", nil)
	u, err := url.Parse(step["url"].(string))
	if err != nil || u.Path != "/oauth/authorize" || u.Query().Get("code_challenge_method") != "S256" || u.Query().Get("redirect_uri") != redirectOOB {
		t.Fatalf("adresse d'autorisation : %v", step["url"])
	}
	f.mu.Lock()
	f.defi = u.Query().Get("code_challenge")
	f.mu.Unlock()
	if apps := loadApps(); apps[f.srv.URL].ClientID != "cid" {
		t.Fatalf("apps.json : %+v", apps)
	}

	// A wrong code: error, then the same step again.
	p.loginCode("MAUVAIS")
	s.attendre(t, "login_step", func(m map[string]any) bool { return m["retry"] == true })
	// The native page's address works as well as the code alone.
	p.loginCode(f.srv.URL + "/oauth/authorize/native?code=CODE")
	s.attendre(t, "paired", nil)
	acc := s.attendre(t, "account", nil)
	if acc["name"] != "Moi" || !strings.HasPrefix(acc["id"].(string), "@moi@") {
		t.Fatalf("account : %v", acc)
	}
	s.attendre(t, "state", func(m map[string]any) bool { return m["state"] == "ready" })
	sess, err := loadSession()
	if err != nil || sess.Token != jeton {
		t.Fatalf("session : %+v %v", sess, err)
	}
	if st, _ := os.Stat(sessionPath()); st.Mode().Perm() != 0o600 {
		t.Fatalf("session.json %v", st.Mode())
	}

	// The list: two pages through the Link header.
	l := s.attendre(t, "conversations", nil)
	items := l["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("conversations : %v", items)
	}
	c1 := items[0].(map[string]any)
	if c1["id"] != "c1" || c1["name"] != "Emma" || c1["unread"] != true || c1["preview"] != "ça va ?" || c1["group"] != false {
		t.Fatalf("c1 : %v", c1)
	}
	if c0 := items[1].(map[string]any); c0["group"] != true || c0["from_me"] != true {
		t.Fatalf("c0 : %v", c0)
	}

	// History: the thread, direct statuses only, without the opening mentions.
	p.messages(Cmd{Conv: "c1"})
	ms := s.attendre(t, "messages", func(m map[string]any) bool { return m["conv"] == "c1" })
	msgs := ms["items"].([]any)
	if len(msgs) != 2 {
		t.Fatalf("messages : %v", msgs)
	}
	m0, m1 := msgs[0].(map[string]any), msgs[1].(map[string]any)
	if m0["text"] != "Coucou" || m0["from_me"] != true || m1["text"] != "ça va ?" || m1["sender"] != "Emma" || m1["reply_to"] != "12" {
		t.Fatalf("fil : %v / %v", m0, m1)
	}

	// Sending: direct, mentions, reply to the last status, idempotency.
	p.send(Cmd{Conv: "c1", Text: "Très bien", TmpID: "tmp1"})
	s.attendre(t, "sent", func(m map[string]any) bool { return m["tmp_id"] == "tmp1" && m["ok"] == true })
	f.mu.Lock()
	corps := f.statuts[0]["_corps"].(map[string]any)
	idem := f.idem[0]
	f.mu.Unlock()
	if corps["visibility"] != "direct" || corps["status"] != "@emma Très bien" || corps["in_reply_to_id"] != "13" || idem != "tmp1" {
		t.Fatalf("envoi : %v %q", corps, idem)
	}
	s.attendre(t, "message", func(m map[string]any) bool {
		it := m["item"].(map[string]any)
		return it["tmp_id"] == "tmp1" && it["text"] == "Très bien"
	})

	// Favourite = ❤️.
	p.react(Cmd{Conv: "c1", ID: "13", Emoji: "👍"})
	s.attendre(t, "message", func(m map[string]any) bool {
		it := m["item"].(map[string]any)
		r, _ := it["reactions"].([]any)
		return it["id"] == "13" && len(r) == 1 && r[0].(map[string]any)["emoji"] == "❤️"
	})

	// Live: a conversation event on the direct stream becomes a message.
	nouveau := statutJSON("14", "2", "<p>en direct</p>", "13")
	b, _ := json.Marshal(map[string]any{"id": "c1", "unread": true, "accounts": []any{compteJSON("2", "emma")}, "last_status": nouveau})
	f.flux <- "event: conversation\ndata: " + string(b) + "\n\n"
	s.attendre(t, "message", func(m map[string]any) bool {
		return m["item"].(map[string]any)["text"] == "en direct"
	})

	// No channels on Mastodon.
	p.dispatch(Cmd{Cmd: "chercher_salons", Req: "r1"})
	s.attendre(t, "error", func(m map[string]any) bool { return m["code"] == "non_pris_en_charge" && m["req"] == "r1" })
}

func TestEnvoiMedia(t *testing.T) {
	preparer(t)
	s := capturer(t)
	f := nouveauFaux(t)
	p := newPont(context.Background())
	p.a = newAPI(f.srv.URL, jeton)
	p.moi = compte{ID: "1", Username: "moi"}
	p.convs["c1"] = &convM{ID: "c1", Accounts: []compte{{ID: "2", Username: "emma", Acct: "emma"}}}
	chemin := filepath.Join(t.TempDir(), "photo.png")
	_ = os.WriteFile(chemin, []byte("image"), 0o600)
	p.sendMedia(Cmd{Conv: "c1", Path: chemin, Mime: "image/png", TmpID: "t2"})
	s.attendre(t, "sent", func(m map[string]any) bool { return m["tmp_id"] == "t2" && m["ok"] == true })
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.mediaGet < 2 {
		t.Fatalf("traitement du média non attendu : %d", f.mediaGet)
	}
	ids, _ := f.statuts[0]["_corps"].(map[string]any)["media_ids"].([]any)
	if len(ids) != 1 || ids[0] != "m1" {
		t.Fatalf("media_ids : %v", f.statuts[0]["_corps"])
	}
}

func TestNouvelleConversation(t *testing.T) {
	preparer(t)
	s := capturer(t)
	f := nouveauFaux(t)
	p := newPont(context.Background())
	p.a = newAPI(f.srv.URL, jeton)
	p.moi = compte{ID: "1", Username: "moi"}
	p.comptes["2"] = compte{ID: "2", Username: "emma", Acct: "emma"}
	p.newChat(Cmd{Number: "2"})
	c := s.attendre(t, "conversation", func(m map[string]any) bool { return m["open"] == true })
	if id := c["item"].(map[string]any)["id"]; id != "nouveau:2" {
		t.Fatalf("id local : %v", id)
	}
	p.send(Cmd{Conv: "nouveau:2", Text: "Bonjour", TmpID: "t3"})
	s.attendre(t, "deleted", func(m map[string]any) bool { return m["conv"] == "nouveau:2" })
	s.attendre(t, "conversation", func(m map[string]any) bool {
		return m["open"] == true && m["item"].(map[string]any)["id"] == "c2"
	})
	f.mu.Lock()
	corps := f.statuts[0]["_corps"].(map[string]any)
	f.mu.Unlock()
	if corps["status"] != "@emma Bonjour" || corps["in_reply_to_id"] != nil {
		t.Fatalf("premier message : %v", corps)
	}
}

func TestTelechargementRefuse(t *testing.T) {
	preparer(t)
	s := capturer(t)
	p := newPont(context.Background())
	p.hotes["ex.org"] = true
	k, _ := json.Marshal(cleMedia{URL: "https://ailleurs.example/x.png"})
	p.download(Cmd{MediaID: "x", Key: k})
	m := s.attendre(t, "media", nil)
	if m["error"] == nil {
		t.Fatalf("hôte inconnu accepté : %v", m)
	}
}

func atoi(s string) int {
	n := 0
	for _, c := range s {
		n = n*10 + int(c-'0')
	}
	return n
}

func TestCitationReponse(t *testing.T) {
	p := newPont(context.Background())
	p.moi = compte{ID: "1", DisplayName: "Moi"}
	emma := compte{ID: "2", DisplayName: "Emma"}
	p.convertir("c", &statut{ID: "10", Account: p.moi, Content: "<p>première</p>"})
	p.convertir("c", &statut{ID: "11", Account: emma, Content: "<p>deuxième</p>", InReplyToID: "10"})
	// The status right before: no quote (a direct thread chains them all).
	if m := p.convertir("c", &statut{ID: "12", Account: emma, Content: "<p>suite</p>", InReplyToID: "11"}); m.Text != "suite" || m.ReplyTo != "11" {
		t.Fatalf("suite : %q", m.Text)
	}
	// A reply to an older status: the quote line, built from the raw status.
	m := p.convertir("c", &statut{ID: "13", Account: emma, Content: "<p>oui</p>", InReplyToID: "10"})
	if m.Text != "↪ Vous : première\noui" || sansCitation(m) != "oui" {
		t.Fatalf("réponse : %q", m.Text)
	}
	m = p.convertir("c", &statut{ID: "14", Account: p.moi, Content: "<p>vu</p>", InReplyToID: "11"})
	if m.Text != "↪ Emma : deuxième\nvu" {
		t.Fatalf("ma réponse : %q", m.Text)
	}
	if l := ligneCitation("", strings.Repeat("a", 81)); l != "↪ « "+strings.Repeat("a", 80)+"… »\n" {
		t.Fatalf("longue : %q", l)
	}
}
