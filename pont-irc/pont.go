package main

// The bridge's state: networks, conversations, messages in memory and
// their local log (journal/), the conversation list (convs.json).

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxMsgsMemoire = 500  // per conversation, in memory
	maxJournal     = 2000 // per conversation, on disk
	maxPage        = 100
	maxConvs       = 200 // private conversations in the list
)

type Pont struct {
	ctx context.Context

	mu       sync.Mutex
	reseaux  map[string]*reseau
	ordre    []string
	convs    map[string]*conv
	msgs     map[string][]Message
	charges  map[string]bool // journal loaded into msgs
	pret     bool
	enLogin  bool
	compteur uint64
	sale     bool // convs.json to rewrite
	journMu  sync.Mutex
	sauveMu  sync.Mutex // reseaux.json: snapshot and write together
}

// conv: a channel or a private conversation.
type conv struct {
	ID     string `json:"id"`
	reseau string
	Nom    string `json:"name"` // "#go-nuts" or "Emma" (display case)
	canal  bool

	Sujet    string `json:"topic,omitempty"`
	Dernier  int64  `json:"time"`
	Apercu   string `json:"preview"`
	DeMoi    bool   `json:"from_me"`
	NonLus   int    `json:"unread"`
	Mentions int    `json:"mentions,omitempty"`

	// Channels: joined now (JOIN seen), members (folded nick → nick).
	rejoint bool
	membres map[string]string
	// Kicked or banned: shown read-only until rejoined.
	horsSalon bool
}

func newPont(ctx context.Context) *Pont {
	return &Pont{
		ctx:     ctx,
		reseaux: map[string]*reseau{},
		convs:   map[string]*conv{},
		msgs:    map[string][]Message{},
		charges: map[string]bool{},
	}
}

func (p *Pont) start() {
	confs, err := chargerReseaux()
	if err != nil || len(confs) == 0 {
		emitState("unpaired")
		p.emitReseaux()
		return
	}
	p.chargerConvs()
	p.mu.Lock()
	for _, c := range confs {
		c := c
		if c.normaliser() != nil {
			continue
		}
		r := p.nouveauReseau(c)
		p.reseaux[c.ID] = r
		p.ordre = append(p.ordre, c.ID)
		for _, s := range c.Salons {
			cv := p.convPour(r, s.Nom, true)
			cv.rejoint = false
		}
	}
	p.mu.Unlock()
	emitState("connecting")
	p.emitReseaux()
	p.emitAccount()
	go p.sauvegardes()
	p.mu.Lock()
	l := make([]*reseau, 0, len(p.ordre))
	for _, id := range p.ordre {
		l = append(l, p.reseaux[id])
	}
	p.mu.Unlock()
	for _, r := range l {
		go p.demarrerReseau(r)
	}
}

// ---- Conversations ----

// convID: "<network>/<folded name>". Call with p.mu held.
func (r *reseau) convID(nom string) string { return r.conf.ID + "/" + r.plier(nom) }

// convPour: the conversation of this channel or nick, created if needed.
// Call with p.mu held.
func (p *Pont) convPour(r *reseau, nom string, canal bool) *conv {
	id := r.convID(nom)
	c := p.convs[id]
	if c == nil {
		c = &conv{ID: id, Nom: nom, membres: map[string]string{}}
		p.convs[id] = c
		p.sale = true
	}
	c.reseau, c.canal = r.conf.ID, canal
	if c.membres == nil {
		c.membres = map[string]string{}
	}
	return c
}

func (p *Pont) convOut(c *conv) Conversation { // call with p.mu held
	out := Conversation{
		ID: c.ID, Name: c.Nom, Preview: c.Apercu, FromMe: c.DeMoi, Time: c.Dernier,
		Unread: c.NonLus > 0, Members: []string{},
	}
	if r := p.reseaux[c.reseau]; r != nil && c.canal {
		out.Group, out.Large, out.Kind = true, true, "irc_channel"
		out.Parent, out.ParentName = "n:"+r.conf.ID, r.conf.Nom
		out.Topic = c.Sujet
		out.ReadOnly = c.horsSalon
		if c.NonLus > 0 {
			out.Mentions = c.Mentions
		}
	}
	return out
}

func (p *Pont) sortedConvs() []Conversation {
	p.mu.Lock()
	defer p.mu.Unlock()
	var prives, salons []Conversation
	for _, c := range p.convs {
		if p.reseaux[c.reseau] == nil {
			continue
		}
		if c.canal {
			salons = append(salons, p.convOut(c))
		} else {
			prives = append(prives, p.convOut(c))
		}
	}
	sort.Slice(prives, func(i, j int) bool { return prives[i].Time > prives[j].Time })
	if len(prives) > maxConvs {
		prives = prives[:maxConvs]
	}
	sort.Slice(salons, func(i, j int) bool { return salons[i].Name < salons[j].Name })
	if prives == nil {
		prives = []Conversation{}
	}
	return append(prives, salons...)
}

func (p *Pont) listConversations(archive bool) {
	if archive {
		emit("conversations", map[string]any{"items": []Conversation{}, "folder": "archive"})
		return
	}
	emit("conversations", map[string]any{"items": p.sortedConvs()})
}

func (p *Pont) emitConv(id string, open bool) {
	p.mu.Lock()
	c := p.convs[id]
	if c == nil {
		p.mu.Unlock()
		return
	}
	item := p.convOut(c)
	p.mu.Unlock()
	ev := map[string]any{"item": item}
	if open {
		ev["open"] = true
	}
	emit("conversation", ev)
}

// oublierConv: the conversation, its messages and its log.
func (p *Pont) oublierConv(id string) {
	p.mu.Lock()
	delete(p.convs, id)
	delete(p.msgs, id)
	delete(p.charges, id)
	p.sale = true
	p.mu.Unlock()
	_ = os.Remove(cheminJournal(id))
}

// ---- convs.json: the list (private conversations and previews) ----

func cheminConvs() string { return filepath.Join(ircDir(), "convs.json") }

type convDisque struct {
	conv
	Reseau string `json:"network"`
	Canal  bool   `json:"channel"`
}

func (p *Pont) chargerConvs() {
	b, err := os.ReadFile(cheminConvs())
	if err != nil {
		return
	}
	var l []convDisque
	if json.Unmarshal(b, &l) != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, d := range l {
		c := d.conv
		c.reseau, c.canal = d.Reseau, d.Canal
		c.membres = map[string]string{}
		cc := c
		p.convs[c.ID] = &cc
	}
}

func (p *Pont) sauverConvs() {
	p.mu.Lock()
	if !p.sale {
		p.mu.Unlock()
		return
	}
	p.sale = false
	l := make([]convDisque, 0, len(p.convs))
	for _, c := range p.convs {
		if p.reseaux[c.reseau] == nil {
			continue
		}
		l = append(l, convDisque{conv: *c, Reseau: c.reseau, Canal: c.canal})
	}
	p.mu.Unlock()
	sort.Slice(l, func(i, j int) bool { return l[i].ID < l[j].ID })
	b, _ := json.Marshal(l)
	if err := writeWhole(cheminConvs(), b); err != nil {
		log.Warn().Str("err", err.Error()).Msg("convs.json")
	}
}

// sauvegardes: convs.json every few seconds when it changed.
func (p *Pont) sauvegardes() {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			p.sauverConvs()
		case <-p.ctx.Done():
			return
		}
	}
}

// ---- Messages: memory and local log ----

func cheminJournal(conv string) string {
	return filepath.Join(ircDir(), "journal", hashName(conv)+".jsonl")
}

// chargerJournal: a conversation's log, once. The latest line of an id
// wins (a reaction, a removal rewrite the message).
func (p *Pont) chargerJournal(convID string) {
	p.mu.Lock()
	if p.charges[convID] {
		p.mu.Unlock()
		return
	}
	p.charges[convID] = true
	p.mu.Unlock()
	p.journMu.Lock()
	defer p.journMu.Unlock()
	f, err := os.Open(cheminJournal(convID))
	if err != nil {
		return
	}
	var lus []Message
	idx := map[string]int{}
	lignes := 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		lignes++
		var m Message
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.ID == "" {
			continue
		}
		if i, ok := idx[m.ID]; ok {
			lus[i] = m
			continue
		}
		idx[m.ID] = len(lus)
		lus = append(lus, m)
	}
	_ = f.Close()
	sort.SliceStable(lus, func(i, j int) bool { return lus[i].Time < lus[j].Time })
	if len(lus) > maxJournal {
		lus = lus[len(lus)-maxJournal:]
	}
	if lignes > 2*maxJournal {
		// Compact: one line per message, the last maxJournal.
		var b strings.Builder
		for _, m := range lus {
			j, _ := json.Marshal(m)
			b.Write(j)
			b.WriteByte('\n')
		}
		_ = writeWhole(cheminJournal(convID), []byte(b.String()))
	}
	p.mu.Lock()
	for _, m := range lus {
		p.garder(m)
	}
	p.mu.Unlock()
}

// journaliser: appends the message's current state to its log.
func (p *Pont) journaliser(m Message) {
	j, err := json.Marshal(m)
	if err != nil {
		return
	}
	p.journMu.Lock()
	defer p.journMu.Unlock()
	chemin := cheminJournal(m.Conv)
	_ = os.MkdirAll(filepath.Dir(chemin), 0o700)
	f, err := os.OpenFile(chemin, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		log.Warn().Str("err", err.Error()).Msg("journal")
		return
	}
	_, _ = f.Write(append(j, '\n'))
	_ = f.Close()
}

// garder keeps (or replaces) a message in memory, sorted by time.
// Call with p.mu held.
func (p *Pont) garder(m Message) {
	l := p.msgs[m.Conv]
	for i := len(l) - 1; i >= 0 && i >= len(l)-maxMsgsMemoire; i-- {
		if l[i].ID == m.ID {
			l[i] = m
			return
		}
	}
	i := sort.Search(len(l), func(i int) bool { return l[i].Time > m.Time })
	l = append(l, Message{})
	copy(l[i+1:], l[i:])
	l[i] = m
	if len(l) > maxMsgsMemoire {
		l = l[len(l)-maxMsgsMemoire:]
	}
	p.msgs[m.Conv] = l
}

func (p *Pont) retrouver(convID, id string) *Message { // call with p.mu held
	l := p.msgs[convID]
	for i := len(l) - 1; i >= 0; i-- {
		if l[i].ID == id {
			return &l[i]
		}
	}
	return nil
}

// page: messages before "before" (an id, or nothing for the latest).
func (p *Pont) page(convID, before string, count int) ([]Message, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.msgs[convID]
	end := len(l)
	if before != "" {
		for i := range l {
			if l[i].ID == before {
				end = i
				break
			}
		}
	}
	start := max(0, end-count)
	return append([]Message{}, l[start:end]...), start > 0
}

func (p *Pont) nouvelID() string { // call with p.mu held
	p.compteur++
	return "local-" + time.Now().UTC().Format("20060102T150405.000") + "-" + itoa(int(p.compteur))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// ---- End ----

func (p *Pont) unpair() {
	p.mu.Lock()
	l := make([]*reseau, 0, len(p.reseaux))
	for _, r := range p.reseaux {
		l = append(l, r)
	}
	p.mu.Unlock()
	var wg sync.WaitGroup
	for _, r := range l {
		wg.Add(1)
		go func() { defer wg.Done(); r.arreter() }()
	}
	wg.Wait()
	p.mu.Lock()
	p.reseaux, p.ordre = map[string]*reseau{}, nil
	p.convs, p.msgs, p.charges = map[string]*conv{}, map[string][]Message{}, map[string]bool{}
	p.pret, p.sale = false, false
	p.mu.Unlock()
	_ = os.Remove(cheminReseaux())
	_ = os.Remove(cheminConvs())
	_ = os.RemoveAll(filepath.Join(ircDir(), "journal"))
	p.emitReseaux()
	emitState("unpaired")
}

func (p *Pont) shutdown() {
	p.sauverConvs()
	p.mu.Lock()
	l := make([]*reseau, 0, len(p.reseaux))
	for _, r := range p.reseaux {
		l = append(l, r)
	}
	p.mu.Unlock()
	var wg sync.WaitGroup
	for _, r := range l {
		wg.Add(1)
		go func() { defer wg.Done(); r.arreter() }()
	}
	wg.Wait()
}
