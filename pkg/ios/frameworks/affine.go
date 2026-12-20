package frameworks

import (
	"math"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

// Same coefficient order as CGAffineTransform and CSS matrix(a,b,c,d,tx,ty).
type affineTransform [6]float64

var affineIdentity = affineTransform{1, 0, 0, 1, 0, 0}

func (m affineTransform) point(x, y float64) (float64, float64) {
	return m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5]
}

// after applies inner first, followed by m.
func (m affineTransform) after(inner affineTransform) affineTransform {
	x, y := m.point(inner[4], inner[5])
	return affineTransform{
		m[0]*inner[0] + m[2]*inner[1], m[1]*inner[0] + m[3]*inner[1],
		m[0]*inner[2] + m[2]*inner[3], m[1]*inner[2] + m[3]*inner[3],
		x, y,
	}
}

func (m affineTransform) inverse() (affineTransform, bool) {
	if m[0] == 1 && m[1] == 0 && m[2] == 0 && m[3] == 1 {
		return affineTransform{1, 0, 0, 1, -m[4], -m[5]}, true
	}
	det := m[0]*m[3] - m[1]*m[2]
	if det == 0 || math.IsInf(det, 0) || math.IsNaN(det) {
		return m, false
	}
	return affineTransform{
		m[3] / det, -m[1] / det, -m[2] / det, m[0] / det,
		(m[2]*m[5] - m[3]*m[4]) / det, (m[1]*m[4] - m[0]*m[5]) / det,
	}, true
}

func (m affineTransform) rect(x, y, w, h float64) [4]float64 {
	if m[0] == 1 && m[1] == 0 && m[2] == 0 && m[3] == 1 {
		return [4]float64{x + m[4], y + m[5], w, h}
	}
	x0, y0 := m.point(x, y)
	x1, y1 := m.point(x+w, y)
	x2, y2 := m.point(x, y+h)
	x3, y3 := m.point(x+w, y+h)
	left, top := min(x0, x1, x2, x3), min(y0, y1, y2, y3)
	return [4]float64{left, top, max(x0, x1, x2, x3) - left, max(y0, y1, y2, y3) - top}
}

func affineRotation(radians float64) affineTransform {
	s, c := math.Sincos(radians)
	return affineTransform{c, s, -s, c, 0, 0}
}

func readAffine(rt *objc.Runtime, ptr uint64) affineTransform {
	m := affineIdentity
	if ptr != 0 {
		for i := range m {
			m[i] = math.Float64frombits(rt.Mem.Read64(ptr + uint64(8*i)))
		}
	}
	return m
}

// Six CGFloat fields exceed the ARM64 HFA limit. Arguments are indirect
// pointers in X0/X1 (or X2 for an Objective-C setter), and results use X8.
func writeAffine(rt *objc.Runtime, m affineTransform) {
	if ptr := rt.CPU.X[8]; ptr != 0 {
		for i, n := range m {
			rt.Mem.Write64(ptr+uint64(8*i), math.Float64bits(n))
		}
	}
}

func (e *Env) registerAffineTransforms() {
	rt := e.RT
	rt.RegisterSymbol("_CGAffineTransformMake", func(rt *objc.Runtime) {
		var m affineTransform
		for i := range m {
			m[i] = rt.CPU.GetD(uint32(i))
		}
		writeAffine(rt, m)
	})
	for _, spec := range []struct{ factory, operation string }{
		{"Rotation", "Rotate"}, {"Scale", "Scale"}, {"Translation", "Translate"},
	} {
		makeTransform := func(rt *objc.Runtime) affineTransform {
			x, y := rt.CPU.GetD(0), rt.CPU.GetD(1)
			switch spec.factory {
			case "Rotation":
				return affineRotation(x)
			case "Scale":
				return affineTransform{x, 0, 0, y, 0, 0}
			default:
				return affineTransform{1, 0, 0, 1, x, y}
			}
		}
		rt.RegisterSymbol("_CGAffineTransformMake"+spec.factory, func(rt *objc.Runtime) {
			writeAffine(rt, makeTransform(rt))
		})
		rt.RegisterSymbol("_CGAffineTransform"+spec.operation, func(rt *objc.Runtime) {
			writeAffine(rt, readAffine(rt, rt.CPU.X[0]).after(makeTransform(rt)))
		})
	}
	rt.RegisterSymbol("_CGAffineTransformConcat", func(rt *objc.Runtime) {
		writeAffine(rt, readAffine(rt, rt.CPU.X[1]).after(readAffine(rt, rt.CPU.X[0])))
	})
	rt.RegisterSymbol("_CGAffineTransformInvert", func(rt *objc.Runtime) {
		m, _ := readAffine(rt, rt.CPU.X[0]).inverse()
		writeAffine(rt, m)
	})
	rt.RegisterSymbol("_CGAffineTransformIsIdentity", func(rt *objc.Runtime) {
		rt.CPU.X[0] = boolInt(readAffine(rt, rt.CPU.X[0]) == affineIdentity)
	})
	rt.RegisterSymbol("_CGAffineTransformEqualToTransform", func(rt *objc.Runtime) {
		rt.CPU.X[0] = boolInt(readAffine(rt, rt.CPU.X[0]) == readAffine(rt, rt.CPU.X[1]))
	})
	rt.RegisterSymbol("_CGPointApplyAffineTransform", func(rt *objc.Runtime) {
		m := readAffine(rt, rt.CPU.X[0])
		x, y := m.point(rt.CPU.GetD(0), rt.CPU.GetD(1))
		rt.CPU.SetD(0, x)
		rt.CPU.SetD(1, y)
	})
	rt.RegisterSymbol("_CGSizeApplyAffineTransform", func(rt *objc.Runtime) {
		m := readAffine(rt, rt.CPU.X[0])
		w, h := rt.CPU.GetD(0), rt.CPU.GetD(1)
		rt.CPU.SetD(0, m[0]*w+m[2]*h)
		rt.CPU.SetD(1, m[1]*w+m[3]*h)
	})
	rt.RegisterSymbol("_CGRectApplyAffineTransform", func(rt *objc.Runtime) {
		m := readAffine(rt, rt.CPU.X[0])
		rect := m.rect(rt.ReadRectRegs())
		rt.WriteRectRegs(rect[0], rect[1], rect[2], rect[3])
	})
	rt.AddMethod("UIView", "setTransform:", func(rt *objc.Runtime, self uint64, _ string) {
		e.getView(self).setAffineTransform(readAffine(rt, rt.CPU.X[2]))
	})
	rt.AddMethod("UIView", "transform", func(rt *objc.Runtime, self uint64, _ string) {
		m := affineIdentity
		if transform := e.getView(self).transform; transform != nil {
			m = *transform
		}
		writeAffine(rt, m)
	})
	rt.AddMethod("CALayer", "setAffineTransform:", func(rt *objc.Runtime, self uint64, _ string) {
		if obj := rt.GetHostObj(self); obj != nil {
			if v, ok := obj.Data.(*UIViewNode); ok {
				v.setAffineTransform(readAffine(rt, rt.CPU.X[2]))
			}
		}
	})
	rt.AddMethod("CALayer", "affineTransform", func(rt *objc.Runtime, self uint64, _ string) {
		m := affineIdentity
		if obj := rt.GetHostObj(self); obj != nil {
			if v, ok := obj.Data.(*UIViewNode); ok && v.transform != nil {
				m = *v.transform
			}
		}
		writeAffine(rt, m)
	})
}

func (v *UIViewNode) setAffineTransform(m affineTransform) {
	for _, coefficient := range m {
		if math.IsInf(coefficient, 0) || math.IsNaN(coefficient) {
			return
		}
	}
	v.transform = nil
	if m != affineIdentity {
		v.transform = &m
	}
}
