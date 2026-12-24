package xray

import (
	"errors"

	"github.com/InazumaV/V2bX/api/panel"
	"github.com/InazumaV/V2bX/common/counter"
	"github.com/InazumaV/V2bX/common/format"
	"github.com/InazumaV/V2bX/core/xray/app/dispatcher"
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
	returnKeys := map[string]string{}
	var counters []*counter.TrafficStorage
	v.(*counter.TrafficCounter).Counters.Range(func(k, v any) bool {
		key := k.(string)
		t := v.(*counter.TrafficStorage)
		up, down := t.UpCounter.Load(), t.DownCounter.Load()
		returned := x.dispatcher.ReturnIdle(key)
		if returned > 0 {
			returnKeys[x.users.grantMap[key]] = key
		}
		if up != 0 || down != 0 || returned > 0 {
			rows = append(rows, panel.UserTraffic{Returned: returned, GrantID: x.users.grantMap[key], UID: x.users.uidMap[key], Upload: up, Download: down})
			counters = append(counters, t)
		}
		return true
	})
	if len(rows) == 0 {
		return nil
	}
	if err := sink(rows); err != nil {
		for _, r := range rows {
			if r.Returned > 0 {
				x.dispatcher.RestoreReturn(returnKeys[r.GrantID], r.Returned)
			}
		}
		return err
	}
	for i, r := range rows {
		counters[i].UpCounter.Add(-r.Upload)
		counters[i].DownCounter.Add(-r.Download)
	}
	return nil
}

func (x *Xray) OnlineGrants(tag string, users []panel.UserInfo) []string {
	ids := []string{}
	for _, u := range users {
		if u.Grant == "" {
			continue
		}
		if manager, ok := x.dispatcher.LinkManagers.Load(format.UserTag(tag, u.Uuid)); ok && manager.(*dispatcher.LinkManager).Active() {
			ids = append(ids, u.Grant)
		}
	}
	return ids
}

func (x *Xray) SetCreditSource(tag string, claim func(string, int64) (int64, error)) {
	x.dispatcher.SetCreditSource(tag, claim)
}
