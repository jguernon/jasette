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
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// prefixeDemande: the conversation id of a friend request.
const prefixeDemande = "ami:"

// texteDemande: the request's preview (clients show it as their « 👋 » line).
const texteDemande = "👋 Voudrait discuter avec vous"

// suiviDemandes: <data>/snapchat/demandes.json (0600). Requests the user
// accepted (never shown again, even if Snap's start-up state still lists
// them as incoming), and when each pending one was first seen (a stable
// time across restarts). « Ignorer » is Jasette's archive mark on
// `p:ami:<id>` (server marks), not stored here.
type suiviDemandes struct {
	Traitees map[string]demandeTraitee `json:"traitees"`
	Vues     map[string]int64          `json:"vues"`
}

type demandeTraitee struct {
	Etat  string `json:"etat"` // "acceptee"
	Quand int64  `json:"quand"`
}

func (p *Pont) chargerSuivi() {
	var s suiviDemandes
	_ = readJSON(p.path("demandes.json"), &s)
	if s.Traitees == nil {
		s.Traitees = map[string]demandeTraitee{}
	}
	if s.Vues == nil {
		s.Vues = map[string]int64{}
	}
	p.mu.Lock()
	p.suivi = s
	p.mu.Unlock()
}

// sauverSuivi: under p.mu.
func (p *Pont) sauverSuivi() {
	if err := writeJSON(p.path("demandes.json"), p.suivi); err != nil {
		logf("demandes.json : %v", err)
	}
}

// cachee: a request not to show: accepted from Jasette, or already a friend. Under p.mu.
func (p *Pont) cachee(id string) bool {
	if _, ami := p.amis[id]; ami {
		return true
	}
	return p.suivi.Traitees[id].Etat == "acceptee"
}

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
		Sent     []string  `json:"sent"`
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
	for _, id := range r.Sent {
		p.demandesEnvoyees[id] = true
	}
	sale := false
	// Accepted from Jasette but still not a friend after a full sync: Snap
	// may not have taken the accept. Kept hidden; said once in the log.
	if refresh {
		for id, t := range p.suivi.Traitees {
			if _, ami := p.amis[id]; t.Etat == "acceptee" && !ami && !p.douteLogge[id] {
				p.douteLogge[id] = true
				logf("demande d'ami acceptée dans Jasette mais absente des amis Snap (%s) : l'acceptation n'a peut-être pas pris côté Snap ; gardée masquée", id)
			}
		}
	}
	nouv := map[string]*demande{}
	var venues, parties []string
	for _, d := range r.Requests {
		if d.ID == "" || p.cachee(d.ID) {
			continue
		}
		dd := d
		if dd.Time == 0 {
			if t, ok := p.suivi.Vues[d.ID]; ok {
				dd.Time = t
			}
		}
		if _, ok := p.suivi.Vues[d.ID]; !ok {
			p.suivi.Vues[d.ID] = firstOf64(dd.Time, maintenant)
			sale = true
		}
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
	// Gone: only on a full SyncFriends (a start-up snapshot may be partial),
	// or hidden now (accepted, became a friend).
	for id := range p.demandes {
		if nouv[id] == nil && (refresh || p.cachee(id)) {
			parties = append(parties, id)
		}
		if nouv[id] == nil && !refresh && !p.cachee(id) {
			nouv[id] = p.demandes[id]
		}
	}
	if refresh {
		for id := range p.suivi.Vues {
			if nouv[id] == nil {
				delete(p.suivi.Vues, id)
				sale = true
			}
		}
	}
	p.demandes = nouv
	if sale {
		p.sauverSuivi()
	}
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
	amie := p.cachee(d.ID)
	if !deja && !amie {
		if d.Time == 0 {
			d.Time = firstOf64(p.suivi.Vues[d.ID], time.Now().UnixMilli())
		}
		if _, ok := p.suivi.Vues[d.ID]; !ok {
			p.suivi.Vues[d.ID] = d.Time
			p.sauverSuivi()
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
	p.suivi.Traitees[user] = demandeTraitee{Etat: "acceptee", Quand: time.Now().UnixMilli()}
	delete(p.suivi.Vues, user)
	p.sauverSuivi()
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

func firstOf64(v ...int64) int64 {
	for _, x := range v {
		if x != 0 {
			return x
		}
	}
	return 0
}

// ---- Snap's user search (« Trouver de nouveaux amis ») ----
//
// `search_users` {text}: Snap's own user search, only on the user's tap
// (refused with `auto`), 3 to 40 characters, at most one every 3 seconds →
// `users` {query, items: [{id, name, username, friend, requested}]}.
// `add_friend` {number: a user id from that search}: a friend request, on
// the user's tap, at most one every 5 seconds and 20 a day →
// `friend_added` {user, name, username, ok}. Only users that came back from
// a search of this session can be added: never an id from nowhere.

const (
	rechercheEspace = 3 * time.Second
	ajoutEspace     = 5 * time.Second
	ajoutsParJour   = 20
)

func (p *Pont) chercherUtilisateurs(cmd Cmd) {
	query := strings.TrimSpace(cmd.Text)
	echec := func(err error) {
		emitErr("search_users", err)
		emit("users", map[string]any{"query": query, "items": []any{}, "ok": false})
	}
	if cmd.Auto {
		echec(errors.New("Snapchat : recherche automatique refusée / automatic search refused"))
		return
	}
	if n := utf8.RuneCountInString(query); n < 3 || n > 40 {
		echec(errors.New("3 à 40 caractères / 3 to 40 characters"))
		return
	}
	p.mu.Lock()
	trop := time.Since(p.derRecherche) < rechercheEspace
	if !trop {
		p.derRecherche = time.Now()
	}
	p.mu.Unlock()
	if trop {
		echec(errors.New("une recherche à la fois, attendez quelques secondes / one search at a time, wait a few seconds"))
		return
	}
	res, err := p.appel("search_users", "search_users", map[string]any{"text": query})
	if err != nil {
		echec(err)
		return
	}
	var r struct {
		Users []ami `json:"users"`
	}
	_ = json.Unmarshal(res, &r)
	items := []map[string]any{}
	p.mu.Lock()
	for _, u := range r.Users {
		if u.ID == "" {
			continue
		}
		p.trouves[u.ID] = u
		// A friend: in Snap's friend list, or someone we already talk with.
		_, estAmi := p.amis[u.ID]
		estAmi = estAmi || p.dmDe[u.ID] != ""
		items = append(items, map[string]any{
			"id": u.ID, "name": firstOf(u.Name, u.Username), "username": u.Username,
			"friend": estAmi, "requested": p.demandesEnvoyees[u.ID],
		})
	}
	p.mu.Unlock()
	emit("users", map[string]any{"query": query, "items": items, "ok": true})
}

func (p *Pont) ajouterAmi(cmd Cmd) {
	user := strings.TrimSpace(cmd.Number)
	p.mu.Lock()
	u, connu := p.trouves[user]
	_, estAmi := p.amis[user]
	estAmi = estAmi || p.dmDe[user] != ""
	maintenant := time.Now()
	var garde []time.Time
	for _, t := range p.ajouts {
		if maintenant.Sub(t) < 24*time.Hour {
			garde = append(garde, t)
		}
	}
	p.ajouts = garde
	var refus error
	switch {
	case cmd.Auto:
		refus = errors.New("Snapchat : ajout automatique refusé / automatic add refused")
	case !connu:
		refus = errors.New("personne inconnue : cherchez-la d'abord / unknown person: search for them first")
	case estAmi:
		refus = errors.New("déjà dans vos amis / already a friend")
	case p.demandesEnvoyees[user]:
		refus = errors.New("demande déjà envoyée / request already sent")
	case len(p.ajouts) >= ajoutsParJour:
		refus = fmt.Errorf("%d demandes d'ami par jour au plus / at most %d friend requests a day", ajoutsParJour, ajoutsParJour)
	case len(p.ajouts) > 0 && maintenant.Sub(p.ajouts[len(p.ajouts)-1]) < ajoutEspace:
		refus = errors.New("une demande à la fois, attendez quelques secondes / one request at a time, wait a few seconds")
	}
	if refus == nil {
		p.ajouts = append(p.ajouts, maintenant)
	}
	p.mu.Unlock()
	fini := func(ok bool) {
		emit("friend_added", map[string]any{"user": user, "name": firstOf(u.Name, u.Username), "username": u.Username, "ok": ok})
	}
	if refus != nil {
		emitErr("add_friend", refus)
		fini(false)
		return
	}
	if _, err := p.appel("add_friend", "add_friend", map[string]any{"user": user}); err != nil {
		emitErr("add_friend", err)
		fini(false)
		return
	}
	p.mu.Lock()
	p.demandesEnvoyees[user] = true
	p.mu.Unlock()
	fini(true)
}
