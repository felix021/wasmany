package rt

import "github.com/felix021/wasmany/pkg/android/vm"

type scrollAxis struct {
	name, offsetField string
	horizontal        bool
}

var (
	horizontalScroll = scrollAxis{"Horizontal", "_scrollX", true}
	verticalScroll   = scrollAxis{"Vertical", "_scrollY", false}
)

func (a scrollAxis) canScrollMethod() string   { return "canScroll" + a.name + "ly" }
func (a scrollAxis) metric(kind string) string { return "compute" + a.name + "Scroll" + kind }

func (e *Env) registerScrollMetrics() {
	v := e.VM
	for _, axis := range [...]scrollAxis{horizontalScroll, verticalScroll} {
		v.RegisterNative(viewClass, axis.metric("Offset"), "()I", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			return self.GetField(axis.offsetField), nil
		})
		size := func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
			_, _, width, height := e.getViewNode(self).guestFrame()
			if axis.horizontal {
				return vm.IntVal(width), nil
			}
			return vm.IntVal(height), nil
		}
		v.RegisterNative(viewClass, axis.metric("Range"), "()I", size)
		v.RegisterNative(viewClass, axis.metric("Extent"), "()I", size)
		v.RegisterNative(viewClass, axis.canScrollMethod(), "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			direction := args[0].Int()
			if n := e.getViewNode(self); !axis.horizontal && n.verticalScroll {
				return vm.BoolVal(n.canScrollVertical(direction)), nil
			}
			offset, ex := v.CallVirtual(self, axis.metric("Offset"), "()I")
			if ex != nil {
				return vm.NullVal(), ex
			}
			total, ex := v.CallVirtual(self, axis.metric("Range"), "()I")
			if ex != nil {
				return vm.NullVal(), ex
			}
			extent, ex := v.CallVirtual(self, axis.metric("Extent"), "()I")
			if ex != nil {
				return vm.NullVal(), ex
			}
			available := int64(total.Int()) - int64(extent.Int())
			return vm.BoolVal(available > 0 && (direction < 0 && offset.Int() > 0 ||
				direction >= 0 && int64(offset.Int()) < available-1)), nil
		})
	}
}

type guestScrollObservation struct {
	view *vm.Object
	x, y int64
	seen bool
}

func scrollConsumed(offered int32, consumed int64) int32 {
	return int32(max(int64(min(0, offered)), min(int64(max(0, offered)), consumed)))
}

func (e *Env) guestCanScroll(view *vm.Object, axis scrollAxis, delta int32) (bool, *vm.Object) {
	if delta == 0 {
		return false, nil
	}
	v := e.VM
	canScroll := v.LookupVirtual(view.Class, axis.canScrollMethod(), "(I)Z")
	scrollRange := v.LookupVirtual(view.Class, axis.metric("Range"), "()I")
	if (canScroll == nil || canScroll.Code == nil) && (scrollRange == nil || scrollRange.Code == nil) {
		// Guest views without an axis or range implementation keep their
		// previous opportunity to handle the movement themselves.
		return true, nil
	}
	result, ex := v.CallVirtual(view, axis.canScrollMethod(), "(I)Z", vm.IntVal(delta))
	return result.Bool(), ex
}

func (e *Env) invokeGuestScroll(n *ViewNode, dx, dy int32) *vm.Object {
	wasScrolling := n.guestScrolling
	n.guestScrolling = true
	defer func() { n.guestScrolling = wasScrolling }()
	_, ex := e.VM.CallVirtual(n.Obj, "scrollBy", "(II)V", vm.IntVal(dx), vm.IntVal(dy))
	return ex
}

func (e *Env) scrollGuestWithAncestors(n *ViewNode, dx, dy int32, hasAncestor bool) (int32, int32, *vm.Object) {
	if !hasAncestor {
		return 0, 0, e.invokeGuestScroll(n, dx, dy)
	}
	v := e.VM
	if m := v.LookupVirtual(n.Obj.Class, "hasNestedScrollingParent", "()Z"); m != nil && m.Code != nil {
		result, ex := v.ExecMethod(m, n.Obj, nil)
		if ex != nil {
			return 0, 0, ex
		}
		if result.Bool() {
			// The guest already has a touch nested-scrolling session. Its
			// parent receives the unconsumed movement through AndroidX.
			return 0, 0, e.invokeGuestScroll(n, dx, dy)
		}
	}
	// RecyclerView moves child frames and reports the consumed pixel count
	// via View.onScrollChanged. Its scrollX and scrollY stay unchanged.
	observation := guestScrollObservation{view: n.Obj}
	prev := e.observedScroll
	e.observedScroll = &observation
	ex := e.invokeGuestScroll(n, dx, dy)
	e.observedScroll = prev
	if ex != nil {
		return 0, 0, ex
	}
	if observation.seen {
		return dx - scrollConsumed(dx, observation.x), dy - scrollConsumed(dy, observation.y), nil
	}

	// An unsupported axis or a boundary may produce no callback. Consult
	// public scroll metrics only then, since layout managers may traverse
	// attached children to calculate the range and extent.
	var remainingX, remainingY int32
	if can, ex := e.guestCanScroll(n.Obj, horizontalScroll, dx); ex != nil {
		return 0, 0, ex
	} else if !can {
		remainingX = dx
	}
	if can, ex := e.guestCanScroll(n.Obj, verticalScroll, dy); ex != nil {
		return 0, 0, ex
	} else if !can {
		remainingY = dy
	}
	return remainingX, remainingY, nil
}
