package main

// Offline tests: a fake homeserver (httptest), never a real one. The
// encryption machine runs for real (goolm, SQLite in a temporary folder).

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/event"
)

// ---- Output capture ----

type sortieTest struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *sortieTest) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(b)
}

func (s *sortieTest) evenements() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	var l []map[string]any
	for _, ligne := range strings.Split(s.buf.String(), "\n") {
		if ligne == "" {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(ligne), &m) == nil {
			l = append(l, m)
		}
	}
	return l
}

// attendre: the first event of this kind matching f, within 10 s.
func (s *sortieTest) attendre(t *testing.T, ev string, f func(map[string]any) bool) map[string]any {
	t.Helper()
	fin := time.Now().Add(10 * time.Second)
	for time.Now().Before(fin) {
		for _, e := range s.evenements() {
			if e["ev"] == ev && (f == nil || f(e)) {
				return e
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("pas d'événement %q ; reçus : %v", ev, s.evenements())
	return nil
}

func capturer(t *testing.T) *sortieTest {
	t.Helper()
	s := &sortieTest{}
	outMu.Lock()
	ancien := out
	out = json.NewEncoder(s)
	outMu.Unlock()
	t.Cleanup(func() {
		outMu.Lock()
		out = ancien
		outMu.Unlock()
	})
	t.Setenv("JASETTE_DATA", t.TempDir())
	t.Setenv("JASETTE_MEDIA", t.TempDir())
	return s
}

// ---- Fake homeserver ----

type fauxServeur struct {
	*httptest.Server
	mu       sync.Mutex
	routes   map[string]http.HandlerFunc // "METHOD /path-prefix"
	requetes []string
	corps    map[string][]byte // last body per route
}

func nouveauFaux(t *testing.T) *fauxServeur {
	f := &fauxServeur{routes: map[string]http.HandlerFunc{}, corps: map[string][]byte{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.requetes = append(f.requetes, r.Method+" "+r.URL.Path)
		var h http.HandlerFunc
		cle := ""
		for k, v := range f.routes {
			if strings.HasPrefix(r.Method+" "+r.URL.Path, k) && len(k) > len(cle) {
				h, cle = v, k
			}
		}
		if cle != "" {
			f.corps[cle] = b
		}
		f.mu.Unlock()
		r.Body = io.NopCloser(bytes.NewReader(b))
		w.Header().Set("Content-Type", "application/json")
		if h == nil {
			if strings.Contains(r.URL.Path, "/account_data/") || strings.Contains(r.URL.Path, "/room_keys/") {
				w.WriteHeader(404)
				_, _ = w.Write([]byte(`{"errcode":"M_NOT_FOUND","error":"absent"}`))
				return
			}
			_, _ = w.Write([]byte(`{}`))
			return
		}
		h(w, r)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fauxServeur) route(cle string, h http.HandlerFunc) {
	f.mu.Lock()
	f.routes[cle] = h
	f.mu.Unlock()
}

func (f *fauxServeur) json(cle string, statut int, corps string) {
	f.route(cle, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(statut)
		_, _ = w.Write([]byte(corps))
	})
}

func (f *fauxServeur) corpsDe(cle string) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.corps[cle]
}

func (f *fauxServeur) a(prefixe string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.requetes {
		if strings.HasPrefix(r, prefixe) {
			return true
		}
	}
	return false
}

// pontConnecte: a bridge with a client on the fake server, without sync
// nor encryption, for the command tests.
func pontConnecte(t *testing.T, f *fauxServeur) *Pont {
	t.Helper()
	ctx, annule := context.WithCancel(context.Background())
	t.Cleanup(annule)
	p := newPont(ctx)
	p.rest.gap, p.annuaireT.gap = 0, 0
	cli, err := mautrix.NewClient(f.URL, "@jo:hs.test", "jeton")
	if err != nil {
		t.Fatal(err)
	}
	cli.DefaultHTTPRetries = 0
	p.cli, p.me, p.ready = cli, "@jo:hs.test", true
	p.syncer = mautrix.NewDefaultSyncer()
	p.enregistrer(p.syncer)
	return p
}

// ---- The first sync: rooms classified ----

const premierSync = `{
 "next_batch":"s1",
 "account_data":{"events":[{"type":"m.direct","content":{"@bob:hs.test":["!dm:hs.test"]}}]},
 "rooms":{
  "join":{
   "!dm:hs.test":{
    "state":{"events":[
     {"type":"m.room.member","state_key":"@bob:hs.test","sender":"@bob:hs.test","event_id":"$m1","origin_server_ts":1,"content":{"membership":"join","displayname":"Bob","avatar_url":"mxc://hs.test/bob"}},
     {"type":"m.room.member","state_key":"@jo:hs.test","sender":"@jo:hs.test","event_id":"$m2","origin_server_ts":1,"content":{"membership":"join","displayname":"Jo"}}]},
    "timeline":{"events":[
     {"type":"m.room.message","sender":"@bob:hs.test","event_id":"$a1","origin_server_ts":1700000000000,"content":{"msgtype":"m.text","body":"salut Jo"}}],"prev_batch":"p-dm"},
    "unread_notifications":{"notification_count":1,"highlight_count":0}
   },
   "!space:hs.test":{
    "state":{"events":[
     {"type":"m.room.create","state_key":"","sender":"@admin:hs.test","event_id":"$c1","origin_server_ts":1,"content":{"type":"m.space"}},
     {"type":"m.room.name","state_key":"","sender":"@admin:hs.test","event_id":"$c2","origin_server_ts":1,"content":{"name":"Collectif"}},
     {"type":"m.space.child","state_key":"!sous:hs.test","sender":"@admin:hs.test","event_id":"$c3","origin_server_ts":1,"content":{"via":["hs.test"]}}]},
    "timeline":{"events":[]}
   },
   "!sous:hs.test":{
    "state":{"events":[
     {"type":"m.room.create","state_key":"","sender":"@admin:hs.test","event_id":"$s1","origin_server_ts":1,"content":{"type":"m.space"}},
     {"type":"m.room.name","state_key":"","sender":"@admin:hs.test","event_id":"$s2","origin_server_ts":1,"content":{"name":"Projets"}},
     {"type":"m.space.child","state_key":"!chan:hs.test","sender":"@admin:hs.test","event_id":"$s3","origin_server_ts":1,"content":{"via":["hs.test"]}}]},
    "timeline":{"events":[]}
   },
   "!chan:hs.test":{
    "summary":{"m.joined_member_count":12},
    "state":{"events":[
     {"type":"m.room.name","state_key":"","sender":"@admin:hs.test","event_id":"$h1","origin_server_ts":1,"content":{"name":"Général"}},
     {"type":"m.room.join_rules","state_key":"","sender":"@admin:hs.test","event_id":"$h2","origin_server_ts":1,"content":{"join_rule":"restricted"}},
     {"type":"m.room.power_levels","state_key":"","sender":"@admin:hs.test","event_id":"$h3","origin_server_ts":1,"content":{"users":{"@admin:hs.test":100},"events_default":50}}]},
    "timeline":{"events":[
     {"type":"m.room.message","sender":"@ann:hs.test","event_id":"$h4","origin_server_ts":1700000001000,"content":{"msgtype":"m.text","body":"coucou","m.mentions":{"user_ids":["@jo:hs.test"]}}}]},
    "unread_notifications":{"notification_count":3,"highlight_count":1}
   },
   "!pub:hs.test":{
    "state":{"events":[
     {"type":"m.room.canonical_alias","state_key":"","sender":"@x:autre.org","event_id":"$p1","origin_server_ts":1,"content":{"alias":"#public:autre.org"}},
     {"type":"m.room.join_rules","state_key":"","sender":"@x:autre.org","event_id":"$p2","origin_server_ts":1,"content":{"join_rule":"public"}}]},
    "timeline":{"events":[]}
   },
   "!grp:hs.test":{
    "summary":{"m.joined_member_count":3,"m.heroes":["@bob:hs.test","@cat:hs.test"]},
    "state":{"events":[
     {"type":"m.room.name","state_key":"","sender":"@bob:hs.test","event_id":"$g1","origin_server_ts":1,"content":{"name":"Amis"}},
     {"type":"m.room.encryption","state_key":"","sender":"@bob:hs.test","event_id":"$g2","origin_server_ts":1,"content":{"algorithm":"m.megolm.v1.aes-sha2"}}]},
    "timeline":{"events":[
     {"type":"m.room.encrypted","sender":"@cat:hs.test","event_id":"$g3","origin_server_ts":1700000002000,"content":{"algorithm":"m.megolm.v1.aes-sha2","ciphertext":"AwgA","sender_key":"abc","session_id":"sess","device_id":"CATDEV"}}]}
   }
  },
  "invite":{
   "!inv:hs.test":{"invite_state":{"events":[
     {"type":"m.room.member","state_key":"@jo:hs.test","sender":"@eve:hs.test","origin_server_ts":5,"content":{"membership":"invite","is_direct":true}},
     {"type":"m.room.member","state_key":"@eve:hs.test","sender":"@eve:hs.test","content":{"membership":"join","displayname":"Ève"}}]}}
  }
 }
}`

func convDe(t *testing.T, items []any, rid string) map[string]any {
	t.Helper()
	for _, it := range items {
		if c := it.(map[string]any); c["id"] == rid {
			return c
		}
	}
	t.Fatalf("conversation %s absente : %v", rid, items)
	return nil
}

// TestConnexionEtPremierSync: .well-known, password login, a fresh Olm
// device (keys uploaded), then the first /sync classified into
// conversations.
func TestConnexionEtPremierSync(t *testing.T) {
	s := capturer(t)
	f := nouveauFaux(t)
	f.json("GET /.well-known/matrix/client", 200, `{"m.homeserver":{"base_url":"`+f.URL+`"}}`)
	f.json("POST /_matrix/client/v3/login", 200, `{"user_id":"@jo:hs.test","access_token":"secret-tok","device_id":"JASDEV"}`)
	f.json("POST /_matrix/client/v3/keys/query", 200, `{"device_keys":{}}`)
	f.json("POST /_matrix/client/v3/keys/upload", 200, `{"one_time_key_counts":{"signed_curve25519":50}}`)
	f.json("GET /_matrix/client/v3/profile/", 200, `{"displayname":"Jo"}`)
	premier := true
	var muSync sync.Mutex
	f.route("GET /_matrix/client/v3/sync", func(w http.ResponseWriter, r *http.Request) {
		muSync.Lock()
		p := premier
		premier = false
		muSync.Unlock()
		if p && r.URL.Query().Get("since") == "" {
			_, _ = w.Write([]byte(premierSync))
			return
		}
		time.Sleep(100 * time.Millisecond)
		_, _ = w.Write([]byte(`{"next_batch":"s2"}`))
	})

	ctx, annule := context.WithCancel(context.Background())
	defer annule()
	p := newPont(ctx)
	p.decouverte = "http"
	hote := strings.TrimPrefix(f.URL, "http://")
	p.login(Cmd{Cmd: "login", User: "jo", Server: hote, Password: "mot-de-passe"})

	s.attendre(t, "paired", nil)
	var corps map[string]any
	_ = json.Unmarshal(f.corpsDe("POST /_matrix/client/v3/login"), &corps)
	if corps["type"] != "m.login.password" || corps["password"] != "mot-de-passe" || corps["initial_device_display_name"] != "Jasette" {
		t.Fatalf("login : %v", corps)
	}
	if ident, _ := corps["identifier"].(map[string]any); ident["user"] != "jo" || ident["type"] != "m.id.user" {
		t.Fatalf("identifiant : %v", corps["identifier"])
	}
	s.attendre(t, "state", func(e map[string]any) bool { return e["state"] == "ready" })
	if !f.a("POST /_matrix/client/v3/keys/upload") {
		t.Fatal("les clés de l'appareil n'ont pas été publiées")
	}
	ch := s.attendre(t, "chiffrement", nil)
	if ch["available"] != true {
		t.Fatalf("chiffrement : %v", ch)
	}
	acc := s.attendre(t, "account", nil)
	if acc["id"] != "@jo:hs.test" || acc["name"] != "Jo" {
		t.Fatalf("account : %v", acc)
	}
	ev := s.attendre(t, "conversations", nil)
	items := ev["items"].([]any)

	dm := convDe(t, items, "!dm:hs.test")
	if dm["name"] != "Bob" || dm["group"] == true || dm["large"] == true || dm["unread"] != true || dm["preview"] != "salut Jo" {
		t.Fatalf("direct : %v", dm)
	}
	ch2 := convDe(t, items, "!chan:hs.test")
	if ch2["large"] != true || ch2["kind"] != "room" || ch2["parent"] != "!space:hs.test" || ch2["parent_name"] != "Collectif" ||
		ch2["section"] != "Projets" || ch2["read_only"] != true || ch2["mentions"] != float64(1) {
		t.Fatalf("salon d'espace : %v", ch2)
	}
	pub := convDe(t, items, "!pub:hs.test")
	if pub["large"] != true || pub["parent"] != "hs:hs.test" || pub["name"] != "#public:autre.org" {
		t.Fatalf("salon public : %v", pub)
	}
	grp := convDe(t, items, "!grp:hs.test")
	if grp["group"] != true || grp["large"] == true || grp["e2ee"] != true || grp["name"] != "Amis" {
		t.Fatalf("groupe : %v", grp)
	}
	inv := convDe(t, items, "!inv:hs.test")
	if inv["request"] != true || inv["name"] != "Ève" {
		t.Fatalf("invitation : %v", inv)
	}
	for _, it := range items {
		if id := it.(map[string]any)["id"]; id == "!space:hs.test" || id == "!sous:hs.test" {
			t.Fatalf("un espace est une conversation : %v", it)
		}
	}
	// The encrypted message without its key: for good on a first sync.
	p.mu.Lock()
	m := p.recalled("!grp:hs.test", "$g3")
	men := p.recalled("!chan:hs.test", "$h4")
	p.mu.Unlock()
	if m == nil || m.System != "undecryptable" || m.Text != texteIndechiffre {
		t.Fatalf("message indéchiffrable : %+v", m)
	}
	if men == nil || !men.MentionsMe || men.SenderID != "@ann:hs.test" {
		t.Fatalf("mention : %+v", men)
	}
	// The session is on disk, without the password.
	sf, err := loadSession()
	if err != nil || sf.AccessToken != "secret-tok" || sf.DeviceID != "JASDEV" || sf.Homeserver != f.URL {
		t.Fatalf("session : %+v %v", sf, err)
	}
	b, _ := json.Marshal(sf)
	if strings.Contains(string(b), "mot-de-passe") {
		t.Fatal("le mot de passe est gardé")
	}
	p.shutdown()
}

func TestLoginRefuse(t *testing.T) {
	s := capturer(t)
	f := nouveauFaux(t)
	f.json("POST /_matrix/client/v3/login", 403, `{"errcode":"M_FORBIDDEN","error":"Invalid password"}`)
	p := newPont(context.Background())
	p.login(Cmd{Cmd: "login", User: "@jo:hs.test", Server: f.URL, Password: "faux"})
	e := s.attendre(t, "error", func(e map[string]any) bool { return e["where"] == "login" })
	if !strings.Contains(e["text"].(string), "mot de passe incorrect") {
		t.Fatalf("erreur : %v", e)
	}
	s.attendre(t, "state", func(e map[string]any) bool { return e["state"] == "unpaired" })
}

func TestLoginJetonSSO(t *testing.T) {
	s := capturer(t)
	f := nouveauFaux(t)
	f.json("POST /_matrix/client/v3/login", 403, `{"errcode":"M_FORBIDDEN","error":"Invalid token"}`)
	p := newPont(context.Background())
	p.login(Cmd{Cmd: "login", Server: f.URL, LoginToken: "abc"})
	s.attendre(t, "error", func(e map[string]any) bool { return e["where"] == "login" })
	var corps map[string]any
	_ = json.Unmarshal(f.corpsDe("POST /_matrix/client/v3/login"), &corps)
	if corps["type"] != "m.login.token" || corps["token"] != "abc" {
		t.Fatalf("login SSO : %v", corps)
	}
}

// ---- Directory ----

func TestChercherSalons(t *testing.T) {
	s := capturer(t)
	f := nouveauFaux(t)
	f.json("POST /_matrix/client/v3/publicRooms", 200, `{
	 "chunk":[
	  {"room_id":"!a:hs.test","name":"Go","canonical_alias":"#go:hs.test","topic":"Le langage Go","num_joined_members":420,"join_rule":"public","world_readable":true,"guest_can_join":false},
	  {"room_id":"!b:hs.test","num_joined_members":3,"join_rule":"knock","world_readable":false,"guest_can_join":false},
	  {"room_id":"!c:hs.test","name":"Un espace","room_type":"m.space","num_joined_members":9,"world_readable":false,"guest_can_join":false}],
	 "next_batch":"page2","total_room_count_estimate":87}`)
	p := pontConnecte(t, f)
	p.salons["!a:hs.test"] = nouveauSalon("!a:hs.test")

	p.chercherSalons(Cmd{Cmd: "chercher_salons", Text: "go", Limit: 20, Cursor: "page1", Req: "r1", Server: "autre.org"})
	e := s.attendre(t, "salons", nil)
	var corps map[string]any
	_ = json.Unmarshal(f.corpsDe("POST /_matrix/client/v3/publicRooms"), &corps)
	if corps["since"] != "page1" || corps["limit"] != float64(20) || corps["filter"].(map[string]any)["generic_search_term"] != "go" {
		t.Fatalf("requête : %v", corps)
	}
	if e["req"] != "r1" || e["next"] != "page2" || e["total"] != float64(87) || e["server"] != "autre.org" {
		t.Fatalf("enveloppe : %v", e)
	}
	items := e["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("l'espace devait être écarté : %v", items)
	}
	a := items[0].(map[string]any)
	if a["id"] != "!a:hs.test" || a["alias"] != "#go:hs.test" || a["members"] != float64(420) || a["joined"] != true || a["kind"] != "room" || a["parent"] != "hs:autre.org" {
		t.Fatalf("item : %v", a)
	}
	b := items[1].(map[string]any)
	if b["invite_only"] != true || b["joined"] != false || b["name"] != "!b:hs.test" {
		t.Fatalf("item sur invitation : %v", b)
	}
}

func TestCibleSalon(t *testing.T) {
	cas := []struct{ brut, serv, cible, via string }{
		{"go", "", "#go:hs.test", "hs.test"},
		{"#go", "matrix.org", "#go:matrix.org", "matrix.org"},
		{"#go:autre.org", "", "#go:autre.org", "autre.org"},
		{"!abc:x.org", "y.org", "!abc:x.org", "y.org,x.org"},
	}
	for _, c := range cas {
		cible, via := cibleSalon(c.brut, c.serv, "hs.test")
		if cible != c.cible || strings.Join(via, ",") != c.via {
			t.Errorf("%q/%q → %q %v", c.brut, c.serv, cible, via)
		}
	}
}

func TestRejoindreErreurs(t *testing.T) {
	cas := []struct {
		statut int
		corps  string
		code   string
	}{
		{403, `{"errcode":"M_FORBIDDEN","error":"You are banned from the room"}`, "banni"},
		{403, `{"errcode":"M_FORBIDDEN","error":"You are not invited to this room."}`, "sur_invitation"},
		{404, `{"errcode":"M_NOT_FOUND","error":"Room alias #x:hs.test not found"}`, "introuvable"},
		{404, `{"errcode":"M_UNKNOWN","error":"No known servers"}`, "introuvable"},
		{429, `{"errcode":"M_LIMIT_EXCEEDED","error":"Too Many Requests","retry_after_ms":1}`, "limite"},
		{403, `{"errcode":"M_FORBIDDEN","error":"Server ACL"}`, "refuse"},
	}
	for _, c := range cas {
		s := capturer(t)
		f := nouveauFaux(t)
		f.json("POST /_matrix/client/v3/join/", c.statut, c.corps)
		p := pontConnecte(t, f)
		p.rejoindreSalon(Cmd{Cmd: "rejoindre_salon", Name: "#x:hs.test", Req: "r9"})
		e := s.attendre(t, "error", nil)
		if e["where"] != "rejoindre_salon" || e["code"] != c.code || e["req"] != "r9" || e["id"] != "#x:hs.test" {
			t.Errorf("%s → %v", c.corps, e)
		}
	}
}

func TestRejoindreEtQuitter(t *testing.T) {
	s := capturer(t)
	f := nouveauFaux(t)
	f.json("POST /_matrix/client/v3/join/", 200, `{"room_id":"!go:hs.test"}`)
	f.json("POST /_matrix/client/v3/rooms/!go:hs.test/leave", 200, `{}`)
	f.json("POST /_matrix/client/v3/rooms/!go:hs.test/forget", 200, `{}`)
	p := pontConnecte(t, f)
	p.annuaire["!go:hs.test"] = &mautrix.PublicRoomInfo{RoomID: "!go:hs.test", Name: "Go", JoinRule: event.JoinRulePublic, NumJoinedMembers: 400}

	p.rejoindreSalon(Cmd{Cmd: "rejoindre_salon", ID: "!go:hs.test", Req: "r2"})
	c := s.attendre(t, "conversation", nil)
	item := c["item"].(map[string]any)
	if c["open"] != true || item["id"] != "!go:hs.test" || item["large"] != true || item["name"] != "Go" || item["parent"] != "hs:hs.test" {
		t.Fatalf("conversation : %v", c)
	}
	r := s.attendre(t, "salon_rejoint", nil)
	if r["req"] != "r2" || r["conv"] != "!go:hs.test" {
		t.Fatalf("salon_rejoint : %v", r)
	}
	p.quitterSalon(Cmd{Cmd: "quitter_salon", Conv: "!go:hs.test", Req: "r3"})
	s.attendre(t, "deleted", func(e map[string]any) bool { return e["conv"] == "!go:hs.test" })
	q := s.attendre(t, "salon_quitte", nil)
	if q["req"] != "r3" || !f.a("POST /_matrix/client/v3/rooms/!go:hs.test/forget") {
		t.Fatalf("salon_quitte : %v", q)
	}
	if p.knownConv("!go:hs.test") {
		t.Fatal("le salon est resté")
	}
}

// ---- History, edits, redactions ----

func TestPageHistorique(t *testing.T) {
	s := capturer(t)
	f := nouveauFaux(t)
	// /messages: newest to oldest.
	f.json("GET /_matrix/client/v3/rooms/!r:hs.test/messages", 200, `{
	 "start":"t9","end":"t5",
	 "chunk":[
	  {"type":"m.room.redaction","sender":"@bob:hs.test","event_id":"$e6","origin_server_ts":6,"redacts":"$e2","content":{}},
	  {"type":"m.reaction","sender":"@bob:hs.test","event_id":"$e5","origin_server_ts":5,"content":{"m.relates_to":{"rel_type":"m.annotation","event_id":"$e1","key":"👍"}}},
	  {"type":"m.room.message","sender":"@bob:hs.test","event_id":"$e4","origin_server_ts":4,"content":{"msgtype":"m.text","body":"* corrigé","m.new_content":{"msgtype":"m.text","body":"corrigé"},"m.relates_to":{"rel_type":"m.replace","event_id":"$e1"}}},
	  {"type":"m.room.message","sender":"@jo:hs.test","event_id":"$e3","origin_server_ts":3,"content":{"msgtype":"m.text","body":"> <@bob:hs.test> erreur\n\nréponse","m.relates_to":{"m.in_reply_to":{"event_id":"$e1"}}}},
	  {"type":"m.room.message","sender":"@bob:hs.test","event_id":"$e2","origin_server_ts":2,"content":{"msgtype":"m.text","body":"à retirer"}},
	  {"type":"m.room.message","sender":"@bob:hs.test","event_id":"$e1","origin_server_ts":1,"content":{"msgtype":"m.text","body":"erreur"}}],
	 "state":[{"type":"m.room.member","state_key":"@bob:hs.test","sender":"@bob:hs.test","event_id":"$mm","origin_server_ts":0,"content":{"membership":"join","displayname":"Bob"}}]}`)
	p := pontConnecte(t, f)
	p.salons["!r:hs.test"] = nouveauSalon("!r:hs.test")
	p.messages(Cmd{Cmd: "messages", Conv: "!r:hs.test", Count: 30})
	e := s.attendre(t, "messages", nil)
	if e["more"] != true || p.older["!r:hs.test"] != "t5" {
		t.Fatalf("pagination : %v %q", e, p.older["!r:hs.test"])
	}
	items := e["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("3 messages attendus : %v", items)
	}
	m1, m2, m3 := items[0].(map[string]any), items[1].(map[string]any), items[2].(map[string]any)
	if m1["id"] != "$e1" || m1["text"] != "corrigé" || m1["edited"] != true || m1["sender"] != "Bob" {
		t.Fatalf("édition : %v", m1)
	}
	if r := m1["reactions"].([]any); len(r) != 1 || r[0].(map[string]any)["emoji"] != "👍" {
		t.Fatalf("réaction : %v", m1)
	}
	if m2["system"] != "deleted" || m2["text"] != texteRetire {
		t.Fatalf("retrait : %v", m2)
	}
	if m3["from_me"] != true || m3["reply_to"] != "$e1" || !strings.HasSuffix(m3["text"].(string), "réponse") || strings.Contains(m3["text"].(string), "> <@bob") {
		t.Fatalf("réponse : %v", m3)
	}
}

func TestEditionEtRetrait(t *testing.T) {
	s := capturer(t)
	f := nouveauFaux(t)
	f.json("PUT /_matrix/client/v3/rooms/!r:hs.test/send/m.room.message/", 200, `{"event_id":"$edit"}`)
	f.json("PUT /_matrix/client/v3/rooms/!r:hs.test/redact/", 200, `{"event_id":"$red"}`)
	f.json("PUT /_matrix/client/v3/rooms/!r:hs.test/send/m.reaction/", 200, `{"event_id":"$re2"}`)
	p := pontConnecte(t, f)
	p.salons["!r:hs.test"] = nouveauSalon("!r:hs.test")
	p.remember(Message{ID: "$m", Conv: "!r:hs.test", Text: "avant", FromMe: true, Time: 1, Kind: "matrix"})
	p.reacts["$re1"] = reactionMem{conv: "!r:hs.test", target: "$m", key: "❤️", sender: "@jo:hs.test"}

	p.edit(Cmd{Cmd: "edit", Conv: "!r:hs.test", ID: "$m", Text: "après"})
	e := s.attendre(t, "message", nil)
	item := e["item"].(map[string]any)
	if item["text"] != "après" || item["edited"] != true {
		t.Fatalf("édition : %v", item)
	}
	var c map[string]any
	_ = json.Unmarshal(f.corpsDe("PUT /_matrix/client/v3/rooms/!r:hs.test/send/m.room.message/"), &c)
	rel := c["m.relates_to"].(map[string]any)
	nc := c["m.new_content"].(map[string]any)
	if rel["rel_type"] != "m.replace" || rel["event_id"] != "$m" || nc["body"] != "après" || c["body"] != "* après" {
		t.Fatalf("contenu d'édition : %v", c)
	}

	// One reaction at a time: mine is redacted, the new one sent.
	p.react(Cmd{Cmd: "react", Conv: "!r:hs.test", ID: "$m", Emoji: "👍"})
	if !f.a("PUT /_matrix/client/v3/rooms/!r:hs.test/redact/$re1/") {
		t.Fatalf("ma réaction précédente n'a pas été retirée : %v", f.requetes)
	}
	_ = json.Unmarshal(f.corpsDe("PUT /_matrix/client/v3/rooms/!r:hs.test/send/m.reaction/"), &c)
	if rel := c["m.relates_to"].(map[string]any); rel["key"] != "👍" || rel["event_id"] != "$m" || rel["rel_type"] != "m.annotation" {
		t.Fatalf("réaction : %v", c)
	}

	p.retirer(Cmd{Cmd: "retirer", Conv: "!r:hs.test", ID: "$m"})
	e = s.attendre(t, "message", func(e map[string]any) bool { return e["item"].(map[string]any)["system"] == "deleted" })
	if !f.a("PUT /_matrix/client/v3/rooms/!r:hs.test/redact/$m/") {
		t.Fatal("pas de rédaction envoyée")
	}
}

// Read receipts only on « read », and only when unread.
func TestLuSeulementSurCommande(t *testing.T) {
	capturer(t)
	f := nouveauFaux(t)
	f.json("POST /_matrix/client/v3/rooms/!r:hs.test/receipt/", 200, `{}`)
	p := pontConnecte(t, f)
	s := nouveauSalon("!r:hs.test")
	s.LastID, s.Unread = "$last", 0
	p.salons[s.ID] = s
	p.markRead(Cmd{Cmd: "read", Conv: s.ID})
	if f.a("POST /_matrix/client/v3/rooms/!r:hs.test/receipt/") {
		t.Fatal("accusé envoyé pour un salon déjà lu")
	}
	s.Unread = 2
	p.markRead(Cmd{Cmd: "read", Conv: s.ID})
	if !f.a("POST /_matrix/client/v3/rooms/!r:hs.test/receipt/m.read/$last") {
		t.Fatalf("pas d'accusé : %v", f.requetes)
	}
}

// ---- Live events through the syncer ----

func TestSyncDirect(t *testing.T) {
	s := capturer(t)
	f := nouveauFaux(t)
	p := pontConnecte(t, f)
	r := nouveauSalon("!r:hs.test")
	r.Members["@bob:hs.test"] = &membre{Name: "Bob", Membership: "join"}
	p.salons[r.ID] = r
	p.remember(Message{ID: "$old", Conv: r.ID, Text: "ancien", FromMe: true, Time: 1, Kind: "matrix"})
	var resp mautrix.RespSync
	if err := json.Unmarshal([]byte(`{"next_batch":"x","rooms":{"join":{"!r:hs.test":{"timeline":{"events":[
	 {"type":"m.room.message","sender":"@bob:hs.test","event_id":"$n","origin_server_ts":10,"content":{"msgtype":"m.image","body":"photo.jpg","url":"mxc://hs.test/img","info":{"mimetype":"image/jpeg","size":1234,"w":10,"h":20}}},
	 {"type":"m.room.message","sender":"@bob:hs.test","event_id":"$n2","origin_server_ts":11,"content":{"msgtype":"m.text","body":"> <@jo:hs.test> ancien\n\noui","m.relates_to":{"m.in_reply_to":{"event_id":"$old"}}}}]},
	 "unread_notifications":{"notification_count":2,"highlight_count":0}}}}}`), &resp); err != nil {
		t.Fatal(err)
	}
	p.traiterReponse(context.Background(), &resp, "avant")
	img := s.attendre(t, "message", func(e map[string]any) bool { return e["item"].(map[string]any)["id"] == "$n" })
	att := img["item"].(map[string]any)["attachments"].([]any)[0].(map[string]any)
	if att["media_id"] != "mxc://hs.test/img" || att["mime"] != "image/jpeg" || att["w"] != float64(10) {
		t.Fatalf("pièce jointe : %v", att)
	}
	rep := s.attendre(t, "message", func(e map[string]any) bool { return e["item"].(map[string]any)["id"] == "$n2" })
	it := rep["item"].(map[string]any)
	if it["reply_to_me"] != true || it["text"] != "↪ Vous : ancien\noui" {
		t.Fatalf("réponse : %v", it)
	}
	c := s.attendre(t, "conversation", nil)
	if ci := c["item"].(map[string]any); ci["preview"] != "oui" && !strings.Contains(ci["preview"].(string), "oui") || ci["unread"] != true {
		t.Fatalf("conversation : %v", c)
	}
}

// ---- Pure functions ----

func TestClassement(t *testing.T) {
	salons := map[string]*salon{}
	grand := nouveauSalon("!big:hs.test")
	grand.Joined = 80
	salons[grand.ID] = grand
	deux := nouveauSalon("!two:hs.test")
	deux.Members["@jo:hs.test"] = &membre{Membership: "join"}
	deux.Members["@bob:hs.test"] = &membre{Membership: "join", Name: "Bob"}
	salons[deux.ID] = deux
	esp := nouveauSalon("!e:hs.test")
	esp.Space = true
	esp.Name = "E"
	salons[esp.ID] = esp
	enf := nouveauSalon("!enf:hs.test")
	enf.Parents = []string{"!e:hs.test"} // known only through m.space.parent
	salons[enf.ID] = enf
	cx := contexte{me: "@jo:hs.test", monServ: "hs.test", salons: salons}
	if grand.sorte(cx) != sorteSalon || deux.sorte(cx) != sorteDirect || esp.sorte(cx) != sorteEspace || enf.sorte(cx) != sorteSalon {
		t.Fatalf("classement : %s %s %s %s", grand.sorte(cx), deux.sorte(cx), esp.sorte(cx), enf.sorte(cx))
	}
	if c := enf.convOut(cx); c.Parent != "!e:hs.test" || c.ParentName != "E" || c.Section != "" {
		t.Fatalf("parent : %+v", c)
	}
	if deux.nomSalon("@jo:hs.test") != "Bob" {
		t.Fatal(deux.nomSalon("@jo:hs.test"))
	}
	// A cycle of spaces does not loop.
	esp.Parents = []string{"!enf2:hs.test"}
	e2 := nouveauSalon("!enf2:hs.test")
	e2.Space, e2.Parents = true, []string{"!e:hs.test"}
	salons[e2.ID] = e2
	if haut, _ := cx.racine(enf.ID); haut == "" {
		t.Fatal("racine vide")
	}
}

func TestLectureSeule(t *testing.T) {
	c := map[string]any{"users": map[string]any{"@jo:hs.test": float64(50)}, "events_default": float64(0), "events": map[string]any{"m.room.message": float64(100)}}
	if !lectureSeule(c, "@jo:hs.test") {
		t.Fatal("annonces : lecture seule attendue")
	}
	if lectureSeule(map[string]any{}, "@jo:hs.test") {
		t.Fatal("salon ordinaire en lecture seule")
	}
}

func TestMentionne(t *testing.T) {
	if !mentionne("salut Jo !", "Jo") || mentionne("Joséphine", "Jo") || !mentionne("ping @jo:hs.test", "@jo:hs.test") {
		t.Fatal("mentionne")
	}
}

func TestConvertirChiffre(t *testing.T) {
	var ev event.Event
	_ = json.Unmarshal([]byte(`{"type":"m.room.message","sender":"@bob:hs.test","event_id":"$f","origin_server_ts":3,"content":{"msgtype":"m.file","body":"légende","filename":"doc.pdf","file":{"url":"mxc://hs.test/enc","key":{"kty":"oct","alg":"A256CTR","ext":true,"k":"AAAA","key_ops":["encrypt","decrypt"]},"iv":"AAAAAAAAAAAAAAAAAAAAAA","hashes":{"sha256":"AAAA"},"v":"v2"},"info":{"mimetype":"application/pdf","size":99}}}`), &ev)
	m, ok := convertir(&ev, "!r", "@jo:hs.test", localpart)
	if !ok || len(m.Attachments) != 1 || m.Text != "légende" {
		t.Fatalf("%+v", m)
	}
	a := m.Attachments[0]
	var fi event.EncryptedFileInfo
	if a.MediaID != "mxc://hs.test/enc" || json.Unmarshal(a.Key, &fi) != nil || fi.URL != "mxc://hs.test/enc" || a.Name != "doc.pdf" {
		t.Fatalf("pièce chiffrée : %+v", a)
	}
	// The download command takes this key back as base64.
	b, _ := json.Marshal(map[string]any{"cmd": "download", "media_id": a.MediaID, "key": a.Key})
	var cmd Cmd
	_ = json.Unmarshal(b, &cmd)
	if !bytes.Equal(cmd.cleBrute(), a.Key) {
		t.Fatal("clé de pièce jointe perdue en route")
	}
	// And a recovery key with spaces passes as text.
	_ = json.Unmarshal([]byte(`{"cmd":"cle_recuperation","key":"EsTc 1234 abcd"}`), &cmd)
	if cmd.cleTexte() != "EsTc 1234 abcd" {
		t.Fatalf("clé de récupération : %q", cmd.cleTexte())
	}
}

func TestDecoderCleSauvegarde(t *testing.T) {
	brut := bytes.Repeat([]byte{7}, 32)
	k1, err := decoderCleSauvegarde(brut)
	if err != nil {
		t.Fatal(err)
	}
	k2, err := decoderCleSauvegarde([]byte("BwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwc="))
	if err != nil || !bytes.Equal(k1.Bytes(), k2.Bytes()) {
		t.Fatalf("base64 : %v", err)
	}
}

func TestRetireSysteme(t *testing.T) {
	m := retire(Message{ID: "1", Conv: "c", Text: "salut", Edited: true})
	b, _ := json.Marshal(m)
	if m.System != "deleted" || m.Text != "🚫 Message retiré" || !strings.Contains(string(b), `"system":"deleted"`) || strings.Contains(string(b), "edited") {
		t.Fatalf("%s", b)
	}
}
