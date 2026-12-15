package main

// People without a conversation yet: finding them (« Nouveau message ») and
// writing to them. The requests are those of threads.com's own pages: the
// account search, the profile card (which gives the person's messaging id)
// and the profile's « Message » button (may we write to them?, then the
// conversation's creation). All of it only on the user's typing or click.
//
// Nothing is created at Threads when the conversation opens: it is
// « nouveau:<account id> » here until its first message.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	prefixeNouvelle = "nouveau:"
	maxTrouves      = 10 // people per search (like the website)
	minRecherche    = 2  // characters before Threads is asked
	dureeRecherche  = 10 * time.Minute
	maxRecherches   = 50                     // searches kept in memory
	pauseFrappe     = 450 * time.Millisecond // after the last keystroke, before asking Threads
)

// trouve: a person found by Threads' account search.
type trouve struct {
	pk, nom, pseudo, photo string
	suivi                  bool // I follow them
}

// nouvelle: a conversation that exists only here until its first message.
type nouvelle struct {
	envoi sync.Mutex // one message at a time: the conversation is created once
	conv  *conv
	fbid  string // the person's messaging id
	// With p.mu held:
	fil     *thFil // created at Threads, its first message not sent yet
	devenue string // the real conversation, once its first message is sent
}

type recherches struct {
	num     int // the latest search; an older one is forgotten
	annule  context.CancelFunc
	gardees map[string]rechercheGardee
	trouves map[string]trouve // pk → person, to open a result
	erreur  string            // the last error shown, and when
	dite    time.Time
}

type rechercheGardee struct {
	l     []trouve
	quand time.Time
}

type resultat struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Avatar string `json:"avatar,omitempty"`
}

// ---- Search ----

// search: the known conversations right away, then, once the user stops
// typing, a second « search » for the same text with the people Threads
// finds: those I follow first.
func (p *Pont) search(q string) {
	p.mu.Lock()
	r := &p.rech
	r.num++
	if r.annule != nil {
		r.annule()
		r.annule = nil
	}
	num, cle := r.num, strings.Join(strings.Fields(strings.ToLower(sansArobase(q))), " ")
	g, garde := r.gardees[cle]
	garde = garde && time.Since(g.quand) < dureeRecherche
	items := p.resultats(q, g.l, garde)
	cli, gen, pret := p.api, p.gen, p.api != nil && p.sf != nil
	var ctx context.Context
	if !garde && pret && utf8.RuneCountInString(cle) >= minRecherche {
		ctx, r.annule = context.WithTimeout(p.ctx, 30*time.Second)
	}
	p.mu.Unlock()
	emit("search", map[string]any{"query": q, "items": items})
	if ctx != nil {
		go p.chercherPersonnes(ctx, cli, gen, num, q, cle)
	}
}

func (p *Pont) chercherPersonnes(ctx context.Context, cli *client, gen, num int, q, cle string) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(p.frappe):
	}
	l, err := cli.chercher(ctx, cle)
	p.mu.Lock()
	r := &p.rech
	if p.gen != gen || r.num != num {
		p.mu.Unlock()
		return // another text was typed meanwhile
	}
	r.annule()
	r.annule = nil
	if err != nil {
		texte := expliquer(err).Error()
		redite := texte == r.erreur && time.Since(r.dite) < time.Minute
		if !redite {
			r.erreur, r.dite = texte, time.Now()
		}
		p.mu.Unlock()
		p.noter(gen, "recherche", err)
		if !redite && !finDeSession(err) { // not once per keystroke
			emitErr("search", errors.New(texte))
		}
		return
	}
	for k, g := range r.gardees {
		if len(r.gardees) >= maxRecherches || time.Since(g.quand) >= dureeRecherche {
			delete(r.gardees, k)
		}
	}
	r.gardees[cle] = rechercheGardee{l, time.Now()}
	for _, t := range l {
		r.trouves[t.pk] = t
	}
	items := p.resultats(q, l, true)
	p.mu.Unlock()
	emit("search", map[string]any{"query": q, "items": items})
}

// resultats: the known conversations matching the text, then the people
// found. Call with p.mu held.
func (p *Pont) resultats(q string, l []trouve, garde bool) []resultat {
	items := []resultat{}
	if lq := plier(sansArobase(q)); lq != "" {
		for _, c := range p.convs {
			ok := strings.Contains(plier(c.nom()), lq)
			for _, m := range c.Membres {
				ok = ok || strings.Contains(plier(m.Pseudo), lq)
			}
			if c.visible() && ok {
				items = append(items, resultat{ID: c.ID, Name: c.nom()})
			}
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	items = items[:min(len(items), 30)]
	if !garde {
		return items
	}
	l = slices.Clone(l)
	slices.SortStableFunc(l, func(a, b trouve) int {
		switch {
		case a.suivi == b.suivi:
			return 0
		case a.suivi:
			return -1
		}
		return 1
	})
	for _, t := range l {
		if p.sf != nil && strings.EqualFold(t.pseudo, p.sf.Pseudo) {
			continue
		}
		x := resultat{ID: prefixeNouvelle + t.pk, Name: t.nomComplet(), Avatar: t.photo}
		// Someone I already talk with: their conversation.
		if c := p.avecPersonne("", t.pseudo); c != nil {
			x = resultat{ID: c.ID, Name: c.nom()}
		}
		if !slices.ContainsFunc(items, func(i resultat) bool { return i.ID == x.ID }) {
			items = append(items, x)
		}
	}
	return items
}

// avecPersonne: the known one-to-one conversation with someone, by messaging
// id or by username. Call with p.mu held.
func (p *Pont) avecPersonne(fbid, pseudo string) *conv {
	var vu *conv
	for _, c := range p.convs {
		if c.Groupe || c.EnDirect || len(c.Membres) != 1 {
			continue
		}
		m := c.Membres[0]
		if (fbid != "" && m.ID == fbid || pseudo != "" && strings.EqualFold(m.Pseudo, pseudo)) && (vu == nil || c.Time > vu.Time) {
			vu = c
		}
	}
	return vu
}

func (t trouve) nomComplet() string {
	if t.nom != "" && t.pseudo != "" {
		return fmt.Sprintf("%s (@%s)", t.nom, t.pseudo)
	}
	return firstOf(t.nom, t.pseudo)
}

func sansArobase(s string) string { return strings.TrimPrefix(strings.TrimSpace(s), "@") }

// ---- Opening ----

// newChat: a « search » result opens: a known conversation, or a person. For
// a person, Threads is asked whether it lets us write to them (like the
// profile's « Message » button), and nothing is created before the first
// message.
func (p *Pont) newChat(cmd Cmd) {
	q := strings.TrimPrefix(strings.TrimSpace(firstOf(cmd.Number, cmd.ID, cmd.Conv, cmd.Text)), "h:")
	p.mu.Lock()
	id := q
	if n := p.nouvelles[q]; n != nil && n.devenue != "" {
		id = n.devenue
	}
	if c := p.convs[id]; c != nil {
		c.Ignoree = false
	}
	connu := p.convDe(id) != nil
	p.mu.Unlock()
	if connu {
		p.emitOuverte(id)
		return
	}
	pk, personne := strings.CutPrefix(q, prefixeNouvelle)
	if !personne {
		if q != "" && strings.Trim(q, "0123456789") != "" { // a name: its results
			p.search(q)
			return
		}
		emitErr("new", errInconnue)
		return
	}
	if err := p.ouvrirPersonne(pk); err != nil {
		log.Warn().Str("err", erreurCourte(err)).Msg("nouvelle conversation")
		emitErr("new", err)
	}
}

func (p *Pont) ouvrirPersonne(pk string) error {
	if pk == "" || strings.Trim(pk, "0123456789") != "" {
		return errInconnue
	}
	cli, gen, err := p.client()
	if err != nil {
		return err
	}
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	defer annule()
	echec := func(err error) error {
		if finDeSession(err) {
			p.sessionPerdue(gen, err)
		}
		return expliquer(err)
	}
	fiche, err := cli.personne(ctx, pk)
	if err != nil {
		return echec(err)
	}
	p.mu.Lock()
	t := p.rech.trouves[pk]
	p.mu.Unlock()
	t.nom, t.pseudo = firstOf(strings.TrimSpace(fiche.Nom), t.nom), firstOf(fiche.Pseudo, t.pseudo)
	t.photo = firstOf(fiche.Photo, t.photo)
	fbid := zeroVide(fiche.Messag)
	if fbid == "" {
		return errors.New(qui(t.pseudo) + " ne peut pas recevoir de messages dans Threads")
	}
	p.mu.Lock()
	moi, c := p.moi[fbid], p.avecPersonne(fbid, "")
	if c != nil {
		c.Ignoree = false
	}
	p.mu.Unlock()
	if moi {
		return errors.New("c'est votre propre compte")
	}
	if c != nil {
		p.emitOuverte(c.ID)
		return nil
	}
	refus, err := cli.refusDe(ctx, fbid)
	switch {
	case err != nil && (finDeSession(err) || limite(err) || ctx.Err() != nil):
		return echec(err)
	case err != nil:
		// Like the website: without an answer, the first message will tell.
		log.Warn().Str("err", erreurCourte(err)).Msg("droit d'écrire inconnu")
	case refus != "":
		return errors.New(texteRefus(refus, t.pseudo))
	}
	id := prefixeNouvelle + pk
	p.mu.Lock()
	if p.gen != gen {
		p.mu.Unlock()
		return errors.New("Threads n'est pas connecté")
	}
	if p.nouvelles[id] == nil {
		p.nouvelles[id] = &nouvelle{fbid: fbid, conv: &conv{ID: id, Preview: "Nouvelle conversation", Time: time.Now().UnixMilli(),
			Membres: []personne{{ID: fbid, Nom: firstOf(t.nom, t.pseudo), Pseudo: t.pseudo, Photo: t.photo}}}}
	}
	p.mu.Unlock()
	p.emitOuverte(id)
	go p.fetchAvatars([]Conversation{{ID: id}})
	return nil
}

func qui(pseudo string) string {
	if pseudo == "" {
		return "Cette personne"
	}
	return "@" + pseudo
}

// texteRefus: why Threads doesn't let us write to someone (the website's
// own cases, BarcelonaMessagesUserIneligibleToMessageToast).
func texteRefus(refus, pseudo string) string {
	switch {
	case strings.Contains(refus, "REACHABILITY_SETTING_CONNECTED_ONLY"):
		return qui(pseudo) + " n'accepte pas vos messages : seulement ceux des comptes que cette personne suit"
	case strings.Contains(refus, "UNCONNECTED_RECIPIENT"):
		return qui(pseudo) + " doit d'abord vous suivre dans Threads (ou vous suivre mutuellement dans Instagram)"
	case strings.Contains(refus, "MESSAGE_REQUEST_LIMIT_REACHED"):
		return "limite de demandes de message atteinte pour aujourd'hui"
	case strings.Contains(refus, "INVITE_MODEL_LIMIT_REACHED"):
		return qui(pseudo) + " doit accepter votre demande avant d'autres messages"
	}
	if pseudo == "" {
		return "Threads ne permet pas d'écrire à cette personne pour l'instant"
	}
	return "Threads ne permet pas d'écrire à @" + pseudo + " pour l'instant"
}

// convDe: a conversation, or one that only exists here. Call with p.mu held.
func (p *Pont) convDe(id string) *conv {
	if n := p.nouvelles[id]; n != nil && n.devenue == "" {
		return n.conv
	}
	return p.convs[id]
}

// emitOuverte: a conversation the interface must open.
func (p *Pont) emitOuverte(id string) {
	p.mu.Lock()
	c := p.convDe(id)
	if c == nil {
		p.mu.Unlock()
		return
	}
	item := c.out()
	p.mu.Unlock()
	emit("conversation", map[string]any{"item": item, "open": true})
}

// ---- The first message ----

// pourEnvoi: the conversation a message really goes to. For one that only
// exists here: the one already known with that person, or a new one, created
// at Threads at this moment. Call with n.envoi held.
func (p *Pont) pourEnvoi(ctx context.Context, cli *client, n *nouvelle) (string, error) {
	p.mu.Lock()
	reel := n.devenue
	if n.fil != nil {
		reel = idFil(n.fil)
	} else if c := p.avecPersonne(n.fbid, ""); reel == "" && c != nil {
		reel = c.ID
	}
	p.mu.Unlock()
	if reel != "" {
		return reel, nil
	}
	f, err := cli.creer(ctx, n.fbid)
	if err != nil {
		return "", err
	}
	p.mu.Lock()
	n.fil = f // kept: a retry of the message creates nothing more
	p.mu.Unlock()
	return idFil(f), nil
}

// livrer: the first message is sent: the conversation that only existed here
// gives way to the real one, which opens.
func (p *Pont) livrer(id, reel string, n *nouvelle) {
	p.mu.Lock()
	if p.nouvelles[id] != n || n.devenue != "" {
		p.mu.Unlock()
		return
	}
	n.devenue = reel
	if n.fil != nil {
		p.appliquerFil(n.fil)
		n.fil = nil
	}
	c := p.convs[reel]
	if c == nil {
		c = &conv{ID: reel}
		p.convs[reel] = c
	}
	if len(c.Membres) == 0 {
		c.Membres = n.conv.Membres
	}
	c.Ignoree = false
	c.Acceptee = c.Acceptee || c.request() // writing to them accepts it
	if c.Time == 0 {
		c.Time = time.Now().UnixMilli()
	}
	p.sale = true
	p.mu.Unlock()
	emit("deleted", map[string]any{"conv": id})
	p.emitOuverte(reel)
	go p.fetchAvatars([]Conversation{{ID: reel}})
}

// supprimer: only a conversation that just exists here can go.
func (p *Pont) supprimer(cmd Cmd) {
	p.mu.Lock()
	n := p.nouvelles[cmd.Conv]
	if n != nil {
		delete(p.nouvelles, cmd.Conv)
	}
	p.mu.Unlock()
	if n == nil {
		emitErr(cmd.Cmd, errors.New("Threads : pas d'archives ni de suppression ici (celles de Jasette s'en chargent)"))
		return
	}
	emit("deleted", map[string]any{"conv": cmd.Conv})
}

// ---- What the bridge asks ----

func drapeaux(v map[string]any, noms map[string]bool) map[string]any {
	for nom, val := range noms {
		v[pv+nom+"relayprovider"] = val
	}
	return v
}

func (c *client) chercher(ctx context.Context, q string) ([]trouve, error) {
	var r struct {
		R *struct {
			Edges []struct {
				Node *struct {
					PK      ident  `json:"pk"`
					Pseudo  string `json:"username"`
					Nom     string `json:"full_name"`
					Photo   string `json:"profile_pic_url"`
					Inscrit *bool  `json:"has_onboarded_to_text_post_app"`
					Lien    *struct {
						Suivi bool `json:"following"`
					} `json:"friendship_status"`
				} `json:"node"`
			} `json:"edges"`
		} `json:"xdt_api__v1__users__search_connection"`
	}
	err := c.lecture(ctx, reqChercher, drapeaux(map[string]any{
		"query": q, "first": maxTrouves, "hide_unconnected_private": false, "is_internal_user": false,
		"should_fetch_fediverse_profiles": false, "should_fetch_friendship_status": true,
		"should_fetch_ig_inactive_on_text_app": false, "should_fetch_location_badge": false,
		"should_fetch_mention_restriction": false,
	}, map[string]bool{"BarcelonaIsInternalUser": false, "BarcelonaIsLoggedIn": true, "BarcelonaIsCrawler": false,
		"BarcelonaHasMiddlemistConsumption": false}), &r)
	if err != nil {
		return nil, err
	}
	if r.R == nil {
		return nil, errors.New("résultats absents de la réponse")
	}
	l := []trouve{}
	for _, e := range r.R.Edges {
		n := e.Node
		if n == nil || zeroVide(n.PK) == "" || n.Pseudo == "" || (n.Inscrit != nil && !*n.Inscrit) {
			continue // not on Threads: no messages there
		}
		l = append(l, trouve{pk: string(n.PK), nom: strings.TrimSpace(n.Nom), pseudo: n.Pseudo, photo: n.Photo,
			suivi: n.Lien != nil && n.Lien.Suivi})
	}
	return l, nil
}

// thFiche: a person's profile card.
type thFiche struct {
	Pseudo string `json:"username"`
	Nom    string `json:"full_name"`
	Photo  string `json:"profile_pic_url"`
	Messag ident  `json:"interop_messaging_user_fbid"` // null: not messageable
}

func (c *client) personne(ctx context.Context, pk string) (*thFiche, error) {
	var r struct {
		U *thFiche `json:"user"`
	}
	err := c.lecture(ctx, reqPersonne, drapeaux(map[string]any{"userID": pk}, map[string]bool{
		"BarcelonaIsInternalUser": false, "BarcelonaIsLoggedIn": true, "BarcelonaHasMessaging": true,
		"BarcelonaMessagesHasLiveChatMessaging": true, "BarcelonaShouldShowFediverseM1Features": false,
		"BarcelonaHasEventBadge": false}), &r)
	if err == nil && r.U == nil {
		err = errors.New("personne introuvable")
	}
	return r.U, err
}

// refusDe: the reason Threads won't let us write to someone; "" when it does.
func (c *client) refusDe(ctx context.Context, fbid string) (string, error) {
	var r struct {
		U *struct {
			M *struct {
				Gris  *string `json:"search_result_grey_out_reason"`
				Motif *string `json:"search_result_toast_option"`
			} `json:"as_micg_interface"`
		} `json:"get_slide_user"`
	}
	if err := c.lecture(ctx, reqDroit, map[string]any{"use_offproxy": false, "user_fbid": fbid}, &r); err != nil {
		return "", err
	}
	if r.U == nil || r.U.M == nil || r.U.M.Gris == nil || r.U.M.Motif == nil {
		return "", nil // the website's own test: both, or it goes ahead
	}
	return firstOf(*r.U.M.Motif, "DEFAULT"), nil
}

// creer: the one-to-one conversation with someone. Nothing reaches them
// before a message does.
func (c *client) creer(ctx context.Context, fbid string) (*thFil, error) {
	var r struct {
		F *thFil `json:"create_slide_1to1_thread"`
	}
	err := c.graphql(ctx, reqCreer, map[string]any{"offline_threading_id": numeroEnvoi(), "recipient_fbid": fbid,
		drapeauChatDirect: true, drapeauQnA: true}, &r)
	if err == nil && (r.F == nil || idFil(r.F) == "") {
		err = errors.New("la conversation n'a pas pu s'ouvrir")
	}
	return r.F, err
}
