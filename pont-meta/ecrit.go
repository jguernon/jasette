package main

// "Typing" in encrypted threads (PROTOCOLE.md, §5.11).
//
// Messenger's encrypted threads go through WhatsApp's infrastructure
// (whatsmeow): like WhatsApp, it only forwards "typing" notices
// (ChatPresence) to a device that has declared itself **available**. The bridge
// does as mautrix-meta (HandleMatrixViewingChat): it declares itself
// available when the user opens an encrypted thread (`messages` command
// for the most recent page, or `read`, `send`), and becomes unavailable again
// after ecritFenetre with no new action. Nothing is sent:
//   - if the « Afficher qui est en ligne et qui écrit » setting is off;
//   - for a command issued by the server itself (preloading, MCP:
//     `auto` field);
//   - for a non-encrypted thread (lightspeed pushes LSUpdateTypingIndicator
//     without asking for anything).
// The bridge never sends its own "typing" notice (SendChatPresence).

import (
	"context"
	"time"

	waTypes "go.mau.fi/whatsmeow/types"
)

// How long to stay available after the last action in an encrypted thread.
const ecritFenetre = 5 * time.Minute

// waPresence: declares the encrypted device available or not.
func (p *Pont) waPresence(pr waTypes.Presence) error {
	if p.waPresenceTest != nil {
		return p.waPresenceTest(pr)
	}
	wa := p.waClient()
	if wa == nil {
		return nil
	}
	ctx, annule := context.WithTimeout(p.ctx, 15*time.Second)
	defer annule()
	return wa.SendPresence(ctx, pr)
}

// vueChiffree: the user is looking at (or acting in) thread `conv`.
func (p *Pont) vueChiffree(conv string, auto bool) {
	if auto || conv == "" {
		return
	}
	p.mu.Lock()
	c := p.convs[conv]
	if !p.presenceOn || c == nil || !c.Type.IsWhatsApp() {
		p.mu.Unlock()
		return
	}
	p.e2eeVue = time.Now()
	envoyer := !p.e2eeDispo && p.e2eeReady.IsSet()
	if envoyer {
		p.e2eeDispo = true
	}
	p.mu.Unlock()
	if envoyer {
		p.dispoChiffree(true)
	}
}

// dispoChiffree sends the presence and logs it.
func (p *Pont) dispoChiffree(on bool) {
	pr, quoi := waTypes.PresenceUnavailable, "indisponible"
	if on {
		pr, quoi = waTypes.PresenceAvailable, "disponible (fil chiffré ouvert)"
	}
	if err := p.waPresence(pr); err != nil {
		log.Warn().Err(err).Msg("présence chiffrée")
		if on {
			p.mu.Lock()
			p.e2eeDispo = false
			p.mu.Unlock()
		}
		return
	}
	log.Info().Msg("canal chiffré : " + quoi)
}

// ecritExpire: listLoop; no action since ecritFenetre, or setting
// off: unavailable.
func (p *Pont) ecritExpire() {
	p.mu.Lock()
	fin := p.e2eeDispo && (!p.presenceOn || time.Since(p.e2eeVue) > ecritFenetre)
	if fin {
		p.e2eeDispo = false
	}
	pret := p.e2eeReady.IsSet()
	p.mu.Unlock()
	if fin && pret {
		p.dispoChiffree(false)
	}
}

// ecritConnecte: the encrypted channel just (re)connected; a fresh
// connection is unavailable. Availability is restored if the user
// was still in an encrypted thread.
func (p *Pont) ecritConnecte() {
	p.mu.Lock()
	envoyer := p.presenceOn && !p.e2eeVue.IsZero() && time.Since(p.e2eeVue) <= ecritFenetre
	p.e2eeDispo = envoyer
	p.mu.Unlock()
	if envoyer {
		p.dispoChiffree(true)
	}
}

// ecritRecu: diagnostic trace, once per kind ("encrypted" or
// "not encrypted") since launch; no content or identifier.
func (p *Pont) ecritRecu(chiffre bool) {
	p.mu.Lock()
	vu := &p.ecritVuFB
	sorte := "non chiffré"
	if chiffre {
		vu, sorte = &p.ecritVuE2EE, "chiffré"
	}
	premier := !*vu
	*vu = true
	p.mu.Unlock()
	if premier {
		log.Info().Str("fil", sorte).Msg("premier « en train d'écrire » Messenger reçu")
	}
}
