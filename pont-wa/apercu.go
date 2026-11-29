// Link previews supplied by the service (PROTOCOLE.md, §5.9): title,
// description, site and thumbnail of an address in the message, as the service
// sends them along with it. The UI shows them in preference to those it
// would fetch itself.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"go.mau.fi/whatsmeow/proto/waE2E"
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

// apercuWA: the preview WhatsApp sends with a text message (title,
// description and JPEG thumbnail embedded in the message).
func apercuWA(x *waE2E.ExtendedTextMessage) *LinkPreview {
	lp := nouvelApercu(x.GetMatchedText(), x.GetTitle(), x.GetDescription(), "")
	if lp != nil {
		lp.Image = vignetteApercu(x.GetJPEGThumbnail())
	}
	return lp
}
