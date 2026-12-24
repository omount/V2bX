package panel

import (
	"errors"
	"fmt"
	"github.com/InazumaV/V2bX/conf"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestGrantAppliedHandshake(t *testing.T) {
	var count int
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected := []string{"", "", "2", ""}[count]
		if got := r.Header.Get("X-Grant-Applied"); got != expected {
			t.Errorf("poll %d got %q want %q", count, got, expected)
		}
		count++
		w.Header().Set("X-Grant-Quota", "1")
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
			c.MarkGrantMetered(nil)
			c.MarkGrantApplied()
		}
		if i == 2 {
			if err = c.PersistGrants([]UserTraffic{{GrantID: "a", Upload: 7}}); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestGrantMeterFreshness(t *testing.T) {
	q, err := openQueue(t.TempDir(), 6)
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{queue: q}
	if err = q.accept(nil, "1"); err != nil {
		t.Fatal(err)
	}
	c.MarkGrantApplied()
	if c.appliedRevision() != "" {
		t.Fatal("snapshot alone must not advertise readiness")
	}
	c.MarkGrantMetered(nil)
	if c.appliedRevision() != "1" {
		t.Fatal("fresh checkpoint unavailable")
	}
	q.meteredAt = time.Now().Add(-46 * time.Second)
	if err = q.accept(nil, "2"); err != nil {
		t.Fatal(err)
	}
	c.MarkGrantApplied()
	if c.appliedRevision() != "" {
		t.Fatal("poll refreshed stale metering")
	}
	c.MarkGrantMetered(nil)
	c.MarkGrantMetered(errors.New("counter failure"))
	if c.appliedRevision() != "" {
		t.Fatal("checkpoint failure ignored")
	}
	c.MarkGrantMetered(nil)
	if err = os.Remove(q.path); err != nil {
		t.Fatal(err)
	}
	if c.appliedRevision() != "" {
		t.Fatal("missing spool advertised")
	}
}

func TestGrantPollWaitsForCheckpoint(t *testing.T) {
	q, err := openQueue(t.TempDir(), 6)
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{queue: q}
	if err = q.accept(nil, "1"); err != nil {
		t.Fatal(err)
	}
	c.MarkGrantApplied()
	for _, fail := range []bool{false, true} {
		start, finish := make(chan struct{}), make(chan struct{})
		go c.DeliverGrants(func() error {
			close(start)
			<-finish
			if fail {
				return errors.New("spool unavailable")
			}
			return nil
		})
		<-start
		got := make(chan string, 1)
		go func() { got <- c.appliedRevision() }()
		select {
		case <-got:
			close(finish)
			t.Fatal("read partial checkpoint")
		case <-time.After(20 * time.Millisecond):
		}
		close(finish)
		want := "1"
		if fail {
			want = ""
		}
		if rev := <-got; rev != want {
			t.Fatal(rev, want)
		}
	}
}
