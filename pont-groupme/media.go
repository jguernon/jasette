package main

// Files: message images and videos (downloaded on demand), conversation
// and author photos (lazily, at the CDN's pace). GroupMe's images are public
// addresses on i.groupme.com: no token goes with them.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// hoteEssai: a fake file server, for tests only.
var hoteEssai string

// hoteMediaSur: GroupMe's image and video hosts.
func hoteMediaSur(u string) bool {
	if hoteEssai != "" && strings.HasPrefix(u, hoteEssai+"/") {
		return true
	}
	pu, err := url.Parse(u)
	if err != nil || pu.Scheme != "https" {
		return false
	}
	h := strings.ToLower(pu.Hostname())
	return h == "i.groupme.com" || h == "v.groupme.com" || h == "image.groupme.com" || strings.HasSuffix(h, ".groupme.com")
}

const maxTelechargement = 200 << 20

func (p *Pont) obtenir(ctx context.Context, u string, limit int64) ([]byte, string, error) {
	if !hoteMediaSur(u) {
		return nil, "", errors.New("adresse de fichier refusée")
	}
	if err := p.cdn.wait(ctx); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", errors.New("adresse illisible")
	}
	req.Header.Set("User-Agent", browserUA)
	cli := &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !hoteMediaSur(r.URL.String()) {
			return errors.New("redirection refusée")
		}
		return nil
	}}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, "", errors.New("réseau ou redirection refusée")
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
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

// download: an attachment, downloaded only once. For an image, GroupMe's
// ~960 px version unless « full ».
func (p *Pont) download(cmd Cmd) {
	var cle clePiece
	if err := json.Unmarshal(cmd.Key, &cle); err != nil || cle.URL == "" {
		cle = clePiece{URL: cmd.MediaID}
	}
	u, suffixe, full := cle.URL, "", true
	if !cmd.Full && cle.Thumb != "" {
		u, suffixe, full = cle.Thumb, "-v", false
	}
	dir := filepath.Join(mediaDir(), "pieces")
	base := hashName(cmd.MediaID) + suffixe
	if matches, _ := filepath.Glob(filepath.Join(dir, base+".*")); len(matches) > 0 {
		for _, m := range matches {
			if !strings.HasSuffix(m, ".tmp") {
				emit("media", map[string]any{"media_id": cmd.MediaID, "path": m, "full": full})
				return
			}
		}
	}
	ctx, annule := context.WithTimeout(p.ctx, 10*time.Minute)
	defer annule()
	data, mime, err := p.obtenir(ctx, u, maxTelechargement)
	if err != nil && !full {
		// No thumbnail: the original.
		u, suffixe, full = cle.URL, "", true
		base = hashName(cmd.MediaID)
		data, mime, err = p.obtenir(ctx, u, maxTelechargement)
	}
	if err != nil {
		log.Warn().Str("err", err.Error()).Msg("téléchargement")
		emit("media", map[string]any{"media_id": cmd.MediaID, "error": "GroupMe : " + err.Error()})
		return
	}
	path := filepath.Join(dir, base+extension(firstOf(mime, cmd.Mime), data))
	if err := writeWhole(path, data); err != nil {
		emit("media", map[string]any{"media_id": cmd.MediaID, "error": err.Error()})
		return
	}
	emit("media", map[string]any{"media_id": cmd.MediaID, "path": path, "full": full})
}

// image: a photo kept under avatars/ (only once per address). GroupMe's
// « .avatar » version (60 px) would be too small: « .preview » (~200 px).
func (p *Pont) image(ctx context.Context, u string) string {
	path := filepath.Join(mediaDir(), "avatars", hashName(u)+".png")
	if st, err := os.Stat(path); err == nil && st.Size() > 0 {
		return path
	}
	data, _, err := p.obtenir(ctx, u+".preview", 4<<20)
	if err != nil {
		data, _, err = p.obtenir(ctx, u, 4<<20)
	}
	if err != nil {
		log.Info().Str("raison", err.Error()).Msg("photo : téléchargement raté")
		return ""
	}
	if writeWhole(path, data) != nil {
		return ""
	}
	return path
}

func (p *Pont) photoMoi() {
	p.mu.Lock()
	u := ""
	if p.sf != nil {
		u = p.sf.Photo
	}
	p.mu.Unlock()
	if u == "" {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	if path := p.image(ctx, u); path != "" {
		emit("avatar_moi", map[string]any{"service": serviceName(), "path": path})
	}
}

// fetchAvatars: group images and DM photos, only those that changed, 60 at
// most.
func (p *Pont) fetchAvatars(list []Conversation) {
	ctx, annule := context.WithTimeout(p.ctx, 10*time.Minute)
	defer annule()
	type demande struct{ id, u string }
	var l []demande
	p.mu.Lock()
	for _, c := range list {
		if len(l) >= 60 {
			break
		}
		k := p.convs[c.ID]
		if k != nil && k.Image != "" && p.avatars[c.ID] != k.Image {
			l = append(l, demande{c.ID, k.Image})
		}
	}
	p.mu.Unlock()
	for _, d := range l {
		if ctx.Err() != nil {
			return
		}
		if path := p.image(ctx, d.u); path != "" {
			p.mu.Lock()
			p.avatars[d.id] = d.u
			p.mu.Unlock()
			emit("avatar", map[string]any{"conv": d.id, "path": path})
		}
	}
}

// auteursDe: the photos of message authors in a group (sender_avatar), once
// per address, at most 20 per call.
func (p *Pont) auteursDe(conv string, items []Message) {
	p.mu.Lock()
	c := p.convs[conv]
	if c == nil || !c.Groupe {
		p.mu.Unlock()
		return
	}
	type demande struct{ uid, u string }
	var l []demande
	vus := map[string]bool{}
	for _, m := range items {
		if m.SenderID == "" || m.FromMe || m.avatar == "" || vus[m.SenderID] || p.avatars["@"+m.SenderID] == m.avatar {
			continue
		}
		vus[m.SenderID] = true
		l = append(l, demande{m.SenderID, m.avatar})
		if len(l) >= 20 {
			break
		}
	}
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 5*time.Minute)
	defer annule()
	for _, d := range l {
		if path := p.image(ctx, d.u); path != "" {
			p.mu.Lock()
			p.avatars["@"+d.uid] = d.u
			p.mu.Unlock()
			emit("sender_avatar", map[string]any{"service": serviceName(), "id": d.uid, "path": path})
		}
	}
}
