package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type cleanRecorder chan []byte

func (w cleanRecorder) Write(b []byte) (int, error) { w <- b; return len(b), nil }
func (cleanRecorder) Close() error                  { return nil }

func cleanFixture(t *testing.T) (*Pont, *Client, cleanRecorder) {
	t.Helper()
	s := &Serveur{}
	w := make(cleanRecorder, 5)
	p := &Pont{srv: s, svc: "google", cleanPath: filepath.Join(t.TempDir(), "config.json"), cleanCap: true, pret: true, entree: w, cache: &Cache{convs: map[string]*convCache{"1": {items: []msgCache{{id: "x"}, {id: "photo"}}}, "2": {items: []msgCache{{id: "x"}}}}}}
	c := &Client{srv: s, evs: make(chan []byte, 50)}
	s.clients = map[*Client]struct{}{c: {}}
	s.ponts = map[string]*Pont{p.svc: p}
	return p, c, w
}

func TestCleanCycle(t *testing.T) {
	p, c, w := cleanFixture(t)
	const now = int64(100000)
	const deadline = now + 1440*60000
	p.configureClean(c, []byte(`{"conv":"1","action":"flag","id":"photo","flagged":true}`), now)
	p.checkClean(deadline)
	if p.clean["1"].Run != 0 {
		t.Fatal("flag armed a timer")
	}
	p.configureClean(c, []byte(`{"conv":"1","action":"set","minutes":1440,"keep_flagged":true}`), now)
	data, err := os.ReadFile(p.cleanPath)
	var restored map[string]cleanPlan
	if err != nil || json.Unmarshal(data, &restored) != nil || restored["1"].Next != deadline || !slices.Equal(restored["1"].Flags, []string{"photo"}) {
		t.Fatal("bad persisted schedule")
	}
	p.checkClean(deadline - 1)
	if p.clean["1"].Run != 0 {
		t.Fatal("early dispatch")
	}
	p.checkClean(deadline + 1)
	p.checkClean(deadline + 2)
	select {
	case b := <-w:
		var job struct {
			Cmd, Conv  string
			Until, Run int64
			Protected  []string
		}
		if json.Unmarshal(b, &job) != nil || job.Cmd != "auto_clean_run" || job.Conv != "1" || job.Run != deadline+1 || job.Until != deadline || !slices.Equal(job.Protected, []string{"photo"}) {
			t.Fatalf("invalid job: %s", b)
		}
	case <-time.After(time.Second):
		t.Fatal("not dispatched")
	}
	p.configureClean(c, []byte(`{"conv":"1","action":"flag","id":"photo","flagged":false}`), deadline+2)
	if len(p.clean["1"].Flags) != 1 {
		t.Fatal("changed during run")
	}
	p.finishClean("1", deadline, true, []string{"x"}, deadline+2)
	if p.clean["1"].Last != 0 || len(p.cache.convs["1"].items) != 2 {
		t.Fatal("accepted stale result")
	}
	p.handleClean("1", deadline+1, false, true, []string{"x", "photo"}, deadline+3)
	if p.clean["1"].Run == 0 || p.clean["1"].Last != 0 || len(p.cache.convs["1"].items) != 1 || p.cache.convs["1"].items[0].id != "photo" || len(p.cache.convs["2"].items) != 1 {
		t.Fatal("wrong progress or cache")
	}
	p.finishClean("1", deadline+1, true, nil, deadline+4)
	plan := p.clean["1"]
	if plan.Last != deadline+4 || plan.Next != plan.Last+1440*60000 || !slices.Equal(plan.Removed, []string{"x"}) {
		t.Fatalf("wrong final state: %#v", plan)
	}
	p.configureClean(c, []byte(`{"conv":"1","action":"set","minutes":0,"keep_flagged":true}`), deadline+5)
	p.checkClean(plan.Next)
	if p.clean["1"].Run != 0 || p.clean["1"].Next != 0 {
		t.Fatal("disabled timer ran")
	}
	p.forgetClean()
	if len(p.clean) > 0 {
		t.Fatal("account change retained settings")
	}
}

func TestCleanFailureAndExplicitAll(t *testing.T) {
	p, c, w := cleanFixture(t)
	for _, raw := range []string{`{"conv":"1","action":"set","minutes":5}`, `{"conv":"1","action":"set","minutes":2,"keep_flagged":false}`, `{"conv":"1","action":"flag","id":"tmp_1","flagged":true}`} {
		p.configureClean(c, []byte(raw), 1)
	}
	if len(p.clean) != 0 {
		t.Fatal("invalid change persisted")
	}
	p.configureClean(c, []byte(`{"conv":"1","action":"flag","id":"photo","flagged":true}`), 1)
	p.configureClean(c, []byte(`{"conv":"1","action":"set","minutes":5,"keep_flagged":false}`), 1)
	p.checkClean(300001)
	select {
	case b := <-w:
		var cmd struct{ Protected []string }
		if json.Unmarshal(b, &cmd) != nil || len(cmd.Protected) != 0 {
			t.Fatal("all not respected")
		}
	case <-time.After(time.Second):
		t.Fatal("not dispatched")
	}
	p.recu([]byte(`{"ev":"auto_clean_result","conv":"1","run":300001,"ok":false,"removed":["photo"]}`))
	state := p.clean["1"]
	if state.Last != 0 || state.Failure != "failure" || state.Run != 0 || len(state.Flags) > 0 || len(state.Removed) != 1 {
		t.Fatalf("bad partial failure: %#v", state)
	}
	p.cleanPath = filepath.Join(t.TempDir(), "missing", "invalid")
	p.configureClean(c, []byte(`{"conv":"1","action":"set","minutes":1440,"keep_flagged":false}`), 2)
	if p.clean["1"].Minutes != 5 {
		t.Fatal("applied failed write")
	}
}

func TestCleanScope(t *testing.T) {
	p, _, _ := cleanFixture(t)
	p.svc = "telegram"
	if p.cleanSupported("c123") || !p.cleanSupported("g123") || !p.cleanSupported("u123") {
		t.Fatal("bad Telegram scope")
	}
	p.svc = "whatsapp"
	if p.cleanSupported("status@broadcast") || !p.cleanSupported("123@g.us") {
		t.Fatal("bad WhatsApp scope")
	}
	p.cleanCap = false
	if p.cleanSupported("123@g.us") {
		t.Fatal("legacy bridge")
	}
	p.cleanCap = true
	p.demo = true
	if p.cleanSupported("123@g.us") {
		t.Fatal("demo")
	}
}

func TestCleanRestore(t *testing.T) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	p, c, _ := cleanFixture(t)
	p.initClean()
	p.configureClean(c, []byte(`{"conv":"1","action":"flag","id":"photo","flagged":true}`), 1)
	p.configureClean(c, []byte(`{"conv":"1","action":"set","minutes":5,"keep_flagged":true}`), 1)
	restarted := &Pont{svc: "google"}
	restarted.initClean()
	plan := restarted.clean["1"]
	if plan.Next != 300001 || !plan.Keep || !slices.Equal(plan.Flags, []string{"photo"}) {
		t.Fatal("lost protection on restart")
	}
	if err := os.WriteFile(p.cleanPath, []byte(`{"1":{"minutes":5,"next":1}}`), 0600); err != nil {
		t.Fatal(err)
	}
	corrupt := &Pont{svc: "google"}
	corrupt.initClean()
	if corrupt.cleanPath != "" || len(corrupt.clean) != 0 {
		t.Fatal("armed an incomplete schedule")
	}
}
