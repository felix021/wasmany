package rt

import (
	"math"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestMaterialGeometry(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	call := func(o *vm.Object, name, desc string, a ...vm.Val) vm.Val {
		t.Helper()
		ret, ex := v.CallVirtual(o, name, desc, a...)
		if ex != nil {
			t.Fatal(name, v.FormatException(ex))
		}
		return ret
	}
	f, ref := vm.FloatVal, vm.RefVal
	m := v.NewObject("Landroid/graphics/Matrix;")
	call(m, "setTranslate", "(FF)V", f(10), f(20))
	if !call(m, "preRotate", "(F)Z", f(90)).Bool() {
		t.Fatal("preRotate")
	}
	pts := v.NewArray("[F", 6)
	for i, n := range []float32{2, 3, 4, 5} {
		pts.Ints()[i] = int64(math.Float32bits(n))
	}
	call(m, "mapPoints", "([FI[FII)V", ref(pts), vm.IntVal(2), ref(pts), vm.IntVal(0), vm.IntVal(2))
	check := func(want ...float32) {
		t.Helper()
		for i, n := range want {
			if got := math.Float32frombits(uint32(pts.Ints()[i])); math.Abs(float64(got-n)) > 0.0001 {
				t.Fatalf("point %d = %g, want %g", i, got, n)
			}
		}
	}
	check(2, 3, 7, 22, 5, 24)
	inv := v.NewObject("Landroid/graphics/Matrix;")
	if !call(m, "invert", "(Landroid/graphics/Matrix;)Z", ref(inv)).Bool() {
		t.Fatal("inverse")
	}
	call(inv, "mapPoints", "([F)V", ref(pts))
	check(-17, 8, 2, 3, 4, 5)
	call(inv, "setScale", "(FF)V", f(0), f(1))
	if call(inv, "invert", "(Landroid/graphics/Matrix;)Z", ref(m)).Bool() {
		t.Fatal("singular matrix")
	}
	rect := v.NewObject("Landroid/graphics/RectF;")
	call(rect, "set", "(FFFF)V", f(0), f(2), f(8), f(6))
	if call(rect, "centerX", "()F").Float() != 4 || call(rect, "centerY", "()F").Float() != 4 || call(rect, "isEmpty", "()Z").Bool() {
		t.Fatal("rectangle center")
	}
	p := v.NewObject("Landroid/graphics/Path;")
	call(p, "arcTo", "(Landroid/graphics/RectF;FFZ)V", ref(rect), f(0), f(90), vm.BoolVal(true))
	call(p, "transform", "(Landroid/graphics/Matrix;)V", ref(m))
	call(p, "computeBounds", "(Landroid/graphics/RectF;Z)V", ref(rect), vm.BoolVal(true))
	for key, want := range map[string]float32{"left": 4, "right": 6, "top": 24, "bottom": 28} {
		if got := rect.GetField(key).Float(); got != want {
			t.Fatalf("%s=%f want %f", key, got, want)
		}
	}
	call(p, "rewind", "()V")
	if !call(p, "isEmpty", "()Z").Bool() {
		t.Fatal("rewind")
	}

	call(p, "addRect", "(Landroid/graphics/RectF;Landroid/graphics/Path$Direction;)V", ref(rect), v.GetStaticField("Landroid/graphics/Path$Direction;", "CCW"))
	verbs := p.Data.(*pathData).Verbs
	if len(verbs) != 5 || verbs[1].Args[0] != 4 || verbs[1].Args[1] != 28 || verbs[4].Op != 4 {
		t.Fatalf("CCW rectangle: %v", verbs)
	}
	if _, ex := v.CallVirtual(m, "mapPoints", "([FI[FII)V", ref(pts), vm.IntVal(1), ref(pts), vm.IntVal(0), vm.IntVal(3)); ex == nil || ex.Class.Descriptor != "Ljava/lang/ArrayIndexOutOfBoundsException;" {
		t.Fatal("bad point range accepted")
	}
	call(m, "reset", "()V")
	call(m, "setRotate", "(FFF)V", f(180), f(2), f(3))
	call(m, "postTranslate", "(FF)Z", f(10), f(11))
	call(m, "mapPoints", "([F)V", ref(pts))
	check(31, 9, 12, 14, 10, 12)
}
