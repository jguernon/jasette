package main

import "testing"

func TestAppelRoutagePrive(t *testing.T) {
	for _, svc := range []string{"matrix", "xmpp", "signal", "telegram"} {
		t.Run(svc, func(t *testing.T) {
			a := &Client{callEndpoint: "pc", evs: make(chan []byte, 5)}
			b := &Client{callEndpoint: "fold", evs: make(chan []byte, 5)}
			s := &Serveur{clients: map[*Client]struct{}{a: {}, b: {}}}
			p := &Pont{srv: s, svc: svc}
			for _, test := range []struct {
				data     string
				pc, fold int
			}{
				{`{"ev":"call","action":"ring"}`, 1, 1},
				{`{"ev":"call","action":"taken","except":"fold"}`, 1, 0},
				{`{"ev":"call","action":"prepare","target":"fold","offer":"sdp"}`, 0, 1},
				{`{"ev":"call","action":"answer","sdp":"sdp"}`, 0, 0},
				{`{"ev":"call","action":"native","target":"pc","native_data":{"op":"init"}}`, 1, 0},
				{`{"ev":"call","action":"native","native_data":{"op":"init"}}`, 0, 0},
				{`{"ev":"call","action":"end"}`, 1, 1},
			} {
				p.recu([]byte(test.data))
				if len(a.evs) != test.pc || len(b.evs) != test.fold {
					t.Fatalf("routing %s: pc=%d fold=%d", test.data, len(a.evs), len(b.evs))
				}
				if len(a.evs) > 0 {
					<-a.evs
				}
				if len(b.evs) > 0 {
					<-b.evs
				}
			}
		})
	}
}
