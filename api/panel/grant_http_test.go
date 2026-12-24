package panel

import (
	"encoding/json"
	"fmt"
	"github.com/InazumaV/V2bX/conf"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGrantHTTP(t *testing.T) {
	var calls int
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Grant-Protocol") != "1" || r.URL.Query().Get("grant_version") != "1" {
			t.Error("no opt-in")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/server/UniProxy/user":
			w.Header().Set("X-Grant-Quota", "1")
			w.Header().Set("X-Grant-Protocol", "1")
			w.Header().Set("X-Grant-Revision", "5")
			fmt.Fprint(w, `{"users":[{"id":4,"grant":"g","uuid":"a","lease_expires":1234}]}`)
		case "/api/v1/server/UniProxy/grant-push":
			var b GrantBatch
			if err := json.NewDecoder(r.Body).Decode(&b); err != nil || len(b.Items) != 1 {
				t.Error(err)
			}
			calls++
			if calls == 1 {
				fmt.Fprint(w, `{"status":"ok","batch_id":"unexpected"}`)
				return
			}
			fmt.Fprintf(w, `{"status":"ok","batch_id":%q}`, b.BatchID)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer s.Close()
	cfg := &conf.ApiConfig{NodeID: 4, APIHost: s.URL, NodeType: "vless", GrantSpoolDir: t.TempDir()}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	users, err := c.GetUserList()
	if err != nil || len(users) != 1 {
		t.Fatal(users, err)
	}
	if err = c.PersistGrants([]UserTraffic{{GrantID: "g", Upload: 1}}); err != nil {
		t.Fatal(err)
	}
	if c.FlushGrants() == nil || c.queue.first() == nil {
		t.Fatal("wrong ack accepted")
	}
	c, err = New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.FlushGrants(); err != nil || c.queue.first() != nil {
		t.Fatal(err)
	}
	if c.queue.accept(users, "4") == nil {
		t.Fatal("accepted stale revision")
	}
	users[0].Fallback = true
	if c.queue.accept(users, "6") == nil {
		t.Fatal("unrestricted fallback")
	}
}
