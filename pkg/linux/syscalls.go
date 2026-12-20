package linux

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/felix021/wasmany/pkg/cpu/x86"
)

const (
	linuxENOENT = 2
	linuxEBADF  = 9
	linuxEAGAIN = 11
	linuxENOMEM = 12
	linuxEACCES = 13
	linuxEEXIST = 17
	linuxENOTDIR = 20
	linuxEISDIR = 21
	linuxEINVAL = 22
	linuxENOTTY = 25
	linuxENOSYS = 38
)

func negErrno(e int64) uint64 {
	return uint64(-e)
}
func negErrno32(e int32) uint64 {
	v := -e
	return uint64(uint32(v))
}

func (r *Runtime) handleSyscall(c *x86.CPU, kind x86.SyscallKind) error {
	var nr uint64
	var a0, a1, a2, a3, a4, a5 uint64
	is32 := !r.Mode64 || kind == x86.SyscallInt80 || kind == x86.SyscallSysenter
	if !is32 {
		nr = c.Reg[x86.RAX]
		a0 = c.Reg[x86.RDI]
		a1 = c.Reg[x86.RSI]
		a2 = c.Reg[x86.RDX]
		a3 = c.Reg[x86.R10]
		a4 = c.Reg[x86.R8]
		a5 = c.Reg[x86.R9]
		ret, exitErr := r.sysAMD64(nr, a0, a1, a2, a3, a4, a5)
		c.Reg[x86.RAX] = ret
		return exitErr
	}
	nr = c.Reg[x86.RAX] & 0xffffffff
	a0 = c.Reg[x86.RBX] & 0xffffffff
	a1 = c.Reg[x86.RCX] & 0xffffffff
	a2 = c.Reg[x86.RDX] & 0xffffffff
	a3 = c.Reg[x86.RSI] & 0xffffffff
	a4 = c.Reg[x86.RDI] & 0xffffffff
	a5 = c.Reg[x86.RBP] & 0xffffffff
	ret, exitErr := r.sysI386(nr, a0, a1, a2, a3, a4, a5)
	c.SetReg(x86.RAX, 32, false, ret)
	return exitErr
}

// Map i386 syscall numbers onto unified POSIX handlers
func (r *Runtime) sysI386(nr, a0, a1, a2, a3, a4, a5 uint64) (uint64, error) {
	switch nr {
	case 1, 252: // exit, exit_group
		r.CPU.ExitCode = int(int32(a0))
		return 0, x86.ErrProcessExited
	case 3: // read
		return r.posixRead(int(int32(a0)), a1, a2), nil
	case 4: // write
		return r.posixWrite(int(int32(a0)), a1, a2), nil
	case 5: // open
		return r.posixOpen(r.Mem.ReadCString(a0), int(a1)), nil
	case 6: // close
		return r.posixClose(int(int32(a0))), nil
	case 10: // unlink
		return r.posixUnlink(r.Mem.ReadCString(a0)), nil
	case 12: // chdir
		return r.posixChdir(r.Mem.ReadCString(a0)), nil
	case 13: // time
		now := uint64(time.Now().Unix())
		if a0 != 0 {
			r.Mem.Write32(a0, uint32(now))
		}
		return now, nil
	case 19: // lseek
		return r.posixLseek(int(int32(a0)), int64(int32(a1)), int(a2)), nil
	case 20, 224: // getpid, gettid
		return 1000, nil
	case 24, 47, 49, 50, 199, 200, 201, 202: // getuid/gid/euid/egid (16/32)
		return 0, nil
	case 33: // access
		return r.posixAccess(r.Mem.ReadCString(a0)), nil
	case 38: // rename
		return r.posixRename(r.Mem.ReadCString(a0), r.Mem.ReadCString(a1)), nil
	case 39: // mkdir
		p := r.resolvePath(r.Mem.ReadCString(a0))
		r.mu.Lock()
		r.mkdirAllLocked(p)
		r.mu.Unlock()
		return 0, nil
	case 41: // dup
		return r.posixDup(int(int32(a0)), -1), nil
	case 42, 331: // pipe / pipe2
		return r.posixPipe(a0), nil
	case 45: // brk
		return r.posixBrk(a0), nil
	case 54: // ioctl
		return r.posixIoctl(int(int32(a0)), a1, a2), nil
	case 63: // dup2
		return r.posixDup(int(int32(a0)), int(int32(a1))), nil
	case 64: // getppid
		return 1, nil
	case 78: // gettimeofday
		now := time.Now()
		if a0 != 0 {
			r.Mem.Write32(a0, uint32(now.Unix()))
			r.Mem.Write32(a0+4, uint32(now.Nanosecond()/1000))
		}
		return 0, nil
	case 85: // readlink
		return r.posixReadlink(r.Mem.ReadCString(a0), a1, a2), nil
	case 90: // old_mmap (struct mmap_arg_struct*)
		addr := uint64(r.Mem.Read32(a0))
		length := uint64(r.Mem.Read32(a0 + 4))
		prot := int(r.Mem.Read32(a0 + 8))
		flags := int(r.Mem.Read32(a0 + 12))
		fd := int(int32(r.Mem.Read32(a0 + 16)))
		off := uint64(r.Mem.Read32(a0 + 20))
		return r.posixMmap(addr, length, prot, flags, fd, off), nil
	case 91: // munmap
		r.Mem.Unmap(a0)
		return 0, nil
	case 122: // uname
		return r.posixUname(a0), nil
	case 125: // mprotect
		r.Mem.SetWritable(a0, a1)
		return 0, nil
	case 140: // _llseek (fd, offHi, offLo, resultPtr, whence)
		off := (int64(a1) << 32) | int64(a2)
		res := int64(r.posixLseek(int(int32(a0)), off, int(a4)))
		if res < 0 {
			return uint64(uint32(res)), nil
		}
		if a3 != 0 {
			r.Mem.Write64(a3, uint64(res))
		}
		return 0, nil
	case 145: // readv
		return r.posixReadv32(int(int32(a0)), a1, int(a2)), nil
	case 146: // writev
		return r.posixWritev32(int(int32(a0)), a1, int(a2)), nil
	case 162, 267: // nanosleep / clock_nanosleep
		time.Sleep(time.Millisecond)
		return 0, nil
	case 174, 175, 186: // rt_sigaction, rt_sigprocmask, sigaltstack
		return 0, nil
	case 183: // getcwd
		return r.posixGetcwd(a0, a1), nil
	case 192: // mmap2 (offset in 4096-byte pages)
		return r.posixMmap(a0, a1, int(a2), int(a3), int(int32(a4)), a5*4096), nil
	case 195, 196: // stat64, lstat64
		return r.posixStat32_64(r.Mem.ReadCString(a0), a1), nil
	case 197: // fstat64
		return r.posixFstat32_64(int(int32(a0)), a1), nil
	case 220: // getdents64
		return r.posixGetdents64(int(int32(a0)), a1, a2), nil
	case 221, 55: // fcntl64, fcntl
		return r.posixFcntl(int(int32(a0)), int(a1), a2), nil
	case 240, 422: // futex / futex_time64
		return 0, nil
	case 243: // set_thread_area (struct user_desc* u_info)
		if a0 != 0 {
			entryNum := int32(r.Mem.Read32(a0))
			baseAddr := uint64(r.Mem.Read32(a0 + 4))
			if entryNum == -1 {
				r.Mem.Write32(a0, 6) // GDT TLS entry 6 -> selector (6<<3)|3 = 0x33
			}
			r.CPU.GSBase = baseAddr
		}
		return 0, nil
	case 258, 311: // set_tid_address, set_robust_list
		return 1000, nil
	case 265: // clock_gettime (32-bit timespec)
		now := time.Now()
		if a1 != 0 {
			r.Mem.Write32(a1, uint32(now.Unix()))
			r.Mem.Write32(a1+4, uint32(now.Nanosecond()))
		}
		return 0, nil
	case 403: // clock_gettime64
		now := time.Now()
		if a1 != 0 {
			r.Mem.Write64(a1, uint64(now.Unix()))
			r.Mem.Write64(a1+8, uint64(now.Nanosecond()))
		}
		return 0, nil
	case 295: // openat
		return r.posixOpen(r.Mem.ReadCString(a1), int(a2)), nil
	case 300: // fstatat64
		return r.posixStat32_64(r.Mem.ReadCString(a1), a2), nil
	case 340, 76, 191: // prlimit64 / getrlimit / ugetrlimit
		return 0, nil
	case 355: // getrandom
		return r.posixGetrandom(a0, a1), nil
	case 102: // socketcall(call, args)
		return r.posixSocketcall32(int(a0), a1), nil
	case 168: // poll
		return r.posixPoll(a0, int(a1), int(int32(a2))), nil
	case 359: // socket
		return r.posixSocket(int(int32(a0)), int(int32(a1)), int(int32(a2))), nil
	case 361: // bind
		return r.posixBind(int(int32(a0)), a1, uint32(a2)), nil
	case 362: // connect
		return r.posixConnect(int(int32(a0)), a1, uint32(a2)), nil
	case 363: // listen
		return r.posixListen(int(int32(a0))), nil
	case 364: // accept4
		return r.posixAccept(int(int32(a0)), a1, a2, int(a3)), nil
	case 365: // getsockopt
		return r.posixGetsockopt(int(int32(a0)), int(int32(a1)), int(int32(a2)), a3, a4), nil
	case 366: // setsockopt
		return 0, nil
	case 367: // getsockname
		return r.posixGetsockname(int(int32(a0)), a1, a2, false), nil
	case 368: // getpeername
		return r.posixGetsockname(int(int32(a0)), a1, a2, true), nil
	case 369: // sendto
		return r.posixSendto(int(int32(a0)), a1, a2, a4, uint32(a5)), nil
	case 371: // recvfrom
		return r.posixRecvfrom(int(int32(a0)), a1, a2, a4, a5), nil
	case 373: // shutdown
		if _, sk := r.getSocket(int(int32(a0))); sk != nil {
			sk.Close()
			return 0, nil
		}
		return negErrno32(linuxEBADF), nil
	case 384: // arch_prctl
		return r.posixArchPrctl(a0, a1), nil
	}
	return negErrno32(linuxENOSYS), nil
}

func (r *Runtime) sysAMD64(nr, a0, a1, a2, a3, a4, a5 uint64) (uint64, error) {
	switch nr {
	case 0: // read
		return r.posixRead(int(int32(a0)), a1, a2), nil
	case 1: // write
		return r.posixWrite(int(int32(a0)), a1, a2), nil
	case 2: // open
		return r.posixOpen(r.Mem.ReadCString(a0), int(a1)), nil
	case 3: // close
		return r.posixClose(int(int32(a0))), nil
	case 4, 6: // stat, lstat
		return r.posixStat64(r.Mem.ReadCString(a0), a1), nil
	case 5: // fstat
		return r.posixFstat64(int(int32(a0)), a1), nil
	case 7, 271: // poll, ppoll
		return r.posixPoll(a0, int(a1), int(int32(a2))), nil
	case 8: // lseek
		return r.posixLseek(int(int32(a0)), int64(a1), int(a2)), nil
	case 9: // mmap
		return r.posixMmap(a0, a1, int(a2), int(a3), int(int32(a4)), a5), nil
	case 10: // mprotect
		r.Mem.SetWritable(a0, a1)
		return 0, nil
	case 11: // munmap
		r.Mem.Unmap(a0)
		return 0, nil
	case 12: // brk
		return r.posixBrk(a0), nil
	case 13, 14, 131: // rt_sigaction, rt_sigprocmask, sigaltstack
		return 0, nil
	case 16: // ioctl
		return r.posixIoctl(int(int32(a0)), a1, a2), nil
	case 17: // pread64
		return r.posixPread(int(int32(a0)), a1, a2, int64(a3)), nil
	case 18: // pwrite64
		return r.posixPwrite(int(int32(a0)), a1, a2, int64(a3)), nil
	case 19: // readv
		return r.posixReadv64(int(int32(a0)), a1, int(a2)), nil
	case 20: // writev
		return r.posixWritev64(int(int32(a0)), a1, int(a2)), nil
	case 21: // access
		return r.posixAccess(r.Mem.ReadCString(a0)), nil
	case 22, 293: // pipe, pipe2
		return r.posixPipe(a0), nil
	case 24: // sched_yield
		time.Sleep(time.Millisecond)
		return 0, nil
	case 25: // mremap
		nptr := r.posixMmap(0, a2, 3, 0x22, -1, 0)
		if old := r.Mem.ReadBytes(a0, min(a1, a2)); len(old) > 0 {
			r.Mem.WriteBytes(nptr, old)
		}
		return nptr, nil
	case 28: // madvise
		return 0, nil
	case 32: // dup
		return r.posixDup(int(int32(a0)), -1), nil
	case 33, 292: // dup2, dup3
		return r.posixDup(int(int32(a0)), int(int32(a1))), nil
	case 35, 230: // nanosleep, clock_nanosleep
		time.Sleep(time.Millisecond)
		return 0, nil
	case 39, 186: // getpid, gettid
		return 1000, nil
	case 41: // socket
		return r.posixSocket(int(int32(a0)), int(int32(a1)), int(int32(a2))), nil
	case 42: // connect
		return r.posixConnect(int(int32(a0)), a1, uint32(a2)), nil
	case 43: // accept
		return r.posixAccept(int(int32(a0)), a1, a2, 0), nil
	case 288: // accept4
		return r.posixAccept(int(int32(a0)), a1, a2, int(a3)), nil
	case 44: // sendto
		return r.posixSendto(int(int32(a0)), a1, a2, a4, uint32(a5)), nil
	case 45: // recvfrom
		return r.posixRecvfrom(int(int32(a0)), a1, a2, a4, a5), nil
	case 48: // shutdown
		if _, sk := r.getSocket(int(int32(a0))); sk != nil {
			sk.Close()
			return 0, nil
		}
		return negErrno(linuxEBADF), nil
	case 49: // bind
		return r.posixBind(int(int32(a0)), a1, uint32(a2)), nil
	case 50: // listen
		return r.posixListen(int(int32(a0))), nil
	case 51: // getsockname
		return r.posixGetsockname(int(int32(a0)), a1, a2, false), nil
	case 52: // getpeername
		return r.posixGetsockname(int(int32(a0)), a1, a2, true), nil
	case 54: // setsockopt
		return 0, nil
	case 55: // getsockopt
		return r.posixGetsockopt(int(int32(a0)), int(int32(a1)), int(int32(a2)), a3, a4), nil
	case 60, 231: // exit, exit_group
		r.CPU.ExitCode = int(int32(a0))
		return 0, x86.ErrProcessExited
	case 63: // uname
		return r.posixUname(a0), nil
	case 72: // fcntl
		return r.posixFcntl(int(int32(a0)), int(a1), a2), nil
	case 74, 75: // fsync, fdatasync
		return 0, nil
	case 79: // getcwd
		return r.posixGetcwd(a0, a1), nil
	case 80: // chdir
		return r.posixChdir(r.Mem.ReadCString(a0)), nil
	case 82: // rename
		return r.posixRename(r.Mem.ReadCString(a0), r.Mem.ReadCString(a1)), nil
	case 83: // mkdir
		p := r.resolvePath(r.Mem.ReadCString(a0))
		r.mu.Lock()
		r.mkdirAllLocked(p)
		r.mu.Unlock()
		return 0, nil
	case 84, 87: // rmdir, unlink
		return r.posixUnlink(r.Mem.ReadCString(a0)), nil
	case 89: // readlink
		return r.posixReadlink(r.Mem.ReadCString(a0), a1, a2), nil
	case 90, 91, 92, 93, 95: // chmod/fchmod/chown/fchown/umask
		return 0, nil
	case 96: // gettimeofday
		now := time.Now()
		if a0 != 0 {
			r.Mem.Write64(a0, uint64(now.Unix()))
			r.Mem.Write64(a0+8, uint64(now.Nanosecond()/1000))
		}
		return 0, nil
	case 97, 302: // getrlimit, prlimit64
		var rlimPtr uint64
		if nr == 97 {
			rlimPtr = a1
		} else {
			rlimPtr = a3
		}
		if rlimPtr != 0 {
			r.Mem.Write64(rlimPtr, 8*1024*1024)
			r.Mem.Write64(rlimPtr+8, 16*1024*1024)
		}
		return 0, nil
	case 99: // sysinfo
		if a0 != 0 {
			r.Mem.Write64(a0, 3600)             // uptime
			r.Mem.Write64(a0+32, 1024*1024*1024) // totalram
			r.Mem.Write64(a0+40, 768*1024*1024)  // freeram
			r.Mem.Write32(a0+104, 1)             // mem_unit
		}
		return 0, nil
	case 102, 104, 107, 108, 110: // getuid, getgid, geteuid, getegid, getppid
		if nr == 110 {
			return 1, nil
		}
		return 0, nil
	case 158: // arch_prctl
		return r.posixArchPrctl(a0, a1), nil
	case 201: // time
		now := uint64(time.Now().Unix())
		if a0 != 0 {
			r.Mem.Write64(a0, now)
		}
		return now, nil
	case 202: // futex
		return 0, nil
	case 204: // sched_getaffinity
		if a2 != 0 && a1 >= 8 {
			r.Mem.Write64(a2, 0x3) // 2 CPUs online
			return 8, nil
		}
		return negErrno(linuxEINVAL), nil
	case 217: // getdents64
		return r.posixGetdents64(int(int32(a0)), a1, a2), nil
	case 218, 273, 334: // set_tid_address, set_robust_list, rseq
		if nr == 218 {
			return 1000, nil
		}
		return 0, nil
	case 228: // clock_gettime
		now := time.Now()
		if a1 != 0 {
			r.Mem.Write64(a1, uint64(now.Unix()))
			r.Mem.Write64(a1+8, uint64(now.Nanosecond()))
		}
		return 0, nil
	case 229: // clock_getres
		if a1 != 0 {
			r.Mem.Write64(a1, 0)
			r.Mem.Write64(a1+8, 1)
		}
		return 0, nil
	case 257: // openat
		return r.posixOpen(r.Mem.ReadCString(a1), int(a2)), nil
	case 258: // mkdirat
		p := r.resolvePath(r.Mem.ReadCString(a1))
		r.mu.Lock()
		r.mkdirAllLocked(p)
		r.mu.Unlock()
		return 0, nil
	case 262: // newfstatat
		p := r.Mem.ReadCString(a1)
		if (a3&0x1000) != 0 && p == "" { // AT_EMPTY_PATH
			return r.posixFstat64(int(int32(a0)), a2), nil
		}
		return r.posixStat64(p, a2), nil
	case 263: // unlinkat
		return r.posixUnlink(r.Mem.ReadCString(a1)), nil
	case 264, 316: // renameat, renameat2
		return r.posixRename(r.Mem.ReadCString(a1), r.Mem.ReadCString(a3)), nil
	case 267: // readlinkat
		return r.posixReadlink(r.Mem.ReadCString(a1), a2, a3), nil
	case 269, 439: // faccessat, faccessat2
		return r.posixAccess(r.Mem.ReadCString(a1)), nil
	case 284, 290: // eventfd, eventfd2
		r.mu.Lock()
		fd := r.nextFD
		r.nextFD++
		r.fds[fd] = &openFD{kind: fdEvent}
		r.mu.Unlock()
		return uint64(fd), nil
	case 291: // epoll_create1
		r.mu.Lock()
		fd := r.nextFD
		r.nextFD++
		r.fds[fd] = &openFD{kind: fdEvent}
		r.mu.Unlock()
		return uint64(fd), nil
	case 233, 232, 281: // epoll_ctl, epoll_wait, epoll_pwait
		return 0, nil
	case 318: // getrandom
		return r.posixGetrandom(a0, a1), nil
	case 332: // statx
		return r.posixStatx(int(int32(a0)), r.Mem.ReadCString(a1), int(a2), a4), nil
	}
	return negErrno(linuxENOSYS), nil
}

func (r *Runtime) posixBrk(addr uint64) uint64 {
	if addr >= r.brkBase && addr < r.brkBase+16*1024*1024 {
		r.brkCur = addr
	}
	return r.brkCur
}

func (r *Runtime) posixMmap(addr, length uint64, prot, flags, fd int, offset uint64) uint64 {
	if length == 0 {
		return negErrno(linuxEINVAL)
	}
	pageLen := (length + 0xfff) &^ 0xfff
	r.mu.Lock()
	ofd := r.fds[fd]
	if ofd != nil && ofd.kind == fdDevFB0 {
		if r.fbAddr == 0 {
			fbSize := (uint64(r.FBWidth)*uint64(r.FBHeight)*4 + 0xfff) &^ 0xfff
			r.fbAddr = r.mmapCur
			r.mmapCur += fbSize + 0x1000
			r.Mem.Map(r.fbAddr, make([]byte, fbSize), "/dev/fb0")
		}
		r.fbDirty = true
		fb := r.fbAddr
		r.mu.Unlock()
		return fb
	}
	var target uint64
	if (flags&0x10) != 0 && addr != 0 { // MAP_FIXED
		target = addr &^ 0xfff
	} else {
		target = r.mmapCur
		r.mmapCur += pageLen + 0x1000
	}
	buf := make([]byte, pageLen)
	if fd >= 0 && ofd != nil && ofd.kind == fdFile {
		if fdata, ok := r.Files[ofd.path]; ok && offset < uint64(len(fdata)) {
			copy(buf, fdata[offset:])
		}
	}
	r.mu.Unlock()
	r.Mem.Map(target, buf, "mmap-fixed")
	_ = prot
	return target
}

func (r *Runtime) posixArchPrctl(code, addr uint64) uint64 {
	switch code {
	case 0x1001: // ARCH_SET_GS
		r.CPU.GSBase = addr
		return 0
	case 0x1002: // ARCH_SET_FS
		r.CPU.FSBase = addr
		return 0
	case 0x1003: // ARCH_GET_FS
		r.Mem.Write64(addr, r.CPU.FSBase)
		return 0
	case 0x1004: // ARCH_GET_GS
		r.Mem.Write64(addr, r.CPU.GSBase)
		return 0
	}
	return negErrno(linuxEINVAL)
}

func (r *Runtime) posixOpen(rawPath string, flags int) uint64 {
	p := r.resolvePath(rawPath)
	r.mu.Lock()
	defer r.mu.Unlock()

	var kind fdKind = fdFile
	switch p {
	case "/dev/null":
		kind = fdDevNull
	case "/dev/zero":
		kind = fdDevZero
	case "/dev/urandom", "/dev/random":
		kind = fdDevRandom
	case "/dev/tty", "/dev/stdout":
		kind = fdStdout
	case "/dev/stderr":
		kind = fdStderr
	case "/dev/stdin":
		kind = fdStdin
	case "/dev/fb0":
		kind = fdDevFB0
	default:
		if r.Dirs[p] {
			kind = fdDir
		} else if _, exists := r.Files[p]; !exists {
			if (flags & 0100) != 0 { // O_CREAT = 0100 (0x40)
				r.mkdirAllLocked(path.Dir(p))
				r.Files[p] = []byte{}
			} else {
				return negErrno(linuxENOENT)
			}
		} else if (flags & 01000) != 0 { // O_TRUNC = 01000 (0x200)
			r.Files[p] = []byte{}
		}
	}

	fd := r.nextFD
	r.nextFD++
	var pos int64
	if kind == fdFile && (flags&02000) != 0 { // O_APPEND = 02000 (0x400)
		pos = int64(len(r.Files[p]))
	}
	r.fds[fd] = &openFD{kind: kind, path: p, pos: pos, flags: flags}
	return uint64(fd)
}

func (r *Runtime) posixClose(fd int) uint64 {
	r.mu.Lock()
	ofd, ok := r.fds[fd]
	if !ok {
		r.mu.Unlock()
		return r.sysErr(linuxEBADF)
	}
	if fd >= 3 {
		delete(r.fds, fd)
	}
	r.mu.Unlock()
	if ofd != nil && ofd.sock != nil {
		ofd.sock.Close()
	}
	return 0
}

func (r *Runtime) posixDup(oldFD, newFD int) uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	src, ok := r.fds[oldFD]
	if !ok {
		return negErrno(linuxEBADF)
	}
	if newFD < 0 {
		newFD = r.nextFD
		r.nextFD++
	}
	cp := *src
	r.fds[newFD] = &cp
	return uint64(newFD)
}

func (r *Runtime) posixPipe(fdsPtr uint64) uint64 {
	r.mu.Lock()
	buf := &bytes.Buffer{}
	rfd := r.nextFD
	wfd := r.nextFD + 1
	r.nextFD += 2
	r.fds[rfd] = &openFD{kind: fdPipeR, pipeBuf: buf}
	r.fds[wfd] = &openFD{kind: fdPipeW, pipeBuf: buf}
	r.mu.Unlock()
	r.Mem.Write32(fdsPtr, uint32(rfd))
	r.Mem.Write32(fdsPtr+4, uint32(wfd))
	return 0
}

func (r *Runtime) posixRead(fd int, bufAddr, count uint64) uint64 {
	if count == 0 {
		return 0
	}
	r.mu.Lock()
	ofd, ok := r.fds[fd]
	if !ok {
		r.mu.Unlock()
		return negErrno(linuxEBADF)
	}
	var chunk []byte
	switch ofd.kind {
	case fdStdin:
		if r.stdinBuf.Len() == 0 {
			r.mu.Unlock()
			return 0
		}
		chunk = make([]byte, min(int(count), r.stdinBuf.Len()))
		n, _ := r.stdinBuf.Read(chunk)
		chunk = chunk[:n]
	case fdDevNull:
		r.mu.Unlock()
		return 0
	case fdDevZero:
		chunk = make([]byte, min(int(count), 65536))
	case fdDevRandom:
		chunk = make([]byte, min(int(count), 65536))
		_, _ = rand.Read(chunk)
	case fdPipeR:
		if ofd.pipeBuf == nil || ofd.pipeBuf.Len() == 0 {
			r.mu.Unlock()
			return 0
		}
		chunk = make([]byte, min(int(count), ofd.pipeBuf.Len()))
		n, _ := ofd.pipeBuf.Read(chunk)
		chunk = chunk[:n]
	case fdFile:
		fdata := r.Files[ofd.path]
		if ofd.pos >= int64(len(fdata)) {
			r.mu.Unlock()
			return 0
		}
		end := ofd.pos + int64(count)
		if end > int64(len(fdata)) {
			end = int64(len(fdata))
		}
		chunk = make([]byte, end-ofd.pos)
		copy(chunk, fdata[ofd.pos:end])
		ofd.pos = end
	case fdSocket:
		sk := ofd.sock
		r.mu.Unlock()
		if sk == nil {
			return r.sysErr(linuxEBADF)
		}
		return r.socketRecvBytes(ofd, sk, bufAddr, count, 0, 0)
	case fdDir:
		r.mu.Unlock()
		return negErrno(linuxEISDIR)
	}
	r.mu.Unlock()
	if len(chunk) > 0 {
		r.Mem.WriteBytes(bufAddr, chunk)
	}
	return uint64(len(chunk))
}

func (r *Runtime) posixPread(fd int, bufAddr, count uint64, off int64) uint64 {
	r.mu.Lock()
	ofd, ok := r.fds[fd]
	if !ok || ofd.kind != fdFile {
		r.mu.Unlock()
		return negErrno(linuxEBADF)
	}
	fdata := r.Files[ofd.path]
	if off < 0 || off >= int64(len(fdata)) {
		r.mu.Unlock()
		return 0
	}
	end := off + int64(count)
	if end > int64(len(fdata)) {
		end = int64(len(fdata))
	}
	chunk := make([]byte, end-off)
	copy(chunk, fdata[off:end])
	r.mu.Unlock()
	r.Mem.WriteBytes(bufAddr, chunk)
	return uint64(len(chunk))
}

func (r *Runtime) posixWrite(fd int, bufAddr, count uint64) uint64 {
	if count == 0 {
		return 0
	}
	data := r.Mem.ReadBytes(bufAddr, min(count, 16<<20))
	if data == nil {
		data = make([]byte, min(count, 65536))
		for i := range data {
			data[i] = r.Mem.Read8(bufAddr + uint64(i))
		}
	}

	var notifyVFS string
	var notifyCopy []byte
	var notifyUI bool

	r.mu.Lock()
	ofd, ok := r.fds[fd]
	if !ok {
		r.mu.Unlock()
		return negErrno(linuxEBADF)
	}
	switch ofd.kind {
	case fdStdout:
		r.stdoutBuf.Write(data)
		notifyUI = true
	case fdStderr:
		r.stderrBuf.Write(data)
		notifyUI = true
	case fdSocket:
		sk := ofd.sock
		r.mu.Unlock()
		if sk == nil {
			return r.sysErr(linuxEBADF)
		}
		return r.socketSendBytes(ofd, sk, data, "", 0)
	case fdDevNull:
	case fdPipeW:
		if ofd.pipeBuf != nil {
			ofd.pipeBuf.Write(data)
		}
	case fdDevFB0:
		if r.fbAddr == 0 {
			fbSize := (uint64(r.FBWidth)*uint64(r.FBHeight)*4 + 0xfff) &^ 0xfff
			r.fbAddr = r.mmapCur
			r.mmapCur += fbSize + 0x1000
			r.Mem.Map(r.fbAddr, make([]byte, fbSize), "/dev/fb0")
		}
		r.Mem.WriteBytes(r.fbAddr+uint64(ofd.pos), data)
		ofd.pos += int64(len(data))
		r.fbDirty = true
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
		notifyVFS = ofd.path
		notifyCopy = cur
	}
	r.mu.Unlock()

	if notifyVFS != "" && r.OnVFSWrite != nil {
		r.OnVFSWrite("write", notifyVFS, notifyCopy)
	}
	if notifyUI && r.OnUIUpdate != nil {
		r.OnUIUpdate()
	}
	return uint64(len(data))
}

func (r *Runtime) posixPwrite(fd int, bufAddr, count uint64, off int64) uint64 {
	data := r.Mem.ReadBytes(bufAddr, min(count, 16<<20))
	r.mu.Lock()
	ofd, ok := r.fds[fd]
	if !ok || ofd.kind != fdFile || off < 0 {
		r.mu.Unlock()
		return negErrno(linuxEBADF)
	}
	cur := r.Files[ofd.path]
	endPos := int(off) + len(data)
	if endPos > len(cur) {
		grown := make([]byte, endPos)
		copy(grown, cur)
		cur = grown
	}
	copy(cur[int(off):endPos], data)
	r.Files[ofd.path] = cur
	r.mu.Unlock()
	return uint64(len(data))
}

func (r *Runtime) posixReadv64(fd int, iovAddr uint64, iovcnt int) uint64 {
	var total uint64
	for i := 0; i < iovcnt; i++ {
		base := r.Mem.Read64(iovAddr + uint64(i)*16)
		ln := r.Mem.Read64(iovAddr + uint64(i)*16 + 8)
		if ln == 0 {
			continue
		}
		n := r.posixRead(fd, base, ln)
		if int64(n) < 0 {
			if total > 0 {
				return total
			}
			return n
		}
		total += n
		if n < ln {
			break
		}
	}
	return total
}

func (r *Runtime) posixWritev64(fd int, iovAddr uint64, iovcnt int) uint64 {
	var total uint64
	for i := 0; i < iovcnt; i++ {
		base := r.Mem.Read64(iovAddr + uint64(i)*16)
		ln := r.Mem.Read64(iovAddr + uint64(i)*16 + 8)
		if ln == 0 {
			continue
		}
		n := r.posixWrite(fd, base, ln)
		if int64(n) < 0 {
			return n
		}
		total += n
	}
	return total
}

func (r *Runtime) posixReadv32(fd int, iovAddr uint64, iovcnt int) uint64 {
	var total uint64
	for i := 0; i < iovcnt; i++ {
		base := uint64(r.Mem.Read32(iovAddr + uint64(i)*8))
		ln := uint64(r.Mem.Read32(iovAddr + uint64(i)*8 + 4))
		if ln == 0 {
			continue
		}
		n := r.posixRead(fd, base, ln)
		if int32(n) < 0 {
			if total > 0 {
				return total
			}
			return n
		}
		total += n
		if n < ln {
			break
		}
	}
	return total
}

func (r *Runtime) posixWritev32(fd int, iovAddr uint64, iovcnt int) uint64 {
	var total uint64
	for i := 0; i < iovcnt; i++ {
		base := uint64(r.Mem.Read32(iovAddr + uint64(i)*8))
		ln := uint64(r.Mem.Read32(iovAddr + uint64(i)*8 + 4))
		if ln == 0 {
			continue
		}
		n := r.posixWrite(fd, base, ln)
		if int32(n) < 0 {
			return n
		}
		total += n
	}
	return total
}

func (r *Runtime) posixLseek(fd int, offset int64, whence int) uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	ofd, ok := r.fds[fd]
	if !ok {
		return negErrno(linuxEBADF)
	}
	if ofd.kind != fdFile && ofd.kind != fdDevFB0 {
		return 0
	}
	size := int64(len(r.Files[ofd.path]))
	if ofd.kind == fdDevFB0 {
		size = int64(r.FBWidth) * int64(r.FBHeight) * 4
	}
	var next int64
	switch whence {
	case 0:
		next = offset
	case 1:
		next = ofd.pos + offset
	case 2:
		next = size + offset
	default:
		return negErrno(linuxEINVAL)
	}
	if next < 0 {
		return negErrno(linuxEINVAL)
	}
	ofd.pos = next
	return uint64(next)
}

func (r *Runtime) posixIoctl(fd int, cmd, arg uint64) uint64 {
	r.mu.Lock()
	ofd, ok := r.fds[fd]
	r.mu.Unlock()
	if !ok {
		return negErrno(linuxEBADF)
	}
	switch cmd {
	case 0x5401: // TCGETS — succeed for stdin/stdout/stderr so apps detect interactive terminal
		if ofd.kind == fdStdin || ofd.kind == fdStdout || ofd.kind == fdStderr {
			if arg != 0 {
				var termios [36]byte
				r.Mem.WriteBytes(arg, termios[:])
			}
			return 0
		}
		return negErrno(linuxENOTTY)
	case 0x5413: // TIOCGWINSZ
		if arg != 0 {
			r.Mem.Write16(arg+0, 30)  // rows
			r.Mem.Write16(arg+2, 100) // cols
			r.Mem.Write16(arg+4, 800)
			r.Mem.Write16(arg+6, 480)
		}
		return 0
	case 0x4600: // FBIOGET_VSCREENINFO
		if arg != 0 {
			var vinfo [160]byte
			binary.LittleEndian.PutUint32(vinfo[0:4], uint32(r.FBWidth))
			binary.LittleEndian.PutUint32(vinfo[4:8], uint32(r.FBHeight))
			binary.LittleEndian.PutUint32(vinfo[8:12], uint32(r.FBWidth))
			binary.LittleEndian.PutUint32(vinfo[12:16], uint32(r.FBHeight))
			binary.LittleEndian.PutUint32(vinfo[24:28], 32) // bits_per_pixel
			r.Mem.WriteBytes(arg, vinfo[:])
		}
		return 0
	case 0x4602: // FBIOGET_FSCREENINFO
		if arg != 0 {
			var finfo [80]byte
			copy(finfo[0:16], "WasmAnyFB0")
			binary.LittleEndian.PutUint32(finfo[24:28], uint32(r.FBWidth*r.FBHeight*4))
			binary.LittleEndian.PutUint32(finfo[44:48], uint32(r.FBWidth*4)) // line_length
			r.Mem.WriteBytes(arg, finfo[:])
		}
		return 0
	}
	return 0
}

func (r *Runtime) posixFcntl(fd, cmd int, arg uint64) uint64 {
	switch cmd {
	case 0, 1030: // F_DUPFD, F_DUPFD_CLOEXEC
		return r.posixDup(fd, -1)
	case 1, 2, 3, 4: // F_GETFD, F_SETFD, F_GETFL, F_SETFL
		return 0
	}
	return 0
}

func (r *Runtime) posixStatInfo(p string) (mode uint32, size uint64, ok bool) {
	p = r.resolvePath(p)
	r.mu.Lock()
	defer r.mu.Unlock()
	switch p {
	case "/dev/null", "/dev/zero", "/dev/urandom", "/dev/random", "/dev/tty", "/dev/fb0":
		return 0020666, 0, true
	}
	if r.Dirs[p] {
		return 0040755, 4096, true
	}
	if b, exists := r.Files[p]; exists {
		return 0100755, uint64(len(b)), true
	}
	return 0, 0, false
}

// x86_64 Linux struct stat (144 bytes)
func (r *Runtime) writeStat64(bufAddr uint64, mode uint32, size uint64) {
	var st [144]byte
	now := uint64(time.Now().Unix())
	binary.LittleEndian.PutUint64(st[0:8], 1)            // st_dev
	binary.LittleEndian.PutUint64(st[8:16], 100)         // st_ino
	binary.LittleEndian.PutUint64(st[16:24], 1)          // st_nlink
	binary.LittleEndian.PutUint32(st[24:28], mode)       // st_mode
	binary.LittleEndian.PutUint64(st[48:56], size)       // st_size
	binary.LittleEndian.PutUint64(st[56:64], 4096)       // st_blksize
	binary.LittleEndian.PutUint64(st[64:72], (size+511)/512)
	binary.LittleEndian.PutUint64(st[72:80], now)
	binary.LittleEndian.PutUint64(st[88:96], now)
	binary.LittleEndian.PutUint64(st[104:112], now)
	r.Mem.WriteBytes(bufAddr, st[:])
}

func (r *Runtime) posixStat64(rawPath string, bufAddr uint64) uint64 {
	mode, size, ok := r.posixStatInfo(rawPath)
	if !ok {
		return negErrno(linuxENOENT)
	}
	r.writeStat64(bufAddr, mode, size)
	return 0
}

func (r *Runtime) posixFstat64(fd int, bufAddr uint64) uint64 {
	r.mu.Lock()
	ofd, ok := r.fds[fd]
	r.mu.Unlock()
	if !ok {
		return negErrno(linuxEBADF)
	}
	switch ofd.kind {
	case fdStdin, fdStdout, fdStderr, fdDevNull, fdDevZero, fdDevRandom, fdDevFB0:
		r.writeStat64(bufAddr, 0020666, 0)
		return 0
	case fdDir:
		r.writeStat64(bufAddr, 0040755, 4096)
		return 0
	case fdFile:
		r.mu.Lock()
		sz := uint64(len(r.Files[ofd.path]))
		r.mu.Unlock()
		r.writeStat64(bufAddr, 0100755, sz)
		return 0
	}
	r.writeStat64(bufAddr, 0010600, 0)
	return 0
}

func (r *Runtime) posixStatx(dirFD int, rawPath string, flags int, bufAddr uint64) uint64 {
	var mode uint32
	var size uint64
	if (flags&0x1000) != 0 && rawPath == "" {
		r.mu.Lock()
		ofd, ok := r.fds[dirFD]
		if ok && ofd.kind == fdFile {
			mode = 0100755
			size = uint64(len(r.Files[ofd.path]))
		} else if ok {
			mode = 0020666
		}
		r.mu.Unlock()
		if mode == 0 {
			return negErrno(linuxEBADF)
		}
	} else {
		var ok bool
		mode, size, ok = r.posixStatInfo(rawPath)
		if !ok {
			return negErrno(linuxENOENT)
		}
	}
	var stx [256]byte
	binary.LittleEndian.PutUint32(stx[0:4], 0x7ff)  // stx_mask
	binary.LittleEndian.PutUint32(stx[4:8], 4096)   // stx_blksize
	binary.LittleEndian.PutUint32(stx[16:20], 1)    // stx_nlink
	binary.LittleEndian.PutUint16(stx[28:30], uint16(mode))
	binary.LittleEndian.PutUint64(stx[32:40], 100)  // stx_ino
	binary.LittleEndian.PutUint64(stx[40:48], size) // stx_size
	r.Mem.WriteBytes(bufAddr, stx[:])
	return 0
}

// i386 Linux struct stat64 (96 bytes)
func (r *Runtime) writeStat32_64(bufAddr uint64, mode uint32, size uint64) {
	var st [96]byte
	binary.LittleEndian.PutUint64(st[0:8], 1)
	binary.LittleEndian.PutUint32(st[16:20], mode)
	binary.LittleEndian.PutUint32(st[20:24], 1)
	binary.LittleEndian.PutUint64(st[44:52], size)
	binary.LittleEndian.PutUint32(st[52:56], 4096)
	binary.LittleEndian.PutUint64(st[56:64], (size+511)/512)
	binary.LittleEndian.PutUint64(st[88:96], 100)
	r.Mem.WriteBytes(bufAddr, st[:])
}

func (r *Runtime) posixStat32_64(rawPath string, bufAddr uint64) uint64 {
	mode, size, ok := r.posixStatInfo(rawPath)
	if !ok {
		return negErrno32(linuxENOENT)
	}
	r.writeStat32_64(bufAddr, mode, size)
	return 0
}

func (r *Runtime) posixFstat32_64(fd int, bufAddr uint64) uint64 {
	r.mu.Lock()
	ofd, ok := r.fds[fd]
	r.mu.Unlock()
	if !ok {
		return negErrno32(linuxEBADF)
	}
	if ofd.kind == fdFile {
		r.mu.Lock()
		sz := uint64(len(r.Files[ofd.path]))
		r.mu.Unlock()
		r.writeStat32_64(bufAddr, 0100755, sz)
		return 0
	}
	r.writeStat32_64(bufAddr, 0020666, 0)
	return 0
}

func (r *Runtime) posixAccess(rawPath string) uint64 {
	_, _, ok := r.posixStatInfo(rawPath)
	if !ok {
		if !r.Mode64 {
			return negErrno32(linuxENOENT)
		}
		return negErrno(linuxENOENT)
	}
	return 0
}

func (r *Runtime) posixUnlink(rawPath string) uint64 {
	p := r.resolvePath(rawPath)
	r.mu.Lock()
	_, okFile := r.Files[p]
	delete(r.Files, p)
	okDir := r.Dirs[p]
	if p != "/" {
		delete(r.Dirs, p)
	}
	r.mu.Unlock()
	if !okFile && !okDir {
		return negErrno(linuxENOENT)
	}
	return 0
}

func (r *Runtime) posixRename(oldRaw, newRaw string) uint64 {
	op := r.resolvePath(oldRaw)
	np := r.resolvePath(newRaw)
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.Files[op]
	if !ok {
		return negErrno(linuxENOENT)
	}
	r.mkdirAllLocked(path.Dir(np))
	r.Files[np] = b
	delete(r.Files, op)
	return 0
}

func (r *Runtime) posixReadlink(rawPath string, bufAddr, bufSize uint64) uint64 {
	clean := path.Clean(rawPath)
	target := ""
	if clean == "/proc/self/exe" {
		target = r.ExecName
	} else {
		return negErrno(linuxEINVAL)
	}
	b := []byte(target)
	if uint64(len(b)) > bufSize {
		b = b[:bufSize]
	}
	r.Mem.WriteBytes(bufAddr, b)
	return uint64(len(b))
}

func (r *Runtime) posixGetcwd(bufAddr, size uint64) uint64 {
	b := append([]byte(r.Cwd), 0)
	if uint64(len(b)) > size {
		return negErrno(linuxEINVAL)
	}
	r.Mem.WriteBytes(bufAddr, b)
	return uint64(len(b))
}

func (r *Runtime) posixChdir(rawPath string) uint64 {
	p := r.resolvePath(rawPath)
	r.mu.Lock()
	isDir := r.Dirs[p]
	r.mu.Unlock()
	if !isDir {
		return negErrno(linuxENOENT)
	}
	r.Cwd = p
	return 0
}

func (r *Runtime) posixUname(bufAddr uint64) uint64 {
	// struct utsname: 6 * 65 bytes
	var u [390]byte
	copy(u[0:], "Linux")
	copy(u[65:], "wasmany")
	copy(u[130:], "6.12.0-wasmany")
	copy(u[195:], "#1 SMP PREEMPT_DYNAMIC")
	copy(u[260:], r.ArchName)
	copy(u[325:], "localdomain")
	r.Mem.WriteBytes(bufAddr, u[:])
	return 0
}

func (r *Runtime) posixGetrandom(bufAddr, length uint64) uint64 {
	n := min(length, 65536)
	b := make([]byte, n)
	_, _ = rand.Read(b)
	r.Mem.WriteBytes(bufAddr, b)
	return n
}

func (r *Runtime) posixGetdents64(fd int, dirp, count uint64) uint64 {
	r.mu.Lock()
	ofd, ok := r.fds[fd]
	if !ok || ofd.kind != fdDir {
		r.mu.Unlock()
		return negErrno(linuxENOTDIR)
	}
	if ofd.dirRead {
		r.mu.Unlock()
		return 0
	}
	dirPath := ofd.path
	type dent struct {
		name  string
		dtype byte
	}
	seen := map[string]bool{".": true, "..": true}
	entries := []dent{{".", 4}, {"..", 4}}
	prefix := dirPath
	if prefix != "/" {
		prefix += "/"
	}
	for d := range r.Dirs {
		if d == dirPath || !strings.HasPrefix(d, prefix) {
			continue
		}
		rest := strings.TrimPrefix(d, prefix)
		if !strings.Contains(rest, "/") && rest != "" && !seen[rest] {
			seen[rest] = true
			entries = append(entries, dent{rest, 4})
		}
	}
	for f := range r.Files {
		if !strings.HasPrefix(f, prefix) {
			continue
		}
		rest := strings.TrimPrefix(f, prefix)
		if !strings.Contains(rest, "/") && rest != "" && !seen[rest] {
			seen[rest] = true
			entries = append(entries, dent{rest, 8})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })
	ofd.dirRead = true
	r.mu.Unlock()

	var out bytes.Buffer
	for idx, e := range entries {
		reclen := (19 + len(e.name) + 1 + 7) &^ 7
		if uint64(out.Len()+reclen) > count {
			break
		}
		rec := make([]byte, reclen)
		binary.LittleEndian.PutUint64(rec[0:8], uint64(100+idx))
		binary.LittleEndian.PutUint64(rec[8:16], uint64(idx+1))
		binary.LittleEndian.PutUint16(rec[16:18], uint16(reclen))
		rec[18] = e.dtype
		copy(rec[19:], e.name)
		out.Write(rec)
	}
	r.Mem.WriteBytes(dirp, out.Bytes())
	return uint64(out.Len())
}
