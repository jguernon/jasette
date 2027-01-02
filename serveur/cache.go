// The server cache: the latest conversation lists and the latest
// messages of each conversation, per service (PROTOCOLE.md, §5.8).
//
//   - The `conversations` lists (inbox and archive) are replayed to
//     each client that connects, after the service state.
//   - Messages: at most cacheConvsMax conversations × cacheMsgsMax
//     messages, kept up to date by bridge events (`messages`,
//     `message` — reactions, edits, unsends and receipts included —,
//     `deleted`). A client's `messages` request (without `before`) gets
//     the cached copy right away, marked `"cache":true`, then the
//     bridge's reply, as before.
//   - Preloading (prechargeur) itself requests the messages of recent
//     and marked conversations, one at a time. Its replies go only
//     to the cache, never to clients; no bridge marks a conversation
//     as read on a `messages` command (only on `read`, which the
//     server never sends on its own).
//
// On disk: <data>/serveur/cache-<service>.json (0600, written by
// rename, at most every 5 seconds). Never served by `get`.
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	cacheConvsMax    = 200 // conversations kept per service
	cacheMsgsMax     = 60  // messages kept per conversation
	prechargeNombre  = 30  // the most recent conversations
	prechargeCompte  = 40  // messages requested per conversation
	prechargePause   = 1500 * time.Millisecond
	prechargeDelai   = 45 * time.Second // maximum wait for a reply
	prechargeAttente = 3 * time.Second  // before a pass: the bridge settles in
)

// Discord forbids "self-bots": its bridge preloads less, and more slowly,
// like someone opening a few conversations by hand.
var prechargeParService = map[string]struct {
	nombre, compte, total int
	pause                 time.Duration
}{
	"discord": {nombre: 8, compte: 30, total: 15, pause: 4 * time.Second},
	// Reddit: same caution (no official API for chat).
	"reddit": {nombre: 8, compte: 30, total: 15, pause: 4 * time.Second},
	// TikTok (experimental): no official API; same measure as LinkedIn.
	"tiktok": {nombre: 5, compte: 20, total: 10, pause: 6 * time.Second},
	// LinkedIn: watches for automation; few conversations, small
	// pages, long pauses.
	"linkedin": {nombre: 5, compte: 20, total: 10, pause: 6 * time.Second},
	// Threads: private web requests, quickly rate-limited by Meta.
	"threads": {nombre: 5, compte: 20, total: 10, pause: 6 * time.Second},
	// Slack: a user session (like app.slack.com), Web API tier limits.
	"slack": {nombre: 8, compte: 30, total: 15, pause: 4 * time.Second},
	// GroupMe: public API, generous.
	"groupme": {nombre: 8, compte: 30, total: 15, pause: 2 * time.Second},
	// IRC: cheap, but most networks keep no history (the bridge only has
	// what it saw); private conversations only, as always (never large).
	"irc":    {nombre: 8, compte: 40, total: 15, pause: 1 * time.Second},
	"matrix": {nombre: 8, compte: 30, total: 15, pause: 2 * time.Second},
	// Mastodon: instance rate limits (300 requests / 5 min).
	"mastodon": {nombre: 5, compte: 20, total: 10, pause: 3 * time.Second},
	"xmpp":     {nombre: 8, compte: 30, total: 15, pause: 2 * time.Second},
	"zulip":    {nombre: 8, compte: 30, total: 15, pause: 2 * time.Second},
	// Snapchat (experimental): the bridge only answers from what its helper
	// decrypted at start-up (20 conversations × 30 messages, never more) and
	// ignores `auto` reads; still, the slowest pace of all.
	"snapchat": {nombre: 20, compte: 30, total: 20, pause: 4 * time.Second},
}

// reglagesPrecharge: number of recent conversations, messages per
// conversation, max total (marked included, 0 = no limit) and pause.
func reglagesPrecharge(svc string) (nombre, compte, total int, pause time.Duration) {
	if r, ok := prechargeParService[svc]; ok {
		return r.nombre, r.compte, r.total, r.pause
	}
	return prechargeNombre, prechargeCompte, 0, prechargePause
}

const (
	demandeDuree  = 90 * time.Second // a client request with no reply is forgotten
	cacheEcriture = 5 * time.Second
)

// A kept message: the bridge's line as is, and what's needed to order it.
type msgCache struct {
	removed bool
	id      string
	tmp     string
	time    int64
	brut    json.RawMessage
}

type convCache struct {
	items []msgCache // oldest to newest
	more  bool
	maj   int64 // ms: last update (for eviction)
	// A page was received from the bridge since it started: the copy is up
	// to date (events keep it so afterwards). Not kept on disk.
	session bool
}

type Cache struct {
	mu     sync.Mutex
	svc    string
	chemin string
	// The bridge's last `conversations` line: "inbox" and "archive".
	listes map[string]json.RawMessage
	convs  map[string]*convCache
	sale   bool
	// When the bridge last sent the inbox (not kept on disk): the MCP
	// requests it again if it is stale.
	listeMaj time.Time
}

type fichierCache struct {
	Version int                        `json:"version"`
	Listes  map[string]json.RawMessage `json:"listes"`
	Convs   map[string]convFichier     `json:"convs"`
}

type convFichier struct {
	More  bool              `json:"more"`
	Maj   int64             `json:"maj"`
	Items []json.RawMessage `json:"items"`
}

// teteMsg: what's needed from a message to order it.
type teteMsg struct {
	System string `json:"system,omitempty"`
	ID     string `json:"id"`
	TmpID  string `json:"tmp_id"`
	Conv   string `json:"conv"`
	Time   int64  `json:"time"`
}

func lireMsg(brut json.RawMessage) (msgCache, string, bool) {
	var t teteMsg
	if json.Unmarshal(brut, &t) != nil || t.ID == "" {
		return msgCache{}, "", false
	}
	if t.System == "deleted" {
		// Only keep the identity needed for reconciliation after a reconnect.
		t.TmpID = ""
		brut, _ = json.Marshal(t)
	}
	return msgCache{removed: t.System == "deleted", id: t.ID, tmp: t.TmpID, time: t.Time, brut: brut}, t.Conv, true
}

func cachePath(svc string) string { return filepath.Join(serveurDir(), "cache-"+svc+".json") }

// chargerCache reads a service's cache (empty if missing or unreadable)
// and starts its periodic write.
func chargerCache(svc string) *Cache {
	c := lireCache(svc)
	go c.ecrivain()
	return c
}

func lireCache(svc string) *Cache {
	c := &Cache{svc: svc, chemin: cachePath(svc), listes: map[string]json.RawMessage{}, convs: map[string]*convCache{}}
	if data, err := os.ReadFile(c.chemin); err == nil {
		var f fichierCache
		if json.Unmarshal(data, &f) == nil && f.Version == 1 {
			for k, v := range f.Listes {
				if k == "inbox" || k == "archive" {
					c.listes[k] = v
				}
			}
			for id, e := range f.Convs {
				cc := &convCache{more: e.More, maj: e.Maj}
				for _, b := range e.Items {
					if m, _, ok := lireMsg(b); ok {
						cc.items = append(cc.items, m)
					}
				}
				trierMsgs(cc.items)
				c.convs[id] = cc
			}
			c.borner()
		} else {
			logf("[%s] cache illisible : ignoré", svc)
		}
	}
	return c
}

func (c *Cache) ecrivain() {
	for range time.Tick(cacheEcriture) {
		c.garder()
	}
}

// garder writes the file if it changed.
func (c *Cache) garder() {
	c.mu.Lock()
	if !c.sale {
		c.mu.Unlock()
		return
	}
	c.sale = false
	f := fichierCache{Version: 1, Listes: map[string]json.RawMessage{}, Convs: map[string]convFichier{}}
	for k, v := range c.listes {
		f.Listes[k] = v
	}
	for id, e := range c.convs {
		cf := convFichier{More: e.more, Maj: e.maj, Items: make([]json.RawMessage, 0, len(e.items))}
		for _, m := range e.items {
			cf.Items = append(cf.Items, m.brut)
		}
		f.Convs[id] = cf
	}
	data, err := json.Marshal(f)
	c.mu.Unlock()
	if err != nil {
		return
	}
	if err := ecrireAtomique(c.chemin, data); err != nil {
		logf("[%s] cache : écriture impossible : %v", c.svc, err)
	}
}

func trierMsgs(l []msgCache) {
	sort.SliceStable(l, func(i, j int) bool { return l[i].time < l[j].time })
}

// borner: at most cacheConvsMax conversations (the least recently updated
// ones go). Call under c.mu.
func (c *Cache) borner() {
	if len(c.convs) <= cacheConvsMax {
		return
	}
	type paire struct {
		id  string
		maj int64
	}
	var l []paire
	for id, e := range c.convs {
		l = append(l, paire{id, e.maj})
	}
	sort.Slice(l, func(i, j int) bool { return l[i].maj > l[j].maj })
	for _, p := range l[cacheConvsMax:] {
		delete(c.convs, p.id)
	}
}

// tronquer: the cacheMsgsMax most recent; true if some are now missing.
func tronquer(l []msgCache) ([]msgCache, bool) {
	if len(l) <= cacheMsgsMax {
		return l, false
	}
	return append([]msgCache(nil), l[len(l)-cacheMsgsMax:]...), true
}

// ---- Bridge events (under srv.mu, then c.mu) ----

// liste: a `conversations` line from the bridge (inbox or archive).
func (c *Cache) liste(ligne []byte, archive bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cle := "inbox"
	if archive {
		cle = "archive"
	}
	c.listes[cle] = append(json.RawMessage(nil), ligne...)
	if !archive {
		c.listeMaj = time.Now()
	}
	c.sale = true
}

// majConv: a `conversation` event (a new or changed conversation)
// updates the kept list, for replay.
func (c *Cache) majConv(ligne []byte) {
	var ev struct {
		Item json.RawMessage `json:"item"`
	}
	if json.Unmarshal(ligne, &ev) != nil || len(ev.Item) == 0 {
		return
	}
	var t struct {
		ID       string `json:"id"`
		Time     int64  `json:"time"`
		Archived bool   `json:"archived"`
	}
	if json.Unmarshal(ev.Item, &t) != nil || t.ID == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, cle := range []string{"inbox", "archive"} {
		dedans := (cle == "archive") == t.Archived
		c.remplacerDansListe(cle, t.ID, ev.Item, t.Time, dedans)
	}
}

// remplacerDansListe removes `id` from the kept list `cle` and, if `ajouter`,
// puts it back in its place (newest to oldest). Under c.mu.
func (c *Cache) remplacerDansListe(cle, id string, item json.RawMessage, temps int64, ajouter bool) {
	brute, ok := c.listes[cle]
	if !ok {
		return // no list: the bridge will send it whole
	}
	var ev map[string]json.RawMessage
	if json.Unmarshal(brute, &ev) != nil {
		return
	}
	var items []json.RawMessage
	_ = json.Unmarshal(ev["items"], &items)
	garde := make([]json.RawMessage, 0, len(items)+1)
	place := -1
	for _, it := range items {
		var t struct {
			ID   string `json:"id"`
			Time int64  `json:"time"`
		}
		_ = json.Unmarshal(it, &t)
		if t.ID == id {
			continue
		}
		if ajouter && place < 0 && t.Time < temps {
			place = len(garde)
			garde = append(garde, item)
		}
		garde = append(garde, it)
	}
	if ajouter && place < 0 {
		garde = append(garde, item)
	}
	ev["items"], _ = json.Marshal(garde)
	if b, err := json.Marshal(ev); err == nil {
		c.listes[cle] = b
		c.sale = true
	}
}

// page: a `messages` reply from the bridge. The newest page replaces what
// we had in its range; we keep what is newer than it (arrived in the
// meantime) and what extends it into the past (if it touches the copy).
// An older page (`older`) is ignored.
func (c *Cache) page(ligne []byte) {
	var ev struct {
		Conv  string            `json:"conv"`
		Items []json.RawMessage `json:"items"`
		Older bool              `json:"older"`
		More  bool              `json:"more"`
	}
	if json.Unmarshal(ligne, &ev) != nil || ev.Conv == "" {
		return
	}
	var nouveaux []msgCache
	for _, b := range ev.Items {
		if m, conv, ok := lireMsg(b); ok && (conv == "" || conv == ev.Conv) {
			nouveaux = append(nouveaux, m)
		}
	}
	trierMsgs(nouveaux)
	c.mu.Lock()
	defer c.mu.Unlock()
	anc := c.convs[ev.Conv]
	if ev.Older {
		// An older page: the copy keeps the newest messages, it would gain
		// nothing from it (and might get a gap).
		return
	}
	var l []msgCache
	if anc != nil {
		l = fusionnerPage(anc.items, nouveaux)
	} else {
		l = nouveaux
	}
	l, coupe := tronquer(l)
	if anc == nil {
		anc = &convCache{}
		c.convs[ev.Conv] = anc
	}
	anc.items, anc.more, anc.maj, anc.session = l, ev.More || coupe, time.Now().UnixMilli(), true
	c.sale = true
	c.borner()
}

// fusionnerPage: `page` (sorted) is authoritative in its range; from `anc`
// we keep what is newer than it and, if it touches `anc` (its oldest
// message is there), what is older. No duplicate ids.
func fusionnerPage(anc, page []msgCache) []msgCache {
	if len(page) == 0 {
		return nil
	}
	ids := make(map[string]int, len(page))
	for i, m := range page {
		ids[m.id] = i
	}
	premier, dernier := page[0], page[len(page)-1]
	var avant, apres []msgCache
	touche := false
	for _, m := range anc {
		if m.id == premier.id {
			touche = true
		}
	}
	for _, m := range anc {
		if i, found := ids[m.id]; found {
			if m.removed {
				page[i] = m
			}
			continue
		}
		switch {
		case m.time > dernier.time:
			apres = append(apres, m)
		case touche && m.time < premier.time:
			avant = append(avant, m)
		}
	}
	r := make([]msgCache, 0, len(avant)+len(page)+len(apres))
	r = append(append(append(r, avant...), page...), apres...)
	trierMsgs(r)
	return r
}

// message: a `message` event (new, reaction, edit, unsend, receipt)
// updates an already kept conversation. A conversation absent from
// the cache doesn't enter it through a single message: it would be
// incomplete.
func (c *Cache) message(ligne []byte) {
	var ev struct {
		Item json.RawMessage `json:"item"`
	}
	if json.Unmarshal(ligne, &ev) != nil {
		return
	}
	m, conv, ok := lireMsg(ev.Item)
	if !ok || conv == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.convs[conv]
	if e == nil {
		return
	}
	trouve := false
	for i, x := range e.items {
		if x.id == m.id || (m.tmp != "" && x.tmp == m.tmp) {
			if x.removed {
				return
			}
			if m.removed && m.time == 0 {
				m.time = x.time
				m.brut, _ = json.Marshal(teteMsg{System: "deleted", ID: m.id, Conv: conv, Time: m.time})
			}
			e.items[i] = m
			trouve = true
			break
		}
	}
	if !trouve {
		e.items = append(e.items, m)
	}
	trierMsgs(e.items)
	var coupe bool
	e.items, coupe = tronquer(e.items)
	e.more = e.more || coupe
	e.maj = time.Now().UnixMilli()
	c.sale = true
}

// oublier: a deleted conversation (`deleted`).
func (c *Cache) oublier(conv string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.convs, conv)
	for _, cle := range []string{"inbox", "archive"} {
		c.remplacerDansListe(cle, conv, nil, 0, false)
	}
	c.sale = true
}

// vider: the account is unlinked (`unpaired`); nothing of it remains.
func (c *Cache) vider() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.convs) == 0 && len(c.listes) == 0 {
		return
	}
	c.convs = map[string]*convCache{}
	c.listes = map[string]json.RawMessage{}
	c.sale = true
}

// nouvelleSession: the bridge was restarted; the copies must be
// requested again before being considered up to date.
func (c *Cache) nouvelleSession() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range c.convs {
		e.session = false
	}
}

// ---- For clients ----

// listesRejeu: the kept `conversations` lines (inbox, then archive).
func (c *Cache) listesRejeu() [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	var r [][]byte
	for _, cle := range []string{"inbox", "archive"} {
		if l, ok := c.listes[cle]; ok {
			r = append(r, l)
		}
	}
	return r
}

// reponse: the `messages` line to give a client right away, marked
// "cache":true, or nil. Only an up-to-date copy (a page received from the
// bridge since it started, then followed by events).
func (c *Cache) reponse(conv string, count int) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.convs[conv]
	if e == nil || !e.session {
		return nil
	}
	items := e.items
	more := e.more
	if count > 0 && len(items) > count {
		items = items[len(items)-count:]
		more = true
	}
	bruts := make([]json.RawMessage, 0, len(items))
	for _, m := range items {
		bruts = append(bruts, m.brut)
	}
	t, err := json.Marshal(map[string]any{
		"ev": "messages", "conv": conv, "items": bruts, "older": false, "more": more, "cache": true,
	})
	if err != nil {
		return nil
	}
	return t
}

// ---- Preloading ----

type candidat struct {
	conv string
	time int64
}

// candidats: the conversations to preload, in order: the prechargeNombre
// most recent from the inbox, then the marked ones (`marquees`, ids
// without prefix) present in the lists. Only those whose copy is
// missing or no longer up to date.
func (c *Cache) candidats(marquees []string, nombre, total int) []candidat {
	c.mu.Lock()
	defer c.mu.Unlock()
	connues := map[string]int64{}
	var boite []candidat
	for _, cle := range []string{"inbox", "archive"} {
		var ev struct {
			Items []struct {
				ID    string `json:"id"`
				Time  int64  `json:"time"`
				Large bool   `json:"large"`
			} `json:"items"`
		}
		if json.Unmarshal(c.listes[cle], &ev) != nil {
			continue
		}
		for _, it := range ev.Items {
			// A large space (Discord server channel, Telegram channel…:
			// PROTOCOLE.md §5.13) is never preloaded, even if marked:
			// its history is only requested when opened.
			if it.ID == "" || it.Large {
				continue
			}
			connues[it.ID] = it.Time
			if cle == "inbox" {
				boite = append(boite, candidat{it.ID, it.Time})
			}
		}
	}
	sort.SliceStable(boite, func(i, j int) bool { return boite[i].time > boite[j].time })
	if len(boite) > nombre {
		boite = boite[:nombre]
	}
	for _, id := range marquees {
		if t, ok := connues[id]; ok {
			boite = append(boite, candidat{id, t})
		}
	}
	var r []candidat
	vus := map[string]bool{}
	for _, k := range boite {
		if vus[k.conv] {
			continue
		}
		vus[k.conv] = true
		if !c.aJourVerrouille(k.conv, k.time) {
			r = append(r, k)
		}
	}
	if total > 0 && len(r) > total {
		r = r[:total]
	}
	return r
}

func (c *Cache) aJour(conv string, temps int64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.aJourVerrouille(conv, temps)
}

// aJourVerrouille: copy received since the bridge started and that has
// the last message announced by the list.
func (c *Cache) aJourVerrouille(conv string, temps int64) bool {
	e := c.convs[conv]
	if e == nil || !e.session {
		return false
	}
	if len(e.items) == 0 {
		return true
	}
	return e.items[len(e.items)-1].time >= temps
}

// idsDuService: the ids of a marks list that belong to this service, without
// their prefix (Google: those with no known prefix).
func idsDuService(liste []string, svc string) []string {
	prefixe := prefixeService[svc]
	var r []string
	for _, id := range liste {
		if prefixe != "" {
			if strings.HasPrefix(id, prefixe) {
				r = append(r, strings.TrimPrefix(id, prefixe))
			}
			continue
		}
		autre := false
		for s, p := range prefixeService {
			if s != svc && p != "" && strings.HasPrefix(id, p) {
				autre = true
				break
			}
		}
		if !autre {
			r = append(r, id)
		}
	}
	return r
}

// declencher: a preload pass is due (non-blocking).
func (p *Pont) declencher() {
	select {
	case p.aPrecharger <- struct{}{}:
	default:
	}
}

// prechargeur: a bridge's preload goroutine. One pass at a time;
// one conversation at a time, with a pause in between.
func (p *Pont) prechargeur() {
	for range p.aPrecharger {
		time.Sleep(prechargeAttente)
		select { // the triggers that arrived while waiting: a single pass
		case <-p.aPrecharger:
		default:
		}
		p.passePrecharge()
	}
}

func (p *Pont) passePrecharge() {
	srv := p.srv
	srv.mu.Lock()
	pret := p.pret
	var marquees []string
	for _, l := range [][]string{srv.marques.Head, srv.marques.Favoris, srv.marques.Epingles} {
		marquees = append(marquees, idsDuService(l, p.svc)...)
	}
	srv.mu.Unlock()
	if !pret {
		return
	}
	nombre, compte, total, pause := reglagesPrecharge(p.svc)
	liste := p.cache.candidats(marquees, nombre, total)
	if len(liste) == 0 {
		return
	}
	logf("[%s] préchargement de %d conversation(s)", p.svc, len(liste))
	faits := 0
	for _, k := range liste {
		// A client may have opened it in the meantime.
		if p.cache.aJour(k.conv, k.time) {
			continue
		}
		srv.mu.Lock()
		if !p.pret {
			srv.mu.Unlock()
			logf("[%s] préchargement interrompu (service pas prêt)", p.svc)
			return
		}
		select { // a leftover end from a previous request
		case <-p.prechargeFini:
		default:
		}
		p.precharge = k.conv
		srv.mu.Unlock()
		cmd, _ := json.Marshal(map[string]any{"cmd": "messages", "conv": k.conv, "count": compte, "auto": true})
		if err := p.envoyer(cmd); err != nil {
			srv.mu.Lock()
			p.precharge = ""
			srv.mu.Unlock()
			return
		}
		select {
		case <-p.prechargeFini:
			faits++
		case <-time.After(prechargeDelai):
			srv.mu.Lock()
			if p.precharge == k.conv {
				p.precharge = ""
			}
			srv.mu.Unlock()
			logf("[%s] préchargement : pas de réponse", p.svc)
		}
		time.Sleep(pause)
	}
	logf("[%s] préchargement fini (%d/%d)", p.svc, faits, len(liste))
}

// finPrecharge: the reply (or error) of the current preload has
// arrived. Under srv.mu.
func (p *Pont) finPrecharge() {
	p.precharge = ""
	select {
	case p.prechargeFini <- struct{}{}:
	default:
	}
}

// noterDemande: a client awaits the `messages` reply for `conv`. Under srv.mu.
func (p *Pont) noterDemande(conv string) {
	d := p.demandes[conv]
	if time.Since(d.depuis) > demandeDuree {
		d.n = 0
	}
	d.n++
	d.depuis = time.Now()
	p.demandes[conv] = d
}

// cleAncien: the key, in p.demandes, of an older page requested by a
// client (its reply always goes to clients; we note it so as not to
// mistake its possible error for the preload's).
func cleAncien(conv string) string { return conv + "\x00ancien" }

// pourUnClient: is the `messages` reply (not `older`) for `conv` awaited
// by a client? If not, and if it's the preload's, it goes only to
// the cache. Under srv.mu.
func (p *Pont) pourUnClient(conv string) bool {
	if p.prendreDemande(conv) {
		return true
	}
	if p.precharge != "" && p.precharge == conv {
		p.finPrecharge()
		return false
	}
	return true
}

// prendreDemande: is a client awaiting this reply (key of p.demandes)?
// If so, it goes to it (one fewer to wait for). Under srv.mu.
func (p *Pont) prendreDemande(cle string) bool {
	d, ok := p.demandes[cle]
	if !ok {
		return false
	}
	if d.n > 0 && time.Since(d.depuis) <= demandeDuree {
		d.n--
		if d.n == 0 {
			delete(p.demandes, cle)
		} else {
			p.demandes[cle] = d
		}
		return true
	}
	delete(p.demandes, cle)
	return false
}

// demandesEnCours: is a client awaiting a `messages` reply? Under srv.mu.
func (p *Pont) demandesEnCours() bool {
	for _, d := range p.demandes {
		if d.n > 0 && time.Since(d.depuis) <= demandeDuree {
			return true
		}
	}
	return false
}
