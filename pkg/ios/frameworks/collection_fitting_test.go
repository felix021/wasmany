package frameworks

import (
	"os"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type fittingGridScene struct {
	*tableScene
	layout   uint64
	fitted   int
	expanded bool
}

func newFittingGridScene(tb testing.TB, count int, horizontal bool) *fittingGridScene {
	tb.Helper()
	e, root, _, _ := layoutScene()
	rt := e.RT
	s := &fittingGridScene{tableScene: &tableScene{Env: e, count: count}}
	rt.RegisterHostClass("FittingGrid", "UICollectionViewController")
	rt.RegisterHostClass("FittingTile", "UICollectionViewCell")
	key := rt.MakeNSString("tile")
	rt.AddMethod("FittingGrid", "numberOfSectionsInCollectionView:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 3
	})
	rt.AddMethod("FittingGrid", "collectionView:numberOfItemsInSection:", func(rt *objc.Runtime, self uint64, sel string) {
		var n int
		if rt.CPU.X[3] != 1 {
			n = s.count
		}
		rt.CPU.X[0] = uint64(n)
	})
	rt.AddMethod("FittingGrid", "collectionView:cellForItemAtIndexPath:", func(rt *objc.Runtime, self uint64, sel string) {
		s.requests++
		rt.CPU.X[0] = rt.CallObjC(rt.CPU.X[2], "dequeueReusableCellWithReuseIdentifier:forIndexPath:", key, rt.CPU.X[3])
	})
	rt.AddMethod("FittingGrid", "collectionView:didSelectItemAtIndexPath:", func(rt *objc.Runtime, self uint64, sel string) {
		s.selected = rt.GetHostObj(rt.CPU.X[3]).Data.(tableIndex)
	})
	rt.AddMethod("FittingTile", preferredAttributes, func(rt *objc.Runtime, self uint64, sel string) {
		s.fitted++
		ptr := rt.CPU.X[2]
		a := s.collectionAttributes(ptr)
		i := rt.GetHostObj(a.path).Data.(tableIndex).row
		if horizontal {
			size := [4][2]float64{{50, 25}, {80, 70}, {60, 45}, {20, 20}}[i%4]
			a.frame[2], a.frame[3] = size[0], size[1]
		} else if s.expanded && i == 0 {
			a.frame[3] = 96
		} else {
			a.frame[3] = [4]float64{36, 44, 76, 56}[i%4]
		}
		rt.CPU.X[0] = ptr
	})
	rt.AddMethod("FittingTile", "prepareForReuse", func(rt *objc.Runtime, self uint64, sel string) { s.reused++ })

	s.layout = rt.AllocHostObj("UICollectionViewFlowLayout", nil)
	if horizontal {
		rt.CallObjC(s.layout, "setScrollDirection:", 1)
		rt.WriteRectRegs(30, 50, 0, 0)
	} else {
		rt.WriteRectRegs(8, 10, 8, 10)
		rt.CallObjC(s.layout, "setSectionInset:")
		rt.WriteRectRegs(170, 50, 0, 0)
	}
	rt.CallObjC(s.layout, "setEstimatedItemSize:")
	vc := rt.CallObjC(rt.AllocHostObj("FittingGrid", nil), "initWithCollectionViewLayout:", s.layout)
	s.ptr = rt.CallObjC(vc, "collectionView")
	if horizontal {
		rt.WriteRectRegs(0, 0, 70, 120)
	} else {
		rt.WriteRectRegs(0, 0, 390, 240)
	}
	rt.CallObjC(s.ptr, "setFrame:")
	rt.CallObjC(s.ptr, "registerClass:forCellWithReuseIdentifier:", rt.Classes["FittingTile"].Addr, key)
	rt.CallObjC(root, "addSubview:", s.ptr)
	rt.CallObjC(s.ptr, "reloadData")
	return s
}

func TestCollectionFittingJumpCacheAndReuse(t *testing.T) {
	s := newFittingGridScene(t, 5000, false)
	rt := s.RT
	view := s.getView(s.ptr)
	grid := view.table
	if s.requests != 12 || s.fitted != 12 || grid.extent() != 300088 || grid.grid.frames != nil {
		t.Fatalf("initial requests=%d fittings=%d extent=%g", s.requests, s.fitted, grid.extent())
	}
	for i, want := range [][4]float64{{10, 12, 170, 36}, {210, 8, 170, 44}, {10, 62, 170, 76}, {210, 72, 170, 56}} {
		if got := s.getView(grid.rows[i]).Frame; got != want {
			t.Fatalf("frame %d = %v, want %v", i, got, want)
		}
	}
	first, stale := grid.rows[0], grid.path(rt, 0)
	target := rt.CallObjC(rt.Classes["NSIndexPath"].Addr, "indexPathForItem:inSection:", 0, 2)
	rt.CallObjC(s.ptr, "scrollToItemAtIndexPath:atScrollPosition:animated:", target, 1, 0)
	if frame := grid.itemFrame(5000, 0); grid.offset != frame[1] || s.reused == 0 || s.requests > 40 || s.fitted > 40 {
		t.Fatalf("jump frame=%v offset=%g reused=%d requests=%d fittings=%d", frame, grid.offset, s.reused, s.requests, s.fitted)
	}
	if s.TapTableRow(first, stale) || !s.TapTableRow(grid.rows[5000], grid.path(rt, 5000)) || s.selected != (tableIndex{2, 0}) {
		t.Fatal("selection did not follow the reused cell")
	}
	before := s.fitted
	s.ScrollTable(s.ptr, 0)
	s.ExportUI()
	if s.fitted != before {
		t.Fatalf("did not use cached sizes on return: %d -> %d", before, s.fitted)
	}
	first = grid.rows[0]
	s.expanded = true
	rt.CallObjC(first, "setNeedsLayout")
	s.ExportUI()
	if s.fitted != before+1 || s.getView(first).Frame != [4]float64{10, 8, 170, 96} || grid.offset != 0 {
		t.Fatalf("dirty cell fitted %d times, frame %v, offset %g", s.fitted-before, s.getView(first).Frame, grid.offset)
	}
	// The repeated fitting produces the same size but must restore the real frame.
	rt.CallObjC(first, "setNeedsLayout")
	s.ExportUI()
	if s.getView(first).Frame[3] != 96 {
		t.Fatal("fitting an unchanged item left the estimated frame applied")
	}
	before, requests := s.fitted, s.requests
	s.expanded = false
	rt.CallObjC(s.ptr, "reloadItemsAtIndexPaths:", s.MakeNSArray([]uint64{grid.path(rt, 0)}))
	if s.fitted != before+1 || s.requests < requests+1 || s.requests > requests+3 || grid.itemFrame(0, 0)[3] != 36 {
		t.Fatalf("selective reload fitted %d and requested %d", s.fitted-before, s.requests-requests)
	}
	s.expanded = true
	rt.WriteRectRegs(0, 0, 140, 240)
	rt.CallObjC(s.ptr, "setFrame:")
	s.ExportUI()
	if grid.grid.lanes != 1 || grid.itemFrame(0, 0)[2] != 120 || grid.itemFrame(0, 0)[3] != 96 {
		t.Fatalf("size after width change %v, lanes %d", grid.itemFrame(0, 0), grid.grid.lanes)
	}
	s.ScrollTable(s.ptr, 1e9)
	if grid.offset+240 != grid.extent() || grid.rows[9999] == 0 {
		t.Fatal("fitting last items displaced the bottom of the scroll view")
	}
}

func TestCollectionFittingHorizontalWrapping(t *testing.T) {
	s := newFittingGridScene(t, 4, true)
	rt := s.RT
	grid := s.getView(s.ptr).table
	if grid.extent() != 300 || grid.grid.frames == nil {
		t.Fatalf("initial extent=%g, wrapped items=%v", grid.extent(), grid.grid.frames)
	}
	for i, want := range [][4]float64{{15, 0, 50, 25}, {0, 50, 80, 70}, {90, 0, 60, 45}, {110, 100, 20, 20}} {
		if got := grid.itemFrame(i, 0); got != want {
			t.Fatalf("frame %d = %v, want %v", i, got, want)
		}
	}
	target := rt.CallObjC(rt.Classes["NSIndexPath"].Addr, "indexPathForItem:inSection:", 1, 2)
	rt.CallObjC(s.ptr, "scrollToItemAtIndexPath:atScrollPosition:animated:", target, 8, 0)
	if grid.offset != 150 {
		t.Fatalf("horizontal alignment got %g", grid.offset)
	}
	ptr := rt.CallObjC(s.ptr, "layoutAttributesForItemAtIndexPath:", target)
	if attrs := s.collectionAttributes(ptr); attrs == nil || attrs.frame != [4]float64{150, 50, 80, 70} {
		t.Fatalf("reported horizontal attributes %+v", attrs)
	}
	before := s.fitted
	rt.WriteRectRegs(0, 0, 0, 0)
	rt.CallObjC(s.layout, "setEstimatedItemSize:")
	s.ExportUI()
	if grid.grid.self != nil || grid.grid.frames != nil || s.fitted != before || grid.itemFrame(0, 0)[2] != 50 {
		t.Fatal("zero estimate did not restore fixed-size layout")
	}
}

func TestSDKCollectionFitting(t *testing.T) {
	path := os.Getenv("WASMANY_SELFSIZING_IPA")
	if path == "" {
		t.Skip("set WASMANY_SELFSIZING_IPA to the IPA built by mobile/tests/selfsizing/build.sh")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPA(t, data, nil)
	initial := e.ExportUI().Root.Children
	grid := initial[1]
	if initial[0].Text != "Created 12, fitted 12" || *grid.TableHeight != 300088 || len(grid.Children) != 12 {
		t.Fatalf("cold SDK layout status=%q height=%g cells=%d", initial[0].Text, *grid.TableHeight, len(grid.Children))
	}
	if !e.TapTableRow(grid.Children[0].Ptr, grid.Children[0].TableRow) {
		t.Fatal("cannot tap first item")
	}
	changed := e.ExportUI().Root.Children
	if changed[1].Children[0].H != 96 || !strings.Contains(changed[1].Children[0].Children[0].Children[0].Text, "Fourth line") {
		t.Fatal("visible SDK content change did not resize the cell")
	}
	if !e.TapView(changed[2].Ptr) {
		t.Fatal("could not activate Jump")
	}
	grid = e.ExportUI().Root.Children[1]
	_, cell := findTaskNode(grid, "UILabel", "Item 2 / 0")
	if cell == nil || cell.Y != grid.TableOffset || !e.TapTableRow(cell.Ptr, cell.TableRow) {
		t.Fatal("new SDK cell was not aligned, rendered, or selectable")
	}
	if text := e.ExportUI().Root.Children[0].Text; !strings.HasPrefix(text, "Selected 2 / 0 reused ") || strings.HasSuffix(text, " 0") {
		t.Fatalf("selection or reuse missing: %q", text)
	}
}

func BenchmarkCollectionFittingWarmScroll(b *testing.B) {
	s := newFittingGridScene(b, 5000, false)
	s.ScrollTable(s.ptr, 600)
	s.ScrollTable(s.ptr, 660)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.ScrollTable(s.ptr, float64(600+60*(i%2)))
	}
}
