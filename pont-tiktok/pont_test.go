package main

// The TikTok bridge's tests: never against tiktok.com. A local server answers
// like TikTok (messages built here, no real data); it records what it gets.

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const (
	moi     = "7000000000000000001"
	ami     = "7000000000000000042" // beyond what a float64 keeps exactly
	fil1    = "0:1:" + moi + ":" + ami
	groupe  = "7587998693467750664"
	cleHex  = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	secretT = "SECRETSESSION"
)

var depart = time.Now().Add(-time.Hour).UnixMicro()

// rangee: a message row as TikTok writes it.
func rangee(conv, id string, rang int64, de, contenu string, tags ...string) ecrit {
	e := ecrit{}.s(1, conv).u(3, nombre(id)).u(4, uint64(rang)).u(5, 9007199254740993).u(7, nombre(de)).s(8, contenu)
	for i := 0; i+1 < len(tags); i += 2 {
		e = e.kv(9, tags[i], tags[i+1])
	}
	return e.u(25, uint64(rang))
}

func texteJSON(t string) string { return jsonTexte(map[string]any{"aweType": 700, "text": t}) }

func lue(e ecrit) ligne {
	c, err := lireChamps(e)
	if err != nil {
		panic(err)
	}
	return lireLigne(c)
}

// ---- The fake TikTok ----

type recu struct {
	typ  int
	corp champs
	env  champs
}

type fauxTikTok struct {
	t  *testing.T
	ts *httptest.Server

	mu       sync.Mutex
	recus    []recu
	boite    []ecrit            // rows of the list
	infos    []ecrit            // conversations of the list
	pages    map[uint64][]ecrit // history: cursor → rows
	filMsgs  []ecrit            // the feed (first call only)
	statut   uint64             // a refusal for every command
	suivis   [][]string         // the accounts I follow, a page each: JSON people
	listes   []string           // the cursors asked for
	sansList bool               // the empty answer of a refused web request
	refuse   ecrit              // the refusal of a creation (fields 2, 3, 5)
	refuseM  ecrit              // the refusal of a send (fields 3, 5, 6)
	expiree  bool               // the account page: session over
	fichiers map[string][]byte
	cookies  []string // Cookie headers the file host got
	trames   chan []byte
}

func nouveauFaux(t *testing.T) *fauxTikTok {
	f := &fauxTikTok{t: t, pages: map[uint64][]ecrit{}, fichiers: map[string][]byte{}, trames: make(chan []byte, 8)}
	f.ts = httptest.NewTLSServer(http.HandlerFunc(f.servir))
	t.Cleanup(f.ts.Close)
	return f
}

func (f *fauxTikTok) servir(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/ws/v2":
		f.mu.Unlock()
		f.direct(w, r)
		f.mu.Lock()
	case r.URL.Path == "/passport/web/account/info/":
		if f.expiree || !strings.Contains(r.Header.Get("Cookie"), "sessionid="+secretT) {
			fmt.Fprint(w, `{"data":{"description":"session expired, please sign in again","error_code":13,"name":"session_expired"},"message":"error"}`)
			return
		}
		fmt.Fprintf(w, `{"data":{"user_id_str":%q,"username":"jo.moi","screen_name":"Jo"},"message":"success"}`, moi)
	case r.URL.Path == "/tiktok/v1/im/user/profile/":
		var ids []string
		_ = json.Unmarshal([]byte(r.URL.Query().Get("user_ids")), &ids)
		var l []string
		for _, id := range ids {
			l = append(l, fmt.Sprintf(`{"im_user_profile":{"user_id_str":%q,"unique_id":"u%s","nick_name":"Nom %s","avatars":{"avatar_medium":{"url_list":[%q]}}}}`,
				id, id[17:], id[17:], f.ts.URL+"/fichier/avatar"+id+"?x=1"))
		}
		fmt.Fprintf(w, `{"status_code":0,"users":[%s]}`, strings.Join(l, ","))
	case r.URL.Path == "/api/im/spotlight/relation/":
		q := r.URL.Query()
		f.listes = append(f.listes, q.Get("max_time"))
		if f.sansList {
			return
		}
		n := 0
		if c := q.Get("max_time"); c != "0" {
			n = int(nombre(c)) - 1000
		}
		if n < len(f.suivis) {
			fmt.Fprintf(w, `{"status_code":0,"has_more":%v,"max_time":%d,"min_time":0,"followings":[%s]}`,
				n+1 < len(f.suivis), 1000+n+1, strings.Join(f.suivis[n], ","))
			return
		}
		fmt.Fprint(w, `{"status_code":0,"has_more":false,"max_time":0,"min_time":0}`)
	case strings.HasPrefix(r.URL.Path, "/fichier/"):
		f.cookies = append(f.cookies, r.Header.Get("Cookie"))
		d, ok := f.fichiers[strings.TrimPrefix(r.URL.Path, "/fichier/")]
		if !ok {
			w.WriteHeader(403)
			return
		}
		_, _ = w.Write(d)
	case strings.HasPrefix(r.URL.Path, "/upload/v1/"):
		f.cookies = append(f.cookies, r.Header.Get("Cookie"))
		f.fichiers["envoye"] = b
		fmt.Fprint(w, `{"code":2000}`)
	case r.URL.Query().Get("Action") == "ApplyImageUpload":
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=CLE/") {
			w.WriteHeader(403)
			return
		}
		fmt.Fprintf(w, `{"Result":{"UploadAddress":{"StoreInfos":[{"StoreUri":"seau/obj","Auth":"AUTH"}],"UploadHosts":[%q],"SessionKey":"SK"}}}`, strings.TrimPrefix(f.ts.URL, "https://"))
	case r.URL.Query().Get("Action") == "CommitImageUpload":
		fmt.Fprintf(w, `{"Result":{"Results":[{"Encryption":{"Uri":"seau/chiffre","SecretKey":%q,"Algorithm":"aes-256-gcm"}}]}}`, cleHex)
	default:
		f.messagerie(w, r, b)
	}
}

func (f *fauxTikTok) messagerie(w http.ResponseWriter, r *http.Request, b []byte) {
	env, err := lireChamps(b)
	if err != nil {
		f.t.Errorf("requête illisible : %v", err)
		return
	}
	typ := int(env.u(1))
	corps := env.m(8).m(typ)
	f.recus = append(f.recus, recu{typ, corps, env})
	if r.Header.Get("Content-Type") != "application/x-protobuf" {
		f.t.Errorf("type de contenu : %q", r.Header.Get("Content-Type"))
	}
	var rep ecrit
	switch typ {
	case 203:
		if env.u(2) == 10006 {
			for _, m := range f.boite {
				rep = rep.m(1, m)
			}
			for _, m := range f.infos {
				rep = rep.m(2, m)
			}
		}
	case 204:
		voie := ecrit{}.u(1, 0)
		for _, m := range f.filMsgs {
			voie = voie.m(2, m)
		}
		f.filMsgs = nil
		rep = rep.m(1, voie.u(4, 0).u(5, uint64(time.Now().UnixMicro())))
	case 301:
		for _, m := range f.pages[corps.u(5)] {
			rep = rep.m(1, m)
		}
	case 609:
		if f.refuse != nil {
			rep = f.refuse
			break
		}
		l := corps.l0(2)
		if corps.u(1) != 1 || len(l) != 2 || l[1] != nombre(moi) {
			f.t.Errorf("création : %v", corps)
			break
		}
		// The order of the ids is TikTok's business.
		rep = rep.m(1, ecrit{}.s(1, fmt.Sprintf("0:1:%d:%d", l[0], l[1])).u(2, 9007199254740995).u(3, 1).s(4, "BILLET2")).u(5, 0)
	case 100:
		if f.refuseM != nil {
			rep = f.refuseM
			break
		}
		rep = rep.u(1, 7700000000000000009).u(3, 0).s(4, corps.s(8)).u(5, 0)
	case 2059:
		rep = rep.m(1, ecrit{}.u(1, 1).s(2, "svc").s(3, strings.TrimPrefix(f.ts.URL, "https://")).s(6, "CLE").s(7, "JETON").s(8, "S3"))
	}
	e := ecrit{}.u(1, uint64(typ)).u(2, env.u(2)).u(3, f.statut)
	if f.statut == 0 {
		e = e.m(6, ecrit{}.m(typ, rep))
	}
	http.SetCookie(w, &http.Cookie{Name: "msToken", Value: "NEUF"})
	_, _ = w.Write(e)
}

func (f *fauxTikTok) direct(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	_, b, err := ws.Read(r.Context())
	if err != nil {
		return // the test ended first
	}
	if string(b) != "hi" {
		f.t.Errorf("battement : %q", b)
	}
	for t := range f.trames {
		if ws.Write(r.Context(), websocket.MessageBinary, t) != nil {
			return
		}
	}
}

func (f *fauxTikTok) de(typ int) []recu {
	f.mu.Lock()
	defer f.mu.Unlock()
	var l []recu
	for _, r := range f.recus {
		if r.typ == typ {
			l = append(l, r)
		}
	}
	return l
}

// ---- What the bridge says ----

type sortie struct {
	mu  sync.Mutex
	buf bytes.Buffer
	vus int
}

func (s *sortie) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(b)
}

func (s *sortie) tout() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

// attendre: the next event that matches, after those already waited for.
func (s *sortie) attendre(t *testing.T, ev string, ok func(map[string]any) bool) map[string]any {
	t.Helper()
	fin := time.Now().Add(10 * time.Second)
	for time.Now().Before(fin) {
		lignes := strings.Split(strings.TrimSpace(s.tout()), "\n")
		for i := s.vus; i < len(lignes); i++ {
			var m map[string]any
			if json.Unmarshal([]byte(lignes[i]), &m) != nil {
				continue
			}
			if m["ev"] == ev && (ok == nil || ok(m)) {
				s.vus = i + 1
				return m
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("pas d'événement %q ; reçu :\n%s", ev, s.tout())
	return nil
}

func etat(e string) func(map[string]any) bool {
	return func(m map[string]any) bool { return m["state"] == e }
}

func objet(m map[string]any) map[string]any { o, _ := m["item"].(map[string]any); return o }

func pontEssai(t *testing.T, f *fauxTikTok) (*Pont, *sortie) {
	t.Helper()
	t.Setenv("JASETTE_DATA", t.TempDir())
	t.Setenv("JASETTE_MEDIA", "")
	s := &sortie{}
	outMu.Lock()
	out = json.NewEncoder(s)
	outMu.Unlock()
	ctx, annule := context.WithCancel(context.Background())
	p := newPont(ctx)
	p.rest.gap, p.cdn.gap, p.pause = 0, 0, 5*time.Millisecond
	p.nouveau = func(sf *sessionFile) *client {
		c := nouveauClient(sf, &p.rest, &p.cdn)
		c.im, c.web, c.direct = f.ts.URL, f.ts.URL, strings.Replace(f.ts.URL, "https:", "wss:", 1)+"/ws/v2"
		c.http.Transport = f.ts.Client().Transport
		c.fichier.Transport = f.ts.Client().Transport
		c.hoteSur = func(u string) bool { return strings.HasPrefix(u, f.ts.URL+"/") }
		return c
	}
	t.Cleanup(func() {
		annule()
		p.arreter()
		close(f.trames)
		// Let the goroutines that still write in the folder finish.
		time.Sleep(50 * time.Millisecond)
	})
	return p, s
}

var cookiesEssai = map[string]string{
	"sessionid": secretT, "ttwid": "1%7Cabc", "msToken": "VIEUX",
	"jasette_user_agent": "Mozilla/5.0 (X11; Linux x86_64) Essai", "jasette_wid": "7300000000000000001",
	"jasette_region": "ca", "jasette_langue": "fr-CA", "jasette_fuseau": "America/Toronto",
}

func connecte(t *testing.T, f *fauxTikTok) (*Pont, *sortie) {
	t.Helper()
	p, s := pontEssai(t, f)
	go p.login(cookiesEssai)
	s.attendre(t, "state", etat("pairing"))
	s.attendre(t, "paired", nil)
	s.attendre(t, "state", etat("ready"))
	s.attendre(t, "conversations", nil)
	return p, s
}

func avecFil(t *testing.T) *fauxTikTok {
	f := nouveauFaux(t)
	f.boite = []ecrit{rangee(fil1, "7100000000000000007", depart, ami, texteJSON("salut"))}
	f.infos = []ecrit{ecrit{}.s(1, fil1).u(2, 9007199254740993).u(3, 1).s(4, "BILLET").m(51, ecrit{}.u(5, uint64(depart-1)))}
	return f
}

// ---- Tests ----

func TestConnexionEtListe(t *testing.T) {
	f := avecFil(t)
	f.filMsgs = []ecrit{rangee(groupe, "7100000000000000003", depart-5e6, ami, texteJSON("du groupe"))}
	_, s := connecte(t, f)
	tout := s.tout()
	if strings.Contains(tout, secretT) {
		t.Fatal("un cookie est sorti")
	}
	var liste map[string]any
	for _, l := range strings.Split(tout, "\n") {
		if strings.Contains(l, `"ev":"conversations"`) {
			_ = json.Unmarshal([]byte(l), &liste)
		}
	}
	items := liste["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("liste : %v", items)
	}
	a, b := items[0].(map[string]any), items[1].(map[string]any)
	if a["id"] != fil1 || a["name"] != "Nom 42" || a["preview"] != "salut" || a["unread"] != true || a["group"] != false {
		t.Fatalf("conversation : %v", a)
	}
	if b["id"] != groupe || b["group"] != true || b["unread"] != false {
		t.Fatalf("groupe : %v", b)
	}
	// The envelope: the window's own description, the renewed cookie.
	r := f.de(204)[0]
	meta := map[string]string{}
	for _, m := range r.env.l(15) {
		meta[m.s(1)] = m.s(2)
	}
	if r.env.s(9) != "7300000000000000001" || meta["region"] != "CA" || meta["tz_name"] != "America/Toronto" || meta["Web-Sdk-Ms-Token"] != "NEUF" || meta["os"] != "linux" {
		t.Fatalf("enveloppe : %v", meta)
	}
	st, err := os.Stat(sessionPath())
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("session.json : %v %v", st, err)
	}
}

func TestConnexionRefusee(t *testing.T) {
	f := nouveauFaux(t)
	f.expiree = true
	p, s := pontEssai(t, f)
	p.login(cookiesEssai)
	if e := s.attendre(t, "error", nil); e["where"] != "login" {
		t.Fatal(e)
	}
	s.attendre(t, "state", etat("unpaired"))
	p.login(map[string]string{"ttwid": "x"})
	if e := s.attendre(t, "error", nil); !strings.Contains(e["text"].(string), "sessionid") {
		t.Fatal(e)
	}
	if _, err := os.Stat(sessionPath()); err == nil {
		t.Fatal("une session refusée est gardée")
	}
}

func TestSessionExpiree(t *testing.T) {
	f := avecFil(t)
	p, s := connecte(t, f)
	f.mu.Lock()
	f.statut, f.expiree = statutSansSession, true
	f.mu.Unlock()
	p.messages(Cmd{Conv: fil1})
	e := s.attendre(t, "error", nil)
	if e["where"] != "login" || !strings.Contains(e["text"].(string), "reconnectez-vous") {
		t.Fatal(e)
	}
	s.attendre(t, "state", etat("unpaired"))
	if _, err := os.Stat(sessionPath()); err == nil {
		t.Fatal("session.json est resté")
	}
}

// A refusal while the account page still knows me: not a lost session.
func TestRefusSansPerteDeSession(t *testing.T) {
	f := avecFil(t)
	p, s := connecte(t, f)
	f.mu.Lock()
	f.statut = statutSansSession
	f.mu.Unlock()
	p.messages(Cmd{Conv: fil1})
	if e := s.attendre(t, "error", nil); e["where"] != "messages" {
		t.Fatal(e)
	}
	if m := s.attendre(t, "messages", nil); len(m["items"].([]any)) != 1 {
		t.Fatalf("la mémoire manque : %v", m)
	}
	if _, err := os.Stat(sessionPath()); err != nil {
		t.Fatal("session oubliée à tort")
	}
}

func TestHistorique(t *testing.T) {
	f := avecFil(t)
	ref := jsonTexte(map[string]any{"refmsg_content": texteJSON("avant"), "refmsg_uid": moi})
	reaction := func(cle string) ecrit {
		return ecrit{}.s(1, cle).m(2, ecrit{}.m(1, ecrit{}.u(1, nombre(ami)).s(4, ami)))
	}
	f.pages[0] = []ecrit{ // newest first
		rangee(fil1, "7100000000000000007", depart, ami, texteJSON("salut")).m(15, reaction("e:❤️")).m(15, reaction("e:heart")),
		rangee(fil1, "7100000000000000006", depart-1e6, ami, `{"aweType":703,"text":"oui"}`).m(18, ecrit{}.u(1, 5).s(2, ref).u(7, nombre(moi))),
		rangee(fil1, "7100000000000000005", depart-2e6, moi, texteJSON("parti"), "s:is_recalled", "1"),
		rangee(fil1, "7100000000000000004", depart-3e6, ami, "{}", "s:invisible", "1"),
	}
	f.pages[uint64(depart-3e6)] = []ecrit{rangee(fil1, "7100000000000000003", depart-4e6, moi, texteJSON("plus vieux"))}
	p, s := connecte(t, f)
	p.messages(Cmd{Conv: fil1})
	m := s.attendre(t, "messages", nil)
	l := m["items"].([]any)
	if len(l) != 3 || m["more"] != true || m["older"] != false {
		t.Fatalf("page : %v", m)
	}
	ret, rep, der := l[0].(map[string]any), l[1].(map[string]any), l[2].(map[string]any)
	if ret["system"] != "deleted" || ret["kind"] != "admin" {
		t.Fatalf("retiré : %v", ret)
	}
	if rep["text"] != "↪ Vous : avant\noui" || rep["reply_to"] != "5" {
		t.Fatalf("réponse : %v", rep)
	}
	if der["reactions"] == nil {
		t.Fatalf("pas de réaction : %v", m)
	}
	if r := der["reactions"].([]any); len(r) != 1 || r[0].(map[string]any)["emoji"] != "❤️" || r[0].(map[string]any)["sender"] != "Nom 42" {
		t.Fatalf("réactions : %v", r)
	}
	p.messages(Cmd{Conv: fil1, Before: "7100000000000000005"})
	m = s.attendre(t, "messages", nil)
	if l := m["items"].([]any); len(l) != 1 || m["older"] != true || l[0].(map[string]any)["text"] != "plus vieux" {
		t.Fatalf("page d'avant : %v", m)
	}
	p.messages(Cmd{Conv: fil1, Before: "7100000000000000003"})
	if m = s.attendre(t, "messages", nil); m["more"] != false || len(m["items"].([]any)) != 0 {
		t.Fatalf("fin : %v", m)
	}
	if n := len(f.de(604)); n != 0 {
		t.Fatalf("ouvrir un fil a marqué lu %d fois", n)
	}
}

func TestEnvoiTexteReponseReaction(t *testing.T) {
	f := avecFil(t)
	p, s := connecte(t, f)
	p.send(Cmd{Conv: fil1, Text: "bonjour <&> é", TmpID: "t1", ReplyTo: "7100000000000000007"})
	if e := s.attendre(t, "sent", nil); e["ok"] != true || e["tmp_id"] != "t1" {
		t.Fatal(e)
	}
	o := objet(s.attendre(t, "message", nil))
	if o["id"] != "7700000000000000009" || o["tmp_id"] != "t1" || o["text"] != "↪ Nom 42 : salut\nbonjour <&> é" || o["from_me"] != true {
		t.Fatalf("copie : %v", o)
	}
	r := f.de(100)
	if len(r) != 1 {
		t.Fatalf("%d envois", len(r))
	}
	c := r[0].corp
	var contenu map[string]any
	_ = json.Unmarshal(c.octets(4), &contenu)
	if c.s(1) != fil1 || c.u(2) != 1 || c.u(3) != 9007199254740993 || c.s(7) != "BILLET" || c.u(6) != 7 ||
		contenu["text"] != "bonjour <&> é" || contenu["aweType"] != 703.0 || c.m(11).u(1) != 7100000000000000007 {
		t.Fatalf("envoi : %v %v", contenu, c)
	}
	if r[0].env.u(2) != 10009 {
		t.Fatalf("sous-commande : %d", r[0].env.u(2))
	}
	p.react(Cmd{Conv: fil1, ID: "7100000000000000007", Emoji: "👍"})
	s.attendre(t, "message", func(m map[string]any) bool { return objet(m)["reactions"] != nil })
	p.react(Cmd{Conv: fil1, ID: "7100000000000000007", Emoji: "😂"})
	var ops []string
	for _, r := range f.de(705) {
		x := r.corp.m(1).m(6)
		ops = append(ops, fmt.Sprint(x.u(1), x.s(2), x.s(4) == moi))
	}
	if got := strings.Join(ops, " "); got != "0 e:👍 true 1 e:👍 true 0 e:😂 true" && got != "0e:👍true 1e:👍true 0e:😂true" {
		t.Fatalf("réactions : %s", got)
	}
}

func TestEnvoiRefuse(t *testing.T) {
	f := avecFil(t)
	p, s := connecte(t, f)
	f.mu.Lock()
	f.statut = 7193
	f.mu.Unlock()
	p.send(Cmd{Conv: fil1, Text: "x", TmpID: "t2"})
	if e := s.attendre(t, "error", nil); e["where"] != "send" || !strings.Contains(e["text"].(string), "7193") {
		t.Fatal(e)
	}
	if e := s.attendre(t, "sent", nil); e["ok"] != false {
		t.Fatal(e)
	}
	if n := len(f.de(100)); n != 1 {
		t.Fatalf("%d essais : un envoi douteux ne se répète pas", n)
	}
}

func imagePNG(w, h int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)))
	return b.Bytes()
}

func TestEnvoiPhoto(t *testing.T) {
	f := avecFil(t)
	p, s := connecte(t, f)
	chemin := filepath.Join(t.TempDir(), "a.png")
	data := imagePNG(30, 20)
	if err := os.WriteFile(chemin, data, 0o600); err != nil {
		t.Fatal(err)
	}
	p.sendMedia(Cmd{Conv: fil1, Path: chemin, TmpID: "p1", Text: "légende"})
	if e := s.attendre(t, "sent", nil); e["ok"] != true || e["tmp_id"] != "p1" {
		t.Fatalf("%v\n%s", e, s.tout())
	}
	r := f.de(100)
	if len(r) != 2 {
		t.Fatalf("%d messages (photo, puis légende)", len(r))
	}
	c := r[0].corp
	image := c.m(13).m(4).m(1)
	if c.u(6) != 1802 || c.s(14) != "private_image" || image.s(1) != "seau/chiffre" || image.s(6) != cleHex || image.m(5).u(1) != 30 ||
		c.m(17).m(10).u(4) != uint64(len(data)) {
		t.Fatalf("photo : %v", c)
	}
	f.mu.Lock()
	if !bytes.Equal(f.fichiers["envoye"], data) {
		t.Error("le fichier déposé diffère")
	}
	for _, ck := range f.cookies {
		if ck != "" {
			t.Error("un cookie est parti au dépôt")
		}
	}
	f.mu.Unlock()
	// What I just sent is already here.
	o := objet(s.attendre(t, "message", nil))
	a := o["attachments"].([]any)[0].(map[string]any)
	p.download(Cmd{MediaID: a["media_id"].(string)})
	if m := s.attendre(t, "media", nil); m["path"] == nil {
		t.Fatal(m)
	}
	gif := filepath.Join(t.TempDir(), "a.gif")
	_ = os.WriteFile(gif, []byte("GIF89a"), 0o600)
	p.sendMedia(Cmd{Conv: fil1, Path: gif, TmpID: "p2"})
	if e := s.attendre(t, "sent", nil); e["ok"] != false && e["tmp_id"] == "p2" {
		t.Fatal(e)
	}
}

func chiffrer(data []byte) []byte {
	k, _ := hex.DecodeString(cleHex)
	b, _ := aes.NewCipher(k)
	g, _ := cipher.NewGCM(b)
	n := []byte("123456789012")
	return append(n, g.Seal(nil, n, data, nil)...)
}

func rangeePhoto(f *fauxTikTok, fichier string) ecrit {
	return rangee(fil1, "7100000000000000011", depart+1e6, ami, `{"hack":"1"}`).s(21, "private_image").m(24, ecrit{}.s(1, "seau/x").s(3, cleHex).
		m(20, ecrit{}.s(1, "full").s(2, f.ts.URL+"/fichier/"+fichier).u(20, 30).u(21, 20)))
}

func TestPhotoRecueEtAdresseExpiree(t *testing.T) {
	f := avecFil(t)
	data := imagePNG(30, 20)
	f.fichiers["neuve"] = chiffrer(data)
	p, s := connecte(t, f)
	_, gen, _ := p.client()
	cli, _, _ := p.client()
	p.recevoir(p.ctx, gen, cli, []ligne{lue(rangeePhoto(f, "perimee"))}, false)
	o := objet(s.attendre(t, "message", nil))
	a := o["attachments"].([]any)[0].(map[string]any)
	if a["key"] == nil || a["w"] != 30.0 || o["media"] != "photo.jpg" {
		t.Fatalf("pièce : %v", o)
	}
	// The first address has expired: the message is read again.
	f.mu.Lock()
	f.pages[uint64(depart+1e6+1)] = []ecrit{rangeePhoto(f, "neuve")}
	f.mu.Unlock()
	var att Attachment
	b, _ := json.Marshal(a)
	_ = json.Unmarshal(b, &att)
	p.download(Cmd{MediaID: att.MediaID, Key: att.Key})
	m := s.attendre(t, "media", nil)
	lu, err := os.ReadFile(fmt.Sprint(m["path"]))
	if err != nil || !bytes.Equal(lu, data) || !strings.HasSuffix(m["path"].(string), ".png") {
		t.Fatalf("photo : %v %v", m, err)
	}
	if _, err := dechiffrer(append([]byte(nil), chiffrer(data)[:40]...), cleHex); err == nil {
		t.Fatal("une photo abîmée passe")
	}
}

// lz4Litteraux: a valid block without compression.
func lz4Litteraux(b []byte) []byte {
	if len(b) < 15 {
		return append([]byte{byte(len(b) << 4)}, b...)
	}
	r := []byte{0xf0}
	n := len(b) - 15
	for ; n >= 255; n -= 255 {
		r = append(r, 255)
	}
	return append(append(r, byte(n)), b...)
}

func trameDirecte(typ int, corps ecrit, lz4 bool) []byte {
	env := []byte(ecrit{}.u(1, uint64(typ)).m(6, ecrit{}.m(typ, corps)))
	e := ecrit{}.u(1, 1)
	if lz4 {
		return e.s(6, "__lz4").m(8, lz4Litteraux(env))
	}
	return e.s(6, "").m(8, env)
}

func TestDirect(t *testing.T) {
	f := avecFil(t)
	p, s := connecte(t, f)
	msg := rangee("", "7100000000000000020", depart+9e6, ami, texteJSON("en direct"))
	f.trames <- trameDirecte(500, ecrit{}.s(2, fil1).m(5, msg), true)
	o := objet(s.attendre(t, "message", nil))
	if o["text"] != "en direct" || o["conv"] != fil1 || o["from_me"] != false {
		t.Fatal(o)
	}
	if c := objet(s.attendre(t, "conversation", nil)); c["unread"] != true || c["preview"] != "en direct" {
		t.Fatal(c)
	}
	f.trames <- trameDirecte(510, ecrit{}.u(1, nombre(ami)).s(2, fil1), false)
	if e := s.attendre(t, "typing", nil); e["name"] != "Nom 42" {
		t.Fatal(e)
	}
	// A reaction: numbers beyond 2^53, kept exactly.
	f.trames <- trameDirecte(500, ecrit{}.s(2, fil1).m(5, rangee("", "7100000000000000021", depart+10e6, ami, "{}", "s:property_modify",
		`{"UserId":`+ami+`,"ServerMessageId":7100000000000000020,"Modifys":[{"Op":0,"Key":"e:🔥"},{"Op":0,"Key":"e:fire"}]}`)), false)
	o = objet(s.attendre(t, "message", nil))
	if r := o["reactions"].([]any); len(r) != 1 || r[0].(map[string]any)["actor"] != ami {
		t.Fatal(o)
	}
	// The same one again through the feed, as the message's state: nothing new.
	e42 := func(emoji string) ecrit {
		return ecrit{}.s(1, "e:"+emoji).m(2, ecrit{}.m(1, ecrit{}.u(1, nombre(ami))))
	}
	etatDe := func(id string, rang int64, reactions ...string) ligne {
		e := ecrit{}.s(1, fil1).u(3, nombre(id)).u(6, typeEtatMessage).u(7, nombre(ami)).u(10, uint64(rang/1000)).
			kv(9, "s:server_message_id", "7100000000000000020")
		for _, r := range reactions {
			e = e.m(15, e42(r))
		}
		return lue(e)
	}
	applique := func(l ligne) (Message, bool) {
		p.mu.Lock()
		defer p.mu.Unlock()
		return p.appliquerLigne(l, false)
	}
	if m, chg := applique(etatDe("7100000000000000031", depart+12e6, "🔥", "fire")); chg {
		t.Fatalf("annoncée deux fois : %+v", m)
	}
	if m, chg := applique(etatDe("7100000000000000032", depart+13e6, "❤️")); !chg || len(m.Reactions) != 1 || m.Reactions[0].Emoji != "❤️" {
		t.Fatalf("remplacée : %+v", m)
	}
	if m, chg := applique(etatDe("7100000000000000033", depart+14e6)); !chg || len(m.Reactions) != 0 {
		t.Fatalf("retirée : %+v", m)
	}
	p.mu.Lock()
	if c := p.convs[fil1]; c.Preview != "en direct" || c.LastID != "7100000000000000020" {
		t.Errorf("une réaction a pris la place du dernier message : %+v", c)
	}
	p.mu.Unlock()
	// Removed for everyone.
	f.trames <- trameDirecte(500, ecrit{}.s(2, fil1).m(5, rangee("", "7100000000000000022", depart+11e6, ami, "{}", "s:recall_uid", ami, "s:server_message_id", "7100000000000000020")), false)
	if o = objet(s.attendre(t, "message", nil)); o["system"] != "deleted" || o["id"] != "7100000000000000020" {
		t.Fatal(o)
	}
	// My message, read by the other.
	p.send(Cmd{Conv: fil1, Text: "lis-moi", TmpID: "t9"})
	s.attendre(t, "sent", nil)
	f.trames <- trameDirecte(501, ecrit{}.s(1, fil1).u(5, nombre(ami)).u(6, 7700000000000000009), false)
	s.attendre(t, "message", func(m map[string]any) bool { return objet(m)["status"] == "OUTGOING_READ" })
	// Unreadable frames do no harm.
	p.trame(p.ctx, 0, nil, []byte{0xff, 0xff})
	p.trame(p.ctx, 0, nil, ecrit{}.s(6, "__lz4").m(8, ecrit{0xff, 0xff}))
}

func TestLuSeulementSurCommande(t *testing.T) {
	f := avecFil(t)
	p, s := connecte(t, f)
	p.listConversations(false, 0)
	p.markRead(Cmd{Conv: fil1})
	if c := objet(s.attendre(t, "conversation", nil)); c["unread"] != false {
		t.Fatal(c)
	}
	p.markRead(Cmd{Conv: fil1}) // already read: nothing is sent
	r := f.de(604)
	if len(r) != 1 || r[0].corp.s(1) != fil1 || r[0].corp.u(4) != uint64(depart) {
		t.Fatalf("lu : %v", r)
	}
}

func TestLectureSeule(t *testing.T) {
	t.Setenv("JASETTE_TIKTOK_LECTURE_SEULE", "1")
	f := avecFil(t)
	p, s := connecte(t, f)
	p.send(Cmd{Conv: fil1, Text: "non", TmpID: "t1"})
	if e := s.attendre(t, "sent", nil); e["ok"] != false {
		t.Fatal(e)
	}
	p.react(Cmd{Conv: fil1, ID: "7100000000000000007", Emoji: "👍"})
	p.markRead(Cmd{Conv: fil1})
	if len(f.de(100))+len(f.de(705))+len(f.de(604)) != 0 {
		t.Fatal("le mode lecture seule a écrit chez TikTok")
	}
}

// Without the socket, the list read again brings the new messages.
func TestSondage(t *testing.T) {
	f := avecFil(t)
	p, s := connecte(t, f)
	cli, gen, _ := p.client()
	f.mu.Lock()
	f.filMsgs = []ecrit{rangee(fil1, "7100000000000000030", depart+20e6, ami, texteJSON("par la liste"))}
	f.mu.Unlock()
	if !p.sonder(p.ctx, gen, cli) {
		t.Fatal("session perdue")
	}
	if o := objet(s.attendre(t, "message", nil)); o["text"] != "par la liste" {
		t.Fatal(o)
	}
}

func TestReprise(t *testing.T) {
	f := avecFil(t)
	p, _ := connecte(t, f)
	p.shutdown()
	var fc fichierConvs
	b, err := os.ReadFile(convsPath())
	if err != nil || json.Unmarshal(b, &fc) != nil || fc.Convs[fil1] == nil || fc.Fil[0] == 0 {
		t.Fatalf("convs.json : %v %s", err, b)
	}
	if bytes.Contains(b, []byte(secretT)) {
		t.Fatal("un cookie dans convs.json")
	}
	s := &sortie{}
	outMu.Lock()
	out = json.NewEncoder(s)
	outMu.Unlock()
	p.start()
	s.attendre(t, "state", etat("connecting"))
	s.attendre(t, "account", nil)
	s.attendre(t, "state", etat("ready"))
	p.unpair()
	s.attendre(t, "state", etat("unpaired"))
	if _, err := os.Stat(sessionPath()); err == nil {
		t.Fatal("session.json est resté")
	}
}

func TestConvertir(t *testing.T) {
	noms := func(string) string { return "Bob" }
	for nom, c := range map[string]struct{ l, texte string }{
		"texte":        {`{"aweType":0,"text":"a"}`, "a"},
		"json en json": {`"{\"aweType\":700,\"text\":\"b\"}"`, "b"},
		"tiktok":       {`{"aweType":800,"itemId":"7512345678901234567","content_title":"Un titre"}`, "🎬 Un titre\nhttps://www.tiktok.com/@/video/7512345678901234567"},
		"profil":       {`{"name":"Un nom","desc":"un.pseudo_1","secUID":"MS4w","uid":"42"}`, "👤 Un nom\nhttps://www.tiktok.com/@un.pseudo_1"},
		"inconnu":      {`{"aweType":9999}`, nonPris},
		"illisible":    {`\x00`, nonPris},
		"autocollant":  {`{"aweType":500}`, "Autocollant"},
	} {
		if m := convertir(lue(rangee(fil1, "5", depart, ami, c.l)), moi, noms); m.Text != c.texte || m.Sender != "Bob" {
			t.Errorf("%s : %q (%q)", nom, m.Text, m.Sender)
		}
	}
	v := convertir(lue(rangee(fil1, "5", depart, ami, `{"hack":"1"}`).s(21, "private_video").
		m(24, ecrit{}.m(20, ecrit{}.s(1, "cover").s(2, "https://a/c.jpg")).m(20, ecrit{}.s(1, "play").s(2, "https://a/v.mp4").u(20, 9).u(21, 16)))), moi, noms)
	if len(v.Attachments) != 1 || v.Attachments[0].Mime != "video/mp4" || !strings.Contains(string(v.Attachments[0].Key), "v.mp4") || apercu(v) != "🎬 Vidéo" {
		t.Errorf("vidéo : %+v", v)
	}
	if s, id, _ := lue(rangee(fil1, "5", depart, moi, `{"command_type":2,"message_id":7100000000000000020}`)).sens(); s != ligneRetrait || id != "7100000000000000020" {
		t.Errorf("supprimé pour moi : %v %s", s, id)
	}
}

// Notices, placeholders and commands aren't messages; an unknown type that
// could be one still shows.
func TestTypesSansMessage(t *testing.T) {
	for typ, veut := range map[uint64]sorteLigne{
		1: ligneIgnoree, 15: ligneIgnoree, 50000: ligneIgnoree, 50020: ligneIgnoree, 100001: ligneIgnoree, 100002: ligneIgnoree,
		typeEtatMessage: ligneIgnoree, // without the message it's about
		7:               ligneMessage, 8: ligneMessage, 25: ligneMessage, 1813: ligneMessage, 1999: ligneMessage,
	} {
		if s, _, _ := lue(rangee(fil1, "5", depart, ami, `{}`).u(6, typ)).sens(); s != veut {
			t.Errorf("type %d : %v", typ, s)
		}
	}
}

// An old « unsupported message » preview left by a reaction is forgotten; a
// voice message's stays.
func TestApercusOublies(t *testing.T) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	if err := os.MkdirAll(ttDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	b := jsonTexte(map[string]any{"convs": map[string]any{
		"a": map[string]any{"id": "a", "time": 5, "rang": 9, "unread": true, "preview": nonPris, "last_id": "7"},
		"b": map[string]any{"id": "b", "time": 5, "rang": 9, "unread": true, "preview": "🎤 Message vocal\n" + nonPris, "last_id": "8"},
	}})
	if err := os.WriteFile(convsPath(), []byte(b), 0o600); err != nil {
		t.Fatal(err)
	}
	p := newPont(t.Context())
	p.chargerConvs()
	if c := p.convs["a"]; c == nil || c.Preview != "" || c.LastID != "" || c.Unread || c.Rang != 0 || c.Time != 5 {
		t.Errorf("a : %+v", c)
	}
	if c := p.convs["b"]; c == nil || c.LastID != "8" || !c.Unread {
		t.Errorf("b : %+v", c)
	}
}

func TestLZ4(t *testing.T) {
	// « abcd » then a copy of 12 bytes, 4 back (it overlaps), then « e ».
	b, err := lz4Bloc([]byte{0x48, 'a', 'b', 'c', 'd', 4, 0, 0x10, 'e'}, 100)
	if err != nil || string(b) != "abcdabcdabcdabcde" {
		t.Fatalf("%q %v", b, err)
	}
	long := bytes.Repeat([]byte("x"), 700)
	if b, err := lz4Bloc(lz4Litteraux(long), 1000); err != nil || !bytes.Equal(b, long) {
		t.Fatal(err)
	}
	for _, mauvais := range [][]byte{{0x48, 'a'}, {0x40, 'a', 'b', 'c', 'd', 9, 0}, {0xf0, 255}, {0x10, 'a', 0, 0, 0}} {
		if _, err := lz4Bloc(mauvais, 100); err == nil {
			t.Errorf("accepté : %v", mauvais)
		}
	}
	if _, err := lz4Bloc(lz4Litteraux(long), 100); err == nil {
		t.Error("la limite ne joue pas")
	}
}

func TestHotes(t *testing.T) {
	for u, ok := range map[string]bool{
		"https://p16-sg.tiktokcdn.com/a.jpg": true, "https://v16-webapp.tiktok.com/v": true, "https://p19.ibyteimg.com/x": true,
		"http://p16-sg.tiktokcdn.com/a.jpg": false, "https://tiktokcdn.com.mechant.example/a": false, "https://xtiktokcdn.com/a": false,
		"https://a@p16.tiktokcdn.com/": false, "https://p16.tiktokcdn.com:8443/": false, "file:///etc/passwd": false, "https://127.0.0.1/": false,
	} {
		if hoteSur(u) != ok {
			t.Errorf("%s : %v", u, !ok)
		}
	}
}

func TestCookiesValides(t *testing.T) {
	c, f := cookiesValides(map[string]string{
		"sessionid": " a ", "mau vais": "x", "inj": "a; b=c", "store-country-code": "fr", "jasette_wid": "12ab", "jasette_fuseau": "../../etc", "jasette_autre": "x",
	})
	if len(c) != 2 || c["sessionid"] != "a" || f.Wid != "" || f.Fuseau != "" || f.Region != "FR" {
		t.Fatalf("%v %+v", c, f)
	}
}
