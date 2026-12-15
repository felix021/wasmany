package elfjni

import (
	"testing"

	"github.com/felix021/wasmany/pkg/ios/mem"
)

func TestAppWritablePathAndDexFingerprint(t *testing.T) {
	if !isAppWritableAndroidPath("com.example.bank", "/data/user/0/com.example.bank/files/cache.dat") {
		t.Fatalf("expected app data path to be writable")
	}
	if isAppWritableAndroidPath("com.example.bank", "/system/bin/su") {
		t.Fatalf("expected /system path to be read-only")
	}
	if isAppWritableAndroidPath("com.example.bank", "/data/local/tmp/probe") {
		t.Fatalf("expected /data/local/tmp to be read-only")
	}

	buf := []byte("dex\n035\x00original-payload-bytes-for-fingerprint")
	h1 := dexContentFingerprint(buf)
	h2 := dexContentFingerprint(buf)
	if h1 != h2 {
		t.Fatalf("expected deterministic fingerprint")
	}
	buf[len(buf)-1] ^= 0xff
	h3 := dexContentFingerprint(buf)
	if h1 == h3 {
		t.Fatalf("expected fingerprint to change when DEX bytes are patched in place")
	}
}

func TestStatfsReadOnlySystemAndDistinctFsid(t *testing.T) {
	r := &Runtime{Mem: mem.New()}
	if !r.statfsPathValid("/system") || !r.statfsPathValid("/data") {
		t.Fatalf("expected /system and /data to be valid statfs paths")
	}
	if r.statfsPathValid("/nonexistent/probe/path") {
		t.Fatalf("expected nonexistent path to fail statfsPathValid")
	}
	bufSys := r.Mem.Calloc(1, 128)
	bufData := r.Mem.Calloc(1, 128)
	r.writeAArch64Statfs(bufSys, "/system")
	r.writeAArch64Statfs(bufData, "/data")
	sysFlags := r.Mem.Read64(bufSys + 80)
	dataFlags := r.Mem.Read64(bufData + 80)
	if (sysFlags & 1) == 0 {
		t.Fatalf("expected /system f_flags to have ST_RDONLY (0x1), got 0x%x", sysFlags)
	}
	if (dataFlags & 1) != 0 {
		t.Fatalf("expected /data f_flags to be writable, got 0x%x", dataFlags)
	}
	if r.Mem.Read64(bufSys+56) == r.Mem.Read64(bufData+56) {
		t.Fatalf("expected /system and /data to have distinct f_fsid")
	}
}

func TestFlockAndFcntlByteRangeLocks(t *testing.T) {
	tbl := newFileLockTable()
	closed := make(chan struct{})

	if errno := tbl.Flock(10, "/data/test.lock", flockSH|flockNB, closed); errno != 0 {
		t.Fatalf("fd 10 LOCK_SH failed: %d", errno)
	}
	if errno := tbl.Flock(11, "/data/test.lock", flockSH|flockNB, closed); errno != 0 {
		t.Fatalf("fd 11 LOCK_SH failed: %d", errno)
	}
	if errno := tbl.Flock(12, "/data/test.lock", flockEX|flockNB, closed); errno != errEAGAIN {
		t.Fatalf("fd 12 LOCK_EX|LOCK_NB = %d, want EAGAIN (%d)", errno, errEAGAIN)
	}
	if errno := tbl.Flock(10, "/data/test.lock", flockUN, closed); errno != 0 {
		t.Fatalf("fd 10 LOCK_UN failed: %d", errno)
	}
	tbl.ReleaseFD(11)
	if errno := tbl.Flock(12, "/data/test.lock", flockEX|flockNB, closed); errno != 0 {
		t.Fatalf("fd 12 LOCK_EX after release failed: %d", errno)
	}
	if errno := tbl.Flock(13, "/data/test.lock", flockSH|flockNB, closed); errno != errEAGAIN {
		t.Fatalf("fd 13 LOCK_SH while EX held = %d, want EAGAIN", errno)
	}
	tbl.ReleaseFD(12)

	// fcntl OFD byte-range locks: fd 20 locks [0, 100), fd 21 checks F_OFD_GETLK and locks non-overlapping [100, 200)
	if _, errno := tbl.FcntlLock(20, "/data/db.sqlite", linuxFOFDSetLK, linuxFWrLck, 0, 100, 1000, closed); errno != 0 {
		t.Fatalf("fd 20 F_OFD_SETLK failed: %d", errno)
	}
	if blk, errno := tbl.FcntlLock(21, "/data/db.sqlite", linuxFOFDGetLK, linuxFWrLck, 50, 20, 1000, closed); errno != 0 || blk == nil || blk.fd != 20 {
		t.Fatalf("fd 21 F_OFD_GETLK expected conflict with fd 20, got blk=%v errno=%d", blk, errno)
	}
	if _, errno := tbl.FcntlLock(21, "/data/db.sqlite", linuxFOFDSetLK, linuxFWrLck, 100, 100, 1000, closed); errno != 0 {
		t.Fatalf("fd 21 non-overlapping F_OFD_SETLK failed: %d", errno)
	}
	if _, errno := tbl.FcntlLock(21, "/data/db.sqlite", linuxFOFDSetLK, linuxFWrLck, 50, 10, 1000, closed); errno != errEAGAIN {
		t.Fatalf("fd 21 overlapping F_OFD_SETLK = %d, want EAGAIN", errno)
	}
	// Classic POSIX F_SETLK within same PID does not self-conflict across fds
	if _, errno := tbl.FcntlLock(21, "/data/db.sqlite", linuxFSetLK, linuxFWrLck, 50, 10, 1000, closed); errno != 0 {
		t.Fatalf("fd 21 same-PID F_SETLK should not self-conflict, got %d", errno)
	}
	tbl.ReleaseFD(20)
	if _, errno := tbl.FcntlLock(21, "/data/db.sqlite", linuxFOFDSetLK, linuxFWrLck, 50, 10, 1000, closed); errno != 0 {
		t.Fatalf("fd 21 overlapping F_OFD_SETLK after fd 20 close failed: %d", errno)
	}
}
