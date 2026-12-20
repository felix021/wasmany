package rt

import "github.com/felix021/wasmany/pkg/android/vm"

const (
	above             = 2
	below             = 3
	alignParentTop    = 10
	alignParentBottom = 12
	centerVertical    = 15
)

var verticalRules = map[string]int{"layout_above": above, "layout_below": below, "layout_alignParentTop": alignParentTop, "layout_alignParentBottom": alignParentBottom, "layout_centerVertical": centerVertical}

func (e *Env) registerRelativeLayout() {
	const cls = "Landroid/widget/RelativeLayout$LayoutParams;"
	for _, sig := range []string{"(I)V", "(II)V"} {
		e.VM.RegisterNative(cls, "addRule", sig, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			val := vm.IntVal(-1)
			if len(a) > 1 {
				val = a[1]
			}
			for name, verb := range verticalRules {
				if verb == int(a[0].Int()) {
					self.SetField(name, val)
					break
				}
			}
			return vm.NullVal(), nil
		})
	}
}

// Resolve vertical dependencies before measuring match-parent siblings.
// Anchors may occur later than their dependents in the XML.
func (e *Env) layoutRelative(n *ViewNode, w, h int32, pad [4]int32, depth int) bool {
	var active bool
	for _, ch := range n.Children {
		if ch.Visibility == 8 {
			continue
		}
		lp := ch.Obj.GetField("_lp").Ref
		for name := range verticalRules {
			if lp != nil && lp.GetField(name).Int() != 0 {
				active = true
				break
			}
		}
		if active {
			break
		}
	}
	if !active {
		return false
	}
	ids := make(map[uint32]*ViewNode)
	for _, ch := range n.Children {
		if ch.Visibility != 8 && ch.ResID != 0 {
			ids[ch.ResID] = ch
		}
	}
	state := map[*ViewNode]int{}
	var place func(*ViewNode) bool
	place = func(ch *ViewNode) bool {
		if ch == nil || ch.Visibility == 8 {
			return true
		}
		if state[ch] != 0 {
			return state[ch] == 2
		}
		state[ch] = 1
		lp := ch.Obj.GetField("_lp").Ref
		m := insets(lp, marginKeys)
		top, bottom := pad[1]+m[1], pad[1]+h-m[3]
		start, end := false, false
		if lp != nil {
			start = lp.GetField("layout_alignParentTop").Bool()
			end = lp.GetField("layout_alignParentBottom").Bool()
			if a := ids[uint32(lp.GetField("layout_above").Int())]; a != nil {
				if !place(a) {
					return false
				}
				bottom = a.Obj.GetField("_t").Int() - m[3] - insets(a.Obj.GetField("_lp").Ref, marginKeys)[1]
				end = true
			}
			if a := ids[uint32(lp.GetField("layout_below").Int())]; a != nil {
				if !place(a) {
					return false
				}
				top = a.Obj.GetField("_b").Int() + m[1] + insets(a.Obj.GetField("_lp").Ref, marginKeys)[3]
				start = true
			}
		}
		ch.measureBox(w, h, false, false)
		width, height := ch.box.main, max(0, bottom-top)
		y := top
		if lp != nil {
			requested := lp.GetField("height").Int()
			if requested >= 0 {
				height = requested
			}
			if requested == -2 {
				_, ex := e.VM.CallVirtual(ch.Obj, "measure", "(II)V", vm.IntVal(0x40000000|width), vm.IntVal(-0x80000000|height))
				if ex != nil {
					return false
				}
				measured := ch.Obj.GetField("_mh").Int() & 0xffffff
				if measured == height && len(ch.Children) > 0 {
					if desired := ch.contentHeight(width, 0); desired > 0 {
						measured = desired
					}
				}
				height = min(height, measured)
			}
			if end && !start {
				y = bottom - height
			} else if !end && !start && lp.GetField("layout_centerVertical").Bool() {
				y = (top + bottom - height) / 2
			}
		}
		e.layoutNode(ch, pad[0]+m[0], y, width, height, depth+1)
		state[ch] = 2
		return true
	}
	for _, ch := range n.Children {
		if !place(ch) {
			return false
		}
	}
	n.customLayout = true
	return true
}

// MATCH_PARENT inside a wrapping group contributes its content minimum.
// Summing every descendant would overestimate rows whose children overlap.
func (n *ViewNode) contentHeight(width int32, depth int) int32 {
	if depth > 48 || n.Visibility == 8 {
		return 0
	}
	if len(n.Children) == 0 && (n.Text != "" || n.Hint != "") {
		_, h := n.textExtent(width)
		return h
	}
	pad := insets(n.Obj, paddingKeys)
	var h int32
	for _, child := range n.Children {
		if child.Visibility == 8 {
			continue
		}
		lp := child.Obj.GetField("_lp").Ref
		m := insets(lp, marginKeys)
		size := int32(-1)
		if lp != nil {
			size = lp.GetField("height").Int()
		}
		if size < 0 {
			size = child.contentHeight(max(0, width-pad[0]-pad[2]-m[0]-m[2]), depth+1)
		}
		size += m[1] + m[3]
		if n.Orientation == "vertical" {
			h += size
		} else {
			h = max(h, size)
		}
	}
	return h + pad[1] + pad[3]
}
