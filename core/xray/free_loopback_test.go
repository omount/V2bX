package xray

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/InazumaV/V2bX/api/panel"
	"github.com/InazumaV/V2bX/conf"
	vCore "github.com/InazumaV/V2bX/core"
	"github.com/InazumaV/V2bX/limiter"
	"github.com/xtls/xray-core/common/uuid"
)

func TestGrantFreeLoopback(t *testing.T) {
	listen := func() net.Listener {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	echo := listen()
	defer echo.Close()
	go func() {
		conn, err := echo.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		io.Copy(conn, conn)
	}()
	addr := listen()
	inbound := addr.Addr().(*net.TCPAddr)
	addr.Close()

	limiter.Init()
	const tag = "local-free"
	cfg := conf.NewXrayConfig()
	cfg.AssetPath = t.TempDir()
	core, err := New(&conf.CoreConfig{XrayConfig: cfg})
	if err != nil {
		t.Fatal(err)
	}
	x := core.(*Xray)
	if err = x.Start(); err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	opt := &conf.Options{ListenIP: "127.0.0.1", XrayOptions: conf.NewXrayOptions()}
	vi := &panel.VAllssNode{CommonNode: panel.CommonNode{Host: "127.0.0.1", ServerPort: inbound.Port}, Network: "tcp", NetworkSettings: []byte("{}")}
	info := &panel.NodeInfo{Type: "vless", Id: 1, Common: &vi.CommonNode, VAllss: vi}
	if err = x.AddNode(tag, info, opt); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	us := []panel.UserInfo{{Id: 1, Uuid: id.String(), Grant: "loop-free", SpeedLimit: 10, DeviceLimit: 1}}
	limiter.AddLimiter(tag, &opt.LimitConfig, us, map[int]int{})
	defer limiter.DeleteLimiter(tag)
	if _, err = x.AddUsers(&vCore.AddUsersParams{Tag: tag, Users: us, NodeInfo: info}); err != nil {
		t.Fatal(err)
	}
	var usage []panel.UserTraffic
	x.SetGrantSink(tag, func(rows []panel.UserTraffic) error { usage = append(usage, rows...); return nil })
	if len(x.OnlineGrants(tag, us)) != 0 {
		t.Fatal("issued but not connected")
	}

	conn, err := net.DialTimeout("tcp4", inbound.String(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	port := echo.Addr().(*net.TCPAddr).Port
	// VLESS TCP request to the local echo server.
	req := append([]byte{0}, id[:]...)
	req = append(req, 0, 1, byte(port>>8), byte(port), 1, 127, 0, 0, 1)
	if _, err = conn.Write(append(req, "ping"...)); err != nil {
		t.Fatal(err)
	}
	var reply [6]byte
	if _, err = io.ReadFull(conn, reply[:]); err != nil || string(reply[:]) != "\x00\x00ping" {
		t.Fatalf("echo %q: %v", reply, err)
	}
	if got := x.OnlineGrants(tag, us); len(got) != 1 || got[0] != "loop-free" {
		t.Fatalf("connected: %v", got)
	}
	if err = x.CheckpointGrants(tag); err != nil {
		t.Fatal(err)
	}
	if len(usage) != 1 || usage[0].GrantID != "loop-free" || usage[0].Upload < 4 || usage[0].Download < 4 {
		t.Fatalf("meter: %+v", usage)
	}
	t.Logf("echo ok, active grant usage %+v", usage)
	if err = x.DelUsers(us, tag, info); err != nil {
		t.Fatal(err)
	}
	if len(x.OnlineGrants(tag, us)) != 0 {
		t.Fatal("revoked but still reported online")
	}
	if n, err := conn.Read(reply[:]); n != 0 || err == nil {
		t.Fatal("connection still open")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("revocation did not close socket")
	}
}
