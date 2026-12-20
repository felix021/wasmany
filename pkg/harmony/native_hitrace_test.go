package harmony

import (
	"bytes"
	"runtime/trace"
	"strings"
	"testing"
)

func TestCompiledNativeHiTrace(t *testing.T) {
	rt, err := NewRuntime(nativePthreadHAP(t), "native-pthread.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	if ui.RenderMode != "abc" || ui.Diagnostic != "" {
		t.Fatalf("native pthread startup: %s %s", ui.RenderMode, ui.Diagnostic)
	}
	so := rt.Files["libs/arm64-v8a/libpthread_demo.so"]
	for _, tc := range []struct{ old, replacement, diagnostic string }{
		{nativeHiTraceLibrary, "libm.so" + strings.Repeat("\x00", len(nativeHiTraceLibrary)-len("libm.so")), "requires " + nativeHiTraceLibrary},
		{"OH_HiTrace_StartTrace", "OH_HiTrace_OtherTrace", "unavailable " + nativeHiTraceLibrary},
	} {
		changed := bytes.ReplaceAll(so, []byte(tc.old), []byte(tc.replacement))
		if bytes.Equal(changed, so) {
			t.Fatalf("SDK guest lacks %s", tc.old)
		}
		if _, err := linkNative(changed, maxNativeBytes); err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
			t.Fatalf("%s linker diagnostic: %v", tc.old, err)
		}
	}
	button := findTaskNode(&ui.Root, "Button", "Run joined threads")
	if button == nil {
		t.Fatal("missing pthread action")
	}
	var recording bytes.Buffer
	if err := trace.Start(&recording); err != nil {
		t.Fatal(err)
	}
	ui = rt.DispatchAction(button.Action, "")
	trace.Stop()
	if ui.Diagnostic != "" || ui.State["joined"] != "201" {
		t.Fatalf("SDK guest trace action: %s %v", ui.Diagnostic, ui.State)
	}
	for _, label := range []string{"wasmany-sdk-worker", "wasmany-sdk-nested-worker", "wasmany-sdk-main", "wasmany-sdk-cross-thread"} {
		if !bytes.Contains(recording.Bytes(), []byte(label)) {
			t.Fatalf("host execution trace is missing %q", label)
		}
	}
	state := &rt.nativeHiTrace
	if len(state.main.frames) != 0 || len(state.async) != 0 {
		t.Fatal("SDK action left paired trace tasks open")
	}
}

func TestNativeHiTraceTaskLifetime(t *testing.T) {
	first, name, _ := newNapiRefModule(t)
	second, otherName, _ := newNapiRefModule(t)
	second.rt = first.rt
	first.cpu.Mem.WriteBytes(name, []byte("work\x00"))
	second.cpu.Mem.WriteBytes(otherName, []byte("work\x00"))
	state := &first.rt.nativeHiTrace
	call := func(m *nativeModule, fn string, label, id uint64) {
		t.Helper()
		m.cpu.X[0], m.cpu.X[1] = label, id
		m.hiTraceCall(fn, m.cpu)
	}
	call(first, "OH_HiTrace_StartTrace", name, 0)
	if len(state.main.frames) != 0 {
		t.Fatal("disabled host tracing retained a task")
	}
	var recording bytes.Buffer
	if err := trace.Start(&recording); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(trace.Stop)
	call(first, "OH_HiTrace_StartTrace", name, 0)
	first.cpu.Mem.WriteBytes(name, bytes.Repeat([]byte("x"), nativeHiTraceNameMax))
	call(first, "OH_HiTrace_StartTrace", name, 0)
	call(first, "OH_HiTrace_FinishTrace", 0, 0)
	if len(state.main.frames) != 1 || state.main.skipped != 0 {
		t.Fatal("overlong inner label ended the outer task")
	}
	call(first, "OH_HiTrace_FinishTrace", 0, 0)
	first.cpu.Mem.WriteBytes(name, []byte("work\x00"))
	for range nativeHiTraceDepth + 2 {
		call(first, "OH_HiTrace_StartTrace", name, 0)
	}
	if len(state.main.frames) != nativeHiTraceDepth || state.main.skipped != 2 {
		t.Fatal("synchronous nesting was not bounded")
	}
	for range 2 {
		call(first, "OH_HiTrace_FinishTrace", 0, 0)
	}
	if len(state.main.frames) != nativeHiTraceDepth {
		t.Fatal("overflowed starts popped legitimate outer tasks")
	}
	first.pthreads.active = &nativePthread{}
	call(first, "OH_HiTrace_StartTrace", name, 0)
	call(first, "OH_HiTrace_FinishTrace", 0, 0)
	call(first, "OH_HiTrace_FinishTrace", 0, 0)
	if len(state.main.frames) != nativeHiTraceDepth {
		t.Fatal("worker finished a synchronous main task")
	}
	first.pthreads.active = nil
	call(first, "OH_HiTrace_StartAsyncTrace", name, 4)
	original := state.async[nativeHiTraceKey{name: "work", id: 4}]
	call(second, "OH_HiTrace_StartAsyncTrace", otherName, 4)
	if state.async[nativeHiTraceKey{name: "work", id: 4}] != original {
		t.Fatal("a duplicate asynchronous start replaced the first task")
	}
	call(second, "OH_HiTrace_FinishAsyncTrace", otherName, 5)
	if len(state.async) != 1 {
		t.Fatal("wrong async task ID matched")
	}
	call(second, "OH_HiTrace_FinishAsyncTrace", otherName, 4)
	if len(state.async) != 0 {
		t.Fatal("matching completion in another module left task open")
	}
	call(first, "OH_HiTrace_StartAsyncTrace", name, 6)
	call(second, "OH_HiTrace_StartAsyncTrace", otherName, 7)
	first.closeHiTrace()
	if len(state.main.frames) != 0 || len(state.async) != 1 || state.async[nativeHiTraceKey{name: "work", id: 7}].owner != second {
		t.Fatal("module cleanup did not clear only its own pending traces")
	}
	second.closeHiTrace()
}
