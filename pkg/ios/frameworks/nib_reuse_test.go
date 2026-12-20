package frameworks

import (
	"os"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

func loadReusableTestNib(t *testing.T, rt *objc.Runtime, e *Env) uint64 {
	t.Helper()
	data, err := os.ReadFile("../../../mobile/tests/nib/ios/fixtures/ActionCell.nib/runtime.nib")
	if err != nil {
		t.Fatal(err)
	}
	return rt.CallObjC(rt.Classes["UINib"].Addr, "nibWithData:bundle:", e.MakeNSData(data), 0)
}

func TestCollectionNibReregistrationDropsOldPool(t *testing.T) {
	s := newGridScene()
	rt := s.RT
	n := loadReusableTestNib(t, rt, s.Env)
	id := rt.MakeNSString("cell")
	tbl := s.getView(s.ptr).table
	old := tbl.rows[0]
	rt.CallObjC(s.ptr, "registerNib:forCellWithReuseIdentifier:", n, id)
	rt.CallObjC(s.ptr, "reloadData")
	nibCell := tbl.rows[0]
	if !rt.IsKindOfClass(nibCell, rt.Classes["UICollectionViewCell"]) || nibCell == old ||
		s.getView(nibCell).cell.nib != n || rt.GoString(rt.CallObjC(nibCell, "reuseIdentifier")) != "cell" {
		t.Fatal("registered nib returned an old class instance or kept the archive's original reuse identifier")
	}
	rt.CallObjC(s.ptr, "registerClass:forCellWithReuseIdentifier:", rt.Classes["Tile"].Addr, id)
	rt.CallObjC(s.ptr, "reloadData")
	if !rt.IsKindOfClass(tbl.rows[0], rt.Classes["Tile"]) || tbl.rows[0] == nibCell {
		t.Fatal("replacing a nib registration kept an incompatible pooled view")
	}
}

func TestCollectionSupplementaryNibReuse(t *testing.T) {
	s := newSizedGridScene(t, [3]int{0, 0, 0})
	rt := s.RT
	n := loadReusableTestNib(t, rt, s.Env)
	id := rt.MakeNSString("header-nib")
	header := rt.Mem.Read64(rt.DataSymbols["_UICollectionElementKindSectionHeader"])
	rt.CPU.SetD(0, 0)
	rt.CPU.SetD(1, 240)
	rt.CallObjC(s.layout, "setHeaderReferenceSize:")
	rt.CallObjC(s.ptr, "registerNib:forSupplementaryViewOfKind:withReuseIdentifier:", n, header, id)
	rt.AddMethod("SizedGrid", supplementaryViewSelector, func(rt *objc.Runtime, self uint64, _ string) {
		view, kind, path := rt.CPU.X[2], rt.CPU.X[3], rt.CPU.X[4]
		rt.CPU.X[0] = rt.CallObjC(view, "dequeueReusableSupplementaryViewOfKind:withReuseIdentifier:forIndexPath:", kind, id, path)
	})
	s.layoutTable(s.getView(s.ptr))
	tbl := s.getView(s.ptr).table
	first := tbl.supplementary.rows[supplementaryKey{sectionHeaderKind, tableIndex{0, 0}}]
	if first == 0 || s.getView(first).cell.nib != n {
		t.Fatal("no supplementary view was instantiated from the nib in an empty section")
	}
	s.ScrollTable(s.ptr, 536)
	last := tbl.supplementary.rows[supplementaryKey{sectionHeaderKind, tableIndex{2, 0}}]
	if last != first {
		t.Fatalf("supplementary nib instance changed across sections: %#x → %#x", first, last)
	}
}

func TestCollectionDecorationNibReuse(t *testing.T) {
	s := newCustomLayoutScene()
	rt := s.RT
	n := loadReusableTestNib(t, rt, s.Env)
	kind := rt.MakeNSString("archive decoration")
	rt.CallObjC(s.layout, "registerNib:forDecorationViewOfKind:", n, kind)
	tbl := s.getView(s.ptr).table
	rt.AddMethod("Rail", collectionElements, func(rt *objc.Runtime, self uint64, _ string) {
		x, _, _, _ := rt.ReadRectRegs()
		index := int(x / 128)
		path := tbl.itemPath(rt, tableIndex{0, index * 5})
		ptr := rt.CallObjC(rt.Classes["UICollectionViewLayoutAttributes"].Addr,
			"layoutAttributesForDecorationViewOfKind:withIndexPath:", kind, path)
		data := s.collectionAttributes(ptr)
		data.frame = [4]float64{float64(index * 128), 0, 100, 42}
		data.zIndex = -1
		rt.CPU.X[0] = s.MakeNSArray([]uint64{ptr})
	})
	s.layoutTable(s.getView(s.ptr))
	first := tbl.decorations.rows[supplementaryKey{"archive decoration", tableIndex{0, 0}}]
	if first == 0 || s.getView(first).cell.nib != n {
		t.Fatal("decoration was not instantiated from its registered archive")
	}
	s.ScrollTable(s.ptr, 128_000)
	last := tbl.decorations.rows[supplementaryKey{"archive decoration", tableIndex{0, 5000}}]
	if last != first {
		t.Fatalf("same-kind nib decoration was replaced after scrolling: %#x → %#x", first, last)
	}
}
