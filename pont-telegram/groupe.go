package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

// Telegram truncates a group's title to 128 characters.
const maxNomGroupeTG = 128

// createGroup: a basic Telegram group (messages.createChat). Telegram
// requires a title: with no chosen name, the members' names. The bridge replies with the
// conversation (open), or a create_group error.
func (p *Pont) createGroup(cmd Cmd) {
	membres, err := membresGroupe(cmd.Members)
	if err != nil {
		emitErr("create_group", err)
		return
	}
	api := p.tgAPI()
	if api == nil {
		emitErr("create_group", errors.New("Telegram n'est pas connecté"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	defer annule()
	users := make([]tg.InputUserClass, 0, len(membres))
	noms := []string{}
	for _, m := range membres {
		k, err := p.cleMembre(ctx, api, m)
		if err != nil {
			emitErr("create_group", err)
			return
		}
		ip, err := p.inputPeer(k)
		if err != nil {
			emitErr("create_group", err)
			return
		}
		u, ok := ip.(*tg.InputPeerUser)
		if !ok {
			emitErr("create_group", fmt.Errorf("pas une personne : %s", m))
			return
		}
		users = append(users, &tg.InputUser{UserID: u.UserID, AccessHash: u.AccessHash})
		p.mu.Lock()
		if f := strings.Fields(p.peerName(k)); len(f) > 0 {
			noms = append(noms, f[0])
		}
		p.mu.Unlock()
	}
	titre := nomGroupe(cmd.Name, noms, maxNomGroupeTG)
	if titre == "" {
		titre = "Groupe"
	}
	res, err := api.MessagesCreateChat(ctx, &tg.MessagesCreateChatRequest{Users: users, Title: titre})
	if err != nil {
		emitErr("create_group", fmt.Errorf("nouveau groupe : %w", err))
		return
	}
	conv := ""
	var chats []tg.ChatClass
	var gens []tg.UserClass
	switch u := res.Updates.(type) {
	case *tg.Updates:
		chats, gens = u.Chats, u.Users
	case *tg.UpdatesCombined:
		chats, gens = u.Chats, u.Users
	}
	p.noteEntities(gens, chats)
	for _, c := range chats {
		if ch, ok := c.(*tg.Chat); ok {
			conv = keyOf('g', ch.ID)
			break
		}
	}
	if conv == "" {
		emitErr("create_group", errors.New("nouveau groupe créé, mais introuvable : il paraîtra à la prochaine liste"))
		return
	}
	p.mu.Lock()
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
	if cmd.Photo != "" {
		if err := p.appliquerPhotoGroupe(ctx, api, conv, cmd.Photo); err != nil {
			emitErr("create_group", texteEchecPhoto(err))
		}
	}
	go p.avatars([]string{conv})
}

// Telegram shows a chat's photo at 640×640 at most.
const (
	cotePhotoTG      = 640
	maxOctetsPhotoTG = 2 << 20
)

// appliquerPhotoGroupe: a group's photo, chosen at creation or changed
// later: messages.editChatPhoto for a basic group (« g… »),
// channels.editPhoto for a supergroup or a channel (« c… »). The updated
// chat carries the new photo's id: p.avatars then downloads it and
// announces it (« avatar »).
func (p *Pont) appliquerPhotoGroupe(ctx context.Context, api *tg.Client, conv, chemin string) error {
	kind, id, ok := splitKey(conv)
	if !ok || kind == 'u' {
		return errors.New("pas un groupe")
	}
	data, err := photoGroupe(chemin, cotePhotoTG, maxOctetsPhotoTG)
	if err != nil {
		return err
	}
	f, err := uploader.NewUploader(api).FromBytes(ctx, "photo.jpg", data)
	if err != nil {
		return fmt.Errorf("téléversement : %w", err)
	}
	var res tg.UpdatesClass
	if kind == 'g' {
		res, err = api.MessagesEditChatPhoto(ctx, &tg.MessagesEditChatPhotoRequest{
			ChatID: id,
			Photo:  &tg.InputChatUploadedPhoto{File: f},
		})
	} else {
		var ch *tg.InputChannel
		if ch, err = p.inputChannel(conv); err != nil {
			return err
		}
		res, err = api.ChannelsEditPhoto(ctx, &tg.ChannelsEditPhotoRequest{
			Channel: ch,
			Photo:   &tg.InputChatUploadedPhoto{File: f},
		})
	}
	if err != nil {
		return explainPhoto(err)
	}
	switch u := res.(type) {
	case *tg.Updates:
		p.noteEntities(u.Users, u.Chats)
	case *tg.UpdatesCombined:
		p.noteEntities(u.Users, u.Chats)
	}
	return nil
}

// explainPhoto: Telegram's refusals of a new group photo, in French.
func explainPhoto(err error) error {
	switch {
	case tgerr.Is(err, "CHAT_ADMIN_REQUIRED", "CHAT_WRITE_FORBIDDEN", "CHAT_FORBIDDEN"):
		return errors.New("seuls les administrateurs peuvent la changer")
	case tgerr.Is(err, "CHANNEL_PRIVATE"):
		return errors.New("vous n'êtes plus dans ce groupe")
	case tgerr.Is(err, "PHOTO_CROP_SIZE_SMALL", "PHOTO_EXT_INVALID", "PHOTO_INVALID", "IMAGE_PROCESS_FAILED"):
		return errors.New("Telegram a refusé l'image")
	case errors.Is(err, context.DeadlineExceeded):
		return errors.New("Telegram ne répond pas (délai dépassé)")
	}
	if d, ok := tgerr.AsFloodWait(err); ok {
		return fmt.Errorf("Telegram limite les changements : réessayez dans %s", d.Round(time.Second))
	}
	return err
}

// setGroupPhoto: changes an existing group's photo (PROTOCOLE.md
// §5.6 ter): a basic group, or a supergroup or channel I'm still in
// (Telegram refuses when I'm not allowed to change its info). Never a
// person.
func (p *Pont) setGroupPhoto(cmd Cmd) {
	kind, _, ok := splitKey(cmd.Conv)
	if !ok || kind == 'u' {
		emitErr("set_group_photo", errors.New("seule la photo d'un groupe peut être changée"))
		return
	}
	p.mu.Lock()
	pe := p.peers[cmd.Conv]
	p.mu.Unlock()
	if pe != nil && pe.Left {
		emitErr("set_group_photo", errors.New("vous n'êtes plus dans ce groupe"))
		return
	}
	api := p.tgAPI()
	if api == nil {
		emitErr("set_group_photo", texteEchecChangerPhoto(errors.New("Telegram n'est pas connecté")))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	defer annule()
	if err := p.appliquerPhotoGroupe(ctx, api, cmd.Conv, cmd.Photo); err != nil {
		emitErr("set_group_photo", texteEchecChangerPhoto(err))
		return
	}
	go p.avatars([]string{cmd.Conv})
}

// cleMembre: a person's key (u<n>), given as is (result of
// « search ») or by their number (contacts.resolvePhone). Never a group.
func (p *Pont) cleMembre(ctx context.Context, api *tg.Client, m string) (string, error) {
	if kind, _, ok := splitKey(m); ok {
		if kind != 'u' {
			return "", errors.New("un groupe ou un canal ne peut pas être membre d'un groupe")
		}
		if !p.peerKnown(m) {
			return "", fmt.Errorf("personne inconnue : %s", m)
		}
		return m, nil
	}
	digits := phoneChars.ReplaceAllString(m, "")
	if !isPhone(digits) {
		return "", fmt.Errorf("identifiant Telegram invalide : %s", m)
	}
	res, err := api.ContactsResolvePhone(ctx, strings.TrimPrefix(digits, "+"))
	if err != nil {
		return "", fmt.Errorf("%s n'est pas joignable sur Telegram", m)
	}
	p.noteEntities(res.Users, res.Chats)
	k := peerKey(res.Peer)
	if !strings.HasPrefix(k, "u") {
		return "", fmt.Errorf("%s n'est pas une personne sur Telegram", m)
	}
	return k, nil
}
