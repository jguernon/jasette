package main

// Reading ~/Library/Messages/chat.db, read-only.
//
// Messages keeps the database open in WAL mode; we open it with mode=ro
// (no write ever goes to chat.db) and query_only, without « immutable »
// so that the WAL, hence the latest messages, is read. Nothing here
// changes the read state of a message: the bridge never writes.
//
// The schema changes a little between macOS versions: optional columns
// (associated_message_emoji, date_edited, date_retracted…) are detected
// at opening (PRAGMA table_info) and replaced by NULL when missing.

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"

	_ "modernc.org/sqlite" // pure Go SQLite (driver « sqlite »)
)

type Base struct {
	db       *sql.DB
	colonnes map[string]bool // columns of the message table
}

// ouvrirBase opens chat.db read-only.
func ouvrirBase(ctx context.Context, chemin string) (*Base, error) {
	u := url.URL{Scheme: "file", Path: chemin}
	q := url.Values{}
	q.Set("mode", "ro")
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "busy_timeout(5000)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(2)
	b := &Base{db: db, colonnes: map[string]bool{}}
	rows, err := db.QueryContext(ctx, "PRAGMA table_info(message)")
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	for rows.Next() {
		var cid, notnull, pk int
		var nom, typ string
		var defaut sql.NullString
		if rows.Scan(&cid, &nom, &typ, &notnull, &defaut, &pk) == nil {
			b.colonnes[nom] = true
		}
	}
	rows.Close()
	if !b.colonnes["guid"] {
		_ = db.Close()
		return nil, fmt.Errorf("chat.db : table message introuvable")
	}
	return b, nil
}

func (b *Base) fermer() { _ = b.db.Close() }

// col: « m.<nom> » if the column exists, otherwise a NULL of the same role.
func (b *Base) col(nom, defaut string) string {
	if b.colonnes[nom] {
		return "m." + nom
	}
	return defaut
}

// ---- Chats ----

type ligneChat struct {
	rowid       int64
	guid        string
	identifiant string
	nom         string // display_name (named groups)
	style       int64  // 43: group, 45: one-to-one
	service     string
	archive     bool
	derniere    int64 // Apple date of the last message
	handles     []string
}

func (c *ligneChat) groupe() bool { return c.style == 43 || len(c.handles) > 1 }

// chats: the most recent conversations (n at most), with their participants.
func (b *Base) chats(ctx context.Context, n int) ([]*ligneChat, error) {
	rows, err := b.db.QueryContext(ctx, `
		SELECT c.ROWID, c.guid, COALESCE(c.chat_identifier,''), COALESCE(c.display_name,''),
		       COALESCE(c.style,0), COALESCE(c.service_name,''), COALESCE(c.is_archived,0),
		       COALESCE(MAX(j.message_date),0) AS derniere
		FROM chat c LEFT JOIN chat_message_join j ON j.chat_id = c.ROWID
		GROUP BY c.ROWID ORDER BY derniere DESC LIMIT ?`, n)
	if err != nil {
		return nil, err
	}
	var l []*ligneChat
	par := map[int64]*ligneChat{}
	for rows.Next() {
		c := &ligneChat{}
		var archive int64
		if err := rows.Scan(&c.rowid, &c.guid, &c.identifiant, &c.nom, &c.style, &c.service, &archive, &c.derniere); err != nil {
			rows.Close()
			return nil, err
		}
		c.archive = archive != 0
		l = append(l, c)
		par[c.rowid] = c
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := b.participants(ctx, par); err != nil {
		return nil, err
	}
	return l, nil
}

// chat: one conversation, by ROWID or guid.
func (b *Base) chat(ctx context.Context, rowid int64, guid string) (*ligneChat, error) {
	c := &ligneChat{}
	var archive int64
	err := b.db.QueryRowContext(ctx, `
		SELECT c.ROWID, c.guid, COALESCE(c.chat_identifier,''), COALESCE(c.display_name,''),
		       COALESCE(c.style,0), COALESCE(c.service_name,''), COALESCE(c.is_archived,0),
		       COALESCE((SELECT MAX(j.message_date) FROM chat_message_join j WHERE j.chat_id = c.ROWID),0)
		FROM chat c WHERE c.ROWID = ? OR c.guid = ?`, rowid, guid).
		Scan(&c.rowid, &c.guid, &c.identifiant, &c.nom, &c.style, &c.service, &archive, &c.derniere)
	if err != nil {
		return nil, err
	}
	c.archive = archive != 0
	if err := b.participants(ctx, map[int64]*ligneChat{c.rowid: c}); err != nil {
		return nil, err
	}
	return c, nil
}

func (b *Base) participants(ctx context.Context, par map[int64]*ligneChat) error {
	if len(par) == 0 {
		return nil
	}
	ids := make([]string, 0, len(par))
	for id := range par {
		ids = append(ids, fmt.Sprint(id))
	}
	rows, err := b.db.QueryContext(ctx, `
		SELECT j.chat_id, h.id FROM chat_handle_join j JOIN handle h ON h.ROWID = j.handle_id
		WHERE j.chat_id IN (`+strings.Join(ids, ",")+`) ORDER BY j.chat_id, h.ROWID`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var h string
		if rows.Scan(&id, &h) == nil {
			if c := par[id]; c != nil && h != "" {
				c.handles = append(c.handles, h)
			}
		}
	}
	return rows.Err()
}

// nonLus: per chat, the number of received messages not read (by any of the
// owner's devices) since « depuis » (Apple date).
func (b *Base) nonLus(ctx context.Context, depuis int64) (map[int64]int, error) {
	rows, err := b.db.QueryContext(ctx, `
		SELECT j.chat_id, COUNT(*) FROM message m JOIN chat_message_join j ON j.message_id = m.ROWID
		WHERE m.is_from_me = 0 AND m.is_read = 0 AND COALESCE(m.item_type,0) = 0
		  AND COALESCE(m.associated_message_type,0) = 0 AND m.date > ?
		GROUP BY j.chat_id`, depuis)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	r := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if rows.Scan(&id, &n) == nil {
			r[id] = n
		}
	}
	return r, rows.Err()
}

// ---- Messages ----

type ligneMsg struct {
	rowid        int64
	guid         string
	texte        string
	corps        []byte // attributedBody
	handle       string // the sender's handle (received messages)
	service      string
	date         int64
	dateLue      int64
	dateRecue    int64
	moi          bool
	lu           bool
	livre        bool
	erreur       int64
	pieces       bool
	assocGuid    string
	assocType    int
	assocEmoji   string
	typeItem     int
	actionGroupe int
	titreGroupe  string
	autreHandle  string
	dateModif    int64
	dateRetire   int64
	chat         int64
}

// texteDe: text, otherwise the one decoded from attributedBody.
func (m *ligneMsg) texteDe() string {
	if t := nettoyerTexte(m.texte); t != "" {
		return t
	}
	return texteAttribue(m.corps)
}

func (b *Base) colonnesMsg() string {
	return `m.ROWID, COALESCE(m.guid,''), COALESCE(m.text,''), m.attributedBody, COALESCE(h.id,''),
		COALESCE(m.service,''), COALESCE(m.date,0), COALESCE(m.date_read,0), COALESCE(m.date_delivered,0),
		COALESCE(m.is_from_me,0), COALESCE(m.is_read,0), COALESCE(m.is_delivered,0), COALESCE(m.error,0),
		COALESCE(m.cache_has_attachments,0), COALESCE(m.associated_message_guid,''),
		COALESCE(m.associated_message_type,0), COALESCE(` + b.col("associated_message_emoji", "NULL") + `,''),
		COALESCE(m.item_type,0), COALESCE(m.group_action_type,0), COALESCE(m.group_title,''),
		COALESCE(h2.id,''), COALESCE(` + b.col("date_edited", "NULL") + `,0),
		COALESCE(` + b.col("date_retracted", "NULL") + `,0), COALESCE(j.chat_id,0)`
}

const joinsMsg = ` FROM message m
	LEFT JOIN handle h ON h.ROWID = m.handle_id
	LEFT JOIN handle h2 ON h2.ROWID = m.other_handle
	LEFT JOIN chat_message_join j ON j.message_id = m.ROWID `

func scanMsgs(rows *sql.Rows) ([]*ligneMsg, error) {
	defer rows.Close()
	var l []*ligneMsg
	for rows.Next() {
		m := &ligneMsg{}
		var moi, lu, livre, pieces int64
		var assocType, typeItem, action int64
		if err := rows.Scan(&m.rowid, &m.guid, &m.texte, &m.corps, &m.handle, &m.service, &m.date, &m.dateLue,
			&m.dateRecue, &moi, &lu, &livre, &m.erreur, &pieces, &m.assocGuid, &assocType, &m.assocEmoji,
			&typeItem, &action, &m.titreGroupe, &m.autreHandle, &m.dateModif, &m.dateRetire, &m.chat); err != nil {
			return nil, err
		}
		m.moi, m.lu, m.livre, m.pieces = moi != 0, lu != 0, livre != 0, pieces != 0
		m.assocType, m.typeItem, m.actionGroupe = int(assocType), int(typeItem), int(action)
		l = append(l, m)
	}
	return l, rows.Err()
}

// page: the messages of a chat (reactions excluded), the most recent first,
// before the Apple date « avant » (0: the latest), n at most.
func (b *Base) page(ctx context.Context, chat int64, avant int64, n int) ([]*ligneMsg, error) {
	q := `SELECT ` + b.colonnesMsg() + joinsMsg + `
		WHERE j.chat_id = ? AND COALESCE(m.associated_message_type,0) = 0`
	args := []any{chat}
	if avant != 0 {
		q += ` AND j.message_date < ?`
		args = append(args, avant)
	}
	q += ` ORDER BY j.message_date DESC, m.ROWID DESC LIMIT ?`
	args = append(args, n)
	rows, err := b.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return scanMsgs(rows)
}

// derniers: the messages after ROWID « apres » (reactions included), oldest first.
func (b *Base) derniers(ctx context.Context, apres int64, n int) ([]*ligneMsg, error) {
	rows, err := b.db.QueryContext(ctx, `SELECT `+b.colonnesMsg()+joinsMsg+`
		WHERE m.ROWID > ? ORDER BY m.ROWID LIMIT ?`, apres, n)
	if err != nil {
		return nil, err
	}
	return scanMsgs(rows)
}

// parGuids: messages by guid.
func (b *Base) parGuids(ctx context.Context, guids []string) ([]*ligneMsg, error) {
	if len(guids) == 0 {
		return nil, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(guids)), ",")
	args := make([]any, len(guids))
	for i, g := range guids {
		args[i] = g
	}
	rows, err := b.db.QueryContext(ctx, `SELECT `+b.colonnesMsg()+joinsMsg+` WHERE m.guid IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	return scanMsgs(rows)
}

// parRowids: messages by ROWID.
func (b *Base) parRowids(ctx context.Context, ids []int64) ([]*ligneMsg, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	s := make([]string, len(ids))
	for i, id := range ids {
		s[i] = fmt.Sprint(id)
	}
	rows, err := b.db.QueryContext(ctx, `SELECT `+b.colonnesMsg()+joinsMsg+` WHERE m.ROWID IN (`+strings.Join(s, ",")+`)`)
	if err != nil {
		return nil, err
	}
	return scanMsgs(rows)
}

// reactions: the tapbacks of a chat since the Apple date « depuis », in order.
func (b *Base) reactions(ctx context.Context, chat int64, depuis int64) ([]*ligneMsg, error) {
	rows, err := b.db.QueryContext(ctx, `SELECT `+b.colonnesMsg()+joinsMsg+`
		WHERE j.chat_id = ? AND m.associated_message_type >= 2000 AND m.associated_message_type < 4000
		  AND m.date >= ? ORDER BY m.ROWID`, chat, depuis)
	if err != nil {
		return nil, err
	}
	return scanMsgs(rows)
}

// maxRowid: the last message's ROWID.
func (b *Base) maxRowid(ctx context.Context) (int64, error) {
	var n sql.NullInt64
	err := b.db.QueryRowContext(ctx, "SELECT MAX(ROWID) FROM message").Scan(&n)
	return n.Int64, err
}

// signatures: for the recent messages (ROWID > « apres »), what may change
// after the fact (delivered, read, edited, retracted).
func (b *Base) signatures(ctx context.Context, apres int64) (map[int64]string, error) {
	rows, err := b.db.QueryContext(ctx, `SELECT m.ROWID, COALESCE(m.date_delivered,0), COALESCE(m.date_read,0),
		COALESCE(m.is_read,0), COALESCE(m.error,0), COALESCE(`+b.col("date_edited", "NULL")+`,0),
		COALESCE(`+b.col("date_retracted", "NULL")+`,0), COALESCE(m.cache_has_attachments,0)
		FROM message m WHERE m.ROWID > ? AND COALESCE(m.associated_message_type,0) = 0`, apres)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	r := map[int64]string{}
	for rows.Next() {
		var id, a, b2, c, d, e, f, g int64
		if rows.Scan(&id, &a, &b2, &c, &d, &e, &f, &g) == nil {
			r[id] = fmt.Sprint(a, b2, c, d, e, f, g)
		}
	}
	return r, rows.Err()
}

// ---- Attachments ----

type lignePiece struct {
	message int64
	guid    string
	fichier string // path, often « ~/Library/Messages/Attachments/… »
	mime    string
	nom     string // transfer_name
	taille  int64
	uti     string
	cache   bool // hide_attachment
}

func (b *Base) pieces(ctx context.Context, messages []int64) (map[int64][]lignePiece, error) {
	r := map[int64][]lignePiece{}
	if len(messages) == 0 {
		return r, nil
	}
	s := make([]string, len(messages))
	for i, id := range messages {
		s[i] = fmt.Sprint(id)
	}
	rows, err := b.db.QueryContext(ctx, `
		SELECT j.message_id, COALESCE(a.guid,''), COALESCE(a.filename,''), COALESCE(a.mime_type,''),
		       COALESCE(a.transfer_name,''), COALESCE(a.total_bytes,0), COALESCE(a.uti,''),
		       COALESCE(a.hide_attachment,0)
		FROM message_attachment_join j JOIN attachment a ON a.ROWID = j.attachment_id
		WHERE j.message_id IN (`+strings.Join(s, ",")+`) ORDER BY j.message_id, a.ROWID`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p lignePiece
		var cache int64
		if rows.Scan(&p.message, &p.guid, &p.fichier, &p.mime, &p.nom, &p.taille, &p.uti, &cache) == nil {
			p.cache = cache != 0
			r[p.message] = append(r[p.message], p)
		}
	}
	return r, rows.Err()
}

// piece: one attachment by guid.
func (b *Base) piece(ctx context.Context, guid string) (*lignePiece, error) {
	var p lignePiece
	var cache int64
	err := b.db.QueryRowContext(ctx, `SELECT COALESCE(a.guid,''), COALESCE(a.filename,''), COALESCE(a.mime_type,''),
		COALESCE(a.transfer_name,''), COALESCE(a.total_bytes,0), COALESCE(a.uti,''), COALESCE(a.hide_attachment,0)
		FROM attachment a WHERE a.guid = ?`, guid).Scan(&p.guid, &p.fichier, &p.mime, &p.nom, &p.taille, &p.uti, &cache)
	if err != nil {
		return nil, err
	}
	p.cache = cache != 0
	return &p, nil
}

// ---- Search ----

// chercher: the messages whose text (or decoded attributedBody) contains
// the folded query, the most recent first.
func (b *Base) chercher(ctx context.Context, motif string, n int) ([]*ligneMsg, error) {
	rows, err := b.db.QueryContext(ctx, `SELECT `+b.colonnesMsg()+joinsMsg+`
		WHERE COALESCE(m.associated_message_type,0) = 0 AND COALESCE(m.item_type,0) = 0
		  AND jasette_plier(jasette_texte(m.text, m.attributedBody)) LIKE ? ESCAPE '\'
		ORDER BY m.date DESC LIMIT ?`, motif, n)
	if err != nil {
		return nil, err
	}
	return scanMsgs(rows)
}
