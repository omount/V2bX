package node

import (
	"github.com/InazumaV/V2bX/api/panel"
	"testing"
)

func TestGrantExpiry(t *testing.T) {
	old := panel.UserInfo{Uuid: "a", Grant: "v", Id: 1, LeaseExpires: 10}
	next := old
	next.Grant = "f"
	next.LeaseExpires = 20
	d, a := compareUserList([]panel.UserInfo{old}, []panel.UserInfo{next})
	if len(d) != 1 || len(a) != 1 || len(validUsers([]panel.UserInfo{old, next}, 10)) != 1 {
		t.Fatal("grant not revoked")
	}
}

func TestGrantFailClosed(t *testing.T) {
	users := []panel.UserInfo{{Uuid: "a", LeaseExpires: 999}}
	if len(grantUsers(users, 120, 1, 1)) != 1 || len(grantUsers(users, 121, 1, 100)) != 0 || len(grantUsers(users, 121, 100, 1)) != 0 {
		t.Fatal("stale state accepted")
	}
}
