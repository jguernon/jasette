package main

import (
	"regexp"
	"strings"
	"time"
)

// The same chunked put/get as other bridges. A deposit is never a general
// download root. Grant only the requested file to the paired socket.
type fichierMMS struct {
	taille int64
	fin    time.Time
}
type demandeMMS struct {
	clients map[*Client]bool
	fin     time.Time
}
type pieceMMS struct {
	ID   string `json:"media_id"`
	Mime string `json:"mime"`
	Nom  string `json:"name,omitempty"`
}

var idMMS = regexp.MustCompile(`^sms-[1-9][0-9]{0,18}\.[a-f0-9]{24}\.[1-9][0-9]{0,18}\.[1-9][0-9]{0,18}$`)
var idMessageMMS = regexp.MustCompile(`^mms\.[1-9][0-9]{0,18}$`)

func mimeMMS(m string) bool {
	switch m {
	case "image/jpeg", "image/png", "image/gif", "image/webp", "image/heic", "video/mp4", "video/3gpp":
		return true
	}
	return false
}
func (l *ligneSMS) verifierMMS() bool {
	if strings.HasPrefix(l.ID, "sms.") {
		l.Pieces = nil
		return true
	}
	if !idMessageMMS.MatchString(l.ID) || len(l.Pieces) > 32 {
		return false
	}
	for i, p := range l.Pieces {
		if !idMMS.MatchString(p.ID) || !strings.HasPrefix(p.ID, l.Conv+"."+strings.TrimPrefix(l.ID, "mms.")+".") || !mimeMMS(p.Mime) {
			return false
		}
		l.Pieces[i].Nom = nomDeFichier(p.Nom)
	}
	return true
}
func noterMMS(m *map[string]fichierMMS, path string, n int64) {
	if *m == nil {
		*m = make(map[string]fichierMMS)
	}
	for k, v := range *m {
		if time.Now().After(v.fin) {
			delete(*m, k)
		}
	}
	if len(*m) >= 128 {
		for k := range *m {
			delete(*m, k)
			break
		}
	}
	(*m)[path] = fichierMMS{n, time.Now().Add(10 * time.Minute)}
}
func (c *Client) depotMMS(path string) bool {
	f, ok := c.deposesMMS[path]
	return ok && time.Now().Before(f.fin) && f.taille > 0 && f.taille <= 32<<20
}
func (c *Client) lectureMMS(path string) bool {
	c.srv.mu.Lock()
	defer c.srv.mu.Unlock()
	f, ok := c.lecturesMMS[path]
	return ok && time.Now().Before(f.fin) && sousRacine(c.srv.depots, path)
}
func (c *Client) demanderMMS(id string) {
	s := c.srv
	if !idMMS.MatchString(id) {
		return
	}
	if s.sms.demandes == nil {
		s.sms.demandes = make(map[string]*demandeMMS)
	}
	for k, d := range s.sms.demandes {
		if time.Now().After(d.fin) {
			delete(s.sms.demandes, k)
		}
	}
	if d := s.sms.demandes[id]; d != nil {
		d.clients[c] = true
		return
	}
	if len(s.sms.demandes) >= 64 || !s.sms.tel.offrirSMS(versTelephone(commandeTelephone{Cmd: "download", Media: id})) {
		c.offrirSMS(trameSMS(map[string]string{"ev": "media", "media_id": id, "error": "Téléphone occupé"}))
		return
	}
	s.sms.demandes[id] = &demandeMMS{map[*Client]bool{c: true}, time.Now().Add(2 * time.Minute)}
}
func (c *Client) livrerMMS(id, path string) {
	s := c.srv
	d := s.sms.demandes[id]
	if d == nil {
		return
	}
	delete(s.sms.demandes, id)
	for dest := range d.clients {
		if _, ok := s.clients[dest]; !ok {
			continue
		}
		ev := map[string]string{"ev": "media", "media_id": id}
		if c.depotMMS(path) && time.Now().Before(d.fin) {
			noterMMS(&dest.lecturesMMS, path, c.deposesMMS[path].taille)
			ev["path"] = path
		} else {
			ev["error"] = "Pièce jointe MMS indisponible"
		}
		dest.offrirSMS(trameSMS(ev))
	}
}
