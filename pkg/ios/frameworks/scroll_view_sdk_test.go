package frameworks

import (
	"os"
	"testing"
)

func TestSDKScrollView(t *testing.T) {
	name := os.Getenv("WASMANY_IOS_SCROLL_VIEW_IPA")
	if name == "" {
		t.Skip("build mobile/tests/scroll-view/ios and set WASMANY_IOS_SCROLL_VIEW_IPA")
	}
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPAWithVFS(t, data, nil, NewVFS(""))
	t.Cleanup(e.CloseSQLite)
	root := e.ExportUI().Root
	scroll, _ := findTaskNode(root, "UIScrollView", "")
	button, _ := findTaskNode(root, "UIButton", "Jump")
	check := func(x, y float64, status string) {
		t.Helper()
		root := e.ExportUI().Root
		got, _ := findTaskNode(root, "UIScrollView", "")
		label, _ := findTaskNode(root, "UILabel", status)
		if got == nil || got.Scroll == nil || got.Scroll.Offset != [2]float64{x, y} ||
			got.Scroll.Size != [2]float64{640, 800} || got.Scroll.Min != [2]float64{-17, -11} ||
			got.Scroll.Max != [2]float64{449, 663} || label == nil {
			t.Fatalf("expected scroll (%g,%g) and %q, got %+v and %v", x, y, status, got, label)
		}
		if len(got.Children) != 1 || got.Children[0].X != 390 || got.Children[0].Y != 530 {
			t.Fatalf("scroll children must retain content coordinates: %+v", got.Children)
		}
	}
	check(-17, -11, "Offset -17,-11")
	if label, _ := findTaskNode(root, "UILabel", "Insets 11,17,23,29"); label == nil {
		t.Fatal("SDK inset getters or adjusted-inset delegate callback failed")
	}
	if button == nil || !e.TapView(button.Ptr) {
		t.Fatal("Jump button unavailable")
	}
	check(279, 423, "Offset 279,423")
	if !e.ScrollIOSView(scroll.Ptr, 270, 450) {
		t.Fatal("user scroll rejected")
	}
	check(270, 450, "Offset 270,450")
	if !e.ScrollIOSView(scroll.Ptr, 1000, 1000) {
		t.Fatal("trailing user scroll rejected")
	}
	check(449, 663, "Offset 449,663")
	if !e.ScrollIOSView(scroll.Ptr, -1000, -1000) {
		t.Fatal("leading user scroll rejected")
	}
	check(-17, -11, "Offset -17,-11")
	rt := e.RT
	rt.CallObjC(scroll.Ptr, "setScrollEnabled:", 0)
	if e.ScrollIOSView(scroll.Ptr, 0, 0) {
		t.Fatal("disabled view accepted a user scroll")
	}
	rt.CPU.SetD(0, -27)
	rt.CPU.SetD(1, 25)
	rt.CallObjC(scroll.Ptr, "setContentOffset:animated:", 0)
	check(-27, 25, "Offset -27,25")
}
