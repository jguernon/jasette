package main

// The demo's files, drawn at startup (demo mode, demo.go): avatars (initials
// on a colored gradient, never a real person), three photos (a lake, a
// sunset, an abstract painting) and a short voice message (a few soft
// notes). Under <media>/demo, served by `get` like any media.

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"path/filepath"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func dossierFichiersDemo() string { return filepath.Join(mediaDir(), dossierMediaDem) }

// avatarsDemo: name → initials (French; en: English when the displayed
// name differs, e.g. « Saturday hike » → SH), two colors (gradient).
var avatarsDemo = map[string]struct {
	lettres, en string
	a, b        uint32
}{
	"alex":      {"A", "", 0x6366f1, 0x8b5cf6},
	"maya":      {"M", "", 0x0ea5e9, 0x22d3ee},
	"rando":     {"RS", "SH", 0x16a34a, 0x84cc16},
	"photo":     {"CP", "PC", 0xf59e0b, 0xef4444},
	"noah":      {"N", "", 0x14b8a6, 0x0ea5e9},
	"famille":   {"F", "", 0xf97316, 0xfacc15},
	"collectif": {"CQ", "NC", 0x22c55e, 0x14b8a6},
	"lea":       {"L", "", 0xa855f7, 0xec4899},
	"camille":   {"C", "", 0xf43f5e, 0xfb923c},
	"ines":      {"I", "", 0x8b5cf6, 0x6366f1},
	"biblio":    {"B", "N", 0x0f766e, 0x65a30d},
	"jules":     {"J", "", 0x2563eb, 0x7c3aed},
	"cuisine":   {"RD", "SR", 0xea580c, 0xdc2626},
	"sam":       {"S", "", 0x059669, 0x10b981},
	"atelier":   {"AV", "BW", 0x475569, 0x0ea5e9},
	"reseau":    {"#", "", 0x334155, 0x64748b},
	"robin":     {"R", "", 0xd946ef, 0x8b5cf6},
}

// lettresDemo: the avatar's initials in the demo's language, and whether
// they are the English ones (then a file of their own).
func lettresDemo(nom string) (string, bool) {
	a := avatarsDemo[nom]
	if langueDemo == "en" && a.en != "" {
		return a.en, true
	}
	return a.lettres, false
}

// avatarDemo, photoDemo: the paths of the drawn files ("vocal": the voice message).
func avatarDemo(nom string) string {
	if _, en := lettresDemo(nom); en {
		nom += "-en"
	}
	return filepath.Join(dossierFichiersDemo(), "avatars", nom+".png")
}

func photoDemo(nom string) string {
	if nom == "vocal" {
		return filepath.Join(dossierFichiersDemo(), "vocal.wav")
	}
	return filepath.Join(dossierFichiersDemo(), "photos", nom+".jpg")
}

func genererFichiersDemo() error {
	for _, d := range []string{"avatars", "photos", "envois"} {
		if err := os.MkdirAll(filepath.Join(dossierFichiersDemo(), d), 0o700); err != nil {
			return err
		}
	}
	tt, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return err
	}
	for nom, a := range avatarsDemo {
		chemin := avatarDemo(nom)
		if _, err := os.Stat(chemin); err == nil {
			continue
		}
		lettres, _ := lettresDemo(nom)
		img := dessinerAvatar(tt, lettres, a.a, a.b)
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			return err
		}
		if err := os.WriteFile(chemin, b.Bytes(), 0o600); err != nil {
			return err
		}
	}
	photos := map[string]func() image.Image{
		"lac":     func() image.Image { return dessinerPaysage(false) },
		"coucher": func() image.Image { return dessinerPaysage(true) },
		"tableau": dessinerTableau,
	}
	for nom, f := range photos {
		chemin := photoDemo(nom)
		if _, err := os.Stat(chemin); err == nil {
			continue
		}
		var b bytes.Buffer
		if err := jpeg.Encode(&b, f(), &jpeg.Options{Quality: 85}); err != nil {
			return err
		}
		if err := os.WriteFile(chemin, b.Bytes(), 0o600); err != nil {
			return err
		}
	}
	if _, err := os.Stat(photoDemo("vocal")); err != nil {
		if err := os.WriteFile(photoDemo("vocal"), vocalDemo(), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func rgb(c uint32) (float64, float64, float64) {
	return float64(c >> 16 & 0xff), float64(c >> 8 & 0xff), float64(c & 0xff)
}

func melange(a, b uint32, t float64) color.RGBA {
	ar, ag, ab := rgb(a)
	br, bg, bb := rgb(b)
	return color.RGBA{uint8(ar + (br-ar)*t), uint8(ag + (bg-ag)*t), uint8(ab + (bb-ab)*t), 255}
}

func dessinerAvatar(tt *opentype.Font, lettres string, a, b uint32) image.Image {
	const n = 256
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			img.SetRGBA(x, y, melange(a, b, float64(x+y)/float64(2*n-2)))
		}
	}
	taille := 120.0
	if len([]rune(lettres)) > 1 {
		taille = 92
	}
	face, err := opentype.NewFace(tt, &opentype.FaceOptions{Size: taille, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return img
	}
	defer face.Close()
	dr := &font.Drawer{Dst: img, Src: image.NewUniform(color.RGBA{255, 255, 255, 240}), Face: face}
	largeur := dr.MeasureString(lettres)
	m := face.Metrics()
	hauteur := m.Ascent - m.Descent/2
	dr.Dot = fixed.Point26_6{
		X: (fixed.I(n) - largeur) / 2,
		Y: (fixed.I(n)+hauteur)/2 - m.Descent/2,
	}
	dr.DrawString(lettres)
	return img
}

// dessinerPaysage: sky, sun, two mountain ranges and their reflection in a
// lake. coucher: sunset colors.
func dessinerPaysage(coucher bool) image.Image {
	const l, h = 1200, 800
	img := image.NewRGBA(image.Rect(0, 0, l, h))
	ciel1, ciel2 := uint32(0x5fa8e8), uint32(0xd8ecfa)
	mont1, mont2 := uint32(0x5b6f8a), uint32(0x2f4a3a)
	eau := uint32(0x2b6ca3)
	soleil := uint32(0xfff4c2)
	sx, sy, sr := 860.0, 210.0, 60.0
	if coucher {
		ciel1, ciel2 = 0x3b2a6b, 0xff9a5a
		mont1, mont2 = 0x5a3d6e, 0x2a1f3d
		eau = 0x4a3570
		soleil = 0xffd27a
		sy = 430
		sr = 80
	}
	horizon := 500
	crete1 := func(x float64) float64 {
		return 330 + 60*math.Sin(x/170) + 35*math.Sin(x/63+1.3) + 12*math.Sin(x/23)
	}
	crete2 := func(x float64) float64 {
		return 410 + 40*math.Sin(x/120+2) + 22*math.Sin(x/47+0.4) + 8*math.Sin(x/17)
	}
	pixel := func(x, y float64) color.RGBA {
		if y < crete1(x) {
			c := melange(ciel1, ciel2, y/float64(horizon))
			if d := math.Hypot(x-sx, y-sy); d < sr {
				return melange(soleil, soleil, 0)
			} else if d < sr*2.2 {
				// The halo around the sun.
				return melange(uint32(c.R)<<16|uint32(c.G)<<8|uint32(c.B), soleil, 0.35*(1-(d-sr)/(sr*1.2)))
			}
			return c
		}
		if y < crete2(x) {
			return melange(mont1, ciel2, 0.15*(1-(y-crete1(x))/200))
		}
		return melange(mont2, mont1, math.Max(0, (y-crete2(x))/120)*0.3)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < l; x++ {
			fx, fy := float64(x), float64(y)
			if y < horizon {
				img.SetRGBA(x, y, pixel(fx, fy))
				continue
			}
			// The lake: the scene mirrored, rippled, tinted with water.
			miroir := float64(2*horizon - y)
			ondule := 4 * math.Sin(fy/3.1+fx/90)
			c := pixel(fx+ondule, math.Max(0, miroir))
			profondeur := (fy - float64(horizon)) / float64(h-horizon)
			cc := uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
			img.SetRGBA(x, y, melange(cc, eau, 0.35+0.4*profondeur))
		}
	}
	return img
}

// dessinerTableau: soft overlapping circles on a cream canvas.
func dessinerTableau() image.Image {
	const l, h = 1000, 1000
	img := image.NewRGBA(image.Rect(0, 0, l, h))
	fond := uint32(0xf6efe4)
	type rond struct {
		x, y, r float64
		c       uint32
	}
	ronds := []rond{
		{320, 330, 260, 0xf28482}, {640, 380, 230, 0x84a59d}, {470, 650, 280, 0xf6bd60},
		{760, 720, 170, 0x7b9acc}, {230, 760, 150, 0xb56576}, {760, 210, 120, 0xe5989b},
	}
	for y := 0; y < h; y++ {
		for x := 0; x < l; x++ {
			c := melange(fond, 0xeadfcc, float64(y)/h)
			cc := uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
			for _, o := range ronds {
				d := math.Hypot(float64(x)-o.x, float64(y)-o.y)
				if d < o.r {
					bord := math.Min(1, (o.r-d)/18)
					cc2 := melange(cc, o.c, 0.62*bord)
					cc = uint32(cc2.R)<<16 | uint32(cc2.G)<<8 | uint32(cc2.B)
				}
			}
			// A little canvas grain.
			g := (math.Sin(float64(x)*1.7) + math.Sin(float64(y)*2.3)) * 2
			r, gg, b := rgb(cc)
			img.SetRGBA(x, y, color.RGBA{borne(r + g), borne(gg + g), borne(b + g), 255})
		}
	}
	return img
}

func borne(v float64) uint8 { return uint8(math.Max(0, math.Min(255, v))) }

// vocalDemo: a 16 kHz mono WAV, about 4 s, a few soft notes (no voice).
func vocalDemo() []byte {
	const freq = 16000
	notes := []float64{523.25, 659.25, 783.99, 659.25, 698.46, 587.33, 523.25}
	parNote := freq * 55 / 100
	echantillons := make([]int16, 0, len(notes)*parNote)
	for _, f := range notes {
		for i := 0; i < parNote; i++ {
			t := float64(i) / freq
			env := math.Min(1, t*30) * math.Exp(-t*3.2)
			v := 0.32 * env * (math.Sin(2*math.Pi*f*t) + 0.3*math.Sin(4*math.Pi*f*t))
			echantillons = append(echantillons, int16(v*32767))
		}
	}
	var b bytes.Buffer
	donnees := len(echantillons) * 2
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(36+donnees))
	b.WriteString("WAVEfmt ")
	binary.Write(&b, binary.LittleEndian, uint32(16))
	binary.Write(&b, binary.LittleEndian, uint16(1)) // PCM
	binary.Write(&b, binary.LittleEndian, uint16(1)) // mono
	binary.Write(&b, binary.LittleEndian, uint32(freq))
	binary.Write(&b, binary.LittleEndian, uint32(freq*2))
	binary.Write(&b, binary.LittleEndian, uint16(2))
	binary.Write(&b, binary.LittleEndian, uint16(16))
	b.WriteString("data")
	binary.Write(&b, binary.LittleEndian, uint32(donnees))
	binary.Write(&b, binary.LittleEndian, echantillons)
	return b.Bytes()
}

// dureeVocalDemo: in seconds (7 notes of 0.55 s).
const dureeVocalDemo = 3.85
