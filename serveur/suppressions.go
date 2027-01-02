package main

import "encoding/json"

// Reconcile delayed live updates and history pages before they reach clients,
// MCP or notifications. IDs are scoped to the bridge and conversation. Missing
// messages on a partial page do not prove that the user deleted them.
func (c *Cache) reconcileRemovals(line []byte, kind, conv string) []byte {
	if c == nil {
		return line
	}
	var single struct{ Item teteMsg }
	if kind == "message" {
		if json.Unmarshal(line, &single) != nil {
			return line
		}
		conv = single.Item.Conv
	}
	c.mu.Lock()
	var removed map[string]json.RawMessage
	if thread := c.convs[conv]; thread != nil {
		for _, m := range thread.items {
			if m.removed && len(m.brut) > 0 {
				if removed == nil {
					removed = make(map[string]json.RawMessage)
				}
				removed[m.id] = m.brut
			}
		}
	}
	c.mu.Unlock()
	if removed == nil && (kind != "message" || single.Item.System != "deleted") {
		return line
	}
	var event map[string]json.RawMessage
	if json.Unmarshal(line, &event) != nil {
		return line
	}
	if kind == "message" {
		if old := removed[single.Item.ID]; old != nil {
			event["item"] = old
		} else if single.Item.System == "deleted" {
			single.Item.TmpID = ""
			event["item"], _ = json.Marshal(single.Item)
		} else {
			return line
		}
	} else {
		var items []json.RawMessage
		if json.Unmarshal(event["items"], &items) != nil {
			return line
		}
		changed := false
		for i, item := range items {
			var key teteMsg
			if json.Unmarshal(item, &key) != nil || key.Conv != conv {
				continue
			}
			if old := removed[key.ID]; old != nil {
				items[i] = old
				changed = true
			}
		}
		if !changed {
			return line
		}
		event["items"], _ = json.Marshal(items)
	}
	out, err := json.Marshal(event)
	if err != nil {
		return line
	}
	return out
}
