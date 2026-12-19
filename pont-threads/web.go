package main

// Access to threads.com: the page (its tokens and the account), the GraphQL
// requests, files and the live socket.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/rs/zerolog"
	"go.mau.fi/mautrix-meta/pkg/instameow/mdCoreSync"
	"go.mau.fi/mautrix-meta/pkg/messagix/dgw"
	"google.golang.org/protobuf/proto"
)

const (
	origine    = "https://www.threads.com"
	passerell  = "wss://gateway.threads.com/ws/lightspeed"
	appWeb     = "238260118697367" // Threads' web application id (public)
	dureeJet   = 6 * time.Hour     // the page's tokens are renewed after that
	maxPageWeb = 24 << 20
)

// errSession: threads.com no longer recognizes the session.
var errSession = errors.New("Threads a fermé la session")

// errVerif: Meta wants something done on the site first. Jasette never tries
// to get around it.
var errVerif = errors.New("Threads demande une vérification : ouvrez threads.com, répondez-y, puis reconnectez-vous ici")

type errHTTP struct{ code int }

func (e *errHTTP) Error() string { return fmt.Sprintf("HTTP %d", e.code) }

// errMeta: a refusal in Meta's own format (HTTP 200 with an error number).
type errMeta struct {
	code  int64
	texte string
}

func (e *errMeta) Error() string {
	if e.texte == "" {
		return fmt.Sprintf("erreur %d", e.code)
	}
	return fmt.Sprintf("erreur %d (%s)", e.code, shorten(e.texte, 120))
}

// limite: Threads asks to slow down.
func limite(err error) bool {
	var h *errHTTP
	var m *errMeta
	return errors.As(err, &h) && h.code == http.StatusTooManyRequests || errors.As(err, &m) && m.code == 1675004
}

// refusJetons: refused before being run, because the page's tokens are too
// old (or the session is over: the page will tell).
func refusJetons(err error) bool {
	var h *errHTTP
	var m *errMeta
	if errors.As(err, &h) {
		return h.code == 401 || h.code == 403
	}
	return errors.As(err, &m) && (m.code == 1357001 || m.code == 1357004 || m.code == 1357054)
}

type compte struct{ moi, pseudo, photo string }

type jetons struct {
	dtsg, lsd, rev, spinT, av string
	app, appareil, fbid       string
}

type client struct {
	base, ws string // tests point them at a local server
	hc       *http.Client
	ua       string
	rest     *throttle
	cdn      *throttle

	mu      sync.Mutex
	cookies map[string]string
	change  bool // cookies renewed by Threads since the last save
	jet     jetons
	pris    time.Time
	repos   time.Time // no reading before that (Threads said « slow down »)
	recul   time.Duration

	amorce sync.Mutex // one page load at a time
}

func newClient(sf *sessionFile, rest, cdn *throttle) *client {
	c := &client{base: origine, ws: passerell, ua: firstOf(sf.UserAgent, agentDefaut), rest: rest, cdn: cdn,
		cookies: maps.Clone(sf.Cookies)}
	c.jet.appareil = sf.Appareil
	c.hc = &http.Client{
		Transport: http.DefaultTransport.(*http.Transport).Clone(),
		// Cookies are only for threads.com: a redirect elsewhere is not followed.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 4 || req.URL.Host != via[0].URL.Host {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	return c
}

func (c *client) enteteCookies() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var l []string
	for _, k := range slices.Sorted(maps.Keys(c.cookies)) {
		l = append(l, k+"="+c.cookies[k])
	}
	return strings.Join(l, "; ")
}

func (c *client) cookie(nom string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cookies[nom]
}

// renouveler: the cookies Threads sets again.
func (c *client) renouveler(r *http.Response) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, k := range r.Cookies() {
		if k.MaxAge < 0 || k.Value == "" || (!k.Expires.IsZero() && k.Expires.Before(time.Now())) {
			if _, ok := c.cookies[k.Name]; ok {
				delete(c.cookies, k.Name)
				c.change = true
			}
		} else if cookieValide(k.Name, k.Value) && c.cookies[k.Name] != k.Value {
			c.cookies[k.Name] = k.Value
			c.change = true
		}
	}
}

// cookiesNeufs: the cookies to save, if Threads changed them.
func (c *client) cookiesNeufs() (map[string]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.change || c.cookies["sessionid"] == "" {
		return nil, false
	}
	c.change = false
	return maps.Clone(c.cookies), true
}

func (c *client) faire(req *http.Request) ([]byte, *http.Response, error) {
	for k, v := range enTetesNavigateur(c.ua) {
		req.Header[k] = v
	}
	req.Header.Set("Cookie", c.enteteCookies())
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	c.renouveler(resp)
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPageWeb))
	return b, resp, err
}

// ---- The page ----

// defini: a block the page defines ("Nom",[],{…}).
func defini(html []byte, nom string, v any) bool {
	i := bytes.Index(html, []byte(`"`+nom+`",[],`))
	if i < 0 {
		return false
	}
	return json.NewDecoder(bytes.NewReader(html[i+len(nom)+6:])).Decode(v) == nil
}

var (
	reActeur = regexp.MustCompile(`"actorID":"([1-9]\d*)"`)
	reDTSG   = regexp.MustCompile(`"dtsg":\{"token":"([^"]+)"`)
)

// verification: a page where Meta wants an answer (challenge, checkpoint…).
func verification(chemin string) bool {
	for _, s := range []string{"/challenge", "/checkpoint", "/accounts/suspended", "/accounts/disabled", "/consent"} {
		if strings.Contains(chemin, s) {
			return true
		}
	}
	return false
}

// amorcer: loads threads.com's page: who is logged in, and the tokens the
// requests need. errSession when nobody is.
func (c *client) amorcer(ctx context.Context) (*compte, error) {
	c.amorce.Lock()
	defer c.amorce.Unlock()
	if err := c.rest.wait(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Sec-Fetch-Dest", "document")
	req.Header.Set("Sec-Fetch-Mode", "navigate")
	req.Header.Set("Sec-Fetch-Site", "none")
	req.Header.Set("Upgrade-Insecure-Requests", "1")
	html, resp, err := c.faire(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		if verification(resp.Header.Get("Location")) {
			return nil, errVerif
		}
		return nil, errSession
	}
	if verification(resp.Request.URL.Path) {
		return nil, errVerif
	}
	if resp.StatusCode == 401 {
		return nil, errSession
	}
	if resp.StatusCode != 200 {
		return nil, &errHTTP{resp.StatusCode}
	}
	return c.lirePage(html)
}

func (c *client) lirePage(html []byte) (*compte, error) {
	var partage struct {
		Viewer *struct {
			FBID   ident  `json:"fbid"`
			Pseudo string `json:"username"`
			Photo  string `json:"profile_picture_url"`
			Messag ident  `json:"interop_messaging_user_fbid"`
		} `json:"viewer"`
	}
	if !defini(html, "BarcelonaSharedData", &partage) {
		return nil, errors.New("page de Threads illisible (le site a peut-être changé)")
	}
	if partage.Viewer == nil {
		return nil, errSession
	}
	var dtsg, lsd struct {
		Token string `json:"token"`
	}
	defini(html, "DTSGInitData", &dtsg)
	if dtsg.Token == "" {
		defini(html, "DTSGInitialData", &dtsg)
	}
	if m := reDTSG.FindSubmatch(html); dtsg.Token == "" && m != nil {
		dtsg.Token = string(m[1])
	}
	defini(html, "LSD", &lsd)
	var site struct {
		Rev entier `json:"client_revision"`
		T   entier `json:"__spin_t"`
	}
	defini(html, "SiteData", &site)
	var util struct {
		Acteur ident `json:"NON_FACEBOOK_USER_ID"`
	}
	defini(html, "CurrentUserInitialData", &util)
	var appareil struct {
		ID string `json:"clientID"`
	}
	defini(html, "MqttWebDeviceID", &appareil)
	var direct struct {
		App  ident `json:"appId"`
		FBID ident `json:"fbId"`
	}
	defini(html, "DGWWebConfig", &direct)

	v := partage.Viewer
	j := jetons{dtsg: dtsg.Token, lsd: lsd.Token, rev: strconv.FormatInt(int64(site.Rev), 10),
		spinT: strconv.FormatInt(int64(site.T), 10), app: firstOf(string(direct.App), appWeb), fbid: zeroVide(direct.FBID)}
	if m := reActeur.FindSubmatch(html); m != nil {
		j.av = string(m[1])
	}
	j.av = firstOf(j.av, zeroVide(util.Acteur), zeroVide(v.FBID))
	j.fbid = firstOf(j.fbid, zeroVide(v.FBID), j.av)
	if j.dtsg == "" || j.lsd == "" || j.av == "" {
		return nil, errors.New("page de Threads incomplète (le site a peut-être changé)")
	}
	c.mu.Lock()
	// The same device for the whole life of the session, like a browser.
	j.appareil = firstOf(c.jet.appareil, appareil.ID, uuid4())
	c.jet, c.pris = j, time.Now()
	c.mu.Unlock()
	return &compte{moi: firstOf(zeroVide(v.Messag), j.fbid), pseudo: v.Pseudo, photo: v.Photo}, nil
}

func zeroVide(i ident) string {
	if i == "0" {
		return ""
	}
	return string(i)
}

func uuid4() string {
	var b [16]byte
	for i := range b {
		b[i] = byte(rand.IntN(256))
	}
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func (c *client) appareil() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.jet.appareil
}

func (c *client) jetonsFrais(ctx context.Context) (jetons, error) {
	c.mu.Lock()
	j, ok := c.jet, time.Since(c.pris) < dureeJet
	c.mu.Unlock()
	if ok {
		return j, nil
	}
	if _, err := c.amorcer(ctx); err != nil {
		return j, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.jet, nil
}

// jazoest: the page's checksum of its token.
func jazoest(s string) string {
	n := 0
	for _, r := range s {
		n += int(r)
	}
	return "2" + strconv.Itoa(n)
}

// numeroEnvoi: the « offline threading id » the page gives to what it sends
// (milliseconds, then 22 random bits); Threads uses it to drop doubles.
func numeroEnvoi() string {
	return strconv.FormatInt(time.Now().UnixMilli()<<22|rand.Int64N(1<<22), 10)
}

// ---- GraphQL ----

// graphql: one request. Refused because of old tokens (so never run), it goes
// once more with new ones; in every other case it is never sent twice.
func (c *client) graphql(ctx context.Context, r requete, vars map[string]any, out any) error {
	j, err := c.jetonsFrais(ctx)
	if err != nil {
		return err
	}
	err = c.poster(ctx, j, r, vars, out)
	if !refusJetons(err) {
		return err
	}
	if _, e := c.amorcer(ctx); e != nil {
		return e
	}
	if j, e := c.jetonsFrais(ctx); e == nil {
		return c.poster(ctx, j, r, vars, out)
	}
	return err
}

// lecture: a graphql request that reads: none while Threads asks to rest.
func (c *client) lecture(ctx context.Context, r requete, vars map[string]any, out any) error {
	c.mu.Lock()
	repos := time.Until(c.repos) > 0
	c.mu.Unlock()
	if repos {
		return &errHTTP{http.StatusTooManyRequests}
	}
	err := c.graphql(ctx, r, vars, out)
	c.mu.Lock()
	defer c.mu.Unlock()
	if limite(err) {
		c.recul = min(max(2*c.recul, 2*time.Minute), time.Hour)
		c.repos = time.Now().Add(c.recul)
	} else if err == nil {
		c.recul = 0
	}
	return err
}

func (c *client) poster(ctx context.Context, j jetons, r requete, vars map[string]any, out any) error {
	if err := c.rest.wait(ctx); err != nil {
		return err
	}
	v, err := json.Marshal(vars)
	if err != nil {
		return err
	}
	f := url.Values{
		"av": {j.av}, "__user": {"0"}, "__a": {"1"}, "__comet_req": {"29"}, "dpr": {"1"},
		"__rev": {j.rev}, "__spin_r": {j.rev}, "__spin_b": {"trunk"}, "__spin_t": {j.spinT},
		"fb_dtsg": {j.dtsg}, "jazoest": {jazoest(j.dtsg)}, "lsd": {j.lsd},
		"fb_api_caller_class": {"RelayModern"}, "fb_api_req_friendly_name": {r.nom},
		"server_timestamps": {"true"}, "variables": {string(v)}, "doc_id": {r.doc},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/graphql", strings.NewReader(f.Encode()))
	if err != nil {
		return err
	}
	for k, v := range map[string]string{
		"Accept": "*/*", "Content-Type": "application/x-www-form-urlencoded",
		"X-FB-LSD": j.lsd, "X-FB-Friendly-Name": r.nom, "X-CSRFToken": c.cookie("csrftoken"), "X-IG-App-ID": j.app,
		"Origin": c.base, "Referer": c.base + "/messages/",
		"Sec-Fetch-Dest": "empty", "Sec-Fetch-Mode": "cors", "Sec-Fetch-Site": "same-origin",
	} {
		req.Header.Set(k, v)
	}
	b, resp, err := c.faire(req)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		if verification(resp.Header.Get("Location")) {
			return errVerif
		}
		return &errHTTP{http.StatusUnauthorized}
	}
	if resp.StatusCode != 200 {
		return &errHTTP{resp.StatusCode}
	}
	return lireReponse(b, out)
}

// lireReponse: Meta's envelope: {"data":…}, {"errors":[…]} or {"error":N,…}.
func lireReponse(b []byte, out any) error {
	b = bytes.TrimPrefix(bytes.TrimSpace(b), []byte("for (;;);"))
	var env struct {
		Data    json.RawMessage `json:"data"`
		Error   entier          `json:"error"`
		Resume  string          `json:"errorSummary"`
		Erreurs []struct {
			Message string `json:"message"`
			Code    entier `json:"code"`
		} `json:"errors"`
	}
	// The first document only: Relay may stream others after it.
	if err := json.NewDecoder(bytes.NewReader(b)).Decode(&env); err != nil {
		return errors.New("réponse de Threads illisible")
	}
	if env.Error != 0 {
		return &errMeta{int64(env.Error), env.Resume}
	}
	if len(env.Erreurs) > 0 && videJSON(env.Data) {
		return &errMeta{int64(env.Erreurs[0].Code), env.Erreurs[0].Message}
	}
	if videJSON(env.Data) {
		return errors.New("réponse de Threads vide")
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(env.Data, out); err != nil {
		return errors.New("réponse de Threads inattendue (le site a peut-être changé)")
	}
	return nil
}

// videJSON: nothing, null, or an object whose fields are all null.
func videJSON(b json.RawMessage) bool {
	if len(b) == 0 || string(b) == "null" {
		return true
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil {
		return false
	}
	for _, v := range m {
		if string(v) != "null" {
			return false
		}
	}
	return true
}

// ---- What the bridge asks ----

func (c *client) boite(ctx context.Context) (*thBoite, error) {
	if _, err := c.jetonsFrais(ctx); err != nil { // the device id comes from the page
		return nil, err
	}
	var r struct {
		B *thBoite `json:"get_slide_mailbox_for_iris_subscription"`
	}
	err := c.lecture(ctx, reqBoite, map[string]any{
		"device_id_for_iris_subscription": c.appareil(), "folder": "INBOX", drapeauChatDirect: true, drapeauQnA: true,
	}, &r)
	if err == nil && r.B == nil {
		err = errors.New("boîte de réception absente de la réponse")
	}
	return r.B, err
}

func (c *client) fil(ctx context.Context, id string) (*thFil, error) {
	var r struct {
		F *thFil `json:"get_slide_thread"`
	}
	err := c.lecture(ctx, reqFil, map[string]any{"thread_fbid": id, "min_uq_seq_id": 0, drapeauChatDirect: true, drapeauQnA: true}, &r)
	if err == nil && r.F == nil {
		err = errors.New("conversation absente de la réponse")
	}
	return r.F, err
}

// messages: the 20 newest; also the conversation's node id, for older pages.
func (c *client) messages(ctx context.Context, id string) (*thFil, error) {
	var r struct {
		F *thFil `json:"get_slide_thread"`
	}
	err := c.lecture(ctx, reqMessages, drapeauxFil(map[string]any{"thread_fbid": id, "min_uq_seq_id": 0}), &r)
	if err == nil && (r.F == nil || r.F.Messages == nil) {
		err = errors.New("messages absents de la réponse")
	}
	return r.F, err
}

func (c *client) messagesAvant(ctx context.Context, noeud, curseur string) (*thMessages, error) {
	var r struct {
		A *thFil `json:"fetch__SlideThread"`
		B *thFil `json:"node"`
	}
	err := c.lecture(ctx, reqMessagesAvant, drapeauxFil(map[string]any{
		"id": noeud, "first": maxPage, "after": curseur, "before": nil, "last": nil, "has_live_chats": true,
	}), &r)
	if err != nil {
		return nil, err
	}
	for _, f := range []*thFil{r.A, r.B} {
		if f != nil && f.Messages != nil {
			return f.Messages, nil
		}
	}
	return nil, errors.New("messages absents de la réponse")
}

func (c *client) envoyer(ctx context.Context, conv, texte, repond, numero string) (*thNoeudMsg, error) {
	var r struct {
		M *struct {
			thNoeudMsg
			MID   ident  `json:"message_id"`
			Temps entier `json:"timestamp_ms"`
		} `json:"send_slide_text_message"`
	}
	err := c.graphql(ctx, reqEnvoi, map[string]any{
		"thread_fbid": conv, "recipient_fbids": []string{}, "text_body": map[string]any{"sensitive_string_value": texte},
		"offline_threading_id": numero, "replied_to_message_id": nulSiVide(repond), "forwarded_message_id": nil,
		"send_silently": false, "mentioned_users": []string{}, "logging_data": nil, drapeauQnA: true,
	}, &r)
	if err != nil {
		return nil, err
	}
	if r.M == nil {
		return nil, errors.New("Threads n'a pas confirmé l'envoi")
	}
	n := r.M.thNoeudMsg
	if n.Micg == nil {
		n.Micg = &thMessage{}
	}
	n.Micg.ID = ident(firstOf(string(n.Micg.ID), string(r.M.MID)))
	if n.Micg.Temps == 0 {
		n.Micg.Temps = r.M.Temps
	}
	return &n, nil
}

func nulSiVide(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (c *client) reagir(ctx context.Context, msg, emoji string) error {
	return c.graphql(ctx, reqReaction, map[string]any{"message_id": msg, "reaction": emoji, "offline_threading_id": numeroEnvoi(), "logging_data": nil}, nil)
}

func (c *client) oterReaction(ctx context.Context, msg, emoji string) error {
	return c.graphql(ctx, reqSansReaction, map[string]any{"message_id": msg, "reaction": emoji, "offline_threading_id": numeroEnvoi()}, nil)
}

func (c *client) marquerLu(ctx context.Context, conv string, temps int64) error {
	return c.graphql(ctx, reqLu, map[string]any{"thread_fbid": conv, "timestamp_ms": strconv.FormatInt(temps, 10)}, nil)
}

func (c *client) retirer(ctx context.Context, msg string) error {
	return c.graphql(ctx, reqRetirer, map[string]any{"message_id": msg, "offline_threading_id": numeroEnvoi()}, nil)
}

func (c *client) modifier(ctx context.Context, msg, texte string) error {
	return c.graphql(ctx, reqModifier, map[string]any{"message_id": msg, "new_text_body": map[string]any{"sensitive_string_value": texte},
		"offline_threading_id": numeroEnvoi(), "logging_data": nil}, nil)
}

// fichier: a photo or an attachment from Meta's CDN. No cookie goes there:
// the addresses are signed.
func (c *client) fichier(ctx context.Context, u string) (*http.Response, error) {
	if err := c.cdn.wait(ctx); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range enTetesNavigateur(c.ua) {
		req.Header[k] = v
	}
	req.Header.Set("Referer", origine+"/")
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, &errHTTP{resp.StatusCode}
	}
	return resp, nil
}

// ---- The live socket ----

// memeAgent: the socket presents the login window's User-Agent, like the rest
// (the dgw package has its own by default).
type memeAgent struct {
	rt http.RoundTripper
	ua string
}

func (m memeAgent) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("User-Agent", m.ua)
	return m.rt.RoundTrip(r)
}

// initDirect: the subscription, from the last change applied.
func initDirect(app, appareil string, seq, instantane int64, echecs int) ([]byte, error) {
	j := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	return json.Marshal(map[string]any{
		"app_id": app, "device_id": appareil, "request_id": 4 + echecs, "type": 2,
		"payload": j(map[string]any{
			"database": 231, "epoch_id": 0, "failure_count": echecs, "version": "-3",
			"last_applied_cursor": j(map[string]any{"seq_id": seq}),
			"sync_params": j(map[string]any{
				"user_agent": "WMI Web", "is_js_web_client": true, "snapshot_at_ms": instantane,
				"prevalidated_graphql_doc_id": reqDeltas.doc,
				"graphql_variables":           j(map[string]any{drapeauQnA: true}),
			}),
		}),
	})
}

// lireTrame: the changes carried by one frame of the socket.
func lireTrame(b []byte) ([]*mdCoreSync.Operation, error) {
	var env struct {
		Code    entier `json:"error_code"`
		Payload []byte `json:"payload"`
	}
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, errors.New("trame illisible")
	}
	if env.Code != 0 {
		return nil, &errMeta{code: int64(env.Code)}
	}
	var r mdCoreSync.LSResponse
	if err := proto.Unmarshal(env.Payload, &r); err != nil {
		return nil, errors.New("trame illisible (contenu)")
	}
	return r.Operations, nil
}

// lireDeltas: a « delta » operation's changes: one answer of SlideUQPPDeltasQuery,
// or a list of them.
func lireDeltas(s string) ([]*thDelta, error) {
	type rep struct {
		Data struct {
			L []*thDelta `json:"slide_delta_processor"`
		} `json:"data"`
	}
	var l []rep
	if strings.HasPrefix(strings.TrimSpace(s), "[") {
		if err := json.Unmarshal([]byte(s), &l); err != nil {
			return nil, errors.New("changements illisibles")
		}
	} else {
		var r rep
		if err := json.Unmarshal([]byte(s), &r); err != nil {
			return nil, errors.New("changements illisibles")
		}
		l = append(l, r)
	}
	var out []*thDelta
	for _, r := range l {
		for _, d := range r.Data.L {
			if d != nil {
				out = append(out, d)
			}
		}
	}
	return out, nil
}

// direct: one connection of the live socket, until it drops. The dgw package
// prints frames in its logs (hence message content): its logger is muted.
func (c *client) direct(ctx context.Context, seq, instantane int64, echecs int, op func(*mdCoreSync.Operation) error) error {
	j, err := c.jetonsFrais(ctx)
	if err != nil {
		return err
	}
	muet := zerolog.Nop()
	ctx = muet.WithContext(ctx)
	s := dgw.NewSocket(dgw.SocketOptions{
		GetCookies: c.enteteCookies, Origin: origine, WSURL: c.ws, Log: muet,
		DialOpts: websocket.DialOptions{HTTPClient: &http.Client{Transport: memeAgent{c.hc.Transport, c.ua}}},
		AppID:    j.app, UserID: j.fbid, DeviceID: j.appareil,
		OnConnect: func(ctx context.Context, s *dgw.Socket, fatal func(error)) error {
			init, err := initDirect(j.app, j.appareil, seq, instantane, echecs)
			if err != nil {
				return err
			}
			_, err = s.EstablishStream(ctx, dgw.StreamInit{
				InitPayload: init,
				FrameHandler: func(_ context.Context, b []byte) error {
					ops, err := lireTrame(b)
					for _, o := range ops {
						if err = op(o); err != nil {
							break
						}
					}
					return err
				},
				OnClose: func(dgw.EndOfDataReason) { go fatal(errors.New("flux fermé par Threads")) },
			})
			return err
		},
	})
	return s.Connect(ctx)
}

func (c *client) fermer() { c.hc.CloseIdleConnections() }
