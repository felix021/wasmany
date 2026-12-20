package harmony

import (
	"bytes"
	"encoding/base64"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func nativeWindowHAP(t testing.TB) []byte {
	t.Helper()
	path := os.Getenv("WASMANY_NATIVE_WINDOW_HAP")
	if path == "" {
		if os.Getenv("OHOS_NATIVE_SDK") == "" {
			t.Skip("set OHOS_NATIVE_SDK or WASMANY_NATIVE_WINDOW_HAP to test the native window ABI")
		}
		dir := t.TempDir()
		if output, err := exec.Command("bash", "../../mobile/tests/nativewindow/build.sh", dir).CombinedOutput(); err != nil {
			t.Fatalf("build native window HAP: %v %s", err, output)
		}
		path = filepath.Join(dir, "native-window.hap")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCompiledNativeWindow(t *testing.T) {
	hap := nativeWindowHAP(t)
	rt, err := NewRuntime(hap, "native-window.hap")
	if err != nil {
		t.Fatal(err)
	}
	so := rt.Files["libs/arm64-v8a/libsurface_demo.so"]
	bad := bytes.ReplaceAll(so, []byte("OH_NativeWindow_NativeWindowAbortBuffer"), []byte("OH_NativeWindow_NativeWindowOtherBuffer"))
	if img, err := linkNative(bad, maxNativeBytes); img != nil || err == nil ||
		!strings.Contains(err.Error(), "unavailable libnative_window.so symbol \"OH_NativeWindow_NativeWindowOtherBuffer\"") {
		t.Fatal("unsupported window import was not diagnosed", err)
	}
	bad = bytes.ReplaceAll(so, []byte("libnative_window.so"), []byte("libc.so\x00unused_____"))
	if img, err := linkNative(bad, maxNativeBytes); img != nil || err == nil ||
		!strings.Contains(err.Error(), "requires libnative_window.so") {
		t.Fatal("window imports were accepted without declaring the library", err)
	}

	ui := rt.ExportUI()
	check := func() {
		t.Helper()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" {
			t.Fatalf("ABC surface did not render: %s %s", ui.RenderMode, ui.Diagnostic)
		}
	}
	click := func(text string) {
		t.Helper()
		button := findTaskNode(&ui.Root, "Button", text)
		if button == nil {
			t.Fatalf("missing %s", text)
		}
		ui = rt.DispatchAction(button.Action, "")
		check()
	}
	pixel := func(src string, x, y int, want color.NRGBA) {
		t.Helper()
		data, ok := strings.CutPrefix(src, "data:image/png;base64,")
		if !ok {
			t.Fatal("native surface has no image")
		}
		img, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
		if err != nil || img.Bounds().Dx() != 96 || img.Bounds().Dy() != 64 {
			t.Fatal("unexpected window frame", err)
		}
		if got := color.NRGBAModel.Convert(img.At(x, y)); got != want {
			t.Fatalf("pixel (%d,%d) = %v, want %v", x, y, got, want)
		}
	}
	check()
	if ui.State["loaded"] != "1" || findTaskNode(&ui.Root, "Text", "Loaded: 1") == nil || len(rt.nativeSurfaces) != 1 {
		t.Fatalf("surface load not retained: %v", ui.State)
	}
	m := rt.native["libsurface_demo.so"]
	src := drawingImage(&ui.Root)
	base := color.NRGBA{R: 0x1a, G: 0x34, B: 0x6b, A: 255}
	pixel(src, 0, 0, base)
	pixel(src, 10, 10, base)
	var firstAddr, firstID uint64
	for id := range rt.nativeSurfaces {
		firstID = id
	}
	for _, buffer := range m.window.buffers {
		firstAddr = buffer.addr
	}

	click("Dirty update")
	dirty := drawingImage(&ui.Root)
	pixel(dirty, 0, 0, base)
	pixel(dirty, 10, 10, color.NRGBA{R: 0xeb, G: 0x8b, B: 0x21, A: 255})
	pixel(dirty, 24, 10, base)
	pixel(src, 10, 10, base)
	if ui.State["updated"] != "2" {
		t.Fatal("guest frame counter failed")
	}
	if _, ok := m.cpu.Mem.Slice(firstAddr, 8); ok {
		t.Fatal("format changes retained the previous buffer")
	}
	click("Test queue")
	if ui.State["queuePassed"] != "2" || drawingImage(&ui.Root) != dirty || len(m.window.buffers) != 2 {
		t.Fatal("queue abort or buffer destruction affected the presented frame")
	}
	ctx := &pandaExecCtx{rt: rt}
	result := ctx.callNative(m.exports.props["budget"], m.exports, nil, 0)
	ui = rt.ExportUI()
	if ctx.unsupported != "" || result.i != 2 || m.window.bytes != 0 || drawingImage(&ui.Root) != dirty {
		t.Fatal("failed large frame was retained or changed what had been presented", ctx.unsupported)
	}
	click("Destroy producer")
	if ui.State["producerDestroyed"] != "2" || drawingImage(&ui.Root) != dirty ||
		len(m.window.windows) != 0 || len(m.window.buffers) != 0 || m.window.bytes != 0 {
		t.Fatal("destroyed producer retained buffers or changed consumer frame")
	}
	click("Toggle surface")
	if ui.State["destroyed"] != "1" || findTaskNode(&ui.Root, "Text", "Destroyed: 1") == nil || drawingImage(&ui.Root) != "" || len(rt.nativeSurfaces) != 0 ||
		rt.nativeBytes != uint64(len(m.image.data)) {
		t.Fatal("unmounted surface retained resources")
	}
	click("Toggle surface")
	pixel(drawingImage(&ui.Root), 10, 10, base)
	if ui.State["loaded"] != "3" || rt.nativeSurfaces[firstID] != nil {
		t.Fatal("remounted surface reused its old identifier")
	}
	click("Toggle surface")
	if m.window.bytes != 0 || len(m.window.windows) != 0 || rt.nativeBytes != uint64(len(m.image.data)) {
		t.Fatal("unmount did not release a live producer")
	}

	other, err := NewRuntime(hap, "native-window.hap")
	if err != nil {
		t.Fatal(err)
	}
	otherUI := other.ExportUI()
	pixel(drawingImage(&otherUI.Root), 10, 10, base)
	if otherUI.State["loaded"] != "1" || other.native["libsurface_demo.so"] == m || len(rt.nativeSurfaces) > 0 {
		t.Fatal("window state was shared across instances")
	}
}

func BenchmarkNativeWindowPresentation(b *testing.B) {
	hap := nativeWindowHAP(b)
	b.Run("buffer", func(b *testing.B) {
		rt, err := NewRuntime(hap, "native-window.hap")
		if err != nil {
			b.Fatal(err)
		}
		if ui := rt.ExportUI(); ui.Diagnostic != "" {
			b.Fatal(ui.Diagnostic)
		}
		m := rt.native["libsurface_demo.so"]
		update := m.exports.props["update"]
		b.ReportAllocs()
		for b.Loop() {
			ctx := &pandaExecCtx{rt: rt}
			ctx.callNative(update, m.exports, nil, 0)
			if ctx.unsupported != "" {
				b.Fatal(ctx.unsupported)
			}
		}
	})
	b.Run("snapshot", func(b *testing.B) {
		rt, err := NewRuntime(hap, "native-window.hap")
		if err != nil {
			b.Fatal(err)
		}
		ui := rt.ExportUI()
		update := findTaskNode(&ui.Root, "Button", "Dirty update")
		if update == nil {
			b.Fatal(ui.Diagnostic)
		}
		var dst []byte
		b.ReportAllocs()
		for b.Loop() {
			rt.ApplyAction(update.Action, "")
			dst, err = rt.AppendUIJSON(dst[:0])
			if err != nil {
				b.Fatal(err)
			}
		}
	})
}
