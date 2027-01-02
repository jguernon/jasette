package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// mcBanc: a multiplexer whose accounts are played by the test.
type mcBanc struct {
	t       *testing.T
	m       *mcMulti
	ecrit   io.WriteCloser
	mu      sync.Mutex
	sorties []map[string]any
	recues  map[string][]map[string]any  // commands received, per account
	voix    map[string]func(line string) // makes an extra account speak
	fins    map[string]bool
}

func (b *mcBanc) Write(l []byte) (int, error) {
	for _, x := range bytes.Split(bytes.TrimSpace(l), []byte("\n")) {
		var o map[string]any
		if json.Unmarshal(x, &o) == nil {
			b.mu.Lock()
			b.sorties = append(b.sorties, o)
			b.mu.Unlock()
		}
	}
	return len(l), nil
}

func (b *mcBanc) suivre(id string, r io.Reader) {
	lu := bufio.NewScanner(r)
	for lu.Scan() {
		var o map[string]any
		_ = json.Unmarshal(lu.Bytes(), &o)
		b.mu.Lock()
		b.recues[id] = append(b.recues[id], o)
		b.mu.Unlock()
	}
}

func mcBancNeuf(t *testing.T, data string) *mcBanc {
	b := &mcBanc{t: t, recues: map[string][]map[string]any{}, voix: map[string]func(string){}, fins: map[string]bool{}}
	b.m = mcNouvelle("essai", data, filepath.Join(data, "media"), b)
	b.m.lancer = func(m *mcMulti, id string) (*mcProcessus, error) {
		d, _ := m.dossiersDe(id)
		_ = os.MkdirAll(d, 0o700)
		er, ew := io.Pipe()
		sr, sw := io.Pipe()
		fini := make(chan struct{})
		go func() {
			b.suivre(id, er)
			_ = sw.Close()
			b.mu.Lock()
			b.fins[id] = true
			b.mu.Unlock()
			close(fini)
		}()
		b.mu.Lock()
		b.voix[id] = func(l string) { _, _ = sw.Write([]byte(l + "\n")) }
		b.mu.Unlock()
		return &mcProcessus{entree: ew, sortie: sr, fin: func() error { <-fini; return nil }, tuer: func() {}}, nil
	}
	r, w := io.Pipe()
	b.ecrit = w
	lecture := b.m.demarrer(r)
	go b.suivre("1", lecture)
	t.Cleanup(func() { _ = w.Close() })
	return b
}

func (b *mcBanc) dire(id, l string) {
	if id == "1" {
		_, _ = mcEcrivain{b.m}.Write([]byte(l + "\n"))
		return
	}
	var v func(string)
	b.attendre("le compte "+id+" démarre", func() bool { v = b.voix[id]; return v != nil })
	v(l)
}

func (b *mcBanc) cmd(l string) { _, _ = b.ecrit.Write([]byte(l + "\n")) }

func (b *mcBanc) attendre(quoi string, f func() bool) {
	b.t.Helper()
	for fin := time.Now().Add(5 * time.Second); time.Now().Before(fin); time.Sleep(2 * time.Millisecond) {
		b.mu.Lock()
		ok := f()
		b.mu.Unlock()
		if ok {
			return
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	s, _ := json.Marshal(b.sorties)
	r, _ := json.Marshal(b.recues)
	b.t.Fatalf("jamais arrivé : %s\nsorties %s\nreçues %s", quoi, s, r)
}

// vu: an event (or a command to account id) that has these fields, as JSON.
func mcContient(o map[string]any, voulu string) bool {
	var v map[string]any
	if err := json.Unmarshal([]byte(voulu), &v); err != nil {
		panic(voulu)
	}
	for k, x := range v {
		a, _ := json.Marshal(x)
		c, _ := json.Marshal(o[k])
		if !bytes.Equal(a, c) {
			return false
		}
	}
	return true
}

func (b *mcBanc) sort(voulu string) {
	b.t.Helper()
	b.attendre("événement "+voulu, func() bool {
		for _, o := range b.sorties {
			if mcContient(o, voulu) {
				return true
			}
		}
		return false
	})
}

func (b *mcBanc) recoit(id, voulu string) {
	b.t.Helper()
	b.attendre("compte "+id+" reçoit "+voulu, func() bool {
		for _, o := range b.recues[id] {
			if mcContient(o, voulu) {
				return true
			}
		}
		return false
	})
}

func (b *mcBanc) oublier() {
	b.mu.Lock()
	b.sorties, b.recues = nil, map[string][]map[string]any{}
	b.mu.Unlock()
}

func (b *mcBanc) ids(dernier string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := len(b.sorties) - 1; i >= 0; i-- {
		if b.sorties[i]["ev"] == dernier {
			r := []string{}
			for _, x := range mcObjets(b.sorties[i]["items"]) {
				r = append(r, mcTexte(x, "id"))
			}
			return r
		}
	}
	return nil
}

const mcListe1 = `{"ev":"conversations","items":[{"id":"!a:un","name":"A","time":10,"parent":"hs:un"},{"id":"!b:un","name":"B","time":5}]}`

func TestComptesUnSeul(t *testing.T) {
	d := t.TempDir()
	b := mcBancNeuf(t, d)
	b.sort(`{"ev":"comptes","items":[]}`)
	for _, l := range []string{`{"ev":"state","state":"connecting"}`, `{"ev":"state","state":"ready"}`,
		`{"ev":"account","name":"Zoé","address":"@zoe:un"}`, mcListe1,
		`{"ev":"message","item":{"id":"$1","conv":"!a:un","time":1765000000123}}`} {
		b.dire("1", l)
		b.sort(l)
	}
	b.cmd(`{"cmd":"send","conv":"!a:un","text":"2~allo"}`)
	b.recoit("1", `{"cmd":"send","conv":"!a:un","text":"2~allo"}`)
	b.cmd(`{"cmd":"search","text":"bob"}`)
	b.recoit("1", `{"cmd":"search","text":"bob"}`)
	b.dire("1", `{"ev":"search","query":"bob","items":[{"id":"@bob:un"}]}`)
	b.sort(`{"ev":"search","items":[{"id":"@bob:un"}]}`)
	if _, err := os.Stat(filepath.Join(d, "comptes")); err == nil {
		t.Fatal("un seul compte : aucun dossier de plus")
	}
	b.cmd(`{"cmd":"unpair"}`)
	b.recoit("1", `{"cmd":"unpair"}`)
	b.dire("1", `{"ev":"state","state":"unpaired"}`)
	b.sort(`{"ev":"state","state":"unpaired"}`)
}

func mcDeux(t *testing.T, d string) *mcBanc {
	b := mcBancNeuf(t, d)
	b.dire("1", `{"ev":"state","state":"ready"}`)
	b.dire("1", `{"ev":"account","name":"Zoé","address":"@zoe:un"}`)
	b.dire("1", mcListe1)
	b.cmd(`{"cmd":"login","server":"deux","user":"zed","password":"x","compte":"nouveau"}`)
	b.recoit("2", `{"cmd":"login","server":"deux","user":"zed","password":"x"}`)
	b.dire("2", `{"ev":"state","state":"pairing"}`)
	b.dire("2", `{"ev":"paired"}`)
	b.sort(`{"ev":"paired","compte":"2"}`)
	b.dire("2", `{"ev":"account","name":"Zed","address":"@zed:deux"}`)
	b.dire("2", `{"ev":"state","state":"ready"}`)
	b.dire("2", `{"ev":"conversations","items":[{"id":"!c:deux","name":"C","time":7,"parent":"hs:deux"}]}`)
	b.sort(`{"ev":"comptes","items":[{"id":"1","name":"Zoé","address":"@zoe:un","state":"ready"},{"id":"2","name":"Zed","address":"@zed:deux","state":"ready"}]}`)
	b.sort(`{"ev":"conversations","items":[{"id":"!a:un","name":"A","time":10,"parent":"hs:un","account":"un"},{"id":"2~!c:deux","name":"C","time":7,"parent":"2~hs:deux","account":"deux"},{"id":"!b:un","name":"B","time":5,"account":"un"}]}`)
	return b
}

func TestComptesDeux(t *testing.T) {
	d := t.TempDir()
	b := mcDeux(t, d)
	// The service never stopped being ready while the second one signed in.
	b.mu.Lock()
	for _, o := range b.sorties {
		if o["ev"] == "state" && o["state"] != "ready" {
			t.Errorf("état %v", o["state"])
		}
	}
	b.mu.Unlock()
	b.oublier()
	// Commands find their account, ids come back as they left.
	b.cmd(`{"cmd":"send","conv":"2~!c:deux","text":"allo","tmp_id":"t1"}`)
	b.recoit("2", `{"cmd":"send","conv":"!c:deux","text":"allo","tmp_id":"t1"}`)
	b.dire("2", `{"ev":"sent","conv":"!c:deux","tmp_id":"t1","ok":true}`)
	b.sort(`{"ev":"sent","conv":"2~!c:deux","tmp_id":"t1","ok":true}`)
	b.dire("2", `{"ev":"messages","conv":"!c:deux","items":[{"id":"$9","conv":"!c:deux","time":1765000000123,"attachments":[{"media_id":"mxc://deux/x"}]}]}`)
	b.sort(`{"ev":"messages","conv":"2~!c:deux","items":[{"id":"$9","conv":"2~!c:deux","time":1765000000123,"attachments":[{"media_id":"2~mxc://deux/x"}]}]}`)
	b.cmd(`{"cmd":"download","media_id":"2~mxc://deux/x"}`)
	b.recoit("2", `{"cmd":"download","media_id":"mxc://deux/x"}`)
	b.dire("2", `{"ev":"media","media_id":"mxc://deux/x","path":"/m/x.jpg"}`)
	b.sort(`{"ev":"media","media_id":"2~mxc://deux/x","path":"/m/x.jpg"}`)
	// One search, both answers.
	b.cmd(`{"cmd":"search","text":"bob"}`)
	b.recoit("1", `{"cmd":"search","text":"bob"}`)
	b.recoit("2", `{"cmd":"search","text":"bob"}`)
	b.dire("1", `{"ev":"search","query":"bob","items":[{"id":"@bob:un"}]}`)
	b.dire("2", `{"ev":"search","query":"bob","items":[{"id":"@bob:un"}]}`)
	b.sort(`{"ev":"search","query":"bob","items":[{"id":"@bob:un","account":"un"},{"id":"2~@bob:un","account":"deux"}]}`)
	b.cmd(`{"cmd":"new","number":"2~@bob:un"}`)
	b.recoit("2", `{"cmd":"new","number":"@bob:un"}`)
	b.cmd(`{"cmd":"new","number":"@bob:un"}`)
	b.recoit("1", `{"cmd":"new","number":"@bob:un"}`)
	b.cmd(`{"cmd":"create_group","members":["2~a","2~b"]}`)
	b.recoit("2", `{"cmd":"create_group","members":["a","b"]}`)
	b.cmd(`{"cmd":"create_group","members":["a","2~b"]}`)
	b.sort(`{"ev":"error","where":"create_group","code":"comptes_melanges"}`)
	// A directory of rooms.
	b.cmd(`{"cmd":"chercher_salons","server":"2~deux","req":"r1"}`)
	b.recoit("2", `{"cmd":"chercher_salons","server":"deux","req":"r1"}`)
	b.dire("2", `{"ev":"salons","req":"r1","server":"deux","items":[{"id":"!s:deux","parent":"hs:deux"}]}`)
	b.sort(`{"ev":"salons","req":"r1","server":"2~deux","items":[{"id":"2~!s:deux","parent":"2~hs:deux"}]}`)
	// One account down: the service still works.
	b.dire("1", `{"ev":"state","state":"reconnecting"}`)
	b.sort(`{"ev":"comptes","items":[{"id":"1","name":"Zoé","address":"@zoe:un","state":"reconnecting"},{"id":"2","name":"Zed","address":"@zed:deux","state":"ready"}]}`)
	b.dire("2", `{"ev":"state","state":"reconnecting"}`)
	b.sort(`{"ev":"state","state":"reconnecting"}`)
	// The recovery key goes to the one that needs it.
	b.dire("2", `{"ev":"chiffrement","needs_key":true}`)
	b.sort(`{"ev":"chiffrement","needs_key":true}`)
	b.cmd(`{"cmd":"cle_recuperation","key":"EsT"}`)
	b.recoit("2", `{"cmd":"cle_recuperation","key":"EsT"}`)
}

func TestComptesRetraitEtRetour(t *testing.T) {
	d := t.TempDir()
	b := mcDeux(t, d)
	// The second account emits the merged list before persisting it.
	// Wait for recu to finish that same critical section before restarting.
	b.m.mu.Lock()
	b.m.mu.Unlock()
	_ = b.ecrit.Close()
	// Restarted: both are there, the list whole as soon as one answers.
	b = mcBancNeuf(t, d)
	b.sort(`{"ev":"comptes","items":[{"id":"1","name":"Zoé","address":"@zoe:un","state":"unpaired"},{"id":"2","name":"Zed","address":"@zed:deux","state":"connecting"}]}`)
	b.dire("1", `{"ev":"state","state":"ready"}`)
	b.dire("1", mcListe1)
	if g := strings.Join(b.ids("conversations"), " "); g != "!a:un 2~!c:deux !b:un" {
		t.Fatalf("liste %q", g)
	}
	b.dire("2", `{"ev":"state","state":"ready"}`)
	b.oublier()
	// The same account twice is refused.
	b.cmd(`{"cmd":"login","user":"zed","compte":"nouveau"}`)
	b.recoit("3", `{"cmd":"login","user":"zed"}`)
	b.dire("3", `{"ev":"paired"}`)
	b.dire("3", `{"ev":"account","name":"Zed","address":"@zed:deux"}`)
	b.sort(`{"ev":"error","where":"login","code":"deja_connecte"}`)
	b.recoit("3", `{"cmd":"unpair"}`)
	b.dire("3", `{"ev":"state","state":"unpaired"}`)
	b.attendre("le 3 s'arrête", func() bool { return b.fins["3"] })
	// Removing the first keeps the second, and the ids don't move.
	b.cmd(`{"cmd":"unpair","compte":"1"}`)
	b.recoit("1", `{"cmd":"unpair"}`)
	b.dire("1", `{"ev":"state","state":"unpaired"}`)
	b.sort(`{"ev":"deleted","conv":"!a:un"}`)
	b.sort(`{"ev":"conversations","items":[{"id":"2~!c:deux","name":"C","time":7,"parent":"2~hs:deux"}]}`)
	b.cmd(`{"cmd":"new","number":"@x:y"}`)
	b.recoit("2", `{"cmd":"new","number":"@x:y"}`)
	// Then the second: its folder goes, nothing else.
	dossier := filepath.Join(d, "comptes", "essai", "2")
	if _, err := os.Stat(dossier); err != nil {
		t.Fatal(err)
	}
	b.cmd(`{"cmd":"unpair","compte":"2"}`)
	b.recoit("2", `{"cmd":"unpair"}`)
	b.dire("2", `{"ev":"state","state":"unpaired"}`)
	b.sort(`{"ev":"state","state":"unpaired"}`)
	b.attendre("dossier effacé", func() bool { _, err := os.Stat(dossier); return os.IsNotExist(err) })
}

func TestComptesSessionPerdue(t *testing.T) {
	b := mcDeux(t, t.TempDir())
	b.oublier()
	// Its server revoked the session: it stays in the list, to sign in again.
	b.dire("2", `{"ev":"state","state":"unpaired"}`)
	b.sort(`{"ev":"comptes","items":[{"id":"1","name":"Zoé","address":"@zoe:un","state":"ready"},{"id":"2","name":"Zed","address":"@zed:deux","state":"unpaired"}]}`)
	b.cmd(`{"cmd":"login","user":"zed","compte":"2"}`)
	b.recoit("2", `{"cmd":"login","user":"zed"}`)
	b.cmd(`{"cmd":"unpair","compte":"9"}`)
	b.sort(`{"ev":"error","code":"compte_inconnu"}`)
}

// A first account that can't reach its server is still an account: adding one
// never takes its place.
func TestComptesPremierHorsLigne(t *testing.T) {
	b := mcBancNeuf(t, t.TempDir())
	b.dire("1", `{"ev":"state","state":"connecting"}`)
	b.cmd(`{"cmd":"login","user":"zed","compte":"nouveau"}`)
	b.recoit("2", `{"cmd":"login","user":"zed"}`)
}

func TestEtiquettes(t *testing.T) {
	m := &mcMulti{}
	for _, a := range []string{"@zoe:un.org", "@bob@deux.social", "eve@x.org · chat.x.org", "ana@un.org", "ana@trois.org", "leo@trois.org"} {
		m.comptes = append(m.comptes, &mcCompte{connu: true, adresse: a})
	}
	var l []string
	for _, c := range m.comptes {
		l = append(l, m.etiquette(c))
	}
	if s := strings.Join(l, ","); s != "@zoe,deux.social,chat.x.org,ana@un.org,ana@trois.org,leo" {
		t.Fatal(s)
	}
}

func TestMessengerDeuxProfils(t *testing.T) {
	d := t.TempDir()
	t.Setenv("JASETTE_DATA", d)
	b := mcBancNeuf(t, d)
	b.m.mu.Lock()
	b.m.service = "messenger"
	b.m.mu.Unlock()
	b.sort(`{"ev":"comptes","items":[]}`)
	b.dire("1", `{"ev":"account","id":"51","name":"Alex","email":""}`)
	b.dire("1", `{"ev":"state","state":"ready"}`)
	b.cmd(`{"cmd":"login","compte":"nouveau","cookies":{"c_user":"51"}}`)
	b.sort(`{"ev":"error","where":"login","text":"Ce compte Messenger est déjà connecté."}`)
	b.cmd(`{"cmd":"login","compte":"nouveau","cookies":{"c_user":"52"}}`)
	b.recoit("2", `{"cmd":"login","cookies":{"c_user":"52"}}`)
	b.cmd(`{"cmd":"login","compte":"nouveau","cookies":{"c_user":"52"}}`)
	b.sort(`{"ev":"error","where":"login","text":"Une connexion Messenger est déjà en cours."}`)
	b.dire("2", `{"ev":"paired"}`)
	b.dire("2", `{"ev":"account","id":"52","name":"Sam","email":""}`)
	b.dire("2", `{"ev":"state","state":"ready"}`)
	b.sort(`{"ev":"comptes","items":[{"id":"1","name":"Alex","address":"","state":"ready"},{"id":"2","name":"Sam","address":"","state":"ready"}]}`)
	b.dire("2", `{"ev":"history_pin","needed":true}`)
	b.sort(`{"ev":"history_pin","compte":"2","needed":true}`)
	b.cmd(`{"cmd":"history_pin","compte":"2","declined":true}`)
	b.recoit("2", `{"cmd":"history_pin","declined":true}`)
	b.cmd(`{"cmd":"create_group","members":["42","2~43"]}`)
	b.sort(`{"ev":"error","code":"comptes_melanges","where":"create_group"}`)
	b.cmd(`{"cmd":"create_group","members":["2~42","2~43"]}`)
	b.recoit("2", `{"cmd":"create_group","members":["42","43"]}`)
	b.cmd(`{"cmd":"new","number":"2~42"}`)
	b.recoit("2", `{"cmd":"new","number":"42"}`)
	b.cmd(`{"cmd":"send","conv":"3~42","text":"refus"}`)
	b.sort(`{"ev":"error","where":"send","code":"comptes_melanges"}`)
	b.cmd(`{"cmd":"send","conv":"2~42","text":"deux"}`)
	b.recoit("2", `{"cmd":"send","conv":"42","text":"deux"}`)
	b.cmd(`{"cmd":"send","conv":"42","text":"un"}`)
	b.recoit("1", `{"cmd":"send","conv":"42","text":"un"}`)
	b.mu.Lock()
	for _, o := range b.sorties {
		if o["ev"] == "paired" {
			t.Error("l’ajout du profil réinitialiserait le service entier")
		}
	}
	if len(b.recues["1"]) != 1 || len(b.recues["2"]) != 5 {
		t.Errorf("mauvais routage: %v", b.recues)
	}
	b.mu.Unlock()
	b.cmd(`{"cmd":"read","conv":"2~42","msg":"mid.b"}`)
	b.recoit("2", `{"cmd":"read","conv":"42","msg":"mid.b"}`)
	b.cmd(`{"cmd":"search","text":"test"}`)
	b.recoit("2", `{"cmd":"search","text":"test"}`)
	for _, id := range []string{"1", "2"} {
		b.dire(id, `{"ev":"search","query":"test","items":[{"id":"42"}]}`)
	}
	b.sort(`{"ev":"search","query":"test","items":[{"id":"42","account":"Alex"},{"id":"2~42","account":"Sam"}]}`)
	b.cmd(`{"cmd":"unpair"}`)
	b.sort(`{"ev":"error","where":"unpair"}`)

	reprise := mcNouvelle("messenger", d, filepath.Join(d, "media"), io.Discard)
	if len(reprise.comptes) != 2 || reprise.comptes[0].profil != "51" || reprise.comptes[1].profil != "52" || reprise.comptes[1].id != "2" || reprise.suivant != 3 {
		t.Fatal("numéros instables après redémarrage")
	}
}
