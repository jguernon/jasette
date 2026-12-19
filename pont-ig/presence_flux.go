package main

// Meta's presence stream (« Actif maintenant », « Actif il y a 12 min »),
// shared by Messenger and Instagram. This file is copied verbatim into
// pont-meta and pont-ig: change it everywhere at once.
//
// It's the path the facebook.com and instagram.com sites use today
// (PresenceUnifiedClient modules, observed in November 2026):
// a "PresenceUnifiedJSON" stream on the gateway's DGW "streamcontroller"
// socket (wss://gateway.facebook.com or gateway.instagram.com), next to the
// main socket that messagix or instameow already open.
//
//   - Opening the stream: {"x-dgw-app-XRSS-method":"PresenceUnifiedJSON",…},
//     then a data frame (Thrift RequestStreamBody):
//     {"appFamily":1|3,"pollingMode":1,"appId":"…","publishEncoding":2}.
//     The site adds "presenceReportingRequest" to announce its own
//     availability; the bridge doesn't: it listens without appearing active.
//   - The server then publishes (StreamResponse > ResponseData):
//     {"publishType":1 (full state) | 2 (changes),
//     "presenceUpdates":[{"userId":"<messaging id>","presenceStatus":2|0|null,
//     "lastActiveTimeSeconds":<s>|null}]}. userId "0": ignore.
//   - For people outside its friends list, the site requests their
//     presence through an amendment {"payload":{"additionalContacts":
//     {"additionalContacts":["<id>",…]}}}, repeated every 2.5 minutes.
//     The bridge does the same for its recent one-to-one conversations.
//
// Caution: only one connection at a time; after a drop, retry with a
// doubling wait (5 s, 10 s… 5 min); after five failures in a row
// (stream refused, never started, or closed in under a minute), pause for
// 30 minutes. Session refused (401): the stream stops until the bridge's next
// connection. Nothing runs if the setting is off.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"go.mau.fi/mautrix-meta/pkg/instameow/thrift"
	"go.mau.fi/mautrix-meta/pkg/instameow/thrift/requeststream"
	"go.mau.fi/mautrix-meta/pkg/messagix/dgw"
)

const (
	fluxRafraichir = 150 * time.Second // the site re-requests its contacts every 2.5 min
	fluxDemarrage  = 30 * time.Second  // time allowed for the server to start the stream
	fluxStable     = time.Minute       // below this, a drop counts as a failure
	fluxEchecsMax  = 5
	fluxPause      = 30 * time.Minute
	fluxAttenteMax = 5 * time.Minute
	fluxPasPret    = 30 * time.Second // the bridge is not connected yet
	fluxContacts   = 100              // at most this many ids per amendment
)

// One presenceUpdates entry.
type majPresence struct {
	ID       int64
	Actif    bool
	Derniere int64 // ms; 0 = unknown
}

// idSouple: an id given as text or as a number.
type idSouple string

func (i *idSouple) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, []byte("null")) {
		*i = ""
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*i = idSouple(s)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	*i = idSouple(n.String())
	return nil
}

// parsePresence reads a stream publication. complet: full state (publishType 1).
func parsePresence(b []byte) (maj []majPresence, complet bool, err error) {
	var pub struct {
		PublishType     int `json:"publishType"`
		PresenceUpdates []struct {
			UserID                idSouple     `json:"userId"`
			PresenceStatus        *int         `json:"presenceStatus"`
			LastActiveTimeSeconds *json.Number `json:"lastActiveTimeSeconds"`
		} `json:"presenceUpdates"`
	}
	if err = json.Unmarshal(b, &pub); err != nil {
		return nil, false, err
	}
	for _, u := range pub.PresenceUpdates {
		id, e := strconv.ParseInt(string(u.UserID), 10, 64)
		if e != nil || id <= 0 {
			continue
		}
		m := majPresence{ID: id, Actif: u.PresenceStatus != nil && *u.PresenceStatus == 2}
		if u.LastActiveTimeSeconds != nil {
			if f, e := u.LastActiveTimeSeconds.Float64(); e == nil && f > 0 {
				m.Derniere = int64(f * 1000)
			}
		}
		maj = append(maj, m)
	}
	return maj, pub.PublishType == 1, nil
}

// The stream's opening parameters, and the body of the first frame.
func fluxOuverture(referer string, appFamily int, appID string) (params, corps []byte) {
	params, _ = json.Marshal(map[string]string{
		"x-dgw-app-XRSS-method":       "PresenceUnifiedJSON",
		"x-dgw-app-xrs-body":          "true",
		"x-dgw-app-XRS-Accept-Ack":    "RSAck",
		"x-dgw-app-XRSS-http_referer": referer,
	})
	corps, _ = json.Marshal(map[string]any{
		"appFamily": appFamily, "pollingMode": 1, "appId": appID, "publishEncoding": 2,
	})
	return params, corps
}

// The amendment that requests these people's presence.
func fluxAmendement(ids []int64) []byte {
	l := make([]string, 0, len(ids))
	for _, id := range ids {
		l = append(l, strconv.FormatInt(id, 10))
	}
	b, _ := json.Marshal(map[string]any{"payload": map[string]any{
		"additionalContacts": map[string]any{"additionalContacts": l},
	}})
	return b
}

// fluxConfig: what's needed to open the socket, taken from the connected client's state.
type fluxConfig struct {
	WSURL, Origin, Referer string
	AppID, UserID          string
	DeviceID               string
	Facebook               bool // authentication "1:0" (Facebook) or "6:0" (Instagram)
	AppFamily              int  // 1 Facebook, 3 Instagram
	Cookies                func() string
	Dial                   websocket.DialOptions
}

type fluxPresence struct {
	nom string // "Messenger", "Instagram"
	// config: nil, nil while the bridge isn't ready.
	config func() (*fluxConfig, error)
	// contacts: the people in recent one-to-one conversations.
	contacts func() []int64
	// recu: applies a publication; returns how many ids have a conversation.
	recu func(maj []majPresence, complet bool) int

	mu      sync.Mutex
	annule  context.CancelFunc
	tourne  bool
	premier bool // first presence already logged

	// Counters for the log (at most one line per hour).
	nPub, nIDs, nRattaches atomic.Int64
	depuis                 time.Time
}

// demarrer starts the stream if it isn't already running.
func (f *fluxPresence) demarrer(parent context.Context) {
	if f == nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tourne {
		return
	}
	ctx, annule := context.WithCancel(parent)
	f.annule, f.tourne = annule, true
	if f.depuis.IsZero() {
		f.depuis = time.Now()
	}
	go func() {
		f.boucle(ctx)
		// Stopped on its own (session refused): a later demarrer restarts it.
		f.mu.Lock()
		if ctx.Err() == nil {
			f.annule, f.tourne = nil, false
		}
		f.mu.Unlock()
		annule()
	}()
}

// arreter closes the stream (setting off, bridge disconnected).
func (f *fluxPresence) arreter() {
	if f == nil {
		return
	}
	f.mu.Lock()
	annule := f.annule
	f.annule, f.tourne = nil, false
	f.mu.Unlock()
	if annule != nil {
		annule()
	}
}

func attendre(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

func (f *fluxPresence) boucle(ctx context.Context) {
	echecs := 0
	annonce := false
	for ctx.Err() == nil {
		cfg, err := f.config()
		if err != nil {
			log.Warn().Err(err).Msgf("présence %s : configuration du flux", f.nom)
		}
		if cfg == nil {
			if !attendre(ctx, fluxPasPret) {
				return
			}
			continue
		}
		if !annonce {
			annonce = true
			log.Info().Str("voie", "PresenceUnifiedJSON").Str("socket", cfg.WSURL).Msgf("présence %s : ouverture du flux", f.nom)
		}
		debut := time.Now()
		demarre, err := f.session(ctx, cfg)
		if ctx.Err() != nil {
			return
		}
		if dgw.IsUnauthorized(err) {
			log.Warn().Err(err).Msgf("présence %s : session refusée, flux arrêté jusqu'à la prochaine connexion", f.nom)
			return
		}
		if demarre && time.Since(debut) >= fluxStable {
			echecs = 0
		} else {
			echecs++
		}
		attente := min(5*time.Second<<echecs, fluxAttenteMax)
		if echecs >= fluxEchecsMax {
			log.Warn().Err(err).Msgf("présence %s indisponible : nouvel essai dans 30 min", f.nom)
			attente, echecs = fluxPause, 0
		} else {
			log.Info().Err(err).Int("échecs", echecs).Bool("avait_démarré", demarre).Dur("attente", attente).Msgf("présence %s : flux coupé", f.nom)
		}
		if !attendre(ctx, attente) {
			return
		}
	}
}

// session: one socket connection; returns whether the stream started.
func (f *fluxPresence) session(ctx context.Context, cfg *fluxConfig) (bool, error) {
	sctx, fin := context.WithCancel(ctx)
	defer fin()
	var demarre atomic.Bool
	demarreCh := make(chan struct{})
	var once sync.Once
	params, corps := fluxOuverture(cfg.Referer, cfg.AppFamily, cfg.AppID)

	onConnect := func(cctx context.Context, sock *dgw.Socket, fatal func(error)) error {
		stream, err := sock.EstablishStream(cctx, dgw.StreamInit{
			Parameters: params,
			LogName:    "presence",
			FrameHandler: func(_ context.Context, b []byte) error {
				f.trame(b, fatal, func() {
					demarre.Store(true)
					once.Do(func() { close(demarreCh) })
				})
				return nil
			},
			OnClose: func(dgw.EndOfDataReason) { fatal(errors.New("flux de présence fermé par le serveur")) },
		})
		if err != nil {
			return err
		}
		init, err := thrift.Marshal(&requeststream.Payload{RequestBody: &requeststream.RequestStreamBody{Body: corps}})
		if err != nil {
			return err
		}
		if err := stream.SendData(cctx, init); err != nil {
			return fmt.Errorf("demande de présence : %w", err)
		}
		go f.amendements(sctx, stream, demarreCh, fatal)
		return nil
	}
	sock := dgw.NewSocket(dgw.SocketOptions{
		GetCookies:     cfg.Cookies,
		OnConnect:      onConnect,
		Origin:         cfg.Origin,
		WSURL:          cfg.WSURL,
		DialOpts:       cfg.Dial,
		Log:            log.With().Str("socket", "présence").Logger(),
		Facebook:       cfg.Facebook,
		AppStreamGroup: "group1",
		AppID:          cfg.AppID,
		UserID:         cfg.UserID,
		DeviceID:       cfg.DeviceID,
	})
	err := sock.Connect(sctx)
	return demarre.Load(), err
}

// amendements: at startup, then every 2.5 min, the wanted contacts.
func (f *fluxPresence) amendements(ctx context.Context, stream *dgw.PersistentStream, demarre <-chan struct{}, fatal func(error)) {
	select {
	case <-ctx.Done():
		return
	case <-demarre:
	case <-time.After(fluxDemarrage):
		fatal(errors.New("le serveur n'a pas démarré le flux de présence"))
		return
	}
	var n int64
	for {
		ids := f.contacts()
		if len(ids) > fluxContacts {
			ids = ids[:fluxContacts]
		}
		if len(ids) > 0 {
			n++
			id := n
			b, err := thrift.Marshal(&requeststream.Payload{Amend: &requeststream.AmendStream{AmendmentID: &id, Amendment: fluxAmendement(ids)}})
			if err == nil {
				actx, annule := context.WithTimeout(ctx, 15*time.Second)
				err = stream.SendData(actx, b)
				annule()
			}
			if err != nil && ctx.Err() == nil {
				log.Debug().Err(err).Msgf("présence %s : demande des contacts", f.nom)
			} else if n == 1 {
				log.Info().Int("contacts", len(ids)).Msgf("présence %s : contacts demandés", f.nom)
			}
		}
		if !attendre(ctx, fluxRafraichir) {
			return
		}
	}
}

// trame: one server frame on the stream.
func (f *fluxPresence) trame(b []byte, fatal func(error), demarre func()) {
	var p requeststream.Payload
	if err := thrift.Unmarshal(b, &p); err != nil {
		log.Debug().Err(err).Msgf("présence %s : trame illisible", f.nom)
		return
	}
	if p.Response == nil {
		return
	}
	for _, d := range p.Response.Delta {
		switch {
		case d.FlowStatus != nil:
			if *d.FlowStatus == requeststream.FlowStatus_Started {
				log.Debug().Msgf("présence %s : flux démarré", f.nom)
				demarre()
			}
		case d.Termination != nil:
			t := d.Termination
			log.Warn().Str("raison", t.GetReason().String()).Str("message", t.GetMessage()).Msgf("présence %s : le serveur termine le flux", f.nom)
			fatal(fmt.Errorf("flux de présence terminé : %s", t.GetReason()))
		case d.Data != nil:
			f.publication(d.Data.Bytes)
		}
	}
}

func (f *fluxPresence) publication(b []byte) {
	maj, complet, err := parsePresence(b)
	if err != nil {
		log.Debug().Err(err).Int("octets", len(b)).Msgf("présence %s : publication illisible", f.nom)
		return
	}
	rattaches := f.recu(maj, complet)
	f.nPub.Add(1)
	f.nIDs.Add(int64(len(maj)))
	f.nRattaches.Add(int64(rattaches))
	f.mu.Lock()
	premier := !f.premier && len(maj) > 0
	if premier {
		f.premier = true
	}
	if f.depuis.IsZero() {
		f.depuis = time.Now()
	}
	bilan := time.Since(f.depuis) >= time.Hour
	if bilan {
		f.depuis = time.Now()
	}
	f.mu.Unlock()
	if premier {
		log.Info().Int("personnes", len(maj)).Int("rattachées", rattaches).Bool("complet", complet).Msgf("présence %s reçue (première fois)", f.nom)
	}
	if bilan {
		log.Info().Int64("publications", f.nPub.Swap(0)).Int64("personnes", f.nIDs.Swap(0)).Int64("rattachées", f.nRattaches.Swap(0)).Msgf("présence %s : bilan de l'heure", f.nom)
	}
}
