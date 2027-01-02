package main

import (
	"bytes"
	"encoding/json"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/events"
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
	p := &Pont{}
	send := func(who string, age time.Duration, ring, outgoing bool) {
		p.phoneUpdate(&events.Call{Info: events.MessageInfo{ChatID: who}, Timestamp: uint64(now.Add(-age).UnixMilli()), IsRinging: ring, Outgoing: outgoing}, now)
	}
	send("x", time.Minute, true, false)
	send("self", 0, true, true)
	send("x", time.Second, true, false)
	send("x", time.Second, true, false)
	send("other", 0, false, false)
	send("x", 0, false, false)
	send("x", time.Second, true, false)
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
