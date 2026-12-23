package panel

import (
	"fmt"
	"github.com/InazumaV/V2bX/conf"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGrantAppliedHandshake(t *testing.T) {
	var count int
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected := []string{"", "", "2", ""}[count]
		if got := r.Header.Get("X-Grant-Applied"); got != expected {
			t.Errorf("poll %d got %q want %q", count, got, expected)
		}
		count++
		w.Header().Set("X-Grant-Protocol", "1")
		w.Header().Set("X-Grant-Revision", fmt.Sprint(count))
		fmt.Fprint(w, `{"users":[]}`)
	}))
	defer s.Close()
	cfg := &conf.ApiConfig{APIHost: s.URL, GrantSpoolDir: t.TempDir(), NodeID: 7, NodeType: "vless"}
	c, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if _, err = c.GetUserList(); err != nil {
			t.Fatal(err)
		}
		if i == 1 || i == 2 {
			c.MarkGrantApplied()
		}
		if i == 2 {
			if err = c.PersistGrants([]UserTraffic{{GrantID: "a", Upload: 7}}); err != nil {
				t.Fatal(err)
			}
		}
	}
}
