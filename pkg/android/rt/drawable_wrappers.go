package rt

import "github.com/felix021/wasmany/pkg/android/vm"

type drawableInset struct {
	pixels   [4]int32
	fraction [4]float32
}

func setDrawableChildBounds(v *vm.VM, child, bounds *vm.Object, inset [4]int32) (vm.Val, *vm.Object) {
	if child == nil {
		return vm.NullVal(), nil
	}
	return v.CallVirtual(child, "setBounds", "(IIII)V",
		vm.IntVal(bounds.GetField("left").Int()+inset[0]),
		vm.IntVal(bounds.GetField("top").Int()+inset[1]),
		vm.IntVal(bounds.GetField("right").Int()-inset[2]),
		vm.IntVal(bounds.GetField("bottom").Int()-inset[3]))
}

func (e *Env) registerDrawableWrappers() {
	v := e.VM
	const wrapper = "Landroid/graphics/drawable/DrawableWrapper;"
	const inset = "Landroid/graphics/drawable/InsetDrawable;"
	const ripple = "Landroid/graphics/drawable/RippleDrawable;"
	v.RegisterHostClass(wrapper, drawableDesc)
	v.RegisterHostClass(inset, wrapper)
	setChild := func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if old := s.GetField("_wrappedDrawable").Ref; old != nil && old.GetField("_drawableParent").Ref == s {
			setDrawableParent(old, nil)
		}
		s.SetField("_wrappedDrawable", a[0])
		setDrawableParent(a[0].Ref, s)
		if bounds := s.GetField("_bounds").Ref; bounds != nil {
			return v.CallVirtual(s, "onBoundsChange", "(Landroid/graphics/Rect;)V", vm.RefVal(bounds))
		}
		return vm.NullVal(), nil
	}
	v.RegisterNative(wrapper, "<init>", "("+drawableDesc+")V", setChild)
	v.RegisterNative(wrapper, "setDrawable", "("+drawableDesc+")V", setChild)
	v.RegisterNative(wrapper, "getDrawable", "()"+drawableDesc, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return s.GetField("_wrappedDrawable"), nil
	})
	v.RegisterNative(wrapper, "onStateChange", "([I)Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if child := s.GetField("_wrappedDrawable").Ref; child != nil {
			return v.CallVirtual(child, "setState", "([I)Z", a[0])
		}
		return vm.BoolVal(false), nil
	})
	v.RegisterNative(ripple, "isStateful", "()Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(true), nil
	})
	v.RegisterNative(wrapper, "draw", "(Landroid/graphics/Canvas;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if child := s.GetField("_wrappedDrawable").Ref; child != nil {
			return v.CallVirtual(child, "draw", "(Landroid/graphics/Canvas;)V", a[0])
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(wrapper, "onBoundsChange", "(Landroid/graphics/Rect;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return setDrawableChildBounds(v, s.GetField("_wrappedDrawable").Ref, a[0].Ref, [4]int32{})
	})
	for _, args := range []string{"I", "IIII", "F", "FFFF"} {
		v.RegisterNative(inset, "<init>", "("+drawableDesc+args+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			var offset drawableInset
			for i := range offset.pixels {
				n := a[1]
				if len(a) == 5 {
					n = a[i+1]
				}
				if args[0] == 'I' {
					offset.pixels[i] = n.Int()
				} else {
					offset.fraction[i] = n.Float()
				}
			}
			s.Data = offset
			return setChild(v, s, a)
		})
	}
	v.RegisterNative(inset, "onBoundsChange", "(Landroid/graphics/Rect;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		offset, _ := s.Data.(drawableInset)
		bounds := a[0].Ref
		w := bounds.GetField("right").Int() - bounds.GetField("left").Int()
		h := bounds.GetField("bottom").Int() - bounds.GetField("top").Int()
		pixels := offset.pixels
		for i, n := range [4]int32{w, h, w, h} {
			pixels[i] += int32(float32(n) * offset.fraction[i])
		}
		return setDrawableChildBounds(v, s.GetField("_wrappedDrawable").Ref, bounds, pixels)
	})
	v.RegisterNative(ripple, "<init>", "(Landroid/content/res/ColorStateList;"+drawableDesc+drawableDesc+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "ripple color is required")
		}
		s.SetField("_rippleColor", a[0])
		layers := make([]drawableLayer, 0, 2)
		if a[1].Ref != nil {
			layers = append(layers, drawableLayer{id: -1, obj: a[1].Ref})
			setDrawableParent(a[1].Ref, s)
		}
		if a[2].Ref != nil {
			layers = append(layers, drawableLayer{id: rippleMaskID, obj: a[2].Ref})
			setDrawableParent(a[2].Ref, s)
		}
		s.Data = layers
		return vm.NullVal(), nil
	})
	v.RegisterNative(ripple, "setColor", "(Landroid/content/res/ColorStateList;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "ripple color is required")
		}
		s.SetField("_rippleColor", a[0])
		return vm.NullVal(), nil
	})
}
