package main

// Contacts' online presence (PROTOCOLE.md, §5.10).
//
// Setting « Afficher qui est en ligne » ("Show who's online"): JASETTE_PRESENCE=1
// at launch, then the command {"cmd":"presence","on":true|false}. When off, the
// bridge requests nothing and closes the stream.
//
// The "activity status" comes from the PresenceUnifiedJSON stream of the
// Instagram gateway (presence_flux.go), the one the instagram.com site opens. The
// old endpoint /api/v1/direct_v2/get_presence/ returns 404 since 2026: the
// bridge no longer calls it. Stream ids are messaging ids (EIMU),
// the ones of thread members (InteropMessagingUserFBID).

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strconv"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/types"
)

func presenceEnv() bool { return os.Getenv("JASETTE_PRESENCE") == "1" }

type presenceState struct {
	online bool
	last   int64
	user   int64
}

func (p *Pont) newFluxPresence() *fluxPresence {
	return &fluxPresence{nom: "Instagram", config: p.presenceConfig, contacts: p.presenceContacts, recu: p.applyPresence}
}

// setPresence: the setting (command, or socket connection).
func (p *Pont) setPresence(on bool) {
	p.mu.Lock()
	p.presenceOn = on
	ready := p.ready
	if !on {
		p.presence = map[string]presenceState{}
	}
	p.mu.Unlock()
	if on && ready {
		p.flux.demarrer(p.ctx)
	} else if !on {
		p.flux.arreter()
	}
}

// presenceWanted: the current setting.
func (p *Pont) presenceWanted() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.presenceOn
}

// The page state kept by instameow (DumpState): socket ids.
type igEtat struct {
	Configs struct {
		BrowserConfigTable *types.SchedulerJSDefineConfig
	}
}

// presenceConfig: what's needed to open the streamcontroller socket, like
// instameow for typing (same ids, same cookies).
func (p *Pont) presenceConfig() (*fluxConfig, error) {
	p.mu.Lock()
	cli, ready, on := p.cli, p.ready, p.presenceOn
	p.mu.Unlock()
	if cli == nil || !ready || !on {
		return nil, nil
	}
	st, err := cli.DumpState()
	if err != nil || st == nil {
		return nil, err
	}
	var e igEtat
	if err := json.Unmarshal(st, &e); err != nil {
		return nil, err
	}
	t := e.Configs.BrowserConfigTable
	if t == nil || cmp.Or(t.PolarisViewer.ID, t.PolarisViewer.Data.Fbid) == "" {
		return nil, errors.New("ids de la page Instagram absents")
	}
	dial := cli.GetHTTP().GetWebsocketDialer()
	if dial == nil {
		return nil, nil
	}
	return &fluxConfig{
		WSURL:     cli.GetEndpoint("dgw_streamcontroller"),
		Origin:    cli.GetEndpoint("base_url"),
		Referer:   "https://www.instagram.com/direct/inbox/",
		AppID:     cmp.Or(t.DGWWebConfig.AppID, "936619743392459"),
		UserID:    cmp.Or(t.PolarisViewer.ID, t.PolarisViewer.Data.Fbid),
		DeviceID:  t.IGDMqttWebDeviceID.ClientID,
		AppFamily: 3,
		Cookies:   cli.GetCookies().String,
		Dial:      *dial,
	}, nil
}

// presenceContacts: the people in one-to-one conversations, most
// recent first.
func (p *Pont) presenceContacts() []int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	type c struct {
		id int64
		t  int64
	}
	var all []c
	vu := map[int64]bool{}
	for _, cv := range p.convs {
		if cv.Group || cv.Hidden {
			continue
		}
		for _, m := range cv.Members {
			if m != 0 && m != p.me && !vu[m] {
				vu[m] = true
				all = append(all, c{m, max(cv.LastTime, cv.LastActivity)})
			}
		}
	}
	slices.SortFunc(all, func(a, b c) int { return cmp.Compare(b.t, a.t) })
	out := make([]int64, 0, len(all))
	for _, x := range all {
		out = append(out, x.id)
	}
	return out
}

// applyPresence only emits changes, for known one-to-one
// conversations; returns how many people have a conversation.
// complet: the publication carries the full state (absent ones are offline).
func (p *Pont) applyPresence(maj []majPresence, complet bool) int {
	var out []map[string]any
	rattaches := 0
	now := time.Now().UnixMilli()
	p.mu.Lock()
	if !p.presenceOn {
		p.mu.Unlock()
		return 0
	}
	vus := map[string]bool{}
	for _, u := range maj {
		if u.ID == p.me {
			continue
		}
		conv := p.convOfContact(u.ID)
		if conv == "" {
			continue
		}
		rattaches++
		vus[conv] = true
		last := u.Derniere
		if u.Actif {
			last = max(last, now)
		}
		st := presenceState{u.Actif, last, u.ID}
		if old, ok := p.presence[conv]; ok && old.online == st.online && (st.online || old.last == st.last) {
			continue
		}
		p.presence[conv] = st
		out = append(out, presenceEv(conv, u.ID, st))
	}
	if complet {
		for conv, st := range p.presence {
			if vus[conv] || !st.online {
				continue
			}
			st.online = false
			p.presence[conv] = st
			out = append(out, presenceEv(conv, st.user, st))
		}
	}
	p.mu.Unlock()
	for _, ev := range out {
		emit("presence", ev)
	}
	return rattaches
}

func presenceEv(conv string, user int64, st presenceState) map[string]any {
	return map[string]any{"item": map[string]any{
		"conv": conv, "user": strconv.FormatInt(user, 10), "online": st.online, "last_active": st.last,
	}}
}

// convOfContact: a person's one-to-one conversation. Call with p.mu held.
func (p *Pont) convOfContact(fbid int64) string {
	for k, c := range p.convs {
		if c.Group || c.Hidden {
			continue
		}
		for _, m := range c.Members {
			if m == fbid {
				return k
			}
		}
	}
	return ""
}
