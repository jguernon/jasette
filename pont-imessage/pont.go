package main

// The bridge's state: access to chat.db, the conversation list, history,
// news (polling), sending, attachments, search.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	listeMax      = 300                     // conversations sent in the list
	sondage       = 1500 * time.Millisecond // chat.db polling
	nonLusFenetre = 90 * 24 * time.Hour     // unread counted over this window
	recentsSuivis = 300                     // recent messages watched for changes
	attenteAcces  = 10 * time.Second
)

// Full Disk Access: the texts shown to the user (French as in the other
// bridges, English alongside).
const (
	texteFDA            = "Jasette doit pouvoir lire les messages de ce Mac : Réglages Système › Confidentialité et sécurité › Accès complet au disque › ajouter jasette-serveur (et jasette-imessage), puis l'activer."
	texteFDAEn          = "Jasette needs to read this Mac's messages: System Settings › Privacy & Security › Full Disk Access › add jasette-serveur (and jasette-imessage), then turn it on."
	texteSansMessages   = "Messages n'est pas configuré sur ce Mac (aucune base chat.db) : ouvrez Messages et connectez-vous à iMessage."
	texteSansMessagesEn = "Messages is not set up on this Mac (no chat.db): open Messages and sign in to iMessage."
)

type attenteEnvoi struct {
	chat  string // chat guid
	texte string
	tmp   string
	quand time.Time
}

type Pont struct {
	ctx    context.Context
	chemin string

	mu       sync.Mutex
	base     *Base
	contacts *Contacts
	chats    map[int64]*ligneChat
	parGuid  map[string]int64
	dernier  int64            // the last message ROWID handled
	sigs     map[int64]string // recent messages: what may still change
	charges  map[int64]bool   // chats whose history a client asked for
	attentes []attenteEnvoi
	pret     bool
	etat     string // the last state sent (permission: not repeated)
}

func newPont(ctx context.Context, chemin string) *Pont {
	return &Pont{
		ctx: ctx, chemin: chemin,
		chats: map[int64]*ligneChat{}, parGuid: map[string]int64{},
		sigs: map[int64]string{}, charges: map[int64]bool{},
	}
}

func (p *Pont) etatSiChange(etat string, champs map[string]any) {
	p.mu.Lock()
	meme := p.etat == etat
	p.etat = etat
	p.mu.Unlock()
	if meme {
		return
	}
	if champs == nil {
		champs = map[string]any{}
	}
	champs["state"] = etat
	emit("state", champs)
}

// sansAcces: is this error macOS refusing access (TCC)?
func sansAcces(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, fs.ErrPermission) {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "operation not permitted") || strings.Contains(s, "authorization denied") ||
		strings.Contains(s, "permission denied") || strings.Contains(s, "unable to open database")
}

// demarrer: waits for access to chat.db, then follows it. Comes back
// here if access is lost.
func (p *Pont) demarrer() {
	p.etatSiChange("connecting", nil)
	for p.ctx.Err() == nil {
		err := p.ouvrir()
		if err == nil {
			err = p.suivre()
		}
		p.fermer()
		if p.ctx.Err() != nil {
			return
		}
		switch {
		case sansAcces(err):
			log.Warn().Msg("pas d'accès à chat.db : accès complet au disque requis")
			p.etatSiChange("permission", map[string]any{"need": "full_disk_access", "text": texteFDA, "text_en": texteFDAEn})
		case errors.Is(err, fs.ErrNotExist):
			log.Warn().Msg("chat.db absente")
			p.etatSiChange("permission", map[string]any{"need": "messages", "text": texteSansMessages, "text_en": texteSansMessagesEn})
		case err != nil:
			log.Warn().Err(err).Msg("chat.db")
			p.etatSiChange("reconnecting", nil)
		}
		select {
		case <-p.ctx.Done():
			return
		case <-time.After(attenteAcces):
		}
	}
}

func (p *Pont) fermer() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.base != nil {
		p.base.fermer()
		p.base = nil
	}
	p.pret = false
}

// ouvrir: access check (a plain open first: it tells TCC's refusal apart),
// then the database, the contacts, the list.
func (p *Pont) ouvrir() error {
	f, err := os.Open(p.chemin)
	if err != nil {
		return err
	}
	_ = f.Close()
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	b, err := ouvrirBase(ctx, p.chemin)
	if err != nil {
		return err
	}
	dernier, err := b.maxRowid(ctx)
	if err != nil {
		b.fermer()
		return err
	}
	sigs, err := b.signatures(ctx, dernier-recentsSuivis)
	if err != nil {
		b.fermer()
		return err
	}
	contacts := chargerContacts(ctx)
	p.mu.Lock()
	p.base, p.dernier, p.sigs, p.contacts = b, dernier, sigs, contacts
	p.pret = true
	p.mu.Unlock()
	log.Info().Int("contacts", len(contacts.noms)).Msg("chat.db ouverte")
	emit("account", map[string]any{"service": serviceName(), "name": "iMessage", "id": "", "email": ""})
	p.etatSiChange("ready", nil)
	p.emitList()
	return nil
}

func (p *Pont) b() *Base {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.base
}

// ---- Conversations ----

func (p *Pont) nom(handle string) string {
	p.mu.Lock()
	c := p.contacts
	p.mu.Unlock()
	if n := c.nom(handle); n != "" {
		return n
	}
	return handle
}

func (p *Pont) noterChat(c *ligneChat) {
	p.mu.Lock()
	p.chats[c.rowid] = c
	p.parGuid[c.guid] = c.rowid
	p.mu.Unlock()
}

// chatDe: a chat by ROWID, read if unknown (nouveau: just discovered).
func (p *Pont) chatDe(ctx context.Context, b *Base, rowid int64) (c *ligneChat, nouveau bool) {
	p.mu.Lock()
	c = p.chats[rowid]
	p.mu.Unlock()
	if c != nil || rowid == 0 {
		return c, false
	}
	c, err := b.chat(ctx, rowid, "")
	if err != nil {
		return nil, false
	}
	p.noterChat(c)
	return c, true
}

func (p *Pont) chatParGuid(ctx context.Context, b *Base, guid string) *ligneChat {
	p.mu.Lock()
	id, ok := p.parGuid[guid]
	c := p.chats[id]
	p.mu.Unlock()
	if ok && c != nil {
		return c
	}
	c, err := b.chat(ctx, -1, guid)
	if err != nil {
		return nil
	}
	p.noterChat(c)
	return c
}

func (p *Pont) nomChat(c *ligneChat) (string, []string) {
	membres := make([]string, 0, len(c.handles))
	for _, h := range c.handles {
		membres = append(membres, p.nom(h))
	}
	if n := strings.TrimSpace(c.nom); n != "" {
		return n, membres
	}
	if len(membres) > 0 {
		return strings.Join(membres, ", "), membres
	}
	return p.nom(cmp.Or(c.identifiant, c.guid)), membres
}

// convOut: a chat as the interface knows it, with its last message.
func (p *Pont) convOut(c *ligneChat, dernier *ligneMsg, apercu string, nonLus int) Conversation {
	nom, membres := p.nomChat(c)
	out := Conversation{
		ID: c.guid, Name: nom, Members: membres, Group: c.groupe(), Unread: nonLus > 0,
		Time: dateApple(c.derniere), Archived: false, SMS: strings.EqualFold(c.service, "SMS"),
	}
	if !out.Group && len(c.handles) == 1 {
		out.Number = numeroE164(c.handles[0])
	}
	if dernier != nil {
		out.FromMe = dernier.moi
		out.Time = dateApple(dernier.date)
		out.Preview = raccourcir(strings.ReplaceAll(apercu, "\n", " "), 120)
	}
	return out
}

// apercuDe: the preview of a message (text, attachment kind, service text).
func (p *Pont) apercuDe(ctx context.Context, b *Base, m *ligneMsg) string {
	if m.dateRetire != 0 {
		return "🚫 Message retiré"
	}
	if m.typeItem != 0 {
		if t := p.texteAdmin(m); t != "" {
			return t
		}
	}
	if t := m.texteDe(); t != "" {
		return t
	}
	if m.pieces {
		if ps, err := b.pieces(ctx, []int64{m.rowid}); err == nil {
			for _, pc := range ps[m.rowid] {
				if !pc.cache {
					return apercuPiece(mimeDe(pc))
				}
			}
		}
	}
	return ""
}

// convDe: a chat's list entry, read now.
func (p *Pont) convDe(ctx context.Context, b *Base, c *ligneChat, nonLus map[int64]int) Conversation {
	var dernier *ligneMsg
	apercu := ""
	if l, err := b.page(ctx, c.rowid, 0, 1); err == nil && len(l) > 0 {
		dernier = l[0]
		apercu = p.apercuDe(ctx, b, dernier)
	}
	return p.convOut(c, dernier, apercu, nonLus[c.rowid])
}

func (p *Pont) nonLus(ctx context.Context, b *Base) map[int64]int {
	n, err := b.nonLus(ctx, versApple(time.Now().Add(-nonLusFenetre).UnixMilli()))
	if err != nil {
		log.Warn().Err(err).Msg("non lus")
		return map[int64]int{}
	}
	return n
}

func (p *Pont) emitList() {
	b := p.b()
	if b == nil {
		emit("conversations", map[string]any{"items": []Conversation{}})
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	chats, err := b.chats(ctx, listeMax)
	if err != nil {
		log.Warn().Err(err).Msg("liste des conversations")
		emitErr("conversations", fmt.Errorf("liste illisible : %w", err))
		return
	}
	nl := p.nonLus(ctx, b)
	items := make([]Conversation, 0, len(chats))
	for _, c := range chats {
		p.noterChat(c)
		if c.derniere == 0 {
			continue
		}
		items = append(items, p.convDe(ctx, b, c, nl))
	}
	slices.SortStableFunc(items, func(a, b Conversation) int { return cmp.Compare(b.Time, a.Time) })
	emit("conversations", map[string]any{"items": items})
}

func (p *Pont) emitConv(ctx context.Context, b *Base, c *ligneChat, open bool) {
	if fresh, err := b.chat(ctx, c.rowid, ""); err == nil {
		c = fresh
		p.noterChat(c)
	}
	ev := map[string]any{"item": p.convDe(ctx, b, c, p.nonLus(ctx, b))}
	if open {
		ev["open"] = true
	}
	emit("conversation", ev)
}

func (p *Pont) listConversations(archive bool) {
	if archive {
		// Messages has no archives: Jasette's are kept by the interface.
		emit("conversations", map[string]any{"items": []Conversation{}, "folder": "archive"})
		return
	}
	p.emitList()
}

// ---- Messages ----

func mimeDe(pc lignePiece) string {
	m := strings.ToLower(pc.mime)
	if m == "" {
		switch ext := strings.ToLower(filepath.Ext(cmp.Or(pc.nom, pc.fichier))); ext {
		case ".jpg", ".jpeg":
			m = "image/jpeg"
		case ".png":
			m = "image/png"
		case ".gif":
			m = "image/gif"
		case ".heic":
			m = "image/heic"
		case ".mov":
			m = "video/quicktime"
		case ".mp4":
			m = "video/mp4"
		case ".caf":
			m = "audio/x-caf"
		case ".m4a":
			m = "audio/mp4"
		case ".pdf":
			m = "application/pdf"
		default:
			m = "application/octet-stream"
		}
	}
	return m
}

// aConvertir: image formats served as JPEG (clients do not all read them).
func aConvertir(mime string) bool {
	switch mime {
	case "image/heic", "image/heif", "image/tiff":
		return true
	}
	return false
}

// texteAdmin: a group event (item_type), in the shapes the clients
// translate (PROTOCOLE.md §5.14). "" for events not shown.
func (p *Pont) texteAdmin(m *ligneMsg) string {
	a := "Vous"
	if !m.moi {
		a = p.nom(m.handle)
	}
	b := p.nom(m.autreHandle)
	switch m.typeItem {
	case 1:
		if m.autreHandle == "" {
			return ""
		}
		if m.actionGroupe == 1 {
			return fmt.Sprintf("%s a retiré %s", a, b)
		}
		return fmt.Sprintf("%s a ajouté %s", a, b)
	case 2:
		if m.titreGroupe == "" {
			return ""
		}
		return fmt.Sprintf("%s a renommé le groupe « %s »", a, m.titreGroupe)
	case 3:
		switch m.actionGroupe {
		case 0:
			return fmt.Sprintf("%s a quitté le groupe", a)
		case 1:
			return fmt.Sprintf("%s a changé la photo du groupe", a)
		case 2:
			return fmt.Sprintf("%s a retiré la photo du groupe", a)
		}
	}
	return ""
}

// convertir: chat.db rows → messages, with their attachments and the
// reactions found in « reacts » (tapback rows, in ROWID order).
func (p *Pont) convertir(ctx context.Context, b *Base, chat *ligneChat, lignes []*ligneMsg, reacts []*ligneMsg) []Message {
	ids := make([]int64, 0, len(lignes))
	for _, m := range lignes {
		if m.pieces {
			ids = append(ids, m.rowid)
		}
	}
	pieces, err := b.pieces(ctx, ids)
	if err != nil {
		log.Warn().Err(err).Msg("pièces jointes")
	}
	// Reactions: per target, per person, the last tapback wins (a 3xxx removes).
	type cle struct{ cible, qui string }
	etat := map[cle]*ligneMsg{}
	var ordre []cle
	for _, r := range reacts {
		k := cle{guidCible(r.assocGuid), "moi"}
		if !r.moi {
			k.qui = r.handle
		}
		if _, ok := etat[k]; !ok {
			ordre = append(ordre, k)
		}
		etat[k] = r
	}
	parCible := map[string][]Reaction{}
	for _, k := range ordre {
		r := etat[k]
		emoji, ajout, ok := tapback(r.assocType, r.assocEmoji)
		if !ok || !ajout {
			continue
		}
		re := Reaction{Emoji: emoji, FromMe: r.moi, Actor: r.handle}
		if !r.moi {
			re.Sender = p.nom(r.handle)
		}
		parCible[k.cible] = append(parCible[k.cible], re)
	}
	var out []Message
	for _, m := range lignes {
		msg := p.message(chat, m, pieces[m.rowid])
		if msg == nil {
			continue
		}
		msg.Reactions = parCible[m.guid]
		out = append(out, *msg)
	}
	return out
}

func (p *Pont) message(chat *ligneChat, m *ligneMsg, pieces []lignePiece) *Message {
	out := &Message{
		ID: m.guid, Conv: chat.guid, FromMe: m.moi, Time: dateApple(m.date),
		Kind: "imessage", SMS: strings.EqualFold(m.service, "SMS"), Edited: m.dateModif != 0,
	}
	if !m.moi {
		out.Sender, out.SenderID = p.nom(m.handle), m.handle
		out.Status = "INCOMING_COMPLETE"
	} else {
		switch {
		case m.erreur != 0:
			out.Status = "OUTGOING_FAILED"
		case m.dateLue != 0:
			out.Status = "OUTGOING_READ"
		case m.livre || m.dateRecue != 0:
			out.Status = "OUTGOING_DELIVERED"
		default:
			out.Status = "OUTGOING_COMPLETE"
		}
	}
	if m.typeItem != 0 {
		t := p.texteAdmin(m)
		if t == "" {
			return nil
		}
		out.Text, out.Kind, out.Status = t, "admin", "INCOMING_COMPLETE"
		return out
	}
	if m.dateRetire != 0 {
		out.Text, out.System = "🚫 Message retiré", "deleted"
		return out
	}
	out.Text = m.texteDe()
	for _, pc := range pieces {
		if pc.cache || pc.guid == "" {
			continue
		}
		mime := mimeDe(pc)
		nom := cmp.Or(pc.nom, filepath.Base(pc.fichier))
		if aConvertir(mime) {
			mime = "image/jpeg"
			nom = strings.TrimSuffix(nom, filepath.Ext(nom)) + ".jpg"
		}
		out.Attachments = append(out.Attachments, Attachment{MediaID: pc.guid, Mime: mime, Name: nom, Size: pc.taille})
	}
	if out.Text == "" && len(out.Attachments) == 0 {
		// A Messages extension (Apple Pay, game, poll…): nothing to show here.
		out.Text = "(message non pris en charge : ouvre Messages)"
	}
	return out
}

// messages: a conversation's history. Marks nothing as read.
func (p *Pont) messages(cmd Cmd) {
	b := p.b()
	fail := func(err error) {
		log.Warn().Err(err).Msg("historique")
		emit("error", map[string]any{"where": "messages", "conv": cmd.Conv, "text": err.Error()})
	}
	if b == nil {
		fail(errors.New("iMessage n'est pas prêt (not ready)"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	older := cmd.Before != "" || cmd.BeforeT != 0
	chat := p.chatParGuid(ctx, b, cmd.Conv)
	if chat == nil {
		// A conversation created by « new » with no message yet.
		emit("messages", map[string]any{"conv": cmd.Conv, "items": []Message{}, "older": older, "more": false})
		return
	}
	n := int(cmd.Count)
	if n <= 0 {
		n = 50
	}
	n = min(n, 200)
	var avant int64
	if cmd.BeforeT != 0 {
		avant = versApple(cmd.BeforeT)
	}
	if cmd.Before != "" {
		if l, err := b.parGuids(ctx, []string{cmd.Before}); err == nil && len(l) > 0 {
			avant = l[0].date
		}
	}
	lignes, err := b.page(ctx, chat.rowid, avant, n)
	if err != nil {
		fail(err)
		return
	}
	slices.Reverse(lignes)
	var reacts []*ligneMsg
	if len(lignes) > 0 {
		reacts, err = b.reactions(ctx, chat.rowid, lignes[0].date)
		if err != nil {
			log.Warn().Err(err).Msg("réactions")
		}
	}
	items := p.convertir(ctx, b, chat, lignes, reacts)
	if items == nil {
		items = []Message{}
	}
	p.mu.Lock()
	p.charges[chat.rowid] = true
	p.mu.Unlock()
	emit("messages", map[string]any{"conv": cmd.Conv, "items": items, "older": older, "more": len(lignes) >= n})
}

// ---- News ----

// suivre polls chat.db until an error (access lost, database replaced…).
func (p *Pont) suivre() error {
	tic := time.NewTicker(sondage)
	defer tic.Stop()
	tour := 0
	echecs := 0
	for {
		select {
		case <-p.ctx.Done():
			return nil
		case <-tic.C:
		}
		tour++
		err := p.sonder(tour%4 == 0)
		if err != nil {
			echecs++
			log.Warn().Err(err).Int("essais", echecs).Msg("sondage de chat.db")
			if echecs >= 3 || sansAcces(err) {
				return err
			}
			continue
		}
		echecs = 0
		if tour%40 == 0 {
			p.majContacts()
			p.oublierEnvois()
		}
	}
}

func (p *Pont) majContacts() {
	p.mu.Lock()
	avant := p.contacts
	p.mu.Unlock()
	if avant != nil && signatureCarnet(basesCarnet()) == avant.signe {
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	c := chargerContacts(ctx)
	p.mu.Lock()
	p.contacts = c
	p.mu.Unlock()
	log.Info().Int("contacts", len(c.noms)).Msg("carnet d'adresses relu")
	p.emitList()
}

func (p *Pont) oublierEnvois() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.attentes = slices.DeleteFunc(p.attentes, func(a attenteEnvoi) bool { return time.Since(a.quand) > 2*time.Minute })
}

// sonder: the new rows since the last pass; with « changements », also
// the recent messages that changed (delivered, read, edited, retracted).
func (p *Pont) sonder(changements bool) error {
	b := p.b()
	if b == nil {
		return errors.New("base fermée")
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	max, err := b.maxRowid(ctx)
	if err != nil {
		return err
	}
	p.mu.Lock()
	dernier := p.dernier
	p.mu.Unlock()
	if max < dernier {
		// The database was rebuilt (restore, Messages reset): start over.
		p.mu.Lock()
		p.dernier, p.sigs = max, map[int64]string{}
		p.mu.Unlock()
		p.emitList()
		return nil
	}
	if max > dernier {
		lignes, err := b.derniers(ctx, dernier, 500)
		if err != nil {
			return err
		}
		if len(lignes) > 0 {
			p.nouveaux(ctx, b, lignes)
			p.mu.Lock()
			p.dernier = lignes[len(lignes)-1].rowid
			p.mu.Unlock()
		}
	}
	if changements {
		return p.changes(ctx, b)
	}
	return nil
}

// nouveaux: new rows (messages, tapbacks, group events), in order.
func (p *Pont) nouveaux(ctx context.Context, b *Base, lignes []*ligneMsg) {
	majConvs := map[int64]*ligneChat{}
	cibles := map[int64][]string{} // chat → targets of new tapbacks
	for _, m := range lignes {
		chat, nouveau := p.chatDe(ctx, b, m.chat)
		if chat == nil {
			continue
		}
		majConvs[chat.rowid] = chat
		if nouveau {
			log.Info().Msg("nouvelle conversation")
		}
		if m.assocType != 0 {
			if _, _, ok := tapback(m.assocType, m.assocEmoji); ok {
				cibles[chat.rowid] = append(cibles[chat.rowid], guidCible(m.assocGuid))
			}
			continue
		}
		l := p.convertir(ctx, b, chat, []*ligneMsg{m}, nil)
		if len(l) == 0 {
			continue
		}
		msg := l[0]
		if msg.FromMe {
			msg.TmpID = p.prendreEnvoi(chat.guid, msg.Text, len(msg.Attachments) > 0)
		}
		p.mu.Lock()
		p.sigs[m.rowid] = ""
		p.mu.Unlock()
		emit("message", map[string]any{"item": msg})
	}
	for chat, guids := range cibles {
		p.mu.Lock()
		montre := p.charges[chat]
		c := p.chats[chat]
		p.mu.Unlock()
		if !montre || c == nil {
			continue
		}
		p.reemettre(ctx, b, c, guids)
	}
	for _, c := range majConvs {
		p.emitConv(ctx, b, c, false)
	}
}

// reemettre: messages already shown, sent again (reactions, status, edit).
func (p *Pont) reemettre(ctx context.Context, b *Base, c *ligneChat, guids []string) {
	l, err := b.parGuids(ctx, guids)
	if err != nil || len(l) == 0 {
		return
	}
	debut := l[0].date
	for _, m := range l {
		debut = min(debut, m.date)
	}
	reacts, _ := b.reactions(ctx, c.rowid, debut)
	for _, msg := range p.convertir(ctx, b, c, l, reacts) {
		emit("message", map[string]any{"item": msg})
	}
}

// changes: recent messages whose status, text or read state changed.
func (p *Pont) changes(ctx context.Context, b *Base) error {
	p.mu.Lock()
	dernier := p.dernier
	p.mu.Unlock()
	sigs, err := b.signatures(ctx, dernier-recentsSuivis)
	if err != nil {
		return err
	}
	var changes []int64
	p.mu.Lock()
	for id, s := range sigs {
		if avant, ok := p.sigs[id]; ok && avant != s {
			changes = append(changes, id)
		}
	}
	p.sigs = sigs
	p.mu.Unlock()
	if len(changes) == 0 {
		return nil
	}
	l, err := b.parRowids(ctx, changes)
	if err != nil {
		return err
	}
	parChat := map[int64][]string{}
	for _, m := range l {
		parChat[m.chat] = append(parChat[m.chat], m.guid)
	}
	for id, guids := range parChat {
		c, _ := p.chatDe(ctx, b, id)
		if c == nil {
			continue
		}
		p.mu.Lock()
		montre := p.charges[id]
		p.mu.Unlock()
		if montre {
			p.reemettre(ctx, b, c, guids)
		}
		// Read elsewhere (iPhone, Mac): the unread badge follows.
		p.emitConv(ctx, b, c, false)
	}
	return nil
}

// prendreEnvoi: the tmp_id of a message sent from Jasette, recognized by
// its conversation and text.
func (p *Pont) prendreEnvoi(chat, texte string, fichier bool) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, a := range p.attentes {
		if (a.chat == chat || handleDuGuid(a.chat) != "" && handleDuGuid(a.chat) == handleDuGuid(chat)) &&
			(a.texte == texte || fichier && a.texte == "") {
			p.attentes = slices.Delete(p.attentes, i, i+1)
			return a.tmp
		}
	}
	return ""
}

// ---- Sending ----

func (p *Pont) connu(guid string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.parGuid[guid]
	return ok
}

func (p *Pont) send(cmd Cmd) {
	tmp := cmp.Or(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	fail := func(err error) {
		log.Warn().Err(err).Msg("envoi")
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	texte := strings.TrimSpace(cmd.Text)
	if texte == "" {
		fail(errors.New("message vide"))
		return
	}
	if cmd.Conv == "" {
		fail(errors.New("conversation manquante"))
		return
	}
	p.mu.Lock()
	p.attentes = append(p.attentes, attenteEnvoi{chat: cmd.Conv, texte: texte, tmp: tmp, quand: time.Now()})
	p.mu.Unlock()
	if err := envoyerTexte(p.ctx, cmd.Conv, texte, p.connu(cmd.Conv)); err != nil {
		p.prendreEnvoi(cmd.Conv, texte, false)
		fail(err)
		return
	}
	emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true})
}

// sendMedia: the file uploaded to the server (or given by the interface)
// is copied to <data>/imessage/envoi/ (Messages reads it after the
// command returns; the server erases its uploads after an hour), then sent.
func (p *Pont) sendMedia(cmd Cmd) {
	tmp := cmp.Or(cmd.TmpID, fmt.Sprintf("tmp_%d", time.Now().UnixNano()))
	fail := func(err error) {
		log.Warn().Err(err).Msg("envoi de fichier")
		emitErr("send", err)
		emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": false})
	}
	if cmd.Path == "" || cmd.Conv == "" {
		fail(errors.New("fichier ou conversation manquant"))
		return
	}
	dir := filepath.Join(imDir(), "envoi")
	nettoyerEnvois(dir)
	dest := filepath.Join(dir, fmt.Sprintf("%d", time.Now().UnixNano()), filepath.Base(cmd.Path))
	if err := copier(cmd.Path, dest); err != nil {
		fail(fmt.Errorf("fichier illisible : %w", err))
		return
	}
	p.mu.Lock()
	p.attentes = append(p.attentes, attenteEnvoi{chat: cmd.Conv, tmp: tmp, quand: time.Now()})
	p.mu.Unlock()
	if err := envoyerFichier(p.ctx, cmd.Conv, dest, p.connu(cmd.Conv)); err != nil {
		p.prendreEnvoi(cmd.Conv, "", true)
		fail(err)
		return
	}
	emit("sent", map[string]any{"conv": cmd.Conv, "tmp_id": tmp, "ok": true})
	if t := strings.TrimSpace(cmd.Text); t != "" {
		p.send(Cmd{Conv: cmd.Conv, Text: t})
	}
}

// nettoyerEnvois: copies older than a day go.
func nettoyerEnvois(dir string) {
	l, _ := os.ReadDir(dir)
	for _, e := range l {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 24*time.Hour {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
}

func copier(src, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dest + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if e := out.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp, dest)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// ---- Attachments ----

func (p *Pont) download(cmd Cmd) {
	fail := func(err error) {
		log.Warn().Err(err).Msg("pièce jointe")
		emit("media", map[string]any{"media_id": cmd.MediaID, "error": err.Error()})
	}
	dir := filepath.Join(mediaDir(), "pieces")
	if l, _ := filepath.Glob(filepath.Join(dir, hashName(cmd.MediaID)+".*")); len(l) > 0 {
		for _, m := range l {
			if !strings.HasSuffix(m, ".tmp") {
				emit("media", map[string]any{"media_id": cmd.MediaID, "path": m})
				return
			}
		}
	}
	b := p.b()
	if b == nil {
		fail(errors.New("iMessage n'est pas prêt (not ready)"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 3*time.Minute)
	defer annule()
	pc, err := b.piece(ctx, cmd.MediaID)
	if err != nil {
		fail(errors.New("pièce jointe inconnue"))
		return
	}
	src := pc.fichier
	if strings.HasPrefix(src, "~/") {
		home, _ := os.UserHomeDir()
		src = filepath.Join(home, src[2:])
	}
	if _, err := os.Stat(src); err != nil {
		if sansAcces(err) {
			fail(errors.New(texteFDA))
		} else {
			fail(errors.New("pièce jointe pas encore sur ce Mac (iCloud) : ouvrez-la dans Messages (not downloaded to this Mac yet)"))
		}
		return
	}
	mime := mimeDe(*pc)
	if aConvertir(mime) {
		dest := filepath.Join(dir, hashName(cmd.MediaID)+".jpg")
		_ = os.MkdirAll(dir, 0o700)
		tmp := dest + ".tmp"
		c := exec.CommandContext(ctx, "/usr/bin/sips", "-s", "format", "jpeg", src, "--out", tmp)
		if err := c.Run(); err == nil {
			_ = os.Chmod(tmp, 0o600)
			if os.Rename(tmp, dest) == nil {
				emit("media", map[string]any{"media_id": cmd.MediaID, "path": dest})
				return
			}
		}
		_ = os.Remove(tmp)
		log.Warn().Msg("conversion JPEG impossible : fichier d'origine")
	}
	ext := strings.ToLower(filepath.Ext(cmp.Or(pc.fichier, pc.nom)))
	if ext == "" || len(ext) > 6 {
		ext = ".bin"
	}
	dest := filepath.Join(dir, hashName(cmd.MediaID)+ext)
	if err := copier(src, dest); err != nil {
		fail(err)
		return
	}
	emit("media", map[string]any{"media_id": cmd.MediaID, "path": dest})
}

// ---- New conversation, people search ----

func (p *Pont) newChat(cmd Cmd) {
	q := strings.TrimPrefix(strings.TrimSpace(cmp.Or(cmd.Number, cmd.Text, cmd.Conv)), "a:")
	if q == "" {
		return
	}
	b := p.b()
	if b == nil {
		emitErr("new", errors.New("iMessage n'est pas prêt (not ready)"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
	defer annule()
	if c := p.chatParGuid(ctx, b, q); c != nil {
		p.emitConv(ctx, b, c, true)
		return
	}
	// An existing one-to-one conversation with this person?
	cle := cleHandle(q)
	var trouve *ligneChat
	p.mu.Lock()
	for _, c := range p.chats {
		if !c.groupe() && len(c.handles) == 1 && cleHandle(c.handles[0]) == cle {
			if trouve == nil || c.derniere > trouve.derniere {
				trouve = c
			}
		}
	}
	p.mu.Unlock()
	if trouve != nil {
		p.emitConv(ctx, b, trouve, true)
		return
	}
	handle := ""
	if strings.Contains(q, "@") && !strings.ContainsAny(q, " ;") {
		handle = strings.ToLower(q)
	} else {
		handle = numeroE164(q)
	}
	if handle == "" {
		p.search(q)
		return
	}
	// No conversation yet: a provisional one, created by Messages at the
	// first message (sent to the participant, envoi.go).
	nom := p.nom(handle)
	c := Conversation{ID: "iMessage;-;" + handle, Name: nom, Members: []string{nom}, Time: time.Now().UnixMilli(), Number: numeroE164(handle)}
	emit("conversation", map[string]any{"item": c, "open": true})
}

func (p *Pont) search(q string) {
	type item struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	items := []item{}
	defer func() { emit("search", map[string]any{"query": q, "items": items}) }()
	pq := plier(strings.TrimSpace(q))
	if pq == "" {
		return
	}
	vus := map[string]bool{}
	add := func(handle, nom string) {
		k := cleHandle(handle)
		if k == "" || vus[k] {
			return
		}
		vus[k] = true
		if nom == "" || nom == handle {
			items = append(items, item{ID: handle, Name: handle})
		} else {
			items = append(items, item{ID: handle, Name: fmt.Sprintf("%s (%s)", nom, handle)})
		}
	}
	p.mu.Lock()
	contacts := p.contacts
	var handles []string
	for _, c := range p.chats {
		handles = append(handles, c.handles...)
	}
	p.mu.Unlock()
	for _, h := range handles {
		n := contacts.nom(h)
		if strings.Contains(plier(n), pq) || strings.Contains(strings.ToLower(h), pq) {
			add(h, n)
		}
	}
	for h, n := range contacts.chercher(pq) {
		add(h, n)
		if len(items) >= 50 {
			break
		}
	}
}

// searchMessages answers « search_messages »: the messages whose text
// contains « text », newest first, at most « limit ».
func (p *Pont) searchMessages(text string, limit int) {
	items := []map[string]any{}
	defer func() {
		emit("search_messages", map[string]any{"query": text, "items": items})
	}()
	q := plier(strings.TrimSpace(text))
	b := p.b()
	if q == "" || b == nil {
		return
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	ctx, annule := context.WithTimeout(p.ctx, time.Minute)
	defer annule()
	l, err := b.chercher(ctx, motifLike(q), limit)
	if err != nil {
		log.Warn().Err(err).Msg("recherche dans les messages")
		return
	}
	for _, m := range l {
		c, _ := p.chatDe(ctx, b, m.chat)
		if c == nil {
			continue
		}
		sender := ""
		if !m.moi {
			sender = p.nom(m.handle)
		}
		items = append(items, map[string]any{
			"conv": c.guid, "id": m.guid, "text": m.texteDe(), "sender": sender, "time": dateApple(m.date),
			"from_me": m.moi, "fromMe": m.moi,
		})
	}
}
