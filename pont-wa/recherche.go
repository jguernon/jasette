package main

// Search across all stored messages (« search_messages » command).
//
// The SQLite cache stores each message as JSON (jasette_msg.data): the
// search reads its text with json_extract, folds it (no accents or
// capitals) with our own SQL function, and compares it with LIKE. Only the
// results (at most « limit ») come up into memory, most recent first.
//
// This file is the same in every bridge that has this cache (pont-meta,
// pont-ig, pont-wa, pont-signal, pont-x); only texteSQL changes for WhatsApp.

import (
	"database/sql"
	"database/sql/driver"
	"strings"
	"unicode"

	"modernc.org/sqlite"
)

// A message's text in the database (the JSON is stored as a BLOB: reread it
// as text). On WhatsApp, « body » is the text without the quote, if there is one.
const texteSQL = "COALESCE(NULLIF(json_extract(CAST(data AS TEXT), '$.body'), ''), json_extract(CAST(data AS TEXT), '$.text'))"

func init() {
	// jasette_plier(texte): the text without accents or capitals, for LIKE.
	_ = sqlite.RegisterDeterministicScalarFunction("jasette_plier", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		switch v := args[0].(type) {
		case string:
			return plier(v), nil
		case []byte:
			return plier(string(v)), nil
		}
		return nil, nil
	})
}

// plier: lowercase, without accents (like the UI's `plier`).
func plier(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		r = unicode.ToLower(r)
		switch r {
		case 'à', 'â', 'ä', 'á', 'ã', 'å':
			r = 'a'
		case 'é', 'è', 'ê', 'ë':
			r = 'e'
		case 'î', 'ï', 'í', 'ì':
			r = 'i'
		case 'ô', 'ö', 'ó', 'ò', 'õ':
			r = 'o'
		case 'ù', 'û', 'ü', 'ú':
			r = 'u'
		case 'ç':
			r = 'c'
		case 'ñ':
			r = 'n'
		case 'ÿ', 'ý':
			r = 'y'
		case 'œ':
			b.WriteString("oe")
			continue
		case 'æ':
			b.WriteString("ae")
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Escapes LIKE's wildcards (% and _) and the escape character itself.
func motifLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}

// searchMessages answers « search_messages »: messages whose text
// contains « text », most recent first, at most « limit ».
func (p *Pont) searchMessages(text string, limit int) {
	items := []map[string]any{}
	defer func() {
		emit("search_messages", map[string]any{"query": text, "items": items})
	}()
	q := plier(strings.TrimSpace(text))
	if q == "" || p.db == nil {
		return
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := p.db.QueryContext(p.ctx,
		"SELECT id, conv, time, "+texteSQL+", json_extract(CAST(data AS TEXT), '$.sender'), json_extract(CAST(data AS TEXT), '$.from_me') "+
			"FROM jasette_msg WHERE id NOT LIKE 'tmp_%' AND jasette_plier("+texteSQL+") LIKE $1 ESCAPE '\\' "+
			"ORDER BY time DESC LIMIT $2", motifLike(q), limit)
	if err != nil {
		log.Warn().Err(err).Msg("recherche dans les messages")
		return
	}
	defer rows.Close()
	for rows.Next() {
		var id, conv string
		var t int64
		var texte, sender sql.NullString
		var moi sql.NullInt64
		if rows.Scan(&id, &conv, &t, &texte, &sender, &moi) != nil {
			continue
		}
		items = append(items, map[string]any{
			"conv": conv, "id": id, "text": texte.String, "sender": sender.String, "time": t,
			// « from_me » like everywhere else; « fromMe » as requested by the protocol.
			"from_me": moi.Int64 != 0, "fromMe": moi.Int64 != 0,
		})
	}
}
