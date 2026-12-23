package server

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func writeMaskedWSFrame(conn net.Conn, opcode byte, payload []byte) error {
	var hdr [14]byte
	hdr[0] = 0x80 | (opcode & 0x0f)
	n := len(payload)
	hl := 2
	switch {
	case n <= 125:
		hdr[1] = 0x80 | byte(n)
	case n <= 65535:
		hdr[1] = 0x80 | 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(n))
		hl = 4
	default:
		hdr[1] = 0x80 | 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(n))
		hl = 10
	}
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	copy(hdr[hl:hl+4], mask[:])
	hl += 4
	if _, err := conn.Write(hdr[:hl]); err != nil {
		return err
	}
	masked := make([]byte, n)
	for i := range payload {
		masked[i] = payload[i] ^ mask[i&3]
	}
	if n > 0 {
		_, err := conn.Write(masked)
		return err
	}
	return nil
}

func dialTestWS(t *testing.T, srvURL, path string) (*wsConn, net.Conn) {
	t.Helper()
	addr := strings.TrimPrefix(srvURL, "http://")
	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatalf("dial ws server: %v", err)
	}
	var keyBytes [16]byte
	_, _ = rand.Read(keyBytes[:])
	wsKey := base64.StdEncoding.EncodeToString(keyBytes[:])
	req := "GET " + path + " HTTP/1.1\r\n" +
		"Host: " + addr + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Version: 13\r\n" +
		"Sec-WebSocket-Key: " + wsKey + "\r\n\r\n"
	if _, err := c.Write([]byte(req)); err != nil {
		_ = c.Close()
		t.Fatalf("write upgrade: %v", err)
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		_ = c.Close()
		t.Fatalf("read upgrade response: %v", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		_ = c.Close()
		t.Fatalf("unexpected upgrade status: %d", resp.StatusCode)
	}
	return &wsConn{conn: c, br: br}, c
}

func encodeUDPFrame(host string, port int, data []byte) []byte {
	hb := []byte(host)
	frame := make([]byte, 2+len(hb)+2+len(data))
	binary.BigEndian.PutUint16(frame[0:2], uint16(len(hb)))
	copy(frame[2:2+len(hb)], hb)
	binary.BigEndian.PutUint16(frame[2+len(hb):4+len(hb)], uint16(port))
	copy(frame[4+len(hb):], data)
	return frame
}

func decodeUDPFrame(t *testing.T, frame []byte) (host string, port int, data []byte) {
	t.Helper()
	if len(frame) < 4 {
		t.Fatalf("short udp frame: %d", len(frame))
	}
	hlen := int(binary.BigEndian.Uint16(frame[0:2]))
	if 4+hlen > len(frame) {
		t.Fatalf("invalid host len %d in frame len %d", hlen, len(frame))
	}
	host = string(frame[2 : 2+hlen])
	port = int(binary.BigEndian.Uint16(frame[2+hlen : 4+hlen]))
	data = append([]byte(nil), frame[4+hlen:]...)
	return host, port, data
}

func TestHandleNetRelayUDPPreservesHostnameAndCanonicalIPv4(t *testing.T) {
	// Start a local UDP echo server simulating a STUN responder on 127.0.0.1.
	echoConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("listen udp4: %v", err)
	}
	defer echoConn.Close()
	echoPort := echoConn.LocalAddr().(*net.UDPAddr).Port

	go func() {
		buf := make([]byte, 2048)
		for {
			n, raddr, err := echoConn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			reply := append([]byte("STUN-OK:"), buf[:n]...)
			_, _ = echoConn.WriteToUDP(reply, raddr)
		}
	}()

	cfg := defaultNetPolicyConfig()
	cfg.AllowLoopback = true
	cfg.AllowPrivate = true
	policy, err := compileNetPolicy(cfg)
	if err != nil {
		t.Fatalf("compileNetPolicy: %v", err)
	}
	policy.lookupIP = func(ctx context.Context, host string) ([]net.IPAddr, error) {
		if host == "stun.test.example" {
			return []net.IPAddr{{IP: net.IPv4(127, 0, 0, 1)}}, nil
		}
		return net.DefaultResolver.LookupIPAddr(ctx, host)
	}
	audit := newAuditLog(32)
	srv := httptest.NewServer(handleNetRelay(func() *NetPolicy { return policy }, nil, nil, audit))
	defer srv.Close()

	ws, rawConn := dialTestWS(t, srv.URL, "/api/net?proto=udp")
	defer func() {
		_ = writeMaskedWSFrame(rawConn, 8, nil)
		_ = rawConn.Close()
	}()
	_ = rawConn.SetDeadline(time.Now().Add(5 * time.Second))

	// 1. Outbound UDP addressed by hostname ("stun.test.example"):
	//    Reply frame MUST preserve "stun.test.example" so guest synthetic-DNS
	//    sockets map the reply back to the synthetic IP expected by STUN/ICE.
	if err := writeMaskedWSFrame(rawConn, 2, encodeUDPFrame("stun.test.example", echoPort, []byte("binding-req-1"))); err != nil {
		t.Fatalf("write hostname udp frame: %v", err)
	}
	op, respFrame, err := ws.ReadFrame()
	if err != nil && err != io.EOF {
		t.Fatalf("read hostname udp reply: %v", err)
	}
	if op != 2 {
		t.Fatalf("expected binary frame (2), got %d", op)
	}
	gotHost, gotPort, gotData := decodeUDPFrame(t, respFrame)
	if gotHost != "stun.test.example" {
		t.Fatalf("expected aliased reply host stun.test.example, got %q", gotHost)
	}
	if gotPort != echoPort || string(gotData) != "STUN-OK:binding-req-1" {
		t.Fatalf("unexpected reply port=%d data=%q", gotPort, strconv.Quote(string(gotData)))
	}

	// 2. Outbound UDP on a fresh relay connection addressed by literal IPv4:
	//    Reply frame MUST carry canonical dotted-quad "127.0.0.1" (never "::ffff:127.0.0.1").
	ws2, rawConn2 := dialTestWS(t, srv.URL, "/api/net?proto=udp")
	defer func() {
		_ = writeMaskedWSFrame(rawConn2, 8, nil)
		_ = rawConn2.Close()
	}()
	_ = rawConn2.SetDeadline(time.Now().Add(5 * time.Second))
	if err := writeMaskedWSFrame(rawConn2, 2, encodeUDPFrame("127.0.0.1", echoPort, []byte("direct-ip"))); err != nil {
		t.Fatalf("write literal ip udp frame: %v", err)
	}
	op2, respFrame2, err := ws2.ReadFrame()
	if err != nil {
		t.Fatalf("read literal ip udp reply: %v", err)
	}
	if op2 != 2 {
		t.Fatalf("expected binary frame (2), got %d", op2)
	}
	gotHost2, gotPort2, gotData2 := decodeUDPFrame(t, respFrame2)
	if gotHost2 != "127.0.0.1" {
		t.Fatalf("expected canonical IPv4 127.0.0.1, got %q", gotHost2)
	}
	if gotPort2 != echoPort || string(gotData2) != "STUN-OK:direct-ip" {
		t.Fatalf("unexpected literal reply port=%d data=%q", gotPort2, string(gotData2))
	}
}
