package elfjni

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

const (
	afInet      = 2
	afInet6     = 10
	sockStream  = 1
	sockDgram   = 2
	sockNonBlk  = 0x800 // O_NONBLOCK on Linux/Android AArch64
	sockCloexec = 0x80000

	errEAFNOSUPPORT = 97
	errEADDRINUSE   = 98
	errENOTCONN     = 107
	errEHOSTUNREACH = 113
	errEINPROGRESS  = 115

	linuxSOLSocket   = 1
	linuxSOReuseAddr = 2
	linuxSOType      = 3
	linuxSOError     = 4
	linuxSOReusePort = 15
	linuxIPProtoIPv6 = 41
	linuxIPv6V6Only  = 26

	androidVirtualIPv4 uint32 = 0xC0A8016C // 192.168.1.108 (wlan0, matches hwsim.DefaultConfig().Device.WifiIP)
	maxLinuxIOVCount          = 1024
	maxLinuxIOVBytes          = 8 << 20
)

type NetConn interface {
	Read(b []byte) (int, error)
	Write(b []byte) (int, error)
	Close() error
}

type UDPPacket struct {
	Data []byte
	Host string
	Port int
}

type UDPConn interface {
	SendTo(data []byte, host string, port int) (int, error)
	RecvFrom() (UDPPacket, error)
	Close() error
}

type UDPLocalPorter interface {
	LocalPort() int
}

type NetDialer interface {
	DialTCP(host string, port int) (NetConn, error)
	OpenUDP(localPort int) (UDPConn, error)
}

type TCPListener interface {
	Accept() (NetConn, string, int, error)
	Port() int
	Close() error
}

type LoopbackListener interface {
	ListenTCP(port int) (TCPListener, error)
}

type acceptedConn struct {
	conn NetConn
	host string
	port int
}

const androidAmbiguousUDPSynth uint32 = ^uint32(0)
const maxAndroidAcceptQueue = 128

type androidSharedListener struct {
	mu          sync.Mutex
	ln          TCPListener
	port        int
	members     []*NetSocket
	acceptQueue []acceptedConn
	closed      bool
}

func (sl *androidSharedListener) attach(s *NetSocket) bool {
	sl.mu.Lock()
	defer sl.mu.Unlock()
	if sl.closed {
		return false
	}
	for _, m := range sl.members {
		if m == s {
			return true
		}
	}
	sl.members = append(sl.members, s)
	return true
}

func (sl *androidSharedListener) detach(s *NetSocket) (TCPListener, []acceptedConn) {
	sl.mu.Lock()
	defer sl.mu.Unlock()
	next := sl.members[:0]
	for _, m := range sl.members {
		if m != s {
			next = append(next, m)
		}
	}
	sl.members = next
	if len(sl.members) > 0 || sl.closed {
		return nil, nil
	}
	sl.closed = true
	ln := sl.ln
	sl.ln = nil
	q := sl.acceptQueue
	sl.acceptQueue = nil
	return ln, q
}

func (sl *androidSharedListener) pendingCount() int {
	if sl == nil {
		return 0
	}
	sl.mu.Lock()
	n := len(sl.acceptQueue)
	sl.mu.Unlock()
	return n
}

func (sl *androidSharedListener) popAccept() (acceptedConn, bool) {
	if sl == nil {
		return acceptedConn{}, false
	}
	sl.mu.Lock()
	defer sl.mu.Unlock()
	if len(sl.acceptQueue) == 0 {
		return acceptedConn{}, false
	}
	ac := sl.acceptQueue[0]
	sl.acceptQueue = sl.acceptQueue[1:]
	return ac, true
}

type NetSocket struct {
	mu             sync.Mutex
	domain         int
	sockType       int // sockStream or sockDgram
	nonBlock       bool
	connecting     bool
	connected      bool
	listening      bool
	sharedLn       *androidSharedListener
	reuseAddr      bool
	reusePort      bool
	v6Only         bool
	connectErr     int32
	boundIP4       uint32
	boundIP6       [16]byte
	peerHost       string
	peerPort       int
	peerIP         uint32
	peerIP6        [16]byte
	localPort      int
	closed         bool
	eof            bool
	udpPeerSynthIP map[int]uint32

	readGen  uint64
	writeGen uint64

	// TCP state
	tcpConn     NetConn
	rxBuf       []byte
	tcpListener TCPListener

	// UDP state
	udpConn  UDPConn
	rxDgrams []UDPPacket
}

func (s *NetSocket) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.readGen++
	s.writeGen++
	tc := s.tcpConn
	s.tcpConn = nil
	sl := s.sharedLn
	s.sharedLn = nil
	tl := s.tcpListener
	s.tcpListener = nil
	uc := s.udpConn
	s.udpConn = nil
	s.mu.Unlock()
	var queued []acceptedConn
	if sl != nil {
		tl, queued = sl.detach(s)
	}
	if tc != nil {
		_ = tc.Close()
	}
	if tl != nil {
		_ = tl.Close()
	}
	if uc != nil {
		_ = uc.Close()
	}
	for _, ac := range queued {
		if ac.conn != nil {
			_ = ac.conn.Close()
		}
	}
}

func (s *NetSocket) readable() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sockType == sockStream {
		if s.listening {
			return s.sharedLn.pendingCount() > 0 || s.closed
		}
		return len(s.rxBuf) > 0 || s.eof || s.closed || s.connectErr != 0
	}
	return len(s.rxDgrams) > 0 || s.closed
}

func (s *NetSocket) writable() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sockType == sockStream {
		return s.connected || s.connectErr != 0 || s.closed
	}
	return !s.closed
}

func isAndroidLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || h == "::1" || h == "0.0.0.0" {
		return true
	}
	if ip := net.ParseIP(strings.Trim(h, "[]")); ip != nil {
		return ip.IsLoopback() || ip.IsUnspecified()
	}
	return false
}

func (r *Runtime) isSyntheticDNSIPv4(ip uint32) bool {
	if ip == 0 {
		return false
	}
	r.dnsMu.Lock()
	_, ok := r.dnsIPHost[ip]
	r.dnsMu.Unlock()
	return ok || (ip&0xfffe0000) == 0xc6120000
}

func (r *Runtime) recordUDPSynthTargetLocked(s *NetSocket, port int, ipU32 uint32) {
	if port <= 0 || ipU32 == 0 {
		return
	}
	if s.udpPeerSynthIP == nil {
		s.udpPeerSynthIP = make(map[int]uint32, 4)
	}
	if !r.isSyntheticDNSIPv4(ipU32) {
		s.udpPeerSynthIP[port] = androidAmbiguousUDPSynth
		return
	}
	if prev, exists := s.udpPeerSynthIP[port]; exists && prev != ipU32 {
		s.udpPeerSynthIP[port] = androidAmbiguousUDPSynth
		return
	}
	s.udpPeerSynthIP[port] = ipU32
}

func (r *Runtime) resolveUDPFromIPv4(s *NetSocket, host string, port int) uint32 {
	h := strings.TrimSpace(host)
	if h == "" || h == "localhost" {
		return 0x7f000001
	}
	if parsed := net.ParseIP(strings.Trim(h, "[]")); parsed != nil {
		if v4 := parsed.To4(); v4 != nil {
			ip4 := binary.BigEndian.Uint32(v4)
			if !parsed.IsLoopback() && !r.isSyntheticDNSIPv4(ip4) && s != nil {
				s.mu.Lock()
				synth := s.udpPeerSynthIP[port]
				s.mu.Unlock()
				if synth != 0 && synth != androidAmbiguousUDPSynth {
					return synth
				}
			}
			return ip4
		}
		if parsed.IsLoopback() {
			return 0x7f000001
		}
	}
	return r.hostToSyntheticIP(h)
}

func (r *Runtime) allocEphemeralPort() int {
	r.fdMu.Lock()
	socks := make([]*NetSocket, 0, len(r.fds))
	for _, f := range r.fds {
		if f != nil && f.Sock != nil {
			socks = append(socks, f.Sock)
		}
	}
	r.fdMu.Unlock()

	used := make(map[int]struct{}, len(socks))
	for _, sock := range socks {
		sock.mu.Lock()
		if !sock.closed && sock.localPort > 0 {
			used[sock.localPort] = struct{}{}
		}
		sock.mu.Unlock()
	}

	r.fdMu.Lock()
	defer r.fdMu.Unlock()
	if r.nextEphPort < 49152 || r.nextEphPort >= 65530 {
		r.nextEphPort = 49152
	}
	for tries := 0; tries < 16384; tries++ {
		if r.nextEphPort >= 65530 {
			r.nextEphPort = 49152
		}
		cand := r.nextEphPort
		r.nextEphPort++
		if _, busy := used[cand]; !busy {
			return cand
		}
	}
	return 52000
}

func syncAndroidUDPLocalPort(s *NetSocket, uc UDPConn) {
	if s == nil || uc == nil {
		return
	}
	if porter, ok := uc.(UDPLocalPorter); ok {
		if lp := porter.LocalPort(); lp > 0 {
			s.localPort = lp
		}
	}
}

func (r *Runtime) hostToSyntheticIP(host string) uint32 {
	h := strings.TrimSpace(host)
	if h == "" || h == "localhost" {
		return 0x7f000001
	}
	if ip := net.ParseIP(strings.Trim(h, "[]")); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			return binary.BigEndian.Uint32(ip4)
		}
		if ip.IsLoopback() {
			return 0x7f000001
		}
	}
	r.dnsMu.Lock()
	defer r.dnsMu.Unlock()
	if ip, ok := r.dnsHostIP[h]; ok {
		return ip
	}
	ip := r.nextDynIP
	if ip == 0 {
		ip = 0xc6120001
	}
	r.nextDynIP = ip + 1
	r.dnsHostIP[h] = ip
	r.dnsIPHost[ip] = h
	return ip
}

func (r *Runtime) ipToHost(ip uint32) string {
	if ip == 0 || (ip>>24) == 127 {
		return "127.0.0.1"
	}
	r.dnsMu.Lock()
	if h, ok := r.dnsIPHost[ip]; ok {
		r.dnsMu.Unlock()
		return h
	}
	r.dnsMu.Unlock()
	return fmt.Sprintf("%d.%d.%d.%d", byte(ip>>24), byte(ip>>16), byte(ip>>8), byte(ip))
}

func (r *Runtime) parseSockaddrFull(addrPtr uint64, addrLen uint32) (fam int, host string, port int, ipU32 uint32, ip6 [16]byte, ok bool) {
	if addrPtr == 0 || addrLen < 8 {
		return 0, "", 0, 0, ip6, false
	}
	fam = int(r.Mem.Read16(addrPtr))
	switch fam {
	case afInet:
		if addrLen < 8 {
			return 0, "", 0, 0, ip6, false
		}
		pBE := r.Mem.Read16(addrPtr + 2)
		port = int((pBE>>8)&0xff | (pBE&0xff)<<8)
		b := r.Mem.ReadBytes(addrPtr+4, 4)
		if len(b) < 4 {
			return 0, "", 0, 0, ip6, false
		}
		ipU32 = binary.BigEndian.Uint32(b)
		host = r.ipToHost(ipU32)
		return afInet, host, port, ipU32, ip6, true
	case afInet6:
		if addrLen < 24 {
			return 0, "", 0, 0, ip6, false
		}
		pBE := r.Mem.Read16(addrPtr + 2)
		port = int((pBE>>8)&0xff | (pBE&0xff)<<8)
		b := r.Mem.ReadBytes(addrPtr+8, 16)
		if len(b) < 16 {
			return 0, "", 0, 0, ip6, false
		}
		copy(ip6[:], b)
		ip := net.IP(b)
		if ip.IsLoopback() || ip.IsUnspecified() {
			return afInet6, "127.0.0.1", port, 0x7f000001, ip6, true
		}
		if ip4 := ip.To4(); ip4 != nil {
			ipU32 = binary.BigEndian.Uint32(ip4)
			host = r.ipToHost(ipU32)
			return afInet6, host, port, ipU32, ip6, true
		}
		return afInet6, ip.String(), port, 0, ip6, true
	}
	return 0, "", 0, 0, ip6, false
}

func (r *Runtime) parseSockaddr(addrPtr uint64, addrLen uint32) (host string, port int, ipU32 uint32, ok bool) {
	_, host, port, ipU32, _, ok = r.parseSockaddrFull(addrPtr, addrLen)
	return host, port, ipU32, ok
}

func (r *Runtime) writeSockaddrIn(addrPtr, addrLenPtr uint64, ipU32 uint32, port int) {
	if addrPtr == 0 {
		return
	}
	var buf [16]byte
	binary.LittleEndian.PutUint16(buf[0:], afInet)
	binary.BigEndian.PutUint16(buf[2:], uint16(port))
	binary.BigEndian.PutUint32(buf[4:], ipU32)
	maxLen := uint32(16)
	if addrLenPtr != 0 {
		if n := r.Mem.Read32(addrLenPtr); n < maxLen {
			maxLen = n
		}
		r.Mem.Write32(addrLenPtr, 16)
	}
	_ = r.Mem.WriteBytes(addrPtr, buf[:maxLen])
}

func (r *Runtime) writeSockaddrIn6(addrPtr, addrLenPtr uint64, ip6 [16]byte, port int) {
	if addrPtr == 0 {
		return
	}
	var buf [28]byte
	binary.LittleEndian.PutUint16(buf[0:], afInet6)
	binary.BigEndian.PutUint16(buf[2:], uint16(port))
	copy(buf[8:24], ip6[:])
	maxLen := uint32(28)
	if addrLenPtr != 0 {
		if n := r.Mem.Read32(addrLenPtr); n < maxLen {
			maxLen = n
		}
		r.Mem.Write32(addrLenPtr, 28)
	}
	_ = r.Mem.WriteBytes(addrPtr, buf[:maxLen])
}

func (r *Runtime) writeFromSockaddr(s *NetSocket, addrPtr, addrLenPtr uint64, host string, port int) {
	if addrPtr == 0 || host == "" {
		return
	}
	if s != nil && s.domain == afInet6 {
		var ip6 [16]byte
		if parsed := net.ParseIP(strings.Trim(host, "[]")); parsed != nil && parsed.To4() == nil && len(parsed.To16()) == 16 {
			copy(ip6[:], parsed.To16())
			r.writeSockaddrIn6(addrPtr, addrLenPtr, ip6, port)
			return
		}
		ip4 := r.resolveUDPFromIPv4(s, host, port)
		if ip4 == 0x7f000001 {
			ip6[15] = 1
		} else {
			ip6[10] = 0xff
			ip6[11] = 0xff
			binary.BigEndian.PutUint32(ip6[12:16], ip4)
		}
		r.writeSockaddrIn6(addrPtr, addrLenPtr, ip6, port)
		return
	}
	ip4 := r.resolveUDPFromIPv4(s, host, port)
	r.writeSockaddrIn(addrPtr, addrLenPtr, ip4, port)
}

func (r *Runtime) ensureUDPConn(s *NetSocket) error {
	s.mu.Lock()
	if s.udpConn != nil {
		syncAndroidUDPLocalPort(s, s.udpConn)
		s.mu.Unlock()
		return nil
	}
	dialer := r.NetDialer
	lport := s.localPort
	s.mu.Unlock()
	if dialer == nil {
		return fmt.Errorf("no network dialer configured")
	}
	uc, err := dialer.OpenUDP(lport)
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = uc.Close()
		return fmt.Errorf("socket closed")
	}
	if s.udpConn != nil {
		syncAndroidUDPLocalPort(s, s.udpConn)
		s.mu.Unlock()
		_ = uc.Close()
		return nil
	}
	s.udpConn = uc
	syncAndroidUDPLocalPort(s, uc)
	if s.localPort == 0 {
		s.mu.Unlock()
		ep := r.allocEphemeralPort()
		s.mu.Lock()
		if s.localPort == 0 {
			s.localPort = ep
		}
	}
	s.mu.Unlock()

	go func() {
		for {
			pkt, err := uc.RecvFrom()
			if err != nil {
				s.mu.Lock()
				s.closed = true
				s.readGen++
				s.writeGen++
				s.mu.Unlock()
				r.signalIO()
				return
			}
			s.mu.Lock()
			if len(s.rxDgrams) < 512 {
				s.rxDgrams = append(s.rxDgrams, pkt)
				s.readGen++
			}
			s.mu.Unlock()
			r.signalIO()
		}
	}()
	return nil
}

func (r *Runtime) startTCPConnect(s *NetSocket, host string, port int, ipU32 uint32) error {
	dialer := r.NetDialer
	if dialer == nil {
		s.mu.Lock()
		s.connecting = false
		s.connectErr = errECONNREFUSED
		s.readGen++
		s.writeGen++
		s.mu.Unlock()
		r.signalIO()
		return fmt.Errorf("no network dialer")
	}
	r.log("[net/tcp] Dial %s:%d", host, port)
	var (
		conn NetConn
		err  error
	)
	if r.VM != nil {
		r.VM.YieldGIL(func() { conn, err = dialer.DialTCP(host, port) })
	} else {
		conn, err = dialer.DialTCP(host, port)
	}
	if err != nil {
		r.log("[net/tcp] Dial %s:%d failed: %v", host, port, err)
		s.mu.Lock()
		s.connecting = false
		s.connectErr = errECONNREFUSED
		s.readGen++
		s.writeGen++
		s.mu.Unlock()
		r.signalIO()
		return err
	}
	r.log("[net/tcp] Connected %s:%d", host, port)
	s.mu.Lock()
	if s.closed {
		s.connecting = false
		s.connectErr = errEBADF
		s.mu.Unlock()
		_ = conn.Close()
		return net.ErrClosed
	}
	s.tcpConn = conn
	s.peerHost = host
	s.peerPort = port
	s.peerIP = ipU32
	s.connecting = false
	s.connected = true
	s.connectErr = 0
	s.writeGen++
	s.mu.Unlock()
	r.signalIO()
	r.startTCPReader(s, conn)
	return nil
}

func (r *Runtime) startTCPReader(s *NetSocket, conn NetConn) {
	// Background TCP reader goroutine feeding rxBuf and waking epoll/poll/recv
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := conn.Read(buf)
			if n > 0 {
				chunk := make([]byte, n)
				copy(chunk, buf[:n])
				s.mu.Lock()
				s.rxBuf = append(s.rxBuf, chunk...)
				s.readGen++
				s.mu.Unlock()
				r.signalIO()
			}
			if err != nil {
				s.mu.Lock()
				s.eof = true
				s.readGen++
				s.writeGen++
				s.mu.Unlock()
				r.signalIO()
				return
			}
		}
	}()
}

func (r *Runtime) findReusableTCPListener(s *NetSocket, port int) *androidSharedListener {
	if port <= 0 {
		return nil
	}
	s.mu.Lock()
	sReusePort := s.reusePort
	sDomain := s.domain
	s.mu.Unlock()

	r.fdMu.Lock()
	cands := make([]*NetSocket, 0, len(r.fds))
	for _, f := range r.fds {
		if f != nil && f.Sock != nil && f.Sock != s {
			cands = append(cands, f.Sock)
		}
	}
	r.fdMu.Unlock()

	for _, other := range cands {
		other.mu.Lock()
		sl := other.sharedLn
		ok := !other.closed && other.listening && other.localPort == port && sl != nil &&
			((sReusePort && other.reusePort) || sDomain != other.domain)
		other.mu.Unlock()
		if ok && sl.attach(s) {
			return sl
		}
	}
	return nil
}

func (r *Runtime) initBionicNet() {
	r.regSym("socket", func(cpu *arm64.CPU) error {
		domain := int(int32(cpu.X[0]))
		rawType := int(int32(cpu.X[1]))
		sockType := rawType & 0xff
		nonBlk := (rawType & sockNonBlk) != 0
		if domain != afInet && domain != afInet6 {
			r.setErrno(cpu, errEAFNOSUPPORT)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		if sockType != sockStream && sockType != sockDgram {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		kind := "sock_tcp"
		wgen := uint64(0)
		if sockType == sockDgram {
			kind = "sock_udp"
			wgen = 1
		}
		flags := 0
		if nonBlk {
			flags |= sockNonBlk
		}
		s := &NetSocket{domain: domain, sockType: sockType, nonBlock: nonBlk, writeGen: wgen}
		fd := r.allocFD(&VFSFile{Path: kind, Kind: kind, Flags: flags, Sock: s})
		cpu.X[0] = uint64(int64(fd))
		return nil
	})

	r.regSym("connect", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		f := r.getFD(fd)
		if f == nil || f.Sock == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		_, host, port, ipU32, ip6, ok := r.parseSockaddrFull(cpu.X[1], uint32(cpu.X[2]))
		if !ok || port <= 0 {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		s := f.Sock
		if s.sockType == sockDgram {
			s.mu.Lock()
			s.peerHost = host
			s.peerPort = port
			s.peerIP = ipU32
			s.peerIP6 = ip6
			r.recordUDPSynthTargetLocked(s, port, ipU32)
			s.connected = true
			s.writeGen++
			s.mu.Unlock()
			if err := r.ensureUDPConn(s); err != nil {
				r.setErrno(cpu, errECONNREFUSED)
				cpu.X[0] = ^uint64(0)
				return nil
			}
			cpu.X[0] = 0
			return nil
		}
		// TCP
		s.mu.Lock()
		nonBlk := s.nonBlock
		s.connecting = true
		s.peerHost = host
		s.peerPort = port
		s.peerIP = ipU32
		s.peerIP6 = ip6
		s.mu.Unlock()
		if nonBlk {
			go func() { _ = r.startTCPConnect(s, host, port, ipU32) }()
			r.setErrno(cpu, errEINPROGRESS)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		if err := r.startTCPConnect(s, host, port, ipU32); err != nil {
			if errors.Is(err, net.ErrClosed) {
				r.setErrno(cpu, errEBADF)
			} else {
				r.setErrno(cpu, errECONNREFUSED)
			}
			cpu.X[0] = ^uint64(0)
			return nil
		}
		cpu.X[0] = 0
		return nil
	})

	r.regSym("bind", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		f := r.getFD(fd)
		if f == nil || f.Sock == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		fam, _, port, ip4, ip6, ok := r.parseSockaddrFull(cpu.X[1], uint32(cpu.X[2]))
		if !ok {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		s := f.Sock
		s.mu.Lock()
		if fam == afInet6 {
			s.boundIP6 = ip6
		} else {
			s.boundIP4 = ip4
		}
		s.localPort = port
		isUDP := s.sockType == sockDgram
		s.mu.Unlock()
		if isUDP {
			if err := r.ensureUDPConn(s); err != nil {
				r.setErrno(cpu, errEADDRINUSE)
				cpu.X[0] = ^uint64(0)
				return nil
			}
		} else if port == 0 {
			// When NetDialer implements LoopbackListener, keep localPort == 0 until listen()
			// (or getsockname -> ListenTCP(0)) so the OS/LoopbackBus assigns a guaranteed-free port.
			if _, hasLL := r.NetDialer.(LoopbackListener); !hasLL {
				ep := r.allocEphemeralPort()
				s.mu.Lock()
				if s.localPort == 0 {
					s.localPort = ep
				}
				s.mu.Unlock()
			}
		}
		cpu.X[0] = 0
		return nil
	})

	r.regSym("listen", func(cpu *arm64.CPU) error {
		f := r.getFD(int32(cpu.X[0]))
		if f == nil || f.Sock == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		s := f.Sock
		s.mu.Lock()
		port := s.localPort
		already := s.listening
		s.mu.Unlock()
		if already {
			cpu.X[0] = 0
			return nil
		}
		if sl := r.findReusableTCPListener(s, port); sl != nil {
			s.mu.Lock()
			if s.closed {
				s.mu.Unlock()
				tl, queued := sl.detach(s)
				if tl != nil {
					_ = tl.Close()
				}
				for _, ac := range queued {
					if ac.conn != nil {
						_ = ac.conn.Close()
					}
				}
				r.setErrno(cpu, errEBADF)
				cpu.X[0] = ^uint64(0)
				return nil
			}
			s.sharedLn = sl
			s.localPort = sl.port
			s.listening = true
			s.mu.Unlock()
			cpu.X[0] = 0
			return nil
		}
		if ll, ok := r.NetDialer.(LoopbackListener); ok {
			ln, err := ll.ListenTCP(port)
			if err != nil {
				r.setErrno(cpu, errEADDRINUSE)
				cpu.X[0] = ^uint64(0)
				return nil
			}
			sl := &androidSharedListener{
				ln:      ln,
				port:    ln.Port(),
				members: []*NetSocket{s},
			}
			s.mu.Lock()
			if s.closed {
				s.mu.Unlock()
				_ = ln.Close()
				r.setErrno(cpu, errEBADF)
				cpu.X[0] = ^uint64(0)
				return nil
			}
			s.sharedLn = sl
			s.localPort = ln.Port()
			s.listening = true
			s.mu.Unlock()
			go func(shared *androidSharedListener, l TCPListener) {
				for {
					c, h, p, err := l.Accept()
					if err != nil {
						return
					}
					shared.mu.Lock()
					if shared.closed || len(shared.members) == 0 {
						shared.mu.Unlock()
						_ = c.Close()
						return
					}
					if len(shared.acceptQueue) >= maxAndroidAcceptQueue {
						shared.mu.Unlock()
						_ = c.Close()
						continue
					}
					shared.acceptQueue = append(shared.acceptQueue, acceptedConn{conn: c, host: h, port: p})
					members := append([]*NetSocket(nil), shared.members...)
					shared.mu.Unlock()
					for _, m := range members {
						m.mu.Lock()
						if !m.closed {
							m.readGen++
						}
						m.mu.Unlock()
					}
					r.signalIO()
				}
			}(sl, ln)
		} else {
			if port == 0 {
				port = r.allocEphemeralPort()
			}
			sl := &androidSharedListener{
				port:    port,
				members: []*NetSocket{s},
			}
			s.mu.Lock()
			s.sharedLn = sl
			s.localPort = port
			s.listening = true
			s.mu.Unlock()
		}
		cpu.X[0] = 0
		return nil
	})

	doAccept := func(cpu *arm64.CPU, flags uint32) error {
		f := r.getFD(int32(cpu.X[0]))
		if f == nil || f.Sock == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		f.Sock.mu.Lock()
		sl := f.Sock.sharedLn
		dom := f.Sock.domain
		f.Sock.mu.Unlock()
		ac, ok := sl.popAccept()
		if !ok {
			r.setErrno(cpu, errEAGAIN)
			cpu.X[0] = ^uint64(0)
			return nil
		}

		csock := &NetSocket{
			domain:    dom,
			sockType:  sockStream,
			nonBlock:  (flags & sockNonBlk) != 0,
			connected: true,
			peerHost:  ac.host,
			peerPort:  ac.port,
			peerIP:    r.hostToSyntheticIP(ac.host),
			tcpConn:   ac.conn,
			writeGen:  1,
		}
		r.startTCPReader(csock, ac.conn)
		cfd := r.allocFD(&VFSFile{Kind: "sock_tcp", Sock: csock})
		if cpu.X[1] != 0 && cpu.X[2] != 0 {
			r.writeFromSockaddr(csock, cpu.X[1], cpu.X[2], ac.host, ac.port)
		}
		cpu.X[0] = uint64(cfd)
		return nil
	}
	r.regSym("accept", func(cpu *arm64.CPU) error { return doAccept(cpu, 0) })
	r.regSym("accept4", func(cpu *arm64.CPU) error { return doAccept(cpu, uint32(cpu.X[3])) })

	sockSendBytes := func(cpu *arm64.CPU, fd int32, data []byte, dstAddr uint64, dstLen uint32) uint64 {
		f := r.getFD(fd)
		if f == nil || f.Sock == nil {
			r.setErrno(cpu, errEBADF)
			return ^uint64(0)
		}
		s := f.Sock
		if s.sockType == sockStream {
			s.mu.Lock()
			conn := s.tcpConn
			cerr := s.connectErr
			connecting := s.connecting
			s.mu.Unlock()
			if cerr != 0 {
				r.setErrno(cpu, cerr)
				return ^uint64(0)
			}
			if conn == nil {
				if connecting {
					r.setErrno(cpu, errEAGAIN)
				} else {
					r.setErrno(cpu, errENOTCONN)
				}
				return ^uint64(0)
			}
			if len(data) == 0 {
				return 0
			}
			w, err := conn.Write(data)
			if err != nil {
				r.setErrno(cpu, errEIO)
				return ^uint64(0)
			}
			return uint64(w)
		}
		// UDP
		if err := r.ensureUDPConn(s); err != nil {
			r.setErrno(cpu, errEHOSTUNREACH)
			return ^uint64(0)
		}
		var host string
		var port int
		if dstAddr != 0 && dstLen >= 8 {
			var ip4 uint32
			var ok bool
			host, port, ip4, ok = r.parseSockaddr(dstAddr, dstLen)
			if ok {
				s.mu.Lock()
				r.recordUDPSynthTargetLocked(s, port, ip4)
				s.mu.Unlock()
			}
		} else {
			s.mu.Lock()
			host, port = s.peerHost, s.peerPort
			s.mu.Unlock()
		}
		if host == "" || port <= 0 {
			r.setErrno(cpu, errEINVAL)
			return ^uint64(0)
		}
		s.mu.Lock()
		uc := s.udpConn
		s.mu.Unlock()
		if uc == nil {
			r.setErrno(cpu, errEBADF)
			return ^uint64(0)
		}
		w, err := uc.SendTo(data, host, port)
		if err != nil {
			r.setErrno(cpu, errEIO)
			return ^uint64(0)
		}
		return uint64(w)
	}

	sockSend := func(cpu *arm64.CPU, fd int32, bufPtr, n uint64, dstAddr uint64, dstLen uint32) uint64 {
		var data []byte
		if n > 0 {
			sl, ok := r.Mem.Slice(bufPtr, n)
			if !ok {
				r.setErrno(cpu, errEFAULT)
				return ^uint64(0)
			}
			data = make([]byte, len(sl))
			copy(data, sl)
		}
		return sockSendBytes(cpu, fd, data, dstAddr, dstLen)
	}

	sockRecvBytes := func(cpu *arm64.CPU, fd int32, maxBytes int, flags int32, srcAddr, srcLenPtr uint64) ([]byte, bool, uint64) {
		f := r.getFD(fd)
		if f == nil || f.Sock == nil {
			r.setErrno(cpu, errEBADF)
			return nil, false, ^uint64(0)
		}
		if maxBytes <= 0 {
			return nil, true, 0
		}
		s := f.Sock
		const msgDontWait = 0x40
		for {
			s.mu.Lock()
			nonBlk := s.nonBlock || (flags&msgDontWait) != 0
			if s.sockType == sockStream {
				if len(s.rxBuf) > 0 {
					k := len(s.rxBuf)
					if k > maxBytes {
						k = maxBytes
					}
					out := append([]byte(nil), s.rxBuf[:k]...)
					s.rxBuf = s.rxBuf[k:]
					s.mu.Unlock()
					return out, true, uint64(k)
				}
				if s.eof || s.closed {
					s.mu.Unlock()
					return nil, true, 0
				}
				if s.connectErr != 0 {
					cerr := s.connectErr
					s.mu.Unlock()
					r.setErrno(cpu, cerr)
					return nil, false, ^uint64(0)
				}
			} else {
				if len(s.rxDgrams) > 0 {
					pkt := s.rxDgrams[0]
					s.rxDgrams = s.rxDgrams[1:]
					s.mu.Unlock()
					k := len(pkt.Data)
					if k > maxBytes {
						k = maxBytes
					}
					out := append([]byte(nil), pkt.Data[:k]...)
					if srcAddr != 0 {
						r.writeFromSockaddr(s, srcAddr, srcLenPtr, pkt.Host, pkt.Port)
					}
					return out, true, uint64(k)
				}
				if s.closed {
					s.mu.Unlock()
					return nil, true, 0
				}
			}
			if nonBlk {
				s.mu.Unlock()
				r.setErrno(cpu, errEAGAIN)
				return nil, false, ^uint64(0)
			}
			ch := r.ioNotifyCh()
			s.mu.Unlock()
			select {
			case <-ch:
			case <-r.closedCh:
				return nil, true, 0
			}
		}
	}

	sockRecv := func(cpu *arm64.CPU, fd int32, bufPtr, n uint64, flags int32, srcAddr, srcLenPtr uint64) uint64 {
		if n > maxLinuxIOVBytes {
			n = maxLinuxIOVBytes
		}
		out, ok, rc := sockRecvBytes(cpu, fd, int(n), flags, srcAddr, srcLenPtr)
		if !ok {
			return rc
		}
		if len(out) > 0 {
			_ = r.Mem.WriteBytes(bufPtr, out)
		}
		return uint64(len(out))
	}

	r.regSym("send", func(cpu *arm64.CPU) error {
		cpu.X[0] = sockSend(cpu, int32(cpu.X[0]), cpu.X[1], cpu.X[2], 0, 0)
		return nil
	})
	r.regSym("sendto", func(cpu *arm64.CPU) error {
		cpu.X[0] = sockSend(cpu, int32(cpu.X[0]), cpu.X[1], cpu.X[2], cpu.X[4], uint32(cpu.X[5]))
		return nil
	})
	r.regSym("sendmsg", func(cpu *arm64.CPU) error {
		// Linux AArch64 struct msghdr (56 bytes):
		// 0: msg_name(u64), 8: msg_namelen(u32,+4 pad), 16: msg_iov(u64), 24: msg_iovlen(u64),
		// 32: msg_control(u64), 40: msg_controllen(u64), 48: msg_flags(i32)
		fd := int32(cpu.X[0])
		msgPtr := cpu.X[1]
		if msgPtr == 0 {
			r.setErrno(cpu, errEFAULT)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		msgName := r.Mem.Read64(msgPtr + 0)
		msgNameLen := r.Mem.Read32(msgPtr + 8)
		iovPtr := r.Mem.Read64(msgPtr + 16)
		iovLen := r.Mem.Read64(msgPtr + 24)
		if iovLen > maxLinuxIOVCount {
			r.setErrno(cpu, errEMSGSIZE)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		if iovLen > 0 && iovPtr == 0 {
			r.setErrno(cpu, errEFAULT)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		if msgName != 0 && msgNameLen > 0 {
			if _, _, _, ok := r.parseSockaddr(msgName, msgNameLen); !ok {
				r.setErrno(cpu, errEINVAL)
				cpu.X[0] = ^uint64(0)
				return nil
			}
		}
		var combined []byte
		for i := uint64(0); i < iovLen; i++ {
			base := r.Mem.Read64(iovPtr + i*16)
			ln := r.Mem.Read64(iovPtr + i*16 + 8)
			if ln == 0 {
				continue
			}
			if base == 0 {
				r.setErrno(cpu, errEFAULT)
				cpu.X[0] = ^uint64(0)
				return nil
			}
			if ln > maxLinuxIOVBytes || uint64(len(combined))+ln > maxLinuxIOVBytes {
				r.setErrno(cpu, errEMSGSIZE)
				cpu.X[0] = ^uint64(0)
				return nil
			}
			sl, ok := r.Mem.Slice(base, ln)
			if !ok {
				r.setErrno(cpu, errEFAULT)
				cpu.X[0] = ^uint64(0)
				return nil
			}
			combined = append(combined, sl...)
		}
		cpu.X[0] = sockSendBytes(cpu, fd, combined, msgName, msgNameLen)
		return nil
	})
	r.regSym("recv", func(cpu *arm64.CPU) error {
		cpu.X[0] = sockRecv(cpu, int32(cpu.X[0]), cpu.X[1], cpu.X[2], int32(cpu.X[3]), 0, 0)
		return nil
	})
	r.regSym("recvfrom", func(cpu *arm64.CPU) error {
		cpu.X[0] = sockRecv(cpu, int32(cpu.X[0]), cpu.X[1], cpu.X[2], int32(cpu.X[3]), cpu.X[4], cpu.X[5])
		return nil
	})
	r.regSym("recvmsg", func(cpu *arm64.CPU) error {
		// Linux AArch64 struct msghdr (56 bytes):
		// 0: msg_name(u64), 8: msg_namelen(u32,+4 pad), 16: msg_iov(u64), 24: msg_iovlen(u64),
		// 32: msg_control(u64), 40: msg_controllen(u64), 48: msg_flags(i32)
		fd := int32(cpu.X[0])
		msgPtr := cpu.X[1]
		flags := int32(cpu.X[2])
		if msgPtr == 0 {
			r.setErrno(cpu, errEFAULT)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		msgName := r.Mem.Read64(msgPtr + 0)
		iovPtr := r.Mem.Read64(msgPtr + 16)
		iovLen := r.Mem.Read64(msgPtr + 24)
		if iovLen > maxLinuxIOVCount {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		if iovLen == 0 {
			cpu.X[0] = 0
			return nil
		}
		if iovPtr == 0 {
			r.setErrno(cpu, errEFAULT)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		totalCap := 0
		for i := uint64(0); i < iovLen; i++ {
			base := r.Mem.Read64(iovPtr + i*16)
			ln := r.Mem.Read64(iovPtr + i*16 + 8)
			if ln == 0 {
				continue
			}
			if base == 0 {
				r.setErrno(cpu, errEFAULT)
				cpu.X[0] = ^uint64(0)
				return nil
			}
			if ln > uint64(maxLinuxIOVBytes-totalCap) {
				totalCap = maxLinuxIOVBytes
				break
			}
			totalCap += int(ln)
		}
		out, ok, rc := sockRecvBytes(cpu, fd, totalCap, flags, msgName, msgPtr+8)
		if !ok {
			cpu.X[0] = rc
			return nil
		}
		rem := out
		for i := uint64(0); i < iovLen && len(rem) > 0; i++ {
			base := r.Mem.Read64(iovPtr + i*16)
			seg := r.Mem.Read64(iovPtr + i*16 + 8)
			if seg == 0 || base == 0 {
				continue
			}
			ln := len(rem)
			if seg < uint64(ln) {
				ln = int(seg)
			}
			_ = r.Mem.WriteBytes(base, rem[:ln])
			rem = rem[ln:]
		}
		r.Mem.Write64(msgPtr+40, 0) // msg_controllen = 0
		r.Mem.Write32(msgPtr+48, 0) // msg_flags = 0
		cpu.X[0] = uint64(len(out))
		return nil
	})

	r.regSym("setsockopt", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		level := int32(cpu.X[1])
		optname := int32(cpu.X[2])
		optval := cpu.X[3]
		optlen := uint32(cpu.X[4])
		f := r.getFD(fd)
		if f == nil || f.Sock == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		flag := false
		if optval != 0 && optlen > 0 {
			if optlen >= 4 {
				flag = r.Mem.Read32(optval) != 0
			} else {
				flag = r.Mem.Read8(optval) != 0
			}
		}
		f.Sock.mu.Lock()
		switch {
		case level == linuxSOLSocket && optname == linuxSOReuseAddr:
			f.Sock.reuseAddr = flag
		case level == linuxSOLSocket && optname == linuxSOReusePort:
			f.Sock.reusePort = flag
		case level == linuxIPProtoIPv6 && optname == linuxIPv6V6Only:
			f.Sock.v6Only = flag
		}
		f.Sock.mu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("getsockopt", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		level := int32(cpu.X[1])
		optname := int32(cpu.X[2])
		optval := cpu.X[3]
		optlen := cpu.X[4]
		f := r.getFD(fd)
		if f == nil || f.Sock == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		var ev uint32
		f.Sock.mu.Lock()
		switch {
		case level == linuxSOLSocket && optname == linuxSOError:
			ev = uint32(f.Sock.connectErr)
			f.Sock.connectErr = 0
		case level == linuxSOLSocket && optname == linuxSOType:
			ev = uint32(f.Sock.sockType)
		case level == linuxSOLSocket && optname == linuxSOReuseAddr && f.Sock.reuseAddr:
			ev = 1
		case level == linuxSOLSocket && optname == linuxSOReusePort && f.Sock.reusePort:
			ev = 1
		case level == linuxIPProtoIPv6 && optname == linuxIPv6V6Only && f.Sock.v6Only:
			ev = 1
		}
		f.Sock.mu.Unlock()
		if optval != 0 {
			r.Mem.Write32(optval, ev)
		}
		if optlen != 0 {
			r.Mem.Write32(optlen, 4)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("getsockname", func(cpu *arm64.CPU) error {
		f := r.getFD(int32(cpu.X[0]))
		if f == nil || f.Sock == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		s := f.Sock
		s.mu.Lock()
		syncAndroidUDPLocalPort(s, s.udpConn)
		port := s.localPort
		dom := s.domain
		conn := s.connected
		b4 := s.boundIP4
		b6 := s.boundIP6
		pHost := s.peerHost
		pIP4 := s.peerIP
		pIP6 := s.peerIP6
		s.mu.Unlock()
		if port <= 0 {
			port = r.allocEphemeralPort()
			s.mu.Lock()
			if s.localPort <= 0 {
				s.localPort = port
			} else {
				port = s.localPort
			}
			s.mu.Unlock()
		}
		if dom == afInet6 {
			ip6 := b6
			if ip6 == ([16]byte{}) && conn {
				isV4Mapped := pIP6 == ([16]byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, pIP6[12], pIP6[13], pIP6[14], pIP6[15]}) && (pIP6[10] == 0xff && pIP6[11] == 0xff)
				isLoop := pIP4 == 0x7f000001 || (pIP4>>24) == 127 || isAndroidLoopbackHost(pHost) || net.IP(pIP6[:]).IsLoopback()
				if isV4Mapped {
					ip6[10], ip6[11] = 0xff, 0xff
					if isLoop {
						binary.BigEndian.PutUint32(ip6[12:16], 0x7f000001)
					} else {
						binary.BigEndian.PutUint32(ip6[12:16], androidVirtualIPv4)
					}
				} else if isLoop {
					ip6[15] = 1 // ::1
				} else {
					ip6[0] = 0xfd
					ip6[13] = 0x01
					ip6[15] = 0x6c // fd00::1:6c (matches getifaddrs wlan0)
				}
			}
			r.writeSockaddrIn6(cpu.X[1], cpu.X[2], ip6, port)
			cpu.X[0] = 0
			return nil
		}
		ip4 := b4
		if ip4 == 0 && conn {
			if pIP4 == 0x7f000001 || (pIP4>>24) == 127 || isAndroidLoopbackHost(pHost) {
				ip4 = 0x7f000001
			} else {
				ip4 = androidVirtualIPv4 // 10.0.2.15 (wlan0)
			}
		}
		r.writeSockaddrIn(cpu.X[1], cpu.X[2], ip4, port)
		cpu.X[0] = 0
		return nil
	})
	r.regSym("getpeername", func(cpu *arm64.CPU) error {
		f := r.getFD(int32(cpu.X[0]))
		if f == nil || f.Sock == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		s := f.Sock
		s.mu.Lock()
		ok := s.connected
		dom := s.domain
		ip, ip6, port := s.peerIP, s.peerIP6, s.peerPort
		s.mu.Unlock()
		if !ok {
			r.setErrno(cpu, errENOTCONN)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		if dom == afInet6 {
			if ip6 == ([16]byte{}) && ip != 0 {
				ip6[10] = 0xff
				ip6[11] = 0xff
				binary.BigEndian.PutUint32(ip6[12:16], ip)
			}
			r.writeSockaddrIn6(cpu.X[1], cpu.X[2], ip6, port)
			cpu.X[0] = 0
			return nil
		}
		r.writeSockaddrIn(cpu.X[1], cpu.X[2], ip, port)
		cpu.X[0] = 0
		return nil
	})
	r.regSym("shutdown", func(cpu *arm64.CPU) error {
		if f := r.getFD(int32(cpu.X[0])); f != nil && f.Sock != nil {
			f.Sock.Close()
			r.signalIO()
		}
		cpu.X[0] = 0
		return nil
	})

	// DNS resolution: getaddrinfo / freeaddrinfo / gai_strerror
	r.regSym("getaddrinfo", func(cpu *arm64.CPU) error {
		node := r.Mem.ReadCString(cpu.X[0])
		service := r.Mem.ReadCString(cpu.X[1])
		hintsPtr := cpu.X[2]
		resOut := cpu.X[3]
		if node == "" {
			node = "127.0.0.1"
		}
		port := 0
		if service != "" {
			if p, err := strconv.Atoi(service); err == nil {
				port = p
			} else {
				switch strings.ToLower(service) {
				case "ssh":
					port = 22
				case "http":
					port = 80
				case "https":
					port = 443
				case "dns", "domain":
					port = 53
				}
			}
		}
		sockType := sockStream
		if hintsPtr != 0 {
			if st := int(int32(r.Mem.Read32(hintsPtr + 8))); st != 0 {
				sockType = st
			}
		}
		ipU32 := r.hostToSyntheticIP(node)
		// Return a single owned allocation: addrinfo, sockaddr_in, canonical name.
		// This keeps freeaddrinfo independent of mutable guest pointers.
		if resOut == 0 {
			cpu.X[0] = 4 // EAI_FAIL
			return nil
		}
		ai := r.Mem.Calloc(1, 64+uint64(len(node))+1)
		if ai == 0 {
			cpu.X[0] = 6 // EAI_MEMORY
			return nil
		}
		sa := ai + 48
		r.Mem.Write16(sa+0, afInet)
		r.Mem.Write16(sa+2, uint16((port>>8)&0xff|(port&0xff)<<8))
		r.Mem.Write8(sa+4, byte(ipU32>>24))
		r.Mem.Write8(sa+5, byte(ipU32>>16))
		r.Mem.Write8(sa+6, byte(ipU32>>8))
		r.Mem.Write8(sa+7, byte(ipU32))

		r.Mem.Write32(ai+0, 0)                // ai_flags
		r.Mem.Write32(ai+4, afInet)           // ai_family
		r.Mem.Write32(ai+8, uint32(sockType)) // ai_socktype
		r.Mem.Write32(ai+12, 0)               // ai_protocol
		r.Mem.Write32(ai+16, 16)              // ai_addrlen
		_ = r.Mem.WriteBytes(ai+64, []byte(node))
		r.Mem.Write64(ai+24, ai+64)
		r.Mem.Write64(ai+32, sa)
		r.Mem.Write64(ai+40, 0)

		r.Mem.Write64(resOut, ai)
		cpu.X[0] = 0
		return nil
	})
	r.regLeaf("freeaddrinfo", func(cpu *arm64.CPU) error { r.Mem.Free(cpu.X[0]); return nil })
	r.regSym("gai_strerror", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.Mem.AllocCString("address resolution error")
		return nil
	})
	r.regSym("getifaddrs", func(cpu *arm64.CPU) error {
		outPtr := cpu.X[0]
		if outPtr == 0 {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		// Contiguous 512-byte allocation holding 4 LP64 struct ifaddrs (56B each = 224B),
		// 6 struct sockaddr_in (16B each = 96B), 5 struct sockaddr_in6 (28B each = 140B), and names.
		base := r.Mem.Calloc(1, 512)
		if base == 0 {
			r.setErrno(cpu, errENOMEM)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		if0, if1, if2, if3 := base+0, base+56, base+112, base+168
		saLoAddr, saLoMask, saLoDst := base+224, base+240, base+256
		saWlAddr, saWlMask, saWlDst := base+272, base+288, base+304
		saLo6Addr, saLo6Mask, saLo6Dst := base+320, base+352, base+384
		saWl6Addr, saWl6Mask := base+416, base+448
		nameLo, nameWl := base+480, base+488
		_ = r.Mem.WriteBytes(nameLo, []byte("lo\x00"))
		_ = r.Mem.WriteBytes(nameWl, []byte("wlan0\x00"))
		r.writeSockaddrIn(saLoAddr, 0, 0x7f000001, 0)         // 127.0.0.1
		r.writeSockaddrIn(saLoMask, 0, 0xff000000, 0)         // 255.0.0.0
		r.writeSockaddrIn(saLoDst, 0, 0x7f000001, 0)          // 127.0.0.1
		r.writeSockaddrIn(saWlAddr, 0, androidVirtualIPv4, 0) // 192.168.1.108
		r.writeSockaddrIn(saWlMask, 0, 0xffffff00, 0)         // 255.255.255.0
		r.writeSockaddrIn(saWlDst, 0, (androidVirtualIPv4&0xffffff00)|0xff, 0)

		var lo6, mask128, wl6, mask64 [16]byte
		lo6[15] = 1
		for i := range mask128 {
			mask128[i] = 0xff
		}
		wl6[0], wl6[13], wl6[15] = 0xfd, 0x01, 0x6c // fd00::1:6c
		for i := 0; i < 8; i++ {
			mask64[i] = 0xff
		}
		r.writeSockaddrIn6(saLo6Addr, 0, lo6, 0)
		r.writeSockaddrIn6(saLo6Mask, 0, mask128, 0)
		r.writeSockaddrIn6(saLo6Dst, 0, lo6, 0)
		r.writeSockaddrIn6(saWl6Addr, 0, wl6, 0)
		r.writeSockaddrIn6(saWl6Mask, 0, mask64, 0)

		// ifaddrs[0]: lo AF_INET
		r.Mem.Write64(if0+0, if1)
		r.Mem.Write64(if0+8, nameLo)
		r.Mem.Write32(if0+16, 0x49)
		r.Mem.Write64(if0+24, saLoAddr)
		r.Mem.Write64(if0+32, saLoMask)
		r.Mem.Write64(if0+40, saLoDst)

		// ifaddrs[1]: wlan0 AF_INET
		r.Mem.Write64(if1+0, if2)
		r.Mem.Write64(if1+8, nameWl)
		r.Mem.Write32(if1+16, 0x1043)
		r.Mem.Write64(if1+24, saWlAddr)
		r.Mem.Write64(if1+32, saWlMask)
		r.Mem.Write64(if1+40, saWlDst)

		// ifaddrs[2]: lo AF_INET6 (::1)
		r.Mem.Write64(if2+0, if3)
		r.Mem.Write64(if2+8, nameLo)
		r.Mem.Write32(if2+16, 0x49)
		r.Mem.Write64(if2+24, saLo6Addr)
		r.Mem.Write64(if2+32, saLo6Mask)
		r.Mem.Write64(if2+40, saLo6Dst)

		// ifaddrs[3]: wlan0 AF_INET6 (fd00::1:6c)
		r.Mem.Write64(if3+0, 0)
		r.Mem.Write64(if3+8, nameWl)
		r.Mem.Write32(if3+16, 0x1043)
		r.Mem.Write64(if3+24, saWl6Addr)
		r.Mem.Write64(if3+32, saWl6Mask)
		r.Mem.Write64(if3+40, 0)

		r.Mem.Write64(outPtr, if0)
		cpu.X[0] = 0
		return nil
	})
	r.regLeaf("freeifaddrs", func(cpu *arm64.CPU) error {
		if cpu.X[0] != 0 {
			r.Mem.Free(cpu.X[0])
		}
		return nil
	})
	r.regSym("if_nametoindex", func(cpu *arm64.CPU) error {
		switch r.Mem.ReadCString(cpu.X[0]) {
		case "lo":
			cpu.X[0] = 1
		case "wlan0":
			cpu.X[0] = 2
		default:
			r.setErrno(cpu, errENXIO)
			cpu.X[0] = 0
		}
		return nil
	})
}
