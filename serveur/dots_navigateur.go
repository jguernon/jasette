package main

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/beeper/chatgpt-dots/pkg/chatgpt"
)

var domaineDot = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

// Keep only the verified site name. The challenge, requested fields, username
// and remote tab are private to ChatGPT. Never construct a login URL from them.
func carteNavigateurDot(e *chatgpt.Elicitation) (string, string) {
	if e == nil || !e.Valid() {
		return "", ""
	}
	var meta struct {
		Kind       string `json:"codex_approval_kind"`
		Origin     string `json:"origin"`
		Frame      string `json:"frame_origin"`
		Expiration string `json:"expires_at"`
		Challenge  string `json:"browser_auth_challenge_id"`
	}
	if json.Unmarshal(e.Params.Meta, &meta) != nil || meta.Kind != "browser_auth" || meta.Challenge == "" {
		return "", ""
	}
	u, err := url.Parse(meta.Origin)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host != u.Hostname() || !domaineDot.MatchString(u.Host) || len(u.Host) > 253 || (meta.Frame != "" && meta.Frame != meta.Origin) {
		return "", ""
	}
	fin, err := time.Parse(time.RFC3339, meta.Expiration)
	if err != nil {
		return "", ""
	}
	if (e.Status != "" && e.Status != "pending") || !time.Now().Before(fin) {
		return "dots_closed", "Demande de connexion terminée · " + u.Host
	}
	return "dots_browser", u.Host
}

// Cursor polling only sees new messages. Recheck existing requests after
// reconnecting and while pending, including those saved by previous builds.
func (d *connexionDot) actualiserDemandes(ctx context.Context, f *filClaude) {
	if time.Now().Before(d.prochaineDemande) {
		return
	}
	d.prochaineDemande = time.Now().Add(30 * time.Second)
	api, ok := d.api.(*chatgpt.Client)
	if !ok {
		return
	}
	f.mu.Lock()
	var ids []string
	if c := f.conv[filDot]; c != nil && c.Room == d.session.Room {
		for i := len(c.Messages) - 1; i >= 0 && len(ids) < 4; i-- {
			m := c.Messages[i]
			if !m.FromMe && (m.Kind == "dots_browser" || m.Kind == "dots_request" || strings.HasSuffix(m.Text, "[À consulter dans ChatGPT]")) && strings.HasPrefix(m.ID, "dot-") {
				ids = append(ids, strings.TrimPrefix(m.ID, "dot-"))
			}
		}
	}
	f.mu.Unlock()
	suivre := time.Now().Before(d.suivreActivite)
	if len(ids) == 0 && d.repris && !suivre {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	page, err := api.Messages(ctx, d.session.Room, "")
	if err != nil {
		return
	}
	if !d.repris || suivre {
		for _, m := range page.Items {
			if d.repris && m.Metadata["browser_activity"] == nil {
				continue
			}
			if m.ID != "" && m.Sender == d.session.Member && (m.Metadata["browser_activity"] != nil || len(m.Content.Attachments) > 0) {
				if !d.images(ctx, f, m, true) {
					return
				}
			}
		}
		d.repris = ctx.Err() == nil
		if suivre {
			for _, m := range page.Items {
				if m.Sender == d.session.Member && activiteNavigateur(m).Status == "completed" && m.Created.After(d.suivreActivite.Add(-10*time.Minute-time.Second)) {
					d.suivreActivite = time.Time{}
				}
			}
		}
	}
	for _, id := range ids {
		for _, m := range page.Items {
			if m.ID == id && m.Content.Elicitation != nil && m.Sender == d.session.Member {
				d.integrer(f, m, "")
				break
			}
		}
	}
}
