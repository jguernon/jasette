package main

// OAuth 2 login on the user's instance: application registration
// (POST /api/v1/apps, once per instance), authorization code shown by the
// instance itself (redirect_uri "urn:ietf:wg:oauth:2.0:oob"), PKCE S256,
// token exchange (POST /oauth/token), revocation on unpair.
//
// Scopes: the granular ones, only what direct messages need:
//   - read:accounts      verify_credentials, search results' accounts;
//   - read:statuses      conversations, threads, the "direct" stream;
//   - read:notifications favourites on my statuses (notification stream);
//   - read:search        finding a person ("search", "new");
//   - write:statuses     sending, editing, removing a status;
//   - write:media        attachments;
//   - write:favourites   reactions;
//   - write:conversations "read" and "delete" of a conversation.
// No follows, no blocks, no lists, no profile, no push. An instance that
// does not know granular scopes (rare, old forks) refuses the registration
// with invalid_scope: the bridge then falls back to "read write".

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	redirectOOB    = "urn:ietf:wg:oauth:2.0:oob"
	scopesFins     = "read:accounts read:statuses read:notifications read:search write:statuses write:media write:favourites write:conversations"
	scopesGrossier = "read write"
)

// Tests serve the instance over plain HTTP on 127.0.0.1.
var autoriserHTTP = false

type appInstance struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	Scopes       string `json:"scopes"`
}

type session struct {
	Base      string `json:"base"` // https://host
	ClientID  string `json:"client_id"`
	Secret    string `json:"client_secret"`
	Token     string `json:"token"`
	Scopes    string `json:"scopes"`
	AccountID string `json:"account_id"`
	Acct      string `json:"acct"` // user@host
	// Media hosts seen in this account's statuses (download allow-list).
	HotesMedia []string `json:"hotes_media,omitempty"`
}

type attenteLogin struct {
	base     string
	app      appInstance
	verifier string
	state    string
	quand    time.Time
}

func sessionPath() string { return filepath.Join(mdDir(), "session.json") }
func appsPath() string    { return filepath.Join(mdDir(), "apps.json") }

func loadSession() (*session, error) {
	var s session
	if err := readJSON(sessionPath(), &s); err != nil {
		return nil, err
	}
	if s.Token == "" || s.Base == "" {
		return nil, errors.New("session incomplète")
	}
	return &s, nil
}

func saveSession(s *session) error { return writeJSON(sessionPath(), s) }

func removeSession() { _ = os.Remove(sessionPath()) }

func loadApps() map[string]appInstance {
	m := map[string]appInstance{}
	_ = readJSON(appsPath(), &m)
	return m
}

var hoteValide = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+(:[0-9]{1,5})?$`)

// normaliserInstance: « mastodon.social », « https://mastodon.social/ »,
// « @moi@mastodon.social » → https://mastodon.social. Plain HTTP is refused.
func normaliserInstance(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("indiquez votre instance Mastodon (ex. : mastodon.social)")
	}
	if strings.HasPrefix(s, "http://") {
		if autoriserHTTP {
			return strings.TrimRight(s, "/"), nil
		}
		return "", errors.New("Mastodon : seule une adresse https:// est acceptée")
	}
	s = strings.TrimPrefix(s, "https://")
	if strings.Count(s, "@") > 0 { // a handle: the part after the last @
		s = s[strings.LastIndex(s, "@")+1:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	s = strings.ToLower(strings.TrimSuffix(s, "."))
	if !hoteValide.MatchString(s) {
		return "", fmt.Errorf("adresse d'instance invalide : %q", s)
	}
	return "https://" + s, nil
}

func hoteDe(base string) string {
	u, err := url.Parse(base)
	if err != nil {
		return ""
	}
	return u.Host
}

func aleatoire(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// defiPKCE: the S256 challenge of a verifier (RFC 7636).
func defiPKCE(verifier string) string {
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// enregistrerApp: Jasette's application on this instance (kept).
func enregistrerApp(ctx context.Context, base string) (appInstance, error) {
	apps := loadApps()
	if a, ok := apps[base]; ok && a.ClientID != "" {
		return a, nil
	}
	cli := newAPI(base, "")
	var r struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	scopes := scopesFins
	f := url.Values{"client_name": {"Jasette"}, "redirect_uris": {redirectOOB}, "scopes": {scopes}, "website": {"https://jasette.net"}}
	_, err := cli.requete(ctx, "POST", "/api/v1/apps", nil, f, nil, &r)
	if err != nil && (statusOf(err) == 400 || statusOf(err) == 422) && strings.Contains(strings.ToLower(err.Error()), "scope") {
		scopes = scopesGrossier
		f.Set("scopes", scopes)
		_, err = cli.requete(ctx, "POST", "/api/v1/apps", nil, f, nil, &r)
	}
	if err != nil {
		if statusOf(err) == 404 {
			return appInstance{}, errors.New("ce serveur ne semble pas être une instance Mastodon")
		}
		return appInstance{}, err
	}
	if r.ClientID == "" || r.ClientSecret == "" {
		return appInstance{}, errors.New("l'instance n'a pas enregistré Jasette")
	}
	a := appInstance{ClientID: r.ClientID, ClientSecret: r.ClientSecret, Scopes: scopes}
	apps[base] = a
	if err := writeJSON(appsPath(), apps); err != nil {
		log.Warn().Err(err).Msg("apps.json")
	}
	return a, nil
}

func urlAutorisation(base string, app appInstance, verifier, state string) string {
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {app.ClientID},
		"redirect_uri":          {redirectOOB},
		"scope":                 {app.Scopes},
		"code_challenge":        {defiPKCE(verifier)},
		"code_challenge_method": {"S256"},
		"state":                 {state},
	}
	return base + "/oauth/authorize?" + q.Encode()
}

// login: first step, the address of the authorization page.
func (p *Pont) login(server string) {
	fail := func(err error) {
		emitErr("login", err)
		if !p.estPret() {
			emitState("unpaired")
		}
	}
	base, err := normaliserInstance(server)
	if err != nil {
		fail(err)
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	defer annule()
	app, err := enregistrerApp(ctx, base)
	if err != nil {
		fail(err)
		return
	}
	al := &attenteLogin{base: base, app: app, verifier: aleatoire(48), state: aleatoire(12), quand: time.Now()}
	p.mu.Lock()
	p.attente = al
	p.mu.Unlock()
	emitState("pairing")
	emit("login_step", map[string]any{"step": "oauth", "url": urlAutorisation(base, app, al.verifier, al.state), "server": hoteDe(base)})
}

// extraireCode: the code alone, or taken from the native page's address.
func extraireCode(s string) string {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "code=") {
		if u, err := url.Parse(s); err == nil {
			if c := u.Query().Get("code"); c != "" {
				return c
			}
		}
	}
	return s
}

// loginCode: second step, the code against a token, then the account.
func (p *Pont) loginCode(code string) {
	code = extraireCode(code)
	p.mu.Lock()
	al := p.attente
	p.mu.Unlock()
	if al == nil || time.Since(al.quand) > 30*time.Minute {
		emitErr("login_code", errors.New("aucune connexion Mastodon en cours : recommencez (« login »)"))
		return
	}
	if code == "" {
		emitErr("login_code", errors.New("code d'autorisation vide"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 45*time.Second)
	defer annule()
	cli := newAPI(al.base, "")
	var tok struct {
		AccessToken string `json:"access_token"`
		Scope       string `json:"scope"`
	}
	_, err := cli.requete(ctx, "POST", "/oauth/token", nil, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"client_id":     {al.app.ClientID},
		"client_secret": {al.app.ClientSecret},
		"redirect_uri":  {redirectOOB},
		"code_verifier": {al.verifier},
		"scope":         {al.app.Scopes},
	}, nil, &tok)
	if err != nil || tok.AccessToken == "" {
		if strings.Contains(fmt.Sprint(err), "invalid_client") {
			// The application was removed on the instance: register again next time.
			apps := loadApps()
			delete(apps, al.base)
			_ = writeJSON(appsPath(), apps)
		}
		if err == nil {
			err = errors.New("l'instance n'a pas donné de jeton")
		}
		emitErr("login_code", fmt.Errorf("code refusé : %s", err))
		// The same step again: the user can paste another code.
		emit("login_step", map[string]any{"step": "oauth", "url": urlAutorisation(al.base, al.app, al.verifier, al.state), "server": hoteDe(al.base), "retry": true})
		return
	}
	s := &session{Base: al.base, ClientID: al.app.ClientID, Secret: al.app.ClientSecret, Token: tok.AccessToken, Scopes: firstOf(tok.Scope, al.app.Scopes)}
	a := newAPI(s.Base, s.Token)
	var moi compte
	if _, err := a.get(ctx, "/api/v1/accounts/verify_credentials", nil, &moi); err != nil || moi.ID == "" {
		if err == nil {
			err = errors.New("compte illisible")
		}
		emitErr("login", err)
		emitState("unpaired")
		return
	}
	s.AccountID = moi.ID
	s.Acct = moi.Acct
	if !strings.Contains(s.Acct, "@") {
		s.Acct += "@" + hoteDe(s.Base)
	}
	if err := saveSession(s); err != nil {
		emitErr("login", fmt.Errorf("session non enregistrée : %w", err))
	}
	p.mu.Lock()
	p.attente = nil
	p.mu.Unlock()
	emit("paired", nil)
	p.begin(s, a, &moi)
}

// unpair: revokes the token at the instance, then forgets everything.
func (p *Pont) unpair() {
	p.mu.Lock()
	s, a := p.sess, p.a
	p.attente = nil
	p.mu.Unlock()
	p.stop()
	if s != nil && a != nil {
		ctx, annule := context.WithTimeout(p.ctx, 15*time.Second)
		cli := newAPI(s.Base, "")
		if _, err := cli.requete(ctx, "POST", "/oauth/revoke", nil, url.Values{
			"client_id": {s.ClientID}, "client_secret": {s.Secret}, "token": {s.Token},
		}, nil, nil); err != nil {
			log.Warn().Str("err", err.Error()).Msg("révocation du jeton")
		}
		annule()
	}
	p.forget()
	emitState("unpaired")
}
