package frameworks

import (
	"cmp"
	"slices"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

const (
	collectionElements = "layoutAttributesForElementsInRect:"
	collectionItem     = "layoutAttributesForItemAtIndexPath:"
	collectionBounds   = "shouldInvalidateLayoutForBoundsChange:"
	applyCollection    = "applyLayoutAttributes:"
)

type collectionLayoutItem struct {
	attributes collectionAttributes
	ptr        uint64
}

type orderedCollectionItem struct {
	index    int
	element  supplementaryKey
	category collectionElementCategory
}

// Layout overrides determine the displayed attributes. Cache only the last
// viewport, independently of section and item order.
type customCollectionLayout struct {
	size                [2]float64
	rect                [4]float64
	prepared, queried   bool
	generation          uint64
	flowVersion         uint64
	items, scratch      map[int]collectionLayoutItem
	order, scratchOrder []orderedCollectionItem
}

func (e *Env) registerCollectionLayout() {
	rt := e.RT
	const cls = "UICollectionViewLayout"
	rt.AddClassMethod(cls, "layoutAttributesClass", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.Classes["UICollectionViewLayoutAttributes"].Addr
	})
	rt.AddMethod(cls, "collectionView", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = flow(rt, self).collection
	})
	for _, sel := range []string{"invalidateLayout", "invalidateLayoutWithContext:"} {
		rt.AddMethod(cls, sel, func(rt *objc.Runtime, self uint64, sel string) {
			flow(rt, self).generation++
		})
	}
	rt.AddMethod(cls, "prepareLayout", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod(cls, "collectionViewContentSize", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.SetD(0, 0)
		rt.CPU.SetD(1, 0)
		if v := e.getView(flow(rt, self).collection); v != nil && v.table != nil && v.table.grid != nil {
			e.layoutTable(v)
			size := v.table.contentSize(v)
			rt.CPU.SetD(0, size[0])
			rt.CPU.SetD(1, size[1])
		}
	})
	for _, sel := range []string{collectionElements, collectionItem, collectionBounds} {
		rt.AddMethod(cls, sel, func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = 0 })
	}
	rt.AddMethod("UICollectionReusableView", applyCollection, func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod("UICollectionView", "bounds", func(rt *objc.Runtime, self uint64, sel string) {
		v := e.getView(self)
		bounds := [4]float64{v.Bounds[0], v.Bounds[1], v.Frame[2], v.Frame[3]}
		if t := v.table; t != nil && t.grid != nil {
			bounds[t.axis()] += t.offset
		}
		rt.WriteRectRegs(bounds[0], bounds[1], bounds[2], bounds[3])
	})
}

func (t *tableView) contentSize(v *UIViewNode) [2]float64 {
	if t.grid != nil && t.grid.custom != nil {
		return t.grid.custom.size
	}
	size := [2]float64{v.Frame[2], v.Frame[3]}
	size[t.axis()] = t.extent()
	return size
}

func (t *tableView) collectionViewport(v *UIViewNode) [4]float64 {
	r := [4]float64{v.Bounds[0], v.Bounds[1], v.Frame[2], v.Frame[3]}
	r[t.axis()] += t.offset
	return r
}

func callCollectionRect(rt *objc.Runtime, layout uint64, sel string, rect [4]float64) uint64 {
	v0, v1, v2, v3 := rt.CPU.V[0], rt.CPU.V[1], rt.CPU.V[2], rt.CPU.V[3]
	rt.WriteRectRegs(rect[0], rect[1], rect[2], rect[3])
	ret := rt.CallObjC(layout, sel)
	rt.CPU.V[0], rt.CPU.V[1], rt.CPU.V[2], rt.CPU.V[3] = v0, v1, v2, v3
	return ret
}

func validCustomCollectionFrame(f [4]float64) bool {
	return f[0] >= -1e12 && f[0] <= 1e12 && f[1] >= -1e12 && f[1] <= 1e12 &&
		f[2] > 0 && f[2] <= 1e12 && f[3] > 0 && f[3] <= 1e12
}

func collectionIntersects(a, b [4]float64) bool {
	return a[0] < b[0]+b[2] && b[0] < a[0]+a[2] &&
		a[1] < b[1]+b[3] && b[1] < a[1]+a[3]
}

func (e *Env) layoutCustomCollection(v *UIViewNode, reload bool) {
	t := v.table
	g := t.grid
	c := g.custom
	rt := e.RT

	requestedOffset := t.offset
	t.offset = max(0, min(t.offset, g.length-v.Frame[2+t.axis()]))
	rect := t.collectionViewport(v)
	generation := g.layout.generation
	prepare := reload || !c.prepared || c.generation != generation
	if !prepare && c.queried && rect != c.rect {
		prepare = callCollectionRect(rt, g.ptr, collectionBounds, rect) != 0
		if t.grid != g {
			return
		}
	}
	if prepare {
		rt.CallObjC(g.ptr, "prepareLayout")
		if t.grid != g {
			return
		}
		size := rt.CallCGSize(g.ptr, "collectionViewContentSize")
		if t.grid != g {
			return
		}
		for axis, n := range size {
			if !(n >= 0 && n <= 1e12) {
				size[axis] = 0
			}
		}
		c.size = size
		c.prepared, c.generation = true, generation
		// The browser list transports one scroll coordinate. Horizontal
		// layouts use it when only the horizontal dimension overflows.
		g.horizontal = size[0] > rect[2] && size[1] <= rect[3]
		g.length = size[t.axis()]
		t.offset = max(0, min(requestedOffset, g.length-v.Frame[2+t.axis()]))
		rect = t.collectionViewport(v)
	}
	e.refreshCollectionElements(v, rect, prepare)
}

func (e *Env) refreshCollectionElements(v *UIViewNode, rect [4]float64, prepare bool) {
	t := v.table
	g := t.grid
	c := g.custom
	rt := e.RT
	if !prepare && c.queried && rect == c.rect {
		return
	}

	items := c.scratch
	if items == nil {
		items = make(map[int]collectionLayoutItem)
	}
	clear(items)
	order := c.scratchOrder[:0]
	supplementary := t.supplementary
	if supplementary != nil {
		supplementary.start()
	}
	decorations := t.decorations
	if decorations != nil {
		decorations.start()
	}
	var decorationKinds map[string]decorationRegistration
	if g.layout.decorations != nil {
		decorationKinds = g.layout.decorations.kinds
	}
	if rect[2] > 0 && rect[3] > 0 {
		list := callCollectionRect(rt, g.ptr, collectionElements, rect)
		if t.grid != g {
			return
		}
		for _, ptr := range e.ReadNSArray(list) {
			a := e.collectionAttributes(ptr)
			if a == nil || !validCustomCollectionFrame(a.frame) || !collectionIntersects(a.frame, rect) {
				continue
			}
			if len(order) == 2048 {
				break
			}
			entry := collectionLayoutItem{attributes: *a, ptr: ptr}
			switch a.category {
			case collectionDecorationElement:
				key, ok := collectionElementKey(rt, a.kind, a.path)
				if !ok || decorationKinds[key.kind] == (decorationRegistration{}) {
					continue
				}
				if decorations == nil {
					decorations = t.decorationData(g.ptr)
					decorations.start()
				}
				if _, exists := decorations.scratch[key]; !exists {
					order = append(order, orderedCollectionItem{element: key, category: a.category})
				}
				decorations.scratch[key] = entry
				continue
			case collectionSupplementaryElement:
				key, ok := t.supplementaryKey(rt, a.kind, a.path)
				if !ok {
					continue
				}
				if supplementary == nil {
					supplementary = t.supplementaryData()
					supplementary.start()
				}
				if _, exists := supplementary.scratch[key]; !exists {
					order = append(order, orderedCollectionItem{element: key, category: a.category})
				}
				supplementary.add(key, entry)
				continue
			}
			i := t.index(rt, a.path)
			if i < 0 {
				continue
			}
			if _, exists := items[i]; !exists {
				order = append(order, orderedCollectionItem{index: i})
			}
			items[i] = entry
		}
	}
	zIndex := func(item orderedCollectionItem) int64 {
		switch item.category {
		case collectionDecorationElement:
			return decorations.scratch[item.element].attributes.zIndex
		case collectionSupplementaryElement:
			return supplementary.scratch[item.element].attributes.zIndex
		}
		return items[item.index].attributes.zIndex
	}
	slices.SortStableFunc(order, func(a, b orderedCollectionItem) int {
		return cmp.Compare(zIndex(a), zIndex(b))
	})
	if supplementary != nil {
		supplementary.finish(e, rect)
		if t.grid != g {
			return
		}
	}
	if decorations != nil {
		decorations.finish(e, decorationKinds)
	}
	for i := range t.rows {
		if _, keep := items[i]; !keep {
			t.recycleCell(e, i)
			if t.grid != g {
				return
			}
		}
	}
	c.items, c.scratch = items, c.items
	c.order, c.scratchOrder = order, c.order
	c.rect, c.queried = rect, true
	t.clearListSubviews(e, v)
	for _, ordered := range order {
		if key := ordered.element; ordered.category != collectionCellElement {
			if ordered.category == collectionDecorationElement {
				e.mountDecoration(v, key, decorationKinds[key.kind], prepare)
			} else {
				e.mountSupplementary(v, key, prepare)
			}
			if t.grid != g {
				return
			}
			continue
		}
		i := ordered.index
		entry := items[i]
		wasBound := t.rows[i] != 0
		ptr := t.bindCell(e, v, i, "collectionView:cellForItemAtIndexPath:", "UICollectionViewCell")
		if t.grid != g {
			return
		}
		if ptr == 0 {
			continue
		}
		v.Subviews = append(v.Subviews, ptr)
		row := e.getView(ptr)
		row.Selected = row.cell.path == t.selected
		a := entry.attributes
		old := c.scratch[i].attributes
		customAttributes := rt.GetObjectClass(entry.ptr) != rt.Classes["UICollectionViewLayoutAttributes"]
		if !prepare && wasBound && a.frame == old.frame && a.alpha == old.alpha && a.hidden == old.hidden && a.zIndex == old.zIndex &&
			(!customAttributes || c.scratch[i].ptr == entry.ptr) {
			continue
		}
		row.cell.customAppearance = true
		e.applyCollectionAppearance(row, entry)
		if t.grid != g {
			return
		}
	}
}

func (t *tableView) customAttributesForItem(rt *objc.Runtime, g *collectionGrid, index int) uint64 {
	if entry, ok := g.custom.items[index]; ok {
		return entry.ptr
	}
	if t.busy {
		return 0
	}
	t.busy = true
	defer func() { t.busy = false }()
	ptr := rt.CallObjC(g.ptr, collectionItem, t.path(rt, index))
	if t.grid != g {
		return 0
	}
	return ptr
}
