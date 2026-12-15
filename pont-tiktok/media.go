package main

// Files: photos (encrypted by TikTok, each with its own key), videos and
// stickers, downloaded on demand; profile photos, lazily; and the upload of a
// photo to send. Never any cookie to the file hosts.

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// hoteSur: the accepted file hosts (TikTok's CDNs).
func hoteSur(u string) bool {
	pu, err := url.Parse(u)
	if err != nil || pu.Scheme != "https" || pu.User != nil || (pu.Port() != "" && pu.Port() != "443") {
		return false
	}
	h := strings.ToLower(pu.Hostname())
	for _, d := range []string{
		"tiktok.com", "tiktokcdn.com", "tiktokcdn-us.com", "tiktokcdn-eu.com", "tiktokv.com", "tiktokv.us", "tiktokv.eu",
		"ttwstatic.com", "ibyteimg.com", "byteimg.com", "ibytedtos.com", "byteoversea.com", "volcimagex.com",
	} {
		if h == d || strings.HasSuffix(h, "."+d) {
			return true
		}
	}
	return false
}

// telecharger: a file (at most limite bytes), at the CDN's pace. Returns the
// HTTP code of a refusal (0 without an answer).
func (c *client) telecharger(ctx context.Context, u string, limite int64) ([]byte, string, int, error) {
	if !c.hoteSur(u) {
		return nil, "", 0, errors.New("adresse de fichier refusée")
	}
	if err := c.cdn.wait(ctx); err != nil {
		return nil, "", 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", 0, errors.New("adresse de fichier refusée")
	}
	req.Header.Set("User-Agent", c.agent())
	req.Header.Set("Referer", hoteWeb+"/")
	// What the website sends with a private photo: a fixed value, and the
	// reader's number, hashed.
	moi := md5.Sum([]byte(c.moi))
	req.Header.Set("mint-token", "8a8a1162ec959995aa156772a5ce52b3")
	req.Header.Set("X-User", hex.EncodeToString(moi[:]))
	resp, err := c.fichier.Do(req)
	if err != nil {
		return nil, "", 0, errors.New("réseau") // without the address (it is signed)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", resp.StatusCode, &errHTTP{resp.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limite+1))
	if err != nil {
		return nil, "", resp.StatusCode, errors.New("lecture interrompue")
	}
	if int64(len(data)) > limite {
		return nil, "", resp.StatusCode, errors.New("fichier trop gros")
	}
	if len(data) == 0 {
		return nil, "", resp.StatusCode, errors.New("fichier vide")
	}
	return data, resp.Header.Get("Content-Type"), resp.StatusCode, nil
}

// dechiffrer: a private photo (AES-256-GCM: 12-byte nonce, data, 16-byte tag).
func dechiffrer(data []byte, cle string) ([]byte, error) {
	err := errors.New("photo indéchiffrable")
	k, e := hex.DecodeString(cle)
	if e != nil || len(k) != 32 || len(data) <= 28 {
		return nil, err
	}
	b, e := aes.NewCipher(k)
	if e != nil {
		return nil, err
	}
	g, e := cipher.NewGCM(b)
	if e != nil {
		return nil, err
	}
	clair, e := g.Open(nil, data[:12], data[12:], nil)
	if e != nil {
		return nil, err
	}
	return clair, nil
}

// expiree: the address is no longer good (signature expired).
func expiree(code int) bool { return code == 401 || code == 403 || code == 404 || code == 410 }

// nomVignette: an attachment's thumbnail, next to the original without being
// confused with it (« <hash>.* » doesn't match it).
func nomVignette(dir, mediaID string) string {
	return filepath.Join(dir, hashName(mediaID)+"-v.jpg")
}

func dossierPieces() string { return filepath.Join(mediaDir(), "pieces") }

// original: the already-kept copy of the original, or "".
func original(dir, mediaID string) string {
	matches, _ := filepath.Glob(filepath.Join(dir, hashName(mediaID)+".*"))
	for _, m := range matches {
		if !strings.HasSuffix(m, ".tmp") {
			return m
		}
	}
	return ""
}

// download: an attachment, downloaded only once. For display, a photo's
// reduced version; the original on demand (`full`).
func (p *Pont) download(cmd Cmd) {
	dir := dossierPieces()
	ok := func(path string, full bool) {
		emit("media", map[string]any{"media_id": cmd.MediaID, "path": path, "full": full})
	}
	fail := func(err error) {
		log.Warn().Str("err", err.Error()).Msg("téléchargement")
		emit("media", map[string]any{"media_id": cmd.MediaID, "error": err.Error()})
	}
	if m := original(dir, cmd.MediaID); m != "" {
		ok(m, true)
		return
	}
	var k mediaKey
	if len(cmd.Key) == 0 || json.Unmarshal(cmd.Key, &k) != nil || (k.URL == "" && k.Msg == "") {
		fail(errors.New("clé de pièce jointe illisible"))
		return
	}
	vignette := !cmd.Full && k.Vign != ""
	if vignette {
		if st, err := os.Stat(nomVignette(dir, cmd.MediaID)); err == nil && st.Size() > 0 {
			ok(nomVignette(dir, cmd.MediaID), false)
			return
		}
	}
	envol := cmd.MediaID
	if vignette {
		envol += "\x00v"
	}
	p.mu.Lock()
	if p.dlEnvol[envol] {
		p.mu.Unlock()
		return
	}
	p.dlEnvol[envol] = true
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.dlEnvol, envol)
		p.mu.Unlock()
	}()
	cli, _, err := p.client()
	if err != nil {
		fail(err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 10*time.Minute)
	defer annule()
	select {
	case p.dl <- struct{}{}:
		defer func() { <-p.dl }()
	case <-ctx.Done():
		fail(errors.New("TikTok : délai dépassé"))
		return
	}
	prendre := func(k mediaKey) ([]byte, string, int, error) {
		u := k.URL
		if vignette && k.Vign != "" {
			u = k.Vign
		}
		return cli.telecharger(ctx, u, maxDlFile)
	}
	var data []byte
	typ, code := "", 404
	err = errors.New("fichier introuvable")
	if k.URL != "" { // none yet for a photo sent from here
		data, typ, code, err = prendre(k)
	}
	if err != nil && expiree(code) {
		if neuve, trouvee := p.cleFraiche(ctx, cli, k); trouvee {
			k = neuve
			data, typ, _, err = prendre(k)
		}
	}
	if err == nil && k.Cle != "" {
		data, err = dechiffrer(data, k.Cle)
		typ = "" // the encrypted file's type says nothing
	}
	if err == nil && (strings.HasPrefix(typ, "text/") || strings.Contains(typ, "json")) {
		err = errors.New("réponse inattendue")
	}
	if err != nil {
		fail(fmt.Errorf("TikTok : %w", err))
		return
	}
	path := filepath.Join(dir, hashName(cmd.MediaID)+extension(typ, data))
	if vignette {
		path = nomVignette(dir, cmd.MediaID)
	}
	if err := writeWhole(path, data); err != nil {
		fail(err)
		return
	}
	ok(path, !vignette)
}

// cleFraiche: the attachment reread from its message (fresh addresses).
func (p *Pont) cleFraiche(ctx context.Context, cli *client, k mediaKey) (mediaKey, bool) {
	p.mu.Lock()
	c := p.convs[k.Conv]
	var cv cible
	if c != nil {
		cv = c.cible()
	}
	p.mu.Unlock()
	if c == nil || k.Rang == 0 {
		return k, false
	}
	l, err := cli.historique(ctx, cv, k.Rang+1, 5)
	if err != nil {
		return k, false
	}
	for _, lg := range l {
		if lg.ID != k.Msg {
			continue
		}
		for _, a := range convertir(lg, cli.moi, func(string) string { return "" }).Attachments {
			var neuve mediaKey
			if json.Unmarshal(a.Key, &neuve) == nil && neuve.URL != "" {
				return neuve, true
			}
		}
	}
	return k, false
}

// ---- Photos of people and groups ----

// cleImage: an image address without its host and query (they change, the
// image doesn't).
func cleImage(u string) string {
	if pu, err := url.Parse(u); err == nil && pu.Path != "" {
		return pu.Path
	}
	return u
}

// image: a photo kept under avatars/ (only once per image).
func (p *Pont) image(ctx context.Context, u string) string {
	if u == "" {
		return ""
	}
	path := filepath.Join(mediaDir(), "avatars", hashName(cleImage(u))+".jpg")
	if st, err := os.Stat(path); err == nil && st.Size() > 0 {
		return path
	}
	cli, _, err := p.client()
	if err != nil {
		return ""
	}
	data, _, _, err := cli.telecharger(ctx, u, maxAvatar)
	if err != nil {
		log.Info().Str("raison", err.Error()).Msg("photo : téléchargement raté")
		return ""
	}
	if !strings.HasPrefix(http.DetectContentType(data), "image/") || writeWhole(path, data) != nil {
		return ""
	}
	return path
}

// photoMoi: my photo (avatar_moi).
func (p *Pont) photoMoi() {
	p.mu.Lock()
	u := ""
	if p.sf != nil {
		u = p.sf.Photo
	}
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 2*time.Minute)
	defer annule()
	if path := p.image(ctx, u); path != "" {
		emit("avatar_moi", map[string]any{"service": serviceName(), "path": path})
	}
}

// annoncerPhoto: a photo, if it's new for « cle ».
func (p *Pont) annoncerPhoto(ctx context.Context, cle, u, ev string, champs map[string]any) {
	p.mu.Lock()
	vue := p.avatars[cle]
	p.mu.Unlock()
	if u == "" || vue == cleImage(u) {
		return
	}
	if path := p.image(ctx, u); path != "" {
		p.mu.Lock()
		p.avatars[cle] = cleImage(u)
		p.mu.Unlock()
		champs["path"] = path
		emit(ev, champs)
	}
}

func (p *Pont) fetchAvatars(list []Conversation) {
	ids := make([]string, 0, len(list))
	for _, it := range list {
		ids = append(ids, it.ID)
	}
	p.avatarsDe(ids)
}

// avatarsDe: the conversations' photos, one at a time, only those that
// changed; 100 at most.
func (p *Pont) avatarsDe(ids []string) {
	ctx, annule := context.WithTimeout(p.ctx, 10*time.Minute)
	defer annule()
	for i, id := range ids {
		if i >= 100 || ctx.Err() != nil {
			return
		}
		p.mu.Lock()
		u := ""
		if c := p.convs[id]; c != nil {
			u = c.Photo
			if !c.Groupe && len(c.Membres) > 0 {
				u = p.gens[c.Membres[0]].Photo
			}
		}
		p.mu.Unlock()
		p.annoncerPhoto(ctx, id, u, "avatar", map[string]any{"conv": id})
	}
}

// auteursDe: the photos of group messages' authors, once per person.
func (p *Pont) auteursDe(items []Message) {
	ctx, annule := context.WithTimeout(p.ctx, 5*time.Minute)
	defer annule()
	vus := map[string]bool{}
	for _, m := range items {
		if m.SenderID == "" || m.FromMe || vus[m.SenderID] || estDirecte(m.Conv) || len(vus) >= 20 {
			continue
		}
		vus[m.SenderID] = true
		p.mu.Lock()
		u := p.gens[m.SenderID].Photo
		p.mu.Unlock()
		p.annoncerPhoto(ctx, "@"+m.SenderID, u, "sender_avatar", map[string]any{"service": serviceName(), "id": m.SenderID})
	}
}

// ---- Sending a photo ----
//
// The website's way (ImageX): TikTok lends short-lived upload keys, the photo
// goes to its storage, which encrypts it and returns its address and key; the
// message then carries those. The signature is the storage API's ordinary
// AWS4-HMAC-SHA256, with the lent keys. From unofficial-tiktok-api (MIT).

type depot struct {
	service, hote         string
	cleID, jeton, secrete string
}

type photoDeposee struct {
	uri, cle string
	w, h     int
}

func (c *client) configDepot(ctx context.Context) (depot, error) {
	r, err := c.appeler(ctx, ordre{chemin: "/v1/media/upload_config", typ: 2059, sous: 10007}, ecrit{})
	if err != nil {
		return depot{}, err
	}
	for _, e := range r.l(1) {
		d := depot{service: e.s(2), hote: e.s(3), cleID: e.s(6), jeton: e.s(7), secrete: e.s(8)}
		if e.u(1) == 1 && d.service != "" && d.hote != "" && d.cleID != "" && d.jeton != "" && d.secrete != "" {
			d.hote = strings.TrimSuffix(strings.TrimPrefix(d.hote, "https://"), "/")
			return d, nil
		}
	}
	return depot{}, errors.New("TikTok n'offre pas l'envoi de photos à ce compte")
}

const regionDepot = "cn-north-1" // the website's, for every account

func hmac256(cle []byte, s string) []byte {
	h := hmac.New(sha256.New, cle)
	h.Write([]byte(s))
	return h.Sum(nil)
}

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// requeteCanonique: the query, sorted and escaped as the signature wants it.
func requeteCanonique(q url.Values) string {
	return strings.ReplaceAll(q.Encode(), "+", "%20")
}

// signer: the headers of a storage API request.
func (d depot) signer(methode, requete string, corps []byte, quand time.Time) http.Header {
	date := quand.UTC().Format("20060102T150405Z")
	h := http.Header{}
	h.Set("X-Amz-Date", date)
	h.Set("X-Amz-Security-Token", d.jeton)
	empreinte := sha256Hex(corps)
	entetes, noms := "x-amz-date:"+date+"\nx-amz-security-token:"+d.jeton+"\n", "x-amz-date;x-amz-security-token"
	if corps != nil {
		h.Set("Content-Type", "application/json")
		h.Set("X-Amz-Content-Sha256", empreinte)
		entetes, noms = "x-amz-content-sha256:"+empreinte+"\n"+entetes, "x-amz-content-sha256;"+noms
	}
	canonique := strings.Join([]string{methode, "/", requete, entetes, noms, empreinte}, "\n")
	portee := date[:8] + "/" + regionDepot + "/imagex/aws4_request"
	aSigner := strings.Join([]string{"AWS4-HMAC-SHA256", date, portee, sha256Hex([]byte(canonique))}, "\n")
	cle := []byte("AWS4" + d.secrete)
	for _, s := range []string{date[:8], regionDepot, "imagex", "aws4_request"} {
		cle = hmac256(cle, s)
	}
	h.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+d.cleID+"/"+portee+", SignedHeaders="+noms+", Signature="+hex.EncodeToString(hmac256(cle, aSigner)))
	return h
}

// versDepot: a request to the storage (no cookie); its JSON answer.
func (c *client) versDepot(ctx context.Context, methode, adresse string, h http.Header, corps []byte, dans any) error {
	if !c.hoteSur(adresse) {
		return errors.New("adresse d'envoi refusée")
	}
	if err := c.cdn.wait(ctx); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, methode, adresse, bytes.NewReader(corps))
	if err != nil {
		return errors.New("adresse d'envoi refusée")
	}
	req.Header = h
	req.Header.Set("User-Agent", c.agent())
	resp, err := c.fichier.Do(req)
	if err != nil {
		return errors.New("envoi de la photo interrompu")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &errHTTP{resp.StatusCode}
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(dans) != nil {
		return errors.New("réponse de TikTok illisible")
	}
	return nil
}

func (c *client) deposer(ctx context.Context, data []byte, ext string) (photoDeposee, error) {
	var r photoDeposee
	d, err := c.configDepot(ctx)
	if err != nil {
		return r, err
	}
	api := func(methode, action string, plus url.Values, corps []byte, dans any) error {
		q := url.Values{"Action": {action}, "Version": {"2018-08-01"}, "ServiceId": {d.service}}
		for k, v := range plus {
			q[k] = v
		}
		rq := requeteCanonique(q)
		return c.versDepot(ctx, methode, "https://"+d.hote+"/?"+rq, d.signer(methode, rq, corps, time.Now()), corps, dans)
	}
	refus := errors.New("TikTok a refusé la photo")

	var ouvert struct {
		Result struct {
			UploadAddress struct {
				StoreInfos []struct {
					StoreURI string `json:"StoreUri"`
					Auth     string
				}
				UploadHosts []string
				SessionKey  string
			}
		}
	}
	if err := api(http.MethodGet, "ApplyImageUpload", url.Values{"FileExtension": {ext}}, nil, &ouvert); err != nil {
		return r, err
	}
	a := ouvert.Result.UploadAddress
	if len(a.StoreInfos) == 0 || len(a.UploadHosts) == 0 || a.SessionKey == "" ||
		a.StoreInfos[0].StoreURI == "" || strings.ContainsAny(a.StoreInfos[0].StoreURI, "?#\\ ") || strings.Contains(a.StoreInfos[0].StoreURI, "..") {
		return r, refus
	}
	h := http.Header{}
	h.Set("Authorization", a.StoreInfos[0].Auth)
	h.Set("Content-CRC32", fmt.Sprintf("%08x", crc32.ChecksumIEEE(data)))
	h.Set("X-Storage-U", c.moi)
	h.Set("Content-Type", "application/octet-stream")
	var depose struct {
		Code int `json:"code"`
	}
	if err := c.versDepot(ctx, http.MethodPost, "https://"+a.UploadHosts[0]+"/upload/v1/"+a.StoreInfos[0].StoreURI, h, data, &depose); err != nil {
		return r, err
	}
	if depose.Code != 2000 {
		return r, refus
	}

	corps, _ := json.Marshal(map[string]any{
		"SessionKey": a.SessionKey,
		"Functions": []any{map[string]any{
			"name": "Encryption", "input": map[string]any{"Config": map[string]string{"copies": "cipher_v2"}},
		}},
	})
	var fini struct {
		Result struct {
			Results []struct {
				Encryption struct {
					URI       string `json:"Uri"`
					SecretKey string
					Algorithm string
				}
			}
		}
	}
	if err := api(http.MethodPost, "CommitImageUpload", nil, corps, &fini); err != nil {
		return r, err
	}
	if len(fini.Result.Results) == 0 {
		return r, refus
	}
	e := fini.Result.Results[0].Encryption
	if k, err := hex.DecodeString(e.SecretKey); err != nil || len(k) != 32 || e.URI == "" || e.Algorithm != "aes-256-gcm" {
		return r, refus
	}
	r.uri, r.cle = e.URI, e.SecretKey
	return r, nil
}
