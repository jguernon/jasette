package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/beeper/chatgpt-dots/pkg/chatgpt"
)

type pieceDot struct {
	ID   string `json:"media_id"`
	Name string `json:"name"`
	Mime string `json:"mime"`
	Size int    `json:"size"`
	W    int    `json:"w"`
	H    int    `json:"h"`
}

const maxPhotoDot = 20 << 20

func (f *filClaude) photoDot(id string, data []byte) (pieceDot, bool) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || int64(cfg.Width)*int64(cfg.Height) > 40000000 || len(data) > maxPhotoDot {
		return pieceDot{}, false
	}
	ext := map[string]string{"png": "png", "jpeg": "jpg", "webp": "webp", "gif": "gif"}[format]
	if ext == "" {
		return pieceDot{}, false
	}
	nom := id + "." + ext
	if ecrireAtomique(filepath.Join(filepath.Dir(f.chemin), nom), data) != nil {
		return pieceDot{}, false
	}
	return pieceDot{id, nom, "image/" + format, len(data), cfg.Width, cfg.Height}, true
}

// Never use the path or the URL from the client or from a message.
func (f *filClaude) telechargerDot(id string) {
	f.mu.Lock()
	var chemin string
	if c := f.conv[filDot]; c != nil {
		for _, m := range c.Messages {
			for _, p := range m.Pieces {
				if id == p.ID && p.Name == filepath.Base(p.Name) && len(id) == 68 && strings.HasPrefix(p.Name, id+".") {
					chemin = filepath.Join(filepath.Dir(f.chemin), p.Name)
				}
			}
		}
	}
	f.mu.Unlock()
	if chemin == "" {
		f.emit("error", map[string]any{"where": "download", "media_id": id, "text": "Image indisponible"})
		return
	}
	f.emit("media", map[string]any{"media_id": id, "path": chemin})
}

type activiteDot struct {
	Status  string `json:"status"`
	Title   string `json:"activity_title"`
	Summary string `json:"completion_summary"`
	FileID  string `json:"file_id"`
}

func activiteNavigateur(m chatgpt.Message) activiteDot {
	var a activiteDot
	if json.Unmarshal(m.Metadata["browser_activity"], &a) != nil {
		return activiteDot{}
	}
	return a
}

func (d *connexionDot) images(ctx context.Context, f *filClaude, m chatgpt.Message, ancienne bool) bool {
	if m.Sender != d.session.Member || m.Deleted != nil {
		return d.integrer(f, m, "")
	}
	a := activiteNavigateur(m)
	if a.Title != "" && a.Status != "completed" && a.Summary == "" && !ancienne {
		d.suivreActivite = time.Now().Add(10 * time.Minute)
		d.prochaineDemande = time.Now().Add(5 * time.Second)
	}
	var ids []string
	if a.FileID != "" {
		ids = append(ids, a.FileID)
	}
	for _, r := range m.Content.Attachments {
		var p struct {
			Type string `json:"type"`
			ID   string `json:"file_id"`
			File struct {
				Mime string `json:"mime_type"`
			} `json:"file"`
		}
		if json.Unmarshal(r, &p) == nil && p.Type == "file" && p.ID != "" && (p.File.Mime == "" || strings.HasPrefix(p.File.Mime, "image/")) {
			ids = append(ids, p.ID)
		}
	}
	var pieces []pieceDot
	api, ok := d.api.(*chatgpt.Client)
	if ok && len(ids) > 0 {
		ctx, annuler := context.WithTimeout(ctx, 20*time.Second)
		defer annuler()
		for _, file := range ids[:min(8, len(ids))] {
			id := fmt.Sprintf("dot-%x", sha256.Sum256([]byte(d.session.Room+"\x00"+file)))
			f.mu.Lock()
			var cache pieceDot
			if c := f.conv[filDot]; c != nil {
				for _, msg := range c.Messages {
					if msg.ID == "dot-"+m.ID {
						for _, p := range msg.Pieces {
							if p.ID == id {
								cache = p
							}
						}
					}
				}
			}
			f.mu.Unlock()
			if cache.ID != "" {
				if _, err := os.Stat(filepath.Join(filepath.Dir(f.chemin), cache.Name)); err == nil {
					pieces = append(pieces, cache)
					continue
				}
			}
			stream, err := api.OpenAttachment(ctx, d.session.Room, file, maxPhotoDot)
			if err != nil {
				continue
			}
			data, err := io.ReadAll(io.LimitReader(stream, maxPhotoDot+1))
			stream.Close()
			if err == nil {
				if p, ok := f.photoDot(id, data); ok {
					pieces = append(pieces, p)
				}
			}
		}
	}
	return d.integrerPieces(f, m, "", pieces, ancienne)
}
