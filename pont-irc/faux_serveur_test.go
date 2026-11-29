package main

// An in-process IRC server, scripted, for the offline tests: CAP, SASL
// PLAIN, registration, JOIN (and its refusals), LIST, PRIVMSG echoes,
// CHATHISTORY, TAGMSG, REDACT. Never a real network.

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ergochat/irc-go/ircmsg"
)

type fauxServeur struct {
	t       *testing.T
	ln      net.Listener
	mu      sync.Mutex
	recus   []string // lines received (all connections)
	clients []*fauxClient
	caps    string // advertised capabilities
	isup    string // 005 tokens
	listes  int    // LIST commands received
}

type fauxClient struct {
	s       *fauxServeur
	conn    net.Conn
	mu      sync.Mutex
	nick    string
	user    bool
	capFini bool
	enCap   bool
	acks    map[string]bool
	reg     bool
	n       int
}

func nouveauFauxServeur(t *testing.T) *fauxServeur {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fauxServeur{t: t, ln: ln,
		caps: "server-time message-tags echo-message batch sasl=PLAIN labeled-response draft/chathistory draft/message-redaction multi-prefix",
		isup: "CASEMAPPING=rfc1459 CHANTYPES=# ELIST=CMNTU CHATHISTORY=100 PREFIX=(ov)@+ STATUSMSG=@+",
	}
	go s.accepter()
	t.Cleanup(func() {
		_ = ln.Close()
		s.mu.Lock()
		for _, c := range s.clients {
			_ = c.conn.Close()
		}
		s.mu.Unlock()
	})
	return s
}

func (s *fauxServeur) port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func (s *fauxServeur) accepter() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return
		}
		fc := &fauxClient{s: s, conn: c, acks: map[string]bool{}}
		s.mu.Lock()
		s.clients = append(s.clients, fc)
		s.mu.Unlock()
		go fc.lire()
	}
}

// recu: a line starting with this prefix has been received.
func (s *fauxServeur) recu(prefixe string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.recus {
		if strings.HasPrefix(l, prefixe) || strings.Contains(l, " "+prefixe) {
			return true
		}
	}
	return false
}

func (s *fauxServeur) attendreRecu(t *testing.T, prefixe string) {
	t.Helper()
	limite := time.Now().Add(5 * time.Second)
	for time.Now().Before(limite) {
		if s.recu(prefixe) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t.Fatalf("le serveur n'a pas reçu %q ; reçu : %q", prefixe, s.recus)
}

// dernierClient: the latest connection (to push lines to it).
func (s *fauxServeur) dernierClient() *fauxClient {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.clients) == 0 {
		return nil
	}
	return s.clients[len(s.clients)-1]
}

func (c *fauxClient) ecrire(lignes ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, l := range lignes {
		_, _ = c.conn.Write([]byte(l + "\r\n"))
	}
}

func (c *fauxClient) moi() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.nick + "!u@h"
}

func (c *fauxClient) msgid() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n++
	return fmt.Sprintf("m%d", c.n)
}

func horo() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

func (c *fauxClient) lire() {
	sc := bufio.NewScanner(c.conn)
	for sc.Scan() {
		ligne := sc.Text()
		c.s.mu.Lock()
		c.s.recus = append(c.s.recus, ligne)
		c.s.mu.Unlock()
		m, err := ircmsg.ParseLine(ligne)
		if err != nil {
			continue
		}
		c.traiter(m)
	}
}

func (c *fauxClient) enregistrer() {
	c.mu.Lock()
	if c.reg || c.nick == "" || !c.user || (c.enCap && !c.capFini) {
		c.mu.Unlock()
		return
	}
	c.reg = true
	n := c.nick
	c.mu.Unlock()
	c.ecrire(":srv 001 "+n+" :Bienvenue", ":srv 005 "+n+" "+c.s.isup+" :are supported", ":srv 376 "+n+" :Fin du MOTD")
}

func (c *fauxClient) traiter(m ircmsg.Message) {
	s := c.s
	p := m.Params
	switch m.Command {
	case "CAP":
		switch {
		case len(p) > 0 && p[0] == "LS":
			c.mu.Lock()
			c.enCap = true
			c.mu.Unlock()
			c.ecrire(":srv CAP * LS :" + s.caps)
		case len(p) > 1 && p[0] == "REQ":
			nom := p[1]
			if strings.Contains(" "+strings.ReplaceAll(s.caps, "=PLAIN", "")+" ", " "+nom+" ") {
				c.mu.Lock()
				c.acks[nom] = true
				c.mu.Unlock()
				c.ecrire(":srv CAP * ACK :" + nom)
			} else {
				c.ecrire(":srv CAP * NAK :" + nom)
			}
		case len(p) > 0 && p[0] == "END":
			c.mu.Lock()
			c.capFini = true
			c.mu.Unlock()
			c.enregistrer()
		}
	case "AUTHENTICATE":
		if len(p) > 0 && p[0] == "PLAIN" {
			c.ecrire("AUTHENTICATE +")
			return
		}
		brut, _ := base64.StdEncoding.DecodeString(p[0])
		parts := strings.Split(string(brut), "\x00")
		if len(parts) == 3 && parts[2] == "bon" {
			c.ecrire(":srv 900 * * "+parts[1]+" :Connecté", ":srv 903 * :SASL réussi")
		} else {
			c.ecrire(":srv 904 * :SASL échoué")
		}
	case "NICK":
		if p[0] == "pris" {
			c.ecrire(":srv 433 * pris :Nickname is already in use")
			return
		}
		c.mu.Lock()
		c.nick = p[0]
		c.mu.Unlock()
		c.enregistrer()
	case "USER":
		c.mu.Lock()
		c.user = true
		c.mu.Unlock()
		c.enregistrer()
	case "PING":
		c.ecrire(":srv PONG srv :" + p[0])
	case "QUIT":
		c.ecrire("ERROR :Au revoir")
		_ = c.conn.Close()
	case "JOIN":
		noms := strings.Split(p[0], ",")
		var cles []string
		if len(p) > 1 {
			cles = strings.Split(p[1], ",")
		}
		for i, nom := range noms {
			cle := ""
			if i < len(cles) {
				cle = cles[i]
			}
			c.join(nom, cle)
		}
	case "PART":
		c.ecrire(":" + c.moi() + " PART " + p[0])
	case "LIST":
		s.mu.Lock()
		s.listes++
		s.mu.Unlock()
		n := c.nick
		c.ecrire(":srv 321 "+n+" Channel :Users  Name",
			":srv 322 "+n+" #go-nuts 1234 :[+nt] Le langage \x02Go\x02",
			":srv 322 "+n+" #golang-fr 87 :Go en français",
			":srv 322 "+n+" #rust 900 :Rust",
			":srv 322 "+n+" * 3 :caché",
			":srv 323 "+n+" :End of /LIST")
	case "PRIVMSG", "NOTICE":
		c.ecrire("@msgid=" + c.msgid() + ";time=" + horo() + " :" + c.moi() + " " + m.Command + " " + p[0] + " :" + p[1])
	case "TAGMSG":
		l, _ := m.Line()
		_ = l
		tags := []string{"msgid=" + c.msgid()}
		for k, v := range m.AllTags() {
			tags = append(tags, k+"="+ircmsg.EscapeTagValue(v))
		}
		c.ecrire("@" + strings.Join(tags, ";") + " :" + c.moi() + " TAGMSG " + p[0])
	case "REDACT":
		c.ecrire(":" + c.moi() + " REDACT " + p[0] + " " + p[1])
	case "CHATHISTORY":
		if len(p) >= 3 && p[0] == "BEFORE" {
			cible := p[1]
			c.ecrire("BATCH +h1 chathistory "+cible,
				"@batch=h1;msgid=vieux1;time=2026-01-01T10:00:00.000Z :emma!e@h PRIVMSG "+cible+" :Ancien message un",
				"@batch=h1;msgid=vieux2;time=2026-01-01T10:01:00.000Z :emma!e@h PRIVMSG "+cible+" :Ancien message deux",
				"BATCH -h1")
		}
	}
}

func (c *fauxClient) join(nom, cle string) {
	n := c.nick
	refus := map[string]string{
		"#banni": "474", "#invite": "473", "#inscrit": "477", "#absent": "403", "#plein": "471",
	}
	if num, ok := refus[strings.ToLower(nom)]; ok {
		c.ecrire(":srv " + num + " " + n + " " + nom + " :Cannot join channel")
		return
	}
	if strings.EqualFold(nom, "#cle") && cle != "secret" {
		c.ecrire(":srv 475 " + n + " " + nom + " :Cannot join channel (+k)")
		return
	}
	if strings.EqualFold(nom, "#ancien") {
		c.ecrire(":srv 470 " + n + " #ancien #nouveau :Forwarding to another channel")
		nom = "#nouveau"
	}
	c.ecrire(":"+c.moi()+" JOIN "+nom,
		":srv 332 "+n+" "+nom+" :Le sujet de "+nom,
		":srv 353 "+n+" = "+nom+" :@emma +bob "+n,
		":srv 366 "+n+" "+nom+" :End of /NAMES list.")
}
