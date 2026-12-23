package xray

import (
	"errors"
	"github.com/InazumaV/V2bX/api/panel"
	"github.com/InazumaV/V2bX/common/counter"
)

func (x *Xray) SetGrantSink(tag string, sink func([]panel.UserTraffic) error) {
	x.users.mapLock.Lock()
	defer x.users.mapLock.Unlock()
	if sink == nil {
		delete(x.users.sinks, tag)
	} else {
		x.users.sinks[tag] = sink
	}
}

func (x *Xray) CheckpointGrants(tag string) error {
	x.users.mapLock.Lock()
	defer x.users.mapLock.Unlock()
	if x.users.sinks[tag] == nil {
		return errors.New("grant sink not configured")
	}
	return x.checkpointLocked(tag)
}

// Writers increment atomically while disk I/O runs. Subtract exactly the
// persisted snapshot; new increments must survive for the next interval.
func (x *Xray) checkpointLocked(tag string) error {
	sink := x.users.sinks[tag]
	if sink == nil {
		return nil
	}
	v, ok := x.dispatcher.Counter.Load(tag)
	if !ok {
		return nil
	}
	var rows []panel.UserTraffic
	var counters []*counter.TrafficStorage
	v.(*counter.TrafficCounter).Counters.Range(func(k, v any) bool {
		key := k.(string)
		t := v.(*counter.TrafficStorage)
		up, down := t.UpCounter.Load(), t.DownCounter.Load()
		if up != 0 || down != 0 {
			rows = append(rows, panel.UserTraffic{GrantID: x.users.grantMap[key], UID: x.users.uidMap[key], Upload: up, Download: down})
			counters = append(counters, t)
		}
		return true
	})
	if len(rows) == 0 {
		return nil
	}
	if err := sink(rows); err != nil {
		return err
	}
	for i, r := range rows {
		counters[i].UpCounter.Add(-r.Upload)
		counters[i].DownCounter.Add(-r.Download)
	}
	return nil
}
