package main

// The session (session.json) and the SQLite database (messenger.db):
// whatsmeow's keys and the local cache of threads, contacts and messages.
// Meta pushes data rather than serving it on demand: so we keep
// everything that arrives, and the UI reads from this cache.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"

	"go.mau.fi/whatsmeow/store/sqlstore"
	waLog "go.mau.fi/whatsmeow/util/log"
	_ "modernc.org/sqlite" // pure Go SQLite (driver « sqlite »)

	"go.mau.fi/mautrix-meta/pkg/messagix/cookies"
	"go.mau.fi/mautrix-meta/pkg/messagix/securehistory"
	"go.mau.fi/mautrix-meta/pkg/messagix/table"
	"go.mau.fi/mautrix-meta/pkg/messagix/types"
)

// ---- The session ----

type Session struct {
	Platform types.Platform   `json:"platform"`
	Cookies  *cookies.Cookies `json:"cookies"`
	UserID   int64            `json:"user_id"`
	Name     string           `json:"name,omitempty"`
	// The « WhatsApp » device registered for encrypted conversations.
	WADeviceID uint16 `json:"wa_device_id,omitempty"`
	// The secure history device (after the 6-digit PIN).
	HistoryDevice   *securehistory.Device `json:"history_device,omitempty"`
	HistoryDeclined bool                  `json:"history_declined,omitempty"`
}

func sessionPath() string { return filepath.Join(metaDir(), "session.json") }

// The saved session, even if its cookies no longer work.
func loadSessionAny() *Session {
	b, err := os.ReadFile(sessionPath())
	if err != nil {
		return nil
	}
	var s Session
	if err := json.Unmarshal(b, &s); err != nil {
		log.Warn().Err(err).Msg("session illisible")
		return nil
	}
	if s.Cookies == nil {
		s.Cookies = &cookies.Cookies{}
	}
	s.Cookies.Platform = s.Platform
	return &s
}

// The saved session, if it can be used to log in.
func loadSession() *Session {
	s := loadSessionAny()
	if s == nil || !s.Platform.IsValid() || !s.Cookies.IsLoggedIn() {
		return nil
	}
	return s
}

func saveSession(s *Session) {
	if s == nil {
		return
	}
	b, err := json.Marshal(s)
	if err != nil {
		log.Err(err).Msg("session : encodage")
		return
	}
	if err := writeWhole(sessionPath(), b); err != nil {
		log.Err(err).Msg("session : écriture")
	}
}

// ---- The database ----

func dbPath() string { return filepath.Join(metaDir(), "messenger.db") }

const schema = `
CREATE TABLE IF NOT EXISTS jasette_conv (id TEXT PRIMARY KEY, data BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS jasette_contact (id INTEGER PRIMARY KEY, data BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS jasette_msg (id TEXT PRIMARY KEY, conv TEXT NOT NULL, time INTEGER NOT NULL, data BLOB NOT NULL);
CREATE INDEX IF NOT EXISTS jasette_msg_conv_time ON jasette_msg (conv, time);
CREATE TABLE IF NOT EXISTS jasette_kv (k TEXT PRIMARY KEY, v BLOB NOT NULL);
`

func (p *Pont) openStore() error {
	path := dbPath()
	// Created beforehand as 600: SQLite then keeps these permissions (also for -wal / -shm).
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
		_ = f.Close()
	}
	_ = os.Chmod(path, 0o600)
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(15000)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return err
	}
	ctx := p.ctx
	if _, err = db.ExecContext(ctx, schema); err != nil {
		_ = db.Close()
		return err
	}
	container := sqlstore.NewWithDB(db, "sqlite", waLog.Zerolog(log.With().Str("c", "whatsmeow-store").Logger()))
	if err = container.Upgrade(ctx); err != nil {
		_ = db.Close()
		return err
	}
	p.db = db
	p.waStore = container
	p.loadCache()
	return nil
}

// ---- The in-memory cache (threads and contacts), also written to the database ----

type convState struct {
	Key          int64            `json:"key"`
	Type         table.ThreadType `json:"type"`
	Name         string           `json:"name,omitempty"` // name given to the thread (groups)
	Snippet      string           `json:"snippet,omitempty"`
	SnippetFrom  int64            `json:"snippet_from,omitempty"`
	Picture      string           `json:"picture,omitempty"`
	Folder       string           `json:"folder,omitempty"`
	Members      []int64          `json:"members,omitempty"`
	LastActivity int64            `json:"last_activity,omitempty"`
	ReadWM       int64            `json:"read_wm,omitempty"`
	Hidden       bool             `json:"hidden,omitempty"`
	ReadOnly     bool             `json:"read_only,omitempty"`
	MoreBefore   *bool            `json:"more_before,omitempty"`
	// The last message known locally (for encrypted threads' preview).
	LastText   string `json:"last_text,omitempty"`
	LastFromMe bool   `json:"last_from_me,omitempty"`
	LastTime   int64  `json:"last_time,omitempty"`
	// The parent thread given by Messenger (ParentThreadKey): for a
	// community chat, the Facebook Group's folder.
	Parent int64 `json:"parent,omitempty"`
}

type contact struct {
	Name   string `json:"name"`
	First  string `json:"first,omitempty"`
	Avatar string `json:"avatar,omitempty"`
}

func (p *Pont) loadCache() {
	rows, err := p.db.QueryContext(p.ctx, "SELECT id, data FROM jasette_conv")
	if err == nil {
		for rows.Next() {
			var id string
			var data []byte
			if rows.Scan(&id, &data) == nil {
				var c convState
				if json.Unmarshal(data, &c) == nil {
					p.convs[id] = &c
				}
			}
		}
		_ = rows.Close()
	}
	rows, err = p.db.QueryContext(p.ctx, "SELECT id, data FROM jasette_contact")
	if err == nil {
		for rows.Next() {
			var id int64
			var data []byte
			if rows.Scan(&id, &data) == nil {
				var c contact
				if json.Unmarshal(data, &c) == nil {
					p.contacts[id] = &c
				}
			}
		}
		_ = rows.Close()
	}
	var raw []byte
	if p.db.QueryRowContext(p.ctx, "SELECT v FROM jasette_kv WHERE k='thread_map'").Scan(&raw) == nil {
		_ = json.Unmarshal(raw, &p.threadMap)
	}
	if p.db.QueryRowContext(p.ctx, "SELECT v FROM jasette_kv WHERE k='open_threads'").Scan(&raw) == nil {
		_ = json.Unmarshal(raw, &p.openThread)
	}
	log.Info().Int("fils", len(p.convs)).Int("contacts", len(p.contacts)).Msg("cache chargé")
}

func (p *Pont) saveConv(id string, c *convState) {
	b, _ := json.Marshal(c)
	if _, err := p.db.ExecContext(p.ctx, "INSERT INTO jasette_conv (id, data) VALUES ($1, $2) ON CONFLICT (id) DO UPDATE SET data=excluded.data", id, b); err != nil {
		log.Warn().Err(err).Msg("cache : fil")
	}
}

func (p *Pont) saveContact(id int64, c *contact) {
	b, _ := json.Marshal(c)
	if _, err := p.db.ExecContext(p.ctx, "INSERT INTO jasette_contact (id, data) VALUES ($1, $2) ON CONFLICT (id) DO UPDATE SET data=excluded.data", id, b); err != nil {
		log.Warn().Err(err).Msg("cache : contact")
	}
}

func (p *Pont) saveKV(k string, v any) {
	b, _ := json.Marshal(v)
	if _, err := p.db.ExecContext(p.ctx, "INSERT INTO jasette_kv (k, v) VALUES ($1, $2) ON CONFLICT (k) DO UPDATE SET v=excluded.v", k, b); err != nil {
		log.Warn().Err(err).Msg("cache : kv")
	}
}

// ---- Messages ----

// What's kept for a message: the UI format, plus what's needed to
// recompute the sender and answer read receipts.
type msgRow struct {
	Message
	SenderID int64  `json:"sender_id,omitempty"`
	WASender string `json:"wa_sender,omitempty"` // sender JID (encrypted threads)
	Read     bool   `json:"read,omitempty"`      // read receipt already sent
}

func (p *Pont) putMsg(r *msgRow) {
	b, _ := json.Marshal(r)
	if _, err := p.db.ExecContext(p.ctx, "INSERT INTO jasette_msg (id, conv, time, data) VALUES ($1, $2, $3, $4) ON CONFLICT (id) DO UPDATE SET conv=excluded.conv, time=excluded.time, data=excluded.data", r.ID, r.Conv, r.Time, b); err != nil {
		log.Warn().Err(err).Msg("cache : message")
	}
}

func (p *Pont) getMsg(id string) *msgRow {
	var data []byte
	if err := p.db.QueryRowContext(p.ctx, "SELECT data FROM jasette_msg WHERE id=$1", id).Scan(&data); err != nil {
		return nil
	}
	var r msgRow
	if json.Unmarshal(data, &r) != nil {
		return nil
	}
	return &r
}

func (p *Pont) delMsg(id string) {
	_, _ = p.db.ExecContext(p.ctx, "DELETE FROM jasette_msg WHERE id=$1", id)
}

// A thread's messages, oldest to newest, before "before" (ms) if non-zero.
func (p *Pont) queryMsgs(conv string, before int64, beforeID string, count int) []*msgRow {
	var rows *sql.Rows
	var err error
	if before > 0 {
		rows, err = p.db.QueryContext(p.ctx, "SELECT data FROM jasette_msg WHERE conv=$1 AND time<=$2 AND id<>$3 ORDER BY time DESC LIMIT $4", conv, before, beforeID, count)
	} else {
		rows, err = p.db.QueryContext(p.ctx, "SELECT data FROM jasette_msg WHERE conv=$1 ORDER BY time DESC LIMIT $2", conv, count)
	}
	if err != nil {
		log.Warn().Err(err).Msg("cache : lecture")
		return nil
	}
	defer rows.Close()
	var res []*msgRow
	for rows.Next() {
		var data []byte
		if rows.Scan(&data) != nil {
			continue
		}
		var r msgRow
		if json.Unmarshal(data, &r) == nil {
			res = append(res, &r)
		}
	}
	// Oldest to newest.
	for i, j := 0, len(res)-1; i < j; i, j = i+1, j-1 {
		res[i], res[j] = res[j], res[i]
	}
	return res
}

// My recent sent messages in a thread (for read receipts).
func (p *Pont) myRecentMsgs(conv string, upTo int64, limit int) []*msgRow {
	rows := p.queryMsgs(conv, upTo, "", limit)
	var res []*msgRow
	for _, r := range rows {
		if r.FromMe {
			res = append(res, r)
		}
	}
	return res
}

// My received messages not yet marked read (encrypted threads).
func (p *Pont) unreadIncoming(conv string, upTo int64) []*msgRow {
	rows := p.queryMsgs(conv, upTo, "", 50)
	var res []*msgRow
	for _, r := range rows {
		if !r.FromMe && !r.Read && r.Kind == "e2ee" {
			res = append(res, r)
		}
	}
	return res
}

func (p *Pont) wipeStore() error {
	var errs []error
	for _, q := range []string{"DELETE FROM jasette_msg", "DELETE FROM jasette_conv", "DELETE FROM jasette_contact", "DELETE FROM jasette_kv"} {
		if _, err := p.db.ExecContext(context.WithoutCancel(p.ctx), q); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func idStr(i int64) string { return strconv.FormatInt(i, 10) }
