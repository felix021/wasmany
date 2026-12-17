package rt

import (
	"strings"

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

	makeSpec := func(size, mode int32) int32 {
		return (size & 0x3FFFFFFF) | (mode & ^int32(0x3FFFFFFF))
	}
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
		if w := intField(self, "_mw"); w > 0 {
			return vm.IntVal(w), nil
		}
		return vm.IntVal(e.SurfaceWidth), nil
	})
	v.RegisterNative("Landroid/view/View;", "getMeasuredHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if h := intField(self, "_mh"); h > 0 {
			return vm.IntVal(h), nil
		}
		return vm.IntVal(e.SurfaceHeight), nil
	})
	v.RegisterNative("Landroid/view/View;", "getMeasuredState", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return self.GetField("_mstate"), nil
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
		measureDepth++
		defer func() { measureDepth-- }()
		if _, exc := v.CallVirtual(self, "onMeasure", "(II)V", args[0], args[1]); exc != nil {
			v.Log("[layout] %s.onMeasure exc: %s", self.Class.Descriptor, v.FormatException(exc))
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
	v.RegisterNative("Landroid/view/View;", "onLayout", "(ZIIII)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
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
		changed := oldL != l || oldT != t || oldR != r || oldB != b
		if _, exc := v.CallVirtual(self, "onLayout", "(ZIIII)V", vm.BoolVal(changed), vm.IntVal(l), vm.IntVal(t), vm.IntVal(r), vm.IntVal(b)); exc != nil {
			v.Log("[layout] %s.onLayout exc: %s", self.Class.Descriptor, v.FormatException(exc))
		}
		if changed {
			if _, exc := v.CallVirtual(self, "onSizeChanged", "(IIII)V", vm.IntVal(r-l), vm.IntVal(b-t), vm.IntVal(oldR-oldL), vm.IntVal(oldB-oldT)); exc != nil {
				v.Log("[layout] %s.onSizeChanged exc: %s", self.Class.Descriptor, v.FormatException(exc))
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
		if w := intField(self, "_mw"); w > 0 {
			return vm.IntVal(intField(self, "_l") + w), nil
		}
		return vm.IntVal(e.SurfaceWidth), nil
	})
	v.RegisterNative("Landroid/view/View;", "getBottom", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if b := intField(self, "_b"); b != 0 {
			return vm.IntVal(b), nil
		}
		if h := intField(self, "_mh"); h > 0 {
			return vm.IntVal(intField(self, "_t") + h), nil
		}
		return vm.IntVal(e.SurfaceHeight), nil
	})
	v.RegisterNative("Landroid/view/View;", "getWidth", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if r, l := intField(self, "_r"), intField(self, "_l"); r > l {
			return vm.IntVal(r - l), nil
		}
		if w := intField(self, "_mw"); w > 0 {
			return vm.IntVal(w), nil
		}
		return vm.IntVal(e.SurfaceWidth), nil
	})
	v.RegisterNative("Landroid/view/View;", "getHeight", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if b, t := intField(self, "_b"), intField(self, "_t"); b > t {
			return vm.IntVal(b - t), nil
		}
		if h := intField(self, "_mh"); h > 0 {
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
		e.NeedLayout = true
		return vm.NullVal(), nil
	})
	v.RegisterNative("Landroid/view/View;", "forceLayout", "()V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.NeedLayout = true
		return vm.NullVal(), nil
	})

	// --- ViewGroup measurement helpers ---
	getChildMeasureSpec := func(spec, padding, childDimension int32) int32 {
		specMode := spec & ^int32(0x3FFFFFFF)
		specSize := spec & 0x3FFFFFFF
		size := specSize - padding
		if size < 0 {
			size = 0
		}
		if childDimension >= 0 {
			return makeSpec(childDimension, 0x40000000) // EXACTLY
		}
		if childDimension == -1 { // MATCH_PARENT
			switch specMode {
			case 0x40000000:
				return makeSpec(size, 0x40000000)
			case -0x80000000:
				return makeSpec(size, -0x80000000)
			default:
				return makeSpec(0, 0)
			}
		}
		// WRAP_CONTENT (-2)
		switch specMode {
		case 0x40000000:
			return makeSpec(size, -0x80000000)
		case -0x80000000:
			return makeSpec(size, -0x80000000)
		default:
			return makeSpec(0, 0)
		}
	}
	v.RegisterNative("Landroid/view/ViewGroup;", "getChildMeasureSpec", "(III)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(getChildMeasureSpec(args[0].Int(), args[1].Int(), args[2].Int())), nil
	})
	v.RegisterNative("Landroid/view/ViewGroup;", "getChildMeasureSpec", "(IIII)I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(getChildMeasureSpec(args[0].Int(), args[1].Int(), args[3].Int())), nil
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
		cwSpec := getChildMeasureSpec(pWSpec, padH+wUsed+mh, lpW)
		chSpec := getChildMeasureSpec(pHSpec, padV+hUsed+mv, lpH)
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
	// Re-register addView so child LayoutParams are always stored on the child View.
	v.RegisterNative("Landroid/view/ViewGroup;", "addView", "", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if len(args) == 0 || args[0].Ref == nil {
			return vm.NullVal(), nil
		}
		idx := -1
		var lp *vm.Object
		if len(args) >= 2 {
			if args[1].Ref == nil && args[1].I != 0 {
				idx = int(args[1].Int())
			} else if args[1].Ref != nil {
				lp = args[1].Ref
			}
		}
		if len(args) >= 3 && args[2].Ref != nil {
			lp = args[2].Ref
		}
		addChildNode(e, self, args[0].Ref, idx, lp)
		return vm.NullVal(), nil
	})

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
	v := e.VM
	p := e.getViewNode(self).Parent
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

func addChildNode(e *Env, self, child *vm.Object, idx int, lp *vm.Object) {
	if child == nil {
		return
	}
	e.trackFlutterView(self)
	e.trackFlutterView(child)
	if lp != nil {
		child.SetField("_lp", vm.RefVal(lp))
	}
	p := e.getViewNode(self)
	ch := e.getViewNode(child)
	if ch.Parent == p {
		for _, ex := range p.Children {
			if ex == ch {
				return
			}
		}
	}
	ch.Parent = p
	out := p.Children[:0]
	for _, ex := range p.Children {
		if ex != ch {
			out = append(out, ex)
		}
	}
	p.Children = out
	if idx >= 0 && idx < len(p.Children) {
		p.Children = append(p.Children, nil)
		copy(p.Children[idx+1:], p.Children[idx:])
		p.Children[idx] = ch
	} else {
		p.Children = append(p.Children, ch)
	}
	e.NeedLayout = true
}

func removeChildNode(e *Env, self, child *vm.Object) {
	p := e.getViewNode(self)
	ch := e.getViewNode(child)
	out := p.Children[:0]
	for _, c := range p.Children {
		if c != ch {
			out = append(out, c)
		}
	}
	p.Children = out
	ch.Parent = nil
	e.NeedLayout = true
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
}

func (e *Env) pumpSurfaceHoldersLocked() {
	list := append([]*vm.Object(nil), e.PendingSurfaces...)
	remain := e.PendingSurfaces[:0]
	for _, h := range list {
		if h == nil {
			continue
		}
		cb := h.GetField("_cb").Ref
		if cb == nil || h.GetField("_surfChangedSent").Bool() {
			continue
		}
		owner := h.GetField("_owner").Ref
		send := false
		if owner == nil {
			send = true
		} else if getFieldNamed(owner, "isAttachedToFlutterRenderer").Bool() && getFieldNamed(owner, "isSurfaceAvailableForRendering").Bool() {
			send = true
		}
		if send {
			h.SetField("_surfChangedSent", vm.BoolVal(true))
			if _, exc := e.VM.CallVirtual(cb, "surfaceChanged", "(Landroid/view/SurfaceHolder;III)V",
				vm.RefVal(h), vm.IntVal(0), vm.IntVal(e.SurfaceWidth), vm.IntVal(e.SurfaceHeight)); exc != nil {
				e.VM.Log("[surface] surfaceChanged exc: %s", e.VM.FormatException(exc))
			}
		} else {
			remain = append(remain, h)
		}
	}
	e.PendingSurfaces = remain
}

// pumpTextureListenersLocked drives TextureView.onSurfaceTextureAvailable and
// onSurfaceTextureSizeChanged (e.g. FlutterTextureView) once the view is
// attached and the surface texture is available.
func (e *Env) pumpTextureListenersLocked() {
	if len(e.TextureListeners) == 0 {
		return
	}
	seen := make(map[uint32]bool, len(e.TextureListeners))
	list := append([]*vm.Object(nil), e.TextureListeners...)
	remain := e.TextureListeners[:0]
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
	e.TextureListeners = remain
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
}

// pumpFlutterViewportsLocked invokes FlutterView.onSizeChanged(0,0,w,h) once
// attached, which populates viewportMetrics and triggers nativeSetViewportMetrics.
func (e *Env) pumpFlutterViewportsLocked() {
	if len(e.FlutterViews) == 0 {
		return
	}
	remain := e.FlutterViews[:0]
	for _, fv := range e.FlutterViews {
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
	e.FlutterViews = remain
}

// LayoutIfNeeded runs a measure+layout pass over the view hierarchy when
// requested (or on first frame). It is safe to call from any goroutine; the
// VM GIL is acquired reentrantly.
func (e *Env) LayoutIfNeeded() {
	if e == nil || e.VM == nil {
		return
	}
	e.PumpSurfaceCallbacks()
	if e.RootView == nil || (!e.NeedLayout && e.DidInitialLayout) {
		return
	}
	e.VM.LockGIL()
	defer e.VM.UnlockGIL()
	if e.LayoutBusy || e.RootView == nil || e.VM == nil {
		return
	}
	e.LayoutBusy = true
	defer func() { e.LayoutBusy = false }()
	e.NeedLayout = false
	e.DidInitialLayout = true
	w := e.SurfaceWidth
	h := e.SurfaceHeight
	if w <= 0 {
		w = 760
	}
	if h <= 0 {
		h = 1448
	}
	e.layoutNode(e.RootView, w, h, 0)
}

func (e *Env) hasDexLayout(cls *vm.Class, name string) bool {
	if cls == nil {
		return false
	}
	m := e.VM.LookupVirtual(cls, name, "(II)V")
	if name == "onLayout" {
		m = e.VM.LookupVirtual(cls, name, "(ZIIII)V")
	}
	return m != nil && m.Code != nil
}

func (e *Env) layoutNode(n *ViewNode, w, h int32, depth int) {
	if n == nil || n.Obj == nil || depth > 48 || n.Visibility == 8 {
		return
	}
	if w <= 0 {
		w = e.SurfaceWidth
	}
	if h <= 0 {
		h = e.SurfaceHeight
	}
	if w <= 0 {
		w = 760
	}
	if h <= 0 {
		h = 1448
	}
	v := e.VM
	wSpec := (w & 0x3FFFFFFF) | 0x40000000
	hSpec := (h & 0x3FFFFFFF) | 0x40000000
	if _, exc := v.CallVirtual(n.Obj, "measure", "(II)V", vm.IntVal(wSpec), vm.IntVal(hSpec)); exc != nil {
		v.Log("[layout] %s.measure exc: %s", n.Tag, v.FormatException(exc))
	}
	mw := n.Obj.GetField("_mw").Int()
	mh := n.Obj.GetField("_mh").Int()
	if mw <= 0 {
		mw = w
	}
	if mh <= 0 {
		mh = h
	}
	if _, exc := v.CallVirtual(n.Obj, "layout", "(IIII)V", vm.IntVal(0), vm.IntVal(0), vm.IntVal(mw), vm.IntVal(mh)); exc != nil {
		v.Log("[layout] %s.layout exc: %s", n.Tag, v.FormatException(exc))
	}
	if len(n.Children) == 0 {
		return
	}
	if e.hasDexLayout(n.Obj.Class, "onMeasure") || e.hasDexLayout(n.Obj.Class, "onLayout") {
		// The container's own DEX measure/layout already handled its children.
		// Still recurse lightly to give any nested host-only containers a chance
		// to run their own fallback (without re-measuring DEX children).
		for _, ch := range n.Children {
			if ch == nil || ch.Obj == nil || ch.Visibility == 8 {
				continue
			}
			if !e.hasDexLayout(ch.Obj.Class, "onMeasure") && len(ch.Children) > 0 {
				cw, chh := ch.Obj.GetField("_mw").Int(), ch.Obj.GetField("_mh").Int()
				if cw <= 0 {
					cw = mw
				}
				if chh <= 0 {
					chh = mh
				}
				e.layoutNode(ch, cw, chh, depth+1)
			}
		}
		return
	}
	// Host-only container fallback: measure and lay out children ourselves.
	cw, chh := mw, mh
	var y int32
	for _, ch := range n.Children {
		if ch == nil || ch.Obj == nil || ch.Visibility == 8 {
			continue
		}
		chW, chH := cw, chh
		if n.Orientation == "vertical" && len(n.Children) > 1 {
			chH = chh / int32(len(n.Children))
			if chH < 1 {
				chH = 1
			}
		}
		if n.Orientation == "horizontal" && len(n.Children) > 1 {
			chW = cw / int32(len(n.Children))
			if chW < 1 {
				chW = 1
			}
		}
		e.layoutNode(ch, chW, chH, depth+1)
		if len(ch.Children) > 0 {
			// children were laid out at local (0,0); shift vertically if needed
			if n.Orientation == "vertical" {
				e.VM.CallVirtual(ch.Obj, "offsetTopAndBottom", "(I)V", vm.IntVal(y))
			}
		}
		if n.Orientation == "vertical" {
			y += chH
		}
	}
}
