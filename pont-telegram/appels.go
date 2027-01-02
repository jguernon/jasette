package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/gotd/td/tg"
)

type telegramInvite struct {
	id   int64
	conv string
}
type telegramAPI interface {
	MessagesGetDhConfig(context.Context, *tg.MessagesGetDhConfigRequest) (tg.MessagesDhConfigClass, error)
	PhoneRequestCall(context.Context, *tg.PhoneRequestCallRequest) (*tg.PhonePhoneCall, error)
	PhoneReceivedCall(context.Context, tg.InputPhoneCall) (bool, error)
	PhoneAcceptCall(context.Context, *tg.PhoneAcceptCallRequest) (*tg.PhonePhoneCall, error)
	PhoneConfirmCall(context.Context, *tg.PhoneConfirmCallRequest) (*tg.PhonePhoneCall, error)
	PhoneSendSignalingData(context.Context, *tg.PhoneSendSignalingDataRequest) (bool, error)
	PhoneDiscardCall(context.Context, *tg.PhoneDiscardCallRequest) (tg.UpdatesClass, error)
}
type nativeSession struct {
	api              telegramAPI
	conv, key, owner string
	video            bool
	user             tg.InputUser
	incoming         *tg.PhoneCallRequested
	ch               chan any
	cancel           context.CancelFunc
	// Below this point only the per-call goroutine accesses these fields.
	peer      tg.InputPhoneCall
	state     string
	protocol  tg.PhoneCallProtocol
	connected time.Time
}

func (c *nativeSession) notify(op string, data any) {
	if c.owner != "" {
		emit("call", map[string]any{"conv": c.conv, "call_id": c.key, "action": "native", "target": c.owner, "native_data": map[string]any{"op": op, "body": data}})
	}
}
func (p *Pont) nativeUpdate(v any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if c := p.native; c != nil {
		c.post(v)
	}
}
func (c *nativeSession) post(v any) {
	select {
	case c.ch <- v:
	default:
		c.cancel()
	}
}
func (p *Pont) launchNative(c *nativeSession) {
	ctx, cancel := context.WithCancel(p.ctx)
	c.ch = make(chan any, 128)
	c.cancel = cancel
	p.native = c
	go c.run(ctx, p)
}
func (p *Pont) phoneUpdate(call tg.PhoneCallClass, now time.Time) {
	if call == nil || call.GetID() == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	id := call.GetID()
	if c := p.native; c != nil {
		c.post(call)
		return
	}
	v, ok := call.(*tg.PhoneCallRequested)
	if !ok {
		if p.callInvite.id == id && p.api == nil {
			emit("call", map[string]any{"action": "end", "conv": p.callInvite.conv, "call_id": strconv.FormatInt(id, 10), "notice": true})
		}
		return
	}
	age := now.Sub(time.Unix(int64(v.Date), 0))
	if v.AdminID <= 0 || p.me == 0 || v.ParticipantID != p.me || v.AdminID == p.me || age < -5*time.Second || age >= 30*time.Second || p.callInvite.id == id {
		return
	}
	conv := keyOf('u', v.AdminID)
	p.callInvite = telegramInvite{id: id, conv: conv}
	name := p.peerName(conv)
	if name == "" {
		name = "Telegram"
	}
	key := strconv.FormatInt(id, 10)
	fields := map[string]any{"action": "ring", "conv": conv, "call_id": key, "name": name, "video": v.Video, "remaining": (30*time.Second - max(age, 0)).Milliseconds(), "notice": true}
	if p.api != nil && p.authed && len(v.GAHash) == 32 {
		fields["native_call"] = true
		p.launchNative(&nativeSession{api: p.api, key: key, conv: conv, video: v.Video, incoming: v, peer: tg.InputPhoneCall{ID: id, AccessHash: v.AccessHash}})
	}
	emit("call", fields)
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
	c := p.native
	if cmd.Action == "start" {
		u := p.peers[cmd.Conv]
		kind, id, ok := splitKey(cmd.Conv)
		if c != nil || p.api == nil || !p.authed || !ok || kind != 'u' || id <= 0 || id == p.me || u == nil || u.Bot || u.Deleted || u.Self || u.Hash == 0 {
			emit("call", map[string]any{"conv": cmd.Conv, "call_id": cmd.CallID, "action": "failed", "target": cmd.Endpoint, "reason": "unavailable"})
			return
		}
		p.launchNative(&nativeSession{api: p.api, conv: cmd.Conv, key: cmd.CallID, owner: cmd.Endpoint, video: cmd.Video, user: tg.InputUser{UserID: id, AccessHash: u.Hash}})
		return
	}
	if c != nil && c.key == cmd.CallID && c.conv == cmd.Conv {
		c.post(cmd)
	}
}
func (c *nativeSession) prepare(ctx context.Context) error {
	resp, err := c.api.MessagesGetDhConfig(ctx, &tg.MessagesGetDhConfigRequest{RandomLength: 256})
	if err != nil {
		return err
	}
	d, ok := resp.(*tg.MessagesDhConfig)
	if !ok || len(d.P) != 256 || len(d.Random) != 256 {
		return errors.New("config")
	}
	var hash []byte
	if c.incoming != nil {
		hash = c.incoming.GAHash
	}
	c.state = "init"
	c.notify("init", map[string]any{"g": d.G, "p": d.P, "random": d.Random, "hash": hash, "incoming": c.incoming != nil, "video": c.video})
	return nil
}
func (c *nativeSession) handle(ctx context.Context, raw []byte) error {
	var d struct {
		Op             string
		Data           []byte
		Fingerprint    int64 `json:"fingerprint,string"`
		Min, Max       int
		P2P, Reflector bool
		Versions       []string
	}
	invalid := errors.New("invalid transition")
	if json.Unmarshal(raw, &d) != nil {
		return invalid
	}
	var result *tg.PhonePhoneCall
	var err error
	switch d.Op {
	case "init":
		if c.state != "init" || len(d.Versions) == 0 || len(d.Versions) > 32 || d.Min <= 0 || d.Max < d.Min {
			return invalid
		}
		c.protocol = tg.PhoneCallProtocol{UDPP2P: d.P2P, UDPReflector: d.Reflector, MinLayer: d.Min, MaxLayer: d.Max, LibraryVersions: d.Versions}
		if c.incoming != nil {
			if len(d.Data) == 0 || len(d.Data) > 256 {
				return invalid
			}
			c.state = "waiting"
			result, err = c.api.PhoneAcceptCall(ctx, &tg.PhoneAcceptCallRequest{Peer: c.peer, GB: d.Data, Protocol: c.protocol})
		} else {
			if len(d.Data) != 32 {
				return invalid
			}
			var b [4]byte
			if _, err = rand.Read(b[:]); err != nil {
				return err
			}
			req := &tg.PhoneRequestCallRequest{UserID: &c.user, RandomID: int(int32(binary.LittleEndian.Uint32(b[:]))), GAHash: d.Data, Protocol: c.protocol}
			req.SetVideo(c.video)
			c.state = "requested"
			result, err = c.api.PhoneRequestCall(ctx, req)
		}
	case "confirm":
		if c.state != "exchange" || c.incoming != nil || len(d.Data) == 0 || len(d.Data) > 256 {
			return invalid
		}
		c.state = "waiting"
		result, err = c.api.PhoneConfirmCall(ctx, &tg.PhoneConfirmCallRequest{Peer: c.peer, GA: d.Data, KeyFingerprint: d.Fingerprint, Protocol: c.protocol})
	case "signal":
		if c.state != "active" || len(d.Data) == 0 {
			return invalid
		}
		ok, e := c.api.PhoneSendSignalingData(ctx, &tg.PhoneSendSignalingDataRequest{Peer: c.peer, Data: d.Data})
		if e != nil || !ok {
			return errors.New("signaling")
		}
		return nil
	default:
		return invalid
	}
	if err != nil {
		return err
	}
	if result == nil || result.PhoneCall == nil {
		return invalid
	}
	if c.peer.ID == 0 {
		switch v := result.PhoneCall.(type) {
		case *tg.PhoneCallWaiting:
			c.peer = tg.InputPhoneCall{ID: v.ID, AccessHash: v.AccessHash}
		case *tg.PhoneCallAccepted:
			c.peer = tg.InputPhoneCall{ID: v.ID, AccessHash: v.AccessHash}
		default:
			return invalid
		}
	}
	return c.update(result.PhoneCall)
}

var errCallEnded = errors.New("ended")

func (c *nativeSession) update(v tg.PhoneCallClass) error {
	if c.peer.ID == 0 || v.GetID() != c.peer.ID {
		return nil
	}
	switch x := v.(type) {
	case *tg.PhoneCallEmpty, *tg.PhoneCallDiscarded:
		return errCallEnded
	case *tg.PhoneCallAccepted:
		if c.incoming != nil {
			return errCallEnded
		}
		if c.state == "requested" {
			c.state = "exchange"
			c.notify("exchange", map[string]any{"gb": x.GB})
		}
	case *tg.PhoneCall:
		if c.state == "active" {
			return nil
		}
		if c.state != "waiting" || x.Video != c.video {
			return errCallEnded
		}
		servers := []map[string]any{}
		for _, conn := range x.Connections {
			switch r := conn.(type) {
			case *tg.PhoneConnection:
				servers = append(servers, map[string]any{"id": strconv.FormatInt(r.ID, 10), "ip": r.IP, "ipv6": r.Ipv6, "port": r.Port, "tcp": r.TCP, "tag": r.PeerTag})
			case *tg.PhoneConnectionWebrtc:
				servers = append(servers, map[string]any{"id": strconv.FormatInt(r.ID, 10), "ip": r.IP, "ipv6": r.Ipv6, "port": r.Port, "stun": r.Stun, "turn": r.Turn, "username": r.Username, "password": r.Password})
			}
		}
		c.state = "active"
		c.notify("connect", map[string]any{"ga": x.GAOrB, "fingerprint": strconv.FormatInt(x.KeyFingerprint, 10), "servers": servers, "versions": x.Protocol.LibraryVersions, "p2p": x.P2PAllowed, "params": x.CustomParameters.Data})
	}
	return nil
}

func (c *nativeSession) run(ctx context.Context, p *Pont) {
	reason := "ended"
	remote := false
	defer func() {
		c.cancel()
		p.mu.Lock()
		if p.native == c {
			p.native = nil
		}
		p.mu.Unlock()
		emit("call", map[string]any{"conv": c.conv, "call_id": c.key, "action": "end", "reason": reason, "notice": true})
		if !remote && (c.owner != "" || reason == "rejected") && c.peer.ID != 0 {
			d := 0
			var why tg.PhoneCallDiscardReasonClass = &tg.PhoneCallDiscardReasonMissed{}
			if !c.connected.IsZero() {
				d = int(time.Since(c.connected).Seconds())
				why = &tg.PhoneCallDiscardReasonHangup{}
			}
			if reason == "rejected" {
				why = &tg.PhoneCallDiscardReasonBusy{}
			}
			end, done := context.WithTimeout(p.ctx, 5*time.Second)
			defer done()
			r := &tg.PhoneDiscardCallRequest{Peer: c.peer, Duration: d, Reason: why}
			r.SetVideo(c.video)
			_, _ = c.api.PhoneDiscardCall(end, r)
		}
	}()
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	begin, cancel := context.WithTimeout(ctx, 12*time.Second)
	if c.incoming != nil {
		timer.Reset(30 * time.Second)
		_, _ = c.api.PhoneReceivedCall(begin, c.peer)
	} else if c.prepare(begin) != nil {
		cancel()
		reason = "network"
		return
	}
	cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			reason = "timeout"
			return
		case msg := <-c.ch:
			switch v := msg.(type) {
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
					prep, done := context.WithTimeout(ctx, 12*time.Second)
					err := c.prepare(prep)
					done()
					if err != nil {
						reason = "network"
						return
					}
					continue
				}
				if v.Endpoint != c.owner {
					continue
				}
				switch v.Action {
				case "hangup":
					return
				case "alive":
					if c.state == "active" {
						if c.connected.IsZero() {
							c.connected = time.Now()
						}
						timer.Reset(time.Minute)
					}
				case "native":
					req, done := context.WithTimeout(ctx, 12*time.Second)
					err := c.handle(req, v.Native)
					done()
					if err != nil {
						remote = errors.Is(err, errCallEnded)
						if !remote {
							reason = "network"
						}
						return
					}
				}
			case tg.PhoneCallClass:
				if c.update(v) != nil {
					remote = true
					return
				}
			case *tg.UpdatePhoneCallSignalingData:
				if v.PhoneCallID == c.peer.ID && c.owner != "" && len(v.Data) <= 64000 {
					c.notify("signal", v.Data)
				}
			}
		}
	}
}
