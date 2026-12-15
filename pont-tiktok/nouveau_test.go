package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

const (
	inconnu = "7000000000000000077" // a friend without a conversation
	suivie  = "7000000000000000088" // followed, not a friend
)

func suivi(id, pseudo, nom string, statut int) string {
	return fmt.Sprintf(`{"uid":%q,"unique_id":%q,"nickname":%q,"follow_status":%d,"avatar_medium":{"url_list":["https://x.tiktokcdn.com/a"]}}`, id, pseudo, nom, statut)
}

// l0: the numbers of a repeated field.
func (c champs) l0(n int) []uint64 {
	var l []uint64
	for _, v := range c[n] {
		l = append(l, v.n)
	}
	return l
}

func (f *fauxTikTok) curseurs() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.listes, " ")
}

func noms(m map[string]any) string {
	var l []string
	for _, x := range m["items"].([]any) {
		o := x.(map[string]any)
		l = append(l, o["id"].(string)+"="+o["name"].(string))
	}
	return strings.Join(l, " | ")
}

func avecSuivis(t *testing.T) (*fauxTikTok, *Pont, *sortie) {
	f := avecFil(t)
	f.suivis = [][]string{
		{suivi(suivie, "nomade", "Nomi", 1), suivi(ami, "u42", "Nom 42", 2), suivi(moi, "nom.moi", "Nom moi", 2)},
		{suivi(inconnu, "zoe.b", "Zoé Nommée", 2), `{"uid":7000000000000000099,"unique_id":"nombloque","nickname":"","is_block":true}`},
	}
	p, s := connecte(t, f)
	return f, p, s
}

// Known conversations first, at once; then friends, then the accounts I
// follow; nobody twice; what was read is kept.
func TestRecherchePersonnes(t *testing.T) {
	f, p, s := avecSuivis(t)
	if f.curseurs() != "" {
		t.Fatal("la liste est lue sans recherche")
	}
	p.search("NOM")
	if m := s.attendre(t, "search", nil); m["query"] != "NOM" || noms(m) != fil1+"=Nom 42" {
		t.Fatalf("tout de suite : %v", m)
	}
	s.attendre(t, "search", nil) // after the first page
	m := s.attendre(t, "search", nil)
	if noms(m) != fil1+"=Nom 42 | "+inconnu+"=Zoé Nommée (@zoe.b) | "+suivie+"=Nomi (@nomade)" {
		t.Fatalf("ensuite : %s", noms(m))
	}
	if a := m["items"].([]any)[1].(map[string]any)["avatar"]; a != "https://x.tiktokcdn.com/a" {
		t.Fatalf("photo : %v", a)
	}
	p.search("@zoe")
	if m := s.attendre(t, "search", nil); noms(m) != inconnu+"=Zoé Nommée (@zoe.b)" {
		t.Fatalf("en mémoire : %s", noms(m))
	}
	if got := f.curseurs(); got != "0 1001" {
		t.Fatalf("pages demandées : %q", got)
	}
	// A conversation found by its @name only comes as a person.
	p.search("u42")
	if m := s.attendre(t, "search", nil); noms(m) != ami+"=Nom 42 (@u42)" {
		t.Fatalf("par @nom : %s", noms(m))
	}
	// Old: the first page only is read again.
	p.mu.Lock()
	p.contacts.tete = time.Now().Add(-time.Hour)
	p.mu.Unlock()
	p.search("personne")
	if got := f.curseurs(); got != "0 1001 0" {
		t.Fatalf("relecture : %q", got)
	}
}

// One search per letter: TikTok only sees the last one.
func TestRechercheParLettre(t *testing.T) {
	f, p, s := avecSuivis(t)
	p.pause = 60 * time.Millisecond
	p.search("z") // too short
	if f.curseurs() != "" {
		t.Fatal("une seule lettre a interrogé TikTok")
	}
	for _, q := range []string{"zo", "zoé", "zoé n"} {
		go p.search(q)
		time.Sleep(10 * time.Millisecond)
	}
	m := s.attendre(t, "search", func(m map[string]any) bool { return len(m["items"].([]any)) > 0 })
	if m["query"] != "zoé n" || f.curseurs() != "0 1001" {
		t.Fatalf("%v : %q", m, f.curseurs())
	}
}

func TestRechercheRefusee(t *testing.T) {
	f, p, s := avecSuivis(t)
	f.mu.Lock()
	f.sansList = true
	f.mu.Unlock()
	p.search("nom")
	if m := s.attendre(t, "search", nil); noms(m) != fil1+"=Nom 42" {
		t.Fatal(m)
	}
	if e := s.attendre(t, "error", nil); e["where"] != "search" || !strings.Contains(e["text"].(string), "amis") {
		t.Fatal(e)
	}
	p.search("nom 4")
	if got := f.curseurs(); got != "0" {
		t.Fatalf("un refus ne se redemande pas tout de suite : %q", got)
	}
	if _, _, err := p.client(); err != nil {
		t.Fatal("session perdue pour une liste refusée")
	}
}

// Nothing is created at TikTok before the first message; two messages create
// one conversation; the real one replaces the other on screen.
func TestNouvelleConversation(t *testing.T) {
	f, p, s := avecSuivis(t)
	p.newChat(Cmd{Number: inconnu})
	nid := prefixeNouvelle + inconnu
	c := s.attendre(t, "conversation", nil)
	if o := objet(c); c["open"] != true || o["id"] != nid || o["name"] != "Nom 77" {
		t.Fatalf("ouverture : %v", c)
	}
	p.messages(Cmd{Conv: nid})
	if m := s.attendre(t, "messages", nil); m["conv"] != nid || len(m["items"].([]any)) != 0 {
		t.Fatal(m)
	}
	p.markRead(Cmd{Conv: nid})
	p.listConversations(false, 0)
	if l := s.attendre(t, "conversations", nil)["items"].([]any); len(l) != 2 || l[0].(map[string]any)["id"] != nid {
		t.Fatalf("liste : %v", l)
	}
	if n := len(f.de(609)) + len(f.de(301)) + len(f.de(604)); n != 0 {
		t.Fatalf("%d demandes avant le premier message", n)
	}
	p.send(Cmd{Conv: nid, Text: "salut", TmpID: "t1"})
	vraie := "0:1:" + inconnu + ":" + moi
	if e := s.attendre(t, "sent", nil); e["ok"] != true || e["tmp_id"] != "t1" || e["conv"] != nid {
		t.Fatal(e)
	}
	if e := s.attendre(t, "deleted", nil); e["conv"] != nid {
		t.Fatal(e)
	}
	if e := s.attendre(t, "conversation", nil); e["open"] != true || objet(e)["id"] != vraie || objet(e)["preview"] != "salut" {
		t.Fatal(e)
	}
	if o := objet(s.attendre(t, "message", nil)); o["conv"] != vraie || o["text"] != "salut" {
		t.Fatal(o)
	}
	r := f.de(100)
	if len(r) != 1 || r[0].corp.s(1) != vraie || r[0].corp.u(3) != 9007199254740995 || r[0].corp.s(7) != "BILLET2" {
		t.Fatalf("envoi : %v", r)
	}
	// A message typed before the change still goes to the right place.
	p.send(Cmd{Conv: nid, Text: "encore", TmpID: "t2"})
	if e := s.attendre(t, "sent", nil); e["ok"] != true {
		t.Fatal(e)
	}
	if len(f.de(609)) != 1 || f.de(100)[1].corp.s(1) != vraie {
		t.Fatal("une deuxième création, ou un mauvais destinataire")
	}
	// « new » now finds it.
	p.newChat(Cmd{Number: inconnu})
	s.attendre(t, "conversation", func(m map[string]any) bool { return m["open"] == true && objet(m)["id"] == vraie })
}

func TestNouvelleConversationRefusee(t *testing.T) {
	f, p, s := avecSuivis(t)
	nid := prefixeNouvelle + inconnu
	p.newChat(Cmd{Number: inconnu})
	essai := func(tmp, attendu string) {
		t.Helper()
		p.send(Cmd{Conv: nid, Text: "salut", TmpID: tmp})
		if e := s.attendre(t, "error", nil); e["where"] != "send" || !strings.Contains(e["text"].(string), attendu) {
			t.Fatal(e)
		}
		if e := s.attendre(t, "sent", nil); e["ok"] != false || e["conv"] != nid || e["tmp_id"] != tmp {
			t.Fatal(e)
		}
	}
	regler := func(creation, envoi ecrit) {
		f.mu.Lock()
		f.refuse, f.refuseM = creation, envoi
		f.mu.Unlock()
	}
	// At the creation: nothing is sent.
	regler(ecrit{}.u(2, 1).s(3, `{"status_code":7282}`).u(5, 3), nil)
	essai("t1", "n'accepte que les messages de ses amis TikTok")
	// Someone else's conversation: nothing is sent either.
	regler(ecrit{}.m(1, ecrit{}.s(1, fil1).u(2, 5).u(3, 1)), nil)
	essai("t2", "conversation non créée")
	if len(f.de(100)) != 0 {
		t.Fatal("un message est parti sans conversation")
	}
	// At the send: the conversation exists, it isn't created again.
	regler(nil, ecrit{}.u(3, 2).u(5, 1).s(6, `{"status_code":7283}`))
	essai("t3", "aucun message")
	essai("t4", "aucun message")
	if n := len(f.de(609)); n != 3 {
		t.Fatalf("%d créations", n)
	}
	if strings.Contains(s.tout(), `"deleted"`) {
		t.Fatal("la conversation a disparu de l'écran")
	}
}

func TestNouvelleInvalide(t *testing.T) {
	f, p, s := avecSuivis(t)
	for _, q := range []string{"zoe", "0", moi} {
		p.newChat(Cmd{Number: q})
		if e := s.attendre(t, "error", nil); e["where"] != "new" {
			t.Fatal(e)
		}
	}
	p.lectureSeule = true
	p.newChat(Cmd{Number: inconnu})
	p.send(Cmd{Conv: prefixeNouvelle + inconnu, Text: "non", TmpID: "t1"})
	if e := s.attendre(t, "sent", nil); e["ok"] != false {
		t.Fatal(e)
	}
	if len(f.de(609))+len(f.de(100)) != 0 {
		t.Fatal("le mode lecture seule a écrit chez TikTok")
	}
}
