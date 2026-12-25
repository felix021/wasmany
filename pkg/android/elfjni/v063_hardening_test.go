package elfjni

import (
	"bytes"
	"encoding/binary"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/rt"
	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

func buildMinimalNeededELF64(neededLib string) []byte {
	const (
		ehdrSize = 64
		phdrSize = 56
		phnum    = 2
		codeOff  = 0x200
		strOff   = 0x240
		dynOff   = 0x280
		totalLen = 0x400
	)
	buf := make([]byte, totalLen)
	copy(buf[0:4], []byte{0x7f, 'E', 'L', 'F'})
	buf[4] = 2
	buf[5] = 1
	buf[6] = 1
	le := binary.LittleEndian
	le.PutUint16(buf[16:], 3)
	le.PutUint16(buf[18:], 183)
	le.PutUint32(buf[20:], 1)
	le.PutUint64(buf[32:], ehdrSize)
	le.PutUint16(buf[52:], ehdrSize)
	le.PutUint16(buf[54:], phdrSize)
	le.PutUint16(buf[56:], phnum)

	le.PutUint32(buf[codeOff:], 0xd65f03c0)
	buf[strOff] = 0
	copy(buf[strOff+1:], neededLib)
	strSz := uint64(1 + len(neededLib) + 1)

	putDyn := func(idx int, tag, val uint64) {
		off := dynOff + idx*16
		le.PutUint64(buf[off:], tag)
		le.PutUint64(buf[off+8:], val)
	}
	putDyn(0, 5, strOff)
	putDyn(1, 10, strSz)
	putDyn(2, 1, 1)
	putDyn(3, 0, 0)

	ph0 := buf[ehdrSize : ehdrSize+phdrSize]
	le.PutUint32(ph0[0:], 1)
	le.PutUint32(ph0[4:], 7)
	le.PutUint64(ph0[8:], 0)
	le.PutUint64(ph0[16:], 0)
	le.PutUint64(ph0[24:], 0)
	le.PutUint64(ph0[32:], totalLen)
	le.PutUint64(ph0[40:], totalLen)
	le.PutUint64(ph0[48:], 0x1000)

	ph1 := buf[ehdrSize+phdrSize : ehdrSize+2*phdrSize]
	le.PutUint32(ph1[0:], 2)
	le.PutUint32(ph1[4:], 6)
	le.PutUint64(ph1[8:], dynOff)
	le.PutUint64(ph1[16:], dynOff)
	le.PutUint64(ph1[24:], dynOff)
	le.PutUint64(ph1[32:], 64)
	le.PutUint64(ph1[40:], 64)
	le.PutUint64(ph1[48:], 8)

	return buf
}

func newTestELFRuntime(t *testing.T) *Runtime {
	t.Helper()
	v := vm.New()
	t.Cleanup(v.Close)
	env := rt.NewEnv(v, rt.NewVFS(t.TempDir()))
	r := New(v, env)
	t.Cleanup(r.Close)
	if err := r.ensureNative(); err != nil {
		t.Fatalf("ensureNative: %v", err)
	}
	return r
}

func TestV063MremapReleasesOldMappingAndRejectsUnmappedSource(t *testing.T) {
	r := &Runtime{Mem: mem.New()}
	oldAddr, errno := r.guestMmap(0, 2*mmapPage, 3, 0, -1, 0)
	if errno != 0 {
		t.Fatalf("guestMmap errno=%d", errno)
	}
	payload := []byte("mremap-preserved-bytes")
	r.Mem.WriteBytes(oldAddr, payload)
	oldRaw := r.mmapBackings[oldAddr].raw

	// M6: Misaligned or unmapped oldAddr must return EINVAL without allocating or corrupting state.
	if addr, errNo := r.guestMremap(oldAddr+7, 2*mmapPage, 4*mmapPage); addr != 0 || errNo != errEINVAL {
		t.Fatalf("expected EINVAL on misaligned oldAddr, got addr=%#x errno=%d", addr, errNo)
	}
	if addr, errNo := r.guestMremap(0x555500000, 2*mmapPage, 4*mmapPage); addr != 0 || errNo != errEINVAL {
		t.Fatalf("expected EINVAL on unmapped oldAddr, got addr=%#x errno=%d", addr, errNo)
	}

	newAddr, errno := r.guestMremap(oldAddr, 2*mmapPage, 4*mmapPage)
	if errno != 0 || newAddr == 0 {
		t.Fatalf("guestMremap addr=%#x errno=%d", newAddr, errno)
	}
	if got := r.Mem.ReadBytes(newAddr, uint64(len(payload))); !bytes.Equal(got, payload) {
		t.Fatalf("mremap failed to copy old contents: got %q", string(got))
	}
	if r.Mem.IsAlloc(oldRaw) || r.mmapBackings[oldAddr] != nil {
		t.Fatalf("guestMremap leaked old backing (oldAddr=%#x oldRaw=%#x)", oldAddr, oldRaw)
	}
}

func TestV063DlIteratePhdrPersistentNameAndNoHeapGrowth(t *testing.T) {
	r := newTestELFRuntime(t)
	if err := r.LoadLibrary("alpha", buildMinimalNeededELF64("libc.so")); err != nil {
		t.Fatalf("LoadLibrary: %v", err)
	}
	// Assemble guest callback that captures info->dlpi_name ([X0 + 8]) into [X2] (data):
	//   LDR X9, [X0, #8]  (0xF9400409)
	//   CBZ X2, +8        (0xB4000042)
	//   STR X9, [X2]      (0xF9000049)
	//   MOV W0, #0        (0x52800000)
	//   RET               (0xD65F03C0)
	cbAddr := r.Mem.Calloc(1, 32)
	r.Mem.Write32(cbAddr+0, 0xF9400409)
	r.Mem.Write32(cbAddr+4, 0xB4000042)
	r.Mem.Write32(cbAddr+8, 0xF9000049)
	r.Mem.Write32(cbAddr+12, 0x52800000)
	r.Mem.Write32(cbAddr+16, 0xD65F03C0)

	savedNamePtrSlot := r.Mem.Calloc(1, 8)
	dlIterAddr := r.symTramp["dl_iterate_phdr"]
	fn := r.traps[dlIterAddr]
	c := arm64.New(r.Mem, r.onTrap)

	c.X[0], c.X[1] = cbAddr, savedNamePtrSlot
	if err := fn(c); err != nil {
		t.Fatalf("dl_iterate_phdr #1: %v", err)
	}
	namePtr1 := r.Mem.Read64(savedNamePtrSlot)
	if namePtr1 == 0 {
		t.Fatal("dlpi_name pointer was NULL")
	}
	// F6: Allocate scratch memory AFTER dl_iterate_phdr returns to overwrite any freed block, then read namePtr1!
	clobber := r.Mem.Malloc(64)
	r.Mem.WriteBytes(clobber, bytes.Repeat([]byte{'X'}, 64))
	r.Mem.Free(clobber)
	gotName := r.Mem.ReadCString(namePtr1)
	if !strings.HasSuffix(gotName, "/libalpha.so") {
		t.Fatalf("dlpi_name UAF or wrong string after dl_iterate_phdr returned: got %q", gotName)
	}

	probe0 := r.Mem.Malloc(32)
	r.Mem.Free(probe0)
	for i := 0; i < 100; i++ {
		c.X[0], c.X[1] = cbAddr, savedNamePtrSlot
		if err := fn(c); err != nil {
			t.Fatalf("dl_iterate_phdr iter %d: %v", i, err)
		}
	}
	namePtr2 := r.Mem.Read64(savedNamePtrSlot)
	if namePtr2 != namePtr1 {
		t.Fatalf("expected stable dlpi_name pointer across calls: %#x vs %#x", namePtr1, namePtr2)
	}
	probe1 := r.Mem.Malloc(32)
	r.Mem.Free(probe1)
	if probe1 > probe0+256 {
		t.Fatalf("dl_iterate_phdr leaked guest heap allocations: probe0=%#x probe1=%#x", probe0, probe1)
	}
}

func TestV063PthreadJoinPerThreadProgressAndDeadlockIsolation(t *testing.T) {
	r := newTestELFRuntime(t)
	r.booted.Store(false)
	r.joinStallTimeout = 45 * time.Millisecond

	createFn := r.traps[r.symTramp["pthread_create"]]
	joinFn := r.traps[r.symTramp["pthread_join"]]
	c := arm64.New(r.Mem, r.onTrap)
	c.ThreadID = 1000

	// (a) Noisy unrelated background thread continually trapping MUST NOT mask a deadlocked joined thread (F7)!
	stopNoise := make(chan struct{})
	var noiseHits atomic.Uint64
	noisyTramp := r.allocTrap("noisy_worker", func(cpu *arm64.CPU) error {
		for {
			select {
			case <-stopNoise:
				cpu.X[0] = 0
				return nil
			default:
				r.threadActivity.Add(1)
				cpu.BumpProgress()
				noiseHits.Add(1)
				time.Sleep(2 * time.Millisecond)
			}
		}
	})
	stalledRelease := make(chan struct{})
	stalledTramp := r.allocTrap("stalled_worker", func(cpu *arm64.CPU) error {
		// Deadlocked: zero instructions and zero traps on its own CPU
		select {
		case <-stalledRelease:
		case <-r.closedCh:
		}
		cpu.X[0] = 0
		return nil
	})

	noiseTidPtr := r.Mem.Calloc(1, 8)
	c.X[0], c.X[1], c.X[2], c.X[3] = noiseTidPtr, 0, noisyTramp, 0
	if err := createFn(c); err != nil || c.X[0] != 0 {
		t.Fatalf("pthread_create noisy: err=%v rc=%d", err, c.X[0])
	}
	stalledTidPtr := r.Mem.Calloc(1, 8)
	c.X[0], c.X[1], c.X[2], c.X[3] = stalledTidPtr, 0, stalledTramp, 0
	if err := createFn(c); err != nil || c.X[0] != 0 {
		t.Fatalf("pthread_create stalled: err=%v rc=%d", err, c.X[0])
	}
	stalledTid := r.Mem.Read64(stalledTidPtr)
	time.Sleep(10 * time.Millisecond) // let stalled_worker enter trap and freeze

	c.X[0], c.X[1] = stalledTid, 0
	if err := joinFn(c); err != nil {
		t.Fatalf("pthread_join stalled err: %v", err)
	}
	if c.X[0] != errEDEADLK {
		t.Fatalf("expected pthread_join on stalled thread to return EDEADLK (%d) despite noisy sibling (hits=%d), got %d",
			errEDEADLK, noiseHits.Load(), c.X[0])
	}
	close(stalledRelease)
	close(stopNoise)
	c.X[0], c.X[1] = stalledTid, 0
	_ = joinFn(c)
	c.X[0], c.X[1] = r.Mem.Read64(noiseTidPtr), 0
	_ = joinFn(c)

	// (b) Pure ARM64 compute thread (zero traps!) running longer than joinStallTimeout MUST NOT be killed (F7)!
	// The window is wider here: a loaded machine can leave a thread without a CPU for more than 45 ms.
	r.joinStallTimeout = 400 * time.Millisecond
	// Assemble a pure ARM64 countdown loop (0 traps):
	//   MOVZ X0, #0x600, LSL #16 (0xD2A0C000 -> 100,663,296 iterations)
	//   SUBS X0, X0, #1          (0xF1000400)
	//   B.NE -4                  (0x54FFFFE1)
	//   MOVZ X0, #77             (0xD28009A0)
	//   RET                      (0xD65F03C0)
	compCode := make([]byte, 4096)
	le := binary.LittleEndian
	le.PutUint32(compCode[0:], 0xD2A0C000)
	le.PutUint32(compCode[4:], 0xF1000400)
	le.PutUint32(compCode[8:], 0x54FFFFE1)
	le.PutUint32(compCode[12:], 0xD28009A0)
	le.PutUint32(compCode[16:], 0xD65F03C0)
	const compAddr = 0x1_8000_0000
	r.Mem.Map(compAddr, compCode, "pure-compute")

	compTidPtr := r.Mem.Calloc(1, 8)
	retSlot := r.Mem.Calloc(1, 8)
	c.X[0], c.X[1], c.X[2], c.X[3] = compTidPtr, 0, compAddr, 0
	if err := createFn(c); err != nil || c.X[0] != 0 {
		t.Fatalf("pthread_create compute: err=%v rc=%d", err, c.X[0])
	}

	started := time.Now()
	c.X[0], c.X[1] = r.Mem.Read64(compTidPtr), retSlot
	if err := joinFn(c); err != nil {
		t.Fatalf("pthread_join compute err: %v", err)
	}
	if c.X[0] != 0 || r.Mem.Read64(retSlot) != 77 {
		t.Fatalf("pure compute thread was falsely killed: rc=%d ret=%d", c.X[0], r.Mem.Read64(retSlot))
	}
	if took := time.Since(started); took < r.joinStallTimeout {
		t.Logf("the loop took only %v (compiled code): the stall window was not tested", took)
	}
}

func TestV063ConcurrentCircularDTNeededDoesNotDeadlock(t *testing.T) {
	r := newTestELFRuntime(t)
	elfA := buildMinimalNeededELF64("libcycB.so")
	elfB := buildMinimalNeededELF64("libcycA.so")
	r.Env.APKFiles["lib/arm64-v8a/libcycA.so"] = elfA
	r.Env.APKFiles["lib/arm64-v8a/libcycB.so"] = elfB

	done := make(chan error, 2)
	var start sync.WaitGroup
	start.Add(1)
	go func() {
		start.Wait()
		done <- r.LoadLibrary("cycA", elfA)
	}()
	go func() {
		start.Wait()
		done <- r.LoadLibrary("cycB", elfB)
	}()
	start.Done()

	timeout := time.After(3 * time.Second)
	for i := 0; i < 2; i++ {
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("concurrent circular LoadLibrary failed: %v", err)
			}
		case <-timeout:
			t.Fatal("deadlock detected during concurrent circular DT_NEEDED LoadLibrary")
		}
	}
}

func TestV063SemWaitClosedAndShaderPrecisionFormat(t *testing.T) {
	r := newTestELFRuntime(t)
	c := arm64.New(r.Mem, r.onTrap)

	rangePtr := r.Mem.Calloc(1, 8)
	precPtr := r.Mem.Calloc(1, 4)
	glFn := r.traps[r.symTramp["glGetShaderPrecisionFormat"]]
	c.X[0], c.X[1], c.X[2], c.X[3] = 0x8B30, 0x8DF2, rangePtr, precPtr
	if err := glFn(c); err != nil {
		t.Fatalf("glGetShaderPrecisionFormat: %v", err)
	}
	if lo, hi, pr := r.Mem.Read32(rangePtr), r.Mem.Read32(rangePtr+4), r.Mem.Read32(precPtr); lo != 127 || hi != 127 || pr != 23 {
		t.Fatalf("glGetShaderPrecisionFormat = [%d, %d] prec=%d, want [127, 127] prec=23", lo, hi, pr)
	}

	semPtr := r.Mem.Calloc(1, 16)
	semFn := r.traps[r.symTramp["sem_wait"]]
	errCh := make(chan error, 1)
	c2 := arm64.New(r.Mem, r.onTrap)
	go func() {
		c2.X[0] = semPtr
		errCh <- semFn(c2)
	}()
	time.Sleep(15 * time.Millisecond)
	r.Close()
	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("expected sem_wait to return error when runtime closes, got nil")
		}
		if c2.X[0] != ^uint64(0) {
			t.Fatalf("expected sem_wait X[0] = -1 on runtime close, got %#x", c2.X[0])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("sem_wait did not unblock on Runtime.Close")
	}
}
