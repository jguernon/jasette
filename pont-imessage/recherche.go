package main

// Search across all messages (command « search_messages »), as in the
// other bridges: the text is folded (no accents or capitals) by our own SQL
// function and compared with LIKE. iMessage has no cache of its own: the
// search reads chat.db directly, with jasette_texte(text, attributedBody) for messages whose text only lives in
// attributedBody (typedstream.go).

import (
	"database/sql/driver"
	"strings"
	"unicode"

	"modernc.org/sqlite"
)

func init() {
	// jasette_plier(texte): the text without accents or capitals, for LIKE.
	_ = sqlite.RegisterDeterministicScalarFunction("jasette_plier", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		switch v := args[0].(type) {
		case string:
			return plier(v), nil
		case []byte:
			return plier(string(v)), nil
		}
		return nil, nil
	})
	// jasette_texte(text, attributedBody): the message's plain text.
	_ = sqlite.RegisterDeterministicScalarFunction("jasette_texte", 2, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		var t string
		switch v := args[0].(type) {
		case string:
			t = v
		case []byte:
			t = string(v)
		}
		if t = nettoyerTexte(t); t != "" {
			return t, nil
		}
		if b, ok := args[1].([]byte); ok {
			return texteAttribue(b), nil
		}
		return "", nil
	})
}

// plier: lowercase, no accents (like the interface's `plier`).
func plier(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		r = unicode.ToLower(r)
		switch r {
		case 'à', 'â', 'ä', 'á', 'ã', 'å':
			r = 'a'
		case 'é', 'è', 'ê', 'ë':
			r = 'e'
		case 'î', 'ï', 'í', 'ì':
			r = 'i'
		case 'ô', 'ö', 'ó', 'ò', 'õ':
			r = 'o'
		case 'ù', 'û', 'ü', 'ú':
			r = 'u'
		case 'ç':
			r = 'c'
		case 'ñ':
			r = 'n'
		case 'ÿ', 'ý':
			r = 'y'
		case 'œ':
			b.WriteString("oe")
			continue
		case 'æ':
			b.WriteString("ae")
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Escapes LIKE wildcards (% and _) and the escape character itself.
func motifLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}
