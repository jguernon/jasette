package main

// Matrix VoIP v1, one-to-one. Only signalling crosses the bridge. WebRTC
// runs on the answering device. Calls are ephemeral and never go in history.
import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

type CallCommand struct {
	Action   string `json:"action"`
	CallID   string `json:"call_id"`
	Endpoint string `json:"endpoint"`
	Video    bool   `json:"video"`
	SDP      string `json:"sdp"`
}
type matrixCall struct {
	room, key, owner, peer, party, remote string
	offer                                 string
	video, incoming, sent, answered       bool
	pending                               []map[string]any
	timer                                 *time.Timer
	deadline                              time.Time
	last                                  chan struct{}
}

func (c *matrixCall) notify(action string, fields map[string]any) {
	if fields == nil {
		fields = map[string]any{}
	}
	fields["action"], fields["conv"], fields["call_id"] = action, c.room, c.key
	switch action {
	case "taken":
		fields["except"] = c.owner
	case "ring", "end":
	default:
		fields["target"] = c.owner
	}
	emit("call", fields)
}

// All call state changes are serialized under p.mu. No network I/O under it.
func (p *Pont) finishCall(reason string) {
	c := p.call
	if c.timer != nil {
		c.timer.Stop()
	}
	p.call = nil
	c.notify("end", map[string]any{"reason": reason})
}
func (p *Pont) expireCall(d time.Duration) {
	c := p.call
	c.deadline = time.Now().Add(d)
	if c.timer != nil {
		c.timer.Stop()
	}
	c.timer = time.AfterFunc(d, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.call == c && !time.Now().Before(c.deadline) {
			if c.sent {
				p.signalCall(event.CallHangup, map[string]any{"reason": "user_hangup"})
			}
			p.finishCall("timeout")
		}
	})
}

func (p *Pont) callPeer(s *salon) string {
	if s == nil || s.Invite || s.Space || s.ReadOnly || s.JoinRule == "public" || s.joints() != 2 || s.sorte(p.cx()) != sorteDirect || (s.Encrypted && p.crypto == nil) {
		return ""
	}
	others := s.autres(p.me)
	if len(others) != 1 {
		return ""
	}
	return others[0]
}

func (p *Pont) signalCall(kind event.Type, body map[string]any) {
	c, cli := p.call, p.cli
	body["call_id"], body["party_id"], body["version"] = c.key, c.party, "1"
	// A quick cancel must always be sent after its invitation, never before.
	prev, done := c.last, make(chan struct{})
	c.last = done
	go func() {
		defer close(done)
		if prev != nil {
			<-prev
		}
		p.mu.Lock()
		s := p.salons[c.room]
		valid := s != nil && cli != nil && p.cli == cli && (p.call == c || kind == event.CallHangup || kind == event.CallReject)
		encrypted := s != nil && s.Encrypted
		p.mu.Unlock()
		if !valid {
			return
		}
		ctx, cancel := context.WithTimeout(p.ctx, 15*time.Second)
		defer cancel()
		var err error
		if encrypted {
			// Fail closed if the SDK's room state has not caught up.
			ok := false
			if cli.StateStore != nil && cli.Crypto != nil {
				ok, err = cli.StateStore.IsEncrypted(ctx, id.RoomID(c.room))
			}
			if !ok || err != nil {
				p.mu.Lock()
				if p.call == c {
					p.finishCall("unavailable")
				}
				p.mu.Unlock()
				return
			}
		}
		_, err = cli.SendMessageEvent(ctx, id.RoomID(c.room), kind, body)
		if err != nil {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.call == c {
				p.finishCall("network")
			}
		}
	}()
}

func (p *Pont) prepareCall() {
	c, cli := p.call, p.cli
	go func() {
		var ice []map[string]any
		ctx, cancel := context.WithTimeout(p.ctx, 5*time.Second)
		defer cancel()
		if turn, err := cli.TurnServer(ctx); err == nil && turn != nil {
			for _, uri := range turn.URIs {
				if strings.HasPrefix(uri, "turn:") || strings.HasPrefix(uri, "turns:") {
					ice = append(ice, map[string]any{"urls": uri, "username": turn.Username, "credential": turn.Password})
				}
			}
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.call != c || cli != p.cli {
			return
		}
		c.notify("prepare", map[string]any{"ice": ice, "video": c.video, "offer": c.offer})
		p.flushCandidates()
	}()
}

func validSDP(s string) bool {
	return len(s) < 48000 && strings.HasPrefix(s, "v=0") && strings.Contains(s, "\nm=audio ")
}
func (p *Pont) callCommand(cmd Cmd) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(cmd.CallID) == 0 || len(cmd.CallID) > 255 || cmd.Conv == "" {
		return
	}
	owner := firstOf(cmd.Endpoint, "local")
	c := p.call
	if cmd.Action == "start" {
		peer := p.callPeer(p.salons[cmd.Conv])
		next := &matrixCall{key: cmd.CallID, room: cmd.Conv, owner: owner, peer: peer, party: rand.Text(), video: cmd.Video}
		if c != nil || peer == "" || p.cli == nil {
			next.notify("failed", map[string]any{"reason": "unavailable"})
			return
		}
		p.call = next
		p.expireCall(60 * time.Second)
		p.prepareCall()
		return
	}
	if c == nil || c.room != cmd.Conv || c.key != cmd.CallID || (c.owner != "" && c.owner != owner) {
		return
	}
	if c.owner == "" {
		switch cmd.Action {
		case "accept":
			if p.cli == nil || p.callPeer(p.salons[c.room]) != c.peer {
				p.finishCall("unavailable")
				return
			}
			c.owner = owner
			c.notify("taken", nil)
			p.prepareCall()
		case "reject":
			p.signalCall(event.CallReject, map[string]any{})
			p.finishCall("rejected")
		}
		return
	}
	switch cmd.Action {
	case "sdp":
		if c.sent || !validSDP(cmd.SDP) || (!c.video && strings.Contains(cmd.SDP, "\nm=video ")) || p.callPeer(p.salons[c.room]) != c.peer {
			p.finishCall("invalid")
			return
		}
		c.sent = true
		if c.incoming {
			c.answered = true
			p.signalCall(event.CallAnswer, map[string]any{"answer": map[string]string{"type": "answer", "sdp": cmd.SDP}})
		} else {
			p.signalCall(event.CallInvite, map[string]any{"lifetime": 60000, "invitee": c.peer, "offer": map[string]string{"type": "offer", "sdp": cmd.SDP}})
		}
		p.expireCall(60 * time.Second)
	case "alive":
		if c.answered {
			p.expireCall(60 * time.Second)
		}
	case "hangup":
		if c.sent {
			p.signalCall(event.CallHangup, map[string]any{"reason": "user_hangup"})
		} else if c.incoming {
			p.signalCall(event.CallReject, map[string]any{})
		}
		p.finishCall("ended")
	}
}

func (p *Pont) flushCandidates() {
	c := p.call
	if c.owner == "" || c.remote == "" {
		return
	}
	for _, m := range c.pending {
		if chaine(m, "party_id") == c.remote {
			c.notify("candidates", map[string]any{"candidates": m["candidates"]})
		}
	}
	c.pending = nil
}

func (p *Pont) callEvent(s *salon, ev *event.Event) {
	body := contenu(ev)
	key, party, from := chaine(body, "call_id"), chaine(body, "party_id"), string(ev.Sender)
	if key == "" || len(key) > 255 || party == "" || len(party) > 255 || redige(ev) || chaine(body, "version") != "1" {
		return
	}
	c := p.call
	if ev.Type.Type == "m.call.invite" {
		if c != nil || from == p.me || from == "" || from != p.callPeer(s) || p.cli == nil || body["conf_id"] != nil {
			return
		}
		if to := chaine(body, "invitee"); to != "" && to != p.me {
			return
		}
		lifetime, _ := body["lifetime"].(float64)
		age := time.Now().UnixMilli() - ev.Timestamp
		if age < -30000 || lifetime <= 0 {
			return
		}
		remaining := min(int64(lifetime), 60000) - max(age, 0)
		offer, _ := body["offer"].(map[string]any)
		sdp := chaine(offer, "sdp")
		if remaining <= 0 || chaine(offer, "type") != "offer" || !validSDP(sdp) {
			return
		}
		c = &matrixCall{room: s.ID, key: key, peer: from, party: rand.Text(), remote: party, incoming: true, offer: sdp, video: strings.Contains(sdp, "\nm=video ")}
		p.call = c
		p.expireCall(time.Duration(remaining) * time.Millisecond)
		c.notify("ring", map[string]any{"video": c.video, "name": s.nomDe(from), "remaining": remaining})
		return
	}
	if c == nil || c.key != key || s.ID != c.room {
		return
	}
	if from == p.me {
		if c.incoming && c.owner == "" && (ev.Type.Type == "m.call.answer" || ev.Type.Type == "m.call.reject") {
			p.finishCall("elsewhere")
		}
		return
	}
	if from != c.peer || (c.remote != "" && c.remote != party) {
		return
	}
	switch ev.Type.Type {
	case "m.call.answer":
		if c.incoming || !c.sent || c.answered {
			return
		}
		answer, _ := body["answer"].(map[string]any)
		sdp := chaine(answer, "sdp")
		if chaine(answer, "type") != "answer" || !validSDP(sdp) {
			return
		}
		c.remote, c.answered = party, true
		p.signalCall(event.CallSelectAnswer, map[string]any{"selected_party_id": party})
		c.notify("answer", map[string]any{"sdp": sdp})
		p.flushCandidates()
		p.expireCall(time.Minute)
	case "m.call.select_answer":
		if c.incoming && chaine(body, "selected_party_id") != c.party {
			p.finishCall("elsewhere")
		}
	case "m.call.candidates":
		if len(c.pending) < 32 {
			c.pending = append(c.pending, body)
			p.flushCandidates()
		}
	case "m.call.hangup":
		p.finishCall("ended")
	case "m.call.reject":
		if !c.answered {
			p.finishCall("rejected")
		}
	}
}
