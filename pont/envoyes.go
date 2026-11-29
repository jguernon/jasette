package main

// Images and files I send: Google then echoes the message back with
// only the file name (no media id), and other
// devices (the phone, as a server client) only had a name to
// show. So here, at send time, we keep the attachment as Google
// received it (id, key, type, size), with a copy of the file in the
// attachment cache: the echoed message finds it by its tmp_id or by the
// file name.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
)

type envoye struct {
	Piece Attachment `json:"piece"`
	TmpID string     `json:"tmp_id,omitempty"`
	Quand int64      `json:"quand"`
}

var (
	envoyesMu sync.Mutex
	envoyes   map[string]envoye // file name -> attachment
)

const envoyesMax = 500

func cheminEnvoyes() string { return filepath.Join(dataDir(), "envoyes.json") }

func chargerEnvoyes() {
	if envoyes != nil {
		return
	}
	envoyes = map[string]envoye{}
	if b, err := os.ReadFile(cheminEnvoyes()); err == nil {
		_ = json.Unmarshal(b, &envoyes)
	}
}

// retenirEnvoye: called after UploadMedia, before sending the message.
func retenirEnvoye(media *gmproto.MediaContent, nom, mime, tmp string, data []byte) {
	if media == nil || media.GetMediaID() == "" || nom == "" {
		return
	}
	p := Attachment{
		MediaID: media.GetMediaID(),
		Key:     media.GetDecryptionKey(),
		Mime:    mime,
		Name:    nom,
		Size:    int64(len(data)),
		W:       int64(media.GetDimensions().GetWidth()),
		H:       int64(media.GetDimensions().GetHeight()),
	}
	// The local copy: downloading this attachment finds it right away.
	dir := filepath.Join(mediaDir(), "pieces")
	_ = os.MkdirAll(dir, 0o700)
	_ = writeWhole(filepath.Join(dir, hashName(p.MediaID)+extension(mime, data)), data)

	envoyesMu.Lock()
	defer envoyesMu.Unlock()
	chargerEnvoyes()
	envoyes[nom] = envoye{Piece: p, TmpID: tmp, Quand: time.Now().Unix()}
	// The oldest ones are dropped beyond the limit.
	for len(envoyes) > envoyesMax {
		var vieux string
		var t int64 = 1 << 62
		for k, e := range envoyes {
			if e.Quand < t {
				vieux, t = k, e.Quand
			}
		}
		delete(envoyes, vieux)
	}
	if b, err := json.Marshal(envoyes); err == nil {
		_ = writeWhole(cheminEnvoyes(), b)
		_ = os.Chmod(cheminEnvoyes(), 0o600)
	}
}

// pieceEnvoyee: the attachment kept for one of my messages echoed without it.
func pieceEnvoyee(nom, tmp string) (Attachment, bool) {
	envoyesMu.Lock()
	defer envoyesMu.Unlock()
	chargerEnvoyes()
	if e, ok := envoyes[nom]; ok && nom != "" {
		return e.Piece, true
	}
	if tmp != "" {
		for _, e := range envoyes {
			if e.TmpID == tmp {
				return e.Piece, true
			}
		}
	}
	return Attachment{}, false
}
