package main

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"go.mau.fi/mautrix-signal/pkg/libsignalgo"
	"go.mau.fi/mautrix-signal/pkg/signalmeow"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/events"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
	"google.golang.org/protobuf/encoding/protojson"
)

// The build overlay extends signalmeow's already decrypted, unblocked Call
// event. Builds without that API retain the notice-only behaviour.
type nativeCallEvent interface {
	NativeSignalData() (*signalpb.CallMessage, uint32)
}
type wireCall struct {
	msg    *signalpb.CallMessage
	source uint32
	ts     uint64
}
type nativeSession struct {
	cli              *signalmeow.Client
	conv, key, owner string
	video            bool
	offer            *wireCall
	ch               chan any
	cancel           context.CancelFunc
}

func (c *nativeSession) post(x any) {
	select {
	case c.ch <- x:
	default:
		c.cancel()
	}
}
func (c *nativeSession) notify(op string, body any) {
	if c.owner == "" {
		return
	}
	emit("call", map[string]any{"action": "native", "conv": c.conv, "call_id": c.key, "target": c.owner, "native_data": map[string]any{"op": op, "body": body}})
}
func (p *Pont) launchNative(c *nativeSession) {
	ctx, cancel := context.WithCancel(p.ctx)
	c.cli = p.cli
	c.ch = make(chan any, 128)
	c.cancel = cancel
	p.native = c
	go c.run(ctx, p)
}
func wireID(m *signalpb.CallMessage) uint64 {
	if m == nil || m.Opaque != nil {
		return 0
	}
	// Independent protobuf fields are not a oneof. Do not allow a second
	// operation to escape the per-call ID and ownership checks.
	count := 0
	for _, ok := range []bool{m.Offer != nil, m.Answer != nil, m.Hangup != nil, m.Busy != nil, len(m.IceUpdate) > 0} {
		if ok {
			count++
		}
	}
	if count != 1 {
		return 0
	}
	switch {
	case m.GetOffer() != nil:
		return m.Offer.GetId()
	case m.GetAnswer() != nil:
		return m.Answer.GetId()
	case m.GetHangup() != nil:
		return m.Hangup.GetId()
	case m.GetBusy() != nil:
		return m.Busy.GetId()
	case len(m.GetIceUpdate()) > 0:
		id := m.IceUpdate[0].GetId()
		for _, v := range m.IceUpdate {
			if v.GetId() != id {
				return 0
			}
		}
		return id
	}
	return 0
}
func (p *Pont) nativeIncoming(e *events.Call, now time.Time) bool {
	raw, ok := any(e).(nativeCallEvent)
	if !ok {
		return false
	}
	m, src := raw.NativeSignalData()
	if m == nil {
		return false
	}
	id := wireID(m)
	if id == 0 || src == 0 || e.Outgoing || e.Info.ChatID != e.Info.Sender.String() {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	conv := e.Info.ChatID
	if !p.ready || p.cli == nil || e.Info.Sender == p.me {
		return true
	}
	if m.DestinationDeviceId != nil && int(m.GetDestinationDeviceId()) != p.cli.Store.DeviceID {
		return true
	}
	ts := e.Info.ServerTimestamp
	if ts == 0 {
		ts = e.Timestamp
	}
	frame := wireCall{m, src, ts}
	if p.native != nil {
		if p.native.conv == conv && m.Offer == nil {
			p.native.post(frame)
		}
		return true
	}
	if m.Offer == nil || len(m.Offer.Opaque) == 0 {
		return true
	}
	age := now.Sub(time.UnixMilli(int64(ts)))
	if age < -5*time.Second || age >= 30*time.Second || p.callInvite.conv == conv && p.callInvite.timestamp >= e.Timestamp {
		return true
	}
	if p.convs[conv] == nil && p.contacts[conv] == nil {
		return true
	}
	p.callInvite = signalInvite{conv: conv, timestamp: e.Timestamp, until: now.Add(30 * time.Second)}
	name := p.contactName(conv)
	if name == "" {
		name = "Signal"
	}
	c := &nativeSession{key: strconv.FormatUint(id, 10), conv: conv, offer: &frame, video: m.Offer.GetType() == signalpb.CallMessage_Offer_OFFER_VIDEO_CALL}
	p.launchNative(c)
	emit("call", map[string]any{"action": "ring", "conv": conv, "call_id": c.key, "video": c.video, "name": name, "notice": true, "native_call": true, "remaining": (30*time.Second - max(age, 0)).Milliseconds()})
	return true
}

func (p *Pont) callCommand(cmd Cmd) {
	if cmd.CallID == "" || len(cmd.CallID) > 128 || cmd.Conv == "" || len(cmd.Native) > 65536 {
		return
	}
	if cmd.Endpoint == "" {
		cmd.Endpoint = "local"
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if cmd.Action == "start" {
		_, enabled := any(&events.Call{}).(nativeCallEvent)
		sid, group, err := parseConv(cmd.Conv)
		if !enabled || !p.ready || p.cli == nil || p.native != nil || err != nil || group != "" || sid.Type != libsignalgo.ServiceIDTypeACI || sid.UUID == p.me || p.convs[cmd.Conv] == nil {
			emit("call", map[string]any{"action": "failed", "conv": cmd.Conv, "call_id": cmd.CallID, "target": cmd.Endpoint, "reason": "unavailable"})
			return
		}
		p.launchNative(&nativeSession{key: cmd.CallID, conv: cmd.Conv, owner: cmd.Endpoint, video: cmd.Video})
	} else if c := p.native; c != nil && cmd.CallID == c.key && cmd.Conv == c.conv {
		c.post(cmd)
	}
}

func (c *nativeSession) prepare(ctx context.Context) error {
	cli := c.cli
	sid, _, err := parseConv(c.conv)
	if err != nil {
		return err
	}
	remote, err := cli.Store.IdentityKeyStore.GetIdentityKey(ctx, sid)
	if err != nil || remote == nil {
		return errors.New("identity unavailable")
	}
	peer := remote.TrySerialize()
	self := cli.Store.ACIIdentityKeyPair.GetIdentityKey().TrySerialize()
	if len(self) != 33 || len(peer) != 33 {
		return errors.New("identity unavailable")
	}
	// RingRTC expects the public identities without libsignal's type byte.
	// Only the selected endpoint receives the ephemeral relay credentials.
	resp, err := cli.AuthedWS.SendRequest(ctx, "GET", "/v2/calling/relays", nil, nil)
	if err != nil || resp.GetStatus() != 200 {
		return errors.New("relay unavailable")
	}
	var cfg struct {
		Relays []struct {
			Hostname, Username, Password string
			Urls, UrlsWithIps            []string
		}
	}
	if json.Unmarshal(resp.GetBody(), &cfg) != nil {
		return errors.New("invalid relay")
	}
	var ice []map[string]any
	for _, r := range cfg.Relays {
		for i, urls := range [][]string{r.UrlsWithIps, r.Urls} {
			if len(urls) == 0 {
				continue
			}
			v := map[string]any{"urls": urls, "username": r.Username, "password": r.Password}
			if i == 0 && r.Hostname != "" {
				v["hostname"] = r.Hostname
			}
			ice = append(ice, v)
		}
	}
	if len(ice) == 0 {
		return errors.New("no relay")
	}
	c.notify("init", map[string]any{"local": cli.Store.ACI.String(), "remote": sid.UUID.String(), "device": cli.Store.DeviceID, "sender": peer[1:], "receiver": self[1:], "ice": ice, "incoming": c.offer != nil, "video": c.video})
	return nil
}

func (c *nativeSession) deliver(w wireCall) error {
	b, err := (protojson.MarshalOptions{UseEnumNumbers: true}).Marshal(w.msg)
	if err != nil || len(b) > 65536 {
		return errors.New("invalid frame")
	}
	age := max(0, (time.Now().UnixMilli()-int64(w.ts))/1000)
	c.notify("signal", map[string]any{"source": w.source, "age": age, "message": json.RawMessage(b)})
	return nil
}
func (c *nativeSession) run(ctx context.Context, p *Pont) {
	reason := "ended"
	var id uint64
	if c.offer != nil {
		id = wireID(c.offer.msg)
	}
	remote := false
	send := func(m *signalpb.CallMessage) bool {
		req, done := context.WithTimeout(ctx, 8*time.Second)
		defer done()
		return p.sendContent(req, c.cli, c.conv, &signalpb.Content{Content: &signalpb.Content_CallMessage{CallMessage: m}}) == nil
	}
	defer func() {
		if !remote && (c.owner != "" || reason == "rejected") && id != 0 && ctx.Err() == nil {
			why := signalpb.CallMessage_Hangup_HANGUP_NORMAL
			if reason == "rejected" {
				why = signalpb.CallMessage_Hangup_HANGUP_DECLINED
			}
			send(&signalpb.CallMessage{Hangup: &signalpb.CallMessage_Hangup{Id: &id, Type: &why}})
		}
		c.cancel()
		p.mu.Lock()
		if p.native == c {
			p.native = nil
		}
		p.mu.Unlock()
		emit("call", map[string]any{"conv": c.conv, "call_id": c.key, "action": "end", "reason": reason, "notice": true})
	}()
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	prep := func() bool {
		req, done := context.WithTimeout(ctx, 10*time.Second)
		defer done()
		return c.prepare(req) == nil
	}
	if c.offer == nil {
		if !prep() {
			reason = "network"
			return
		}
	} else {
		timer.Reset(30 * time.Second)
	}
	var pending []wireCall
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			reason = "timeout"
			return
		case event := <-c.ch:
			switch v := event.(type) {
			case Cmd:
				if c.owner == "" {
					if v.Action == "reject" {
						reason = "rejected"
						return
					}
					if v.Action != "accept" {
						continue
					}
					c.owner = v.Endpoint
					emit("call", map[string]any{"conv": c.conv, "call_id": c.key, "action": "taken", "except": c.owner, "notice": true})
					timer.Reset(time.Minute)
					if !prep() || c.deliver(*c.offer) != nil {
						reason = "network"
						return
					}
					for _, w := range pending {
						if c.deliver(w) != nil {
							reason = "invalid"
							return
						}
					}
					pending = nil
					continue
				}
				if c.owner != v.Endpoint {
					continue
				}
				switch v.Action {
				case "hangup":
					return
				case "alive":
					timer.Reset(time.Minute)
				case "native":
					var d struct {
						Op      string
						Message json.RawMessage
					}
					var msg signalpb.CallMessage
					if json.Unmarshal(v.Native, &d) != nil || d.Op != "signal" || protojson.Unmarshal(d.Message, &msg) != nil {
						reason = "invalid"
						return
					}
					got := wireID(&msg)
					if got == 0 || msg.Answer != nil && c.offer == nil || msg.Offer != nil && (id != 0 || c.offer != nil || c.video != (msg.Offer.GetType() == signalpb.CallMessage_Offer_OFFER_VIDEO_CALL)) {
						reason = "invalid"
						return
					}
					if id == 0 && msg.Offer != nil {
						id = got
					}
					if got != id {
						reason = "invalid"
						return
					}
					if !send(&msg) {
						reason = "network"
						return
					}
					if msg.Hangup != nil {
						remote = true
						return
					}
				}
			case wireCall:
				if id == 0 || wireID(v.msg) != id {
					continue
				}
				if c.owner == "" {
					if v.msg.Hangup != nil || v.msg.Busy != nil {
						remote = true
						return
					}
					if len(pending) < 64 {
						pending = append(pending, v)
					}
					continue
				}
				if c.deliver(v) != nil {
					reason = "invalid"
					return
				}
				if v.msg.Hangup != nil || v.msg.Busy != nil {
					remote = true
					return
				}
			}
		}
	}
}
