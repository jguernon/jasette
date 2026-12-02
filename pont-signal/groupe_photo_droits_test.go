package main

import (
	"testing"

	"github.com/google/uuid"
	"go.mau.fi/mautrix-signal/pkg/signalmeow"
)

// peutChangerInfos: any member may change the photo, unless the group
// keeps it for admins; never someone outside the group.
func TestPeutChangerInfos(t *testing.T) {
	moi, autre := uuid.New(), uuid.New()
	groupe := func(role signalmeow.GroupMemberRole, attributs signalmeow.AccessControl) *signalmeow.Group {
		return &signalmeow.Group{
			Members:       []*signalmeow.GroupMember{{ACI: autre, Role: signalmeow.GroupMember_ADMINISTRATOR}, {ACI: moi, Role: role}},
			AccessControl: &signalmeow.GroupAccessControl{Attributes: attributs},
		}
	}
	cas := []struct {
		g    *signalmeow.Group
		peut bool
	}{
		{groupe(signalmeow.GroupMember_DEFAULT, signalmeow.AccessControl_MEMBER), true},
		{groupe(signalmeow.GroupMember_DEFAULT, signalmeow.AccessControl_ADMINISTRATOR), false},
		{groupe(signalmeow.GroupMember_ADMINISTRATOR, signalmeow.AccessControl_ADMINISTRATOR), true},
		{&signalmeow.Group{Members: []*signalmeow.GroupMember{{ACI: autre}}}, false},
		{nil, false},
	}
	for i, c := range cas {
		if got := peutChangerInfos(c.g, moi); got != c.peut {
			t.Errorf("cas %d : %v, attendu %v", i, got, c.peut)
		}
	}
}
