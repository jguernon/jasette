package main

// The REST client: one instance, one token. Requests are spaced out
// (espacement), the instance's rate limit is respected
// (X-RateLimit-Remaining / X-RateLimit-Reset, and 429).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// The minimum gap between two REST requests (a variable for tests).
var espacement = 300 * time.Millisecond

// The longest wait accepted before retrying after a 429.
const attenteMax = 2 * time.Minute

type api struct {
	base  string // https://host
	token string
	hc    *http.Client

	mu        sync.Mutex
	prochain  time.Time // no request before
	bloqueJsq time.Time // rate limit exhausted until
}

func newAPI(base, token string) *api {
	return &api{base: strings.TrimRight(base, "/"), token: token, hc: &http.Client{Timeout: 2 * time.Minute}}
}

// apiErr: a refusal from the instance.
type apiErr struct {
	Status int
	Msg    string
}

func (e *apiErr) Error() string {
	if e.Msg != "" {
		return fmt.Sprintf("Mastodon (%d) : %s", e.Status, e.Msg)
	}
	return fmt.Sprintf("Mastodon : erreur %d", e.Status)
}

func statusOf(err error) int {
	var ae *apiErr
	if errors.As(err, &ae) {
		return ae.Status
	}
	return 0
}

// attendre: our turn (spacing and rate limit).
func (a *api) attendre(ctx context.Context) error {
	a.mu.Lock()
	t := a.prochain
	if a.bloqueJsq.After(t) {
		t = a.bloqueJsq
	}
	now := time.Now()
	if t.Before(now) {
		t = now
	}
	a.prochain = t.Add(espacement)
	a.mu.Unlock()
	if d := time.Until(t); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// noterLimite reads the rate-limit headers.
func (a *api) noterLimite(h http.Header, status int) time.Duration {
	reset := time.Time{}
	if r := h.Get("X-RateLimit-Reset"); r != "" {
		if t, err := time.Parse(time.RFC3339Nano, r); err == nil {
			reset = t
		}
	}
	epuise := h.Get("X-RateLimit-Remaining") == "0"
	if status == http.StatusTooManyRequests || epuise {
		if reset.IsZero() || time.Until(reset) <= 0 {
			reset = time.Now().Add(30 * time.Second)
		}
		if time.Until(reset) > 15*time.Minute {
			reset = time.Now().Add(15 * time.Minute)
		}
		a.mu.Lock()
		if reset.After(a.bloqueJsq) {
			a.bloqueJsq = reset
		}
		a.mu.Unlock()
		return time.Until(reset)
	}
	return 0
}

// requete: one request. corps is JSON (any), url.Values (form) or
// *multipartCorps; sortie receives the JSON answer. Returns the headers
// (for the Link header).
type multipartCorps struct {
	data []byte
	typ  string
}

func (a *api) requete(ctx context.Context, method, chemin string, q url.Values, corps any, entetes map[string]string, sortie any) (http.Header, error) {
	u := a.base + chemin
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var data []byte
	typ := ""
	switch c := corps.(type) {
	case nil:
	case url.Values:
		data, typ = []byte(c.Encode()), "application/x-www-form-urlencoded"
	case *multipartCorps:
		data, typ = c.data, c.typ
	default:
		b, err := json.Marshal(c)
		if err != nil {
			return nil, err
		}
		data, typ = b, "application/json"
	}
	for essai := 0; ; essai++ {
		if err := a.attendre(ctx); err != nil {
			return nil, err
		}
		var body io.Reader
		if data != nil {
			body = bytes.NewReader(data)
		}
		req, err := http.NewRequestWithContext(ctx, method, u, body)
		if err != nil {
			return nil, err
		}
		if typ != "" {
			req.Header.Set("Content-Type", typ)
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "Jasette (+https://jasette.net)")
		if a.token != "" {
			req.Header.Set("Authorization", "Bearer "+a.token)
		}
		for k, v := range entetes {
			req.Header.Set(k, v)
		}
		resp, err := a.hc.Do(req)
		if err != nil {
			return nil, fmt.Errorf("Mastodon injoignable : %s", erreurCourte(err))
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		wait := a.noterLimite(resp.Header, resp.StatusCode)
		if resp.StatusCode == http.StatusTooManyRequests && essai == 0 && wait <= attenteMax {
			continue // attendre() waits for the reset
		}
		if resp.StatusCode >= 400 {
			return resp.Header, &apiErr{Status: resp.StatusCode, Msg: messageErreur(b)}
		}
		if sortie != nil && len(b) > 0 && resp.StatusCode != http.StatusNoContent {
			if err := json.Unmarshal(b, sortie); err != nil {
				return resp.Header, fmt.Errorf("réponse de Mastodon illisible : %w", err)
			}
		}
		// The status code, for media (202: still processing).
		resp.Header.Set("X-Jasette-Status", fmt.Sprint(resp.StatusCode))
		return resp.Header, nil
	}
}

func (a *api) get(ctx context.Context, chemin string, q url.Values, sortie any) (http.Header, error) {
	return a.requete(ctx, "GET", chemin, q, nil, nil, sortie)
}

// messageErreur: {"error":"…","error_description":"…"} or a short text.
func messageErreur(b []byte) string {
	var e struct {
		Error string `json:"error"`
		Desc  string `json:"error_description"`
	}
	if json.Unmarshal(b, &e) == nil && (e.Error != "" || e.Desc != "") {
		return firstOf(e.Desc, e.Error)
	}
	s := strings.TrimSpace(string(b))
	if strings.HasPrefix(s, "<") {
		return ""
	}
	return shorten(s, 200)
}

// erreurCourte: a network error without the full address (no token in it,
// but long and useless).
func erreurCourte(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err.Error()
	}
	return err.Error()
}

// lienSuivant: the query of the rel="next" link of a Link header (paging).
func lienSuivant(h http.Header) url.Values {
	for _, part := range strings.Split(h.Get("Link"), ",") {
		part = strings.TrimSpace(part)
		if !strings.Contains(part, `rel="next"`) {
			continue
		}
		i, j := strings.Index(part, "<"), strings.Index(part, ">")
		if i < 0 || j < i {
			continue
		}
		u, err := url.Parse(part[i+1 : j])
		if err != nil {
			continue
		}
		return u.Query()
	}
	return nil
}
