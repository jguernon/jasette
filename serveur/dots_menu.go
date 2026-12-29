package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Only the local account can traverse serveur/ (0700). Never put login
// credentials in a command line, temporary file or replayable chat event.
func (f *filClaude) menuDot(ctx context.Context, dir string) func() {
	path := filepath.Join(dir, "dots.sock")
	if fi, err := os.Lstat(path); err == nil && fi.Mode()&os.ModeSocket != 0 {
		c, err := net.DialTimeout("unix", path, time.Second)
		if err == nil {
			c.Close()
			return func() {}
		}
		if errors.Is(err, syscall.ECONNREFUSED) {
			_ = os.Remove(path)
		}
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return func() {}
	}
	if os.Chmod(path, 0600) != nil {
		l.Close()
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(5 * time.Second))
				var req struct {
					Cmd     string
					Session json.RawMessage
				}
				if json.NewDecoder(io.LimitReader(c, 128<<10)).Decode(&req) != nil {
					return
				}
				c.SetDeadline(time.Now().Add(2 * time.Minute))
				if req.Cmd == "status" {
					f.mu.Lock()
					pret := f.dotPret
					f.mu.Unlock()
					json.NewEncoder(c).Encode(map[string]bool{"ready": pret})
					return
				}
				if req.Cmd != "dots_logout" && (req.Cmd != "dots_login" || len(req.Session) == 0) {
					return
				}
				ch := make(chan bool, 1)
				select {
				case f.dots <- cmdClaude{Cmd: req.Cmd, Session: req.Session, resultatMenu: ch}:
				default:
					return
				}
				select {
				case ok := <-ch:
					json.NewEncoder(c).Encode(map[string]bool{"ok": ok})
				case <-ctx.Done():
				case <-time.After(110 * time.Second):
				}
			}()
		}
	}()
	return func() { cancel(); l.Close() }
}
