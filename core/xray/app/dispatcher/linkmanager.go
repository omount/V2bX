package dispatcher

import (
	"net"
	"sync"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/buf"
)

type ManagedWriter struct {
	writer  buf.Writer
	manager *LinkManager
	conn    net.Conn
}

func (w *ManagedWriter) WriteMultiBuffer(mb buf.MultiBuffer) error {
	return w.writer.WriteMultiBuffer(mb)
}

func (w *ManagedWriter) Close() error {
	w.manager.RemoveWriter(w)
	return common.Close(w.writer)
}

// Interrupting a wrapped buffer alone cannot wake a blocked TCP read.
func (w *ManagedWriter) revoke() {
	if w.conn != nil {
		w.conn.Close()
	}
	w.Close()
}

type LinkManager struct {
	closed bool
	links  map[*ManagedWriter]buf.Reader
	mu     sync.Mutex
}

func (m *LinkManager) AddLink(writer *ManagedWriter, reader buf.Reader) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		writer.revoke()
		common.Interrupt(reader)
		return
	}
	m.links[writer] = reader
	m.mu.Unlock()
}

func (m *LinkManager) RemoveWriter(writer *ManagedWriter) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.links, writer)
}

func (m *LinkManager) CloseAll() {
	m.mu.Lock()
	m.closed = true
	links := m.links
	m.links = nil
	m.mu.Unlock()
	for w, r := range links {
		w.revoke()
		common.Interrupt(r)
	}
}

func (m *LinkManager) Active() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.closed && len(m.links) > 0
}
