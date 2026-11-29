package main

// Author photos in groups (PROTOCOLE.md §5.13), like the Discord
// bridge: each message from someone else in a group carries « sender_id »,
// and {"ev":"sender_avatar","service":…,"id":<sender_id>,"path":…} gives their
// photo. Lazy: only for messages actually loaded or
// received, once per person and per session (the server then replays
// the event to clients that arrive), at most auteursParMinute
// downloads per minute. The photos come from the same cache as those
// of one-on-one threads (« contact:<id> »): already on disk, they go out
// without network.

import (
	"os"
	"path/filepath"
	"time"
)

const auteursParMinute = 20

// noteAuteur: sets sender_id on a message from someone else in a group and
// requests their photo the first time. Call with p.mu held.
func (p *Pont) noteAuteur(r *msgRow, m *Message) {
	if m.FromMe || r.SenderID == 0 || r.SenderID == p.me {
		return
	}
	c := p.convs[r.Conv]
	if c == nil || !isGroupType(c.Type) {
		return
	}
	m.Auteur = idStr(r.SenderID)
	if p.auteurs == nil || p.auteurs[r.SenderID] {
		return
	}
	ct := p.contacts[r.SenderID]
	if ct == nil || ct.Avatar == "" {
		return // no address (yet): we will retry on the next message
	}
	p.auteurs[r.SenderID] = true
	select {
	case p.fileAuteurs <- r.SenderID:
	default:
		delete(p.auteurs, r.SenderID) // queue full: later
	}
}

// A contact photo already on disk, whatever its age.
func avatarSurDisque(id string) string {
	matches, _ := filepath.Glob(filepath.Join(mediaDir(), "avatars", hashName(id)+".*"))
	for _, m := range matches {
		if st, err := os.Stat(m); err == nil && st.Size() > 0 && filepath.Ext(m) != ".tmp" {
			return m
		}
	}
	return ""
}

// boucleAuteurs: one request at a time; a photo on disk goes out
// right away, a download waits its turn (auteursParMinute).
func (p *Pont) boucleAuteurs() {
	var dernier time.Time
	ecart := time.Minute / auteursParMinute
	for {
		var id int64
		select {
		case <-p.ctx.Done():
			return
		case id = <-p.fileAuteurs:
		}
		cle := "contact:" + idStr(id)
		path := avatarSurDisque(cle)
		if path == "" {
			if attente := ecart - time.Since(dernier); attente > 0 {
				select {
				case <-time.After(attente):
				case <-p.ctx.Done():
					return
				}
			}
			dernier = time.Now()
			p.mu.Lock()
			url := ""
			if ct := p.contacts[id]; ct != nil {
				url = ct.Avatar
			}
			p.mu.Unlock()
			if pa, err := p.fetchAvatar(cle, url); err == nil {
				path = pa
			} else {
				log.Debug().Err(err).Msg("photo d'un auteur")
			}
		}
		if path == "" {
			continue // kept as requested: no retry in this session
		}
		emit("sender_avatar", map[string]any{"service": serviceName(), "id": idStr(id), "path": path})
	}
}
