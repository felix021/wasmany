package frameworks

import "github.com/felix021/wasmany/pkg/ios/objc"

func (e *Env) registerViewConversion() {
	rt := e.RT
	for _, selector := range []string{
		"convertPoint:toView:", "convertPoint:fromView:",
		"convertRect:toView:", "convertRect:fromView:",
		"convertPoint:toCoordinateSpace:", "convertPoint:fromCoordinateSpace:",
		"convertRect:toCoordinateSpace:", "convertRect:fromCoordinateSpace:",
	} {
		rt.AddMethod("UIView", selector, func(rt *objc.Runtime, self uint64, sel string) {
			from, to := self, rt.CPU.X[2]
			if to != 0 && !rt.IsKindOfClass(to, rt.Classes["UIView"]) {
				// The screen coordinate space uses the window's coordinates.
				to = 0
			}
			switch sel {
			case "convertPoint:fromView:", "convertRect:fromView:",
				"convertPoint:fromCoordinateSpace:", "convertRect:fromCoordinateSpace:":
				from, to = to, from
			}
			if from == to {
				return
			}
			m, ok := e.viewConversion(from, to)
			if !ok {
				return
			}
			switch sel {
			case "convertPoint:toView:", "convertPoint:fromView:",
				"convertPoint:toCoordinateSpace:", "convertPoint:fromCoordinateSpace:":
				x, y := m.point(rt.CPU.GetD(0), rt.CPU.GetD(1))
				rt.CPU.SetD(0, x)
				rt.CPU.SetD(1, y)
			default:
				r := m.rect(rt.ReadRectRegs())
				rt.WriteRectRegs(r[0], r[1], r[2], r[3])
			}
		})
	}
}

// visualBounds includes a collection/table's scroll displacement. Layout
// continues to use the untransformed bounds and frame.
func (v *UIViewNode) visualBounds() [4]float64 {
	r := [4]float64{v.Bounds[0], v.Bounds[1], v.Frame[2], v.Frame[3]}
	if t := v.table; t != nil {
		r[t.axis()] += t.offset
	}
	return r
}

func (v *UIViewNode) viewToParent() affineTransform {
	b := v.visualBounds()
	if v.transform == nil {
		return affineTransform{1, 0, 0, 1, v.Frame[0] - b[0], v.Frame[1] - b[1]}
	}
	m := *v.transform
	w, h := b[2]/2, b[3]/2
	x, y := m.point(-b[0]-w, -b[1]-h)
	m[4], m[5] = v.Frame[0]+w+x, v.Frame[1]+h+y
	return m
}

func (v *UIViewNode) visualFrame() [4]float64 {
	if v.transform == nil {
		return v.Frame
	}
	b := v.visualBounds()
	return v.viewToParent().rect(b[0], b[1], b[2], b[3])
}

// A nil view denotes window coordinates, and the window is its own space.
func (e *Env) viewToWindow(ptr uint64) affineTransform {
	m := affineIdentity
	for v := e.getView(ptr); v != nil && v.Superview != 0; v = e.getView(v.Superview) {
		next := v.viewToParent()
		if v.transform == nil {
			m[4] += next[4]
			m[5] += next[5]
		} else {
			m = next.after(m)
		}
	}
	return m
}

func (e *Env) viewConversion(from, to uint64) (affineTransform, bool) {
	inv, ok := e.viewToWindow(to).inverse()
	return inv.after(e.viewToWindow(from)), ok
}
