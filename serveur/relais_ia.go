package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// One serialized worker per personal assistant, shared by all paired devices.
// The worker never sees the server protocol or another assistant's session.
type reponseIA struct {
	OK            bool
	Room, Nom, ID string
	Messages      []struct{ ID, Text string }
}

type travailleurIA struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Scanner
}

func lancerIA(ctx context.Context, script, dossier string) (*travailleurIA, error) {
	cmd := exec.CommandContext(ctx, "node", script, dossier)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(out)
	sc.Buffer(nil, 4<<20)
	return &travailleurIA{cmd, in, sc}, nil
}

func (w *travailleurIA) fermer() {
	w.in.Close()
	w.cmd.Process.Kill()
	w.cmd.Wait()
}

func (w *travailleurIA) appeler(room, texte, tmp string) (r reponseIA, err error) {
	timer := time.AfterFunc(45*time.Second, func() { w.cmd.Process.Kill() })
	defer timer.Stop()
	if err = json.NewEncoder(w.in).Encode(map[string]string{"room": room, "text": texte, "tmp": tmp}); err != nil {
		return
	}
	if !w.out.Scan() {
		return r, io.ErrUnexpectedEOF
	}
	if json.Unmarshal(w.out.Bytes(), &r) != nil || !r.OK || r.Room == "" || (room != "" && r.Room != room) || (texte != "" && r.ID == "") {
		return r, errors.New("réponse non confirmée")
	}
	return
}

func (f *filClaude) demarrerRelais() func() {
	ctx, cancel := context.WithCancel(context.Background())
	exe, err := os.Executable()
	if err != nil || filepath.Dir(f.chemin) != dossierClaude() {
		return cancel
	}
	f.relais = make(map[string]chan cmdClaude)
	f.pretIA = make(map[string]bool)
	var fins []chan struct{}
	for _, cle := range []string{"grok-bot", "muse"} {
		a := catalogueIA[cle]
		script := filepath.Join(filepath.Dir(exe), "pont-assistants", cle+".mjs")
		if _, err := os.Stat(script); err != nil {
			continue
		}
		ch := make(chan cmdClaude, 16)
		f.relais[a.id] = ch
		fin := make(chan struct{})
		fins = append(fins, fin)
		go func() {
			defer close(fin)
			f.boucleIA(ctx, a, ch, script, filepath.Join(serveurDir(), cle))
		}()
	}
	return func() {
		cancel()
		for _, fin := range fins {
			<-fin
		}
	}
}

func (f *filClaude) recuIA(c cmdClaude, ok bool) {
	f.emit("sent", map[string]any{"conv": c.Conv, "tmp_id": c.TmpID, "ok": ok})
}

func (f *filClaude) boucleIA(ctx context.Context, a assistant, ch chan cmdClaude, script, dir string) {
	var w *travailleurIA
	defer func() {
		if w != nil {
			w.fermer()
		}
	}()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		var c cmdClaude
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case c = <-ch:
		}
		f.mu.Lock()
		cv := f.conv[a.id]
		room := ""
		if cv != nil {
			room = cv.FilIA
		}
		pret := f.pretIA[a.id]
		deja := false
		if cv != nil && c.TmpID != "" {
			for _, m := range cv.Messages {
				if m.FromMe && m.TmpID == c.TmpID {
					f.recuIA(c, m.Text == strings.TrimSpace(c.Text))
					deja = true
					break
				}
			}
		}
		f.mu.Unlock()
		if deja {
			continue
		}
		envoi := c.Cmd == "send"
		texte := strings.TrimSpace(c.Text)
		if envoi && (!pret || texte == "" || len([]rune(texte)) > claudeTexteMax) {
			f.recuIA(c, false)
			continue
		}
		var err error
		if cv != nil {
			_, err = os.Stat(filepath.Join(dir, "session.json"))
		} else {
			err = os.ErrNotExist
		}
		if err == nil && w == nil {
			w, err = lancerIA(ctx, script, dir)
		}
		var r reponseIA
		if err == nil {
			r, err = w.appeler(room, texte, c.TmpID)
		}
		if err == nil {
			err = f.integrerIA(a, r, c)
		}
		if err != nil {
			if w != nil {
				w.fermer()
				w = nil
			}
			if envoi {
				f.recuIA(c, false)
			}
			f.mu.Lock()
			if f.pretIA[a.id] {
				f.pretIA[a.id] = false
				f.emit("conversation", map[string]any{"item": f.item(a.id)})
			}
			f.mu.Unlock()
			timer.Reset(15 * time.Second)
		} else {
			timer.Reset(5 * time.Second)
		}
	}
}

func (f *filClaude) integrerIA(a assistant, r reponseIA, c cmdClaude) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	cv := f.conv[a.id]
	if cv == nil || r.Room == "" || (cv.FilIA != "" && cv.FilIA != r.Room) {
		return errors.New("fil différent")
	}
	ancien := *cv
	cv.FilIA = r.Room
	if n := strings.TrimSpace(r.Nom); n != "" && len([]rune(n)) <= 100 {
		cv.Nom = n
	}
	var msgs []messageClaude
	ajouter := func(id, text string, moi bool) {
		if id == "" || text == "" || len(id) > 256 || len(text) > 256*1024 {
			return
		}
		id = a.id + ":" + id
		for _, m := range cv.Messages {
			if m.ID == id {
				return
			}
		}
		m := messageClaude{ID: id, Conv: a.id, Text: text, Time: f.horodater(), FromMe: moi, Kind: "claude", Status: "sent", SourceIA: a.source}
		if moi {
			m.TmpID = c.TmpID
			cv.NonLu = false
		} else {
			m.Sender = nomAssistant(a.id, cv.Nom)
		}
		f.ajouter(a.id, "", m)
		msgs = append(msgs, m)
	}
	for _, m := range r.Messages {
		ajouter(m.ID, m.Text, false)
	}
	if c.Cmd == "send" {
		ajouter(r.ID, strings.TrimSpace(c.Text), true)
	}
	change := len(msgs) > 0 || ancien.FilIA != cv.FilIA || ancien.Nom != cv.Nom
	if change {
		if err := f.sauver(); err != nil {
			*cv = ancien
			return err
		}
	}
	if c.Cmd == "send" {
		f.recuIA(c, true)
	}
	if change || !f.pretIA[a.id] {
		f.pretIA[a.id] = true
		for _, m := range msgs {
			f.emit("message", map[string]any{"item": m})
		}
		f.emit("conversation", map[string]any{"item": f.item(a.id)})
	}
	return nil
}
