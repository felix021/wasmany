package elfjni

import (
	"path"
	"sync"
	"time"
)

// POSIX flock(2) operation flags (Linux & Darwin compatible values).
const (
	flockSH = 1 // LOCK_SH
	flockEX = 2 // LOCK_EX
	flockNB = 4 // LOCK_NB
	flockUN = 8 // LOCK_UN
)

// Linux AArch64 fcntl(2) record-lock constants.
const (
	linuxFGetLK    = 5
	linuxFSetLK    = 6
	linuxFSetLKW   = 7
	linuxFOFDGetLK = 36
	linuxFOFDSetLK = 37
	linuxFOFDSetLKW = 38

	linuxFRdLck = 0
	linuxFWrLck = 1
	linuxFUnlck = 2
)

type posixByteLock struct {
	fd    int32
	pid   int32
	ltype int16 // 0=F_RDLCK, 1=F_WRLCK
	start int64
	end   int64 // exclusive; -1 means to EOF
}

func rangesOverlap(s1, e1, s2, e2 int64) bool {
	if e1 >= 0 && e1 <= s2 {
		return false
	}
	if e2 >= 0 && e2 <= s1 {
		return false
	}
	return true
}

type fileLockTable struct {
	mu      sync.Mutex
	wakeCh  chan struct{}
	flocks  map[string]map[int32]int       // normPath -> fd -> flockSH|flockEX
	byteLks map[string][]posixByteLock     // normPath -> active byte-range locks
}

func newFileLockTable() *fileLockTable {
	return &fileLockTable{
		wakeCh:  make(chan struct{}),
		flocks:  make(map[string]map[int32]int),
		byteLks: make(map[string][]posixByteLock),
	}
}

func (t *fileLockTable) notifyLocked() {
	close(t.wakeCh)
	t.wakeCh = make(chan struct{})
}

func (t *fileLockTable) normLockKey(p string, fd int32) string {
	if p == "" {
		return ""
	}
	return path.Clean(p)
}

// Flock applies or removes an advisory BSD flock(2) on (fd, filePath).
// Returns 0 on success or a positive Linux errno (EINVAL, EAGAIN).
func (t *fileLockTable) Flock(fd int32, filePath string, op int, closedCh <-chan struct{}) int32 {
	if t == nil {
		return 0
	}
	mode := op & (flockSH | flockEX | flockUN)
	nonBlock := (op & flockNB) != 0
	if mode != flockSH && mode != flockEX && mode != flockUN {
		return errEINVAL
	}
	key := t.normLockKey(filePath, fd)
	if key == "" {
		return 0
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		t.mu.Lock()
		if mode == flockUN {
			if m := t.flocks[key]; m != nil {
				delete(m, fd)
				if len(m) == 0 {
					delete(t.flocks, key)
				}
				t.notifyLocked()
			}
			t.mu.Unlock()
			return 0
		}
		conflict := false
		if m := t.flocks[key]; m != nil {
			for otherFD, otherMode := range m {
				if otherFD == fd {
					continue
				}
				if mode == flockEX || otherMode == flockEX {
					conflict = true
					break
				}
			}
		}
		if !conflict {
			if t.flocks[key] == nil {
				t.flocks[key] = make(map[int32]int)
			}
			t.flocks[key][fd] = mode
			t.notifyLocked()
			t.mu.Unlock()
			return 0
		}
		ch := t.wakeCh
		t.mu.Unlock()

		if nonBlock {
			return errEAGAIN
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			return errEAGAIN
		}
		select {
		case <-ch:
		case <-closedCh:
			return errEINTR
		case <-time.After(rem):
			return errEAGAIN
		}
	}
}

// FcntlLock handles F_GETLK / F_SETLK / F_SETLKW (and OFD variants) for Linux AArch64 struct flock.
// Returns (conflictLockOrNil, errno).
func (t *fileLockTable) FcntlLock(fd int32, filePath string, cmd int32, ltype int16, start, length int64, pid int32, closedCh <-chan struct{}) (*posixByteLock, int32) {
	if t == nil || filePath == "" {
		return nil, 0
	}
	key := path.Clean(filePath)
	if start < 0 {
		return nil, errEINVAL
	}
	var end int64 = -1
	if length > 0 {
		end = start + length
	} else if length < 0 {
		end = start
		start += length
		if start < 0 {
			return nil, errEINVAL
		}
	}
	isGet := cmd == linuxFGetLK || cmd == linuxFOFDGetLK
	isWait := cmd == linuxFSetLKW || cmd == linuxFOFDSetLKW
	isOFD := cmd == linuxFOFDGetLK || cmd == linuxFOFDSetLK || cmd == linuxFOFDSetLKW
	deadline := time.Now().Add(2 * time.Second)

	for {
		t.mu.Lock()
		existing := t.byteLks[key]
		if ltype == linuxFUnlck && !isGet {
			if len(existing) > 0 {
				kept := existing[:0]
				changed := false
				for _, lk := range existing {
					if lk.fd != fd || !rangesOverlap(lk.start, lk.end, start, end) {
						kept = append(kept, lk)
						continue
					}
					changed = true
					// Split partially unlocked ranges
					if lk.start < start {
						kept = append(kept, posixByteLock{fd: lk.fd, pid: lk.pid, ltype: lk.ltype, start: lk.start, end: start})
					}
					if end >= 0 && (lk.end < 0 || lk.end > end) {
						kept = append(kept, posixByteLock{fd: lk.fd, pid: lk.pid, ltype: lk.ltype, start: end, end: lk.end})
					}
				}
				if len(kept) == 0 {
					delete(t.byteLks, key)
				} else {
					t.byteLks[key] = kept
				}
				if changed {
					t.notifyLocked()
				}
			}
			t.mu.Unlock()
			return nil, 0
		}

		var blocker *posixByteLock
		for i := range existing {
			lk := existing[i]
			if lk.fd == fd || (!isOFD && lk.pid == pid) {
				continue
			}
			if !rangesOverlap(lk.start, lk.end, start, end) {
				continue
			}
			if ltype == linuxFWrLck || lk.ltype == linuxFWrLck {
				cp := lk
				blocker = &cp
				break
			}
		}

		if isGet {
			t.mu.Unlock()
			return blocker, 0
		}

		if blocker == nil {
			// Remove overlapping locks held by the same fd before adding new lock.
			kept := make([]posixByteLock, 0, len(existing)+1)
			for _, lk := range existing {
				if lk.fd == fd && rangesOverlap(lk.start, lk.end, start, end) {
					continue
				}
				kept = append(kept, lk)
			}
			kept = append(kept, posixByteLock{fd: fd, pid: pid, ltype: ltype, start: start, end: end})
			t.byteLks[key] = kept
			t.notifyLocked()
			t.mu.Unlock()
			return nil, 0
		}

		ch := t.wakeCh
		t.mu.Unlock()

		if !isWait {
			return nil, errEAGAIN
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			return nil, errEAGAIN
		}
		select {
		case <-ch:
		case <-closedCh:
			return nil, errEINTR
		case <-time.After(rem):
			return nil, errEAGAIN
		}
	}
}

// ReleaseFD releases all flock and fcntl byte-range locks held by fd.
func (t *fileLockTable) ReleaseFD(fd int32) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	changed := false
	for k, m := range t.flocks {
		if _, ok := m[fd]; ok {
			delete(m, fd)
			if len(m) == 0 {
				delete(t.flocks, k)
			}
			changed = true
		}
	}
	for k, lks := range t.byteLks {
		kept := lks[:0]
		for _, lk := range lks {
			if lk.fd == fd {
				changed = true
				continue
			}
			kept = append(kept, lk)
		}
		if len(kept) == 0 {
			delete(t.byteLks, k)
		} else {
			t.byteLks[k] = kept
		}
	}
	if changed {
		t.notifyLocked()
	}
}

func (r *Runtime) ensureLocks() *fileLockTable {
	r.fdMu.Lock()
	defer r.fdMu.Unlock()
	if r.fileLocks == nil {
		r.fileLocks = newFileLockTable()
	}
	return r.fileLocks
}

func (r *Runtime) releaseFDLocks(fd int32) {
	r.fdMu.Lock()
	tbl := r.fileLocks
	r.fdMu.Unlock()
	if tbl != nil {
		tbl.ReleaseFD(fd)
	}
}

// doFcntlLock handles Linux AArch64 struct flock at flockPtr:
//
//	int16 l_type   (offset 0)
//	int16 l_whence (offset 2)
//	int64 l_start  (offset 8)
//	int64 l_len    (offset 16)
//	int32 l_pid    (offset 24)
func (r *Runtime) doFcntlLock(fd int32, f *VFSFile, cmd int32, flockPtr uint64) int32 {
	if flockPtr == 0 {
		return errEINVAL
	}
	ltype := int16(r.Mem.Read16(flockPtr + 0))
	lwhence := int16(r.Mem.Read16(flockPtr + 2))
	lstart := int64(r.Mem.Read64(flockPtr + 8))
	llen := int64(r.Mem.Read64(flockPtr + 16))

	f.mu.Lock()
	fp := f.Path
	baseOff := int64(0)
	switch lwhence {
	case 1: // SEEK_CUR
		baseOff = f.Offset
	case 2: // SEEK_END
		baseOff = int64(len(f.Data))
	}
	f.mu.Unlock()

	absStart := baseOff + lstart
	blocker, errno := r.ensureLocks().FcntlLock(fd, fp, cmd, ltype, absStart, llen, 1000, r.closedCh)
	if errno != 0 {
		return errno
	}
	if cmd == linuxFGetLK || cmd == linuxFOFDGetLK {
		if blocker == nil {
			r.Mem.Write16(flockPtr+0, linuxFUnlck)
		} else {
			r.Mem.Write16(flockPtr+0, uint16(blocker.ltype))
			r.Mem.Write16(flockPtr+2, 0) // SEEK_SET
			r.Mem.Write64(flockPtr+8, uint64(blocker.start))
			var blen int64
			if blocker.end >= 0 {
				blen = blocker.end - blocker.start
			}
			r.Mem.Write64(flockPtr+16, uint64(blen))
			r.Mem.Write32(flockPtr+24, uint32(blocker.pid))
		}
	}
	return 0
}
