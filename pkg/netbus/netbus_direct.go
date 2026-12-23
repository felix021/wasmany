//go:build !js

package netbus

import (
	"net"
	"strconv"
	"time"
)

type directDialer struct{}

func NewDefaultDialer(origin string) Dialer {
	return &directDialer{}
}

func (d *directDialer) SetAuthToken(token string) {}

func (d *directDialer) DialTCP(host string, port int) (NetConn, error) {
	return net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 10*time.Second)
}

type directTCPListener struct {
	ln *net.TCPListener
}

func (l *directTCPListener) Accept() (NetConn, string, int, error) {
	c, err := l.ln.AcceptTCP()
	if err != nil {
		return nil, "", 0, err
	}
	host := "127.0.0.1"
	port := 0
	if ta, ok := c.RemoteAddr().(*net.TCPAddr); ok {
		host = ta.IP.String()
		port = ta.Port
	}
	return c, host, port, nil
}

func (l *directTCPListener) Port() int {
	if ta, ok := l.ln.Addr().(*net.TCPAddr); ok {
		return ta.Port
	}
	return 0
}

func (l *directTCPListener) Close() error {
	return l.ln.Close()
}

func (d *directDialer) ListenTCP(port int) (TCPListener, error) {
	ln, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		return nil, err
	}
	return &directTCPListener{ln: ln}, nil
}

type directUDPConn struct {
	pc *net.UDPConn
}

func (u *directUDPConn) LocalPort() int {
	if u.pc == nil {
		return 0
	}
	if ua, ok := u.pc.LocalAddr().(*net.UDPAddr); ok {
		return ua.Port
	}
	return 0
}

func (u *directUDPConn) SendTo(data []byte, host string, port int) (int, error) {
	addr, err := net.ResolveUDPAddr("udp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return 0, err
	}
	return u.pc.WriteToUDP(data, addr)
}

func (u *directUDPConn) RecvFrom() (UDPPacket, error) {
	buf := make([]byte, 65536)
	n, addr, err := u.pc.ReadFromUDP(buf)
	if err != nil {
		return UDPPacket{}, err
	}
	host := ""
	port := 0
	if addr != nil {
		if v4 := addr.IP.To4(); v4 != nil {
			host = v4.String()
		} else {
			host = addr.IP.String()
		}
		port = addr.Port
	}
	return UDPPacket{Data: append([]byte(nil), buf[:n]...), Host: host, Port: port}, nil
}

func (u *directUDPConn) Close() error {
	return u.pc.Close()
}

func (d *directDialer) OpenUDP(localPort int) (UDPConn, error) {
	pc, err := net.ListenUDP("udp", &net.UDPAddr{Port: localPort})
	if err != nil {
		return nil, err
	}
	return &directUDPConn{pc: pc}, nil
}
