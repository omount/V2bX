package xray

import (
	"errors"
	"github.com/InazumaV/V2bX/api/panel"
	"github.com/InazumaV/V2bX/common/counter"
	"github.com/InazumaV/V2bX/core/xray/app/dispatcher"
	"testing"
)

func TestGrantCheckpoint(t *testing.T) {
	x := &Xray{dispatcher: &dispatcher.DefaultDispatcher{}, users: &UserMap{
		uidMap: map[string]int{"a": 1, "b": 1}, grantMap: map[string]string{"a": "free", "b": "vip"},
		sinks: make(map[string]func([]panel.UserTraffic) error),
	}}
	c := counter.NewTrafficCounter()
	x.dispatcher.Counter.Store("tag", c)
	c.Tx("a", 10)
	c.Rx("b", 20)
	x.SetGrantSink("tag", func(rows []panel.UserTraffic) error { return errors.New("quota") })
	if x.CheckpointGrants("tag") == nil || c.GetUpCount("a") != 10 || c.GetDownCount("b") != 20 {
		t.Fatal("disk error lost bytes")
	}
	x.SetGrantSink("tag", func(rows []panel.UserTraffic) error {
		counts := map[string]int64{}
		for _, r := range rows {
			counts[r.GrantID] += r.Upload + r.Download
		}
		if counts["free"] != 10 || counts["vip"] != 20 {
			t.Fatal(counts)
		}
		c.Tx("a", 7)
		return nil
	})
	if err := x.CheckpointGrants("tag"); err != nil || c.GetUpCount("a") != 7 || c.GetDownCount("b") != 0 {
		t.Fatal(err)
	}
}
