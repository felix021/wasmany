package frameworks

import (
	"os"
	"testing"
)

type crossLayoutScene struct {
	*Env
	root, left, right, leftInner, rightInner, label, field uint64
	gap, top, trailing, innerWidth, labelLeft              uint64
}

func newCrossLayoutScene() *crossLayoutScene {
	e, root, left, right := layoutScene()
	rt := e.RT
	s := &crossLayoutScene{Env: e, root: root, left: left, right: right}
	add := func(parent uint64, class string) uint64 {
		view := rt.AllocHostObj(class, nil)
		rt.CallObjC(parent, "addSubview:", view)
		return view
	}
	s.leftInner = add(left, "UIView")
	s.rightInner = add(right, "UIView")
	s.label = add(s.leftInner, "UILabel")
	s.field = add(s.rightInner, "UITextField")
	rt.CallObjC(s.label, "setText:", rt.MakeNSString("Name"))
	rt.CallObjC(s.field, "setText:", rt.MakeNSString("Taylor"))
	rt.WriteRectRegs(20, 60, 150, 100)
	rt.CallObjC(left, "setFrame:")
	rt.WriteRectRegs(210, 110, 140, 140)
	rt.CallObjC(right, "setFrame:")
	activate := func(v uint64, attr string, other uint64, to string, constant float64) uint64 {
		a := rt.CallObjC(v, attr+"Anchor")
		rt.CPU.SetD(0, constant)
		var c uint64
		if other == 0 {
			c = rt.CallObjC(a, "constraintEqualToConstant:")
		} else {
			c = rt.CallObjC(a, "constraintEqualToAnchor:constant:", rt.CallObjC(other, to+"Anchor"))
		}
		rt.CallObjC(c, "setActive:", 1)
		return c
	}
	activate(s.leftInner, "leading", left, "leading", 10)
	activate(s.leftInner, "top", left, "top", 8)
	s.innerWidth = activate(s.leftInner, "width", 0, "", 100)
	activate(s.leftInner, "height", 0, "", 64)
	activate(s.rightInner, "leading", right, "leading", 13)
	activate(s.rightInner, "top", right, "top", 6)
	activate(s.rightInner, "width", 0, "", 114)
	activate(s.rightInner, "height", 0, "", 64)
	s.labelLeft = activate(s.label, "leading", s.leftInner, "leading", 3)
	activate(s.label, "top", s.leftInner, "top", 4)
	activate(s.label, "width", 0, "", 70)
	activate(s.label, "height", 0, "", 20)
	s.gap = activate(s.field, "leading", s.label, "trailing", 125)
	s.top = activate(s.field, "top", s.label, "top", 54)
	s.trailing = activate(s.field, "trailing", root, "trailing", -20)
	activate(s.field, "height", 0, "", 32)
	e.layoutTree(e.getView(root))
	return s
}

func (s *crossLayoutScene) checkField(t *testing.T, want [4]float64) {
	t.Helper()
	v := s.getView(s.field)
	if v.Frame != want || v.Bounds[2] != want[2] || v.Bounds[3] != want[3] {
		t.Fatalf("local field frame %v and bounds %v, want %v", v.Frame, v.Bounds, want)
	}
}

func TestCrossHierarchyLayoutAndCoordinates(t *testing.T) {
	s := newCrossLayoutScene()
	rt := s.RT
	s.checkField(t, [4]float64{5, 10, 152, 32})
	root := s.getView(s.root)
	cache := root.layout
	if len(cache.covered) != 5 || root.crossConstraints != 3 {
		t.Fatalf("unexpected layout scope: covered=%v cross=%d", cache.covered, root.crossConstraints)
	}

	rt.CPU.SetD(0, 135)
	rt.CallObjC(s.gap, "setConstant:")
	rt.WriteRectRegs(205, 100, 140, 140)
	rt.CallObjC(s.right, "setFrame:")
	rt.WriteRectRegs(7, 11, 114, 64)
	rt.CallObjC(s.rightInner, "setBounds:")
	rt.CallObjC(s.rightInner, "layoutIfNeeded")
	s.checkField(t, [4]float64{27, 31, 142, 32})
	if root.layout != cache {
		t.Fatal("numeric reflow invalidated the compiled constraint scope")
	}
	snap := s.ExportUI()
	field, _ := findTaskNode(snap.Root, "UITextField", "Taylor")
	if field == nil || field.X != 20 || field.Y != 20 {
		t.Fatalf("snapshot did not account for bounds origin: %+v", field)
	}
	rt.WriteRectRegs(0, 0, 0, 0)
	if pt := rt.CallCGSize(s.field, "convertPoint:toView:", s.label); pt != [2]float64{205, 54} {
		t.Fatalf("point in label coordinates %v", pt)
	}
	rt.WriteRectRegs(205, 54, 0, 0)
	if pt := rt.CallCGSize(s.field, "convertPoint:fromView:", s.label); pt != [2]float64{} {
		t.Fatalf("round trip point %v", pt)
	}
	rt.WriteRectRegs(0, 0, 0, 0)
	if pt := rt.CallCGSize(s.field, "convertPoint:toView:", 0); pt != [2]float64{238, 126} {
		t.Fatalf("point in window coordinates %v", pt)
	}

	// A strong width bound takes precedence over a weak cross-layer edge.
	rt.CPU.SetS(0, 750)
	rt.CallObjC(s.trailing, "setPriority:")
	rt.CPU.SetD(0, 155)
	bound := rt.CallObjC(rt.CallObjC(s.field, "widthAnchor"), "constraintGreaterThanOrEqualToConstant:")
	rt.CallObjC(bound, "setActive:", 1)
	s.ExportUI()
	s.checkField(t, [4]float64{27, 31, 155, 32})
	rt.CallObjC(bound, "setActive:", 0)
	s.ExportUI()
	s.checkField(t, [4]float64{27, 31, 142, 32})
}

func TestCrossHierarchyReparentAndLifecycle(t *testing.T) {
	s := newCrossLayoutScene()
	rt := s.RT
	rt.CallObjC(s.right, "addSubview:", s.leftInner)
	for _, ptr := range []uint64{s.gap, s.top} {
		if rt.CallObjC(ptr, "isActive") != 0 {
			t.Fatal("cross-subtree constraint survived reparenting")
		}
	}
	for _, ptr := range []uint64{s.trailing, s.innerWidth, s.labelLeft} {
		if rt.CallObjC(ptr, "isActive") != 1 {
			t.Fatal("unaffected constraint was removed")
		}
	}
	rt.CPU.SetD(0, 5)
	rt.CallObjC(s.gap, "setConstant:")
	rt.CallObjC(s.gap, "setActive:", 1)
	rt.CallObjC(s.top, "setActive:", 1)
	if owner := rt.GetHostObj(s.gap).Data.(*layoutConstraint).owner; owner == nil || owner.Ptr != s.right {
		t.Fatalf("reattached constraint owner %+v", owner)
	}
	s.ExportUI()
	s.checkField(t, [4]float64{75, 60, 82, 32})
	rt.CallObjC(s.leftInner, "removeFromSuperview")
	rt.CallObjC(s.gap, "setActive:", 1)
	if rt.CallObjC(s.gap, "isActive") != 0 {
		t.Fatal("accepted a constraint with no common ancestor")
	}
}

func TestSDKCrossHierarchyForm(t *testing.T) {
	path := os.Getenv("WASMANY_CROSS_LAYOUT_IPA")
	if path == "" {
		t.Skip("set WASMANY_CROSS_LAYOUT_IPA to the IPA built by mobile/tests/cross-layout/build.sh")
	}
	app, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPA(t, app, nil)
	snapshot := e.ExportUI().Root
	label, _ := findTaskNode(snapshot, "UILabel", "Field 180,112 width 170")
	field, _ := findTaskNode(snapshot, "UITextField", "Taylor")
	button, _ := findTaskNode(snapshot, "UIButton", "Reflow")
	if label == nil || field == nil || button == nil || field.X != 18 || field.Y != 4 || field.W != 170 || field.H != 32 {
		t.Fatalf("incorrect initial SDK layout: status=%q field=%+v", snapshot.Children[0].Text, field)
	}
	if !e.EditText(field.Ptr, "change", "Edited name") || !e.TapView(button.Ptr) {
		t.Fatal("SDK editor or reflow button did not respond")
	}
	snapshot = e.ExportUI().Root
	label, _ = findTaskNode(snapshot, "UILabel", "Field 200,130 width 150")
	updated, _ := findTaskNode(snapshot, "UITextField", "Edited name")
	if label == nil || updated == nil || updated.Ptr != field.Ptr || updated.X != 6 || updated.Y != 22 || updated.W != 150 {
		t.Fatalf("incorrect SDK reflow: status=%q field=%+v", snapshot.Children[0].Text, updated)
	}
}

func BenchmarkCrossHierarchyLayout(b *testing.B) {
	for _, reflow := range []bool{false, true} {
		name := "cached"
		if reflow {
			name = "constantChange"
		}
		b.Run(name, func(b *testing.B) {
			s := newCrossLayoutScene()
			root := s.getView(s.root)
			c := s.RT.GetHostObj(s.gap).Data.(*layoutConstraint)
			b.ReportAllocs()
			b.ResetTimer()
			for i := range b.N {
				if reflow {
					c.constant = float64(125 + i%2)
					s.invalidateConstraintValues(c.owner)
				}
				s.layoutTree(root)
			}
		})
	}
}
