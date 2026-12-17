package sing

import (
	"github.com/InazumaV/V2bX/api/panel"
	N "github.com/sagernet/sing/common/network"
	"io"
	"net"
	"sync"
)

type sessionIndex struct {
	mu    sync.Mutex
	nodes map[string]*sessionNode
}
type sessionNode struct {
	aliases map[string]string
	groups  map[string]map[*tracked]struct{}
}
type tracked struct {
	once  sync.Once
	index *sessionIndex
	group map[*tracked]struct{}
	conn  io.Closer
}

func (t *tracked) close() (err error) {
	t.once.Do(func() {
		t.index.mu.Lock()
		delete(t.group, t)
		t.index.mu.Unlock()
		err = t.conn.Close()
	})
	return
}
func (s *sessionIndex) allow(tag string, users []panel.UserInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.nodes == nil {
		s.nodes = map[string]*sessionNode{}
	}
	for _, u := range users {
		if u.Grant == "" {
			u.Grant = u.Uuid
		} else {
			u.Grant = tag + "|" + u.Grant
		}
		n := s.nodes[tag]
		if n == nil {
			n = &sessionNode{map[string]string{}, map[string]map[*tracked]struct{}{}}
			s.nodes[tag] = n
		}
		n.aliases[u.Uuid] = u.Grant
		if n.groups[u.Grant] == nil {
			n.groups[u.Grant] = map[*tracked]struct{}{}
		}
	}
}
func (s *sessionIndex) remove(tag string, users []panel.UserInfo) []string {
	var closeList []*tracked
	var retired []string
	s.mu.Lock()
	if n := s.nodes[tag]; n != nil {
		if users == nil {
			delete(s.nodes, tag)
			clear(n.aliases)
		} else {
			for _, u := range users {
				delete(n.aliases, u.Uuid)
			}
		}
		live := map[string]bool{}
		for _, grant := range n.aliases {
			live[grant] = true
		}
		for grant, group := range n.groups {
			if live[grant] {
				continue
			}
			for c := range group {
				closeList = append(closeList, c)
			}
			delete(n.groups, grant)
			retired = append(retired, grant)
		}
	}
	s.mu.Unlock()
	for _, c := range closeList {
		_ = c.close()
	}
	return retired
}
func (s *sessionIndex) attach(tag, user string, c io.Closer) (*tracked, string) {
	s.mu.Lock()
	n := s.nodes[tag]
	if n == nil {
		s.mu.Unlock()
		return nil, user
	}
	grant := n.aliases[user]
	group := n.groups[grant]
	if group == nil {
		s.mu.Unlock()
		_ = c.Close()
		return nil, ""
	}
	t := &tracked{index: s, group: group, conn: c}
	group[t] = struct{}{}
	s.mu.Unlock()
	return t, grant
}

type trackedStream struct {
	net.Conn
	t *tracked
}

func (c *trackedStream) Close() error { return c.t.close() }

type trackedPacket struct {
	N.PacketConn
	t *tracked
}

func (c *trackedPacket) Close() error { return c.t.close() }
