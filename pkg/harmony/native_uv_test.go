package harmony

import (
	"bytes"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func nativeUVHAP(t testing.TB) []byte {
	t.Helper()
	path := os.Getenv("WASMANY_NATIVE_UV_HAP")
	if path == "" {
		if os.Getenv("OHOS_NATIVE_SDK") == "" {
			t.Skip("set OHOS_NATIVE_SDK or WASMANY_NATIVE_UV_HAP to test the libuv ABI")
		}
		dir := t.TempDir()
		if out, err := exec.Command("bash", "../../mobile/tests/nativeuv/build.sh", dir).CombinedOutput(); err != nil {
			t.Fatalf("build libuv HAP: %v %s", err, out)
		}
		path = filepath.Join(dir, "native-uv.hap")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCompiledNativeUV(t *testing.T) {
	hap := nativeUVHAP(t)
	rt, err := NewRuntime(hap, "native-uv.hap")
	if err != nil {
		t.Fatal(err)
	}
	so := rt.Files["libs/arm64-v8a/libuv_demo.so"]
	bad := bytes.ReplaceAll(so, []byte("uv_async_send"), []byte("uv_pipe_chmod"))
	if _, err := linkNative(bad, maxNativeBytes); err == nil || !strings.Contains(err.Error(), "unavailable libuv.so symbol \"uv_pipe_chmod\"") {
		t.Fatal("unsupported poll was not diagnosed", err)
	}
	bad = bytes.ReplaceAll(so, []byte("libuv.so"), []byte("libm.so\x00"))
	if _, err := linkNative(bad, maxNativeBytes); err == nil || !strings.Contains(err.Error(), "requires libuv.so") {
		t.Fatal("libuv symbol accepted without the library dependency", err)
	}

	notices := 0
	rt.SetVSyncNotifier(func() { notices++ })
	assertState := func(ui UIExport, events string) {
		t.Helper()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" || ui.State["manual"] != "42" ||
			ui.State["events"] != events || findTaskNode(&ui.Root, "Text", "Environment loop: "+events) == nil {
			t.Fatalf("guest libuv state = %s %s %v, wanted manual=42 and events=%s",
				ui.RenderMode, ui.Diagnostic, ui.State, events)
		}
	}
	ui := rt.ExportUI()
	assertState(ui, "0")
	btn := findTaskNode(&ui.Root, "Button", "Send async")
	if btn == nil {
		t.Fatal("missing SDK async button")
	}
	m := rt.native["libuv_demo.so"]
	if m == nil || len(m.uv.handles)+len(m.uv.loops) != 0 || notices != 0 {
		t.Fatal("manual loop did not clean up or scheduled an idle frame")
	}
	assertState(rt.DispatchAction(btn.Action, ""), "0")
	if notices != 1 || len(rt.nativeUV.pending) != 1 || rt.TickVSync(math.NaN()) {
		t.Fatal("a burst of sends did not queue exactly one host wakeup")
	}
	rt.SetBackgrounded(true)
	if rt.TickVSync(16) || notices != 1 {
		t.Fatal("native async delivery ran while backgrounded")
	}
	rt.SetBackgrounded(false)
	if notices != 2 || !rt.TickVSync(33) {
		t.Fatal("pending async notification was not resumed")
	}
	assertState(rt.ExportUI(), "10")
	if notices != 3 || rt.TickVSync(33) || !rt.TickVSync(50) {
		t.Fatal("callback-triggered sends were not deferred to the next turn")
	}
	assertState(rt.ExportUI(), "21")
	if notices != 3 || rt.TickVSync(67) || len(rt.nativeUV.pending) != 0 || len(m.uv.handles) != 0 ||
		len(m.uv.loops) != 1 || m.uv.loops[uvNapiAddr].alive() ||
		rt.nativeBytes != uint64(len(m.image.data))+uvLoopSize+m.uv.strings {
		t.Fatal("closed async handle retained an idle wakeup or loop")
	}

	other, err := NewRuntime(hap, "native-uv.hap")
	if err != nil {
		t.Fatal(err)
	}
	otherUI := other.ExportUI()
	assertState(otherUI, "0")
	otherBtn := findTaskNode(&otherUI.Root, "Button", "Send async")
	other.ApplyAction(otherBtn.Action, "")
	if rt.TickVSync(84) || !other.TickVSync(84) {
		t.Fatal("a runtime consumed another runtime's native notifications")
	}
	assertState(rt.ExportUI(), "21")
	assertState(other.ExportUI(), "10")
}

func BenchmarkNativeUVBurst(b *testing.B) {
	rt, err := NewRuntime(nativeUVHAP(b), "native-uv.hap")
	if err != nil {
		b.Fatal(err)
	}
	ui := rt.ExportUI()
	if ui.RenderMode != "abc" || ui.Diagnostic != "" {
		b.Fatal(ui.Diagnostic)
	}
	m := rt.native["libuv_demo.so"]
	b.ReportAllocs()
	for b.Loop() {
		ctx := &pandaExecCtx{rt: rt}
		value := ctx.callNative(m.exports.props["probe"], m.exports, nil, 0)
		if ctx.unsupported != "" || value.i != 42 {
			b.Fatal(ctx.unsupported, value.i)
		}
	}
}
