package main

// The session on disk and the connection: mellium.im/xmpp opens the
// stream (DNS SRV, direct TLS or StartTLS, SASL, resource binding) and
// carries the stanzas; the rest of the bridge only sees the "liaison"
// interface (strings out, bytes in), which the tests replace.

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mellium.im/sasl"
	"mellium.im/xmlstream"
	"mellium.im/xmpp"
	"mellium.im/xmpp/dial"
	"mellium.im/xmpp/jid"
)

// ---- session.json ----

// sessionFile: the account. XMPP has no session token (SASL2/FAST is not
// in mellium): the password is kept, 0600, as desktop clients do.
type sessionFile struct {
	JID      string `json:"jid"`
	Password string `json:"password"`
	Resource string `json:"resource"`
	Server   string `json:"server,omitempty"`
}

func sessionPath() string { return filepath.Join(xmDir(), "session.json") }

func loadSession() (*sessionFile, error) {
	b, err := os.ReadFile(sessionPath())
	if err != nil {
		return nil, err
	}
	var sf sessionFile
	if err := json.Unmarshal(b, &sf); err != nil {
		return nil, err
	}
	if sf.JID == "" || sf.Password == "" {
		return nil, errors.New("session incomplète")
	}
	return &sf, nil
}

func saveSession(sf *sessionFile) error {
	b, err := json.MarshalIndent(sf, "", "  ")
	if err != nil {
		return err
	}
	return writeWhole(sessionPath(), b)
}

func removeSession() {
	_ = os.Remove(sessionPath())
	_ = os.Remove(etatPath())
}

func randomID(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---- The link ----

// liaison: what the bridge needs from a connected stream.
type liaison interface {
	// envoyer sends a stanza (message or presence) written as XML.
	envoyer(ctx context.Context, stanza string) error
	// iq sends an IQ get/set and returns the response IQ (result or error).
	iq(ctx context.Context, stanza string) ([]byte, error)
	fermer()
}

type liaisonMellium struct{ s *xmpp.Session }

func (l liaisonMellium) envoyer(ctx context.Context, stanza string) error {
	return l.s.Send(ctx, lire(stanza))
}

func (l liaisonMellium) iq(ctx context.Context, stanza string) ([]byte, error) {
	r, err := l.s.SendIQ(ctx, lire(stanza))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return serialiser(r)
}

func (l liaisonMellium) fermer() { _ = l.s.Close() }

// mecanismes: SASL, strongest first. "-PLUS" (channel binding) only when
// allowed: a server that offers it with another binding type fails, and the
// bridge then tries once more without.
func mecanismes(plus bool) []sasl.Mechanism {
	m := []sasl.Mechanism{}
	if plus {
		m = append(m, sasl.ScramSha256Plus, sasl.ScramSha1Plus)
	}
	return append(m, sasl.ScramSha256, sasl.ScramSha1, sasl.Plain)
}

// erreurAuth: the server refused the credentials (SASL failure).
type erreurAuth struct{ cause error }

func (e erreurAuth) Error() string { return "authentification refusée : " + e.cause.Error() }

// estRefusSASL recognizes a SASL failure among negotiation errors.
func estRefusSASL(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	for _, c := range []string{"not-authorized", "credentials-expired", "account-disabled", "invalid-mechanism", "mechanism-too-weak", "temporary-auth-failure", "aborted", "malformed-request", "encryption-required", "invalid-authzid", "sasl"} {
		if strings.Contains(s, c) {
			return true
		}
	}
	return false
}

// negocier opens the XMPP session on a connection already established.
// etat: xmpp.Secure when the connection is already encrypted otherwise
// than by *tls.Conn (tests).
func negocier(ctx context.Context, conn net.Conn, j jid.JID, password string, cfg *tls.Config, etat xmpp.SessionState, plus bool) (*xmpp.Session, error) {
	features := []xmpp.StreamFeature{
		xmpp.StartTLS(cfg),
		xmpp.SASL("", password, mecanismes(plus)...),
		xmpp.BindResource(),
	}
	return xmpp.NewSession(ctx, j.Domain(), j, conn, etat, xmpp.NewNegotiator(func(*xmpp.Session, *xmpp.StreamConfig) xmpp.StreamConfig {
		return xmpp.StreamConfig{Features: features}
	}))
}

// composer: dials and negotiates (the real network). Returns the session
// and the bound address.
func composer(ctx context.Context, sf *sessionFile, plus bool) (*xmpp.Session, error) {
	j, err := jid.Parse(sf.JID)
	if err != nil {
		return nil, fmt.Errorf("adresse XMPP invalide : %w", err)
	}
	j, err = j.WithResource(sf.Resource)
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{ServerName: j.Domainpart(), MinVersion: tls.VersionTLS12}
	dctx, annule := context.WithTimeout(ctx, 30*time.Second)
	defer annule()
	var conn net.Conn
	if sf.Server != "" {
		host, port, err := net.SplitHostPort(sf.Server)
		if err != nil {
			host, port = sf.Server, "5222"
		}
		var d net.Dialer
		if port == "5223" || port == "443" {
			td := tls.Dialer{NetDialer: &d, Config: cfg}
			conn, err = td.DialContext(dctx, "tcp", net.JoinHostPort(host, port))
		} else {
			conn, err = d.DialContext(dctx, "tcp", net.JoinHostPort(host, port))
		}
		if err != nil {
			return nil, err
		}
	} else {
		d := dial.Dialer{TLSConfig: cfg}
		conn, err = d.Dial(dctx, "tcp", j)
		if err != nil {
			// Without SRV (DNS failure, e.g. Android, where Go's resolver
			// cannot read the system's): the domain itself, 5222 then 5223.
			var nd net.Dialer
			var e2 error
			conn, e2 = nd.DialContext(dctx, "tcp", net.JoinHostPort(j.Domainpart(), "5222"))
			if e2 != nil {
				td := tls.Dialer{NetDialer: &nd, Config: cfg}
				conn, e2 = td.DialContext(dctx, "tcp", net.JoinHostPort(j.Domainpart(), "5223"))
			}
			if e2 != nil {
				return nil, err
			}
		}
	}
	s, err := negocier(dctx, conn, j, sf.Password, cfg, 0, plus)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return s, nil
}

// servir reads the stream until it closes: each stanza goes to the bridge
// as bytes; IQ requests get the bridge's response written right away.
// recu must not send anything itself (mellium holds the stream).
func servir(s *xmpp.Session, recu func(raw []byte) string) error {
	return s.Serve(xmpp.HandlerFunc(func(t xmlstream.TokenReadEncoder, start *xml.StartElement) error {
		raw, err := serialiserElement(t, *start)
		if err != nil {
			return err
		}
		if rep := recu(raw); rep != "" {
			_, err := xmlstream.Copy(t, lire(rep))
			return err
		}
		return nil
	}))
}

// serialiserElement: an element whose start was already read.
func serialiserElement(r xml.TokenReader, start xml.StartElement) ([]byte, error) {
	toks := []xml.Token{start.Copy()}
	depth := 0
	ferme := false
	for {
		t, err := r.Token()
		if t != nil {
			switch t.(type) {
			case xml.StartElement:
				depth++
			case xml.EndElement:
				depth--
			}
			toks = append(toks, xml.CopyToken(t))
			if depth < 0 {
				ferme = true
				break
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	if !ferme {
		toks = append(toks, start.End())
	}
	return serialiser(&tranche{toks: toks})
}

type tranche struct{ toks []xml.Token }

func (t *tranche) Token() (xml.Token, error) {
	if len(t.toks) == 0 {
		return nil, io.EOF
	}
	x := t.toks[0]
	t.toks = t.toks[1:]
	return x, nil
}
