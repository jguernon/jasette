package main

// End-to-end encryption: mautrix's OlmMachine (pure Go with the « goolm »
// build tag), its crypto store and the Matrix state store in one SQLite
// database (modernc.org/sqlite, pure Go). This is a small version of
// mautrix's cryptohelper, written here so the bridge does not pull
// go-sqlite3 (cgo) through cryptohelper's imports, and so members of rooms
// loaded lazily are fetched before a group session is shared.
//
// The recovery key (« cle_recuperation »): checked against the account's
// secret storage (SSSS); then the cross-signing keys are fetched to sign
// this device (it becomes « verified » for the other devices), and the
// server-side key backup is restored (old messages become readable).

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
	"go.mau.fi/util/dbutil"
	_ "modernc.org/sqlite"

	"maunium.net/go/mautrix"
	"maunium.net/go/mautrix/crypto"
	"maunium.net/go/mautrix/crypto/backup"
	"maunium.net/go/mautrix/crypto/ssss"
	"maunium.net/go/mautrix/event"
	"maunium.net/go/mautrix/id"
	"maunium.net/go/mautrix/sqlstatestore"
)

type chiffreur struct {
	cli    *mautrix.Client
	mach   *crypto.OlmMachine
	db     *dbutil.Database
	syncer *mautrix.DefaultSyncer
	p      *Pont

	mu      sync.Mutex
	membres map[id.RoomID]bool // full member list fetched (lazy loading)
}

var _ mautrix.CryptoHelper = (*chiffreur)(nil)

// ouvrirChiffreur: opens (or creates) the crypto database and the Olm
// account, makes sure the device keys are on the server, and hooks the
// machine into the syncer.
func ouvrirChiffreur(ctx context.Context, cli *mautrix.Client, sf *sessionFile, syncer *mautrix.DefaultSyncer, p *Pont) (*chiffreur, error) {
	cle, err := base64.StdEncoding.DecodeString(sf.PickleKey)
	if err != nil || len(cle) == 0 {
		return nil, errors.New("clé locale du chiffrement illisible")
	}
	raw, err := sql.Open("sqlite", dbPath()+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(15000)&_pragma=synchronous(NORMAL)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db, err := dbutil.NewWithDB(raw, "sqlite")
	if err != nil {
		_ = raw.Close()
		return nil, err
	}
	zl := log.With().Str("matrix", "crypto").Logger().Level(warnSaufDebug())
	etat := sqlstatestore.NewSQLStateStore(db, dbutil.ZeroLogger(zl), false)
	if err := etat.Upgrade(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("base d'état : %w", err)
	}
	cli.StateStore = etat
	store := crypto.NewSQLCryptoStore(db, dbutil.ZeroLogger(zl), "", cli.DeviceID, cle)
	if err := store.DB.Upgrade(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("base de chiffrement : %w", err)
	}
	if stocke, err := store.FindDeviceID(ctx); err == nil && stocke != "" && stocke != cli.DeviceID {
		_ = db.Close()
		return nil, fmt.Errorf("la base de chiffrement appartient à un autre appareil (%s)", stocke)
	}
	store.DeviceID = cli.DeviceID
	cli.Store = store // also keeps the /sync resume token
	mach := crypto.NewOlmMachine(cli, &zl, store, etat)
	if err := mach.Load(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("compte Olm : %w", err)
	}
	c := &chiffreur{cli: cli, mach: mach, db: db, syncer: syncer, p: p, membres: map[id.RoomID]bool{}}
	if err := c.verifierCles(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	syncer.OnSync(mach.ProcessSyncResponse)
	syncer.OnEventType(event.StateMember, mach.HandleMemberEvent)
	syncer.OnEventType(event.StateHistoryVisibility, mach.HandleHistoryVisibility)
	syncer.OnEventType(event.EventEncrypted, c.surChiffre)
	syncer.OnEvent(cli.StateStoreSyncHandler)
	cli.Crypto = c
	// Does the account have secret storage (then the recovery key is useful)?
	go func() {
		cctx, annule := context.WithTimeout(ctx, 30*time.Second)
		defer annule()
		_, err := mach.SSSS.GetDefaultKeyID(cctx)
		p.mu.Lock()
		p.ssss = err == nil
		p.mu.Unlock()
		if p.isReady() {
			p.emitChiffrement()
		}
	}()
	return c, nil
}

// warnSaufDebug: mautrix's crypto logs only from warnings on (debug with
// JASETTE_DEBUG). They never contain message contents.
func warnSaufDebug() zerolog.Level {
	if log.GetLevel() <= zerolog.DebugLevel {
		return zerolog.DebugLevel
	}
	return zerolog.WarnLevel
}

// verifierCles: our device keys are on the server (shared once at first
// launch), like cryptohelper.
func (c *chiffreur) verifierCles(ctx context.Context) error {
	resp, err := c.cli.QueryKeys(ctx, &mautrix.ReqQueryKeys{
		DeviceKeys: map[id.UserID]mautrix.DeviceIDList{c.cli.UserID: {c.cli.DeviceID}},
	})
	if err != nil {
		return err
	}
	moi := c.mach.OwnIdentity()
	partage := c.mach.GetAccount().Shared
	device, ok := resp.DeviceKeys[c.cli.UserID][c.cli.DeviceID]
	switch {
	case !ok || len(device.Keys) == 0:
		if partage {
			return errors.New("les clés de cet appareil ont disparu du serveur : reconnectez Matrix")
		}
		return c.mach.ShareKeys(ctx, -1)
	case !partage:
		return errors.New("clés d'appareil inattendues sur le serveur : reconnectez Matrix")
	case device.Keys.GetEd25519(c.cli.DeviceID) != moi.SigningKey:
		return errors.New("la clé de cet appareil ne correspond pas à celle du serveur : reconnectez Matrix")
	}
	return nil
}

func (c *chiffreur) fermer() {
	_ = c.db.Close()
}

// Init: everything is done in ouvrirChiffreur.
func (c *chiffreur) Init(context.Context) error { return nil }

// Encrypt: a Megolm event for the room; the session is shared first (with
// the full member list) when needed.
func (c *chiffreur) Encrypt(ctx context.Context, roomID id.RoomID, evtType event.Type, content any) (*event.EncryptedEventContent, error) {
	enc, err := c.mach.EncryptMegolmEvent(ctx, roomID, evtType, content)
	if err == nil {
		return enc, nil
	}
	if !errors.Is(err, crypto.ErrSessionExpired) && !errors.Is(err, crypto.ErrNoGroupSession) && !errors.Is(err, crypto.ErrSessionNotShared) {
		return nil, err
	}
	c.mu.Lock()
	charges := c.membres[roomID]
	c.mu.Unlock()
	if !charges {
		if _, err := c.cli.Members(ctx, roomID); err != nil {
			return nil, fmt.Errorf("liste des membres : %w", err)
		}
		c.mu.Lock()
		c.membres[roomID] = true
		c.mu.Unlock()
	}
	users, err := c.cli.StateStore.GetRoomJoinedOrInvitedMembers(ctx, roomID)
	if err != nil {
		return nil, err
	}
	if err := c.mach.ShareGroupSession(ctx, roomID, users); err != nil {
		return nil, fmt.Errorf("partage de la session : %w", err)
	}
	return c.mach.EncryptMegolmEvent(ctx, roomID, evtType, content)
}

func (c *chiffreur) Decrypt(ctx context.Context, evt *event.Event) (*event.Event, error) {
	return c.mach.DecryptMegolmEvent(ctx, evt)
}

func (c *chiffreur) WaitForSession(ctx context.Context, roomID id.RoomID, senderKey id.SenderKey, sessionID id.SessionID, timeout time.Duration) bool {
	return c.mach.WaitForSession(ctx, roomID, senderKey, sessionID, timeout)
}

func (c *chiffreur) RequestSession(ctx context.Context, roomID id.RoomID, senderKey id.SenderKey, sessionID id.SessionID, userID id.UserID, deviceID id.DeviceID) {
	if deviceID == "" {
		deviceID = "*"
	}
	err := c.mach.SendRoomKeyRequest(ctx, roomID, senderKey, sessionID, "", map[id.UserID][]id.DeviceID{
		userID:       {deviceID},
		c.cli.UserID: {"*"},
	})
	if err != nil {
		log.Debug().Str("err", erreurCourte(err)).Msg("demande de clé")
	}
}

// surChiffre: an encrypted timeline event. Decrypted at once, or after
// waiting for its key (a few seconds, then a key request and up to 25 s);
// otherwise for good « undecryptable ».
func (c *chiffreur) surChiffre(ctx context.Context, evt *event.Event) {
	dec, err := c.mach.DecryptMegolmEvent(ctx, evt)
	if err == nil {
		c.redistribuer(ctx, dec)
		return
	}
	since, _ := ctx.Value(mautrix.SyncTokenContextKey).(string)
	if errors.Is(err, crypto.ErrNoSessionFound) && since != "" {
		go c.attendre(evt)
		return
	}
	c.p.indechiffrable(evt)
}

func (c *chiffreur) attendre(evt *event.Event) {
	ctx := c.p.ctx
	contenu := evt.Content.AsEncrypted()
	if !c.mach.WaitForSession(ctx, evt.RoomID, contenu.SenderKey, contenu.SessionID, 3*time.Second) {
		go c.RequestSession(ctx, evt.RoomID, contenu.SenderKey, contenu.SessionID, evt.Sender, contenu.DeviceID)
		if !c.mach.WaitForSession(ctx, evt.RoomID, contenu.SenderKey, contenu.SessionID, 22*time.Second) {
			c.p.indechiffrable(evt)
			return
		}
	}
	dec, err := c.mach.DecryptMegolmEvent(ctx, evt)
	if err != nil {
		c.p.indechiffrable(evt)
		return
	}
	c.redistribuer(ctx, dec)
}

// redistribuer: a decrypted event goes through the handlers like any other.
func (c *chiffreur) redistribuer(ctx context.Context, dec *event.Event) {
	dec.Mautrix.EventSource |= event.SourceDecrypted
	c.syncer.Dispatch(ctx, dec)
}

// indechiffrable: the key never came: the message says so for good.
func (p *Pont) indechiffrable(evt *event.Event) {
	p.mu.Lock()
	s := p.salons[string(evt.RoomID)]
	if s == nil {
		p.mu.Unlock()
		return
	}
	if old := p.recalled(s.ID, string(evt.ID)); old != nil && !old.enAttente && old.System != "undecryptable" {
		p.mu.Unlock()
		return // decrypted in the meantime
	}
	p.garderChiffre(evt)
	m := chiffre(evt, s.ID, p.me, s.nomDe, true)
	if old := p.recalled(s.ID, m.ID); old != nil {
		m.TmpID = old.TmpID
	}
	p.remember(m)
	if s.LastID == m.ID {
		s.Preview = m.Text
	}
	f := p.annoncer(m)
	p.mu.Unlock()
	f()
}

// dechiffrerHistorique: an encrypted event from /messages (no waiting: a
// missing key makes it « undecryptable » until the recovery key).
func (p *Pont) dechiffrerHistorique(ctx context.Context, c *chiffreur, ev *event.Event) *event.Event {
	if c == nil || ev.Type.Type != "m.room.encrypted" || redige(ev) {
		return ev
	}
	if ev.Content.Parsed == nil && ev.Content.ParseRaw(ev.Type) != nil {
		return ev
	}
	dec, err := c.mach.DecryptMegolmEvent(ctx, ev)
	if err != nil {
		return ev
	}
	dec.Mautrix.EventSource |= event.SourceDecrypted
	return dec
}

// ---- The recovery key ----

// decoderCleSauvegarde: the megolm backup secret is the key in base64 (some
// clients store the raw 32 bytes).
func decoderCleSauvegarde(secret []byte) (*backup.MegolmBackupKey, error) {
	if len(secret) == 32 {
		return backup.MegolmBackupKeyFromBytes(secret)
	}
	s := strings.TrimRight(strings.TrimSpace(string(secret)), "=")
	b, err := base64.RawStdEncoding.DecodeString(s)
	if err != nil {
		return nil, err
	}
	return backup.MegolmBackupKeyFromBytes(b)
}

func (p *Pont) cleRecuperation(cle string) {
	repondre := func(err error) {
		if err != nil {
			log.Warn().Str("err", erreurCourte(err)).Msg("clé de récupération")
			emit("cle_recuperation", map[string]any{"ok": false, "error": err.Error()})
			return
		}
		emit("cle_recuperation", map[string]any{"ok": true})
		p.emitChiffrement()
	}
	cle = strings.TrimSpace(cle)
	p.mu.Lock()
	c, sf := p.crypto, p.sf
	p.mu.Unlock()
	if c == nil || sf == nil {
		repondre(errors.New("le chiffrement de bout en bout n'est pas disponible (Matrix n'est pas connecté)"))
		return
	}
	if cle == "" {
		repondre(errors.New("il manque la clé de récupération"))
		return
	}
	ctx, annule := context.WithTimeout(p.ctx, 10*time.Minute)
	defer annule()
	keyID, meta, err := c.mach.SSSS.GetDefaultKeyData(ctx)
	if err != nil {
		repondre(errors.New("ce compte n'a pas de stockage sécurisé des clés : configurez la récupération dans Element"))
		return
	}
	k, err := meta.VerifyRecoveryKey(keyID, cle)
	if err != nil && !errors.Is(err, ssss.ErrUnverifiableKey) {
		repondre(errors.New("clé de récupération incorrecte"))
		return
	}
	verifie := false
	if err := c.mach.FetchCrossSigningKeysFromSSSS(ctx, k); err != nil {
		log.Warn().Str("err", erreurCourte(err)).Msg("clés de signature croisée")
	} else if err := c.mach.SignOwnDevice(ctx, c.mach.OwnIdentity()); err != nil {
		log.Warn().Str("err", erreurCourte(err)).Msg("signature de l'appareil")
	} else {
		_ = c.mach.SignOwnMasterKey(ctx)
		verifie = true
	}
	restaure := false
	var errSauvegarde error
	if secret, err := c.mach.SSSS.GetDecryptedAccountData(ctx, event.AccountDataMegolmBackupKey, k); err != nil {
		errSauvegarde = errors.New("pas de sauvegarde des clés sur le serveur")
	} else if bk, err := decoderCleSauvegarde(secret); err != nil {
		errSauvegarde = errors.New("clé de sauvegarde illisible")
	} else if version, err := c.mach.DownloadAndStoreLatestKeyBackup(ctx, bk); err != nil {
		errSauvegarde = fmt.Errorf("restauration de la sauvegarde : %s", erreurCourte(err))
	} else {
		restaure = version != ""
		if restaure {
			log.Info().Str("version", string(version)).Msg("sauvegarde des clés restaurée")
		}
	}
	if err := p.resultatRecuperation(c, sf, verifie, restaure, errSauvegarde); err != nil {
		repondre(err)
		p.emitChiffrement()
		return
	}
	repondre(nil)
	p.reessayer(ctx, c)
}

// Device verification and access to past messages are independent. Signing
// a device alone must not dismiss the recovery field for missing history.
func (p *Pont) resultatRecuperation(c *chiffreur, sf *sessionFile, verified, restored bool, backupErr error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.sf != sf || p.crypto != c {
		return errors.New("compte Matrix déconnecté pendant la restauration")
	}
	if verified || restored {
		next := *sf
		next.Verified = sf.Verified || verified
		next.KeyRestored = sf.KeyRestored || restored
		if err := saveSession(&next); err != nil {
			return errors.New("échec de l’enregistrement de la session Matrix")
		}
		*sf = next
	}
	if restored {
		return nil
	}
	if backupErr == nil {
		backupErr = errors.New("aucune sauvegarde de clés utilisable sur le serveur Matrix")
	}
	if verified {
		return fmt.Errorf("appareil vérifié, historique non restauré : %w", backupErr)
	}
	return backupErr
}

// reessayer: the encrypted events kept unreadable are decrypted again.
func (p *Pont) reessayer(ctx context.Context, c *chiffreur) {
	p.mu.Lock()
	if p.crypto != c {
		p.mu.Unlock()
		return
	}
	evs := make([]*event.Event, 0, len(p.chiffres))
	for _, ev := range p.chiffres {
		evs = append(evs, ev)
	}
	p.mu.Unlock()
	for _, ev := range evs {
		if err := ev.Content.ParseRaw(ev.Type); err != nil && ev.Content.Parsed == nil {
			continue
		}
		dec, err := c.mach.DecryptMegolmEvent(ctx, ev)
		if err != nil {
			continue
		}
		c.redistribuer(ctx, dec)
	}
}
