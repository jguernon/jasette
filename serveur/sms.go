package main

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

// This virtual service has no subprocess or MCP endpoint. Only the authenticated
// socket that volunteered as the phone may publish. Its view is rebuilt on
// reconnect, never replayed to the next phone. All fields protected by srv.mu.
type relaisSMS struct {
	demandes map[string]*demandeMMS
	mms      bool
	tel      *Client
	liste    []byte
	attentes map[string]*time.Timer
}

var filSMS = regexp.MustCompile(`^sms-[1-9][0-9]{0,18}\.[a-f0-9]{24}$`)
var tmpSMS = regexp.MustCompile(`^jasette_[0-9]{1,19}_[0-9]{1,19}$`)
var numeroSMS = regexp.MustCompile(`^\+?[0-9]{7,15}$`)

func (c *Client) offrirSMS(b []byte) bool {
	select {
	case <-c.fini:
		return false
	default:
	}
	select {
	case c.evs <- b:
		return true
	default:
		c.fermer()
		return false
	}
}

func trameSMS(v any) []byte {
	b, _ := json.Marshal(v)
	return emballer("sms", b)
}
func versTelephone(v any) []byte {
	b, _ := json.Marshal(map[string]any{"sms_phone": v})
	return b
}
func (s *Serveur) publierSMS(b []byte) {
	for c := range s.clients {
		if c.smsAbonne && c != s.sms.tel {
			c.offrirSMS(b)
		}
	}
}
func etatSMS(etat string) []byte {
	return trameSMS(map[string]string{"ev": "state", "state": etat})
}
func (s *Serveur) abonnerSMS(c *Client) {
	c.smsAbonne = true
	if s.sms.tel == nil {
		c.offrirSMS(etatSMS("phone_offline"))
		return
	}
	c.offrirSMS(etatSMS("ready"))
	if s.sms.liste != nil {
		c.offrirSMS(s.sms.liste)
	}
}
func echecSMS(id string) []byte {
	return trameSMS(map[string]any{"ev": "sent", "tmp_id": id, "ok": false})
}
func (s *Serveur) arreterSMS(oubli bool) {
	for id, t := range s.sms.attentes {
		t.Stop()
		s.publierSMS(echecSMS(id))
	}
	s.sms = relaisSMS{}
	if oubli {
		s.publierSMS(etatSMS("unpaired"))
	} else {
		s.publierSMS(etatSMS("phone_offline"))
	}
}

type commandeTelephone struct {
	Path   string `json:"path,omitempty"`
	Mime   string `json:"mime,omitempty"`
	Media  string `json:"media_id,omitempty"`
	Cmd    string `json:"cmd"`
	Conv   string `json:"conv,omitempty"`
	Count  int    `json:"count,omitempty"`
	Before int64  `json:"before_time,omitempty"`
	Number string `json:"number,omitempty"`
	Text   string `json:"text,omitempty"`
	Tmp    string `json:"tmp_id,omitempty"`
	Folder string `json:"folder,omitempty"`
}

func (c *Client) commandeSMS(b []byte) {
	var cmd commandeTelephone
	if json.Unmarshal(b, &cmd) != nil {
		return
	}
	s := c.srv
	s.mu.Lock()
	defer s.mu.Unlock()
	if !c.smsAbonne || c == s.sms.tel {
		return
	}
	refus := func(reason string) {
		if (cmd.Cmd == "send" || cmd.Cmd == "send_media") && tmpSMS.MatchString(cmd.Tmp) {
			c.offrirSMS(echecSMS(cmd.Tmp))
		}
		c.offrirSMS(trameSMS(map[string]string{"ev": "error", "where": cmd.Cmd, "text": reason}))
	}
	if s.sms.tel == nil {
		refus("Téléphone SMS hors ligne")
		return
	}
	if cmd.Cmd != "send_media" {
		cmd.Path = ""
		cmd.Mime = ""
	}
	switch cmd.Cmd {
	case "download":
		c.demanderMMS(cmd.Media)
		return
	case "conversations":
		if cmd.Folder == "archive" {
			c.offrirSMS(trameSMS(map[string]any{"ev": "conversations", "folder": "archive", "items": []any{}}))
			return
		}
		cmd.Count = min(max(cmd.Count, 50), 250)
	case "messages", "read", "send", "send_media":
		if !filSMS.MatchString(cmd.Conv) {
			refus("Conversation SMS inconnue")
			return
		}
		if cmd.Cmd == "messages" {
			cmd.Count = min(max(cmd.Count, 1), 100)
		}
		if cmd.Cmd == "send" || cmd.Cmd == "send_media" {
			if cmd.Cmd == "send_media" && (!s.sms.mms || !mimeMMS(cmd.Mime) || !c.depotMMS(cmd.Path)) {
				refus("MMS indisponible ou pièce jointe refusée")
				return
			}
			if !tmpSMS.MatchString(cmd.Tmp) || len(cmd.Text) > 6400 || (cmd.Cmd == "send" && strings.TrimSpace(cmd.Text) == "") {
				refus("SMS invalide")
				return
			}
			if s.sms.attentes[cmd.Tmp] != nil {
				return
			}
			if len(s.sms.attentes) >= 32 {
				refus("Trop de SMS en attente")
				return
			}
		}
	case "new":
		cmd.Number = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "", ".", "").Replace(cmd.Number)
		if !numeroSMS.MatchString(cmd.Number) {
			refus("Numéro de téléphone invalide")
			return
		}
	default:
		return
	}
	if cmd.Cmd == "send_media" {
		noterMMS(&s.sms.tel.lecturesMMS, cmd.Path, c.deposesMMS[cmd.Path].taille)
	}
	if !s.sms.tel.offrirSMS(versTelephone(cmd)) {
		refus("Téléphone SMS hors ligne")
		return
	}
	if cmd.Cmd == "send" || cmd.Cmd == "send_media" {
		id, tel := cmd.Tmp, s.sms.tel
		delai := 45 * time.Second
		if cmd.Cmd == "send_media" {
			delai = 2 * time.Minute
		}
		s.sms.attentes[id] = time.AfterFunc(delai, func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if tel == s.sms.tel && s.sms.attentes[id] != nil {
				delete(s.sms.attentes, id)
				s.publierSMS(echecSMS(id))
				s.publierSMS(trameSMS(map[string]string{"ev": "error", "where": "send", "text": "Envoi non confirmé. Vérifie le téléphone avant de réessayer."}))
			}
		})
	}
}

// Re-encode the small SMS vocabulary. In particular, a phone can't inject
// file paths, commands, or events for other services.
type ligneSMS struct {
	Pieces   []pieceMMS `json:"attachments,omitempty"`
	ID       string     `json:"id"`
	Conv     string     `json:"conv,omitempty"`
	Name     string     `json:"name,omitempty"`
	Number   string     `json:"number,omitempty"`
	Preview  string     `json:"preview,omitempty"`
	Unread   bool       `json:"unread,omitempty"`
	ReadOnly bool       `json:"read_only,omitempty"`
	Time     int64      `json:"time"`
	FromMe   bool       `json:"from_me"`
	Text     string     `json:"text,omitempty"`
	Sender   string     `json:"sender,omitempty"`
	Status   string     `json:"status,omitempty"`
	Tmp      string     `json:"tmp_id,omitempty"`
}

type evenementSMS struct {
	MMS   bool        `json:"mms,omitempty"`
	Path  string      `json:"path,omitempty"`
	Media string      `json:"media_id,omitempty"`
	Ev    string      `json:"ev"`
	Conv  string      `json:"conv,omitempty"`
	Item  *ligneSMS   `json:"item,omitempty"`
	Items *[]ligneSMS `json:"items,omitempty"`
	More  bool        `json:"more"`
	Older bool        `json:"older,omitempty"`
	Open  bool        `json:"open,omitempty"`
	Tmp   string      `json:"tmp_id,omitempty"`
	OK    bool        `json:"ok"`
	Where string      `json:"where,omitempty"`
	Text  string      `json:"text,omitempty"`
}

func (c *Client) telephoneSMS(b []byte) {
	var e evenementSMS
	if json.Unmarshal(b, &e) != nil {
		return
	}
	s := c.srv
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.Ev == "start" {
		if s.sms.tel != nil && s.sms.tel != c && s.sms.tel.hachage != c.hachage {
			c.offrirSMS(versTelephone(map[string]string{"cmd": "busy"}))
			return
		}
		if s.sms.tel != nil && s.sms.tel != c {
			s.arreterSMS(false)
		}
		if s.sms.tel == nil {
			s.sms = relaisSMS{tel: c, attentes: make(map[string]*time.Timer)}
		}
		s.sms.mms = e.MMS
		c.offrirSMS(versTelephone(map[string]string{"cmd": "active"}))
		s.publierSMS(etatSMS("ready"))
		c.offrirSMS(versTelephone(commandeTelephone{Cmd: "conversations", Count: 100}))
		return
	}
	if c != s.sms.tel {
		return
	}
	if e.Ev == "media" {
		c.livrerMMS(e.Media, e.Path)
		return
	}
	e.Path = ""
	e.Media = ""
	switch e.Ev {
	case "stop":
		s.arreterSMS(true)
		return
	case "conversations":
		if e.Items == nil || len(*e.Items) > 250 {
			return
		}
		for _, l := range *e.Items {
			if !filSMS.MatchString(l.ID) || l.Name == "" {
				return
			}
		}
	case "conversation":
		if e.Item == nil || !filSMS.MatchString(e.Item.ID) || e.Item.Name == "" {
			return
		}
		s.sms.liste = nil
	case "messages":
		if !filSMS.MatchString(e.Conv) || e.Items == nil || len(*e.Items) > 100 {
			return
		}
		for i := range *e.Items {
			l := &(*e.Items)[i]
			if l.Conv != e.Conv || !l.verifierMMS() {
				return
			}
		}
	case "message":
		if e.Item == nil || !filSMS.MatchString(e.Item.Conv) || !e.Item.verifierMMS() {
			return
		}
		s.sms.liste = nil
		s.desarchiverSiRecu("sms", b)
	case "sent":
		t := s.sms.attentes[e.Tmp]
		if t == nil {
			return
		}
		t.Stop()
		delete(s.sms.attentes, e.Tmp)
	case "error":
	default:
		return
	}
	if e.Ev != "message" && e.Item != nil {
		e.Item.Pieces = nil
	}
	if e.Ev != "messages" && e.Items != nil {
		for i := range *e.Items {
			(*e.Items)[i].Pieces = nil
		}
	}
	frame := trameSMS(e)
	if e.Ev == "conversations" {
		s.sms.liste = frame
	}
	s.publierSMS(frame)
}
