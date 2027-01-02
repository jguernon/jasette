package main

// XEP-0353, XEP-0166. The server only routes signalling. Only the
// first paired device accepting the call gets the offer and candidates.
import (
	"context"
	"encoding/xml"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
)

type xmppCall struct {
	proposed                                  bool
	room, key, owner, peer, offer             string
	incoming, video, prepared, sent, answered bool
	timer                                     *time.Timer
	deadline                                  time.Time
	last                                      chan struct{}
	pending                                   []map[string]any
}

type jmi struct {
	From    string     `xml:"from,attr"`
	Type    string     `xml:"type,attr"`
	Delay   *struct{}  `xml:"urn:xmpp:delay delay"`
	Propose *jmiAction `xml:"urn:xmpp:jingle-message:0 propose"`
	Proceed *jmiAction `xml:"urn:xmpp:jingle-message:0 proceed"`
	Retract *jmiAction `xml:"urn:xmpp:jingle-message:0 retract"`
	Reject  *jmiAction `xml:"urn:xmpp:jingle-message:0 reject"`
}
type jmiAction struct {
	ID    string        `xml:"id,attr"`
	Media []description `xml:"urn:xmpp:jingle:apps:rtp:1 description"`
}
type CallCommand struct {
	Action   string `json:"action"`
	CallID   string `json:"call_id"`
	Endpoint string `json:"endpoint"`
	Video    bool   `json:"video"`
	SDP      string `json:"sdp"`
}

func (c *xmppCall) notify(action string, fields map[string]any) {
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

// Call state is protected by p.mu. Never hold it during network I/O.
func (p *Pont) finishCall(reason string) {
	c := p.call
	if c == nil {
		return
	}
	if c.timer != nil {
		c.timer.Stop()
	}
	p.call = nil
	c.notify("end", map[string]any{"reason": reason})
}
func (p *Pont) refreshCall() {
	c := p.call
	if c.timer != nil {
		c.timer.Stop()
	}
	c.deadline = time.Now().Add(time.Minute)
	c.timer = time.AfterFunc(time.Minute, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.call == c && !time.Now().Before(c.deadline) {
			p.stopCall("timeout")
		}
	})
}
func (p *Pont) signalCall(raw string, iq, final bool) {
	c, li := p.call, p.li
	prev, done := c.last, make(chan struct{})
	c.last = done
	go func() {
		defer close(done)
		if prev != nil {
			<-prev
		}
		p.mu.Lock()
		ok := li != nil && li == p.li && (final || p.call == c)
		p.mu.Unlock()
		if !ok {
			return
		}
		ctx, cancel := context.WithTimeout(p.ctx, 12*time.Second)
		defer cancel()
		var err error
		if iq {
			var rep []byte
			rep, err = li.iq(ctx, raw)
			if err == nil {
				err = iqErreur(rep)
			}
		} else {
			err = li.envoyer(ctx, raw)
		}
		if err != nil {
			p.mu.Lock()
			defer p.mu.Unlock()
			if c == p.call {
				p.finishCall("network")
			}
		}
	}()
}
func (p *Pont) sendJMI(action string) {
	c := p.call
	body := ""
	if action == "propose" {
		body = `<description xmlns="` + nsRTP + `" media="audio"/>`
		if c.video {
			body += `<description xmlns="` + nsRTP + `" media="video"/>`
		}
	}
	p.signalCall(`<message type="chat" id="`+randomID(8)+`"`+attrTo(c.peer)+`><`+action+` xmlns="`+nsJMI+`" id="`+esc(c.key)+`">`+body+`</`+action+`><store xmlns="urn:xmpp:hints"/></message>`, false, action == "retract" || action == "reject")
}
func (p *Pont) stopCall(reason string) {
	c := p.call
	if c.sent || c.offer != "" {
		cond := "success"
		if !c.answered {
			cond = "cancel"
			if c.incoming {
				cond = "decline"
			}
		}
		x := `<jingle xmlns="` + nsJingle + `" action="session-terminate" sid="` + esc(c.key) + `"><reason><` + cond + `/></reason></jingle>`
		p.signalCall(iqSet(randomID(8), c.peer, x), true, true)
	} else if c.incoming {
		p.sendJMI("reject")
	} else if c.proposed {
		p.sendJMI("retract")
	}
	p.finishCall(reason)
}

func (p *Pont) allowCall(room string) bool {
	if !p.pret || p.li == nil || p.sf == nil || room == p.moi || resourcePart(room) != "" || !strings.Contains(room, "@") {
		return false
	}
	if c := p.convs[room]; c != nil {
		return !c.MUC
	}
	_, ok := p.roster[room]
	return ok
}
func (p *Pont) ringCall(c *xmppCall) {
	p.call = c
	p.refreshCall()
	c.notify("ring", map[string]any{"name": p.nomContact(c.room), "video": c.video, "remaining": 60000})
}
func (p *Pont) jmiMessage(raw []byte) bool {
	if !strings.Contains(string(raw), nsJMI) {
		return false
	}
	var m jmi
	if xml.Unmarshal(raw, &m) != nil || (m.Propose == nil && m.Proceed == nil && m.Retract == nil && m.Reject == nil) {
		return false
	}
	if m.Delay != nil || resourcePart(m.From) == "" || (m.Type != "" && m.Type != "chat" && m.Type != "normal") {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	room := bareJID(m.From)
	if !p.allowCall(room) {
		return true
	}
	c := p.call
	if a := m.Propose; a != nil {
		if c != nil || !tokenSDP(a.ID) || len(a.ID) > 255 {
			return true
		}
		audio, video := false, false
		for _, r := range a.Media {
			audio = audio || r.Media == "audio"
			video = video || r.Media == "video"
		}
		if audio {
			p.ringCall(&xmppCall{room: room, peer: m.From, key: a.ID, incoming: true, video: video})
		}
		return true
	}
	if c == nil || room != c.room {
		return true
	}
	if c.incoming {
		if m.Retract != nil && m.Retract.ID == c.key && c.peer == m.From && c.offer == "" {
			p.finishCall("ended")
		}
	} else if c.proposed && c.peer == room {
		if m.Reject != nil && m.Reject.ID == c.key {
			p.finishCall("rejected")
		} else if m.Proceed != nil && m.Proceed.ID == c.key {
			c.peer = m.From
			p.prepareCall()
		}
	}
	return true
}

func (p *Pont) callCommand(cmd Cmd) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !tokenSDP(cmd.CallID) || len(cmd.CallID) > 255 || cmd.Conv == "" {
		return
	}
	owner := firstOf(cmd.Endpoint, "local")
	c := p.call
	if cmd.Action == "start" {
		next := &xmppCall{room: cmd.Conv, peer: cmd.Conv, key: cmd.CallID, owner: owner, video: cmd.Video}
		if c != nil || !p.allowCall(cmd.Conv) {
			next.notify("failed", map[string]any{"reason": "unavailable"})
			return
		}
		p.call = next
		p.refreshCall()
		p.discoverCallPeer()
		return
	}
	if c == nil || cmd.Conv != c.room || cmd.CallID != c.key || c.owner != "" && owner != c.owner {
		return
	}
	if c.owner == "" {
		switch cmd.Action {
		case "accept":
			c.owner = owner
			c.notify("taken", nil)
			if c.offer != "" {
				p.prepareCall()
			} else {
				p.sendJMI("proceed")
			}
		case "reject":
			p.stopCall("rejected")
		}
		return
	}
	switch cmd.Action {
	case "sdp":
		if c.sent || !c.prepared {
			return
		}
		j, err := fromSDP(cmd.SDP)
		if err != nil || j.video() != c.video {
			p.stopCall("invalid")
			return
		}
		self := p.moi + "/" + p.sf.Resource
		if l, ok := p.li.(liaisonMellium); ok {
			self = l.s.LocalAddr().String()
		}
		j.SID = c.key
		if c.incoming {
			j.Action, j.Initiator, j.Responder = "session-accept", c.peer, self
		} else {
			j.Action, j.Initiator = "session-initiate", self
		}
		data, err := xml.Marshal(j)
		if err != nil {
			p.stopCall("invalid")
			return
		}
		c.sent, c.answered = true, c.incoming
		p.signalCall(iqSet(randomID(8), c.peer, string(data)), true, false)
		p.refreshCall()
	case "alive":
		if c.answered {
			p.refreshCall()
		}
	case "hangup":
		p.stopCall("ended")
	}
}
func (j *jingle) video() bool {
	for _, m := range j.Contents {
		if m.RTP != nil && m.RTP.Media == "video" {
			return true
		}
	}
	return false
}
func (p *Pont) jingleIQ(iq stIQ) bool {
	var j jingle
	if resourcePart(iq.From) == "" || len(iq.Inner) > 128<<10 || xml.Unmarshal(iq.Inner, &j) != nil || !tokenSDP(j.SID) || len(j.SID) > 255 {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	room := bareJID(iq.From)
	if !p.allowCall(room) {
		return false
	}
	c := p.call
	if c != nil && (c.peer != iq.From || c.key != j.SID) {
		return false
	}
	if j.Action == "session-initiate" {
		if j.Initiator != "" && j.Initiator != iq.From {
			return false
		}
		if c != nil && (!c.incoming || c.owner == "" || c.offer != "" || j.video() != c.video) {
			return false
		}
		offer, err := j.toSDP()
		if err != nil {
			return false
		}
		if c == nil {
			p.ringCall(&xmppCall{room: room, peer: iq.From, key: j.SID, video: j.video(), incoming: true, offer: offer})
		} else {
			c.offer = offer
			p.prepareCall()
		}
		return true
	}
	if c == nil {
		return false
	}
	switch j.Action {
	case "session-terminate":
		p.finishCall("ended")
	case "session-info":
	case "session-accept":
		if c.incoming || !c.sent || c.answered || j.video() != c.video || j.Responder != "" && j.Responder != iq.From {
			return false
		}
		answer, err := j.toSDP()
		if err != nil {
			return false
		}
		c.answered = true
		c.notify("answer", map[string]any{"sdp": answer})
		p.refreshCall()
	case "transport-info":
		for _, m := range j.Contents {
			if !tokenSDP(m.Name) || len(m.Name) > 128 {
				return false
			}
			for _, cand := range m.ICE.Candidates {
				if v := cand.line(); v != "" && len(c.pending) < 128 {
					c.pending = append(c.pending, map[string]any{"candidate": v, "sdpMid": m.Name})
				}
			}
		}
		c.flush()
	default:
		return false
	}
	return true
}
func (c *xmppCall) flush() {
	if c.prepared && len(c.pending) > 0 {
		c.notify("candidates", map[string]any{"candidates": c.pending})
		c.pending = nil
	}
}

// XEP-0215. Only the local XMPP server can supply relay credentials.
type iceService struct {
	Type      string `xml:"type,attr"`
	Host      string `xml:"host,attr"`
	Port      uint16 `xml:"port,attr"`
	Transport string `xml:"transport,attr"`
	Username  string `xml:"username,attr"`
	Password  string `xml:"password,attr"`
}

func discoverICE(ctx context.Context, li liaison, domain string) []map[string]any {
	raw, err := li.iq(ctx, iqGet(randomID(8), domain, `<services xmlns="urn:xmpp:extdisco:2"/>`))
	var rep struct {
		From     string `xml:"from,attr"`
		Type     string `xml:"type,attr"`
		Services struct {
			Entries []iceService `xml:"service"`
		} `xml:"urn:xmpp:extdisco:2 services"`
	}
	if err != nil || xml.Unmarshal(raw, &rep) != nil || rep.Type != "result" || rep.From != "" && rep.From != domain {
		return nil
	}
	var ice []map[string]any
	for _, s := range rep.Services.Entries {
		if len(ice) >= 8 {
			break
		}
		if s.Type != "turn" && s.Type != "turns" && s.Type != "stun" || s.Host == "" || strings.ContainsAny(s.Host, "/?#@ \t\r\n") || strings.Contains(s.Host, ":") && net.ParseIP(s.Host) == nil {
			continue
		}
		if s.Transport != "" && s.Transport != "udp" && s.Transport != "tcp" {
			continue
		}
		if s.Port == 0 {
			s.Port = 3478
			if s.Type == "turns" {
				s.Port = 5349
			}
		}
		uri := s.Type + ":" + net.JoinHostPort(s.Host, strconv.Itoa(int(s.Port)))
		v := map[string]any{}
		if s.Type != "stun" {
			if s.Username == "" || s.Password == "" {
				continue
			}
			v["username"], v["credential"] = s.Username, s.Password
			if s.Transport != "" {
				uri += "?transport=" + s.Transport
			}
		}
		v["urls"] = uri
		ice = append(ice, v)
	}
	return ice
}
func (p *Pont) prepareCall() {
	c, li, domain := p.call, p.li, domainPart(p.moi)
	p.refreshCall()
	go func() {
		ctx, cancel := context.WithTimeout(p.ctx, 4*time.Second)
		defer cancel()
		ice := discoverICE(ctx, li, domain)
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.call != c || p.li != li {
			return
		}
		c.prepared = true
		c.notify("prepare", map[string]any{"ice": ice, "video": c.video, "offer": c.offer})
		c.flush()
	}()
}

// Track currently available endpoints only for known one-to-one contacts.
// No network requests or persistent addresses are made on a presence change.
func (p *Pont) callPresence(pr *stPresence) {
	room := bareJID(pr.From)
	c := p.convs[room]
	_, known := p.roster[room]
	if c != nil && c.MUC || c == nil && !known {
		return
	}
	if p.resources == nil {
		p.resources = make(map[string][]string)
	}
	list := p.resources[room]
	switch pr.Type {
	case "unavailable", "error":
		list = slices.DeleteFunc(list, func(v string) bool { return v == pr.From })
	case "", "available":
		if !slices.Contains(list, pr.From) && len(list) < 8 {
			list = append(list, pr.From)
		}
	default:
		return
	}
	if len(list) == 0 {
		delete(p.resources, room)
	} else {
		p.resources[room] = list
	}
}

// Some clients implement XEP-0166 directly, without XEP-0353. Prefer
// JMI when it is advertised so the contact can pick their device.
func (p *Pont) discoverCallPeer() {
	c, li := p.call, p.li
	peers := slices.Clone(p.resources[c.room])
	if len(peers) == 0 {
		c.proposed = true
		p.sendJMI("propose")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(p.ctx, 3*time.Second)
		defer cancel()
		type result struct {
			full        string
			jmi, direct bool
		}
		replies := make(chan result, len(peers))
		for _, peer := range peers {
			go func() {
				raw, err := li.iq(ctx, iqGet(randomID(8), peer, `<query xmlns="`+nsDiscoInfo+`"/>`))
				var resp stIQ
				var info stDiscoInfo
				var r result
				if err == nil && xml.Unmarshal(raw, &resp) == nil && resp.Type == "result" && resp.From == peer && xml.Unmarshal(raw, &info) == nil {
					r.full = peer
					r.jmi = info.feature(nsJMI)
					r.direct = info.feature(nsJingle) && info.feature(nsRTP) && info.feature(nsICE) && info.feature(nsDTLS) && (!c.video || info.feature("urn:xmpp:jingle:apps:rtp:video"))
				}
				replies <- r
			}()
		}
		var direct string
	loop:
		for range peers {
			select {
			case <-ctx.Done():
				break loop
			case reply := <-replies:
				if reply.jmi {
					direct = ""
					break loop
				}
				if reply.direct && direct == "" {
					direct = reply.full
				}
			}
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.call != c || p.li != li {
			return
		}
		if direct != "" && slices.Contains(p.resources[c.room], direct) {
			c.peer = direct
			p.prepareCall()
		} else {
			c.proposed = true
			p.sendJMI("propose")
		}
	}()
}
