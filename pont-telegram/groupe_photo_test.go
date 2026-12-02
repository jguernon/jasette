package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An image w×h: red on the left half, blue on the right; the top-left
// corner transparent.
func imageEssai(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{255, 0, 0, 255}
			if x >= w/2 {
				c = color.NRGBA{0, 0, 255, 255}
			}
			if x < 4 && y < 4 {
				c = color.NRGBA{0, 0, 0, 0}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func pngEssai(t *testing.T, w, h int) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, imageEssai(w, h)); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func decoderJPEG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("pas un JPEG : %v", err)
	}
	return img
}

func TestCarreCentre(t *testing.T) {
	if r := carreCentre(image.Rect(0, 0, 300, 200)); r != image.Rect(50, 0, 250, 200) {
		t.Fatalf("paysage : %v", r)
	}
	if r := carreCentre(image.Rect(10, 10, 110, 310)); r != image.Rect(10, 110, 110, 210) {
		t.Fatalf("portrait : %v", r)
	}
}

func TestApports(t *testing.T) {
	for _, c := range [][2]int{{1000, 640}, {640, 640}, {100, 640}, {3, 1}, {1, 5}} {
		for d, ap := range apports(c[0], c[1]) {
			var total float32
			for _, p := range ap {
				if p.i < 0 || p.i >= c[0] {
					t.Fatalf("%v : pixel %d hors source (%d)", c, d, p.i)
				}
				total += p.w
			}
			if total < 0.999 || total > 1.001 {
				t.Fatalf("%v : pixel %d, poids %v", c, d, total)
			}
		}
	}
}

func TestPreparerPhoto(t *testing.T) {
	for _, taille := range [][2]int{{1000, 800}, {300, 200}, {640, 640}, {50, 90}} {
		out, err := preparerPhoto(pngEssai(t, taille[0], taille[1]), 640, 0)
		if err != nil {
			t.Fatalf("%v : %v", taille, err)
		}
		img := decoderJPEG(t, out)
		if b := img.Bounds(); b.Dx() != 640 || b.Dy() != 640 {
			t.Fatalf("%v : %v au lieu de 640×640", taille, b)
		}
		// Left red, right blue (centre crop keeps both halves).
		r, _, b, _ := img.At(100, 320).RGBA()
		if r>>8 < 200 || b>>8 > 60 {
			t.Fatalf("%v : gauche pas rouge (%d, %d)", taille, r>>8, b>>8)
		}
		r, _, b, _ = img.At(540, 320).RGBA()
		if b>>8 < 200 || r>>8 > 60 {
			t.Fatalf("%v : droite pas bleue (%d, %d)", taille, r>>8, b>>8)
		}
	}
	// Transparency becomes white (the corner of an image already square).
	out, err := preparerPhoto(pngEssai(t, 64, 64), 64, 0)
	if err != nil {
		t.Fatal(err)
	}
	if r, g, b, _ := decoderJPEG(t, out).At(1, 1).RGBA(); r>>8 < 200 || g>>8 < 200 || b>>8 < 200 {
		t.Fatalf("transparence pas blanche : %d %d %d", r>>8, g>>8, b>>8)
	}
	// A JPEG goes through as well.
	var j bytes.Buffer
	_ = jpeg.Encode(&j, imageEssai(500, 500), nil)
	if out, err := preparerPhoto(j.Bytes(), 320, 0); err != nil || decoderJPEG(t, out).Bounds().Dx() != 320 {
		t.Fatalf("JPEG : %v", err)
	}
}

func TestPreparerPhotoRefus(t *testing.T) {
	if _, err := preparerPhoto([]byte("pas une image"), 640, 0); err == nil {
		t.Fatal("du texte doit être refusé")
	}
	if _, err := preparerPhoto(pngEssai(t, 10, 10), 0, 0); err == nil {
		t.Fatal("une taille nulle doit être refusée")
	}
	if _, err := preparerPhoto(pngEssai(t, 300, 300), 640, 100); err == nil {
		t.Fatal("une limite impossible doit être refusée")
	}
	// The size limit lowers the quality rather than refusing.
	grand, _ := preparerPhoto(pngEssai(t, 300, 300), 640, 0)
	if out, err := preparerPhoto(pngEssai(t, 300, 300), 640, len(grand)-1); err != nil || len(out) >= len(grand) {
		t.Fatalf("limite : %v (%d ≥ %d)", err, len(out), len(grand))
	}
}

func TestPhotoGroupe(t *testing.T) {
	dir := t.TempDir()
	if _, err := photoGroupe(filepath.Join(dir, "absent.jpg"), 640, 0); err == nil {
		t.Fatal("un fichier absent doit être refusé")
	}
	f := filepath.Join(dir, "photo.png")
	if err := os.WriteFile(f, pngEssai(t, 200, 100), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := photoGroupe(f, 640, 0)
	if err != nil || decoderJPEG(t, out).Bounds().Dx() != 640 {
		t.Fatalf("photo : %v", err)
	}
	if e := texteEchecPhoto(os.ErrNotExist).Error(); !strings.HasPrefix(e, "Groupe créé, mais la photo") {
		t.Fatalf("texte : %q", e)
	}
	if e := texteEchecChangerPhoto(os.ErrNotExist).Error(); !strings.HasPrefix(e, "La photo du groupe n'a pas pu être changée : ") {
		t.Fatalf("texte : %q", e)
	}
}
