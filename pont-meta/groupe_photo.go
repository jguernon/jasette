package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"

	_ "image/gif"
	_ "image/png"
)

// The photo given to « create_group » or « set_group_photo » (same file in
// every bridge that applies it, PROTOCOLE.md §5.6 bis and ter): the image
// uploaded by the client (`put`), re-encoded as a square JPEG of the size
// the service wants.
// The client already sends a square JPEG of 640 px at most, but anything
// readable is accepted: centre crop, resize, white under transparency.

// Beyond this, the file is not even read.
const maxOctetsPhotoSource = 25 << 20

// Beyond this many pixels, the image is not decoded (memory).
const maxPixelsPhotoSource = 40_000_000

// photoGroupe: the uploaded image at `chemin`, as a cote×cote JPEG of at
// most maxOctets bytes.
func photoGroupe(chemin string, cote, maxOctets int) ([]byte, error) {
	st, err := os.Stat(chemin)
	if err != nil {
		return nil, errors.New("fichier introuvable")
	}
	if st.Size() > maxOctetsPhotoSource {
		return nil, errors.New("image trop lourde")
	}
	data, err := os.ReadFile(chemin)
	if err != nil {
		return nil, errors.New("fichier illisible")
	}
	return preparerPhoto(data, cote, maxOctets)
}

// preparerPhoto: any image (JPEG, PNG, GIF) as a cote×cote JPEG
// (centre crop) of at most maxOctets bytes (0: no limit).
func preparerPhoto(data []byte, cote, maxOctets int) ([]byte, error) {
	if cote <= 0 {
		return nil, errors.New("taille de photo invalide")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("format d'image non reconnu (JPEG ou PNG attendu)")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxPixelsPhotoSource {
		return nil, errors.New("image trop grande")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("image illisible : %w", err)
	}
	carre := carreCentre(src.Bounds())
	// On white (JPEG has no transparency), from the square's corner.
	plat := image.NewRGBA(image.Rect(0, 0, carre.Dx(), carre.Dy()))
	draw.Draw(plat, plat.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(plat, plat.Bounds(), src, carre.Min, draw.Over)
	img := redimensionner(plat, cote)
	for q := 90; q >= 40; q -= 10 {
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
			return nil, fmt.Errorf("encodage JPEG : %w", err)
		}
		if maxOctets <= 0 || buf.Len() <= maxOctets {
			return buf.Bytes(), nil
		}
	}
	return nil, errors.New("image trop lourde, même compressée")
}

// carreCentre: the largest square centred in r.
func carreCentre(r image.Rectangle) image.Rectangle {
	c := min(r.Dx(), r.Dy())
	x := r.Min.X + (r.Dx()-c)/2
	y := r.Min.Y + (r.Dy()-c)/2
	return image.Rect(x, y, x+c, y+c)
}

// One source pixel's weight in a destination pixel.
type apport struct {
	i int
	w float32
}

// apports: for each of the dst pixels of a line, the source pixels that
// make it up (area average when shrinking, linear when enlarging).
func apports(src, dst int) [][]apport {
	out := make([][]apport, dst)
	echelle := float64(src) / float64(dst)
	for d := range out {
		if echelle >= 1 {
			debut, fin := float64(d)*echelle, float64(d+1)*echelle
			var total float32
			for s := int(debut); s < src && float64(s) < fin; s++ {
				w := float32(min(fin, float64(s+1)) - max(debut, float64(s)))
				if w > 0 {
					out[d] = append(out[d], apport{s, w})
					total += w
				}
			}
			for k := range out[d] {
				out[d][k].w /= total
			}
			continue
		}
		x := (float64(d)+0.5)*echelle - 0.5
		x = max(0, min(x, float64(src-1)))
		a := int(x)
		f := float32(x - float64(a))
		if a+1 < src && f > 0 {
			out[d] = []apport{{a, 1 - f}, {a + 1, f}}
		} else {
			out[d] = []apport{{a, 1}}
		}
	}
	return out
}

// redimensionner: a square image (bounds from 0,0) as cote×cote pixels,
// in two passes (lines, then columns).
func redimensionner(src *image.RGBA, cote int) *image.RGBA {
	l, h := src.Rect.Dx(), src.Rect.Dy()
	if l == cote && h == cote {
		return src
	}
	ax, ay := apports(l, cote), apports(h, cote)
	// Pass 1: each line to cote pixels (4 channels).
	mi := make([]float32, cote*h*4)
	for y := 0; y < h; y++ {
		ligne := src.Pix[y*src.Stride:]
		for x, ap := range ax {
			var r, g, b, a float32
			for _, p := range ap {
				o := p.i * 4
				r += float32(ligne[o]) * p.w
				g += float32(ligne[o+1]) * p.w
				b += float32(ligne[o+2]) * p.w
				a += float32(ligne[o+3]) * p.w
			}
			o := (y*cote + x) * 4
			mi[o], mi[o+1], mi[o+2], mi[o+3] = r, g, b, a
		}
	}
	// Pass 2: each column to cote pixels.
	out := image.NewRGBA(image.Rect(0, 0, cote, cote))
	for y, ap := range ay {
		for x := 0; x < cote; x++ {
			var v [4]float32
			for _, p := range ap {
				o := (p.i*cote + x) * 4
				for c := range v {
					v[c] += mi[o+c] * p.w
				}
			}
			o := y*out.Stride + x*4
			for c := range v {
				out.Pix[o+c] = uint8(max(0, min(255, v[c]+0.5)))
			}
		}
	}
	return out
}

// texteEchecPhoto: the error shown when the group exists but its photo
// could not be set.
func texteEchecPhoto(err error) error {
	return fmt.Errorf("Groupe créé, mais la photo n'a pas pu être mise : %w", err)
}

// texteEchecChangerPhoto: the error shown when an existing group's photo
// could not be changed (set_group_photo).
func texteEchecChangerPhoto(err error) error {
	return fmt.Errorf("La photo du groupe n'a pas pu être changée : %w", err)
}
