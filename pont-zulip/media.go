package main

// Files: downloads of "/user_uploads/…" (through a temporary address when
// the server offers one, otherwise with the API key), and photos (direct
// conversations, me). Only from the organisation's own server.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

const maxDownload = 100 << 20

// cheminUpload: a clean "/user_uploads/…" path, or "".
func cheminUpload(id string) string {
	if !strings.HasPrefix(id, "/user_uploads/") || strings.Contains(id, "..") || strings.ContainsAny(id, "?#\\") {
		return ""
	}
	return id
}

func (p *Pont) download(cmd Cmd) {
	fail := func(err error) {
		log.Warn().Str("err", err.Error()).Msg("téléchargement")
		emit("media", map[string]any{"media_id": cmd.MediaID, "error": err.Error()})
	}
	chemin := cheminUpload(cmd.MediaID)
	if chemin == "" {
		fail(errors.New("adresse de pièce jointe refusée"))
		return
	}
	dir := filepath.Join(mediaDir(), "pieces")
	if l, _ := filepath.Glob(filepath.Join(dir, hashName(chemin)+".*")); len(l) > 0 {
		emit("media", map[string]any{"media_id": cmd.MediaID, "path": l[0], "full": true})
		return
	}
	a, err := p.api()
	if err != nil {
		fail(err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 10*time.Minute)
	defer annule()
	// Zulip 5+: a temporary address that needs no authentication.
	var r struct {
		URL string `json:"url"`
	}
	var data []byte
	var mime string
	if err = a.call(ctx, http.MethodGet, "/api/v1"+chemin, nil, &r); err == nil && strings.HasPrefix(r.URL, "/") {
		data, mime, err = a.getRaw(ctx, a.base+r.URL, false, maxDownload)
	}
	if err != nil || data == nil {
		data, mime, err = a.getRaw(ctx, a.base+chemin, true, maxDownload)
	}
	if err != nil {
		fail(fmt.Errorf("Zulip : %w", err))
		return
	}
	path := filepath.Join(dir, hashName(chemin)+extension(firstOf(cmd.Mime, mime), data))
	if err := writeWhole(path, data); err != nil {
		fail(err)
		return
	}
	emit("media", map[string]any{"media_id": cmd.MediaID, "path": path, "full": true})
}

// photo: a user's photo on disk (downloaded once per address).
func (p *Pont) photo(ctx context.Context, a *api, adresse string) string {
	if adresse == "" {
		return ""
	}
	if strings.HasPrefix(adresse, "/") {
		adresse = a.base + adresse
	}
	u, err := url.Parse(adresse)
	if err != nil {
		return ""
	}
	dir := filepath.Join(mediaDir(), "avatars")
	nom := hashName("avatar:" + u.Path)
	if l, _ := filepath.Glob(filepath.Join(dir, nom+".*")); len(l) > 0 {
		return l[0]
	}
	data, mime, err := a.getRaw(ctx, adresse, true, 5<<20)
	if err != nil {
		log.Debug().Str("err", err.Error()).Msg("photo")
		return ""
	}
	path := filepath.Join(dir, nom+extension(mime, data))
	if writeWhole(path, data) != nil {
		return ""
	}
	return path
}

// avatarsDirects: the photos of the one-person direct conversations of the
// list (60 at most, once per session per person).
func (p *Pont) avatarsDirects(list []Conversation) {
	a, err := p.api()
	if err != nil {
		return
	}
	n := 0
	for _, c := range list {
		if n >= 60 {
			return
		}
		_, _, autres, ok := parseConv(c.ID)
		if !ok || len(autres) != 1 {
			continue
		}
		id := autres[0]
		p.mu.Lock()
		_, fait := p.avatars[id]
		adresse := ""
		if u := p.users[id]; u != nil {
			adresse = u.Avatar
		}
		if id == p.me {
			adresse = p.meAva
		}
		p.avatars[id] = ""
		p.mu.Unlock()
		if fait || adresse == "" {
			continue
		}
		n++
		ctx, annule := context.WithTimeout(p.ctx, time.Minute)
		path := p.photo(ctx, a, adresse)
		annule()
		if path != "" {
			p.mu.Lock()
			p.avatars[id] = path
			p.mu.Unlock()
			emit("avatar", map[string]any{"conv": c.ID, "path": path})
		}
	}
}

func (p *Pont) monAvatar() {
	a, err := p.api()
	if err != nil {
		return
	}
	p.mu.Lock()
	adresse := p.meAva
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	if path := p.photo(ctx, a, adresse); path != "" {
		emit("avatar_moi", map[string]any{"service": serviceName(), "path": path})
	}
}
