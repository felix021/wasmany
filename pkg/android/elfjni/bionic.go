package elfjni

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"math"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/felix021/wasmany/internal/guesttime"
	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	errENOENT       = 2
	errEINTR        = 4
	errEIO          = 5
	errENXIO        = 6
	errEBADF        = 9
	errEAGAIN       = 11
	errENOMEM       = 12
	errEACCES       = 13
	errEFAULT       = 14
	errEEXIST       = 17
	errENOTDIR      = 20
	errEISDIR       = 21
	errEINVAL       = 22
	errENOSYS       = 38
	errEOVERFLOW    = 75
	errEMSGSIZE     = 90
	errETIMEDOUT    = 110
	errECONNREFUSED = 111
)

func (r *Runtime) setErrno(cpu *arm64.CPU, e int32) {
	ts := r.threadOf(cpu)
	r.Mem.Write32(ts.errnoAddr, uint32(e))
}

func (r *Runtime) getErrno(cpu *arm64.CPU) int32 {
	ts := r.threadOf(cpu)
	return int32(r.Mem.Read32(ts.errnoAddr))
}

func (r *Runtime) regSym(name string, fn TrapFunc) {
	addr := r.allocTrap(name, fn)
	r.trapMu.Lock()
	r.symTramp[name] = addr
	r.hostSyms[name] = addr
	r.trapMu.Unlock()
}

// Leaf handlers cannot call Java, guest code, or application callbacks.
// Only reentrant handlers need goroutine-local CPU tracking for nested JNI.
func (r *Runtime) regLeaf(name string, fn TrapFunc) {
	r.regSym(name, fn)
	r.trapMu.Lock()
	if r.leafTraps == nil {
		r.leafTraps = make(map[uint64]bool)
	}
	r.leafTraps[r.symTramp[name]] = true
	r.trapMu.Unlock()
}

// regCoreLeaf is regLeaf for a handler that does the same as kind.
func (r *Runtime) regCoreLeaf(name string, kind mem.HostLeaf, fn TrapFunc) {
	r.regLeaf(name, fn)
	r.trapMu.Lock()
	if r.coreLeaves == nil {
		r.coreLeaves = make(map[uint64]mem.HostLeaf)
	}
	r.coreLeaves[r.symTramp[name]] = kind
	r.trapMu.Unlock()
}

func (r *Runtime) allocFD(f *VFSFile) int32 {
	r.fdMu.Lock()
	if r.isClosed() {
		r.fdMu.Unlock()
		if f.Sock != nil {
			f.Sock.Close()
		}
		return -1
	}
	fd := r.nextFD
	r.nextFD++
	r.fds[fd] = f
	r.fdMu.Unlock()
	return fd
}

func (r *Runtime) getFD(fd int32) *VFSFile {
	r.fdMu.Lock()
	f := r.fds[fd]
	r.fdMu.Unlock()
	return f
}

func (r *Runtime) initBionic() {
	// Allocate global data slots: argv, envp, and trailing Linux Elf64_auxv_t vector
	procArg0 := "app_process64"
	if r.Env != nil && r.Env.PkgName != "" {
		procArg0 = r.Env.PkgName
	}
	arg0Ptr := r.Mem.AllocCString(procArg0)
	r.initArgvAddr = r.Mem.Calloc(2, 8)
	r.Mem.Write64(r.initArgvAddr, arg0Ptr)
	r.Mem.Write64(r.initArgvAddr+8, 0)

	r.auxRandomAddr = r.Mem.Calloc(1, 16)
	for i := uint64(0); i < 16; i++ {
		r.Mem.Write8(r.auxRandomAddr+i, byte(0x5a+i*17))
	}
	// Immediately following 4 envp pointers + NULL terminator (5 qwords): Elf64_auxv_t pairs (2 qwords each).
	auxPairs := [][2]uint64{
		{3, 0x7f80400040},      // AT_PHDR
		{4, 56},                // AT_PHENT
		{5, 2},                 // AT_PHNUM
		{6, 4096},              // AT_PAGESZ
		{7, 0x7f80400000},      // AT_BASE (linker64)
		{16, 0x3},              // AT_HWCAP
		{17, 100},              // AT_CLKTCK
		{23, 0},                // AT_SECURE
		{25, r.auxRandomAddr},  // AT_RANDOM
		{31, arg0Ptr},          // AT_EXECFN
		{0, 0},                 // AT_NULL
	}
	envArr := r.Mem.Calloc(uint64(5+2*len(auxPairs)), 8)
	r.Mem.Write64(envArr+0, r.Mem.AllocCString("HOME="+r.Env.VFS.DataDir))
	r.Mem.Write64(envArr+8, r.Mem.AllocCString("TMPDIR="+r.Env.VFS.DataDir+"/cache"))
	r.Mem.Write64(envArr+16, r.Mem.AllocCString("ANDROID_ROOT=/system"))
	r.Mem.Write64(envArr+24, r.Mem.AllocCString("ANDROID_DATA=/data"))
	r.Mem.Write64(envArr+32, 0) // end of envp
	for i, kv := range auxPairs {
		off := uint64(40 + i*16)
		r.Mem.Write64(envArr+off, kv[0])
		r.Mem.Write64(envArr+off+8, kv[1])
	}
	r.initEnvpAddr = envArr
	r.environAddr = r.Mem.Calloc(1, 8)
	r.Mem.Write64(r.environAddr, envArr)

	r.sFAddr = r.Mem.Calloc(1, 512)
	r.stderrAddr = r.Mem.Calloc(1, 8)
	r.Mem.Write64(r.stderrAddr, r.sFAddr+256)
	r.looperAddr = r.Mem.Calloc(1, 64)

	// ---- Memory allocation ----
	r.regLeaf("malloc", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.Mem.Malloc(cpu.X[0])
		return nil
	})
	r.regLeaf("calloc", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.Mem.Calloc(cpu.X[0], cpu.X[1])
		return nil
	})
	r.regLeaf("realloc", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.Mem.Realloc(cpu.X[0], cpu.X[1])
		return nil
	})
	logBadFree := func(cpu *arm64.CPU) {
		ptr := cpu.X[0]
		if !r.dbgTrace || ptr == 0 || r.Mem.IsAlloc(ptr) {
			return
		}
		base, _, name, inReg := r.Mem.ContainInfo(ptr)
		r.log("[mem-free-invalid] ptr=0x%x tid=%d LR=0x%x FP=0x%x savedLR=0x%x region=0x%x(%s) inRegion=%v",
			ptr, cpu.ThreadID, cpu.X[30], cpu.X[29], r.Mem.Read64(cpu.X[29]+8), base, name, inReg)
	}
	r.regSym("free", func(cpu *arm64.CPU) error {
		logBadFree(cpu)
		r.Mem.Free(cpu.X[0])
		return nil
	})
	r.regSym("sdallocx", func(cpu *arm64.CPU) error {
		logBadFree(cpu)
		r.Mem.Free(cpu.X[0])
		return nil
	})
	// C++ Itanium ABI operator new / new[] / delete / delete[]
	cppNew := func(cpu *arm64.CPU) error {
		sz := cpu.X[0]
		if sz == 0 {
			sz = 1
		}
		cpu.X[0] = r.Mem.Calloc(1, sz)
		return nil
	}
	cppDel := func(cpu *arm64.CPU) error {
		logBadFree(cpu)
		r.Mem.Free(cpu.X[0])
		return nil
	}
	for _, sym := range []string{"_Znwm", "_Znam", "_ZnwmRKSt9nothrow_t", "_ZnamRKSt9nothrow_t", "_ZnwmSt11align_val_t", "_ZnamSt11align_val_t"} {
		r.regSym(sym, cppNew)
	}
	for _, sym := range []string{"_ZdlPv", "_ZdaPv", "_ZdlPvm", "_ZdaPvm", "_ZdlPvSt11align_val_t", "_ZdaPvSt11align_val_t"} {
		r.regSym(sym, cppDel)
	}
	r.regSym("posix_memalign", func(cpu *arm64.CPU) error {
		memptr, align, size := cpu.X[0], cpu.X[1], cpu.X[2]
		if align < 16 {
			align = 16
		}
		if align&(align-1) != 0 {
			cpu.X[0] = 22 // EINVAL
			return nil
		}
		aligned := r.Mem.MallocAlign(size, align)
		if aligned == 0 {
			cpu.X[0] = 12 // ENOMEM
			return nil
		}
		if memptr != 0 {
			r.Mem.Write64(memptr, aligned)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("mmap", func(cpu *arm64.CPU) error {
		address, errno := r.guestMmap(cpu.X[0], cpu.X[1], uint32(cpu.X[2]), uint32(cpu.X[3]), int32(cpu.X[4]), int64(cpu.X[5]))
		cpu.X[0] = address
		if errno != 0 {
			r.setErrno(cpu, errno)
			cpu.X[0] = ^uint64(0)
		}
		return nil
	})
	r.regSym("mprotect", func(cpu *arm64.CPU) error {
		r.guestMprotect(cpu.X[0], cpu.X[1], uint32(cpu.X[2]))
		cpu.X[0] = 0
		return nil
	})
	r.regSym("munmap", func(cpu *arm64.CPU) error {
		errno := r.guestMunmap(cpu.X[0], cpu.X[1])
		cpu.X[0] = 0
		if errno != 0 {
			r.setErrno(cpu, errno)
			cpu.X[0] = ^uint64(0)
		}
		return nil
	})
	r.regSym("mremap", func(cpu *arm64.CPU) error {
		address, errno := r.guestMremap(cpu.X[0], cpu.X[1], cpu.X[2])
		cpu.X[0] = address
		if errno != 0 {
			r.setErrno(cpu, errno)
			cpu.X[0] = ^uint64(0)
		}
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
	r.regCoreLeaf("memcpy", mem.LeafMemmove, memcpyFn)
	r.regCoreLeaf("memmove", mem.LeafMemmove, memcpyFn)
	r.regCoreLeaf("memset", mem.LeafMemset, func(cpu *arm64.CPU) error {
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
	r.regCoreLeaf("memcmp", mem.LeafMemcmp, func(cpu *arm64.CPU) error {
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
	r.regCoreLeaf("memchr", mem.LeafMemchr, func(cpu *arm64.CPU) error {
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
	r.regCoreLeaf("strlen", mem.LeafStrlen, func(cpu *arm64.CPU) error {
		s := r.Mem.ReadCString(cpu.X[0])
		cpu.X[0] = uint64(len(s))
		return nil
	})
	r.regLeaf("strchr", func(cpu *arm64.CPU) error {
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
	r.regLeaf("strrchr", func(cpu *arm64.CPU) error {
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
	r.regSym("__strrchr_chk", func(cpu *arm64.CPU) error {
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
	// Standard <ctype.h> character classification & conversion
	regCtype := func(name string, fn func(byte) bool) {
		r.regLeaf(name, func(cpu *arm64.CPU) error {
			c := int32(cpu.X[0])
			if c >= 0 && c <= 0xff && fn(byte(c)) {
				cpu.X[0] = 1
			} else {
				cpu.X[0] = 0
			}
			return nil
		})
	}
	regCtype("isspace", func(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f' })
	regCtype("isupper", func(c byte) bool { return c >= 'A' && c <= 'Z' })
	regCtype("islower", func(c byte) bool { return c >= 'a' && c <= 'z' })
	regCtype("isalpha", func(c byte) bool { return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') })
	regCtype("isdigit", func(c byte) bool { return c >= '0' && c <= '9' })
	regCtype("isalnum", func(c byte) bool { return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') })
	regCtype("isxdigit", func(c byte) bool { return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') })
	regCtype("isprint", func(c byte) bool { return c >= 0x20 && c <= 0x7e })
	regCtype("iscntrl", func(c byte) bool { return c < 0x20 || c == 0x7f })
	regCtype("ispunct", func(c byte) bool {
		return c >= 0x21 && c <= 0x7e && !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9'))
	})
	r.regLeaf("tolower", func(cpu *arm64.CPU) error {
		c := int32(cpu.X[0])
		if c >= 'A' && c <= 'Z' {
			c += 32
		}
		cpu.X[0] = uint64(uint32(c))
		return nil
	})
	r.regLeaf("toupper", func(cpu *arm64.CPU) error {
		c := int32(cpu.X[0])
		if c >= 'a' && c <= 'z' {
			c -= 32
		}
		cpu.X[0] = uint64(uint32(c))
		return nil
	})

	// POSIX <regex.h> (regcomp / regexec / regfree / regerror)
	var regexMu sync.Mutex
	regexTable := map[uint64]*regexp.Regexp{}
	var nextRegexID uint64 = 1
	r.regSym("regcomp", func(cpu *arm64.CPU) error {
		preg := cpu.X[0]
		pat := r.Mem.ReadCString(cpu.X[1])
		cflags := int32(cpu.X[2])
		if preg == 0 {
			cpu.X[0] = 1
			return nil
		}
		goPat := pat
		if (cflags & 1) == 0 { // POSIX BRE -> convert \( \) to ( ) if unescaped
			goPat = strings.ReplaceAll(goPat, `\(`, `(`)
			goPat = strings.ReplaceAll(goPat, `\)`, `)`)
		}
		prefix := ""
		if (cflags & 2) != 0 { // REG_ICASE
			prefix += "i"
		}
		if (cflags & 4) != 0 { // REG_NEWLINE
			prefix += "m"
		}
		if prefix != "" {
			goPat = "(?" + prefix + ")" + goPat
		}
		re, err := regexp.Compile(goPat)
		if err != nil {
			cpu.X[0] = 1
			return nil
		}
		regexMu.Lock()
		id := nextRegexID
		nextRegexID++
		regexTable[id] = re
		regexMu.Unlock()
		r.Mem.Write64(preg, id)
		cpu.X[0] = 0
		return nil
	})
	r.regSym("regexec", func(cpu *arm64.CPU) error {
		preg := cpu.X[0]
		str := r.Mem.ReadCString(cpu.X[1])
		nmatch := int(cpu.X[2])
		pmatch := cpu.X[3]
		if preg == 0 {
			cpu.X[0] = 1 // REG_NOMATCH
			return nil
		}
		id := r.Mem.Read64(preg)
		regexMu.Lock()
		re := regexTable[id]
		regexMu.Unlock()
		if re == nil {
			cpu.X[0] = 1
			return nil
		}
		loc := re.FindStringSubmatchIndex(str)
		if loc == nil {
			cpu.X[0] = 1 // REG_NOMATCH
			return nil
		}
		if pmatch != 0 && nmatch > 0 {
			for i := 0; i < nmatch; i++ {
				so, eo := int64(-1), int64(-1)
				if 2*i+1 < len(loc) {
					so, eo = int64(loc[2*i]), int64(loc[2*i+1])
				}
				r.Mem.Write64(pmatch+uint64(i)*16, uint64(so))
				r.Mem.Write64(pmatch+uint64(i)*16+8, uint64(eo))
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("regfree", func(cpu *arm64.CPU) error {
		if cpu.X[0] != 0 {
			id := r.Mem.Read64(cpu.X[0])
			regexMu.Lock()
			delete(regexTable, id)
			regexMu.Unlock()
			r.Mem.Write64(cpu.X[0], 0)
		}
		return nil
	})

	// POSIX setjmp / sigsetjmp / longjmp / siglongjmp (AArch64 callee-saved context)
	doSetjmp := func(cpu *arm64.CPU) error {
		env := cpu.X[0]
		if env != 0 {
			for i := 0; i < 12; i++ {
				r.Mem.Write64(env+uint64(i)*8, cpu.X[19+i]) // X19..X30 (X30 = LR)
			}
			r.Mem.Write64(env+12*8, cpu.SP)
			for i := 0; i < 8; i++ {
				r.Mem.Write64(env+uint64(13+i)*8, cpu.V[8+i][0]) // D8..D15
			}
		}
		cpu.X[0] = 0
		return nil
	}
	doLongjmp := func(cpu *arm64.CPU) error {
		env := cpu.X[0]
		val := int32(cpu.X[1])
		if val == 0 {
			val = 1
		}
		if env != 0 {
			for i := 0; i < 12; i++ {
				cpu.X[19+i] = r.Mem.Read64(env + uint64(i)*8)
			}
			cpu.SP = r.Mem.Read64(env + 12*8)
			for i := 0; i < 8; i++ {
				cpu.V[8+i][0] = r.Mem.Read64(env + uint64(13+i)*8)
			}
		}
		cpu.X[0] = uint64(int64(val))
		return nil
	}
	r.regSym("setjmp", doSetjmp)
	r.regSym("_setjmp", doSetjmp)
	r.regSym("sigsetjmp", doSetjmp)
	r.regSym("longjmp", doLongjmp)
	r.regSym("_longjmp", doLongjmp)
	r.regSym("siglongjmp", doLongjmp)
	r.regLeaf("strcpy", func(cpu *arm64.CPU) error {
		dst, src := cpu.X[0], cpu.X[1]
		s := r.Mem.ReadCString(src)
		_ = r.Mem.WriteBytes(dst, append([]byte(s), 0))
		cpu.X[0] = dst
		return nil
	})
	r.regLeaf("strncpy", func(cpu *arm64.CPU) error {
		dst, src, n := cpu.X[0], cpu.X[1], int(cpu.X[2])
		s := r.Mem.ReadCString(src)
		out := make([]byte, n)
		copy(out, s)
		_ = r.Mem.WriteBytes(dst, out)
		cpu.X[0] = dst
		return nil
	})
	r.regLeaf("strncat", func(cpu *arm64.CPU) error {
		dst, src, n := cpu.X[0], cpu.X[1], int(cpu.X[2])
		ds := r.Mem.ReadCString(dst)
		ss := r.Mem.ReadCString(src)
		if n < 0 {
			n = 0
		}
		if n > len(ss) {
			n = len(ss)
		}
		out := append([]byte(ds), ss[:n]...)
		_ = r.Mem.WriteBytes(dst, append(out, 0))
		cpu.X[0] = dst
		return nil
	})
	r.regSym("fopen", func(cpu *arm64.CPU) error {
		p := r.Mem.ReadCString(cpu.X[0])
		mode := r.Mem.ReadCString(cpu.X[1])
		flags := 0
		if strings.Contains(mode, "w") {
			flags = 0x241 // O_WRONLY|O_CREAT|O_TRUNC
		} else if strings.Contains(mode, "a") {
			flags = 0x441 // O_WRONLY|O_CREAT|O_APPEND
		}
		if strings.Contains(mode, "+") {
			flags = flags&^3 | 2 // O_RDWR
		}
		if p == "/dev/urandom" || p == "/dev/random" {
			fd := r.allocFD(&VFSFile{Path: p, Kind: "urandom", Flags: flags})
			fp := r.Mem.Calloc(1, 16)
			r.Mem.Write32(fp, uint32(fd))
			cpu.X[0] = fp
			return nil
		}
		if p == "/dev/null" {
			fd := r.allocFD(&VFSFile{Path: p, Kind: "devnull", Flags: flags})
			fp := r.Mem.Calloc(1, 16)
			r.Mem.Write32(fp, uint32(fd))
			cpu.X[0] = fp
			return nil
		}
		var data []byte
		if r.Env != nil && r.Env.VFS != nil {
			np := r.Env.VFS.Norm(p)
			if strings.Contains(mode, "w") {
				_ = r.Env.VFS.WriteFile(np, []byte{})
				data = []byte{}
			} else if flags == 0 {
				existing, ok := r.Env.VFS.ReadFileView(np)
				if !ok {
					cpu.X[0] = 0
					return nil
				}
				data = existing
			} else if existing, ok := r.Env.VFS.ReadFile(np); ok {
				data = existing
			} else if flags&0x40 == 0 {
				r.setErrno(cpu, errENOENT)
				cpu.X[0] = 0
				return nil
			} else {
				_ = r.Env.VFS.WriteFile(np, []byte{})
				data = []byte{}
			}
			p = np
		}
		pos := int64(0)
		if strings.Contains(mode, "a") {
			pos = int64(len(data))
		}
		fd := r.allocFD(&VFSFile{Path: p, Data: data, Offset: pos, Flags: flags})
		fp := r.Mem.Calloc(1, 16)
		r.Mem.Write32(fp, uint32(fd))
		cpu.X[0] = fp
		return nil
	})
	getFILE := func(fp uint64) (int32, *VFSFile) {
		if fp == 0 {
			return -1, nil
		}
		fd := int32(r.Mem.Read32(fp))
		return fd, r.getFD(fd)
	}
	// All stdio writers share append semantics, permission checks and growth.
	writeStream := func(cpu *arm64.CPU, fp uint64, data []byte) bool {
		_, f := getFILE(fp)
		if f == nil {
			r.setErrno(cpu, errEBADF)
			return false
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.Kind == "devnull" || f.Kind == "stdout" || f.Kind == "stderr" {
			return true
		}
		if f.Flags&3 == 0 {
			r.setErrno(cpu, errEBADF)
			r.Mem.Write32(fp+8, 1)
			return false
		}
		pos := f.Offset
		if f.Flags&0x400 != 0 {
			pos = int64(len(f.Data))
		}
		// A sparse seek must not turn into an unbounded host allocation.
		if pos < 0 || pos > max(int64(len(f.Data)), 256<<20)-int64(len(data)) {
			r.setErrno(cpu, errEOVERFLOW)
			r.Mem.Write32(fp+8, 1)
			return false
		}
		end := pos + int64(len(data))
		if end > int64(len(f.Data)) {
			f.Data = append(f.Data, make([]byte, end-int64(len(f.Data)))...)
		}
		copy(f.Data[pos:end], data)
		f.Offset = end
		return true
	}
	r.regSym("fputc", func(cpu *arm64.CPU) error {
		ch := byte(cpu.X[0])
		if writeStream(cpu, cpu.X[1], []byte{ch}) {
			cpu.X[0] = uint64(ch)
		} else {
			cpu.X[0] = ^uint64(0)
		}
		return nil
	})
	r.regSym("mbtowc", func(cpu *arm64.CPU) error {
		pwc, s, n := cpu.X[0], cpu.X[1], cpu.X[2]
		if s == 0 {
			cpu.X[0] = 0
			return nil
		}
		if n == 0 {
			cpu.X[0] = ^uint64(0)
			return nil
		}
		b := r.Mem.Read8(s)
		if pwc != 0 {
			r.Mem.Write32(pwc, uint32(b))
		}
		if b == 0 {
			cpu.X[0] = 0
		} else {
			cpu.X[0] = 1
		}
		return nil
	})
	r.regSym("__ctype_get_mb_cur_max", func(cpu *arm64.CPU) error { cpu.X[0] = 4; return nil })
	r.regSym("fclose", func(cpu *arm64.CPU) error {
		fd, f := getFILE(cpu.X[0])
		if f != nil {
			f.mu.Lock()
			p := f.Path
			writable := (f.Flags & 3) != 0
			var d []byte
			if writable && p != "" && r.Env != nil && r.Env.VFS != nil {
				d = append([]byte(nil), f.Data...)
			}
			f.Closed = true
			f.mu.Unlock()
			if writable && p != "" && r.Env != nil && r.Env.VFS != nil {
				_ = r.Env.VFS.WriteFile(p, d)
			}
			r.CloseFD(fd)
			if fp := cpu.X[0]; fp-r.sFAddr >= 512 {
				r.Mem.Free(fp)
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("fwrite", func(cpu *arm64.CPU) error {
		ptr, size, nmemb, fp := cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[3]
		cpu.X[0] = 0
		if size == 0 || nmemb == 0 {
			return nil
		}
		if nmemb > math.MaxUint64/size {
			r.setErrno(cpu, errEOVERFLOW)
			r.Mem.Write32(fp+8, 1)
			return nil
		}
		data, ok := r.Mem.Slice(ptr, size*nmemb)
		if !ok {
			data = r.Mem.ReadBytes(ptr, size*nmemb)
		}
		if data == nil {
			r.setErrno(cpu, errEFAULT)
			r.Mem.Write32(fp+8, 1)
		} else if writeStream(cpu, fp, data) {
			cpu.X[0] = nmemb
		}
		return nil
	})
	// FILE stores its fd, EOF indicator and error indicator at +0, +4 and +8.
	read := func(cpu *arm64.CPU) error {
		ptr, size, nmemb, fp := cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[3]
		cpu.X[0] = 0
		if size == 0 || nmemb == 0 {
			return nil
		}
		_, f := getFILE(fp)
		if f == nil {
			r.setErrno(cpu, errEBADF)
			return nil
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.Flags&3 == 1 {
			r.Mem.Write32(fp+8, 1)
			r.setErrno(cpu, errEBADF)
			return nil
		}
		if nmemb > math.MaxUint64/size {
			r.Mem.Write32(fp+8, 1)
			r.setErrno(cpu, errEOVERFLOW)
			return nil
		}
		total := size * nmemb
		if f.Kind == "urandom" {
			n := min(total, 1<<20)
			buf := make([]byte, n)
			_, _ = rand.Read(buf)
			if r.Mem.WriteBytes(ptr, buf) {
				cpu.X[0] = n / size
			} else {
				r.Mem.Write32(fp+8, 1)
				r.setErrno(cpu, errEFAULT)
			}
			return nil
		}
		// A partial final item still consumes its bytes. Only complete items
		// count toward fread's return value. An exact read does not set EOF.
		avail := int64(len(f.Data)) - f.Offset
		if avail <= 0 || f.Kind == "devnull" {
			r.Mem.Write32(fp+4, 1)
			return nil
		}
		n := int64(min(total, uint64(avail)))
		if !r.Mem.WriteBytes(ptr, f.Data[f.Offset:f.Offset+n]) {
			r.Mem.Write32(fp+8, 1)
			r.setErrno(cpu, errEFAULT)
			return nil
		}
		f.Offset += n
		if uint64(n) < total {
			r.Mem.Write32(fp+4, 1)
		}
		cpu.X[0] = uint64(n) / size
		return nil
	}
	r.regLeaf("fread", read)
	r.regLeaf("fread_unlocked", read)
	seek := func(cpu *arm64.CPU) error {
		fp, off, whence := cpu.X[0], int64(cpu.X[1]), int32(cpu.X[2])
		_, f := getFILE(fp)
		cpu.X[0] = ^uint64(0)
		if f == nil {
			r.setErrno(cpu, errEBADF)
			return nil
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		var base int64
		switch whence {
		case 0:
		case 1:
			base = f.Offset
		case 2:
			base = int64(len(f.Data))
		default:
			r.setErrno(cpu, errEINVAL)
			return nil
		}
		if off < -base {
			r.setErrno(cpu, errEINVAL)
			return nil
		}
		if off > math.MaxInt64-base {
			r.setErrno(cpu, errEOVERFLOW)
			return nil
		}
		f.Offset = base + off
		r.Mem.Write32(fp+4, 0)
		cpu.X[0] = 0
		return nil
	}
	for _, name := range []string{"fseek", "fseeko", "fseeko64"} {
		r.regLeaf(name, seek)
	}
	tell := func(cpu *arm64.CPU) error {
		_, f := getFILE(cpu.X[0])
		if f == nil {
			cpu.X[0] = ^uint64(0)
			return nil
		}
		f.mu.Lock()
		pos := f.Offset
		f.mu.Unlock()
		cpu.X[0] = uint64(pos)
		return nil
	}
	for _, name := range []string{"ftell", "ftello", "ftello64"} {
		r.regLeaf(name, tell)
	}
	r.regSym("rewind", func(cpu *arm64.CPU) error {
		if _, f := getFILE(cpu.X[0]); f != nil {
			f.mu.Lock()
			f.Offset = 0
			r.Mem.Write64(cpu.X[0]+4, 0)
			f.mu.Unlock()
		}
		return nil
	})
	fgetsImpl := func(cpu *arm64.CPU) error {
		buf, size, fp := cpu.X[0], int(int32(cpu.X[1])), cpu.X[2]
		_, f := getFILE(fp)
		if f == nil || size <= 1 {
			cpu.X[0] = 0
			return nil
		}
		f.mu.Lock()
		if int(f.Offset) >= len(f.Data) {
			f.mu.Unlock()
			r.Mem.Write32(fp+4, 1)
			cpu.X[0] = 0
			return nil
		}
		maxRead := size - 1
		rem := f.Data[f.Offset:]
		if len(rem) > maxRead {
			rem = rem[:maxRead]
		}
		n := len(rem)
		for i, b := range rem {
			if b == '\n' {
				n = i + 1
				break
			}
		}
		out := append(append([]byte(nil), rem[:n]...), 0)
		f.Offset += int64(n)
		f.mu.Unlock()
		_ = r.Mem.WriteBytes(buf, out)
		cpu.X[0] = buf
		return nil
	}
	r.regSym("fgets", fgetsImpl)
	r.regSym("__fgets_chk", fgetsImpl)
	r.regSym("fputs", func(cpu *arm64.CPU) error {
		s := r.Mem.ReadCString(cpu.X[0])
		if writeStream(cpu, cpu.X[1], []byte(s)) {
			cpu.X[0] = uint64(len(s))
		} else {
			cpu.X[0] = ^uint64(0)
		}
		return nil
	})
	r.regSym("setbuf", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("setvbuf", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("fflush", func(cpu *arm64.CPU) error {
		fp := cpu.X[0]
		if fp != 0 {
			if _, f := getFILE(fp); f != nil {
				f.mu.Lock()
				p := f.Path
				writable := (f.Flags & 3) != 0
				var d []byte
				if writable && p != "" && r.Env != nil && r.Env.VFS != nil {
					d = append([]byte(nil), f.Data...)
				}
				f.mu.Unlock()
				if writable && p != "" && r.Env != nil && r.Env.VFS != nil {
					_ = r.Env.VFS.WriteFile(p, d)
				}
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regLeaf("feof", func(cpu *arm64.CPU) error {
		if cpu.X[0] == 0 {
			cpu.X[0] = 1
			return nil
		}
		cpu.X[0] = uint64(r.Mem.Read32(cpu.X[0] + 4))
		return nil
	})
	r.regLeaf("ferror", func(cpu *arm64.CPU) error { cpu.X[0] = uint64(r.Mem.Read32(cpu.X[0] + 8)); return nil })
	r.regSym("fileno", func(cpu *arm64.CPU) error {
		fd, _ := getFILE(cpu.X[0])
		cpu.X[0] = uint64(int64(fd))
		return nil
	})
	r.regSym("time", func(cpu *arm64.CPU) error {
		sec := uint64(time.Now().Unix())
		if cpu.X[0] != 0 {
			r.Mem.Write64(cpu.X[0], sec)
		}
		cpu.X[0] = sec
		return nil
	})
	fillTm := func(dst uint64, t time.Time) uint64 {
		if dst == 0 {
			dst = r.Mem.Calloc(1, 64)
		}
		// struct tm on arm64 Linux (56 bytes): sec, min, hour, mday, mon(0-11), year(-1900), wday, yday, isdst, pad, gmtoff(8), zone(8)
		r.Mem.Write32(dst+0, uint32(t.Second()))
		r.Mem.Write32(dst+4, uint32(t.Minute()))
		r.Mem.Write32(dst+8, uint32(t.Hour()))
		r.Mem.Write32(dst+12, uint32(t.Day()))
		r.Mem.Write32(dst+16, uint32(t.Month()-1))
		r.Mem.Write32(dst+20, uint32(t.Year()-1900))
		r.Mem.Write32(dst+24, uint32(t.Weekday()))
		r.Mem.Write32(dst+28, uint32(t.YearDay()-1))
		r.Mem.Write32(dst+32, 0)
		_, off := t.Zone()
		r.Mem.Write64(dst+40, uint64(int64(off)))
		return dst
	}
	r.regSym("gmtime", func(cpu *arm64.CPU) error {
		sec := int64(r.Mem.Read64(cpu.X[0]))
		cpu.X[0] = fillTm(0, time.Unix(sec, 0).UTC())
		return nil
	})
	r.regSym("gmtime_r", func(cpu *arm64.CPU) error {
		sec := int64(r.Mem.Read64(cpu.X[0]))
		cpu.X[0] = fillTm(cpu.X[1], time.Unix(sec, 0).UTC())
		return nil
	})
	r.regSym("localtime", func(cpu *arm64.CPU) error {
		sec := int64(r.Mem.Read64(cpu.X[0]))
		cpu.X[0] = fillTm(0, time.Unix(sec, 0))
		return nil
	})
	r.regSym("localtime_r", func(cpu *arm64.CPU) error {
		sec := int64(r.Mem.Read64(cpu.X[0]))
		cpu.X[0] = fillTm(cpu.X[1], time.Unix(sec, 0))
		return nil
	})
	r.regSym("strftime", func(cpu *arm64.CPU) error {
		dst, maxLen, fmtStr, tmPtr := cpu.X[0], int(cpu.X[1]), r.Mem.ReadCString(cpu.X[2]), cpu.X[3]
		if maxLen <= 0 {
			cpu.X[0] = 0
			return nil
		}
		sec := int(int32(r.Mem.Read32(tmPtr + 0)))
		min := int(int32(r.Mem.Read32(tmPtr + 4)))
		hour := int(int32(r.Mem.Read32(tmPtr + 8)))
		mday := int(int32(r.Mem.Read32(tmPtr + 12)))
		mon := int(int32(r.Mem.Read32(tmPtr+16))) + 1
		year := int(int32(r.Mem.Read32(tmPtr+20))) + 1900
		if mday <= 0 {
			mday = 1
		}
		if mon <= 0 {
			mon = 1
		}
		t := time.Date(year, time.Month(mon), mday, hour, min, sec, 0, time.UTC)
		repl := strings.NewReplacer(
			"%Y", fmt.Sprintf("%04d", t.Year()),
			"%y", fmt.Sprintf("%02d", t.Year()%100),
			"%m", fmt.Sprintf("%02d", t.Month()),
			"%d", fmt.Sprintf("%02d", t.Day()),
			"%H", fmt.Sprintf("%02d", t.Hour()),
			"%M", fmt.Sprintf("%02d", t.Minute()),
			"%S", fmt.Sprintf("%02d", t.Second()),
			"%F", t.Format("2006-01-02"),
			"%T", t.Format("15:04:05"),
			"%Z", "UTC",
			"%z", "+0000",
			"%%", "%",
		)
		out := repl.Replace(fmtStr)
		if len(out) >= maxLen {
			out = out[:maxLen-1]
		}
		_ = r.Mem.WriteBytes(dst, append([]byte(out), 0))
		cpu.X[0] = uint64(len(out))
		return nil
	})
	type pthMutexState struct {
		owner     uint64
		depth     int
		recursive bool
	}
	var pthMu sync.Mutex
	pthCond := sync.NewCond(&pthMu)
	pthMutexes := make(map[uint64]*pthMutexState)
	pthAttrType := make(map[uint64]int)
	go func() {
		<-r.closedCh
		pthMu.Lock()
		pthCond.Broadcast()
		pthMu.Unlock()
	}()
	curTid := func(cpu *arm64.CPU) uint64 {
		if cpu != nil && cpu.ThreadID != 0 {
			return cpu.ThreadID
		}
		return 1000
	}
	getPthMutex := func(addr uint64) *pthMutexState {
		m := pthMutexes[addr]
		if m == nil {
			m = &pthMutexState{}
			pthMutexes[addr] = m
		}
		return m
	}
	lockPthMutex := func(addr uint64, tid uint64) {
		if addr == 0 {
			return
		}
		pthMu.Lock()
		m := getPthMutex(addr)
		for m.depth > 0 && m.owner != tid {
			select {
			case <-r.closedCh:
				pthMu.Unlock()
				return
			default:
			}
			pthCond.Wait()
		}
		m.owner = tid
		m.depth++
		pthMu.Unlock()
	}
	unlockPthMutex := func(addr uint64, tid uint64) int {
		if addr == 0 {
			return 0
		}
		pthMu.Lock()
		m := getPthMutex(addr)
		prev := m.depth
		if m.depth > 0 && m.owner == tid {
			m.depth--
			if m.depth == 0 {
				m.owner = 0
				pthCond.Broadcast()
			}
		}
		pthMu.Unlock()
		return prev
	}
	r.regSym("pthread_mutexattr_init", func(cpu *arm64.CPU) error {
		pthMu.Lock()
		pthAttrType[cpu.X[0]] = 0
		pthMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_mutexattr_destroy", func(cpu *arm64.CPU) error {
		pthMu.Lock()
		delete(pthAttrType, cpu.X[0])
		pthMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_mutexattr_settype", func(cpu *arm64.CPU) error {
		pthMu.Lock()
		pthAttrType[cpu.X[0]] = int(cpu.X[1])
		pthMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_mutex_init", func(cpu *arm64.CPU) error {
		addr, attr := cpu.X[0], cpu.X[1]
		pthMu.Lock()
		m := getPthMutex(addr)
		m.owner = 0
		m.depth = 0
		m.recursive = attr != 0 && pthAttrType[attr] == 1 // PTHREAD_MUTEX_RECURSIVE = 1
		pthMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_mutex_destroy", func(cpu *arm64.CPU) error {
		pthMu.Lock()
		delete(pthMutexes, cpu.X[0])
		pthMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_mutex_lock", func(cpu *arm64.CPU) error {
		lockPthMutex(cpu.X[0], curTid(cpu))
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_mutex_trylock", func(cpu *arm64.CPU) error {
		addr := cpu.X[0]
		tid := curTid(cpu)
		if addr == 0 {
			cpu.X[0] = 0
			return nil
		}
		pthMu.Lock()
		m := getPthMutex(addr)
		if m.depth == 0 || (m.owner == tid && m.recursive) {
			m.owner = tid
			m.depth++
			pthMu.Unlock()
			cpu.X[0] = 0
			return nil
		}
		pthMu.Unlock()
		cpu.X[0] = 16 // EBUSY
		return nil
	})
	r.regSym("pthread_mutex_unlock", func(cpu *arm64.CPU) error {
		unlockPthMutex(cpu.X[0], curTid(cpu))
		cpu.X[0] = 0
		return nil
	})

	removeFutexWaiter := func(addr uint64, ch chan struct{}) {
		r.futexMu.Lock()
		list := r.futexWaiters[addr]
		for i, w := range list {
			if w == ch {
				list = append(list[:i], list[i+1:]...)
				if len(list) == 0 {
					delete(r.futexWaiters, addr)
				} else {
					r.futexWaiters[addr] = list
				}
				break
			}
		}
		r.futexMu.Unlock()
	}
	condAttrClock := make(map[uint64]int)
	condClock := make(map[uint64]int)
	var condAttrMu sync.Mutex
	r.regSym("pthread_condattr_init", func(cpu *arm64.CPU) error {
		condAttrMu.Lock()
		condAttrClock[cpu.X[0]] = 0
		condAttrMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_condattr_destroy", func(cpu *arm64.CPU) error {
		condAttrMu.Lock()
		delete(condAttrClock, cpu.X[0])
		condAttrMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_condattr_setclock", func(cpu *arm64.CPU) error {
		condAttrMu.Lock()
		condAttrClock[cpu.X[0]] = int(cpu.X[1])
		condAttrMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_cond_init", func(cpu *arm64.CPU) error {
		condAddr, attrAddr := cpu.X[0], cpu.X[1]
		condAttrMu.Lock()
		if attrAddr != 0 {
			condClock[condAddr] = condAttrClock[attrAddr]
		} else {
			delete(condClock, condAddr)
		}
		condAttrMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_cond_destroy", func(cpu *arm64.CPU) error {
		condAttrMu.Lock()
		delete(condClock, cpu.X[0])
		condAttrMu.Unlock()
		cpu.X[0] = 0
		return nil
	})

	r.regSym("pthread_cond_wait", func(cpu *arm64.CPU) error {
		condAddr, muAddr := cpu.X[0], cpu.X[1]
		tid := curTid(cpu)
		ch := make(chan struct{}, 1)
		r.futexMu.Lock()
		r.futexWaiters[condAddr] = append(r.futexWaiters[condAddr], ch)
		r.futexMu.Unlock()
		unlockPthMutex(muAddr, tid)
		select {
		case <-ch:
		case <-r.closedCh:
			removeFutexWaiter(condAddr, ch)
		}
		lockPthMutex(muAddr, tid)
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_cond_timedwait", func(cpu *arm64.CPU) error {
		condAddr, muAddr, tsPtr := cpu.X[0], cpu.X[1], cpu.X[2]
		tid := curTid(cpu)
		var rem time.Duration
		if tsPtr != 0 {
			sec := int64(r.Mem.Read64(tsPtr))
			nsec := int64(r.Mem.Read64(tsPtr + 8))
			condAttrMu.Lock()
			clkID := condClock[condAddr]
			condAttrMu.Unlock()
			if clkID == 1 || clkID == 4 || clkID == 6 || clkID == 7 || (sec >= 0 && sec < 1_000_000_000) {
				// Monotonic clock abstime
				targetMono := time.Duration(sec)*time.Second + time.Duration(nsec)*time.Nanosecond
				rem = targetMono - r.monoNow()
			} else {
				rem = time.Until(time.Unix(sec, nsec))
			}
		}
		if rem <= 0 {
			cpu.X[0] = 110 // ETIMEDOUT
			return nil
		}
		capped := false
		waitDur := rem
		if waitDur > 5*time.Second {
			waitDur = 5 * time.Second
			capped = true
		}
		ch := make(chan struct{}, 1)
		r.futexMu.Lock()
		r.futexWaiters[condAddr] = append(r.futexWaiters[condAddr], ch)
		r.futexMu.Unlock()
		unlockPthMutex(muAddr, tid)
		var timedOut bool
		select {
		case <-ch:
		case <-r.closedCh:
			removeFutexWaiter(condAddr, ch)
			timedOut = true
		case <-time.After(waitDur):
			removeFutexWaiter(condAddr, ch)
			// Only report ETIMEDOUT if the real deadline expired; if capped, allow spurious wakeup (0)
			if !capped {
				timedOut = true
			}
		}
		lockPthMutex(muAddr, tid)
		if timedOut {
			cpu.X[0] = 110 // ETIMEDOUT
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	r.regSym("pthread_cond_broadcast", func(cpu *arm64.CPU) error {
		condAddr := cpu.X[0]
		r.futexMu.Lock()
		list := r.futexWaiters[condAddr]
		delete(r.futexWaiters, condAddr)
		r.futexMu.Unlock()
		for _, ch := range list {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_cond_signal", func(cpu *arm64.CPU) error {
		condAddr := cpu.X[0]
		r.futexMu.Lock()
		list := r.futexWaiters[condAddr]
		if len(list) > 0 {
			ch := list[0]
			if len(list) == 1 {
				delete(r.futexWaiters, condAddr)
			} else {
				r.futexWaiters[condAddr] = list[1:]
			}
			select {
			case ch <- struct{}{}:
			default:
			}
		}
		r.futexMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_self", func(cpu *arm64.CPU) error {
		if cpu.ThreadID != 0 {
			cpu.X[0] = cpu.ThreadID
		} else {
			cpu.X[0] = 1000
		}
		return nil
	})
	r.regSym("__cxa_thread_atexit_impl", func(cpu *arm64.CPU) error {
		ts := r.threadOf(cpu)
		ts.exitFns = append(ts.exitFns, threadDestructor{cpu.X[0], cpu.X[1]})
		cpu.X[0] = 0
		return nil
	})
	r.regSym("wmemchr", func(cpu *arm64.CPU) error {
		ptr, wc, n := cpu.X[0], uint32(cpu.X[1]), cpu.X[2]
		for i := uint64(0); i < n; i++ {
			if r.Mem.Read32(ptr+i*4) == wc {
				cpu.X[0] = ptr + i*4
				return nil
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("dirname", func(cpu *arm64.CPU) error {
		if cpu.X[0] == 0 {
			cpu.X[0] = r.allocCStringCached(".")
			return nil
		}
		d := path.Dir(r.Mem.ReadCString(cpu.X[0]))
		cpu.X[0] = r.allocCStringCached(d)
		return nil
	})
	r.regSym("setlocale", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.allocCStringCached("C")
		return nil
	})
	parseIntStr := func(cpu *arm64.CPU, unsigned bool) error {
		p := cpu.X[0]
		endPtr := cpu.X[1]
		base := int(int32(cpu.X[2]))
		s := r.Mem.ReadCString(p)
		i := 0
		for i < len(s) && (s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r') {
			i++
		}
		start := i
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		if base == 0 {
			if i+1 < len(s) && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X') {
				base = 16
				i += 2
			} else if i < len(s) && s[i] == '0' {
				base = 8
			} else {
				base = 10
			}
		} else if base == 16 && i+1 < len(s) && s[i] == '0' && (s[i+1] == 'x' || s[i+1] == 'X') {
			i += 2
		}
		digStart := i
		for i < len(s) {
			c := s[i]
			var d int
			switch {
			case c >= '0' && c <= '9':
				d = int(c - '0')
			case c >= 'a' && c <= 'z':
				d = int(c-'a') + 10
			case c >= 'A' && c <= 'Z':
				d = int(c-'A') + 10
			default:
				d = 99
			}
			if d >= base {
				break
			}
			i++
		}
		if i == digStart {
			if endPtr != 0 {
				r.Mem.Write64(endPtr, p)
			}
			cpu.X[0] = 0
			return nil
		}
		tok := s[start:i]
		if base == 16 {
			tok = strings.TrimPrefix(strings.TrimPrefix(tok, "0x"), "0X")
			if strings.HasPrefix(s[start:i], "-0x") || strings.HasPrefix(s[start:i], "-0X") {
				tok = "-" + s[start+3:i]
			}
		}
		if endPtr != 0 {
			r.Mem.Write64(endPtr, p+uint64(i))
		}
		if unsigned {
			v, _ := strconv.ParseUint(tok, base, 64)
			cpu.X[0] = v
		} else {
			v, _ := strconv.ParseInt(tok, base, 64)
			cpu.X[0] = uint64(v)
		}
		return nil
	}
	r.regSym("strtoll_l", func(cpu *arm64.CPU) error { return parseIntStr(cpu, false) })
	r.regSym("strtoull_l", func(cpu *arm64.CPU) error { return parseIntStr(cpu, true) })
	r.regSym("strtoul", func(cpu *arm64.CPU) error { return parseIntStr(cpu, true) })
	r.regSym("strtoull", func(cpu *arm64.CPU) error { return parseIntStr(cpu, true) })
	r.regSym("strtoll", func(cpu *arm64.CPU) error { return parseIntStr(cpu, false) })
	r.regSym("strtoumax", func(cpu *arm64.CPU) error { return parseIntStr(cpu, true) })
	r.regSym("strtoimax", func(cpu *arm64.CPU) error { return parseIntStr(cpu, false) })
	r.regSym("__system_property_foreach", func(cpu *arm64.CPU) error {
		cpu.X[0] = 0
		return nil
	})
	r.regSym("iswspace", func(cpu *arm64.CPU) error {
		if unicode.IsSpace(rune(cpu.X[0])) {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	r.regSym("iswalpha", func(cpu *arm64.CPU) error {
		if unicode.IsLetter(rune(cpu.X[0])) {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	r.regSym("iswalnum", func(cpu *arm64.CPU) error {
		rn := rune(cpu.X[0])
		if unicode.IsLetter(rn) || unicode.IsDigit(rn) {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	r.regSym("iswdigit", func(cpu *arm64.CPU) error {
		if unicode.IsDigit(rune(cpu.X[0])) {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	r.regSym("iswlower", func(cpu *arm64.CPU) error {
		if unicode.IsLower(rune(cpu.X[0])) {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	r.regSym("iswupper", func(cpu *arm64.CPU) error {
		if unicode.IsUpper(rune(cpu.X[0])) {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	r.regSym("iswpunct", func(cpu *arm64.CPU) error {
		if unicode.IsPunct(rune(cpu.X[0])) {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	r.regSym("towlower", func(cpu *arm64.CPU) error {
		cpu.X[0] = uint64(unicode.ToLower(rune(cpu.X[0])))
		return nil
	})
	r.regSym("towupper", func(cpu *arm64.CPU) error {
		cpu.X[0] = uint64(unicode.ToUpper(rune(cpu.X[0])))
		return nil
	})
	r.regSym("newlocale", func(cpu *arm64.CPU) error { cpu.X[0] = 1; return nil })
	r.regSym("freelocale", func(cpu *arm64.CPU) error { return nil })
	r.regSym("uselocale", func(cpu *arm64.CPU) error { cpu.X[0] = 1; return nil })
	r.regSym("sigemptyset", func(cpu *arm64.CPU) error {
		if cpu.X[0] != 0 {
			r.Mem.Write64(cpu.X[0], 0)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regCoreLeaf("strcmp", mem.LeafStrcmp, func(cpu *arm64.CPU) error {
		a := r.Mem.ReadCString(cpu.X[0])
		b := r.Mem.ReadCString(cpu.X[1])
		cpu.X[0] = uint64(int64(strings.Compare(a, b)))
		return nil
	})
	r.regCoreLeaf("strncmp", mem.LeafStrncmp, func(cpu *arm64.CPU) error {
		n := cpu.X[2]
		a := r.Mem.ReadCString(cpu.X[0])
		b := r.Mem.ReadCString(cpu.X[1])
		if uint64(len(a)) > n {
			a = a[:n]
		}
		if uint64(len(b)) > n {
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
	formatPrintfArgs := func(fmtStr string, nextGP func() uint64) string {
		var out strings.Builder
		for i := 0; i < len(fmtStr); i++ {
			if fmtStr[i] != '%' || i+1 >= len(fmtStr) {
				out.WriteByte(fmtStr[i])
				continue
			}
			i++
			if fmtStr[i] == '%' {
				out.WriteByte('%')
				continue
			}
			// Parse flags, width, precision (including dynamic '*' arguments)
			var verb strings.Builder
			verb.WriteByte('%')
			for i < len(fmtStr) && strings.ContainsRune("-+ #0", rune(fmtStr[i])) {
				verb.WriteByte(fmtStr[i])
				i++
			}
			if i < len(fmtStr) && fmtStr[i] == '*' {
				verb.WriteString(strconv.FormatInt(int64(int32(nextGP())), 10))
				i++
			} else {
				for i < len(fmtStr) && fmtStr[i] >= '0' && fmtStr[i] <= '9' {
					verb.WriteByte(fmtStr[i])
					i++
				}
			}
			if i < len(fmtStr) && fmtStr[i] == '.' {
				verb.WriteByte('.')
				i++
				if i < len(fmtStr) && fmtStr[i] == '*' {
					verb.WriteString(strconv.FormatInt(int64(int32(nextGP())), 10))
					i++
				} else {
					for i < len(fmtStr) && fmtStr[i] >= '0' && fmtStr[i] <= '9' {
						verb.WriteByte(fmtStr[i])
						i++
					}
				}
			}
			longMod := 0
			for i < len(fmtStr) && (fmtStr[i] == 'l' || fmtStr[i] == 'h' || fmtStr[i] == 'z' || fmtStr[i] == 't' || fmtStr[i] == 'j') {
				if fmtStr[i] == 'l' || fmtStr[i] == 'z' || fmtStr[i] == 't' || fmtStr[i] == 'j' {
					longMod++
				}
				i++
			}
			if i >= len(fmtStr) {
				break
			}
			spec := fmtStr[i]
			switch spec {
			case 'd', 'i':
				verb.WriteByte('d')
				v := nextGP()
				if longMod > 0 {
					out.WriteString(fmt.Sprintf(verb.String(), int64(v)))
				} else {
					out.WriteString(fmt.Sprintf(verb.String(), int32(v)))
				}
			case 'u':
				verb.WriteByte('d')
				v := nextGP()
				if longMod > 0 {
					out.WriteString(fmt.Sprintf(verb.String(), v))
				} else {
					out.WriteString(fmt.Sprintf(verb.String(), uint32(v)))
				}
			case 'x', 'X':
				verb.WriteByte(spec)
				v := nextGP()
				if longMod > 0 {
					out.WriteString(fmt.Sprintf(verb.String(), v))
				} else {
					out.WriteString(fmt.Sprintf(verb.String(), uint32(v)))
				}
			case 'o':
				verb.WriteByte('o')
				v := nextGP()
				if longMod > 0 {
					out.WriteString(fmt.Sprintf(verb.String(), v))
				} else {
					out.WriteString(fmt.Sprintf(verb.String(), uint32(v)))
				}
			case 'p':
				out.WriteString("0x" + strconv.FormatUint(nextGP(), 16))
			case 's':
				verb.WriteByte('s')
				ptr := nextGP()
				if ptr == 0 {
					out.WriteString(fmt.Sprintf(verb.String(), "(null)"))
				} else {
					out.WriteString(fmt.Sprintf(verb.String(), r.Mem.ReadCString(ptr)))
				}
			case 'c':
				out.WriteByte(byte(nextGP()))
			default:
				out.WriteByte('%')
				out.WriteByte(spec)
			}
		}
		return out.String()
	}
	makeVAListReader := func(apPtr uint64) func() uint64 {
		if apPtr == 0 {
			return func() uint64 { return 0 }
		}
		stackPtr := r.Mem.Read64(apPtr)
		grTop := r.Mem.Read64(apPtr + 8)
		grOffs := int32(r.Mem.Read32(apPtr + 24))
		return func() uint64 {
			if grOffs < 0 && grTop != 0 {
				v := r.Mem.Read64(uint64(int64(grTop) + int64(grOffs)))
				grOffs += 8
				return v
			}
			if stackPtr != 0 {
				v := r.Mem.Read64(stackPtr)
				stackPtr += 8
				return v
			}
			return 0
		}
	}
	r.regSym("vfprintf", func(cpu *arm64.CPU) error {
		s := formatPrintfArgs(r.Mem.ReadCString(cpu.X[1]), makeVAListReader(cpu.X[2]))
		r.log("[native/stderr] %s", strings.TrimRight(s, "\n"))
		cpu.X[0] = uint64(len(s))
		return nil
	})
	r.regSym("vasprintf", func(cpu *arm64.CPU) error {
		outPtr := cpu.X[0]
		s := formatPrintfArgs(r.Mem.ReadCString(cpu.X[1]), makeVAListReader(cpu.X[2]))
		buf := r.Mem.DupCString(s)
		if outPtr != 0 {
			r.Mem.Write64(outPtr, buf)
		}
		cpu.X[0] = uint64(len(s))
		return nil
	})
	r.regSym("android_set_abort_message", func(cpu *arm64.CPU) error {
		if cpu.X[0] != 0 {
			r.log("[native/abort-msg] %s", r.Mem.ReadCString(cpu.X[0]))
		}
		return nil
	})
	r.regSym("openlog", func(cpu *arm64.CPU) error { return nil })
	r.regSym("syslog", func(cpu *arm64.CPU) error { return nil })
	r.regSym("closelog", func(cpu *arm64.CPU) error { return nil })
	r.regSym("__strlen_chk", func(cpu *arm64.CPU) error {
		cpu.X[0] = uint64(len(r.Mem.ReadCString(cpu.X[0])))
		return nil
	})
	r.regSym("__memcpy_chk", func(cpu *arm64.CPU) error {
		dst, src, n := cpu.X[0], cpu.X[1], cpu.X[2]
		if n > 0 {
			_ = r.Mem.WriteBytes(dst, r.Mem.ReadBytes(src, n))
		}
		cpu.X[0] = dst
		return nil
	})
	r.regSym("__memmove_chk", func(cpu *arm64.CPU) error {
		dst, src, n := cpu.X[0], cpu.X[1], cpu.X[2]
		if n > 0 {
			b := append([]byte(nil), r.Mem.ReadBytes(src, n)...)
			_ = r.Mem.WriteBytes(dst, b)
		}
		cpu.X[0] = dst
		return nil
	})
	r.regSym("__memset_chk", func(cpu *arm64.CPU) error {
		dst, c, n := cpu.X[0], byte(cpu.X[1]), cpu.X[2]
		if n > 0 {
			if sl, ok := r.Mem.Slice(dst, n); ok {
				for i := range sl {
					sl[i] = c
				}
			}
		}
		cpu.X[0] = dst
		return nil
	})
	r.regSym("__strcpy_chk", func(cpu *arm64.CPU) error {
		dst, src := cpu.X[0], cpu.X[1]
		s := r.Mem.ReadCString(src)
		_ = r.Mem.WriteBytes(dst, append([]byte(s), 0))
		cpu.X[0] = dst
		return nil
	})
	r.regSym("__strncpy_chk", func(cpu *arm64.CPU) error {
		dst, src, n := cpu.X[0], cpu.X[1], cpu.X[2]
		s := r.Mem.ReadCString(src)
		out := make([]byte, n)
		copy(out, s)
		_ = r.Mem.WriteBytes(dst, out)
		cpu.X[0] = dst
		return nil
	})
	r.regSym("__strncpy_chk2", func(cpu *arm64.CPU) error {
		dst, src, n := cpu.X[0], cpu.X[1], cpu.X[2]
		s := r.Mem.ReadCString(src)
		out := make([]byte, n)
		copy(out, s)
		_ = r.Mem.WriteBytes(dst, out)
		cpu.X[0] = dst
		return nil
	})
	r.regLeaf("strcasecmp", func(cpu *arm64.CPU) error {
		a := strings.ToLower(r.Mem.ReadCString(cpu.X[0]))
		b := strings.ToLower(r.Mem.ReadCString(cpu.X[1]))
		cpu.X[0] = uint64(int64(strings.Compare(a, b)))
		return nil
	})
	r.regLeaf("strncasecmp", func(cpu *arm64.CPU) error {
		n := int(cpu.X[2])
		a := strings.ToLower(r.Mem.ReadCString(cpu.X[0]))
		b := strings.ToLower(r.Mem.ReadCString(cpu.X[1]))
		if len(a) > n {
			a = a[:n]
		}
		if len(b) > n {
			b = b[:n]
		}
		cpu.X[0] = uint64(int64(strings.Compare(a, b)))
		return nil
	})
	r.regLeaf("strcat", func(cpu *arm64.CPU) error {
		dst, src := cpu.X[0], cpu.X[1]
		cur := r.Mem.ReadCString(dst)
		add := r.Mem.ReadCString(src)
		_ = r.Mem.WriteBytes(dst+uint64(len(cur)), append([]byte(add), 0))
		cpu.X[0] = dst
		return nil
	})
	r.regSym("wcschr", func(cpu *arm64.CPU) error {
		ptr, wc := cpu.X[0], uint32(cpu.X[1])
		for i := uint64(0); i < 1<<20; i++ {
			v := r.Mem.Read32(ptr + i*4)
			if v == wc {
				cpu.X[0] = ptr + i*4
				return nil
			}
			if v == 0 {
				break
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("vsnprintf", func(cpu *arm64.CPU) error {
		buf, sz, fmtPtr, apPtr := cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[3]
		s := formatPrintfArgs(r.Mem.ReadCString(fmtPtr), makeVAListReader(apPtr))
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
	r.regSym("vsprintf", func(cpu *arm64.CPU) error {
		buf, fmtPtr, apPtr := cpu.X[0], cpu.X[1], cpu.X[2]
		s := formatPrintfArgs(r.Mem.ReadCString(fmtPtr), makeVAListReader(apPtr))
		if buf != 0 {
			_ = r.Mem.WriteBytes(buf, append([]byte(s), 0))
		}
		cpu.X[0] = uint64(len(s))
		return nil
	})
	r.regSym("__android_log_vprint", func(cpu *arm64.CPU) error {
		prio := int(int32(cpu.X[0]))
		tag := r.Mem.ReadCString(cpu.X[1])
		fmtStr := r.Mem.ReadCString(cpu.X[2])
		msg := formatPrintfArgs(fmtStr, makeVAListReader(cpu.X[3]))
		if prio >= 4 {
			r.log("[log/%d/%s] %s", prio, tag, strings.TrimRight(msg, "\r\n"))
		}
		cpu.X[0] = uint64(len(msg))
		return nil
	})
	r.regSym("__android_log_print", func(cpu *arm64.CPU) error {
		prio := int(int32(cpu.X[0]))
		tag := r.Mem.ReadCString(cpu.X[1])
		fmtStr := r.Mem.ReadCString(cpu.X[2])
		argIdx := 0
		nextGP := func() uint64 {
			if argIdx < 5 {
				v := cpu.X[3+argIdx]
				argIdx++
				return v
			}
			v := r.Mem.Read64(cpu.SP + uint64(argIdx-5)*8)
			argIdx++
			return v
		}
		msg := formatPrintfArgs(fmtStr, nextGP)
		if prio >= 4 {
			r.log("[log/%d/%s] %s", prio, tag, strings.TrimRight(msg, "\r\n"))
		}
		cpu.X[0] = uint64(len(msg))
		return nil
	})
	r.regSym("__vsprintf_chk", func(cpu *arm64.CPU) error {
		// int __vsprintf_chk(char *dst, int flag, size_t dstlen, const char *fmt, va_list ap)
		buf, sz, fmtPtr, apPtr := cpu.X[0], cpu.X[2], cpu.X[3], cpu.X[4]
		s := formatPrintfArgs(r.Mem.ReadCString(fmtPtr), makeVAListReader(apPtr))
		if buf != 0 {
			n := uint64(len(s))
			if sz > 0 && n >= sz {
				n = sz - 1
			}
			_ = r.Mem.WriteBytes(buf, append([]byte(s[:n]), 0))
		}
		cpu.X[0] = uint64(len(s))
		return nil
	})
	r.regSym("__vsnprintf_chk", func(cpu *arm64.CPU) error {
		buf, sz, fmtPtr, apPtr := cpu.X[0], cpu.X[1], cpu.X[4], cpu.X[5]
		s := formatPrintfArgs(r.Mem.ReadCString(fmtPtr), makeVAListReader(apPtr))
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
	r.regSym("snprintf", func(cpu *arm64.CPU) error {
		buf, sz, fmtPtr := cpu.X[0], cpu.X[1], cpu.X[2]
		argIdx := 0
		nextGP := func() uint64 {
			if argIdx < 5 {
				v := cpu.X[3+argIdx]
				argIdx++
				return v
			}
			v := r.Mem.Read64(cpu.SP + uint64(argIdx-5)*8)
			argIdx++
			return v
		}
		s := formatPrintfArgs(r.Mem.ReadCString(fmtPtr), nextGP)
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
	r.regSym("sprintf", func(cpu *arm64.CPU) error {
		buf, fmtPtr := cpu.X[0], cpu.X[1]
		argIdx := 0
		nextGP := func() uint64 {
			if argIdx < 6 {
				v := cpu.X[2+argIdx]
				argIdx++
				return v
			}
			v := r.Mem.Read64(cpu.SP + uint64(argIdx-6)*8)
			argIdx++
			return v
		}
		s := formatPrintfArgs(r.Mem.ReadCString(fmtPtr), nextGP)
		if buf != 0 {
			_ = r.Mem.WriteBytes(buf, append([]byte(s), 0))
		}
		cpu.X[0] = uint64(len(s))
		return nil
	})
	r.regSym("__sprintf_chk", func(cpu *arm64.CPU) error {
		// int __sprintf_chk(char *dst, int flag, size_t dstlen, const char *fmt, ...)
		buf, sz, fmtPtr := cpu.X[0], cpu.X[2], cpu.X[3]
		argIdx := 0
		nextGP := func() uint64 {
			if argIdx < 4 {
				v := cpu.X[4+argIdx]
				argIdx++
				return v
			}
			v := r.Mem.Read64(cpu.SP + uint64(argIdx-4)*8)
			argIdx++
			return v
		}
		s := formatPrintfArgs(r.Mem.ReadCString(fmtPtr), nextGP)
		if buf != 0 {
			n := uint64(len(s))
			if sz > 0 && n >= sz {
				n = sz - 1
			}
			_ = r.Mem.WriteBytes(buf, append([]byte(s[:n]), 0))
		}
		cpu.X[0] = uint64(len(s))
		return nil
	})
	r.regSym("__snprintf_chk", func(cpu *arm64.CPU) error {
		// int __snprintf_chk(char *dst, size_t maxlen, int flag, size_t dstlen, const char *fmt, ...)
		buf, sz, fmtPtr := cpu.X[0], cpu.X[1], cpu.X[4]
		argIdx := 0
		nextGP := func() uint64 {
			if argIdx < 3 {
				v := cpu.X[5+argIdx]
				argIdx++
				return v
			}
			v := r.Mem.Read64(cpu.SP + uint64(argIdx-3)*8)
			argIdx++
			return v
		}
		s := formatPrintfArgs(r.Mem.ReadCString(fmtPtr), nextGP)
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
	r.regSym("printf", func(cpu *arm64.CPU) error {
		s := r.Mem.ReadCString(cpu.X[0])
		cpu.X[0] = uint64(len(s))
		return nil
	})
	r.regLeaf("strdup", func(cpu *arm64.CPU) error {
		if cpu.X[0] == 0 {
			cpu.X[0] = 0
			return nil
		}
		s := r.Mem.ReadCString(cpu.X[0])
		cpu.X[0] = r.Mem.DupCString(s)
		return nil
	})
	r.regLeaf("strndup", func(cpu *arm64.CPU) error {
		if cpu.X[0] == 0 {
			cpu.X[0] = 0
			return nil
		}
		s := r.Mem.ReadCStringN(cpu.X[0], cpu.X[1])
		cpu.X[0] = r.Mem.DupCString(s)
		return nil
	})
	r.regSym("sleep", func(cpu *arm64.CPU) error {
		sec := cpu.X[0]
		if sec > 0 {
			d := time.Duration(sec) * time.Second
			if d > 5*time.Second {
				d = 5 * time.Second
			}
			guesttime.Sleep(d, r.closedCh)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("usleep", func(cpu *arm64.CPU) error {
		usec := cpu.X[0]
		if usec > 0 {
			d := time.Duration(usec) * time.Microsecond
			if d > 50*time.Millisecond {
				d = 50 * time.Millisecond
			}
			guesttime.Sleep(d, r.closedCh)
		} else {
			r.cooperativeYield()
		}
		cpu.X[0] = 0
		return nil
	})
	r.regLeaf("strstr", func(cpu *arm64.CPU) error {
		hay := r.Mem.ReadCString(cpu.X[0])
		ndl := r.Mem.ReadCString(cpu.X[1])
		if ndl == "" {
			return nil
		}
		idx := strings.Index(hay, ndl)
		if idx < 0 {
			cpu.X[0] = 0
		} else {
			cpu.X[0] = cpu.X[0] + uint64(idx)
		}
		return nil
	})
	var strtokMu sync.Mutex
	strtokState := map[uint64]uint64{}
	runStrtok := func(strPtr, delimPtr uint64, savePtr *uint64) uint64 {
		delim := r.Mem.ReadCString(delimPtr)
		cur := strPtr
		if cur == 0 {
			cur = *savePtr
		}
		if cur == 0 {
			return 0
		}
		isDelim := func(b byte) bool {
			for i := 0; i < len(delim); i++ {
				if delim[i] == b {
					return true
				}
			}
			return false
		}
		for {
			b := r.Mem.Read8(cur)
			if b == 0 {
				*savePtr = 0
				return 0
			}
			if !isDelim(b) {
				break
			}
			cur++
		}
		tokStart := cur
		for {
			b := r.Mem.Read8(cur)
			if b == 0 {
				*savePtr = 0
				return tokStart
			}
			if isDelim(b) {
				r.Mem.Write8(cur, 0)
				*savePtr = cur + 1
				return tokStart
			}
			cur++
		}
	}
	r.regSym("strtok", func(cpu *arm64.CPU) error {
		strtokMu.Lock()
		saved := strtokState[cpu.ThreadID]
		tok := runStrtok(cpu.X[0], cpu.X[1], &saved)
		strtokState[cpu.ThreadID] = saved
		strtokMu.Unlock()
		cpu.X[0] = tok
		return nil
	})
	r.regSym("strtok_r", func(cpu *arm64.CPU) error {
		saveAddr := cpu.X[2]
		var saved uint64
		if saveAddr != 0 {
			saved = r.Mem.Read64(saveAddr)
		}
		tok := runStrtok(cpu.X[0], cpu.X[1], &saved)
		if saveAddr != 0 {
			r.Mem.Write64(saveAddr, saved)
		}
		cpu.X[0] = tok
		return nil
	})
	r.regSym("sscanf", func(cpu *arm64.CPU) error {
		src := r.Mem.ReadCString(cpu.X[0])
		fmtStr := r.Mem.ReadCString(cpu.X[1])
		si := 0
		argIdx := 0
		nextPtr := func() uint64 {
			var p uint64
			if argIdx < 6 {
				p = cpu.X[2+argIdx]
			} else {
				p = r.Mem.Read64(cpu.SP + uint64(argIdx-6)*8)
			}
			argIdx++
			return p
		}
		matched := 0
		for fi := 0; fi < len(fmtStr); fi++ {
			fc := fmtStr[fi]
			if fc == ' ' || fc == '\t' || fc == '\n' {
				for si < len(src) && (src[si] == ' ' || src[si] == '\t' || src[si] == '\n') {
					si++
				}
				continue
			}
			if fc != '%' {
				if si < len(src) && src[si] == fc {
					si++
					continue
				}
				break
			}
			fi++
			if fi >= len(fmtStr) {
				break
			}
			suppress := false
			if fmtStr[fi] == '*' {
				suppress = true
				fi++
			}
			for fi < len(fmtStr) && fmtStr[fi] >= '0' && fmtStr[fi] <= '9' {
				fi++
			}
			longMod := 0
			for fi < len(fmtStr) && (fmtStr[fi] == 'l' || fmtStr[fi] == 'h') {
				if fmtStr[fi] == 'l' {
					longMod++
				}
				fi++
			}
			if fi >= len(fmtStr) {
				break
			}
			spec := fmtStr[fi]
			if spec != 'c' {
				for si < len(src) && (src[si] == ' ' || src[si] == '\t' || src[si] == '\n') {
					si++
				}
			}
			switch spec {
			case 'c':
				if si >= len(src) {
					cpu.X[0] = uint64(matched)
					return nil
				}
				ch := src[si]
				si++
				if !suppress {
					if dst := nextPtr(); dst != 0 {
						r.Mem.Write8(dst, ch)
					}
					matched++
				}
			case 'p':
				if si+1 < len(src) && src[si] == '0' && (src[si+1] == 'x' || src[si+1] == 'X') {
					si += 2
				}
				start := si
				for si < len(src) && ((src[si] >= '0' && src[si] <= '9') || (src[si] >= 'a' && src[si] <= 'f') || (src[si] >= 'A' && src[si] <= 'F')) {
					si++
				}
				if si == start {
					cpu.X[0] = uint64(matched)
					return nil
				}
				val, _ := strconv.ParseUint(src[start:si], 16, 64)
				if !suppress {
					if dst := nextPtr(); dst != 0 {
						r.Mem.Write64(dst, val)
					}
					matched++
				}
			case 'x', 'X':
				if si+1 < len(src) && src[si] == '0' && (src[si+1] == 'x' || src[si+1] == 'X') {
					si += 2
				}
				start := si
				for si < len(src) && ((src[si] >= '0' && src[si] <= '9') || (src[si] >= 'a' && src[si] <= 'f') || (src[si] >= 'A' && src[si] <= 'F')) {
					si++
				}
				if si == start {
					cpu.X[0] = uint64(matched)
					return nil
				}
				val, _ := strconv.ParseUint(src[start:si], 16, 64)
				if !suppress {
					if dst := nextPtr(); dst != 0 {
						if longMod > 0 {
							r.Mem.Write64(dst, val)
						} else {
							r.Mem.Write32(dst, uint32(val))
						}
					}
					matched++
				}
			case 'd', 'i', 'u':
				start := si
				if si < len(src) && (src[si] == '-' || src[si] == '+') {
					si++
				}
				for si < len(src) && src[si] >= '0' && src[si] <= '9' {
					si++
				}
				if si == start {
					cpu.X[0] = uint64(matched)
					return nil
				}
				val, _ := strconv.ParseInt(src[start:si], 10, 64)
				if !suppress {
					if dst := nextPtr(); dst != 0 {
						if longMod > 0 {
							r.Mem.Write64(dst, uint64(val))
						} else {
							r.Mem.Write32(dst, uint32(val))
						}
					}
					matched++
				}
			case 's':
				start := si
				for si < len(src) && src[si] != ' ' && src[si] != '\t' && src[si] != '\n' && src[si] != '\r' {
					si++
				}
				if si == start {
					cpu.X[0] = uint64(matched)
					return nil
				}
				if !suppress {
					if dst := nextPtr(); dst != 0 {
						_ = r.Mem.WriteBytes(dst, append([]byte(src[start:si]), 0))
					}
					matched++
				}
			}
		}
		cpu.X[0] = uint64(matched)
		return nil
	})
	r.regSym("fscanf", func(cpu *arm64.CPU) error {
		fp := cpu.X[0]
		fmtStr := r.Mem.ReadCString(cpu.X[1])
		_, f := getFILE(fp)
		if f == nil {
			cpu.X[0] = ^uint64(0) // EOF
			return nil
		}
		f.mu.Lock()
		if int(f.Offset) >= len(f.Data) {
			f.mu.Unlock()
			r.Mem.Write32(fp+4, 1)
			cpu.X[0] = ^uint64(0) // EOF
			return nil
		}
		src := string(f.Data[f.Offset:])
		f.mu.Unlock()

		si := 0
		argIdx := 0
		nextPtr := func() uint64 {
			var p uint64
			if argIdx < 6 {
				p = cpu.X[2+argIdx]
			} else {
				p = r.Mem.Read64(cpu.SP + uint64(argIdx-6)*8)
			}
			argIdx++
			return p
		}
		matched := 0
		for fi := 0; fi < len(fmtStr); fi++ {
			fc := fmtStr[fi]
			if fc == ' ' || fc == '\t' || fc == '\n' || fc == '\r' {
				for si < len(src) && (src[si] == ' ' || src[si] == '\t' || src[si] == '\n' || src[si] == '\r') {
					si++
				}
				continue
			}
			if fc != '%' {
				if si < len(src) && src[si] == fc {
					si++
					continue
				}
				break
			}
			fi++
			if fi >= len(fmtStr) {
				break
			}
			suppress := false
			if fmtStr[fi] == '*' {
				suppress = true
				fi++
			}
			width := 0
			for fi < len(fmtStr) && fmtStr[fi] >= '0' && fmtStr[fi] <= '9' {
				width = width*10 + int(fmtStr[fi]-'0')
				fi++
			}
			longMod := 0
			for fi < len(fmtStr) && (fmtStr[fi] == 'l' || fmtStr[fi] == 'h') {
				if fmtStr[fi] == 'l' {
					longMod++
				}
				fi++
			}
			if fi >= len(fmtStr) {
				break
			}
			spec := fmtStr[fi]
			if spec != 'c' && spec != '[' {
				for si < len(src) && (src[si] == ' ' || src[si] == '\t' || src[si] == '\n' || src[si] == '\r') {
					si++
				}
			}
			switch spec {
			case 'x', 'X':
				start := si
				for si < len(src) && (width == 0 || si-start < width) && ((src[si] >= '0' && src[si] <= '9') || (src[si] >= 'a' && src[si] <= 'f') || (src[si] >= 'A' && src[si] <= 'F')) {
					si++
				}
				if si == start {
					goto doneFscanf
				}
				val, _ := strconv.ParseUint(src[start:si], 16, 64)
				if !suppress {
					if dst := nextPtr(); dst != 0 {
						if longMod > 0 {
							r.Mem.Write64(dst, val)
						} else {
							r.Mem.Write32(dst, uint32(val))
						}
					}
					matched++
				}
			case 'd', 'i', 'u':
				start := si
				if si < len(src) && (src[si] == '-' || src[si] == '+') {
					si++
				}
				for si < len(src) && (width == 0 || si-start < width) && src[si] >= '0' && src[si] <= '9' {
					si++
				}
				if si == start {
					goto doneFscanf
				}
				val, _ := strconv.ParseInt(src[start:si], 10, 64)
				if !suppress {
					if dst := nextPtr(); dst != 0 {
						if longMod > 0 {
							r.Mem.Write64(dst, uint64(val))
						} else {
							r.Mem.Write32(dst, uint32(val))
						}
					}
					matched++
				}
			case 's':
				start := si
				for si < len(src) && (width == 0 || si-start < width) && src[si] != ' ' && src[si] != '\t' && src[si] != '\n' && src[si] != '\r' {
					si++
				}
				if si == start {
					goto doneFscanf
				}
				if !suppress {
					if dst := nextPtr(); dst != 0 {
						_ = r.Mem.WriteBytes(dst, append([]byte(src[start:si]), 0))
					}
					matched++
				}
			case '[':
				// Scanset like %[^\n]
				fi++
				neg := false
				if fi < len(fmtStr) && fmtStr[fi] == '^' {
					neg = true
					fi++
				}
				setStart := fi
				for fi < len(fmtStr) && fmtStr[fi] != ']' {
					fi++
				}
				chars := fmtStr[setStart:fi]
				start := si
				for si < len(src) && (width == 0 || si-start < width) {
					inSet := strings.IndexByte(chars, src[si]) >= 0
					if (neg && inSet) || (!neg && !inSet) {
						break
					}
					si++
				}
				if si == start {
					goto doneFscanf
				}
				if !suppress {
					if dst := nextPtr(); dst != 0 {
						_ = r.Mem.WriteBytes(dst, append([]byte(src[start:si]), 0))
					}
					matched++
				}
			case 'c':
				cnt := width
				if cnt <= 0 {
					cnt = 1
				}
				if si+cnt > len(src) {
					goto doneFscanf
				}
				if !suppress {
					if dst := nextPtr(); dst != 0 {
						_ = r.Mem.WriteBytes(dst, []byte(src[si:si+cnt]))
					}
					matched++
				}
				si += cnt
			}
		}
	doneFscanf:
		f.mu.Lock()
		f.Offset += int64(si)
		f.mu.Unlock()
		cpu.X[0] = uint64(matched)
		return nil
	})
	r.regSym("fprintf", func(cpu *arm64.CPU) error {
		msg := r.Mem.ReadCString(cpu.X[1])
		if strings.TrimSpace(msg) != "" {
			r.log("[native/stderr] %s", strings.TrimRight(msg, "\n"))
		}
		cpu.X[0] = uint64(len(msg))
		return nil
	})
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
	r.regSym("getpid", func(cpu *arm64.CPU) error { cpu.X[0] = 4821; return nil })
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
		case 3: // AT_PHDR
			cpu.X[0] = 0x7f80400040
		case 4: // AT_PHENT
			cpu.X[0] = 56
		case 5: // AT_PHNUM
			cpu.X[0] = 2
		case 6: // AT_PAGESZ
			cpu.X[0] = 4096
		case 7: // AT_BASE (/system/bin/linker64)
			cpu.X[0] = 0x7f80400000
		case 16: // AT_HWCAP: baseline ARMv8.0 FP + ASIMD
			cpu.X[0] = 0x3
		case 17: // AT_CLKTCK
			cpu.X[0] = 100
		case 25: // AT_RANDOM
			cpu.X[0] = r.auxRandomAddr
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
		if r.Env != nil && r.Env.HW != nil {
			if pv, ok := r.Env.HW.AndroidSystemProperty(k); ok {
				val = pv
			}
		}
		if val == "" {
			switch k {
			case "ro.build.version.sdk":
				val = "34"
			case "ro.build.version.release":
				val = "14"
			case "ro.product.model":
				val = "Pixel 8 Pro"
			case "ro.product.manufacturer":
				val = "Google"
			case "ro.product.cpu.abi":
				val = "arm64-v8a"
			}
		}
		if r.TraceSVC {
			r.log("[prop] get %q -> %q", k, val)
		}
		if dst != 0 {
			_ = r.Mem.WriteBytes(dst, append([]byte(val), 0))
		}
		cpu.X[0] = uint64(len(val))
		return nil
	})
	r.regSym("android_get_device_api_level", func(cpu *arm64.CPU) error {
		sdk := 34
		if r.Env != nil && r.Env.HW != nil {
			if s := r.Env.HW.GetConfig().Device.SDKInt; s > 0 {
				sdk = s
			}
		}
		cpu.X[0] = uint64(sdk)
		return nil
	})
	r.regSym("ASharedMemory_create", func(cpu *arm64.CPU) error {
		name := "ashmem"
		if cpu.X[0] != 0 {
			if s := r.Mem.ReadCString(cpu.X[0]); s != "" {
				name = s
			}
		}
		sz := int(cpu.X[1])
		if sz < 0 || sz > (128<<20) {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		fd := r.allocFD(&VFSFile{Path: "/memfd:" + name, Data: make([]byte, sz), Flags: 2})
		cpu.X[0] = uint64(int64(fd))
		return nil
	})
	r.regSym("ASharedMemory_getSize", func(cpu *arm64.CPU) error {
		if f := r.getFD(int32(cpu.X[0])); f != nil {
			f.mu.Lock()
			sz := len(f.Data)
			f.mu.Unlock()
			cpu.X[0] = uint64(sz)
			return nil
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("ASharedMemory_setProt", func(cpu *arm64.CPU) error {
		cpu.X[0] = 0
		return nil
	})
	sendfileFn := func(cpu *arm64.CPU) error {
		outFD := int32(cpu.X[0])
		inFD := int32(cpu.X[1])
		offPtr := cpu.X[2]
		count := int(cpu.X[3])
		inF := r.getFD(inFD)
		outF := r.getFD(outFD)
		if inF == nil || outF == nil || count < 0 {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		inF.mu.Lock()
		pos := int(inF.Offset)
		if offPtr != 0 {
			pos = int(int64(r.Mem.Read64(offPtr)))
		}
		if pos < 0 || pos >= len(inF.Data) {
			inF.mu.Unlock()
			cpu.X[0] = 0
			return nil
		}
		end := pos + count
		if end > len(inF.Data) {
			end = len(inF.Data)
		}
		chunk := append([]byte(nil), inF.Data[pos:end]...)
		if offPtr != 0 {
			r.Mem.Write64(offPtr, uint64(end))
		} else {
			inF.Offset = int64(end)
		}
		inF.mu.Unlock()
		outF.mu.Lock()
		if int(outF.Offset) == len(outF.Data) {
			outF.Data = append(outF.Data, chunk...)
		} else {
			need := int(outF.Offset) + len(chunk)
			if need > len(outF.Data) {
				next := make([]byte, need)
				copy(next, outF.Data)
				outF.Data = next
			}
			copy(outF.Data[int(outF.Offset):], chunk)
		}
		outF.Offset += int64(len(chunk))
		p := outF.Path
		snap := append([]byte(nil), outF.Data...)
		outF.mu.Unlock()
		if p != "" && !strings.HasPrefix(p, "/memfd:") && r.Env != nil && r.Env.VFS != nil {
			_ = r.Env.VFS.WriteFile(p, snap)
		}
		cpu.X[0] = uint64(len(chunk))
		return nil
	}
	r.regSym("sendfile", sendfileFn)
	r.regSym("sendfile64", sendfileFn)
	readWideASCII := func(wptr uint64) (string, int) {
		if wptr == 0 {
			return "", 0
		}
		var b []byte
		for i := 0; i < 256; i++ {
			wc := r.Mem.Read32(wptr + uint64(i*4))
			if wc == 0 || wc >= 0x80 {
				break
			}
			b = append(b, byte(wc))
		}
		return string(b), len(b)
	}
	for _, sym := range []string{"wcstoul", "wcstoull"} {
		r.regSym(sym, func(cpu *arm64.CPU) error {
			s, _ := readWideASCII(cpu.X[0])
			endPtr := cpu.X[1]
			base := int(int32(cpu.X[2]))
			trim := strings.TrimLeft(s, " \t\n\r")
			lead := len(s) - len(trim)
			endIdx := 0
			for endIdx < len(trim) {
				c := trim[endIdx]
				if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (endIdx == 0 && (c == '+' || c == '-')) {
					endIdx++
				} else {
					break
				}
			}
			u, err := strconv.ParseUint(strings.TrimPrefix(trim[:endIdx], "+"), base, 64)
			if err != nil {
				if endPtr != 0 {
					r.Mem.Write64(endPtr, cpu.X[0])
				}
				cpu.X[0] = 0
				return nil
			}
			if endPtr != 0 {
				r.Mem.Write64(endPtr, cpu.X[0]+uint64((lead+endIdx)*4))
			}
			cpu.X[0] = u
			return nil
		})
	}
	for _, sym := range []string{"wcstol", "wcstoll"} {
		r.regSym(sym, func(cpu *arm64.CPU) error {
			s, _ := readWideASCII(cpu.X[0])
			endPtr := cpu.X[1]
			base := int(int32(cpu.X[2]))
			trim := strings.TrimLeft(s, " \t\n\r")
			lead := len(s) - len(trim)
			endIdx := 0
			for endIdx < len(trim) {
				c := trim[endIdx]
				if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (endIdx == 0 && (c == '+' || c == '-')) {
					endIdx++
				} else {
					break
				}
			}
			v, err := strconv.ParseInt(trim[:endIdx], base, 64)
			if err != nil {
				if endPtr != 0 {
					r.Mem.Write64(endPtr, cpu.X[0])
				}
				cpu.X[0] = 0
				return nil
			}
			if endPtr != 0 {
				r.Mem.Write64(endPtr, cpu.X[0]+uint64((lead+endIdx)*4))
			}
			cpu.X[0] = uint64(v)
			return nil
		})
	}
	for _, sym := range []string{"wcstod", "wcstold", "wcstof"} {
		symName := sym
		r.regSym(symName, func(cpu *arm64.CPU) error {
			s, _ := readWideASCII(cpu.X[0])
			endPtr := cpu.X[1]
			trim := strings.TrimLeft(s, " \t\n\r")
			lead := len(s) - len(trim)
			endIdx := 0
			for endIdx < len(trim) {
				c := trim[endIdx]
				if (c >= '0' && c <= '9') || c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-' {
					endIdx++
				} else {
					break
				}
			}
			f, err := strconv.ParseFloat(trim[:endIdx], 64)
			if err != nil {
				if endPtr != 0 {
					r.Mem.Write64(endPtr, cpu.X[0])
				}
				cpu.V[0][0], cpu.V[0][1] = 0, 0
				return nil
			}
			if endPtr != 0 {
				r.Mem.Write64(endPtr, cpu.X[0]+uint64((lead+endIdx)*4))
			}
			if symName == "wcstof" {
				cpu.V[0][0] = uint64(math.Float32bits(float32(f)))
				cpu.V[0][1] = 0
			} else if symName == "wcstold" {
				cpu.V[0][0], cpu.V[0][1] = float64ToBinary128(f)
			} else {
				cpu.V[0][0] = math.Float64bits(f)
				cpu.V[0][1] = 0
			}
			return nil
		})
	}
	r.regSym("__system_property_find", func(cpu *arm64.CPU) error {
		k := r.Mem.ReadCString(cpu.X[0])
		if r.Env != nil && r.Env.HW != nil {
			if _, ok := r.Env.HW.AndroidSystemProperty(k); ok {
				cpu.X[0] = r.Mem.AllocCString(k)
				return nil
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("__system_property_read", func(cpu *arm64.CPU) error {
		k := r.Mem.ReadCString(cpu.X[0])
		nameDst, valDst := cpu.X[1], cpu.X[2]
		val := ""
		if r.Env != nil && r.Env.HW != nil {
			val, _ = r.Env.HW.AndroidSystemProperty(k)
		}
		if nameDst != 0 {
			_ = r.Mem.WriteBytes(nameDst, append([]byte(k), 0))
		}
		if valDst != 0 {
			_ = r.Mem.WriteBytes(valDst, append([]byte(val), 0))
		}
		cpu.X[0] = uint64(len(val))
		return nil
	})
	r.regSym("__system_property_read_callback", func(cpu *arm64.CPU) error {
		k := r.Mem.ReadCString(cpu.X[0])
		cb := cpu.X[1]
		cookie := cpu.X[2]
		val := ""
		if r.Env != nil && r.Env.HW != nil {
			val, _ = r.Env.HW.AndroidSystemProperty(k)
		}
		if cb != 0 {
			kPtr := r.Mem.AllocCString(k)
			vPtr := r.Mem.AllocCString(val)
			_, err := cpu.Call(cb, cookie, kPtr, vPtr, 1)
			if err != nil {
				return err
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("strerror", func(cpu *arm64.CPU) error {
		cpu.X[0] = r.Mem.AllocCString("errno")
		return nil
	})
	r.regSym("clock_gettime", func(cpu *arm64.CPU) error {
		clkID := int(cpu.X[0])
		tsPtr := cpu.X[1]
		if tsPtr != 0 {
			switch clkID {
			case 1, 4, 6, 7: // CLOCK_MONOTONIC, CLOCK_MONOTONIC_RAW, CLOCK_MONOTONIC_COARSE, CLOCK_BOOTTIME
				d := r.monoNow()
				r.Mem.Write64(tsPtr, uint64(d/time.Second))
				r.Mem.Write64(tsPtr+8, uint64(d%time.Second))
			default: // CLOCK_REALTIME, etc.
				now := time.Now()
				r.Mem.Write64(tsPtr, uint64(now.Unix()))
				r.Mem.Write64(tsPtr+8, uint64(now.Nanosecond()))
			}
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
	var randSeed uint64 = 1
	var randMu sync.Mutex
	r.regSym("srand", func(cpu *arm64.CPU) error {
		randMu.Lock()
		randSeed = uint64(uint32(cpu.X[0]))
		if randSeed == 0 {
			randSeed = 1
		}
		randMu.Unlock()
		return nil
	})
	r.regSym("srandom", func(cpu *arm64.CPU) error {
		randMu.Lock()
		randSeed = uint64(uint32(cpu.X[0]))
		if randSeed == 0 {
			randSeed = 1
		}
		randMu.Unlock()
		return nil
	})
	nextRand := func() uint32 {
		randMu.Lock()
		randSeed = randSeed*6364136223846793005 + 1442695040888963407
		v := uint32((randSeed >> 33) & 0x7fffffff)
		randMu.Unlock()
		return v
	}
	r.regSym("rand", func(cpu *arm64.CPU) error {
		cpu.X[0] = uint64(nextRand())
		return nil
	})
	r.regSym("random", func(cpu *arm64.CPU) error {
		cpu.X[0] = uint64(nextRand())
		return nil
	})
	r.regSym("arc4random", func(cpu *arm64.CPU) error {
		var b [4]byte
		_, _ = rand.Read(b[:])
		cpu.X[0] = uint64(binary.LittleEndian.Uint32(b[:]))
		return nil
	})
	r.regSym("arc4random_buf", func(cpu *arm64.CPU) error {
		if sl, ok := r.Mem.Slice(cpu.X[0], cpu.X[1]); ok {
			_, _ = rand.Read(sl)
		}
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
				guesttime.Sleep(d, r.closedCh)
			} else {
				r.cooperativeYield()
			}
		} else {
			r.cooperativeYield()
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
				guesttime.Sleep(d, r.closedCh)
			} else {
				r.cooperativeYield()
			}
		} else {
			r.cooperativeYield()
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("sched_yield", func(cpu *arm64.CPU) error {
		r.cooperativeYield()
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
	r.regSym("prctl", func(cpu *arm64.CPU) error {
		opt := int(cpu.X[0])
		if opt == prSetSeccomp && cpu.X[1] == seccompModeFilter {
			if err := r.installSeccompFilter(cpu.X[2]); err != nil {
				r.setErrno(cpu, errEINVAL)
				cpu.X[0] = ^uint64(0)
				return nil
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("sigaction64", func(cpu *arm64.CPU) error {
		cpu.X[0] = 0
		return nil
	})
	r.regSym("sigaction", func(cpu *arm64.CPU) error {
		signum := int(cpu.X[0])
		actPtr, oldPtr := cpu.X[1], cpu.X[2]
		r.sigMu.Lock()
		prev := r.sigActions[signum]
		if oldPtr != 0 {
			// Android Bionic LP64 struct sigaction: flags@0, handler@8, mask@16, restorer@24
			r.Mem.Write32(oldPtr+0, prev.Flags)
			r.Mem.Write32(oldPtr+4, 0)
			r.Mem.Write64(oldPtr+8, prev.Handler)
			r.Mem.Write64(oldPtr+16, prev.Mask)
			r.Mem.Write64(oldPtr+24, prev.Restorer)
		}
		if actPtr != 0 {
			r.sigActions[signum] = sigActionEntry{
				Flags:    r.Mem.Read32(actPtr + 0),
				Handler:  r.Mem.Read64(actPtr + 8),
				Mask:     r.Mem.Read64(actPtr + 16),
				Restorer: r.Mem.Read64(actPtr + 24),
			}
		}
		r.sigMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("sigemptyset", func(cpu *arm64.CPU) error {
		if cpu.X[0] != 0 {
			r.Mem.Write64(cpu.X[0], 0)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("sigfillset", func(cpu *arm64.CPU) error {
		if cpu.X[0] != 0 {
			r.Mem.Write64(cpu.X[0], ^uint64(0))
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("sigaddset", func(cpu *arm64.CPU) error {
		sig := int(cpu.X[1])
		if cpu.X[0] != 0 && sig >= 1 && sig <= 64 {
			m := r.Mem.Read64(cpu.X[0]) | (uint64(1) << uint(sig-1))
			r.Mem.Write64(cpu.X[0], m)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("sigdelset", func(cpu *arm64.CPU) error {
		sig := int(cpu.X[1])
		if cpu.X[0] != 0 && sig >= 1 && sig <= 64 {
			m := r.Mem.Read64(cpu.X[0]) &^ (uint64(1) << uint(sig-1))
			r.Mem.Write64(cpu.X[0], m)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("sigismember", func(cpu *arm64.CPU) error {
		sig := int(cpu.X[1])
		if cpu.X[0] != 0 && sig >= 1 && sig <= 64 {
			if (r.Mem.Read64(cpu.X[0]) & (uint64(1) << uint(sig-1))) != 0 {
				cpu.X[0] = 1
				return nil
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("__cxa_atexit", func(cpu *arm64.CPU) error {
		r.mu.Lock()
		r.atexitFns = append(r.atexitFns, cpu.X[0])
		r.mu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("__cxa_finalize", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("__register_atfork", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	resolveSymByName := func(name string) uint64 {
		if va, ok := r.lookupDataSym(name); ok {
			return va
		}
		r.mu.Lock()
		va, ok := r.ExportSyms[name]
		r.mu.Unlock()
		if ok {
			return va
		}
		r.trapMu.RLock()
		va, ok = r.symTramp[name]
		r.trapMu.RUnlock()
		if ok {
			return va
		}
		if base, hasVer := stripSymVersion(name); hasVer {
			if va, ok := r.lookupDataSym(base); ok {
				return va
			}
			r.mu.Lock()
			va, ok = r.ExportSyms[base]
			r.mu.Unlock()
			if ok {
				return va
			}
			r.trapMu.RLock()
			va = r.symTramp[base]
			r.trapMu.RUnlock()
		}
		return va
	}
	r.regSym("dlsym", func(cpu *arm64.CPU) error {
		name := r.Mem.ReadCString(cpu.X[1])
		va := resolveSymByName(name)
		if va == 0 {
			r.log("[dlsym-miss] %q (handle=0x%x LR=0x%x)", name, cpu.X[0], cpu.X[30])
		} else if r.TraceSVC {
			r.log("[dlsym] %q -> 0x%x", name, va)
		}
		cpu.X[0] = va
		return nil
	})
	r.regSym("__loader_dlsym", func(cpu *arm64.CPU) error {
		name := r.Mem.ReadCString(cpu.X[1])
		va := resolveSymByName(name)
		if va == 0 {
			r.log("[dlsym-miss] __loader_dlsym %q (handle=0x%x caller=0x%x LR=0x%x)", name, cpu.X[0], cpu.X[2], cpu.X[30])
		}
		cpu.X[0] = va
		return nil
	})
	// Bionic linker64 internal do_dlsym(void* handle, const char* sym_name, const char* sym_ver, const void* caller_addr, void** symbol)
	r.regSym("__dl__Z8do_dlsymPvPKcS1_PKvPS_", func(cpu *arm64.CPU) error {
		name := r.Mem.ReadCString(cpu.X[1])
		outSymPtr := cpu.X[4]
		va := resolveSymByName(name)
		if va == 0 {
			r.log("[dlsym-miss] do_dlsym %q (handle=0x%x caller=0x%x LR=0x%x)", name, cpu.X[0], cpu.X[3], cpu.X[30])
		}
		if outSymPtr != 0 {
			r.Mem.Write64(outSymPtr, va)
		}
		if va != 0 {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	})
	r.regSym("dladdr", func(cpu *arm64.CPU) error {
		addr, infoPtr := cpu.X[0], cpu.X[1]
		if infoPtr == 0 {
			cpu.X[0] = 0
			return nil
		}
		r.Mem.Write64(infoPtr+0, 0)
		r.Mem.Write64(infoPtr+8, 0)
		r.Mem.Write64(infoPtr+16, 0)
		r.Mem.Write64(infoPtr+24, 0)
		r.mu.Lock()
		var hit *LoadedELF
		for _, lib := range r.LoadedLibs {
			if addr >= lib.Base && addr < lib.End {
				hit = lib
				break
			}
		}
		var bestName string
		var bestAddr uint64
		if hit != nil {
			for sym, sv := range hit.Symbols {
				if sv <= addr && sv > bestAddr {
					bestAddr = sv
					bestName = sym
				}
			}
		}
		r.mu.Unlock()
		if hit == nil {
			r.trapMu.RLock()
			jniName := r.jniFuncNames[addr]
			trpName := r.trapNames[addr]
			r.trapMu.RUnlock()
			if jniName != "" {
				r.Mem.Write64(infoPtr+0, r.internDladdrString("/system/lib64/libart.so"))
				r.Mem.Write64(infoPtr+8, 0x7f80200000)
				r.Mem.Write64(infoPtr+16, r.internDladdrString(jniName))
				r.Mem.Write64(infoPtr+24, addr)
				cpu.X[0] = 1
				return nil
			}
			if trpName != "" {
				r.Mem.Write64(infoPtr+0, r.internDladdrString("/apex/com.android.runtime/lib64/bionic/libc.so"))
				r.Mem.Write64(infoPtr+8, 0x7f80000000)
				r.Mem.Write64(infoPtr+16, r.internDladdrString(trpName))
				r.Mem.Write64(infoPtr+24, addr)
				cpu.X[0] = 1
				return nil
			}
			cpu.X[0] = 0
			return nil
		}
		if hit.NameAddr != 0 {
			r.Mem.Write64(infoPtr+0, hit.NameAddr)
		} else {
			libPath := "/data/app/app/lib/arm64/lib" + hit.Name + ".so"
			if r.Env != nil && r.Env.PkgName != "" {
				libPath = "/data/app/" + r.Env.PkgName + "/lib/arm64/lib" + hit.Name + ".so"
			}
			r.Mem.Write64(infoPtr+0, r.internDladdrString(libPath))
		}
		r.Mem.Write64(infoPtr+8, hit.Base)
		if bestName != "" {
			r.Mem.Write64(infoPtr+16, r.internDladdrString(bestName))
			r.Mem.Write64(infoPtr+24, bestAddr)
		}
		cpu.X[0] = 1
		return nil
	})
	r.regSym("dl_iterate_phdr", func(cpu *arm64.CPU) error {
		cb := cpu.X[0]
		data := cpu.X[1]
		if cb == 0 {
			cpu.X[0] = 0
			return nil
		}
		// Snapshot loaded ELF modules sorted by load base for deterministic walk.
		// Cache persistent dlpi_name C-string on LoadedELF.NameAddr (matching Bionic soinfo lifetime).
		type modInfo struct {
			nameAddr uint64
			bias     uint64
			phdr     uint64
			phnum    uint16
		}
		pkg := "app"
		if r.Env != nil {
			if r.Env.PkgName != "" {
				pkg = r.Env.PkgName
			} else if r.Env.HW != nil && r.Env.HW.AppPackage() != "" {
				pkg = r.Env.HW.AppPackage()
			}
		}
		r.mu.Lock()
		mods := make([]modInfo, 0, len(r.LoadedLibs))
		for _, m := range r.LoadedLibs {
			if m == nil || m.PhdrAddr == 0 || m.Phnum == 0 {
				continue
			}
			if m.NameAddr == 0 {
				libFile := m.Name
				if !strings.HasPrefix(libFile, "lib") {
					libFile = "lib" + libFile
				}
				if !strings.HasSuffix(libFile, ".so") {
					libFile += ".so"
				}
				m.NameAddr = r.Mem.AllocCString("/data/app/" + pkg + "/lib/arm64/" + libFile)
			}
			mods = append(mods, modInfo{nameAddr: m.NameAddr, bias: m.Bias, phdr: m.PhdrAddr, phnum: m.Phnum})
		}
		r.mu.Unlock()
		sort.Slice(mods, func(i, j int) bool { return mods[i].bias < mods[j].bias })

		// Android Bionic struct dl_phdr_info (64-bit) is 32 bytes:
		//   uint64 dlpi_addr; char *dlpi_name; Elf64_Phdr *dlpi_phdr; uint16 dlpi_phnum; pad
		const infoSize = 32
		infoPtr := r.Mem.Calloc(1, infoSize)
		defer r.Mem.Free(infoPtr)
		var zeroInfo [infoSize]byte
		for _, m := range mods {
			_ = r.Mem.WriteBytes(infoPtr, zeroInfo[:])
			r.Mem.Write64(infoPtr+0, m.bias)
			r.Mem.Write64(infoPtr+8, m.nameAddr)
			r.Mem.Write64(infoPtr+16, m.phdr)
			r.Mem.Write16(infoPtr+24, m.phnum)
			res, err := cpu.Call(cb, infoPtr, infoSize, data)
			if err != nil {
				return err
			}
			if int32(res) != 0 {
				cpu.X[0] = res
				return nil
			}
		}
		cpu.X[0] = 0
		return nil
	})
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

	// ---- Real Concurrent Pthreads ----
	r.regSym("pthread_key_create", func(cpu *arm64.CPU) error {
		keyPtr := cpu.X[0]
		r.thMu.Lock()
		k := r.nextPthKey
		r.nextPthKey++
		if r.pthDestructors == nil {
			r.pthDestructors = make(map[uint32]uint64)
		}
		r.pthDestructors[k] = cpu.X[1]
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
		if _, ok := r.pthDestructors[k]; !ok {
			r.thMu.Unlock()
			cpu.X[0] = errEINVAL
			return nil
		}
		delete(r.pthDestructors, k)
		for _, ts := range r.threads {
			delete(ts.pthKeys, k)
		}
		r.thMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_getspecific", func(cpu *arm64.CPU) error {
		ts := r.threadOf(cpu)
		k := uint32(cpu.X[0])
		r.thMu.Lock()
		v := ts.pthKeys[k]
		_, valid := r.pthDestructors[k]
		r.thMu.Unlock()
		if valid && v == 0 && k < 120 {
			tls := cpu.TLSAddr
			if tls == 0 {
				tls = r.Mem.TLSAddr()
			}
			if tls != 0 {
				v = r.Mem.Read64(tls + uint64(k+8)*8)
			}
		}
		cpu.X[0] = v
		return nil
	})
	r.regSym("pthread_setspecific", func(cpu *arm64.CPU) error {
		ts := r.threadOf(cpu)
		k := uint32(cpu.X[0])
		val := cpu.X[1]
		r.thMu.Lock()
		if _, ok := r.pthDestructors[k]; !ok {
			r.thMu.Unlock()
			cpu.X[0] = errEINVAL
			return nil
		}
		ts.pthKeys[k] = val
		r.thMu.Unlock()
		// Mirror pthread TLS slot into Bionic TPIDR_EL0 slot table so runtimes
		// like Go cgo (inittls) can discover the TLS slot offset via MRS TPIDR_EL0.
		if k < 120 {
			tls := cpu.TLSAddr
			if tls == 0 {
				tls = r.Mem.TLSAddr()
			}
			if tls != 0 {
				r.Mem.Write64(tls+uint64(k+8)*8, val)
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.initPthreadAttrs()
	r.regSym("wait", func(cpu *arm64.CPU) error {
		r.setErrno(cpu, 10) // ECHILD
		cpu.X[0] = ^uint64(0)
		return nil
	})
	r.regSym("waitpid", func(cpu *arm64.CPU) error {
		r.setErrno(cpu, 10) // ECHILD
		cpu.X[0] = ^uint64(0)
		return nil
	})
	r.regSym("pthread_sigmask", func(cpu *arm64.CPU) error {
		if old := cpu.X[2]; old != 0 {
			r.Mem.Write64(old, 0)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("asprintf", func(cpu *arm64.CPU) error {
		outPtr, fmtPtr := cpu.X[0], cpu.X[1]
		argIdx := 0
		nextGP := func() uint64 {
			if argIdx < 6 {
				v := cpu.X[2+argIdx]
				argIdx++
				return v
			}
			v := r.Mem.Read64(cpu.SP + uint64(argIdx-6)*8)
			argIdx++
			return v
		}
		s := formatPrintfArgs(r.Mem.ReadCString(fmtPtr), nextGP)
		buf := r.Mem.DupCString(s)
		if outPtr != 0 {
			r.Mem.Write64(outPtr, buf)
		}
		cpu.X[0] = uint64(len(s))
		return nil
	})
	// Itanium C++ ABI thread-safe static-local guard variables
	var cxaGuardMu sync.Mutex
	cxaGuardCond := sync.NewCond(&cxaGuardMu)
	cxaGuardBusy := make(map[uint64]bool)
	r.regSym("__cxa_guard_acquire", func(cpu *arm64.CPU) error {
		addr := cpu.X[0]
		if addr == 0 {
			cpu.X[0] = 0
			return nil
		}
		cxaGuardMu.Lock()
		for {
			if (r.Mem.Read8(addr) & 1) != 0 {
				cxaGuardMu.Unlock()
				cpu.X[0] = 0
				return nil
			}
			if !cxaGuardBusy[addr] {
				cxaGuardBusy[addr] = true
				cxaGuardMu.Unlock()
				cpu.X[0] = 1
				return nil
			}
			select {
			case <-r.closedCh:
				cxaGuardMu.Unlock()
				cpu.X[0] = 0
				return nil
			default:
			}
			cxaGuardCond.Wait()
		}
	})
	r.regSym("__cxa_guard_release", func(cpu *arm64.CPU) error {
		addr := cpu.X[0]
		if addr != 0 {
			cxaGuardMu.Lock()
			r.Mem.Write8(addr, 1)
			delete(cxaGuardBusy, addr)
			cxaGuardCond.Broadcast()
			cxaGuardMu.Unlock()
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("__cxa_guard_abort", func(cpu *arm64.CPU) error {
		addr := cpu.X[0]
		if addr != 0 {
			cxaGuardMu.Lock()
			delete(cxaGuardBusy, addr)
			cxaGuardCond.Broadcast()
			cxaGuardMu.Unlock()
		}
		cpu.X[0] = 0
		return nil
	})

	r.regSym("pthread_once", r.pthreadOnce)
	type pthRWState struct {
		mu     sync.RWMutex
		wrMu   sync.Mutex
		writer uint64
	}
	var rwMapMu sync.Mutex
	rwLocks := make(map[uint64]*pthRWState)
	getRW := func(addr uint64) *pthRWState {
		rwMapMu.Lock()
		rw := rwLocks[addr]
		if rw == nil {
			rw = &pthRWState{}
			rwLocks[addr] = rw
		}
		rwMapMu.Unlock()
		return rw
	}
	r.regSym("pthread_rwlock_init", func(cpu *arm64.CPU) error {
		rwMapMu.Lock()
		rwLocks[cpu.X[0]] = &pthRWState{}
		rwMapMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_rwlock_destroy", func(cpu *arm64.CPU) error {
		rwMapMu.Lock()
		delete(rwLocks, cpu.X[0])
		rwMapMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_rwlock_rdlock", func(cpu *arm64.CPU) error {
		if cpu.X[0] != 0 {
			getRW(cpu.X[0]).mu.RLock()
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_rwlock_wrlock", func(cpu *arm64.CPU) error {
		if cpu.X[0] != 0 {
			rw := getRW(cpu.X[0])
			rw.mu.Lock()
			rw.wrMu.Lock()
			rw.writer = curTid(cpu)
			rw.wrMu.Unlock()
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("pthread_rwlock_unlock", func(cpu *arm64.CPU) error {
		if cpu.X[0] != 0 {
			rw := getRW(cpu.X[0])
			tid := curTid(cpu)
			rw.wrMu.Lock()
			isWriter := rw.writer == tid
			if isWriter {
				rw.writer = 0
			}
			rw.wrMu.Unlock()
			if isWriter {
				rw.mu.Unlock()
			} else {
				rw.mu.RUnlock()
			}
		}
		cpu.X[0] = 0
		return nil
	})
	for _, m := range []string{
		"fchown", "fchmod", "chown", "chmod",
	} {
		r.regSym(m, func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	}
	// Realistic non-root Android app UID/GID (u0_a214 = 10214)
	const androidAppUID = 10214
	for _, m := range []string{"geteuid", "getuid", "getgid", "getegid"} {
		r.regSym(m, func(cpu *arm64.CPU) error { cpu.X[0] = androidAppUID; return nil })
	}
	var pwMu sync.Mutex
	cachedPasswdByUID := make(map[uint32]uint64)
	r.regSym("getpwuid", func(cpu *arm64.CPU) error {
		uid := uint32(cpu.X[0])
		pwMu.Lock()
		pw, ok := cachedPasswdByUID[uid]
		if !ok {
			uname := fmt.Sprintf("u0_a%d", uid-10000)
			dir := "/data"
			if uid == 0 {
				uname = "root"
				dir = "/"
			} else if uid == 1000 {
				uname = "system"
				dir = "/"
			} else if uid == 2000 {
				uname = "shell"
				dir = "/data/local/tmp"
			} else if uid < 10000 {
				uname = fmt.Sprintf("aid_%d", uid)
				dir = "/"
			}
			pw = r.Mem.Calloc(1, 64)
			name := r.Mem.AllocCString(uname)
			passwd := r.Mem.AllocCString("*")
			gecos := r.Mem.AllocCString("")
			dirPtr := r.Mem.AllocCString(dir)
			shell := r.Mem.AllocCString("/system/bin/sh")
			r.Mem.Write64(pw+0, name)
			r.Mem.Write64(pw+8, passwd)
			r.Mem.Write32(pw+16, uid)
			r.Mem.Write32(pw+20, uid)
			r.Mem.Write64(pw+24, gecos)
			r.Mem.Write64(pw+32, dirPtr)
			r.Mem.Write64(pw+40, shell)
			cachedPasswdByUID[uid] = pw
		}
		pwMu.Unlock()
		cpu.X[0] = pw
		return nil
	})
	r.registerPthreadCleanup()
	r.regSym("pthread_exit", func(cpu *arm64.CPU) error {
		return r.requestPthreadExit(cpu, cpu.X[0], true)
	})
	r.regSym("pthread_join", r.pthreadJoin)
	r.regSym("pthread_detach", r.pthreadDetach)
	r.regSym("pthread_create", r.pthreadCreate)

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
			res, errno := r.doFutex(cpu.X[1], int32(cpu.X[2]), uint32(cpu.X[3]), cpu.X[4])
			if errno != 0 {
				r.setErrno(cpu, errno)
				cpu.X[0] = ^uint64(0)
			} else {
				cpu.X[0] = uint64(res)
			}
		case 113: // SYS_clock_gettime
			clkID := int(cpu.X[1])
			if tp := cpu.X[2]; tp != 0 {
				switch clkID {
				case 1, 4, 6, 7:
					d := r.monoNow()
					r.Mem.Write64(tp, uint64(d/time.Second))
					r.Mem.Write64(tp+8, uint64(d%time.Second))
				default:
					now := time.Now()
					r.Mem.Write64(tp, uint64(now.Unix()))
					r.Mem.Write64(tp+8, uint64(now.Nanosecond()))
				}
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
			r.trapMu.RLock()
			acceptFn := r.traps[r.symTramp["accept4"]]
			r.trapMu.RUnlock()
			var err error
			if acceptFn != nil {
				err = acceptFn(cpu)
			} else {
				r.setErrno(cpu, errENOSYS)
				cpu.X[0] = ^uint64(0)
			}
			cpu.X[1], cpu.X[2], cpu.X[3] = s1, s2, s3
			return err
		case 291: // SYS_statx -> ENOSYS so Rust falls back to fstatat
			r.setErrno(cpu, errENOSYS)
			cpu.X[0] = ^uint64(0)
		default:
			savedX := [9]uint64{cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[3], cpu.X[4], cpu.X[5], cpu.X[6], cpu.X[7], cpu.X[8]}
			cpu.X[8] = num
			cpu.X[0] = savedX[1]
			cpu.X[1] = savedX[2]
			cpu.X[2] = savedX[3]
			cpu.X[3] = savedX[4]
			cpu.X[4] = savedX[5]
			cpu.X[5] = savedX[6]
			err := r.handleLinuxSVC(cpu, 0)
			ret := int64(cpu.X[0])
			for i := 1; i <= 8; i++ {
				cpu.X[i] = savedX[i]
			}
			if ret < 0 && ret > -4096 {
				r.setErrno(cpu, int32(-ret))
				cpu.X[0] = ^uint64(0)
			} else {
				cpu.X[0] = uint64(ret)
			}
			return err
		}
		return nil
	})

	// ---- VFS / POSIX File I/O + epoll / poll / pipes / eventfd ----
	r.initBionicFS()

	// ---- Real TCP + UDP POSIX Sockets ----
	r.initBionicNet()

	// ---- Android NDK (ALooper & AConfiguration) ----
	threadLooperAddr := func(cpu *arm64.CPU) uint64 {
		addr := r.looperAddr + cpu.ThreadID*16
		r.looperMu.Lock()
		if r.looperWake[addr] == nil {
			r.looperWake[addr] = make(chan struct{}, 1)
		}
		r.looperMu.Unlock()
		return addr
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
		if timeoutMs != 0 && r.YieldLooper != nil && r.booted.Load() {
			defer r.YieldLooper()
		}
		outFdPtr := cpu.X[1]
		outEventsPtr := cpu.X[2]
		outDataPtr := cpu.X[3]
		deadline := time.Time{}
		if timeoutMs > 0 {
			deadline = time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
		}
		for {
			ioCh := r.ioNotifyCh() // subscribe before checking readiness
			// Check watched ALooper FDs belonging to this thread's ALooper
			r.looperMu.Lock()
			wake := r.looperWake[myLooper]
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
				select {
				case <-wake:
					cpu.X[0] = ^uint64(0)
				default:
					cpu.X[0] = ^uint64(2) // ALOOPER_POLL_TIMEOUT (-3)
				}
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

			select {
			case <-wake:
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
		// Wake only the addressed looper. Several requests before its next
		// poll coalesce, like the native wake event counter.
		r.looperMu.Lock()
		select {
		case r.looperWake[cpu.X[0]] <- struct{}{}:
		default:
		}
		r.looperMu.Unlock()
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
	for _, fn := range []string{"fork", "vfork"} {
		r.regSym(fn, func(cpu *arm64.CPU) error {
			r.setErrno(cpu, errEAGAIN)
			cpu.X[0] = ^uint64(0)
			return nil
		})
	}
	for _, fn := range []string{"execvp", "execve", "execv", "waitpid"} {
		r.regSym(fn, func(cpu *arm64.CPU) error {
			r.setErrno(cpu, errENOSYS)
			cpu.X[0] = ^uint64(0)
			return nil
		})
	}
	var rand48Mu sync.Mutex
	var rand48State uint64 = 0x1234abcd330e
	stepRand48 := func() uint64 {
		rand48Mu.Lock()
		rand48State = (0x5deece66d*rand48State + 0xb) & ((1 << 48) - 1)
		v := rand48State
		rand48Mu.Unlock()
		return v
	}
	r.regSym("srand48", func(cpu *arm64.CPU) error {
		rand48Mu.Lock()
		rand48State = ((cpu.X[0] & 0xffffffff) << 16) | 0x330e
		rand48Mu.Unlock()
		return nil
	})
	r.regSym("lrand48", func(cpu *arm64.CPU) error {
		cpu.X[0] = stepRand48() >> 17
		return nil
	})
	r.regSym("mrand48", func(cpu *arm64.CPU) error {
		cpu.X[0] = uint64(int64(int32(stepRand48() >> 16)))
		return nil
	})
	r.regSym("drand48", func(cpu *arm64.CPU) error {
		f := float64(stepRand48()) / float64(uint64(1)<<48)
		cpu.V[0][0] = math.Float64bits(f)
		cpu.V[0][1] = 0
		return nil
	})
	// IEEE-754 classification functions (libm / WebKit JSC / Yoga Flexbox)
	isNaN64 := func(cpu *arm64.CPU) error {
		if math.IsNaN(math.Float64frombits(cpu.V[0][0])) {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	}
	isNaN32 := func(cpu *arm64.CPU) error {
		if math.IsNaN(float64(math.Float32frombits(uint32(cpu.V[0][0])))) {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	}
	isInf64 := func(cpu *arm64.CPU) error {
		f := math.Float64frombits(cpu.V[0][0])
		if math.IsInf(f, 1) {
			cpu.X[0] = 1
		} else if math.IsInf(f, -1) {
			cpu.X[0] = ^uint64(0)
		} else {
			cpu.X[0] = 0
		}
		return nil
	}
	isInf32 := func(cpu *arm64.CPU) error {
		f := float64(math.Float32frombits(uint32(cpu.V[0][0])))
		if math.IsInf(f, 1) {
			cpu.X[0] = 1
		} else if math.IsInf(f, -1) {
			cpu.X[0] = ^uint64(0)
		} else {
			cpu.X[0] = 0
		}
		return nil
	}
	isFin64 := func(cpu *arm64.CPU) error {
		f := math.Float64frombits(cpu.V[0][0])
		if !math.IsNaN(f) && !math.IsInf(f, 0) {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	}
	isFin32 := func(cpu *arm64.CPU) error {
		f := float64(math.Float32frombits(uint32(cpu.V[0][0])))
		if !math.IsNaN(f) && !math.IsInf(f, 0) {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	}
	isNaN128 := func(cpu *arm64.CPU) error {
		na, _, _ := classifyBinary128(cpu.V[0][0], cpu.V[0][1])
		if na {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	}
	isInf128 := func(cpu *arm64.CPU) error {
		_, infSign, _ := classifyBinary128(cpu.V[0][0], cpu.V[0][1])
		if infSign > 0 {
			cpu.X[0] = 1
		} else if infSign < 0 {
			cpu.X[0] = ^uint64(0)
		} else {
			cpu.X[0] = 0
		}
		return nil
	}
	isFin128 := func(cpu *arm64.CPU) error {
		_, _, fin := classifyBinary128(cpu.V[0][0], cpu.V[0][1])
		if fin {
			cpu.X[0] = 1
		} else {
			cpu.X[0] = 0
		}
		return nil
	}
	for _, sym := range []string{"isnan", "__isnan"} {
		r.regSym(sym, isNaN64)
	}
	for _, sym := range []string{"isnanl", "__isnanl"} {
		r.regSym(sym, isNaN128)
	}
	for _, sym := range []string{"isnanf", "__isnanf"} {
		r.regSym(sym, isNaN32)
	}
	for _, sym := range []string{"isinf", "__isinf"} {
		r.regSym(sym, isInf64)
	}
	for _, sym := range []string{"isinfl", "__isinfl"} {
		r.regSym(sym, isInf128)
	}
	for _, sym := range []string{"isinff", "__isinff"} {
		r.regSym(sym, isInf32)
	}
	for _, sym := range []string{"isfinite", "__isfinite", "finite"} {
		r.regSym(sym, isFin64)
	}
	for _, sym := range []string{"isfinitel", "__isfinitel"} {
		r.regSym(sym, isFin128)
	}
	for _, sym := range []string{"isfinitef", "__isfinitef", "finitef"} {
		r.regSym(sym, isFin32)
	}
	r.regSym("sigaltstack", func(cpu *arm64.CPU) error {
		if oldSS := cpu.X[1]; oldSS != 0 {
			r.Mem.Write64(oldSS+0, 0)
			r.Mem.Write32(oldSS+8, 2) // SS_DISABLE
			r.Mem.Write64(oldSS+16, 0)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("rtld_db_dlactivity", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("__dl_rtld_db_dlactivity", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	for _, fn := range []string{"setsid", "setpgid", "setuid", "setgid", "setgroups", "chroot"} {
		r.regSym(fn, func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	}
}

// PumpALooper runs any readable ALooper callback non-blockingly on the main CPU.
func (r *Runtime) PumpALooper() {
	if !r.Initialized() || r.isClosed() || !r.mainCPUMu.TryLock() {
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
	writeStat := func(buf uint64, p string, isDir bool, size int64) {
		if buf == 0 {
			return
		}
		if sl, ok := r.Mem.Slice(buf, 128); ok {
			clear(sl)
			var mode uint32 = 0100644
			var nlink uint32 = 1
			if isDir {
				mode = 0040755
				nlink = 2
			}
			devMaj, devMin, uid, gid, ino := r.statMetaForPath(p)
			stDev := (uint64(devMaj) << 8) | uint64(devMin)
			aSec, aNsec, _, _, mSec, mNsec, cSec, cNsec := r.statTimesForPath(p)
			binary.LittleEndian.PutUint64(sl[0:], stDev)
			binary.LittleEndian.PutUint64(sl[8:], ino)
			binary.LittleEndian.PutUint32(sl[16:], mode)
			binary.LittleEndian.PutUint32(sl[20:], nlink)
			binary.LittleEndian.PutUint32(sl[24:], uid)
			binary.LittleEndian.PutUint32(sl[28:], gid)
			binary.LittleEndian.PutUint64(sl[48:], uint64(size))
			binary.LittleEndian.PutUint32(sl[56:], 4096)
			binary.LittleEndian.PutUint64(sl[64:], uint64((size+511)/512))
			binary.LittleEndian.PutUint64(sl[72:], aSec)
			binary.LittleEndian.PutUint64(sl[80:], uint64(aNsec))
			binary.LittleEndian.PutUint64(sl[88:], mSec)
			binary.LittleEndian.PutUint64(sl[96:], uint64(mNsec))
			binary.LittleEndian.PutUint64(sl[104:], cSec)
			binary.LittleEndian.PutUint64(sl[112:], uint64(cNsec))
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
		if cpu.X[0] == 0 {
			r.setErrno(cpu, 14) // EFAULT
			cpu.X[0] = ^uint64(0)
			return nil
		}
		p := r.Mem.ReadCString(cpu.X[0])
		if p == "" {
			r.setErrno(cpu, errENOENT)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		fd := openPath(cpu, p, int(cpu.X[1]))
		cpu.X[0] = uint64(int64(fd))
		return nil
	})
	r.regSym("__open_2", func(cpu *arm64.CPU) error {
		if cpu.X[0] == 0 {
			r.setErrno(cpu, 14)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		p := r.Mem.ReadCString(cpu.X[0])
		if p == "" {
			r.setErrno(cpu, errENOENT)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		fd := openPath(cpu, p, int(cpu.X[1]))
		cpu.X[0] = uint64(int64(fd))
		return nil
	})
	r.regSym("__read_chk", func(cpu *arm64.CPU) error {
		r.trapMu.RLock()
		readFn := r.traps[r.symTramp["read"]]
		r.trapMu.RUnlock()
		if readFn == nil {
			r.setErrno(cpu, errENOSYS)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		return readFn(cpu)
	})
	r.regSym("openat", func(cpu *arm64.CPU) error {
		if cpu.X[1] == 0 {
			r.setErrno(cpu, 14)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		dirfd := int32(cpu.X[0])
		p := r.Mem.ReadCString(cpu.X[1])
		if p == "" {
			r.setErrno(cpu, errENOENT)
			cpu.X[0] = ^uint64(0)
			return nil
		}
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
		r.releaseFDLocks(fd)
		if f != nil {
			f.mu.Lock()
			f.Closed = true
			f.readGen++
			f.writeGen++
			peer := f.Peer
			sock := f.Sock
			f.mu.Unlock()
			if peer != nil {
				peer.mu.Lock()
				peer.Closed = true
				peer.readGen++
				peer.writeGen++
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
			r.trapMu.RLock()
			recvFn := r.traps[r.symTramp["recv"]]
			r.trapMu.RUnlock()
			var err error
			if recvFn != nil {
				err = recvFn(cpu)
			} else {
				r.setErrno(cpu, errENOSYS)
				cpu.X[0] = ^uint64(0)
			}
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
				ch := r.ioNotifyCh() // subscribe before checking readiness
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

				select {
				case <-ch:
				case <-r.closedCh:
					cpu.X[0] = 0
					return nil
				}
			}
		case "eventfd":
			for {
				ch := r.ioNotifyCh() // subscribe before checking readiness
				f.mu.Lock()
				if f.EvVal > 0 {
					if n >= 8 {
						r.Mem.Write64(buf, f.EvVal)
						f.EvVal = 0
						f.writeGen++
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
			scratch := uint64(0)
			if len(data) > 0 {
				scratch = r.Mem.Malloc(uint64(len(data)))
				if scratch == 0 {
					r.setErrno(cpu, errENOMEM)
					return -1
				}
				defer r.Mem.Free(scratch)
				_ = r.Mem.WriteBytes(scratch, data)
			}
			r.trapMu.RLock()
			sendFn := r.traps[r.symTramp["send"]]
			r.trapMu.RUnlock()
			s0, s1, s2, s3 := cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[3]
			cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[3] = uint64(uint32(fd)), scratch, uint64(len(data)), 0
			_ = sendFn(cpu)
			ret := int64(cpu.X[0])
			cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[3] = s0, s1, s2, s3
			return ret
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
				f.Peer.readGen++
				f.Peer.mu.Unlock()
				r.signalIO()
			}
			return int64(len(data))
		case "eventfd":
			if len(data) >= 8 {
				f.mu.Lock()
				f.EvVal += binary.LittleEndian.Uint64(data[:8])
				if f.EvVal > 0 {
					f.readGen++
				}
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
	r.regSym("readv", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		iov, iovcnt := cpu.X[1], int(int32(cpu.X[2]))
		if iovcnt < 0 || iovcnt > maxLinuxIOVCount {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		if iovcnt == 0 {
			cpu.X[0] = 0
			return nil
		}
		if iov == 0 {
			r.setErrno(cpu, errEFAULT)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		type seg struct {
			base uint64
			ln   uint64
		}
		segs := make([]seg, 0, iovcnt)
		var totalCap uint64
		for i := 0; i < iovcnt; i++ {
			base := r.Mem.Read64(iov + uint64(i)*16)
			length := r.Mem.Read64(iov + uint64(i)*16 + 8)
			if length == 0 {
				continue
			}
			if base == 0 {
				r.setErrno(cpu, errEFAULT)
				cpu.X[0] = ^uint64(0)
				return nil
			}
			remCap := uint64(maxLinuxIOVBytes) - totalCap
			if length > remCap {
				length = remCap
			}
			if length > 0 {
				segs = append(segs, seg{base: base, ln: length})
				totalCap += length
			}
			if totalCap >= maxLinuxIOVBytes {
				break
			}
		}
		if totalCap == 0 {
			cpu.X[0] = 0
			return nil
		}
		scratch := r.Mem.Malloc(totalCap)
		if scratch == 0 {
			r.setErrno(cpu, errENOMEM)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		defer r.Mem.Free(scratch)
		r.trapMu.RLock()
		readFn := r.traps[r.symTramp["read"]]
		r.trapMu.RUnlock()
		s0, s1, s2 := cpu.X[0], cpu.X[1], cpu.X[2]
		cpu.X[0], cpu.X[1], cpu.X[2] = uint64(uint32(fd)), scratch, totalCap
		_ = readFn(cpu)
		got := int64(cpu.X[0])
		cpu.X[0], cpu.X[1], cpu.X[2] = s0, s1, s2
		if got < 0 {
			cpu.X[0] = ^uint64(0)
			return nil
		}
		if got == 0 {
			cpu.X[0] = 0
			return nil
		}
		buf := r.Mem.ReadBytes(scratch, uint64(got))
		rem := buf
		for _, sg := range segs {
			if len(rem) == 0 {
				break
			}
			k := int(sg.ln)
			if k > len(rem) {
				k = len(rem)
			}
			_ = r.Mem.WriteBytes(sg.base, rem[:k])
			rem = rem[k:]
		}
		cpu.X[0] = uint64(len(buf))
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
	statfsFn := func(cpu *arm64.CPU) error {
		p := normPath(r.Mem.ReadCString(cpu.X[0]))
		if !r.statfsPathValid(p) {
			r.setErrno(cpu, errENOENT)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		r.writeAArch64Statfs(cpu.X[1], p)
		cpu.X[0] = 0
		return nil
	}
	fstatfsFn := func(cpu *arm64.CPU) error {
		f := r.getFD(int32(cpu.X[0]))
		if f == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		r.writeAArch64Statfs(cpu.X[1], f.Path)
		cpu.X[0] = 0
		return nil
	}
	r.regSym("statfs", statfsFn)
	r.regSym("statfs64", statfsFn)
	r.regSym("fstatfs", fstatfsFn)
	r.regSym("fstatfs64", fstatfsFn)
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
	r.regSym("symlink", func(cpu *arm64.CPU) error {
		target := r.Mem.ReadCString(cpu.X[0])
		linkpath := normPath(r.Mem.ReadCString(cpu.X[1]))
		if target == "" || linkpath == "" {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		r.fdMu.Lock()
		if r.symlinks == nil {
			r.symlinks = make(map[string]string)
		}
		r.symlinks[linkpath] = target
		r.fdMu.Unlock()
		cpu.X[0] = 0
		return nil
	})
	r.regSym("link", func(cpu *arm64.CPU) error {
		oldp := normPath(r.Mem.ReadCString(cpu.X[0]))
		newp := normPath(r.Mem.ReadCString(cpu.X[1]))
		if r.Env != nil && r.Env.VFS != nil {
			if data, ok := r.Env.VFS.ReadFile(oldp); ok {
				_ = r.Env.VFS.WriteFile(newp, data)
				cpu.X[0] = 0
				return nil
			}
		}
		r.setErrno(cpu, errENOENT)
		cpu.X[0] = ^uint64(0)
		return nil
	})
	r.regSym("chmod", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("fchmod", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("fsync", func(cpu *arm64.CPU) error {
		if f := r.getFD(int32(cpu.X[0])); f != nil && f.Path != "" && (f.Flags&3) != 0 && r.Env != nil && r.Env.VFS != nil {
			f.mu.Lock()
			snap := append([]byte(nil), f.Data...)
			p := f.Path
			f.mu.Unlock()
			_ = r.Env.VFS.WriteFile(p, snap)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("fdatasync", func(cpu *arm64.CPU) error {
		if f := r.getFD(int32(cpu.X[0])); f != nil && f.Path != "" && (f.Flags&3) != 0 && r.Env != nil && r.Env.VFS != nil {
			f.mu.Lock()
			snap := append([]byte(nil), f.Data...)
			p := f.Path
			f.mu.Unlock()
			_ = r.Env.VFS.WriteFile(p, snap)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("flock", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		op := int(cpu.X[1])
		f := r.getFD(fd)
		if f == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		f.mu.Lock()
		fp := f.Path
		f.mu.Unlock()
		if errno := r.ensureLocks().Flock(fd, fp, op, r.closedCh); errno != 0 {
			r.setErrno(cpu, errno)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		cpu.X[0] = 0
		return nil
	})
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
			dst = r.Mem.DupCString(p)
		} else {
			_ = r.Mem.WriteBytes(dst, append([]byte(p), 0))
		}
		cpu.X[0] = dst
		return nil
	})
	r.regSym("readlink", func(cpu *arm64.CPU) error {
		p := normPath(r.Mem.ReadCString(cpu.X[0]))
		buf, bufsiz := cpu.X[1], int(cpu.X[2])
		target, ok := r.resolveReadlink(p)
		if !ok {
			r.setErrno(cpu, errENOENT)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		if bufsiz < 0 {
			bufsiz = 0
		}
		if len(target) > bufsiz {
			target = target[:bufsiz]
		}
		_ = r.Mem.WriteBytes(buf, []byte(target))
		cpu.X[0] = uint64(len(target))
		return nil
	})
	r.regSym("readlinkat", func(cpu *arm64.CPU) error {
		p := normPath(r.Mem.ReadCString(cpu.X[1]))
		buf, bufsiz := cpu.X[2], int(cpu.X[3])
		target, ok := r.resolveReadlink(p)
		if !ok {
			r.setErrno(cpu, errENOENT)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		if bufsiz < 0 {
			bufsiz = 0
		}
		if len(target) > bufsiz {
			target = target[:bufsiz]
		}
		_ = r.Mem.WriteBytes(buf, []byte(target))
		cpu.X[0] = uint64(len(target))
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
		wf := &VFSFile{Path: "pipe:w", Kind: "pipe_w", Flags: flags, Peer: rf, writeGen: 1}
		rfd := r.allocFD(rf)
		wfd := r.allocFD(wf)
		r.Mem.Write32(fdsPtr, uint32(rfd))
		r.Mem.Write32(fdsPtr+4, uint32(wfd))
		return 0
	}
	r.regSym("pipe", func(cpu *arm64.CPU) error { cpu.X[0] = makePipe(cpu.X[0], 0); return nil })
	r.regSym("pipe2", func(cpu *arm64.CPU) error { cpu.X[0] = makePipe(cpu.X[0], int(cpu.X[1])); return nil })
	r.regSym("socketpair", func(cpu *arm64.CPU) error { cpu.X[0] = makePipe(cpu.X[3], int(cpu.X[1])); return nil })
	eventfdFn := func(cpu *arm64.CPU) error {
		rgen := uint64(0)
		if cpu.X[0] > 0 {
			rgen = 1
		}
		fd := r.allocFD(&VFSFile{Path: "eventfd", Kind: "eventfd", EvVal: cpu.X[0], Flags: int(cpu.X[1]), readGen: rgen, writeGen: 1})
		cpu.X[0] = uint64(int64(fd))
		return nil
	}
	r.regSym("eventfd", eventfdFn)
	r.regSym("eventfd2", eventfdFn)
	r.regSym("timerfd_create", func(cpu *arm64.CPU) error {
		fd := r.allocFD(&VFSFile{Path: "timerfd", Kind: "eventfd", EvVal: 0, Flags: int(cpu.X[1]), writeGen: 1})
		cpu.X[0] = uint64(int64(fd))
		return nil
	})
	r.regSym("timerfd_settime", func(cpu *arm64.CPU) error {
		fd := int32(cpu.X[0])
		newValPtr := cpu.X[2]
		oldValPtr := cpu.X[3]
		f := r.getFD(fd)
		if f == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		if oldValPtr != 0 {
			if sl, ok := r.Mem.Slice(oldValPtr, 32); ok {
				for i := range sl {
					sl[i] = 0
				}
			}
		}
		if newValPtr != 0 {
			// struct itimerspec { struct timespec it_interval (0..15); struct timespec it_value (16..31); }
			valSec := int64(r.Mem.Read64(newValPtr + 16))
			valNsec := int64(r.Mem.Read64(newValPtr + 24))
			if valSec > 0 || valNsec > 0 {
				dur := time.Duration(valSec)*time.Second + time.Duration(valNsec)*time.Nanosecond
				if (cpu.X[1] & 1) != 0 { // TFD_TIMER_ABSTIME
					dur = dur - r.monoNow()
				}
				if dur < 0 {
					dur = 0
				}
				if dur > 5*time.Second {
					dur = 5 * time.Second
				}
				if dur == 0 {
					f.mu.Lock()
					f.EvVal++
					f.readGen++
					f.mu.Unlock()
					r.signalIO()
				} else {
					time.AfterFunc(dur, func() {
						select {
						case <-r.closedCh:
							return
						default:
						}
						f.mu.Lock()
						f.EvVal++
						f.readGen++
						f.mu.Unlock()
						r.signalIO()
					})
				}
			}
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("timerfd_gettime", func(cpu *arm64.CPU) error {
		if currPtr := cpu.X[1]; currPtr != 0 {
			if sl, ok := r.Mem.Slice(currPtr, 32); ok {
				for i := range sl {
					sl[i] = 0
				}
			}
		}
		cpu.X[0] = 0
		return nil
	})
	sigprocmaskFn := func(cpu *arm64.CPU) error {
		if old := cpu.X[2]; old != 0 {
			r.Mem.Write64(old, 0)
		}
		cpu.X[0] = 0
		return nil
	}
	r.regSym("sigprocmask", sigprocmaskFn)
	r.regSym("sigprocmask64", sigprocmaskFn)
	// Android NDK ASensorManager stubs (libandroid.so)
	sensorMgrHandle := r.Mem.Malloc(64)
	sensorQueueHandle := r.Mem.Malloc(64)
	r.regSym("ASensorManager_getInstance", func(cpu *arm64.CPU) error {
		cpu.X[0] = sensorMgrHandle
		return nil
	})
	r.regSym("ASensorManager_getInstanceForPackage", func(cpu *arm64.CPU) error {
		cpu.X[0] = sensorMgrHandle
		return nil
	})
	r.regSym("ASensorManager_getDefaultSensor", func(cpu *arm64.CPU) error {
		cpu.X[0] = 0 // no physical hardware sensor attached
		return nil
	})
	r.regSym("ASensorManager_getDefaultSensorEx", func(cpu *arm64.CPU) error {
		cpu.X[0] = 0
		return nil
	})
	r.regSym("ASensorManager_getSensorList", func(cpu *arm64.CPU) error {
		if listPtr := cpu.X[1]; listPtr != 0 {
			r.Mem.Write64(listPtr, 0)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("ASensorManager_createEventQueue", func(cpu *arm64.CPU) error {
		cpu.X[0] = sensorQueueHandle
		return nil
	})
	r.regSym("ASensorManager_destroyEventQueue", func(cpu *arm64.CPU) error {
		cpu.X[0] = 0
		return nil
	})
	r.regSym("ASensorEventQueue_enableSensor", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("ASensorEventQueue_disableSensor", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("ASensorEventQueue_setEventRate", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("ASensorEventQueue_hasEvents", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("ASensorEventQueue_getEvents", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	for _, ssym := range []string{"ASensor_getFifoMaxEventCount", "ASensor_getFifoReservedEventCount", "ASensor_getReportingMode", "ASensor_isWakeUpSensor", "ASensor_isDirectChannelTypeSupported", "ASensor_getHighestDirectReportRateLevel", "ASensor_getMinDelay", "ASensor_getType"} {
		r.regSym(ssym, func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	}
	emptySensorStr := r.Mem.AllocCString("android.sensor.accelerometer")
	r.regSym("ASensor_getStringType", func(cpu *arm64.CPU) error { cpu.X[0] = emptySensorStr; return nil })
	r.regSym("ASensor_getName", func(cpu *arm64.CPU) error { cpu.X[0] = emptySensorStr; return nil })
	r.regSym("ASensor_getVendor", func(cpu *arm64.CPU) error { cpu.X[0] = emptySensorStr; return nil })
	r.regSym("sigfillset64", func(cpu *arm64.CPU) error {
		if cpu.X[0] != 0 {
			r.Mem.Write64(cpu.X[0], ^uint64(0))
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("sigemptyset64", func(cpu *arm64.CPU) error {
		if cpu.X[0] != 0 {
			r.Mem.Write64(cpu.X[0], 0)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("sigaddset64", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("sigdelset64", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("sigismember64", func(cpu *arm64.CPU) error { cpu.X[0] = 0; return nil })
	r.regSym("getpagesize", func(cpu *arm64.CPU) error {
		cpu.X[0] = 4096
		return nil
	})
	r.regSym("epoll_create", func(cpu *arm64.CPU) error {
		fd := r.allocFD(&VFSFile{Path: "epoll", Kind: "epoll", EpollMap: make(map[int32]epollEntry)})
		cpu.X[0] = uint64(int64(fd))
		return nil
	})
	r.regSym("epoll_create1", func(cpu *arm64.CPU) error {
		fd := r.allocFD(&VFSFile{Path: "epoll", Kind: "epoll", EpollMap: make(map[int32]epollEntry)})
		cpu.X[0] = uint64(int64(fd))
		return nil
	})
	r.regSym("pthread_setname_np", func(cpu *arm64.CPU) error {
		cpu.X[0] = 0
		return nil
	})
	r.regSym("setpriority", func(cpu *arm64.CPU) error {
		cpu.X[0] = 0
		return nil
	})
	r.regSym("msync", func(cpu *arm64.CPU) error {
		cpu.X[0] = 0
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
				ep.epollModSeq++
				ep.EpollMap[fd] = epollEntry{events: events, data: data, modGen: ep.epollModSeq}
			}
		case 2: // EPOLL_CTL_DEL
			delete(ep.EpollMap, fd)
		}
		ep.mu.Unlock()
		r.signalIO()
		cpu.X[0] = 0
		return nil
	})
	const (
		epIn      = 0x001
		epOut     = 0x004
		epErr     = 0x008
		epHup     = 0x010
		epRdHup   = 0x2000
		epOneShot = 0x40000000
		epET      = 0x80000000
	)
	inspectFDState := func(fd int32, want uint32) (rev uint32, rgen, wgen uint64) {
		f := r.getFD(fd)
		if f == nil {
			return 0, 0, 0
		}
		if f.Sock != nil {
			s := f.Sock
			s.mu.Lock()
			readable := false
			writable := false
			if s.sockType == sockStream {
				if s.listening {
					readable = s.sharedLn.pendingCount() > 0 || s.closed
				} else {
					readable = len(s.rxBuf) > 0 || s.eof || s.closed || s.connectErr != 0
				}
				writable = s.connected || s.connectErr != 0 || s.closed
			} else {
				readable = len(s.rxDgrams) > 0 || s.closed
				writable = !s.closed
			}
			if (want&epIn) != 0 && readable {
				rev |= epIn
			}
			if (want&epOut) != 0 && writable {
				rev |= epOut
			}
			if s.connectErr != 0 {
				rev |= epErr
				if (want & epOut) != 0 {
					rev |= epOut
				}
			}
			if s.closed || s.eof {
				rev |= epHup
				if (want & epRdHup) != 0 {
					rev |= epRdHup
				}
			}
			rgen = s.readGen
			if readable && rgen == 0 {
				rgen = 1
			}
			wgen = s.writeGen
			if writable && wgen == 0 {
				wgen = 1
			}
			s.mu.Unlock()
			return rev, rgen, wgen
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
		rgen = f.readGen
		if (rev&(epIn|epHup)) != 0 && rgen == 0 {
			rgen = 1
		}
		wgen = f.writeGen
		if (rev&epOut) != 0 && wgen == 0 {
			wgen = 1
		}
		f.mu.Unlock()
		return rev, rgen, wgen
	}
	checkFDReady := func(fd int32, want uint32) uint32 {
		rev, _, _ := inspectFDState(fd, want)
		return rev
	}
	runEpollWait := func(cpu *arm64.CPU, epfd int32, evOut uint64, maxEv int, timeoutDur time.Duration, hasTimeout bool) error {
		ep := r.getFD(epfd)
		if ep == nil || ep.Kind != "epoll" {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		if maxEv <= 0 {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		deadline := time.Time{}
		if hasTimeout && timeoutDur > 0 {
			deadline = time.Now().Add(timeoutDur)
		}
		for {
			ch := r.ioNotifyCh() // subscribe before checking readiness
			ep.mu.Lock()
			fds := make([]int32, 0, len(ep.EpollMap))
			snapshot := make(map[int32]epollEntry, len(ep.EpollMap))
			for k, v := range ep.EpollMap {
				fds = append(fds, k)
				snapshot[k] = v
			}
			ep.mu.Unlock()
			sort.Slice(fds, func(i, j int) bool { return fds[i] < fds[j] })

			type firedUpdate struct {
				fd      int32
				rgen    uint64
				wgen    uint64
				modGen  uint64
				hasRead bool
				hasWrit bool
				oneShot bool
			}
			var updates []firedUpdate
			count := 0
			for _, fd := range fds {
				if count >= maxEv {
					break
				}
				ent := snapshot[fd]
				if ent.disabled {
					continue
				}
				rawRev, rgen, wgen := inspectFDState(fd, ent.events)
				if rawRev == 0 {
					continue
				}
				rev := rawRev
				if (ent.events & epET) != 0 {
					readPart := rawRev & (epIn | epHup | epRdHup | epErr)
					writePart := rawRev & epOut
					rev = 0
					if readPart != 0 && rgen != ent.lastReadGen {
						rev |= readPart
					}
					if writePart != 0 && wgen != ent.lastWriteGen {
						rev |= writePart
					}
					if rev == 0 {
						continue
					}
				}
				off := evOut + uint64(count)*16
				r.Mem.Write32(off, rev)
				r.Mem.Write32(off+4, 0)
				r.Mem.Write64(off+8, ent.data)
				count++
				updates = append(updates, firedUpdate{
					fd:      fd,
					rgen:    rgen,
					wgen:    wgen,
					modGen:  ent.modGen,
					hasRead: (rev & (epIn | epHup | epRdHup | epErr)) != 0,
					hasWrit: (rev & epOut) != 0,
					oneShot: (ent.events & epOneShot) != 0,
				})
			}
			if len(updates) > 0 {
				ep.mu.Lock()
				for _, u := range updates {
					// Only commit generation/EPOLLONESHOT disable if no concurrent EPOLL_CTL_MOD re-armed the entry!
					if cur, ok := ep.EpollMap[u.fd]; ok && cur.modGen == u.modGen {
						if u.hasRead {
							cur.lastReadGen = u.rgen
						}
						if u.hasWrit {
							cur.lastWriteGen = u.wgen
						}
						if u.oneShot {
							cur.disabled = true
						}
						ep.EpollMap[u.fd] = cur
					}
				}
				ep.mu.Unlock()
			}
			if count > 0 || (hasTimeout && timeoutDur == 0) {
				r.cooperativeYield()
				cpu.X[0] = uint64(count)
				return nil
			}
			var tm *time.Timer
			var timerCh <-chan time.Time
			if hasTimeout {
				rem := time.Until(deadline)
				if rem <= 0 {
					r.cooperativeYield()
					cpu.X[0] = 0
					return nil
				}
				tm = time.NewTimer(rem)
				timerCh = tm.C
			}

			select {
			case <-ch:
				if tm != nil {
					tm.Stop()
				}
			case <-timerCh:
				r.cooperativeYield()
				cpu.X[0] = 0
				return nil
			case <-r.closedCh:
				if tm != nil {
					tm.Stop()
				}
				r.setErrno(cpu, errEINTR)
				cpu.X[0] = ^uint64(0)
				return nil
			}
		}
	}
	parseLinuxTimespec := func(tsPtr uint64) (time.Duration, bool) {
		sec := int64(r.Mem.Read64(tsPtr))
		nsec := int64(r.Mem.Read64(tsPtr + 8))
		if sec < 0 || nsec < 0 || nsec >= 1_000_000_000 {
			return 0, false
		}
		const maxDurSec = int64(math.MaxInt64/int64(time.Second)) - 2
		if sec >= maxDurSec {
			return time.Duration(math.MaxInt64), true
		}
		return time.Duration(sec)*time.Second + time.Duration(nsec)*time.Nanosecond, true
	}
	epollWaitMs := func(cpu *arm64.CPU) error {
		timeoutMs := int32(cpu.X[3])
		if timeoutMs < 0 {
			return runEpollWait(cpu, int32(cpu.X[0]), cpu.X[1], int(int32(cpu.X[2])), 0, false)
		}
		return runEpollWait(cpu, int32(cpu.X[0]), cpu.X[1], int(int32(cpu.X[2])), time.Duration(timeoutMs)*time.Millisecond, true)
	}
	r.regSym("epoll_wait", epollWaitMs)
	r.regSym("epoll_pwait", epollWaitMs)
	r.regSym("epoll_pwait2", func(cpu *arm64.CPU) error {
		tsPtr := cpu.X[3]
		if tsPtr == 0 {
			return runEpollWait(cpu, int32(cpu.X[0]), cpu.X[1], int(int32(cpu.X[2])), 0, false)
		}
		dur, ok := parseLinuxTimespec(tsPtr)
		if !ok {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		return runEpollWait(cpu, int32(cpu.X[0]), cpu.X[1], int(int32(cpu.X[2])), dur, true)
	})
	runPoll := func(cpu *arm64.CPU, fdsPtr uint64, nfds int, timeoutDur time.Duration, hasTimeout bool) error {
		if nfds < 0 || nfds > 65536 {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		deadline := time.Time{}
		if hasTimeout && timeoutDur > 0 {
			deadline = time.Now().Add(timeoutDur)
		}
		for {
			ch := r.ioNotifyCh() // subscribe before checking readiness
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
			if ready > 0 || (hasTimeout && timeoutDur == 0) {
				r.cooperativeYield()
				cpu.X[0] = uint64(ready)
				return nil
			}
			var tm *time.Timer
			var timerCh <-chan time.Time
			if hasTimeout {
				rem := time.Until(deadline)
				if rem <= 0 {
					r.cooperativeYield()
					cpu.X[0] = 0
					return nil
				}
				tm = time.NewTimer(rem)
				timerCh = tm.C
			}

			select {
			case <-ch:
				if tm != nil {
					tm.Stop()
				}
			case <-timerCh:
				r.cooperativeYield()
				cpu.X[0] = 0
				return nil
			case <-r.closedCh:
				if tm != nil {
					tm.Stop()
				}
				r.setErrno(cpu, errEINTR)
				cpu.X[0] = ^uint64(0)
				return nil
			}
		}
	}
	r.regSym("poll", func(cpu *arm64.CPU) error {
		timeoutMs := int32(cpu.X[2])
		if timeoutMs < 0 {
			return runPoll(cpu, cpu.X[0], int(int32(cpu.X[1])), 0, false)
		}
		return runPoll(cpu, cpu.X[0], int(int32(cpu.X[1])), time.Duration(timeoutMs)*time.Millisecond, true)
	})
	r.regSym("ppoll", func(cpu *arm64.CPU) error {
		tsPtr := cpu.X[2]
		if tsPtr == 0 {
			return runPoll(cpu, cpu.X[0], int(int32(cpu.X[1])), 0, false)
		}
		dur, ok := parseLinuxTimespec(tsPtr)
		if !ok {
			r.setErrno(cpu, errEINVAL)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		return runPoll(cpu, cpu.X[0], int(int32(cpu.X[1])), dur, true)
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
		case 5, 6, 7, 36, 37, 38: // F_GETLK, F_SETLK, F_SETLKW, F_OFD_*
			if errno := r.doFcntlLock(fd, f, int32(cmd), cpu.X[2]); errno != 0 {
				r.setErrno(cpu, errno)
				cpu.X[0] = ^uint64(0)
				return nil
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
	r.regLeaf("strcspn", func(cpu *arm64.CPU) error {
		s := r.Mem.ReadCString(cpu.X[0])
		rej := r.Mem.ReadCString(cpu.X[1])
		idx := strings.IndexAny(s, rej)
		if idx < 0 {
			idx = len(s)
		}
		cpu.X[0] = uint64(idx)
		return nil
	})
	r.regLeaf("strspn", func(cpu *arm64.CPU) error {
		s := r.Mem.ReadCString(cpu.X[0])
		acc := r.Mem.ReadCString(cpu.X[1])
		n := 0
		for n < len(s) && strings.IndexByte(acc, s[n]) >= 0 {
			n++
		}
		cpu.X[0] = uint64(n)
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
					if err != nil {
						return err
					}
					if int32(res) <= 0 {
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
		} else if req == 0x541b && argPtr != 0 { // FIONREAD
			avail := uint32(0)
			if f := r.getFD(fd); f != nil {
				if f.Sock != nil {
					f.Sock.mu.Lock()
					if f.Sock.sockType == sockDgram && len(f.Sock.rxDgrams) > 0 {
						avail = uint32(len(f.Sock.rxDgrams[0].Data))
					} else {
						avail = uint32(len(f.Sock.rxBuf))
					}
					f.Sock.mu.Unlock()
				} else {
					f.mu.Lock()
					avail = uint32(len(f.Buf))
					f.mu.Unlock()
				}
			}
			r.Mem.Write32(argPtr, avail)
		}
		cpu.X[0] = 0
		return nil
	})
	dupFn := func(cpu *arm64.CPU) error {
		oldfd, newfd := int32(cpu.X[0]), int32(cpu.X[1])
		r.fdMu.Lock()
		f, ok := r.fds[oldfd]
		if ok {
			r.fds[newfd] = f
		}
		r.fdMu.Unlock()
		if !ok {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		cpu.X[0] = uint64(int64(newfd))
		return nil
	}
	r.regSym("dup2", dupFn)
	r.regSym("dup3", dupFn)
	r.regSym("dup", func(cpu *arm64.CPU) error {
		oldfd := int32(cpu.X[0])
		f := r.getFD(oldfd)
		if f == nil {
			r.setErrno(cpu, errEBADF)
			cpu.X[0] = ^uint64(0)
			return nil
		}
		newfd := r.allocFD(f)
		cpu.X[0] = uint64(int64(newfd))
		return nil
	})
	r.regSym("mkdirat", func(cpu *arm64.CPU) error {
		p := r.Mem.ReadCString(cpu.X[1])
		if r.Env != nil && r.Env.VFS != nil && p != "" {
			r.Env.VFS.MkdirAll(p)
		}
		cpu.X[0] = 0
		return nil
	})
	r.regSym("rewinddir", func(cpu *arm64.CPU) error {
		if dirPtr := cpu.X[0]; dirPtr != 0 {
			r.Mem.Write64(dirPtr+8, 0)
		}
		return nil
	})
}


// float64ToBinary128 converts a float64 into AArch64 LP64 IEEE-754 binary128 (Q0 low/high 64-bit words).
func float64ToBinary128(f float64) (lo, hi uint64) {
	bits := math.Float64bits(f)
	sign := (bits >> 63) << 63
	exp11 := (bits >> 52) & 0x7ff
	frac52 := bits & ((1 << 52) - 1)
	switch exp11 {
	case 0x7ff:
		if frac52 != 0 {
			return 0, sign | (uint64(0x7fff) << 48) | (uint64(1) << 47)
		}
		return 0, sign | (uint64(0x7fff) << 48)
	case 0:
		if frac52 == 0 {
			return 0, sign
		}
		exp := int64(1 - 1023 + 16383)
		for (frac52 & (1 << 52)) == 0 {
			frac52 <<= 1
			exp--
		}
		frac52 &^= (1 << 52)
		hi = sign | (uint64(exp) << 48) | (frac52 >> 4)
		lo = (frac52 & 0xf) << 60
		return lo, hi
	default:
		exp15 := uint64(int64(exp11) - 1023 + 16383)
		hi = sign | (exp15 << 48) | (frac52 >> 4)
		lo = (frac52 & 0xf) << 60
		return lo, hi
	}
}

func classifyBinary128(lo, hi uint64) (isNaN bool, infSign int, isFinite bool) {
	exp15 := (hi >> 48) & 0x7fff
	fracHi := hi & 0x0000ffffffffffff
	if exp15 != 0x7fff {
		return false, 0, true
	}
	if fracHi != 0 || lo != 0 {
		return true, 0, false
	}
	if (hi >> 63) == 0 {
		return false, 1, false
	}
	return false, -1, false
}
