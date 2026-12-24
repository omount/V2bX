package panel

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

type GrantDelta struct {
	Returned   int64  `json:"returned,omitempty"`
	GrantID    string `json:"grant_id"`
	Seq        int64  `json:"seq"`
	RawU       int64  `json:"raw_u"`
	RawD       int64  `json:"raw_d"`
	OccurredAt int64  `json:"occurred_at"`
}
type GrantBatch struct {
	ServerID int          `json:"server_id"`
	BatchID  string       `json:"batch_id"`
	Items    []GrantDelta `json:"items"`
}

type queueState struct {
	ServerID int
	Revision int64
	Seq      int64
	Pending  []GrantBatch
}
type grantQueue struct {
	fallbackOnly bool
	delivery     sync.Mutex
	// Volatile: a restarted process must apply a fresh snapshot before advertising.
	applied   int64
	meteredAt time.Time
	mu        sync.Mutex
	path      string
	state     queueState
}

func openQueue(dir string, id int) (*grantQueue, error) {
	if id <= 0 || !filepath.IsAbs(dir) {
		return nil, errors.New("absolute GrantSpoolDir and positive node ID required")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	q := &grantQueue{path: filepath.Join(dir, fmt.Sprintf("grants-%d.json", id)), state: queueState{ServerID: id}}
	data, err := os.ReadFile(q.path)
	if errors.Is(err, os.ErrNotExist) {
		return q, q.save(q.state)
	}
	if err != nil {
		return nil, err
	}
	var s queueState
	if err = json.Unmarshal(data, &s); err != nil || s.ServerID != id || s.Seq < 0 || s.Revision < 0 {
		return nil, errors.New("invalid grant spool")
	}
	q.state = s
	return q, nil
}

// Save the sequence, revision and pending deliveries in a single replacement.
func (q *grantQueue) save(next queueState) (retErr error) {
	defer func() {
		if retErr != nil {
			q.meteredAt = time.Time{}
		}
	}()
	dir := filepath.Dir(q.path)
	f, err := os.CreateTemp(dir, ".grant-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = json.NewEncoder(f).Encode(next); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if err = os.Rename(f.Name(), q.path); err != nil {
		return err
	}
	q.state = next
	return nil
}
func (q *grantQueue) enqueue(rows []UserTraffic, now int64) error {
	if len(rows) == 0 {
		return nil
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	s := q.state
	b := GrantBatch{ServerID: s.ServerID, BatchID: rand.Text()}
	for _, r := range rows {
		if r.GrantID == "" || r.Upload < 0 || r.Download < 0 || now <= 0 {
			return errors.New("invalid grant delta")
		}
		if r.Upload == 0 && r.Download == 0 && r.Returned == 0 {
			continue
		}
		s.Seq++
		b.Items = append(b.Items, GrantDelta{r.Returned, r.GrantID, s.Seq, r.Upload, r.Download, now})
	}
	if len(b.Items) == 0 {
		return nil
	}
	for len(b.Items) > 1000 {
		chunk := GrantBatch{ServerID: s.ServerID, BatchID: rand.Text(), Items: b.Items[:1000]}
		s.Pending = append(s.Pending, chunk)
		b.Items = b.Items[1000:]
	}
	s.Pending = append(s.Pending, b)
	return q.save(s)
}
func (q *grantQueue) first() *GrantBatch {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.state.Pending) == 0 {
		return nil
	}
	b := q.state.Pending[0]
	return &b
}
func (q *grantQueue) ack(id string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	s := q.state
	if len(s.Pending) == 0 || s.Pending[0].BatchID != id {
		return errors.New("unexpected grant acknowledgement")
	}
	s.Pending = s.Pending[1:]
	return q.save(s)
}
func (q *grantQueue) accept(users []UserInfo, revision string) error {
	rev, err := strconv.ParseInt(revision, 10, 64)
	q.mu.Lock()
	defer q.mu.Unlock()
	if err != nil || rev <= 0 || rev <= q.state.Revision {
		return errors.New("missing or stale grant revision")
	}
	seen := map[string]bool{}
	for _, u := range users {
		if u.Grant == "" || u.Uuid == "" || u.LeaseExpires <= 0 || u.Id <= 0 || seen[u.Uuid] || u.Fallback != q.fallbackOnly || !validFallbackDomains(u) {
			return errors.New("unsupported or malformed grant")
		}
		seen[u.Uuid] = true
	}
	s := q.state
	s.Revision = rev
	return q.save(s)
}
func (c *Client) MarkGrantApplied() {
	q := c.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	q.applied = q.state.Revision
}

// MarkGrantMetered is called only by the counter checkpoint and delivery
// task. A successful user poll cannot refresh this independent deadline.
func (c *Client) MarkGrantMetered(err error) {
	q := c.queue
	q.mu.Lock()
	defer q.mu.Unlock()
	if err != nil || len(q.state.Pending) > 0 {
		q.meteredAt = time.Time{}
		return
	}
	q.meteredAt = time.Now()
}

// DeliverGrants keeps a poll from mistaking the in-flight checkpoint for
// failed delivery. Neither I/O nor the readiness wait holds the spool lock.
func (c *Client) DeliverGrants(checkpoint func() error) error {
	q := c.queue
	q.delivery.Lock()
	defer q.delivery.Unlock()
	err := checkpoint()
	if err == nil {
		err = c.FlushGrants()
	}
	c.MarkGrantMetered(err)
	return err
}
func (c *Client) appliedRevision() string {
	q := c.queue
	q.delivery.Lock()
	defer q.delivery.Unlock()
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.applied == 0 || q.applied != q.state.Revision || len(q.state.Pending) > 0 {
		return ""
	}
	// Push interval is capped at 30s, with 15s for scheduling/transport.
	age := time.Since(q.meteredAt)
	if age < 0 || age >= 45*time.Second {
		return ""
	}
	if st, err := os.Stat(q.path); err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		q.meteredAt = time.Time{}
		return ""
	}
	return strconv.FormatInt(q.applied, 10)
}
func (c *Client) GrantMode() bool { return c.queue != nil }
func (c *Client) PersistGrants(rows []UserTraffic) error {
	return c.queue.enqueue(rows, time.Now().Unix())
}
func (c *Client) FlushGrants() error {
	// Bound retries per tick. Never erase on transport success alone.
	for i := 0; i < 4; i++ {
		b := c.queue.first()
		if b == nil {
			return nil
		}
		r, err := c.client.R().SetHeader("X-Grant-Protocol", "1").SetQueryParam("grant_version", "1").SetBody(b).Post("/api/v1/server/UniProxy/grant-push")
		if err != nil || r.StatusCode() != 200 {
			return errors.New("grant delivery failed")
		}
		var ack struct {
			BatchID string `json:"batch_id"`
			Status  string `json:"status"`
		}
		if err = json.Unmarshal(r.Body(), &ack); err != nil || ack.Status != "ok" || ack.BatchID != b.BatchID {
			return errors.New("grant acknowledgement mismatch")
		}
		if err = c.queue.ack(ack.BatchID); err != nil {
			return err
		}
	}
	if c.queue.first() != nil {
		return errors.New("pending grant deliveries")
	}
	return nil
}

func (c *Client) ClaimBytes(grant string, want int64) (int64, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	r, err := c.client.R().SetContext(ctx).SetHeader("X-Grant-Quota", "1").SetBody(map[string]any{"grant": grant, "bytes": want}).Post("/api/v1/server/UniProxy/grant-credit")
	if err != nil || r.StatusCode() != 200 {
		return 0, errors.New("quota unavailable")
	}
	var reply struct {
		Bytes int64 `json:"bytes"`
	}
	if json.Unmarshal(r.Body(), &reply) != nil || reply.Bytes < 0 || reply.Bytes > want {
		return 0, errors.New("invalid quota")
	}
	return reply.Bytes, nil
}
