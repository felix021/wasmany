package rt

import (
	"slices"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func (e *Env) registerDrawableState() {
	v := e.VM
	const view = "Landroid/view/View;"
	const colorList = "Landroid/content/res/ColorStateList;"
	v.RegisterNative(view, "getDrawableState", "()[I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(s, "onCreateDrawableState", "(I)[I", vm.IntVal(0))
	})
	v.RegisterNative(view, "onCreateDrawableState", "(I)[I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		var states [6]int64
		n := e.getViewNode(s)
		var count int
		for _, state := range [...]struct {
			active bool
			id     int64
		}{
			{n.attached && !e.backgrounded, 16842909}, // state_window_focused
			{n.Enabled, 16842910},                     // state_enabled
			{s.GetField("_selected").Bool(), 16842913},
			{s.GetField("_pressed").Bool(), 16842919},
			{s.GetField("_activated").Bool(), 16843518},
			{s.GetField("_hovered").Bool(), 16843623},
		} {
			if state.active {
				states[count] = state.id
				count++
			}
		}
		extra := int(a[0].Int())
		if extra < 0 || extra > 4096 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "extra drawable states")
		}
		arr := v.NewArray("[I", count+extra)
		copy(arr.Ints(), states[:count])
		return vm.RefVal(arr), nil
	})
	v.RegisterNative(view, "mergeDrawableStates", "([I[I)[I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil || a[1].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "drawable states")
		}
		base, additional := a[0].Ref.Ints(), a[1].Ref.Ints()
		end := len(base)
		for end > 0 && base[end-1] == 0 {
			end--
		}
		if len(additional) > len(base)-end {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", "drawable states")
		}
		copy(base[end:], additional)
		return a[0], nil
	})
	v.RegisterNative(view, "refreshDrawableState", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return v.CallVirtual(s, "drawableStateChanged", "()V")
	})
	v.RegisterNative(view, "drawableStateChanged", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		bg := s.GetField("_background").Ref
		if bg == nil {
			return vm.NullVal(), nil
		}
		state, ex := v.CallVirtual(s, "getDrawableState", "()[I")
		if ex != nil {
			return vm.NullVal(), ex
		}
		_, ex = v.CallVirtual(bg, "setState", "([I)Z", state)
		return vm.NullVal(), ex
	})
	for _, state := range [...]struct{ suffix, field string }{
		{"Selected", "_selected"}, {"Pressed", "_pressed"}, {"Activated", "_activated"}, {"Hovered", "_hovered"},
	} {
		v.RegisterNative(view, "is"+state.suffix, "()Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			return vm.BoolVal(s.GetField(state.field).Bool()), nil
		})
		v.RegisterNative(view, "set"+state.suffix, "(Z)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if s.GetField(state.field).Bool() != a[0].Bool() {
				s.SetField(state.field, a[0])
				return v.CallVirtual(s, "refreshDrawableState", "()V")
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(view, "getBackgroundTintList", "()"+colorList, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return s.GetField("_backgroundTint"), nil
	})
	v.RegisterNative(view, "setBackgroundTintList", "("+colorList+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.SetField("_backgroundTint", a[0])
		if bg := s.GetField("_background").Ref; bg != nil {
			return v.CallVirtual(bg, "setTintList", "("+colorList+")V", a[0])
		}
		return vm.NullVal(), nil
	})
	const textView = "Landroid/widget/TextView;"
	v.RegisterNative(textView, "setCompoundDrawablePadding", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if s.GetField("_compoundDrawablePadding").Int() != a[0].Int() {
			s.SetField("_compoundDrawablePadding", a[0])
			e.requestViewLayout(e.getViewNode(s))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(textView, "getCompoundDrawablePadding", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return s.GetField("_compoundDrawablePadding"), nil
	})

	v.RegisterNative(drawableDesc, "invalidateSelf", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		for drawable, depth := s, 0; drawable != nil && depth < 32; drawable, depth = drawable.GetField("_drawableParent").Ref, depth+1 {
			if owner := drawable.GetField("_backgroundOwner").Ref; owner != nil {
				e.updateViewBackgroundTint(owner)
				break
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(drawableDesc, "isStateful", "()Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	v.RegisterNative(drawableDesc, "onStateChange", "([I)Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(false), nil
	})
	empty := v.NewArray("[I", 0)
	v.RegisterNative(drawableDesc, "getState", "()[I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if state := s.GetField("_drawableState").Ref; state != nil {
			return vm.RefVal(state), nil
		}
		return vm.RefVal(empty), nil
	})
	v.RegisterNative(drawableDesc, "setState", "([I)Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		state := a[0].Ref
		if state == nil {
			state = empty
		}
		old := s.GetField("_drawableState").Ref
		if old == state || old != nil && slices.Equal(old.Ints(), state.Ints()) || old == nil && len(state.Ints()) == 0 {
			return vm.BoolVal(false), nil
		}
		s.SetField("_drawableState", vm.RefVal(state))
		return v.CallVirtual(s, "onStateChange", "([I)Z", vm.RefVal(state))
	})
}
