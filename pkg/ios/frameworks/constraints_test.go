package frameworks

import (
	"testing"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func layoutScene() (*Env, uint64, uint64, uint64) {
	m := mem.New()
	rt := objc.New(m)
	rt.CPU = arm64.New(m, nil)
	e := NewEnv(rt, NewVFS(""))
	root := rt.AllocHostObj("UIWindow", nil)
	a, b := rt.AllocHostObj("UIView", nil), rt.AllocHostObj("UIView", nil)
	e.KeyWindow = root
	rt.WriteRectRegs(0, 0, 400, 800)
	rt.CallObjC(root, "initWithFrame:")
	rt.CallObjC(root, "addSubview:", a)
	rt.CallObjC(root, "addSubview:", b)
	return e, root, a, b
}

func TestLayoutAnchorLifecycle(t *testing.T) {
	e, root, a, b := layoutScene()
	rt := e.RT
	msg := rt.CallObjC
	equal := func(view uint64, attr string, other uint64, to string, n float64) uint64 {
		rt.CPU.SetD(0, n)
		return msg(msg(view, attr+"Anchor"), "constraintEqualToAnchor:constant:", msg(other, to+"Anchor"))
	}
	guide := msg(root, "safeAreaLayoutGuide")
	left := equal(a, "leading", root, "leading", 16)
	rt.CPU.SetD(0, 0.5)
	ratio := msg(msg(a, "heightAnchor"), "constraintEqualToAnchor:multiplier:", msg(a, "widthAnchor"))
	group := e.MakeNSArray([]uint64{
		equal(b, "top", a, "bottom", 8), equal(b, "centerX", a, "centerX", 0),
		equal(b, "width", a, "width", -20), equal(b, "bottom", guide, "bottom", 0),
		left, ratio, equal(a, "top", guide, "top", 3), equal(a, "trailing", root, "trailing", -16),
	})
	class := rt.Classes["NSLayoutConstraint"].Addr
	msg(class, "activateConstraints:", group)
	msg(root, "layoutIfNeeded")
	check := func(ptr uint64, want [4]float64) {
		t.Helper()
		v := e.getView(ptr)
		if v.Frame != want || v.Bounds[2] != want[2] || v.Bounds[3] != want[3] {
			t.Fatalf("frame=%v bounds=%v want=%v", v.Frame, v.Bounds, want)
		}
	}
	check(a, [4]float64{16, 50, 368, 184})
	check(b, [4]float64{26, 242, 348, 524})
	rt.WriteRectRegs(0, 0, 800, 600)
	msg(root, "setFrame:")
	rt.CPU.SetD(0, 24)
	msg(left, "setConstant:")
	snap := e.ExportUI()
	check(a, [4]float64{24, 50, 760, 380})
	check(b, [4]float64{34, 438, 740, 128})
	if snap.Root.Children[1].Y != 438 {
		t.Fatal("stale browser frame")
	}
	msg(a, "removeFromSuperview")
	if msg(left, "isActive") != 0 || msg(ratio, "isActive") != 1 {
		t.Fatal("incorrect constraint ownership")
	}
	msg(class, "deactivateConstraints:", group)
	if msg(ratio, "isActive") != 0 || len(e.ReadNSArray(msg(root, "constraints"))) != 0 {
		t.Fatal("group still active")
	}
}

func TestNestedConstraints(t *testing.T) {
	e, root, a, b := layoutScene()
	rt := e.RT
	msg := rt.CallObjC
	msg(a, "addSubview:", b)
	rt.CPU.SetD(0, 200)
	width := msg(msg(a, "widthAnchor"), "constraintEqualToConstant:")
	msg(a, "addConstraint:", width)
	rt.CPU.SetD(0, 0.5)
	rt.CPU.SetD(1, -5)
	w := msg(msg(b, "widthAnchor"), "constraintEqualToAnchor:multiplier:constant:", msg(a, "widthAnchor"))
	rt.CPU.SetS(0, 750)
	msg(w, "setPriority:")
	msg(w, "setActive:", 1)
	rt.CPU.SetD(0, 100)
	minWidth := msg(msg(b, "widthAnchor"), "constraintGreaterThanOrEqualToConstant:")
	msg(minWidth, "setActive:", 1)
	msg(root, "layoutIfNeeded")
	if got := e.getView(b).Frame[2]; got != 100 {
		t.Fatalf("min width %v", got)
	}
	msg(b, "removeConstraint:", minWidth)
	msg(root, "layoutIfNeeded")
	if got := e.getView(b).Frame[2]; got != 95 {
		t.Fatalf("multiplier %v", got)
	}
	rt.CPU.SetD(0, 300)
	msg(width, "setConstant:")
	msg(root, "layoutIfNeeded")
	if got := e.getView(b).Frame[2]; got != 145 {
		t.Fatalf("stale nested width %v", got)
	}
}

func BenchmarkLayoutUnchanged(b *testing.B) {
	e, root, a, _ := layoutScene()
	rt := e.RT
	rt.CPU.SetD(0, 20)
	c := rt.CallObjC(rt.CallObjC(a, "widthAnchor"), "constraintEqualToConstant:")
	rt.CallObjC(c, "setActive:", 1)
	v := e.getView(root)
	e.layoutTree(v)
	if e.getView(a).Frame[2] != 20 {
		b.Fatal("incorrect layout")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		e.layoutTree(v)
	}
}
