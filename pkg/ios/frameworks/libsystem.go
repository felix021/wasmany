package frameworks

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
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
	"time"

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
	rt.RegisterSymbol("_ldexpf", func(rt *objc.Runtime) { rt.CPU.SetS(0, float32(math.Ldexp(float64(rt.CPU.GetS(0)), int(int32(rt.CPU.X[0]))))) })
	rt.RegisterSymbol("_sleep", func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })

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
		"_sigaction", "_signal", "_perror", "_voucher_adopt",
	} {
		rt.RegisterSymbol(lockSym, func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	}
	rt.RegisterSymbol("_pthread_getspecific", func(rt *objc.Runtime) {
		rt.CPU.X[0] = e.tlsMap[rt.CPU.X[0]]
	})
	rt.RegisterSymbol("_pthread_setspecific", func(rt *objc.Runtime) {
		e.tlsMap[rt.CPU.X[0]] = rt.CPU.X[1]
		rt.CPU.X[0] = 0
	})
	for _, sym := range []string{"_pthread_attr_init", "_pthread_attr_destroy", "_pthread_attr_setdetachstate", "_pthread_attr_setstacksize"} {
		rt.RegisterSymbol(sym, func(rt *objc.Runtime) { rt.CPU.X[0] = 0 })
	}
	rt.RegisterSymbol("_pthread_create", func(rt *objc.Runtime) {
		tidPtr, startFn, arg := rt.CPU.X[0], rt.CPU.X[2], rt.CPU.X[3]
		if tidPtr != 0 {
			rt.Mem.Write64(tidPtr, 0x2001)
		}
		if startFn != 0 {
			fn, fnArg := startFn, arg
			rt.AsyncQueue = append(rt.AsyncQueue, objc.DispatchTask{Fn: func() {
				_, _ = rt.CPU.Call(fn, fnArg)
			}})
		}
		rt.CPU.X[0] = 0
	})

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
	rt.RegisterSymbol("_swift_getWitnessTable", func(rt *objc.Runtime) {
		rt.CPU.X[0] = rt.Mem.Calloc(1, 64)
	})
	rt.RegisterSymbol("_swift_getSingletonMetadata", func(rt *objc.Runtime) {
		vwt := rt.Mem.Calloc(1, 128)
		rt.Mem.Write64(vwt+64, 64)
		rt.Mem.Write64(vwt+72, 64)
		rt.Mem.Write32(vwt+80, 7)
		meta := rt.Mem.Calloc(1, 128)
		rt.Mem.Write64(meta, vwt)
		rt.CPU.X[0] = meta + 8
		rt.CPU.X[1] = 0
	})
	rt.RegisterSymbol("_$sSS10FoundationE19_bridgeToObjectiveCSo8NSStringCyF", func(rt *objc.Runtime) {
		// Swift String (X0=countAndFlagsOrSmallLo, X1=objectOrSmallHi) -> NSString*
		lo, hi := rt.CPU.X[0], rt.CPU.X[1]
		var s string
		if (hi & (1 << 61)) != 0 {
			// Small Swift String (up to 15 UTF-8 bytes packed in lo[0..7], hi[0..6]; length in low nibble of hi>>56)
			n := int((hi >> 56) & 0x0f)
			if n > 15 {
				n = 15
			}
			var buf [16]byte
			for i := 0; i < 8; i++ {
				buf[i] = byte(lo >> (i * 8))
				buf[8+i] = byte(hi >> (i * 8))
			}
			s = string(buf[:n])
		} else if (hi & (1 << 63)) != 0 {
			// Bridged NSString tagged pointer
			s = rt.GoString(hi &^ (uint64(1) << 63))
		} else if hi != 0 {
			n := int(lo & 0x0000ffffffffffff)
			if n > 0 && n < 1<<20 {
				s = string(rt.Mem.ReadBytes(hi&0x0000ffffffffffff+32, uint64(n)))
			}
		}
		rt.CPU.X[0] = rt.MakeNSString(s)
	})
	makeSwiftOpaqueMeta := func(rt *objc.Runtime, size uint64) uint64 {
		vwt := rt.Mem.Calloc(1, 128)
		rt.Mem.Write64(vwt+64, size)
		rt.Mem.Write64(vwt+72, size)
		rt.Mem.Write32(vwt+80, 7)
		meta := rt.Mem.Calloc(1, 64)
		rt.Mem.Write64(meta, vwt)
		return meta + 8
	}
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
	rt.RegisterSymbol("_$ss11CommandLineO4argcs5Int32VvgZ", func(rt *objc.Runtime) {
		rt.CPU.X[0] = 1
	})
	rt.RegisterSymbol("_$ss11CommandLineO10unsafeArgvSpySpys4Int8VGSgGvgZ", func(rt *objc.Runtime) {
		arg0 := rt.Mem.Calloc(1, 8)
		_ = rt.Mem.WriteBytes(arg0, []byte("app\x00"))
		argv := rt.Mem.Calloc(2, 8)
		rt.Mem.Write64(argv, arg0)
		rt.CPU.X[0] = argv
	})
	rt.RegisterSymbol("_$sSS10FoundationE36_unconditionallyBridgeFromObjectiveCySSSo8NSStringCSgFZ", func(rt *objc.Runtime) {
		// Bridge NSString* (X0) into Swift String (X0=countAndFlags, X1=tagged NSString pointer)
		ns := rt.CPU.X[0]
		s := rt.GoString(ns)
		rt.CPU.X[0] = uint64(len(s))
		rt.CPU.X[1] = ns | (1 << 63) // tag as bridged NSString object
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
