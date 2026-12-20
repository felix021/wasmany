package linux

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/felix021/wasmany/pkg/cpu/x86"
)

// Clean-room dynamic libc.so.6 / libm.so.6 / libpthread.so.0 / libdl.so.2 symbol
// trampoline runtime so dynamically linked x86 & x86_64 Linux binaries run directly
// without requiring an external 50 MB glibc rootfs!

const (
	pseudoStdinHandle  = 0x7001
	pseudoStdoutHandle = 0x7002
	pseudoStderrHandle = 0x7003
	pseudoFileBase     = 0x7100
)

func (r *Runtime) initLibcGlobals() {
	r.errnoAddr = r.Mem.Calloc(1, 8)
	r.optindAddr = r.Mem.Calloc(1, 8)
	r.Mem.Write32(r.optindAddr, 1)
	r.optargAddr = r.Mem.Calloc(1, 8)
	r.environAddr = r.Mem.Calloc(1, 8)
}

func (r *Runtime) lookupLibcDataGlobal(name string) (uint64, bool) {
	switch name {
	case "stdin", "_IO_2_1_stdin_":
		p := r.Mem.Calloc(1, 8)
		r.writePtr(p, pseudoStdinHandle)
		return p, true
	case "stdout", "_IO_2_1_stdout_":
		p := r.Mem.Calloc(1, 8)
		r.writePtr(p, pseudoStdoutHandle)
		return p, true
	case "stderr", "_IO_2_1_stderr_":
		p := r.Mem.Calloc(1, 8)
		r.writePtr(p, pseudoStderrHandle)
		return p, true
	case "environ", "__environ", "_environ":
		return r.environAddr, true
	case "optind":
		return r.optindAddr, true
	case "optarg":
		return r.optargAddr, true
	case "errno":
		return r.errnoAddr, true
	}
	return 0, false
}

func (r *Runtime) writePtr(addr, val uint64) {
	if r.Mode64 {
		r.Mem.Write64(addr, val)
	} else {
		r.Mem.Write32(addr, uint32(val))
	}
}

func (r *Runtime) readPtr(addr uint64) uint64 {
	if r.Mode64 {
		return r.Mem.Read64(addr)
	}
	return uint64(r.Mem.Read32(addr))
}

func (r *Runtime) cArg(c *x86.CPU, idx int) uint64 {
	if r.Mode64 {
		regs := [6]int{x86.RDI, x86.RSI, x86.RDX, x86.RCX, x86.R8, x86.R9}
		if idx < 6 {
			return c.Reg[regs[idx]]
		}
		return r.Mem.Read64(c.Reg[x86.RSP] + 8 + uint64(idx-6)*8)
	}
	return uint64(r.Mem.Read32(uint64(uint32(c.Reg[x86.RSP]) + 4 + uint32(idx)*4)))
}

func (r *Runtime) cRet(c *x86.CPU, val uint64) {
	if r.Mode64 {
		c.Reg[x86.RAX] = val
		c.RIP = c.Pop(64)
	} else {
		c.SetReg(x86.RAX, 32, false, val)
		c.RIP = c.Pop(32)
	}
}

func (r *Runtime) cRetF64(c *x86.CPU, val float64) {
	if r.Mode64 {
		c.XMMSetF64(0, 0, val)
		c.RIP = c.Pop(64)
	} else {
		// 32-bit x86 System V returns float/double in ST(0)!
		c.FPUTop = (c.FPUTop - 1) & 7
		c.FPU[c.FPUTop] = val
		c.RIP = c.Pop(32)
	}
}

func (r *Runtime) cArgF64(c *x86.CPU, xmmIdx int, stackSlot32 int) float64 {
	if r.Mode64 {
		return c.XMMGetF64(xmmIdx, 0)
	}
	return r.Mem.ReadF64(uint64(uint32(c.Reg[x86.RSP]) + 4 + uint32(stackSlot32)*4))
}

func (r *Runtime) fileHandleToFD(h uint64) int {
	switch h {
	case pseudoStdinHandle, 0:
		return 0
	case pseudoStdoutHandle, 1:
		return 1
	case pseudoStderrHandle, 2:
		return 2
	default:
		if h >= pseudoFileBase && h < pseudoFileBase+0x10000 {
			return int(h - pseudoFileBase)
		}
		// Sometimes stdin/stdout global address itself was passed before deref
		p := r.readPtr(h)
		if p == pseudoStdinHandle {
			return 0
		}
		if p == pseudoStdoutHandle {
			return 1
		}
		if p == pseudoStderrHandle {
			return 2
		}
		return 1
	}
}

func (r *Runtime) handleTrampoline(c *x86.CPU, addr uint64) error {
	sym, ok := r.trampByAddr[addr]
	if !ok {
		r.cRet(c, 0)
		return nil
	}
	if r.handleNetLibcSym(c, sym) {
		return nil
	}

	switch sym {
	case "__libc_start_main":
		mainFn := r.cArg(c, 0)
		argc := r.cArg(c, 1)
		argv := r.cArg(c, 2)
		initFn := r.cArg(c, 3)
		envp := argv + (argc+1)*8
		if !r.Mode64 {
			envp = argv + (argc+1)*4
		}
		// Run init / .init_array constructors
		if initFn != 0 && (initFn < c.TrampolineBase || initFn >= c.TrampolineEnd) {
			if r.Mode64 {
				_, _ = c.CallGuest64(initFn, argc, argv, envp)
			} else {
				_, _ = c.CallStdcall32(initFn, uint32(argc), uint32(argv), uint32(envp))
			}
		}
		for _, fn := range r.initFuncs {
			if fn != 0 && (fn < c.TrampolineBase || fn >= c.TrampolineEnd) {
				if r.Mode64 {
					_, _ = c.CallGuest64(fn, argc, argv, envp)
				} else {
					_, _ = c.CallStdcall32(fn, uint32(argc), uint32(argv), uint32(envp))
				}
			}
		}
		var rc uint64
		var err error
		if r.Mode64 {
			rc, err = c.CallGuest64(mainFn, argc, argv, envp)
		} else {
			rc32, e32 := c.CallStdcall32(mainFn, uint32(argc), uint32(argv), uint32(envp))
			rc = uint64(rc32)
			err = e32
		}
		if err != nil {
			return err
		}
		c.ExitCode = int(int32(rc))
		return x86.ErrProcessExited

	case "exit", "_exit", "_Exit", "quick_exit":
		c.ExitCode = int(int32(r.cArg(c, 0)))
		return x86.ErrProcessExited

	case "abort":
		c.ExitCode = 134
		return x86.ErrProcessExited

	case "__cxa_atexit", "atexit", "__cxa_finalize", "__gmon_start__", "_ITM_registerTMCloneTable", "_ITM_deregisterTMCloneTable", "setlocale":
		r.cRet(c, 0)
		return nil

	case "__errno_location", "___errno_location":
		r.cRet(c, r.errnoAddr)
		return nil

	case "malloc", "valloc":
		r.cRet(c, r.Mem.Malloc(r.cArg(c, 0)))
		return nil
	case "calloc":
		r.cRet(c, r.Mem.Calloc(r.cArg(c, 0), r.cArg(c, 1)))
		return nil
	case "realloc":
		r.cRet(c, r.Mem.Realloc(r.cArg(c, 0), r.cArg(c, 1)))
		return nil
	case "aligned_alloc", "memalign":
		r.cRet(c, r.Mem.Malloc(r.cArg(c, 1)))
		return nil
	case "posix_memalign":
		memptr := r.cArg(c, 0)
		sz := r.cArg(c, 2)
		r.writePtr(memptr, r.Mem.Malloc(sz))
		r.cRet(c, 0)
		return nil
	case "free":
		r.Mem.Free(r.cArg(c, 0))
		r.cRet(c, 0)
		return nil

	case "strlen":
		s := r.Mem.ReadCString(r.cArg(c, 0))
		r.cRet(c, uint64(len(s)))
		return nil
	case "strnlen":
		s := r.Mem.ReadCString(r.cArg(c, 0))
		mx := int(r.cArg(c, 1))
		if len(s) > mx {
			r.cRet(c, uint64(mx))
		} else {
			r.cRet(c, uint64(len(s)))
		}
		return nil
	case "strdup":
		s := r.Mem.ReadCString(r.cArg(c, 0))
		p := r.Mem.Malloc(uint64(len(s) + 1))
		r.Mem.WriteBytes(p, append([]byte(s), 0))
		r.cRet(c, p)
		return nil
	case "strcpy", "stpcpy":
		dst := r.cArg(c, 0)
		s := r.Mem.ReadCString(r.cArg(c, 1))
		r.Mem.WriteBytes(dst, append([]byte(s), 0))
		if sym == "stpcpy" {
			r.cRet(c, dst+uint64(len(s)))
		} else {
			r.cRet(c, dst)
		}
		return nil
	case "strncpy":
		dst, src, n := r.cArg(c, 0), r.cArg(c, 1), int(r.cArg(c, 2))
		s := r.Mem.ReadCString(src)
		buf := make([]byte, n)
		copy(buf, s)
		r.Mem.WriteBytes(dst, buf)
		r.cRet(c, dst)
		return nil
	case "strcat":
		dst := r.cArg(c, 0)
		d := r.Mem.ReadCString(dst)
		s := r.Mem.ReadCString(r.cArg(c, 1))
		r.Mem.WriteBytes(dst+uint64(len(d)), append([]byte(s), 0))
		r.cRet(c, dst)
		return nil
	case "strcmp", "strcoll":
		a := r.Mem.ReadCString(r.cArg(c, 0))
		b := r.Mem.ReadCString(r.cArg(c, 1))
		r.cRet(c, uint64(int64(strings.Compare(a, b))))
		return nil
	case "strcasecmp":
		a := strings.ToLower(r.Mem.ReadCString(r.cArg(c, 0)))
		b := strings.ToLower(r.Mem.ReadCString(r.cArg(c, 1)))
		r.cRet(c, uint64(int64(strings.Compare(a, b))))
		return nil
	case "strncmp":
		a := r.Mem.ReadCString(r.cArg(c, 0))
		b := r.Mem.ReadCString(r.cArg(c, 1))
		n := int(r.cArg(c, 2))
		if len(a) > n {
			a = a[:n]
		}
		if len(b) > n {
			b = b[:n]
		}
		r.cRet(c, uint64(int64(strings.Compare(a, b))))
		return nil
	case "strchr":
		p := r.cArg(c, 0)
		ch := byte(r.cArg(c, 1))
		s := r.Mem.ReadCString(p)
		if ch == 0 {
			r.cRet(c, p+uint64(len(s)))
			return nil
		}
		if idx := strings.IndexByte(s, ch); idx >= 0 {
			r.cRet(c, p+uint64(idx))
		} else {
			r.cRet(c, 0)
		}
		return nil
	case "strrchr":
		p := r.cArg(c, 0)
		ch := byte(r.cArg(c, 1))
		s := r.Mem.ReadCString(p)
		if idx := strings.LastIndexByte(s, ch); idx >= 0 {
			r.cRet(c, p+uint64(idx))
		} else {
			r.cRet(c, 0)
		}
		return nil
	case "strstr":
		p := r.cArg(c, 0)
		hay := r.Mem.ReadCString(p)
		needle := r.Mem.ReadCString(r.cArg(c, 1))
		if idx := strings.Index(hay, needle); idx >= 0 {
			r.cRet(c, p+uint64(idx))
		} else {
			r.cRet(c, 0)
		}
		return nil
	case "memcpy", "memmove", "mempcpy":
		dst, src, n := r.cArg(c, 0), r.cArg(c, 1), r.cArg(c, 2)
		if n > 0 {
			if b := r.Mem.ReadBytes(src, n); len(b) > 0 {
				r.Mem.WriteBytes(dst, b)
			}
		}
		if sym == "mempcpy" {
			r.cRet(c, dst+n)
		} else {
			r.cRet(c, dst)
		}
		return nil
	case "memset":
		dst, val, n := r.cArg(c, 0), byte(r.cArg(c, 1)), r.cArg(c, 2)
		if n > 0 {
			buf := make([]byte, n)
			for i := range buf {
				buf[i] = val
			}
			r.Mem.WriteBytes(dst, buf)
		}
		r.cRet(c, dst)
		return nil
	case "memcmp":
		p1, p2, n := r.cArg(c, 0), r.cArg(c, 1), r.cArg(c, 2)
		var cmp int64
		for i := uint64(0); i < n; i++ {
			b1 := r.Mem.Read8(p1 + i)
			b2 := r.Mem.Read8(p2 + i)
			if b1 != b2 {
				cmp = int64(b1) - int64(b2)
				break
			}
		}
		r.cRet(c, uint64(cmp))
		return nil

	case "puts":
		s := r.Mem.ReadCString(r.cArg(c, 0)) + "\n"
		r.writeDirectFD(1, []byte(s))
		r.cRet(c, uint64(len(s)))
		return nil
	case "putchar", "putc", "fputc":
		ch := byte(r.cArg(c, 0))
		fd := 1
		if sym != "putchar" {
			fd = r.fileHandleToFD(r.cArg(c, 1))
		}
		r.writeDirectFD(fd, []byte{ch})
		r.cRet(c, uint64(ch))
		return nil
	case "fputs":
		s := r.Mem.ReadCString(r.cArg(c, 0))
		fd := r.fileHandleToFD(r.cArg(c, 1))
		r.writeDirectFD(fd, []byte(s))
		r.cRet(c, uint64(len(s)))
		return nil
	case "printf", "__printf_chk":
		startIdx := 0
		if sym == "__printf_chk" {
			startIdx = 1
		}
		fmtStr := r.Mem.ReadCString(r.cArg(c, startIdx))
		out := r.formatCPrintf(c, fmtStr, startIdx+1)
		r.writeDirectFD(1, []byte(out))
		r.cRet(c, uint64(len(out)))
		return nil
	case "fprintf", "__fprintf_chk":
		fd := r.fileHandleToFD(r.cArg(c, 0))
		startIdx := 1
		if sym == "__fprintf_chk" {
			startIdx = 2
		}
		fmtStr := r.Mem.ReadCString(r.cArg(c, startIdx))
		out := r.formatCPrintf(c, fmtStr, startIdx+1)
		r.writeDirectFD(fd, []byte(out))
		r.cRet(c, uint64(len(out)))
		return nil
	case "sprintf":
		dst := r.cArg(c, 0)
		fmtStr := r.Mem.ReadCString(r.cArg(c, 1))
		out := r.formatCPrintf(c, fmtStr, 2)
		r.Mem.WriteBytes(dst, append([]byte(out), 0))
		r.cRet(c, uint64(len(out)))
		return nil
	case "snprintf", "__snprintf_chk":
		dst := r.cArg(c, 0)
		maxN := int(r.cArg(c, 1))
		startIdx := 2
		if sym == "__snprintf_chk" {
			startIdx = 4
		}
		fmtStr := r.Mem.ReadCString(r.cArg(c, startIdx))
		out := r.formatCPrintf(c, fmtStr, startIdx+1)
		fullLen := len(out)
		if maxN > 0 {
			if len(out) >= maxN {
				out = out[:maxN-1]
			}
			r.Mem.WriteBytes(dst, append([]byte(out), 0))
		}
		r.cRet(c, uint64(fullLen))
		return nil

	case "fopen", "fopen64":
		fname := r.Mem.ReadCString(r.cArg(c, 0))
		mode := r.Mem.ReadCString(r.cArg(c, 1))
		flags := 0
		if strings.Contains(mode, "w") {
			flags = 01101 // O_CREAT | O_TRUNC | O_WRONLY
		} else if strings.Contains(mode, "a") {
			flags = 02101 // O_CREAT | O_APPEND | O_WRONLY
		}
		fd := int64(r.posixOpen(fname, flags))
		if fd < 0 {
			r.cRet(c, 0)
		} else {
			r.cRet(c, pseudoFileBase+uint64(fd))
		}
		return nil
	case "fclose":
		fd := r.fileHandleToFD(r.cArg(c, 0))
		if fd >= 3 {
			r.posixClose(fd)
		}
		r.cRet(c, 0)
		return nil
	case "fread":
		ptr, size, nmemb, stream := r.cArg(c, 0), r.cArg(c, 1), r.cArg(c, 2), r.cArg(c, 3)
		total := size * nmemb
		if size == 0 || total == 0 {
			r.cRet(c, 0)
			return nil
		}
		n := r.posixRead(r.fileHandleToFD(stream), ptr, total)
		if int64(n) <= 0 {
			r.cRet(c, 0)
		} else {
			r.cRet(c, n/size)
		}
		return nil
	case "fwrite":
		ptr, size, nmemb, stream := r.cArg(c, 0), r.cArg(c, 1), r.cArg(c, 2), r.cArg(c, 3)
		total := size * nmemb
		if size == 0 || total == 0 {
			r.cRet(c, 0)
			return nil
		}
		n := r.posixWrite(r.fileHandleToFD(stream), ptr, total)
		r.cRet(c, n/size)
		return nil
	case "fseek", "fseeko":
		fd := r.fileHandleToFD(r.cArg(c, 0))
		off := int64(r.cArg(c, 1))
		whence := int(r.cArg(c, 2))
		res := int64(r.posixLseek(fd, off, whence))
		if res < 0 {
			r.cRet(c, ^uint64(0))
		} else {
			r.cRet(c, 0)
		}
		return nil
	case "ftell", "ftello":
		fd := r.fileHandleToFD(r.cArg(c, 0))
		r.cRet(c, r.posixLseek(fd, 0, 1))
		return nil
	case "fflush":
		r.cRet(c, 0)
		return nil
	case "fileno":
		r.cRet(c, uint64(r.fileHandleToFD(r.cArg(c, 0))))
		return nil

	case "atoi", "atol", "atoll":
		s := strings.TrimSpace(r.Mem.ReadCString(r.cArg(c, 0)))
		v, _ := strconv.ParseInt(s, 10, 64)
		r.cRet(c, uint64(v))
		return nil
	case "strtol", "strtoll":
		p := r.cArg(c, 0)
		endPtr := r.cArg(c, 1)
		base := int(r.cArg(c, 2))
		raw := r.Mem.ReadCString(p)
		trim := strings.TrimLeft(raw, " \t\n\r")
		lead := len(raw) - len(trim)
		end := 0
		for end < len(trim) {
			ch := trim[end]
			if end == 0 && (ch == '+' || ch == '-') {
				end++
				continue
			}
			if (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') {
				end++
			} else {
				break
			}
		}
		v, _ := strconv.ParseInt(trim[:end], base, 64)
		if endPtr != 0 {
			r.writePtr(endPtr, p+uint64(lead+end))
		}
		r.cRet(c, uint64(v))
		return nil
	case "getenv":
		key := r.Mem.ReadCString(r.cArg(c, 0))
		prefix := key + "="
		for _, kv := range r.EnvVars {
			if strings.HasPrefix(kv, prefix) {
				r.cRet(c, r.Mem.AllocCString(strings.TrimPrefix(kv, prefix)))
				return nil
			}
		}
		r.cRet(c, 0)
		return nil

	case "time":
		now := uint64(time.Now().Unix())
		if tp := r.cArg(c, 0); tp != 0 {
			r.writePtr(tp, now)
		}
		r.cRet(c, now)
		return nil
	case "clock_gettime":
		tp := r.cArg(c, 1)
		now := time.Now()
		if tp != 0 {
			if r.Mode64 {
				r.Mem.Write64(tp, uint64(now.Unix()))
				r.Mem.Write64(tp+8, uint64(now.Nanosecond()))
			} else {
				r.Mem.Write32(tp, uint32(now.Unix()))
				r.Mem.Write32(tp+4, uint32(now.Nanosecond()))
			}
		}
		r.cRet(c, 0)
		return nil
	case "usleep", "sleep":
		time.Sleep(time.Millisecond)
		r.cRet(c, 0)
		return nil

	case "qsort":
		base, nmemb, size, compar := r.cArg(c, 0), int(r.cArg(c, 1)), r.cArg(c, 2), r.cArg(c, 3)
		if nmemb > 1 && size > 0 {
			items := make([][]byte, nmemb)
			for i := 0; i < nmemb; i++ {
				items[i] = r.Mem.ReadBytes(base+uint64(i)*size, size)
			}
			tA := r.Mem.Malloc(size)
			tB := r.Mem.Malloc(size)
			sort.SliceStable(items, func(i, j int) bool {
				r.Mem.WriteBytes(tA, items[i])
				r.Mem.WriteBytes(tB, items[j])
				var cmp int32
				if r.Mode64 {
					rv, _ := c.CallGuest64(compar, tA, tB)
					cmp = int32(rv)
				} else {
					rv, _ := c.CallStdcall32(compar, uint32(tA), uint32(tB))
					cmp = int32(rv)
				}
				return cmp < 0
			})
			for i := 0; i < nmemb; i++ {
				r.Mem.WriteBytes(base+uint64(i)*size, items[i])
			}
		}
		r.cRet(c, 0)
		return nil

	// libm math functions
	case "sin":
		r.cRetF64(c, math.Sin(r.cArgF64(c, 0, 0)))
		return nil
	case "cos":
		r.cRetF64(c, math.Cos(r.cArgF64(c, 0, 0)))
		return nil
	case "tan":
		r.cRetF64(c, math.Tan(r.cArgF64(c, 0, 0)))
		return nil
	case "sqrt":
		r.cRetF64(c, math.Sqrt(r.cArgF64(c, 0, 0)))
		return nil
	case "log":
		r.cRetF64(c, math.Log(r.cArgF64(c, 0, 0)))
		return nil
	case "exp":
		r.cRetF64(c, math.Exp(r.cArgF64(c, 0, 0)))
		return nil
	case "floor":
		r.cRetF64(c, math.Floor(r.cArgF64(c, 0, 0)))
		return nil
	case "ceil":
		r.cRetF64(c, math.Ceil(r.cArgF64(c, 0, 0)))
		return nil
	case "fabs":
		r.cRetF64(c, math.Abs(r.cArgF64(c, 0, 0)))
		return nil
	case "pow":
		r.cRetF64(c, math.Pow(r.cArgF64(c, 0, 0), r.cArgF64(c, 1, 2)))
		return nil
	case "atan2":
		r.cRetF64(c, math.Atan2(r.cArgF64(c, 0, 0), r.cArgF64(c, 1, 2)))
		return nil

	case "uname":
		r.cRet(c, r.posixUname(r.cArg(c, 0)))
		return nil
	case "getcwd":
		buf, sz := r.cArg(c, 0), r.cArg(c, 1)
		if buf == 0 {
			buf = r.Mem.AllocCString(r.Cwd)
			r.cRet(c, buf)
		} else if int64(r.posixGetcwd(buf, sz)) > 0 {
			r.cRet(c, buf)
		} else {
			r.cRet(c, 0)
		}
		return nil
	case "chdir":
		r.cRet(c, r.posixChdir(r.Mem.ReadCString(r.cArg(c, 0))))
		return nil
	case "mkdir":
		p := r.resolvePath(r.Mem.ReadCString(r.cArg(c, 0)))
		r.mu.Lock()
		r.mkdirAllLocked(p)
		r.mu.Unlock()
		r.cRet(c, 0)
		return nil
	case "unlink", "remove", "rmdir":
		r.cRet(c, r.posixUnlink(r.Mem.ReadCString(r.cArg(c, 0))))
		return nil
	case "rename":
		r.cRet(c, r.posixRename(r.Mem.ReadCString(r.cArg(c, 0)), r.Mem.ReadCString(r.cArg(c, 1))))
		return nil
	case "access":
		r.cRet(c, r.posixAccess(r.Mem.ReadCString(r.cArg(c, 0))))
		return nil
	case "getpid", "gettid":
		r.cRet(c, 1000)
		return nil
	case "getuid", "geteuid", "getgid", "getegid":
		r.cRet(c, 0)
		return nil
	case "gettimeofday":
		tp := r.cArg(c, 0)
		now := time.Now()
		if tp != 0 {
			if r.Mode64 {
				r.Mem.Write64(tp, uint64(now.Unix()))
				r.Mem.Write64(tp+8, uint64(now.Nanosecond()/1000))
			} else {
				r.Mem.Write32(tp, uint32(now.Unix()))
				r.Mem.Write32(tp+4, uint32(now.Nanosecond()/1000))
			}
		}
		r.cRet(c, 0)
		return nil
	case "rand", "random":
		r.cRet(c, uint64((c.Steps*1103515245+12345)>>16)&0x7fffffff)
		return nil
	case "srand", "srandom":
		r.cRet(c, 0)
		return nil
	// POSIX syscall wrappers in libc
	case "write":
		r.cRet(c, r.posixWrite(int(int32(r.cArg(c, 0))), r.cArg(c, 1), r.cArg(c, 2)))
		return nil
	case "read":
		r.cRet(c, r.posixRead(int(int32(r.cArg(c, 0))), r.cArg(c, 1), r.cArg(c, 2)))
		return nil
	case "open", "open64":
		r.cRet(c, r.posixOpen(r.Mem.ReadCString(r.cArg(c, 0)), int(r.cArg(c, 1))))
		return nil
	case "close":
		r.cRet(c, r.posixClose(int(int32(r.cArg(c, 0)))))
		return nil
	case "isatty":
		fd := int(int32(r.cArg(c, 0)))
		if fd >= 0 && fd <= 2 {
			r.cRet(c, 1)
		} else {
			r.cRet(c, 0)
		}
		return nil
	}

	r.cRet(c, 0)
	return nil
}

func (r *Runtime) writeDirectFD(fd int, data []byte) {
	r.mu.Lock()
	ofd := r.fds[fd]
	notifyUI := false
	if ofd != nil {
		switch ofd.kind {
		case fdStdout:
			r.stdoutBuf.Write(data)
			notifyUI = true
		case fdStderr:
			r.stderrBuf.Write(data)
			notifyUI = true
		case fdFile:
			cur := r.Files[ofd.path]
			endPos := int(ofd.pos) + len(data)
			if endPos > len(cur) {
				grown := make([]byte, endPos)
				copy(grown, cur)
				cur = grown
			}
			copy(cur[int(ofd.pos):endPos], data)
			r.Files[ofd.path] = cur
			ofd.pos = int64(endPos)
		}
	} else {
		r.stdoutBuf.Write(data)
		notifyUI = true
	}
	r.mu.Unlock()
	if notifyUI && r.OnUIUpdate != nil {
		r.OnUIUpdate()
	}
}

func (r *Runtime) formatCPrintf(c *x86.CPU, format string, firstIntArg int) string {
	var out strings.Builder
	intIdx := firstIntArg
	xmmIdx := 0
	stack32Off := firstIntArg

	nextInt := func() uint64 {
		if r.Mode64 {
			v := r.cArg(c, intIdx)
			intIdx++
			return v
		}
		v := uint64(r.Mem.Read32(uint64(uint32(c.Reg[x86.RSP]) + 4 + uint32(stack32Off)*4)))
		stack32Off++
		return v
	}
	nextInt64 := func(isLongLong bool) int64 {
		if r.Mode64 {
			return int64(nextInt())
		}
		if isLongLong {
			lo := uint64(r.Mem.Read32(uint64(uint32(c.Reg[x86.RSP]) + 4 + uint32(stack32Off)*4)))
			hi := uint64(r.Mem.Read32(uint64(uint32(c.Reg[x86.RSP]) + 4 + uint32(stack32Off+1)*4)))
			stack32Off += 2
			return int64((hi << 32) | lo)
		}
		return int64(int32(nextInt()))
	}
	nextUint64 := func(isLongLong bool) uint64 {
		if r.Mode64 {
			return nextInt()
		}
		if isLongLong {
			lo := uint64(r.Mem.Read32(uint64(uint32(c.Reg[x86.RSP]) + 4 + uint32(stack32Off)*4)))
			hi := uint64(r.Mem.Read32(uint64(uint32(c.Reg[x86.RSP]) + 4 + uint32(stack32Off+1)*4)))
			stack32Off += 2
			return (hi << 32) | lo
		}
		return nextInt()
	}
	nextFloat := func() float64 {
		if r.Mode64 {
			if xmmIdx < 8 {
				f := c.XMMGetF64(xmmIdx, 0)
				xmmIdx++
				return f
			}
			return math.Float64frombits(nextInt())
		}
		f := r.Mem.ReadF64(uint64(uint32(c.Reg[x86.RSP]) + 4 + uint32(stack32Off)*4))
		stack32Off += 2
		return f
	}

	for i := 0; i < len(format); i++ {
		if format[i] != '%' {
			out.WriteByte(format[i])
			continue
		}
		i++
		if i >= len(format) {
			break
		}
		if format[i] == '%' {
			out.WriteByte('%')
			continue
		}
		startSpec := i
		// Parse flags, width, precision, length modifiers
		for i < len(format) && strings.ContainsRune("-+ #0", rune(format[i])) {
			i++
		}
		if i < len(format) && format[i] == '*' {
			_ = nextInt()
			i++
		} else {
			for i < len(format) && format[i] >= '0' && format[i] <= '9' {
				i++
			}
		}
		if i < len(format) && format[i] == '.' {
			i++
			if i < len(format) && format[i] == '*' {
				_ = nextInt()
				i++
			} else {
				for i < len(format) && format[i] >= '0' && format[i] <= '9' {
					i++
				}
			}
		}
		isLong := false
		isLongLong := false
		for i < len(format) && (format[i] == 'l' || format[i] == 'h' || format[i] == 'z' || format[i] == 'j' || format[i] == 't') {
			if format[i] == 'l' {
				if isLong {
					isLongLong = true
				}
				isLong = true
			} else if format[i] == 'z' || format[i] == 'j' {
				isLong = true
				if r.Mode64 {
					isLongLong = true
				}
			}
			i++
		}
		if i >= len(format) {
			break
		}
		verb := format[i]
		// Extract clean Go fmt spec without C length modifiers
		rawMod := format[startSpec:i]
		cleanMod := strings.TrimRight(rawMod, "lhztj")
		goFmt := "%" + cleanMod + string(verb)

		switch verb {
		case 'd', 'i':
			v := nextInt64(isLongLong || (isLong && r.Mode64))
			if !isLong && !isLongLong {
				v = int64(int32(v))
			}
			out.WriteString(fmt.Sprintf("%"+cleanMod+"d", v))
		case 'u':
			v := nextUint64(isLongLong || (isLong && r.Mode64))
			if !isLong && !isLongLong {
				v &= 0xffffffff
			}
			out.WriteString(fmt.Sprintf("%"+cleanMod+"d", v))
		case 'x', 'X', 'o':
			v := nextUint64(isLongLong || (isLong && r.Mode64))
			if !isLong && !isLongLong {
				v &= 0xffffffff
			}
			out.WriteString(fmt.Sprintf(goFmt, v))
		case 'p':
			v := nextInt()
			out.WriteString(fmt.Sprintf("0x%x", v))
		case 'c':
			v := nextInt()
			out.WriteByte(byte(v))
		case 's':
			ptr := nextInt()
			if ptr == 0 {
				out.WriteString("(null)")
			} else {
				out.WriteString(fmt.Sprintf(goFmt, r.Mem.ReadCString(ptr)))
			}
		case 'f', 'F', 'e', 'E', 'g', 'G':
			f := nextFloat()
			out.WriteString(fmt.Sprintf(goFmt, f))
		default:
			out.WriteByte(verb)
		}
	}
	return out.String()
}
