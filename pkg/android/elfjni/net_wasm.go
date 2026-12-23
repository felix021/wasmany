//go:build js && wasm

package elfjni

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"syscall/js"
	"time"
)

func isLoopbackHost(host string) bool {
	h := strings.Trim(strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), ".")), "[]")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") || h == "::1" || h == "0.0.0.0" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsUnspecified()
	}
	return false
}

func randomHexID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// =========================================================================
// Browser-Local Loopback Bus (BroadcastChannel "wasmany-loopback-v1")
// Routes 127.0.0.0/8, ::1, localhost traffic strictly inside the same browser
// (intra-app or across multiple running WasmAny app Workers) — NEVER proxied
// to wasmany-server!
// =========================================================================

type loopbackBus struct {
	peerID string
	bc     js.Value
	onMsg  js.Func

	mu          sync.Mutex
	tcpListen   map[int]*localTCPListener
	udpListen   map[int]*wsUDPConn
	tcpConns    map[string]*localLoopConn
	pendingSyns map[string]chan bool
	nextEphPort int
}

var (
	lbOnce sync.Once
	lbInst *loopbackBus
)

func getLoopbackBus() *loopbackBus {
	lbOnce.Do(func() {
		b := &loopbackBus{
			peerID:      randomHexID(),
			tcpListen:   make(map[int]*localTCPListener),
			udpListen:   make(map[int]*wsUDPConn),
			tcpConns:    make(map[string]*localLoopConn),
			pendingSyns: make(map[string]chan bool),
			nextEphPort: 40000,
		}
		if ctor := js.Global().Get("BroadcastChannel"); ctor.Type() == js.TypeFunction {
			b.bc = ctor.New("wasmany-loopback-v1")
			b.onMsg = js.FuncOf(func(this js.Value, args []js.Value) any {
				if len(args) > 0 {
					b.handleBCMessage(args[0].Get("data"))
				}
				return nil
			})
			b.bc.Call("addEventListener", "message", b.onMsg)
		}
		lbInst = b
	})
	return lbInst
}

func (b *loopbackBus) postBC(fields map[string]any, data []byte) {
	if b.bc.IsUndefined() || b.bc.IsNull() {
		return
	}
	obj := js.Global().Get("Object").New()
	obj.Set("from", b.peerID)
	for k, v := range fields {
		obj.Set(k, v)
	}
	if len(data) > 0 {
		u8 := js.Global().Get("Uint8Array").New(len(data))
		js.CopyBytesToJS(u8, data)
		obj.Set("data", u8)
	}
	b.bc.Call("postMessage", obj)
}

func (b *loopbackBus) handleBCMessage(msg js.Value) {
	if msg.Type() != js.TypeObject || msg.IsNull() {
		return
	}
	from := msg.Get("from").String()
	if from == b.peerID {
		return
	}
	kind := msg.Get("kind").String()
	extractBytes := func() []byte {
		dv := msg.Get("data")
		if dv.IsUndefined() || dv.IsNull() {
			return nil
		}
		n := dv.Get("byteLength").Int()
		if n <= 0 {
			return nil
		}
		out := make([]byte, n)
		js.CopyBytesToGo(out, dv)
		return out
	}

	switch kind {
	case "tcp-syn":
		dstPort := msg.Get("dstPort").Int()
		srcPort := msg.Get("srcPort").Int()
		connID := msg.Get("connId").String()
		b.mu.Lock()
		ln := b.tcpListen[dstPort]
		b.mu.Unlock()
		if ln == nil {
			return
		}
		c := &localLoopConn{
			id:     connID,
			remote: true,
			bus:    b,
			rxCh:   make(chan []byte, 256),
		}
		b.mu.Lock()
		b.tcpConns[connID] = c
		b.mu.Unlock()
		if ln.enqueue(acceptedConn{conn: c, host: "127.0.0.1", port: srcPort}) {
			b.postBC(map[string]any{"kind": "tcp-synack", "connId": connID, "to": from}, nil)
		} else {
			_ = c.Close()
		}
	case "tcp-synack":
		if msg.Get("to").String() != b.peerID {
			return
		}
		connID := msg.Get("connId").String()
		b.mu.Lock()
		ch := b.pendingSyns[connID]
		delete(b.pendingSyns, connID)
		b.mu.Unlock()
		if ch != nil {
			select {
			case ch <- true:
			default:
			}
		}
	case "tcp-data":
		connID := msg.Get("connId").String()
		b.mu.Lock()
		c := b.tcpConns[connID]
		b.mu.Unlock()
		if c != nil {
			c.deliver(extractBytes())
		}
	case "tcp-fin":
		connID := msg.Get("connId").String()
		b.mu.Lock()
		c := b.tcpConns[connID]
		delete(b.tcpConns, connID)
		b.mu.Unlock()
		if c != nil {
			c.closeLocal()
		}
	case "udp":
		dstPort := msg.Get("dstPort").Int()
		srcPort := msg.Get("srcPort").Int()
		data := extractBytes()
		b.mu.Lock()
		u := b.udpListen[dstPort]
		b.mu.Unlock()
		if u != nil && len(data) > 0 {
			u.deliverLocal(UDPPacket{Data: data, Host: "127.0.0.1", Port: srcPort})
		}
	}
}

type localLoopConn struct {
	id      string
	remote  bool // true = cross-worker BroadcastChannel; false = direct in-process peer
	bus     *loopbackBus
	peer    *localLoopConn
	rxCh    chan []byte
	pending []byte
	mu      sync.Mutex
	closed  bool
}

func (c *localLoopConn) deliver(data []byte) {
	if len(data) == 0 {
		return
	}
	cp := append([]byte(nil), data...)
	c.mu.Lock()
	if !c.closed {
		select {
		case c.rxCh <- cp:
		default:
		}
	}
	c.mu.Unlock()
}

func (c *localLoopConn) Read(b []byte) (int, error) {
	if len(c.pending) > 0 {
		n := copy(b, c.pending)
		c.pending = c.pending[n:]
		return n, nil
	}
	chunk, ok := <-c.rxCh
	if !ok {
		return 0, io.EOF
	}
	n := copy(b, chunk)
	if n < len(chunk) {
		c.pending = chunk[n:]
	}
	return n, nil
}

func (c *localLoopConn) Write(b []byte) (int, error) {
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return 0, io.ErrClosedPipe
	}
	if !c.remote && c.peer != nil {
		c.peer.deliver(b)
		return len(b), nil
	}
	if c.bus != nil {
		c.bus.postBC(map[string]any{"kind": "tcp-data", "connId": c.id}, b)
	}
	return len(b), nil
}

func (c *localLoopConn) closeLocal() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	close(c.rxCh)
	c.mu.Unlock()
}

func (c *localLoopConn) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	close(c.rxCh)
	c.mu.Unlock()
	if !c.remote && c.peer != nil {
		c.peer.closeLocal()
	} else if c.bus != nil {
		c.bus.mu.Lock()
		delete(c.bus.tcpConns, c.id)
		c.bus.mu.Unlock()
		c.bus.postBC(map[string]any{"kind": "tcp-fin", "connId": c.id}, nil)
	}
	return nil
}

type localTCPListener struct {
	bus      *loopbackBus
	port     int
	acceptCh chan acceptedConn
	mu       sync.Mutex
	closed   bool
}

func (l *localTCPListener) Accept() (NetConn, string, int, error) {
	ac, ok := <-l.acceptCh
	if !ok {
		return nil, "", 0, io.EOF
	}
	return ac.conn, ac.host, ac.port, nil
}

func (l *localTCPListener) Port() int { return l.port }

func (l *localTCPListener) enqueue(ac acceptedConn) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return false
	}
	select {
	case l.acceptCh <- ac:
		return true
	default:
		return false
	}
}

func (l *localTCPListener) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closed = true
	close(l.acceptCh)
	l.mu.Unlock()
	l.bus.mu.Lock()
	if l.bus.tcpListen[l.port] == l {
		delete(l.bus.tcpListen, l.port)
	}
	l.bus.mu.Unlock()
	return nil
}

func (b *loopbackBus) allocEphPortLocked() (int, error) {
	for i := 0; i < 16384; i++ {
		if b.nextEphPort < 49152 || b.nextEphPort >= 65535 {
			b.nextEphPort = 49152
		} else {
			b.nextEphPort++
		}
		p := b.nextEphPort
		if b.tcpListen[p] == nil && b.udpListen[p] == nil {
			return p, nil
		}
	}
	return 0, fmt.Errorf("no ephemeral loopback port available")
}

func (b *loopbackBus) ListenTCP(port int) (TCPListener, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if port == 0 {
		var err error
		port, err = b.allocEphPortLocked()
		if err != nil {
			return nil, err
		}
	} else if b.tcpListen[port] != nil {
		return nil, fmt.Errorf("address already in use (port %d)", port)
	}
	ln := &localTCPListener{
		bus:      b,
		port:     port,
		acceptCh: make(chan acceptedConn, 32),
	}
	b.tcpListen[port] = ln
	return ln, nil
}

func (b *loopbackBus) DialTCP(port int) (NetConn, error) {
	// 1. Check same-process listener first (instant in-memory loopback).
	b.mu.Lock()
	ln := b.tcpListen[port]
	if b.nextEphPort < 49152 || b.nextEphPort >= 65535 {
		b.nextEphPort = 49152
	} else {
		b.nextEphPort++
	}
	srcPort := b.nextEphPort
	b.mu.Unlock()
	if ln != nil {
		c1 := &localLoopConn{rxCh: make(chan []byte, 256)}
		c2 := &localLoopConn{rxCh: make(chan []byte, 256)}
		c1.peer = c2
		c2.peer = c1
		if ln.enqueue(acceptedConn{conn: c2, host: "127.0.0.1", port: srcPort}) {
			return c1, nil
		}
		return nil, fmt.Errorf("loopback accept queue full or closed on port %d", port)
	}

	// 2. Try other WasmAny app Workers in the same browser via BroadcastChannel.
	if b.bc.IsUndefined() || b.bc.IsNull() {
		return nil, fmt.Errorf("connection refused on loopback port %d", port)
	}
	connID := randomHexID()
	ackCh := make(chan bool, 1)
	c := &localLoopConn{
		id:     connID,
		remote: true,
		bus:    b,
		rxCh:   make(chan []byte, 256),
	}
	b.mu.Lock()
	b.tcpConns[connID] = c
	b.pendingSyns[connID] = ackCh
	b.mu.Unlock()

	b.postBC(map[string]any{"kind": "tcp-syn", "connId": connID, "dstPort": port, "srcPort": srcPort}, nil)
	select {
	case <-ackCh:
		return c, nil
	case <-time.After(350 * time.Millisecond):
		b.mu.Lock()
		delete(b.pendingSyns, connID)
		delete(b.tcpConns, connID)
		b.mu.Unlock()
		return nil, fmt.Errorf("connection refused on browser loopback 127.0.0.1:%d", port)
	}
}

func (b *loopbackBus) SendUDP(srcPort, dstPort int, data []byte) {
	b.mu.Lock()
	localDst := b.udpListen[dstPort]
	b.mu.Unlock()
	if localDst != nil {
		localDst.deliverLocal(UDPPacket{Data: append([]byte(nil), data...), Host: "127.0.0.1", Port: srcPort})
		return
	}
	b.postBC(map[string]any{"kind": "udp", "dstPort": dstPort, "srcPort": srcPort}, data)
}

// =========================================================================
// WSNetDialer: routes loopback to browser-local loopbackBus, and non-loopback
// TCP/UDP over WebSocket to wasmany-server's policy-enforced /api/net relay.
// =========================================================================

type WSNetDialer struct {
	BaseWSURL string // e.g. "wss://host:port/api/net"
	authMu    sync.RWMutex
	authToken string
}

func NewWSNetDialer(origin string) *WSNetDialer {
	wsBase := strings.Replace(origin, "https://", "wss://", 1)
	wsBase = strings.Replace(wsBase, "http://", "ws://", 1)
	wsBase = strings.TrimRight(wsBase, "/") + "/api/net"
	return &WSNetDialer{BaseWSURL: wsBase}
}

func (d *WSNetDialer) SetAuthToken(token string) {
	d.authMu.Lock()
	d.authToken = strings.TrimSpace(token)
	d.authMu.Unlock()
}

func (d *WSNetDialer) AuthToken() string {
	d.authMu.RLock()
	tok := d.authToken
	d.authMu.RUnlock()
	return tok
}

func (d *WSNetDialer) openWebSocket(wsURL string) js.Value {
	d.authMu.RLock()
	tok := d.authToken
	d.authMu.RUnlock()
	if tok != "" {
		protos := js.Global().Get("Array").New()
		protos.Call("push", "wasmany-v1")
		protos.Call("push", "bearer."+tok)
		return js.Global().Get("WebSocket").New(wsURL, protos)
	}
	return js.Global().Get("WebSocket").New(wsURL)
}

func (d *WSNetDialer) ListenTCP(port int) (TCPListener, error) {
	return getLoopbackBus().ListenTCP(port)
}

type wsStreamConn struct {
	ws      js.Value
	rxCh    chan []byte
	closed  bool
	mu      sync.Mutex
	onOpen  js.Func
	onMsg   js.Func
	onErr   js.Func
	onClose js.Func
	pending []byte
}

func (c *wsStreamConn) Read(b []byte) (int, error) {
	if len(c.pending) > 0 {
		n := copy(b, c.pending)
		c.pending = c.pending[n:]
		return n, nil
	}
	chunk, ok := <-c.rxCh
	if !ok {
		return 0, io.EOF
	}
	n := copy(b, chunk)
	if n < len(chunk) {
		c.pending = chunk[n:]
	}
	return n, nil
}

func (c *wsStreamConn) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return 0, io.ErrClosedPipe
	}
	u8 := js.Global().Get("Uint8Array").New(len(b))
	js.CopyBytesToJS(u8, b)
	c.ws.Call("send", u8)
	return len(b), nil
}

func (c *wsStreamConn) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	c.mu.Unlock()
	c.ws.Call("close")
	return nil
}

// WebSocket errors can be followed by a close event after the dial
// has already failed. Detach listeners before releasing Go callbacks.
func releaseWSListeners(ws js.Value, open, msg, err, closeFn js.Func) {
	ws.Call("removeEventListener", "open", open)
	ws.Call("removeEventListener", "message", msg)
	ws.Call("removeEventListener", "error", err)
	ws.Call("removeEventListener", "close", closeFn)
	open.Release()
	msg.Release()
	err.Release()
	closeFn.Release()
}

func (d *WSNetDialer) DialTCP(host string, port int) (NetConn, error) {
	// Loopback stays strictly inside the browser (intra-app or cross-worker BroadcastChannel).
	if isLoopbackHost(host) {
		return getLoopbackBus().DialTCP(port)
	}
	wsURL := fmt.Sprintf("%s?proto=tcp&host=%s&port=%d&ack=1", d.BaseWSURL, url.QueryEscape(host), port)
	ws := d.openWebSocket(wsURL)
	ws.Set("binaryType", "arraybuffer")

	sc := &wsStreamConn{
		ws:   ws,
		rxCh: make(chan []byte, 256),
	}
	openCh := make(chan error, 1)
	var finished atomic.Bool
	finish := func() {
		if !finished.CompareAndSwap(false, true) {
			return
		}
		sc.mu.Lock()
		sc.closed = true
		close(sc.rxCh)
		sc.mu.Unlock()
		releaseWSListeners(ws, sc.onOpen, sc.onMsg, sc.onErr, sc.onClose)
	}
	ackDone := false
	sc.onOpen = js.FuncOf(func(this js.Value, args []js.Value) any {
		return nil
	})
	sc.onErr = js.FuncOf(func(this js.Value, args []js.Value) any {
		if !ackDone {
			select {
			case openCh <- fmt.Errorf("websocket tcp connect failed (%s:%d)", host, port):
			default:
			}
		}
		return nil
	})
	sc.onClose = js.FuncOf(func(this js.Value, args []js.Value) any {
		if !ackDone {
			select {
			case openCh <- fmt.Errorf("websocket tcp closed before open (%s:%d)", host, port):
			default:
			}
		}
		finish()
		return nil
	})
	sc.onMsg = js.FuncOf(func(this js.Value, args []js.Value) any {
		data := args[0].Get("data")
		if !ackDone && data.Type() == js.TypeString {
			ackDone = true
			var ack struct {
				OK    bool   `json:"ok"`
				Error string `json:"error"`
			}
			if err := json.Unmarshal([]byte(data.String()), &ack); err != nil {
				select {
				case openCh <- fmt.Errorf("websocket tcp invalid ack (%s:%d): %v", host, port, err):
				default:
				}
			} else if ack.OK {
				select {
				case openCh <- nil:
				default:
				}
			} else {
				msg := ack.Error
				if msg == "" {
					msg = "connect failed"
				}
				select {
				case openCh <- fmt.Errorf("websocket tcp connect failed (%s:%d): %s", host, port, msg):
				default:
				}
			}
			return nil
		}
		if !ackDone {
			ackDone = true
			select {
			case openCh <- nil:
			default:
			}
		}
		u8 := js.Global().Get("Uint8Array").New(data)
		n := u8.Get("byteLength").Int()
		if n <= 0 {
			return nil
		}
		buf := make([]byte, n)
		js.CopyBytesToGo(buf, u8)
		sc.mu.Lock()
		if !sc.closed {
			select {
			case sc.rxCh <- buf:
			default:
			}
		}
		sc.mu.Unlock()
		return nil
	})
	ws.Call("addEventListener", "open", sc.onOpen)
	ws.Call("addEventListener", "message", sc.onMsg)
	ws.Call("addEventListener", "error", sc.onErr)
	ws.Call("addEventListener", "close", sc.onClose)

	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case err := <-openCh:
		if err != nil {
			ws.Call("close")
			finish()
			return nil, err
		}
	case <-timer.C:
		ws.Call("close")
		finish()
		return nil, fmt.Errorf("websocket tcp connect timeout (%s:%d)", host, port)
	}
	return sc, nil
}

type wsUDPConn struct {
	dialer    *WSNetDialer
	baseWSURL string
	localPort int
	bus       *loopbackBus

	ws        js.Value
	wsReady   bool
	rxCh      chan UDPPacket
	closeCh   chan struct{}
	closed    bool
	mu        sync.Mutex
	dialMu    sync.Mutex
	releaseWS func()
	closeOne  sync.Once
}

func (u *wsUDPConn) LocalPort() int {
	return u.localPort
}

func (u *wsUDPConn) deliverLocal(pkt UDPPacket) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed {
		return
	}
	select {
	case u.rxCh <- pkt:
	default:
	}
}

func (u *wsUDPConn) ensureRemoteWS() error {
	u.dialMu.Lock()
	defer u.dialMu.Unlock()

	u.mu.Lock()
	if u.closed {
		u.mu.Unlock()
		return io.ErrClosedPipe
	}
	if u.wsReady {
		u.mu.Unlock()
		return nil
	}
	wsURL := u.baseWSURL + "?proto=udp"
	var ws js.Value
	if u.dialer != nil {
		ws = u.dialer.openWebSocket(wsURL)
	} else {
		ws = js.Global().Get("WebSocket").New(wsURL)
	}
	ws.Set("binaryType", "arraybuffer")
	u.ws = ws
	u.mu.Unlock()

	openCh := make(chan error, 1)
	var relDone atomic.Bool
	var wsClosed atomic.Bool
	var onOpen, onMsg, onErr, onClose js.Func
	releaseThisWS := func() {
		if relDone.CompareAndSwap(false, true) {
			releaseWSListeners(ws, onOpen, onMsg, onErr, onClose)
		}
	}
	abortThisWS := func() {
		releaseThisWS()
		if wsClosed.CompareAndSwap(false, true) {
			ws.Call("close")
		}
	}
	opened := false
	onOpen = js.FuncOf(func(this js.Value, args []js.Value) any {
		opened = true
		select {
		case openCh <- nil:
		default:
		}
		return nil
	})
	onErr = js.FuncOf(func(this js.Value, args []js.Value) any {
		if !opened {
			select {
			case openCh <- fmt.Errorf("websocket udp open failed"):
			default:
			}
		}
		return nil
	})
	onClose = js.FuncOf(func(this js.Value, args []js.Value) any {
		if !opened {
			select {
			case openCh <- fmt.Errorf("websocket udp closed before open"):
			default:
			}
		}
		u.mu.Lock()
		if u.ws.Equal(ws) {
			u.wsReady = false
		}
		u.mu.Unlock()
		releaseThisWS()
		return nil
	})
	onMsg = js.FuncOf(func(this js.Value, args []js.Value) any {
		data := args[0].Get("data")
		u8 := js.Global().Get("Uint8Array").New(data)
		n := u8.Get("byteLength").Int()
		if n < 4 {
			return nil
		}
		buf := make([]byte, n)
		js.CopyBytesToGo(buf, u8)
		hlen := int(binary.BigEndian.Uint16(buf[0:2]))
		if 4+hlen > n {
			return nil
		}
		host := string(buf[2 : 2+hlen])
		port := int(binary.BigEndian.Uint16(buf[2+hlen : 4+hlen]))
		payload := append([]byte(nil), buf[4+hlen:]...)
		u.deliverLocal(UDPPacket{Data: payload, Host: host, Port: port})
		return nil
	})
	ws.Call("addEventListener", "open", onOpen)
	ws.Call("addEventListener", "message", onMsg)
	ws.Call("addEventListener", "error", onErr)
	ws.Call("addEventListener", "close", onClose)

	u.mu.Lock()
	if u.closed {
		u.mu.Unlock()
		abortThisWS()
		return io.ErrClosedPipe
	}
	u.releaseWS = abortThisWS
	closeCh := u.closeCh
	u.mu.Unlock()

	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case err := <-openCh:
		if err != nil {
			releaseThisWS()
			return err
		}
	case <-closeCh:
		abortThisWS()
		return io.ErrClosedPipe
	case <-timer.C:
		abortThisWS()
		return fmt.Errorf("websocket udp open timeout")
	}
	u.mu.Lock()
	if u.closed {
		u.mu.Unlock()
		abortThisWS()
		return io.ErrClosedPipe
	}
	u.wsReady = true
	u.mu.Unlock()
	return nil
}

func (u *wsUDPConn) SendTo(data []byte, host string, port int) (int, error) {
	u.mu.Lock()
	closed := u.closed
	u.mu.Unlock()
	if closed {
		return 0, io.ErrClosedPipe
	}
	// Loopback UDP stays strictly inside the browser (intra-app or cross-worker BroadcastChannel).
	if isLoopbackHost(host) {
		u.bus.SendUDP(u.localPort, port, data)
		return len(data), nil
	}
	if err := u.ensureRemoteWS(); err != nil {
		return 0, err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.closed || !u.wsReady {
		return 0, io.ErrClosedPipe
	}
	hb := []byte(host)
	frame := make([]byte, 2+len(hb)+2+len(data))
	binary.BigEndian.PutUint16(frame[0:2], uint16(len(hb)))
	copy(frame[2:2+len(hb)], hb)
	binary.BigEndian.PutUint16(frame[2+len(hb):4+len(hb)], uint16(port))
	copy(frame[4+len(hb):], data)
	u8 := js.Global().Get("Uint8Array").New(len(frame))
	js.CopyBytesToJS(u8, frame)
	u.ws.Call("send", u8)
	return len(data), nil
}

func (u *wsUDPConn) RecvFrom() (UDPPacket, error) {
	pkt, ok := <-u.rxCh
	if !ok {
		return UDPPacket{}, io.EOF
	}
	return pkt, nil
}

func (u *wsUDPConn) Close() error {
	u.closeOne.Do(func() {
		u.mu.Lock()
		u.closed = true
		u.wsReady = false
		ws := u.ws
		rel := u.releaseWS
		u.releaseWS = nil
		if u.closeCh != nil {
			close(u.closeCh)
		}
		close(u.rxCh)
		u.mu.Unlock()
		u.bus.mu.Lock()
		if u.bus.udpListen[u.localPort] == u {
			delete(u.bus.udpListen, u.localPort)
		}
		u.bus.mu.Unlock()
		if rel != nil {
			rel()
		} else if !ws.IsUndefined() && !ws.IsNull() {
			ws.Call("close")
		}
	})
	return nil
}

func (d *WSNetDialer) OpenUDP(localPort int) (UDPConn, error) {
	if localPort < 0 || localPort > 65535 {
		return nil, fmt.Errorf("invalid udp local port: %d", localPort)
	}
	bus := getLoopbackBus()
	bus.mu.Lock()
	defer bus.mu.Unlock()
	if localPort == 0 {
		for tries := 0; tries < 25535; tries++ {
			bus.nextEphPort++
			if bus.nextEphPort < 40001 || bus.nextEphPort > 65535 {
				bus.nextEphPort = 40001
			}
			if bus.udpListen[bus.nextEphPort] == nil {
				localPort = bus.nextEphPort
				break
			}
		}
		if localPort == 0 {
			return nil, fmt.Errorf("no ephemeral udp ports available")
		}
	} else if bus.udpListen[localPort] != nil {
		return nil, fmt.Errorf("address already in use: 127.0.0.1:%d", localPort)
	}
	uc := &wsUDPConn{
		dialer:    d,
		baseWSURL: d.BaseWSURL,
		localPort: localPort,
		bus:       bus,
		rxCh:      make(chan UDPPacket, 256),
		closeCh:   make(chan struct{}),
	}
	bus.udpListen[localPort] = uc
	return uc, nil
}
