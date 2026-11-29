// The name and photo chosen by hand for a person: the `contacts_perso`
// mark (PROTOCOLE.md, §5.5, « Règle des contacts perso ») and the
// folder of their photos, <media>/contacts/ (§6.2, `put` with
// "garder":"contact").
//
// The server only keeps, cleans, merges and broadcasts the mark, like
// moods; the photo is an opaque path to it (clients download it
// via `get`, which only serves the allowed roots, §6.1).
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	contactsPersoMax     = 5000    // max entries
	tailleNomPersoMax    = 256     // max bytes per name
	tailleCheminPhotoMax = 1024    // max bytes per photo path
	taillePhotoPersoMax  = 8 << 20 // one kept photo (already scaled to 512 px by the client)
	agePhotoOrpheline    = 24 * time.Hour
)

// ContactPerso: a person's name and photo, chosen in their profile.
// Empty name: the service's; empty Photo: the service's. Google: the
// person asked to also save it in Google Contacts (a paired phone
// that has the permission applies it, once).
type ContactPerso struct {
	Nom    string `json:"nom,omitempty"`
	Photo  string `json:"photo,omitempty"`
	Google bool   `json:"google,omitempty"`
}

// nettoyerContactsPerso: never nil; clean ids; name and path bounded and
// UTF-8 (otherwise emptied); an entry without name or photo goes; 5000 max.
func nettoyerContactsPerso(m map[string]ContactPerso) map[string]ContactPerso {
	r := make(map[string]ContactPerso, len(m))
	for id, c := range m {
		if !idValide(id) {
			continue
		}
		c.Nom = strings.TrimSpace(c.Nom)
		if len(c.Nom) > tailleNomPersoMax || !utf8.ValidString(c.Nom) || strings.ContainsAny(c.Nom, "\x00\n\r") {
			c.Nom = ""
		}
		if len(c.Photo) > tailleCheminPhotoMax || !utf8.ValidString(c.Photo) || strings.ContainsRune(c.Photo, 0) {
			c.Photo = ""
		}
		if c.Nom == "" && c.Photo == "" {
			continue
		}
		if len(r) >= contactsPersoMax {
			break
		}
		r[id] = c
	}
	return r
}

// lireContactsPerso: the `contacts_perso` value of a frame, leniently
// (a malformed entry is skipped). False if absent, null or not an
// object: nothing changes.
func lireContactsPerso(brute json.RawMessage) (map[string]ContactPerso, bool) {
	if len(brute) == 0 || string(brute) == "null" {
		return nil, false
	}
	var o map[string]json.RawMessage
	if json.Unmarshal(brute, &o) != nil {
		return nil, false
	}
	r := make(map[string]ContactPerso, len(o))
	for id, e := range o {
		var c struct {
			Nom    json.RawMessage `json:"nom"`
			Photo  json.RawMessage `json:"photo"`
			Google json.RawMessage `json:"google"`
		}
		if json.Unmarshal(e, &c) != nil {
			continue
		}
		var p ContactPerso
		_ = json.Unmarshal(c.Nom, &p.Nom)
		_ = json.Unmarshal(c.Photo, &p.Photo)
		_ = json.Unmarshal(c.Google, &p.Google)
		r[id] = p
	}
	return nettoyerContactsPerso(r), true
}

func egalesContactsPerso(a, b map[string]ContactPerso) bool {
	if len(a) != len(b) {
		return false
	}
	for id, c := range a {
		if v, ok := b[id]; !ok || v != c {
			return false
		}
	}
	return true
}

// unirContactsPerso: the entries of `dabord`, then those of `ensuite` for
// the ids it doesn't have (like moods).
func unirContactsPerso(dabord, ensuite map[string]ContactPerso) map[string]ContactPerso {
	r := make(map[string]ContactPerso, len(dabord)+len(ensuite))
	for id, c := range ensuite {
		r[id] = c
	}
	for id, c := range dabord {
		r[id] = c
	}
	return nettoyerContactsPerso(r)
}

// ---- Photos ----

// photosContactsDir: <media>/contacts, served by `get` (under media).
func photosContactsDir() string {
	d := filepath.Join(mediaDir(), "contacts")
	_ = os.MkdirAll(d, 0o700)
	return d
}

// extensionsPhotoPerso: the images kept as a contact photo.
var extensionsPhotoPerso = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true}

// garderPhotoContact: a finished upload becomes a contact photo,
// <media>/contacts/<sha256 (32 hex)>.<ext> (same content, same
// file). The upload is deleted. Returns the kept path.
func garderPhotoContact(depot string) (string, error) {
	defer os.RemoveAll(filepath.Dir(depot))
	ext := strings.ToLower(filepath.Ext(depot))
	if !extensionsPhotoPerso[ext] {
		return "", errors.New("pas une image (jpg, png ou webp)")
	}
	f, err := os.Open(depot)
	if err != nil {
		return "", errors.New("dépôt illisible")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		return "", errors.New("dépôt illisible")
	}
	if st.Size() == 0 || st.Size() > taillePhotoPersoMax {
		return "", errors.New("photo trop grosse")
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", errors.New("dépôt illisible")
	}
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	dest := filepath.Join(photosContactsDir(), hex.EncodeToString(h.Sum(nil))[:32]+ext)
	if _, err := os.Stat(dest); err == nil {
		// Already kept: refreshed, so cleanup doesn't take it before the mark does.
		now := time.Now()
		_ = os.Chtimes(dest, now, now)
		return dest, nil
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", errors.New("dépôt illisible")
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return "", errors.New("dépôt illisible")
	}
	if err := ecrireAtomique(dest, data); err != nil {
		return "", errors.New("photo impossible à garder")
	}
	return dest, nil
}

// menagePhotosContacts: deletes the photos in <media>/contacts that no
// `contacts_perso` entry names anymore, if older than a day (a photo
// just uploaded is still waiting for its mark).
func menagePhotosContacts(m map[string]ContactPerso) {
	dir := filepath.Join(mediaDir(), "contacts")
	entrees, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	nommees := map[string]bool{}
	for _, c := range m {
		if c.Photo != "" {
			nommees[filepath.Base(c.Photo)] = true
		}
	}
	for _, e := range entrees {
		if e.IsDir() || nommees[e.Name()] {
			continue
		}
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > agePhotoOrpheline {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}
