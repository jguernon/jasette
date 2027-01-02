package main

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func roundTrip(t *testing.T, raw string) string {
	t.Helper()
	j, err := fromSDP(raw)
	if err != nil {
		t.Fatal(err)
	}
	data, err := xml.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	var peer jingle
	if err = xml.Unmarshal(data, &peer); err != nil {
		t.Fatal(err)
	}
	text, err := peer.toSDP()
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// Optional adapter for essais/appels.py. Only synthetic media, via private pipes.
func TestJingleMedia(t *testing.T) {
	if os.Getenv("JASETTE_JINGLE_TEST") != "1" {
		t.Skip("offscreen integration only")
	}
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 65536))
	if err != nil {
		t.Fatal(err)
	}
	var result string
	switch os.Getenv("JASETTE_JINGLE_DIRECTION") {
	case "encode":
		j, e := fromSDP(string(raw))
		if e != nil {
			t.Fatal(e)
		}
		j.SID, j.Action = "test", "session-initiate"
		if os.Getenv("JASETTE_JINGLE_ROLE") == "responder" {
			j.Action = "session-accept"
		}
		content, e := xml.Marshal(j)
		if e != nil {
			t.Fatal(e)
		}
		result = `<iq xmlns="jabber:client" type="set" id="test">` + string(content) + `</iq>`
	case "decode":
		wire, e := serialiser(lire(string(raw)))
		if e != nil {
			t.Fatal(e)
		}
		var iq stIQ
		var j jingle
		if xml.Unmarshal(wire, &iq) != nil || xml.Unmarshal(iq.Inner, &j) != nil {
			t.Fatal("Jingle illisible")
		}
		result, e = j.toSDP()
		if e != nil {
			t.Fatal(e)
		}
	default:
		result = roundTrip(t, string(raw))
	}
	if err = json.NewEncoder(os.Stdout).Encode(result); err != nil {
		t.Fatal(err)
	}
}

const audioSDP = "v=0\r\no=- 1 1 IN IP4 0.0.0.0\r\ns=-\r\nt=0 0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\nc=IN IP4 0.0.0.0\r\na=mid:0\r\na=ice-ufrag:abc123\r\na=ice-pwd:abcdefghijklmnopqrstuvwxyz\r\na=fingerprint:sha-256 AA:BB\r\na=setup:actpass\r\na=rtcp-mux\r\na=rtpmap:111 opus/48000/2\r\na=candidate:123 1 udp 100 192.0.2.1 5000 typ host\r\n"

func TestJingleSDP(t *testing.T) {
	text := roundTrip(t, audioSDP)
	for _, key := range []string{"a=mid:0", "opus/48000/2", "a=candidate:123 1 UDP", "a=setup:actpass"} {
		if !strings.Contains(text, key) {
			t.Fatal(key)
		}
	}
	j, _ := fromSDP(audioSDP)
	j.Contents[0].RTP.Payloads[0].Name = "opus\r\na=bad"
	if _, err := j.toSDP(); err == nil {
		t.Fatal("injection SDP")
	}
	j.Contents[0].RTP.Payloads[0].Name = "opus"
	j.Contents[0].ICE.Fingerprint = nil
	if _, err := j.toSDP(); err == nil {
		t.Fatal("DTLS absent")
	}
}
func waitSent(t *testing.T, f *fausseLiaison, key string) {
	t.Helper()
	for i := 0; i < 200; i++ {
		for _, s := range f.tous() {
			if strings.Contains(s, key) {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("stanza absente", key)
}
func TestJingleCalls(t *testing.T) {
	for _, incoming := range []bool{false, true} {
		t.Run(map[bool]string{false: "outgoing", true: "incoming"}[incoming], func(t *testing.T) {
			p, f, c := pontConnecte(t)
			room := "elle@exemple.org"
			p.conv(room)
			f.repondre = func(string) string {
				return `<iq type="result"><services xmlns="urn:xmpp:extdisco:2"><service type="stun" host="stun.example.org" port="3478"/></services></iq>`
			}
			cmd := func(action, owner string) {
				p.commande(Cmd{Cmd: "call", Conv: room, CallCommand: CallCommand{CallID: "sid1", Endpoint: owner, Action: action, SDP: audioSDP}})
			}
			msg := func(action, extra string) {
				p.recu([]byte(`<message type="chat" from="elle@exemple.org/mobile">` + extra + `<` + action + ` xmlns="urn:xmpp:jingle-message:0" id="sid1"><description xmlns="urn:xmpp:jingle:apps:rtp:1" media="audio"/></` + action + `></message>`))
			}
			iq := func(action, from string) bool {
				j, _ := fromSDP(audioSDP)
				j.SID = "sid1"
				j.Action = action
				raw, _ := xml.Marshal(j)
				return strings.Contains(p.recu([]byte(`<iq type="set" from="`+from+`" id="xyz">`+string(raw)+`</iq>`)), `type="result"`)
			}
			event := func(a string) map[string]any {
				return c.attendre(t, a, func(v map[string]any) bool { return v["ev"] == "call" && v["action"] == a })
			}
			if incoming {
				msg("propose", `<delay xmlns="urn:xmpp:delay"/>`)
				if p.call != nil {
					t.Fatal("ring on replay")
				}
				msg("propose", "")
				event("ring")
				cmd("accept", "phone")
				cmd("accept", "pc")
				if event("taken")["except"] != "phone" {
					t.Fatal("owner")
				}
				waitSent(t, f, "<proceed")
				if !iq("session-initiate", room+"/mobile") {
					t.Fatal("initiate")
				}
			} else {
				cmd("start", "phone")
				waitSent(t, f, "<propose")
				msg("proceed", "")
			}
			if v := event("prepare"); v["target"] != "phone" || v["ice"] == nil {
				t.Fatal("prepare")
			}
			cmd("hangup", "pc")
			if iq("session-terminate", room+"/other") {
				t.Fatal("wrong peer")
			}
			cmd("sdp", "phone")
			if incoming {
				waitSent(t, f, "session-accept")
			} else {
				waitSent(t, f, "session-initiate")
				if !iq("session-accept", room+"/mobile") {
					t.Fatal("accept")
				}
				if event("answer")["target"] != "phone" {
					t.Fatal("answer")
				}
			}
			cmd("hangup", "phone")
			event("end")
			waitSent(t, f, "session-terminate")
		})
	}
}

func TestJingleResources(t *testing.T) {
	for _, mode := range []string{"direct", "both", "offline", "room", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			p, f, c := pontConnecte(t)
			room := "contact@example.org"
			if mode != "unknown" {
				p.conv(room)
			}
			if mode == "room" {
				salonRejoint(p, room)
			}
			presence := func(resource, typ string) {
				p.recu([]byte(`<presence from="` + room + "/" + resource + `" type="` + typ + `"/>`))
			}
			presence("desk", "")
			if mode == "offline" {
				presence("desk", "unavailable")
			}
			if mode == "both" {
				presence("phone", "")
			}
			f.repondre = func(raw string) string {
				var iq stIQ
				if xml.Unmarshal([]byte(raw), &iq) != nil {
					return ""
				}
				if !strings.Contains(raw, nsDiscoInfo) {
					return `<iq type="result"/>`
				}
				features := ""
				for _, ns := range []string{nsJingle, nsICE, nsDTLS, nsRTP} {
					features += `<feature var="` + ns + `"/>`
				}
				if iq.To == room+"/phone" {
					features += `<feature var="` + nsJMI + `"/>`
				}
				return `<iq type="result" from="` + iq.To + `"><query xmlns="` + nsDiscoInfo + `">` + features + `</query></iq>`
			}
			send := func(a string) {
				p.callCommand(Cmd{Conv: room, CallCommand: CallCommand{Action: a, CallID: "ref", SDP: audioSDP}})
			}
			send("start")
			switch mode {
			case "room", "unknown":
				if len(f.tous()) != 0 || p.call != nil {
					t.Fatal("invalid destination")
				}
				return
			case "direct":
				c.attendre(t, "prepare", func(v map[string]any) bool { return v["action"] == "prepare" })
				send("sdp")
				waitSent(t, f, "session-initiate")
				f.contient(t, `to="contact@example.org/desk"`, "session-initiate")
				send("hangup")
				waitSent(t, f, "session-terminate")
			default:
				waitSent(t, f, "<propose")
				f.contient(t, `to="contact@example.org"`, "<propose")
				send("hangup")
				waitSent(t, f, "<retract")
			}
		})
	}
}

func TestJingleDirectIncoming(t *testing.T) {
	p, f, c := pontConnecte(t)
	room := "person@example.org"
	p.conv(room)
	j, _ := fromSDP(audioSDP)
	j.Action, j.SID = "session-initiate", "abc"
	content, _ := xml.Marshal(j)
	receive := func(from string) string {
		return p.recu([]byte(`<iq from="` + from + `" type="set" id="a">` + string(content) + `</iq>`))
	}
	if !strings.Contains(receive("unknown@example.org/a"), `type="error"`) || len(c.evs()) != 0 {
		t.Fatal("unknown caller")
	}
	if !strings.Contains(receive(room+"/a"), `type="result"`) {
		t.Fatal("direct call")
	}
	if evs := c.evs(); len(evs) != 1 || evs[0]["action"] != "ring" || evs[0]["offer"] != nil || evs[0]["sdp"] != nil {
		t.Fatal("private offer")
	}
	p.callCommand(Cmd{Conv: room, CallCommand: CallCommand{CallID: "abc", Action: "reject"}})
	waitSent(t, f, "session-terminate")
	f.contient(t, "<decline/>")
}

func TestJingleRelayScope(t *testing.T) {
	p, f, _ := pontConnecte(t)
	for _, source := range []string{"example.org", "other.example.org"} {
		f.repondre = func(string) string {
			return `<iq type="result" from="` + source + `"><services xmlns="urn:xmpp:extdisco:2"><service type="turn" host="relay.example.org" username="test" password="test" transport="udp"/><service type="turn" host="bad/host"/><service type="turns" host="missing.example.org"/></services></iq>`
		}
		got := discoverICE(p.ctx, f, "example.org")
		if source == "example.org" {
			if len(got) != 1 || got[0]["urls"] != "turn:relay.example.org:3478?transport=udp" {
				t.Fatal("TURN")
			}
		} else if len(got) != 0 {
			t.Fatal("wrong domain")
		}
	}
}

func TestJingleTrickleBeforeAccept(t *testing.T) {
	p, _, events := pontConnecte(t)
	room := "person@example.org"
	p.conv(room)
	send := func(j *jingle) bool {
		b, err := xml.Marshal(j)
		if err != nil {
			t.Fatal(err)
		}
		answer := p.recu([]byte(`<iq from="person@example.org/mobile" type="set" id="z">` + string(b) + `</iq>`))
		return strings.Contains(answer, `type="result"`)
	}
	j, _ := fromSDP(audioSDP)
	j.Action, j.SID = "session-initiate", "a1"
	if !send(j) {
		t.Fatal("offer")
	}
	j.Action = "transport-info"
	m := &j.Contents[0]
	m.RTP = nil
	m.ICE.Fingerprint = nil
	invalid := m.ICE.Candidates[0]
	invalid.IP = "not-an-address"
	m.ICE.Candidates = append(m.ICE.Candidates, invalid)
	if !send(j) {
		t.Fatal("trickle")
	}
	if len(events.evs()) != 1 {
		t.Fatal("candidate broadcast before answer")
	}
	p.callCommand(Cmd{Conv: room, CallCommand: CallCommand{Action: "accept", Endpoint: "fold", CallID: "a1"}})
	ev := events.attendre(t, "ICE", func(v map[string]any) bool { return v["action"] == "candidates" })
	if ev["target"] != "fold" || len(ev["candidates"].([]any)) != 1 {
		t.Fatal("candidate routing")
	}
	if !send(&jingle{Action: "session-terminate", SID: "a1"}) {
		t.Fatal("terminate")
	}
	if send(j) {
		t.Fatal("late candidates")
	}
}

func TestJingleNoVideoUpgrade(t *testing.T) {
	p, _, ev := pontConnecte(t)
	p.conv("peer@example.org")
	p.recu([]byte(`<message from="peer@example.org/phone"><propose xmlns="urn:xmpp:jingle-message:0" id="a"><description xmlns="urn:xmpp:jingle:apps:rtp:1" media="audio"/></propose></message>`))
	p.callCommand(Cmd{Conv: "peer@example.org", CallCommand: CallCommand{CallID: "a", Action: "accept"}})
	j, _ := fromSDP(audioSDP)
	j.Action, j.SID = "session-initiate", "a"
	video := j.Contents[0]
	video.Name = "1"
	video.RTP = &description{Media: "video", Mux: &struct{}{}, Payloads: []payload{{ID: 96, Name: "VP8", Rate: 90000}}}
	j.Contents = append(j.Contents, video)
	data, _ := xml.Marshal(j)
	got := p.recu([]byte(`<iq type="set" from="peer@example.org/phone" id="123">` + string(data) + `</iq>`))
	if !strings.Contains(got, `type="error"`) {
		t.Fatal("unapproved video")
	}
	p.mu.Lock()
	p.finishCall("offline")
	p.mu.Unlock()
	for _, e := range ev.evs() {
		if e["action"] == "prepare" {
			t.Fatal("camera requested")
		}
	}
}
