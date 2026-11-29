package main

// Tests with a FAKE helper: this test binary re-executes itself as a tiny
// JSON-lines helper (TestMain, FAKE_SNAPCHAT_HELPER=<scenario>). Nothing
// reaches Snapchat; no Node needed.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---- The fake helper (runs in a child process) ----

func TestMain(m *testing.M) {
	if sc := os.Getenv("FAKE_SNAPCHAT_HELPER"); sc != "" {
		fakeHelper(sc)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeHelper(scenario string) {
	w := bufio.NewWriter(os.Stdout)
	var wmu sync.Mutex
	send := func(v any) {
		b, _ := json.Marshal(v)
		wmu.Lock()
		_, _ = w.Write(append(b, '\n'))
		_ = w.Flush()
		wmu.Unlock()
	}
	logf, _ := os.OpenFile(os.Getenv("FAKE_LOG"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	stopped := false
	send(map[string]any{"ev": "hello", "version": 1, "fake": true})
	msg := func(conv string, id int, t int64, text string, fromMe bool) {
		send(map[string]any{"ev": "message", "item": map[string]any{
			"conv": conv, "id": strconv.Itoa(id), "sender": "u-" + conv, "sender_name": "Ami " + conv,
			"from_me": fromMe, "time": t, "text": text, "kind": "text",
		}})
	}
	old := time.Now().Add(-48 * time.Hour).UnixMilli()
	accepte := false     // "amis": the friend request was accepted
	sansDemande := false // the next friends reads lack the request (partial state)
	nouvelleVue := false // "nouvelle": c9 is in the list once its first message came
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var req map[string]any
		if json.Unmarshal(sc.Bytes(), &req) != nil {
			continue
		}
		id := req["id"]
		cmd, _ := req["cmd"].(string)
		if logf != nil {
			fmt.Fprintf(logf, "%d %s\n", time.Now().UnixNano(), cmd)
		}
		ok := func(res any) { send(map[string]any{"id": id, "ok": true, "result": res}) }
		fail := func(code, m string) {
			send(map[string]any{"id": id, "ok": false, "error": map[string]any{"code": code, "message": m}})
		}
		if stopped && cmd != "hello" && cmd != "shutdown" && cmd != "stop" {
			fail("locked", "stopped")
			continue
		}
		switch cmd {
		case "hello", "stop", "read", "typing", "send_image":
			if cmd == "stop" {
				stopped = true
			}
			ok(map[string]any{})
		case "shutdown":
			ok(map[string]any{})
			return
		case "login", "start":
			switch scenario {
			case "auth_login":
				fail("auth", "SSO refused (401)")
				continue
			case "locked_login":
				fail("locked", "Access temporarily disabled")
				continue
			case "bundle":
				fail("bundle_missing", "bundle missing")
				continue
			case "internal_login":
				fail("internal", "Cannot read properties of null (reading 'setAttribute')")
				continue
			case "hang_login":
				continue // never answers: the bridge's deadline
			}
			ok(map[string]any{"ok": true})
			go func() {
				time.Sleep(20 * time.Millisecond)
				switch scenario {
				case "dup", "ok", "locked_send":
					msg("c1", 1, old, "salut", false)
					msg("c1", 2, old+1000, "allô", true)
					msg("c1", 1, old, "salut", false) // duplicate
					msg("c2", 7, old+2000, "groupe", false)
				case "many":
					for c := 0; c < 25; c++ {
						for i := 0; i < 40; i++ {
							msg(fmt.Sprintf("conv%02d", c), c*1000+i, old+int64(c*100+i), "hist", false)
						}
					}
				case "media":
					send(map[string]any{"ev": "message", "item": map[string]any{
						"conv": "c1", "id": "h0123456789abcdef01234567", "sender": "u-c1", "from_me": false,
						"time": time.Now().UnixMilli(), "text": "", "kind": "media",
						"media": []map[string]any{{"kind": "image", "mime": "image/jpeg", "ref": `{"v":1,"c":"c1","photo":1}`}},
					}})
					send(map[string]any{"ev": "message", "item": map[string]any{
						"conv": "c1", "id": "h0123456789abcdef0123456x", "sender": "u-c1", "from_me": false,
						"time": time.Now().UnixMilli(), "text": "", "kind": "snap",
					}})
				case "locked_event":
					send(map[string]any{"ev": "error", "code": "locked", "message": "account locked"})
				}
			}()
		case "download":
			dir, _ := req["dir"].(string)
			name, _ := req["name"].(string)
			ref, _ := req["ref"].(string)
			if !strings.Contains(ref, "photo") {
				fail("internal", "déchiffrement impossible / cannot decrypt")
				continue
			}
			_ = os.MkdirAll(dir, 0o700)
			path := filepath.Join(dir, name+".jpg")
			_ = os.WriteFile(path, []byte{0xff, 0xd8, 0xff}, 0o600)
			ok(map[string]any{"path": path, "mime": "image/jpeg"})
		case "conversations":
			items := []map[string]any{
				{"id": "c1", "group": false, "name": "Amie", "members": []map[string]any{{"id": "u-c1", "name": "Amie"}}},
				{"id": "c2", "group": true, "name": "Bande", "members": []map[string]any{{"id": "a", "name": "A"}, {"id": "b", "name": "B"}}},
			}
			if scenario == "nouvelle" && nouvelleVue {
				items = append([]map[string]any{{"id": "c9", "group": false, "name": "Jonathan Guernon", "members": []map[string]any{{"id": "u9", "name": "Jonathan Guernon"}}}}, items...)
			}
			ok(map[string]any{"items": items})
		case "friends":
			if scenario != "amis" && scenario != "amis_colle" {
				fail("unsupported", cmd)
				continue
			}
			reqs := []map[string]any{}
			// amis_colle: Snap's state still lists the accepted request.
			if (!accepte || scenario == "amis_colle") && !sansDemande {
				reqs = append(reqs, map[string]any{"id": "u-dem", "name": "Inconnue", "username": "inconnue", "time": 1780000500000,
					"avatar_url": "https://images.bitmoji.com/3d/avatar/1-2-v1.webp?ua=2"})
			}
			if refresh, _ := req["refresh"].(bool); refresh {
				fmt.Fprintf(logf, "%d friends_refresh\n", time.Now().UnixNano())
			}
			ok(map[string]any{"friends": []map[string]any{
				{"id": "u-c1", "name": "Amie", "username": "amie"},
				{"id": "u-new", "name": "Zoé Nouvelle", "username": "zoe.n"},
			}, "requests": reqs})
		case "search_users":
			ok(map[string]any{"users": []map[string]any{
				{"id": "u-trouve", "name": "Trouvée", "username": "trouvee"},
				{"id": "u-c1", "name": "Amie", "username": "amie"},
			}})
		case "add_friend":
			ok(map[string]any{})
		case "sans_demande":
			sansDemande = true
			ok(map[string]any{})
		case "accept_friend":
			if u, _ := req["user"].(string); u != "u-dem" {
				fail("bad_request", "user")
				continue
			}
			accepte = true
			ok(map[string]any{})
		case "dm":
			u, _ := req["user"].(string)
			ok(map[string]any{"conv": "dm-" + u, "created": true})
		case "avatar":
			dir, _ := req["dir"].(string)
			name, _ := req["name"].(string)
			_ = os.MkdirAll(dir, 0o700)
			path := filepath.Join(dir, name+".webp")
			_ = os.WriteFile(path, []byte("RIFF0000WEBP"), 0o600)
			ok(map[string]any{"path": path, "mime": "image/webp"})
		case "die":
			os.Exit(1)
		case "live_c9":
			nouvelleVue = true
			for i := 0; i < 3; i++ {
				send(map[string]any{"ev": "message", "item": map[string]any{
					"conv": "c9", "id": strconv.Itoa(900 + i), "from_me": false,
					"time": time.Now().UnixMilli(), "text": "salut", "kind": "text",
				}})
			}
			ok(map[string]any{})
		case "send_text":
			if scenario == "locked_send" {
				fail("locked", "Your access is temporarily disabled")
				continue
			}
			ok(map[string]any{"message_id": "m-" + strconv.FormatInt(time.Now().UnixNano(), 10)})
			conv, _ := req["conv"].(string)
			text, _ := req["text"].(string)
			go func() {
				time.Sleep(10 * time.Millisecond)
				msg(conv, int(time.Now().UnixNano()%1e9), time.Now().UnixMilli(), text, true)
			}()
		default:
			fail("unsupported", cmd)
		}
	}
}

// ---- Harness ----

type recorder struct {
	mu  sync.Mutex
	buf bytes.Buffer
	evs []map[string]any
}

func (r *recorder) Write(b []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buf.Write(b)
	for {
		line, err := r.buf.ReadBytes('\n')
		if err != nil {
			r.buf.Write(line)
			break
		}
		var m map[string]any
		if json.Unmarshal(line, &m) == nil {
			r.evs = append(r.evs, m)
		}
	}
	return len(b), nil
}

func (r *recorder) all() []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]map[string]any(nil), r.evs...)
}

func (r *recorder) find(pred func(map[string]any) bool) map[string]any {
	for _, e := range r.all() {
		if pred(e) {
			return e
		}
	}
	return nil
}

func (r *recorder) wait(t *testing.T, what string, pred func(map[string]any) bool) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if e := r.find(pred); e != nil {
			return e
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("pas reçu : %s ; événements : %v", what, r.all())
	return nil
}

func isState(s string) func(map[string]any) bool {
	return func(e map[string]any) bool { return e["ev"] == "state" && e["state"] == s }
}

type banc struct {
	p       *Pont
	rec     *recorder
	dir     string
	log     string
	lances  int
	lanceMu sync.Mutex
}

var outLock sync.Mutex // the tests share the global output

func nouveauBanc(t *testing.T, scenario string) *banc {
	t.Helper()
	outLock.Lock()
	t.Cleanup(outLock.Unlock)
	rec := &recorder{}
	outMu.Lock()
	out = json.NewEncoder(rec)
	outMu.Unlock()
	gapAPI = 30 * time.Millisecond
	pauseHistorique = 50 * time.Millisecond
	dir := t.TempDir()
	b := &banc{rec: rec, dir: dir, log: filepath.Join(dir, "fake.log")}
	b.p = b.pont(scenario)
	t.Cleanup(func() { b.p.shutdown() })
	return b
}

func (b *banc) pont(scenario string) *Pont {
	p := newPont(context.Background(), b.dir)
	p.bundle = func(ctx context.Context, ua string, cookies []map[string]any) (string, error) {
		return filepath.Join(b.dir, "bundle-faux"), nil
	}
	p.lancer = func(ctx context.Context, store, bundle string) (helperConn, error) {
		b.lanceMu.Lock()
		b.lances++
		b.lanceMu.Unlock()
		// snapcap.json stands for the helper's cookie store.
		_ = os.WriteFile(store, []byte("{}"), 0o600)
		c := exec.Command(os.Args[0], "-test.run=^$")
		c.Env = append(os.Environ(), "FAKE_SNAPCHAT_HELPER="+scenario, "FAKE_LOG="+b.log)
		in, _ := c.StdinPipe()
		o, _ := c.StdoutPipe()
		c.Stderr = os.Stderr
		if err := c.Start(); err != nil {
			return nil, err
		}
		return newLineHelper(o, in, func() error { _ = c.Wait(); return nil }), nil
	}
	return p
}

func (b *banc) nbLances() int {
	b.lanceMu.Lock()
	defer b.lanceMu.Unlock()
	return b.lances
}

// fakeCalls: the commands the fake helper received, with their time.
func (b *banc) fakeCalls() (cmds []string, at []time.Time) {
	data, _ := os.ReadFile(b.log)
	for _, l := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		f := strings.Fields(l)
		if len(f) != 2 {
			continue
		}
		n, _ := strconv.ParseInt(f[0], 10, 64)
		cmds = append(cmds, f[1])
		at = append(at, time.Unix(0, n))
	}
	return
}

func (b *banc) count(cmd string) int {
	cmds, _ := b.fakeCalls()
	n := 0
	for _, c := range cmds {
		if c == cmd {
			n++
		}
	}
	return n
}

const testUA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15"

func goodLogin() Cmd {
	return Cmd{Cmd: "login", AccepteRisque: true, Cookies: map[string]string{
		"__Host-sc-a-auth-session": "secret", "sc-a-nonce": "n", "jasette_user_agent": testUA,
	}}
}

// ---- Tests ----

func TestRisqueNonAccepteRefuse(t *testing.T) {
	b := nouveauBanc(t, "ok")
	cmd := goodLogin()
	cmd.AccepteRisque = false
	b.p.login(cmd)
	b.rec.wait(t, "erreur login", func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == "login" })
	b.rec.wait(t, "unpaired", isState("unpaired"))
	if b.nbLances() != 0 {
		t.Fatal("le module a été lancé sans accepte_risque")
	}
	if _, err := os.Stat(filepath.Join(b.dir, "session.json")); err == nil {
		t.Fatal("session.json écrit sans accepte_risque")
	}
}

func TestSessionSansRisqueNeDemarrePas(t *testing.T) {
	b := nouveauBanc(t, "ok")
	_ = writeJSON(filepath.Join(b.dir, "session.json"), sessionFile{UserAgent: testUA})
	_ = os.WriteFile(filepath.Join(b.dir, "snapcap.json"), []byte("{}"), 0o600)
	b.p.start()
	b.rec.wait(t, "unpaired", isState("unpaired"))
	if b.nbLances() != 0 {
		t.Fatal("démarrage sans risque accepté")
	}
}

func TestCookieEtUserAgentRequis(t *testing.T) {
	b := nouveauBanc(t, "ok")
	cmd := goodLogin()
	delete(cmd.Cookies, "__Host-sc-a-auth-session")
	b.p.login(cmd)
	cmd = goodLogin()
	delete(cmd.Cookies, "jasette_user_agent")
	b.p.login(cmd)
	cmd = goodLogin()
	if n := len(b.rec.all()); n < 2 {
		t.Fatalf("attendu deux refus, eu %v", b.rec.all())
	}
	if b.nbLances() != 0 {
		t.Fatal("module lancé sans cookie ou sans user agent")
	}
}

func TestLoginBackfillEtDedupe(t *testing.T) {
	b := nouveauBanc(t, "dup")
	b.p.login(goodLogin())
	b.rec.wait(t, "paired", func(e map[string]any) bool { return e["ev"] == "paired" })
	b.rec.wait(t, "ready", isState("ready"))
	b.rec.wait(t, "liste", func(e map[string]any) bool { return e["ev"] == "conversations" })
	b.rec.wait(t, "c2", func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "message" && it["conv"] == "c2"
	})
	n := 0
	for _, e := range b.rec.all() {
		if it, _ := e["item"].(map[string]any); e["ev"] == "message" && it["conv"] == "c1" {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("doublon non filtré : %d messages pour c1", n)
	}
	var sf sessionFile
	if err := readJSON(filepath.Join(b.dir, "session.json"), &sf); err != nil || !sf.BackfillFait || !sf.AccepteRisque || sf.UserAgent != testUA {
		t.Fatalf("session.json : %+v %v", sf, err)
	}
	data, _ := os.ReadFile(filepath.Join(b.dir, "session.json"))
	if strings.Contains(string(data), "secret") {
		t.Fatal("cookie écrit dans session.json")
	}
	if b.count("conversations") != 1 {
		t.Fatalf("liste demandée %d fois", b.count("conversations"))
	}
	// A second list request soon after: served from the cache, no call.
	b.p.listConversations(Cmd{Cmd: "conversations"})
	if b.count("conversations") != 1 {
		t.Fatal("la liste est relue trop souvent")
	}
	// History: cached only, never asked to Snap.
	b.p.messages(Cmd{Cmd: "messages", Conv: "c1"})
	e := b.rec.wait(t, "messages", func(e map[string]any) bool { return e["ev"] == "messages" })
	if items, _ := e["items"].([]any); len(items) != 2 || e["more"] != false {
		t.Fatalf("messages : %v", e)
	}
	if b.count("messages") != 0 {
		t.Fatal("historique demandé au module")
	}
}

func TestBackfillLimite(t *testing.T) {
	b := nouveauBanc(t, "many")
	b.p.login(goodLogin())
	b.rec.wait(t, "ready", isState("ready"))
	time.Sleep(400 * time.Millisecond)
	b.p.mu.Lock()
	defer b.p.mu.Unlock()
	avec := 0
	for id, l := range b.p.msgs {
		if len(l) > backfillMsgs {
			t.Fatalf("%s : %d messages gardés (max %d)", id, len(l), backfillMsgs)
		}
		if len(l) > 0 {
			avec++
		}
	}
	if avec > backfillConvs {
		t.Fatalf("%d conversations avec historique (max %d)", avec, backfillConvs)
	}
	// What reached the client: never more than 30 per conversation either.
	par := map[string]int{}
	for _, e := range b.rec.all() {
		if it, _ := e["item"].(map[string]any); e["ev"] == "message" {
			par[it["conv"].(string)]++
		}
	}
	for c, n := range par {
		if n > backfillMsgs {
			t.Fatalf("%s : %d messages envoyés au client", c, n)
		}
	}
}

func TestRythme(t *testing.T) {
	b := nouveauBanc(t, "ok")
	gapAPI = 120 * time.Millisecond
	b.p.login(goodLogin())
	b.rec.wait(t, "ready", isState("ready"))
	b.rec.wait(t, "liste", func(e map[string]any) bool { return e["ev"] == "conversations" })
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			b.p.send(Cmd{Cmd: "send", Conv: "c1", Text: fmt.Sprintf("m%d", i), TmpID: fmt.Sprintf("t%d", i)})
		}(i)
	}
	wg.Wait()
	cmds, at := b.fakeCalls()
	var prev time.Time
	for i, c := range cmds {
		if c == "hello" || c == "stop" || c == "shutdown" {
			continue
		}
		if !prev.IsZero() && at[i].Sub(prev) < gapAPI-5*time.Millisecond {
			t.Fatalf("%s à %v du précédent (min %v) : %v", c, at[i].Sub(prev), gapAPI, cmds)
		}
		prev = at[i]
	}
	if b.count("send_text") != 3 {
		t.Fatalf("envois : %v", cmds)
	}
	// The echo carries the tmp_id back.
	b.rec.wait(t, "écho", func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "message" && it["tmp_id"] == "t0"
	})
}

func TestVerrouillageArreteTout(t *testing.T) {
	b := nouveauBanc(t, "locked_send")
	b.p.login(goodLogin())
	b.rec.wait(t, "ready", isState("ready"))
	b.p.send(Cmd{Cmd: "send", Conv: "c1", Text: "yo", TmpID: "t"})
	e := b.rec.wait(t, "locked", isState("locked"))
	if txt, _ := e["text"].(string); !strings.Contains(txt, "ne réessaiera pas") || !strings.Contains(txt, "will not retry") {
		t.Fatalf("texte non bilingue : %q", txt)
	}
	if _, err := os.Stat(filepath.Join(b.dir, "arret.json")); err != nil {
		t.Fatal("arret.json absent")
	}
	if _, err := os.Stat(filepath.Join(b.dir, "snapcap.json")); err == nil {
		t.Fatal("le magasin de cookies est resté")
	}
	if b.count("stop") != 1 {
		t.Fatal("le module n'a pas reçu stop")
	}
	// Nothing reaches the helper any more.
	avant := b.count("send_text")
	b.p.send(Cmd{Cmd: "send", Conv: "c1", Text: "encore", TmpID: "t2"})
	b.p.markRead(Cmd{Cmd: "read", Conv: "c1"})
	time.Sleep(100 * time.Millisecond)
	if b.count("send_text") != avant || b.count("read") != 0 {
		t.Fatal("appel après verrouillage")
	}
	// The next launch does not log in again by itself.
	b.p.shutdown()
	lances := b.nbLances()
	p2 := b.pont("ok")
	b.p = p2
	p2.start()
	time.Sleep(50 * time.Millisecond)
	if b.nbLances() != lances {
		t.Fatal("relancé tout seul après un verrouillage")
	}
	n := 0
	for _, e := range b.rec.all() {
		if isState("locked")(e) {
			n++
		}
	}
	if n < 2 {
		t.Fatal("état locked non rappelé au démarrage")
	}
	// Only an explicit new login (with the risk accepted) lifts it.
	p2.login(goodLogin())
	time.Sleep(100 * time.Millisecond)
	if b.nbLances() != lances+1 {
		t.Fatal("la nouvelle connexion explicite n'a pas relancé")
	}
}

func TestAuthRefuseeJamaisRetentee(t *testing.T) {
	b := nouveauBanc(t, "auth_login")
	b.p.login(goodLogin())
	b.rec.wait(t, "relogin_required", isState("relogin_required"))
	time.Sleep(200 * time.Millisecond)
	if n := b.count("login") + b.count("start"); n != 1 {
		t.Fatalf("%d tentatives de connexion", n)
	}
	if b.nbLances() != 1 {
		t.Fatal("module relancé")
	}
	var a arret
	if readJSON(filepath.Join(b.dir, "arret.json"), &a) != nil || a.Etat != "relogin_required" {
		t.Fatalf("arret.json : %+v", a)
	}
}

// A timeout or an internal error while opening is not Snap refusing the
// session: unavailable/internal, the login (snapcap.json) is kept, no stop
// marker, nothing retried on its own; an explicit start may try again.
func TestErreurInterneGardeLaSession(t *testing.T) {
	for _, sc := range []string{"internal_login", "hang_login"} {
		t.Run(sc, func(t *testing.T) {
			if sc == "hang_login" {
				avant := delaiOuverture
				delaiOuverture = 300 * time.Millisecond
				t.Cleanup(func() { delaiOuverture = avant })
			}
			b := nouveauBanc(t, sc)
			b.p.login(goodLogin())
			e := b.rec.wait(t, "unavailable", isState("unavailable"))
			if e["reason"] != "internal" {
				t.Fatalf("état : %v", e)
			}
			for _, x := range b.rec.all() {
				if x["state"] == "relogin_required" || x["state"] == "locked" {
					t.Fatalf("arrêt de session sur une erreur interne : %v", x)
				}
			}
			if _, err := os.Stat(filepath.Join(b.dir, "snapcap.json")); err != nil {
				t.Fatal("snapcap.json effacé")
			}
			if _, err := os.Stat(filepath.Join(b.dir, "arret.json")); err == nil {
				t.Fatal("arret.json écrit")
			}
			time.Sleep(150 * time.Millisecond)
			if b.nbLances() != 1 || b.count("login")+b.count("start") != 1 {
				t.Fatal("nouvelle tentative automatique")
			}
			b.p.mu.Lock()
			h := b.p.h
			b.p.mu.Unlock()
			if h != nil {
				t.Fatal("module toujours actif")
			}
		})
	}
}

func TestLuSansIdServeur(t *testing.T) {
	b := nouveauBanc(t, "ok")
	b.p.login(goodLogin())
	b.rec.wait(t, "ready", isState("ready"))
	b.rec.wait(t, "liste", func(e map[string]any) bool { return e["ev"] == "conversations" })
	b.p.mu.Lock()
	gen := b.p.gen
	b.p.mu.Unlock()
	b.p.recu(gen, helperMsg{Conv: "c1", ID: "h07230a08f071a66c85b20157", Time: time.Now().UnixMilli(), Text: "x", Kind: "text"})
	b.p.markRead(Cmd{Cmd: "read", Conv: "c1"})
	if b.count("read") != 0 {
		t.Fatal("read envoyé avec un id local")
	}
}

func TestVerrouillageAuLogin(t *testing.T) {
	b := nouveauBanc(t, "locked_login")
	b.p.login(goodLogin())
	b.rec.wait(t, "locked", isState("locked"))
}

func TestEvenementVerrouillage(t *testing.T) {
	b := nouveauBanc(t, "locked_event")
	b.p.login(goodLogin())
	b.rec.wait(t, "locked", isState("locked"))
	b.p.mu.Lock()
	h := b.p.h
	b.p.mu.Unlock()
	if h != nil {
		t.Fatal("module toujours actif")
	}
}

func TestBundleManquant(t *testing.T) {
	b := nouveauBanc(t, "bundle")
	b.p.login(goodLogin())
	e := b.rec.wait(t, "unavailable", isState("unavailable"))
	if e["reason"] != "bundle_missing" {
		t.Fatalf("raison : %v", e)
	}
}

func TestLuEtEcritSeulementALaDemande(t *testing.T) {
	b := nouveauBanc(t, "ok")
	b.p.login(goodLogin())
	b.rec.wait(t, "ready", isState("ready"))
	b.rec.wait(t, "liste", func(e map[string]any) bool { return e["ev"] == "conversations" })
	// A live incoming message makes c1 unread.
	b.p.mu.Lock()
	gen := b.p.gen
	b.p.mu.Unlock()
	b.p.recu(gen, helperMsg{Conv: "c1", ID: "7301234567890123456", Time: time.Now().UnixMilli(), Text: "coucou", Kind: "text"})
	b.p.markRead(Cmd{Cmd: "read", Conv: "c1", Auto: true})
	b.p.typing(Cmd{Cmd: "typing", Conv: "c1", On: false})
	b.p.typing(Cmd{Cmd: "typing", Conv: "c1", On: true, Auto: true})
	if b.count("read") != 0 || b.count("typing") != 0 {
		t.Fatal("lu/écrit envoyé sans geste de l'utilisateur")
	}
	b.p.markRead(Cmd{Cmd: "read", Conv: "c1"})
	b.p.markRead(Cmd{Cmd: "read", Conv: "c1"}) // already read: nothing
	b.p.typing(Cmd{Cmd: "typing", Conv: "c1", On: true})
	b.p.typing(Cmd{Cmd: "typing", Conv: "c1", On: true}) // < 5 s: nothing
	if b.count("read") != 1 || b.count("typing") != 1 {
		t.Fatalf("read=%d typing=%d", b.count("read"), b.count("typing"))
	}
}

func TestNodeManquant(t *testing.T) {
	t.Setenv("JASETTE_NODE", filepath.Join(t.TempDir(), "pas-de-node"))
	if _, err := findNode(); !errors.Is(err, errNode) {
		t.Fatalf("findNode : %v", err)
	}
	b := nouveauBanc(t, "ok")
	b.p.lancer = func(ctx context.Context, store, bundle string) (helperConn, error) { return nil, errNode }
	b.p.login(goodLogin())
	e := b.rec.wait(t, "unavailable", isState("unavailable"))
	if e["reason"] != "node_missing" || !strings.Contains(e["text"].(string), "Node.js manquant") || !strings.Contains(e["text"].(string), "missing") {
		t.Fatalf("état : %v", e)
	}
	if !nodeAssezRecent("v22.22.0") || nodeAssezRecent("v20.11.1") || nodeAssezRecent("x") {
		t.Fatal("nodeAssezRecent")
	}
}

func TestUneSeuleInstance(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".verrou")
	rel, err := lockFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockFile(path); err == nil {
		t.Fatal("deux verrous sur le même compte")
	}
	rel()
	rel2, err := lockFile(path)
	if err != nil {
		t.Fatal("verrou non relâché")
	}
	rel2()

	b := nouveauBanc(t, "ok")
	b.p.prendreVerrou = func(string) (func(), error) { return nil, errors.New("pris") }
	b.p.login(goodLogin())
	e := b.rec.wait(t, "unavailable", isState("unavailable"))
	if e["reason"] != "instance" || b.nbLances() != 0 {
		t.Fatalf("état : %v", e)
	}
}

func TestCookiesValides(t *testing.T) {
	l, ua := cookiesValides(map[string]string{
		"__Host-sc-a-auth-session": "a",
		"sc-a-nonce":               "b",
		"vide":                     "",
		"jasette_user_agent":       testUA,
		"jasette_cookie_hosts":     `{"sc-a-nonce":"web.snapchat.com","__Host-sc-a-auth-session":"evil.example.com"}`,
	})
	if ua != testUA || len(l) != 2 {
		t.Fatalf("%v %q", l, ua)
	}
	hosts := map[string]string{}
	for _, c := range l {
		hosts[c["name"].(string)] = c["host"].(string)
	}
	if hosts["__Host-sc-a-auth-session"] != "accounts.snapchat.com" || hosts["sc-a-nonce"] != "web.snapchat.com" {
		t.Fatalf("hôtes : %v", hosts)
	}
	if _, ua := cookiesValides(map[string]string{"jasette_user_agent": "curl/8"}); ua != "" {
		t.Fatal("user agent non navigateur accepté")
	}
}

func TestDedupeBorne(t *testing.T) {
	d := newDedupe()
	if !d.add("c", "1") || d.add("c", "1") || !d.add("c2", "1") {
		t.Fatal("dedupe")
	}
	for i := 0; i < dedupeMax+10; i++ {
		d.add("x", strconv.Itoa(i))
	}
	if len(d.seen) > dedupeMax || len(d.order) > dedupeMax {
		t.Fatal("dedupe non borné")
	}
}

func TestCommandesRefusees(t *testing.T) {
	b := nouveauBanc(t, "ok")
	for _, c := range []string{"react", "send_snap", "stories", "login_password", "create_group"} {
		b.p.dispatch(Cmd{Cmd: c})
	}
	time.Sleep(20 * time.Millisecond)
	n := 0
	for _, e := range b.rec.all() {
		if e["ev"] == "error" {
			n++
		}
	}
	if n != 5 || b.nbLances() != 0 {
		t.Fatalf("refus : %d", n)
	}
}

func TestNodeTrouve(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("script shell")
	}
	dir := t.TempDir()
	faux := filepath.Join(dir, "node")
	os.WriteFile(faux, []byte("#!/bin/sh\necho v22.23.5\n"), 0o755)
	t.Setenv("JASETTE_NODE", faux)
	if n, err := findNode(); err != nil || n != faux {
		t.Fatalf("JASETTE_NODE : %q %v", n, err)
	}
	vieux := filepath.Join(dir, "vieux")
	os.WriteFile(vieux, []byte("#!/bin/sh\necho v20.11.1\n"), 0o755)
	t.Setenv("JASETTE_NODE", vieux)
	if _, err := findNode(); !errors.Is(err, errNode) {
		t.Fatalf("node trop vieux : %v", err)
	}
	// Without JASETTE_NODE: the PATH first.
	t.Setenv("JASETTE_NODE", "")
	t.Setenv("PATH", dir)
	if c := nodeCandidates(); len(c) == 0 || c[0] != faux {
		t.Fatalf("candidats : %v", c)
	}
	if versionNode("/h/.nvm/versions/node/v24.1.0/bin/node") != 24 {
		t.Fatal("versionNode")
	}
}

func TestMediaRecuTelecharge(t *testing.T) {
	t.Setenv("JASETTE_MEDIA", filepath.Join(t.TempDir(), "media"))
	b := nouveauBanc(t, "media")
	b.p.login(goodLogin())
	b.rec.wait(t, "ready", isState("ready"))
	e := b.rec.wait(t, "photo", func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "message" && it != nil && it["attachments"] != nil
	})
	it := e["item"].(map[string]any)
	if it["text"] != "" {
		t.Fatalf("texte : %v", it["text"])
	}
	att := it["attachments"].([]any)[0].(map[string]any)
	if att["media_id"] != "h0123456789abcdef01234567#0" || att["mime"] != "image/jpeg" {
		t.Fatalf("pièce : %v", att)
	}
	snap := b.rec.wait(t, "snap", func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "message" && it != nil && it["id"] == "h0123456789abcdef0123456x"
	})
	if !strings.Contains(snap["item"].(map[string]any)["text"].(string), "Snap") {
		t.Fatalf("snap : %v", snap)
	}
	if b.count("download") != 0 {
		t.Fatal("téléchargement sans demande")
	}
	var key []byte
	_ = json.Unmarshal([]byte(`"`+att["key"].(string)+`"`), &key)
	b.p.download(Cmd{Cmd: "download", MediaID: att["media_id"].(string), Key: key})
	m := b.rec.wait(t, "media", func(e map[string]any) bool { return e["ev"] == "media" && e["path"] != nil })
	if _, err := os.Stat(m["path"].(string)); err != nil {
		t.Fatal(err)
	}
	// Second time: the file on disk, no new call.
	b.p.download(Cmd{Cmd: "download", MediaID: att["media_id"].(string), Key: key})
	if b.count("download") != 1 {
		t.Fatalf("%d téléchargements", b.count("download"))
	}
	// A failure: an error media event, not a crash.
	b.p.download(Cmd{Cmd: "download", MediaID: "x#0", Key: []byte(`{"v":1,"c":"c1"}`)})
	b.rec.wait(t, "erreur", func(e map[string]any) bool { return e["ev"] == "media" && e["media_id"] == "x#0" && e["error"] != nil })
}

// A live message from a new conversation (a non-friend): the conversation
// goes out before the message, then its name after one list reading
// (debounced, not every message).
func TestNouvelleConversationNommee(t *testing.T) {
	avant := pauseNom
	pauseNom = 80 * time.Millisecond
	t.Cleanup(func() { pauseNom = avant })
	b := nouveauBanc(t, "nouvelle")
	b.p.login(goodLogin())
	b.rec.wait(t, "ready", isState("ready"))
	b.rec.wait(t, "liste", func(e map[string]any) bool { return e["ev"] == "conversations" })
	time.Sleep(100 * time.Millisecond)
	listes := b.count("conversations")
	_, _ = b.p.appel("test", "live_c9", nil)
	b.rec.wait(t, "nom", func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "conversation" && it != nil && it["id"] == "c9" && it["name"] == "Jonathan Guernon"
	})
	time.Sleep(200 * time.Millisecond)
	if n := b.count("conversations") - listes; n != 1 {
		t.Fatalf("%d lectures de la liste", n)
	}
	// Order: the conversation c9 is announced before its first message.
	conv, msg := -1, -1
	for i, e := range b.rec.all() {
		it, _ := e["item"].(map[string]any)
		if it == nil {
			continue
		}
		if e["ev"] == "conversation" && it["id"] == "c9" && conv < 0 {
			conv = i
		}
		if e["ev"] == "message" && it["conv"] == "c9" && msg < 0 {
			msg = i
		}
	}
	if conv < 0 || msg < 0 || conv > msg {
		t.Fatalf("ordre : conversation %d, message %d", conv, msg)
	}
	// A later message of the same DM: sender = the other member.
	b.p.mu.Lock()
	gen := b.p.gen
	b.p.mu.Unlock()
	b.p.recu(gen, helperMsg{Conv: "c9", ID: "999", Time: time.Now().UnixMilli(), Text: "re", Kind: "text"})
	e := b.rec.wait(t, "expéditeur", func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "message" && it != nil && it["id"] == "999"
	})
	if e["item"].(map[string]any)["sender"] != "Jonathan Guernon" {
		t.Fatalf("expéditeur : %v", e["item"])
	}
}

func TestAmisNouveauMessageEtDemandes(t *testing.T) {
	t.Setenv("JASETTE_MEDIA", filepath.Join(t.TempDir(), "media"))
	b := nouveauBanc(t, "amis")
	b.p.login(goodLogin())
	b.rec.wait(t, "ready", isState("ready"))
	// The request at start: a conversation with request, its 👋 line and its Bitmoji.
	dem := b.rec.wait(t, "demande", func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "conversation" && it != nil && it["id"] == "ami:u-dem"
	})["item"].(map[string]any)
	if dem["request"] != true || dem["name"] != "Inconnue" || dem["preview"] != "👋 Voudrait discuter avec vous · @inconnue" {
		t.Fatalf("demande : %v", dem)
	}
	av := b.rec.wait(t, "avatar", func(e map[string]any) bool { return e["ev"] == "avatar" && e["conv"] == "ami:u-dem" })
	if p, _ := av["path"].(string); !strings.HasSuffix(p, ".webp") {
		t.Fatalf("avatar : %v", av)
	}
	if b.count("friends_refresh") != 0 {
		t.Fatal("start: no SyncFriends beyond Snap's own state")
	}
	// search: friends only, by name or username; a friend with a known DM comes as that conversation.
	b.p.dispatch(Cmd{Cmd: "search", Text: "Zoé"})
	s := b.rec.wait(t, "search", func(e map[string]any) bool { return e["ev"] == "search" && e["query"] == "Zoé" })
	items, _ := s["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != "u-new" {
		t.Fatalf("search : %v", s)
	}
	b.p.dispatch(Cmd{Cmd: "search", Text: "zoe.n"})
	s = b.rec.wait(t, "search pseudo", func(e map[string]any) bool { return e["ev"] == "search" && e["query"] == "zoe.n" })
	if items, _ := s["items"].([]any); len(items) != 1 {
		t.Fatalf("search pseudo : %v", s)
	}
	b.p.dispatch(Cmd{Cmd: "search", Text: "inconnue"})
	s = b.rec.wait(t, "search demande", func(e map[string]any) bool { return e["ev"] == "search" && e["query"] == "inconnue" })
	if items, _ := s["items"].([]any); len(items) != 0 {
		t.Fatalf("a request is not a friend: %v", s)
	}
	// new → the friend's 1:1 conversation, opened; send then works.
	b.p.dispatch(Cmd{Cmd: "new", Number: "u-new"})
	o := b.rec.wait(t, "new", func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "conversation" && e["open"] == true && it != nil && it["id"] == "dm-u-new"
	})
	if o["item"].(map[string]any)["name"] != "Zoé Nouvelle" {
		t.Fatalf("new : %v", o)
	}
	b.p.send(Cmd{Cmd: "send", Conv: "dm-u-new", Text: "allô", TmpID: "t1"})
	b.rec.wait(t, "sent", func(e map[string]any) bool { return e["ev"] == "sent" && e["tmp_id"] == "t1" && e["ok"] == true })
	n := b.count("dm")
	b.p.dispatch(Cmd{Cmd: "new", Number: "u-new"})
	time.Sleep(100 * time.Millisecond)
	if b.count("dm") != n {
		t.Fatal("a known DM: no second dm call")
	}
	// A stranger: refused, nothing asked of Snap.
	b.p.dispatch(Cmd{Cmd: "new", Number: "u-inconnu"})
	b.rec.wait(t, "refus", func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == "new" })
	// The list carries the request.
	b.p.emitListe(100)
	l := b.rec.wait(t, "liste", func(e map[string]any) bool {
		items, _ := e["items"].([]any)
		for _, x := range items {
			if x.(map[string]any)["id"] == "ami:u-dem" {
				return e["ev"] == "conversations"
			}
		}
		return false
	})
	_ = l
	// Never accepted by itself: only accept_friend on the click.
	if b.count("accept_friend") != 0 {
		t.Fatal("accepted without a click")
	}
	b.p.dispatch(Cmd{Cmd: "accept", Conv: "ami:u-dem"})
	b.rec.wait(t, "deleted", func(e map[string]any) bool { return e["ev"] == "deleted" && e["conv"] == "ami:u-dem" })
	b.rec.wait(t, "dm accepté", func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "conversation" && e["open"] == true && it != nil && it["id"] == "dm-u-dem" && it["name"] == "Inconnue"
	})
	if b.count("accept_friend") != 1 {
		t.Fatal("accept_friend")
	}
	b.p.dispatch(Cmd{Cmd: "accept", Conv: "ami:u-dem"})
	b.rec.wait(t, "accept inconnu", func(e map[string]any) bool { return e["ev"] == "error" && e["where"] == "accept" })
	// The 15-minute list refresh also refreshes friends (SyncFriends), once.
	b.p.mu.Lock()
	b.p.derListe = time.Time{}
	b.p.mu.Unlock()
	b.p.rafraichirListe(false)
	b.p.rafraichirListe(false)
	if n := b.count("friends_refresh"); n != 1 {
		t.Fatalf("%d SyncFriends", n)
	}
}

func TestDemandePousseeEnDirect(t *testing.T) {
	b := nouveauBanc(t, "ok")
	b.p.demandeRecue(demande{ID: "u-x", Name: "Live", Username: "live"})
	b.p.demandeRecue(demande{ID: "u-x", Name: "Live", Username: "live"})
	time.Sleep(20 * time.Millisecond)
	n := 0
	for _, e := range b.rec.all() {
		if it, _ := e["item"].(map[string]any); e["ev"] == "conversation" && it != nil && it["id"] == "ami:u-x" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d annonces", n)
	}
}

func TestModuleMortApresLongtempsRelanceParLeServeur(t *testing.T) {
	avantV, avantS := vieVivante, sortir
	t.Cleanup(func() { vieVivante, sortir = avantV, avantS })
	codes := make(chan int, 1)
	sortir = func(c int) { codes <- c }
	vieVivante = 0
	b := nouveauBanc(t, "ok")
	b.p.login(goodLogin())
	b.rec.wait(t, "ready", isState("ready"))
	_, _ = b.p.appel("test", "die", nil)
	select {
	case c := <-codes:
		if c != 3 {
			t.Fatalf("code %d", c)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the bridge did not exit for the server's restart")
	}
	if b.rec.find(func(e map[string]any) bool { return e["ev"] == "state" && e["state"] == "relogin_required" }) != nil {
		t.Fatal("no stop state: the server must restart it")
	}
	if _, err := os.Stat(filepath.Join(b.dir, "snapcap.json")); err != nil {
		t.Fatal("session kept")
	}
}

func TestModuleMortAuDemarrageAttendLUtilisateur(t *testing.T) {
	avantS := sortir
	t.Cleanup(func() { sortir = avantS })
	sortir = func(c int) { t.Errorf("exit %d", c) }
	b := nouveauBanc(t, "ok")
	b.p.login(goodLogin())
	b.rec.wait(t, "ready", isState("ready"))
	_, _ = b.p.appel("test", "die", nil)
	b.rec.wait(t, "stop", isState("relogin_required"))
}

func demandesEmises(b *banc, id string) int {
	n := 0
	for _, e := range b.rec.all() {
		if it, _ := e["item"].(map[string]any); e["ev"] == "conversation" && it != nil && it["id"] == id {
			n++
		}
	}
	return n
}

// The owner's bug: an accepted request came back at every reconnection.
func TestDemandeAccepteeNeRevientPas(t *testing.T) {
	t.Setenv("JASETTE_MEDIA", filepath.Join(t.TempDir(), "media"))
	b := nouveauBanc(t, "amis_colle")
	b.p.login(goodLogin())
	b.rec.wait(t, "ready", isState("ready"))
	b.rec.wait(t, "demande", func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "conversation" && it != nil && it["id"] == "ami:u-dem"
	})
	b.p.dispatch(Cmd{Cmd: "accept", Conv: "ami:u-dem"})
	b.rec.wait(t, "deleted", func(e map[string]any) bool { return e["ev"] == "deleted" && e["conv"] == "ami:u-dem" })
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(b.dir, "demandes.json")); err != nil {
		t.Fatal("demandes.json")
	}
	// Restart: Snap's state still lists the incoming request, and the
	// friend is not in the list (fake): never shown again.
	b.p.shutdown()
	n0 := demandesEmises(b, "ami:u-dem")
	b.p = b.pont("amis_colle")
	go b.p.start()
	b.rec.wait(t, "ready 2", func(e map[string]any) bool { return isState("ready")(e) && b.nbLances() == 2 })
	time.Sleep(200 * time.Millisecond)
	b.p.mu.Lock()
	b.p.derListe = time.Time{}
	b.p.mu.Unlock()
	b.p.rafraichirListe(false) // full SyncFriends
	b.p.demandeRecue(demande{ID: "u-dem", Name: "Inconnue"})
	b.p.emitListe(100)
	time.Sleep(100 * time.Millisecond)
	if n := demandesEmises(b, "ami:u-dem"); n != n0 {
		t.Fatalf("the accepted request came back (%d)", n-n0)
	}
	for _, e := range b.rec.all() {
		if items, _ := e["items"].([]any); e["ev"] == "conversations" {
			for _, x := range items {
				if x.(map[string]any)["id"] == "ami:u-dem" {
					t.Fatal("in the list")
				}
			}
		}
	}
	b.p.mu.Lock()
	doute := b.p.douteLogge["u-dem"]
	b.p.mu.Unlock()
	if !doute {
		t.Fatal("not confirmed by Snap: logged once")
	}
}

// A partial start-up snapshot never deletes a request; a full sync does.
// Its time stays the same across restarts.
func TestDemandeStableAuDemarrage(t *testing.T) {
	t.Setenv("JASETTE_MEDIA", filepath.Join(t.TempDir(), "media"))
	b := nouveauBanc(t, "amis")
	b.p.login(goodLogin())
	b.rec.wait(t, "ready", isState("ready"))
	b.rec.wait(t, "demande", func(e map[string]any) bool {
		it, _ := e["item"].(map[string]any)
		return e["ev"] == "conversation" && it != nil && it["id"] == "ami:u-dem"
	})
	_, _ = b.p.appel("test", "sans_demande", nil)
	b.p.lireAmis(false)
	time.Sleep(50 * time.Millisecond)
	if b.rec.find(func(e map[string]any) bool { return e["ev"] == "deleted" }) != nil {
		t.Fatal("deleted on a start-up snapshot")
	}
	b.p.lireAmis(true)
	b.rec.wait(t, "deleted", func(e map[string]any) bool { return e["ev"] == "deleted" && e["conv"] == "ami:u-dem" })

	dir := t.TempDir()
	p1 := newPont(context.Background(), dir)
	p1.chargerSuivi()
	p1.demandeRecue(demande{ID: "u-z", Name: "Z"})
	t1 := p1.demandes["u-z"].Time
	time.Sleep(5 * time.Millisecond)
	p2 := newPont(context.Background(), dir)
	p2.chargerSuivi()
	p2.demandeRecue(demande{ID: "u-z", Name: "Z"})
	if p2.demandes["u-z"].Time != t1 {
		t.Fatal("time not stable across restarts")
	}
}

func TestRechercheUtilisateursEtAjout(t *testing.T) {
	t.Setenv("JASETTE_MEDIA", filepath.Join(t.TempDir(), "media"))
	b := nouveauBanc(t, "amis")
	b.p.login(goodLogin())
	b.rec.wait(t, "ready", isState("ready"))
	time.Sleep(100 * time.Millisecond)
	// Never automatic, never while typing (< 3 characters).
	b.p.chercherUtilisateurs(Cmd{Text: "trouv", Auto: true})
	b.p.chercherUtilisateurs(Cmd{Text: "tr"})
	if b.count("search_users") != 0 {
		t.Fatal("search without a tap")
	}
	// Adding someone never found: refused.
	b.p.ajouterAmi(Cmd{Number: "u-trouve"})
	if b.count("add_friend") != 0 {
		t.Fatal("add without a search")
	}
	b.p.chercherUtilisateurs(Cmd{Text: "trouv"})
	u := b.rec.wait(t, "users", func(e map[string]any) bool { return e["ev"] == "users" && e["ok"] == true })
	items := u["items"].([]any)
	if len(items) != 2 || items[1].(map[string]any)["friend"] != true || items[0].(map[string]any)["friend"] != false {
		t.Fatalf("users : %v", u)
	}
	// One search every 3 s.
	b.p.chercherUtilisateurs(Cmd{Text: "trouv"})
	if b.count("search_users") != 1 {
		t.Fatal("search rationing")
	}
	b.p.ajouterAmi(Cmd{Number: "u-trouve"})
	b.rec.wait(t, "ajouté", func(e map[string]any) bool { return e["ev"] == "friend_added" && e["ok"] == true })
	b.p.ajouterAmi(Cmd{Number: "u-trouve"})
	b.p.ajouterAmi(Cmd{Number: "u-c1"})
	if b.count("add_friend") != 1 {
		t.Fatal("request sent twice, or to a friend")
	}
}
