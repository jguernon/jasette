package main

// Access to TikTok's web messaging: the requests tiktok.com/messages makes
// (protobuf over HTTPS, see proto.go for the sources), authenticated by the
// session's cookies. Nothing is signed or forged: if TikTok starts refusing
// these requests, the bridge says so.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	hoteIM      = "https://im-api-sg.tiktok.com"
	hoteWeb     = "https://www.tiktok.com"
	hoteDirect  = "wss://im-ws-sg.tiktok.com/ws/v2"
	maxReponse  = 16 << 20
	versionWeb  = "1.6.0"
	agentDefaut = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15"
)

// The status the messaging API answers without a valid session (seen on a
// request without cookies, 2026-12-15).
const statutSansSession = 200005

var errSession = errors.New("session TikTok expirée")

// errStatut: TikTok refused a messaging command.
type errStatut struct {
	commande int
	statut   uint64
}

func (e *errStatut) Error() string {
	return fmt.Sprintf("refus %d (commande %d)", e.statut, e.commande)
}

// errHTTP: an unexpected HTTP answer.
type errHTTP struct{ code int }

func (e *errHTTP) Error() string { return fmt.Sprintf("HTTP %d", e.code) }

type client struct {
	im, web, direct string // addresses (tests replace them)

	http    *http.Client
	fichier *http.Client // files: without cookies
	rest    *throttle
	cdn     *throttle
	hoteSur func(string) bool // the accepted file hosts

	fen fenetre
	moi string

	mu      sync.Mutex
	cookies map[string]string
	change  bool // TikTok renewed a cookie
}

func nouveauClient(sf *sessionFile, rest, cdn *throttle) *client {
	c := &client{
		im: hoteIM, web: hoteWeb, direct: hoteDirect,
		rest: rest, cdn: cdn, hoteSur: hoteSur,
		fen: sf.Fenetre, moi: sf.Moi, cookies: map[string]string{},
	}
	for k, v := range sf.Cookies {
		c.cookies[k] = v
	}
	// The API never redirects: following would send the cookies elsewhere.
	c.http = &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	c.fichier = &http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 || !c.hoteSur(r.URL.String()) {
			return errors.New("redirection refusée")
		}
		return nil
	}}
	return c
}

func (c *client) agent() string { return firstOf(c.fen.UserAgent, agentDefaut) }

func (c *client) cookie(nom string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cookies[nom]
}

func (c *client) enteteCookies() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := make([]string, 0, len(c.cookies))
	for k, v := range c.cookies {
		l = append(l, k+"="+v)
	}
	sort.Strings(l)
	return strings.Join(l, "; ")
}

// garderCookies: the cookies TikTok renews (msToken, ttwid…).
func (c *client) garderCookies(r *http.Response) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, ck := range r.Cookies() {
		if !nomCookie.MatchString(ck.Name) || !valeurCookie(ck.Value) || ck.MaxAge < 0 || c.cookies[ck.Name] == ck.Value {
			continue
		}
		c.cookies[ck.Name] = ck.Value
		c.change = true
	}
}

// cookiesRenouveles: the cookies to save, if they changed since last time.
func (c *client) cookiesRenouveles() (map[string]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.change {
		return nil, false
	}
	c.change = false
	m := map[string]string{}
	for k, v := range c.cookies {
		m[k] = v
	}
	return m, true
}

// requete: an authenticated request to TikTok, at its pace.
func (c *client) requete(ctx context.Context, methode, adresse, typ string, corps []byte) ([]byte, error) {
	if err := c.rest.wait(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, methode, adresse, bytes.NewReader(corps))
	if err != nil {
		return nil, errors.New("adresse refusée")
	}
	req.Header.Set("User-Agent", c.agent())
	req.Header.Set("Accept", typ)
	if corps != nil {
		req.Header.Set("Content-Type", typ)
		req.Header.Set("Origin", hoteWeb)
	}
	req.Header.Set("Referer", hoteWeb+"/messages")
	req.Header.Set("Cookie", c.enteteCookies())
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("réseau")
	}
	defer resp.Body.Close()
	c.garderCookies(resp)
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, errSession
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &errHTTP{resp.StatusCode}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxReponse+1))
	if err != nil || len(b) > maxReponse {
		return nil, errors.New("réponse de TikTok interrompue")
	}
	return b, nil
}

// ---- Messaging commands ----

type ordre struct {
	chemin  string
	typ     int // message type (and field number of the body)
	sous    uint64
	champ6  uint64
	version string // versionWeb by default
	git     string
	appli   bool // without device_id (history)
}

func (c *client) enveloppe(o ordre, corps ecrit) ecrit {
	wid := firstOf(c.fen.Wid, "0")
	e := ecrit{}.u(1, uint64(o.typ)).u(2, o.sous).s(3, firstOf(o.version, versionWeb)).s(4, "").u(5, 3).u(6, o.champ6).
		s(7, o.git).m(8, ecrit{}.m(o.typ, corps))
	if !o.appli {
		e = e.s(9, wid)
	}
	e = e.s(11, "web")
	ua := c.agent()
	langue := firstOf(c.fen.Langue, "en")
	for _, kv := range [][2]string{
		{"aid", "1988"}, {"app_name", "tiktok_web"}, {"channel", "web"}, {"device_platform", "web_pc"}, {"device_id", wid},
		{"region", c.fen.Region}, {"priority_region", c.fen.Region}, {"os", systeme(ua)},
		{"referer", hoteWeb + "/messages"}, {"cookie_enabled", "true"},
		{"browser_language", langue}, {"browser_platform", plateforme(ua)}, {"browser_name", "Mozilla"},
		{"browser_version", strings.TrimPrefix(ua, "Mozilla/")}, {"browser_online", "true"},
		{"verifyFp", c.cookie("s_v_web_id")}, {"app_language", langue}, {"webcast_language", langue}, {"tz_name", c.fen.Fuseau},
		{"is_page_visible", "true"}, {"focus_state", "true"}, {"is_fullscreen", "false"}, {"user_is_login", "true"},
		{"from_appID", "1988"}, {"locale", langue}, {"user_agent", ua}, {"Web-Sdk-Ms-Token", c.cookie("msToken")},
	} {
		if kv[1] != "" {
			e = e.kv(15, kv[0], kv[1])
		}
	}
	return e.u(18, 1)
}

// systeme, plateforme: the system in the window's User-Agent.
func systeme(ua string) string {
	switch {
	case strings.Contains(ua, "Android"):
		return "android"
	case strings.Contains(ua, "iPhone"), strings.Contains(ua, "iPad"):
		return "ios"
	case strings.Contains(ua, "Windows"):
		return "windows"
	case strings.Contains(ua, "Macintosh"):
		return "mac"
	}
	return "linux"
}

func plateforme(ua string) string {
	switch systeme(ua) {
	case "android":
		return "Linux armv81"
	case "ios":
		return "iPhone"
	case "windows":
		return "Win32"
	case "mac":
		return "MacIntel"
	}
	return "Linux x86_64"
}

// appeler: a messaging command; returns its answer's body.
func (c *client) appeler(ctx context.Context, o ordre, corps ecrit) (champs, error) {
	q := url.Values{"aid": {"1988"}, "version_code": {"1.0.0"}, "app_name": {"tiktok_web"}, "device_platform": {"web_pc"}}
	if t := c.cookie("msToken"); t != "" {
		q.Set("msToken", t)
	}
	b, err := c.requete(ctx, http.MethodPost, c.im+o.chemin+"?"+q.Encode(), "application/x-protobuf", c.enveloppe(o, corps))
	if err != nil {
		return nil, err
	}
	r, err := lireChamps(b)
	if err != nil || r.u(1) != uint64(o.typ) {
		return nil, errProto
	}
	if s := r.u(3); s != 0 {
		return nil, &errStatut{o.typ, s}
	}
	m := r.m(6).m(o.typ)
	if len(m) == 0 {
		m = r.m(8).m(o.typ) // sends: seen there too
	}
	return m, nil
}

// boite: the ten most recent conversations, one-on-one or groups, each with
// its last messages.
func (c *client) boite(ctx context.Context, groupes bool) ([]infoConv, []ligne, error) {
	o := ordre{chemin: "/v2/message/get_by_user_init", typ: 203, sous: 10006}
	if groupes {
		o.sous, o.champ6 = 10002, 1
	}
	r, err := c.appeler(ctx, o, ecrit{}.u(1, 0))
	if err != nil {
		return nil, nil, err
	}
	var convs []infoConv
	for _, m := range r.l(2) {
		if ic := lireConv(m); ic.ID != "" {
			convs = append(convs, ic)
		}
	}
	return convs, lireLignes(r.l(1)), nil
}

// fil: the two cursors of the feed of all conversations' messages (µs).
type fil [2]uint64

// depuis: every conversation's messages after the cursors, oldest first.
// Also returns the next cursors, and whether there is more.
func (c *client) depuis(ctx context.Context, f fil, n int) ([]ligne, fil, bool, error) {
	var corps ecrit
	for i, cur := range f {
		corps = corps.m(1, ecrit{}.u(1, uint64(i)).u(2, cur).u(3, uint64(n)).u(4, 8))
	}
	r, err := c.appeler(ctx, ordre{chemin: "/v1/message/get_by_user_combo", typ: 204, sous: 10074, version: "1.8.3", git: "0120411:master"}, corps)
	if err != nil {
		return nil, f, false, err
	}
	var l []ligne
	encore := false
	for _, voie := range r.l(1) {
		k := voie.u(1)
		if k > 1 {
			continue
		}
		msgs := lireLignes(voie.l(2))
		l = append(l, msgs...)
		if s := voie.u(5); s > f[k] {
			f[k] = s
			encore = encore || (voie.u(4) != 0 && len(msgs) > 0)
		}
	}
	return l, f, encore, nil
}

// cible: a conversation, as TikTok's commands name it.
type cible struct {
	ID     string
	Court  uint64
	Groupe bool
	Ticket string
}

func (c cible) genre() uint64 {
	if c.Groupe {
		return 2
	}
	return 1
}

func (c cible) champ6() uint64 {
	if c.Groupe {
		return 1
	}
	return 0
}

// historique: n messages before the cursor (µs, 0: the latest), newest first.
func (c *client) historique(ctx context.Context, cv cible, curseur uint64, n int) ([]ligne, error) {
	r, err := c.appeler(ctx, ordre{chemin: "/v1/message/get_by_conversation", typ: 301, sous: 1, appli: true},
		ecrit{}.s(1, cv.ID).u(2, cv.genre()).u(3, cv.Court).u(4, 1).u(5, curseur).u(6, uint64(n)))
	if err != nil {
		return nil, err
	}
	return lireLignes(r.l(1)), nil
}

// envoyer: a message already written (fields 4 and above). Never sent again
// on a doubtful answer: it could arrive twice.
func (c *client) envoyer(ctx context.Context, cv cible, uuid string, suite ecrit) (string, error) {
	o := ordre{chemin: "/v1/message/send", typ: 100, sous: 10009, champ6: cv.champ6()}
	if cv.Groupe {
		o.sous = 10014
	}
	corps := append(ecrit{}.s(1, cv.ID).u(2, cv.genre()).u(3, cv.Court), suite...)
	r, err := c.appeler(ctx, o, corps)
	if err != nil {
		return "", err
	}
	if s := r.u(3); s != 0 {
		return "", &errStatut{100, s}
	}
	if s := r.u(5); s != 0 {
		return "", &errStatut{100, s}
	}
	id := r.id(1)
	if id == "" || (r.s(4) != "" && r.s(4) != uuid) {
		return "", errors.New("réponse sans numéro de message : vérifiez dans TikTok avant de renvoyer")
	}
	return id, nil
}

// reagir: adds (or removes) my reaction.
func (c *client) reagir(ctx context.Context, cv cible, msg uint64, uuid, emoji string, ajout bool) error {
	action := uint64(1)
	if ajout {
		action = 0
	}
	corps := ecrit{}.s(1, cv.ID).u(2, cv.genre()).u(3, cv.Court).u(4, msg).s(5, uuid).
		m(6, ecrit{}.u(1, action).s(2, "e:"+emoji).s(4, c.moi))
	_, err := c.appeler(ctx, ordre{chemin: "/v1/message/set_property", typ: 705, sous: 10008, champ6: cv.champ6()},
		ecrit{}.m(1, corps).s(2, "deprecated"))
	return err
}

// marquerLu: the conversation read up to « rang » (µs).
func (c *client) marquerLu(ctx context.Context, cv cible, rang uint64) error {
	_, err := c.appeler(ctx, ordre{chemin: "/v3/conversation/mark_read", typ: 604, sous: 1},
		ecrit{}.s(1, cv.ID).u(2, cv.Court).u(3, cv.genre()).u(4, rang).u(5, 0).u(6, 0))
	return err
}

// ---- Account and people ----

// compte: whose session it is, or errSession.
func (c *client) compte(ctx context.Context) (personne, error) {
	b, err := c.requete(ctx, http.MethodGet, c.web+"/passport/web/account/info/?aid=1459&account_sdk_source=web&sdk_version=2.1.12-tiktok", "application/json", nil)
	if err != nil {
		return personne{}, err
	}
	var r struct {
		Message string `json:"message"`
		Data    struct {
			Name      string `json:"name"`
			UserIDStr string `json:"user_id_str"`
			Username  string `json:"username"`
			Ecran     string `json:"screen_name"`
			Avatar    string `json:"avatar_url"`
		} `json:"data"`
	}
	if json.Unmarshal(b, &r) != nil {
		return personne{}, errors.New("réponse de TikTok illisible")
	}
	d := r.Data
	if r.Message != "success" {
		if d.Name == "session_expired" {
			return personne{}, errSession
		}
		return personne{}, errors.New("compte illisible")
	}
	if !formeNumeros.MatchString(d.UserIDStr) || d.UserIDStr == "0" {
		return personne{}, errSession
	}
	return personne{ID: d.UserIDStr, Nom: firstOf(d.Ecran, d.Username), Pseudo: d.Username, Photo: d.Avatar}, nil
}

// profils: names and photos (20 people per request at most).
func (c *client) profils(ctx context.Context, ids []string) ([]personne, error) {
	j, _ := json.Marshal(ids)
	q := url.Values{"aid": {"1988"}, "user_ids": {string(j)}}
	b, err := c.requete(ctx, http.MethodGet, c.web+"/tiktok/v1/im/user/profile/?"+q.Encode(), "application/json", nil)
	if err != nil {
		return nil, err
	}
	var r struct {
		Code  int `json:"status_code"`
		Users []struct {
			P struct {
				ID      string `json:"user_id_str"`
				Pseudo  string `json:"unique_id"`
				Nom     string `json:"nick_name"`
				Avatars struct {
					Moyen struct {
						URLs []string `json:"url_list"`
					} `json:"avatar_medium"`
				} `json:"avatars"`
			} `json:"im_user_profile"`
		} `json:"users"`
	}
	if json.Unmarshal(b, &r) != nil {
		return nil, errors.New("profils illisibles")
	}
	if r.Code != 0 {
		return nil, &errStatut{0, uint64(max(0, r.Code))}
	}
	var l []personne
	for _, u := range r.Users {
		if !formeNumeros.MatchString(u.P.ID) {
			continue
		}
		pe := personne{ID: u.P.ID, Nom: firstOf(strings.TrimSpace(u.P.Nom), u.P.Pseudo), Pseudo: u.P.Pseudo}
		if len(u.P.Avatars.Moyen.URLs) > 0 {
			pe.Photo = u.P.Avatars.Moyen.URLs[0]
		}
		l = append(l, pe)
	}
	return l, nil
}

func nombre(s string) uint64 {
	v, _ := strconv.ParseUint(s, 10, 64)
	return v
}
