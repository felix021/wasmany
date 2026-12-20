package frameworks

import (
	"os"
	"testing"
)

func sdkFlow(tb testing.TB) *Env {
	tb.Helper()
	path := os.Getenv("WASMANY_IOS_FLOW_IPA")
	if path == "" {
		tb.Skip("set WASMANY_IOS_FLOW_IPA to the IPA built by mobile/tests/flow/ios/build.sh")
	}
	app, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	return bootSDKIPA(tb, app, nil)
}

func TestSDKFlowLayoutSuperclassAndDecoration(t *testing.T) {
	e := sdkFlow(t)
	rt := e.RT
	screen := func(status, band, header, item string, x float64) *UISnapshotNode {
		t.Helper()
		snap := e.ExportUI()
		for _, label := range []string{status, band, header} {
			if node, _ := findTaskNode(snap.Root, "UILabel", label); node == nil {
				t.Fatalf("missing %q", label)
			}
		}
		grid, _ := findTaskNode(snap.Root, "UICollectionView", "")
		_, row := findTaskNode(grid, "UILabel", item)
		if row == nil || row.X != x || row.W != 300 || len(grid.Children) != 6 ||
			grid.Children[0].Class != "FlowBand" || grid.Children[0].TableRow != 0 {
			t.Fatalf("wrong grid geometry or decoration ordering, item %+v", row)
		}
		return grid
	}
	tap := func(title string) {
		t.Helper()
		node, _ := findTaskNode(e.ExportUI().Root, "UIButton", title)
		if node == nil || !e.TapView(node.Ptr) {
			t.Fatalf("cannot tap %q", title)
		}
	}
	const span = 44066
	grid := screen("Ready", "Band 0", "Header 0", "Flow 0:0", 28)
	if *grid.TableHeight != 10*span+16 {
		t.Fatalf("super content size with guest extension is %g", *grid.TableHeight)
	}
	tbl := e.getView(grid.Ptr).table
	layout, source := tbl.grid.ptr, tbl.source
	band := grid.Children[0].Ptr
	tap("Jump")
	grid = screen("Jumped with reuse", "Band 7", "Header 7", "Flow 7:0", 28)
	if grid.TableOffset != 7*span || grid.Children[0].Ptr != band {
		t.Fatalf("jump offset %g or reused band pointer %#x is incorrect", grid.TableOffset, grid.Children[0].Ptr)
	}
	_, before := findTaskNode(grid, "UILabel", "Flow 7:0")
	tap("Shift")
	grid = screen("Shifted", "Band 7", "Header 7", "Flow 7:0", 50)
	_, shifted := findTaskNode(grid, "UILabel", "Flow 7:0")
	if shifted.Ptr != before.Ptr || grid.Children[0].Ptr != band {
		t.Fatal("invalidating guest geometry replaced the visible cell or decoration")
	}
	_, row := findTaskNode(grid, "UILabel", "Flow 7:1")
	if row == nil || !e.TapTableRow(row.Ptr, row.TableRow) {
		t.Fatal("selection did not reach the shifted cell")
	}
	screen("Selected 7:1", "Band 7", "Header 7", "Flow 7:0", 50)

	// The offscreen item query falls back to the subclass's per-item override.
	target := tbl.itemPath(rt, tableIndex{9, 20})
	attrs := rt.CallObjC(grid.Ptr, "layoutAttributesForItemAtIndexPath:", target)
	if got := e.collectionAttributes(attrs); got == nil || got.frame[0] != 50 ||
		got.frame[1] != 9*span+42+20*44 {
		t.Fatalf("offscreen item attributes %+v", got)
	}
	for i := range 96 {
		e.ScrollTable(grid.Ptr, span*float64(i%10)+32)
	}
	tap("Top")
	screen("At top", "Band 0", "Header 0", "Flow 0:0", 50)
	if count := rt.CallObjC(source, "countRequests"); count != 10 {
		t.Fatalf("ordinary scrolling recalculated section counts, got %d queries", count)
	}
	if calls := rt.CallObjC(layout, "preparations"); calls != 2 {
		t.Fatalf("ordinary scrolling reran prepareLayout, got %d calls", calls)
	}
	if largest := rt.CallObjC(layout, "largestBaseQuery"); largest > 6 {
		t.Fatalf("super layout resolved %d attributes for a small viewport", largest)
	}
	if creations := rt.CallObjC(source, "decorationCreations"); creations > 2 {
		t.Fatalf("created %d decorations despite one visible section", creations)
	}
	if failures := rt.CallObjC(source, "geometryFailures"); failures != 0 {
		t.Fatalf("guest saw %d errors in class, geometry, or decoration type", failures)
	}
}

func BenchmarkSDKFlowLayoutSuperclassScroll(b *testing.B) {
	e := sdkFlow(b)
	grid, _ := findTaskNode(e.ExportUI().Root, "UICollectionView", "")
	if grid == nil {
		b.Fatal("missing collection view")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.ScrollTable(grid.Ptr, float64(i%10*44066+32))
	}
}
