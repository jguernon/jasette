package main

// Deleting a conversation ("delete" command), like Instagram's « Supprimer la
// discussion »: instameow DeleteThread (the same GraphQL mutation as
// instagram.com, "ig_direct_hide_thread"), with the thread's short
// id, like igconnector (HandleMatrixDeleteChat). The thread disappears
// from my boxes; the other participants keep it. For a group, we don't
// leave it (igconnector leaves first, because a deleted Matrix room
// counts as leaving; not here).

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mau.fi/mautrix-meta/pkg/instameow"
	"go.mau.fi/mautrix-meta/pkg/instameow/slidetypes"
)

// deleteConv. Success: the conversation is hidden here (as on receiving
// a DeleteThreadEvent), the event {"ev":"deleted","conv":"<id>"} is sent,
// then the refreshed list. Failure: {"ev":"error","where":"delete",…}
// and the refreshed list (the conversation comes back if the interface had
// removed it).
func (p *Pont) deleteConv(cmd Cmd) {
	cli := p.client()
	c := p.conv(cmd.Conv)
	if cmd.Conv == "" {
		return
	}
	echec := func(err error) {
		emitErr("delete", err)
		p.emitList()
	}
	if cli == nil {
		echec(errors.New("suppression impossible : Instagram n'est pas connecté"))
		return
	}
	if c == nil {
		echec(errors.New("suppression impossible : conversation Instagram inconnue"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	igid, _, err := p.ensureIGID(ctx, cli, cmd.Conv, c)
	// Thread not found on Instagram: already deleted, same as igconnector.
	if err != nil && !errors.Is(err, instameow.ErrThreadNotFound) || err == nil && igid == "" {
		if err == nil {
			err = errors.New("identifiant du fil introuvable")
		}
		echec(fmt.Errorf("suppression : %w", explain(err)))
		return
	}
	if err == nil {
		if _, err := cli.DeleteThread(ctx, &slidetypes.DeleteThreadRequest{ThreadID: igid, MarkAsSpam: false}); err != nil {
			echec(fmt.Errorf("suppression : %w", explain(err)))
			return
		}
	}
	p.mu.Lock()
	c.Hidden = true
	p.saveConv(cmd.Conv, c)
	p.mu.Unlock()
	emit("deleted", map[string]any{"conv": cmd.Conv})
	p.emitList()
}
