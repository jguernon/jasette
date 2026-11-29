package main

// Files: message attachments (downloaded on demand, with the session:
// files.slack.com wants the cookie and the token), people's photos and
// workspace icons (public addresses, lazily, at the CDN's pace).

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

const maxTelechargement = 200 << 20

func hoteDe(u string) (string, bool) {
	pu, err := url.Parse(u)
	if err != nil || pu.Scheme != "https" {
		return "", false
	}
	return strings.ToLower(pu.Hostname()), true
}

// hoteFichierSur: Slack's file hosts (attachments, uploads), which get the
// session.
func hoteFichierSur(u string) bool {
	if hoteEssai != "" && strings.HasPrefix(u, hoteEssai+"/") {
		return true
	}
	h, ok := hoteDe(u)
	if !ok {
		return false
	}
	return h == "files.slack.com" || h == "slack.com" || strings.HasSuffix(h, ".slack.com") ||
		h == "slack-files.com" || strings.HasSuffix(h, ".slack-files.com")
}

// hotePhotoSur: public photo hosts (people, workspaces); no session sent.
func hotePhotoSur(u string) bool {
	if hoteEssai != "" && strings.HasPrefix(u, hoteEssai+"/") {
		return true
	}
	h, ok := hoteDe(u)
	if !ok {
		return false
	}
	return strings.HasSuffix(h, ".slack-edge.com") || h == "secure.gravatar.com" || h == "www.gravatar.com"
}

// obtenir: a file (at most limit bytes), at the CDN's pace. avecSession:
// the cookie and the workspace's token go with it (Slack's hosts only).
func (p *Pont) obtenir(ctx context.Context, u, team string, avecSession bool, limit int64) ([]byte, string, error) {
	if avecSession && !hoteFichierSur(u) {
		return nil, "", errors.New("adresse de fichier refusée")
	}
	if !avecSession && !hotePhotoSur(u) {
		return nil, "", errors.New("adresse de photo refusée")
	}
	if err := p.cdn.wait(ctx); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", errors.New("adresse illisible")
	}
	ua := browserUA
	if avecSession {
		e, api, err := p.equipeDe(team)
		if err != nil {
			return nil, "", err
		}
		api.entetes(req)
		ua = api.ua
		req.Header.Set("Authorization", "Bearer "+e.Token)
	}
	req.Header.Set("User-Agent", ua)
	cli := &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("trop de redirections")
		}
		if !hoteFichierSur(r.URL.String()) && !hotePhotoSur(r.URL.String()) {
			return errors.New("redirection refusée")
		}
		return nil
	}}
	resp, err := cli.Do(req)
	if err != nil {
		// Without the address.
		return nil, "", errors.New("réseau ou redirection refusée")
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	mime := resp.Header.Get("Content-Type")
	if avecSession && strings.HasPrefix(mime, "text/html") {
		// Slack's login page instead of the file: the session is not accepted.
		return nil, "", errors.New("Slack refuse le téléchargement (session)")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > limit {
		return nil, "", errors.New("fichier trop gros")
	}
	return data, mime, nil
}

// download: an attachment, downloaded only once. For an image, the
// ~1024 px thumbnail unless « full » (open full size, save).
func (p *Pont) download(cmd Cmd) {
	var cle clePiece
	if err := json.Unmarshal(cmd.Key, &cle); err != nil || cle.URL == "" {
		emit("media", map[string]any{"media_id": cmd.MediaID, "error": "clé de pièce jointe illisible"})
		return
	}
	team, _, _ := strings.Cut(cmd.MediaID, ":")
	team = firstOf(cle.Team, team)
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
	data, mime, err := p.obtenir(ctx, u, team, true, maxTelechargement)
	if err != nil {
		log.Warn().Str("err", err.Error()).Msg("téléchargement")
		emit("media", map[string]any{"media_id": cmd.MediaID, "error": "Slack : " + err.Error()})
		return
	}
	if full {
		mime = firstOf(cmd.Mime, mime)
	}
	path := filepath.Join(dir, base+extension(mime, data))
	if err := writeWhole(path, data); err != nil {
		emit("media", map[string]any{"media_id": cmd.MediaID, "error": err.Error()})
		return
	}
	emit("media", map[string]any{"media_id": cmd.MediaID, "path": path, "full": full})
}

// image: a photo kept under avatars/ (only once per address).
func (p *Pont) image(ctx context.Context, u string) string {
	path := filepath.Join(mediaDir(), "avatars", hashName(u)+".png")
	if st, err := os.Stat(path); err == nil && st.Size() > 0 {
		return path
	}
	data, _, err := p.obtenir(ctx, u, "", false, 4<<20)
	if err != nil {
		log.Info().Str("raison", erreurCourte(err)).Msg("photo : téléchargement raté")
		return ""
	}
	if writeWhole(path, data) != nil {
		return ""
	}
	return path
}

// photoMoi: my photo (avatar_moi), in the first workspace.
func (p *Pont) photoMoi(ctx context.Context) {
	eqs := p.equipes()
	if len(eqs) == 0 {
		return
	}
	p.mu.Lock()
	u := ""
	if g := p.gens[eqs[0].ID+":"+eqs[0].Moi]; g != nil {
		u = g.Avatar
	}
	p.mu.Unlock()
	if u == "" {
		return
	}
	if path := p.image(ctx, u); path != "" {
		emit("avatar_moi", map[string]any{"service": serviceName(), "path": path})
	}
}

// fetchAvatars: DM photos (the person's) and workspace icons (the
// channels' parent), only those that changed, 60 at most.
func (p *Pont) fetchAvatars(list []Conversation) {
	ctx, annule := context.WithTimeout(p.ctx, 10*time.Minute)
	defer annule()
	type demande struct{ cle, u string }
	var l []demande
	p.mu.Lock()
	vus := map[string]bool{}
	for _, c := range list {
		if len(l) >= 60 {
			break
		}
		k := p.canaux[c.ID]
		if k == nil {
			continue
		}
		if c.Large {
			if vus[c.Parent] {
				continue
			}
			vus[c.Parent] = true
			if p.sf == nil {
				continue
			}
			for _, e := range p.sf.Equipes {
				if e.ID == c.Parent && e.Icone != "" && p.avatars[c.Parent] != e.Icone {
					l = append(l, demande{c.Parent, e.Icone})
				}
			}
			continue
		}
		if k.Sorte != sorteIM {
			continue
		}
		if g := p.gens[k.Equipe+":"+k.User]; g != nil && g.Avatar != "" && p.avatars[c.ID] != g.Avatar {
			l = append(l, demande{c.ID, g.Avatar})
		}
	}
	p.mu.Unlock()
	for _, d := range l {
		if ctx.Err() != nil {
			return
		}
		if path := p.image(ctx, d.u); path != "" {
			p.mu.Lock()
			p.avatars[d.cle] = d.u
			p.mu.Unlock()
			emit("avatar", map[string]any{"conv": d.cle, "path": path})
		}
	}
}

// auteursDe: the photos of message authors in a group DM or a channel
// (sender_avatar), once per person, at most 20 per call.
func (p *Pont) auteursDe(conv string, items []Message) {
	team, _, _ := decouper(conv)
	p.mu.Lock()
	c := p.canaux[conv]
	if c == nil || c.Sorte == sorteIM {
		p.mu.Unlock()
		return
	}
	type demande struct{ uid, u string }
	var l []demande
	vus := map[string]bool{}
	for _, m := range items {
		if m.SenderID == "" || m.FromMe || vus[m.SenderID] {
			continue
		}
		vus[m.SenderID] = true
		g := p.gens[team+":"+m.SenderID]
		if g == nil || g.Avatar == "" || p.avatars["@"+team+":"+m.SenderID] == g.Avatar {
			continue
		}
		l = append(l, demande{m.SenderID, g.Avatar})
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
			p.avatars["@"+team+":"+d.uid] = d.u
			p.mu.Unlock()
			emit("sender_avatar", map[string]any{"service": serviceName(), "id": d.uid, "path": path})
		}
	}
}
