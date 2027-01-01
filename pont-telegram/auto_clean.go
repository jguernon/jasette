package main

import (
	"context"
	"github.com/gotd/td/tg"
	"time"
)

// Only Telegram's per-account delete is allowed. Channel and supergroup
// deletions use a different, shared API and are deliberately unsupported.
func (p *Pont) autoClean(cmd Cmd) {
	ok := false
	defer func() { emit("auto_clean_result", map[string]any{"conv": cmd.Conv, "run": cmd.Run, "ok": ok}) }()
	api := p.tgAPI()
	kind, _, valid := splitKey(cmd.Conv)
	if !valid || kind == 'c' || api == nil || cmd.Until <= 0 || cmd.Run < cmd.Until {
		return
	}
	peer, err := p.inputPeer(cmd.Conv)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(p.ctx, 15*time.Minute)
	defer cancel()
	skip := map[string]bool{}
	for _, id := range cmd.Protected {
		skip[id] = true
	}
	offset := 0
	for {
		if p.tgAPI() != api || ctx.Err() != nil {
			return
		}
		history, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: peer, OffsetID: offset, Limit: 100})
		if err != nil {
			return
		}
		var page []tg.MessageClass
		switch h := history.(type) {
		case *tg.MessagesMessages:
			page = h.Messages
		case *tg.MessagesMessagesSlice:
			page = h.Messages
		default:
			return
		}
		if len(page) == 0 {
			break
		}
		previous := offset
		var nums []int
		for _, raw := range page {
			id := raw.GetID()
			if id <= 0 {
				return
			}
			if offset == 0 || id < offset {
				offset = id
			}
			var date int
			var conv string
			switch m := raw.(type) {
			case *tg.Message:
				date = m.Date
				conv = peerKey(m.PeerID)
			case *tg.MessageService:
				date = m.Date
				conv = peerKey(m.PeerID)
			case *tg.MessageEmpty:
				continue
			default:
				return
			}
			if conv != cmd.Conv || date <= 0 {
				return
			}
			if int64(date)*1000 <= cmd.Until && !skip[msgKey(conv, id)] {
				nums = append(nums, id)
			}
		}
		if offset == previous {
			return
		}
		if len(nums) > 0 {
			if p.tgAPI() != api {
				return
			}
			if _, err := api.MessagesDeleteMessages(ctx, &tg.MessagesDeleteMessagesRequest{ID: nums, Revoke: false}); err != nil {
				return
			}
			ids := make([]string, 0, len(nums))
			saved := true
			for _, n := range nums {
				id := msgKey(cmd.Conv, n)
				ids = append(ids, id)
				if _, err := p.db.ExecContext(ctx, "DELETE FROM jasette_msg WHERE conv=$1 AND id=$2", cmd.Conv, id); err != nil {
					saved = false
				}
			}
			emit("auto_clean_result", map[string]any{"conv": cmd.Conv, "run": cmd.Run, "progress": true, "removed": ids})
			if !saved {
				return
			}
		}
		if offset <= 1 {
			break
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
