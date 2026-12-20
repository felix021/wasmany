package rt

import (
	"strings"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

func (e *Env) resourceXML(name string) *dex.XMLNode {
	if e.layoutXML == nil {
		e.layoutXML = make(map[string]*dex.XMLNode)
		e.inflating = make(map[string]bool)
	}
	if root, ok := e.layoutXML[name]; ok {
		return root
	}
	root, err := dex.ParseAXML(e.APKFiles[name])
	if err != nil {
		return nil
	}
	e.layoutXML[name] = root
	return root
}

const drawableDesc = "Landroid/graphics/drawable/Drawable;"

const rippleMaskID = 0x0102002e // android.R.id.mask

type drawableLayer struct {
	id    int32
	obj   *vm.Object
	inset [4]int32
}

func layersOf(o *vm.Object) []drawableLayer { ls, _ := o.Data.([]drawableLayer); return ls }

var drawableClasses = map[string]string{
	"vector": "VectorDrawable", "animated-vector": "AnimatedVectorDrawable", "shape": "GradientDrawable",
	"layer-list": "LayerDrawable", "selector": "StateListDrawable", "ripple": "RippleDrawable", "bitmap": "BitmapDrawable",
	"inset": "InsetDrawable", "animation-list": "AnimationDrawable", "color": "ColorDrawable",
}

// Share parsed XML only. Drawables have independent bounds and layer state.
// Limit both depth and total expansion for cyclic or branching references.
func (e *Env) resourceDrawable(id uint32) *vm.Object {
	if id == 0 {
		return nil
	}
	budget := 1024
	var build func(uint32, *dex.XMLNode, int) *vm.Object
	build = func(id uint32, node *dex.XMLNode, depth int) *vm.Object {
		if depth >= 32 || budget == 0 {
			return nil
		}
		budget--
		cls := "ColorDrawable"
		var color int32
		if id != 0 && e.ResTable != nil {
			ent, _ := e.displayResource(id)
			switch ent.DataType {
			case 1:
				return build(ent.Data, nil, depth+1)
			case 3:
				if strings.HasSuffix(ent.StrVal, ".xml") {
					node = e.resourceXML(ent.StrVal)
				} else if ent.StrVal != "" {
					cls = "BitmapDrawable"
				}
			default:
				color = int32(ent.Data)
			}
		}
		if node != nil && drawableClasses[node.Tag] != "" {
			cls = drawableClasses[node.Tag]
		}
		o := e.VM.NewObject("Landroid/graphics/drawable/" + cls + ";")
		if id != 0 {
			o.SetField("_resId", vm.IntVal(int32(id)))
		}
		if cls == "ColorDrawable" {
			o.SetField("_color", vm.IntVal(color))
		}
		if node != nil && (cls == "LayerDrawable" || cls == "RippleDrawable") {
			var layers []drawableLayer
			for _, item := range node.Children {
				if budget == 0 {
					break
				}
				if item.Tag != "item" {
					continue
				}
				var child *dex.XMLNode
				if len(item.Children) > 0 {
					child = item.Children[0]
				}
				a := item.Attrs["drawable"]
				var ref uint32
				if a.DataType == 1 {
					ref = a.Data
				}
				d := build(ref, child, depth+1)
				if d == nil {
					continue
				}
				if a.DataType >= 28 && a.DataType <= 31 {
					d.SetField("_color", vm.IntVal(int32(a.Data)))
				}
				key := int32(-1)
				if attr, ok := item.Attrs["id"]; ok {
					key = int32(attr.Data)
				}
				layers = append(layers, drawableLayer{id: key, obj: d})
				setDrawableParent(d, o)
			}
			o.Data = layers
		}
		return o
	}
	return build(id, nil, 0)
}

func (e *Env) registerLayers() {
	v := e.VM
	const cls = "Landroid/graphics/drawable/LayerDrawable;"
	v.RegisterNative(cls, "<init>", "([Landroid/graphics/drawable/Drawable;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		var ls []drawableLayer
		for _, o := range a[0].Ref.Refs() {
			ls = append(ls, drawableLayer{id: -1, obj: o})
			setDrawableParent(o, s)
		}
		s.Data = ls
		return vm.NullVal(), nil
	})
	v.RegisterNative(cls, "addLayer", "(Landroid/graphics/drawable/Drawable;)I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		ls := layersOf(s)
		s.Data = append(ls, drawableLayer{id: -1, obj: a[0].Ref})
		setDrawableParent(a[0].Ref, s)
		return vm.IntVal(int32(len(ls))), nil
	})
	v.RegisterNative(cls, "getNumberOfLayers", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(int32(len(layersOf(s)))), nil
	})
	v.RegisterNative(cls, "getDrawable", "(I)Landroid/graphics/drawable/Drawable;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		ls := layersOf(s)
		i := int(a[0].Int())
		if i >= 0 && i < len(ls) {
			return vm.RefVal(ls[i].obj), nil
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(cls, "findDrawableByLayerId", "(I)Landroid/graphics/drawable/Drawable;", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		ls := layersOf(s)
		for i := len(ls) - 1; i >= 0; i-- {
			if ls[i].id == a[0].Int() {
				return vm.RefVal(ls[i].obj), nil
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(cls, "setId", "(II)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		ls, i := layersOf(s), int(a[0].Int())
		if i < 0 || i >= len(ls) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "layer index")
		}
		ls[i].id = a[1].Int()
		return vm.NullVal(), nil
	})
	v.RegisterNative(cls, "getId", "(I)I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		ls, i := layersOf(s), int(a[0].Int())
		if i < 0 || i >= len(ls) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "layer index")
		}
		return vm.IntVal(ls[i].id), nil
	})
	v.RegisterNative(cls, "setLayerInset", "(IIIII)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		ls, i := layersOf(s), int(a[0].Int())
		if i < 0 || i >= len(ls) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "layer index")
		}
		ls[i].inset = [4]int32{a[1].Int(), a[2].Int(), a[3].Int(), a[4].Int()}
		if bounds := s.GetField("_bounds").Ref; bounds != nil {
			return setDrawableChildBounds(v, ls[i].obj, bounds, ls[i].inset)
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(cls, "onBoundsChange", "(Landroid/graphics/Rect;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		for _, layer := range layersOf(s) {
			if _, ex := setDrawableChildBounds(v, layer.obj, a[0].Ref, layer.inset); ex != nil {
				return vm.NullVal(), ex
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(cls, "onStateChange", "([I)Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		var changed bool
		for _, layer := range layersOf(s) {
			if layer.obj == nil {
				continue
			}
			stateChanged, ex := v.CallVirtual(layer.obj, "setState", "([I)Z", a[0])
			if ex != nil {
				return vm.NullVal(), ex
			}
			changed = changed || stateChanged.Bool()
		}
		return vm.BoolVal(changed), nil
	})
	v.RegisterNative(cls, "draw", "(Landroid/graphics/Canvas;)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		for _, layer := range layersOf(s) {
			if layer.obj == nil || layer.id == rippleMaskID && s.Class.Descriptor == "Landroid/graphics/drawable/RippleDrawable;" {
				continue
			}
			if _, ex := v.CallVirtual(layer.obj, "draw", "(Landroid/graphics/Canvas;)V", a[0]); ex != nil {
				return vm.NullVal(), ex
			}
		}
		return vm.NullVal(), nil
	})
	e.registerDrawableWrappers()

}

func (e *Env) colorDrawable(color int32) *vm.Object {
	o := e.VM.NewObject("Landroid/graphics/drawable/ColorDrawable;")
	o.SetField("_color", vm.IntVal(color))
	return o
}

func setDrawableParent(child, parent *vm.Object) {
	if child != nil {
		child.SetField("_drawableParent", vm.RefVal(parent))
		child.SetField("_backgroundOwner", vm.NullVal())
	}
}

func (e *Env) setViewBackground(view, drawable *vm.Object) {
	old := view.GetField("_background").Ref
	if old != nil && old.GetField("_backgroundOwner").Ref == view {
		old.SetField("_backgroundOwner", vm.NullVal())
	}
	view.SetField("_background", vm.RefVal(drawable))
	view.SetField("_resolvedBackgroundTint", vm.NullVal())
	if drawable != nil {
		drawable.SetField("_drawableParent", vm.NullVal())
		drawable.SetField("_backgroundOwner", vm.RefVal(view))
		e.updateViewBackgroundTint(view)
	}
}

// Read a widget's own tint while its Drawable is being installed or
// invalidated. Taking a UI snapshot must not execute guest Java.
func (e *Env) updateViewBackgroundTint(view *vm.Object) {
	if view.Class.IsHost || view.GetField("_readingBackgroundTint").Bool() {
		return
	}
	v := e.VM
	getter := v.LookupVirtual(view.Class, "getBackgroundTintList", "()Landroid/content/res/ColorStateList;")
	if getter != nil && getter.Code != nil {
		view.SetField("_readingBackgroundTint", vm.BoolVal(true))
		defer view.SetField("_readingBackgroundTint", vm.BoolVal(false))
		if tint, ex := v.ExecMethod(getter, view, nil); ex == nil {
			view.SetField("_resolvedBackgroundTint", tint)
		}
	}
}

func (e *Env) viewBackgroundColor(n *ViewNode) string {
	view := n.Obj
	background := view.GetField("_background").Ref
	if background == nil {
		return n.BgColor
	}
	tint := view.GetField("_resolvedBackgroundTint").Ref
	if tint == nil {
		tint = view.GetField("_backgroundTint").Ref
	}
	if tint != nil {
		return dex.DecodeColor(uint32(tint.GetField("_color").Int()))
	}
	if n.BgColor == "" && background.Class.Descriptor == "Landroid/graphics/drawable/ColorDrawable;" {
		return dex.DecodeColor(uint32(background.GetField("_color").Int()))
	}
	return n.BgColor
}
