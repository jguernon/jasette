package main

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

// An app-state deletion for our own devices only. Never use Revoke or
// DeleteChat: those would affect other people or erase protected messages.
func cleanMutation(m *msgRow) (appstate.MutationInfo, bool) {
	target := m.ChatJID
	if target == "" {
		target = m.Conv
	}
	jid, err := types.ParseJID(target)
	if err != nil || jid.IsEmpty() || m.ID == "" || m.Time <= 0 {
		return appstate.MutationInfo{}, false
	}
	sender, from := "0", "0"
	if m.FromMe {
		from = "1"
	} else if jid.Server == types.GroupServer {
		if m.SenderJID == "" {
			return appstate.MutationInfo{}, false
		}
		sender = m.SenderJID
	}
	return appstate.MutationInfo{
		Index: []string{appstate.IndexDeleteMessageForMe, jid.String(), m.ID, from, sender}, Version: 3,
		Value: &waSyncAction.SyncActionValue{DeleteMessageForMeAction: &waSyncAction.DeleteMessageForMeAction{
			DeleteMedia: proto.Bool(false), MessageTimestamp: proto.Int64(m.Time / 1000),
		}},
	}, true
}

func (p *Pont) autoClean(cmd Cmd) {
	ok := false
	defer func() { emit("auto_clean_result", map[string]any{"conv": cmd.Conv, "run": cmd.Run, "ok": ok}) }()
	cli, err := p.readyClient()
	if err != nil || cmd.Conv == "" || cmd.Until <= 0 || cmd.Run < cmd.Until {
		return
	}
	ctx, cancel := context.WithTimeout(p.ctx, 15*time.Minute)
	defer cancel()
	skip := map[string]bool{}
	for _, id := range cmd.Protected {
		skip[id] = true
	}
	after := ""
	for {
		if p.client() != cli || ctx.Err() != nil {
			return
		}
		rows, err := p.db.QueryContext(ctx, "SELECT id,data FROM jasette_msg WHERE conv=$1 AND id>$2 AND time>0 AND time<=$3 ORDER BY id LIMIT 50", cmd.Conv, after, cmd.Until)
		if err != nil {
			return
		}
		patch := appstate.PatchInfo{Type: appstate.WAPatchRegularHigh}
		var ids []string
		previous := after
		for rows.Next() {
			var data []byte
			if rows.Scan(&after, &data) != nil {
				rows.Close()
				return
			}
			if skip[after] || strings.HasPrefix(after, "tmp_") {
				continue
			}
			var m msgRow
			if json.Unmarshal(data, &m) != nil || m.ID != after || m.Conv != cmd.Conv || m.Time > cmd.Until {
				rows.Close()
				return
			}
			mutation, valid := cleanMutation(&m)
			if !valid {
				rows.Close()
				return
			}
			patch.Mutations = append(patch.Mutations, mutation)
			ids = append(ids, m.ID)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return
		}
		if previous == after {
			break
		}
		if len(ids) == 0 {
			continue
		}
		if p.client() != cli || cli.SendAppState(ctx, patch) != nil {
			return
		}
		saved := true
		for _, id := range ids {
			if _, err := p.db.ExecContext(ctx, "DELETE FROM jasette_msg WHERE conv=$1 AND id=$2", cmd.Conv, id); err != nil {
				saved = false
			}
		}
		emit("auto_clean_result", map[string]any{"conv": cmd.Conv, "run": cmd.Run, "progress": true, "removed": ids})
		if !saved {
			return
		}
	}
	p.refreshCleanPreview(cmd)
	ok = true
}

// A message received since the deadline wins over the cleanup's preview.
func (p *Pont) refreshCleanPreview(cmd Cmd) {
	latest := p.queryMsgs(cmd.Conv, 0, "", 1)
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.convs[cmd.Conv]
	if c == nil || c.LastTime > cmd.Until {
		return
	}
	c.LastTime, c.LastText, c.LastFromMe = 0, "", false
	if len(latest) > 0 {
		r := latest[0]
		c.LastTime, c.LastText, c.LastFromMe = r.Time, previewOf(r.Body, r.Attachments), r.FromMe
	}
	p.saveConv(cmd.Conv, c)
	p.listDirty = true
}
