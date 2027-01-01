package main

import (
	"slices"
	"testing"

	"go.mau.fi/whatsmeow/appstate"
)

func TestDeleteForMeOnly(t *testing.T) {
	row := &msgRow{Message: Message{ID: "example", Conv: "123@g.us", Time: 123000}}
	if _, ok := cleanMutation(row); ok {
		t.Fatal("accepted unknown group participant")
	}
	row.SenderJID = "456@s.whatsapp.net"
	mutation, ok := cleanMutation(row)
	if !ok || !slices.Equal(mutation.Index, []string{appstate.IndexDeleteMessageForMe, row.Conv, row.ID, "0", row.SenderJID}) {
		t.Fatalf("unexpected mutation: %v", mutation.Index)
	}
	action := mutation.Value.GetDeleteMessageForMeAction()
	if action == nil || action.GetDeleteMedia() || action.GetMessageTimestamp() != 123 {
		t.Fatal("wrong scope or time")
	}
	row.FromMe = true
	mutation, ok = cleanMutation(row)
	if !ok || !slices.Equal(mutation.Index, []string{appstate.IndexDeleteMessageForMe, row.Conv, row.ID, "1", "0"}) {
		t.Fatal("wrong own message target")
	}
}
