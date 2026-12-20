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

func nativeBufferHAP(t *testing.T) []byte {
	t.Helper()
	path := os.Getenv("WASMANY_NATIVE_BUFFER_HAP")
	if path == "" {
		if os.Getenv("OHOS_NATIVE_SDK") == "" {
			t.Skip("set OHOS_NATIVE_SDK or WASMANY_NATIVE_BUFFER_HAP to test the native buffer ABI")
		}
		dir := t.TempDir()
		if output, err := exec.Command("bash", "../../mobile/tests/nativebuffer/build.sh", dir).CombinedOutput(); err != nil {
			t.Fatalf("build native buffer HAP: %v %s", err, output)
		}
		path = filepath.Join(dir, "native-buffer.hap")
	}
	hap, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return hap
}

func TestCompiledNativeBuffer(t *testing.T) {
	hap := nativeBufferHAP(t)
	rt, err := NewRuntime(hap, "native-buffer.hap")
	if err != nil {
		t.Fatal(err)
	}
	so := rt.Files["libs/arm64-v8a/libbuffer_demo.so"]
	broken := bytes.ReplaceAll(so, []byte("OH_NativeBuffer_GetSeqNum"), []byte("OH_NativeBuffer_GetBadNum"))
	if _, err := linkNative(broken, maxNativeBytes); err == nil ||
		!strings.Contains(err.Error(), "unavailable libnative_buffer.so symbol \"OH_NativeBuffer_GetBadNum\"") {
		t.Fatal("unsupported buffer import was not diagnosed", err)
	}
	broken = bytes.ReplaceAll(so, []byte("libnative_buffer.so"), []byte("libc.so\x00unused_____"))
	if _, err := linkNative(broken, maxNativeBytes); err == nil || !strings.Contains(err.Error(), "requires libnative_buffer.so") {
		t.Fatal("buffer import was accepted without declaring the library", err)
	}

	pixel := func(ui UIExport, want color.NRGBA) {
		t.Helper()
		src, ok := strings.CutPrefix(drawingImage(&ui.Root), "data:image/png;base64,")
		if !ok {
			t.Fatal("native surface has no image")
		}
		img, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(src)))
		if err != nil || img.Bounds().Dx() != 96 || img.Bounds().Dy() != 64 {
			t.Fatal("unexpected native buffer frame", err)
		}
		for _, p := range [][2]int{{0, 0}, {31, 47}, {95, 63}} {
			if got := color.NRGBAModel.Convert(img.At(p[0], p[1])); got != want {
				t.Fatalf("pixel at %v = %v, want %v", p, got, want)
			}
		}
	}
	ui := rt.ExportUI()
	requireABC := func() {
		t.Helper()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" {
			t.Fatalf("native buffer ABC did not render: %s %s", ui.RenderMode, ui.Diagnostic)
		}
	}
	click := func(text string) {
		t.Helper()
		button := findTaskNode(&ui.Root, "Button", text)
		if button == nil {
			t.Fatalf("missing button %q", text)
		}
		ui = rt.DispatchAction(button.Action, "")
		requireABC()
	}
	requireABC()
	attached := color.NRGBA{R: 0xd4, G: 0x79, B: 0x24, A: 255}
	pixel(ui, attached)
	if ui.State["sequence"] != "1" {
		t.Fatal("native buffer did not report the first sequence", ui.State)
	}
	m := rt.native["libbuffer_demo.so"]
	requireReleased := func() {
		t.Helper()
		if len(m.window.storage) != 0 || len(m.window.buffers) != 0 || m.window.bytes != 0 {
			t.Fatal("producer retained native buffer storage")
		}
		wantBytes := uint64(len(m.image.data))
		for _, surface := range rt.nativeSurfaces {
			wantBytes += uint64(len(surface.frame.Pix) + len(surface.src))
		}
		if rt.nativeBytes != wantBytes {
			t.Fatalf("native memory accounting = %d, want %d", rt.nativeBytes, wantBytes)
		}
	}
	requireReleased()

	initial := ui
	click("Present requested buffer")
	requested := color.NRGBA{R: 0x9b, G: 0x5e, B: 0x23, A: 255}
	pixel(ui, requested)
	pixel(initial, attached)
	if ui.State["requested"] != "2" || len(m.window.windows) != 0 {
		t.Fatal("producer destruction did not preserve the frame and release the window", ui.State)
	}
	requireReleased()

	click("Check allocation limit")
	pixel(ui, requested)
	if ui.State["budget"] != "3" {
		t.Fatal("large allocations did not enforce the instance budget", ui.State)
	}
	requireReleased()

	click("Toggle surface")
	if drawingImage(&ui.Root) != "" || len(rt.nativeSurfaces) != 0 {
		t.Fatal("unmounted XComponent retained the front frame")
	}
	requireReleased()
	click("Toggle surface")
	pixel(ui, attached)
	if ui.State["sequence"] != "6" {
		t.Fatal("remounted XComponent did not get a new buffer sequence", ui.State)
	}
	click("Toggle surface")
	if len(m.window.windows) != 0 || len(rt.nativeSurfaces) != 0 {
		t.Fatal("unmount did not destroy the live producer")
	}
	requireReleased()

	other, err := NewRuntime(hap, "native-buffer.hap")
	if err != nil {
		t.Fatal(err)
	}
	otherUI := other.ExportUI()
	pixel(otherUI, attached)
	if otherUI.State["sequence"] != "1" || len(rt.nativeSurfaces) != 0 {
		t.Fatal("buffer sequence or XComponent surface shared across runtime instances")
	}
}
