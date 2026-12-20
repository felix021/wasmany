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

func nativeEGLHAP(t testing.TB) []byte {
	t.Helper()
	path := os.Getenv("WASMANY_NATIVE_EGL_HAP")
	if path == "" {
		if os.Getenv("OHOS_NATIVE_SDK") == "" {
			t.Skip("set OHOS_NATIVE_SDK or WASMANY_NATIVE_EGL_HAP to test the EGL/GLES ABI")
		}
		dir := t.TempDir()
		if out, err := exec.Command("bash", "../../mobile/tests/nativeegl/build.sh", dir).CombinedOutput(); err != nil {
			t.Fatalf("build EGL HAP: %v %s", err, out)
		}
		path = filepath.Join(dir, "native-egl.hap")
	}
	hap, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return hap
}

func TestCompiledNativeEGL(t *testing.T) {
	hap := nativeEGLHAP(t)
	rt, err := NewRuntime(hap, "native-egl.hap")
	if err != nil {
		t.Fatal(err)
	}
	so := rt.Files["libs/arm64-v8a/libegl_demo.so"]
	for _, check := range []struct {
		from, to, diagnostic string
	}{
		{"eglSwapBuffers", "eglFakeBuffers", `unavailable libEGL.so symbol "eglFakeBuffers"`},
		{"glClearColor", "glShaderBits", `unavailable libGLESv3.so symbol "glShaderBits"`},
		{"libEGL.so", "libm.so\x00\x00", "requires libEGL.so"},
		{"libGLESv3.so", "libm.so\x00\x00\x00\x00\x00", "requires libGLESv2.so or libGLESv3.so"},
	} {
		bad := bytes.ReplaceAll(so, []byte(check.from), []byte(check.to))
		if _, err := linkNative(bad, maxNativeBytes); err == nil || !strings.Contains(err.Error(), check.diagnostic) {
			t.Fatalf("unexpected diagnostic for %s: %v", check.to, err)
		}
	}

	ui := rt.ExportUI()
	blue := color.NRGBA{R: 32, G: 93, B: 166, A: 255}
	green := color.NRGBA{R: 42, G: 179, B: 94, A: 255}
	amber := color.NRGBA{R: 218, G: 140, B: 55, A: 255}
	checkImage := func(ui UIExport, wantWidth int, outside color.NRGBA) {
		t.Helper()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" {
			t.Fatalf("EGL ABC did not render: %s %s", ui.RenderMode, ui.Diagnostic)
		}
		data, ok := strings.CutPrefix(drawingImage(&ui.Root), "data:image/png;base64,")
		if !ok {
			t.Fatal("EGL window did not produce an image")
		}
		img, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
		if err != nil || img.Bounds().Dx() != wantWidth || img.Bounds().Dy() != 64 {
			t.Fatalf("unexpected EGL window size: %v", err)
		}
		for y := 0; y < 64; y++ {
			for x := 0; x < wantWidth; x++ {
				want := outside
				if x >= 4 && x < 16 && y >= 46 && y < 54 {
					want = amber
				}
				if got := color.NRGBAModel.Convert(img.At(x, y)); got != want {
					t.Fatalf("pixel (%d,%d) = %v, want %v", x, y, got, want)
				}
			}
		}
	}
	click := func(text string) {
		t.Helper()
		btn := findTaskNode(&ui.Root, "Button", text)
		if btn == nil {
			t.Fatalf("missing %s", text)
		}
		ui = rt.DispatchAction(btn.Action, "")
		if ui.Diagnostic != "" {
			t.Fatal(ui.Diagnostic)
		}
	}
	checkImage(ui, 96, blue)
	if ui.State["count"] != "10" {
		t.Fatal("EGL surface did not render before ArkTS onLoad", ui.State)
	}
	initial := ui
	click("Redraw")
	checkImage(ui, 96, green)
	checkImage(initial, 96, blue)
	click("Resize surface")
	checkImage(ui, 120, green)
	click("Toggle surface")
	click("Read EGL state")
	m := rt.native["libegl_demo.so"]
	if ui.State["measured"] != "31" || drawingImage(&ui.Root) != "" || len(rt.nativeSurfaces) != 0 ||
		len(m.egl.surfaces)+len(m.egl.contexts)+len(m.window.windows)+len(m.window.buffers) != 0 ||
		rt.nativeBytes != uint64(len(m.image.data))+m.egl.stringBytes {
		t.Fatal("destroyed EGL surface retained native resources or skipped teardown", ui.State)
	}
	click("Toggle surface")
	checkImage(ui, 96, blue)
	if ui.State["count"] != "41" {
		t.Fatal("remounted EGL surface did not create a new frame", ui.State)
	}

	other, err := NewRuntime(hap, "native-egl.hap")
	if err != nil {
		t.Fatal(err)
	}
	otherUI := other.ExportUI()
	checkImage(otherUI, 96, blue)
	if otherUI.State["count"] != "10" {
		t.Fatal("EGL state was shared across runtime instances", otherUI.State)
	}
	otherModule := other.native["libegl_demo.so"]
	// A window can disappear without a guest callback. Its EGL backbuffer must
	// be released while an independent pbuffer and context remain usable.
	for _, surface := range other.nativeSurfaces {
		surface.component.callbacks[xcomponentDestroyed] = 0
	}
	btn := findTaskNode(&otherUI.Root, "Button", "Toggle surface")
	otherUI = other.DispatchAction(btn.Action, "")
	if otherUI.Diagnostic != "" || len(otherModule.egl.surfaces) != 1 ||
		len(otherModule.window.windows) != 0 || otherModule.egl.draw != nil ||
		other.nativeBytes != uint64(len(otherModule.image.data))+otherModule.egl.stringBytes+7*5*4 {
		t.Fatal("forced XComponent teardown retained window pixels", otherUI.Diagnostic)
	}
}

func BenchmarkNativeEGLFrame(b *testing.B) {
	rt, err := NewRuntime(nativeEGLHAP(b), "native-egl.hap")
	if err != nil {
		b.Fatal(err)
	}
	if ui := rt.ExportUI(); ui.RenderMode != "abc" || ui.Diagnostic != "" {
		b.Fatal(ui.Diagnostic)
	}
	ctx := &pandaExecCtx{rt: rt}
	exports := ctx.nativeExport(&moduleExport{native: "@app:org.example.nativeegl/entry/egl_demo", name: "default"})
	if ctx.unsupported != "" {
		b.Fatal(ctx.unsupported)
	}
	b.ReportAllocs()
	for b.Loop() {
		ctx := &pandaExecCtx{rt: rt}
		ctx.callNative(exports.props["redraw"], exports, nil, 0)
		if ctx.unsupported != "" {
			b.Fatal(ctx.unsupported)
		}
	}
}
