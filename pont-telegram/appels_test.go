package main

import (
	"bytes"
	"encoding/json"
	"github.com/gotd/td/tg"
	"strings"
	"testing"
	"time"
)

func TestCallNotice(t *testing.T) {
	var buf bytes.Buffer
	outMu.Lock()
	old := out
	out = json.NewEncoder(&buf)
	outMu.Unlock()
	defer func() { outMu.Lock(); out = old; outMu.Unlock() }()
	now := time.Now()
	p := &Pont{me: 1}
	ring := func(id, sender int64, age time.Duration) {
		p.phoneUpdate(&tg.PhoneCallRequested{ID: id, ParticipantID: 1, AdminID: sender, Date: int(now.Add(-age).Unix()), Video: true, AccessHash: 123, GAHash: []byte("private")}, now)
	}
	ring(1, 1, 0)
	ring(2, 3, time.Minute)
	ring(3, 2, time.Second)
	ring(3, 2, time.Second)
	p.phoneUpdate(&tg.PhoneCallDiscarded{ID: 2}, now)
	p.phoneUpdate(&tg.PhoneCallDiscarded{ID: 3}, now)
	ring(3, 2, time.Second)
	outMu.Lock()
	text := buf.String()
	outMu.Unlock()
	var lines []map[string]any
	for _, s := range strings.Split(strings.TrimSpace(text), "\n") {
		var v map[string]any
		if json.Unmarshal([]byte(s), &v) != nil {
			t.Fatal("JSON")
		}
		if v["ev"] == "call" {
			lines = append(lines, v)
		}
	}
	if len(lines) != 2 || lines[0]["action"] != "ring" || lines[1]["action"] != "end" || lines[0]["notice"] != true || lines[0]["conv"] != lines[1]["conv"] || lines[0]["call_id"] != lines[1]["call_id"] || len(lines[0]) != 8 {
		t.Fatal(lines)
	}
}
