package dispatcher

import (
	"errors"
	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/protocol"
	"sync"
	"sync/atomic"
	"time"
)

var errQuota = errors.New("no forwarding credit")

type creditSource func(string, int64) (int64, error)
type Quota struct {
	mu                sync.Mutex
	writes            sync.WaitGroup
	claim             creditSource
	grant             string
	expires           int64
	available, window int64
	last, retry       time.Time
	closed            bool
}

func (d *DefaultDispatcher) SetCreditSource(tag string, f func(string, int64) (int64, error)) {
	d.sources.Store(tag, creditSource(f))
}
func (d *DefaultDispatcher) BindQuota(tag string, u *protocol.MemoryUser, grant string, end int64) {
	if f, ok := d.sources.Load(tag); ok {
		d.quotas.Store(u.Email, &Quota{claim: f.(creditSource), grant: grant, expires: end, window: 256 << 10})
	}
}
func (d *DefaultDispatcher) quota(tag, email string) *Quota {
	if q, ok := d.quotas.Load(email); ok {
		return q.(*Quota)
	}
	if _, managed := d.sources.Load(tag); managed {
		return &Quota{closed: true}
	}
	return nil
}
func (d *DefaultDispatcher) RevokeQuota(email string) {
	if v, ok := d.quotas.Load(email); ok {
		q := v.(*Quota)
		q.mu.Lock()
		q.closed = true
		q.mu.Unlock()
	}
}

// Called after CloseAll has interrupted blocked writes. RevokeQuota fences Add.
func (d *DefaultDispatcher) DrainQuota(email string) {
	if v, ok := d.quotas.Load(email); ok {
		v.(*Quota).writes.Wait()
	}
}
func (d *DefaultDispatcher) ForgetQuota(email string) { d.quotas.Delete(email) }

// A returned byte cannot be spent again, even while its receipt is in flight.
func (d *DefaultDispatcher) ReturnIdle(email string) int64 {
	v, ok := d.quotas.Load(email)
	if !ok {
		return 0
	}
	q := v.(*Quota)
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.closed && time.Since(q.last) < time.Second {
		return 0
	}
	n := q.available
	q.available = 0
	q.window = 256 << 10
	return n
}
func (d *DefaultDispatcher) RestoreReturn(email string, n int64) {
	if n > 0 {
		if v, ok := d.quotas.Load(email); ok {
			q := v.(*Quota)
			q.mu.Lock()
			q.available += n
			q.mu.Unlock()
		}
	}
}

// Shared by both directions and every concurrent stream of one grant.
// No panel request on the common path. Keep one refill in flight per grant.
func (q *Quota) take(need int64, packet bool, c *atomic.Int64) int64 {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := time.Now()
	if q.closed || now.Unix() >= q.expires {
		return 0
	}
	if q.available < need && !now.Before(q.retry) {
		want := min(max(q.window, need-q.available), int64(32<<20))
		n, err := q.claim(q.grant, want)
		now = time.Now()
		if err != nil || n <= 0 || n > want {
			q.retry = now.Add(200 * time.Millisecond)
		} else {
			q.available += n
			if n == want {
				q.window = min(want*2, int64(32<<20))
			}
		}
		if now.Unix() >= q.expires {
			return 0
		}
	}
	if packet && q.available < need {
		return 0
	}
	n := min(need, q.available)
	q.available -= n
	if n > 0 {
		q.last = now
		if c == nil {
			q.writes.Add(1)
		} else {
			c.Add(n)
		}
	}
	return n
}

type quotaGate struct {
	q       *Quota
	counter *atomic.Int64
	packet  bool
}

func (g quotaGate) limit(mb buf.MultiBuffer) (buf.MultiBuffer, error) {
	size := mb.Len()
	if size == 0 {
		return mb, nil
	}
	n := g.q.take(int64(size), g.packet, g.counter)
	if n == int64(size) {
		return mb, nil
	}
	if n == 0 {
		buf.ReleaseMulti(mb)
		return nil, errQuota
	}
	// Preserve an exact TCP prefix, including the tail inside the last buffer.
	for i, b := range mb {
		if n <= int64(b.Len()) {
			b.Resize(0, int32(n))
			buf.ReleaseMulti(mb[i+1:])
			return mb[:i+1], errQuota
		}
		n -= int64(b.Len())
	}
	panic("invalid buffer length")
}

type quotaWriter struct {
	buf.Writer
	quotaGate
}

func (w *quotaWriter) WriteMultiBuffer(mb buf.MultiBuffer) error {
	gate := w.quotaGate
	gate.counter = nil
	allowed, err := gate.limit(mb)
	if len(allowed) > 0 {
		n := int64(allowed.Len())
		defer w.q.writes.Done()
		if e := w.Writer.WriteMultiBuffer(allowed); e != nil {
			// The writer owns the buffers once called. Refund using the saved length.
			w.q.mu.Lock()
			w.q.available += n
			w.q.mu.Unlock()
			return e
		}
		w.counter.Add(n)
	}
	return err
}
func (w *quotaWriter) Close() error {
	if c, ok := w.Writer.(interface{ Close() error }); ok {
		return c.Close()
	}
	return nil
}
func (w *quotaWriter) Interrupt() {
	if c, ok := w.Writer.(interface{ Interrupt() }); ok {
		c.Interrupt()
	} else {
		w.Close()
	}
}
