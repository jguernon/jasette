package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mau.fi/mautrix-signal/pkg/libsignalgo"
	"go.mau.fi/mautrix-signal/pkg/signalmeow"
	"go.mau.fi/mautrix-signal/pkg/signalmeow/types"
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
		photo, g.AvatarPath, errPhoto = televerserPhotoGroupe(ctx, cli, cmd.Photo, g.GroupIdentifier, g.GroupMasterKey)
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
	if photo != nil && annoncerPhotoGroupe(gid, photo) {
		return
	}
	go p.avatars([]string{gid})
}

// televerserPhotoGroupe: the uploaded image at `chemin` as a group photo,
// encrypted with the group key and uploaded to Signal (like
// mautrix-signal). Returns the JPEG and its avatar path, to put in the new
// group or in a GroupChange. masterKey may be empty for an existing group
// (read from the store).
func televerserPhotoGroupe(ctx context.Context, cli *signalmeow.Client, chemin string, gid types.GroupIdentifier, masterKey types.SerializedGroupMasterKey) ([]byte, string, error) {
	photo, err := photoGroupe(chemin, cotePhotoSignal, maxOctetsPhotoSignal)
	if err != nil {
		return nil, "", err
	}
	path, err := cli.UploadGroupAvatar(ctx, photo, gid, masterKey)
	if err != nil {
		return nil, "", fmt.Errorf("téléversement : %w", err)
	}
	return photo, path, nil
}

// annoncerPhotoGroupe: our own new image, kept right away as the thread's
// (« avatar »). False if it could not be saved.
func annoncerPhotoGroupe(gid string, photo []byte) bool {
	path, err := saveAvatarPath("fil:"+gid, photo)
	if err != nil {
		return false
	}
	emit("avatar", map[string]any{"conv": gid, "path": path})
	return true
}

// setGroupPhoto: changes an existing group's photo (PROTOCOLE.md
// §5.6 ter): the photo uploaded, then a GroupChange that modifies the
// avatar (signalmeow's UpdateGroup, like mautrix-signal). Only a group
// I'm still in, and only as an admin when the group says so.
func (p *Pont) setGroupPhoto(cmd Cmd) {
	gid := cmd.Conv
	if !isGroupID(gid) {
		emitErr("set_group_photo", errors.New("seule la photo d'un groupe peut être changée"))
		return
	}
	p.mu.Lock()
	c := p.convs[gid]
	connu, horsGroupe := c != nil, c != nil && c.ReadOnly
	p.mu.Unlock()
	if !connu {
		emitErr("set_group_photo", fmt.Errorf("conversation inconnue : %s", gid))
		return
	}
	if horsGroupe {
		emitErr("set_group_photo", errors.New("vous n'êtes plus dans ce groupe"))
		return
	}
	cli := p.client()
	if cli == nil {
		emitErr("set_group_photo", texteEchecChangerPhoto(errors.New("Signal n'est pas connecté")))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 60*time.Second)
	defer annule()
	g, _, err := cli.RetrieveGroupByID(ctx, types.GroupIdentifier(gid), 0)
	if err != nil {
		emitErr("set_group_photo", texteEchecChangerPhoto(fmt.Errorf("lecture du groupe : %w", err)))
		return
	}
	if !peutChangerInfos(g, cli.Store.ACI) {
		emitErr("set_group_photo", errors.New("seuls les administrateurs peuvent changer la photo de ce groupe"))
		return
	}
	photo, path, err := televerserPhotoGroupe(ctx, cli, cmd.Photo, types.GroupIdentifier(gid), "")
	if err == nil {
		var revision uint32
		if revision, err = cli.UpdateGroup(ctx, &signalmeow.GroupChange{ModifyAvatar: &path}, types.GroupIdentifier(gid)); err == nil {
			p.mu.Lock()
			if c := p.convs[gid]; c != nil {
				c.Avatar = path
				c.Revision = max(c.Revision, revision)
				p.saveConv(gid, c)
			}
			p.mu.Unlock()
		}
	}
	if err != nil {
		emitErr("set_group_photo", texteEchecChangerPhoto(err))
		return
	}
	if !annoncerPhotoGroupe(gid, photo) {
		go p.avatars([]string{gid})
	}
}

// peutChangerInfos: whether `moi` may change the group's attributes
// (title, photo): any member, or only admins when the group says so.
func peutChangerInfos(g *signalmeow.Group, moi uuid.UUID) bool {
	if g == nil {
		return false
	}
	for _, m := range g.Members {
		if m.ACI != moi {
			continue
		}
		if m.Role == signalmeow.GroupMember_ADMINISTRATOR {
			return true
		}
		return g.AccessControl == nil || g.AccessControl.Attributes != signalmeow.AccessControl_ADMINISTRATOR
	}
	return false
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
