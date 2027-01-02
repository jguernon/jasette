package main

import (
	"errors"
	"net/http"
	"strings"

	"github.com/bwmarrin/discordgo"
)

// Jasette release version, kept in sync with Cargo.toml by the version test.
const jasetteVersion = "1.0.23"
const jasetteUA = "DiscordBot (https://jasette.net, " + jasetteVersion + ")"

// discordgo applies its own browser headers after Session.UserAgent. Set
// Jasette's public identifier at the HTTP boundary, including on redirects.
type jasetteTransport struct{ base http.RoundTripper }

func (t jasetteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	for k := range req.Header {
		if strings.EqualFold(k, "User-Agent") {
			delete(req.Header, k)
		}
	}
	req.Header.Set("User-Agent", jasetteUA)
	return t.base.RoundTrip(req)
}

func sessionDiscord(token string) (*discordgo.Session, error) {
	s, err := discordgo.New(token)
	if err != nil {
		return nil, err
	}
	s.UserAgent = jasetteUA
	s.Client.Transport = jasetteTransport{compileTransport(false)}
	// The library initially points this field at the process-wide http.DefaultClient.
	s.GatewayHTTPClient = &http.Client{Transport: jasetteTransport{compileTransport(true)}}
	return s, nil
}

func refusDiscord(err error) bool {
	var e *discordgo.RESTError
	if !errors.As(err, &e) {
		return false
	}
	if e.Message != nil && e.Message.Code == 40333 {
		return true
	}
	return e.Response != nil && (e.Response.StatusCode == http.StatusUnauthorized || e.Response.StatusCode == http.StatusForbidden)
}
