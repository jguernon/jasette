// Link previews provided by the service (PROTOCOLE.md, §5.9): title,
// description, site and thumbnail of an address in the message, as the service
// sends them along with it. The interface shows them in preference to those it
// would fetch itself.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"go.mau.fi/mautrix-meta/pkg/messagix/table"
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

// apercuXMA: the preview of a shared link (Messenger or Instagram "XMA"
// attachment): nil if it isn't a web link with a title.
func apercuXMA(titre, sousTitre, action string, cta *table.LSInsertAttachmentCta) *LinkPreview {
	lien := action
	if cta != nil {
		if strings.HasPrefix(cta.Type_, "xma_poll_") {
			return nil
		}
		lien = firstOf(lien, cta.ActionUrl, cta.NativeUrl)
	}
	lien = deballerLien(lien)
	if !strings.HasPrefix(lien, "http") {
		return nil
	}
	return nouvelApercu(lien, titre, sousTitre, "")
}

// deballerLien: l.facebook.com/l.php?u=… and l.instagram.com/?u=… lead to u.
func deballerLien(lien string) string {
	u, err := url.Parse(lien)
	if err != nil {
		return lien
	}
	h := strings.ToLower(u.Hostname())
	if h == "l.facebook.com" || h == "lm.facebook.com" || h == "l.messenger.com" || h == "l.instagram.com" {
		if v := u.Query().Get("u"); strings.HasPrefix(v, "http") {
			return v
		}
	}
	return lien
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
