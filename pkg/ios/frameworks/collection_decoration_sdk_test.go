package frameworks

import (
	"os"
	"testing"
)

func sdkDecoration(tb testing.TB) *Env {
	tb.Helper()
	path := os.Getenv("WASMANY_IOS_DECORATION_IPA")
	if path == "" {
		tb.Skip("set WASMANY_IOS_DECORATION_IPA to the IPA built by mobile/tests/decoration/ios/build.sh")
	}
	app, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	return bootSDKIPA(tb, app, nil)
}

func TestSDKCollectionDecorationAndDisplayLifecycle(t *testing.T) {
	e := sdkDecoration(t)
	rt := e.RT
	screen := func(status, band, header, item string) *UISnapshotNode {
		t.Helper()
		s := e.ExportUI()
		for _, label := range []string{status, band, header, item} {
			if node, _ := findTaskNode(s.Root, "UILabel", label); node == nil {
				t.Fatalf("missing %q", label)
			}
		}
		grid, _ := findTaskNode(s.Root, "UICollectionView", "")
		if grid == nil || len(grid.Children) != 6 || grid.Children[0].Class != "Band" ||
			grid.Children[0].TableRow != 0 || grid.Children[0].X != 8 || grid.Children[0].W != 374 ||
			grid.Children[len(grid.Children)-1].Class != "Heading" {
			t.Fatalf("unexpected decoration, cells or heading order: %+v", grid)
		}
		return grid
	}
	button := func(title string) *UIViewNode {
		t.Helper()
		btn, _ := findTaskNode(e.ExportUI().Root, "UIButton", title)
		if btn == nil {
			t.Fatal("missing button", title)
		}
		return e.getView(btn.Ptr)
	}
	tap := func(title string) {
		t.Helper()
		if !e.TapView(button(title).Ptr) {
			t.Fatal("cannot tap button", title)
		}
	}
	grid := screen("Ready", "Backdrop 0", "Heading 0", "Live 0:0 v0")
	band := grid.Children[0].Ptr
	list := e.getView(grid.Ptr).table
	owner := list.delegate
	layout := list.grid.ptr
	path := list.itemPath(rt, tableIndex{0, 0})
	attrs := rt.CallObjC(layout, decorationAttributes, rt.MakeNSString("SectionBand"), path)
	if rt.CallObjC(attrs, "representedElementCategory") != uint64(collectionDecorationElement) ||
		rt.CallObjC(rt.CallObjC(attrs, "copy"), "representedElementCategory") != uint64(collectionDecorationElement) {
		t.Fatal("decoration category was lost by creation or copying")
	}

	tap("Jump")
	current := screen("Jumped with reuse", "Backdrop 7", "Heading 7", "Live 7:0 v0")
	if current.Children[0].Ptr != band || current.TableOffset != 7*38036 {
		t.Fatalf("decorations were not reused or scroll offset was wrong, offset %g", current.TableOffset)
	}
	tap("Refresh")
	current = screen("Reloaded 7", "Backdrop 7", "Heading 7", "Live 7:0 v1")
	if current.Children[0].Ptr != band || *current.TableHeight != *grid.TableHeight+38 {
		t.Fatal("section reload did not update content size and reuse its decoration")
	}
	_, row := findTaskNode(e.ExportUI().Root, "UILabel", "Live 7:1 v1")
	if row == nil || !e.TapTableRow(row.Ptr, row.TableRow) {
		t.Fatal("cannot select cell over decoration")
	}
	screen("Selected 7:1", "Backdrop 7", "Heading 7", "Live 7:0 v1")

	for i := range 96 {
		e.ScrollTable(grid.Ptr, 38036*float64(i%12))
	}
	tap("Top")
	screen("At top", "Backdrop 0", "Heading 0", "Live 0:0 v0")
	if creations := rt.CallObjC(owner, "decorationCreations"); creations > 3 {
		t.Fatalf("created %d decorations for a viewport with at most two bands", creations)
	}
	if failures := rt.CallObjC(owner, "lifecycleFailures"); failures != 0 {
		t.Fatalf("guest reported %d out-of-order or duplicate display callbacks", failures)
	}
}

func BenchmarkSDKCollectionDecorationScroll(b *testing.B) {
	e := sdkDecoration(b)
	grid, _ := findTaskNode(e.ExportUI().Root, "UICollectionView", "")
	if grid == nil {
		b.Fatal("missing collection view")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.ScrollTable(grid.Ptr, 38036*float64(i%12))
	}
}
