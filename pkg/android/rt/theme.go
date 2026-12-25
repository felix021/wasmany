package rt

import (
	"fmt"
	"maps"
	"slices"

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

func (e *Env) activityThemeForObject(obj *vm.Object) (uint32, bool) {
	if obj == nil || obj.Class == nil {
		return 0, false
	}
	isAct := e.VM.IsAssignableFrom(obj.Class, e.VM.ResolveClass("Landroid/app/Activity;"))
	for cur := obj.Class; cur != nil; cur = cur.Super {
		if id, ok := e.activityThemes[cur.Descriptor]; ok && id != 0 {
			return id, true
		}
	}
	return 0, isAct
}

func contextResourcesChain(ctx *vm.Object) *vm.Object {
	cur := ctx
	for range 16 {
		if cur == nil {
			return nil
		}
		if res := cur.GetField("_resources").Ref; res != nil {
			return res
		}
		if res := cur.GetField("_displayResources").Ref; res != nil {
			return res
		}
		next := cur.GetField("mBase").Ref
		if next == nil || next == cur {
			break
		}
		cur = next
	}
	return nil
}

func (e *Env) contextTheme(ctx *vm.Object) *vm.Object {
	return e.contextThemeDepth(ctx, 0)
}

func (e *Env) contextThemeDepth(ctx *vm.Object, depth int) *vm.Object {
	if depth > 16 {
		return nil
	}
	if ctx == nil {
		ctx = e.TopAct
		if ctx == nil {
			ctx = e.AppObj
		}
		if ctx == nil {
			return nil
		}
	}
	if ctx.Class != nil && ctx.Class.Descriptor == "Landroid/content/res/Resources$Theme;" {
		return ctx
	}
	if t := ctx.GetField("_theme").Ref; t != nil {
		return t
	}
	resID := uint32(ctx.GetField("mThemeResource").Int())
	actThemeID, isActivity := e.activityThemeForObject(ctx)
	base := ctx.GetField("mBase").Ref
	if base == ctx {
		base = nil
	}
	// Plain ContextWrapper without its own theme resource, override resources, or Activity identity delegates to mBase.
	if resID == 0 && !isActivity && base != nil && ctx.GetField("_resources").Ref == nil {
		return e.contextThemeDepth(base, depth+1)
	}
	res := contextResourcesChain(ctx)
	night := e.resourcesDark(res)
	values := themeValues{}
	if base != nil {
		if bt := e.contextThemeDepth(base, depth+1); bt != nil {
			maps.Copy(values, themeOf(bt))
		} else {
			e.applyStyle(values, e.applicationTheme, true, night)
		}
	} else {
		e.applyStyle(values, e.applicationTheme, true, night)
	}
	if isActivity && actThemeID != 0 {
		e.applyStyle(values, actThemeID, true, night)
	}
	if resID != 0 {
		e.applyStyle(values, resID, true, night)
	}
	t := e.VM.NewObjectWithData("Landroid/content/res/Resources$Theme;", values)
	t.SetField("_resources", vm.RefVal(res))
	ctx.SetField("_theme", vm.RefVal(t))
	return t
}

func themeOf(obj *vm.Object) themeValues {
	if obj == nil {
		return nil
	}
	t, _ := obj.Data.(themeValues)
	if t == nil {
		t = themeValues{}
		obj.Data = t
	}
	return t
}

func (e *Env) attrNameForID(attrID uint32) string {
	if nm := dex.AndroidAttrName(attrID); nm != "" {
		return nm
	}
	if e.ResTable != nil {
		if ent, ok := e.ResTable.ByID[attrID]; ok && ent.Name != "" && ent.Name != "(name removed)" {
			return ent.Name
		}
	}
	return fmt.Sprintf("@0x%08x", attrID)
}

func resolveThemeAttrChain(th themeValues, dt uint8, data uint32, raw string) (uint8, uint32, string) {
	if len(th) == 0 {
		return dt, data, raw
	}
	for range 12 {
		if dt != 2 {
			break
		}
		it, ok := th[data]
		if !ok || it.DataType == 0 {
			break
		}
		dt = it.DataType
		data = it.Data
		if it.DataType == 3 {
			raw = it.StrVal
		} else {
			raw = ""
		}
	}
	return dt, data, raw
}

// expandStyledAttrs merges attributes from style="@style/..." (or style="?attr/...")
// and resolves ?attr/... (DataType == 2) references against ctx's active theme.
func (e *Env) expandStyledAttrs(ctx *vm.Object, raw map[string]dex.XMLAttr) map[string]dex.XMLAttr {
	if len(raw) == 0 || e.ResTable == nil {
		return raw
	}
	tObj := e.contextTheme(ctx)
	th := themeOf(tObj)
	night := e.displayDark()
	if tObj != nil {
		night = e.resourcesDark(tObj.GetField("_resources").Ref)
	}

	styleAttr, hasStyle := raw["style"]
	needsThemeResolve := false
	if !hasStyle {
		for _, a := range raw {
			if a.DataType == 2 {
				needsThemeResolve = true
				break
			}
		}
		if !needsThemeResolve {
			return raw
		}
	}

	out := make(map[string]dex.XMLAttr, len(raw)+16)
	presentIDs := make(map[uint32]bool, len(raw))
	for k, a := range raw {
		if a.DataType == 2 && k != "style" {
			a.DataType, a.Data, a.RawValue = resolveThemeAttrChain(th, a.DataType, a.Data, a.RawValue)
		}
		out[k] = a
		if a.ResID != 0 {
			presentIDs[a.ResID] = true
		}
	}

	if hasStyle && styleAttr.Data != 0 {
		sDT, sID, _ := resolveThemeAttrChain(th, styleAttr.DataType, styleAttr.Data, styleAttr.RawValue)
		if (sDT == 1 || sDT == 0) && sID != 0 {
			vals := themeValues{}
			e.applyStyle(vals, sID, true, night)
			attrIDs := make([]uint32, 0, len(vals))
			for attrID := range vals {
				attrIDs = append(attrIDs, attrID)
			}
			slices.Sort(attrIDs)
			for _, attrID := range attrIDs {
				if presentIDs[attrID] {
					continue
				}
				item := vals[attrID]
				name := e.attrNameForID(attrID)
				mapKey := name
				if ex, exists := out[mapKey]; exists {
					if ex.ResID == 0 || ex.ResID == attrID {
						continue
					}
					mapKey = fmt.Sprintf("%s@0x%08x", name, attrID)
				}
				dt, d, rv := resolveThemeAttrChain(th, item.DataType, item.Data, item.StrVal)
				out[mapKey] = dex.XMLAttr{
					Name:     name,
					ResID:    attrID,
					RawValue: rv,
					DataType: dt,
					Data:     d,
				}
				presentIDs[attrID] = true
			}
		}
	}
	return out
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
		self.SetField("mThemeResource", args[0])
		if t := self.GetField("_theme").Ref; t != nil {
			e.applyStyle(themeOf(t), uint32(args[0].Int()), true, e.resourcesDark(t.GetField("_resources").Ref))
		} else {
			_ = e.contextTheme(self)
		}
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
