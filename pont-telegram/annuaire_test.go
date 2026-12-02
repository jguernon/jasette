package main

import (
	"testing"

	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

func TestCibleSalon(t *testing.T) {
	cas := []struct {
		brut  string
		genre int
		val   string
	}{
		{"@golang", cibleNom, "golang"},
		{"golang", cibleNom, "golang"},
		{"  t.me/golang  ", cibleNom, "golang"},
		{"https://t.me/golang", cibleNom, "golang"},
		{"http://www.t.me/golang/", cibleNom, "golang"},
		{"https://t.me/golang/1234?single", cibleNom, "golang"},
		{"https://telegram.me/golang", cibleNom, "golang"},
		{"https://t.me/s/golang", cibleNom, "golang"},
		{"tg://resolve?domain=golang", cibleNom, "golang"},
		{"https://t.me/+AbCdEf_123-x", cibleInvite, "AbCdEf_123-x"},
		{"t.me/joinchat/AbCdEf", cibleInvite, "AbCdEf"},
		{"https://t.me/joinchat/AbCdEf?x=1", cibleInvite, "AbCdEf"},
		{"tg://join?invite=AbCdEf", cibleInvite, "AbCdEf"},
		{"c12345", cibleCle, "c12345"},
		{"", cibleInconnue, ""},
		{"abc", cibleInconnue, ""},
		{"deux mots", cibleInconnue, ""},
		{"https://t.me/", cibleInconnue, ""},
		{"https://example.org/golang", cibleInconnue, ""},
		{"1golang", cibleInconnue, ""},
	}
	for _, c := range cas {
		g, v := cibleSalon(c.brut)
		if g != c.genre || v != c.val {
			t.Errorf("cibleSalon(%q) = %d %q, attendu %d %q", c.brut, g, v, c.genre, c.val)
		}
	}
}

func TestItemsRecherche(t *testing.T) {
	res := &tg.ContactsFound{
		MyResults: []tg.PeerClass{&tg.PeerChannel{ChannelID: 1}},
		Results: []tg.PeerClass{
			&tg.PeerChannel{ChannelID: 1}, &tg.PeerChannel{ChannelID: 2},
			&tg.PeerUser{UserID: 9}, &tg.PeerChannel{ChannelID: 3},
		},
		Chats: []tg.ChatClass{
			&tg.Channel{ID: 1, Title: "Go FR", Username: "gofr", Megagroup: true, ParticipantsCount: 42},
			&tg.Channel{ID: 2, Title: "Go News", Broadcast: true, Left: true, Usernames: []tg.Username{{Username: "gonews", Active: true}}, JoinRequest: true},
			// Left and without a username: not public, skipped.
			&tg.Channel{ID: 3, Title: "Privé", Left: true},
		},
	}
	items := itemsRecherche(res, 50)
	if len(items) != 2 {
		t.Fatalf("%d résultats : %v", len(items), items)
	}
	a, b := items[0], items[1]
	if a["id"] != "c1" || a["joined"] != true || a["kind"] != "supergroup" || a["members"] != 42 || a["alias"] != "@gofr" {
		t.Errorf("premier : %v", a)
	}
	if b["id"] != "c2" || b["joined"] != false || b["kind"] != "channel" || b["members"] != -1 || b["alias"] != "@gonews" || b["invite_only"] != true {
		t.Errorf("second : %v", b)
	}
	if l := itemsRecherche(res, 1); len(l) != 1 {
		t.Errorf("limite : %d", len(l))
	}
}

func TestCodeErreurSalon(t *testing.T) {
	code, texte, attente := codeErreurSalon(tgerr.New(420, "FLOOD_WAIT_17"), "x")
	if code != "limite" || attente != 17 || texte != "Telegram demande d'attendre 17 s." {
		t.Errorf("flood : %s %q %d", code, texte, attente)
	}
	for err, attendu := range map[string]string{
		"INVITE_REQUEST_SENT":   "demande_envoyee",
		"INVITE_HASH_EXPIRED":   "lien_invalide",
		"USERNAME_NOT_OCCUPIED": "introuvable",
		"CHANNEL_PRIVATE":       "sur_invitation",
		"CHANNELS_TOO_MUCH":     "limite",
		"SOMETHING_ELSE":        "refuse",
	} {
		if c, _, _ := codeErreurSalon(tgerr.New(400, err), "x"); c != attendu {
			t.Errorf("%s → %s, attendu %s", err, c, attendu)
		}
	}
}
