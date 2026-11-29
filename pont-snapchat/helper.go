package main

// The Node helper: finding it, launching it, and the JSON-lines link
// (requests with an id, replies with the same id, events without).

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// helperErr: an error the helper answered (see helper/protocole.mjs).
type helperErr struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *helperErr) Error() string { return e.Code + ": " + e.Message }

// helperEvent: {"ev":"message","item":{...}}, {"ev":"error","code":…}…
type helperEvent struct {
	Ev      string          `json:"ev"`
	Item    json.RawMessage `json:"item"`
	State   string          `json:"state"`
	Code    string          `json:"code"`
	Message string          `json:"message"`
}

// helperConn: what the bridge needs from a helper (tests use a fake).
type helperConn interface {
	// Call sends a request and waits for its reply.
	Call(ctx context.Context, cmd string, fields map[string]any) (json.RawMessage, error)
	// Events: the helper's events; closed when the helper is gone.
	Events() <-chan helperEvent
	Close() error
}

type reply struct {
	ID     *int64          `json:"id"`
	OK     bool            `json:"ok"`
	Result json.RawMessage `json:"result"`
	Error  *helperErr      `json:"error"`
}

// lineHelper: a helper over any pair of pipes (a process, or a test stub).
type lineHelper struct {
	w       io.WriteCloser
	wmu     sync.Mutex
	mu      sync.Mutex
	next    int64
	pending map[int64]chan reply
	events  chan helperEvent
	done    chan struct{}
	closeFn func() error
}

var errHelperGone = errors.New("le module Snapchat s'est arrêté / the Snapchat helper stopped")

func newLineHelper(r io.Reader, w io.WriteCloser, closeFn func() error) *lineHelper {
	h := &lineHelper{w: w, pending: map[int64]chan reply{}, events: make(chan helperEvent, 256), done: make(chan struct{}), closeFn: closeFn}
	go h.read(r)
	return h
}

func (h *lineHelper) read(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 8<<20)
	for sc.Scan() {
		line := sc.Bytes()
		var probe struct {
			Ev string `json:"ev"`
		}
		if json.Unmarshal(line, &probe) != nil {
			logf("helper : ligne illisible ignorée")
			continue
		}
		if probe.Ev != "" {
			var ev helperEvent
			if json.Unmarshal(line, &ev) == nil {
				h.events <- ev
			}
			continue
		}
		var rp reply
		if json.Unmarshal(line, &rp) != nil || rp.ID == nil {
			continue
		}
		h.mu.Lock()
		ch := h.pending[*rp.ID]
		delete(h.pending, *rp.ID)
		h.mu.Unlock()
		if ch != nil {
			ch <- rp
		}
	}
	h.mu.Lock()
	for id, ch := range h.pending {
		close(ch)
		delete(h.pending, id)
	}
	h.mu.Unlock()
	close(h.done)
	close(h.events)
}

func (h *lineHelper) Call(ctx context.Context, cmd string, fields map[string]any) (json.RawMessage, error) {
	req := map[string]any{}
	for k, v := range fields {
		req[k] = v
	}
	h.mu.Lock()
	h.next++
	id := h.next
	ch := make(chan reply, 1)
	h.pending[id] = ch
	h.mu.Unlock()
	req["id"] = id
	req["cmd"] = cmd
	b, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	h.wmu.Lock()
	_, err = h.w.Write(append(b, '\n'))
	h.wmu.Unlock()
	if err != nil {
		h.mu.Lock()
		delete(h.pending, id)
		h.mu.Unlock()
		return nil, errHelperGone
	}
	select {
	case rp, ok := <-ch:
		if !ok {
			return nil, errHelperGone
		}
		if !rp.OK {
			if rp.Error == nil {
				rp.Error = &helperErr{Code: "internal", Message: "réponse vide"}
			}
			return nil, rp.Error
		}
		return rp.Result, nil
	case <-h.done:
		return nil, errHelperGone
	case <-ctx.Done():
		h.mu.Lock()
		delete(h.pending, id)
		h.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (h *lineHelper) Events() <-chan helperEvent { return h.events }

func (h *lineHelper) Close() error {
	_ = h.w.Close()
	if h.closeFn != nil {
		return h.closeFn()
	}
	return nil
}

// ---- Finding Node and the helper ----

// errNode / errHelperAbsent: the « unavailable » state's texts.
var (
	errNode = errors.New("Node.js manquant (version 22 ou plus) : installez-le pour utiliser Snapchat / " +
		"Node.js missing (version 22 or later): install it to use Snapchat")
	errHelperAbsent = errors.New("module Snapchat (snapchat-helper) introuvable : réinstallez Jasette / " +
		"Snapchat helper (snapchat-helper) not found: reinstall Jasette")
)

// findHelper: JASETTE_SNAPCHAT_HELPER (the folder or its index.mjs), then
// `snapchat-helper/` next to this binary (or in ../Resources, macOS).
func findHelper() (string, error) {
	var cands []string
	if v := os.Getenv("JASETTE_SNAPCHAT_HELPER"); v != "" {
		if strings.HasSuffix(v, ".mjs") || strings.HasSuffix(v, ".js") {
			cands = append(cands, v)
		} else {
			cands = append(cands, filepath.Join(v, "index.mjs"))
		}
	} else if exe, err := os.Executable(); err == nil {
		if r, err := filepath.EvalSymlinks(exe); err == nil {
			exe = r
		}
		cands = append(cands, filepath.Join(filepath.Dir(exe), "snapchat-helper", "index.mjs"))
		// macOS: Jasette.app/Contents/MacOS/jasette-snapchat, the helper in
		// Contents/Resources (only code belongs in Contents/MacOS).
		cands = append(cands, filepath.Join(filepath.Dir(exe), "..", "Resources", "snapchat-helper", "index.mjs"))
	}
	for _, c := range cands {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c, nil
		}
	}
	return "", errHelperAbsent
}

// findNode: JASETTE_NODE (only it, when set); otherwise `node` from the PATH,
// then the usual places a launcher's minimal PATH misses (a node bundled next
// to this binary, /usr/local/bin, Homebrew, nvm, Program Files): the first one
// of version 22 or later.
func findNode() (string, error) {
	if node := os.Getenv("JASETTE_NODE"); node != "" {
		if nodeVersionOK(node) {
			return node, nil
		}
		return "", errNode
	}
	for _, node := range nodeCandidates() {
		if nodeVersionOK(node) {
			return node, nil
		}
	}
	return "", errNode
}

func nodeCandidates() []string {
	exe := "node"
	if runtime.GOOS == "windows" {
		exe = "node.exe"
	}
	var c []string
	if p, err := exec.LookPath("node"); err == nil {
		c = append(c, p)
	}
	if moi, err := os.Executable(); err == nil {
		if r, err := filepath.EvalSymlinks(moi); err == nil {
			moi = r
		}
		d := filepath.Dir(moi)
		c = append(c, filepath.Join(d, "node", "bin", exe), filepath.Join(d, "node", exe))
	}
	switch runtime.GOOS {
	case "windows":
		for _, v := range []string{"ProgramFiles", "LOCALAPPDATA"} {
			if d := os.Getenv(v); d != "" {
				c = append(c, filepath.Join(d, "nodejs", exe), filepath.Join(d, "Programs", "nodejs", exe))
			}
		}
	default:
		c = append(c, "/usr/local/bin/node", "/opt/homebrew/bin/node", "/usr/bin/node")
	}
	if home, err := os.UserHomeDir(); err == nil {
		// nvm: the most recent installed version first.
		vs, _ := filepath.Glob(filepath.Join(home, ".nvm", "versions", "node", "v*", "bin", exe))
		sort.Slice(vs, func(i, j int) bool { return versionNode(vs[i]) > versionNode(vs[j]) })
		c = append(c, vs...)
	}
	return c
}

// versionNode: the major version in an nvm path (…/v22.1.0/bin/node), for sorting.
func versionNode(p string) int {
	v := filepath.Base(filepath.Dir(filepath.Dir(p)))
	maj, _, _ := strings.Cut(strings.TrimPrefix(v, "v"), ".")
	n, _ := strconv.Atoi(maj)
	return n
}

func nodeVersionOK(node string) bool {
	if st, err := os.Stat(node); err != nil || st.IsDir() {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, node, "--version").Output()
	return err == nil && nodeAssezRecent(string(b))
}

func nodeAssezRecent(v string) bool {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	maj, _, _ := strings.Cut(v, ".")
	n, err := strconv.Atoi(maj)
	return err == nil && n >= 22
}

// launchProcess: the real helper, `node index.mjs --store <file> --bundle <dir>`.
func launchProcess(ctx context.Context, store, bundle string) (helperConn, error) {
	node, err := findNode()
	if err != nil {
		return nil, err
	}
	script, err := findHelper()
	if err != nil {
		return nil, err
	}
	args := []string{script, "--store", store}
	if bundle != "" {
		args = append(args, "--bundle", bundle)
	}
	if os.Getenv("JASETTE_SNAPCHAT_FAKE") == "1" {
		args = append(args, "--fake") // development: offline fake client
	}
	c := exec.Command(node, args...)
	c.Dir = filepath.Dir(script)
	c.Stderr = os.Stderr
	c.Env = append(os.Environ(), "NODE_ENV=production")
	stdin, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, fmt.Errorf("lancement du module Snapchat : %w", err)
	}
	var once sync.Once
	closeFn := func() error {
		once.Do(func() {
			// stdin closed: the helper exits by itself; otherwise, after 5 s, kill.
			done := make(chan struct{})
			go func() { _ = c.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				_ = c.Process.Kill()
				<-done
			}
		})
		return nil
	}
	return newLineHelper(stdout, stdin, closeFn), nil
}
