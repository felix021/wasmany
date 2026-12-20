package harmony

import "github.com/felix021/wasmany/pkg/ios/arm64"

const (
	pthreadMutexSize = 40
	pthreadCondSize  = 48
	pthreadDestroyed = ^uint32(0)
	pthreadMaxLocks  = 256
)

type pthreadMutex struct {
	owner uint64
	depth uint32
}

func (m *nativeModule) pthreadSync(name string, c *arm64.CPU) (uint64, error) {
	addr, arg, memory := c.X[0], c.X[1], c.Mem
	switch name {
	case "pthread_rwlockattr_init", "pthread_rwlockattr_destroy", "pthread_rwlockattr_getpshared", "pthread_rwlockattr_setpshared":
		return pthreadRWAttr(name, c), nil
	case "pthread_rwlock_init", "pthread_rwlock_destroy", "pthread_rwlock_rdlock", "pthread_rwlock_tryrdlock",
		"pthread_rwlock_wrlock", "pthread_rwlock_trywrlock", "pthread_rwlock_unlock":
		return m.pthreadRWLock(name, c)
	case "pthread_mutexattr_init", "pthread_mutexattr_destroy", "pthread_mutexattr_settype", "pthread_condattr_init", "pthread_condattr_destroy":
		if addr%4 != 0 || !napiWritable(memory, addr, 4) {
			return pthreadEINVAL, nil
		}
		switch name {
		case "pthread_mutexattr_init", "pthread_condattr_init":
			memory.Write32(addr, 0)
		case "pthread_mutexattr_destroy", "pthread_condattr_destroy":
			memory.Write32(addr, pthreadDestroyed)
		case "pthread_mutexattr_settype":
			if uint32(arg) > 2 || memory.Read32(addr) == pthreadDestroyed {
				return pthreadEINVAL, nil
			}
			memory.Write32(addr, uint32(arg))
		}
		return 0, nil
	case "pthread_cond_init", "pthread_cond_destroy", "pthread_cond_wait", "pthread_cond_signal", "pthread_cond_broadcast":
		return m.pthreadCondition(name, c)
	}
	state := &m.pthreads
	if addr%8 != 0 || !napiWritable(memory, addr, pthreadMutexSize) {
		return pthreadEINVAL, nil
	}
	kind := memory.Read32(addr)
	current := state.mutexes[addr]
	self := m.pthreadSelf()
	switch name {
	case "pthread_mutex_init":
		if current.owner != 0 || m.pthreadHasWaiter(addr, false) {
			return pthreadEBUSY, nil
		}
		kind = 0
		if arg != 0 {
			if _, ok := memory.Slice(arg, 4); !ok {
				return pthreadEINVAL, nil
			}
			kind = memory.Read32(arg)
			if kind > 2 {
				return pthreadEINVAL, nil
			}
		}
		var data [pthreadMutexSize]byte
		memory.WriteBytes(addr, data[:])
		memory.Write32(addr, kind)
	case "pthread_mutex_destroy":
		if kind > 2 {
			return pthreadEINVAL, nil
		}
		if current.owner != 0 || m.pthreadHasWaiter(addr, false) {
			return pthreadEBUSY, nil
		}
		memory.Write32(addr, pthreadDestroyed)
	case "pthread_mutex_unlock":
		if kind > 2 {
			return pthreadEINVAL, nil
		}
		if current.owner != self {
			return pthreadEPERM, nil
		}
		if current.depth > 1 {
			current.depth--
			state.mutexes[addr] = current
		} else {
			delete(state.mutexes, addr)
		}
	case "pthread_mutex_lock", "pthread_mutex_trylock":
		if kind > 2 {
			return pthreadEINVAL, nil
		}
		if self == current.owner && kind == 1 {
			if current.depth == ^uint32(0) {
				return pthreadEAGAIN, nil
			}
			current.depth++
			state.mutexes[addr] = current
			return 0, nil
		}
		if current.owner != 0 {
			if name == "pthread_mutex_trylock" {
				return pthreadEBUSY, nil
			}
			if ret, err := m.waitForPthread(c, pthreadWait{kind: pthreadMutexWait, object: addr}); ret != 0 || err != nil {
				return ret, err
			}
		}
		return m.acquirePthreadMutex(addr), nil
	}
	return 0, nil
}

func (m *nativeModule) acquirePthreadMutex(addr uint64) uint64 {
	state := &m.pthreads
	if len(state.mutexes) >= pthreadMaxLocks {
		return pthreadEAGAIN
	}
	if state.mutexes == nil {
		state.mutexes = make(map[uint64]pthreadMutex)
	}
	state.mutexes[addr] = pthreadMutex{owner: m.pthreadSelf(), depth: 1}
	return 0
}

func (m *nativeModule) pthreadHasWaiter(addr uint64, cond bool) bool {
	match := func(w *pthreadWait) bool {
		if w == nil {
			return false
		}
		if cond {
			return w.kind == pthreadCondWait && w.object == addr
		}
		return w.kind == pthreadMutexWait && w.object == addr || w.kind == pthreadCondWait && w.mutex == addr
	}
	if match(m.pthreads.mainWait) {
		return true
	}
	for _, t := range m.pthreads.threads {
		if t != nil && !t.done && match(&t.wait) {
			return true
		}
	}
	return false
}

func (m *nativeModule) pthreadCondition(name string, c *arm64.CPU) (uint64, error) {
	addr, arg, memory := c.X[0], c.X[1], c.Mem
	state := &m.pthreads
	if addr%8 != 0 || !napiWritable(memory, addr, pthreadCondSize) {
		return pthreadEINVAL, nil
	}
	if name != "pthread_cond_init" && memory.Read32(addr) != 0 {
		return pthreadEINVAL, nil
	}
	switch name {
	case "pthread_cond_init":
		if arg != 0 {
			if _, ok := memory.Slice(arg, 4); !ok || memory.Read32(arg) != 0 {
				return pthreadEINVAL, nil
			}
		}
		if m.pthreadHasWaiter(addr, true) {
			return pthreadEBUSY, nil
		}
		var data [pthreadCondSize]byte
		memory.WriteBytes(addr, data[:])
	case "pthread_cond_destroy":
		if m.pthreadHasWaiter(addr, true) {
			return pthreadEBUSY, nil
		}
		memory.Write32(addr, pthreadDestroyed)
	case "pthread_cond_wait":
		if t := state.active; t != nil && t.wait.kind == pthreadCondWait {
			// The scheduler only resumes a signaled waiter once it can take
			// the mutex again. No other thread runs before this trap.
			if t.wait.object != addr || t.wait.mutex != arg || !m.pthreadCanRun(&t.wait) {
				return pthreadEINVAL, nil
			}
			return m.acquirePthreadMutex(arg), nil
		}
		mx := state.mutexes[arg]
		if mx.owner != m.pthreadSelf() || mx.depth != 1 {
			return pthreadEPERM, nil
		}
		if t := state.active; t != nil && t.inCleanup {
			return pthreadEDEADLK, nil
		}
		delete(state.mutexes, arg)
		status, err := m.waitForPthread(c, pthreadWait{kind: pthreadCondWait, object: addr, mutex: arg})
		if err != nil {
			return status, err
		}
		if state.mutexes[arg].owner != 0 {
			return 0, errPthreadConditionMutex
		}
		if ret := m.acquirePthreadMutex(arg); ret != 0 {
			return 0, errPthreadConditionMutex
		}
		return status, nil
	case "pthread_cond_signal", "pthread_cond_broadcast":
		wake := func(w *pthreadWait) bool {
			if w != nil && w.kind == pthreadCondWait && w.object == addr && !w.signal {
				w.signal = true
				return name == "pthread_cond_signal"
			}
			return false
		}
		if wake(state.mainWait) {
			return 0, nil
		}
		for _, t := range state.threads {
			if t != nil && !t.done && wake(&t.wait) {
				break
			}
		}
	}
	return 0, nil
}
