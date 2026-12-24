package sing

import (
	"github.com/InazumaV/V2bX/api/panel"
	"io"
	"net"
	"testing"
	"time"
)

func TestLeaseSelectiveClose(t *testing.T) {
	var index sessionIndex
	old := panel.UserInfo{Uuid: "old", Grant: "a"}
	next := panel.UserInfo{Uuid: "next", Grant: "a"}
	other := panel.UserInfo{Uuid: "other", Grant: "b"}
	index.allow("in", []panel.UserInfo{old, other})
	open := func(user string) net.Conn {
		x, y := net.Pipe()
		t.Cleanup(func() { x.Close(); y.Close() })
		index.attach("in", user, x)
		return y
	}
	a, b := open("old"), open("other")
	check := func(c net.Conn, closed bool) {
		t.Helper()
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Millisecond))
		_, e := c.Read(make([]byte, 1))
		if (e == io.EOF) != closed {
			t.Fatalf("closed=%v got %v", closed, e)
		}
	}
	index.allow("in", []panel.UserInfo{next})
	index.remove("in", []panel.UserInfo{old})
	check(a, false)
	check(open("old"), true)
	fresh := open("next")
	index.remove("in", []panel.UserInfo{next})
	check(a, true)
	check(fresh, true)
	check(b, false)
	index.remove("in", []panel.UserInfo{other})
	check(b, true)
}
