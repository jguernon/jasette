package main

// People without a conversation: the account search, opening, the first
// message. Still the local server of pont_test.go, never threads.com.

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	pkLea   = "63000000001"
	lea     = "17800000000000009"
	filLea  = "340282366841710300009"
	okLea   = `{"data":{"get_slide_user":{"as_micg_interface":{"__typename":"THMessagingUser","search_result_grey_out_reason":null,"search_result_toast_option":null,"username":"lea","id":"` + lea + `"}}}}`
	creeLea = `{"data":{"create_slide_1to1_thread":{"id":"` + filLea + `","as_micg_interface":{"__typename":"THViewer1To1Thread","folder":"INBOX","timestamp_ms":"0"}}}}`
)

func compteT(pk, pseudo, nom string, suivi bool) string {
	return fmt.Sprintf(`{"node":{"pk":"%s","id":"%s","username":"%s","full_name":"%s","profile_pic_url":"","has_onboarded_to_text_post_app":true,"friendship_status":{"following":%t,"is_private":false}}}`, pk, pk, pseudo, nom, suivi)
}

func trouvesT(l ...string) string {
	return `{"data":{"xdt_api__v1__users__search_connection":{"rank_token":"r","edges":[` + strings.Join(l, ",") + `]}}}`
}

func ficheT(fbid string) string {
	return `{"data":{"user":{"pk":"` + pkLea + `","username":"lea","full_name":"Léa Roy","interop_messaging_user_fbid":` + fbid + `}}}`
}

func envoyeT(id string) string {
	return `{"data":{"send_slide_text_message":{"message_id":"` + id + `","timestamp_ms":"2000"}}}`
}

// resultatsT: the ids and names of a « search » event.
func resultatsT(e map[string]any) []string {
	l := []string{}
	for _, i := range e["items"].([]any) {
		x := i.(map[string]any)
		l = append(l, x["id"].(string)+"="+x["name"].(string))
	}
	return l
}

func TestRecherchePersonnes(t *testing.T) {
	p, f, s := branche(t)
	p.frappe = 10 * time.Millisecond
	f.repondre(reqChercher, trouvesT(
		compteT("61", "royal", "", false), compteT("62", "bob", "Bob Roy", true), compteT("63", "moi.test", "Roy Moi", false),
		strings.Replace(compteT("64", "absent", "Roy Absent", true), `app":true`, `app":false`, 1), compteT(pkLea, "lea", "Léa Roy", true)))
	p.search("@Roy")
	attendre(t, "réseau", func() bool { return len(s.evs("search")) == 2 })
	l := s.evs("search")
	// Known first and right away; then those I follow, then the others;
	// neither me, nor Bob twice, nor someone who isn't on Threads.
	if got := resultatsT(l[0]); !slices.Equal(got, []string{filBob + "=Bob Roy"}) {
		t.Fatalf("connus : %v", got)
	}
	if got := resultatsT(l[1]); !slices.Equal(got, []string{filBob + "=Bob Roy", "nouveau:" + pkLea + "=Léa Roy (@lea)", "nouveau:61=royal"}) {
		t.Fatalf("personnes : %v", got)
	}
	if l[0]["query"] != "@Roy" || l[1]["query"] != "@Roy" {
		t.Fatalf("requête rendue telle quelle : %v", l)
	}
	v := f.liste(reqChercher.nom)[0].vars
	if v["query"] != "roy" || v["first"] != float64(10) || v["should_fetch_friendship_status"] != true || v["_doc"] != reqChercher.doc ||
		v[pv+"BarcelonaIsLoggedInrelayprovider"] != true {
		t.Fatalf("variables : %v", v)
	}
	// The same text again: from memory, in one go.
	p.search("roy ")
	if l := s.evs("search"); len(l) != 3 || len(resultatsT(l[2])) != 3 {
		t.Fatalf("en mémoire : %v", l)
	}
	time.Sleep(40 * time.Millisecond)
	if n := len(f.liste(reqChercher.nom)); n != 1 {
		t.Fatalf("%d requêtes", n)
	}
}

func TestRechercheSeulementLaDerniere(t *testing.T) {
	p, f, s := branche(t)
	p.frappe = 60 * time.Millisecond
	f.repondre(reqChercher, trouvesT(compteT(pkLea, "lea", "Léa Roy", false)))
	for _, q := range []string{"l", "lé", "léa", "léa r", "léa ro"} {
		p.search(q)
	}
	attendre(t, "réseau", func() bool { return len(s.evs("search")) == 6 })
	p.search("x") // too short for Threads
	p.search("léa roy")
	p.search("") // erased: nothing is asked
	time.Sleep(120 * time.Millisecond)
	if a := f.liste(reqChercher.nom); len(a) != 1 || a[0].vars["query"] != "léa ro" {
		t.Fatalf("une requête, la dernière : %v", a)
	}
}

func TestRechercheEchec(t *testing.T) {
	p, f, s := branche(t)
	p.frappe = time.Millisecond
	f.repondre(reqChercher, `{"error":1675004,"errorSummary":"Rate limit exceeded"}`)
	for i, q := range []string{"bo", "bob", "bob r"} {
		p.search(q)
		attendre(t, "essai", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.rech.annule == nil })
		if got := resultatsT(s.evs("search")[i]); len(got) != 1 {
			t.Fatalf("les connus restent : %v", got)
		}
	}
	// Threads said « slow down »: one request, one message.
	if n := len(f.liste(reqChercher.nom)); n != 1 {
		t.Fatalf("%d requêtes", n)
	}
	if l := s.evs("error"); len(l) != 1 || l[0]["where"] != "search" || !strings.Contains(l[0]["text"].(string), "limite les demandes") {
		t.Fatalf("erreurs : %v", l)
	}
}

func TestEcrireAUneInconnue(t *testing.T) {
	p, f, s := branche(t)
	f.repondre(reqPersonne, ficheT(`"`+lea+`"`))
	f.repondre(reqDroit, okLea)
	id := "nouveau:" + pkLea
	p.newChat(Cmd{Number: id})
	e := s.evs("conversation")
	c := e[len(e)-1]
	if it := c["item"].(map[string]any); c["open"] != true || it["id"] != id || it["name"] != "Léa Roy" || it["group"] != false {
		t.Fatalf("ouverte ici : %v", c)
	}
	if a := f.liste(reqPersonne.nom); len(a) != 1 || a[0].vars["userID"] != pkLea {
		t.Fatalf("fiche : %v", a)
	}
	if a := f.liste(reqDroit.nom); len(a) != 1 || a[0].vars["user_fbid"] != lea || a[0].vars["use_offproxy"] != false {
		t.Fatalf("droit : %v", a)
	}
	// Nothing created yet; clicking again asks nothing more.
	avant := len(f.liste(""))
	p.newChat(Cmd{Number: "h:" + id})
	p.messages(Cmd{Conv: id})
	if len(f.liste("")) != avant || len(f.liste(reqCreer.nom)) != 0 {
		t.Fatalf("rien de plus : %v", f.liste(""))
	}
	p.listConversations(false, 0)
	l := s.evs("conversations")
	if it := l[len(l)-1]["items"].([]any)[0].(map[string]any); it["id"] != id {
		t.Fatalf("dans la liste : %v", it)
	}

	// The first message: create, then send, once each.
	f.repondre(reqCreer, creeLea)
	f.repondre(reqEnvoi, envoyeT("n1"), envoyeT("n2"))
	p.send(Cmd{Conv: id, Text: "Bonjour", TmpID: "t1"})
	if a := f.liste(reqCreer.nom); len(a) != 1 || a[0].vars["recipient_fbid"] != lea || a[0].vars["offline_threading_id"] == "" {
		t.Fatalf("création : %v", a)
	}
	if a := f.liste(reqEnvoi.nom); len(a) != 1 || a[0].vars["thread_fbid"] != filLea {
		t.Fatalf("envoi : %v", a)
	}
	if d := s.evs("deleted"); len(d) != 1 || d[0]["conv"] != id {
		t.Fatalf("la provisoire s'en va : %v", d)
	}
	ouverte := false
	for _, e := range s.evs("conversation") {
		it := e["item"].(map[string]any)
		ouverte = ouverte || e["open"] == true && it["id"] == filLea && it["name"] == "Léa Roy"
	}
	if m := s.dernier(t, "message"); !ouverte || m["conv"] != filLea || m["tmp_id"] != "t1" || m["text"] != "Bonjour" {
		t.Fatalf("la vraie s'ouvre : %s", s.brut())
	}
	if c := s.dernier(t, "conversation"); c["id"] != filLea || c["preview"] != "Bonjour" || c["request"] == true {
		t.Fatalf("aperçu : %v", c)
	}
	// The history, read right after, may not have it yet: it stays.
	f.repondre(reqMessages, `{"data":{"get_slide_thread":{"id":"`+filLea+`","messages":{"edges":[],"page_info":{}}}}}`)
	p.mu.Lock()
	p.msgs[filLea][0].Time = time.Now().UnixMilli()
	p.mu.Unlock()
	p.messages(Cmd{Conv: filLea})
	h := s.evs("messages")
	if l := h[len(h)-1]["items"].([]any); len(l) != 1 || l[0].(map[string]any)["id"] != "n1" {
		t.Fatalf("historique en retard : %v", l)
	}
	// A late message for the provisional one goes to the real one.
	p.send(Cmd{Conv: id, Text: "Encore", TmpID: "t2"})
	if a := f.liste(reqEnvoi.nom); len(a) != 2 || a[1].vars["thread_fbid"] != filLea || len(f.liste(reqCreer.nom)) != 1 || len(s.evs("deleted")) != 1 {
		t.Fatalf("suite : %v", a)
	}
	p.newChat(Cmd{Number: id})
	if c := s.dernier(t, "conversation"); c["id"] != filLea {
		t.Fatalf("rouverte : %v", c)
	}
}

func TestDeuxMessagesUneCreation(t *testing.T) {
	p, f, s := branche(t)
	f.repondre(reqPersonne, ficheT(`"`+lea+`"`))
	f.repondre(reqDroit, okLea)
	f.repondre(reqCreer, creeLea)
	f.repondre(reqEnvoi, envoyeT("n1"), envoyeT("n2"))
	p.newChat(Cmd{Number: "nouveau:" + pkLea})
	go p.send(Cmd{Conv: "nouveau:" + pkLea, Text: "un", TmpID: "t1"})
	go p.send(Cmd{Conv: "nouveau:" + pkLea, Text: "deux", TmpID: "t2"})
	attendre(t, "envois", func() bool { return len(s.evs("sent")) == 2 && len(s.evs("message")) >= 2 })
	if len(f.liste(reqCreer.nom)) != 1 || len(f.liste(reqEnvoi.nom)) != 2 || len(s.evs("deleted")) != 1 {
		t.Fatalf("une création, deux envois : %s", s.brut())
	}
}

func TestPremierMessageEchoue(t *testing.T) {
	p, f, s := branche(t)
	f.repondre(reqPersonne, ficheT(`"`+lea+`"`))
	f.repondre(reqDroit, okLea)
	id := "nouveau:" + pkLea
	p.newChat(Cmd{Number: id})
	f.repondre(reqCreer, `{"errors":[{"message":"Not allowed","code":7}],"data":{"create_slide_1to1_thread":null}}`)
	p.send(Cmd{Conv: id, Text: "Allo", TmpID: "t1"})
	if len(f.liste(reqCreer.nom)) != 1 || len(f.liste(reqEnvoi.nom)) != 0 || s.evs("sent")[0]["ok"] != false {
		t.Fatalf("création refusée : %s", s.brut())
	}
	// Created, but the message fails: the retry doesn't create again.
	f.repondre(reqCreer, creeLea)
	f.repondre(reqEnvoi, `{"errors":[{"message":"no","code":8}],"data":{"x":null}}`, envoyeT("n1"))
	p.send(Cmd{Conv: id, Text: "Allo", TmpID: "t1"})
	if len(s.evs("deleted")) != 0 || p.convs[filLea] != nil {
		t.Fatal("la provisoire reste jusqu'à l'envoi")
	}
	p.send(Cmd{Conv: id, Text: "Allo", TmpID: "t1"})
	if len(f.liste(reqCreer.nom)) != 2 || len(f.liste(reqEnvoi.nom)) != 2 || len(s.evs("deleted")) != 1 {
		t.Fatalf("reprise : %s", s.brut())
	}
}

func TestPersonneRefusee(t *testing.T) {
	p, f, s := branche(t)
	derniere := func() string {
		l := s.evs("error")
		if len(l) == 0 || l[len(l)-1]["where"] != "new" {
			t.Fatalf("erreur attendue : %s", s.brut())
		}
		return l[len(l)-1]["text"].(string)
	}
	convs := len(s.evs("conversation"))
	f.repondre(reqPersonne, ficheT("null"))
	p.newChat(Cmd{Number: "nouveau:" + pkLea})
	if got := derniere(); got != "@lea ne peut pas recevoir de messages dans Threads" || len(f.liste(reqDroit.nom)) != 0 {
		t.Fatalf("sans messagerie : %s", got)
	}
	f.repondre(reqPersonne, ficheT(`"`+lea+`"`))
	for motif, attendu := range map[string]string{
		"REACHABILITY_SETTING_CONNECTED_ONLY": "@lea n'accepte pas vos messages",
		"UNCONNECTED_RECIPIENT":               "@lea doit d'abord vous suivre",
		"MESSAGE_REQUEST_LIMIT_REACHED":       "limite de demandes de message",
		"INVITE_MODEL_LIMIT_REACHED":          "@lea doit accepter votre demande",
		"DEFAULT":                             "ne permet pas d'écrire à @lea",
	} {
		f.repondre(reqDroit, strings.NewReplacer(`reason":null`, `reason":"X"`, `option":null`, `option":"`+motif+`"`).Replace(okLea))
		p.newChat(Cmd{Number: "nouveau:" + pkLea})
		if got := derniere(); !strings.Contains(got, attendu) {
			t.Fatalf("%s : %s", motif, got)
		}
	}
	p.newChat(Cmd{Number: "nouveau:../x"})
	p.newChat(Cmd{Number: "123456"})
	if derniere() != errInconnue.Error() || len(f.liste(reqCreer.nom)) != 0 || len(s.evs("conversation")) != convs || len(p.nouvelles) != 0 {
		t.Fatalf("rien ne s'ouvre ni ne se crée : %s", s.brut())
	}
	// No answer about the right to write: like the website, it goes ahead.
	f.repondre(reqDroit, `{"data":{"get_slide_user":null}}`)
	p.newChat(Cmd{Number: "nouveau:" + pkLea})
	if c := s.dernier(t, "conversation"); c["id"] != "nouveau:"+pkLea {
		t.Fatalf("sans réponse : %v", c)
	}
}

// Someone found under another name, but whose conversation is known.
func TestPersonneDejaConnue(t *testing.T) {
	p, f, s := branche(t)
	f.repondre(reqPersonne, strings.ReplaceAll(ficheT(`"`+bob+`"`), "lea", "bob.neuf"))
	p.newChat(Cmd{Number: "nouveau:62"})
	e := s.evs("conversation")
	if c := e[len(e)-1]; c["open"] != true || c["item"].(map[string]any)["id"] != filBob || len(f.liste(reqDroit.nom)) != 0 {
		t.Fatalf("sa conversation : %v", c)
	}
}

func TestPersonnesLectureSeuleEtOubli(t *testing.T) {
	p, f, s := branche(t)
	p.lectureSeule = true
	f.repondre(reqPersonne, ficheT(`"`+lea+`"`))
	f.repondre(reqDroit, okLea)
	id := "nouveau:" + pkLea
	p.newChat(Cmd{Number: id})
	p.send(Cmd{Conv: id, Text: "x", TmpID: "t"})
	if len(f.liste(reqCreer.nom))+len(f.liste(reqEnvoi.nom)) != 0 || s.evs("sent")[0]["ok"] != false {
		t.Fatalf("lecture seule : %s", s.brut())
	}
	p.supprimer(Cmd{Cmd: "delete", Conv: id})
	p.supprimer(Cmd{Cmd: "delete", Conv: filBob})
	if d := s.evs("deleted"); len(d) != 1 || d[0]["conv"] != id || p.convs[filBob] == nil {
		t.Fatalf("suppression : %v", d)
	}
	p.newChat(Cmd{Number: id})
	p.unpair()
	if len(p.nouvelles)+len(p.rech.gardees)+len(p.rech.trouves) != 0 {
		t.Fatal("oublié avec le compte")
	}
}
