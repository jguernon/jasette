package main

// Author photos in groups and the mosaic for groups without an
// image (PROTOCOLE.md §5.13).
//
//   - Authors: each message from someone else in a group or supergroup
//     carries « sender_id » (« u<id> »); their profile photo (the small
//     version) comes from peerAvatar, with the rules of photos_auteurs.go
//     (lazy, once per person per day, at most 10 per minute
//     and 200 per day, refusal kept until the next day). A photo hidden by
//     privacy has no identifier: initials, without a request.
//   - Mosaic: a group without an image receives « avatars_groupe » with its
//     latest authors (Telegram doesn't give the member list without a
//     request) and the photos already on disk, with no extra request.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/gotd/td/tgerr"
)

func (p *Pont) nouveauxAuteurs() *photosAuteurs {
	return nouvellesPhotosAuteurs(filepath.Join(dataDir(), serviceName(), "auteurs.json"),
		func(ctx context.Context, id string) (string, error) {
			ctx, annule := context.WithTimeout(ctx, 30*time.Second)
			defer annule()
			path, err := p.peerAvatar(ctx, id)
			if errors.Is(err, errPasDImage) {
				return "", nil // no photo (or hidden): initials until tomorrow
			}
			return path, err
		},
		refusTelegram)
}

// refusTelegram: an error from Telegram itself (FLOOD_WAIT, access,
// unknown peer…): nothing before tomorrow. The rest (network, offline) is transient.
func refusTelegram(err error) bool {
	if _, ok := tgerr.As(err); ok {
		return true
	}
	return false
}

// photoConnue: a peer's photo already on disk, without a request. Call
// without p.mu (reads the database).
func (p *Pont) photoConnue(k string) string {
	var path string
	if p.loadKV("avatar:"+k, &path) && path != "" {
		if st, err := os.Stat(path); err == nil && st.Size() > 0 {
			return path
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

// mosaiques: « avatars_groupe » for the shown groups that have no
// image, with their latest stored authors and the already-known photos.
func (p *Pont) mosaiques(convs []string) {
	p.mu.Lock()
	moi := keyOf('u', p.me)
	var groupes []string
	for _, k := range convs {
		if pe := p.peers[k]; pe != nil && pe.Photo == 0 && (pe.Kind == 'g' || (pe.Kind == 'c' && !pe.Broadcast)) {
			groupes = append(groupes, k)
		}
	}
	p.mu.Unlock()
	for _, k := range groupes {
		if p.ctx.Err() != nil {
			return
		}
		var auteurs []string
		for _, r := range p.queryMsgs(k, 0, "", 60) {
			if !r.FromMe && len(r.SenderID) > 1 && r.SenderID[0] == 'u' {
				auteurs = append(auteurs, r.SenderID)
			}
		}
		photos := map[string]string{}
		for _, a := range auteurs {
			if _, ok := photos[a]; !ok {
				photos[a] = p.photoConnue(a)
			}
		}
		choisis := choisirMosaique(auteurs, func(a string) bool { return a == moi }, func(a string) string { return photos[a] })
		if len(choisis) < 2 {
			continue
		}
		liste := make([]map[string]any, 0, len(choisis))
		n := 0
		p.mu.Lock()
		for _, a := range choisis {
			if photos[a] != "" {
				n++
			}
			liste = append(liste, map[string]any{"name": p.peerName(a), "color": "", "path": photos[a]})
		}
		p.mu.Unlock()
		if n > 0 {
			emit("avatars_groupe", map[string]any{"conv": k, "members": liste})
		}
	}
}
