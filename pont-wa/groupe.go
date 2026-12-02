package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

// WhatsApp refuses a group name longer than 25 characters (whatsmeow).
const maxNomGroupeWA = 25

// createGroup: a WhatsApp group (whatsmeow's CreateGroup). WhatsApp
// requires a name: without a chosen one, the members' names. The bridge replies with the
// conversation (open), or a create_group error.
func (p *Pont) createGroup(cmd Cmd) {
	membres, err := membresGroupe(cmd.Members)
	if err != nil {
		emitErr("create_group", err)
		return
	}
	cli, err := p.readyClient()
	if err != nil {
		emitErr("create_group", err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	defer annule()
	jids := make([]types.JID, 0, len(membres))
	noms := make([]string, 0, len(membres))
	for _, m := range membres {
		jid, err := p.jidMembre(ctx, cli, m)
		if err != nil {
			emitErr("create_group", err)
			return
		}
		jids = append(jids, jid)
		p.mu.Lock()
		noms = append(noms, prenom(p.names[jid.String()]))
		p.mu.Unlock()
	}
	nom := nomGroupe(cmd.Name, noms, maxNomGroupeWA)
	if nom == "" {
		nom = "Groupe"
	}
	g, err := cli.CreateGroup(ctx, whatsmeow.ReqCreateGroup{Name: nom, Participants: jids})
	if err != nil {
		emitErr("create_group", fmt.Errorf("nouveau groupe : %w", err))
		return
	}
	p.upsertGroup(cli, g)
	p.mu.Lock()
	id, c := p.getOrMakeConv(g.JID)
	if c.LastActivity == 0 {
		c.LastActivity = time.Now().UnixMilli()
	}
	c.Hidden = false
	p.saveConv(id, c)
	item := p.convOut(id, c)
	p.mu.Unlock()
	emit("conversation", map[string]any{"item": item, "open": true})
	if cmd.Photo == "" {
		go p.avatars([]string{id})
		return
	}
	if err := p.appliquerPhotoGroupe(ctx, cli, g.JID, id, cmd.Photo); err != nil {
		emitErr("create_group", texteEchecPhoto(err))
		go p.avatars([]string{id})
	}
}

// WhatsApp wants a square 640×640 JPEG for a group's photo.
const (
	cotePhotoWA      = 640
	maxOctetsPhotoWA = 500 << 10
)

// appliquerPhotoGroupe: a group's photo, chosen at creation or changed
// later (SetGroupPhoto), kept right away as the thread's image (announced
// by « avatar »).
func (p *Pont) appliquerPhotoGroupe(ctx context.Context, cli *whatsmeow.Client, jid types.JID, id, chemin string) error {
	data, err := photoGroupe(chemin, cotePhotoWA, maxOctetsPhotoWA)
	if err != nil {
		return err
	}
	picID, err := cli.SetGroupPhoto(ctx, jid, data)
	if err != nil {
		return err
	}
	removeAvatar(id)
	path := filepath.Join(mediaDir(), "avatars", avatarName(id)+".jpg")
	if err := writeWhole(path, data); err != nil {
		// Set on WhatsApp all the same: it will be downloaded.
		go p.avatars([]string{id})
		return nil
	}
	p.mu.Lock()
	p.picIDs[id] = picID
	delete(p.noPic, id)
	p.mu.Unlock()
	emit("avatar", map[string]any{"conv": id, "path": path})
	return nil
}

// setGroupPhoto: changes an existing group's photo (PROTOCOLE.md
// §5.6 ter). Only a group (not a person, a community or a channel);
// WhatsApp itself refuses when only admins may change it.
func (p *Pont) setGroupPhoto(cmd Cmd) {
	jid, err := types.ParseJID(cmd.Conv)
	if err != nil || jid.Server != types.GroupServer {
		emitErr("set_group_photo", errors.New("seule la photo d'un groupe peut être changée"))
		return
	}
	if p.conv(cmd.Conv) == nil {
		emitErr("set_group_photo", fmt.Errorf("conversation inconnue : %s", cmd.Conv))
		return
	}
	cli, err := p.readyClient()
	if err != nil {
		emitErr("set_group_photo", texteEchecChangerPhoto(err))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	defer annule()
	if err := p.appliquerPhotoGroupe(ctx, cli, jid, cmd.Conv, cmd.Photo); err != nil {
		emitErr("set_group_photo", texteEchecChangerPhoto(err))
	}
}

// jidMembre: a person's JID, given as is (a « search » result)
// or by their number (checked with WhatsApp). Never a group.
func (p *Pont) jidMembre(ctx context.Context, cli *whatsmeow.Client, m string) (types.JID, error) {
	if strings.Contains(m, "@") {
		jid, err := types.ParseJID(m)
		if err != nil || (jid.Server != types.DefaultUserServer && jid.Server != types.HiddenUserServer) {
			return types.JID{}, fmt.Errorf("pas une personne WhatsApp : %s", m)
		}
		return jid.ToNonAD(), nil
	}
	digits := onlyDigits(m)
	if len(digits) < 7 {
		return types.JID{}, fmt.Errorf("numéro WhatsApp invalide : %s", m)
	}
	resp, err := cli.IsOnWhatsApp(ctx, []string{"+" + digits})
	if err != nil {
		return types.JID{}, fmt.Errorf("vérification du numéro : %w", err)
	}
	for _, r := range resp {
		if r.IsIn {
			return r.JID.ToNonAD(), nil
		}
	}
	return types.JID{}, fmt.Errorf("le +%s n'est pas sur WhatsApp", digits)
}

// prenom: the first word of a name (for the short default group name).
func prenom(nom string) string {
	if f := strings.Fields(nom); len(f) > 0 {
		return f[0]
	}
	return ""
}
