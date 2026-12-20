package harmony

import (
	"os"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

func TestCompiledNativeScope(t *testing.T) {
	path := os.Getenv("WASMANY_NATIVE_SCOPE_HAP")
	if path == "" {
		t.Skip("set WASMANY_NATIVE_SCOPE_HAP to the HAP from mobile/tests/napiscope/build.sh")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rt, err := NewRuntime(data, "native-scope.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	if ui.Diagnostic != "" || ui.RenderMode != "abc" || findTaskNode(&ui.Root, "Text", "Native Scope: 42") == nil {
		t.Fatalf("native scope failed: %s %+v", ui.Diagnostic, ui.Root)
	}
}

func TestNativeNapiScopeCallbackBoundary(t *testing.T) {
	m := &nativeModule{image: &nativeImage{imports: []string{"napi_open_handle_scope", "napi_close_handle_scope", "napi_throw", "napi_get_and_clear_last_exception"}}}
	m.cpu = arm64.New(mem.NewModule(), m.trap)
	m.cpu.DisableCpp = true
	m.cpu.MaxSteps = maxNativeSteps
	const out = mem.HeapBase + 1024
	m.cpu.X[1] = out
	if m.napiScopeCall("napi_open_handle_scope", m.cpu) != 0 {
		t.Fatal("open outer")
	}
	id := m.cpu.Mem.Read64(out)
	handle := m.handle(pandaVal{kind: pvStr, s: "nested"})
	parent := pandaVal{kind: pvStr, s: "parent"}
	m.pending = &parent
	if status, err := m.callGuest(mem.ImportBase+4, napiEnv, id); err != nil || status != 13 {
		t.Fatalf("closed outer scope: %d %v", status, err)
	}
	if _, err := m.callGuest(mem.ImportBase, napiEnv, out); err == nil || !strings.Contains(err.Error(), "unclosed") {
		t.Fatalf("unclosed scope: %v", err)
	}
	if _, err := m.callGuest(mem.ImportBase+8, napiEnv, handle); err == nil || !strings.Contains(err.Error(), "guest exception: nested") {
		t.Fatalf("uncaught exception: %v", err)
	}
	if m.pending != &parent || len(m.scopes) != 1 || len(m.handles) != 1 {
		t.Fatal("callback changed parent")
	}
	m.cpu.X[1] = 0
	if m.napiScopeCall("napi_get_and_clear_last_exception", m.cpu) != 1 || m.pending == nil {
		t.Fatal("invalid output swallowed exception")
	}
	m.cpu.X[1] = out
	if m.napiScopeCall("napi_get_and_clear_last_exception", m.cpu) != 0 || m.pending != nil {
		t.Fatal("pending exception")
	}
	if v, ok := m.value(m.cpu.Mem.Read64(out)); !ok || v.s != "parent" {
		t.Fatal("wrong exception")
	}
	m.cpu.X[1] = id
	if m.napiScopeCall("napi_close_handle_scope", m.cpu) != 0 || len(m.handles) != 0 || len(m.scopes) != 0 {
		t.Fatal("outer scope retained")
	}
	if _, ok := m.value(handle); ok {
		t.Fatal("handle alive after close")
	}
}
