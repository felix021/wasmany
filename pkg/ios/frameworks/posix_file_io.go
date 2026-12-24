package frameworks

import (
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	stdpath "path"
	"strings"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

const (
	darwinAccessMask = 3
	darwinWriteOnly  = 1
	darwinAppend     = 0x0008

	darwinEIO    = 5
	darwinENOMEM = 12
	darwinEFAULT = 14
	darwinEISDIR = 21
	darwinEFBIG  = 27
	darwinESPIPE = 29

	darwinMaxFileSize = 64 << 20
)

// Operations are serialized by the POSIX descriptor lock. A linked file uses
// the VFS as its backing store. An unlinked file survives through its open
// descriptors and must not write to a newly created file at the old path.
type darwinFileIO struct {
	env *Env
}

func (f *darwinFileIO) result(rt *objc.Runtime, value int64, errno uint32) {
	if errno != 0 {
		f.env.setDarwinErrno(errno)
		value = -1
	}
	rt.CPU.X[0] = uint64(value)
}

func darwinFileError(err error) uint32 {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, fs.ErrNotExist):
		return darwinENOENT
	case errors.Is(err, fs.ErrExist):
		return darwinEEXIST
	case errors.Is(err, fs.ErrPermission):
		return darwinEACCES
	case errors.Is(err, errFileIsDirectory):
		return darwinEISDIR
	case errors.Is(err, errFileNotDirectory):
		return 20 // ENOTDIR
	case errors.Is(err, fs.ErrInvalid):
		return darwinEINVAL
	default:
		return darwinEIO
	}
}

func (f *darwinFileIO) contents(ent *darwinFD) ([]byte, error) {
	if data := ent.unlinked; data != nil {
		return *data, nil
	}
	return f.linkedContents(ent.path)
}

func (f *darwinFileIO) linkedContents(path string) ([]byte, error) {
	v := f.env.VFS
	if v.HostRoot != "" {
		return v.readFile(path)
	}
	v.mu.RLock()
	if data, ok := v.Files[path]; ok {
		v.mu.RUnlock()
		return data, nil // Published VFS buffers are immutable.
	}
	hasLazy := v.lazyFiles[path] != nil
	v.mu.RUnlock()
	if hasLazy {
		b, _, err := v.materializeLazy(path)
		if err != nil {
			return nil, err
		}
		return b, nil
	}
	return nil, fs.ErrNotExist
}

func (f *darwinFileIO) size(ent *darwinFD) (int64, error) {
	if data := ent.unlinked; data != nil {
		return int64(len(*data)), nil
	}
	v := f.env.VFS
	v.mu.RLock()
	if sz, ok := v.lazySizes[ent.path]; ok {
		v.mu.RUnlock()
		return int64(sz), nil
	}
	v.mu.RUnlock()
	if v.HostRoot != "" {
		info, err := os.Stat(v.HostPath(ent.path))
		if err != nil {
			return 0, err
		}
		return info.Size(), nil
	}
	data, err := f.linkedContents(ent.path)
	return int64(len(data)), err
}

func (f *darwinFileIO) readAt(ent *darwinFD, offset, count int64) ([]byte, error) {
	if v := f.env.VFS; v.HostRoot != "" && ent.unlinked == nil {
		file, err := os.Open(v.HostPath(ent.path))
		if errors.Is(err, os.ErrNotExist) {
			if _, hadLazy, lerr := v.materializeLazy(ent.path); hadLazy {
				if lerr != nil {
					return nil, lerr
				}
				file, err = os.Open(v.HostPath(ent.path))
			}
		}
		if err != nil {
			return nil, err
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || offset >= info.Size() {
			return nil, err
		}
		// Bound the temporary buffer even if a large read crosses guest mappings.
		data := make([]byte, min(count, info.Size()-offset, darwinMaxFileSize))
		n, err := file.ReadAt(data, offset)
		if errors.Is(err, io.EOF) {
			err = nil
		}
		return data[:n], err
	}
	data, err := f.contents(ent)
	if err != nil || offset >= int64(len(data)) {
		return nil, err
	}
	return data[offset : offset+min(count, int64(len(data))-offset)], nil
}

func (f *darwinFileIO) update(ent *darwinFD, mutate func([]byte) ([]byte, uint32)) uint32 {
	if detached := ent.unlinked; detached != nil {
		data, errno := mutate(*detached)
		if errno == 0 {
			*detached = data
		}
		return errno
	}
	v := f.env.VFS
	v.changeMu.Lock()
	defer v.changeMu.Unlock()
	data, err := f.linkedContents(ent.path)
	if err != nil {
		return darwinFileError(err)
	}
	next, errno := mutate(data)
	if errno != 0 {
		return errno
	}
	v.mu.Lock()
	err = v.writeLocked(ent.path, next, fileWriteOptions{})
	v.mu.Unlock()
	if err == nil && v.OnChange != nil {
		v.OnChange("write", ent.path, next)
	}
	return darwinFileError(err)
}

func (f *darwinFileIO) transfer(rt *objc.Runtime, ent *darwinFD, write, positioned bool) {
	buf, count := rt.CPU.X[1], rt.CPU.X[2]
	fail := func(errno uint32) { f.result(rt, 0, errno) }
	if ent == nil {
		fail(darwinEBADF)
		return
	}
	if ent.kind == "dir" {
		fail(darwinEISDIR)
		return
	}
	if ent.kind != "file" {
		fail(darwinESPIPE)
		return
	}
	access := ent.flags & darwinAccessMask
	if write && access == 0 || !write && access == darwinWriteOnly {
		fail(darwinEBADF)
		return
	}
	offset := ent.pos
	if positioned {
		offset = int64(rt.CPU.X[3])
	}
	if offset < 0 || count > math.MaxInt32 {
		fail(darwinEINVAL)
		return
	}
	if count == 0 {
		f.result(rt, 0, 0)
		return
	}
	if !write {
		data, err := f.readAt(ent, offset, int64(count))
		if err != nil {
			fail(darwinFileError(err))
			return
		}
		if len(data) != 0 && !rt.Mem.WriteBytes(buf, data) {
			fail(darwinEFAULT)
			return
		}
		if !positioned {
			ent.pos += int64(len(data))
		}
		f.result(rt, int64(len(data)), 0)
		return
	}
	if count > darwinMaxFileSize {
		fail(darwinEFBIG)
		return
	}
	input, ok := rt.Mem.Slice(buf, count)
	if !ok {
		input = rt.Mem.ReadBytes(buf, count)
		if input == nil {
			fail(darwinEFAULT)
			return
		}
	}
	f.writeAt(rt, ent, input, offset, positioned)
}

func (f *darwinFileIO) writeAt(rt *objc.Runtime, ent *darwinFD, input []byte, offset int64, positioned bool) {
	count := int64(len(input))
	if ent.flags&darwinAccessMask == 0 {
		f.result(rt, 0, darwinEBADF)
		return
	}
	appendToEnd := !positioned && ent.flags&darwinAppend != 0
	if count > darwinMaxFileSize || !appendToEnd && offset > math.MaxInt64-count {
		f.result(rt, 0, darwinEFBIG)
		return
	}
	errno := f.update(ent, func(data []byte) ([]byte, uint32) {
		if appendToEnd {
			offset = int64(len(data))
		}
		end := offset + count
		if end > max(darwinMaxFileSize, int64(len(data))) {
			return nil, darwinEFBIG
		}
		next := make([]byte, max(end, int64(len(data))))
		copy(next, data)
		copy(next[offset:], input)
		return next, 0
	})
	if errno == 0 && !positioned {
		ent.pos = offset + count
	}
	f.result(rt, count, errno)
}

func (f *darwinFileIO) seek(rt *objc.Runtime, ent *darwinFD) {
	if ent == nil {
		f.result(rt, 0, darwinEBADF)
		return
	}
	if ent.kind != "file" {
		f.result(rt, 0, darwinESPIPE)
		return
	}
	delta := int64(rt.CPU.X[1])
	var base int64
	switch int32(rt.CPU.X[2]) {
	case 0:
	case 1:
		base = ent.pos
	case 2:
		size, err := f.size(ent)
		if err != nil {
			f.result(rt, 0, darwinFileError(err))
			return
		}
		base = size
	default:
		f.result(rt, 0, darwinEINVAL)
		return
	}
	if delta < -base || delta > math.MaxInt64-base {
		f.result(rt, 0, darwinEINVAL)
		return
	}
	ent.pos = base + delta
	f.result(rt, ent.pos, 0)
}

func (f *darwinFileIO) truncate(rt *objc.Runtime, ent *darwinFD) {
	if ent == nil || ent.kind != "file" || ent.flags&darwinAccessMask == 0 {
		f.result(rt, 0, darwinEBADF)
		return
	}
	length := int64(rt.CPU.X[1])
	if length < 0 {
		f.result(rt, 0, darwinEINVAL)
		return
	}
	errno := f.update(ent, func(data []byte) ([]byte, uint32) {
		if length > max(darwinMaxFileSize, int64(len(data))) {
			return nil, darwinEFBIG
		}
		next := make([]byte, length)
		copy(next, data)
		return next, 0
	})
	f.result(rt, 0, errno)
}

func (f *darwinFileIO) open(rt *objc.Runtime, path string, flags int32) {
	const (
		oCreat = 0x0200
		oTrunc = 0x0400
		oExcl  = 0x0800
	)
	v := f.env.VFS
	if v == nil || path == "" {
		f.result(rt, 0, darwinENOENT)
		return
	}
	if flags&darwinAccessMask == darwinAccessMask {
		f.result(rt, 0, darwinEINVAL)
		return
	}
	if cleanDev := stdpath.Clean(path); cleanDev == "/dev/urandom" || cleanDev == "/dev/random" {
		rt.CPU.X[0] = uint64(f.env.allocPosixFDLocked(&darwinFD{kind: "urandom", path: cleanDev, flags: flags}))
		return
	}
	path = v.clean(path)
	exists, isDir := v.Exists(path)
	exclusive := flags&(oCreat|oExcl) == oCreat|oExcl
	if exists && exclusive {
		f.result(rt, 0, darwinEEXIST)
		return
	}
	if isDir {
		if flags&darwinAccessMask != 0 || flags&oTrunc != 0 {
			f.result(rt, 0, darwinEISDIR)
			return
		}
		rt.CPU.X[0] = uint64(f.env.allocPosixFDLocked(&darwinFD{kind: "dir", path: path, flags: flags}))
		return
	}
	if !exists && flags&oCreat == 0 {
		f.result(rt, 0, darwinENOENT)
		return
	}
	if !exists || flags&oTrunc != 0 {
		err := v.storeFile(path, nil, fileWriteOptions{parents: true, notify: true, exclusive: exclusive})
		if err != nil {
			f.result(rt, 0, darwinFileError(err))
			return
		}
	}
	rt.CPU.X[0] = uint64(f.env.allocPosixFDLocked(&darwinFD{kind: "file", path: path, flags: flags}))
}

func (f *darwinFileIO) markUnlinked(path string, data []byte) {
	for _, ent := range f.env.posixFDs {
		if ent.path == path && ent.kind == "file" {
			ent.path = ""
			ent.unlinked = &data
		}
	}
}

func (f *darwinFileIO) unlink(path string) error {
	v := f.env.VFS
	if v == nil || path == "" {
		return fs.ErrNotExist
	}
	path = v.clean(path)
	data, _ := f.linkedContents(path)
	if err := v.removeItem(path, true); err != nil {
		return err
	}
	f.markUnlinked(path, data)
	return nil
}

func (f *darwinFileIO) rename(oldPath, newPath string) error {
	v := f.env.VFS
	if v == nil || oldPath == "" || newPath == "" {
		return fs.ErrNotExist
	}
	oldPath, newPath = v.clean(oldPath), v.clean(newPath)
	if oldPath == newPath {
		if exists, _ := v.Exists(oldPath); !exists {
			return fs.ErrNotExist
		}
		return nil
	}
	if err := v.moveItem(oldPath, newPath); errors.Is(err, fs.ErrExist) {
		if err := f.replaceFile(oldPath, newPath); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	for _, ent := range f.env.posixFDs {
		if ent.path == oldPath || strings.HasPrefix(ent.path, oldPath+"/") {
			ent.path = newPath + strings.TrimPrefix(ent.path, oldPath)
		}
	}
	return nil
}

func (f *darwinFileIO) replaceFile(oldPath, newPath string) error {
	v := f.env.VFS
	v.changeMu.Lock()
	defer v.changeMu.Unlock()
	if _, isDir := v.Exists(oldPath); isDir {
		return errFileNotDirectory
	}
	if _, isDir := v.Exists(newPath); isDir {
		return errFileIsDirectory
	}
	data, err := f.linkedContents(oldPath)
	if err != nil {
		return err
	}
	replaced, err := f.linkedContents(newPath)
	if err != nil {
		return err
	}
	v.mu.Lock()
	if v.HostRoot != "" {
		err = os.Rename(v.HostPath(oldPath), v.HostPath(newPath))
	}
	if err == nil {
		v.Files[newPath] = data
		delete(v.Files, oldPath)
	}
	v.mu.Unlock()
	if err == nil {
		f.markUnlinked(newPath, replaced)
		if v.OnChange != nil {
			v.OnChange("write", newPath, data)
			v.OnChange("remove", oldPath, nil)
		}
	}
	return err
}

func (f *darwinFileIO) statFS(rt *objc.Runtime, ent *darwinFD) {
	if ent == nil || ent.kind != "file" && ent.kind != "dir" {
		f.result(rt, 0, darwinEBADF)
		return
	}
	// Darwin's arm64 statfs uses the 64-bit inode layout.
	var data [2168]byte
	le := binary.LittleEndian
	le.PutUint32(data[0:], 4096)
	le.PutUint32(data[4:], 4096)
	le.PutUint64(data[8:], 16*1024*1024)
	le.PutUint64(data[16:], 8*1024*1024)
	le.PutUint64(data[24:], 8*1024*1024)
	le.PutUint32(data[48:], 1)      // f_fsid
	le.PutUint32(data[64:], 0x1000) // MNT_LOCAL
	copy(data[72:], "wasmany")
	copy(data[88:], "/")
	copy(data[1112:], "wasmany")
	if !rt.Mem.WriteBytes(rt.CPU.X[1], data[:]) {
		f.result(rt, 0, darwinEFAULT)
		return
	}
	f.result(rt, 0, 0)
}
