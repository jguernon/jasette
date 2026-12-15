package main

// The session (session.json, 0600), the login window's cookies and request
// spacing.

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ---- session.json ----

type sessionFile struct {
	Cookies map[string]string `json:"cookies"`
	Moi     string            `json:"moi"` // the account's numeric id
	Nom     string            `json:"nom"`
	Pseudo  string            `json:"pseudo,omitempty"` // « @… »
	Photo   string            `json:"photo,omitempty"`
	Fenetre fenetre           `json:"fenetre"`
}

// fenetre: what the login window says about itself (the jasette_* fields),
// for the bridge to look like the same browser session. Wid is the « web id »
// TikTok gave that browser; without it, no live socket (the list is then
// reread from time to time).
type fenetre struct {
	UserAgent string `json:"user_agent,omitempty"`
	Wid       string `json:"wid,omitempty"`
	Region    string `json:"region,omitempty"`
	Langue    string `json:"langue,omitempty"`
	Fuseau    string `json:"fuseau,omitempty"`
}

func sessionPath() string { return filepath.Join(ttDir(), "session.json") }

func loadSession() (*sessionFile, error) {
	b, err := os.ReadFile(sessionPath())
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(sessionPath(), 0o600)
	var s sessionFile
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	if s.Cookies["sessionid"] == "" || s.Moi == "" {
		return nil, os.ErrNotExist
	}
	return &s, nil
}

func saveSession(s *sessionFile) error {
	if s == nil {
		return nil
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeWhole(sessionPath(), b)
}

func removeSession() {
	_ = os.Remove(sessionPath())
	_ = os.Remove(convsPath())
}

// ---- The login window's cookies ----

var (
	nomCookie    = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+.^_|~-]{1,64}$`)
	formeWid     = regexp.MustCompile(`^[0-9]{5,25}$`)
	formeRegion  = regexp.MustCompile(`^[A-Z]{2}$`)
	formeLangue  = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8}){0,3}$`)
	formeFuseau  = regexp.MustCompile(`^[A-Za-z0-9_+-]{1,32}(/[A-Za-z0-9_+-]{1,32}){0,2}$`)
	formeNumeros = regexp.MustCompile(`^[0-9]{1,20}$`)
	formePseudo  = regexp.MustCompile(`^[A-Za-z0-9._]{1,32}$`)
)

func valeurCookie(v string) bool {
	return v != "" && len(v) < 4096 && !strings.ContainsAny(v, ";\r\n\x00")
}

// cookiesValides: tiktok.com's cookies as the window returns them, and
// what it says about itself (jasette_*).
func cookiesValides(raw map[string]string) (map[string]string, fenetre) {
	c := map[string]string{}
	var f fenetre
	for k, v := range raw {
		v = strings.TrimSpace(v)
		switch {
		case k == "jasette_user_agent":
			if len(v) < 400 && !strings.ContainsAny(v, "\r\n") {
				f.UserAgent = v
			}
		case k == "jasette_wid":
			if formeWid.MatchString(v) {
				f.Wid = v
			}
		case k == "jasette_region":
			if v = strings.ToUpper(v); formeRegion.MatchString(v) {
				f.Region = v
			}
		case k == "jasette_langue":
			if formeLangue.MatchString(v) {
				f.Langue = v
			}
		case k == "jasette_fuseau":
			if formeFuseau.MatchString(v) {
				f.Fuseau = v
			}
		case strings.HasPrefix(k, "jasette_"):
		case nomCookie.MatchString(k) && valeurCookie(v):
			c[k] = v
		}
	}
	if r := strings.ToUpper(c["store-country-code"]); f.Region == "" && formeRegion.MatchString(r) {
		f.Region = r
	}
	return c, f
}

// ---- Request spacing ----

// throttle: at most one request per « gap » (plus a bit of randomness), so
// as never to send a burst to TikTok. Each call waits its turn.
type throttle struct {
	mu   sync.Mutex
	next time.Time
	gap  time.Duration
}

func (t *throttle) wait(ctx context.Context) error {
	if t.gap <= 0 {
		return ctx.Err()
	}
	t.mu.Lock()
	now := time.Now()
	at := t.next
	if at.Before(now) {
		at = now
	}
	jitter := time.Duration(rand.Int64N(int64(t.gap/2) + 1))
	t.next = at.Add(t.gap + jitter)
	t.mu.Unlock()
	if d := time.Until(at); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return ctx.Err()
}
