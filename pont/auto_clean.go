package main

import (
	"context"
	"time"

	"go.mau.fi/mautrix-gmessages/pkg/libgm/gmproto"
)

// DeleteMessage affects the paired phone, never the recipients. Enumerate
// the whole history before deleting so a missing cursor cannot skip a page.
func (p *Pont) autoClean(cmd Cmd) {
	removed := []string{}
	ok := false
	defer func() {
		emit("auto_clean_result", map[string]any{"conv": cmd.Conv, "run": cmd.Run, "ok": ok, "removed": removed})
	}()
	cli := p.client()
	if cli == nil || cmd.Conv == "" || cmd.Until <= 0 || cmd.Run < cmd.Until {
		return
	}
	ctx, cancel := context.WithTimeout(p.ctx, 15*time.Minute)
	defer cancel()
	skip := map[string]bool{}
	for _, id := range cmd.Protected {
		skip[id] = true
	}
	var cursor *gmproto.Cursor
	var ids []string
	for {
		if p.client() != cli || ctx.Err() != nil {
			return
		}
		resp, err := cli.FetchMessages(ctx, cmd.Conv, 100, cursor)
		if err != nil || resp == nil {
			return
		}
		for _, m := range resp.GetMessages() {
			id := m.GetMessageID()
			if m.GetConversationID() != cmd.Conv || id == "" || m.GetTimestamp() <= 0 {
				return
			}
			if m.GetTimestamp()/1000 <= cmd.Until && !skip[id] {
				skip[id] = true
				ids = append(ids, id)
			}
		}
		next := resp.GetCursor()
		if len(resp.GetMessages()) == 0 || next == nil {
			break
		}
		if cursor != nil && cursor.LastItemID == next.LastItemID {
			return
		}
		cursor = next
	}
	for _, id := range ids {
		if p.client() != cli || ctx.Err() != nil {
			return
		}
		result, err := cli.DeleteMessage(ctx, id)
		if err != nil || !result.GetSuccess() {
			return
		}
		p.mu.Lock()
		delete(p.msgs, id)
		p.mu.Unlock()
		removed = append(removed, id)
		if len(removed) == 100 {
			emit("auto_clean_result", map[string]any{"conv": cmd.Conv, "run": cmd.Run, "progress": true, "removed": removed})
			removed = nil
		}
	}
	ok = true
	if len(ids) > 0 && p.client() == cli {
		go p.listConversations(100)
	}
}
