package rt

import (
	"maps"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

type themeValues map[uint32]dex.ResEntry

func (e *Env) resourcesDark(res *vm.Object) bool {
	if cfg := res.GetField("_configuration").Ref; cfg != nil {
		switch cfg.GetField("uiMode").Int() & 0x30 {
		case 0x10:
			return false
		case 0x20:
			return true
		}
	}
	return e.HW.IsDarkMode()
}

func (e *Env) displayDark() bool {
	return e.resourcesDark(e.TopAct.GetField("_displayResources").Ref)
}

func (e *Env) displayResource(id uint32) (dex.ResEntry, bool) {
	return e.ResTable.Lookup(id, e.displayDark())
}

func (e *Env) applyStyle(theme themeValues, id uint32, force, night bool) {
	if e.ResTable == nil || id == 0 {
		return
	}
	// Without force, fill gaps from child to parent. With force, apply
	// parents first so the child always wins.
	var chain [64]uint32
	n := 0
	for id != 0 && n < len(chain) {
		style, ok := e.ResTable.Lookup(id, night)
		if !ok || style.TypeName != "style" {
			break
		}
		chain[n] = id
		n++
		id = style.Data
	}
	if !force {
		for _, id := range chain[:n] {
			style, _ := e.ResTable.Lookup(id, night)
			for _, item := range style.Array {
				if _, ok := theme[item.ID]; !ok {
					theme[item.ID] = item
				}
			}
		}
		return
	}
	for i := n - 1; i >= 0; i-- {
		style, _ := e.ResTable.Lookup(chain[i], night)
		for _, item := range style.Array {
			theme[item.ID] = item
		}
	}
}

func (e *Env) contextTheme(ctx *vm.Object) *vm.Object {
	if t := ctx.GetField("_theme").Ref; t != nil {
		return t
	}
	res := ctx.GetField("_resources").Ref
	if res == nil {
		res = ctx.GetField("_displayResources").Ref
	}
	night := e.resourcesDark(res)
	values := themeValues{}
	e.applyStyle(values, e.applicationTheme, true, night)
	if ctx.Class != nil {
		e.applyStyle(values, e.activityThemes[ctx.Class.Descriptor], true, night)
	}
	t := e.VM.NewObjectWithData("Landroid/content/res/Resources$Theme;", values)
	t.SetField("_resources", vm.RefVal(res))
	ctx.SetField("_theme", vm.RefVal(t))
	return t
}

func themeOf(obj *vm.Object) themeValues {
	t, _ := obj.Data.(themeValues)
	if t == nil {
		t = themeValues{}
		obj.Data = t
	}
	return t
}

// Attribute chains and resource references have separate namespaces.
func (e *Env) resolveValue(theme themeValues, value dex.ResEntry, tv *vm.Object, resolveRefs, night bool) bool {
	var resource uint32
	for range 32 {
		switch value.DataType {
		case 2:
			var ok bool
			value, ok = theme[value.Data]
			if !ok {
				return false
			}
			continue
		case 1:
			resource = value.Data
			if resolveRefs && resource != 0 && e.ResTable != nil {
				if entry, ok := e.ResTable.Lookup(resource, night); ok && entry.DataType != 0 {
					value = entry
					continue
				}
			}
		}
		if tv == nil || value.DataType == 0 {
			return false
		}
		tv.SetField("type", vm.IntVal(int32(value.DataType)))
		tv.SetField("data", vm.IntVal(int32(value.Data)))
		tv.SetField("resourceId", vm.IntVal(int32(resource)))
		var str *vm.Object
		if value.DataType == 3 {
			str = e.VM.NewString(value.StrVal)
		}
		tv.SetField("string", vm.RefVal(str))
		return true
	}
	return false
}

func (e *Env) registerThemes() {
	v := e.VM
	const cls = "Landroid/content/res/Resources$Theme;"
	v.RegisterNative(cls, "setTo", "(Landroid/content/res/Resources$Theme;)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		if args[0].Ref != nil {
			self.Data = maps.Clone(themeOf(args[0].Ref))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(cls, "applyStyle", "(IZ)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		e.applyStyle(themeOf(self), uint32(args[0].Int()), args[1].Bool(), e.resourcesDark(self.GetField("_resources").Ref))
		return vm.NullVal(), nil
	})
	v.RegisterNative(cls, "resolveAttribute", "(ILandroid/util/TypedValue;Z)Z", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		t := themeOf(self)
		return vm.BoolVal(e.resolveValue(t, t[uint32(args[0].Int())], args[1].Ref, args[2].Bool(), e.resourcesDark(self.GetField("_resources").Ref))), nil
	})
	v.RegisterNative("Landroid/content/Context;", "getTheme", "()Landroid/content/res/Resources$Theme;", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(e.contextTheme(self)), nil
	})
	v.RegisterNative("Landroid/content/Context;", "setTheme", "(I)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		t := e.contextTheme(self)
		e.applyStyle(themeOf(t), uint32(args[0].Int()), true, e.resourcesDark(t.GetField("_resources").Ref))
		return vm.NullVal(), nil
	})
}

// Android calls the Activity's virtual setTheme after attaching its base
// context. AppCompat and other wrappers can select a different style here.
func (e *Env) applyActivityTheme(act *vm.Object) {
	// Resolve the wrapper once after attachBaseContext. Snapshotting must not
	// re-enter guest code or assume the launcher owns the current resources.
	if res, ex := e.VM.CallVirtual(act, "getResources", "()Landroid/content/res/Resources;"); ex == nil && res.Ref != nil {
		act.SetField("_displayResources", res)
	}
	id := e.activityThemes[act.Class.Descriptor]
	if id == 0 {
		id = e.applicationTheme
	}
	if id != 0 {
		e.activityLifecycle(act, "setTheme", "(I)V", vm.IntVal(int32(id)))
	}
}
