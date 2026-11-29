package main

// Files: downloads (mxc://, decrypted when the attachment is encrypted),
// uploads for send_media (encrypted in encrypted rooms), room and space
// photos.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/crypto/attachment"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// At most this much per file, both ways.
const maxFichier = 200 << 20

// lireReponse: a media response body, bounded.
func lireReponse(resp *http.Response) ([]byte, string, error) {
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFichier+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxFichier {
		return nil, "", errors.New("fichier trop gros")
	}
	return data, resp.Header.Get("Content-Type"), nil
}

// telechargerMXC: a file (vignette > 0: a thumbnail of that size), through
// authenticated media first, then the old unauthenticated endpoint (older
// homeservers, remote media not yet supporting it).
func (p *Pont) telechargerMXC(ctx context.Context, cli *mautrix.Client, mxc string, vignette int) ([]byte, string, error) {
	uri, err := id.ParseContentURI(mxc)
	if err != nil || uri.IsEmpty() {
		return nil, "", errors.New("adresse de fichier Matrix invalide")
	}
	var resp *http.Response
	if vignette > 0 {
		resp, err = cli.DownloadThumbnail(ctx, uri, vignette, vignette, mautrix.DownloadThumbnailExtra{Method: "scale"})
	} else {
		resp, err = cli.Download(ctx, uri)
	}
	if err == nil {
		return lireReponse(resp)
	}
	var he mautrix.HTTPError
	if !errors.As(err, &he) || he.Response == nil {
		return nil, "", err
	}
	if s := he.Response.StatusCode; s != http.StatusNotFound && s != http.StatusBadRequest && s != http.StatusUnauthorized && s != http.StatusForbidden {
		return nil, "", err
	}
	chemin := mautrix.MediaURLPath{"v3", "download", uri.Homeserver, uri.FileID}
	q := map[string]string{}
	if vignette > 0 {
		chemin = mautrix.MediaURLPath{"v3", "thumbnail", uri.Homeserver, uri.FileID}
		q = map[string]string{"width": itoa(vignette), "height": itoa(vignette), "method": "scale"}
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, cli.BuildURLWithQuery(chemin, q), nil)
	if e != nil {
		return nil, "", err
	}
	r2, e := p.httpCli.Do(req)
	if e != nil {
		return nil, "", err
	}
	if r2.StatusCode != http.StatusOK {
		r2.Body.Close()
		return nil, "", fmt.Errorf("HTTP %d", r2.StatusCode)
	}
	return lireReponse(r2)
}

// download: an attachment. key: the EncryptedFileInfo of an encrypted file.
func (p *Pont) download(cmd Cmd) {
	dir := filepath.Join(mediaDir(), "pieces")
	fail := func(err error) {
		log.Warn().Str("err", err.Error()).Msg("téléchargement")
		emit("media", map[string]any{"media_id": cmd.MediaID, "error": err.Error()})
	}
	var chiffre *event.EncryptedFileInfo
	if k := cmd.cleBrute(); len(k) > 0 {
		chiffre = &event.EncryptedFileInfo{}
		if json.Unmarshal(k, chiffre) != nil || chiffre.URL == "" {
			fail(errors.New("clé de pièce jointe illisible"))
			return
		}
	}
	// A thumbnail for unencrypted images, unless the original is asked.
	vignette := 0
	if chiffre == nil && !cmd.Full && strings.HasPrefix(cmd.Mime, "image/") && !strings.Contains(cmd.Mime, "gif") {
		vignette = 800
	}
	base := filepath.Join(dir, hashName(cmd.MediaID))
	if vignette > 0 {
		base += "-v"
	}
	if l, _ := filepath.Glob(base + ".*"); len(l) > 0 {
		for _, f := range l {
			if !strings.HasSuffix(f, ".tmp") {
				emit("media", map[string]any{"media_id": cmd.MediaID, "path": f, "full": vignette == 0})
				return
			}
		}
	}
	p.mu.Lock()
	if p.dlEnvol[base] {
		p.mu.Unlock()
		return
	}
	p.dlEnvol[base] = true
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.dlEnvol, base)
		p.mu.Unlock()
	}()
	cli, err := p.api()
	if err != nil {
		fail(err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 10*time.Minute)
	defer annule()
	mxc := cmd.MediaID
	if chiffre != nil {
		mxc = string(chiffre.URL)
	}
	data, mime, err := p.telechargerMXC(ctx, cli, mxc, vignette)
	if err != nil && vignette > 0 {
		vignette = 0
		base = strings.TrimSuffix(base, "-v")
		data, mime, err = p.telechargerMXC(ctx, cli, mxc, 0)
	}
	if err != nil {
		fail(fmt.Errorf("Matrix : %s", erreurCourte(err)))
		return
	}
	if chiffre != nil {
		if err := chiffre.DecryptInPlace(data); err != nil {
			fail(errors.New("pièce jointe chiffrée : déchiffrement impossible"))
			return
		}
		mime = cmd.Mime
	}
	if cmd.Mime != "" && vignette == 0 {
		mime = cmd.Mime
	}
	path := base + extension(mime, data)
	if err := writeWhole(path, data); err != nil {
		fail(err)
		return
	}
	emit("media", map[string]any{"media_id": cmd.MediaID, "path": path, "full": vignette == 0})
}

// sendMedia: a file, encrypted in an encrypted room; the text is its caption.
func (p *Pont) sendMedia(cmd Cmd) {
	tmp := firstOf(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	cmd.TmpID = tmp
	fail := func(err error) {
		log.Warn().Str("err", err.Error()).Str("fil", cmd.Conv).Msg("envoi de fichier")
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	cli, err := p.pretAEnvoyer(cmd.Conv)
	if err != nil {
		fail(err)
		return
	}
	st, err := os.Stat(cmd.Path)
	if err != nil || !st.Mode().IsRegular() {
		fail(errors.New("fichier introuvable"))
		return
	}
	if st.Size() > maxFichier {
		fail(errors.New("fichier trop gros (200 Mo au plus)"))
		return
	}
	data, err := os.ReadFile(cmd.Path)
	if err != nil {
		fail(err)
		return
	}
	mime := cmd.Mime
	if mime == "" || mime == "application/octet-stream" {
		mime = http.DetectContentType(data)
	}
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
	}
	nom := filepath.Base(cmd.Path)
	info := &event.FileInfo{MimeType: mime, Size: len(data)}
	msgType := event.MsgFile
	switch {
	case strings.HasPrefix(mime, "image/"):
		msgType = event.MsgImage
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(data)); err == nil {
			info.Width, info.Height = cfg.Width, cfg.Height
		}
	case strings.HasPrefix(mime, "video/"):
		msgType = event.MsgVideo
	case strings.HasPrefix(mime, "audio/"):
		msgType = event.MsgAudio
	}
	p.mu.Lock()
	chiffreSalon := p.salons[cmd.Conv] != nil && p.salons[cmd.Conv].Encrypted
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 10*time.Minute)
	defer annule()
	envoi := data
	typeEnvoi := mime
	var ef *attachment.EncryptedFile
	if chiffreSalon {
		ef = attachment.NewEncryptedFile()
		envoi = ef.Encrypt(data)
		typeEnvoi = "application/octet-stream"
	}
	if err := p.rest.wait(ctx); err != nil {
		fail(err)
		return
	}
	up, err := cli.UploadBytesWithName(ctx, envoi, typeEnvoi, nom)
	if err != nil {
		fail(expliquerEnvoi(err))
		return
	}
	content := &event.MessageEventContent{MsgType: msgType, Body: nom, FileName: nom, Info: info, Mentions: &event.Mentions{}}
	if t := strings.TrimSpace(cmd.Text); t != "" {
		content.Body = t
	}
	mxc := up.ContentURI.CUString()
	att := Attachment{MediaID: string(mxc), Mime: mime, Name: nom, Size: int64(len(data)), W: int64(info.Width), H: int64(info.Height)}
	if ef != nil {
		content.File = &event.EncryptedFileInfo{EncryptedFile: *ef, URL: mxc}
		att.Key, _ = json.Marshal(content.File)
	} else {
		content.URL = mxc
	}
	// The local copy: the UI has it without downloading.
	_ = writeWhole(filepath.Join(mediaDir(), "pieces", hashName(att.MediaID)+extension(mime, data)), data)
	p.envoyer(cmd, content, []Attachment{att})
}

// ---- Photos ----

// photo: an image as a small file under <media>/avatars (the same address:
// the same file).
func (p *Pont) photo(ctx context.Context, cli *mautrix.Client, mxc string) string {
	dir := filepath.Join(mediaDir(), "avatars")
	base := filepath.Join(dir, hashName("avatar:"+mxc))
	if l, _ := filepath.Glob(base + ".*"); len(l) > 0 {
		return l[0]
	}
	if err := p.rest.wait(ctx); err != nil {
		return ""
	}
	data, mime, err := p.telechargerMXC(ctx, cli, mxc, 96)
	if err != nil || len(data) == 0 {
		return ""
	}
	path := base + extension(mime, data)
	if writeWhole(path, data) != nil {
		return ""
	}
	return path
}

// avatarDe: the photo of a conversation (its own, or the other person's for
// a direct chat). Call with p.mu held.
func (p *Pont) avatarDe(s *salon) string {
	if s.Avatar != "" {
		return s.Avatar
	}
	if s.sorte(p.cx()) == sorteDirect {
		autres := s.autres(p.me)
		if s.DirectAvec != "" {
			autres = []string{s.DirectAvec}
		}
		if len(autres) == 1 {
			if m := s.Members[autres[0]]; m != nil {
				return m.Avatar
			}
		}
	}
	return ""
}

// fetchAvatars: the photos of the first conversations of the list, and of
// the spaces that are parents; each once per session.
func (p *Pont) fetchAvatars(list []Conversation) {
	cli, err := p.api()
	if err != nil {
		return
	}
	type aFaire struct{ conv, mxc string }
	var todo []aFaire
	p.mu.Lock()
	n := 0
	parents := map[string]bool{}
	for _, c := range list {
		if c.Large {
			if c.Parent != "" && !strings.HasPrefix(c.Parent, "hs:") {
				parents[c.Parent] = true
			}
		}
		if n >= 60 {
			continue
		}
		n++
		if s := p.salons[c.ID]; s != nil {
			if mxc := p.avatarDe(s); strings.HasPrefix(mxc, "mxc://") && p.avatars[c.ID] != mxc {
				todo = append(todo, aFaire{c.ID, mxc})
			}
		}
	}
	for par := range parents {
		if s := p.salons[par]; s != nil && strings.HasPrefix(s.Avatar, "mxc://") && p.avatars[par] != s.Avatar {
			todo = append(todo, aFaire{par, s.Avatar})
		}
	}
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 5*time.Minute)
	defer annule()
	for _, t := range todo {
		path := p.photo(ctx, cli, t.mxc)
		if path == "" {
			continue
		}
		p.mu.Lock()
		p.avatars[t.conv] = t.mxc
		p.mu.Unlock()
		emit("avatar", map[string]any{"conv": t.conv, "path": path})
	}
}

// photoMoi: my profile photo.
func (p *Pont) photoMoi(ctx context.Context) {
	cli, err := p.api()
	if err != nil {
		return
	}
	p.mu.Lock()
	mxc := p.monAvat
	p.mu.Unlock()
	if !strings.HasPrefix(mxc, "mxc://") {
		return
	}
	cctx, annule := context.WithTimeout(ctx, time.Minute)
	defer annule()
	if path := p.photo(cctx, cli, mxc); path != "" {
		emit("avatar_moi", map[string]any{"service": serviceName(), "path": path})
	}
}
