package harmony

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/cpu/elf64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

func nativePthreadHAP(t testing.TB) []byte {
	t.Helper()
	path := os.Getenv("WASMANY_NATIVE_PTHREAD_HAP")
	if path == "" {
		if os.Getenv("OHOS_NATIVE_SDK") == "" {
			t.Skip("set OHOS_NATIVE_SDK or WASMANY_NATIVE_PTHREAD_HAP to test the native pthread ABI")
		}
		dir := t.TempDir()
		if out, err := exec.Command("bash", "../../mobile/tests/nativepthread/build.sh", dir).CombinedOutput(); err != nil {
			t.Fatalf("build native pthread HAP: %v %s", err, out)
		}
		path = filepath.Join(dir, "native-pthread.hap")
	}
	hap, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return hap
}

func TestCompiledNativePthread(t *testing.T) {
	hap := nativePthreadHAP(t)
	start := func() *Runtime {
		t.Helper()
		rt, err := NewRuntime(hap, "native-pthread.hap")
		if err != nil {
			t.Fatal(err)
		}
		ui := rt.ExportUI()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" || ui.State["async"] != "0" || ui.State["joined"] != "0" {
			t.Fatalf("native pthread startup: %s %s %v", ui.RenderMode, ui.Diagnostic, ui.State)
		}
		return rt
	}
	rt, other := start(), start()
	m := rt.native["libpthread_demo.so"]
	base := rt.nativeBytes
	dispatch := func(label string) UIExport {
		t.Helper()
		ui := rt.ExportUI()
		button := findTaskNode(&ui.Root, "Button", label)
		if button == nil {
			t.Fatalf("missing %s", label)
		}
		ui = rt.DispatchAction(button.Action, "")
		if ui.Diagnostic != "" {
			t.Fatal(ui.Diagnostic)
		}
		return ui
	}
	for range 2 {
		ui := dispatch("Run joined threads")
		if ui.State["joined"] != "201" {
			t.Fatalf("joined native pthreads did not complete: %v", ui.State)
		}
		if rt.nativeBytes != base || rt.nativeThreadCount != 0 || len(m.pthreads.keys)+len(m.pthreads.mutexes)+len(m.pthreads.rwlocks)+len(m.pthreads.onceOwners) != 0 {
			t.Fatal("join retained thread, TLS, mutex or stack allocation")
		}
	}

	notifications := 0
	rt.SetVSyncNotifier(func() { notifications++ })
	ui := dispatch("Start detached thread")
	if ui.State["async"] != "1" || notifications != 1 || rt.nativeThreadCount != 1 {
		t.Fatalf("expected scheduled detached worker: %v (%d notifications)", ui.State, notifications)
	}
	rt.SetBackgrounded(true)
	if rt.TickVSync(16) || rt.nativeThreadCount != 1 || rt.ExportUI().State["async"] != "1" {
		t.Fatal("detached work ran while backgrounded")
	}
	rt.SetBackgrounded(false)
	const firstFrame = 32
	if rt.TickVSync(firstFrame) || rt.nativeThreadCount != 1 || rt.ExportUI().State["async"] != "1" {
		t.Fatal("detached worker did not yield after its first bounded frame")
	}
	for tick := firstFrame + 16; tick < firstFrame+16*12; tick += 16 {
		rt.TickVSync(float64(tick))
		if rt.ExportUI().State["async"] == "3" {
			break
		}
	}
	ui = rt.ExportUI()
	if ui.Diagnostic != "" || ui.State["async"] != "3" || rt.nativeThreadCount != 0 || len(m.uv.handles) != 0 {
		t.Fatalf("thread did not hand off exactly one callback to the main loop: %s %v", ui.Diagnostic, ui.State)
	}
	if rt.nativeBytes != base+uvLoopSize {
		t.Fatalf("retained beyond one N-API libuv loop: %d vs %d", rt.nativeBytes, base+uvLoopSize)
	}
	if rt.TickVSync(500) || other.ExportUI().State["async"] != "0" {
		t.Fatal("thread scheduler remained active after teardown or affected another instance")
	}

	ui = dispatch("Park thread")
	if ui.State["async"] != "4" {
		t.Fatalf("park did not start: %v", ui.State)
	}
	pending := notifications
	if rt.TickVSync(525) || rt.hasReadyNativePthreads() || rt.nativeThreadCount != 1 || notifications != pending {
		t.Fatal("parked native thread requested another frame despite waiting")
	}
	if rt.TickVSync(550) || notifications != pending {
		t.Fatal("waiting native thread polled the host")
	}
	ui = dispatch("Wake thread")
	if ui.State["async"] != "6" || notifications != pending+1 || !rt.TickVSync(575) || rt.nativeThreadCount != 0 {
		t.Fatal("waking a parked thread did not resume and release its stack")
	}

	so := rt.Files["libs/arm64-v8a/libpthread_demo.so"]
	fake := bytes.ReplaceAll(so, []byte("pthread_mutex_trylock\x00"), []byte("pthread_mutex_timedlo\x00"))
	if _, err := linkNative(fake, maxNativeBytes); err == nil || !strings.Contains(err.Error(), "pthread_mutex_timedlo") {
		t.Fatalf("unsupported pthread import unexpectedly linked: %v", err)
	}
}

func BenchmarkCompiledNativePthreadJoin(b *testing.B) {
	rt, err := NewRuntime(nativePthreadHAP(b), "native-pthread.hap")
	if err != nil {
		b.Fatal(err)
	}
	ui := rt.ExportUI()
	btn := findTaskNode(&ui.Root, "Button", "Run joined threads")
	if btn == nil {
		b.Fatalf("missing join probe: %s", ui.Diagnostic)
	}
	b.ReportAllocs()
	for b.Loop() {
		ui = rt.DispatchAction(btn.Action, "")
		if ui.Diagnostic != "" || ui.State["joined"] != "201" {
			b.Fatalf("joined: %s %v", ui.Diagnostic, ui.State)
		}
		btn = findTaskNode(&ui.Root, "Button", "Run joined threads")
		if btn == nil {
			b.Fatal("missing repeat probe")
		}
	}
}

func TestNativePthreadMemoryAndInstructionLimits(t *testing.T) {
	m, out, _ := newNapiRefModule(t)
	c, rt := m.cpu, m.rt
	code := []byte{0, 0, 0, 0x14} // ARM64 b . does not call a trap.
	c.Mem.Map(mem.ImageBase, code, "pthread spin test")
	m.image = &nativeImage{data: code, exec: []elf64.Program{{Filesz: uint64(len(code))}}}
	c.DisableCpp = true
	rt.native = map[string]*nativeModule{"spin": m}
	charge := uint64(pthreadDefaultSize + pthreadTLSSize + pthreadThreadOverhead)
	rt.nativeBytes = maxNativeBytes - charge + 1
	c.X[0], c.X[1], c.X[2] = out, 0, mem.ImageBase
	if status := m.createPthread(c); status != pthreadEAGAIN || c.Mem.Read64(out) != 0 || rt.nativeThreadCount != 0 {
		t.Fatalf("over-budget pthread_create = %d, result %#x", status, c.Mem.Read64(out))
	}
	rt.nativeBytes--
	if status := m.createPthread(c); status != 0 || rt.nativeBytes != maxNativeBytes {
		t.Fatalf("in-budget pthread_create = %d, bytes %d", status, rt.nativeBytes)
	}
	id := c.Mem.Read64(out)
	thread := m.findPthread(id)
	if thread == nil {
		t.Fatal("native thread was not created")
	}
	stack := thread.stack
	once := out + 8
	m.pthreads.active = thread
	thread.cpu.X[0], thread.cpu.X[1] = once, mem.ImageBase
	status, err := m.pthreadOnce(thread.cpu)
	m.pthreads.active = nil
	if status != 0 || err != nil || m.pthreads.onceOwners[once] != id {
		t.Fatalf("start spinning initializer: %d %v", status, err)
	}
	c.X[0], c.X[1] = id, 0
	if status, err := m.joinPthread(c); status != pthreadEAGAIN || err != nil || thread.done ||
		thread.cpu.Steps < pthreadWaitSteps-2 || thread.cpu.Steps > pthreadWaitSteps || !rt.hasReadyNativePthreads() {
		t.Fatalf("spin join should suspend after its wait budget: %d %v", status, err)
	}
	// The limit covers the thread's whole life. Skip to its last few frames.
	thread.cpu.Steps = pthreadMaxSteps - 3*pthreadFrameSteps
	rt.TickVSync(16)
	if thread.done {
		t.Fatalf("worker stopped %d steps early: %v", pthreadMaxSteps-thread.cpu.Steps, thread.err)
	}
	for frame := 1; frame < 5 && rt.hasReadyNativePthreads(); frame++ {
		rt.TickVSync(float64((frame + 1) * 16))
	}
	if !thread.done || thread.err == nil || !strings.Contains(thread.err.Error(), "instructions") ||
		rt.hasReadyNativePthreads() || rt.nativeBytes != maxNativeBytes-charge {
		t.Fatal("per-thread instruction limit did not terminate and unmap the running worker")
	}
	if c.Mem.Read32(once) != 0 || len(m.pthreads.onceOwners) != 0 || len(thread.once) != 0 {
		t.Fatal("failed initializer retained its once control")
	}
	if _, ok := c.Mem.Slice(stack, 1); ok {
		t.Fatal("terminated thread's stack remained mapped")
	}
	if _, ok := c.Mem.Slice(id, 1); ok {
		t.Fatal("terminated thread's TLS remained mapped")
	}
	if status, err := m.joinPthread(c); status != pthreadEIO || err != nil || rt.nativeThreadCount != 0 {
		t.Fatalf("terminal guest error not reported to join: %d %v", status, err)
	}
}

func TestNativePthreadSharesFrameBudgetAcrossModules(t *testing.T) {
	rt := &Runtime{native: make(map[string]*nativeModule)}
	var workers []*nativePthread
	for _, name := range []string{"a", "b", "c"} {
		m, out, _ := newNapiRefModule(t)
		m.rt = rt
		rt.native[name] = m
		c := m.cpu
		code := []byte{0, 0, 0, 0x14} // ARM64 b .
		c.Mem.Map(mem.ImageBase, code, "pthread spin test")
		m.image = &nativeImage{data: code, exec: []elf64.Program{{Filesz: uint64(len(code))}}}
		c.DisableCpp = true
		c.X[0], c.X[2] = out, mem.ImageBase
		if status := m.createPthread(c); status != 0 {
			t.Fatalf("create %s: %d", name, status)
		}
		workers = append(workers, m.findPthread(c.Mem.Read64(out)))
	}
	t.Cleanup(func() {
		for _, m := range rt.native {
			m.releasePthreads()
		}
	})
	if rt.TickVSync(16) {
		t.Fatal("spinning threads requested a new snapshot")
	}
	if a, b, c := workers[0].cpu.Steps, workers[1].cpu.Steps, workers[2].cpu.Steps; a != pthreadQuantum || b != pthreadQuantum || c != 0 {
		t.Fatalf("first frame steps: %d, %d, %d", a, b, c)
	}
	rt.TickVSync(32)
	if a, b, c := workers[0].cpu.Steps, workers[1].cpu.Steps, workers[2].cpu.Steps; a != 2*pthreadQuantum || b != pthreadQuantum || c != pthreadQuantum {
		t.Fatalf("second frame steps: %d, %d, %d", a, b, c)
	}
}
