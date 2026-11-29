package main

// Group chats (XEP-0045): joining, leaving, bookmarks (XEP-0402, or
// XEP-0048 private storage) and the directory (pont-irc/SALONS.md):
// disco#items on the MUC services (XEP-0030, RSM paging XEP-0059),
// filtered here, disco#info only for the rooms of the page shown.

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"mellium.im/xmpp/jid"
)

var errSalonCree = errors.New("salon inexistant")

// erreurSalon: a refusal with its SALONS.md code.
type erreurSalon struct {
	code  string
	texte string
}

func (e *erreurSalon) Error() string { return e.texte }

// codeErreurSalon: a join error in SALONS.md terms.
func codeErreurSalon(err error) *erreurSalon {
	var es *erreurSalon
	if errors.As(err, &es) {
		return es
	}
	if errors.Is(err, errSalonCree) {
		return &erreurSalon{"introuvable", "Ce salon n'existe pas (Jasette n'en crée pas)."}
	}
	var ex *erreurXMPP
	if errors.As(err, &ex) {
		suffixe := ""
		if ex.Texte != "" {
			suffixe = " (" + ex.Texte + ")"
		}
		switch ex.Condition {
		case "item-not-found", "remote-server-not-found", "recipient-unavailable", "gone":
			return &erreurSalon{"introuvable", "Ce salon est introuvable." + suffixe}
		case "registration-required":
			return &erreurSalon{"sur_invitation", "Ce salon est réservé à ses membres : il faut une invitation." + suffixe}
		case "forbidden":
			return &erreurSalon{"banni", "Vous êtes banni de ce salon." + suffixe}
		case "not-authorized":
			return &erreurSalon{"cle_requise", "Ce salon demande un mot de passe (absent ou incorrect)." + suffixe}
		case "service-unavailable":
			return &erreurSalon{"complet", "Ce salon est complet ou n'accepte personne pour l'instant." + suffixe}
		case "conflict":
			return &erreurSalon{"refuse", "Ce pseudo est déjà pris dans ce salon." + suffixe}
		case "resource-constraint", "policy-violation":
			return &erreurSalon{"limite", "Le serveur limite les connexions aux salons : réessayez plus tard." + suffixe}
		case "not-allowed":
			return &erreurSalon{"refuse", "Le serveur refuse l'accès à ce salon." + suffixe}
		}
		return &erreurSalon{"refuse", "Le salon refuse : " + ex.Error()}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &erreurSalon{"refuse", "Le salon ne répond pas."}
	}
	return &erreurSalon{"refuse", "XMPP : " + erreurCourte(err)}
}

// ---- Joining and leaving ----

// rejoindre enters a room already in p.convs; a nick already taken gets
// a "_" (twice at most).
func (p *Pont) rejoindre(li liaison, room string) error {
	p.mu.Lock()
	c := p.convs[room]
	if c == nil {
		p.mu.Unlock()
		return &erreurSalon{"introuvable", "salon inconnu"}
	}
	pseudo := firstOf(c.Pseudo, localPart(p.moi))
	mdp := c.MotDePasse
	p.mu.Unlock()
	for essai := 0; essai < 3; essai++ {
		ch := make(chan error, 1)
		p.mu.Lock()
		p.attentes[room] = ch
		p.pseudosEssayes[room] = pseudo
		p.mu.Unlock()
		ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
		err := li.envoyer(ctx, presenceSalon(room+"/"+pseudo, mdp))
		if err == nil {
			select {
			case err = <-ch:
			case <-ctx.Done():
				err = ctx.Err()
			}
		}
		annule()
		p.mu.Lock()
		if p.attentes[room] == ch {
			delete(p.attentes, room)
			delete(p.pseudosEssayes, room)
		}
		p.mu.Unlock()
		var ex *erreurXMPP
		if errors.As(err, &ex) && ex.Condition == "conflict" && essai < 2 {
			pseudo += "_"
			continue
		}
		if errors.Is(err, errSalonCree) {
			// We would have created it: leave at once (a locked room disappears).
			ctx, annule := context.WithTimeout(p.ctx, 10*time.Second)
			_ = li.envoyer(ctx, `<presence type="unavailable" to="`+esc(room+"/"+pseudo)+`"/>`)
			annule()
			return err
		}
		if err != nil {
			return err
		}
		p.mu.Lock()
		if c := p.convs[room]; c != nil {
			c.Pseudo, c.present = pseudo, true
		}
		p.mu.Unlock()
		return nil
	}
	return &erreurSalon{"refuse", "Ce pseudo est déjà pris dans ce salon."}
}

// favori: a bookmarked room.
type favori struct {
	room, nom, pseudo, mdp string
	autojoin               bool
}

// lireFavoris: XEP-0402 first; XEP-0048 if the server has no PEP bookmarks.
func (p *Pont) lireFavoris(li liaison) ([]favori, error) {
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	raw, err := li.iq(ctx, iqGet("bm-"+randomID(4), "", `<pubsub xmlns="`+nsPubsub+`"><items node="`+nsBookmarks2+`"/></pubsub>`))
	if err == nil {
		var ex *erreurXMPP
		e := iqErreur(raw)
		switch {
		case e == nil:
			var r stPubsubItems
			_ = xml.Unmarshal(raw, &r)
			p.mu.Lock()
			p.bookmarks2 = true
			p.mu.Unlock()
			var l []favori
			for _, it := range r.Pubsub.Items.Items {
				l = append(l, favori{room: bareJID(it.ID), nom: it.Conference.Name, pseudo: it.Conference.Nick, mdp: it.Conference.Password, autojoin: estVrai(it.Conference.Autojoin)})
			}
			return l, nil
		case errors.As(e, &ex) && ex.Condition == "item-not-found":
			p.mu.Lock()
			p.bookmarks2 = true
			p.mu.Unlock()
			return nil, nil
		}
	}
	confs, err := p.lirePrive(li)
	if err != nil {
		return nil, err
	}
	var l []favori
	for _, c := range confs {
		l = append(l, favori{room: bareJID(c.JID), nom: c.Name, pseudo: c.Nick, mdp: c.Password, autojoin: estVrai(c.Autojoin)})
	}
	return l, nil
}

func (p *Pont) lirePrive(li liaison) ([]stConference1, error) {
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	raw, err := li.iq(ctx, iqGet("bm1-"+randomID(4), "", `<query xmlns="`+nsPrivate+`"><storage xmlns="`+nsBookmarks1+`"/></query>`))
	if err != nil {
		return nil, err
	}
	if e := iqErreur(raw); e != nil {
		return nil, e
	}
	var r stPrivate
	if err := xml.Unmarshal(raw, &r); err != nil {
		return nil, err
	}
	return r.Query.Storage.Conferences, nil
}

// ecrireFavori adds (ajout) or removes a room from the bookmarks.
func (p *Pont) ecrireFavori(li liaison, f favori, ajout bool) error {
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	p.mu.Lock()
	b2 := p.bookmarks2
	p.mu.Unlock()
	if b2 {
		payload := retraitBookmark2(f.room)
		if ajout {
			payload = bookmark2(f.room, f.nom, f.pseudo, f.mdp)
		}
		raw, err := li.iq(ctx, iqSet("bm-"+randomID(4), "", payload))
		if err == nil {
			err = iqErreur(raw)
		}
		if err == nil || !ajout {
			return err
		}
		log.Info().Str("err", erreurCourte(err)).Msg("favoris XEP-0402 refusés : XEP-0048")
	}
	confs, err := p.lirePrive(li)
	var ex *erreurXMPP
	if err != nil && !(errors.As(err, &ex) && ex.Condition == "item-not-found") {
		return err
	}
	garde := confs[:0:0]
	for _, c := range confs {
		if bareJID(c.JID) != f.room {
			garde = append(garde, c)
		}
	}
	if ajout {
		garde = append(garde, stConference1{JID: f.room, Name: f.nom, Autojoin: "true", Nick: f.pseudo, Password: f.mdp})
	}
	raw, err := li.iq(ctx, iqSet("bm1-"+randomID(4), "", bookmarks1(garde)))
	if err == nil {
		err = iqErreur(raw)
	}
	return err
}

// rejoindreFavoris: at each connection, the bookmarked (autojoin) rooms
// and those joined from Jasette.
func (p *Pont) rejoindreFavoris(li liaison) {
	favs, err := p.lireFavoris(li)
	if err != nil {
		log.Info().Str("err", erreurCourte(err)).Msg("favoris illisibles")
	}
	p.mu.Lock()
	for _, f := range favs {
		if !f.autojoin || f.room == "" {
			continue
		}
		c := p.conv(f.room)
		c.MUC, c.Rejoint = true, true
		c.Nom = firstOf(f.nom, c.Nom)
		c.Pseudo = firstOf(f.pseudo, c.Pseudo)
		c.MotDePasse = firstOf(f.mdp, c.MotDePasse)
	}
	var rooms []string
	for id, c := range p.convs {
		if c.MUC && c.Rejoint && !c.present {
			rooms = append(rooms, id)
		}
	}
	p.mu.Unlock()
	sort.Strings(rooms)
	if len(rooms) > 0 {
		p.listConversations(false)
	}
	for i, room := range rooms {
		if i > 0 {
			select {
			case <-time.After(p.pause):
			case <-p.ctx.Done():
				return
			}
		}
		if err := p.rejoindre(li, room); err != nil {
			log.Info().Str("salon", room).Str("err", erreurCourte(err)).Msg("salon non rejoint")
		}
		p.emitConv(room, false)
	}
	p.sauverEtat()
}

// partir leaves a room (and forgets it).
func (p *Pont) partir(room string, retirerFavori bool) {
	p.mu.Lock()
	c := p.convs[room]
	pseudo := ""
	if c != nil {
		pseudo = c.Pseudo
	}
	delete(p.convs, room)
	delete(p.msgs, room)
	delete(p.mamAvant, room)
	li := p.li
	p.mu.Unlock()
	if li != nil && pseudo != "" {
		ctx, annule := context.WithTimeout(p.ctx, 10*time.Second)
		_ = li.envoyer(ctx, `<presence type="unavailable" to="`+esc(room+"/"+pseudo)+`"/>`)
		annule()
	}
	if li != nil && retirerFavori {
		if err := p.ecrireFavori(li, favori{room: room}, false); err != nil {
			log.Info().Str("err", erreurCourte(err)).Msg("retrait du favori")
		}
	}
	emit("deleted", map[string]any{"conv": room})
	p.sauverEtat()
}

// ---- Services ----

// decouvrirServices: the MUC and upload services of my server.
func (p *Pont) decouvrirServices(li liaison) {
	p.mu.Lock()
	domaine := domainPart(p.moi)
	p.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 60*time.Second)
	defer annule()
	jids := []string{domaine}
	if raw, err := li.iq(ctx, iqGet("di-"+randomID(4), domaine, `<query xmlns="`+nsDiscoItems+`"/>`)); err == nil && iqErreur(raw) == nil {
		var r stDiscoItems
		_ = xml.Unmarshal(raw, &r)
		for i, it := range r.Query.Items {
			if i >= 30 {
				break
			}
			if it.JID != "" && it.Node == "" {
				jids = append(jids, it.JID)
			}
		}
	}
	var mu sync.Mutex
	var muc []string
	upload, taille := "", int64(0)
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for _, j := range jids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			raw, err := li.iq(ctx, iqGet("dn-"+randomID(4), j, `<query xmlns="`+nsDiscoInfo+`"/>`))
			if err != nil || iqErreur(raw) != nil {
				return
			}
			var d stDiscoInfo
			if xml.Unmarshal(raw, &d) != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if _, ok := d.identite("conference", "text"); ok && j != domaine {
				muc = append(muc, strings.ToLower(j))
			}
			if d.feature(nsUpload) && (upload == "" || j != domaine) {
				upload = j
				if f, ok := d.formulaire(nsUpload); ok {
					taille, _ = strconv.ParseInt(f.valeur("max-file-size"), 10, 64)
				}
			}
		}()
	}
	wg.Wait()
	sort.Strings(muc)
	p.mu.Lock()
	p.servicesMUC = muc
	p.serviceUpload, p.tailleMaxUpload = upload, taille
	p.mu.Unlock()
	log.Info().Int("salons", len(muc)).Bool("televersement", upload != "").Msg("services")
}

// ---- Directory ----

type elementSalon struct {
	jid, nom string
	membres  int
}

type listeService struct {
	quand   time.Time
	items   []elementSalon
	partiel bool
}

type infoSalon struct {
	quand        time.Time
	nom, sujet   string
	membres      int
	motDePasse   bool
	membresSeuls bool
}

type annuaire struct {
	mu       sync.Mutex
	services map[string]*listeService
	infos    map[string]*infoSalon
	enCours  map[string]chan struct{}
	duree    time.Duration
}

func newAnnuaire() *annuaire {
	return &annuaire{services: map[string]*listeService{}, infos: map[string]*infoSalon{}, enCours: map[string]chan struct{}{}, duree: 10 * time.Minute}
}

const (
	pageDisco     = 500
	maxPagesDisco = 20
)

// nomEtMembres: ejabberd and others write "Name (12)": the count at the end.
func nomEtMembres(nom string) (string, int) {
	nom = strings.TrimSpace(nom)
	if strings.HasSuffix(nom, ")") {
		if i := strings.LastIndex(nom, "("); i >= 0 {
			if n, err := strconv.Atoi(strings.TrimSpace(nom[i+1 : len(nom)-1])); err == nil {
				return strings.TrimSpace(nom[:i]), n
			}
		}
	}
	return nom, -1
}

// listerService: all the rooms of a MUC service, cached 10 minutes; a
// listing in progress is never started twice.
func (p *Pont) listerService(li liaison, service string) (*listeService, error) {
	a := p.annuaire
	for {
		a.mu.Lock()
		if l := a.services[service]; l != nil && time.Since(l.quand) < a.duree {
			a.mu.Unlock()
			return l, nil
		}
		ch := a.enCours[service]
		if ch == nil {
			ch = make(chan struct{})
			a.enCours[service] = ch
			a.mu.Unlock()
			defer func() {
				a.mu.Lock()
				delete(a.enCours, service)
				a.mu.Unlock()
				close(ch)
			}()
			break
		}
		a.mu.Unlock()
		select {
		case <-ch:
		case <-p.ctx.Done():
			return nil, p.ctx.Err()
		}
	}
	ctx, annule := context.WithTimeout(p.ctx, 60*time.Second)
	defer annule()
	l := &listeService{}
	apres := ""
	vus := map[string]bool{}
	for page := 0; ; page++ {
		if page >= maxPagesDisco {
			l.partiel = true
			break
		}
		raw, err := li.iq(ctx, iqGet("dl-"+randomID(4), service, `<query xmlns="`+nsDiscoItems+`">`+rsm(pageDisco, apres, "")+`</query>`))
		if err == nil {
			err = iqErreur(raw)
		}
		if err != nil {
			if page == 0 {
				return nil, err
			}
			l.partiel = true
			break
		}
		var r stDiscoItems
		if err := xml.Unmarshal(raw, &r); err != nil {
			return nil, err
		}
		nouveaux := 0
		for _, it := range r.Query.Items {
			j := strings.ToLower(it.JID)
			if j == "" || vus[j] || !strings.Contains(j, "@") {
				continue
			}
			vus[j] = true
			nouveaux++
			nom, n := nomEtMembres(it.Name)
			l.items = append(l.items, elementSalon{jid: j, nom: nom, membres: n})
		}
		if r.Query.Set == nil || r.Query.Set.Last == "" || nouveaux == 0 {
			break
		}
		apres = r.Query.Set.Last
	}
	l.quand = time.Now()
	a.mu.Lock()
	a.services[service] = l
	a.mu.Unlock()
	return l, nil
}

// infoDe: a room's disco#info (name, description, occupants, protection),
// cached 10 minutes.
func (p *Pont) infoDe(li liaison, room string) *infoSalon {
	a := p.annuaire
	a.mu.Lock()
	if i := a.infos[room]; i != nil && time.Since(i.quand) < a.duree {
		a.mu.Unlock()
		return i
	}
	a.mu.Unlock()
	ctx, annule := context.WithTimeout(p.ctx, 15*time.Second)
	defer annule()
	raw, err := li.iq(ctx, iqGet("ri-"+randomID(4), room, `<query xmlns="`+nsDiscoInfo+`"/>`))
	if err != nil || iqErreur(raw) != nil {
		return nil
	}
	var d stDiscoInfo
	if xml.Unmarshal(raw, &d) != nil {
		return nil
	}
	i := &infoSalon{quand: time.Now(), membres: -1}
	i.nom, _ = d.identite("conference", "")
	i.motDePasse = d.feature("muc_passwordprotected")
	i.membresSeuls = d.feature("muc_membersonly")
	if f, ok := d.formulaire("http://jabber.org/protocol/muc#roominfo"); ok {
		i.sujet = firstOf(f.valeur("muc#roominfo_description"), f.valeur("muc#roominfo_subject"))
		if n, err := strconv.Atoi(f.valeur("muc#roominfo_occupants")); err == nil {
			i.membres = n
		}
	}
	a.mu.Lock()
	a.infos[room] = i
	a.mu.Unlock()
	return i
}

// plier: lowercase without accents, for matching.
var sansAccents = strings.NewReplacer(
	"à", "a", "â", "a", "ä", "a", "á", "a", "ã", "a", "å", "a",
	"ç", "c", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"î", "i", "ï", "i", "í", "i", "ì", "i", "ñ", "n",
	"ô", "o", "ö", "o", "ó", "o", "ò", "o", "õ", "o",
	"û", "u", "ü", "u", "ú", "u", "ù", "u", "ÿ", "y", "œ", "oe", "æ", "ae",
)

func plier(s string) string { return sansAccents.Replace(strings.ToLower(strings.TrimSpace(s))) }

// serviceParDefaut: the chosen service, or my server's first.
func (p *Pont) serviceParDefaut(s string) string {
	s = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "muc:"))
	if s != "" {
		return s
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.servicesMUC) > 0 {
		return p.servicesMUC[0]
	}
	for _, c := range p.convs {
		if c.MUC && c.Rejoint {
			return domainPart(c.ID)
		}
	}
	return ""
}

func (p *Pont) serveursSalons(req string) {
	p.mu.Lock()
	vus := map[string]bool{}
	var ids []string
	for _, s := range p.servicesMUC {
		if !vus[s] {
			vus[s] = true
			ids = append(ids, s)
		}
	}
	var autres []string
	for _, c := range p.convs {
		if d := domainPart(c.ID); c.MUC && c.Rejoint && !vus[d] {
			vus[d] = true
			autres = append(autres, d)
		}
	}
	pret := p.pret
	p.mu.Unlock()
	sort.Strings(autres)
	items := []map[string]any{}
	for i, s := range append(ids, autres...) {
		it := map[string]any{"id": s, "name": s, "connected": pret}
		if i == 0 {
			it["default"] = true
		}
		items = append(items, it)
	}
	emit("serveurs_salons", map[string]any{"req": req, "items": items})
}

func emitErreurSalon(where, req, id string, es *erreurSalon) {
	f := map[string]any{"where": where, "code": es.code, "text": es.texte}
	if req != "" {
		f["req"] = req
	}
	if id != "" {
		f["id"] = id
		if where == "quitter_salon" {
			f["conv"] = id
		}
	}
	emit("error", f)
}

func (p *Pont) chercherSalons(cmd Cmd) {
	li, err := p.api()
	if err != nil {
		emitErreurSalon("chercher_salons", cmd.Req, "", &erreurSalon{"non_connecte", err.Error()})
		return
	}
	service := p.serviceParDefaut(cmd.Server)
	if service == "" {
		emitErreurSalon("chercher_salons", cmd.Req, "", &erreurSalon{"introuvable", "Votre serveur XMPP n'annonce aucun service de salons : indiquez-en un (par exemple conference.exemple.org)."})
		return
	}
	liste, err := p.listerService(li, service)
	if err != nil {
		es := codeErreurSalon(err)
		es.texte = "Service de salons " + service + " : " + es.texte
		emitErreurSalon("chercher_salons", cmd.Req, "", es)
		return
	}
	q := plier(cmd.Text)
	var trouves []elementSalon
	for _, it := range liste.items {
		if q == "" || strings.Contains(plier(localPart(it.jid)), q) || strings.Contains(plier(it.nom), q) {
			trouves = append(trouves, it)
		}
	}
	sort.SliceStable(trouves, func(i, j int) bool {
		if trouves[i].membres != trouves[j].membres {
			return trouves[i].membres > trouves[j].membres
		}
		return firstOf(trouves[i].nom, trouves[i].jid) < firstOf(trouves[j].nom, trouves[j].jid)
	})
	limite := int(cmd.Limit)
	if limite <= 0 {
		limite = 50
	}
	limite = min(limite, 200)
	debut, _ := strconv.Atoi(cmd.Cursor)
	debut = max(0, min(debut, len(trouves)))
	fin := min(debut+limite, len(trouves))
	page := trouves[debut:fin]
	infos := make([]*infoSalon, len(page))
	sem := make(chan struct{}, 10)
	var wg sync.WaitGroup
	for i, it := range page {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			infos[i] = p.infoDe(li, it.jid)
		}()
	}
	wg.Wait()
	items := []map[string]any{}
	p.mu.Lock()
	for i, it := range page {
		nom, membres := firstOf(it.nom, localPart(it.jid)), it.membres
		x := map[string]any{"id": it.jid, "alias": it.jid, "kind": "muc", "parent": "muc:" + service, "parent_name": service}
		if inf := infos[i]; inf != nil {
			nom = firstOf(inf.nom, nom)
			if inf.membres >= 0 {
				membres = inf.membres
			}
			if inf.sujet != "" {
				x["topic"] = court(inf.sujet, 300)
			}
			if inf.motDePasse {
				x["needs_key"] = true
			}
			if inf.membresSeuls {
				x["invite_only"] = true
			}
		}
		c := p.convs[it.jid]
		x["name"], x["members"], x["joined"] = nom, membres, c != nil && c.MUC && c.Rejoint
		items = append(items, x)
	}
	p.mu.Unlock()
	next := ""
	if fin < len(trouves) {
		next = strconv.Itoa(fin)
	}
	emit("salons", map[string]any{"req": cmd.Req, "query": cmd.Text, "server": service, "items": items,
		"next": next, "total": len(trouves), "partial": liste.partiel})
}

// salonDemande: the room's bare JID from the command.
func (p *Pont) salonDemande(cmd Cmd) (string, error) {
	s := strings.TrimSpace(firstOf(cmd.ID, cmd.Name, cmd.Conv))
	s = strings.TrimPrefix(s, "xmpp:")
	if i := strings.IndexByte(s, '?'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimPrefix(s, "#")
	if s == "" {
		return "", &erreurSalon{"introuvable", "Indiquez le salon (nom@service)."}
	}
	if !strings.Contains(s, "@") {
		service := p.serviceParDefaut(cmd.Server)
		if service == "" {
			return "", &erreurSalon{"introuvable", "Indiquez l'adresse complète du salon (nom@service)."}
		}
		s += "@" + service
	}
	j, err := jid.Parse(bareJID(s))
	if err != nil || j.Localpart() == "" {
		return "", &erreurSalon{"introuvable", "Adresse de salon invalide : " + s}
	}
	return j.Bare().String(), nil
}

func (p *Pont) rejoindreSalon(cmd Cmd) {
	demande := firstOf(cmd.ID, cmd.Name)
	li, err := p.api()
	if err != nil {
		emitErreurSalon("rejoindre_salon", cmd.Req, demande, &erreurSalon{"non_connecte", err.Error()})
		return
	}
	room, err := p.salonDemande(cmd)
	if err != nil {
		emitErreurSalon("rejoindre_salon", cmd.Req, demande, codeErreurSalon(err))
		return
	}
	p.mu.Lock()
	c := p.convs[room]
	if c != nil && c.MUC && c.Rejoint && c.present {
		p.mu.Unlock()
		p.emitConv(room, true)
		emit("salon_rejoint", map[string]any{"req": cmd.Req, "conv": room, "id": demande})
		return
	}
	nouveau := c == nil
	c = p.conv(room)
	c.MUC = true
	if cmd.Password != "" {
		c.MotDePasse = cmd.Password
	}
	p.mu.Unlock()
	if err := p.rejoindre(li, room); err != nil {
		p.mu.Lock()
		if nouveau || !p.convs[room].Rejoint {
			delete(p.convs, room)
		}
		p.mu.Unlock()
		emitErreurSalon("rejoindre_salon", cmd.Req, demande, codeErreurSalon(err))
		return
	}
	nom := ""
	if inf := p.infoDe(li, room); inf != nil {
		nom = inf.nom
	}
	p.mu.Lock()
	c = p.conv(room)
	c.Rejoint = true
	if nom != "" {
		c.Nom = nom
	}
	if c.Time == 0 {
		c.Time = time.Now().UnixMilli()
	}
	f := favori{room: room, nom: c.Nom, pseudo: c.Pseudo, mdp: c.MotDePasse, autojoin: true}
	p.mu.Unlock()
	p.sauverEtat()
	p.emitConv(room, true)
	emit("salon_rejoint", map[string]any{"req": cmd.Req, "conv": room, "id": demande})
	if err := p.ecrireFavori(li, f, true); err != nil {
		log.Info().Str("err", erreurCourte(err)).Msg("favori non enregistré (le salon reste rejoint dans Jasette)")
	}
}

func (p *Pont) quitterSalon(cmd Cmd) {
	room := bareJID(firstOf(cmd.Conv, cmd.ID))
	p.mu.Lock()
	c := p.convs[room]
	ok := c != nil && c.MUC
	p.mu.Unlock()
	if !ok {
		emitErreurSalon("quitter_salon", cmd.Req, room, &erreurSalon{"introuvable", fmt.Sprintf("Salon inconnu : %s", room)})
		return
	}
	p.partir(room, true)
	emit("salon_quitte", map[string]any{"req": cmd.Req, "conv": room})
}
