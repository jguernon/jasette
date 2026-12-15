package main

// TikTok's messaging protobuf, read and written field by field: there is no
// official schema, so nothing is generated. The field numbers come from
// matrix-tiktok (github.com/httpjamesm/matrix-tiktok, MIT, © its authors),
// unofficial-tiktok-api (github.com/Destan-rpiman/unofficial-tiktok-api, MIT)
// and tiktok-unofficial-api (github.com/etrnkz/tiktok-unofficial-api, MIT).

import (
	"errors"
	"strconv"

	"google.golang.org/protobuf/encoding/protowire"
)

// valeur: a field, number or bytes (text, nested message).
type valeur struct {
	n     uint64
	b     []byte
	texte bool // bytes
}

type champs map[int][]valeur

var errProto = errors.New("réponse de TikTok illisible")

// lireChamps: a message's fields, in order.
func lireChamps(b []byte) (champs, error) {
	c := champs{}
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return nil, errProto
		}
		b = b[n:]
		var v valeur
		switch typ {
		case protowire.VarintType:
			v.n, n = protowire.ConsumeVarint(b)
		case protowire.BytesType:
			v.b, n = protowire.ConsumeBytes(b)
			v.texte = true
		case protowire.Fixed64Type:
			v.n, n = protowire.ConsumeFixed64(b)
		case protowire.Fixed32Type:
			var f uint32
			f, n = protowire.ConsumeFixed32(b)
			v.n = uint64(f)
		default:
			return nil, errProto
		}
		if n < 0 {
			return nil, errProto
		}
		b = b[n:]
		c[int(num)] = append(c[int(num)], v)
	}
	return c, nil
}

// u: a number (0 if absent). An id sometimes comes as text: read too.
func (c champs) u(n int) uint64 {
	l := c[n]
	if len(l) == 0 {
		return 0
	}
	if l[0].texte {
		v, _ := strconv.ParseUint(string(l[0].b), 10, 64)
		return v
	}
	return l[0].n
}

// s: a text (a number is written in decimal: 64-bit ids).
func (c champs) s(n int) string {
	l := c[n]
	if len(l) == 0 {
		return ""
	}
	if !l[0].texte {
		return strconv.FormatUint(l[0].n, 10)
	}
	return string(l[0].b)
}

// id: an identifier in decimal, "" if absent or 0.
func (c champs) id(n int) string {
	if v := c.u(n); v != 0 {
		return strconv.FormatUint(v, 10)
	}
	return ""
}

func (c champs) octets(n int) []byte {
	if l := c[n]; len(l) > 0 {
		return l[0].b
	}
	return nil
}

// m: a nested message (empty if absent or unreadable).
func (c champs) m(n int) champs {
	if l := c[n]; len(l) > 0 && l[0].texte {
		if r, err := lireChamps(l[0].b); err == nil {
			return r
		}
	}
	return champs{}
}

// l: the repeated nested messages; the unreadable ones are skipped.
func (c champs) l(n int) []champs {
	var r []champs
	for _, v := range c[n] {
		if !v.texte {
			continue
		}
		if m, err := lireChamps(v.b); err == nil {
			r = append(r, m)
		}
	}
	return r
}

// ---- Writing ----

type ecrit []byte

func (e ecrit) u(n int, v uint64) ecrit {
	return protowire.AppendVarint(protowire.AppendTag(e, protowire.Number(n), protowire.VarintType), v)
}

func (e ecrit) s(n int, v string) ecrit {
	return protowire.AppendString(protowire.AppendTag(e, protowire.Number(n), protowire.BytesType), v)
}

func (e ecrit) m(n int, v ecrit) ecrit {
	return protowire.AppendBytes(protowire.AppendTag(e, protowire.Number(n), protowire.BytesType), v)
}

// kv: a {1: key, 2: value} pair (metadata, tags).
func (e ecrit) kv(n int, cle, val string) ecrit {
	return e.m(n, ecrit{}.s(1, cle).s(2, val))
}

// ---- LZ4 ----

// lz4Bloc: a raw LZ4 block (the socket's « __lz4 » frames). The size isn't
// announced: the output grows, up to « limite ».
func lz4Bloc(src []byte, limite int) ([]byte, error) {
	err := errors.New("bloc LZ4 illisible")
	var dst []byte
	i := 0
	longueur := func(n int) (int, bool) {
		if n < 15 {
			return n, true
		}
		for {
			if i >= len(src) || n > limite {
				return 0, false
			}
			b := int(src[i])
			i++
			n += b
			if b != 255 {
				return n, true
			}
		}
	}
	for i < len(src) {
		jeton := src[i]
		i++
		lit, ok := longueur(int(jeton >> 4))
		if !ok || lit > len(src)-i || len(dst)+lit > limite {
			return nil, err
		}
		dst = append(dst, src[i:i+lit]...)
		i += lit
		if i == len(src) {
			return dst, nil // the last sequence only has literals
		}
		if i+2 > len(src) {
			return nil, err
		}
		recul := int(src[i]) | int(src[i+1])<<8
		i += 2
		n, ok := longueur(int(jeton & 15))
		n += 4
		if !ok || recul == 0 || recul > len(dst) || len(dst)+n > limite {
			return nil, err
		}
		for range n { // byte by byte: the copy may overlap itself
			dst = append(dst, dst[len(dst)-recul])
		}
	}
	return dst, nil
}
