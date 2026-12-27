package frameworks

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	crand "crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/binary"
	"hash"
	"hash/crc32"
	"io"
	"math"
	"math/rand"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/felix021/wasmany/internal/arm64math"
	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func (e *Env) RegisterLibSystem() {
	rt := e.RT
	e.errnoAddr = rt.AllocDataSymbol("___errno_val", 16)

	// Data symbols
	e.MainQueueAddr = rt.AllocDataSymbol("__dispatch_main_q", 64)
	rt.AllocDataSymbol("__dispatch_queue_attr_concurrent", 64)
	rt.AllocDataSymbol("__dispatch_source_type_read", 64)
	rt.AllocDataSymbol("__dispatch_source_type_write", 64)
	rt.AllocDataSymbol("__dispatch_source_type_timer", 64)
	rt.AllocDataSymbol("_in6addr_any", 16)
	loopback := rt.AllocDataSymbol("_in6addr_loopback", 16)
	rt.Mem.Write8(loopback+15, 1)
	machTask := rt.AllocDataSymbol("_mach_task_self_", 8)
	rt.Mem.Write32(machTask, 1)
	swiftIsaMask := rt.AllocDataSymbol("_swift_isaMask", 8)
	rt.Mem.Write64(swiftIsaMask, 0x0000ffffffffffff)

	// Memory allocation & C++ new/delete
	rt.RegisterSymbol("_malloc", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.Mem.Malloc(rt.CPU.X[0])
	})
	rt.RegisterSymbol("__Znwm", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.Mem.Malloc(rt.CPU.X[0])
	})
	rt.RegisterSymbol("_calloc", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.Mem.Calloc(rt.CPU.X[0], rt.CPU.X[1])
	})
	rt.RegisterSymbol("_realloc", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.Mem.Realloc(rt.CPU.X[0], rt.CPU.X[1])
	})
	rt.RegisterSymbol("_free", func(rt *objc.Runtime) {
		rt.Mem.Free(rt.CPU.X[0])
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("__ZdlPv", func(rt *objc.Runtime) {
		rt.Mem.Free(rt.CPU.X[0])
		rt.CPU.X[0] = 0
	})
	e.registerMallocZone()

	// Memory copy/set/cmp
	rt.RegisterLeaf("_memcpy", mem.LeafMemmove, func(rt *objc.Runtime) {
		dst, src, n := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		if n > 0 {
			if b := rt.Mem.ReadBytes(src, n); b != nil {
				rt.Mem.WriteBytes(dst, b)
			}
		}
		rt.CPU.X[0] = dst
	})
	rt.RegisterLeaf("_memmove", mem.LeafMemmove, func(rt *objc.Runtime) {
		dst, src, n := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		if n > 0 {
			if b := rt.Mem.ReadBytes(src, n); b != nil {
				rt.Mem.WriteBytes(dst, b)
			}
		}
		rt.CPU.X[0] = dst
	})
	rt.RegisterLeaf("_memset", mem.LeafMemset, func(rt *objc.Runtime) {
		dst, ch, n := rt.CPU.X[0], byte(rt.CPU.X[1]), rt.CPU.X[2]
		if sl, ok := rt.Mem.Slice(dst, n); ok {
			for i := range sl {
				sl[i] = ch
			}
		}
		rt.CPU.X[0] = dst
	})
	rt.RegisterLeaf("_bzero", mem.LeafBzero, func(rt *objc.Runtime) {
		dst, n := rt.CPU.X[0], rt.CPU.X[1]
		if sl, ok := rt.Mem.Slice(dst, n); ok {
			clear(sl)
		}
	})
	rt.RegisterLeaf("_memcmp", mem.LeafMemcmp, func(rt *objc.Runtime) {
		a, b, n := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		ba := rt.Mem.ReadBytes(a, n)
		bb := rt.Mem.ReadBytes(b, n)
		rt.CPU.X[0] = uint64(int64(bytes.Compare(ba, bb)))
	})

	// C Strings
	rt.RegisterSymbol("_strdup", func(rt *objc.Runtime) {
		if src := rt.CPU.X[0]; src != 0 {
			rt.CPU.X[0] = rt.Mem.DupCString(rt.Mem.ReadCString(src))
		}
	})
	rt.RegisterSymbol("_strndup", func(rt *objc.Runtime) {
		if src := rt.CPU.X[0]; src != 0 {
			rt.CPU.X[0] = rt.Mem.DupCString(rt.Mem.ReadCStringN(src, rt.CPU.X[1]))
		}
	})
	e.registerCStringSearch()
	strlcpyFn := func(rt *objc.Runtime) {
		dst, src, size := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		s := rt.Mem.ReadCString(src)
		if size > 0 {
			n := uint64(len(s))
			if n >= size {
				n = size - 1
			}
			rt.Mem.WriteBytes(dst, append([]byte(s[:n]), 0))
		}
		rt.CPU.X[0] = uint64(len(s))
	}
	rt.RegisterSymbol("_strlcpy", strlcpyFn)
	rt.RegisterSymbol("___strlcpy_chk", strlcpyFn)
	rt.RegisterSymbol("_snprintf", func(rt *objc.Runtime) {
		dst, size, fmtPtr := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		fmtStr := rt.Mem.ReadCString(fmtPtr)
		out := rt.FormatObjCString(fmtStr, rt.CPU.SP)
		if size > 0 {
			n := uint64(len(out))
			if n >= size {
				n = size - 1
			}
			rt.Mem.WriteBytes(dst, append([]byte(out[:n]), 0))
		}
		rt.CPU.X[0] = uint64(len(out))
	})
	rt.RegisterSymbol("_strtol", func(rt *objc.Runtime) {
		s := strings.TrimSpace(rt.Mem.ReadCString(rt.CPU.X[0]))
		endPtr := rt.CPU.X[1]
		base := int(rt.CPU.X[2])
		v, _ := strconv.ParseInt(s, base, 64)
		if endPtr != 0 {
			rt.Mem.Write64(endPtr, rt.CPU.X[0]+uint64(len(s)))
		}
		rt.CPU.X[0] = uint64(v)
	})
	rt.RegisterSymbol("_strtoul", func(rt *objc.Runtime) {
		s := strings.TrimSpace(rt.Mem.ReadCString(rt.CPU.X[0]))
		endPtr := rt.CPU.X[1]
		base := int(rt.CPU.X[2])
		v, _ := strconv.ParseUint(s, base, 64)
		if endPtr != 0 {
			rt.Mem.Write64(endPtr, rt.CPU.X[0]+uint64(len(s)))
		}
		rt.CPU.X[0] = v
	})
	rt.RegisterSymbol("_sscanf", func(rt *objc.Runtime) {
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_strerror", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.Mem.AllocCString("ok")
	})

	// Math & Random & Time
	rt.AllocDataSymbol("_kSecRandomDefault", 8)
	fillCryptoRandom := func(dstPtr, n uint64) bool {
		if n == 0 {
			return true
		}
		if dstPtr == 0 || n > 64<<20 {
			return false
		}
		tmp := make([]byte, n)
		_, _ = crand.Read(tmp)
		return rt.Mem.WriteBytes(dstPtr, tmp)
	}
	rt.RegisterSymbol("_arc4random", func(rt *objc.Runtime) {
		var b [4]byte
		if _, err := crand.Read(b[:]); err == nil {
			rt.CPU.X[0] = uint64(binary.LittleEndian.Uint32(b[:]))
			return
		}
		rt.CPU.X[0] = uint64(rand.Uint32())
	})
	rt.RegisterSymbol("_arc4random_buf", func(rt *objc.Runtime) {
		_ = fillCryptoRandom(rt.CPU.X[0], rt.CPU.X[1])
	})
	rt.RegisterSymbol("_arc4random_uniform", func(rt *objc.Runtime) {
		bound := uint32(rt.CPU.X[0])
		if bound <= 1 {
			rt.CPU.X[0] = 0
			return
		}
		var b [4]byte
		if _, err := crand.Read(b[:]); err == nil {
			rt.CPU.X[0] = uint64(binary.LittleEndian.Uint32(b[:]) % bound)
			return
		}
		rt.CPU.X[0] = uint64(rand.Intn(int(bound)))
	})
	rt.RegisterSymbol("_getentropy", func(rt *objc.Runtime) {
		bufPtr, length := rt.CPU.X[0], rt.CPU.X[1]
		if length > 256 {
			e.setDarwinErrno(darwinEIO)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if !fillCryptoRandom(bufPtr, length) {
			e.setDarwinErrno(darwinEFAULT)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_SecRandomCopyBytes", func(rt *objc.Runtime) {
		count, bytesPtr := rt.CPU.X[1], rt.CPU.X[2]
		if !fillCryptoRandom(bytesPtr, count) {
			rt.CPU.X[0] = uint64(^uint64(49)) // errSecParam (-50)
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_rand", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(rand.Int31())
	})
	rt.RegisterSymbol("_srand", func(rt *objc.Runtime) {})
	rt.RegisterSymbol("_time", func(rt *objc.Runtime) {
		t := uint64(time.Now().Unix())
		if rt.CPU.X[0] != 0 {
			rt.Mem.Write64(rt.CPU.X[0], t)
		}
		rt.CPU.X[0] = t
	})
	rt.RegisterSymbol("_gettimeofday", func(rt *objc.Runtime) {
		if tv := rt.CPU.X[0]; tv != 0 {
			now := time.Now()
			rt.Mem.Write64(tv, uint64(now.Unix()))
			rt.Mem.Write32(tv+8, uint32(now.Nanosecond()/1000))
		}
		if tz := rt.CPU.X[1]; tz != 0 {
			rt.Mem.Write64(tz, 0) // Virtual timezone is UTC.
		}
		rt.CPU.X[0] = 0
	})
	machBoot := time.Now()
	var machMu sync.Mutex
	var lastMachNs uint64 = 1_000_000_000
	nextMachJitter := func(prev uint64) uint64 {
		z := prev + 0x9E3779B97F4A7C15
		z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
		z = (z ^ (z >> 27)) * 0x94D049BB133111EB
		z = z ^ (z >> 31)
		return prev + 17 + (z & 0x3FF)
	}
	machNowNs := func() uint64 {
		ns := time.Since(machBoot).Nanoseconds()
		if ns < 0 {
			ns = 0
		}
		realMono := uint64(ns) + 1_000_000_000
		machMu.Lock()
		jittered := nextMachJitter(lastMachNs)
		if realMono > jittered {
			lastMachNs = realMono
		} else {
			lastMachNs = jittered
		}
		out := lastMachNs
		machMu.Unlock()
		return out
	}
	rt.RegisterSymbol("_clock_gettime", func(rt *objc.Runtime) {
		clkID := uint32(rt.CPU.X[0])
		tp := rt.CPU.X[1]
		if tp != 0 {
			if clkID == 0 { // CLOCK_REALTIME
				now := time.Now()
				rt.Mem.Write64(tp, uint64(now.Unix()))
				rt.Mem.Write64(tp+8, uint64(now.Nanosecond()))
			} else {
				ns := machNowNs()
				rt.Mem.Write64(tp, ns/1_000_000_000)
				rt.Mem.Write64(tp+8, ns%1_000_000_000)
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_clock_gettime_nsec_np", func(rt *objc.Runtime) {
		if uint32(rt.CPU.X[0]) == 0 { // CLOCK_REALTIME
			rt.CPU.X[0] = uint64(time.Now().UnixNano())
			return
		}
		rt.CPU.X[0] = machNowNs()
	})
	rt.RegisterSymbol("_mach_timebase_info", func(rt *objc.Runtime) {
		if infoPtr := rt.CPU.X[0]; infoPtr != 0 {
			rt.Mem.Write32(infoPtr+0, 1) // numer = 1
			rt.Mem.Write32(infoPtr+4, 1) // denom = 1
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_mach_absolute_time", func(rt *objc.Runtime) {
		rt.CPU.X[0] = machNowNs()
	})
	rt.RegisterSymbol("_mach_continuous_time", func(rt *objc.Runtime) {
		rt.CPU.X[0] = machNowNs()
	})
	arm64math.Register(func(name string, fn func(*arm64.CPU)) {
		rt.RegisterSymbol("_"+name, func(rt *objc.Runtime) { fn(rt.CPU) })
	}, math.MinInt32, math.MinInt32)
	arm64math.RegisterFenv(func(name string, fn func(*arm64.CPU)) {
		rt.RegisterSymbol("_"+name, func(rt *objc.Runtime) { fn(rt.CPU) })
	}, arm64math.DarwinFenv)
	rt.AllocDataSymbol("__FE_DFL_ENV", 16)
	rt.Mem.Write64(rt.AllocDataSymbol("__FE_DFL_DISABLE_DENORMS_ENV", 16)+8, 1<<24) // FPCR.FZ
	rt.RegisterSymbol("___sincos_stret", func(rt *objc.Runtime) {
		s, c := math.Sincos(rt.CPU.GetD(0))
		rt.CPU.SetD(0, s)
		rt.CPU.SetD(1, c)
	})
	rt.RegisterSymbol("___sincosf_stret", func(rt *objc.Runtime) {
		s, c := math.Sincos(float64(rt.CPU.GetS(0)))
		rt.CPU.SetS(0, float32(s))
		rt.CPU.SetS(1, float32(c))
	})
	rt.RegisterSymbol("_sleep", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_usleep", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_nanosleep", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })

	// Error / Lock / Thread / Atomic
	rt.RegisterSymbol("___error", func(rt *objc.Runtime) {
		rt.CPU.X[0] = e.errnoAddr
	})
	rt.RegisterSymbol("_OSAtomicIncrement32", func(rt *objc.Runtime) {
		p := rt.CPU.X[0]
		v := int32(rt.Mem.Read32(p)) + 1
		rt.Mem.Write32(p, uint32(v))
		rt.CPU.X[0] = uint64(uint32(v))
	})
	for _, lockSym := range []string{
		"_os_unfair_lock_lock", "_os_unfair_lock_unlock",
		"_pthread_mutex_init", "_pthread_mutex_destroy",
		"_pthread_mutex_lock", "_pthread_mutex_trylock", "_pthread_mutex_unlock",
		"_pthread_mutexattr_init", "_pthread_mutexattr_settype", "_pthread_mutexattr_destroy",
		"_pthread_condattr_init", "_pthread_condattr_destroy",
		"_pthread_rwlock_init", "_pthread_rwlock_rdlock", "_pthread_rwlock_wrlock",
		"_pthread_rwlock_tryrdlock", "_pthread_rwlock_trywrlock",
		"_pthread_rwlock_unlock", "_pthread_rwlock_destroy",
		"_sigaction", "_signal", "_perror", "_voucher_adopt",
	} {
		rt.RegisterSymbol(lockSym, func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	}
	currentTID := uint64(1)
	threadID := func() uint64 {
		if rt.IsMainExecution() {
			return 1
		}
		if currentTID != 1 {
			return currentTID
		}
		return 2 // the cooperative dispatch worker
	}
	rt.RegisterSymbol("_pthread_threadid_np", func(rt *objc.Runtime) {
		tid, out := rt.CPU.X[0], rt.CPU.X[1]
		if tid == 0 {
			tid = threadID()
		}
		if out != 0 {
			rt.Mem.Write64(out, tid)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_pthread_main_np", func(rt *objc.Runtime) { rt.CPU.X[0] = boolInt(rt.IsMainExecution()) })
	threadTLS := map[uint64]map[uint64]uint64{1: e.tlsMap}
	getThreadTLS := func(tid uint64) map[uint64]uint64 {
		m := threadTLS[tid]
		if m == nil {
			m = map[uint64]uint64{}
			threadTLS[tid] = m
		}
		return m
	}
	rt.RegisterSymbol("_pthread_self", func(rt *objc.Runtime) {
		rt.CPU.X[0] = threadID()
	})
	rt.RegisterSymbol("_pthread_getspecific", func(rt *objc.Runtime) {
		rt.CPU.X[0] = getThreadTLS(threadID())[rt.CPU.X[0]]
	})
	rt.RegisterSymbol("_pthread_setspecific", func(rt *objc.Runtime) {
		getThreadTLS(threadID())[rt.CPU.X[0]] = rt.CPU.X[1]
		rt.CPU.X[0] = 0
	})
	for _, sym := range []string{"_pthread_attr_init", "_pthread_attr_destroy", "_pthread_attr_setdetachstate", "_pthread_attr_setstacksize"} {
		rt.RegisterSymbol(sym, func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	}
	type darwinThread struct {
		tid            uint64
		fn             uint64
		arg            uint64
		started        bool
		done           bool
		inFlight       bool
		parked         bool
		parkCond       uint64 // 0=runnable, 1=kqueue, >1=pthread_cond_t/semaphore addr
		parkedAtSteps  uint64
		hasParkedSteps bool
		retryPC        uint64
		ret            uint64
		savedCPU       arm64.CPU
	}
	const threadStopPC uint64 = 0x7FFF_00008
	var threadMu sync.Mutex
	threads := map[uint64]*darwinThread{}
	var threadOrder []*darwinThread
	nextTID := uint64(0x2001)
	var activeWorker *darwinThread
	var wakeThreadsForCond func(cond uint64, all bool)

	stepDarwinThread := func(th *darwinThread, budget uint64) {
		if th == nil || th.inFlight || th.fn == 0 || activeWorker != nil {
			return
		}
		threadMu.Lock()
		if th.done || th.parked {
			threadMu.Unlock()
			return
		}
		threadMu.Unlock()
		th.inFlight = true
		defer func() { th.inFlight = false }()
		if !th.started {
			const stackSize = 256 * 1024
			stackBase := rt.Mem.AllocThreadStack(stackSize)
			th.savedCPU = *rt.CPU
			th.savedCPU.ResetCppContext()
			th.savedCPU.X = [31]uint64{}
			th.savedCPU.V = [32][2]uint64{}
			th.savedCPU.SP = (stackBase + stackSize - 64) &^ 15
			th.savedCPU.PC = th.fn
			th.savedCPU.X[0] = th.arg
			th.savedCPU.X[30] = threadStopPC
			th.savedCPU.ThreadID = th.tid
			th.savedCPU.Steps = 0
			th.savedCPU.CallDepth = 0
			th.started = true
		}
		savedCaller := *rt.CPU
		prevTID := currentTID
		*rt.CPU = th.savedCPU
		rt.CPU.MaxSteps = rt.CPU.Steps + budget
		stepsBefore := rt.CPU.Steps
		activeWorker = th
		currentTID = th.tid
		th.hasParkedSteps = false

		justFinished := false
		rt.RunDispatchCallback(false, func() {
			if err := rt.CPU.RunUntil(threadStopPC); err != nil && !strings.Contains(err.Error(), "step limit") {
				rt.Log("[pthread] tid=%d stopped with err: %v", th.tid, err)
				threadMu.Lock()
				th.done = true
				threadMu.Unlock()
				justFinished = true
			}
		})

		if th.hasParkedSteps {
			rt.CPU.Steps = th.parkedAtSteps
			th.hasParkedSteps = false
		}
		deltaSteps := rt.CPU.Steps - stepsBefore
		if th.retryPC != 0 {
			th.savedCPU = *rt.CPU
			th.savedCPU.PC = th.retryPC
			th.retryPC = 0
		} else if rt.CPU.PC == threadStopPC {
			threadMu.Lock()
			th.done = true
			threadMu.Unlock()
			th.ret = rt.CPU.X[0]
			justFinished = true
		} else {
			th.savedCPU = *rt.CPU
		}
		if justFinished && wakeThreadsForCond != nil {
			wakeThreadsForCond(th.tid, true)
		}
		*rt.CPU = savedCaller
		rt.CPU.Steps += deltaSteps
		currentTID = prevTID
		activeWorker = nil
	}
	e.ParkCurrentWorker = func(cond uint64) {
		if activeWorker != nil {
			threadMu.Lock()
			activeWorker.parked = true
			activeWorker.parkCond = cond
			threadMu.Unlock()
			activeWorker.parkedAtSteps = rt.CPU.Steps
			activeWorker.hasParkedSteps = true
			rt.CPU.Steps = rt.CPU.MaxSteps + 1
		}
	}
	wakeThreadsForCond = func(cond uint64, all bool) {
		threadMu.Lock()
		defer threadMu.Unlock()
		for _, th := range threadOrder {
			if th.done || !th.parked {
				continue
			}
			if cond == 0 || th.parkCond == cond {
				th.parked = false
				th.parkCond = 0
				if !all {
					return
				}
			}
		}
	}
	e.WakeWorkers = wakeThreadsForCond
	e.PumpThreads = func(maxRounds int) bool {
		worked := false
		if activeWorker != nil {
			return false
		}
		for round := 0; round < maxRounds; round++ {
			ran := false
			threadMu.Lock()
			snapshot := append([]*darwinThread(nil), threadOrder...)
			threadMu.Unlock()
			for _, th := range snapshot {
				threadMu.Lock()
				if th.done {
					threadMu.Unlock()
					continue
				}
				if th.parked && round == 0 {
					// Never spuriously wake a thread waiting in pthread_join on a still-running thread;
					// only condvar/kevent waiters (or joiners whose target already finished) wake on pump.
					if joined := threads[th.parkCond]; joined == nil || joined.done {
						th.parked = false
						th.parkCond = 0
					}
				}
				parked := th.parked
				threadMu.Unlock()
				if parked {
					continue
				}
				stepDarwinThread(th, 2_000_000)
				ran = true
			}
			if rt.DrainQueues(200) > 0 || ran {
				worked = true
			}
			if !ran {
				break
			}
		}
		return worked
	}
	rt.RegisterSymbol("_pthread_create", func(rt *objc.Runtime) {
		e.navigationMemory.opaque = true // worker arguments and saved registers outlive this call
		tidPtr, startFn, arg := rt.CPU.X[0], rt.CPU.X[2], rt.CPU.X[3]
		threadMu.Lock()
		tid := nextTID
		nextTID++
		th := &darwinThread{tid: tid, fn: startFn, arg: arg}
		threads[tid] = th
		threadOrder = append(threadOrder, th)
		threadMu.Unlock()
		if tidPtr != 0 {
			rt.Mem.Write64(tidPtr, tid)
		}
		if startFn != 0 {
			rt.AsyncQueue = append(rt.AsyncQueue, objc.DispatchTask{Fn: func() {
				stepDarwinThread(th, 2_000_000)
			}})
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_pthread_join", func(rt *objc.Runtime) {
		tid, retPtr := rt.CPU.X[0], rt.CPU.X[1]
		threadMu.Lock()
		th := threads[tid]
		threadMu.Unlock()
		if th == nil {
			rt.CPU.X[0] = 3 // ESRCH
			return
		}
		if activeWorker == th {
			rt.CPU.X[0] = 11 // EDEADLK
			return
		}
		threadMu.Lock()
		done := th.done
		threadMu.Unlock()
		if done {
			if retPtr != 0 {
				rt.Mem.Write64(retPtr, th.ret)
			}
			rt.CPU.X[0] = 0
			return
		}
		if activeWorker != nil {
			if rt.CPU.CallDepth == 0 {
				if rt.CPU.PC >= mem.ImportBase {
					activeWorker.retryPC = rt.CPU.PC
				}
				e.ParkCurrentWorker(tid)
				return
			}
			// Nested synchronous rt.CPU.Call inside a worker: pump target and siblings cooperatively.
			curWorker := activeWorker
			savedNestedCPU := *rt.CPU
			savedTID := currentTID
			activeWorker = nil
			for i := 0; i < 256; i++ {
				threadMu.Lock()
				if th.done {
					threadMu.Unlock()
					break
				}
				parked := th.parked
				snapshot := append([]*darwinThread(nil), threadOrder...)
				threadMu.Unlock()
				prevProg := th.savedCPU.ProgressSteps()
				if !parked {
					stepDarwinThread(th, 4_000_000)
				}
				threadMu.Lock()
				nowDone := th.done
				threadMu.Unlock()
				if nowDone {
					break
				}
				ranOther := false
				for _, sib := range snapshot {
					if sib == nil || sib == curWorker || sib == th {
						continue
					}
					threadMu.Lock()
					sibSkip := sib.done || sib.inFlight || sib.parked
					threadMu.Unlock()
					if !sibSkip {
						stepDarwinThread(sib, 2_000_000)
						ranOther = true
					}
				}
				drained := rt.DrainQueues(64) > 0
				if th.savedCPU.ProgressSteps() == prevProg && !ranOther && !drained {
					break
				}
			}
			steps := rt.CPU.Steps
			*rt.CPU = savedNestedCPU
			rt.CPU.Steps = steps
			currentTID = savedTID
			activeWorker = curWorker
		} else {
			for i := 0; i < 256; i++ {
				threadMu.Lock()
				if th.done {
					threadMu.Unlock()
					break
				}
				parked := th.parked
				threadMu.Unlock()
				prevProg := th.savedCPU.ProgressSteps()
				if !parked {
					stepDarwinThread(th, 4_000_000)
				}
				threadMu.Lock()
				nowDone := th.done
				threadMu.Unlock()
				if nowDone {
					break
				}
				ranOther := e.PumpThreads != nil && e.PumpThreads(1)
				drained := rt.DrainQueues(64) > 0
				if th.savedCPU.ProgressSteps() == prevProg && !ranOther && !drained {
					break
				}
			}
		}
		threadMu.Lock()
		finalDone := th.done
		retVal := th.ret
		threadMu.Unlock()
		if !finalDone {
			rt.CPU.X[0] = 11 // EDEADLK
			return
		}
		if retPtr != 0 {
			rt.Mem.Write64(retPtr, retVal)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_pthread_exit", func(rt *objc.Runtime) {
		if activeWorker != nil {
			activeWorker.ret = rt.CPU.X[0]
			threadMu.Lock()
			activeWorker.done = true
			threadMu.Unlock()
			wakeThreadsForCond(activeWorker.tid, true)
			rt.CPU.X[30] = threadStopPC
			if rt.CPU.MaxSteps > 0 {
				activeWorker.parkedAtSteps = rt.CPU.Steps
				activeWorker.hasParkedSteps = true
				rt.CPU.Steps = rt.CPU.MaxSteps + 1
			}
		} else {
			rt.CPU.X[30] = 0x7FFF_00000
		}
	})
	rt.RegisterSymbol("_pthread_detach", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_pthread_setname_np", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("__tlv_atexit", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })

	// Cooperative preemptible _pthread_once / _dispatch_once / _dispatch_once_f:
	// Runs multi-million-step initializers (such as AWS-LC bcm_cpucap_init + jitterentropy
	// health self-tests) directly inside the active worker's RunUntil loop across multiple
	// 2M-step cooperative time slices without nested CPU.Call step-budget truncation, while
	// parking concurrent threads waiting on the same once predicate until completion.
	type darwinOnceFrame struct {
		oncePtr        uint64
		savedLR        uint64
		isDispatchOnce bool
	}
	type darwinOnceEntry struct {
		state    uint8 // 0 = uninit, 1 = inProgress, 2 = done
		ownerTID uint64
	}
	var onceMu sync.Mutex
	onceMap := map[uint64]*darwinOnceEntry{}
	onceFrames := map[uint64][]darwinOnceFrame{}
	markOnceCompletedLocked := func(ptr uint64, isDispatchOnce bool) {
		ent := onceMap[ptr]
		if ent == nil {
			ent = &darwinOnceEntry{}
			onceMap[ptr] = ent
		}
		ent.state = 2
		ent.ownerTID = 0
		if isDispatchOnce {
			rt.Mem.Write64(ptr, ^uint64(0)) // Darwin dispatch_once_t completed = ~0l
		} else if rt.Mem.Read64(ptr) == 0x30B1BCBA {
			rt.Mem.Write64(ptr+8, ^uint64(0)) // Darwin 16B PTHREAD_ONCE_INIT os_once_t slot
		}
	}
	onceDonePC := rt.HostFunction(func(rt *objc.Runtime) {
		tid := threadID()
		onceMu.Lock()
		stack := onceFrames[tid]
		if len(stack) == 0 {
			onceMu.Unlock()
			rt.CPU.X[0] = 0
			return
		}
		frm := stack[len(stack)-1]
		onceFrames[tid] = stack[:len(stack)-1]
		markOnceCompletedLocked(frm.oncePtr, frm.isDispatchOnce)
		onceMu.Unlock()
		wakeThreadsForCond(frm.oncePtr, true)
		rt.CPU.X[0] = 0
		rt.CPU.X[30] = frm.savedLR
		rt.CPU.PC = frm.savedLR
	})
	runCooperativeOnce := func(ptr uint64, targetPC uint64, hasArg bool, arg0 uint64, isDispatchOnce bool) {
		if ptr == 0 || targetPC == 0 {
			rt.CPU.X[0] = 0
			return
		}
		if isDispatchOnce && rt.Mem.Read64(ptr) == ^uint64(0) {
			rt.CPU.X[0] = 0
			return
		}
		guestReset := false
		if isDispatchOnce {
			guestReset = rt.Mem.Read64(ptr) == 0
		} else {
			// Darwin pthread_once_t: PTHREAD_ONCE_INIT has sig == 0x30B1BCBA and zero opaque[0].
			sig := rt.Mem.Read64(ptr)
			op0 := rt.Mem.Read64(ptr + 8)
			guestReset = sig == 0x30B1BCBA && op0 == 0
		}
		tid := threadID()
		onceMu.Lock()
		ent := onceMap[ptr]
		if ent == nil || (ent.state == 2 && guestReset) {
			ent = &darwinOnceEntry{}
			onceMap[ptr] = ent
		}
		switch ent.state {
		case 2:
			onceMu.Unlock()
			rt.CPU.X[0] = 0
			return
		case 1:
			owner := ent.ownerTID
			onceMu.Unlock()
			if owner == tid {
				rt.CPU.X[0] = 0
				return
			}
			if activeWorker != nil && rt.CPU.CallDepth == 0 {
				activeWorker.retryPC = rt.CPU.PC
				e.ParkCurrentWorker(ptr)
				return
			}
			// Main thread or nested CallDepth>0 waiting on a worker thread executing the once callback:
			// pump worker threads cooperatively until the initializer completes.
			for round := 0; round < 512; round++ {
				onceMu.Lock()
				done := ent.state == 2
				onceMu.Unlock()
				if done {
					break
				}
				if e.PumpThreads != nil {
					e.PumpThreads(2)
				} else {
					break
				}
			}
			rt.CPU.X[0] = 0
			return
		}
		ent.state = 1
		ent.ownerTID = tid
		trapMode := rt.CPU.PC >= mem.ImportBase && rt.CPU.CallDepth == 0
		if trapMode {
			onceFrames[tid] = append(onceFrames[tid], darwinOnceFrame{
				oncePtr:        ptr,
				savedLR:        rt.CPU.X[30],
				isDispatchOnce: isDispatchOnce,
			})
			onceMu.Unlock()
			if hasArg {
				rt.CPU.X[0] = arg0
			}
			rt.CPU.X[30] = onceDonePC
			rt.CPU.PC = targetPC
			return
		}
		onceMu.Unlock()
		// Fallback for nested CallDepth>0 or direct Go test invocations: give enough step budget
		// so heavy initializers (e.g. crypto DRBG) complete instead of truncating mid-flight.
		savedMax := rt.CPU.MaxSteps
		if savedMax > 0 && savedMax < rt.CPU.Steps+80_000_000 {
			rt.CPU.MaxSteps = rt.CPU.Steps + 80_000_000
		}
		if hasArg {
			_, _ = rt.CPU.Call(targetPC, arg0)
		} else {
			_, _ = rt.CPU.Call(targetPC)
		}
		rt.CPU.MaxSteps = savedMax
		onceMu.Lock()
		markOnceCompletedLocked(ptr, isDispatchOnce)
		onceMu.Unlock()
		wakeThreadsForCond(ptr, true)
		rt.CPU.X[0] = 0
	}
	rt.RegisterSymbol("_pthread_once", func(rt *objc.Runtime) {
		runCooperativeOnce(rt.CPU.X[0], rt.CPU.X[1], false, 0, false)
	})

	// GCD (Grand Central Dispatch)
	rt.RegisterSymbol("_dispatch_once", func(rt *objc.Runtime) {
		predPtr := rt.CPU.X[0]
		blockPtr := rt.CPU.X[1]
		if predPtr == 0 || blockPtr == 0 {
			return
		}
		invoke := rt.Mem.Read64(blockPtr + 16)
		runCooperativeOnce(predPtr, invoke, true, blockPtr, true)
	})
	rt.RegisterSymbol("_dispatch_once_f", func(rt *objc.Runtime) {
		predPtr, ctx, fn := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		runCooperativeOnce(predPtr, fn, true, ctx, true)
	})
	enqueue := func(queue uint64, task objc.DispatchTask) {
		if queue == e.MainQueueAddr {
			rt.MainQueue = append(rt.MainQueue, task)
		} else {
			rt.AsyncQueue = append(rt.AsyncQueue, task)
		}
	}
	for _, symbol := range []string{"_dispatch_sync", "_dispatch_barrier_sync"} {
		rt.RegisterSymbol(symbol, func(rt *objc.Runtime) {
			queue, block := rt.CPU.X[0], rt.CPU.X[1]
			rt.RunDispatchCallback(queue == e.MainQueueAddr, func() { rt.InvokeBlock(block) })
		})
	}
	rt.RegisterSymbol("_dispatch_async", func(rt *objc.Runtime) {
		queue, block := rt.CPU.X[0], rt.CopyBlock(rt.CPU.X[1])
		enqueue(queue, objc.DispatchTask{Block: block})
	})
	// dispatch_time values share the unified monotonic nanosecond timeline with
	// mach_absolute_time / clock_gettime(CLOCK_MONOTONIC). Zero denotes now, ~0 denotes forever.
	dispatchDue := func(when uint64) time.Time {
		if when == 0 {
			return time.Time{}
		}
		if when == ^uint64(0) {
			return machBoot.Add(time.Duration(1<<63 - 1))
		}
		cur := machNowNs()
		if when <= cur {
			return time.Now()
		}
		return time.Now().Add(time.Duration(min(when-cur, uint64(1<<63-1))))
	}
	rt.RegisterSymbol("_dispatch_after", func(rt *objc.Runtime) {
		when, queue, block := rt.CPU.X[0], rt.CPU.X[1], rt.CopyBlock(rt.CPU.X[2])
		enqueue(queue, objc.DispatchTask{Due: dispatchDue(when), Block: block})
	})
	for _, symbol := range []string{"_dispatch_sync_f", "_dispatch_barrier_sync_f"} {
		rt.RegisterSymbol(symbol, func(rt *objc.Runtime) {
			queue, ctx, fn := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
			if fn != 0 {
				rt.RunDispatchCallback(queue == e.MainQueueAddr, func() { _, _ = rt.CPU.Call(fn, ctx) })
			}
		})
	}
	for _, symbol := range []string{"_dispatch_async_f", "_dispatch_barrier_async_f"} {
		rt.RegisterSymbol(symbol, func(rt *objc.Runtime) {
			queue, ctx, fn := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
			if fn != 0 {
				enqueue(queue, objc.DispatchTask{Fn: func() { _, _ = rt.CPU.Call(fn, ctx) }})
			}
		})
	}
	rt.RegisterSymbol("_dispatch_after_f", func(rt *objc.Runtime) {
		when, queue, ctx, fn := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2], rt.CPU.X[3]
		if fn != 0 {
			enqueue(queue, objc.DispatchTask{Due: dispatchDue(when), Fn: func() { _, _ = rt.CPU.Call(fn, ctx) }})
		}
	})
	rt.RegisterSymbol("_dispatch_time", func(rt *objc.Runtime) {
		when, delta := rt.CPU.X[0], int64(rt.CPU.X[1])
		if when == ^uint64(0) {
			return
		}
		if when == 0 {
			when = machNowNs()
		}
		if delta < 0 && uint64(-delta) >= when {
			rt.CPU.X[0] = 1
			return
		}
		if delta > 0 && when > uint64(1<<63-1)-uint64(delta) {
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		rt.CPU.X[0] = when + uint64(delta)
	})
	var globalQueue uint64
	getGlobalQueue := func(rt *objc.Runtime) {
		if globalQueue == 0 {
			globalQueue = rt.AllocHostObj("OS_dispatch_queue", "global")
		}
		rt.CPU.X[0] = globalQueue
	}
	rt.RegisterSymbol("_dispatch_get_global_queue", getGlobalQueue)
	rt.RegisterSymbol("_dispatch_queue_create", func(rt *objc.Runtime) {
		label := rt.Mem.ReadCString(rt.CPU.X[0])
		rt.CPU.X[0] = rt.AllocHostObj("OS_dispatch_queue", label)
	})
	rt.RegisterSymbol("_dispatch_queue_get_label", func(rt *objc.Runtime) {
		q := rt.CPU.X[0]
		if q == e.MainQueueAddr || q == 0 {
			rt.CPU.X[0] = rt.Mem.AllocCString("com.apple.main-thread")
			return
		}
		if ho := rt.GetHostObj(q); ho != nil {
			if s, ok := ho.Data.(string); ok {
				rt.CPU.X[0] = rt.Mem.AllocCString(s)
				return
			}
		}
		rt.CPU.X[0] = rt.Mem.AllocCString("app.wasmany.queue")
	})
	rt.RegisterSymbol("_dispatch_queue_set_specific", func(rt *objc.Runtime) {})
	rt.RegisterSymbol("_dispatch_get_specific", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_dispatch_assert_queue$V2", func(rt *objc.Runtime) {})
	type dispSem struct {
		mu    sync.Mutex
		Count int64
	}
	var semMapMu sync.Mutex
	getSem := func(ptr uint64) *dispSem {
		if ptr == 0 {
			return nil
		}
		semMapMu.Lock()
		defer semMapMu.Unlock()
		ho := rt.EnsureHostObj(ptr)
		if sm, ok := ho.Data.(*dispSem); ok {
			return sm
		}
		sm := &dispSem{}
		ho.Data = sm
		return sm
	}
	rt.RegisterSymbol("_dispatch_semaphore_create", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.AllocHostObj("NSObject", &dispSem{Count: int64(rt.CPU.X[0])})
	})
	rt.RegisterSymbol("_dispatch_semaphore_signal", func(rt *objc.Runtime) {
		semPtr := rt.CPU.X[0]
		if sm := getSem(semPtr); sm != nil {
			sm.mu.Lock()
			sm.Count++
			sm.mu.Unlock()
		}
		wakeThreadsForCond(semPtr, false)
		rt.CPU.X[0] = 1
	})
	rt.RegisterSymbol("_dispatch_semaphore_wait", func(rt *objc.Runtime) {
		semPtr, timeout := rt.CPU.X[0], rt.CPU.X[1]
		sm := getSem(semPtr)
		if sm == nil {
			rt.CPU.X[0] = 0
			return
		}
		tryAcquire := func() bool {
			sm.mu.Lock()
			ok := sm.Count > 0
			if ok {
				sm.Count--
			}
			sm.mu.Unlock()
			return ok
		}
		if tryAcquire() {
			rt.CPU.X[0] = 0
			return
		}
		if timeout == 0 {
			rt.CPU.X[0] = 49
			return
		}
		expired := func() bool {
			return timeout != ^uint64(0) && time.Now().After(dispatchDue(timeout))
		}
		if expired() {
			rt.CPU.X[0] = 49
			return
		}
		hasPendingAsyncWork := func(skip *darwinThread) bool {
			if len(rt.MainQueue) > 0 || len(rt.AsyncQueue) > 0 {
				return true
			}
			if atomic.LoadInt32(&e.activeNetOps) > 0 {
				return true
			}
			for _, td := range e.Timers {
				if td != nil && td.Valid {
					return true
				}
			}
			threadMu.Lock()
			defer threadMu.Unlock()
			for _, th := range threadOrder {
				if th == nil || th.done || th == skip {
					continue
				}
				if !th.parked {
					return true
				}
			}
			return false
		}
		if activeWorker != nil {
			if rt.CPU.CallDepth == 0 {
				if rt.CPU.PC >= mem.ImportBase {
					activeWorker.retryPC = rt.CPU.PC
				}
				e.ParkCurrentWorker(semPtr)
				return
			}
			// Nested synchronous rt.CPU.Call inside a worker: do NOT overwrite retryPC or trip MaxSteps.
			// Cooperatively pump sibling threads, timers, and dispatch queues while preserving caller CPU state.
			curWorker := activeWorker
			savedNestedCPU := *rt.CPU
			savedTID := currentTID
			activeWorker = nil
			acquired := false
			for i := 0; i < 32; i++ {
				e.TickTimers()
				ranOther := false
				threadMu.Lock()
				snapshot := append([]*darwinThread(nil), threadOrder...)
				threadMu.Unlock()
				for _, th := range snapshot {
					if th == nil || th == curWorker {
						continue
					}
					threadMu.Lock()
					if th.done {
						threadMu.Unlock()
						continue
					}
					if th.parked && i == 0 {
						th.parked = false
						th.parkCond = 0
					}
					parked := th.parked
					threadMu.Unlock()
					if parked {
						continue
					}
					stepDarwinThread(th, 2_000_000)
					ranOther = true
				}
				drained := rt.DrainQueues(64) > 0
				if tryAcquire() {
					acquired = true
					break
				}
				if expired() {
					break
				}
				if !ranOther && !drained {
					if !hasPendingAsyncWork(curWorker) {
						break
					}
					time.Sleep(2 * time.Millisecond)
				}
			}
			*rt.CPU = savedNestedCPU
			currentTID = savedTID
			activeWorker = curWorker
			if acquired {
				rt.CPU.X[0] = 0
			} else {
				rt.CPU.X[0] = 49
			}
			return
		}
		if e.PumpThreads != nil {
			for i := 0; i < 64; i++ {
				e.TickTimers()
				worked := e.PumpThreads(2)
				if tryAcquire() {
					rt.CPU.X[0] = 0
					return
				}
				if expired() {
					break
				}
				if !worked {
					if !hasPendingAsyncWork(nil) {
						break
					}
					time.Sleep(2 * time.Millisecond)
				}
			}
		}
		rt.CPU.X[0] = 49
	})
	type groupNotification struct {
		queue uint64
		task  objc.DispatchTask
	}
	type dispGroup struct {
		Count    int
		Notifies []groupNotification
	}
	getGroup := func(ptr uint64) *dispGroup {
		if ptr == 0 {
			return nil
		}
		ho := rt.EnsureHostObj(ptr)
		if g, ok := ho.Data.(*dispGroup); ok {
			return g
		}
		g := &dispGroup{}
		ho.Data = g
		return g
	}
	flushGroup := func(g *dispGroup) {
		if g == nil || g.Count > 0 || len(g.Notifies) == 0 {
			return
		}
		notifies := g.Notifies
		g.Notifies = nil
		for _, notification := range notifies {
			enqueue(notification.queue, notification.task)
		}
	}
	rt.RegisterSymbol("_dispatch_group_create", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.AllocHostObj("NSObject", &dispGroup{})
	})
	rt.RegisterSymbol("_dispatch_group_enter", func(rt *objc.Runtime) {
		if g := getGroup(rt.CPU.X[0]); g != nil {
			g.Count++
		}
	})
	rt.RegisterSymbol("_dispatch_group_leave", func(rt *objc.Runtime) {
		if g := getGroup(rt.CPU.X[0]); g != nil {
			g.Count--
			if g.Count <= 0 {
				g.Count = 0
				flushGroup(g)
			}
		}
	})
	rt.RegisterSymbol("_dispatch_group_wait", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_dispatch_group_async", func(rt *objc.Runtime) {
		g := getGroup(rt.CPU.X[0])
		queue, block := rt.CPU.X[1], rt.CopyBlock(rt.CPU.X[2])
		if g != nil {
			g.Count++
		}
		enqueue(queue, objc.DispatchTask{
			Fn: func() {
				rt.InvokeBlock(block)
				if g != nil {
					g.Count--
					if g.Count <= 0 {
						g.Count = 0
						flushGroup(g)
					}
				}
			},
		})
	})
	notifyGroup := func(g *dispGroup, queue, block uint64) {
		if block == 0 {
			return
		}
		task := objc.DispatchTask{Block: block}
		if g == nil || g.Count <= 0 {
			enqueue(queue, task)
			return
		}
		g.Notifies = append(g.Notifies, groupNotification{queue, task})
	}
	rt.RegisterSymbol("_dispatch_group_notify", func(rt *objc.Runtime) {
		g := getGroup(rt.CPU.X[0])
		notifyGroup(g, rt.CPU.X[1], rt.CopyBlock(rt.CPU.X[2]))
	})
	rt.RegisterSymbol("_dispatch_source_create", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.AllocHostObj("OS_dispatch_source", "source")
	})
	for _, s := range []string{
		"_dispatch_resume", "_dispatch_suspend", "_dispatch_source_cancel",
		"_dispatch_source_set_timer", "_dispatch_source_set_event_handler",
		"_dispatch_source_set_cancel_handler", "_dispatch_source_get_data",
	} {
		rt.RegisterSymbol(s, func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	}

	// Stdio FILE* & POSIX file I/O (backed by VFS)
	rt.RegisterSymbol("_fopen", func(rt *objc.Runtime) {
		p := rt.Mem.ReadCString(rt.CPU.X[0])
		mode := rt.Mem.ReadCString(rt.CPU.X[1])
		e.mu.Lock()
		defer e.mu.Unlock()
		var buf []byte
		if strings.Contains(mode, "w") {
			buf = nil
		} else {
			b, ok := e.VFS.ReadFile(p)
			if !ok {
				if strings.Contains(mode, "a") || strings.Contains(mode, "+") {
					buf = nil
				} else {
					rt.CPU.X[0] = 0
					return
				}
			} else {
				buf = b
			}
		}
		pos := 0
		if strings.Contains(mode, "a") {
			pos = len(buf)
		}
		fd := e.nextFD
		e.nextFD += 16
		e.openFiles[fd] = &openFile{Path: p, Mode: mode, Buf: buf, Pos: pos, Dirty: strings.Contains(mode, "w")}
		rt.CPU.X[0] = fd
	})
	rt.RegisterSymbol("_fread", func(rt *objc.Runtime) {
		ptr, size, nmemb, stream := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2], rt.CPU.X[3]
		if size == 0 || nmemb == 0 {
			rt.CPU.X[0] = 0
			return
		}
		e.mu.Lock()
		f := e.openFiles[stream]
		if f == nil {
			e.mu.Unlock()
			rt.CPU.X[0] = 0
			return
		}
		avail := len(f.Buf) - f.Pos
		if avail <= 0 {
			f.EOF = true
			e.mu.Unlock()
			rt.CPU.X[0] = 0
			return
		}
		want := int(size * nmemb)
		if want > avail {
			want = avail
			f.EOF = true
		}
		items := want / int(size)
		n := items * int(size)
		chunk := append([]byte(nil), f.Buf[f.Pos:f.Pos+n]...)
		f.Pos += n
		e.mu.Unlock()
		rt.Mem.WriteBytes(ptr, chunk)
		rt.CPU.X[0] = uint64(items)
	})
	rt.RegisterSymbol("_fwrite", func(rt *objc.Runtime) {
		ptr, size, nmemb, stream := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2], rt.CPU.X[3]
		if size == 0 || nmemb == 0 {
			rt.CPU.X[0] = 0
			return
		}
		n := size * nmemb
		data := rt.Mem.ReadBytes(ptr, n)
		e.mu.Lock()
		f := e.openFiles[stream]
		if f == nil {
			e.mu.Unlock()
			rt.CPU.X[0] = 0
			return
		}
		end := f.Pos + len(data)
		if end > len(f.Buf) {
			nb := make([]byte, end)
			copy(nb, f.Buf)
			f.Buf = nb
		}
		copy(f.Buf[f.Pos:], data)
		f.Pos = end
		f.Dirty = true
		e.mu.Unlock()
		rt.CPU.X[0] = nmemb
	})
	rt.RegisterSymbol("_fseek", func(rt *objc.Runtime) {
		stream, offset, whence := rt.CPU.X[0], int(int64(rt.CPU.X[1])), int(rt.CPU.X[2])
		e.mu.Lock()
		f := e.openFiles[stream]
		if f == nil {
			e.mu.Unlock()
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		switch whence {
		case 0:
			f.Pos = offset
		case 1:
			f.Pos += offset
		case 2:
			f.Pos = len(f.Buf) + offset
		}
		if f.Pos < 0 {
			f.Pos = 0
		}
		f.EOF = false
		e.mu.Unlock()
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_ftell", func(rt *objc.Runtime) {
		e.mu.Lock()
		f := e.openFiles[rt.CPU.X[0]]
		if f == nil {
			e.mu.Unlock()
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		pos := uint64(f.Pos)
		e.mu.Unlock()
		rt.CPU.X[0] = pos
	})
	rt.RegisterSymbol("_rewind", func(rt *objc.Runtime) {
		e.mu.Lock()
		if f := e.openFiles[rt.CPU.X[0]]; f != nil {
			f.Pos = 0
			f.EOF = false
		}
		e.mu.Unlock()
	})
	rt.RegisterSymbol("_feof", func(rt *objc.Runtime) {
		e.mu.Lock()
		f := e.openFiles[rt.CPU.X[0]]
		eof := f != nil && f.EOF
		e.mu.Unlock()
		if eof {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	flushOpenFiles := func(targetStream uint64) {
		type dirtySnap struct {
			path string
			buf  []byte
		}
		var snaps []dirtySnap
		e.mu.Lock()
		for st, f := range e.openFiles {
			if (targetStream == 0 || st == targetStream) && f != nil && f.Dirty && f.Path != "" {
				cp := make([]byte, len(f.Buf))
				copy(cp, f.Buf)
				f.Dirty = false
				snaps = append(snaps, dirtySnap{path: f.Path, buf: cp})
			}
		}
		e.mu.Unlock()
		if e.VFS != nil {
			for _, s := range snaps {
				e.VFS.WriteFile(s.path, s.buf)
			}
		}
	}
	e.FlushOpenFiles = func() { flushOpenFiles(0) }
	rt.RegisterSymbol("_fflush", func(rt *objc.Runtime) {
		flushOpenFiles(rt.CPU.X[0])
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_ferror", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_fclose", func(rt *objc.Runtime) {
		stream := rt.CPU.X[0]
		e.mu.Lock()
		f := e.openFiles[stream]
		delete(e.openFiles, stream)
		var flushPath string
		var flushBuf []byte
		if f != nil && f.Dirty && f.Path != "" {
			flushPath = f.Path
			flushBuf = append([]byte(nil), f.Buf...)
			f.Dirty = false
		}
		e.mu.Unlock()
		if flushPath != "" && e.VFS != nil {
			e.VFS.WriteFile(flushPath, flushBuf)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_statfs", func(rt *objc.Runtime) {
		buf := rt.CPU.X[1]
		if buf != 0 {
			// Darwin struct statfs: f_bsize (+0, u32), f_iosize (+4, i32), f_blocks (+8, u64), f_bfree (+16, u64), f_bavail (+24, u64)
			rt.Mem.Write32(buf+0, 4096)
			rt.Mem.Write32(buf+4, 4096)
			rt.Mem.Write64(buf+8, 16*1024*1024) // 64 GB
			rt.Mem.Write64(buf+16, 8*1024*1024) // 32 GB free
			rt.Mem.Write64(buf+24, 8*1024*1024)
		}
		rt.CPU.X[0] = 0
	})

	// System info (sysctl / uname / host / dyld / availability)
	rt.RegisterSymbol("_uname", func(rt *objc.Runtime) {
		buf := rt.CPU.X[0]
		if buf != 0 {
			// Darwin struct utsname: 5 x 256-byte fields
			writeField := func(off uint64, s string) {
				rt.Mem.WriteBytes(buf+off, append([]byte(s), 0))
			}
			writeField(0, "Darwin")
			writeField(256, "iPhone")
			writeField(512, "23.0.0")
			writeField(768, "Darwin Kernel Version 23.0.0")
			mach := "iPhone16,1"
			if e.HW != nil && e.HW.GetConfig().Device.IOSMachine != "" {
				mach = e.HW.GetConfig().Device.IOSMachine
			}
			writeField(1024, mach)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_sysctlbyname", func(rt *objc.Runtime) {
		name := rt.Mem.ReadCString(rt.CPU.X[0])
		oldp, oldlenp := rt.CPU.X[1], rt.CPU.X[2]
		val := ""
		var intVal uint64
		isInt := false
		switch name {
		case "hw.machine", "hw.model":
			val = "iPhone16,1"
			if e.HW != nil && e.HW.GetConfig().Device.IOSMachine != "" {
				val = e.HW.GetConfig().Device.IOSMachine
			}
		case "kern.osversion":
			val = "21A329"
		case "kern.osrelease":
			val = "23.0.0"
		case "hw.memsize":
			intVal = 6 * 1024 * 1024 * 1024
			isInt = true
		case "hw.ncpu", "hw.activecpu", "hw.physicalcpu", "hw.logicalcpu":
			intVal = 6
			isInt = true
		default:
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if isInt {
			if oldlenp != 0 {
				l := rt.Mem.Read64(oldlenp)
				if oldp != 0 {
					if l == 4 {
						rt.Mem.Write32(oldp, uint32(intVal))
					} else {
						rt.Mem.Write64(oldp, intVal)
					}
				} else {
					rt.Mem.Write64(oldlenp, 8)
				}
			}
			rt.CPU.X[0] = 0
			return
		}
		b := append([]byte(val), 0)
		if oldp != 0 {
			rt.Mem.WriteBytes(oldp, b)
		}
		if oldlenp != 0 {
			rt.Mem.Write64(oldlenp, uint64(len(b)))
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_sysctl", func(rt *objc.Runtime) {
		rt.CPU.X[0] = ^uint64(0)
	})
	rt.RegisterSymbol("__availability_version_check", func(rt *objc.Runtime) {
		// Claim iOS 17+ availability for all checks
		rt.CPU.X[0] = 1
	})
	rt.RegisterSymbol("_mach_host_self", func(rt *objc.Runtime) { rt.CPU.X[0] = 1 })
	rt.RegisterSymbol("_host_page_size", func(rt *objc.Runtime) {
		if rt.CPU.X[1] != 0 {
			rt.Mem.Write64(rt.CPU.X[1], 16384)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_host_statistics", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_host_info", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("__dyld_image_count", func(rt *objc.Runtime) { rt.CPU.X[0] = 1 })
	rt.RegisterSymbol("__dyld_get_image_header", func(rt *objc.Runtime) { rt.CPU.X[0] = rt.Img.BaseAddr })
	rt.RegisterSymbol("__dyld_get_image_vmaddr_slide", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("__dyld_register_func_for_add_image", func(rt *objc.Runtime) {})
	rt.RegisterSymbol("_getsectiondata", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_dladdr", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_dlsym", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_backtrace", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_backtrace_symbols", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_getifaddrs", func(rt *objc.Runtime) {
		outPtr := rt.CPU.X[0]
		if outPtr == 0 {
			e.setDarwinErrno(darwinEINVAL)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		// Contiguous 512-byte allocation holding 4 LP64 Darwin struct ifaddrs (56B each = 224B),
		// 6 struct sockaddr_in (16B each = 96B), 5 struct sockaddr_in6 (28B each = 140B), and names.
		base := rt.Mem.Calloc(1, 512)
		if base == 0 {
			e.setDarwinErrno(darwinENOMEM)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if0, if1, if2, if3 := base+0, base+56, base+112, base+168
		saLoAddr, saLoMask, saLoDst := base+224, base+240, base+256
		saEnAddr, saEnMask, saEnDst := base+272, base+288, base+304
		saLo6Addr, saLo6Mask, saLo6Dst := base+320, base+352, base+384
		saEn6Addr, saEn6Mask := base+416, base+448
		nameLo, nameEn := base+480, base+488
		_ = rt.Mem.WriteBytes(nameLo, []byte("lo0\x00"))
		_ = rt.Mem.WriteBytes(nameEn, []byte("en0\x00"))

		e.writeDarwinSockaddrIn(saLoAddr, 0, 0x7f000001, 0)       // 127.0.0.1
		e.writeDarwinSockaddrIn(saLoMask, 0, 0xff000000, 0)       // 255.0.0.0
		e.writeDarwinSockaddrIn(saLoDst, 0, 0x7f000001, 0)
		e.writeDarwinSockaddrIn(saEnAddr, 0, darwinVirtualIPv4, 0) // 192.168.1.108 (matches hwsim WifiIP)
		e.writeDarwinSockaddrIn(saEnMask, 0, 0xffffff00, 0)        // 255.255.255.0
		e.writeDarwinSockaddrIn(saEnDst, 0, (darwinVirtualIPv4&0xffffff00)|0xff, 0)

		var lo6, mask128, en6, mask64 [16]byte
		lo6[15] = 1
		for i := range mask128 {
			mask128[i] = 0xff
		}
		en6[0], en6[13], en6[15] = 0xfd, 0x01, 0x6c // fd00::1:6c
		for i := 0; i < 8; i++ {
			mask64[i] = 0xff
		}
		e.writeDarwinSockaddrIn6(saLo6Addr, 0, lo6, 0)
		e.writeDarwinSockaddrIn6(saLo6Mask, 0, mask128, 0)
		e.writeDarwinSockaddrIn6(saLo6Dst, 0, lo6, 0)
		e.writeDarwinSockaddrIn6(saEn6Addr, 0, en6, 0)
		e.writeDarwinSockaddrIn6(saEn6Mask, 0, mask64, 0)

		// ifaddrs[0]: lo0 AF_INET
		rt.Mem.Write64(if0+0, if1)
		rt.Mem.Write64(if0+8, nameLo)
		rt.Mem.Write32(if0+16, 0x8049)
		rt.Mem.Write64(if0+24, saLoAddr)
		rt.Mem.Write64(if0+32, saLoMask)
		rt.Mem.Write64(if0+40, saLoDst)

		// ifaddrs[1]: en0 AF_INET
		rt.Mem.Write64(if1+0, if2)
		rt.Mem.Write64(if1+8, nameEn)
		rt.Mem.Write32(if1+16, 0x8043)
		rt.Mem.Write64(if1+24, saEnAddr)
		rt.Mem.Write64(if1+32, saEnMask)
		rt.Mem.Write64(if1+40, saEnDst)

		// ifaddrs[2]: lo0 AF_INET6 (::1)
		rt.Mem.Write64(if2+0, if3)
		rt.Mem.Write64(if2+8, nameLo)
		rt.Mem.Write32(if2+16, 0x8049)
		rt.Mem.Write64(if2+24, saLo6Addr)
		rt.Mem.Write64(if2+32, saLo6Mask)
		rt.Mem.Write64(if2+40, saLo6Dst)

		// ifaddrs[3]: en0 AF_INET6 (fd00::1:6c)
		rt.Mem.Write64(if3+0, 0)
		rt.Mem.Write64(if3+8, nameEn)
		rt.Mem.Write32(if3+16, 0x8043)
		rt.Mem.Write64(if3+24, saEn6Addr)
		rt.Mem.Write64(if3+32, saEn6Mask)
		rt.Mem.Write64(if3+40, 0)

		rt.Mem.Write64(outPtr, if0)
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_freeifaddrs", func(rt *objc.Runtime) {
		if ptr := rt.CPU.X[0]; ptr != 0 {
			rt.Mem.Free(ptr)
		}
	})
	rt.RegisterSymbol("___stack_chk_fail", func(rt *objc.Runtime) {
		rt.Log("[sys] WARNING: __stack_chk_fail ignored")
	})
	rt.RegisterSymbol("_abort", func(rt *objc.Runtime) {
		rt.Log("[sys] WARNING: abort() called from LR=0x%x", rt.CPU.X[30])
		if activeWorker != nil {
			threadMu.Lock()
			activeWorker.done = true
			threadMu.Unlock()
			wakeThreadsForCond(activeWorker.tid, true)
			rt.CPU.X[30] = threadStopPC
			if rt.CPU.MaxSteps > 0 {
				rt.CPU.Steps = rt.CPU.MaxSteps + 1
			}
		} else {
			rt.CPU.X[30] = 0x7FFF_00000
		}
	})
	rt.RegisterSymbol("_exit", func(rt *objc.Runtime) {
		rt.CPU.X[30] = 0x7FFF_00000
	})
	rt.RegisterSymbol("__exit", func(rt *objc.Runtime) {
		rt.CPU.X[30] = 0x7FFF_00000
	})

	// CommonCrypto (MD5, SHA256, SHA384, AES CCCrypt)
	md5States := make(map[uint64]hash.Hash)
	rt.RegisterSymbol("_CC_MD5", func(rt *objc.Runtime) {
		dataPtr, length, outPtr := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		b := rt.Mem.ReadBytes(dataPtr, length)
		sum := md5.Sum(b)
		if outPtr != 0 {
			rt.Mem.WriteBytes(outPtr, sum[:])
		}
		rt.CPU.X[0] = outPtr
	})
	rt.RegisterSymbol("_CC_MD5_Init", func(rt *objc.Runtime) {
		md5States[rt.CPU.X[0]] = md5.New()
		rt.CPU.X[0] = 1
	})
	rt.RegisterSymbol("_CC_MD5_Update", func(rt *objc.Runtime) {
		h := md5States[rt.CPU.X[0]]
		if h == nil {
			h = md5.New()
			md5States[rt.CPU.X[0]] = h
		}
		h.Write(rt.Mem.ReadBytes(rt.CPU.X[1], rt.CPU.X[2]))
		rt.CPU.X[0] = 1
	})
	rt.RegisterSymbol("_CC_MD5_Final", func(rt *objc.Runtime) {
		outPtr, ctx := rt.CPU.X[0], rt.CPU.X[1]
		h := md5States[ctx]
		if h != nil {
			sum := h.Sum(nil)
			rt.Mem.WriteBytes(outPtr, sum)
			delete(md5States, ctx)
		}
		rt.CPU.X[0] = 1
	})
	rt.RegisterSymbol("_CC_SHA256", func(rt *objc.Runtime) {
		b := rt.Mem.ReadBytes(rt.CPU.X[0], rt.CPU.X[1])
		sum := sha256.Sum256(b)
		if rt.CPU.X[2] != 0 {
			rt.Mem.WriteBytes(rt.CPU.X[2], sum[:])
		}
		rt.CPU.X[0] = rt.CPU.X[2]
	})
	rt.RegisterSymbol("_CC_SHA384", func(rt *objc.Runtime) {
		b := rt.Mem.ReadBytes(rt.CPU.X[0], rt.CPU.X[1])
		sum := sha512.Sum384(b)
		if rt.CPU.X[2] != 0 {
			rt.Mem.WriteBytes(rt.CPU.X[2], sum[:])
		}
		rt.CPU.X[0] = rt.CPU.X[2]
	})
	rt.RegisterSymbol("_CCCrypt", func(rt *objc.Runtime) {
		// CCCrypt(op, alg, options, key, keyLen, iv, dataIn, dataInLen, dataOut, dataOutAvail, dataOutMoved)
		// X0..X7 = op, alg, options, key, keyLen, iv, dataIn, dataInLen
		// Stack [SP+0]=dataOut, [SP+8]=dataOutAvail, [SP+16]=dataOutMoved
		op := rt.CPU.X[0]      // 0=encrypt, 1=decrypt
		options := rt.CPU.X[2] // 1=PKCS7, 2=ECB
		key := rt.Mem.ReadBytes(rt.CPU.X[3], rt.CPU.X[4])
		ivPtr := rt.CPU.X[5]
		inData := rt.Mem.ReadBytes(rt.CPU.X[6], rt.CPU.X[7])
		outPtr := rt.Mem.Read64(rt.CPU.SP + 0)
		outAvail := rt.Mem.Read64(rt.CPU.SP + 8)
		outMovedPtr := rt.Mem.Read64(rt.CPU.SP + 16)

		block, err := aes.NewCipher(key)
		if err != nil {
			rt.CPU.X[0] = 4300 // kCCParamError
			return
		}
		bs := block.BlockSize()
		iv := make([]byte, bs)
		if ivPtr != 0 {
			copy(iv, rt.Mem.ReadBytes(ivPtr, uint64(bs)))
		}
		isPKCS7 := (options & 1) != 0
		isECB := (options & 2) != 0

		var result []byte
		if op == 0 {
			// Encrypt
			src := make([]byte, len(inData))
			copy(src, inData)
			if isPKCS7 {
				pad := bs - (len(src) % bs)
				src = append(src, bytes.Repeat([]byte{byte(pad)}, pad)...)
			} else if len(src)%bs != 0 {
				src = append(src, make([]byte, bs-(len(src)%bs))...)
			}
			result = make([]byte, len(src))
			if isECB {
				for i := 0; i < len(src); i += bs {
					block.Encrypt(result[i:i+bs], src[i:i+bs])
				}
			} else {
				cipher.NewCBCEncrypter(block, iv).CryptBlocks(result, src)
			}
		} else {
			// Decrypt
			if len(inData) == 0 || len(inData)%bs != 0 {
				rt.CPU.X[0] = 4302 // kCCAlignmentError
				return
			}
			result = make([]byte, len(inData))
			if isECB {
				for i := 0; i < len(inData); i += bs {
					block.Decrypt(result[i:i+bs], inData[i:i+bs])
				}
			} else {
				cipher.NewCBCDecrypter(block, iv).CryptBlocks(result, inData)
			}
			if isPKCS7 && len(result) > 0 {
				pad := int(result[len(result)-1])
				if pad > 0 && pad <= bs && pad <= len(result) {
					result = result[:len(result)-pad]
				}
			}
		}
		if outMovedPtr != 0 {
			rt.Mem.Write64(outMovedPtr, uint64(len(result)))
		}
		if uint64(len(result)) > outAvail {
			rt.CPU.X[0] = 4301 // kCCBufferTooSmall
			return
		}
		if outPtr != 0 {
			rt.Mem.WriteBytes(outPtr, result)
		}
		rt.CPU.X[0] = 0 // kCCSuccess
	})

	// Zlib (crc32, deflate/inflate one-shot streaming)
	rt.RegisterSymbol("_crc32", func(rt *objc.Runtime) {
		crc := uint32(rt.CPU.X[0])
		buf, length := rt.CPU.X[1], rt.CPU.X[2]
		if buf == 0 {
			rt.CPU.X[0] = 0
			return
		}
		data := rt.Mem.ReadBytes(buf, length)
		rt.CPU.X[0] = uint64(crc32.Update(crc, crc32.IEEETable, data))
	})
	rt.RegisterSymbol("_get_crc_table", func(rt *objc.Runtime) {
		p := rt.AllocDataSymbol("__crc32_table", 256*4)
		for i, v := range crc32.IEEETable {
			rt.Mem.Write32(p+uint64(i)*4, v)
		}
		rt.CPU.X[0] = p
	})
	type zState struct {
		isDeflate bool
		inBuf     bytes.Buffer
		outBuf    []byte
		outPos    int
		windowBit int
	}
	zStreams := make(map[uint64]*zState)
	rt.RegisterSymbol("_deflateInit2_", func(rt *objc.Runtime) {
		strm := rt.CPU.X[0]
		wbits := int(int32(rt.CPU.X[3]))
		zStreams[strm] = &zState{isDeflate: true, windowBit: wbits}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_inflateInit2_", func(rt *objc.Runtime) {
		strm := rt.CPU.X[0]
		wbits := int(int32(rt.CPU.X[1]))
		zStreams[strm] = &zState{isDeflate: false, windowBit: wbits}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_deflate", func(rt *objc.Runtime) {
		strm := rt.CPU.X[0]
		zs := zStreams[strm]
		if zs == nil {
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		// z_stream on arm64: next_in (+0, 8), avail_in (+8, 4), total_in (+16, 8), next_out (+24, 8), avail_out (+32, 4), total_out (+40, 8)
		nextIn := rt.Mem.Read64(strm + 0)
		availIn := uint64(rt.Mem.Read32(strm + 8))
		if availIn > 0 && nextIn != 0 {
			zs.inBuf.Write(rt.Mem.ReadBytes(nextIn, availIn))
			rt.Mem.Write64(strm+0, nextIn+availIn)
			rt.Mem.Write32(strm+8, 0)
			rt.Mem.Write64(strm+16, rt.Mem.Read64(strm+16)+availIn)
		}
		if len(zs.outBuf) == 0 {
			var out bytes.Buffer
			if zs.windowBit > 15 {
				// gzip format!
				// Use raw gzip header + deflate + footer? Use compress/gzip cleanly via helper
				out.Write(gzipCompress(zs.inBuf.Bytes()))
			} else {
				w := zlib.NewWriter(&out)
				_, _ = w.Write(zs.inBuf.Bytes())
				_ = w.Close()
			}
			zs.outBuf = out.Bytes()
		}
		nextOut := rt.Mem.Read64(strm + 24)
		availOut := int(rt.Mem.Read32(strm + 32))
		rem := len(zs.outBuf) - zs.outPos
		n := rem
		if n > availOut {
			n = availOut
		}
		if n > 0 {
			rt.Mem.WriteBytes(nextOut, zs.outBuf[zs.outPos:zs.outPos+n])
			zs.outPos += n
			rt.Mem.Write64(strm+24, nextOut+uint64(n))
			rt.Mem.Write32(strm+32, uint32(availOut-n))
			rt.Mem.Write64(strm+40, rt.Mem.Read64(strm+40)+uint64(n))
		}
		if zs.outPos >= len(zs.outBuf) {
			rt.CPU.X[0] = 1 // Z_STREAM_END
		} else {
			rt.CPU.X[0] = 0 // Z_OK
		}
	})
	rt.RegisterSymbol("_inflate", func(rt *objc.Runtime) {
		strm := rt.CPU.X[0]
		zs := zStreams[strm]
		if zs == nil {
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		nextIn := rt.Mem.Read64(strm + 0)
		availIn := uint64(rt.Mem.Read32(strm + 8))
		if availIn > 0 && nextIn != 0 {
			zs.inBuf.Write(rt.Mem.ReadBytes(nextIn, availIn))
			rt.Mem.Write64(strm+0, nextIn+availIn)
			rt.Mem.Write32(strm+8, 0)
			rt.Mem.Write64(strm+16, rt.Mem.Read64(strm+16)+availIn)
		}
		if len(zs.outBuf) == 0 && zs.inBuf.Len() > 0 {
			raw := zs.inBuf.Bytes()
			var dec []byte
			if len(raw) >= 2 && raw[0] == 0x1f && raw[1] == 0x8b {
				dec = gzipDecompress(raw)
			} else if r, err := zlib.NewReader(bytes.NewReader(raw)); err == nil {
				dec, _ = io.ReadAll(r)
				_ = r.Close()
			}
			zs.outBuf = dec
		}
		nextOut := rt.Mem.Read64(strm + 24)
		availOut := int(rt.Mem.Read32(strm + 32))
		rem := len(zs.outBuf) - zs.outPos
		n := rem
		if n > availOut {
			n = availOut
		}
		if n > 0 {
			rt.Mem.WriteBytes(nextOut, zs.outBuf[zs.outPos:zs.outPos+n])
			zs.outPos += n
			rt.Mem.Write64(strm+24, nextOut+uint64(n))
			rt.Mem.Write32(strm+32, uint32(availOut-n))
			rt.Mem.Write64(strm+40, rt.Mem.Read64(strm+40)+uint64(n))
		}
		if zs.outPos >= len(zs.outBuf) {
			rt.CPU.X[0] = 1 // Z_STREAM_END
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_deflateEnd", func(rt *objc.Runtime) {
		delete(zStreams, rt.CPU.X[0])
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_inflateEnd", func(rt *objc.Runtime) {
		delete(zStreams, rt.CPU.X[0])
		rt.CPU.X[0] = 0
	})

	// Additional CommonCrypto: CC_SHA1, CC_SHA512, CCHmac
	rt.RegisterSymbol("_CC_SHA1", func(rt *objc.Runtime) {
		b := rt.Mem.ReadBytes(rt.CPU.X[0], rt.CPU.X[1])
		sum := sha1.Sum(b)
		if rt.CPU.X[2] != 0 {
			rt.Mem.WriteBytes(rt.CPU.X[2], sum[:])
		}
		rt.CPU.X[0] = rt.CPU.X[2]
	})
	rt.RegisterSymbol("_CC_SHA512", func(rt *objc.Runtime) {
		b := rt.Mem.ReadBytes(rt.CPU.X[0], rt.CPU.X[1])
		sum := sha512.Sum512(b)
		if rt.CPU.X[2] != 0 {
			rt.Mem.WriteBytes(rt.CPU.X[2], sum[:])
		}
		rt.CPU.X[0] = rt.CPU.X[2]
	})
	rt.RegisterSymbol("_CCHmac", func(rt *objc.Runtime) {
		alg := rt.CPU.X[0]
		key := rt.Mem.ReadBytes(rt.CPU.X[1], rt.CPU.X[2])
		data := rt.Mem.ReadBytes(rt.CPU.X[3], rt.CPU.X[4])
		macOut := rt.CPU.X[5]
		var hf func() hash.Hash
		switch alg {
		case 0: // kCCHmacAlgSHA1
			hf = sha1.New
		case 1: // kCCHmacAlgMD5
			hf = md5.New
		case 2: // kCCHmacAlgSHA256
			hf = sha256.New
		case 3: // kCCHmacAlgSHA384
			hf = sha512.New384
		case 4: // kCCHmacAlgSHA512
			hf = sha512.New
		default:
			hf = sha256.New
		}
		hm := hmac.New(hf, key)
		_, _ = hm.Write(data)
		sum := hm.Sum(nil)
		if macOut != 0 {
			rt.Mem.WriteBytes(macOut, sum)
		}
	})

	// Basic Swift ABI runtime primitives (safe memory / once / refcount support)
	rt.RegisterSymbol("_swift_once", func(rt *objc.Runtime) {
		pred, fn, ctx := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		if pred != 0 && rt.Mem.Read64(pred) == 0 {
			rt.Mem.Write64(pred, 1)
			if fn != 0 {
				_, _ = rt.CPU.Call(fn, ctx)
			}
		}
	})
	rt.RegisterSymbol("_swift_allocObject", func(rt *objc.Runtime) {
		meta, sz := rt.CPU.X[0], rt.CPU.X[1]
		if sz < 16 {
			sz = 16
		}
		p := rt.Mem.Calloc(1, sz)
		rt.Mem.Write64(p, meta)
		rt.CPU.X[0] = p
	})
	for _, sym := range []string{"_swift_retain", "_swift_bridgeObjectRetain", "_swift_retain_n", "_swift_bridgeObjectRetain_n"} {
		rt.RegisterLeaf(sym, mem.LeafReturn, func(rt *objc.Runtime) {}) // preserves X0
	}
	for _, sym := range []string{"_swift_release", "_swift_bridgeObjectRelease", "_swift_release_n", "_swift_bridgeObjectRelease_n", "_swift_deallocObject", "_swift_deallocClassInstance"} {
		rt.RegisterLeaf(sym, mem.LeafReturn, func(rt *objc.Runtime) {})
	}
	rt.RegisterSymbol("_swift_getObjCClassFromMetadata", func(rt *objc.Runtime) {
		// On ARM64, ObjC-compatible Swift class metadata pointers act as Class pointers.
	})
	rt.RegisterSymbol("_swift_getObjCClassMetadata", func(rt *objc.Runtime) {
		// Identity for ObjC Class -> Swift metadata pointer.
	})
	rt.RegisterSymbol("_swift_getObjectType", func(rt *objc.Runtime) {
		if obj := rt.CPU.X[0]; obj != 0 {
			rt.CPU.X[0] = rt.Mem.Read64(obj) & 0x0000ffffffffffff
		}
	})
	rt.RegisterSymbol("_swift_dynamicCastClass", func(rt *objc.Runtime) {
		obj, clsAddr := rt.CPU.X[0], rt.CPU.X[1]
		target := rt.ClassByAddr[clsAddr]
		if obj != 0 && target != nil && rt.IsKindOfClass(obj, target) {
			rt.CPU.X[0] = obj
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_swift_dynamicCastClassUnconditional", func(rt *objc.Runtime) {
		// Preserves X0 (object pointer).
	})
	rt.RegisterSymbol("_$sSS10FoundationE8EncodingV4utf8ACvgZ", func(rt *objc.Runtime) {
		const encoding = 4 // NSUTF8StringEncoding
		if dest := rt.CPU.X[8]; dest != 0 {
			rt.Mem.Write64(dest, encoding)
		}
		rt.CPU.X[0] = encoding
	})
	decodeSwiftString := func(rt *objc.Runtime, lo, hi uint64) string {
		if (hi & (1 << 61)) != 0 {
			// Small Swift String (up to 15 UTF-8 bytes packed in lo[0..7], hi[0..6])
			n := int((hi >> 56) & 0x0f)
			if n > 15 {
				n = 15
			}
			var buf [16]byte
			for i := 0; i < 8; i++ {
				buf[i] = byte(lo >> (i * 8))
				buf[8+i] = byte(hi >> (i * 8))
			}
			return string(buf[:n])
		}
		if hi == 0 {
			return ""
		}
		addr := hi & 0x0000ffffffffffff
		if (hi&(1<<62)) != 0 || rt.GetHostObj(addr) != nil {
			return rt.GoString(addr)
		}
		n := int(lo & 0x0000ffffffffffff)
		if n > 0 && n < 1<<20 && addr != 0 {
			return string(rt.Mem.ReadBytes(addr+32, uint64(n)))
		}
		return ""
	}
	encodeSwiftString := func(rt *objc.Runtime, s string) (uint64, uint64) {
		b := []byte(s)
		isASCII := true
		for _, c := range b {
			if c >= 0x80 {
				isASCII = false
				break
			}
		}
		if len(b) <= 15 {
			var lo, hi uint64
			for i := 0; i < len(b) && i < 8; i++ {
				lo |= uint64(b[i]) << (i * 8)
			}
			for i := 8; i < len(b); i++ {
				hi |= uint64(b[i]) << ((i - 8) * 8)
			}
			tag := uint64(0xA0 | len(b))
			if isASCII {
				tag = uint64(0xE0 | len(b))
			}
			hi |= tag << 56
			return lo, hi
		}
		buf := rt.Mem.Calloc(1, uint64(len(b))+33)
		_ = rt.Mem.WriteBytes(buf+32, b)
		lo := uint64(len(b)) | (1 << 62) // NFC
		if isASCII {
			lo |= 1 << 63
		}
		hi := buf | (1 << 63) // immortal native UTF-8
		return lo, hi
	}
	rt.RegisterSymbol("_$ss6HasherV5_seedABSi_tcfC", func(rt *objc.Runtime) {
		if dst := rt.CPU.X[8]; dst != 0 {
			seed := rt.CPU.X[0]
			if seed == 0 {
				seed = 14695981039346656037
			}
			rt.Mem.Write64(dst, seed)
		}
	})
	rt.RegisterSymbol("_$sSS4hash4intoys6HasherVz_tF", func(rt *objc.Runtime) {
		// Swift 5 ARM64 ABI: non-mutating String.hash(into: inout Hasher)
		// X0 = inout Hasher*, (X1, X2) = self: String
		hasherPtr := rt.CPU.X[0]
		s := decodeSwiftString(rt, rt.CPU.X[1], rt.CPU.X[2])
		if hasherPtr != 0 {
			h := rt.Mem.Read64(hasherPtr)
			if h == 0 {
				h = 14695981039346656037
			}
			for i := 0; i < len(s); i++ {
				h ^= uint64(s[i])
				h *= 1099511628211
			}
			rt.Mem.Write64(hasherPtr, h)
		}
	})
	rt.RegisterSymbol("_$ss6HasherV9_finalizeSiyF", func(rt *objc.Runtime) {
		h := uint64(1)
		if ptr := rt.CPU.X[20]; ptr != 0 {
			if v := rt.Mem.Read64(ptr); v != 0 {
				h = v
			}
		}
		rt.CPU.X[0] = h
	})
	dictStorageAllocOrCopy := func(rt *objc.Runtime) {
		// Allocate a valid Swift 5 _DictionaryStorage with 64 buckets (scale=6, capacity=48),
		// proper _rawKeys (+0x30), _rawValues (+0x38), and inline 64-bit hash bitmap (+0x40).
		const scale = 6
		const buckets = 1 << scale
		const capVal = 48
		st := rt.Mem.Calloc(1, 0x48)
		rawKeys := rt.Mem.Calloc(buckets, 32)
		rawVals := rt.Mem.Calloc(buckets, 32)
		rt.Mem.Write64(st+0x00, rt.CPU.X[20]) // isa
		rt.Mem.Write64(st+0x10, 0)            // _count
		rt.Mem.Write64(st+0x18, capVal)       // _capacity
		rt.Mem.Write8(st+0x20, scale)         // _scale (1<<6 = 64 buckets)
		rt.Mem.Write64(st+0x28, 1)            // _seed
		rt.Mem.Write64(st+0x30, rawKeys)      // _rawKeys
		rt.Mem.Write64(st+0x38, rawVals)      // _rawValues
		// If original had entries and fits in 64 buckets, preserve its bitmap/keys/values
		if orig := rt.CPU.X[0]; orig != 0 {
			origCnt := rt.Mem.Read64(orig + 0x10)
			origScale := rt.Mem.Read8(orig + 0x20)
			if origCnt > 0 && origScale <= scale {
				origBuckets := uint64(1) << origScale
				origKeys := rt.Mem.Read64(orig + 0x30)
				origVals := rt.Mem.Read64(orig + 0x38)
				if origKeys != 0 && origVals != 0 {
					rt.Mem.Write64(st+0x10, origCnt)
					rt.Mem.Write64(st+0x40, rt.Mem.Read64(orig+0x40))
					_ = rt.Mem.WriteBytes(rawKeys, rt.Mem.ReadBytes(origKeys, origBuckets*32))
					_ = rt.Mem.WriteBytes(rawVals, rt.Mem.ReadBytes(origVals, origBuckets*32))
				}
			}
		}
		rt.CPU.X[0] = st
	}
	rt.RegisterSymbol("_$ss18_DictionaryStorageC6resize8original8capacity4moveAByxq_Gs05__RawaB0C_SiSbtFZ", dictStorageAllocOrCopy)
	rt.RegisterSymbol("_$ss18_DictionaryStorageC4copy8originalAByxq_Gs05__RawaB0C_tFZ", dictStorageAllocOrCopy)
	rt.RegisterSymbol("_$ss27_stringCompareWithSmolCheck__9expectingSbs11_StringGutsV_ADs01_G16ComparisonResultOtF", func(rt *objc.Runtime) {
		// Compare two Swift _StringGuts (X0/X1 vs X2/X3) for equality (X4=0) or less-than (X4=1).
		s1 := decodeSwiftString(rt, rt.CPU.X[0], rt.CPU.X[1])
		s2 := decodeSwiftString(rt, rt.CPU.X[2], rt.CPU.X[3])
		if rt.CPU.X[4] == 0 {
			if s1 == s2 {
				rt.CPU.X[0] = 1
			} else {
				rt.CPU.X[0] = 0
			}
		} else {
			if s1 < s2 {
				rt.CPU.X[0] = 1
			} else {
				rt.CPU.X[0] = 0
			}
		}
	})
	rt.RegisterSymbol("_$sSS10FoundationE5bytes8encodingSSSgxh_SSAAE8EncodingVtcSTRzs5UInt8V7ElementRtzlufC", func(rt *objc.Runtime) {
		// String.init?<S: Sequence>(bytes: S, encoding: String.Encoding) where S.Element == UInt8
		// X0 = pointer to sequence value (typically Swift [UInt8] whose storage ptr is at *X0).
		seqPtr := rt.CPU.X[0]
		var outBytes []byte
		if seqPtr != 0 {
			arrStorage := rt.Mem.Read64(seqPtr)
			if arrStorage != 0 {
				cnt := rt.Mem.Read64(arrStorage + 0x10)
				if cnt > 0 && cnt < (4<<20) {
					outBytes = rt.Mem.ReadBytes(arrStorage+0x20, cnt)
				}
			}
		}
		lo, hi := encodeSwiftString(rt, string(outBytes))
		rt.CPU.X[0] = lo
		rt.CPU.X[1] = hi
	})
	rt.RegisterSymbol("_swift_initClassMetadata2", func(rt *objc.Runtime) {
		// X0 = self metadata, X1 = flags, X2 = numFields, X3 = fieldTypes, X4 = fieldOffsets
		// Copy superclass vtable entries into any zero slots if superclass exists, return self (X0) & state 0 (X1).
		selfMeta := rt.CPU.X[0]
		if selfMeta != 0 {
			superMeta := rt.Mem.Read64(selfMeta + 8)
			if superMeta != 0 {
				supSize := uint64(rt.Mem.Read32(superMeta + 0x38))
				selfSize := uint64(rt.Mem.Read32(selfMeta + 0x38))
				limit := supSize
				if selfSize < limit {
					limit = selfSize
				}
				if limit > 0x50 && limit < 0x2000 {
					for off := uint64(0x50); off+8 <= limit; off += 8 {
						if rt.Mem.Read64(selfMeta+off) == 0 {
							if v := rt.Mem.Read64(superMeta + off); v != 0 {
								rt.Mem.Write64(selfMeta+off, v)
							}
						}
					}
				}
			}
		}
		rt.CPU.X[0] = selfMeta
		rt.CPU.X[1] = 0
	})
	rt.RegisterSymbol("_swift_dynamicCastObjCClassUnconditional", func(rt *objc.Runtime) {
		// Preserves X0 (object pointer).
	})
	// Real executable ARM64 stubs for Swift 5 Value Witness Table & Protocol Witness Table slots.
	swiftNoopFn := rt.Mem.Calloc(1, 16)
	rt.Mem.Write32(swiftNoopFn, 0xd65f03c0) // RET (preserves X0)

	swiftRetZeroFn := rt.Mem.Calloc(1, 16)
	rt.Mem.Write32(swiftRetZeroFn, 0xd2800000)   // MOV X0, #0
	rt.Mem.Write32(swiftRetZeroFn+4, 0xd65f03c0) // RET

	swiftCopy16Fn := rt.Mem.Calloc(1, 16)
	rt.Mem.Write32(swiftCopy16Fn, 0xa9402829)   // LDP X9, X10, [X1]
	rt.Mem.Write32(swiftCopy16Fn+4, 0xa9002809) // STP X9, X10, [X0]
	rt.Mem.Write32(swiftCopy16Fn+8, 0xd65f03c0) // RET (returns dest in X0)

	swiftInjectTagFn := rt.Mem.Calloc(1, 16)
	rt.Mem.Write32(swiftInjectTagFn, 0xb9000001)   // STR W1, [X0]
	rt.Mem.Write32(swiftInjectTagFn+4, 0xd65f03c0) // RET

	swiftGetTagFn := rt.Mem.Calloc(1, 16)
	rt.Mem.Write32(swiftGetTagFn, 0xb9400000)   // LDR W0, [X0]
	rt.Mem.Write32(swiftGetTagFn+4, 0xd65f03c0) // RET

	makeSwiftOpaqueMeta := func(rt *objc.Runtime, size uint64) uint64 {
		if size < 16 {
			size = 16
		}
		if size > 2048 {
			size = 64
		}
		// Single-payload enum tag byte at [X0 + size]:
		// LDRB W0, [X0, #size]  => 0x39400000 | (uint32(size) << 10)
		// STRB W1, [X0, #size]  => 0x39000001 | (uint32(size) << 10)
		getSingleTagFn := rt.Mem.Calloc(1, 16)
		rt.Mem.Write32(getSingleTagFn, 0x39400000|(uint32(size&0xfff)<<10))
		rt.Mem.Write32(getSingleTagFn+4, 0xd65f03c0)
		storeSingleTagFn := rt.Mem.Calloc(1, 16)
		rt.Mem.Write32(storeSingleTagFn, 0x39000001|(uint32(size&0xfff)<<10))
		rt.Mem.Write32(storeSingleTagFn+4, 0xd65f03c0)
		vwt := rt.Mem.Calloc(1, 160)
		// Swift 5 ValueWitnessTable function slots (0x00..0x38 + enum witnesses 0x58..0x68)
		rt.Mem.Write64(vwt+0x00, swiftCopy16Fn)    // initializeBufferWithCopyOfBuffer
		rt.Mem.Write64(vwt+0x08, swiftNoopFn)      // destroy
		rt.Mem.Write64(vwt+0x10, swiftCopy16Fn)    // initializeWithCopy
		rt.Mem.Write64(vwt+0x18, swiftCopy16Fn)    // assignWithCopy
		rt.Mem.Write64(vwt+0x20, swiftCopy16Fn)    // initializeWithTake
		rt.Mem.Write64(vwt+0x28, swiftCopy16Fn)    // assignWithTake
		rt.Mem.Write64(vwt+0x30, getSingleTagFn)   // getEnumTagSinglePayload
		rt.Mem.Write64(vwt+0x38, storeSingleTagFn) // storeEnumTagSinglePayload
		rt.Mem.Write64(vwt+0x40, size)             // size
		rt.Mem.Write64(vwt+0x48, size)             // stride
		rt.Mem.Write32(vwt+0x50, 7)                // flags (alignMask=7)
		rt.Mem.Write32(vwt+0x54, 0)                // extraInhabitantCount
		rt.Mem.Write64(vwt+0x58, swiftGetTagFn)    // getEnumTag
		rt.Mem.Write64(vwt+0x60, swiftNoopFn)      // destructiveProjectEnumData
		rt.Mem.Write64(vwt+0x68, swiftInjectTagFn) // destructiveInjectEnumTag
		meta := rt.Mem.Calloc(1, 128)
		rt.Mem.Write64(meta, vwt)
		return meta + 8
	}
	makeSwiftScalarMeta := func(size uint64, sym string) uint64 {
		m := makeSwiftOpaqueMeta(rt, 16)
		vwt := rt.Mem.Read64(m - 8)
		rt.Mem.Write64(vwt+0x40, size)
		rt.Mem.Write64(vwt+0x48, size)
		rt.Mem.Write32(vwt+0x50, uint32(size-1))
		rt.Mem.Write64(m, 0x200)
		rt.DataSymbols[sym] = m
		return m
	}
	for _, sc := range []struct {
		size uint64
		sym  string
	}{
		{1, "_$sSbN"},
		{1, "_$ss4Int8VN"},
		{1, "_$ss5UInt8VN"},
		{2, "_$ss5Int16VN"},
		{2, "_$ss6UInt16VN"},
		{4, "_$ss5Int32VN"},
		{4, "_$ss6UInt32VN"},
		{4, "_$sSfN"},
		{8, "_$ss5Int64VN"},
		{8, "_$sSiN"},
		{8, "_$ss6UInt64VN"},
		{8, "_$sSuN"},
		{8, "_$sSdN"},
	} {
		makeSwiftScalarMeta(sc.size, sc.sym)
	}
	stringMeta, urlMeta := makeSwiftOpaqueMeta(rt, 16), makeSwiftOpaqueMeta(rt, 16)
	rt.Mem.Write64(stringMeta, 0x200) // Swift struct metadata
	rt.Mem.Write64(urlMeta, 0x200)
	rt.DataSymbols[swiftStringType] = stringMeta
	e.registerSwiftSetBridge(stringMeta, urlMeta, decodeSwiftString, encodeSwiftString)
	e.registerSwiftArrayBridge(stringMeta, urlMeta, decodeSwiftString, encodeSwiftString)
	e.registerSwiftURLBridge(urlMeta, decodeSwiftString, encodeSwiftString)
	requestMeta := makeSwiftOpaqueMeta(rt, 16)
	rt.Mem.Write64(requestMeta, 0x200)
	e.registerSwiftURLRequestBridge(requestMeta)
	e.registerSwiftStringOperations(decodeSwiftString, encodeSwiftString)
	e.registerSwiftMainExecutor()
	rt.RegisterSymbol("_swift_getWitnessTable", func(rt *objc.Runtime) {
		pwt := rt.Mem.Calloc(1, 128)
		for off := uint64(0); off < 128; off += 8 {
			rt.Mem.Write64(pwt+off, swiftNoopFn)
		}
		rt.CPU.X[0] = pwt
	})
	rt.RegisterSymbol("_swift_getSingletonMetadata", func(rt *objc.Runtime) {
		rt.CPU.X[0] = makeSwiftOpaqueMeta(rt, 64)
		rt.CPU.X[1] = 0
	})
	autoSwiftMetaCache := map[string]uint64{}
	rt.DefaultSwiftMetaFunc = func(symName string) (uint64, bool) {
		if strings.HasSuffix(symName, "Ma") || strings.HasSuffix(symName, "MD") {
			if m, ok := autoSwiftMetaCache[symName]; ok {
				return m, true
			}
			m := makeSwiftOpaqueMeta(rt, 64)
			autoSwiftMetaCache[symName] = m
			return m, true
		}
		if strings.HasSuffix(symName, "WI") || strings.HasSuffix(symName, "WL") || strings.HasSuffix(symName, "WP") {
			if w, ok := autoSwiftMetaCache[symName]; ok {
				return w, true
			}
			pwt := rt.Mem.Calloc(1, 128)
			for off := uint64(0); off < 128; off += 8 {
				rt.Mem.Write64(pwt+off, swiftNoopFn)
			}
			autoSwiftMetaCache[symName] = pwt
			return pwt, true
		}
		return 0, false
	}
	rt.RegisterSymbol("_$ss11_StringGutsV4growyySiF", func(rt *objc.Runtime) {})
	rt.RegisterSymbol("_$sSS6appendyySSF", func(rt *objc.Runtime) {
		selfPtr := rt.CPU.X[20]
		if selfPtr == 0 {
			return
		}
		lhs := decodeSwiftString(rt, rt.Mem.Read64(selfPtr), rt.Mem.Read64(selfPtr+8))
		rhs := decodeSwiftString(rt, rt.CPU.X[0], rt.CPU.X[1])
		w0, w1 := encodeSwiftString(rt, lhs+rhs)
		rt.Mem.Write64(selfPtr, w0)
		rt.Mem.Write64(selfPtr+8, w1)
	})
	rt.RegisterSymbol("_$s10ObjectiveC8SelectorVyACSScfC", func(rt *objc.Runtime) {
		s := decodeSwiftString(rt, rt.CPU.X[0], rt.CPU.X[1])
		rt.CPU.X[0] = rt.RegisterSelector(s)
	})
	rt.RegisterSymbol("_$sSo12NSDictionaryC10FoundationE17dictionaryLiteralAByp_yptd_tcfC", func(rt *objc.Runtime) {
		rt.CPU.X[0] = e.MakeNSDictionary(nil)
	})
	rt.RegisterSymbol("_$sSD10FoundationE26_forceBridgeFromObjectiveC_6resultySo12NSDictionaryC_SDyxq_GSgztFZ", func(rt *objc.Runtime) {
		dictObj := rt.CPU.X[0]
		resPtr := rt.CPU.X[1]
		if dictObj == 0 {
			dictObj = e.MakeNSDictionary(nil)
		}
		if resPtr != 0 {
			rt.Mem.Write64(resPtr, dictObj)
		}
	})
	rt.RegisterSymbol("_$sSD10FoundationE36_unconditionallyBridgeFromObjectiveCySDyxq_GSo12NSDictionaryCSgFZ", func(rt *objc.Runtime) {
		if rt.CPU.X[0] == 0 {
			rt.CPU.X[0] = e.MakeNSDictionary(nil)
		}
	})
	swiftAnyToObjC := func(rt *objc.Runtime, valPtr uint64) uint64 {
		w0 := rt.Mem.Read64(valPtr)
		w1 := rt.Mem.Read64(valPtr + 8)
		dynMeta := rt.Mem.Read64(valPtr + 24)
		if dynMeta != 0 {
			if dynMeta == rt.DataSymbols["_$sSSN"] {
				return rt.MakeNSString(decodeSwiftString(rt, w0, w1))
			}
			if dynMeta == rt.DataSymbols["_$sSbN"] {
				if (w0 & 1) != 0 {
					return e.MakeNSNumberBool(true)
				}
				return e.MakeNSNumberBool(false)
			}
			if dynMeta == rt.DataSymbols["_$sSiN"] {
				return e.MakeNSNumberInt(int64(w0))
			}
		}
		if w0 != 0 && rt.GetHostObj(w0) != nil {
			return w0
		}
		// Check if (w0, w1) looks like a Swift String
		if (w1&(1<<61)) != 0 || (w1&(1<<63)) != 0 || (w1 != 0 && rt.GetHostObj(w1&0x0000ffffffffffff) != nil) {
			return rt.MakeNSString(decodeSwiftString(rt, w0, w1))
		}
		if w0 <= 1 {
			return e.MakeNSNumberBool(w0 == 1)
		}
		return rt.MakeNSString("")
	}
	rt.RegisterSymbol("_$sSD10FoundationE19_bridgeToObjectiveCSo12NSDictionaryCyF", func(rt *objc.Runtime) {
		st := rt.CPU.X[20]
		if st == 0 {
			st = rt.CPU.X[0]
		}
		if st != 0 && rt.IsKindOfClass(st, rt.NSDictionaryClass) {
			rt.CPU.X[0] = st
			return
		}
		m := map[string]uint64{}
		if st != 0 {
			cnt := rt.Mem.Read64(st + 0x10)
			scale := rt.Mem.Read8(st + 0x20)
			rawKeys := rt.Mem.Read64(st + 0x30)
			rawVals := rt.Mem.Read64(st + 0x38)
			bitmap := rt.Mem.Read64(st + 0x40)
			if cnt > 0 && scale <= 6 && rawKeys != 0 && rawVals != 0 && bitmap != 0 {
				buckets := int(1) << scale
				for b := 0; b < buckets; b++ {
					if (bitmap & (uint64(1) << uint(b))) == 0 {
						continue
					}
					k := decodeSwiftString(rt, rt.Mem.Read64(rawKeys+uint64(b)*16), rt.Mem.Read64(rawKeys+uint64(b)*16+8))
					if k != "" {
						// Determine value stride: Any existential is 32B, String is 16B, Object/Bool/Int is 8B
						m[k] = swiftAnyToObjC(rt, rawVals+uint64(b)*32)
					}
				}
			}
		}
		rt.CPU.X[0] = e.MakeNSDictionary(m)
	})
	rt.RegisterSymbol("_$s10Foundation4DataV36_unconditionallyBridgeFromObjectiveCyACSo6NSDataCSgFZ", func(rt *objc.Runtime) {
		e.returnSwiftData(e.ReadNSData(rt.CPU.X[0]), rt.CPU.X[0])
	})
	rt.RegisterSymbol("_$s10Foundation4DataV19_bridgeToObjectiveCSo6NSDataCyF", func(rt *objc.Runtime) {
		b, object := e.swiftDataBytes(rt.CPU.X[0], rt.CPU.X[1])
		if object == 0 {
			object = e.MakeNSData(b)
		}
		rt.CPU.X[0] = object
	})
	rt.RegisterSymbol("_$sSS10FoundationE4data8encodingSSSgAA4DataVh_SSAAE8EncodingVtcfC", func(rt *objc.Runtime) {
		b, _ := e.swiftDataBytes(rt.CPU.X[0], rt.CPU.X[1])
		rt.CPU.X[0], rt.CPU.X[1] = encodeSwiftString(rt, string(b))
	})
	rt.RegisterSymbol("_$sSy10FoundationE4data5using20allowLossyConversionAA4DataVSgSSAAE8EncodingV_SbtF", func(rt *objc.Runtime) {
		var str string
		if ptr := rt.CPU.X[20]; ptr != 0 && ptr >= 0x100000000 {
			str = decodeSwiftString(rt, rt.Mem.Read64(ptr), rt.Mem.Read64(ptr+8))
		} else {
			str = decodeSwiftString(rt, rt.CPU.X[20], rt.CPU.X[21])
		}
		e.returnSwiftData([]byte(str), 0)
	})
	rt.RegisterSymbol("_$sSS11utf8CStrings15ContiguousArrayVys4Int8VGvg", func(rt *objc.Runtime) {
		// Non-mutating property getter on Swift.String passes self by value in (X0, X1).
		s := decodeSwiftString(rt, rt.CPU.X[0], rt.CPU.X[1])
		b := append([]byte(s), 0)
		st := rt.Mem.Calloc(1, uint64(0x20+len(b)+8))
		rt.Mem.Write64(st+0x10, uint64(len(b)))
		rt.Mem.Write64(st+0x18, uint64(len(b))<<1)
		_ = rt.Mem.WriteBytes(st+0x20, b)
		rt.CPU.X[0] = st
	})
	rt.RegisterSymbol("_swift_allocError", func(rt *objc.Runtime) {
		box := rt.Mem.Calloc(1, 64)
		rt.CPU.X[0] = box
		rt.CPU.X[1] = box + 16
	})
	rt.RegisterSymbol("_swift_willThrow", func(rt *objc.Runtime) {})
	rt.RegisterSymbol("_swift_errorRelease", func(rt *objc.Runtime) {})
	rt.RegisterSymbol("_$ss15_print_unlockedyyx_q_zts16TextOutputStreamR_r0_lF", func(rt *objc.Runtime) {})
	rt.RegisterSymbol("_$sSS10FoundationE19_bridgeToObjectiveCSo8NSStringCyF", func(rt *objc.Runtime) {
		// Swift String (X0=countAndFlagsOrSmallLo, X1=objectOrSmallHi) -> NSString*
		rt.CPU.X[0] = rt.MakeNSString(decodeSwiftString(rt, rt.CPU.X[0], rt.CPU.X[1]))
	})
	for _, metaSym := range []string{
		"_$s8Dispatch0A13WorkItemFlagsVMa",
		"_$s8Dispatch0A3QoSVMa",
		"_$s8Dispatch0A3QoSV0B6SClassOMa",
	} {
		rt.RegisterSymbol(metaSym, func(rt *objc.Runtime) {
			rt.CPU.X[0] = makeSwiftOpaqueMeta(rt, 16)
			rt.CPU.X[1] = 0
		})
	}
	rt.RegisterSymbol("___chkstk_darwin", func(rt *objc.Runtime) {
		// Darwin stack probe helper (preserves all registers).
	})
	rt.RegisterSymbol("_$s10Foundation4DateV19_bridgeToObjectiveCSo6NSDateCyF", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.AllocHostObj("NSDate", float64(0))
	})
	rt.RegisterSymbol("_swift_dynamicCast", func(rt *objc.Runtime) {
		dest, src, srcType, targetType := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2], rt.CPU.X[3]
		if dest == 0 || src == 0 || srcType == 0 || targetType == 0 {
			rt.CPU.X[0] = 0
			return
		}
		// Unwrap Any existential container (kind == 0x303 or 771) where [src+0x18] holds actual Metadata*
		srcKind := rt.Mem.Read64(srcType)
		valPtr := src
		actualType := srcType
		if srcKind == 0x303 || srcKind == 3 {
			if dynMeta := rt.Mem.Read64(src + 0x18); dynMeta != 0 {
				actualType = dynMeta
				// Check if actualType's VWT is non-inline (size > 24 => value is in heap box at [src]+0x10)
				if vwt := rt.Mem.Read64(actualType - 8); vwt != 0 {
					sz := rt.Mem.Read64(vwt + 0x40)
					if sz > 24 && sz <= 4096 {
						if box := rt.Mem.Read64(src); box != 0 {
							valPtr = box + 0x10
						}
					}
				}
			}
		}
		if actualType == targetType {
			sz := uint64(16)
			if vwt := rt.Mem.Read64(targetType - 8); vwt != 0 {
				if s := rt.Mem.Read64(vwt + 0x40); s > 0 && s <= 512 {
					sz = s
				}
			}
			_ = rt.Mem.WriteBytes(dest, rt.Mem.ReadBytes(valPtr, sz))
			rt.CPU.X[0] = 1
			return
		}
		// Check ObjC object casts (e.g. NSString <-> String, NSDictionary <-> Dictionary, NSNumber <-> Bool/Int/Double, ObjC classes)
		objCandidate := rt.Mem.Read64(valPtr)
		if targetCls := rt.ClassByAddr[targetType]; targetCls != nil {
			if objCandidate != 0 && rt.IsKindOfClass(objCandidate, targetCls) {
				rt.Mem.Write64(dest, objCandidate)
				rt.CPU.X[0] = 1
				return
			}
			rt.CPU.X[0] = 0
			return
		}
		strMeta := rt.DataSymbols["_$sSSN"]
		if targetType == strMeta && strMeta != 0 && objCandidate != 0 {
			if rt.NSStringClass != nil && rt.IsKindOfClass(objCandidate, rt.NSStringClass) {
				w0, w1 := encodeSwiftString(rt, rt.GoString(objCandidate))
				rt.Mem.Write64(dest, w0)
				rt.Mem.Write64(dest+8, w1)
				rt.CPU.X[0] = 1
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_swift_dynamicCastObjCClass", func(rt *objc.Runtime) {
		obj, clsAddr := rt.CPU.X[0], rt.CPU.X[1]
		target := rt.ClassByAddr[clsAddr]
		if obj != 0 && target != nil && rt.IsKindOfClass(obj, target) {
			rt.CPU.X[0] = obj
		} else {
			rt.CPU.X[0] = 0
		}
	})
	argcPtr := rt.Mem.Calloc(1, 8)
	rt.Mem.Write32(argcPtr, 1)
	arg0Str := rt.Mem.Calloc(1, 16)
	_ = rt.Mem.WriteBytes(arg0Str, []byte("app\x00"))
	argvArr := rt.Mem.Calloc(2, 8)
	rt.Mem.Write64(argvArr, arg0Str)
	argvPtrPtr := rt.Mem.Calloc(1, 8)
	rt.Mem.Write64(argvPtrPtr, argvArr)
	rt.RegisterSymbol("__NSGetArgc", func(rt *objc.Runtime) {
		rt.CPU.X[0] = argcPtr
	})
	rt.RegisterSymbol("__NSGetArgv", func(rt *objc.Runtime) {
		rt.CPU.X[0] = argvPtrPtr
	})
	rt.RegisterSymbol("_$ss11CommandLineO4argcs5Int32VvgZ", func(rt *objc.Runtime) {
		rt.CPU.X[0] = 1
	})
	rt.RegisterSymbol("_$ss11CommandLineO10unsafeArgvSpySpys4Int8VGSgGvgZ", func(rt *objc.Runtime) {
		rt.CPU.X[0] = argvArr
	})
	rt.RegisterSymbol("_$sSS10FoundationE36_unconditionallyBridgeFromObjectiveCySSSo8NSStringCSgFZ", func(rt *objc.Runtime) {
		// Bridge NSString* (X0) into native Swift 5 String (works with both Swift stdlib & ObjC bridges)
		s := rt.GoString(rt.CPU.X[0])
		lo, hi := encodeSwiftString(rt, s)
		rt.CPU.X[0] = lo
		rt.CPU.X[1] = hi
	})

	// Additional Swift 5 ABI runtime primitives (static/stack objects, exclusivity, CoW, mangled type lookup)
	rt.RegisterSymbol("_swift_initStaticObject", func(rt *objc.Runtime) {
		meta, obj := rt.CPU.X[0], rt.CPU.X[1]
		if obj != 0 && meta != 0 {
			rt.Mem.Write64(obj, meta)
		}
		rt.CPU.X[0] = obj
	})
	rt.RegisterSymbol("_swift_initStackObject", func(rt *objc.Runtime) {
		meta, obj := rt.CPU.X[0], rt.CPU.X[1]
		if obj != 0 && meta != 0 {
			rt.Mem.Write64(obj, meta)
		}
		rt.CPU.X[0] = obj
	})
	rt.RegisterSymbol("_swift_beginAccess", func(rt *objc.Runtime) {
		// Exclusivity tracking: no-op in single-threaded emulator; clear scratch buffer safely.
		if buf := rt.CPU.X[1]; buf != 0 {
			rt.Mem.Write64(buf, 0)
			rt.Mem.Write64(buf+8, 0)
		}
	})
	rt.RegisterSymbol("_swift_endAccess", func(rt *objc.Runtime) {})
	for _, sym := range []string{
		"_swift_isUniquelyReferenced_nonNull_native",
		"_swift_isUniquelyReferencedNonObjC_nonNull",
		"_swift_isUniquelyReferenced_nonNull_bridgeObject",
		"_swift_isUniquelyReferencedNonObjC_nonNull_bridgeObject",
		"_swift_isUniquelyReferenced_native",
	} {
		rt.RegisterSymbol(sym, func(rt *objc.Runtime) {
			if rt.CPU.X[0] != 0 {
				rt.CPU.X[0] = 1
			} else {
				rt.CPU.X[0] = 0
			}
		})
	}
	for _, sym := range []string{
		"_swift_unknownObjectRetain", "_swift_unknownObjectRetain_n",
		"_swift_weakRetain", "_swift_unownedRetain", "_swift_unownedRetainStrong",
	} {
		rt.RegisterSymbol(sym, func(rt *objc.Runtime) {}) // preserves X0
	}
	for _, sym := range []string{
		"_swift_unknownObjectRelease", "_swift_unknownObjectRelease_n",
		"_swift_weakRelease", "_swift_unownedRelease", "_swift_unknownObjectWeakDestroy",
		"_swift_arrayDestroy", "_swift_slowDealloc",
	} {
		rt.RegisterSymbol(sym, func(rt *objc.Runtime) {})
	}
	rt.RegisterSymbol("_swift_slowAlloc", func(rt *objc.Runtime) {
		sz := rt.CPU.X[0]
		if sz == 0 {
			sz = 16
		}
		rt.CPU.X[0] = rt.Mem.Calloc(1, sz)
	})
	rt.RegisterSymbol("_swift_unknownObjectWeakInit", func(rt *objc.Runtime) {
		ref, val := rt.CPU.X[0], rt.CPU.X[1]
		if ref != 0 {
			rt.Mem.Write64(ref, val)
		}
		rt.CPU.X[0] = ref
	})
	rt.RegisterSymbol("_swift_unknownObjectWeakAssign", func(rt *objc.Runtime) {
		ref, val := rt.CPU.X[0], rt.CPU.X[1]
		if ref != 0 {
			rt.Mem.Write64(ref, val)
		}
		rt.CPU.X[0] = ref
	})
	rt.RegisterSymbol("_swift_unknownObjectWeakLoadStrong", func(rt *objc.Runtime) {
		if ref := rt.CPU.X[0]; ref != 0 {
			rt.CPU.X[0] = rt.Mem.Read64(ref)
		} else {
			rt.CPU.X[0] = 0
		}
	})
	swiftTypeMetaCache := map[string]uint64{}
	resolveSwiftMangled := func(rt *objc.Runtime, namePtr, nameLen uint64) uint64 {
		var mangled string
		if namePtr != 0 && nameLen > 0 && nameLen < 512 {
			mangled = string(rt.Mem.ReadBytes(namePtr, nameLen))
		}
		if m, ok := swiftTypeMetaCache[mangled]; ok {
			return m
		}
		// Try resolving Objective-C class mangling: So<len><Name>C (e.g. So14UIApplicationC)
		if strings.HasPrefix(mangled, "So") && len(mangled) > 4 {
			rest := mangled[2:]
			i := 0
			for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
				i++
			}
			if i > 0 {
				n, _ := strconv.Atoi(rest[:i])
				if n > 0 && i+n <= len(rest) {
					clsName := rest[i : i+n]
					if cls := rt.Classes[clsName]; cls != nil {
						swiftTypeMetaCache[mangled] = cls.Addr
						return cls.Addr
					}
				}
			}
		}
		meta := makeSwiftOpaqueMeta(rt, 64)
		swiftTypeMetaCache[mangled] = meta
		return meta
	}
	for _, sym := range []string{
		"_swift_getTypeByMangledNameInContext",
		"_swift_getTypeByMangledNameInContext2",
	} {
		rt.RegisterSymbol(sym, func(rt *objc.Runtime) {
			rt.CPU.X[0] = resolveSwiftMangled(rt, rt.CPU.X[0], rt.CPU.X[1])
		})
	}
	rt.RegisterSymbol("_swift_getTypeByMangledNameInContextInMetadataState", func(rt *objc.Runtime) {
		rt.CPU.X[0] = resolveSwiftMangled(rt, rt.CPU.X[1], rt.CPU.X[2])
		rt.CPU.X[1] = 0
	})

	// Additional Swift 5.9/6.0 ABI runtime symbols, assertion diagnostics & ImageIO C bridges
	swiftEmptyDict := rt.AllocDataSymbol("__swiftEmptyDictionarySingleton", 64)
	rt.Mem.Write64(swiftEmptyDict+8, 2<<32)
	swiftEmptyArr := rt.AllocDataSymbol("__swiftEmptyArrayStorage", 64)
	rt.Mem.Write64(swiftEmptyArr+8, 2<<32)
	swiftEmptySet := rt.AllocDataSymbol("__swiftEmptySetSingleton", 64)
	rt.Mem.Write64(swiftEmptySet+8, 2<<32)

	rt.RegisterSymbol("__swift_stdlib_operatingSystemVersion", func(rt *objc.Runtime) {
		// Swift OperatingSystemVersion(majorVersion: 17, minorVersion: 4, patchVersion: 0) -> X0, X1, X2
		rt.CPU.X[0] = 17
		rt.CPU.X[1] = 4
		rt.CPU.X[2] = 0
	})
	rt.RegisterSymbol("__swift_stdlib_reportUnimplementedInitializer", func(rt *objc.Runtime) {
		cls := rt.Mem.ReadCString(rt.CPU.X[0])
		initName := rt.Mem.ReadCString(rt.CPU.X[2])
		rt.Log("[swift] unimplemented initializer %s.%s", cls, initName)
	})
	var cxaGuardMu sync.Mutex
	cxaGuards := map[uint64]*darwinOnceEntry{}
	rt.RegisterSymbol("___cxa_guard_acquire", func(rt *objc.Runtime) {
		guardPtr := rt.CPU.X[0]
		if guardPtr == 0 || rt.Mem.Read8(guardPtr) != 0 {
			rt.CPU.X[0] = 0
			return
		}
		tid := threadID()
		for {
			cxaGuardMu.Lock()
			if rt.Mem.Read8(guardPtr) != 0 {
				if ent := cxaGuards[guardPtr]; ent != nil {
					ent.state = 2
					ent.ownerTID = 0
				}
				cxaGuardMu.Unlock()
				rt.CPU.X[0] = 0
				return
			}
			ent := cxaGuards[guardPtr]
			if ent == nil {
				ent = &darwinOnceEntry{}
				cxaGuards[guardPtr] = ent
			}
			if ent.state == 2 {
				cxaGuardMu.Unlock()
				rt.CPU.X[0] = 0
				return
			}
			if ent.state == 1 {
				owner := ent.ownerTID
				cxaGuardMu.Unlock()
				if owner == tid {
					rt.CPU.X[0] = 0
					return
				}
				if activeWorker != nil && rt.CPU.CallDepth == 0 {
					activeWorker.retryPC = rt.CPU.PC
					e.ParkCurrentWorker(guardPtr)
					return
				}
				progressed := false
				for round := 0; round < 512; round++ {
					cxaGuardMu.Lock()
					st := ent.state
					cxaGuardMu.Unlock()
					if st != 1 {
						progressed = true
						break
					}
					if e.PumpThreads != nil {
						e.PumpThreads(2)
					} else {
						break
					}
				}
				if progressed {
					continue
				}
				rt.CPU.X[0] = 0
				return
			}
			ent.state = 1
			ent.ownerTID = tid
			rt.Mem.Write8(guardPtr+1, 1) // Itanium/ARM64 C++ ABI in-progress guard byte
			cxaGuardMu.Unlock()
			rt.CPU.X[0] = 1
			return
		}
	})
	rt.RegisterSymbol("___cxa_guard_release", func(rt *objc.Runtime) {
		if guardPtr := rt.CPU.X[0]; guardPtr != 0 {
			cxaGuardMu.Lock()
			rt.Mem.Write8(guardPtr, 1)
			rt.Mem.Write8(guardPtr+1, 0)
			ent := cxaGuards[guardPtr]
			if ent == nil {
				ent = &darwinOnceEntry{}
				cxaGuards[guardPtr] = ent
			}
			ent.state = 2
			ent.ownerTID = 0
			cxaGuardMu.Unlock()
			wakeThreadsForCond(guardPtr, true)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("___cxa_guard_abort", func(rt *objc.Runtime) {
		if guardPtr := rt.CPU.X[0]; guardPtr != 0 {
			cxaGuardMu.Lock()
			rt.Mem.Write8(guardPtr, 0)
			rt.Mem.Write8(guardPtr+1, 0)
			if ent := cxaGuards[guardPtr]; ent != nil {
				ent.state = 0
				ent.ownerTID = 0
			}
			cxaGuardMu.Unlock()
			wakeThreadsForCond(guardPtr, true)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("___cxa_atexit", func(rt *objc.Runtime) {
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("___cxa_pure_virtual", func(rt *objc.Runtime) {
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("___cxa_deleted_virtual", func(rt *objc.Runtime) {
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("___assert_rtn", func(rt *objc.Runtime) {
		fn := rt.Mem.ReadCString(rt.CPU.X[0])
		file := rt.Mem.ReadCString(rt.CPU.X[1])
		line := rt.CPU.X[2]
		expr := rt.Mem.ReadCString(rt.CPU.X[3])
		rt.Log("[assert] %s (%s:%d): %s", fn, file, line, expr)
	})
	swiftBoxAlignAndSize := func(rt *objc.Runtime, meta uint64) (align, payloadSz uint64) {
		payloadSz = 64
		align = 16
		if meta > 0x1000 {
			if vwt := rt.Mem.Read64(meta - 8); vwt > 0x1000 {
				sz := rt.Mem.Read64(vwt + 0x40)
				st := rt.Mem.Read64(vwt + 0x48)
				if st > sz {
					sz = st
				}
				if sz > payloadSz && sz <= (16<<20) {
					payloadSz = sz
				}
				alignMask := uint64(rt.Mem.Read32(vwt+0x50) & 0xfff)
				if a := alignMask + 1; a > align && a <= 4096 && (a&(a-1)) == 0 {
					align = a
				}
			}
		}
		return align, payloadSz
	}
	rt.RegisterSymbol("_swift_allocBox", func(rt *objc.Runtime) {
		meta := rt.CPU.X[0]
		align, payloadSz := swiftBoxAlignAndSize(rt, meta)
		box := rt.Mem.Calloc(1, 16+align+payloadSz+16)
		proj := (box + 16 + align - 1) &^ (align - 1)
		rt.Mem.Write64(box, meta)
		rt.Mem.Write64(box+8, 1)
		rt.CPU.X[0] = box
		rt.CPU.X[1] = proj
	})
	rt.RegisterSymbol("_swift_projectBox", func(rt *objc.Runtime) {
		if box := rt.CPU.X[0]; box != 0 {
			align, _ := swiftBoxAlignAndSize(rt, rt.Mem.Read64(box))
			rt.CPU.X[0] = (box + 16 + align - 1) &^ (align - 1)
		}
	})
	rt.RegisterSymbol("_swift_deallocBox", func(rt *objc.Runtime) {})
	swiftClassVWT := rt.Mem.Read64(makeSwiftOpaqueMeta(rt, 8) - 8)
	rt.RegisterSymbol("_swift_allocateGenericClassMetadata", func(rt *objc.Runtime) {
		// Allocate FullMetadata<TargetClassMetadata> on 64-bit Darwin ARM64:
		// [-16]=Destructor, [-8]=VWT, [+0]=isa, [+8]=Superclass, [+16..+24]=CacheData,
		// [+32]=Data (Swift bit=2), [+40]=Flags, [+48]=InstanceSize, [+52]=InstanceAlignMask,
		// [+64]=Description (0x40), [+72]=IVarDestroyer, [+80..]=GenericArgs/VTable.
		raw := rt.Mem.Calloc(1, 288)
		meta := raw + 16
		rt.Mem.Write64(meta-16, swiftNoopFn)
		rt.Mem.Write64(meta-8, swiftClassVWT)
		rt.Mem.Write64(meta+32, 2)   // Data: Swift class bit
		rt.Mem.Write32(meta+40, 2)   // Flags: UsesSwiftRefcounting
		rt.Mem.Write32(meta+48, 128) // InstanceSize
		rt.Mem.Write16(meta+52, 7)   // InstanceAlignMask
		if desc := rt.CPU.X[0]; desc != 0 {
			rt.Mem.Write64(meta+64, desc)
		}
		rt.CPU.X[0] = meta
	})
	var swiftGenMetaMu sync.Mutex
	swiftGenMetaCache := map[[5]uint64]uint64{}
	rt.RegisterSymbol("_swift_getGenericMetadata", func(rt *objc.Runtime) {
		// MetadataResponse swift_getGenericMetadata(MetadataRequest req, const void * const *args, const TypeContextDescriptor *desc)
		argsPtr, desc := rt.CPU.X[1], rt.CPU.X[2]
		var key [5]uint64
		key[0] = desc
		if argsPtr > 0x1000 {
			// Read generic param count from Swift 5+ TypeContextDescriptor generic header:
			// Struct/Enum (28B) + InstantiationCache/Pattern (8B) -> NumParams at +36;
			// Class (44B) + InstantiationCache/Pattern (8B) -> NumParams at +52.
			nParams := 1
			if desc > 0x1000 {
				flags := rt.Mem.Read32(desc)
				if (flags & 0x80) != 0 { // IsGeneric bit in ContextDescriptorFlags
					kind := flags & 0x1f
					hdrOff := uint64(36)
					if kind == 16 { // Class
						hdrOff = 52
					}
					if sl, ok := rt.Mem.Slice(desc+hdrOff, 2); ok {
						p := int(uint16(sl[0]) | (uint16(sl[1]) << 8))
						if p >= 1 && p <= 4 {
							nParams = p
						}
					}
				}
			}
			for i := 0; i < nParams && i < 4; i++ {
				if _, ok := rt.Mem.Slice(argsPtr+uint64(i)*8, 8); ok {
					key[1+i] = rt.Mem.Read64(argsPtr + uint64(i)*8)
				}
			}
		}
		swiftGenMetaMu.Lock()
		meta, ok := swiftGenMetaCache[key]
		if !ok {
			meta = makeSwiftOpaqueMeta(rt, 64)
			rt.Mem.Write64(meta+8, desc)
			rt.Mem.Write64(meta+16, key[1])
			swiftGenMetaCache[key] = meta
		}
		swiftGenMetaMu.Unlock()
		rt.CPU.X[0] = meta
		rt.CPU.X[1] = 0
	})
	rt.RegisterSymbol("_swift_getForeignTypeMetadata", func(rt *objc.Runtime) {
		if rt.CPU.X[1] == 0 {
			rt.CPU.X[1] = makeSwiftOpaqueMeta(rt, 64)
		}
		rt.CPU.X[0] = rt.CPU.X[1]
		rt.CPU.X[1] = 0
	})
	copySwiftElements := func(rt *objc.Runtime) {
		dest, src, count, meta := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2], rt.CPU.X[3]
		if dest == 0 || src == 0 || count == 0 || dest == src {
			rt.CPU.X[0] = dest
			return
		}
		stride := uint64(8)
		if meta > 0x1000 {
			if vwt := rt.Mem.Read64(meta - 8); vwt > 0x1000 {
				if st := rt.Mem.Read64(vwt + 72); st > 0 && st <= 4096 {
					stride = st
				}
			}
		}
		data := rt.Mem.ReadBytes(src, count*stride)
		rt.Mem.WriteBytes(dest, data)
		rt.CPU.X[0] = dest
	}
	for _, sym := range []string{
		"_swift_arrayInitWithCopy",
		"_swift_arrayInitWithTakeBackToFront",
		"_swift_arrayInitWithTakeFrontToBack",
		"_swift_arrayAssignWithCopyBackToFront",
		"_swift_arrayAssignWithCopyFrontToBack",
		"_swift_arrayAssignWithTake",
	} {
		rt.RegisterSymbol(sym, copySwiftElements)
	}
	for _, sym := range []string{
		"_swift_deallocPartialClassInstance",
		"_swift_setDeallocating",
		"_swift_deletedMethodError",
	} {
		rt.RegisterSymbol(sym, func(rt *objc.Runtime) {})
	}
	rt.RegisterSymbol("_swift_errorRetain", func(rt *objc.Runtime) {
		// X0 = SwiftError* (return same pointer)
	})
	swiftErrorWT := rt.Mem.Calloc(32, 8)
	for i := uint64(0); i < 32; i++ {
		rt.Mem.Write64(swiftErrorWT+i*8, swiftNoopFn)
	}
	swiftErrorDefaultMeta := makeSwiftOpaqueMeta(rt, 64)
	rt.RegisterSymbol("_swift_getErrorValue", func(rt *objc.Runtime) {
		errBox, scratch, outTriple := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		if outTriple != 0 {
			valPtr := errBox
			meta := swiftErrorDefaultMeta
			if errBox > 0x1000 {
				valPtr = errBox + 16
			} else if scratch != 0 {
				valPtr = scratch
			}
			rt.Mem.Write64(outTriple, valPtr)
			rt.Mem.Write64(outTriple+8, meta)
			rt.Mem.Write64(outTriple+16, swiftErrorWT)
		}
	})

	// ImageIO (CGImageSource* C APIs used by iOS image metadata/avatar loaders)
	rt.RegisterSymbol("_CGImageSourceCreateWithURL", func(rt *objc.Runtime) {
		u := rt.CPU.X[0]
		if u == 0 {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = rt.AllocHostObj("CGImageSource", u)
	})
	rt.RegisterSymbol("_CGImageSourceCreateWithData", func(rt *objc.Runtime) {
		d := rt.CPU.X[0]
		if d == 0 {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = rt.AllocHostObj("CGImageSource", d)
	})
	rt.RegisterSymbol("_CGImageSourceGetCount", func(rt *objc.Runtime) {
		if rt.CPU.X[0] == 0 {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = 1
	})
	rt.RegisterSymbol("_CGImageSourceCopyPropertiesAtIndex", func(rt *objc.Runtime) {
		if rt.CPU.X[0] == 0 {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = e.MakeNSDictionary(map[string]uint64{
			"PixelWidth":  e.MakeNSNumberInt(512),
			"PixelHeight": e.MakeNSNumberInt(512),
			"Orientation": e.MakeNSNumberInt(1),
		})
	})
	rt.RegisterSymbol("_CGImageSourceCreateImageAtIndex", func(rt *objc.Runtime) {
		if rt.CPU.X[0] == 0 {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = rt.AllocHostObj("CGImage", nil)
	})

	// Darwin environment, atexit, executable path, and POSIX FD/pipe/dup primitives
	homeDir := "/var/mobile/Containers/Data/Application/WASMANY"
	bundleDir := "/var/containers/Bundle/Application/WASMANY/App.app"
	if e.VFS != nil {
		if e.VFS.HomeDir != "" {
			homeDir = e.VFS.HomeDir
		}
		if e.VFS.BundleDir != "" {
			bundleDir = e.VFS.BundleDir
		}
	}
	darwinEnv := map[string]string{
		"HOME":              homeDir,
		"CFFIXED_USER_HOME": homeDir,
		"TMPDIR":            homeDir + "/tmp",
		"PATH":              "/usr/bin:/bin",
		"LANG":              "en_US.UTF-8",
	}
	darwinEnvPtrs := map[string]uint64{}
	rt.RegisterSymbol("_getenv", func(rt *objc.Runtime) {
		k := rt.Mem.ReadCString(rt.CPU.X[0])
		val, ok := darwinEnv[k]
		if !ok {
			rt.CPU.X[0] = 0
			return
		}
		if p, exists := darwinEnvPtrs[k]; exists {
			rt.CPU.X[0] = p
			return
		}
		p := rt.Mem.Calloc(1, uint64(len(val)+1))
		_ = rt.Mem.WriteBytes(p, append([]byte(val), 0))
		darwinEnvPtrs[k] = p
		rt.CPU.X[0] = p
	})
	rt.RegisterSymbol("_setenv", func(rt *objc.Runtime) {
		k := rt.Mem.ReadCString(rt.CPU.X[0])
		v := rt.Mem.ReadCString(rt.CPU.X[1])
		overwrite := int32(rt.CPU.X[2]) != 0
		if k != "" && (overwrite || darwinEnv[k] == "") {
			darwinEnv[k] = v
			delete(darwinEnvPtrs, k)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_unsetenv", func(rt *objc.Runtime) {
		k := rt.Mem.ReadCString(rt.CPU.X[0])
		delete(darwinEnv, k)
		delete(darwinEnvPtrs, k)
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("___cxa_atexit", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_atexit", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("__NSGetExecutablePath", func(rt *objc.Runtime) {
		bufPtr, sizePtr := rt.CPU.X[0], rt.CPU.X[1]
		exeName := e.ExecutableName
		if exeName == "" {
			exeName = "App"
		}
		execPath := bundleDir + "/" + exeName
		need := uint32(len(execPath) + 1)
		if sizePtr == 0 {
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		capBytes := rt.Mem.Read32(sizePtr)
		if bufPtr == 0 || capBytes < need {
			rt.Mem.Write32(sizePtr, need)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		_ = rt.Mem.WriteBytes(bufPtr, append([]byte(execPath), 0))
		rt.CPU.X[0] = 0
	})

	e.initPosixState()
	fdMu := &e.posixMu
	fdTable := e.posixFDs
	allocFD := func(entry *darwinFD) int32 {
		return e.allocPosixFDLocked(entry)
	}
	writeDarwinStat := func(statPtr uint64, size int64, isDir bool) {
		if statPtr == 0 {
			return
		}
		// Darwin ARM64 struct stat (144 bytes): st_mode@4 (uint16), st_nlink@6 (uint16), st_size@96 (int64), st_blksize@112 (int32)
		for off := uint64(0); off < 144; off += 8 {
			rt.Mem.Write64(statPtr+off, 0)
		}
		mode := uint16(0100644)
		if isDir {
			mode = uint16(0040755)
		}
		rt.Mem.Write16(statPtr+4, mode)
		rt.Mem.Write16(statPtr+6, 1)
		rt.Mem.Write64(statPtr+96, uint64(size))
		rt.Mem.Write32(statPtr+112, 4096)
	}
	rt.RegisterSymbol("_CCRandomGenerateBytes", func(rt *objc.Runtime) {
		bufPtr, count := rt.CPU.X[0], rt.CPU.X[1]
		if bufPtr != 0 && count > 0 && count <= 1<<20 {
			tmp := make([]byte, count)
			_, _ = crand.Read(tmp)
			_ = rt.Mem.WriteBytes(bufPtr, tmp)
		}
		rt.CPU.X[0] = 0 // kCCSuccess
	})

	// Darwin Mach-O Thread Local Variables (__tlv_bootstrap), isolated per-thread!
	var tlvTemplate []byte
	var tlvSize uint64
	tlvInitialized := false
	tlvByThread := map[uint64]uint64{}
	tlvFallbackByThread := map[uint64]map[uint64]uint64{}
	ensureTLVForThread := func(tid uint64) uint64 {
		if !tlvInitialized {
			tlvInitialized = true
			var tdAddr, tdSize, tbSize uint64
			if rt.Img != nil {
				for k, sec := range rt.Img.Sections {
					if strings.HasSuffix(k, ",__thread_data") {
						tdAddr = sec.Addr
						tdSize = sec.Size
					} else if strings.HasSuffix(k, ",__thread_bss") {
						tbSize += sec.Size
					}
				}
			}
			tlvSize = tdSize + tbSize
			if tlvSize < 65536 {
				tlvSize = 65536
			}
			if tdAddr != 0 && tdSize > 0 {
				tlvTemplate = append([]byte(nil), rt.Mem.ReadBytes(tdAddr, tdSize)...)
			}
		}
		if base, ok := tlvByThread[tid]; ok {
			return base
		}
		base := rt.Mem.Calloc(1, tlvSize+4096)
		if len(tlvTemplate) > 0 {
			_ = rt.Mem.WriteBytes(base, tlvTemplate)
		}
		tlvByThread[tid] = base
		return base
	}
	rt.RegisterSymbol("__tlv_bootstrap", func(rt *objc.Runtime) {
		base := ensureTLVForThread(threadID())
		desc := rt.CPU.X[0]
		if desc == 0 {
			rt.CPU.X[0] = base
			return
		}
		off := rt.Mem.Read64(desc + 16)
		if off < tlvSize {
			rt.CPU.X[0] = base + off
			return
		}
		fb := tlvFallbackByThread[threadID()]
		if fb == nil {
			fb = map[uint64]uint64{}
			tlvFallbackByThread[threadID()] = fb
		}
		if p, ok := fb[desc]; ok {
			rt.CPU.X[0] = p
			return
		}
		p := rt.Mem.Calloc(1, 4096)
		fb[desc] = p
		rt.CPU.X[0] = p
	})

	// Swift Dispatch wrappers
	rt.RegisterSymbol("_$sSo17OS_dispatch_queueC8DispatchE6global3qosAbC0D3QoSV0G6SClassO_tFZ", getGlobalQueue)
	rt.RegisterSymbol("_$sSo17OS_dispatch_queueC8DispatchE5label3qos10attributes20autoreleaseFrequency6targetABSS_AC0D3QoSVAbCE10AttributesVAbCE011AutoreleaseI0OABSgtcfC", func(rt *objc.Runtime) {
		label := decodeSwiftString(rt, rt.CPU.X[0], rt.CPU.X[1])
		rt.CPU.X[0] = rt.AllocHostObj("OS_dispatch_queue", label)
	})
	rt.RegisterSymbol("_$sSo18OS_dispatch_sourceC8DispatchE14makeReadSource14fileDescriptor5queueSo0a1_b1_C5_read_ps5Int32V_So0a1_b1_J0CSgtFZ", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.Mem.Calloc(1, 32)
	})
	rt.RegisterSymbol("_$s8Dispatch0A3QoSV11unspecifiedACvgZ", func(rt *objc.Runtime) {
		if rt.CPU.X[8] != 0 {
			rt.Mem.Write64(rt.CPU.X[8], 0)
			rt.Mem.Write64(rt.CPU.X[8]+8, 0)
		}
		rt.CPU.X[0] = 0
		rt.CPU.X[1] = 0
	})
	rt.RegisterSymbol("_$sSo17OS_dispatch_queueC8DispatchE4mainABvgZ", func(rt *objc.Runtime) {
		rt.CPU.X[0] = e.MainQueueAddr
	})
	rt.RegisterSymbol("_$sSo17OS_dispatch_queueC8DispatchE5async5group3qos5flags7executeySo0a1_b1_F0CSg_AC0D3QoSVAC0D13WorkItemFlagsVyyXBtF", func(rt *objc.Runtime) {
		groupPtr := rt.CPU.X[0]
		block := rt.CopyBlock(rt.CPU.X[3])
		queue := rt.CPU.X[20]
		if block == 0 {
			return
		}
		g := getGroup(groupPtr)
		if g != nil {
			g.Count++
		}
		task := objc.DispatchTask{Fn: func() {
			rt.InvokeBlock(block)
			if g != nil {
				if g.Count > 0 {
					g.Count--
				}
				flushGroup(g)
			}
		}}
		enqueue(queue, task)
	})
	rt.RegisterSymbol("_$sSo17OS_dispatch_groupC8DispatchE6notify3qos5flags5queue7executeyAC0D3QoSV_AC0D13WorkItemFlagsVSo0a1_b1_H0CyyXBtF", func(rt *objc.Runtime) {
		g := getGroup(rt.CPU.X[20])
		notifyGroup(g, rt.CPU.X[2], rt.CopyBlock(rt.CPU.X[3]))
	})
	rt.RegisterSymbol("_$ss10SetAlgebraPyxqd__ncSTRd__7ElementQyd__ACRtzlufCTj", func(rt *objc.Runtime) {
		// Initialize empty OptionSet / SetAlgebra value in indirect result X8 (if present) or X0.
		if rt.CPU.X[8] != 0 {
			rt.Mem.Write64(rt.CPU.X[8], 0)
		}
		rt.CPU.X[0] = 0
	})
	for _, sym := range []string{
		"_$sSo18OS_dispatch_sourceP8DispatchE15setEventHandler3qos5flags7handleryAC0D3QoSV_AC0D13WorkItemFlagsVyyXBSgtF",
		"_$sSo18OS_dispatch_sourceP8DispatchE16setCancelHandler3qos5flags7handleryAC0D3QoSV_AC0D13WorkItemFlagsVyyXBSgtF",
		"_$sSo18OS_dispatch_sourceP8DispatchE6resumeyyF",
		"_$sSo18OS_dispatch_sourceP8DispatchE6cancelyyF",
	} {
		rt.RegisterSymbol(sym, func(rt *objc.Runtime) {})
	}

	// POSIX filesystem syscalls backed by e.VFS
	files := &darwinFileIO{env: e}
	rt.RegisterSymbol("_mkdir", func(rt *objc.Runtime) {
		p := rt.Mem.ReadCString(rt.CPU.X[0])
		if p == "" || e.VFS == nil {
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if !strings.HasPrefix(p, "/") {
			p = homeDir + "/" + p
		}
		e.VFS.MkdirAll(p)
		rt.CPU.X[0] = 0
	})
	openFn := func(rt *objc.Runtime) {
		fdMu.Lock()
		defer fdMu.Unlock()
		files.open(rt, rt.Mem.ReadCString(rt.CPU.X[0]), int32(rt.CPU.X[1]))
	}
	rt.RegisterSymbol("_open", openFn)
	rt.RegisterSymbol("_open$NOCANCEL", openFn)
	writeDarwinCharDevStat := func(statPtr uint64) {
		if statPtr == 0 {
			return
		}
		for off := uint64(0); off < 144; off += 8 {
			rt.Mem.Write64(statPtr+off, 0)
		}
		rt.Mem.Write16(statPtr+4, 0020666) // S_IFCHR | 0666
		rt.Mem.Write16(statPtr+6, 1)
		rt.Mem.Write32(statPtr+24, (14<<24)|1) // st_rdev (Darwin random major 14, minor 1)
		rt.Mem.Write32(statPtr+112, 4096)
	}
	statPathFn := func(rt *objc.Runtime) {
		p := rt.Mem.ReadCString(rt.CPU.X[0])
		stPtr := rt.CPU.X[1]
		if p == "" || e.VFS == nil {
			rt.Mem.Write32(e.errnoAddr, 2)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if !strings.HasPrefix(p, "/") {
			p = homeDir + "/" + p
		}
		if cleanDev := path.Clean(p); cleanDev == "/dev/urandom" || cleanDev == "/dev/random" {
			writeDarwinCharDevStat(stPtr)
			rt.CPU.X[0] = 0
			return
		}
		exists, isDir := e.VFS.Exists(p)
		if !exists {
			rt.Mem.Write32(e.errnoAddr, 2)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		var sz int64
		if !isDir {
			sz, _ = e.VFS.StatSize(p)
		}
		writeDarwinStat(stPtr, sz, isDir)
		rt.CPU.X[0] = 0
	}
	rt.RegisterSymbol("_stat", statPathFn)
	rt.RegisterSymbol("_lstat", statPathFn)
	rt.RegisterSymbol("_fstat", func(rt *objc.Runtime) {
		fdMu.Lock()
		defer fdMu.Unlock()
		ent := fdTable[int32(rt.CPU.X[0])]
		if ent == nil {
			files.result(rt, 0, darwinEBADF)
			return
		}
		if ent.kind == "urandom" {
			writeDarwinCharDevStat(rt.CPU.X[1])
			rt.CPU.X[0] = 0
			return
		}
		var size int64
		if ent.kind == "file" {
			var err error
			size, err = files.size(ent)
			if err != nil {
				files.result(rt, 0, darwinFileError(err))
				return
			}
		}
		writeDarwinStat(rt.CPU.X[1], size, ent.kind == "dir")
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_lseek", func(rt *objc.Runtime) {
		fdMu.Lock()
		defer fdMu.Unlock()
		files.seek(rt, fdTable[int32(rt.CPU.X[0])])
	})
	rt.RegisterSymbol("_ftruncate", func(rt *objc.Runtime) {
		fdMu.Lock()
		defer fdMu.Unlock()
		files.truncate(rt, fdTable[int32(rt.CPU.X[0])])
	})
	for _, spec := range []struct {
		name  string
		write bool
	}{
		{"_pread", false}, {"_pread$NOCANCEL", false}, {"___pread_nocancel", false},
		{"_pwrite", true}, {"_pwrite$NOCANCEL", true}, {"___pwrite_nocancel", true},
	} {
		rt.RegisterSymbol(spec.name, func(rt *objc.Runtime) {
			fdMu.Lock()
			defer fdMu.Unlock()
			files.transfer(rt, fdTable[int32(rt.CPU.X[0])], spec.write, true)
		})
	}
	for _, name := range []string{"_fstatfs", "_fstatfs$INODE64", "_fstatfs64"} {
		rt.RegisterSymbol(name, func(rt *objc.Runtime) {
			fdMu.Lock()
			defer fdMu.Unlock()
			files.statFS(rt, fdTable[int32(rt.CPU.X[0])])
		})
	}
	rt.RegisterSymbol("_fsync", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_unlink", func(rt *objc.Runtime) {
		fdMu.Lock()
		defer fdMu.Unlock()
		err := files.unlink(rt.Mem.ReadCString(rt.CPU.X[0]))
		files.result(rt, 0, darwinFileError(err))
	})
	rt.RegisterSymbol("_rename", func(rt *objc.Runtime) {
		fdMu.Lock()
		defer fdMu.Unlock()
		err := files.rename(rt.Mem.ReadCString(rt.CPU.X[0]), rt.Mem.ReadCString(rt.CPU.X[1]))
		files.result(rt, 0, darwinFileError(err))
	})
	rt.RegisterSymbol("_pipe", func(rt *objc.Runtime) {
		fdsPtr := rt.CPU.X[0]
		if fdsPtr == 0 {
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		p := &darwinPipe{}
		fdMu.Lock()
		rfd := allocFD(&darwinFD{kind: "pipe-r", pipe: p})
		wfd := allocFD(&darwinFD{kind: "pipe-w", pipe: p})
		fdMu.Unlock()
		rt.Mem.Write32(fdsPtr, uint32(rfd))
		rt.Mem.Write32(fdsPtr+4, uint32(wfd))
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_socketpair", func(rt *objc.Runtime) {
		svPtr := rt.CPU.X[3]
		if svPtr == 0 {
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		p := &darwinPipe{}
		fdMu.Lock()
		fd0 := allocFD(&darwinFD{kind: "pipe-r", pipe: p})
		fd1 := allocFD(&darwinFD{kind: "pipe-w", pipe: p})
		fdMu.Unlock()
		rt.Mem.Write32(svPtr, uint32(fd0))
		rt.Mem.Write32(svPtr+4, uint32(fd1))
		rt.CPU.X[0] = 0
	})

	condWaitFn := func(rt *objc.Runtime) {
		condAddr := rt.CPU.X[0]
		rt.CPU.X[0] = 0
		if activeWorker != nil {
			c := condAddr
			if c <= 1 {
				c = 2
			}
			e.ParkCurrentWorker(c)
		}
	}
	rt.RegisterSymbol("_pthread_cond_wait", condWaitFn)
	rt.RegisterSymbol("_pthread_cond_timedwait", condWaitFn)
	rt.RegisterSymbol("_pthread_cond_timedwait_relative_np", condWaitFn)
	rt.RegisterSymbol("_pthread_cond_init", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_pthread_cond_destroy", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_pthread_cond_signal", func(rt *objc.Runtime) {
		wakeThreadsForCond(rt.CPU.X[0], false)
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_pthread_cond_broadcast", func(rt *objc.Runtime) {
		wakeThreadsForCond(rt.CPU.X[0], true)
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_sysconf", func(rt *objc.Runtime) {
		switch int32(rt.CPU.X[0]) {
		case 29: // _SC_PAGESIZE
			rt.CPU.X[0] = 16384
		case 57, 58: // _SC_NPROCESSORS_CONF / _SC_NPROCESSORS_ONLN
			rt.CPU.X[0] = 4
		case 5: // _SC_OPEN_MAX
			rt.CPU.X[0] = 1024
		default:
			rt.CPU.X[0] = 4096
		}
	})
	flockMap := map[string]map[int32]int{} // path -> fd -> LOCK_SH(1)|LOCK_EX(2)
	releaseDarwinLocks := func(fd int32) {
		for p, m := range flockMap {
			if _, ok := m[fd]; ok {
				delete(m, fd)
				if len(m) == 0 {
					delete(flockMap, p)
				}
			}
		}
	}
	closeDarwinFD := func(ent *darwinFD) {
		if ent == nil {
			return
		}
		if ent.sock != nil {
			ent.sock.Close()
		}
		if ent.pipe != nil && ent.kind == "pipe-w" {
			ent.pipe.mu.Lock()
			ent.pipe.closed = true
			ent.pipe.readGen++
			ent.pipe.mu.Unlock()
			wakeThreadsForCond(1, true)
		}
	}
	rt.RegisterSymbol("_dup", func(rt *objc.Runtime) {
		oldFD := int32(rt.CPU.X[0])
		if oldFD < 0 {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		fdMu.Lock()
		ent := fdTable[oldFD]
		if ent == nil {
			fdMu.Unlock()
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		ent.retain()
		nfd := e.allocPosixFDFromLocked(0, ent)
		fdMu.Unlock()
		rt.CPU.X[0] = uint64(int64(nfd))
	})
	rt.RegisterSymbol("_dup2", func(rt *objc.Runtime) {
		oldFD, newFD := int32(rt.CPU.X[0]), int32(rt.CPU.X[1])
		if oldFD < 0 || newFD < 0 {
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		fdMu.Lock()
		ent := fdTable[oldFD]
		if ent == nil {
			fdMu.Unlock()
			e.setDarwinErrno(darwinEBADF)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if oldFD == newFD {
			fdMu.Unlock()
			rt.CPU.X[0] = uint64(int64(newFD))
			return
		}
		var closePrev *darwinFD
		if prev := fdTable[newFD]; prev != nil {
			delete(fdTable, newFD)
			releaseDarwinLocks(newFD)
			if prev.release() {
				closePrev = prev
			}
		}
		ent.retain()
		fdTable[newFD] = ent
		for fdTable[e.nextPosixFD] != nil {
			e.nextPosixFD++
		}
		fdMu.Unlock()
		if closePrev != nil {
			closeDarwinFD(closePrev)
		}
		rt.CPU.X[0] = uint64(int64(newFD))
	})
	rt.RegisterSymbol("_close", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		fdMu.Lock()
		ent := fdTable[fd]
		var last bool
		if ent != nil {
			delete(fdTable, fd)
			releaseDarwinLocks(fd)
			last = ent.release()
		}
		fdMu.Unlock()
		if last {
			closeDarwinFD(ent)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_write", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		bufPtr, count := rt.CPU.X[1], rt.CPU.X[2]
		fdMu.Lock()
		ent := fdTable[fd]
		if ent != nil && (ent.kind == "file" || ent.kind == "dir") {
			files.transfer(rt, ent, true, false)
			fdMu.Unlock()
			return
		}
		fdMu.Unlock()
		if count == 0 || bufPtr == 0 {
			rt.CPU.X[0] = 0
			return
		}
		if count > 1<<20 {
			count = 1 << 20
		}
		data := rt.Mem.ReadBytes(bufPtr, count)
		if ent != nil && ent.sock != nil {
			n, errno := e.socketWrite(ent.sock, data, "", 0)
			if errno != 0 {
				e.setDarwinErrno(errno)
				rt.CPU.X[0] = ^uint64(0)
				return
			}
			rt.CPU.X[0] = uint64(n)
			return
		}
		if ent != nil && ent.pipe != nil {
			ent.pipe.mu.Lock()
			if len(ent.pipe.buf) < 1<<20 {
				ent.pipe.buf = append(ent.pipe.buf, data...)
				ent.pipe.readGen++
			}
			ent.pipe.mu.Unlock()
			wakeThreadsForCond(1, true)
		}
		if fd == 1 || fd == 2 || (ent != nil && (ent.kind == "stdout" || ent.kind == "stderr")) {
			s := strings.TrimRight(string(data), "\r\n")
			if s != "" {
				rt.Log("[stdio/%d] %s", fd, s)
			}
		}
		rt.CPU.X[0] = count
	})
	rt.RegisterSymbol("_read", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		bufPtr, count := rt.CPU.X[1], rt.CPU.X[2]
		fdMu.Lock()
		ent := fdTable[fd]
		if ent != nil && (ent.kind == "file" || ent.kind == "dir") {
			files.transfer(rt, ent, false, false)
			fdMu.Unlock()
			return
		}
		fdMu.Unlock()
		if count == 0 || bufPtr == 0 {
			rt.CPU.X[0] = 0
			return
		}
		if ent != nil && ent.kind == "urandom" {
			n := count
			if n > 1<<20 {
				n = 1 << 20
			}
			tmp := make([]byte, n)
			_, _ = crand.Read(tmp)
			_ = rt.Mem.WriteBytes(bufPtr, tmp)
			rt.CPU.X[0] = n
			return
		}
		if ent != nil && ent.sock != nil {
			out, _, _, errno, eof := e.socketRead(ent.sock, int(count), (ent.flags&darwinONonBlock) != 0)
			if errno != 0 {
				e.setDarwinErrno(errno)
				rt.CPU.X[0] = ^uint64(0)
				return
			}
			if eof && len(out) == 0 {
				rt.CPU.X[0] = 0
				return
			}
			_ = rt.Mem.WriteBytes(bufPtr, out)
			rt.CPU.X[0] = uint64(len(out))
			return
		}
		if ent != nil && ent.pipe != nil {
			ent.pipe.mu.Lock()
			n := len(ent.pipe.buf)
			if uint64(n) > count {
				n = int(count)
			}
			var chunk []byte
			if n > 0 {
				chunk = append([]byte(nil), ent.pipe.buf[:n]...)
				ent.pipe.buf = ent.pipe.buf[n:]
			}
			ent.pipe.mu.Unlock()
			if n > 0 {
				_ = rt.Mem.WriteBytes(bufPtr, chunk)
				rt.CPU.X[0] = uint64(n)
				return
			}
			ent.pipe.mu.Lock()
			pClosed := ent.pipe.closed
			ent.pipe.mu.Unlock()
			if !pClosed && (ent.flags&darwinONonBlock) != 0 {
				e.setDarwinErrno(darwinEAGAIN)
				rt.CPU.X[0] = ^uint64(0)
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_fcntl", func(rt *objc.Runtime) {
		fd, cmd := int32(rt.CPU.X[0]), int32(rt.CPU.X[1])
		// Apple ARM64 ABI passes variadic arguments on the stack at [SP], not in X2.
		varArg := rt.Mem.Read64(rt.CPU.SP)
		fdMu.Lock()
		ent := fdTable[fd]
		if cmd == 0 || cmd == 67 { // F_DUPFD (0) / Darwin F_DUPFD_CLOEXEC (67)
			minFD := int32(varArg)
			if fd < 0 || ent == nil {
				fdMu.Unlock()
				e.setDarwinErrno(darwinEBADF)
				rt.CPU.X[0] = ^uint64(0)
				return
			}
			if minFD < 0 {
				fdMu.Unlock()
				e.setDarwinErrno(darwinEINVAL)
				rt.CPU.X[0] = ^uint64(0)
				return
			}
			ent.retain()
			nfd := e.allocPosixFDFromLocked(minFD, ent)
			fdMu.Unlock()
			rt.CPU.X[0] = uint64(int64(nfd))
			return
		}
		if cmd == 3 && ent != nil { // F_GETFL
			f := ent.flags
			fdMu.Unlock()
			rt.CPU.X[0] = uint64(int64(f))
			return
		}
		if cmd == 4 && ent != nil { // F_SETFL
			flags := int32(varArg)
			ent.flags = flags&^darwinAccessMask | ent.flags&darwinAccessMask
			if ent.sock != nil {
				nb := (ent.flags & darwinONonBlock) != 0
				ent.sock.mu.Lock()
				ent.sock.nonBlock = nb
				ent.sock.mu.Unlock()
			}
		}
		if (cmd == 7 || cmd == 8 || cmd == 9) && ent != nil && ent.path != "" { // Darwin F_GETLK=7, F_SETLK=8, F_SETLKW=9
			flPtr := varArg
			if flPtr != 0 {
				// Darwin struct flock: l_start(0..8), l_len(8..16), l_pid(16..20), l_type(20..22), l_whence(22..24)
				// Darwin F_RDLCK=1, F_UNLCK=2, F_WRLCK=3
				ltype := int16(rt.Mem.Read16(flPtr + 20))
				m := flockMap[ent.path]
				if cmd == 7 { // F_GETLK
					conflict := false
					for otherFD, otherMode := range m {
						if otherFD == fd {
							continue
						}
						if ltype == 3 || otherMode == 2 {
							rt.Mem.Write32(flPtr+16, 1000)
							if otherMode == 2 {
								rt.Mem.Write16(flPtr+20, 3)
							} else {
								rt.Mem.Write16(flPtr+20, 1)
							}
							conflict = true
							break
						}
					}
					if !conflict {
						rt.Mem.Write16(flPtr+20, 2) // F_UNLCK
					}
				} else if ltype == 2 { // F_UNLCK
					if m != nil {
						delete(m, fd)
						if len(m) == 0 {
							delete(flockMap, ent.path)
						}
					}
				} else {
					wantMode := 1
					if ltype == 3 {
						wantMode = 2
					}
					conflict := false
					for otherFD, otherMode := range m {
						if otherFD != fd && (wantMode == 2 || otherMode == 2) {
							conflict = true
							break
						}
					}
					if conflict {
						fdMu.Unlock()
						rt.CPU.X[0] = ^uint64(0)
						return
					}
					if flockMap[ent.path] == nil {
						flockMap[ent.path] = map[int32]int{}
					}
					flockMap[ent.path][fd] = wantMode
				}
			}
		}
		fdMu.Unlock()
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_flock", func(rt *objc.Runtime) {
		fd, op := int32(rt.CPU.X[0]), int(rt.CPU.X[1])
		mode := op & (1 | 2 | 8)
		fdMu.Lock()
		ent := fdTable[fd]
		if ent == nil {
			fdMu.Unlock()
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		p := ent.path
		if p == "" {
			fdMu.Unlock()
			rt.CPU.X[0] = 0
			return
		}
		if mode == 8 { // LOCK_UN
			if m := flockMap[p]; m != nil {
				delete(m, fd)
				if len(m) == 0 {
					delete(flockMap, p)
				}
			}
			fdMu.Unlock()
			rt.CPU.X[0] = 0
			return
		}
		if mode != 1 && mode != 2 {
			fdMu.Unlock()
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		for otherFD, otherMode := range flockMap[p] {
			if otherFD != fd && (mode == 2 || otherMode == 2) {
				fdMu.Unlock()
				rt.CPU.X[0] = ^uint64(0)
				return
			}
		}
		if flockMap[p] == nil {
			flockMap[p] = map[int32]int{}
		}
		flockMap[p][fd] = mode
		fdMu.Unlock()
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_isatty", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	realpathFn := func(rt *objc.Runtime) {
		inPath := rt.Mem.ReadCString(rt.CPU.X[0])
		outPtr := rt.CPU.X[1]
		if inPath == "" {
			rt.CPU.X[0] = 0
			return
		}
		cleaned := inPath
		if !strings.HasPrefix(cleaned, "/") {
			cleaned = homeDir + "/" + cleaned
		}
		if outPtr == 0 {
			outPtr = rt.Mem.Calloc(1, uint64(len(cleaned)+1))
		}
		_ = rt.Mem.WriteBytes(outPtr, append([]byte(cleaned), 0))
		rt.CPU.X[0] = outPtr
	}
	rt.RegisterSymbol("_realpath", realpathFn)
	rt.RegisterSymbol("_realpath$DARWIN_EXTSN", realpathFn)
	rt.RegisterSymbol("_getcwd", func(rt *objc.Runtime) {
		bufPtr, sz := rt.CPU.X[0], rt.CPU.X[1]
		cwd := homeDir
		if bufPtr == 0 {
			sz = uint64(len(cwd) + 1)
			bufPtr = rt.Mem.Calloc(1, sz)
		}
		if sz == 0 || uint64(len(cwd)+1) > sz {
			rt.Mem.Write32(e.errnoAddr, 34) // ERANGE
			rt.CPU.X[0] = 0
			return
		}
		_ = rt.Mem.WriteBytes(bufPtr, append([]byte(cwd), 0))
		rt.CPU.X[0] = bufPtr
	})
	rt.RegisterSymbol("_strerror_r", func(rt *objc.Runtime) {
		errNum, bufPtr, buflen := int32(rt.CPU.X[0]), rt.CPU.X[1], rt.CPU.X[2]
		msg := "errno " + strconv.Itoa(int(errNum))
		if bufPtr != 0 && buflen > 1 {
			if uint64(len(msg)+1) > buflen {
				msg = msg[:buflen-1]
			}
			_ = rt.Mem.WriteBytes(bufPtr, append([]byte(msg), 0))
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_access", func(rt *objc.Runtime) {
		p := rt.Mem.ReadCString(rt.CPU.X[0])
		if cleanDev := path.Clean(p); cleanDev == "/dev/urandom" || cleanDev == "/dev/random" {
			rt.CPU.X[0] = 0
			return
		}
		if p != "" && e.VFS != nil {
			if !strings.HasPrefix(p, "/") {
				p = homeDir + "/" + p
			}
			if ok, _ := e.VFS.Exists(p); ok {
				rt.CPU.X[0] = 0
				return
			}
		}
		rt.Mem.Write32(e.errnoAddr, 2)
		rt.CPU.X[0] = ^uint64(0)
	})
	rt.RegisterSymbol("_chmod", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_fchmod", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_rmdir", func(rt *objc.Runtime) {
		p := rt.Mem.ReadCString(rt.CPU.X[0])
		if p != "" && e.VFS != nil {
			if !strings.HasPrefix(p, "/") {
				p = homeDir + "/" + p
			}
			e.VFS.Remove(p)
		}
		rt.CPU.X[0] = 0
	})

	type darwinDir struct {
		path    string
		fd      int32
		entries []VFSEntry
		idx     int
		dirent  uint64
	}
	var dirMu sync.Mutex
	openDirs := map[uint64]*darwinDir{}
	openDirPath := func(p string) uint64 {
		if p == "" || e.VFS == nil {
			rt.Mem.Write32(e.errnoAddr, 2)
			return 0
		}
		if !strings.HasPrefix(p, "/") {
			p = homeDir + "/" + p
		}
		exists, isDir := e.VFS.Exists(p)
		if !exists {
			rt.Mem.Write32(e.errnoAddr, 2) // ENOENT
			return 0
		}
		if !isDir {
			rt.Mem.Write32(e.errnoAddr, 20) // ENOTDIR
			return 0
		}
		fdMu.Lock()
		dfd := allocFD(&darwinFD{kind: "dir", path: p})
		fdMu.Unlock()
		handle := rt.Mem.Calloc(1, 32)
		dirent := rt.Mem.Calloc(1, 1088)
		dirMu.Lock()
		openDirs[handle] = &darwinDir{path: p, fd: dfd, entries: e.VFS.ListEntries(p), dirent: dirent}
		dirMu.Unlock()
		return handle
	}
	rt.RegisterSymbol("_dirfd", func(rt *objc.Runtime) {
		dirMu.Lock()
		d := openDirs[rt.CPU.X[0]]
		dirMu.Unlock()
		if d == nil {
			rt.Mem.Write32(e.errnoAddr, 22)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		rt.CPU.X[0] = uint64(int64(d.fd))
	})
	rt.RegisterSymbol("_opendir", func(rt *objc.Runtime) {
		rt.CPU.X[0] = openDirPath(rt.Mem.ReadCString(rt.CPU.X[0]))
	})
	rt.RegisterSymbol("_fdopendir", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		fdMu.Lock()
		ent := fdTable[fd]
		fdMu.Unlock()
		if ent == nil || ent.path == "" {
			rt.Mem.Write32(e.errnoAddr, 9)
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = openDirPath(ent.path)
	})
	writeDarwinDirent := func(buf uint64, ent VFSEntry, ino uint64) {
		// Darwin 64-bit struct dirent: d_ino@0(8), d_seekoff@8(8), d_reclen@16(2), d_namlen@18(2), d_type@20(1), d_name@21
		name := ent.Name
		if len(name) > 255 {
			name = name[:255]
		}
		dtype := uint8(8) // DT_REG
		if ent.IsDir {
			dtype = 4 // DT_DIR
		}
		reclen := uint16((21 + len(name) + 1 + 7) &^ 7)
		rt.Mem.Write64(buf+0, ino)
		rt.Mem.Write64(buf+8, ino)
		rt.Mem.Write16(buf+16, reclen)
		rt.Mem.Write16(buf+18, uint16(len(name)))
		rt.Mem.Write8(buf+20, dtype)
		_ = rt.Mem.WriteBytes(buf+21, append([]byte(name), 0))
	}
	rt.RegisterSymbol("_readdir", func(rt *objc.Runtime) {
		h := rt.CPU.X[0]
		dirMu.Lock()
		d := openDirs[h]
		if d == nil || d.idx >= len(d.entries) {
			dirMu.Unlock()
			rt.CPU.X[0] = 0
			return
		}
		ent := d.entries[d.idx]
		d.idx++
		ino := uint64(1000 + d.idx)
		buf := d.dirent
		dirMu.Unlock()
		writeDarwinDirent(buf, ent, ino)
		rt.CPU.X[0] = buf
	})
	rt.RegisterSymbol("_readdir_r", func(rt *objc.Runtime) {
		h, entryPtr, resPtr := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		dirMu.Lock()
		d := openDirs[h]
		if d == nil || d.idx >= len(d.entries) {
			dirMu.Unlock()
			if resPtr != 0 {
				rt.Mem.Write64(resPtr, 0)
			}
			rt.CPU.X[0] = 0
			return
		}
		ent := d.entries[d.idx]
		d.idx++
		ino := uint64(1000 + d.idx)
		dirMu.Unlock()
		if entryPtr != 0 {
			writeDarwinDirent(entryPtr, ent, ino)
		}
		if resPtr != 0 {
			rt.Mem.Write64(resPtr, entryPtr)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_closedir", func(rt *objc.Runtime) {
		h := rt.CPU.X[0]
		dirMu.Lock()
		delete(openDirs, h)
		dirMu.Unlock()
		rt.CPU.X[0] = 0
	})

	e.RegisterBSDNetworking(homeDir)
}

func gzipCompress(data []byte) []byte {
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	_, _ = w.Write(data)
	_ = w.Close()
	return out.Bytes()
}

func gzipDecompress(data []byte) []byte {
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	defer r.Close()
	b, _ := io.ReadAll(r)
	return b
}
