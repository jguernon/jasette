package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/url"
	"os"
	"strings"
	"testing"
)

func pngTest(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// fauxWeb: answers from a map (no network), and notes what was asked.
func fauxWeb(pages map[string][]byte, demandes *[]string) obtenirFunc {
	return func(_ context.Context, adresse string, max int64) ([]byte, *url.URL, error) {
		*demandes = append(*demandes, adresse)
		b, ok := pages[adresse]
		if !ok {
			return nil, nil, errors.New("HTTP 404")
		}
		if int64(len(b)) > max {
			return nil, nil, errors.New("trop gros")
		}
		u, _ := url.Parse(adresse)
		return b, u, nil
	}
}

func TestMemeNom(t *testing.T) {
	for _, c := range []struct {
		org, cand string
		ok        bool
	}{
		{"Desjardins", "Fédération des caisses Desjardins du Québec", true},
		{"Hydro-Québec", "Hydro Quebec", true},
		{"Mouvement Desjardins", "Desjardins", false},
		{"Bell", "Bellwether Games", false},
		{"Desjardins", "Banque Nationale", false},
		{"Postes Canada", "Canada", false},
	} {
		if memeNom(c.org, c.cand) != c.ok {
			t.Errorf("memeNom(%q, %q) != %v", c.org, c.cand, c.ok)
		}
	}
}

func TestChercherIconeAppStore(t *testing.T) {
	app := `{"results":[{"trackName":"Jeu de cartes","sellerName":"Autre inc.","artworkUrl512":"https://is1.mzstatic.com/autre.jpg"},{"trackName":"Desjardins - Services mobiles","sellerName":"Desjardins Group","artworkUrl512":"https://is1.mzstatic.com/desjardins.jpg"}]}`
	var demandes []string
	web := fauxWeb(map[string][]byte{
		"https://itunes.apple.com/search?country=ca&entity=software&limit=3&term=Desjardins": []byte(app),
		"https://is1.mzstatic.com/desjardins.jpg":                                            pngTest(t, 512, 512, color.RGBA{0, 128, 0, 255}),
		"https://is1.mzstatic.com/autre.jpg":                                                 pngTest(t, 512, 512, color.Black),
	}, &demandes)
	img := chercherIcone(context.Background(), web, "Desjardins", "desjardins.com")
	if img == nil {
		t.Fatalf("aucune icône ; demandes : %v", demandes)
	}
	if r, g, _, _ := img.At(10, 10).RGBA(); r != 0 || g>>8 != 128 {
		t.Fatal("pas l'icône de l'app de Desjardins")
	}
	for _, d := range demandes {
		if strings.Contains(d, "autre") || strings.Contains(d, "wikipedia") || strings.Contains(d, "desjardins.com") {
			t.Errorf("demande inutile : %s", d)
		}
	}
}

func TestChercherIconeWikidataPuisSite(t *testing.T) {
	resume := `{"type":"standard","title":"Hydro-Québec","wikibase_item":"Q1137013","originalimage":{"source":"https://upload.wikimedia.org/siege.jpg"}}`
	donnees := `{"entities":{"Q1137013":{"claims":{"P154":[{"rank":"normal","mainsnak":{"datavalue":{"value":"Hydro-Québec logo.png"}}}]}}}}`
	logo := "https://commons.wikimedia.org/wiki/Special:FilePath/Hydro-Qu%C3%A9bec%20logo.png?width=512"
	pages := map[string][]byte{
		"https://itunes.apple.com/search?country=ca&entity=software&limit=3&term=Hydro-Qu%C3%A9bec": []byte(`{"results":[]}`),
		"https://fr.wikipedia.org/api/rest_v1/page/summary/Hydro-Qu%C3%A9bec?redirect=true":         []byte(resume),
		"https://www.wikidata.org/wiki/Special:EntityData/Q1137013.json":                            []byte(donnees),
		logo: pngTest(t, 600, 200, color.RGBA{0, 0, 255, 255}),
	}
	var demandes []string
	img := chercherIcone(context.Background(), fauxWeb(pages, &demandes), "Hydro-Québec", "hydroquebec.com")
	if img == nil {
		t.Fatalf("aucune icône ; demandes : %v", demandes)
	}
	// A wide logo: whole, centered, on white.
	a := avatarCarre(img)
	if a.Bounds().Dx() != 512 || a.Bounds().Dy() != 512 {
		t.Fatal("pas 512 × 512")
	}
	if r, g, b, _ := a.At(256, 20).RGBA(); r>>8 != 255 || g>>8 != 255 || b>>8 != 255 {
		t.Fatal("le haut devrait être blanc")
	}
	if r, _, b, _ := a.At(256, 256).RGBA(); r>>8 > 10 || b>>8 < 240 {
		t.Fatal("le centre devrait être le logo")
	}

	// No logo, no article image: the site's largest PNG icon.
	delete(pages, logo)
	pages["https://fr.wikipedia.org/api/rest_v1/page/summary/Hydro-Qu%C3%A9bec?redirect=true"] = []byte(`{"type":"disambiguation","title":"Hydro-Québec"}`)
	pages["https://hydroquebec.com/"] = []byte(`<html><head><link rel="icon" href="/favicon.ico"><link rel="icon" type="image/png" sizes="32x32" href="/p32.png"><link rel="icon" sizes="192x192" href="/p192.png"><meta property="og:image" content="/banniere.png"></head><body></body></html>`)
	pages["https://hydroquebec.com/p32.png"] = pngTest(t, 32, 32, color.Black)
	pages["https://hydroquebec.com/p192.png"] = pngTest(t, 192, 192, color.RGBA{255, 0, 0, 255})
	pages["https://hydroquebec.com/banniere.png"] = pngTest(t, 1200, 630, color.Black)
	demandes = nil
	img = chercherIcone(context.Background(), fauxWeb(pages, &demandes), "Hydro-Québec", "hydroquebec.com")
	if img == nil || img.Bounds().Dx() != 192 {
		t.Fatalf("pas l'icône 192 ; demandes : %v", demandes)
	}
	if demandes[len(demandes)-1] != "https://hydroquebec.com/p192.png" {
		t.Fatalf("ordre : %v", demandes)
	}

	// Only a wide og:image and a tiny icon: nothing.
	delete(pages, "https://hydroquebec.com/p192.png")
	if img := chercherIcone(context.Background(), fauxWeb(pages, &demandes), "Hydro-Québec", "hydroquebec.com"); img != nil {
		t.Fatal("une bannière ou une icône 32 px ne fait pas un avatar")
	}
}

func TestLiensIcones(t *testing.T) {
	base, _ := url.Parse("https://exemple.com/fr/")
	l := liensIcones([]byte(`<head><link rel="apple-touch-icon" href="touch.png"><link rel="shortcut icon" href="/f.svg"><link rel="icon" sizes="16x16 512x512" href="//cdn.exemple.com/g.png"><meta name="og:image" content="https://exemple.com/og.jpg"></head>`), base)
	var adresses []string
	for _, c := range l {
		adresses = append(adresses, c.adresse)
	}
	attendu := "https://cdn.exemple.com/g.png https://exemple.com/fr/touch.png https://exemple.com/og.jpg"
	if strings.Join(adresses, " ") != attendu || !l[2].photo {
		t.Fatalf("%v", adresses)
	}
}

func TestGarderIcone(t *testing.T) {
	t.Setenv("JASETTE_DATA", t.TempDir())
	t.Setenv("JASETTE_MEDIA", t.TempDir())
	img, _, _ := image.Decode(bytes.NewReader(pngTest(t, 300, 200, color.RGBA{0, 0, 0, 0})))
	chemin, err := garderIcone(img)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(chemin)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	j, err := jpeg.Decode(f)
	if err != nil || j.Bounds().Dx() != 512 || j.Bounds().Dy() != 512 {
		t.Fatalf("pas un JPEG 512 : %v", err)
	}
	// Transparent: on white.
	if r, _, _, _ := j.At(5, 5).RGBA(); r>>8 < 240 {
		t.Fatal("transparence pas sur blanc")
	}
	if photoProposee(chemin) != chemin || photoProposee(chemin+".absent") != "" {
		t.Fatal("photoProposee")
	}
	// Offered in a point: in the analysis while on disk.
	a := filtrerPoints("conv-test-icone", AnalyseContexte{Pertinent: true, Points: []PointContexte{{Genre: "provenance", Texte: "x", ContactNom: "X", ContactPhoto: chemin + ".absent"}}})
	if len(a.Points) != 1 || a.Points[0].ContactPhoto != "" || a.Points[0].ContactNom != "X" {
		t.Fatalf("%+v", a)
	}
}
