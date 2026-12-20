package harmony

import "github.com/felix021/wasmany/pkg/ios/arm64"

const (
	pthreadRWLockSize = 56
	pthreadRWAttrSize = 8
)

type pthreadRWLock struct {
	writer  uint64
	readers map[uint64]uint32
}

func pthreadRWAttr(name string, c *arm64.CPU) uint64 {
	addr, arg, memory := c.X[0], c.X[1], c.Mem
	if addr%4 != 0 || !napiWritable(memory, addr, pthreadRWAttrSize) {
		return pthreadEINVAL
	}
	if name == "pthread_rwlockattr_init" {
		memory.Write64(addr, 0)
		return 0
	}
	if memory.Read32(addr) != 0 {
		return pthreadEINVAL
	}
	switch name {
	case "pthread_rwlockattr_destroy":
		memory.Write32(addr, pthreadDestroyed)
	case "pthread_rwlockattr_getpshared":
		if !napiWritable(memory, arg, 4) {
			return pthreadEINVAL
		}
		memory.Write32(arg, 0)
	case "pthread_rwlockattr_setpshared":
		if uint32(arg) != 0 {
			return pthreadEINVAL
		}
	}
	return 0
}

func (m *nativeModule) pthreadRWLock(name string, c *arm64.CPU) (uint64, error) {
	addr, arg, memory := c.X[0], c.X[1], c.Mem
	if addr%8 != 0 || !napiWritable(memory, addr, pthreadRWLockSize) {
		return pthreadEINVAL, nil
	}
	if name != "pthread_rwlock_init" && memory.Read32(addr) != 0 {
		return pthreadEINVAL, nil
	}
	state, self := &m.pthreads, m.pthreadSelf()
	lock := state.rwlocks[addr]
	switch name {
	case "pthread_rwlock_init", "pthread_rwlock_destroy":
		if lock != nil || m.visitPthreadRWWaiters(addr, func(*pthreadWait) bool { return true }) {
			return pthreadEBUSY, nil
		}
		if name == "pthread_rwlock_destroy" {
			memory.Write32(addr, pthreadDestroyed)
		} else {
			if arg != 0 {
				if _, ok := memory.Slice(arg, pthreadRWAttrSize); !ok || arg%4 != 0 || memory.Read32(arg) != 0 {
					return pthreadEINVAL, nil
				}
			}
			var data [pthreadRWLockSize]byte
			memory.WriteBytes(addr, data[:])
		}
		return 0, nil
	case "pthread_rwlock_unlock":
		if lock == nil || lock.writer != self && lock.readers[self] == 0 {
			return pthreadEPERM, nil
		}
		if lock.writer == self {
			lock.writer = 0
		} else if lock.readers[self] > 1 {
			lock.readers[self]--
		} else {
			delete(lock.readers, self)
		}
		if lock.writer == 0 && len(lock.readers) == 0 {
			delete(state.rwlocks, addr)
		}
		return 0, nil
	}
	kind := pthreadReadWait
	if name == "pthread_rwlock_wrlock" || name == "pthread_rwlock_trywrlock" {
		kind = pthreadWriteWait
	}
	wait := pthreadWait{kind: kind, object: addr, owner: self}
	if t := state.active; t != nil && t.wait.kind == kind && t.wait.object == addr {
		wait = t.wait
	} else if kind == pthreadWriteWait {
		state.rwTicket++
		wait.ticket = state.rwTicket
	}
	if !m.pthreadCanRun(&wait) {
		if name == "pthread_rwlock_tryrdlock" || name == "pthread_rwlock_trywrlock" {
			return pthreadEBUSY, nil
		}
		if ret, err := m.waitForPthread(c, wait); ret != 0 || err != nil {
			return ret, err
		}
	}
	// A main-thread wait can run workers that release or acquire the lock.
	lock = state.rwlocks[addr]
	if lock == nil {
		if len(state.rwlocks) >= pthreadMaxLocks {
			return pthreadEAGAIN, nil
		}
		if state.rwlocks == nil {
			state.rwlocks = make(map[uint64]*pthreadRWLock)
		}
		lock = &pthreadRWLock{}
		state.rwlocks[addr] = lock
	}
	if kind == pthreadWriteWait {
		lock.writer = self
	} else {
		if lock.readers[self] == ^uint32(0) {
			return pthreadEAGAIN, nil
		}
		if lock.readers == nil {
			lock.readers = make(map[uint64]uint32)
		}
		lock.readers[self]++
	}
	return 0, nil
}

func (m *nativeModule) visitPthreadRWWaiters(addr uint64, visit func(*pthreadWait) bool) bool {
	match := func(w *pthreadWait) bool {
		return w != nil && w.object == addr && (w.kind == pthreadReadWait || w.kind == pthreadWriteWait) && visit(w)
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

func (m *nativeModule) pthreadRWBlocked(w *pthreadWait, blockedBy func(uint64) bool) bool {
	if lock := m.pthreads.rwlocks[w.object]; lock != nil {
		if lock.writer != 0 && blockedBy(lock.writer) {
			return true
		}
		if w.kind == pthreadReadWait {
			if lock.readers[w.owner] != 0 {
				return false // Recursive readers can release all references without waiting on a writer.
			}
		} else {
			for reader := range lock.readers {
				if blockedBy(reader) {
					return true
				}
			}
		}
	}
	// Queued writers retain their order, and a new reader cannot bypass them.
	return m.visitPthreadRWWaiters(w.object, func(other *pthreadWait) bool {
		return other.kind == pthreadWriteWait && (w.kind == pthreadReadWait || other.ticket < w.ticket) && blockedBy(other.owner)
	})
}

func (m *nativeModule) releasePthreadRWLocks(owner uint64) {
	for addr, lock := range m.pthreads.rwlocks {
		if lock.writer == owner {
			lock.writer = 0
		}
		delete(lock.readers, owner)
		if lock.writer == 0 && len(lock.readers) == 0 {
			delete(m.pthreads.rwlocks, addr)
		}
	}
}
