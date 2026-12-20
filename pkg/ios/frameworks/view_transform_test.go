package frameworks

import (
	"math"
	"os"
	"testing"
)

func TestSDKViewTransforms(t *testing.T) {
	ipa := os.Getenv("WASMANY_IOS_TRANSFORMS_IPA")
	if ipa == "" {
		t.Skip("set WASMANY_IOS_TRANSFORMS_IPA to the IPA built by mobile/tests/transforms/ios/build.sh")
	}
	app, err := os.ReadFile(ipa)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPA(t, app, nil)
	assertStatus := func(want string) {
		t.Helper()
		if got := e.ExportUI().Root.Children[0].Text; got != want {
			t.Fatalf("status %q, want %q", got, want)
		}
	}
	assertStatus("Target 142,172")
	snapshot := e.ExportUI().Root
	outer := snapshot.Children[2]
	inner := outer.Children[0]
	probe := inner.Children[0]
	if outer.Transform == nil || math.Abs(outer.Transform[1]-1) > 1e-12 || inner.Transform == nil ||
		math.Abs(inner.Transform[1]+1) > 1e-12 || !probe.TouchEvents || outer.W != 240 || outer.H != 180 ||
		inner.X != 44 || inner.Y != 24 || probe.X != 14 || probe.Y != 16 {
		t.Fatalf("snapshot lost the transforms, touch eligibility or layout boxes: outer=%+v inner=%+v probe=%+v", outer, inner, probe)
	}

	updates := 0
	e.OnUIUpdate = func() { updates++ }
	e.DispatchTouch(0, 1, 182, 196)
	e.DispatchTouch(2, 1, 190, 192)
	assertStatus("Move 48,20 from 40,24")
	e.DispatchTouch(1, 1, 182, 196)
	assertStatus("Touch 40,24")
	if updates != 2 {
		t.Fatalf("wanted touch move and end to publish updates, got %d", updates)
	}

	move, _ := findTaskNode(snapshot, "UIButton", "Move")
	if move == nil || !e.TapView(move.Ptr) {
		t.Fatal("Move action not delivered")
	}
	assertStatus("Target 162,172")
	e.DispatchTouch(0, 2, 202, 196)
	e.DispatchTouch(1, 2, 202, 196)
	assertStatus("Touch 40,24")

	e.DispatchTouch(0, 3, 182, 196)
	e.DispatchTouch(2, 3, 252, 242)
	assertStatus("Move 90,70 from 20,24")
	e.DispatchTouch(1, 3, 252, 242)
	assertStatus("Touch 90,70")
	e.DispatchTouch(0, 4, 500, 200)
	e.DispatchTouch(1, 4, 182, 196)
	assertStatus("Touch 90,70")
}

func transformedCoordinates(t testing.TB) (*Env, uint64, uint64, uint64) {
	t.Helper()
	e, root, parent, child := layoutScene()
	rt := e.RT
	rt.CallObjC(parent, "addSubview:", child)
	rt.WriteRectRegs(60, 120, 240, 180)
	rt.CallObjC(parent, "setFrame:")
	rt.WriteRectRegs(7, 3, 240, 180)
	rt.CallObjC(parent, "setBounds:")
	rt.WriteRectRegs(27, 28, 80, 48)
	rt.CallObjC(child, "setFrame:")
	return e, root, parent, child
}

func TestViewTransformBoundsAndCoordinateConversion(t *testing.T) {
	e, root, parent, child := transformedCoordinates(t)
	rt := e.RT
	e.getView(parent).setAffineTransform(affineTransform{0, 1, -1, 0, 0, 0})
	rt.WriteRectRegs(0, 0, 80, 48)
	rt.CPU.X[2] = root
	const toRect = "convertRect:toView:"
	rt.LookupMethod(rt.Classes["UIView"], toRect).HostIMP(rt, child, toRect)
	x, y, w, h := rt.ReadRectRegs()
	if got := [4]float64{x, y, w, h}; got != [4]float64{197, 110, 48, 80} {
		t.Fatalf("rotated rect bounding box %v", got)
	}
	rt.WriteRectRegs(0, 0, 0, 0)
	if p := rt.CallCGSize(child, "convertPoint:toView:", root); p != [2]float64{245, 110} {
		t.Fatalf("rotated origin %v", p)
	}
	rt.WriteRectRegs(245, 110, 0, 0)
	if p := rt.CallCGSize(child, "convertPoint:fromView:", 0); p != [2]float64{} {
		t.Fatalf("inverse point %v", p)
	}

	// Table content coordinates are scrolled before applying the transform.
	e.getView(parent).table = &tableView{offset: 42}
	rt.WriteRectRegs(0, 0, 0, 0)
	if p := rt.CallCGSize(child, "convertPoint:toView:", root); p != [2]float64{287, 110} {
		t.Fatalf("rotated scroll offset %v", p)
	}
}

func TestCGAffineTransformABI(t *testing.T) {
	e, _, view, _ := layoutScene()
	rt := e.RT
	result := rt.Mem.Calloc(6, 8)
	rotation := rt.Mem.Calloc(6, 8)
	check := func(want affineTransform) {
		t.Helper()
		got := readAffine(rt, result)
		for i := range got {
			if math.Abs(got[i]-want[i]) > 1e-12 {
				t.Fatalf("transform %v, want %v", got, want)
			}
		}
	}
	call := func(name string, dst uint64, args ...uint64) {
		t.Helper()
		f := rt.SymbolHandlers[name]
		if f == nil {
			t.Fatalf("missing native shim %s", name)
		}
		rt.CPU.X[8] = dst
		for i, arg := range args {
			rt.CPU.X[i] = arg
		}
		f(rt)
	}
	rt.CPU.SetD(0, math.Pi/2)
	call("_CGAffineTransformMakeRotation", rotation)
	rt.CPU.SetD(0, 10)
	rt.CPU.SetD(1, 20)
	call("_CGAffineTransformMakeTranslation", result)
	call("_CGAffineTransformConcat", result, result, rotation)
	check(affineTransform{0, 1, -1, 0, -20, 10})
	call("_CGAffineTransformInvert", result, result)
	check(affineTransform{0, -1, 1, 0, -10, -20})
	rt.CallObjC(view, "setTransform:", result)
	rt.CPU.X[8] = result
	rt.CallObjC(view, "transform")
	check(affineTransform{0, -1, 1, 0, -10, -20})
	rt.WriteRectRegs(2, 3, 0, 0)
	call("_CGPointApplyAffineTransform", 0, rotation)
	if x, y := rt.CPU.GetD(0), rt.CPU.GetD(1); math.Abs(x+3) > 1e-12 || math.Abs(y-2) > 1e-12 {
		t.Fatalf("CGPoint result %g,%g", x, y)
	}
}

func TestTransformedHitTestPaintOrder(t *testing.T) {
	e, root, parent, child := transformedCoordinates(t)
	rt := e.RT
	e.getView(parent).setAffineTransform(affineTransform{0, 1, -1, 0, 0, 0})
	front := rt.AllocHostObj("UIView", nil)
	e.getView(front).Frame = e.getView(child).Frame
	rt.CallObjC(parent, "addSubview:", front)
	assertHit := func(want uint64) {
		t.Helper()
		if got := e.hitTestView(e.getView(root), 230, 140, 0); got != want {
			t.Fatalf("hit %#x, want %#x", got, want)
		}
	}
	assertHit(front)
	e.getView(front).Alpha = 0
	assertHit(child)
	e.getView(child).setAffineTransform(affineTransform{0, 0, 0, 1, 0, 0})
	assertHit(parent)
}

func BenchmarkViewCoordinateConversion(b *testing.B) {
	for _, rotated := range []bool{false, true} {
		name := "translation"
		if rotated {
			name = "rotation"
		}
		b.Run(name, func(b *testing.B) {
			e, root, parent, child := transformedCoordinates(b)
			if rotated {
				e.getView(parent).setAffineTransform(affineRotation(math.Pi / 4))
			}
			sel := e.RT.LookupMethod(e.RT.Classes["UIView"], "convertPoint:toView:")
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				e.RT.WriteRectRegs(2, 3, 0, 0)
				e.RT.CPU.X[2] = root
				sel.HostIMP(e.RT, child, "convertPoint:toView:")
			}
		})
	}
}
