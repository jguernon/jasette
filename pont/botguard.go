package main

// Pairing by Google account: Google may now ask for a BotGuard token
// (« attestation required », error 49), which only a real browser page signed
// in to the account can make. Jasette's login window makes it right after the
// sign-in, with upstream's script (connexion/botguard.js), and sends it with
// the cookies. It is used only when Google asks for it.

import (
	"context"
	"errors"

	"go.mau.fi/mautrix-gmessages/pkg/libgm"
	"go.mau.fi/mautrix-gmessages/pkg/libgm/events"
)

// associerGoogle: the whole pairing: the emoji to tap, the answer, then the
// reconnection with the new session.
func (p *Pont) associerGoogle(cli *libgm.Client, botguard string) error {
	ctx, arret := context.WithCancel(p.ctx)
	defer arret()
	emoji, sess, err := cli.StartGaiaPairing(ctx, ctx, nil)
	if errors.Is(err, events.ErrAttestationRequired) {
		jeton := lireBotGuard(botguard)
		if jeton == nil {
			return err
		}
		log.Info().Msg("Google demande une attestation : nouvel essai avec le jeton de la fenêtre")
		jeton.Token.IsRetry = 1
		emoji, sess, err = cli.StartGaiaPairing(ctx, ctx, jeton)
	}
	if err != nil {
		return err
	}
	emit("emoji", map[string]any{"emoji": emoji, "svg": libgm.GetEmojiSVG(emoji)})
	tel, err := cli.FinishGaiaPairing(ctx, sess)
	if err != nil {
		return err
	}
	p.onEvent(&events.PairSuccessful{PhoneID: tel})
	go func() {
		if err := cli.Reconnect(p.ctx); err != nil {
			log.Err(err).Msg("reconnexion après l'association")
		}
	}()
	return nil
}

// lireBotGuard: the window's token, nil if it has none (an older window, or
// the page could not make it). Its content is never logged.
func lireBotGuard(brut string) *libgm.BotGuardToken {
	jeton, err := libgm.ParseBotGuardToken(brut)
	if err != nil {
		log.Warn().Err(err).Msg("jeton BotGuard de la fenêtre")
		return nil
	}
	return jeton
}
