package rt

import (
	"math"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

// The upper 24 bits hold a signed mantissa. Bits 4 and 5 select the radix.
func complexValue(data uint32) float64 {
	frac := [4]int{0, 7, 15, 23}[(data>>4)&3]
	return math.Ldexp(float64(int32(data)>>8), -frac)
}

func complexFraction(data uint32, base, parent float32) float32 {
	switch data & 15 {
	case 0:
		return float32(complexValue(data)) * base
	case 1:
		return float32(complexValue(data)) * parent
	}
	return 0
}

func metricScale(unit int32, metrics *vm.Object) float32 {
	switch unit {
	case 0:
		return 1
	case 1:
		return metrics.GetField("density").Float()
	case 2:
		return metrics.GetField("scaledDensity").Float()
	case 3:
		return metrics.GetField("xdpi").Float() / 72
	case 4:
		return metrics.GetField("xdpi").Float()
	case 5:
		return metrics.GetField("xdpi").Float() / 25.4
	}
	return 0
}

func (e *Env) registerTypedValues() {
	v := e.VM
	const cls = "Landroid/util/TypedValue;"
	v.RegisterHostClass(cls, "Ljava/lang/Object;")
	v.RegisterNative(cls, "complexToFloat", "(I)F", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(float32(complexValue(uint32(a[0].Int())))), nil
	})
	v.RegisterNative(cls, "getFloat", "()F", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(math.Float32frombits(uint32(self.GetField("data").Int()))), nil
	})
	v.RegisterNative(cls, "getComplexUnit", "()I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(self.GetField("data").Int() & 15), nil
	})
	v.RegisterNative(cls, "complexToFraction", "(IFF)F", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(complexFraction(uint32(a[0].Int()), a[1].Float(), a[2].Float())), nil
	})
	v.RegisterNative(cls, "getFraction", "(FF)F", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.FloatVal(complexFraction(uint32(self.GetField("data").Int()), a[0].Float(), a[1].Float())), nil
	})
	v.RegisterNative("Landroid/content/res/Resources;", "getFraction", "(III)F", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		value := e.resolveDimensionAttr(dex.XMLAttr{DataType: 1, Data: uint32(a[0].Int())})
		if value.DataType != 6 {
			return vm.NullVal(), v.NewThrowable("Landroid/content/res/Resources$NotFoundException;", "expected a fraction resource")
		}
		return vm.FloatVal(complexFraction(value.Data, float32(a[1].Int()), float32(a[2].Int()))), nil
	})
	for _, name := range []string{"applyDimension", "convertDimensionToPixels", "deriveDimension", "convertPixelsToDimension"} {
		v.RegisterNative(cls, name, "(IFLandroid/util/DisplayMetrics;)F", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			unit, val, metrics := a[0].Int(), a[1].Float(), a[2].Ref
			if unit >= 1 && unit <= 5 && metrics == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "null display metrics")
			}
			scale := metricScale(unit, metrics)
			if name == "deriveDimension" || name == "convertPixelsToDimension" {
				if unit < 0 || unit > 5 {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "invalid dimension unit")
				}
				if scale == 0 {
					return vm.FloatVal(0), nil
				}
				return vm.FloatVal(val / scale), nil
			}
			return vm.FloatVal(val * scale), nil
		})
	}
	for _, op := range []struct{ name, desc string }{
		{"getDimension", "(Landroid/util/DisplayMetrics;)F"},
		{"complexToDimension", "(ILandroid/util/DisplayMetrics;)F"},
		{"complexToDimensionPixelOffset", "(ILandroid/util/DisplayMetrics;)I"},
		{"complexToDimensionPixelSize", "(ILandroid/util/DisplayMetrics;)I"},
	} {
		v.RegisterNative(cls, op.name, op.desc, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			data := a[0].Int()
			if op.name == "getDimension" {
				data = self.GetField("data").Int()
			}
			metrics := a[len(a)-1].Ref
			unit := data & 15
			if unit >= 1 && unit <= 5 && metrics == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "null display metrics")
			}
			value := float32(complexValue(uint32(data))) * metricScale(unit, metrics)
			switch op.name {
			case "complexToDimensionPixelOffset":
				return vm.IntVal(int32(value)), nil
			case "complexToDimensionPixelSize":
				return vm.IntVal(pixelSize(float64(value))), nil
			}
			return vm.FloatVal(value), nil
		})
	}
}
