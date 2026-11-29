package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Snapchat (experimental, pont-snapchat/INTEGRATION.md §2): optional service
// « p: », served by default, after Zulip, preloaded slowly.
func TestServiceSnapchat(t *testing.T) {
	if prefixeService["snapchat"] != "p:" {
		t.Fatalf("préfixe : %q", prefixeService["snapchat"])
	}
	if svc, id := svcDeId("p:5f1c2a7e-0000-4000-8000-1234567890ab"); svc != "snapchat" || id != "5f1c2a7e-0000-4000-8000-1234567890ab" {
		t.Fatalf("svcDeId : %s %s", svc, id)
	}
	if f, ok := pontsFacultatifs["snapchat"]; !ok || f.bin != "jasette-snapchat" || f.variable != "JASETTE_SNAPCHAT" || f.dossier != "snapchat" {
		t.Fatalf("pont facultatif : %+v", f)
	}
	if i := slices.Index(ordreServices, "snapchat"); i < 0 || ordreServices[i-1] != "zulip" || ordreServices[i+1] != "imessage" {
		t.Fatalf("ordre : %v", ordreServices)
	}
	if !slices.Contains(strings.Split(servicesParDefaut(), ","), "snapchat") {
		t.Fatalf("absent des services par défaut")
	}
	nombre, compte, total, pause := reglagesPrecharge("snapchat")
	if nombre > 20 || compte > 30 || total > 20 || pause < 2*time.Second {
		t.Fatalf("préchargement : %d %d %d %s", nombre, compte, total, pause)
	}
	if !servicesSansEnvoiMCP["snapchat"] {
		t.Fatalf("snapchat doit rester hors d'envoyer_message")
	}
	t.Setenv("JASETTE_DATA", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	if _, err := nouveauPont(&Serveur{}, "snapchat", t.TempDir()); err != errAbsent {
		t.Fatalf("sans binaire : %v", err)
	}
}

// The helper is passed along when it sits in --bin but the bridge was found
// elsewhere; not when it is next to the bridge (its own default).
func TestEnvSnapchat(t *testing.T) {
	t.Setenv("JASETTE_SNAPCHAT_HELPER", "")
	ailleurs, bin := t.TempDir(), t.TempDir()
	pont := filepath.Join(ailleurs, "jasette-snapchat")
	if err := os.WriteFile(pont, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if env := envSnapchat(pont, bin); env != nil {
		t.Fatalf("sans helper : %v", env)
	}
	os.MkdirAll(filepath.Join(bin, "snapchat-helper"), 0o755)
	os.WriteFile(filepath.Join(bin, "snapchat-helper", "index.mjs"), nil, 0o644)
	if env := envSnapchat(pont, bin); len(env) != 1 || env[0] != "JASETTE_SNAPCHAT_HELPER="+filepath.Join(bin, "snapchat-helper") {
		t.Fatalf("helper dans --bin : %v", env)
	}
	os.MkdirAll(filepath.Join(ailleurs, "snapchat-helper"), 0o755)
	os.WriteFile(filepath.Join(ailleurs, "snapchat-helper", "index.mjs"), nil, 0o644)
	if env := envSnapchat(pont, bin); env != nil {
		t.Fatalf("helper à côté du pont : %v", env)
	}
	t.Setenv("JASETTE_SNAPCHAT_HELPER", "/ailleurs")
	if env := envSnapchat(pont, bin); env != nil {
		t.Fatalf("variable de l'utilisateur : %v", env)
	}
}

// locked / relogin_required / unavailable: relayed, kept with their reason
// and text, replayed to clients arriving later, cleared by another state.
func TestEtatsStopSnapchat(t *testing.T) {
	s, c := serveurEssai(t)
	p := &Pont{svc: "snapchat", srv: s, dernier: map[string][]byte{}, demandes: map[string]demande{},
		presence: map[string][]byte{}, avatars: map[string][]byte{}, cache: chargerCache("snapchat"),
		prechargeFini: make(chan struct{}, 1), aPrecharger: make(chan struct{}, 1), reveil: make(chan []byte, 1)}
	s.ponts = map[string]*Pont{"snapchat": p}
	for _, etat := range []string{"locked", "relogin_required", "unavailable"} {
		p.recu([]byte(`{"ev":"state","state":"` + etat + `","reason":"r-` + etat + `","text":"Texte FR / EN text"}`))
		s.mu.Lock()
		r := string(slices.Concat(p.rejeu()...))
		voulu := p.stopVoulu
		s.mu.Unlock()
		if !strings.Contains(r, `"state":"`+etat+`","reason":"r-`+etat+`","text":"Texte FR / EN text"`) {
			t.Fatalf("rejeu %s : %s", etat, r)
		}
		if voulu != etat {
			t.Fatalf("stopVoulu : %q", voulu)
		}
	}
	if len(c.evs) != 3 {
		t.Fatalf("relayés : %d", len(c.evs))
	}
	p.recu([]byte(`{"ev":"state","state":"connecting"}`))
	s.mu.Lock()
	voulu := p.stopVoulu
	s.mu.Unlock()
	if voulu != "" {
		t.Fatalf("stopVoulu après connecting : %q", voulu)
	}
}

// After such a stop, a bridge that exits is NOT restarted by itself: only a
// user's login (passed through untouched, accepte_risque included) wakes it.
func TestPasDeRelanceApresStop(t *testing.T) {
	s, _ := serveurEssai(t)
	dir := t.TempDir()
	journal := filepath.Join(dir, "journal")
	faux := filepath.Join(dir, "jasette-snapchat")
	script := `#!/bin/sh
J="` + journal + `"
if ! grep -q start "$J" 2>/dev/null; then
  echo start >> "$J"
  echo '{"ev":"state","state":"locked","reason":"locked","text":"Verrouillé / Locked"}'
  exit 0
fi
echo start >> "$J"
IFS= read -r l
printf '%s\n' "$l" >> "$J"
echo '{"ev":"state","state":"ready"}'
IFS= read -r l
`
	if err := os.WriteFile(faux, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	p := &Pont{svc: "snapchat", bin: faux, srv: s, dernier: map[string][]byte{}, demandes: map[string]demande{},
		presence: map[string][]byte{}, avatars: map[string][]byte{}, cache: chargerCache("snapchat"),
		prechargeFini: make(chan struct{}, 1), aPrecharger: make(chan struct{}, 1), reveil: make(chan []byte, 1)}
	s.ponts = map[string]*Pont{"snapchat": p}
	go p.boucle()

	attendre := func(quoi string, ok func() bool) {
		for i := 0; i < 300; i++ {
			if ok() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("attente : %s", quoi)
	}
	lire := func() string { b, _ := os.ReadFile(journal); return string(b) }
	enAttente := func() bool { p.muEntree.Lock(); defer p.muEntree.Unlock(); return p.enAttente }
	attendre("arrêt", enAttente)
	time.Sleep(1500 * time.Millisecond) // longer than the normal restart wait (1 s)
	if n := strings.Count(lire(), "start"); n != 1 {
		t.Fatalf("relancé tout seul : %d lancements", n)
	}
	s.mu.Lock()
	etat := string(p.dernier["state"])
	s.mu.Unlock()
	if !strings.Contains(etat, `"state":"locked"`) {
		t.Fatalf("état gardé : %s", etat)
	}
	// Automatic or non-login commands don't wake it.
	if err := p.envoyer([]byte(`{"cmd":"conversations","auto":true}`)); !errors.Is(err, errPontStoppe) {
		t.Fatalf("conversations : %v", err)
	}
	if err := p.envoyer([]byte(`{"cmd":"login","auto":true}`)); !errors.Is(err, errPontStoppe) {
		t.Fatalf("login auto : %v", err)
	}
	login := `{"cmd":"login","accepte_risque":true,"cookies":{"__Host-sc-a-auth-session":"x"}}`
	if err := p.envoyer([]byte(login)); err != nil {
		t.Fatalf("login : %v", err)
	}
	attendre("login transmis", func() bool { return strings.Contains(lire(), login) })
	attendre("prêt", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return p.pret })
	if n := strings.Count(lire(), "start"); n != 2 {
		t.Fatalf("lancements : %d", n)
	}
	_ = p.envoyer([]byte(`{"cmd":"quit"}`))
}

// Snapchat's cookies never reach the log.
func TestMasquerCookiesSnapchat(t *testing.T) {
	cas := []string{
		`commande illisible : {"cmd":"login","accepte_risque":true,"cookies":{"__Host-sc-a-auth-session":"SESSIONSECRET","sc-a-nonce":"NONCESECRET","jasette_cookie_hosts":"{\"__Host-sc-a-auth-session\":\"accounts.snapchat.com\"}"}}`,
		`{"__Host-sc-a-auth-session":"SESSIONSECRET"}`,
		`requête : Cookie: __Host-sc-a-auth-session=SESSIONSECRET; sc-a-nonce=NONCESECRET`,
		`en-tête __Host-sc-a-auth-session=SESSIONSECRET; autre`,
		`sc-a-nonce=NONCESECRET`,
		`authorization: Bearer eyJhbGciOiJIUzI1NiJ9.SECRETTOKEN`,
	}
	for _, l := range cas {
		m := masquerSecrets(l)
		for _, secret := range []string{"SESSIONSECRET", "NONCESECRET", "SECRETTOKEN"} {
			if strings.Contains(m, secret) {
				t.Fatalf("secret %q visible : %s", secret, m)
			}
		}
	}
	for _, l := range []string{`[snapchat] disc-a-b=1 ok`, `nouvelle version du bundle (12 fichiers)`} {
		if masquerSecrets(l) != l {
			t.Fatalf("ligne ordinaire changée : %s", masquerSecrets(l))
		}
	}
}
