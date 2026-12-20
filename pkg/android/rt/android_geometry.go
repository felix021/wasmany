package rt

import (
	"math"

	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/gpu"
)

// Row-major affine part of an Android Matrix. Points are column vectors.
type androidAffine [6]float64

func affineOf(o *vm.Object) androidAffine {
	if o != nil {
		if m, ok := o.Data.(*androidAffine); ok {
			return *m
		}
	}
	return androidAffine{1, 0, 0, 0, 1, 0}
}

// Keep one backing matrix per Java object across animations.
func storeAffine(o *vm.Object, value androidAffine) {
	if dst, ok := o.Data.(*androidAffine); ok {
		*dst = value
		return
	}
	dst := new(androidAffine)
	*dst = value
	o.Data = dst
}

func (m androidAffine) point(x, y float32) (float32, float32) {
	return float32(m[0]*float64(x) + m[1]*float64(y) + m[2]), float32(m[3]*float64(x) + m[4]*float64(y) + m[5])
}

func (m androidAffine) mul(n androidAffine) androidAffine {
	return androidAffine{
		m[0]*n[0] + m[1]*n[3], m[0]*n[1] + m[1]*n[4], m[0]*n[2] + m[1]*n[5] + m[2],
		m[3]*n[0] + m[4]*n[3], m[3]*n[1] + m[4]*n[4], m[3]*n[2] + m[4]*n[5] + m[5]}
}

func registerAffine(v *vm.VM) {
	const matrix = "Landroid/graphics/Matrix;"
	v.RegisterHostClass(matrix, "Ljava/lang/Object;")
	for _, name := range []string{"<init>", "reset", "set"} {
		set := func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			var src *vm.Object
			if len(a) > 0 {
				src = a[0].Ref
			}
			storeAffine(s, affineOf(src))
			return vm.NullVal(), nil
		}
		if name != "set" {
			v.RegisterNative(matrix, name, "()V", set)
		}
		if name != "reset" {
			v.RegisterNative(matrix, name, "("+matrix+")V", set)
		}
	}
	for _, prefix := range []string{"pre", "post", "set"} {
		result := "Z"
		if prefix == "set" {
			result = "V"
		}
		for _, op := range []string{"Rotate", "Translate", "Scale", "Concat"} {
			apply := func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
				n := affineOf(nil)
				switch op {
				case "Translate":
					n[2], n[5] = float64(a[0].Float()), float64(a[1].Float())
				case "Scale":
					n[0], n[4] = float64(a[0].Float()), float64(a[1].Float())
				case "Rotate":
					sin, cos := math.Sincos(float64(a[0].Float()) * math.Pi / 180)
					if math.Abs(sin) < 1e-15 {
						sin = 0
					}
					if math.Abs(cos) < 1e-15 {
						cos = 0
					}
					n = androidAffine{cos, -sin, 0, sin, cos, 0}
				case "Concat":
					n = affineOf(a[0].Ref)
					if prefix == "set" {
						storeAffine(s, n.mul(affineOf(a[1].Ref)))
						return vm.BoolVal(true), nil
					}
				}
				if len(a) > 2 {
					x, y := float64(a[len(a)-2].Float()), float64(a[len(a)-1].Float())
					n[2], n[5] = x-n[0]*x-n[1]*y, y-n[3]*x-n[4]*y
				}
				switch prefix {
				case "pre":
					storeAffine(s, affineOf(s).mul(n))
				case "post":
					storeAffine(s, n.mul(affineOf(s)))
				case "set":
					storeAffine(s, n)
					return vm.NullVal(), nil
				}
				return vm.BoolVal(true), nil
			}
			switch op {
			case "Rotate":
				v.RegisterNative(matrix, prefix+op, "(F)"+result, apply)
				v.RegisterNative(matrix, prefix+op, "(FFF)"+result, apply)
			case "Concat":
				arg := matrix
				if prefix == "set" {
					arg += matrix
				}
				v.RegisterNative(matrix, prefix+op, "("+arg+")Z", apply)
			case "Scale":
				v.RegisterNative(matrix, prefix+op, "(FFFF)"+result, apply)
				fallthrough
			case "Translate":
				v.RegisterNative(matrix, prefix+op, "(FF)"+result, apply)
			}
		}
	}
	v.RegisterNative(matrix, "invert", "("+matrix+")Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		m := affineOf(s)
		d := m[0]*m[4] - m[1]*m[3]
		if d == 0 || math.IsNaN(d) || math.IsInf(d, 0) {
			return vm.BoolVal(false), nil
		}
		if dst := a[0].Ref; dst != nil {
			storeAffine(dst, androidAffine{m[4] / d, -m[1] / d, (m[1]*m[5] - m[4]*m[2]) / d, -m[3] / d, m[0] / d, (m[3]*m[2] - m[0]*m[5]) / d})
		}
		return vm.BoolVal(true), nil
	})
	for _, sig := range []string{"([F)V", "([F[F)V", "([FI[FII)V"} {
		v.RegisterNative(matrix, "mapPoints", sig, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			dst, src := a[0].Ref, a[0].Ref
			if len(a) == 2 {
				src = a[1].Ref
			} else if len(a) == 5 {
				src = a[2].Ref
			}
			if dst == nil || src == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "points")
			}
			out, in := dst.Ints(), src.Ints()
			di, si, n := 0, 0, len(in)/2
			if len(a) == 5 {
				di, si, n = int(a[1].Int()), int(a[3].Int()), int(a[4].Int())
			} else if len(in) != len(out) {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", "point array sizes")
			}
			if di < 0 || si < 0 || n < 0 || di > len(out) || si > len(in) || n > (len(out)-di)/2 || n > (len(in)-si)/2 {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", "point range")
			}
			m := affineOf(s)
			out = out[di : di+n*2]
			copy(out, in[si:si+n*2])
			for i := 0; i < len(out); i += 2 {
				x, y := m.point(math.Float32frombits(uint32(out[i])), math.Float32frombits(uint32(out[i+1])))
				out[i], out[i+1] = int64(math.Float32bits(x)), int64(math.Float32bits(y))
			}
			return vm.NullVal(), nil
		})
	}
}

func rectEdges(o *vm.Object) (float32, float32, float32, float32) {
	return o.GetField("left").Float(), o.GetField("top").Float(), o.GetField("right").Float(), o.GetField("bottom").Float()
}

func setEdges(o *vm.Object, l, t, r, b float32) {
	o.SetField("left", vm.FloatVal(l))
	o.SetField("top", vm.FloatVal(t))
	o.SetField("right", vm.FloatVal(r))
	o.SetField("bottom", vm.FloatVal(b))
}

func registerPathGeometry(v *vm.VM, getPath func(*vm.Object) *pathData) {
	registerAffine(v)
	const rect = "Landroid/graphics/RectF;"
	const path = "Landroid/graphics/Path;"
	const dir = "Landroid/graphics/Path$Direction;"
	for _, typ := range []string{rect, "Landroid/graphics/Rect;"} {
		v.RegisterNative(typ, "set", "("+typ+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			for _, k := range []string{"left", "top", "right", "bottom"} {
				s.SetField(k, a[0].Ref.GetField(k))
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(rect, "set", "(FFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		setEdges(s, a[0].Float(), a[1].Float(), a[2].Float(), a[3].Float())
		return vm.NullVal(), nil
	})
	for _, name := range []string{"centerX", "centerY"} {
		v.RegisterNative(rect, name, "()F", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			l, t, r, b := rectEdges(s)
			if name == "centerX" {
				return vm.FloatVal((l + r) / 2), nil
			}
			return vm.FloatVal((t + b) / 2), nil
		})
	}
	v.RegisterNative(rect, "inset", "(FF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		l, t, r, b := rectEdges(s)
		dx, dy := a[0].Float(), a[1].Float()
		setEdges(s, l+dx, t+dy, r-dx, b-dy)
		return vm.NullVal(), nil
	})
	v.RegisterNative(rect, "isEmpty", "()Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		l, t, r, b := rectEdges(s)
		return vm.BoolVal(l >= r || t >= b), nil
	})
	v.RegisterHostClass(dir, "Ljava/lang/Enum;")
	for i, name := range []string{"CW", "CCW"} {
		d := v.NewObject(dir)
		d.SetField("ordinal", vm.IntVal(int32(i)))
		d.SetField("name", vm.RefVal(v.NewString(name)))
		v.RegisterStaticField(dir, name, dir, vm.RefVal(d))
	}
	v.RegisterNative(path, "rewind", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPath(s)
		p.Verbs = p.Verbs[:0]
		p.canonicalFill = false
		return vm.NullVal(), nil
	})
	v.RegisterNative(path, "isEmpty", "()Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		for _, verb := range getPath(s).Verbs {
			if verb.Op >= 1 && verb.Op <= 3 {
				return vm.BoolVal(false), nil
			}
		}
		return vm.BoolVal(true), nil
	})
	registerPathShapes(v, getPath)
	registerPathOps(v, getPath)
	v.RegisterNative(path, "arcTo", "("+rect+"FFZ)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		l, t, r, b := rectEdges(a[0].Ref)
		getPath(s).arcTo(l, t, r, b, float64(a[1].Float()), float64(a[2].Float()), a[3].Bool())
		return vm.NullVal(), nil
	})
	for _, sig := range []string{"(Landroid/graphics/Matrix;)V", "(Landroid/graphics/Matrix;" + path + ")V"} {
		v.RegisterNative(path, "transform", sig, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			p := getPath(s)
			if len(a) > 1 && a[1].Ref != nil && a[1].Ref != s {
				dst := getPath(a[1].Ref)
				dst.Verbs = append(dst.Verbs[:0], p.Verbs...)
				dst.fillType, dst.canonicalFill = p.fillType, p.canonicalFill
				p = dst
			}
			transformVerbs(p.Verbs, affineOf(a[0].Ref))
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(path, "computeBounds", "("+rect+"Z)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		var l, t, r, b float32
		first := true
		for _, verb := range getPath(s).Verbs {
			for j := 0; j < pathCoordCount(verb.Op); j += 2 {
				x, y := verb.Args[j], verb.Args[j+1]
				if first {
					l, t, r, b = x, y, x, y
					first = false
				}
				l, t, r, b = min(l, x), min(t, y), max(r, x), max(b, y)
			}
		}
		setEdges(a[0].Ref, l, t, r, b)
		return vm.NullVal(), nil
	})
}

func pathCoordCount(op uint8) int { return [5]int{2, 2, 4, 6, 0}[op] }

// Canvas2D accepts cubics. Split the ellipse into spans of at most 90 degrees
// and place each pair of control points along the endpoint tangents.
func (p *pathData) arcTo(l, t, r, b float32, start, sweep float64, move bool) {
	if l > r || t > b || math.IsInf(sweep, 0) || math.IsNaN(sweep) {
		return
	}
	p.canonicalFill = false
	cx, cy := float64(l+r)/2, float64(t+b)/2
	rx, ry := float64(r-l)/2, float64(b-t)/2
	a := start * math.Pi / 180
	sn, cs := math.Sincos(a)
	op := uint8(1)
	if move || len(p.Verbs) == 0 {
		op = 0
	}
	p.Verbs = append(p.Verbs, gpu.PathVerb{Op: op, Args: [6]float32{float32(cx + rx*cs), float32(cy + ry*sn)}})
	sweep = math.Mod(sweep, 360)
	n := int(math.Ceil(math.Abs(sweep) / 90))
	if n == 0 {
		return
	}
	step := sweep * math.Pi / (180 * float64(n))
	k := 4.0 / 3 * math.Tan(step/4)
	for i := 0; i < n; i++ {
		a += step
		ns, nc := math.Sincos(a)
		p.Verbs = append(p.Verbs, gpu.PathVerb{Op: 3, Args: [6]float32{
			float32(cx + rx*(cs-k*sn)), float32(cy + ry*(sn+k*cs)),
			float32(cx + rx*(nc+k*ns)), float32(cy + ry*(ns-k*nc)),
			float32(cx + rx*nc), float32(cy + ry*ns),
		}})
		sn, cs = ns, nc
	}
}
