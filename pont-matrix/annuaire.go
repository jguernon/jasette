package main

// The channel directory (pont-irc/SALONS.md): the servers one can search,
// /publicRooms, joining and leaving a room.

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
)

// serveursSalons: my homeserver, then the servers seen in my rooms' ids and
// aliases (their directories are read through my homeserver).
func (p *Pont) serveursSalons(cmd Cmd) {
	p.mu.Lock()
	moi := serveurDe(p.me)
	pret := p.ready
	compte := map[string]int{}
	for rid, s := range p.salons {
		for _, serv := range []string{serveurDe(rid), serveurDe(s.Alias)} {
			if serv != "" && serv != moi {
				compte[serv]++
			}
		}
	}
	p.mu.Unlock()
	items := []map[string]any{}
	if moi != "" {
		items = append(items, map[string]any{"id": moi, "name": moi, "default": true, "connected": pret})
	}
	autres := make([]string, 0, len(compte))
	for serv := range compte {
		autres = append(autres, serv)
	}
	sort.Slice(autres, func(i, j int) bool {
		if compte[autres[i]] != compte[autres[j]] {
			return compte[autres[i]] > compte[autres[j]]
		}
		return autres[i] < autres[j]
	})
	for i, serv := range autres {
		if i >= 20 {
			break
		}
		items = append(items, map[string]any{"id": serv, "name": serv, "connected": pret})
	}
	emit("serveurs_salons", map[string]any{"req": cmd.Req, "items": items})
}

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

// codeErreurSalon: a homeserver refusal as a SALONS.md code and a French text.
func codeErreurSalon(err error, cible string) (string, string) {
	var he mautrix.HTTPError
	msg := ""
	statut := 0
	if errors.As(err, &he) {
		if he.RespError != nil {
			msg = strings.ToLower(he.RespError.Err)
		}
		if he.Response != nil {
			statut = he.Response.StatusCode
		}
	}
	switch {
	case estLimite(err):
		return "limite", "Matrix limite les demandes pour l'instant : réessayez plus tard."
	case errors.Is(err, mautrix.MForbidden) && strings.Contains(msg, "ban"):
		return "banni", "Vous êtes banni de " + cible + "."
	case errors.Is(err, mautrix.MForbidden) && (strings.Contains(msg, "invite") || strings.Contains(msg, "not allowed") || strings.Contains(msg, "knock")):
		return "sur_invitation", "Il faut une invitation pour rejoindre " + cible + "."
	case errors.Is(err, mautrix.MNotFound), statut == http.StatusNotFound,
		strings.Contains(msg, "no known servers"), strings.Contains(msg, "not found"):
		return "introuvable", "Salon introuvable : " + cible + "."
	case errors.Is(err, mautrix.MForbidden):
		return "refuse", "Matrix refuse l'accès à " + cible + firstOf(deuxPoints(msg), ".")
	case errors.Is(err, mautrix.MUnknownToken), errors.Is(err, mautrix.MMissingToken):
		return "non_connecte", "Matrix n'est pas connecté."
	}
	return "refuse", "Matrix : " + erreurCourte(err)
}

func deuxPoints(msg string) string {
	if msg == "" {
		return ""
	}
	return " : " + msg
}

// ---- Search ----

const (
	limiteDefaut = 50
	limiteMax    = 200
)

// itemSalon: one search result (SALONS.md §3).
func (p *Pont) itemSalon(r *mautrix.PublicRoomInfo, serveur string) map[string]any {
	nom := firstOf(r.Name, string(r.CanonicalAlias), string(r.RoomID))
	it := map[string]any{
		"id":          string(r.RoomID),
		"name":        nom,
		"members":     r.NumJoinedMembers,
		"kind":        "room",
		"parent":      "hs:" + serveur,
		"parent_name": serveur,
	}
	if r.CanonicalAlias != "" {
		it["alias"] = string(r.CanonicalAlias)
	}
	if t := strings.TrimSpace(r.Topic); t != "" {
		it["topic"] = shorten(t, 300)
	}
	if r.AvatarURL != "" {
		it["avatar"] = string(r.AvatarURL)
	}
	switch r.JoinRule {
	case event.JoinRuleInvite, event.JoinRuleKnock, event.JoinRuleKnockRestricted, event.JoinRuleRestricted:
		it["invite_only"] = true
	}
	p.mu.Lock()
	s := p.salons[string(r.RoomID)]
	it["joined"] = s != nil && !s.Invite
	p.mu.Unlock()
	return it
}

// chercherSalons: /publicRooms on the chosen server (through my homeserver),
// at most one request per second.
func (p *Pont) chercherSalons(cmd Cmd) {
	cli, err := p.api()
	if err != nil {
		erreurSalon("chercher_salons", cmd, "", "non_connecte", err.Error())
		return
	}
	p.mu.Lock()
	moi := serveurDe(p.me)
	p.mu.Unlock()
	serveur := strings.TrimSpace(cmd.Server)
	if serveur == "" {
		serveur = moi
	}
	limite := int(cmd.Limit)
	if limite <= 0 {
		limite = limiteDefaut
	}
	limite = min(limite, limiteMax)
	texte := strings.TrimSpace(cmd.Text)
	req := &mautrix.ReqPublicRooms{
		Limit:  limite,
		Since:  cmd.Cursor,
		Filter: &mautrix.PublicRoomsFilter{GenericSearchTerm: texte},
	}
	if serveur != moi {
		req.Server = serveur
	}
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	defer annule()
	if err := p.annuaireT.wait(ctx); err != nil {
		erreurSalon("chercher_salons", cmd, "", "refuse", "délai dépassé")
		return
	}
	resp, err := cli.PublicRooms(ctx, req)
	if err != nil {
		code, t := codeErreurSalon(err, serveur)
		if code == "introuvable" {
			t = "Le serveur " + serveur + " n'a pas d'annuaire public (ou n'est pas joignable)."
		}
		erreurSalon("chercher_salons", cmd, "", code, t)
		return
	}
	items := []map[string]any{}
	for _, r := range resp.Chunk {
		if r == nil || r.RoomType == event.RoomTypeSpace {
			continue // a space is not a conversation
		}
		p.mu.Lock()
		p.annuaire[string(r.RoomID)] = r
		p.mu.Unlock()
		items = append(items, p.itemSalon(r, serveur))
	}
	total := resp.TotalRoomCountEstimate
	if total == 0 && len(items) > 0 {
		total = -1
	}
	emit("salons", map[string]any{
		"req": cmd.Req, "query": texte, "server": serveur, "items": items,
		"next": resp.NextBatch, "total": total, "partial": false,
	})
}

// ---- Join and leave ----

// cibleSalon: what the user typed → a room id or alias, and the servers to
// join through. « go » + server « matrix.org » → « #go:matrix.org ».
func cibleSalon(brut, serveur, moi string) (string, []string) {
	brut = strings.TrimSpace(brut)
	serveur = strings.TrimSpace(serveur)
	var via []string
	switch {
	case estIDSalon(brut):
	case estAlias(brut):
	case strings.HasPrefix(brut, "#"):
		brut += ":" + firstOf(serveur, moi)
	case brut != "":
		brut = "#" + brut + ":" + firstOf(serveur, moi)
	}
	for _, v := range []string{serveur, serveurDe(brut)} {
		if v != "" {
			via = ajouter(via, v)
		}
	}
	return brut, via
}

func (p *Pont) rejoindreSalon(cmd Cmd) {
	demande := firstOf(strings.TrimSpace(cmd.ID), strings.TrimSpace(cmd.Name), strings.TrimSpace(cmd.Conv))
	if demande == "" {
		erreurSalon("rejoindre_salon", cmd, "", "introuvable", "Indiquez le salon (#nom:serveur ou !id:serveur).")
		return
	}
	cli, err := p.api()
	if err != nil {
		erreurSalon("rejoindre_salon", cmd, demande, "non_connecte", err.Error())
		return
	}
	p.mu.Lock()
	moi := serveurDe(p.me)
	if s := p.salons[demande]; s != nil && !s.Invite && !s.Space {
		p.mu.Unlock()
		p.emitConv(demande, true)
		emit("salon_rejoint", map[string]any{"req": cmd.Req, "conv": demande, "id": demande})
		return
	}
	p.mu.Unlock()
	cible, via := cibleSalon(demande, cmd.Server, moi)
	ctx, annule := context.WithTimeout(p.ctx, 2*time.Minute)
	defer annule()
	if err := p.rest.wait(ctx); err != nil {
		erreurSalon("rejoindre_salon", cmd, demande, "refuse", "délai dépassé")
		return
	}
	resp, err := cli.JoinRoom(ctx, cible, &mautrix.ReqJoinRoom{Via: via})
	if err != nil {
		code, texte := codeErreurSalon(err, cible)
		erreurSalon("rejoindre_salon", cmd, demande, code, texte)
		return
	}
	rid := string(resp.RoomID)
	p.mu.Lock()
	info := p.annuaire[rid]
	s := p.salonDe(rid)
	s.Invite = false
	s.Annuaire = true
	if s.Members[p.me] == nil {
		s.Members[p.me] = &membre{}
	}
	s.Members[p.me].Membership = "join"
	if s.LastTS == 0 {
		s.LastTS = time.Now().UnixMilli()
	}
	connu := s.Name != "" || s.Alias != ""
	if info != nil {
		s.Name, s.Alias, s.Topic, s.Avatar = info.Name, string(info.CanonicalAlias), info.Topic, string(info.AvatarURL)
		s.JoinRule, s.Joined = string(info.JoinRule), info.NumJoinedMembers
		connu = true
	} else if estAlias(cible) && s.Alias == "" {
		s.Alias = cible
	}
	p.mu.Unlock()
	if !connu {
		p.lireEtat(ctx, cli, rid)
	}
	p.mu.Lock()
	saveSalons(p.salons)
	p.sale = false
	p.mu.Unlock()
	p.emitConv(rid, true)
	emit("salon_rejoint", map[string]any{"req": cmd.Req, "conv": rid, "id": demande})
}

// lireEtat: the room's name, alias and join rule, so the new conversation
// has a name before /sync brings its state.
func (p *Pont) lireEtat(ctx context.Context, cli *mautrix.Client, rid string) {
	var nom struct {
		Name string `json:"name"`
	}
	var alias struct {
		Alias string `json:"alias"`
	}
	var regle struct {
		JoinRule string `json:"join_rule"`
	}
	_ = cli.StateEvent(ctx, id.RoomID(rid), event.StateRoomName, "", &nom)
	_ = cli.StateEvent(ctx, id.RoomID(rid), event.StateCanonicalAlias, "", &alias)
	_ = cli.StateEvent(ctx, id.RoomID(rid), event.StateJoinRules, "", &regle)
	p.mu.Lock()
	if s := p.salons[rid]; s != nil {
		s.Name = firstOf(nom.Name, s.Name)
		s.Alias = firstOf(alias.Alias, s.Alias)
		s.JoinRule = firstOf(regle.JoinRule, s.JoinRule)
	}
	p.mu.Unlock()
}

func (p *Pont) quitterSalon(cmd Cmd) {
	conv := firstOf(strings.TrimSpace(cmd.Conv), strings.TrimSpace(cmd.ID))
	if !p.knownConv(conv) {
		erreurSalon("quitter_salon", cmd, conv, "introuvable", "Salon inconnu.")
		return
	}
	cli, err := p.api()
	if err != nil {
		erreurSalon("quitter_salon", cmd, conv, "non_connecte", err.Error())
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	if err := p.rest.wait(ctx); err != nil {
		erreurSalon("quitter_salon", cmd, conv, "refuse", "délai dépassé")
		return
	}
	if _, err := cli.LeaveRoom(ctx, id.RoomID(conv)); err != nil && !errors.Is(err, mautrix.MNotFound) {
		code, texte := codeErreurSalon(err, conv)
		erreurSalon("quitter_salon", cmd, conv, code, texte)
		return
	}
	// Forgotten: it no longer comes back with /sync.
	if _, err := cli.ForgetRoom(ctx, id.RoomID(conv)); err != nil {
		log.Warn().Str("err", erreurCourte(err)).Msg("oubli du salon")
	}
	p.oublierSalon(conv)
	emit("deleted", map[string]any{"conv": conv})
	emit("salon_quitte", map[string]any{"req": cmd.Req, "conv": conv})
}
