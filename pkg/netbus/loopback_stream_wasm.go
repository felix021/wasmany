//go:build js && wasm

package netbus

import (
	"io"
	"sync"
)

const (
	loopTCPWindow = 64
	loopTCPFrame  = 16 << 10
	legacyFrames  = 256
	legacyBytes   = 4 << 20
)

type localLoopConn struct {
	bus        *loopbackBus
	id         string
	sourcePort int
	peer       *localLoopConn

	mu      sync.Mutex
	changed *sync.Cond
	remote  string
	flow    bool
	credit  int
	rx      [][]byte
	rxHead  int
	rxCount int
	rxBytes int
	readErr error
	closed  bool

	writeMu sync.Mutex
}

func newLoopConn(bus *loopbackBus, id string, sourcePort int, remote string, flow bool) *localLoopConn {
	slots := legacyFrames
	if flow {
		slots = loopTCPWindow
	}
	c := &localLoopConn{
		bus: bus, id: id, sourcePort: sourcePort, remote: remote, flow: flow,
		credit: loopTCPWindow, rx: make([][]byte, slots),
	}
	c.changed = sync.NewCond(&c.mu)
	return c
}

func (c *localLoopConn) setRemote(peer string, flow bool) {
	c.mu.Lock()
	c.remote, c.flow = peer, flow
	c.mu.Unlock()
}

func (c *localLoopConn) matchesPeer(peer string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.closed && c.remote == peer
}

// Called from a JavaScript event callback as well as the local writer. It
// never waits for a reader, so a slow connection cannot block the Worker.
func (c *localLoopConn) deliver(frame []byte) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.rxCount == len(c.rx) || c.rxBytes+len(frame) > legacyBytes ||
		c.flow && (c.rxCount == loopTCPWindow || len(frame) > loopTCPFrame) {
		return false
	}
	position := (c.rxHead + c.rxCount) % len(c.rx)
	c.rx[position] = frame
	c.rxCount++
	c.rxBytes += len(frame)
	c.changed.Broadcast()
	return true
}

func (c *localLoopConn) addCredit(count int) {
	c.mu.Lock()
	if c.flow && count > 0 && count <= loopTCPWindow-c.credit && !c.closed {
		c.credit += count
		c.changed.Broadcast()
	}
	c.mu.Unlock()
}

func (c *localLoopConn) Read(dst []byte) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	c.mu.Lock()
	for c.rxCount == 0 && !c.closed {
		c.changed.Wait()
	}
	if c.rxCount == 0 {
		err := c.readErr
		c.mu.Unlock()
		return 0, err
	}
	read, consumed := 0, 0
	for c.rxCount != 0 && read < len(dst) {
		frame := c.rx[c.rxHead]
		n := copy(dst[read:], frame)
		read += n
		c.rxBytes -= n
		if n < len(frame) {
			c.rx[c.rxHead] = frame[n:]
			break
		}
		c.rx[c.rxHead] = nil
		c.rxHead = (c.rxHead + 1) % len(c.rx)
		c.rxCount--
		consumed++
	}
	remote, flow := c.remote, c.flow
	c.mu.Unlock()

	if flow && consumed > 0 {
		if c.peer != nil {
			c.peer.addCredit(consumed)
		} else {
			c.bus.postBC(map[string]any{"kind": "tcp-credit", "connId": c.id, "to": remote, "count": consumed}, nil)
		}
	}
	return read, nil
}

func (c *localLoopConn) Write(src []byte) (int, error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	written := 0
	for len(src) > 0 {
		c.mu.Lock()
		for c.flow && c.credit == 0 && !c.closed {
			c.changed.Wait()
		}
		if c.closed {
			c.mu.Unlock()
			return written, io.ErrClosedPipe
		}
		n := len(src)
		if c.flow {
			n = min(n, loopTCPFrame)
			c.credit--
		}
		remote := c.remote
		c.mu.Unlock()

		frame := src[:n]
		if c.peer != nil {
			if !c.peer.deliver(append([]byte(nil), frame...)) {
				return written, io.ErrClosedPipe
			}
		} else {
			c.bus.postBC(map[string]any{"kind": "tcp-data", "connId": c.id, "to": remote}, frame)
		}
		written += n
		src = src[n:]
	}
	return written, nil
}

func (c *localLoopConn) stop(err error) bool {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return false
	}
	c.closed = true
	c.readErr = err
	c.changed.Broadcast()
	c.mu.Unlock()

	c.bus.mu.Lock()
	if c.bus.tcpConns[c.id] == c {
		delete(c.bus.tcpConns, c.id)
	}
	if c.sourcePort != 0 {
		delete(c.bus.tcpSources, c.sourcePort)
	}
	c.bus.mu.Unlock()
	return true
}

func (c *localLoopConn) postClose() {
	c.mu.Lock()
	remote, flow := c.remote, c.flow
	c.mu.Unlock()
	if remote == "" {
		return
	}
	c.bus.postBC(map[string]any{"kind": "tcp-close", "connId": c.id, "to": remote}, nil)
	if !flow {
		// The legacy Android loopback implementation uses tcp-fin.
		c.bus.postBC(map[string]any{"kind": "tcp-fin", "connId": c.id, "to": remote}, nil)
	}
}

func (c *localLoopConn) Close() error {
	if !c.stop(io.EOF) {
		return nil
	}
	// Wake a blocked writer above before waiting for the last frame to be
	// delivered. A remote close follows previously posted data on the bus.
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.peer != nil {
		c.peer.stop(io.EOF)
	} else {
		c.postClose()
	}
	return nil
}
