//go:build js && wasm

package netbus

import (
	"bytes"
	"io"
	"os"
	"syscall/js"
	"testing"
	"time"
)

func TestLoopbackPreservesBurst(t *testing.T) {
	bus := newLoopbackBus()
	listener, err := bus.ListenTCP(8080)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	writer, err := bus.DialTCP(listener.Port())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	reader, _, _, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close() })

	var want []byte
	for i := range 1000 {
		want = append(want, byte(i), byte(i>>8))
	}
	wrote := make(chan error, 1)
	go func() {
		for off := 0; off < len(want); off += 2 {
			if _, err := writer.Write(want[off : off+2]); err != nil {
				wrote <- err
				return
			}
		}
		wrote <- writer.Close()
	}()
	// Let the writer reach queue capacity before the reader starts.
	time.Sleep(20 * time.Millisecond)
	got, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-wrote; err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("got %d bytes, want %d ordered bytes", len(got), len(want))
	}
}

func TestLoopbackListenerClosesUnaccepted(t *testing.T) {
	bus := newLoopbackBus()
	listener, err := bus.ListenTCP(8080)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := bus.DialTCP(listener.Port())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := listener.Accept(); err != io.EOF {
		t.Fatalf("Accept after Close returned %v", err)
	}
	if _, err := conn.Write([]byte("closed")); err != io.ErrClosedPipe {
		t.Fatalf("Write after listener discarded the connection returned %v", err)
	}
}

func TestLoopbackEphemeralPortsWrap(t *testing.T) {
	bus := newLoopbackBus()
	bus.nextEphPort = 65535
	fixed, err := bus.ListenTCP(65535)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fixed.Close() })
	listener, err := bus.ListenTCP(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	if p := listener.Port(); p <= 0 || p >= 65535 {
		t.Fatalf("ephemeral port out of range: %d", p)
	}
}

func TestLoopbackCloseWakesBlockedIO(t *testing.T) {
	bus := newLoopbackBus()
	listener, err := bus.ListenTCP(8080)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	client, err := bus.DialTCP(listener.Port())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	server, _, port, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	if _, err := bus.ListenTCP(port); err == nil {
		t.Fatal("bound an active TCP source port")
	}

	data := bytes.Repeat([]byte{17}, loopTCPFrame*loopTCPWindow)
	if n, err := client.Write(data); n != len(data) || err != nil {
		t.Fatalf("filled receive window: n=%d err=%v", n, err)
	}
	result := make(chan error, 2)
	go func() {
		_, err := client.Write([]byte{23})
		result <- err
	}()
	go func() {
		_, err := client.Read(make([]byte, 1))
		result <- err
	}()
	select {
	case err := <-result:
		t.Fatalf("I/O returned before close: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	got := map[error]int{<-result: 1}
	got[<-result]++
	if got[io.EOF] != 1 || got[io.ErrClosedPipe] != 1 {
		t.Fatalf("closed I/O returned %v", got)
	}
	received, err := io.ReadAll(server)
	if !bytes.Equal(received, data) || err != nil {
		t.Fatalf("drain after peer close: %d/%d bytes, %v", len(received), len(data), err)
	}
	rebound, err := bus.ListenTCP(port)
	if err != nil {
		t.Fatalf("could not reuse TCP source port: %v", err)
	}
	defer rebound.Close()
}

func TestLoopbackEphemeralPortExhaustion(t *testing.T) {
	bus := newLoopbackBus()
	for p := firstEphemeralPort; p <= lastEphemeralPort; p++ {
		bus.tcpSources[p] = true
	}
	if _, err := bus.ListenTCP(0); err == nil {
		t.Fatal("allocated an occupied port")
	}
	delete(bus.tcpSources, lastEphemeralPort)
	listener, err := bus.ListenTCP(0)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if listener.Port() != lastEphemeralPort {
		t.Fatalf("allocated %d, want %d", listener.Port(), lastEphemeralPort)
	}
}

func TestLoopbackUDPPortBinding(t *testing.T) {
	bus := getLoopbackBus()
	dialer := &WSDialer{}
	const fixedPort = 65535
	fixed, err := dialer.OpenUDP(fixedPort)
	if err != nil {
		t.Fatal(err)
	}
	defer fixed.Close()
	if _, err := dialer.OpenUDP(fixedPort); err == nil {
		t.Fatal("opened two UDP sockets on the same port")
	}
	bus.mu.Lock()
	next := bus.nextEphPort
	bus.nextEphPort = fixedPort
	bus.mu.Unlock()
	defer func() {
		bus.mu.Lock()
		bus.nextEphPort = next
		bus.mu.Unlock()
	}()
	temporary, err := dialer.OpenUDP(0)
	if err != nil {
		t.Fatal(err)
	}
	defer temporary.Close()
	source := temporary.(*wsUDPConn).localPort
	if source != firstEphemeralPort {
		t.Fatalf("UDP source=%d, want %d", source, firstEphemeralPort)
	}
	if n, err := temporary.SendTo([]byte("ping"), "localhost", fixedPort); n != 4 || err != nil {
		t.Fatalf("send loopback packet: n=%d err=%v", n, err)
	}
	pkt, err := fixed.RecvFrom()
	if err != nil || string(pkt.Data) != "ping" || pkt.Port != source {
		t.Fatalf("UDP receive = %#v, %v", pkt, err)
	}
}

func testBroadcastBus(t *testing.T, name string) *loopbackBus {
	t.Helper()
	bus := newLoopbackBus()
	bus.openChannel(name)
	if !bus.hasChannel() {
		t.Fatal("BroadcastChannel unavailable")
	}
	t.Cleanup(func() {
		bus.bc.Call("removeEventListener", "message", bus.onMsg)
		bus.bc.Call("close")
		bus.onMsg.Release()
	})
	return bus
}

func TestLoopbackBroadcastStreamAndListenerSelection(t *testing.T) {
	name := "wasmany-loopback-test-" + randomHexID()
	dialer := testBroadcastBus(t, name)
	first := testBroadcastBus(t, name)
	second := testBroadcastBus(t, name)
	firstListener, err := first.ListenTCP(8080)
	if err != nil {
		t.Fatal(err)
	}
	defer firstListener.Close()
	secondListener, err := second.ListenTCP(8080)
	if err != nil {
		t.Fatal(err)
	}
	defer secondListener.Close()

	client, err := dialer.DialTCP(8080)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	selected, unused := firstListener, second
	if client.(*localLoopConn).remote == second.peerID {
		selected, unused = secondListener, first
	}
	unused.mu.Lock()
	conns := len(unused.tcpConns)
	queued := len(unused.tcpListen[8080].pending)
	unused.mu.Unlock()
	if conns != 0 || queued != 0 {
		t.Fatalf("another Worker received the connection: %d registered, %d queued", conns, queued)
	}
	server, _, _, err := selected.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	payload := make([]byte, 2*loopTCPWindow*loopTCPFrame+37)
	for i := range payload {
		payload[i] = byte(i*17 + i/503)
	}
	wrote := make(chan error, 1)
	go func() {
		_, err := client.Write(payload)
		wrote <- err
	}()
	select {
	case err := <-wrote:
		t.Fatalf("cross-worker writer exceeded the receive window: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(server, got); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("cross-worker payload mismatch: %v", err)
	}
	if err := <-wrote; err != nil {
		t.Fatal(err)
	}
	if n, err := server.Write([]byte("done")); n != 4 || err != nil {
		t.Fatalf("reply: n=%d err=%v", n, err)
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	reply, err := io.ReadAll(client)
	if err != nil || string(reply) != "done" {
		t.Fatalf("reply arrived as %q, %v", reply, err)
	}
}

func TestLoopbackLegacyBroadcastPeer(t *testing.T) {
	name := "wasmany-loopback-legacy-" + randomHexID()
	dialer := testBroadcastBus(t, name)
	legacy := js.Global().Get("BroadcastChannel").New(name)
	closed := make(chan struct{}, 1)
	onMessage := js.FuncOf(func(_ js.Value, args []js.Value) any {
		msg := args[0].Get("data")
		switch msg.Get("kind").String() {
		case "tcp-syn":
			legacy.Call("postMessage", map[string]any{
				"from": "legacy", "kind": "tcp-synack", "connId": msg.Get("connId"), "to": msg.Get("from"),
			})
		case "tcp-data":
			legacy.Call("postMessage", map[string]any{
				"from": "legacy", "kind": "tcp-data", "connId": msg.Get("connId"), "data": msg.Get("data"),
			})
		case "tcp-fin":
			closed <- struct{}{}
		}
		return nil
	})
	legacy.Call("addEventListener", "message", onMessage)
	t.Cleanup(func() {
		legacy.Call("removeEventListener", "message", onMessage)
		legacy.Call("close")
		onMessage.Release()
	})
	conn, err := dialer.DialTCP(8080)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if conn.(*localLoopConn).flow {
		t.Fatal("legacy peer advertised no credit support")
	}
	if _, err := conn.Write([]byte("legacy")); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, len("legacy"))
	if _, err := io.ReadFull(conn, reply); err != nil || string(reply) != "legacy" {
		t.Fatalf("legacy reply = %q, %v", reply, err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("legacy peer did not receive tcp-fin")
	}
}

func TestLoopbackAcrossWorkers(t *testing.T) {
	role := os.Getenv("WASMANY_NETBUS_ROLE")
	if role == "" {
		t.Skip("run through pkg/netbus/browser.cjs")
	}
	bus := testBroadcastBus(t, os.Getenv("WASMANY_NETBUS_CHANNEL"))
	const port = 8080
	payload := bytes.Repeat([]byte("browser worker "), 100000)
	if role == "listener" {
		listener, err := bus.ListenTCP(port)
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		js.Global().Call("postMessage", "netbus-listening")
		conn, _, _, err := listener.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		// Reading in small pieces exercises the credit return for completed
		// frames independently of the application's read boundaries.
		buffer := make([]byte, 997)
		for offset := 0; offset < len(payload); {
			n, err := conn.Read(buffer)
			if err != nil || !bytes.Equal(buffer[:n], payload[offset:offset+n]) {
				t.Fatalf("worker input differs at byte %d: %v", offset, err)
			}
			offset += n
		}
		if _, err := conn.Write([]byte("ok")); err != nil {
			t.Fatal(err)
		}
		return
	}
	conn, err := bus.DialTCP(port)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if n, err := conn.Write(payload); n != len(payload) || err != nil {
		t.Fatalf("worker write: %d/%d bytes, %v", n, len(payload), err)
	}
	got, err := io.ReadAll(conn)
	if err != nil || string(got) != "ok" {
		t.Fatalf("worker reply=%q, %v", got, err)
	}
}

func TestWSUDPCloseDuringPendingHandshakeAndConcurrentDeliver(t *testing.T) {
	// Install a mock JS WebSocket that never fires 'open', then verify Close()
	// unblocks SendTo/ensureRemoteWS immediately via closeCh (H1) and concurrent
	// deliverLocal + Close() never panics with send-on-closed-channel (B1).
	prevWS := js.Global().Get("WebSocket")
	defer js.Global().Set("WebSocket", prevWS)

	mockCtor := js.FuncOf(func(this js.Value, args []js.Value) any {
		obj := js.Global().Get("Object").New()
		listeners := map[string][]js.Value{}
		addFn := js.FuncOf(func(_ js.Value, a []js.Value) any {
			ev := a[0].String()
			listeners[ev] = append(listeners[ev], a[1])
			return nil
		})
		remFn := js.FuncOf(func(_ js.Value, a []js.Value) any {
			return nil
		})
		closeFn := js.FuncOf(func(_ js.Value, _ []js.Value) any {
			for _, fn := range listeners["close"] {
				fn.Invoke(js.Global().Get("Object").New())
			}
			return nil
		})
		obj.Set("addEventListener", addFn)
		obj.Set("removeEventListener", remFn)
		obj.Set("close", closeFn)
		return obj
	})
	defer mockCtor.Release()
	js.Global().Set("WebSocket", mockCtor)

	dialer := &WSDialer{BaseWSURL: "ws://127.0.0.1:1/api/net"}
	uc, err := dialer.OpenUDP(0)
	if err != nil {
		t.Fatal(err)
	}
	sendDone := make(chan error, 1)
	go func() {
		_, serr := uc.SendTo([]byte("stun"), "198.51.100.1", 3478)
		sendDone <- serr
	}()
	// Concurrent deliverLocal spam while Close() runs
	spamDone := make(chan struct{})
	go func() {
		defer close(spamDone)
		u := uc.(*wsUDPConn)
		for i := 0; i < 500; i++ {
			u.deliverLocal(UDPPacket{Data: []byte("x"), Host: "127.0.0.1", Port: 9})
		}
	}()
	time.Sleep(15 * time.Millisecond)
	startClose := time.Now()
	_ = uc.Close()
	select {
	case err := <-sendDone:
		if err == nil {
			t.Fatal("expected SendTo error on closed UDP socket")
		}
	case <-time.After(1 * time.Second):
		t.Fatal("H1 regression: Close() did not abort pending 10s WebSocket UDP handshake!")
	}
	if elapsed := time.Since(startClose); elapsed > 500*time.Millisecond {
		t.Fatalf("Close() took %v (>500ms)", elapsed)
	}
	<-spamDone
}
