package harmony

import (
	"bytes"
	"debug/elf"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
)

func TestCompiledDrawing(t *testing.T) {
	so := compiledNativeLibrary(t, "drawing", "WASMANY_DRAWING_SO", "libdrawing.so")
	broken := bytes.ReplaceAll(so, []byte("OH_Drawing_CanvasDrawRect"), []byte("OH_Drawing_CanvasDrawFake"))
	if _, err := linkNative(broken, maxNativeBytes); err == nil || !strings.Contains(err.Error(), "unavailable libnative_drawing.so symbol") {
		t.Fatal("unsupported drawing import", err)
	}
	broken = bytes.ReplaceAll(so, []byte("libnative_drawing.so"), []byte("libmissing_draw__.so"))
	if _, err := linkNative(broken, maxNativeBytes); err == nil || !strings.Contains(err.Error(), "unavailable shared library") {
		t.Fatal("unavailable dependency", err)
	}
	// Use the SO's second dynamic string as another unavailable dependency.
	// A module with unsupported dependencies must fail before mapping its image.
	file, err := elf.NewFile(bytes.NewReader(broken))
	if err != nil {
		t.Fatal(err)
	}
	for _, segment := range file.Progs {
		if segment.Type != elf.PT_DYNAMIC {
			continue
		}
		for rows := broken[segment.Off : segment.Off+segment.Filesz]; len(rows) >= 16; rows = rows[16:] {
			if binary.LittleEndian.Uint64(rows) == uint64(elf.DT_SONAME) {
				binary.LittleEndian.PutUint64(rows, uint64(elf.DT_NEEDED))
				break
			}
		}
	}
	if image, err := linkNative(broken, maxNativeBytes); image != nil || err == nil ||
		!strings.Contains(err.Error(), "1 more unsupported") || !strings.Contains(err.Error(), "libdrawing.so") ||
		!strings.Contains(err.Error(), "libmissing_draw__.so") {
		t.Fatal("unavailable dependencies", err)
	}
	hap := packageFiles(t, map[string][]byte{
		"module.json": []byte("{}"), "ets/modules.abc": buildPageABC("drawing"),
		"libs/arm64-v8a/libdrawing.so": so,
	})
	if out := os.Getenv("WASMANY_DRAWING_HAP"); out != "" {
		if err := os.WriteFile(out, hap, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var contexts []*pandaExecCtx
	var exports []pandaVal
	var bitmapAddrs []uint64
	for i := 0; i < 2; i++ {
		rt, err := NewRuntime(hap, "drawing.hap")
		if err != nil {
			t.Fatal(err)
		}
		ui := rt.ExportUI()
		if ui.RenderMode != "abc" || ui.Diagnostic != "" {
			t.Fatal(ui.Diagnostic, ui.RenderMode)
		}
		src := drawingImage(&ui.Root)
		payload, ok := strings.CutPrefix(src, "data:image/png;base64,")
		if !ok {
			t.Fatal("missing image URL")
		}
		decoded, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(payload)))
		if err != nil {
			t.Fatal(err)
		}
		if decoded.Bounds().Dx() != 96 || decoded.Bounds().Dy() != 72 {
			t.Fatal("image bounds", decoded.Bounds())
		}
		for _, test := range []struct {
			point image.Point
			color color.NRGBA
		}{
			{image.Pt(8, 28), color.NRGBA{R: 22, G: 51, B: 85, A: 255}},
			{image.Pt(30, 24), color.NRGBA{R: 240, G: 128, B: 32, A: 255}},
			{image.Pt(13, 13), color.NRGBA{R: 131, G: 90, B: 58, A: 255}},
			{image.Pt(60, 46), color.NRGBA{R: 136, G: 176, B: 96, A: 255}},
			{image.Pt(95, 54), color.NRGBA{R: 27, G: 138, B: 123, A: 255}},
		} {
			if got := color.NRGBAModel.Convert(decoded.At(test.point.X, test.point.Y)); got != test.color {
				t.Fatalf("pixel %v = %v, want %v", test.point, got, test.color)
			}
		}
		ctx := &pandaExecCtx{rt: rt}
		export := ctx.nativeExport(&moduleExport{native: "@app:org.example/entry/drawing", name: "default"})
		m := rt.native["libdrawing.so"]
		if len(m.drawing.objects) != 0 || m.drawing.bytes != 0 || rt.nativeBytes != uint64(len(m.image.data)) {
			t.Fatal("render leaked drawing objects or pixels")
		}
		result := ctx.callNative(export.props["store"], export, []pandaVal{{kind: pvInt, i: int64(80 + 40*i)}}, 0)
		if ctx.unsupported != "" {
			t.Fatal(ctx.unsupported)
		}
		contexts = append(contexts, ctx)
		exports = append(exports, export)
		bitmapAddrs = append(bitmapAddrs, uint64(result.i))
	}
	call := func(index int, name, diagnostic string) pandaVal {
		t.Helper()
		ctx, export := contexts[index], exports[index]
		ctx.unsupported = ""
		ctx.nativeSteps = 0
		result := ctx.callNative(export.props[name], export, nil, 0)
		if (diagnostic == "" && ctx.unsupported != "") || !strings.Contains(ctx.unsupported, diagnostic) {
			t.Fatalf("%s: %q, expected %q", name, ctx.unsupported, diagnostic)
		}
		return result
	}
	for i, want := range []int64{0x80280c64, 0x803c0c64} {
		if got := call(i, "read", "").i; got != want {
			t.Fatalf("instance %d pixel %#x, want %#x", i, got, want)
		}
	}
	m := contexts[0].rt.native["libdrawing.so"]
	bitmapAddr := bitmapAddrs[0]
	call(0, "tooLarge", "bitmap memory limit exceeded")
	if got := call(0, "read", "").i; got != 0x80280c64 {
		t.Fatalf("failed build changed the bitmap: %#x", got)
	}
	call(0, "exhaust", "native memory limit exceeded")
	if got := m.drawing.bytes; got != 3*maxBitmapBytes+4 {
		t.Fatal("incorrect bitmap allocation", got)
	}
	call(0, "tooMuchWork", "drawing work limit exceeded")
	call(0, "releaseLarge", "")
	rebuilt := call(0, "rebuild", "")
	if _, ok := m.cpu.Mem.Slice(bitmapAddr, 4); ok {
		t.Fatal("replaced bitmap pixels are still mapped")
	}
	if got := call(0, "read", "").i; got != 0xff703010 {
		t.Fatalf("rebuilt bitmap did not retain guest pixel writes: %#x", got)
	}
	bitmapAddr = uint64(rebuilt.i)
	call(0, "release", "")
	if _, ok := m.cpu.Mem.Slice(bitmapAddr, 4); ok {
		t.Fatal("released bitmap pixels are still mapped")
	}
	if m.drawing.bytes != 0 || contexts[0].rt.nativeBytes != uint64(len(m.image.data)) {
		t.Fatal("bitmap memory budget not reclaimed")
	}
	call(0, "read", "invalid or destroyed drawing object")
	call(0, "drawDestroyed", "drawing canvas has no live bitmap")
	call(0, "tooManyObjects", "drawing object limit exceeded")
	if len(m.drawing.objects) != maxDrawingObjects {
		t.Fatal("incorrect live drawing object count")
	}
	if got := call(1, "read", "").i; got != 0x803c0c64 {
		t.Fatalf("release in first instance changed second instance: %#x", got)
	}
}

func drawingImage(node *HarmonyNode) string {
	if node.Type == "Image" {
		return node.Src
	}
	for i := range node.Children {
		if src := drawingImage(&node.Children[i]); src != "" {
			return src
		}
	}
	return ""
}
