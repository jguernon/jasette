package main

// The channel directory (pont-irc/SALONS.md): searching Telegram's public
// channels and groups (contacts.search), joining one by its result id, its
// @username, a t.me link or a private invite link, and leaving it.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

// erreurSalon: an « error » for a directory command (SALONS.md §4). A wait
// asked by Telegram (FLOOD_WAIT) also goes out in seconds (« wait »).
func erreurSalon(where string, cmd Cmd, ident, code, texte string, attente int) {
	f := map[string]any{"where": where, "code": code, "text": texte}
	if cmd.Req != "" {
		f["req"] = cmd.Req
	}
	if ident != "" {
		f["id"] = ident
	}
	if cmd.Conv != "" {
		f["conv"] = cmd.Conv
	}
	if attente > 0 {
		f["wait"] = attente
	}
	emit("error", f)
}

// codeErreurSalon: Telegram's refusal as a SALONS.md code, a French text and
// the wait asked (seconds, FLOOD_WAIT only).
func codeErreurSalon(err error, cible string) (string, string, int) {
	if d, ok := tgerr.AsFloodWait(err); ok {
		s := int(math.Ceil(d.Seconds()))
		return "limite", fmt.Sprintf("Telegram demande d'attendre %d s.", s), s
	}
	switch {
	case tgerr.Is(err, "INVITE_REQUEST_SENT"):
		return "demande_envoyee", "Demande envoyée : un administrateur de " + cible + " doit l'accepter.", 0
	case tgerr.Is(err, "INVITE_HASH_EXPIRED", "INVITE_HASH_INVALID", "INVITE_HASH_EMPTY"):
		return "lien_invalide", "Ce lien d'invitation est expiré ou invalide.", 0
	case tgerr.Is(err, "USERNAME_NOT_OCCUPIED", "USERNAME_INVALID", "CHANNEL_INVALID", "CHAT_ID_INVALID", "PEER_ID_INVALID"):
		return "introuvable", "Introuvable sur Telegram : " + cible + ".", 0
	case tgerr.Is(err, "USER_BANNED_IN_CHANNEL", "USER_KICKED"):
		return "banni", "Vous êtes banni de " + cible + ".", 0
	case tgerr.Is(err, "CHANNEL_PRIVATE", "CHAT_FORBIDDEN"):
		return "sur_invitation", cible + " est privé : il faut un lien d'invitation.", 0
	case tgerr.Is(err, "CHANNELS_TOO_MUCH"):
		return "limite", "Vous êtes dans trop de canaux et groupes Telegram : quittez-en avant d'en rejoindre un autre.", 0
	case tgerr.Is(err, "USERS_TOO_MUCH"):
		return "complet", cible + " est complet.", 0
	case errors.Is(err, context.DeadlineExceeded):
		return "refuse", "Telegram ne répond pas (délai dépassé).", 0
	}
	return "refuse", "Telegram : " + err.Error(), 0
}

// ---- Places one can search ----

// serveursSalons: a single place, Telegram itself.
func (p *Pont) serveursSalons(cmd Cmd) {
	emit("serveurs_salons", map[string]any{"req": cmd.Req, "items": []map[string]any{
		{"id": "telegram", "name": "Telegram", "default": true, "connected": p.estPret()},
	}})
}

// ---- Search ----

// One contacts.search per second at most (the « Découvrir » sheet searches
// as the user types).
var rythmeAnnuaire struct {
	sync.Mutex
	next time.Time
}

func attendreAnnuaire(ctx context.Context) error {
	rythmeAnnuaire.Lock()
	at := rythmeAnnuaire.next
	if now := time.Now(); at.Before(now) {
		at = now
	}
	rythmeAnnuaire.next = at.Add(time.Second)
	rythmeAnnuaire.Unlock()
	select {
	case <-time.After(time.Until(at)):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// nomPublic: a channel's public @username (the first active one when it has
// several), or "".
func nomPublic(ch *tg.Channel) string {
	if ch.Username != "" {
		return ch.Username
	}
	for _, u := range ch.Usernames {
		if u.Active && u.Username != "" {
			return u.Username
		}
	}
	return ""
}

// itemSalon: one search result (SALONS.md §3). The id is the future
// conversation id (« c<n> »).
func itemSalon(ch *tg.Channel) map[string]any {
	kind := "supergroup"
	if ch.Broadcast {
		kind = "channel"
	}
	it := map[string]any{
		"id":      keyOf('c', ch.ID),
		"name":    firstOf(ch.Title, "@"+nomPublic(ch)),
		"members": -1,
		"joined":  !ch.Left,
		"kind":    kind,
	}
	if u := nomPublic(ch); u != "" {
		it["alias"] = "@" + u
	}
	if ch.ParticipantsCount > 0 {
		it["members"] = ch.ParticipantsCount
	}
	if ch.JoinRequest {
		it["invite_only"] = true
	}
	return it
}

// itemsRecherche: the public channels and groups of a contacts.search
// answer, mine first (MyResults), without duplicates. Basic groups have no
// username: they never come up.
func itemsRecherche(res *tg.ContactsFound, limite int) []map[string]any {
	chans := map[int64]*tg.Channel{}
	for _, c := range res.Chats {
		if ch, ok := c.(*tg.Channel); ok && !ch.Monoforum {
			chans[ch.ID] = ch
		}
	}
	items := []map[string]any{}
	vus := map[int64]bool{}
	for _, l := range [][]tg.PeerClass{res.MyResults, res.Results} {
		for _, pc := range l {
			pch, ok := pc.(*tg.PeerChannel)
			if !ok || vus[pch.ChannelID] {
				continue
			}
			ch := chans[pch.ChannelID]
			if ch == nil || (ch.Left && nomPublic(ch) == "") {
				continue
			}
			vus[pch.ChannelID] = true
			items = append(items, itemSalon(ch))
			if len(items) >= limite {
				return items
			}
		}
	}
	return items
}

// chercherSalons: Telegram's global search. Telegram has no « most
// populated » list: an empty (or one-letter) query answers an empty list.
// No paging (contacts.search has no offset): « next » is always empty.
func (p *Pont) chercherSalons(cmd Cmd) {
	texte := strings.TrimSpace(cmd.Text)
	reponse := func(items []map[string]any) {
		emit("salons", map[string]any{
			"req": cmd.Req, "query": texte, "server": "telegram", "items": items,
			"next": "", "total": -1, "partial": false,
		})
	}
	q := strings.TrimPrefix(texte, "@")
	if len([]rune(q)) < 2 || strings.TrimSpace(cmd.Cursor) != "" {
		reponse([]map[string]any{})
		return
	}
	api := p.tgAPI()
	if api == nil {
		erreurSalon("chercher_salons", cmd, "", "non_connecte", "Telegram n'est pas connecté.", 0)
		return
	}
	limite := int(cmd.Limit)
	if limite <= 0 {
		limite = 50
	}
	limite = min(limite, 100)
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	if err := attendreAnnuaire(ctx); err != nil {
		erreurSalon("chercher_salons", cmd, "", "refuse", "délai dépassé", 0)
		return
	}
	res, err := api.ContactsSearch(ctx, &tg.ContactsSearchRequest{Q: q, Limit: limite})
	if err != nil {
		if tgerr.Is(err, "QUERY_TOO_SHORT", "SEARCH_QUERY_EMPTY") {
			reponse([]map[string]any{})
			return
		}
		code, t, attente := codeErreurSalon(err, q)
		erreurSalon("chercher_salons", cmd, "", code, t, attente)
		return
	}
	p.noteEntities(res.Users, res.Chats)
	reponse(itemsRecherche(res, limite))
}

// ---- Join ----

// Kinds of what the user typed in « Rejoindre par nom ou lien ».
const (
	cibleInconnue = iota
	cibleCle      // a result id (« c123 »)
	cibleNom      // a public @username
	cibleInvite   // a private invite link's hash
)

var reNomTG = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{3,31}$`)

// cibleSalon: what the user typed → its kind and value. « @golang »,
// « golang », « t.me/golang », « https://t.me/golang/123 »,
// « tg://resolve?domain=golang » → a username; « t.me/+HASH »,
// « t.me/joinchat/HASH », « tg://join?invite=HASH » → an invite hash.
func cibleSalon(brut string) (int, string) {
	s := strings.TrimSpace(brut)
	if s == "" {
		return cibleInconnue, ""
	}
	if k, _, ok := splitKey(s); ok && k == 'c' {
		return cibleCle, s
	}
	if strings.HasPrefix(strings.ToLower(s), "tg://") {
		u, err := url.Parse(s)
		if err != nil {
			return cibleInconnue, ""
		}
		switch strings.ToLower(u.Host) {
		case "resolve":
			if d := u.Query().Get("domain"); reNomTG.MatchString(d) {
				return cibleNom, d
			}
		case "join":
			if h := u.Query().Get("invite"); h != "" {
				return cibleInvite, h
			}
		}
		return cibleInconnue, ""
	}
	bas := strings.ToLower(s)
	for _, pre := range []string{"https://", "http://"} {
		if strings.HasPrefix(bas, pre) {
			s, bas = s[len(pre):], bas[len(pre):]
		}
	}
	if strings.HasPrefix(bas, "www.") {
		s, bas = s[4:], bas[4:]
	}
	lien := false
	for _, hote := range []string{"t.me/", "telegram.me/", "telegram.dog/"} {
		if strings.HasPrefix(bas, hote) {
			s, lien = s[len(hote):], true
			break
		}
	}
	if lien {
		if i := strings.IndexAny(s, "?#"); i >= 0 {
			s = s[:i]
		}
		segs := strings.Split(strings.Trim(s, "/"), "/")
		switch {
		case len(segs) == 0 || segs[0] == "":
			return cibleInconnue, ""
		case strings.HasPrefix(segs[0], "+") && len(segs[0]) > 1:
			return cibleInvite, segs[0][1:]
		case strings.EqualFold(segs[0], "joinchat") && len(segs) > 1 && segs[1] != "":
			return cibleInvite, segs[1]
		case segs[0] == "s" && len(segs) > 1:
			s = segs[1]
		default:
			s = segs[0]
		}
	}
	s = strings.TrimPrefix(s, "@")
	if reNomTG.MatchString(s) {
		return cibleNom, s
	}
	return cibleInconnue, ""
}

// updatesChats: the chats an Updates answer carries.
func updatesChats(u tg.UpdatesClass) ([]tg.UserClass, []tg.ChatClass) {
	switch v := u.(type) {
	case *tg.Updates:
		return v.Users, v.Chats
	case *tg.UpdatesCombined:
		return v.Users, v.Chats
	}
	return nil, nil
}

// chatCle: the conversation key of a chat (basic group or channel).
func chatCle(c tg.ChatClass) string {
	switch v := c.(type) {
	case *tg.Chat:
		return keyOf('g', v.ID)
	case *tg.Channel:
		return keyOf('c', v.ID)
	}
	return ""
}

// resultatRejoindre: the chat a join answer reveals.
func (p *Pont) resultatRejoindre(r tg.MessagesChatInviteJoinResultClass) (string, error) {
	ok, vrai := r.(*tg.MessagesChatInviteJoinResultOk)
	if !vrai {
		return "", errors.New("Telegram demande une vérification : rejoignez-le depuis l'application Telegram")
	}
	gens, chats := updatesChats(ok.Updates)
	p.noteEntities(gens, chats)
	for _, c := range chats {
		if k := chatCle(c); k != "" {
			return k, nil
		}
	}
	return "", nil
}

// ouvrirSalon: the joined (or already joined) conversation goes into the
// list and opens (SALONS.md §4), then « salon_rejoint ».
func (p *Pont) ouvrirSalon(cmd Cmd, conv, demande string) {
	p.mu.Lock()
	if pe := p.peers[conv]; pe != nil && pe.Kind != 'u' {
		pe.Left = false
		p.savePeer(conv, pe)
	}
	c := p.getOrMakeConv(conv)
	if c.LastActivity == 0 {
		c.LastActivity = time.Now().UnixMilli()
	}
	c.Hidden = false
	p.saveConv(conv, c)
	item := p.convOut(conv, c)
	p.listDirty = true
	p.mu.Unlock()
	emit("conversation", map[string]any{"item": item, "open": true})
	emit("salon_rejoint", map[string]any{"req": cmd.Req, "conv": conv, "id": demande})
	go p.avatars([]string{conv})
}

// estMembre: a known group or channel I'm in.
func (p *Pont) estMembre(k string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	pe := p.peers[k]
	return pe != nil && pe.Kind != 'u' && !pe.Left
}

func (p *Pont) rejoindreSalon(cmd Cmd) {
	demande := firstOf(strings.TrimSpace(cmd.ID), strings.TrimSpace(cmd.Name))
	genre, valeur := cibleSalon(demande)
	if genre == cibleInconnue {
		erreurSalon("rejoindre_salon", cmd, demande, "introuvable", "Indiquez un @nom, un lien t.me/… ou un lien d'invitation.", 0)
		return
	}
	api := p.tgAPI()
	if api == nil {
		erreurSalon("rejoindre_salon", cmd, demande, "non_connecte", "Telegram n'est pas connecté.", 0)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	echec := func(err error, cible string) {
		code, t, attente := codeErreurSalon(err, cible)
		erreurSalon("rejoindre_salon", cmd, demande, code, t, attente)
	}
	conv := ""
	switch genre {
	case cibleInvite:
		r, err := api.MessagesImportChatInvite(ctx, valeur)
		if tgerr.Is(err, "USER_ALREADY_PARTICIPANT") {
			// Already in: the invite says which chat it is.
			inv, err2 := api.MessagesCheckChatInvite(ctx, valeur)
			if err2 != nil {
				echec(err2, "ce groupe")
				return
			}
			if deja, ok := inv.(*tg.ChatInviteAlready); ok {
				p.noteEntities(nil, []tg.ChatClass{deja.Chat})
				conv = chatCle(deja.Chat)
			}
		} else if err != nil {
			echec(err, "ce groupe")
			return
		} else if conv, err = p.resultatRejoindre(r); err != nil {
			erreurSalon("rejoindre_salon", cmd, demande, "refuse", err.Error(), 0)
			return
		}
		if conv == "" {
			erreurSalon("rejoindre_salon", cmd, demande, "refuse", "Rejoint, mais introuvable : il paraîtra à la prochaine liste.", 0)
			go p.refreshDialogs(true)
			return
		}
		p.ouvrirSalon(cmd, conv, demande)
		return
	case cibleNom:
		res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: valeur})
		if err != nil {
			echec(err, "@"+valeur)
			return
		}
		p.noteEntities(res.Users, res.Chats)
		conv = peerKey(res.Peer)
		if strings.HasPrefix(conv, "u") {
			// A person or a bot: nothing to join, the chat opens.
			p.ouvrirSalon(cmd, conv, demande)
			return
		}
	case cibleCle:
		conv = valeur
		if !p.peerKnown(conv) {
			erreurSalon("rejoindre_salon", cmd, demande, "introuvable", "Canal inconnu : cherchez-le d'abord.", 0)
			return
		}
	}
	if !strings.HasPrefix(conv, "c") {
		erreurSalon("rejoindre_salon", cmd, demande, "introuvable", "Introuvable sur Telegram : "+demande+".", 0)
		return
	}
	if p.estMembre(conv) {
		p.ouvrirSalon(cmd, conv, demande)
		return
	}
	ch, err := p.inputChannel(conv)
	if err != nil {
		erreurSalon("rejoindre_salon", cmd, demande, "introuvable", err.Error(), 0)
		return
	}
	p.mu.Lock()
	nom := firstOf(p.peerName(conv), demande)
	p.mu.Unlock()
	r, err := api.ChannelsJoinChannel(ctx, &tg.ChannelsJoinChannelRequest{Channel: ch})
	if err != nil && !tgerr.Is(err, "USER_ALREADY_PARTICIPANT") {
		echec(err, nom)
		return
	}
	if err == nil {
		if _, err := p.resultatRejoindre(r); err != nil {
			erreurSalon("rejoindre_salon", cmd, demande, "refuse", err.Error(), 0)
			return
		}
	}
	p.ouvrirSalon(cmd, conv, demande)
}

// ---- Leave ----

// quitterSalon: channels.leaveChannel (channel, supergroup) or
// messages.deleteChatUser of myself (basic group). The conversation leaves
// the list (« deleted »).
func (p *Pont) quitterSalon(cmd Cmd) {
	conv := firstOf(strings.TrimSpace(cmd.Conv), strings.TrimSpace(cmd.ID))
	kind, id, ok := splitKey(conv)
	if !ok || kind == 'u' || !p.peerKnown(conv) {
		erreurSalon("quitter_salon", cmd, conv, "introuvable", "Groupe ou canal inconnu.", 0)
		return
	}
	api := p.tgAPI()
	if api == nil {
		erreurSalon("quitter_salon", cmd, conv, "non_connecte", "Telegram n'est pas connecté.", 0)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	var res tg.UpdatesClass
	var err error
	if kind == 'g' {
		res, err = api.MessagesDeleteChatUser(ctx, &tg.MessagesDeleteChatUserRequest{ChatID: id, UserID: &tg.InputUserSelf{}})
	} else {
		var ch *tg.InputChannel
		if ch, err = p.inputChannel(conv); err == nil {
			res, err = api.ChannelsLeaveChannel(ctx, ch)
		}
	}
	// Already out: same as success.
	if err != nil && !tgerr.Is(err, "USER_NOT_PARTICIPANT", "CHANNEL_PRIVATE") {
		p.mu.Lock()
		nom := firstOf(p.peerName(conv), conv)
		p.mu.Unlock()
		code, t, attente := codeErreurSalon(err, nom)
		erreurSalon("quitter_salon", cmd, conv, code, t, attente)
		return
	}
	if res != nil {
		p.noteEntities(updatesChats(res))
	}
	p.mu.Lock()
	if pe := p.peers[conv]; pe != nil {
		pe.Left, pe.CanPost = true, false
		p.savePeer(conv, pe)
	}
	if c := p.convs[conv]; c != nil {
		c.Hidden, c.InDialogs = true, false
		p.saveConv(conv, c)
	}
	p.listDirty = true
	p.mu.Unlock()
	emit("deleted", map[string]any{"conv": conv})
	emit("salon_quitte", map[string]any{"req": cmd.Req, "conv": conv})
}
