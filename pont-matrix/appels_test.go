package main

import (
	"encoding/json"
	"testing"
	"time"

	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

const roomCall = "!duo:hs.test"
const remoteUser = "@bob:hs.test"
const fakeSDP = "v=0\r\nm=audio 9 RTP/SAVPF 111\r\n"

func setupCall(t *testing.T) (*Pont, *fauxServeur, *sortieTest) {
	o := capturer(t)
	f := nouveauFaux(t)
	p := pontConnecte(t, f)
	s := nouveauSalon(roomCall)
	s.Direct = true
	s.Heroes = []string{remoteUser}
	s.Joined = 2
	p.salons[roomCall] = s
	t.Cleanup(func() {
		p.mu.Lock()
		if p.call != nil {
			p.finishCall("test")
		}
		p.mu.Unlock()
	})
	return p, f, o
}

func remoteCallEvent(p *Pont, kind event.Type, party string, fields map[string]any) {
	fields["call_id"] = "key"
	fields["party_id"] = party
	fields["version"] = "1"
	e := &event.Event{Type: kind, RoomID: id.RoomID(roomCall), Sender: id.UserID(remoteUser), Timestamp: time.Now().UnixMilli(), Content: event.Content{Raw: fields}}
	e.Mautrix.EventSource = event.SourceTimeline
	p.surEvenement(p.ctx, e)
}
func callAction(p *Pont, device, action, sdp string) {
	p.commande(Cmd{Cmd: "call", Conv: roomCall, CallCommand: CallCommand{Endpoint: device, Action: action, CallID: "key", SDP: sdp}})
}
func waitAction(t *testing.T, o *sortieTest, action string) map[string]any {
	return o.attendre(t, "call", func(v map[string]any) bool { return v["action"] == action })
}
func waitSignals(p *Pont) {
	p.mu.Lock()
	done := p.call.last
	p.mu.Unlock()
	if done != nil {
		<-done
	}
}

const signalPath = "PUT /_matrix/client/v3/rooms/" + roomCall + "/send/m.call."

func TestAppelEntrant(t *testing.T) {
	p, f, o := setupCall(t)
	f.json(signalPath+"answer/", 200, `{"event_id":"$answer"}`)
	f.json("GET /_matrix/client/v3/voip/turnServer", 200, `{"username":"u","password":"turn-test","uris":["turn:relay.test"]}`)
	invite := map[string]any{"offer": map[string]any{"type": "offer", "sdp": fakeSDP}, "lifetime": float64(60000)}
	remoteCallEvent(p, event.CallInvite, "other", invite)
	ring := waitAction(t, o, "ring")
	if ring["offer"] != nil || ring["ice"] != nil || ring["name"] == nil {
		t.Fatal("ring must not include media credentials")
	}
	callAction(p, "fold", "accept", "")
	callAction(p, "pc", "accept", "")
	callAction(p, "pc", "hangup", "")
	ready := waitAction(t, o, "prepare")
	if ready["offer"] != fakeSDP || ready["target"] != "fold" || ready["ice"] == nil {
		t.Fatal("wrong recipient or missing TURN")
	}
	if waitAction(t, o, "taken")["except"] != "fold" {
		t.Fatal("winning device silenced")
	}
	callAction(p, "fold", "sdp", fakeSDP)
	waitSignals(p)
	var data map[string]any
	if json.Unmarshal(f.corpsDe(signalPath+"answer/"), &data) != nil || data["call_id"] != "key" || data["version"] != "1" {
		t.Fatal("missing Matrix answer")
	}
	remoteCallEvent(p, event.CallHangup, "unrelated", map[string]any{})
	if p.call == nil {
		t.Fatal("wrong party ended call")
	}
	remoteCallEvent(p, event.CallHangup, "other", map[string]any{})
	if p.call != nil || len(p.msgs[roomCall]) > 0 {
		t.Fatal("stale session or signalling stored as message")
	}
}
func TestAppelSortant(t *testing.T) {
	p, f, o := setupCall(t)
	f.json(signalPath, 200, `{"event_id":"$invite"}`)
	f.json(signalPath+"select_answer/", 200, `{"event_id":"$select"}`)
	callAction(p, "pc", "start", "")
	waitAction(t, o, "prepare")
	callAction(p, "pc", "sdp", fakeSDP)
	waitSignals(p)
	var data map[string]any
	if json.Unmarshal(f.corpsDe(signalPath), &data) != nil || data["invitee"] != remoteUser || data["offer"] == nil {
		t.Fatal("missing Matrix invitation")
	}
	remoteCallEvent(p, event.CallCandidates, "b", map[string]any{"candidates": []any{}})
	remoteCallEvent(p, event.CallAnswer, "b", map[string]any{"answer": map[string]any{"type": "answer", "sdp": fakeSDP}})
	waitSignals(p)
	if waitAction(t, o, "answer")["target"] != "pc" || waitAction(t, o, "candidates")["target"] != "pc" {
		t.Fatal("wrong target")
	}
	if json.Unmarshal(f.corpsDe(signalPath+"select_answer/"), &data) != nil || data["selected_party_id"] != "b" {
		t.Fatal("missing answer selection")
	}
	callAction(p, "pc", "alive", "")
	p.mu.Lock()
	c := p.call
	p.mu.Unlock()
	callAction(p, "pc", "hangup", "")
	<-c.last
	if p.call != nil || !f.a(signalPath+"hangup/") {
		t.Fatal("hangup not sent")
	}
}
func TestAppelIgnoreGroupeExpireEtAutreDestinataire(t *testing.T) {
	p, _, o := setupCall(t)
	m := map[string]any{"offer": map[string]any{"type": "offer", "sdp": fakeSDP}, "lifetime": float64(0)}
	remoteCallEvent(p, event.CallInvite, "a", m)
	m["lifetime"] = float64(60000)
	m["invitee"] = "@else:hs.test"
	remoteCallEvent(p, event.CallInvite, "a", m)
	delete(m, "invitee")
	p.salons[roomCall].Joined = 3
	remoteCallEvent(p, event.CallInvite, "a", m)
	if len(o.evenements()) != 0 {
		t.Fatal("unexpected invitation")
	}
	callAction(p, "pc", "start", "")
	if waitAction(t, o, "failed")["target"] != "pc" {
		t.Fatal("missing refusal")
	}
}
