package vm

import (
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/felix021/wasmany/internal/guesttime"
)

type objMonitor struct {
	mu          sync.Mutex
	owner       int64
	depth       int32
	lockWaiters []chan struct{}
	waiters     []chan struct{}
}

func curGoroutineID() int64 {
	var buf [48]byte
	n := runtime.Stack(buf[:], false)
	// Format: "goroutine 123 [running]:\n"
	var id int64
	i := len("goroutine ")
	for i < n && buf[i] >= '0' && buf[i] <= '9' {
		id = id*10 + int64(buf[i]-'0')
		i++
	}
	return id
}

// Close signals all sleeping/waiting Java threads to exit cleanly.
func (v *VM) Close() {
	if v == nil || v.Done == nil {
		return
	}
	v.doneOnce.Do(func() {
		close(v.Done)
	})
}

// HasGIL reports whether the current goroutine holds the VM GIL.
// CurrentGoroutineID returns the active Go goroutine identifier for Java Lock/Condition ownership tracking.
func CurrentGoroutineID() int64 {
	return curGoroutineID()
}

func (v *VM) HasGIL() bool {
	if v == nil {
		return false
	}
	return atomic.LoadInt64(&v.gilOwner) == curGoroutineID()
}

// ExecutionTime is the cumulative time the guest has held the interpreter
// lock. Call from the owning thread. Waiting to enter the VM, sleeping and
// blocking operations that yield the lock do not advance this clock.
func (v *VM) ExecutionTime() time.Duration {
	if v.gilDepth == 0 {
		return v.gilElapsed
	}
	return v.gilElapsed + time.Since(v.gilStart)
}

// LockGIL acquires the reentrant VM global interpreter lock so multiple Java threads
// (goroutines) and JNI callbacks execute Dalvik bytecode without data races.
func (v *VM) LockGIL() {
	if v == nil {
		return
	}
	gid := curGoroutineID()
	if atomic.LoadInt64(&v.gilOwner) == gid {
		v.gilDepth++
		return
	}
	v.multiThreaded.Store(true)
	atomic.AddInt32(&v.gilWaiters, 1)
	v.gilMu.Lock()
	atomic.AddInt32(&v.gilWaiters, -1)
	atomic.StoreInt64(&v.gilOwner, gid)
	v.gilDepth = 1
	v.gilStart = time.Now()
}

// UnlockGIL releases one recursion level of the VM GIL.
func (v *VM) UnlockGIL() {
	if v == nil {
		return
	}
	gid := curGoroutineID()
	if atomic.LoadInt64(&v.gilOwner) != gid {
		return
	}
	v.gilDepth--
	if v.gilDepth <= 0 {
		v.gilElapsed += time.Since(v.gilStart)
		v.gilDepth = 0
		atomic.StoreInt64(&v.gilOwner, 0)
		v.gilMu.Unlock()
	}
}

// YieldGIL temporarily releases the VM GIL (and saves/restores active thread identity)
// while running blocking I/O, monitor waits, sleeps, or native ARM64 JNI calls.
func (v *VM) YieldGIL(fn func()) {
	if v == nil {
		fn()
		return
	}
	gid := curGoroutineID()
	if atomic.LoadInt64(&v.gilOwner) != gid {
		fn()
		return
	}
	depth := v.gilDepth
	var saved any
	if v.OnYieldSave != nil {
		saved = v.OnYieldSave()
	}
	_, isBg := v.bgGids.Load(gid)
	if isBg {
		atomic.AddInt32(&v.runnableBg, -1)
	}
	v.multiThreaded.Store(true)
	v.gilElapsed += time.Since(v.gilStart)
	v.gilDepth = 0
	atomic.StoreInt64(&v.gilOwner, 0)
	v.gilMu.Unlock()

	defer func() {
		if isBg {
			atomic.AddInt32(&v.runnableBg, 1)
		}
		atomic.AddInt32(&v.gilWaiters, 1)
		v.gilMu.Lock()
		atomic.AddInt32(&v.gilWaiters, -1)
		atomic.StoreInt64(&v.gilOwner, gid)
		v.gilStart = time.Now()
		v.gilDepth = depth
		if v.OnYieldRestore != nil {
			v.OnYieldRestore(saved)
		}
	}()

	fn()
}

// SpawnThread runs fn in a real background goroutine synchronized via the VM GIL.
// Returns false if the active background thread cap has been reached (caller may fall back to PostBg).
func (v *VM) SpawnThread(fn func()) bool {
	if v == nil || atomic.LoadInt32(&v.activeBg) >= 64 {
		return false
	}
	select {
	case <-v.Done:
		return false
	default:
	}
	v.multiThreaded.Store(true)
	atomic.AddInt32(&v.activeBg, 1)
	atomic.AddInt32(&v.runnableBg, 1)
	go func() {
		gid := curGoroutineID()
		v.bgGids.Store(gid, struct{}{})
		v.LockGIL()
		defer func() {
			v.ReleaseMonitorsFor(gid)
			v.bgGids.Delete(gid)
			atomic.AddInt32(&v.runnableBg, -1)
			atomic.AddInt32(&v.activeBg, -1)
			v.UnlockGIL()
		}()
		fn()
	}()
	return true
}

// SleepGIL sleeps for ms milliseconds while releasing the GIL. Returns true if VM closed.
func (v *VM) SleepGIL(ms int64) bool {
	if ms <= 0 {
		v.YieldGIL(func() { runtime.Gosched() })
		return false
	}
	closed := false
	v.YieldGIL(func() {
		closed = guesttime.Sleep(time.Duration(ms)*time.Millisecond, v.Done)
	})
	return closed
}

func (v *VM) getMonitor(id uint64) *objMonitor {
	v.monMu.Lock()
	defer v.monMu.Unlock()
	if v.monitors == nil {
		v.monitors = make(map[uint64]*objMonitor)
	}
	m := v.monitors[id]
	if m == nil {
		m = &objMonitor{}
		v.monitors[id] = m
	}
	return m
}

// MonitorEnter acquires the reentrant Java object monitor for obj (yielding the GIL if contended).
func (v *VM) MonitorEnter(obj *Object) {
	if v == nil || obj == nil {
		return
	}
	gid := atomic.LoadInt64(&v.gilOwner)
	if gid == 0 {
		return
	}
	m := v.getMonitor(uint64(obj.ID))
	for {
		m.mu.Lock()
		if m.owner == 0 || m.owner == gid {
			m.owner = gid
			m.depth++
			m.mu.Unlock()
			return
		}
		ch := make(chan struct{}, 1)
		m.lockWaiters = append(m.lockWaiters, ch)
		m.mu.Unlock()
		v.YieldGIL(func() {
			select {
			case <-ch:
			case <-v.Done:
			}
		})
		select {
		case <-v.Done:
			return
		default:
		}
	}
}

// MonitorExit releases one recursion level of obj's Java monitor.
func (v *VM) MonitorExit(obj *Object) {
	if v == nil || obj == nil {
		return
	}
	gid := atomic.LoadInt64(&v.gilOwner)
	if gid == 0 {
		return
	}
	v.monMu.Lock()
	m := v.monitors[uint64(obj.ID)]
	v.monMu.Unlock()
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.owner == gid {
		m.depth--
		if m.depth <= 0 {
			m.depth = 0
			m.owner = 0
			if len(m.lockWaiters) > 0 {
				w := m.lockWaiters[0]
				m.lockWaiters = m.lockWaiters[1:]
				select {
				case w <- struct{}{}:
				default:
				}
			}
		}
	}
	m.mu.Unlock()
}

// ReleaseMonitorsFor releases any Java object monitors still owned by gid (e.g. on thread exit).
func (v *VM) ReleaseMonitorsFor(gid int64) {
	if v == nil || gid == 0 {
		return
	}
	v.monMu.Lock()
	mons := make([]*objMonitor, 0, len(v.monitors))
	for _, m := range v.monitors {
		mons = append(mons, m)
	}
	v.monMu.Unlock()
	for _, m := range mons {
		m.mu.Lock()
		if m.owner == gid {
			m.depth = 0
			m.owner = 0
			if len(m.lockWaiters) > 0 {
				w := m.lockWaiters[0]
				m.lockWaiters = m.lockWaiters[1:]
				select {
				case w <- struct{}{}:
				default:
				}
			}
		}
		m.mu.Unlock()
	}
}

// Returns true if woken because the VM was closed.
func (v *VM) WaitMonitor(obj *Object, timeoutMs int64) bool {
	if v == nil || obj == nil {
		return false
	}
	gid := atomic.LoadInt64(&v.gilOwner)
	m := v.getMonitor(uint64(obj.ID))
	ch := make(chan struct{}, 1)
	var savedDepth int32
	m.mu.Lock()
	m.waiters = append(m.waiters, ch)
	if gid != 0 && m.owner == gid {
		savedDepth = m.depth
		m.depth = 0
		m.owner = 0
		if len(m.lockWaiters) > 0 {
			w := m.lockWaiters[0]
			m.lockWaiters = m.lockWaiters[1:]
			select {
			case w <- struct{}{}:
			default:
			}
		}
	}
	m.mu.Unlock()

	closed := false
	v.YieldGIL(func() {
		if timeoutMs > 0 {
			t := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
			defer t.Stop()
			select {
			case <-ch:
			case <-t.C:
			case <-v.Done:
				closed = true
			}
		} else {
			select {
			case <-ch:
			case <-v.Done:
				closed = true
			}
		}
	})

	// Clean up waiter entry if timed out
	m.mu.Lock()
	for i, w := range m.waiters {
		if w == ch {
			m.waiters = append(m.waiters[:i], m.waiters[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
	if savedDepth > 0 && !closed {
		for i := int32(0); i < savedDepth; i++ {
			v.MonitorEnter(obj)
		}
	}
	return closed
}

// NotifyMonitor wakes one (all=false) or all (all=true) threads waiting on obj's monitor.
func (v *VM) NotifyMonitor(obj *Object, all bool) {
	if v == nil || obj == nil {
		return
	}
	v.monMu.Lock()
	m := v.monitors[uint64(obj.ID)]
	v.monMu.Unlock()
	if m == nil {
		return
	}
	m.mu.Lock()
	if all {
		for _, w := range m.waiters {
			select {
			case w <- struct{}{}:
			default:
			}
		}
		m.waiters = nil
	} else if len(m.waiters) > 0 {
		w := m.waiters[0]
		m.waiters = m.waiters[1:]
		select {
		case w <- struct{}{}:
		default:
		}
	}
	m.mu.Unlock()
}
