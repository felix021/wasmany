package frameworks

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"net"
	"path"
	"strconv"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/felix021/wasmany/pkg/ios/objc"
	"github.com/felix021/wasmany/pkg/netbus"
)

const (
	darwinAFUnspec = 0
	darwinAFUnix   = 1
	darwinAFInet   = 2
	darwinAFInet6  = 30

	darwinSockStream = 1
	darwinSockDgram  = 2

	darwinONonBlock = 0x0004

	darwinENOENT       = 2
	darwinEINTR        = 4
	darwinENXIO        = 6
	darwinEBADF        = 9
	darwinEACCES       = 13
	darwinEEXIST       = 17
	darwinEINVAL       = 22
	darwinEPIPE        = 32
	darwinEAGAIN       = 35
	darwinEINPROGRESS  = 36
	darwinEALREADY     = 37
	darwinENOTSOCK     = 38
	darwinEMSGSIZE     = 40
	darwinEAFNOSUPPORT = 47
	darwinEADDRINUSE   = 48
	darwinENETUNREACH  = 51
	darwinECONNRESET   = 54
	darwinEISCONN      = 56
	darwinENOTCONN     = 57
	darwinETIMEDOUT    = 60
	darwinECONNREFUSED = 61

	darwinSOLSocket   = 0xffff
	darwinSOReuseAddr = 0x0004
	darwinSOReusePort = 0x0200
	darwinSOError     = 0x1007
	darwinSOType      = 0x1008
	darwinIPProtoIPv6 = 41
	darwinIPv6V6Only  = 27

	darwinVirtualIPv4 uint32 = 0xC0A8016C // 192.168.1.108 (en0, matches hwsim.DefaultConfig().Device.WifiIP)
	darwinFIONBIO   = 0x8004667e
	darwinFIONREAD  = 0x4004667f

	darwinEvfiltRead  = -1
	darwinEvfiltWrite = -2
	darwinEvfiltVnode = -4
	darwinEvfiltProc  = -5
	darwinEvfiltSig   = -6
	darwinEvfiltTimer = -7
	darwinEvfiltUser  = -10

	darwinEvAdd     = 0x0001
	darwinEvDelete  = 0x0002
	darwinEvEnable  = 0x0004
	darwinEvDisable = 0x0008
	darwinEvOneshot = 0x0010
	darwinEvClear   = 0x0020
	darwinEvReceipt = 0x0040
	darwinEvError   = 0x4000
	darwinEvEOF     = 0x8000

	darwinNoteTrigger  = 0x01000000
	darwinNoteSeconds  = 0x00000001
	darwinNoteUSeconds = 0x00000002
	darwinNoteNSeconds = 0x00000004
	darwinNoteAbsolute = 0x00000008
)

type darwinPipe struct {
	mu      sync.Mutex
	buf     []byte
	closed  bool
	readGen uint64
}

type darwinFD struct {
	kind     string // "stdin", "stdout", "stderr", "pipe-r", "pipe-w", "file", "dir", "socket", "kqueue"
	refs     int
	pipe     *darwinPipe
	path     string
	unlinked *[]byte
	pos      int64
	flags    int32
	sock     *darwinSocket
	kq       *darwinKqueue
}

func (f *darwinFD) retain() {
	if f == nil {
		return
	}
	if f.refs <= 0 {
		f.refs = 2
	} else {
		f.refs++
	}
}

func (f *darwinFD) release() bool {
	if f == nil {
		return false
	}
	if f.refs <= 1 {
		f.refs = 0
		return true
	}
	f.refs--
	return false
}

type darwinMmapSpan struct {
	start uint64
	end   uint64
}

type darwinMmapAlloc struct {
	rawBase uint64
	end     uint64
	spans   []darwinMmapSpan
}

type darwinAccepted struct {
	conn netbus.NetConn
	host string
	port int
}

const darwinAmbiguousUDPSynth uint32 = ^uint32(0)

type darwinSharedListener struct {
	mu          sync.Mutex
	ln          netbus.TCPListener
	port        int
	members     []*darwinSocket
	acceptQueue []darwinAccepted
	closed      bool
}

func (sl *darwinSharedListener) attach(s *darwinSocket) bool {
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

func (sl *darwinSharedListener) detach(s *darwinSocket) (netbus.TCPListener, []darwinAccepted) {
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

func (sl *darwinSharedListener) pendingCount() int {
	if sl == nil {
		return 0
	}
	sl.mu.Lock()
	n := len(sl.acceptQueue)
	sl.mu.Unlock()
	return n
}

func (sl *darwinSharedListener) popAccept() (darwinAccepted, bool) {
	if sl == nil {
		return darwinAccepted{}, false
	}
	sl.mu.Lock()
	defer sl.mu.Unlock()
	if len(sl.acceptQueue) == 0 {
		return darwinAccepted{}, false
	}
	ac := sl.acceptQueue[0]
	sl.acceptQueue = sl.acceptQueue[1:]
	return ac, true
}

type darwinSocket struct {
	mu             sync.Mutex
	domain         int
	sockType       int
	nonBlock       bool
	connecting     bool
	connected      bool
	listening      bool
	sharedLn       *darwinSharedListener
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

	tcpConn     netbus.NetConn
	rxBuf       []byte
	tcpListener netbus.TCPListener

	udpConn  netbus.UDPConn
	rxDgrams []netbus.UDPPacket
}

func isDarwinSyntheticIPv4(ip uint32) bool {
	return (ip & 0xfffe0000) == 0xc6120000
}

func (s *darwinSocket) recordUDPSynthTargetLocked(port int, ip4 uint32) {
	if port <= 0 || ip4 == 0 {
		return
	}
	if s.udpPeerSynthIP == nil {
		s.udpPeerSynthIP = make(map[int]uint32, 4)
	}
	if !isDarwinSyntheticIPv4(ip4) {
		s.udpPeerSynthIP[port] = darwinAmbiguousUDPSynth
		return
	}
	if prev, exists := s.udpPeerSynthIP[port]; exists && prev != ip4 {
		s.udpPeerSynthIP[port] = darwinAmbiguousUDPSynth
		return
	}
	s.udpPeerSynthIP[port] = ip4
}

func (e *Env) resolveUDPFromIPv4(s *darwinSocket, host string, port int) uint32 {
	h := strings.TrimSpace(host)
	if h == "" {
		return 0x7f000001
	}
	if parsed := net.ParseIP(strings.Trim(h, "[]")); parsed != nil {
		if v4 := parsed.To4(); v4 != nil {
			ip4 := binary.BigEndian.Uint32(v4)
			if s != nil && !parsed.IsLoopback() && !isDarwinSyntheticIPv4(ip4) {
				s.mu.Lock()
				synth := s.udpPeerSynthIP[port]
				s.mu.Unlock()
				if synth != 0 && synth != darwinAmbiguousUDPSynth {
					return synth
				}
			}
			return ip4
		}
	}
	return e.hostToIPv4(h)
}

func (s *darwinSocket) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.readGen++
	s.writeGen++
	tc := s.tcpConn
	sl := s.sharedLn
	s.sharedLn = nil
	tl := s.tcpListener
	s.tcpListener = nil
	uc := s.udpConn
	s.udpConn = nil
	s.rxBuf = nil
	s.rxDgrams = nil
	s.mu.Unlock()
	var queued []darwinAccepted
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

// CloseNetworking closes all open BSD sockets and listeners owned by the iOS Env.
func (e *Env) CloseNetworking() {
	if e == nil {
		return
	}
	e.posixMu.Lock()
	var socks []*darwinSocket
	for _, ent := range e.posixFDs {
		if ent != nil && ent.sock != nil {
			socks = append(socks, ent.sock)
		}
	}
	e.posixMu.Unlock()
	for _, s := range socks {
		s.Close()
	}
}

type kqKey struct {
	ident  uint64
	filter int16
}

type kqReg struct {
	ident     uint64
	filter    int16
	flags     uint16
	fflags    uint32
	data      int64
	udata     uint64
	disabled  bool
	oneshot   bool
	clear     bool
	triggered bool
	lastGen   uint64
	nextFire  time.Time
	period    time.Duration
}

type darwinKqueue struct {
	mu   sync.Mutex
	regs map[kqKey]*kqReg
}

func (e *Env) initPosixState() {
	e.posixMu.Lock()
	defer e.posixMu.Unlock()
	if e.posixFDs == nil {
		e.posixFDs = map[int32]*darwinFD{
			0: {kind: "stdin", refs: 1},
			1: {kind: "stdout", refs: 1},
			2: {kind: "stderr", refs: 1},
		}
		e.nextPosixFD = 3
	}
	if e.dnsHostIP == nil {
		e.dnsHostIP = make(map[string]uint32)
		e.dnsIPHost = make(map[uint32]string)
		e.nextSynthIP = 0xC6120001 // 198.18.0.1/15 benchmark/synthetic range
	}
	if e.nextEphPort < 49152 {
		e.nextEphPort = 49152
	}
	if e.NetDialer == nil {
		e.NetDialer = netbus.NewDefaultDialer("")
	}
}

func (e *Env) allocPosixFDFromLocked(minFD int32, ent *darwinFD) int32 {
	if ent != nil && ent.refs <= 0 {
		ent.refs = 1
	}
	fd := minFD
	if fd < 0 {
		fd = 0
	}
	for e.posixFDs[fd] != nil {
		fd++
	}
	e.posixFDs[fd] = ent
	for e.posixFDs[e.nextPosixFD] != nil {
		e.nextPosixFD++
	}
	return fd
}

func (e *Env) allocPosixFDLocked(ent *darwinFD) int32 {
	fd := e.allocPosixFDFromLocked(e.nextPosixFD, ent)
	if fd >= e.nextPosixFD {
		e.nextPosixFD = fd + 1
	}
	return fd
}

func (e *Env) allocPosixFD(ent *darwinFD) int32 {
	e.posixMu.Lock()
	defer e.posixMu.Unlock()
	return e.allocPosixFDLocked(ent)
}

func (e *Env) getPosixFD(fd int32) *darwinFD {
	e.posixMu.Lock()
	defer e.posixMu.Unlock()
	return e.posixFDs[fd]
}

func (e *Env) setDarwinErrno(code uint32) {
	if e.errnoAddr != 0 && e.RT != nil {
		e.RT.Mem.Write32(e.errnoAddr, code)
	}
}

func (e *Env) hostToIPv4(host string) uint32 {
	h := strings.TrimSpace(host)
	if h == "" || h == "localhost" {
		return 0x7f000001
	}
	if ip := net.ParseIP(h); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			return binary.BigEndian.Uint32(ip4)
		}
		if ip.IsLoopback() {
			return 0x7f000001
		}
	}
	e.dnsMu.Lock()
	defer e.dnsMu.Unlock()
	if ip, ok := e.dnsHostIP[h]; ok {
		return ip
	}
	ip := e.nextSynthIP
	e.nextSynthIP++
	e.dnsHostIP[h] = ip
	e.dnsIPHost[ip] = h
	return ip
}

func (e *Env) ipv4ToHost(ip uint32) string {
	if ip == 0 || (ip>>24) == 127 {
		return "127.0.0.1"
	}
	e.dnsMu.Lock()
	h, ok := e.dnsIPHost[ip]
	e.dnsMu.Unlock()
	if ok {
		return h
	}
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], ip)
	return net.IP(b[:]).String()
}

func (e *Env) allocEphemeralPort() int {
	e.posixMu.Lock()
	socks := make([]*darwinSocket, 0, len(e.posixFDs))
	for _, ent := range e.posixFDs {
		if ent != nil && ent.sock != nil {
			socks = append(socks, ent.sock)
		}
	}
	e.posixMu.Unlock()

	used := make(map[int]struct{}, len(socks))
	for _, sock := range socks {
		sock.mu.Lock()
		if !sock.closed && sock.localPort > 0 {
			used[sock.localPort] = struct{}{}
		}
		sock.mu.Unlock()
	}

	e.posixMu.Lock()
	defer e.posixMu.Unlock()
	for tries := 0; tries < 16384; tries++ {
		if e.nextEphPort < 49152 || e.nextEphPort >= 65530 {
			e.nextEphPort = 49152
		}
		cand := e.nextEphPort
		e.nextEphPort++
		if _, busy := used[cand]; !busy {
			return cand
		}
	}
	return 52000
}

func syncUDPLocalPort(s *darwinSocket, uc netbus.UDPConn) {
	if s == nil || uc == nil {
		return
	}
	if porter, ok := uc.(netbus.UDPLocalPorter); ok {
		if lp := porter.LocalPort(); lp > 0 {
			s.localPort = lp
		}
	}
}

func (e *Env) parseDarwinSockaddrFull(addrPtr uint64, addrLen uint32) (fam int, host string, port int, ip4 uint32, ip6 [16]byte, ok bool) {
	if addrPtr == 0 || addrLen < 4 {
		return 0, "", 0, 0, ip6, false
	}
	m := e.RT.Mem
	fam = int(m.Read8(addrPtr + 1))
	if fam == 0 {
		fam = int(m.Read8(addrPtr))
	}
	switch fam {
	case darwinAFInet:
		if addrLen < 8 {
			return 0, "", 0, 0, ip6, false
		}
		b := m.ReadBytes(addrPtr+2, 6)
		if len(b) < 6 {
			return 0, "", 0, 0, ip6, false
		}
		port = int(binary.BigEndian.Uint16(b[0:2]))
		ip4 = binary.BigEndian.Uint32(b[2:6])
		host = e.ipv4ToHost(ip4)
		return darwinAFInet, host, port, ip4, ip6, true
	case darwinAFInet6:
		if addrLen < 24 {
			return 0, "", 0, 0, ip6, false
		}
		pb := m.ReadBytes(addrPtr+2, 2)
		ip6Raw := m.ReadBytes(addrPtr+8, 16)
		if len(pb) < 2 || len(ip6Raw) < 16 {
			return 0, "", 0, 0, ip6, false
		}
		port = int(binary.BigEndian.Uint16(pb))
		copy(ip6[:], ip6Raw)
		parsed6 := net.IP(ip6Raw)
		if parsed6.IsLoopback() || parsed6.IsUnspecified() {
			return darwinAFInet6, "127.0.0.1", port, 0x7f000001, ip6, true
		}
		if v4 := parsed6.To4(); v4 != nil {
			ip4 = binary.BigEndian.Uint32(v4)
			return darwinAFInet6, e.ipv4ToHost(ip4), port, ip4, ip6, true
		}
		return darwinAFInet6, parsed6.String(), port, 0, ip6, true
	}
	return 0, "", 0, 0, ip6, false
}

func (e *Env) parseDarwinSockaddr(addrPtr uint64, addrLen uint32) (host string, port int, ip4 uint32, ok bool) {
	_, host, port, ip4, _, ok = e.parseDarwinSockaddrFull(addrPtr, addrLen)
	return host, port, ip4, ok
}

func (e *Env) writeDarwinSockaddrIn(addrPtr, lenPtr uint64, ip4 uint32, port int) {
	if addrPtr == 0 {
		return
	}
	maxLen := uint32(16)
	if lenPtr != 0 {
		maxLen = e.RT.Mem.Read32(lenPtr)
		e.RT.Mem.Write32(lenPtr, 16)
	}
	var raw [16]byte
	raw[0] = 16 // sin_len
	raw[1] = darwinAFInet
	binary.BigEndian.PutUint16(raw[2:4], uint16(port))
	binary.BigEndian.PutUint32(raw[4:8], ip4)
	n := int(maxLen)
	if n > 16 {
		n = 16
	}
	if n > 0 {
		_ = e.RT.Mem.WriteBytes(addrPtr, raw[:n])
	}
}

func (e *Env) writeDarwinSockaddrIn6(addrPtr, lenPtr uint64, ip6 [16]byte, port int) {
	if addrPtr == 0 {
		return
	}
	maxLen := uint32(28)
	if lenPtr != 0 {
		maxLen = e.RT.Mem.Read32(lenPtr)
		e.RT.Mem.Write32(lenPtr, 28)
	}
	var raw [28]byte
	raw[0] = 28 // sin6_len
	raw[1] = darwinAFInet6
	binary.BigEndian.PutUint16(raw[2:4], uint16(port))
	copy(raw[8:24], ip6[:])
	n := int(maxLen)
	if n > 28 {
		n = 28
	}
	if n > 0 {
		_ = e.RT.Mem.WriteBytes(addrPtr, raw[:n])
	}
}

func (e *Env) writeDarwinFromAddr(s *darwinSocket, addrPtr, lenPtr uint64, host string, port int) {
	if addrPtr == 0 || host == "" {
		return
	}
	if s != nil && s.domain == darwinAFInet6 {
		var ip6 [16]byte
		if parsed := net.ParseIP(strings.Trim(host, "[]")); parsed != nil && parsed.To4() == nil && len(parsed.To16()) == 16 {
			copy(ip6[:], parsed.To16())
			e.writeDarwinSockaddrIn6(addrPtr, lenPtr, ip6, port)
			return
		}
		ip4 := e.resolveUDPFromIPv4(s, host, port)
		if ip4 == 0x7f000001 {
			ip6[15] = 1
		} else {
			ip6[10] = 0xff
			ip6[11] = 0xff
			binary.BigEndian.PutUint32(ip6[12:16], ip4)
		}
		e.writeDarwinSockaddrIn6(addrPtr, lenPtr, ip6, port)
		return
	}
	ip4 := e.resolveUDPFromIPv4(s, host, port)
	e.writeDarwinSockaddrIn(addrPtr, lenPtr, ip4, port)
}

const (
	darwinMaxTCPRxBuf    = 4 << 20
	darwinMaxAcceptQueue = 128
	darwinMaxIOVCount    = 1024
	darwinMaxIOVBytes    = 8 << 20
)

func (e *Env) startTCPRxPump(s *darwinSocket, c netbus.NetConn) {
	atomic.AddInt32(&e.activeNetOps, 1)
	go func() {
		defer atomic.AddInt32(&e.activeNetOps, -1)
		buf := make([]byte, 32*1024)
		for {
			n, err := c.Read(buf)
			if n > 0 {
				chunk := append([]byte(nil), buf[:n]...)
				s.mu.Lock()
				if s.closed {
					s.mu.Unlock()
					_ = c.Close()
					return
				}
				if len(s.rxBuf)+len(chunk) <= darwinMaxTCPRxBuf {
					s.rxBuf = append(s.rxBuf, chunk...)
				} else if len(s.rxBuf) < darwinMaxTCPRxBuf {
					s.rxBuf = append(s.rxBuf, chunk[:darwinMaxTCPRxBuf-len(s.rxBuf)]...)
				}
				s.readGen++
				s.mu.Unlock()
				if e.WakeWorkers != nil {
					e.WakeWorkers(1, true)
				}
			}
			if err != nil {
				s.mu.Lock()
				s.eof = true
				s.readGen++
				s.writeGen++
				s.mu.Unlock()
				if e.WakeWorkers != nil {
					e.WakeWorkers(1, true)
				}
				return
			}
		}
	}()
}

func (e *Env) startUDPRxPump(s *darwinSocket, uc netbus.UDPConn) {
	atomic.AddInt32(&e.activeNetOps, 1)
	go func() {
		defer atomic.AddInt32(&e.activeNetOps, -1)
		for {
			pkt, err := uc.RecvFrom()
			if err != nil {
				s.mu.Lock()
				s.eof = true
				s.readGen++
				s.mu.Unlock()
				if e.WakeWorkers != nil {
					e.WakeWorkers(1, true)
				}
				return
			}
			s.mu.Lock()
			if len(s.rxDgrams) < 512 {
				s.rxDgrams = append(s.rxDgrams, pkt)
				s.readGen++
			}
			s.mu.Unlock()
			if e.WakeWorkers != nil {
				e.WakeWorkers(1, true)
			}
		}
	}()
}

func (e *Env) socketRead(s *darwinSocket, maxCount int, nonBlockFD bool) (data []byte, fromHost string, fromPort int, errno uint32, eof bool) {
	s.mu.Lock()
	nb := s.nonBlock || nonBlockFD
	if s.sockType == darwinSockDgram {
		if len(s.rxDgrams) > 0 {
			pkt := s.rxDgrams[0]
			s.rxDgrams = s.rxDgrams[1:]
			n := len(pkt.Data)
			if n > maxCount {
				n = maxCount
			}
			out := append([]byte(nil), pkt.Data[:n]...)
			s.mu.Unlock()
			return out, pkt.Host, pkt.Port, 0, false
		}
		closed := s.closed || s.eof
		s.mu.Unlock()
		if closed {
			return nil, "", 0, 0, true
		}
		if nb {
			return nil, "", 0, darwinEAGAIN, false
		}
		// Short cooperative wait so WebSocket UDP messages can arrive
		for i := 0; i < 20; i++ {
			time.Sleep(2 * time.Millisecond)
			s.mu.Lock()
			if len(s.rxDgrams) > 0 {
				pkt := s.rxDgrams[0]
				s.rxDgrams = s.rxDgrams[1:]
				n := len(pkt.Data)
				if n > maxCount {
					n = maxCount
				}
				out := append([]byte(nil), pkt.Data[:n]...)
				s.mu.Unlock()
				return out, pkt.Host, pkt.Port, 0, false
			}
			s.mu.Unlock()
		}
		return nil, "", 0, darwinEAGAIN, false
	}

	// Stream TCP
	takeTCP := func() ([]byte, uint32, bool, bool) {
		if len(s.rxBuf) > 0 {
			n := len(s.rxBuf)
			if n > maxCount {
				n = maxCount
			}
			out := append([]byte(nil), s.rxBuf[:n]...)
			s.rxBuf = s.rxBuf[n:]
			return out, 0, false, true
		}
		if s.connectErr != 0 {
			return nil, uint32(s.connectErr), false, true
		}
		if s.eof || s.closed {
			return nil, 0, true, true
		}
		if !s.connected && !s.connecting {
			return nil, darwinENOTCONN, false, true
		}
		return nil, 0, false, false
	}

	if out, errCode, isEOF, done := takeTCP(); done {
		ph, pp := s.peerHost, s.peerPort
		s.mu.Unlock()
		return out, ph, pp, errCode, isEOF
	}
	s.mu.Unlock()
	if nb {
		return nil, "", 0, darwinEAGAIN, false
	}
	for i := 0; i < 200; i++ {
		time.Sleep(2 * time.Millisecond)
		s.mu.Lock()
		if out, errCode, isEOF, done := takeTCP(); done {
			ph, pp := s.peerHost, s.peerPort
			s.mu.Unlock()
			return out, ph, pp, errCode, isEOF
		}
		s.mu.Unlock()
	}
	return nil, "", 0, darwinEAGAIN, false
}

func (e *Env) socketWrite(s *darwinSocket, payload []byte, dstHost string, dstPort int) (int, uint32) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return 0, darwinEPIPE
	}
	if s.sockType == darwinSockDgram {
		if dstHost == "" {
			dstHost = s.peerHost
			dstPort = s.peerPort
		}
		uc := s.udpConn
		localPort := s.localPort
		s.mu.Unlock()
		if dstHost == "" || dstPort <= 0 {
			return 0, darwinENOTCONN
		}
		if uc == nil {
			var err error
			uc, err = e.NetDialer.OpenUDP(localPort)
			if err != nil {
				return 0, darwinENETUNREACH
			}
			s.mu.Lock()
			if s.closed {
				s.mu.Unlock()
				_ = uc.Close()
				return 0, darwinEPIPE
			}
			if s.udpConn == nil {
				s.udpConn = uc
				syncUDPLocalPort(s, uc)
				s.mu.Unlock()
				e.startUDPRxPump(s, uc)
			} else {
				 existing := s.udpConn
				s.mu.Unlock()
				_ = uc.Close()
				uc = existing
			}
		}
		n, err := uc.SendTo(payload, dstHost, dstPort)
		if err != nil {
			return 0, darwinENETUNREACH
		}
		return n, 0
	}

	if s.connectErr != 0 {
		ce := uint32(s.connectErr)
		s.mu.Unlock()
		return 0, ce
	}
	if s.connecting {
		nb := s.nonBlock
		s.mu.Unlock()
		if nb {
			return 0, darwinEAGAIN
		}
		for i := 0; i < 200; i++ {
			time.Sleep(2 * time.Millisecond)
			s.mu.Lock()
			done := !s.connecting
			s.mu.Unlock()
			if done {
				break
			}
		}
		s.mu.Lock()
	}
	if !s.connected || s.tcpConn == nil {
		s.mu.Unlock()
		return 0, darwinENOTCONN
	}
	tc := s.tcpConn
	s.mu.Unlock()
	n, err := tc.Write(payload)
	if err != nil {
		return 0, darwinEPIPE
	}
	s.mu.Lock()
	s.writeGen++
	s.mu.Unlock()
	return n, 0
}

// RegisterBSDNetworking registers full Darwin ARM64 BSD sockets, DNS, kqueue/kevent,
// poll/select, Network.framework path monitors, persistent Security Keychain constants,
// and missing libc/POSIX functions required by Rust/Tokio/mio/rustls/Tauri iOS apps.
func (e *Env) RegisterBSDNetworking(homeDir string) {
	e.initPosixState()
	rt := e.RT

	// -------------------------------------------------------------------------
	// 1. Security.framework Keychain string constants + VFS persistence
	// -------------------------------------------------------------------------
	setNSStrConst := func(sym, val string) {
		p := rt.AllocDataSymbol(sym, 8)
		rt.Mem.Write64(p, rt.MakeNSString(val))
	}
	secConsts := map[string]string{
		"_kSecClass":                                        "class",
		"_kSecClassGenericPassword":                         "genp",
		"_kSecClassInternetPassword":                        "inet",
		"_kSecAttrService":                                  "svce",
		"_kSecAttrAccount":                                  "acct",
		"_kSecAttrAccessGroup":                              "agrp",
		"_kSecAttrLabel":                                    "labl",
		"_kSecAttrServer":                                   "srvr",
		"_kSecAttrGeneric":                                  "gena",
		"_kSecAttrAccessible":                               "pdmn",
		"_kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly": "cku",
		"_kSecReturnData":                                   "r_Data",
		"_kSecReturnAttributes":                             "r_Attributes",
		"_kSecMatchLimit":                                   "m_Limit",
		"_kSecMatchLimitAll":                                "m_LimitAll",
		"_kSecMatchLimitOne":                                "m_LimitOne",
		"_kSecValueData":                                    "v_Data",
		"_NSURLFileSizeKey":                                 "NSURLFileSizeKey",
		"_UIApplicationOpenSettingsURLString":               "app-settings:",
		"_UIImagePickerControllerMediaURL":                  "UIImagePickerControllerMediaURL",
		"_AVMediaTypeVideo":                                 "vide",
		"_kCGImagePropertyOrientation":                      "Orientation",
		"_kCGImagePropertyPixelWidth":                       "PixelWidth",
		"_kCGImagePropertyPixelHeight":                      "PixelHeight",
	}
	for sym, val := range secConsts {
		setNSStrConst(sym, val)
	}
	for _, camSym := range []string{
		"_AVCaptureDeviceTypeBuiltInDualCamera",
		"_AVCaptureDeviceTypeBuiltInDualWideCamera",
		"_AVCaptureDeviceTypeBuiltInTelephotoCamera",
		"_AVCaptureDeviceTypeBuiltInTripleCamera",
		"_AVCaptureDeviceTypeBuiltInTrueDepthCamera",
		"_AVCaptureDeviceTypeBuiltInUltraWideCamera",
		"_AVCaptureDeviceTypeBuiltInWideAngleCamera",
		"_AVMetadataObjectTypeAztecCode",
		"_AVMetadataObjectTypeCode128Code",
		"_AVMetadataObjectTypeCode39Code",
		"_AVMetadataObjectTypeCode93Code",
		"_AVMetadataObjectTypeDataMatrixCode",
		"_AVMetadataObjectTypeEAN13Code",
		"_AVMetadataObjectTypeEAN8Code",
		"_AVMetadataObjectTypeGS1DataBarCode",
		"_AVMetadataObjectTypeGS1DataBarExpandedCode",
		"_AVMetadataObjectTypeGS1DataBarLimitedCode",
		"_AVMetadataObjectTypeInterleaved2of5Code",
		"_AVMetadataObjectTypePDF417Code",
		"_AVMetadataObjectTypeQRCode",
		"_AVMetadataObjectTypeUPCECode",
	} {
		setNSStrConst(camSym, strings.TrimPrefix(camSym, "_"))
	}
	rt.AllocDataSymbol("_OBJC_EHTYPE_id", 32)

	// Persistent VFS Keychain overriding in-memory-only SecItem*
	// Supports post-restore ReloadKeychain() so IndexedDB-restored VFS snapshots
	// hydrate kcItems before guest main() executes.
	type kcEntry struct {
		Class   string `json:"class,omitempty"`
		Service string `json:"svce,omitempty"`
		Account string `json:"acct,omitempty"`
		Server  string `json:"srvr,omitempty"`
		Label   string `json:"labl,omitempty"`
		Group   string `json:"agrp,omitempty"`
		Generic []byte `json:"gena,omitempty"`
		Data    []byte `json:"data,omitempty"`
	}
	keychainPath := homeDir + "/Library/.wasmany_keychain.json"
	kcMu := sync.Mutex{}
	kcItems := map[string]*kcEntry{}
	kcDirty := false
	makeCanonicalKCKey := func(cls, agrp, svc, acct, srvr string) string {
		if cls == "" {
			cls = "genp"
		}
		if cls == "genp" && agrp == "" && srvr == "" {
			return svc + "::" + acct
		}
		return cls + "|" + agrp + "|" + svc + "|" + acct + "|" + srvr
	}
	loadKCLocked := func() {
		if e.VFS == nil {
			return
		}
		raw, ok := e.VFS.ReadFile(keychainPath)
		if !ok || len(raw) == 0 {
			return
		}
		var structured map[string]*kcEntry
		if err := json.Unmarshal(raw, &structured); err == nil && len(structured) > 0 {
			validStructured := true
			for _, v := range structured {
				if v == nil {
					validStructured = false
					break
				}
			}
			if validStructured {
				norm := make(map[string]*kcEntry, len(structured))
				for _, v := range structured {
					if v.Class == "" {
						v.Class = "genp"
					}
					norm[makeCanonicalKCKey(v.Class, v.Group, v.Service, v.Account, v.Server)] = v
				}
				kcItems = norm
				return
			}
		}
		// Backward-compatible unmarshal of legacy map[string][]byte ("svce::acct" -> base64 bytes)
		var legacy map[string][]byte
		if err := json.Unmarshal(raw, &legacy); err == nil {
			next := make(map[string]*kcEntry, len(legacy))
			for k, b := range legacy {
				svc, acct := k, ""
				if idx := strings.Index(k, "::"); idx >= 0 {
					svc, acct = k[:idx], k[idx+2:]
				}
				next[k] = &kcEntry{
					Class:   "genp",
					Service: svc,
					Account: acct,
					Data:    append([]byte(nil), b...),
				}
			}
			kcItems = next
		}
	}
	kcMu.Lock()
	loadKCLocked()
	kcMu.Unlock()
	e.ReloadKeychain = func() {
		kcMu.Lock()
		kcItems = map[string]*kcEntry{}
		kcDirty = false
		loadKCLocked()
		kcMu.Unlock()
	}
	ensureKCSyncedLocked := func() {
		if !kcDirty && len(kcItems) == 0 {
			loadKCLocked()
		}
	}
	saveKCLocked := func() {
		kcDirty = true
		if e.VFS == nil {
			return
		}
		// Persist in legacy-compatible map[string][]byte when all entries are plain genp svce::acct,
		// or structured JSON when extended attributes are present.
		allSimple := true
		for k, it := range kcItems {
			if it == nil || (it.Class != "" && it.Class != "genp") || it.Group != "" || it.Server != "" || it.Label != "" || len(it.Generic) > 0 || k != (it.Service+"::"+it.Account) {
				allSimple = false
				break
			}
		}
		var raw []byte
		var err error
		if allSimple {
			legacy := make(map[string][]byte, len(kcItems))
			for k, it := range kcItems {
				legacy[k] = it.Data
			}
			raw, err = json.Marshal(legacy)
		} else {
			raw, err = json.Marshal(kcItems)
		}
		if err == nil {
			e.VFS.MkdirAll(homeDir + "/Library")
			e.VFS.WriteFile(keychainPath, raw)
		}
	}
	dictLookup := func(dictPtr uint64, key string) uint64 {
		if dictPtr == 0 {
			return 0
		}
		if ho := rt.GetHostObj(dictPtr); ho != nil {
			if d, ok := ho.Data.(*nsDictData); ok && d != nil {
				if v, ok2 := d.Vals[key]; ok2 {
					return v
				}
			}
		}
		return 0
	}
	cfBoolTrue := func(ptr uint64) bool {
		if ptr == 0 {
			return false
		}
		if ho := rt.GetHostObj(ptr); ho != nil {
			switch x := ho.Data.(type) {
			case bool:
				return x
			case int64:
				return x != 0
			case uint64:
				return x != 0
			case float64:
				return x != 0
			case string:
				return x == "1" || strings.EqualFold(x, "true") || strings.EqualFold(x, "yes")
			}
		}
		return true
	}
	extractKCQuery := func(qPtr uint64) (cls, svc, acct, srvr, labl, agrp string, hasCls, hasSvc, hasAcct, hasSrvr, hasLabl, hasAgrp bool) {
		if p := dictLookup(qPtr, "class"); p != 0 {
			cls = rt.GoString(p)
			hasCls = cls != ""
		}
		if p := dictLookup(qPtr, "svce"); p != 0 {
			svc = rt.GoString(p)
			hasSvc = true
		}
		if p := dictLookup(qPtr, "acct"); p != 0 {
			acct = rt.GoString(p)
			hasAcct = true
		}
		if p := dictLookup(qPtr, "srvr"); p != 0 {
			srvr = rt.GoString(p)
			hasSrvr = true
		}
		if p := dictLookup(qPtr, "labl"); p != 0 {
			labl = rt.GoString(p)
			hasLabl = true
		}
		if p := dictLookup(qPtr, "agrp"); p != 0 {
			agrp = rt.GoString(p)
			hasAgrp = true
		}
		return
	}
	matchKCEntry := func(it *kcEntry, cls, svc, acct, srvr, labl, agrp string, hasCls, hasSvc, hasAcct, hasSrvr, hasLabl, hasAgrp bool) bool {
		if it == nil {
			return false
		}
		itCls := it.Class
		if itCls == "" {
			itCls = "genp"
		}
		if hasCls && cls != itCls {
			return false
		}
		if hasSvc && svc != it.Service {
			return false
		}
		if hasAcct && acct != it.Account {
			return false
		}
		if hasSrvr && srvr != it.Server {
			return false
		}
		if hasLabl && labl != it.Label {
			return false
		}
		if hasAgrp && agrp != it.Group {
			return false
		}
		return true
	}
	buildKCResultObj := func(it *kcEntry, wantData, wantAttrs bool) uint64 {
		if wantAttrs {
			m := map[string]uint64{
				"class": rt.MakeNSString(func() string {
					if it.Class != "" {
						return it.Class
					}
					return "genp"
				}()),
			}
			if it.Service != "" {
				m["svce"] = rt.MakeNSString(it.Service)
			}
			if it.Account != "" {
				m["acct"] = rt.MakeNSString(it.Account)
			}
			if it.Server != "" {
				m["srvr"] = rt.MakeNSString(it.Server)
			}
			if it.Label != "" {
				m["labl"] = rt.MakeNSString(it.Label)
			}
			if it.Group != "" {
				m["agrp"] = rt.MakeNSString(it.Group)
			}
			if len(it.Generic) > 0 {
				m["gena"] = e.MakeNSData(it.Generic)
			}
			if wantData {
				m["v_Data"] = e.MakeNSData(it.Data)
			}
			return e.MakeNSDictionary(m)
		}
		return e.MakeNSData(it.Data)
	}
	rt.RegisterSymbol("_SecItemAdd", func(rt *objc.Runtime) {
		q := rt.CPU.X[0]
		outPtr := rt.CPU.X[1]
		cls, svc, acct, srvr, labl, agrp, _, hasSvc, hasAcct, hasSrvr, _, hasAgrp := extractKCQuery(q)
		if cls == "" {
			cls = "genp"
		}
		if !hasSvc && !hasAcct && !hasSrvr && !hasAgrp {
			svc = "default"
		}
		// Canonical primary key excludes mutable attributes such as labl / gena / v_Data.
		k := makeCanonicalKCKey(cls, agrp, svc, acct, srvr)
		vPtr := dictLookup(q, "v_Data")
		genPtr := dictLookup(q, "gena")
		var data, genData []byte
		if vPtr != 0 {
			data = append([]byte(nil), e.ReadNSData(vPtr)...)
		}
		if genPtr != 0 {
			genData = append([]byte(nil), e.ReadNSData(genPtr)...)
		}
		entry := &kcEntry{
			Class:   cls,
			Service: svc,
			Account: acct,
			Server:  srvr,
			Label:   labl,
			Group:   agrp,
			Generic: genData,
			Data:    data,
		}
		kcMu.Lock()
		ensureKCSyncedLocked()
		kcItems[k] = entry
		saveKCLocked()
		kcMu.Unlock()
		if outPtr != 0 {
			wantData := cfBoolTrue(dictLookup(q, "r_Data"))
			wantAttrs := cfBoolTrue(dictLookup(q, "r_Attributes"))
			if wantData || wantAttrs {
				rt.Mem.Write64(outPtr, buildKCResultObj(entry, wantData, wantAttrs))
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_SecItemUpdate", func(rt *objc.Runtime) {
		q := rt.CPU.X[0]
		upd := rt.CPU.X[1]
		cls, svc, acct, srvr, labl, agrp, hasCls, hasSvc, hasAcct, hasSrvr, hasLabl, hasAgrp := extractKCQuery(q)
		kcMu.Lock()
		ensureKCSyncedLocked()
		updated := 0
		type rekeyPair struct {
			oldKey string
			newKey string
			entry  *kcEntry
		}
		var rekeys []rekeyPair
		for oldKey, it := range kcItems {
			if matchKCEntry(it, cls, svc, acct, srvr, labl, agrp, hasCls, hasSvc, hasAcct, hasSrvr, hasLabl, hasAgrp) {
				if vPtr := dictLookup(upd, "v_Data"); vPtr != 0 {
					it.Data = append([]byte(nil), e.ReadNSData(vPtr)...)
				}
				if lPtr := dictLookup(upd, "labl"); lPtr != 0 {
					it.Label = rt.GoString(lPtr)
				}
				if gPtr := dictLookup(upd, "gena"); gPtr != 0 {
					it.Generic = append([]byte(nil), e.ReadNSData(gPtr)...)
				}
				if sPtr := dictLookup(upd, "svce"); sPtr != 0 {
					it.Service = rt.GoString(sPtr)
				}
				if aPtr := dictLookup(upd, "acct"); aPtr != 0 {
					it.Account = rt.GoString(aPtr)
				}
				if srPtr := dictLookup(upd, "srvr"); srPtr != 0 {
					it.Server = rt.GoString(srPtr)
				}
				if agPtr := dictLookup(upd, "agrp"); agPtr != 0 {
					it.Group = rt.GoString(agPtr)
				}
				newKey := makeCanonicalKCKey(it.Class, it.Group, it.Service, it.Account, it.Server)
				if newKey != oldKey {
					rekeys = append(rekeys, rekeyPair{oldKey: oldKey, newKey: newKey, entry: it})
				}
				updated++
			}
		}
		for _, rk := range rekeys {
			delete(kcItems, rk.oldKey)
			kcItems[rk.newKey] = rk.entry
		}
		if updated > 0 {
			saveKCLocked()
			kcMu.Unlock()
			rt.CPU.X[0] = 0
			return
		}
		kcMu.Unlock()
		rt.CPU.X[0] = ^uint64(25299) // errSecItemNotFound (-25300)
	})
	rt.RegisterSymbol("_SecItemCopyMatching", func(rt *objc.Runtime) {
		q := rt.CPU.X[0]
		outPtr := rt.CPU.X[1]
		cls, svc, acct, srvr, labl, agrp, hasCls, hasSvc, hasAcct, hasSrvr, hasLabl, hasAgrp := extractKCQuery(q)
		wantData := cfBoolTrue(dictLookup(q, "r_Data"))
		wantAttrs := cfBoolTrue(dictLookup(q, "r_Attributes"))
		if !wantData && !wantAttrs {
			wantData = true
		}
		limitStr := rt.GoString(dictLookup(q, "m_Limit"))
		matchAll := limitStr == "m_LimitAll"

		kcMu.Lock()
		ensureKCSyncedLocked()
		var matches []*kcEntry
		keys := make([]string, 0, len(kcItems))
		for k := range kcItems {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			it := kcItems[k]
			if matchKCEntry(it, cls, svc, acct, srvr, labl, agrp, hasCls, hasSvc, hasAcct, hasSrvr, hasLabl, hasAgrp) {
				cp := *it
				matches = append(matches, &cp)
				if !matchAll {
					break
				}
			}
		}
		kcMu.Unlock()

		if len(matches) > 0 {
			if outPtr != 0 {
				if matchAll {
					elems := make([]uint64, len(matches))
					for i, m := range matches {
						elems[i] = buildKCResultObj(m, wantData, wantAttrs)
					}
					rt.Mem.Write64(outPtr, e.MakeNSArray(elems))
				} else {
					rt.Mem.Write64(outPtr, buildKCResultObj(matches[0], wantData, wantAttrs))
				}
			}
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = ^uint64(25299) // errSecItemNotFound (-25300)
	})
	rt.RegisterSymbol("_SecItemDelete", func(rt *objc.Runtime) {
		q := rt.CPU.X[0]
		cls, svc, acct, srvr, labl, agrp, hasCls, hasSvc, hasAcct, hasSrvr, hasLabl, hasAgrp := extractKCQuery(q)
		kcMu.Lock()
		ensureKCSyncedLocked()
		deleted := 0
		for k, it := range kcItems {
			if matchKCEntry(it, cls, svc, acct, srvr, labl, agrp, hasCls, hasSvc, hasAcct, hasSrvr, hasLabl, hasAgrp) {
				delete(kcItems, k)
				deleted++
			}
		}
		if deleted > 0 {
			saveKCLocked()
		}
		kcMu.Unlock()
		rt.CPU.X[0] = 0
	})

	// CoreFoundation TypeID checks (used by Rust core-foundation / security-framework!)
	const cfDataTypeID uint64 = 0xCF0010
	rt.RegisterSymbol("_CFDataGetTypeID", func(rt *objc.Runtime) {
		rt.CPU.X[0] = cfDataTypeID
	})
	rt.RegisterSymbol("_CFGetTypeID", func(rt *objc.Runtime) {
		ptr := rt.CPU.X[0]
		if ho := rt.GetHostObj(ptr); ho != nil && ho.Class != nil {
			switch ho.Class.Name {
			case "NSData", "NSMutableData":
				rt.CPU.X[0] = cfDataTypeID
				return
			case "NSString", "NSMutableString":
				rt.CPU.X[0] = 0xCF0011
				return
			case "NSDictionary", "NSMutableDictionary":
				rt.CPU.X[0] = 0xCF0012
				return
			case "NSArray", "NSMutableArray":
				rt.CPU.X[0] = 0xCF0013
				return
			case "NSNumber":
				rt.CPU.X[0] = 0xCF0014
				return
			}
		}
		rt.CPU.X[0] = 0xCF0099
	})
	rt.RegisterSymbol("_CFAbsoluteTimeGetCurrent", func(rt *objc.Runtime) {
		// Seconds since Jan 1 2001 00:00:00 GMT
		rt.CPU.SetD(0, float64(time.Now().UnixNano())/1e9-978307200.0)
	})

	// -------------------------------------------------------------------------
	// 2. Core libc / Rust std / Darwin runtime helpers
	// -------------------------------------------------------------------------
	stderrPtrSym := rt.AllocDataSymbol("___stderrp", 8)
	stderrFILE := rt.Mem.Calloc(1, 128)
	rt.Mem.Write64(stderrPtrSym, stderrFILE)

	envArr := rt.Mem.Calloc(4, 8)
	rt.Mem.Write64(envArr+0, rt.Mem.AllocCString("HOME="+homeDir))
	rt.Mem.Write64(envArr+8, rt.Mem.AllocCString("TMPDIR="+homeDir+"/tmp"))
	rt.Mem.Write64(envArr+16, rt.Mem.AllocCString("RUST_LOG=info"))
	rt.Mem.Write64(envArr+24, 0)
	envPtrHolder := rt.Mem.Calloc(1, 8)
	rt.Mem.Write64(envPtrHolder, envArr)
	rt.RegisterSymbol("__NSGetEnviron", func(rt *objc.Runtime) {
		rt.CPU.X[0] = envPtrHolder
	})
	rt.RegisterSymbol("___isPlatformVersionAtLeast", func(rt *objc.Runtime) {
		x := &rt.CPU.X
		platform := uint32(x[0])
		x[0] = 0
		if platform == 2 && e.iosAtLeast(iosVersion{int64(uint32(x[1])), int64(uint32(x[2])), int64(uint32(x[3]))}) {
			x[0] = 1
		}
	})
	rt.RegisterSymbol("___memcpy_chk", func(rt *objc.Runtime) {
		dst, src, n := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		if n > 0 {
			if b := rt.Mem.ReadBytes(src, n); b != nil {
				_ = rt.Mem.WriteBytes(dst, b)
			}
		}
		rt.CPU.X[0] = dst
	})
	rt.RegisterSymbol("___memset_chk", func(rt *objc.Runtime) {
		dst, ch, n := rt.CPU.X[0], byte(rt.CPU.X[1]), rt.CPU.X[2]
		if sl, ok := rt.Mem.Slice(dst, n); ok {
			for i := range sl {
				sl[i] = ch
			}
		}
		rt.CPU.X[0] = dst
	})
	rt.RegisterSymbol("_strncmp", func(rt *objc.Runtime) {
		p1, p2, n := rt.CPU.X[0], rt.CPU.X[1], int(rt.CPU.X[2])
		for i := 0; i < n; i++ {
			c1 := rt.Mem.Read8(p1 + uint64(i))
			c2 := rt.Mem.Read8(p2 + uint64(i))
			if c1 != c2 {
				rt.CPU.X[0] = uint64(int64(int(c1) - int(c2)))
				return
			}
			if c1 == 0 {
				break
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_bsearch", func(rt *objc.Runtime) {
		key, base, nel, width, cmpFn := rt.CPU.X[0], rt.CPU.X[1], int(rt.CPU.X[2]), rt.CPU.X[3], rt.CPU.X[4]
		if nel <= 0 || width == 0 || cmpFn == 0 {
			rt.CPU.X[0] = 0
			return
		}
		lo, hi := 0, nel-1
		for lo <= hi {
			mid := int(uint(lo+hi) >> 1)
			elem := base + uint64(mid)*width
			res, err := rt.CPU.Call(cmpFn, key, elem)
			if err != nil {
				rt.CPU.X[0] = 0
				return
			}
			c := int32(res)
			if c == 0 {
				rt.CPU.X[0] = elem
				return
			}
			if c < 0 {
				hi = mid - 1
			} else {
				lo = mid + 1
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_vsnprintf", func(rt *objc.Runtime) {
		dst, size, fmtPtr := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		out := rt.Mem.ReadCString(fmtPtr)
		if size > 0 && dst != 0 {
			n := uint64(len(out))
			if n >= size {
				n = size - 1
			}
			_ = rt.Mem.WriteBytes(dst, append([]byte(out[:n]), 0))
		}
		rt.CPU.X[0] = uint64(len(out))
	})
	rt.RegisterSymbol("_fprintf", func(rt *objc.Runtime) {
		fmtStr := rt.Mem.ReadCString(rt.CPU.X[1])
		out := rt.FormatObjCString(fmtStr, rt.CPU.SP)
		if s := strings.TrimSpace(out); s != "" {
			rt.Log("[fprintf] %s", s)
		}
		rt.CPU.X[0] = uint64(len(out))
	})
	rt.RegisterSymbol("_getpid", func(rt *objc.Runtime) { rt.CPU.X[0] = 1000 })
	rt.RegisterSymbol("_sched_yield", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_dispatch_retain", func(rt *objc.Runtime) {})
	rt.RegisterSymbol("_dispatch_release", func(rt *objc.Runtime) {})
	rt.RegisterSymbol("_class_isMetaClass", func(rt *objc.Runtime) {
		clsAddr := rt.CPU.X[0]
		for _, meta := range rt.MetaByClass {
			if meta != nil && meta.Addr == clsAddr {
				rt.CPU.X[0] = 1
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("__dyld_get_image_name", func(rt *objc.Runtime) {
		p := "/var/containers/Bundle/Application/WASMANY/" + e.ExecutableName
		if e.VFS != nil && e.VFS.BundleDir != "" {
			p = e.VFS.BundleDir + "/" + e.ExecutableName
		}
		rt.CPU.X[0] = rt.Mem.AllocCString(p)
	})
	rt.RegisterSymbol("_dlopen", func(rt *objc.Runtime) { rt.CPU.X[0] = 0x70000001 })
	rt.RegisterSymbol("_dlclose", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_dlerror", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })

	nextTLSKey := uint64(0x100)
	var tlsKeyMu sync.Mutex
	rt.RegisterSymbol("_pthread_key_create", func(rt *objc.Runtime) {
		keyPtr := rt.CPU.X[0]
		tlsKeyMu.Lock()
		k := nextTLSKey
		nextTLSKey++
		tlsKeyMu.Unlock()
		if keyPtr != 0 {
			rt.Mem.Write64(keyPtr, k)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_confstr", func(rt *objc.Runtime) {
		buf, size := rt.CPU.X[1], rt.CPU.X[2]
		val := homeDir + "/tmp"
		need := uint64(len(val) + 1)
		if buf != 0 && size > 0 {
			n := uint64(len(val))
			if n >= size {
				n = size - 1
			}
			_ = rt.Mem.WriteBytes(buf, append([]byte(val[:n]), 0))
		}
		rt.CPU.X[0] = need
	})
	rt.RegisterSymbol("_chdir", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_readlink", func(rt *objc.Runtime) {
		e.setDarwinErrno(darwinENOENT)
		rt.CPU.X[0] = ^uint64(0)
	})
	rt.RegisterSymbol("_mmap", func(rt *objc.Runtime) {
		length := rt.CPU.X[1]
		fd := int32(rt.CPU.X[4])
		offset := int64(rt.CPU.X[5])
		files := darwinFileIO{env: e}
		if length == 0 || fd >= 0 && (offset < 0 || length > uint64(math.MaxInt64-offset)) {
			files.result(rt, 0, darwinEINVAL)
			return
		}
		var data []byte
		if fd >= 0 {
			e.posixMu.Lock()
			ent := e.posixFDs[fd]
			var err error
			if ent != nil && ent.kind == "file" {
				data, err = files.readAt(ent, offset, int64(length))
			}
			e.posixMu.Unlock()
			if err != nil {
				files.result(rt, 0, darwinFileError(err))
				return
			}
		}
		ptr := rt.Mem.Calloc(1, length)
		if ptr == 0 {
			files.result(rt, 0, darwinENOMEM)
			return
		}
		if len(data) != 0 {
			_ = rt.Mem.WriteBytes(ptr, data)
		}
		e.mmapMu.Lock()
		if e.mmapAllocs == nil {
			e.mmapAllocs = make(map[uint64]*darwinMmapAlloc)
		}
		e.mmapAllocs[ptr] = &darwinMmapAlloc{
			rawBase: ptr,
			end:     ptr + length,
			spans:   []darwinMmapSpan{{start: ptr, end: ptr + length}},
		}
		e.mmapMu.Unlock()
		rt.CPU.X[0] = ptr
	})
	rt.RegisterSymbol("_munmap", func(rt *objc.Runtime) {
		addr, length := rt.CPU.X[0], rt.CPU.X[1]
		unmapEnd := addr + length
		if length == 0 || unmapEnd < addr {
			files := darwinFileIO{env: e}
			files.result(rt, 0, darwinEINVAL)
			return
		}
		var toFree []uint64
		e.mmapMu.Lock()
		for rawBase, entry := range e.mmapAllocs {
			if entry == nil || addr >= entry.end || unmapEnd <= entry.rawBase {
				continue
			}
			next := make([]darwinMmapSpan, 0, len(entry.spans)+1)
			for _, sp := range entry.spans {
				if unmapEnd <= sp.start || addr >= sp.end {
					next = append(next, sp)
					continue
				}
				if addr > sp.start {
					next = append(next, darwinMmapSpan{start: sp.start, end: addr})
				}
				if unmapEnd < sp.end {
					next = append(next, darwinMmapSpan{start: unmapEnd, end: sp.end})
				}
			}
			entry.spans = next
			if len(entry.spans) == 0 {
				delete(e.mmapAllocs, rawBase)
				toFree = append(toFree, entry.rawBase)
			}
		}
		e.mmapMu.Unlock()
		for _, base := range toFree {
			rt.Mem.Free(base)
		}
		rt.CPU.X[0] = 0
	})

	resolveAt := func(dirfd int32, raw string) string {
		if strings.HasPrefix(raw, "/") {
			return raw
		}
		if dirfd >= 0 {
			if ent := e.getPosixFD(dirfd); ent != nil && ent.path != "" {
				return path.Join(ent.path, raw)
			}
		}
		return path.Join(homeDir, raw)
	}
	rt.RegisterSymbol("_openat", func(rt *objc.Runtime) {
		p := resolveAt(int32(rt.CPU.X[0]), rt.Mem.ReadCString(rt.CPU.X[1]))
		e.posixMu.Lock()
		defer e.posixMu.Unlock()
		files := darwinFileIO{env: e}
		files.open(rt, p, int32(rt.CPU.X[2]))
	})
	rt.RegisterSymbol("_unlinkat", func(rt *objc.Runtime) {
		p := resolveAt(int32(rt.CPU.X[0]), rt.Mem.ReadCString(rt.CPU.X[1]))
		e.posixMu.Lock()
		defer e.posixMu.Unlock()
		files := darwinFileIO{env: e}
		files.result(rt, 0, darwinFileError(files.unlink(p)))
	})
	rt.RegisterSymbol("_linkat", func(rt *objc.Runtime) {
		oldP := resolveAt(int32(rt.CPU.X[0]), rt.Mem.ReadCString(rt.CPU.X[1]))
		newP := resolveAt(int32(rt.CPU.X[2]), rt.Mem.ReadCString(rt.CPU.X[3]))
		if e.VFS != nil {
			if b, ok := e.VFS.ReadFile(oldP); ok {
				e.VFS.WriteFile(newP, b)
				rt.CPU.X[0] = 0
				return
			}
		}
		e.setDarwinErrno(darwinENOENT)
		rt.CPU.X[0] = ^uint64(0)
	})
	rt.RegisterSymbol("_fstatat", func(rt *objc.Runtime) {
		p := resolveAt(int32(rt.CPU.X[0]), rt.Mem.ReadCString(rt.CPU.X[1]))
		bufPtr := rt.CPU.X[2]
		if e.VFS == nil || bufPtr == 0 {
			e.setDarwinErrno(darwinENOENT)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if cleanDev := path.Clean(p); cleanDev == "/dev/urandom" || cleanDev == "/dev/random" {
			if sl, ok := rt.Mem.Slice(bufPtr, 144); ok {
				clear(sl)
			}
			rt.Mem.Write16(bufPtr+4, 0020666) // S_IFCHR | 0666
			rt.Mem.Write16(bufPtr+6, 1)
			rt.Mem.Write32(bufPtr+24, (14<<24)|1)
			rt.CPU.X[0] = 0
			return
		}
		ex, isDir := e.VFS.Exists(p)
		if !ex {
			e.setDarwinErrno(darwinENOENT)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		size := int64(0)
		if !isDir {
			size, _ = e.VFS.StatSize(p)
		}
		if sl, ok := rt.Mem.Slice(bufPtr, 144); ok {
			clear(sl)
		}
		mode := uint16(0100644)
		if isDir {
			mode = 0040755
		}
		rt.Mem.Write16(bufPtr+4, mode)
		rt.Mem.Write16(bufPtr+6, 1)
		rt.Mem.Write64(bufPtr+96, uint64(size))
		rt.CPU.X[0] = 0
	})

	// Stubs for unprivileged process/unwind symbols imported by Rust std::process / libunwind
	for _, noProcSym := range []string{
		"_fork", "_execvp", "_posix_spawnp", "_waitpid", "_chroot",
		"_setuid", "_setgid", "_setgroups", "_setpgid", "_setsid",
	} {
		rt.RegisterSymbol(noProcSym, func(rt *objc.Runtime) {
			e.setDarwinErrno(darwinEACCES)
			rt.CPU.X[0] = ^uint64(0)
		})
	}
	for _, zeroSym := range []string{
		"_posix_spawn_file_actions_init", "_posix_spawn_file_actions_adddup2", "_posix_spawn_file_actions_destroy",
		"_posix_spawnattr_init", "_posix_spawnattr_setflags", "_posix_spawnattr_setpgroup",
		"_posix_spawnattr_setsigdefault", "_posix_spawnattr_destroy",
		"_sigemptyset", "_sigaddset",
		"__Unwind_Backtrace", "__Unwind_DeleteException", "__Unwind_GetCFA", "__Unwind_GetDataRelBase",
		"__Unwind_GetIP", "__Unwind_GetIPInfo", "__Unwind_GetLanguageSpecificData", "__Unwind_GetRegionStart",
		"__Unwind_GetTextRelBase", "__Unwind_RaiseException", "__Unwind_Resume", "__Unwind_SetGR", "__Unwind_SetIP",
		"___objc_personality_v0",
	} {
		rt.RegisterSymbol(zeroSym, func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	}

	// -------------------------------------------------------------------------
	// 3. Apple Network.framework (nw_path_monitor_*)
	// -------------------------------------------------------------------------
	type nwMonitorData struct {
		queue   uint64
		handler uint64
	}
	nwIfaceObj := rt.AllocHostObj("OS_nw_interface", "en0")
	nwPathObj := rt.AllocHostObj("OS_nw_path", "satisfied")
	rt.RegisterSymbol("_nw_path_monitor_create", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.AllocHostObj("OS_nw_path_monitor", &nwMonitorData{})
	})
	rt.RegisterSymbol("_nw_path_monitor_set_queue", func(rt *objc.Runtime) {
		if ho := rt.GetHostObj(rt.CPU.X[0]); ho != nil {
			if md, ok := ho.Data.(*nwMonitorData); ok {
				md.queue = rt.CPU.X[1]
			}
		}
	})
	rt.RegisterSymbol("_nw_path_monitor_set_update_handler", func(rt *objc.Runtime) {
		if ho := rt.GetHostObj(rt.CPU.X[0]); ho != nil {
			if md, ok := ho.Data.(*nwMonitorData); ok {
				md.handler = rt.CopyBlock(rt.CPU.X[1])
			}
		}
	})
	rt.RegisterSymbol("_nw_path_monitor_start", func(rt *objc.Runtime) {
		if ho := rt.GetHostObj(rt.CPU.X[0]); ho != nil {
			if md, ok := ho.Data.(*nwMonitorData); ok && md.handler != 0 {
				blk := md.handler
				rt.AsyncQueue = append(rt.AsyncQueue, objc.DispatchTask{Fn: func() {
					rt.InvokeBlock(blk, nwPathObj)
				}})
			}
		}
	})
	rt.RegisterSymbol("_nw_path_monitor_cancel", func(rt *objc.Runtime) {})
	rt.RegisterSymbol("_nw_release", func(rt *objc.Runtime) {})
	rt.RegisterSymbol("_nw_path_get_status", func(rt *objc.Runtime) {
		rt.CPU.X[0] = 1 // nw_path_status_satisfied
	})
	rt.RegisterSymbol("_nw_path_enumerate_interfaces", func(rt *objc.Runtime) {
		blk := rt.CPU.X[1]
		if blk != 0 {
			rt.InvokeBlock(blk, nwIfaceObj)
		}
	})
	rt.RegisterSymbol("_nw_path_enumerate_gateways", func(rt *objc.Runtime) {})
	en0CStr := rt.Mem.AllocCString("en0")
	rt.RegisterSymbol("_nw_interface_get_name", func(rt *objc.Runtime) {
		rt.CPU.X[0] = en0CStr
	})
	gwSockaddr := rt.Mem.Calloc(1, 16)
	e.writeDarwinSockaddrIn(gwSockaddr, 0, 0xC0A80101, 0) // 192.168.1.1
	rt.RegisterSymbol("_nw_endpoint_get_address", func(rt *objc.Runtime) {
		rt.CPU.X[0] = gwSockaddr
	})

	// -------------------------------------------------------------------------
	// 4. BSD Sockets, DNS, poll, and kqueue / kevent
	// -------------------------------------------------------------------------
	rt.RegisterSymbol("_if_nametoindex", func(rt *objc.Runtime) {
		switch rt.Mem.ReadCString(rt.CPU.X[0]) {
		case "lo0":
			rt.CPU.X[0] = 1
		case "en0":
			rt.CPU.X[0] = 2
		case "utun0", "utun1", "utun2":
			rt.CPU.X[0] = 3
		default:
			e.setDarwinErrno(darwinENXIO)
			rt.CPU.X[0] = 0
		}
	})

	gaiOkStr := rt.Mem.AllocCString("success")
	rt.RegisterSymbol("_gai_strerror", func(rt *objc.Runtime) {
		rt.CPU.X[0] = gaiOkStr
	})
	rt.RegisterSymbol("_getaddrinfo", func(rt *objc.Runtime) {
		nodePtr, servPtr, hintsPtr, resPtr := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2], rt.CPU.X[3]
		if resPtr == 0 {
			rt.CPU.X[0] = 4 // EAI_FAIL
			return
		}
		node := ""
		if nodePtr != 0 {
			node = rt.Mem.ReadCString(nodePtr)
		}
		port := 0
		if servPtr != 0 {
			serv := rt.Mem.ReadCString(servPtr)
			switch serv {
			case "http":
				port = 80
			case "https":
				port = 443
			default:
				port, _ = strconv.Atoi(serv)
			}
		}
		sockType := int32(darwinSockStream)
		proto := int32(6)
		if hintsPtr != 0 {
			st := int32(rt.Mem.Read32(hintsPtr + 8))
			pr := int32(rt.Mem.Read32(hintsPtr + 12))
			if st != 0 {
				sockType = st
			}
			if pr != 0 {
				proto = pr
			} else if sockType == darwinSockDgram {
				proto = 17
			}
		}
		ip4 := e.hostToIPv4(node)
		sa := rt.Mem.Calloc(1, 16)
		e.writeDarwinSockaddrIn(sa, 0, ip4, port)

		// Darwin ARM64 struct addrinfo (48 bytes):
		// 0: ai_flags(i32), 4: ai_family(i32), 8: ai_socktype(i32), 12: ai_protocol(i32),
		// 16: ai_addrlen(u32), 24: ai_canonname(*char), 32: ai_addr(*sockaddr), 40: ai_next(*addrinfo)
		ai := rt.Mem.Calloc(1, 48)
		rt.Mem.Write32(ai+0, 0)
		rt.Mem.Write32(ai+4, darwinAFInet)
		rt.Mem.Write32(ai+8, uint32(sockType))
		rt.Mem.Write32(ai+12, uint32(proto))
		rt.Mem.Write32(ai+16, 16)
		rt.Mem.Write64(ai+24, 0)
		rt.Mem.Write64(ai+32, sa)
		rt.Mem.Write64(ai+40, 0)

		rt.Mem.Write64(resPtr, ai)
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_freeaddrinfo", func(rt *objc.Runtime) {
		cur := rt.CPU.X[0]
		for i := 0; i < 16 && cur != 0; i++ {
			next := rt.Mem.Read64(cur + 40)
			sa := rt.Mem.Read64(cur + 32)
			if sa != 0 {
				rt.Mem.Free(sa)
			}
			rt.Mem.Free(cur)
			cur = next
		}
	})

	rt.RegisterSymbol("_socket", func(rt *objc.Runtime) {
		domain := int(int32(rt.CPU.X[0]))
		rawType := int(int32(rt.CPU.X[1]))
		sockType := rawType & 0x0f
		if domain != darwinAFInet && domain != darwinAFInet6 && domain != darwinAFUnix {
			e.setDarwinErrno(darwinEAFNOSUPPORT)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if sockType != darwinSockStream && sockType != darwinSockDgram {
			sockType = darwinSockStream
		}
		s := &darwinSocket{
			domain:   domain,
			sockType: sockType,
			writeGen: 1,
		}
		fd := e.allocPosixFD(&darwinFD{kind: "socket", sock: s})
		rt.CPU.X[0] = uint64(int64(fd))
	})

	rt.RegisterSymbol("_connect", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		addrPtr := rt.CPU.X[1]
		addrLen := uint32(rt.CPU.X[2])
		ent := e.getPosixFD(fd)
		if ent == nil || ent.sock == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		s := ent.sock
		_, host, port, ip4, ip6, ok := e.parseDarwinSockaddrFull(addrPtr, addrLen)
		if !ok {
			e.setDarwinErrno(darwinEINVAL)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		s.mu.Lock()
		s.peerHost = host
		s.peerPort = port
		s.peerIP = ip4
		s.peerIP6 = ip6
		if s.sockType == darwinSockDgram {
			s.recordUDPSynthTargetLocked(port, ip4)
			s.connected = true
			s.writeGen++
			uc := s.udpConn
			lp := s.localPort
			s.mu.Unlock()
			if uc == nil {
				if nuc, err := e.NetDialer.OpenUDP(lp); err == nil {
					s.mu.Lock()
					if !s.closed && s.udpConn == nil {
						s.udpConn = nuc
						syncUDPLocalPort(s, nuc)
						s.mu.Unlock()
						e.startUDPRxPump(s, nuc)
					} else {
						s.mu.Unlock()
						_ = nuc.Close()
					}
				}
			}
			rt.CPU.X[0] = 0
			return
		}
		if s.connected {
			s.mu.Unlock()
			e.setDarwinErrno(darwinEISCONN)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if s.connecting {
			s.mu.Unlock()
			e.setDarwinErrno(darwinEALREADY)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		nb := s.nonBlock || (ent.flags&darwinONonBlock) != 0
		if nb {
			s.connecting = true
			s.connectErr = 0
			s.mu.Unlock()
			atomic.AddInt32(&e.activeNetOps, 1)
			go func() {
				defer atomic.AddInt32(&e.activeNetOps, -1)
				conn, err := e.NetDialer.DialTCP(host, port)
				s.mu.Lock()
				s.connecting = false
				if err != nil || s.closed {
					if conn != nil {
						_ = conn.Close()
					}
					s.connectErr = darwinECONNREFUSED
					s.readGen++
					s.writeGen++
					s.mu.Unlock()
				} else {
					s.tcpConn = conn
					s.connected = true
					s.connectErr = 0
					s.writeGen++
					s.mu.Unlock()
					e.startTCPRxPump(s, conn)
				}
				if e.WakeWorkers != nil {
					e.WakeWorkers(1, true)
				}
			}()
			e.setDarwinErrno(darwinEINPROGRESS)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		s.mu.Unlock()
		conn, err := e.NetDialer.DialTCP(host, port)
		if err != nil {
			s.mu.Lock()
			s.connectErr = darwinECONNREFUSED
			s.mu.Unlock()
			e.setDarwinErrno(darwinECONNREFUSED)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		s.mu.Lock()
		s.tcpConn = conn
		s.connected = true
		s.connectErr = 0
		s.writeGen++
		s.mu.Unlock()
		e.startTCPRxPump(s, conn)
		rt.CPU.X[0] = 0
	})

	rt.RegisterSymbol("_bind", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		ent := e.getPosixFD(fd)
		if ent == nil || ent.sock == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		fam, _, port, ip4, ip6, ok := e.parseDarwinSockaddrFull(rt.CPU.X[1], uint32(rt.CPU.X[2]))
		if !ok {
			e.setDarwinErrno(darwinEINVAL)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		s := ent.sock
		s.mu.Lock()
		if fam == darwinAFInet6 {
			s.boundIP6 = ip6
		} else {
			s.boundIP4 = ip4
		}
		isUDP := s.sockType == darwinSockDgram
		hasUDP := s.udpConn != nil
		s.mu.Unlock()
		if isUDP {
			if !hasUDP {
				uc, err := e.NetDialer.OpenUDP(port)
				if err != nil {
					e.setDarwinErrno(darwinEADDRINUSE)
					rt.CPU.X[0] = ^uint64(0)
					return
				}
				s.mu.Lock()
				if s.closed || s.udpConn != nil {
					s.mu.Unlock()
					_ = uc.Close()
					rt.CPU.X[0] = 0
					return
				}
				s.udpConn = uc
				s.localPort = port
				syncUDPLocalPort(s, uc)
				needEph := s.localPort == 0
				s.mu.Unlock()
				if needEph {
					eph := e.allocEphemeralPort()
					s.mu.Lock()
					if s.localPort == 0 {
						s.localPort = eph
					}
					s.mu.Unlock()
				}
				e.startUDPRxPump(s, uc)
			} else if port > 0 {
				s.mu.Lock()
				s.localPort = port
				s.mu.Unlock()
			}
		} else {
			if port == 0 {
				port = e.allocEphemeralPort()
			}
			s.mu.Lock()
			s.localPort = port
			s.mu.Unlock()
		}
		rt.CPU.X[0] = 0
	})

	findReusableDarwinListener := func(s *darwinSocket, lp int) *darwinSharedListener {
		if lp <= 0 {
			return nil
		}
		s.mu.Lock()
		sReusePort := s.reusePort
		sDomain := s.domain
		s.mu.Unlock()

		e.posixMu.Lock()
		cands := make([]*darwinSocket, 0, len(e.posixFDs))
		for _, ent := range e.posixFDs {
			if ent != nil && ent.sock != nil && ent.sock != s {
				cands = append(cands, ent.sock)
			}
		}
		e.posixMu.Unlock()

		for _, other := range cands {
			other.mu.Lock()
			sl := other.sharedLn
			ok := !other.closed && other.listening && other.localPort == lp && sl != nil &&
				((sReusePort && other.reusePort) || sDomain != other.domain)
			other.mu.Unlock()
			if ok && sl.attach(s) {
				return sl
			}
		}
		return nil
	}

	rt.RegisterSymbol("_listen", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		ent := e.getPosixFD(fd)
		if ent == nil || ent.sock == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		s := ent.sock
		s.mu.Lock()
		lp := s.localPort
		already := s.listening
		s.mu.Unlock()
		if already {
			rt.CPU.X[0] = 0
			return
		}
		if sl := findReusableDarwinListener(s, lp); sl != nil {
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
				e.setDarwinErrno(darwinEBADF)
				rt.CPU.X[0] = ^uint64(0)
				return
			}
			s.sharedLn = sl
			s.localPort = sl.port
			s.listening = true
			s.mu.Unlock()
			rt.CPU.X[0] = 0
			return
		}
		ln, err := e.NetDialer.ListenTCP(lp)
		if err != nil {
			e.setDarwinErrno(darwinEADDRINUSE)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		sl := &darwinSharedListener{
			ln:      ln,
			port:    ln.Port(),
			members: []*darwinSocket{s},
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = ln.Close()
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		s.sharedLn = sl
		s.localPort = ln.Port()
		s.listening = true
		s.mu.Unlock()
		atomic.AddInt32(&e.activeNetOps, 1)
		go func() {
			defer atomic.AddInt32(&e.activeNetOps, -1)
			for {
				conn, host, port, err := ln.Accept()
				if err != nil {
					return
				}
				sl.mu.Lock()
				if sl.closed || len(sl.members) == 0 {
					sl.mu.Unlock()
					_ = conn.Close()
					return
				}
				if len(sl.acceptQueue) >= darwinMaxAcceptQueue {
					sl.mu.Unlock()
					_ = conn.Close()
					continue
				}
				sl.acceptQueue = append(sl.acceptQueue, darwinAccepted{conn: conn, host: host, port: port})
				members := append([]*darwinSocket(nil), sl.members...)
				sl.mu.Unlock()
				for _, m := range members {
					m.mu.Lock()
					if !m.closed {
						m.readGen++
					}
					m.mu.Unlock()
				}
				if e.WakeWorkers != nil {
					e.WakeWorkers(1, true)
				}
			}
		}()
		rt.CPU.X[0] = 0
	})

	rt.RegisterSymbol("_accept", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		addrPtr, lenPtr := rt.CPU.X[1], rt.CPU.X[2]
		ent := e.getPosixFD(fd)
		if ent == nil || ent.sock == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		s := ent.sock
		s.mu.Lock()
		sl := s.sharedLn
		nb := s.nonBlock
		dom := s.domain
		s.mu.Unlock()
		ac, ok := sl.popAccept()
		if !ok {
			e.setDarwinErrno(darwinEAGAIN)
			rt.CPU.X[0] = ^uint64(0)
			return
		}

		peerIP := e.hostToIPv4(ac.host)
		cs := &darwinSocket{
			domain:    dom,
			sockType:  darwinSockStream,
			nonBlock:  nb,
			connected: true,
			peerHost:  ac.host,
			peerPort:  ac.port,
			peerIP:    peerIP,
			tcpConn:   ac.conn,
			writeGen:  1,
		}
		e.startTCPRxPump(cs, ac.conn)
		if addrPtr != 0 {
			e.writeDarwinFromAddr(cs, addrPtr, lenPtr, ac.host, ac.port)
		}
		nfd := e.allocPosixFD(&darwinFD{kind: "socket", sock: cs})
		rt.CPU.X[0] = uint64(int64(nfd))
	})

	rt.RegisterSymbol("_send", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		bufPtr, length := rt.CPU.X[1], rt.CPU.X[2]
		ent := e.getPosixFD(fd)
		if ent == nil || ent.sock == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if length == 0 {
			rt.CPU.X[0] = 0
			return
		}
		payload := rt.Mem.ReadBytes(bufPtr, length)
		n, errno := e.socketWrite(ent.sock, payload, "", 0)
		if errno != 0 {
			e.setDarwinErrno(errno)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		rt.CPU.X[0] = uint64(n)
	})

	rt.RegisterSymbol("_sendto", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		bufPtr, length := rt.CPU.X[1], rt.CPU.X[2]
		addrPtr, addrLen := rt.CPU.X[4], uint32(rt.CPU.X[5])
		ent := e.getPosixFD(fd)
		if ent == nil || ent.sock == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		dstHost, dstPort := "", 0
		if addrPtr != 0 {
			if h, p, ip4, ok := e.parseDarwinSockaddr(addrPtr, addrLen); ok {
				dstHost, dstPort = h, p
				if ent.sock.sockType == darwinSockDgram {
					ent.sock.mu.Lock()
					ent.sock.recordUDPSynthTargetLocked(p, ip4)
					ent.sock.mu.Unlock()
				}
			}
		}
		payload := rt.Mem.ReadBytes(bufPtr, length)
		n, errno := e.socketWrite(ent.sock, payload, dstHost, dstPort)
		if errno != 0 {
			e.setDarwinErrno(errno)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		rt.CPU.X[0] = uint64(n)
	})

	rt.RegisterSymbol("_sendmsg", func(rt *objc.Runtime) {
		// Darwin struct msghdr (48 bytes on ARM64):
		// 0: msg_name(u64), 8: msg_namelen(u32), 16: msg_iov(u64), 24: msg_iovlen(i32),
		// 32: msg_control(u64), 40: msg_controllen(u32), 44: msg_flags(i32)
		fd := int32(rt.CPU.X[0])
		msgPtr := rt.CPU.X[1]
		ent := e.getPosixFD(fd)
		if ent == nil || ent.sock == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if msgPtr == 0 {
			e.setDarwinErrno(darwinEFAULT)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		namePtr := rt.Mem.Read64(msgPtr + 0)
		nameLen := rt.Mem.Read32(msgPtr + 8)
		iovPtr := rt.Mem.Read64(msgPtr + 16)
		iovLen := int(int32(rt.Mem.Read32(msgPtr + 24)))
		if iovLen < 0 || iovLen > darwinMaxIOVCount {
			e.setDarwinErrno(darwinEMSGSIZE)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if iovLen > 0 && iovPtr == 0 {
			e.setDarwinErrno(darwinEFAULT)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		dstHost, dstPort := "", 0
		if namePtr != 0 {
			h, p, ip4, ok := e.parseDarwinSockaddr(namePtr, nameLen)
			if !ok {
				e.setDarwinErrno(darwinEINVAL)
				rt.CPU.X[0] = ^uint64(0)
				return
			}
			dstHost, dstPort = h, p
			if ent.sock.sockType == darwinSockDgram {
				ent.sock.mu.Lock()
				ent.sock.recordUDPSynthTargetLocked(p, ip4)
				ent.sock.mu.Unlock()
			}
		}
		var combined []byte
		for i := 0; i < iovLen; i++ {
			base := rt.Mem.Read64(iovPtr + uint64(i)*16)
			ln := rt.Mem.Read64(iovPtr + uint64(i)*16 + 8)
			if ln == 0 {
				continue
			}
			if base == 0 {
				e.setDarwinErrno(darwinEFAULT)
				rt.CPU.X[0] = ^uint64(0)
				return
			}
			if ln > darwinMaxIOVBytes || uint64(len(combined))+ln > darwinMaxIOVBytes {
				e.setDarwinErrno(darwinEMSGSIZE)
				rt.CPU.X[0] = ^uint64(0)
				return
			}
			chunk := rt.Mem.ReadBytes(base, ln)
			if uint64(len(chunk)) != ln {
				e.setDarwinErrno(darwinEFAULT)
				rt.CPU.X[0] = ^uint64(0)
				return
			}
			combined = append(combined, chunk...)
		}
		n, errno := e.socketWrite(ent.sock, combined, dstHost, dstPort)
		if errno != 0 {
			e.setDarwinErrno(errno)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		rt.CPU.X[0] = uint64(n)
	})

	rt.RegisterSymbol("_recv", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		bufPtr, length := rt.CPU.X[1], int(rt.CPU.X[2])
		ent := e.getPosixFD(fd)
		if ent == nil || ent.sock == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if length <= 0 {
			rt.CPU.X[0] = 0
			return
		}
		data, _, _, errno, eof := e.socketRead(ent.sock, length, (ent.flags&darwinONonBlock) != 0)
		if errno != 0 {
			e.setDarwinErrno(errno)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if eof && len(data) == 0 {
			rt.CPU.X[0] = 0
			return
		}
		_ = rt.Mem.WriteBytes(bufPtr, data)
		rt.CPU.X[0] = uint64(len(data))
	})

	rt.RegisterSymbol("_recvfrom", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		bufPtr, length := rt.CPU.X[1], int(rt.CPU.X[2])
		addrPtr, lenPtr := rt.CPU.X[4], rt.CPU.X[5]
		ent := e.getPosixFD(fd)
		if ent == nil || ent.sock == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		data, host, port, errno, eof := e.socketRead(ent.sock, length, (ent.flags&darwinONonBlock) != 0)
		if errno != 0 {
			e.setDarwinErrno(errno)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if eof && len(data) == 0 {
			rt.CPU.X[0] = 0
			return
		}
		_ = rt.Mem.WriteBytes(bufPtr, data)
		if addrPtr != 0 && host != "" {
			e.writeDarwinFromAddr(ent.sock, addrPtr, lenPtr, host, port)
		}
		rt.CPU.X[0] = uint64(len(data))
	})

	rt.RegisterSymbol("_recvmsg", func(rt *objc.Runtime) {
		// Darwin struct msghdr (48 bytes on ARM64):
		// 0: msg_name(u64), 8: msg_namelen(u32), 16: msg_iov(u64), 24: msg_iovlen(i32),
		// 32: msg_control(u64), 40: msg_controllen(u32), 44: msg_flags(i32)
		fd := int32(rt.CPU.X[0])
		msgPtr := rt.CPU.X[1]
		ent := e.getPosixFD(fd)
		if ent == nil || ent.sock == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if msgPtr == 0 {
			e.setDarwinErrno(darwinEFAULT)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		namePtr := rt.Mem.Read64(msgPtr + 0)
		iovPtr := rt.Mem.Read64(msgPtr + 16)
		iovLen := int(int32(rt.Mem.Read32(msgPtr + 24)))
		if iovLen < 0 || iovLen > darwinMaxIOVCount {
			e.setDarwinErrno(darwinEINVAL)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if iovLen > 0 && iovPtr == 0 {
			e.setDarwinErrno(darwinEFAULT)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		totalCap := 0
		for i := 0; i < iovLen; i++ {
			base := rt.Mem.Read64(iovPtr + uint64(i)*16)
			seg := rt.Mem.Read64(iovPtr + uint64(i)*16 + 8)
			if seg == 0 {
				continue
			}
			if base == 0 {
				e.setDarwinErrno(darwinEFAULT)
				rt.CPU.X[0] = ^uint64(0)
				return
			}
			if seg > uint64(darwinMaxIOVBytes-totalCap) {
				totalCap = darwinMaxIOVBytes
				break
			}
			totalCap += int(seg)
		}
		if totalCap <= 0 {
			rt.CPU.X[0] = 0
			return
		}
		data, host, port, errno, eof := e.socketRead(ent.sock, totalCap, (ent.flags&darwinONonBlock) != 0)
		if errno != 0 {
			e.setDarwinErrno(errno)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if eof && len(data) == 0 {
			rt.CPU.X[0] = 0
			return
		}
		rem := data
		for i := 0; i < iovLen && len(rem) > 0; i++ {
			base := rt.Mem.Read64(iovPtr + uint64(i)*16)
			seg := rt.Mem.Read64(iovPtr + uint64(i)*16 + 8)
			if seg == 0 || base == 0 {
				continue
			}
			ln := len(rem)
			if seg < uint64(ln) {
				ln = int(seg)
			}
			_ = rt.Mem.WriteBytes(base, rem[:ln])
			rem = rem[ln:]
		}
		if namePtr != 0 && host != "" {
			e.writeDarwinFromAddr(ent.sock, namePtr, msgPtr+8, host, port)
		}
		rt.Mem.Write32(msgPtr+40, 0) // msg_controllen = 0
		rt.Mem.Write32(msgPtr+44, 0) // msg_flags = 0
		rt.CPU.X[0] = uint64(len(data))
	})

	rt.RegisterSymbol("_writev", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		iovPtr := rt.CPU.X[1]
		iovCnt := int(int32(rt.CPU.X[2]))
		if iovCnt < 0 || iovCnt > darwinMaxIOVCount {
			e.setDarwinErrno(darwinEINVAL)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		var combined []byte
		for i := 0; i < iovCnt; i++ {
			base := rt.Mem.Read64(iovPtr + uint64(i)*16)
			ln := rt.Mem.Read64(iovPtr + uint64(i)*16 + 8)
			if base != 0 && ln > 0 && ln <= 4<<20 && uint64(len(combined))+ln <= darwinMaxIOVBytes {
				combined = append(combined, rt.Mem.ReadBytes(base, ln)...)
			}
		}
		if len(combined) == 0 {
			rt.CPU.X[0] = 0
			return
		}
		ent := e.getPosixFD(fd)
		if ent != nil && ent.sock != nil {
			n, errno := e.socketWrite(ent.sock, combined, "", 0)
			if errno != 0 {
				e.setDarwinErrno(errno)
				rt.CPU.X[0] = ^uint64(0)
				return
			}
			rt.CPU.X[0] = uint64(n)
			return
		}
		if ent != nil && ent.pipe != nil {
			ent.pipe.mu.Lock()
			ent.pipe.buf = append(ent.pipe.buf, combined...)
			ent.pipe.readGen++
			ent.pipe.mu.Unlock()
			if e.WakeWorkers != nil {
				e.WakeWorkers(1, true)
			}
			rt.CPU.X[0] = uint64(len(combined))
			return
		}
		if ent != nil && ent.kind == "file" {
			e.posixMu.Lock()
			defer e.posixMu.Unlock()
			files := darwinFileIO{env: e}
			files.writeAt(rt, ent, combined, ent.pos, false)
			return
		}
		if fd == 1 || fd == 2 {
			if s := strings.TrimRight(string(combined), "\r\n"); s != "" {
				rt.Log("[stdio/%d] %s", fd, s)
			}
			rt.CPU.X[0] = uint64(len(combined))
			return
		}
		e.setDarwinErrno(darwinEBADF)
		rt.CPU.X[0] = ^uint64(0)
	})

	rt.RegisterSymbol("_shutdown", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		if ent := e.getPosixFD(fd); ent != nil && ent.sock != nil {
			ent.sock.Close()
			rt.CPU.X[0] = 0
			return
		}
		e.setDarwinErrno(darwinEBADF)
		rt.CPU.X[0] = ^uint64(0)
	})

	rt.RegisterSymbol("_setsockopt", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		level := int(uint32(rt.CPU.X[1]))
		optname := int(int32(rt.CPU.X[2]))
		valPtr, optLen := rt.CPU.X[3], uint32(rt.CPU.X[4])
		ent := e.getPosixFD(fd)
		if ent == nil || ent.sock == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		flag := false
		if valPtr != 0 && optLen > 0 {
			if optLen >= 4 {
				flag = rt.Mem.Read32(valPtr) != 0
			} else {
				flag = rt.Mem.Read8(valPtr) != 0
			}
		}
		ent.sock.mu.Lock()
		switch {
		case level == darwinSOLSocket && optname == darwinSOReuseAddr:
			ent.sock.reuseAddr = flag
		case level == darwinSOLSocket && optname == darwinSOReusePort:
			ent.sock.reusePort = flag
		case level == darwinIPProtoIPv6 && optname == darwinIPv6V6Only:
			ent.sock.v6Only = flag
		}
		ent.sock.mu.Unlock()
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_getsockopt", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		level := int(uint32(rt.CPU.X[1]))
		optname := int(int32(rt.CPU.X[2]))
		valPtr, lenPtr := rt.CPU.X[3], rt.CPU.X[4]
		ent := e.getPosixFD(fd)
		if ent == nil || ent.sock == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		val := int32(0)
		ent.sock.mu.Lock()
		switch {
		case level == darwinSOLSocket && optname == darwinSOError:
			val = ent.sock.connectErr
			ent.sock.connectErr = 0
		case level == darwinSOLSocket && optname == darwinSOType:
			val = int32(ent.sock.sockType)
		case level == darwinSOLSocket && optname == darwinSOReuseAddr && ent.sock.reuseAddr:
			val = 1
		case level == darwinSOLSocket && optname == darwinSOReusePort && ent.sock.reusePort:
			val = 1
		case level == darwinIPProtoIPv6 && optname == darwinIPv6V6Only && ent.sock.v6Only:
			val = 1
		}
		ent.sock.mu.Unlock()
		if valPtr != 0 {
			rt.Mem.Write32(valPtr, uint32(val))
		}
		if lenPtr != 0 {
			rt.Mem.Write32(lenPtr, 4)
		}
		rt.CPU.X[0] = 0
	})

	rt.RegisterSymbol("_getsockname", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		ent := e.getPosixFD(fd)
		if ent == nil || ent.sock == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		s := ent.sock
		s.mu.Lock()
		syncUDPLocalPort(s, s.udpConn)
		lp := s.localPort
		dom := s.domain
		conn := s.connected
		b4 := s.boundIP4
		b6 := s.boundIP6
		pHost := s.peerHost
		pIP4 := s.peerIP
		pIP6 := s.peerIP6
		s.mu.Unlock()
		if lp == 0 {
			lp = e.allocEphemeralPort()
			s.mu.Lock()
			if s.localPort == 0 {
				s.localPort = lp
			} else {
				lp = s.localPort
			}
			s.mu.Unlock()
		}
		if dom == darwinAFInet6 {
			ip6 := b6
			if ip6 == ([16]byte{}) && conn {
				isV4Mapped := pIP6 == ([16]byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, pIP6[12], pIP6[13], pIP6[14], pIP6[15]}) && (pIP6[10] == 0xff && pIP6[11] == 0xff)
				isLoop := pIP4 == 0x7f000001 || (pIP4>>24) == 127 || netbus.IsLoopbackHost(pHost) || net.IP(pIP6[:]).IsLoopback()
				if isV4Mapped {
					ip6[10], ip6[11] = 0xff, 0xff
					if isLoop {
						binary.BigEndian.PutUint32(ip6[12:16], 0x7f000001)
					} else {
						binary.BigEndian.PutUint32(ip6[12:16], darwinVirtualIPv4)
					}
				} else if isLoop {
					ip6[15] = 1 // ::1
				} else {
					// Deterministic virtual ULA address fd00::1:6c matching _getifaddrs en0
					ip6[0] = 0xfd
					ip6[13] = 0x01
					ip6[15] = 0x6c
				}
			}
			e.writeDarwinSockaddrIn6(rt.CPU.X[1], rt.CPU.X[2], ip6, lp)
			rt.CPU.X[0] = 0
			return
		}
		ip4 := b4
		if ip4 == 0 && conn {
			if pIP4 == 0x7f000001 || (pIP4>>24) == 127 || netbus.IsLoopbackHost(pHost) {
				ip4 = 0x7f000001
			} else {
				ip4 = darwinVirtualIPv4 // 10.0.2.15 (en0)
			}
		}
		e.writeDarwinSockaddrIn(rt.CPU.X[1], rt.CPU.X[2], ip4, lp)
		rt.CPU.X[0] = 0
	})

	rt.RegisterSymbol("_getpeername", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		ent := e.getPosixFD(fd)
		if ent == nil || ent.sock == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		s := ent.sock
		s.mu.Lock()
		ok := s.connected
		dom := s.domain
		ip := s.peerIP
		ip6 := s.peerIP6
		port := s.peerPort
		s.mu.Unlock()
		if !ok {
			e.setDarwinErrno(darwinENOTCONN)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if dom == darwinAFInet6 {
			if ip6 == ([16]byte{}) && ip != 0 {
				ip6[10] = 0xff
				ip6[11] = 0xff
				binary.BigEndian.PutUint32(ip6[12:16], ip)
			}
			e.writeDarwinSockaddrIn6(rt.CPU.X[1], rt.CPU.X[2], ip6, port)
			rt.CPU.X[0] = 0
			return
		}
		e.writeDarwinSockaddrIn(rt.CPU.X[1], rt.CPU.X[2], ip, port)
		rt.CPU.X[0] = 0
	})

	rt.RegisterSymbol("_ioctl", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		req := uint32(rt.CPU.X[1])
		// Apple ARM64 ABI passes variadic arguments on the stack at [SP], not in X2.
		argPtr := rt.Mem.Read64(rt.CPU.SP)
		ent := e.getPosixFD(fd)
		if ent == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		switch req {
		case darwinFIONBIO:
			nb := argPtr != 0 && rt.Mem.Read32(argPtr) != 0
			if nb {
				ent.flags |= darwinONonBlock
			} else {
				ent.flags &^= darwinONonBlock
			}
			if ent.sock != nil {
				ent.sock.mu.Lock()
				ent.sock.nonBlock = nb
				ent.sock.mu.Unlock()
			}
		case darwinFIONREAD:
			avail := uint32(0)
			if ent.sock != nil {
				ent.sock.mu.Lock()
				if ent.sock.sockType == darwinSockDgram && len(ent.sock.rxDgrams) > 0 {
					avail = uint32(len(ent.sock.rxDgrams[0].Data))
				} else {
					avail = uint32(len(ent.sock.rxBuf))
				}
				ent.sock.mu.Unlock()
			} else if ent.pipe != nil {
				ent.pipe.mu.Lock()
				avail = uint32(len(ent.pipe.buf))
				ent.pipe.mu.Unlock()
			}
			if argPtr != 0 {
				rt.Mem.Write32(argPtr, avail)
			}
		}
		rt.CPU.X[0] = 0
	})

	// _poll(struct pollfd *fds, nfds_t nfds, int timeout)
	rt.RegisterSymbol("_poll", func(rt *objc.Runtime) {
		fdsPtr := rt.CPU.X[0]
		nfds := int(rt.CPU.X[1])
		timeoutMs := int(int32(rt.CPU.X[2]))
		const (
			pollIn   = 0x0001
			pollOut  = 0x0004
			pollErr  = 0x0008
			pollHup  = 0x0010
			pollNval = 0x0020
		)
		checkOnce := func() int {
			ready := 0
			for i := 0; i < nfds; i++ {
				p := fdsPtr + uint64(i)*8
				fd := int32(rt.Mem.Read32(p))
				events := int16(rt.Mem.Read16(p + 4))
				if fd < 0 {
					rt.Mem.Write16(p+6, 0)
					continue
				}
				ent := e.getPosixFD(fd)
				if ent == nil {
					rt.Mem.Write16(p+6, pollNval)
					ready++
					continue
				}
				var rev int16
				if ent.sock != nil {
					s := ent.sock
					s.mu.Lock()
					if s.connectErr != 0 {
						rev |= pollErr
					}
					if s.eof || s.closed {
						rev |= pollHup
					}
					if (events & pollIn) != 0 {
						if s.sockType == darwinSockDgram {
							if len(s.rxDgrams) > 0 || s.closed {
								rev |= pollIn
							}
						} else if s.listening {
							if s.sharedLn.pendingCount() > 0 {
								rev |= pollIn
							}
						} else if len(s.rxBuf) > 0 || s.eof || s.closed || s.connectErr != 0 {
							rev |= pollIn
						}
					}
					if (events & pollOut) != 0 {
						if s.sockType == darwinSockDgram || s.connected || s.connectErr != 0 || s.closed {
							rev |= pollOut
						}
					}
					s.mu.Unlock()
				} else if ent.pipe != nil {
					ent.pipe.mu.Lock()
					if (events&pollIn) != 0 && (len(ent.pipe.buf) > 0 || ent.pipe.closed) {
						rev |= pollIn
					}
					if (events & pollOut) != 0 {
						rev |= pollOut
					}
					ent.pipe.mu.Unlock()
				} else {
					rev = events & (pollIn | pollOut)
				}
				rt.Mem.Write16(p+6, uint16(rev))
				if rev != 0 {
					ready++
				}
			}
			return ready
		}
		n := checkOnce()
		if n == 0 && timeoutMs != 0 {
			waitMs := timeoutMs
			if waitMs < 0 || waitMs > 12 {
				waitMs = 4
			}
			for elapsed := 0; elapsed < waitMs; elapsed += 2 {
				time.Sleep(2 * time.Millisecond)
				if n = checkOnce(); n > 0 {
					break
				}
			}
		}
		rt.CPU.X[0] = uint64(n)
	})

	// Real _kqueue / _kevent / _kevent64 (supports mio/tokio EVFILT_READ, EVFILT_WRITE, EVFILT_TIMER, EVFILT_USER, EV_RECEIPT, EV_CLEAR)
	rt.RegisterSymbol("_kqueue", func(rt *objc.Runtime) {
		kq := &darwinKqueue{regs: make(map[kqKey]*kqReg)}
		kfd := e.allocPosixFD(&darwinFD{kind: "kqueue", kq: kq})
		rt.CPU.X[0] = uint64(int64(kfd))
	})

	runKevent := func(rt *objc.Runtime, is64 bool) {
		kqFD := int32(rt.CPU.X[0])
		changelist := rt.CPU.X[1]
		nchanges := int(int32(rt.CPU.X[2]))
		eventlist := rt.CPU.X[3]
		nevents := int(int32(rt.CPU.X[4]))
		timeoutPtr := rt.CPU.X[5]
		stride := uint64(32)
		if is64 {
			stride = 48
			timeoutPtr = rt.CPU.X[6]
		}
		ent := e.getPosixFD(kqFD)
		if ent == nil || ent.kq == nil {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		kq := ent.kq
		writeEv := func(idx int, ident uint64, filter int16, flags uint16, fflags uint32, data int64, udata uint64) {
			p := eventlist + uint64(idx)*stride
			rt.Mem.Write64(p+0, ident)
			rt.Mem.Write16(p+8, uint16(filter))
			rt.Mem.Write16(p+10, flags)
			rt.Mem.Write32(p+12, fflags)
			rt.Mem.Write64(p+16, uint64(data))
			rt.Mem.Write64(p+24, udata)
			if is64 {
				rt.Mem.Write64(p+32, 0)
				rt.Mem.Write64(p+40, 0)
			}
		}

		outCount := 0
		usedReceipt := false
		now := time.Now()
		kq.mu.Lock()
		for i := 0; i < nchanges; i++ {
			cp := changelist + uint64(i)*stride
			ident := rt.Mem.Read64(cp + 0)
			filter := int16(rt.Mem.Read16(cp + 8))
			flags := rt.Mem.Read16(cp + 10)
			fflags := rt.Mem.Read32(cp + 12)
			data := int64(rt.Mem.Read64(cp + 16))
			udata := rt.Mem.Read64(cp + 24)

			key := kqKey{ident: ident, filter: filter}
			errCode := int64(0)

			if (flags & darwinEvDelete) != 0 {
				delete(kq.regs, key)
			} else if (flags & darwinEvAdd) != 0 {
				reg := kq.regs[key]
				if reg == nil {
					reg = &kqReg{ident: ident, filter: filter}
					kq.regs[key] = reg
				}
				reg.flags = flags &^ (darwinEvAdd | darwinEvReceipt | darwinEvEnable | darwinEvDisable)
				reg.fflags = fflags
				reg.data = data
				reg.udata = udata
				reg.oneshot = (flags & darwinEvOneshot) != 0
				reg.clear = (flags & darwinEvClear) != 0
				reg.disabled = (flags & darwinEvDisable) != 0
				reg.lastGen = 0 // arm edge-triggered delivery on EV_ADD
				if filter == darwinEvfiltTimer {
					unit := time.Millisecond
					if (fflags & darwinNoteSeconds) != 0 {
						unit = time.Second
					} else if (fflags & darwinNoteUSeconds) != 0 {
						unit = time.Microsecond
					} else if (fflags & darwinNoteNSeconds) != 0 {
						unit = time.Nanosecond
					}
					if (fflags & darwinNoteAbsolute) != 0 {
						reg.nextFire = time.Unix(0, data*int64(unit))
						reg.oneshot = true
					} else {
						d := time.Duration(data) * unit
						if d <= 0 {
							d = time.Millisecond
						}
						reg.period = d
						reg.nextFire = now.Add(d)
					}
				}
				if filter == darwinEvfiltUser && (fflags&darwinNoteTrigger) != 0 {
					reg.triggered = true
					if e.WakeWorkers != nil {
						e.WakeWorkers(1, true)
					}
				}
			} else {
				reg := kq.regs[key]
				if reg != nil {
					if (flags & darwinEvEnable) != 0 {
						reg.disabled = false
					}
					if (flags & darwinEvDisable) != 0 {
						reg.disabled = true
					}
					if udata != 0 {
						reg.udata = udata
					}
					if filter == darwinEvfiltUser && (fflags&darwinNoteTrigger) != 0 {
						reg.triggered = true
						if e.WakeWorkers != nil {
							e.WakeWorkers(1, true)
						}
					}
				} else if filter == darwinEvfiltUser && (fflags&darwinNoteTrigger) != 0 {
					errCode = darwinENOENT
				}
			}

			if (flags & darwinEvReceipt) != 0 {
				usedReceipt = true
				if eventlist != 0 && outCount < nevents {
					writeEv(outCount, ident, filter, darwinEvError, 0, errCode, udata)
					outCount++
				}
			}
		}
		kq.mu.Unlock()

		if nevents <= 0 || eventlist == 0 || usedReceipt {
			rt.CPU.X[0] = uint64(outCount)
			return
		}

		pollKqueueOnce := func() int {
			cnt := outCount
			now := time.Now()
			kq.mu.Lock()
			defer kq.mu.Unlock()
			var toDelete []kqKey
			for key, reg := range kq.regs {
				if cnt >= nevents {
					break
				}
				if reg.disabled {
					continue
				}
				switch reg.filter {
				case darwinEvfiltUser:
					if reg.triggered {
						writeEv(cnt, reg.ident, reg.filter, reg.flags, 0, 0, reg.udata)
						cnt++
						if reg.clear {
							reg.triggered = false
						}
						if reg.oneshot {
							toDelete = append(toDelete, key)
						}
					}
				case darwinEvfiltTimer:
					if !now.Before(reg.nextFire) {
						writeEv(cnt, reg.ident, reg.filter, reg.flags, 0, 1, reg.udata)
						cnt++
						if reg.oneshot {
							toDelete = append(toDelete, key)
						} else if reg.period > 0 {
							reg.nextFire = now.Add(reg.period)
						}
					}
				case darwinEvfiltRead:
					fent := e.getPosixFD(int32(reg.ident))
					if fent == nil {
						continue
					}
					if fent.sock != nil {
						s := fent.sock
						s.mu.Lock()
						evFlags := reg.flags
						evFFlags := uint32(0)
						avail := int64(0)
						ready := false
						if s.sockType == darwinSockDgram {
							if len(s.rxDgrams) > 0 {
								avail = int64(len(s.rxDgrams[0].Data))
								ready = true
							} else if s.closed || s.eof {
								evFlags |= darwinEvEOF
								ready = true
							}
						} else if s.listening {
							if pend := s.sharedLn.pendingCount(); pend > 0 {
								avail = int64(pend)
								ready = true
							}
						} else {
							if len(s.rxBuf) > 0 {
								avail = int64(len(s.rxBuf))
								ready = true
							}
							if s.eof || s.closed || s.connectErr != 0 {
								evFlags |= darwinEvEOF
								evFFlags = uint32(s.connectErr)
								ready = true
							}
						}
						rgen := s.readGen
						s.mu.Unlock()
						if ready && (!reg.clear || avail > 0 || rgen != reg.lastGen) {
							reg.lastGen = rgen
							writeEv(cnt, reg.ident, reg.filter, evFlags, evFFlags, avail, reg.udata)
							cnt++
							if reg.oneshot {
								toDelete = append(toDelete, key)
							}
						}
					} else if fent.pipe != nil {
						fent.pipe.mu.Lock()
						avail := int64(len(fent.pipe.buf))
						closed := fent.pipe.closed
						rgen := fent.pipe.readGen
						fent.pipe.mu.Unlock()
						if (avail > 0 || closed) && (!reg.clear || avail > 0 || rgen != reg.lastGen) {
							reg.lastGen = rgen
							evFlags := reg.flags
							if closed {
								evFlags |= darwinEvEOF
							}
							writeEv(cnt, reg.ident, reg.filter, evFlags, 0, avail, reg.udata)
							cnt++
							if reg.oneshot {
								toDelete = append(toDelete, key)
							}
						}
					}
				case darwinEvfiltWrite:
					fent := e.getPosixFD(int32(reg.ident))
					if fent == nil {
						continue
					}
					if fent.sock != nil {
						s := fent.sock
						s.mu.Lock()
						evFlags := reg.flags
						evFFlags := uint32(0)
						ready := false
						if s.sockType == darwinSockDgram {
							ready = !s.closed
						} else if s.connected {
							ready = true
						} else if s.connectErr != 0 || s.closed {
							ready = true
							evFlags |= darwinEvEOF
							evFFlags = uint32(s.connectErr)
						}
						wgen := s.writeGen
						s.mu.Unlock()
						if ready && (!reg.clear || wgen != reg.lastGen) {
							reg.lastGen = wgen
							writeEv(cnt, reg.ident, reg.filter, evFlags, evFFlags, 32768, reg.udata)
							cnt++
							if reg.oneshot {
								toDelete = append(toDelete, key)
							}
						}
					} else if fent.pipe != nil {
						if !reg.clear || reg.lastGen == 0 {
							reg.lastGen = 1
							writeEv(cnt, reg.ident, reg.filter, reg.flags, 0, 32768, reg.udata)
							cnt++
							if reg.oneshot {
								toDelete = append(toDelete, key)
							}
						}
					}
				}
			}
			for _, k := range toDelete {
				delete(kq.regs, k)
			}
			return cnt
		}

		n := pollKqueueOnce()
		if n > 0 {
			rt.CPU.X[0] = uint64(n)
			return
		}

		// Non-blocking poll check (timeout == {0, 0})
		maxWaitMs := 4
		if timeoutPtr != 0 {
			sec := int64(rt.Mem.Read64(timeoutPtr))
			nsec := int64(rt.Mem.Read64(timeoutPtr + 8))
			if sec == 0 && nsec == 0 {
				rt.CPU.X[0] = 0
				return
			}
			totMs := int(sec*1000 + nsec/1_000_000)
			if totMs < maxWaitMs {
				maxWaitMs = totMs
			}
		}
		if atomic.LoadInt32(&e.activeNetOps) > 0 && maxWaitMs > 0 {
			time.Sleep(2 * time.Millisecond)
			if n = pollKqueueOnce(); n > 0 {
				rt.CPU.X[0] = uint64(n)
				return
			}
		}
		rt.CPU.X[0] = 0
		if e.ParkCurrentWorker != nil {
			e.ParkCurrentWorker(1)
		}
	}

	rt.RegisterSymbol("_kevent", func(rt *objc.Runtime) { runKevent(rt, false) })
	rt.RegisterSymbol("_kevent64", func(rt *objc.Runtime) { runKevent(rt, true) })
}
