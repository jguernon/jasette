package main

// Pure helpers: Apple dates, handle normalization, tapbacks, previews.

import (
	"strings"
	"unicode"
)

// appleEpoque: 2001-01-01T00:00:00Z in Unix milliseconds.
const appleEpoque int64 = 978307200000

// dateApple converts a chat.db date to Unix milliseconds. Since macOS
// 10.13, dates are nanoseconds since 2001; before, seconds. 0 stays 0.
func dateApple(d int64) int64 {
	if d == 0 {
		return 0
	}
	if d > 1e12 || d < -1e12 {
		return d/1e6 + appleEpoque
	}
	return d*1000 + appleEpoque
}

// versApple: Unix milliseconds → chat.db date (nanoseconds since 2001).
func versApple(ms int64) int64 {
	return (ms - appleEpoque) * 1e6
}

// cleHandle: the key used to match a Messages handle with an address-book
// entry. Emails: lowercase. Phone numbers: digits only, and for numbers
// of 9 digits or more, the last 9 (so +1 514 555 1234, 15145551234 and
// (514) 555-1234 meet, and so do +33 6 12 34 56 78 and its national form
// 06 12 34 56 78, whatever the country code or trunk prefix). Anything
// else: lowercase, trimmed.
func cleHandle(h string) string {
	h = strings.TrimSpace(h)
	if h == "" {
		return ""
	}
	if strings.Contains(h, "@") {
		return strings.ToLower(h)
	}
	var chiffres strings.Builder
	lettres := false
	for _, r := range h {
		switch {
		case r >= '0' && r <= '9':
			chiffres.WriteRune(r)
		case unicode.IsLetter(r):
			lettres = true
		}
	}
	c := chiffres.String()
	if lettres || len(c) < 3 {
		// A short code or an alphanumeric sender (« Desjardins »): as is.
		return strings.ToLower(h)
	}
	if len(c) > 9 {
		c = c[len(c)-9:]
	}
	return c
}

// numeroE164: a phone handle as « +digits », or "" if it is not a number.
func numeroE164(h string) string {
	h = strings.TrimSpace(h)
	if h == "" || strings.Contains(h, "@") {
		return ""
	}
	var b strings.Builder
	for i, r := range h {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && i == 0, r == ' ', r == '-', r == '(', r == ')', r == '.':
		default:
			return ""
		}
	}
	c := b.String()
	if len(c) < 7 {
		return ""
	}
	if len(c) == 10 && !strings.HasPrefix(h, "+") {
		// A North American number without its country code.
		c = "1" + c
	}
	return "+" + c
}

// Tapbacks: message.associated_message_type. 2000–2007 add a reaction,
// 3000–3007 remove it. 2006 carries its emoji in associated_message_emoji.
var emojisTapback = map[int]string{
	0: "❤️", 1: "👍", 2: "👎", 3: "😂", 4: "‼️", 5: "❓",
}

// tapback: for an associated_message_type, the reaction's emoji, whether it
// adds (true) or removes (false), and ok false if it is not a reaction.
func tapback(typ int, emoji string) (string, bool, bool) {
	var ajout bool
	switch {
	case typ >= 2000 && typ < 2100:
		ajout = true
	case typ >= 3000 && typ < 3100:
		ajout = false
	default:
		return "", false, false
	}
	k := typ % 1000
	if k == 6 {
		if emoji == "" {
			return "", false, false
		}
		return emoji, ajout, true
	}
	e, ok := emojisTapback[k]
	if !ok {
		// 2007: a sticker as a reaction; nothing to show as an emoji.
		return "", false, false
	}
	return e, ajout, true
}

// guidCible: associated_message_guid (« p:0/GUID », « bp:GUID ») → the
// target message's guid.
func guidCible(s string) string {
	if i := strings.IndexByte(s, '/'); i >= 0 && strings.HasPrefix(s, "p:") {
		return s[i+1:]
	}
	return strings.TrimPrefix(s, "bp:")
}

// apercuPiece: the preview of a message without text, by attachment type
// (French texts known to the clients, PROTOCOLE.md §5.14).
func apercuPiece(mime string) string {
	switch {
	case strings.HasPrefix(mime, "image/"):
		return "📷 Photo"
	case strings.HasPrefix(mime, "video/"):
		return "🎬 Vidéo"
	case strings.HasPrefix(mime, "audio/"):
		return "🎤 Message vocal"
	}
	return "📎 Pièce jointe"
}

func raccourcir(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
