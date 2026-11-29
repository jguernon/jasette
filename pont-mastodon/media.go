package main

// Attachments: downloading (thumbnail or original) only over HTTPS and only
// from the instance or the media hosts its statuses name; uploading
// (POST /api/v2/media, then waiting for processing); avatars.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxDownload = 200 << 20
	maxUpload   = 100 << 20
)

// cleMedia: what an attachment's "key" carries (JSON).
type cleMedia struct {
	URL     string `json:"url"`
	Preview string `json:"preview,omitempty"`
}

func mimeDe(pc piece) string {
	ext := strings.ToLower(filepath.Ext(strings.SplitN(pc.URL, "?", 2)[0]))
	switch pc.Type {
	case "image":
		switch ext {
		case ".png":
			return "image/png"
		case ".gif":
			return "image/gif"
		case ".webp":
			return "image/webp"
		}
		return "image/jpeg"
	case "gifv", "video":
		if ext == ".webm" {
			return "video/webm"
		}
		return "video/mp4"
	case "audio":
		switch ext {
		case ".ogg", ".oga", ".opus":
			return "audio/ogg"
		}
		return "audio/mpeg"
	}
	return "application/octet-stream"
}

// pieceOut: an attachment for the UI; notes its hosts. Call with p.mu held.
func (p *Pont) pieceOut(pc piece) Attachment {
	k := cleMedia{URL: firstOf(pc.URL, pc.RemoteURL), Preview: pc.PreviewURL}
	for _, u := range []string{k.URL, k.Preview} {
		if h := hoteHTTPS(u); h != "" && !p.hotes[h] {
			p.hotes[h] = true
			if p.sess != nil {
				p.sess.HotesMedia = append(p.sess.HotesMedia, h)
				_ = saveSession(p.sess)
			}
		}
	}
	p.medias[pc.ID] = k
	b, _ := json.Marshal(k)
	nom := filepath.Base(strings.SplitN(k.URL, "?", 2)[0])
	if pc.Description != "" {
		nom = shorten(pc.Description, 80)
	}
	return Attachment{MediaID: pc.ID, Key: b, Mime: mimeDe(pc), Name: nom,
		W: pc.Meta.Original.Width, H: pc.Meta.Original.Height}
}

func hoteHTTPS(u string) string {
	pu, err := url.Parse(u)
	if err != nil || pu.Host == "" {
		return ""
	}
	if pu.Scheme != "https" && !(autoriserHTTP && pu.Scheme == "http") {
		return ""
	}
	return pu.Host
}

// fiable: an address the bridge may download from.
func (p *Pont) fiable(u string) bool {
	h := hoteHTTPS(u)
	if h == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.hotes[h]
}

func (p *Pont) telecharger(ctx context.Context, u string, limite int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Jasette (+https://jasette.net)")
	cli := &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 || hoteHTTPS(r.URL.String()) == "" {
			return errors.New("redirection refusée")
		}
		return nil
	}}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, errors.New(erreurCourte(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("erreur %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limite+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limite {
		return nil, errors.New("fichier trop gros")
	}
	return b, nil
}

// download: {"cmd":"download","media_id","key","mime","full"} → media.
func (p *Pont) download(cmd Cmd) {
	dir := filepath.Join(mediaDir(), "pieces")
	fail := func(err error) {
		log.Warn().Str("err", err.Error()).Str("media", cmd.MediaID).Msg("téléchargement")
		emit("media", map[string]any{"media_id": cmd.MediaID, "error": err.Error()})
	}
	p.mu.Lock()
	k, ok := p.medias[cmd.MediaID]
	p.mu.Unlock()
	if !ok && (len(cmd.Key) == 0 || json.Unmarshal(cmd.Key, &k) != nil) {
		fail(errors.New("clé de pièce jointe illisible"))
		return
	}
	vignette := !cmd.Full && k.Preview != "" && k.Preview != k.URL
	adresse := k.URL
	chemin := filepath.Join(dir, hashName(cmd.MediaID))
	if vignette {
		adresse, chemin = k.Preview, chemin+"-v"
	}
	if m, _ := filepath.Glob(chemin + ".*"); len(m) > 0 {
		emit("media", map[string]any{"media_id": cmd.MediaID, "path": m[0], "full": !vignette})
		return
	}
	if !p.fiable(adresse) {
		fail(errors.New("adresse de pièce jointe refusée"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 10*time.Minute)
	defer annule()
	select {
	case p.dl <- struct{}{}:
		defer func() { <-p.dl }()
	case <-ctx.Done():
		fail(errors.New("Mastodon : délai dépassé"))
		return
	}
	data, err := p.telecharger(ctx, adresse, maxDownload)
	if err != nil {
		fail(fmt.Errorf("Mastodon : %w", err))
		return
	}
	mime := cmd.Mime
	if vignette {
		mime = ""
	}
	chemin += extension(mime, data)
	if err := writeWhole(chemin, data); err != nil {
		fail(err)
		return
	}
	emit("media", map[string]any{"media_id": cmd.MediaID, "path": chemin, "full": !vignette})
}

// televerser: one file → a media id, once processed.
func (p *Pont) televerser(ctx context.Context, a *api, path, mime, description string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("fichier introuvable : %w", err)
	}
	if st.Size() > maxUpload {
		return "", errors.New("fichier trop gros pour Mastodon")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if mime == "" {
		mime = http.DetectContentType(data)
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, filepath.Base(path)))
	h.Set("Content-Type", mime)
	fw, err := w.CreatePart(h)
	if err != nil {
		return "", err
	}
	_, _ = fw.Write(data)
	if description != "" {
		_ = w.WriteField("description", description)
	}
	_ = w.Close()
	var m struct {
		ID  string  `json:"id"`
		URL *string `json:"url"`
	}
	hdr, err := a.requete(ctx, "POST", "/api/v2/media", nil, &multipartCorps{data: buf.Bytes(), typ: w.FormDataContentType()}, nil, &m)
	if err != nil {
		if st := statusOf(err); st == 413 || st == 422 {
			return "", fmt.Errorf("Mastodon a refusé ce fichier : %s", err)
		}
		return "", err
	}
	if m.ID == "" {
		return "", errors.New("Mastodon n'a pas accepté le fichier")
	}
	// 202: still processing; poll until the address exists.
	attente := time.Second
	for hdr.Get("X-Jasette-Status") == "202" || m.URL == nil {
		select {
		case <-time.After(attente):
		case <-ctx.Done():
			return "", errors.New("Mastodon traite encore le fichier : délai dépassé")
		}
		attente = min(attente*2, 5*time.Second)
		hdr, err = a.get(ctx, "/api/v1/media/"+url.PathEscape(m.ID), nil, &m)
		if err != nil {
			return "", err
		}
	}
	return m.ID, nil
}

// ---- Avatars ----

func (p *Pont) avatarDe(ctx context.Context, c compte) string {
	u := firstOf(c.AvatarStatic, c.Avatar)
	if u == "" || strings.Contains(u, "/missing.png") {
		return ""
	}
	chemin := filepath.Join(mediaDir(), "avatars", hashName("avatar:"+u))
	if m, _ := filepath.Glob(chemin + ".*"); len(m) > 0 {
		return m[0]
	}
	if hoteHTTPS(u) == "" {
		return ""
	}
	data, err := p.telecharger(ctx, u, 8<<20)
	if err != nil {
		return ""
	}
	chemin += extension("", data)
	if writeWhole(chemin, data) != nil {
		return ""
	}
	return chemin
}

func (p *Pont) monAvatar() {
	p.mu.Lock()
	moi := p.moi
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	if path := p.avatarDe(ctx, moi); path != "" {
		emit("avatar_moi", map[string]any{"service": serviceName(), "path": path})
	}
}

// avatarsConvs: the photo of the first other person of each conversation
// (60 at most, each account once per session).
func (p *Pont) avatarsConvs() {
	type tache struct {
		conv string
		c    compte
	}
	var taches []tache
	p.mu.Lock()
	for _, c := range p.convs {
		autres := p.autres(c.Accounts)
		if len(autres) == 0 {
			continue
		}
		taches = append(taches, tache{c.ID, autres[0]})
		if len(taches) >= 60 {
			break
		}
	}
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 5*time.Minute)
	defer annule()
	for _, t := range taches {
		p.mu.Lock()
		path, vu := p.avatars[t.c.ID]
		p.mu.Unlock()
		if !vu {
			path = p.avatarDe(ctx, t.c)
			p.mu.Lock()
			p.avatars[t.c.ID] = path
			p.mu.Unlock()
		}
		if path != "" {
			emit("avatar", map[string]any{"conv": t.conv, "path": path})
		}
	}
}
