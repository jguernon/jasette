package main

// Stable identifiers shared by all clients. The colon keeps dedicated bots
// distinct from arbitrary MCP titles normalized by idClaude.
type assistant struct{ id, nom, source string }

var catalogueIA = map[string]assistant{
	"dots":     {"assistant:dots", "ChatGPT Dots", "chatgpt"},
	"grok-bot": {"assistant:grok-bot", "Grok Bot", "grok"},
	"muse":     {"assistant:muse", "Muse · Meta", ""},
	"claude":   {"claude", "Claude", "claude"},
}

// No synthetic message, unread badge or forced navigation on other devices.
// A retried command must not reorder the inbox or overwrite an existing chat.
func (f *filClaude) ajouterAssistant(cle string) {
	a, ok := catalogueIA[cle]
	if !ok {
		f.emit("error", map[string]any{"where": "assistant_add", "text": "Assistant inconnu"})
		return
	}
	f.mu.Lock()
	c := f.conv[a.id]
	if c == nil {
		c = &convClaude{Nom: a.nom, SourceIA: a.source}
		f.conv[a.id] = c
	}
	if c.Ajout == 0 {
		c.Ajout = f.horodater()
		if err := f.sauver(); err != nil {
			c.Ajout = 0
			if len(c.Messages) == 0 {
				delete(f.conv, a.id)
			}
			f.mu.Unlock()
			f.emit("error", map[string]any{"where": "assistant_add", "text": "Enregistrement impossible"})
			return
		}
	}
	it := f.item(a.id)
	f.mu.Unlock()
	f.emit("conversation", map[string]any{"item": it})
}

// Resolve display names on the server so existing chats and new clients agree.
// Leave the service label and the original profile untouched.
func nomAssistant(id, nom string) string {
	switch id {
	case filDot:
		if nom == "" || nom == "ChatGPT Dots" || nom == "Dots" {
			return "Blip"
		}
	case "assistant:grok-bot":
		if nom == "" || nom == "Grok Bot" || nom == "Grok" {
			return "Nova"
		}
	case "assistant:muse":
		if nom == "" || nom == "Muse · Meta" || nom == "Muse" {
			return "Milo"
		}
	}
	return nom
}
