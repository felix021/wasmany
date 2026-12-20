package rt

import (
	"math"
	"testing"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestTypedValueConversions(t *testing.T) {
	v := vm.New()
	NewEnv(v, NewVFS(""))
	const cls = "Landroid/util/TypedValue;"
	const metrics = "Landroid/util/DisplayMetrics;"
	m := v.NewObject(metrics)
	m.SetField("density", vm.FloatVal(2))
	m.SetField("scaledDensity", vm.FloatVal(3))
	m.SetField("xdpi", vm.FloatVal(144))
	for u, scale := range []float32{1, 2, 3, 2, 144, 144 / 25.4} {
		for _, op := range []string{"applyDimension", "convertDimensionToPixels", "deriveDimension", "convertPixelsToDimension"} {
			input, want := float32(-5), -5*scale
			if op == "deriveDimension" || op == "convertPixelsToDimension" {
				input, want = want, input
			}
			got, ex := v.CallStatic(cls, op, "(IF"+metrics+")F", vm.IntVal(int32(u)), vm.FloatVal(input), vm.RefVal(m))
			if ex != nil || math.Abs(float64(got.Float()-want)) > 1e-4 {
				t.Errorf("%s unit %d got %g, %v", op, u, got.Float(), ex)
			}
		}
	}
	for packed, want := range map[uint32]float64{0xfffffe00: -2, 0x4010: 0.5, 0x400020: 0.5, 0xc0000031: -0.5} {
		if got := complexValue(packed); got != want {
			t.Errorf("%x got %g", packed, got)
		}
	}
	for _, tc := range []struct{ data, size, offset int32 }{{0, 0, 0}, {0x1010, 1, 0}, {-4096 + 16, -1, 0}, {-49152 + 16, -2, -1}} {
		for op, want := range map[string]int32{"Size": tc.size, "Offset": tc.offset} {
			got, ex := v.CallStatic(cls, "complexToDimensionPixel"+op, "(I"+metrics+")I", vm.IntVal(tc.data), vm.RefVal(m))
			if ex != nil || got.Int() != want {
				t.Errorf("%d %s got %d %v", tc.data, op, got.Int(), ex)
			}
		}
	}
	if _, ex := v.CallStatic(cls, "deriveDimension", "(IF"+metrics+")F", vm.IntVal(6), vm.FloatVal(1), vm.RefVal(m)); ex == nil {
		t.Fatal("invalid unit accepted")
	}
}
