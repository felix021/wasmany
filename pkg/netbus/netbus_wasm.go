//go:build js && wasm

package netbus

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"syscall/js"
	"time"
)

const wsHandshakeTimeout = 10 * time.Second

type WSDialer struct {
	BaseWSURL string
	authMu    sync.RWMutex
	authToken string
}

func NewDefaultDialer(origin string) Dialer {
	if origin == "" {
		if loc := js.Global().Get("location"); loc.Type() == js.TypeObject && !loc.IsNull() {
			origin = loc.Get("origin").String()
		}
	}
	wsBase := strings.Replace(origin, "https://", "wss://", 1)
	wsBase = strings.Replace(wsBase, "http://", "ws://", 1)
	wsBase = strings.TrimRight(wsBase, "/") + "/api/net"
	return &WSDialer{BaseWSURL: wsBase}
}

func (d *WSDialer) SetAuthToken(token string) {
	d.authMu.Lock()
	d.authToken = strings.TrimSpace(token)
	d.authMu.Unlock()
}

func (d *WSDialer) openWebSocket(wsURL string) js.Value {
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

func (d *WSDialer) ListenTCP(port int) (TCPListener, error) {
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

func (d *WSDialer) DialTCP(host string, port int) (NetConn, error) {
	if IsLoopbackHost(host) {
		return getLoopbackBus().DialTCP(port)
	}
	wsURL := fmt.Sprintf("%s?proto=tcp&host=%s&port=%d&ack=1", d.BaseWSURL, url.QueryEscape(host), port)
	ws := d.openWebSocket(wsURL)
	ws.Set("binaryType", "arraybuffer")

	sc := &wsStreamConn{ws: ws, rxCh: make(chan []byte, 256)}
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

	timer := time.NewTimer(wsHandshakeTimeout)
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
	dialer    *WSDialer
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
	ws := u.dialer.openWebSocket(wsURL)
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

	timer := time.NewTimer(wsHandshakeTimeout)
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
	if IsLoopbackHost(host) {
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

func (d *WSDialer) OpenUDP(localPort int) (UDPConn, error) {
	if err := checkLoopbackPort(localPort); err != nil {
		return nil, err
	}
	bus := getLoopbackBus()
	bus.mu.Lock()
	defer bus.mu.Unlock()
	if localPort == 0 {
		var err error
		localPort, err = bus.allocatePort(func(port int) bool { return bus.udpListen[port] != nil })
		if err != nil {
			return nil, err
		}
	}
	if bus.udpListen[localPort] != nil {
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
