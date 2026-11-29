package main

// Contact names, from the macOS address book (read-only).
//
// Contacts keeps one SQLite database per source (iCloud, On My Mac,
// Exchange…): ~/Library/Application Support/AddressBook/Sources/*/
// AddressBook-v22.abcddb, plus the top-level AddressBook-v22.abcddb. We
// read the names (ZABCDRECORD), phone numbers (ZABCDPHONENUMBER) and
// emails (ZABCDEMAILADDRESS) of each, and map a handle key (cleHandle)
// to a display name. Nothing is written; the names never go to the logs.

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Contacts struct {
	noms  map[string]string // cleHandle → name
	brut  map[string]string // cleHandle → the number or email as written
	signe string            // the sources' sizes and dates, to reload on change
}

func dossierCarnet() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Application Support", "AddressBook")
}

func basesCarnet() []string {
	d := dossierCarnet()
	l, _ := filepath.Glob(filepath.Join(d, "Sources", "*", "AddressBook-v22.abcddb"))
	if _, err := os.Stat(filepath.Join(d, "AddressBook-v22.abcddb")); err == nil {
		l = append(l, filepath.Join(d, "AddressBook-v22.abcddb"))
	}
	return l
}

// signatureCarnet: changes when a source changes (the -wal file too).
func signatureCarnet(bases []string) string {
	var b strings.Builder
	for _, f := range bases {
		for _, g := range []string{f, f + "-wal"} {
			if st, err := os.Stat(g); err == nil {
				b.WriteString(g)
				b.WriteString(st.ModTime().Format(time.RFC3339Nano))
				b.WriteByte(';')
			}
		}
	}
	return b.String()
}

// chargerContacts reads every source. Sources that cannot be read are skipped.
func chargerContacts(ctx context.Context) *Contacts {
	bases := basesCarnet()
	c := &Contacts{noms: map[string]string{}, brut: map[string]string{}, signe: signatureCarnet(bases)}
	for _, f := range bases {
		if err := c.lire(ctx, f); err != nil {
			log.Debug().Err(err).Msg("carnet d'adresses")
		}
	}
	return c
}

func (c *Contacts) lire(ctx context.Context, chemin string) error {
	u := url.URL{Scheme: "file", Path: chemin}
	q := url.Values{}
	q.Set("mode", "ro")
	q.Add("_pragma", "query_only(1)")
	q.Add("_pragma", "busy_timeout(3000)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return err
	}
	defer db.Close()
	noms := map[int64]string{}
	rows, err := db.QueryContext(ctx, `SELECT Z_PK, COALESCE(ZFIRSTNAME,''), COALESCE(ZLASTNAME,''),
		COALESCE(ZNICKNAME,''), COALESCE(ZORGANIZATION,'') FROM ZABCDRECORD`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var prenom, nom, surnom, org string
		if rows.Scan(&id, &prenom, &nom, &surnom, &org) == nil {
			if n := nomContact(prenom, nom, surnom, org); n != "" {
				noms[id] = n
			}
		}
	}
	rows.Close()
	for _, q := range []string{
		"SELECT ZOWNER, COALESCE(ZFULLNUMBER,'') FROM ZABCDPHONENUMBER",
		"SELECT ZOWNER, COALESCE(ZADDRESS,'') FROM ZABCDEMAILADDRESS",
	} {
		rows, err := db.QueryContext(ctx, q)
		if err != nil {
			continue
		}
		for rows.Next() {
			var owner sql.NullInt64
			var v string
			if rows.Scan(&owner, &v) != nil {
				continue
			}
			n := noms[owner.Int64]
			k := cleHandle(v)
			if n == "" || k == "" {
				continue
			}
			if _, deja := c.noms[k]; !deja {
				c.noms[k] = n
				c.brut[k] = strings.TrimSpace(v)
			}
		}
		rows.Close()
	}
	return nil
}

// nomContact: « Prénom Nom », otherwise the nickname, otherwise the company.
func nomContact(prenom, nom, surnom, org string) string {
	if n := strings.TrimSpace(strings.TrimSpace(prenom) + " " + strings.TrimSpace(nom)); n != "" {
		return n
	}
	if s := strings.TrimSpace(surnom); s != "" {
		return s
	}
	return strings.TrimSpace(org)
}

// nom: the name of a handle, or "" if unknown.
func (c *Contacts) nom(handle string) string {
	if c == nil {
		return ""
	}
	return c.noms[cleHandle(handle)]
}

// chercher: contacts whose name (folded) or number/email contains the
// folded query: handle as written → name.
func (c *Contacts) chercher(q string) map[string]string {
	r := map[string]string{}
	if c == nil || q == "" {
		return r
	}
	for k, n := range c.noms {
		if strings.Contains(plier(n), q) || strings.Contains(k, q) {
			r[c.brut[k]] = n
		}
	}
	return r
}
