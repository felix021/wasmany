//go:build js && wasm

package netbus

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"sync"
	"syscall/js"
	"time"
)

const (
	firstEphemeralPort = 49152
	lastEphemeralPort  = 65535
	loopbackBacklog    = 64
)

func randomHexID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

type acceptedConn struct {
	conn *localLoopConn
	port int
}

type localTCPListener struct {
	port    int
	bus     *loopbackBus
	ready   *sync.Cond
	pending []acceptedConn
}

func (l *localTCPListener) Accept() (NetConn, string, int, error) {
	l.bus.mu.Lock()
	defer l.bus.mu.Unlock()
	for l.bus.tcpListen[l.port] == l {
		if len(l.pending) != 0 {
			ac := l.pending[0]
			l.pending[0] = acceptedConn{}
			l.pending = l.pending[1:]
			return ac.conn, "127.0.0.1", ac.port, nil
		}
		l.ready.Wait()
	}
	return nil, "", 0, io.EOF
}

func (l *localTCPListener) Port() int { return l.port }

func (l *localTCPListener) Close() error {
	l.bus.mu.Lock()
	if l.bus.tcpListen[l.port] != l {
		l.bus.mu.Unlock()
		return nil
	}
	delete(l.bus.tcpListen, l.port)
	pending := l.pending
	l.pending = nil
	l.ready.Broadcast()
	l.bus.mu.Unlock()

	for _, ac := range pending {
		_ = ac.conn.Close()
	}
	return nil
}

// enqueue runs under the bus lock, which also protects listener shutdown.
func (l *localTCPListener) enqueue(conn *localLoopConn, sourcePort int) {
	l.pending = append(l.pending, acceptedConn{conn: conn, port: sourcePort})
	l.ready.Signal()
}

type pendingDial struct {
	dstPort  int
	selected string
	ready    chan struct{}
	accepted bool
}

type loopbackBus struct {
	peerID string
	bc     js.Value
	onMsg  js.Func

	mu          sync.Mutex
	tcpListen   map[int]*localTCPListener
	udpListen   map[int]*wsUDPConn
	tcpSources  map[int]bool
	tcpConns    map[string]*localLoopConn
	pendingSyns map[string]*pendingDial
	nextEphPort int
}

var (
	lbOnce sync.Once
	lbInst *loopbackBus
)

func newLoopbackBus() *loopbackBus {
	return &loopbackBus{
		peerID:      randomHexID(),
		tcpListen:   make(map[int]*localTCPListener),
		udpListen:   make(map[int]*wsUDPConn),
		tcpSources:  make(map[int]bool),
		tcpConns:    make(map[string]*localLoopConn),
		pendingSyns: make(map[string]*pendingDial),
		nextEphPort: firstEphemeralPort,
	}
}

func (b *loopbackBus) openChannel(name string) {
	if ctor := js.Global().Get("BroadcastChannel"); ctor.Type() == js.TypeFunction {
		b.bc = ctor.New(name)
		b.onMsg = js.FuncOf(func(this js.Value, args []js.Value) any {
			if len(args) > 0 {
				b.handleBCMessage(args[0].Get("data"))
			}
			return nil
		})
		b.bc.Call("addEventListener", "message", b.onMsg)
	}
}

func getLoopbackBus() *loopbackBus {
	lbOnce.Do(func() {
		lbInst = newLoopbackBus()
		lbInst.openChannel("wasmany-loopback-v1")
	})
	return lbInst
}

func (b *loopbackBus) hasChannel() bool {
	return !b.bc.IsUndefined() && !b.bc.IsNull()
}

func (b *loopbackBus) postBC(fields map[string]any, data []byte) {
	if !b.hasChannel() {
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

func portValue(v js.Value) int {
	if v.Type() == js.TypeNumber {
		number := v.Float()
		if number >= 1 && number <= lastEphemeralPort && float64(int(number)) == number {
			return int(number)
		}
	}
	return 0
}

func (b *loopbackBus) handleBCMessage(msg js.Value) {
	if msg.Type() != js.TypeObject || msg.IsNull() {
		return
	}
	from := msg.Get("from")
	to := msg.Get("to")
	if from.Type() != js.TypeString || from.String() == "" || from.String() == b.peerID ||
		(!to.IsUndefined() && (to.Type() != js.TypeString || to.String() != b.peerID)) {
		return
	}
	peer := from.String()
	kind := msg.Get("kind").String()
	if kind == "udp" {
		port := portValue(msg.Get("dstPort"))
		b.mu.Lock()
		conn := b.udpListen[port]
		b.mu.Unlock()
		if conn != nil {
			if data, ok := loopbackBytes(msg.Get("data"), 65536); ok {
				conn.deliverLocal(UDPPacket{Data: data, Host: "127.0.0.1", Port: portValue(msg.Get("srcPort"))})
			}
		}
		return
	}

	ident := msg.Get("connId")
	if ident.Type() != js.TypeString || ident.String() == "" {
		return
	}
	id := ident.String()
	flowValue := msg.Get("flow")
	flow := flowValue.Type() == js.TypeBoolean && flowValue.Bool()

	switch kind {
	case "tcp-syn", "tcp-connect":
		dst, src := portValue(msg.Get("dstPort")), portValue(msg.Get("srcPort"))
		if dst == 0 || src == 0 || (kind == "tcp-connect" && to.IsUndefined()) {
			return
		}
		b.acceptRemote(id, peer, dst, src, kind == "tcp-syn" && flow, kind == "tcp-connect")
	case "tcp-offer":
		b.mu.Lock()
		pending := b.pendingSyns[id]
		if pending != nil && pending.selected == "" {
			pending.selected = peer
			b.postBC(map[string]any{
				"kind": "tcp-connect", "connId": id, "to": peer,
				"dstPort": pending.dstPort, "srcPort": b.tcpConns[id].sourcePort,
			}, nil)
		}
		b.mu.Unlock()
	case "tcp-synack":
		b.mu.Lock()
		pending := b.pendingSyns[id]
		if pending != nil && !pending.accepted && (pending.selected == "" || pending.selected == peer) {
			pending.selected = peer
			pending.accepted = true
			b.tcpConns[id].setRemote(peer, flow)
			close(pending.ready)
		}
		b.mu.Unlock()
	case "tcp-data", "tcp-credit", "tcp-close", "tcp-fin":
		b.mu.Lock()
		c := b.tcpConns[id]
		b.mu.Unlock()
		if c == nil || !c.matchesPeer(peer) {
			return
		}
		switch kind {
		case "tcp-data":
			data, ok := loopbackBytes(msg.Get("data"), legacyBytes)
			if (!ok || len(data) > 0 && !c.deliver(data)) && c.stop(io.ErrUnexpectedEOF) {
				// A legacy sender cannot accept backpressure. Fail the
				// stream explicitly when the receive buffer is exhausted.
				c.postClose()
			}
		case "tcp-credit":
			c.addCredit(portValue(msg.Get("count")))
		case "tcp-close", "tcp-fin":
			c.stop(io.EOF)
		}
	}
}

func loopbackBytes(value js.Value, limit int) ([]byte, bool) {
	if value.IsUndefined() {
		return nil, true
	}
	if value.Type() != js.TypeObject || value.IsNull() || !value.InstanceOf(js.Global().Get("Uint8Array")) {
		return nil, false
	}
	size := value.Get("byteLength").Int()
	if size < 0 || size > limit {
		return nil, false
	}
	data := make([]byte, size)
	js.CopyBytesToGo(data, value)
	return data, true
}

func (b *loopbackBus) acceptRemote(id, peer string, dst, src int, offer, flow bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	listener := b.tcpListen[dst]
	if listener == nil || len(listener.pending) == loopbackBacklog || b.tcpConns[id] != nil {
		return
	}
	if offer {
		// Multiple Workers may offer the same listen port. The dialer
		// selects one before a listener allocates or queues a connection.
		b.postBC(map[string]any{"kind": "tcp-offer", "connId": id, "to": peer}, nil)
		return
	}
	conn := newLoopConn(b, id, 0, peer, flow)
	b.tcpConns[id] = conn
	// The acknowledgement must be sent before Accept can send any bytes.
	b.postBC(map[string]any{"kind": "tcp-synack", "connId": id, "to": peer, "flow": flow}, nil)
	listener.enqueue(conn, src)
}

func checkLoopbackPort(port int) error {
	if port < 0 || port > lastEphemeralPort {
		return fmt.Errorf("invalid loopback port: %d", port)
	}
	return nil
}

func (b *loopbackBus) tcpPortUsed(port int) bool {
	return b.tcpListen[port] != nil || b.tcpSources[port]
}

// allocatePort runs under the bus lock. TCP and UDP have independent bind
// namespaces and share the cycle through the dynamic port range.
func (b *loopbackBus) allocatePort(inUse func(int) bool) (int, error) {
	for range lastEphemeralPort - firstEphemeralPort + 1 {
		port := b.nextEphPort
		b.nextEphPort++
		if b.nextEphPort > lastEphemeralPort {
			b.nextEphPort = firstEphemeralPort
		}
		if !inUse(port) {
			return port, nil
		}
	}
	return 0, fmt.Errorf("no loopback ephemeral ports available")
}

func (b *loopbackBus) ListenTCP(port int) (TCPListener, error) {
	if err := checkLoopbackPort(port); err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if port == 0 {
		var err error
		port, err = b.allocatePort(b.tcpPortUsed)
		if err != nil {
			return nil, err
		}
	}
	if b.tcpPortUsed(port) {
		return nil, fmt.Errorf("address already in use: 127.0.0.1:%d", port)
	}
	listener := &localTCPListener{port: port, bus: b, ready: sync.NewCond(&b.mu)}
	b.tcpListen[port] = listener
	return listener, nil
}

func (b *loopbackBus) DialTCP(port int) (NetConn, error) {
	if err := checkLoopbackPort(port); err != nil || port == 0 {
		return nil, fmt.Errorf("invalid TCP destination port: %d", port)
	}
	b.mu.Lock()
	listener := b.tcpListen[port]
	if listener == nil && !b.hasChannel() {
		b.mu.Unlock()
		return nil, fmt.Errorf("connection refused on browser loopback 127.0.0.1:%d", port)
	}
	if listener != nil && len(listener.pending) == loopbackBacklog {
		b.mu.Unlock()
		return nil, fmt.Errorf("accept queue full on 127.0.0.1:%d", port)
	}
	srcPort, err := b.allocatePort(func(candidate int) bool { return candidate == port || b.tcpPortUsed(candidate) })
	if err != nil {
		b.mu.Unlock()
		return nil, err
	}
	b.tcpSources[srcPort] = true
	if listener != nil {
		client := newLoopConn(b, "", srcPort, "", true)
		server := newLoopConn(b, "", 0, "", true)
		client.peer, server.peer = server, client
		listener.enqueue(server, srcPort)
		b.mu.Unlock()
		return client, nil
	}

	id := randomHexID()
	dial := &pendingDial{dstPort: port, ready: make(chan struct{})}
	client := newLoopConn(b, id, srcPort, "", false)
	b.pendingSyns[id] = dial
	b.tcpConns[id] = client
	b.mu.Unlock()
	b.postBC(map[string]any{"kind": "tcp-syn", "dstPort": port, "srcPort": srcPort, "connId": id, "flow": true}, nil)

	timer := time.NewTimer(350 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-dial.ready:
	case <-timer.C:
	}
	b.mu.Lock()
	delete(b.pendingSyns, id)
	accepted, selected := dial.accepted, dial.selected
	b.mu.Unlock()
	if accepted {
		return client, nil
	}
	client.stop(io.EOF)
	if selected != "" {
		b.postBC(map[string]any{"kind": "tcp-close", "connId": id, "to": selected}, nil)
	}
	return nil, fmt.Errorf("connection refused on browser loopback 127.0.0.1:%d", port)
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
