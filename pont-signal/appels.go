package main

import (
	"strconv"
	"time"

	"go.mau.fi/mautrix-signal/pkg/signalmeow/events"
)

// signalmeow exposes a ring flag and sender, without the RingRTC offer
// or its call identifier. Scope a short notice to the sender and timestamp.
type signalInvite struct {
	conv      string
	timestamp uint64
	until     time.Time
}

func (p *Pont) phoneUpdate(e *events.Call, now time.Time) {
	conv := e.Info.ChatID
	if e.Outgoing || conv == "" || e.Timestamp == 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	c := &p.callInvite
	if !e.IsRinging {
		if c.conv == conv && e.Timestamp >= c.timestamp && now.Before(c.until) {
			c.until = now
			emit("call", map[string]any{"action": "end", "conv": conv, "call_id": strconv.FormatUint(c.timestamp, 10), "notice": true})
		}
		return
	}
	age := now.Sub(time.UnixMilli(int64(e.Timestamp)))
	if age < -5*time.Second || age >= 30*time.Second || now.Before(c.until) || (c.conv == conv && e.Timestamp <= c.timestamp) {
		return
	}
	name := p.contactName(conv)
	if name == "" {
		name = "Signal"
	}
	left := 30*time.Second - max(age, 0)
	*c = signalInvite{conv, e.Timestamp, now.Add(left)}
	emit("call", map[string]any{"action": "ring", "conv": conv, "call_id": strconv.FormatUint(e.Timestamp, 10), "name": name, "video": e.IsVideo, "remaining": left.Milliseconds(), "notice": true})
}
