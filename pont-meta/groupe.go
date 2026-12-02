package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix"
	"go.mau.fi/mautrix-meta/pkg/messagix/httpclient"
	"go.mau.fi/mautrix-meta/pkg/messagix/methods"
	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
)

// createGroup: a Messenger group (CreateGroupTask, like mautrix-meta),
// then its name if there is one (RenameThreadTask). The bridge replies with the
// conversation (open), or a create_group error.
func (p *Pont) createGroup(cmd Cmd) {
	membres, err := membresGroupe(cmd.Members)
	if err != nil {
		emitErr("create_group", err)
		return
	}
	ids := make([]int64, 0, len(membres))
	for _, m := range membres {
		id, err := strconv.ParseInt(strings.TrimPrefix(m, "+"), 10, 64)
		if err != nil || id <= 0 {
			emitErr("create_group", fmt.Errorf("identifiant Messenger invalide : %s", m))
			return
		}
		ids = append(ids, id)
	}
	cli := p.client()
	if cli == nil {
		emitErr("create_group", errors.New("Messenger n'est pas connecté"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	defer annule()
	fil := methods.GenerateEpochID()
	resp, err := cli.ExecuteTasks(ctx, &socket.CreateGroupTask{
		Participants: ids,
		SendPayload: socket.CreateGroupPayload{
			ThreadID: fil,
			OTID:     strconv.FormatInt(methods.GenerateEpochID(), 10),
			Source:   0,
			SendType: 8,
		},
	})
	switch {
	case err != nil:
		emitErr("create_group", fmt.Errorf("nouveau groupe : %w", explain(err)))
		return
	case len(resp.LSIssueNewError) > 0:
		e := resp.LSIssueNewError[0]
		emitErr("create_group", fmt.Errorf("nouveau groupe refusé par Messenger : %s", cmp.Or(e.ErrorMessage, e.ErrorTitle, "raison inconnue")))
		return
	case len(resp.LSReplaceOptimisticThread) == 0 || resp.LSReplaceOptimisticThread[0].ThreadKey1 != fil:
		emitErr("create_group", errors.New("nouveau groupe : réponse inattendue de Messenger"))
		return
	}
	cle := resp.LSReplaceOptimisticThread[0].ThreadKey2
	p.handleTable(resp, false)
	nom := nomGroupe(cmd.Name, nil, 0)
	if nom != "" {
		if r, err := cli.ExecuteTasks(ctx, &socket.RenameThreadTask{ThreadKey: cle, ThreadName: nom, SyncGroup: 1}); err != nil {
			log.Warn().Err(err).Msg("nom du nouveau groupe")
		} else if r != nil {
			p.handleTable(r, false)
		}
	}
	conv := idStr(cle)
	p.mu.Lock()
	c := p.getOrMakeConv(cle, table.GROUP_THREAD)
	if c.LastActivity == 0 {
		c.LastActivity = time.Now().UnixMilli()
	}
	if c.Name == "" {
		c.Name = nom
	}
	if len(c.Members) == 0 {
		c.Members = ids
	}
	c.Hidden = false
	p.saveConv(conv, c)
	item := p.convOut(conv, c)
	p.mu.Unlock()
	emit("conversation", map[string]any{"item": item, "open": true})
	if cmd.Photo != "" && serviceName() == "messenger" {
		if err := p.appliquerPhotoGroupe(ctx, cli, cle, conv, cmd.Photo); err != nil {
			emitErr("create_group", texteEchecPhoto(err))
		} else {
			return
		}
	}
	go p.avatars([]string{conv})
}

// A Messenger thread's image: a square JPEG.
const (
	cotePhotoMessenger      = 640
	maxOctetsPhotoMessenger = 1 << 20
)

// appliquerPhotoGroupe: a group's photo, chosen at creation or changed
// later, like mautrix-meta (upload, then SetThreadImageTask), kept right
// away as the thread's image (announced by « avatar »).
func (p *Pont) appliquerPhotoGroupe(ctx context.Context, cli *messagix.Client, cle int64, conv, chemin string) error {
	data, err := photoGroupe(chemin, cotePhotoMessenger, maxOctetsPhotoMessenger)
	if err != nil {
		return err
	}
	up, err := cli.GetHTTP().SendMercuryUploadRequest(ctx, cle, &httpclient.MercuryUploadMedia{
		Filename: "photo.jpg", MimeType: "image/jpeg", MediaData: data,
	})
	if err != nil {
		return fmt.Errorf("téléversement : %w", explain(err))
	}
	image := up.Payload.RealMetadata.GetFbId()
	if image == 0 {
		return errors.New("Messenger n'a pas rendu d'identifiant pour la photo")
	}
	r, err := cli.ExecuteTasks(ctx, &socket.SetThreadImageTask{ThreadKey: cle, ImageID: image, SyncGroup: 1})
	if err != nil {
		return explain(err)
	}
	if r != nil {
		p.handleTable(r, false)
	}
	dir := filepath.Join(mediaDir(), "avatars")
	old, _ := filepath.Glob(filepath.Join(dir, hashName("fil:"+conv)+".*"))
	for _, o := range old {
		_ = os.Remove(o)
	}
	path := filepath.Join(dir, hashName("fil:"+conv)+".jpg")
	if err := writeWhole(path, data); err != nil {
		// Set on Messenger all the same: it will be downloaded.
		go p.avatars([]string{conv})
		return nil
	}
	emit("avatar", map[string]any{"conv": conv, "path": path})
	return nil
}

// setGroupPhoto: changes an existing Messenger group's photo
// (PROTOCOLE.md §5.6 ter). Only a classic group thread: not a person, an
// encrypted group, a community chat or anything on Instagram.
func (p *Pont) setGroupPhoto(cmd Cmd) {
	if serviceName() != "messenger" {
		emitErr("set_group_photo", errors.New("Instagram ne permet pas de changer la photo d'un groupe ici"))
		return
	}
	c := p.conv(cmd.Conv)
	if c == nil {
		emitErr("set_group_photo", fmt.Errorf("conversation inconnue : %s", cmd.Conv))
		return
	}
	p.mu.Lock()
	cle, groupe, lecture := c.Key, c.Type == table.GROUP_THREAD, c.ReadOnly
	p.mu.Unlock()
	if !groupe {
		emitErr("set_group_photo", errors.New("seule la photo d'un groupe Messenger (non chiffré) peut être changée"))
		return
	}
	if lecture {
		emitErr("set_group_photo", errors.New("vous ne pouvez plus modifier ce groupe"))
		return
	}
	cli := p.client()
	if cli == nil {
		emitErr("set_group_photo", texteEchecChangerPhoto(errors.New("Messenger n'est pas connecté")))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	defer annule()
	if err := p.appliquerPhotoGroupe(ctx, cli, cle, cmd.Conv, cmd.Photo); err != nil {
		emitErr("set_group_photo", texteEchecChangerPhoto(err))
	}
}
