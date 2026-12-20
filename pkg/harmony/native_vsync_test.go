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

func nativeVSyncHAP(t testing.TB) []byte {
	t.Helper()
	hap := os.Getenv("WASMANY_NATIVE_VSYNC_HAP")
	if hap == "" {
		if os.Getenv("OHOS_NATIVE_SDK") == "" {
			t.Skip("set OHOS_NATIVE_SDK or WASMANY_NATIVE_VSYNC_HAP to test NativeVSync")
		}
		out := t.TempDir()
		if log, err := exec.Command("bash", "../../mobile/tests/nativevsync/build.sh", out).CombinedOutput(); err != nil {
			t.Fatalf("build native VSync HAP: %v %s", err, log)
		}
		hap = filepath.Join(out, "native-vsync.hap")
	}
	data, err := os.ReadFile(hap)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCompiledNativeVSync(t *testing.T) {
	hap := nativeVSyncHAP(t)
	rt, err := NewRuntime(hap, "native-vsync.hap")
	if err != nil {
		t.Fatal(err)
	}
	so := rt.Files["libs/arm64-v8a/libvsync_demo.so"]
	unsupported := bytes.ReplaceAll(so, []byte("OH_NativeVSync_RequestFrameWithMultiCallback"), []byte("OH_NativeVSync_RequestFrameWithOtherCallback"))
	if img, err := linkNative(unsupported, maxNativeBytes); img != nil || err == nil ||
		!strings.Contains(err.Error(), "unavailable libnative_vsync.so symbol") {
		t.Fatal("unsupported import", err)
	}
	noLibrary := bytes.ReplaceAll(so, []byte("libnative_vsync.so"), []byte("libc.so\x00__________"))
	if img, err := linkNative(noLibrary, maxNativeBytes); img != nil || err == nil ||
		!strings.Contains(err.Error(), "requires libnative_vsync.so") {
		t.Fatal("native VSync import accepted without library declaration", err)
	}

	ui := rt.ExportUI()
	check := func(labels ...string) {
		t.Helper()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" {
			t.Fatalf("ABC rendering: %s %q", ui.RenderMode, ui.Diagnostic)
		}
		for _, label := range labels {
			if findTaskNode(&ui.Root, "Text", label) == nil {
				t.Fatalf("missing %q in %+v", label, ui.Root)
			}
		}
	}
	click := func(label string) {
		t.Helper()
		button := findTaskNode(&ui.Root, "Button", label)
		if button == nil {
			t.Fatalf("missing button %q", label)
		}
		ui = rt.DispatchAction(button.Action, "")
		check()
	}
	tick := func(ms float64, labels ...string) {
		t.Helper()
		if !rt.TickVSync(ms) {
			t.Fatal("queued frame did not run", ms)
		}
		ui = rt.ExportUI()
		check(labels...)
	}

	check("Frames: 0")
	notices := 0
	rt.SetVSyncNotifier(func() { notices++ })
	if notices != 1 || len(rt.nativeVSync.pending) != 1 {
		t.Fatal("initial snapshot did not queue a frame")
	}
	tick(16, "Frames: 1", "Trace: 1", "Timestamp: 16000000", "Period: 16666667", "Status: 0")
	first := drawingImage(&ui.Root)
	if first == "" || rt.TickVSync(20) || notices != 1 {
		t.Fatal("initial callback did not present pixels or the idle scheduler remained active")
	}

	click("Request twice")
	if len(rt.nativeVSync.pending) != 1 || notices != 2 || rt.TickVSync(math.NaN()) || rt.TickVSync(16) {
		t.Fatal("single callback replacement, frame de-duplication or timestamp validation failed")
	}
	tick(24.5, "Frames: 2", "Trace: 13", "Timestamp: 24500000", "Period: 8500000")
	if drawingImage(&ui.Root) == first {
		t.Fatal("single callback did not present new pixels")
	}

	click("Request multiple")
	if len(rt.nativeVSync.pending) != 3 || notices != 3 {
		t.Fatal("multi callback requests were dropped")
	}
	tick(33, "Frames: 4", "Trace: 1345", "Timestamp: 33000000", "Status: 0")
	if len(rt.nativeVSync.pending) != 1 || len(rt.nativeVSync.instances) != 1 || notices != 4 {
		t.Fatal("destroyed callback ran or callback did not queue the next frame")
	}

	rt.SetBackgrounded(true)
	rt.SetBackgrounded(true)
	if rt.TickVSync(60) || notices != 4 || len(rt.nativeVSync.pending) != 1 {
		t.Fatal("background executed or dropped a pending callback")
	}
	rt.SetBackgrounded(false)
	rt.SetBackgrounded(false)
	if notices != 5 {
		t.Fatal("resume did not request precisely one frame")
	}
	tick(100, "Frames: 5", "Trace: 3456", "Timestamp: 100000000", "Period: 8500000")
	if notices != 5 || rt.TickVSync(108) {
		t.Fatal("completed callback continued requesting frames")
	}

	click("Fill and cancel queue")
	if notices != 5 || len(rt.nativeVSync.pending) != 0 || len(rt.nativeVSync.instances) != 1 || rt.TickVSync(115) {
		t.Fatal("cancelled burst retained or scheduled work")
	}
	click("Animate")
	for i := 0; i < 30; i++ {
		tick(float64(120 + i*17))
	}
	check("Frames: 35", "Trace: 7777")
	if notices != 35 || rt.TickVSync(800) {
		t.Fatal("animation did not stop exactly after the requested frames")
	}

	image := drawingImage(&ui.Root)
	click("Count only")
	tick(820, "Frames: 36", "Trace: 7778")
	if drawingImage(&ui.Root) != image {
		t.Fatal("count-only callback changed the presented pixels")
	}
	click("Request twice")
	click("Toggle surface")
	if len(rt.nativeVSync.instances) != 0 || len(rt.nativeVSync.pending) != 0 || rt.TickVSync(900) ||
		drawingImage(&ui.Root) != "" {
		t.Fatal("surface destruction retained a frame request or image")
	}
	other, err := NewRuntime(hap, "native-vsync.hap")
	if err != nil {
		t.Fatal(err)
	}
	other.ExportUI()
	if !other.TickVSync(10) || len(rt.nativeVSync.instances) != 0 {
		t.Fatal("native frame clock leaked across runtime instances")
	}
}

func BenchmarkNativeVSync(b *testing.B) {
	b.Run("idle", func(b *testing.B) {
		rt := &Runtime{}
		b.ReportAllocs()
		for b.Loop() {
			if rt.TickVSync(16) {
				b.Fatal("idle tick created work")
			}
		}
	})
	hap := nativeVSyncHAP(b)
	for _, snapshot := range []bool{false, true} {
		name := "callback"
		if snapshot {
			name = "callback_and_snapshot"
		}
		b.Run(name, func(b *testing.B) {
			rt, err := NewRuntime(hap, "native-vsync.hap")
			if err != nil {
				b.Fatal(err)
			}
			if ui := rt.ExportUI(); ui.Diagnostic != "" || !rt.TickVSync(16) {
				b.Fatal(ui.Diagnostic)
			}
			m := rt.native["libvsync_demo.so"]
			ctx := &pandaExecCtx{rt: rt}
			ctx.callNative(m.exports.props["animate"], m.exports, []pandaVal{arkInt(math.MaxInt32)}, 0)
			if ctx.unsupported != "" {
				b.Fatal(ctx.unsupported)
			}
			var dst []byte
			ms := 32.0
			b.ReportAllocs()
			for b.Loop() {
				if !rt.TickVSync(ms) {
					b.Fatal("animation stopped")
				}
				ms += 16
				if snapshot {
					if dst, err = rt.AppendUIJSON(dst[:0]); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}
