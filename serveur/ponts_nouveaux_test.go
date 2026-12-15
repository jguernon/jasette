package main

import (
	"slices"
	"strings"
	"testing"
)

// The seven bridges of 2026-11: Slack, GroupMe and the open protocols.
// Optional services (omitted without their binary), served by default,
// after LinkedIn and before iMessage.
func TestServicesNouveaux(t *testing.T) {
	attendus := []struct{ svc, prefixe, bin, variable, id string }{
		{"slack", "k:", "jasette-slack", "JASETTE_SLACK", "T0123:C0789"},
		{"groupme", "g:", "jasette-groupme", "JASETTE_GROUPME", "u456"},
		{"irc", "c:", "jasette-irc", "JASETTE_IRC", "libera/#jasette"},
		{"matrix", "e:", "jasette-matrix", "JASETTE_MATRIX", "!abc:matrix.org"},
		{"mastodon", "f:", "jasette-mastodon", "JASETTE_MASTODON", "nouveau:42,57"},
		{"xmpp", "j:", "jasette-xmpp", "JASETTE_XMPP", "salon@conference.jabber.org"},
		{"zulip", "z:", "jasette-zulip", "JASETTE_ZULIP", "t12:sujet: deux points"},
	}
	defaut := strings.Split(servicesParDefaut(), ",")
	vus := map[string]string{}
	for svc, p := range prefixeService {
		if p == "" {
			continue
		}
		if autre, ok := vus[p]; ok {
			t.Fatalf("préfixe %q partagé par %s et %s", p, svc, autre)
		}
		vus[p] = svc
	}
	for _, a := range attendus {
		if prefixeService[a.svc] != a.prefixe {
			t.Fatalf("préfixe de %s : %q", a.svc, prefixeService[a.svc])
		}
		if svc, id := svcDeId(a.prefixe + a.id); svc != a.svc || id != a.id {
			t.Fatalf("svcDeId(%s) : %s %s", a.svc, svc, id)
		}
		if f, ok := pontsFacultatifs[a.svc]; !ok || f.bin != a.bin || f.variable != a.variable || f.dossier != a.svc {
			t.Fatalf("pont facultatif %s : %+v", a.svc, f)
		}
		if !slices.Contains(defaut, a.svc) {
			t.Fatalf("%s absent des services par défaut : %v", a.svc, defaut)
		}
		if _, ok := prechargeParService[a.svc]; !ok {
			t.Fatalf("préchargement de %s non réglé", a.svc)
		}
		// Without its binary, the service is omitted (not an error).
		t.Setenv("JASETTE_DATA", t.TempDir())
		t.Setenv("PATH", t.TempDir())
		if _, err := nouveauPont(&Serveur{}, a.svc, t.TempDir()); err != errAbsent {
			t.Fatalf("%s sans binaire : %v", a.svc, err)
		}
	}
	ordre := strings.Join(ordreServices, ",")
	if !strings.Contains(ordre, "linkedin,slack,groupme,irc,matrix,mastodon,xmpp,zulip,snapchat,imessage") {
		t.Fatalf("ordre : %v", ordre)
	}
}

// reseaux (IRC) and chiffrement (Matrix) are kept and replayed; Mastodon's
// login_step until ready; chiffrement forgotten when the bridge stops.
func TestRejeuNouveauxEvenements(t *testing.T) {
	s, c := serveurEssai(t)
	nouveau := func(svc string) *Pont {
		p := &Pont{svc: svc, srv: s, dernier: map[string][]byte{}, demandes: map[string]demande{},
			presence: map[string][]byte{}, avatars: map[string][]byte{}, cache: chargerCache(svc),
			prechargeFini: make(chan struct{}, 1), aPrecharger: make(chan struct{}, 1)}
		return p
	}
	irc, mx, masto := nouveau("irc"), nouveau("matrix"), nouveau("mastodon")
	s.ponts = map[string]*Pont{"irc": irc, "matrix": mx, "mastodon": masto}
	irc.recu([]byte(`{"ev":"reseaux","items":[{"id":"libera","state":"ready"}],"presets":[]}`))
	mx.recu([]byte(`{"ev":"chiffrement","available":true,"needs_key":true,"verified":false}`))
	masto.recu([]byte(`{"ev":"state","state":"pairing"}`))
	masto.recu([]byte(`{"ev":"login_step","step":"oauth","url":"https://mastodon.social/oauth/authorize?x=1","server":"mastodon.social"}`))
	irc.recu([]byte(`{"ev":"salons","req":"r1","items":[]}`))
	if len(c.evs) != 5 {
		t.Fatalf("relayés : %d", len(c.evs))
	}
	rejeu := func(p *Pont) string {
		s.mu.Lock()
		defer s.mu.Unlock()
		var b strings.Builder
		for _, t := range p.rejeu() {
			b.Write(t)
			b.WriteByte('\n')
		}
		return b.String()
	}
	if r := rejeu(irc); !strings.Contains(r, `"ev":{"ev":"reseaux"`) || strings.Contains(r, "salons") {
		t.Fatalf("rejeu IRC : %s", r)
	}
	if r := rejeu(mx); !strings.Contains(r, `"needs_key":true`) {
		t.Fatalf("rejeu Matrix : %s", r)
	}
	if r := rejeu(masto); !strings.Contains(r, `"step":"oauth"`) {
		t.Fatalf("rejeu Mastodon : %s", r)
	}
	masto.recu([]byte(`{"ev":"state","state":"ready"}`))
	if r := rejeu(masto); strings.Contains(r, "login_step") {
		t.Fatalf("login_step après ready : %s", r)
	}
	mx.signalerArret()
	if r := rejeu(mx); strings.Contains(r, "chiffrement") {
		t.Fatalf("chiffrement après arrêt : %s", r)
	}
}

// Secrets never reach the server's log through a bridge's error output.
func TestMasquerSecrets(t *testing.T) {
	cas := []string{
		`commande illisible : {"cmd":"login","server":"m.org","user":"moi","password":"hunter2"}`,
		`{"cmd":"ajouter_reseau","reseau":{"sasl_password":"s3cr\"et","server_password":"pw"}}`,
		`{"cmd":"cle_recuperation","key":"EsTc abcd efgh"}`,
		`{"cmd":"login","url":"https://z.example","api_key":"AbCdEf123"}`,
		`{"cmd":"login_code","code":"ZZtop99"}`,
		`{"cookies":{"d":"xoxd-SECRETSECRET","jasette_equipes":"[{\"token\":\"xoxc-1-2-3\"}]"}}`,
		`erreur avec xoxc-123456-abcdef dans la requête`,
		`GET /api Authorization: Bearer abcdefgh12345678`,
	}
	for _, l := range cas {
		m := masquerSecrets(l)
		for _, secret := range []string{"hunter2", "s3cr", "pw\"", "EsTc", "AbCdEf123", "ZZtop99", "SECRETSECRET", "xoxc-1", "xoxc-123456", "abcdefgh12345678"} {
			if strings.Contains(m, secret) {
				t.Fatalf("secret %q visible : %s", secret, m)
			}
		}
	}
	if l := `[irc] libera : connecté comme jguernon`; masquerSecrets(l) != l {
		t.Fatalf("ligne ordinaire changée : %s", masquerSecrets(l))
	}
}

// Threads: optional service, prefix « h: », its own folder (never
// Instagram's), preloaded as cautiously as LinkedIn.
func TestServiceThreads(t *testing.T) {
	if svc, id := svcDeId("h:340282366841710300001"); prefixeService["threads"] != "h:" || svc != "threads" || id != "340282366841710300001" {
		t.Fatalf("préfixe : %q, %s %s", prefixeService["threads"], svc, id)
	}
	if f, ok := pontsFacultatifs["threads"]; !ok || f.bin != "jasette-threads" || f.variable != "JASETTE_THREADS" || f.dossier != "threads" {
		t.Fatalf("pont facultatif : %+v", f)
	}
	if i := slices.Index(ordreServices, "threads"); i < 1 || ordreServices[i-1] != "instagram" || !slices.Contains(strings.Split(servicesParDefaut(), ","), "threads") {
		t.Fatalf("ordre : %v", ordreServices)
	}
	if nombre, compte, total, pause := reglagesPrecharge("threads"); nombre > 5 || compte > 20 || total > 10 || pause < 5e9 {
		t.Fatalf("préchargement : %d, %d, %d, %v", nombre, compte, total, pause)
	}
	if nomService("threads") != "Threads" {
		t.Fatalf("nom : %q", nomService("threads"))
	}
	t.Setenv("JASETTE_DATA", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	if _, err := nouveauPont(&Serveur{}, "threads", t.TempDir()); err != errAbsent {
		t.Fatalf("sans binaire : %v", err)
	}
	m := masquerSecrets(`commande illisible : {"cmd":"login","cookies":{"sessionid":"SESSIONSECRET","csrftoken":"CSRFSECRET","ds_user_id":"1"}}`)
	if strings.Contains(m, "SECRET") {
		t.Fatalf("cookies visibles : %s", m)
	}
}
