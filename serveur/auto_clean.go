// Auto-clean is opt-in. The server owns the timer and serialises flag changes
// with runs. A client cannot inject a deadline, protected ID list or result.
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type cleanPlan struct {
	Minutes int      `json:"minutes"`
	Keep    bool     `json:"keep_flagged"`
	Flags   []string `json:"flags"`
	Next    int64    `json:"next"`
	Last    int64    `json:"last"`
	Removed []string `json:"removed"`
	Failure string   `json:"error,omitempty"`
	Run     int64    `json:"-"`
}

type cleanCommand struct {
	Action  string `json:"action"`
	Conv    string `json:"conv"`
	ID      string `json:"id"`
	Minutes *int   `json:"minutes"`
	Keep    *bool  `json:"keep_flagged"`
	Flag    *bool  `json:"flagged"`
}

const maxCleanFlags = 2000
const maxCleanPlans = 500

func cleanInterval(n int) bool {
	switch n {
	case 0, 5, 15, 30, 60, 360, 720, 1440, 2880, 10080, 43200:
		return true
	}
	return false
}

func (p *Pont) cleanSupported(conv string) bool {
	if !p.cleanCap || p.demo || !idValide(conv) {
		return false
	}
	switch p.svc {
	case "google":
		return true
	case "telegram":
		return len(conv) > 1 && (conv[0] == 'u' || conv[0] == 'g')
	case "whatsapp":
		return strings.HasSuffix(conv, "@s.whatsapp.net") || strings.HasSuffix(conv, "@lid") || strings.HasSuffix(conv, "@g.us")
	}
	return false
}

func (p *Pont) initClean() {
	p.cleanPath = filepath.Join(serveurDir(), "auto-clean-"+p.svc+".json")
	b, err := os.ReadFile(p.cleanPath)
	if os.IsNotExist(err) {
		return
	}
	var stored map[string]json.RawMessage
	if err != nil || json.Unmarshal(b, &stored) != nil || len(stored) > maxCleanPlans {
		logf("[%s] Auto-clean disabled: unreadable settings", p.svc)
		p.cleanPath = ""
		return
	}
	plans := make(map[string]cleanPlan)
	for id, raw := range stored {
		// Missing keep_flagged must never silently become "delete everything".
		var required cleanCommand
		var plan cleanPlan
		if !idValide(id) || json.Unmarshal(raw, &required) != nil || required.Minutes == nil || required.Keep == nil ||
			json.Unmarshal(raw, &plan) != nil || !cleanInterval(plan.Minutes) || plan.Minutes > 0 && plan.Next <= 0 ||
			len(plan.Flags) > maxCleanFlags || len(plan.Removed) > 2000 {
			p.cleanPath = ""
			logf("[%s] Auto-clean disabled: invalid schedule", p.svc)
			return
		}
		plans[id] = plan
	}
	p.clean = plans
}

func (p *Pont) saveClean() bool {
	b, err := json.Marshal(p.clean)
	return err == nil && p.cleanPath != "" && ecrireAtomique(p.cleanPath, b) == nil
}

// Under srv.mu. Never carry an old account's deletion settings across pairing.
func (p *Pont) forgetClean() {
	if len(p.clean) == 0 {
		return
	}
	old := p.clean
	p.clean = nil
	if !p.saveClean() {
		_ = os.Remove(p.cleanPath)
	}
	for conv := range old {
		p.srv.diffuserVerrouille(p.cleanFrame(conv, ""))
	}
}

func (p *Pont) cleanFrame(conv, problem string) []byte {
	plan, ok := p.clean[conv]
	if !ok {
		plan.Keep = true
	}
	if problem == "" {
		problem = plan.Failure
	}
	if plan.Flags == nil {
		plan.Flags = []string{}
	}
	if plan.Removed == nil {
		plan.Removed = []string{}
	}
	b, _ := json.Marshal(map[string]any{"ev": "auto_clean", "conv": conv, "supported": p.cleanSupported(conv) && p.cleanPath != "", "minutes": plan.Minutes, "keep_flagged": plan.Keep, "flags": plan.Flags, "last": plan.Last, "next": plan.Next, "busy": plan.Run != 0, "error": problem, "removed": plan.Removed})
	return emballer(p.svc, b)
}

func (p *Pont) configureClean(c *Client, b []byte, now int64) {
	var cmd cleanCommand
	if json.Unmarshal(b, &cmd) != nil || !idValide(cmd.Conv) {
		return
	}
	p.srv.mu.Lock()
	defer p.srv.mu.Unlock()
	reply := func(reason string) {
		select {
		case c.evs <- p.cleanFrame(cmd.Conv, reason):
		default:
		}
	}
	if !p.cleanSupported(cmd.Conv) {
		reply("unsupported")
		return
	}
	if p.cleanPath == "" {
		reply("failure")
		return
	}
	if cmd.Action == "get" {
		reply("")
		return
	}
	old, exists := p.clean[cmd.Conv]
	if !exists && len(p.clean) >= maxCleanPlans {
		reply("failure")
		return
	}
	if old.Run != 0 {
		reply("busy")
		return
	}
	plan := old
	if !exists {
		plan.Keep = true
	}
	switch cmd.Action {
	case "set":
		if cmd.Minutes == nil || cmd.Keep == nil || !cleanInterval(*cmd.Minutes) {
			reply("invalid")
			return
		}
		plan.Minutes = *cmd.Minutes
		plan.Keep = *cmd.Keep
		plan.Next = 0
		plan.Failure = ""
		if plan.Minutes > 0 {
			plan.Next = now + int64(plan.Minutes)*60000
		}
	case "flag":
		if !idValide(cmd.ID) || cmd.Flag == nil || strings.HasPrefix(cmd.ID, "tmp_") || slices.Contains(plan.Removed, cmd.ID) {
			reply("invalid")
			return
		}
		i := slices.Index(plan.Flags, cmd.ID)
		if *cmd.Flag && i < 0 {
			if len(plan.Flags) >= maxCleanFlags {
				reply("failure")
				return
			}
			plan.Flags = append(slices.Clone(plan.Flags), cmd.ID)
		} else if !*cmd.Flag && i >= 0 {
			plan.Flags = slices.Delete(slices.Clone(plan.Flags), i, i+1)
		}
	default:
		reply("invalid")
		return
	}
	if p.clean == nil {
		p.clean = make(map[string]cleanPlan)
	}
	p.clean[cmd.Conv] = plan
	if plan.Minutes == 0 && plan.Last == 0 && len(plan.Flags) == 0 && len(plan.Removed) == 0 {
		delete(p.clean, cmd.Conv)
	}
	if !p.saveClean() {
		if exists {
			p.clean[cmd.Conv] = old
		} else {
			delete(p.clean, cmd.Conv)
		}
		reply("failure")
		return
	}
	p.srv.diffuserVerrouille(p.cleanFrame(cmd.Conv, ""))
}

func (s *Serveur) cleanLoop() {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for now := range tick.C {
		for _, p := range s.ponts {
			p.checkClean(now.UnixMilli())
		}
	}
}

func (p *Pont) checkClean(now int64) {
	p.srv.mu.Lock()
	defer p.srv.mu.Unlock()
	if !p.pret || !p.cleanCap || p.cleanPath == "" {
		return
	}
	// Rate limit the bridge to one destructive job at a time.
	for _, plan := range p.clean {
		if plan.Run != 0 {
			return
		}
	}
	for conv, plan := range p.clean {
		if !p.cleanSupported(conv) || plan.Minutes == 0 || plan.Next <= 0 || plan.Next > now {
			continue
		}
		protected := []string{}
		if plan.Keep {
			protected = plan.Flags
		}
		plan.Run = now
		p.clean[conv] = plan
		// Do not include messages arriving while the server was unavailable.
		b, _ := json.Marshal(map[string]any{"cmd": "auto_clean_run", "conv": conv, "run": now, "until": plan.Next, "protected": protected})
		p.srv.diffuserVerrouille(p.cleanFrame(conv, ""))
		go func() {
			// Recheck after waiting for the write lock. A re-pairing or a
			// bridge restart may have invalidated the job in the meantime.
			p.muEntree.Lock()
			p.srv.mu.Lock()
			valid := p.pret && p.cleanCap && p.clean[conv].Run == now
			p.srv.mu.Unlock()
			err := errPontArrete
			if valid && p.entree != nil {
				_, err = p.entree.Write(append(b, '\n'))
			}
			p.muEntree.Unlock()
			if err != nil {
				p.srv.mu.Lock()
				defer p.srv.mu.Unlock()
				p.finishClean(conv, now, false, nil, time.Now().UnixMilli())
			}
		}()
		return
	}
}

// Only accept confirmations for a job this server actually dispatched.
// Failures retain the successful subset but do not advance the last-success marker.
func (p *Pont) finishClean(conv string, run int64, ok bool, removed []string, now int64) {
	p.handleClean(conv, run, ok, false, removed, now)
}
func (p *Pont) handleClean(conv string, run int64, ok, progress bool, removed []string, now int64) {
	plan, exists := p.clean[conv]
	if !exists || run == 0 || plan.Run != run {
		return
	}
	seen := make(map[string]bool)
	if plan.Keep {
		for _, id := range plan.Flags {
			seen[id] = true
		}
	}
	ids := []string{}
	for _, id := range removed {
		if idValide(id) && !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	if len(ids) > 0 {
		if !plan.Keep {
			plan.Flags = slices.DeleteFunc(plan.Flags, func(id string) bool { return seen[id] })
		}
		plan.Removed = append(plan.Removed, ids...)
		if len(plan.Removed) > 2000 {
			plan.Removed = slices.Clone(plan.Removed[len(plan.Removed)-2000:])
		}
		p.cache.mu.Lock()
		if cc := p.cache.convs[conv]; cc != nil {
			deleted := make(map[string]bool)
			for _, id := range ids {
				deleted[id] = true
			}
			cc.items = slices.DeleteFunc(cc.items, func(m msgCache) bool { return deleted[m.id] })
			cc.session = false
			p.cache.sale = true
		}
		p.cache.mu.Unlock()
	}
	if progress {
		p.clean[conv] = plan
		p.saveClean()
		p.srv.diffuserVerrouille(p.cleanFrame(conv, ""))
		return
	}
	plan.Run = 0
	plan.Next = now + int64(plan.Minutes)*60000
	plan.Failure = "failure"
	if ok {
		plan.Last = now
		plan.Failure = ""
	}
	p.clean[conv] = plan
	if !p.saveClean() {
		plan.Failure = "failure"
		p.clean[conv] = plan
	}
	p.srv.diffuserVerrouille(p.cleanFrame(conv, ""))
}

// Called under srv.mu for both normal and intentional bridge exits.
func (p *Pont) stopClean() {
	p.cleanCap = false
	for conv, plan := range p.clean {
		if plan.Run != 0 {
			p.finishClean(conv, plan.Run, false, nil, time.Now().UnixMilli())
		}
	}
}
