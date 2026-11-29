package main

// Tests with synthetic data only: a fake GroupMe (httptest) for the API,
// the image service and the Faye push. No real account, no network.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

// ---- Tools ----

type sortie struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *sortie) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(b)
}

func (s *sortie) evs() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	var l []map[string]any
	for _, ligne := range strings.Split(s.buf.String(), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(ligne), &m) == nil {
			l = append(l, m)
		}
	}
	return l
}

func (s *sortie) attendre(t *testing.T, quoi func(map[string]any) bool) map[string]any {
	t.Helper()
	fin := time.Now().Add(10 * time.Second)
	for time.Now().Before(fin) {
		for _, e := range s.evs() {
			if quoi(e) {
				return e
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("événement attendu jamais venu ; reçus : %v", s.evs())
	return nil
}

func capturer(t *testing.T) *sortie {
	s := &sortie{}
	outMu.Lock()
	out = json.NewEncoder(s)
	outMu.Unlock()
	log = zerolog.New(io.Discard)
	t.Setenv("JASETTE_DATA", t.TempDir())
	t.Setenv("JASETTE_MEDIA", t.TempDir())
	return s
}

func item(e map[string]any) map[string]any {
	it, _ := e["item"].(map[string]any)
	return it
}

const jetonEssai = "abcdefABCDEF0123456789abcdef"

// ---- Pure functions ----

func TestConvertir(t *testing.T) {
	gm := gmMessage{ID: "m2", CreatedAt: 1700000000, SenderID: "200", UserID: "200", GroupID: "1", Name: "Alice",
		Text: ptr("salut @Moi"), FavoritedBy: []string{"100", "300"},
		Attachments: []gmPiece{
			{Type: "image", URL: "https://i.groupme.com/1024x768.png.abc"},
			{Type: "reply", ReplyID: "m1", BaseReplyID: "m0"},
			{Type: "mentions", UserIDs: []string{"100"}},
			{Type: "location", Name: "Café"},
		}}
	m, ok := convertir(&gm, "1", "100")
	if !ok || m.FromMe || m.Sender != "Alice" || m.SenderID != "200" || m.Time != 1700000000000 || !m.MentionsMe {
		t.Fatalf("message : %+v", m)
	}
	if m.Text != "salut @Moi\n📍 Café" || m.ReplyTo != "m1" || m.baseReply != "m0" {
		t.Fatalf("texte, réponse : %+v", m)
	}
	if len(m.Attachments) != 1 || m.Attachments[0].W != 1024 || m.Attachments[0].Mime != "image/png" {
		t.Fatalf("image : %+v", m.Attachments)
	}
	var cle clePiece
	if json.Unmarshal(m.Attachments[0].Key, &cle) != nil || cle.Thumb != "https://i.groupme.com/1024x768.png.abc.large" {
		t.Fatalf("clé : %s", m.Attachments[0].Key)
	}
	if len(m.Reactions) != 2 || !m.Reactions[0].FromMe || m.Reactions[1].Actor != "300" || m.Reactions[0].Emoji != "❤️" {
		t.Fatalf("j'aime : %+v", m.Reactions)
	}
	cite := Message{ID: "m1", Text: "la question", FromMe: true}
	citer(&m, &cite)
	if !m.ReplyToMe || !strings.HasPrefix(m.Text, "↪ Vous : la question\n") {
		t.Fatalf("citation : %q", m.Text)
	}
	// Newer reactions field, an image outside GroupMe ignored, a system message.
	gm2 := gmMessage{ID: "m3", CreatedAt: 1, SenderID: "100", Text: ptr("x"),
		Reactions:   []gmReaction{{Type: "unicode", Code: json.RawMessage(`"😂"`), UserIDs: []string{"200"}}, {Type: "emoji", Code: json.RawMessage(`[1,2]`), UserIDs: []string{"300"}}},
		Attachments: []gmPiece{{Type: "image", URL: "https://exemple.com/x.jpg"}}}
	m2, _ := convertir(&gm2, "1", "100")
	if !m2.FromMe || len(m2.Attachments) != 0 || len(m2.Reactions) != 2 || m2.Reactions[0].Emoji != "😂" || m2.Reactions[1].Emoji != "❤️" {
		t.Fatalf("réactions : %+v", m2)
	}
	sys := gmMessage{ID: "m4", CreatedAt: 2, System: true, SenderID: "system", Text: ptr("Alice a ajouté Bob")}
	if m3, _ := convertir(&sys, "1", "100"); m3.Kind != "admin" || m3.Sender != "" {
		t.Fatalf("système : %+v", m3)
	}
	if idConvDirecte("200", "100") != "100+200" || idConvDirecte("9", "10") != "9+10" {
		t.Fatal("idConvDirecte")
	}
	if !jetonValide(jetonEssai) || jetonValide("court") || jetonValide("abc def ghi jkl mno pqr stu") {
		t.Fatal("jetonValide")
	}
}

func ptr(s string) *string { return &s }

// ---- A fake GroupMe ----

type fauxGM struct {
	srv     *httptest.Server
	mu      sync.Mutex
	corps   map[string][]map[string]any
	appels  []string
	pousser chan string
	refuser bool
}

func nouveauFaux(t *testing.T) *fauxGM {
	f := &fauxGM{corps: map[string][]map[string]any{}, pousser: make(chan string, 8)}
	f.srv = httptest.NewServer(http.HandlerFunc(f.servir))
	t.Cleanup(f.srv.Close)
	a, i, pu := baseAPI, baseImage, basePush
	baseAPI, baseImage, basePush, hoteEssai = f.srv.URL+"/v3", f.srv.URL+"/img", f.srv.URL+"/faye", f.srv.URL
	t.Cleanup(func() { baseAPI, baseImage, basePush, hoteEssai = a, i, pu, "" })
	return f
}

func (f *fauxGM) recus(cle string) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.corps[cle]...)
}

func (f *fauxGM) repondre(w http.ResponseWriter, code int, v string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = io.WriteString(w, `{"response":`+v+`,"meta":{"code":`+itoa(code)+`}}`)
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func (f *fauxGM) servir(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	cle := r.Method + " " + r.URL.Path
	var corps map[string]any
	_ = json.Unmarshal(b, &corps)
	f.mu.Lock()
	f.appels = append(f.appels, cle)
	f.corps[cle] = append(f.corps[cle], corps)
	f.mu.Unlock()
	img := f.srv.URL + "/i/1024x768.jpeg.abc"
	switch {
	case r.URL.Path == "/faye":
		var msgs []fayeMsg
		_ = json.Unmarshal(b, &msgs)
		w.Header().Set("Content-Type", "application/json")
		if len(msgs) == 0 {
			_, _ = io.WriteString(w, "[]")
			return
		}
		switch msgs[0].Channel {
		case "/meta/handshake":
			_, _ = io.WriteString(w, `[{"channel":"/meta/handshake","successful":true,"clientId":"c1","version":"1.0"}]`)
		case "/meta/subscribe":
			ok := msgs[0].Subscription == "/user/100" && msgs[0].Ext["access_token"] == jetonEssai && msgs[0].ClientID == "c1"
			_, _ = io.WriteString(w, `[{"channel":"/meta/subscribe","successful":`+map[bool]string{true: "true", false: "false"}[ok]+`}]`)
		case "/meta/connect":
			select {
			case ev := <-f.pousser:
				_, _ = io.WriteString(w, `[{"channel":"/user/100","data":`+ev+`},{"channel":"/meta/connect","successful":true}]`)
			case <-time.After(200 * time.Millisecond):
				_, _ = io.WriteString(w, `[{"channel":"/meta/connect","successful":true}]`)
			case <-r.Context().Done():
			}
		}
		return
	case strings.HasPrefix(r.URL.Path, "/i/"):
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("\xff\xd8\xff\xe0 faux jpeg " + r.URL.Path))
		return
	case r.URL.Path == "/img/pictures":
		if r.Header.Get("X-Access-Token") != jetonEssai {
			w.WriteHeader(401)
			return
		}
		_, _ = io.WriteString(w, `{"payload":{"url":"`+f.srv.URL+`/i/10x10.png.neuf","picture_url":"`+f.srv.URL+`/i/10x10.png.neuf"}}`)
		return
	}
	if f.refuser || r.Header.Get("X-Access-Token") != jetonEssai {
		f.repondre(w, 401, "null")
		return
	}
	switch cle {
	case "GET /v3/users/me":
		f.repondre(w, 200, `{"id":"100","name":"Moi","image_url":"`+f.srv.URL+`/i/moi"}`)
	case "GET /v3/groups":
		f.repondre(w, 200, `[{"id":"1","name":"Chalet","image_url":"`+f.srv.URL+`/i/chalet","created_at":1600000000,
			"messages":{"count":3,"last_message_id":"m3","last_message_created_at":1700000300,"preview":{"nickname":"Alice","text":"on y va ?"}}}]`)
	case "GET /v3/chats":
		f.repondre(w, 200, `[{"created_at":1600000000,"updated_at":1700000100,"other_user":{"id":"200","name":"Alice","avatar_url":"`+f.srv.URL+`/i/alice"},
			"last_message":{"id":"d1","conversation_id":"100+200","sender_id":"200","recipient_id":"100","created_at":1700000100,"text":"coucou","name":"Alice"}}]`)
	case "GET /v3/groups/1/messages":
		f.repondre(w, 200, `{"count":3,"messages":[
			{"id":"m3","created_at":1700000300,"user_id":"200","sender_id":"200","group_id":"1","name":"Alice","avatar_url":"`+f.srv.URL+`/i/alice","text":"on y va ?","favorited_by":["100"],
			 "attachments":[{"type":"reply","reply_id":"m2","base_reply_id":"m2"},{"type":"image","url":"`+img+`"}]},
			{"id":"m2","created_at":1700000200,"user_id":"100","sender_id":"100","group_id":"1","name":"Moi","text":"samedi ?","favorited_by":[]},
			{"id":"m1","created_at":1700000100,"user_id":"system","sender_id":"system","group_id":"1","system":true,"text":"Alice a créé le groupe"}]}`)
	case "GET /v3/direct_messages":
		w.WriteHeader(http.StatusNotModified)
	case "POST /v3/direct_messages":
		dm := corps["direct_message"].(map[string]any)
		f.repondre(w, 201, `{"direct_message":{"id":"d9","source_guid":"`+dm["source_guid"].(string)+`","conversation_id":"100+200","sender_id":"100","recipient_id":"200","created_at":1700000900,"text":"`+dm["text"].(string)+`","name":"Moi"}}`)
	case "POST /v3/groups/1/messages":
		m := corps["message"].(map[string]any)
		atts, _ := json.Marshal(m["attachments"])
		f.repondre(w, 201, `{"message":{"id":"m9","source_guid":"`+m["source_guid"].(string)+`","group_id":"1","sender_id":"100","user_id":"100","created_at":1700000950,"text":"`+m["text"].(string)+`","attachments":`+string(atts)+`}}`)
	case "DELETE /v3/conversations/1/messages/m9":
		f.repondre(w, 204, "null")
	case "POST /v3/messages/1/m3/like", "POST /v3/messages/1/m3/unlike":
		f.repondre(w, 200, "null")
	default:
		f.repondre(w, 404, "null")
	}
}

func TestParcours(t *testing.T) {
	s := capturer(t)
	f := nouveauFaux(t)
	ctx, annule := context.WithCancel(context.Background())
	defer annule()
	p := newPont(ctx)
	p.rest.gap, p.cdn.gap = 0, 0

	p.commande(Cmd{Cmd: "login", Cookies: map[string]string{"token": jetonEssai}})
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "paired" })
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "state" && e["state"] == "ready" })
	if a := s.attendre(t, func(e map[string]any) bool { return e["ev"] == "account" }); a["id"] != "100" || a["name"] != "Moi" {
		t.Fatalf("compte : %v", a)
	}
	st, err := os.Stat(filepath.Join(os.Getenv("JASETTE_DATA"), "groupme", "session.json"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("session.json : %v %v", st, err)
	}
	liste := s.attendre(t, func(e map[string]any) bool { return e["ev"] == "conversations" })
	items := liste["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("liste : %v", items)
	}
	g, d := items[0].(map[string]any), items[1].(map[string]any)
	if g["id"] != "1" || g["group"] != true || g["unread"] != false || g["preview"] != "on y va ?" {
		t.Fatalf("groupe : %v", g)
	}
	if d["id"] != "u200" || d["name"] != "Alice" || d["preview"] != "coucou" || d["unread"] != false {
		t.Fatalf("directe : %v", d)
	}
	for _, e := range s.evs() {
		b, _ := json.Marshal(e)
		if strings.Contains(string(b), jetonEssai) {
			t.Fatalf("jeton dans un événement : %s", b)
		}
	}

	// History: reply quoted, image, like, system message.
	p.commande(Cmd{Cmd: "messages", Conv: "1", Count: 30})
	page := s.attendre(t, func(e map[string]any) bool { return e["ev"] == "messages" && e["conv"] == "1" })
	ms := page["items"].([]any)
	if len(ms) != 3 {
		t.Fatalf("page : %v", page)
	}
	m3 := ms[2].(map[string]any)
	if m3["reply_to"] != "m2" || !strings.HasPrefix(m3["text"].(string), "↪ Vous : samedi ?\n") || m3["reply_to_me"] != true {
		t.Fatalf("réponse : %v", m3)
	}
	if ms[0].(map[string]any)["kind"] != "admin" {
		t.Fatalf("système : %v", ms[0])
	}
	// Direct history: 304 → empty page.
	p.commande(Cmd{Cmd: "messages", Conv: "u200"})
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "messages" && e["conv"] == "u200" && e["more"] == false })

	// Push: a new message in the group → unread; « read » only moves the local mark.
	f.pousser <- `{"type":"line.create","subject":{"id":"m4","group_id":"1","sender_id":"200","user_id":"200","name":"Alice","created_at":1700000400,"text":"youhou","attachments":[{"type":"mentions","user_ids":["100"]}]}}`
	m4 := s.attendre(t, func(e map[string]any) bool { return e["ev"] == "message" && item(e)["id"] == "m4" })
	if item(m4)["mentions_me"] != true {
		t.Fatalf("poussée : %v", m4)
	}
	s.attendre(t, func(e map[string]any) bool {
		return e["ev"] == "conversation" && item(e)["id"] == "1" && item(e)["unread"] == true
	})
	f.mu.Lock()
	nAppels := len(f.appels)
	f.mu.Unlock()
	p.commande(Cmd{Cmd: "read", Conv: "1"})
	s.attendre(t, func(e map[string]any) bool {
		return e["ev"] == "conversation" && item(e)["id"] == "1" && item(e)["unread"] == false
	})
	time.Sleep(100 * time.Millisecond)
	f.mu.Lock()
	for _, a := range f.appels[nAppels:] {
		if !strings.Contains(a, "/faye") {
			t.Fatalf("« read » a parlé à GroupMe : %s", a)
		}
	}
	f.mu.Unlock()
	b, _ := os.ReadFile(filepath.Join(os.Getenv("JASETTE_DATA"), "groupme", "etat.json"))
	if !strings.Contains(string(b), `"1":1700000400000`) {
		t.Fatalf("etat.json : %s", b)
	}

	// Sending in the direct conversation: source_guid, recipient, tmp_id.
	p.commande(Cmd{Cmd: "send", Conv: "u200", Text: "bonjour", TmpID: "tmp1"})
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "sent" && e["tmp_id"] == "tmp1" && e["ok"] == true })
	s.attendre(t, func(e map[string]any) bool {
		return e["ev"] == "message" && item(e)["tmp_id"] == "tmp1" && item(e)["from_me"] == true
	})
	dm := f.recus("POST /v3/direct_messages")[0]["direct_message"].(map[string]any)
	if dm["recipient_id"] != "200" || !strings.HasPrefix(dm["source_guid"].(string), "jasette-") {
		t.Fatalf("envoi direct : %v", dm)
	}

	// Reply with an image in the group: image service, then the message.
	img := filepath.Join(t.TempDir(), "photo.png")
	_ = os.WriteFile(img, []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), 0o600)
	p.commande(Cmd{Cmd: "send_media", Conv: "1", Path: img, TmpID: "tmp2", ReplyTo: "m3", Text: "voilà"})
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "sent" && e["tmp_id"] == "tmp2" && e["ok"] == true })
	gmsg := f.recus("POST /v3/groups/1/messages")[0]["message"].(map[string]any)
	atts, _ := json.Marshal(gmsg["attachments"])
	if !strings.Contains(string(atts), `"type":"image"`) || !strings.Contains(string(atts), `"reply_id":"m3"`) || gmsg["text"] != "voilà" {
		t.Fatalf("envoi d'image : %v", gmsg)
	}
	// Removing my message.
	p.commande(Cmd{Cmd: "retirer", Conv: "1", ID: "m9"})
	s.attendre(t, func(e map[string]any) bool {
		return e["ev"] == "message" && item(e)["id"] == "m9" && item(e)["system"] == "deleted"
	})
	p.commande(Cmd{Cmd: "retirer", Conv: "1", ID: "m3"})
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == "retirer" && e["id"] == "m3" })
	// A file that is not an image: refused.
	txt := filepath.Join(t.TempDir(), "notes.txt")
	_ = os.WriteFile(txt, []byte("du texte"), 0o600)
	p.commande(Cmd{Cmd: "send_media", Conv: "1", Path: txt, TmpID: "tmp3"})
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "sent" && e["tmp_id"] == "tmp3" && e["ok"] == false })

	// Like: ❤️ → like; 😂 refused; empty → unlike.
	p.commande(Cmd{Cmd: "react", Conv: "1", ID: "m3", Emoji: "😂"})
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == "react" })
	p.commande(Cmd{Cmd: "react", Conv: "1", ID: "m3", Emoji: "❤️"})
	s.attendre(t, func(e map[string]any) bool { return len(f.recus("POST /v3/messages/1/m3/like")) == 1 })
	p.commande(Cmd{Cmd: "react", Conv: "1", ID: "m3", Emoji: ""})
	s.attendre(t, func(e map[string]any) bool { return len(f.recus("POST /v3/messages/1/m3/unlike")) == 1 })

	// Download: the thumbnail by default, the original on « full ».
	k, _ := json.Marshal(clePiece{URL: f.srv.URL + "/i/1024x768.jpeg.abc", Thumb: f.srv.URL + "/i/1024x768.jpeg.abc.large"})
	p.commande(Cmd{Cmd: "download", MediaID: f.srv.URL + "/i/1024x768.jpeg.abc", Key: k})
	md := s.attendre(t, func(e map[string]any) bool { return e["ev"] == "media" })
	if md["full"] != false || md["path"] == nil {
		t.Fatalf("vignette : %v", md)
	}
	p.commande(Cmd{Cmd: "download", MediaID: "https://exemple.com/x.jpg"})
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "media" && e["error"] != nil })

	// Unpair.
	p.commande(Cmd{Cmd: "unpair"})
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "state" && e["state"] == "unpaired" })
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(os.Getenv("JASETTE_DATA"), "groupme", "session.json")); !os.IsNotExist(err) {
		t.Fatal("session.json encore là")
	}
}

func TestJetonRefuse(t *testing.T) {
	s := capturer(t)
	f := nouveauFaux(t)
	f.refuser = true
	p := newPont(context.Background())
	p.rest.gap = 0
	p.commande(Cmd{Cmd: "login", Token: jetonEssai})
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == "login" })
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "state" && e["state"] == "unpaired" })
	p.commande(Cmd{Cmd: "login", Token: "pas un jeton"})
	time.Sleep(50 * time.Millisecond)
}

func TestCommandesRefusees(t *testing.T) {
	s := capturer(t)
	p := newPont(context.Background())
	for _, c := range []string{"pair", "archive", "delete", "create_group", "edit"} {
		p.commande(Cmd{Cmd: c})
		s.attendre(t, func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == c })
	}
	p.commande(Cmd{Cmd: "note_set", Text: "x"})
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "note_result" && e["ok"] == false })
}
