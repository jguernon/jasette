package main

// Matrix rooms: their state (kept current by /sync and saved in
// salons.json, since /sync only returns what changes), their classification
// (direct chat, group, room in a space or public room) and the conversation
// the UI sees of them.
//
// Classification (pont-irc/SALONS.md §1):
//   - a space (m.room.create type « m.space ») is not a conversation: it is
//     the parent of the rooms it contains;
//   - a room listed in m.direct (or a direct invitation) → one-to-one;
//   - a room in a known space, a public room (join_rule « public »), a room
//     joined from the directory, or one with more than 50 members → large,
//     kind « room », parent = the top-level space (section = the closest
//     sub-space), otherwise « hs:<server> »;
//   - any other room → a group in the inbox (one-to-one when it has no name
//     and two members).

import (
	"encoding/json"
	"sort"
	"strings"

	"maunium.net/go/mautrix/event"
)

const (
	sorteDirect = "direct"
	sorteGroupe = "group"
	sorteSalon  = "room"
	sorteEspace = "space"
)

// More than this many joined members: a large room, even private.
const seuilGrand = 50

// At most this many conversations in the list, and large rooms.
const (
	maxConvs  = 200
	maxSalons = 400
)

type membre struct {
	Name       string `json:"name,omitempty"`
	Membership string `json:"membership,omitempty"` // join, invite, leave, ban
	Avatar     string `json:"avatar,omitempty"`     // mxc://
}

type salon struct {
	ID         string             `json:"id"`
	Name       string             `json:"name,omitempty"`
	Alias      string             `json:"alias,omitempty"`
	Topic      string             `json:"topic,omitempty"`
	Avatar     string             `json:"avatar,omitempty"` // mxc://
	Space      bool               `json:"space,omitempty"`
	JoinRule   string             `json:"join_rule,omitempty"`
	Encrypted  bool               `json:"encrypted,omitempty"`
	Members    map[string]*membre `json:"members,omitempty"`
	Joined     int                `json:"joined,omitempty"` // summary m.joined_member_count
	Heroes     []string           `json:"heroes,omitempty"`
	Direct     bool               `json:"direct,omitempty"` // m.direct, or a direct invitation
	DirectAvec string             `json:"direct_avec,omitempty"`
	Invite     bool               `json:"invite,omitempty"`
	Inviter    string             `json:"inviter,omitempty"`
	Parents    []string           `json:"parents,omitempty"`  // m.space.parent
	Children   []string           `json:"children,omitempty"` // (space) m.space.child
	Annuaire   bool               `json:"annuaire,omitempty"` // joined from the directory
	ReadOnly   bool               `json:"read_only,omitempty"`

	LastID     string `json:"last_id,omitempty"`
	LastTS     int64  `json:"last_ts,omitempty"`
	Preview    string `json:"preview,omitempty"`
	LastFromMe bool   `json:"last_from_me,omitempty"`
	Unread     int    `json:"unread,omitempty"`   // unread_notifications.notification_count
	Mentions   int    `json:"mentions,omitempty"` // highlight_count
	PrevBatch  string `json:"prev_batch,omitempty"`
}

func (s *salon) normaliser() {
	if s.Members == nil {
		s.Members = map[string]*membre{}
	}
}

func nouveauSalon(id string) *salon {
	return &salon{ID: id, Members: map[string]*membre{}}
}

// contenu: an event's content as a map (decrypted events included).
func contenu(ev *event.Event) map[string]any {
	if ev.Content.Raw != nil {
		return ev.Content.Raw
	}
	var m map[string]any
	_ = json.Unmarshal(ev.Content.VeryRaw, &m)
	return m
}

func chaine(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

func ajouter(l []string, v string) []string {
	for _, x := range l {
		if x == v {
			return l
		}
	}
	return append(l, v)
}

func enlever(l []string, v string) []string {
	out := l[:0]
	for _, x := range l {
		if x != v {
			out = append(out, x)
		}
	}
	return out
}

// noteState: a state event (from the state section, the timeline or the
// invitation). Returns whether something visible changed.
func (s *salon) noteState(ev *event.Event, me string) bool {
	if ev == nil || ev.StateKey == nil {
		return false
	}
	s.normaliser()
	c := contenu(ev)
	cle := *ev.StateKey
	avant, _ := json.Marshal(s)
	switch ev.Type.Type {
	case "m.room.name":
		s.Name = strings.TrimSpace(chaine(c, "name"))
	case "m.room.canonical_alias":
		s.Alias = chaine(c, "alias")
	case "m.room.topic":
		s.Topic = chaine(c, "topic")
	case "m.room.avatar":
		s.Avatar = chaine(c, "url")
	case "m.room.create":
		s.Space = chaine(c, "type") == "m.space"
	case "m.room.join_rules":
		s.JoinRule = chaine(c, "join_rule")
	case "m.room.encryption":
		if chaine(c, "algorithm") != "" {
			s.Encrypted = true
		}
	case "m.room.member":
		m := s.Members[cle]
		if m == nil {
			m = &membre{}
			s.Members[cle] = m
		}
		m.Membership = chaine(c, "membership")
		m.Name = strings.TrimSpace(chaine(c, "displayname"))
		m.Avatar = chaine(c, "avatar_url")
		if cle == me {
			switch m.Membership {
			case "invite":
				s.Invite = true
				s.Inviter = string(ev.Sender)
				if d, _ := c["is_direct"].(bool); d {
					s.Direct = true
					s.DirectAvec = string(ev.Sender)
				}
			case "join":
				s.Invite = false
			}
		}
		if m.Membership == "leave" || m.Membership == "ban" {
			// Kept small: those who left only matter for old messages.
			m.Avatar = ""
		}
	case "m.space.parent":
		if via, _ := c["via"].([]any); len(via) > 0 {
			s.Parents = ajouter(s.Parents, cle)
		} else {
			s.Parents = enlever(s.Parents, cle)
		}
	case "m.space.child":
		if via, _ := c["via"].([]any); len(via) > 0 {
			s.Children = ajouter(s.Children, cle)
		} else {
			s.Children = enlever(s.Children, cle)
		}
	case "m.room.power_levels":
		s.ReadOnly = lectureSeule(c, me)
	default:
		return false
	}
	apres, _ := json.Marshal(s)
	return string(avant) != string(apres)
}

// lectureSeule: my power level is below what an m.room.message needs.
func lectureSeule(c map[string]any, me string) bool {
	nombre := func(v any, def int) int {
		switch x := v.(type) {
		case float64:
			return int(x)
		case string: // old rooms
			n := 0
			for _, r := range x {
				if r < '0' || r > '9' {
					return def
				}
				n = n*10 + int(r-'0')
			}
			return n
		}
		return def
	}
	moi := nombre(c["users_default"], 0)
	if u, ok := c["users"].(map[string]any); ok {
		if v, ok := u[me]; ok {
			moi = nombre(v, moi)
		}
	}
	requis := nombre(c["events_default"], 0)
	if e, ok := c["events"].(map[string]any); ok {
		if v, ok := e["m.room.message"]; ok {
			requis = nombre(v, requis)
		}
	}
	return moi < requis
}

// joints: the number of joined members (summary, otherwise those seen).
func (s *salon) joints() int {
	if s.Joined > 0 {
		return s.Joined
	}
	n := 0
	for _, m := range s.Members {
		if m.Membership == "join" {
			n++
		}
	}
	return n
}

// nomDe: a member's display name, otherwise the localpart of their id.
func (s *salon) nomDe(uid string) string {
	if m := s.Members[uid]; m != nil && m.Name != "" {
		return m.Name
	}
	return localpart(uid)
}

// localpart: « @jo:matrix.org » → « jo ».
func localpart(uid string) string {
	uid = strings.TrimPrefix(uid, "@")
	if i := strings.IndexByte(uid, ':'); i >= 0 {
		return uid[:i]
	}
	return uid
}

// serveurDe: the server part of a Matrix id (« @jo:matrix.org », « !x:a.b »,
// « #alias:a.b »); empty when there is none (room v12 ids).
func serveurDe(mxid string) string {
	if i := strings.IndexByte(mxid, ':'); i >= 0 {
		return mxid[i+1:]
	}
	return ""
}

// autres: the members other than me (joined or invited), sorted.
func (s *salon) autres(me string) []string {
	var l []string
	for uid, m := range s.Members {
		if uid != me && (m.Membership == "join" || m.Membership == "invite") {
			l = append(l, uid)
		}
	}
	if len(l) == 0 {
		for _, h := range s.Heroes {
			if h != me {
				l = append(l, h)
			}
		}
	}
	sort.Strings(l)
	return l
}

// contexte: what classification needs beyond the room itself.
type contexte struct {
	me      string
	monServ string
	salons  map[string]*salon
}

// sorte: direct, group, room (large) or space.
func (s *salon) sorte(cx contexte) string {
	if s.Space {
		return sorteEspace
	}
	if s.Direct {
		return sorteDirect
	}
	if cx.espaceDe(s.ID) != "" || s.JoinRule == "public" || s.Annuaire || s.joints() > seuilGrand {
		return sorteSalon
	}
	if s.Name == "" && s.Alias == "" && len(s.autres(cx.me)) <= 1 {
		return sorteDirect
	}
	return sorteGroupe
}

// parentsConnus: the known spaces that contain this room (its m.space.parent
// and the spaces whose m.space.child names it).
func (cx contexte) parentsConnus(rid string) []string {
	var l []string
	if s := cx.salons[rid]; s != nil {
		for _, p := range s.Parents {
			if e := cx.salons[p]; e != nil && e.Space && !e.Invite {
				l = ajouter(l, p)
			}
		}
	}
	for id, e := range cx.salons {
		if !e.Space || e.Invite {
			continue
		}
		for _, c := range e.Children {
			if c == rid {
				l = ajouter(l, id)
			}
		}
	}
	sort.Strings(l)
	return l
}

// espaceDe: the closest known space containing the room (empty: none).
func (cx contexte) espaceDe(rid string) string {
	if l := cx.parentsConnus(rid); len(l) > 0 {
		return l[0]
	}
	return ""
}

// racine: the top-level space above a room, and the closest space (the
// section when it is not the top). Cycles are cut.
func (cx contexte) racine(rid string) (haut, proche string) {
	proche = cx.espaceDe(rid)
	haut = proche
	vus := map[string]bool{rid: true}
	for haut != "" && !vus[haut] {
		vus[haut] = true
		p := cx.espaceDe(haut)
		if p == "" || vus[p] {
			break
		}
		haut = p
	}
	return haut, proche
}

// nomSalon: the room's display name (Matrix rules: name, alias, members).
func (s *salon) nomSalon(me string) string {
	if s.Name != "" {
		return s.Name
	}
	if s.Alias != "" {
		return s.Alias
	}
	if s.Direct && s.DirectAvec != "" {
		return s.nomDe(s.DirectAvec)
	}
	autres := s.autres(me)
	switch len(autres) {
	case 0:
		if s.Invite && s.Inviter != "" {
			return s.nomDe(s.Inviter)
		}
		return "Salon vide"
	case 1:
		return s.nomDe(autres[0])
	case 2:
		return s.nomDe(autres[0]) + " et " + s.nomDe(autres[1])
	}
	return s.nomDe(autres[0]) + " et " + itoa(len(autres)-1) + " autres"
}

// convOut: the conversation the UI sees.
func (s *salon) convOut(cx contexte) Conversation {
	c := Conversation{
		ID:       s.ID,
		Name:     s.nomSalon(cx.me),
		Preview:  s.Preview,
		FromMe:   s.LastFromMe,
		Time:     s.LastTS,
		Unread:   s.Unread > 0,
		Members:  []string{},
		ReadOnly: s.ReadOnly,
		E2EE:     s.Encrypted,
		Request:  s.Invite,
	}
	if s.Invite && c.Preview == "" {
		c.Preview = "Invitation"
		if s.Inviter != "" {
			c.Preview = "Invitation de " + s.nomDe(s.Inviter)
		}
	}
	switch s.sorte(cx) {
	case sorteGroupe:
		c.Group = true
		for i, uid := range s.autres(cx.me) {
			if i >= 20 {
				break
			}
			c.Members = append(c.Members, s.nomDe(uid))
		}
	case sorteSalon:
		c.Group, c.Large, c.Kind = true, true, "room"
		c.Mentions = s.Mentions
		haut, proche := cx.racine(s.ID)
		if haut != "" {
			c.Parent = haut
			if e := cx.salons[haut]; e != nil {
				c.ParentName = e.nomSalon(cx.me)
			}
			if proche != "" && proche != haut {
				if e := cx.salons[proche]; e != nil {
					c.Section = e.nomSalon(cx.me)
				}
			}
		} else {
			serv := firstOf(serveurDe(s.ID), serveurDe(s.Alias), cx.monServ)
			c.Parent, c.ParentName = "hs:"+serv, serv
		}
		if !c.Unread {
			c.Mentions = 0
		}
	}
	return c
}

// trierConvs: the list: conversations (most recent first), then large rooms.
// Spaces never; invitations are included (request).
func trierConvs(cx contexte) []Conversation {
	var list, grands []Conversation
	for _, s := range cx.salons {
		if s.Space {
			continue
		}
		c := s.convOut(cx)
		if c.Large {
			grands = append(grands, c)
		} else {
			list = append(list, c)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Time > list[j].Time })
	if len(list) > maxConvs {
		list = list[:maxConvs]
	}
	sort.Slice(grands, func(i, j int) bool { return grands[i].Time > grands[j].Time })
	if len(grands) > maxSalons {
		grands = grands[:maxSalons]
	}
	if list == nil {
		list = []Conversation{}
	}
	return append(list, grands...)
}
