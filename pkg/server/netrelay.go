package server

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// wsConn is a minimal, zero-dependency RFC 6455 WebSocket connection over net.Conn.
type wsConn struct {
	conn net.Conn
	br   *bufio.Reader
	wmu  sync.Mutex
}

func upgradeWebSocket(w http.ResponseWriter, r *http.Request) (*wsConn, error) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return nil, fmt.Errorf("missing Upgrade: websocket header")
	}
	key := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if key == "" {
		return nil, fmt.Errorf("missing Sec-WebSocket-Key")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, fmt.Errorf("server does not support hijacking")
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	h := sha1.Sum([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(h[:])
	// Negotiate subprotocol when client passes e.g. ["wasmany-v1", "bearer.<token>"]
	// so browser WebSocket connections can carry Bearer tokens without putting them in URLs.
	selectedProto := ""
	for _, hdr := range r.Header.Values("Sec-WebSocket-Protocol") {
		for _, part := range strings.Split(hdr, ",") {
			p := strings.TrimSpace(part)
			if p == "wasmany-v1" {
				selectedProto = "wasmany-v1"
				break
			}
		}
		if selectedProto != "" {
			break
		}
	}
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + accept + "\r\n"
	if selectedProto != "" {
		resp += "Sec-WebSocket-Protocol: " + selectedProto + "\r\n"
	}
	resp += "\r\n"
	if _, err := rw.WriteString(resp); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := rw.Flush(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &wsConn{conn: conn, br: rw.Reader}, nil
}

func (ws *wsConn) ReadFrame() (opcode byte, payload []byte, err error) {
	var hdr [2]byte
	if _, err := io.ReadFull(ws.br, hdr[:]); err != nil {
		return 0, nil, err
	}
	opcode = hdr[0] & 0x0f
	masked := (hdr[1] & 0x80) != 0
	plen := uint64(hdr[1] & 0x7f)
	switch plen {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(ws.br, ext[:]); err != nil {
			return 0, nil, err
		}
		plen = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(ws.br, ext[:]); err != nil {
			return 0, nil, err
		}
		plen = binary.BigEndian.Uint64(ext[:])
	}
	if plen > 16*1024*1024 {
		return 0, nil, fmt.Errorf("ws frame too large: %d", plen)
	}
	var maskKey [4]byte
	if masked {
		if _, err := io.ReadFull(ws.br, maskKey[:]); err != nil {
			return 0, nil, err
		}
	}
	payload = make([]byte, plen)
	if plen > 0 {
		if _, err := io.ReadFull(ws.br, payload); err != nil {
			return 0, nil, err
		}
	}
	if masked {
		for i := range payload {
			payload[i] ^= maskKey[i&3]
		}
	}
	return opcode, payload, nil
}

func (ws *wsConn) WriteFrame(opcode byte, payload []byte) error {
	ws.wmu.Lock()
	defer ws.wmu.Unlock()
	var hdr [10]byte
	hdr[0] = 0x80 | (opcode & 0x0f)
	n := len(payload)
	hl := 2
	switch {
	case n <= 125:
		hdr[1] = byte(n)
	case n <= 65535:
		hdr[1] = 126
		binary.BigEndian.PutUint16(hdr[2:4], uint16(n))
		hl = 4
	default:
		hdr[1] = 127
		binary.BigEndian.PutUint64(hdr[2:10], uint64(n))
		hl = 10
	}
	if _, err := ws.conn.Write(hdr[:hl]); err != nil {
		return err
	}
	if n > 0 {
		if _, err := ws.conn.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

func (ws *wsConn) Close() {
	_ = ws.WriteFrame(8, nil)
	_ = ws.conn.Close()
}

func canonicalUDPIP(ip net.IP) string {
	if ip == nil {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.String()
	}
	return ip.String()
}

// handleNetRelay exposes /api/net?proto=tcp&host=H&port=P and /api/net?proto=udp over WebSocket.
// TCP frames carry raw stream bytes.
// UDP frames carry: [u16 hostLen][host UTF-8][u16 port][datagram payload].
// All destinations are validated against NetPolicy (loopback, metadata, private LAN blocked by default),
// and when OAuth/OIDC auth is enabled, callers must present a whitelisted Bearer token.
func handleNetRelay(getPolicy func() *NetPolicy, auth *AuthManager, tsMgr *TailscaleManager, audit *AuditLog) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if auth != nil {
			if _, status, msg := auth.AuthorizeRelay(r); status != 0 {
				if status == http.StatusUnauthorized {
					w.Header().Set("WWW-Authenticate", `Bearer realm="wasmany"`)
				}
				http.Error(w, msg, status)
				return
			}
		}
		policy := getPolicy()
		proto := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("proto")))
		if proto == "" {
			proto = "tcp"
		}
		if err := policy.CheckProtocol(proto); err != nil {
			audit.Record(proto, r.URL.Query().Get("host")+":"+r.URL.Query().Get("port"), false, err.Error())
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		switch proto {
		case "tcp":
			host := strings.TrimSpace(r.URL.Query().Get("host"))
			port, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("port")))
			ackMode := r.URL.Query().Get("ack") == "1"
			var (
				ws      *wsConn
				tcpConn net.Conn
				target  string
				err     error
			)
			sendAckErr := func(status int, msg string) {
				if ackMode && ws != nil {
					payload, _ := json.Marshal(struct {
						OK    bool   `json:"ok"`
						Error string `json:"error"`
					}{OK: false, Error: msg})
					_ = ws.WriteFrame(1, payload)
					ws.Close()
					return
				}
				http.Error(w, msg, status)
			}
			// In ack=1 mode, complete the HTTP 101 WebSocket upgrade BEFORE DNS/TCP dial
			// so slow or blackholed dials (e.g. TCP STUN probes) never block subsequent
			// browser WebSocket handshakes to the same origin (RFC 6455 §4.1).
			if ackMode {
				ws, err = upgradeWebSocket(w, r)
				if err != nil {
					return
				}
			}
			if tsMgr != nil && tsMgr.ShouldRoute(host) {
				target = net.JoinHostPort(host, strconv.Itoa(port))
				tcpConn, err = tsMgr.DialContext(r.Context(), "tcp", target)
				if err != nil {
					audit.Record("tcp", target, false, err.Error())
					sendAckErr(http.StatusBadGateway, "tailscale tcp dial failed: "+err.Error())
					return
				}
				audit.Record("tcp", target, true, "tailscale")
			} else {
				ip, perr := policy.ResolveAndValidate(r.Context(), "tcp", host, port)
				if perr != nil {
					audit.Record("tcp", net.JoinHostPort(host, strconv.Itoa(port)), false, perr.Error())
					sendAckErr(http.StatusForbidden, perr.Error())
					return
				}
				target = net.JoinHostPort(ip.String(), strconv.Itoa(port))
				tcpConn, err = net.DialTimeout("tcp", target, 10*time.Second)
				if err != nil {
					audit.Record("tcp", target, false, err.Error())
					sendAckErr(http.StatusBadGateway, "tcp dial failed: "+err.Error())
					return
				}
				audit.Record("tcp", net.JoinHostPort(host, strconv.Itoa(port)), true, "connected")
			}
			if ackMode {
				if err := ws.WriteFrame(1, []byte(`{"ok":true}`)); err != nil {
					_ = tcpConn.Close()
					ws.Close()
					return
				}
			} else {
				ws, err = upgradeWebSocket(w, r)
				if err != nil {
					_ = tcpConn.Close()
					return
				}
			}
			log.Printf("[netrelay/tcp] connected %s (%s)", host, target)
			defer func() {
				_ = tcpConn.Close()
				ws.Close()
			}()

			done := make(chan struct{})
			go func() {
				defer func() {
					ws.Close()
					close(done)
				}()
				buf := make([]byte, 32*1024)
				for {
					n, err := tcpConn.Read(buf)
					if n > 0 {
						if werr := ws.WriteFrame(2, buf[:n]); werr != nil {
							return
						}
					}
					if err != nil {
						return
					}
				}
			}()

			for {
				op, payload, err := ws.ReadFrame()
				if err != nil {
					break
				}
				switch op {
				case 1, 2: // text or binary payload
					if len(payload) > 0 {
						if _, err := tcpConn.Write(payload); err != nil {
							return
						}
					}
				case 8: // close
					return
				case 9: // ping
					_ = ws.WriteFrame(10, payload)
				}
			}
			_ = tcpConn.Close()
			<-done

		case "udp":
			udpConn, err := net.ListenUDP("udp", nil)
			if err != nil {
				http.Error(w, "udp listen failed: "+err.Error(), http.StatusInternalServerError)
				return
			}
			ws, err := upgradeWebSocket(w, r)
			if err != nil {
				_ = udpConn.Close()
				return
			}
			log.Printf("[netrelay/udp] opened %s", udpConn.LocalAddr())
			defer func() {
				_ = udpConn.Close()
				ws.Close()
			}()

			// Guests that resolved a hostname via synthetic DNS send the hostname on
			// outbound datagrams and expect replies from that peer to resolve back to
			// the same synthetic IP (e.g. STUN/ICE source-address validation).
			var aliasMu sync.RWMutex
			peerHostAlias := make(map[string]string)

			done := make(chan struct{})
			go func() {
				defer close(done)
				buf := make([]byte, 65535)
				for {
					n, raddr, err := udpConn.ReadFromUDP(buf)
					if n > 0 && raddr != nil {
						peerHost := canonicalUDPIP(raddr.IP)
						peerKey := net.JoinHostPort(peerHost, strconv.Itoa(raddr.Port))
						aliasMu.RLock()
						if alias, ok := peerHostAlias[peerKey]; ok && alias != "" {
							peerHost = alias
						}
						aliasMu.RUnlock()

						hbytes := []byte(peerHost)
						frame := make([]byte, 2+len(hbytes)+2+n)
						binary.BigEndian.PutUint16(frame[0:2], uint16(len(hbytes)))
						copy(frame[2:2+len(hbytes)], hbytes)
						binary.BigEndian.PutUint16(frame[2+len(hbytes):4+len(hbytes)], uint16(raddr.Port))
						copy(frame[4+len(hbytes):], buf[:n])
						if werr := ws.WriteFrame(2, frame); werr != nil {
							return
						}
					}
					if err != nil {
						return
					}
				}
			}()

			for {
				op, payload, err := ws.ReadFrame()
				if err != nil {
					break
				}
				switch op {
				case 2: // binary UDP datagram frame
					if len(payload) < 4 {
						continue
					}
					hlen := int(binary.BigEndian.Uint16(payload[0:2]))
					if 4+hlen > len(payload) {
						continue
					}
					host := strings.TrimSpace(string(payload[2 : 2+hlen]))
					port := int(binary.BigEndian.Uint16(payload[2+hlen : 4+hlen]))
					dgram := payload[4+hlen:]
					ip, err := getPolicy().ResolveAndValidate(context.Background(), "udp", host, port)
					if err != nil {
						audit.Record("udp", net.JoinHostPort(host, strconv.Itoa(port)), false, err.Error())
						continue
					}
					peerKey := net.JoinHostPort(canonicalUDPIP(ip), strconv.Itoa(port))
					if host != "" && net.ParseIP(strings.Trim(host, "[]")) == nil {
						aliasMu.Lock()
						if len(peerHostAlias) >= 256 {
							clear(peerHostAlias)
						}
						peerHostAlias[peerKey] = host
						aliasMu.Unlock()
					} else {
						aliasMu.Lock()
						delete(peerHostAlias, peerKey)
						aliasMu.Unlock()
					}
					if _, werr := udpConn.WriteToUDP(dgram, &net.UDPAddr{IP: ip, Port: port}); werr != nil {
						log.Printf("[netrelay/udp] write %s (%s:%d) failed: %v", host, ip, port, werr)
					}
				case 8:
					return
				case 9:
					_ = ws.WriteFrame(10, payload)
				}
			}
			_ = udpConn.Close()
			<-done

		default:
			http.Error(w, "unsupported proto (use tcp or udp)", http.StatusBadRequest)
		}
	}
}
