package rt

import (
	"encoding/binary"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/gpu"
)

type materialCanvasSink struct {
	commands []byte
}

func (s *materialCanvasSink) Flush2D(commands []byte) {
	s.commands = append(s.commands[:0], commands...)
}

func TestLayeredDrawableBoundsAndMask(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(t.TempDir()))
	call := func(o *vm.Object, name, desc string, args ...vm.Val) vm.Val {
		t.Helper()
		value, ex := v.CallVirtual(o, name, desc, args...)
		if ex != nil {
			t.Fatalf("%s: %s", name, v.FormatException(ex))
		}
		return value
	}
	blue := uint32(0xff274ea1)
	content := e.colorDrawable(int32(blue))
	mask := e.colorDrawable(-1)
	ls := v.NewObject("Landroid/graphics/drawable/LayerDrawable;")
	children := v.NewArray("["+drawableDesc, 1)
	children.Refs()[0] = content
	call(ls, "<init>", "(["+drawableDesc+")V", vm.RefVal(children))
	call(ls, "setId", "(II)V", vm.IntVal(0), vm.IntVal(42))
	if call(ls, "findDrawableByLayerId", "(I)"+drawableDesc, vm.IntVal(42)).Ref != content {
		t.Fatal("updated layer ID did not find the existing child")
	}
	call(ls, "setLayerInset", "(IIIII)V", vm.IntVal(0), vm.IntVal(5), vm.IntVal(6), vm.IntVal(7), vm.IntVal(8))
	inset := v.NewObject("Landroid/graphics/drawable/InsetDrawable;")
	call(inset, "<init>", "("+drawableDesc+"IIII)V", vm.RefVal(ls), vm.IntVal(2), vm.IntVal(3), vm.IntVal(4), vm.IntVal(5))
	ripple := v.NewObject("Landroid/graphics/drawable/RippleDrawable;")
	color := v.NewObject("Landroid/content/res/ColorStateList;")
	call(ripple, "<init>", "(Landroid/content/res/ColorStateList;"+drawableDesc+drawableDesc+")V", vm.RefVal(color), vm.RefVal(inset), vm.RefVal(mask))
	if call(ripple, "findDrawableByLayerId", "(I)"+drawableDesc, vm.IntVal(rippleMaskID)).Ref != mask {
		t.Fatal("ripple mask missing")
	}
	call(ripple, "setBounds", "(IIII)V", vm.IntVal(10), vm.IntVal(20), vm.IntVal(110), vm.IntVal(120))
	bounds := call(content, "getBounds", "()Landroid/graphics/Rect;").Ref
	for edge, want := range map[string]int32{"left": 17, "top": 29, "right": 99, "bottom": 107} {
		if actual := bounds.GetField(edge).Int(); actual != want {
			t.Fatalf("%s = %d, want %d", edge, actual, want)
		}
	}
	sink := &materialCanvasSink{}
	canvas := gpu.NewCanvas2D(sink, 120, 140)
	call(ripple, "draw", "(Landroid/graphics/Canvas;)V", vm.RefVal(v.NewObjectWithData("Landroid/graphics/Canvas;", canvas)))
	canvas.Present()
	cmd := sink.commands
	if len(cmd) != 29 || binary.LittleEndian.Uint16(cmd) != gpu.C2DDrawRect || binary.LittleEndian.Uint32(cmd[18:22]) != blue {
		t.Fatalf("expected a single draw for the content, got %v", cmd)
	}
}

func TestMaterialButtonAPK(t *testing.T) {
	path := os.Getenv("WASMANY_MATERIAL_APK")
	if path == "" {
		t.Skip("set WASMANY_MATERIAL_APK to the APK built by mobile/tests/material")
	}
	apk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	v := vm.New()
	v.LogFunc = func(line string) {
		if strings.HasPrefix(line, "[activity] ") || strings.HasPrefix(line, "[window] ") {
			t.Error(line)
		} else {
			t.Log(line)
		}
	}
	e := NewEnv(v, NewVFS(t.TempDir()))
	e.SurfaceWidth = 380
	if err := e.MountAPK(apk); err != nil {
		t.Fatal(err)
	}
	if err := e.Boot(); err != nil {
		t.Fatal(err)
	}
	var button *ViewNode
	var visit func(*ViewNode)
	visit = func(n *ViewNode) {
		if n == nil || button != nil {
			return
		}
		if n.Obj.Class.Descriptor == "Lcom/google/android/material/button/MaterialButton;" {
			button = n
			return
		}
		for _, child := range n.Children {
			visit(child)
		}
	}
	visit(e.RootView)
	if button == nil {
		t.Fatal("MaterialButton missing from the Activity content")
	}
	call := func(o *vm.Object, name, desc string, args ...vm.Val) vm.Val {
		t.Helper()
		if o == nil {
			t.Fatalf("%s called on nil", name)
		}
		value, ex := v.CallVirtual(o, name, desc, args...)
		if ex != nil {
			t.Fatalf("%s: %s", name, v.FormatException(ex))
		}
		return value
	}
	const getDrawable = "()Landroid/graphics/drawable/Drawable;"
	if !button.attached || button.Text != "Material ready" {
		t.Fatalf("button attached=%t, text=%q", button.attached, button.Text)
	}
	ripple := call(button.Obj, "getBackground", getDrawable).Ref
	inset := call(ripple, "getDrawable", "(I)Landroid/graphics/drawable/Drawable;", vm.IntVal(0)).Ref
	layer := call(inset, "getDrawable", getDrawable).Ref
	if count := call(layer, "getNumberOfLayers", "()I").Int(); count < 2 {
		t.Fatalf("Material button lost its background layers: %d", count)
	}
	argb := uint32(0xff274ea1)
	tint := func() uint32 {
		list := call(button.Obj, "getBackgroundTintList", "()Landroid/content/res/ColorStateList;").Ref
		return uint32(call(list, "getDefaultColor", "()I").Int())
	}
	if got := tint(); got != argb {
		t.Fatalf("initial tint = 0x%08x, want 0x%08x", got, argb)
	}
	if color := e.viewBackgroundColor(button); color != dex.DecodeColor(argb) {
		t.Fatalf("initial CSS background = %q", color)
	}
	canvasSink := &materialCanvasSink{}
	c2d := gpu.NewCanvas2D(canvasSink, 220, 64)
	canvas := v.NewObjectWithData("Landroid/graphics/Canvas;", c2d)
	call(ripple, "setBounds", "(IIII)V", vm.IntVal(0), vm.IntVal(0), vm.IntVal(220), vm.IntVal(64))
	checkPaint := func(fill uint32) {
		t.Helper()
		call(ripple, "draw", "(Landroid/graphics/Canvas;)V", vm.RefVal(canvas))
		c2d.Present()
		paintedFill, paintedStroke := false, false
		var colors []uint32
		for cmds := canvasSink.commands; len(cmds) >= 2; {
			op := binary.LittleEndian.Uint16(cmds)
			if op == gpu.C2DPresent {
				break
			}
			if op != gpu.C2DDrawRoundRect || len(cmds) < 35 {
				t.Fatalf("unexpected background drawing opcode %d after colors %#v", op, colors)
			}
			radius := math.Float32frombits(binary.LittleEndian.Uint32(cmds[18:22]))
			color := binary.LittleEndian.Uint32(cmds[26:30])
			colors = append(colors, color)
			stroke := cmds[30] != 0
			paintedFill = paintedFill || color == fill && !stroke && radius > 0
			paintedStroke = paintedStroke || color == 0xfffa8c16 && stroke && radius > 0
			cmds = cmds[35:]
		}
		if !paintedFill || !paintedStroke {
			t.Fatalf("missing rounded fill or stroke, want fill %#x, commands colors %#v", fill, colors)
		}
	}
	checkPaint(argb)
	if !e.TapView(button.ID) || button.Text != "Material checked" {
		t.Fatalf("button did not handle click, text=%q", button.Text)
	}
	if got := tint(); got != 0xff19834c {
		t.Fatalf("changed tint = 0x%08x", got)
	}
	if color := e.viewBackgroundColor(button); color != dex.DecodeColor(0xff19834c) {
		t.Fatalf("changed CSS background = %q", color)
	}
	checkPaint(0xff19834c)
	state := call(layer, "getState", "()[I").Ref
	if !slices.Contains(state.Ints(), 16842912) {
		t.Fatal("state_checked did not reach the background layer")
	}
	call(button.Obj, "setOnClickListener", "(Landroid/view/View$OnClickListener;)V", vm.NullVal())
	if !e.TapView(button.ID) || call(button.Obj, "isChecked", "()Z").Bool() {
		t.Fatal("tap skipped MaterialButton.performClick without an external listener")
	}
}
