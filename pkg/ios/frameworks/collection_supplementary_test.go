package frameworks

import (
	"os"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestSDKCollectionSupplementary(t *testing.T) {
	path := os.Getenv("WASMANY_SUPPLEMENTARY_IPA")
	if path == "" {
		t.Skip("set WASMANY_SUPPLEMENTARY_IPA to the IPA built with mobile/tests/supplementary/build.sh")
	}
	app, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPA(t, app, nil)
	nodes := e.ExportUI().Root.Children
	grid := nodes[1]
	assertBand := func(class, caption string, top, height float64) *UISnapshotNode {
		t.Helper()
		for _, child := range grid.Children {
			if child.Class != class || len(child.Children) != 1 || child.Children[0].Text != caption {
				continue
			}
			if child.X != 0 || child.Y != top || child.W != 390 || child.H != height || child.TableRow != 0 {
				t.Fatalf("%s has frame (%g, %g, %g, %g), row %d", caption, child.X, child.Y, child.W, child.H, child.TableRow)
			}
			return child
		}
		t.Fatalf("missing %s at scroll offset %g", caption, grid.TableOffset)
		return nil
	}
	if nodes[0].Text != "Created H3 F2" || *grid.TableHeight != 115276 {
		t.Fatalf("unexpected initial status %q, extent %g", nodes[0].Text, *grid.TableHeight)
	}
	assertBand("HeaderBand", "Header 0", 0, 30)
	assertBand("FooterBand", "Footer 0", 132, 18)
	assertBand("HeaderBand", "Header 1", 150, 24)
	assertBand("FooterBand", "Footer 1", 190, 18)
	assertBand("HeaderBand", "Header 2", 208, 40)

	if !e.TapView(nodes[2].Ptr) {
		t.Fatal("Jump action failed")
	}
	nodes = e.ExportUI().Root.Children
	grid = nodes[1]
	if grid.TableOffset != 252 {
		t.Fatalf("centered scroll got %g", grid.TableOffset)
	}
	header := assertBand("HeaderBand", "Header 2", 252, 40)
	_, cell := findTaskNode(grid, "UILabel", "Tile 2 / 4")
	if cell == nil || cell.Y != 348 || !e.TapTableRow(cell.Ptr, cell.TableRow) ||
		e.ExportUI().Root.Children[0].Text != "Selected 2 / 4" {
		t.Fatal("scrolling with a pinned header lost the selected item")
	}
	if !e.TapView(nodes[3].Ptr) {
		t.Fatal("End action failed")
	}
	nodes = e.ExportUI().Root.Children
	grid = nodes[1]
	if grid.TableOffset != 115044 {
		t.Fatalf("end scroll got %g", grid.TableOffset)
	}
	if assertBand("HeaderBand", "Header 2", 115044, 40).Ptr != header.Ptr {
		t.Fatal("continuously visible header was rebound")
	}
	footer := assertBand("FooterBand", "Footer 2", 115258, 18)
	if nodes[0].Text != "Reused H0 F1" {
		t.Fatalf("footer did not reuse a registered footer view: %q", nodes[0].Text)
	}
	e.ScrollTable(grid.Ptr, 0)
	grid = e.ExportUI().Root.Children[1]
	assertBand("HeaderBand", "Header 0", 0, 30)
	first := assertBand("FooterBand", "Footer 0", 132, 18)
	second := assertBand("FooterBand", "Footer 1", 190, 18)
	if first.Ptr != footer.Ptr && second.Ptr != footer.Ptr {
		t.Fatal("recycled footer lost across sections")
	}
	if !e.TapView(nodes[3].Ptr) {
		t.Fatal("second End action failed")
	}
	if status := e.ExportUI().Root.Children[0].Text; !strings.HasPrefix(status, "Reused H2 ") {
		t.Fatalf("offscreen headers were not reused: %q", status)
	}
}

func TestHorizontalFlowSupplementaryGeometry(t *testing.T) {
	s := newSizedGridScene(t, [3]int{2, 0, 5000})
	rt := s.RT
	rt.CallObjC(s.layout, "setScrollDirection:", 1)
	rt.CallObjC(s.layout, "setSectionHeadersPinToVisibleBounds:", 1)
	rt.CallObjC(s.layout, "setSectionFootersPinToVisibleBounds:", 1)
	rt.CPU.SetD(0, 13)
	rt.CPU.SetD(1, 0)
	rt.CallObjC(s.layout, "setFooterReferenceSize:")
	sizeCalls := 0
	rt.AddMethod("SizedGrid", "collectionView:layout:referenceSizeForHeaderInSection:", func(rt *objc.Runtime, self uint64, sel string) {
		section := rt.CPU.X[4]
		if rt.CPU.X[2] != s.ptr || rt.CPU.X[3] != s.layout || section > 2 {
			t.Fatalf("invalid supplementary callback arguments: %v", rt.CPU.X[2:5])
		}
		sizeCalls++
		rt.CPU.SetD(0, float64(20+section*10))
		rt.CPU.SetD(1, 1)
	})
	rt.CallObjC(s.layout, "invalidateLayout")
	rt.CallObjC(s.ptr, "layoutIfNeeded")
	tbl := s.getView(s.ptr).table
	header := rt.Mem.Read64(rt.DataSymbols["_"+sectionHeaderKind])
	footer := rt.Mem.Read64(rt.DataSymbols["_"+sectionFooterKind])
	attrs := func(kind uint64, section int) *collectionAttributes {
		t.Helper()
		path := tbl.itemPath(rt, tableIndex{section, 0})
		ptr := rt.CallObjC(s.ptr, "layoutAttributesForSupplementaryElementOfKind:atIndexPath:", kind, path)
		a := s.collectionAttributes(ptr)
		if a == nil || a.kind != kind || a.path != path || a.zIndex <= 0 {
			t.Fatalf("missing or invalid supplementary attributes for section %d", section)
		}
		return a
	}
	if got := attrs(header, 0).frame; got != [4]float64{0, 0, 20, 140} {
		t.Fatalf("horizontal header frame %v", got)
	}
	if got := attrs(footer, 0).frame; got != [4]float64{162, 0, 13, 140} {
		t.Fatalf("horizontal footer frame %v", got)
	}
	if got := attrs(header, 1).frame; got != [4]float64{175, 0, 30, 140} {
		t.Fatalf("empty section header frame %v", got)
	}
	first := tbl.itemFrame(0, 0)
	if first[0] != 55 || sizeCalls != 3 {
		t.Fatalf("item geometry %v, size callbacks %d", first, sizeCalls)
	}
	s.ScrollTable(s.ptr, 850)
	if got := attrs(header, 2).frame; got != [4]float64{850, 0, 40, 140} {
		t.Fatalf("pinned header frame %v", got)
	}
	if got := attrs(footer, 2).frame; got != [4]float64{1057, 0, 13, 140} {
		t.Fatalf("pinned footer frame %v", got)
	}
	if sizeCalls != 3 {
		t.Fatalf("scroll recomputed section sizes %d times", sizeCalls)
	}
}

func TestSelfSizingFlowSupplementaryGeometry(t *testing.T) {
	s := newFittingGridScene(t, 4, false)
	rt := s.RT
	rt.CPU.SetD(0, 0)
	rt.CPU.SetD(1, 20)
	rt.CallObjC(s.layout, "setHeaderReferenceSize:")
	rt.CPU.SetD(0, 0)
	rt.CPU.SetD(1, 12)
	rt.CallObjC(s.layout, "setFooterReferenceSize:")
	list := s.getView(s.ptr).table
	assertFrame := func(kind string, section int, want [4]float64) {
		t.Helper()
		path := list.itemPath(rt, tableIndex{section, 0})
		name := rt.Mem.Read64(rt.DataSymbols["_"+kind])
		ptr := rt.CallObjC(s.layout, supplementaryAttributes, name, path)
		if attrs := s.collectionAttributes(ptr); attrs == nil || attrs.frame != want {
			t.Fatalf("%s section %d: got %+v want %v", kind, section, attrs, want)
		}
	}
	assertFrame(sectionFooterKind, 0, [4]float64{0, 166, 390, 12})
	assertFrame(sectionHeaderKind, 1, [4]float64{0, 178, 390, 20})
	assertFrame(sectionHeaderKind, 2, [4]float64{0, 226, 390, 20})
	s.expanded = true
	rt.CallObjC(list.rows[0], "setNeedsLayout")
	assertFrame(sectionFooterKind, 0, [4]float64{0, 218, 390, 12})
	assertFrame(sectionHeaderKind, 1, [4]float64{0, 230, 390, 20})
	assertFrame(sectionHeaderKind, 2, [4]float64{0, 278, 390, 20})
}

func TestCustomCollectionSupplementary(t *testing.T) {
	s := newCustomLayoutScene()
	rt := s.RT
	v := s.getView(s.ptr)
	list := v.table
	key := rt.MakeNSString("decoration label")
	kind := rt.MakeNSString("rail badge")
	rt.RegisterHostClass("RailBadge", "UICollectionReusableView")
	rt.CallObjC(s.ptr, "registerClass:forSupplementaryViewOfKind:withReuseIdentifier:", rt.Classes["RailBadge"].Addr, kind, key)
	var binds, reused, applied int
	rt.AddMethod("RailBadge", "prepareForReuse", func(rt *objc.Runtime, self uint64, sel string) { reused++ })
	rt.AddMethod("RailBadge", applyCollection, func(rt *objc.Runtime, self uint64, sel string) {
		a := s.collectionAttributes(rt.CPU.X[2])
		if a == nil || a.kind != kind || a.frame[2] != 18 {
			t.Fatal("guest supplementary attributes were not delivered to the view")
		}
		applied++
	})
	rt.AddMethod("RailItems", supplementaryViewSelector, func(rt *objc.Runtime, self uint64, sel string) {
		binds++
		rt.CPU.X[0] = rt.CallObjC(rt.CPU.X[2], "dequeueReusableSupplementaryViewOfKind:withReuseIdentifier:forIndexPath:", rt.CPU.X[3], key, rt.CPU.X[4])
	})
	makeBadge := func(path uint64) uint64 {
		a := rt.CallObjC(rt.Classes["UICollectionViewLayoutAttributes"].Addr, "layoutAttributesForSupplementaryViewOfKind:withIndexPath:", kind, path)
		data := s.collectionAttributes(a)
		data.frame = [4]float64{float64(rt.GetHostObj(path).Data.(tableIndex).row/5*128 + 4), 0, 18, 20}
		data.zIndex = 1
		return a
	}
	rt.AddMethod("Rail", collectionElements, func(rt *objc.Runtime, self uint64, sel string) {
		x, _, _, _ := rt.ReadRectRegs()
		i := int((x+4)/128) * 5
		path := list.itemPath(rt, tableIndex{0, i})
		cell := rt.CallObjC(self, collectionItem, path)
		rt.CPU.X[0] = s.MakeNSArray([]uint64{makeBadge(path), cell})
	})
	rt.AddMethod("Rail", supplementaryAttributes, func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = makeBadge(rt.CPU.X[3])
	})
	rt.CallObjC(s.layout, "invalidateLayout")
	rt.CallObjC(s.ptr, "layoutIfNeeded")
	path := list.itemPath(rt, tableIndex{0, 0})
	badge := rt.CallObjC(s.ptr, "supplementaryViewForElementKind:atIndexPath:", kind, path)
	if badge == 0 || len(v.Subviews) != 2 || v.Subviews[1] != badge || s.getView(badge).cell.path != 0 ||
		rt.CallObjC(badge, "reuseIdentifier") != key {
		t.Fatal("custom badge did not mount above the cell with its own identity")
	}
	visibles := s.ReadNSArray(rt.CallObjC(s.ptr, "visibleSupplementaryViewsOfKind:", kind))
	indexes := s.ReadNSArray(rt.CallObjC(s.ptr, "indexPathsForVisibleSupplementaryElementsOfKind:", kind))
	cells := s.ReadNSArray(rt.CallObjC(s.ptr, "visibleCells"))
	if len(visibles) != 1 || visibles[0] != badge || len(indexes) != 1 || indexes[0] != path || len(cells) != 1 ||
		cells[0] == badge || binds != 1 || reused != 0 || applied != 1 {
		t.Fatal("custom supplementary views polluted the visible cell APIs")
	}
	farPath := list.itemPath(rt, tableIndex{0, 5000})
	a := rt.CallObjC(s.ptr, "layoutAttributesForSupplementaryElementOfKind:atIndexPath:", kind, farPath)
	if rt.CallObjC(a, "representedElementCategory") != 1 || rt.CallObjC(a, "representedElementKind") != kind ||
		s.collectionAttributes(a).frame[0] != 128004 {
		t.Fatal("offscreen custom supplementary query dropped geometry or kind")
	}
	s.ScrollTable(s.ptr, 128004)
	if rt.CallObjC(s.ptr, "supplementaryViewForElementKind:atIndexPath:", kind, path) != 0 ||
		rt.CallObjC(s.ptr, "supplementaryViewForElementKind:atIndexPath:", kind, farPath) != badge ||
		binds != 2 || reused != 1 || applied != 2 {
		t.Fatalf("scroll did not reuse custom badge: binds=%d reuse=%d applied=%d", binds, reused, applied)
	}
}

func BenchmarkCollectionPinnedSupplementaryScroll(b *testing.B) {
	s := newGridScene()
	rt := s.RT
	layout := rt.CallObjC(s.ptr, "collectionViewLayout")
	rt.CallObjC(layout, "setSectionHeadersPinToVisibleBounds:", 1)
	rt.CPU.SetD(0, 20)
	rt.CPU.SetD(1, 0)
	rt.CallObjC(layout, "setHeaderReferenceSize:")
	kind := rt.Mem.Read64(rt.DataSymbols["_"+sectionHeaderKind])
	key := rt.MakeNSString("band")
	rt.CallObjC(s.ptr, "registerClass:forSupplementaryViewOfKind:withReuseIdentifier:", rt.Classes["UICollectionReusableView"].Addr, kind, key)
	rt.AddMethod("Tiles", supplementaryViewSelector, func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.CallObjC(rt.CPU.X[2], "dequeueReusableSupplementaryViewOfKind:withReuseIdentifier:forIndexPath:", rt.CPU.X[3], key, rt.CPU.X[4])
	})
	s.ScrollTable(s.ptr, 620)
	s.ScrollTable(s.ptr, 680)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.ScrollTable(s.ptr, float64(620+60*(i%2)))
	}
}
