package main

// Login: by QR code (Discord's "remote auth", like
// mautrix-discord) or by a token pasted by hand.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bwmarrin/discordgo"
)

// At most this many QR codes in a row (each lives about two minutes).
const maxQR = 3

// cancelPairing stops a QR login in progress; true if there was one.
func (p *Pont) cancelPairing() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pairing == nil {
		return false
	}
	p.pairing()
	p.pairing = nil
	return true
}

// pairQR: a QR code to scan in the phone's Discord app
// (Settings → Scan QR Code). The phone then asks to
// confirm; Discord then returns the new session's token, encrypted
// for us alone (RSA key generated for the occasion).
func (p *Pont) pairQR() {
	p.cancelPairing()
	p.mu.Lock()
	if p.me != nil && p.sess != nil {
		p.mu.Unlock()
		emitErr("pair", errors.New("Discord est déjà connecté"))
		return
	}
	ctx, annule := context.WithCancel(p.ctx)
	p.pairing = annule
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		if ctx.Err() == nil && p.pairing != nil {
			p.pairing = nil
		}
		p.mu.Unlock()
		annule()
	}()
	emitState("pairing")
	for essai := 0; essai < maxQR; essai++ {
		token, err := p.oneQR(ctx)
		if ctx.Err() != nil {
			return
		}
		if err == nil && token != "" {
			p.finishLogin(ctx, token, "pair")
			return
		}
		if err != nil && !errors.Is(err, errQRExpired) {
			log.Warn().Err(err).Msg("connexion par QR")
			emitErr("pair", fmt.Errorf("Discord : %w", err))
			emitState("unpaired")
			return
		}
	}
	emitErr("pair", errors.New("le code QR a expiré : recommencez"))
	emitState("unpaired")
}

var errQRExpired = errors.New("code QR expiré")

func (p *Pont) oneQR(ctx context.Context) (string, error) {
	user, err := remoteAuth(ctx, func(code string) {
		emit("qr", map[string]any{"code": code, "data": code})
	}, func(u qrUser) {
		log.Info().Msg("code QR scanné : en attente de la confirmation sur le téléphone")
		emit("qr_scanned", map[string]any{"name": u.Username})
	})
	if err != nil {
		return "", err
	}
	if user.Token == "" {
		return "", errQRExpired
	}
	return user.Token, nil
}

// loginToken: the token pasted by hand (Settings > Accounts > Discord).
func (p *Pont) loginToken(raw string) {
	p.cancelPairing()
	token, err := cleanToken(raw)
	if err != nil {
		emitErr("login", err)
		emitState("unpaired")
		return
	}
	p.mu.Lock()
	connected := p.me != nil && p.sess != nil
	p.mu.Unlock()
	if connected {
		emitErr("login", errors.New("Discord est déjà connecté"))
		return
	}
	emitState("pairing")
	p.finishLogin(p.ctx, token, "login")
}

// finishLogin opens the session with the new token; READY will report paired,
// account and ready (onReady). No READY after one minute: failure.
// This refusal happens during session opening, after remote authentication.
func erreurConnexionDiscord(err error, qr bool) error {
	var re *discordgo.RESTError
	if errors.As(err, &re) && re.Message != nil && re.Message.Code == 40333 {
		detail := "Cloudflare bloque la connexion du pont à Discord (40333). Réessayez plus tard."
		if qr {
			detail = "Code QR confirmé. " + detail + " La session n’a pas été enregistrée."
		}
		return errors.New(detail)
	}
	return fmt.Errorf("Connexion refusée : %s", errorText(err))
}

func (p *Pont) finishLogin(ctx context.Context, token, where string) {
	emitState("connecting")
	if err := p.connect(token, true); err != nil {
		log.Warn().Err(err).Msg("connexion")
		p.mu.Lock()
		p.login = false
		p.mu.Unlock()
		emitErr(where, erreurConnexionDiscord(err, where == "pair"))
		emitState("unpaired")
		return
	}
	deadline := time.After(60 * time.Second)
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
			p.mu.Lock()
			done := p.me != nil || !p.login
			p.mu.Unlock()
			if done {
				return
			}
		case <-deadline:
			p.mu.Lock()
			waiting := p.login && p.me == nil
			sess := p.sess
			if waiting {
				p.login = false
				p.sess = nil
				p.gen++
			}
			p.mu.Unlock()
			if waiting {
				if sess != nil {
					_ = sess.Close()
				}
				emitErr(where, errors.New("Discord ne répond pas : réessayez"))
				emitState("unpaired")
			}
			return
		case <-ctx.Done():
			return
		}
	}
}
