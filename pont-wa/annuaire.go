package main

// Joining a group by its invite link (pont-irc/SALONS.md §4, « rejoindre_salon »
// with « name »). WhatsApp has no public directory: « chercher_salons » and
// « quitter_salon » answer « non_pris_en_charge »; the clients only show the
// « Lien d'invitation » field for WhatsApp.

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

// erreurSalon: an « error » for a directory command (SALONS.md §4).
func erreurSalon(where string, cmd Cmd, ident, code, texte string) {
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
	emit("error", f)
}

// pasDAnnuaire: the directory commands WhatsApp doesn't have.
func pasDAnnuaire(cmd Cmd) {
	erreurSalon(cmd.Cmd, cmd, "", "non_pris_en_charge", "WhatsApp n'a pas d'annuaire : rejoignez un groupe par son lien d'invitation.")
}

var reCodeInvitation = regexp.MustCompile(`^[A-Za-z0-9]{10,40}$`)

// codeInvitation: the code of a group invite link
// (« https://chat.whatsapp.com/CODE », « chat.whatsapp.com/invite/CODE », or
// the code alone), or "". A channel link (whatsapp.com/channel/…) is not a
// group's.
func codeInvitation(brut string) string {
	s := strings.TrimSpace(brut)
	bas := strings.ToLower(s)
	for _, pre := range []string{"https://", "http://"} {
		if strings.HasPrefix(bas, pre) {
			s, bas = s[len(pre):], bas[len(pre):]
		}
	}
	if strings.HasPrefix(bas, "www.") {
		s, bas = s[4:], bas[4:]
	}
	if strings.HasPrefix(bas, "chat.whatsapp.com/") {
		s = s[len("chat.whatsapp.com/"):]
		if i := strings.IndexAny(s, "?#"); i >= 0 {
			s = s[:i]
		}
		s = strings.Trim(s, "/")
		if strings.HasPrefix(strings.ToLower(s), "invite/") {
			s = s[len("invite/"):]
		}
	} else if strings.Contains(s, "/") {
		return ""
	}
	if reCodeInvitation.MatchString(s) {
		return s
	}
	return ""
}

// codeErreurSalon: WhatsApp's refusal as a SALONS.md code and a French text.
func codeErreurSalon(err error) (string, string) {
	var iq *whatsmeow.IQError
	code := 0
	if errors.As(err, &iq) {
		code = iq.Code
	}
	switch {
	case errors.Is(err, whatsmeow.ErrInviteLinkRevoked), errors.Is(err, whatsmeow.ErrInviteLinkInvalid):
		return "lien_invalide", "Ce lien d'invitation est révoqué ou invalide."
	case errors.Is(err, whatsmeow.ErrGroupNotFound), code == 404:
		return "introuvable", "Ce groupe n'existe plus."
	case code == 429 || code == 419:
		return "limite", "WhatsApp limite les demandes : réessayez plus tard."
	case code == 403 || code == 401:
		return "refuse", "WhatsApp refuse : vous avez peut-être été retiré de ce groupe."
	case errors.Is(err, context.DeadlineExceeded):
		return "refuse", "WhatsApp ne répond pas (délai dépassé)."
	}
	return "refuse", "WhatsApp : " + err.Error()
}

// rejoindreSalon: GetGroupInfoFromLink, then JoinGroupWithLink (unless I'm
// already in), then the conversation opens like a new group (SALONS.md §4).
// A group with admin approval: the request is sent, « demande_envoyee ».
func (p *Pont) rejoindreSalon(cmd Cmd) {
	demande := firstOf(strings.TrimSpace(cmd.Name), strings.TrimSpace(cmd.ID))
	code := codeInvitation(demande)
	if code == "" {
		erreurSalon("rejoindre_salon", cmd, demande, "introuvable", "Collez un lien d'invitation de groupe (https://chat.whatsapp.com/…).")
		return
	}
	cli, err := p.readyClient()
	if err != nil {
		erreurSalon("rejoindre_salon", cmd, demande, "non_connecte", err.Error()+".")
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	info, err := cli.GetGroupInfoFromLink(ctx, code)
	if err != nil {
		c, t := codeErreurSalon(err)
		erreurSalon("rejoindre_salon", cmd, demande, c, t)
		return
	}
	// Already a member: the full info answers; otherwise it refuses.
	if g, err := cli.GetGroupInfo(ctx, info.JID); err == nil {
		p.ouvrirGroupe(cli, cmd, g, demande)
		return
	}
	jid, err := cli.JoinGroupWithLink(ctx, code)
	if err != nil {
		c, t := codeErreurSalon(err)
		erreurSalon("rejoindre_salon", cmd, demande, c, t)
		return
	}
	if info.IsJoinApprovalRequired {
		nom := firstOf(info.Name, "ce groupe")
		erreurSalon("rejoindre_salon", cmd, demande, "demande_envoyee", "Demande envoyée : un administrateur de "+nom+" doit l'accepter.")
		return
	}
	if !jid.IsEmpty() {
		info.JID = jid
	}
	if g, err := cli.GetGroupInfo(ctx, info.JID); err == nil {
		info = g
	}
	p.ouvrirGroupe(cli, cmd, info, demande)
}

// ouvrirGroupe: the joined group goes into the list and opens (like
// create_group), then « salon_rejoint ».
func (p *Pont) ouvrirGroupe(cli *whatsmeow.Client, cmd Cmd, g *types.GroupInfo, demande string) {
	p.upsertGroup(cli, g)
	p.mu.Lock()
	id, c := p.getOrMakeConv(g.JID)
	if c.LastActivity == 0 || c.Hidden {
		c.LastActivity = time.Now().UnixMilli()
	}
	c.Hidden = false
	p.saveConv(id, c)
	item := p.convOut(id, c)
	p.listDirty = true
	p.mu.Unlock()
	emit("conversation", map[string]any{"item": item, "open": true})
	emit("salon_rejoint", map[string]any{"req": cmd.Req, "conv": id, "id": demande})
	go p.avatars([]string{id})
}
