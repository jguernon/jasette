package main

// A status's HTML (Mastodon's sanitized subset: p, br, a, span, and a few
// others from remote servers) as plain text: paragraphs separated by a blank
// line, <br> as a line break, links as their full address (Mastodon shortens
// them with "invisible" and "ellipsis" spans), mentions and hashtags as
// their text.

import (
	"strings"

	"golang.org/x/net/html"
)

func htmlEnTexte(s string) string {
	if !strings.Contains(s, "<") {
		return html.UnescapeString(s)
	}
	z := html.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	type lien struct {
		href   string
		garder bool // mention or hashtag: keep the text, not the address
	}
	var liens []lien
	dansLien := 0
	blocs := 0
	nl := func(n int) {
		cur := b.String()
		trail := len(cur) - len(strings.TrimRight(cur, "\n"))
		if len(cur) == 0 {
			return
		}
		for i := trail; i < n; i++ {
			b.WriteByte('\n')
		}
	}
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return strings.TrimSpace(b.String())
		case html.TextToken:
			if dansLien > 0 && !liens[len(liens)-1].garder {
				continue // the address is written at the end of the link
			}
			b.WriteString(string(z.Text()))
		case html.StartTagToken, html.SelfClosingTagToken:
			nom, aAttr := z.TagName()
			attrs := map[string]string{}
			for aAttr {
				var k, v []byte
				k, v, aAttr = z.TagAttr()
				attrs[string(k)] = string(v)
			}
			switch string(nom) {
			case "br":
				b.WriteByte('\n')
			case "p", "blockquote", "pre", "ul", "ol":
				if blocs > 0 {
					nl(2)
				}
				blocs++
			case "li":
				nl(1)
				b.WriteString("• ")
			case "a":
				if tt == html.SelfClosingTagToken {
					continue
				}
				cls := " " + attrs["class"] + " "
				garder := strings.Contains(cls, " mention ") || strings.Contains(cls, " hashtag ") || strings.Contains(cls, " u-url ") || attrs["href"] == ""
				liens = append(liens, lien{href: attrs["href"], garder: garder})
				dansLien++
			}
		case html.EndTagToken:
			nom, _ := z.TagName()
			switch string(nom) {
			case "a":
				if dansLien > 0 {
					l := liens[len(liens)-1]
					liens = liens[:len(liens)-1]
					dansLien--
					if !l.garder {
						b.WriteString(l.href)
					}
				}
			case "li":
				nl(1)
			}
		}
	}
}

// sansMentionsInitiales removes the @mentions that open a direct message
// (Mastodon requires them to address it): "@emma @bob@x.y Salut" → "Salut",
// when they name people of "noms" (usernames and accts, lowercase).
func sansMentionsInitiales(texte string, noms map[string]bool) string {
	reste := texte
	for {
		t := strings.TrimLeft(reste, " \t ")
		if !strings.HasPrefix(t, "@") {
			break
		}
		fin := strings.IndexAny(t, " \t\n ")
		mot := t
		if fin >= 0 {
			mot = t[:fin]
		}
		nom := strings.ToLower(strings.TrimRight(strings.TrimPrefix(mot, "@"), ",:;."))
		if !noms[nom] {
			break
		}
		if fin < 0 {
			reste = ""
			break
		}
		reste = t[fin:]
	}
	if reste == texte {
		return texte
	}
	return strings.TrimLeft(reste, " \t\n ")
}

func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if rs := []rune(s); len(rs) > n {
		return string(rs[:n-1]) + "…"
	}
	return s
}

func previewOf(text string, atts []Attachment) string {
	if len(atts) == 0 {
		return text
	}
	switch mime := atts[0].Mime; {
	case strings.HasPrefix(mime, "image/"):
		return firstOf(text, "📷 Photo")
	case strings.HasPrefix(mime, "video/"):
		return firstOf(text, "🎬 Vidéo")
	case strings.HasPrefix(mime, "audio/"):
		return firstOf(text, "🎤 Message vocal")
	default:
		return firstOf(text, "📎 "+firstOf(atts[0].Name, "Pièce jointe"))
	}
}

// plier: lowercase, without accents (search).
func plier(s string) string {
	s = strings.ToLower(s)
	r := strings.NewReplacer("à", "a", "â", "a", "ä", "a", "á", "a", "é", "e", "è", "e", "ê", "e", "ë", "e",
		"î", "i", "ï", "i", "í", "i", "ô", "o", "ö", "o", "ó", "o", "ù", "u", "û", "u", "ü", "u", "ú", "u", "ç", "c", "ñ", "n")
	return r.Replace(s)
}

// ligneCitation: a reply's first line, « ↪ Name : quoted text » (« ↪ « text » »
// without a name): one line, the quoted message's own quote line left out,
// 80 characters at most; "" if there is nothing to quote.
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
		return "↪ « " + cite + " »\n"
	}
	return "↪ " + qui + " : " + cite + "\n"
}

// sansCitation: a reply's text without its quote line (previews).
func sansCitation(m Message) string {
	if m.ReplyTo != "" && strings.HasPrefix(m.Text, "↪ ") {
		if i := strings.IndexByte(m.Text, '\n'); i >= 0 {
			return m.Text[i+1:]
		}
	}
	return m.Text
}
