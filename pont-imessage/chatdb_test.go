package main

// chat.db reading, on a small synthetic database with Messages' schema
// (the columns the bridge reads). No real message ever.

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
)

func TestMain(m *testing.M) {
	log = zerolog.Nop()
	os.Exit(m.Run())
}

const schemaEssai = `
CREATE TABLE handle (ROWID INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL, service TEXT);
CREATE TABLE chat (ROWID INTEGER PRIMARY KEY AUTOINCREMENT, guid TEXT UNIQUE NOT NULL, style INTEGER,
	chat_identifier TEXT, service_name TEXT, display_name TEXT, is_archived INTEGER DEFAULT 0);
CREATE TABLE message (ROWID INTEGER PRIMARY KEY AUTOINCREMENT, guid TEXT UNIQUE NOT NULL, text TEXT,
	attributedBody BLOB, handle_id INTEGER DEFAULT 0, service TEXT, date INTEGER, date_read INTEGER,
	date_delivered INTEGER, is_from_me INTEGER DEFAULT 0, is_read INTEGER DEFAULT 0, is_delivered INTEGER DEFAULT 0,
	error INTEGER DEFAULT 0, cache_has_attachments INTEGER DEFAULT 0, associated_message_guid TEXT,
	associated_message_type INTEGER DEFAULT 0, associated_message_emoji TEXT, item_type INTEGER DEFAULT 0,
	group_action_type INTEGER DEFAULT 0, group_title TEXT, other_handle INTEGER DEFAULT 0,
	date_edited INTEGER DEFAULT 0, date_retracted INTEGER DEFAULT 0);
CREATE TABLE chat_message_join (chat_id INTEGER, message_id INTEGER, message_date INTEGER DEFAULT 0, PRIMARY KEY (chat_id, message_id));
CREATE TABLE chat_handle_join (chat_id INTEGER, handle_id INTEGER);
CREATE TABLE attachment (ROWID INTEGER PRIMARY KEY AUTOINCREMENT, guid TEXT UNIQUE NOT NULL, filename TEXT,
	mime_type TEXT, transfer_name TEXT, total_bytes INTEGER DEFAULT 0, uti TEXT, hide_attachment INTEGER DEFAULT 0);
CREATE TABLE message_attachment_join (message_id INTEGER, attachment_id INTEGER);
`

// baseEssai: two chats (one-to-one, group), a few messages, a tapback, an
// attachment, a message only in attributedBody.
func baseEssai(t *testing.T) string {
	t.Helper()
	chemin := filepath.Join(t.TempDir(), "chat.db")
	db, err := sql.Open("sqlite", chemin+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d := func(s int64) int64 { return s * 1e9 } // Apple nanoseconds
	ex := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s : %v", q, err)
		}
	}
	ex(schemaEssai)
	ex(`INSERT INTO handle (id, service) VALUES ('+15145550001','iMessage'), ('ami@example.com','iMessage'), ('+15145550002','iMessage')`)
	ex(`INSERT INTO chat (guid, style, chat_identifier, service_name, display_name) VALUES
		('iMessage;-;+15145550001', 45, '+15145550001', 'iMessage', ''),
		('iMessage;+;chat42', 43, 'chat42', 'iMessage', 'Équipe essai')`)
	ex(`INSERT INTO chat_handle_join VALUES (1,1), (2,2), (2,3)`)
	msgs := []struct {
		guid, texte string
		corps       []byte
		handle      int
		moi         int
		date        int64
		chat        int
		assocGuid   string
		assocType   int
		pieces      int
		lu          int
	}{
		{"M1", "Bonjour", nil, 1, 0, d(1000), 1, "", 0, 0, 1},
		{"M2", "", corpsSynthetique("Réponse décodée", "NSString"), 0, 1, d(1010), 1, "", 0, 0, 1},
		{"M3", "￼", nil, 1, 0, d(1020), 1, "", 0, 1, 0},
		{"R1", "", nil, 0, 1, d(1030), 1, "p:0/M1", 2001, 0, 1},
		{"G1", "Salut le groupe", nil, 2, 0, d(900), 2, "", 0, 0, 1},
	}
	for _, m := range msgs {
		ex(`INSERT INTO message (guid, text, attributedBody, handle_id, is_from_me, date, associated_message_guid,
			associated_message_type, cache_has_attachments, is_read, service) VALUES (?,?,?,?,?,?,?,?,?,?, 'iMessage')`,
			m.guid, m.texte, m.corps, m.handle, m.moi, m.date, m.assocGuid, m.assocType, m.pieces, m.lu)
		ex(`INSERT INTO chat_message_join (chat_id, message_id, message_date) VALUES (?, (SELECT ROWID FROM message WHERE guid = ?), ?)`, m.chat, m.guid, m.date)
	}
	ex(`INSERT INTO attachment (guid, filename, mime_type, transfer_name, total_bytes) VALUES ('A1', '~/Library/Messages/Attachments/x/IMG_0001.HEIC', 'image/heic', 'IMG_0001.HEIC', 1234)`)
	ex(`INSERT INTO message_attachment_join VALUES (3, 1)`)
	return chemin
}

func TestChatDB(t *testing.T) {
	chemin := baseEssai(t)
	ctx := context.Background()
	b, err := ouvrirBase(ctx, chemin)
	if err != nil {
		t.Fatal(err)
	}
	defer b.fermer()

	// Read-only: no write may pass.
	if _, err := b.db.ExecContext(ctx, "DELETE FROM message"); err == nil {
		t.Fatal("écriture acceptée sur chat.db")
	}

	chats, err := b.chats(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(chats) != 2 || chats[0].guid != "iMessage;-;+15145550001" || chats[1].groupe() == false || len(chats[1].handles) != 2 {
		t.Fatalf("chats : %+v", chats)
	}
	p := newPont(ctx, chemin)
	p.base = b
	p.contacts = &Contacts{noms: map[string]string{cleHandle("+1 514 555 0001"): "Contact Essai"}, brut: map[string]string{}}
	for _, c := range chats {
		p.noterChat(c)
	}

	nl, err := b.nonLus(ctx, 0)
	if err != nil || nl[1] != 1 || nl[2] != 0 {
		t.Fatalf("non lus : %v %v", nl, err)
	}
	conv := p.convDe(ctx, b, chats[0], nl)
	if conv.Name != "Contact Essai" || conv.Preview != "📷 Photo" || !conv.Unread || conv.Group || conv.Number != "+15145550001" {
		t.Errorf("conversation : %+v", conv)
	}
	if g := p.convDe(ctx, b, chats[1], nl); g.Name != "Équipe essai" || !g.Group || len(g.Members) != 2 {
		t.Errorf("groupe : %+v", g)
	}

	lignes, err := b.page(ctx, chats[0].rowid, 0, 10)
	if err != nil || len(lignes) != 3 {
		t.Fatalf("page : %d %v", len(lignes), err)
	}
	// Newest first, tapbacks excluded.
	if lignes[0].guid != "M3" || lignes[2].guid != "M1" {
		t.Errorf("ordre : %s…%s", lignes[0].guid, lignes[2].guid)
	}
	reacts, err := b.reactions(ctx, chats[0].rowid, lignes[2].date)
	if err != nil || len(reacts) != 1 {
		t.Fatalf("réactions : %d %v", len(reacts), err)
	}
	items := p.convertir(ctx, b, chats[0], []*ligneMsg{lignes[2], lignes[1], lignes[0]}, reacts)
	if len(items) != 3 {
		t.Fatalf("messages : %d", len(items))
	}
	if items[0].Text != "Bonjour" || items[0].Sender != "Contact Essai" || len(items[0].Reactions) != 1 || items[0].Reactions[0].Emoji != "👍" || !items[0].Reactions[0].FromMe {
		t.Errorf("M1 : %+v", items[0])
	}
	if items[1].Text != "Réponse décodée" || !items[1].FromMe || items[1].Status != "OUTGOING_COMPLETE" {
		t.Errorf("M2 : %+v", items[1])
	}
	if len(items[2].Attachments) != 1 || items[2].Attachments[0].Mime != "image/jpeg" || items[2].Attachments[0].Name != "IMG_0001.jpg" || items[2].Text != "" {
		t.Errorf("M3 : %+v", items[2])
	}
	// Paging: before M2's date, only M1.
	avant, err := b.page(ctx, chats[0].rowid, lignes[1].date, 10)
	if err != nil || len(avant) != 1 || avant[0].guid != "M1" {
		t.Errorf("page précédente : %d %v", len(avant), err)
	}

	// News: everything after ROWID 2.
	l, err := b.derniers(ctx, 2, 10)
	if err != nil || len(l) != 3 || l[0].guid != "M3" {
		t.Errorf("derniers : %d %v", len(l), err)
	}
	if m, err := b.maxRowid(ctx); err != nil || m != 5 {
		t.Errorf("maxRowid : %d %v", m, err)
	}

	// Search: folded, also in attributedBody.
	r, err := b.chercher(ctx, motifLike(plier("DECODEE")), 10)
	if err != nil || len(r) != 1 || r[0].guid != "M2" {
		t.Errorf("recherche : %d %v", len(r), err)
	}
	pc, err := b.piece(ctx, "A1")
	if err != nil || pc.taille != 1234 {
		t.Errorf("pièce : %+v %v", pc, err)
	}
}

func TestPrendreEnvoi(t *testing.T) {
	p := newPont(context.Background(), "")
	p.attentes = []attenteEnvoi{{chat: "iMessage;-;+15145550001", texte: "allo", tmp: "t1"}}
	// The real chat may have another guid prefix (any;-;) for the same person.
	if got := p.prendreEnvoi("any;-;+15145550001", "allo", false); got != "t1" {
		t.Errorf("tmp : %q", got)
	}
	if got := p.prendreEnvoi("any;-;+15145550001", "allo", false); got != "" {
		t.Errorf("pris deux fois : %q", got)
	}
}

func TestSansAcces(t *testing.T) {
	_, err := os.Open(filepath.Join(t.TempDir(), "absent"))
	if sansAcces(err) {
		t.Error("absent n'est pas un refus")
	}
	if !sansAcces(os.ErrPermission) {
		t.Error("ErrPermission")
	}
}
