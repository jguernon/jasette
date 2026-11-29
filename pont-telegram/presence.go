package main

// Contacts' online presence (PROTOCOLE.md, §5.10).
//
// « Afficher qui est en ligne » (Show who's online) setting: JASETTE_PRESENCE=1 at launch,
// then the command {"cmd":"presence","on":true|false}. When disabled, the bridge
// ignores statuses.
//
// Telegram gives each person's status (tg.User.Status, in the
// lists) and pushes changes (updateUserStatus): online
// (UserStatusOnline), offline since WasOnline (UserStatusOffline), or
// approximate (« récemment », « cette semaine »…: offline, time
// unknown). The bridge never declares itself « online »
// (account.updateStatus): the phone keeps its notifications.

import (
	"os"
	"time"

	"github.com/gotd/td/tg"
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

// notePresence: call with p.mu held. Emits only changes, for known
// one-to-one conversations.
func (p *Pont) notePresence(k string, st tg.UserStatusClass) {
	if !p.presenceOn || st == nil || p.convs[k] == nil || k == keyOf('u', p.me) {
		return
	}
	var s presenceState
	switch v := st.(type) {
	case *tg.UserStatusOnline:
		s = presenceState{true, time.Now().UnixMilli()}
	case *tg.UserStatusOffline:
		s = presenceState{false, int64(v.WasOnline) * 1000}
	default:
		s = presenceState{false, 0}
	}
	if old, ok := p.presence[k]; ok && old.online == s.online && (s.online || old.last == s.last) {
		return
	}
	if _, ok := p.presence[k]; !ok && !s.online && s.last == 0 {
		// Nothing to show: no point announcing it.
		p.presence[k] = s
		return
	}
	p.presence[k] = s
	emit("presence", map[string]any{"item": map[string]any{
		"conv": k, "user": k, "online": s.online, "last_active": s.last,
	}})
}
