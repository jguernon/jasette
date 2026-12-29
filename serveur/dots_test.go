package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/beeper/chatgpt-dots/pkg/chatgpt"
	"image"
	"image/jpeg"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fauxDot struct {
	appels   int
	apres    string
	panne    bool
	messages []chatgpt.Message
}

func (a *fauxDot) Messages(_ context.Context, room, apres string) (*chatgpt.Page, error) {
	a.apres = apres
	return &chatgpt.Page{Items: a.messages}, nil
}
func (a *fauxDot) Send(_ context.Context, room, texte, req string, _ []chatgpt.FileReference, _ string) (*chatgpt.Message, error) {
	a.appels++
	if a.panne {
		return nil, errors.New("indisponible")
	}
	return &chatgpt.Message{ID: "a", Sender: "moi", RequestID: req, Created: time.Now()}, nil
}
func TestDotAllerRetour(t *testing.T) {
	f := chargerFilClaude(t.TempDir())
	var b bytes.Buffer
	f.sortie = &b
	f.ajouterAssistant("dots")
	a := &fauxDot{}
	d := connexionDot{api: a, session: sessionDot{Room: "salon", Member: "bot"}, identite: chatgpt.Identity{User: "moi"}}
	ctx := context.Background()
	cmd := cmdClaude{Cmd: "send", Conv: filDot, TmpID: "tmp1", Text: "Bonjour"}
	if d.envoyer(ctx, f, cmd) || a.appels != 0 {
		t.Fatal("unverified send")
	}
	cv := f.conv[filDot]
	cv.Room = "salon"
	f.etatDot(true)
	if f.item(filDot)["read_only"] != false {
		t.Fatal("read only")
	}
	if !d.envoyer(ctx, f, cmd) || len(cv.Messages) != 1 {
		t.Fatal("send")
	}
	a.messages = []chatgpt.Message{
		{ID: "a", Sender: "moi", Created: time.Now(), Content: chatgpt.MessageContent{Text: "Bonjour"}},
		{ID: "b", Sender: "autre", Created: time.Now(), Content: chatgpt.MessageContent{Text: "interdit"}},
		{ID: "c", Sender: "bot", Created: time.Now().Add(time.Second), Content: chatgpt.MessageContent{Text: "Salut"}},
	}
	for range 2 {
		if err := d.recevoir(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	if len(cv.Messages) != 2 || cv.Messages[1].Text != "Salut" || !cv.NonLu || a.apres != "c" || bytes.Contains(b.Bytes(), []byte("interdit")) {
		t.Fatal("synchronisation")
	}
	g := chargerFilClaude(filepath.Dir(f.chemin))
	if len(g.conv[filDot].Messages) != 2 || g.conv[filDot].Curseur != "c" || g.item(filDot)["read_only"] != true {
		t.Fatal("replay")
	}
	a.panne = true
	if d.envoyer(ctx, f, cmd) || len(cv.Messages) != 2 {
		t.Fatal("false delivery")
	}
}

type imageTestDot struct{ b []byte }

func (i imageTestDot) DotAvatar(context.Context, string) ([]byte, error) { return i.b, nil }
func TestProfilEtDemandeDot(t *testing.T) {
	f := chargerFilClaude(t.TempDir())
	var b, photo bytes.Buffer
	f.sortie = &b
	f.ajouterAssistant("dots")
	f.conv[filDot].Room = "r"
	d := connexionDot{session: sessionDot{Room: "r", Bot: "bot", Member: "m"}}
	p := chatgpt.Profile{Room: "r", ID: "bot", Name: "  Jules  "}
	m := chatgpt.RoomMember{ID: "m", Aeon: "bot", AvatarURL: "https://cdn.openai.com/test.jpg", AvatarFileID: "a"}
	jpeg.Encode(&photo, image.NewRGBA(image.Rect(0, 0, 10, 10)), nil)
	d.appliquerProfil(context.Background(), f, imageTestDot{photo.Bytes()}, p, m)
	if f.conv[filDot].Nom != "Jules" || !bytes.Contains(b.Bytes(), []byte(`"ev":"avatar"`)) || bytes.Contains(b.Bytes(), []byte("cdn.openai.com")) {
		t.Fatal("profil")
	}
	p.Name = "Autre"
	m.ID = "intrus"
	d.appliquerProfil(context.Background(), f, imageTestDot{}, p, m)
	if f.conv[filDot].Nom != "Jules" {
		t.Fatal("identité")
	}
	e := &chatgpt.Elicitation{Status: "pending"}
	e.Params.Message = "secret-test"
	d.integrer(f, chatgpt.Message{ID: "1", Sender: "m", Content: chatgpt.MessageContent{Elicitation: e}}, "")
	if f.conv[filDot].Messages[0].Kind != "dots_request" || bytes.Contains(b.Bytes(), []byte("secret-test")) {
		t.Fatal("demande")
	}
}

func TestCarteNavigateurDot(t *testing.T) {
	e := &chatgpt.Elicitation{Status: "pending", ThreadID: "thread", RequestID: "req"}
	e.Params.ThreadID = e.ThreadID
	e.Params.Meta = []byte(`{"codex_approval_kind":"browser_auth","browser_auth_challenge_id":"secret","account_username":"secret","origin":"https://accounts.google.com","frame_origin":"https://accounts.google.com","expires_at":"2099-01-01T00:00:00Z"}`)
	if k, h := carteNavigateurDot(e); k != "dots_browser" || h != "accounts.google.com" {
		t.Fatal(k, h)
	}
	f := chargerFilClaude(t.TempDir())
	var b bytes.Buffer
	f.sortie = &b
	f.ajouterAssistant("dots")
	cv := f.conv[filDot]
	cv.Room = "r"
	cv.Messages = []messageClaude{{ID: "dot-a", Kind: "dots_request"}}
	d := connexionDot{session: sessionDot{Room: "r", Member: "bot"}}
	m := chatgpt.Message{ID: "a", Sender: "bot", Content: chatgpt.MessageContent{Elicitation: e}}
	d.integrer(f, m, "")
	if cv.Messages[0].Kind != "dots_browser" || bytes.Contains(b.Bytes(), []byte("secret")) {
		t.Fatal("migration")
	}
	e.Status = "completed"
	d.integrer(f, m, "")
	if len(cv.Messages) != 1 || cv.Messages[0].Kind != "dots_closed" {
		t.Fatal("clôture")
	}
	e.Status = "pending"
	e.Params.Meta = bytes.Replace(e.Params.Meta, []byte("accounts.google.com"), []byte("example.com"), 1)
	if k, _ := carteNavigateurDot(e); k != "" {
		t.Fatal("frame")
	}
}

func TestPhotoEtActiviteDot(t *testing.T) {
	f := chargerFilClaude(t.TempDir())
	var b, data bytes.Buffer
	f.sortie = &b
	f.ajouterAssistant("dots")
	cv := f.conv[filDot]
	cv.Room = "r"
	d := connexionDot{session: sessionDot{Room: "r", Member: "bot"}}
	id := "dot-" + strings.Repeat("a", 64)
	if _, ok := f.photoDot(id, []byte("faux")); ok {
		t.Fatal("invalide")
	}
	jpeg.Encode(&data, image.NewRGBA(image.Rect(0, 0, 96, 120)), nil)
	p, ok := f.photoDot(id, data.Bytes())
	if !ok || p.H != 120 || p.W != 96 {
		t.Fatal("dimensions")
	}
	m := chatgpt.Message{ID: "photo", Sender: "bot", Created: time.Now(), Content: chatgpt.MessageContent{Text: "Source : [Wiki](https://example.com)", Attachments: []json.RawMessage{json.RawMessage(`{"type":"file"}`)}}}
	d.integrer(f, m, "")
	cv.NonLu = false
	d.integrerPieces(f, m, "", []pieceDot{p}, true)
	a := chatgpt.Message{ID: "activite", Sender: "bot", Created: m.Created.Add(-time.Second), Metadata: map[string]json.RawMessage{"browser_activity": json.RawMessage(`{"activity_title":"Recherche","completion_summary":"Trouvé","page_url":"secret"}`)}}
	d.integrerPieces(f, a, "", nil, true)
	if cv.NonLu || len(cv.Messages) != 2 || cv.Messages[0].Text != "Trouvé" || cv.Messages[1].Text != m.Content.Text || len(cv.Messages[1].Pieces) != 1 || bytes.Contains(b.Bytes(), []byte("secret")) {
		t.Fatal("reprise")
	}
	b.Reset()
	f.commande(cmdClaude{Cmd: "download", MediaID: "../fil.json"})
	if bytes.Contains(b.Bytes(), []byte("path")) {
		t.Fatal("fuite")
	}
	f.commande(cmdClaude{Cmd: "download", MediaID: id})
	if !bytes.Contains(b.Bytes(), []byte(p.Name)) {
		t.Fatal("photo")
	}
}
