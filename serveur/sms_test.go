package main

import (
	"encoding/json"
	"strings"
	"testing"
)

const filTestSMS = "sms-42.123456781234567812345678"

func lireSMS(t *testing.T, c *Client, attendu string) string {
	t.Helper()
	select {
	case b := <-c.evs:
		if !json.Valid(b) || !strings.Contains(string(b), attendu) {
			t.Fatalf("attendu %q, reçu %s", attendu, b)
		}
		return string(b)
	default:
		t.Fatalf("pas de trame %s", attendu)
		return ""
	}
}

func TestRelaisSMS(t *testing.T) {
	s, pc := serveurEssai(t)
	tel := nouveauClient(s, nil, "test", "phone", "")
	tiers := nouveauClient(s, nil, "autre", "other", "")
	s.clients[tel] = struct{}{}
	s.clients[tiers] = struct{}{}
	pc.trame([]byte(`{"rejouer":"sms"}`))
	lireSMS(t, pc, "phone_offline")
	start := []byte(`{"sms_phone":{"ev":"start"}}`)
	tel.trame(start)
	lireSMS(t, tel, "active")
	lireSMS(t, tel, "conversations")
	lireSMS(t, pc, "ready")
	tiers.trame(start)
	lireSMS(t, tiers, "busy")
	tiers.trame([]byte(`{"sms_phone":{"ev":"stop"}}`))
	if s.sms.tel != tel {
		t.Fatal("un autre téléphone a repris le relais")
	}
	event := []byte(`{"sms_phone":{"ev":"message","item":{"id":"sms.99","conv":"` + filTestSMS + `","text":"bonjour","path":"interdit","attachments":[{"path":"interdit"}]}}}`)
	tiers.trame(event)
	if len(pc.evs) != 0 {
		t.Fatal("événement hors session")
	}
	tel.trame(event)
	if strings.Contains(lireSMS(t, pc, "bonjour"), "interdit") || len(tiers.evs) > 0 {
		t.Fatal("diffusion inattendue")
	}
	pc.trame([]byte(`{"svc":"sms","cmd":{"cmd":"delete","conv":"` + filTestSMS + `"}}`))
	if len(tel.evs) != 0 {
		t.Fatal("suppression distante")
	}
	cmd := []byte(`{"svc":"sms","cmd":{"cmd":"send","conv":"` + filTestSMS + `","text":"réponse","tmp_id":"jasette_12345678_1","path":"interdit"}}`)
	pc.trame(cmd)
	pc.trame(cmd)
	if strings.Contains(lireSMS(t, tel, "réponse"), "interdit") || len(tel.evs) > 0 {
		t.Fatal("commande inattendue ou doublon")
	}
	tel.trame([]byte(`{"sms_phone":{"ev":"sent","tmp_id":"jasette_12345678_1","ok":true}}`))
	lireSMS(t, pc, `"ok":true`)
	if len(s.sms.attentes) != 0 {
		t.Fatal("confirmation perdue")
	}
	s.desinscrire(tel)
	lireSMS(t, pc, "phone_offline")
	pc.trame(cmd)
	lireSMS(t, pc, `"ok":false`)
	lireSMS(t, pc, "hors ligne")
	if len(tel.evs) != 0 || len(s.sms.attentes) != 0 {
		t.Fatal("envoi conservé hors ligne")
	}
}

func TestReconnexionSMS(t *testing.T) {
	s, pc := serveurEssai(t)
	a := nouveauClient(s, nil, "tel", "same", "")
	b := nouveauClient(s, nil, "tel", "same", "")
	s.clients[a] = struct{}{}
	s.clients[b] = struct{}{}
	a.telephoneSMS([]byte(`{"ev":"start"}`))
	b.telephoneSMS([]byte(`{"ev":"start"}`))
	s.desinscrire(a)
	if s.sms.tel != b {
		t.Fatal("reconnexion perdue")
	}
	b.telephoneSMS([]byte(`{"ev":"conversations","items":[{"id":"` + filTestSMS + `","name":"Essai"}]}`))
	s.rejouer(pc, "sms")
	lireSMS(t, pc, "ready")
	lireSMS(t, pc, "Essai")
	b.telephoneSMS([]byte(`{"ev":"stop"}`))
	lireSMS(t, pc, "unpaired")
	if s.sms.tel != nil || s.sms.liste != nil {
		t.Fatal("session encore active")
	}
}
