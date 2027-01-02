package main

// The Threads bridge's tests: never against threads.com. A local server plays
// the page, the GraphQL requests and the « lightspeed » socket; the data is
// built here, in the shapes of the page's own requests.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-meta/pkg/instameow/mdCoreSync"
	"go.mau.fi/mautrix-meta/pkg/messagix/dgw"
	"google.golang.org/protobuf/proto"
)

const (
	moiT     = "17800000000000001"
	bob      = "17800000000000002"
	zoe      = "17800000000000003"
	dsUser   = "9001"
	filBob   = "340282366841710300001"
	secretID = "SECRET-SESSION"
)

// ---- The fake threads.com ----

type appel struct {
	nom  string
	vars map[string]any
}

type faux struct {
	mu       sync.Mutex
	srv      *httptest.Server
	appels   []appel
	reponses map[string][]string // request name → answers (the last one stays)
	deconn   bool
	redir    string
	pages    int
	inits    []map[string]any
	agents   []string
	ops      chan *mdCoreSync.Operation
}

func (f *faux) page() string {
	viewer := `{"id":"1","fbid":"555","username":"moi.test","profile_picture_url":"","interop_messaging_user_fbid":"` + moiT + `"}`
	if f.deconn {
		viewer = "null"
	}
	return `<html><script>{"define":[["LSD",[],{"token":"LSDJETON"},323],["SiteData",[],{"client_revision":105,"__spin_t":1797342540},1],` +
		`["DTSGInitData",[],{"token":"DTSG` + fmt.Sprint(f.pages) + `","async_get_token":""},2],["CurrentUserInitialData",[],{"NON_FACEBOOK_USER_ID":"555"},3],` +
		`["MqttWebDeviceID",[],{"clientID":"appareil-1"},4],["DGWWebConfig",[],{"appId":"238260118697367","fbId":"555"},5],` +
		`["BarcelonaSharedData",[],{"device_id":"X","viewer":` + viewer + `},6]]}</script></html>`
}

func (f *faux) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.agents = append(f.agents, r.UserAgent())
	f.mu.Unlock()
	switch r.URL.Path {
	case "/":
		f.mu.Lock()
		defer f.mu.Unlock()
		f.pages++
		if f.redir != "" {
			http.Redirect(w, r, f.redir, http.StatusFound)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "rur", Value: "NEUF"})
		fmt.Fprint(w, f.page())
	case "/api/graphql":
		_ = r.ParseForm()
		var v map[string]any
		_ = json.Unmarshal([]byte(r.Form.Get("variables")), &v)
		nom := r.Form.Get("fb_api_req_friendly_name")
		f.mu.Lock()
		defer f.mu.Unlock()
		v["_dtsg"], v["_doc"], v["_av"], v["_jazoest"] = r.Form.Get("fb_dtsg"), r.Form.Get("doc_id"), r.Form.Get("av"), r.Form.Get("jazoest")
		v["_csrf"], v["_cookie"] = r.Header.Get("X-CSRFToken"), r.Header.Get("Cookie")
		f.appels = append(f.appels, appel{nom, v})
		l := f.reponses[nom]
		if len(l) == 0 {
			http.Error(w, "?", http.StatusNotFound)
			return
		}
		if len(l) > 1 {
			f.reponses[nom] = l[1:]
		}
		fmt.Fprint(w, l[0])
	case "/ws/lightspeed":
		f.socket(w, r)
	default:
		http.NotFound(w, r)
	}
}

// socket: the gateway: accepts the stream, acknowledges the subscription,
// then sends what the test puts in f.ops.
func (f *faux) socket(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ctx := r.Context()
	_, b, err := ws.Read(ctx)
	if err != nil {
		return
	}
	var id dgw.StreamID
	for len(b) > 0 {
		fr := dgw.CheckFrameType(b)
		if x, ok := fr.(*dgw.EstablishStreamFrame); ok && bytes.Equal(b[3:6], []byte{0, 0, 0}) {
			// The client opens its stream without parameters, which dgw's own
			// reader (made for answers) doesn't accept.
			x.StreamID, b = dgw.StreamID(uint16(b[1])|uint16(b[2])<<8), b[6:]
		} else if b, err = fr.Unmarshal(b); err != nil {
			return
		}
		switch x := fr.(type) {
		case *dgw.EstablishStreamFrame:
			id = x.StreamID
			_ = ws.Write(ctx, websocket.MessageBinary, (&dgw.EstablishStreamFrame{StreamID: id, RawParameters: json.RawMessage(`{"code":200}`)}).MarshalAppend(nil))
		case *dgw.DataFrame:
			var init map[string]any
			_ = json.Unmarshal(x.Payload, &init)
			f.mu.Lock()
			f.inits = append(f.inits, init)
			f.mu.Unlock()
			_ = ws.Write(ctx, websocket.MessageBinary, (&dgw.AckFrame{StreamID: id, AckID: x.AckID}).MarshalAppend(nil))
		}
	}
	go func() { // pings and acks
		for {
			if _, _, err := ws.Read(ctx); err != nil {
				return
			}
		}
	}()
	for op := range f.ops {
		if op == nil {
			return // the gateway drops us
		}
		_ = ws.Write(ctx, websocket.MessageBinary, (&dgw.DataFrame{StreamID: id, Payload: trame(op)}).MarshalAppend(nil))
	}
}

func trame(ops ...*mdCoreSync.Operation) []byte {
	b, _ := proto.Marshal(&mdCoreSync.LSResponse{Operations: ops})
	j, _ := json.Marshal(map[string]any{"request_id": 4, "payload": b})
	return j
}

func abonnement() *mdCoreSync.Operation {
	return &mdCoreSync.Operation{Operation: &mdCoreSync.Operation_Subscribe{Subscribe: &mdCoreSync.OnIrisSubscribe{}}}
}

func opDelta(l ...string) *mdCoreSync.Operation {
	return &mdCoreSync.Operation{Operation: &mdCoreSync.Operation_Delta{Delta: &mdCoreSync.OnMailboxDelta{
		Delta: proto.String(`{"data":{"slide_delta_processor":[` + strings.Join(l, ",") + `]}}`)}}}
}

func (f *faux) liste(nom string) []appel {
	f.mu.Lock()
	defer f.mu.Unlock()
	var l []appel
	for _, a := range f.appels {
		if nom == "" || a.nom == nom {
			l = append(l, a)
		}
	}
	return l
}

func (f *faux) repondre(r requete, l ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reponses[r.nom] = l
}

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

func (s *sortie) brut() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func (s *sortie) evs(sorte string) []map[string]any {
	var l []map[string]any
	for _, ligne := range strings.Split(s.brut(), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(ligne), &m) == nil && (sorte == "" || m["ev"] == sorte) {
			l = append(l, m)
		}
	}
	return l
}

func (s *sortie) etats() []string {
	var l []string
	for _, e := range s.evs("state") {
		l = append(l, e["state"].(string))
	}
	return l
}

func (s *sortie) items(sorte string) []map[string]any {
	var l []map[string]any
	for _, e := range s.evs(sorte) {
		l = append(l, e["item"].(map[string]any))
	}
	return l
}

func (s *sortie) dernier(t *testing.T, sorte string) map[string]any {
	t.Helper()
	l := s.items(sorte)
	if len(l) == 0 {
		t.Fatalf("aucun « %s » : %s", sorte, s.brut())
	}
	return l[len(l)-1]
}

var journal sortie // the bridge's log, to check what it never says

// Set once: goroutines of a finished test may still read them.
func TestMain(m *testing.M) {
	log = zerolog.New(&journal)
	attenteDirect = func(int) time.Duration { return 20 * time.Millisecond }
	os.Exit(m.Run())
}

func essai(t *testing.T) (*Pont, *faux, *sortie) {
	t.Helper()
	d := t.TempDir()
	t.Setenv("JASETTE_DATA", d)
	t.Setenv("JASETTE_MEDIA", filepath.Join(d, "media"))
	t.Setenv("JASETTE_THREADS_LECTURE_SEULE", "")
	s := &sortie{}
	outMu.Lock()
	out = json.NewEncoder(s)
	outMu.Unlock()
	f := &faux{reponses: map[string][]string{}, ops: make(chan *mdCoreSync.Operation, 32)}
	f.srv = httptest.NewServer(f)
	ctx, annule := context.WithCancel(context.Background())
	p := newPont(ctx)
	p.rest.gap, p.cdn.gap = 0, 0
	p.nouveauClient = func(sf *sessionFile) *client {
		c := newClient(sf, &p.rest, &p.cdn)
		c.base, c.ws = f.srv.URL, "ws"+strings.TrimPrefix(f.srv.URL, "http")+"/ws/lightspeed"
		return c
	}
	t.Cleanup(func() {
		p.arreter()
		annule()
		close(f.ops)
		f.srv.CloseClientConnections()
		f.srv.Close()
		time.Sleep(50 * time.Millisecond)
	})
	return p, f, s
}

var biscuits = map[string]string{"sessionid": secretID, "csrftoken": "CSRF", "ds_user_id": dsUser, "mid": "M",
	"jasette_user_agent": "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15"}

func noeud(id, conv, de, nom string, ts int64, contenu string, plus ...string) string {
	extra := ""
	for _, p := range plus {
		extra += "," + p
	}
	return fmt.Sprintf(`{"__typename":"SlideMessage","id":"SlideMessage:%s","content_type":"TEXT","as_micg_interface":{"__typename":"THMessagingMessage","message_id":"%s","thread_fbid":"%s","sender_fbid":"%s","sender":{"id":"%s","name":"%s","username":"%s"},"timestamp_ms":"%d","content":%s%s}}`,
		id, id, conv, de, de, nom, strings.ToLower(nom), ts, contenu, extra)
}

func texteC(s string) string {
	b, _ := json.Marshal(s)
	return `{"__typename":"THMessageTextContent","text_body":` + string(b) + `}`
}

func filT(id, typename, micg string, msgs ...string) string {
	var l []string
	for _, m := range msgs {
		l = append(l, `{"node":`+m+`}`)
	}
	return fmt.Sprintf(`{"id":"SlideThread:%s","members":{"count":2,"nodes":[
		{"id":"SlideUser:%s","as_micg_interface":{"id":"%s","name":"Moi","username":"moi.test","igid":"%s"}},
		{"id":"SlideUser:%s","as_micg_interface":{"id":"%s","name":"Bob Roy","username":"bob","igid":"77"}}]},
		"as_micg_interface":{"__typename":"%s","folder":"INBOX","timestamp_ms":"1000"%s},
		"messages":{"edges":[%s],"page_info":{"has_next_page":true,"end_cursor":"CUR1"}}}`, id, moiT, moiT, dsUser, bob, bob, typename, micg, strings.Join(l, ","))
}

func boiteT(fils ...string) string {
	var l []string
	for _, f := range fils {
		l = append(l, `{"node":`+f+`}`)
	}
	return `for (;;);{"data":{"get_slide_mailbox_for_iris_subscription":{"iris_inactive_subscription_uq_seq_id":"41","snapshot_timestamp_ms":` +
		fmt.Sprint(time.Now().UnixMilli()) + `,"threads_by_folder":{"edges":[` + strings.Join(l, ",") + `]}}}}`
}

func attendre(t *testing.T, quoi string, cond func() bool) {
	t.Helper()
	for range 400 {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("délai dépassé : %s\n%s", quoi, journal.brut())
}

// branche: a connected bridge with one conversation (Bob).
func branche(t *testing.T) (*Pont, *faux, *sortie) {
	p, f, s := essai(t)
	f.repondre(reqBoite, boiteT(filT(filBob, "THViewer1To1Thread", `,"read_receipts":[{"participant_fbid":"`+moiT+`","watermark_timestamp_ms":"500"}]`,
		noeud("m1", filBob, bob, "Bob", 1000, texteC("Salut")))))
	f.ops <- abonnement()
	p.login(biscuits)
	attendre(t, "abonnement", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.inits) == 1 && len(f.ops) == 0 })
	attendre(t, "ready", func() bool { return slices.Contains(s.etats(), "ready") })
	return p, f, s
}

// ---- Login and session ----

func TestConnexionListeEtDirect(t *testing.T) {
	p, f, s := branche(t)
	if got := s.etats(); !slices.Equal(got, []string{"pairing", "ready"}) {
		t.Fatalf("états : %v", got)
	}
	if len(s.evs("paired")) != 1 || s.evs("account")[0]["name"] != "moi.test" || s.evs("account")[0]["id"] != moiT {
		t.Fatalf("compte : %s", s.brut())
	}
	l := s.evs("conversations")
	c := l[len(l)-1]["items"].([]any)[0].(map[string]any)
	if c["id"] != filBob || c["name"] != "Bob Roy" || c["preview"] != "Salut" || c["unread"] != true || c["group"] != false {
		t.Fatalf("conversation : %v", c)
	}
	a := f.liste(reqBoite.nom)[0].vars
	if a["device_id_for_iris_subscription"] != "appareil-1" || a["_doc"] != reqBoite.doc || a["_av"] != "555" || a["_csrf"] != "CSRF" || a["_jazoest"] != jazoest(a["_dtsg"].(string)) {
		t.Fatalf("requête : %v", a)
	}
	if !strings.Contains(a["_cookie"].(string), "rur=NEUF") || strings.Contains(a["_cookie"].(string), "jasette") {
		t.Fatalf("cookies : %v", a["_cookie"])
	}
	// The subscription starts from the inbox's number.
	var pl, sp map[string]any
	_ = json.Unmarshal([]byte(f.inits[0]["payload"].(string)), &pl)
	_ = json.Unmarshal([]byte(pl["sync_params"].(string)), &sp)
	if pl["last_applied_cursor"] != `{"seq_id":41}` || pl["database"] != 231.0 || sp["prevalidated_graphql_doc_id"] != reqDeltas.doc || f.inits[0]["device_id"] != "appareil-1" {
		t.Fatalf("abonnement : %v %v", f.inits[0], sp)
	}
	// One User-Agent everywhere, the window's (the socket included).
	for _, ua := range f.agents {
		if ua != biscuits["jasette_user_agent"] {
			t.Fatalf("agent : %q", ua)
		}
	}
	st, err := os.Stat(sessionPath())
	if err != nil || st.Mode().Perm() != 0o600 || !strings.HasSuffix(filepath.Dir(sessionPath()), "/threads") {
		t.Fatalf("session.json : %v %v", st, err)
	}
	p.sauver()
	b, _ := os.ReadFile(convsPath())
	if !strings.Contains(string(b), filBob) {
		t.Fatalf("convs.json : %s", b)
	}
}

func TestLoginRefuse(t *testing.T) {
	p, f, s := essai(t)
	p.login(map[string]string{"csrftoken": "x"})
	if f.pages != 0 || s.evs("error")[0]["where"] != "login" {
		t.Fatalf("aucune requête attendue : %d %s", f.pages, s.brut())
	}
	f.deconn = true
	p.login(biscuits)
	if e := s.evs("error"); len(e) != 2 || !strings.Contains(e[1]["text"].(string), "refuse ces cookies") || s.etats()[len(s.etats())-1] != "unpaired" {
		t.Fatalf("refus : %s", s.brut())
	}
	f.redir = "/challenge/?next=x"
	p.login(biscuits)
	if e := s.evs("error"); len(e) != 3 || !strings.Contains(e[2]["text"].(string), "vérification") {
		t.Fatalf("vérification : %s", s.brut())
	}
	if _, err := os.Stat(sessionPath()); err == nil {
		t.Fatal("aucune session ne doit être gardée")
	}
}

func TestSessionExpiree(t *testing.T) {
	p, f, s := branche(t)
	f.mu.Lock()
	f.deconn = true
	f.mu.Unlock()
	f.repondre(reqMessages, `{"error":1357001,"errorSummary":"Please log in"}`)
	p.messages(Cmd{Conv: filBob})
	attendre(t, "unpaired", func() bool { e := s.etats(); return e[len(e)-1] == "unpaired" })
	if e := s.evs("error"); len(e) != 1 || e[0]["where"] != "login" || !strings.Contains(e[0]["text"].(string), "fermé la session") {
		t.Fatalf("erreur : %v", e)
	}
	// What was in memory is still shown.
	if m := s.evs("messages"); len(m) != 1 || len(m[0]["items"].([]any)) != 1 {
		t.Fatalf("messages : %v", m)
	}
}

func TestJetonsPerimes(t *testing.T) {
	p, f, s := branche(t)
	f.repondre(reqEnvoi, `{"error":1357054}`, `{"data":{"send_slide_text_message":{"message_id":"m2","timestamp_ms":"2000"}}}`)
	p.send(Cmd{Conv: filBob, Text: "Allo", TmpID: "t1"})
	l := f.liste(reqEnvoi.nom)
	if len(l) != 2 || l[0].vars["_dtsg"] == l[1].vars["_dtsg"] || l[0].vars["offline_threading_id"] != l[1].vars["offline_threading_id"] {
		t.Fatalf("reprise avec de nouveaux jetons et le même numéro : %v", l)
	}
	if s.evs("sent")[0]["ok"] != true {
		t.Fatalf("envoi : %s", s.brut())
	}
}

func TestLimiteRepos(t *testing.T) {
	p, f, _ := branche(t)
	f.repondre(reqMessages, `{"errors":[{"message":"Rate limit exceeded","code":1675004}],"data":{"get_slide_thread":null}}`)
	p.messages(Cmd{Conv: filBob})
	p.messages(Cmd{Conv: filBob})
	if n := len(f.liste(reqMessages.nom)); n != 1 {
		t.Fatalf("après une limite, on se repose : %d requêtes", n)
	}
}

func TestOublierSansDeconnecter(t *testing.T) {
	p, f, s := branche(t)
	ig := filepath.Join(dataDir(), "instagram", "session.json")
	_ = os.MkdirAll(filepath.Dir(ig), 0o700)
	_ = os.WriteFile(ig, []byte("ig"), 0o600)
	avant := len(f.liste(""))
	p.unpair()
	if _, err := os.Stat(sessionPath()); err == nil {
		t.Fatal("session.json reste")
	}
	if b, _ := os.ReadFile(ig); string(b) != "ig" {
		t.Fatal("la session Instagram ne doit pas bouger")
	}
	if len(f.liste("")) != avant || s.etats()[len(s.etats())-1] != "unpaired" {
		t.Fatal("aucune requête de déconnexion attendue")
	}
}

// ---- The live feed ----

func TestDirect(t *testing.T) {
	p, f, s := branche(t)
	f.ops <- opDelta(`{"__typename":"SlideUQPPNewMessage","uq_seq_id":"42","thread_fbid":"` + filBob + `","message":` + noeud("m2", filBob, bob, "Bob", 2000, texteC("Ça va ?")) + `}`)
	attendre(t, "message", func() bool { return len(s.evs("message")) == 1 })
	if m := s.dernier(t, "message"); m["text"] != "Ça va ?" || m["sender"] != "Bob" || m["from_me"] != false || m["kind"] != "threads" {
		t.Fatalf("message : %v", m)
	}
	f.ops <- opDelta(
		`{"__typename":"SlideUQPPCreateReaction","uq_seq_id":43,"thread_fbid":"`+filBob+`","message_id":"m2","reaction":{"reaction":"❤","sender_fbid":"`+bob+`"}}`,
		`{"__typename":"SlideUQPPEditMessage","uq_seq_id":44,"thread_fbid":"`+filBob+`","message_id":"m2","slide_edit_history_entry":{"body":"Ça va bien ?","timestamp_ms":"2100"}}`)
	attendre(t, "modification", func() bool { return len(s.evs("message")) == 3 })
	m := s.dernier(t, "message")
	r := m["reactions"].([]any)[0].(map[string]any)
	if m["text"] != "Ça va bien ?" || m["edited"] != true || r["emoji"] != "❤️" || r["sender"] != "Bob Roy" {
		t.Fatalf("modifié : %v", m)
	}
	if c := s.dernier(t, "conversation"); c["preview"] != "Ça va bien ?" || c["unread"] != true {
		t.Fatalf("liste : %v", c)
	}
	// An older change is ignored; a removal is not.
	f.ops <- opDelta(`{"__typename":"SlideUQPPDeleteReaction","uq_seq_id":10,"thread_fbid":"`+filBob+`","message_id":"m2","reaction":{"reaction":"❤","sender_fbid":"`+bob+`"}}`,
		`{"__typename":"SlideUQPPDeleteMessage","uq_seq_id":45,"thread_fbid":"`+filBob+`","message_id":"m2"}`)
	attendre(t, "retrait", func() bool { return len(s.evs("message")) == 4 })
	if m := s.dernier(t, "message"); m["system"] != "deleted" || m["text"] != "🚫 Message retiré" {
		t.Fatalf("retiré : %v", m)
	}
	// Dropped: it comes back from the last change, without reading the inbox.
	f.ops <- nil
	f.ops <- abonnement()
	attendre(t, "reprise", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.inits) == 2 })
	if !strings.Contains(f.inits[1]["payload"].(string), `seq_id\":45`) || len(f.liste(reqBoite.nom)) != 1 {
		t.Fatalf("reprise : %v", f.inits[1])
	}
	if slices.Contains(s.etats(), "reconnecting") {
		t.Fatal("une seule coupure ne s'annonce pas")
	}
	// Threads asks to read the inbox again.
	f.ops <- &mdCoreSync.Operation{Operation: &mdCoreSync.Operation_Resnapshot{Resnapshot: &mdCoreSync.OnResnapshot{}}}
	attendre(t, "relecture", func() bool { return len(f.liste(reqBoite.nom)) == 2 })
	if p.lectureSeule || len(f.liste(reqLu.nom)) != 0 {
		t.Fatal("recevoir ne marque jamais lu")
	}
}

func TestDirectConversationInconnue(t *testing.T) {
	p, f, s := branche(t)
	const g = "340282366841710300009"
	f.repondre(reqFil, `{"data":{"get_slide_thread":`+filT(g, "THViewerGroupThread", `,"thread_name":"Les amis","is_unread":true`, noeud("g1", g, zoe, "Zoé", 5000, texteC("Coucou")))+`}}`)
	p.changement(deltaDe(t, `{"__typename":"SlideUQPPNewMessage","uq_seq_id":50,"message":`+noeud("g1", g, zoe, "Zoé", 5000, texteC("Coucou"))+`}`))
	if c := s.dernier(t, "conversation"); c["name"] != "Zoé" {
		t.Fatalf("en attendant, l'auteur : %v", c)
	}
	attendre(t, "nom du groupe", func() bool { return s.dernier(t, "conversation")["name"] == "Les amis" })
	if c := s.dernier(t, "conversation"); c["group"] != true || c["unread"] != true {
		t.Fatalf("groupe : %v", c)
	}
	p.changement(deltaDe(t, `{"__typename":"SlideUQPPDeleteThread","uq_seq_id":51,"thread_fbid":"`+g+`"}`))
	if d := s.evs("deleted"); len(d) != 1 || d[0]["conv"] != g {
		t.Fatalf("supprimée : %v", d)
	}
}

func deltaDe(t *testing.T, s string) *thDelta {
	t.Helper()
	// The socket may also send a list of answers.
	l, err := lireDeltas(`[{"data":{"slide_delta_processor":[` + s + `]}}]`)
	if err != nil || len(l) != 1 {
		t.Fatalf("delta : %v %v", l, err)
	}
	return l[0]
}

func TestLectures(t *testing.T) {
	p, f, s := branche(t)
	f.repondre(reqEnvoi, `{"data":{"send_slide_text_message":{"message_id":"m2","timestamp_ms":"2000"}}}`)
	p.send(Cmd{Conv: filBob, Text: "Vu ?", TmpID: "t"})
	p.changement(deltaDe(t, `{"__typename":"SlideUQPPReadReceipt","uq_seq_id":60,"thread_fbid":"`+filBob+`","read_receipt":{"participant_fbid":"`+bob+`","watermark_timestamp_ms":"2500"}}`))
	if m := s.dernier(t, "message"); m["id"] != "m2" || m["status"] != "OUTGOING_READ" {
		t.Fatalf("lu : %v", m)
	}
	p.changement(deltaDe(t, `{"__typename":"SlideUQPPMarkUnread","uq_seq_id":61,"thread_fbid":"`+filBob+`"}`))
	if s.dernier(t, "conversation")["unread"] != true {
		t.Fatal("non lue ailleurs")
	}
	p.changement(deltaDe(t, `{"__typename":"SlideUQPPMarkRead","uq_seq_id":62,"thread_fbid":"`+filBob+`"}`))
	if s.dernier(t, "conversation")["unread"] != false {
		t.Fatal("lue ailleurs")
	}
}

// ---- Commands ----

func TestHistorique(t *testing.T) {
	p, f, s := branche(t)
	f.repondre(reqMessages, `{"data":{"get_slide_thread":`+filT(filBob, "THViewer1To1Thread", "",
		noeud("m1", filBob, bob, "Bob", 1000, texteC("Salut")), noeud("m0", filBob, moiT, "Moi", 900, texteC("Avant")))+`}}`)
	p.messages(Cmd{Conv: filBob, Count: 50})
	e := s.evs("messages")[0]
	it := e["items"].([]any)
	if len(it) != 2 || it[0].(map[string]any)["id"] != "m0" || it[0].(map[string]any)["from_me"] != true || e["more"] != true || e["older"] != false {
		t.Fatalf("page : %v", e)
	}
	f.repondre(reqMessagesAvant, `{"data":{"fetch__SlideThread":{"id":"x","messages":{"edges":[{"node":`+noeud("a", filBob, bob, "Bob", 100, texteC("Vieux"))+`}],"page_info":{"has_next_page":false,"end_cursor":"Z"}}}}}`)
	p.messages(Cmd{Conv: filBob, Before: "m0"})
	v := f.liste(reqMessagesAvant.nom)[0].vars
	if v["id"] != "SlideThread:"+filBob || v["after"] != "CUR1" || v["first"] != 20.0 {
		t.Fatalf("pagination : %v", v)
	}
	e = s.evs("messages")[1]
	if e["older"] != true || e["more"] != false || e["items"].([]any)[0].(map[string]any)["text"] != "Vieux" {
		t.Fatalf("page ancienne : %v", e)
	}
	if len(f.liste(reqLu.nom)) != 0 {
		t.Fatal("lire l'historique ne marque jamais lu")
	}
}

func TestEnvoiReponseEtEcho(t *testing.T) {
	p, f, s := branche(t)
	f.repondre(reqEnvoi, `{"data":{"send_slide_text_message":`+strings.Replace(noeud("m2", filBob, moiT, "Moi", 2000, texteC("Oui")), `{"__typename"`, `{"message_id":"m2","timestamp_ms":"2000","__typename"`, 1)+`}}`)
	p.send(Cmd{Conv: filBob, Text: "Oui", TmpID: "t1", ReplyTo: "m1"})
	v := f.liste(reqEnvoi.nom)[0].vars
	if v["thread_fbid"] != filBob || v["replied_to_message_id"] != "m1" || v["text_body"].(map[string]any)["sensitive_string_value"] != "Oui" || v["offline_threading_id"] == "" {
		t.Fatalf("envoi : %v", v)
	}
	m := s.dernier(t, "message")
	if m["tmp_id"] != "t1" || m["text"] != "↪ Bob : Salut\nOui" || m["reply_to"] != "m1" || m["from_me"] != true {
		t.Fatalf("message : %v", m)
	}
	// The echo doesn't make a second one.
	p.changement(deltaDe(t, `{"__typename":"SlideUQPPNewMessage","uq_seq_id":70,"thread_fbid":"`+filBob+`","message":`+noeud("m2", filBob, moiT, "Moi", 2000, texteC("Oui"), `"offline_threading_id":"`+v["offline_threading_id"].(string)+`"`)+`}`))
	if m := s.dernier(t, "message"); m["tmp_id"] != "t1" || len(p.msgs[filBob]) != 2 {
		t.Fatalf("écho : %v (%d messages)", m, len(p.msgs[filBob]))
	}
}

func TestEnvoiRefuseJamaisRepete(t *testing.T) {
	p, f, s := branche(t)
	f.repondre(reqEnvoi, `{"errors":[{"message":"Cannot message this user","code":1}],"data":{"send_slide_text_message":null}}`)
	p.send(Cmd{Conv: filBob, Text: "Allo", TmpID: "t1"})
	p.send(Cmd{Conv: filBob, Text: strings.Repeat("é", 1001), TmpID: "t2"})
	p.send(Cmd{Conv: "inconnue", Text: "x", TmpID: "t3"})
	p.sendMedia(Cmd{Conv: filBob, Path: "/x.jpg", TmpID: "t4"})
	if n := len(f.liste(reqEnvoi.nom)); n != 1 {
		t.Fatalf("une seule requête attendue : %d", n)
	}
	if l := s.evs("sent"); len(l) != 4 || slices.ContainsFunc(l, func(e map[string]any) bool { return e["ok"] != false }) || len(s.evs("error")) != 4 {
		t.Fatalf("échecs : %s", s.brut())
	}
}

func TestReactionModificationRetraitLu(t *testing.T) {
	p, f, s := branche(t)
	ok := `{"data":{"x":{"id":"1"}}}`
	for _, r := range []requete{reqReaction, reqSansReaction, reqLu, reqRetirer, reqModifier} {
		f.repondre(r, ok)
	}
	f.repondre(reqEnvoi, `{"data":{"send_slide_text_message":{"message_id":"m2","timestamp_ms":"2000"}}}`)
	p.react(Cmd{Conv: filBob, ID: "m1", Emoji: "👍"})
	p.react(Cmd{Conv: filBob, ID: "m1", Emoji: "❤"})
	if a := f.liste(reqSansReaction.nom); len(a) != 1 || a[0].vars["reaction"] != "👍" {
		t.Fatalf("l'ancienne s'en va : %v", a)
	}
	if r := s.dernier(t, "message")["reactions"].([]any); len(r) != 1 || r[0].(map[string]any)["emoji"] != "❤️" {
		t.Fatalf("réactions : %v", r)
	}
	p.react(Cmd{Conv: filBob, ID: "m1"})
	if r := s.dernier(t, "message")["reactions"]; r != nil {
		t.Fatalf("retirée : %v", r)
	}
	p.markRead(Cmd{Conv: filBob})
	p.markRead(Cmd{Conv: filBob})
	if a := f.liste(reqLu.nom); len(a) != 1 || a[0].vars["timestamp_ms"] != "1000" {
		t.Fatalf("lu une seule fois : %v", a)
	}
	// Only my own messages are edited or removed.
	p.edit(Cmd{Conv: filBob, ID: "m1", Text: "x"})
	p.retirerMien(Cmd{Conv: filBob, ID: "m1"})
	if len(f.liste(reqModifier.nom))+len(f.liste(reqRetirer.nom)) != 0 || len(s.evs("error")) != 2 {
		t.Fatal("message d'un autre")
	}
	p.send(Cmd{Conv: filBob, Text: "Faute", TmpID: "t"})
	p.edit(Cmd{Conv: filBob, ID: "m2", Text: "Corrigé"})
	if m := s.dernier(t, "message"); m["text"] != "Corrigé" || m["edited"] != true {
		t.Fatalf("modifié : %v", m)
	}
	p.retirerMien(Cmd{Conv: filBob, ID: "m2"})
	if m := s.dernier(t, "message"); m["system"] != "deleted" {
		t.Fatalf("retiré : %v", m)
	}
}

func TestLectureSeule(t *testing.T) {
	p, f, s := branche(t)
	p.lectureSeule = true
	avant := len(f.liste(""))
	p.send(Cmd{Conv: filBob, Text: "x"})
	p.react(Cmd{Conv: filBob, ID: "m1", Emoji: "👍"})
	p.edit(Cmd{Conv: filBob, ID: "m1", Text: "x"})
	p.retirerMien(Cmd{Conv: filBob, ID: "m1"})
	p.markRead(Cmd{Conv: filBob})
	if len(f.liste("")) != avant || len(s.evs("error")) != 4 {
		t.Fatalf("lecture seule : %s", s.brut())
	}
}

// ---- Contents ----

func convertirT(t *testing.T, contenu string, plus ...string) Message {
	t.Helper()
	var n thNoeudMsg
	if err := json.Unmarshal([]byte(noeud("m", filBob, bob, "Bob", 1, contenu, plus...)), &n); err != nil {
		t.Fatal(err)
	}
	return convertir(&n, filBob, moiSet{moiT: true}, func(string) string { return "" })
}

func TestContenus(t *testing.T) {
	cle := func(a Attachment) (k mediaKey) { _ = json.Unmarshal(a.Key, &k); return }
	m := convertirT(t, `{"__typename":"THMessageImagesContent","images":[{"attachment_cdn_url":"https://a.cdninstagram.com/g","preview_cdn_url":"https://a.cdninstagram.com/p","width":1200,"height":"800"}]}`)
	if len(m.Attachments) != 1 || m.Attachments[0].W != 1200 || m.Attachments[0].H != 800 || cle(m.Attachments[0]).Vign != "https://a.cdninstagram.com/p" || apercu(m) != "📷 Photo" {
		t.Fatalf("image : %+v", m)
	}
	m = convertirT(t, `{"ordered_images_videos":[{"__typename":"MessageImageAttachment","attachment_cdn_url":"https://a/i"},{"__typename":"MessageVideoAttachment","attachment_cdn_fallback_url":"https://a/v"}]}`)
	if len(m.Attachments) != 2 || m.Attachments[1].Mime != "video/mp4" || cle(m.Attachments[1]).URL != "https://a/v" || m.Attachments[1].MediaID != "m#1" {
		t.Fatalf("mélange : %+v", m.Attachments)
	}
	m = convertirT(t, `{"animated_media":[{"attachment_webp_url":"https://a/w","attachment_mp4_url":"https://a/m"}]}`)
	if len(m.Attachments) != 1 || m.Attachments[0].Mime != "image/webp" {
		t.Fatalf("GIF : %+v", m.Attachments)
	}
	m = convertirT(t, `{"threads_post_share_text_body":"regarde","threads_post_json":"{\"code\":\"ABC\",\"user\":{\"username\":\"zoe\"},\"caption\":{\"text\":\"Un chat\"}}","xma":{"header_title_text":"zoe"}}`)
	if m.Text != "regarde\nzoe : Un chat\nhttps://www.threads.com/@zoe/post/ABC" {
		t.Fatalf("publication : %q", m.Text)
	}
	if m = convertirT(t, `{"text_fragments":[{"plaintext":"Bob a nommé "},{"plaintext":"le groupe"}]}`); m.Kind != "admin" || m.Text != "Bob a nommé le groupe" {
		t.Fatalf("service : %+v", m)
	}
	if m = convertirT(t, `{"placeholder":{"title":"Contenu indisponible"}}`); m.Text != "Contenu indisponible" {
		t.Fatalf("absent : %+v", m)
	}
	m = convertirT(t, texteC("oui"), `"replied_to_message":{"message_id":"m0","sender_fbid":"`+moiT+`","content":{"images":[{"attachment_cdn_url":"https://a/i"}]}}`,
		`"reactions":[{"reaction":"😂","sender_fbid":"`+moiT+`"},{"reaction":"😂","sender_fbid":"`+bob+`"}]`)
	if m.Text != "↪ Vous : 📷 Photo\noui" || m.ReplyTo != "m0" || apercu(m) != "oui" || len(m.Reactions) != 2 || !m.Reactions[0].FromMe {
		t.Fatalf("réponse : %+v", m)
	}
	b, _ := json.Marshal(convertirT(t, `{"images":[{"attachment_cdn_url":"https://a/i"}]}`))
	if strings.Contains(string(b), `"key":null`) {
		t.Fatalf("clé nulle : %s", b)
	}
}

func TestHotes(t *testing.T) {
	for u, ok := range map[string]bool{
		"https://scontent-yyz1-1.cdninstagram.com/v/x": true, "https://scontent.xx.fbcdn.net/x": true,
		"http://scontent.cdninstagram.com/x": false, "https://cdninstagram.com.evil.test/x": false, "https://127.0.0.1/x": false,
	} {
		if hoteSur(u) != ok {
			t.Errorf("%s : %v", u, !ok)
		}
	}
}

func TestCompteMoiParInstagram(t *testing.T) {
	// The page may give another id than the one conversations use: the
	// Instagram id (ds_user_id) tells it is me.
	p, _, _ := essai(t)
	p.prendre(&sessionFile{Moi: "autre", Cookies: map[string]string{"ds_user_id": dsUser}})
	var f thFil
	if err := json.Unmarshal([]byte(filT(filBob, "THViewer1To1Thread", "", noeud("m1", filBob, moiT, "Moi", 1000, texteC("Moi-même")))), &f); err != nil {
		t.Fatal(err)
	}
	c := p.appliquerFil(&f)
	if len(c.Membres) != 1 || !c.LastFromMe || !slices.Contains(p.sf.MoiAussi, moiT) {
		t.Fatalf("moi : %+v %v", c, p.sf.MoiAussi)
	}
}

// Neither cookies, tokens nor message text in the log. Runs last (file order).
func TestZJournalMuet(t *testing.T) {
	j := journal.brut()
	if j == "" {
		t.Skip("rien dans le journal (test lancé seul)")
	}
	for _, s := range []string{secretID, "CSRF", "DTSG", "LSDJETON", "Salut", "Ça va", "Allo", "cdninstagram"} {
		if strings.Contains(j, s) {
			t.Errorf("le journal contient %q", s)
		}
	}
	if got := erreurCourte(errors.New(`dial: Get "wss://gateway.threads.com/ws?x-dgw-uuid=555": refusé`)); strings.Contains(got, "555") {
		t.Errorf("adresse dans l'erreur : %q", got)
	}
}

func TestReplyToStoryCardKeepsText(t *testing.T) {
	for _, sender := range []ident{moiT, bob} {
		n := &thNoeudMsg{Micg: &thMessage{
			ID: "m", De: sender, Contenu: &thContenu{Corps: "Wow 🍁"},
			Repond: &thMessage{ID: "s", De: bob, Contenu: &thContenu{Carte: &thCarte{Cible: "https://www.instagram.com/stories/ana/123/"}}},
		}}
		got := convertir(n, filBob, moiSet{moiT: true}, func(string) string { return "Ana" })
		if got.corps != "Wow 🍁" || !strings.HasSuffix(got.Text, "\nWow 🍁") || got.FromMe != (sender == moiT) {
			t.Fatal(got.Text)
		}
	}
}
