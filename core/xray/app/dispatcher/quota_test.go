package dispatcher

import (
	"github.com/xtls/xray-core/common/buf"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestQuotaShared(t *testing.T) {
	const total = 1000003
	var calls atomic.Int64
	left := int64(total)
	q := Quota{expires: time.Now().Unix() + 60, window: 65536, claim: func(_ string, want int64) (int64, error) {
		calls.Add(1)
		n := min(want, left)
		left -= n
		return n, nil
	}}
	var up, down atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c := &up
			if i%2 == 1 {
				c = &down
			}
			for q.take(2345, false, c) > 0 {
			}
		}(i)
	}
	wg.Wait()
	if up.Load()+down.Load() != total || calls.Load() > 10 {
		t.Fatal(up.Load(), down.Load(), calls.Load())
	}
}
func TestQuotaPrefix(t *testing.T) {
	q := Quota{available: 7, expires: time.Now().Unix() + 30, retry: time.Now().Add(time.Minute)}
	var n atomic.Int64
	gate := quotaGate{&q, &n, false}
	mb, err := gate.limit(buf.MultiBuffer{buf.FromBytes([]byte("abcd")), buf.FromBytes([]byte("efghij"))})
	defer buf.ReleaseMulti(mb)
	if err == nil || mb.Len() != 7 || n.Load() != 7 || string(mb[1].Bytes()) != "efg" {
		t.Fatal(mb, n.Load())
	}
}
func BenchmarkQuotaHotPath(b *testing.B) {
	var n atomic.Int64
	q := Quota{available: 1 << 60, expires: time.Now().Unix() + 3600}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		q.take(16384, false, &n)
	}
}

func TestQuotaIdleAndRevocation(t *testing.T) {
	var d DefaultDispatcher
	var c atomic.Int64
	q := &Quota{available: 17, expires: time.Now().Unix() + 60, window: 32, claim: func(string, int64) (int64, error) { return 0, errQuota }}
	d.quotas.Store("test", q)
	if q.take(18, true, &c) != 0 || c.Load() != 0 {
		t.Fatal("partial datagram")
	}
	if q.take(12, false, &c) != 12 || d.ReturnIdle("test") != 0 {
		t.Fatal("active stream")
	}
	q.last = time.Time{}
	if d.ReturnIdle("test") != 5 || d.ReturnIdle("test") != 0 {
		t.Fatal("duplicate return")
	}
	d.RestoreReturn("test", 5)
	d.RevokeQuota("test")
	if q.take(1, false, &c) != 0 || d.ReturnIdle("test") != 5 || c.Load() != 12 {
		t.Fatal("revoked grant")
	}
	q.closed = false
	q.expires = time.Now().Unix() - 1
	q.available = 9
	if q.take(1, false, &c) != 0 {
		t.Fatal("expired grant")
	}
}

type stalledWriter struct{ start, release chan struct{} }

func (w stalledWriter) WriteMultiBuffer(m buf.MultiBuffer) error {
	buf.ReleaseMulti(m)
	close(w.start)
	<-w.release
	return errQuota
}
func TestQuotaFailedWrite(t *testing.T) {
	var d DefaultDispatcher
	var n atomic.Int64
	q := &Quota{available: 20, expires: time.Now().Unix() + 60}
	d.quotas.Store("id", q)
	block := stalledWriter{make(chan struct{}), make(chan struct{})}
	w := quotaWriter{block, quotaGate{q, &n, false}}
	done := make(chan error, 1)
	go func() { done <- w.WriteMultiBuffer(buf.MultiBuffer{buf.FromBytes([]byte("lost"))}) }()
	<-block.start
	if n.Load() != 0 {
		t.Fatal("charged before completion")
	}
	d.RevokeQuota("id")
	close(block.release)
	d.DrainQuota("id")
	if <-done == nil || n.Load() != 0 || d.ReturnIdle("id") != 20 {
		t.Fatal("failed write leaked")
	}
}
