package main

// The e-mail relay (the same as Ghosties', Jasette Kids hote/relais.go).
// DigitalOcean blocks SMTP from the droplet: messages go out
// through https://jasette.net/relais-jasette/envoyer.php (hote/relais/),
// signed with a shared secret.
//   JASETTE_RELAIS_URL      the relay's address
//   JASETTE_RELAIS_SECRET   the file holding the secret

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

func relaisPret() bool {
	return os.Getenv("JASETTE_RELAIS_URL") != "" && os.Getenv("JASETTE_RELAIS_SECRET") != ""
}

// envoyerRelais: one message to each recipient (at most 5 per call).
func envoyerRelais(dest []string, sujet, texte, html string) error {
	adresse := os.Getenv("JASETTE_RELAIS_URL")
	s, err := os.ReadFile(os.Getenv("JASETTE_RELAIS_SECRET"))
	if adresse == "" || err != nil || len(bytes.TrimSpace(s)) < 32 {
		return errors.New("relais de courriel non configuré / e-mail relay not configured")
	}
	secret := bytes.TrimSpace(s)
	for len(dest) > 0 {
		lot := dest[:min(5, len(dest))]
		dest = dest[len(lot):]
		corps, _ := json.Marshal(map[string]any{"a": lot, "sujet": sujet, "texte": texte, "html": html})
		temps := strconv.FormatInt(time.Now().Unix(), 10)
		m := hmac.New(sha256.New, secret)
		m.Write([]byte(temps + "\n"))
		m.Write(corps)
		req, err := http.NewRequest(http.MethodPost, adresse, bytes.NewReader(corps))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "jasette-relais/1") // InMotion's ModSecurity refuses curl-like agents
		req.Header.Set("X-Jasette-Temps", temps)
		req.Header.Set("X-Jasette-Signature", hex.EncodeToString(m.Sum(nil)))
		r, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
		if err != nil {
			return fmt.Errorf("relais de courriel : %v", err)
		}
		rep, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
		r.Body.Close()
		if r.StatusCode != http.StatusOK {
			return fmt.Errorf("relais de courriel : HTTP %d %s", r.StatusCode, strings.TrimSpace(string(rep)))
		}
	}
	return nil
}
