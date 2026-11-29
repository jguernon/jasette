// Link previews supplied by the service (PROTOCOLE.md, §5.9): title,
// description, site and thumbnail of an address in the message, as the service
// sends them along with it. The UI shows them in preference to those it
// would fetch itself.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/mautrix-signal/pkg/signalmeow"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/protobuf/signalpb"
)

// LinkPreview: a message's « link_preview » field (absent if there is none).
type LinkPreview struct {
	URL         string `json:"url"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Site        string `json:"site,omitempty"`
	// The thumbnail: a file written by the bridge (media folder),
	// the https address of an image the UI will fetch, or an attachment
	// to request from the bridge (« download » command, like an attachment).
	Image      string      `json:"image,omitempty"`
	ImageURL   string      `json:"image_url,omitempty"`
	ImageMedia *Attachment `json:"image_media,omitempty"`
}

// nouvelApercu: nil if there is neither an address nor anything to show.
func nouvelApercu(url, titre, description, site string) *LinkPreview {
	url, titre, description = strings.TrimSpace(url), strings.TrimSpace(titre), strings.TrimSpace(description)
	if url == "" || titre == "" && description == "" {
		return nil
	}
	return &LinkPreview{URL: url, Title: titre, Description: description, Site: strings.TrimSpace(site)}
}

// vignetteApercu: writes a thumbnail (JPEG, PNG…) into <media>/apercus,
// named after its content; returns its path, or "" on failure.
func vignetteApercu(data []byte) string {
	if len(data) == 0 || len(data) > 4<<20 {
		return ""
	}
	h := sha256.Sum256(data)
	dir := filepath.Join(mediaDir(), "apercus")
	chemin := filepath.Join(dir, hex.EncodeToString(h[:16])+".jpg")
	if _, err := os.Stat(chemin); err == nil {
		return chemin
	}
	if os.MkdirAll(dir, 0o700) != nil {
		return ""
	}
	tmp := chemin + ".tmp"
	if os.WriteFile(tmp, data, 0o600) != nil || os.Rename(tmp, chemin) != nil {
		_ = os.Remove(tmp)
		return ""
	}
	return chemin
}

// apercuSignal: the first preview Signal sends with the message. Its
// thumbnail is an encrypted attachment: downloaded here (small, 10 s at
// most), only once.
func (p *Pont) apercuSignal(dm *signalpb.DataMessage) *LinkPreview {
	for _, pv := range dm.GetPreview() {
		lp := nouvelApercu(pv.GetUrl(), pv.GetTitle(), pv.GetDescription(), "")
		if lp == nil {
			continue
		}
		if a := pv.GetImage(); a != nil && (a.GetCdnKey() != "" || a.GetCdnId() != 0) && a.GetSize() < 4<<20 {
			brut, _ := proto.Marshal(a)
			h := sha256.Sum256(brut)
			chemin := filepath.Join(mediaDir(), "apercus", "sg-"+hex.EncodeToString(h[:16])+".jpg")
			if _, err := os.Stat(chemin); err == nil {
				lp.Image = chemin
			} else {
				ctx, annule := context.WithTimeout(p.ctx, 10*time.Second)
				data, err := signalmeow.DownloadAttachmentWithPointer(ctx, a, nil, nil)
				annule()
				if err == nil && len(data) > 0 && os.MkdirAll(filepath.Dir(chemin), 0o700) == nil &&
					os.WriteFile(chemin+".tmp", data, 0o600) == nil && os.Rename(chemin+".tmp", chemin) == nil {
					lp.Image = chemin
				} else if err != nil {
					log.Warn().Err(err).Msg("vignette d'aperçu")
				}
			}
		}
		return lp
	}
	return nil
}
