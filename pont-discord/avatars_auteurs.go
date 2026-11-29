package main

// Server and author images (Groups tab, PROTOCOLE.md §5.13).
//
//   - A server's icon: {"ev":"avatar","conv":"g<guild>","path":…},
//     once per URL; clients also show it for the server's channels
//     that have no image of their own.
//   - The photo of a message's author, in a server channel or a
//     private group: the message carries "sender_id", and
//     {"ev":"sender_avatar","service":"discord","id":<author>,"path":…}
//     gives their photo. Lazy: only for messages actually loaded or
//     received, once per URL, at most avatarsParMinute downloads per
//     minute (on top of the CDN pacing). A photo already on disk is
//     given again, without network, with each history page.
//     The server-specific avatar (member.avatar) first, otherwise the
//     account's; no avatar, nothing: clients show the initial.

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/bwmarrin/discordgo"
)

// At most this many author photos downloaded per minute.
const avatarsParMinute = 20

type demandeAuteur struct{ id, url string }

// auteurURL: the photo of a message's author (128 px, static).
func auteurURL(dm *discordgo.Message, guild string) string {
	if dm.Author == nil {
		return ""
	}
	if guild != "" && dm.Member != nil && dm.Member.Avatar != "" {
		return discordgo.EndpointGuildMemberAvatar(guild, dm.Author.ID, dm.Member.Avatar) + "?size=128"
	}
	return avatarURL(dm.Author)
}

func cheminAvatar(url string) string {
	return filepath.Join(mediaDir(), "avatars", hashName(url)+".png")
}

func surDisque(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Size() > 0
}

// noteAuteur: a message from someone else in a group or channel. Sets
// sender_id, requests the photo if it is new and returns the one already on
// disk (to give back to clients), or "". Call with p.mu held.
func (p *Pont) noteAuteur(m *Message, dm *discordgo.Message, c *chanState) string {
	if m.FromMe || dm.Author == nil || c == nil || (c.guild == "" && (c.ch == nil || c.ch.Type != discordgo.ChannelTypeGroupDM)) {
		return ""
	}
	m.SenderID = dm.Author.ID
	url := auteurURL(dm, c.guild)
	if url == "" {
		return ""
	}
	if p.auteurs[dm.Author.ID] == url {
		if path := cheminAvatar(url); surDisque(path) {
			return path
		}
		return ""
	}
	p.auteurs[dm.Author.ID] = url
	select {
	case p.fileAuteurs <- demandeAuteur{dm.Author.ID, url}:
	default:
		// Queue full: we'll ask again next time.
		delete(p.auteurs, dm.Author.ID)
	}
	return ""
}

// emitAuteurs: the author photos already on disk (id → path).
func emitAuteurs(connues map[string]string) {
	for id, path := range connues {
		emit("sender_avatar", map[string]any{"service": serviceName(), "id": id, "path": path})
	}
}

// boucleAuteurs: the requested photos, one at a time, at most
// avatarsParMinute per minute; those already on disk without waiting.
func (p *Pont) boucleAuteurs() {
	rythme := throttle{gap: time.Minute / avatarsParMinute}
	for {
		var d demandeAuteur
		select {
		case <-p.ctx.Done():
			return
		case d = <-p.fileAuteurs:
		}
		path := cheminAvatar(d.url)
		if !surDisque(path) {
			if rythme.wait(p.ctx) != nil {
				return
			}
			ctx, annule := context.WithTimeout(p.ctx, time.Minute)
			path = p.fetchImage(ctx, d.url)
			annule()
		}
		if path == "" {
			p.mu.Lock()
			if p.auteurs[d.id] == d.url {
				delete(p.auteurs, d.id) // another try later
			}
			p.mu.Unlock()
			continue
		}
		emitAuteurs(map[string]string{d.id: path})
	}
}

// guildIconURL: a server's icon (128 px, static), or "".
func guildIconURL(gs *guildState) string {
	if gs.icon == "" {
		return ""
	}
	return discordgo.EndpointGuildIcon(gs.id, gs.icon) + "?size=128"
}

// fetchGuildIcons: each server's icon, once per URL, at the
// CDN's pace (like the web client's server column).
func (p *Pont) fetchGuildIcons() {
	p.mu.Lock()
	var todo []demandeAuteur
	for id, gs := range p.guilds {
		conv := "g" + id
		if url := guildIconURL(gs); url != "" && p.avatars[conv] != url {
			todo = append(todo, demandeAuteur{conv, url})
		}
	}
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 10*time.Minute)
	defer annule()
	for _, d := range todo {
		path := p.fetchImage(ctx, d.url)
		if path == "" {
			if ctx.Err() != nil {
				return
			}
			continue
		}
		p.mu.Lock()
		p.avatars[d.id] = d.url
		p.mu.Unlock()
		emit("avatar", map[string]any{"conv": d.id, "path": path})
	}
}
