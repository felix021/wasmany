package frameworks

import (
	"testing"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

func newGridScene() *tableScene {
	e, root, _, _ := layoutScene()
	rt := e.RT
	s := &tableScene{Env: e, count: 10000}
	rt.RegisterHostClass("Tiles", "UICollectionViewController")
	rt.RegisterHostClass("Tile", "UICollectionViewCell")
	key := rt.MakeNSString("cell")
	rt.AddMethod("Tiles", "collectionView:numberOfItemsInSection:", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = uint64(s.count) })
	rt.AddMethod("Tiles", "collectionView:cellForItemAtIndexPath:", func(rt *objc.Runtime, self uint64, sel string) {
		s.requests++
		rt.CPU.X[0] = rt.CallObjC(rt.CPU.X[2], "dequeueReusableCellWithReuseIdentifier:forIndexPath:", key, rt.CPU.X[3])
	})
	rt.AddMethod("Tile", "prepareForReuse", func(rt *objc.Runtime, self uint64, sel string) { s.reused++ })
	layout := rt.AllocHostObj("UICollectionViewFlowLayout", nil)
	rt.CallObjC(layout, "setScrollDirection:", 1)
	vc := rt.CallObjC(rt.AllocHostObj("Tiles", nil), "initWithCollectionViewLayout:", layout)
	s.ptr = rt.CallObjC(vc, "collectionView")
	rt.WriteRectRegs(0, 0, 180, 110)
	rt.CallObjC(s.ptr, "setFrame:")
	rt.CallObjC(s.ptr, "registerClass:forCellWithReuseIdentifier:", rt.Classes["Tile"].Addr, key)
	rt.CallObjC(root, "addSubview:", s.ptr)
	rt.CallObjC(s.ptr, "reloadData")
	return s
}

func TestCollectionHorizontal(t *testing.T) {
	s := newGridScene()
	rt := s.RT
	v := s.getView(s.ptr)
	list := v.table
	if s.requests != 10 || list.extent() != 299990 || s.getView(list.rows[3]).Frame != [4]float64{60, 60, 50, 50} {
		t.Fatalf("initial geometry %#v, requests %d", list.grid, s.requests)
	}
	first := list.rows[0]
	stale := list.path(rt, 0)
	path := rt.CallObjC(rt.Classes["NSIndexPath"].Addr, "indexPathForItem:inSection:", 9999, 0)
	rt.CallObjC(s.ptr, "scrollToItemAtIndexPath:atScrollPosition:animated:", path, 32, 0)
	if list.offset != 299810 || s.reused != 10 || s.TapTableRow(first, stale) {
		t.Fatalf("offset %v reused %d", list.offset, s.reused)
	}
	last := rt.CallObjC(s.ptr, "cellForItemAtIndexPath:", path)
	if last == 0 || !s.TapView(last) || rt.CallObjC(last, "isSelected") == 0 {
		t.Fatal("missing selection")
	}
	rt.CallObjC(s.ptr, "deselectItemAtIndexPath:animated:", path, 0)
	if rt.CallObjC(last, "isSelected") != 0 || list.selected != 0 {
		t.Fatal("deselection")
	}
	s.count = 3
	rt.CallObjC(s.ptr, "reloadData")
	if list.offset != 0 || len(list.rows) != 3 || list.extent() != 110 {
		t.Fatal("shrink")
	}
	layout := rt.CallObjC(s.ptr, "collectionViewLayout")
	rt.CallObjC(layout, "setScrollDirection:", 0)
	rt.WriteRectRegs(80, 40, 0, 0)
	rt.CallObjC(layout, "setItemSize:")
	s.layoutTable(v)
	if list.extent() != 90 || s.getView(list.rows[2]).Frame != [4]float64{0, 50, 80, 40} {
		t.Fatal("layout update")
	}
	rt.WriteRectRegs(0, 0, 260, 110)
	rt.CallObjC(s.ptr, "setFrame:")
	s.layoutTable(v)
	if list.extent() != 40 || s.getView(list.rows[2]).Frame != [4]float64{180, 0, 80, 40} {
		t.Fatal("resize")
	}
}

func BenchmarkCollectionScroll(b *testing.B) {
	s := newGridScene()
	s.ScrollTable(s.ptr, 600)
	s.ScrollTable(s.ptr, 660)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.ScrollTable(s.ptr, float64(600+60*(i%2)))
	}
}
