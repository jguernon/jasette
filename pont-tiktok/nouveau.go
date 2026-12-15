package main

// Writing to someone there is no conversation with yet. Read in tiktok.com's
// own public scripts (December 2026):
//   - the people offered are those of the website's share window: the accounts
//     I follow, mutual follows (« amis ») among them;
//   - a conversation is created at TikTok only when its first message leaves,
//     as the website does. Until then it is « nouveau:<person id> », here only.
//
// Searching all of TikTok is not offered: the server answers nothing to that
// request unless it is signed, and this bridge signs nothing.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	prefixeNouvelle = "nouveau:"

	contactsParPage = 30 // what the website asks for
	contactsPages   = 10 // per session: 300 people at most
	contactsFrais   = 5 * time.Minute
	contactsAssez   = 8 // what the interface shows: no need to read further
	maxResultats    = 30
	pauseRecherche  = 400 * time.Millisecond
	// An unused new conversation leaves the list after this.
	dureeNouvelle = time.Hour
)

// contact: someone I follow.
type contact struct {
	personne
	ami bool // mutual follow
}

// contacts: what was read of the list, kept for the session.
type contacts struct {
	gens    []contact
	curseur string // the next page
	pages   int
	fini    bool
	tete    time.Time // last reading of the first page
	refus   time.Time // TikTok refused: not before contactsFrais
}

// texteOuNombre: an id or a cursor, quoted or not, without losing digits.
type texteOuNombre string

func (t *texteOuNombre) UnmarshalJSON(b []byte) error {
	*t = texteOuNombre(strings.Trim(string(b), `"`))
	if *t == "null" {
		*t = ""
	}
	return nil
}

// abonnements: a page of the accounts I follow, newest first; « » as the next
// cursor at the end.
func (c *client) abonnements(ctx context.Context, curseur string) ([]contact, string, error) {
	q := url.Values{
		"aid": {"1988"}, "source": {"web"}, "with_fstatus": {"1"}, "device_platform": {"webapp_pc"},
		"count": {strconv.Itoa(contactsParPage)}, "max_time": {firstOf(curseur, "0")}, "min_time": {"0"},
	}
	b, err := c.requete(ctx, http.MethodGet, c.web+"/api/im/spotlight/relation/?"+q.Encode(), "application/json", nil)
	if err != nil {
		return nil, "", err
	}
	type images struct {
		URLs []string `json:"url_list"`
	}
	var r struct {
		Code   *int          `json:"status_code"`
		Suite  texteOuNombre `json:"max_time"`
		Encore any           `json:"has_more"` // true, or 1
		Gens   []struct {
			ID     texteOuNombre `json:"uid"`
			Pseudo string        `json:"unique_id"`
			Nom    string        `json:"nickname"`
			Suivi  int           `json:"follow_status"`
			Bloque bool          `json:"is_block"`
			Moyen  images        `json:"avatar_medium"`
			Petit  images        `json:"avatar_thumb"`
		} `json:"followings"`
	}
	// An empty answer is how the website's server refuses: an error, not an
	// empty list.
	if json.Unmarshal(b, &r) != nil || r.Code == nil {
		return nil, "", errors.New("liste des abonnements illisible")
	}
	if *r.Code != 0 {
		return nil, "", &errStatut{0, uint64(max(0, *r.Code))}
	}
	var l []contact
	for _, g := range r.Gens {
		id := string(g.ID)
		if !formeNumeros.MatchString(id) || id == "0" || id == c.moi || g.Bloque {
			continue
		}
		ct := contact{personne{ID: id, Nom: firstOf(strings.TrimSpace(g.Nom), g.Pseudo), Pseudo: g.Pseudo}, g.Suivi == 2}
		for _, i := range []images{g.Moyen, g.Petit} {
			if ct.Photo == "" && len(i.URLs) > 0 {
				ct.Photo = i.URLs[0]
			}
		}
		l = append(l, ct)
	}
	suite := ""
	if r.Encore == true || r.Encore == 1.0 {
		suite = string(r.Suite)
	}
	if suite == "0" || suite == curseur {
		suite = ""
	}
	return l, suite, nil
}

// creer: the one-on-one conversation with this person (the existing one, if
// there is one). Only just before a message the user is sending.
func (c *client) creer(ctx context.Context, qui string) (infoConv, error) {
	r, err := c.appeler(ctx, ordre{chemin: "/v2/conversation/create", typ: 609, sous: 10010},
		ecrit{}.u(1, 1).u(2, nombre(qui)).u(2, nombre(c.moi)))
	if err != nil {
		return infoConv{}, err
	}
	if s := r.u(5); s != 0 {
		return infoConv{}, refusPrecis(609, s, r.u(2), r.s(3))
	}
	ic := lireConv(r.m(1))
	// The message follows: never towards anyone else.
	if ic.Groupe || ic.Court == 0 || autre(ic.ID, c.moi) != qui {
		return infoConv{}, errors.New("conversation non créée (réponse inattendue)")
	}
	return ic, nil
}

// refusPrecis: the most precise code of a refusal. TikTok gives its reason in
// a short JSON text (« status_code »), next to more general numbers.
func refusPrecis(commande int, statut, code uint64, detail string) error {
	var d struct {
		Code texteOuNombre `json:"status_code"`
	}
	_ = json.Unmarshal([]byte(detail), &d)
	return &errStatut{commande, firstNon0(nombre(string(d.Code)), code, statut)}
}

// raisonRefus: the refusals whose name the website's scripts give.
func raisonRefus(code uint64) string {
	switch code {
	case 7281, 7282:
		return "cette personne n'accepte que les messages de ses amis TikTok (abonnement mutuel)"
	case 7283:
		return "cette personne n'accepte aucun message"
	case 7284:
		return "vos réglages TikTok n'autorisent aucun message"
	case 7170:
		return "TikTok a bloqué ce message"
	case 7179, 7195:
		return "TikTok refuse le contenu de ce message"
	case 7175, 7180, 7193:
		return "TikTok limite les envois pour l'instant : réessayez plus tard"
	case 7289:
		return "TikTok a suspendu les messages de votre compte"
	case 7290, 7291:
		return "le compte de cette personne est suspendu"
	case 7393:
		return "votre compte est trop jeune pour les messages"
	case 7394:
		return "cette personne est trop jeune pour recevoir des messages"
	}
	return ""
}

// ---- Search ----

type trouvee struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Avatar string `json:"avatar,omitempty"`
}

func (pe personne) affiche() string {
	if pe.Nom != "" && pe.Pseudo != "" && pe.Nom != pe.Pseudo {
		return pe.Nom + " (@" + pe.Pseudo + ")"
	}
	return firstOf(pe.Nom, pe.Pseudo)
}

// resultats: the known conversations first, then my friends, then the other
// accounts I follow. Also says how many of those people matched.
func (p *Pont) resultats(q string) ([]trouvee, int) {
	items := []trouvee{}
	lq := strings.TrimPrefix(plier(strings.TrimSpace(q)), "@")
	if lq == "" {
		return items, 0
	}
	correspond := func(s string) bool { return strings.Contains(plier(s), lq) }
	p.mu.Lock()
	defer p.mu.Unlock()
	avec := map[string]bool{}
	for _, c := range p.triees() {
		qui := autre(c.ID, p.me)
		pe := p.gens[qui]
		avec[qui] = true
		if len(items) >= maxResultats {
			continue
		}
		if nom := p.nomConv(c); correspond(nom) {
			items = append(items, trouvee{ID: c.ID, Name: nom})
		} else if pe.ID != "" && correspond(pe.Pseudo) {
			// Found by the @name only: the interface, which looks for its own
			// conversations by name, shows it as a person (« new » opens it).
			items = append(items, trouvee{ID: pe.ID, Name: pe.affiche(), Avatar: pe.Photo})
		}
	}
	gens := 0
	for _, amis := range []bool{true, false} {
		for _, ct := range p.contacts.gens {
			if ct.ami != amis || avec[ct.ID] || !(correspond(ct.Nom) || correspond(ct.Pseudo)) {
				continue
			}
			gens++
			if len(items) < maxResultats {
				items = append(items, trouvee{ID: ct.ID, Name: ct.affiche(), Avatar: ct.Photo})
			}
		}
	}
	return items, gens
}

// search: what is known, right away; then the accounts I follow, read a page
// at a time and only as far as needed. The interface asks at each letter: only
// the last search goes to TikTok, after a short pause, and what was read is
// kept. (Each « search » event replaces the previous one's results.)
func (p *Pont) search(q string) {
	p.mu.Lock()
	p.recherche++
	numero := p.recherche
	p.mu.Unlock()
	items, gens := p.resultats(q)
	dire := func() { emit("search", map[string]any{"query": q, "items": items}) }
	dire()
	if utf8.RuneCountInString(strings.TrimPrefix(strings.TrimSpace(q), "@")) < 2 {
		return
	}
	cli, gen, err := p.client()
	if err != nil {
		return
	}
	select {
	case <-p.ctx.Done():
		return
	case <-time.After(p.pause):
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	p.lecture.Lock()
	defer p.lecture.Unlock()
	for {
		p.mu.Lock()
		perime := p.recherche != numero || p.gen != gen
		p.mu.Unlock()
		if perime {
			return
		}
		lu, err := p.lireContacts(ctx, gen, cli, gens < contactsAssez)
		if err != nil {
			log.Info().Str("err", err.Error()).Msg("abonnements : non lus")
			if !p.echouer(ctx, gen, cli, err) {
				emitErr("search", errors.New("TikTok ne donne pas la liste de vos amis pour l'instant : seules les conversations connues sont cherchées"))
			}
			return
		}
		if !lu {
			return
		}
		suite, n := p.resultats(q)
		if gens = n; !slices.Equal(items, suite) {
			items = suite
			dire()
		}
	}
}

// lireContacts: one page of the accounts I follow, if it is worth asking: the
// first one when it is old (someone newly followed is there), the next one
// when more people are wanted. False: nothing to read. Call with p.lecture held.
func (p *Pont) lireContacts(ctx context.Context, gen int, cli *client, plus bool) (bool, error) {
	p.mu.Lock()
	k := p.contacts
	p.mu.Unlock()
	tete := time.Since(k.tete) > contactsFrais
	if time.Since(k.refus) < contactsFrais || !(tete || (plus && !k.fini && k.pages < contactsPages)) {
		return false, nil
	}
	curseur := k.curseur
	if tete {
		curseur = ""
	}
	l, suite, err := cli.abonnements(ctx, curseur)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gen != gen {
		return false, nil
	}
	if err != nil {
		p.contacts.refus = time.Now()
		return false, err
	}
	for i, ct := range l {
		j := slices.IndexFunc(p.contacts.gens, func(x contact) bool { return x.ID == ct.ID })
		switch {
		case j >= 0:
			p.contacts.gens[j] = ct
		case tete:
			p.contacts.gens = slices.Insert(p.contacts.gens, min(i, len(p.contacts.gens)), ct)
		default:
			p.contacts.gens = append(p.contacts.gens, ct)
		}
	}
	if tete {
		p.contacts.tete = time.Now()
	}
	if !tete || k.pages == 0 {
		p.contacts.curseur, p.contacts.fini = suite, suite == ""
		p.contacts.pages++
	}
	return true, nil
}

// ---- A new conversation ----

// convAvec: the one-on-one conversation with this person, or nil. Call with
// p.mu held.
func (p *Pont) convAvec(qui string) *conv {
	var trouve *conv
	for id, c := range p.convs {
		if autre(id, p.me) == qui && (trouve == nil || c.Time > trouve.Time) {
			trouve = c
		}
	}
	return trouve
}

// newChat: a « search » result opens, a conversation or a person. Nothing is
// created at TikTok before the first message.
func (p *Pont) newChat(cmd Cmd) {
	id := strings.TrimPrefix(strings.TrimSpace(firstOf(cmd.Number, cmd.ID, cmd.Conv, cmd.Text)), "o:")
	qui := strings.TrimPrefix(id, prefixeNouvelle)
	ouvrir := func() bool {
		p.mu.Lock()
		c := p.convs[id]
		if c == nil {
			c = p.convAvec(qui)
		}
		if c == nil || c.Time == 0 {
			p.mu.Unlock()
			return false
		}
		item := p.out(c)
		p.mu.Unlock()
		emit("conversation", map[string]any{"item": item, "open": true})
		return true
	}
	if ouvrir() {
		return
	}
	if !formeNumeros.MatchString(qui) || qui == "0" {
		emitErr("new", errors.New("TikTok : choisissez la personne dans les résultats (vos amis et les comptes que vous suivez)"))
		return
	}
	cli, gen, err := p.client()
	if err != nil {
		emitErr("new", err)
		return
	}
	if qui == cli.moi {
		emitErr("new", errors.New("TikTok : impossible de s'écrire à soi-même"))
		return
	}
	p.mu.Lock()
	if i := slices.IndexFunc(p.contacts.gens, func(x contact) bool { return x.ID == qui }); i >= 0 {
		p.gens[qui] = p.contacts.gens[i].personne
	}
	_, connu := p.gens[qui]
	p.mu.Unlock()
	if !connu { // the bridge restarted since the search
		ctx, annule := context.WithTimeout(p.ctx, 20*time.Second)
		defer annule()
		p.chargerGens(ctx, gen, cli, []string{qui})
	}
	nid := prefixeNouvelle + qui
	p.mu.Lock()
	pe, connu := p.gens[qui]
	if !connu || p.gen != gen {
		p.mu.Unlock()
		emitErr("new", errors.New("TikTok : personne introuvable"))
		return
	}
	p.nouvelles[nid] = time.Now()
	item := p.outNouvelle(nid)
	p.mu.Unlock()
	emit("conversation", map[string]any{"item": item, "open": true})
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	p.annoncerPhoto(ctx, nid, pe.Photo, "avatar", map[string]any{"conv": nid})
}

// outNouvelle: call with p.mu held.
func (p *Pont) outNouvelle(nid string) Conversation {
	nom := firstOf(p.nomDe(strings.TrimPrefix(nid, prefixeNouvelle)), "Conversation TikTok")
	return Conversation{ID: nid, Name: nom, Time: p.nouvelles[nid].UnixMilli(), Members: []string{nom}}
}

// outNouvelles: the ones still waiting for their first message, newest first.
// Call with p.mu held.
func (p *Pont) outNouvelles() []Conversation {
	var l []Conversation
	for nid, quand := range p.nouvelles {
		if time.Since(quand) > dureeNouvelle {
			delete(p.nouvelles, nid)
			continue
		}
		l = append(l, p.outNouvelle(nid))
	}
	slices.SortFunc(l, func(a, b Conversation) int { return int(b.Time - a.Time) })
	return l
}

// commencer: the real conversation behind « nouveau:<person> », created at
// TikTok if needed, for the message the user is sending.
func (p *Pont) commencer(ctx context.Context, gen int, cli *client, nid string) (string, error) {
	qui := strings.TrimPrefix(nid, prefixeNouvelle)
	if !formeNumeros.MatchString(qui) || qui == "0" || qui == cli.moi {
		return "", errors.New("conversation TikTok inconnue")
	}
	// Two messages in a row: a single creation.
	p.creation.Lock()
	defer p.creation.Unlock()
	p.mu.Lock()
	if c := p.convAvec(qui); c != nil && c.Court != 0 {
		defer p.mu.Unlock()
		return c.ID, nil
	}
	p.mu.Unlock()
	ic, err := cli.creer(ctx, qui)
	if err != nil {
		return "", err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gen != gen {
		return "", errors.New("la session a changé")
	}
	return p.appliquerInfo(ic).ID, nil
}

// remplacerNouvelle: the first message left, the real conversation takes over
// on screen.
func (p *Pont) remplacerNouvelle(nid, id string) {
	p.mu.Lock()
	_, attendue := p.nouvelles[nid]
	delete(p.nouvelles, nid)
	c := p.convs[id]
	if !attendue || c == nil {
		p.mu.Unlock()
		return
	}
	item := p.out(c)
	p.mu.Unlock()
	emit("deleted", map[string]any{"conv": nid})
	emit("conversation", map[string]any{"item": item, "open": true})
	go p.avatarsDe([]string{id})
}
