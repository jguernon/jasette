package main

// Friends (« Nouveau message ») and incoming friend requests.
//
//   - search: the account's FRIENDS only (Snap's friend list, kept in
//     memory), filtered here by display name / username; never Snap's
//     global user search.
//   - new: a friend → their 1:1 conversation (a known one, otherwise the
//     helper resolves or creates it like Snap's web client).
//   - friend requests: shown as conversations `ami:<user id>` with
//     `request: true` (PROTOCOLE.md « Message requests »). `accept` = Snap's
//     accept (the web's mutation), on the user's click only. « Ignorer » is
//     Jasette's own archive mark, in the clients: nothing reaches Snap.
//   - read with the paced list refresh (≥ 15 min) and once at start, plus a
//     friend request pushed by Snap's own state; no polling loop.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// prefixeDemande: the conversation id of a friend request.
const prefixeDemande = "ami:"

// texteDemande: the request's preview (clients show it as their « 👋 » line).
const texteDemande = "👋 Voudrait discuter avec vous"

type ami struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username"`
}

type demande struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Username  string `json:"username"`
	Time      int64  `json:"time"`
	AvatarURL string `json:"avatar_url"`
	avatar    string // local file, once fetched
}

func (d *demande) out() Conversation {
	name := firstOf(d.Name, d.Username, "Snapchat")
	prev := texteDemande
	if d.Username != "" {
		prev += " · @" + d.Username
	}
	return Conversation{
		ID: prefixeDemande + d.ID, Name: name, Preview: prev, Time: d.Time, Unread: true,
		Color: "#FFFC00", Members: []string{name}, Request: true,
	}
}

// lireAmis: friends and received requests from the helper. refresh: Snap's
// SyncFriends first (only from the 15-minute list refresh).
func (p *Pont) lireAmis(refresh bool) {
	res, err := p.appel("amis", "friends", map[string]any{"refresh": refresh})
	if err != nil {
		logf("amis : %v", err)
		return
	}
	var r struct {
		Friends  []ami     `json:"friends"`
		Requests []demande `json:"requests"`
	}
	if json.Unmarshal(res, &r) != nil {
		return
	}
	maintenant := time.Now().UnixMilli()
	p.mu.Lock()
	p.amis = map[string]ami{}
	for _, f := range r.Friends {
		if f.ID != "" {
			p.amis[f.ID] = f
		}
	}
	nouv := map[string]*demande{}
	var venues, parties []string
	for _, d := range r.Requests {
		if d.ID == "" {
			continue
		}
		dd := d
		if old := p.demandes[d.ID]; old != nil {
			dd.avatar = old.avatar
			if dd.Time == 0 {
				dd.Time = old.Time
			}
		} else {
			venues = append(venues, d.ID)
		}
		if dd.Time == 0 {
			dd.Time = maintenant
		}
		nouv[d.ID] = &dd
	}
	for id := range p.demandes {
		if nouv[id] == nil {
			parties = append(parties, id)
		}
	}
	p.demandes = nouv
	p.mu.Unlock()
	sort.Strings(parties)
	sort.Strings(venues)
	// Accepted or withdrawn elsewhere: gone from Jasette too.
	for _, id := range parties {
		emit("deleted", map[string]any{"conv": prefixeDemande + id})
	}
	for _, id := range venues {
		p.emitDemande(id)
	}
	p.avatarsDemandes()
}

func (p *Pont) emitDemande(id string) {
	p.mu.Lock()
	d := p.demandes[id]
	var item Conversation
	if d != nil {
		item = d.out()
	}
	p.mu.Unlock()
	if d != nil {
		emit("conversation", map[string]any{"item": item})
	}
}

// demandeRecue: a request pushed by Snap's state (helper `friend_request`).
func (p *Pont) demandeRecue(d demande) {
	if d.ID == "" {
		return
	}
	p.mu.Lock()
	_, deja := p.demandes[d.ID]
	_, amie := p.amis[d.ID]
	if !deja && !amie {
		if d.Time == 0 {
			d.Time = time.Now().UnixMilli()
		}
		p.demandes[d.ID] = &d
	}
	p.mu.Unlock()
	if !deja && !amie {
		p.emitDemande(d.ID)
	}
}

// avatarsDemandes: each requester's Bitmoji, once (a file already saved is
// reused), sent as the request conversation's `avatar`.
func (p *Pont) avatarsDemandes() {
	p.mu.Lock()
	var l []demande
	for _, d := range p.demandes {
		if d.AvatarURL != "" {
			l = append(l, *d)
		}
	}
	p.mu.Unlock()
	sort.Slice(l, func(i, j int) bool { return l[i].ID < l[j].ID })
	dir := filepath.Join(mediaDir(), "avatars")
	for _, d := range l {
		chemin := d.avatar
		if chemin == "" {
			name := hashName("avatar|" + d.AvatarURL)
			for _, ext := range []string{".webp", ".png", ".jpg"} {
				if st, err := os.Stat(filepath.Join(dir, name+ext)); err == nil && st.Size() > 0 {
					chemin = filepath.Join(dir, name+ext)
					break
				}
			}
			if chemin == "" {
				res, err := p.appel("avatar", "avatar", map[string]any{"url": d.AvatarURL, "dir": dir, "name": name})
				if err != nil {
					logf("avatar : %v", err)
					continue
				}
				var r struct {
					Path string `json:"path"`
				}
				if json.Unmarshal(res, &r) != nil || r.Path == "" {
					continue
				}
				chemin = r.Path
			}
			p.mu.Lock()
			if x := p.demandes[d.ID]; x != nil {
				x.avatar = chemin
			}
			p.mu.Unlock()
		}
		emit("avatar", map[string]any{"conv": prefixeDemande + d.ID, "path": chemin})
	}
}

// accepterDemande: « Accepter », the user's click. Then the conversation
// with the new friend opens.
func (p *Pont) accepterDemande(cmd Cmd) {
	user, ok := strings.CutPrefix(cmd.Conv, prefixeDemande)
	p.mu.Lock()
	d := p.demandes[user]
	var dd demande
	if d != nil {
		dd = *d
	}
	p.mu.Unlock()
	if !ok || d == nil {
		emitErr("accept", errors.New("demande d'ami Snapchat inconnue / unknown Snapchat friend request"))
		return
	}
	if _, err := p.appel("accept", "accept_friend", map[string]any{"user": user}); err != nil {
		emitErr("accept", err)
		return
	}
	p.mu.Lock()
	delete(p.demandes, user)
	p.amis[user] = ami{ID: user, Name: dd.Name, Username: dd.Username}
	p.mu.Unlock()
	emit("deleted", map[string]any{"conv": cmd.Conv})
	p.ouvrirDM("accept", user)
}

// ouvrirDM: the 1:1 conversation with a friend, opened in the client.
func (p *Pont) ouvrirDM(where, user string) {
	p.mu.Lock()
	id := p.dmDe[user]
	f := p.amis[user]
	p.mu.Unlock()
	if id == "" {
		res, err := p.appel(where, "dm", map[string]any{"user": user})
		if err != nil {
			emitErr(where, err)
			return
		}
		var r struct {
			Conv string `json:"conv"`
		}
		if json.Unmarshal(res, &r) != nil || r.Conv == "" {
			emitErr(where, errors.New("Snapchat : conversation introuvable / conversation not found"))
			return
		}
		id = r.Conv
	}
	name := firstOf(f.Name, f.Username)
	p.mu.Lock()
	p.dmDe[user] = id
	c := p.convs[id]
	if c == nil {
		c = &conv{ID: id, Name: name, Time: time.Now().UnixMilli()}
		if name != "" {
			c.Members = []string{name}
		}
		p.convs[id] = c
		p.sale = true
	}
	item := c.out()
	p.mu.Unlock()
	p.sauverCache()
	emit("conversation", map[string]any{"item": item, "open": true})
}

// amisTrouves: the friends matching q (display name or username), without
// a known conversation (those come from the conversation search).
func (p *Pont) amisTrouves(q string) []Conversation {
	var l []Conversation
	if q == "" {
		return l
	}
	for _, f := range p.amis {
		if p.dmDe[f.ID] != "" && p.convs[p.dmDe[f.ID]] != nil {
			continue
		}
		if !strings.Contains(strings.ToLower(f.Name), q) && !strings.Contains(strings.ToLower(f.Username), q) {
			continue
		}
		name := firstOf(f.Name, f.Username)
		prev := ""
		if f.Username != "" {
			prev = "@" + f.Username
		}
		l = append(l, Conversation{ID: f.ID, Name: name, Preview: prev, Color: "#FFFC00", Members: []string{name}})
	}
	sort.Slice(l, func(i, j int) bool { return l[i].Name < l[j].Name })
	return l
}
