// « Quoi de neuf ? » (What's new?): notes and statuses (PROTOCOLE.md, §5.12).
//
// The note_set, note_clear and notes_list commands pass as is to the
// bridge of the service chosen by the client (one frame per service); the server
// keeps each bridge's last note_moi and Instagram's last `notes` list
// to replay them (ponts.go). Here: the notes_contacts setting,
// passed to the Instagram bridge like presence_en_ligne.
package main

import (
	"encoding/json"
	"errors"
)

// The bridge that reads contacts' notes.
const serviceNotesContacts = "instagram"

func envNotes(on bool) string {
	if on {
		return "JASETTE_NOTES=1"
	}
	return "JASETTE_NOTES=0"
}

// notesContactsChange: the notes_contacts mark just changed. The Instagram
// bridge receives the command (without restarting); when disabled, the kept list
// is forgotten. Call under s.mu.
func (s *Serveur) notesContactsChange(on bool) {
	p := s.ponts[serviceNotesContacts]
	if p == nil {
		return
	}
	if !on {
		p.notes = nil
	}
	cmd, _ := json.Marshal(map[string]any{"cmd": "notes_contacts", "on": on})
	go func() {
		if err := p.envoyer(cmd); err != nil && !errors.Is(err, errPontArrete) {
			logf("[%s] notes_contacts : %v", p.svc, err)
		}
	}()
}
