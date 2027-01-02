package main

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"
)

// In-process server fixture. Exercise the production event dispatcher with
// synthetic signalling from two native calling engines. Never log the payload.
func TestNativeCallRouter(t *testing.T) {
	svc := os.Getenv("JASETTE_TEST_BRIDGE")
	if svc != "telegram" && svc != "signal" {
		t.Skip("native integration only")
	}
	a := &Client{callEndpoint: "pc", evs: make(chan []byte, 2)}
	b := &Client{callEndpoint: "fold", evs: make(chan []byte, 2)}
	other := &Client{callEndpoint: "other", evs: make(chan []byte, 2)}
	s := &Serveur{clients: map[*Client]struct{}{a: {}, b: {}, other: {}}}
	p := &Pont{srv: s, svc: svc}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 96<<10)
	out := json.NewEncoder(os.Stdout)
	for in.Scan() {
		var r struct {
			To   int
			Data json.RawMessage
		}
		if json.Unmarshal(in.Bytes(), &r) != nil || r.To < 0 || r.To > 1 || len(r.Data) == 0 {
			t.Fatal("invalid frame")
		}
		dst, src := a, b
		if r.To == 1 {
			dst, src = b, a
		}
		event, err := json.Marshal(map[string]any{"ev": "call", "action": "native", "conv": "fixture", "call_id": "local", "target": dst.callEndpoint, "native_data": r.Data})
		if err != nil {
			t.Fatal("encoding")
		}
		p.recu(event)
		if len(dst.evs) != 1 || len(src.evs) != 0 || len(other.evs) != 0 {
			t.Fatal("private call routing")
		}
		var reply struct {
			Svc string
			Ev  struct {
				Data json.RawMessage `json:"native_data"`
			}
		}
		if json.Unmarshal(<-dst.evs, &reply) != nil || reply.Svc != svc || len(reply.Ev.Data) == 0 {
			t.Fatal("bad envelope")
		}
		if out.Encode(reply.Ev.Data) != nil {
			t.Fatal("write failed")
		}
	}
	if in.Err() != nil {
		t.Fatal("invalid stream")
	}
}
