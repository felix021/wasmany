package frameworks

import (
	"slices"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestFlowCollectionDisplayExcludesOverscan(t *testing.T) {
	s := newGridScene()
	rt := s.RT
	list := s.getView(s.ptr).table
	delegate := list.delegate
	showing := make(map[uint64]tableIndex)
	rt.AddMethod("Tiles", willDisplayCollectionCell, func(rt *objc.Runtime, self uint64, _ string) {
		p, path := rt.CPU.X[3], rt.GetHostObj(rt.CPU.X[4]).Data.(tableIndex)
		if _, found := showing[p]; found {
			t.Fatalf("repeated willDisplay for %+v", path)
		}
		showing[p] = path
	})
	rt.AddMethod("Tiles", endDisplayCollectionCell, func(rt *objc.Runtime, self uint64, _ string) {
		p, path := rt.CPU.X[3], rt.GetHostObj(rt.CPU.X[4]).Data.(tableIndex)
		if old, found := showing[p]; !found || path != old {
			t.Fatalf("didEnd path %+v, previous willDisplay %+v", path, old)
		}
		delete(showing, p)
	})
	rt.AddMethod("Tile", "prepareForReuse", func(rt *objc.Runtime, self uint64, _ string) {
		if path, found := showing[self]; found {
			t.Fatalf("reused visible cell at %+v", path)
		}
	})
	rt.CallObjC(s.ptr, "setDelegate:", 0)
	rt.CallObjC(s.ptr, "setDelegate:", delegate)

	s.ScrollTable(s.ptr, 49)
	zero := list.rows[0]
	first, end := list.first, list.end
	if _, ok := showing[zero]; !ok || len(showing) != 8 || len(list.rows) <= len(showing) {
		t.Fatalf("wrong first display window: %v with %d bound cells", showing, len(list.rows))
	}
	s.ScrollTable(s.ptr, 51)
	if _, ok := showing[zero]; ok || len(showing) != 6 || list.rows[0] != zero || list.first != first || list.end != end {
		t.Fatal("partially scrolling an edge cell away did not send didEnd while preserving its overscan binding")
	}
	s.ScrollTable(s.ptr, 49)
	if _, ok := showing[zero]; !ok || len(showing) != 8 || list.rows[0] != zero {
		t.Fatal("scrolling into previously bound overscan did not send willDisplay")
	}
	s.ScrollTable(s.ptr, 8000)
	if _, ok := showing[zero]; ok && showing[zero].row == 0 {
		t.Fatal("far scroll did not end the original binding")
	}
}

func TestReloadCollectionSectionsPreservesOtherCells(t *testing.T) {
	s := newSizedGridScene(t, [3]int{3, 4, 5})
	rt := s.RT
	list := s.getView(s.ptr).table
	rt.WriteRectRegs(0, 0, 220, 900)
	rt.CallObjC(s.ptr, "setFrame:")
	s.layoutTable(s.getView(s.ptr))
	path := list.itemPath(rt, tableIndex{1, 1})
	kept := list.rows[4]
	if kept == 0 {
		t.Fatal("expected visible cell in unaffected section")
	}
	var counted []int
	rt.AddMethod("SizedGrid", "collectionView:numberOfItemsInSection:", func(rt *objc.Runtime, self uint64, _ string) {
		section := int(rt.CPU.X[3])
		counted = append(counted, section)
		rt.CPU.X[0] = uint64(s.counts[section])
	})
	s.counts = [3]int{6, 4, 2}
	set := rt.CallObjC(rt.Classes["NSMutableIndexSet"].Addr, "indexSet")
	rt.CallObjC(set, "addIndex:", 0)
	rt.CallObjC(set, "addIndexesInRange:", 2, 1)
	rt.CallObjC(set, "addIndex:", 2)
	rt.CallObjC(s.ptr, "reloadSections:", set)
	if !slices.Equal(counted, []int{0, 2}) || !slices.Equal(list.ends, []int{6, 10, 12}) {
		t.Fatalf("section refresh queried %v and produced ends %v", counted, list.ends)
	}
	if ptr := rt.CallObjC(s.ptr, "cellForItemAtIndexPath:", path); ptr != kept {
		t.Fatalf("unrelated visible cell changed identity from %#x to %#x", kept, ptr)
	}
}
