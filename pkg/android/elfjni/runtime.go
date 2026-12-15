package elfjni

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/felix021/wasmany/pkg/android/rt"
	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

type TrapFunc func(cpu *arm64.CPU) error

type epollEntry struct {
	events uint32
	data   uint64
}

type VFSFile struct {
	mu     sync.Mutex
	Path   string
	Data   []byte
	Offset int64
	Flags  int
	IsDir  bool
	DirEnt []string
	DirIdx int
	Kind   string // "", "pipe_r", "pipe_w", "eventfd", "epoll", "devnull", "urandom", "stdout", "stderr", "sock_tcp", "sock_udp"
	Buf    []byte
	Peer   *VFSFile
	EvVal  uint64
	Closed bool

	// Epoll interest list (when Kind == "epoll")
	EpollMap map[int32]epollEntry

	// Socket state (implemented in net.go)
	Sock *NetSocket

	// ALooper callback info if registered
	LooperCb   uint64
	LooperData uint64
}

type threadState struct {
	tid       uint64
	cpu       *arm64.CPU
	errnoAddr uint64
	pthKeys   map[uint32]uint64
	doneCh    chan struct{}
	retVal    uint64
}

type Runtime struct {
	VM  *vm.VM
	Env *rt.Env
	Mem *mem.Memory
	CPU *arm64.CPU

	mu           sync.Mutex
	mainCPUMu    sync.Mutex
	mainCPUBusy  atomic.Bool
	booted       bool
	jniPoolMu    sync.Mutex
	jniPool      []*arm64.CPU
	nextLoadBase uint64
	LoadedLibs   map[string]*LoadedELF
	ExportSyms   map[string]uint64 // exported symbol name -> guest VA

	// Host symbol trampolines starting at mem.ImportBase (stride 4)
	trapMu       sync.RWMutex
	nextTrapAddr uint64
	traps        map[uint64]TrapFunc
	trapNames    map[uint64]string
	symTramp     map[string]uint64
	unimplLogged map[string]bool

	// Bionic / POSIX / Threading state
	environAddr uint64
	stderrAddr  uint64
	sFAddr      uint64
	fdMu        sync.Mutex
	nextFD      int32
	fds         map[int32]*VFSFile

	thMu       sync.Mutex
	nextTid    uint64
	threads    map[uint64]*threadState
	nextPthKey uint32
	pthOnceMu     sync.Mutex
	pthOnce       map[uint64]chan struct{}
	bootMonoStart time.Time
	atexitFns     []uint64

	// Futex wait queues (addr -> []chan struct{})
	futexMu      sync.Mutex
	futexWaiters map[uint64][]chan struct{}

	// I/O readiness broadcast for epoll_wait / poll / blocking pipe / eventfd / socket
	ioMu     sync.Mutex
	ioNotify chan struct{}

	// ALooper state (per-looper or global main looper)
	looperMu     sync.Mutex
	looperAddr   uint64
	looperFds    map[int32]looperWatch
	looperWakeCh chan struct{}

	// Shutdown channel
	closedOnce sync.Once
	closedCh   chan struct{}

	// Network backend (TCP & UDP dialer; defaults to direct Go net in CLI, WebSocket relay in Wasm)
	NetDialer NetDialer

	// Synthetic DNS map (10.250.x.y <-> hostname) so browser Wasm doesn't need raw DNS
	dnsMu     sync.Mutex
	dnsHostIP map[string]uint32
	dnsIPHost map[uint32]string
	nextDynIP uint32

	// JNI state
	jniMu         sync.Mutex
	jniCallMu     sync.Mutex // serializes Dalvik VM execution across native pthreads
	jniEnvPtr     uint64     // JNIEnv* (points to jniTableAddr)
	jniTableAddr  uint64     // JNINativeInterface* (234 * 8 bytes)
	javaVMPtr     uint64     // JavaVM* (points to jvmTableAddr)
	jvmTableAddr  uint64     // JNIInvokeInterface* (8 * 8 bytes)
	nextHandle    uint64
	handles       map[uint64]*vm.Object
	objToGlobal   map[*vm.Object]uint64
	nextMid       uint64
	methodIDs     map[uint64]*vm.Method
	methodKeyToID map[string]uint64
	nextFid       uint64
	fieldIDs      map[uint64]*jniFieldRef
	fieldKeyToID  map[string]uint64
	registeredNat map[string]uint64 // "Lcls;.name(desc)" -> guest VA
	pendingExc    map[uint64]*vm.Object
	jniFuncs      map[uint64]TrapFunc
	jniFuncNames  map[uint64]string
	totalSteps     uint64
	gfx            *ndkGfxState
	sigMu          sync.RWMutex
	sigActions     map[int]sigActionEntry
	seccompFilters [][]bpfInsn
}

type looperWatch struct {
	looper uint64
	fd     int32
	ident  int32
	events int32
	cb     uint64
	data   uint64
}

type jniFieldRef struct {
	Class  *vm.Class
	Name   string
	Sig    string
	Static bool
}

func New(v *vm.VM, env *rt.Env) *Runtime {
	m := mem.New()
	r := &Runtime{
		VM:            v,
		Env:           env,
		Mem:           m,
		nextLoadBase:  mem.ImageBase,
		LoadedLibs:    make(map[string]*LoadedELF),
		ExportSyms:    make(map[string]uint64),
		nextTrapAddr:  mem.ImportBase,
		traps:         make(map[uint64]TrapFunc),
		trapNames:     make(map[uint64]string),
		symTramp:      make(map[string]uint64),
		unimplLogged:  make(map[string]bool),
		nextFD:        10,
		fds:           make(map[int32]*VFSFile),
		sigActions:    make(map[int]sigActionEntry),
		nextTid:       2000,
		threads:       make(map[uint64]*threadState),
		nextPthKey:    1,
		pthOnce:       make(map[uint64]chan struct{}),
		bootMonoStart: time.Now(),
		futexWaiters:  make(map[uint64][]chan struct{}),
		ioNotify:      make(chan struct{}),
		looperFds:     make(map[int32]looperWatch),
		looperWakeCh:  make(chan struct{}, 16),
		closedCh:      make(chan struct{}),
		dnsHostIP:     make(map[string]uint32),
		dnsIPHost:     make(map[uint32]string),
		nextDynIP:     0x0afa0001, // 10.250.0.1
		nextHandle:    0x1000,
		handles:       make(map[uint64]*vm.Object),
		objToGlobal:   make(map[*vm.Object]uint64),
		nextMid:       0x20000,
		methodIDs:     make(map[uint64]*vm.Method),
		methodKeyToID: make(map[string]uint64),
		nextFid:       0x40000,
		fieldIDs:      make(map[uint64]*jniFieldRef),
		fieldKeyToID:  make(map[string]uint64),
		registeredNat: make(map[string]uint64),
		pendingExc:    make(map[uint64]*vm.Object),
		jniFuncs:      make(map[uint64]TrapFunc),
		jniFuncNames:  make(map[uint64]string),
	}
	r.CPU = arm64.New(m, r.onTrap)
	r.CPU.OnSVC = r.handleLinuxSVC
	r.CPU.MaxSteps = 0 // long-lived interactive native runtime
	r.CPU.ThreadID = 1000
	r.threads[1000] = &threadState{
		tid:       1000,
		errnoAddr: m.Calloc(1, 16),
		pthKeys:   make(map[uint32]uint64),
		doneCh:    make(chan struct{}),
	}

	// Initialize standard FDs 0, 1, 2
	r.fds[0] = &VFSFile{Path: "/dev/stdin", Kind: "devnull"}
	r.fds[1] = &VFSFile{Path: "/dev/stdout", Kind: "stdout"}
	r.fds[2] = &VFSFile{Path: "/dev/stderr", Kind: "stderr"}

	r.initBionic()
	r.initJNI()
	r.initGraphicsAndGameNDK()
	if env != nil {
		env.OpenNativeFD = r.OpenVFSFile
		env.CloseNativeFD = r.CloseFD
	}
	return r
}

func (r *Runtime) OpenVFSFile(p string, flags int) int32 {
	if r.Env == nil || r.Env.VFS == nil {
		return -1
	}
	p = r.Env.VFS.Norm(p)
	data, ok := r.Env.VFS.ReadFile(p)
	if !ok {
		if (flags & 0x40) != 0 { // O_CREAT
			_ = r.Env.VFS.WriteFile(p, []byte{})
			data = []byte{}
		} else {
			return -1
		}
	}
	return r.allocFD(&VFSFile{Path: p, Data: data, Flags: flags})
}

func (r *Runtime) CloseFD(fd int32) {
	r.fdMu.Lock()
	f := r.fds[fd]
	delete(r.fds, fd)
	r.fdMu.Unlock()
	if f != nil {
		f.mu.Lock()
		f.Closed = true
		f.mu.Unlock()
	}
}

func (r *Runtime) Close() {
	r.closedOnce.Do(func() {
		close(r.closedCh)
		r.signalIO()
		r.fdMu.Lock()
		for _, f := range r.fds {
			if f.Sock != nil {
				f.Sock.Close()
			}
		}
		r.fdMu.Unlock()
	})
}

func (r *Runtime) TotalARM64Steps() uint64 {
	return r.CPU.Steps + atomic.LoadUint64(&r.totalSteps)
}

func (r *Runtime) threadOf(cpu *arm64.CPU) *threadState {
	tid := cpu.ThreadID
	if tid == 0 {
		tid = 1000
	}
	r.thMu.Lock()
	ts := r.threads[tid]
	if ts == nil {
		ts = &threadState{
			tid:       tid,
			errnoAddr: r.Mem.Calloc(1, 16),
			pthKeys:   make(map[uint32]uint64),
			doneCh:    make(chan struct{}),
		}
		r.threads[tid] = ts
	}
	r.thMu.Unlock()
	return ts
}

func (r *Runtime) signalIO() {
	r.ioMu.Lock()
	close(r.ioNotify)
	r.ioNotify = make(chan struct{})
	r.ioMu.Unlock()
}

func (r *Runtime) ioNotifyCh() chan struct{} {
	r.ioMu.Lock()
	ch := r.ioNotify
	r.ioMu.Unlock()
	return ch
}

func (r *Runtime) log(format string, args ...any) {
	if r.VM != nil {
		r.VM.Log(format, args...)
	} else {
		fmt.Printf(format+"\n", args...)
	}
}

func (r *Runtime) allocTrap(name string, fn TrapFunc) uint64 {
	r.trapMu.Lock()
	defer r.trapMu.Unlock()
	addr := r.nextTrapAddr
	r.nextTrapAddr += 4
	r.traps[addr] = fn
	r.trapNames[addr] = name
	return addr
}

func (r *Runtime) onTrap(cpu *arm64.CPU, pc uint64) error {
	r.trapMu.RLock()
	fn, ok := r.traps[pc]
	name := r.trapNames[pc]
	if !ok {
		fn, ok = r.jniFuncs[pc]
		name = r.jniFuncNames[pc]
	}
	r.trapMu.RUnlock()
	if ok {
		return fn(cpu)
	}
	r.trapMu.Lock()
	name = r.trapNames[pc]
	if name == "" {
		name = r.jniFuncNames[pc]
	}
	wildPC := name == "" && pc >= r.nextTrapAddr
	if name == "" {
		name = fmt.Sprintf("0x%x", pc)
	}
	seen := r.unimplLogged[name]
	r.unimplLogged[name] = true
	r.trapMu.Unlock()
	if wildPC {
		return fmt.Errorf("invalid wild branch target PC=0x%x (tid=%d LR=0x%x)", pc, cpu.ThreadID, cpu.X[30])
	}
	if !seen {
		r.log("[arm64-unimpl] %s (tid=%d LR=0x%x X0=0x%x X1=0x%x)", name, cpu.ThreadID, cpu.X[30], cpu.X[0], cpu.X[1])
	}
	cpu.X[0] = 0
	return nil
}

// LoadFromAPK locates lib/arm64-v8a/lib<name>.so inside the mounted APK and loads it.
func (r *Runtime) LoadFromAPK(libName string) error {
	r.mu.Lock()
	if _, ok := r.LoadedLibs[libName]; ok {
		r.mu.Unlock()
		return nil
	}
	r.mu.Unlock()

	candidates := []string{
		"lib/arm64-v8a/lib" + libName + ".so",
		"lib/arm64-v8a/" + libName,
	}
	var data []byte
	var found string
	for _, c := range candidates {
		if b, ok := r.Env.APKFiles[c]; ok {
			data = b
			found = c
			break
		}
	}
	if data == nil {
		return fmt.Errorf("native library %q not found in APK (tried lib/arm64-v8a)", libName)
	}
	r.log("[elf] Loading %s (%d bytes)", found, len(data))
	return r.LoadLibrary(libName, data)
}

// MarkBooted signals that initial main-thread Activity boot is complete and
// subsequent WebView/JNI callbacks should execute on pooled worker CPUs so
// they never deadlock the main ALooper thread (PumpALooper).
func (r *Runtime) MarkBooted() {
	r.booted = true
}

func (r *Runtime) acquireJNICPU() *arm64.CPU {
	r.jniPoolMu.Lock()
	if n := len(r.jniPool); n > 0 {
		c := r.jniPool[n-1]
		r.jniPool = r.jniPool[:n-1]
		r.jniPoolMu.Unlock()
		return c
	}
	r.jniPoolMu.Unlock()

	r.thMu.Lock()
	tid := r.nextTid
	r.nextTid++
	ts := &threadState{
		tid:       tid,
		errnoAddr: r.Mem.Calloc(1, 16),
		pthKeys:   make(map[uint32]uint64),
		doneCh:    make(chan struct{}),
	}
	const stackSize = 512 * 1024
	stackBase := r.Mem.AllocThreadStack(stackSize)
	tlsBase := r.Mem.Calloc(1, 4096)
	c := arm64.New(r.Mem, r.onTrap)
	c.OnSVC = r.handleLinuxSVC
	c.SP = (stackBase + stackSize - 64) &^ 15
	c.TLSAddr = tlsBase + 0x100
	c.ThreadID = tid
	c.MaxSteps = 0
	ts.cpu = c
	r.threads[tid] = ts
	r.thMu.Unlock()
	return c
}

func (r *Runtime) releaseJNICPU(c *arm64.CPU) {
	r.jniPoolMu.Lock()
	r.jniPool = append(r.jniPool, c)
	r.jniPoolMu.Unlock()
}

// monoNow returns a realistic monotonic clock duration (12h uptime + elapsed runtime).
func (r *Runtime) monoNow() time.Duration {
	if r.bootMonoStart.IsZero() {
		return 12 * time.Hour
	}
	return 12*time.Hour + time.Since(r.bootMonoStart)
}

// doFutex implements Linux futex(uaddr, op, val, timeout) shared between libc syscall() and raw SVC #0.
func (r *Runtime) doFutex(uaddr uint64, rawOp int32, val uint32, timeoutPtr uint64) (int, int32) {
	op := rawOp & 0x7f
	switch op {
	case 0, 9: // FUTEX_WAIT / FUTEX_WAIT_BITSET
		r.futexMu.Lock()
		cur := r.Mem.Read32(uaddr)
		if cur != val {
			r.futexMu.Unlock()
			return 0, errEAGAIN
		}
		ch := make(chan struct{}, 1)
		r.futexWaiters[uaddr] = append(r.futexWaiters[uaddr], ch)
		r.futexMu.Unlock()

		var timerCh <-chan time.Time
		if timeoutPtr != 0 {
			sec := int64(r.Mem.Read64(timeoutPtr))
			nsec := int64(r.Mem.Read64(timeoutPtr + 8))
			var d time.Duration
			if op == 9 { // FUTEX_WAIT_BITSET uses absolute time (realtime if CLOCK_REALTIME bit 0x100 set, else monotonic)
				if (rawOp&0x100) != 0 || sec >= 1_000_000_000 {
					d = time.Until(time.Unix(sec, nsec))
				} else {
					d = time.Duration(sec)*time.Second + time.Duration(nsec)*time.Nanosecond - r.monoNow()
				}
			} else {
				d = time.Duration(sec)*time.Second + time.Duration(nsec)*time.Nanosecond
			}
			if d < 0 {
				d = 0
			}
			if d > 5*time.Second {
				d = 5 * time.Second
			}
			timerCh = time.After(d)
		}
		removeWaiter := func() {
			r.futexMu.Lock()
			list := r.futexWaiters[uaddr]
			for i, w := range list {
				if w == ch {
					list = append(list[:i], list[i+1:]...)
					if len(list) == 0 {
						delete(r.futexWaiters, uaddr)
					} else {
						r.futexWaiters[uaddr] = list
					}
					break
				}
			}
			r.futexMu.Unlock()
		}
		select {
		case <-ch:
			return 0, 0
		case <-timerCh:
			removeWaiter()
			return 0, errETIMEDOUT
		case <-r.closedCh:
			removeWaiter()
			return 0, errEINTR
		}
	case 1, 10: // FUTEX_WAKE / FUTEX_WAKE_BITSET
		nWake := int(int32(val))
		if nWake < 0 {
			nWake = 1
		}
		r.futexMu.Lock()
		list := r.futexWaiters[uaddr]
		woken := 0
		for woken < nWake && len(list) > 0 {
			ch := list[0]
			list = list[1:]
			select {
			case ch <- struct{}{}:
			default:
			}
			woken++
		}
		if len(list) == 0 {
			delete(r.futexWaiters, uaddr)
		} else {
			r.futexWaiters[uaddr] = list
		}
		r.futexMu.Unlock()
		return woken, 0
	default:
		return 0, 0
	}
}

// DrainNativeThreads is kept as a helper to yield briefly and pump ALooper callbacks.
func (r *Runtime) DrainNativeThreads() {
	r.PumpALooper()
}

// DumpThreads returns a concise diagnostic summary of active ARM64 threads and ALooper FDs.
func (r *Runtime) DumpThreads() string {
	var sb strings.Builder
	r.thMu.Lock()
	for tid, ts := range r.threads {
		if ts.cpu != nil {
			fmt.Fprintf(&sb, "tid=%d PC=0x%x LR=0x%x steps=%d\n", tid, ts.cpu.PC, ts.cpu.X[30], ts.cpu.Steps)
		}
	}
	r.thMu.Unlock()
	r.looperMu.Lock()
	for fd, w := range r.looperFds {
		f := r.getFD(fd)
		if f != nil {
			f.mu.Lock()
			fmt.Fprintf(&sb, "alooper fd=%d kind=%s buf=%d ev=%d cb=0x%x\n", fd, f.Kind, len(f.Buf), f.EvVal, w.cb)
			f.mu.Unlock()
		}
	}
	r.looperMu.Unlock()
	return sb.String()
}
