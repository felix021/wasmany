package elfjni

import (
	"encoding/binary"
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
	sockNonBlk  = 0x800  // O_NONBLOCK on Linux/Android AArch64
	sockCloexec = 0x80000

	errEINPROGRESS  = 115
	errENOTCONN     = 107
	errEAFNOSUPPORT = 97
	errEHOSTUNREACH = 113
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

type NetSocket struct {
	mu         sync.Mutex
	domain     int
	sockType   int // sockStream or sockDgram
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

	// TCP state
	tcpConn     NetConn
	rxBuf       []byte
	tcpListener TCPListener
	acceptQueue []acceptedConn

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
	tc := s.tcpConn
	tl := s.tcpListener
	uc := s.udpConn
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
}

func (s *NetSocket) readable() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sockType == sockStream {
		if s.listening {
			return len(s.acceptQueue) > 0 || s.closed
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

func (r *Runtime) hostToSyntheticIP(host string) uint32 {
	if ip := net.ParseIP(host); ip != nil {
		if ip4 := ip.To4(); ip4 != nil {
			return binary.BigEndian.Uint32(ip4)
		}
	}
	r.dnsMu.Lock()
	defer r.dnsMu.Unlock()
	if ip, ok := r.dnsHostIP[host]; ok {
		return ip
	}
	ip := r.nextDynIP
	r.nextDynIP++
	r.dnsHostIP[host] = ip
	r.dnsIPHost[ip] = host
	return ip
}

func (r *Runtime) ipToHost(ip uint32) string {
	r.dnsMu.Lock()
	if h, ok := r.dnsIPHost[ip]; ok {
		r.dnsMu.Unlock()
		return h
	}
	r.dnsMu.Unlock()
	return fmt.Sprintf("%d.%d.%d.%d", byte(ip>>24), byte(ip>>16), byte(ip>>8), byte(ip))
}

func (r *Runtime) parseSockaddr(addrPtr uint64, addrLen uint32) (host string, port int, ipU32 uint32, ok bool) {
	if addrPtr == 0 || addrLen < 8 {
		return "", 0, 0, false
	}
	fam := r.Mem.Read16(addrPtr)
	switch fam {
	case afInet:
		if addrLen < 8 {
			return "", 0, 0, false
		}
		pBE := r.Mem.Read16(addrPtr + 2)
		port = int((pBE>>8)&0xff | (pBE&0xff)<<8)
		b := r.Mem.ReadBytes(addrPtr+4, 4)
		if len(b) < 4 {
			return "", 0, 0, false
		}
		ipU32 = binary.BigEndian.Uint32(b)
		host = r.ipToHost(ipU32)
		return host, port, ipU32, true
	case afInet6:
		if addrLen < 24 {
			return "", 0, 0, false
		}
		pBE := r.Mem.Read16(addrPtr + 2)
		port = int((pBE>>8)&0xff | (pBE&0xff)<<8)
		b := r.Mem.ReadBytes(addrPtr+8, 16)
		if len(b) < 16 {
			return "", 0, 0, false
		}
		ip := net.IP(b)
		if ip4 := ip.To4(); ip4 != nil {
			ipU32 = binary.BigEndian.Uint32(ip4)
			host = r.ipToHost(ipU32)
			return host, port, ipU32, true
		}
		return ip.String(), port, 0, true
	}
	return "", 0, 0, false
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
	r.Mem.WriteBytes(addrPtr, buf[:maxLen])
}

func (r *Runtime) ensureUDPConn(s *NetSocket) error {
	s.mu.Lock()
	if s.udpConn != nil {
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
	s.udpConn = uc
	s.mu.Unlock()

	go func() {
		for {
			pkt, err := uc.RecvFrom()
			if err != nil {
				s.mu.Lock()
				s.closed = true
				s.mu.Unlock()
				r.signalIO()
				return
			}
			s.mu.Lock()
			s.rxDgrams = append(s.rxDgrams, pkt)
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
		s.mu.Unlock()
		r.signalIO()
		return fmt.Errorf("no network dialer")
	}
	r.log("[net/tcp] Dial %s:%d", host, port)
	conn, err := dialer.DialTCP(host, port)
	if err != nil {
		r.log("[net/tcp] Dial %s:%d failed: %v", host, port, err)
		s.mu.Lock()
		s.connecting = false
		s.connectErr = errECONNREFUSED
		s.mu.Unlock()
		r.signalIO()
		return err
	}
	r.log("[net/tcp] Connected %s:%d", host, port)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = conn.Close()
		return nil
	}
	s.tcpConn = conn
	s.peerHost = host
	s.peerPort = port
	s.peerIP = ipU32
	s.connecting = false
	s.connected = true
	s.connectErr = 0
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
				s.mu.Unlock()
				r.signalIO()
			}
			if err != nil {
				s.mu.Lock()
				s.eof = true
				s.mu.Unlock()
				r.signalIO()
				return
			}
		}
	}()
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
		if sockType == sockDgram {
			kind = "sock_udp"
		}
		flags := 0
		if nonBlk {
			flags |= sockNonBlk
		}
		s := &NetSocket{domain: domain, sockType: sockType, nonBlock: nonBlk}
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
		host, port, ipU32, ok := r.parseSockaddr(cpu.X[1], uint32(cpu.X[2]))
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
			s.connected = true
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
		nonBlk := s.nonBlock || (f.Flags&sockNonBlk) != 0
		s.connecting = true
		s.peerHost = host
		s.peerPort = port
		s.peerIP = ipU32
		s.mu.Unlock()
		if nonBlk {
			go func() { _ = r.startTCPConnect(s, host, port, ipU32) }()
			r.setErrno(cpu, errEINPROGRESS)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		if err := r.startTCPConnect(s, host, port, ipU32); err != nil {
			r.setErrno(cpu, errECONNREFUSED)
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
		_, port, _, _ := r.parseSockaddr(cpu.X[1], uint32(cpu.X[2]))
		f.Sock.mu.Lock()
		f.Sock.localPort = port
		f.Sock.mu.Unlock()
		if f.Sock.sockType == sockDgram {
			_ = r.ensureUDPConn(f.Sock)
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
		if ll, ok := r.NetDialer.(LoopbackListener); ok {
			f.Sock.mu.Lock()
			port := f.Sock.localPort
			already := f.Sock.tcpListener != nil
			f.Sock.mu.Unlock()
			if !already {
				ln, err := ll.ListenTCP(port)
				if err != nil {
					r.setErrno(cpu, errEACCES)
					cpu.X[0] = ^uint64(0)
					return nil
				}
				f.Sock.mu.Lock()
				f.Sock.tcpListener = ln
				f.Sock.localPort = ln.Port()
				f.Sock.listening = true
				f.Sock.mu.Unlock()
				go func(sock *NetSocket, l TCPListener) {
					for {
						c, h, p, err := l.Accept()
						if err != nil {
							return
						}
						sock.mu.Lock()
						closed := sock.closed
						if !closed {
							sock.acceptQueue = append(sock.acceptQueue, acceptedConn{conn: c, host: h, port: p})
						}
						sock.mu.Unlock()
						if closed {
							_ = c.Close()
							return
						}
						r.signalIO()
					}
				}(f.Sock, ln)
			}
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
		if len(f.Sock.acceptQueue) == 0 {
			f.Sock.mu.Unlock()
			r.setErrno(cpu, errEAGAIN)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		ac := f.Sock.acceptQueue[0]
		f.Sock.acceptQueue = f.Sock.acceptQueue[1:]
		dom := f.Sock.domain
		f.Sock.mu.Unlock()

		csock := &NetSocket{
			domain:    dom,
			sockType:  sockStream,
			nonBlock:  (flags & sockNonBlk) != 0,
			connected: true,
			peerHost:  ac.host,
			peerPort:  ac.port,
			peerIP:    r.hostToSyntheticIP(ac.host),
			tcpConn:   ac.conn,
		}
		r.startTCPReader(csock, ac.conn)
		cfd := r.allocFD(&VFSFile{Kind: "socket", Sock: csock})
		if cpu.X[1] != 0 && cpu.X[2] != 0 {
			r.writeSockaddrIn(cpu.X[1], cpu.X[2], csock.peerIP, csock.peerPort)
		}
		cpu.X[0] = uint64(cfd)
		return nil
	}
	r.regSym("accept", func(cpu *arm64.CPU) error { return doAccept(cpu, 0) })
	r.regSym("accept4", func(cpu *arm64.CPU) error { return doAccept(cpu, uint32(cpu.X[3])) })

	sockSend := func(cpu *arm64.CPU, fd int32, bufPtr, n uint64, dstAddr uint64, dstLen uint32) uint64 {
		f := r.getFD(fd)
		if f == nil || f.Sock == nil {
			r.setErrno(cpu, errEBADF)
			return ^uint64(0)
		}
		sl, ok := r.Mem.Slice(bufPtr, n)
		if !ok {
			r.setErrno(cpu, errEINVAL)
			return ^uint64(0)
		}
		data := make([]byte, len(sl))
		copy(data, sl)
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
			host, port, _, _ = r.parseSockaddr(dstAddr, dstLen)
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
		w, err := uc.SendTo(data, host, port)
		if err != nil {
			r.setErrno(cpu, errEIO)
			return ^uint64(0)
		}
		return uint64(w)
	}

	sockRecv := func(cpu *arm64.CPU, fd int32, bufPtr, n uint64, flags int32, srcAddr, srcLenPtr uint64) uint64 {
		f := r.getFD(fd)
		if f == nil || f.Sock == nil {
			r.setErrno(cpu, errEBADF)
			return ^uint64(0)
		}
		s := f.Sock
		const msgDontWait = 0x40
		for {
			s.mu.Lock()
			nonBlk := s.nonBlock || (f.Flags&sockNonBlk) != 0 || (flags&msgDontWait) != 0
			if s.sockType == sockStream {
				if len(s.rxBuf) > 0 {
					k := uint64(len(s.rxBuf))
					if k > n {
						k = n
					}
					if dst, ok := r.Mem.Slice(bufPtr, k); ok {
						copy(dst, s.rxBuf[:k])
					}
					s.rxBuf = s.rxBuf[k:]
					s.mu.Unlock()
					return k
				}
				if s.eof || s.closed {
					s.mu.Unlock()
					return 0
				}
				if s.connectErr != 0 {
					cerr := s.connectErr
					s.mu.Unlock()
					r.setErrno(cpu, cerr)
					return ^uint64(0)
				}
				s.mu.Unlock()
			} else {
				if len(s.rxDgrams) > 0 {
					pkt := s.rxDgrams[0]
					s.rxDgrams = s.rxDgrams[1:]
					s.mu.Unlock()
					k := uint64(len(pkt.Data))
					if k > n {
						k = n
					}
					if dst, ok := r.Mem.Slice(bufPtr, k); ok {
						copy(dst, pkt.Data[:k])
					}
					if srcAddr != 0 {
						ip := r.hostToSyntheticIP(pkt.Host)
						r.writeSockaddrIn(srcAddr, srcLenPtr, ip, pkt.Port)
					}
					return k
				}
				if s.closed {
					s.mu.Unlock()
					return 0
				}
				s.mu.Unlock()
			}
			if nonBlk {
				r.setErrno(cpu, errEAGAIN)
				return ^uint64(0)
			}
			ch := r.ioNotifyCh()
			select {
			case <-ch:
			case <-r.closedCh:
				return 0
			}
		}
	}

	r.regSym("send", func(cpu *arm64.CPU) error {
		cpu.X[0] = sockSend(cpu, int32(cpu.X[0]), cpu.X[1], cpu.X[2], 0, 0)
		return nil
	})
	r.regSym("sendto", func(cpu *arm64.CPU) error {
		cpu.X[0] = sockSend(cpu, int32(cpu.X[0]), cpu.X[1], cpu.X[2], cpu.X[4], uint32(cpu.X[5]))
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
		fd := int32(cpu.X[0])
		msgPtr := cpu.X[1]
		flags := int32(cpu.X[2])
		// struct msghdr on AArch64: msg_name(0), msg_namelen(8), msg_iov(16), msg_iovlen(24)
		msgName := r.Mem.Read64(msgPtr)
		iovPtr := r.Mem.Read64(msgPtr + 16)
		iovLen := r.Mem.Read64(msgPtr + 24)
		if iovLen == 0 || iovPtr == 0 {
			cpu.X[0] = 0
			return nil
		}
		bufPtr := r.Mem.Read64(iovPtr)
		bufLen := r.Mem.Read64(iovPtr + 8)
		cpu.X[0] = sockRecv(cpu, fd, bufPtr, bufLen, flags, msgName, msgPtr+8)
		return nil
	})

	r.regSym("setsockopt", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("getsockopt", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		level := int32(cpu.X[1])
		optname := int32(cpu.X[2])
		optval := cpu.X[3]
		optlen := cpu.X[4]
		f := r.getFD(fd)
		if level == 1 && optname == 4 { // SOL_SOCKET, SO_ERROR
			var ev uint32
			if f != nil && f.Sock != nil {
				f.Sock.mu.Lock()
				ev = uint32(f.Sock.connectErr)
				f.Sock.connectErr = 0
				f.Sock.mu.Unlock()
			}
			if optval != 0 {
				r.Mem.Write32(optval, ev)
			}
			if optlen != 0 {
				r.Mem.Write32(optlen, 4)
			}
		} else if optval != 0 {
			r.Mem.Write32(optval, 0)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("getsockname", func(cpu *arm64.CPU) error {
		f := r.getFD(int32(cpu.X[0]))
		port := 50000
		if f != nil && f.Sock != nil && f.Sock.localPort > 0 {
			port = f.Sock.localPort
		}
		r.writeSockaddrIn(cpu.X[1], cpu.X[2], 0x7f000001, port)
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
		f.Sock.mu.Lock()
		ip, port := f.Sock.peerIP, f.Sock.peerPort
		f.Sock.mu.Unlock()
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
		// Allocate sockaddr_in (16B) + addrinfo (48B on AArch64)
		sa := r.Mem.Calloc(1, 16)
		r.Mem.Write16(sa+0, afInet)
		r.Mem.Write16(sa+2, uint16((port>>8)&0xff|(port&0xff)<<8))
		r.Mem.Write8(sa+4, byte(ipU32>>24))
		r.Mem.Write8(sa+5, byte(ipU32>>16))
		r.Mem.Write8(sa+6, byte(ipU32>>8))
		r.Mem.Write8(sa+7, byte(ipU32))

		ai := r.Mem.Calloc(1, 48)
		r.Mem.Write32(ai+0, 0)                  // ai_flags
		r.Mem.Write32(ai+4, afInet)             // ai_family
		r.Mem.Write32(ai+8, uint32(sockType))   // ai_socktype
		r.Mem.Write32(ai+12, 0)                 // ai_protocol
		r.Mem.Write32(ai+16, 16)                // ai_addrlen
		r.Mem.Write64(ai+24, sa)                // ai_addr (offset 24 on Android Bionic AArch64? Wait: Bionic swaps ai_canonname & ai_addr? Let's check!)
		// CRITICAL: On Android Bionic (Linux/POSIX), struct addrinfo layout is:
		//   int ai_flags(0), ai_family(4), ai_socktype(8), ai_protocol(12), socklen_t ai_addrlen(16), pad(20),
		//   char *ai_canonname(24), struct sockaddr *ai_addr(32), struct addrinfo *ai_next(40)!!
		// Wait: glibc has ai_addr at 24 and ai_canonname at 32, WHEREAS Android Bionic has ai_canonname at 24 and ai_addr at 32!!
		// Let's write ai_canonname at 24 and ai_addr at 32 per Android Bionic NDK netdb.h!
		r.Mem.Write64(ai+24, r.Mem.AllocCString(node))
		r.Mem.Write64(ai+32, sa)
		r.Mem.Write64(ai+40, 0)

		if resOut != 0 {
			r.Mem.Write64(resOut, ai)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("freeaddrinfo", func(cpu *arm64.CPU) error { return nil })
	r.regSym("gai_strerror", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.Mem.AllocCString("address resolution error")
		return nil
	})
	r.regSym("getifaddrs", func(cpu *arm64.CPU) error {
		if cpu.X[0] != 0 {
			r.Mem.Write64(cpu.X[0], 0)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("freeifaddrs", func(cpu *arm64.CPU) error { return nil })
	r.regSym("if_nametoindex", func(cpu *arm64.CPU) error { cpu.X[0] = 1; return nil })
}
