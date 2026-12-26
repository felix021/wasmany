package elfjni

import (
	"encoding/binary"
	"errors"
	"os"
	"time"

	"github.com/felix021/wasmany/pkg/android/rt"
	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

// Java can create direct buffers before loading ELF code. Reserve a range
// between the native stack/TLS mappings and the native mmap arena for buffers
// and ART cookies that predate the native runtime.
const (
	javaMemoryBase    uint64 = 0x320000000
	javaMemoryPage           = 64 << 10
	maxJavaSlab              = 8 << 20
	maxJavaAllocation        = 256 << 20 // Match the native heap allocation limit.
)

var errRuntimeClosed = errors.New("Android native runtime closed")

type javaMemoryRegion struct {
	addr uint64
	data []byte
	used int
}

// New creates an initialized native runtime for callers that need immediate
// access to the ARM64 CPU or memory.
func New(v *vm.VM, env *rt.Env) *Runtime {
	r := NewLazy(v, env)
	_ = r.ensureNative()
	return r
}

// NewLazy connects Java's native hooks without allocating ARM64 memory, stack,
// CPU or JNI tables. The first ELF load initializes the machine.
func NewLazy(v *vm.VM, env *rt.Env) *Runtime {
	r := &Runtime{
		VM:            v,
		Env:           env,
		ready:         make(chan struct{}),
		nextJavaAddr:  javaMemoryBase,
		nextFD:        10,
		fds:           make(map[int32]*VFSFile),
		bootMonoStart: time.Now(),
		ioNotify:      make(chan struct{}),
		closedCh:      make(chan struct{}),
		mainGID:       curGoID(),
	}
	r.fds[0] = &VFSFile{Path: "/dev/stdin", Kind: "devnull"}
	r.fds[1] = &VFSFile{Path: "/dev/stdout", Kind: "stdout"}
	r.fds[2] = &VFSFile{Path: "/dev/stderr", Kind: "stderr"}
	if env != nil {
		env.OpenNativeFD = r.OpenVFSFile
		env.CloseNativeFD = r.CloseFD
		env.AllocGuestMem = r.allocJavaMemory
		env.AllocArtDexFile = r.allocArtDexFile
		env.OnBootNativeActivity = r.BootNativeActivity
		env.NativeVSyncHook = r.onNativeVSync
		env.NativeTouchHook = r.pushNativeTouch
		env.NativeKeyHook = r.pushNativeKey
		env.NativeKeyWithMetaHook = r.pushNativeKeyWithMeta
	}
	return r
}

// Ready is closed once the ARM64 machine is available.
func (r *Runtime) Ready() <-chan struct{} { return r.ready }

// Initialized reports whether the machine has been constructed.
func (r *Runtime) Initialized() bool {
	select {
	case <-r.ready:
		return true
	default:
		return false
	}
}

func (r *Runtime) isClosed() bool {
	select {
	case <-r.closedCh:
		return true
	default:
		return false
	}
}

func (r *Runtime) ensureNative() error {
	if r.Initialized() && !r.isClosed() {
		return nil
	}
	r.initMu.Lock()
	if r.isClosed() {
		r.initMu.Unlock()
		return errRuntimeClosed
	}
	if r.Initialized() {
		r.initMu.Unlock()
		return nil
	}
	m := mem.New()
	if os.Getenv("WASMANY_NO_REUSE") != "" {
		m.SetNoReuse(true)
	}
	for _, region := range r.javaRegions {
		m.Map(region.addr, region.data[:region.used], "java")
	}
	r.javaRegions = nil
	r.Mem = m
	r.nextLoadBase = mem.ImageBase
	r.LoadedLibs = make(map[string]*LoadedELF)
	r.ExportSyms = make(map[string]uint64)
	r.loadingLibs = make(map[string]*libLoadState)
	r.nextTrapAddr = mem.ImportBase
	r.traps = make(map[uint64]TrapFunc)
	r.trapNames = make(map[uint64]string)
	r.symTramp = make(map[string]uint64)
	r.hostSyms = make(map[string]uint64)
	r.unimplLogged = make(map[string]bool)
	r.TraceTraps = r.TraceTraps || os.Getenv("WASMANY_TRACE_TRAPS") != ""
	r.sigActions = make(map[int]sigActionEntry)
	r.nextTid = 2000
	r.threads = make(map[uint64]*threadState)
	r.nextPthKey = 1
	r.pthOnce = make(map[uint64]chan struct{})
	r.futexWaiters = make(map[uint64][]chan struct{})
	r.looperFds = make(map[int32]looperWatch)
	r.looperWake = make(map[uint64]chan struct{})
	r.dnsHostIP = make(map[string]uint32)
	r.dnsIPHost = make(map[uint32]string)
	r.nextDynIP = 0xc6120001 // 198.18.0.1/15 synthetic DNS range
	r.nextEphPort = 49152
	r.nextHandle = 0x1000
	r.handles = make(map[uint64]*vm.Object)
	r.objToGlobal = make(map[*vm.Object]uint64)
	r.nextMid = 0x20000
	r.methodIDs = make(map[uint64]*vm.Method)
	r.methodKeyToID = make(map[string]uint64)
	r.nextFid = 0x40000
	r.fieldIDs = make(map[uint64]*jniFieldRef)
	r.fieldKeyToID = make(map[string]uint64)
	r.registeredNat = make(map[string]uint64)
	r.pendingExc = make(map[uint64]*vm.Object)
	r.jniFuncs = make(map[uint64]TrapFunc)
	r.jniFuncNames = make(map[uint64]string)
	r.dbgTrace = os.Getenv("WASMANY_DBG_TRACE") != ""
	r.curCPUByGid = make(map[int64]*arm64.CPU)

	r.CPU = arm64.New(m, r.onTrap)
	r.CPU.OnSVC = r.handleLinuxSVC
	r.CPU.OnFault = r.handleFault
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

	r.initBionic()
	r.initZlibAndExtraBionic()
	r.initJNI()
	r.initGraphicsAndGameNDK()
	r.mountSystemELFs()
	close(r.ready)
	r.initMu.Unlock()
	r.log("[arm64] Initialized native runtime")
	return nil
}

func (r *Runtime) allocJavaMemory(size int) (uint64, []byte) {
	r.initMu.Lock()
	defer r.initMu.Unlock()
	return r.allocJavaMemoryLocked(size)
}

func (r *Runtime) allocJavaMemoryLocked(size int) (uint64, []byte) {
	if size <= 0 || size > maxJavaAllocation || r.isClosed() {
		return 0, nil
	}
	if r.Mem != nil {
		ptr := r.Mem.Calloc(1, uint64(size))
		data, ok := r.Mem.Slice(ptr, uint64(size))
		if ptr == 0 || !ok {
			return 0, nil
		}
		return ptr, data
	}
	// Pack small allocations into a few stable backing regions. Growing a
	// slice would copy it and invalidate Java's existing views, so append a
	// new slab when the current one is full.
	aligned := (size + 15) &^ 15
	var region *javaMemoryRegion
	if last := len(r.javaRegions) - 1; last >= 0 {
		region = &r.javaRegions[last]
	}
	if region == nil || len(region.data)-region.used < aligned {
		capacity := (aligned + javaMemoryPage - 1) &^ (javaMemoryPage - 1)
		if region != nil && len(region.data) <= maxJavaSlab {
			capacity = max(capacity, min(2*len(region.data), maxJavaSlab))
		}
		addr := r.nextJavaAddr
		available := mem.LargeBase - addr
		if uint64(aligned) > available {
			return 0, nil
		}
		capacity = int(min(uint64(capacity), available))
		r.nextJavaAddr += uint64(capacity)
		r.javaRegions = append(r.javaRegions, javaMemoryRegion{addr: addr, data: make([]byte, capacity)})
		region = &r.javaRegions[len(r.javaRegions)-1]
	}
	start := region.used
	region.used += aligned
	end := start + size
	return region.addr + uint64(start), region.data[start:end:end]
}

func (r *Runtime) allocArtDexFile(dexAddr, dexSize uint64) uint64 {
	r.initMu.Lock()
	defer r.initMu.Unlock()
	ptr, data := r.allocJavaMemoryLocked(256)
	if ptr == 0 {
		return 0
	}
	// Standard AOSP Android 10–14 arm64 art::DexFile layout.
	put := func(offset int, value uint64) {
		binary.LittleEndian.PutUint64(data[offset:], value)
	}
	put(0x00, 0x7f80248000) // vtable
	put(0x08, dexAddr)      // begin_
	put(0x10, dexSize)      // size_
	put(0x18, dexAddr)      // data_begin_
	put(0x20, dexSize)      // data_size_
	data[0x28] = 11 << 1    // libc++ short string length
	copy(data[0x29:], "[anonymous]")
	put(0x88, ptr+0xc0) // non-null DexFileContainer*
	if dexAddr != 0 && dexSize >= 112 {
		if header := r.dexHeaderLocked(dexAddr); header != nil {
			copy(data[0x40:0x44], header[0x08:0x0c]) // location_checksum_
			put(0x48, dexAddr)                       // header_
			for i, off := range [...]int{0x3c, 0x44, 0x54, 0x5c, 0x4c, 0x64} {
				if section := uint64(binary.LittleEndian.Uint32(header[off:])); section > 0 && section < dexSize {
					put(0x50+i*8, dexAddr+section)
				}
			}
		}
	}
	r.artDexMu.Lock()
	r.artDexFiles = append(r.artDexFiles, &artDexFileEntry{ptr: ptr, lastBegin: dexAddr, lastSize: dexSize})
	r.artDexMu.Unlock()
	return ptr
}

func (r *Runtime) dexHeaderLocked(addr uint64) []byte {
	const size = 112
	if r.Mem != nil {
		header, _ := r.Mem.Slice(addr, size)
		return header
	}
	for i := len(r.javaRegions) - 1; i >= 0; i-- {
		region := r.javaRegions[i]
		if addr >= region.addr {
			offset := addr - region.addr
			if region.used >= size && offset <= uint64(region.used-size) {
				return region.data[offset : offset+size]
			}
			break
		}
	}
	return nil
}
