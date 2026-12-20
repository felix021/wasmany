package elfjni

import (
	"encoding/binary"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/felix021/wasmany/pkg/android/rt"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestLazyRuntimeKeepsJavaStateBeforeELFLoad(t *testing.T) {
	v := vm.New()
	e := rt.NewEnv(v, rt.NewVFS(""))
	r := NewLazy(v, e)
	t.Cleanup(r.Close)
	r.EnableVSyncPacing(true)
	r.MarkBooted()

	addr, data := e.AllocGuestMem(112)
	if addr == 0 || len(data) != 112 {
		t.Fatal("direct buffer allocation failed before native startup")
	}
	binary.LittleEndian.PutUint32(data[0x08:], 0x12345678)
	binary.LittleEndian.PutUint32(data[0x3c:], 108)
	dex := e.AllocArtDexFile(addr, 112)
	if dex == 0 {
		t.Fatal("ART cookie allocation failed before native startup")
	}

	const file = "/data/user/0/app.wasmany.sandbox/files/test"
	if err := e.VFS.WriteFile(file, []byte("java file")); err != nil {
		t.Fatal(err)
	}
	fd := e.OpenNativeFD(file, 0)
	if fd < 0 {
		t.Fatal("native descriptor for Java ParcelFileDescriptor failed")
	}
	e.NativeVSyncHook(123)
	e.NativeTouchHook(0, 0, 1, 1)
	e.NativeKeyHook(0, 1)
	r.PumpALooper()

	method := &vm.Method{Class: v.ResolveClass("Ltest/Unbound;"), Name: "notLoaded", Descriptor: "()I"}
	if value, ex := r.InvokeJNI(method, nil, nil); ex != nil || value.Int() != 0 {
		t.Fatal("cold missing JNI no longer uses the zero-value fallback")
	}
	if err := e.OnBootNativeActivity("not-present"); err == nil {
		t.Fatal("missing native activity library should fail")
	}
	if r.Initialized() || r.Mem != nil || r.CPU != nil || r.TotalARM64Steps() != 0 {
		t.Fatal("ordinary Java hooks allocated the native runtime")
	}
	if err := r.ensureNative(); err != nil {
		t.Fatal(err)
	}
	if !r.Initialized() || !r.vsyncPacing.Load() || !r.booted.Load() {
		t.Fatal("native startup discarded previously configured lifecycle settings")
	}
	if r.Mem.Read32(dex+0x40) != 0x12345678 || r.Mem.Read64(dex+0x50) != addr+108 {
		t.Fatal("native startup lost the staged ART cookie or direct buffer")
	}
	r.Mem.Write32(addr+0x08, 2026)
	if got := binary.LittleEndian.Uint32(data[0x08:]); got != 2026 {
		t.Fatalf("ARM64 and Java no longer share the original direct buffer: %d", got)
	}
	f := r.getFD(fd)
	if f == nil || string(f.Data) != "java file" {
		t.Fatal("native startup discarded a previously opened Java file descriptor")
	}
	e.CloseNativeFD(fd)
	if r.getFD(fd) != nil {
		t.Fatal("Java close failed after native startup")
	}
}

func TestLazyRuntimePacksJavaBuffersAndDexCookies(t *testing.T) {
	v := vm.New()
	e := rt.NewEnv(v, rt.NewVFS(""))
	r := NewLazy(v, e)
	t.Cleanup(r.Close)

	// Check the limit before doing anything that could allocate an ARM64 heap.
	if addr, raw := e.AllocGuestMem((256 << 20) + 1); addr != 0 || raw != nil || len(r.javaRegions) != 0 {
		t.Fatal("oversize cold direct buffer bypassed the native allocation limit")
	}

	const count = 1000
	var addresses, cookies [count]uint64
	var views [count][]byte
	for i := range addresses {
		size := 112 + i%7
		addr, raw := e.AllocGuestMem(size)
		if addr == 0 || addr%16 != 0 || len(raw) != size || cap(raw) != size {
			t.Fatalf("invalid direct buffer %d at %#x with len/cap %d/%d", i, addr, len(raw), cap(raw))
		}
		binary.LittleEndian.PutUint32(raw[0x08:], uint32(i+1))
		cookie := e.AllocArtDexFile(addr, uint64(size))
		if cookie == 0 {
			t.Fatalf("could not allocate cookie %d", i)
		}
		addresses[i], cookies[i], views[i] = addr, cookie, raw
	}
	regions := len(r.javaRegions)
	if regions > 4 || r.Initialized() {
		t.Fatalf("%d buffers and cookies used %d staged regions, ARM64 initialized=%t", count, regions, r.Initialized())
	}
	if err := r.ensureNative(); err != nil {
		t.Fatal(err)
	}
	_, mappings := r.Mem.SnapshotRegions()
	javaMappings := 0
	for _, mapping := range mappings {
		if mapping.Name == "java" {
			javaMappings++
		}
	}
	if javaMappings != regions {
		t.Fatalf("expected %d shared Java mappings, found %d", regions, javaMappings)
	}
	for i, addr := range addresses {
		if got := r.Mem.Read32(cookies[i] + 0x40); got != uint32(i+1) {
			t.Fatalf("cookie %d lost its DEX header, checksum %d", i, got)
		}
		r.Mem.Write32(addr+0x08, uint32(count-i))
		if got := binary.LittleEndian.Uint32(views[i][0x08:]); got != uint32(count-i) {
			t.Fatalf("Java buffer %d lost its shared native backing, value %d", i, got)
		}
	}
}

func TestLazyRuntimeInitializesOnceAndNeverAfterClose(t *testing.T) {
	const count = 12
	v := vm.New()
	var initializations atomic.Int32
	v.LogFunc = func(message string) {
		if message == "[arm64] Initialized native runtime" {
			initializations.Add(1)
		}
	}
	r := NewLazy(v, rt.NewEnv(v, rt.NewVFS("")))
	start := make(chan struct{})
	var group sync.WaitGroup
	group.Add(count + 1)
	for i := 0; i < count; i++ {
		go func() {
			defer group.Done()
			<-start
			if err := r.ensureNative(); err != nil && !errors.Is(err, errRuntimeClosed) {
				t.Errorf("starting native runtime: %v", err)
			}
		}()
	}
	go func() {
		defer group.Done()
		<-start
		r.Close()
	}()
	close(start)
	group.Wait()
	if r.Initialized() && initializations.Load() != 1 || !r.Initialized() && initializations.Load() != 0 {
		t.Fatalf("initialized=%t, allocations=%d", r.Initialized(), initializations.Load())
	}
	if err := r.ensureNative(); !errors.Is(err, errRuntimeClosed) {
		t.Fatalf("restarting closed runtime: %v", err)
	}
	cold := NewLazy(v, nil)
	cold.Close()
	if err := cold.LoadLibrary("closed", nil); !errors.Is(err, errRuntimeClosed) || cold.Mem != nil || cold.CPU != nil {
		t.Fatalf("request after a cold close allocated native resources: %v", err)
	}
}

func TestLazyJniAPK(t *testing.T) {
	path := os.Getenv("WASMANY_LAZYJNI_APK")
	if path == "" {
		t.Skip("set WASMANY_LAZYJNI_APK to the APK built by mobile/tests/lazyjni/build.sh")
	}
	apk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	v := vm.New()
	e := rt.NewEnv(v, rt.NewVFS(t.TempDir()))
	r := NewLazy(v, e)
	t.Cleanup(r.Close)
	e.LoadNativeLibrary = r.LoadFromAPK
	v.NativeFallback = r.InvokeJNI
	if err := e.MountAPK(apk); err != nil {
		t.Fatal(err)
	}
	if err := e.Boot(); err != nil {
		t.Fatal(err)
	}
	// The test app keeps an ARM64 library in its APK and allocates a direct
	// buffer during Java boot. Neither operation should start ARM64.
	if r.Initialized() || r.Mem != nil || r.CPU != nil {
		t.Fatal("an APK library entry or Java direct buffer started native code")
	}
	node := func(text string) *rt.UINodeSnap {
		t.Helper()
		var find func(*rt.UINodeSnap) *rt.UINodeSnap
		find = func(n *rt.UINodeSnap) *rt.UINodeSnap {
			if n == nil || n.Text == text {
				return n
			}
			for _, ch := range n.Children {
				if match := find(ch); match != nil {
					return match
				}
			}
			return nil
		}
		snap := e.ExportUI()
		if n := find(snap.Root); n != nil {
			return n
		}
		t.Fatalf("missing %q in guest UI", text)
		return nil
	}
	tap := func(text string) {
		t.Helper()
		if !e.TapView(node(text).ID) {
			t.Fatalf("unable to tap %q", text)
		}
	}
	node("Java ready")
	tap("Call missing JNI")
	node("Missing JNI 0")
	if r.Initialized() {
		t.Fatal("missing JNI call allocated native machine")
	}
	for i := 0; i < 1000; i++ {
		buffer, ex := v.CallStatic("Ljava/nio/ByteBuffer;", "allocateDirect", "(I)Ljava/nio/ByteBuffer;", vm.IntVal(120))
		if ex != nil || buffer.Ref == nil || buffer.Ref.GetField("_addr").Long() == 0 {
			t.Fatalf("Java direct buffer %d failed before native startup", i)
		}
	}
	if r.Initialized() || len(r.javaRegions) > 2 {
		t.Fatalf("direct buffers affected native activation or used %d regions", len(r.javaRegions))
	}
	r.MarkBooted()
	tap("Load native")
	node("Native result 42 / buffer 43")
	if !r.Initialized() || !r.HasLoadedLibraries() || r.TotalARM64Steps() == 0 {
		t.Fatal("real ELF/JNI did not initialize and execute")
	}

	// An absolute System.load path resolves from guest VFS as well as APK.
	vfsEnv := rt.NewEnv(vm.New(), rt.NewVFS(t.TempDir()))
	vfsEnv.VM.LogFunc = func(message string) { t.Log(message) }
	vfsRuntime := NewLazy(vfsEnv.VM, vfsEnv)
	t.Cleanup(vfsRuntime.Close)
	if err := vfsEnv.MountAPK(apk); err != nil {
		t.Fatal(err)
	}
	target := vfsEnv.VFS.DataDir + "/files/liblazyjni.so"
	if err := vfsEnv.VFS.WriteFile(target, vfsEnv.APKFiles["lib/arm64-v8a/liblazyjni.so"]); err != nil {
		t.Fatal(err)
	}
	if err := vfsRuntime.LoadFromAPK(target); err != nil || !vfsRuntime.Initialized() {
		t.Fatalf("load from an absolute guest path: %v", err)
	}
}

func BenchmarkAndroidNativeStartup(b *testing.B) {
	for _, test := range []struct {
		name string
		new  func(*vm.VM, *rt.Env) *Runtime
	}{
		{"JavaOnly", NewLazy},
		{"ELFInitialized", New},
	} {
		b.Run(test.name, func(b *testing.B) {
			v := vm.New()
			v.LogFunc = func(string) {}
			e := rt.NewEnv(v, rt.NewVFS(""))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				test.new(v, e).Close()
			}
		})
	}
}
