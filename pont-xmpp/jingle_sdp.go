package main

// XEP-0167 (RTP), XEP-0176 (ICE-UDP), XEP-0320 (DTLS) and XEP-0338
// (BUNDLE). Media stays with the browser. No fallback to plain RTP.
import (
	"encoding/xml"
	"fmt"
	"github.com/pion/sdp/v3"
	"net"
	"strconv"
	"strings"
)

const (
	nsJingle = "urn:xmpp:jingle:1"
	nsJMI    = "urn:xmpp:jingle-message:0"
	nsRTP    = "urn:xmpp:jingle:apps:rtp:1"
	nsICE    = "urn:xmpp:jingle:transports:ice-udp:1"
	nsDTLS   = "urn:xmpp:jingle:apps:dtls:0"
)

type jingle struct {
	XMLName   xml.Name `xml:"urn:xmpp:jingle:1 jingle"`
	Action    string   `xml:"action,attr"`
	SID       string   `xml:"sid,attr"`
	Initiator string   `xml:"initiator,attr,omitempty"`
	Responder string   `xml:"responder,attr,omitempty"`
	Group     *bundle  `xml:"urn:xmpp:jingle:apps:grouping:0 group"`
	Contents  []medium `xml:"content"`
}
type bundle struct {
	Semantics string     `xml:"semantics,attr"`
	Members   []groupRef `xml:"content"`
}
type groupRef struct {
	Name string `xml:"name,attr"`
}
type medium struct {
	Name    string       `xml:"name,attr"`
	Creator string       `xml:"creator,attr"`
	Senders string       `xml:"senders,attr,omitempty"`
	RTP     *description `xml:"urn:xmpp:jingle:apps:rtp:1 description"`
	ICE     iceTransport `xml:"urn:xmpp:jingle:transports:ice-udp:1 transport"`
}
type description struct {
	Media      string      `xml:"media,attr"`
	Payloads   []payload   `xml:"payload-type"`
	Mux        *struct{}   `xml:"rtcp-mux"`
	Sources    []rtpSource `xml:"urn:xmpp:jingle:apps:rtp:ssma:0 source"`
	Extensions []headerExt `xml:"urn:xmpp:jingle:apps:rtp:rtp-hdrext:0 rtp-hdrext"`
}
type headerExt struct {
	ID  string `xml:"id,attr"`
	URI string `xml:"uri,attr"`
}
type payload struct {
	ID         uint8         `xml:"id,attr"`
	Name       string        `xml:"name,attr"`
	Rate       uint32        `xml:"clockrate,attr"`
	Channels   string        `xml:"channels,attr,omitempty"`
	Parameters []rtpParam    `xml:"parameter"`
	Feedback   []rtpFeedback `xml:"urn:xmpp:jingle:apps:rtp:rtcp-fb:0 rtcp-fb"`
}
type rtpFeedback struct {
	Type string `xml:"type,attr"`
	Sub  string `xml:"subtype,attr,omitempty"`
}
type rtpSource struct {
	SSRC       uint32     `xml:"ssrc,attr"`
	Parameters []rtpParam `xml:"parameter"`
}
type rtpParam struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr,omitempty"`
}
type iceTransport struct {
	Ufrag       string         `xml:"ufrag,attr,omitempty"`
	Pwd         string         `xml:"pwd,attr,omitempty"`
	Fingerprint *fingerprint   `xml:"urn:xmpp:jingle:apps:dtls:0 fingerprint"`
	Candidates  []iceCandidate `xml:"candidate"`
}
type fingerprint struct {
	Hash   string `xml:"hash,attr"`
	Setup  string `xml:"setup,attr"`
	Digest string `xml:",chardata"`
}
type iceCandidate struct {
	ID         string `xml:"id,attr"`
	Foundation string `xml:"foundation,attr"`
	Component  int    `xml:"component,attr"`
	Protocol   string `xml:"protocol,attr"`
	IP         string `xml:"ip,attr"`
	Port       uint16 `xml:"port,attr"`
	Priority   uint32 `xml:"priority,attr"`
	Type       string `xml:"type,attr"`
	Generation int    `xml:"generation,attr"`
	Network    int    `xml:"network,attr"`
}

func (c iceCandidate) line() string {
	if c.Component != 1 || !strings.EqualFold(c.Protocol, "udp") || c.Port == 0 || c.Priority == 0 || !tokenSDP(c.Foundation) || (net.ParseIP(c.IP) == nil && !(strings.HasSuffix(c.IP, ".local") && tokenSDP(c.IP))) {
		return ""
	}
	switch c.Type {
	case "host", "relay", "srflx", "prflx":
	default:
		return ""
	}
	return fmt.Sprintf("candidate:%s 1 UDP %d %s %d typ %s", c.Foundation, c.Priority, c.IP, c.Port, c.Type)
}
func tokenSDP(s string) bool { return s != "" && !strings.ContainsAny(s, " \t\r\n\x00") }
func readCandidate(s string) (iceCandidate, bool) {
	f := strings.Fields(s)
	if len(f) < 8 || f[1] != "1" || f[6] != "typ" {
		return iceCandidate{}, false
	}
	port, e := strconv.ParseUint(f[5], 10, 16)
	if e != nil {
		return iceCandidate{}, false
	}
	priority, e := strconv.ParseUint(f[3], 10, 32)
	if e != nil {
		return iceCandidate{}, false
	}
	c := iceCandidate{ID: randomID(8), Foundation: f[0], Component: 1, Protocol: strings.ToLower(f[2]), IP: f[4], Port: uint16(port), Priority: uint32(priority), Type: f[7]}
	return c, c.line() != ""
}

func fromSDP(text string) (*jingle, error) {
	var d sdp.SessionDescription
	if len(text) > 64000 || d.Unmarshal([]byte(text)) != nil || len(d.MediaDescriptions) < 1 || len(d.MediaDescriptions) > 2 {
		return nil, fmt.Errorf("SDP invalide")
	}
	j := &jingle{Group: &bundle{Semantics: "BUNDLE"}}
	for _, m := range d.MediaDescriptions {
		get := func(k string) string {
			if v, ok := m.Attribute(k); ok {
				return v
			}
			v, _ := d.Attribute(k)
			return v
		}
		r := &description{Media: m.MediaName.Media, Mux: &struct{}{}}
		fp := strings.Fields(get("fingerprint"))
		if len(fp) != 2 || !tokenSDP(get("mid")) || (r.Media != "audio" && r.Media != "video") {
			return nil, fmt.Errorf("support DTLS ou média absent")
		}
		c := medium{Creator: "initiator", Name: get("mid"), Senders: "both", RTP: r}
		c.ICE = iceTransport{Ufrag: get("ice-ufrag"), Pwd: get("ice-pwd"), Fingerprint: &fingerprint{fp[0], get("setup"), fp[1]}}
		for _, a := range m.Attributes {
			switch a.Key {
			case "candidate":
				if cand, ok := readCandidate(a.Value); ok {
					c.ICE.Candidates = append(c.ICE.Candidates, cand)
				}
			case "extmap":
				f := strings.Fields(a.Value)
				if len(f) == 2 {
					r.Extensions = append(r.Extensions, headerExt{f[0], f[1]})
				}
			case "ssrc":
				num, rest, _ := strings.Cut(a.Value, " ")
				ssrc, e := strconv.ParseUint(num, 10, 32)
				if e != nil {
					continue
				}
				k, v, _ := strings.Cut(rest, ":")
				if k != "msid" && k != "cname" {
					continue
				}
				i := 0
				for i < len(r.Sources) && r.Sources[i].SSRC != uint32(ssrc) {
					i++
				}
				if i == len(r.Sources) {
					r.Sources = append(r.Sources, rtpSource{SSRC: uint32(ssrc)})
				}
				r.Sources[i].Parameters = append(r.Sources[i].Parameters, rtpParam{k, v})
			}
		}
		for _, v := range m.MediaName.Formats {
			n, e := strconv.ParseUint(v, 10, 7)
			if e != nil {
				continue
			}
			codec, e := d.GetCodecForPayloadType(uint8(n))
			if e != nil {
				continue
			}
			// Keep primary codecs, without RTX (which needs FID groups).
			switch strings.ToLower(codec.Name) {
			case "opus", "pcmu", "pcma", "vp8", "vp9", "h264", "av1", "telephone-event":
			default:
				continue
			}
			pt := payload{ID: uint8(n), Name: codec.Name, Rate: codec.ClockRate, Channels: codec.EncodingParameters}
			for _, v := range strings.Split(codec.Fmtp, ";") {
				k, val, _ := strings.Cut(strings.TrimSpace(v), "=")
				if k != "" {
					pt.Parameters = append(pt.Parameters, rtpParam{k, val})
				}
			}
			for _, fb := range codec.RTCPFeedback {
				k, v, _ := strings.Cut(fb, " ")
				pt.Feedback = append(pt.Feedback, rtpFeedback{k, v})
			}
			r.Payloads = append(r.Payloads, pt)
		}
		if len(r.Payloads) == 0 {
			return nil, fmt.Errorf("aucun codec commun")
		}
		if len(r.Sources) > 1 {
			r.Sources = r.Sources[:1]
		}
		j.Contents = append(j.Contents, c)
		j.Group.Members = append(j.Group.Members, groupRef{c.Name})
	}
	return j, nil
}

func (j *jingle) toSDP() (string, error) {
	if len(j.Contents) == 0 || len(j.Contents) > 2 {
		return "", fmt.Errorf("média invalide")
	}
	var b strings.Builder
	invalid := false
	line := func(values ...string) {
		s := strings.Join(values, " ")
		if strings.ContainsAny(s, "\r\n\x00") {
			invalid = true
			return
		}
		b.WriteString(s + "\r\n")
	}
	line("v=0")
	line("o=- 1 1 IN IP4 0.0.0.0")
	line("s=-")
	line("t=0 0")
	if j.Group != nil && j.Group.Semantics == "BUNDLE" {
		names := []string{"a=group:BUNDLE"}
		for _, v := range j.Group.Members {
			if !tokenSDP(v.Name) {
				return "", fmt.Errorf("groupe invalide")
			}
			names = append(names, v.Name)
		}
		line(names...)
	}
	line("a=msid-semantic: WMS *")
	hasAudio := false
	for _, m := range j.Contents {
		r, t := m.RTP, m.ICE
		if r == nil || (r.Media != "audio" && r.Media != "video") || !tokenSDP(m.Name) || len(r.Payloads) == 0 || len(r.Payloads) > 64 || r.Mux == nil {
			return "", fmt.Errorf("RTP incompatible")
		}
		if m.Senders != "" && m.Senders != "both" {
			return "", fmt.Errorf("direction non prise en charge")
		}
		hasAudio = hasAudio || r.Media == "audio"
		fp := t.Fingerprint
		if fp == nil || !tokenSDP(t.Ufrag) || !tokenSDP(t.Pwd) || !tokenSDP(fp.Hash) || !tokenSDP(strings.TrimSpace(fp.Digest)) || (fp.Setup != "actpass" && fp.Setup != "active" && fp.Setup != "passive") {
			return "", fmt.Errorf("DTLS ou ICE absent")
		}
		ids := []string{"m=" + r.Media, "9 UDP/TLS/RTP/SAVPF"}
		for _, v := range r.Payloads {
			ids = append(ids, strconv.Itoa(int(v.ID)))
		}
		line(ids...)
		line("c=IN IP4 0.0.0.0")
		line("a=mid:" + m.Name)
		line("a=sendrecv")
		line("a=rtcp-mux")
		line("a=ice-ufrag:" + t.Ufrag)
		line("a=ice-pwd:" + t.Pwd)
		line("a=fingerprint:"+fp.Hash, strings.TrimSpace(fp.Digest))
		line("a=setup:" + fp.Setup)
		for _, ext := range r.Extensions {
			line("a=extmap:"+ext.ID, ext.URI)
		}
		for _, pt := range r.Payloads {
			n := strconv.Itoa(int(pt.ID))
			codec := pt.Name + "/" + strconv.Itoa(int(pt.Rate))
			if pt.Channels != "" && pt.Channels != "1" {
				codec += "/" + pt.Channels
			}
			line("a=rtpmap:"+n, codec)
			var pairs []string
			for _, p := range pt.Parameters {
				k := p.Name
				if p.Value != "" {
					k += "=" + p.Value
				}
				pairs = append(pairs, k)
			}
			if len(pairs) > 0 {
				line("a=fmtp:"+n, strings.Join(pairs, ";"))
			}
			for _, fb := range pt.Feedback {
				line("a=rtcp-fb:"+n, strings.TrimSpace(fb.Type+" "+fb.Sub))
			}
		}
		for _, src := range r.Sources {
			for _, p := range src.Parameters {
				if p.Name == "cname" || p.Name == "msid" {
					line("a=ssrc:"+strconv.FormatUint(uint64(src.SSRC), 10), p.Name+":"+p.Value)
				}
			}
		}
		for _, c := range t.Candidates {
			if s := c.line(); s != "" {
				line("a=" + s)
			}
		}
	}
	if invalid || !hasAudio || b.Len() > 65536 {
		return "", fmt.Errorf("session invalide")
	}
	return b.String(), nil
}
