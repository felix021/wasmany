package frameworks

import (
	"math"
	"slices"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type sizedGridScene struct {
	*tableScene
	layout, delegate uint64
	counts           [3]int
	invalid          bool
	sizes            int
}

func newSizedGridScene(tb testing.TB, counts [3]int) *sizedGridScene {
	tb.Helper()
	e, root, _, _ := layoutScene()
	rt := e.RT
	s := &sizedGridScene{tableScene: &tableScene{Env: e}, counts: counts}
	rt.RegisterHostClass("SizedGrid", "NSObject")
	rt.RegisterHostClass("SizedTile", "UICollectionViewCell")
	key := rt.MakeNSString("sized tile")
	rt.AddMethod("SizedGrid", "numberOfSectionsInCollectionView:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(len(s.counts))
	})
	rt.AddMethod("SizedGrid", "collectionView:numberOfItemsInSection:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(s.counts[rt.CPU.X[3]])
	})
	rt.AddMethod("SizedGrid", sizeForItemSelector, func(rt *objc.Runtime, self uint64, sel string) {
		p := rt.GetHostObj(rt.CPU.X[4]).Data.(tableIndex)
		if rt.CPU.X[2] != s.ptr || rt.CPU.X[3] != s.layout || p.row >= s.counts[p.section] {
			tb.Fatalf("size callback got collection %#x, layout %#x, path %+v", rt.CPU.X[2], rt.CPU.X[3], p)
		}
		s.sizes++
		size := [][2]float64{{68, 29.5}, {118, 60.5}, {149.5, 42}}[p.row%3]
		if s.invalid && p.row == 0 {
			size[1] = math.NaN()
		}
		rt.CPU.SetD(0, size[0])
		rt.CPU.SetD(1, size[1])
	})
	rt.AddMethod("SizedGrid", "collectionView:cellForItemAtIndexPath:", func(rt *objc.Runtime, self uint64, sel string) {
		s.requests++
		ptr, path := rt.CPU.X[2], rt.CPU.X[3]
		cell := rt.CallObjC(ptr, "dequeueReusableCellWithReuseIdentifier:forIndexPath:", key, path)
		list := s.getView(ptr).table
		if list.grid.frames != nil {
			frame := list.itemFrame(list.index(rt, path), 0)
			want := [4]float64{0, 0, frame[2], frame[3]}
			if got := s.getView(rt.CallObjC(cell, "contentView")).Frame; got != want {
				tb.Fatalf("content frame during dequeue got %v want %v", got, want)
			}
		}
		rt.CPU.X[0] = cell
	})
	rt.AddMethod("SizedTile", "prepareForReuse", func(rt *objc.Runtime, self uint64, sel string) { s.reused++ })

	s.layout = rt.AllocHostObj("UICollectionViewFlowLayout", nil)
	rt.WriteRectRegs(8, 10, 12, 14)
	rt.CallObjC(s.layout, "setSectionInset:")
	rt.CPU.SetD(0, 12)
	rt.CallObjC(s.layout, "setMinimumLineSpacing:")
	rt.WriteRectRegs(0, 0, 220, 140)
	s.ptr = rt.CallObjC(rt.AllocHostObj("UICollectionView", nil), "initWithFrame:collectionViewLayout:", s.layout)
	s.delegate = rt.AllocHostObj("SizedGrid", nil)
	rt.CallObjC(s.ptr, "setDataSource:", s.delegate)
	rt.CallObjC(s.ptr, "setDelegate:", s.delegate)
	rt.CallObjC(s.ptr, "registerClass:forCellWithReuseIdentifier:", rt.Classes["SizedTile"].Addr, key)
	rt.CallObjC(root, "addSubview:", s.ptr)
	rt.CallObjC(s.ptr, "reloadData")
	return s
}

func TestCollectionVariableSize(t *testing.T) {
	s := newSizedGridScene(t, [3]int{5000, 0, 5000})
	rt := s.RT
	list := s.getView(s.ptr).table
	if s.sizes != 10000 || s.requests != 8 || list.extent() != 421679 {
		t.Fatalf("initial sizes %d, cell requests %d, extent %g", s.sizes, s.requests, list.extent())
	}
	for i, want := range [][4]float64{
		{10, 23.5, 68, 29.5}, {88, 8, 118, 60.5}, {10, 80.5, 149.5, 42},
	} {
		if got := s.getView(list.rows[i]).Frame; got != want {
			t.Fatalf("vertical frame %d got %v want %v", i, got, want)
		}
	}
	for i, want := range [][4]float64{
		{10, 210873, 68, 29.5}, {88, 210857.5, 118, 60.5}, {10, 210930, 149.5, 42},
	} {
		if got := list.itemFrame(5000+i, 0); got != want {
			t.Fatalf("section 2 frame %d got %v want %v", i, got, want)
		}
	}

	// The first item ends before the viewport, but its taller neighbor still overlaps.
	s.ScrollTable(s.ptr, 58)
	visibleIndexes := func() []int {
		visible := s.ReadNSArray(rt.CallObjC(s.ptr, "indexPathsForVisibleItems"))
		indexes := make([]int, 0, len(visible))
		for _, p := range visible {
			indexes = append(indexes, list.index(rt, p))
		}
		return indexes
	}
	if indexes := visibleIndexes(); !slices.Equal(indexes, []int{1, 2, 3, 4}) {
		t.Fatalf("visible item indexes %v", indexes)
	}
	old := list.rows[0]
	oldPath := list.path(rt, 0)
	target := rt.CallObjC(rt.Classes["NSIndexPath"].Addr, "indexPathForItem:inSection:", 0, 2)
	rt.CallObjC(s.ptr, "scrollToItemAtIndexPath:atScrollPosition:animated:", target, 2, 0)
	if list.offset != 210817.75 || s.sizes != 10000 || s.reused == 0 || s.requests > 40 {
		t.Fatalf("jump offset %g, sizes %d, reused %d, requests %d", list.offset, s.sizes, s.reused, s.requests)
	}
	if s.TapTableRow(old, oldPath) {
		t.Fatal("stale click reached a reused cell")
	}
	cell := rt.CallObjC(s.ptr, "cellForItemAtIndexPath:", target)
	if cell == 0 || !s.TapView(cell) || list.index(rt, list.selected) != 5000 {
		t.Fatal("second section item could not be selected")
	}
	rt.CallObjC(s.ptr, "deselectItemAtIndexPath:animated:", target, 0)
	if list.selected != 0 {
		t.Fatal("second section item could not be deselected")
	}
	last := rt.CallObjC(rt.Classes["NSIndexPath"].Addr, "indexPathForItem:inSection:", 4999, 2)
	rt.CallObjC(s.ptr, "scrollToItemAtIndexPath:atScrollPosition:animated:", last, 4, 0)
	if got := list.itemFrame(9999, 0); got[1]+got[3]-list.offset != 140 {
		t.Fatalf("last item not bottom aligned: frame %v offset %g", got, list.offset)
	}

	rt.CallObjC(s.layout, "setScrollDirection:", 1)
	rt.CallObjC(s.ptr, "scrollToItemAtIndexPath:atScrollPosition:animated:", target, 16, 0)
	if list.offset != 377474 || list.extent() != 755006 || s.sizes != 20000 {
		t.Fatalf("horizontal offset %g, extent %g, sizes %d", list.offset, list.extent(), s.sizes)
	}
	rt.CallObjC(s.ptr, "scrollToItemAtIndexPath:atScrollPosition:animated:", oldPath, 8, 0)
	if list.offset != 35 {
		t.Fatalf("horizontal alignment ignored the leading edge of centered item: %g", list.offset)
	}
	s.ScrollTable(s.ptr, 250)
	if indexes := visibleIndexes(); !slices.Equal(indexes, []int{2, 4, 5, 7}) {
		t.Fatalf("horizontal visible item indexes %v", indexes)
	}
	s.ScrollTable(s.ptr, 0)
	for i, want := range [][4]float64{
		{35, 8, 68, 29.5}, {10, 67.5, 118, 60.5}, {140, 8, 149.5, 42},
	} {
		if got := s.getView(list.rows[i]).Frame; got != want {
			t.Fatalf("horizontal frame %d got %v want %v", i, got, want)
		}
	}
}

func TestCollectionVariableSizeInvalidation(t *testing.T) {
	s := newSizedGridScene(t, [3]int{3, 0, 0})
	rt := s.RT
	list := s.getView(s.ptr).table
	first := list.rows[0]
	if s.sizes != 3 {
		t.Fatalf("initial size calls %d", s.sizes)
	}
	rt.WriteRectRegs(0, 0, 200, 140)
	rt.CallObjC(s.ptr, "setFrame:")
	if got := rt.CallCGSize(s.ptr, "contentSize"); got != [2]float64{200, 216} {
		t.Fatalf("resize content size %v", got)
	}
	if s.sizes != 6 || s.getView(first).Frame != [4]float64{10, 8, 68, 29.5} {
		t.Fatal("resize did not wrap items into separate lines")
	}
	s.invalid = true
	rt.CallObjC(s.layout, "invalidateLayout")
	rt.CallObjC(s.ptr, "layoutIfNeeded")
	if s.sizes != 9 || list.rows[0] != first || s.getView(first).Frame != [4]float64{10, 8, 50, 50} {
		t.Fatalf("invalid size did not revert to itemSize: frame %v, size calls %d", s.getView(first).Frame, s.sizes)
	}
	rt.CallObjC(s.ptr, "setDelegate:", 0)
	rt.CallObjC(s.ptr, "layoutIfNeeded")
	if s.sizes != 9 || list.grid.frames != nil || s.getView(list.rows[2]).Frame != [4]float64{136, 8, 50, 50} {
		t.Fatal("removing size delegate did not restore fixed items")
	}
	rt.CallObjC(s.ptr, "setDelegate:", s.delegate)
	s.counts[0] = 1
	rt.CallObjC(s.ptr, "reloadData")
	if s.sizes != 10 || len(list.grid.frames) != 1 || len(list.rows) != 1 {
		t.Fatal("reload did not rebuild sizes for the changed data")
	}
}

func BenchmarkCollectionVariableSizeScroll(b *testing.B) {
	s := newSizedGridScene(b, [3]int{5000, 0, 5000})
	s.ScrollTable(s.ptr, 600)
	s.ScrollTable(s.ptr, 660)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.ScrollTable(s.ptr, float64(600+60*(i%2)))
	}
}
