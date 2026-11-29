package main

// Zulip's REST API: basic authentication (email:API key), form-encoded
// parameters, JSON answers {"result":"success"|"error","msg","code",…}.
// Requests are spaced out (pace) and a 429 is waited for (Retry-After),
// twice at most. The long poll of /events has its own client, unpaced.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// httpLocalPermis: plain http accepted for 127.0.0.1 and localhost (tests
// with httptest only; never set by the program).
var httpLocalPermis = false

// pace: the minimum gap between two REST requests (Zulip allows 200 per
// minute; we stay well below).
var pace = 250 * time.Millisecond

const userAgent = "Jasette (Zulip bridge)"

type zErr struct {
	Status     int
	Code       string
	Msg        string
	RetryAfter time.Duration
}

func (e *zErr) Error() string {
	if e.Msg != "" {
		return e.Msg
	}
	if e.Code != "" {
		return e.Code
	}
	return fmt.Sprintf("HTTP %d", e.Status)
}

func codeDe(err error) string {
	var z *zErr
	if errors.As(err, &z) {
		return z.Code
	}
	return ""
}

func statutDe(err error) int {
	var z *zErr
	if errors.As(err, &z) {
		return z.Status
	}
	return 0
}

type api struct {
	base  string // https://host[:port], without a trailing slash
	email string
	key   string
	hc    *http.Client
	poll  *http.Client

	mu   sync.Mutex
	last time.Time
}

func newAPI(base, email, key string) *api {
	return &api{
		base: base, email: email, key: key,
		hc:   &http.Client{Timeout: 90 * time.Second, CheckRedirect: memeHote},
		poll: &http.Client{Timeout: 4 * time.Minute, CheckRedirect: memeHote},
	}
}

// memeHote: redirects stay on the same host (never send the key elsewhere).
func memeHote(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("trop de redirections")
	}
	if req.URL.Host != via[0].URL.Host {
		return http.ErrUseLastResponse
	}
	return nil
}

// normaliserServeur: "chat.example.org" or "https://chat.example.org/" →
// "https://chat.example.org". https only.
func normaliserServeur(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("adresse du serveur Zulip manquante")
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", errors.New("adresse du serveur Zulip illisible")
	}
	switch u.Scheme {
	case "https":
	case "http":
		h := u.Hostname()
		if !httpLocalPermis || (h != "127.0.0.1" && h != "localhost" && h != "::1") {
			return "", errors.New("Zulip : seule une adresse https:// est acceptée")
		}
	default:
		return "", errors.New("Zulip : seule une adresse https:// est acceptée")
	}
	return u.Scheme + "://" + u.Host + strings.TrimRight(u.Path, "/"), nil
}

func (a *api) wait(ctx context.Context) error {
	a.mu.Lock()
	next := a.last.Add(pace)
	now := time.Now()
	if next.Before(now) {
		next = now
	}
	a.last = next
	a.mu.Unlock()
	d := time.Until(next)
	if d <= 0 {
		return nil
	}
	select {
	case <-time.After(d):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// call: one API request; GET parameters go in the query, the others in a
// form body. out may be nil.
func (a *api) call(ctx context.Context, method, path string, params url.Values, out any) error {
	return a.do(ctx, a.hc, true, method, path, params, out)
}

func (a *api) do(ctx context.Context, hc *http.Client, paced bool, method, path string, params url.Values, out any) error {
	for essai := 0; ; essai++ {
		if paced {
			if err := a.wait(ctx); err != nil {
				return err
			}
		}
		err := a.once(ctx, hc, method, path, params, out)
		var z *zErr
		if errors.As(err, &z) && z.Status == http.StatusTooManyRequests && essai < 2 {
			d := min(max(z.RetryAfter, time.Second), time.Minute)
			log.Warn().Dur("attente", d).Str("api", path).Msg("Zulip limite le débit")
			select {
			case <-time.After(d):
				continue
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return err
	}
}

func (a *api) once(ctx context.Context, hc *http.Client, method, path string, params url.Values, out any) error {
	u := a.base + path
	var body io.Reader
	if method == http.MethodGet {
		if len(params) > 0 {
			u += "?" + params.Encode()
		}
	} else if params != nil {
		body = strings.NewReader(params.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return a.send(hc, req, out)
}

func (a *api) send(hc *http.Client, req *http.Request, out any) error {
	if a.email != "" {
		req.SetBasicAuth(a.email, a.key)
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return err
	}
	var base struct {
		Result     string  `json:"result"`
		Msg        string  `json:"msg"`
		Code       string  `json:"code"`
		RetryAfter float64 `json:"retry-after"`
	}
	_ = json.Unmarshal(data, &base)
	if resp.StatusCode != http.StatusOK || base.Result == "error" {
		z := &zErr{Status: resp.StatusCode, Code: base.Code, Msg: base.Msg}
		if base.RetryAfter > 0 {
			z.RetryAfter = time.Duration(base.RetryAfter * float64(time.Second))
		} else if s, e := strconv.Atoi(resp.Header.Get("Retry-After")); e == nil {
			z.RetryAfter = time.Duration(s) * time.Second
		}
		if z.Msg == "" && resp.StatusCode == http.StatusUnauthorized {
			z.Msg = "identifiants refusés"
		}
		return z
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("réponse illisible : %w", err)
		}
	}
	return nil
}

// upload: POST /api/v1/user_uploads (multipart), returns the
// "/user_uploads/…" path.
func (a *api) upload(ctx context.Context, path, name string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", firstOf(name, filepath.Base(path)))
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(part, io.LimitReader(f, maxUpload+1)); err != nil {
		return "", err
	}
	if buf.Len() > maxUpload+4096 {
		return "", errors.New("fichier trop gros pour Zulip (25 Mo au plus)")
	}
	_ = mw.Close()
	if err := a.wait(ctx); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.base+"/api/v1/user_uploads", &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	var r struct {
		URI string `json:"uri"`
		URL string `json:"url"`
	}
	if err := a.send(a.hc, req, &r); err != nil {
		return "", err
	}
	u := firstOf(r.URL, r.URI)
	if i := strings.Index(u, "/user_uploads/"); i >= 0 {
		u = u[i:]
	}
	if !strings.HasPrefix(u, "/user_uploads/") {
		return "", errors.New("Zulip : réponse de téléversement inattendue")
	}
	return u, nil
}

const maxUpload = 25 << 20

// getRaw: a file of the server (same host only). auth: with the API key.
func (a *api) getRaw(ctx context.Context, rawURL string, auth bool, limit int64) ([]byte, string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, "", err
	}
	b, _ := url.Parse(a.base)
	if u.Host != b.Host || u.Scheme != b.Scheme {
		return nil, "", errors.New("adresse de fichier refusée (autre serveur)")
	}
	if err := a.wait(ctx); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	if auth {
		req.SetBasicAuth(a.email, a.key)
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := a.hc.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", &zErr{Status: resp.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > limit {
		return nil, "", errors.New("fichier trop gros")
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// erreurReseau: a transient failure (network, server 5xx), worth a retry.
func erreurReseau(err error) bool {
	var ne net.Error
	if errors.As(err, &ne) {
		return true
	}
	var z *zErr
	if errors.As(err, &z) {
		return z.Status >= 500 || z.Status == http.StatusTooManyRequests
	}
	return !errors.Is(err, context.Canceled)
}

func jsonParam(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
