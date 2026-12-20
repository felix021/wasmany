package frameworks

import (
	"os"
	"strings"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type customLayoutScene struct {
	*tableScene
	layout                            uint64
	prepared, queried, checks, fitted int
	preparedWidth, shift              float64
	lastBounds                        [4]float64
}

func newCustomLayoutScene() *customLayoutScene {
	e, root, _, _ := layoutScene()
	rt := e.RT
	s := &customLayoutScene{tableScene: &tableScene{Env: e, count: 10000}}
	rt.RegisterHostClass("Rail", "UICollectionViewLayout")
	rt.RegisterHostClass("RailItems", "NSObject")
	rt.RegisterHostClass("RailTile", "UICollectionViewCell")
	key := rt.MakeNSString("rail tile")
	rt.AddMethod("RailItems", "collectionView:numberOfItemsInSection:", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = uint64(s.count)
	})
	rt.AddMethod("RailItems", "collectionView:cellForItemAtIndexPath:", func(rt *objc.Runtime, self uint64, sel string) {
		s.requests++
		rt.CPU.X[0] = rt.CallObjC(rt.CPU.X[2], "dequeueReusableCellWithReuseIdentifier:forIndexPath:", key, rt.CPU.X[3])
	})
	rt.AddMethod("RailItems", "collectionView:didSelectItemAtIndexPath:", func(rt *objc.Runtime, self uint64, sel string) {
		s.selected = rt.GetHostObj(rt.CPU.X[3]).Data.(tableIndex)
	})
	rt.AddMethod("RailTile", "prepareForReuse", func(rt *objc.Runtime, self uint64, sel string) { s.reused++ })
	rt.AddMethod("RailTile", applyCollection, func(rt *objc.Runtime, self uint64, sel string) { s.fitted++ })
	rt.AddMethod("Rail", "prepareLayout", func(rt *objc.Runtime, self uint64, sel string) {
		s.prepared++
		view := rt.CallObjC(self, "collectionView")
		s.preparedWidth = e.getView(view).Frame[2]
	})
	rt.AddMethod("Rail", "collectionViewContentSize", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, float64(s.count/5*128)+s.shift)
		rt.CPU.SetD(1, 110)
	})
	rt.AddMethod("Rail", collectionBounds, func(rt *objc.Runtime, self uint64, sel string) {
		s.checks++
		s.lastBounds[0], s.lastBounds[1], s.lastBounds[2], s.lastBounds[3] = rt.ReadRectRegs()
		rt.CPU.X[0] = boolInt(s.lastBounds[2] != s.preparedWidth)
	})
	makeItem := func(i int) uint64 {
		x := float64(i/5*128) + s.shift
		a := collectionAttributes{
			frame: [4]float64{x + 4, 0, 90, 42},
			path:  rt.CallObjC(rt.Classes["NSIndexPath"].Addr, "indexPathForItem:inSection:", uint64(i), 0),
			alpha: 1,
		}
		if i%5 == 3 {
			a.frame[1], a.hidden, a.zIndex = 58, true, -1
		}
		return e.makeCollectionAttributes(a)
	}
	rt.AddMethod("Rail", collectionItem, func(rt *objc.Runtime, self uint64, sel string) {
		if obj := rt.GetHostObj(rt.CPU.X[2]); obj != nil {
			i := obj.Data.(tableIndex).row
			rt.CPU.X[0] = makeItem(i)
		}
	})
	// Reuse guest attributes for the same range in the synthetic benchmark.
	cache := make(map[[2]int]uint64)
	rt.AddMethod("Rail", collectionElements, func(rt *objc.Runtime, self uint64, sel string) {
		s.queried++
		x, _, width, _ := rt.ReadRectRegs()
		first, end := max(0, int(x/128)-1), min(s.count/5, int((x+width)/128)+2)
		key := [2]int{first, end}
		if old := cache[key]; old != 0 && s.shift == 0 {
			rt.CPU.X[0] = old
			return
		}
		var items []uint64
		for line := end - 1; line >= first; line-- {
			items = append(items, makeItem(line*5), makeItem(line*5+3))
		}
		// Exposes deduplication and the rejection of malformed paths.
		items = append(items, makeItem(s.count))
		if len(items) > 1 {
			items = append(items, items[0])
		}
		result := e.MakeNSArray(items)
		if s.shift == 0 {
			cache[key] = result
		}
		rt.CPU.X[0] = result
	})
	s.layout = rt.AllocHostObj("Rail", nil)
	rt.WriteRectRegs(0, 0, 160, 120)
	s.ptr = rt.CallObjC(rt.AllocHostObj("UICollectionView", nil), "initWithFrame:collectionViewLayout:", s.layout)
	ds := rt.AllocHostObj("RailItems", nil)
	rt.CallObjC(s.ptr, "setDataSource:", ds)
	rt.CallObjC(s.ptr, "setDelegate:", ds)
	rt.CallObjC(s.ptr, "registerClass:forCellWithReuseIdentifier:", rt.Classes["RailTile"].Addr, key)
	rt.CallObjC(root, "addSubview:", s.ptr)
	rt.CallObjC(s.ptr, "reloadData")
	return s
}

func TestCustomCollectionLayout(t *testing.T) {
	s := newCustomLayoutScene()
	rt := s.RT
	v := s.getView(s.ptr)
	list := v.table
	if s.prepared != 1 || s.queried != 1 || s.requests != 4 || s.fitted != 4 || list.axis() != 0 ||
		rt.CallCGSize(s.ptr, "contentSize") != [2]float64{256000, 110} {
		t.Fatalf("initial prep=%d query=%d requests=%d applied=%d", s.prepared, s.queried, s.requests, s.fitted)
	}
	if len(s.ReadNSArray(rt.CallObjC(s.ptr, "visibleCells"))) != 2 || list.rows[1] != 0 || len(list.rows) != 4 {
		t.Fatal("did not filter the guest layout by rectangle and index path")
	}
	hidden := list.rows[3]
	if s.TapTableRow(hidden, list.path(rt, 3)) || s.TapView(hidden) {
		t.Fatal("hidden tile was selectable")
	}
	s.ExportUI()
	if s.queried != 1 || s.prepared != 1 {
		t.Fatal("unchanged snapshot triggered layout callbacks")
	}

	first, stale := list.rows[0], list.path(rt, 0)
	path := rt.CallObjC(rt.Classes["NSIndexPath"].Addr, "indexPathForItem:inSection:", 5000, 0)
	rt.CallObjC(s.ptr, "scrollToItemAtIndexPath:atScrollPosition:animated:", path, 8, 0)
	if list.offset != 128004 || s.queried != 2 || s.prepared != 1 || s.reused != 4 || s.requests != 8 ||
		s.lastBounds != [4]float64{128004, 0, 160, 120} {
		t.Fatalf("jump offset=%g prepared=%d queried=%d reused=%d requests=%d bounds=%v",
			list.offset, s.prepared, s.queried, s.reused, s.requests, s.lastBounds)
	}
	if s.TapTableRow(first, stale) || !s.TapTableRow(list.rows[5000], list.path(rt, 5000)) || s.selected.row != 5000 {
		t.Fatal("tap did not follow the sparse visible index after reuse")
	}
	s.shift = 16
	rt.CallObjC(s.layout, "invalidateLayout")
	rt.CallObjC(s.ptr, "layoutIfNeeded")
	if s.prepared != 2 || s.queried != 3 || s.getView(list.rows[5000]).Frame[0] != 128020 {
		t.Fatal("explicit invalidation did not move the visible tile")
	}
	rt.WriteRectRegs(0, 0, 145, 120)
	rt.CallObjC(s.ptr, "setFrame:")
	s.ExportUI()
	if s.prepared != 3 || s.queried != 4 || s.lastBounds[2] != 145 {
		t.Fatalf("viewport invalidation prep=%d query=%d bounds=%v", s.prepared, s.queried, s.lastBounds)
	}
	s.shift = 1000
	rt.CallObjC(s.layout, "invalidateLayout")
	s.ScrollTable(s.ptr, 256500)
	if list.offset != 256500 || list.extent() != 257000 {
		t.Fatalf("scroll used previous content limit after invalidation: offset=%g extent=%g", list.offset, list.extent())
	}
}

func TestSDKCustomCollectionLayout(t *testing.T) {
	path := os.Getenv("WASMANY_CUSTOM_LAYOUT_IPA")
	if path == "" {
		t.Skip("set WASMANY_CUSTOM_LAYOUT_IPA to the IPA built by mobile/tests/custom-layout/build.sh")
	}
	app, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := bootSDKIPA(t, app, nil)
	nodes := e.ExportUI().Root.Children
	grid := nodes[1]
	if nodes[0].Text != "Prepared 1, queried 1, created 8, applied 8" || *grid.TableHeight != 320064 || len(grid.Children) != 8 {
		t.Fatalf("SDK layout status=%q extent=%g cells=%d", nodes[0].Text, *grid.TableHeight, len(grid.Children))
	}
	_, first := findTaskNode(grid, "UILabel", "Card 0")
	_, second := findTaskNode(grid, "UILabel", "Card 1")
	if first == nil || second == nil || first.X != 16 || first.Y != 8 || first.H != 80 ||
		second.X != 208 || second.Y != 8 || second.H != 34 || grid.Children[0] == first {
		t.Fatal("custom sizing or stacking order was lost")
	}
	if !e.TapView(nodes[2].Ptr) {
		t.Fatal("could not activate Jump")
	}
	nodes = e.ExportUI().Root.Children
	grid = nodes[1]
	_, target := findTaskNode(grid, "UILabel", "Card 6001")
	if grid.TableOffset != 192008 || target == nil || target.Y != grid.TableOffset {
		t.Fatalf("jump did not align the custom geometry: offset=%g target=%+v", grid.TableOffset, target)
	}
	if e.TapTableRow(first.Ptr, first.TableRow) || !e.TapTableRow(target.Ptr, target.TableRow) {
		t.Fatal("click did not follow reused SDK cell")
	}
	if status := e.ExportUI().Root.Children[0].Text; !strings.HasPrefix(status, "Selected 6001, reused ") || strings.HasSuffix(status, " 0") {
		t.Fatalf("unexpected selection status %q", status)
	}

	e.ScrollTable(grid.Ptr, 0)
	if !e.TapView(nodes[3].Ptr) {
		t.Fatal("could not activate Flip")
	}
	nodes = e.ExportUI().Root.Children
	grid = nodes[1]
	_, first = findTaskNode(grid, "UILabel", "Card 0")
	if nodes[0].Text != "Flipped" || *grid.TableHeight != 386744 || first == nil || first.X != 214 {
		t.Fatalf("invalidated layout retained stale extent or frames: status=%q extent=%g first=%+v",
			nodes[0].Text, *grid.TableHeight, first)
	}
	rt := e.RT
	rt.WriteRectRegs(0, 76, 360, 240)
	rt.CallObjC(grid.Ptr, "setFrame:")
	_, first = findTaskNode(e.ExportUI().Root.Children[1], "UILabel", "Card 0")
	if first == nil || first.X != 199 || first.W != 145 {
		t.Fatalf("SDK bounds invalidation did not update geometry: %+v", first)
	}
}

func BenchmarkCustomCollectionLayout(b *testing.B) {
	s := newCustomLayoutScene()
	v := s.getView(s.ptr)
	s.ScrollTable(s.ptr, 128)
	s.ScrollTable(s.ptr, 256)
	b.Run("sameViewport", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			s.layoutTable(v)
		}
	})
	b.Run("scroll", func(b *testing.B) {
		b.ReportAllocs()
		for i := range b.N {
			s.ScrollTable(s.ptr, float64(128+128*(i%2)))
		}
	})
}
