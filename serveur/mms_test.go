package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMMSAllerRetour(t *testing.T) {
	s, pc := serveurEssai(t)
	s.depots = t.TempDir()
	tel := nouveauClient(s, nil, "test", "phone", "")
	tiers := nouveauClient(s, nil, "autre", "other", "")
	s.clients[tel] = struct{}{}
	s.clients[tiers] = struct{}{}
	tel.telephoneSMS([]byte(`{"ev":"start","mms":true}`))
	lireSMS(t, tel, "active")
	lireSMS(t, tel, "conversations")
	s.rejouer(pc, "sms")
	lireSMS(t, pc, "ready")
	path := filepath.Join(s.depots, "photo.jpg")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := []byte(`{"cmd":"send_media","path":"` + path + `","mime":"image/jpeg","conv":"` + filTestSMS + `","tmp_id":"jasette_11111_22"}`)
	pc.commandeSMS(cmd)
	lireSMS(t, pc, `"ok":false`)
	lireSMS(t, pc, "refus")
	if len(tel.evs) != 0 || tel.lectureMMS(path) {
		t.Fatal("dépôt absent")
	}
	noterMMS(&pc.deposesMMS, path, 4)
	pc.commandeSMS(cmd)
	lireSMS(t, tel, "send_media")
	if !tel.lectureMMS(path) || tiers.lectureMMS(path) {
		t.Fatal("droits de lecture téléphone")
	}
	tel.telephoneSMS([]byte(`{"ev":"sent","tmp_id":"jasette_11111_22","ok":true}`))
	lireSMS(t, pc, `"ok":true`)
	id := filTestSMS + ".12.42"
	tel.telephoneSMS([]byte(`{"ev":"message","item":{"id":"mms.12","conv":"` + filTestSMS + `","attachments":[{"mime":"video/mp4","media_id":"` + id + `","name":"test.mp4"}]}}`))
	lireSMS(t, pc, "video/mp4")
	pc.commandeSMS([]byte(`{"cmd":"download","media_id":"` + id + `"}`))
	lireSMS(t, tel, "download")
	noterMMS(&tel.deposesMMS, path, 4)
	tel.telephoneSMS([]byte(`{"ev":"media","media_id":"` + id + `","path":"` + path + `"}`))
	lireSMS(t, pc, path)
	if !pc.lectureMMS(path) || tiers.lectureMMS(path) || len(tiers.evs) != 0 {
		t.Fatal("droits de lecture client")
	}
}
