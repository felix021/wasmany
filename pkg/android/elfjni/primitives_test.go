package elfjni

import (
	"encoding/binary"
	"testing"

	androidrt "github.com/felix021/wasmany/pkg/android/rt"
	androidvm "github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/ios/arm64"
)

func newTestELFRuntime(t *testing.T) *Runtime {
	t.Helper()
	v := androidvm.New()
	vfs := androidrt.NewVFS("")
	vfs.EnsurePackageDirs("com.example.app")
	env := androidrt.NewEnv(v, vfs)
	r := New(v, env)
	t.Cleanup(func() {
		r.Close()
		v.Close()
	})
	return r
}

func TestStatMetaStatfsAndReadlink(t *testing.T) {
	r := newTestELFRuntime(t)

	// Verify Linux kernel root inodes & distinct mounts
	_, _, sysUID, sysGID, sysIno := r.statMetaForPath("/sys")
	if sysUID != 0 || sysGID != 0 || sysIno != 1 {
		t.Fatalf("/sys meta = uid:%d gid:%d ino:%d, want 0:0 ino=1", sysUID, sysGID, sysIno)
	}
	_, _, procUID, _, procIno := r.statMetaForPath("/proc")
	if procUID != 0 || procIno != 1 {
		t.Fatalf("/proc meta = uid:%d ino:%d, want uid=0 ino=1", procUID, procIno)
	}
	_, _, rootUID, _, rootIno := r.statMetaForPath("/")
	if rootUID != 0 || rootIno != 2 {
		t.Fatalf("/ meta = uid:%d ino:%d, want uid=0 ino=2", rootUID, rootIno)
	}
	_, _, etcUID, _, _ := r.statMetaForPath("/etc")
	if etcUID != 0 {
		t.Fatalf("/etc uid = %d, want 0", etcUID)
	}
	_, _, dataUID, dataGID, _ := r.statMetaForPath("/data")
	if dataUID != 1000 || dataGID != 1000 {
		t.Fatalf("/data uid:gid = %d:%d, want 1000:1000", dataUID, dataGID)
	}

	// Verify deterministic timestamps across calls
	a1, an1, b1, bn1, m1, mn1, c1, cn1 := r.statTimesForPath("/storage/emulated/0")
	a2, an2, b2, bn2, m2, mn2, c2, cn2 := r.statTimesForPath("/storage/emulated/0")
	if a1 != a2 || an1 != an2 || b1 != b2 || bn1 != bn2 || m1 != m2 || mn1 != mn2 || c1 != c2 || cn1 != cn2 {
		t.Fatalf("statTimesForPath must be deterministic across stat/lstat/statx")
	}
	if b1 >= m1 || an1 == 0 || mn1 == 0 {
		t.Fatalf("expected realistic btime < mtime and non-zero nsec")
	}

	// Verify statfs filesystem magics
	buf := r.Mem.Calloc(1, 128)
	r.writeAArch64Statfs(buf, "/sys")
	if got := r.Mem.Read64(buf); got != 0x62656572 {
		t.Fatalf("statfs(/sys) f_type = 0x%x, want SYSFS_MAGIC 0x62656572", got)
	}
	r.writeAArch64Statfs(buf, "/etc")
	if got := r.Mem.Read64(buf); got != 0xef53 {
		t.Fatalf("statfs(/etc) f_type = 0x%x, want EXT4_SUPER_MAGIC 0xef53", got)
	}

	// Verify /proc/self/exe and /proc/self/fd/<fd> readlink
	if exe, ok := r.resolveReadlink("/proc/self/exe"); !ok || exe != "/system/bin/app_process64" {
		t.Fatalf("readlink(/proc/self/exe) = (%q, %v)", exe, ok)
	}
	fd := r.allocFD(&VFSFile{Path: "/data/user/0/com.example.app/files/test.dat"})
	if target, ok := r.resolveReadlink("/proc/self/fd/" + string(rune('0'+fd))); fd < 10 && (!ok || target != "/data/user/0/com.example.app/files/test.dat") {
		t.Fatalf("readlink(/proc/self/fd/%d) = (%q, %v)", fd, target, ok)
	}
}

func TestSeccompBPFAndReadOnlyProtection(t *testing.T) {
	r := newTestELFRuntime(t)

	// Install a minimal BPF program:
	//   0: LD W ABS 0        (load seccomp_data.nr)
	//   1: JMP JEQ K 291, +0, +1  (if nr == 291 -> TRAP, else ALLOW)
	//   2: RET K SECCOMP_RET_TRAP | 0x42
	//   3: RET K SECCOMP_RET_ALLOW
	prog := []struct {
		code uint16
		jt   uint8
		jf   uint8
		k    uint32
	}{
		{0x20, 0, 0, 0},
		{0x15, 0, 1, 291},
		{0x06, 0, 0, seccompRetTrap | 0x42},
		{0x06, 0, 0, seccompRetAllow},
	}
	insBuf := r.Mem.Calloc(uint64(len(prog)), 8)
	for i, ins := range prog {
		var raw [8]byte
		binary.LittleEndian.PutUint16(raw[0:2], ins.code)
		raw[2] = ins.jt
		raw[3] = ins.jf
		binary.LittleEndian.PutUint32(raw[4:8], ins.k)
		_ = r.Mem.WriteBytes(insBuf+uint64(i*8), raw[:])
	}
	fprog := r.Mem.Calloc(1, 16)
	r.Mem.Write16(fprog+0, uint16(len(prog)))
	r.Mem.Write64(fprog+8, insBuf)
	if err := r.installSeccompFilter(fprog); err != nil {
		t.Fatalf("installSeccompFilter failed: %v", err)
	}

	cpu := arm64.New(r.Mem, r.onTrap)
	cpu.X[8] = 291 // statx -> should TRAP with data 0x42
	if got := r.evalSeccomp(cpu); got != (seccompRetTrap | 0x42) {
		t.Fatalf("evalSeccomp(291) = 0x%x, want 0x%x", got, seccompRetTrap|0x42)
	}
	cpu.X[8] = 63 // read -> should ALLOW
	if got := r.evalSeccomp(cpu); got != seccompRetAllow {
		t.Fatalf("evalSeccomp(63) = 0x%x, want ALLOW", got)
	}

	// Verify Memory read-only region blocks stray writes to .text
	roBase := uint64(0x100400000)
	reg := r.Mem.Map(roBase, make([]byte, 4096), "test")
	reg.ROEnd = 2048
	copy(reg.Data[:4], []byte{0x1f, 0x20, 0x03, 0xd5}) // NOP
	r.Mem.Write32(roBase, 0xdeadbeef)
	if got := r.Mem.Read32(roBase); got != 0xd503201f {
		t.Fatalf("ROEnd failed to protect .text: got 0x%x", got)
	}
	r.Mem.Write32(roBase+2048, 0x12345678)
	if got := r.Mem.Read32(roBase + 2048); got != 0x12345678 {
		t.Fatalf("writable segment after ROEnd failed: got 0x%x", got)
	}
}
