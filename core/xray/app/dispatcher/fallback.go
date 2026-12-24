package dispatcher

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/xtls/xray-core/common/buf"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/transport"
)

type fallbackPolicy struct {
	user    *protocol.MemoryUser
	domains []string
}

// Keep the tag restricted even while its user table is empty.
func (d *DefaultDispatcher) RestrictFallback(tag string) { d.fallback.Store(tag, new(sync.Map)) }
func (d *DefaultDispatcher) SetFallbackUser(tag string, u *protocol.MemoryUser, domains []string) {
	if users, ok := d.fallback.Load(tag); ok {
		users.(*sync.Map).Store(u.Email, &fallbackPolicy{u, domains})
	}
}
func (d *DefaultDispatcher) RemoveFallbackUser(tag, email string) {
	if users, ok := d.fallback.Load(tag); ok {
		users.(*sync.Map).Delete(email)
	}
}
func (d *DefaultDispatcher) restricted(ctx context.Context) bool {
	in := session.InboundFromContext(ctx)
	if in == nil {
		return false
	}
	_, ok := d.fallback.Load(in.Tag)
	return ok
}

func fallbackHost(dst xnet.Destination, domains []string) string {
	if dst.Network != xnet.Network_TCP || dst.Port != 443 || !dst.Address.Family().IsDomain() {
		return ""
	}
	host := strings.ToLower(dst.Address.Domain())
	if !slices.Contains(domains, host) {
		return ""
	}
	return host
}

var specialNetworks = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}
var globalIPv6 = netip.MustParsePrefix("2000::/3")

func publicFallbackIP(ip netip.Addr) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" || ip.Is6() && !globalIPv6.Contains(ip) {
		return false
	}
	for _, prefix := range specialNetworks {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// Parse only the ClientHello using Go's TLS parser. No reply reaches the client.
type helloConn struct {
	net.Conn
	r *bytes.Reader
}

func (c *helloConn) Read(p []byte) (int, error)  { return c.r.Read(p) }
func (c *helloConn) Write(p []byte) (int, error) { return len(p), nil }

func matchesHello(data []byte, host string) bool {
	matched := false
	conn := tls.Server(&helloConn{r: bytes.NewReader(data)}, &tls.Config{GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
		matched = strings.EqualFold(h.ServerName, host) && !slices.Contains(h.Extensions, 0xfe0d)
		return nil, errors.New("finished inspecting ClientHello")
	}})
	_ = conn.Handshake()
	return matched
}

func (d *DefaultDispatcher) pinFallback(ctx context.Context, in *session.Inbound, link *transport.Link, dst xnet.Destination, lookup func(context.Context, string, string) ([]netip.Addr, error)) (xnet.Destination, bool) {
	deny := xnet.Destination{}
	users, ok := d.fallback.Load(in.Tag)
	if !ok || in.User == nil {
		return deny, false
	}
	table := users.(*sync.Map)
	v, ok := table.Load(in.User.Email)
	if !ok || v.(*fallbackPolicy).user != in.User {
		return deny, false
	}
	host := fallbackHost(dst, v.(*fallbackPolicy).domains)
	reader, ok := link.Reader.(buf.TimeoutReader)
	if host == "" || !ok {
		return deny, false
	}
	cache := &cachedReader{reader: reader}
	link.Reader = cache
	payload := buf.NewWithSize(32767)
	defer payload.Release()
	deadline := time.Now().Add(3 * time.Second)
	for i := 0; ; i++ {
		remaining := time.Until(deadline)
		if i >= 16 || remaining <= 0 || cache.Cache(payload, remaining) != nil {
			return deny, false
		}
		if matchesHello(payload.Bytes(), host) {
			break
		}
		if payload.Len() == payload.Cap() {
			return deny, false
		}
	}
	// Resolve an absolute name once. Never hand the domain to another resolver.
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ips, err := lookup(ctx, "ip", host+".")
	if err != nil || len(ips) == 0 {
		return deny, false
	}
	for _, ip := range ips {
		if !publicFallbackIP(ip.Unmap()) {
			return deny, false
		}
	}
	if latest, _ := table.Load(in.User.Email); latest != v {
		return deny, false
	}
	dst.Address = xnet.IPAddress(ips[0].Unmap().AsSlice())
	return dst, true
}
