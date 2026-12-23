package dispatcher

import (
	"bytes"
	"context"
	"crypto/tls"
	"github.com/xtls/xray-core/common/buf"
	xnet "github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/common/session"
	"github.com/xtls/xray-core/transport"
	"github.com/xtls/xray-core/transport/pipe"
	"net"
	"net/netip"
	"testing"
)

type captureHello struct {
	net.Conn
	b bytes.Buffer
}

func (c *captureHello) Write(p []byte) (int, error) { return c.b.Write(p) }
func (c *captureHello) Read(p []byte) (int, error)  { return 0, net.ErrClosed }
func TestFallbackPolicy(t *testing.T) {
	domains := []string{"login.example.org"}
	for _, tc := range []struct {
		host string
		port xnet.Port
		ok   bool
	}{
		{"login.example.org", 443, true}, {"login.example.org", 80, false}, {"evil.login.example.org", 443, false}, {"login.example.org.attacker.org", 443, false}, {"127.0.0.1", 443, false}, {"LOGIN.example.org", 443, true},
	} {
		dst := xnet.TCPDestination(xnet.ParseAddress(tc.host), tc.port)
		if fallbackHost(dst, domains) != "" != tc.ok {
			t.Fatal(tc)
		}
		dst.Network = xnet.Network_UDP
		if fallbackHost(dst, domains) != "" {
			t.Fatal("UDP")
		}
	}
	for _, addr := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "100.64.0.1", "198.18.0.1", "192.0.2.2", "::ffff:127.0.0.1", "::1", "fc00::1", "2001:db8::1", "64:ff9b::7f00:1"} {
		if publicFallbackIP(netip.MustParseAddr(addr)) {
			t.Fatal(addr)
		}
	}
	if !publicFallbackIP(netip.MustParseAddr("8.8.8.8")) {
		t.Fatal("public address")
	}
	c := new(captureHello)
	_ = tls.Client(c, &tls.Config{ServerName: domains[0]}).Handshake()
	if !matchesHello(c.b.Bytes(), domains[0]) || matchesHello(c.b.Bytes(), "other.example.org") || matchesHello([]byte("GET /"), domains[0]) {
		t.Fatal("SNI check")
	}
}

func TestFallbackPin(t *testing.T) {
	host := "login.example.org"
	c := new(captureHello)
	_ = tls.Client(c, &tls.Config{ServerName: host}).Handshake()
	dst := xnet.TCPDestination(xnet.ParseAddress(host), 443)
	in := &session.Inbound{Tag: "basic", User: &protocol.MemoryUser{Email: "basic|u"}}
	d := new(DefaultDispatcher)
	d.RestrictFallback(in.Tag)
	for _, tc := range []string{"ok", "mixed", "empty", "revoked", "stale"} {
		t.Run(tc, func(t *testing.T) {
			d.SetFallbackUser(in.Tag, in.User, []string{host})
			if tc == "stale" {
				d.SetFallbackUser(in.Tag, &protocol.MemoryUser{Email: in.User.Email}, []string{host})
			}
			r, w := pipe.New()
			defer r.Interrupt()
			if err := w.WriteMultiBuffer(buf.MergeBytes(nil, c.b.Bytes())); err != nil {
				t.Fatal(err)
			}
			w.Close()
			link := &transport.Link{Reader: r}
			calls := 0
			pinned, ok := d.pinFallback(context.Background(), in, link, dst, func(ctx context.Context, n, name string) ([]netip.Addr, error) {
				calls++
				if n != "ip" || name != host+"." {
					t.Fatal(n, name)
				}
				ips := []netip.Addr{netip.MustParseAddr("8.8.8.8")}
				switch tc {
				case "mixed":
					ips = append(ips, netip.MustParseAddr("127.0.0.1"))
				case "empty":
					ips = nil
				case "revoked":
					d.RemoveFallbackUser(in.Tag, in.User.Email)
				}
				return ips, nil
			})
			if ok != (tc == "ok") || tc == "stale" && calls != 0 {
				t.Fatal(tc, ok, calls)
			}
			if ok {
				if pinned.Address.String() != "8.8.8.8" || calls != 1 {
					t.Fatal(pinned, calls)
				}
				mb, err := link.Reader.ReadMultiBuffer()
				defer buf.ReleaseMulti(mb)
				if err != nil || mb.String() != c.b.String() {
					t.Fatal("ClientHello lost")
				}
			}
		})
	}
}
