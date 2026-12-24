package node

import (
	"github.com/InazumaV/V2bX/api/panel"
	"testing"
)

func TestLeaseExpiry(t *testing.T) {
	old := []panel.UserInfo{{Uuid: "a", LeaseExpires: 10}}
	live := validUsers(old, 10)
	deleted, added := compareUserList(old, live)
	if live == nil || len(deleted) != 1 || len(added) != 0 {
		t.Fatal("last credential not removed")
	}
	if len(validUsers(old, 9)) != 1 {
		t.Fatal("early removal")
	}
}
