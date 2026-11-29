package main

// Received photos and videos: downloaded only when a client asks
// (`download`), one at a time, paced like every call reaching Snap. The
// helper resolves, downloads and decrypts; the file lands in
// <media>/pieces/<hash>.<ext> and is reused afterwards.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const maxPieces = 10

var telechargement sync.Mutex // one download at a time

func mediaDir() string {
	if d := os.Getenv("JASETTE_MEDIA"); d != "" {
		return d
	}
	return filepath.Join(dataDir(), "media")
}

func hashName(s string) string {
	h := sha256.Sum256([]byte("snapchat|" + s))
	return hex.EncodeToString(h[:16])
}

func (p *Pont) download(cmd Cmd) {
	fail := func(err error) {
		emit("media", map[string]any{"media_id": cmd.MediaID, "error": err.Error()})
	}
	ref := string(cmd.Key)
	if cmd.MediaID == "" || !strings.Contains(cmd.MediaID, "#") || ref == "" || len(ref) > 16384 || !json.Valid(cmd.Key) {
		fail(errMediaRecu)
		return
	}
	dir := filepath.Join(mediaDir(), "pieces")
	base := hashName(cmd.MediaID)
	if l, _ := filepath.Glob(filepath.Join(dir, base+".*")); len(l) > 0 {
		for _, m := range l {
			if !strings.HasSuffix(m, ".tmp") {
				emit("media", map[string]any{"media_id": cmd.MediaID, "path": m, "full": true})
				return
			}
		}
	}
	telechargement.Lock()
	defer telechargement.Unlock()
	res, err := p.appel("download", "download", map[string]any{"ref": ref, "dir": dir, "name": base})
	if err != nil {
		logf("média : %v", err)
		if errors.Is(err, errPasPret) {
			fail(err)
			return
		}
		fail(errors.New(errMediaRecu.Error() + " (" + err.Error() + ")"))
		return
	}
	var r struct {
		Path string `json:"path"`
		Mime string `json:"mime"`
	}
	if json.Unmarshal(res, &r) != nil || r.Path == "" || filepath.Dir(r.Path) != dir {
		fail(errMediaRecu)
		return
	}
	emit("media", map[string]any{"media_id": cmd.MediaID, "path": r.Path, "full": true, "mime": r.Mime})
}
