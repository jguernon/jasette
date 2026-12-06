package main

// A received photo (RCS or MMS) first comes from Google without the file:
// the phone's Messages is still downloading it (INCOMING_AUTO_DOWNLOADING…),
// or waits for a tap (auto-download off). Google sends an update once it has
// it, but that update can be missed (the bridge asleep or reconnecting, then
// the event counted as old): the thread kept a file name nobody could open.
// So the bridge asks again for the conversation for a while, and gives the
// message back as soon as its attachment is there.

import (
	"context"
	"sync"
	"time"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
)

// Delays between two looks (about 40 minutes in all, then the thread reload does it).
var delaisAttente = []time.Duration{
	5 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute,
	2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 20 * time.Minute,
}

var enAttente sync.Map // message id → struct{}

// mediaManquant: a received message that names an attachment without giving it.
func mediaManquant(m *gmproto.Message) bool {
	for _, info := range m.GetMessageInfo() {
		if mc := info.GetMediaContent(); mc != nil {
			if id, _ := idMedia(mc); id == "" {
				return true
			}
		}
	}
	return false
}

// attendreMedia: for a recent message whose attachment is missing, look again
// later; emit it once the attachment is there.
func (p *Pont) attendreMedia(m *gmproto.Message) {
	if !mediaManquant(m) || time.Since(time.UnixMicro(m.GetTimestamp())) > 24*time.Hour {
		return
	}
	id, conv := m.GetMessageID(), m.GetConversationID()
	if id == "" || conv == "" {
		return
	}
	if _, deja := enAttente.LoadOrStore(id, struct{}{}); deja {
		return
	}
	go func() {
		defer enAttente.Delete(id)
		for _, d := range delaisAttente {
			select {
			case <-p.ctx.Done():
				return
			case <-time.After(d):
			}
			cli := p.client()
			if cli == nil {
				continue
			}
			ctx, annule := context.WithTimeout(p.ctx, 25*time.Second)
			resp, err := cli.FetchMessages(ctx, conv, 25, nil)
			annule()
			if err != nil {
				continue
			}
			for _, x := range resp.GetMessages() {
				if x.GetMessageID() != id {
					continue
				}
				if mediaManquant(x) {
					break
				}
				log.Info().Msg("pièce jointe reçue arrivée après coup")
				emit("message", map[string]any{"item": p.msgOut(x)})
				return
			}
		}
	}()
}
