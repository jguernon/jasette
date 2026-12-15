package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// Discord preloads less than the other services (anti « self-bot »).
func TestPrechargeDiscord(t *testing.T) {
	items := []map[string]any{}
	for i := 0; i < 40; i++ {
		items = append(items, map[string]any{"id": fmt.Sprint(1000 + i), "time": 1000 + i})
	}
	liste, _ := json.Marshal(map[string]any{"ev": "conversations", "items": items})
	c := &Cache{svc: "discord", listes: map[string]json.RawMessage{"inbox": liste}, convs: map[string]*convCache{}}
	marquees := []string{"1000", "1001", "1002", "1003", "1004", "1005", "1006", "1007", "1008", "1009"}

	nombre, compte, total, pause := reglagesPrecharge("discord")
	if compte > 30 || pause < 2e9 {
		t.Fatalf("réglages de Discord : %d messages, pause %v", compte, pause)
	}
	if r := c.candidats(marquees, nombre, total); len(r) != total || r[0].conv != "1039" {
		t.Fatalf("Discord : %d candidats (%v)", len(r), r)
	}
	n, _, tot, _ := reglagesPrecharge("google")
	if r := c.candidats(marquees, n, tot); len(r) != 40 {
		t.Fatalf("Google : %d candidats", len(r))
	}
}

// A large space (§5.13) is never preloaded, even if marked.
func TestPrechargeSansGrands(t *testing.T) {
	liste, _ := json.Marshal(map[string]any{"ev": "conversations", "items": []map[string]any{
		{"id": "1", "time": 10}, {"id": "g5:11", "time": 20, "large": true}, {"id": "g5:12", "time": 5, "large": true},
	}})
	c := &Cache{svc: "discord", listes: map[string]json.RawMessage{"inbox": liste}, convs: map[string]*convCache{}}
	r := c.candidats([]string{"g5:12"}, 8, 15)
	if len(r) != 1 || r[0].conv != "1" {
		t.Fatalf("candidats : %v", r)
	}
}

// Reddit: optional service, prefix « r: », cautious preloading like Discord.
func TestServiceReddit(t *testing.T) {
	if prefixeService["reddit"] != "r:" {
		t.Fatalf("préfixe de Reddit : %q", prefixeService["reddit"])
	}
	if svc, id := svcDeId("r:!abc:reddit.com"); svc != "reddit" || id != "!abc:reddit.com" {
		t.Fatalf("svcDeId : %s %s", svc, id)
	}
	if f, ok := pontsFacultatifs["reddit"]; !ok || f.bin != "jasette-reddit" || f.dossier != "reddit" {
		t.Fatalf("pont facultatif : %+v", f)
	}
	if !contient(ordreServices, "reddit") {
		t.Fatalf("ordre : %v", ordreServices)
	}
	_, compte, total, pause := reglagesPrecharge("reddit")
	if compte > 30 || total == 0 || pause < 2e9 {
		t.Fatalf("préchargement de Reddit : %d, %d, %v", compte, total, pause)
	}
	if ids := idsDuService([]string{"r:!a:reddit.com", "d:1", "123"}, "google"); len(ids) != 1 || ids[0] != "123" {
		t.Fatalf("idsDuService : %v", ids)
	}
}

// LinkedIn: optional service, prefix « l: », even more cautious preloading.
func TestServiceLinkedIn(t *testing.T) {
	if prefixeService["linkedin"] != "l:" {
		t.Fatalf("préfixe de LinkedIn : %q", prefixeService["linkedin"])
	}
	if svc, id := svcDeId("l:2-ZDhk+/ab=="); svc != "linkedin" || id != "2-ZDhk+/ab==" {
		t.Fatalf("svcDeId : %s %s", svc, id)
	}
	if f, ok := pontsFacultatifs["linkedin"]; !ok || f.bin != "jasette-linkedin" || f.variable != "JASETTE_LINKEDIN" || f.dossier != "linkedin" {
		t.Fatalf("pont facultatif : %+v", f)
	}
	if i := slices.Index(ordreServices, "linkedin"); i < 0 || ordreServices[i+1] != "slack" {
		t.Fatalf("ordre : %v", ordreServices)
	}
	nombre, compte, total, pause := reglagesPrecharge("linkedin")
	if nombre > 5 || compte > 20 || total > 10 || pause < 5e9 {
		t.Fatalf("préchargement de LinkedIn : %d, %d, %d, %v", nombre, compte, total, pause)
	}
}

// TikTok (experimental): optional service, prefix « o: », as cautious as LinkedIn.
func TestServiceTikTok(t *testing.T) {
	if svc, id := svcDeId("o:0:1:111:222"); prefixeService["tiktok"] != "o:" || svc != "tiktok" || id != "0:1:111:222" {
		t.Fatalf("préfixe : %q, svcDeId : %s %s", prefixeService["tiktok"], svc, id)
	}
	if f, ok := pontsFacultatifs["tiktok"]; !ok || f.bin != "jasette-tiktok" || f.variable != "JASETTE_TIKTOK" || f.dossier != "tiktok" {
		t.Fatalf("pont facultatif : %+v", f)
	}
	if !slices.Contains(strings.Split(servicesParDefaut(), ","), "tiktok") || nomService("tiktok") != "TikTok" {
		t.Fatalf("services par défaut : %v", servicesParDefaut())
	}
	t.Setenv("JASETTE_DATA", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	if _, err := nouveauPont(&Serveur{}, "tiktok", t.TempDir()); err != errAbsent {
		t.Fatalf("sans binaire : %v", err)
	}
	nombre, compte, total, pause := reglagesPrecharge("tiktok")
	if nombre > 5 || compte > 20 || total > 10 || pause < 5e9 {
		t.Fatalf("préchargement : %d, %d, %d, %v", nombre, compte, total, pause)
	}
}

// iMessage: optional service, prefix « a: », macOS only, never served by
// default (only when named in --services).
func TestServiceIMessage(t *testing.T) {
	if prefixeService["imessage"] != "a:" {
		t.Fatalf("préfixe d'iMessage : %q", prefixeService["imessage"])
	}
	if svc, id := svcDeId("a:iMessage;-;+15145550000"); svc != "imessage" || id != "iMessage;-;+15145550000" {
		t.Fatalf("svcDeId : %s %s", svc, id)
	}
	if f, ok := pontsFacultatifs["imessage"]; !ok || f.bin != "jasette-imessage" || f.variable != "JASETTE_IMESSAGE" || f.dossier != "imessage" {
		t.Fatalf("pont facultatif : %+v", f)
	}
	// iMessage last of the messaging services, then Claude (claude.go).
	if ordreServices[len(ordreServices)-2] != "imessage" || ordreServices[len(ordreServices)-1] != "claude" {
		t.Fatalf("ordre : %v", ordreServices)
	}
	defaut := strings.Split(servicesParDefaut(), ",")
	if slices.Contains(defaut, "imessage") || !slices.Contains(defaut, "linkedin") || len(defaut) != len(ordreServices)-1 {
		t.Fatalf("services par défaut : %v", defaut)
	}
	// « defaut,imessage » (the macOS app's LaunchAgent): everything, iMessage too, once each.
	tous := listeServices(" defaut, imessage,,google ")
	if len(tous) != len(ordreServices) || tous[len(tous)-1] != "imessage" || !slices.Contains(tous, "claude") {
		t.Fatalf("defaut,imessage : %v", tous)
	}
	if l := listeServices("imessage"); len(l) != 1 || l[0] != "imessage" {
		t.Fatalf("imessage : %v", l)
	}
	if runtime.GOOS != "darwin" {
		t.Setenv("JASETTE_DATA", t.TempDir())
		if _, err := nouveauPont(&Serveur{}, "imessage", ""); !errors.Is(err, errPlateforme) {
			t.Fatalf("hors macOS : %v", err)
		}
	}
}
