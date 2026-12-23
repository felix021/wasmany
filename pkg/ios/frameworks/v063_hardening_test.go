package frameworks

import (
	"encoding/binary"
	"math"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestV063DispatchSemaphoreSingleSignalAndTimeout(t *testing.T) {
	v := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	env := NewEnv(rt, v)

	// Map a small ARM64 worker routine into CodeBase:
	//   void* worker(struct { uint64 sem, counter, waitTramp; } *ctx)
	insns := []uint32{
		0xA9BE7BFD, // stp x29, x30, [sp, #-32]!
		0xF9000BE0, // str x0, [sp, #16]
		0xF9400809, // ldr x9, [x0, #16]
		0xF9400000, // ldr x0, [x0, #0]
		0x92800001, // movn x1, #0 (DISPATCH_TIME_FOREVER)
		0xD63F0120, // blr x9
		0xF9400BE2, // ldr x2, [sp, #16]
		0xF9400442, // ldr x2, [x2, #8]
		0xF9400043, // ldr x3, [x2, #0]
		0x91000463, // add x3, x3, #1
		0xF9000043, // str x3, [x2, #0]
		0xD2800000, // movz x0, #0
		0xA8C27BFD, // ldp x29, x30, [sp], #32
		0xD65F03C0, // ret
	}
	code := make([]byte, 4096)
	for i, w := range insns {
		binary.LittleEndian.PutUint32(code[i*4:], w)
	}
	m.Map(uint64(0x1_0000_0000), code, "code")

	img := &macho.Image{
		Sections: map[string]macho.Section{},
		ImportByID: map[uint32]*macho.ImportSym{
			1: {Name: "_dispatch_semaphore_wait", LibName: "libSystem.B.dylib"},
		},
	}
	if err := rt.AttachImage(img); err != nil {
		t.Fatalf("AttachImage: %v", err)
	}
	rt.CPU.DisableCpp = true

	call := func(name string, args ...uint64) uint64 {
		t.Helper()
		fn := rt.SymbolHandlers[name]
		if fn == nil {
			t.Fatalf("missing symbol %s", name)
		}
		clear(rt.CPU.X[:])
		copy(rt.CPU.X[:], args)
		fn(rt)
		return rt.CPU.X[0]
	}

	sem := call("_dispatch_semaphore_create", 0)
	if sem == 0 {
		t.Fatal("expected non-zero semaphore pointer")
	}

	// Main thread poll (timeout == 0, Count == 0) must return non-zero timeout immediately.
	if got := call("_dispatch_semaphore_wait", sem, 0); got == 0 {
		t.Fatalf("expected non-zero timeout on main thread with Count=0, timeout=0; got 0")
	}
	// Main thread wait with no pending workers/tasks must also time out instead of silently succeeding.
	if got := call("_dispatch_semaphore_wait", sem, ^uint64(0)); got == 0 {
		t.Fatalf("expected non-zero timeout on main thread when no workers can signal; got 0")
	}

	// Spawn 2 workers waiting on the same 0-count semaphore.
	waitTramp := uint64(mem.ImportBase + 1*4)
	counterPtr := m.Calloc(1, 8)
	ctxPtr := m.Calloc(3, 8)
	m.Write64(ctxPtr+0, sem)
	m.Write64(ctxPtr+8, counterPtr)
	m.Write64(ctxPtr+16, waitTramp)

	tid1Ptr := m.Calloc(1, 8)
	tid2Ptr := m.Calloc(1, 8)
	if got := call("_pthread_create", tid1Ptr, 0, uint64(0x1_0000_0000), ctxPtr); got != 0 {
		t.Fatalf("_pthread_create #1 = %d", got)
	}
	if got := call("_pthread_create", tid2Ptr, 0, uint64(0x1_0000_0000), ctxPtr); got != 0 {
		t.Fatalf("_pthread_create #2 = %d", got)
	}

	// Pump threads before signaling: both workers must block at _dispatch_semaphore_wait.
	env.PumpThreads(4)
	env.PumpThreads(4)
	if got := m.Read64(counterPtr); got != 0 {
		t.Fatalf("workers advanced without signal: counter = %d, want 0", got)
	}

	// Signal ONCE: even across multiple cooperative PumpThreads rounds, at most ONE worker may proceed.
	call("_dispatch_semaphore_signal", sem)
	env.PumpThreads(4)
	env.PumpThreads(4)
	if got := m.Read64(counterPtr); got != 1 {
		t.Fatalf("after 1 signal: counter = %d, want 1", got)
	}

	// Signal a SECOND time: the remaining worker now acquires the permit and completes.
	call("_dispatch_semaphore_signal", sem)
	env.PumpThreads(4)
	if got := m.Read64(counterPtr); got != 2 {
		t.Fatalf("after 2 signals: counter = %d, want 2", got)
	}
}

func TestV063DupDup2CloseRefCount(t *testing.T) {
	v := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	env := NewEnv(rt, v)
	img := &macho.Image{Sections: map[string]macho.Section{}, ImportByID: map[uint32]*macho.ImportSym{}}
	if err := rt.AttachImage(img); err != nil {
		t.Fatal(err)
	}

	call := func(name string, args ...uint64) uint64 {
		t.Helper()
		fn := rt.SymbolHandlers[name]
		if fn == nil {
			t.Fatalf("missing symbol %s", name)
		}
		clear(rt.CPU.X[:])
		copy(rt.CPU.X[:], args)
		fn(rt)
		return rt.CPU.X[0]
	}

	// 1. Pipe write-end duplicated with dup & dup2: closing original must NOT mark pipe closed until last replica closes.
	fdsPtr := m.Calloc(2, 4)
	if got := call("_pipe", fdsPtr); got != 0 {
		t.Fatalf("_pipe = %d", got)
	}
	rfd := uint64(m.Read32(fdsPtr))
	wfd := uint64(m.Read32(fdsPtr + 4))
	// Make rfd non-blocking so _read returns EAGAIN while a writer replica remains open, and 0 (EOF) once all writers close.
	// Apple ARM64 passes variadic args of _fcntl on [SP], not X2.
	m.Write64(rt.CPU.SP, darwinONonBlock)
	call("_fcntl", rfd, 4, 0)

	wfdDup := call("_dup", wfd)
	if int64(wfdDup) < 3 {
		t.Fatalf("_dup(%d) = %d", wfd, int64(wfdDup))
	}
	const targetFD = uint64(42)
	if got := call("_dup2", wfd, targetFD); got != targetFD {
		t.Fatalf("_dup2(%d, %d) = %d", wfd, targetFD, got)
	}

	// Close original wfd and wfdDup; targetFD is still open!
	call("_close", wfd)
	call("_close", wfdDup)

	buf := m.Calloc(1, 16)
	if got := call("_read", rfd, buf, 4); got != math.MaxUint64 {
		t.Fatalf("expected EAGAIN while dup2 writer replica %d remains open, got %d", targetFD, got)
	}

	msg := m.AllocCString("ok")
	if got := call("_write", targetFD, msg, 2); got != 2 {
		t.Fatalf("_write via dup2 replica = %d, want 2", got)
	}
	if got := call("_read", rfd, buf, 2); got != 2 || string(m.ReadBytes(buf, 2)) != "ok" {
		t.Fatalf("_read after write via dup2 replica = %d (%q)", got, m.ReadBytes(buf, 2))
	}

	// Closing the final writer replica must now close the pipe and deliver EOF (0).
	call("_close", targetFD)
	if got := call("_read", rfd, buf, 4); got != 0 {
		t.Fatalf("expected EOF (0) after closing last writer replica, got %d", got)
	}
	call("_close", rfd)

	// 2. Socket duplicated with dup2: closing original must NOT close underlying darwinSocket.
	sfd := call("_socket", 2, 1, 0) // AF_INET, SOCK_STREAM
	if int64(sfd) < 3 {
		t.Fatalf("_socket = %d", int64(sfd))
	}
	const sockTarget = uint64(43)
	if got := call("_dup2", sfd, sockTarget); got != sockTarget {
		t.Fatalf("_dup2 socket = %d", got)
	}
	call("_close", sfd)

	ent := env.getPosixFD(int32(sockTarget))
	if ent == nil || ent.sock == nil {
		t.Fatalf("expected socket entry on duplicated FD %d", sockTarget)
	}
	ent.sock.mu.Lock()
	closedAfterFirst := ent.sock.closed
	ent.sock.mu.Unlock()
	if closedAfterFirst {
		t.Fatal("underlying darwinSocket was closed while dup2 replica was still open")
	}

	// Overwriting sockTarget via dup2 from stdout (1) must decrement & close the underlying socket.
	if got := call("_dup2", 1, sockTarget); got != sockTarget {
		t.Fatalf("_dup2(1, %d) = %d", sockTarget, got)
	}
	ent.sock.mu.Lock()
	closedAfterOverwrite := ent.sock.closed
	ent.sock.mu.Unlock()
	if !closedAfterOverwrite {
		t.Fatal("expected underlying darwinSocket to close when last FD replica was overwritten by dup2")
	}
	call("_close", sockTarget)
}

func TestV063MmapMunmapReleasesAllocations(t *testing.T) {
	v := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	_ = NewEnv(rt, v)
	img := &macho.Image{Sections: map[string]macho.Section{}, ImportByID: map[uint32]*macho.ImportSym{}}
	if err := rt.AttachImage(img); err != nil {
		t.Fatal(err)
	}

	call := func(name string, args ...uint64) uint64 {
		t.Helper()
		fn := rt.SymbolHandlers[name]
		clear(rt.CPU.X[:])
		copy(rt.CPU.X[:], args)
		fn(rt)
		return rt.CPU.X[0]
	}

	// 1. Large anonymous mmap (>= 1 MiB -> LargeBase region) must be freed on munmap.
	const largeSize = 2 << 20
	ptr := call("_mmap", 0, largeSize, 3, 0x1002, math.MaxUint64, 0)
	if ptr < mem.LargeBase {
		t.Fatalf("expected large mmap >= 0x%x, got 0x%x", uint64(mem.LargeBase), ptr)
	}
	if _, ok := m.AllocInfo(ptr); !ok {
		t.Fatalf("expected AllocInfo for 0x%x before _munmap", ptr)
	}
	if got := call("_munmap", ptr, largeSize); got != 0 {
		t.Fatalf("_munmap = %d, want 0", got)
	}
	if _, ok := m.AllocInfo(ptr); ok {
		t.Fatalf("expected 0x%x to be freed from Memory after _munmap", ptr)
	}

	// 2. Two-step prefix + remainder munmap only frees once the full span is unmapped.
	const splitSize = 32768
	sptr := call("_mmap", 0, splitSize, 3, 0x1002, math.MaxUint64, 0)
	if _, ok := m.AllocInfo(sptr); !ok {
		t.Fatalf("expected AllocInfo for 0x%x", sptr)
	}
	if got := call("_munmap", sptr, splitSize/2); got != 0 {
		t.Fatalf("partial _munmap = %d", got)
	}
	if _, ok := m.AllocInfo(sptr); !ok {
		t.Fatal("backing freed prematurely while second half remained mapped")
	}
	if got := call("_munmap", sptr+splitSize/2, splitSize/2); got != 0 {
		t.Fatalf("remainder _munmap = %d", got)
	}
	if _, ok := m.AllocInfo(sptr); ok {
		t.Fatal("backing was not freed after unmapping remainder")
	}
}

func TestV063Dup2CollisionFcntlMinFDAndClosedStdio(t *testing.T) {
	v := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	env := NewEnv(rt, v)
	img := &macho.Image{Sections: map[string]macho.Section{}, ImportByID: map[uint32]*macho.ImportSym{}}
	if err := rt.AttachImage(img); err != nil {
		t.Fatal(err)
	}

	call := func(name string, args ...uint64) uint64 {
		t.Helper()
		fn := rt.SymbolHandlers[name]
		clear(rt.CPU.X[:])
		copy(rt.CPU.X[:], args)
		fn(rt)
		return rt.CPU.X[0]
	}

	// 1. Occupy FD 3 via dup2(1, 3) BEFORE any allocFD call (nextPosixFD == 3); subsequent _socket MUST NOT overwrite FD 3!
	if got := call("_dup2", 1, 3); got != 3 {
		t.Fatalf("_dup2(1, 3) = %d, want 3", got)
	}
	sfd := call("_socket", 2, 1, 0)
	if sfd == 3 || int64(sfd) < 4 {
		t.Fatalf("_socket overwrote dup2 FD 3: got sfd=%d", int64(sfd))
	}
	if ent3 := env.getPosixFD(3); ent3 == nil || ent3.kind != "stdout" {
		t.Fatalf("FD 3 entry was corrupted by subsequent allocFD: %+v", ent3)
	}

	// 2. _fcntl(F_DUPFD=0 / F_DUPFD_CLOEXEC=67) honors minFD from [SP] (Apple ARM64 variadic ABI) and rejects negative minFD with EINVAL.
	callVar := func(name string, a0, a1, varArg uint64) uint64 {
		t.Helper()
		m.Write64(rt.CPU.SP, varArg)
		return call(name, a0, a1, 0xdeadbeef)
	}
	dup50 := callVar("_fcntl", sfd, 0, 50)
	if dup50 != 50 {
		t.Fatalf("_fcntl(F_DUPFD, 50) = %d, want 50", dup50)
	}
	dup50b := callVar("_fcntl", sfd, 67, 50)
	if dup50b != 51 {
		t.Fatalf("_fcntl(F_DUPFD_CLOEXEC, 50) with 50 taken = %d, want 51", dup50b)
	}
	if bad := callVar("_fcntl", sfd, 0, math.MaxUint64); bad != math.MaxUint64 {
		t.Fatalf("expected _fcntl negative minFD to fail, got %d", bad)
	}

	// Verify _ioctl(FIONBIO) reads argPtr from [SP] even when X2 is garbage, setting socket nonBlock.
	nbPtr := m.Calloc(1, 4)
	m.Write32(nbPtr, 1)
	if got := callVar("_ioctl", sfd, darwinFIONBIO, nbPtr); got != 0 {
		t.Fatalf("_ioctl(FIONBIO, &1) = %d, want 0", got)
	}
	if ent := env.getPosixFD(int32(sfd)); ent == nil || ent.sock == nil || !ent.sock.nonBlock || (ent.flags&darwinONonBlock) == 0 {
		t.Fatalf("expected _ioctl(FIONBIO, &1) via [SP] to set nonBlock=true, got ent=%+v", ent)
	}
	m.Write32(nbPtr, 0)
	if got := callVar("_ioctl", sfd, darwinFIONBIO, nbPtr); got != 0 {
		t.Fatalf("_ioctl(FIONBIO, &0) = %d, want 0", got)
	}
	if ent := env.getPosixFD(int32(sfd)); ent == nil || ent.sock == nil || ent.sock.nonBlock || (ent.flags&darwinONonBlock) != 0 {
		t.Fatalf("expected _ioctl(FIONBIO, &0) via [SP] to clear nonBlock, got ent=%+v", ent)
	}

	// 3. Explicit _close(2) must cause _dup(2), _dup2(2, 12), and _fcntl(2, 0, 12) to fail with EBADF rather than resurrecting stdio.
	call("_close", 2)
	if got := call("_dup", 2); got != math.MaxUint64 {
		t.Fatalf("expected _dup(2) after _close(2) to return -1 (EBADF), got %d", got)
	}
	if got := call("_dup2", 2, 12); got != math.MaxUint64 {
		t.Fatalf("expected _dup2(2, 12) after _close(2) to return -1 (EBADF), got %d", got)
	}
	if got := callVar("_fcntl", 2, 0, 12); got != math.MaxUint64 {
		t.Fatalf("expected _fcntl(2, F_DUPFD, 12) after _close(2) to return -1 (EBADF), got %d", got)
	}
}

func TestV063MunmapSuffixMiddleAndMultiRegion(t *testing.T) {
	v := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	_ = NewEnv(rt, v)
	img := &macho.Image{Sections: map[string]macho.Section{}, ImportByID: map[uint32]*macho.ImportSym{}}
	if err := rt.AttachImage(img); err != nil {
		t.Fatal(err)
	}
	call := func(name string, args ...uint64) uint64 {
		t.Helper()
		fn := rt.SymbolHandlers[name]
		clear(rt.CPU.X[:])
		copy(rt.CPU.X[:], args)
		fn(rt)
		return rt.CPU.X[0]
	}

	// 1. Suffix-first then prefix munmap
	const sz = 32768
	p1 := call("_mmap", 0, sz, 3, 0x1002, math.MaxUint64, 0)
	if got := call("_munmap", p1+sz/2, sz/2); got != 0 {
		t.Fatalf("suffix _munmap = %d", got)
	}
	if _, ok := m.AllocInfo(p1); !ok {
		t.Fatal("suffix _munmap freed backing while prefix was still mapped")
	}
	if got := call("_munmap", p1, sz/2); got != 0 {
		t.Fatalf("prefix _munmap = %d", got)
	}
	if _, ok := m.AllocInfo(p1); ok {
		t.Fatal("prefix _munmap after suffix failed to free backing")
	}

	// 2. Middle hole-punch munmap followed by outer wings
	p2 := call("_mmap", 0, sz, 3, 0x1002, math.MaxUint64, 0)
	if got := call("_munmap", p2+8192, 16384); got != 0 {
		t.Fatalf("middle _munmap = %d", got)
	}
	if _, ok := m.AllocInfo(p2); !ok {
		t.Fatal("middle _munmap freed backing prematurely")
	}
	call("_munmap", p2, 8192)
	if _, ok := m.AllocInfo(p2); !ok {
		t.Fatal("left-wing _munmap freed backing while right wing remained")
	}
	call("_munmap", p2+24576, 8192)
	if _, ok := m.AllocInfo(p2); ok {
		t.Fatal("right-wing _munmap did not free backing after all spans unmapped")
	}

	// 3. Single munmap spanning multiple mmap allocations + overflow guard
	a := call("_mmap", 0, 16384, 3, 0x1002, math.MaxUint64, 0)
	b := call("_mmap", 0, 16384, 3, 0x1002, math.MaxUint64, 0)
	lo, hi := a, b+16384
	if b < a {
		lo, hi = b, a+16384
	}
	if got := call("_munmap", lo, hi-lo); got != 0 {
		t.Fatalf("multi-region _munmap = %d", got)
	}
	if _, ok := m.AllocInfo(a); ok {
		t.Fatal("multi-region _munmap did not free first region")
	}
	if _, ok := m.AllocInfo(b); ok {
		t.Fatal("multi-region _munmap did not free second region")
	}
	if got := call("_munmap", math.MaxUint64-15, 64); got == 0 {
		t.Fatal("expected overflow _munmap to fail with EINVAL")
	}
}

func TestV063SemaphoreKeventIsolationStepBudgetNestedAndAsyncMain(t *testing.T) {
	v := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	env := NewEnv(rt, v)

	// Worker 1 (kevent waiter at 0x1_0000_0000): calls _kevent(kq, 0, 0, evOut, 1, 0)
	// Worker 2 (sem waiter at 0x1_0000_0100): calls _dispatch_semaphore_wait(sem, FOREVER), increments *counter
	// Worker 3 (nested host-callback waiter at 0x1_0000_0200): calls _host_nested_bridge(ctx), increments *nestedCounter
	// Nested helper (at 0x1_0000_0300): calls _dispatch_semaphore_wait(x0, FOREVER) and returns x0
	keventInsns := []uint32{
		0xA9BE7BFD, // stp x29, x30, [sp, #-32]!
		0xF9400409, // ldr x9, [x0, #8]   (kevent tramp)
		0xF9400803, // ldr x3, [x0, #16]  (evOut)
		0xF9400000, // ldr x0, [x0, #0]   (kq fd)
		0xD2800001, // movz x1, #0
		0xD2800002, // movz x2, #0
		0xD2800024, // movz x4, #1
		0xD2800005, // movz x5, #0
		0xD63F0120, // blr x9
		0xA8C27BFD, // ldp x29, x30, [sp], #32
		0xD65F03C0, // ret
	}
	semInsns := []uint32{
		0xA9BE7BFD,
		0xF9000BE0,
		0xF9400809,
		0xF9400000,
		0x92800001,
		0xD63F0120,
		0xF9400BE2,
		0xF9400442,
		0xF9400043,
		0x91000463,
		0xF9000043,
		0xD2800000,
		0xA8C27BFD,
		0xD65F03C0,
	}
	nestedOuterInsns := []uint32{
		0xA9BE7BFD,
		0xF9000BE0,
		0xF9400809, // bridge tramp
		0xD63F0120, // blr x9
		0xF9400BE2,
		0xF9400442, // counter ptr
		0xF9400043,
		0x91000463,
		0xF9000043,
		0xD2800000,
		0xA8C27BFD,
		0xD65F03C0,
	}
	nestedHelperInsns := []uint32{
		0xA9BE7BFD,
		0xF9400409, // wait tramp at [x0+8]
		0xF9400000, // sem at [x0+0]
		0x92800001, // FOREVER
		0xD63F0120, // blr wait
		0xA8C27BFD,
		0xD65F03C0,
	}
	code := make([]byte, 4096)
	writeBlock := func(off int, words []uint32) {
		for i, w := range words {
			binary.LittleEndian.PutUint32(code[off+i*4:], w)
		}
	}
	writeBlock(0x000, keventInsns)
	writeBlock(0x100, semInsns)
	writeBlock(0x200, nestedOuterInsns)
	writeBlock(0x300, nestedHelperInsns)
	m.Map(uint64(0x1_0000_0000), code, "code")

	img := &macho.Image{
		Sections: map[string]macho.Section{},
		ImportByID: map[uint32]*macho.ImportSym{
			1: {Name: "_dispatch_semaphore_wait", LibName: "libSystem.B.dylib"},
			2: {Name: "_kevent", LibName: "libSystem.B.dylib"},
			3: {Name: "_test_nested_bridge", LibName: "libSystem.B.dylib"},
		},
	}
	if err := rt.AttachImage(img); err != nil {
		t.Fatal(err)
	}
	rt.CPU.DisableCpp = true

	var nestedWaitRet uint64 = 999
	rt.RegisterSymbol("_test_nested_bridge", func(rt *objc.Runtime) {
		ctx := rt.CPU.X[0]
		res, err := rt.CPU.Call(0x1_0000_0300, ctx)
		if err != nil {
			t.Errorf("nested CPU.Call failed: %v", err)
		}
		nestedWaitRet = res
		rt.CPU.X[0] = res
	})

	call := func(name string, args ...uint64) uint64 {
		t.Helper()
		fn := rt.SymbolHandlers[name]
		clear(rt.CPU.X[:])
		copy(rt.CPU.X[:], args)
		fn(rt)
		return rt.CPU.X[0]
	}

	// 1. Kevent worker parked BEFORE semaphore worker must NOT steal _dispatch_semaphore_signal wakeup,
	//    and parking must NOT inflate rt.CPU.Steps by 2,000,000.
	kq := call("_kqueue")
	evOut := m.Calloc(1, 64)
	kCtx := m.Calloc(3, 8)
	m.Write64(kCtx+0, kq)
	m.Write64(kCtx+8, uint64(mem.ImportBase+2*4))
	m.Write64(kCtx+16, evOut)

	sem := call("_dispatch_semaphore_create", 0)
	semCounter := m.Calloc(1, 8)
	sCtx := m.Calloc(3, 8)
	m.Write64(sCtx+0, sem)
	m.Write64(sCtx+8, semCounter)
	m.Write64(sCtx+16, uint64(mem.ImportBase+1*4))

	call("_pthread_create", m.Calloc(1, 8), 0, 0x1_0000_0000, kCtx)
	call("_pthread_create", m.Calloc(1, 8), 0, 0x1_0000_0100, sCtx)

	steps0 := rt.CPU.Steps
	env.PumpThreads(2)
	stepsDelta := rt.CPU.Steps - steps0
	if stepsDelta >= 500_000 {
		t.Fatalf("ParkCurrentWorker inflated CPU.Steps by %d (expected < 500000)", stepsDelta)
	}

	// Signal sem and wake via WakeWorkers(sem, false): even within a single round where round>0 doesn't auto-unpark,
	// wakeThreadsForCond(sem, false) must wake the sem worker (not the kevent worker!).
	call("_dispatch_semaphore_signal", sem)
	env.PumpThreads(2)
	if got := m.Read64(semCounter); got != 1 {
		t.Fatalf("sem worker did not acquire signal when kevent worker was parked ahead of it: got %d", got)
	}

	// 2. Nested rt.CPU.Call inside a worker calling _dispatch_semaphore_wait while an async task signals sem.
	semNested := call("_dispatch_semaphore_create", 0)
	nestedCounter := m.Calloc(1, 8)
	nCtx := m.Calloc(3, 8)
	m.Write64(nCtx+0, semNested)
	m.Write64(nCtx+8, uint64(mem.ImportBase+1*4)) // for helper
	outerCtx := m.Calloc(3, 8)
	m.Write64(outerCtx+0, semNested)
	m.Write64(outerCtx+8, nestedCounter)
	m.Write64(outerCtx+16, uint64(mem.ImportBase+3*4))
	// Overwrite _test_nested_bridge to pass nCtx to helper and let an async queue task signal semNested.
	rt.RegisterSymbol("_test_nested_bridge", func(rt *objc.Runtime) {
		rt.AsyncQueue = append(rt.AsyncQueue, objc.DispatchTask{
			Due: time.Now().Add(4 * time.Millisecond),
			Fn: func() {
				fn := rt.SymbolHandlers["_dispatch_semaphore_signal"]
				savedX0 := rt.CPU.X[0]
				rt.CPU.X[0] = semNested
				fn(rt)
				rt.CPU.X[0] = savedX0
			},
		})
		res, err := rt.CPU.Call(0x1_0000_0300, nCtx)
		if err != nil {
			t.Errorf("nested CPU.Call failed: %v", err)
		}
		nestedWaitRet = res
		rt.CPU.X[0] = res
	})
	call("_pthread_create", m.Calloc(1, 8), 0, 0x1_0000_0200, outerCtx)
	env.PumpThreads(4)
	if nestedWaitRet != 0 || m.Read64(nestedCounter) != 1 {
		t.Fatalf("nested worker semaphore wait failed: waitRet=%d outerCounter=%d", nestedWaitRet, m.Read64(nestedCounter))
	}

	// 3. Main-thread _dispatch_semaphore_wait waiting on a delayed async task (Due 6ms in future).
	semMain := call("_dispatch_semaphore_create", 0)
	rt.AsyncQueue = append(rt.AsyncQueue, objc.DispatchTask{
		Due: time.Now().Add(6 * time.Millisecond),
		Fn: func() {
			fn := rt.SymbolHandlers["_dispatch_semaphore_signal"]
			savedX0 := rt.CPU.X[0]
			rt.CPU.X[0] = semMain
			fn(rt)
			rt.CPU.X[0] = savedX0
		},
	})
	if got := call("_dispatch_semaphore_wait", semMain, ^uint64(0)); got != 0 {
		t.Fatalf("main-thread _dispatch_semaphore_wait failed to await pending delayed async signal: got %d", got)
	}
}

func TestV063MmapMultipleHolePunchNoPrematureFree(t *testing.T) {
	v := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	env := NewEnv(rt, v)
	img := &macho.Image{Sections: map[string]macho.Section{}, ImportByID: map[uint32]*macho.ImportSym{}}
	if err := rt.AttachImage(img); err != nil {
		t.Fatal(err)
	}
	call := func(name string, args ...uint64) uint64 {
		t.Helper()
		fn := rt.SymbolHandlers[name]
		clear(rt.CPU.X[:])
		copy(rt.CPU.X[:], args)
		fn(rt)
		return rt.CPU.X[0]
	}

	// Allocate 64 KiB anonymous mapping and punch two separate holes:
	// Hole #1: [16K, 32K) -> leaves [0, 16K) and [32K, 64K)
	// Hole #2: [4K, 8K) inside the first span -> splits [0, 16K) into [0, 4K) + [8K, 16K) while [32K, 64K) MUST survive!
	const total = 64 * 1024
	ptr := call("_mmap", 0, total, 3, 0x1002, math.MaxUint64, 0)
	if ptr == 0 || ptr == math.MaxUint64 {
		t.Fatalf("_mmap failed: 0x%x", ptr)
	}
	m.Write32(ptr+48*1024, 0xCAFEBABE)

	if got := call("_munmap", ptr+16*1024, 16*1024); got != 0 {
		t.Fatalf("hole #1 _munmap = %d", got)
	}
	if got := call("_munmap", ptr+4*1024, 4*1024); got != 0 {
		t.Fatalf("hole #2 _munmap = %d", got)
	}

	env.mmapMu.Lock()
	entry := env.mmapAllocs[ptr]
	spanCount := 0
	if entry != nil {
		spanCount = len(entry.spans)
	}
	env.mmapMu.Unlock()
	if spanCount != 3 {
		t.Fatalf("expected 3 remaining spans after double hole punch, got %d", spanCount)
	}

	// Unmap the first two pieces [0, 4K) and [8K, 16K): [32K, 64K) is STILL mapped, so rawBase MUST NOT be freed!
	call("_munmap", ptr, 4*1024)
	call("_munmap", ptr+8*1024, 8*1024)
	if _, ok := m.AllocInfo(ptr); !ok {
		t.Fatal("backing memory freed prematurely while [32K, 64K) span was still mapped (slice aliasing UAF)")
	}
	if got := m.Read32(ptr + 48*1024); got != 0xCAFEBABE {
		t.Fatalf("tail span corrupted: got 0x%x, want 0xCAFEBABE", got)
	}

	// Unmapping the final [32K, 64K) span now releases the backing allocation cleanly.
	call("_munmap", ptr+32*1024, 32*1024)
	if _, ok := m.AllocInfo(ptr); ok {
		t.Fatal("backing memory was not freed after unmapping final span")
	}
}

func TestV063WorkerStartUnderNonZeroCallDepthParksOnSemaphore(t *testing.T) {
	v := NewVFS("")
	m := mem.New()
	rt := objc.New(m)
	env := NewEnv(rt, v)

	// Worker calls _dispatch_semaphore_wait(sem, DISPATCH_TIME_FOREVER), writes return value to [ctx+16],
	// increments counter at [ctx+8], and returns.
	insns := []uint32{
		0xA9BE7BFD, // stp x29, x30, [sp, #-32]!
		0xF9000BE0, // str x0, [sp, #16]
		0xF9400C09, // ldr x9, [x0, #24]
		0xF9400000, // ldr x0, [x0, #0]
		0x92800001, // movn x1, #0 (DISPATCH_TIME_FOREVER)
		0xD63F0120, // blr x9
		0xF9400BE2, // ldr x2, [sp, #16]
		0xF9400844, // ldr x4, [x2, #16]
		0xF9000080, // str x0, [x4, #0]
		0xF9400442, // ldr x2, [x2, #8]
		0xF9400043, // ldr x3, [x2, #0]
		0x91000463, // add x3, x3, #1
		0xF9000043, // str x3, [x2, #0]
		0xD2800000, // movz x0, #0
		0xA8C27BFD, // ldp x29, x30, [sp], #32
		0xD65F03C0, // ret
	}
	code := make([]byte, 4096)
	for i, w := range insns {
		binary.LittleEndian.PutUint32(code[i*4:], w)
	}
	m.Map(uint64(0x1_0000_0000), code, "code")

	img := &macho.Image{
		Sections: map[string]macho.Section{},
		ImportByID: map[uint32]*macho.ImportSym{
			1: {Name: "_dispatch_semaphore_wait", LibName: "libSystem.B.dylib"},
		},
	}
	if err := rt.AttachImage(img); err != nil {
		t.Fatal(err)
	}
	rt.CPU.DisableCpp = true

	call := func(name string, args ...uint64) uint64 {
		t.Helper()
		fn := rt.SymbolHandlers[name]
		clear(rt.CPU.X[:])
		copy(rt.CPU.X[:], args)
		fn(rt)
		return rt.CPU.X[0]
	}

	sem := call("_dispatch_semaphore_create", 0)
	counterPtr := m.Calloc(1, 8)
	waitRetPtr := m.Calloc(1, 8)
	m.Write64(waitRetPtr, 0xDEAD)
	ctxPtr := m.Calloc(4, 8)
	m.Write64(ctxPtr+0, sem)
	m.Write64(ctxPtr+8, counterPtr)
	m.Write64(ctxPtr+16, waitRetPtr)
	m.Write64(ctxPtr+24, uint64(mem.ImportBase+1*4))

	call("_pthread_create", m.Calloc(1, 8), 0, 0x1_0000_0000, ctxPtr)

	// Simulate pumping threads from inside a nested rt.CPU.Call (CallDepth == 1), as real iOS apps do.
	rt.CPU.CallDepth = 1
	env.PumpThreads(2)
	if got := m.Read64(counterPtr); got != 0 {
		t.Fatalf("worker failed to park under caller CallDepth=1 (waitRet=%d, counter=%d)", m.Read64(waitRetPtr), got)
	}

	call("_dispatch_semaphore_signal", sem)
	env.PumpThreads(2)
	rt.CPU.CallDepth = 0

	if got := m.Read64(counterPtr); got != 1 {
		t.Fatalf("worker did not wake after signal: counter=%d waitRet=%d", got, m.Read64(waitRetPtr))
	}
	if got := m.Read64(waitRetPtr); got != 0 {
		t.Fatalf("worker _dispatch_semaphore_wait returned %d, want 0", got)
	}
}
