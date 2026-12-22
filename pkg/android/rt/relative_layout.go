package rt

import "github.com/felix021/wasmany/pkg/android/vm"

const (
	leftOf            = 0
	rightOf           = 1
	above             = 2
	below             = 3
	alignBaseline     = 4
	alignLeft         = 5
	alignTop          = 6
	alignRight        = 7
	alignBottom       = 8
	alignParentLeft   = 9
	alignParentTop    = 10
	alignParentRight  = 11
	alignParentBottom = 12
	centerInParent    = 13
	centerHorizontal  = 14
	centerVertical    = 15
	startOf           = 16
	endOf             = 17
	alignStart        = 18
	alignEnd          = 19
	alignParentStart  = 20
	alignParentEnd    = 21
	relativeRuleCount = 22
)

var relativeRules = map[string]int{
	"layout_toLeftOf":          leftOf,
	"layout_toRightOf":         rightOf,
	"layout_above":             above,
	"layout_below":             below,
	"layout_alignBaseline":     alignBaseline,
	"layout_alignLeft":         alignLeft,
	"layout_alignTop":          alignTop,
	"layout_alignRight":        alignRight,
	"layout_alignBottom":       alignBottom,
	"layout_alignParentLeft":   alignParentLeft,
	"layout_alignParentTop":    alignParentTop,
	"layout_alignParentRight":  alignParentRight,
	"layout_alignParentBottom": alignParentBottom,
	"layout_centerInParent":    centerInParent,
	"layout_centerHorizontal":  centerHorizontal,
	"layout_centerVertical":    centerVertical,
	"layout_toStartOf":         startOf,
	"layout_toEndOf":           endOf,
	"layout_alignStart":        alignStart,
	"layout_alignEnd":          alignEnd,
	"layout_alignParentStart":  alignParentStart,
	"layout_alignParentEnd":    alignParentEnd,
}

var relativeVerbNames = func() [relativeRuleCount]string {
	var out [relativeRuleCount]string
	for name, verb := range relativeRules {
		if verb >= 0 && verb < relativeRuleCount {
			out[verb] = name
		}
	}
	return out
}()

func (e *Env) registerRelativeLayout() {
	const cls = "Landroid/widget/RelativeLayout$LayoutParams;"
	for _, sig := range []string{"(I)V", "(II)V"} {
		e.VM.RegisterNative(cls, "addRule", sig, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			verb := int(a[0].Int())
			if verb >= 0 && verb < relativeRuleCount {
				val := vm.IntVal(-1)
				if len(a) > 1 {
					val = a[1]
				}
				self.SetField(relativeVerbNames[verb], val)
			}
			return vm.NullVal(), nil
		})
	}
	e.VM.RegisterNative(cls, "removeRule", "(I)V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		verb := int(a[0].Int())
		if verb >= 0 && verb < relativeRuleCount {
			self.SetField(relativeVerbNames[verb], vm.IntVal(0))
		}
		return vm.NullVal(), nil
	})
	e.VM.RegisterNative(cls, "getRule", "(I)I", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		verb := int(a[0].Int())
		if verb >= 0 && verb < relativeRuleCount {
			return self.GetField(relativeVerbNames[verb]), nil
		}
		return vm.IntVal(0), nil
	})
	e.VM.RegisterNative(cls, "getRules", "()[I", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		arr := v.NewArray("[I", relativeRuleCount)
		ints := arr.Ints()
		for verb, name := range relativeVerbNames {
			ints[verb] = int64(self.GetField(name).Int())
		}
		return vm.RefVal(arr), nil
	})
	e.VM.RegisterNative("Landroid/view/View;", "getBaseline", "()I", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		node := e.getViewNode(self)
		h := self.GetField("_b").Int() - self.GetField("_t").Int()
		if h <= 0 {
			h = self.GetField("_mh").Int() & 0xffffff
		}
		return vm.IntVal(node.estimatedBaseline(h)), nil
	})
}

func (n *ViewNode) estimatedBaseline(height int32) int32 {
	if n == nil {
		return -1
	}
	if n.Text == "" && n.Hint == "" && n.Tag != "TextView" && n.Tag != "Button" && n.Tag != "EditText" {
		return -1
	}
	padT := n.Obj.GetField("_padT").Int()
	sz := n.TextSizeSp
	if sz <= 0 {
		sz = 14
	}
	px := sz * displayDensity
	// Line height is 1.25 * px; font ascent sits ~1.0 * px below top padding.
	ascent := pixelSize(px)
	if height > 0 && padT+ascent > height {
		return max(0, height-pixelSize(px*0.25))
	}
	return padT + ascent
}

func pickRelativeID(primary, fallback int32) uint32 {
	if primary != 0 {
		return uint32(primary)
	}
	return uint32(fallback)
}

// Resolve horizontal and vertical dependencies in two separate passes before
// laying out children. Anchors may appear later than their dependents in XML,
// and cycles on one edge are broken cleanly rather than aborting the container.
func (e *Env) layoutRelative(n *ViewNode, w, h int32, pad [4]int32, depth int) bool {
	var active bool
	dir := n.layoutDirection()
	rtl := dir == 1
	for _, ch := range n.Children {
		if ch.Visibility == 8 {
			continue
		}
		lp := ch.Obj.GetField("_lp").Ref
		if lp != nil {
			resolveMargins(lp, dir)
			for name := range relativeRules {
				if lp.GetField(name).Int() != 0 {
					active = true
					break
				}
			}
		}
		if active {
			break
		}
	}
	if !active {
		return false
	}

	ids := make(map[uint32]*ViewNode, len(n.Children))
	for _, ch := range n.Children {
		if ch.Visibility != 8 && ch.ResID != 0 {
			ids[ch.ResID] = ch
		}
	}

	type rect struct{ x, y, w, h int32 }
	placed := make(map[*ViewNode]*rect, len(n.Children))
	for _, ch := range n.Children {
		if ch.Visibility != 8 {
			placed[ch] = &rect{}
		}
	}

	// Pass 1: Horizontal placement (LTR & RTL).
	hState := make(map[*ViewNode]int, len(n.Children))
	var placeH func(*ViewNode) bool
	placeH = func(ch *ViewNode) bool {
		if ch == nil || ch.Visibility == 8 {
			return false
		}
		switch hState[ch] {
		case 1:
			// Break cycle edge without failing container layout.
			return false
		case 2:
			return true
		}
		hState[ch] = 1

		lp := ch.Obj.GetField("_lp").Ref
		m := insets(lp, marginKeys)
		left, right := pad[0]+m[0], pad[0]+w-m[2]
		hasLeft, hasRight := false, false
		centerH := false

		if lp != nil {
			var toLeftID, toRightID, aLeftID, aRightID uint32
			var pLeft, pRight bool
			if rtl {
				toLeftID = pickRelativeID(lp.GetField("layout_toEndOf").Int(), lp.GetField("layout_toLeftOf").Int())
				toRightID = pickRelativeID(lp.GetField("layout_toStartOf").Int(), lp.GetField("layout_toRightOf").Int())
				aLeftID = pickRelativeID(lp.GetField("layout_alignEnd").Int(), lp.GetField("layout_alignLeft").Int())
				aRightID = pickRelativeID(lp.GetField("layout_alignStart").Int(), lp.GetField("layout_alignRight").Int())
				pLeft = lp.GetField("layout_alignParentEnd").Int() != 0 || (lp.GetField("layout_alignParentStart").Int() == 0 && lp.GetField("layout_alignParentLeft").Int() != 0)
				pRight = lp.GetField("layout_alignParentStart").Int() != 0 || (lp.GetField("layout_alignParentEnd").Int() == 0 && lp.GetField("layout_alignParentRight").Int() != 0)
			} else {
				toLeftID = pickRelativeID(lp.GetField("layout_toStartOf").Int(), lp.GetField("layout_toLeftOf").Int())
				toRightID = pickRelativeID(lp.GetField("layout_toEndOf").Int(), lp.GetField("layout_toRightOf").Int())
				aLeftID = pickRelativeID(lp.GetField("layout_alignStart").Int(), lp.GetField("layout_alignLeft").Int())
				aRightID = pickRelativeID(lp.GetField("layout_alignEnd").Int(), lp.GetField("layout_alignRight").Int())
				pLeft = lp.GetField("layout_alignParentStart").Int() != 0 || lp.GetField("layout_alignParentLeft").Int() != 0
				pRight = lp.GetField("layout_alignParentEnd").Int() != 0 || lp.GetField("layout_alignParentRight").Int() != 0
			}
			centerH = lp.GetField("layout_centerHorizontal").Int() != 0 || lp.GetField("layout_centerInParent").Int() != 0

			if pLeft {
				left = pad[0] + m[0]
				hasLeft = true
			}
			if pRight {
				right = pad[0] + w - m[2]
				hasRight = true
			}
			if a := ids[aLeftID]; a != nil && a != ch && placeH(a) {
				left = placed[a].x + m[0]
				hasLeft = true
			}
			if a := ids[aRightID]; a != nil && a != ch && placeH(a) {
				right = placed[a].x + placed[a].w - m[2]
				hasRight = true
			}
			if a := ids[toRightID]; a != nil && a != ch && placeH(a) {
				am := insets(a.Obj.GetField("_lp").Ref, marginKeys)
				left = placed[a].x + placed[a].w + am[2] + m[0]
				hasLeft = true
			}
			if a := ids[toLeftID]; a != nil && a != ch && placeH(a) {
				am := insets(a.Obj.GetField("_lp").Ref, marginKeys)
				right = placed[a].x - am[0] - m[2]
				hasRight = true
			}
		}

		availW := max(0, right-left)
		ch.measureBox(availW, h, false, false)
		width := ch.box.main
		if lp != nil {
			reqW := lp.GetField("width").Int()
			switch {
			case reqW >= 0:
				width = reqW
			case hasLeft && hasRight:
				width = availW
			case reqW == -1:
				width = availW
			case reqW == -2:
				if width > availW {
					width = availW
				}
			}
		}
		x := left
		if hasRight && !hasLeft {
			x = right - width
		} else if !hasLeft && !hasRight {
			if centerH {
				x = pad[0] + (w-width)/2 + (m[0]-m[2])/2
			} else if rtl {
				x = pad[0] + w - m[2] - width
			}
		} else if hasLeft && hasRight && lp != nil && lp.GetField("width").Int() >= 0 && centerH {
			x = (left + right - width) / 2
		}

		r := placed[ch]
		r.x, r.w = x, max(0, width)
		hState[ch] = 2
		return true
	}

	for _, ch := range n.Children {
		if ch.Visibility != 8 {
			placeH(ch)
		}
	}

	// Pass 2: Vertical & baseline placement using resolved horizontal widths.
	vState := make(map[*ViewNode]int, len(n.Children))
	var placeV func(*ViewNode) bool
	placeV = func(ch *ViewNode) bool {
		if ch == nil || ch.Visibility == 8 {
			return false
		}
		switch vState[ch] {
		case 1:
			return false
		case 2:
			return true
		}
		vState[ch] = 1

		r := placed[ch]
		lp := ch.Obj.GetField("_lp").Ref
		m := insets(lp, marginKeys)
		top, bottom := pad[1]+m[1], pad[1]+h-m[3]
		hasTop, hasBottom := false, false
		centerV := false
		var baselineAnchor *ViewNode

		if lp != nil {
			hasTop = lp.GetField("layout_alignParentTop").Int() != 0
			hasBottom = lp.GetField("layout_alignParentBottom").Int() != 0
			centerV = lp.GetField("layout_centerVertical").Int() != 0 || lp.GetField("layout_centerInParent").Int() != 0

			if a := ids[uint32(lp.GetField("layout_alignTop").Int())]; a != nil && a != ch && placeV(a) {
				top = placed[a].y + m[1]
				hasTop = true
			}
			if a := ids[uint32(lp.GetField("layout_alignBottom").Int())]; a != nil && a != ch && placeV(a) {
				bottom = placed[a].y + placed[a].h - m[3]
				hasBottom = true
			}
			if a := ids[uint32(lp.GetField("layout_above").Int())]; a != nil && a != ch && placeV(a) {
				am := insets(a.Obj.GetField("_lp").Ref, marginKeys)
				bottom = placed[a].y - m[3] - am[1]
				hasBottom = true
			}
			if a := ids[uint32(lp.GetField("layout_below").Int())]; a != nil && a != ch && placeV(a) {
				am := insets(a.Obj.GetField("_lp").Ref, marginKeys)
				top = placed[a].y + placed[a].h + m[1] + am[3]
				hasTop = true
			}
			if a := ids[uint32(lp.GetField("layout_alignBaseline").Int())]; a != nil && a != ch && placeV(a) {
				baselineAnchor = a
			}
		}

		availH := max(0, bottom-top)
		width := r.w
		height := availH
		if lp != nil {
			requested := lp.GetField("height").Int()
			switch {
			case requested >= 0:
				height = requested
			case hasTop && hasBottom:
				height = availH
			case requested == -2:
				_, ex := e.VM.CallVirtual(ch.Obj, "measure", "(II)V", vm.IntVal(0x40000000|width), vm.IntVal(-0x80000000|availH))
				if ex == nil {
					measured := ch.Obj.GetField("_mh").Int() & 0xffffff
					if (measured == availH || measured == 0) && len(ch.Children) > 0 {
						if desired := ch.contentHeight(width, 0); desired > 0 {
							measured = desired
						}
					} else if measured == 0 && (ch.Text != "" || ch.Hint != "") {
						_, th := ch.textExtent(width)
						p := insets(ch.Obj, paddingKeys)
						measured = th + p[1] + p[3]
					}
					height = min(availH, measured)
				}
			}
		}

		y := top
		if baselineAnchor != nil {
			ar := placed[baselineAnchor]
			ab := baselineAnchor.estimatedBaseline(ar.h)
			cb := ch.estimatedBaseline(height)
			if ab < 0 {
				ab = ar.h
			}
			if cb < 0 {
				cb = height
			}
			y = ar.y + ab - cb
		} else if hasBottom && !hasTop {
			y = bottom - height
		} else if !hasBottom && !hasTop && centerV {
			y = (top + bottom - height) / 2
		}

		r.y, r.h = y, max(0, height)
		e.layoutNode(ch, r.x, r.y, r.w, r.h, depth+1)
		vState[ch] = 2
		return true
	}

	for _, ch := range n.Children {
		if ch.Visibility != 8 {
			placeV(ch)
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
