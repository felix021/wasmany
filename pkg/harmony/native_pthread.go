package harmony

import (
	"errors"
	"fmt"
	"slices"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	pthreadMaxThreads     = 16 // Per Runtime, including completed threads awaiting pthread_join.
	pthreadMaxKeys        = 128
	pthreadDefaultSize    = 256 << 10
	pthreadMinStack       = 16 << 10
	pthreadMaxStack       = 1 << 20
	pthreadTLSSize        = 4 << 10
	pthreadThreadOverhead = 2048
	pthreadBase           = uint64(0x6c0000000000)
	pthreadLimit          = uint64(0x6d0000000000)
	pthreadSlotSize       = 2 << 20
	pthreadMain           = mem.TLSBase

	pthreadQuantum    = 32 << 10
	pthreadFrameSteps = 2 * pthreadQuantum
	pthreadWaitSteps  = 8 * pthreadQuantum
	pthreadMaxSteps   = maxNativeSteps // over the thread's life; pthreadFrameSteps bounds each frame
	pthreadCleanupMax = pthreadQuantum

	pthreadEPERM   = 1
	pthreadESRCH   = 3
	pthreadEIO     = 5
	pthreadEAGAIN  = 11
	pthreadEBUSY   = 16
	pthreadEINVAL  = 22
	pthreadEDEADLK = 35
)

var (
	errPthreadPaused         = errors.New("pthread time slice expired")
	errPthreadWaiting        = errors.New("pthread waiting for another guest thread")
	errPthreadConditionMutex = errors.New("pthread_cond_wait cannot reacquire its mutex within the execution budget")
)

var nativePthreadCalls = map[string]bool{
	"pthread_create": true, "pthread_join": true, "pthread_detach": true,
	"pthread_exit": true, "pthread_self": true, "pthread_equal": true,
	"pthread_attr_init": true, "pthread_attr_destroy": true, "pthread_attr_setstacksize": true,
	"pthread_attr_getstacksize": true, "pthread_attr_getstack": true, "pthread_getattr_np": true,
	"pthread_attr_setdetachstate": true, "pthread_attr_getdetachstate": true,
	"pthread_key_create": true, "pthread_key_delete": true, "pthread_getspecific": true, "pthread_setspecific": true,
	"pthread_mutex_init": true, "pthread_mutex_destroy": true, "pthread_mutex_lock": true,
	"pthread_mutex_trylock": true, "pthread_mutex_unlock": true,
	"pthread_mutexattr_init": true, "pthread_mutexattr_destroy": true, "pthread_mutexattr_settype": true,
	"pthread_cond_init": true, "pthread_cond_destroy": true, "pthread_cond_wait": true,
	"pthread_cond_signal": true, "pthread_cond_broadcast": true,
	"pthread_condattr_init": true, "pthread_condattr_destroy": true,
	"pthread_rwlock_init": true, "pthread_rwlock_destroy": true, "pthread_rwlock_unlock": true,
	"pthread_rwlock_rdlock": true, "pthread_rwlock_tryrdlock": true,
	"pthread_rwlock_wrlock": true, "pthread_rwlock_trywrlock": true,
	"pthread_rwlockattr_init": true, "pthread_rwlockattr_destroy": true,
	"pthread_rwlockattr_getpshared": true, "pthread_rwlockattr_setpshared": true,
	"pthread_once": true,
}

type pthreadWaitKind uint8

const (
	pthreadReady pthreadWaitKind = iota
	pthreadJoin
	pthreadMutexWait
	pthreadCondWait
	pthreadReadWait
	pthreadWriteWait
	pthreadOnceWait
)

type pthreadWait struct {
	kind          pthreadWaitKind
	object        uint64
	mutex         uint64
	signal        bool
	owner, ticket uint64
}

type nativePthreadState struct {
	threads       [pthreadMaxThreads]*nativePthread
	active        *nativePthread
	mainWait      *pthreadWait
	cursor        int
	nextAddr      uint64
	nextKey       uint32
	keys          map[uint32]uint64
	mainTSD       map[uint32]uint64
	mutexes       map[uint64]pthreadMutex
	rwlocks       map[uint64]*pthreadRWLock
	rwTicket      uint64
	onceOwners    map[uint64]uint64
	mainOnceDepth int
}

type nativePthread struct {
	cpu                       *arm64.CPU
	hiTrace                   nativeHiTraceStack
	wait                      pthreadWait
	tsd                       map[uint32]uint64
	once                      []pthreadOnceFrame
	id, stack, charge         uint64
	result, joiner            uint64
	detached, done, inCleanup bool
	err                       error
}

func (m *nativeModule) pthreadCall(name string, c *arm64.CPU) error {
	x := &c.X
	var result uint64
	var err error
	switch name {
	case "pthread_once":
		result, err = m.pthreadOnce(c)
	case "pthread_create":
		result = m.createPthread(c)
	case "pthread_join":
		result, err = m.joinPthread(c)
	case "pthread_detach":
		t := m.findPthread(x[0])
		switch {
		case t == nil:
			result = pthreadESRCH
		case t.detached || t.joiner != 0:
			result = pthreadEINVAL
		default:
			t.detached = true
			if t.done {
				m.reportPthreadError(t)
				m.forgetPthread(t)
			}
		}
	case "pthread_exit":
		if t := m.pthreads.active; t == nil || t.inCleanup {
			return fmt.Errorf("pthread_exit is supported in a worker start routine")
		}
		c.PC = mem.SentinelRet
		return nil
	case "pthread_self":
		result = m.pthreadSelf()
	case "pthread_equal":
		if x[0] == x[1] {
			result = 1
		}
	case "pthread_key_create", "pthread_key_delete", "pthread_getspecific", "pthread_setspecific":
		result = m.pthreadTLS(name, c)
	case "pthread_attr_init", "pthread_attr_destroy", "pthread_attr_setstacksize", "pthread_attr_getstacksize",
		"pthread_attr_setdetachstate", "pthread_attr_getdetachstate", "pthread_attr_getstack":
		result = m.pthreadAttr(name, c)
	case "pthread_getattr_np":
		result = m.readRunningPthreadAttr(c)
	default:
		result, err = m.pthreadSync(name, c)
	}
	if err == nil {
		if t := m.pthreads.active; t != nil {
			t.wait = pthreadWait{}
		}
		x[0] = result
	}
	return err
}

func (m *nativeModule) pthreadSelf() uint64 {
	if active := m.pthreads.active; active != nil {
		return active.id
	}
	return pthreadMain
}

func (m *nativeModule) findPthread(id uint64) *nativePthread {
	for _, t := range m.pthreads.threads {
		if t != nil && t.id == id {
			return t
		}
	}
	return nil
}

func (m *nativeModule) createPthread(c *arm64.CPU) uint64 {
	x, memory, state := &c.X, c.Mem, &m.pthreads
	if !napiWritable(memory, x[0], 8) || !m.image.callable(x[2]) {
		return pthreadEINVAL
	}
	size, detached := uint64(pthreadDefaultSize), false
	if x[1] != 0 {
		var ok bool
		size, detached, ok = readPthreadAttr(memory, x[1])
		if !ok || memory.Read64(x[1]+24) != 0 {
			return pthreadEINVAL
		}
	}
	size = (size + 4095) &^ 4095
	charge := size + pthreadTLSSize + pthreadThreadOverhead
	if m.rt.nativeThreadCount >= pthreadMaxThreads || charge > maxNativeBytes-m.rt.nativeBytes || !m.libcWork(charge/8) {
		return pthreadEAGAIN
	}
	if state.nextAddr == 0 {
		state.nextAddr = pthreadBase
	}
	base := state.nextAddr
	if base >= pthreadLimit {
		return pthreadEAGAIN
	}
	state.nextAddr += pthreadSlotSize
	tls := base + pthreadMaxStack + 8192
	stack := base + 4096
	// The guest memory layer releases mappings tagged mmap-fixed.
	memory.Map(stack, make([]byte, size), "mmap-fixed")
	memory.Map(tls, make([]byte, pthreadTLSSize), "mmap-fixed")
	memory.Write64(tls+0x100, memory.Read64(stackGuard))
	worker := arm64.New(memory, m.trap)
	worker.ThreadID, worker.TLSAddr, worker.SP = tls, tls, stack+size
	worker.PC, worker.X[0], worker.X[30] = x[2], x[3], mem.SentinelRet
	worker.OnSVC, worker.DisableCpp, worker.FPCR = c.OnSVC, c.DisableCpp, c.FPCR
	t := &nativePthread{cpu: worker, id: tls, stack: stack, charge: charge, detached: detached}
	state.threads[slices.Index(state.threads[:], nil)] = t
	m.rt.nativeThreadCount++
	m.rt.nativeBytes += charge
	memory.Write64(x[0], t.id)
	return 0
}

func (m *nativeModule) joinPthread(c *arm64.CPU) (uint64, error) {
	id, out := c.X[0], c.X[1]
	self := m.pthreadSelf()
	if id == self {
		return pthreadEDEADLK, nil
	}
	if id == pthreadMain {
		return pthreadEINVAL, nil
	}
	t := m.findPthread(id)
	if t == nil {
		return pthreadESRCH, nil
	}
	if t.detached || t.joiner != 0 && t.joiner != self || !napiOptional(c.Mem, out, 8) {
		return pthreadEINVAL, nil
	}
	t.joiner = self
	wait := pthreadWait{kind: pthreadJoin, object: id}
	status, err := m.waitForPthread(c, wait)
	if errors.Is(err, errPthreadWaiting) {
		return 0, err
	}
	t.joiner = 0
	if status != 0 || err != nil {
		return status, err
	}
	defer m.forgetPthread(t)
	if t.err != nil {
		return pthreadEIO, nil
	}
	if out != 0 {
		c.Mem.Write64(out, t.result)
	}
	return 0, nil
}

func (m *nativeModule) forgetPthread(t *nativePthread) {
	m.pthreads.threads[slices.Index(m.pthreads.threads[:], t)] = nil
	m.rt.nativeThreadCount--
}

func (m *nativeModule) freePthreadMemory(t *nativePthread) {
	m.forgetQoSThread(t.id)
	t.hiTrace.close()
	t.cpu.Mem.Unmap(t.stack)
	t.cpu.Mem.Unmap(t.id)
	m.rt.nativeBytes -= t.charge
	t.cpu = nil
	t.tsd = nil
}

func (m *nativeModule) releasePthreads() {
	for _, t := range m.pthreads.threads {
		if t != nil {
			if !t.done {
				m.freePthreadMemory(t)
			}
			m.forgetPthread(t)
		}
	}
	m.pthreads = nativePthreadState{}
}

func (m *nativeModule) pthreadCanRun(w *pthreadWait) bool {
	switch w.kind {
	case pthreadJoin:
		t := m.findPthread(w.object)
		return t == nil || t.done
	case pthreadMutexWait:
		return m.pthreads.mutexes[w.object].owner == 0
	case pthreadReadWait, pthreadWriteWait:
		return !m.pthreadRWBlocked(w, func(uint64) bool { return true })
	case pthreadOnceWait:
		return m.pthreads.onceOwners[w.object] == 0
	case pthreadCondWait:
		return w.signal && m.pthreads.mutexes[w.mutex].owner == 0
	default:
		return true
	}
}

func (m *nativeModule) pthreadDependency(w *pthreadWait) uint64 {
	switch w.kind {
	case pthreadJoin:
		return w.object
	case pthreadMutexWait:
		return m.pthreads.mutexes[w.object].owner
	case pthreadOnceWait:
		return m.pthreads.onceOwners[w.object]
	case pthreadCondWait:
		if w.signal {
			return m.pthreads.mutexes[w.mutex].owner
		}
	}
	return 0
}

func (m *nativeModule) pthreadCircular(w *pthreadWait) bool {
	self := m.pthreadSelf()
	var seen [pthreadMaxThreads + 1]uint64
	count := 0
	var reachesSelf func(*pthreadWait) bool
	reachesSelf = func(w *pthreadWait) bool {
		follow := func(owner uint64) bool {
			if owner == self {
				return true
			}
			if owner == 0 || slices.Contains(seen[:count], owner) || count == len(seen) {
				return false
			}
			seen[count] = owner
			count++
			next := m.pthreadWaitFor(owner)
			return next != nil && reachesSelf(next)
		}
		if w.kind == pthreadReadWait || w.kind == pthreadWriteWait {
			return m.pthreadRWBlocked(w, follow)
		}
		return follow(m.pthreadDependency(w))
	}
	return reachesSelf(w)
}

func (m *nativeModule) pthreadWaitFor(id uint64) *pthreadWait {
	if id == pthreadMain {
		return m.pthreads.mainWait
	}
	t := m.findPthread(id)
	if t == nil || t.done {
		return nil
	}
	return &t.wait
}

// Only main-thread calls pump nested worker slices. A child stops at its
// pthread import with arguments and PC intact, and the scheduler retries it
// when the relevant peer changes state.
func (m *nativeModule) waitForPthread(c *arm64.CPU, wait pthreadWait) (uint64, error) {
	if m.pthreadCanRun(&wait) {
		return 0, nil
	}
	if m.pthreadCircular(&wait) {
		return pthreadEDEADLK, nil
	}
	if t := m.pthreads.active; t != nil {
		if t.inCleanup {
			return pthreadEDEADLK, nil
		}
		t.wait = wait
		return 0, errPthreadWaiting
	}
	m.pthreads.mainWait = &wait
	defer func() { m.pthreads.mainWait = nil }()
	c.SetExclState(false, 0, 0, 0)
	limit := min(c.MaxSteps, c.Steps+pthreadWaitSteps)
	for !m.pthreadCanRun(&wait) {
		if c.Steps+2 >= limit {
			return pthreadEAGAIN, nil
		}
		t := m.nextRunnablePthread()
		if t == nil {
			return pthreadEDEADLK, nil
		}
		c.Steps += m.runPthread(t, min(pthreadQuantum, limit-c.Steps-1))
		// Nobody can join a detached thread to learn that it failed.
		if t.done && t.detached {
			m.reportPthreadError(t)
		}
	}
	return 0, nil
}

func (m *nativeModule) nextRunnablePthread() *nativePthread {
	state := &m.pthreads
	for offset := range len(state.threads) {
		index := (state.cursor + offset) % len(state.threads)
		t := state.threads[index]
		if t != nil && !t.done && m.pthreadCanRun(&t.wait) {
			state.cursor = (index + 1) % len(state.threads)
			return t
		}
	}
	return nil
}

func (m *nativeModule) runPthread(t *nativePthread, budget uint64) uint64 {
	c := t.cpu
	previous := c.Steps
	// RunUntil counts the instruction at the stopping PC before reporting the limit.
	c.MaxSteps = previous + min(budget, pthreadMaxSteps-previous) - 1
	m.pthreads.active = t
	err := c.RunUntil(mem.SentinelRet)
	c.SetExclState(false, 0, 0, 0)
	if errors.Is(err, errPthreadWaiting) {
		err = nil
	} else if errors.Is(err, errPthreadPaused) || c.Steps > c.MaxSteps {
		if c.Steps < pthreadMaxSteps {
			err = nil
		} else {
			err = fmt.Errorf("pthread exceeded %d instructions", pthreadMaxSteps)
		}
	}
	if c.PC == mem.SentinelRet || err != nil {
		m.finishPthread(t, err)
	}
	m.pthreads.active = nil
	return c.Steps - previous
}

func (m *nativeModule) reportPthreadError(t *nativePthread) {
	if t.err != nil {
		m.rt.actionDiagnostic = fmt.Sprintf("native pthread %s: %v", m.name, t.err)
	}
}

func (m *nativeModule) finishPthread(t *nativePthread, err error) {
	t.result, t.err, t.done = t.cpu.X[0], err, true
	if t.wait.kind == pthreadJoin {
		if target := m.findPthread(t.wait.object); target != nil && target.joiner == t.id {
			target.joiner = 0
		}
	}
	m.abortPthreadOnce(t)
	if err == nil {
		t.err = m.runPthreadDestructors(t)
	}
	m.abortPthreadOnce(t)
	m.releasePthreadRWLocks(t.id)
	m.freePthreadMemory(t)
	if t.detached {
		m.forgetPthread(t)
	}
}

func (m *nativeModule) hasReadyPthreads() bool {
	for _, t := range m.pthreads.threads {
		if t != nil && !t.done && m.pthreadCanRun(&t.wait) {
			return true
		}
	}
	return false
}

func (rt *Runtime) hasReadyNativePthreads() bool {
	if rt.nativeThreadCount == 0 {
		return false
	}
	for _, m := range rt.native {
		if m.hasReadyPthreads() {
			return true
		}
	}
	return false
}

func (rt *Runtime) runReadyNativePthreads() bool {
	if rt.nativeThreadCount == 0 {
		return false
	}
	var storage [pthreadMaxThreads]string
	names := storage[:0]
	for name, m := range rt.native {
		if m.hasReadyPthreads() {
			names = append(names, name)
			m.work = 0
		}
	}
	if len(names) == 0 {
		return false
	}
	slices.Sort(names)
	index, _ := slices.BinarySearch(names, rt.lastPthreadModule)
	if index < len(names) && names[index] == rt.lastPthreadModule {
		index++
	}

	changed := false
	for steps, idle := uint64(0), 0; steps+1 < pthreadFrameSteps && idle < len(names); index++ {
		name := names[index%len(names)]
		m := rt.native[name]
		t := m.nextRunnablePthread()
		if t == nil {
			idle++
			continue
		}
		idle = 0
		rt.lastPthreadModule = name
		steps += m.runPthread(t, min(pthreadQuantum, pthreadFrameSteps-steps))
		if t.done {
			changed = true
			m.reportPthreadError(t)
		}
	}
	for _, name := range names {
		rt.native[name].work = 0
	}
	if changed {
		rt.invalidateArkSnapshot()
	}
	return changed
}
