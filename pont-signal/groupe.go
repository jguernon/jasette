package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.mau.fi/mautrix-signal/pkg/libsignalgo"
	"go.mau.fi/mautrix-signal/pkg/signalmeow"
)

// Signal truncates a group's name to 32 characters.
const maxNomGroupeSignal = 32

// createGroup: a Signal group (signalmeow's CreateGroup, like
// mautrix-signal): me as admin, members known by their ACI, the
// others (PNI) invited. With no chosen name, the members' names. The bridge
// replies with the conversation (open), or a create_group error.
func (p *Pont) createGroup(cmd Cmd) {
	membres, err := membresGroupe(cmd.Members)
	if err != nil {
		emitErr("create_group", err)
		return
	}
	cli := p.client()
	if cli == nil {
		emitErr("create_group", errors.New("Signal n'est pas connecté"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 60*time.Second)
	defer annule()
	g := &signalmeow.Group{
		Members: []*signalmeow.GroupMember{{ACI: cli.Store.ACI, Role: signalmeow.GroupMember_ADMINISTRATOR}},
		AccessControl: &signalmeow.GroupAccessControl{
			Members:           signalmeow.AccessControl_MEMBER,
			AddFromInviteLink: signalmeow.AccessControl_UNSATISFIABLE,
			Attributes:        signalmeow.AccessControl_ADMINISTRATOR,
		},
	}
	noms := []string{}
	maintenant := uint64(time.Now().UnixMilli())
	for _, m := range membres {
		sid, err := p.sidMembre(ctx, cli, m)
		if err != nil {
			emitErr("create_group", err)
			return
		}
		p.mu.Lock()
		noms = append(noms, strings.TrimSpace(strings.SplitN(p.contactName(sid.String()), " ", 2)[0]))
		p.mu.Unlock()
		if sid.Type == libsignalgo.ServiceIDTypeACI {
			g.Members = append(g.Members, &signalmeow.GroupMember{ACI: sid.UUID, Role: signalmeow.GroupMember_DEFAULT})
		} else {
			g.PendingMembers = append(g.PendingMembers, &signalmeow.PendingMember{
				ServiceID: sid, Role: signalmeow.GroupMember_DEFAULT, AddedByUserID: cli.Store.ACI, Timestamp: maintenant,
			})
		}
	}
	g.Title = nomGroupe(cmd.Name, noms, maxNomGroupeSignal)
	if _, err := signalmeow.PrepareGroupCreation(g); err != nil {
		emitErr("create_group", fmt.Errorf("nouveau groupe : %w", err))
		return
	}
	// The photo goes with the creation (encrypted with the group key, like
	// mautrix-signal): uploaded first, the group is created without it if that fails.
	var photo []byte
	var errPhoto error
	if cmd.Photo != "" {
		photo, errPhoto = photoGroupe(cmd.Photo, cotePhotoSignal, maxOctetsPhotoSignal)
		if errPhoto == nil {
			g.AvatarPath, errPhoto = cli.UploadGroupAvatar(ctx, photo, g.GroupIdentifier, g.GroupMasterKey)
		}
		if errPhoto != nil {
			g.AvatarPath, photo = "", nil
		}
	}
	cree, err := cli.CreateGroup(ctx, g)
	if err != nil {
		emitErr("create_group", fmt.Errorf("nouveau groupe : %w", err))
		return
	}
	gid := string(cree.GroupIdentifier)
	if !p.refreshGroup(ctx, cli, gid, 0) {
		// Re-read later; until then, what we already know.
		p.mu.Lock()
		c := p.getOrMakeConv(gid)
		c.Group, c.Name = true, cree.Title
		p.saveConv(gid, c)
		p.mu.Unlock()
	}
	p.mu.Lock()
	c := p.getOrMakeConv(gid)
	if c.LastActivity == 0 {
		c.LastActivity = time.Now().UnixMilli()
		c.ReadWM = c.LastActivity
	}
	c.Hidden = false
	p.saveConv(gid, c)
	item := p.convOut(gid, c)
	p.listDirty = true
	p.mu.Unlock()
	emit("conversation", map[string]any{"item": item, "open": true})
	if errPhoto != nil {
		emitErr("create_group", texteEchecPhoto(errPhoto))
	}
	if photo != nil {
		// Our own image, kept right away as the thread's.
		if path, err := saveAvatarPath("fil:"+gid, photo); err == nil {
			emit("avatar", map[string]any{"conv": gid, "path": path})
			return
		}
	}
	go p.avatars([]string{gid})
}

// A group photo: a square JPEG, like the Signal apps make it.
const (
	cotePhotoSignal      = 640
	maxOctetsPhotoSignal = 1 << 20
)

// sidMembre: a person's Signal identifier, given as is (result
// of « search ») or by their number. Never a group.
func (p *Pont) sidMembre(ctx context.Context, cli *signalmeow.Client, m string) (libsignalgo.ServiceID, error) {
	if isGroupID(m) {
		return libsignalgo.ServiceID{}, errors.New("un groupe ne peut pas être membre d'un groupe")
	}
	if strings.HasPrefix(m, "PNI:") || isUUID(m) {
		sid, err := libsignalgo.ServiceIDFromString(m)
		if err != nil {
			return libsignalgo.ServiceID{}, fmt.Errorf("identifiant Signal invalide : %s", m)
		}
		return sid, nil
	}
	digits := phoneChars.ReplaceAllString(m, "")
	if !isPhone(digits) {
		return libsignalgo.ServiceID{}, fmt.Errorf("identifiant Signal invalide : %s", m)
	}
	return p.resolvePhone(ctx, cli, digits)
}
