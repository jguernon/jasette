package main

// One worker serializes sign-in, polling and sends. Credentials never enter
// conversation events, the message cache, logs or the clients' preferences.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/beeper/chatgpt-dots/pkg/chatgpt"
)

const filDot = "assistant:dots"

type sessionDot struct {
	Auth              chatgpt.Credentials
	Room, Bot, Member string
}

type apiDot interface {
	Messages(context.Context, string, string) (*chatgpt.Page, error)
	Send(context.Context, string, string, string, []chatgpt.FileReference, string) (*chatgpt.Message, error)
}

type connexionDot struct {
	api              apiDot
	session          sessionDot
	prochainProfil   time.Time
	prochaineDemande time.Time
	repris           bool
	suivreActivite   time.Time
	avatarID         string
	identite         chatgpt.Identity
}

func (f *filClaude) refusDot(c cmdClaude) {
	if c.resultatMenu != nil {
		c.resultatMenu <- false
		return
	}
	if c.Cmd == "send" {
		f.emit("sent", map[string]any{"conv": filDot, "tmp_id": c.TmpID, "ok": false})
	} else {
		f.emit("error", map[string]any{"where": "dots_login", "text": "Connexion au Dot impossible. Vérifie ton compte et ton Dot principal."})
	}
}

func (f *filClaude) etatDot(ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dotPret = ok
	if f.conv[filDot] != nil {
		f.emit("conversation", map[string]any{"item": f.item(filDot)})
	}
}

func (f *filClaude) connecterDot(ctx context.Context, fichier string, s sessionDot) (*connexionDot, error) {
	api, err := chatgpt.New(s.Auth, nil)
	if err != nil || s.Auth.SessionToken == "" {
		return nil, errors.New("session invalide")
	}
	profils, err := api.Discover(ctx)
	if err != nil {
		return nil, err
	}
	if len(profils) != 1 {
		return nil, chatgpt.ErrNoPrimaryDot
	}
	p := profils[0]
	r, err := api.Verify(ctx, p)
	if err != nil {
		return nil, err
	}
	var membre string
	var humain bool
	for _, m := range r.Members {
		if m.Aeon == p.ID {
			membre = m.ID
		}
		if api.Identity.IsSelf(m.ID) {
			humain = true
		}
	}
	if membre == "" || !humain || (s.Room != "" && (s.Room != p.Room || s.Bot != p.ID || s.Member != membre)) {
		return nil, errors.New("identité différente")
	}
	s.Room, s.Bot, s.Member = p.Room, p.ID, membre
	garder := func(auth chatgpt.Credentials) error {
		s.Auth = auth
		b, err := json.Marshal(s)
		if err != nil {
			return err
		}
		return ecrireAtomique(fichier, b)
	}
	f.mu.Lock()
	cv := f.conv[filDot]
	if cv == nil || (cv.Room != "" && cv.Room != p.Room) {
		f.mu.Unlock()
		return nil, errors.New("fil différent")
	}
	if err = garder(api.Credentials()); err != nil {
		f.mu.Unlock()
		return nil, err
	}
	api.PersistCredentials = garder
	cv.Room = p.Room
	err = f.sauver()
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	d := &connexionDot{api: api, session: s, identite: api.Identity}
	d.appliquerProfil(ctx, f, api, p, r.Member(membre))
	return d, nil
}

type photoDot interface {
	DotAvatar(context.Context, string) ([]byte, error)
}

func (d *connexionDot) appliquerProfil(ctx context.Context, f *filClaude, api photoDot, p chatgpt.Profile, m chatgpt.RoomMember) {
	if p.Room != d.session.Room || p.ID != d.session.Bot || m.ID != d.session.Member || m.Aeon != p.ID {
		return
	}
	nom := apercuClaude(p.Name)
	if nom == "" {
		nom = apercuClaude(m.Name)
	}
	if nom == "" {
		nom = "ChatGPT Dots"
	}
	f.mu.Lock()
	cv := f.conv[filDot]
	if cv == nil || cv.Room != p.Room {
		f.mu.Unlock()
		return
	}
	if cv.Nom != nom {
		ancien := cv.Nom
		cv.Nom = nom
		if f.sauver() != nil {
			cv.Nom = ancien
		} else {
			f.emit("conversation", map[string]any{"item": f.item(filDot)})
		}
	}
	f.mu.Unlock()
	d.prochainProfil = time.Now().Add(5 * time.Minute)
	if m.AvatarURL == "" || (m.AvatarID() != "" && m.AvatarID() == d.avatarID) {
		return
	}
	ctx, annuler := context.WithTimeout(ctx, 8*time.Second)
	defer annuler()
	data, err := api.DotAvatar(ctx, m.AvatarURL)
	if err != nil {
		return
	}
	im, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, reduire(im, 384), &jpeg.Options{Quality: 90}) != nil {
		return
	}
	chemin := filepath.Join(filepath.Dir(f.chemin), fmt.Sprintf("dot-%x.jpg", sha256.Sum256(buf.Bytes())))
	if ecrireAtomique(chemin, buf.Bytes()) != nil {
		return
	}
	d.avatarID = m.AvatarID()
	f.emit("avatar", map[string]any{"conv": filDot, "path": chemin})
}

func (d *connexionDot) actualiserProfil(ctx context.Context, f *filClaude) {
	if time.Now().Before(d.prochainProfil) {
		return
	}
	d.prochainProfil = time.Now().Add(5 * time.Minute)
	api, ok := d.api.(*chatgpt.Client)
	if !ok {
		return
	}
	ctx, annuler := context.WithTimeout(ctx, 12*time.Second)
	defer annuler()
	ps, err := api.Discover(ctx)
	if err != nil || len(ps) != 1 || ps[0].ID != d.session.Bot || ps[0].Room != d.session.Room {
		return
	}
	if r, err := api.Verify(ctx, ps[0]); err == nil {
		d.appliquerProfil(ctx, f, api, ps[0], r.Member(d.session.Member))
	}
}

func (f *filClaude) demarrerDot() func() {
	ctx, stop := context.WithCancel(context.Background())
	f.dots = make(chan cmdClaude, 16)
	fini := make(chan struct{})
	go func() {
		defer close(fini)
		fichier := filepath.Join(filepath.Dir(f.chemin), "dots-session.json")
		if filepath.Dir(f.chemin) == dossierClaude() {
			fichier = filepath.Join(serveurDir(), "dots-session.json")
			fermerMenu := f.menuDot(ctx, filepath.Dir(fichier))
			defer fermerMenu()
		}
		var d *connexionDot
		var s sessionDot
		var reconnexion bool
		if b, err := os.ReadFile(fichier); err == nil && json.Unmarshal(b, &s) == nil {
			reconnexion = true
		}
		timer := time.NewTimer(0)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case c := <-f.dots:
				switch c.Cmd {
				case "dots_logout":
					if err := os.Remove(fichier); err != nil && !os.IsNotExist(err) {
						f.refusDot(c)
						continue
					}
					d = nil
					s = sessionDot{}
					reconnexion = false
					f.etatDot(false)
					if c.resultatMenu != nil {
						c.resultatMenu <- true
					}
				case "dots_login":
					if c.resultatMenu != nil {
						if d != nil {
							f.refusDot(c)
							continue
						}
						f.mu.Lock()
						existe := f.conv[filDot] != nil
						f.mu.Unlock()
						if !existe {
							f.ajouterAssistant("dots")
						}
					}
					var essai sessionDot
					if json.Unmarshal(c.Session, &essai.Auth) != nil {
						f.refusDot(c)
						continue
					}
					nouveau, err := f.connecterDot(ctx, fichier, essai)
					if err != nil {
						f.refusDot(c)
						continue
					}
					d = nouveau
					if c.resultatMenu != nil {
						c.resultatMenu <- true
					}
					reconnexion = false
					f.etatDot(true)
					timer.Reset(0)
				case "send":
					if d == nil || !d.envoyer(ctx, f, c) {
						f.refusDot(c)
					}
				}
			case <-timer.C:
				if reconnexion {
					var err error
					d, err = f.connecterDot(ctx, fichier, s)
					if err != nil {
						timer.Reset(time.Minute)
						continue
					}
					reconnexion = false
					f.etatDot(true)
				}
				if d == nil {
					continue
				}
				err := d.recevoir(ctx, f)
				if err != nil {
					var h *chatgpt.HTTPError
					var r *chatgpt.RenewalError
					if (errors.As(err, &h) && (h.Status == 401 || h.Status == 403)) || errors.As(err, &r) {
						d = nil
						f.etatDot(false)
						continue
					}
					timer.Reset(30 * time.Second)
				} else {
					d.actualiserDemandes(ctx, f)
					d.actualiserProfil(ctx, f)
					timer.Reset(5 * time.Second)
				}
			}
		}
	}()
	return func() { stop(); <-fini }
}

// Do not send a message to an unverified room. The same temporary ID
// yields the same idempotency key if a client retries a delivery.
func (d *connexionDot) envoyer(ctx context.Context, f *filClaude, c cmdClaude) bool {
	if strings.TrimSpace(c.Text) == "" || len([]rune(c.Text)) > claudeTexteMax || c.TmpID == "" {
		return false
	}
	f.mu.Lock()
	cv := f.conv[filDot]
	valide := cv != nil && cv.Room == d.session.Room && f.dotPret
	f.mu.Unlock()
	if !valide {
		return false
	}
	key := sha256.Sum256([]byte(d.session.Room + "\x00" + c.TmpID))
	key[6] = (key[6] & 15) | 0x40
	key[8] = (key[8] & 63) | 0x80
	id := fmt.Sprintf("%x-%x-%x-%x-%x", key[:4], key[4:6], key[6:8], key[8:10], key[10:16])
	m, err := d.api.Send(ctx, d.session.Room, c.Text, id, nil, "")
	if err != nil || m == nil || m.ID == "" || m.RequestID != id {
		return false
	}
	f.emit("sent", map[string]any{"conv": filDot, "tmp_id": c.TmpID, "ok": true})
	m.Content.Text = c.Text
	d.integrer(f, *m, c.TmpID)
	return true
}

func (d *connexionDot) recevoir(ctx context.Context, f *filClaude) error {
	f.mu.Lock()
	c := f.conv[filDot]
	if c == nil || c.Room != d.session.Room {
		f.mu.Unlock()
		return errors.New("fil absent")
	}
	apres := c.Curseur
	f.mu.Unlock()
	for i := 0; i < 16; i++ {
		page, err := d.api.Messages(ctx, d.session.Room, apres)
		if err != nil {
			return err
		}
		sort.SliceStable(page.Items, func(i, j int) bool { return page.Items[i].Created.Before(page.Items[j].Created) })
		for _, m := range page.Items {
			if m.ID == "" || m.Created.IsZero() {
				continue
			}
			if !d.images(ctx, f, m, false) {
				return errors.New("écriture impossible")
			}
		}
		if len(page.Items) == 0 {
			return nil
		}
		suivant := page.Next
		if suivant == "" {
			suivant = page.Items[len(page.Items)-1].ID
		}
		if suivant == "" || suivant == apres {
			return nil
		}
		f.mu.Lock()
		c.Curseur = suivant
		err = f.sauver()
		if err != nil {
			c.Curseur = apres
		}
		f.mu.Unlock()
		if err != nil {
			return err
		}
		if page.Next == "" && len(page.Items) < 32 {
			return nil
		}
		apres = suivant
	}
	return nil
}

func (d *connexionDot) integrer(f *filClaude, m chatgpt.Message, tmp string) bool {
	return d.integrerPieces(f, m, tmp, nil, false)
}

func (d *connexionDot) integrerPieces(f *filClaude, m chatgpt.Message, tmp string, pieces []pieceDot, reprise bool) bool {
	moi := tmp != "" || d.identite.IsSelf(m.Sender)
	if (!moi && m.Sender != d.session.Member) || m.Deleted != nil {
		return true
	}
	texte := strings.TrimSpace(m.Content.Text)
	kind := "dots"
	if a := activiteNavigateur(m); !moi && (a.Title != "" || a.Summary != "") {
		kind = "dots_activity"
		texte = apercuClaude(a.Summary)
		if texte == "" {
			texte = apercuClaude(a.Title)
		}
	} else if k, site := carteNavigateurDot(m.Content.Elicitation); !moi && k != "" {
		kind, texte = k, site
	} else if e := m.Content.Elicitation; !moi && e != nil && (e.Status == "" || e.Status == "pending") {
		kind = "dots_request"
		if texte == "" {
			texte = "Une demande à vérifier dans ChatGPT Dots"
		}
	} else if len(pieces) > 0 {
		kind = "dots_photo"
		if len(pieces) < len(m.Content.Attachments) {
			texte = strings.TrimSpace(texte + "\n[Autre pièce à consulter dans ChatGPT]")
		}
	} else if len(m.Content.Attachments) > 0 {
		texte = strings.TrimSpace(texte + "\n[À consulter dans ChatGPT]")
	}
	if texte == "" && len(pieces) == 0 {
		return true
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	cv := f.conv[filDot]
	if cv == nil || cv.Room != d.session.Room {
		return false
	}
	id := "dot-" + m.ID
	for i, ancien := range cv.Messages {
		if ancien.ID == id {
			carte := (kind == "dots_browser" || kind == "dots_closed") && ancien.Kind != kind && ancien.Kind != "dots_closed"
			media := (kind == "dots_activity" || kind == "dots_photo") && (ancien.Kind != kind || ancien.Text != texte || len(pieces) > len(ancien.Pieces))
			if (carte || media) && !ancien.FromMe {
				modifie := ancien
				if len(pieces) > 0 {
					modifie.Pieces = pieces
				}
				modifie.Kind, modifie.Text = kind, texte
				cv.Messages[i] = modifie
				if f.sauver() != nil {
					cv.Messages[i] = ancien
					return false
				}
				f.emit("message", map[string]any{"item": modifie})
				f.emit("conversation", map[string]any{"item": f.item(filDot)})
			}
			return true
		}
	}
	if m.Created.IsZero() {
		m.Created = time.Now()
	}
	msg := messageClaude{Pieces: pieces, ID: id, Conv: filDot, Text: texte, Time: m.Created.UnixMilli(), Kind: kind, Status: "received", Sender: nomAssistant(filDot, cv.Nom), FromMe: moi, TmpID: tmp, SourceIA: "chatgpt"}
	if moi {
		msg.Status = "sent"
		msg.Sender = ""
	}
	ancien := *cv
	historique := reprise || msg.Time < cv.Ajout && tmp == ""
	cv.Messages = append([]messageClaude(nil), cv.Messages...)
	f.ajouter(filDot, "", msg)
	if historique {
		cv.NonLu = ancien.NonLu
	}
	sort.SliceStable(cv.Messages, func(i, j int) bool { return cv.Messages[i].Time < cv.Messages[j].Time })
	if f.sauver() != nil {
		*cv = ancien
		return false
	}
	if !historique {
		f.emit("message", map[string]any{"item": msg})
	}
	f.emit("conversation", map[string]any{"item": f.item(filDot)})
	return true
}
