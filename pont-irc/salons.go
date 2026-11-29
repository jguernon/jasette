package main

// Channels: membership (JOIN, PART, KICK, NAMES, TOPIC), the directory
// (LIST, cached), joining and leaving (SALONS.md).

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ergochat/irc-go/ircevent"
	"github.com/ergochat/irc-go/ircmsg"
)

// attenteJoin: a JOIN asked by the UI, waiting for the server's answer.
type attenteJoin struct {
	fini     chan erreurSalon // nil error code: joined
	redirige string           // 470: forwarded to this channel (folded)
	nom      string           // the joined channel's name (case kept)
}

// erreurSalon: a refusal with its SALONS.md code.
type erreurSalon struct {
	Code  string
	Texte string
}

func (e erreurSalon) Error() string { return e.Texte }

// Join refusals: numeric → code and French text.
var refusJoin = map[string]erreurSalon{
	"403": {"introuvable", "Ce salon n'existe pas."},
	"479": {"introuvable", "Nom de salon refusé par le réseau."},
	"405": {"limite", "Vous êtes déjà dans trop de salons sur ce réseau."},
	"471": {"complet", "Ce salon est complet."},
	"473": {"sur_invitation", "Ce salon est sur invitation seulement."},
	"474": {"banni", "Vous êtes banni de ce salon."},
	"475": {"cle_requise", "Ce salon demande une clé (mot de passe)."},
	"477": {"inscription_requise", "Ce salon exige un pseudo enregistré (compte SASL / NickServ)."},
	"489": {"refuse", "Ce salon n'accepte que les connexions sécurisées (TLS)."},
	"520": {"refuse", "Ce salon vous est fermé."},
}

func (r *reseau) installerSalons(conn *ircevent.Connection) {
	conn.AddCallback("JOIN", r.surJoin)
	conn.AddCallback("PART", func(e ircmsg.Message) { r.surDepart(e, "") })
	conn.AddCallback("KICK", r.surKick)
	conn.AddCallback("QUIT", r.surQuit)
	conn.AddCallback("NICK", r.surNick)
	conn.AddCallback("TOPIC", r.surTopic)
	conn.AddCallback("332", r.surTopic) // RPL_TOPIC
	conn.AddCallback("353", r.surNames) // RPL_NAMREPLY
	conn.AddCallback("321", func(ircmsg.Message) {})
	conn.AddCallback("322", r.surList)    // RPL_LIST
	conn.AddCallback("323", r.surListFin) // RPL_LISTEND
	conn.AddCallback("470", r.surRedirection)
	for num := range refusJoin {
		num := num
		conn.AddCallback(num, func(e ircmsg.Message) { r.surRefusJoin(num, e) })
	}
}

func (r *reseau) estMoi(nick string) bool { // call with p.mu held
	return r.nick != "" && r.plier(nick) == r.plier(r.nick)
}

func (r *reseau) surJoin(e ircmsg.Message) {
	if len(e.Params) < 1 {
		return
	}
	p := r.p
	nom := e.Params[0]
	p.mu.Lock()
	cle := r.plier(nom)
	if !r.estMoi(e.Nick()) {
		if c := p.convs[r.convID(nom)]; c != nil {
			c.membres[r.plier(e.Nick())] = e.Nick()
		}
		p.mu.Unlock()
		return
	}
	c := p.convPour(r, nom, true)
	c.Nom = nom
	c.rejoint, c.horsSalon = true, false
	c.membres = map[string]string{}
	if c.Dernier == 0 {
		c.Dernier = time.Now().UnixMilli()
	}
	att := r.joins[cle]
	if att == nil {
		for _, a := range r.joins {
			if a.redirige == cle {
				att = a
			}
		}
	}
	// A channel joined from elsewhere (bouncer, forward) is kept too.
	if !r.salonConnu(nom) {
		r.conf.Salons = append(r.conf.Salons, salonConf{Nom: nom})
		go p.sauverReseaux()
	}
	id := c.ID
	p.mu.Unlock()
	if att != nil {
		att.nom = nom
		select {
		case att.fini <- erreurSalon{}:
		default:
		}
		return // rejoindreSalon emits the conversation
	}
	p.emitConv(id, false)
}

func (r *reseau) salonConnu(nom string) bool { // call with p.mu held
	for _, s := range r.conf.Salons {
		if r.plier(s.Nom) == r.plier(nom) {
			return true
		}
	}
	return false
}

func (r *reseau) surDepart(e ircmsg.Message, _ string) {
	if len(e.Params) < 1 {
		return
	}
	p := r.p
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.convs[r.convID(e.Params[0])]
	if c == nil {
		return
	}
	if r.estMoi(e.Nick()) {
		c.rejoint = false
		return
	}
	delete(c.membres, r.plier(e.Nick()))
}

// surKick: someone leaves by force; when it is me, an admin message and
// the channel becomes read-only (not rejoined automatically).
func (r *reseau) surKick(e ircmsg.Message) {
	if len(e.Params) < 2 {
		return
	}
	p := r.p
	p.mu.Lock()
	c := p.convs[r.convID(e.Params[0])]
	if c == nil {
		p.mu.Unlock()
		return
	}
	if !r.estMoi(e.Params[1]) {
		delete(c.membres, r.plier(e.Params[1]))
		p.mu.Unlock()
		return
	}
	c.rejoint, c.horsSalon = false, true
	r.oublierSalon(e.Params[0])
	raison := ""
	if len(e.Params) > 2 && e.Params[2] != "" && e.Params[2] != e.Nick() {
		raison = " (" + texteNet(e.Params[2]) + ")"
	}
	m := Message{ID: p.nouvelID(), Conv: c.ID, Text: e.Nick() + " vous a expulsé de " + c.Nom + raison,
		Time: heureTag(e.GetTag("time")), Kind: "admin", Sender: e.Nick()}
	p.garder(m)
	noterDernier(c, m)
	p.sale = true
	id := c.ID
	p.mu.Unlock()
	go p.sauverReseaux()
	p.journaliser(m)
	emit("message", map[string]any{"item": m})
	p.emitConv(id, false)
}

// oublierSalon: no longer rejoined at connection. Call with p.mu held.
func (r *reseau) oublierSalon(nom string) {
	l := r.conf.Salons[:0]
	for _, s := range r.conf.Salons {
		if r.plier(s.Nom) != r.plier(nom) {
			l = append(l, s)
		}
	}
	r.conf.Salons = l
}

func (r *reseau) surQuit(e ircmsg.Message) {
	p := r.p
	p.mu.Lock()
	defer p.mu.Unlock()
	cle := r.plier(e.Nick())
	for _, c := range p.convs {
		if c.reseau == r.conf.ID && c.canal {
			delete(c.membres, cle)
		}
	}
}

func (r *reseau) surNick(e ircmsg.Message) {
	if len(e.Params) < 1 {
		return
	}
	p := r.p
	p.mu.Lock()
	ancien, nouveau := r.plier(e.Nick()), e.Params[0]
	moi := ancien == r.plier(r.nick)
	if moi {
		r.nick = nouveau
	}
	for _, c := range p.convs {
		if c.reseau != r.conf.ID || !c.canal {
			continue
		}
		if _, ok := c.membres[ancien]; ok {
			delete(c.membres, ancien)
			c.membres[r.plier(nouveau)] = nouveau
		}
	}
	p.mu.Unlock()
	if moi {
		p.emitReseaux()
	}
}

// surTopic: TOPIC (a change, with an admin message) or 332 (on join).
func (r *reseau) surTopic(e ircmsg.Message) {
	var canal, sujet string
	change := e.Command == "TOPIC"
	switch {
	case change && len(e.Params) >= 2:
		canal, sujet = e.Params[0], e.Params[1]
	case !change && len(e.Params) >= 3:
		canal, sujet = e.Params[1], e.Params[2]
	default:
		return
	}
	p := r.p
	p.mu.Lock()
	c := p.convs[r.convID(canal)]
	if c == nil {
		p.mu.Unlock()
		return
	}
	c.Sujet = shorten(texteNet(sujet), 300)
	p.sale = true
	id := c.ID
	var m Message
	if change {
		m = Message{ID: firstOf(tagValeur(e, "msgid"), p.nouvelID()), Conv: id, Kind: "admin", Sender: e.Nick(),
			Text: e.Nick() + " a changé le sujet : " + c.Sujet, Time: heureTag(e.GetTag("time"))}
		if p.retrouver(id, m.ID) != nil {
			change = false
		} else {
			p.garder(m)
		}
	}
	p.mu.Unlock()
	if change {
		p.journaliser(m)
		emit("message", map[string]any{"item": m})
	}
	p.emitConv(id, false)
}

func tagValeur(e ircmsg.Message, nom string) string {
	_, v := e.GetTag(nom)
	return v
}

// surNames: "353 me = #chan :@op +voice nick" (multi-prefix: several
// prefixes per nick).
func (r *reseau) surNames(e ircmsg.Message) {
	if len(e.Params) < 4 {
		return
	}
	p := r.p
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.convs[r.convID(e.Params[2])]
	if c == nil {
		return
	}
	prefixes := "~&@%+"
	if v := r.isupport["PREFIX"]; strings.Contains(v, ")") {
		prefixes = v[strings.Index(v, ")")+1:]
	}
	for _, n := range strings.Fields(e.Params[3]) {
		n = strings.TrimLeft(n, prefixes)
		if i := strings.IndexByte(n, '!'); i > 0 { // userhost-in-names
			n = n[:i]
		}
		if n != "" {
			c.membres[r.plier(n)] = n
		}
	}
}

// membres: the nicks of a channel ({"cmd":"membres","conv":…}).
func (p *Pont) membres(conv string) {
	p.mu.Lock()
	c := p.convs[conv]
	l := []string{}
	if c != nil {
		for _, n := range c.membres {
			l = append(l, n)
		}
	}
	p.mu.Unlock()
	sort.Slice(l, func(i, j int) bool { return strings.ToLower(l[i]) < strings.ToLower(l[j]) })
	emit("membres", map[string]any{"conv": conv, "items": l})
}

// ---- Join refusals ----

func (r *reseau) surRefusJoin(num string, e ircmsg.Message) {
	if len(e.Params) < 2 {
		return
	}
	p := r.p
	p.mu.Lock()
	att := r.joins[r.plier(e.Params[1])]
	p.mu.Unlock()
	if att == nil {
		if num != "405" {
			log.Info().Str("reseau", r.conf.ID).Str("salon", e.Params[1]).Str("num", num).Msg("JOIN refusé")
		}
		return
	}
	err := refusJoin[num]
	if len(e.Params) > 2 && num == "520" {
		err.Texte = texteNet(e.Params[len(e.Params)-1])
	}
	select {
	case att.fini <- err:
	default:
	}
}

// surRedirection: "470 me #from #to :Forwarding": the JOIN that follows
// is for #to.
func (r *reseau) surRedirection(e ircmsg.Message) {
	if len(e.Params) < 3 {
		return
	}
	p := r.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if att := r.joins[r.plier(e.Params[1])]; att != nil {
		att.redirige = r.plier(e.Params[2])
	}
}

// ---- Directory: LIST ----

type itemSalon struct {
	ID         string `json:"id"`
	Nom        string `json:"name"`
	Sujet      string `json:"topic,omitempty"`
	Membres    int    `json:"members"`
	Rejoint    bool   `json:"joined"`
	Kind       string `json:"kind"`
	Parent     string `json:"parent"`
	ParentName string `json:"parent_name"`
}

type cacheListe struct {
	items   []itemSalon
	quand   time.Time
	partiel bool
}

type listeEnCours struct {
	items []itemSalon
	fin   chan struct{}
}

const (
	dureeCacheListe = 10 * time.Minute
	attenteListe    = 60 * time.Second
)

func (r *reseau) surList(e ircmsg.Message) {
	if len(e.Params) < 3 {
		return
	}
	p := r.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if r.liste == nil {
		return
	}
	n, err := strconv.Atoi(e.Params[2])
	if err != nil {
		n = -1
	}
	sujet := ""
	if len(e.Params) > 3 {
		sujet = sujetListe(e.Params[3])
	}
	nom := e.Params[1]
	if nom == "*" { // a secret channel hidden by the server
		return
	}
	r.liste.items = append(r.liste.items, itemSalon{ID: r.convID(nom), Nom: nom, Sujet: sujet, Membres: n})
}

func (r *reseau) surListFin(ircmsg.Message) {
	p := r.p
	p.mu.Lock()
	l := r.liste
	p.mu.Unlock()
	if l != nil {
		select {
		case <-l.fin:
		default:
			close(l.fin)
		}
	}
}

// lister: the channels of a query, from the cache or through one LIST.
// One LIST at a time per network; the full list at most every 10 min.
func (r *reseau) lister(requete string) ([]itemSalon, bool, error) {
	r.listMu.Lock()
	defer r.listMu.Unlock()
	p := r.p
	p.mu.Lock()
	elist := strings.ToUpper(r.isupport["ELIST"])
	masque := requete != "" && strings.Contains(elist, "M") && !strings.ContainsAny(requete, ", ")
	cle := ""
	if masque {
		// A fresh full list answers every query without a new LIST.
		if c := r.cache[""]; c != nil && time.Since(c.quand) < dureeCacheListe {
			masque = false
		} else {
			cle = plier(requete)
		}
	}
	if c := r.cache[cle]; c != nil && time.Since(c.quand) < dureeCacheListe {
		items, partiel := c.items, c.partiel
		p.mu.Unlock()
		return items, partiel, nil
	}
	if r.etat != "connecte" {
		p.mu.Unlock()
		return nil, false, erreurSalon{"non_connecte", r.conf.Nom + " n'est pas connecté."}
	}
	en := &listeEnCours{fin: make(chan struct{})}
	r.liste = en
	p.mu.Unlock()

	var params []string
	switch {
	case masque:
		params = []string{"*" + requete + "*"}
	case strings.Contains(elist, "U"):
		params = []string{">2"} // without near-empty channels
	}
	err := r.envoyer(nil, "LIST", params...)
	partiel := false
	if err == nil {
		select {
		case <-en.fin:
		case <-time.After(attenteListe):
			partiel = true
		case <-p.ctx.Done():
			partiel = true
		}
	}
	p.mu.Lock()
	r.liste = nil
	items := en.items
	if err == nil {
		sort.SliceStable(items, func(i, j int) bool { return items[i].Membres > items[j].Membres })
		r.cache[cle] = &cacheListe{items: items, quand: time.Now(), partiel: partiel}
	}
	p.mu.Unlock()
	if err != nil {
		return nil, false, erreurSalon{"non_connecte", err.Error()}
	}
	return items, partiel, nil
}

// ---- SALONS.md commands ----

func (p *Pont) serveursSalons(req string) {
	type item struct {
		ID        string `json:"id"`
		Nom       string `json:"name"`
		Defaut    bool   `json:"default,omitempty"`
		Connected bool   `json:"connected"`
	}
	items := []item{}
	defaut := p.reseauParDefaut("")
	p.mu.Lock()
	for _, id := range p.ordre {
		if r := p.reseaux[id]; r != nil {
			items = append(items, item{ID: id, Nom: r.conf.Nom, Defaut: r == defaut, Connected: r.etat == "connecte"})
		}
	}
	p.mu.Unlock()
	emit("serveurs_salons", map[string]any{"req": req, "items": items})
}

func erreurSalonDe(err error) erreurSalon {
	var es erreurSalon
	if errors.As(err, &es) {
		return es
	}
	return erreurSalon{"refuse", err.Error()}
}

func emitErreurSalon(where, req, id string, err error) {
	es := erreurSalonDe(err)
	f := map[string]any{"where": where, "code": es.Code, "text": es.Texte}
	if req != "" {
		f["req"] = req
	}
	if id != "" {
		f["id"] = id
	}
	emit("error", f)
}

func (p *Pont) chercherSalons(cmd Cmd) {
	r := p.reseauParDefaut(cmd.Server)
	if r == nil {
		emitErreurSalon("chercher_salons", cmd.Req, "", erreurSalon{"non_connecte", "Aucun réseau IRC."})
		return
	}
	requete := strings.TrimSpace(cmd.Text)
	requete = strings.TrimLeft(requete, "#")
	items, partiel, err := r.lister(requete)
	if err != nil {
		emitErreurSalon("chercher_salons", cmd.Req, "", err)
		return
	}
	q := plier(requete)
	var trouves []itemSalon
	p.mu.Lock()
	for _, it := range items {
		if q != "" && !strings.Contains(plier(it.Nom), q) && !strings.Contains(plier(it.Sujet), q) {
			continue
		}
		it.Kind, it.Parent, it.ParentName = "irc_channel", "n:"+r.conf.ID, r.conf.Nom
		if c := p.convs[it.ID]; c != nil && c.rejoint {
			it.Rejoint = true
		}
		trouves = append(trouves, it)
	}
	p.mu.Unlock()
	limite := int(cmd.Limit)
	if limite <= 0 {
		limite = 50
	}
	limite = min(limite, 200)
	debut, _ := strconv.Atoi(cmd.Cursor)
	debut = max(0, min(debut, len(trouves)))
	fin := min(len(trouves), debut+limite)
	suivant := ""
	if fin < len(trouves) {
		suivant = strconv.Itoa(fin)
	}
	page := trouves[debut:fin]
	if page == nil {
		page = []itemSalon{}
	}
	emit("salons", map[string]any{
		"req": cmd.Req, "query": cmd.Text, "server": r.conf.ID, "items": page,
		"next": suivant, "total": len(trouves), "partial": partiel,
	})
}

// rejoindreSalon: JOIN, and wait (30 s at most) for the server's answer.
func (p *Pont) rejoindreSalon(cmd Cmd) {
	demande := firstOf(cmd.ID, cmd.Name)
	reseauID, nom := cmd.Server, strings.TrimSpace(firstOf(cmd.Name, cmd.ID))
	if cmd.ID != "" {
		if i := strings.IndexByte(cmd.ID, '/'); i > 0 {
			reseauID, nom = cmd.ID[:i], cmd.ID[i+1:]
		}
	}
	r := p.reseauParDefaut(reseauID)
	if r == nil {
		emitErreurSalon("rejoindre_salon", cmd.Req, demande, erreurSalon{"non_connecte", "Aucun réseau IRC."})
		return
	}
	p.mu.Lock()
	if nom != "" && !r.estCanal(nom) {
		nom = "#" + nom
	}
	if nom == "" || len(nom) > 50 || strings.ContainsAny(nom, " ,\x07") {
		p.mu.Unlock()
		emitErreurSalon("rejoindre_salon", cmd.Req, demande, erreurSalon{"introuvable", fmt.Sprintf("Nom de salon invalide : %q", nom)})
		return
	}
	cle := r.plier(nom)
	if c := p.convs[r.convID(nom)]; c != nil && c.rejoint {
		id := c.ID
		p.mu.Unlock()
		p.emitConv(id, true)
		emit("salon_rejoint", map[string]any{"req": cmd.Req, "conv": id, "id": demande})
		return
	}
	if r.etat != "connecte" {
		p.mu.Unlock()
		emitErreurSalon("rejoindre_salon", cmd.Req, demande, erreurSalon{"non_connecte", r.conf.Nom + " n'est pas connecté."})
		return
	}
	att := &attenteJoin{fini: make(chan erreurSalon, 1)}
	r.joins[cle] = att
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		if r.joins[cle] == att {
			delete(r.joins, cle)
		}
		p.mu.Unlock()
	}()
	params := []string{nom}
	if cmd.Password != "" {
		params = append(params, cmd.Password)
	}
	if err := r.envoyer(nil, "JOIN", params...); err != nil {
		emitErreurSalon("rejoindre_salon", cmd.Req, demande, erreurSalon{"non_connecte", err.Error()})
		return
	}
	var res erreurSalon
	select {
	case res = <-att.fini:
	case <-time.After(30 * time.Second):
		res = erreurSalon{"refuse", "Le réseau n'a pas répondu à la demande."}
	case <-p.ctx.Done():
		return
	}
	if res.Code != "" {
		emitErreurSalon("rejoindre_salon", cmd.Req, demande, res)
		return
	}
	p.mu.Lock()
	rejoint := firstOf(att.nom, nom)
	if cmd.Password != "" {
		for i := range r.conf.Salons {
			if r.plier(r.conf.Salons[i].Nom) == r.plier(rejoint) {
				r.conf.Salons[i].Cle = cmd.Password
			}
		}
	}
	id := r.convID(rejoint)
	p.mu.Unlock()
	p.sauverReseaux()
	p.emitConv(id, true)
	emit("salon_rejoint", map[string]any{"req": cmd.Req, "conv": id, "id": demande})
}

// quitterSalon: PART (no message), no longer rejoined, its log erased.
func (p *Pont) quitterSalon(cmd Cmd) {
	conv := firstOf(cmd.Conv, cmd.ID)
	r := p.reseauDe(conv)
	p.mu.Lock()
	c := p.convs[conv]
	if r == nil || c == nil || !c.canal {
		p.mu.Unlock()
		emitErreurSalon("quitter_salon", cmd.Req, conv, erreurSalon{"introuvable", "Salon inconnu."})
		return
	}
	nom, dedans := c.Nom, c.rejoint && r.etat == "connecte"
	r.oublierSalon(nom)
	p.mu.Unlock()
	if dedans {
		if err := r.envoyer(nil, "PART", nom); err != nil {
			log.Warn().Str("err", err.Error()).Msg("PART")
		}
	}
	p.sauverReseaux()
	p.oublierConv(conv)
	emit("deleted", map[string]any{"conv": conv})
	emit("salon_quitte", map[string]any{"req": cmd.Req, "conv": conv})
}
