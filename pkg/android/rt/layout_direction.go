package rt

import "github.com/felix021/wasmany/pkg/android/vm"

// Zero means inherit. Keep explicit LTR distinct from an unset direction.
func (n *ViewNode) layoutDirection() int32 {
	for ; n != nil; n = n.Parent {
		if n.direction != 0 {
			return int32(n.direction - 1)
		}
	}
	return 0
}

func (n *ViewNode) resolvePadding() {
	left, right := n.Obj.GetField("_padAbsoluteL"), n.Obj.GetField("_padAbsoluteR")
	rtl := n.layoutDirection() == 1
	if rtl {
		left, right = right, left
	}
	if n.Obj.GetField("_padHasStart").Bool() {
		left = n.Obj.GetField("_padStart")
	}
	if n.Obj.GetField("_padHasEnd").Bool() {
		right = n.Obj.GetField("_padEnd")
	}
	if rtl {
		left, right = right, left
	}
	n.Obj.SetField("_padL", left)
	n.Obj.SetField("_padR", right)
}

func (e *Env) updateDirection(n *ViewNode) {
	if n.relativePadding {
		n.resolvePadding()
	}
	e.resolveLayoutParams(n)
	n.layoutRequested = true
	n.invalidateMeasureCache()
	for _, child := range n.Children {
		if child.direction == 0 {
			e.updateDirection(child)
		}
	}
}

func resolveMargins(lp *vm.Object, direction int32) {
	lp.SetField("_direction", vm.IntVal(direction))
	mask := lp.GetField("_relative").Int()
	if mask == 0 {
		return
	}
	left, right := lp.GetField("_absoluteLeft"), lp.GetField("_absoluteRight")
	if direction == 1 {
		left, right = right, left
	}
	if mask&1 != 0 {
		left = lp.GetField("_start")
	}
	if mask&2 != 0 {
		right = lp.GetField("_end")
	}
	if direction == 1 {
		left, right = right, left
	}
	lp.SetField("leftMargin", left)
	lp.SetField("rightMargin", right)
}

func setRelativeMargin(lp *vm.Object, start bool, value vm.Val) {
	mask := lp.GetField("_relative").Int()
	if mask == 0 {
		lp.SetField("_absoluteLeft", lp.GetField("leftMargin"))
		lp.SetField("_absoluteRight", lp.GetField("rightMargin"))
	}
	if start {
		lp.SetField("_start", value)
		mask |= 1
	} else {
		lp.SetField("_end", value)
		mask |= 2
	}
	lp.SetField("_relative", vm.IntVal(mask))
	resolveMargins(lp, lp.GetField("_direction").Int())
}

func (e *Env) registerLayoutDirection() {
	const view = "Landroid/view/View;"
	const margin = "Landroid/view/ViewGroup$MarginLayoutParams;"
	v := e.VM
	v.RegisterNative(view, "getLayoutDirection", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(e.getViewNode(self).layoutDirection()), nil
	})
	v.RegisterNative(view, "isLayoutRtl", "()Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(e.getViewNode(self).layoutDirection() == 1), nil
	})
	v.RegisterNative(view, "setLayoutDirection", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := e.getViewNode(self)
		old := n.layoutDirection()
		n.direction = 0
		if d := args[0].Int(); d == 0 || d == 1 {
			n.direction = uint8(d + 1)
		}
		if old != n.layoutDirection() {
			e.updateDirection(n)
			e.requestViewLayout(n)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(margin, "resolveLayoutDirection", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		resolveMargins(self, args[0].Int())
		return vm.NullVal(), nil
	})
	v.RegisterNative(margin, "getLayoutDirection", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_direction"), nil
	})
	for _, side := range []string{"Start", "End"} {
		v.RegisterNative(margin, "setMargin"+side, "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			setRelativeMargin(self, side == "Start", args[0])
			return vm.NullVal(), nil
		})
		v.RegisterNative(margin, "getMargin"+side, "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			if (side == "Start") == (self.GetField("_direction").Int() == 0) {
				return self.GetField("leftMargin"), nil
			}
			return self.GetField("rightMargin"), nil
		})
	}
}
