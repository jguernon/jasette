// Link previews provided by the service (PROTOCOLE.md, §5.9): title,
// description, site and thumbnail of an address in the message, as the service
// sends them along with it. The interface shows them in preference to those it
// would fetch itself.
package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"go.mau.fi/mautrix-meta/pkg/instameow/slidetypes"
)

// LinkPreview: a message's « link_preview » field (absent if there is none).
type LinkPreview struct {
	URL         string `json:"url"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Site        string `json:"site,omitempty"`
	// The thumbnail: a file written by the bridge (media folder),
	// the https address of an image the interface will fetch, or an item
	// to request from the bridge (command « download », like an attachment).
	Image      string      `json:"image,omitempty"`
	ImageURL   string      `json:"image_url,omitempty"`
	ImageMedia *Attachment `json:"image_media,omitempty"`
}

// nouvelApercu: nil if there is no address and nothing to show.
func nouvelApercu(url, titre, description, site string) *LinkPreview {
	url, titre, description = strings.TrimSpace(url), strings.TrimSpace(titre), strings.TrimSpace(description)
	if url == "" || titre == "" && description == "" {
		return nil
	}
	return &LinkPreview{URL: url, Title: titre, Description: description, Site: strings.TrimSpace(site)}
}

// vignetteApercu: writes a thumbnail (JPEG, PNG…) to <media>/apercus,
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

// apercuIG: the preview of an Instagram share that leads to a web address
// (title, caption, author); nil otherwise.
func apercuIG(x *slidetypes.XMAContent) *LinkPreview {
	if x == nil {
		return nil
	}
	lien := xmaLink(x)
	if lien == "" {
		return nil
	}
	titre := cmp.Or(x.TitleText, x.XMATitle)
	site := ""
	if x.HeaderTitleText != "" && x.HeaderTitleText != titre {
		site = x.HeaderTitleText
	}
	return nouvelApercu(lien, cmp.Or(titre, x.HeaderTitleText), cmp.Or(x.SubtitleText, x.CaptionBodyText), site)
}

// contientLien: does the text already have a web address?
func contientLien(texte string) bool {
	t := strings.ToLower(texte)
	return strings.Contains(t, "http://") || strings.Contains(t, "https://") || strings.Contains(t, "www.")
}

func joindre(texte, ajout string) string {
	if texte == "" {
		return ajout
	}
	return texte + "\n\n" + ajout
}
