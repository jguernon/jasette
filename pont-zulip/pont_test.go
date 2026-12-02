package main

// Offline tests: a fake Zulip server (httptest) plays the organisation;
// nothing goes to a real server.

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

	"github.com/rs/zerolog"
)

// ---- What the bridge writes ----

type capture struct {
	mu  sync.Mutex
	evs []map[string]any
}

func (c *capture) Write(b []byte) (int, error) {
	for _, l := range bytes.Split(b, []byte("\n")) {
		if len(bytes.TrimSpace(l)) == 0 {
			continue
		}
		var m map[string]any
		if json.Unmarshal(l, &m) == nil {
			c.mu.Lock()
			c.evs = append(c.evs, m)
			c.mu.Unlock()
		}
	}
	return len(b), nil
}

func (c *capture) tous(ev string) []map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []map[string]any
	for _, m := range c.evs {
		if m["ev"] == ev {
			out = append(out, m)
		}
	}
	return out
}

func (c *capture) vider() {
	c.mu.Lock()
	c.evs = nil
	c.mu.Unlock()
}

// attendre: until pred finds an event (5 s at most).
func (c *capture) attendre(t *testing.T, quoi string, pred func(map[string]any) bool) map[string]any {
	t.Helper()
	fin := time.Now().Add(5 * time.Second)
	for time.Now().Before(fin) {
		c.mu.Lock()
		for _, m := range c.evs {
			if pred(m) {
				c.mu.Unlock()
				return m
			}
		}
		c.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("pas d'événement : %s", quoi)
	return nil
}

func ev(nom string) func(map[string]any) bool {
	return func(m map[string]any) bool { return m["ev"] == nom }
}

// ---- The fake Zulip ----

type requete struct {
	Method, Path string
	Form         url.Values
}

type fauxZulip struct {
	t        *testing.T
	srv      *httptest.Server
	mu       sync.Mutex
	requetes []requete
	evs      chan []map[string]any
	expirer  bool
	inscrits int
	abonnes  map[int]bool
}

func nouveauFaux(t *testing.T) *fauxZulip {
	f := &fauxZulip{t: t, evs: make(chan []map[string]any, 16), abonnes: map[int]bool{12: true}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.servir))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fauxZulip) vues(method, prefixe string) []requete {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []requete
	for _, r := range f.requetes {
		if r.Method == method && strings.HasPrefix(r.Path, prefixe) {
			out = append(out, r)
		}
	}
	return out
}

func repondre(w http.ResponseWriter, code int, v map[string]any) {
	if _, ok := v["result"]; !ok {
		v["result"] = "success"
		v["msg"] = ""
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func erreurZ(w http.ResponseWriter, code int, zcode, msg string) {
	repondre(w, code, map[string]any{"result": "error", "code": zcode, "msg": msg})
}

func msgFlux(id, sender int, topic, texte string) map[string]any {
	return map[string]any{"id": id, "sender_id": sender, "sender_full_name": map[int]string{1: "Jo", 2: "Emma", 3: "Luc"}[sender],
		"content": texte, "timestamp": 1700000000 + id, "type": "stream", "stream_id": 12, "subject": topic,
		"display_recipient": "général", "reactions": []any{}, "flags": []string{}}
}

func msgDirect(id, sender int, ids []int, texte string) map[string]any {
	var dest []map[string]any
	for _, x := range ids {
		dest = append(dest, map[string]any{"id": x, "email": fmt.Sprintf("u%d@x.org", x), "full_name": "?"})
	}
	return map[string]any{"id": id, "sender_id": sender, "sender_full_name": "Emma", "content": texte,
		"timestamp": 1700000000 + id, "type": "private", "display_recipient": dest, "reactions": []any{}, "flags": []string{}}
}

func (f *fauxZulip) servir(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		// Like Zulip (Django's parsing extended to DELETE bodies).
		b, _ := io.ReadAll(r.Body)
		r.Form, _ = url.ParseQuery(string(b))
	} else {
		_ = r.ParseForm()
	}
	f.mu.Lock()
	f.requetes = append(f.requetes, requete{r.Method, r.URL.Path, r.Form})
	f.mu.Unlock()
	if r.URL.Path == "/api/v1/fetch_api_key" {
		if r.PostForm.Get("username") == "jo@x.org" && r.PostForm.Get("password") == "bon" {
			repondre(w, 200, map[string]any{"api_key": "CLE", "email": "jo@x.org"})
		} else {
			erreurZ(w, 401, "AUTHENTICATION_FAILED", "Your username or password is incorrect")
		}
		return
	}
	if u, k, ok := r.BasicAuth(); !ok || u != "jo@x.org" || k != "CLE" {
		erreurZ(w, 401, "UNAUTHORIZED", "Invalid API key")
		return
	}
	p := r.URL.Path
	switch {
	case p == "/api/v1/users/me":
		repondre(w, 200, map[string]any{"user_id": 1, "full_name": "Jo", "email": "jo@x.org"})
	case p == "/api/v1/server_settings":
		repondre(w, 200, map[string]any{"realm_name": "Exemple"})
	case p == "/api/v1/register":
		f.mu.Lock()
		f.inscrits++
		n := f.inscrits
		var subs []map[string]any
		for id := range f.abonnes {
			subs = append(subs, map[string]any{"stream_id": id, "name": map[int]string{12: "général", 13: "golang"}[id], "color": "#76ce90"})
		}
		f.mu.Unlock()
		repondre(w, 200, map[string]any{
			"queue_id": fmt.Sprintf("q%d", n), "last_event_id": -1,
			"subscriptions": subs,
			"realm_users": []map[string]any{{"user_id": 1, "full_name": "Jo", "email": "jo@x.org"},
				{"user_id": 2, "full_name": "Emma", "email": "emma@x.org"}, {"user_id": 3, "full_name": "Luc", "email": "luc@x.org"}},
			"unread_msgs": map[string]any{
				"streams":  []map[string]any{{"stream_id": 12, "topic": "bonjour", "unread_message_ids": []int{101}}},
				"pms":      []map[string]any{{"other_user_id": 2, "unread_message_ids": []int{201}}},
				"huddles":  []map[string]any{{"user_ids_string": "1,2,3", "unread_message_ids": []int{301}}},
				"mentions": []int{101},
			},
			"recent_private_conversations": []map[string]any{{"max_message_id": 201, "user_ids": []int{2}}, {"max_message_id": 301, "user_ids": []int{2, 3}}},
		})
	case p == "/api/v1/events":
		f.mu.Lock()
		expirer := f.expirer && r.Form.Get("queue_id") == "q1"
		f.mu.Unlock()
		if expirer {
			erreurZ(w, 400, "BAD_EVENT_QUEUE_ID", "Bad event queue id: q1")
			return
		}
		select {
		case evs := <-f.evs:
			repondre(w, 200, map[string]any{"events": evs})
		case <-time.After(100 * time.Millisecond):
			repondre(w, 200, map[string]any{"events": []any{}})
		case <-r.Context().Done():
		}
	case p == "/api/v1/messages" && r.Method == http.MethodGet:
		narrow := r.Form.Get("narrow")
		switch {
		case strings.Contains(narrow, `"topic"`) && r.Form.Get("anchor") == "newest":
			repondre(w, 200, map[string]any{"messages": []any{msgFlux(99, 2, "bonjour", "salut"), msgFlux(100, 1, "bonjour", "coucou"),
				msgFlux(101, 2, "bonjour", "@**Jo** tu viens ?")}, "found_oldest": false})
		case strings.Contains(narrow, `"topic"`):
			repondre(w, 200, map[string]any{"messages": []any{msgFlux(98, 3, "bonjour", "premier")}, "found_oldest": true})
		case strings.Contains(narrow, `"search"`):
			repondre(w, 200, map[string]any{"messages": []any{msgFlux(100, 1, "bonjour", "coucou")}, "found_oldest": true})
		case strings.Contains(narrow, `"dm"`):
			repondre(w, 200, map[string]any{"messages": []any{msgDirect(201, 2, []int{1, 2}, "allô")}, "found_oldest": true})
		default:
			repondre(w, 200, map[string]any{"messages": []any{msgFlux(101, 2, "bonjour", "@**Jo** tu viens ?")}, "found_oldest": true})
		}
	case p == "/api/v1/messages" && r.Method == http.MethodPost:
		repondre(w, 200, map[string]any{"id": 500})
	case p == "/api/v1/messages/flags":
		repondre(w, 200, map[string]any{"messages": []int{}})
	case strings.HasPrefix(p, "/api/v1/messages/"):
		repondre(w, 200, map[string]any{})
	case strings.HasPrefix(p, "/api/v1/users/me/") && strings.HasSuffix(p, "/topics"):
		var topics []map[string]any
		for i := 0; i < 20; i++ {
			topics = append(topics, map[string]any{"name": fmt.Sprintf("sujet %02d", i), "max_id": 50 + i})
		}
		topics = append(topics, map[string]any{"name": "bonjour", "max_id": 101})
		repondre(w, 200, map[string]any{"topics": topics})
	case p == "/api/v1/streams":
		streams := []map[string]any{
			{"stream_id": 12, "name": "général", "description": "Tout", "subscriber_count": 50},
			{"stream_id": 13, "name": "golang", "description": "Le langage Go", "subscriber_count": 30},
			{"stream_id": 14, "name": "secret", "description": "", "invite_only": true, "subscriber_count": 3},
		}
		for i := 0; i < 7; i++ {
			streams = append(streams, map[string]any{"stream_id": 20 + i, "name": fmt.Sprintf("aide-%d", i), "description": "Entraide", "subscriber_count": 10 - i})
		}
		repondre(w, 200, map[string]any{"streams": streams})
	case p == "/api/v1/users/me/subscriptions" && r.Method == http.MethodPost:
		var subs []map[string]string
		_ = json.Unmarshal([]byte(r.PostForm.Get("subscriptions")), &subs)
		if len(subs) == 1 && subs[0]["name"] == "secret" {
			repondre(w, 200, map[string]any{"subscribed": map[string]any{}, "unauthorized": []string{"secret"}})
			return
		}
		f.mu.Lock()
		f.abonnes[13] = true
		f.mu.Unlock()
		repondre(w, 200, map[string]any{"subscribed": map[string]any{"jo@x.org": []string{"golang"}}})
	case p == "/api/v1/users/me/subscriptions" && r.Method == http.MethodDelete:
		repondre(w, 200, map[string]any{"removed": []string{"golang"}, "not_removed": []string{}})
	default:
		erreurZ(w, 404, "BAD_REQUEST", "inconnu "+p)
	}
}

// ---- Harness ----

func preparer(t *testing.T) (*Pont, *fauxZulip, *capture) {
	t.Helper()
	httpLocalPermis, pace = true, 0
	log = zerolog.Nop()
	dir := t.TempDir()
	t.Setenv("JASETTE_DATA", dir)
	t.Setenv("JASETTE_MEDIA", filepath.Join(dir, "media"))
	c := &capture{}
	outMu.Lock()
	out = json.NewEncoder(c)
	outMu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return newPont(ctx), nouveauFaux(t), c
}

func connecter(t *testing.T) (*Pont, *fauxZulip, *capture) {
	p, f, c := preparer(t)
	p.login(Cmd{Server: f.srv.URL, Email: "jo@x.org", Password: "bon"})
	c.attendre(t, "ready", func(m map[string]any) bool { return m["ev"] == "state" && m["state"] == "ready" })
	// The topics are loaded: the list with 15 "sujet" topics.
	c.attendre(t, "liste avec sujets", func(m map[string]any) bool {
		if m["ev"] != "conversations" {
			return false
		}
		for _, it := range m["items"].([]any) {
			if it.(map[string]any)["id"] == "t12:sujet 19" {
				return true
			}
		}
		return false
	})
	return p, f, c
}

func convDans(m map[string]any, id string) map[string]any {
	for _, it := range m["items"].([]any) {
		if o := it.(map[string]any); o["id"] == id {
			return o
		}
	}
	return nil
}

// ---- Tests ----

func TestIdentifiants(t *testing.T) {
	if topicID(12, "a:b") != "t12:a:b" || directID([]int{2, 3}) != "d2,3" {
		t.Fatal("ids")
	}
	s, tp, _, ok := parseConv("t12:a:b")
	if !ok || s != 12 || tp != "a:b" {
		t.Fatalf("parseConv topic : %d %q %v", s, tp, ok)
	}
	_, _, autres, ok := parseConv("d7,3")
	if !ok || len(autres) != 2 || autres[0] != 3 {
		t.Fatalf("parseConv direct : %v", autres)
	}
	for _, mauvais := range []string{"", "t:x", "tx:y", "d", "d1,x", "s12", "!abc"} {
		if _, _, _, ok := parseConv(mauvais); ok {
			t.Errorf("accepté : %q", mauvais)
		}
	}
	if parseFlux("s12") != 12 || parseFlux("t12:x") != 0 || parseFlux("s") != 0 {
		t.Fatal("parseFlux")
	}
}

func TestServeur(t *testing.T) {
	httpLocalPermis = false
	if b, err := normaliserServeur("chat.example.org/"); err != nil || b != "https://chat.example.org" {
		t.Fatalf("%q %v", b, err)
	}
	for _, s := range []string{"http://chat.example.org", "http://127.0.0.1:8080", "ftp://x", ""} {
		if _, err := normaliserServeur(s); err == nil {
			t.Errorf("accepté : %q", s)
		}
	}
	httpLocalPermis = true
	if _, err := normaliserServeur("http://127.0.0.1:8080"); err != nil {
		t.Fatal(err)
	}
	if _, err := normaliserServeur("http://exemple.org"); err == nil {
		t.Fatal("http distant accepté")
	}
}

func TestEmoji(t *testing.T) {
	cas := map[string][2]string{"👍": {"+1", "1f44d"}, "❤️": {"heart", "2764"}, "😂": {"joy", "1f602"}, ":heart:": {"heart", "2764"}}
	for e, want := range cas {
		n, c, typ, ok := emojiVersZulip(e)
		if !ok || n != want[0] || c != want[1] || typ != "unicode_emoji" {
			t.Errorf("%s → %q %q %q %v", e, n, c, typ, ok)
		}
	}
	if n, c, _, ok := emojiVersZulip(":perroquet:"); !ok || n != "perroquet" || c != "" {
		t.Errorf("émoji de l'organisation : %q %q", n, c)
	}
	if _, _, _, ok := emojiVersZulip("🦩"); ok {
		t.Error("émoji inconnu accepté")
	}
	if codeVersEmoji("1f468-200d-1f4bb") != "👨‍💻" || codeVersEmoji("zz") != "" {
		t.Error("codeVersEmoji")
	}
}

func TestConversion(t *testing.T) {
	p := newPont(context.Background())
	p.me = 1
	p.users[2] = &zUser{ID: 2, FullName: "Emma"}
	p.remember(Message{ID: "40", Conv: "t12:x", FromMe: true, Text: "ma question"})
	content := "@_**Jo|1** [a dit](https://z.org/#narrow/channel/12-g/topic/x/near/40):\n```quote\nma question\n```\nOui, @**Emma|2** et #**général>x** ! [photo.png](/user_uploads/2/ab/photo.png)"
	m := p.convertir(&zMessage{ID: 41, SenderID: 2, SenderName: "Emma", Content: content, Timestamp: 10, Type: "stream", StreamID: 12, Subject: "x",
		Flags: []string{"read", "mentioned"}}, "t12:x")
	if m.ReplyTo != "40" || m.ReplyText != "Vous : ma question" || !m.ReplyToMe || !m.MentionsMe {
		t.Fatalf("réponse : %+v", m)
	}
	if want := "↪ Vous : ma question\nOui, @Emma et #général > x !"; m.Text != want {
		t.Fatalf("texte %q, voulu %q", m.Text, want)
	}
	if len(m.Attachments) != 1 || m.Attachments[0].MediaID != "/user_uploads/2/ab/photo.png" || m.Attachments[0].Mime != "image/png" {
		t.Fatalf("pièces : %+v", m.Attachments)
	}
	if m.SenderID != "2" || m.Time != 10000 || m.Status != "INCOMING_COMPLETE" {
		t.Fatalf("champs : %+v", m)
	}
	r := retired(m)
	if r.System != "deleted" || r.Text != "🚫 Message retiré" || r.Attachments != nil {
		t.Fatalf("retiré : %+v", r)
	}
	if cheminUpload("/user_uploads/../x") != "" || cheminUpload("https://x/user_uploads/a") != "" || cheminUpload("/user_uploads/2/a.png") == "" {
		t.Fatal("cheminUpload")
	}
}

func TestConnexionEtListe(t *testing.T) {
	p, f, c := connecter(t)
	if len(f.vues("POST", "/api/v1/fetch_api_key")) != 1 {
		t.Fatal("fetch_api_key")
	}
	data, err := os.ReadFile(filepath.Join(dataDir(), "zulip", "session.json"))
	if err != nil || !strings.Contains(string(data), `"api_key": "CLE"`) || strings.Contains(string(data), "bon") {
		t.Fatalf("session.json : %s %v", data, err)
	}
	if st, _ := os.Stat(filepath.Join(dataDir(), "zulip", "session.json")); st.Mode().Perm() != 0o600 {
		t.Fatalf("droits %v", st.Mode())
	}
	c.attendre(t, "paired", ev("paired"))
	acc := c.attendre(t, "account", ev("account"))
	if acc["id"] != "1" || acc["name"] != "Jo" {
		t.Fatalf("account : %v", acc)
	}
	l := c.tous("conversations")
	liste := l[len(l)-1]
	b := convDans(liste, "t12:bonjour")
	if b == nil || b["large"] != true || b["kind"] != "topic" || b["parent"] != "s12" || b["parent_name"] != "#général" || b["unread"] != true || b["mentions"] != float64(1) {
		t.Fatalf("sujet : %v", b)
	}
	d := convDans(liste, "d2")
	if d == nil || d["name"] != "Emma" || d["large"] != nil || d["unread"] != true {
		t.Fatalf("direct : %v", d)
	}
	g := convDans(liste, "d2,3")
	if g == nil || g["group"] != true || g["name"] != "Emma, Luc" {
		t.Fatalf("groupe : %v", g)
	}
	n := 0
	for _, it := range liste["items"].([]any) {
		if strings.HasPrefix(it.(map[string]any)["id"].(string), "t12:") {
			n++
		}
	}
	if n != maxTopicsParFlux {
		t.Fatalf("%d sujets listés, voulu %d", n, maxTopicsParFlux)
	}
	_ = p
}

func TestEvenements(t *testing.T) {
	p, f, c := connecter(t)
	c.vider()
	f.evs <- []map[string]any{
		{"id": 0, "type": "message", "message": msgFlux(600, 2, "bonjour", "nouveau"), "flags": []string{}},
		{"id": 1, "type": "reaction", "op": "add", "message_id": 600, "user_id": 3, "emoji_name": "+1", "emoji_code": "1f44d", "reaction_type": "unicode_emoji"},
	}
	c.attendre(t, "réaction", func(m map[string]any) bool {
		it, _ := m["item"].(map[string]any)
		r, _ := it["reactions"].([]any)
		return m["ev"] == "message" && it["id"] == "600" && len(r) == 1 && r[0].(map[string]any)["emoji"] == "👍"
	})
	f.evs <- []map[string]any{{"id": 2, "type": "update_message", "message_id": 600, "message_ids": []int{600}, "content": "corrigé"}}
	c.attendre(t, "modifié", func(m map[string]any) bool {
		it, _ := m["item"].(map[string]any)
		return m["ev"] == "message" && it["text"] == "corrigé" && it["edited"] == true
	})
	f.evs <- []map[string]any{{"id": 3, "type": "delete_message", "message_id": 600, "message_type": "stream"}}
	c.attendre(t, "retiré", func(m map[string]any) bool {
		it, _ := m["item"].(map[string]any)
		return m["ev"] == "message" && it["id"] == "600" && it["system"] == "deleted"
	})
	f.evs <- []map[string]any{{"id": 4, "type": "update_message_flags", "op": "add", "flag": "read", "messages": []int{101}}}
	c.attendre(t, "lu ailleurs", func(m map[string]any) bool {
		it, _ := m["item"].(map[string]any)
		return m["ev"] == "conversation" && it["id"] == "t12:bonjour" && it["unread"] == false
	})
	// The queue expires: a new registration, and the list again.
	f.mu.Lock()
	f.expirer = true
	f.mu.Unlock()
	c.attendre(t, "nouvelle liste", ev("conversations"))
	if f.inscrits < 2 {
		t.Fatalf("%d inscriptions", f.inscrits)
	}
	p.mu.Lock()
	q := p.queue
	p.mu.Unlock()
	if q == "q1" {
		t.Fatal("file non renouvelée")
	}
}

func TestCommandes(t *testing.T) {
	p, f, c := connecter(t)
	// History: the newest page, then older.
	c.vider()
	p.messages(Cmd{Conv: "t12:bonjour", Count: 3})
	m := c.attendre(t, "page", ev("messages"))
	if items := m["items"].([]any); len(items) != 3 || m["more"] != true || items[2].(map[string]any)["mentions_me"] != nil {
		// flags are empty in the fake: no mention flag
		t.Fatalf("page : %v", m)
	}
	c.vider()
	p.messages(Cmd{Conv: "t12:bonjour", Count: 3, Before: "99"})
	m = c.attendre(t, "page ancienne", ev("messages"))
	if m["older"] != true || m["more"] != false || len(m["items"].([]any)) != 1 {
		t.Fatalf("page ancienne : %v", m)
	}
	r := f.vues("GET", "/api/v1/messages")
	last := r[len(r)-1].Form
	if last.Get("anchor") != "99" || last.Get("include_anchor") != "false" || !strings.Contains(last.Get("narrow"), `"operand":"bonjour"`) {
		t.Fatalf("requête : %v", last)
	}
	// Send in a topic, with a reply.
	c.vider()
	p.send(Cmd{Conv: "t12:bonjour", Text: "j'arrive", TmpID: "tmp1", ReplyTo: "101"})
	c.attendre(t, "sent", func(m map[string]any) bool { return m["ev"] == "sent" && m["ok"] == true && m["tmp_id"] == "tmp1" })
	envoi := f.vues("POST", "/api/v1/messages")[0].Form
	if envoi.Get("type") != "stream" || envoi.Get("to") != "12" || envoi.Get("topic") != "bonjour" ||
		!strings.HasPrefix(envoi.Get("content"), "@_**Emma|2** [a dit](") || !strings.Contains(envoi.Get("content"), "```quote\n@Jo tu viens ?\n```\nj'arrive") {
		t.Fatalf("envoi : %v", envoi)
	}
	// Group DM.
	p.send(Cmd{Conv: "d2,3", Text: "salut"})
	envoi = f.vues("POST", "/api/v1/messages")[1].Form
	if envoi.Get("type") != "private" || envoi.Get("to") != "[2,3]" {
		t.Fatalf("envoi direct : %v", envoi)
	}
	// Reaction: mine is replaced.
	p.mu.Lock()
	mm := p.recalled("t12:bonjour", "101")
	mm.Reactions = []Reaction{{Emoji: "❤️", FromMe: true, Actor: "1"}}
	p.mu.Unlock()
	p.react(Cmd{Conv: "t12:bonjour", ID: "101", Emoji: "👍"})
	if d := f.vues("DELETE", "/api/v1/messages/101/reactions"); len(d) != 1 || d[0].Form.Get("emoji_name") != "heart" {
		t.Fatalf("retrait : %v", d)
	}
	if a := f.vues("POST", "/api/v1/messages/101/reactions"); len(a) != 1 || a[0].Form.Get("emoji_code") != "1f44d" {
		t.Fatalf("ajout : %v", a)
	}
	// Edit and removal.
	c.vider()
	p.edit(Cmd{Conv: "t12:bonjour", ID: "100", Text: "coucou !"})
	c.attendre(t, "édité", func(m map[string]any) bool {
		it, _ := m["item"].(map[string]any)
		return m["ev"] == "message" && it["edited"] == true && it["text"] == "coucou !"
	})
	if len(f.vues("PATCH", "/api/v1/messages/100")) != 1 {
		t.Fatal("PATCH")
	}
	p.retirer(Cmd{Conv: "t12:bonjour", ID: "100"})
	if len(f.vues("DELETE", "/api/v1/messages/100")) != 1 {
		t.Fatal("DELETE")
	}
	// Read: only on the command, only the unread ones.
	p.markRead(Cmd{Conv: "d2"})
	fl := f.vues("POST", "/api/v1/messages/flags")
	if len(fl) != 1 || fl[0].Form.Get("messages") != "[201]" || fl[0].Form.Get("flag") != "read" {
		t.Fatalf("lu : %v", fl)
	}
	p.markRead(Cmd{Conv: "d2"})
	if len(f.vues("POST", "/api/v1/messages/flags")) != 1 {
		t.Fatal("relu sans non-lus")
	}
	// New: a person by email, a topic.
	c.vider()
	p.newChat(Cmd{Number: "luc@x.org"})
	c.attendre(t, "ouvert d3", func(m map[string]any) bool {
		it, _ := m["item"].(map[string]any)
		return m["ev"] == "conversation" && m["open"] == true && it["id"] == "d3"
	})
	p.newChat(Cmd{Conv: "s12", Text: "nouveau sujet"})
	c.attendre(t, "ouvert sujet", func(m map[string]any) bool {
		it, _ := m["item"].(map[string]any)
		return m["ev"] == "conversation" && m["open"] == true && it["id"] == "t12:nouveau sujet"
	})
	p.search("emm")
	s := c.attendre(t, "search", ev("search"))
	if it := s["items"].([]any); len(it) != 1 || it[0].(map[string]any)["id"] != "2" {
		t.Fatalf("search : %v", s)
	}
}

func TestSalons(t *testing.T) {
	p, f, c := connecter(t)
	c.vider()
	p.chercherSalons(Cmd{Text: "", Limit: 4, Req: "r1"})
	s := c.attendre(t, "salons", ev("salons"))
	items := s["items"].([]any)
	if s["req"] != "r1" || len(items) != 4 || s["next"] != "4" || s["total"] != float64(10) {
		t.Fatalf("page 1 : %v", s)
	}
	if g := items[0].(map[string]any); g["id"] != "s12" || g["joined"] != true || g["members"] != float64(50) {
		t.Fatalf("premier : %v", g)
	}
	c.vider()
	p.chercherSalons(Cmd{Text: "langage", Req: "r2"})
	s = c.attendre(t, "salons 2", ev("salons"))
	if it := s["items"].([]any); len(it) != 1 || it[0].(map[string]any)["name"] != "golang" || s["next"] != "" {
		t.Fatalf("filtre : %v", s)
	}
	if len(f.vues("GET", "/api/v1/streams")) != 1 {
		t.Fatal("annuaire non mis en cache")
	}
	// Joining.
	c.vider()
	p.rejoindreSalon(Cmd{ID: "s13", Req: "r3"})
	c.attendre(t, "rejoint", func(m map[string]any) bool {
		return m["ev"] == "salon_rejoint" && m["conv"] == "s13" && m["req"] == "r3"
	})
	c.vider()
	p.rejoindreSalon(Cmd{Name: "#secret", Req: "r4"})
	e := c.attendre(t, "invitation", ev("error"))
	if e["code"] != "sur_invitation" || e["where"] != "rejoindre_salon" || e["req"] != "r4" {
		t.Fatalf("secret : %v", e)
	}
	c.vider()
	avant := len(f.vues("POST", "/api/v1/users/me/subscriptions"))
	p.rejoindreSalon(Cmd{Name: "inexistant", Req: "r5"})
	e = c.attendre(t, "introuvable", ev("error"))
	if e["code"] != "introuvable" || len(f.vues("POST", "/api/v1/users/me/subscriptions")) != avant {
		t.Fatalf("inexistant : %v (abonnement tenté ?)", e)
	}
	// Leaving: a topic (locally), then a stream.
	c.vider()
	p.quitterSalon(Cmd{Conv: "t12:sujet 19", Req: "r6"})
	c.attendre(t, "sujet quitté", func(m map[string]any) bool { return m["ev"] == "salon_quitte" && m["conv"] == "t12:sujet 19" })
	if convDans(map[string]any{"items": toAny(p.sortedConvs())}, "t12:sujet 19") != nil {
		t.Fatal("sujet masqué encore listé")
	}
	c.vider()
	p.quitterSalon(Cmd{Conv: "s13", Req: "r7"})
	c.attendre(t, "canal quitté", func(m map[string]any) bool { return m["ev"] == "salon_quitte" && m["conv"] == "s13" })
	if d := f.vues("DELETE", "/api/v1/users/me/subscriptions"); len(d) != 1 || d[0].Form.Get("subscriptions") != `["golang"]` {
		t.Fatalf("désabonnement : %v", d)
	}
	p.quitterSalon(Cmd{Conv: "s99", Req: "r8"})
	e = c.attendre(t, "non abonné", func(m map[string]any) bool { return m["ev"] == "error" && m["req"] == "r8" })
	if e["code"] != "introuvable" {
		t.Fatalf("s99 : %v", e)
	}
}

func toAny(l []Conversation) []any {
	b, _ := json.Marshal(l)
	var out []any
	_ = json.Unmarshal(b, &out)
	return out
}

func TestMauvaiseCle(t *testing.T) {
	p, f, c := preparer(t)
	p.login(Cmd{Server: f.srv.URL, Email: "jo@x.org", APIKey: "FAUSSE"})
	e := c.attendre(t, "erreur", ev("error"))
	if e["where"] != "login" || !strings.Contains(e["text"].(string), "refusé") {
		t.Fatalf("erreur : %v", e)
	}
	c.attendre(t, "unpaired", func(m map[string]any) bool { return m["ev"] == "state" && m["state"] == "unpaired" })
	if _, err := os.Stat(filepath.Join(dataDir(), "zulip", "session.json")); err == nil {
		t.Fatal("session gardée")
	}
}
