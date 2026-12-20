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

func nativePixelMapHAP(t testing.TB) []byte {
	t.Helper()
	path := os.Getenv("WASMANY_NATIVE_PIXELMAP_HAP")
	if path == "" {
		if os.Getenv("OHOS_NATIVE_SDK") == "" {
			t.Skip("set OHOS_NATIVE_SDK or WASMANY_NATIVE_PIXELMAP_HAP to test the image ABI")
		}
		dir := t.TempDir()
		if out, err := exec.Command("bash", "../../mobile/tests/nativepixelmap/build.sh", dir).CombinedOutput(); err != nil {
			t.Fatalf("build PixelMap HAP: %v %s", err, out)
		}
		path = filepath.Join(dir, "native-pixelmap.hap")
	}
	hap, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return hap
}

func TestCompiledNativePixelMap(t *testing.T) {
	hap := nativePixelMapHAP(t)
	rt, err := NewRuntime(hap, "native-pixelmap.hap")
	if err != nil {
		t.Fatal(err)
	}
	so := rt.Files["libs/arm64-v8a/libpixelmap_demo.so"]
	for _, check := range []struct {
		from, to, diagnostic string
	}{
		{"OH_ImageSourceNative_CreateFromData", "OH_ImageSourceNative_CreateFromFake", `unavailable libimage_source.so symbol "OH_ImageSourceNative_CreateFromFake"`},
		{"OH_PixelmapNative_ReadPixels", "OH_PixelmapNative_FakePixels", `unavailable libpixelmap.so symbol "OH_PixelmapNative_FakePixels"`},
		{"libimage_source.so", "libm.so\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00", "requires libimage_source.so"},
		{"libpixelmap.so", "libm.so\x00\x00\x00\x00\x00\x00\x00", "requires libpixelmap.so"},
	} {
		bad := bytes.ReplaceAll(so, []byte(check.from), []byte(check.to))
		if _, err := linkNative(bad, maxNativeBytes); err == nil || !strings.Contains(err.Error(), check.diagnostic) {
			t.Fatalf("unexpected diagnostic for %s: %v", check.from, err)
		}
	}

	blue := color.NRGBA{R: 32, G: 93, B: 166, A: 255}
	red := color.NRGBA{R: 255, A: 128}
	green := color.NRGBA{R: 41, G: 179, B: 94, A: 255}
	checkImage := func(ui UIExport, outside, inside color.NRGBA, state string) {
		t.Helper()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" || ui.State["state"] != state {
			t.Fatalf("PixelMap ABC state = %s %s %v, want %s", ui.RenderMode, ui.Diagnostic, ui.State, state)
		}
		data, ok := strings.CutPrefix(drawingImage(&ui.Root), "data:image/png;base64,")
		if !ok {
			t.Fatal("PixelMap window did not produce an image")
		}
		img, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
		if err != nil || img.Bounds().Dx() != 96 || img.Bounds().Dy() != 64 {
			t.Fatalf("unexpected PixelMap window dimensions: %v", err)
		}
		for y := 0; y < 64; y++ {
			for x := 0; x < 96; x++ {
				want := outside
				if x >= 4 && x < 16 && y >= 10 && y < 18 {
					want = inside
				}
				if got := color.NRGBAModel.Convert(img.At(x, y)); got != want {
					t.Fatalf("pixel (%d,%d) = %v, want %v", x, y, got, want)
				}
			}
		}
	}

	ui := rt.ExportUI()
	checkImage(ui, blue, red, "10")
	m := rt.native["libpixelmap_demo.so"]
	released := func() {
		t.Helper()
		objects := m.nativeImage
		if len(objects.sources)+len(objects.options)+len(objects.sourceInfo)+len(objects.pixelInfo)+len(objects.pixelMaps) != 0 ||
			len(m.window.storage)+len(m.window.buffers) != 0 || m.window.bytes != 0 ||
			objects.sourceBytes != 0 || len(m.rawfile.files)+len(m.rawfile.managers) != 0 {
			t.Fatal("PNG or JPEG left image objects, resource handles, or native buffers")
		}
	}
	released()
	initial := ui
	click := func(name string) {
		t.Helper()
		button := findTaskNode(&ui.Root, "Button", name)
		if button == nil {
			t.Fatalf("missing %s", name)
		}
		ui = rt.DispatchAction(button.Action, "")
		if ui.Diagnostic != "" {
			t.Fatal(ui.Diagnostic)
		}
	}
	click("Show JPEG")
	checkImage(ui, green, green, "20")
	checkImage(initial, blue, red, "10")
	released()

	// The decoder must refuse an image that would push existing allocations
	// over the same instance budget used by NativeWindow and NativeBuffer.
	asset := rt.Files["resources/rawfile/image.png"]
	src := &nativeImageSource{data: asset, width: 96, height: 64, format: "png"}
	source := m.nativeImage.newHandle()
	m.nativeImage.sources[source] = src
	before := rt.nativeBytes
	rt.nativeBytes = maxNativeBytes - 128
	dst := m.cpu.Mem.Malloc(8)
	m.cpu.X[0], m.cpu.X[1], m.cpu.X[2] = source, 0, dst
	m.imageCall("OH_ImageSourceNative_CreatePixelmap", m.cpu)
	if m.cpu.X[0] != imageSourceAllocFailed || m.cpu.Mem.Read64(dst) != 0 ||
		len(m.nativeImage.pixelMaps) != 0 || len(m.window.storage) != 0 {
		t.Fatal("oversized instance budget request allocated or partially published an image")
	}
	m.cpu.Mem.Free(dst)
	delete(m.nativeImage.sources, source)
	rt.nativeBytes = before

	click("Toggle surface")
	click("Read PixelMap state")
	if ui.State["state"] != "21" || drawingImage(&ui.Root) != "" || len(rt.nativeSurfaces) != 0 ||
		len(m.window.windows) != 0 || rt.nativeBytes != uint64(len(m.image.data)) {
		t.Fatal("PixelMap window teardown did not reclaim its frame, PNG or window state", ui.State)
	}
	released()
	click("Toggle surface")
	checkImage(ui, blue, red, "31")
	released()

	other, err := NewRuntime(hap, "native-pixelmap.hap")
	if err != nil {
		t.Fatal(err)
	}
	checkImage(other.ExportUI(), blue, red, "10")
}

func TestCompiledNativePixelMapGIF(t *testing.T) {
	rt, err := NewRuntime(nativePixelMapHAP(t), "native-pixelmap.hap")
	if err != nil {
		t.Fatal(err)
	}
	ui := rt.ExportUI()
	if ui.RenderMode != "abc" || ui.Diagnostic != "" {
		t.Fatalf("native PixelMap startup: %s %s", ui.RenderMode, ui.Diagnostic)
	}
	m := rt.native["libpixelmap_demo.so"]
	before := rt.nativeBytes
	ctx := &pandaExecCtx{rt: rt}
	exports := ctx.nativeExport(&moduleExport{native: "@app:org.example.nativepixelmap/entry/pixelmap_demo", name: "default"})
	result := ctx.callNative(exports.props["probeGIF"], exports, nil, 0)
	if result.i != 4 || ctx.unsupported != "" {
		t.Fatalf("SDK GIF decode: %d %s", result.i, ctx.unsupported)
	}
	if rt.nativeBytes != before || len(m.nativeImage.sources) != 0 || len(m.nativeImage.pixelMaps) != 0 {
		t.Fatal("SDK GIF probe retained source or pixel map allocations")
	}
}

func BenchmarkNativePixelMapDecode(b *testing.B) {
	rt, err := NewRuntime(nativePixelMapHAP(b), "native-pixelmap.hap")
	if err != nil {
		b.Fatal(err)
	}
	ui := rt.ExportUI()
	if ui.RenderMode != "abc" || ui.Diagnostic != "" {
		b.Fatal(ui.Diagnostic)
	}
	ctx := &pandaExecCtx{rt: rt}
	exports := ctx.nativeExport(&moduleExport{native: "@app:org.example.nativepixelmap/entry/pixelmap_demo", name: "default"})
	args := []pandaVal{rt.rawResourceManager()}
	b.ReportAllocs()
	for b.Loop() {
		ctx := &pandaExecCtx{rt: rt}
		ctx.callNative(exports.props["jpeg"], exports, args, 0)
		if ctx.unsupported != "" {
			b.Fatal(ctx.unsupported)
		}
	}
}
