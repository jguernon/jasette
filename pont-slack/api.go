package main

// Slack's Web API, as the web client calls it: POST
// https://<domain>.slack.com/api/<method>, form-encoded, the xoxc token in
// the form and the d cookie in the Cookie header.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Without its own user agent from the login window, a recent Chrome's.
const browserUA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0.0.0 Safari/537.36"

// baseEssai: a fake Slack server, for tests only (all API calls go there).
var baseEssai string

// errSession: Slack no longer accepts the session (signed out, token
// revoked, account deactivated).
var errSession = errors.New("session Slack refusée")

// erreurSlack: an « ok: false » answer, or an HTTP error.
type erreurSlack struct {
	Code   string // Slack's « error » (invalid_auth, channel_not_found…)
	Status int
}

func (e *erreurSlack) Error() string {
	if e.Code != "" {
		return e.Code
	}
	return fmt.Sprintf("HTTP %d", e.Status)
}

func (e *erreurSlack) Is(t error) bool {
	if t != errSession {
		return false
	}
	switch e.Code {
	case "invalid_auth", "not_authed", "account_inactive", "token_revoked", "token_expired",
		"user_removed_from_team", "team_disabled", "org_login_required", "enterprise_is_restricted":
		return true
	}
	return e.Status == http.StatusUnauthorized
}

func codeSlack(err error) string {
	var e *erreurSlack
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// slackAPI: the HTTP side, shared by all workspaces (same cookie).
type slackAPI struct {
	cli  *http.Client
	rest *throttle
	d    string
	ds   string
	ua   string
}

func newSlackAPI(sf *sessionFile, rest *throttle) *slackAPI {
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.MaxIdleConnsPerHost = 4
	return &slackAPI{
		cli:  &http.Client{Transport: base, Timeout: 60 * time.Second},
		rest: rest, d: sf.D, ds: sf.DS, ua: firstOf(sf.UserAgent, browserUA),
	}
}

// cookie: the Cookie header (the values are kept as the browser had them).
func (a *slackAPI) cookie() string {
	c := "d=" + a.d
	if a.ds != "" {
		c += "; d-s=" + a.ds
	}
	return c
}

// baseDe: the address of a workspace's API.
func baseDe(e *equipe) string {
	if baseEssai != "" {
		return baseEssai
	}
	if reDomaine.MatchString(e.Domaine) {
		return "https://" + e.Domaine + ".slack.com"
	}
	return "https://slack.com"
}

func (a *slackAPI) entetes(req *http.Request) {
	req.Header.Set("User-Agent", a.ua)
	req.Header.Set("Cookie", a.cookie())
	req.Header.Set("Origin", "https://app.slack.com")
}

// call: one Web API method. « out » receives the whole answer.
// A 429 (rate limit) is waited out once (Retry-After, 30 s at most).
func (a *slackAPI) call(ctx context.Context, e *equipe, method string, params url.Values, out any) error {
	if params == nil {
		params = url.Values{}
	}
	params.Set("token", e.Token)
	body := params.Encode()
	for essai := 0; ; essai++ {
		if err := a.rest.wait(ctx); err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseDe(e)+"/api/"+method, strings.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		a.entetes(req)
		resp, err := a.cli.Do(req)
		if err != nil {
			// Without the address or the body (the token is in it).
			return fmt.Errorf("%s : réseau : %w", method, errReseau(err))
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if err != nil {
			return fmt.Errorf("%s : %w", method, err)
		}
		if resp.StatusCode == http.StatusTooManyRequests && essai == 0 {
			attente := 5 * time.Second
			if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
				attente = time.Duration(min(s, 30)) * time.Second
			}
			log.Info().Str("methode", method).Dur("attente", attente).Msg("Slack limite les requêtes")
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(attente):
			}
			continue
		}
		if resp.StatusCode >= 300 {
			return &erreurSlack{Status: resp.StatusCode}
		}
		var tete struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(data, &tete); err != nil {
			return fmt.Errorf("%s : réponse illisible", method)
		}
		if !tete.OK {
			return &erreurSlack{Code: firstOf(tete.Error, "unknown_error"), Status: resp.StatusCode}
		}
		if out != nil {
			if err := json.Unmarshal(data, out); err != nil {
				return fmt.Errorf("%s : réponse illisible : %v", method, err)
			}
		}
		return nil
	}
}

// errReseau: a network error without the address (it may carry a token).
func errReseau(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// televerser: sends a file's bytes to the address files.getUploadURLExternal
// gave (multipart, field « file »).
func (a *slackAPI) televerser(ctx context.Context, adresse, nom, mime string, data []byte) error {
	if !hoteFichierSur(adresse) {
		return errors.New("adresse de téléversement refusée")
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	part, err := w.CreateFormFile("file", nom)
	if err != nil {
		return err
	}
	if _, err := part.Write(data); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	if err := a.rest.wait(ctx); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, adresse, &buf)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	a.entetes(req)
	resp, err := a.cli.Do(req)
	if err != nil {
		return fmt.Errorf("téléversement : %w", errReseau(err))
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("téléversement : HTTP %d", resp.StatusCode)
	}
	return nil
}

// ---- Answers ----

type reponseAuth struct {
	URL    string `json:"url"`
	Team   string `json:"team"`
	User   string `json:"user"`
	TeamID string `json:"team_id"`
	UserID string `json:"user_id"`
}

type slackFichier struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Title       string `json:"title"`
	Mimetype    string `json:"mimetype"`
	Filetype    string `json:"filetype"`
	Size        int64  `json:"size"`
	URLPrivate  string `json:"url_private"`
	URLDownload string `json:"url_private_download"`
	Thumb1024   string `json:"thumb_1024"`
	Thumb720    string `json:"thumb_720"`
	Thumb480    string `json:"thumb_480"`
	ThumbVideo  string `json:"thumb_video"`
	OriginalW   int64  `json:"original_w"`
	OriginalH   int64  `json:"original_h"`
	Mode        string `json:"mode"` // « tombstone », « hidden_by_limit »…
}

type slackReaction struct {
	Name  string   `json:"name"`
	Users []string `json:"users"`
	Count int      `json:"count"`
}

type slackPiece struct { // legacy attachments and link unfurls
	Fallback    string `json:"fallback"`
	Text        string `json:"text"`
	Pretext     string `json:"pretext"`
	Title       string `json:"title"`
	TitleLink   string `json:"title_link"`
	FromURL     string `json:"from_url"`
	OriginalURL string `json:"original_url"`
	ServiceName string `json:"service_name"`
	ImageURL    string `json:"image_url"`
	ThumbURL    string `json:"thumb_url"`
	IsMsgUnfurl bool   `json:"is_msg_unfurl"`
}

type slackMsg struct {
	Type       string          `json:"type"`
	Subtype    string          `json:"subtype"`
	Channel    string          `json:"channel"`
	TS         string          `json:"ts"`
	ThreadTS   string          `json:"thread_ts"`
	User       string          `json:"user"`
	BotID      string          `json:"bot_id"`
	Username   string          `json:"username"`
	Text       string          `json:"text"`
	Files      []slackFichier  `json:"files"`
	Reactions  []slackReaction `json:"reactions"`
	ReplyCount int             `json:"reply_count"`
	Hidden     bool            `json:"hidden"`
	Edited     *struct {
		User string `json:"user"`
		TS   string `json:"ts"`
	} `json:"edited"`
	BotProfile *struct {
		Name string `json:"name"`
	} `json:"bot_profile"`
	Attachments []slackPiece `json:"attachments"`
	ParentUser  string       `json:"parent_user_id"`

	// message_changed, message_deleted
	Message         *slackMsg `json:"message"`
	PreviousMessage *slackMsg `json:"previous_message"`
	DeletedTS       string    `json:"deleted_ts"`
}

type slackCanal struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	IsChannel  bool   `json:"is_channel"`
	IsGroup    bool   `json:"is_group"`
	IsIM       bool   `json:"is_im"`
	IsMpIM     bool   `json:"is_mpim"`
	IsPrivate  bool   `json:"is_private"`
	IsArchived bool   `json:"is_archived"`
	IsGeneral  bool   `json:"is_general"`
	User       string `json:"user"`
	Created    int64  `json:"created"`
	IsDeleted  bool   `json:"is_user_deleted"`
	LastRead   string `json:"last_read"`
}

type slackUser struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	RealName string `json:"real_name"`
	Deleted  bool   `json:"deleted"`
	IsBot    bool   `json:"is_bot"`
	Profile  struct {
		DisplayName string `json:"display_name"`
		RealName    string `json:"real_name"`
		Image72     string `json:"image_72"`
		Image192    string `json:"image_192"`
	} `json:"profile"`
}

// nomAffiche: the name Slack shows (display name, then full name, then handle).
func (u *slackUser) nomAffiche() string {
	return firstOf(strings.TrimSpace(u.Profile.DisplayName), strings.TrimSpace(u.Profile.RealName), strings.TrimSpace(u.RealName), u.Name)
}

// compte: client.counts' line for a conversation (web client's method).
type compte struct {
	ID           string `json:"id"`
	LastRead     string `json:"last_read"`
	Latest       string `json:"latest"`
	HasUnreads   bool   `json:"has_unreads"`
	MentionCount int    `json:"mention_count"`
}

type reponseComptes struct {
	Channels []compte `json:"channels"`
	MpIMs    []compte `json:"mpims"`
	IMs      []compte `json:"ims"`
}
