package elfjni

import (
	"fmt"
	"os"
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

type libLoadState struct {
	owner int64
	done  chan struct{}
}

type threadState struct {
	tid       uint64
	cpu       *arm64.CPU
	errnoAddr uint64
	stackBase uint64
	stackSize uint64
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
	loadMu       sync.Mutex
	loadingLibs  map[string]*libLoadState
	mainCPUMu    sync.Mutex
	booted       bool
	mainGID      int64
	traceTraps   bool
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
	hostSyms     map[string]uint64
	unimplLogged map[string]bool

	// Bionic / POSIX / Threading state
	environAddr uint64
	stderrAddr  uint64
	sFAddr      uint64
	fdMu        sync.Mutex
	nextFD      int32
	fds         map[int32]*VFSFile
	fileLocks   *fileLockTable
	symlinks    map[string]string

	thMu          sync.Mutex
	nextTid       uint64
	threads       map[uint64]*threadState
	nextPthKey    uint32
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

	// Synthetic AOSP art::DexFile objects allocated for InMemoryDexClassLoader mCookie
	artDexMu        sync.Mutex
	artDexFiles     []*artDexFileEntry
	artDexSeq       int
	loadedDexHashes map[string]uint64

	// JNI state
	jniMu          sync.Mutex
	jniCallMu      sync.Mutex // serializes Dalvik VM execution across native pthreads
	jniEnvPtr      uint64     // JNIEnv* (points to jniTableAddr)
	jniTableAddr   uint64     // JNINativeInterface* (234 * 8 bytes)
	javaVMPtr      uint64     // JavaVM* (points to jvmTableAddr)
	jvmTableAddr   uint64     // JNIInvokeInterface* (8 * 8 bytes)
	nextHandle     uint64
	handles        map[uint64]*vm.Object
	objToGlobal    map[*vm.Object]uint64
	nextMid        uint64
	methodIDs      map[uint64]*vm.Method
	methodKeyToID  map[string]uint64
	nextFid        uint64
	fieldIDs       map[uint64]*jniFieldRef
	fieldKeyToID   map[string]uint64
	registeredNat  map[string]uint64 // "Lcls;.name(desc)" -> guest VA
	pendingExc     map[uint64]*vm.Object
	jniFuncs       map[uint64]TrapFunc
	jniFuncNames   map[uint64]string
	totalSteps     uint64
	gfx            *ndkGfxState
	sigMu          sync.RWMutex
	sigActions     map[int]sigActionEntry
	seccompFilters [][]bpfInsn

	// Debug trace for allocator/object diagnostics
	dbgTrace bool

	// Track the ARM64 CPU currently executing a trap handler per goroutine so nested
	// Java->native callbacks reuse the originating native thread's CPU (same ThreadID/TLS/stack).
	curCPUMu    sync.Mutex
	curCPUByGid map[int64]*arm64.CPU
}

type looperWatch struct {
	looper uint64
	fd     int32
	ident  int32
	events int32
	cb     uint64
	data   uint64
}

type artDexFileEntry struct {
	ptr       uint64
	lastBegin uint64
	lastSize  uint64
}

type jniFieldRef struct {
	Class  *vm.Class
	Name   string
	Sig    string
	Static bool
}

func New(v *vm.VM, env *rt.Env) *Runtime {
	m := mem.New()
	if os.Getenv("WASMANY_NO_REUSE") != "" {
		m.SetNoReuse(true)
	}
	r := &Runtime{
		VM:            v,
		Env:           env,
		Mem:           m,
		nextLoadBase:  mem.ImageBase,
		LoadedLibs:    make(map[string]*LoadedELF),
		ExportSyms:    make(map[string]uint64),
		loadingLibs:   make(map[string]*libLoadState),
		nextTrapAddr:  mem.ImportBase,
		traps:         make(map[uint64]TrapFunc),
		trapNames:     make(map[uint64]string),
		symTramp:      make(map[string]uint64),
		hostSyms:      make(map[string]uint64),
		unimplLogged:  make(map[string]bool),
		traceTraps:    os.Getenv("WASMANY_TRACE_TRAPS") != "",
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
		dbgTrace:      os.Getenv("WASMANY_DBG_TRACE") != "",
		mainGID:       curGoID(),
	}
	r.CPU = arm64.New(m, r.onTrap)
	r.CPU.OnSVC = r.handleLinuxSVC
	r.CPU.MaxSteps = 0 // long-lived interactive native runtime
	r.CPU.ThreadID = 1000
	r.CPU.TLSAddr = m.TLSAddr()
	r.threads[1000] = &threadState{
		tid:       1000,
		cpu:       r.CPU,
		errnoAddr: m.Calloc(1, 16),
		stackBase: mem.StackBase,
		stackSize: mem.StackSize,
		pthKeys:   make(map[uint32]uint64),
		doneCh:    make(chan struct{}),
	}

	// Initialize standard FDs 0, 1, 2
	r.fds[0] = &VFSFile{Path: "/dev/stdin", Kind: "devnull"}
	r.fds[1] = &VFSFile{Path: "/dev/stdout", Kind: "stdout"}
	r.fds[2] = &VFSFile{Path: "/dev/stderr", Kind: "stderr"}

	r.initBionic()
	r.initZlibAndExtraBionic()
	r.initJNI()
	r.initGraphicsAndGameNDK()
	r.mountSystemELFs()
	if env != nil {
		env.OpenNativeFD = r.OpenVFSFile
		env.CloseNativeFD = r.CloseFD
		env.AllocGuestMem = func(size int) (uint64, []byte) {
			if size <= 0 {
				return 0, nil
			}
			ptr := r.Mem.Malloc(uint64(size))
			if ptr == 0 {
				return 0, nil
			}
			sl, ok := r.Mem.Slice(ptr, uint64(size))
			if !ok {
				return 0, nil
			}
			clear(sl)
			return ptr, sl
		}
		env.AllocArtDexFile = func(dexAddr, dexSize uint64) uint64 {
			// Allocate a standard AOSP Android 10-14 64-bit art::DexFile object in guest memory:
			//   +0x00: vtable*
			//   +0x08: begin_          +0x10: size_
			//   +0x18: data_begin_     +0x20: data_size_
			//   +0x28: location_ (24B libc++ SSO std::string)
			//   +0x40: location_checksum_
			//   +0x48: header_         +0x50: string_ids_
			//   +0x58: type_ids_       +0x60: field_ids_
			//   +0x68: method_ids_     +0x70: proto_ids_
			//   +0x78: class_defs_     +0x80: oat_dex_file_
			//   +0x88: container_
			ptr := r.Mem.Calloc(1, 256)
			r.Mem.Write64(ptr+0x00, 0x7f80248000)
			r.Mem.Write64(ptr+0x08, dexAddr)
			r.Mem.Write64(ptr+0x10, dexSize)
			r.Mem.Write64(ptr+0x18, dexAddr)
			r.Mem.Write64(ptr+0x20, dexSize)
			// libc++ short string "[anonymous]" (len=11 -> tag=22)
			r.Mem.Write8(ptr+0x28, 11<<1)
			_ = r.Mem.WriteBytes(ptr+0x29, []byte("[anonymous]\x00"))
			if dexAddr != 0 && dexSize >= 112 {
				r.Mem.Write32(ptr+0x40, r.Mem.Read32(dexAddr+0x08)) // checksum
				r.Mem.Write64(ptr+0x48, dexAddr)
				if off := uint64(r.Mem.Read32(dexAddr + 0x3c)); off > 0 && off < dexSize {
					r.Mem.Write64(ptr+0x50, dexAddr+off)
				}
				if off := uint64(r.Mem.Read32(dexAddr + 0x44)); off > 0 && off < dexSize {
					r.Mem.Write64(ptr+0x58, dexAddr+off)
				}
				if off := uint64(r.Mem.Read32(dexAddr + 0x54)); off > 0 && off < dexSize {
					r.Mem.Write64(ptr+0x60, dexAddr+off)
				}
				if off := uint64(r.Mem.Read32(dexAddr + 0x5c)); off > 0 && off < dexSize {
					r.Mem.Write64(ptr+0x68, dexAddr+off)
				}
				if off := uint64(r.Mem.Read32(dexAddr + 0x4c)); off > 0 && off < dexSize {
					r.Mem.Write64(ptr+0x70, dexAddr+off)
				}
				if off := uint64(r.Mem.Read32(dexAddr + 0x64)); off > 0 && off < dexSize {
					r.Mem.Write64(ptr+0x78, dexAddr+off)
				}
			}
			r.Mem.Write64(ptr+0x88, ptr+0xc0) // non-null DexFileContainer*
			r.artDexMu.Lock()
			r.artDexFiles = append(r.artDexFiles, &artDexFileEntry{
				ptr:       ptr,
				lastBegin: dexAddr,
				lastSize:  dexSize,
			})
			r.artDexMu.Unlock()
			return ptr
		}
	}
	return r
}

// syncArtDexFiles inspects tracked synthetic art::DexFile structs (allocated for
// InMemoryDexClassLoader mCookie entries) and loads any newly patched in-memory DEX
// buffers into the Dalvik VM.
func (r *Runtime) syncArtDexFiles() {
	if r.Env == nil {
		return
	}
	r.artDexMu.Lock()
	entries := append([]*artDexFileEntry(nil), r.artDexFiles...)
	r.artDexMu.Unlock()
	for _, ent := range entries {
		begin := r.Mem.Read64(ent.ptr + 0x08)
		size := r.Mem.Read64(ent.ptr + 0x10)
		hdr := r.Mem.Read64(ent.ptr + 0x48)
		if (begin == 0 || begin == ent.lastBegin) && hdr != 0 && hdr != ent.lastBegin {
			begin = hdr
		}
		if begin == 0 || (begin == ent.lastBegin && size == ent.lastSize) {
			continue
		}
		if hdrSz := uint64(r.Mem.Read32(begin + 0x20)); hdrSz >= 112 && hdrSz <= 64<<20 && hdrSz > size {
			size = hdrSz
		}
		if size < 112 || size > 64<<20 {
			continue
		}
		if raw, ok := r.Mem.Slice(begin, size); ok && len(raw) >= 8 && raw[0] == 'd' && raw[1] == 'e' && raw[2] == 'x' && raw[3] == '\n' {
			ent.lastBegin = begin
			ent.lastSize = size
			if size <= 512 {
				continue
			}
			key := fmt.Sprintf("%x:%x", begin, size)
			fp := dexContentFingerprint(raw)
			r.artDexMu.Lock()
			if r.loadedDexHashes == nil {
				r.loadedDexHashes = make(map[string]uint64)
			}
			prev, already := r.loadedDexHashes[key]
			changed := !already || prev != fp
			if changed {
				r.loadedDexHashes[key] = fp
				r.artDexSeq++
			}
			seq := r.artDexSeq
			r.artDexMu.Unlock()
			if changed {
				r.Env.LoadDynamicDexBytesLive(fmt.Sprintf("art_cookie_%d.dex", seq), raw)
			}
		}
	}
}

func dexContentFingerprint(b []byte) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	var h uint64 = offset64
	for _, c := range b {
		h ^= uint64(c)
		h *= prime64
	}
	return h
}

func (r *Runtime) OpenVFSFile(p string, flags int) int32 {
	if r.Env == nil || r.Env.VFS == nil {
		return -1
	}
	p = r.Env.VFS.Norm(p)
	wantsWrite := (flags&0x40) != 0 || (flags&0x200) != 0 || (flags&0x3) != 0
	if wantsWrite && !isAppWritableAndroidPath(r.Env.PkgName, p) {
		return -1
	}
	var data []byte
	var ok bool
	if wantsWrite {
		data, ok = r.Env.VFS.ReadFile(p)
	} else {
		data, ok = r.Env.VFS.ReadFileView(p)
	}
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
		if r.curCPUByGid == nil {
			r.curCPUMu.Lock()
			if r.curCPUByGid == nil {
				r.curCPUByGid = make(map[int64]*arm64.CPU)
			}
			r.curCPUMu.Unlock()
		}
		gid := curGoID()
		r.curCPUMu.Lock()
		prevCPU := r.curCPUByGid[gid]
		r.curCPUByGid[gid] = cpu
		r.curCPUMu.Unlock()
		defer func() {
			r.curCPUMu.Lock()
			if prevCPU != nil {
				r.curCPUByGid[gid] = prevCPU
			} else {
				delete(r.curCPUByGid, gid)
			}
			r.curCPUMu.Unlock()
		}()
		if r.traceTraps {
			if name == "strcmp" || name == "strncmp" {
				if cpu.ThreadID == 1000 && !strings.Contains(r.Mem.ReadCString(cpu.X[1]), "classes.dex") {
					r.log("[trap t=%d] %s LR=0x%x X0=0x%x(%q) X1=0x%x(%q) X2=%d", cpu.ThreadID, name, cpu.X[30], cpu.X[0], r.Mem.ReadCString(cpu.X[0]), cpu.X[1], r.Mem.ReadCString(cpu.X[1]), cpu.X[2])
				}
			} else if name == "__vsprintf_chk" {
				dst := cpu.X[0]
				err := fn(cpu)
				r.log("[trap t=%d] __vsprintf_chk LR=0x%x -> %q", cpu.ThreadID, cpu.X[30], r.Mem.ReadCString(dst))
				return err
			} else if name == "posix_memalign" {
				fp := cpu.X[29]
				r.log("[trap t=%d] posix_memalign LR=0x%x bt=[0x%x, 0x%x, 0x%x, 0x%x, 0x%x]",
					cpu.ThreadID, cpu.X[30],
					r.Mem.Read64(fp+8),
					r.Mem.Read64(r.Mem.Read64(fp)+8),
					r.Mem.Read64(r.Mem.Read64(r.Mem.Read64(fp))+8),
					r.Mem.Read64(r.Mem.Read64(r.Mem.Read64(r.Mem.Read64(fp)))+8),
					r.Mem.Read64(r.Mem.Read64(r.Mem.Read64(r.Mem.Read64(r.Mem.Read64(fp))))+8))
			} else if name == "sscanf" || name == "JNI:FindClass" || name == "JNI:GetMethodID" || name == "JNI:GetStaticMethodID" || name == "JNI:GetFieldID" || name == "open" || name == "fopen" || name == "__open_2" {
				r.log("[trap t=%d] %s LR=0x%x X0=0x%x(%q) X1=0x%x(%q) X2=0x%x(%q)", cpu.ThreadID, name, cpu.X[30], cpu.X[0], r.Mem.ReadCString(cpu.X[0]), cpu.X[1], r.Mem.ReadCString(cpu.X[1]), cpu.X[2], r.Mem.ReadCString(cpu.X[2]))
			} else if cpu.ThreadID == 1000 && name != "fread" && name != "fseek" && name != "inflate" && name != "crc32" && name != "memchr" && name != "memcmp" && name != "memset" && name != "memcpy" && name != "malloc" && name != "free" && name != "strlen" {
				r.log("[trap t=%d] %s LR=0x%x X0=0x%x X1=0x%x", cpu.ThreadID, name, cpu.X[30], cpu.X[0], cpu.X[1])
			}
		}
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
	return r.loadFromAPKWithCPU(libName, nil)
}

// currentNativeCPU returns the CPU of the native trap currently executing on this goroutine, if any.
func (r *Runtime) currentNativeCPU() *arm64.CPU {
	gid := curGoID()
	r.curCPUMu.Lock()
	c := r.curCPUByGid[gid]
	r.curCPUMu.Unlock()
	return c
}

func (r *Runtime) loadFromAPKWithCPU(libName string, cpu *arm64.CPU) error {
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
	return r.loadLibraryWithCPU(libName, data, cpu)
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
	ts.stackBase = stackBase
	ts.stackSize = stackSize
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
