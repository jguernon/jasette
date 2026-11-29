package main

// Decoding of message.attributedBody (chat.db).
//
// On recent macOS versions, message.text is often NULL: the text only lives
// in attributedBody, an NSAttributedString archived with NSArchiver (the
// old « typedstream » format, header « streamtyped »). We do not need the
// attributes (fonts, links, mentions): only the plain string.
//
// In the stream, the string object is written as its class chain
// (« NSMutableString »/« NSString » then « NSObject »), then its value as
// a C string of bytes: type marker '+' (0x2B), then the length, then the
// UTF-8 bytes. The length is a typedstream integer:
//
//	0x00–0x7F  : the value itself (one byte)
//	0x81 + 2 B : int16, little-endian
//	0x82 + 4 B : int32, little-endian
//
// Example (« Hello »):
//
//	04 0B "streamtyped" 81 E8 03 84 01 40 84 84 84 12 "NSAttributedString"
//	00 84 84 08 "NSObject" 00 85 92 84 84 84 08 "NSString" 01 94 84 01
//	2B 05 "Hello" 86 …

import (
	"bytes"
	"encoding/binary"
	"strings"
	"unicode/utf8"
)

// The object replacement character: Messages puts one in the text where
// an attachment sits.
const objetRemplace = "￼"

// texteAttribue extracts the plain text of an attributedBody. Empty string
// if the blob is not a typedstream or carries no string.
func texteAttribue(blob []byte) string {
	if len(blob) < 16 || !bytes.Contains(blob[:min(len(blob), 32)], []byte("streamtyped")) {
		return ""
	}
	for _, classe := range [][]byte{[]byte("NSString"), []byte("NSMutableString")} {
		debut := 0
		for {
			i := bytes.Index(blob[debut:], classe)
			if i < 0 {
				break
			}
			pos := debut + i + len(classe)
			if s, ok := chaineApres(blob, pos); ok {
				return nettoyerTexte(s)
			}
			debut = pos
		}
	}
	return ""
}

// chaineApres: after a class name, the first '+' marker within a few bytes
// (class version, end of hierarchy, object start), then the length and the
// bytes. ok false if the shape does not fit.
func chaineApres(blob []byte, pos int) (string, bool) {
	fin := min(len(blob), pos+12)
	for j := pos; j < fin; j++ {
		if blob[j] != '+' {
			continue
		}
		n, taille, ok := lireEntier(blob[j+1:])
		if !ok || n < 0 {
			continue
		}
		debut := j + 1 + taille
		if debut+n > len(blob) {
			continue
		}
		s := blob[debut : debut+n]
		if !utf8.Valid(s) {
			continue
		}
		return string(s), true
	}
	return "", false
}

// lireEntier reads a typedstream integer: its value, and how many bytes it took.
func lireEntier(b []byte) (int, int, bool) {
	if len(b) == 0 {
		return 0, 0, false
	}
	switch c := b[0]; {
	case c < 0x80:
		return int(c), 1, true
	case c == 0x81:
		if len(b) < 3 {
			return 0, 0, false
		}
		return int(int16(binary.LittleEndian.Uint16(b[1:3]))), 3, true
	case c == 0x82:
		if len(b) < 5 {
			return 0, 0, false
		}
		return int(int32(binary.LittleEndian.Uint32(b[1:5]))), 5, true
	}
	return 0, 0, false
}

// nettoyerTexte: without the attachment placeholders, without the spaces
// they leave at the ends.
func nettoyerTexte(s string) string {
	s = strings.ReplaceAll(s, objetRemplace, "")
	return strings.TrimSpace(s)
}
