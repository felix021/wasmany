package elfjni

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/felix021/wasmany/internal/guesttime"
	"github.com/felix021/wasmany/pkg/hwsim"
	"github.com/felix021/wasmany/pkg/ios/arm64"
)

// handleLinuxSVC dispatches direct Linux AArch64 SVC #0 syscalls (X8 = __NR_*, X0..X5 = args, X0 = result/-errno).
// Many native Android/Linux libraries (BoringSSL, Rust/musl, Go, anti-tamper SDKs) issue inline SVC #0 directly.
func (r *Runtime) handleLinuxSVC(cpu *arm64.CPU, imm16 uint32) (retErr error) {
	r.threadActivity.Add(1)
	cpu.BumpProgress()
	if r.TraceSVC {
		num, a0, a1, a2, a3, pc := cpu.X[8], cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[3], cpu.PC
		extra := ""
		switch num {
		case 34, 35, 48, 56, 78, 79: // mkdirat, unlinkat, faccessat, openat, readlinkat, newfstatat
			extra = fmt.Sprintf(" path=%q", r.Mem.ReadCString(a1))
		case 43, 221: // statfs, execve
			extra = fmt.Sprintf(" path=%q", r.Mem.ReadCString(a0))
		}
		defer func() {
			r.log("[svc] pc=0x%x nr=%d(0x%x, 0x%x, 0x%x, 0x%x)%s -> 0x%x (%d)", pc, num, a0, a1, a2, a3, extra, cpu.X[0], int64(cpu.X[0]))
		}()
	}
	const (
		ePERM        = 1
		eNOENT       = 2
		eBADF        = 9
		eAGAIN       = 11
		eACCES       = 13
		eINVAL       = 22
		eNOSYS       = 38
		eCONNREFUSED = 111
	)
	negErr := func(e int64) uint64 { return uint64(-e) }
	callBionic := func(sym string) error {
		r.trapMu.RLock()
		tramp := r.symTramp[sym]
		fn := r.traps[tramp]
		r.trapMu.RUnlock()
		if fn == nil {
			cpu.X[0] = negErr(eNOSYS)
			return nil
		}
		prevErrno := r.getErrno(cpu)
		r.setErrno(cpu, 0)
		if err := fn(cpu); err != nil {
			r.setErrno(cpu, prevErrno)
			return err
		}
		if int64(cpu.X[0]) == -1 {
			e := int64(r.getErrno(cpu))
			if e <= 0 {
				e = eINVAL
			}
			cpu.X[0] = negErr(e)
		}
		r.setErrno(cpu, prevErrno)
		return nil
	}

	resolveAt := func(dirfd int32, p string) string {
		if !strings.HasPrefix(p, "/") && dirfd >= 0 {
			if df := r.getFD(dirfd); df != nil && df.Path != "" {
				return path.Join(df.Path, p)
			}
		}
		return p
	}
	writeAArch64Stat := func(buf uint64, p string, size int64, isDir bool) {
		if buf == 0 {
			return
		}
		// Zero 128-byte struct stat
		_ = r.Mem.WriteBytes(buf, make([]byte, 128))
		var mode uint32 = 0100644 // S_IFREG | 0644
		var nlink uint32 = 1
		if isDir {
			mode = 0040755 // S_IFDIR | 0755
			nlink = 2
		}
		devMaj, devMin, uid, gid, ino := r.statMetaForPath(p)
		stDev := (uint64(devMaj) << 8) | uint64(devMin)
		aSec, aNsec, _, _, mSec, mNsec, cSec, cNsec := r.statTimesForPath(p)
		r.Mem.Write64(buf+0, stDev)         // st_dev
		r.Mem.Write64(buf+8, ino)           // st_ino
		r.Mem.Write32(buf+16, mode)         // st_mode
		r.Mem.Write32(buf+20, nlink)        // st_nlink
		r.Mem.Write32(buf+24, uid)          // st_uid
		r.Mem.Write32(buf+28, gid)          // st_gid
		r.Mem.Write64(buf+48, uint64(size)) // st_size
		r.Mem.Write32(buf+56, 4096)         // st_blksize
		r.Mem.Write64(buf+64, uint64((size+511)/512))
		r.Mem.Write64(buf+72, aSec)           // st_atime
		r.Mem.Write64(buf+80, uint64(aNsec))  // st_atime_nsec
		r.Mem.Write64(buf+88, mSec)           // st_mtime
		r.Mem.Write64(buf+96, uint64(mNsec))  // st_mtime_nsec
		r.Mem.Write64(buf+104, cSec)          // st_ctime
		r.Mem.Write64(buf+112, uint64(cNsec)) // st_ctime_nsec
	}
	writeAArch64Statx := func(sb uint64, p string, size int64, isDir bool) {
		if sb == 0 {
			return
		}
		_ = r.Mem.WriteBytes(sb, make([]byte, 256))
		var mode uint16 = 0100644
		var nlink uint32 = 1
		if isDir {
			mode = 0040755
			nlink = 2
		}
		devMaj, devMin, uid, gid, ino := r.statMetaForPath(p)
		aSec, aNsec, bSec, bNsec, mSec, mNsec, cSec, cNsec := r.statTimesForPath(p)
		r.Mem.Write32(sb+0, 0x0fff)        // stx_mask (STATX_BASIC_STATS | STATX_BTIME)
		r.Mem.Write32(sb+4, 4096)          // stx_blksize
		r.Mem.Write32(sb+16, nlink)        // stx_nlink
		r.Mem.Write32(sb+20, uid)          // stx_uid
		r.Mem.Write32(sb+24, gid)          // stx_gid
		r.Mem.Write16(sb+28, mode)         // stx_mode
		r.Mem.Write64(sb+32, ino)          // stx_ino
		r.Mem.Write64(sb+40, uint64(size)) // stx_size
		r.Mem.Write64(sb+48, uint64((size+511)/512))
		r.Mem.Write64(sb+64, aSec)    // stx_atime.tv_sec
		r.Mem.Write32(sb+72, aNsec)   // stx_atime.tv_nsec
		r.Mem.Write64(sb+80, bSec)    // stx_btime.tv_sec
		r.Mem.Write32(sb+88, bNsec)   // stx_btime.tv_nsec
		r.Mem.Write64(sb+96, cSec)    // stx_ctime.tv_sec
		r.Mem.Write32(sb+104, cNsec)  // stx_ctime.tv_nsec
		r.Mem.Write64(sb+112, mSec)   // stx_mtime.tv_sec
		r.Mem.Write32(sb+120, mNsec)  // stx_mtime.tv_nsec
		r.Mem.Write32(sb+136, devMaj) // stx_dev_major
		r.Mem.Write32(sb+140, devMin) // stx_dev_minor
	}

	nr := cpu.X[8]
	// Evaluate installed Linux seccomp-BPF filters before executing the syscall.
	if scRes := r.evalSeccomp(cpu); (scRes&seccompRetActionFull) != seccompRetAllow && (scRes&seccompRetActionFull) != seccompRetLog {
		action := scRes & seccompRetActionFull
		data := uint16(scRes & seccompRetDataMask)
		switch action {
		case seccompRetTrap:
			if r.deliverSeccompSIGSYS(cpu, data) {
				return nil
			}
			cpu.X[0] = negErr(ePERM)
			return nil
		case seccompRetErrno:
			cpu.X[0] = negErr(int64(data))
			return nil
		}
	}
	switch nr {
	case 19: // eventfd2(initval, flags)
		return callBionic("eventfd2")
	case 20: // epoll_create1(flags)
		return callBionic("epoll_create1")
	case 21: // epoll_ctl(epfd, op, fd, event)
		return callBionic("epoll_ctl")
	case 22: // epoll_pwait(epfd, events, maxevents, timeout, sigmask, sigsetsize)
		return callBionic("epoll_pwait")
	case 23: // dup(oldfd)
		f := r.getFD(int32(cpu.X[0]))
		if f == nil {
			cpu.X[0] = negErr(eBADF)
			return nil
		}
		cpu.X[0] = uint64(int64(r.allocFD(f)))
		return nil
	case 24: // dup3(oldfd, newfd, flags)
		return callBionic("dup3")
	case 25: // fcntl(fd, cmd, arg)
		return callBionic("fcntl")
	case 29: // ioctl(fd, req, arg)
		return callBionic("ioctl")
	case 32: // flock(fd, operation)
		fd := int32(cpu.X[0])
		op := int(cpu.X[1])
		f := r.getFD(fd)
		if f == nil {
			cpu.X[0] = negErr(eBADF)
			return nil
		}
		f.mu.Lock()
		fp := f.Path
		f.mu.Unlock()
		if errno := r.ensureLocks().Flock(fd, fp, op, r.closedCh); errno != 0 {
			cpu.X[0] = negErr(int64(errno))
			return nil
		}
		cpu.X[0] = 0
		return nil
	case 34: // mkdirat(dirfd, pathname, mode)
		p := resolveAt(int32(cpu.X[0]), r.Mem.ReadCString(cpu.X[1]))
		if p == "" {
			cpu.X[0] = negErr(eINVAL)
			return nil
		}
		if r.Env != nil && r.Env.VFS != nil {
			r.Env.VFS.MkdirAll(p)
		}
		cpu.X[0] = 0
		return nil
	case 35: // unlinkat(dirfd, pathname, flags)
		p := resolveAt(int32(cpu.X[0]), r.Mem.ReadCString(cpu.X[1]))
		r.fdMu.Lock()
		if r.symlinks != nil {
			delete(r.symlinks, path.Clean(p))
		}
		r.fdMu.Unlock()
		if r.Env != nil && r.Env.VFS != nil {
			if r.Env.VFS.Remove(p) {
				cpu.X[0] = 0
				return nil
			}
		}
		cpu.X[0] = negErr(eNOENT)
		return nil
	case 36: // symlinkat(target, newdirfd, linkpath)
		target := r.Mem.ReadCString(cpu.X[0])
		linkpath := resolveAt(int32(cpu.X[1]), r.Mem.ReadCString(cpu.X[2]))
		if target == "" || linkpath == "" {
			cpu.X[0] = negErr(eINVAL)
			return nil
		}
		r.fdMu.Lock()
		if r.symlinks == nil {
			r.symlinks = make(map[string]string)
		}
		r.symlinks[path.Clean(linkpath)] = target
		r.fdMu.Unlock()
		cpu.X[0] = 0
		return nil
	case 37: // linkat(olddirfd, oldpath, newdirfd, newpath, flags)
		oldp := resolveAt(int32(cpu.X[0]), r.Mem.ReadCString(cpu.X[1]))
		newp := resolveAt(int32(cpu.X[2]), r.Mem.ReadCString(cpu.X[3]))
		if r.Env != nil && r.Env.VFS != nil {
			if data, ok := r.Env.VFS.ReadFile(oldp); ok {
				_ = r.Env.VFS.WriteFile(newp, data)
				cpu.X[0] = 0
				return nil
			}
		}
		cpu.X[0] = negErr(eNOENT)
		return nil
	case 38, 276: // renameat, renameat2
		oldp := resolveAt(int32(cpu.X[0]), r.Mem.ReadCString(cpu.X[1]))
		newp := resolveAt(int32(cpu.X[2]), r.Mem.ReadCString(cpu.X[3]))
		if r.Env != nil && r.Env.VFS != nil {
			if data, ok := r.Env.VFS.ReadFile(oldp); ok {
				_ = r.Env.VFS.WriteFile(newp, data)
				r.Env.VFS.Remove(oldp)
				cpu.X[0] = 0
				return nil
			}
			if ex, isDir := r.Env.VFS.Exists(oldp); ex && isDir {
				r.Env.VFS.MkdirAll(newp)
				r.Env.VFS.Remove(oldp)
				cpu.X[0] = 0
				return nil
			}
		}
		cpu.X[0] = negErr(eNOENT)
		return nil
	case 46: // ftruncate(fd, length)
		f := r.getFD(int32(cpu.X[0]))
		length := int64(cpu.X[1])
		if f == nil || length < 0 {
			cpu.X[0] = negErr(eBADF)
			return nil
		}
		f.mu.Lock()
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
	case 47: // fallocate(fd, mode, offset, len)
		f := r.getFD(int32(cpu.X[0]))
		mode := int32(cpu.X[1])
		offset := int64(cpu.X[2])
		length := int64(cpu.X[3])
		if f == nil {
			cpu.X[0] = negErr(eBADF)
			return nil
		}
		const maxFallocateBytes = int64(256 << 20)
		if offset < 0 || length < 0 || offset > maxFallocateBytes || length > maxFallocateBytes-offset {
			cpu.X[0] = negErr(eINVAL)
			return nil
		}
		if (mode & 0x01) == 0 { // FALLOC_FL_KEEP_SIZE not set
			end := offset + length
			f.mu.Lock()
			var next []byte
			if end > int64(len(f.Data)) {
				next = make([]byte, end)
				copy(next, f.Data)
				f.Data = next
			}
			p := f.Path
			f.mu.Unlock()
			if next != nil && p != "" && r.Env != nil && r.Env.VFS != nil {
				_ = r.Env.VFS.WriteFile(p, next)
			}
		}
		cpu.X[0] = 0
		return nil
	case 52, 53, 54, 55: // fchmod, fchmodat, fchownat, fchown
		cpu.X[0] = 0
		return nil
	case 43: // statfs(path, buf)
		p := r.Mem.ReadCString(cpu.X[0])
		if !r.statfsPathValid(p) {
			cpu.X[0] = negErr(eNOENT)
			return nil
		}
		r.writeAArch64Statfs(cpu.X[1], p)
		cpu.X[0] = 0
		return nil
	case 44: // fstatfs(fd, buf)
		f := r.getFD(int32(cpu.X[0]))
		if f == nil {
			cpu.X[0] = negErr(eBADF)
			return nil
		}
		r.writeAArch64Statfs(cpu.X[1], f.Path)
		cpu.X[0] = 0
		return nil
	case 48, 439: // faccessat, faccessat2
		if cpu.X[1] == 0 {
			cpu.X[0] = negErr(14) // EFAULT
			return nil
		}
		rawP := r.Mem.ReadCString(cpu.X[1])
		if rawP == "" {
			cpu.X[0] = negErr(eNOENT)
			return nil
		}
		p := resolveAt(int32(cpu.X[0]), rawP)
		if r.Env != nil && r.Env.HW != nil && r.Env.HW.GetConfig().Device.HideRootAndEmulator && hwsim.IsSensitiveRootOrEmulatorPath(p) {
			cpu.X[0] = negErr(eNOENT)
			return nil
		}
		if r.Env != nil && r.Env.VFS != nil {
			if _, ok := r.Env.VFS.ReadFileView(p); ok {
				cpu.X[0] = 0
				return nil
			}
			if ex, _ := r.Env.VFS.Exists(p); ex {
				cpu.X[0] = 0
				return nil
			}
		}
		cpu.X[0] = negErr(eNOENT)
		return nil

	case 56: // openat(dirfd, pathname, flags, mode)
		if cpu.X[1] == 0 {
			cpu.X[0] = negErr(14) // EFAULT
			return nil
		}
		rawP := r.Mem.ReadCString(cpu.X[1])
		if rawP == "" {
			cpu.X[0] = negErr(eNOENT)
			return nil
		}
		p := resolveAt(int32(cpu.X[0]), rawP)
		flags := int(cpu.X[2])
		if p == "/dev/null" {
			cpu.X[0] = uint64(r.allocFD(&VFSFile{Path: p, Kind: "devnull", Flags: flags}))
			return nil
		}
		if p == "/dev/urandom" || p == "/dev/random" {
			cpu.X[0] = uint64(r.allocFD(&VFSFile{Path: p, Kind: "urandom", Flags: flags}))
			return nil
		}
		if r.Env != nil && r.Env.HW != nil && r.Env.HW.GetConfig().Device.HideRootAndEmulator && hwsim.IsSensitiveRootOrEmulatorPath(p) {
			cpu.X[0] = negErr(eNOENT)
			return nil
		}
		const oCreat = 0x40
		const oTrunc = 0x200
		const oDirectory = 0x4000
		const oAccMode = 0x3 // O_RDONLY=0, O_WRONLY=1, O_RDWR=2
		wantsWrite := (flags&oCreat) != 0 || (flags&oTrunc) != 0 || (flags&oAccMode) != 0
		pkg := ""
		if r.Env != nil {
			pkg = r.Env.PkgName
		}
		if wantsWrite && !isAppWritableAndroidPath(pkg, p) {
			cpu.X[0] = negErr(eACCES)
			return nil
		}
		if r.Env != nil && r.Env.VFS != nil {
			if data, ok := r.Env.VFS.ReadFileView(p); ok {
				if (flags & oTrunc) != 0 {
					data = nil
					_ = r.Env.VFS.WriteFile(p, nil)
				}
				cpu.X[0] = uint64(r.allocFD(&VFSFile{Path: p, Data: data, Flags: flags}))
				return nil
			}
			if ex, isDir := r.Env.VFS.Exists(p); ex && isDir {
				entries := r.Env.VFS.ListDir(p)
				cpu.X[0] = uint64(r.allocFD(&VFSFile{Path: p, IsDir: true, DirEnt: entries, Flags: flags}))
				return nil
			}
			if (flags & oDirectory) != 0 {
				cpu.X[0] = negErr(eNOENT)
				return nil
			}
			if (flags & oCreat) != 0 {
				_ = r.Env.VFS.WriteFile(p, nil)
				cpu.X[0] = uint64(r.allocFD(&VFSFile{Path: p, Data: []byte{}, Flags: flags}))
				return nil
			}
		}
		cpu.X[0] = negErr(eNOENT)
		return nil

	case 57: // close(fd)
		fd := int32(cpu.X[0])
		if f := r.getFD(fd); f != nil && f.Sock == nil && f.Kind == "" {
			f.mu.Lock()
			if f.Path != "" && (f.Flags&3) != 0 && r.Env != nil && r.Env.VFS != nil {
				_ = r.Env.VFS.WriteFile(f.Path, append([]byte(nil), f.Data...))
			}
			f.mu.Unlock()
		}
		return callBionic("close")
	case 59: // pipe2(pipefd, flags)
		return callBionic("pipe2")

	case 61: // getdents64(fd, dirp, count)
		f := r.getFD(int32(cpu.X[0]))
		buf, count := cpu.X[1], int(cpu.X[2])
		if f == nil || !f.IsDir {
			cpu.X[0] = negErr(eBADF)
			return nil
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		written := 0
		for f.DirIdx < len(f.DirEnt) {
			name := f.DirEnt[f.DirIdx]
			recLen := (19 + len(name) + 1 + 7) &^ 7
			if written+recLen > count {
				break
			}
			rec := make([]byte, recLen)
			binary.LittleEndian.PutUint64(rec[0:8], uint64(1000+f.DirIdx))
			binary.LittleEndian.PutUint64(rec[8:16], uint64(f.DirIdx+1))
			binary.LittleEndian.PutUint16(rec[16:18], uint16(recLen))
			rec[18] = 8 // DT_REG
			if r.Env != nil && r.Env.VFS != nil {
				child := f.Path
				if !strings.HasSuffix(child, "/") {
					child += "/"
				}
				child += name
				if ex, isDir := r.Env.VFS.Exists(child); ex && isDir {
					rec[18] = 4 // DT_DIR
				}
			}
			copy(rec[19:], name)
			_ = r.Mem.WriteBytes(buf+uint64(written), rec)
			written += recLen
			f.DirIdx++
		}
		cpu.X[0] = uint64(written)
		return nil

	case 62: // lseek(fd, offset, whence)
		f := r.getFD(int32(cpu.X[0]))
		if f == nil {
			cpu.X[0] = negErr(eBADF)
			return nil
		}
		off := int64(cpu.X[1])
		whence := int(cpu.X[2])
		f.mu.Lock()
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
		pos := f.Offset
		f.mu.Unlock()
		cpu.X[0] = uint64(pos)
		return nil

	case 63: // read(fd, buf, count)
		f := r.getFD(int32(cpu.X[0]))
		buf, count := cpu.X[1], int(cpu.X[2])
		if f == nil {
			cpu.X[0] = negErr(eBADF)
			return nil
		}
		if f.Sock != nil || f.Kind == "pipe_r" || f.Kind == "eventfd" {
			return callBionic("read")
		}
		if f.Kind == "devnull" {
			cpu.X[0] = 0
			return nil
		}
		if f.Kind == "urandom" {
			b := make([]byte, count)
			_, _ = rand.Read(b)
			_ = r.Mem.WriteBytes(buf, b)
			cpu.X[0] = uint64(len(b))
			return nil
		}
		f.mu.Lock()
		if f.Offset >= int64(len(f.Data)) {
			f.mu.Unlock()
			cpu.X[0] = 0
			return nil
		}
		avail := len(f.Data) - int(f.Offset)
		if count > avail {
			count = avail
		}
		chunk := append([]byte(nil), f.Data[f.Offset:f.Offset+int64(count)]...)
		f.Offset += int64(count)
		f.mu.Unlock()
		_ = r.Mem.WriteBytes(buf, chunk)
		cpu.X[0] = uint64(count)
		return nil

	case 64: // write(fd, buf, count)
		f := r.getFD(int32(cpu.X[0]))
		buf, count := cpu.X[1], int(cpu.X[2])
		if f == nil {
			cpu.X[0] = negErr(eBADF)
			return nil
		}
		if f.Sock != nil || f.Kind == "pipe_w" || f.Kind == "eventfd" {
			return callBionic("write")
		}
		data := r.Mem.ReadBytes(buf, uint64(count))
		if f.Kind == "stdout" || f.Kind == "stderr" || f.Kind == "devnull" {
			cpu.X[0] = uint64(len(data))
			return nil
		}
		f.mu.Lock()
		end := int(f.Offset) + len(data)
		if end > len(f.Data) {
			grown := make([]byte, end)
			copy(grown, f.Data)
			f.Data = grown
		}
		copy(f.Data[f.Offset:], data)
		f.Offset = int64(end)
		p := f.Path
		snap := append([]byte(nil), f.Data...)
		f.mu.Unlock()
		if p != "" && r.Env != nil && r.Env.VFS != nil {
			_ = r.Env.VFS.WriteFile(p, snap)
		}
		cpu.X[0] = uint64(len(data))
		return nil

	case 65: // readv(fd, iov, iovcnt)
		return callBionic("readv")
	case 66: // writev(fd, iov, iovcnt)
		return callBionic("writev")
	case 73: // ppoll(fds, nfds, tmo_p, sigmask, sigsetsize)
		return callBionic("ppoll")
	case 85: // timerfd_create(clockid, flags)
		return callBionic("timerfd_create")
	case 86: // timerfd_settime(fd, flags, new_value, old_value)
		return callBionic("timerfd_settime")
	case 87: // timerfd_gettime(fd, curr_value)
		return callBionic("timerfd_gettime")
	case 67: // pread64(fd, buf, count, offset)
		f := r.getFD(int32(cpu.X[0]))
		buf, count, off := cpu.X[1], int(cpu.X[2]), int64(cpu.X[3])
		if f == nil {
			cpu.X[0] = negErr(eBADF)
			return nil
		}
		f.mu.Lock()
		if off < 0 || off >= int64(len(f.Data)) {
			f.mu.Unlock()
			cpu.X[0] = 0
			return nil
		}
		avail := len(f.Data) - int(off)
		if count > avail {
			count = avail
		}
		chunk := append([]byte(nil), f.Data[off:off+int64(count)]...)
		f.mu.Unlock()
		_ = r.Mem.WriteBytes(buf, chunk)
		cpu.X[0] = uint64(count)
		return nil

	case 68: // pwrite64(fd, buf, count, offset)
		f := r.getFD(int32(cpu.X[0]))
		buf, count, off := cpu.X[1], int(cpu.X[2]), int64(cpu.X[3])
		if f == nil || off < 0 {
			cpu.X[0] = negErr(eBADF)
			return nil
		}
		data := r.Mem.ReadBytes(buf, uint64(count))
		f.mu.Lock()
		end := int(off) + len(data)
		if end > len(f.Data) {
			grown := make([]byte, end)
			copy(grown, f.Data)
			f.Data = grown
		}
		copy(f.Data[off:], data)
		p := f.Path
		snap := append([]byte(nil), f.Data...)
		f.mu.Unlock()
		if p != "" && r.Env != nil && r.Env.VFS != nil {
			_ = r.Env.VFS.WriteFile(p, snap)
		}
		cpu.X[0] = uint64(len(data))
		return nil

	case 82, 83: // fsync, fdatasync
		if f := r.getFD(int32(cpu.X[0])); f != nil && f.Path != "" && (f.Flags&3) != 0 && r.Env != nil && r.Env.VFS != nil {
			f.mu.Lock()
			snap := append([]byte(nil), f.Data...)
			p := f.Path
			f.mu.Unlock()
			_ = r.Env.VFS.WriteFile(p, snap)
		}
		cpu.X[0] = 0
		return nil

	case 88: // utimensat(dirfd, pathname, times, flags)
		if cpu.X[1] != 0 {
			p := resolveAt(int32(cpu.X[0]), r.Mem.ReadCString(cpu.X[1]))
			if r.Env != nil && r.Env.VFS != nil {
				if ex, _ := r.Env.VFS.Exists(p); !ex {
					cpu.X[0] = negErr(eNOENT)
					return nil
				}
			}
		}
		cpu.X[0] = 0
		return nil

	case 78: // readlinkat(dirfd, pathname, buf, bufsiz)
		p := resolveAt(int32(cpu.X[0]), r.Mem.ReadCString(cpu.X[1]))
		buf, bufsiz := cpu.X[2], int(cpu.X[3])
		target, ok := r.resolveReadlink(p)
		if !ok {
			cpu.X[0] = negErr(eNOENT)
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

	case 71: // sendfile(out_fd, in_fd, offset_ptr, count)
		return callBionic("sendfile")

	case 79: // newfstatat(dirfd, pathname, statbuf, flags)
		if cpu.X[1] == 0 {
			cpu.X[0] = negErr(14) // EFAULT
			return nil
		}
		rawP := r.Mem.ReadCString(cpu.X[1])
		statbuf := cpu.X[2]
		statFlags := cpu.X[3]
		if rawP == "" {
			if (statFlags & 0x1000) != 0 { // AT_EMPTY_PATH -> fstat(dirfd)
				f := r.getFD(int32(cpu.X[0]))
				if f == nil {
					cpu.X[0] = negErr(eBADF)
					return nil
				}
				f.mu.Lock()
				fp, sz, isDir := f.Path, int64(len(f.Data)), f.IsDir
				f.mu.Unlock()
				writeAArch64Stat(statbuf, fp, sz, isDir)
				cpu.X[0] = 0
				return nil
			}
			cpu.X[0] = negErr(eNOENT)
			return nil
		}
		p := resolveAt(int32(cpu.X[0]), rawP)
		if r.Env != nil && r.Env.HW != nil && r.Env.HW.GetConfig().Device.HideRootAndEmulator && hwsim.IsSensitiveRootOrEmulatorPath(p) {
			cpu.X[0] = negErr(eNOENT)
			return nil
		}
		if r.Env != nil && r.Env.VFS != nil {
			if data, ok := r.Env.VFS.ReadFileView(p); ok {
				writeAArch64Stat(statbuf, p, int64(len(data)), false)
				cpu.X[0] = 0
				return nil
			}
			if ex, isDir := r.Env.VFS.Exists(p); ex {
				writeAArch64Stat(statbuf, p, 4096, isDir)
				cpu.X[0] = 0
				return nil
			}
		}
		cpu.X[0] = negErr(eNOENT)
		return nil

	case 80: // fstat(fd, statbuf)
		f := r.getFD(int32(cpu.X[0]))
		if f == nil {
			cpu.X[0] = negErr(eBADF)
			return nil
		}
		f.mu.Lock()
		fp, sz, isDir := f.Path, int64(len(f.Data)), f.IsDir
		f.mu.Unlock()
		writeAArch64Stat(cpu.X[1], fp, sz, isDir)
		cpu.X[0] = 0
		return nil

	case 93: // exit terminates the calling thread, without libc cleanup
		return r.requestPthreadExit(cpu, 0, false)
	case 94: // exit_group terminates the process
		return fmt.Errorf("guest syscall exit_group(%d)", int32(cpu.X[0]))

	case 96: // set_tid_address
		cpu.X[0] = cpu.ThreadID
		return nil

	case 98: // futex
		res, errno := r.doFutex(cpu.X[0], int32(cpu.X[1]), uint32(cpu.X[2]), cpu.X[3])
		if errno != 0 {
			cpu.X[0] = negErr(int64(errno))
		} else {
			cpu.X[0] = uint64(res)
		}
		return nil

	case 101: // nanosleep
		if req := cpu.X[0]; req != 0 {
			sec := int64(r.Mem.Read64(req))
			nsec := int64(r.Mem.Read64(req + 8))
			if sec > 0 || nsec > 0 {
				d := time.Duration(sec)*time.Second + time.Duration(nsec)*time.Nanosecond
				if d > 5*time.Second {
					d = 5 * time.Second
				}
				if guesttime.Sleep(d, r.closedCh) {
					cpu.X[0] = negErr(4) // EINTR
					return nil
				}
			} else {
				r.cooperativeYield()
			}
		} else {
			r.cooperativeYield()
		}
		cpu.X[0] = 0
		return nil

	case 113: // clock_gettime(clk_id, tp)
		clkID := int(cpu.X[0])
		if tp := cpu.X[1]; tp != 0 {
			switch clkID {
			case 1, 4, 6, 7: // CLOCK_MONOTONIC / BOOTTIME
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
		return nil

	case 114: // clock_getres
		if tp := cpu.X[1]; tp != 0 {
			r.Mem.Write64(tp, 0)
			r.Mem.Write64(tp+8, 1)
		}
		cpu.X[0] = 0
		return nil

	case 117: // ptrace
		cpu.X[0] = negErr(ePERM)
		return nil

	case 129, 130, 131: // kill, tkill, tgkill
		cpu.X[0] = 0
		return nil

	case 134: // rt_sigaction
		cpu.X[0] = 0
		return nil
	case 135: // rt_sigprocmask(how, set, oldset, sigsetsize)
		if cpu.X[2] != 0 {
			r.Mem.Write64(cpu.X[2], 0)
		}
		cpu.X[0] = 0
		return nil

	case 160: // uname
		if buf := cpu.X[0]; buf != 0 {
			_ = r.Mem.WriteBytes(buf, make([]byte, 65*6))
			writeField := func(idx uint64, s string) {
				_ = r.Mem.WriteBytes(buf+idx*65, append([]byte(s), 0))
			}
			writeField(0, "Linux")
			writeField(1, "localhost")
			writeField(2, "6.1.75-android14-11-g2a8f4c1")
			writeField(3, "#1 SMP PREEMPT Thu Aug 1 12:00:00 UTC 2024")
			writeField(4, "aarch64")
		}
		cpu.X[0] = 0
		return nil

	case 167: // prctl
		cpu.X[0] = 0
		return nil

	case 169: // gettimeofday(tv, tz)
		if tv := cpu.X[0]; tv != 0 {
			now := time.Now()
			r.Mem.Write64(tv, uint64(now.Unix()))
			r.Mem.Write64(tv+8, uint64(now.Nanosecond()/1000))
		}
		cpu.X[0] = 0
		return nil

	case 172: // getpid
		cpu.X[0] = 4821
		return nil
	case 173: // getppid
		cpu.X[0] = 1024
		return nil
	case 174, 175, 176, 177: // getuid, geteuid, getgid, getegid
		cpu.X[0] = 10214
		return nil
	case 178: // gettid
		if cpu.ThreadID != 0 {
			cpu.X[0] = cpu.ThreadID
		} else {
			cpu.X[0] = 4821
		}
		return nil

	case 198: // socket(domain, type, protocol)
		return callBionic("socket")
	case 199: // socketpair(domain, type, protocol, sv)
		return callBionic("socketpair")
	case 200: // bind(sockfd, addr, addrlen)
		return callBionic("bind")
	case 201: // listen(sockfd, backlog)
		return callBionic("listen")
	case 202: // accept(sockfd, addr, addrlen)
		return callBionic("accept")
	case 203: // connect(sockfd, addr, addrlen)
		return callBionic("connect")
	case 204: // getsockname(sockfd, addr, addrlen)
		return callBionic("getsockname")
	case 205: // getpeername(sockfd, addr, addrlen)
		return callBionic("getpeername")
	case 206: // sendto(sockfd, buf, len, flags, dest_addr, addrlen)
		return callBionic("sendto")
	case 207: // recvfrom(sockfd, buf, len, flags, src_addr, addrlen)
		return callBionic("recvfrom")
	case 208: // setsockopt(sockfd, level, optname, optval, optlen)
		return callBionic("setsockopt")
	case 209: // getsockopt(sockfd, level, optname, optval, optlen)
		return callBionic("getsockopt")
	case 210: // shutdown(sockfd, how)
		return callBionic("shutdown")
	case 211: // sendmsg(sockfd, msg, flags)
		return callBionic("sendmsg")
	case 212: // recvmsg(sockfd, msg, flags)
		return callBionic("recvmsg")
	case 242: // accept4(sockfd, addr, addrlen, flags)
		return callBionic("accept4")
	case 441: // epoll_pwait2(epfd, events, maxevents, timeout, sigmask, sigsetsize)
		return callBionic("epoll_pwait2")

	case 215: // munmap
		cpu.X[0] = negErr(int64(r.guestMunmap(cpu.X[0], cpu.X[1])))
		return nil
	case 220: // clone(flags, newsp, ptid, tls, ctid)
		cpu.X[0] = r.linuxClone(cpu, cpu.X[0], cpu.X[1], cpu.X[2], cpu.X[3], cpu.X[4])
		return nil

	case 260: // wait4(pid, wstatus, options, rusage)
		if cpu.X[1] != 0 {
			r.Mem.Write32(cpu.X[1], 0)
		}
		if int64(cpu.X[0]) > 0 {
			// keep existing cpu.X[0]
		} else {
			cpu.X[0] = negErr(10) // ECHILD
		}
		return nil

	case 261: // prlimit64(pid, resource, new_limit, old_limit)
		if cpu.X[3] != 0 {
			cur, max := ^uint64(0), ^uint64(0)
			switch cpu.X[1] {
			case 3: // RLIMIT_STACK
				cur, max = 8*1024*1024, 64*1024*1024
			case 7: // RLIMIT_NOFILE
				cur, max = 4096, 4096
			}
			r.Mem.Write64(cpu.X[3], cur)
			r.Mem.Write64(cpu.X[3]+8, max)
		}
		cpu.X[0] = 0
		return nil

	case 222: // mmap(addr, length, prot, flags, fd, offset)
		address, errno := r.guestMmap(cpu.X[0], cpu.X[1], uint32(cpu.X[2]), uint32(cpu.X[3]), int32(cpu.X[4]), int64(cpu.X[5]))
		cpu.X[0] = address
		if errno != 0 {
			cpu.X[0] = negErr(int64(errno))
		}
		return nil
	case 226: // mprotect(addr, len, prot)
		r.guestMprotect(cpu.X[0], cpu.X[1], uint32(cpu.X[2]))
		cpu.X[0] = 0
		return nil
	case 233: // madvise
		cpu.X[0] = 0
		return nil

	case 279: // memfd_create(uname, flags)
		name := "memfd"
		if cpu.X[0] != 0 {
			if s := r.Mem.ReadCString(cpu.X[0]); s != "" {
				name = s
			}
		}
		fd := r.allocFD(&VFSFile{Path: "/memfd:" + name, Data: []byte{}, Flags: 2})
		cpu.X[0] = uint64(fd)
		return nil

	case 278: // getrandom(buf, buflen, flags)
		buf, n := cpu.X[0], int(cpu.X[1])
		if n > 0 && n <= 1<<20 && buf != 0 {
			b := make([]byte, n)
			_, _ = rand.Read(b)
			_ = r.Mem.WriteBytes(buf, b)
		}
		cpu.X[0] = uint64(n)
		return nil

	case 291: // statx(dirfd, pathname, flags, mask, statxbuf)
		p := resolveAt(int32(cpu.X[0]), r.Mem.ReadCString(cpu.X[1]))
		if r.Env != nil && r.Env.HW != nil && r.Env.HW.GetConfig().Device.HideRootAndEmulator && hwsim.IsSensitiveRootOrEmulatorPath(p) {
			cpu.X[0] = negErr(eNOENT)
			return nil
		}
		if r.Env != nil && r.Env.VFS != nil {
			if data, ok := r.Env.VFS.ReadFileView(p); ok {
				writeAArch64Statx(cpu.X[4], p, int64(len(data)), false)
				cpu.X[0] = 0
				return nil
			}
			if ex, isDir := r.Env.VFS.Exists(p); ex {
				writeAArch64Statx(cpu.X[4], p, 4096, isDir)
				cpu.X[0] = 0
				return nil
			}
		}
		cpu.X[0] = negErr(eNOENT)
		return nil

	case 123: // sched_getaffinity(pid, cpusetsize, mask)
		sz := cpu.X[1]
		maskPtr := cpu.X[2]
		if maskPtr != 0 && sz >= 8 {
			if sl, ok := r.Mem.Slice(maskPtr, sz); ok {
				for i := range sl {
					sl[i] = 0
				}
				sl[0] = 0x01 // 1 online CPU (keeps embedded Go/Rust thread pools lean)
				cpu.X[0] = 8
				return nil
			}
		}
		cpu.X[0] = 8
		return nil

	case 124: // sched_yield()
		r.cooperativeYield()
		cpu.X[0] = 0
		return nil

	case 132: // sigaltstack(ss, old_ss)
		if old := cpu.X[1]; old != 0 {
			if sl, ok := r.Mem.Slice(old, 24); ok {
				for i := range sl {
					sl[i] = 0
				}
			}
		}
		cpu.X[0] = 0
		return nil

	case 232: // mincore(addr, length, vec)
		length := cpu.X[1]
		vecPtr := cpu.X[2]
		pages := (length + 4095) / 4096
		if vecPtr != 0 && pages > 0 && pages <= 65536 {
			if sl, ok := r.Mem.Slice(vecPtr, pages); ok {
				for i := range sl {
					sl[i] = 1
				}
			}
		}
		cpu.X[0] = 0
		return nil

	case 270, 271: // process_vm_readv / process_vm_writev(pid, local_iov, liovcnt, remote_iov, riovcnt, flags)
		isWrite := nr == 271
		localIov, liovcnt := cpu.X[1], cpu.X[2]
		remoteIov, riovcnt := cpu.X[3], cpu.X[4]
		if liovcnt > 1024 || riovcnt > 1024 {
			cpu.X[0] = negErr(eINVAL)
			return nil
		}
		var li, ri uint64
		var loff, roff uint64
		var total uint64
		for li < liovcnt && ri < riovcnt {
			lBase := r.Mem.Read64(localIov + li*16)
			lLen := r.Mem.Read64(localIov + li*16 + 8)
			rBase := r.Mem.Read64(remoteIov + ri*16)
			rLen := r.Mem.Read64(remoteIov + ri*16 + 8)
			if loff >= lLen {
				li++
				loff = 0
				continue
			}
			if roff >= rLen {
				ri++
				roff = 0
				continue
			}
			chunk := lLen - loff
			if remR := rLen - roff; remR < chunk {
				chunk = remR
			}
			lSl, lok := r.Mem.Slice(lBase+loff, chunk)
			rSl, rok := r.Mem.Slice(rBase+roff, chunk)
			if !lok || !rok {
				if total == 0 {
					cpu.X[0] = negErr(14) // EFAULT
					return nil
				}
				break
			}
			if isWrite {
				copy(rSl, lSl)
			} else {
				copy(lSl, rSl)
			}
			total += chunk
			loff += chunk
			roff += chunk
		}
		cpu.X[0] = total
		return nil

	case 277: // seccomp(operation, flags, args)
		if cpu.X[0] == seccompSetModeFilter {
			if err := r.installSeccompFilter(cpu.X[2]); err != nil {
				cpu.X[0] = negErr(eINVAL)
				return nil
			}
		}
		cpu.X[0] = 0
		return nil

	default:
		key := fmt.Sprintf("svc:%d", nr)
		r.mu.Lock()
		logged := r.unimplLogged[key]
		r.unimplLogged[key] = true
		r.mu.Unlock()
		if !logged {
			r.log("[svc-unimpl] Linux AArch64 syscall nr=%d (X0=0x%x X1=0x%x PC=0x%x)", nr, cpu.X[0], cpu.X[1], cpu.PC)
		}
		cpu.X[0] = negErr(eNOSYS)
		return nil
	}
}

// statMetaForPath returns consistent Linux device, uid/gid, and inode metadata shared by stat/fstat/fstatat/statx.
func (r *Runtime) statMetaForPath(p string) (devMaj, devMin, uid, gid uint32, ino uint64) {
	cp := path.Clean(p)
	switch {
	case cp == "/sys" || strings.HasPrefix(cp, "/sys/"):
		devMaj, devMin, uid, gid = 0, 20, 0, 0
	case cp == "/proc" || strings.HasPrefix(cp, "/proc/"):
		devMaj, devMin, uid, gid = 0, 4, 0, 0
	case cp == "/dev" || strings.HasPrefix(cp, "/dev/"):
		devMaj, devMin, uid, gid = 0, 5, 0, 0
	case cp == "/system" || strings.HasPrefix(cp, "/system/") || cp == "/etc" || strings.HasPrefix(cp, "/etc/") || cp == "/system_ext" || strings.HasPrefix(cp, "/system_ext/") || cp == "/product" || strings.HasPrefix(cp, "/product/") || cp == "/apex" || strings.HasPrefix(cp, "/apex/") || cp == "/bin" || cp == "/sbin" || cp == "/":
		devMaj, devMin, uid, gid = 253, 0, 0, 0
	case cp == "/vendor" || strings.HasPrefix(cp, "/vendor/") || cp == "/odm" || strings.HasPrefix(cp, "/odm/"):
		devMaj, devMin, uid, gid = 253, 1, 0, 0
	case cp == "/storage" || strings.HasPrefix(cp, "/storage/") || cp == "/sdcard" || strings.HasPrefix(cp, "/sdcard/"):
		devMaj, devMin, uid, gid = 0, 65, 0, 1028
	case cp == "/data" || cp == "/data/data" || cp == "/data/user" || cp == "/data/user/0" || cp == "/data/app" || strings.HasPrefix(cp, "/data/app/") || cp == "/data/local" || cp == "/data/local/tmp":
		devMaj, devMin, uid, gid = 253, 2, 1000, 1000
	default:
		devMaj, devMin, uid, gid = 253, 2, 10214, 10214
	}
	switch cp {
	case "/sys", "/proc":
		ino = 1 // Linux KERNFS_ROOT_INO / PROC_ROOT_INO
	case "/":
		ino = 2 // Linux EXT4_ROOT_INO
	default:
		var h uint64 = 14695981039346656037
		for i := 0; i < len(cp); i++ {
			h ^= uint64(cp[i])
			h *= 1099511628211
		}
		ino = (h & 0x7fffffff) | 4
	}
	return
}

// statTimesForPath returns deterministic, realistic timestamps consistent across stat/lstat/fstat/statx.
func (r *Runtime) statTimesForPath(p string) (aSec uint64, aNsec uint32, bSec uint64, bNsec uint32, mSec uint64, mNsec uint32, cSec uint64, cNsec uint32) {
	base := uint64(r.bootMonoStart.Unix())
	if base < 1700000000 {
		base = 1735689600
	}
	bSec = base - 86400*45
	mSec = base - 43200
	cSec = base - 43200
	aSec = base - 60
	aNsec = 123456789
	bNsec = 234567890
	mNsec = 456789012
	cNsec = 345678901
	if r.Env != nil && r.Env.VFS != nil && p != "" {
		if ms := r.Env.VFS.ModTimeMilli(p); ms > 0 {
			mSec = uint64(ms / 1000)
			mNsec = uint32((ms % 1000) * 1_000_000)
			cSec = mSec
			cNsec = mNsec
		}
	}
	return
}

// statfsPathValid checks whether path p exists on the emulated Android filesystem.
func (r *Runtime) statfsPathValid(p string) bool {
	if p == "" {
		return false
	}
	if r.Env != nil && r.Env.HW != nil && r.Env.HW.GetConfig().Device.HideRootAndEmulator && hwsim.IsSensitiveRootOrEmulatorPath(p) {
		return false
	}
	cp := path.Clean(p)
	if r.Env != nil && r.Env.VFS != nil {
		if ex, _ := r.Env.VFS.Exists(cp); ex {
			return true
		}
	}
	switch cp {
	case "/", "/system", "/system/bin", "/system/lib64", "/system/etc", "/system/framework",
		"/vendor", "/product", "/system_ext", "/odm", "/apex", "/etc",
		"/data", "/data/data", "/data/user", "/data/user/0", "/data/app",
		"/storage", "/storage/emulated", "/storage/emulated/0", "/sdcard",
		"/proc", "/sys", "/dev", "/tmp":
		return true
	}
	return false
}

// writeAArch64Statfs writes a realistic Linux AArch64 120-byte struct statfs for path p.
func (r *Runtime) writeAArch64Statfs(buf uint64, p string) {
	if buf == 0 {
		return
	}
	_ = r.Mem.WriteBytes(buf, make([]byte, 120))
	cp := path.Clean(p)
	var fType uint64 = 0xf2f52010 // F2FS_SUPER_MAGIC (/data default)
	var blocks uint64 = 32 * 1024 * 1024
	var bfree uint64 = 18 * 1024 * 1024
	var fsid0 uint32 = 0x3a7b9104
	var fsid1 uint32 = 0x5c2e8812
	var fFlags uint64 = 0x1026 // ST_VALID | ST_NOATIME | ST_NOSUID | ST_NODEV
	switch {
	case cp == "/sys" || strings.HasPrefix(cp, "/sys/"):
		fType, blocks, bfree = 0x62656572, 0, 0               // SYSFS_MAGIC
		fsid0, fsid1, fFlags = 0x00000014, 0x00000000, 0x102e // ST_VALID|ST_NOATIME|ST_NOSUID|ST_NODEV|ST_NOEXEC
	case cp == "/proc" || strings.HasPrefix(cp, "/proc/"):
		fType, blocks, bfree = 0x9fa0, 0, 0 // PROC_SUPER_MAGIC
		fsid0, fsid1, fFlags = 0x00000004, 0x00000000, 0x102e
	case cp == "/dev" || strings.HasPrefix(cp, "/dev/"):
		fType, blocks, bfree = 0x01021994, 1024*1024, 1020*1024 // TMPFS_MAGIC
		fsid0, fsid1, fFlags = 0x00000015, 0x00000000, 0x1022   // ST_VALID|ST_NOSUID|ST_NOATIME
	case cp == "/system" || strings.HasPrefix(cp, "/system/") || cp == "/etc" || strings.HasPrefix(cp, "/etc/") || cp == "/product" || strings.HasPrefix(cp, "/product/") || cp == "/system_ext" || strings.HasPrefix(cp, "/system_ext/") || cp == "/odm" || strings.HasPrefix(cp, "/odm/") || cp == "/apex" || strings.HasPrefix(cp, "/apex/") || cp == "/":
		fType, blocks, bfree = 0xef53, 2*1024*1024, 256*1024  // EXT4_SUPER_MAGIC (read-only system partition)
		fsid0, fsid1, fFlags = 0x7142a101, 0x19d0f201, 0x1021 // ST_VALID | ST_NOATIME | ST_RDONLY
	case cp == "/vendor" || strings.HasPrefix(cp, "/vendor/"):
		fType, blocks, bfree = 0xef53, 512*1024, 64*1024      // EXT4_SUPER_MAGIC (read-only vendor partition)
		fsid0, fsid1, fFlags = 0x7142a102, 0x19d0f202, 0x1021 // ST_VALID | ST_NOATIME | ST_RDONLY
	case cp == "/storage" || strings.HasPrefix(cp, "/storage/") || cp == "/sdcard" || strings.HasPrefix(cp, "/sdcard/"):
		fType, blocks, bfree = 0x65735546, 32*1024*1024, 18*1024*1024 // FUSE_SUPER_MAGIC
		fsid0, fsid1, fFlags = 0x4b12c305, 0x8921a405, 0x102e         // ST_VALID|ST_NOSUID|ST_NODEV|ST_NOEXEC|ST_NOATIME
	}
	r.Mem.Write64(buf+0, fType)        // f_type
	r.Mem.Write64(buf+8, 4096)         // f_bsize
	r.Mem.Write64(buf+16, blocks)      // f_blocks
	r.Mem.Write64(buf+24, bfree)       // f_bfree
	r.Mem.Write64(buf+32, bfree)       // f_bavail
	r.Mem.Write64(buf+40, 8*1024*1024) // f_files
	r.Mem.Write64(buf+48, 7*1024*1024) // f_ffree
	r.Mem.Write32(buf+56, fsid0)       // f_fsid[0]
	r.Mem.Write32(buf+60, fsid1)       // f_fsid[1]
	r.Mem.Write64(buf+64, 255)         // f_namelen
	r.Mem.Write64(buf+72, 4096)        // f_frsize
	r.Mem.Write64(buf+80, fFlags)      // f_flags
}

// resolveReadlink resolves Linux /proc symlinks (/proc/self/exe, /proc/<pid>/exe,
// /proc/self/fd/<fd>, /proc/<pid>/fd/<fd>) to their canonical paths.
// isAppWritableAndroidPath enforces real non-rooted Android per-app sandbox write boundaries.
// Banking / anti-tamper / packer SDKs probe openat(..., O_CREAT|O_RDWR) against /system,
// /data/local/tmp, or OTHER apps' /data/data/<other_pkg> directories to detect root/virtualization.
func isAppWritableAndroidPath(pkg, p string) bool {
	cp := path.Clean(p)
	if pkg != "" {
		if strings.HasPrefix(cp, "/data/user/0/"+pkg+"/") || cp == "/data/user/0/"+pkg ||
			strings.HasPrefix(cp, "/data/data/"+pkg+"/") || cp == "/data/data/"+pkg {
			return true
		}
	}
	for _, prefix := range []string{
		"/storage/",
		"/sdcard/",
		"/mnt/sdcard/",
		"/tmp/",
		"/dev/",
	} {
		if strings.HasPrefix(cp, prefix) {
			return true
		}
	}
	return false
}

func (r *Runtime) resolveReadlink(p string) (string, bool) {
	p = path.Clean(p)
	r.fdMu.Lock()
	if r.symlinks != nil {
		if target, ok := r.symlinks[p]; ok {
			r.fdMu.Unlock()
			return target, true
		}
	}
	r.fdMu.Unlock()
	switch p {
	case "/system/lib64/libc.so":
		return "/apex/com.android.runtime/lib64/bionic/libc.so", true
	case "/system/lib64/libdl.so":
		return "/apex/com.android.runtime/lib64/bionic/libdl.so", true
	case "/system/lib64/libm.so":
		return "/apex/com.android.runtime/lib64/bionic/libm.so", true
	}
	if !strings.HasPrefix(p, "/proc/") {
		return "", false
	}
	rest := strings.TrimPrefix(p, "/proc/")
	slash := strings.IndexByte(rest, '/')
	if slash <= 0 {
		return "", false
	}
	who, sub := rest[:slash], rest[slash+1:]
	if who != "self" {
		if _, err := strconv.Atoi(who); err != nil {
			return "", false
		}
	}
	if sub == "exe" {
		return "/system/bin/app_process64", true
	}
	if strings.HasPrefix(sub, "fd/") {
		fdNum, err := strconv.Atoi(strings.TrimPrefix(sub, "fd/"))
		if err != nil {
			return "", false
		}
		if f := r.getFD(int32(fdNum)); f != nil {
			if f.Path != "" {
				return f.Path, true
			}
			switch f.Kind {
			case "stdin", "stdout", "stderr":
				return "/dev/pts/0", true
			case "devnull":
				return "/dev/null", true
			case "urandom":
				return "/dev/urandom", true
			}
		}
	}
	return "", false
}
