package panel

import (
	"fmt"
	"github.com/InazumaV/V2bX/conf"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFallbackHandshake(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Grant-Fallback") != "1" {
			t.Error("missing opt-in")
		}
		w.Header().Set("X-Grant-Quota", "1")
		w.Header().Set("X-Grant-Protocol", "1")
		w.Header().Set("X-Grant-Revision", "1")
		if r.URL.Query().Get("node_id") == "1" {
			w.Header().Set("X-Grant-Fallback", "1")
		}
		fmt.Fprint(w, `{"users":[{"id":1,"uuid":"u","grant":"g","lease_expires":1234,"fallback":true,"fallback_domains":["login.example.org"]}]}`)
	}))
	defer s.Close()
	for _, id := range []int{1, 2} {
		c, err := New(&conf.ApiConfig{APIHost: s.URL, NodeID: id, NodeType: "vless", GrantSpoolDir: t.TempDir(), FallbackOnly: true})
		if err != nil {
			t.Fatal(err)
		}
		users, err := c.GetUserList()
		if (err == nil) != (id == 1) {
			t.Fatal(id, err)
		}
		if id == 2 {
			continue
		}
		u := users[0]
		for _, bad := range [][]string{nil, {"*.example.org"}, {"127.0.0.1"}, {"foo..com"}, {"foo.com:443"}, {"foo.com", ""}} {
			u.FallbackDomains = bad
			if c.queue.accept([]UserInfo{u}, "2") == nil {
				t.Fatal(bad)
			}
		}
		if c.queue.accept([]UserInfo{{Grant: "g", Id: 1, Uuid: "u", LeaseExpires: 123}}, "2") == nil {
			t.Fatal("ordinary grant on fallback node")
		}
	}
}
