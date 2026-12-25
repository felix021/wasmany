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

// AndroidX asks row roots and FrameLayout subclasses (CardView, MaterialCardView,
// ScrollView, ContentFrameLayout) to measure themselves before allocating child
// frames. Measure children so natural sizes and getMeasuredWidth/Height are exact.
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

	e.VM.RegisterNative("Landroid/widget/FrameLayout;", "onMeasure", "(II)V",
		func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			ws, hs := args[0].Int(), args[1].Int()
			w, h, ex := e.measureFrameLayout(e.getViewNode(self), ws, hs)
			if ex != nil {
				return vm.NullVal(), ex
			}
			self.SetField("_mw", vm.IntVal(w))
			self.SetField("_mh", vm.IntVal(h))
			return vm.NullVal(), nil
		})

	e.VM.RegisterNative("Landroid/widget/RelativeLayout;", "onMeasure", "(II)V",
		func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
			ws, hs := args[0].Int(), args[1].Int()
			wMode, hMode := ws&^measureSizeMask, hs&^measureSizeMask
			n := e.getViewNode(self)
			dir := n.layoutDirection()
			rtl := dir == 1
			pad := insets(self, paddingKeys)

			type rlChildInfo struct {
				node   *ViewNode
				lp     *vm.Object
				cw, ch int32
				marg   [4]int32
				outerW int32
				outerH int32
			}
			children := make([]rlChildInfo, 0, len(n.Children))
			byID := make(map[uint32]int, len(n.Children))
			for _, child := range n.Children {
				if child == nil || child.Obj == nil || child.Visibility == 8 {
					continue
				}
				lp := child.Obj.GetField("_lp").Ref
				cw, ch := int32(-2), int32(-2)
				if lp != nil {
					resolveMargins(lp, dir)
					cw, ch = lp.GetField("width").Int(), lp.GetField("height").Int()
				}
				// Pass 1: inside AT_MOST/UNSPECIFIED, measure MATCH_PARENT children as WRAP_CONTENT first.
				effW, effH := cw, ch
				if effW == -1 && wMode != measureExactly {
					effW = -2
				}
				if effH == -1 && hMode != measureExactly {
					effH = -2
				}
				marg := insets(lp, marginKeys)
				cws := childMeasureSpec(ws, pad[0]+pad[2]+marg[0]+marg[2], effW)
				chs := childMeasureSpec(hs, pad[1]+pad[3]+marg[1]+marg[3], effH)
				if _, ex := v.CallVirtual(child.Obj, "measure", "(II)V", vm.IntVal(cws), vm.IntVal(chs)); ex != nil {
					return vm.NullVal(), ex
				}
				mw := (child.Obj.GetField("_mw").Int() & 0x00ffffff) + marg[0] + marg[2]
				mh := (child.Obj.GetField("_mh").Int() & 0x00ffffff) + marg[1] + marg[3]
				idx := len(children)
				children = append(children, rlChildInfo{node: child, lp: lp, cw: cw, ch: ch, marg: marg, outerW: mw, outerH: mh})
				if child.ResID != 0 {
					byID[child.ResID] = idx
				}
			}

			// Build horizontal (left->right) and vertical (top->bottom) predecessor lists for relative rules.
			hPreds := make([][]int, len(children))
			vPreds := make([][]int, len(children))
			for idx, ci := range children {
				if ci.lp == nil {
					continue
				}
				var toLeftID, toRightID uint32
				if rtl {
					toLeftID = pickRelativeID(ci.lp.GetField("layout_toEndOf").Int(), ci.lp.GetField("layout_toLeftOf").Int())
					toRightID = pickRelativeID(ci.lp.GetField("layout_toStartOf").Int(), ci.lp.GetField("layout_toRightOf").Int())
				} else {
					toLeftID = pickRelativeID(ci.lp.GetField("layout_toStartOf").Int(), ci.lp.GetField("layout_toLeftOf").Int())
					toRightID = pickRelativeID(ci.lp.GetField("layout_toEndOf").Int(), ci.lp.GetField("layout_toRightOf").Int())
				}
				if toRightID != 0 {
					if pIdx, ok := byID[toRightID]; ok && pIdx != idx {
						hPreds[idx] = append(hPreds[idx], pIdx)
					}
				}
				if toLeftID != 0 {
					if rIdx, ok := byID[toLeftID]; ok && rIdx != idx {
						hPreds[rIdx] = append(hPreds[rIdx], idx)
					}
				}
				if belowID := uint32(ci.lp.GetField("layout_below").Int()); belowID != 0 {
					if pIdx, ok := byID[belowID]; ok && pIdx != idx {
						vPreds[idx] = append(vPreds[idx], pIdx)
					}
				}
				if aboveID := uint32(ci.lp.GetField("layout_above").Int()); aboveID != 0 {
					if bIdx, ok := byID[aboveID]; ok && bIdx != idx {
						vPreds[bIdx] = append(vPreds[bIdx], idx)
					}
				}
			}

			hState := make([]uint8, len(children))
			hEnd := make([]int32, len(children))
			var calcH func(int) int32
			calcH = func(i int) int32 {
				if hState[i] == 2 {
					return hEnd[i]
				}
				if hState[i] == 1 {
					return 0
				}
				hState[i] = 1
				var prefix int32
				for _, p := range hPreds[i] {
					prefix = max(prefix, calcH(p))
				}
				hEnd[i] = addScrollOffset(prefix, children[i].outerW)
				hState[i] = 2
				return hEnd[i]
			}

			vState := make([]uint8, len(children))
			vEnd := make([]int32, len(children))
			var calcV func(int) int32
			calcV = func(i int) int32 {
				if vState[i] == 2 {
					return vEnd[i]
				}
				if vState[i] == 1 {
					return 0
				}
				vState[i] = 1
				var prefix int32
				for _, p := range vPreds[i] {
					prefix = max(prefix, calcV(p))
				}
				vEnd[i] = addScrollOffset(prefix, children[i].outerH)
				vState[i] = 2
				return vEnd[i]
			}

			var maxW, maxH int32
			for i := range children {
				maxW = max(maxW, calcH(i))
				maxH = max(maxH, calcV(i))
			}
			finalW := resolveMeasuredSize(addScrollOffset(maxW, pad[0]+pad[2]), ws)
			finalH := resolveMeasuredSize(addScrollOffset(maxH, pad[1]+pad[3]), hs)
			self.SetField("_mw", vm.IntVal(finalW))
			self.SetField("_mh", vm.IntVal(finalH))

			// Pass 2: re-measure MATCH_PARENT children against resolved container dimensions.
			for _, ci := range children {
				needW := ci.cw == -1 && wMode != measureExactly
				needH := ci.ch == -1 && hMode != measureExactly
				if !needW && !needH {
					continue
				}
				var cws2, chs2 int32
				if ci.cw == -1 {
					cws2 = max(0, (finalW&measureSizeMask)-pad[0]-pad[2]-ci.marg[0]-ci.marg[2]) | measureExactly
				} else {
					cws2 = childMeasureSpec(ws, pad[0]+pad[2]+ci.marg[0]+ci.marg[2], ci.cw)
				}
				if ci.ch == -1 {
					chs2 = max(0, (finalH&measureSizeMask)-pad[1]-pad[3]-ci.marg[1]-ci.marg[3]) | measureExactly
				} else {
					chs2 = childMeasureSpec(hs, pad[1]+pad[3]+ci.marg[1]+ci.marg[3], ci.ch)
				}
				if _, ex := v.CallVirtual(ci.node.Obj, "measure", "(II)V", vm.IntVal(cws2), vm.IntVal(chs2)); ex != nil {
					return vm.NullVal(), ex
				}
			}
			return vm.NullVal(), nil
		})
}

func (e *Env) measureFrameLayout(n *ViewNode, ws, hs int32) (int32, int32, *vm.Object) {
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
		}
		margin := insets(lp, marginKeys)
		childW := childMeasureSpec(ws, pad[0]+pad[2]+margin[0]+margin[2], cw)
		childH := childMeasureSpec(hs, pad[1]+pad[3]+margin[1]+margin[3], ch)
		if n.verticalScroll && ch < 0 {
			childH = 0
		}
		if _, ex := e.VM.CallVirtual(child.Obj, "measure", "(II)V", vm.IntVal(childW), vm.IntVal(childH)); ex != nil {
			return 0, 0, ex
		}
		mw := (child.Obj.GetField("_mw").Int() & 0xffffff) + margin[0] + margin[2]
		mh := (child.Obj.GetField("_mh").Int() & 0xffffff) + margin[1] + margin[3]
		width = max(width, mw)
		height = max(height, mh)
	}
	return resolveMeasuredSize(addScrollOffset(width, pad[0]+pad[2]), ws),
		resolveMeasuredSize(addScrollOffset(height, pad[1]+pad[3]), hs), nil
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
