package main

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
)

func TestT2De(t *testing.T) {
	for in, want := range map[string]string{
		"@t2_abc123:reddit.com": "t2_abc123",
		"t2_x":                  "t2_x",
		"@t2_:reddit.com":       "",
		"@t5_abc:reddit.com":    "",
		"@t2_A?b:reddit.com":    "",
		"":                      "",
	} {
		if got := t2De(in); got != want {
			t.Errorf("t2De(%q) = %q, attendu %q", in, got, want)
		}
	}
}

// The directory: one request per person per day, 10 requests per minute,
// a pause that doubles after a refusal, the cache on disk (0600).
func TestAnnuaire(t *testing.T) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	now := time.Date(2026, 11, 26, 10, 0, 0, 0, time.Local)
	a := nouvelAnnuaire()
	a.maintenant = func() time.Time { return now }

	if n := a.demander([]string{"@t2_a:reddit.com", "@t2_a:reddit.com", "@pas_t2:reddit.com", "sr:x"}, nil); n != 1 {
		t.Fatalf("demander : %d", n)
	}
	if n := a.demander([]string{"@t2_a:reddit.com", "sr:quebec"}, map[string]string{"sr:quebec": "Quebec"}); n != 1 {
		t.Fatalf("en file déjà, ou subreddit : %d", n)
	}
	// People first, batched; then the subreddit alone.
	if l := a.prochain(); len(l) != 1 || l[0] != "@t2_a:reddit.com" {
		t.Fatalf("lot : %v", l)
	}
	a.resultat([]string{"@t2_a:reddit.com"}, map[string]string{"@t2_a:reddit.com": "https://i.redd.it/a.png"}, nil)
	if l := a.prochain(); len(l) != 1 || l[0] != "sr:quebec" {
		t.Fatalf("lot du subreddit : %v", l)
	}
	if u, ajour := a.url("@t2_a:reddit.com"); u != "https://i.redd.it/a.png" || !ajour {
		t.Fatalf("url : %q %v", u, ajour)
	}
	// Already requested today: nothing more.
	if n := a.demander([]string{"@t2_a:reddit.com"}, nil); n != 0 {
		t.Fatal("redemandée le même jour")
	}
	// The cache on disk, 0600, read back by another directory.
	st, err := os.Stat(photosPath())
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("photos.json : %v %v", err, st)
	}
	b := nouvelAnnuaire()
	b.maintenant = a.maintenant
	if u, ajour := b.url("@t2_a:reddit.com"); u == "" || !ajour {
		t.Fatal("cache du disque non relu")
	}
	// The next day: the old address still works, but will be requested again.
	now = now.Add(24 * time.Hour)
	if u, ajour := b.url("@t2_a:reddit.com"); u == "" || ajour {
		t.Fatal("photo d'hier prise pour à jour")
	}
	if n := b.demander([]string{"@t2_a:reddit.com"}, nil); n != 1 {
		t.Fatal("photo d'hier pas redemandée")
	}

	// 10 requests per minute at most.
	for i := 0; i < photosParMinute; i++ {
		if d := a.attente(); d != 0 {
			t.Fatalf("requête %d retenue (%v)", i, d)
		}
	}
	if d := a.attente(); d <= 0 || d > time.Minute {
		t.Fatalf("11e requête de la minute permise (%v)", d)
	}
	now = now.Add(time.Minute)
	if d := a.attente(); d != 0 {
		t.Fatalf("une minute plus tard : %v", d)
	}
	// A refusal: the batch stays queued, 5 min pause, then 10.
	a.resultat([]string{"sr:quebec"}, nil, os.ErrPermission)
	if l := a.prochain(); len(l) != 1 {
		t.Fatal("lot refusé perdu")
	}
	if d := a.attente(); d != photosPauseMin {
		t.Fatalf("pause : %v", d)
	}
	a.resultat([]string{"sr:quebec"}, nil, os.ErrPermission)
	if a.pause != 2*photosPauseMin || a.refusees != 2 {
		t.Fatalf("pause doublée : %v, refusées %d", a.pause, a.refusees)
	}
	a.oublier()
	if _, err := os.Stat(photosPath()); err == nil {
		t.Fatal("photos.json gardé après oubli")
	}
}

// journal: a safe buffer for the bridge's log.
type journal struct {
	mu sync.Mutex
	b  strings.Builder
}

func (j *journal) Write(p []byte) (int, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.b.Write(p)
}

func (j *journal) String() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.b.String()
}

func TestPhotosContreFauxServeur(t *testing.T) {
	sortie := capturer(t)
	jl := &journal{}
	log = zerolog.New(jl).Level(zerolog.InfoLevel)
	f := nouveauFaux(t)
	redditBase, matrixBase = f.srv.URL, f.srv.URL
	hoteEssai = f.srv.URL
	t.Cleanup(func() { hoteEssai = "" })
	ctx, annule := context.WithCancel(context.Background())
	defer annule()
	p := newPont(ctx)
	p.rest.gap = time.Millisecond
	p.cdn.gap = time.Millisecond

	go p.login(map[string]string{"reddit_session": "SECRETSESS", "csrf_token": "c5rf"})
	sortie.attendre(t, func(e map[string]any) bool { return e["ev"] == "state" && e["state"] == "ready" })

	// The one-to-one conversation (alice) gets Reddit's photo; carl (the
	// request) has none; me: avatar_moi; the subreddit: its icon.
	sortie.attendre(t, func(e map[string]any) bool { return e["ev"] == "avatar" && e["conv"] == "!dm:reddit.com" })
	sortie.attendre(t, func(e map[string]any) bool { return e["ev"] == "avatar_moi" && e["service"] == "reddit" })
	sortie.attendre(t, func(e map[string]any) bool { return e["ev"] == "avatar" && e["conv"] == "sr:quebecgames" })

	// The authors in a subreddit room: sender_avatar after the request.
	p.messages(Cmd{Conv: "!sr:reddit.com"})
	sortie.attendre(t, func(e map[string]any) bool {
		return e["ev"] == "sender_avatar" && e["id"] == "@t2_b:reddit.com"
	})

	// A list requested again requests nothing (today's cache).
	p.listConversations(false)
	time.Sleep(300 * time.Millisecond)
	if p.photos.demander([]string{"@t2_a:reddit.com", "@t2_c:reddit.com"}, nil) != 0 {
		t.Fatal("photos redemandées le même jour")
	}
	f.mu.Lock()
	vus := map[string]int{}
	for _, lot := range f.graphql {
		for _, id := range lot {
			vus[id]++
		}
	}
	abouts := append([]string(nil), f.abouts...)
	f.mu.Unlock()
	for id, n := range vus {
		if n != 1 {
			t.Errorf("%s demandé %d fois", id, n)
		}
	}
	if vus["t2_a"] != 1 || vus["t2_moi"] != 1 || vus["t2_b"] != 1 || vus["t2_c"] != 1 {
		t.Fatalf("personnes demandées : %v", vus)
	}
	if len(abouts) != 1 || abouts[0] != "QuebecGames" {
		t.Fatalf("subreddits demandés : %v", abouts)
	}

	// Media: v3 refused (404), then the authenticated v1 route.
	p.download(Cmd{MediaID: "mxc://reddit.com/img404"})
	md := sortie.attendre(t, func(e map[string]any) bool { return e["ev"] == "media" && e["media_id"] == "mxc://reddit.com/img404" })
	if md["path"] == nil {
		t.Fatalf("média v1 : %v", md)
	}
	f.mu.Lock()
	medias := strings.Join(f.medias, ",")
	f.mu.Unlock()
	if !strings.Contains(medias, "v3 img404,v1 img404") {
		t.Fatalf("voies du média : %s", medias)
	}

	// The log: a summary at Info, with no signed address, cookie or token.
	j := jl.String()
	if !strings.Contains(j, "photos Reddit : bilan") || !strings.Contains(j, "icône de subreddit : bilan") {
		t.Fatalf("bilan absent du journal : %s", j)
	}
	for _, secret := range []string{"SIGNATURE123", "SECRETSESS", "c5rf", ".signature", "/img/"} {
		if strings.Contains(j, secret) {
			t.Fatalf("journal : %q présent : %s", secret, j)
		}
	}
	for _, e := range sortie.evs() {
		for _, v := range e {
			if s, ok := v.(string); ok && strings.Contains(s, "SIGNATURE123") {
				t.Fatalf("adresse signée émise : %v", e)
			}
		}
	}
}

// A moderation room (reddit_modmail): a group in the inbox,
// even if a subreddit is named in it, and no « type peu connu » (little-known type).
func TestModmail(t *testing.T) {
	jl := &journal{}
	log = zerolog.New(jl).Level(zerolog.InfoLevel)
	s := &salon{ID: "!mm", Type: "reddit_modmail", Subreddit: "QuebecGames", Name: "[join] I would like to join r/QuebecGames"}
	if s.sorte() != sorteGroupe {
		t.Fatalf("classe : %s", s.sorte())
	}
	c := s.convOut("@t2_moi:reddit.com", nil)
	if c.Large || c.Kind != "" || !c.Group {
		t.Fatalf("conversation : %+v", c)
	}
	p := newPont(context.Background())
	p.noterType(s)
	if strings.Contains(jl.String(), "peu connu") {
		t.Fatal("avertissement pour reddit_modmail")
	}
}
