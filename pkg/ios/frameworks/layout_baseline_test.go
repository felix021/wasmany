package frameworks

import (
	"math"
	"os"
	"testing"
)

func TestCrossHierarchyBaselineAliasAndPlainViewFallback(t *testing.T) {
	e, root, wrapper, marker := layoutScene()
	rt := e.RT
	msg := rt.CallObjC
	label := rt.AllocHostObj("UILabel", nil)
	msg(wrapper, "addSubview:", label)
	msg(label, "setTranslatesAutoresizingMaskIntoConstraints:", 0)
	msg(label, "setText:", rt.MakeNSString("A"))
	rt.CPU.SetD(0, 20)
	msg(label, "setFont:", msg(rt.Classes["UIFont"].Addr, "systemFontOfSize:"))
	rt.WriteRectRegs(15, 80, 200, 150)
	msg(wrapper, "setFrame:")
	rt.WriteRectRegs(0, 7, 200, 150)
	msg(wrapper, "setBounds:")
	rt.WriteRectRegs(220, 0, 10, 3)
	msg(marker, "setFrame:")

	constant := func(ptr uint64, name string, value float64) {
		anchor := msg(ptr, name+"Anchor")
		rt.CPU.SetD(0, value)
		msg(msg(anchor, "constraintEqualToConstant:"), "setActive:", 1)
	}
	constant(label, "width", 75)
	constant(label, "height", 40)
	constant(marker, "height", 3)
	labelTop, wrapperTop := msg(label, "topAnchor"), msg(wrapper, "topAnchor")
	rt.CPU.SetD(0, 18)
	msg(msg(labelTop, "constraintEqualToAnchor:constant:", wrapperTop), "setActive:", 1)

	rt.CPU.SetD(0, 1)
	rt.CPU.SetD(1, 0)
	constraint := msg(rt.Classes["NSLayoutConstraint"].Addr,
		"constraintWithItem:attribute:relatedBy:toItem:attribute:multiplier:constant:",
		marker, 11, 0, label, layoutLastBaseline)
	msg(constraint, "setActive:", 1)
	if msg(constraint, "isActive") == 0 {
		t.Fatal("legacy baseline attribute was rejected")
	}
	cacheRoot := e.getView(root)
	e.layoutTree(cacheRoot)
	if len(cacheRoot.layout.baselines) != 2 || cacheRoot.crossConstraints != 1 {
		t.Fatal("cross-hierarchy layout did not include the two baseline participants")
	}
	if y := e.getView(marker).Frame[1]; math.Abs(y-122) > 1e-7 {
		t.Fatalf("plain UIView bottom did not track the label baseline: marker y=%v", y)
	}
	cache := cacheRoot.layout
	msg(label, "setNumberOfLines:", 0)
	msg(label, "setText:", rt.MakeNSString("A\nB"))
	e.layoutTree(cacheRoot)
	if y := e.getView(marker).Frame[1]; math.Abs(y-134.5) > 1e-7 || cache != cacheRoot.layout {
		t.Fatalf("multiline text produced y=%v or rebuilt the constraint scope", y)
	}
}

func TestSDKLayoutBaselineForm(t *testing.T) {
	path := os.Getenv("WASMANY_IOS_LAYOUT_BASELINE_IPA")
	if path == "" {
		t.Skip("set WASMANY_IOS_LAYOUT_BASELINE_IPA to a file built by mobile/tests/layout-baseline/ios/build.sh")
	}
	app, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPA(t, app, nil)
	rt := e.RT
	check := func(rowStatus, detailStatus string, fieldY, buttonY, firstY, lastY float64) *UISnapshotNode {
		t.Helper()
		root := e.ExportUI().Root
		if root == nil {
			t.Fatal("missing SDK form window")
		}
		for _, status := range []string{rowStatus, detailStatus} {
			if node, _ := findTaskNode(root, "UILabel", status); node == nil {
				t.Fatalf("missing SDK status %q", status)
			}
		}
		field, _ := findTaskNode(root, "UITextField", "Taylor")
		button, _ := findTaskNode(root, "UIButton", "Done")
		if field == nil || button == nil || math.Abs(field.Y-fieldY) > 1e-7 || math.Abs(button.Y-buttonY) > 1e-7 {
			t.Fatalf("different text sizes were not baseline-aligned: field=%+v button=%+v", field, button)
		}
		for tag, want := range map[uint64]float64{101: firstY, 102: lastY} {
			marker := e.getView(rt.CallObjC(e.KeyWindow, "viewWithTag:", tag))
			if marker == nil || math.Abs(marker.Frame[1]-want) > 1e-7 {
				t.Fatalf("baseline marker %d is %+v, want y=%v", tag, marker, want)
			}
		}
		return root
	}
	tap := func(root *UISnapshotNode, name string) {
		t.Helper()
		button, _ := findTaskNode(root, "UIButton", name)
		if button == nil || !e.TapView(button.Ptr) {
			t.Fatalf("could not tap %q", name)
		}
	}
	root := check("Field 78.0  Button 69.0", "First 205.6  Last 205.6", 78, 69, 205.6, 205.6)
	tap(root, "Change text")
	root = check("Field 78.0  Button 69.0", "First 195.6  Last 215.6", 78, 69, 195.6, 215.6)
	tap(root, "Resize text")
	root = check("Field 88.0  Button 79.0", "First 193.4  Last 223.4", 88, 79, 193.4, 223.4)
	tap(root, "Narrow label")
	check("Field 88.0  Button 79.0", "First 178.4  Last 238.4", 88, 79, 178.4, 238.4)
}
