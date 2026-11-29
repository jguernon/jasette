package main

// The SQLite database (telegram.db): Jasette's local cache (tables
// « jasette_* »): known threads, people and groups (with their access_hash,
// without which Telegram refuses to address them) and messages. The MTProto
// session itself is in session.json (gotd), separately.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // pure-Go SQLite (« sqlite » driver)
)

func dbPath() string { return filepath.Join(tgDir(), "telegram.db") }

const schema = `
CREATE TABLE IF NOT EXISTS jasette_conv (id TEXT PRIMARY KEY, data BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS jasette_peer (id TEXT PRIMARY KEY, data BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS jasette_msg (id TEXT PRIMARY KEY, conv TEXT NOT NULL, time INTEGER NOT NULL, data BLOB NOT NULL);
CREATE INDEX IF NOT EXISTS jasette_msg_conv_time ON jasette_msg (conv, time);
CREATE TABLE IF NOT EXISTS jasette_kv (k TEXT PRIMARY KEY, v BLOB NOT NULL);
`

func (p *Pont) openStore() error {
	path := dbPath()
	// Created beforehand as 600: SQLite then keeps these permissions.
	for _, f := range []string{path, path + "-wal", path + "-shm"} {
		if fh, err := os.OpenFile(f, os.O_CREATE|os.O_RDWR, 0o600); err == nil {
			_ = fh.Close()
		}
		_ = os.Chmod(f, 0o600)
	}
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(15000)&_pragma=synchronous(NORMAL)&_txlock=immediate")
	if err != nil {
		return err
	}
	if _, err = db.ExecContext(p.ctx, schema); err != nil {
		_ = db.Close()
		return err
	}
	p.db = db
	p.loadCache()
	return nil
}

// ---- The in-memory cache (threads and people), also written to the database ----

type convState struct {
	// The last known message (for the preview).
	LastText   string `json:"last_text,omitempty"`
	LastFromMe bool   `json:"last_from_me,omitempty"`
	LastTime   int64  `json:"last_time,omitempty"`
	TopID      int    `json:"top_id,omitempty"`
	// Read up to (Telegram message identifiers): on my side, and on the
	// other's (my messages they've read).
	ReadInbox  int  `json:"read_inbox,omitempty"`
	ReadOutbox int  `json:"read_outbox,omitempty"`
	Unread     int  `json:"unread,omitempty"`
	UnreadMark bool `json:"unread_mark,omitempty"`
	Archived   bool `json:"archived,omitempty"`
	Pinned     bool `json:"pinned,omitempty"`
	// Seen in Telegram's thread list (otherwise: opened from here, with no message).
	InDialogs    bool  `json:"in_dialogs,omitempty"`
	LastActivity int64 `json:"last_activity,omitempty"`
	Hidden       bool  `json:"hidden,omitempty"`
	// Unread messages that mention me (the dialog's unread_mentions_count).
	Mentions int `json:"mentions,omitempty"`
}

// A known person, group or channel.
type peer struct {
	Kind      byte   `json:"kind"` // 'u', 'g' (basic group) or 'c' (channel, supergroup)
	ID        int64  `json:"id"`
	Hash      int64  `json:"hash,omitempty"`
	Name      string `json:"name,omitempty"`
	Username  string `json:"username,omitempty"`
	Phone     string `json:"phone,omitempty"`
	Photo     int64  `json:"photo,omitempty"`
	Self      bool   `json:"self,omitempty"`
	Bot       bool   `json:"bot,omitempty"`
	Broadcast bool   `json:"broadcast,omitempty"` // channel (not a group)
	CanPost   bool   `json:"can_post,omitempty"`  // channel: I can post in it
	Left      bool   `json:"left,omitempty"`
	Members   int    `json:"members,omitempty"`
	ContactOf bool   `json:"contact,omitempty"`
	Deleted   bool   `json:"deleted,omitempty"`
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
	rows, err = p.db.QueryContext(p.ctx, "SELECT id, data FROM jasette_peer")
	if err == nil {
		for rows.Next() {
			var id string
			var data []byte
			if rows.Scan(&id, &data) == nil {
				var c peer
				if json.Unmarshal(data, &c) == nil {
					p.peers[id] = &c
				}
			}
		}
		_ = rows.Close()
	}
	log.Info().Int("fils", len(p.convs)).Int("personnes", len(p.peers)).Msg("cache chargé")
}

func (p *Pont) saveConv(id string, c *convState) {
	b, _ := json.Marshal(c)
	if _, err := p.db.ExecContext(context.WithoutCancel(p.ctx), "INSERT INTO jasette_conv (id, data) VALUES ($1, $2) ON CONFLICT (id) DO UPDATE SET data=excluded.data", id, b); err != nil {
		log.Warn().Err(err).Msg("cache : fil")
	}
}

func (p *Pont) savePeer(id string, c *peer) {
	b, _ := json.Marshal(c)
	if _, err := p.db.ExecContext(context.WithoutCancel(p.ctx), "INSERT INTO jasette_peer (id, data) VALUES ($1, $2) ON CONFLICT (id) DO UPDATE SET data=excluded.data", id, b); err != nil {
		log.Warn().Err(err).Msg("cache : personne")
	}
}

func (p *Pont) saveKV(k string, v any) {
	b, _ := json.Marshal(v)
	if _, err := p.db.ExecContext(context.WithoutCancel(p.ctx), "INSERT INTO jasette_kv (k, v) VALUES ($1, $2) ON CONFLICT (k) DO UPDATE SET v=excluded.v", k, b); err != nil {
		log.Warn().Err(err).Msg("cache : kv")
	}
}

func (p *Pont) loadKV(k string, into any) bool {
	var raw []byte
	if p.db.QueryRowContext(p.ctx, "SELECT v FROM jasette_kv WHERE k=$1", k).Scan(&raw) != nil {
		return false
	}
	return json.Unmarshal(raw, into) == nil
}

// ---- Messages ----

// What is stored for a message: the interface's format, plus what's needed
// to recompute the sender and the quote.
type msgRow struct {
	Message
	Body     string `json:"body,omitempty"`      // the text without the quote
	SenderID string `json:"sender_id,omitempty"` // « u123 » or « c123 »
	Num      int    `json:"num,omitempty"`       // Telegram's identifier within the thread
}

func (p *Pont) putMsg(r *msgRow) {
	b, _ := json.Marshal(r)
	if _, err := p.db.ExecContext(context.WithoutCancel(p.ctx), "INSERT INTO jasette_msg (id, conv, time, data) VALUES ($1, $2, $3, $4) ON CONFLICT (id) DO UPDATE SET conv=excluded.conv, time=excluded.time, data=excluded.data", r.ID, r.Conv, r.Time, b); err != nil {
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

func scanRows(rows *sql.Rows) []*msgRow {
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
	return res
}

// A thread's messages stored here, oldest to newest, before
// « before » (ms) if non-zero.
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
	res := scanRows(rows)
	for i, j := 0, len(res)-1; i < j; i, j = i+1, j-1 {
		res[i], res[j] = res[j], res[i]
	}
	return res
}

// Messages from non-channel threads that carry this number (Telegram doesn't
// say which thread a non-channel deletion comes from: numbers there are
// unique across the whole account).
func (p *Pont) msgsByNum(num int) []*msgRow {
	rows, err := p.db.QueryContext(p.ctx, "SELECT data FROM jasette_msg WHERE id LIKE $1 AND conv NOT LIKE 'c%'", "%/"+itoa(num))
	if err != nil {
		return nil
	}
	return scanRows(rows)
}

func (p *Pont) wipeStore() error {
	var errs []error
	for _, q := range []string{"DELETE FROM jasette_msg", "DELETE FROM jasette_conv", "DELETE FROM jasette_peer", "DELETE FROM jasette_kv"} {
		if _, err := p.db.ExecContext(context.WithoutCancel(p.ctx), q); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
