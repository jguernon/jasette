package main

// The session on disk (<data>/zulip/session.json, 0600) and the topics
// hidden by quitter_salon (masques.json). The API key is never logged.

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type sessionFile struct {
	Server string `json:"server"`
	Email  string `json:"email"`
	APIKey string `json:"api_key"`
	UserID int    `json:"user_id,omitempty"`
}

func sessionPath() string { return filepath.Join(zuDir(), "session.json") }

func loadSession() (*sessionFile, error) {
	data, err := os.ReadFile(sessionPath())
	if err != nil {
		return nil, err
	}
	var sf sessionFile
	if err := json.Unmarshal(data, &sf); err != nil {
		return nil, err
	}
	if sf.Server == "" || sf.Email == "" || sf.APIKey == "" {
		return nil, os.ErrNotExist
	}
	return &sf, nil
}

func saveSession(sf *sessionFile) error {
	data, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return err
	}
	return writeWhole(sessionPath(), data)
}

func removeSession() {
	_ = os.Remove(sessionPath())
	_ = os.Remove(masquesPath())
}

func masquesPath() string { return filepath.Join(zuDir(), "masques.json") }

// The hidden topics: conversation id → the last message id when hidden.
func loadMasques() map[string]int {
	m := map[string]int{}
	if data, err := os.ReadFile(masquesPath()); err == nil {
		_ = json.Unmarshal(data, &m)
	}
	return m
}

func saveMasques(m map[string]int) {
	data, _ := json.Marshal(m)
	if err := writeWhole(masquesPath(), data); err != nil {
		log.Warn().Err(err).Msg("masques.json")
	}
}
