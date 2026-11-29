package main

// Tests with synthetic data only: a fake Slack (httptest) for the Web API
// and the RTM socket. No real account, no network.

import (
	"bytes"
	"context"
	"encoding/json"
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

	"github.com/coder/websocket"
	"github.com/rs/zerolog"
)

// ---- Tools ----

// sortie: captures the events emitted by the bridge.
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

func est(ev string) func(map[string]any) bool {
	return func(e map[string]any) bool { return e["ev"] == ev }
}

type noms map[string]string

func (n noms) nomPersonne(team, uid string) string { return n[uid] }
func (n noms) nomCanal(team, cid string) string    { return n[cid] }

// ---- Pure functions ----

func TestTS(t *testing.T) {
	if tsMillis("1700000000.123456") != 1700000000123 {
		t.Fatal(tsMillis("1700000000.123456"))
	}
	if compareTS("1700000000.000200", "1700000000.000100") != 1 || compareTS("", "1") != -1 || compareTS("9.5", "10.1") != -1 {
		t.Fatal("compareTS")
	}
	if compareTS("1700000000.1", "1700000000.100000") != 0 {
		t.Fatal("compareTS fraction")
	}
}

func TestRendre(t *testing.T) {
	r := noms{"U1": "Alice", "C9": "général"}
	cas := map[string]string{
		"salut <@U1> !":                          "salut @Alice !",
		"<@U2|bob> et <@U3>":                     "@bob et @U3",
		"voir <#C9> et <#C8|random>":             "voir #général et #random",
		"<!here> réunion":                        "@here réunion",
		"<https://ex.com|le site> <https://a.b>": "le site (https://ex.com) https://a.b",
		"<mailto:a@b.c|a@b.c>":                   "a@b.c",
		"a &lt;b&gt; &amp; c :tada: :inconnu:":   "a <b> & c 🎉 :inconnu:",
		"<!subteam^S1|@devs> go":                 "@devs go",
	}
	for in, want := range cas {
		if got := rendre(in, "T1", r); got != want {
			t.Errorf("%q → %q, attendu %q", in, got, want)
		}
	}
	if !mentionneMoi("hé <@UMOI>", "UMOI") || !mentionneMoi("<!channel>", "X") || mentionneMoi("<@U1>", "UMOI") {
		t.Fatal("mentionneMoi")
	}
}

func TestEmojis(t *testing.T) {
	if emojiDe("+1") != "👍" || emojiDe("+1::skin-tone-3") != "👍" || emojiDe("partyparrot") != ":partyparrot:" {
		t.Fatal("emojiDe")
	}
	if nomEmoji("👍") != "+1" || nomEmoji("❤") != "heart" || nomEmoji("❤️") != "heart" || nomEmoji(":partyparrot:") != "partyparrot" || nomEmoji("🦖") != "" {
		t.Fatal("nomEmoji")
	}
}

func TestLireConnexion(t *testing.T) {
	if _, err := lireConnexion(map[string]string{"jasette_equipes": "[]"}); err == nil {
		t.Fatal("sans cookie d accepté")
	}
	liste := `[{"id":"T1","token":"xoxc-1","name":"Acme","domain":"acme"},{"id":"bad","token":"xoxc-2"},{"id":"T2","token":"pas-un-jeton"}]`
	sf, err := lireConnexion(map[string]string{"d": "xoxd-abc%2F", "jasette_equipes": liste, "jasette_user_agent": "Mozilla/5.0 X"})
	if err != nil || len(sf.Equipes) != 1 || sf.Equipes[0].Domaine != "acme" || sf.D != "xoxd-abc%2F" || sf.UserAgent != "Mozilla/5.0 X" {
		t.Fatalf("liste : %+v %v", sf, err)
	}
	// localConfig_v2's « teams » object as is.
	dict := `{"T3":{"token":"xoxc-3","name":"Bêta","domain":"Beta.Evil/x","url":"https://beta.slack.com/"}}`
	sf, err = lireConnexion(map[string]string{"d": "xoxd-z", "jasette_equipes": dict})
	if err != nil || len(sf.Equipes) != 1 || sf.Equipes[0].ID != "T3" || sf.Equipes[0].Domaine != "" {
		t.Fatalf("objet : %+v %v", sf, err)
	}
	if baseDe(&sf.Equipes[0]) != "https://slack.com" && baseEssai == "" {
		t.Fatal("domaine invalide utilisé")
	}
	if _, err := lireConnexion(map[string]string{"d": "x; y", "jasette_equipes": liste}); err == nil {
		t.Fatal("cookie avec ; accepté")
	}
}

func TestConvertir(t *testing.T) {
	r := noms{"U1": "Alice"}
	raw := `{"type":"message","ts":"1700000001.000100","thread_ts":"1700000000.000100","user":"U1","parent_user_id":"UMOI",
		"text":"ok <@UMOI>","files":[{"id":"F1","name":"chat.png","mimetype":"image/png","size":10,"url_private_download":"https://files.slack.com/x/chat.png","thumb_1024":"https://files.slack.com/x/t.png","original_w":800,"original_h":600}],
		"reactions":[{"name":"heart","users":["UMOI","U1"],"count":3}]}`
	var sm slackMsg
	if err := json.Unmarshal([]byte(raw), &sm); err != nil {
		t.Fatal(err)
	}
	m, ok := convertir(&sm, "T1", "T1:C1", "UMOI", r)
	if !ok || m.Sender != "Alice" || m.FromMe || m.ReplyTo != "1700000000.000100" || !m.ReplyToMe || !m.MentionsMe || m.SenderID != "U1" {
		t.Fatalf("message : %+v", m)
	}
	if len(m.Attachments) != 1 || m.Attachments[0].MediaID != "T1:F1" || m.Attachments[0].W != 800 || m.Media != "chat.png" {
		t.Fatalf("pièces : %+v", m.Attachments)
	}
	var cle clePiece
	if json.Unmarshal(m.Attachments[0].Key, &cle) != nil || cle.Thumb == "" || cle.Team != "T1" {
		t.Fatalf("clé : %s", m.Attachments[0].Key)
	}
	if len(m.Reactions) != 3 || !m.Reactions[0].FromMe || m.Reactions[1].Sender != "Alice" || m.Reactions[2].Actor != "" {
		t.Fatalf("réactions : %+v", m.Reactions)
	}
	racine := Message{ID: "1700000000.000100", Text: "la question", FromMe: true}
	citer(&m, &racine)
	if m.ReplyText != "Vous : la question" || !strings.HasPrefix(m.Text, "↪ Vous : la question\n") {
		t.Fatalf("citation : %q", m.Text)
	}
	// A join: admin text in French.
	var j slackMsg
	_ = json.Unmarshal([]byte(`{"type":"message","subtype":"channel_join","ts":"5.1","user":"U1","text":"<@U1> has joined the channel"}`), &j)
	if m, ok := convertir(&j, "T1", "T1:C1", "UMOI", r); !ok || m.Kind != "admin" || m.Text != "Alice a rejoint le groupe" {
		t.Fatalf("arrivée : %+v", m)
	}
	// A bot.
	var b slackMsg
	_ = json.Unmarshal([]byte(`{"type":"message","subtype":"bot_message","ts":"6.1","bot_id":"B1","username":"CI","text":"","attachments":[{"fallback":"build ok"}]}`), &b)
	if m, ok := convertir(&b, "T1", "T1:C1", "UMOI", r); !ok || m.Sender != "CI" || m.Text != "build ok" {
		t.Fatalf("robot : %+v", m)
	}
}

// ---- A fake Slack ----

type fauxSlack struct {
	t       *testing.T
	srv     *httptest.Server
	mu      sync.Mutex
	appels  []string
	params  map[string][]url.Values
	ws      chan *websocket.Conn
	refuser bool // invalid_auth everywhere
}

func nouveauFaux(t *testing.T) *fauxSlack {
	f := &fauxSlack{t: t, params: map[string][]url.Values{}, ws: make(chan *websocket.Conn, 4)}
	f.srv = httptest.NewServer(http.HandlerFunc(f.servir))
	t.Cleanup(f.srv.Close)
	baseEssai, wsEssai, hoteEssai = f.srv.URL, true, f.srv.URL
	t.Cleanup(func() { baseEssai, wsEssai, hoteEssai = "", false, "" })
	return f
}

func (f *fauxSlack) appel(m string) []url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]url.Values(nil), f.params[m]...)
}

func (f *fauxSlack) servir(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/rtm" {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		f.ws <- c
		<-r.Context().Done()
		return
	}
	if r.URL.Path == "/fichiers/chat.png" {
		if !strings.Contains(r.Header.Get("Cookie"), "d=xoxd-essai") || r.Header.Get("Authorization") != "Bearer xoxc-essai" {
			http.Error(w, "non", 403)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nfaux"))
		return
	}
	method := strings.TrimPrefix(r.URL.Path, "/api/")
	_ = r.ParseForm()
	f.mu.Lock()
	f.appels = append(f.appels, method)
	f.params[method] = append(f.params[method], r.PostForm)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if f.refuser || r.PostForm.Get("token") != "xoxc-essai" || !strings.Contains(r.Header.Get("Cookie"), "d=xoxd-essai") {
		_, _ = io.WriteString(w, `{"ok":false,"error":"invalid_auth"}`)
		return
	}
	rep := map[string]string{
		"auth.test": `{"ok":true,"url":"https://acme.slack.com/","team":"Acme","user":"moi","team_id":"T1","user_id":"UMOI"}`,
		"team.info": `{"ok":true,"team":{"name":"Acme","icon":{"image_88":"` + f.srv.URL + `/icone.png","image_default":false}}}`,
		"users.conversations": `{"ok":true,"channels":[
			{"id":"D1","is_im":true,"user":"U1","created":1600000000},
			{"id":"C1","name":"general","is_channel":true,"created":1600000000},
			{"id":"G1","name":"mpdm-moi--alice--bob-1","is_mpim":true,"is_group":true,"is_private":true}],
			"response_metadata":{"next_cursor":""}}`,
		"client.counts": `{"ok":true,"channels":[{"id":"C1","last_read":"1700000000.000100","latest":"1700000005.000100","has_unreads":true,"mention_count":2}],
			"ims":[{"id":"D1","last_read":"1700000003.000000","latest":"1700000003.000000","has_unreads":false}],"mpims":[]}`,
		"conversations.history": `{"ok":true,"has_more":true,"messages":[
			{"type":"message","ts":"1700000003.000000","user":"U1","text":"dernier","reply_count":1,"thread_ts":"1700000003.000000"},
			{"type":"message","ts":"1700000002.000000","user":"UMOI","text":"avant"}]}`,
		"conversations.replies": `{"ok":true,"messages":[
			{"type":"message","ts":"1700000003.000000","user":"U1","text":"dernier","thread_ts":"1700000003.000000","reply_count":1},
			{"type":"message","ts":"1700000004.000000","user":"UMOI","text":"dans le fil","thread_ts":"1700000003.000000","parent_user_id":"U1"}]}`,
		"chat.postMessage":   `{"ok":true,"ts":"1700000010.000000","message":{"type":"message","ts":"1700000010.000000","user":"UMOI","text":"` + "a &amp; b" + `"}}`,
		"conversations.mark": `{"ok":true}`,
		"chat.update":        `{"ok":true,"channel":"D1","ts":"1700000010.000000","text":"corrigé","message":{"type":"message","user":"UMOI","text":"corrigé","edited":{"user":"UMOI","ts":"1700000011.000000"}}}`,
		"chat.delete":        `{"ok":true,"channel":"D1","ts":"1700000010.000000"}`,
		"reactions.add":      `{"ok":true}`,
		"reactions.remove":   `{"ok":true}`,
		"rtm.connect":        `{"ok":true,"url":"ws` + strings.TrimPrefix(f.srv.URL, "http") + `/rtm"}`,
	}
	if method == "users.info" {
		u := r.PostForm.Get("user")
		nom := map[string]string{"U1": "Alice", "U2": "Bob", "UMOI": "Moi Même"}[u]
		_, _ = io.WriteString(w, `{"ok":true,"user":{"id":"`+u+`","name":"`+strings.ToLower(nom)+`","profile":{"display_name":"`+nom+`","image_192":"`+f.srv.URL+`/p/`+u+`.png"}}}`)
		return
	}
	if s, ok := rep[method]; ok {
		_, _ = io.WriteString(w, s)
		return
	}
	_, _ = io.WriteString(w, `{"ok":false,"error":"unknown_method"}`)
}

func (f *fauxSlack) socket(t *testing.T) *websocket.Conn {
	select {
	case c := <-f.ws:
		return c
	case <-time.After(10 * time.Second):
		t.Fatal("pas de socket RTM")
	}
	return nil
}

func envoyerWS(t *testing.T, c *websocket.Conn, s string) {
	if err := c.Write(context.Background(), websocket.MessageText, []byte(s)); err != nil {
		t.Fatal(err)
	}
}

func cookiesEssai() map[string]string {
	return map[string]string{
		"d":               "xoxd-essai",
		"jasette_equipes": `[{"id":"T1","token":"xoxc-essai","name":"Acme","domain":"acme"}]`,
	}
}

func TestParcours(t *testing.T) {
	s := capturer(t)
	f := nouveauFaux(t)
	ctx, annule := context.WithCancel(context.Background())
	defer annule()
	p := newPont(ctx)
	p.rest.gap, p.cdn.gap = 0, 0

	p.commande(Cmd{Cmd: "login", Cookies: cookiesEssai()})
	s.attendre(t, est("paired"))
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "state" && e["state"] == "ready" })
	acc := s.attendre(t, est("account"))
	if acc["id"] != "T1:UMOI" {
		t.Fatalf("compte : %v", acc)
	}
	// The session is on disk, 0600, never in the events.
	st, err := os.Stat(filepath.Join(os.Getenv("JASETTE_DATA"), "slack", "session.json"))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("session.json : %v %v", st, err)
	}
	for _, e := range s.evs() {
		b, _ := json.Marshal(e)
		if strings.Contains(string(b), "xoxc-essai") || strings.Contains(string(b), "xoxd-essai") {
			t.Fatalf("secret dans un événement : %s", b)
		}
	}
	// The list, with names once the people are known.
	liste := s.attendre(t, func(e map[string]any) bool {
		if e["ev"] != "conversations" {
			return false
		}
		b, _ := json.Marshal(e["items"])
		return strings.Contains(string(b), `"name":"Alice"`)
	})
	items := liste["items"].([]any)
	var dm, canal, groupe map[string]any
	for _, x := range items {
		c := x.(map[string]any)
		switch c["id"] {
		case "T1:D1":
			dm = c
		case "T1:C1":
			canal = c
		case "T1:G1":
			groupe = c
		}
	}
	if dm == nil || dm["unread"] != false || dm["large"] != nil {
		t.Fatalf("DM : %v", dm)
	}
	if canal == nil || canal["large"] != true || canal["kind"] != "server" || canal["parent"] != "T1" || canal["parent_name"] != "Acme" || canal["unread"] != true || canal["mentions"].(float64) != 2 {
		t.Fatalf("canal : %v", canal)
	}
	if groupe == nil || groupe["group"] != true || groupe["name"] != "alice, bob" {
		t.Fatalf("groupe : %v", groupe)
	}
	// Nothing was marked read on its own.
	if len(f.appel("conversations.mark")) != 0 {
		t.Fatal("marqué lu sans « read »")
	}

	// History: a page plus the thread's reply, quoted.
	p.commande(Cmd{Cmd: "messages", Conv: "T1:D1", Count: 30})
	page := s.attendre(t, func(e map[string]any) bool { return e["ev"] == "messages" && e["conv"] == "T1:D1" })
	msgs := page["items"].([]any)
	if len(msgs) != 3 || page["more"] != true {
		t.Fatalf("page : %v", page)
	}
	rep := msgs[2].(map[string]any)
	if rep["reply_to"] != "1700000003.000000" || !strings.HasPrefix(rep["text"].(string), "↪ Alice : dernier\n") || rep["from_me"] != true {
		t.Fatalf("réponse dans le fil : %v", rep)
	}

	// Sending: escaped text, tmp_id, sent then message.
	p.commande(Cmd{Cmd: "send", Conv: "T1:D1", Text: "a & b", TmpID: "tmp1", ReplyTo: "1700000004.000000"})
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "sent" && e["tmp_id"] == "tmp1" && e["ok"] == true })
	s.attendre(t, func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "message" && it["tmp_id"] == "tmp1" && it["text"] == "a & b"
	})
	pm := f.appel("chat.postMessage")
	if len(pm) != 1 || pm[0].Get("text") != "a &amp; b" || pm[0].Get("thread_ts") != "1700000003.000000" {
		t.Fatalf("chat.postMessage : %v", pm)
	}

	// Edit, then remove, my message (pont-irc/SALONS.md §7).
	p.commande(Cmd{Cmd: "edit", Conv: "T1:D1", ID: "1700000010.000000", Text: "corrigé"})
	s.attendre(t, func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "message" && it["id"] == "1700000010.000000" && it["edited"] == true && it["tmp_id"] == "tmp1" && it["text"] == "corrigé"
	})
	p.commande(Cmd{Cmd: "retirer", Conv: "T1:D1", ID: "1700000010.000000"})
	s.attendre(t, func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "message" && it["id"] == "1700000010.000000" && it["system"] == "deleted"
	})
	if d := f.appel("chat.delete"); len(d) != 1 || d[0].Get("ts") != "1700000010.000000" {
		t.Fatalf("chat.delete : %v", d)
	}

	// Read: only on request, and only if unread.
	p.commande(Cmd{Cmd: "read", Conv: "T1:D1"})
	p.commande(Cmd{Cmd: "read", Conv: "T1:C1"})
	fin := time.Now().Add(5 * time.Second)
	for len(f.appel("conversations.mark")) == 0 && time.Now().Before(fin) {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if mk := f.appel("conversations.mark"); len(mk) != 1 || mk[0].Get("channel") != "C1" || mk[0].Get("ts") != "1700000005.000100" {
		t.Fatalf("conversations.mark : %v", mk)
	}

	// React: ❤️ → heart.
	p.commande(Cmd{Cmd: "react", Conv: "T1:D1", ID: "1700000003.000000", Emoji: "❤️"})
	fin = time.Now().Add(5 * time.Second)
	for len(f.appel("reactions.add")) == 0 && time.Now().Before(fin) {
		time.Sleep(20 * time.Millisecond)
	}
	if ra := f.appel("reactions.add"); len(ra) != 1 || ra[0].Get("name") != "heart" || ra[0].Get("timestamp") != "1700000003.000000" {
		t.Fatalf("reactions.add : %v", ra)
	}

	// Live: new message, reaction, edit, removal, read elsewhere.
	ws := f.socket(t)
	envoyerWS(t, ws, `{"type":"hello"}`)
	envoyerWS(t, ws, `{"type":"message","channel":"C1","user":"U1","ts":"1700000020.000000","text":"<!here> réunion"}`)
	m := s.attendre(t, func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "message" && it["id"] == "1700000020.000000"
	})
	if it := m["item"].(map[string]any); it["mentions_me"] != true || it["text"] != "@here réunion" || it["sender"] != "Alice" {
		t.Fatalf("message en direct : %v", it)
	}
	envoyerWS(t, ws, `{"type":"reaction_added","user":"U1","reaction":"tada","item":{"type":"message","channel":"C1","ts":"1700000020.000000"}}`)
	s.attendre(t, func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		b, _ := json.Marshal(it["reactions"])
		return e["ev"] == "message" && it["id"] == "1700000020.000000" && strings.Contains(string(b), "🎉")
	})
	envoyerWS(t, ws, `{"type":"message","subtype":"message_changed","channel":"C1","message":{"type":"message","user":"U1","ts":"1700000020.000000","text":"réunion annulée","edited":{"user":"U1","ts":"1700000021.000000"}}}`)
	s.attendre(t, func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "message" && it["id"] == "1700000020.000000" && it["text"] == "réunion annulée"
	})
	envoyerWS(t, ws, `{"type":"message","subtype":"message_deleted","channel":"C1","deleted_ts":"1700000020.000000"}`)
	s.attendre(t, func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "message" && it["id"] == "1700000020.000000" && it["system"] == "deleted"
	})
	envoyerWS(t, ws, `{"type":"user_typing","channel":"D1","user":"U1"}`)
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "typing" && e["conv"] == "T1:D1" && e["on"] == true })
	envoyerWS(t, ws, `{"type":"channel_left","channel":"C1"}`)
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "deleted" && e["conv"] == "T1:C1" })

	// Download: the file host gets the cookie and the token.
	k, _ := json.Marshal(clePiece{Team: "T1", URL: f.srv.URL + "/fichiers/chat.png"})
	p.commande(Cmd{Cmd: "download", MediaID: "T1:F1", Key: k})
	md := s.attendre(t, est("media"))
	if md["path"] == nil || md["full"] != true {
		t.Fatalf("téléchargement : %v", md)
	}
	// An address outside Slack is refused.
	k2, _ := json.Marshal(clePiece{Team: "T1", URL: "https://exemple.com/x.png"})
	p.commande(Cmd{Cmd: "download", MediaID: "T1:F2", Key: k2})
	s.attendre(t, func(e map[string]any) bool {
		return e["ev"] == "media" && e["media_id"] == "T1:F2" && e["error"] != nil
	})

	// unpair: everything forgotten.
	p.commande(Cmd{Cmd: "unpair"})
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "state" && e["state"] == "unpaired" })
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(os.Getenv("JASETTE_DATA"), "slack", "session.json")); !os.IsNotExist(err) {
		t.Fatal("session.json encore là")
	}
}

func TestSessionRefusee(t *testing.T) {
	s := capturer(t)
	f := nouveauFaux(t)
	f.refuser = true
	p := newPont(context.Background())
	p.rest.gap = 0
	p.commande(Cmd{Cmd: "login", Cookies: cookiesEssai()})
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == "login" })
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "state" && e["state"] == "unpaired" })
}

func TestCommandesRefusees(t *testing.T) {
	s := capturer(t)
	p := newPont(context.Background())
	for _, c := range []string{"pair", "archive", "delete", "create_group"} {
		p.commande(Cmd{Cmd: c})
		s.attendre(t, func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == c })
	}
	p.commande(Cmd{Cmd: "note_set", Text: "x"})
	s.attendre(t, func(e map[string]any) bool { return e["ev"] == "note_result" && e["ok"] == false })
}
