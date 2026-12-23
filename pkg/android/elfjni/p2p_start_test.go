package elfjni

import (
	"encoding/binary"
	"net"
	"strings"
	"testing"
	"time"
)

type mockAndroidSTUNUDP struct {
	localPort int
	replyHost string
	rxCh      chan UDPPacket
}

func (m *mockAndroidSTUNUDP) LocalPort() int { return m.localPort }

func (m *mockAndroidSTUNUDP) SendTo(data []byte, host string, port int) (int, error) {
	rh := host
	if m.replyHost != "" {
		rh = m.replyHost
	}
	m.rxCh <- UDPPacket{
		Data: append([]byte("STUN-RESP:"), data...),
		Host: rh,
		Port: port,
	}
	return len(data), nil
}

func (m *mockAndroidSTUNUDP) RecvFrom() (UDPPacket, error) {
	pkt, ok := <-m.rxCh
	if !ok {
		return UDPPacket{}, net.ErrClosed
	}
	return pkt, nil
}

func (m *mockAndroidSTUNUDP) Close() error {
	close(m.rxCh)
	return nil
}

type mockAndroidSTUNDialer struct {
	replyHost string
	lastUDP   *mockAndroidSTUNUDP
	listeners map[int]*mockLoopbackListener
}

func (d *mockAndroidSTUNDialer) DialTCP(host string, port int) (NetConn, error) {
	return nil, net.ErrClosed
}

func (d *mockAndroidSTUNDialer) OpenUDP(localPort int) (UDPConn, error) {
	if localPort == 0 {
		localPort = 55123
	}
	u := &mockAndroidSTUNUDP{
		localPort: localPort,
		replyHost: d.replyHost,
		rxCh:      make(chan UDPPacket, 8),
	}
	d.lastUDP = u
	return u, nil
}

type mockLoopbackListener struct {
	dialer *mockAndroidSTUNDialer
	port   int
	acCh   chan acceptedConn
	ch     chan struct{}
}

func (l *mockLoopbackListener) Accept() (NetConn, string, int, error) {
	select {
	case ac := <-l.acCh:
		return ac.conn, ac.host, ac.port, nil
	case <-l.ch:
		return nil, "", 0, net.ErrClosed
	}
}
func (l *mockLoopbackListener) Port() int { return l.port }
func (l *mockLoopbackListener) Close() error {
	if l.dialer != nil && l.dialer.listeners != nil {
		delete(l.dialer.listeners, l.port)
	}
	close(l.ch)
	return nil
}

func (d *mockAndroidSTUNDialer) ListenTCP(port int) (TCPListener, error) {
	if d.listeners == nil {
		d.listeners = make(map[int]*mockLoopbackListener)
	}
	if port == 0 {
		port = 55124
		for d.listeners[port] != nil {
			port++
		}
	}
	if d.listeners[port] != nil {
		return nil, net.ErrClosed
	}
	ln := &mockLoopbackListener{dialer: d, port: port, acCh: make(chan acceptedConn, 8), ch: make(chan struct{})}
	d.listeners[port] = ln
	return ln, nil
}

func TestAndroidEpollEdgeTriggeredUDPDoesNotBusySpin(t *testing.T) {
	r, call := pthreadRuntime(t)
	dialer := &mockAndroidSTUNDialer{}
	r.NetDialer = dialer

	ufd := int32(call("socket", afInet, sockDgram|sockNonBlk, 17))
	if ufd < 3 {
		t.Fatalf("socket failed: %d", ufd)
	}
	sa := r.Mem.Calloc(1, 16)
	r.writeSockaddrIn(sa, 0, 0, 0)
	if int64(call("bind", uint64(ufd), sa, 16)) != 0 {
		t.Fatal("bind(0.0.0.0:0) failed")
	}

	epfd := int32(call("epoll_create1", 0))
	ev := r.Mem.Calloc(4, 16)
	const epollInOutET = 0x001 | 0x004 | 0x80000000 // EPOLLIN | EPOLLOUT | EPOLLET
	r.Mem.Write32(ev+0, epollInOutET)
	r.Mem.Write64(ev+8, 0xCAFE)
	if int64(call("epoll_ctl", uint64(epfd), 1, uint64(ufd), ev)) != 0 {
		t.Fatal("epoll_ctl ADD failed")
	}

	// 1. First epoll_wait delivers initial EPOLLOUT edge once.
	outEv := ev + 16
	n1 := int64(call("epoll_wait", uint64(epfd), outEv, 2, 50))
	if n1 != 1 || r.Mem.Read32(outEv) != 0x004 || r.Mem.Read64(outEv+8) != 0xCAFE {
		t.Fatalf("expected initial EPOLLOUT edge (1, 0x4, 0xCAFE), got n=%d rev=0x%x data=0x%x",
			n1, r.Mem.Read32(outEv), r.Mem.Read64(outEv+8))
	}

	// 2. Second epoll_wait(timeout=35ms) MUST NOT return EPOLLOUT again — it must
	//    actually block for the timeout and return 0 (fixing the 100%-CPU livelock).
	start := time.Now()
	n2 := int64(call("epoll_wait", uint64(epfd), outEv, 2, 35))
	elapsed := time.Since(start)
	if n2 != 0 {
		t.Fatalf("EPOLLET busy-spin regression: second epoll_wait returned %d (rev=0x%x) instead of 0",
			n2, r.Mem.Read32(outEv))
	}
	if elapsed < 25*time.Millisecond {
		t.Fatalf("second epoll_wait returned too early (%v < 25ms)", elapsed)
	}

	// 3. Arriving UDP datagram bumps readGen and wakes blocked epoll_wait immediately with EPOLLIN.
	go func() {
		time.Sleep(20 * time.Millisecond)
		dialer.lastUDP.rxCh <- UDPPacket{Data: []byte("stun-reply"), Host: "198.51.100.9", Port: 3478}
	}()
	startWake := time.Now()
	n3 := int64(call("epoll_pwait", uint64(epfd), outEv, 2, 1500, 0, 8))
	wakeElapsed := time.Since(startWake)
	if n3 != 1 || (r.Mem.Read32(outEv)&0x001) == 0 {
		t.Fatalf("expected EPOLLIN wake, got n=%d rev=0x%x", n3, r.Mem.Read32(outEv))
	}
	if wakeElapsed > 500*time.Millisecond {
		t.Fatalf("epoll_pwait wake took too long: %v", wakeElapsed)
	}
}

func TestAndroidRawSVCSocketsEpollEventfdAndProcNetRoute(t *testing.T) {
	r, _ := pthreadRuntime(t)
	r.NetDialer = &mockAndroidSTUNDialer{}

	svc := func(nr uint64, a0, a1, a2, a3, a4, a5 uint64) int64 {
		t.Helper()
		r.CPU.X[8] = nr
		r.CPU.X[0], r.CPU.X[1], r.CPU.X[2] = a0, a1, a2
		r.CPU.X[3], r.CPU.X[4], r.CPU.X[5] = a3, a4, a5
		if err := r.handleLinuxSVC(r.CPU, 0); err != nil {
			t.Fatalf("SVC %d err: %v", nr, err)
		}
		return int64(r.CPU.X[0])
	}

	// 1. Read /proc/net/route via raw SVC openat (56) + read (63) + close (57)
	routePath := r.Mem.AllocCString("/proc/net/route")
	rfd := svc(56, ^uint64(99), routePath, 0, 0, 0, 0) // AT_FDCWD = -100
	if rfd < 3 {
		t.Fatalf("SVC openat(/proc/net/route) failed: %d", rfd)
	}
	rbuf := r.Mem.Calloc(1, 512)
	rn := svc(63, uint64(rfd), rbuf, 512, 0, 0, 0)
	if rn <= 0 {
		t.Fatalf("SVC read(/proc/net/route) returned %d", rn)
	}
	routeText := string(r.Mem.ReadBytes(rbuf, uint64(rn)))
	if !strings.Contains(routeText, "wlan0\t00000000\t0101A8C0") {
		t.Fatalf("unexpected /proc/net/route contents:\n%s", routeText)
	}
	_ = svc(57, uint64(rfd), 0, 0, 0, 0, 0)

	// 2. Raw SVC eventfd2 (19) + epoll_create1 (20) + epoll_ctl (21) + write (64) + epoll_pwait2 (441)
	efd := svc(19, 0, sockNonBlk, 0, 0, 0, 0)
	epfd := svc(20, 0, 0, 0, 0, 0, 0)
	if efd < 3 || epfd < 3 {
		t.Fatalf("SVC eventfd2/epoll_create1 failed: efd=%d epfd=%d", efd, epfd)
	}
	ev := r.Mem.Calloc(2, 16)
	r.Mem.Write32(ev+0, 0x001|0x80000000) // EPOLLIN | EPOLLET
	r.Mem.Write64(ev+8, 99)
	if rc := svc(21, uint64(epfd), 1, uint64(efd), ev, 0, 0); rc != 0 {
		t.Fatalf("SVC epoll_ctl failed: %d", rc)
	}
	valPtr := r.Mem.Calloc(1, 8)
	r.Mem.Write64(valPtr, 5)
	if rc := svc(64, uint64(efd), valPtr, 8, 0, 0, 0); rc != 8 {
		t.Fatalf("SVC write(eventfd) failed: %d", rc)
	}
	ts := r.Mem.Calloc(1, 16)
	r.Mem.Write64(ts+0, 0)
	r.Mem.Write64(ts+8, 10_000_000) // 10ms
	if rc := svc(441, uint64(epfd), ev+16, 1, ts, 0, 8); rc != 1 || r.Mem.Read64(ev+16+8) != 99 {
		t.Fatalf("SVC epoll_pwait2 failed: rc=%d data=%d", rc, r.Mem.Read64(ev+16+8))
	}

	// 3. Raw SVC socket (198) + bind (200) + getsockname (204)
	ufd := svc(198, afInet, sockDgram|sockNonBlk, 17, 0, 0, 0)
	if ufd < 3 {
		t.Fatalf("SVC socket failed: %d", ufd)
	}
	sa := r.Mem.Calloc(1, 16)
	lenPtr := r.Mem.Calloc(1, 4)
	r.writeSockaddrIn(sa, 0, 0, 0)
	if rc := svc(200, uint64(ufd), sa, 16, 0, 0, 0); rc != 0 {
		t.Fatalf("SVC bind failed: %d", rc)
	}
	r.Mem.Write32(lenPtr, 16)
	if rc := svc(204, uint64(ufd), sa, lenPtr, 0, 0, 0); rc != 0 {
		t.Fatalf("SVC getsockname failed: %d", rc)
	}
	if port := binary.BigEndian.Uint16(r.Mem.ReadBytes(sa+2, 2)); port != 55123 {
		t.Fatalf("SVC getsockname expected dialer port 55123, got %d", port)
	}
}

func TestAndroidP2PHostDiscoveryDualStackAndSyntheticSTUN(t *testing.T) {
	for _, replyHost := range []string{"", "203.0.113.88"} {
		r, call := pthreadRuntime(t)
		r.NetDialer = &mockAndroidSTUNDialer{replyHost: replyHost}

		// 1. getifaddrs -> lo (127.0.0.1) + wlan0 (192.168.1.108)
		ifaOut := r.Mem.Calloc(1, 8)
		if int64(call("getifaddrs", ifaOut)) != 0 {
			t.Fatal("getifaddrs failed")
		}
		head := r.Mem.Read64(ifaOut)
		if head == 0 {
			t.Fatal("getifaddrs returned NULL")
		}
		gotIF := map[string]string{}
		gotIF6 := map[string]string{}
		for cur := head; cur != 0; cur = r.Mem.Read64(cur + 0) {
			name := r.Mem.ReadCString(r.Mem.Read64(cur + 8))
			sa := r.Mem.Read64(cur + 24)
			if sa != 0 && r.Mem.Read16(sa) == afInet {
				gotIF[name] = net.IP(r.Mem.ReadBytes(sa+4, 4)).String()
			} else if sa != 0 && r.Mem.Read16(sa) == afInet6 {
				gotIF6[name] = net.IP(r.Mem.ReadBytes(sa+8, 16)).String()
			}
		}
		if gotIF["lo"] != "127.0.0.1" || gotIF["wlan0"] != "192.168.1.108" {
			t.Fatalf("unexpected Android getifaddrs IPv4: %+v", gotIF)
		}
		if gotIF6["lo"] != "::1" || gotIF6["wlan0"] != "fd00::1:6c" {
			t.Fatalf("unexpected Android getifaddrs IPv6: %+v", gotIF6)
		}
		_ = call("freeifaddrs", head)

		// 2. probe_primary_v4(): bind 0.0.0.0:0 -> connect 192.0.2.1:9 -> getsockname() == 192.168.1.108:55123
		ufd4 := int32(call("socket", afInet, sockDgram, 17))
		sa4 := r.Mem.Calloc(1, 16)
		lenPtr := r.Mem.Calloc(1, 4)
		r.writeSockaddrIn(sa4, 0, 0, 0)
		_ = call("bind", uint64(ufd4), sa4, 16)
		r.writeSockaddrIn(sa4, 0, 0xc0000201, 9)
		_ = call("connect", uint64(ufd4), sa4, 16)
		r.Mem.Write32(lenPtr, 16)
		_ = call("getsockname", uint64(ufd4), sa4, lenPtr)
		if ip := net.IP(r.Mem.ReadBytes(sa4+4, 4)).String(); ip != "192.168.1.108" {
			t.Fatalf("probe_primary_v4 expected 192.168.1.108, got %s", ip)
		}

		// 3. probe_primary_v6(): AF_INET6 bind [::]:0 -> connect [2001:db8::1]:9 -> 28B sockaddr_in6
		ufd6 := int32(call("socket", afInet6, sockDgram, 17))
		sa6 := r.Mem.Calloc(1, 28)
		r.writeSockaddrIn6(sa6, 0, [16]byte{}, 0)
		_ = call("bind", uint64(ufd6), sa6, 28)
		var dst6 [16]byte
		copy(dst6[:], net.ParseIP("2001:db8::1").To16())
		r.writeSockaddrIn6(sa6, 0, dst6, 9)
		_ = call("connect", uint64(ufd6), sa6, 28)
		r.Mem.Write32(lenPtr, 28)
		_ = call("getsockname", uint64(ufd6), sa6, lenPtr)
		if r.Mem.Read32(lenPtr) != 28 || r.Mem.Read16(sa6) != afInet6 || net.IP(r.Mem.ReadBytes(sa6+8, 16)).IsUnspecified() {
			t.Fatalf("AF_INET6 getsockname invalid: len=%d fam=%d", r.Mem.Read32(lenPtr), r.Mem.Read16(sa6))
		}

		// 4. Dual-stack SO_REUSEPORT TCP listen on same port (TcpListenerSet::bind)
		one := r.Mem.Calloc(1, 4)
		r.Mem.Write32(one, 1)
		tfd4 := int32(call("socket", afInet, sockStream, 6))
		_ = call("setsockopt", uint64(tfd4), linuxSOLSocket, linuxSOReuseAddr, one, 4)
		_ = call("setsockopt", uint64(tfd4), linuxSOLSocket, linuxSOReusePort, one, 4)
		r.writeSockaddrIn(sa4, 0, 0, 55124)
		_ = call("bind", uint64(tfd4), sa4, 16)
		if int64(call("listen", uint64(tfd4), 128)) != 0 {
			t.Fatal("IPv4 TCP listen failed")
		}
		tfd6 := int32(call("socket", afInet6, sockStream, 6))
		_ = call("setsockopt", uint64(tfd6), linuxSOLSocket, linuxSOReuseAddr, one, 4)
		_ = call("setsockopt", uint64(tfd6), linuxSOLSocket, linuxSOReusePort, one, 4)
		r.writeSockaddrIn6(sa6, 0, [16]byte{}, 55124)
		_ = call("bind", uint64(tfd6), sa6, 28)
		if int64(call("listen", uint64(tfd6), 128)) != 0 {
			t.Fatal("dual-stack IPv6 SO_REUSEPORT listen failed")
		}

		// 5. Synthetic DNS getaddrinfo + multi-iovec sendmsg/recvmsg STUN source-IP preservation
		hostPtr := r.Mem.AllocCString("stun.test.example")
		servPtr := r.Mem.AllocCString("3478")
		resOut := r.Mem.Calloc(1, 8)
		if int64(call("getaddrinfo", hostPtr, servPtr, 0, resOut)) != 0 {
			t.Fatal("getaddrinfo failed")
		}
		ai := r.Mem.Read64(resOut)
		stunSA := r.Mem.Read64(ai + 32)
		synthIP := binary.BigEndian.Uint32(r.Mem.ReadBytes(stunSA+4, 4))
		if (synthIP & 0xfffe0000) != 0xc6120000 {
			t.Fatalf("expected RFC 2544 synthetic DNS IP 198.18.x.x, got 0x%x", synthIP)
		}

		sfd := int32(call("socket", afInet, sockDgram, 17))
		p1 := r.Mem.AllocCString("STUN-")
		p2 := r.Mem.AllocCString("BIND")
		txIOV := r.Mem.Calloc(2, 16)
		r.Mem.Write64(txIOV+0, p1)
		r.Mem.Write64(txIOV+8, 5)
		r.Mem.Write64(txIOV+16, p2)
		r.Mem.Write64(txIOV+24, 4)
		txMsg := r.Mem.Calloc(1, 56)
		r.Mem.Write64(txMsg+0, stunSA)
		r.Mem.Write32(txMsg+8, 16)
		r.Mem.Write64(txMsg+16, txIOV)
		r.Mem.Write64(txMsg+24, 2)
		if n := int64(call("sendmsg", uint64(sfd), txMsg, 0)); n != 9 {
			t.Fatalf("sendmsg expected 9, got %d", n)
		}

		// Multi-iovec recvmsg (split across 10B + 32B buffers)
		rx1 := r.Mem.Calloc(1, 10)
		rx2 := r.Mem.Calloc(1, 32)
		rxIOV := r.Mem.Calloc(2, 16)
		r.Mem.Write64(rxIOV+0, rx1)
		r.Mem.Write64(rxIOV+8, 10)
		r.Mem.Write64(rxIOV+16, rx2)
		r.Mem.Write64(rxIOV+24, 32)
		rxSA := r.Mem.Calloc(1, 16)
		rxMsg := r.Mem.Calloc(1, 56)
		r.Mem.Write64(rxMsg+0, rxSA)
		r.Mem.Write32(rxMsg+8, 16)
		r.Mem.Write64(rxMsg+16, rxIOV)
		r.Mem.Write64(rxMsg+24, 2)
		rn := int64(call("recvmsg", uint64(sfd), rxMsg, 0))
		if rn != 19 {
			t.Fatalf("recvmsg expected 19, got %d", rn)
		}
		combined := string(r.Mem.ReadBytes(rx1, 10)) + string(r.Mem.ReadBytes(rx2, 9))
		if combined != "STUN-RESP:STUN-BIND" {
			t.Fatalf("multi-iovec recvmsg payload mismatch: %q", combined)
		}
		gotIP := binary.BigEndian.Uint32(r.Mem.ReadBytes(rxSA+4, 4))
		gotPort := int(binary.BigEndian.Uint16(r.Mem.ReadBytes(rxSA+2, 2)))
		if gotIP != synthIP || gotPort != 3478 {
			t.Fatalf("STUN source IP mismatch (replyHost=%q): got 0x%x:%d, want 0x%x:3478",
				replyHost, gotIP, gotPort, synthIP)
		}
		_ = call("freeaddrinfo", ai)
	}
}

type noopNetConn struct{}

func (noopNetConn) Read([]byte) (int, error)  { return 0, net.ErrClosed }
func (noopNetConn) Write(b []byte) (int, error) { return len(b), nil }
func (noopNetConn) Close() error              { return nil }

func TestAndroidV066ScatterReadvEpollTimespecAndSharedListener(t *testing.T) {
	r, call := pthreadRuntime(t)
	dialer := &mockAndroidSTUNDialer{}
	r.NetDialer = dialer

	// 1. Single-datagram scatter readv across 3 iovecs (H7)
	ufd := int32(call("socket", afInet, sockDgram|sockNonBlk, 17))
	sa := r.Mem.Calloc(1, 16)
	r.writeSockaddrIn(sa, 0, 0, 0)
	_ = call("bind", uint64(ufd), sa, 16)
	dialer.lastUDP.rxCh <- UDPPacket{Data: []byte("ABCDEFGHIJKLMNO"), Host: "198.51.100.1", Port: 3478}
	// Wait briefly for UDP reader goroutine to enqueue packet
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		if r.getFD(ufd).Sock.readable() {
			break
		}
		time.Sleep(time.Millisecond)
	}
	b0 := r.Mem.Calloc(1, 4)
	b1 := r.Mem.Calloc(1, 5)
	b2 := r.Mem.Calloc(1, 16)
	iov := r.Mem.Calloc(3, 16)
	r.Mem.Write64(iov+0, b0)
	r.Mem.Write64(iov+8, 4)
	r.Mem.Write64(iov+16, b1)
	r.Mem.Write64(iov+24, 5)
	r.Mem.Write64(iov+32, b2)
	r.Mem.Write64(iov+40, 16)
	gotN := int64(call("readv", uint64(ufd), iov, 3))
	if gotN != 15 {
		t.Fatalf("scatter readv expected 15 bytes from single UDP datagram, got %d", gotN)
	}
	scattered := string(r.Mem.ReadBytes(b0, 4)) + string(r.Mem.ReadBytes(b1, 5)) + string(r.Mem.ReadBytes(b2, 6))
	if scattered != "ABCDEFGHIJKLMNO" {
		t.Fatalf("scatter readv content mismatch: %q", scattered)
	}

	// 2. epoll_pwait2 & ppoll invalid timespec -> -1 / EINVAL (H9)
	epfd := int32(call("epoll_create1", 0))
	evOut := r.Mem.Calloc(1, 16)
	badTS := r.Mem.Calloc(1, 16)
	r.Mem.Write64(badTS+0, 0)
	r.Mem.Write64(badTS+8, 1_000_000_000) // nsec >= 1e9 -> EINVAL
	if int64(call("epoll_pwait2", uint64(epfd), evOut, 1, badTS, 0, 8)) != -1 || r.getErrno(r.CPU) != errEINVAL {
		t.Fatalf("expected epoll_pwait2 invalid nsec -> EINVAL, got errno=%d", r.getErrno(r.CPU))
	}
	r.Mem.Write64(badTS+0, ^uint64(0)) // sec = -1 -> EINVAL
	r.Mem.Write64(badTS+8, 0)
	if int64(call("ppoll", 0, 0, badTS, 0, 8)) != -1 || r.getErrno(r.CPU) != errEINVAL {
		t.Fatalf("expected ppoll negative sec -> EINVAL, got errno=%d", r.getErrno(r.CPU))
	}

	// 3. EPOLLONESHOT firing + EPOLL_CTL_MOD re-arm (H8)
	efd := int32(call("eventfd2", 1, sockNonBlk))
	evCfg := r.Mem.Calloc(1, 16)
	r.Mem.Write32(evCfg+0, 0x001|0x40000000) // EPOLLIN | EPOLLONESHOT
	r.Mem.Write64(evCfg+8, 777)
	_ = call("epoll_ctl", uint64(epfd), 1, uint64(efd), evCfg)
	if int64(call("epoll_wait", uint64(epfd), evOut, 1, 0)) != 1 {
		t.Fatal("expected initial EPOLLONESHOT fire")
	}
	if int64(call("epoll_wait", uint64(epfd), evOut, 1, 0)) != 0 {
		t.Fatal("expected disabled EPOLLONESHOT entry not to re-fire before EPOLL_CTL_MOD")
	}
	_ = call("epoll_ctl", uint64(epfd), 3, uint64(efd), evCfg) // EPOLL_CTL_MOD re-arms!
	if int64(call("epoll_wait", uint64(epfd), evOut, 1, 0)) != 1 {
		t.Fatal("expected EPOLL_CTL_MOD to re-arm EPOLLONESHOT entry")
	}

	// 4. if_nametoindex("unknown0") -> 0 + ENXIO (L4)
	unk := r.Mem.AllocCString("unknown0")
	if call("if_nametoindex", unk) != 0 || r.getErrno(r.CPU) != errENXIO {
		t.Fatalf("expected if_nametoindex(unknown0) -> 0/ENXIO, got errno=%d", r.getErrno(r.CPU))
	}

	// 5. Shared TCP listener: SO_REUSEADDR-only same-family fails with EADDRINUSE;
	//    SO_REUSEPORT sibling accepts after primary closes (H5 & H10)
	one := r.Mem.Calloc(1, 4)
	r.Mem.Write32(one, 1)
	lenPtr := r.Mem.Calloc(1, 4)
	tfd1 := int32(call("socket", afInet, sockStream|sockNonBlk, 6))
	_ = call("setsockopt", uint64(tfd1), linuxSOLSocket, linuxSOReuseAddr, one, 4)
	_ = call("setsockopt", uint64(tfd1), linuxSOLSocket, linuxSOReusePort, one, 4)
	r.writeSockaddrIn(sa, 0, 0x7f000001, 0)
	_ = call("bind", uint64(tfd1), sa, 16)
	if int64(call("listen", uint64(tfd1), 16)) != 0 {
		t.Fatal("tfd1 listen(0) failed")
	}
	r.Mem.Write32(lenPtr, 16)
	_ = call("getsockname", uint64(tfd1), sa, lenPtr)
	assignedPort := int(binary.BigEndian.Uint16(r.Mem.ReadBytes(sa+2, 2)))
	if assignedPort != 55124 {
		t.Fatalf("expected ListenTCP(0) assigned port 55124, got %d", assignedPort)
	}

	// Same-family without SO_REUSEPORT -> EADDRINUSE
	tfdBad := int32(call("socket", afInet, sockStream|sockNonBlk, 6))
	_ = call("setsockopt", uint64(tfdBad), linuxSOLSocket, linuxSOReuseAddr, one, 4)
	r.writeSockaddrIn(sa, 0, 0x7f000001, assignedPort)
	_ = call("bind", uint64(tfdBad), sa, 16)
	if int64(call("listen", uint64(tfdBad), 16)) != -1 || r.getErrno(r.CPU) != errEADDRINUSE {
		t.Fatalf("expected EADDRINUSE on same-family SO_REUSEADDR without SO_REUSEPORT, errno=%d", r.getErrno(r.CPU))
	}
	_ = call("close", uint64(tfdBad))

	// Sibling with SO_REUSEPORT succeeds, survives primary close(tfd1), and accepts incoming conn!
	tfd2 := int32(call("socket", afInet, sockStream|sockNonBlk, 6))
	_ = call("setsockopt", uint64(tfd2), linuxSOLSocket, linuxSOReuseAddr, one, 4)
	_ = call("setsockopt", uint64(tfd2), linuxSOLSocket, linuxSOReusePort, one, 4)
	r.writeSockaddrIn(sa, 0, 0x7f000001, assignedPort)
	_ = call("bind", uint64(tfd2), sa, 16)
	if int64(call("listen", uint64(tfd2), 16)) != 0 {
		t.Fatalf("tfd2 SO_REUSEPORT listen failed: errno=%d", r.getErrno(r.CPU))
	}
	_ = call("close", uint64(tfd1)) // Close primary!
	if dialer.listeners[assignedPort] == nil {
		t.Fatal("closing primary listener prematurely closed underlying shared TCPListener!")
	}
	dialer.listeners[assignedPort].acCh <- acceptedConn{conn: noopNetConn{}, host: "127.0.0.1", port: 60123}
	accDeadline := time.Now().Add(200 * time.Millisecond)
	accFD := int64(-1)
	for time.Now().Before(accDeadline) {
		accFD = int64(call("accept4", uint64(tfd2), 0, 0, sockNonBlk))
		if accFD >= 3 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if accFD < 3 {
		t.Fatalf("secondary SO_REUSEPORT listener failed to accept after primary closed: %d", accFD)
	}
}
