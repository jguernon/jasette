// Sending to a client: three queues, a single writer.
//
//   - evs: broadcast events (messages, `sent`, states, lists…);
//     never blocking for the broadcast;
//   - reponses: replies to this client only (pong, errors, uploads, MCP,
//     previews, refused or unchanged files);
//   - fichiers: file chunks (`get`).
//
// The first two always go before files, and files are rate-capped:
// a message never waits behind megabytes of images (at most one
// chunk already sent, and the small TCP send
// buffer). `get` requests wait in a bounded queue; beyond that,
// the oldest are dropped (the client will ask again).
package main

import (
	"bytes"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// The rate of file chunks, per client, and the allowed burst.
	debitFichiers = 4 << 20
	seauFichiers  = 512 << 10
	// A client's TCP send buffer (the kernel doubles it): what has gone
	// into the socket can no longer be overtaken by a message.
	tamponEnvoi = 256 << 10
	// Max pending `get` requests per client, and their maximum age.
	getsEnAttenteMax = 48
	getAgeMax        = 90 * time.Second
	// The rate trace: measured over ten seconds, reported above the threshold,
	// at most one line per minute.
	traceFenetre = 10 * time.Second
	traceSeuil   = 1 << 20 // bytes per second
	tracePause   = time.Minute
)

// envoi: a frame to write, and its kind for the trace.
type envoi struct {
	t     []byte
	sorte string
}

// demandeGet: a pending `get`.
type demandeGet struct {
	id     int64
	chemin string
	sha    string
	quand  time.Time
}

// ---- The file rate bucket ----

type seau struct {
	debit, capacite float64
	niveau          float64
	vu              time.Time
}

func nouveauSeau(debit, capacite int) *seau {
	return &seau{debit: float64(debit), capacite: float64(capacite), niveau: float64(capacite)}
}

// attente: how long to wait before being able to send (0: right away).
func (s *seau) attente(now time.Time) time.Duration {
	s.remplir(now)
	if s.niveau > 0 {
		return 0
	}
	return time.Duration(-s.niveau / s.debit * float64(time.Second))
}

func (s *seau) prendre(n int, now time.Time) {
	s.remplir(now)
	s.niveau -= float64(n)
}

func (s *seau) remplir(now time.Time) {
	if !s.vu.IsZero() {
		s.niveau = min(s.capacite, s.niveau+now.Sub(s.vu).Seconds()*s.debit)
	}
	s.vu = now
}

// ---- The rate trace ----

// compteurDebit: the bytes written to a client, per kind, over a
// window; a log line (no content) when it's too much.
type compteurDebit struct {
	debut   time.Time
	total   int
	sortes  map[string]int
	dernier time.Time // the last log line
}

// ajouter counts n bytes; returns the line to log, or "".
func (d *compteurDebit) ajouter(nom, sorte string, n int, now time.Time) string {
	if d.debut.IsZero() {
		d.debut = now
	}
	if d.sortes == nil {
		d.sortes = map[string]int{}
	}
	d.total += n
	d.sortes[sorte] += n
	duree := now.Sub(d.debut)
	if duree < traceFenetre {
		return ""
	}
	ligne := ""
	debit := float64(d.total) / duree.Seconds()
	if debit > traceSeuil && (d.dernier.IsZero() || now.Sub(d.dernier) >= tracePause) {
		type part struct {
			sorte string
			n     int
		}
		var parts []part
		for s, k := range d.sortes {
			parts = append(parts, part{s, k})
		}
		sort.Slice(parts, func(i, j int) bool {
			return parts[i].n > parts[j].n || parts[i].n == parts[j].n && parts[i].sorte < parts[j].sorte
		})
		var detail []string
		for i, p := range parts {
			if i == 3 {
				break
			}
			detail = append(detail, fmt.Sprintf("%s %d %%", p.sorte, p.n*100/max(d.total, 1)))
		}
		ligne = fmt.Sprintf("appareil %q : %.1f Mo/s envoyés sur %d s (%s)", nom, debit/(1<<20), int(duree.Seconds()), strings.Join(detail, ", "))
		d.dernier = now
	}
	d.debut, d.total, d.sortes = now, 0, map[string]int{}
	return ligne
}

// sorteDe: « service/event » of a broadcast frame ({"svc":…,"ev":{"ev":…}}),
// read from its beginning only (nothing of the content).
func sorteDe(t []byte) string {
	tete := t[:min(len(t), 160)]
	if !bytes.HasPrefix(tete, []byte(`{"svc":"`)) {
		if bytes.HasPrefix(tete, []byte(`{"marques"`)) {
			return "marques"
		}
		return "autre"
	}
	reste := tete[len(`{"svc":"`):]
	i := bytes.IndexByte(reste, '"')
	if i < 0 {
		return "autre"
	}
	svc := string(reste[:i])
	ev := "?"
	if j := bytes.Index(reste, []byte(`"ev":"`)); j >= 0 {
		r := reste[j+len(`"ev":"`):]
		if k := bytes.IndexByte(r, '"'); k >= 0 && k < 40 {
			ev = string(r[:k])
		}
	}
	return svc + "/" + ev
}

// ---- The writer ----

// ecrivain: the only one writing to the connection. Events and replies
// go before file chunks, which are rate-capped.
func (c *Client) ecrivain() {
	ping := time.NewTicker(intervallePing)
	defer ping.Stop()
	debit := nouveauSeau(debitFichiers, seauFichiers)
	var trace compteurDebit
	ecrire := func(e envoi) bool {
		_ = c.conn.SetWriteDeadline(time.Now().Add(30 * time.Second))
		if _, err := c.conn.Write(append(e.t, '\n')); err != nil {
			c.fermer()
			return false
		}
		if l := trace.ajouter(c.nom, e.sorte, len(e.t)+1, time.Now()); l != "" {
			logf("%s", l)
		}
		return true
	}
	diffusee := func(t []byte) envoi { return envoi{t, sorteDe(t)} }
	var minuterie *time.Timer
	defer func() {
		if minuterie != nil {
			minuterie.Stop()
		}
	}()
	for {
		// First everything that has priority.
		select {
		case t := <-c.evs:
			if !ecrire(diffusee(t)) {
				return
			}
			continue
		case e := <-c.reponses:
			if !ecrire(e) {
				return
			}
			continue
		case <-c.fini:
			return
		default:
		}
		// Then whatever comes: a file only if the rate allows it.
		var fichiers <-chan envoi
		var reveil <-chan time.Time
		if d := debit.attente(time.Now()); d <= 0 {
			fichiers = c.fichiers
		} else {
			if minuterie == nil {
				minuterie = time.NewTimer(d)
			} else {
				minuterie.Reset(d)
			}
			reveil = minuterie.C
		}
		select {
		case t := <-c.evs:
			if !ecrire(diffusee(t)) {
				return
			}
		case e := <-c.reponses:
			if !ecrire(e) {
				return
			}
		case e := <-fichiers:
			debit.prendre(len(e.t)+1, time.Now())
			if !ecrire(e) {
				return
			}
		case <-reveil:
		case <-ping.C:
			if !ecrire(envoi{fmt.Appendf(nil, `{"ping":%d}`, time.Now().UnixMilli()), "ping"}) {
				return
			}
		case <-c.fini:
			return
		}
		if minuterie != nil && reveil != nil && !minuterie.Stop() {
			select {
			case <-minuterie.C:
			default:
			}
		}
	}
}

// reglerTampon: a small TCP send buffer, so the priority of events
// isn't lost in the kernel queue.
func reglerTampon(brute net.Conn) {
	type avecNetConn interface{ NetConn() net.Conn }
	if a, ok := brute.(avecNetConn); ok {
		brute = a.NetConn()
	}
	if tc, ok := brute.(*net.TCPConn); ok {
		_ = tc.SetWriteBuffer(tamponEnvoi)
	}
}

// ---- File requests ----

// demanderGet: queues a `get` (without blocking command reading).
// Queue too long: the oldest requests are dropped.
func (c *Client) demanderGet(id int64, chemin, sha string) {
	var abandons []int64
	c.muGets.Lock()
	c.getsAttente = append(c.getsAttente, demandeGet{id, chemin, sha, time.Now()})
	for len(c.getsAttente) > getsEnAttenteMax {
		abandons = append(abandons, c.getsAttente[0].id)
		c.getsAttente = c.getsAttente[1:]
	}
	c.muGets.Unlock()
	for _, a := range abandons {
		c.abandonnerGet(a)
	}
	select {
	case c.signalGets <- struct{}{}:
	default:
	}
}

func (c *Client) abandonnerGet(id int64) {
	c.envoyerA(map[string]any{"fichier": map[string]any{"id": id, "erreur": "abandonné : trop de fichiers en attente", "fin": true}})
}

// prochainGet: the oldest request still fresh (stale ones are
// dropped), or false if there is none.
func (c *Client) prochainGet() (demandeGet, bool) {
	var abandons []int64
	defer func() {
		for _, a := range abandons {
			c.abandonnerGet(a)
		}
	}()
	c.muGets.Lock()
	defer c.muGets.Unlock()
	for len(c.getsAttente) > 0 {
		g := c.getsAttente[0]
		c.getsAttente = c.getsAttente[1:]
		if time.Since(g.quand) > getAgeMax {
			abandons = append(abandons, g.id)
			continue
		}
		if len(c.getsAttente) > 0 {
			// Some are left: another worker can take them.
			select {
			case c.signalGets <- struct{}{}:
			default:
			}
		}
		return g, true
	}
	return demandeGet{}, false
}

// ouvrierGets: serves the queued `get`s, one after another (getsSimultanes
// workers per client).
func (c *Client) ouvrierGets() {
	for {
		g, ok := c.prochainGet()
		if !ok {
			select {
			case <-c.signalGets:
				continue
			case <-c.fini:
				return
			}
		}
		c.servirFichier(g.id, g.chemin, g.sha)
	}
}

// envoyerFichier: a file chunk (blocks while the queue is full).
func (c *Client) envoyerFichier(t []byte, sorte string) bool {
	select {
	case c.fichiers <- envoi{t, sorte}:
		return true
	case <-c.fini:
		return false
	}
}

// ---- File origin (for the trace) ----

const originesMax = 4000

// noterOrigine: this file comes from the `svc` bridge (`media` event). Under s.mu.
func (s *Serveur) noterOrigine(chemin, svc string) {
	if chemin == "" {
		return
	}
	if s.origines == nil || len(s.origines) >= originesMax {
		s.origines = map[string]string{}
	}
	s.origines[chemin] = svc
}

func (s *Serveur) origine(chemin string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if svc := s.origines[chemin]; svc != "" {
		return "fichiers/" + svc
	}
	return "fichiers"
}

// ---- Downloads: the `media` reply to whoever requested it ----

// dureeTelechargement: beyond this, a `download` request is forgotten (the
// `media` reply then goes to everyone again, as before).
const dureeTelechargement = 15 * time.Minute

// noterTelechargement: device `hachage` awaits `media` for this media.
// Under s.mu.
func (p *Pont) noterTelechargement(mediaID, hachage string) {
	if mediaID == "" {
		return
	}
	if p.telechargements == nil {
		p.telechargements = map[string]map[string]time.Time{}
	}
	if len(p.telechargements) > 2000 {
		for id, qui := range p.telechargements {
			for h, t := range qui {
				if time.Since(t) > dureeTelechargement {
					delete(qui, h)
				}
			}
			if len(qui) == 0 {
				delete(p.telechargements, id)
			}
		}
	}
	qui := p.telechargements[mediaID]
	if qui == nil {
		qui = map[string]time.Time{}
		p.telechargements[mediaID] = qui
	}
	qui[hachage] = time.Now()
}

// routerMedia: the `media` reply only goes to the devices that requested it
// (all their connections). False if nobody awaits it: it then goes
// to everyone. Under s.mu.
func (p *Pont) routerMedia(mediaID string, trame []byte) bool {
	qui := p.telechargements[mediaID]
	delete(p.telechargements, mediaID)
	voulu := map[string]bool{}
	for h, t := range qui {
		if time.Since(t) <= dureeTelechargement {
			voulu[h] = true
		}
	}
	if len(voulu) == 0 {
		return false
	}
	for c := range p.srv.clients {
		if !voulu[c.hachage] {
			continue
		}
		select {
		case c.evs <- trame:
		default:
			logf("client %q trop lent, débranché", c.nom)
			c.fermer()
		}
	}
	return true
}

// mutex for the gets fields (declared here to keep Client readable).
type filesGets struct {
	muGets      sync.Mutex
	getsAttente []demandeGet
	signalGets  chan struct{}
}
