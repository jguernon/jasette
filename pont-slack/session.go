package main

// The session (session.json, 0600) and request spacing.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// equipe: one Slack workspace of the account.
type equipe struct {
	ID      string `json:"id"`     // T…
	Token   string `json:"token"`  // xoxc-…
	Nom     string `json:"name"`   // the workspace's name
	Domaine string `json:"domain"` // <domain>.slack.com
	URL     string `json:"url,omitempty"`
	Moi     string `json:"user_id,omitempty"` // my user id there (U…)
	MonNom  string `json:"user_name,omitempty"`
	Icone   string `json:"icon,omitempty"` // the workspace's icon address
}

// ---- session.json ----

type sessionFile struct {
	D         string   `json:"d"`             // the « d » cookie of .slack.com (xoxd-…)
	DS        string   `json:"d_s,omitempty"` // « d-s », kept as is
	UserAgent string   `json:"user_agent,omitempty"`
	Equipes   []equipe `json:"teams"`
}

func sessionPath() string { return filepath.Join(skDir(), "session.json") }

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
	if s.D == "" || len(s.Equipes) == 0 {
		return nil, os.ErrNotExist
	}
	return &s, nil
}

func saveSession(s *sessionFile) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeWhole(sessionPath(), b)
}

func removeSession() { _ = os.Remove(sessionPath()) }

// ---- What the login window gives ----

var (
	reEquipe  = regexp.MustCompile(`^[TE][A-Z0-9]{1,30}$`)
	reDomaine = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
)

// lireConnexion: the d cookie and the workspaces, from the login command's
// cookies. « jasette_equipes » is a JSON string: a list of workspaces
// (id, token, name, domain, url), or localConfig_v2's « teams » object
// as is (team id → {token, name, domain…}).
func lireConnexion(c map[string]string) (*sessionFile, error) {
	d := strings.TrimSpace(c["d"])
	if d == "" {
		return nil, errors.New("il manque le cookie « d » de slack.com : connectez-vous dans la fenêtre, puis réessayez")
	}
	if strings.ContainsAny(d, "; \r\n") {
		return nil, errors.New("cookie « d » illisible")
	}
	sf := &sessionFile{D: d, DS: strings.TrimSpace(c["d-s"]), UserAgent: strings.TrimSpace(c["jasette_user_agent"])}
	if strings.ContainsAny(sf.DS, "; \r\n") {
		sf.DS = ""
	}
	if len(sf.UserAgent) > 400 || !strings.HasPrefix(sf.UserAgent, "Mozilla/") {
		sf.UserAgent = ""
	}
	brut := strings.TrimSpace(c["jasette_equipes"])
	if brut == "" {
		return nil, errors.New("aucun espace de travail Slack trouvé : ouvrez un espace dans la fenêtre, puis réessayez")
	}
	var liste []equipe
	if err := json.Unmarshal([]byte(brut), &liste); err != nil {
		var dict map[string]equipe
		if err2 := json.Unmarshal([]byte(brut), &dict); err2 != nil {
			return nil, fmt.Errorf("espaces de travail illisibles : %v", err)
		}
		for id, e := range dict {
			if e.ID == "" {
				e.ID = id
			}
			liste = append(liste, e)
		}
	}
	vus := map[string]bool{}
	for _, e := range liste {
		e.ID = strings.TrimSpace(e.ID)
		e.Token = strings.TrimSpace(e.Token)
		e.Domaine = strings.ToLower(strings.TrimSpace(e.Domaine))
		if !reEquipe.MatchString(e.ID) || !strings.HasPrefix(e.Token, "xox") || strings.ContainsAny(e.Token, " \r\n&") || vus[e.ID] {
			continue
		}
		if !reDomaine.MatchString(e.Domaine) {
			e.Domaine = ""
		}
		vus[e.ID] = true
		e.Moi, e.MonNom, e.Icone = "", "", ""
		sf.Equipes = append(sf.Equipes, e)
	}
	if len(sf.Equipes) == 0 {
		return nil, errors.New("aucun jeton d'espace de travail Slack (xoxc-…) utilisable")
	}
	return sf, nil
}

// ---- Request spacing ----

// throttle: at most one request per « gap » (plus a bit of randomness), so
// as to never send Slack a burst. Each call waits its turn.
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
	return nil
}
