package main

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
	"unicode"
)

// The phone's contacts (ListContacts), kept 10 minutes in memory,
// for the « Nouveau message » (new message) search.
var (
	contactsMu    sync.Mutex
	contactsCache []contactTrouve
	contactsLus   time.Time
)

type contactTrouve struct {
	ID     string `json:"id"` // the number: what `new` expects
	Name   string `json:"name"`
	Number string `json:"number"`         // the number as displayed
	Path   string `json:"path,omitempty"` // the contact's photo, if known
	cid    string // the contact's id at Google (for their photo)
}

// Without accents or capitals.
func plierTexte(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	r, _, err := transform.String(t, strings.ToLower(s))
	if err != nil {
		return strings.ToLower(s)
	}
	return r
}

// contacts: the list (cached 10 minutes); any ListContacts error
// comes with the old list.
func (p *Pont) contacts() ([]contactTrouve, error) {
	contactsMu.Lock()
	defer contactsMu.Unlock()
	if contactsCache != nil && time.Since(contactsLus) < 10*time.Minute {
		return contactsCache, nil
	}
	cli := p.client()
	if cli == nil {
		return contactsCache, nil
	}
	// The phone gives its contacts by pages (nextPageToken): we follow them,
	// within a limit and stopping on a token already seen. A failure past the
	// first page keeps what has been read.
	var tous []*gmproto.Contact
	page, pages := "", map[string]bool{}
	for {
		ctx, annule := context.WithTimeout(context.Background(), 20*time.Second)
		resp, err := cli.ListContacts(ctx, page)
		annule()
		if err != nil {
			if page == "" {
				return contactsCache, err
			}
			log.Warn().Err(err).Int("pages", len(pages)+1).Msg("contacts : page suivante")
			break
		}
		tous = append(tous, resp.GetContacts()...)
		page = resp.GetNextPageToken()
		if page == "" || pages[page] || len(pages)+1 >= 20 {
			break
		}
		pages[page] = true
	}
	liste := []contactTrouve{}
	vus := map[string]bool{}
	for _, c := range tous {
		n := c.GetNumber()
		if n == nil {
			continue
		}
		num := n.GetNumber()
		if num == "" {
			num = n.GetNumber2()
		}
		if num == "" || vus[num+"|"+c.GetName()] {
			continue
		}
		vus[num+"|"+c.GetName()] = true
		affiche := n.GetFormattedNumber()
		if affiche == "" {
			affiche = num
		}
		liste = append(liste, contactTrouve{ID: num, Name: c.GetName(), Number: affiche, cid: c.GetContactID()})
	}
	sort.Slice(liste, func(i, j int) bool { return liste[i].Name < liste[j].Name })
	contactsCache, contactsLus = liste, time.Now()
	return liste, nil
}

// searchContacts: the phone's contacts whose name or number contains q.
func (p *Pont) searchContacts(q string) {
	items := []contactTrouve{}
	pq := plierTexte(q)
	chiffres := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, q)
	if len([]rune(pq)) >= 2 {
		liste, err := p.contacts()
		if err != nil {
			emitErr("search", err)
		}
		for _, c := range liste {
			if strings.Contains(plierTexte(c.Name), pq) ||
				(len(chiffres) >= 3 && strings.Contains(strings.Map(func(r rune) rune {
					if r >= '0' && r <= '9' {
						return r
					}
					return -1
				}, c.Number), chiffres)) {
				c.Path = photoConnue(c.cid)
				items = append(items, c)
				if len(items) >= 20 {
					break
				}
			}
		}
	}
	emit("search", map[string]any{"query": q, "items": items})
}

// Contact photos (GetContactThumbnail), written alongside the other avatars.
var (
	photosChargeMu sync.Mutex               // only one load at a time
	photosMu       sync.Mutex               // guards both tables
	photosConnues  = map[string]string{}    // contact id → path
	photosTentees  = map[string]time.Time{} // already requested (with or without photo): not again before 24 h
)

// A contact photo's file: prefixed so it never collides with participants.
func cheminPhotoContact(cid string) string {
	return filepath.Join(mediaDir(), "avatars", hashName("contact:"+cid))
}

func fraiche(chemin string) bool {
	st, err := os.Stat(chemin)
	return err == nil && time.Since(st.ModTime()) < 24*time.Hour
}

// photoConnue: the photo already on disk (less than a day old), without asking.
func photoConnue(cid string) string {
	if cid == "" {
		return ""
	}
	photosMu.Lock()
	c, ok := photosConnues[cid]
	photosMu.Unlock()
	if ok && fraiche(c) {
		return c
	}
	matches, _ := filepath.Glob(cheminPhotoContact(cid) + ".*")
	for _, m := range matches {
		if !strings.HasSuffix(m, ".tmp") && fraiche(m) {
			photosMu.Lock()
			photosConnues[cid] = m
			photosMu.Unlock()
			return m
		}
	}
	return ""
}

// listContacts: all the phone's contacts, with their photo when there is one.
// Missing photos are requested in batches of 10; a failed batch doesn't stop the others.
func (p *Pont) listContacts() {
	photosChargeMu.Lock()
	defer photosChargeMu.Unlock()
	base, err := p.contacts()
	if err != nil {
		// Requested in the background: to the log (nothing personal), not on screen.
		log.Warn().Err(err).Msg("contacts")
	}
	var aDemander []string
	vus := map[string]bool{}
	for _, c := range base {
		if c.cid == "" || vus[c.cid] {
			continue
		}
		vus[c.cid] = true
		if photoConnue(c.cid) != "" {
			continue
		}
		photosMu.Lock()
		t, deja := photosTentees[c.cid]
		photosMu.Unlock()
		if !deja || time.Since(t) > 24*time.Hour {
			aDemander = append(aDemander, c.cid)
		}
	}
	if cli := p.client(); cli != nil {
		for i := 0; i < len(aDemander); i += 10 {
			lot := aDemander[i:min(i+10, len(aDemander))]
			ctx, annule := context.WithTimeout(p.ctx, 30*time.Second)
			resp, err := cli.GetContactThumbnail(ctx, lot...)
			annule()
			if err != nil {
				log.Warn().Err(err).Int("lot", i/10).Msg("photos des contacts")
				continue
			}
			photosMu.Lock()
			maintenant := time.Now()
			for _, cid := range lot {
				photosTentees[cid] = maintenant
			}
			photosMu.Unlock()
			for _, t := range resp.GetThumbnail() {
				data := t.GetData().GetImageBuffer()
				if len(data) == 0 || t.GetIdentifier() == "" {
					continue
				}
				chemin := cheminPhotoContact(t.GetIdentifier()) + extension("", data)
				if writeWhole(chemin, data) == nil {
					photosMu.Lock()
					photosConnues[t.GetIdentifier()] = chemin
					photosMu.Unlock()
				}
			}
		}
	}
	// A copy: the `contacts()` cache is shared.
	items := make([]contactTrouve, 0, len(base))
	for _, c := range base {
		c.Path = photoConnue(c.cid)
		items = append(items, c)
	}
	emit("contacts", map[string]any{"items": items})
}
