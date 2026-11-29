package main

// Author photos in groups and the mosaic for groups without an
// image (PROTOCOLE.md §5.13).
//
//   - Authors: each message from someone else in a group carries « sender_id »
//     (their ACI); their photo is contactAvatar's (the phone's address
//     book if we have it, otherwise the Signal profile and its encrypted photo,
//     decrypted with the profile key), under the rules of
//     photos_auteurs.go (lazy, once per person per day, at
//     most 10 per minute and 200 per day, refusal kept until the next day).
//   - Mosaic: a group without an image gets « avatars_groupe » with its
//     first members and the photos already on disk, with no extra request.

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"time"
)

var errPasConnecte = errors.New("Signal n'est pas connecté")

func (p *Pont) nouveauxAuteurs() *photosAuteurs {
	return nouvellesPhotosAuteurs(filepath.Join(dataDir(), serviceName(), "auteurs.json"),
		func(ctx context.Context, id string) (string, error) {
			cli := p.client()
			if cli == nil {
				return "", errPasConnecte
			}
			ctx, annule := context.WithTimeout(ctx, 30*time.Second)
			defer annule()
			path, err := p.contactAvatar(ctx, cli, id)
			if errors.Is(err, errPasDImage) {
				return "", nil // no photo: initials until tomorrow
			}
			return path, err
		},
		refusSignal)
}

// refusSignal: the server refuses (rate limit, access, profile
// not found): nothing before tomorrow. The rest (network, not connected) is transient.
func refusSignal(err error) bool {
	if errors.Is(err, errPasConnecte) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	return codeRefus.MatchString(err.Error())
}

// HTTP status codes of a refusal, as whole words (never a fragment of an ACI).
var codeRefus = regexp.MustCompile(`\b(401|403|404|413|429)\b|(?i)rate.?limit`)

// photoConnue: an ACI's photo already on disk, whatever its age.
func photoConnue(aci string) string {
	if path, ok := avatarFresh("contact:"+aci, 0); ok {
		return path
	}
	if path, ok := avatarFresh("profil:"+aci, 0); ok {
		return path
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

// mosaiques: « avatars_groupe » for the shown groups that have no
// image, with already-known photos only.
func (p *Pont) mosaiques(convs []string) {
	var envois []map[string]any
	p.mu.Lock()
	moi := p.me.String()
	for _, id := range convs {
		c := p.convs[id]
		if c == nil || !c.Group || c.Avatar != "" {
			continue
		}
		choisis := choisirMosaique(c.Members, func(a string) bool { return a == moi }, photoConnue)
		if len(choisis) < 2 {
			continue
		}
		liste := make([]map[string]any, 0, len(choisis))
		photos := 0
		for _, a := range choisis {
			path := photoConnue(a)
			if path != "" {
				photos++
			}
			liste = append(liste, map[string]any{"name": p.contactName(a), "color": "", "path": path})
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
