package main

// UI commands: history, send, reactions, read, "typing…".
// Each one is a user action; the bridge performs none of them
// on its own.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// referer: each request carries the URL of the open conversation, like
// the web client (/channels/@me/<channel> or /channels/<guild>/<channel>).
func referer(conv string) discordgo.RequestOption {
	guild, channel := splitConv(conv)
	return discordgo.WithChannelReferer(guild, channel)
}

func (p *Pont) knownConv(conv string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.chans[conv] != nil
}

// ---- History ----

// messages: a history page (never marked as read: only "read"
// does that). Offline: whatever we have in memory.
func (p *Pont) messages(cmd Cmd) {
	conv := cmd.Conv
	count := int(cmd.Count)
	if count <= 0 {
		count = 30
	}
	count = min(count, maxPage)
	older := cmd.Before != ""
	if !p.knownConv(conv) {
		emit("messages", map[string]any{"conv": conv, "items": []Message{}, "older": older, "more": false})
		return
	}
	sess, err := p.api()
	var page []*discordgo.Message
	if err == nil {
		ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
		if err = p.rest.wait(ctx); err == nil {
			page, err = sess.ChannelMessages(rawChannel(conv), count, cmd.Before, "", "", referer(conv), discordgo.WithContext(ctx))
		}
		annule()
		if err != nil {
			log.Warn().Str("fil", conv).Str("err", errorText(err)).Msg("historique")
		}
	}
	if err != nil {
		items, more := p.cachedPage(conv, cmd.Before, count)
		emit("messages", map[string]any{"conv": conv, "items": items, "older": older, "more": more})
		return
	}
	items := make([]Message, 0, len(page))
	connues := map[string]string{} // author photos already on disk
	p.mu.Lock()
	cs := p.chans[conv]
	for i := len(page) - 1; i >= 0; i-- { // Discord returns newest to oldest
		dm := page[i]
		if dm == nil {
			continue
		}
		dm.ChannelID = rawChannel(conv)
		if guild, _ := splitConv(conv); guild != "" {
			dm.GuildID = guild
		}
		if dm.Author != nil && dm.Author.Username != "" {
			p.users[dm.Author.ID] = dm.Author
		}
		m := convertMessage(dm, p)
		m.Conv = conv
		m.MentionsMe, m.ReplyToMe = p.mentionsMe(dm), p.replyToMe(dm, conv)
		if path := p.noteAuteur(&m, dm, cs); path != "" {
			connues[m.SenderID] = path
		}
		if old := p.recalled(conv, m.ID); old != nil {
			m.TmpID = old.TmpID
			if len(old.Reactions) == len(m.Reactions) {
				m.Reactions = old.Reactions // those that know who
			}
		}
		p.remember(m)
		items = append(items, m)
	}
	changed := false
	if c := p.chans[conv]; c != nil && !older && len(items) > 0 {
		changed = p.noteLast(c, items[len(items)-1])
	}
	p.mu.Unlock()
	emit("messages", map[string]any{"conv": conv, "items": items, "older": older, "more": len(page) >= count})
	emitAuteurs(connues)
	if changed {
		p.emitConv(conv, false)
	}
}

// cachedPage: a page taken from memory (offline).
func (p *Pont) cachedPage(conv, before string, count int) ([]Message, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.msgs[conv]
	end := len(l)
	if before != "" {
		for end > 0 && compareIDs(l[end-1].ID, before) >= 0 {
			end--
		}
	}
	start := max(0, end-count)
	return append([]Message{}, l[start:end]...), start > 0
}

// ---- Sending ----

// explainSend: Discord's common refusals, in plain words.
func explainSend(err error) error {
	var re *discordgo.RESTError
	if errors.As(err, &re) {
		if re.Message != nil {
			switch re.Message.Code {
			case 50001, 50013:
				return errors.New("Discord refuse : vous n'avez pas le droit d'écrire dans ce salon")
			case 50007:
				return errors.New("Discord refuse : cette personne n'accepte pas vos messages privés")
			case 40002, 40003:
				return errors.New("Discord demande de vérifier le compte : ouvrez l'app Discord")
			case 50035:
				return fmt.Errorf("Discord a refusé le message : %s", re.Message.Message)
			case 40005:
				return errors.New("fichier trop gros pour Discord")
			case 20016, 20028:
				return errors.New("Discord limite les envois pour l'instant : réessayez plus tard")
			}
		}
		if strings.Contains(string(re.ResponseBody), "captcha_key") {
			return errors.New("Discord demande un captcha : envoyez ce message depuis l'app Discord")
		}
		if re.Response != nil && re.Response.StatusCode == http.StatusTooManyRequests {
			return errors.New("Discord limite les envois pour l'instant : réessayez plus tard")
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("Discord ne répond pas (délai dépassé)")
	}
	return fmt.Errorf("Discord : %s", errorText(err))
}

func (p *Pont) send(cmd Cmd) {
	text := strings.TrimSpace(cmd.Text)
	if text == "" {
		return
	}
	p.sendCommon(cmd, text, "", "")
}

func (p *Pont) sendMedia(cmd Cmd) {
	p.sendCommon(cmd, strings.TrimSpace(cmd.Text), cmd.Path, cmd.Mime)
}

func (p *Pont) sendCommon(cmd Cmd, text, path, mime string) {
	tmp := firstOf(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	fail := func(err error) {
		log.Warn().Str("err", err.Error()).Str("fil", cmd.Conv).Msg("envoi")
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	if !p.knownConv(cmd.Conv) {
		fail(errors.New("conversation Discord inconnue"))
		return
	}
	sess, err := p.api()
	if err != nil {
		fail(err)
		return
	}
	if len([]rune(text)) > 2000 {
		fail(errors.New("Discord limite un message à 2000 caractères"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 5*time.Minute)
	defer annule()
	req := &discordgo.MessageSend{Content: text, Nonce: generateNonce()}
	if cmd.ReplyTo != "" {
		guild, channel := splitConv(cmd.Conv)
		req.Reference = &discordgo.MessageReference{MessageID: cmd.ReplyTo, ChannelID: channel, GuildID: guild}
	}
	var local []Attachment
	if path != "" {
		att, l, err := p.upload(ctx, sess, cmd.Conv, path, mime)
		if err != nil {
			fail(err)
			return
		}
		req.Attachments = []*discordgo.MessageAttachment{att}
		local = l
	}
	p.mu.Lock()
	p.pending[req.Nonce] = tmp
	p.mu.Unlock()
	if err := p.rest.wait(ctx); err != nil {
		fail(err)
		return
	}
	dm, err := sess.ChannelMessageSendComplex(rawChannel(cmd.Conv), req, referer(cmd.Conv), discordgo.WithContext(ctx))
	if err != nil {
		p.mu.Lock()
		delete(p.pending, req.Nonce)
		p.mu.Unlock()
		fail(explainSend(err))
		return
	}
	emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true})
	dm.ChannelID = rawChannel(cmd.Conv)
	p.mu.Lock()
	m := convertMessage(dm, p)
	m.Conv = cmd.Conv
	m.TmpID = tmp
	if len(local) > 0 && len(m.Attachments) == len(local) {
		// The local copy: the UI has it without downloading.
		for i := range m.Attachments {
			m.Attachments[i].MediaID = local[i].MediaID
		}
	}
	delete(p.pending, req.Nonce)
	p.remember(m)
	changed := false
	if c := p.chans[cmd.Conv]; c != nil {
		changed = p.noteLast(c, m)
	}
	p.mu.Unlock()
	emit("message", map[string]any{"item": m})
	if changed {
		p.emitConv(cmd.Conv, false)
	}
}

// ---- Reactions ----

// react: one reaction at a time, like Jasette's other services:
// the new one replaces mine; empty, mine is removed.
func (p *Pont) react(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "react", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	if !p.knownConv(cmd.Conv) || cmd.ID == "" {
		fail(errors.New("message inconnu"))
		return
	}
	sess, err := p.api()
	if err != nil {
		fail(err)
		return
	}
	emoji := strings.TrimSpace(cmd.Emoji)
	var mine []string
	p.mu.Lock()
	if m := p.recalled(cmd.Conv, cmd.ID); m != nil {
		for _, r := range m.Reactions {
			if r.FromMe && r.Emoji != emoji && !strings.HasPrefix(r.Emoji, ":") {
				mine = append(mine, r.Emoji)
			}
		}
	}
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	for _, e := range mine {
		if err := p.rest.wait(ctx); err != nil {
			fail(err)
			return
		}
		if err := sess.MessageReactionRemoveUser("", rawChannel(cmd.Conv), cmd.ID, e, "@me", discordgo.WithContext(ctx)); err != nil {
			log.Warn().Str("err", errorText(err)).Msg("retrait de réaction")
		}
	}
	if emoji == "" {
		return
	}
	if err := p.rest.wait(ctx); err != nil {
		fail(err)
		return
	}
	if err := sess.MessageReactionAddUser("", rawChannel(cmd.Conv), cmd.ID, emoji, discordgo.WithContext(ctx)); err != nil {
		fail(explainSend(err))
	}
	// The gateway sends back MESSAGE_REACTION_ADD: the UI updates from that.
}

// ---- Read ----

// markRead: marks the thread as read on Discord (and so on other
// devices). The only command that does, on a user action.
func (p *Pont) markRead(cmd Cmd) {
	p.mu.Lock()
	c := p.chans[cmd.Conv]
	if c == nil || c.lastID == "" || compareIDs(c.lastID, c.readID) <= 0 {
		p.mu.Unlock()
		return
	}
	last := c.lastID
	c.readID = last
	c.mentions = 0
	p.mu.Unlock()
	p.emitConv(cmd.Conv, false)
	sess, err := p.api()
	if err != nil {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 20*time.Second)
	defer annule()
	if p.rest.wait(ctx) != nil {
		return
	}
	if _, err := sess.ChannelMessageAckNoToken(rawChannel(cmd.Conv), last, referer(cmd.Conv), discordgo.WithContext(ctx)); err != nil {
		log.Warn().Str("err", errorText(err)).Str("fil", cmd.Conv).Msg("lu")
	}
}

// ---- "typing…" ----

// sendTyping: Discord keeps the indicator for ten seconds; we don't send it
// again more than once every eight seconds.
func (p *Pont) sendTyping(cmd Cmd) {
	if !cmd.On || !p.knownConv(cmd.Conv) {
		return
	}
	p.mu.Lock()
	if time.Since(p.typed[cmd.Conv]) < 8*time.Second {
		p.mu.Unlock()
		return
	}
	p.typed[cmd.Conv] = time.Now()
	p.mu.Unlock()
	sess, err := p.api()
	if err != nil {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 15*time.Second)
	defer annule()
	if p.rest.wait(ctx) != nil {
		return
	}
	_ = sess.ChannelTyping(rawChannel(cmd.Conv), referer(cmd.Conv), discordgo.WithContext(ctx))
}

// ---- New conversation ----

// newChat: a private message with one person (their Discord id, returned by
// "search"). If it already exists, it simply opens.
func (p *Pont) newChat(cmd Cmd) {
	q := strings.TrimPrefix(strings.TrimSpace(firstOf(cmd.Number, cmd.Text, cmd.ID)), "d:")
	if q == "" {
		return
	}
	p.mu.Lock()
	if p.chans[q] != nil {
		p.mu.Unlock()
		p.emitConv(q, true)
		return
	}
	for id, c := range p.chans {
		if c.ch.Type == discordgo.ChannelTypeDM {
			for _, u := range p.recipients(c) {
				if u.ID == q {
					p.mu.Unlock()
					p.emitConv(id, true)
					return
				}
			}
		}
	}
	_, connu := p.users[q]
	p.mu.Unlock()
	if !connu || strings.Trim(q, "0123456789") != "" {
		p.search(q)
		return
	}
	sess, err := p.api()
	if err != nil {
		emitErr("new", err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	if err := p.rest.wait(ctx); err != nil {
		emitErr("new", err)
		return
	}
	ch, err := sess.UserChannelCreate(q, discordgo.WithContext(ctx))
	if err != nil {
		emitErr("new", explainSend(err))
		return
	}
	p.mu.Lock()
	p.addChannel(ch)
	p.mu.Unlock()
	p.emitConv(ch.ID, true)
	go p.fetchAvatars([]string{ch.ID})
}

// A Discord private group: ten people at most, me included.
const maxGroupe = 9

// createGroup: a private group with these people (PROTOCOLE.md §5.6 bis),
// like the web client: POST /users/@me/channels with "recipients", then
// the name, if there is one.
func (p *Pont) createGroup(cmd Cmd) {
	var ids []string
	vus := map[string]bool{}
	for _, m := range cmd.Members {
		m = strings.TrimPrefix(strings.TrimSpace(m), "d:")
		if m == "" || vus[m] {
			continue
		}
		if strings.Trim(m, "0123456789") != "" {
			emitErr("create_group", fmt.Errorf("personne introuvable : %s", m))
			return
		}
		vus[m] = true
		ids = append(ids, m)
	}
	if len(ids) < 2 {
		emitErr("create_group", errors.New("il faut au moins deux personnes"))
		return
	}
	if len(ids) > maxGroupe {
		emitErr("create_group", fmt.Errorf("un groupe Discord compte %d personnes au plus, toi compris", maxGroupe+1))
		return
	}
	sess, err := p.api()
	if err != nil {
		emitErr("create_group", err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	if err := p.rest.wait(ctx); err != nil {
		emitErr("create_group", err)
		return
	}
	body, err := sess.RequestWithBucketID(http.MethodPost, discordgo.EndpointUserChannels("@me"),
		map[string]any{"recipients": ids}, discordgo.EndpointUserChannels(""), discordgo.WithContext(ctx))
	if err != nil {
		emitErr("create_group", explainSend(err))
		return
	}
	var ch discordgo.Channel
	if err := json.Unmarshal(body, &ch); err != nil || ch.ID == "" {
		emitErr("create_group", errors.New("réponse de Discord illisible"))
		return
	}
	if nom := strings.TrimSpace(cmd.Name); nom != "" {
		if len([]rune(nom)) > 100 {
			nom = string([]rune(nom)[:100])
		}
		if p.rest.wait(ctx) == nil {
			if edit, err := sess.ChannelEdit(ch.ID, &discordgo.ChannelEdit{Name: nom}, referer(ch.ID), discordgo.WithContext(ctx)); err == nil && edit != nil {
				ch.Name = edit.Name
			} else if err != nil {
				log.Warn().Err(err).Msg("nom du groupe")
			}
		}
	}
	var errPhoto error
	if cmd.Photo != "" {
		var icone string
		if icone, errPhoto = p.iconeGroupe(ctx, sess, ch.ID, cmd.Photo); errPhoto == nil {
			ch.Icon = icone
		}
	}
	p.mu.Lock()
	p.addChannel(&ch)
	p.mu.Unlock()
	p.emitConv(ch.ID, true)
	if errPhoto != nil {
		emitErr("create_group", texteEchecPhoto(errPhoto))
	}
	if ch.Icon != "" {
		go p.fetchAvatars([]string{ch.ID})
	}
}

// A group DM's icon: Discord shows it at 512 px at most.
const (
	cotePhotoDiscord      = 512
	maxOctetsPhotoDiscord = 1 << 20
)

// uriPhoto: a JPEG as a data URI (Discord's « icon » field).
func uriPhoto(jpeg []byte) string {
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg)
}

// iconeGroupe: a group DM's photo, chosen at creation or changed later,
// like the web client (PATCH /channels/<id> with « icon »). Returns the
// new icon's hash.
func (p *Pont) iconeGroupe(ctx context.Context, sess *discordgo.Session, id, chemin string) (string, error) {
	data, err := photoGroupe(chemin, cotePhotoDiscord, maxOctetsPhotoDiscord)
	if err != nil {
		return "", err
	}
	if err := p.rest.wait(ctx); err != nil {
		return "", err
	}
	body, err := sess.RequestWithBucketID(http.MethodPatch, discordgo.EndpointChannel(id),
		map[string]any{"icon": uriPhoto(data)}, discordgo.EndpointChannel(id), referer(id), discordgo.WithContext(ctx))
	if err != nil {
		return "", explainSend(err)
	}
	var edit discordgo.Channel
	if err := json.Unmarshal(body, &edit); err != nil || edit.Icon == "" {
		return "", errors.New("réponse de Discord illisible")
	}
	return edit.Icon, nil
}

// setGroupPhoto: changes an existing group DM's icon (PROTOCOLE.md
// §5.6 ter). Only a group DM: a one-to-one has no icon of its own, and a
// server's channels are not ours to change from here.
func (p *Pont) setGroupPhoto(cmd Cmd) {
	id := cmd.Conv
	p.mu.Lock()
	c := p.chans[id]
	groupe := c != nil && c.ch.Type == discordgo.ChannelTypeGroupDM
	p.mu.Unlock()
	if !groupe {
		emitErr("set_group_photo", errors.New("seule la photo d'un groupe privé peut être changée"))
		return
	}
	sess, err := p.api()
	if err != nil {
		emitErr("set_group_photo", texteEchecChangerPhoto(err))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	icone, err := p.iconeGroupe(ctx, sess, id, cmd.Photo)
	if err != nil {
		emitErr("set_group_photo", texteEchecChangerPhoto(err))
		return
	}
	p.mu.Lock()
	if c := p.chans[id]; c != nil {
		c.ch.Icon = icone
	}
	p.mu.Unlock()
	p.fetchAvatars([]string{id})
}
