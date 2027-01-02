package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"sync"
	"testing"
	"time"
)

// mcBanc: a multiplexer whose accounts are played by the test.
type mcBanc struct {
	t *testing.T
	m *mcMulti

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

func mcBancNeuf(t *testing.T, data, svc string) *mcBanc {
	b := &mcBanc{t: t, recues: map[string][]map[string]any{}, voix: map[string]func(string){}, fins: map[string]bool{}}
	b.m = mcNouvelle(svc, data, filepath.Join(data, "media"), b)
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
	t.Cleanup(func() {
		b.m.mu.Lock()
		extra := b.m.comptes[1:]
		b.m.comptes = b.m.comptes[:1]
		for _, c := range extra {
			close(c.fin)
		}
		b.m.mu.Unlock()
		for _, c := range extra {
			<-c.mort
		}
	})
	b.m.direComptes()
	return b
}

func (b *mcBanc) dire(id, l string) {
	if id == "1" {
		b.m.recu(b.m.premier, []byte(l))
		return
	}
	var v func(string)
	b.attendre("le compte "+id+" démarre", func() bool { v = b.voix[id]; return v != nil })
	v(l)
}

func (b *mcBanc) cmd(l string) {
	b.m.commande([]byte(l))
	for len(b.m.premier.envoi) > 0 {
		var o map[string]any
		_ = json.Unmarshal(<-b.m.premier.envoi, &o)
		b.mu.Lock()
		b.recues["1"] = append(b.recues["1"], o)
		b.mu.Unlock()
	}
}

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

func TestServicePlusieursComptes(t *testing.T) {
	for _, svc := range []string{"instagram", "threads", "reddit", "linkedin", "tiktok", "x", "bluesky", "discord", "groupme", "slack", "whatsapp", "signal", "telegram"} {
		t.Run(svc, func(t *testing.T) {
			if !mcSupporte(svc) {
				t.Fatal("service absent")
			}
			d := t.TempDir()
			b := mcBancNeuf(t, d, svc)
			b.dire("1", `{"ev":"account","id":"51","name":"Alex"}`)
			b.dire("1", `{"ev":"state","state":"ready"}`)
			b.dire("1", `{"ev":"conversations","items":[{"id":"42","time":10}]}`)
			switch svc {
			case "signal", "whatsapp", "discord":
				b.cmd(`{"cmd":"pair","compte":"nouveau"}`)
				b.recoit("2", `{"cmd":"pair"}`)
				b.dire("2", `{"ev":"qr","data":"test"}`)
				b.sort(`{"ev":"qr","data":"test","compte":"2"}`)
			case "telegram":
				b.cmd(`{"cmd":"login","number":"+15550111","compte":"nouveau"}`)
				b.recoit("2", `{"cmd":"login","number":"+15550111"}`)
				b.cmd(`{"cmd":"login_code","compte":"nouveau","code":"test"}`)
				b.recoit("2", `{"cmd":"login_code","code":"test"}`)
			default:
				b.cmd(`{"cmd":"login","compte":"nouveau","cookies":{"ds_user_id":"52"}}`)
				b.recoit("2", `{"cmd":"login","cookies":{"ds_user_id":"52"}}`)
			}
			b.dire("2", `{"ev":"paired"}`)
			b.dire("2", `{"ev":"account","id":"52","name":"Sam"}`)
			b.dire("2", `{"ev":"state","state":"ready"}`)
			b.dire("2", `{"ev":"conversations","items":[{"id":"42","time":12}]}`)
			b.sort(`{"ev":"comptes","items":[{"id":"1","name":"Alex","address":"","state":"ready"},{"id":"2","name":"Sam","address":"","state":"ready"}]}`)
			b.sort(`{"ev":"conversations","items":[{"id":"2~42","account":"Sam","time":12},{"id":"42","account":"Alex","time":10}]}`)
			b.sort(`{"ev":"compte_connecte","compte":"2"}`)
			b.mu.Lock()
			for _, o := range b.sorties {
				if o["ev"] == "paired" {
					t.Error("association globale inattendue")
				}
			}
			if len(b.recues["1"]) > 0 {
				t.Error("le compte 1 a reçu la connexion du compte 2")
			}
			b.mu.Unlock()
			b.cmd(`{"cmd":"search","compte":"2","text":"abc"}`)
			b.recoit("2", `{"cmd":"search","text":"abc"}`)
			b.dire("2", `{"ev":"search","query":"abc","items":[{"id":"42"}]}`)
			b.sort(`{"ev":"search","items":[{"id":"2~42","account":"Sam"}]}`)
			b.cmd(`{"cmd":"send","conv":"2~42","text":"deux"}`)
			b.recoit("2", `{"cmd":"send","conv":"42","text":"deux"}`)
			b.cmd(`{"cmd":"read","conv":"2~42"}`)
			b.recoit("2", `{"cmd":"read","conv":"42"}`)
			b.cmd(`{"cmd":"send","conv":"42","text":"un"}`)
			b.recoit("1", `{"cmd":"send","conv":"42","text":"un"}`)
			b.cmd(`{"cmd":"create_group","members":["2~1","2"]}`)
			b.sort(`{"ev":"error","code":"comptes_melanges"}`)
			b.cmd(`{"cmd":"create_group","members":["2~1","2~2"]}`)
			b.recoit("2", `{"cmd":"create_group","members":["1","2"]}`)
			b.dire("2", `{"ev":"message","item":{"conv":"42","id":"a","attachments":[{"media_id":"photo"}]}}`)
			b.sort(`{"ev":"message","item":{"conv":"2~42","id":"a","attachments":[{"media_id":"2~photo"}]}}`)
			r := mcNouvelle(svc, d, filepath.Join(d, "media"), io.Discard)
			if len(r.comptes) != 2 || r.parId("2").profil != "52" {
				t.Fatal("profils non restaurés")
			}
			b.cmd(`{"cmd":"unpair"}`)
			b.sort(`{"ev":"error","where":"unpair"}`)
			b.oublier()
			b.cmd(`{"cmd":"unpair","compte":"2"}`)
			b.recoit("2", `{"cmd":"unpair"}`)
			b.dire("2", `{"ev":"state","state":"unpaired"}`)
			b.sort(`{"ev":"comptes","items":[{"id":"1","name":"Alex","address":"","state":"ready"}]}`)
			b.cmd(`{"cmd":"delete","conv":"2~42"}`)
			b.sort(`{"ev":"error","where":"delete"}`)
			b.mu.Lock()
			if len(b.recues["1"]) != 0 {
				t.Error("action dirigée vers le mauvais compte")
			}
			b.mu.Unlock()
		})
	}
}

func TestCompteQRConsomme(t *testing.T) {
	p := &Pont{svc: "whatsapp", srv: &Serveur{}, dernier: map[string][]byte{}}
	p.recu([]byte(`{"ev":"qr","code":"test"}`))
	if p.dernier["qr"] == nil {
		t.Fatal("QR absent")
	}
	p.recu([]byte(`{"ev":"compte_connecte","compte":"2"}`))
	if p.dernier["qr"] != nil {
		t.Fatal("QR encore disponible")
	}
}

func TestCompteNotesEtConnexion(t *testing.T) {
	b := mcBancNeuf(t, t.TempDir(), "instagram")
	b.dire("1", `{"ev":"account","id":"1"}`)
	if len(b.ids("state")) > 0 || b.m.dernier["state"] == "unpaired" {
		t.Fatal("déconnexion prématurée")
	}
	b.dire("1", `{"ev":"state","state":"ready"}`)
	b.dire("1", `{"ev":"notes","items":[{"user":"42","conv":"7"}]}`)
	b.oublier()
	b.cmd(`{"cmd":"login","compte":"nouveau"}`)
	b.dire("2", `{"ev":"state","state":"unpaired"}`)
	b.dire("2", `{"ev":"account","id":"2"}`)
	b.dire("2", `{"ev":"state","state":"ready"}`)
	b.recoit("2", `{"cmd":"conversations"}`)
	b.dire("2", `{"ev":"notes","items":[{"user":"42","conv":"7"}]}`)
	b.sort(`{"ev":"notes","items":[{"user":"42","conv":"7"},{"user":"2~42","conv":"2~7"}]}`)
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, e := range b.sorties {
		if e["ev"] == "state" {
			t.Fatal("état global rediffusé pendant la connexion")
		}
	}
}
