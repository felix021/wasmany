package rt

import "github.com/felix021/wasmany/pkg/android/vm"

const (
	measureSizeMask = int32(0x3fffffff)
	measureExactly  = int32(0x40000000)
	measureAtMost   = int32(-0x80000000)
)

func childMeasureSpec(spec, padding, dimension int32) int32 {
	if dimension >= 0 {
		return (dimension & measureSizeMask) | measureExactly
	}
	mode := spec & ^measureSizeMask
	if mode == 0 {
		return 0
	}
	size := max(0, (spec&measureSizeMask)-padding)
	if dimension == -1 && mode == measureExactly {
		return size | measureExactly
	}
	return size | measureAtMost
}

// AndroidX asks row roots to measure themselves before allocating any child
// frames. Measure LinearLayout's children when an axis needs a natural size.
func (e *Env) registerLinearLayoutMeasure() {
	e.VM.RegisterNative("Landroid/widget/LinearLayout;", "onMeasure", "(II)V",
		func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			ws, hs := args[0].Int(), args[1].Int()
			w, h := ws&measureSizeMask, hs&measureSizeMask
			if ws&^measureSizeMask != measureExactly || hs&^measureSizeMask != measureExactly {
				var ex *vm.Object
				w, h, ex = e.measureLinearLayout(e.getViewNode(self), ws, hs)
				if ex != nil {
					return vm.NullVal(), ex
				}
			}
			self.SetField("_mw", vm.IntVal(w))
			self.SetField("_mh", vm.IntVal(h))
			return vm.NullVal(), nil
		})
}

func (e *Env) measureLinearLayout(n *ViewNode, ws, hs int32) (int32, int32, *vm.Object) {
	vertical := n.Orientation == "vertical"
	pad := insets(n.Obj, paddingKeys)
	var width, height int32
	for _, child := range n.Children {
		if child == nil || child.Obj == nil || child.Visibility == 8 {
			continue
		}
		lp := child.Obj.GetField("_lp").Ref
		cw, ch := int32(-2), int32(-2)
		if lp != nil {
			cw, ch = lp.GetField("width").Int(), lp.GetField("height").Int()
			if child.Weight > 0 || lp.GetField("weight").Float() > 0 {
				if vertical && ch == 0 && hs&^measureSizeMask != measureExactly {
					ch = -2
				}
				if !vertical && cw == 0 && ws&^measureSizeMask != measureExactly {
					cw = -2
				}
			}
		}
		margin := insets(lp, marginKeys)
		childW := childMeasureSpec(ws, pad[0]+pad[2]+margin[0]+margin[2], cw)
		childH := childMeasureSpec(hs, pad[1]+pad[3]+margin[1]+margin[3], ch)
		if _, ex := e.VM.CallVirtual(child.Obj, "measure", "(II)V", vm.IntVal(childW), vm.IntVal(childH)); ex != nil {
			return 0, 0, ex
		}
		mw := (child.Obj.GetField("_mw").Int() & 0xffffff) + margin[0] + margin[2]
		mh := (child.Obj.GetField("_mh").Int() & 0xffffff) + margin[1] + margin[3]
		if vertical {
			width, height = max(width, mw), addScrollOffset(height, mh)
		} else {
			width, height = addScrollOffset(width, mw), max(height, mh)
		}
	}
	return resolveMeasuredSize(addScrollOffset(width, pad[0]+pad[2]), ws),
		resolveMeasuredSize(addScrollOffset(height, pad[1]+pad[3]), hs), nil
}

func resolveMeasuredSize(want, spec int32) int32 {
	want = min(max(0, want), measureSizeMask)
	limit := spec & measureSizeMask
	switch spec & ^measureSizeMask {
	case measureExactly:
		return limit
	case measureAtMost:
		return min(want, limit)
	default:
		return want
	}
}
