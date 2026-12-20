package rt

import (
	"math"
	"strings"
	"unicode"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/android/vm"
)

// Keep dimensions in physical pixels until the browser snapshot boundary.
const displayDensity = 2.75

func unitScale(unit uint32) float64 {
	switch unit {
	case 1, 2:
		return displayDensity
	case 3:
		return 440.0 / 72
	case 4:
		return 440
	case 5:
		return 440.0 / 25.4
	}
	return 1
}

func (e *Env) resolveDimensionAttr(a dex.XMLAttr) dex.XMLAttr {
	for depth := 0; a.DataType == 1 && depth < 16 && e.ResTable != nil; depth++ {
		entry, ok := e.ResTable.ByID[a.Data]
		if !ok {
			break
		}
		a.DataType, a.Data = entry.DataType, entry.Data
	}
	return a
}

func (e *Env) dimension(a dex.XMLAttr) (float64, bool) {
	a = e.resolveDimensionAttr(a)
	switch a.DataType {
	case 5:
		return complexValue(a.Data) * unitScale(a.Data&15), true
	case 0x10, 0x11:
		return float64(int32(a.Data)), true
	}
	switch a.RawValue {
	case "fill_parent", "match_parent":
		return -1, true
	case "wrap_content":
		return -2, true
	}
	return 0, false
}

func pixelSize(value float64) int32 {
	n := int32(math.Round(value))
	if n == 0 && value != 0 {
		if value < 0 {
			return -1
		}
		return 1
	}
	return n
}

var paddingKeys = [4]string{"_padL", "_padT", "_padR", "_padB"}
var marginKeys = [4]string{"leftMargin", "topMargin", "rightMargin", "bottomMargin"}

func (e *Env) readInsets(attrs map[string]dex.XMLAttr, prefix string, obj *vm.Object, keys [4]string) {
	for _, item := range []struct {
		suffix string
		bits   int
	}{
		{"", 15}, {"Horizontal", 5}, {"Vertical", 10}, {"Left", 1}, {"Right", 4}, {"Top", 2}, {"Bottom", 8}, {"Start", 1}, {"End", 4},
	} {
		if a, ok := attrs[prefix+item.suffix]; ok {
			if value, ok := e.dimension(a); ok {
				if item.suffix == "Start" || item.suffix == "End" {
					if prefix == "layout_margin" {
						setRelativeMargin(obj, item.suffix == "Start", vm.IntVal(pixelSize(value)))
					} else {
						n := e.getViewNode(obj)
						if !n.relativePadding {
							n.relativePadding = true
							obj.SetField("_padAbsoluteL", obj.GetField("_padL"))
							obj.SetField("_padAbsoluteR", obj.GetField("_padR"))
						}
						obj.SetField("_pad"+item.suffix, vm.IntVal(pixelSize(value)))
						obj.SetField("_padHas"+item.suffix, vm.BoolVal(true))
						n.resolvePadding()
					}
					continue
				}
				for i, key := range keys {
					if item.bits&(1<<i) != 0 {
						obj.SetField(key, vm.IntVal(pixelSize(value)))
					}
				}
			}
		}
	}
}

func (e *Env) xmlLayoutParams(parent, child *ViewNode, attrs map[string]dex.XMLAttr) {
	if len(attrs) == 0 {
		return
	}
	_, w := attrs["layout_width"]
	_, h := attrs["layout_height"]
	if !w && !h && child.Weight == 0 {
		margin := false
		for key := range attrs {
			if strings.HasPrefix(key, "layout_margin") {
				margin = true
				break
			}
		}
		if !margin {
			return
		}
	}
	var lp *vm.Object
	if parent != nil && parent.Obj != nil {
		if method := e.VM.LookupVirtual(parent.Obj.Class, "generateLayoutParams", "(Landroid/util/AttributeSet;)Landroid/view/ViewGroup$LayoutParams;"); method != nil && method.Code != nil {
			set := e.VM.NewObjectWithData("Landroid/util/AttributeSet;", attrs)
			res, exc := e.VM.ExecMethod(method, parent.Obj, []vm.Val{vm.RefVal(set)})
			if exc != nil {
				e.VM.Log("[layout] generateLayoutParams exc: %s", e.VM.FormatException(exc))
			} else {
				lp = res.Ref
			}
		}
	}
	if lp == nil {
		lp = e.layoutParamsForGroup(parent)
	}
	if parent != nil && parent.Tag == "RelativeLayout" {
		for key := range verticalRules {
			if rule, ok := attrs[key]; ok {
				lp.SetField(key, vm.IntVal(int32(rule.Data)))
			}
		}
	}
	for _, key := range []string{"width", "height"} {
		if n, ok := e.dimension(attrs["layout_"+key]); ok {
			lp.SetField(key, vm.IntVal(pixelSize(n)))
		}
	}
	if g, ok := attrs["layout_gravity"]; ok {
		key := e.VM.ResolveInstanceFieldKey(lp.Class.Descriptor, "gravity")
		lp.SetField(key, vm.IntVal(int32(g.Data)))
	}
	if child.Weight > 0 {
		lp.SetField("weight", vm.FloatVal(float32(child.Weight)))
	}
	e.readInsets(attrs, "layout_margin", lp, marginKeys)
	child.Obj.SetField("_lp", vm.RefVal(lp))
}

func insets(o *vm.Object, keys [4]string) (v [4]int32) {
	if o != nil {
		for i, key := range keys {
			v[i] = o.GetField(key).Int()
		}
	}
	return
}

// Approximate glyph advances without a font engine. Account for explicit
// breaks, combining marks, CJK and wrapping at the measured content width.
func (n *ViewNode) textExtent(limit int32) (int32, int32) {
	text := n.Text
	if text == "" {
		text = n.Hint
	}
	size := n.TextSizeSp
	if size <= 0 {
		size = 14
	}
	size *= displayDensity
	p := insets(n.Obj, paddingKeys)
	width := max(1, limit-p[0]-p[2])
	var cursor, longest float64
	lines := 1
	for _, r := range text {
		if r == '\n' {
			lines++
			cursor = 0
			continue
		}
		if unicode.Is(unicode.Mn, r) || r == '\r' {
			continue
		}
		advance := size * 0.55
		if r >= 0x2e80 {
			advance = size
		} else if r == ' ' {
			advance = size * 0.33
		}
		if cursor > 0 && cursor+advance > float64(width) {
			cursor = 0
			lines++
		}
		cursor += advance
		longest = max(longest, cursor)
	}
	return min(limit, int32(math.Ceil(longest))+p[0]+p[2]), int32(math.Ceil(size*1.25*float64(lines))) + p[1] + p[3]
}

// Host view groups with no onMeasure implementation need a natural height
// when their parent asks for unrestricted content, as in a vertical scroll view.
func (e *Env) intrinsicViewHeight(n *ViewNode, width int32, depth int) int32 {
	if depth >= 48 || n.Visibility == 8 {
		return 0
	}
	if lp := n.Obj.GetField("_lp").Ref; lp != nil {
		if h := lp.GetField("height").Int(); h >= 0 {
			return h
		}
		if w := lp.GetField("width").Int(); w >= 0 {
			width = w
		}
	}
	if e.VM.IsAssignableFrom(n.Obj.Class, e.VM.ResolveClass("Landroid/widget/TextView;")) {
		_, h := n.textExtent(width)
		return h
	}
	pad := insets(n.Obj, paddingKeys)
	var height int32
	for _, child := range n.Children {
		if child.Visibility == 8 {
			continue
		}
		margin := insets(child.Obj.GetField("_lp").Ref, marginKeys)
		h := e.intrinsicViewHeight(child, max(1, width-pad[0]-pad[2]-margin[0]-margin[2]), depth+1) + margin[1] + margin[3]
		if n.Orientation == "vertical" {
			height += h
		} else {
			height = max(height, h)
		}
	}
	return height + pad[1] + pad[3]
}

func (e *Env) registerTextMeasure() {
	e.VM.RegisterNative("Landroid/view/View;", "getBaseline", "()I", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) { return vm.IntVal(-1), nil })
	e.VM.RegisterNative("Landroid/widget/TextView;", "getBaseline", "()I", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		// Use the same approximate font metrics as textExtent.
		size := e.getViewNode(self).TextSizeSp
		if size <= 0 {
			size = 14
		}
		return vm.IntVal(self.GetField("_padT").Int() + pixelSize(size*displayDensity)), nil
	})
	e.VM.RegisterNative("Landroid/widget/TextView;", "onMeasure", "(II)V", func(v *vm.VM, self *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		ws, hs := args[0].Int(), args[1].Int()
		limit := ws & 0x3fffffff
		if ws>>30 == 0 {
			limit = 0x3fffffff
		}
		w, h := limit, hs&0x3fffffff
		if ws>>30 != 1 || hs>>30 != 1 {
			w, h = e.getViewNode(self).textExtent(limit)
			if ws>>30 == 1 {
				w = limit
			}
			if hs>>30 == 1 {
				h = hs & 0x3fffffff
			} else if hs>>30 == -2 {
				h = min(h, hs&0x3fffffff)
			}
		}
		self.SetField("_mw", vm.IntVal(w))
		self.SetField("_mh", vm.IntVal(h))
		return vm.NullVal(), nil
	})
}

type childBox struct {
	main, cross, before, after, offset int32
	share                              float64
}

func (n *ViewNode) measureBox(w, h int32, vertical, linear bool) {
	lp := n.Obj.GetField("_lp").Ref
	margin := insets(lp, marginKeys)
	w, h = max(0, w-margin[0]-margin[2]), max(0, h-margin[1]-margin[3])
	width, height := int32(-1), int32(-1)
	if lp != nil {
		width, height = lp.GetField("width").Int(), lp.GetField("height").Int()
		if lp.Class.Descriptor == "Landroid/widget/LinearLayout$LayoutParams;" {
			if weight := float64(lp.GetField("weight").Float()); weight >= 0 && !math.IsInf(weight, 0) {
				n.Weight = weight
			}
		}
	}
	if width == -2 || height == -2 {
		if n.Text != "" || n.Hint != "" || strings.HasSuffix(n.Tag, "TextView") || strings.HasSuffix(n.Tag, "Button") || strings.HasSuffix(n.Tag, "EditText") {
			limit := w
			if width > 0 {
				limit = width
			}
			tw, th := n.textExtent(limit)
			if width == -2 {
				width = tw
			}
			if height == -2 {
				height = th
			}
		}
	}
	if vertical {
		width, height, w, h = height, width, h, w
		margin[0], margin[1], margin[2] = margin[1], margin[0], margin[3]
	}
	b := childBox{main: width, cross: height, before: margin[0], offset: margin[1], after: margin[2]}
	if height < 0 {
		b.cross = h
	}
	if linear {
		b.share = n.Weight
		if width < 0 {
			b.main = 0
			if b.share == 0 {
				b.share = 1
			}
		}
	} else if width < 0 {
		b.main = w
	}
	n.box = b
}

type viewStyle struct {
	Width   int32    `json:"width"`
	Height  int32    `json:"height"`
	Padding [4]int32 `json:"padding"`
	Margin  [4]int32 `json:"margin"`
}

func (n *ViewNode) layoutStyle() *viewStyle {
	if n.Obj == nil {
		return nil
	}
	lp := n.Obj.GetField("_lp").Ref
	pad := insets(n.Obj, paddingKeys)
	margin := insets(lp, marginKeys)
	w, h := int32(-1), int32(-1)
	if lp != nil {
		w, h = lp.GetField("width").Int(), lp.GetField("height").Int()
	}
	if w < 0 && h < 0 && pad == [4]int32{} && margin == [4]int32{} {
		return nil
	}
	return &viewStyle{w, h, pad, margin}
}

// Use positions reported by a guest ViewGroup only when it has actually
// laid out its children. A zero-size placeholder still needs intrinsic layout.
func (n *ViewNode) guestViewport() (width, height, scrollX, scrollY int32, ok bool) {
	if n.Obj == nil || n.list == nil && !n.verticalScroll && (!n.customLayout || len(n.Children) < 2) {
		return
	}
	width = n.Obj.GetField("_r").Int() - n.Obj.GetField("_l").Int()
	height = n.Obj.GetField("_b").Int() - n.Obj.GetField("_t").Int()
	if width <= 0 || height <= 0 {
		return
	}
	if n.list != nil {
		return width, height, 0, 0, true
	}
	scrollX = n.Obj.GetField("_scrollX").Int()
	scrollY = n.Obj.GetField("_scrollY").Int()
	if n.verticalScroll {
		return width, height, scrollX, scrollY, true
	}
	for _, ch := range n.Children {
		if ch.Visibility == 8 {
			continue
		}
		if ch.Obj == nil {
			return width, height, scrollX, scrollY, false
		}
		left, top, w, h := ch.guestFrame()
		if w <= 0 || h <= 0 {
			return width, height, scrollX, scrollY, false
		}
		if left != 0 || top != 0 {
			ok = true
		}
	}
	return
}

func (n *ViewNode) guestFrame() (x, y, w, h int32) {
	x = n.Obj.GetField("_l").Int()
	y = n.Obj.GetField("_t").Int()
	return x, y, n.Obj.GetField("_r").Int() - x, n.Obj.GetField("_b").Int() - y
}
