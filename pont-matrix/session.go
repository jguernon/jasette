package main

// What the bridge keeps on disk (session.json, salons.json) and the request
// pacing.

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// sessionFile: <data>/matrix/session.json (0600). Never logged.
type sessionFile struct {
	Homeserver  string `json:"homeserver"` // client API base URL (after .well-known)
	UserID      string `json:"user_id"`
	AccessToken string `json:"access_token"`
	DeviceID    string `json:"device_id"`
	PickleKey   string `json:"pickle_key"` // base64, protects the crypto store
	Verified    bool   `json:"verified,omitempty"`
	KeyRestored bool   `json:"key_restored,omitempty"`
}

var errNoSession = errors.New("pas de session Matrix")

func sessionPath() string { return filepath.Join(mxDir(), "session.json") }
func salonsPath() string  { return filepath.Join(mxDir(), "salons.json") }
func dbPath() string      { return filepath.Join(mxDir(), "matrix.db") }

func loadSession() (*sessionFile, error) {
	b, err := os.ReadFile(sessionPath())
	if err != nil {
		return nil, errNoSession
	}
	var sf sessionFile
	if json.Unmarshal(b, &sf) != nil || sf.AccessToken == "" || sf.UserID == "" || sf.Homeserver == "" {
		return nil, errNoSession
	}
	return &sf, nil
}

func saveSession(sf *sessionFile) error {
	b, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return err
	}
	return writeWhole(sessionPath(), b)
}

// removeSession: the session, the crypto database and the rooms are
// forgotten (another account, or logout).
func removeSession() {
	for _, f := range []string{sessionPath(), salonsPath(), dbPath(), dbPath() + "-wal", dbPath() + "-shm"} {
		_ = os.Remove(f)
	}
}

func loadSalons() map[string]*salon {
	out := map[string]*salon{}
	b, err := os.ReadFile(salonsPath())
	if err != nil {
		return out
	}
	var l []*salon
	if json.Unmarshal(b, &l) != nil {
		return out
	}
	for _, s := range l {
		if s != nil && s.ID != "" {
			s.normaliser()
			out[s.ID] = s
		}
	}
	return out
}

// saveSalons: call with p.mu held (the map is read).
func saveSalons(m map[string]*salon) {
	l := make([]*salon, 0, len(m))
	for _, s := range m {
		l = append(l, s)
	}
	b, err := json.Marshal(l)
	if err != nil {
		return
	}
	if err := writeWhole(salonsPath(), b); err != nil {
		log.Warn().Err(err).Msg("salons.json")
	}
}

// throttle: at least « gap » (plus a bit of randomness) between two requests.
type throttle struct {
	mu   sync.Mutex
	next time.Time
	gap  time.Duration
}

func (t *throttle) wait(ctx context.Context) error {
	if t.gap <= 0 {
		return nil
	}
	t.mu.Lock()
	now := time.Now()
	at := t.next
	if at.Before(now) {
		at = now
	}
	jitter := time.Duration(rand.Int64N(int64(t.gap/4) + 1))
	t.next = at.Add(t.gap + jitter)
	t.mu.Unlock()
	if d := time.Until(at); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}
