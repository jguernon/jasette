package main

// Text helpers: case mapping, formatting codes, mentions, line splitting,
// accent folding for searches.

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ergochat/irc-go/ircfmt"
	"golang.org/x/text/unicode/norm"
)

// plierCasse: a nickname or channel name in its canonical form, per the
// network's CASEMAPPING (ISUPPORT). rfc1459 (the default) also folds
// []\~ to {}|^; strict-rfc1459 does not fold ~; ascii only A–Z.
func plierCasse(casemapping, s string) string {
	b := []byte(s)
	for i, c := range b {
		switch {
		case c >= 'A' && c <= 'Z':
			b[i] = c + 32
		case casemapping == "ascii":
		case c == '[':
			b[i] = '{'
		case c == ']':
			b[i] = '}'
		case c == '\\':
			b[i] = '|'
		case c == '~' && casemapping != "strict-rfc1459":
			b[i] = '^'
		}
	}
	return string(b)
}

// texteNet: an IRC text without its colors, bold and other control codes.
func texteNet(s string) string {
	s = ircfmt.Strip(s)
	return strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' {
			return -1
		}
		return r
	}, s)
}

// sujetListe: a LIST topic without the "[+nt] " modes prefix some servers
// (Solanum, Libera) put in front, and without formatting.
func sujetListe(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "[+") {
		if i := strings.Index(s, "]"); i > 0 {
			s = strings.TrimSpace(s[i+1:])
		}
	}
	s = texteNet(s)
	if utf8.RuneCountInString(s) > 300 {
		r := []rune(s)
		s = string(r[:299]) + "…"
	}
	return s
}

// estNickChar: characters allowed in a nickname (RFC 2812 plus common
// extensions), to find a mention's word boundaries.
func estNickChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("[]\\`_^{|}-", r)
}

// mentionne: the text names this nickname as a word (case-insensitive per
// the case mapping): « jo: salut », « salut @jo », « jo, tu viens ? ».
func mentionne(casemapping, texte, nick string) bool {
	if nick == "" {
		return false
	}
	t, n := plierCasse(casemapping, texte), plierCasse(casemapping, nick)
	for from := 0; ; {
		i := strings.Index(t[from:], n)
		if i < 0 {
			return false
		}
		i += from
		avant, _ := utf8.DecodeLastRuneInString(t[:i])
		apres, _ := utf8.DecodeRuneInString(t[i+len(n):])
		if (i == 0 || !estNickChar(avant)) && (i+len(n) == len(t) || !estNickChar(apres)) {
			return true
		}
		from = i + 1
	}
}

// decouper: a text to send, as IRC lines: one per line of the text, each
// cut to at most max bytes without splitting a character (preferably at
// a space). Empty lines are skipped.
func decouper(texte string, max int) []string {
	if max < 16 {
		max = 16
	}
	var out []string
	for _, ligne := range strings.Split(strings.ReplaceAll(texte, "\r\n", "\n"), "\n") {
		ligne = strings.TrimRight(ligne, " \r")
		for len(ligne) > max {
			coupe := max
			for coupe > 0 && !utf8.RuneStart(ligne[coupe]) {
				coupe--
			}
			if sp := strings.LastIndexByte(ligne[:coupe], ' '); sp > max/2 {
				coupe = sp
			}
			out = append(out, ligne[:coupe])
			ligne = strings.TrimLeft(ligne[coupe:], " ")
		}
		if strings.TrimSpace(ligne) != "" {
			out = append(out, ligne)
		}
	}
	return out
}

// heureTag: the IRCv3 server-time tag in milliseconds, otherwise now.
func heureTag(present bool, valeur string) int64 {
	if present {
		if t, err := time.Parse(time.RFC3339Nano, valeur); err == nil {
			return t.UnixMilli()
		}
	}
	return time.Now().UnixMilli()
}

// horodatage: milliseconds in the IRCv3 timestamp format (chathistory,
// MARKREAD).
func horodatage(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z")
}

// plier: lowercase, without accents, for searches.
func plier(s string) string {
	s = norm.NFD.String(strings.ToLower(s))
	var b strings.Builder
	for _, r := range s {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}

// Replies (+draft/reply): the clients show the quoted message from the
// first line of the text, « ↪ Name : quoted text ». ReplyText keeps that
// line without its "↪ ", to find the real text again (corps). IRC sends
// no copy of the quoted message: only one still in memory can be quoted.

// ligneCitation: the quote line's content ("" if nothing to quote): one
// line, the quoted message's own quote line left out, 80 characters at most.
func ligneCitation(qui, cite string) string {
	if strings.HasPrefix(cite, "↪ ") {
		if i := strings.IndexByte(cite, '\n'); i >= 0 {
			cite = cite[i+1:]
		}
	}
	cite = strings.Join(strings.Fields(cite), " ")
	if cite == "" {
		return ""
	}
	if r := []rune(cite); len(r) > 80 {
		cite = string(r[:80]) + "…"
	}
	if qui == "" {
		return "« " + cite + " »"
	}
	return qui + " : " + cite
}

// citationDe: a known message's author (« Vous » when it is mine) and text.
func citationDe(q Message) (qui, cite string) {
	if q.FromMe {
		return "Vous", corps(q)
	}
	return q.Sender, corps(q)
}

// citer: puts the quote line at the top of a reply's text.
func citer(m *Message, ligne string) {
	m.ReplyText = ligne
	if ligne != "" {
		m.Text = "↪ " + ligne + "\n" + m.Text
	}
}

// corps: a message's text without its quote line.
func corps(m Message) string {
	if m.ReplyText != "" {
		return strings.TrimPrefix(m.Text, "↪ "+m.ReplyText+"\n")
	}
	return m.Text
}
