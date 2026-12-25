package rt

import (
	"strings"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

// RegisterAndroidLayout installs the minimal View measurement/layout primitives
// needed by real AndroidX containers (ViewPager, CoordinatorLayout, NestedScrollView, ...)
// which rely on View.measure / View.layout / ViewGroup.measureChildWithMargins.
//
// It is called after RegisterAndroidV06Compat so its native registrations
// override the compatibility no-ops (notably View.measure).
func (e *Env) RegisterAndroidLayout() {
	v := e.VM
	e.registerTextMeasure()
	e.registerLinearLayoutMeasure()
	e.registerLayoutDirection()
	for _, method := range []string{"onViewAdded", "onViewRemoved"} {
		v.RegisterNative("Landroid/view/ViewGroup;", method, "(Landroid/view/View;)V", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	}

	const (
		modeShift  = 30
		modeMask   = int32(-0x40000000)
		sizeMask   = int32(0x3FFFFFFF)
		specExact  = int32(0x40000000)
		specAtMost = int32(-0x80000000)
	)
	_ = modeShift
	_ = modeMask
	_ = sizeMask
	_ = specExact
	_ = specAtMost

	defaultSize := func(minSize, spec int32) int32 {
		mode := spec & ^int32(0x3FFFFFFF)
		if mode == 0 { // UNSPECIFIED
			return minSize
		}
		return spec & 0x3FFFFFFF
	}
	intField := func(o *vm.Object, name string) int32 {
		if o == nil {
			return 0
		}
		return o.GetField(name).Int()
	}

	// --- View sizing / measurement ---
	v.RegisterNative("Landroid/view/View;", "setMeasuredDimension", "(II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_mw", vm.IntVal(args[0].Int()))
		self.SetField("_mh", vm.IntVal(args[1].Int()))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "setMeasuredDimensionRaw", "(II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		self.SetField("_mw", vm.IntVal(args[0].Int()))
		self.SetField("_mh", vm.IntVal(args[1].Int()))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getMeasuredWidth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if w := intField(self, "_mw"); (w&0x00ffffff) > 0 || intField(self, "_measured") != 0 {
			return vm.IntVal(w & 0x00ffffff), nil
		}
		return vm.IntVal(e.SurfaceWidth), nil
	})
	v.RegisterNative("Landroid/view/View;", "getMeasuredWidthAndState", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if w := intField(self, "_mw"); (w&0x00ffffff) > 0 || intField(self, "_measured") != 0 {
			return vm.IntVal(w), nil
		}
		return vm.IntVal(e.SurfaceWidth), nil
	})
	v.RegisterNative("Landroid/view/View;", "getMeasuredHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h := intField(self, "_mh"); (h&0x00ffffff) > 0 || intField(self, "_measured") != 0 {
			return vm.IntVal(h & 0x00ffffff), nil
		}
		return vm.IntVal(e.SurfaceHeight), nil
	})
	v.RegisterNative("Landroid/view/View;", "getMeasuredHeightAndState", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h := intField(self, "_mh"); (h&0x00ffffff) > 0 || intField(self, "_measured") != 0 {
			return vm.IntVal(h), nil
		}
		return vm.IntVal(e.SurfaceHeight), nil
	})
	v.RegisterNative("Landroid/view/View;", "getMeasuredState", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		mw := uint32(intField(self, "_mw"))
		mh := uint32(intField(self, "_mh"))
		state := (mw & 0xff000000) | ((mh >> 16) & 0x0000ff00)
		return vm.IntVal(int32(state)), nil
	})
	v.RegisterNative("Landroid/view/View;", "getSuggestedMinimumWidth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/view/View;", "getSuggestedMinimumHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(0), nil
	})
	v.RegisterNative("Landroid/view/View;", "getDefaultSize", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(defaultSize(args[0].Int(), args[1].Int())), nil
	})
	v.RegisterNative("Landroid/view/View;", "resolveSize", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		size, spec := args[0].Int(), args[1].Int()
		mode := spec & ^int32(0x3FFFFFFF)
		specSize := spec & 0x3FFFFFFF
		if mode == 0x40000000 { // EXACTLY
			return vm.IntVal(specSize), nil
		}
		if mode == -0x80000000 && specSize < size { // AT_MOST
			return vm.IntVal(specSize), nil
		}
		return vm.IntVal(size), nil
	})
	v.RegisterNative("Landroid/view/View;", "resolveSizeAndState", "(III)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		size, spec, state := args[0].Int(), args[1].Int(), args[2].Int()
		mode := spec & ^int32(0x3FFFFFFF)
		specSize := spec & 0x3FFFFFFF
		if mode == 0x40000000 {
			return vm.IntVal(specSize | (state & -0x1000000)), nil
		}
		if mode == -0x80000000 && specSize < size { // AT_MOST
			return vm.IntVal(specSize | (state & -0x1000000) | 0x01000000), nil
		}
		return vm.IntVal(size | (state & -0x1000000)), nil
	})
	v.RegisterNative("Landroid/view/View;", "combineMeasuredStates", "(II)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(args[0].Int() | args[1].Int()), nil
	})

	// measure(II)V: dispatch to onMeasure (DEX override if present, otherwise
	// the native default below).
	measureDepth := 0
	v.RegisterNative("Landroid/view/View;", "measure", "(II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if self == nil || measureDepth > 48 {
			return vm.NullVal(), nil
		}
		ws, hs := args[0].Int(), args[1].Int()
		node := e.getViewNode(self)
		if e.LayoutBusy && e.measurePass != 0 && node.measuredPass == e.measurePass &&
			node.lastMeasureWS == ws && node.lastMeasureHS == hs {
			return vm.NullVal(), nil
		}
		measureDepth++
		epochBefore := node.forceLayoutEpoch
		self.SetField("_measured", vm.IntVal(1))
		defer func() { measureDepth-- }()
		if _, exc := v.CallVirtual(self, "onMeasure", "(II)V", args[0], args[1]); exc != nil {
			v.Log("[layout] %s.onMeasure exc: %s", self.Class.Descriptor, v.FormatException(exc))
			return vm.NullVal(), nil
		}
		if e.LayoutBusy && node.forceLayoutEpoch == epochBefore {
			node.measuredPass = e.measurePass
			node.lastMeasureWS = ws
			node.lastMeasureHS = hs
		}
		return vm.NullVal(), nil
	})
	// Native fallback matching AOSP View.onMeasure.
	v.RegisterNative("Landroid/view/View;", "onMeasure", "(II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		w := defaultSize(0, args[0].Int())
		h := defaultSize(0, args[1].Int())
		self.SetField("_mw", vm.IntVal(w))
		self.SetField("_mh", vm.IntVal(h))
		return vm.NullVal(), nil
	})
	// Host groups can be nested below arbitrary DEX containers. Run their
	// child layout at the actual onLayout dispatch, including calls from DEX.
	layoutDepth := 0
	v.RegisterNative("Landroid/view/View;", "onLayout", "(ZIIII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if layoutDepth < 48 {
			layoutDepth++
			defer func() { layoutDepth-- }()
			n := e.getViewNode(self)
			e.layoutHostChildren(n, args[3].Int()-args[1].Int(), args[4].Int()-args[2].Int(), layoutDepth)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "onSizeChanged", "(IIII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "layout", "(IIII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		l, t, r, b := args[0].Int(), args[1].Int(), args[2].Int(), args[3].Int()
		oldL, oldT, oldR, oldB := intField(self, "_l"), intField(self, "_t"), intField(self, "_r"), intField(self, "_b")
		self.SetField("_l", vm.IntVal(l))
		self.SetField("_t", vm.IntVal(t))
		self.SetField("_r", vm.IntVal(r))
		self.SetField("_b", vm.IntVal(b))
		m := v.LookupVirtual(self.Class, "onLayout", "(ZIIII)V")
		node := e.getViewNode(self)
		node.layoutRequested = false
		node.customLayout = m != nil && m.Code != nil
		if node.customLayout {
			method := v.LookupVirtual(self.Class, "scrollBy", "(II)V")
			if !node.guestScroll && method != nil && method.Code != nil {
				node.guestScroll = true
				for _, child := range node.Children {
					e.assignGuestRowToken(child)
				}
			}
		}
		changed := oldL != l || oldT != t || oldR != r || oldB != b
		if _, exc := v.CallVirtual(self, "onLayout", "(ZIIII)V", vm.BoolVal(changed), vm.IntVal(l), vm.IntVal(t), vm.IntVal(r), vm.IntVal(b)); exc != nil {
			v.Log("[layout] %s.onLayout exc: %s", self.Class.Descriptor, v.FormatException(exc))
		}
		if r-l != oldR-oldL || b-t != oldB-oldT {
			if _, exc := v.CallVirtual(self, "onSizeChanged", "(IIII)V", vm.IntVal(r-l), vm.IntVal(b-t), vm.IntVal(oldR-oldL), vm.IntVal(oldB-oldT)); exc != nil {
				v.Log("[layout] %s.onSizeChanged exc: %s", self.Class.Descriptor, v.FormatException(exc))
			}
		}
		if len(node.layoutListeners) > 0 {
			listeners := append([]*vm.Object(nil), node.layoutListeners...)
			for _, ll := range listeners {
				if ll != nil {
					_, _ = v.CallVirtual(ll, "onLayoutChange", "(Landroid/view/View;IIIIIIII)V",
						vm.RefVal(self), vm.IntVal(l), vm.IntVal(t), vm.IntVal(r), vm.IntVal(b),
						vm.IntVal(oldL), vm.IntVal(oldT), vm.IntVal(oldR), vm.IntVal(oldB))
				}
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "getLeft", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(intField(self, "_l")), nil
	})
	v.RegisterNative("Landroid/view/View;", "getTop", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(intField(self, "_t")), nil
	})
	v.RegisterNative("Landroid/view/View;", "getRight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r := intField(self, "_r"); r != 0 {
			return vm.IntVal(r), nil
		}
		if w := intField(self, "_mw") & 0x00ffffff; w > 0 || intField(self, "_measured") != 0 {
			return vm.IntVal(intField(self, "_l") + w), nil
		}
		return vm.IntVal(e.SurfaceWidth), nil
	})
	v.RegisterNative("Landroid/view/View;", "getBottom", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if b := intField(self, "_b"); b != 0 {
			return vm.IntVal(b), nil
		}
		if h := intField(self, "_mh") & 0x00ffffff; h > 0 || intField(self, "_measured") != 0 {
			return vm.IntVal(intField(self, "_t") + h), nil
		}
		return vm.IntVal(e.SurfaceHeight), nil
	})
	v.RegisterNative("Landroid/view/View;", "getWidth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, l := intField(self, "_r"), intField(self, "_l"); r > l {
			return vm.IntVal(r - l), nil
		}
		if w := intField(self, "_mw") & 0x00ffffff; w > 0 || intField(self, "_measured") != 0 {
			return vm.IntVal(w), nil
		}
		return vm.IntVal(e.SurfaceWidth), nil
	})
	v.RegisterNative("Landroid/view/View;", "getHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if b, t := intField(self, "_b"), intField(self, "_t"); b > t {
			return vm.IntVal(b - t), nil
		}
		if h := intField(self, "_mh") & 0x00ffffff; h > 0 || intField(self, "_measured") != 0 {
			return vm.IntVal(h), nil
		}
		return vm.IntVal(e.SurfaceHeight), nil
	})
	v.RegisterNative("Landroid/view/View;", "offsetLeftAndRight", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		off := args[0].Int()
		self.SetField("_l", vm.IntVal(intField(self, "_l")+off))
		self.SetField("_r", vm.IntVal(intField(self, "_r")+off))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "offsetTopAndBottom", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		off := args[0].Int()
		self.SetField("_t", vm.IntVal(intField(self, "_t")+off))
		self.SetField("_b", vm.IntVal(intField(self, "_b")+off))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "requestLayout", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.requestViewLayout(e.getViewNode(self))
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "forceLayout", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		n := e.getViewNode(self)
		n.layoutRequested = true
		n.invalidateMeasureCache()
		e.NeedLayout = true
		return vm.NullVal(), nil
	})

	// --- ViewGroup measurement helpers ---
	v.RegisterNative("Landroid/view/ViewGroup;", "getChildMeasureSpec", "(III)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(childMeasureSpec(args[0].Int(), args[1].Int(), args[2].Int())), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "getChildMeasureSpec", "(IIII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(childMeasureSpec(args[0].Int(), args[1].Int(), args[3].Int())), nil
	})

	measureChildFull := func(v *vm.VM, self, child *vm.Object, pWSpec, wUsed, pHSpec, hUsed int32) {
		if child == nil {
			return
		}
		lp := child.GetField("_lp").Ref
		var lpW, lpH int32 = -1, -1
		if lp != nil {
			lpW = lp.GetField("width").Int()
			lpH = lp.GetField("height").Int()
		}
		var mh, mv int32
		if lp != nil {
			mh = lp.GetField("leftMargin").Int() + lp.GetField("rightMargin").Int()
			mv = lp.GetField("topMargin").Int() + lp.GetField("bottomMargin").Int()
		}
		padH := intField(self, "_padL") + intField(self, "_padR")
		padV := intField(self, "_padT") + intField(self, "_padB")
		cwSpec := childMeasureSpec(pWSpec, padH+wUsed+mh, lpW)
		chSpec := childMeasureSpec(pHSpec, padV+hUsed+mv, lpH)
		_, _ = v.CallVirtual(child, "measure", "(II)V", vm.IntVal(cwSpec), vm.IntVal(chSpec))
	}
	v.RegisterNative("Landroid/view/ViewGroup;", "measureChildWithMargins", "(Landroid/view/View;IIII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		measureChildFull(v, self, args[0].Ref, args[1].Int(), args[2].Int(), args[3].Int(), args[4].Int())
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "measureChild", "(Landroid/view/View;II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		measureChildFull(v, self, args[0].Ref, args[1].Int(), 0, args[2].Int(), 0)
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "addViewInLayout", "(Landroid/view/View;ILandroid/view/ViewGroup$LayoutParams;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		addChildNode(e, self, args[0].Ref, int(args[1].Int()), args[2].Ref)
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "addViewInLayout", "(Landroid/view/View;ILandroid/view/ViewGroup$LayoutParams;Z)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		addChildNode(e, self, args[0].Ref, int(args[1].Int()), args[2].Ref)
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "addViewInLayout", "(Landroid/view/View;Landroid/view/ViewGroup$LayoutParams;)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		addChildNode(e, self, args[0].Ref, -1, args[1].Ref)
		return vm.BoolVal(true), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "removeViewInLayout", "(Landroid/view/View;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			removeChildNode(e, self, args[0].Ref)
		}
		return vm.NullVal(), nil
	})
	// Decode overloads by signature. Index zero and a zero width are both
	// valid integers and cannot be distinguished by inspecting the values.
	const group = "Landroid/view/ViewGroup;"
	const indexed = "(Landroid/view/View;ILandroid/view/ViewGroup$LayoutParams;)V"
	for _, sig := range []string{"(Landroid/view/View;)V", "(Landroid/view/View;I)V", "(Landroid/view/View;II)V", "(Landroid/view/View;Landroid/view/ViewGroup$LayoutParams;)V", indexed} {
		v.RegisterNative(group, "addView", sig, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			child := args[0].Ref
			if child == nil {
				return vm.NullVal(), nil
			}
			idx := -1
			lp := child.GetField("_lp").Ref
			switch sig {
			case "(Landroid/view/View;I)V":
				idx = int(args[1].Int())
			case "(Landroid/view/View;II)V":
				lp = e.layoutParamsForGroup(e.getViewNode(self))
				lp.SetField("width", args[1])
				lp.SetField("height", args[2])
			case "(Landroid/view/View;Landroid/view/ViewGroup$LayoutParams;)V":
				lp = args[1].Ref
			case indexed:
				idx = int(args[1].Int())
				lp = args[2].Ref
			}
			addChildNode(e, self, child, idx, lp)
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(group, "attachViewToParent", indexed, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.insertChild(self, args[0].Ref, int(args[1].Int()), args[2].Ref)
		if args[0].Ref != nil {
			e.getViewNode(args[0].Ref).invalidateMeasureCache()
		}
		e.getViewNode(self).invalidateMeasureCache()
		return vm.NullVal(), nil
	})
	for _, sig := range []string{"(I)V", "(Landroid/view/View;)V"} {
		v.RegisterNative(group, "detachViewFromParent", sig, func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			p := e.getViewNode(self)
			if sig == "(I)V" {
				p.detach(int(args[0].Int()), 1)
			} else if args[0].Ref != nil {
				p.detachChild(e.getViewNode(args[0].Ref))
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(group, "detachViewsFromParent", "(II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.getViewNode(self).detach(int(args[0].Int()), int(args[1].Int()))
		return vm.NullVal(), nil
	})
	v.RegisterNative(group, "detachAllViewsFromParent", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		p := e.getViewNode(self)
		p.detach(0, len(p.Children))
		return vm.NullVal(), nil
	})
	v.RegisterNative(group, "removeDetachedView", "(Landroid/view/View;Z)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			child := e.getViewNode(args[0].Ref)
			e.getViewNode(self).detachChild(child)
			if child.Parent == nil {
				e.setViewWindow(child, false)
			}
		}
		return vm.NullVal(), nil
	})
	e.registerGravity()
	e.registerRelativeLayout()
	e.registerViewWindow()
	e.registerPropertyAnimator()

	// Improved View.getLayoutParams: resolve parent LayoutParams class through the
	// whole superclass chain so subclasses like SkinViewPager still yield ViewPager$LayoutParams.
	v.RegisterNative("Landroid/view/View;", "getLayoutParams", "()Landroid/view/ViewGroup$LayoutParams;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		lp := self.GetField("_lp").Ref
		if lp == nil {
			lp = e.generateLayoutParamsForParent(self)
			if lp == nil {
				lp = v.NewObject("Landroid/view/ViewGroup$LayoutParams;")
				lp.SetField("width", vm.IntVal(-1))
				lp.SetField("height", vm.IntVal(-1))
			}
			self.SetField("_lp", vm.RefVal(lp))
		}
		return vm.RefVal(lp), nil
	})
}

// generateLayoutParamsForParent asks the parent ViewGroup for the correct
// LayoutParams subclass (ViewPager$LayoutParams, ConstraintLayout$LayoutParams,
// etc.), falling back to a superclass-derived class then FrameLayout$LayoutParams.
func (e *Env) generateLayoutParamsForParent(self *vm.Object) *vm.Object {
	return e.layoutParamsForGroup(e.getViewNode(self).Parent)
}

func (e *Env) layoutParamsForGroup(p *ViewNode) *vm.Object {
	v := e.VM
	if p == nil || p.Obj == nil || p.Obj.Class == nil {
		lp := v.NewObject("Landroid/widget/FrameLayout$LayoutParams;")
		lp.SetField("width", vm.IntVal(-1))
		lp.SetField("height", vm.IntVal(-1))
		return lp
	}
	// Try parent.generateLayoutParams(LayoutParams) (DEX virtual or native).
	base := v.NewObject("Landroid/view/ViewGroup$LayoutParams;")
	base.SetField("width", vm.IntVal(-1))
	base.SetField("height", vm.IntVal(-1))
	if m := v.LookupVirtual(p.Obj.Class, "generateLayoutParams", "(Landroid/view/ViewGroup$LayoutParams;)Landroid/view/ViewGroup$LayoutParams;"); m != nil && m.Code != nil {
		if res, exc := v.ExecMethod(m, p.Obj, []vm.Val{vm.RefVal(base)}); exc == nil && res.Ref != nil {
			return res.Ref
		}
	}
	// Try parent.generateDefaultLayoutParams().
	if m := v.LookupVirtual(p.Obj.Class, "generateDefaultLayoutParams", "()Landroid/view/ViewGroup$LayoutParams;"); m != nil && m.Code != nil {
		if res, exc := v.ExecMethod(m, p.Obj, nil); exc == nil && res.Ref != nil {
			return res.Ref
		}
	}
	// Fallback: derive $LayoutParams from the parent's class chain.
	lpCls := "Landroid/widget/FrameLayout$LayoutParams;"
	for cur := p.Obj.Class; cur != nil; cur = cur.Super {
		if cur.Descriptor == "" || cur.Descriptor == "Ljava/lang/Object;" {
			break
		}
		cand := strings.TrimSuffix(cur.Descriptor, ";") + "$LayoutParams;"
		if v.IsAssignableFrom(v.ResolveClass(cand), v.ResolveClass("Landroid/view/ViewGroup$LayoutParams;")) {
			lpCls = cand
			break
		}
	}
	if lpCls == "Landroid/widget/FrameLayout$LayoutParams;" {
		switch {
		case strings.Contains(p.Tag, "ConstraintLayout"):
			lpCls = "Landroidx/constraintlayout/widget/ConstraintLayout$LayoutParams;"
		case strings.Contains(p.Tag, "CoordinatorLayout"):
			lpCls = "Landroidx/coordinatorlayout/widget/CoordinatorLayout$LayoutParams;"
		case p.Tag == "LinearLayout":
			lpCls = "Landroid/widget/LinearLayout$LayoutParams;"
		case p.Tag == "RelativeLayout":
			lpCls = "Landroid/widget/RelativeLayout$LayoutParams;"
		}
	}
	lp := v.NewObject(lpCls)
	lp.SetField("width", vm.IntVal(-1))
	lp.SetField("height", vm.IntVal(-1))
	return lp
}

func (n *ViewNode) invalidateMeasureCache() {
	for cur := n; cur != nil; cur = cur.Parent {
		cur.measuredPass = 0
		cur.forceLayoutEpoch++
	}
}

func (e *Env) requestViewLayout(n *ViewNode) {
	n.layoutRequested = true
	n.invalidateMeasureCache()
	if n == e.RootView {
		e.NeedLayout = true
		return
	}
	// A detached child still needs measuring when it is attached. Only a
	// request that reaches the active root schedules a host layout pass.
	if p := n.Parent; p != nil && !p.layoutRequested && p.Obj != nil {
		if _, ex := e.VM.CallVirtual(p.Obj, "requestLayout", "()V"); ex != nil {
			e.VM.Log("[layout] requestLayout: %s", e.VM.FormatException(ex))
		}
	}
}

func (e *Env) resolveLayoutParams(child *ViewNode) {
	lp := child.Obj.GetField("_lp").Ref
	if lp == nil {
		return
	}
	if lp.Class.IsHost {
		if child.layoutDirection() != lp.GetField("_direction").Int() {
			resolveMargins(lp, child.layoutDirection())
		}
		return
	}
	if m := e.VM.LookupVirtual(lp.Class, "resolveLayoutDirection", "(I)V"); m != nil && m.Code != nil {
		direction, _ := e.VM.CallVirtual(child.Obj, "getLayoutDirection", "()I")
		if _, ex := e.VM.ExecMethod(m, lp, []vm.Val{direction}); ex != nil {
			e.VM.Log("[layout] resolveLayoutDirection: %s", e.VM.FormatException(ex))
		}
	}
}

func (e *Env) childChanged(p, ch *ViewNode, added bool) {
	p.invalidateMeasureCache()
	ch.invalidateMeasureCache()
	if p.Obj == nil || ch.Obj == nil {
		return
	}
	method := "onViewRemoved"
	if added {
		ch.layoutRequested = true
		if ch.direction == 0 && p.layoutDirection() != 0 {
			e.updateDirection(ch)
		} else {
			e.resolveLayoutParams(ch)
		}
		method = "onViewAdded"
	}
	if p.Obj.Class.IsHost {
		return
	}
	if m := e.VM.LookupVirtual(p.Obj.Class, method, "(Landroid/view/View;)V"); m != nil && m.Code != nil {
		if _, ex := e.VM.ExecMethod(m, p.Obj, []vm.Val{vm.RefVal(ch.Obj)}); ex != nil {
			e.VM.Log("[layout] %s: %s", method, e.VM.FormatException(ex))
		}
	}
}

func addChildNode(e *Env, self, child *vm.Object, idx int, lp *vm.Object) {
	if e.insertChild(self, child, idx, lp) {
		parent := e.getViewNode(self)
		e.childChanged(parent, e.getViewNode(child), true)
		if !e.LayoutBusy && !parent.guestScrolling {
			e.NeedLayout = true
		}
	}
}

func (e *Env) insertChild(self, child *vm.Object, idx int, lp *vm.Object) bool {
	if child == nil || self == child {
		return false
	}
	e.trackFlutterView(self)
	e.trackFlutterView(child)
	if lp != nil {
		child.SetField("_lp", vm.RefVal(lp))
	}
	p, ch := e.getViewNode(self), e.getViewNode(child)
	if ch.Parent == p {
		return false
	}
	if len(ch.Children) != 0 {
		for ancestor := p; ancestor != nil; ancestor = ancestor.Parent {
			if ancestor == ch {
				return false
			}
		}
	}
	if ch.Parent != nil {
		ch.Parent.detachChild(ch)
	}
	if idx < 0 || idx > len(p.Children) {
		idx = len(p.Children)
	}
	p.Children = append(p.Children, nil)
	copy(p.Children[idx+1:], p.Children[idx:])
	p.Children[idx] = ch
	ch.Parent = p
	e.adoptChildFocus(ch)
	e.assignGuestRowToken(ch)
	if p.attached {
		e.setViewWindow(ch, true)
	}
	return true
}

func (p *ViewNode) detach(start, count int) {
	if start < 0 || count <= 0 || count > len(p.Children)-start {
		return
	}
	for _, c := range p.Children[start : start+count] {
		if p.focusedChild == c {
			if focus := c.keyboardFocus(); focus != nil {
				focus.clearKeyboardFocus()
			}
		}
		c.Parent = nil
		c.recycledRowToken = 0
	}
	copy(p.Children[start:], p.Children[start+count:])
	end := len(p.Children) - count
	clear(p.Children[end:])
	p.Children = p.Children[:end]
	p.invalidateMeasureCache()
}

func (p *ViewNode) detachChild(ch *ViewNode) bool {
	for i, c := range p.Children {
		if c == ch {
			p.detach(i, 1)
			return true
		}
	}
	return false
}

func removeChildNode(e *Env, self, child *vm.Object) {
	parent, node := e.getViewNode(self), e.getViewNode(child)
	if parent.detachChild(node) {
		e.setViewWindow(node, false)
		e.childChanged(parent, node, false)
		if !e.LayoutBusy && !parent.guestScrolling {
			e.NeedLayout = true
		}
	}
}

// getFieldNamed reads a field from a host or DEX object, trying both the bare
// field name (host classes) and the DEX-declared "Lclass;.name" key.
func getFieldNamed(o *vm.Object, name string) vm.Val {
	if o == nil {
		return vm.Val{}
	}
	if v := o.GetField(name); v.I != 0 || v.Ref != nil {
		return v
	}
	for cur := o.Class; cur != nil; cur = cur.Super {
		if cur.IsHost {
			continue
		}
		if v := o.GetField(cur.Descriptor + "." + name); v.I != 0 || v.Ref != nil {
			return v
		}
	}
	return vm.Val{}
}

// PumpSurfaceCallbacks delivers pending SurfaceHolder.surfaceChanged() and
// TextureView.onSurfaceTextureSizeChanged() callbacks once the owning render
// surface is attached and available. This is driven from the frame loop
// (rather than a short-lived poll) because native renderers such as Flutter
// attach to the surface well after construction.
func (e *Env) PumpSurfaceCallbacks() {
	if e == nil || e.VM == nil {
		return
	}
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	e.pumpSurfaceHoldersLocked()
	e.pumpTextureListenersLocked()
	e.pumpFlutterViewportsLocked()
	e.surfacePending.Store(len(e.pendingSurfaces)+len(e.TextureListeners)+len(e.FlutterViews) > 0)
}

type surfaceListener struct {
	holder, callback *vm.Object
	removed          bool
}

func (e *Env) pumpSurfaceHoldersLocked() {
	list := e.pendingSurfaces
	e.pendingSurfaces = nil
	remain := list[:0]
	for _, listener := range list {
		if listener.removed {
			continue
		}
		h := listener.holder
		owner := h.GetField("_owner").Ref
		if owner != nil && isSubclassDesc(owner.Class, "Lio/flutter/embedding/android/FlutterSurfaceView;") &&
			(!getFieldNamed(owner, "isAttachedToFlutterRenderer").Bool() || !getFieldNamed(owner, "isSurfaceAvailableForRendering").Bool()) {
			remain = append(remain, listener)
			continue
		}
		if _, ex := e.VM.CallVirtual(listener.callback, "surfaceChanged", "(Landroid/view/SurfaceHolder;III)V", vm.RefVal(h), vm.IntVal(0), vm.IntVal(e.SurfaceWidth), vm.IntVal(e.SurfaceHeight)); ex != nil {
			e.VM.Log("[surface] surfaceChanged exc: %s", e.VM.FormatException(ex))
		}
	}
	clear(list[len(remain):])
	e.pendingSurfaces = append(remain, e.pendingSurfaces...)
}

// pumpTextureListenersLocked drives TextureView.onSurfaceTextureAvailable and
// onSurfaceTextureSizeChanged (e.g. FlutterTextureView) once the view is
// attached and the surface texture is available.
func (e *Env) pumpTextureListenersLocked() {
	if len(e.TextureListeners) == 0 {
		return
	}
	seen := make(map[uint32]bool, len(e.TextureListeners))
	list := e.TextureListeners
	e.TextureListeners = nil
	remain := list[:0]
	for _, tv := range list {
		if tv == nil || seen[tv.ID] {
			continue
		}
		seen[tv.ID] = true
		l := tv.GetField("_stListener").Ref
		st := tv.GetField("_surfaceTexture").Ref
		if l == nil || st == nil {
			continue
		}
		if !tv.GetField("_stAvailSent").Bool() {
			tv.SetField("_stAvailSent", vm.BoolVal(true))
			if _, exc := e.VM.CallVirtual(l, "onSurfaceTextureAvailable", "(Landroid/graphics/SurfaceTexture;II)V",
				vm.RefVal(st), vm.IntVal(e.SurfaceWidth), vm.IntVal(e.SurfaceHeight)); exc != nil {
				e.VM.Log("[texture] onSurfaceTextureAvailable exc: %s", e.VM.FormatException(exc))
			}
		}
		if tv.GetField("_stListener").Ref != l {
			continue
		}
		attached := getFieldNamed(tv, "isAttachedToFlutterRenderer").Bool()
		avail := getFieldNamed(tv, "isSurfaceAvailableForRendering").Bool()
		if tv.Class != nil && !isSubclassDesc(tv.Class, "Lio/flutter/embedding/android/FlutterTextureView;") {
			attached, avail = true, true
		}
		if attached && avail && !tv.GetField("_stSizeSent").Bool() {
			tv.SetField("_stSizeSent", vm.BoolVal(true))
			if _, exc := e.VM.CallVirtual(l, "onSurfaceTextureSizeChanged", "(Landroid/graphics/SurfaceTexture;II)V",
				vm.RefVal(st), vm.IntVal(e.SurfaceWidth), vm.IntVal(e.SurfaceHeight)); exc != nil {
				e.VM.Log("[texture] onSurfaceTextureSizeChanged exc: %s", e.VM.FormatException(exc))
			}
		}
		if !tv.GetField("_stAvailSent").Bool() || !tv.GetField("_stSizeSent").Bool() {
			remain = append(remain, tv)
		}
	}
	clear(list[len(remain):])
	e.TextureListeners = append(remain, e.TextureListeners...)
}

// trackFlutterView remembers FlutterView instances even when their container
// is not attached under RootView, so their viewport metrics can be driven.
func (e *Env) trackFlutterView(o *vm.Object) {
	if e == nil || o == nil || o.Class == nil {
		return
	}
	if !isSubclassDesc(o.Class, "Lio/flutter/embedding/android/FlutterView;") {
		return
	}
	for _, ex := range e.FlutterViews {
		if ex == o {
			return
		}
	}
	e.FlutterViews = append(e.FlutterViews, o)
	e.surfacePending.Store(true)
}

// pumpFlutterViewportsLocked invokes FlutterView.onSizeChanged(0,0,w,h) once
// attached, which populates viewportMetrics and triggers nativeSetViewportMetrics.
func (e *Env) pumpFlutterViewportsLocked() {
	if len(e.FlutterViews) == 0 {
		return
	}
	list := e.FlutterViews
	e.FlutterViews = nil
	remain := list[:0]
	for _, fv := range list {
		if fv == nil {
			continue
		}
		if e.FlutterViewWidth[fv.ID] {
			continue
		}
		engine := getFieldNamed(fv, "flutterEngine").Ref
		if engine == nil {
			remain = append(remain, fv)
			continue
		}
		e.FlutterViewWidth[fv.ID] = true
		if _, exc := e.VM.CallVirtual(fv, "onSizeChanged", "(IIII)V",
			vm.IntVal(e.SurfaceWidth), vm.IntVal(e.SurfaceHeight), vm.IntVal(0), vm.IntVal(0)); exc != nil {
			e.VM.Log("[flutter] onSizeChanged exc: %s", e.VM.FormatException(exc))
		}
	}
	clear(list[len(remain):])
	e.FlutterViews = append(remain, e.FlutterViews...)
}

// LayoutIfNeeded runs a measure+layout pass over the view hierarchy when
// requested (or on first frame). It is safe to call from any goroutine; the
// VM GIL is acquired reentrantly.
func (e *Env) LayoutIfNeeded() {
	if e == nil || e.VM == nil {
		return
	}
	// An empty surface queue needs no reentrant VM lock or goroutine lookup.
	if e.surfacePending.Load() {
		e.PumpSurfaceCallbacks()
	}
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	if !e.NeedLayout && e.DidInitialLayout && e.attachedRoot == e.RootView {
		return
	}
	if e.LayoutBusy || e.VM == nil {
		return
	}
	e.LayoutBusy = true
	defer func() { e.LayoutBusy = false }()
	if e.attachedRoot != e.RootView {
		e.setViewWindow(e.attachedRoot, false)
		e.attachedRoot = e.RootView
		e.setViewWindow(e.attachedRoot, true)
	}
	if e.RootView == nil {
		return
	}
	e.NeedLayout = false
	e.DidInitialLayout = true
	e.measurePass++
	w := e.SurfaceWidth
	h := e.SurfaceHeight
	if w <= 0 {
		w = 760
	}
	if h <= 0 {
		h = 1448
	}
	if f := e.beginWindowFrame(); f != nil {
		start := time.Now()
		defer func() { f.layout += time.Since(start); f.laidOut = true }()
	}
	e.layoutNode(e.RootView, 0, 0, w, h, 0)
}

func (e *Env) layoutNode(n *ViewNode, x, y, w, h int32, depth int) {
	if n == nil || n.Obj == nil || depth > 48 || n.Visibility == 8 {
		return
	}
	w, h = max(0, w), max(0, h)
	v := e.VM
	wSpec := (w & 0x3FFFFFFF) | 0x40000000
	hSpec := (h & 0x3FFFFFFF) | 0x40000000
	if _, exc := v.CallVirtual(n.Obj, "measure", "(II)V", vm.IntVal(wSpec), vm.IntVal(hSpec)); exc != nil {
		v.Log("[layout] %s.measure exc: %s", n.Tag, v.FormatException(exc))
	}
	mw := n.Obj.GetField("_mw").Int() & 0xffffff
	mh := n.Obj.GetField("_mh").Int() & 0xffffff
	if mw <= 0 {
		mw = w
	}
	if mh <= 0 {
		mh = h
	}
	if _, exc := v.CallVirtual(n.Obj, "layout", "(IIII)V", vm.IntVal(x), vm.IntVal(y), vm.IntVal(x+mw), vm.IntVal(y+mh)); exc != nil {
		v.Log("[layout] %s.layout exc: %s", n.Tag, v.FormatException(exc))
	}
}

func (e *Env) layoutHostChildren(n *ViewNode, mw, mh int32, depth int) {
	if n.verticalScroll {
		e.layoutVerticalScrollView(n, mw, mh, depth)
		return
	}
	if len(n.Children) == 0 {
		return
	}
	vertical := n.Orientation == "vertical"
	linear := vertical || n.Orientation == "horizontal"
	pad := insets(n.Obj, paddingKeys)
	contentW, contentH := max(0, mw-pad[0]-pad[2]), max(0, mh-pad[1]-pad[3])
	if n.Tag == "RelativeLayout" && e.layoutRelative(n, contentW, contentH, pad, depth) {
		return
	}
	extent := contentW
	if vertical {
		extent = contentH
	}
	var total float64
	var fixed int32
	// Cache the first pass on the child so text shaping is not repeated
	// when distributing the remaining space among weighted siblings.
	for _, ch := range n.Children {
		if ch == nil || ch.Obj == nil || ch.Visibility == 8 {
			continue
		}
		ch.measureBox(contentW, contentH, vertical, linear)
		if linear && ch.box.share > 0 && ch.Weight == 0 && ch.Obj != nil && ch.Obj.Class != nil {
			if lp := ch.Obj.GetField("_lp").Ref; lp != nil {
				lpW, lpH := lp.GetField("width").Int(), lp.GetField("height").Int()
				mainDim := lpW
				if vertical {
					mainDim = lpH
				}
				if mainDim == -2 {
					if m := e.VM.LookupVirtual(ch.Obj.Class, "onMeasure", "(II)V"); m != nil && m.Code != nil {
						marg := insets(lp, marginKeys)
						cws := childMeasureSpec((contentW&measureSizeMask)|measureExactly, marg[0]+marg[2], lpW)
						chs := childMeasureSpec((contentH&measureSizeMask)|measureExactly, marg[1]+marg[3], lpH)
						_, _ = e.VM.CallVirtual(ch.Obj, "measure", "(II)V", vm.IntVal(cws), vm.IntVal(chs))
						mMain := ch.Obj.GetField("_mw").Int() & 0xffffff
						if vertical {
							mMain = ch.Obj.GetField("_mh").Int() & 0xffffff
						}
						if mMain > 0 {
							ch.box.main = mMain
							ch.box.share = 0
						}
					}
				}
			}
		}
		if vertical && ch.box.main == 0 && ch.Weight == 0 && n.hasVerticalScrollParent() {
			lp := ch.Obj.GetField("_lp").Ref
			if lp != nil && lp.GetField("height").Int() == -2 {
				ch.box.main = e.intrinsicViewHeight(ch, max(1, ch.box.cross), 0)
				ch.box.share = 0
			}
		}
		if linear {
			fixed += ch.box.main + ch.box.before + ch.box.after
			total += ch.box.share
		}
	}
	var cursor, distributed int32
	var used float64
	for _, ch := range n.Children {
		if ch == nil || ch.Obj == nil || ch.Visibility == 8 {
			continue
		}
		b := ch.box
		if total > 0 {
			used += b.share
			end := int32(float64(extent-fixed) * (used / total))
			b.main = max(0, b.main+end-distributed)
			distributed = end
		}
		x, y, width, height := cursor+b.before, b.offset, b.main, b.cross
		if vertical {
			x, y, width, height = y, x, height, width
		}
		e.layoutNode(ch, pad[0]+x, pad[1]+y, width, height, depth+1)
		if linear {
			cursor += b.before + b.main + b.after
		}
	}
}
