package rt

import (
	"math"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/gpu"
)

func TestPictureMatrixAndClip(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	sink := &materialCanvasSink{}
	e.Canvas2D.SetSink(sink)
	call := func(o *vm.Object, name, sig string, a ...vm.Val) vm.Val {
		t.Helper()
		r, ex := v.CallVirtual(o, name, sig, a...)
		if ex != nil {
			t.Fatalf("%s%s: %s", name, sig, v.FormatException(ex))
		}
		return r
	}
	f := vm.FloatVal
	floats := func(x ...float32) *vm.Object {
		o := v.NewArray("[F", len(x))
		for i := range x {
			o.Ints()[i] = int64(math.Float32bits(x[i]))
		}
		return o
	}

	pic := v.NewObject("Landroid/graphics/Picture;")
	call(pic, "<init>", "()V")
	rec := call(pic, "beginRecording", "(II)Landroid/graphics/Canvas;", vm.IntVal(20), vm.IntVal(10)).Ref
	if n := call(rec, "save", "()I").Int(); n != 1 {
		t.Errorf("first save = %d", n)
	}
	if n := call(rec, "save", "()I").Int(); n != 2 {
		t.Errorf("second save = %d", n)
	}
	m := v.NewObject("Landroid/graphics/Matrix;")
	call(m, "<init>", "()V")
	call(m, "setValues", "([F)V", vm.RefVal(floats(2, 0, 3, 0, 4, 5, 0, 0, 1)))
	call(rec, "concat", "(Landroid/graphics/Matrix;)V", vm.RefVal(m))
	bounds := call(rec, "getClipBounds", "()Landroid/graphics/Rect;").Ref
	if l, tp, r, b := anyRectEdges(bounds); [4]float32{l, tp, r, b} != [4]float32{-2, -2, 9, 2} {
		t.Errorf("clip bounds = %v %v %v %v", l, tp, r, b)
	}
	if !call(rec, "clipRect", "(FFFF)Z", f(0), f(0), f(1), f(1)).Bool() || call(rec, "clipRect", "(FFFF)Z", f(5), f(0), f(6), f(1)).Bool() {
		t.Error("clipRect results")
	}
	call(rec, "restoreToCount", "(I)V", vm.IntVal(1))
	got := floats(make([]float32, 9)...)
	call(call(rec, "getMatrix", "()Landroid/graphics/Matrix;").Ref, "getValues", "([F)V", vm.RefVal(got))
	if floatAt(got, 0) != 1 || floatAt(got, 2) != 0 || floatAt(got, 8) != 1 {
		t.Errorf("matrix after restoreToCount = %v", got.Ints())
	}
	call(pic, "endRecording", "()V")
	if w := call(pic, "getWidth", "()I").Int(); w != 20 {
		t.Errorf("width = %d", w)
	}
	want := pictureOf(pic).commands

	// drawPicture into a rectangle scales the recording to it.
	target := v.NewObjectWithData("Landroid/graphics/Canvas;", e.Canvas2D)
	dst := v.NewObject("Landroid/graphics/RectF;")
	setEdges(dst, 5, 6, 45, 16)
	call(target, "drawPicture", "(Landroid/graphics/Picture;Landroid/graphics/RectF;)V", vm.RefVal(pic), vm.RefVal(dst))
	e.Canvas2D.Present()
	ref := &materialCanvasSink{}
	c := gpu.NewCanvas2D(ref, 1, 1)
	c.Save()
	c.Translate(5, 6)
	c.Scale(2, 1)
	c.Play(want)
	c.Restore()
	c.Present()
	if len(want) == 0 || string(sink.commands) != string(ref.commands) {
		t.Errorf("drawPicture wrote %d bytes, want %d", len(sink.commands), len(ref.commands))
	}

	for _, x := range []struct {
		h, s, v float32
		want    uint32
	}{{0, 1, 1, 0xffff0000}, {120, 1, 1, 0xff00ff00}, {240, 1, .5, 0xff000080}, {60, 0, 1, 0xffffffff}, {30, 1, 1, 0xffff8000}} {
		r, ex := v.CallStatic("Landroid/graphics/Color;", "HSVToColor", "([F)I", vm.RefVal(floats(x.h, x.s, x.v)))
		if ex != nil || uint32(r.Int()) != x.want {
			t.Errorf("HSVToColor(%v,%v,%v) = %#x, want %#x", x.h, x.s, x.v, uint32(r.Int()), x.want)
		}
	}
}
