package rt

import "github.com/felix021/wasmany/pkg/android/vm"

func absoluteGravity(gravity, direction int32) int32 {
	const relative = 0x800000
	if gravity&relative != 0 {
		if direction == 1 && (gravity&7 == 3 || gravity&7 == 5) {
			gravity ^= 6
		}
		gravity &^= relative
	}
	return gravity
}

func gravityAxis(bits, size, lo, hi, adjust int32) (int32, int32) {
	var start, end int32
	switch bits & 6 {
	case 2:
		start = lo + adjust
		end = start + size
	case 4:
		end = hi - adjust
		start = end - size
	case 6:
		return lo + adjust, hi + adjust
	default:
		start = lo + (hi-lo-size)/2 + adjust
		end = start + size
	}
	if bits&8 != 0 {
		start = max(lo, start)
		end = min(hi, end)
	}
	return start, end
}

func (e *Env) registerGravity() {
	v := e.VM
	const gravity = "Landroid/view/Gravity;"
	const rect = "Landroid/graphics/Rect;"
	v.RegisterNative(gravity, "getAbsoluteGravity", "(II)I", func(v *vm.VM, o *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(absoluteGravity(a[0].Int(), a[1].Int())), nil
	})
	for _, adjust := range []string{"", "II"} {
		for _, direction := range []string{"", "I"} {
			v.RegisterNative(gravity, "apply", "(III"+rect+adjust+rect+direction+")V", func(v *vm.VM, o *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
				g := a[0].Int()
				if direction != "" {
					g = absoluteGravity(g, a[len(a)-1].Int())
				}
				var dx, dy int32
				if adjust != "" {
					dx, dy = a[4].Int(), a[5].Int()
				}
				bounds, dst := a[3].Ref, a[4+len(adjust)].Ref
				l, r := gravityAxis(g, a[1].Int(), bounds.GetField("left").Int(), bounds.GetField("right").Int(), dx)
				t, b := gravityAxis(g>>4, a[2].Int(), bounds.GetField("top").Int(), bounds.GetField("bottom").Int(), dy)
				dst.SetField("left", vm.IntVal(l))
				dst.SetField("top", vm.IntVal(t))
				dst.SetField("right", vm.IntVal(r))
				dst.SetField("bottom", vm.IntVal(b))
				return vm.NullVal(), nil
			})
		}
	}
	v.RegisterNative(rect, "offset", "(II)V", func(v *vm.VM, o *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		for i, key := range []string{"left", "top", "right", "bottom"} {
			o.SetField(key, vm.IntVal(o.GetField(key).Int()+a[i%2].Int()))
		}
		return vm.NullVal(), nil
	})
}
