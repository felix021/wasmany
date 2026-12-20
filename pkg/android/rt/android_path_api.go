package rt

import (
	"math"

	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/gpu"
)

const (
	androidPath          = "Landroid/graphics/Path;"
	androidPathDirection = "Landroid/graphics/Path$Direction;"
	androidRectF         = "Landroid/graphics/RectF;"
)

func registerPathOps(v *vm.VM, getPath func(*vm.Object) *pathData) {
	const opClass = "Landroid/graphics/Path$Op;"
	const fillClass = "Landroid/graphics/Path$FillType;"
	registerEnums := func(class string, names []string) []*vm.Object {
		v.RegisterHostClass(class, "Ljava/lang/Enum;")
		values := make([]*vm.Object, len(names))
		for i, name := range names {
			obj := v.NewObject(class)
			obj.SetField("ordinal", vm.IntVal(int32(i)))
			obj.SetField("name", vm.RefVal(v.NewString(name)))
			v.RegisterStaticField(class, name, class, vm.RefVal(obj))
			values[i] = obj
		}
		v.RegisterNative(class, "values", "()["+class, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			array := v.NewArray("["+class, len(values))
			copy(array.Refs(), values)
			return vm.RefVal(array), nil
		})
		v.RegisterNative(class, "valueOf", "(Ljava/lang/String;)"+class, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if a[0].Ref == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "enum name")
			}
			name := v.GoString(a[0].Ref)
			for i, candidate := range names {
				if candidate == name {
					return vm.RefVal(values[i]), nil
				}
			}
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", name)
		})
		return values
	}
	registerEnums(opClass, []string{"DIFFERENCE", "INTERSECT", "UNION", "XOR", "REVERSE_DIFFERENCE"})
	fillTypes := registerEnums(fillClass, []string{"WINDING", "EVEN_ODD", "INVERSE_WINDING", "INVERSE_EVEN_ODD"})
	v.RegisterNative(androidPath, "getFillType", "()"+fillClass, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.RefVal(fillTypes[getPath(self).fillType]), nil
	})
	v.RegisterNative(androidPath, "setFillType", "("+fillClass+")V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Path.FillType")
		}
		getPath(self).fillType = uint8(a[0].Ref.GetField("ordinal").Int()) & 3
		return vm.NullVal(), nil
	})
	v.RegisterNative(androidPath, "isInverseFillType", "()Z", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(getPath(self).fillType&2 != 0), nil
	})
	v.RegisterNative(androidPath, "toggleInverseFillType", "()V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		getPath(self).fillType ^= 2
		return vm.NullVal(), nil
	})
	for _, sig := range []string{"(" + androidPath + opClass + ")Z", "(" + androidPath + androidPath + opClass + ")Z"} {
		v.RegisterNative(androidPath, "op", sig, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			left, right := self, a[0].Ref
			kind := a[len(a)-1].Ref
			if len(a) == 3 {
				left, right = a[0].Ref, a[1].Ref
			}
			if left == nil || right == nil || kind == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Path.op argument")
			}
			verbs, ok := booleanPath(getPath(left), getPath(right), int(kind.GetField("ordinal").Int()))
			if ok {
				dst := getPath(self)
				dst.Verbs = verbs
				dst.fillType, dst.canonicalFill = pathEvenOdd, true
			}
			return vm.BoolVal(ok), nil
		})
	}
}

func registerPathShapes(v *vm.VM, getPath func(*vm.Object) *pathData) {
	copyPath := func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if src := a[0].Ref; src != nil && src != self {
			source, dst := getPath(src), getPath(self)
			dst.Verbs = append(dst.Verbs[:0], source.Verbs...)
			dst.fillType, dst.canonicalFill = source.fillType, source.canonicalFill
		}
		return vm.NullVal(), nil
	}
	v.RegisterNative(androidPath, "<init>", "("+androidPath+")V", copyPath)
	v.RegisterNative(androidPath, "set", "("+androidPath+")V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Path source")
		}
		return copyPath(v, self, a)
	})
	v.RegisterNative(androidPath, "cubicTo", "(FFFFFF)V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPath(self)
		p.startDrawingContour()
		p.appendPath(gpu.PathVerb{Op: 3, Args: [6]float32{a[0].Float(), a[1].Float(), a[2].Float(), a[3].Float(), a[4].Float(), a[5].Float()}})
		return vm.NullVal(), nil
	})
	for _, sig := range []string{"(" + androidPath + ")V", "(" + androidPath + "FF)V", "(" + androidPath + "Landroid/graphics/Matrix;)V"} {
		v.RegisterNative(androidPath, "addPath", sig, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if a[0].Ref == nil || len(a) == 2 && a[1].Ref == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Path source or Matrix")
			}
			src, dst := getPath(a[0].Ref), getPath(self)
			start := len(dst.Verbs)
			dst.appendPath(src.Verbs...)
			if len(a) == 2 {
				transformVerbs(dst.Verbs[start:], affineOf(a[1].Ref))
			} else if len(a) == 3 {
				transformVerbs(dst.Verbs[start:], androidAffine{1, 0, float64(a[1].Float()), 0, 1, float64(a[2].Float())})
			}
			return vm.NullVal(), nil
		})
	}
	ccw := func(dir *vm.Object) bool { return dir.GetField("ordinal").Int() == 1 }
	rectArguments := func(a []vm.Val) (l, t, r, b float32, rest []vm.Val) {
		if a[0].Ref != nil {
			l, t, r, b = rectEdges(a[0].Ref)
			return l, t, r, b, a[1:]
		}
		return a[0].Float(), a[1].Float(), a[2].Float(), a[3].Float(), a[4:]
	}
	for _, sig := range []string{"(" + androidRectF + androidPathDirection + ")V", "(FFFF" + androidPathDirection + ")V"} {
		v.RegisterNative(androidPath, "addRect", sig, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if a[len(a)-1].Ref == nil || len(a) == 2 && a[0].Ref == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Path rectangle or direction")
			}
			l, t, r, b, rest := rectArguments(a)
			getPath(self).addPathRect(l, t, r, b, ccw(rest[0].Ref))
			return vm.NullVal(), nil
		})
		v.RegisterNative(androidPath, "addOval", sig, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if a[len(a)-1].Ref == nil || len(a) == 2 && a[0].Ref == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Path oval or direction")
			}
			l, t, r, b, rest := rectArguments(a)
			rx, ry := (r-l)/2, (b-t)/2
			getPath(self).addPathRoundRect(l, t, r, b, [8]float32{rx, ry, rx, ry, rx, ry, rx, ry}, ccw(rest[0].Ref))
			return vm.NullVal(), nil
		})
	}
	for _, sig := range []string{"(" + androidRectF + "FF" + androidPathDirection + ")V", "(FFFFFF" + androidPathDirection + ")V",
		"(" + androidRectF + "[F" + androidPathDirection + ")V", "(FFFF[F" + androidPathDirection + ")V"} {
		v.RegisterNative(androidPath, "addRoundRect", sig, func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if a[len(a)-1].Ref == nil || (len(a) == 3 || len(a) == 4) && a[0].Ref == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Path rectangle or direction")
			}
			l, t, r, b, rest := rectArguments(a)
			var radii [8]float32
			if len(rest) == 2 {
				if rest[0].Ref == nil {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Path corner radii")
				}
				raw := rest[0].Ref.Ints()
				if len(raw) < len(radii) {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", "Path corner radii")
				}
				for i := range radii {
					radii[i] = math.Float32frombits(uint32(raw[i]))
				}
			} else {
				rx, ry := rest[0].Float(), rest[1].Float()
				radii = [8]float32{rx, ry, rx, ry, rx, ry, rx, ry}
			}
			getPath(self).addPathRoundRect(l, t, r, b, radii, ccw(rest[len(rest)-1].Ref))
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(androidPath, "addCircle", "(FFF"+androidPathDirection+")V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[3].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "Path direction")
		}
		x, y, r := a[0].Float(), a[1].Float(), a[2].Float()
		if r > 0 {
			getPath(self).addPathRoundRect(x-r, y-r, x+r, y+r, [8]float32{r, r, r, r, r, r, r, r}, ccw(a[3].Ref))
		}
		return vm.NullVal(), nil
	})
}

func (p *pathData) appendPath(verbs ...gpu.PathVerb) {
	p.Verbs = append(p.Verbs, verbs...)
	p.canonicalFill = false
}

func (p *pathData) startDrawingContour() {
	if len(p.Verbs) == 0 {
		p.appendPath(gpu.PathVerb{Op: 0})
		return
	}
	if p.Verbs[len(p.Verbs)-1].Op != 4 {
		return
	}
	for i := len(p.Verbs) - 2; i >= 0; i-- {
		if p.Verbs[i].Op == 0 {
			p.appendPath(p.Verbs[i])
			return
		}
	}
	p.appendPath(gpu.PathVerb{Op: 0})
}

func transformVerbs(verbs []gpu.PathVerb, m androidAffine) {
	for i := range verbs {
		verb := &verbs[i]
		for j := 0; j < pathCoordCount(verb.Op); j += 2 {
			verb.Args[j], verb.Args[j+1] = m.point(verb.Args[j], verb.Args[j+1])
		}
	}
}

func (p *pathData) addPathRect(l, t, r, b float32, ccw bool) {
	corners := [4][2]float32{{l, t}, {r, t}, {r, b}, {l, b}}
	if ccw {
		corners[1], corners[3] = corners[3], corners[1]
	}
	for i, xy := range corners {
		p.appendPath(gpu.PathVerb{Op: uint8(min(i, 1)), Args: [6]float32{xy[0], xy[1]}})
	}
	p.appendPath(gpu.PathVerb{Op: 4})
}

func (p *pathData) addPathRoundRect(l, t, r, b float32, radii [8]float32, ccw bool) {
	if !(l < r && t < b) {
		return
	}
	for i := 0; i < len(radii); i += 2 {
		if radii[i] <= 0 || radii[i+1] <= 0 {
			radii[i], radii[i+1] = 0, 0
		}
	}
	if radii == [8]float32{} {
		p.addPathRect(l, t, r, b, ccw)
		return
	}
	// Scale all axes together if adjacent corner radii would overlap.
	sumRatio := func(span, a, b float32) float32 {
		if sum := a + b; sum > span {
			return span / sum
		}
		return 1
	}
	scale := min(sumRatio(r-l, radii[0], radii[2]), sumRatio(r-l, radii[4], radii[6]),
		sumRatio(b-t, radii[3], radii[5]), sumRatio(b-t, radii[7], radii[1]))
	for i := range radii {
		radii[i] *= scale
	}
	lx, ly, rx, ry := radii[0], radii[1], radii[2], radii[3]
	bx, by, cx, cy := radii[4], radii[5], radii[6], radii[7]
	const k = 0.5522847498307936 // Cubic control points for a quarter ellipse.
	verbs := [...]gpu.PathVerb{
		{Op: 0, Args: [6]float32{l + lx, t}},
		{Op: 1, Args: [6]float32{r - rx, t}},
		{Op: 3, Args: [6]float32{r - rx + k*rx, t, r, t + ry - k*ry, r, t + ry}},
		{Op: 1, Args: [6]float32{r, b - by}},
		{Op: 3, Args: [6]float32{r, b - by + k*by, r - bx + k*bx, b, r - bx, b}},
		{Op: 1, Args: [6]float32{l + cx, b}},
		{Op: 3, Args: [6]float32{l + cx - k*cx, b, l, b - cy + k*cy, l, b - cy}},
		{Op: 1, Args: [6]float32{l, t + ly}},
		{Op: 3, Args: [6]float32{l, t + ly - k*ly, l + lx - k*lx, t, l + lx, t}},
	}
	if !ccw {
		p.Verbs = append(p.Verbs, verbs[:]...)
	} else {
		p.Verbs = append(p.Verbs, verbs[0])
		for i := len(verbs) - 1; i > 0; i-- {
			previous := verbs[i-1]
			end := pathCoordCount(previous.Op) - 2
			x, y := previous.Args[end], previous.Args[end+1]
			if verb := verbs[i]; verb.Op == 3 {
				p.Verbs = append(p.Verbs, gpu.PathVerb{Op: 3, Args: [6]float32{verb.Args[2], verb.Args[3], verb.Args[0], verb.Args[1], x, y}})
			} else {
				p.Verbs = append(p.Verbs, gpu.PathVerb{Op: 1, Args: [6]float32{x, y}})
			}
		}
	}
	p.appendPath(gpu.PathVerb{Op: 4})
}
