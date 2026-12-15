package main

// The interface's commands: history, send, reactions, read, search. Each is
// a user action; the bridge does none of them on its own.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

var errLectureSeule = errors.New("TikTok : mode lecture seule (JASETTE_TIKTOK_LECTURE_SEULE), rien n'est envoyé")

// ---- History ----

// messages: one page of history (20 messages at most, never marked as read:
// only « read » does that). When offline: what we have in memory.
func (p *Pont) messages(cmd Cmd) {
	id := cmd.Conv
	count := int(cmd.Count)
	if count <= 0 || count > maxPage {
		count = maxPage
	}
	older := cmd.Before != "" || cmd.BeforeT > 0
	repondre := func(items []Message, more bool) {
		emit("messages", map[string]any{"conv": id, "items": items, "older": older, "more": more})
	}
	p.mu.Lock()
	c := p.convs[id]
	var cv cible
	var curseur uint64
	if c != nil {
		cv = c.cible()
		if older {
			curseur = p.prev[id]
			if m := p.trouver(id, cmd.Before); curseur == 0 && m != nil {
				curseur = m.rang
			}
			if curseur == 0 && cmd.BeforeT > 0 {
				curseur = uint64(cmd.BeforeT) * 1000
			}
		}
	}
	p.mu.Unlock()
	if c == nil || (older && curseur == 0) {
		repondre([]Message{}, false)
		return
	}
	cli, gen, err := p.client()
	var items []Message
	more := false
	if err == nil {
		ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
		defer annule()
		items, more, err = p.page(ctx, gen, cli, cv, curseur, count, older)
		if err != nil {
			log.Warn().Str("err", err.Error()).Msg("historique")
			if p.echouer(ctx, gen, cli, err) {
				return
			}
			var es *errStatut
			if errors.As(err, &es) {
				emitErr("messages", expliquer(err))
			}
		}
	}
	if err != nil {
		items, more = p.cachedPage(id, cmd.Before, count)
		repondre(items, more)
		return
	}
	repondre(items, more)
	go p.auteursDe(items)
	if !older && len(items) > 0 {
		p.emitConv(id)
	}
}

// page: a page of history, oldest to newest. A page with nothing to show
// (removed rows, commands) leads to the next one, three at most.
func (p *Pont) page(ctx context.Context, gen int, cli *client, cv cible, curseur uint64, n int, older bool) ([]Message, bool, error) {
	items := []Message{}
	for range 3 {
		l, err := cli.historique(ctx, cv, curseur, n)
		if err != nil {
			return nil, false, err
		}
		suivant := curseur
		for _, lg := range l {
			if c := firstNon0(lg.Curseur, lg.Rang); c != 0 && (suivant == 0 || c < suivant) {
				suivant = c
			}
		}
		if ids := p.inconnus(l); len(ids) > 0 {
			p.chargerGens(ctx, gen, cli, ids)
		}
		sort.SliceStable(l, func(i, j int) bool { return l[i].Rang < l[j].Rang })
		p.mu.Lock()
		c := p.convs[cv.ID]
		if p.gen != gen || c == nil {
			p.mu.Unlock()
			return items, false, nil
		}
		nouveaux := []Message{} // never null for the interface
		for _, lg := range l {
			lg.Conv = cv.ID
			sorte, _, _ := lg.sens()
			if sorte != ligneMessage && sorte != ligneRetiree {
				continue
			}
			m := convertir(lg, p.me, p.nomDe)
			if sorte == ligneRetiree {
				m = retire(m)
			}
			p.ajouterMembre(c, lg.De)
			p.remember(m)
			if o := p.trouver(cv.ID, m.ID); o != nil {
				m = *o
			}
			nouveaux = append(nouveaux, m)
		}
		items = append(nouveaux, items...)
		fin := len(l) == 0 || suivant == curseur
		if fin {
			suivant = 0
		}
		p.prev[cv.ID] = suivant
		if !older && len(items) > 0 {
			p.noteLast(c, items[len(items)-1])
		}
		p.mu.Unlock()
		if fin || len(items) > 0 {
			return items, !fin, nil
		}
		curseur = suivant
	}
	return items, true, nil
}

func firstNon0(l ...uint64) uint64 {
	for _, v := range l {
		if v != 0 {
			return v
		}
	}
	return 0
}

// cachedPage: a page taken from memory (offline).
func (p *Pont) cachedPage(id, before string, count int) ([]Message, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.msgs[id]
	end := len(l)
	if before != "" {
		for i, m := range l {
			if m.ID == before {
				end = i
				break
			}
		}
	}
	start := max(0, end-count)
	return append([]Message{}, l[start:end]...), start > 0
}

// ---- Sending ----

func (p *Pont) send(cmd Cmd) {
	texte := strings.TrimSpace(cmd.Text)
	if texte == "" {
		return
	}
	p.envoyer(cmd, texte, nil)
}

// photo: a file to send, already checked.
type photo struct {
	data []byte
	ext  string
	nom  string
	w, h int
}

// sendMedia: a photo; its text follows in a message of its own (TikTok has no
// captions).
func (p *Pont) sendMedia(cmd Cmd) {
	ph, err := lirePhoto(cmd.Path)
	if err != nil {
		p.envoiRate(cmd, err)
		return
	}
	texte := strings.TrimSpace(cmd.Text)
	if utf8.RuneCountInString(texte) > maxTexte {
		p.envoiRate(cmd, errTropLong)
		return
	}
	if !p.envoyer(cmd, "", ph) || texte == "" {
		return
	}
	suite := cmd
	suite.TmpID, suite.ReplyTo = "", ""
	p.envoyer(suite, texte, nil)
}

var errTropLong = errors.New("TikTok limite un message à 6 000 caractères")

// lirePhoto: TikTok takes PNG and JPEG photos (10 MB at most here).
func lirePhoto(path string) (*photo, error) {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("fichier introuvable")
	}
	if st.Size() > maxEnvoi {
		return nil, errors.New("photo trop grosse pour TikTok (10 Mo au plus)")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("fichier illisible")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png") {
		return nil, errors.New("TikTok : seules les photos JPEG et PNG s'envoient d'ici")
	}
	ph := &photo{data: data, ext: ".jpg", nom: "photo.jpg", w: cfg.Width, h: cfg.Height}
	if format == "png" {
		ph.ext, ph.nom = ".png", "photo.png"
	}
	return ph, nil
}

func (p *Pont) envoiRate(cmd Cmd, err error) {
	log.Warn().Str("err", err.Error()).Msg("envoi")
	emitErr("send", err)
	if cmd.TmpID != "" {
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": cmd.TmpID, "ok": false})
	}
}

func jsonTexte(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return strings.TrimSpace(b.String())
}

// corpsTexte: a text message's fields (4 and above), reply included.
func corpsTexte(cv cible, id, texte string, cite *Message, moi string) ecrit {
	contenu := map[string]any{"aweType": 700, "text": texte}
	if cite != nil {
		contenu["aweType"] = 703
	}
	e := ecrit{}.s(4, jsonTexte(contenu))
	for _, kv := range [][2]string{{"s:mentioned_users", ""}, {"s:client_message_id", id}, {"a:entrance_type", "1"}, {"s:mode", "0"}} {
		e = e.kv(5, kv[0], kv[1])
	}
	e = e.u(6, 7).s(7, firstOf(cv.Ticket, "deprecated")).s(8, id)
	if cite != nil {
		n, auteur := nombre(cite.ID), firstOf(cite.SenderID, moi)
		dedans := jsonTexte(map[string]any{"aweType": 700, "text": firstOf(cite.corps, apercuPiece(cite.Attachments))})
		ref := jsonTexte(map[string]any{
			"content": dedans, "refmsg_content": dedans, "refmsg_sec_uid": "", "refmsg_type": 7, "refmsg_uid": auteur,
			"refmsg_sub_type": "", "refmsg_template_quote": "",
		})
		e = e.m(11, ecrit{}.u(1, n).s(2, ref).u(3, n).u(4, cite.rang))
	}
	return e
}

// corpsPhoto: a photo message's fields (4 and above), once uploaded.
func corpsPhoto(cv cible, id string, ph *photo, d photoDeposee) ecrit {
	w, h := uint64(ph.w), uint64(ph.h)
	e := ecrit{}.s(4, `{"hack":"1"}`)
	for _, kv := range [][2]string{{"s:client_message_id", id}, {"a:entrance_type", "1"}, {"s:mode", "0"}} {
		e = e.kv(5, kv[0], kv[1])
	}
	image := ecrit{}.s(1, d.uri).m(5, ecrit{}.u(1, w).u(2, h)).s(6, d.cle).u(7, 0)
	apercu := ecrit{}.m(1, ecrit{}.s(1, "You sent a 📷")).m(2, ecrit{}.s(1, "sent a 📷")).m(3, ecrit{}.s(1, "[Photo]"))
	details := ecrit{}.s(1, d.uri)
	for _, kv := range [][2]string{
		{"image_width", strconv.Itoa(ph.w)}, {"image_height", strconv.Itoa(ph.h)}, {"decrypt_key", d.cle},
		{"quote_preview", "dm_cam_preview_photo"}, {"sender_preview", "sender_preview"},
	} {
		details = details.kv(2, kv[0], kv[1])
	}
	carte := ecrit{}.m(1, image).m(3, apercu).m(200, ecrit{}.m(1, details))
	resume := ecrit{}.u(1, 1).s(2, d.uri).s(3, d.cle).m(10, ecrit{}.u(1, w).u(2, h).u(4, uint64(len(ph.data))).s(5, ph.nom))
	return e.u(6, 1802).s(7, firstOf(cv.Ticket, "deprecated")).s(8, id).
		m(13, ecrit{}.m(4, carte)).s(14, "private_image").m(17, resume)
}

// envoyer: a text or a photo. Once only: a doubtful answer is reported, never
// retried.
func (p *Pont) envoyer(cmd Cmd, texte string, ph *photo) bool {
	if cmd.TmpID == "" {
		cmd.TmpID = fmt.Sprintf("tmp_%d", time.Now().UnixNano())
	}
	rate := func(err error) bool {
		p.envoiRate(cmd, err)
		return false
	}
	if p.lectureSeule {
		return rate(errLectureSeule)
	}
	if utf8.RuneCountInString(texte) > maxTexte {
		return rate(errTropLong)
	}
	cli, gen, err := p.client()
	if err != nil {
		return rate(err)
	}
	id := uuid.NewString()
	p.mu.Lock()
	c := p.convs[cmd.Conv]
	var cv cible
	var cite *Message
	if c != nil {
		cv = c.cible()
		if o := p.trouver(cmd.Conv, cmd.ReplyTo); o != nil && o.Kind != "admin" && ph == nil {
			copie := *o
			cite = &copie
		}
		for k, e := range p.envois {
			if time.Since(e.quand) > 10*time.Minute {
				delete(p.envois, k)
			}
		}
		p.envois[id] = envoi{tmp: cmd.TmpID, quand: time.Now()}
	}
	p.mu.Unlock()
	if c == nil || cv.Court == 0 {
		return rate(errors.New("conversation TikTok inconnue"))
	}
	ctx, annule := context.WithTimeout(p.ctx, 5*time.Minute)
	defer annule()
	var corps ecrit
	if ph != nil {
		d, err := cli.deposer(ctx, ph.data, ph.ext)
		if err != nil {
			return rate(expliquer(err))
		}
		corps = corpsPhoto(cv, id, ph, d)
	} else {
		corps = corpsTexte(cv, id, texte, cite, cli.moi)
	}
	numero, err := cli.envoyer(ctx, cv, id, corps)
	if err != nil {
		if p.echouer(ctx, gen, cli, err) {
			p.envoiRate(cmd, errors.New("TikTok a fermé la session : le message n'est pas parti"))
			return false
		}
		return rate(expliquer(err))
	}
	emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": cmd.TmpID, "ok": true})
	p.mu.Lock()
	c = p.convs[cmd.Conv]
	if p.gen != gen || c == nil {
		p.mu.Unlock()
		return true
	}
	delete(p.envois, id)
	m := p.trouver(cmd.Conv, numero)
	if m == nil {
		// The socket hasn't brought the echo yet: our own copy.
		quand := time.Now()
		neuf := Message{
			ID: numero, Conv: cmd.Conv, Text: texte, FromMe: true, Time: quand.UnixMilli(), Status: "OUTGOING_DELIVERED",
			// Just after the last known one: this clock isn't TikTok's, and what
			// comes next must not look older. The echo brings the real index.
			Kind: serviceName(), TmpID: cmd.TmpID, corps: texte, rang: c.Rang + 1,
		}
		if cite != nil {
			neuf.ReplyTo, neuf.ReplyText = cite.ID, citeDe(cite)
			if neuf.ReplyText != "" {
				neuf.Text = "↪ " + neuf.ReplyText + "\n" + texte
			}
		}
		if ph != nil {
			a := Attachment{MediaID: numero + "#0", Mime: "image/jpeg", Name: "photo.jpg", Size: int64(len(ph.data)), W: int64(ph.w), H: int64(ph.h)}
			if ph.ext == ".png" {
				a.Mime, a.Name = "image/png", "photo.png"
			}
			// No address yet; the file itself is already here.
			a.Key = mediaKey{Conv: cmd.Conv, Msg: numero, Rang: neuf.rang}.bytes()
			_ = writeWhole(filepath.Join(dossierPieces(), hashName(a.MediaID)+ph.ext), ph.data)
			neuf.Attachments = []Attachment{a}
			neuf.Media = resume(neuf.Attachments)
		}
		p.remember(neuf)
		m = &neuf
	}
	p.noteLast(c, *m)
	c.Unread = false
	sortie := *m
	p.mu.Unlock()
	emit("message", map[string]any{"item": sortie})
	p.emitConv(cmd.Conv)
	return true
}

// ---- Reactions ----

// react: like Jasette's other services, one reaction at a time: the new one
// replaces mine; empty, mine is removed.
func (p *Pont) react(cmd Cmd) {
	fail := func(err error) {
		emit("error", map[string]any{"where": "react", "text": err.Error(), "conv": cmd.Conv, "id": cmd.ID})
	}
	if p.lectureSeule {
		fail(errLectureSeule)
		return
	}
	cli, gen, err := p.client()
	if err != nil {
		fail(err)
		return
	}
	emoji := strings.TrimSpace(cmd.Emoji)
	if strings.ContainsAny(emoji, "\r\n") || utf8.RuneCountInString(emoji) > 16 {
		fail(errors.New("réaction illisible"))
		return
	}
	p.mu.Lock()
	c, m := p.convs[cmd.Conv], p.trouver(cmd.Conv, cmd.ID)
	var cv cible
	var changements []modif
	deja := false
	if c != nil && m != nil {
		cv = c.cible()
		for _, r := range m.Reactions {
			switch {
			case !r.FromMe:
			case r.Emoji == emoji:
				deja = true
			default:
				changements = append(changements, modif{p.me, r.Emoji, false})
			}
		}
	}
	p.mu.Unlock()
	if c == nil || m == nil || cv.Court == 0 {
		fail(errors.New("message inconnu"))
		return
	}
	if emoji != "" && !deja {
		changements = append(changements, modif{cli.moi, emoji, true})
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	for _, ch := range changements {
		if err := cli.reagir(ctx, cv, nombre(cmd.ID), uuid.NewString(), ch.emoji, ch.ajout); err != nil {
			fail(expliquer(err))
			p.echouer(ctx, gen, cli, err)
			return
		}
		// On screen right away (the socket will confirm).
		p.mu.Lock()
		m := p.trouver(cmd.Conv, cmd.ID)
		var sortie Message
		if m != nil {
			m.Reactions = changerReaction(m.Reactions, ch, p.me, p.nomDe)
			sortie = *m
		}
		p.mu.Unlock()
		if m != nil {
			emit("message", map[string]any{"item": sortie})
		}
	}
}

// ---- Read ----

// markRead: the conversation marked read at TikTok. The only command that
// marks read, on a user action, and only if it is unread.
func (p *Pont) markRead(cmd Cmd) {
	p.mu.Lock()
	c := p.convs[cmd.Conv]
	if c == nil || !c.Unread {
		p.mu.Unlock()
		return
	}
	if p.lectureSeule {
		p.mu.Unlock()
		log.Info().Msg("lu : ignoré (mode lecture seule)")
		return
	}
	c.Unread = false
	p.sale = true
	cv, rang := c.cible(), c.Rang
	p.mu.Unlock()
	p.emitConv(cmd.Conv)
	cli, gen, err := p.client()
	if err != nil || cv.Court == 0 || rang == 0 {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 20*time.Second)
	defer annule()
	if err := cli.marquerLu(ctx, cv, rang); err != nil {
		log.Warn().Str("err", err.Error()).Msg("lu")
		p.echouer(ctx, gen, cli, err)
	}
}

// ---- Search ----

// search: among the known conversations (nothing is asked of TikTok).
func (p *Pont) search(q string) {
	type item struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	items := []item{}
	defer func() { emit("search", map[string]any{"query": q, "items": items}) }()
	lq := strings.TrimPrefix(plier(strings.TrimSpace(q)), "@")
	if lq == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range p.triees() {
		nom := p.nomConv(c)
		trouve := strings.Contains(plier(nom), lq)
		for _, m := range c.Membres {
			trouve = trouve || (!c.Groupe && strings.Contains(plier(p.gens[m].Pseudo), lq))
		}
		if trouve && len(items) < 30 {
			items = append(items, item{ID: c.ID, Name: nom})
		}
	}
}

// newChat: a « search » result (a known conversation) opens. Jasette does not
// start TikTok conversations.
func (p *Pont) newChat(cmd Cmd) {
	id := strings.TrimPrefix(strings.TrimSpace(firstOf(cmd.Number, cmd.ID, cmd.Conv, cmd.Text)), "o:")
	p.mu.Lock()
	c := p.convs[id]
	var item Conversation
	if c != nil {
		item = p.out(c)
	}
	p.mu.Unlock()
	if c == nil {
		emitErr("new", errors.New("TikTok : commencez la conversation dans TikTok, elle apparaîtra ici"))
		return
	}
	emit("conversation", map[string]any{"item": item, "open": true})
}

// searchMessages: the in-memory messages whose text contains « text ».
func (p *Pont) searchMessages(text string, limit int) {
	items := []map[string]any{}
	defer func() {
		emit("search_messages", map[string]any{"query": text, "items": items})
	}()
	q := plier(strings.TrimSpace(text))
	if q == "" {
		return
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	p.mu.Lock()
	var hits []Message
	for _, l := range p.msgs {
		for _, m := range l {
			if m.Kind != "admin" && strings.Contains(plier(m.Text), q) {
				hits = append(hits, m)
			}
		}
	}
	p.mu.Unlock()
	sort.Slice(hits, func(i, j int) bool { return hits[i].Time > hits[j].Time })
	for i, m := range hits {
		if i >= limit {
			break
		}
		items = append(items, map[string]any{
			"conv": m.Conv, "id": m.ID, "text": m.Text, "sender": m.Sender, "time": m.Time,
			"from_me": m.FromMe, "fromMe": m.FromMe,
		})
	}
}

// plier: lowercase, without accents (like the UI's `plier`).
func plier(s string) string {
	r := strings.NewReplacer("à", "a", "â", "a", "ä", "a", "á", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
		"î", "i", "ï", "i", "ô", "o", "ö", "o", "ù", "u", "û", "u", "ü", "u", "ç", "c", "œ", "oe", "æ", "ae")
	return r.Replace(strings.ToLower(s))
}
