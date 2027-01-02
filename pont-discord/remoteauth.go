package main

// QR code login (Discord's "remote auth"), adapted from mautrix-discord's
// remoteauth package (AGPL, © Tulir Asokan and contributors):
// same protocol, same headers, but without its nested locks (the expiry
// timeout blocked the client there) and with discordgo's WebSocket
// (coder/websocket).
//
// The flow:
//   1. hello (timeout, heartbeat interval) → init (our RSA public key);
//   2. nonce_proof (a nonce encrypted for us) → the proof (SHA-256 of the nonce);
//   3. pending_remote_init (a fingerprint) → the QR code
//      https://discordapp.com/ra/<fingerprint>, scanned by the phone app;
//   4. pending_ticket (the user, encrypted): scanned, waiting for
//      confirmation on the phone;
//   5. pending_login (a ticket) → POST /users/@me/remote-auth/login → the
//      token, encrypted for us; or cancel (refused on the phone).

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/coder/websocket"
)

const remoteAuthURL = "wss://remote-auth-gateway.discord.gg/?v=2"

var errQRCancelled = errors.New("connexion refusée sur le téléphone")

// qrUser: what the phone sent after the scan.
type qrUser struct {
	ID       string
	Username string
	Token    string
}

// remoteAuth follows a QR login up to the token. onQR is called with
// the URL to show as a QR code; onScanned when the phone has read it.
func remoteAuth(ctx context.Context, onQR func(string), onScanned func(qrUser)) (qrUser, error) {
	var user qrUser
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return user, err
	}
	h := http.Header{}
	for k, v := range discordgo.DroidWSHeaders {
		if k == "Accept-Encoding" {
			continue // the WebSocket takes care of it
		}
		h.Set(k, v)
	}
	ctx, annule := context.WithCancel(ctx)
	defer annule()
	conn, _, err := websocket.Dial(ctx, remoteAuthURL, &websocket.DialOptions{HTTPHeader: h, HTTPClient: &http.Client{Transport: jasetteTransport{http.DefaultTransport}}})
	if err != nil {
		return user, err
	}
	defer conn.CloseNow()
	conn.SetReadLimit(1 << 20)

	send := func(v any) error {
		b, _ := json.Marshal(v)
		wctx, wannule := context.WithTimeout(ctx, 15*time.Second)
		defer wannule()
		return conn.Write(wctx, websocket.MessageText, b)
	}
	decrypt := func(payload string) ([]byte, error) {
		raw, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, err
		}
		return rsa.DecryptOAEP(sha256.New(), nil, key, raw, nil)
	}

	var deadline <-chan time.Time
	acks := make(chan struct{}, 4)
	for {
		type packet struct {
			OP                   string `json:"op"`
			Timeout              int    `json:"timeout_ms"`
			HeartbeatInterval    int    `json:"heartbeat_interval"`
			EncryptedNonce       string `json:"encrypted_nonce"`
			Fingerprint          string `json:"fingerprint"`
			EncryptedUserPayload string `json:"encrypted_user_payload"`
			Ticket               string `json:"ticket"`
		}
		type result struct {
			b   []byte
			err error
		}
		rc := make(chan result, 1)
		go func() {
			_, b, err := conn.Read(ctx)
			rc <- result{b, err}
		}()
		var r result
		select {
		case r = <-rc:
		case <-deadline:
			return user, errQRExpired
		case <-ctx.Done():
			return user, ctx.Err()
		}
		if r.err != nil {
			if websocket.CloseStatus(r.err) == websocket.StatusNormalClosure || ctx.Err() != nil {
				return user, errQRExpired
			}
			return user, r.err
		}
		var pk packet
		if err := json.Unmarshal(r.b, &pk); err != nil {
			return user, err
		}
		switch pk.OP {
		case "hello":
			if pk.Timeout > 0 {
				deadline = time.After(time.Duration(pk.Timeout)*time.Millisecond + 5*time.Second)
			}
			if pk.HeartbeatInterval > 0 {
				go heartbeat(ctx, annule, send, time.Duration(pk.HeartbeatInterval)*time.Millisecond, acks)
			}
			pub, err := x509.MarshalPKIXPublicKey(key.Public())
			if err != nil {
				return user, err
			}
			if err := send(map[string]string{"op": "init", "encoded_public_key": base64.RawStdEncoding.EncodeToString(pub)}); err != nil {
				return user, err
			}
		case "nonce_proof":
			plain, err := decrypt(pk.EncryptedNonce)
			if err != nil {
				return user, err
			}
			sum := sha256.Sum256(plain)
			if err := send(map[string]string{"op": "nonce_proof", "proof": base64.RawURLEncoding.EncodeToString(sum[:])}); err != nil {
				return user, err
			}
		case "pending_remote_init":
			onQR("https://discordapp.com/ra/" + pk.Fingerprint)
		case "pending_ticket":
			plain, err := decrypt(pk.EncryptedUserPayload)
			if err != nil {
				return user, err
			}
			parts := strings.Split(string(plain), ":")
			if len(parts) == 4 {
				user.ID, user.Username = parts[0], parts[3]
			}
			if onScanned != nil {
				onScanned(user)
			}
		case "pending_login":
			sess, err := sessionDiscord("")
			if err != nil {
				return user, err
			}
			enc, err := sess.RemoteAuthLogin(pk.Ticket)
			if err != nil {
				return user, erreurEchangeQR(err)
			}
			plain, err := decrypt(enc)
			if err != nil {
				return user, err
			}
			user.Token = string(plain)
			_ = conn.Close(websocket.StatusNormalClosure, "")
			return user, nil
		case "cancel":
			return user, errQRCancelled
		case "heartbeat_ack":
			select {
			case acks <- struct{}{}:
			default:
			}
		}
	}
}

// heartbeat: the protocol's heartbeats; two unanswered, we give up.
func heartbeat(ctx context.Context, annule context.CancelFunc, send func(any) error, every time.Duration, acks chan struct{}) {
	t := time.NewTicker(every)
	defer t.Stop()
	missed := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-acks:
			missed = 0
		case <-t.C:
			missed++
			if missed > 2 || send(map[string]string{"op": "heartbeat"}) != nil {
				annule()
				return
			}
		}
	}
}

func erreurEchangeQR(err error) error {
	var re *discordgo.RESTError
	if errors.As(err, &re) && re.Message != nil && re.Message.Code == 40333 {
		return errors.New("Code QR scanné. Cloudflare a bloqué la récupération de la session Discord (40333). Réessayez plus tard.")
	}
	return fmt.Errorf("Discord n’a pas finalisé l’autorisation par code QR (%s)", errorText(err))
}
