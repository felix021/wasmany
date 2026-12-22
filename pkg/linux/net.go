package linux

import (
	"encoding/binary"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/felix021/wasmany/pkg/cpu/x86"
	"github.com/felix021/wasmany/pkg/netbus"
)

const (
	linuxAFInet     = 2
	linuxAFInet6    = 10
	linuxSockStream = 1
	linuxSockDgram  = 2
	linuxONonBlock  = 0x800

	linuxEALREADY     = 114
	linuxEINPROGRESS  = 115
	linuxENOTCONN     = 107
	linuxEAFNOSUPPORT = 97
	linuxEADDRINUSE   = 98
	linuxENETUNREACH  = 101
	linuxECONNREFUSED = 111
	linuxEISCONN      = 106
	linuxEPIPE        = 32

	linuxSOLSocket = 1
	linuxSOError   = 4
	linuxSOType    = 3
)

type linuxAccepted struct {
	conn netbus.NetConn
	host string
	port int
}

type linuxSocket struct {
	mu         sync.Mutex
	domain     int
	sockType   int
	nonBlock   bool
	connecting bool
	connected  bool
	listening  bool
	connectErr int32
	peerHost   string
	peerPort   int
	peerIP     uint32
	localPort  int
	closed     bool
	eof        bool

	tcpConn     netbus.NetConn
	rxBuf       []byte
	tcpListener netbus.TCPListener
	acceptQueue []linuxAccepted

	udpConn  netbus.UDPConn
	rxDgrams []netbus.UDPPacket
}

func (s *linuxSocket) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	tc := s.tcpConn
	tl := s.tcpListener
	uc := s.udpConn
	queued := s.acceptQueue
	s.acceptQueue = nil
	s.rxBuf = nil
	s.rxDgrams = nil
	s.mu.Unlock()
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

func (r *Runtime) ensureNetDialer() netbus.Dialer {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.NetDialer == nil {
		r.NetDialer = netbus.NewDefaultDialer("")
	}
	if r.dnsHostIP == nil {
		r.dnsHostIP = make(map[string]uint32)
		r.dnsIPHost = make(map[uint32]string)
		r.nextSynthIP = 0xC6120001
	}
	return r.NetDialer
}

func (r *Runtime) hostToIPv4(host string) uint32 {
	_ = r.ensureNetDialer()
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
	r.mu.Lock()
	defer r.mu.Unlock()
	if ip, ok := r.dnsHostIP[h]; ok {
		return ip
	}
	const (
		maxLinuxDNSEntries = 1024
		synthIPMin         = uint32(0xC6120001) // 198.18.0.1 (RFC 2544 198.18.0.0/15)
		synthIPMax         = uint32(0xC613FFFE) // 198.19.255.254
	)
	for len(r.dnsHostIP) >= maxLinuxDNSEntries {
		if len(r.dnsFIFO) > 0 {
			oldHost := r.dnsFIFO[0]
			r.dnsFIFO = r.dnsFIFO[1:]
			if len(r.dnsFIFO) == 0 {
				r.dnsFIFO = nil
			}
			if oldIP, exists := r.dnsHostIP[oldHost]; exists {
				delete(r.dnsHostIP, oldHost)
				delete(r.dnsIPHost, oldIP)
			}
			continue
		}
		for oldHost, oldIP := range r.dnsHostIP {
			delete(r.dnsHostIP, oldHost)
			delete(r.dnsIPHost, oldIP)
			break
		}
	}
	if r.nextSynthIP < synthIPMin || r.nextSynthIP > synthIPMax {
		r.nextSynthIP = synthIPMin
	}
	ip := r.nextSynthIP
	for {
		if _, used := r.dnsIPHost[ip]; !used {
			break
		}
		ip++
		if ip > synthIPMax {
			ip = synthIPMin
		}
	}
	r.nextSynthIP = ip + 1
	if r.nextSynthIP > synthIPMax {
		r.nextSynthIP = synthIPMin
	}
	r.dnsHostIP[h] = ip
	r.dnsIPHost[ip] = h
	r.dnsFIFO = append(r.dnsFIFO, h)
	return ip
}

func (r *Runtime) ipv4ToHost(ip uint32) string {
	if ip == 0 || (ip>>24) == 127 {
		return "127.0.0.1"
	}
	r.mu.Lock()
	h, ok := r.dnsIPHost[ip]
	r.mu.Unlock()
	if ok {
		return h
	}
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], ip)
	return net.IP(b[:]).String()
}

func (r *Runtime) sysErr(code int64) uint64 {
	if r.Mode64 {
		return negErrno(code)
	}
	return negErrno32(int32(code))
}

func (r *Runtime) parseLinuxSockaddr(addrPtr uint64, addrLen uint32) (host string, port int, ip4 uint32, ok bool) {
	if addrPtr == 0 || addrLen < 4 {
		return "", 0, 0, false
	}
	fam := int(r.Mem.Read16(addrPtr))
	switch fam {
	case linuxAFInet:
		if addrLen < 8 {
			return "", 0, 0, false
		}
		b := r.Mem.ReadBytes(addrPtr+2, 6)
		port = int(binary.BigEndian.Uint16(b[0:2]))
		ip4 = binary.BigEndian.Uint32(b[2:6])
		return r.ipv4ToHost(ip4), port, ip4, true
	case linuxAFInet6:
		if addrLen < 24 {
			return "", 0, 0, false
		}
		b := r.Mem.ReadBytes(addrPtr+2, 2)
		port = int(binary.BigEndian.Uint16(b))
		ip6 := net.IP(r.Mem.ReadBytes(addrPtr+8, 16))
		if ip6.IsLoopback() || ip6.IsUnspecified() {
			return "127.0.0.1", port, 0x7f000001, true
		}
		if v4 := ip6.To4(); v4 != nil {
			ip4 = binary.BigEndian.Uint32(v4)
			return r.ipv4ToHost(ip4), port, ip4, true
		}
		return ip6.String(), port, 0, true
	}
	return "", 0, 0, false
}

func (r *Runtime) writeLinuxSockaddrIn(addrPtr, lenPtr uint64, ip4 uint32, port int) {
	if addrPtr == 0 {
		return
	}
	maxLen := uint32(16)
	if lenPtr != 0 {
		maxLen = r.Mem.Read32(lenPtr)
		r.Mem.Write32(lenPtr, 16)
	}
	var raw [16]byte
	binary.LittleEndian.PutUint16(raw[0:2], linuxAFInet)
	binary.BigEndian.PutUint16(raw[2:4], uint16(port))
	binary.BigEndian.PutUint32(raw[4:8], ip4)
	n := int(maxLen)
	if n > 16 {
		n = 16
	}
	if n > 0 {
		r.Mem.WriteBytes(addrPtr, raw[:n])
	}
}

const (
	linuxMaxTCPRxBuf    = 4 << 20
	linuxMaxAcceptQueue = 128
	linuxMaxSendBytes   = 4 << 20
	linuxMaxPollFDs     = 4096
)

func (r *Runtime) startLinuxTCPRx(s *linuxSocket, c netbus.NetConn) {
	go func() {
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
				if len(s.rxBuf)+len(chunk) <= linuxMaxTCPRxBuf {
					s.rxBuf = append(s.rxBuf, chunk...)
				} else if len(s.rxBuf) < linuxMaxTCPRxBuf {
					s.rxBuf = append(s.rxBuf, chunk[:linuxMaxTCPRxBuf-len(s.rxBuf)]...)
				}
				s.mu.Unlock()
			}
			if err != nil {
				s.mu.Lock()
				s.eof = true
				s.mu.Unlock()
				return
			}
		}
	}()
}

func (r *Runtime) startLinuxUDPRx(s *linuxSocket, uc netbus.UDPConn) {
	go func() {
		for {
			pkt, err := uc.RecvFrom()
			if err != nil {
				s.mu.Lock()
				s.eof = true
				s.mu.Unlock()
				return
			}
			s.mu.Lock()
			if len(s.rxDgrams) < 256 {
				s.rxDgrams = append(s.rxDgrams, pkt)
			}
			s.mu.Unlock()
		}
	}()
}

func (r *Runtime) posixSocket(domain, rawType, proto int) uint64 {
	_ = proto
	sockType := rawType & 0x0f
	if domain != linuxAFInet && domain != linuxAFInet6 {
		return r.sysErr(linuxEAFNOSUPPORT)
	}
	if sockType != linuxSockStream && sockType != linuxSockDgram {
		sockType = linuxSockStream
	}
	nb := (rawType & linuxONonBlock) != 0
	s := &linuxSocket{domain: domain, sockType: sockType, nonBlock: nb}
	r.mu.Lock()
	fd := r.nextFD
	r.nextFD++
	flags := 0
	if nb {
		flags = linuxONonBlock
	}
	r.fds[fd] = &openFD{kind: fdSocket, flags: flags, sock: s}
	r.mu.Unlock()
	return uint64(fd)
}

func (r *Runtime) getSocket(fd int) (*openFD, *linuxSocket) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ofd := r.fds[fd]
	if ofd == nil || ofd.sock == nil {
		return nil, nil
	}
	return ofd, ofd.sock
}

func (r *Runtime) posixConnect(fd int, addrPtr uint64, addrLen uint32) uint64 {
	ofd, s := r.getSocket(fd)
	if s == nil {
		return r.sysErr(linuxEBADF)
	}
	host, port, ip4, ok := r.parseLinuxSockaddr(addrPtr, addrLen)
	if !ok {
		return r.sysErr(linuxEINVAL)
	}
	dialer := r.ensureNetDialer()
	s.mu.Lock()
	s.peerHost = host
	s.peerPort = port
	s.peerIP = ip4
	if s.sockType == linuxSockDgram {
		s.connected = true
		uc := s.udpConn
		lp := s.localPort
		s.mu.Unlock()
		if uc == nil {
			if nuc, err := dialer.OpenUDP(lp); err == nil {
				s.mu.Lock()
				if s.udpConn == nil {
					s.udpConn = nuc
					r.startLinuxUDPRx(s, nuc)
				} else {
					_ = nuc.Close()
				}
				s.mu.Unlock()
			}
		}
		return 0
	}
	if s.connected {
		s.mu.Unlock()
		return r.sysErr(linuxEISCONN)
	}
	nb := s.nonBlock || (ofd.flags&linuxONonBlock) != 0
	if nb {
		if s.connecting {
			s.mu.Unlock()
			return r.sysErr(linuxEALREADY)
		}
		s.connecting = true
		s.connectErr = 0
		s.mu.Unlock()
		go func() {
			conn, err := dialer.DialTCP(host, port)
			s.mu.Lock()
			s.connecting = false
			if err != nil || s.closed {
				if conn != nil {
					_ = conn.Close()
				}
				s.connectErr = linuxECONNREFUSED
				s.mu.Unlock()
				return
			}
			s.tcpConn = conn
			s.connected = true
			s.mu.Unlock()
			r.startLinuxTCPRx(s, conn)
		}()
		return r.sysErr(linuxEINPROGRESS)
	}
	s.mu.Unlock()
	conn, err := dialer.DialTCP(host, port)
	if err != nil {
		return r.sysErr(linuxECONNREFUSED)
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = conn.Close()
		return r.sysErr(linuxEBADF)
	}
	s.tcpConn = conn
	s.connected = true
	s.mu.Unlock()
	r.startLinuxTCPRx(s, conn)
	return 0
}

func (r *Runtime) posixBind(fd int, addrPtr uint64, addrLen uint32) uint64 {
	_, s := r.getSocket(fd)
	if s == nil {
		return r.sysErr(linuxEBADF)
	}
	_, port, _, ok := r.parseLinuxSockaddr(addrPtr, addrLen)
	if !ok {
		return r.sysErr(linuxEINVAL)
	}
	dialer := r.ensureNetDialer()
	s.mu.Lock()
	s.localPort = port
	isUDP := s.sockType == linuxSockDgram
	hasUDP := s.udpConn != nil
	s.mu.Unlock()
	if isUDP && !hasUDP {
		uc, err := dialer.OpenUDP(port)
		if err != nil {
			return r.sysErr(linuxEADDRINUSE)
		}
		s.mu.Lock()
		if s.closed || s.udpConn != nil {
			s.mu.Unlock()
			_ = uc.Close()
			return 0
		}
		s.udpConn = uc
		s.mu.Unlock()
		r.startLinuxUDPRx(s, uc)
	}
	return 0
}

func (r *Runtime) posixListen(fd int) uint64 {
	_, s := r.getSocket(fd)
	if s == nil {
		return r.sysErr(linuxEBADF)
	}
	dialer := r.ensureNetDialer()
	s.mu.Lock()
	lp := s.localPort
	if s.listening {
		s.mu.Unlock()
		return 0
	}
	s.mu.Unlock()
	ln, err := dialer.ListenTCP(lp)
	if err != nil {
		return r.sysErr(linuxEADDRINUSE)
	}
	s.mu.Lock()
	if s.closed || s.listening {
		s.mu.Unlock()
		_ = ln.Close()
		return 0
	}
	s.tcpListener = ln
	s.localPort = ln.Port()
	s.listening = true
	s.mu.Unlock()
	go func() {
		for {
			c, h, p, err := ln.Accept()
			if err != nil {
				return
			}
			s.mu.Lock()
			if s.closed {
				s.mu.Unlock()
				_ = c.Close()
				return
			}
			if len(s.acceptQueue) >= linuxMaxAcceptQueue {
				s.mu.Unlock()
				_ = c.Close()
				continue
			}
			s.acceptQueue = append(s.acceptQueue, linuxAccepted{conn: c, host: h, port: p})
			s.mu.Unlock()
		}
	}()
	return 0
}

func (r *Runtime) posixAccept(fd int, addrPtr, lenPtr uint64, flags int) uint64 {
	ofd, s := r.getSocket(fd)
	if s == nil {
		return r.sysErr(linuxEBADF)
	}
	nb := s.nonBlock || (ofd.flags&linuxONonBlock) != 0
	var ac linuxAccepted
	found := false
	for tries := 0; tries < 200; tries++ {
		s.mu.Lock()
		if len(s.acceptQueue) > 0 {
			ac = s.acceptQueue[0]
			s.acceptQueue = s.acceptQueue[1:]
			found = true
		}
		s.mu.Unlock()
		if found || nb {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !found {
		return r.sysErr(linuxEAGAIN)
	}
	peerIP := r.hostToIPv4(ac.host)
	childNB := (flags & linuxONonBlock) != 0
	cs := &linuxSocket{
		domain:    linuxAFInet,
		sockType:  linuxSockStream,
		nonBlock:  childNB,
		connected: true,
		peerHost:  ac.host,
		peerPort:  ac.port,
		peerIP:    peerIP,
		tcpConn:   ac.conn,
	}
	r.startLinuxTCPRx(cs, ac.conn)
	if addrPtr != 0 {
		r.writeLinuxSockaddrIn(addrPtr, lenPtr, peerIP, ac.port)
	}
	r.mu.Lock()
	nfd := r.nextFD
	r.nextFD++
	r.fds[nfd] = &openFD{kind: fdSocket, flags: flags, sock: cs}
	r.mu.Unlock()
	return uint64(nfd)
}

func (r *Runtime) socketSendBytes(ofd *openFD, s *linuxSocket, payload []byte, dstHost string, dstPort int) uint64 {
	dialer := r.ensureNetDialer()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return r.sysErr(linuxEPIPE)
	}
	if s.sockType == linuxSockDgram {
		if dstHost == "" {
			dstHost = s.peerHost
			dstPort = s.peerPort
		}
		uc := s.udpConn
		lp := s.localPort
		s.mu.Unlock()
		if dstHost == "" || dstPort <= 0 {
			return r.sysErr(linuxENOTCONN)
		}
		if uc == nil {
			var err error
			uc, err = dialer.OpenUDP(lp)
			if err != nil {
				return r.sysErr(linuxENETUNREACH)
			}
			s.mu.Lock()
			if s.udpConn == nil {
				s.udpConn = uc
				r.startLinuxUDPRx(s, uc)
			} else {
				_ = uc.Close()
				uc = s.udpConn
			}
			s.mu.Unlock()
		}
		n, err := uc.SendTo(payload, dstHost, dstPort)
		if err != nil {
			return r.sysErr(linuxENETUNREACH)
		}
		return uint64(n)
	}
	if s.connecting {
		nb := s.nonBlock || (ofd.flags&linuxONonBlock) != 0
		s.mu.Unlock()
		if nb {
			return r.sysErr(linuxEAGAIN)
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
	if s.connectErr != 0 {
		ce := int64(s.connectErr)
		s.mu.Unlock()
		return r.sysErr(ce)
	}
	if !s.connected || s.tcpConn == nil {
		s.mu.Unlock()
		return r.sysErr(linuxENOTCONN)
	}
	tc := s.tcpConn
	s.mu.Unlock()
	n, err := tc.Write(payload)
	if err != nil {
		return r.sysErr(linuxEPIPE)
	}
	return uint64(n)
}

func (r *Runtime) socketRecvBytes(ofd *openFD, s *linuxSocket, bufAddr, count uint64, addrPtr, lenPtr uint64) uint64 {
	if int64(count) < 0 {
		return r.sysErr(linuxEINVAL)
	}
	if count == 0 {
		return 0
	}
	reqLen := int(min(count, uint64(linuxMaxTCPRxBuf)))
	nb := s.nonBlock || (ofd.flags&linuxONonBlock) != 0
	if s.sockType == linuxSockDgram {
		for tries := 0; tries < 100; tries++ {
			s.mu.Lock()
			if len(s.rxDgrams) > 0 {
				pkt := s.rxDgrams[0]
				s.rxDgrams = s.rxDgrams[1:]
				s.mu.Unlock()
				n := min(reqLen, len(pkt.Data))
				r.Mem.WriteBytes(bufAddr, pkt.Data[:n])
				if addrPtr != 0 && pkt.Host != "" {
					r.writeLinuxSockaddrIn(addrPtr, lenPtr, r.hostToIPv4(pkt.Host), pkt.Port)
				}
				return uint64(n)
			}
			closed := s.closed || s.eof
			s.mu.Unlock()
			if closed {
				return 0
			}
			if nb {
				return r.sysErr(linuxEAGAIN)
			}
			time.Sleep(2 * time.Millisecond)
		}
		return r.sysErr(linuxEAGAIN)
	}
	for tries := 0; tries < 250; tries++ {
		s.mu.Lock()
		if len(s.rxBuf) > 0 {
			n := min(reqLen, len(s.rxBuf))
			out := append([]byte(nil), s.rxBuf[:n]...)
			if n == len(s.rxBuf) {
				s.rxBuf = nil
			} else {
				s.rxBuf = s.rxBuf[n:]
			}
			ph, pp := s.peerHost, s.peerPort
			s.mu.Unlock()
			r.Mem.WriteBytes(bufAddr, out)
			if addrPtr != 0 && ph != "" {
				r.writeLinuxSockaddrIn(addrPtr, lenPtr, r.hostToIPv4(ph), pp)
			}
			return uint64(n)
		}
		if s.connectErr != 0 {
			ce := int64(s.connectErr)
			s.mu.Unlock()
			return r.sysErr(ce)
		}
		if s.eof || s.closed {
			s.mu.Unlock()
			return 0
		}
		if !s.connected && !s.connecting {
			s.mu.Unlock()
			return r.sysErr(linuxENOTCONN)
		}
		s.mu.Unlock()
		if nb {
			return r.sysErr(linuxEAGAIN)
		}
		time.Sleep(2 * time.Millisecond)
	}
	return r.sysErr(linuxEAGAIN)
}

func (r *Runtime) posixSendto(fd int, bufAddr, length uint64, addrPtr uint64, addrLen uint32) uint64 {
	ofd, s := r.getSocket(fd)
	if s == nil {
		return r.sysErr(linuxEBADF)
	}
	if int64(length) < 0 {
		return r.sysErr(linuxEINVAL)
	}
	if length > linuxMaxSendBytes {
		length = linuxMaxSendBytes
	}
	dstHost, dstPort := "", 0
	if addrPtr != 0 {
		if h, p, _, ok := r.parseLinuxSockaddr(addrPtr, addrLen); ok {
			dstHost, dstPort = h, p
		}
	}
	payload := r.Mem.ReadBytes(bufAddr, length)
	return r.socketSendBytes(ofd, s, payload, dstHost, dstPort)
}

func (r *Runtime) posixRecvfrom(fd int, bufAddr, length uint64, addrPtr, lenPtr uint64) uint64 {
	ofd, s := r.getSocket(fd)
	if s == nil {
		return r.sysErr(linuxEBADF)
	}
	return r.socketRecvBytes(ofd, s, bufAddr, length, addrPtr, lenPtr)
}

func (r *Runtime) posixGetsockopt(fd, level, optname int, valPtr, lenPtr uint64) uint64 {
	_, s := r.getSocket(fd)
	if s == nil {
		return r.sysErr(linuxEBADF)
	}
	val := int32(0)
	s.mu.Lock()
	if level == linuxSOLSocket {
		switch optname {
		case linuxSOError:
			val = s.connectErr
			s.connectErr = 0
		case linuxSOType:
			val = int32(s.sockType)
		}
	}
	s.mu.Unlock()
	if valPtr != 0 {
		r.Mem.Write32(valPtr, uint32(val))
	}
	if lenPtr != 0 {
		r.Mem.Write32(lenPtr, 4)
	}
	return 0
}

func (r *Runtime) posixGetsockname(fd int, addrPtr, lenPtr uint64, peer bool) uint64 {
	_, s := r.getSocket(fd)
	if s == nil {
		return r.sysErr(linuxEBADF)
	}
	s.mu.Lock()
	if peer {
		ok := s.connected
		ip, port := s.peerIP, s.peerPort
		s.mu.Unlock()
		if !ok {
			return r.sysErr(linuxENOTCONN)
		}
		r.writeLinuxSockaddrIn(addrPtr, lenPtr, ip, port)
		return 0
	}
	lp := s.localPort
	if lp == 0 {
		lp = 50000 + fd
	}
	s.mu.Unlock()
	r.writeLinuxSockaddrIn(addrPtr, lenPtr, 0x7f000001, lp)
	return 0
}

func (r *Runtime) posixPoll(fdsPtr uint64, nfds int, timeoutMs int) uint64 {
	const (
		pollIn   = 0x0001
		pollOut  = 0x0004
		pollErr  = 0x0008
		pollHup  = 0x0010
		pollNval = 0x0020
	)
	check := func() int {
		if nfds <= 0 || fdsPtr == 0 {
			return 0
		}
		if nfds > linuxMaxPollFDs {
			nfds = linuxMaxPollFDs
		}
		ready := 0
		for i := 0; i < nfds; i++ {
			p := fdsPtr + uint64(i)*8
			fd := int(int32(r.Mem.Read32(p)))
			ev := int16(r.Mem.Read16(p + 4))
			if fd < 0 {
				r.Mem.Write16(p+6, 0)
				continue
			}
			r.mu.Lock()
			ofd := r.fds[fd]
			r.mu.Unlock()
			if ofd == nil {
				r.Mem.Write16(p+6, pollNval)
				ready++
				continue
			}
			var rev int16
			if ofd.sock != nil {
				s := ofd.sock
				s.mu.Lock()
				if s.connectErr != 0 {
					rev |= pollErr
				}
				if s.eof || s.closed {
					rev |= pollHup
				}
				if (ev & pollIn) != 0 {
					if s.sockType == linuxSockDgram && len(s.rxDgrams) > 0 {
						rev |= pollIn
					} else if s.listening && len(s.acceptQueue) > 0 {
						rev |= pollIn
					} else if len(s.rxBuf) > 0 || s.eof || s.closed {
						rev |= pollIn
					}
				}
				if (ev&pollOut) != 0 && (s.sockType == linuxSockDgram || s.connected || s.connectErr != 0) {
					rev |= pollOut
				}
				s.mu.Unlock()
			} else {
				rev = ev & (pollIn | pollOut)
			}
			r.Mem.Write16(p+6, uint16(rev))
			if rev != 0 {
				ready++
			}
		}
		return ready
	}
	n := check()
	if n == 0 && timeoutMs != 0 {
		wait := timeoutMs
		if wait < 0 || wait > 20 {
			wait = 8
		}
		for elapsed := 0; elapsed < wait; elapsed += 2 {
			time.Sleep(2 * time.Millisecond)
			if n = check(); n > 0 {
				break
			}
		}
	}
	return uint64(n)
}

// i386 socketcall(int call, unsigned long *args)
func (r *Runtime) posixSocketcall32(call int, argsPtr uint64) uint64 {
	arg := func(i int) uint64 {
		return uint64(r.Mem.Read32(argsPtr + uint64(i)*4))
	}
	switch call {
	case 1: // SYS_SOCKET
		return r.posixSocket(int(int32(arg(0))), int(int32(arg(1))), int(int32(arg(2))))
	case 2: // SYS_BIND
		return r.posixBind(int(int32(arg(0))), arg(1), uint32(arg(2)))
	case 3: // SYS_CONNECT
		return r.posixConnect(int(int32(arg(0))), arg(1), uint32(arg(2)))
	case 4: // SYS_LISTEN
		return r.posixListen(int(int32(arg(0))))
	case 5: // SYS_ACCEPT
		return r.posixAccept(int(int32(arg(0))), arg(1), arg(2), 0)
	case 6: // SYS_GETSOCKNAME
		return r.posixGetsockname(int(int32(arg(0))), arg(1), arg(2), false)
	case 7: // SYS_GETPEERNAME
		return r.posixGetsockname(int(int32(arg(0))), arg(1), arg(2), true)
	case 9: // SYS_SEND
		return r.posixSendto(int(int32(arg(0))), arg(1), arg(2), 0, 0)
	case 10: // SYS_RECV
		return r.posixRecvfrom(int(int32(arg(0))), arg(1), arg(2), 0, 0)
	case 11: // SYS_SENDTO
		return r.posixSendto(int(int32(arg(0))), arg(1), arg(2), arg(4), uint32(arg(5)))
	case 12: // SYS_RECVFROM
		return r.posixRecvfrom(int(int32(arg(0))), arg(1), arg(2), arg(4), arg(5))
	case 13: // SYS_SHUTDOWN
		if _, s := r.getSocket(int(int32(arg(0)))); s != nil {
			s.Close()
			return 0
		}
		return r.sysErr(linuxEBADF)
	case 14: // SYS_SETSOCKOPT
		return 0
	case 15: // SYS_GETSOCKOPT
		return r.posixGetsockopt(int(int32(arg(0))), int(int32(arg(1))), int(int32(arg(2))), arg(3), arg(4))
	case 18: // SYS_ACCEPT4
		return r.posixAccept(int(int32(arg(0))), arg(1), arg(2), int(arg(3)))
	}
	return r.sysErr(linuxENOSYS)
}

func (r *Runtime) handleNetLibcSym(c *x86.CPU, sym string) bool {
	retErrno := func(res uint64) {
		var signed int64
		if r.Mode64 {
			signed = int64(res)
		} else {
			signed = int64(int32(uint32(res)))
		}
		if signed < 0 {
			r.Mem.Write32(r.errnoAddr, uint32(-signed))
			r.cRet(c, ^uint64(0))
			return
		}
		r.cRet(c, res)
	}
	switch sym {
	case "socket":
		retErrno(r.posixSocket(int(int32(r.cArg(c, 0))), int(int32(r.cArg(c, 1))), int(int32(r.cArg(c, 2)))))
		return true
	case "connect":
		retErrno(r.posixConnect(int(int32(r.cArg(c, 0))), r.cArg(c, 1), uint32(r.cArg(c, 2))))
		return true
	case "bind":
		retErrno(r.posixBind(int(int32(r.cArg(c, 0))), r.cArg(c, 1), uint32(r.cArg(c, 2))))
		return true
	case "listen":
		retErrno(r.posixListen(int(int32(r.cArg(c, 0)))))
		return true
	case "accept":
		retErrno(r.posixAccept(int(int32(r.cArg(c, 0))), r.cArg(c, 1), r.cArg(c, 2), 0))
		return true
	case "accept4":
		retErrno(r.posixAccept(int(int32(r.cArg(c, 0))), r.cArg(c, 1), r.cArg(c, 2), int(r.cArg(c, 3))))
		return true
	case "send":
		retErrno(r.posixSendto(int(int32(r.cArg(c, 0))), r.cArg(c, 1), r.cArg(c, 2), 0, 0))
		return true
	case "sendto":
		retErrno(r.posixSendto(int(int32(r.cArg(c, 0))), r.cArg(c, 1), r.cArg(c, 2), r.cArg(c, 4), uint32(r.cArg(c, 5))))
		return true
	case "recv":
		retErrno(r.posixRecvfrom(int(int32(r.cArg(c, 0))), r.cArg(c, 1), r.cArg(c, 2), 0, 0))
		return true
	case "recvfrom":
		retErrno(r.posixRecvfrom(int(int32(r.cArg(c, 0))), r.cArg(c, 1), r.cArg(c, 2), r.cArg(c, 4), r.cArg(c, 5)))
		return true
	case "setsockopt":
		r.cRet(c, 0)
		return true
	case "getsockopt":
		retErrno(r.posixGetsockopt(int(int32(r.cArg(c, 0))), int(int32(r.cArg(c, 1))), int(int32(r.cArg(c, 2))), r.cArg(c, 3), r.cArg(c, 4)))
		return true
	case "getsockname":
		retErrno(r.posixGetsockname(int(int32(r.cArg(c, 0))), r.cArg(c, 1), r.cArg(c, 2), false))
		return true
	case "getpeername":
		retErrno(r.posixGetsockname(int(int32(r.cArg(c, 0))), r.cArg(c, 1), r.cArg(c, 2), true))
		return true
	case "shutdown":
		if _, s := r.getSocket(int(int32(r.cArg(c, 0)))); s != nil {
			s.Close()
			r.cRet(c, 0)
		} else {
			r.Mem.Write32(r.errnoAddr, linuxEBADF)
			r.cRet(c, ^uint64(0))
		}
		return true
	case "poll":
		r.cRet(c, r.posixPoll(r.cArg(c, 0), int(r.cArg(c, 1)), int(int32(r.cArg(c, 2)))))
		return true
	case "htons", "ntohs":
		v := uint16(r.cArg(c, 0))
		r.cRet(c, uint64((v>>8)|(v<<8)))
		return true
	case "htonl", "ntohl":
		v := uint32(r.cArg(c, 0))
		r.cRet(c, uint64(((v&0xff)<<24)|((v&0xff00)<<8)|((v>>8)&0xff00)|(v>>24)))
		return true
	case "inet_addr":
		s := r.Mem.ReadCString(r.cArg(c, 0))
		if ip := net.ParseIP(s); ip != nil {
			if ip4 := ip.To4(); ip4 != nil {
				r.cRet(c, uint64(binary.LittleEndian.Uint32(ip4)))
				return true
			}
		}
		r.cRet(c, 0xffffffff)
		return true
	case "inet_pton":
		af := int(r.cArg(c, 0))
		s := r.Mem.ReadCString(r.cArg(c, 1))
		dst := r.cArg(c, 2)
		ip := net.ParseIP(s)
		if af == linuxAFInet && ip != nil {
			if ip4 := ip.To4(); ip4 != nil {
				r.Mem.WriteBytes(dst, ip4)
				r.cRet(c, 1)
				return true
			}
		}
		if af == linuxAFInet6 && ip != nil {
			if ip6 := ip.To16(); ip6 != nil {
				r.Mem.WriteBytes(dst, ip6)
				r.cRet(c, 1)
				return true
			}
		}
		r.cRet(c, 0)
		return true
	case "inet_ntop":
		af := int(r.cArg(c, 0))
		src := r.cArg(c, 1)
		dst := r.cArg(c, 2)
		sz := int(r.cArg(c, 3))
		var str string
		if af == linuxAFInet {
			str = net.IP(r.Mem.ReadBytes(src, 4)).String()
		} else if af == linuxAFInet6 {
			str = net.IP(r.Mem.ReadBytes(src, 16)).String()
		}
		if str == "" || len(str)+1 > sz {
			r.cRet(c, 0)
			return true
		}
		r.Mem.WriteBytes(dst, append([]byte(str), 0))
		r.cRet(c, dst)
		return true
	case "getaddrinfo":
		nodePtr, servPtr, hintsPtr, resPtr := r.cArg(c, 0), r.cArg(c, 1), r.cArg(c, 2), r.cArg(c, 3)
		if resPtr == 0 {
			r.cRet(c, 4)
			return true
		}
		node := ""
		if nodePtr != 0 {
			node = r.Mem.ReadCString(nodePtr)
		}
		port := 0
		if servPtr != 0 {
			serv := r.Mem.ReadCString(servPtr)
			if serv == "http" {
				port = 80
			} else if serv == "https" {
				port = 443
			} else {
				port, _ = strconv.Atoi(serv)
			}
		}
		sockType := uint32(linuxSockStream)
		proto := uint32(6)
		if hintsPtr != 0 {
			st := r.Mem.Read32(hintsPtr + 8)
			pr := r.Mem.Read32(hintsPtr + 12)
			if st != 0 {
				sockType = st
			}
			if pr != 0 {
				proto = pr
			}
		}
		ip4 := r.hostToIPv4(node)
		sa := r.Mem.Calloc(1, 16)
		if sa == 0 {
			r.cRet(c, ^uint64(9)) // EAI_MEMORY (-10)
			return true
		}
		r.writeLinuxSockaddrIn(sa, 0, ip4, port)
		// glibc struct addrinfo:
		// 64-bit (48B): flags@0, family@4, socktype@8, proto@12, addrlen@16, ai_addr@24, ai_canonname@32, ai_next@40
		// 32-bit (32B): flags@0, family@4, socktype@8, proto@12, addrlen@16, ai_addr@20, ai_canonname@24, ai_next@28
		if r.Mode64 {
			ai := r.Mem.Calloc(1, 48)
			if ai == 0 {
				r.Mem.Free(sa)
				r.cRet(c, ^uint64(9)) // EAI_MEMORY (-10)
				return true
			}
			r.Mem.Write32(ai+4, linuxAFInet)
			r.Mem.Write32(ai+8, sockType)
			r.Mem.Write32(ai+12, proto)
			r.Mem.Write32(ai+16, 16)
			r.Mem.Write64(ai+24, sa)
			r.Mem.Write64(resPtr, ai)
		} else {
			ai := r.Mem.Calloc(1, 32)
			if ai == 0 {
				r.Mem.Free(sa)
				r.cRet(c, ^uint64(9)) // EAI_MEMORY (-10)
				return true
			}
			r.Mem.Write32(ai+4, linuxAFInet)
			r.Mem.Write32(ai+8, sockType)
			r.Mem.Write32(ai+12, proto)
			r.Mem.Write32(ai+16, 16)
			r.Mem.Write32(ai+20, uint32(sa))
			r.Mem.Write32(resPtr, uint32(ai))
		}
		r.cRet(c, 0)
		return true
	case "freeaddrinfo":
		cur := r.cArg(c, 0)
		for steps := 0; cur != 0 && steps < 64; steps++ {
			var sa, canon, next uint64
			if r.Mode64 {
				sa = r.Mem.Read64(cur + 24)
				canon = r.Mem.Read64(cur + 32)
				next = r.Mem.Read64(cur + 40)
			} else {
				sa = uint64(r.Mem.Read32(cur + 20))
				canon = uint64(r.Mem.Read32(cur + 24))
				next = uint64(r.Mem.Read32(cur + 28))
			}
			if sa != 0 {
				r.Mem.Free(sa)
			}
			if canon != 0 {
				r.Mem.Free(canon)
			}
			r.Mem.Free(cur)
			cur = next
		}
		r.cRet(c, 0)
		return true
	case "gai_strerror":
		p := r.Mem.Calloc(1, 16)
		r.Mem.WriteBytes(p, []byte("ok\x00"))
		r.cRet(c, p)
		return true
	}
	return false
}
