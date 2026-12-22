package main

// Demo mode (`jasette-serveur -demo`, DEMO.md): a complete server whose
// bridges are simulated, for the app store reviewers and the screenshots.
//
// - Its own data folder (`-donnees`, default <XDG data>/jasette-demo),
//   never the user's: JASETTE_DATA and JASETTE_MEDIA are set to it before
//   anything reads them. A folder that is not empty and was not made by the
//   demo (no `.jasette-demo` file) is refused, and so is the normal data
//   folder or anything inside it.
// - Its own port (47900 unless -port is given).
// - Only the services with open protocols or official APIs for third-party
//   clients (servicesDemo); each one is a bridge inside the server
//   (demo_pont.go) with made-up conversations (demo_donnees.go), drawn
//   avatars and photos (demo_images.go). Nothing ever goes out on the
//   Internet: no bridge process, no link preview fetched, no Claude call
//   (demo_ia.go answers with written points), no MCP, no Funnel.
// - The normal pairing (codes from `-demo -jumeler`), plus a permanent
//   code (`-demo-code`, 246810 by default) that never expires and is not
//   consumed, for the reviewer. Only in this mode: in the normal mode
//   codeDemo is empty and verifierJumelage is unchanged.
// - The marks (Head, favorites, pinned, moods, quick emojis, service order)
//   are filled in on the first start, so the home screen is pretty at once.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The demo's services: open protocols or official APIs for third-party
// clients. No other service ever appears in the demo.
var servicesDemo = []string{"telegram", "bluesky", "irc", "matrix", "mastodon", "xmpp", "zulip"}

const (
	portDemo        = 47900
	codeDemoDefaut  = "246810"
	temoinDemo      = ".jasette-demo"
	dossierDemoNom  = "jasette-demo"
	dossierMediaDem = "demo" // under <media>: avatars, photos, voice message
)

var (
	// modeDemo: set once by preparerDemo, before the server starts.
	modeDemo bool
	// codeDemo: the permanent pairing code (demo only; empty otherwise).
	codeDemo string
	// Optional second credential for a second device in the same simulated mailbox.
	codeDemoBis string
	// langueDemo: "fr" or "en", the language of the made-up conversations.
	langueDemo = "fr"
)

// dossierDemoDefaut: <XDG data>/jasette-demo, next to (never inside) the
// normal <XDG data>/jasette.
func dossierDemoDefaut() string {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, dossierDemoNom)
}

// dedans: chemin is base or inside it (both absolute and cleaned).
func dedans(chemin, base string) bool {
	if chemin == base {
		return true
	}
	rel, err := filepath.Rel(base, chemin)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// reel: the absolute path, symbolic links resolved as far as they exist.
func reel(chemin string) string {
	abs, err := filepath.Abs(chemin)
	if err != nil {
		return filepath.Clean(chemin)
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		return r
	}
	// Not there yet: resolve its parent.
	if r, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		return filepath.Join(r, filepath.Base(abs))
	}
	return abs
}

// verifierDossierDemo: the demo folder must never be the user's data.
func verifierDossierDemo(dossier, normal string) error {
	d, n := reel(dossier), reel(normal)
	if dedans(d, n) || dedans(n, d) {
		return fmt.Errorf("mode démo : %s touche le dossier de données normal (%s) ; choisissez un autre dossier avec -donnees", dossier, normal)
	}
	entrees, err := os.ReadDir(dossier)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entrees) == 0 {
		return nil
	}
	if _, err := os.Stat(filepath.Join(dossier, temoinDemo)); err != nil {
		return fmt.Errorf("mode démo : %s n'est pas vide et n'a pas été créé par la démo (pas de fichier %s) : refusé", dossier, temoinDemo)
	}
	return nil
}

// preparerDemo: called right after the flags, before anything reads the
// data folder. Sets the folder, the language, the permanent code.
func preparerDemo(dossier, code, langue string) error {
	normal := dataDir() // before the override: the user's real folder
	if dossier == "" {
		dossier = dossierDemoDefaut()
	}
	dossier, _ = filepath.Abs(dossier)
	if err := verifierDossierDemo(dossier, normal); err != nil {
		return err
	}
	if err := os.MkdirAll(dossier, 0o700); err != nil {
		return err
	}
	_ = os.Chmod(dossier, 0o700)
	if err := os.WriteFile(filepath.Join(dossier, temoinDemo), []byte("Dossier de données du mode démo de jasette-serveur (DEMO.md).\n"), 0o600); err != nil {
		return err
	}
	os.Setenv("JASETTE_DATA", dossier)
	os.Setenv("JASETTE_MEDIA", filepath.Join(dossier, "media"))
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != 6 || strings.Trim(code, "0123456789") != "" {
		return fmt.Errorf("mode démo : -demo-code doit avoir 6 chiffres")
	}
	switch langue {
	case "fr", "en":
	default:
		return fmt.Errorf("mode démo : -demo-langue fr ou en")
	}
	second := strings.TrimSpace(os.Getenv("JASETTE_DEMO_CODE_2"))
	if second != "" && (len(second) != 6 || strings.Trim(second, "0123456789") != "" || second == code) {
		return fmt.Errorf("mode démo : JASETTE_DEMO_CODE_2 doit contenir 6 chiffres distincts du premier code")
	}
	modeDemo, codeDemo, codeDemoBis, langueDemo = true, code, second, langue
	return nil
}

// demarrerDemo: once the folder is set, before the bridges: the drawn
// files and the first marks.
func demarrerDemo() error {
	if err := genererFichiersDemo(); err != nil {
		return fmt.Errorf("fichiers de démo : %w", err)
	}
	if _, err := os.Stat(marquesPath()); errors.Is(err, os.ErrNotExist) {
		if err := garderMarques(marquesDemo()); err != nil {
			return fmt.Errorf("marques de démo : %w", err)
		}
	}
	return nil
}

// marquesDemo: the home screen as it should look right after pairing.
func marquesDemo() Marques {
	m := Marques{
		Head: []string{"t:u201", "b:conv-lea", "e:!noah:example.org", "j:jules@example.org", "f:901", "z:d42"},
		Favoris: []string{
			"t:u201", "e:!famille:example.org", "b:conv-lea",
		},
		Epingles: []string{"t:g202"},
		Moods: map[string]string{
			"t:u201":                 "ocean",
			"e:!famille:example.org": "soleil",
			"b:conv-lea":             "lavande",
		},
		Emojis: map[string]string{
			"t:u201": "❤️",
			"t:g202": "🥾",
		},
		OrdreServices:   []string{"telegram", "matrix", "bluesky", "mastodon", "xmpp", "zulip", "irc"},
		PresenceEnLigne: true,
		NotesContacts:   true,
		Version:         1,
	}
	m.normaliser()
	return m
}

// servicesDemoChaine: the --services value in demo mode.
func servicesDemoChaine() string { return strings.Join(servicesDemo, ",") }
