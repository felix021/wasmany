package harmony

import (
	"fmt"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	pthreadOnceReturn = mem.SentinelRet + 4
	pthreadOnceDone   = 2
	pthreadOnceDepth  = 16
)

type pthreadOnceFrame struct {
	addr, lr uint64
}

func (m *nativeModule) pthreadOnce(c *arm64.CPU) (uint64, error) {
	addr, callback := c.X[0], c.X[1]
	if addr%4 != 0 || !napiWritable(c.Mem, addr, 4) {
		return pthreadEINVAL, nil
	}
	state := &m.pthreads
	if c.Mem.Read32(addr) == pthreadOnceDone {
		return 0, nil
	}
	if c.Mem.Read32(addr) != 0 || !m.image.callable(callback) {
		return pthreadEINVAL, nil
	}
	if ret, err := m.waitForPthread(c, pthreadWait{kind: pthreadOnceWait, object: addr}); ret != 0 || err != nil {
		return ret, err
	}
	if c.Mem.Read32(addr) == pthreadOnceDone {
		return 0, nil
	}
	t := state.active
	if t == nil && state.mainOnceDepth >= pthreadOnceDepth || t != nil && len(t.once) >= pthreadOnceDepth {
		return pthreadEAGAIN, nil
	}
	if state.onceOwners == nil {
		state.onceOwners = make(map[uint64]uint64)
	}
	state.onceOwners[addr] = m.pthreadSelf()
	if t == nil {
		state.mainOnceDepth++
		defer func() {
			state.mainOnceDepth--
			delete(state.onceOwners, addr)
		}()
		if _, err := c.Call(callback); err != nil {
			return 0, fmt.Errorf("pthread_once initializer: %w", err)
		}
		c.Mem.Write32(addr, pthreadOnceDone)
		return 0, nil
	}
	// Run the initializer on the worker's own CPU and stack. Its ordinary
	// return goes through a trampoline so scheduler slices can suspend it.
	t.once = append(t.once, pthreadOnceFrame{addr: addr, lr: c.X[30]})
	c.PC, c.X[30] = callback, pthreadOnceReturn
	return 0, nil
}

func (m *nativeModule) finishPthreadOnce(c *arm64.CPU) error {
	t := m.pthreads.active
	if t == nil || len(t.once) == 0 {
		return fmt.Errorf("unexpected pthread_once return")
	}
	if c.Steps >= c.MaxSteps {
		if t.inCleanup {
			return fmt.Errorf("pthread_once initializer exceeded cleanup budget")
		}
		return errPthreadPaused
	}
	frame := t.once[len(t.once)-1]
	t.once = t.once[:len(t.once)-1]
	delete(m.pthreads.onceOwners, frame.addr)
	c.Mem.Write32(frame.addr, pthreadOnceDone)
	c.Steps++
	c.X[0], c.X[30], c.PC = 0, frame.lr, frame.lr
	return nil
}

func (m *nativeModule) abortPthreadOnce(t *nativePthread) {
	for _, frame := range t.once {
		delete(m.pthreads.onceOwners, frame.addr)
	}
	t.once = nil
}
