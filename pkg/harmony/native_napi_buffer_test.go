package harmony

import (
	"math"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

func testNapiBufferModule(rt *Runtime) *nativeModule {
	return &nativeModule{rt: rt, cpu: arm64.New(mem.NewModule(), nil)}
}

func TestNativeNapiArrayBufferMappingsAndLifetime(t *testing.T) {
	rt := &Runtime{}
	a, b := testNapiBufferModule(rt), testNapiBufferModule(rt)
	other := testNapiBufferModule(&Runtime{})
	for _, addr := range []uint64{uvDefaultAddr, uvNapiAddr, uvStringsAddr, rawDirMappingBase} {
		a.cpu.Mem.Map(addr, []byte{0x5a}, "fixture")
	}
	attach := func() (pandaVal, uint64, uint64) {
		// The original buffer was allocated by ArkTS. The returned view
		// must keep it alive even when its original handle is gone.
		ctx := &pandaExecCtx{rt: rt}
		buffer := ctx.newByteBuffer("ArrayBuffer", []pandaVal{arkInt(8)})
		view := newArkTypedArray(buffer, typedUint16, 2, 2)
		one, ok := a.mapNapiBuffer(buffer.byteBuffer(), true)
		if !ok || one < napiBufferBase || one >= napiBufferEnd {
			t.Fatalf("first native mapping = %#x", one)
		}
		two, ok := b.mapNapiBuffer(buffer.byteBuffer(), true)
		if !ok || one == two || two < napiBufferBase || two >= napiBufferEnd {
			t.Fatalf("second native mapping = %#x", two)
		}
		if _, ok := other.mapNapiBuffer(buffer.byteBuffer(), true); ok {
			t.Fatal("buffer was mapped across runtime instances")
		}
		return view, one, two
	}
	view, one, two := attach()
	runtime.GC()
	if !view.storeTypedElement(0, arkInt(513)) || b.cpu.Mem.Read16(two+2) != 513 {
		t.Fatal("ArkTS write did not reach the second module's pointer")
	}
	a.cpu.Mem.Write16(one+4, 4660)
	if v := view.loadTypedElement(1); v.i != 4660 || b.cpu.Mem.Read16(two+4) != 4660 {
		t.Fatal("first module's write did not reach ArkTS and the second module")
	}
	for _, addr := range []uint64{uvDefaultAddr, uvNapiAddr, uvStringsAddr, rawDirMappingBase} {
		if a.cpu.Mem.Read8(addr) != 0x5a {
			t.Fatalf("mapping clobbered the region at %#x", addr)
		}
	}
	runtime.KeepAlive(view)
	view = pandaVal{}
	deadline := time.Now().Add(3 * time.Second)
	for {
		runtime.GC()
		rt.napiBuffers.mu.Lock()
		done := rt.napiBuffers.stores == 0 && rt.napiBuffers.bytes == 0 && rt.napiBuffers.mappings == 0
		rt.napiBuffers.mu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("buffer backing and mappings were retained after collecting the view")
		}
		time.Sleep(time.Millisecond)
	}
	for _, probe := range []struct {
		m    *nativeModule
		addr uint64
	}{{a, one}, {b, two}} {
		if _, mapped := probe.m.cpu.Mem.Slice(probe.addr, 8); mapped {
			t.Fatalf("released guest pointer %#x remains mapped", probe.addr)
		}
	}
	if a.cpu.Mem.Read8(uvDefaultAddr) != 0x5a {
		t.Fatal("cleanup disturbed the UV address")
	}
}

func TestNativeNapiBufferBudget(t *testing.T) {
	m := testNapiBufferModule(&Runtime{})
	cpu := m.cpu
	scratch := cpu.Mem.StackTop()
	for i := 0; i < 3; i++ {
		cpu.X[1], cpu.X[2], cpu.X[3] = maxArkBufferBytes, 0, scratch+16
		status, err := m.napi("napi_create_arraybuffer", cpu)
		if err != nil || i < 2 && status != 0 || i == 2 && status != napiGenericFailure {
			t.Fatalf("buffer %d status = %d, error = %v", i, status, err)
		}
	}
	if m.rt.napiBuffers.bytes != maxNapiBufferBytes || len(m.handles) != 2 {
		t.Fatalf("failed allocation altered the retained buffer count")
	}
	cpu.X[1], cpu.X[2], cpu.X[3] = math.MaxUint64, 0, scratch+16
	if status, _ := m.napi("napi_create_arraybuffer", cpu); status != napiInvalidArg {
		t.Fatalf("oversized SDK buffer request got %d", status)
	}
	runtime.KeepAlive(m)
}

func TestNativeNapiTypedArrayElements(t *testing.T) {
	backing := newArkArrayBuffer(make([]byte, 16))
	clamped := newArkTypedArray(backing, typedUint8Clamped, 4, 0)
	for i, n := range []float64{-1, 2.5, 3.5, 256} {
		if !clamped.storeTypedElement(i, pandaFloat(n)) {
			t.Fatal("clamped array refused a number")
		}
	}
	for i, want := range []int64{0, 2, 4, 255} {
		if got := clamped.loadTypedElement(i); got.i != want {
			t.Fatalf("clamped element %d = %d, want %d", i, got.i, want)
		}
	}
	wide := newArkTypedArray(backing, typedBigUint64, 1, 8)
	v := newArkBigInt64(math.MaxUint64, false)
	if !wide.storeTypedElement(0, v) || wide.storeTypedElement(0, arkInt(123)) || wide.loadTypedElement(0).asString() != "18446744073709551615" {
		t.Fatal("BigUint64Array coerced a value or lost high bits")
	}
	if got := newArkBigInt64(0, true); got.truthy() || got.typeName() != "bigint" || got.asString() != "0" {
		t.Fatal("zero BigInt primitive identity is incorrect")
	}
}

func TestCompiledNativeNapiBinary(t *testing.T) {
	file := os.Getenv("WASMANY_NAPI_BINARY_HAP")
	if file == "" {
		t.Skip("set WASMANY_NAPI_BINARY_HAP to a HAP produced by mobile/tests/napi-binary/build.sh")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	start := func() *Runtime {
		t.Helper()
		rt, err := NewRuntime(data, "native-napi-binary.hap")
		if err != nil {
			t.Fatal(err)
		}
		ui := rt.ExportUI()
		for _, label := range []string{"Native binary: 42", "Shared typed array: 4660", "BigInt: -170141183460469231731769289245100592623"} {
			if ui.Diagnostic != "" || findTaskNode(&ui.Root, "Text", label) == nil {
				t.Fatalf("missing %q in %s: %q %+v", label, ui.RenderMode, ui.Diagnostic, ui.Root)
			}
		}
		return rt
	}
	first, second := start(), start()
	a, b := first.native["libbin_demo.so"], second.native["libbin_demo.so"]
	a.cpu.Mem.Write8(napiBufferBase+6, 99)
	if b.cpu.Mem.Read16(napiBufferBase+6) != 4660 || first.napiBuffers == second.napiBuffers {
		t.Fatal("native binary buffers were shared across HAP instances")
	}
}

func BenchmarkNativeNapiBufferLookup(b *testing.B) {
	m := testNapiBufferModule(&Runtime{})
	buf := newArkArrayBuffer(make([]byte, 128))
	if _, ok := m.mapNapiBuffer(buf.byteBuffer(), true); !ok {
		b.Fatal("could not map benchmark buffer")
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := m.mapNapiBuffer(buf.byteBuffer(), true); !ok {
			b.Fatal("could not reuse benchmark buffer")
		}
	}
}
