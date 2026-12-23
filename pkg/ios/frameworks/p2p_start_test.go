package frameworks

import (
	"bytes"
	"encoding/binary"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
	"github.com/felix021/wasmany/pkg/netbus"
)

func newTestIOSEnv(t *testing.T) (*Env, *objc.Runtime, *mem.Memory) {
	t.Helper()
	v := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	rt.CPU = arm64.New(m, nil)
	env := NewEnv(rt, v)
	img := &macho.Image{Sections: map[string]macho.Section{}, ImportByID: map[uint32]*macho.ImportSym{}}
	if err := rt.AttachImage(img); err != nil {
		t.Fatalf("AttachImage: %v", err)
	}
	return env, rt, m
}

func TestIOSP2PEntropyAndMachMonotonicClock(t *testing.T) {
	_, rt, m := newTestIOSEnv(t)

	// 1. _getentropy (32 bytes valid, >256 bytes fails with EIO)
	buf := m.Calloc(1, 64)
	rt.CPU.X[0] = buf
	rt.CPU.X[1] = 32
	rt.SymbolHandlers["_getentropy"](rt)
	if rt.CPU.X[0] != 0 {
		t.Fatalf("_getentropy(32) returned %d", int64(rt.CPU.X[0]))
	}
	if bytes.Equal(m.ReadBytes(buf, 32), make([]byte, 32)) {
		t.Fatal("_getentropy returned all-zero buffer (would hang DTLS ECDSA keygen)")
	}
	rt.CPU.X[0] = buf
	rt.CPU.X[1] = 257
	rt.SymbolHandlers["_getentropy"](rt)
	if rt.CPU.X[0] != ^uint64(0) {
		t.Fatalf("_getentropy(257) expected -1, got %d", int64(rt.CPU.X[0]))
	}

	// 2. _SecRandomCopyBytes & _arc4random_buf
	buf2 := m.Calloc(1, 64)
	rt.CPU.X[0] = 0 // kSecRandomDefault
	rt.CPU.X[1] = 64
	rt.CPU.X[2] = buf2
	rt.SymbolHandlers["_SecRandomCopyBytes"](rt)
	if rt.CPU.X[0] != 0 || bytes.Equal(m.ReadBytes(buf2, 64), make([]byte, 64)) {
		t.Fatalf("_SecRandomCopyBytes failed or returned zeros: ret=%d", int64(rt.CPU.X[0]))
	}

	buf3 := m.Calloc(1, 32)
	rt.CPU.X[0] = buf3
	rt.CPU.X[1] = 32
	rt.SymbolHandlers["_arc4random_buf"](rt)
	if bytes.Equal(m.ReadBytes(buf3, 32), make([]byte, 32)) {
		t.Fatal("_arc4random_buf returned all zeros")
	}

	// 3. /dev/urandom via _openat + _read
	devPath := m.AllocCString("/dev/urandom")
	rt.CPU.X[0] = ^uint64(1) // AT_FDCWD (-2 on Darwin)
	rt.CPU.X[1] = devPath
	rt.CPU.X[2] = 0 // O_RDONLY
	rt.SymbolHandlers["_openat"](rt)
	ufd := int32(rt.CPU.X[0])
	if ufd < 3 {
		t.Fatalf("_openat(/dev/urandom) failed: fd=%d", ufd)
	}
	buf4 := m.Calloc(1, 32)
	rt.CPU.X[0] = uint64(ufd)
	rt.CPU.X[1] = buf4
	rt.CPU.X[2] = 32
	rt.SymbolHandlers["_read"](rt)
	if rt.CPU.X[0] != 32 || bytes.Equal(m.ReadBytes(buf4, 32), make([]byte, 32)) {
		t.Fatalf("_read(/dev/urandom) failed: n=%d", rt.CPU.X[0])
	}
	rt.CPU.X[0] = uint64(ufd)
	rt.SymbolHandlers["_close"](rt)

	// 4. _mach_timebase_info & _mach_absolute_time
	tb := m.Calloc(1, 8)
	rt.CPU.X[0] = tb
	rt.SymbolHandlers["_mach_timebase_info"](rt)
	if rt.CPU.X[0] != 0 || m.Read32(tb) != 1 || m.Read32(tb+4) != 1 {
		t.Fatalf("unexpected mach_timebase_info: ret=%d numer=%d denom=%d", rt.CPU.X[0], m.Read32(tb), m.Read32(tb+4))
	}
	rt.SymbolHandlers["_mach_absolute_time"](rt)
	t1 := rt.CPU.X[0]
	time.Sleep(2 * time.Millisecond)
	rt.SymbolHandlers["_mach_absolute_time"](rt)
	t2 := rt.CPU.X[0]
	if t1 == 0 || t2 <= t1 {
		t.Fatalf("mach_absolute_time did not advance monotonically: t1=%d t2=%d", t1, t2)
	}
}

func TestIOSP2PHostDiscoveryAndDualStackReusePort(t *testing.T) {
	env, rt, m := newTestIOSEnv(t)
	defer env.CloseNetworking()

	// 1. _getifaddrs -> lo0 (127.0.0.1) + en0 (192.168.1.108)
	ifaOut := m.Calloc(1, 8)
	rt.CPU.X[0] = ifaOut
	rt.SymbolHandlers["_getifaddrs"](rt)
	if rt.CPU.X[0] != 0 {
		t.Fatalf("_getifaddrs failed: %d", int64(rt.CPU.X[0]))
	}
	head := m.Read64(ifaOut)
	if head == 0 {
		t.Fatal("_getifaddrs returned NULL list")
	}
	foundIF := map[string]string{}
	foundIF6 := map[string]string{}
	for cur := head; cur != 0; cur = m.Read64(cur + 0) {
		name := m.ReadCString(m.Read64(cur + 8))
		sa := m.Read64(cur + 24)
		if sa != 0 && m.Read8(sa+1) == darwinAFInet {
			ip := net.IP(m.ReadBytes(sa+4, 4)).String()
			foundIF[name] = ip
		} else if sa != 0 && m.Read8(sa+1) == darwinAFInet6 {
			ip := net.IP(m.ReadBytes(sa+8, 16)).String()
			foundIF6[name] = ip
		}
	}
	if foundIF["lo0"] != "127.0.0.1" || foundIF["en0"] != "192.168.1.108" {
		t.Fatalf("unexpected getifaddrs IPv4 interfaces: %+v", foundIF)
	}
	if foundIF6["lo0"] != "::1" || foundIF6["en0"] != "fd00::1:6c" {
		t.Fatalf("unexpected getifaddrs IPv6 interfaces: %+v", foundIF6)
	}
	rt.CPU.X[0] = head
	rt.SymbolHandlers["_freeifaddrs"](rt)

	// 2. probe_primary_v4(): UDP bind("0.0.0.0:0") -> connect("192.0.2.1:9") -> getsockname()
	rt.CPU.X[0] = darwinAFInet
	rt.CPU.X[1] = darwinSockDgram
	rt.CPU.X[2] = 17
	rt.SymbolHandlers["_socket"](rt)
	ufd4 := int32(rt.CPU.X[0])

	sa4 := m.Calloc(1, 16)
	lenPtr := m.Calloc(1, 4)
	env.writeDarwinSockaddrIn(sa4, 0, 0, 0) // 0.0.0.0:0
	rt.CPU.X[0] = uint64(ufd4)
	rt.CPU.X[1] = sa4
	rt.CPU.X[2] = 16
	rt.SymbolHandlers["_bind"](rt)
	if rt.CPU.X[0] != 0 {
		t.Fatalf("UDP bind(0.0.0.0:0) failed")
	}

	// Unconnected getsockname -> 0.0.0.0:<real ephemeral port>
	m.Write32(lenPtr, 16)
	rt.CPU.X[0] = uint64(ufd4)
	rt.CPU.X[1] = sa4
	rt.CPU.X[2] = lenPtr
	rt.SymbolHandlers["_getsockname"](rt)
	boundPort4 := int(binary.BigEndian.Uint16(m.ReadBytes(sa4+2, 2)))
	if boundPort4 <= 0 || binary.BigEndian.Uint32(m.ReadBytes(sa4+4, 4)) != 0 {
		t.Fatalf("unconnected UDP getsockname expected 0.0.0.0:<port>, got ip=0x%x port=%d",
			binary.BigEndian.Uint32(m.ReadBytes(sa4+4, 4)), boundPort4)
	}

	// connect("192.0.2.1:9") -> getsockname() MUST report 192.168.1.108:<boundPort4>
	env.writeDarwinSockaddrIn(sa4, 0, 0xc0000201, 9)
	rt.CPU.X[0] = uint64(ufd4)
	rt.CPU.X[1] = sa4
	rt.CPU.X[2] = 16
	rt.SymbolHandlers["_connect"](rt)
	m.Write32(lenPtr, 16)
	rt.CPU.X[0] = uint64(ufd4)
	rt.CPU.X[1] = sa4
	rt.CPU.X[2] = lenPtr
	rt.SymbolHandlers["_getsockname"](rt)
	gotIP4 := net.IP(m.ReadBytes(sa4+4, 4)).String()
	gotPort4 := int(binary.BigEndian.Uint16(m.ReadBytes(sa4+2, 2)))
	if gotIP4 != "192.168.1.108" || gotPort4 != boundPort4 {
		t.Fatalf("probe_primary_v4 getsockname got %s:%d, want 192.168.1.108:%d", gotIP4, gotPort4, boundPort4)
	}

	// 3. probe_primary_v6(): AF_INET6 UDP bind("[::]:0") -> connect("[2001:db8::1]:9") -> getsockname()
	rt.CPU.X[0] = darwinAFInet6
	rt.CPU.X[1] = darwinSockDgram
	rt.CPU.X[2] = 17
	rt.SymbolHandlers["_socket"](rt)
	ufd6 := int32(rt.CPU.X[0])

	sa6 := m.Calloc(1, 28)
	env.writeDarwinSockaddrIn6(sa6, 0, [16]byte{}, 0)
	rt.CPU.X[0] = uint64(ufd6)
	rt.CPU.X[1] = sa6
	rt.CPU.X[2] = 28
	rt.SymbolHandlers["_bind"](rt)

	var remote6 [16]byte
	copy(remote6[:], net.ParseIP("2001:db8::1").To16())
	env.writeDarwinSockaddrIn6(sa6, 0, remote6, 9)
	rt.CPU.X[0] = uint64(ufd6)
	rt.CPU.X[1] = sa6
	rt.CPU.X[2] = 28
	rt.SymbolHandlers["_connect"](rt)

	m.Write32(lenPtr, 28)
	rt.CPU.X[0] = uint64(ufd6)
	rt.CPU.X[1] = sa6
	rt.CPU.X[2] = lenPtr
	rt.SymbolHandlers["_getsockname"](rt)
	if m.Read32(lenPtr) != 28 || m.Read8(sa6+1) != darwinAFInet6 {
		t.Fatalf("AF_INET6 getsockname expected len=28 family=30, got len=%d fam=%d", m.Read32(lenPtr), m.Read8(sa6+1))
	}
	localIP6 := net.IP(m.ReadBytes(sa6+8, 16))
	if localIP6.IsUnspecified() {
		t.Fatalf("AF_INET6 connected getsockname should not be unspecified: %s", localIP6)
	}

	// 4. TcpListenerSet::bind(): dual-stack IPv4 + IPv6 TCP listeners with SO_REUSEADDR + SO_REUSEPORT on same port
	one := m.Calloc(1, 4)
	m.Write32(one, 1)

	rt.CPU.X[0] = darwinAFInet
	rt.CPU.X[1] = darwinSockStream
	rt.CPU.X[2] = 6
	rt.SymbolHandlers["_socket"](rt)
	tfd4 := int32(rt.CPU.X[0])
	for _, opt := range []uint64{darwinSOReuseAddr, darwinSOReusePort} {
		rt.CPU.X[0] = uint64(tfd4)
		rt.CPU.X[1] = darwinSOLSocket
		rt.CPU.X[2] = opt
		rt.CPU.X[3] = one
		rt.CPU.X[4] = 4
		rt.SymbolHandlers["_setsockopt"](rt)
	}
	env.writeDarwinSockaddrIn(sa4, 0, 0, 0)
	rt.CPU.X[0] = uint64(tfd4)
	rt.CPU.X[1] = sa4
	rt.CPU.X[2] = 16
	rt.SymbolHandlers["_bind"](rt)
	rt.CPU.X[0] = uint64(tfd4)
	rt.CPU.X[1] = 128
	rt.SymbolHandlers["_listen"](rt)
	if rt.CPU.X[0] != 0 {
		t.Fatalf("IPv4 TCP listen failed")
	}
	m.Write32(lenPtr, 16)
	rt.CPU.X[0] = uint64(tfd4)
	rt.CPU.X[1] = sa4
	rt.CPU.X[2] = lenPtr
	rt.SymbolHandlers["_getsockname"](rt)
	sharedPort := int(binary.BigEndian.Uint16(m.ReadBytes(sa4+2, 2)))
	if sharedPort <= 0 {
		t.Fatalf("IPv4 TCP listener port invalid: %d", sharedPort)
	}

	rt.CPU.X[0] = darwinAFInet6
	rt.CPU.X[1] = darwinSockStream
	rt.CPU.X[2] = 6
	rt.SymbolHandlers["_socket"](rt)
	tfd6 := int32(rt.CPU.X[0])
	for _, opt := range []uint64{darwinSOReuseAddr, darwinSOReusePort} {
		rt.CPU.X[0] = uint64(tfd6)
		rt.CPU.X[1] = darwinSOLSocket
		rt.CPU.X[2] = opt
		rt.CPU.X[3] = one
		rt.CPU.X[4] = 4
		rt.SymbolHandlers["_setsockopt"](rt)
	}
	env.writeDarwinSockaddrIn6(sa6, 0, [16]byte{}, sharedPort)
	rt.CPU.X[0] = uint64(tfd6)
	rt.CPU.X[1] = sa6
	rt.CPU.X[2] = 28
	rt.SymbolHandlers["_bind"](rt)
	rt.CPU.X[0] = uint64(tfd6)
	rt.CPU.X[1] = 128
	rt.SymbolHandlers["_listen"](rt)
	if rt.CPU.X[0] != 0 {
		t.Fatalf("dual-stack IPv6 SO_REUSEPORT TCP listen on port %d failed with EADDRINUSE", sharedPort)
	}
}

type mockSTUNUDPConn struct {
	localPort int
	replyHost string // empty => echo sent host; non-empty => simulate raw IP reply
	rxCh      chan netbus.UDPPacket
}

func (m *mockSTUNUDPConn) LocalPort() int { return m.localPort }

func (m *mockSTUNUDPConn) SendTo(data []byte, host string, port int) (int, error) {
	rh := host
	if m.replyHost != "" {
		rh = m.replyHost
	}
	m.rxCh <- netbus.UDPPacket{
		Data: append([]byte("STUN-RESP:"), data...),
		Host: rh,
		Port: port,
	}
	return len(data), nil
}

func (m *mockSTUNUDPConn) RecvFrom() (netbus.UDPPacket, error) {
	pkt, ok := <-m.rxCh
	if !ok {
		return netbus.UDPPacket{}, net.ErrClosed
	}
	return pkt, nil
}

func (m *mockSTUNUDPConn) Close() error {
	close(m.rxCh)
	return nil
}

type mockSTUNDialer struct {
	replyHost string
}

func (d *mockSTUNDialer) DialTCP(host string, port int) (netbus.NetConn, error) {
	return nil, net.ErrClosed
}
func (d *mockSTUNDialer) ListenTCP(port int) (netbus.TCPListener, error) { return nil, net.ErrClosed }
func (d *mockSTUNDialer) SetAuthToken(token string)                      {}
func (d *mockSTUNDialer) OpenUDP(localPort int) (netbus.UDPConn, error) {
	if localPort == 0 {
		localPort = 54321
	}
	return &mockSTUNUDPConn{
		localPort: localPort,
		replyHost: d.replyHost,
		rxCh:      make(chan netbus.UDPPacket, 8),
	}, nil
}

func TestIOSP2PUDPSyntheticDNSReplyAndSendmsg(t *testing.T) {
	for _, replyHost := range []string{"", "203.0.113.77"} {
		env, rt, m := newTestIOSEnv(t)
		env.NetDialer = &mockSTUNDialer{replyHost: replyHost}

		// 1. Resolve "stun.test.example:3478" via _getaddrinfo -> synthetic 198.18.0.x
		hostCStr := m.AllocCString("stun.test.example")
		servCStr := m.AllocCString("3478")
		resPtr := m.Calloc(1, 8)
		rt.CPU.X[0] = hostCStr
		rt.CPU.X[1] = servCStr
		rt.CPU.X[2] = 0
		rt.CPU.X[3] = resPtr
		rt.SymbolHandlers["_getaddrinfo"](rt)
		if rt.CPU.X[0] != 0 {
			t.Fatalf("_getaddrinfo failed: %d", rt.CPU.X[0])
		}
		ai := m.Read64(resPtr)
		sa := m.Read64(ai + 32)
		synthIP := binary.BigEndian.Uint32(m.ReadBytes(sa+4, 4))
		if !isDarwinSyntheticIPv4(synthIP) {
			t.Fatalf("expected synthetic IP in 198.18.0.0/15, got 0x%x", synthIP)
		}

		// 2. Open UDP socket, send multi-iovec STUN binding request via _sendmsg
		rt.CPU.X[0] = darwinAFInet
		rt.CPU.X[1] = darwinSockDgram
		rt.CPU.X[2] = 17
		rt.SymbolHandlers["_socket"](rt)
		ufd := int32(rt.CPU.X[0])

		seg1 := m.AllocCString("BIND-")
		seg2 := m.AllocCString("REQ")
		iov := m.Calloc(2, 16)
		m.Write64(iov+0, seg1)
		m.Write64(iov+8, 5)
		m.Write64(iov+16, seg2)
		m.Write64(iov+24, 3)

		msghdr := m.Calloc(1, 48)
		m.Write64(msghdr+0, sa)
		m.Write32(msghdr+8, 16)
		m.Write64(msghdr+16, iov)
		m.Write32(msghdr+24, 2)

		rt.CPU.X[0] = uint64(ufd)
		rt.CPU.X[1] = msghdr
		rt.CPU.X[2] = 0
		rt.SymbolHandlers["_sendmsg"](rt)
		if rt.CPU.X[0] != 8 {
			t.Fatalf("_sendmsg expected 8, got %d (replyHost=%q)", int64(rt.CPU.X[0]), replyHost)
		}

		// 3. Receive reply via _recvmsg and verify source sockaddr matches synthIP:3478!
		rxBuf := m.Calloc(1, 64)
		rxSA := m.Calloc(1, 16)
		rxIOV := m.Calloc(1, 16)
		m.Write64(rxIOV+0, rxBuf)
		m.Write64(rxIOV+8, 64)
		rxMsg := m.Calloc(1, 48)
		m.Write64(rxMsg+0, rxSA)
		m.Write32(rxMsg+8, 16)
		m.Write64(rxMsg+16, rxIOV)
		m.Write32(rxMsg+24, 1)

		rt.CPU.X[0] = uint64(ufd)
		rt.CPU.X[1] = rxMsg
		rt.CPU.X[2] = 0
		rt.SymbolHandlers["_recvmsg"](rt)
		n := int(int64(rt.CPU.X[0]))
		if n <= 0 || string(m.ReadBytes(rxBuf, uint64(n))) != "STUN-RESP:BIND-REQ" {
			t.Fatalf("_recvmsg unexpected n=%d payload=%q", n, string(m.ReadBytes(rxBuf, 18)))
		}
		gotSrcIP := binary.BigEndian.Uint32(m.ReadBytes(rxSA+4, 4))
		gotSrcPort := int(binary.BigEndian.Uint16(m.ReadBytes(rxSA+2, 2)))
		if gotSrcIP != synthIP || gotSrcPort != 3478 {
			t.Fatalf("STUN source mismatch (replyHost=%q): got 0x%x:%d, want 0x%x:3478",
				replyHost, gotSrcIP, gotSrcPort, synthIP)
		}
		env.CloseNetworking()
	}
}

func TestIOSConcurrentWebInterceptDoesNotBlockFastIPCOrTimers(t *testing.T) {
	env, rt, _ := newTestIOSEnv(t)
	var sessionMu sync.Mutex
	env.OnAwaitIPC = func() {
		sessionMu.Unlock()
		time.Sleep(3 * time.Millisecond)
		sessionMu.Lock()
	}

	const handlerClass = "TestP2PConcurrentSchemeHandler"
	timerFired := false
	rt.AddMethod(handlerClass, "onTimer:", func(rt *objc.Runtime, self uint64, sel string) {
		timerFired = true
	})

	var slowTask uint64
	rt.AddMethod(handlerClass, "webView:startURLSchemeTask:", func(rt *objc.Runtime, self uint64, sel string) {
		task := rt.CPU.X[3]
		ho := rt.HostObjs[task]
		td := ho.Data.(*schemeTaskData)
		reqData := rt.HostObjs[td.req].Data.(*urlReqData)
		rawURL := rt.HostObjs[reqData.URL].Data.(string)

		if rawURL == "ipc://localhost/p2p_close" {
			td.status = 200
			td.mime = "application/json"
			td.body = []byte("null")
			td.done = true
			// Completing fast IPC unblocks the in-flight p2p_start task after timer fires
			rt.AsyncQueue = append(rt.AsyncQueue, objc.DispatchTask{
				Due: time.Now().Add(20 * time.Millisecond),
				Fn: func() {
					if sho := rt.HostObjs[slowTask]; sho != nil {
						std := sho.Data.(*schemeTaskData)
						std.status = 200
						std.mime = "application/json"
						std.body = []byte(`{"signalBlob":"v1:ice"}`)
						std.done = true
					}
				},
			})
			return
		}
		slowTask = task
		// Schedule a guest NSTimer while p2p_start is waiting
		env.scheduleTimer(&NSTimerData{
			Interval: 0.01,
			Repeats:  false,
			Target:   self,
			Selector: "onTimer:",
			Valid:    true,
		}, time.Now())
	})

	cfg := rt.AllocHostObj("WKWebViewConfiguration", nil)
	handler := rt.AllocHostObj(handlerClass, nil)
	env.wkSchemeHandlers[cfg] = map[string]uint64{"ipc": handler}
	wv := rt.AllocHostObj("WKWebView", nil)
	rt.EnsureHostObj(wv).Props["configuration"] = cfg
	env.ActiveWebView = wv

	slowDone := make(chan []byte, 1)
	go func() {
		sessionMu.Lock()
		_, _, _, body, _ := env.WebInterceptRequest("ipc://localhost/p2p_start", "POST", nil, nil)
		sessionMu.Unlock()
		slowDone <- body
	}()

	time.Sleep(15 * time.Millisecond)

	startFast := time.Now()
	sessionMu.Lock()
	status, _, _, fastBody, ok := env.WebInterceptRequest("ipc://localhost/p2p_close", "POST", nil, nil)
	sessionMu.Unlock()
	fastElapsed := time.Since(startFast)
	if !ok || status != 200 || string(fastBody) != "null" {
		t.Fatalf("p2p_close failed: ok=%v status=%d body=%q", ok, status, string(fastBody))
	}
	if fastElapsed > 250*time.Millisecond {
		t.Fatalf("p2p_close was blocked behind p2p_start for %v", fastElapsed)
	}

	select {
	case slowBody := <-slowDone:
		if string(slowBody) != `{"signalBlob":"v1:ice"}` {
			t.Fatalf("unexpected p2p_start body: %q", string(slowBody))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("p2p_start timed out")
	}
	if !timerFired {
		t.Fatal("expected NSTimer to fire during WebInterceptRequest wait loop")
	}
}

func TestIOSV066CooperativePthreadOnceOver2MStepsAndConcurrentWaiter(t *testing.T) {
	env, rt, m := newTestIOSEnv(t)

	// Place guest ARM64 code in ImageBase:
	//   [0..28]   heavy_init_fn: loops 2,500,000 iterations (~5,000,005 instructions, >2x the 2M worker quantum!)
	//             and stores sentinel 0xCAFEBABE12345678 to [flagAddr].
	//   [32..80]  worker_fn(arg): calls _pthread_once(oncePtr, heavy_init_fn), then reads [flagAddr] and stores it into [arg].
	flagAddr := m.Calloc(1, 8)
	oncePtr := m.Calloc(1, 16)
	m.Write64(oncePtr, 0x30B1BCBA) // PTHREAD_ONCE_INIT
	out1 := m.Calloc(1, 8)
	out2 := m.Calloc(1, 8)

	// Allocate host trampoline for _pthread_once
	pthreadOnceStubPC := rt.HostFunction(rt.SymbolHandlers["_pthread_once"])

	code := []uint32{
		// 0x00: heavy_init_fn
		0xd2844802, //  0: movz x2, #0x2240
		0xf2a004c2, //  4: movk x2, #0x26, lsl #16   (0x262240 = 2,499,136 -> ~5M instructions!)
		// loop (offset 8):
		0xf1000442, //  8: subs x2, x2, #1
		0x54ffffe1, // 12: b.ne loop (-4 -> 8)
		// write sentinel 0xCAFEBABE12345678 to [flagAddr]
		0xf94003e3, // 16: ldr x3, [sp] (unused, load addresses from literal data table in heap)
		0xd65f03c0, // 20: ret
	}
	_ = code

	// Store addresses in a control struct at ctrlPtr:
	//   ctrl+0:  oncePtr
	//   ctrl+8:  initFnPC (mem.ImageBase + 0)
	//   ctrl+16: pthreadOnceStubPC
	//   ctrl+24: flagAddr
	codeBase := m.Calloc(1, 256)
	ctrlPtr := m.Calloc(1, 64)
	initFnPC := codeBase
	workerFnPC := codeBase + 64
	m.Write64(ctrlPtr+0, oncePtr)
	m.Write64(ctrlPtr+8, initFnPC)
	m.Write64(ctrlPtr+16, pthreadOnceStubPC)
	m.Write64(ctrlPtr+24, flagAddr)
	// Put ctrlPtr at a fixed global slot in HeapBase+0x3f0000? Even simpler: pass worker arg = per-worker struct {ctrlPtr, outPtr}!
	warg1 := m.Calloc(1, 16)
	m.Write64(warg1+0, ctrlPtr)
	m.Write64(warg1+8, out1)
	warg2 := m.Calloc(1, 16)
	m.Write64(warg2+0, ctrlPtr)
	m.Write64(warg2+8, out2)
	// Also store flagAddr at mem.ImageBase + 128 (or pass via X19 saved by worker before calling _pthread_once!)
	// Wait: POSIX _pthread_once init_routine takes 0 args, and X19 is callee-saved in AAPCS64!
	// If worker loads X19 = ctrlPtr BEFORE calling _pthread_once, heavy_init_fn can read [X19, #24] = flagAddr!
	prog := make([]uint32, 32)
	// heavy_init_fn @ offset 0 (mem.ImageBase):
	prog[0] = 0xd284b002 // movz x2, #0x2580
	prog[1] = 0xf2a004c2 // movk x2, #0x26, lsl #16 (2,500,000 loop iterations = 5,000,000 instructions!)
	prog[2] = 0xf1000442 // loop: subs x2, x2, #1
	prog[3] = 0x54ffffe1 // b.ne loop
	prog[4] = 0xf9400e63 // ldr x3, [x19, #24] (flagAddr)
	prog[5] = 0xd29957c4 // movz x4, #0xcabe
	prog[6] = 0xf2b575c4 // movk x4, #0xabae, lsl #16
	prog[7] = 0xf9000064 // str x4, [x3]
	prog[8] = 0xd65f03c0 // ret

	// worker_fn(x0 = warg) @ offset 64 (word 16):
	prog[16] = 0xa9bf7bfd // stp x29, x30, [sp, #-16]!
	prog[17] = 0xa9bf53f3 // stp x19, x20, [sp, #-16]!
	prog[18] = 0xf9400013 // ldr x19, [x0, #0]  (ctrlPtr)
	prog[19] = 0xf9400414 // ldr x20, [x0, #8]  (outPtr)
	prog[20] = 0xf9400260 // ldr x0, [x19, #0]  (oncePtr)
	prog[21] = 0xf9400661 // ldr x1, [x19, #8]  (initFnPC)
	prog[22] = 0xf9400a62 // ldr x2, [x19, #16] (pthreadOnceStubPC)
	prog[23] = 0xd63f0040 // blr x2             (_pthread_once)
	prog[24] = 0xf9400e63 // ldr x3, [x19, #24] (flagAddr)
	prog[25] = 0xf9400064 // ldr x4, [x3]       (*flagAddr — MUST ALREADY BE INITIALIZED!)
	prog[26] = 0xf9000284 // str x4, [x20]      (*outPtr = *flagAddr)
	prog[27] = 0xd2800000 // movz x0, #0
	prog[28] = 0xa8c153f3 // ldp x19, x20, [sp], #16
	prog[29] = 0xa8c17bfd // ldp x29, x30, [sp], #16
	prog[30] = 0xd65f03c0 // ret

	codeBytes := make([]byte, len(prog)*4)
	for i, w := range prog {
		binary.LittleEndian.PutUint32(codeBytes[i*4:], w)
	}
	_ = m.WriteBytes(codeBase, codeBytes)

	// Spawn 2 concurrent pthreads racing on the same >5M-step _pthread_once!
	tid1Buf := m.Calloc(1, 8)
	tid2Buf := m.Calloc(1, 8)
	rt.CPU.X[0] = tid1Buf
	rt.CPU.X[1] = 0
	rt.CPU.X[2] = workerFnPC
	rt.CPU.X[3] = warg1
	rt.SymbolHandlers["_pthread_create"](rt)

	rt.CPU.X[0] = tid2Buf
	rt.CPU.X[1] = 0
	rt.CPU.X[2] = workerFnPC
	rt.CPU.X[3] = warg2
	rt.SymbolHandlers["_pthread_create"](rt)

	// Drain initial async tasks (thread 1 hits 2M quantum mid-init; thread 2 parks on oncePtr!)
	rt.DrainQueues(16)
	if m.Read64(out2) != 0 {
		t.Fatalf("waiter thread 2 returned BEFORE >5M-step _pthread_once finished! out2=0x%x", m.Read64(out2))
	}

	// Pump threads across remaining cooperative slices until both threads join cleanly
	for round := 0; round < 10; round++ {
		env.PumpThreads(2)
	}
	const wantSentinel = 0xabae_cabe
	if got1, got2 := m.Read64(out1), m.Read64(out2); got1 != wantSentinel || got2 != wantSentinel {
		t.Fatalf("cooperative >5M-step _pthread_once failed: flag=0x%x out1=0x%x out2=0x%x (want 0x%x)",
			m.Read64(flagAddr), got1, got2, wantSentinel)
	}
	if m.Read64(oncePtr+8) != ^uint64(0) {
		t.Fatalf("expected PTHREAD_ONCE_INIT completion marker ~0, got 0x%x", m.Read64(oncePtr+8))
	}
}

func TestIOSV066ClockGettimeMonotonicJitterAndSharedListenerFanout(t *testing.T) {
	env, rt, m := newTestIOSEnv(t)
	defer env.CloseNetworking()

	// 1. Verify _clock_gettime(CLOCK_MONOTONIC=6) advances strictly monotonically with GCD == 1 jitter
	tp := m.Calloc(1, 16)
	const samplesN = 256
	ts := make([]uint64, samplesN)
	for i := 0; i < samplesN; i++ {
		rt.CPU.X[0] = 6 // CLOCK_MONOTONIC on Darwin
		rt.CPU.X[1] = tp
		rt.SymbolHandlers["_clock_gettime"](rt)
		sec := m.Read64(tp)
		nsec := m.Read64(tp + 8)
		ts[i] = sec*1_000_000_000 + nsec
	}
	var gcd uint64
	gcdFn := func(a, b uint64) uint64 {
		for b != 0 {
			a, b = b, a%b
		}
		return a
	}
	for i := 1; i < samplesN; i++ {
		if ts[i] <= ts[i-1] {
			t.Fatalf("_clock_gettime(CLOCK_MONOTONIC) stuck at %d: %d <= %d", i, ts[i], ts[i-1])
		}
		gcd = gcdFn(gcd, ts[i]-ts[i-1])
	}
	if gcd != 1 {
		t.Fatalf("expected jittered CLOCK_MONOTONIC delta GCD == 1, got %d", gcd)
	}

	// 2. /dev/urandom// double-slash stat + open + fstat -> S_IFCHR (0020666)
	st := m.Calloc(1, 144)
	devSlash := m.AllocCString("/dev//urandom")
	rt.CPU.X[0] = devSlash
	rt.CPU.X[1] = st
	rt.SymbolHandlers["_stat"](rt)
	if rt.CPU.X[0] != 0 || (m.Read16(st+4)&0170000) != 0020000 {
		t.Fatalf("_stat(/dev//urandom) expected S_IFCHR, ret=%d mode=0%o", int64(rt.CPU.X[0]), m.Read16(st+4))
	}

	// 3. _if_nametoindex("nonexistent0") -> 0 + ENXIO (6)
	badIf := m.AllocCString("nonexistent0")
	rt.CPU.X[0] = badIf
	rt.SymbolHandlers["_if_nametoindex"](rt)
	if rt.CPU.X[0] != 0 || m.Read32(env.errnoAddr) != darwinENXIO {
		t.Fatalf("_if_nametoindex(unknown) expected 0/ENXIO(6), got %d/errno=%d", rt.CPU.X[0], m.Read32(env.errnoAddr))
	}

	// 4. Shared TCP listener: SO_REUSEADDR-only same-family MUST fail with EADDRINUSE,
	//    while SO_REUSEPORT siblings can accept() on secondary AFTER primary closes!
	one := m.Calloc(1, 4)
	m.Write32(one, 1)
	sa4 := m.Calloc(1, 16)
	lenPtr := m.Calloc(1, 4)

	mkSock := func(reuseAddr, reusePort bool) int32 {
		rt.CPU.X[0] = darwinAFInet
		rt.CPU.X[1] = darwinSockStream
		rt.CPU.X[2] = 6
		rt.SymbolHandlers["_socket"](rt)
		fd := int32(rt.CPU.X[0])
		if reuseAddr {
			rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2], rt.CPU.X[3], rt.CPU.X[4] = uint64(fd), darwinSOLSocket, darwinSOReuseAddr, one, 4
			rt.SymbolHandlers["_setsockopt"](rt)
		}
		if reusePort {
			rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2], rt.CPU.X[3], rt.CPU.X[4] = uint64(fd), darwinSOLSocket, darwinSOReusePort, one, 4
			rt.SymbolHandlers["_setsockopt"](rt)
		}
		return fd
	}

	fd1 := mkSock(true, true)
	env.writeDarwinSockaddrIn(sa4, 0, 0x7f000001, 0)
	rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2] = uint64(fd1), sa4, 16
	rt.SymbolHandlers["_bind"](rt)
	rt.CPU.X[0], rt.CPU.X[1] = uint64(fd1), 16
	rt.SymbolHandlers["_listen"](rt)
	m.Write32(lenPtr, 16)
	rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2] = uint64(fd1), sa4, lenPtr
	rt.SymbolHandlers["_getsockname"](rt)
	port := int(binary.BigEndian.Uint16(m.ReadBytes(sa4+2, 2)))

	// Same-family with ONLY SO_REUSEADDR (no SO_REUSEPORT) must fail _listen with EADDRINUSE!
	fdNoReusePort := mkSock(true, false)
	env.writeDarwinSockaddrIn(sa4, 0, 0x7f000001, port)
	rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2] = uint64(fdNoReusePort), sa4, 16
	rt.SymbolHandlers["_bind"](rt)
	rt.CPU.X[0], rt.CPU.X[1] = uint64(fdNoReusePort), 16
	rt.SymbolHandlers["_listen"](rt)
	if rt.CPU.X[0] != ^uint64(0) || m.Read32(env.errnoAddr) != darwinEADDRINUSE {
		t.Fatalf("expected EADDRINUSE on same-family SO_REUSEADDR without SO_REUSEPORT, got ret=%d errno=%d", int64(rt.CPU.X[0]), m.Read32(env.errnoAddr))
	}
	rt.CPU.X[0] = uint64(fdNoReusePort)
	rt.SymbolHandlers["_close"](rt)

	// Sibling with SO_REUSEPORT succeeds, survives primary close(fd1), and accepts client connections!
	fd2 := mkSock(true, true)
	env.writeDarwinSockaddrIn(sa4, 0, 0x7f000001, port)
	rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2] = uint64(fd2), sa4, 16
	rt.SymbolHandlers["_bind"](rt)
	rt.CPU.X[0], rt.CPU.X[1] = uint64(fd2), 16
	rt.SymbolHandlers["_listen"](rt)
	if rt.CPU.X[0] != 0 {
		t.Fatalf("SO_REUSEPORT sibling _listen failed: errno=%d", m.Read32(env.errnoAddr))
	}

	// Close primary fd1!
	rt.CPU.X[0] = uint64(fd1)
	rt.SymbolHandlers["_close"](rt)

	// Connect via NetDialer to 127.0.0.1:port and accept via secondary fd2!
	cli, err := env.NetDialer.DialTCP("127.0.0.1", port)
	if err != nil {
		t.Fatalf("DialTCP after primary listener close failed: %v", err)
	}
	defer cli.Close()

	acceptedFD := int32(-1)
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2] = uint64(fd2), 0, 0
		rt.SymbolHandlers["_accept"](rt)
		if rt.CPU.X[0] != ^uint64(0) {
			acceptedFD = int32(rt.CPU.X[0])
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if acceptedFD < 3 {
		t.Fatalf("secondary SO_REUSEPORT listener failed to accept after primary closed")
	}
}
