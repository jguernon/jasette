package main

// GroupMe's v3 API (https://api.groupme.com/v3), the token in the
// X-Access-Token header (as web.groupme.com sends it), the session file and
// request spacing.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const browserUA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"

// The service addresses; tests point them at a fake server.
var (
	baseAPI   = "https://api.groupme.com/v3"
	baseImage = "https://image.groupme.com"
	basePush  = "https://push.groupme.com/faye"
)

// errSession: GroupMe refuses the token (signed out, token reset).
var errSession = errors.New("session GroupMe refusée")

// erreurAPI: an HTTP error with GroupMe's « meta.errors ».
type erreurAPI struct {
	Status  int
	Erreurs []string
}

func (e *erreurAPI) Error() string {
	if len(e.Erreurs) > 0 {
		return fmt.Sprintf("HTTP %d : %s", e.Status, strings.Join(e.Erreurs, ", "))
	}
	return fmt.Sprintf("HTTP %d", e.Status)
}

func (e *erreurAPI) Is(t error) bool { return t == errSession && e.Status == http.StatusUnauthorized }

func statutDe(err error) int {
	var e *erreurAPI
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

// errPasDeMessages: 304 on a messages page (nothing before).
var errPasDeMessages = errors.New("aucun message")

// ---- session.json ----

type sessionFile struct {
	Token string `json:"token"`
	Moi   string `json:"user_id"`
	Nom   string `json:"name"`
	Photo string `json:"image_url,omitempty"`
}

func sessionPath() string { return filepath.Join(gmDir(), "session.json") }

func loadSession() (*sessionFile, error) {
	b, err := os.ReadFile(sessionPath())
	if err != nil {
		return nil, err
	}
	_ = os.Chmod(sessionPath(), 0o600)
	var s sessionFile
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	if s.Token == "" {
		return nil, os.ErrNotExist
	}
	return &s, nil
}

func saveSession(s *sessionFile) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeWhole(sessionPath(), b)
}

// jetonValide: what an access token looks like (letters and digits).
func jetonValide(t string) bool {
	if len(t) < 20 || len(t) > 200 {
		return false
	}
	for _, c := range t {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// ---- Request spacing ----

// throttle: at most one request per « gap » (plus a bit of randomness).
type throttle struct {
	mu   sync.Mutex
	next time.Time
	gap  time.Duration
}

func (t *throttle) wait(ctx context.Context) error {
	if t.gap <= 0 {
		return nil
	}
	t.mu.Lock()
	now := time.Now()
	at := t.next
	if at.Before(now) {
		at = now
	}
	jitter := time.Duration(rand.Int64N(int64(t.gap/2) + 1))
	t.next = at.Add(t.gap + jitter)
	t.mu.Unlock()
	if d := time.Until(at); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// ---- The client ----

type gmAPI struct {
	cli   *http.Client
	rest  *throttle
	token string
}

func newAPI(token string, rest *throttle) *gmAPI {
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.MaxIdleConnsPerHost = 4
	return &gmAPI{cli: &http.Client{Transport: base, Timeout: 60 * time.Second}, rest: rest, token: token}
}

// call: one API request. body (JSON) or nil; out receives « response ».
func (a *gmAPI) call(ctx context.Context, method, chemin string, q url.Values, body any, out any) error {
	u := baseAPI + chemin
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var corps []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		corps = b
	}
	for essai := 0; ; essai++ {
		if err := a.rest.wait(ctx); err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(corps))
		if err != nil {
			return err
		}
		req.Header.Set("X-Access-Token", a.token)
		req.Header.Set("User-Agent", browserUA)
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := a.cli.Do(req)
		if err != nil {
			return fmt.Errorf("GroupMe : réseau : %w", errReseau(err))
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if err != nil {
			return err
		}
		if resp.StatusCode == http.StatusTooManyRequests && essai == 0 {
			attente := 5 * time.Second
			if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
				attente = time.Duration(min(s, 30)) * time.Second
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(attente):
			}
			continue
		}
		if resp.StatusCode == http.StatusNotModified {
			return errPasDeMessages
		}
		var env struct {
			Response json.RawMessage `json:"response"`
			Meta     struct {
				Code   int      `json:"code"`
				Errors []string `json:"errors"`
			} `json:"meta"`
		}
		_ = json.Unmarshal(data, &env)
		if resp.StatusCode >= 300 {
			return &erreurAPI{Status: resp.StatusCode, Erreurs: env.Meta.Errors}
		}
		if out != nil && len(env.Response) > 0 && string(env.Response) != "null" {
			if err := json.Unmarshal(env.Response, out); err != nil {
				return fmt.Errorf("GroupMe : réponse illisible : %v", err)
			}
		}
		return nil
	}
}

// errReseau: a network error without the address.
func errReseau(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// televerserImage: an image to GroupMe's image service; its i.groupme.com
// address.
func (a *gmAPI) televerserImage(ctx context.Context, data []byte, mime string) (string, error) {
	if err := a.rest.wait(ctx); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseImage+"/pictures", bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	req.Header.Set("X-Access-Token", a.token)
	req.Header.Set("Content-Type", mime)
	req.Header.Set("User-Agent", browserUA)
	resp, err := a.cli.Do(req)
	if err != nil {
		return "", fmt.Errorf("GroupMe : réseau : %w", errReseau(err))
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return "", &erreurAPI{Status: resp.StatusCode}
	}
	var r struct {
		Payload struct {
			URL        string `json:"url"`
			PictureURL string `json:"picture_url"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", errors.New("GroupMe : réponse du service d'images illisible")
	}
	u := firstOf(r.Payload.URL, r.Payload.PictureURL)
	if !hoteMediaSur(u) {
		return "", errors.New("GroupMe : adresse d'image inattendue")
	}
	return u, nil
}

// ---- Objects ----

type gmPiece struct {
	Type        string   `json:"type"`
	URL         string   `json:"url"`
	PreviewURL  string   `json:"preview_url"`
	ReplyID     string   `json:"reply_id"`
	BaseReplyID string   `json:"base_reply_id"`
	UserIDs     []string `json:"user_ids"`
	Name        string   `json:"name"`
	FileID      string   `json:"file_id"`
}

type gmReaction struct {
	Type    string          `json:"type"`
	Code    json.RawMessage `json:"code"`
	UserIDs []string        `json:"user_ids"`
}

type gmMessage struct {
	ID             string       `json:"id"`
	SourceGUID     string       `json:"source_guid"`
	CreatedAt      int64        `json:"created_at"`
	UserID         string       `json:"user_id"`
	SenderID       string       `json:"sender_id"`
	SenderType     string       `json:"sender_type"`
	GroupID        string       `json:"group_id"`
	ConversationID string       `json:"conversation_id"`
	RecipientID    string       `json:"recipient_id"`
	Name           string       `json:"name"`
	AvatarURL      string       `json:"avatar_url"`
	Text           *string      `json:"text"`
	System         bool         `json:"system"`
	FavoritedBy    []string     `json:"favorited_by"`
	Attachments    []gmPiece    `json:"attachments"`
	Reactions      []gmReaction `json:"reactions"`
	DeletedAt      int64        `json:"deleted_at"`
	Event          *struct {
		Type string `json:"type"`
		Data struct {
			MessageID string `json:"message_id"`
		} `json:"data"`
	} `json:"event"`
}

func (m *gmMessage) auteur() string { return firstOf(m.SenderID, m.UserID) }

func (m *gmMessage) texte() string {
	if m.Text == nil {
		return ""
	}
	return *m.Text
}

type gmGroupe struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ImageURL  string `json:"image_url"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
	Messages  struct {
		Count                int64  `json:"count"`
		LastMessageID        string `json:"last_message_id"`
		LastMessageCreatedAt int64  `json:"last_message_created_at"`
		Preview              struct {
			Nickname    string    `json:"nickname"`
			Text        *string   `json:"text"`
			Attachments []gmPiece `json:"attachments"`
		} `json:"preview"`
	} `json:"messages"`
	Members []struct {
		UserID   string `json:"user_id"`
		Nickname string `json:"nickname"`
		ImageURL string `json:"image_url"`
	} `json:"members"`
}

type gmChat struct {
	CreatedAt   int64      `json:"created_at"`
	UpdatedAt   int64      `json:"updated_at"`
	LastMessage *gmMessage `json:"last_message"`
	OtherUser   struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		AvatarURL string `json:"avatar_url"`
	} `json:"other_user"`
}

type gmMoi struct {
	ID       string `json:"id"`
	UserID   string `json:"user_id"`
	Name     string `json:"name"`
	ImageURL string `json:"image_url"`
}
