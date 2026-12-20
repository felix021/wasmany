package frameworks

import (
	"fmt"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestFlowSuperclassRectQueryAcrossMillionItems(t *testing.T) {
	s := newGridScene()
	rt := s.RT
	s.count = 1_000_000
	rt.CallObjC(s.ptr, "reloadData")
	list := s.getView(s.ptr).table
	layout := list.grid.ptr
	initial := s.requests
	items := s.ReadNSArray(callCollectionRect(rt, layout, collectionElements, [4]float64{29_999_860, 52, 75, 58}))
	if len(items) != 2 || list.offset != 0 || s.requests != initial {
		t.Fatalf("far horizontal query generated %d attributes at offset %g with %d new cells", len(items), list.offset, s.requests-initial)
	}
	a := s.collectionAttributes(items[0])
	if a.frame != [4]float64{29_999_820, 60, 50, 50} || list.index(rt, a.path) != 999_995 {
		t.Fatalf("unexpected far attribute %+v", a)
	}
	a.frame[0] = 0
	again := s.ReadNSArray(callCollectionRect(rt, layout, collectionElements, [4]float64{29_999_860, 52, 75, 58}))
	if got := s.collectionAttributes(again[0]).frame[0]; got != 29_999_820 {
		t.Fatalf("editing a super attribute changed subsequent base geometry to %g", got)
	}
}

func TestFlowSubclassKeepsMeasuredSupplementaryGeometry(t *testing.T) {
	s := newFittingGridScene(t, 4, false)
	rt := s.RT
	rt.RegisterHostClass("MeasuredFlow", flowLayoutClass)
	base := rt.LookupMethod(rt.Classes[flowLayoutClass], collectionElements)
	var queries int
	rt.AddMethod("MeasuredFlow", collectionElements, func(rt *objc.Runtime, self uint64, sel string) {
		queries++
		base.HostIMP(rt, self, sel)
	})
	subclass := rt.AllocHostObj("MeasuredFlow", nil)
	*flow(rt, subclass) = *flow(rt, s.layout)
	rt.CPU.SetD(0, 0)
	rt.CPU.SetD(1, 20)
	rt.CallObjC(subclass, "setHeaderReferenceSize:")
	rt.CPU.SetD(0, 0)
	rt.CPU.SetD(1, 12)
	rt.CallObjC(subclass, "setFooterReferenceSize:")
	rt.CallObjC(s.ptr, "setCollectionViewLayout:", subclass)
	list := s.getView(s.ptr).table
	s.layoutTable(s.getView(s.ptr))
	footer := rt.Mem.Read64(rt.DataSymbols["_UICollectionElementKindSectionFooter"])
	path := list.itemPath(rt, tableIndex{0, 0})
	attrs := s.collectionAttributes(rt.CallObjC(subclass, supplementaryAttributes, footer, path))
	if attrs == nil || attrs.frame != [4]float64{0, 166, 390, 12} {
		t.Fatalf("missing measured base supplementary attributes: %+v", attrs)
	}
	initial := queries
	s.layoutTable(s.getView(s.ptr))
	if initial != 1 || queries != initial {
		t.Fatalf("unchanged geometry repeatedly invokes guest layout: %d initial, %d after", initial, queries)
	}
}

func TestFlowSubclassBoundsInvalidationKeepsVariableSizes(t *testing.T) {
	s := newSizedGridScene(t, [3]int{5000, 0, 5000})
	rt := s.RT
	rt.RegisterHostClass("InvalidatingFlow", flowLayoutClass)
	base := rt.LookupMethod(rt.Classes[flowLayoutClass], collectionElements)
	maxAttributes := 0
	rt.AddMethod("InvalidatingFlow", collectionElements, func(rt *objc.Runtime, self uint64, sel string) {
		base.HostIMP(rt, self, sel)
		maxAttributes = max(maxAttributes, len(s.ReadNSArray(rt.CPU.X[0])))
	})
	rt.AddMethod("InvalidatingFlow", collectionBounds, func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = 1
	})
	subclass := rt.AllocHostObj("InvalidatingFlow", nil)
	*flow(rt, subclass) = *flow(rt, s.layout)
	s.layout = subclass
	rt.CallObjC(s.ptr, "setCollectionViewLayout:", subclass)
	s.layoutTable(s.getView(s.ptr))
	initial := s.sizes
	for i := range 48 {
		s.ScrollTable(s.ptr, 8000*float64(i))
	}
	if initial != 20000 || s.sizes != initial || maxAttributes < 2 || maxAttributes > 12 {
		t.Fatalf("moving viewport remeasured sizes or queried non-local items: sizes %d→%d, max attributes %d", initial, s.sizes, maxAttributes)
	}
}

func BenchmarkFlowSuperclassVisibleRange(b *testing.B) {
	for _, count := range []int{10_000, 1_000_000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			s := newGridScene()
			s.count = count
			s.RT.CallObjC(s.ptr, "reloadData")
			list := s.getView(s.ptr).table
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				start := float64((count/4 + i%64) * 60)
				first, end := list.flowIntersectingItems(start, start+180)
				if end-first != 6 {
					b.Fatalf("range contains %d items", end-first)
				}
			}
		})
	}
}
