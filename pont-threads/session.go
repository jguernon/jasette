package main

// The session (session.json, 0600), the login window's cookies and request
// spacing.

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ---- session.json ----

type sessionFile struct {
	Cookies   map[string]string `json:"cookies"`
	UserAgent string            `json:"user_agent,omitempty"`
	// The account. Moi is its messaging id, MoiAussi the other ids the same
	// person carries in conversations.
	Moi      string   `json:"moi"`
	MoiAussi []string `json:"moi_aussi,omitempty"`
	Pseudo   string   `json:"pseudo"`
	Photo    string   `json:"photo,omitempty"`
	Appareil string   `json:"appareil,omitempty"` // the web « device id » Threads gave
}

func sessionPath() string { return filepath.Join(thDir(), "session.json") }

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

var requis = []string{"sessionid", "csrftoken", "ds_user_id"}

var nomCookie = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+.^_|~-]{1,64}$`)

func cookieValide(k, v string) bool {
	return nomCookie.MatchString(k) && v != "" && len(v) < 4096 && !strings.ContainsAny(v, ";\r\n")
}

// cookiesValides: threads.com's cookies as the window returns them, without
// Jasette's own fields (jasette_*). Also returns the window's User-Agent.
func cookiesValides(raw map[string]string) (map[string]string, string) {
	c := map[string]string{}
	ua := ""
	for k, v := range raw {
		v = strings.TrimSpace(v)
		switch {
		case k == "jasette_user_agent":
			if len(v) < 400 && !strings.ContainsAny(v, "\r\n") {
				ua = v
			}
		case strings.HasPrefix(k, "jasette_"):
		case cookieValide(k, v):
			c[k] = v
		}
	}
	return c, ua
}

// agentDefaut: without the window's User-Agent (an older login).
const agentDefaut = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15"

var versionChrome = regexp.MustCompile(`Chrome/(\d+)`)

// enTetesNavigateur: the « browser » headers based on the login window's
// User-Agent. A Chrome (Android) keeps consistent Sec-Ch-* headers; WebKit
// (the desktop window) sends none.
func enTetesNavigateur(ua string) http.Header {
	ua = firstOf(ua, agentDefaut)
	h := http.Header{"User-Agent": {ua}, "Accept-Language": {"en-US,en;q=0.9"}}
	m := versionChrome.FindStringSubmatch(ua)
	if m == nil || strings.Contains(ua, "Edg/") {
		return h
	}
	h.Set("Sec-Ch-Ua", `"Chromium";v="`+m[1]+`", "Not-A.Brand";v="99"`)
	h.Set("Sec-Ch-Ua-Platform", `"Linux"`)
	h.Set("Sec-Ch-Ua-Mobile", "?0")
	if strings.Contains(ua, "Android") {
		h.Set("Sec-Ch-Ua-Platform", `"Android"`)
	}
	if strings.Contains(ua, "Mobile") {
		h.Set("Sec-Ch-Ua-Mobile", "?1")
	}
	return h
}

// ---- Request spacing ----

// throttle: at most one request per « gap » (plus a bit of randomness), so
// as never to send a burst to Threads. Each call waits its turn.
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
	t.next = at.Add(t.gap + time.Duration(rand.Int64N(int64(t.gap/2)+1)))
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
