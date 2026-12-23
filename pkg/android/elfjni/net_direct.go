//go:build !(js && wasm)

package elfjni

import (
	"fmt"
	"net"
	"time"
)

// DirectNetDialer uses Go's native net package for real TCP and UDP connections (CLI/host mode).
type DirectNetDialer struct{}

func (DirectNetDialer) DialTCP(host string, port int) (NetConn, error) {
	return net.DialTimeout("tcp", net.JoinHostPort(host, fmt.Sprintf("%d", port)), 10*time.Second)
}

type directUDPConn struct {
	pc *net.UDPConn
}

func (d *directUDPConn) LocalPort() int {
	if d.pc == nil {
		return 0
	}
	if ua, ok := d.pc.LocalAddr().(*net.UDPAddr); ok {
		return ua.Port
	}
	return 0
}

func (d *directUDPConn) SendTo(data []byte, host string, port int) (int, error) {
	addr, err := net.ResolveUDPAddr("udp", net.JoinHostPort(host, fmt.Sprintf("%d", port)))
	if err != nil {
		return 0, err
	}
	return d.pc.WriteToUDP(data, addr)
}

func (d *directUDPConn) RecvFrom() (UDPPacket, error) {
	buf := make([]byte, 65535)
	n, addr, err := d.pc.ReadFromUDP(buf)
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
	return UDPPacket{
		Data: append([]byte(nil), buf[:n]...),
		Host: host,
		Port: port,
	}, nil
}

func (d *directUDPConn) Close() error {
	return d.pc.Close()
}

func (DirectNetDialer) OpenUDP(localPort int) (UDPConn, error) {
	pc, err := net.ListenUDP("udp", &net.UDPAddr{Port: localPort})
	if err != nil {
		return nil, err
	}
	return &directUDPConn{pc: pc}, nil
}

type directTCPListener struct {
	ln   *net.TCPListener
	port int
}

func (l *directTCPListener) Accept() (NetConn, string, int, error) {
	c, err := l.ln.AcceptTCP()
	if err != nil {
		return nil, "", 0, err
	}
	addr, _ := c.RemoteAddr().(*net.TCPAddr)
	host := "127.0.0.1"
	port := 0
	if addr != nil {
		host = addr.IP.String()
		port = addr.Port
	}
	return c, host, port, nil
}

func (l *directTCPListener) Port() int    { return l.port }
func (l *directTCPListener) Close() error { return l.ln.Close() }

func (DirectNetDialer) ListenTCP(port int) (TCPListener, error) {
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		return nil, err
	}
	actual := ln.Addr().(*net.TCPAddr).Port
	return &directTCPListener{ln: ln, port: actual}, nil
}
