package main

// Delete a conversation (« delete » command), like Messenger's « Supprimer la
// discussion » (delete chat): the thread vanishes from my inboxes on all my
// devices; other participants keep it. For a group, we don't leave
// it (mautrix-meta leaves first, because a deleted Matrix room
// amounts to leaving; not here).

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.mau.fi/mautrix-meta/pkg/messagix/socket"
)

// The original Facebook thread of a « hybrid » encrypted thread (0 if none).
// Call with p.mu held.
func (p *Pont) fbKeyOf(cle int64) int64 {
	for fb, chiffre := range p.threadMap {
		if chiffre == cle && fb != cle {
			return fb
		}
	}
	return 0
}

// deleteConv: DeleteThreadTask, with mautrix-meta's values
// (connector/handlematrix.go, HandleMatrixDeleteChat): RemoveType 0; sync
// group 1 for an ordinary thread, 95 with the original Facebook thread's
// key for an encrypted thread (WhatsApp channel). An encrypted thread with no
// known Facebook thread can't be deleted this way: clear error.
//
// Success: the conversation is hidden here (as when receiving an
// LSDeleteThread), the event {"ev":"deleted","conv":"<id>"} is sent, then the
// refreshed list. Failure: {"ev":"error","where":"delete",…} and the
// refreshed list (the conversation comes back if the UI had removed it).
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
		echec(errors.New("suppression impossible : Messenger n'est pas connecté"))
		return
	}
	if c == nil {
		echec(errors.New("suppression impossible : conversation Messenger inconnue"))
		return
	}
	p.mu.Lock()
	cle, groupe := c.Key, int64(1)
	if c.Type.IsWhatsApp() {
		if fb := p.fbKeyOf(c.Key); fb != 0 {
			cle, groupe = fb, 95
		} else {
			cle = 0
		}
	}
	p.mu.Unlock()
	if cle == 0 {
		echec(errors.New("Messenger ne permet pas de supprimer ce fil chiffré depuis Jasette : supprime-le dans l'app Messenger"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 20*time.Second)
	defer annule()
	if _, err := cli.ExecuteTasks(ctx, &socket.DeleteThreadTask{ThreadKey: cle, RemoveType: 0, SyncGroup: groupe}); err != nil {
		echec(fmt.Errorf("suppression : %w", explain(err)))
		return
	}
	p.mu.Lock()
	c.Hidden = true
	p.saveConv(cmd.Conv, c)
	p.mu.Unlock()
	emit("deleted", map[string]any{"conv": cmd.Conv})
	p.emitList()
}
