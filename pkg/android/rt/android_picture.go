package rt

import (
	"math"
	"unicode/utf16"

	"github.com/felix021/wasmany/pkg/android/vm"
	"github.com/felix021/wasmany/pkg/gpu"
)

// pictureData is a recorded command list (android.graphics.Picture).
type pictureData struct {
	w, h     int32
	recorder *gpu.Canvas2D // non-nil between beginRecording and endRecording
	commands []byte
}

func pictureOf(o *vm.Object) *pictureData {
	if o == nil {
		return &pictureData{}
	}
	p, ok := o.Data.(*pictureData)
	if !ok {
		p = &pictureData{}
		o.Data = p
	}
	return p
}

func (p *pictureData) end() {
	if p.recorder != nil {
		p.commands, p.recorder = p.recorder.Recording(), nil
	}
}

// strokeCanvas hands the paint's caps and joins to the canvas before a stroke.
func strokeCanvas(c *gpu.Canvas2D, p *paintState) *gpu.Canvas2D {
	if p.Style != 0 || p.Cap != 0 {
		c.SetStroke(p.Cap, p.Join, p.Miter)
	}
	return c
}

// anyRectEdges reads a Rect (int fields) or a RectF (float fields).
func anyRectEdges(o *vm.Object) (l, t, r, b float32) {
	if o.Class != nil && o.Class.Descriptor == "Landroid/graphics/Rect;" {
		return float32(o.GetField("left").Int()), float32(o.GetField("top").Int()),
			float32(o.GetField("right").Int()), float32(o.GetField("bottom").Int())
	}
	return rectEdges(o)
}

// canvasOrder converts between the row-major Matrix and Canvas2D's a..f.
func (m androidAffine) canvasOrder() [6]float64 {
	return [6]float64{m[0], m[3], m[1], m[4], m[2], m[5]}
}

func affineFromCanvas(c [6]float64) androidAffine {
	return androidAffine{c[0], c[2], c[4], c[1], c[3], c[5]}
}

func (m androidAffine) inverse() (androidAffine, bool) {
	d := m[0]*m[4] - m[1]*m[3]
	if d == 0 || math.IsNaN(d) || math.IsInf(d, 0) {
		return m, false
	}
	return androidAffine{m[4] / d, -m[1] / d, (m[1]*m[5] - m[4]*m[2]) / d,
		-m[3] / d, m[0] / d, (m[3]*m[2] - m[0]*m[5]) / d}, true
}

func floatAt(o *vm.Object, i int) float64 {
	return float64(math.Float32frombits(uint32(o.Ints()[i])))
}

func npe(v *vm.VM, what string) (vm.Val, *vm.Object) {
	return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", what)
}

func registerMatrixValues(v *vm.VM) {
	const matrix = "Landroid/graphics/Matrix;"
	const fit = "Landroid/graphics/Matrix$ScaleToFit;"
	v.RegisterNative(matrix, "setValues", "([F)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return npe(v, "values")
		}
		if len(a[0].Ref.Ints()) < 9 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", "Matrix needs 9 values")
		}
		var m androidAffine // the perspective row is not representable here
		for i := range m {
			m[i] = floatAt(a[0].Ref, i)
		}
		storeAffine(s, m)
		return vm.NullVal(), nil
	})
	v.RegisterNative(matrix, "getValues", "([F)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return npe(v, "values")
		}
		out := a[0].Ref.Ints()
		if len(out) < 9 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", "Matrix needs 9 values")
		}
		m := affineOf(s)
		for i, x := range [9]float64{m[0], m[1], m[2], m[3], m[4], m[5], 0, 0, 1} {
			out[i] = int64(math.Float32bits(float32(x)))
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(matrix, "isIdentity", "()Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.BoolVal(affineOf(s) == affineOf(nil)), nil
	})
	v.RegisterNative(matrix, "mapVectors", "([F)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return npe(v, "vectors")
		}
		m := affineOf(s)
		m[2], m[5] = 0, 0
		out := a[0].Ref.Ints()
		for i := 0; i+1 < len(out); i += 2 {
			x, y := m.point(float32(floatAt(a[0].Ref, i)), float32(floatAt(a[0].Ref, i+1)))
			out[i], out[i+1] = int64(math.Float32bits(x)), int64(math.Float32bits(y))
		}
		return vm.NullVal(), nil
	})
	for _, sig := range []string{"(" + androidRectF + ")Z", "(" + androidRectF + androidRectF + ")Z"} {
		v.RegisterNative(matrix, "mapRect", sig, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			dst, src := a[0].Ref, a[len(a)-1].Ref
			if dst == nil || src == nil {
				return npe(v, "rect")
			}
			m := affineOf(s)
			l, t, r, b := rectEdges(src)
			x0, y0 := m.point(l, t)
			x1, y1 := x0, y0
			for _, p := range [3][2]float32{{r, t}, {l, b}, {r, b}} {
				x, y := m.point(p[0], p[1])
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
			setEdges(dst, x0, y0, x1, y1)
			return vm.BoolVal(m[1] == 0 && m[3] == 0 || m[0] == 0 && m[4] == 0), nil
		})
	}
	for _, name := range []string{"setSkew", "preSkew", "postSkew"} {
		result := "Z"
		if name == "setSkew" {
			result = "V"
		}
		skew := func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			n := androidAffine{1, float64(a[0].Float()), 0, float64(a[1].Float()), 1, 0}
			if len(a) == 4 {
				n[2], n[5] = -n[1]*float64(a[3].Float()), -n[3]*float64(a[2].Float())
			}
			switch name {
			case "preSkew":
				n = affineOf(s).mul(n)
			case "postSkew":
				n = n.mul(affineOf(s))
			}
			storeAffine(s, n)
			return vm.BoolVal(true), nil
		}
		v.RegisterNative(matrix, name, "(FF)"+result, skew)
		v.RegisterNative(matrix, name, "(FFFF)"+result, skew)
	}
	v.RegisterHostClass(fit, "Ljava/lang/Enum;")
	for i, name := range []string{"FILL", "START", "CENTER", "END"} {
		o := v.NewObject(fit)
		o.SetField("ordinal", vm.IntVal(int32(i)))
		o.SetField("name", vm.RefVal(v.NewString(name)))
		v.RegisterStaticField(fit, name, fit, vm.RefVal(o))
	}
	v.RegisterNative(matrix, "setRectToRect", "("+androidRectF+androidRectF+fit+")Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil || a[1].Ref == nil || a[2].Ref == nil {
			return npe(v, "setRectToRect")
		}
		l, t, r, b := rectEdges(a[0].Ref)
		dl, dt, dr, db := rectEdges(a[1].Ref)
		if l >= r || t >= b {
			storeAffine(s, affineOf(nil))
			return vm.BoolVal(false), nil
		}
		if dl >= dr || dt >= db {
			storeAffine(s, androidAffine{})
			return vm.BoolVal(false), nil
		}
		sx, sy := float64(dr-dl)/float64(r-l), float64(db-dt)/float64(b-t)
		var px, py float64
		if mode := a[2].Ref.GetField("ordinal").Int(); mode != 0 {
			k := min(sx, sy)
			align := float64(mode-1) / 2 // START 0, CENTER 1/2, END 1
			px, py = (float64(dr-dl)-k*float64(r-l))*align, (float64(db-dt)-k*float64(b-t))*align
			sx, sy = k, k
		}
		storeAffine(s, androidAffine{sx, 0, float64(dl) + px - sx*float64(l), 0, sy, float64(dt) + py - sy*float64(t)})
		return vm.BoolVal(true), nil
	})
}

// registerCanvasExtras adds Picture, the matrix and clip half of Canvas, and
// the Paint attributes that describe strokes.
func registerCanvasExtras(v *vm.VM, getC2D func(*vm.Object) *gpu.Canvas2D, getPaint func(*vm.Object) *paintState, getPath func(*vm.Object) *pathData) {
	const canvas = "Landroid/graphics/Canvas;"
	const picture = "Landroid/graphics/Picture;"
	const matrix = "Landroid/graphics/Matrix;"
	const paint = "Landroid/graphics/Paint;"
	const rect = "Landroid/graphics/Rect;"
	const regionOp = "Landroid/graphics/Region$Op;"
	const bitmap = "Landroid/graphics/Bitmap;"
	type native = func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object)

	registerMatrixValues(v)

	// Picture
	v.RegisterHostClass(picture, "Ljava/lang/Object;")
	v.RegisterNative(picture, "<init>", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		s.Data = &pictureData{}
		return vm.NullVal(), nil
	})
	v.RegisterNative(picture, "<init>", "("+picture+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		src := pictureOf(a[0].Ref)
		s.Data = &pictureData{w: src.w, h: src.h, commands: src.commands}
		return vm.NullVal(), nil
	})
	v.RegisterNative(picture, "beginRecording", "(II)"+canvas, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := pictureOf(s)
		if p.recorder != nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalStateException;", "Picture already recording, must call #endRecording()")
		}
		p.w, p.h, p.commands = a[0].Int(), a[1].Int(), nil
		p.recorder = getC2D(nil).NewRecorder(p.w, p.h)
		return vm.RefVal(v.NewObjectWithData(canvas, p.recorder)), nil
	})
	v.RegisterNative(picture, "endRecording", "()V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		pictureOf(s).end()
		return vm.NullVal(), nil
	})
	v.RegisterNative(picture, "getWidth", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(pictureOf(s).w), nil
	})
	v.RegisterNative(picture, "getHeight", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(pictureOf(s).h), nil
	})
	v.RegisterNative(picture, "draw", "("+canvas+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return npe(v, "canvas")
		}
		p := pictureOf(s)
		p.end()
		getC2D(a[0].Ref).Play(p.commands)
		return vm.NullVal(), nil
	})
	for _, sig := range []string{"(" + picture + ")V", "(" + picture + rect + ")V", "(" + picture + androidRectF + ")V"} {
		v.RegisterNative(canvas, "drawPicture", sig, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if a[0].Ref == nil || len(a) == 2 && a[1].Ref == nil {
				return npe(v, "drawPicture")
			}
			p, c := pictureOf(a[0].Ref), getC2D(s)
			p.end()
			if len(a) == 1 {
				c.Play(p.commands)
				return vm.NullVal(), nil
			}
			l, t, r, b := anyRectEdges(a[1].Ref)
			c.Save()
			c.Translate(l, t)
			if p.w > 0 && p.h > 0 {
				c.Scale((r-l)/float32(p.w), (b-t)/float32(p.h))
			}
			c.Play(p.commands)
			c.Restore()
			return vm.NullVal(), nil
		})
	}

	// Saves
	v.RegisterNative(canvas, "getSaveCount", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		return vm.IntVal(getC2D(s).SaveCount()), nil
	})
	v.RegisterNative(canvas, "restoreToCount", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Int() < 1 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "Underflow in restoreToCount - more restores than saves")
		}
		for c := getC2D(s); c.SaveCount() > a[0].Int(); {
			c.Restore()
		}
		return vm.NullVal(), nil
	})
	// The renderer has no offscreen layers: the content is drawn directly, so
	// a layer's own alpha or transfer mode has no effect.
	saveLayer := func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		c := getC2D(s)
		n := c.SaveCount()
		c.Save()
		return vm.IntVal(n), nil
	}
	for _, bounds := range []string{androidRectF, "FFFF"} {
		for _, flags := range []string{"", "I"} {
			v.RegisterNative(canvas, "saveLayer", "("+bounds+paint+flags+")I", saveLayer)
			v.RegisterNative(canvas, "saveLayerAlpha", "("+bounds+"I"+flags+")I", saveLayer)
		}
	}
	v.RegisterNative(canvas, "save", "(I)I", saveLayer)

	// Transform
	v.RegisterNative(canvas, "concat", "("+matrix+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref != nil {
			getC2D(s).Concat(affineOf(a[0].Ref).canvasOrder())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(canvas, "setMatrix", "("+matrix+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		c := getC2D(s)
		if inv, ok := affineFromCanvas(c.Matrix()).inverse(); ok {
			c.Concat(inv.mul(affineOf(a[0].Ref)).canvasOrder())
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(canvas, "getMatrix", "()"+matrix, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		m := v.NewObject(matrix)
		storeAffine(m, affineFromCanvas(getC2D(s).Matrix()))
		return vm.RefVal(m), nil
	})
	v.RegisterNative(canvas, "getMatrix", "("+matrix+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return npe(v, "matrix")
		}
		storeAffine(a[0].Ref, affineFromCanvas(getC2D(s).Matrix()))
		return vm.NullVal(), nil
	})
	v.RegisterNative(canvas, "rotate", "(FFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		c := getC2D(s)
		c.Translate(a[1].Float(), a[2].Float())
		c.Rotate(a[0].Float() * math.Pi / 180)
		c.Translate(-a[1].Float(), -a[2].Float())
		return vm.NullVal(), nil
	})
	v.RegisterNative(canvas, "scale", "(FFFF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		c := getC2D(s)
		c.Translate(a[2].Float(), a[3].Float())
		c.Scale(a[0].Float(), a[1].Float())
		c.Translate(-a[2].Float(), -a[3].Float())
		return vm.NullVal(), nil
	})
	v.RegisterNative(canvas, "skew", "(FF)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		getC2D(s).Concat([6]float64{1, float64(a[1].Float()), float64(a[0].Float()), 1, 0, 0})
		return vm.NullVal(), nil
	})

	// Clip. Only intersection exists on current Android versions; the other
	// Region.Op values need an app targeting API 27 or lower.
	visible := func(c *gpu.Canvas2D) vm.Val {
		l, t, r, b := c.ClipBounds()
		return vm.BoolVal(l < r && t < b)
	}
	intersects := func(op *vm.Object) bool {
		return op == nil || op.GetField("ordinal").Int() == 1
	}
	unsupportedOp := func(v *vm.VM) (vm.Val, *vm.Object) {
		return vm.NullVal(), v.NewThrowable("Ljava/lang/UnsupportedOperationException;", "Canvas clip supports Region.Op.INTERSECT only")
	}
	v.RegisterHostClass(regionOp, "Ljava/lang/Enum;")
	for i, name := range []string{"DIFFERENCE", "INTERSECT", "UNION", "XOR", "REVERSE_DIFFERENCE", "REPLACE"} {
		o := v.NewObject(regionOp)
		o.SetField("ordinal", vm.IntVal(int32(i)))
		o.SetField("name", vm.RefVal(v.NewString(name)))
		v.RegisterStaticField(regionOp, name, regionOp, vm.RefVal(o))
	}
	for _, kind := range []string{rect, androidRectF, "FFFF", "IIII"} {
		clip := func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			var l, t, r, b float32
			n := 4
			switch kind {
			case "FFFF":
				l, t, r, b = a[0].Float(), a[1].Float(), a[2].Float(), a[3].Float()
			case "IIII":
				l, t, r, b = float32(a[0].Int()), float32(a[1].Int()), float32(a[2].Int()), float32(a[3].Int())
			default:
				if a[0].Ref == nil {
					return npe(v, "clipRect")
				}
				l, t, r, b = anyRectEdges(a[0].Ref)
				n = 1
			}
			if len(a) > n && !intersects(a[n].Ref) {
				return unsupportedOp(v)
			}
			c := getC2D(s)
			c.ClipRect(l, t, max(r-l, 0), max(b-t, 0))
			return visible(c), nil
		}
		v.RegisterNative(canvas, "clipRect", "("+kind+")Z", clip)
		v.RegisterNative(canvas, "clipRect", "("+kind+regionOp+")Z", clip)
	}
	for _, sig := range []string{"(" + androidPath + ")Z", "(" + androidPath + regionOp + ")Z"} {
		v.RegisterNative(canvas, "clipPath", sig, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if a[0].Ref == nil {
				return npe(v, "clipPath")
			}
			if len(a) == 2 && !intersects(a[1].Ref) {
				return unsupportedOp(v)
			}
			p, c := getPath(a[0].Ref), getC2D(s)
			if p.fillType > pathEvenOdd {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/UnsupportedOperationException;", "Canvas.clipPath with an inverse fill type")
			}
			c.ClipPath(p.Verbs, p.fillType == pathEvenOdd && !p.canonicalFill)
			return visible(c), nil
		})
	}
	clipBounds := func(c *gpu.Canvas2D, dst *vm.Object) bool {
		l, t, r, b := c.ClipBounds()
		dst.SetField("left", vm.IntVal(int32(math.Floor(l))))
		dst.SetField("top", vm.IntVal(int32(math.Floor(t))))
		dst.SetField("right", vm.IntVal(int32(math.Ceil(r))))
		dst.SetField("bottom", vm.IntVal(int32(math.Ceil(b))))
		return l < r && t < b
	}
	v.RegisterNative(canvas, "getClipBounds", "()"+rect, func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		o := v.NewObject(rect)
		clipBounds(getC2D(s), o)
		return vm.RefVal(o), nil
	})
	v.RegisterNative(canvas, "getClipBounds", "("+rect+")Z", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return npe(v, "bounds")
		}
		return vm.BoolVal(clipBounds(getC2D(s), a[0].Ref)), nil
	})

	// Shapes taking rectangles
	for _, class := range []string{rect, androidRectF} {
		v.RegisterNative(canvas, "drawRect", "("+class+paint+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if a[0].Ref == nil {
				return npe(v, "rect")
			}
			p := getPaint(a[1].Ref)
			l, t, r, b := anyRectEdges(a[0].Ref)
			strokeCanvas(getC2D(s), p).DrawRect(l, t, r-l, b-t, p.drawColor(), p.Style == 1, p.StrokeWidth)
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(canvas, "drawOval", "("+androidRectF+paint+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return npe(v, "oval")
		}
		p := getPaint(a[1].Ref)
		l, t, r, b := rectEdges(a[0].Ref)
		getC2D(s).DrawOval(l, t, r-l, b-t, p.drawColor(), p.Style == 1, p.StrokeWidth)
		return vm.NullVal(), nil
	})
	v.RegisterNative(canvas, "drawArc", "("+androidRectF+"FFZ"+paint+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return npe(v, "oval")
		}
		p := getPaint(a[4].Ref)
		l, t, r, b := rectEdges(a[0].Ref)
		strokeCanvas(getC2D(s), p).DrawArc(l, t, r-l, b-t, a[1].Float(), a[2].Float(), a[3].Bool(), p.drawColor(), p.Style == 1, p.StrokeWidth)
		return vm.NullVal(), nil
	})
	v.RegisterNative(canvas, "drawText", "(Ljava/lang/CharSequence;IIFF"+paint+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return npe(v, "text")
		}
		text := utf16.Encode([]rune(v.GoString(a[0].Ref)))
		from, to := int(a[1].Int()), int(a[2].Int())
		if from < 0 || to < from || to > len(text) {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/IndexOutOfBoundsException;", "drawText range")
		}
		p := getPaint(a[5].Ref)
		getC2D(s).DrawText(string(utf16.Decode(text[from:to])), a[3].Float(), a[4].Float(), p.TextSize, p.drawColor(), p.TextAlign, p.Bold)
		return vm.NullVal(), nil
	})

	// Bitmaps through a rectangle or a matrix
	drawBitmap := func(c *gpu.Canvas2D, bd *bitmapData, src, dst [4]float32, p *vm.Object) {
		sw, sh := src[2]-src[0], src[3]-src[1]
		dw, dh := dst[2]-dst[0], dst[3]-dst[1]
		if sw <= 0 || sh <= 0 || dw <= 0 || dh <= 0 {
			return
		}
		if bd.GPUID == 0 {
			bd.GPUID = c.UploadBitmap(bd.W, bd.H, bd.RGBA)
		}
		alpha := float32(1)
		if p != nil {
			alpha = float32(getPaint(p).Alpha) / 255
		}
		c.DrawBitmap(bd.GPUID, src[0], src[1], sw, sh, dst[0], dst[1], dw, dh, alpha)
	}
	for _, class := range []string{rect, androidRectF} {
		v.RegisterNative(canvas, "drawBitmap", "("+bitmap+rect+class+paint+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if a[0].Ref == nil || a[2].Ref == nil {
				return npe(v, "drawBitmap")
			}
			if bd, ok := a[0].Ref.Data.(*bitmapData); ok && bd != nil {
				src := [4]float32{0, 0, float32(bd.W), float32(bd.H)}
				if a[1].Ref != nil {
					src[0], src[1], src[2], src[3] = anyRectEdges(a[1].Ref)
				}
				var dst [4]float32
				dst[0], dst[1], dst[2], dst[3] = anyRectEdges(a[2].Ref)
				drawBitmap(getC2D(s), bd, src, dst, a[3].Ref)
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterNative(canvas, "drawBitmap", "("+bitmap+matrix+paint+")V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return npe(v, "bitmap")
		}
		if bd, ok := a[0].Ref.Data.(*bitmapData); ok && bd != nil {
			c, full := getC2D(s), [4]float32{0, 0, float32(bd.W), float32(bd.H)}
			c.Save()
			c.Concat(affineOf(a[1].Ref).canvasOrder())
			drawBitmap(c, bd, full, full, a[2].Ref)
			c.Restore()
		}
		return vm.NullVal(), nil
	})

	// Paint
	const fakeBoldFlag = 0x20
	v.RegisterNative(paint, "setFlags", "(I)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPaint(s)
		p.Flags = a[0].Int()
		p.Bold = p.Flags&fakeBoldFlag != 0
		return vm.NullVal(), nil
	})
	v.RegisterNative(paint, "getFlags", "()I", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		p := getPaint(s)
		flags := p.Flags &^ fakeBoldFlag
		if p.Bold {
			flags |= fakeBoldFlag
		}
		return vm.IntVal(flags), nil
	})
	copyPaint := func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return npe(v, "paint")
		}
		src := *getPaint(a[0].Ref)
		*getPaint(s) = src
		for _, f := range []string{"_typeface", "_letterSpacing", "_skewX"} {
			s.SetField(f, a[0].Ref.GetField(f))
		}
		return vm.NullVal(), nil
	}
	v.RegisterNative(paint, "<init>", "("+paint+")V", copyPaint)
	v.RegisterNative(paint, "set", "("+paint+")V", copyPaint)
	enumSetter := func(field func(*paintState) *uint8) native {
		return func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if a[0].Ref == nil {
				return npe(v, "stroke attribute")
			}
			*field(getPaint(s)) = uint8(a[0].Ref.GetField("ordinal").Int())
			return vm.NullVal(), nil
		}
	}
	v.RegisterNative(paint, "setStrokeCap", "(Landroid/graphics/Paint$Cap;)V", enumSetter(func(p *paintState) *uint8 { return &p.Cap }))
	v.RegisterNative(paint, "setStrokeJoin", "(Landroid/graphics/Paint$Join;)V", enumSetter(func(p *paintState) *uint8 { return &p.Join }))
	v.RegisterNative(paint, "setStrokeMiter", "(F)V", func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		getPaint(s).Miter = a[0].Float()
		return vm.NullVal(), nil
	})
	// Rendering hints without a counterpart in the renderer.
	hint := func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil }
	v.RegisterNative(paint, "setHinting", "(I)V", hint)
	v.RegisterNative(paint, "setDither", "(Z)V", hint)
	v.RegisterNative(paint, "setFilterBitmap", "(Z)V", hint)

	hsvToColor := func(v *vm.VM, s *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		alpha, arr := uint32(255), a[len(a)-1].Ref
		if len(a) == 2 {
			alpha = uint32(a[0].Int()) & 255
		}
		if arr == nil {
			return npe(v, "hsv")
		}
		if len(arr.Ints()) < 3 {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/RuntimeException;", "3 components required for hsv")
		}
		h, sat, val := floatAt(arr, 0), floatAt(arr, 1), floatAt(arr, 2)
		if !(h >= 0 && h < 360) {
			h = 0
		}
		if math.IsNaN(sat) || sat < 0 {
			sat = 0
		} else if sat > 1 {
			sat = 1
		}
		if math.IsNaN(val) || val < 0 {
			val = 0
		} else if val > 1 {
			val = 1
		}
		channel := func(n float64) uint32 {
			k := math.Mod(n+h/60, 6)
			return uint32(math.Round(255 * (val - val*sat*max(0, min(k, 4-k, 1)))))
		}
		return vm.IntVal(int32(alpha<<24 | channel(5)<<16 | channel(3)<<8 | channel(1))), nil
	}
	v.RegisterNative("Landroid/graphics/Color;", "HSVToColor", "([F)I", hsvToColor)
	v.RegisterNative("Landroid/graphics/Color;", "HSVToColor", "(I[F)I", hsvToColor)
}
