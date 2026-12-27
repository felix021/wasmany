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

// IsClosed reports whether VM.Close() has been invoked.
func (v *VM) IsClosed() bool {
	return v != nil && v.closed.Load()
}

// Close signals all sleeping/waiting/executing Java threads to exit cleanly
// without acquiring gilMu (preventing deadlock if a worker holds the GIL).
func (v *VM) Close() {
	if v == nil || v.Done == nil {
		return
	}
	v.doneOnce.Do(func() {
		v.closed.Store(true)
		// Force Tier-2 hot loops and C++ step budgets to break out on their very next back-edge.
		atomic.AddInt32(&v.gilWaiters, 1<<20)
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

// TryLockGIL attempts to acquire the reentrant VM GIL without blocking.
// Safe for synchronous js/wasm callbacks running on syscall/js.handleEvent.
func (v *VM) TryLockGIL() bool {
	if v == nil {
		return false
	}
	gid := curGoroutineID()
	if atomic.LoadInt64(&v.gilOwner) == gid {
		v.gilDepth++
		return true
	}
	if !v.gilMu.TryLock() {
		return false
	}
	v.multiThreaded.Store(true)
	atomic.StoreInt64(&v.gilOwner, gid)
	v.gilDepth = 1
	v.gilStart = time.Now()
	return true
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
	callDepth := v.hostCallDepth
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
	v.hostCallDepth = 0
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
		v.hostCallDepth = callDepth
		if v.OnYieldRestore != nil {
			v.OnYieldRestore(saved)
		}
	}()

	fn()
}

// SpawnThread runs fn in a real background goroutine synchronized via the VM GIL.
// Returns false if the active background thread cap has been reached (caller may fall back to PostBg).
// ActiveBackgroundThreads returns the number of active Dalvik background goroutines.
func (v *VM) ActiveBackgroundThreads() int32 {
	if v == nil {
		return 0
	}
	return atomic.LoadInt32(&v.activeBg)
}

// IsBackgroundGoroutine reports whether the current goroutine is a SpawnThread worker.
func (v *VM) IsBackgroundGoroutine() bool {
	if v == nil {
		return false
	}
	_, ok := v.bgGids.Load(curGoroutineID())
	return ok
}

func (v *VM) SpawnThread(fn func()) bool {
	if v == nil || atomic.LoadInt32(&v.activeBg) >= 128 {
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

// YieldScheduler yields the VM GIL to runnable sibling goroutines, and on single-threaded
// js/wasm periodically parks onto the host JavaScript event loop so in-flight fetch(),
// WebSocket, and MessageChannel callbacks are never starved by multi-goroutine GIL ping-pong.
// YieldScheduler yields the VM GIL to runnable sibling goroutines, and on single-threaded
// js/wasm parks briefly every 50ms while still holding gilMu (keeping sibling Dalvik threads
// parked on gilMu) so Go's wasm scheduler drains its run queue and returns to the host JS
// event loop to deliver fetch(), WebSocket, MessageChannel, and Worker postMessage events.
func (v *VM) YieldScheduler() {
	if v == nil || !v.HasGIL() {
		runtime.Gosched()
		return
	}
	if v.closed.Load() {
		return
	}
	if runtime.GOOS == "js" && (v.lastJSEventLoop.IsZero() || time.Since(v.lastJSEventLoop) >= 50*time.Millisecond) {
		v.lastJSEventLoop = time.Now()
		guesttime.Sleep(0, v.Done)
		if v.closed.Load() {
			return
		}
	}
	v.YieldGIL(func() {
		runtime.Gosched()
	})
	v.nextYieldStep = v.Steps + 16384
}

// maybeYieldInterpreter handles periodic cooperative scheduling from interpreter back-edges:
//   - On js/wasm, flushes the host browser event loop every >=50ms even when gilWaiters == 0
//     (skipping YieldGIL when no sibling Dalvik thread is waiting).
//   - When sibling Dalvik threads are waiting on gilMu, yields the GIL.
func (v *VM) maybeYieldInterpreter() {
	if v == nil {
		return
	}
	v.nextYieldStep = v.Steps + 16384
	if v.closed.Load() || !v.HasGIL() {
		return
	}
	if runtime.GOOS == "js" && (v.lastJSEventLoop.IsZero() || time.Since(v.lastJSEventLoop) >= 50*time.Millisecond) {
		v.lastJSEventLoop = time.Now()
		guesttime.Sleep(0, v.Done)
		if v.closed.Load() {
			return
		}
	}
	if atomic.LoadInt32(&v.gilWaiters) > 0 && !v.closed.Load() {
		v.YieldGIL(func() {
			runtime.Gosched()
		})
		v.nextYieldStep = v.Steps + 16384
	}
}

// SleepGIL sleeps for ms milliseconds while releasing the GIL. Returns true if VM closed.
func (v *VM) SleepGIL(ms int64) bool {
	if v.IsClosed() {
		return true
	}
	if ms <= 0 {
		v.YieldScheduler()
		if v != nil && v.Done != nil {
			select {
			case <-v.Done:
				return true
			default:
			}
		}
		return v.IsClosed()
	}
	closed := false
	v.YieldGIL(func() {
		closed = guesttime.Sleep(time.Duration(ms)*time.Millisecond, v.Done)
	})
	return closed || v.IsClosed()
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


func maxHostCallDepth() int32 {
	if runtime.GOOS == "js" {
		// V8 limits the combined JS + Wasm execution stack to ~984 KB; each nested
		// execMethodArena / execDexFastTop frame carries ~3 KB of locals (64 inline
		// dexCallFrames), so capping host re-entry at 160 (~10,240 fast DEX frames)
		// converts unbounded Java/native recursion into a catchable StackOverflowError
		// well before exhausting V8's native Wasm call stack.
		return 160
	}
	return 512
}

func (v *VM) enterHostCall() (ok bool, useGILSlot bool, gid int64) {
	limit := maxHostCallDepth()
	if v.HasGIL() {
		if v.hostCallDepth >= limit {
			return false, true, 0
		}
		v.hostCallDepth++
		return true, true, 0
	}
	gid = curGoroutineID()
	var cur int32
	if prev, loaded := v.extCallDepth.Load(gid); loaded {
		cur = prev.(int32)
	}
	if cur >= limit {
		return false, false, gid
	}
	v.extCallDepth.Store(gid, cur+1)
	return true, false, gid
}

func (v *VM) leaveHostCall(useGILSlot bool, gid int64) {
	if useGILSlot {
		if v.hostCallDepth > 0 {
			v.hostCallDepth--
		}
		return
	}
	if prev, loaded := v.extCallDepth.Load(gid); loaded {
		next := prev.(int32) - 1
		if next <= 0 {
			v.extCallDepth.Delete(gid)
		} else {
			v.extCallDepth.Store(gid, next)
		}
	}
}
