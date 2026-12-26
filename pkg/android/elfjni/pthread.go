package elfjni

import (
	"errors"
	"fmt"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	defaultPthreadStack = 512 << 10
	minPthreadStack     = 16 << 10
	errESRCH            = 3
	errEDEADLK          = 35
)

// Bionic LP64 pthread_attr_t has flags at 0, stack base at 8, size at
// 16 and guard size at 24, followed by scheduling and reserved fields.
func (r *Runtime) initPthreadAttrs() {
	initAttr := func(ptr, base, size uint64, detached bool) bool {
		buf, ok := r.Mem.Slice(ptr, 56)
		if !ok {
			return false
		}
		clear(buf)
		if detached {
			r.Mem.Write32(ptr, 1)
		}
		r.Mem.Write64(ptr+8, base)
		r.Mem.Write64(ptr+16, size)
		r.Mem.Write64(ptr+24, 4096)
		return true
	}
	r.regSym("pthread_attr_init", func(c *arm64.CPU) error {
		if initAttr(c.X[0], 0, defaultPthreadStack, false) {
			c.X[0] = 0
		} else {
			c.X[0] = errEINVAL
		}
		return nil
	})
	r.regSym("pthread_attr_destroy", func(c *arm64.CPU) error { c.X[0] = 0; return nil })
	r.regSym("pthread_getattr_np", func(c *arm64.CPU) error {
		r.thMu.Lock()
		defer r.thMu.Unlock()
		ts := r.threads[c.X[0]]
		if ts == nil {
			c.X[0] = errESRCH
		} else if !initAttr(c.X[1], ts.stackBase, ts.stackSize, ts.detached) {
			c.X[0] = errEINVAL
		} else {
			c.X[0] = 0
		}
		return nil
	})
	r.regSym("pthread_attr_setdetachstate", func(c *arm64.CPU) error {
		ptr, state := c.X[0], uint32(c.X[1])
		if state > 1 {
			c.X[0] = errEINVAL
			return nil
		}
		r.Mem.Write32(ptr, r.Mem.Read32(ptr)&^1|state)
		c.X[0] = 0
		return nil
	})
	r.regSym("pthread_attr_getdetachstate", func(c *arm64.CPU) error {
		r.Mem.Write32(c.X[1], r.Mem.Read32(c.X[0])&1)
		c.X[0] = 0
		return nil
	})
	r.regSym("pthread_attr_getstack", func(c *arm64.CPU) error {
		r.Mem.Write64(c.X[1], r.Mem.Read64(c.X[0]+8))
		r.Mem.Write64(c.X[2], r.Mem.Read64(c.X[0]+16))
		c.X[0] = 0
		return nil
	})
	r.regSym("pthread_attr_getstacksize", func(c *arm64.CPU) error {
		r.Mem.Write64(c.X[1], r.Mem.Read64(c.X[0]+16))
		c.X[0] = 0
		return nil
	})
	r.regSym("pthread_attr_setstacksize", func(c *arm64.CPU) error {
		if c.X[1] < minPthreadStack {
			c.X[0] = errEINVAL
			return nil
		}
		r.Mem.Write64(c.X[0]+16, c.X[1])
		c.X[0] = 0
		return nil
	})
	r.regSym("pthread_attr_setstack", func(c *arm64.CPU) error {
		if c.X[1] == 0 || c.X[2] < minPthreadStack {
			c.X[0] = errEINVAL
			return nil
		}
		r.Mem.Write64(c.X[0]+8, c.X[1])
		r.Mem.Write64(c.X[0]+16, c.X[2])
		c.X[0] = 0
		return nil
	})
}

// Call with thMu held, after the last guest instruction and exactly once.
func (r *Runtime) reapPthread(ts *threadState) {
	delete(r.threads, ts.tid)
	r.looperMu.Lock()
	delete(r.looperWake, r.looperAddr+ts.tid*16)
	r.looperMu.Unlock()
	r.Mem.Free(ts.errnoAddr)
	r.Mem.Free(ts.tlsBase)
	if !ts.userStack {
		r.Mem.FreeThreadStack(ts.stackBase, ts.stackSize)
	}
}

func (r *Runtime) pthreadDetach(c *arm64.CPU) error {
	r.thMu.Lock()
	defer r.thMu.Unlock()
	ts := r.threads[c.X[0]]
	switch {
	case ts == nil:
		c.X[0] = errESRCH
	case ts.detached || ts.joining:
		c.X[0] = errEINVAL
	default:
		ts.detached = true
		select {
		case <-ts.doneCh:
			r.reapPthread(ts)
		default:
		}
		c.X[0] = 0
	}
	return nil
}

func (r *Runtime) pthreadJoin(c *arm64.CPU) error {
	tid, out := c.X[0], c.X[1]
	r.thMu.Lock()
	ts := r.threads[tid]
	switch {
	case ts == nil:
		c.X[0] = errESRCH
	case tid == c.ThreadID:
		c.X[0] = errEDEADLK
	case ts.detached || ts.joining:
		c.X[0] = errEINVAL
	default:
		// Detect join wait cycles immediately (POSIX EDEADLK).
		visited := map[uint64]bool{c.ThreadID: true}
		for cur := tid; cur != 0; {
			if visited[cur] {
				if cur == c.ThreadID {
					c.X[0] = errEDEADLK
					r.thMu.Unlock()
					return nil
				}
				break
			}
			visited[cur] = true
			nextTS := r.threads[cur]
			if nextTS == nil {
				break
			}
			cur = nextTS.waitingJoin
		}
		callerTS := r.threads[c.ThreadID]
		if callerTS != nil {
			callerTS.waitingJoin = tid
		}
		ts.joining = true
		stallWin := r.joinStallTimeout
		if stallWin <= 0 {
			stallWin = 15 * time.Second
		}
		targetCPU := ts.cpu
		r.thMu.Unlock()

		var joinErr uint64
		completed := false
		waitFn := func() {
			lastProg := targetCPU.ProgressSteps()
			for {
				if r.booted.Load() {
					select {
					case <-ts.doneCh:
						completed = true
					case <-r.closedCh:
						joinErr = errEINTR
					}
					return
				}
				timer := time.NewTimer(stallWin)
				select {
				case <-ts.doneCh:
					timer.Stop()
					completed = true
					return
				case <-r.closedCh:
					timer.Stop()
					joinErr = errEINTR
					return
				case <-timer.C:
					// Prefer completion if doneCh became ready simultaneously with timer.C.
					select {
					case <-ts.doneCh:
						completed = true
						return
					default:
					}
					if r.booted.Load() {
						continue
					}
					curProg := targetCPU.ProgressSteps()
					if curProg != lastProg {
						lastProg = curProg
						continue
					}
					// Only break if unbooted and the joined thread itself made zero instruction/trap progress.
					joinErr = errEDEADLK
					return
				}
			}
		}
		if r.VM != nil && r.VM.HasGIL() {
			r.VM.YieldGIL(waitFn)
		} else {
			waitFn()
		}
		if completed {
			if out != 0 {
				r.Mem.Write64(out, ts.retVal)
			}
			r.thMu.Lock()
			if callerTS != nil && callerTS.waitingJoin == tid {
				callerTS.waitingJoin = 0
			}
			r.reapPthread(ts)
			r.thMu.Unlock()
			c.X[0] = 0
			return nil
		}
		c.X[0] = joinErr
		r.thMu.Lock()
		if callerTS != nil && callerTS.waitingJoin == tid {
			callerTS.waitingJoin = 0
		}
		ts.joining = false
	}
	r.thMu.Unlock()
	return nil
}

func (r *Runtime) pthreadCreate(cpu *arm64.CPU) error {
	tidPtr, attr, startFn, arg := cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[3]
	size, base := uint64(defaultPthreadStack), uint64(0)
	detached := false
	if attr != 0 {
		size = r.Mem.Read64(attr + 16)
		base = r.Mem.Read64(attr + 8)
		detached = r.Mem.Read32(attr)&1 != 0
	}
	if size < minPthreadStack || startFn == 0 {
		cpu.X[0] = errEINVAL
		return nil
	}
	userStack := base != 0
	if userStack {
		if _, ok := r.Mem.Slice(base, size); !ok {
			cpu.X[0] = errEINVAL
			return nil
		}
	} else {
		base = r.Mem.AllocThreadStack(size)
		if base == 0 {
			cpu.X[0] = errEAGAIN
			return nil
		}
	}
	tlsBase := r.Mem.Calloc(1, 4096)
	thCPU := arm64.New(r.Mem, r.onTrap)
	thCPU.OnSVC = r.handleLinuxSVC
	thCPU.OnFault = r.handleFault
	thCPU.FPCR = cpu.FPCR
	thCPU.SP = (base + size - 64) &^ 15
	thCPU.TLSAddr = tlsBase + 0x100
	thCPU.MaxSteps = 0
	ts := &threadState{
		cpu: thCPU, tlsBase: tlsBase, errnoAddr: r.Mem.Calloc(1, 16),
		stackBase: base, stackSize: size, userStack: userStack,
		detached: detached, doneCh: make(chan struct{}), pthread: true,
		pthKeys: make(map[uint32]uint64),
	}
	r.thMu.Lock()
	tid := r.nextTid
	r.nextTid++
	ts.tid = tid
	thCPU.ThreadID = tid
	r.threads[tid] = ts
	r.thMu.Unlock()
	if tidPtr != 0 {
		r.Mem.Write64(tidPtr, tid)
	}
	r.log("[elf] pthread_create(fn=0x%x, arg=0x%x) -> tid=%d", startFn, arg, tid)
	go func() {
		defer func() {
			r.takePthreadExit(ts)
			atomic.AddUint64(&r.totalSteps, thCPU.Steps)
			r.thMu.Lock()
			if ts.detached {
				r.reapPthread(ts)
			}
			close(ts.doneCh)
			r.thMu.Unlock()
		}()
		ret, err := thCPU.Call(startFn, arg)
		exit := r.takePthreadExit(ts)
		if exit != nil {
			ret, err = exit.value, nil
		}
		ts.retVal = ret
		if err == nil && !r.isClosed() && (exit == nil || exit.cleanup) {
			if err = r.runPthreadCleanup(ts); err == nil {
				err = r.runThreadDestructors(ts)
			}
			if err == errPthreadExit && r.takePthreadExit(ts) != nil {
				err = nil
			}
		}
		if err != nil {
			select {
			case <-r.closedCh:
			default:
				_, regs := r.Mem.SnapshotRegions()
				x0 := thCPU.X[0]
				x8 := thCPU.X[8]
				x19 := thCPU.X[19]
				vptr := r.Mem.Read64(x0)
				vptr19 := r.Mem.Read64(x19)
				r.log("[elf-thread %d] exit err: %v (regions=%d X0=0x%x [X0]=0x%x X8=0x%x X19=0x%x [X19]=0x%x X20=0x%x X29=0x%x)",
					tid, err, len(regs), x0, vptr, x8, x19, vptr19, thCPU.X[20], thCPU.X[29])
			}
		}
	}()
	runtime.Gosched()
	cpu.X[0] = 0
	return nil
}

type threadDestructor struct{ fn, arg uint64 }

// linuxClone implements Linux AArch64 clone(flags, newsp, parent_tidptr, tls, child_tidptr) (nr=220).
func (r *Runtime) linuxClone(cpu *arm64.CPU, flags, newsp, ptidPtr, tlsVal, ctidPtr uint64) uint64 {
	const (
		cloneVM           = 0x00000100
		cloneVfork        = 0x00004000
		cloneSetTLS       = 0x00080000
		cloneParentSetTID = 0x00100000
		cloneChildClear   = 0x00200000
		cloneChildSetTID  = 0x01000000
	)
	if (flags & cloneVM) == 0 {
		// Separate-address-space fork(): allocate a synthetic non-zero child PID to parent.
		r.thMu.Lock()
		childPid := r.nextTid + 4000
		r.nextTid++
		r.thMu.Unlock()
		if (flags&cloneParentSetTID) != 0 && ptidPtr != 0 {
			r.Mem.Write32(ptidPtr, uint32(childPid))
		}
		r.log("[elf] clone(fork flags=0x%x) -> childPid=%d", flags, childPid)
		return childPid
	}
	if newsp == 0 {
		// CLONE_VM without a dedicated child stack would corrupt the parent's active stack.
		return ^uint64(errEINVAL - 1)
	}

	tlsBase := r.Mem.Calloc(1, 4096)
	thCPU := arm64.New(r.Mem, r.onTrap)
	thCPU.OnSVC = r.handleLinuxSVC
	thCPU.OnFault = r.handleFault
	thCPU.FPCR = cpu.FPCR
	thCPU.X = cpu.X
	thCPU.V = cpu.V
	thCPU.N, thCPU.Z, thCPU.C, thCPU.O = cpu.N, cpu.Z, cpu.C, cpu.O
	thCPU.X[0] = 0 // child sees clone() == 0
	thCPU.SP = newsp &^ 15
	if (flags&cloneSetTLS) != 0 && tlsVal != 0 {
		thCPU.TLSAddr = tlsVal
	} else if cpu.TLSAddr != 0 {
		thCPU.TLSAddr = cpu.TLSAddr
	} else {
		thCPU.TLSAddr = tlsBase + 0x100
	}
	startPC := cpu.PC + 4
	thCPU.PC = startPC
	thCPU.MaxSteps = 0

	ts := &threadState{
		cpu: thCPU, tlsBase: tlsBase, errnoAddr: r.Mem.Calloc(1, 16),
		stackBase: thCPU.SP, stackSize: 0, userStack: true,
		detached: true, doneCh: make(chan struct{}), pthread: true,
		pthKeys: make(map[uint32]uint64),
	}
	r.thMu.Lock()
	tid := r.nextTid
	r.nextTid++
	ts.tid = tid
	thCPU.ThreadID = tid
	r.threads[tid] = ts
	r.thMu.Unlock()

	if (flags&cloneParentSetTID) != 0 && ptidPtr != 0 {
		r.Mem.Write32(ptidPtr, uint32(tid))
	}
	if (flags&cloneChildSetTID) != 0 && ctidPtr != 0 {
		r.Mem.Write32(ctidPtr, uint32(tid))
	}
	clearTidPtr := uint64(0)
	if (flags & cloneChildClear) != 0 {
		clearTidPtr = ctidPtr
	}
	r.log("[elf] clone(thread flags=0x%x sp=0x%x start=0x%x) -> tid=%d", flags, thCPU.SP, startPC, tid)

	go func() {
		defer func() {
			r.takePthreadExit(ts)
			atomic.AddUint64(&r.totalSteps, thCPU.Steps)
			if clearTidPtr != 0 {
				r.Mem.Write32(clearTidPtr, 0)
				_, _ = r.doFutex(clearTidPtr, 1, 1, 0) // FUTEX_WAKE
			}
			r.thMu.Lock()
			r.reapPthread(ts)
			close(ts.doneCh)
			r.thMu.Unlock()
		}()
		var err error
		const stopSentinel = uint64(0x7fff00000)
		const stepQuantum = uint64(250_000)
		for !r.isClosed() && thCPU.PC != stopSentinel {
			thCPU.MaxSteps = thCPU.Steps + stepQuantum
			err = thCPU.RunUntil(stopSentinel)
			if err != nil && thCPU.PC != stopSentinel && thCPU.Steps >= thCPU.MaxSteps && !r.isClosed() {
				err = nil
				continue
			}
			break
		}
		if r.isClosed() && err == nil {
			err = errRuntimeClosed
		}
		if exit := r.takePthreadExit(ts); exit != nil || err == errPthreadExit {
			err = nil
		}
		if err != nil {
			select {
			case <-r.closedCh:
			default:
				r.log("[elf-clone %d] exit err: %v", tid, err)
			}
		}
	}()
	if (flags & cloneVfork) != 0 {
		select {
		case <-ts.doneCh:
		case <-r.closedCh:
		}
	} else {
		runtime.Gosched()
	}
	return tid
}

// bionicCloneFunc implements Bionic's C-level clone(fn, child_stack, flags, arg, ptid, tls, ctid).
func (r *Runtime) bionicCloneFunc(cpu *arm64.CPU, fnPtr, childStack, flags, arg, ptidPtr, tlsVal, ctidPtr uint64) uint64 {
	const (
		cloneVM           = 0x00000100
		cloneVfork        = 0x00004000
		cloneSetTLS       = 0x00080000
		cloneParentSetTID = 0x00100000
		cloneChildClear   = 0x00200000
		cloneChildSetTID  = 0x01000000
	)
	if fnPtr == 0 || childStack == 0 {
		return ^uint64(errEINVAL - 1)
	}
	if (flags & cloneVM) == 0 {
		return r.linuxClone(cpu, flags, childStack, ptidPtr, tlsVal, ctidPtr)
	}
	const stopSentinel = uint64(0x7fff00000)
	tlsBase := r.Mem.Calloc(1, 4096)
	thCPU := arm64.New(r.Mem, r.onTrap)
	thCPU.OnSVC = r.handleLinuxSVC
	thCPU.OnFault = r.handleFault
	thCPU.FPCR = cpu.FPCR
	thCPU.SP = childStack &^ 15
	thCPU.X[0] = arg
	thCPU.X[30] = stopSentinel
	thCPU.PC = fnPtr
	if (flags&cloneSetTLS) != 0 && tlsVal != 0 {
		thCPU.TLSAddr = tlsVal
	} else if cpu.TLSAddr != 0 {
		thCPU.TLSAddr = cpu.TLSAddr
	} else {
		thCPU.TLSAddr = tlsBase + 0x100
	}
	ts := &threadState{
		cpu: thCPU, tlsBase: tlsBase, errnoAddr: r.Mem.Calloc(1, 16),
		stackBase: thCPU.SP, userStack: true, detached: true,
		doneCh: make(chan struct{}), pthread: true, pthKeys: make(map[uint32]uint64),
	}
	r.thMu.Lock()
	tid := r.nextTid
	r.nextTid++
	ts.tid = tid
	thCPU.ThreadID = tid
	r.threads[tid] = ts
	r.thMu.Unlock()
	if (flags&cloneParentSetTID) != 0 && ptidPtr != 0 {
		r.Mem.Write32(ptidPtr, uint32(tid))
	}
	if (flags&cloneChildSetTID) != 0 && ctidPtr != 0 {
		r.Mem.Write32(ctidPtr, uint32(tid))
	}
	clearTidPtr := uint64(0)
	if (flags & cloneChildClear) != 0 {
		clearTidPtr = ctidPtr
	}
	go func() {
		defer func() {
			r.takePthreadExit(ts)
			atomic.AddUint64(&r.totalSteps, thCPU.Steps)
			if clearTidPtr != 0 {
				r.Mem.Write32(clearTidPtr, 0)
				_, _ = r.doFutex(clearTidPtr, 1, 1, 0)
			}
			r.thMu.Lock()
			r.reapPthread(ts)
			close(ts.doneCh)
			r.thMu.Unlock()
		}()
		const stepQuantum = uint64(250_000)
		for !r.isClosed() && thCPU.PC != stopSentinel {
			thCPU.MaxSteps = thCPU.Steps + stepQuantum
			err := thCPU.RunUntil(stopSentinel)
			if err != nil && thCPU.PC != stopSentinel && thCPU.Steps >= thCPU.MaxSteps && !r.isClosed() {
				continue
			}
			break
		}
	}()
	if (flags & cloneVfork) != 0 {
		select {
		case <-ts.doneCh:
		case <-r.closedCh:
		}
	} else {
		runtime.Gosched()
	}
	return tid
}

var errPthreadExit = errors.New("native pthread exited")

type pthreadExit struct {
	value   uint64
	cleanup bool
}

type pthreadCleanup struct {
	frame uint64
	threadDestructor
}

func (r *Runtime) requestPthreadExit(c *arm64.CPU, value uint64, cleanup bool) error {
	r.thMu.Lock()
	defer r.thMu.Unlock()
	ts := r.threads[c.ThreadID]
	if ts == nil || !ts.pthread {
		if cleanup {
			c.X[30] = mem.SentinelRet
			return nil
		}
		return fmt.Errorf("guest syscall exit(%d)", int32(c.X[0]))
	}
	if ts.exit == nil {
		ts.exit = &pthreadExit{value: value, cleanup: cleanup}
		r.pendingPthreadExits.Add(1)
	}
	return errPthreadExit
}

func (r *Runtime) hasPendingPthreadExit(c *arm64.CPU) bool {
	if r.pendingPthreadExits.Load() == 0 {
		return false
	}
	r.thMu.Lock()
	defer r.thMu.Unlock()
	ts := r.threads[c.ThreadID]
	return ts != nil && ts.exit != nil
}

func (r *Runtime) takePthreadExit(ts *threadState) *pthreadExit {
	r.thMu.Lock()
	defer r.thMu.Unlock()
	exit := ts.exit
	if exit != nil {
		ts.exit = nil
		r.pendingPthreadExits.Add(-1)
	}
	return exit
}

func (r *Runtime) registerPthreadCleanup() {
	r.regSym("__pthread_cleanup_push", func(c *arm64.CPU) error {
		frame, fn, arg := c.X[0], c.X[1], c.X[2]
		ts := r.threadOf(c)
		var previous uint64
		if n := len(ts.cleanup); n > 0 {
			previous = ts.cleanup[n-1].frame
		}
		r.Mem.Write64(frame, previous)
		r.Mem.Write64(frame+8, fn)
		r.Mem.Write64(frame+16, arg)
		ts.cleanup = append(ts.cleanup, pthreadCleanup{frame, threadDestructor{fn, arg}})
		return nil
	})
	r.regSym("__pthread_cleanup_pop", func(c *arm64.CPU) error {
		ts := r.threadOf(c)
		n := len(ts.cleanup)
		if n == 0 || ts.cleanup[n-1].frame != c.X[0] {
			return fmt.Errorf("unbalanced pthread cleanup handler")
		}
		handler := ts.cleanup[n-1]
		ts.cleanup = ts.cleanup[:n-1]
		if c.X[1] != 0 {
			_, err := c.Call(handler.fn, handler.arg)
			return err
		}
		return nil
	})
}

func (r *Runtime) runPthreadCleanup(ts *threadState) error {
	for len(ts.cleanup) > 0 {
		i := len(ts.cleanup) - 1
		handler := ts.cleanup[i]
		ts.cleanup = ts.cleanup[:i]
		if _, err := ts.cpu.Call(handler.fn, handler.arg); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runtime) pthreadOnce(c *arm64.CPU) error {
	const onceComplete = 2
	ptr, init := c.X[0], c.X[1]
	for {
		r.pthOnceMu.Lock()
		if r.Mem.Read32(ptr) == onceComplete {
			r.pthOnceMu.Unlock()
			c.X[0] = 0
			return nil
		}
		ch := r.pthOnce[ptr]
		if ch != nil {
			r.pthOnceMu.Unlock()
			select {
			case <-ch:
				continue
			case <-r.closedCh:
				return errRuntimeClosed
			}
		}
		ch = make(chan struct{})
		r.pthOnce[ptr] = ch
		r.pthOnceMu.Unlock()

		_, err := c.Call(init)
		r.pthOnceMu.Lock()
		if err == nil {
			r.Mem.Write32(ptr, onceComplete)
		}
		delete(r.pthOnce, ptr)
		close(ch)
		r.pthOnceMu.Unlock()
		c.X[0] = 0
		return err
	}
}

func (r *Runtime) runThreadDestructors(ts *threadState) error {
	// C++ thread_local objects are destroyed in reverse registration order.
	for len(ts.exitFns) > 0 {
		n := len(ts.exitFns) - 1
		d := ts.exitFns[n]
		ts.exitFns = ts.exitFns[:n]
		if _, err := ts.cpu.Call(d.fn, d.arg); err != nil {
			return err
		}
	}
	// POSIX allows a destructor to set a key again. Clear both representations
	// before each callback and don't hold thMu while guest code is running.
	var keys []uint32
	for pass := 0; pass < 4; pass++ {
		r.thMu.Lock()
		keys = keys[:0]
		for k, v := range ts.pthKeys {
			if v != 0 && r.pthDestructors[k] != 0 {
				keys = append(keys, k)
			}
		}
		r.thMu.Unlock()
		if len(keys) == 0 {
			break
		}
		for _, k := range keys {
			r.thMu.Lock()
			fn, val := r.pthDestructors[k], ts.pthKeys[k]
			delete(ts.pthKeys, k)
			r.thMu.Unlock()
			if fn == 0 || val == 0 {
				continue
			}
			if k < 120 {
				r.Mem.Write64(ts.cpu.TLSAddr+uint64(k+8)*8, 0)
			}
			if _, err := ts.cpu.Call(fn, val); err != nil {
				return err
			}
		}
	}
	return nil
}
