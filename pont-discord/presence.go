package main

// Contacts' online presence (PROTOCOLE.md, §5.10), like the other
// bridges: {"ev":"presence","item":{"conv","user","online","last_active"}}.
//
// Setting « Afficher qui est en ligne » (Show who's online): JASETTE_PRESENCE=1 at launch,
// then the command {"cmd":"presence","on":true|false}. Disabled, the bridge
// ignores statuses.
//
// Discord itself pushes friends' presence to a user account
// (READY, then PRESENCE_UPDATE): no extra request. "online",
// "idle" and "dnd" count as online; Discord never says since
// when someone has been offline: last_active 0, unless the bridge saw them
// go offline (then, that moment). The bridge itself always declares
// itself "invisible" (like mautrix-discord): the phone keeps its
// notifications and nobody sees Jasette online.

import (
	"os"
	"time"

	"github.com/bwmarrin/discordgo"
)

func presenceEnv() bool { return os.Getenv("JASETTE_PRESENCE") == "1" }

type presenceState struct {
	online bool
	last   int64
}

func (p *Pont) setPresence(on bool) {
	p.mu.Lock()
	p.presenceOn = on
	if !on {
		p.presence = map[string]presenceState{}
	}
	p.mu.Unlock()
}

// notePresence: call with p.mu held. Emits only changes, for
// known private (one-to-one) messages.
func (p *Pont) notePresence(userID string, st discordgo.Status) {
	if !p.presenceOn || userID == p.meID() {
		return
	}
	conv := ""
	for id, c := range p.chans {
		if c.ch.Type != discordgo.ChannelTypeDM {
			continue
		}
		for _, u := range c.ch.Recipients {
			if u != nil && u.ID == userID {
				conv = id
			}
		}
	}
	if conv == "" {
		return
	}
	online := st == discordgo.StatusOnline || st == discordgo.StatusIdle || st == discordgo.StatusDoNotDisturb
	s := presenceState{online: online}
	if online {
		s.last = time.Now().UnixMilli()
	}
	old, seen := p.presence[conv]
	if seen && old.online == s.online {
		return
	}
	if seen && old.online && !online {
		s.last = time.Now().UnixMilli() // seen online until now
	}
	p.presence[conv] = s
	if !seen && !online {
		return // nothing to show
	}
	emit("presence", map[string]any{"item": map[string]any{
		"conv": conv, "user": userID, "online": s.online, "last_active": s.last,
	}})
}
