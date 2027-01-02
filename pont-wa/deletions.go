package main

// Keep a content-free marker so a later history sync cannot resurrect the body.
func (p *Pont) removeMessage(conv, id string) {
	r := p.getMsg(id)
	if r == nil || r.Conv != conv || r.System == "deleted" {
		return
	}
	r.Message = Message{ID: id, Conv: conv, Time: r.Time, FromMe: r.FromMe, System: "deleted", Text: "🚫 Message retiré"}
	r.Body, r.Readers = "", nil
	p.putMsg(r)
	p.noteLastIfLatest(conv, r)
	emit("message", map[string]any{"item": r.Message})
}

// A delayed delete must not erase a later conversation with the same contact.
func (p *Pont) removeThread(conv string, until int64) {
	if conv == "" || until <= 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	c := p.convs[conv]
	if c == nil || c.LastTime > until || c.RemovedThrough >= until {
		return
	}
	if _, err := p.db.ExecContext(p.ctx, "DELETE FROM jasette_msg WHERE conv=$1 AND time<=$2", conv, until); err != nil {
		return
	}
	c.RemovedThrough = until
	c.Hidden, c.LastText, c.LastTime, c.LastFromMe = true, "", 0, false
	p.saveConv(conv, c)
	p.listDirty = true
	emit("deleted", map[string]any{"conv": conv})
}
