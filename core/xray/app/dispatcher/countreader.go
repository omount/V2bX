package dispatcher

import (
	"sync/atomic"
	"time"

	"github.com/xtls/xray-core/common/buf"
)

var _ buf.TimeoutReader = (*CounterReader)(nil)

type CounterReader struct {
	Reader  buf.TimeoutReader
	Counter *atomic.Int64
	gate    *quotaGate
}

func (c *CounterReader) ReadMultiBufferTimeout(timeout time.Duration) (buf.MultiBuffer, error) {
	return c.count(c.Reader.ReadMultiBufferTimeout(timeout))
}
func (c *CounterReader) ReadMultiBuffer() (buf.MultiBuffer, error) {
	return c.count(c.Reader.ReadMultiBuffer())
}
func (c *CounterReader) count(mb buf.MultiBuffer, err error) (buf.MultiBuffer, error) {
	if c.gate != nil {
		allowed, e := c.gate.limit(mb)
		if e != nil {
			return allowed, e
		}
		return allowed, err
	}
	c.Counter.Add(int64(mb.Len()))
	return mb, err
}
