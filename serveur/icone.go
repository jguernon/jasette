package main

// The picture proposed with a provenance point (provenance.go): the icon of
// the organisation Claude identified, found on the internet, in this order:
//  1. its app's icon on the App Store (iTunes Search API, square, 512 px);
//  2. Wikipedia (fr, then en): the logo of its Wikidata item (P154), else
//     the article's image;
//  3. its own site: /apple-touch-icon.png, the largest <link rel=icon>,
//     then og:image.
// Only the organisation's public name and domain go to these services,
// never the number or the message. Same safeguards as link previews
// (apercus.go: no private address, 5 s per request), at most 5 MiB per
// image. The result is kept like a custom contact photo
// (<media>/contacts, contacts_perso.go), so the clients can put its path
// in `contacts_perso` as is.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/image/draw"
	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
	"golang.org/x/text/unicode/norm"
)

const (
	iconeDelaiTotal = 25 * time.Second
	iconeImageMax   = 5 << 20 // max image downloaded
	iconeJSONMax    = 1 << 20 // max API answer read
	iconeCote       = 512     // the kept picture: 512 × 512 JPEG
	iconeCoteMin    = 64      // a smaller icon would look blurred
	// Wikimedia asks automated clients for a User-Agent of their own.
	iconeUA = "Jasette-serveur/1.0 (icon lookup)"
)

// obtenirFunc: the body of a GET (at most `max` bytes) and the final
// address after redirects. Injected in tests (no network).
type obtenirFunc func(ctx context.Context, adresse string, max int64) ([]byte, *url.URL, error)

// obtenirWeb: a GET with the link previews' client (no private address).
func obtenirWeb(ctx context.Context, adresse string, max int64) ([]byte, *url.URL, error) {
	u, err := normaliserURL(adresse)
	if err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	ua := apercuUA
	if h := u.Hostname(); h == "wikidata.org" || strings.HasSuffix(h, ".wikipedia.org") || strings.HasSuffix(h, ".wikimedia.org") || strings.HasSuffix(h, ".wikidata.org") {
		ua = iconeUA
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept-Language", "fr-CA,fr;q=0.9,en;q=0.8")
	rep, err := clientApercus.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer rep.Body.Close()
	if rep.StatusCode/100 != 2 {
		return nil, nil, fmt.Errorf("HTTP %d", rep.StatusCode)
	}
	corps, err := io.ReadAll(io.LimitReader(rep.Body, max+1))
	if err != nil {
		return nil, nil, err
	}
	if int64(len(corps)) > max {
		return nil, nil, errors.New("trop gros")
	}
	return corps, rep.Request.URL, nil
}

// iconeOrganisation: the kept picture's path for `nom` (site: its domain,
// may be empty), or "" when nothing suitable was found.
func iconeOrganisation(ctx context.Context, nom, site string) string {
	ctx, fin := context.WithTimeout(ctx, iconeDelaiTotal)
	defer fin()
	img := chercherIcone(ctx, obtenirWeb, nom, site)
	if img == nil {
		return ""
	}
	chemin, err := garderIcone(img)
	if err != nil {
		logf("contexte : icône de %q non gardée : %v", nom, err)
		return ""
	}
	return chemin
}

// chercherIcone: the first suitable picture, App Store, Wikipedia, then the site.
func chercherIcone(ctx context.Context, obtenir obtenirFunc, nom, site string) image.Image {
	if motsNom(nom) == nil {
		return nil
	}
	for _, adresse := range iconesAppStore(ctx, obtenir, nom) {
		if img := imageIcone(ctx, obtenir, adresse, false); img != nil {
			return img
		}
	}
	for _, adresse := range iconesWikipedia(ctx, obtenir, nom) {
		if img := imageIcone(ctx, obtenir, adresse, false); img != nil {
			return img
		}
	}
	if site != "" {
		for _, c := range iconesSite(ctx, obtenir, site) {
			if img := imageIcone(ctx, obtenir, c.adresse, c.photo); img != nil {
				return img
			}
		}
	}
	return nil
}

// ---- Names ----

// motsNom: lower case words without accents, « Hydro-Québec » → [hydro quebec].
func motsNom(s string) []string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	return strings.Fields(b.String())
}

// memeNom: the organisation's words appear, in order and together, among
// the candidate's (« Desjardins » in « Fédération des caisses Desjardins »).
// Not the other way around: « Canada » isn't « Postes Canada ».
func memeNom(organisation, candidat string) bool {
	a, b := motsNom(organisation), motsNom(candidat)
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	return suiteDans(a, b)
}

func suiteDans(petit, grand []string) bool {
	if strings.Join(petit, "") == strings.Join(grand, "") {
		return true
	}
	for i := 0; i+len(petit) <= len(grand); i++ {
		ok := true
		for j := range petit {
			if grand[i+j] != petit[j] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// ---- 1. App Store ----

// iconesAppStore: the artwork of the apps whose name or seller is the organisation's.
func iconesAppStore(ctx context.Context, obtenir obtenirFunc, nom string) []string {
	q := url.Values{"term": {nom}, "entity": {"software"}, "country": {"ca"}, "limit": {"3"}}
	corps, _, err := obtenir(ctx, "https://itunes.apple.com/search?"+q.Encode(), iconeJSONMax)
	if err != nil {
		return nil
	}
	return choisirAppStore(corps, nom)
}

func choisirAppStore(corps []byte, nom string) []string {
	var r struct {
		Results []struct {
			TrackName     string `json:"trackName"`
			SellerName    string `json:"sellerName"`
			ArtworkURL512 string `json:"artworkUrl512"`
		} `json:"results"`
	}
	if json.Unmarshal(corps, &r) != nil {
		return nil
	}
	var l []string
	for _, a := range r.Results {
		if a.ArtworkURL512 != "" && (memeNom(nom, a.SellerName) || memeNom(nom, a.TrackName)) {
			l = append(l, a.ArtworkURL512)
		}
	}
	return l
}

// ---- 2. Wikipedia and Wikidata ----

// iconesWikipedia: for the article named like the organisation (fr, then
// en), its Wikidata logo (P154), then its own image.
func iconesWikipedia(ctx context.Context, obtenir obtenirFunc, nom string) []string {
	titre := url.PathEscape(strings.ReplaceAll(strings.TrimSpace(nom), " ", "_"))
	for _, langue := range []string{"fr", "en"} {
		corps, _, err := obtenir(ctx, "https://"+langue+".wikipedia.org/api/rest_v1/page/summary/"+titre+"?redirect=true", iconeJSONMax)
		if err != nil {
			continue
		}
		resume, ok := lireResumeWikipedia(corps, nom)
		if !ok {
			continue
		}
		var l []string
		if resume.item != "" {
			if donnees, _, err := obtenir(ctx, "https://www.wikidata.org/wiki/Special:EntityData/"+resume.item+".json", iconeJSONMax*4); err == nil {
				if logo := logoWikidata(donnees, resume.item); logo != "" {
					l = append(l, "https://commons.wikimedia.org/wiki/Special:FilePath/"+url.PathEscape(logo)+"?width=512")
				}
			}
		}
		return append(l, resume.images...)
	}
	return nil
}

type resumeWikipedia struct {
	item   string
	images []string
}

// lireResumeWikipedia: an article (not a disambiguation page) whose title is the organisation's.
func lireResumeWikipedia(corps []byte, nom string) (resumeWikipedia, bool) {
	var r struct {
		Type          string `json:"type"`
		Title         string `json:"title"`
		WikibaseItem  string `json:"wikibase_item"`
		OriginalImage struct {
			Source string `json:"source"`
		} `json:"originalimage"`
		Thumbnail struct {
			Source string `json:"source"`
		} `json:"thumbnail"`
	}
	if json.Unmarshal(corps, &r) != nil || r.Type == "disambiguation" || !memeNom(nom, r.Title) {
		return resumeWikipedia{}, false
	}
	var res resumeWikipedia
	if len(r.WikibaseItem) > 1 && r.WikibaseItem[0] == 'Q' {
		if _, err := strconv.Atoi(r.WikibaseItem[1:]); err == nil {
			res.item = r.WikibaseItem
		}
	}
	for _, s := range []string{r.OriginalImage.Source, r.Thumbnail.Source} {
		// An SVG original can't be read here; its thumbnail (PNG) can.
		if s != "" && !strings.HasSuffix(strings.ToLower(s), ".svg") {
			res.images = append(res.images, s)
		}
	}
	return res, true
}

// logoWikidata: the file name of the item's « logo image » (P154), or "".
func logoWikidata(corps []byte, item string) string {
	var r struct {
		Entities map[string]struct {
			Claims map[string][]struct {
				Rank     string `json:"rank"`
				Mainsnak struct {
					Datavalue struct {
						Value json.RawMessage `json:"value"`
					} `json:"datavalue"`
				} `json:"mainsnak"`
			} `json:"claims"`
		} `json:"entities"`
	}
	if json.Unmarshal(corps, &r) != nil {
		return ""
	}
	e, ok := r.Entities[item]
	if !ok {
		return ""
	}
	choisi := ""
	for _, c := range e.Claims["P154"] {
		var fichier string
		if json.Unmarshal(c.Mainsnak.Datavalue.Value, &fichier) != nil || fichier == "" || c.Rank == "deprecated" {
			continue
		}
		if choisi == "" || c.Rank == "preferred" {
			choisi = fichier
		}
	}
	return choisi
}

// ---- 3. The organisation's site ----

type candidatIcone struct {
	adresse string
	taille  int
	// photo: og:image, a picture that may not be square.
	photo bool
}

// iconesSite: /apple-touch-icon.png, then the page's icons (largest
// first), then its og:image.
func iconesSite(ctx context.Context, obtenir obtenirFunc, site string) []candidatIcone {
	l := []candidatIcone{{adresse: "https://" + site + "/apple-touch-icon.png"}}
	corps, finale, err := obtenir(ctx, "https://"+site+"/", apercuHTMLMax)
	if err != nil {
		return l
	}
	return append(l, liensIcones(corps, finale)...)
}

// liensIcones: the <link rel=icon|apple-touch-icon> of a page, largest
// first (SVG and ICO left out: not readable here), then og:image.
func liensIcones(corps []byte, base *url.URL) []candidatIcone {
	var r io.Reader = bytes.NewReader(corps)
	if lr, err := charset.NewReader(r, "text/html"); err == nil {
		r = lr
	}
	z := html.NewTokenizer(r)
	var icones []candidatIcone
	og := ""
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			if tt == html.EndTagToken {
				if nom, _ := z.TagName(); string(nom) == "head" {
					break
				}
			}
			continue
		}
		nom, avecAttrs := z.TagName()
		tag := string(nom)
		if tag == "body" {
			break
		}
		if (tag != "link" && tag != "meta") || !avecAttrs {
			continue
		}
		a := map[string]string{}
		for {
			k, v, encore := z.TagAttr()
			a[strings.ToLower(string(k))] = strings.TrimSpace(string(v))
			if !encore {
				break
			}
		}
		if tag == "meta" {
			if p := strings.ToLower(cmpOr(a["property"], a["name"])); (p == "og:image" || p == "og:image:secure_url") && og == "" {
				og = a["content"]
			}
			continue
		}
		rel := " " + strings.ToLower(a["rel"]) + " "
		touch := strings.Contains(rel, " apple-touch-icon") // also apple-touch-icon-precomposed
		if !touch && !strings.Contains(rel, " icon ") {
			continue
		}
		href, typ := a["href"], strings.ToLower(a["type"])
		bas := strings.ToLower(href)
		if i := strings.IndexAny(bas, "?#"); i >= 0 {
			bas = bas[:i]
		}
		if href == "" || strings.HasSuffix(bas, ".svg") || strings.HasSuffix(bas, ".ico") || strings.Contains(typ, "svg") || strings.Contains(typ, "icon") {
			continue
		}
		taille := 0
		for _, s := range strings.Fields(strings.ToLower(a["sizes"])) {
			if l, _, ok := strings.Cut(s, "x"); ok {
				if n, err := strconv.Atoi(l); err == nil && n > taille {
					taille = n
				}
			}
		}
		if taille == 0 && touch {
			taille = 180 // Apple's default size
		}
		icones = append(icones, candidatIcone{adresse: href, taille: taille})
	}
	sort.SliceStable(icones, func(i, j int) bool { return icones[i].taille > icones[j].taille })
	if og != "" {
		icones = append(icones, candidatIcone{adresse: og, photo: true})
	}
	var l []candidatIcone
	for _, c := range icones {
		if base != nil {
			u, err := base.Parse(c.adresse)
			if err != nil || u.Scheme != "https" && u.Scheme != "http" {
				continue
			}
			c.adresse = u.String()
		}
		l = append(l, c)
	}
	return l
}

// ---- The picture ----

// imageIcone: the image at `adresse`, if readable and big enough. A
// photo (og:image) must be roughly square: a wide banner says nothing
// once in a round avatar.
func imageIcone(ctx context.Context, obtenir obtenirFunc, adresse string, photo bool) image.Image {
	if ctx.Err() != nil {
		return nil
	}
	corps, _, err := obtenir(ctx, adresse, iconeImageMax)
	if err != nil {
		return nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(corps))
	if err != nil || cfg.Width < iconeCoteMin || cfg.Height < iconeCoteMin || cfg.Width*cfg.Height > 40_000_000 {
		return nil
	}
	if photo && float64(max(cfg.Width, cfg.Height)) > 1.3*float64(min(cfg.Width, cfg.Height)) {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(corps))
	if err != nil {
		return nil
	}
	return img
}

// avatarCarre: 512 × 512 on a white background (JPEG has no transparency).
// A nearly square picture is cropped to its centered square; a wider or
// taller one (a wordmark logo) is fitted whole inside the circle the
// avatar shows, instead of losing its ends.
func avatarCarre(img image.Image) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, iconeCote, iconeCote))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src)
	if w <= 0 || h <= 0 {
		return dst
	}
	if float64(max(w, h)) <= 1.25*float64(min(w, h)) {
		c := min(w, h)
		x0, y0 := b.Min.X+(w-c)/2, b.Min.Y+(h-c)/2
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, image.Rect(x0, y0, x0+c, y0+c), draw.Over, nil)
		return dst
	}
	// Inside the circle: 84 % of the side for the long edge.
	k := 0.84 * float64(iconeCote) / float64(max(w, h))
	nw, nh := max(1, int(float64(w)*k)), max(1, int(float64(h)*k))
	x0, y0 := (iconeCote-nw)/2, (iconeCote-nh)/2
	draw.CatmullRom.Scale(dst, image.Rect(x0, y0, x0+nw, y0+nh), img, b, draw.Over, nil)
	return dst
}

// garderIcone: the picture as a custom contact photo,
// <media>/contacts/<sha256 (32 hex)>.jpg (like garderPhotoContact).
// Not named by a mark, it goes after a day (menagePhotosContacts) unless
// still offered (photoProposee).
func garderIcone(img image.Image) (string, error) {
	var sortie bytes.Buffer
	if err := jpeg.Encode(&sortie, avatarCarre(img), &jpeg.Options{Quality: 88}); err != nil {
		return "", err
	}
	h := sha256.Sum256(sortie.Bytes())
	dest := filepath.Join(photosContactsDir(), hex.EncodeToString(h[:])[:32]+".jpg")
	if _, err := os.Stat(dest); err == nil {
		now := time.Now()
		_ = os.Chtimes(dest, now, now)
		return dest, nil
	}
	if err := ecrireAtomique(dest, sortie.Bytes()); err != nil {
		return "", err
	}
	return dest, nil
}

// photoProposee: the offered picture if it is still there, refreshed so
// cleanup leaves it while a point offers it; "" otherwise.
func photoProposee(chemin string) string {
	if chemin == "" {
		return ""
	}
	if _, err := os.Stat(chemin); err != nil {
		return ""
	}
	now := time.Now()
	_ = os.Chtimes(chemin, now, now)
	return chemin
}
