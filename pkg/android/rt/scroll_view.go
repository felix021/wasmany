package rt

import "github.com/felix021/wasmany/pkg/android/vm"

const (
	viewClass         = "Landroid/view/View;"
	scrollViewClass   = "Landroid/widget/ScrollView;"
	nestedScrollClass = "Landroidx/core/widget/NestedScrollView;"
)

func isVerticalScrollContainer(class *vm.Class) bool {
	for ; class != nil; class = class.Super {
		if class.Descriptor == scrollViewClass || class.Descriptor == nestedScrollClass {
			return true
		}
	}
	return false
}

func (e *Env) registerVerticalScrollViews() {
	v := e.VM
	v.RegisterHostInterface("Landroid/view/View$OnScrollChangeListener;")
	v.RegisterNative(viewClass, "setOnScrollChangeListener", "(Landroid/view/View$OnScrollChangeListener;)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_scrollChangeListener", args[0])
		return vm.NullVal(), nil
	})
	v.RegisterNative(viewClass, "onScrollChanged", "(IIII)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if report := e.observedScroll; report != nil && report.view == self {
			report.x += int64(args[0].Int()) - int64(args[2].Int())
			report.y += int64(args[1].Int()) - int64(args[3].Int())
			report.seen = true
		}
		return vm.NullVal(), nil
	})
	e.registerScrollMetrics()
	v.RegisterNative(viewClass, "scrollTo", "(II)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), e.setViewScroll(self, args[0].Int(), args[1].Int())
	})
	v.RegisterNative(viewClass, "scrollBy", "(II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		x := addScrollOffset(self.GetField("_scrollX").Int(), args[0].Int())
		y := addScrollOffset(self.GetField("_scrollY").Int(), args[1].Int())
		return v.CallVirtual(self, "scrollTo", "(II)V", vm.IntVal(x), vm.IntVal(y))
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "setClipToPadding", "(Z)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.getViewNode(self).clipPaddingDisabled = !args[0].Bool()
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "getClipToPadding", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(!e.getViewNode(self).clipPaddingDisabled), nil
	})

	v.RegisterNative(scrollViewClass, "scrollTo", "(II)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := e.getViewNode(self)
		y := args[1].Int()
		if !n.scrollContentLaidOut {
			n.pendingScrollY = &y
			return vm.NullVal(), nil
		}
		return vm.NullVal(), e.setViewScroll(self, 0, min(max(0, y), n.verticalScrollRange()))
	})
	v.RegisterNative(scrollViewClass, "setFillViewport", "(Z)V", func(_ *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_fillViewport", args[0])
		self.SetField("mFillViewport", args[0])
		e.requestViewLayout(e.getViewNode(self))
		return vm.NullVal(), nil
	})
	v.RegisterNative(scrollViewClass, "isFillViewport", "()Z", func(_ *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(self.GetField("_fillViewport").Bool()), nil
	})
	v.RegisterNative(scrollViewClass, "fullScroll", "(I)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := e.getViewNode(self)
		var y int32
		if args[0].Int() == 130 { // View.FOCUS_DOWN
			y = n.verticalScrollRange()
		}
		changed := y != self.GetField("_scrollY").Int()
		_, ex := v.CallVirtual(self, "scrollTo", "(II)V", vm.IntVal(0), vm.IntVal(y))
		return vm.BoolVal(changed), ex
	})
}

func addScrollOffset(a, b int32) int32 {
	return int32(max(int64(-1<<31), min(int64(1<<31-1), int64(a)+int64(b))))
}

func (e *Env) setViewScroll(view *vm.Object, x, y int32) *vm.Object {
	oldX, oldY := view.GetField("_scrollX").Int(), view.GetField("_scrollY").Int()
	if x == oldX && y == oldY {
		return nil
	}
	view.SetField("_scrollX", vm.IntVal(x))
	view.SetField("_scrollY", vm.IntVal(y))
	args := [4]vm.Val{vm.IntVal(x), vm.IntVal(y), vm.IntVal(oldX), vm.IntVal(oldY)}
	if _, ex := e.VM.CallVirtual(view, "onScrollChanged", "(IIII)V", args[:]...); ex != nil {
		return ex
	}
	if listener := view.GetField("_scrollChangeListener").Ref; listener != nil {
		_, ex := e.VM.CallVirtual(listener, "onScrollChange", "(Landroid/view/View;IIII)V",
			vm.RefVal(view), args[0], args[1], args[2], args[3])
		return ex
	}
	return nil
}

func (n *ViewNode) verticalScrollRange() int32 {
	if len(n.Children) == 0 || n.Children[0].Visibility == 8 {
		return 0
	}
	child := n.Children[0]
	_, _, _, h := n.guestFrame()
	bottom := child.Obj.GetField("_b").Int()
	margin := insets(child.Obj.GetField("_lp").Ref, marginKeys)
	pad := insets(n.Obj, paddingKeys)
	return max(0, bottom+margin[3]+pad[3]-h)
}

func (n *ViewNode) canScrollVertical(direction int32) bool {
	y := n.Obj.GetField("_scrollY").Int()
	if direction < 0 {
		return y > 0
	}
	return y < n.verticalScrollRange()
}

func (e *Env) layoutVerticalScrollView(n *ViewNode, width, height int32, depth int) {
	n.scrollContentLaidOut = true
	if len(n.Children) > 0 && n.Children[0].Visibility != 8 {
		child := n.Children[0]
		pad := insets(n.Obj, paddingKeys)
		lp := child.Obj.GetField("_lp").Ref
		margin := insets(lp, marginKeys)
		contentW := max(0, width-pad[0]-pad[2]-margin[0]-margin[2])
		contentH := max(0, height-pad[1]-pad[3]-margin[1]-margin[3])
		childW, childH := int32(-1), int32(-2)
		if lp != nil {
			childW, childH = lp.GetField("width").Int(), lp.GetField("height").Int()
		}
		w := contentW
		if childW >= 0 {
			w = childW
		}
		h := childH
		measureWidth := w | 0x40000000
		if childW == -2 {
			measureWidth = w | -0x80000000
		}
		if childW == -2 || h < 0 {
			measureHeight := int32(0)
			if childH >= 0 {
				measureHeight = childH | 0x40000000
			}
			_, _ = e.VM.CallVirtual(child.Obj, "measure", "(II)V", vm.IntVal(measureWidth), vm.IntVal(measureHeight))
			if childW == -2 {
				w = child.Obj.GetField("_mw").Int() & 0xffffff
			}
			if h < 0 {
				h = child.Obj.GetField("_mh").Int() & 0xffffff
				if h == 0 {
					h = e.intrinsicViewHeight(child, max(1, w), 0)
				}
			}
		}
		if h < contentH {
			var fillViewport bool
			if n.Obj.Class != nil {
				if m := e.VM.LookupVirtual(n.Obj.Class, "isFillViewport", "()Z"); m != nil {
					fill, _ := e.VM.ExecMethod(m, n.Obj, nil)
					fillViewport = fill.Bool()
				} else {
					fillViewport = n.Obj.GetField("_fillViewport").Bool()
				}
			} else {
				fillViewport = n.Obj.GetField("_fillViewport").Bool()
			}
			if fillViewport || childH == -1 {
				h = contentH
			}
		}
		e.layoutNode(child, pad[0]+margin[0], pad[1]+margin[1], w, h, depth+1)
	}
	y := n.Obj.GetField("_scrollY").Int()
	if n.pendingScrollY != nil {
		y = *n.pendingScrollY
		n.pendingScrollY = nil
	}
	if _, ex := e.VM.CallVirtual(n.Obj, "scrollTo", "(II)V", vm.IntVal(0), vm.IntVal(y)); ex != nil {
		e.VM.Log("[layout] %s.scrollTo: %s", n.Tag, e.VM.FormatException(ex))
	}
}

func (n *ViewNode) hasVerticalScrollParent() bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.verticalScroll {
			return true
		}
	}
	return false
}

type viewportClip struct {
	left, top, right, bottom int32
}

func (c viewportClip) intersect(other viewportClip) viewportClip {
	return viewportClip{
		max(c.left, other.left), max(c.top, other.top),
		min(c.right, other.right), min(c.bottom, other.bottom),
	}
}

func (c viewportClip) shift(x, y int32) viewportClip {
	return viewportClip{c.left + x, c.top + y, c.right + x, c.bottom + y}
}

func (c viewportClip) empty() bool {
	return c.right <= c.left || c.bottom <= c.top
}

func (n *ViewNode) scrollViewportClip(w, h int32) viewportClip {
	if n.verticalScroll && !n.clipPaddingDisabled {
		pad := insets(n.Obj, paddingKeys)
		return viewportClip{max(0, pad[0]), max(0, pad[1]), w - max(0, pad[2]), h - max(0, pad[3])}
	}
	return viewportClip{0, 0, w, h}
}

// A view can stay attached after scrolling out of an ancestor viewport.
// Check its current frame before dispatching delayed browser inputs.
func (n *ViewNode) visibleWithinVerticalScroll() bool {
	if !n.hasVerticalScrollParent() {
		return true
	}
	_, _, w, h := n.guestFrame()
	area := viewportClip{0, 0, w, h}
	for node := n; node.Parent != nil; node = node.Parent {
		parent := node.Parent
		if node.Visibility != 0 || parent.Visibility != 0 || area.empty() {
			return false
		}
		x, y, _, _ := node.guestFrame()
		area = area.shift(x-parent.Obj.GetField("_scrollX").Int(), y-parent.Obj.GetField("_scrollY").Int())
		_, _, pw, ph := parent.guestFrame()
		if pw > 0 && ph > 0 {
			area = area.intersect(parent.scrollViewportClip(pw, ph))
		}
	}
	return !area.empty()
}
