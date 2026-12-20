package harmony

import (
	"math"
	"runtime"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

func newNapiRefModule(t *testing.T) (*nativeModule, uint64, func(string, ...uint64) uint64) {
	t.Helper()
	memory := mem.NewModule()
	module := &nativeModule{cpu: arm64.New(memory, nil), rt: &Runtime{hasNativePackages: true}}
	scratch := memory.Calloc(1, 64)
	call := func(name string, args ...uint64) uint64 {
		t.Helper()
		cpu := module.cpu
		clear(cpu.X[:])
		cpu.X[0] = napiEnv
		copy(cpu.X[1:], args)
		status, err := module.napi(name, cpu)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return status
	}
	return module, scratch, call
}

func TestNapiReferenceTransitions(t *testing.T) {
	m, out, call := newNapiRefModule(t)
	memory := m.cpu.Mem
	checkOK := func(name string, args ...uint64) {
		t.Helper()
		if status := call(name, args...); status != 0 {
			t.Fatalf("%s returned %d", name, status)
		}
	}
	checkOK("napi_create_object", out)
	obj, ok := m.value(memory.Read64(out))
	if !ok {
		t.Fatal("missing object handle")
	}
	obj.props["payload"] = pandaVal{kind: pvInt, i: 42}
	obj.props["cycle"] = obj
	owner := map[string]pandaVal{"root": obj}

	checkOK("napi_create_reference", memory.Read64(out), 2, out+8)
	ref := memory.Read64(out + 8)
	checkOK("napi_reference_unref", ref, out+16)
	if got := memory.Read32(out + 16); got != 1 {
		t.Fatalf("2 -> 1 returned %d", got)
	}
	checkOK("napi_reference_unref", ref, out+16)
	if got := memory.Read32(out + 16); got != 0 {
		t.Fatalf("1 -> 0 returned %d", got)
	}
	m.dropHandles(0)
	runtime.GC()
	checkOK("napi_get_reference_value", ref, out)
	v, live := m.value(memory.Read64(out))
	if !live || v.props["payload"].i != 42 || len(v.props) != 2 {
		t.Fatal("reachable weak object lost its properties or gained hidden properties")
	}
	runtime.KeepAlive(owner)

	checkOK("napi_reference_ref", ref, out+16)
	if got := memory.Read32(out + 16); got != 1 {
		t.Fatalf("0 -> 1 returned %d", got)
	}
	delete(owner, "root")
	m.dropHandles(0)
	runtime.GC()
	checkOK("napi_get_reference_value", ref, out)
	if got, ok := m.value(memory.Read64(out)); !ok || got.props["payload"].i != 42 {
		t.Fatal("promoted reference did not retain the object")
	}

	checkOK("napi_reference_unref", ref, 0)
	m.dropHandles(0)
	runtime.GC()
	checkOK("napi_get_reference_value", ref, out)
	if got := memory.Read64(out); got != 0 {
		t.Fatalf("collected weak reference returned handle %d", got)
	}
	checkOK("napi_reference_ref", ref, out+16)
	if got := memory.Read32(out + 16); got != 0 {
		t.Fatalf("ref resurrected a collected object, count %d", got)
	}
	if status := call("napi_reference_unref", ref, out+16); status != napiGenericFailure {
		t.Fatalf("unref at zero returned %d", status)
	}
	checkOK("napi_delete_reference", ref)
	if call("napi_get_reference_value", ref, out) != napiInvalidArg {
		t.Fatal("deleted reference remained valid")
	}
}

func TestNapiInitialWeakReferenceSurvivesOnlyThroughLiveValues(t *testing.T) {
	for _, kind := range []string{"array", "Ark literal", "buffer"} {
		t.Run(kind, func(t *testing.T) {
			m, out, call := newNapiRefModule(t)
			memory := m.cpu.Mem
			checkOK := func(name string, args ...uint64) {
				t.Helper()
				if status := call(name, args...); status != 0 {
					t.Fatalf("%s returned %d", name, status)
				}
			}
			checkOK("napi_open_handle_scope", out+8)
			switch kind {
			case "Ark literal":
				ctx := pandaExecCtx{rt: m.rt}
				value := ctx.runPandaMethod(&PandaMethod{Code: []byte{4, 0x64}}, 0, nil)
				if value.kind != pvObj || ctx.unsupported != "" {
					t.Fatalf("Ark object creation failed: %s", ctx.unsupported)
				}
				memory.Write64(out, m.handle(value))
			case "buffer":
				checkOK("napi_create_arraybuffer", 8, 0, out)
			default:
				checkOK("napi_create_array", out)
			}
			checkOK("napi_create_reference", memory.Read64(out), 0, out+16)
			ref := memory.Read64(out + 16)

			runtime.GC()
			checkOK("napi_get_reference_value", ref, out)
			if memory.Read64(out) == 0 {
				t.Fatal("weak object was collected while its handles were open")
			}
			checkOK("napi_close_handle_scope", memory.Read64(out+8))
			runtime.GC()
			checkOK("napi_get_reference_value", ref, out)
			if memory.Read64(out) != 0 {
				t.Fatal("weak object survived closing the only scope")
			}
		})
	}
}

func TestNapiReferenceValidationKeepsCounts(t *testing.T) {
	m, out, call := newNapiRefModule(t)
	memory := m.cpu.Mem
	legacy := m.handle(pandaVal{kind: pvObj, props: map[string]pandaVal{}})
	if call("napi_create_reference", legacy, 0, out) != napiGenericFailure {
		t.Fatal("a value without explicit identity acquired a weak reference")
	}
	if call("napi_create_reference", legacy, 1, out) != 0 {
		t.Fatal("existing strong-reference behavior was lost")
	}
	ref := memory.Read64(out)
	if call("napi_reference_unref", ref, out+8) != napiGenericFailure || m.refs[ref].count != 1 {
		t.Fatal("failed demotion changed the strong count")
	}
	if call("napi_reference_ref", ref, 1) != napiInvalidArg || m.refs[ref].count != 1 {
		t.Fatal("invalid output pointer changed the count")
	}

	if call("napi_create_reference", legacy, math.MaxUint32, out) != 0 {
		t.Fatal("could not create reference at maximum count")
	}
	ref = memory.Read64(out)
	if call("napi_reference_ref", ref, out+8) != napiGenericFailure || m.refs[ref].count != math.MaxUint32 {
		t.Fatal("reference count overflowed")
	}
}
