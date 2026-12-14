package elfjni

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"math"
	"path"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

const (
	errENOENT       = 2
	errEINTR        = 4
	errEIO          = 5
	errEBADF        = 9
	errEAGAIN       = 11
	errENOMEM       = 12
	errEACCES       = 13
	errEEXIST       = 17
	errENOTDIR      = 20
	errEISDIR       = 21
	errEINVAL       = 22
	errENOSYS       = 38
	errETIMEDOUT    = 110
	errECONNREFUSED = 111
)

func (r *Runtime) setErrno(cpu *arm64.CPU, e int32) {
	ts := r.threadOf(cpu)
	r.Mem.Write32(ts.errnoAddr, uint32(e))
}

func (r *Runtime) regSym(name string, fn TrapFunc) {
	addr := r.allocTrap(name, fn)
	r.mu.Lock()
	r.symTramp[name] = addr
	r.mu.Unlock()
}

func (r *Runtime) allocFD(f *VFSFile) int32 {
	r.fdMu.Lock()
	defer r.fdMu.Unlock()
	fd := r.nextFD
	r.nextFD++
	r.fds[fd] = f
	return fd
}

func (r *Runtime) getFD(fd int32) *VFSFile {
	r.fdMu.Lock()
	f := r.fds[fd]
	r.fdMu.Unlock()
	return f
}

func (r *Runtime) initBionic() {
	// Allocate global data slots
	envArr := r.Mem.Calloc(4, 8)
	r.Mem.Write64(envArr, r.Mem.AllocCString("HOME="+r.Env.VFS.DataDir))
	r.Mem.Write64(envArr+8, r.Mem.AllocCString("TMPDIR="+r.Env.VFS.DataDir+"/cache"))
	r.Mem.Write64(envArr+16, 0)
	r.environAddr = r.Mem.Calloc(1, 8)
	r.Mem.Write64(r.environAddr, envArr)

	r.sFAddr = r.Mem.Calloc(1, 512)
	r.stderrAddr = r.Mem.Calloc(1, 8)
	r.Mem.Write64(r.stderrAddr, r.sFAddr+256)
	r.looperAddr = r.Mem.Calloc(1, 64)

	// ---- Memory allocation ----
	r.regSym("malloc", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.Mem.Malloc(cpu.X[0])
		return nil
	})
	r.regSym("calloc", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.Mem.Calloc(cpu.X[0], cpu.X[1])
		return nil
	})
	r.regSym("realloc", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.Mem.Realloc(cpu.X[0], cpu.X[1])
		return nil
	})
	r.regSym("free", func(cpu *arm64.CPU) error {
		r.Mem.Free(cpu.X[0])
		return nil
	})
	r.regSym("sdallocx", func(cpu *arm64.CPU) error {
		r.Mem.Free(cpu.X[0])
		return nil
	})
	r.regSym("posix_memalign", func(cpu *arm64.CPU) error {
		memptr, align, size := cpu.X[0], cpu.X[1], cpu.X[2]
		if align < 16 {
			align = 16
		}
		raw := r.Mem.Malloc(size + align)
		aligned := (raw + align - 1) &^ (align - 1)
		r.Mem.Write64(memptr, aligned)
		cpu.X[0] = 0
		return nil
	})
	r.regSym("mmap", func(cpu *arm64.CPU) error {
		length := cpu.X[1]
		fd := int32(cpu.X[4])
		offset := int64(cpu.X[5])
		if length == 0 {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		raw := r.Mem.Calloc(1, length+4096)
		aligned := (raw + 4095) &^ 4095
		if fd >= 0 {
			if f := r.getFD(fd); f != nil {
				f.mu.Lock()
				if offset >= 0 && offset < int64(len(f.Data)) {
					n := uint64(len(f.Data)) - uint64(offset)
					if n > length {
						n = length
					}
					if dst, ok := r.Mem.Slice(aligned, n); ok {
						copy(dst, f.Data[offset:offset+int64(n)])
					}
				}
				f.mu.Unlock()
			}
		}
		cpu.X[0] = aligned
		return nil
	})
	r.regSym("munmap", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("mremap", func(cpu *arm64.CPU) error {
		oldAddr, oldSz, newSz := cpu.X[0], cpu.X[1], cpu.X[2]
		if newSz == 0 {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		raw := r.Mem.Calloc(1, newSz+4096)
		aligned := (raw + 4095) &^ 4095
		cp := oldSz
		if newSz < cp {
			cp = newSz
		}
		if oldAddr != 0 && cp > 0 {
			if src, ok := r.Mem.Slice(oldAddr, cp); ok {
				if dst, ok2 := r.Mem.Slice(aligned, cp); ok2 {
					copy(dst, src)
				}
			}
		}
		cpu.X[0] = aligned
		return nil
	})
	r.regSym("madvise", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })

	// BoringSSL allocator hooks
	var sslMu sync.Mutex
	sslSizes := map[uint64]uint64{}
	r.regSym("OPENSSL_memory_alloc", func(cpu *arm64.CPU) error {
		sz := cpu.X[0]
		p := r.Mem.Malloc(sz)
		sslMu.Lock()
		sslSizes[p] = sz
		sslMu.Unlock()
		cpu.X[0] = p
		return nil
	})
	r.regSym("OPENSSL_memory_free", func(cpu *arm64.CPU) error {
		sslMu.Lock()
		delete(sslSizes, cpu.X[0])
		sslMu.Unlock()
		r.Mem.Free(cpu.X[0])
		return nil
	})
	r.regSym("OPENSSL_memory_realloc", func(cpu *arm64.CPU) error {
		p := r.Mem.Realloc(cpu.X[0], cpu.X[1])
		sslMu.Lock()
		sslSizes[p] = cpu.X[1]
		sslMu.Unlock()
		cpu.X[0] = p
		return nil
	})
	r.regSym("OPENSSL_memory_get_size", func(cpu *arm64.CPU) error {
		sslMu.Lock()
		sz := sslSizes[cpu.X[0]]
		sslMu.Unlock()
		cpu.X[0] = sz
		return nil
	})

	// ---- Memory & String operations ----
	memcpyFn := func(cpu *arm64.CPU) error {
		dst, src, n := cpu.X[0], cpu.X[1], cpu.X[2]
		if n > 0 {
			ds, ok1 := r.Mem.Slice(dst, n)
			ss, ok2 := r.Mem.Slice(src, n)
			if ok1 && ok2 {
				copy(ds, ss)
			}
		}
		cpu.X[0] = dst
		return nil
	}
	r.regSym("memcpy", memcpyFn)
	r.regSym("memmove", memcpyFn)
	r.regSym("memset", func(cpu *arm64.CPU) error {
		dst, val, n := cpu.X[0], byte(cpu.X[1]), cpu.X[2]
		if n > 0 {
			if ds, ok := r.Mem.Slice(dst, n); ok {
				for i := range ds {
					ds[i] = val
				}
			}
		}
		cpu.X[0] = dst
		return nil
	})
	r.regSym("memcmp", func(cpu *arm64.CPU) error {
		a, b, n := cpu.X[0], cpu.X[1], cpu.X[2]
		as, ok1 := r.Mem.Slice(a, n)
		bs, ok2 := r.Mem.Slice(b, n)
		if ok1 && ok2 {
			for i := uint64(0); i < n; i++ {
				if as[i] != bs[i] {
					if as[i] < bs[i] {
						cpu.X[0] = ^uint64(0)
					} else {
						cpu.X[0] = 1
					}
					return nil
				}
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("memchr", func(cpu *arm64.CPU) error {
		ptr, c, n := cpu.X[0], byte(cpu.X[1]), cpu.X[2]
		if sl, ok := r.Mem.Slice(ptr, n); ok {
			for i, b := range sl {
				if b == c {
					cpu.X[0] = ptr + uint64(i)
					return nil
				}
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("strlen", func(cpu *arm64.CPU) error {
		s := r.Mem.ReadCString(cpu.X[0])
		cpu.X[0] = uint64(len(s))
		return nil
	})
	r.regSym("strchr", func(cpu *arm64.CPU) error {
		addr := cpu.X[0]
		target := byte(cpu.X[1])
		s := r.Mem.ReadCString(addr)
		if target == 0 {
			cpu.X[0] = addr + uint64(len(s))
			return nil
		}
		if idx := strings.IndexByte(s, target); idx >= 0 {
			cpu.X[0] = addr + uint64(idx)
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	r.regSym("strrchr", func(cpu *arm64.CPU) error {
		addr := cpu.X[0]
		target := byte(cpu.X[1])
		s := r.Mem.ReadCString(addr)
		if target == 0 {
			cpu.X[0] = addr + uint64(len(s))
			return nil
		}
		if idx := strings.LastIndexByte(s, target); idx >= 0 {
			cpu.X[0] = addr + uint64(idx)
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	r.regSym("strcmp", func(cpu *arm64.CPU) error {
		a := r.Mem.ReadCString(cpu.X[0])
		b := r.Mem.ReadCString(cpu.X[1])
		cpu.X[0] = uint64(int64(strings.Compare(a, b)))
		return nil
	})
	r.regSym("strncmp", func(cpu *arm64.CPU) error {
		n := int(cpu.X[2])
		a := r.Mem.ReadCString(cpu.X[0])
		b := r.Mem.ReadCString(cpu.X[1])
		if len(a) > n {
			a = a[:n]
		}
		if len(b) > n {
			b = b[:n]
		}
		cpu.X[0] = uint64(int64(strings.Compare(a, b)))
		return nil
	})
	r.regSym("strtol", func(cpu *arm64.CPU) error {
		s := r.Mem.ReadCString(cpu.X[0])
		endptr := cpu.X[1]
		base := int(int32(cpu.X[2]))
		trimmed := strings.TrimLeft(s, " \t\n\r")
		v, err := strconv.ParseInt(trimmed, base, 64)
		if endptr != 0 {
			if err != nil {
				r.Mem.Write64(endptr, cpu.X[0])
			} else {
				r.Mem.Write64(endptr, cpu.X[0]+uint64(len(s)))
			}
		}
		cpu.X[0] = uint64(v)
		return nil
	})
	r.regSym("strerror_r", func(cpu *arm64.CPU) error {
		errnum := int32(cpu.X[0])
		buf, buflen := cpu.X[1], cpu.X[2]
		msg := fmt.Sprintf("errno %d", errnum)
		if buflen > 0 {
			n := uint64(len(msg))
			if n >= buflen {
				n = buflen - 1
			}
			_ = r.Mem.WriteBytes(buf, append([]byte(msg[:n]), 0))
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("bsearch", func(cpu *arm64.CPU) error {
		key, base, nmemb, size, cmp := cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[3], cpu.X[4]
		lo, hi := uint64(0), nmemb
		for lo < hi {
			mid := lo + (hi-lo)/2
			elem := base + mid*size
			res, err := cpu.Call(cmp, key, elem)
			if err != nil {
				return err
			}
			c := int32(res)
			if c == 0 {
				cpu.X[0] = elem
				return nil
			} else if c < 0 {
				hi = mid
			} else {
				lo = mid + 1
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("vsnprintf", func(cpu *arm64.CPU) error {
		buf, sz, fmtPtr := cpu.X[0], cpu.X[1], cpu.X[2]
		s := r.Mem.ReadCString(fmtPtr)
		if buf != 0 && sz > 0 {
			n := uint64(len(s))
			if n >= sz {
				n = sz - 1
			}
			_ = r.Mem.WriteBytes(buf, append([]byte(s[:n]), 0))
		}
		cpu.X[0] = uint64(len(s))
		return nil
	})
	r.regSym("sscanf", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("fprintf", func(cpu *arm64.CPU) error {
		msg := r.Mem.ReadCString(cpu.X[1])
		if strings.TrimSpace(msg) != "" {
			r.log("[native/stderr] %s", strings.TrimRight(msg, "\n"))
		}
		cpu.X[0] = uint64(len(msg))
		return nil
	})
	r.regSym("fwrite", func(cpu *arm64.CPU) error {
		ptr, size, nmemb := cpu.X[0], cpu.X[1], cpu.X[2]
		tot := size * nmemb
		if sl, ok := r.Mem.Slice(ptr, tot); ok && tot > 0 {
			s := strings.TrimRight(string(sl), "\n")
			if s != "" {
				r.log("[native/io] %s", s)
			}
		}
		cpu.X[0] = nmemb
		return nil
	})
	r.regSym("fflush", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("perror", func(cpu *arm64.CPU) error {
		r.log("[native/perror] %s", r.Mem.ReadCString(cpu.X[0]))
		return nil
	})

	// ---- Logging & System info ----
	r.regSym("__android_log_write", func(cpu *arm64.CPU) error {
		prio := int32(cpu.X[0])
		tag := r.Mem.ReadCString(cpu.X[1])
		msg := r.Mem.ReadCString(cpu.X[2])
		lvl := "I"
		switch prio {
		case 2, 3:
			lvl = "D"
		case 5:
			lvl = "W"
		case 6, 7:
			lvl = "E"
		}
		r.log("[rust/%s/%s] %s", lvl, tag, strings.TrimRight(msg, "\n"))
		cpu.X[0] = uint64(len(msg))
		return nil
	})
	r.regSym("__errno", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.threadOf(cpu).errnoAddr
		return nil
	})
	r.regSym("getpid", func(cpu *arm64.CPU) error { cpu.X[0] = 1000; return nil })
	r.regSym("gettid", func(cpu *arm64.CPU) error {
		if cpu.ThreadID != 0 {
			cpu.X[0] = cpu.ThreadID
		} else {
			cpu.X[0] = 1000
		}
		return nil
	})
	r.regSym("getauxval", func(cpu *arm64.CPU) error {
		switch cpu.X[0] {
		case 6: // AT_PAGESZ
			cpu.X[0] = 4096
		case 16: // AT_HWCAP: report baseline ARMv8.0 FP + ASIMD only (no optional crypto/CRC32/LSE extensions)
			cpu.X[0] = 0x3
		default:
			cpu.X[0] = 0
		}
		return nil
	})
	r.regSym("sysconf", func(cpu *arm64.CPU) error {
		switch int32(cpu.X[0]) {
		case 39, 30: // _SC_PAGESIZE
			cpu.X[0] = 4096
		case 97, 84, 83: // _SC_NPROCESSORS_ONLN / _CONF
			cpu.X[0] = 1
		default:
			cpu.X[0] = 4096
		}
		return nil
	})
	r.regSym("getenv", func(cpu *arm64.CPU) error {
		k := r.Mem.ReadCString(cpu.X[0])
		switch k {
		case "HOME":
			cpu.X[0] = r.Mem.AllocCString(r.Env.VFS.DataDir)
		case "TMPDIR":
			cpu.X[0] = r.Mem.AllocCString(r.Env.VFS.DataDir + "/cache")
		case "RUST_BACKTRACE":
			cpu.X[0] = r.Mem.AllocCString("1")
		default:
			cpu.X[0] = 0
		}
		return nil
	})
	r.regSym("__system_property_get", func(cpu *arm64.CPU) error {
		k := r.Mem.ReadCString(cpu.X[0])
		dst := cpu.X[1]
		val := ""
		switch k {
		case "ro.build.version.sdk":
			val = "34"
		case "ro.build.version.release":
			val = "14"
		case "ro.product.model":
			val = "Pixel 8"
		case "ro.product.manufacturer":
			val = "Google"
		case "ro.product.cpu.abi":
			val = "arm64-v8a"
		}
		if dst != 0 {
			_ = r.Mem.WriteBytes(dst, append([]byte(val), 0))
		}
		cpu.X[0] = uint64(len(val))
		return nil
	})
	r.regSym("clock_gettime", func(cpu *arm64.CPU) error {
		tsPtr := cpu.X[1]
		now := time.Now()
		if tsPtr != 0 {
			r.Mem.Write64(tsPtr, uint64(now.Unix()))
			r.Mem.Write64(tsPtr+8, uint64(now.Nanosecond()))
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("getrandom", func(cpu *arm64.CPU) error {
		buf, n := cpu.X[0], cpu.X[1]
		if sl, ok := r.Mem.Slice(buf, n); ok {
			_, _ = rand.Read(sl)
		}
		cpu.X[0] = n
		return nil
	})
	r.regSym("nanosleep", func(cpu *arm64.CPU) error {
		tsPtr := cpu.X[0]
		if tsPtr != 0 {
			sec := int64(r.Mem.Read64(tsPtr))
			nsec := int64(r.Mem.Read64(tsPtr + 8))
			d := time.Duration(sec)*time.Second + time.Duration(nsec)*time.Nanosecond
			if d > 100*time.Millisecond {
				d = 100 * time.Millisecond
			}
			if d > 0 {
				select {
				case <-time.After(d):
				case <-r.closedCh:
				}
			}
		} else {
			runtime.Gosched()
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("clock_nanosleep", func(cpu *arm64.CPU) error {
		tsPtr := cpu.X[2]
		if tsPtr != 0 {
			sec := int64(r.Mem.Read64(tsPtr))
			nsec := int64(r.Mem.Read64(tsPtr + 8))
			d := time.Duration(sec)*time.Second + time.Duration(nsec)*time.Nanosecond
			if d > 100*time.Millisecond {
				d = 100 * time.Millisecond
			}
			if d > 0 {
				select {
				case <-time.After(d):
				case <-r.closedCh:
				}
			}
		} else {
			runtime.Gosched()
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("sched_yield", func(cpu *arm64.CPU) error {
		runtime.Gosched()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("sched_getaffinity", func(cpu *arm64.CPU) error {
		cpusetsize, maskPtr := cpu.X[1], cpu.X[2]
		if maskPtr != 0 && cpusetsize >= 8 {
			r.Mem.Write64(maskPtr, 1)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("prctl", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("sigaction", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("__cxa_atexit", func(cpu *arm64.CPU) error {
		r.mu.Lock()
		r.atexitFns = append(r.atexitFns, cpu.X[0])
		r.mu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("__cxa_finalize", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("__register_atfork", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("dlsym", func(cpu *arm64.CPU) error {
		name := r.Mem.ReadCString(cpu.X[1])
		r.mu.Lock()
		va, ok := r.ExportSyms[name]
		if !ok {
			va = r.symTramp[name]
		}
		r.mu.Unlock()
		cpu.X[0] = va
		return nil
	})
	r.regSym("dl_iterate_phdr", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("abort", func(cpu *arm64.CPU) error {
		return fmt.Errorf("native abort() called from tid=%d LR=0x%x", cpu.ThreadID, cpu.X[30])
	})
	r.regSym("exit", func(cpu *arm64.CPU) error {
		return fmt.Errorf("native exit(%d)", int32(cpu.X[0]))
	})
	r.regSym("_exit", func(cpu *arm64.CPU) error {
		return fmt.Errorf("native _exit(%d)", int32(cpu.X[0]))
	})
	r.regSym("__assert2", func(cpu *arm64.CPU) error {
		file := r.Mem.ReadCString(cpu.X[0])
		line := int32(cpu.X[1])
		fn := r.Mem.ReadCString(cpu.X[2])
		expr := r.Mem.ReadCString(cpu.X[3])
		return fmt.Errorf("native assert failed: %s:%d %s: %s", file, line, fn, expr)
	})

	// ---- Math (libm) ----
	r.regSym("pow", func(cpu *arm64.CPU) error {
		cpu.SetD(0, math.Pow(cpu.GetD(0), cpu.GetD(1)))
		return nil
	})
	r.regSym("log", func(cpu *arm64.CPU) error {
		cpu.SetD(0, math.Log(cpu.GetD(0)))
		return nil
	})
	r.regSym("log10", func(cpu *arm64.CPU) error {
		cpu.SetD(0, math.Log10(cpu.GetD(0)))
		return nil
	})

	// ---- Real Concurrent Pthreads ----
	r.regSym("pthread_key_create", func(cpu *arm64.CPU) error {
		keyPtr := cpu.X[0]
		r.thMu.Lock()
		k := r.nextPthKey
		r.nextPthKey++
		r.thMu.Unlock()
		if keyPtr != 0 {
			r.Mem.Write32(keyPtr, k)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_key_delete", func(cpu *arm64.CPU) error {
		k := uint32(cpu.X[0])
		r.thMu.Lock()
		for _, ts := range r.threads {
			delete(ts.pthKeys, k)
		}
		r.thMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_getspecific", func(cpu *arm64.CPU) error {
		ts := r.threadOf(cpu)
		r.thMu.Lock()
		v := ts.pthKeys[uint32(cpu.X[0])]
		r.thMu.Unlock()
		cpu.X[0] = v
		return nil
	})
	r.regSym("pthread_setspecific", func(cpu *arm64.CPU) error {
		ts := r.threadOf(cpu)
		r.thMu.Lock()
		ts.pthKeys[uint32(cpu.X[0])] = cpu.X[1]
		r.thMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_once", func(cpu *arm64.CPU) error {
		oncePtr, initFn := cpu.X[0], cpu.X[1]
		r.pthOnceMu.Lock()
		done := r.pthOnce[oncePtr]
		if !done {
			r.pthOnce[oncePtr] = true
		}
		r.pthOnceMu.Unlock()
		if !done && initFn != 0 {
			if _, err := cpu.Call(initFn); err != nil {
				return err
			}
		}
		cpu.X[0] = 0
		return nil
	})
	for _, m := range []string{
		"pthread_mutex_init", "pthread_mutex_destroy", "pthread_mutex_trylock",
		"pthread_mutex_lock", "pthread_mutex_unlock",
		"pthread_mutexattr_init", "pthread_mutexattr_destroy", "pthread_mutexattr_settype",
		"pthread_rwlock_init", "pthread_rwlock_destroy",
		"pthread_rwlock_rdlock", "pthread_rwlock_wrlock", "pthread_rwlock_unlock",
		"pthread_attr_init", "pthread_attr_destroy", "pthread_attr_setstacksize",
		"pthread_detach",
		"geteuid", "getuid", "getgid", "getegid", "fchown", "fchmod", "chown", "chmod",
	} {
		r.regSym(m, func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	}
	r.regSym("pthread_join", func(cpu *arm64.CPU) error {
		tid := cpu.X[0]
		retPtr := cpu.X[1]
		r.thMu.Lock()
		ts := r.threads[tid]
		r.thMu.Unlock()
		if ts != nil {
			select {
			case <-ts.doneCh:
				if retPtr != 0 {
					r.Mem.Write64(retPtr, ts.retVal)
				}
			case <-r.closedCh:
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_create", func(cpu *arm64.CPU) error {
		tidPtr, startFn, arg := cpu.X[0], cpu.X[2], cpu.X[3]
		r.thMu.Lock()
		tid := r.nextTid
		r.nextTid++
		ts := &threadState{
			tid:       tid,
			errnoAddr: r.Mem.Calloc(1, 16),
			pthKeys:   make(map[uint32]uint64),
			doneCh:    make(chan struct{}),
		}
		r.threads[tid] = ts
		r.thMu.Unlock()
		if tidPtr != 0 {
			r.Mem.Write64(tidPtr, tid)
		}

		// Allocate dedicated 512 KiB guest stack + 4 KiB TLS for this pthread
		const thStackSize = 512 * 1024
		stackBase := r.Mem.Malloc(thStackSize)
		tlsBase := r.Mem.Calloc(1, 4096)

		thCPU := arm64.New(r.Mem, r.onTrap)
		thCPU.SP = (stackBase + thStackSize - 64) &^ 15
		thCPU.TLSAddr = tlsBase + 0x100
		thCPU.ThreadID = tid
		ts.cpu = thCPU
		thCPU.MaxSteps = 0 // long-lived worker / event-loop thread

		r.log("[elf] pthread_create(fn=0x%x, arg=0x%x) -> tid=%d", startFn, arg, tid)
		go func() {
			defer func() {
				atomic.AddUint64(&r.totalSteps, thCPU.Steps)
				close(ts.doneCh)
			}()
			ret, err := thCPU.Call(startFn, arg)
			ts.retVal = ret
			if err != nil {
				select {
				case <-r.closedCh:
				default:
					r.log("[elf-thread %d] exit err: %v", tid, err)
				}
			}
		}()
		runtime.Gosched()
		cpu.X[0] = 0
		return nil
	})

	// ---- Real Linux Futex + Syscall dispatcher (AArch64) ----
	r.regSym("syscall", func(cpu *arm64.CPU) error {
		num := cpu.X[0]
		switch num {
		case 278: // SYS_getrandom(buf, len, flags)
			buf, n := cpu.X[1], cpu.X[2]
			if sl, ok := r.Mem.Slice(buf, n); ok {
				_, _ = rand.Read(sl)
			}
			cpu.X[0] = n
		case 178: // SYS_gettid
			if cpu.ThreadID != 0 {
				cpu.X[0] = cpu.ThreadID
			} else {
				cpu.X[0] = 1000
			}
		case 98: // SYS_futex(uaddr, op, val, timeout, uaddr2, val3)
			uaddr := cpu.X[1]
			rawOp := int32(cpu.X[2])
			val := uint32(cpu.X[3])
			timeoutPtr := cpu.X[4]
			op := rawOp & 0x7f
			switch op {
			case 0, 9: // FUTEX_WAIT / FUTEX_WAIT_BITSET
				r.futexMu.Lock()
				cur := r.Mem.Read32(uaddr)
				if cur != val {
					r.futexMu.Unlock()
					r.setErrno(cpu, errEAGAIN)
					cpu.X[0] = ^uint64(0)
					return nil
				}
				ch := make(chan struct{}, 1)
				r.futexWaiters[uaddr] = append(r.futexWaiters[uaddr], ch)
				r.futexMu.Unlock()

				var timerCh <-chan time.Time
				if timeoutPtr != 0 {
					sec := int64(r.Mem.Read64(timeoutPtr))
					nsec := int64(r.Mem.Read64(timeoutPtr + 8))
					var d time.Duration
					if op == 9 { // FUTEX_WAIT_BITSET uses absolute time
						target := time.Unix(sec, nsec)
						d = time.Until(target)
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
				select {
				case <-ch:
					cpu.X[0] = 0
				case <-timerCh:
					r.futexMu.Lock()
					list := r.futexWaiters[uaddr]
					for i, w := range list {
						if w == ch {
							r.futexWaiters[uaddr] = append(list[:i], list[i+1:]...)
							break
						}
					}
					r.futexMu.Unlock()
					r.setErrno(cpu, errETIMEDOUT)
					cpu.X[0] = ^uint64(0)
				case <-r.closedCh:
					r.setErrno(cpu, errEINTR)
					cpu.X[0] = ^uint64(0)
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
				cpu.X[0] = uint64(woken)
			default:
				cpu.X[0] = 0
			}
		case 113: // SYS_clock_gettime
			now := time.Now()
			if cpu.X[2] != 0 {
				r.Mem.Write64(cpu.X[2], uint64(now.Unix()))
				r.Mem.Write64(cpu.X[2]+8, uint64(now.Nanosecond()))
			}
			cpu.X[0] = 0
		case 202, 242: // SYS_accept (202), SYS_accept4 (242)
			s1, s2, s3 := cpu.X[1], cpu.X[2], cpu.X[3]
			cpu.X[0], cpu.X[1], cpu.X[2] = cpu.X[1], cpu.X[2], cpu.X[3]
			if num == 242 {
				cpu.X[3] = cpu.X[4]
			} else {
				cpu.X[3] = 0
			}
			err := r.traps[r.symTramp["accept4"]](cpu)
			cpu.X[1], cpu.X[2], cpu.X[3] = s1, s2, s3
			return err
		case 291: // SYS_statx -> ENOSYS so Rust falls back to fstatat
			r.setErrno(cpu, errENOSYS)
			cpu.X[0] = ^uint64(0)
		default:
			r.setErrno(cpu, errENOSYS)
			cpu.X[0] = ^uint64(0)
		}
		return nil
	})

	// ---- VFS / POSIX File I/O + epoll / poll / pipes / eventfd ----
	r.initBionicFS()

	// ---- Real TCP + UDP POSIX Sockets ----
	r.initBionicNet()

	// ---- Android NDK (ALooper & AConfiguration) ----
	threadLooperAddr := func(cpu *arm64.CPU) uint64 {
		return r.looperAddr + cpu.ThreadID*16
	}
	r.regSym("ALooper_prepare", func(cpu *arm64.CPU) error { cpu.X[0] = threadLooperAddr(cpu); return nil })
	r.regSym("ALooper_forThread", func(cpu *arm64.CPU) error { cpu.X[0] = threadLooperAddr(cpu); return nil })
	r.regSym("ALooper_acquire", func(cpu *arm64.CPU) error { return nil })
	r.regSym("ALooper_release", func(cpu *arm64.CPU) error { return nil })
	r.regSym("ALooper_addFd", func(cpu *arm64.CPU) error {
		looper := cpu.X[0]
		fd := int32(cpu.X[1])
		ident := int32(cpu.X[2])
		events := int32(cpu.X[3])
		cb := cpu.X[4]
		data := cpu.X[5]
		r.looperMu.Lock()
		r.looperFds[fd] = looperWatch{looper: looper, fd: fd, ident: ident, events: events, cb: cb, data: data}
		r.looperMu.Unlock()
		if f := r.getFD(fd); f != nil {
			f.mu.Lock()
			f.LooperCb = cb
			f.LooperData = data
			f.mu.Unlock()
		}
		r.log("[alooper] addFd(looper=0x%x fd=%d ident=%d cb=0x%x data=0x%x)", looper, fd, ident, cb, data)
		cpu.X[0] = 1
		return nil
	})
	pollLooper := func(cpu *arm64.CPU) error {
		myLooper := threadLooperAddr(cpu)
		timeoutMs := int32(cpu.X[0])
		outFdPtr := cpu.X[1]
		outEventsPtr := cpu.X[2]
		outDataPtr := cpu.X[3]
		deadline := time.Time{}
		if timeoutMs > 0 {
			deadline = time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
		}
		for {
			// Check watched ALooper FDs belonging to this thread's ALooper
			r.looperMu.Lock()
			watches := make([]looperWatch, 0, len(r.looperFds))
			for _, w := range r.looperFds {
				if w.looper == myLooper {
					watches = append(watches, w)
				}
			}
			r.looperMu.Unlock()

			for _, w := range watches {
				f := r.getFD(w.fd)
				if f == nil {
					continue
				}
				f.mu.Lock()
				readable := (f.Kind == "pipe_r" && len(f.Buf) > 0) || (f.Kind == "eventfd" && f.EvVal > 0)
				f.mu.Unlock()
				if !readable {
					continue
				}
				if w.cb != 0 {
					res, err := cpu.Call(w.cb, uint64(uint32(w.fd)), 1, w.data)
					if err != nil {
						return err
					}
					if int32(res) == 0 {
						r.looperMu.Lock()
						delete(r.looperFds, w.fd)
						r.looperMu.Unlock()
					}
					cpu.X[0] = ^uint64(1) // ALOOPER_POLL_CALLBACK (-2)
					return nil
				}
				if outFdPtr != 0 {
					r.Mem.Write32(outFdPtr, uint32(w.fd))
				}
				if outEventsPtr != 0 {
					r.Mem.Write32(outEventsPtr, 1)
				}
				if outDataPtr != 0 {
					r.Mem.Write64(outDataPtr, w.data)
				}
				cpu.X[0] = uint64(int64(w.ident))
				return nil
			}
			if timeoutMs == 0 {
				cpu.X[0] = ^uint64(2) // ALOOPER_POLL_TIMEOUT (-3)
				return nil
			}
			var timerCh <-chan time.Time
			if timeoutMs > 0 {
				rem := time.Until(deadline)
				if rem <= 0 {
					cpu.X[0] = ^uint64(2)
					return nil
				}
				timerCh = time.After(rem)
			}
			ioCh := r.ioNotifyCh()
			select {
			case <-r.looperWakeCh:
				cpu.X[0] = ^uint64(0) // ALOOPER_POLL_WAKE (-1)
				return nil
			case <-ioCh:
			case <-timerCh:
				cpu.X[0] = ^uint64(2)
				return nil
			case <-r.closedCh:
				cpu.X[0] = ^uint64(3) // ALOOPER_POLL_ERROR (-4)
				return nil
			}
		}
	}
	r.regSym("ALooper_pollOnce", pollLooper)
	r.regSym("ALooper_pollAll", pollLooper)
	r.regSym("ALooper_wake", func(cpu *arm64.CPU) error {
		select {
		case r.looperWakeCh <- struct{}{}:
		default:
		}
		r.signalIO()
		return nil
	})
	r.regSym("AConfiguration_new", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.Mem.Calloc(1, 32)
		return nil
	})
	r.regSym("AConfiguration_getDensity", func(cpu *arm64.CPU) error {
		cpu.X[0] = 440
		return nil
	})

	// ---- Process stubs (not applicable in browser sandbox) ----
	for _, fn := range []string{"fork", "execvp", "waitpid"} {
		r.regSym(fn, func(cpu *arm64.CPU) error {
			r.setErrno(cpu, errENOSYS)
			cpu.X[0] = ^uint64(0)
			return nil
		})
	}
	for _, fn := range []string{"setsid", "setpgid", "setuid", "setgid", "setgroups", "chroot"} {
		r.regSym(fn, func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	}
}

// PumpALooper runs any readable ALooper callback non-blockingly on the main CPU.
func (r *Runtime) PumpALooper() {
	if !r.mainCPUMu.TryLock() {
		return
	}
	defer r.mainCPUMu.Unlock()
	mainLooper := r.looperAddr + r.CPU.ThreadID*16
	r.looperMu.Lock()
	watches := make([]looperWatch, 0, len(r.looperFds))
	for _, w := range r.looperFds {
		if w.looper == mainLooper {
			watches = append(watches, w)
		}
	}
	r.looperMu.Unlock()
	for _, w := range watches {
		f := r.getFD(w.fd)
		if f == nil || w.cb == 0 {
			continue
		}
		f.mu.Lock()
		readable := (f.Kind == "pipe_r" && len(f.Buf) > 0) || (f.Kind == "eventfd" && f.EvVal > 0)
		f.mu.Unlock()
		if !readable {
			continue
		}
		res, err := r.CPU.Call(w.cb, uint64(uint32(w.fd)), 1, w.data)
		if err != nil {
			r.log("[alooper] cb(fd=%d) err: %v", w.fd, err)
		} else if int32(res) == 0 {
			r.looperMu.Lock()
			delete(r.looperFds, w.fd)
			r.looperMu.Unlock()
		}
	}
}

func (r *Runtime) initBionicFS() {
	normPath := func(p string) string {
		if p == "" {
			return "/"
		}
		return path.Clean(p)
	}
	pathIno := func(p string) uint64 {
		var h uint64 = 14695981039346656037
		for i := 0; i < len(p); i++ {
			h ^= uint64(p[i])
			h *= 1099511628211
		}
		if h < 100 {
			h += 100
		}
		return h
	}
	writeStat := func(buf uint64, p string, isDir bool, size int64) {
		if buf == 0 {
			return
		}
		if sl, ok := r.Mem.Slice(buf, 128); ok {
			clear(sl)
			var mode uint32 = 0100644
			if isDir {
				mode = 0040755
			}
			now := uint64(time.Now().Unix())
			binary.LittleEndian.PutUint64(sl[0:], 1)
			binary.LittleEndian.PutUint64(sl[8:], pathIno(p))
			binary.LittleEndian.PutUint32(sl[16:], mode)
			binary.LittleEndian.PutUint32(sl[20:], 1)
			binary.LittleEndian.PutUint64(sl[48:], uint64(size))
			binary.LittleEndian.PutUint32(sl[56:], 4096)
			binary.LittleEndian.PutUint64(sl[72:], now)
			binary.LittleEndian.PutUint64(sl[88:], now)
			binary.LittleEndian.PutUint64(sl[104:], now)
		}
	}

	openPath := func(cpu *arm64.CPU, p string, flags int) int32 {
		p = normPath(p)
		if p == "/dev/null" {
			return r.allocFD(&VFSFile{Path: p, Kind: "devnull", Flags: flags})
		}
		if p == "/dev/urandom" || p == "/dev/random" {
			return r.allocFD(&VFSFile{Path: p, Kind: "urandom", Flags: flags})
		}
		const oCreat = 0x40
		const oTrunc = 0x200
		const oDirectory = 0x4000
		if data, ok := r.Env.VFS.ReadFileView(p); ok {
			if (flags & oTrunc) != 0 {
				data = nil
				_ = r.Env.VFS.WriteFile(p, nil)
			}
			return r.allocFD(&VFSFile{Path: p, Data: data, Flags: flags})
		}
		if ex, isDir := r.Env.VFS.Exists(p); (ex && isDir) || (flags&oDirectory) != 0 {
			entries := r.Env.VFS.ListDir(p)
			return r.allocFD(&VFSFile{Path: p, IsDir: true, DirEnt: entries, Flags: flags})
		}
		if (flags & oCreat) != 0 {
			_ = r.Env.VFS.WriteFile(p, nil)
			return r.allocFD(&VFSFile{Path: p, Data: []byte{}, Flags: flags})
		}
		r.setErrno(cpu, errENOENT)
		return -1
	}

	r.regSym("open", func(cpu *arm64.CPU) error {
		p := r.Mem.ReadCString(cpu.X[0])
		fd := openPath(cpu, p, int(cpu.X[1]))
		cpu.X[0] = uint64(int64(fd))
		return nil
	})
	r.regSym("openat", func(cpu *arm64.CPU) error {
		dirfd := int32(cpu.X[0])
		p := r.Mem.ReadCString(cpu.X[1])
		flags := int(cpu.X[2])
		if !strings.HasPrefix(p, "/") && dirfd >= 0 {
			if df := r.getFD(dirfd); df != nil {
				p = path.Join(df.Path, p)
			}
		}
		fd := openPath(cpu, p, flags)
		cpu.X[0] = uint64(int64(fd))
		return nil
	})
	r.regSym("close", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		r.fdMu.Lock()
		f := r.fds[fd]
		delete(r.fds, fd)
		r.fdMu.Unlock()
		if f != nil {
			f.mu.Lock()
			f.Closed = true
			peer := f.Peer
			sock := f.Sock
			f.mu.Unlock()
			if peer != nil {
				peer.mu.Lock()
				peer.Closed = true
				peer.mu.Unlock()
			}
			if sock != nil {
				sock.Close()
			}
			r.signalIO()
		}
		r.looperMu.Lock()
		delete(r.looperFds, fd)
		r.looperMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("read", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		buf, n := cpu.X[1], cpu.X[2]
		f := r.getFD(fd)
		if f == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		if f.Sock != nil {
			// Delegate socket read to recv(fd, buf, n, 0)
			saved := cpu.X[3]
			cpu.X[3] = 0
			err := r.traps[r.symTramp["recv"]](cpu)
			cpu.X[3] = saved
			return err
		}
		switch f.Kind {
		case "devnull":
			cpu.X[0] = 0
			return nil
		case "urandom":
			if sl, ok := r.Mem.Slice(buf, n); ok {
				_, _ = rand.Read(sl)
			}
			cpu.X[0] = n
			return nil
		case "pipe_r":
			for {
				f.mu.Lock()
				if len(f.Buf) > 0 {
					k := uint64(len(f.Buf))
					if k > n {
						k = n
					}
					if sl, ok := r.Mem.Slice(buf, k); ok {
						copy(sl, f.Buf[:k])
					}
					f.Buf = f.Buf[k:]
					f.mu.Unlock()
					cpu.X[0] = k
					return nil
				}
				closed := f.Closed
				nonBlk := (f.Flags & sockNonBlk) != 0
				f.mu.Unlock()
				if closed {
					cpu.X[0] = 0
					return nil
				}
				if nonBlk {
					r.setErrno(cpu, errEAGAIN)
					cpu.X[0] = ^uint64(0)
					return nil
				}
				ch := r.ioNotifyCh()
				select {
				case <-ch:
				case <-r.closedCh:
					cpu.X[0] = 0
					return nil
				}
			}
		case "eventfd":
			for {
				f.mu.Lock()
				if f.EvVal > 0 {
					if n >= 8 {
						r.Mem.Write64(buf, f.EvVal)
						f.EvVal = 0
						f.mu.Unlock()
						cpu.X[0] = 8
						return nil
					}
					f.mu.Unlock()
					r.setErrno(cpu, errEINVAL)
					cpu.X[0] = ^uint64(0)
					return nil
				}
				nonBlk := (f.Flags & sockNonBlk) != 0
				f.mu.Unlock()
				if nonBlk {
					r.setErrno(cpu, errEAGAIN)
					cpu.X[0] = ^uint64(0)
					return nil
				}
				ch := r.ioNotifyCh()
				select {
				case <-ch:
				case <-r.closedCh:
					cpu.X[0] = 0
					return nil
				}
			}
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.Path != "" && r.Env != nil && r.Env.VFS != nil {
			if cur, ok := r.Env.VFS.ReadFileView(f.Path); ok {
				f.Data = cur
			}
		}
		if f.Offset >= int64(len(f.Data)) {
			cpu.X[0] = 0
			return nil
		}
		avail := uint64(len(f.Data)) - uint64(f.Offset)
		if avail > n {
			avail = n
		}
		if sl, ok := r.Mem.Slice(buf, avail); ok {
			copy(sl, f.Data[f.Offset:f.Offset+int64(avail)])
		}
		f.Offset += int64(avail)
		cpu.X[0] = avail
		return nil
	})
	preadFn := func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		buf, n := cpu.X[1], cpu.X[2]
		off := int64(cpu.X[3])
		f := r.getFD(fd)
		if f == nil || off < 0 {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		f.mu.Lock()
		if f.Path != "" && r.Env != nil && r.Env.VFS != nil {
			if cur, ok := r.Env.VFS.ReadFileView(f.Path); ok {
				f.Data = cur
			}
		}
		defer f.mu.Unlock()
		if off >= int64(len(f.Data)) {
			cpu.X[0] = 0
			return nil
		}
		avail := uint64(len(f.Data)) - uint64(off)
		if avail > n {
			avail = n
		}
		if sl, ok := r.Mem.Slice(buf, avail); ok {
			copy(sl, f.Data[off:off+int64(avail)])
		}
		cpu.X[0] = avail
		return nil
	}
	r.regSym("pread", preadFn)
	r.regSym("pread64", preadFn)
	pwriteFn := func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		buf, n := cpu.X[1], cpu.X[2]
		off := int64(cpu.X[3])
		f := r.getFD(fd)
		if f == nil || off < 0 {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		data := r.Mem.ReadBytes(buf, n)
		f.mu.Lock()
		if f.Path != "" && r.Env != nil && r.Env.VFS != nil {
			if cur, ok := r.Env.VFS.ReadFileView(f.Path); ok {
				f.Data = cur
			}
		}
		newLen := int64(len(f.Data))
		end := off + int64(len(data))
		if end > newLen {
			newLen = end
		}
		next := make([]byte, newLen)
		copy(next, f.Data)
		copy(next[off:end], data)
		f.Data = next
		p := f.Path
		f.mu.Unlock()
		if p != "" && r.Env != nil && r.Env.VFS != nil {
			_ = r.Env.VFS.WriteFile(p, next)
		}
		cpu.X[0] = uint64(len(data))
		return nil
	}
	r.regSym("pwrite", pwriteFn)
	r.regSym("pwrite64", pwriteFn)
	writeFD := func(cpu *arm64.CPU, fd int32, data []byte) int64 {
		f := r.getFD(fd)
		if f == nil {
			r.setErrno(cpu, errEBADF)
			return -1
		}
		if f.Sock != nil {
			f.Sock.mu.Lock()
			tc := f.Sock.tcpConn
			f.Sock.mu.Unlock()
			if tc == nil {
				r.setErrno(cpu, errENOTCONN)
				return -1
			}
			w, err := tc.Write(data)
			if err != nil {
				r.setErrno(cpu, errEIO)
				return -1
			}
			return int64(w)
		}
		switch f.Kind {
		case "stdout", "stderr":
			s := strings.TrimRight(string(data), "\n")
			if s != "" {
				r.log("[native/%s] %s", f.Kind, s)
			}
			return int64(len(data))
		case "devnull":
			return int64(len(data))
		case "pipe_w":
			if f.Peer != nil {
				f.Peer.mu.Lock()
				f.Peer.Buf = append(f.Peer.Buf, data...)
				f.Peer.mu.Unlock()
				r.signalIO()
			}
			return int64(len(data))
		case "eventfd":
			if len(data) >= 8 {
				f.mu.Lock()
				f.EvVal += binary.LittleEndian.Uint64(data[:8])
				f.mu.Unlock()
				r.signalIO()
			}
			return int64(len(data))
		}
		f.mu.Lock()
		if f.Path != "" && r.Env != nil && r.Env.VFS != nil {
			if cur, ok := r.Env.VFS.ReadFileView(f.Path); ok {
				f.Data = cur
			}
		}
		newLen := int64(len(f.Data))
		end := f.Offset + int64(len(data))
		if end > newLen {
			newLen = end
		}
		next := make([]byte, newLen)
		copy(next, f.Data)
		copy(next[f.Offset:end], data)
		f.Data = next
		f.Offset = end
		p := f.Path
		f.mu.Unlock()
		if p != "" && r.Env != nil && r.Env.VFS != nil {
			_ = r.Env.VFS.WriteFile(p, next)
		}
		return int64(len(data))
	}
	r.regSym("write", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		buf, n := cpu.X[1], cpu.X[2]
		sl, ok := r.Mem.Slice(buf, n)
		if !ok {
			cpu.X[0] = ^uint64(0)
			return nil
		}
		cp := make([]byte, len(sl))
		copy(cp, sl)
		cpu.X[0] = uint64(writeFD(cpu, fd, cp))
		return nil
	})
	r.regSym("writev", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		iov, iovcnt := cpu.X[1], int(int32(cpu.X[2]))
		var total int64
		for i := 0; i < iovcnt; i++ {
			base := r.Mem.Read64(iov + uint64(i)*16)
			length := r.Mem.Read64(iov + uint64(i)*16 + 8)
			if length == 0 {
				continue
			}
			if sl, ok := r.Mem.Slice(base, length); ok {
				cp := make([]byte, len(sl))
				copy(cp, sl)
				w := writeFD(cpu, fd, cp)
				if w < 0 {
					cpu.X[0] = ^uint64(0)
					return nil
				}
				total += w
			}
		}
		cpu.X[0] = uint64(total)
		return nil
	})
	lseekFn := func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		off := int64(cpu.X[1])
		whence := int32(cpu.X[2])
		f := r.getFD(fd)
		if f == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		f.mu.Lock()
		if f.Path != "" && !f.IsDir && r.Env != nil && r.Env.VFS != nil {
			if cur, ok := r.Env.VFS.ReadFileView(f.Path); ok {
				f.Data = cur
			}
		}
		switch whence {
		case 0:
			f.Offset = off
		case 1:
			f.Offset += off
		case 2:
			f.Offset = int64(len(f.Data)) + off
		}
		if f.Offset < 0 {
			f.Offset = 0
		}
		res := f.Offset
		f.mu.Unlock()
		cpu.X[0] = uint64(res)
		return nil
	}
	r.regSym("lseek", lseekFn)
	r.regSym("lseek64", lseekFn)
	ftruncateFn := func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		length := int64(cpu.X[1])
		f := r.getFD(fd)
		if f == nil || length < 0 {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		f.mu.Lock()
		if f.Path != "" && r.Env != nil && r.Env.VFS != nil {
			if cur, ok := r.Env.VFS.ReadFileView(f.Path); ok {
				f.Data = cur
			}
		}
		next := make([]byte, length)
		copy(next, f.Data)
		f.Data = next
		p := f.Path
		f.mu.Unlock()
		if p != "" && r.Env != nil && r.Env.VFS != nil {
			_ = r.Env.VFS.WriteFile(p, next)
		}
		cpu.X[0] = 0
		return nil
	}
	r.regSym("ftruncate", ftruncateFn)
	r.regSym("ftruncate64", ftruncateFn)
	statPath := func(cpu *arm64.CPU, p string, buf uint64) uint64 {
		p = normPath(p)
		if data, ok := r.Env.VFS.ReadFileView(p); ok {
			writeStat(buf, p, false, int64(len(data)))
			return 0
		}
		if ex, isDir := r.Env.VFS.Exists(p); ex && isDir {
			writeStat(buf, p, true, 4096)
			return 0
		}
		r.setErrno(cpu, errENOENT)
		return ^uint64(0)
	}
	r.regSym("stat", func(cpu *arm64.CPU) error {
		cpu.X[0] = statPath(cpu, r.Mem.ReadCString(cpu.X[0]), cpu.X[1])
		return nil
	})
	r.regSym("lstat", func(cpu *arm64.CPU) error {
		cpu.X[0] = statPath(cpu, r.Mem.ReadCString(cpu.X[0]), cpu.X[1])
		return nil
	})
	r.regSym("fstat", func(cpu *arm64.CPU) error {
		f := r.getFD(int32(cpu.X[0]))
		if f == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		f.mu.Lock()
		if f.Path != "" && !f.IsDir && r.Env != nil && r.Env.VFS != nil {
			if cur, ok := r.Env.VFS.ReadFileView(f.Path); ok {
				f.Data = cur
			}
		}
		writeStat(cpu.X[1], f.Path, f.IsDir, int64(len(f.Data)))
		f.mu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("fstatat", func(cpu *arm64.CPU) error {
		dirfd := int32(cpu.X[0])
		p := r.Mem.ReadCString(cpu.X[1])
		if !strings.HasPrefix(p, "/") && dirfd >= 0 {
			if df := r.getFD(dirfd); df != nil {
				p = path.Join(df.Path, p)
			}
		}
		cpu.X[0] = statPath(cpu, p, cpu.X[2])
		return nil
	})
	r.regSym("mkdir", func(cpu *arm64.CPU) error {
		r.Env.VFS.MkdirAll(normPath(r.Mem.ReadCString(cpu.X[0])))
		cpu.X[0] = 0
		return nil
	})
	r.regSym("rmdir", func(cpu *arm64.CPU) error {
		if r.Env.VFS.Remove(normPath(r.Mem.ReadCString(cpu.X[0]))) {
			cpu.X[0] = 0
		} else {
			r.setErrno(cpu, errENOENT)
			cpu.X[0] = ^uint64(0)
		}
		return nil
	})
	r.regSym("access", func(cpu *arm64.CPU) error {
		p := normPath(r.Mem.ReadCString(cpu.X[0]))
		if ex, _ := r.Env.VFS.Exists(p); ex {
			cpu.X[0] = 0
		} else {
			r.setErrno(cpu, errENOENT)
			cpu.X[0] = ^uint64(0)
		}
		return nil
	})
	r.regSym("faccessat", func(cpu *arm64.CPU) error {
		dirfd := int32(cpu.X[0])
		p := r.Mem.ReadCString(cpu.X[1])
		if !strings.HasPrefix(p, "/") && dirfd >= 0 {
			if df := r.getFD(dirfd); df != nil {
				p = path.Join(df.Path, p)
			}
		}
		if ex, _ := r.Env.VFS.Exists(normPath(p)); ex {
			cpu.X[0] = 0
		} else {
			r.setErrno(cpu, errENOENT)
			cpu.X[0] = ^uint64(0)
		}
		return nil
	})
	r.regSym("unlink", func(cpu *arm64.CPU) error {
		r.Env.VFS.Remove(normPath(r.Mem.ReadCString(cpu.X[0])))
		cpu.X[0] = 0
		return nil
	})
	r.regSym("unlinkat", func(cpu *arm64.CPU) error {
		dirfd := int32(cpu.X[0])
		p := r.Mem.ReadCString(cpu.X[1])
		if !strings.HasPrefix(p, "/") && dirfd >= 0 {
			if df := r.getFD(dirfd); df != nil {
				p = path.Join(df.Path, p)
			}
		}
		r.Env.VFS.Remove(normPath(p))
		cpu.X[0] = 0
		return nil
	})
	r.regSym("rename", func(cpu *arm64.CPU) error {
		oldp := normPath(r.Mem.ReadCString(cpu.X[0]))
		newp := normPath(r.Mem.ReadCString(cpu.X[1]))
		if data, ok := r.Env.VFS.ReadFile(oldp); ok {
			_ = r.Env.VFS.WriteFile(newp, data)
			r.Env.VFS.Remove(oldp)
			cpu.X[0] = 0
			return nil
		}
		r.setErrno(cpu, errENOENT)
		cpu.X[0] = ^uint64(0)
		return nil
	})
	r.regSym("link", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("chmod", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("fsync", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("getcwd", func(cpu *arm64.CPU) error {
		buf, sz := cpu.X[0], cpu.X[1]
		cwd := r.Env.VFS.DataDir
		if buf != 0 && sz > uint64(len(cwd)) {
			_ = r.Mem.WriteBytes(buf, append([]byte(cwd), 0))
			cpu.X[0] = buf
			return nil
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("chdir", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("realpath", func(cpu *arm64.CPU) error {
		p := normPath(r.Mem.ReadCString(cpu.X[0]))
		dst := cpu.X[1]
		if dst == 0 {
			dst = r.Mem.AllocCString(p)
		} else {
			_ = r.Mem.WriteBytes(dst, append([]byte(p), 0))
		}
		cpu.X[0] = dst
		return nil
	})
	r.regSym("readlink", func(cpu *arm64.CPU) error {
		r.setErrno(cpu, errEINVAL)
		cpu.X[0] = ^uint64(0)
		return nil
	})

	// Directory iteration
	var dirMu sync.Mutex
	dirMap := map[uint64]int32{}
	r.regSym("opendir", func(cpu *arm64.CPU) error {
		p := normPath(r.Mem.ReadCString(cpu.X[0]))
		if ex, isDir := r.Env.VFS.Exists(p); !ex || !isDir {
			r.setErrno(cpu, errENOENT)
			cpu.X[0] = 0
			return nil
		}
		fd := r.allocFD(&VFSFile{Path: p, IsDir: true, DirEnt: r.Env.VFS.ListDir(p)})
		dirPtr := r.Mem.Calloc(1, 320)
		dirMu.Lock()
		dirMap[dirPtr] = fd
		dirMu.Unlock()
		cpu.X[0] = dirPtr
		return nil
	})
	r.regSym("fdopendir", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		dirPtr := r.Mem.Calloc(1, 320)
		dirMu.Lock()
		dirMap[dirPtr] = fd
		dirMu.Unlock()
		cpu.X[0] = dirPtr
		return nil
	})
	r.regSym("dirfd", func(cpu *arm64.CPU) error {
		dirMu.Lock()
		fd := dirMap[cpu.X[0]]
		dirMu.Unlock()
		cpu.X[0] = uint64(int64(fd))
		return nil
	})
	r.regSym("readdir", func(cpu *arm64.CPU) error {
		dirPtr := cpu.X[0]
		dirMu.Lock()
		fd, ok := dirMap[dirPtr]
		dirMu.Unlock()
		if !ok {
			cpu.X[0] = 0
			return nil
		}
		f := r.getFD(fd)
		if f == nil {
			cpu.X[0] = 0
			return nil
		}
		f.mu.Lock()
		if f.DirIdx >= len(f.DirEnt) {
			f.mu.Unlock()
			cpu.X[0] = 0
			return nil
		}
		name := f.DirEnt[f.DirIdx]
		f.DirIdx++
		idx := f.DirIdx
		fp := f.Path
		f.mu.Unlock()
		entPtr := dirPtr + 16
		if sl, ok := r.Mem.Slice(entPtr, 280); ok {
			clear(sl)
			binary.LittleEndian.PutUint64(sl[0:], uint64(idx+10))
			binary.LittleEndian.PutUint64(sl[8:], uint64(idx))
			binary.LittleEndian.PutUint16(sl[16:], 280)
			if ex, isDir := r.Env.VFS.Exists(path.Join(fp, name)); ex && isDir {
				sl[18] = 4 // DT_DIR
			} else {
				sl[18] = 8 // DT_REG
			}
			copy(sl[19:274], name)
		}
		cpu.X[0] = entPtr
		return nil
	})
	r.regSym("closedir", func(cpu *arm64.CPU) error {
		dirMu.Lock()
		fd, ok := dirMap[cpu.X[0]]
		if ok {
			delete(dirMap, cpu.X[0])
		}
		dirMu.Unlock()
		if ok {
			r.fdMu.Lock()
			delete(r.fds, fd)
			r.fdMu.Unlock()
		}
		cpu.X[0] = 0
		return nil
	})

	// Pipes, eventfd, real epoll, real poll, fcntl, ioctl, dup2, socketpair
	makePipe := func(fdsPtr uint64, flags int) uint64 {
		rf := &VFSFile{Path: "pipe:r", Kind: "pipe_r", Flags: flags}
		wf := &VFSFile{Path: "pipe:w", Kind: "pipe_w", Flags: flags, Peer: rf}
		rfd := r.allocFD(rf)
		wfd := r.allocFD(wf)
		r.Mem.Write32(fdsPtr, uint32(rfd))
		r.Mem.Write32(fdsPtr+4, uint32(wfd))
		return 0
	}
	r.regSym("pipe", func(cpu *arm64.CPU) error { cpu.X[0] = makePipe(cpu.X[0], 0); return nil })
	r.regSym("pipe2", func(cpu *arm64.CPU) error { cpu.X[0] = makePipe(cpu.X[0], int(cpu.X[1])); return nil })
	r.regSym("socketpair", func(cpu *arm64.CPU) error { cpu.X[0] = makePipe(cpu.X[3], int(cpu.X[1])); return nil })
	r.regSym("eventfd", func(cpu *arm64.CPU) error {
		fd := r.allocFD(&VFSFile{Path: "eventfd", Kind: "eventfd", EvVal: cpu.X[0], Flags: int(cpu.X[1])})
		cpu.X[0] = uint64(int64(fd))
		return nil
	})
	r.regSym("epoll_create1", func(cpu *arm64.CPU) error {
		fd := r.allocFD(&VFSFile{Path: "epoll", Kind: "epoll", EpollMap: make(map[int32]epollEntry)})
		cpu.X[0] = uint64(int64(fd))
		return nil
	})
	r.regSym("epoll_ctl", func(cpu *arm64.CPU) error {
		epfd := int32(cpu.X[0])
		op := int32(cpu.X[1])
		fd := int32(cpu.X[2])
		evPtr := cpu.X[3]
		ep := r.getFD(epfd)
		if ep == nil || ep.Kind != "epoll" {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		ep.mu.Lock()
		switch op {
		case 1, 3: // EPOLL_CTL_ADD, EPOLL_CTL_MOD
			if evPtr != 0 {
				events := r.Mem.Read32(evPtr)
				data := r.Mem.Read64(evPtr + 8) // AArch64 struct epoll_event: events(0), pad(4), data(8)
				ep.EpollMap[fd] = epollEntry{events: events, data: data}
			}
		case 2: // EPOLL_CTL_DEL
			delete(ep.EpollMap, fd)
		}
		ep.mu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	checkFDReady := func(fd int32, want uint32) uint32 {
		f := r.getFD(fd)
		if f == nil {
			return 0
		}
		const (
			epIn  = 0x001
			epOut = 0x004
			epErr = 0x008
			epHup = 0x010
		)
		var rev uint32
		if f.Sock != nil {
			if (want&epIn) != 0 && f.Sock.readable() {
				rev |= epIn
			}
			if (want&epOut) != 0 && f.Sock.writable() {
				rev |= epOut
			}
			f.Sock.mu.Lock()
			if f.Sock.connectErr != 0 {
				rev |= epErr | epOut
			}
			if f.Sock.closed || f.Sock.eof {
				rev |= epHup
			}
			f.Sock.mu.Unlock()
			return rev
		}
		f.mu.Lock()
		switch f.Kind {
		case "pipe_r":
			if (want&epIn) != 0 && len(f.Buf) > 0 {
				rev |= epIn
			}
			if f.Closed {
				rev |= epHup
			}
		case "pipe_w":
			if (want & epOut) != 0 {
				rev |= epOut
			}
		case "eventfd":
			if (want&epIn) != 0 && f.EvVal > 0 {
				rev |= epIn
			}
			if (want & epOut) != 0 {
				rev |= epOut
			}
		}
		f.mu.Unlock()
		return rev
	}
	r.regSym("epoll_wait", func(cpu *arm64.CPU) error {
		epfd := int32(cpu.X[0])
		evOut := cpu.X[1]
		maxEv := int(int32(cpu.X[2]))
		timeoutMs := int32(cpu.X[3])
		ep := r.getFD(epfd)
		if ep == nil || ep.Kind != "epoll" {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		deadline := time.Time{}
		if timeoutMs > 0 {
			deadline = time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
		}
		for {
			ep.mu.Lock()
			snapshot := make(map[int32]epollEntry, len(ep.EpollMap))
			for k, v := range ep.EpollMap {
				snapshot[k] = v
			}
			ep.mu.Unlock()

			count := 0
			for fd, ent := range snapshot {
				if count >= maxEv {
					break
				}
				if rev := checkFDReady(fd, ent.events); rev != 0 {
					off := evOut + uint64(count)*16
					r.Mem.Write32(off, rev)
					r.Mem.Write32(off+4, 0)
					r.Mem.Write64(off+8, ent.data)
					count++
				}
			}
			if count > 0 || timeoutMs == 0 {
				cpu.X[0] = uint64(count)
				return nil
			}
			var timerCh <-chan time.Time
			if timeoutMs > 0 {
				rem := time.Until(deadline)
				if rem <= 0 {
					cpu.X[0] = 0
					return nil
				}
				timerCh = time.After(rem)
			}
			ch := r.ioNotifyCh()
			select {
			case <-ch:
			case <-timerCh:
				cpu.X[0] = 0
				return nil
			case <-r.closedCh:
				r.setErrno(cpu, errEINTR)
				cpu.X[0] = ^uint64(0)
				return nil
			}
		}
	})
	r.regSym("poll", func(cpu *arm64.CPU) error {
		fdsPtr := cpu.X[0]
		nfds := int(cpu.X[1])
		timeoutMs := int32(cpu.X[2])
		deadline := time.Time{}
		if timeoutMs > 0 {
			deadline = time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
		}
		for {
			ready := 0
			for i := 0; i < nfds; i++ {
				off := fdsPtr + uint64(i)*8
				fd := int32(r.Mem.Read32(off))
				ev := uint32(r.Mem.Read16(off + 4))
				rev := checkFDReady(fd, ev)
				r.Mem.Write16(off+6, uint16(rev))
				if rev != 0 {
					ready++
				}
			}
			if ready > 0 || timeoutMs == 0 {
				cpu.X[0] = uint64(ready)
				return nil
			}
			var timerCh <-chan time.Time
			if timeoutMs > 0 {
				rem := time.Until(deadline)
				if rem <= 0 {
					cpu.X[0] = 0
					return nil
				}
				timerCh = time.After(rem)
			}
			ch := r.ioNotifyCh()
			select {
			case <-ch:
			case <-timerCh:
				cpu.X[0] = 0
				return nil
			case <-r.closedCh:
				r.setErrno(cpu, errEINTR)
				cpu.X[0] = ^uint64(0)
				return nil
			}
		}
	})
	r.regSym("fcntl", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		cmd := int32(cpu.X[1])
		arg := int(cpu.X[2])
		f := r.getFD(fd)
		if f == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		switch cmd {
		case 0, 1030: // F_DUPFD, F_DUPFD_CLOEXEC
			newFD := r.allocFD(f)
			cpu.X[0] = uint64(int64(newFD))
		case 3: // F_GETFL
			f.mu.Lock()
			fl := f.Flags
			f.mu.Unlock()
			cpu.X[0] = uint64(fl)
		case 4: // F_SETFL
			f.mu.Lock()
			f.Flags = arg
			if f.Sock != nil {
				f.Sock.mu.Lock()
				f.Sock.nonBlock = (arg & sockNonBlk) != 0
				f.Sock.mu.Unlock()
			}
			f.mu.Unlock()
			cpu.X[0] = 0
		case 5: // F_GETLK: report F_UNLCK (2) in struct flock->l_type
			if argPtr := cpu.X[2]; argPtr != 0 {
				r.Mem.Write16(argPtr, 2) // F_UNLCK
			}
			cpu.X[0] = 0
		default:
			cpu.X[0] = 0
		}
		return nil
	})
	r.regSym("gettimeofday", func(cpu *arm64.CPU) error {
		if tv := cpu.X[0]; tv != 0 {
			now := time.Now()
			r.Mem.Write64(tv, uint64(now.Unix()))
			r.Mem.Write64(tv+8, uint64(now.Nanosecond()/1000))
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("localtime_r", func(cpu *arm64.CPU) error {
		sec := int64(r.Mem.Read64(cpu.X[0]))
		dst := cpu.X[1]
		if dst != 0 {
			t := time.Unix(sec, 0).Local()
			r.Mem.Write32(dst+0, uint32(t.Second()))
			r.Mem.Write32(dst+4, uint32(t.Minute()))
			r.Mem.Write32(dst+8, uint32(t.Hour()))
			r.Mem.Write32(dst+12, uint32(t.Day()))
			r.Mem.Write32(dst+16, uint32(t.Month()-1))
			r.Mem.Write32(dst+20, uint32(t.Year()-1900))
			r.Mem.Write32(dst+24, uint32(t.Weekday()))
			r.Mem.Write32(dst+28, uint32(t.YearDay()-1))
			r.Mem.Write32(dst+32, 0)
		}
		cpu.X[0] = dst
		return nil
	})
	r.regSym("strcspn", func(cpu *arm64.CPU) error {
		s := r.Mem.ReadCString(cpu.X[0])
		rej := r.Mem.ReadCString(cpu.X[1])
		idx := strings.IndexAny(s, rej)
		if idx < 0 {
			idx = len(s)
		}
		cpu.X[0] = uint64(idx)
		return nil
	})
	r.regSym("strspn", func(cpu *arm64.CPU) error {
		s := r.Mem.ReadCString(cpu.X[0])
		acc := r.Mem.ReadCString(cpu.X[1])
		n := 0
		for n < len(s) && strings.IndexByte(acc, s[n]) >= 0 {
			n++
		}
		cpu.X[0] = uint64(n)
		return nil
	})
	r.regSym("log2f", func(cpu *arm64.CPU) error {
		f := math.Float32frombits(uint32(cpu.V[0][0]))
		cpu.V[0][0] = uint64(math.Float32bits(float32(math.Log2(float64(f)))))
		return nil
	})
	r.regSym("qsort", func(cpu *arm64.CPU) error {
		base, nmemb, size, cmp := cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[3]
		if nmemb <= 1 || size == 0 || cmp == 0 {
			return nil
		}
		tmp := make([]byte, size)
		scratch := r.Mem.Malloc(size)
		defer r.Mem.Free(scratch)
		for gap := nmemb / 2; gap > 0; gap /= 2 {
			for i := gap; i < nmemb; i++ {
				if src, ok := r.Mem.Slice(base+i*size, size); ok {
					copy(tmp, src)
				}
				_ = r.Mem.WriteBytes(scratch, tmp)
				j := i
				for j >= gap {
					res, err := cpu.Call(cmp, base+(j-gap)*size, scratch)
					if err != nil || int32(res) <= 0 {
						break
					}
					if s, ok := r.Mem.Slice(base+(j-gap)*size, size); ok {
						if d, ok2 := r.Mem.Slice(base+j*size, size); ok2 {
							copy(d, s)
						}
					}
					j -= gap
				}
				if d, ok := r.Mem.Slice(base+j*size, size); ok {
					copy(d, tmp)
				}
			}
		}
		return nil
	})
	r.regSym("ioctl", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		req := uint32(cpu.X[1])
		argPtr := cpu.X[2]
		if req == 0x5421 && argPtr != 0 { // FIONBIO
			nb := r.Mem.Read32(argPtr) != 0
			if f := r.getFD(fd); f != nil {
				f.mu.Lock()
				if nb {
					f.Flags |= sockNonBlk
				} else {
					f.Flags &^= sockNonBlk
				}
				if f.Sock != nil {
					f.Sock.mu.Lock()
					f.Sock.nonBlock = nb
					f.Sock.mu.Unlock()
				}
				f.mu.Unlock()
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("dup2", func(cpu *arm64.CPU) error {
		oldfd, newfd := int32(cpu.X[0]), int32(cpu.X[1])
		r.fdMu.Lock()
		if f, ok := r.fds[oldfd]; ok {
			r.fds[newfd] = f
		}
		r.fdMu.Unlock()
		cpu.X[0] = uint64(int64(newfd))
		return nil
	})
}
