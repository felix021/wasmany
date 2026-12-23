package server

import (
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/netbus"
)

func TestBracketedIPv6AndIPv4LoopbackHostDetection(t *testing.T) {
	for _, h := range []string{"localhost", "127.0.0.1", "[127.0.0.1]", "::1", "[::1]", "[0:0:0:0:0:0:0:1]", "[::ffff:127.0.0.1]"} {
		if !netbus.IsLoopbackHost(h) {
			t.Fatalf("expected IsLoopbackHost(%q) == true", h)
		}
	}
	for _, h := range []string{"example.com", "1.1.1.1", "[2001:4860:4860::8888]"} {
		if netbus.IsLoopbackHost(h) {
			t.Fatalf("expected IsLoopbackHost(%q) == false", h)
		}
	}
}

func TestNetRelayUncleanWSDisconnectClosesBackendTCPImmediately(t *testing.T) {
	// Start an upstream TCP target that blocks until the relay closes its TCP connection.
	backendLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer backendLn.Close()
	backendAddr := backendLn.Addr().(*net.TCPAddr)

	backendClosed := make(chan struct{})
	go func() {
		c, err := backendLn.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 16)
		_, _ = c.Read(buf)
		close(backendClosed)
	}()

	pol := &NetPolicy{EnableTCP: true, EnableUDP: true, AllowLoopback: true}
	srv := httptest.NewServer(handleNetRelay(func() *NetPolicy { return pol }, nil, nil, newAuditLog(16)))
	defer srv.Close()

	// Perform raw HTTP Upgrade -> WebSocket handshake and then abruptly close TCP without WS close frame!
	srvAddr := strings.TrimPrefix(srv.URL, "http://")
	rawConn, err := net.DialTimeout("tcp", srvAddr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	wsKey := base64.StdEncoding.EncodeToString([]byte("0123456789abcdef"))
	req := fmt.Sprintf("GET /api/net?proto=tcp&host=127.0.0.1&port=%d HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n",
		backendAddr.Port, srvAddr, wsKey)
	if _, err := rawConn.Write([]byte(req)); err != nil {
		t.Fatal(err)
	}
	respBuf := make([]byte, 512)
	n, err := rawConn.Read(respBuf)
	if err != nil || !strings.Contains(string(respBuf[:n]), "101 Switching Protocols") {
		t.Fatalf("expected 101 Switching Protocols, got n=%d err=%v resp=%q", n, err, string(respBuf[:n]))
	}
	_ = sha1.New
	// Abruptly drop raw WebSocket TCP socket without sending WS opcode 8!
	_ = rawConn.Close()

	select {
	case <-backendClosed:
	case <-time.After(1500 * time.Millisecond):
		t.Fatal("H11 regression: unclean WebSocket disconnect leaked backend tcpConn and blocked Read goroutine!")
	}
}

func TestNetRelayTCPAckModeImmediateUpgradeAndStatusFrames(t *testing.T) {
	// 1. Success path: ack=1 upgrades immediately, sends {"ok":true}, then relays binary stream.
	backendLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer backendLn.Close()
	backendPort := backendLn.Addr().(*net.TCPAddr).Port
	go func() {
		c, err := backendLn.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 32)
		n, err := c.Read(buf)
		if err == nil && n > 0 {
			_, _ = c.Write(buf[:n])
		}
	}()

	policy := &NetPolicy{AllowLoopback: true, EnableTCP: true}
	srv := httptest.NewServer(handleNetRelay(func() *NetPolicy { return policy }, nil, nil, newAuditLog(16)))
	defer srv.Close()

	ws, raw := dialTestWS(t, srv.URL, fmt.Sprintf("/api/net?proto=tcp&host=127.0.0.1&port=%d&ack=1", backendPort))
	defer raw.Close()
	op, payload, err := ws.ReadFrame()
	if err != nil || op != 1 || string(payload) != `{"ok":true}` {
		t.Fatalf("expected text ack {\"ok\":true}, got op=%d payload=%q err=%v", op, string(payload), err)
	}
	if err := ws.WriteFrame(2, []byte("ping")); err != nil {
		t.Fatalf("ws write failed: %v", err)
	}
	op, payload, err = ws.ReadFrame()
	if err != nil || op != 2 || string(payload) != "ping" {
		t.Fatalf("expected echoed binary \"ping\", got op=%d payload=%q err=%v", op, string(payload), err)
	}

	// 2. Policy deny path under ack=1: upgrades immediately and returns {"ok":false,...} text frame.
	denyPolicy := &NetPolicy{AllowLoopback: false, EnableTCP: true}
	srvDeny := httptest.NewServer(handleNetRelay(func() *NetPolicy { return denyPolicy }, nil, nil, newAuditLog(16)))
	defer srvDeny.Close()
	ws2, raw2 := dialTestWS(t, srvDeny.URL, fmt.Sprintf("/api/net?proto=tcp&host=127.0.0.1&port=%d&ack=1", backendPort))
	defer raw2.Close()
	op2, payload2, err2 := ws2.ReadFrame()
	if err2 != nil || op2 != 1 || !strings.Contains(string(payload2), `"ok":false`) {
		t.Fatalf("expected text ack {\"ok\":false,...} on policy deny, got op=%d payload=%q err=%v", op2, string(payload2), err2)
	}
}
