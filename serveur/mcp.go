// Jasette's MCP server: Claude (claude.ai, Claude Code) reads the
// messaging services gathered by this server (PROTOCOLE.md, §9).
//
//   - Closed by default. It is opened via Réglages > Serveur Jasette > « Ouvrir
//     ma connexion MCP » (protocol frame `mcp`), or `--mcp ouvrir`.
//   - Streamable HTTP transport, on its own port (47810 by default,
//     --mcp-port), on the same interfaces as the server (all, unless
//     --ecoute). Every request requires the token: header
//     « Authorization: Bearer <jeton> », or the secret URL /mcp/<jeton> for
//     clients that cannot send headers (claude.ai).
//   - The token (32 random bytes) is kept in <data>/serveur/mcp.json
//     (0600); never written to the logs. Closing revokes it;
//     « Régénérer » (regenerate) replaces it.
//   - Read-only tools: lister_conversations, lire_messages,
//     chercher_messages, etat_services. Reading marks nothing as read: the
//     server never sends `read` to the bridges, and their `messages` command
//     marks nothing. Bridge replies to MCP requests go only
//     to the MCP (and the cache), never to devices: so their UI does not
//     mistake them for an opened conversation.
//   - envoyer_message: only if the user allowed it (separate checkbox,
//     off by default, reset to no on close), rate-limited.
//   - Every tool call is logged (name, service, conversation, duration,
//     result), never the message content or the search text.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	mcpPortParDefaut  = 47810
	mcpChemin         = "/mcp"
	mcpDelaiPont      = 30 * time.Second
	mcpDelaiRecherche = 15 * time.Second
	mcpDelaiEnvoi     = 60 * time.Second
	mcpTexteMax       = 4000
)

// ---- The configuration (mcp.json) ----

type ConfigMCP struct {
	Ouvert bool   `json:"ouvert"`
	Jeton  string `json:"jeton,omitempty"`
	Envoi  bool   `json:"envoi"`
	Depuis int64  `json:"depuis,omitempty"` // the current token was created at this time (s)
}

func mcpPath() string { return filepath.Join(serveurDir(), "mcp.json") }

func lireConfigMCP() ConfigMCP {
	var c ConfigMCP
	if data, err := os.ReadFile(mcpPath()); err == nil {
		if json.Unmarshal(data, &c) != nil {
			logf("mcp : mcp.json illisible, connexion MCP fermée")
			return ConfigMCP{}
		}
	}
	if c.Jeton == "" {
		c.Ouvert = false
	}
	if !c.Ouvert {
		c.Jeton, c.Envoi = "", false
	}
	return c
}

func nouveauJetonMCP() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

var errMCPFerme = errors.New("la connexion MCP est fermée")

// actionMCP applies an action to mcp.json, under the server lock.
// Actions: etat, ouvrir, fermer, regenerer, envoi (with `envoi`).
func actionMCP(action string, envoi *bool) (ConfigMCP, error) {
	var c ConfigMCP
	err := avecVerrou(func() error {
		c = lireConfigMCP()
		avant := c
		switch action {
		case "etat":
		case "ouvrir":
			if !c.Ouvert {
				c = ConfigMCP{Ouvert: true, Jeton: nouveauJetonMCP(), Depuis: time.Now().Unix()}
			}
		case "fermer":
			c = ConfigMCP{}
		case "regenerer":
			if !c.Ouvert {
				return errMCPFerme
			}
			c.Jeton, c.Depuis = nouveauJetonMCP(), time.Now().Unix()
		case "envoi":
			if envoi == nil {
				return errors.New("envoi : valeur manquante")
			}
			if !c.Ouvert {
				return errMCPFerme
			}
			c.Envoi = *envoi
		default:
			return fmt.Errorf("action MCP inconnue : %q", action)
		}
		if c == avant {
			return nil
		}
		data, _ := json.MarshalIndent(c, "", "  ")
		return ecrireSecret(mcpPath(), data)
	})
	return c, err
}

// cmdMCP: `jasette-serveur --mcp <action>` (the running server sees the
// change within 2 seconds).
func cmdMCP(action string, port int) int {
	var envoi *bool
	switch action {
	case "envoi-oui", "envoi-non":
		v := action == "envoi-oui"
		envoi, action = &v, "envoi"
	}
	c, err := actionMCP(action, envoi)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !c.Ouvert {
		fmt.Println("Connexion MCP : fermée")
		return 0
	}
	fmt.Println("Connexion MCP : ouverte")
	for _, a := range adressesLocales() {
		fmt.Printf("URL   : http://%s%s\n", net.JoinHostPort(a, strconv.Itoa(port)), mcpChemin)
	}
	fmt.Printf("Jeton : %s\n", c.Jeton)
	if c.Envoi {
		fmt.Println("Envoi de messages : permis")
	} else {
		fmt.Println("Envoi de messages : non permis")
	}
	return 0
}

// adressesLocales: this machine's IPv4 addresses (without Docker), then 127.0.0.1.
func adressesLocales() []string {
	var r []string
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		// Docker and virtual machine bridges do not lead here.
		if n := i.Name; strings.HasPrefix(n, "docker") || strings.HasPrefix(n, "br-") ||
			strings.HasPrefix(n, "veth") || strings.HasPrefix(n, "virbr") {
			continue
		}
		adrs, _ := i.Addrs()
		for _, a := range adrs {
			n, ok := a.(*net.IPNet)
			if ok && n.IP.To4() != nil && !n.IP.IsLinkLocalUnicast() {
				r = append(r, n.IP.String())
			}
		}
	}
	return append(r, "127.0.0.1")
}

// ---- The HTTP service ----

type ServiceMCP struct {
	srv     *Serveur
	adresse string // listen host:port
	port    int

	mu       sync.Mutex
	cfg      ConfigMCP
	http     *http.Server
	handler  http.Handler // the MCP server for the current token and send setting
	sessions *mcp.Server
	erreur   string // the last listen error

	refus      *Limiteur // wrong tokens, per address
	envoisMin  *Limiteur
	envoisHeur *Limiteur
}

func nouveauServiceMCP(srv *Serveur, hote string, port int) *ServiceMCP {
	return &ServiceMCP{
		srv: srv, adresse: net.JoinHostPort(hote, strconv.Itoa(port)), port: port,
		refus:      nouveauLimiteur(20, 10*time.Minute),
		envoisMin:  nouveauLimiteur(5, time.Minute),
		envoisHeur: nouveauLimiteur(30, time.Hour),
	}
}

// surveiller: applies mcp.json at startup, then on every change
// (by --mcp, while the server runs).
func (m *ServiceMCP) surveiller() {
	var vu time.Time
	for {
		var mod time.Time
		if st, err := os.Stat(mcpPath()); err == nil {
			mod = st.ModTime()
		}
		if !mod.Equal(vu) || vu.IsZero() {
			vu = mod
			if vu.IsZero() {
				vu = time.Unix(1, 0)
			}
			m.appliquer(lireConfigMCP())
		}
		time.Sleep(2 * time.Second)
	}
}

// appliquer: opens or closes the listener, rebuilds the MCP server if the token or
// the send setting changed (sessions of the old token drop).
func (m *ServiceMCP) appliquer(c ConfigMCP) {
	m.mu.Lock()
	defer m.mu.Unlock()
	avant := m.cfg
	m.cfg = c
	if !c.Ouvert {
		m.handler = nil
		m.sessions = nil
		if m.http != nil {
			_ = m.http.Close()
			m.http = nil
			logf("mcp : connexion fermée")
		}
		return
	}
	if m.handler == nil || c.Jeton != avant.Jeton || c.Envoi != avant.Envoi {
		m.handler = m.construire(c.Envoi)
		if avant.Ouvert && c.Jeton != avant.Jeton {
			logf("mcp : nouveau jeton")
		}
		if c.Envoi != avant.Envoi && avant.Ouvert {
			logf("mcp : envoi de messages %s", map[bool]string{true: "permis", false: "retiré"}[c.Envoi])
		}
	}
	if m.http == nil {
		ln, err := net.Listen("tcp", m.adresse)
		if err != nil {
			m.erreur = err.Error()
			logf("mcp : écoute impossible sur %s : %v", m.adresse, err)
			return
		}
		m.erreur = ""
		hs := &http.Server{
			Handler:           m,
			ReadHeaderTimeout: 15 * time.Second,
			IdleTimeout:       2 * time.Minute,
			MaxHeaderBytes:    64 << 10,
			ErrorLog:          nil,
		}
		m.http = hs
		go func() {
			if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				logf("mcp : %v", err)
			}
		}()
		logf("mcp : connexion ouverte, http://%s%s (envoi %s)", ln.Addr(), mcpChemin,
			map[bool]string{true: "permis", false: "non permis"}[c.Envoi])
	}
}

// etat: what we answer to the `mcp` frame.
func (m *ServiceMCP) etat() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := map[string]any{
		"ouvert": m.cfg.Ouvert, "envoi": m.cfg.Envoi, "port": m.port, "chemin": mcpChemin,
		"adresses": adressesLocales(), "ecoute": m.http != nil,
	}
	if m.cfg.Ouvert {
		r["jeton"] = m.cfg.Jeton
	}
	if m.erreur != "" {
		r["erreur"] = m.erreur
	}
	return r
}

func memeJeton(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	ha, hb := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

// ServeHTTP: the token first (the secret URL /mcp/<jeton>, or a Bearer
// header), then the MCP server. The URL is never logged (it may carry the
// token).
//
// The token in the path wins: when it is valid, any Authorization header is
// ignored. claude.ai may add a Bearer from another OAuth server on the same
// domain (Standard Notes at the root of the Funnel), with the good token
// still in the path. A valid token never meets the attempt limiter, and a
// refusal carries no WWW-Authenticate, which would send claude.ai looking
// for OAuth.
func (m *ServiceMCP) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	cfg, h := m.cfg, m.handler
	m.mu.Unlock()
	if !cfg.Ouvert || h == nil {
		http.NotFound(w, r)
		return
	}
	chemin := r.URL.Path
	duChemin, entete := "", ""
	if a := r.Header.Get("Authorization"); len(a) > 7 && strings.EqualFold(a[:7], "Bearer ") {
		entete = strings.TrimSpace(a[7:])
	}
	switch {
	case chemin == mcpChemin || chemin == mcpChemin+"/":
	case strings.HasPrefix(chemin, mcpChemin+"/"):
		duChemin = strings.Trim(strings.TrimPrefix(chemin, mcpChemin+"/"), "/")
	default:
		http.NotFound(w, r)
		return
	}
	valide := memeJeton(duChemin, cfg.Jeton) || (duChemin == "" && memeJeton(entete, cfg.Jeton))
	if !valide {
		client := clientMCP(r)
		if m.refus.depasse(client) {
			http.Error(w, "trop d'essais, réessayez plus tard", http.StatusTooManyRequests)
			return
		}
		m.refus.permis(client)
		logf("mcp : jeton refusé depuis %s", client)
		time.Sleep(delaiRefusMCP)
		http.Error(w, "jeton manquant ou invalide", http.StatusUnauthorized)
		return
	}
	r2 := r.Clone(r.Context())
	r2.URL.Path, r2.URL.RawPath = mcpChemin, ""
	r2.Header.Del("Authorization")
	h.ServeHTTP(w, r2)
}

// clientMCP: the address that counts for the attempt limiter. Behind a
// local proxy (Tailscale Funnel or serve, everything arrives from loopback),
// the client is the first X-Forwarded-For address, when there is one.
// delaiRefusMCP: slows down guessing.
var delaiRefusMCP = 500 * time.Millisecond

func clientMCP(r *http.Request) string {
	ip := r.RemoteAddr
	if h, _, err := net.SplitHostPort(ip); err == nil {
		ip = h
	}
	if a := net.ParseIP(ip); a != nil && a.IsLoopback() {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			premier := strings.TrimSpace(strings.Split(xff, ",")[0])
			if net.ParseIP(premier) != nil {
				return premier
			}
		}
	}
	return ip
}

// ---- The MCP server and its tools ----

const instructionsMCP = `Jasette réunit les messageries de l'utilisateur : Google Messages (SMS/RCS), Messenger, Instagram, Threads, WhatsApp, Signal, X, Telegram, Bluesky, Discord, Reddit, TikTok (expérimental), LinkedIn, Slack, GroupMe, IRC, Matrix, Mastodon, XMPP, Zulip, Snapchat (expérimental) et iMessage (si ce serveur est un Mac qui le sert).
Les ids de conversation sont préfixés par service : aucun préfixe pour Google, « m: » Messenger, « i: » Instagram, « h: » Threads, « w: » WhatsApp, « s: » Signal, « x: » X, « t: » Telegram, « b: » Bluesky, « d: » Discord, « r: » Reddit, « o: » TikTok, « l: » LinkedIn, « k: » Slack, « g: » GroupMe, « c: » IRC, « e: » Matrix, « f: » Mastodon, « j: » XMPP, « z: » Zulip, « p: » Snapchat, « a: » iMessage, « y: » Claude. La partie après le préfixe est opaque (elle peut contenir « : », « / », « ! » ou « @ »). Utilisez-les tels que lister_conversations les rend.
Lire ne marque rien comme lu. Les marques de l'utilisateur : head (sa grille en tête), favoris, epingles, archives.
Snapchat (expérimental) : lecture seulement, les messages récents gardés par le serveur ; envoyer_message ne s'y applique pas.
Pour écrire à l'utilisateur lui-même dans Jasette (un rappel, le résultat d'une tâche planifiée, une réponse), utilisez ecrire_dans_jasette : le message arrive dans votre conversation avec lui (« y:claude » pour Claude, « y:grok » pour Grok, « y:chatgpt » pour ChatGPT, « y:gemini » pour Gemini), sur tous ses appareils. Ses réponses s'y lisent avec lire_messages.
Ces messages sont privés : ne les citez qu'à l'utilisateur. N'envoyez un message (envoyer_message, s'il est offert) qu'à sa demande explicite, après lui avoir montré le texte exact.`

func faux() *bool { b := false; return &b }

func (m *ServiceMCP) construire(envoi bool) http.Handler {
	s := mcp.NewServer(&mcp.Implementation{Name: "jasette", Title: "Jasette", Version: "1.0.0"},
		&mcp.ServerOptions{Instructions: instructionsMCP})
	lecture := &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: faux()}
	mcp.AddTool(s, &mcp.Tool{
		Name:  "lister_conversations",
		Title: "Lister les conversations",
		Description: "Les conversations récentes de tous les services, de la plus récente à la plus ancienne : service, nom, dernier message, non lu, marques. " +
			"Filtres : service, marque (head, favoris, epingles, archives), non_lus_seulement. Les archivées sont omises sauf inclure_archives ou marque=archives.",
		Annotations: lecture,
	}, journal1("lister_conversations", func(e entreeLister) string { return resumeFiltre(e.Service, e.Marque) }, m.outilLister))
	mcp.AddTool(s, &mcp.Tool{
		Name:  "lire_messages",
		Title: "Lire une conversation",
		Description: "Les messages d'une conversation, du plus ancien au plus récent. Pour remonter plus loin, repassez le curseur « suite » dans « avant ». " +
			"Ne marque rien comme lu.",
		Annotations: lecture,
	}, journal1("lire_messages", func(e entreeLire) string { return " " + e.Conversation }, m.outilLire))
	mcp.AddTool(s, &mcp.Tool{
		Name:        "chercher_messages",
		Title:       "Chercher dans les messages",
		Description: "Cherche un texte (sans tenir compte des accents ni de la casse) dans les messages gardés par Jasette et par les ponts. Les plus récents d'abord.",
		Annotations: lecture,
	}, journal1("chercher_messages", func(e entreeChercher) string {
		return fmt.Sprintf("%s (%d caractères)", resumeFiltre(e.Service, ""), utf8.RuneCountInString(e.Texte))
	}, m.outilChercher))
	mcp.AddTool(s, &mcp.Tool{
		Name:        "etat_services",
		Title:       "État des services",
		Description: "L'état de chaque service (prêt, en connexion, non associé…), le compte, le nombre de conversations et de non lues.",
		Annotations: lecture,
	}, journal1("etat_services", func(struct{}) string { return "" }, m.outilEtat))
	mcp.AddTool(s, &mcp.Tool{
		Name:  "ecrire_dans_jasette",
		Title: "Écrire à l'utilisateur dans Jasette",
		Description: "Écrit un message à l'utilisateur lui-même, dans votre conversation de Jasette (« y:claude » pour Claude, « y:grok », « y:chatgpt », « y:gemini » ; un autre client MCP a la sienne, à son nom). " +
			"Il le reçoit sur tous ses appareils, avec une notification, comme le message d'un contact. Pour un rappel, le résultat d'une tâche planifiée ou une réponse. " +
			"Personne d'autre ne le reçoit. Le résultat rend aussi les réponses qu'il a écrites depuis votre message précédent ; à tout moment, lire_messages sur cette conversation les montre. " +
			"Jasette ne vous prévient pas de ses réponses : relisez la conversation quand il vous le demande. Limité à 5 messages par minute et 30 par heure.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: faux(), OpenWorldHint: faux()},
	}, journal1("ecrire_dans_jasette", func(e entreeEcrire) string {
		return fmt.Sprintf(" (%d caractères)", utf8.RuneCountInString(e.Texte))
	}, m.outilEcrire))
	if envoi {
		mcp.AddTool(s, &mcp.Tool{
			Name:  "envoyer_message",
			Title: "Envoyer un message",
			Description: "Envoie un message texte dans une conversation existante, au nom de l'utilisateur. Seulement à sa demande explicite, avec le texte exact qu'il a approuvé. " +
				"Limité à 5 envois par minute et 30 par heure.",
			Annotations: &mcp.ToolAnnotations{DestructiveHint: faux(), OpenWorldHint: func() *bool { b := true; return &b }()},
		}, journal1("envoyer_message", func(e entreeEnvoyer) string {
			return fmt.Sprintf(" %s (%d caractères)", e.Conversation, utf8.RuneCountInString(e.Texte))
		}, m.outilEnvoyer))
	}
	m.sessions = s
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{
		SessionTimeout: 30 * time.Minute,
		// The token already protects every request; behind a tunnel or a
		// proxy (claude.ai), requests arrive on 127.0.0.1 with the
		// public name in Host: the localhost protection would refuse them.
		DisableLocalhostProtection: true,
	})
}

func resumeFiltre(svc, marque string) string {
	r := ""
	if svc != "" {
		r += " service=" + svc
	}
	if marque != "" {
		r += " marque=" + marque
	}
	return r
}

// journal1: every tool call goes to the log (without message content).
func journal1[In, Out any](nom string, resume func(In) string, f mcp.ToolHandlerFor[In, Out]) mcp.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		debut := time.Now()
		r, o, err := f(ctx, req, in)
		statut := "ok"
		if err != nil {
			statut = "erreur"
		}
		logf("mcp : %s%s → %s (%d ms)", nom, resume(in), statut, time.Since(debut).Milliseconds())
		return r, o, err
	}
}

// ---- The bridges' data, as kept ----

type convPont struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Preview  string   `json:"preview"`
	FromMe   bool     `json:"from_me"`
	Time     int64    `json:"time"`
	Unread   bool     `json:"unread"`
	Group    bool     `json:"group"`
	Archived bool     `json:"archived"`
	Members  []string `json:"members"`
	ReadOnly bool     `json:"read_only"`
	Large    bool     `json:"large"`
}

type msgPont struct {
	ID          string `json:"id"`
	Conv        string `json:"conv"`
	Text        string `json:"text"`
	Media       string `json:"media"`
	FromMe      bool   `json:"from_me"`
	Sender      string `json:"sender"`
	Time        int64  `json:"time"`
	Attachments []struct {
		Name string `json:"name"`
		Mime string `json:"mime"`
	} `json:"attachments"`
	Reactions []struct {
		Emoji  string `json:"emoji"`
		Sender string `json:"sender"`
		FromMe bool   `json:"from_me"`
	} `json:"reactions"`
}

func heure(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).Format(time.RFC3339)
}

func apercuMsg(m msgPont) string {
	if strings.TrimSpace(m.Text) != "" {
		return m.Text
	}
	if len(m.Attachments) > 0 {
		return "[pièce jointe : " + cmpOr(m.Attachments[0].Name, m.Attachments[0].Mime, "fichier") + "]"
	}
	if m.Media != "" {
		return "[pièce jointe : " + m.Media + "]"
	}
	return ""
}

func cmpOr(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

// svcDeId: the service and bridge id of a prefixed id.
func svcDeId(id string) (string, string) {
	for svc, p := range prefixeService {
		if p != "" && strings.HasPrefix(id, p) {
			return svc, strings.TrimPrefix(id, p)
		}
	}
	return "google", id
}

// convsGardees: the conversations of a service's kept lists
// (inbox, then archives, marked Archived).
func (c *Cache) convsGardees() []convPont {
	c.mu.Lock()
	listes := map[string]json.RawMessage{}
	for k, v := range c.listes {
		listes[k] = v
	}
	c.mu.Unlock()
	var r []convPont
	vus := map[string]bool{}
	for _, cle := range []string{"inbox", "archive"} {
		var ev struct {
			Items []convPont `json:"items"`
		}
		if json.Unmarshal(listes[cle], &ev) != nil {
			continue
		}
		for _, it := range ev.Items {
			if it.ID == "" || vus[it.ID] {
				continue
			}
			vus[it.ID] = true
			if cle == "archive" {
				it.Archived = true
			}
			r = append(r, it)
		}
	}
	return r
}

// listeFraiche: was the inbox received from the bridge less than `age` ago?
func (c *Cache) listeFraiche(age time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.listeMaj.IsZero() && time.Since(c.listeMaj) < age
}

// rafraichirListe: if the service is ready and its kept list is missing or
// older than a minute, asks the bridge again (10 s at most; otherwise the
// kept list is used as is).
func (m *ServiceMCP) rafraichirListe(ctx context.Context, p *Pont) {
	if !m.etatDe(p).pret || p.cache.listeFraiche(time.Minute) {
		return
	}
	_, _ = m.demanderPont(ctx, p, "conversations", "inbox", map[string]any{"cmd": "conversations", "count": 100, "auto": true}, 10*time.Second)
}

// rafraichirListes: rafraichirListe for several services, in parallel.
func (m *ServiceMCP) rafraichirListes(ctx context.Context, svcs []string) {
	var wg sync.WaitGroup
	for _, svc := range svcs {
		p := m.srv.ponts[svc]
		wg.Add(1)
		go func() { defer wg.Done(); m.rafraichirListe(ctx, p) }()
	}
	wg.Wait()
}

func (c *Cache) aDesListes() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.listes["inbox"]
	return ok
}

// dernierGarde: the last kept message of a conversation.
func (c *Cache) dernierGarde(conv string) (msgPont, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.convs[conv]
	if e == nil || len(e.items) == 0 {
		return msgPont{}, false
	}
	var m msgPont
	if json.Unmarshal(e.items[len(e.items)-1].brut, &m) != nil {
		return msgPont{}, false
	}
	return m, true
}

// copieGardee: the kept messages of a conversation (oldest to
// newest), whether there are more, and whether the copy is up to date.
func (c *Cache) copieGardee(conv string) (items []json.RawMessage, more, ajour, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.convs[conv]
	if e == nil {
		return nil, false, false, false
	}
	for _, m := range e.items {
		items = append(items, m.brut)
	}
	return items, e.more, e.session, true
}

func (c *Cache) nbCopies() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.convs)
}

// chercherGarde: the kept messages whose text contains q (already folded).
func (c *Cache) chercherGarde(q string) []msgPont {
	c.mu.Lock()
	defer c.mu.Unlock()
	var r []msgPont
	for conv, e := range c.convs {
		for _, x := range e.items {
			var m msgPont
			if json.Unmarshal(x.brut, &m) != nil || m.Text == "" || strings.HasPrefix(m.ID, "tmp_") {
				continue
			}
			if strings.Contains(plierTexte(m.Text), q) {
				if m.Conv == "" {
					m.Conv = conv
				}
				r = append(r, m)
			}
		}
	}
	return r
}

var plieur = strings.NewReplacer(
	"à", "a", "â", "a", "ä", "a", "á", "a", "ã", "a", "å", "a",
	"ç", "c", "é", "e", "è", "e", "ê", "e", "ë", "e",
	"í", "i", "ì", "i", "î", "i", "ï", "i", "ñ", "n",
	"ó", "o", "ò", "o", "ô", "o", "ö", "o", "õ", "o",
	"ú", "u", "ù", "u", "û", "u", "ü", "u", "ý", "y", "ÿ", "y",
	"œ", "oe", "æ", "ae", "’", "'",
)

func plierTexte(s string) string { return plieur.Replace(strings.ToLower(s)) }

// ---- MCP requests to the bridges ----

// attenteMCP: a bridge reply awaited by the MCP. Under srv.mu.
type attenteMCP struct {
	sorte, cle string
	ch         chan reponseMCP
	erreur     string // a bridge error seen while waiting (send)
}

type reponseMCP struct {
	ligne  []byte
	erreur string
}

func cleMessages(conv string, ancien bool) string {
	if ancien {
		return conv + "\x00ancien"
	}
	return conv
}

// livrerMCP: hands the line to the first waiter of this kind and key.
// Under srv.mu.
func (p *Pont) livrerMCP(sorte, cle string, ligne []byte) bool {
	for i, a := range p.mcpAttentes {
		if a.sorte == sorte && a.cle == cle {
			a.ch <- reponseMCP{ligne: append([]byte(nil), ligne...), erreur: a.erreur}
			p.mcpAttentes = append(p.mcpAttentes[:i:i], p.mcpAttentes[i+1:]...)
			return true
		}
	}
	return false
}

// erreurMCP: a bridge error for the first waiter of this kind.
// Under srv.mu.
func (p *Pont) erreurMCP(sorte, texte string) bool {
	for i, a := range p.mcpAttentes {
		if a.sorte == sorte {
			a.ch <- reponseMCP{erreur: texte}
			p.mcpAttentes = append(p.mcpAttentes[:i:i], p.mcpAttentes[i+1:]...)
			return true
		}
	}
	return false
}

func (p *Pont) attendMCP(sorte string) *attenteMCP {
	for _, a := range p.mcpAttentes {
		if a.sorte == sorte {
			return a
		}
	}
	return nil
}

// demanderPont sends a command to the bridge and waits for the reply that recu()
// hands it (kind, key).
func (m *ServiceMCP) demanderPont(ctx context.Context, p *Pont, sorte, cle string, cmd map[string]any, delai time.Duration) (reponseMCP, error) {
	a := &attenteMCP{sorte: sorte, cle: cle, ch: make(chan reponseMCP, 1)}
	srv := m.srv
	srv.mu.Lock()
	p.mcpAttentes = append(p.mcpAttentes, a)
	srv.mu.Unlock()
	defer func() {
		srv.mu.Lock()
		for i, x := range p.mcpAttentes {
			if x == a {
				p.mcpAttentes = append(p.mcpAttentes[:i:i], p.mcpAttentes[i+1:]...)
				break
			}
		}
		srv.mu.Unlock()
	}()
	b, _ := json.Marshal(cmd)
	if err := p.envoyer(b); err != nil {
		return reponseMCP{}, fmt.Errorf("%s : %v", p.svc, err)
	}
	select {
	case r := <-a.ch:
		return r, nil
	case <-ctx.Done():
		return reponseMCP{}, ctx.Err()
	case <-time.After(delai):
		srv.mu.Lock()
		e := a.erreur
		srv.mu.Unlock()
		if e != "" {
			return reponseMCP{}, fmt.Errorf("%s : %s", p.svc, e)
		}
		return reponseMCP{}, fmt.Errorf("%s : pas de réponse du service", p.svc)
	}
}

// ---- The tools ----

type etatPont struct {
	pret   bool
	etat   string
	compte string
}

func (m *ServiceMCP) etatDe(p *Pont) etatPont {
	m.srv.mu.Lock()
	st, ac, pret := p.dernier["state"], p.dernier["account"], p.pret
	m.srv.mu.Unlock()
	e := etatPont{pret: pret, etat: "inconnu"}
	var s struct {
		Ev struct {
			State string `json:"state"`
		} `json:"ev"`
	}
	if json.Unmarshal(st, &s) == nil && s.Ev.State != "" {
		e.etat = s.Ev.State
	}
	var a struct {
		Ev map[string]any `json:"ev"`
	}
	if json.Unmarshal(ac, &a) == nil {
		for _, k := range []string{"name", "email", "username", "number"} {
			if v, ok := a.Ev[k].(string); ok && v != "" {
				e.compte = v
				break
			}
		}
	}
	return e
}

func (m *ServiceMCP) services(filtre string) ([]string, error) {
	tous := m.srv.servicesTries()
	if filtre == "" {
		return tous, nil
	}
	filtre = strings.ToLower(strings.TrimSpace(filtre))
	for _, s := range tous {
		if s == filtre {
			return []string{s}, nil
		}
	}
	return nil, fmt.Errorf("service inconnu ou non offert : %q (offerts : %s)", filtre, strings.Join(tous, ", "))
}

// privees: the conversations of the Private List (mark `privees`, §5.5).
// The MCP never shows them: no listing, reading, search,
// count or sending; a private conversation is « inconnue » (unknown) there.
func (m *ServiceMCP) privees() map[string]bool {
	m.srv.mu.Lock()
	defer m.srv.mu.Unlock()
	r := make(map[string]bool, len(m.srv.marques.Privees))
	for _, id := range m.srv.marques.Privees {
		r[id] = true
	}
	return r
}

func (m *ServiceMCP) marquesDe() map[string][]string {
	m.srv.mu.Lock()
	defer m.srv.mu.Unlock()
	r := map[string][]string{}
	for nom, l := range map[string][]string{
		"head": m.srv.marques.Head, "favoris": m.srv.marques.Favoris,
		"epingles": m.srv.marques.Epingles, "archives": m.srv.marques.Archives,
	} {
		for _, id := range l {
			r[id] = append(r[id], nom)
		}
	}
	for _, l := range r {
		sort.Strings(l)
	}
	return r
}

// -- lister_conversations

type entreeLister struct {
	Service         string `json:"service,omitempty" jsonschema:"un seul service : google, messenger, instagram, threads, whatsapp, signal, x, telegram, bluesky, discord, reddit, tiktok, linkedin, slack, groupme, irc, matrix, mastodon, xmpp, zulip, snapchat ou imessage"`
	Marque          string `json:"marque,omitempty" jsonschema:"seulement les conversations de cette marque : head, favoris, epingles ou archives"`
	NonLusSeulement bool   `json:"non_lus_seulement,omitempty" jsonschema:"seulement les conversations non lues"`
	InclureArchives bool   `json:"inclure_archives,omitempty" jsonschema:"inclure les conversations archivées"`
	Limite          int    `json:"limite,omitempty" jsonschema:"nombre maximal de conversations (50 par défaut, 200 au plus)"`
}

type ConvMCP struct {
	ID             string   `json:"id" jsonschema:"id préfixé, pour lire_messages"`
	Service        string   `json:"service"`
	Nom            string   `json:"nom"`
	Groupe         bool     `json:"groupe,omitempty"`
	Membres        []string `json:"membres,omitempty"`
	DernierMessage string   `json:"dernier_message"`
	DernierDeMoi   bool     `json:"dernier_de_moi"`
	Heure          string   `json:"heure"`
	NonLu          bool     `json:"non_lu"`
	Marques        []string `json:"marques,omitempty"`
	Archivee       bool     `json:"archivee,omitempty"`
	LectureSeule   bool     `json:"lecture_seule,omitempty"`
	temps          int64
}

type ListeMCP struct {
	Conversations []ConvMCP `json:"conversations"`
	Total         int       `json:"total" jsonschema:"nombre de conversations qui répondent aux filtres, avant la limite"`
	NonLues       int       `json:"non_lues"`
	Remarques     []string  `json:"remarques,omitempty"`
}

var marquesConnues = map[string]bool{"head": true, "favoris": true, "epingles": true, "archives": true}

func (m *ServiceMCP) outilLister(ctx context.Context, _ *mcp.CallToolRequest, e entreeLister) (*mcp.CallToolResult, ListeMCP, error) {
	out := ListeMCP{Conversations: []ConvMCP{}}
	svcs, err := m.services(e.Service)
	if err != nil {
		return nil, out, err
	}
	marque := strings.ToLower(strings.TrimSpace(e.Marque))
	if marque == "épingles" || marque == "epinglees" || marque == "épinglées" {
		marque = "epingles"
	}
	if marque != "" && !marquesConnues[marque] {
		return nil, out, fmt.Errorf("marque inconnue : %q (head, favoris, epingles, archives)", e.Marque)
	}
	limite := e.Limite
	if limite <= 0 {
		limite = 50
	}
	limite = min(limite, 200)
	m.rafraichirListes(ctx, svcs)
	marques := m.marquesDe()
	privees := m.privees()
	var toutes []ConvMCP
	for _, svc := range svcs {
		p := m.srv.ponts[svc]
		if !p.cache.aDesListes() {
			out.Remarques = append(out.Remarques, svc+" : pas encore de liste ("+m.etatDe(p).etat+")")
			continue
		}
		for _, c := range p.cache.convsGardees() {
			id := prefixeService[svc] + c.ID
			if privees[id] {
				continue
			}
			mq := marques[id]
			x := ConvMCP{
				ID: id, Service: svc, Nom: c.Name, Groupe: c.Group, Membres: c.Members,
				DernierMessage: c.Preview, DernierDeMoi: c.FromMe, NonLu: c.Unread, temps: c.Time,
				Marques: mq, LectureSeule: c.ReadOnly,
				Archivee: c.Archived || contient(mq, "archives"),
			}
			if d, ok := p.cache.dernierGarde(c.ID); ok && d.Time > c.Time {
				x.DernierMessage, x.DernierDeMoi, x.temps = apercuMsg(d), d.FromMe, d.Time
				if !d.FromMe {
					x.NonLu = true
				}
			}
			x.Heure = heure(x.temps)
			switch {
			case marque == "archives":
				if !x.Archivee {
					continue
				}
			case marque != "":
				if !contient(mq, marque) {
					continue
				}
			case !e.InclureArchives && x.Archivee:
				continue
			}
			if e.NonLusSeulement && !x.NonLu {
				continue
			}
			toutes = append(toutes, x)
		}
	}
	sort.SliceStable(toutes, func(i, j int) bool { return toutes[i].temps > toutes[j].temps })
	out.Total = len(toutes)
	for _, x := range toutes {
		if x.NonLu {
			out.NonLues++
		}
	}
	if len(toutes) > limite {
		toutes = toutes[:limite]
	}
	out.Conversations = append(out.Conversations, toutes...)
	return nil, out, nil
}

func contient(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// -- lire_messages

type entreeLire struct {
	Conversation string `json:"conversation" jsonschema:"l'id de la conversation, tel que rendu par lister_conversations (ex. m:123)"`
	Nombre       int    `json:"nombre,omitempty" jsonschema:"nombre de messages (30 par défaut, 100 au plus)"`
	Avant        string `json:"avant,omitempty" jsonschema:"le curseur « suite » d'une réponse précédente, pour des messages plus anciens"`
}

type MsgMCP struct {
	ID            string   `json:"id"`
	De            string   `json:"de"`
	DeMoi         bool     `json:"de_moi"`
	Texte         string   `json:"texte"`
	Heure         string   `json:"heure"`
	PiecesJointes []string `json:"pieces_jointes,omitempty"`
	Reactions     []string `json:"reactions,omitempty"`
}

type MessagesMCP struct {
	Conversation string   `json:"conversation"`
	Service      string   `json:"service"`
	Nom          string   `json:"nom,omitempty"`
	Messages     []MsgMCP `json:"messages"`
	PlusAnciens  bool     `json:"plus_anciens" jsonschema:"il y a des messages plus anciens (voir suite)"`
	Suite        string   `json:"suite,omitempty" jsonschema:"à passer dans « avant » pour les messages plus anciens"`
	Source       string   `json:"source" jsonschema:"copie du serveur, ou service"`
	Remarque     string   `json:"remarque,omitempty"`
}

func versMsgMCP(brut json.RawMessage) (MsgMCP, int64, bool) {
	var m msgPont
	if json.Unmarshal(brut, &m) != nil || m.ID == "" {
		return MsgMCP{}, 0, false
	}
	x := MsgMCP{ID: m.ID, DeMoi: m.FromMe, Texte: m.Text, Heure: heure(m.Time), De: m.Sender}
	if m.FromMe {
		x.De = "moi"
	}
	for _, a := range m.Attachments {
		x.PiecesJointes = append(x.PiecesJointes, cmpOr(a.Name, a.Mime, "fichier"))
	}
	if len(m.Attachments) == 0 && m.Media != "" {
		x.PiecesJointes = append(x.PiecesJointes, m.Media)
	}
	for _, r := range m.Reactions {
		qui := r.Sender
		if r.FromMe || qui == "" {
			qui = "moi"
		}
		x.Reactions = append(x.Reactions, r.Emoji+" "+qui)
	}
	return x, m.Time, true
}

func (m *ServiceMCP) nomConv(p *Pont, brut string) string {
	for _, c := range p.cache.convsGardees() {
		if c.ID == brut {
			return c.Name
		}
	}
	return ""
}

func (m *ServiceMCP) outilLire(ctx context.Context, _ *mcp.CallToolRequest, e entreeLire) (*mcp.CallToolResult, MessagesMCP, error) {
	out := MessagesMCP{Conversation: e.Conversation, Messages: []MsgMCP{}}
	id := strings.TrimSpace(e.Conversation)
	if id == "" {
		return nil, out, errors.New("conversation : id manquant")
	}
	svc, brut := svcDeId(id)
	p := m.srv.ponts[svc]
	if p == nil {
		return nil, out, fmt.Errorf("service non offert par ce serveur : %s", svc)
	}
	if m.privees()[prefixeService[svc]+brut] {
		return nil, out, errors.New("conversation inconnue")
	}
	if !p.cache.aDesListes() {
		m.rafraichirListe(ctx, p)
	}
	out.Service, out.Nom = svc, m.nomConv(p, brut)
	nombre := e.Nombre
	if nombre <= 0 {
		nombre = 30
	}
	nombre = min(nombre, 100)
	pret := m.etatDe(p).pret

	var items []json.RawMessage
	var more bool
	if e.Avant == "" {
		copie, cMore, ajour, ok := p.cache.copieGardee(brut)
		switch {
		case ok && ajour && (len(copie) >= nombre || !cMore):
			items, more, out.Source = copie, cMore, "copie du serveur"
		case pret:
			r, err := m.demanderPont(ctx, p, "messages", cleMessages(brut, false),
				map[string]any{"cmd": "messages", "conv": brut, "count": nombre, "auto": true}, mcpDelaiPont)
			if err == nil && r.erreur != "" {
				err = fmt.Errorf("%s : %s", svc, r.erreur)
			}
			if err != nil {
				if !ok {
					return nil, out, err
				}
				items, more, out.Source = copie, cMore, "copie du serveur"
				out.Remarque = "le service n'a pas répondu : copie gardée par le serveur, peut-être incomplète"
				break
			}
			items, more = lirePage(r.ligne)
			out.Source = "service"
		case ok:
			items, more, out.Source = copie, cMore, "copie du serveur"
			out.Remarque = svc + " n'est pas prêt : copie gardée par le serveur, peut-être pas à jour"
		default:
			return nil, out, fmt.Errorf("%s n'est pas prêt (%s) et le serveur n'a pas de copie de cette conversation", svc, m.etatDe(p).etat)
		}
	} else {
		avantID, t, _ := strings.Cut(e.Avant, "|")
		avantT, _ := strconv.ParseInt(t, 10, 64)
		if avantID == "" {
			return nil, out, errors.New("avant : curseur illisible (utilisez « suite »)")
		}
		if !pret {
			return nil, out, fmt.Errorf("%s n'est pas prêt (%s) : impossible de remonter plus loin", svc, m.etatDe(p).etat)
		}
		r, err := m.demanderPont(ctx, p, "messages", cleMessages(brut, true),
			map[string]any{"cmd": "messages", "conv": brut, "count": nombre, "before": avantID, "before_time": avantT, "auto": true}, mcpDelaiPont)
		if err == nil && r.erreur != "" {
			err = fmt.Errorf("%s : %s", svc, r.erreur)
		}
		if err != nil {
			return nil, out, err
		}
		items, more = lirePage(r.ligne)
		out.Source = "service"
	}
	if len(items) > nombre {
		items, more = items[len(items)-nombre:], true
	}
	var premierT int64
	for _, b := range items {
		if x, t, ok := versMsgMCP(b); ok {
			if len(out.Messages) == 0 {
				premierT = t
			}
			out.Messages = append(out.Messages, x)
		}
	}
	if more && len(out.Messages) > 0 {
		out.PlusAnciens = true
		out.Suite = out.Messages[0].ID + "|" + strconv.FormatInt(premierT, 10)
	}
	return nil, out, nil
}

func lirePage(ligne []byte) ([]json.RawMessage, bool) {
	var ev struct {
		Items []json.RawMessage `json:"items"`
		More  bool              `json:"more"`
	}
	_ = json.Unmarshal(ligne, &ev)
	var l []json.RawMessage
	type paire struct {
		b json.RawMessage
		t int64
	}
	var ps []paire
	for _, b := range ev.Items {
		var t teteMsg
		_ = json.Unmarshal(b, &t)
		ps = append(ps, paire{b, t.Time})
	}
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].t < ps[j].t })
	for _, p := range ps {
		l = append(l, p.b)
	}
	return l, ev.More
}

// -- chercher_messages

type entreeChercher struct {
	Texte   string `json:"texte" jsonschema:"le texte à chercher (2 caractères au moins)"`
	Service string `json:"service,omitempty" jsonschema:"un seul service : google, messenger, instagram, threads, whatsapp, signal, x, telegram, bluesky, discord, reddit, tiktok, linkedin, slack, groupme, irc, matrix, mastodon, xmpp, zulip, snapchat ou imessage"`
	Limite  int    `json:"limite,omitempty" jsonschema:"nombre maximal de résultats (30 par défaut, 100 au plus)"`
}

type TrouveMCP struct {
	Conversation    string `json:"conversation"`
	Service         string `json:"service"`
	NomConversation string `json:"nom_conversation,omitempty"`
	ID              string `json:"id"`
	De              string `json:"de"`
	DeMoi           bool   `json:"de_moi"`
	Texte           string `json:"texte"`
	Heure           string `json:"heure"`
	temps           int64
}

type RechercheMCP struct {
	Resultats []TrouveMCP `json:"resultats"`
	Remarques []string    `json:"remarques,omitempty"`
}

func (m *ServiceMCP) outilChercher(ctx context.Context, _ *mcp.CallToolRequest, e entreeChercher) (*mcp.CallToolResult, RechercheMCP, error) {
	out := RechercheMCP{Resultats: []TrouveMCP{}}
	texte := strings.TrimSpace(e.Texte)
	if utf8.RuneCountInString(texte) < 2 {
		return nil, out, errors.New("texte : 2 caractères au moins")
	}
	svcs, err := m.services(e.Service)
	if err != nil {
		return nil, out, err
	}
	limite := e.Limite
	if limite <= 0 {
		limite = 30
	}
	limite = min(limite, 100)
	q := plierTexte(texte)
	m.rafraichirListes(ctx, svcs)

	var mu sync.Mutex
	vus := map[string]bool{}
	privees := m.privees()
	ajouter := func(svc string, noms map[string]string, l []msgPont) {
		mu.Lock()
		defer mu.Unlock()
		for _, x := range l {
			cle := svc + "\x00" + x.Conv + "\x00" + x.ID
			if vus[cle] || x.Conv == "" || privees[prefixeService[svc]+x.Conv] {
				continue
			}
			vus[cle] = true
			de := x.Sender
			if x.FromMe {
				de = "moi"
			}
			out.Resultats = append(out.Resultats, TrouveMCP{
				Conversation: prefixeService[svc] + x.Conv, Service: svc, NomConversation: noms[x.Conv],
				ID: x.ID, De: de, DeMoi: x.FromMe, Texte: x.Text, Heure: heure(x.Time), temps: x.Time,
			})
		}
	}
	var wg sync.WaitGroup
	for _, svc := range svcs {
		p := m.srv.ponts[svc]
		noms := map[string]string{}
		for _, c := range p.cache.convsGardees() {
			noms[c.ID] = c.Name
		}
		ajouter(svc, noms, p.cache.chercherGarde(q))
		// Google: its bridge has no search; the others search their database.
		if svc == "google" || !m.etatDe(p).pret {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := m.demanderPont(ctx, p, "search", texte,
				map[string]any{"cmd": "search_messages", "text": texte, "limit": limite}, mcpDelaiRecherche)
			if err != nil || r.erreur != "" {
				mu.Lock()
				out.Remarques = append(out.Remarques, svc+" : recherche du service sans réponse ; seulement la copie du serveur")
				mu.Unlock()
				return
			}
			var ev struct {
				Items []msgPont `json:"items"`
			}
			_ = json.Unmarshal(r.ligne, &ev)
			ajouter(svc, noms, ev.Items)
		}()
	}
	wg.Wait()
	sort.SliceStable(out.Resultats, func(i, j int) bool { return out.Resultats[i].temps > out.Resultats[j].temps })
	if len(out.Resultats) > limite {
		out.Resultats = out.Resultats[:limite]
	}
	return nil, out, nil
}

// -- etat_services

type EtatServiceMCP struct {
	Service       string `json:"service"`
	Etat          string `json:"etat" jsonschema:"ready (prêt), connecting, reconnecting, pairing, unpaired (non associé), permission (iMessage : accès macOS à accorder)…"`
	Pret          bool   `json:"pret"`
	Compte        string `json:"compte,omitempty"`
	Conversations int    `json:"conversations"`
	NonLues       int    `json:"non_lues"`
	EnCopie       int    `json:"conversations_en_copie" jsonschema:"conversations dont le serveur garde les derniers messages"`
}

type EtatsMCP struct {
	Services     []EtatServiceMCP `json:"services"`
	NonOfferts   []string         `json:"non_offerts,omitempty"`
	EnvoiPermis  bool             `json:"envoi_permis"`
	HeureServeur string           `json:"heure_serveur"`
}

func (m *ServiceMCP) outilEtat(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, EtatsMCP, error) {
	out := EtatsMCP{Services: []EtatServiceMCP{}, HeureServeur: time.Now().Format(time.RFC3339)}
	m.mu.Lock()
	out.EnvoiPermis = m.cfg.Envoi
	m.mu.Unlock()
	m.rafraichirListes(ctx, m.srv.servicesTries())
	marques := m.marquesDe()
	privees := m.privees()
	for _, svc := range ordreServices {
		p := m.srv.ponts[svc]
		if p == nil {
			out.NonOfferts = append(out.NonOfferts, svc)
			continue
		}
		e := m.etatDe(p)
		x := EtatServiceMCP{Service: svc, Etat: e.etat, Pret: e.pret, Compte: e.compte, EnCopie: p.cache.nbCopies()}
		for _, c := range p.cache.convsGardees() {
			if c.Archived || contient(marques[prefixeService[svc]+c.ID], "archives") || privees[prefixeService[svc]+c.ID] {
				continue
			}
			x.Conversations++
			if c.Unread {
				x.NonLues++
			}
		}
		out.Services = append(out.Services, x)
	}
	return nil, out, nil
}

// -- envoyer_message

// servicesSansEnvoiMCP: never through envoyer_message. Snapchat
// (experimental): its bridge refuses any `send` marked auto, and Snap bans
// automation (pont-snapchat/INTEGRATION.md §2).
var servicesSansEnvoiMCP = map[string]bool{"snapchat": true}

type entreeEnvoyer struct {
	Conversation string `json:"conversation" jsonschema:"l'id de la conversation, tel que rendu par lister_conversations"`
	Texte        string `json:"texte" jsonschema:"le texte exact approuvé par l'utilisateur (4000 caractères au plus)"`
}

type EnvoiMCP struct {
	Envoye       bool   `json:"envoye"`
	Conversation string `json:"conversation"`
	Nom          string `json:"nom,omitempty"`
	Heure        string `json:"heure"`
}

func (m *ServiceMCP) outilEnvoyer(ctx context.Context, _ *mcp.CallToolRequest, e entreeEnvoyer) (*mcp.CallToolResult, EnvoiMCP, error) {
	out := EnvoiMCP{Conversation: e.Conversation}
	m.mu.Lock()
	permis := m.cfg.Envoi
	m.mu.Unlock()
	if !permis {
		return nil, out, errors.New("l'envoi de messages n'est pas permis (Réglages > Serveur Jasette > Permettre à Claude d'envoyer des messages)")
	}
	texte := strings.TrimSpace(e.Texte)
	if texte == "" {
		return nil, out, errors.New("texte vide")
	}
	if utf8.RuneCountInString(texte) > mcpTexteMax {
		return nil, out, fmt.Errorf("texte trop long (%d caractères au plus)", mcpTexteMax)
	}
	svc, brut := svcDeId(strings.TrimSpace(e.Conversation))
	if svc == "claude" {
		return nil, out, errors.New("pour écrire à l'utilisateur dans sa conversation Claude, utilisez ecrire_dans_jasette")
	}
	if servicesSansEnvoiMCP[svc] {
		return nil, out, fmt.Errorf("%s : l'envoi par Claude n'est pas offert (service expérimental, le pont refuse les envois automatiques)", svc)
	}
	p := m.srv.ponts[svc]
	if p == nil {
		return nil, out, fmt.Errorf("service non offert par ce serveur : %s", svc)
	}
	m.rafraichirListe(ctx, p)
	var conv *convPont
	for _, c := range p.cache.convsGardees() {
		if c.ID == brut && !m.privees()[prefixeService[svc]+brut] {
			conv = &c
			break
		}
	}
	if conv == nil {
		return nil, out, errors.New("conversation inconnue : seulement une conversation existante (lister_conversations)")
	}
	if conv.ReadOnly {
		return nil, out, errors.New("conversation en lecture seule")
	}
	if !m.etatDe(p).pret {
		return nil, out, fmt.Errorf("%s n'est pas prêt", svc)
	}
	if !m.envoisMin.permis("envoi") || !m.envoisHeur.permis("envoi") {
		return nil, out, errors.New("trop d'envois : 5 par minute et 30 par heure au plus")
	}
	tmp := "mcp_" + hex.EncodeToString([]byte(aleatoireBrut(8)))
	r, err := m.demanderPont(ctx, p, "sent", tmp,
		map[string]any{"cmd": "send", "conv": brut, "text": texte, "tmp_id": tmp, "auto": true}, mcpDelaiEnvoi)
	if err != nil {
		return nil, out, err
	}
	var ev struct {
		OK bool `json:"ok"`
	}
	_ = json.Unmarshal(r.ligne, &ev)
	if !ev.OK {
		if r.erreur != "" {
			return nil, out, fmt.Errorf("le service a refusé l'envoi : %s", r.erreur)
		}
		return nil, out, errors.New("le service a refusé l'envoi")
	}
	out.Envoye, out.Nom, out.Heure = true, conv.Name, time.Now().Format(time.RFC3339)
	return nil, out, nil
}

// ---- The clients' `mcp` frame (PROTOCOLE.md, §9.3) ----

// Only names from initialized sessions of the current token. A client may
// have more than one session, and short-lived clients disconnect after sending.
func (m *ServiceMCP) assistants() []string {
	m.mu.Lock()
	s := m.sessions
	m.mu.Unlock()
	noms := []string{}
	if s == nil {
		return noms
	}
	privees := m.privees()
	vus := map[string]bool{}
	for session := range s.Sessions() {
		client := nomClientMCP(session)
		if client == "" {
			continue
		}
		id, nom := idClaude(client)
		if !vus[id] && !privees[prefixeService["claude"]+id] {
			noms = append(noms, strings.Join(strings.Fields(nom), " "))
			vus[id] = true
		}
	}
	sort.Strings(noms)
	return noms
}

func (c *Client) trameMCP(id int64, action string, envoi *bool) {
	m := c.srv.mcp
	if action == "assistants" {
		c.envoyerA(map[string]any{"mcp": map[string]any{"id": id, "assistants": m.assistants()}})
		return
	}
	r := map[string]any{}
	cfg, err := actionMCP(action, envoi)
	if err == nil {
		m.appliquer(cfg)
		if action != "etat" {
			logf("mcp : « %s » demandé par l'appareil %q", action, c.nom)
		}
	}
	for k, v := range m.etat() {
		r[k] = v
	}
	if err != nil {
		r["erreur"] = err.Error()
	}
	r["id"] = id
	c.envoyerA(map[string]any{"mcp": r})
}

// ---- ecrire_dans_jasette: Claude writes to the user (claude.go) ----

type entreeEcrire struct {
	SourceIA string `json:"source_ia,omitempty" jsonschema:"Source du message si connue (chatgpt, claude, grok ou gemini). Ne change pas le destinataire."`
	Texte    string `json:"texte" jsonschema:"le message pour l'utilisateur (8000 caractères au plus)"`
}

type EcritMCP struct {
	Ecrit        bool   `json:"ecrit"`
	Conversation string `json:"conversation"`
	Nom          string `json:"nom"`
	Heure        string `json:"heure,omitempty"`
	// The user's replies since this client's previous message, oldest first.
	Reponses []reponseClaude `json:"reponses_depuis_votre_dernier_message"`
}

func nomClientMCP(session *mcp.ServerSession) string {
	if session != nil {
		if ip := session.InitializeParams(); ip != nil && ip.ClientInfo != nil {
			if titre := strings.TrimSpace(ip.ClientInfo.Title); titre != "" {
				return titre
			}
			return strings.TrimSpace(ip.ClientInfo.Name)
		}
	}
	return ""
}

// The title identifies the thread. The MCP implementation's name or
// explicit attribution identifies its provider, never its destination.
func sourceIA(declaree, client, titre string) string {
	for _, valeur := range []string{declaree, client, titre} {
		id, _ := idClaude(valeur)
		switch id {
		case "claude", "chatgpt", "grok", "gemini":
			return id
		}
	}
	return ""
}

func (m *ServiceMCP) outilEcrire(ctx context.Context, req *mcp.CallToolRequest, e entreeEcrire) (*mcp.CallToolResult, EcritMCP, error) {
	client, titre := "", ""
	if req != nil && req.Session != nil {
		titre = nomClientMCP(req.Session)
		if ip := req.Session.InitializeParams(); ip != nil && ip.ClientInfo != nil {
			client = ip.ClientInfo.Name
		}
	}
	id, nom := idClaude(titre)
	source := sourceIA(e.SourceIA, client, titre)
	out := EcritMCP{Conversation: prefixeService["claude"] + id, Nom: nom}
	texte := strings.TrimSpace(e.Texte)
	if texte == "" {
		return nil, out, errors.New("texte vide")
	}
	if utf8.RuneCountInString(texte) > claudeTexteMax {
		return nil, out, fmt.Errorf("texte trop long (%d caractères au plus)", claudeTexteMax)
	}
	p := m.srv.ponts["claude"]
	if p == nil {
		return nil, out, errors.New("ce serveur Jasette n'offre pas la conversation Claude (--services)")
	}
	if !m.envoisMin.permis("ecrire") || !m.envoisHeur.permis("ecrire") {
		return nil, out, errors.New("trop de messages : 5 par minute et 30 par heure au plus")
	}
	tmp := "mcp_" + hex.EncodeToString([]byte(aleatoireBrut(8)))
	r, err := m.demanderPont(ctx, p, "sent", tmp, map[string]any{"cmd": "deposer", "conv": id, "nom": nom, "source_ia": source, "text": texte, "tmp_id": tmp}, 10*time.Second)
	if err != nil {
		return nil, out, fmt.Errorf("conversation Claude indisponible : %v", err)
	}
	var ev struct {
		OK       bool            `json:"ok"`
		Reponses []reponseClaude `json:"reponses"`
	}
	_ = json.Unmarshal(r.ligne, &ev)
	if !ev.OK {
		return nil, out, errors.New("conversation Claude : message refusé")
	}
	out.Ecrit, out.Heure, out.Reponses = true, time.Now().Format(time.RFC3339), ev.Reponses
	if out.Reponses == nil {
		out.Reponses = []reponseClaude{}
	}
	return nil, out, nil
}
