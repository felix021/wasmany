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

func nativeXComponentHAP(t *testing.T) []byte {
	t.Helper()
	path := os.Getenv("WASMANY_NATIVE_XCOMPONENT_HAP")
	if path == "" {
		if os.Getenv("OHOS_NATIVE_SDK") == "" {
			t.Skip("set OHOS_NATIVE_SDK or WASMANY_NATIVE_XCOMPONENT_HAP to test the XComponent ABI")
		}
		dir := t.TempDir()
		if output, err := exec.Command("bash", "../../mobile/tests/nativexcomponent/build.sh", dir).CombinedOutput(); err != nil {
			t.Fatalf("build Native XComponent HAP: %v %s", err, output)
		}
		path = filepath.Join(dir, "native-xcomponent.hap")
	}
	hap, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return hap
}

func TestCompiledNativeXComponent(t *testing.T) {
	hap := nativeXComponentHAP(t)
	rt, err := NewRuntime(hap, "native-xcomponent.hap")
	if err != nil {
		t.Fatal(err)
	}
	so := rt.Files["libs/arm64-v8a/libxcomponent_demo.so"]
	unsupported := bytes.ReplaceAll(so, []byte("OH_NativeXComponent_GetXComponentId"), []byte("OH_NativeXComponent_GetXComponentZZ"))
	if _, err := linkNative(unsupported, maxNativeBytes); err == nil ||
		!strings.Contains(err.Error(), "unavailable libace_ndk.z.so symbol \"OH_NativeXComponent_GetXComponentZZ\"") {
		t.Fatal("unsupported XComponent import was not diagnosed", err)
	}
	withoutLibrary := bytes.ReplaceAll(so, []byte("libace_ndk.z.so"), []byte("libc.so\x00unused_"))
	if _, err := linkNative(withoutLibrary, maxNativeBytes); err == nil || !strings.Contains(err.Error(), "requires libace_ndk.z.so") {
		t.Fatal("XComponent import accepted without declaring the library", err)
	}

	ui := rt.ExportUI()
	requireABC := func() {
		t.Helper()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" {
			t.Fatalf("XComponent did not render: %s %s", ui.RenderMode, ui.Diagnostic)
		}
	}
	checkPixel := func(w int, want color.NRGBA) *HarmonyNode {
		t.Helper()
		requireABC()
		im := findTaskNode(&ui.Root, "Image", "")
		if im == nil {
			t.Fatal("missing image from the native surface")
		}
		data, ok := strings.CutPrefix(im.Src, "data:image/png;base64,")
		if !ok {
			t.Fatalf("missing native frame data")
		}
		pixel, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
		if err != nil || pixel.Bounds().Dx() != w || pixel.Bounds().Dy() != 64 {
			t.Fatal("unexpected native frame dimensions", err)
		}
		if got := color.NRGBAModel.Convert(pixel.At(w-1, 63)); got != want {
			t.Fatalf("XComponent pixel = %v, want %v", got, want)
		}
		return im
	}
	click := func(label string) {
		t.Helper()
		button := findTaskNode(&ui.Root, "Button", label)
		if button == nil {
			t.Fatalf("missing button %q", label)
		}
		ui = rt.DispatchAction(button.Action, "")
		requireABC()
	}
	read := func(want string) {
		t.Helper()
		click("Read counters")
		if ui.State["measured"] != want {
			t.Fatalf("guest callback counters = %q, want %q", ui.State["measured"], want)
		}
	}

	blue := color.NRGBA{R: 0x20, G: 0x5d, B: 0xa6, A: 255}
	yellow := color.NRGBA{R: 0xda, G: 0x8c, B: 0x37, A: 255}
	green := color.NRGBA{R: 0x2a, G: 0xb3, B: 0x5e, A: 255}
	im := checkPixel(96, blue)
	if im.Action == "" || im.Gestures["tap"] != im.Action+":tap" || ui.State["count"] != "10000" {
		t.Fatalf("native creation did not finish before ArkTS onLoad: %v", ui.State)
	}
	m := rt.native["libxcomponent_demo.so"]
	action := im.Action
	touch := `{"timestamp":1200000,"pressure":0.5,"sourceTool":1,"fingerList":[{"id":5,"localX":18,"localY":25,"globalX":31,"globalY":89,"displayX":301,"displayY":892}]}`
	ui = rt.DispatchAction(action+":tap", touch)
	checkPixel(96, yellow)
	read("10020")
	click("Resize surface")
	checkPixel(120, green)
	read("11020")

	ui = rt.DispatchAction(action+":down", touch)
	ui = rt.DispatchAction(action+":move", touch)
	rt.SetBackgrounded(true)
	rt.DispatchAction(action+":up", touch)
	rt.SetBackgrounded(false)
	ui = rt.ExportUI()
	read("11051") // Down, move, cancel; the backgrounded release was ignored.
	checkPixel(120, green)
	click("Toggle surface")
	read("11151") // The SDK destroy callback could still query its window.
	if drawingImage(&ui.Root) != "" || len(rt.nativeSurfaces) != 0 || len(m.xcomponents) != 0 ||
		len(m.window.windows) != 0 || len(m.window.buffers) != 0 || m.window.bytes != 0 ||
		rt.nativeBytes != uint64(len(m.image.data)) {
		t.Fatal("destroyed XComponent retained native resources")
	}

	click("Toggle surface")
	again := checkPixel(96, blue)
	if again.Action == action || ui.State["count"] != "21151" {
		t.Fatal("remount reused old SDK handle or did not run onLoad again", ui.State)
	}
	ui = rt.DispatchAction(action+":tap", touch)
	checkPixel(96, blue)
	read("21151")

	other, err := NewRuntime(hap, "native-xcomponent.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui = other.ExportUI()
	checkPixel(96, blue)
	if ui.State["count"] != "10000" {
		t.Fatal("native module state was shared across instances", ui.State)
	}
}
