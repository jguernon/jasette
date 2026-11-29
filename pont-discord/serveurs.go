package main

// Discord servers (guilds): their text and announcement channels, for
// the Groups tab (PROTOCOLE.md, §5.13).
//
// Caution: nothing here talks to the network. Servers, their channels, my
// roles and the unread and mention counters come from READY (and
// the events that follow); no extra REST request, no
// "lazy guild" subscription (op 14). A channel only has history if
// the user opens it ("messages" command, one page of 50 at most).
// Messages the gateway pushes on its own for these channels are
// accepted; Discord doesn't push them all for very large servers
// (that would need op 14, which we don't send): those update
// when the channel is opened.
//
// Ids: a server channel is "g<guild>:<channel>" (the UI
// adds "d:"); a private message keeps its channel's bare id.

import (
	"sort"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// At most this many server channels in the list (on top of direct
// messages), and this many per server.
const (
	maxSalons           = 2000
	maxSalonsParServeur = 150
)

type guildState struct {
	id      string
	name    string
	icon    string
	ownerID string
	roles   []*discordgo.Role
	myRoles []string
	member  bool // my roles are known (merged_members or event)
	cats    map[string]*discordgo.Channel
	chans   map[string]*discordgo.Channel // all text and announcement channels, visible or not
}

// guildConvID: the conversation id of a server channel.
func guildConvID(guild, channel string) string { return "g" + guild + ":" + channel }

// splitConv: the guild (empty for a direct message) and the bare channel.
func splitConv(conv string) (guild, channel string) {
	if strings.HasPrefix(conv, "g") {
		if g, c, ok := strings.Cut(conv[1:], ":"); ok {
			return g, c
		}
	}
	return "", conv
}

// rawChannel: the bare channel, for requests to Discord.
func rawChannel(conv string) string {
	_, c := splitConv(conv)
	return c
}

// convFor: the conversation of a bare channel (gateway events that lack
// the guild id). Call with p.mu held.
func (p *Pont) convFor(channel string) string {
	if conv, ok := p.guildChan[channel]; ok {
		return conv
	}
	return channel
}

// guildProps: with client_state_v2, the name and owner are in
// « properties ».
func guildProps(g *discordgo.Guild) (name, owner string) {
	name, owner = g.Name, g.OwnerID
	if g.Properties != nil {
		name = firstOf(g.Properties.Name, name)
		owner = firstOf(g.Properties.OwnerID, owner)
	}
	return
}

// channelPerms: my permissions in this channel (Discord's rules:
// @everyone, my roles, then the channel's overwrites).
func channelPerms(g *guildState, ch *discordgo.Channel, me string) int64 {
	if me != "" && me == g.ownerID {
		return discordgo.PermissionAll
	}
	var perms int64
	for _, r := range g.roles {
		if r != nil && r.ID == g.id {
			perms |= r.Permissions
		}
	}
	mine := map[string]bool{}
	for _, id := range g.myRoles {
		mine[id] = true
	}
	for _, r := range g.roles {
		if r != nil && mine[r.ID] {
			perms |= r.Permissions
		}
	}
	if perms&discordgo.PermissionAdministrator != 0 {
		return discordgo.PermissionAll
	}
	for _, o := range ch.PermissionOverwrites {
		if o != nil && o.ID == g.id {
			perms &^= o.Deny
			perms |= o.Allow
		}
	}
	var deny, allow int64
	for _, o := range ch.PermissionOverwrites {
		if o != nil && o.Type == discordgo.PermissionOverwriteTypeRole && mine[o.ID] {
			deny |= o.Deny
			allow |= o.Allow
		}
	}
	perms = perms&^deny | allow
	for _, o := range ch.PermissionOverwrites {
		if o != nil && o.Type == discordgo.PermissionOverwriteTypeMember && o.ID == me {
			perms &^= o.Deny
			perms |= o.Allow
		}
	}
	return perms
}

func textLike(t discordgo.ChannelType) bool {
	return t == discordgo.ChannelTypeGuildText || t == discordgo.ChannelTypeGuildNews
}

// addGuild: a server from READY or GUILD_CREATE. « member »: my
// roles, if known. Call with p.mu held.
func (p *Pont) addGuild(g *discordgo.Guild, member *discordgo.Member) {
	if g == nil || g.ID == "" || g.Unavailable {
		return
	}
	gs := p.guilds[g.ID]
	if gs == nil {
		gs = &guildState{id: g.ID}
		p.guilds[g.ID] = gs
	}
	name, owner := guildProps(g)
	if name != "" {
		gs.name = name
	}
	if owner != "" {
		gs.ownerID = owner
	}
	icon := g.Icon
	if g.Properties != nil && g.Properties.Icon != "" {
		icon = g.Properties.Icon
	}
	if icon != "" || name != "" {
		gs.icon = icon
	}
	if g.Roles != nil {
		gs.roles = g.Roles
	}
	if member != nil {
		gs.myRoles, gs.member = member.Roles, true
	}
	if g.Channels != nil {
		gs.cats = map[string]*discordgo.Channel{}
		gs.chans = map[string]*discordgo.Channel{}
		for _, ch := range g.Channels {
			p.noteGuildChannel(gs, ch)
		}
	}
	p.refreshGuild(gs)
}

// noteGuildChannel: keeps a channel (category, text or announcements).
// Call with p.mu held.
func (p *Pont) noteGuildChannel(gs *guildState, ch *discordgo.Channel) {
	if ch == nil {
		return
	}
	ch.GuildID = gs.id
	switch {
	case ch.Type == discordgo.ChannelTypeGuildCategory:
		gs.cats[ch.ID] = ch
	case textLike(ch.Type):
		gs.chans[ch.ID] = ch
	}
}

// refreshGuild: brings p.chans in line with the channels I can see.
// Call with p.mu held.
func (p *Pont) refreshGuild(gs *guildState) {
	me := p.meID()
	visible := map[string]bool{}
	var ids []string
	for id, ch := range gs.chans {
		if channelPerms(gs, ch, me)&discordgo.PermissionViewChannel == 0 {
			continue
		}
		ids = append(ids, id)
	}
	// At most maxSalonsParServeur: the most recent ones.
	sort.Slice(ids, func(i, j int) bool {
		return compareIDs(gs.chans[ids[i]].LastMessageID, gs.chans[ids[j]].LastMessageID) > 0
	})
	if len(ids) > maxSalonsParServeur {
		ids = ids[:maxSalonsParServeur]
	}
	for _, id := range ids {
		ch := gs.chans[id]
		conv := guildConvID(gs.id, id)
		visible[conv] = true
		c := p.chans[conv]
		if c == nil {
			c = &chanState{guild: gs.id}
			// No known read state: read (otherwise every channel never
			// opened would look unread).
			c.readID = ch.LastMessageID
			p.chans[conv] = c
		}
		c.ch = ch
		c.canSend = channelPerms(gs, ch, me)&discordgo.PermissionSendMessages != 0
		if compareIDs(ch.LastMessageID, c.lastID) > 0 {
			c.lastID = ch.LastMessageID
			c.known = false
		}
		p.guildChan[id] = conv
	}
	prefix := "g" + gs.id + ":"
	for conv := range p.chans {
		if strings.HasPrefix(conv, prefix) && !visible[conv] {
			delete(p.chans, conv)
			delete(p.msgs, conv)
			delete(p.guildChan, rawChannel(conv))
		}
	}
}

// removeGuild: a server left (or gone unavailable). Returns the
// removed conversations. Call with p.mu held.
func (p *Pont) removeGuild(id string) []string {
	delete(p.guilds, id)
	var gone []string
	prefix := "g" + id + ":"
	for conv := range p.chans {
		if strings.HasPrefix(conv, prefix) {
			gone = append(gone, conv)
			delete(p.chans, conv)
			delete(p.msgs, conv)
			delete(p.guildChan, rawChannel(conv))
		}
	}
	return gone
}

// guildFields: the §5.13 fields of a server channel. Call with p.mu held.
func (p *Pont) guildFields(out *Conversation, c *chanState) {
	gs := p.guilds[c.guild]
	out.Group, out.Large, out.Kind = true, true, "server"
	out.Announce = c.ch.Type == discordgo.ChannelTypeGuildNews
	out.Parent = "g" + c.guild
	out.Order = c.ch.Position
	out.Mentions = c.mentions
	out.ReadOnly = !c.canSend
	if gs != nil {
		out.ParentName = gs.name
		if cat := gs.cats[c.ch.ParentID]; cat != nil {
			out.Section, out.SectionOrder = cat.Name, cat.Position
		}
	}
}

// mentionsMe: the message mentions me (@me, @everyone, @here or one of
// my roles). Call with p.mu held.
func (p *Pont) mentionsMe(dm *discordgo.Message) bool {
	me := p.meID()
	if dm.Author != nil && dm.Author.ID == me {
		return false
	}
	if dm.MentionEveryone {
		return true
	}
	for _, u := range dm.Mentions {
		if u != nil && u.ID == me {
			return true
		}
	}
	if gs := p.guilds[dm.GuildID]; gs != nil && len(dm.MentionRoles) > 0 {
		for _, r := range dm.MentionRoles {
			for _, mine := range gs.myRoles {
				if r == mine {
					return true
				}
			}
		}
	}
	return false
}

// replyToMe: the message replies to one of mine. Call with p.mu held.
func (p *Pont) replyToMe(dm *discordgo.Message, conv string) bool {
	me := p.meID()
	if dm.Author != nil && dm.Author.ID == me {
		return false
	}
	if ref := dm.ReferencedMessage; ref != nil && ref.Author != nil {
		return ref.Author.ID == me
	}
	if dm.MessageReference != nil && dm.MessageReference.MessageID != "" {
		if old := p.recalled(conv, dm.MessageReference.MessageID); old != nil {
			return old.FromMe
		}
	}
	return false
}

// Server events: joined, left, updated; channels created,
// updated, deleted; my roles changed.
func (p *Pont) onGuildCreate(g *discordgo.Guild) {
	p.mu.Lock()
	before := p.guildConvs(g.ID)
	p.addGuild(g, p.myMember(g))
	after := p.guildConvs(g.ID)
	p.mu.Unlock()
	p.announceGuildDiff(before, after)
	if p.isReady() {
		go p.fetchGuildIcons() // new icon, or server joined
	}
}

func (p *Pont) onGuildDelete(g *discordgo.Guild) {
	if g == nil {
		return
	}
	p.mu.Lock()
	gone := p.removeGuild(g.ID)
	p.mu.Unlock()
	for _, conv := range gone {
		emit("deleted", map[string]any{"conv": conv})
	}
}

func (p *Pont) onGuildChannel(ch *discordgo.Channel, deleted bool) {
	p.mu.Lock()
	gs := p.guilds[ch.GuildID]
	if gs == nil {
		p.mu.Unlock()
		return
	}
	before := p.guildConvs(gs.id)
	if deleted {
		delete(gs.cats, ch.ID)
		delete(gs.chans, ch.ID)
	} else {
		if gs.cats == nil {
			gs.cats, gs.chans = map[string]*discordgo.Channel{}, map[string]*discordgo.Channel{}
		}
		p.noteGuildChannel(gs, ch)
	}
	p.refreshGuild(gs)
	after := p.guildConvs(gs.id)
	p.mu.Unlock()
	only := guildConvID(gs.id, ch.ID)
	if ch.Type == discordgo.ChannelTypeGuildCategory {
		// A category's name or position: all its channels change.
		only = ""
	}
	p.announceGuildDiffOnly(before, after, only)
}

func (p *Pont) onMyRoles(m *discordgo.Member) {
	if m == nil || m.User == nil {
		return
	}
	p.mu.Lock()
	gs := p.guilds[m.GuildID]
	if gs == nil || m.User.ID != p.meID() {
		p.mu.Unlock()
		return
	}
	before := p.guildConvs(gs.id)
	gs.myRoles, gs.member = m.Roles, true
	p.refreshGuild(gs)
	after := p.guildConvs(gs.id)
	p.mu.Unlock()
	p.announceGuildDiff(before, after)
}

// myMember: my roles in a server, if they are in the event.
func (p *Pont) myMember(g *discordgo.Guild) *discordgo.Member {
	me := p.meID()
	for _, m := range g.Members {
		if m != nil && (m.UserID == me || (m.User != nil && m.User.ID == me)) {
			return m
		}
	}
	return nil
}

// guildConvs: a server's conversations (true = already known).
// Call with p.mu held.
func (p *Pont) guildConvs(guild string) map[string]bool {
	out := map[string]bool{}
	prefix := "g" + guild + ":"
	for conv := range p.chans {
		if strings.HasPrefix(conv, prefix) {
			out[conv] = true
		}
	}
	return out
}

func (p *Pont) announceGuildDiff(before, after map[string]bool) {
	p.announceGuildDiffOnly(before, after, "")
}

// announceGuildDiffOnly: the removed conversations, the new ones, and
// « only » (all of the server's if empty).
func (p *Pont) announceGuildDiffOnly(before, after map[string]bool, only string) {
	for conv := range before {
		if !after[conv] {
			emit("deleted", map[string]any{"conv": conv})
		}
	}
	if !p.isReady() {
		return
	}
	for conv := range after {
		if only == "" || conv == only || !before[conv] {
			p.emitConv(conv, false)
		}
	}
}

func (p *Pont) isReady() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ready
}
