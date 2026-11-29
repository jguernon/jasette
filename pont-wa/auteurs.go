package main

// Authors' photos in groups and the mosaic for groups without an
// image (PROTOCOLE.md §5.13).
//
//   - Authors: every message from someone else in a group carries « sender_id »
//     (their JID); their photo comes from GetProfilePictureInfo, with the rules of
//     photos_auteurs.go (lazy, once per person per day, at most
//     10 per minute and 200 per day, a refusal kept until the next day).
//     The files are those of one-to-one thread photos (avatars/): a
//     photo already downloaded for a one-to-one thread is reused without a request.
//   - Mosaic: a group without an image gets « avatars_groupe » with its
//     first members and the photos already on disk, with no extra request.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"go.mau.fi/whatsmeow"
)

var errPasConnecte = errors.New("WhatsApp n'est pas connecté")

func (p *Pont) nouveauxAuteurs() *photosAuteurs {
	return nouvellesPhotosAuteurs(filepath.Join(waDir(), "auteurs.json"),
		func(ctx context.Context, id string) (string, error) {
			cli := p.client()
			if cli == nil {
				return "", errPasConnecte
			}
			path, err := p.fetchPic(cli, id)
			if errors.Is(err, whatsmeow.ErrProfilePictureNotSet) || errors.Is(err, errPasDePhoto) {
				return "", nil // no photo: initials until tomorrow
			}
			return path, err
		},
		// Privacy, rate limit: nothing until tomorrow. Everything else
		// (network, not connected) is transient.
		func(err error) bool {
			return errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized) || errors.Is(err, whatsmeow.ErrIQRateOverLimit) ||
				errors.Is(err, whatsmeow.ErrIQForbidden) || errors.Is(err, whatsmeow.ErrIQNotAuthorized)
		})
}

// avatarSurDisque: a JID's photo already downloaded, however old.
func avatarSurDisque(id string) string {
	matches, _ := filepath.Glob(filepath.Join(mediaDir(), "avatars", avatarName(id)+".*"))
	for _, m := range matches {
		if strings.HasSuffix(m, ".tmp") {
			continue
		}
		if st, err := os.Stat(m); err == nil && st.Size() > 0 {
			return m
		}
	}
	return ""
}

// The number of members in a mosaic (like the other bridges).
const mosaiqueMax = 4

// choisirMosaique: the members shown in a group's mosaic: not
// me, no duplicates, those with a photo first, four at most.
func choisirMosaique(membres []string, moi func(string) bool, photo func(string) string) []string {
	var avec, sans []string
	vus := map[string]bool{}
	for _, m := range membres {
		if m == "" || vus[m] || moi(m) {
			continue
		}
		vus[m] = true
		if photo(m) != "" {
			avec = append(avec, m)
		} else {
			sans = append(sans, m)
		}
	}
	l := append(avec, sans...)
	if len(l) > mosaiqueMax {
		l = l[:mosaiqueMax]
	}
	return l
}

// mosaiques: « avatars_groupe » for shown groups that have no
// image (after p.avatars), with already-known photos only.
func (p *Pont) mosaiques(convs []string) {
	type membre struct{ nom, path string }
	var envois []map[string]any
	p.mu.Lock()
	for _, id := range convs {
		c := p.convs[id]
		if c == nil || !c.Group || c.Community || avatarSurDisque(id) != "" {
			continue
		}
		photo := func(jid string) string {
			if pa := avatarSurDisque(jid); pa != "" {
				return pa
			}
			if pn := p.lidPN[jid]; pn != "" {
				return avatarSurDisque(pn)
			}
			return ""
		}
		choisis := choisirMosaique(c.Members, func(j string) bool { return p.isMe(p.cli, j) }, photo)
		if len(choisis) < 2 {
			continue
		}
		liste := make([]map[string]any, 0, len(choisis))
		photos := 0
		for _, j := range choisis {
			m := membre{nom: p.nameOf(j), path: photo(j)}
			if m.path != "" {
				photos++
			}
			liste = append(liste, map[string]any{"name": m.nom, "color": "", "path": m.path})
		}
		if photos > 0 {
			envois = append(envois, map[string]any{"conv": id, "members": liste})
		}
	}
	p.mu.Unlock()
	for _, e := range envois {
		emit("avatars_groupe", e)
	}
}
