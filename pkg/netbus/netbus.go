package netbus

import (
	"net"
	"strings"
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

// UDPLocalPorter is implemented by UDPConn backends that allocate a concrete
// local ephemeral port when OpenUDP(0) is called.
type UDPLocalPorter interface {
	LocalPort() int
}

type TCPListener interface {
	Accept() (NetConn, string, int, error)
	Port() int
	Close() error
}

type Dialer interface {
	DialTCP(host string, port int) (NetConn, error)
	ListenTCP(port int) (TCPListener, error)
	OpenUDP(localPort int) (UDPConn, error)
	SetAuthToken(token string)
}

func IsLoopbackHost(host string) bool {
	h := strings.Trim(strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), ".")), "[]")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || h == "::1" || h == "0.0.0.0" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsUnspecified()
	}
	return false
}
