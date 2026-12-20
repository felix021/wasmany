package frameworks

import (
	"sort"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

const flowLayoutClass = "UICollectionViewFlowLayout"

func flowOverridesGeometry(rt *objc.Runtime, ptr uint64) bool {
	cls, base := rt.GetObjectClass(ptr), rt.Classes[flowLayoutClass]
	if cls == base {
		return false
	}
	for _, selector := range [...]string{
		"prepareLayout", "collectionViewContentSize", collectionBounds,
		collectionElements, collectionItem, supplementaryAttributes,
	} {
		if rt.LookupMethod(cls, selector) != rt.LookupMethod(base, selector) {
			return true
		}
	}
	return rt.LookupMethod(rt.MetaByClass[cls], "layoutAttributesClass") !=
		rt.LookupMethod(rt.MetaByClass[base], "layoutAttributesClass")
}

func (e *Env) registerFlowGeometryMethods() {
	rt := e.RT
	rt.AddMethod(flowLayoutClass, "prepareLayout", func(rt *objc.Runtime, self uint64, _ string) {
		e.flowGeometryForLayout(self)
	})
	rt.AddMethod(flowLayoutClass, "collectionViewContentSize", func(rt *objc.Runtime, self uint64, _ string) {
		var size [2]float64
		if v := e.flowGeometryForLayout(self); v != nil {
			t := v.table
			size = [2]float64{v.Frame[2], v.Frame[3]}
			size[t.axis()] = t.grid.length
		}
		rt.CPU.SetD(0, size[0])
		rt.CPU.SetD(1, size[1])
	})
	rt.AddMethod(flowLayoutClass, collectionBounds, func(rt *objc.Runtime, self uint64, _ string) {
		x, y, width, height := rt.ReadRectRegs()
		rt.CPU.X[0] = 0
		if v := e.getView(flow(rt, self).collection); v != nil && v.table != nil && v.table.grid != nil {
			g := v.table.grid
			current := v.table.collectionViewport(v)
			if g.custom != nil && g.custom.queried {
				current = g.custom.rect
			}
			sizeChanged := width != current[2] || height != current[3]
			pinnedMoved := (g.layout.pins[0] || g.layout.pins[1]) && (x != current[0] || y != current[1])
			rt.CPU.X[0] = boolInt(sizeChanged || pinnedMoved)
		}
	})
	rt.AddMethod(flowLayoutClass, collectionElements, func(rt *objc.Runtime, self uint64, _ string) {
		x, y, width, height := rt.ReadRectRegs()
		var items []uint64
		if v := e.flowGeometryForLayout(self); v != nil && width > 0 && height > 0 {
			items = e.flowAttributesInRect(v, [4]float64{x, y, width, height})
		}
		rt.CPU.X[0] = rt.AllocHostObj("NSArray", &nsArrayData{Items: items})
	})
	rt.AddMethod(flowLayoutClass, collectionItem, func(rt *objc.Runtime, self uint64, _ string) {
		path := rt.CPU.X[2]
		rt.CPU.X[0] = 0
		if v := e.flowGeometryForLayout(self); v != nil {
			t := v.table
			if i := t.index(rt, path); i >= 0 {
				a := collectionAttributes{frame: t.itemFrame(i, v.Frame[2]), path: path, alpha: 1, axis: t.axis()}
				rt.CPU.X[0] = e.makeFlowAttributes(e.flowAttributesClass(t.grid), a)
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod(flowLayoutClass, supplementaryAttributes, func(rt *objc.Runtime, self uint64, _ string) {
		kind, path := rt.CPU.X[2], rt.CPU.X[3]
		if v := e.flowGeometryForLayout(self); v != nil {
			t := v.table
			if key, ok := t.supplementaryKey(rt, kind, path); ok {
				if a, valid := t.flowSupplementaryAttributes(rt, v, key, t.collectionViewport(v)); valid {
					rt.CPU.X[0] = e.makeFlowAttributes(e.flowAttributesClass(t.grid), a)
					return
				}
			}
		}
		rt.CPU.X[0] = 0
	})
}

// Base methods are also invoked by objc_msgSendSuper while the guest is
// computing the displayed layout. Only prepare the native geometry here.
func (e *Env) flowGeometryForLayout(layout uint64) *UIViewNode {
	v := e.getView(flow(e.RT, layout).collection)
	if v == nil || v.table == nil {
		return nil
	}
	t := v.table
	g := t.grid
	if g == nil || g.ptr != layout || !g.nativeFlow || g.buildingFlow {
		return nil
	}
	if !t.busy && (g.custom == nil || t.dirty) {
		e.layoutTable(v)
	} else {
		busy := t.busy
		t.busy = true
		e.prepareFlowGeometry(v)
		t.busy = busy
	}
	if t.grid != g {
		return nil
	}
	return v
}

func (e *Env) prepareFlowGeometry(v *UIViewNode) {
	t := v.table
	g := t.grid
	if g.buildingFlow {
		return
	}
	reload := g.reloadFlow
	g.reloadFlow = false
	g.buildingFlow = true
	if t.updateGrid(e.RT, v, reload) {
		g.flowVersion++
	}
	g.buildingFlow = false
}

func (e *Env) layoutFlowSubclass(v *UIViewNode, reload bool) {
	t := v.table
	g, rt := t.grid, e.RT
	c := g.custom
	rect := [4]float64{v.Bounds[0], v.Bounds[1], v.Frame[2], v.Frame[3]}
	axis := 1
	if g.layout.horizontal {
		axis = 0
	}
	rect[axis] += t.offset
	generation := g.layout.generation
	prepare := reload || !c.prepared || generation != c.generation || g.flowLayout != *g.layout || g.delegate != t.delegate ||
		rect[2] != c.rect[2] || rect[3] != c.rect[3] || c.flowVersion != g.flowVersion
	if !prepare && c.queried && rect != c.rect {
		if rt.LookupMethod(rt.GetObjectClass(g.ptr), collectionBounds) != rt.LookupMethod(rt.Classes[flowLayoutClass], collectionBounds) {
			prepare = callCollectionRect(rt, g.ptr, collectionBounds, rect) != 0
			if t.grid != g {
				return
			}
		}
	}
	if prepare {
		g.reloadFlow = reload
		rt.CallObjC(g.ptr, "prepareLayout")
		if t.grid != g {
			return
		}
		e.prepareFlowGeometry(v)
		if t.grid != g || !e.updateFlowSubclassSize(v, generation) {
			return
		}
	}
	length := v.Frame[2+t.axis()]
	t.offset = max(0, min(t.offset, t.extent()-length))
	measured := false
	if g.self != nil && t.total() > 0 && v.Frame[2] > 0 && v.Frame[3] > 0 {
		tail := max(0, t.offset+length-g.length)
		g.measuringFlow = true
		_, _, measured = t.measuredCollectionWindow(e, v, length)
		g.measuringFlow = false
		if t.grid != g {
			return
		}
		if measured {
			if !e.updateFlowSubclassSize(v, generation) {
				return
			}
			t.offset = max(0, min(t.offset+tail, t.extent()-length))
		}
	}
	e.refreshCollectionElements(v, t.collectionViewport(v), prepare || measured)
}

func (e *Env) updateFlowSubclassSize(v *UIViewNode, generation uint64) bool {
	t := v.table
	g := t.grid
	size := e.RT.CallCGSize(g.ptr, "collectionViewContentSize")
	if t.grid != g {
		return false
	}
	for axis, n := range size {
		if !(n >= 0 && n <= 1e12) {
			size[axis] = 0
		}
	}
	c := g.custom
	c.size, c.generation, c.flowVersion, c.prepared = size, generation, g.flowVersion, true
	return true
}

func (e *Env) flowAttributesClass(g *collectionGrid) *objc.Class {
	if g.attributesClass == nil {
		rt := e.RT
		base := rt.Classes["UICollectionViewLayoutAttributes"]
		g.attributesClass = base
		layout := rt.GetObjectClass(g.ptr)
		if layout != rt.Classes[flowLayoutClass] {
			cls := rt.ClassByAddr[rt.CallObjC(layout.Addr, "layoutAttributesClass")]
			for cur := cls; cur != nil; cur = cur.Super {
				if cur == base {
					g.attributesClass = cls
					break
				}
			}
		}
	}
	return g.attributesClass
}

func (e *Env) makeFlowAttributes(cls *objc.Class, a collectionAttributes) uint64 {
	ptr := e.RT.AllocInstance(cls)
	e.RT.GetHostObj(ptr).Data = &a
	return ptr
}

// The layout superclass answers arbitrary rectangles using the same line
// index as native scrolling. It does not walk sections or rows skipped by a jump.
func (e *Env) flowAttributesInRect(v *UIViewNode, rect [4]float64) []uint64 {
	t, rt := v.table, e.RT
	g := t.grid
	axis := t.axis()
	minimum, maximum := rect[axis], rect[axis]+rect[axis+2]
	if !(maximum > minimum) {
		return nil
	}
	first, end := t.flowIntersectingItems(minimum, maximum)
	items := make([]uint64, 0, end-first)
	cls := e.flowAttributesClass(g)
	for i := first; i < end; i++ {
		frame := t.itemFrame(i, v.Frame[2])
		if collectionIntersects(frame, rect) {
			a := collectionAttributes{frame: frame, path: t.path(rt, i), axis: axis, alpha: 1}
			items = append(items, e.makeFlowAttributes(cls, a))
		}
	}
	viewport := t.collectionViewport(v)
	begin := sort.Search(len(g.sections), func(section int) bool {
		_, end := g.sectionBounds(section)
		return end > minimum
	})
	for section := begin; section < len(g.sections); section++ {
		start, _ := g.sectionBounds(section)
		if start >= maximum {
			break
		}
		for _, kind := range flowBandKinds {
			key := supplementaryKey{kind, tableIndex{section, 0}}
			if a, ok := t.flowSupplementaryAttributes(rt, v, key, viewport); ok && collectionIntersects(a.frame, rect) {
				items = append(items, e.makeFlowAttributes(cls, a))
			}
		}
	}
	return items
}

func (t *tableView) flowIntersectingItems(minimum, maximum float64) (int, int) {
	g := t.grid
	switch {
	case g.frames != nil:
		first, end := g.sizedLines(minimum, maximum)
		return g.firstInSizedLine(first), g.firstInSizedLine(end)
	case g.self != nil:
		first, end := t.estimatedLines(minimum, maximum)
		return t.firstInEstimatedLine(first), t.firstInEstimatedLine(end)
	default:
		return t.fixedFlowItems(minimum, maximum)
	}
}
