package elfjni

import (
	"encoding/binary"
	"math/bits"
	"path/filepath"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

// buildRelocTestELF64 constructs a minimal AArch64 ET_DYN ELF64 with DT_NEEDED: libc.so
// and R_AARCH64_GLOB_DAT relocations for the provided symbol names at fixed GOT offsets.
func buildRelocTestELF64(neededLib string, syms []string) ([]byte, map[string]uint64) {
	const (
		ehdrSize = 64
		phdrSize = 56
		phnum    = 2
		codeOff  = 0x200
		strOff   = 0x280
		symOff   = 0x380
		relaOff  = 0x500
		dynOff   = 0x680
		gotOff   = 0x800
		totalLen = 0x1000
	)
	buf := make([]byte, totalLen)
	copy(buf[0:4], []byte{0x7f, 'E', 'L', 'F'})
	buf[4] = 2 // ELFCLASS64
	buf[5] = 1 // ELFDATA2LSB
	buf[6] = 1 // EV_CURRENT
	le := binary.LittleEndian
	le.PutUint16(buf[16:], 3)   // ET_DYN
	le.PutUint16(buf[18:], 183) // EM_AARCH64
	le.PutUint32(buf[20:], 1)
	le.PutUint64(buf[32:], ehdrSize)
	le.PutUint16(buf[52:], ehdrSize)
	le.PutUint16(buf[54:], phdrSize)
	le.PutUint16(buf[56:], phnum)
	le.PutUint32(buf[codeOff:], 0xd65f03c0) // RET

	strPos := 1
	addStr := func(s string) uint32 {
		off := uint32(strPos)
		copy(buf[strOff+strPos:], s)
		strPos += len(s) + 1
		return off
	}
	neededNameOff := addStr(neededLib)

	gotOffsets := make(map[string]uint64, len(syms))
	// Symbol 0 is STN_UNDEF; real symbols start at index 1.
	for i, name := range syms {
		symIdx := uint64(i + 1)
		sOff := symOff + int(symIdx)*24
		le.PutUint32(buf[sOff+0:], addStr(name))
		buf[sOff+4] = 0x12 // STB_GLOBAL | STT_FUNC
		buf[sOff+5] = 0
		le.PutUint16(buf[sOff+6:], 0) // SHN_UNDEF

		slotOff := uint64(gotOff + i*8)
		gotOffsets[name] = slotOff
		rOff := relaOff + i*24
		le.PutUint64(buf[rOff+0:], slotOff)
		le.PutUint64(buf[rOff+8:], (symIdx<<32)|257) // R_AARCH64_GLOB_DAT = 257
		le.PutUint64(buf[rOff+16:], 0)
	}

	putDyn := func(idx int, tag, val uint64) {
		off := dynOff + idx*16
		le.PutUint64(buf[off:], tag)
		le.PutUint64(buf[off+8:], val)
	}
	putDyn(0, 1, uint64(neededNameOff))      // DT_NEEDED
	putDyn(1, 5, strOff)                     // DT_STRTAB
	putDyn(2, 10, uint64(strPos))            // DT_STRSZ
	putDyn(3, 6, symOff)                     // DT_SYMTAB
	putDyn(4, 11, 24)                        // DT_SYMENT
	putDyn(5, 7, relaOff)                    // DT_RELA
	putDyn(6, 8, uint64(len(syms)*24))       // DT_RELASZ
	putDyn(7, 9, 24)                         // DT_RELAENT
	putDyn(8, 0, 0)                          // DT_NULL

	ph0 := buf[ehdrSize : ehdrSize+phdrSize]
	le.PutUint32(ph0[0:], 1) // PT_LOAD
	le.PutUint32(ph0[4:], 7) // RWX
	le.PutUint64(ph0[8:], 0)
	le.PutUint64(ph0[16:], 0)
	le.PutUint64(ph0[24:], 0)
	le.PutUint64(ph0[32:], totalLen)
	le.PutUint64(ph0[40:], totalLen)
	le.PutUint64(ph0[48:], 0x1000)

	ph1 := buf[ehdrSize+phdrSize : ehdrSize+2*phdrSize]
	le.PutUint32(ph1[0:], 2) // PT_DYNAMIC
	le.PutUint32(ph1[4:], 6)
	le.PutUint64(ph1[8:], dynOff)
	le.PutUint64(ph1[16:], dynOff)
	le.PutUint64(ph1[24:], dynOff)
	le.PutUint64(ph1[32:], 9*16)
	le.PutUint64(ph1[40:], 9*16)
	le.PutUint64(ph1[48:], 8)

	return buf, gotOffsets
}

func TestV068B1InitBionicEnvironNoOverflow(t *testing.T) {
	r := newTestELFRuntime(t)
	if r.initEnvpAddr == 0 {
		t.Fatal("initEnvpAddr is 0")
	}
	wantHome := "HOME=" + r.Env.VFS.DataDir
	gotHome := r.Mem.ReadCString(r.Mem.Read64(r.initEnvpAddr + 0))
	if gotHome != wantHome {
		t.Fatalf("envp[0] clobbered after initBionic auxv setup: got %q, want %q", gotHome, wantHome)
	}
	wantTmp := "TMPDIR=" + r.Env.VFS.DataDir + "/cache"
	if gotTmp := r.Mem.ReadCString(r.Mem.Read64(r.initEnvpAddr + 8)); gotTmp != wantTmp {
		t.Fatalf("envp[1] = %q, want %q", gotTmp, wantTmp)
	}
	if r.Mem.Read64(r.initEnvpAddr+32) != 0 {
		t.Fatalf("envp[4] NULL terminator = 0x%x, want 0", r.Mem.Read64(r.initEnvpAddr+32))
	}
	// Verify AT_HWCAP (16) == 0x3 and AT_NULL (0) terminator inside auxv following envp.
	foundHwcap := false
	foundNull := false
	for off := uint64(40); off <= 40+16*16; off += 16 {
		tag := r.Mem.Read64(r.initEnvpAddr + off)
		val := r.Mem.Read64(r.initEnvpAddr + off + 8)
		if tag == 16 {
			foundHwcap = true
			if val != 0x3 {
				t.Fatalf("initBionic auxv AT_HWCAP = 0x%x, want 0x3", val)
			}
		}
		if tag == 0 && val == 0 {
			foundNull = true
			break
		}
	}
	if !foundHwcap || !foundNull {
		t.Fatalf("initBionic auxv missing AT_HWCAP (%v) or AT_NULL (%v)", foundHwcap, foundNull)
	}
}

func TestV068B2SyntheticSysModsDoNotHijackLibcRelocationsOrLeafTraps(t *testing.T) {
	r := newTestELFRuntime(t)
	if r.HasLoadedLibraries() {
		t.Fatal("HasLoadedLibraries() must be false when only synthetic sysmods are registered")
	}

	syms := []string{"open64", "mmap64", "pread64", "memcpy", "__close"}
	elfBytes, gotOffs := buildRelocTestELF64("libc.so", syms)
	if err := r.LoadLibrary("libv068_reloc_test.so", elfBytes); err != nil {
		t.Fatalf("LoadLibrary failed: %v", err)
	}
	mod := r.LoadedLibs["libv068_reloc_test.so"]
	if mod == nil {
		t.Fatal("LoadedLibs missing libv068_reloc_test.so")
	}
	if !r.HasLoadedLibraries() {
		t.Fatal("HasLoadedLibraries() must become true after loading an app shared library")
	}

	for _, name := range syms {
		gotVA := r.Mem.Read64(mod.Base + gotOffs[name])
		wantVA, ok := r.symTramp[name]
		if !ok || wantVA == 0 {
			t.Fatalf("missing Bionic host trampoline for %q", name)
		}
		if gotVA != wantVA {
			t.Fatalf("DT_NEEDED libc.so resolved %s to 0x%x, want Bionic trampoline 0x%x", name, gotVA, wantVA)
		}
	}
	if !r.leafTraps[r.symTramp["memcpy"]] {
		t.Fatal("memcpy trampoline must remain marked in r.leafTraps")
	}

	// Execute open64 + __close via the relocated GOT pointers to confirm they invoke real Bionic I/O (not return-0 stubs).
	testFile := filepath.ToSlash(r.Env.VFS.DataDir + "/files/b2_probe.txt")
	if err := r.Env.VFS.WriteFile(testFile, []byte("b2-ok")); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	pathPtr := r.Mem.AllocCString(testFile)
	openVA := r.Mem.Read64(mod.Base + gotOffs["open64"])
	fd, err := r.CPU.Call(openVA, pathPtr, 0 /* O_RDONLY */, 0)
	if err != nil {
		t.Fatalf("calling relocated open64 failed: %v", err)
	}
	if int32(fd) < 3 {
		t.Fatalf("relocated open64 returned fd=%d, want >= 3 (not a silent return-0 stub)", int32(fd))
	}
	closeVA := r.Mem.Read64(mod.Base + gotOffs["__close"])
	rc, err := r.CPU.Call(closeVA, fd)
	if err != nil || int32(rc) != 0 {
		t.Fatalf("calling relocated __close(%d) = %d, err=%v", fd, int32(rc), err)
	}
}

func TestV068CloneZeroStackRejectedAndBinary128LongDouble(t *testing.T) {
	r := newTestELFRuntime(t)

	// 1. CLONE_VM (0x100) with newsp == 0 must return -EINVAL (-22) without spawning or corrupting stack.
	r.CPU.X[8] = 220 // __NR_clone
	r.CPU.X[0] = 0x100
	r.CPU.X[1] = 0 // newsp == 0
	if err := r.handleLinuxSVC(r.CPU, 0); err != nil {
		t.Fatalf("handleSyscall(clone): %v", err)
	}
	if int64(r.CPU.X[0]) != -22 {
		t.Fatalf("clone(CLONE_VM, newsp=0) = %d, want -22 (-EINVAL)", int64(r.CPU.X[0]))
	}

	// 2. AArch64 binary128 long double in Q0: wcstold(L"3.5", NULL) -> sign=0, exp=16384 (0x4000), frac=0xc000...
	wstr := r.Mem.Calloc(8, 4)
	for i, ch := range []uint32{'3', '.', '5', 0} {
		r.Mem.Write32(wstr+uint64(i*4), ch)
	}
	cpuLD := arm64.New(r.Mem, r.onTrap)
	cpuLD.X[0] = wstr
	cpuLD.X[1] = 0
	if err := r.traps[r.symTramp["wcstold"]](cpuLD); err != nil {
		t.Fatalf("wcstold trap failed: %v", err)
	}
	if cpuLD.V[0][0] != 0 || cpuLD.V[0][1] != 0x4000c00000000000 {
		t.Fatalf("wcstold(L\"3.5\") Q0 = (hi=0x%016x, lo=0x%016x), want (0x4000c00000000000, 0)", cpuLD.V[0][1], cpuLD.V[0][0])
	}

	callLDClass := func(sym string, hi, lo uint64) uint64 {
		t.Helper()
		c := arm64.New(r.Mem, r.onTrap)
		c.V[0][1] = hi
		c.V[0][0] = lo
		if err := r.traps[r.symTramp[sym]](c); err != nil {
			t.Fatalf("%s failed: %v", sym, err)
		}
		return c.X[0]
	}
	// Finite 3.5L
	if got := callLDClass("__isfinitel", 0x4000c00000000000, 0); got != 1 {
		t.Fatalf("__isfinitel(3.5L) = %d, want 1", got)
	}
	if got := callLDClass("__isnanl", 0x4000c00000000000, 0); got != 0 {
		t.Fatalf("__isnanl(3.5L) = %d, want 0", got)
	}
	// +Inf binary128: exp = 0x7fff, mantissa = 0
	if got := callLDClass("__isinfl", 0x7fff000000000000, 0); got != 1 {
		t.Fatalf("__isinfl(+InfL) = %d, want 1", got)
	}
	// qNaN binary128: exp = 0x7fff, non-zero mantissa only in low 64 bits!
	if got := callLDClass("__isnanl", 0x7fff000000000000, bits.RotateLeft64(1, 0)); got != 1 {
		t.Fatalf("__isnanl(low-bit NaNL) = %d, want 1", got)
	}
}
