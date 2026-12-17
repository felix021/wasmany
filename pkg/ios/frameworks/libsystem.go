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
	"hash"
	"hash/crc32"
	"io"
	"math"
	"math/rand"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/felix021/wasmany/pkg/ios/arm64"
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
	rt.RegisterSymbol("_posix_memalign", func(rt *objc.Runtime) {
		outPtr, size := rt.CPU.X[0], rt.CPU.X[2]
		p := rt.Mem.Malloc(size)
		if outPtr != 0 {
			rt.Mem.Write64(outPtr, p)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_malloc_size", func(rt *objc.Runtime) {
		rt.CPU.X[0] = 64
	})

	// Memory copy/set/cmp
	rt.RegisterSymbol("_memcpy", func(rt *objc.Runtime) {
		dst, src, n := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		if n > 0 {
			if b := rt.Mem.ReadBytes(src, n); b != nil {
				rt.Mem.WriteBytes(dst, b)
			}
		}
		rt.CPU.X[0] = dst
	})
	rt.RegisterSymbol("_memmove", func(rt *objc.Runtime) {
		dst, src, n := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		if n > 0 {
			if b := rt.Mem.ReadBytes(src, n); b != nil {
				rt.Mem.WriteBytes(dst, b)
			}
		}
		rt.CPU.X[0] = dst
	})
	rt.RegisterSymbol("_memset", func(rt *objc.Runtime) {
		dst, ch, n := rt.CPU.X[0], byte(rt.CPU.X[1]), rt.CPU.X[2]
		if sl, ok := rt.Mem.Slice(dst, n); ok {
			for i := range sl {
				sl[i] = ch
			}
		}
		rt.CPU.X[0] = dst
	})
	rt.RegisterSymbol("_bzero", func(rt *objc.Runtime) {
		dst, n := rt.CPU.X[0], rt.CPU.X[1]
		if sl, ok := rt.Mem.Slice(dst, n); ok {
			clear(sl)
		}
	})
	rt.RegisterSymbol("_memcmp", func(rt *objc.Runtime) {
		a, b, n := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		ba := rt.Mem.ReadBytes(a, n)
		bb := rt.Mem.ReadBytes(b, n)
		rt.CPU.X[0] = uint64(int64(bytes.Compare(ba, bb)))
	})

	// C Strings
	rt.RegisterSymbol("_strlen", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(len(rt.Mem.ReadCString(rt.CPU.X[0])))
	})
	rt.RegisterSymbol("_strcmp", func(rt *objc.Runtime) {
		a := rt.Mem.ReadCString(rt.CPU.X[0])
		b := rt.Mem.ReadCString(rt.CPU.X[1])
		rt.CPU.X[0] = uint64(int64(strings.Compare(a, b)))
	})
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
	rt.RegisterSymbol("_arc4random", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(rand.Uint32())
	})
	rt.RegisterSymbol("_arc4random_uniform", func(rt *objc.Runtime) {
		bound := uint32(rt.CPU.X[0])
		if bound == 0 {
			rt.CPU.X[0] = 0
		} else {
			rt.CPU.X[0] = uint64(rand.Intn(int(bound)))
		}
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
	rt.RegisterSymbol("_clock_gettime", func(rt *objc.Runtime) {
		tp := rt.CPU.X[1]
		if tp != 0 {
			now := time.Now()
			rt.Mem.Write64(tp, uint64(now.Unix()))
			rt.Mem.Write64(tp+8, uint64(now.Nanosecond()))
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_clock_gettime_nsec_np", func(rt *objc.Runtime) {
		rt.CPU.X[0] = uint64(time.Now().UnixNano())
	})
	rt.RegisterSymbol("_pow", func(rt *objc.Runtime) {
		rt.CPU.SetD(0, math.Pow(rt.CPU.GetD(0), rt.CPU.GetD(1)))
	})
	rt.RegisterSymbol("_powf", func(rt *objc.Runtime) {
		rt.CPU.SetS(0, float32(math.Pow(float64(rt.CPU.GetS(0)), float64(rt.CPU.GetS(1)))))
	})
	rt.RegisterSymbol("_atan2", func(rt *objc.Runtime) {
		rt.CPU.SetD(0, math.Atan2(rt.CPU.GetD(0), rt.CPU.GetD(1)))
	})
	rt.RegisterSymbol("_atan2f", func(rt *objc.Runtime) {
		rt.CPU.SetS(0, float32(math.Atan2(float64(rt.CPU.GetS(0)), float64(rt.CPU.GetS(1)))))
	})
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
	regMath1 := func(name string, fn func(float64) float64) {
		rt.RegisterSymbol("_"+name, func(rt *objc.Runtime) { rt.CPU.SetD(0, fn(rt.CPU.GetD(0))) })
		rt.RegisterSymbol("_"+name+"f", func(rt *objc.Runtime) { rt.CPU.SetS(0, float32(fn(float64(rt.CPU.GetS(0))))) })
	}
	regMath1("sin", math.Sin)
	regMath1("cos", math.Cos)
	regMath1("tan", math.Tan)
	regMath1("asin", math.Asin)
	regMath1("acos", math.Acos)
	regMath1("atan", math.Atan)
	regMath1("sinh", math.Sinh)
	regMath1("cosh", math.Cosh)
	regMath1("tanh", math.Tanh)
	regMath1("sqrt", math.Sqrt)
	regMath1("cbrt", math.Cbrt)
	regMath1("exp", math.Exp)
	regMath1("exp2", math.Exp2)
	regMath1("expm1", math.Expm1)
	regMath1("log", math.Log)
	regMath1("log2", math.Log2)
	regMath1("log10", math.Log10)
	regMath1("log1p", math.Log1p)
	regMath1("floor", math.Floor)
	regMath1("ceil", math.Ceil)
	regMath1("round", math.Round)
	regMath1("trunc", math.Trunc)
	regMath1("fabs", math.Abs)
	regMath2 := func(name string, fn func(float64, float64) float64) {
		rt.RegisterSymbol("_"+name, func(rt *objc.Runtime) { rt.CPU.SetD(0, fn(rt.CPU.GetD(0), rt.CPU.GetD(1))) })
		rt.RegisterSymbol("_"+name+"f", func(rt *objc.Runtime) { rt.CPU.SetS(0, float32(fn(float64(rt.CPU.GetS(0)), float64(rt.CPU.GetS(1))))) })
	}
	regMath2("fmod", math.Mod)
	regMath2("hypot", math.Hypot)
	regMath2("fmin", math.Min)
	regMath2("fmax", math.Max)
	regMath2("copysign", math.Copysign)
	rt.RegisterSymbol("_ldexp", func(rt *objc.Runtime) { rt.CPU.SetD(0, math.Ldexp(rt.CPU.GetD(0), int(int32(rt.CPU.X[0])))) })
	rt.RegisterSymbol("_ldexpf", func(rt *objc.Runtime) {
		rt.CPU.SetS(0, float32(math.Ldexp(float64(rt.CPU.GetS(0)), int(int32(rt.CPU.X[0])))))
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
	rt.RegisterSymbol("_pthread_threadid_np", func(rt *objc.Runtime) {
		if outPtr := rt.CPU.X[1]; outPtr != 0 {
			rt.Mem.Write64(outPtr, 1)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_pthread_main_np", func(rt *objc.Runtime) { rt.CPU.X[0] = 1 })
	currentTID := uint64(1)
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
		rt.CPU.X[0] = currentTID
	})
	rt.RegisterSymbol("_pthread_getspecific", func(rt *objc.Runtime) {
		rt.CPU.X[0] = getThreadTLS(currentTID)[rt.CPU.X[0]]
	})
	rt.RegisterSymbol("_pthread_setspecific", func(rt *objc.Runtime) {
		getThreadTLS(currentTID)[rt.CPU.X[0]] = rt.CPU.X[1]
		rt.CPU.X[0] = 0
	})
	for _, sym := range []string{"_pthread_attr_init", "_pthread_attr_destroy", "_pthread_attr_setdetachstate", "_pthread_attr_setstacksize"} {
		rt.RegisterSymbol(sym, func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	}
	type darwinThread struct {
		tid      uint64
		fn       uint64
		arg      uint64
		started  bool
		done     bool
		parked   bool
		parkCond uint64 // 0=runnable, 1=kqueue, >1=pthread_cond_t addr
		ret      uint64
		savedCPU arm64.CPU
	}
	const threadStopPC uint64 = 0x7FFF_00008
	var threadMu sync.Mutex
	threads := map[uint64]*darwinThread{}
	var threadOrder []*darwinThread
	nextTID := uint64(0x2001)
	var activeWorker *darwinThread

	stepDarwinThread := func(th *darwinThread, budget uint64) {
		if th == nil || th.done || th.fn == 0 || activeWorker != nil {
			return
		}
		if !th.started {
			const stackSize = 256 * 1024
			stackBase := rt.Mem.AllocThreadStack(stackSize)
			th.savedCPU = *rt.CPU
			th.savedCPU.X = [31]uint64{}
			th.savedCPU.V = [32][2]uint64{}
			th.savedCPU.SP = (stackBase + stackSize - 64) &^ 15
			th.savedCPU.PC = th.fn
			th.savedCPU.X[0] = th.arg
			th.savedCPU.X[30] = threadStopPC
			th.savedCPU.ThreadID = th.tid
			th.savedCPU.Steps = 0
			th.started = true
		}
		savedCaller := *rt.CPU
		prevTID := currentTID
		*rt.CPU = th.savedCPU
		rt.CPU.MaxSteps = rt.CPU.Steps + budget
		stepsBefore := rt.CPU.Steps
		activeWorker = th
		currentTID = th.tid
		th.parked = false
		th.parkCond = 0

		_ = rt.CPU.RunUntil(threadStopPC)

		deltaSteps := rt.CPU.Steps - stepsBefore
		if rt.CPU.PC == threadStopPC {
			th.done = true
			th.ret = rt.CPU.X[0]
		} else {
			th.savedCPU = *rt.CPU
		}
		*rt.CPU = savedCaller
		rt.CPU.Steps += deltaSteps
		currentTID = prevTID
		activeWorker = nil
	}
	wakeThreadsForCond := func(cond uint64, all bool) {
		for _, th := range threadOrder {
			if th.done || !th.parked {
				continue
			}
			if cond == 0 || th.parkCond == cond || th.parkCond == 1 {
				th.parked = false
				th.parkCond = 0
				if !all {
					return
				}
			}
		}
	}
	e.PumpThreads = func(maxRounds int) {
		if activeWorker != nil {
			return
		}
		for round := 0; round < maxRounds; round++ {
			ran := false
			for _, th := range threadOrder {
				if th.done {
					continue
				}
				if th.parked && round == 0 {
					// Periodically give parked worker threads (e.g. Tokio condvar/kevent workers)
					// a cooperative wakeup turn to drain newly enqueued lock-free work.
					th.parked = false
					th.parkCond = 0
				}
				if th.parked {
					continue
				}
				stepDarwinThread(th, 2_000_000)
				ran = true
			}
			rt.DrainQueues(200)
			if !ran {
				break
			}
		}
	}
	rt.RegisterSymbol("_pthread_create", func(rt *objc.Runtime) {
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
		for i := 0; i < 8 && th != nil && !th.done; i++ {
			th.parked = false
			stepDarwinThread(th, 4_000_000)
		}
		if retPtr != 0 && th != nil {
			rt.Mem.Write64(retPtr, th.ret)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_pthread_detach", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_pthread_setname_np", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("__tlv_atexit", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })

	// GCD (Grand Central Dispatch)
	rt.RegisterSymbol("_dispatch_once", func(rt *objc.Runtime) {
		predPtr := rt.CPU.X[0]
		blockPtr := rt.CPU.X[1]
		if predPtr == 0 || blockPtr == 0 {
			return
		}
		if rt.Mem.Read64(predPtr) == 0 {
			rt.Mem.Write64(predPtr, ^uint64(0)) // -1 = done
			rt.InvokeBlock(blockPtr)
		}
	})
	rt.RegisterSymbol("_dispatch_once_f", func(rt *objc.Runtime) {
		predPtr, ctx, fn := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		if predPtr == 0 || fn == 0 {
			return
		}
		if rt.Mem.Read64(predPtr) == 0 {
			rt.Mem.Write64(predPtr, ^uint64(0))
			_, _ = rt.CPU.Call(fn, ctx)
		}
	})
	rt.RegisterSymbol("_dispatch_sync", func(rt *objc.Runtime) {
		block := rt.CPU.X[1]
		rt.InvokeBlock(block)
	})
	rt.RegisterSymbol("_dispatch_barrier_sync", func(rt *objc.Runtime) {
		block := rt.CPU.X[1]
		rt.InvokeBlock(block)
	})
	rt.RegisterSymbol("_dispatch_async", func(rt *objc.Runtime) {
		queue := rt.CPU.X[0]
		block := rt.CopyBlock(rt.CPU.X[1])
		if queue == e.MainQueueAddr {
			rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{Block: block})
		} else {
			rt.AsyncQueue = append(rt.AsyncQueue, objc.DispatchTask{Block: block})
		}
	})
	rt.RegisterSymbol("_dispatch_after", func(rt *objc.Runtime) {
		when, queue, block := rt.CPU.X[0], rt.CPU.X[1], rt.CopyBlock(rt.CPU.X[2])
		// dispatch_time(DISPATCH_TIME_NOW=0, deltaNs) returns deltaNs!
		delayMs := int64(when / 1_000_000)
		if delayMs < 0 {
			delayMs = 0
		}
		if queue == e.MainQueueAddr {
			rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{DelayMs: delayMs, Block: block})
		} else {
			rt.AsyncQueue = append(rt.AsyncQueue, objc.DispatchTask{DelayMs: delayMs, Block: block})
		}
	})
	rt.RegisterSymbol("_dispatch_time", func(rt *objc.Runtime) {
		when, delta := rt.CPU.X[0], int64(rt.CPU.X[1])
		if delta < 0 {
			delta = 0
		}
		rt.CPU.X[0] = when + uint64(delta)
	})
	rt.RegisterSymbol("_dispatch_get_global_queue", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.AllocHostObj("OS_dispatch_queue", "global")
	})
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
	rt.RegisterSymbol("_dispatch_semaphore_create", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.AllocHostObj("NSObject", int64(rt.CPU.X[0]))
	})
	rt.RegisterSymbol("_dispatch_semaphore_signal", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_dispatch_semaphore_wait", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	type dispGroup struct {
		Count    int
		Notifies []objc.DispatchTask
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
		rt.MainQueue = append(rt.MainQueue, notifies...)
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
		block := rt.CopyBlock(rt.CPU.X[2])
		if g != nil {
			g.Count++
		}
		rt.AsyncQueue = append(rt.AsyncQueue, objc.DispatchTask{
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
	rt.RegisterSymbol("_dispatch_group_notify", func(rt *objc.Runtime) {
		g := getGroup(rt.CPU.X[0])
		block := rt.CopyBlock(rt.CPU.X[2])
		if g == nil || g.Count <= 0 {
			rt.MainQueue = append(rt.MainQueue, objc.DispatchTask{Block: block})
		} else {
			g.Notifies = append(g.Notifies, objc.DispatchTask{Block: block})
		}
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
		e.mu.Lock()
		f := e.openFiles[stream]
		e.mu.Unlock()
		if f == nil || size == 0 || nmemb == 0 {
			rt.CPU.X[0] = 0
			return
		}
		avail := len(f.Buf) - f.Pos
		if avail <= 0 {
			f.EOF = true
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
		rt.Mem.WriteBytes(ptr, f.Buf[f.Pos:f.Pos+n])
		f.Pos += n
		rt.CPU.X[0] = uint64(items)
	})
	rt.RegisterSymbol("_fwrite", func(rt *objc.Runtime) {
		ptr, size, nmemb, stream := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2], rt.CPU.X[3]
		e.mu.Lock()
		f := e.openFiles[stream]
		e.mu.Unlock()
		if f == nil || size == 0 || nmemb == 0 {
			rt.CPU.X[0] = 0
			return
		}
		n := size * nmemb
		data := rt.Mem.ReadBytes(ptr, n)
		end := f.Pos + len(data)
		if end > len(f.Buf) {
			nb := make([]byte, end)
			copy(nb, f.Buf)
			f.Buf = nb
		}
		copy(f.Buf[f.Pos:], data)
		f.Pos = end
		f.Dirty = true
		rt.CPU.X[0] = nmemb
	})
	rt.RegisterSymbol("_fseek", func(rt *objc.Runtime) {
		stream, offset, whence := rt.CPU.X[0], int(int64(rt.CPU.X[1])), int(rt.CPU.X[2])
		e.mu.Lock()
		f := e.openFiles[stream]
		e.mu.Unlock()
		if f == nil {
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
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_ftell", func(rt *objc.Runtime) {
		e.mu.Lock()
		f := e.openFiles[rt.CPU.X[0]]
		e.mu.Unlock()
		if f == nil {
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		rt.CPU.X[0] = uint64(f.Pos)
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
		e.mu.Unlock()
		if f != nil && f.EOF {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_ferror", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_fclose", func(rt *objc.Runtime) {
		stream := rt.CPU.X[0]
		e.mu.Lock()
		f := e.openFiles[stream]
		delete(e.openFiles, stream)
		e.mu.Unlock()
		if f != nil && f.Dirty {
			e.VFS.WriteFile(f.Path, f.Buf)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_unlink", func(rt *objc.Runtime) {
		e.VFS.Remove(rt.Mem.ReadCString(rt.CPU.X[0]))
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
	rt.RegisterSymbol("_getifaddrs", func(rt *objc.Runtime) { rt.CPU.X[0] = ^uint64(0) })
	rt.RegisterSymbol("_freeifaddrs", func(rt *objc.Runtime) {})
	rt.RegisterSymbol("___stack_chk_fail", func(rt *objc.Runtime) {
		rt.Log("[sys] WARNING: __stack_chk_fail ignored")
	})
	rt.RegisterSymbol("_abort", func(rt *objc.Runtime) {
		rt.Log("[sys] WARNING: abort() called from LR=0x%x", rt.CPU.X[30])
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

	// Security.framework Keychain (in-memory store per sandbox session)
	keychainStore := make(map[string][]byte)
	dictGet := func(dictPtr uint64, k string) uint64 {
		if ho := rt.GetHostObj(dictPtr); ho != nil {
			if d, ok := ho.Data.(*nsDictData); ok && d != nil {
				return d.Vals[k]
			}
		}
		return 0
	}
	keychainKey := func(qPtr uint64) string {
		svc := rt.GoString(dictGet(qPtr, "svce"))
		acct := rt.GoString(dictGet(qPtr, "acct"))
		if svc == "" && acct == "" {
			svc = "default"
		}
		return svc + "::" + acct
	}
	rt.RegisterSymbol("_SecItemAdd", func(rt *objc.Runtime) {
		k := keychainKey(rt.CPU.X[0])
		if vPtr := dictGet(rt.CPU.X[0], "v_Data"); vPtr != 0 {
			keychainStore[k] = append([]byte(nil), e.ReadNSData(vPtr)...)
		}
		rt.CPU.X[0] = 0 // errSecSuccess
	})
	rt.RegisterSymbol("_SecItemUpdate", func(rt *objc.Runtime) {
		k := keychainKey(rt.CPU.X[0])
		if vPtr := dictGet(rt.CPU.X[1], "v_Data"); vPtr != 0 {
			keychainStore[k] = append([]byte(nil), e.ReadNSData(vPtr)...)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_SecItemCopyMatching", func(rt *objc.Runtime) {
		k := keychainKey(rt.CPU.X[0])
		outPtr := rt.CPU.X[1]
		if data, ok := keychainStore[k]; ok {
			if outPtr != 0 {
				rt.Mem.Write64(outPtr, e.MakeNSData(data))
			}
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = ^uint64(25299) // errSecItemNotFound (-25300)
	})
	rt.RegisterSymbol("_SecItemDelete", func(rt *objc.Runtime) {
		delete(keychainStore, keychainKey(rt.CPU.X[0]))
		rt.CPU.X[0] = 0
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
	for _, sym := range []string{"_swift_retain", "_swift_bridgeObjectRetain", "_swift_retain_n"} {
		rt.RegisterSymbol(sym, func(rt *objc.Runtime) {}) // preserves X0
	}
	for _, sym := range []string{"_swift_release", "_swift_bridgeObjectRelease", "_swift_release_n", "_swift_deallocObject", "_swift_deallocClassInstance"} {
		rt.RegisterSymbol(sym, func(rt *objc.Runtime) {})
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
		rt.CPU.X[0] = 4 // NSUTF8StringEncoding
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
		// Method on String (X0=lo, X1=hi) with inout Hasher* in X2 (or X0 when self is in X20)
		hasherPtr := rt.CPU.X[0]
		s := decodeSwiftString(rt, rt.CPU.X[20], rt.CPU.X[21])
		if s == "" && rt.CPU.X[2] != 0 {
			// Fallback register layout: self=(X0,X1), hasher=X2
			s = decodeSwiftString(rt, rt.CPU.X[0], rt.CPU.X[1])
			hasherPtr = rt.CPU.X[2]
		}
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
	rt.RegisterSymbol("_$ss18_DictionaryStorageC6resize8original8capacity4moveAByxq_Gs05__RawaB0C_SiSbtFZ", func(rt *objc.Runtime) {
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
	})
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
		vwt := rt.Mem.Calloc(1, 160)
		// Swift 5 ValueWitnessTable function slots (0x00..0x38 + enum witnesses 0x58..0x68)
		rt.Mem.Write64(vwt+0x00, swiftCopy16Fn)    // initializeBufferWithCopyOfBuffer
		rt.Mem.Write64(vwt+0x08, swiftNoopFn)      // destroy
		rt.Mem.Write64(vwt+0x10, swiftCopy16Fn)    // initializeWithCopy
		rt.Mem.Write64(vwt+0x18, swiftCopy16Fn)    // assignWithCopy
		rt.Mem.Write64(vwt+0x20, swiftCopy16Fn)    // initializeWithTake
		rt.Mem.Write64(vwt+0x28, swiftCopy16Fn)    // assignWithTake
		rt.Mem.Write64(vwt+0x30, swiftRetZeroFn)   // getEnumTagSinglePayload
		rt.Mem.Write64(vwt+0x38, swiftNoopFn)      // storeEnumTagSinglePayload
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
	rt.RegisterSymbol("_$sSS10FoundationE19_bridgeToObjectiveCSo8NSStringCyF", func(rt *objc.Runtime) {
		// Swift String (X0=countAndFlagsOrSmallLo, X1=objectOrSmallHi) -> NSString*
		rt.CPU.X[0] = rt.MakeNSString(decodeSwiftString(rt, rt.CPU.X[0], rt.CPU.X[1]))
	})
	for _, metaSym := range []string{
		"_$s10Foundation3URLVMa",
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

	type darwinPipe struct {
		mu  sync.Mutex
		buf []byte
	}
	type darwinFD struct {
		kind  string // "stdin", "stdout", "stderr", "pipe-r", "pipe-w", "file"
		pipe  *darwinPipe
		path  string
		data  []byte
		pos   int64
		flags int32
	}
	var fdMu sync.Mutex
	fdTable := map[int32]*darwinFD{
		0: {kind: "stdin"},
		1: {kind: "stdout"},
		2: {kind: "stderr"},
	}
	nextFD := int32(3)
	allocFD := func(entry *darwinFD) int32 {
		for {
			if _, used := fdTable[nextFD]; !used {
				fd := nextFD
				nextFD++
				fdTable[fd] = entry
				return fd
			}
			nextFD++
		}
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
		base := ensureTLVForThread(currentTID)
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
		fb := tlvFallbackByThread[currentTID]
		if fb == nil {
			fb = map[uint64]uint64{}
			tlvFallbackByThread[currentTID] = fb
		}
		if p, ok := fb[desc]; ok {
			rt.CPU.X[0] = p
			return
		}
		p := rt.Mem.Calloc(1, 4096)
		fb[desc] = p
		rt.CPU.X[0] = p
	})

	// Swift Dispatch wrappers (used by Swift apps & Tauri/Wry iOS)
	rt.RegisterSymbol("_$sSo17OS_dispatch_queueC8DispatchE6global3qosAbC0D3QoSV0G6SClassO_tFZ", func(rt *objc.Runtime) {
		rt.CPU.X[0] = e.MainQueueAddr
	})
	rt.RegisterSymbol("_$sSo17OS_dispatch_queueC8DispatchE5label3qos10attributes20autoreleaseFrequency6targetABSS_AC0D3QoSVAbCE10AttributesVAbCE011AutoreleaseI0OABSgtcfC", func(rt *objc.Runtime) {
		rt.CPU.X[0] = e.MainQueueAddr
	})
	rt.RegisterSymbol("_$sSo18OS_dispatch_sourceC8DispatchE14makeReadSource14fileDescriptor5queueSo0a1_b1_C5_read_ps5Int32V_So0a1_b1_J0CSgtFZ", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.Mem.Calloc(1, 32)
	})
	rt.RegisterSymbol("_$s8Dispatch0A3QoSV11unspecifiedACvgZ", func(rt *objc.Runtime) {
		rt.CPU.X[0] = 0
		rt.CPU.X[1] = 0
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
		p := rt.Mem.ReadCString(rt.CPU.X[0])
		oflag := int32(rt.CPU.X[1])
		if p == "" || e.VFS == nil {
			rt.Mem.Write32(e.errnoAddr, 2) // ENOENT
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if !strings.HasPrefix(p, "/") {
			p = homeDir + "/" + p
		}
		const (
			oAppend = 0x0008
			oCreat  = 0x0200
			oTrunc  = 0x0400
			oExcl   = 0x0800
		)
		var data []byte
		exists, isDir := e.VFS.Exists(p)
		if isDir {
			fdMu.Lock()
			nfd := allocFD(&darwinFD{kind: "dir", path: p, flags: oflag})
			fdMu.Unlock()
			rt.CPU.X[0] = uint64(int64(nfd))
			return
		}
		if exists && (oflag&oCreat) != 0 && (oflag&oExcl) != 0 {
			rt.Mem.Write32(e.errnoAddr, 17) // EEXIST
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		if !exists {
			if (oflag & oCreat) == 0 {
				rt.Mem.Write32(e.errnoAddr, 2) // ENOENT
				rt.CPU.X[0] = ^uint64(0)
				return
			}
			e.VFS.WriteFile(p, []byte{})
		} else if (oflag & oTrunc) != 0 {
			e.VFS.WriteFile(p, []byte{})
		} else if b, ok := e.VFS.ReadFile(p); ok {
			data = append([]byte(nil), b...)
		}
		pos := int64(0)
		if (oflag & oAppend) != 0 {
			pos = int64(len(data))
		}
		fdMu.Lock()
		nfd := allocFD(&darwinFD{kind: "file", path: p, data: data, pos: pos, flags: oflag})
		fdMu.Unlock()
		rt.CPU.X[0] = uint64(int64(nfd))
	}
	rt.RegisterSymbol("_open", openFn)
	rt.RegisterSymbol("_open$NOCANCEL", openFn)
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
		exists, isDir := e.VFS.Exists(p)
		if !exists {
			rt.Mem.Write32(e.errnoAddr, 2)
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		var sz int64
		if !isDir {
			if b, ok := e.VFS.ReadFile(p); ok {
				sz = int64(len(b))
			}
		}
		writeDarwinStat(stPtr, sz, isDir)
		rt.CPU.X[0] = 0
	}
	rt.RegisterSymbol("_stat", statPathFn)
	rt.RegisterSymbol("_lstat", statPathFn)
	rt.RegisterSymbol("_fstat", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		stPtr := rt.CPU.X[1]
		fdMu.Lock()
		ent := fdTable[fd]
		fdMu.Unlock()
		if ent == nil {
			rt.Mem.Write32(e.errnoAddr, 9) // EBADF
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		writeDarwinStat(stPtr, int64(len(ent.data)), ent.kind == "dir")
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_lseek", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		offset := int64(rt.CPU.X[1])
		whence := int32(rt.CPU.X[2])
		fdMu.Lock()
		ent := fdTable[fd]
		if ent == nil || ent.kind != "file" {
			fdMu.Unlock()
			rt.CPU.X[0] = ^uint64(0)
			return
		}
		var next int64
		switch whence {
		case 0: // SEEK_SET
			next = offset
		case 1: // SEEK_CUR
			next = ent.pos + offset
		case 2: // SEEK_END
			next = int64(len(ent.data)) + offset
		}
		if next < 0 {
			next = 0
		}
		ent.pos = next
		fdMu.Unlock()
		rt.CPU.X[0] = uint64(next)
	})
	rt.RegisterSymbol("_ftruncate", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		length := int64(rt.CPU.X[1])
		fdMu.Lock()
		ent := fdTable[fd]
		if ent != nil && ent.kind == "file" && length >= 0 {
			if length < int64(len(ent.data)) {
				ent.data = ent.data[:length]
			} else if length > int64(len(ent.data)) && length < 64<<20 {
				pad := make([]byte, int(length)-len(ent.data))
				ent.data = append(ent.data, pad...)
			}
			if e.VFS != nil && ent.path != "" {
				e.VFS.WriteFile(ent.path, ent.data)
			}
		}
		fdMu.Unlock()
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_fsync", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	rt.RegisterSymbol("_unlink", func(rt *objc.Runtime) {
		p := rt.Mem.ReadCString(rt.CPU.X[0])
		if e.VFS != nil && p != "" {
			if !strings.HasPrefix(p, "/") {
				p = homeDir + "/" + p
			}
			e.VFS.Remove(p)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_rename", func(rt *objc.Runtime) {
		oldP := rt.Mem.ReadCString(rt.CPU.X[0])
		newP := rt.Mem.ReadCString(rt.CPU.X[1])
		if e.VFS != nil && oldP != "" && newP != "" {
			if !strings.HasPrefix(oldP, "/") {
				oldP = homeDir + "/" + oldP
			}
			if !strings.HasPrefix(newP, "/") {
				newP = homeDir + "/" + newP
			}
			if b, ok := e.VFS.ReadFile(oldP); ok {
				e.VFS.WriteFile(newP, b)
				e.VFS.Remove(oldP)
			}
		}
		rt.CPU.X[0] = 0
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
	rt.RegisterSymbol("_kqueue", func(rt *objc.Runtime) {
		fdMu.Lock()
		kfd := allocFD(&darwinFD{kind: "kqueue"})
		fdMu.Unlock()
		rt.CPU.X[0] = uint64(int64(kfd))
	})
	keventFn := func(rt *objc.Runtime) {
		rt.CPU.X[0] = 0
		if activeWorker != nil {
			activeWorker.parked = true
			activeWorker.parkCond = 1
			rt.CPU.Steps = rt.CPU.MaxSteps + 1
		}
	}
	rt.RegisterSymbol("_kevent", keventFn)
	rt.RegisterSymbol("_kevent64", keventFn)
	condWaitFn := func(rt *objc.Runtime) {
		condAddr := rt.CPU.X[0]
		rt.CPU.X[0] = 0
		if activeWorker != nil {
			activeWorker.parked = true
			activeWorker.parkCond = condAddr
			if activeWorker.parkCond == 0 {
				activeWorker.parkCond = 2
			}
			rt.CPU.Steps = rt.CPU.MaxSteps + 1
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
	rt.RegisterSymbol("_dup", func(rt *objc.Runtime) {
		oldFD := int32(rt.CPU.X[0])
		fdMu.Lock()
		ent := fdTable[oldFD]
		if ent == nil {
			ent = &darwinFD{kind: "stdout"}
		}
		nfd := allocFD(ent)
		fdMu.Unlock()
		rt.CPU.X[0] = uint64(int64(nfd))
	})
	rt.RegisterSymbol("_dup2", func(rt *objc.Runtime) {
		oldFD, newFD := int32(rt.CPU.X[0]), int32(rt.CPU.X[1])
		fdMu.Lock()
		ent := fdTable[oldFD]
		if ent == nil {
			ent = &darwinFD{kind: "stdout"}
		}
		fdTable[newFD] = ent
		fdMu.Unlock()
		rt.CPU.X[0] = uint64(int64(newFD))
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
	rt.RegisterSymbol("_close", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		fdMu.Lock()
		if ent := fdTable[fd]; ent != nil && ent.kind == "file" && e.VFS != nil && ent.path != "" {
			e.VFS.WriteFile(ent.path, ent.data)
		}
		delete(fdTable, fd)
		releaseDarwinLocks(fd)
		fdMu.Unlock()
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_write", func(rt *objc.Runtime) {
		fd := int32(rt.CPU.X[0])
		bufPtr, count := rt.CPU.X[1], rt.CPU.X[2]
		if count == 0 || bufPtr == 0 {
			rt.CPU.X[0] = 0
			return
		}
		if count > 1<<20 {
			count = 1 << 20
		}
		data := rt.Mem.ReadBytes(bufPtr, count)
		fdMu.Lock()
		ent := fdTable[fd]
		if ent != nil && ent.kind == "file" {
			end := ent.pos + int64(len(data))
			if end > int64(len(ent.data)) {
				grown := make([]byte, end)
				copy(grown, ent.data)
				ent.data = grown
			}
			copy(ent.data[ent.pos:], data)
			ent.pos = end
			if e.VFS != nil && ent.path != "" {
				e.VFS.WriteFile(ent.path, ent.data)
			}
			fdMu.Unlock()
			rt.CPU.X[0] = count
			return
		}
		fdMu.Unlock()
		if ent != nil && ent.pipe != nil {
			ent.pipe.mu.Lock()
			if len(ent.pipe.buf) < 1<<20 {
				ent.pipe.buf = append(ent.pipe.buf, data...)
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
		if count == 0 || bufPtr == 0 {
			rt.CPU.X[0] = 0
			return
		}
		fdMu.Lock()
		ent := fdTable[fd]
		if ent != nil && ent.kind == "file" {
			if ent.pos >= int64(len(ent.data)) {
				fdMu.Unlock()
				rt.CPU.X[0] = 0
				return
			}
			avail := int64(len(ent.data)) - ent.pos
			if int64(count) < avail {
				avail = int64(count)
			}
			chunk := append([]byte(nil), ent.data[ent.pos:ent.pos+avail]...)
			ent.pos += avail
			fdMu.Unlock()
			_ = rt.Mem.WriteBytes(bufPtr, chunk)
			rt.CPU.X[0] = uint64(avail)
			return
		}
		fdMu.Unlock()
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
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_fcntl", func(rt *objc.Runtime) {
		fd, cmd := int32(rt.CPU.X[0]), int32(rt.CPU.X[1])
		fdMu.Lock()
		ent := fdTable[fd]
		if cmd == 0 { // F_DUPFD
			if ent == nil {
				ent = &darwinFD{kind: "stdout"}
			}
			nfd := allocFD(ent)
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
			ent.flags = int32(rt.CPU.X[2])
		}
		if (cmd == 7 || cmd == 8 || cmd == 9) && ent != nil && ent.path != "" { // Darwin F_GETLK=7, F_SETLK=8, F_SETLKW=9
			flPtr := rt.CPU.X[2]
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
