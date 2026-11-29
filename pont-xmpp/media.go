package main

// Files: HTTP upload (XEP-0363) for send_media, and downloading the
// addresses received (jabber:x:oob or a bare link). OMEMO-encrypted files
// (aesgcm://) are not supported.

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxFichier = 100 << 20

// permettreHTTP: plain http addresses (tests only).
var permettreHTTP = false

func adresseAcceptee(u string) bool {
	return strings.HasPrefix(u, "https://") || (permettreHTTP && strings.HasPrefix(u, "http://"))
}

func (p *Pont) sendMedia(cmd Cmd) {
	tmp := firstOf(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	fail := func(err error) {
		log.Warn().Str("err", err.Error()).Msg("envoi de fichier")
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	li, err := p.api()
	if err != nil {
		fail(err)
		return
	}
	st, err := os.Stat(cmd.Path)
	if err != nil || !st.Mode().IsRegular() {
		fail(errors.New("fichier introuvable"))
		return
	}
	p.mu.Lock()
	service, maxi := p.serviceUpload, p.tailleMaxUpload
	p.mu.Unlock()
	if service == "" {
		fail(errors.New("XMPP : votre serveur n'offre pas l'envoi de fichiers (XEP-0363)"))
		return
	}
	if st.Size() > maxFichier || (maxi > 0 && st.Size() > maxi) {
		fail(errors.New("XMPP : fichier trop gros pour votre serveur"))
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
		if i := strings.IndexByte(mime, ';'); i >= 0 {
			mime = mime[:i]
		}
	}
	ctx, annule := context.WithTimeout(p.ctx, 10*time.Minute)
	defer annule()
	get, err := p.televerser(ctx, li, service, filepath.Base(cmd.Path), mime, data)
	if err != nil {
		fail(err)
		return
	}
	piece := pieceDe(get)
	piece.Mime, piece.Size = mime, int64(len(data))
	// A copy on disk: the UI shows it without downloading it again.
	local := filepath.Join(mediaDir(), "pieces", hashName(get)+extension(mime, data))
	_ = writeWhole(local, data)
	if t := strings.TrimSpace(cmd.Text); t != "" {
		// The text first: clients show a file inline only when the body is
		// exactly its address.
		p.envoyerTexte(Cmd{Conv: cmd.Conv, ReplyTo: cmd.ReplyTo}, t, nil)
		cmd.ReplyTo = ""
	}
	cmd.TmpID = tmp
	p.envoyerTexte(cmd, get, &piece)
}

// televerser: a slot from the upload service, then the PUT. Returns the
// address to share.
func (p *Pont) televerser(ctx context.Context, li liaison, service, nom, mime string, data []byte) (string, error) {
	raw, err := li.iq(ctx, iqGet("up-"+randomID(4), service, requeteSlot(nom, int64(len(data)), mime)))
	if err == nil {
		err = iqErreur(raw)
	}
	if err != nil {
		var ex *erreurXMPP
		if errors.As(err, &ex) && ex.Condition == "not-acceptable" {
			return "", errors.New("XMPP : fichier refusé par le serveur (trop gros ?)")
		}
		return "", fmt.Errorf("XMPP : envoi de fichier refusé : %s", erreurCourte(err))
	}
	var slot stSlot
	if err := xml.Unmarshal(raw, &slot); err != nil {
		return "", err
	}
	put, get := slot.Slot.Put.URL, slot.Slot.Get.URL
	if !adresseAcceptee(put) || !adresseAcceptee(get) {
		return "", errors.New("XMPP : adresse d'envoi non sécurisée refusée")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, put, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.ContentLength = int64(len(data))
	req.Header.Set("Content-Type", mime)
	for _, h := range slot.Slot.Put.Headers {
		// XEP-0363 §5: only these may be passed on.
		switch strings.ToLower(h.Name) {
		case "authorization", "cookie", "expires":
			req.Header.Set(h.Name, strings.ReplaceAll(strings.ReplaceAll(h.Value, "\n", ""), "\r", ""))
		}
	}
	resp, err := p.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("XMPP : envoi du fichier : %s", erreurCourte(err))
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
		return "", fmt.Errorf("XMPP : le serveur de fichiers a répondu %d", resp.StatusCode)
	}
	return get, nil
}

func (p *Pont) download(cmd Cmd) {
	fail := func(err error) {
		emit("media", map[string]any{"media_id": cmd.MediaID, "error": err.Error()})
	}
	u := strings.TrimSpace(cmd.MediaID)
	if strings.HasPrefix(u, "aesgcm://") {
		fail(errors.New("fichier chiffré (OMEMO) : non pris en charge"))
		return
	}
	if !adresseAcceptee(u) {
		fail(errors.New("adresse de fichier refusée (https seulement)"))
		return
	}
	dir := filepath.Join(mediaDir(), "pieces")
	if l, _ := filepath.Glob(filepath.Join(dir, hashName(u)+".*")); len(l) > 0 {
		for _, f := range l {
			if !strings.HasSuffix(f, ".tmp") {
				emit("media", map[string]any{"media_id": cmd.MediaID, "path": f, "full": true})
				return
			}
		}
	}
	p.mu.Lock()
	if p.dlEnvol[u] {
		p.mu.Unlock()
		return
	}
	p.dlEnvol[u] = true
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.dlEnvol, u)
		p.mu.Unlock()
	}()
	ctx, annule := context.WithTimeout(p.ctx, 10*time.Minute)
	defer annule()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		fail(err)
		return
	}
	resp, err := p.http.Do(req)
	if err != nil {
		fail(fmt.Errorf("téléchargement : %s", erreurCourte(err)))
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fail(fmt.Errorf("téléchargement : réponse %d", resp.StatusCode))
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFichier+1))
	if err != nil {
		fail(err)
		return
	}
	if len(data) > maxFichier {
		fail(errors.New("fichier trop gros"))
		return
	}
	mime := firstOf(cmd.Mime, resp.Header.Get("Content-Type"))
	path := filepath.Join(dir, hashName(u)+extension(mime, data))
	if err := writeWhole(path, data); err != nil {
		fail(err)
		return
	}
	emit("media", map[string]any{"media_id": cmd.MediaID, "path": path, "full": true})
}
