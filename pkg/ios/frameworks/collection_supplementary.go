package frameworks

import (
	"math"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

const (
	sectionHeaderKind         = "UICollectionElementKindSectionHeader"
	sectionFooterKind         = "UICollectionElementKindSectionFooter"
	supplementaryAttributes   = "layoutAttributesForSupplementaryViewOfKind:atIndexPath:"
	supplementaryViewSelector = "collectionView:viewForSupplementaryElementOfKind:atIndexPath:"
)

type supplementaryKey struct {
	kind string
	path tableIndex
}

type supplementaryReuse struct{ kind, reuse string }

type collectionSupplementary struct {
	classes map[supplementaryReuse]*objc.Class
	nibs    map[supplementaryReuse]uint64
	pool    map[supplementaryReuse][]uint64
	rows    map[supplementaryKey]uint64

	items, scratch      map[supplementaryKey]collectionLayoutItem
	order, scratchOrder []supplementaryKey
	rect                [4]float64
	queried             bool
}

func (t *tableView) supplementaryData() *collectionSupplementary {
	if t.supplementary == nil {
		t.supplementary = &collectionSupplementary{
			classes: make(map[supplementaryReuse]*objc.Class),
			pool:    make(map[supplementaryReuse][]uint64),
			rows:    make(map[supplementaryKey]uint64),
		}
	}
	return t.supplementary
}

func collectionElementKey(rt *objc.Runtime, kind, ptr uint64) (supplementaryKey, bool) {
	if obj := rt.GetHostObj(ptr); obj != nil {
		path, ok := obj.Data.(tableIndex)
		if ok && path.section >= 0 && path.row >= 0 {
			if name := rt.GoString(kind); name != "" {
				return supplementaryKey{name, path}, true
			}
		}
	}
	return supplementaryKey{}, false
}

func (t *tableView) supplementaryKey(rt *objc.Runtime, kind, ptr uint64) (supplementaryKey, bool) {
	key, ok := collectionElementKey(rt, kind, ptr)
	return key, ok && key.path.section < len(t.ends)
}

func (e *Env) registerCollectionSupplementary() {
	rt := e.RT
	const view = "UICollectionView"
	const reusable = "UICollectionReusableView"
	rt.AddMethod(reusable, "prepareForReuse", func(rt *objc.Runtime, self uint64, sel string) {})
	rt.AddMethod(reusable, "reuseIdentifier", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.getView(self).cellData().reuseID
	})
	rt.AddMethod(view, "registerClass:forSupplementaryViewOfKind:withReuseIdentifier:", func(rt *objc.Runtime, self uint64, sel string) {
		key := supplementaryReuse{rt.GoString(rt.CPU.X[3]), rt.GoString(rt.CPU.X[4])}
		s := e.getView(self).tableData().supplementaryData()
		if cls := rt.ClassByAddr[rt.CPU.X[2]]; cls != nil {
			s.classes[key] = cls
		} else {
			delete(s.classes, key)
		}
		delete(s.nibs, key)
		delete(s.pool, key)
	})
	rt.AddMethod(view, "registerNib:forSupplementaryViewOfKind:withReuseIdentifier:", func(rt *objc.Runtime, self uint64, _ string) {
		key := supplementaryReuse{rt.GoString(rt.CPU.X[3]), rt.GoString(rt.CPU.X[4])}
		s := e.getView(self).tableData().supplementaryData()
		if p := rt.CPU.X[2]; p != 0 {
			if s.nibs == nil {
				s.nibs = make(map[supplementaryReuse]uint64)
			}
			s.nibs[key] = p
		} else {
			delete(s.nibs, key)
		}
		delete(s.classes, key)
		delete(s.pool, key)
	})
	rt.AddMethod(view, "dequeueReusableSupplementaryViewOfKind:withReuseIdentifier:forIndexPath:", func(rt *objc.Runtime, self uint64, sel string) {
		v := e.getView(self)
		t := v.tableData()
		kind, id, path := rt.CPU.X[2], rt.CPU.X[3], rt.CPU.X[4]
		rt.CPU.X[0] = 0
		key, ok := t.supplementaryKey(rt, kind, path)
		if !ok || t.supplementary == nil {
			return
		}
		s := t.supplementary
		reuse := supplementaryReuse{key.kind, rt.GoString(id)}
		var attr collectionAttributes
		if item, exists := s.items[key]; exists {
			attr = item.attributes
		} else if a, valid := t.flowSupplementaryAttributes(rt, v, key, t.collectionViewport(v)); valid {
			attr = a
		}
		var ptr uint64
		if free := s.pool[reuse]; len(free) > 0 {
			ptr = free[len(free)-1]
			s.pool[reuse] = free[:len(free)-1]
			rt.CallObjC(ptr, "prepareForReuse")
		} else if nibObject := s.nibs[reuse]; nibObject != 0 {
			ptr = e.instantiateReusableNib(nibObject, reusable)
			if ptr != 0 {
				e.getView(ptr).cellData().nib = nibObject
			}
		} else if cls := s.classes[reuse]; cls != nil {
			rt.WriteRectRegs(0, 0, attr.frame[2], attr.frame[3])
			ptr = rt.CallObjC(rt.AllocInstance(cls), "initWithFrame:")
		}
		if ptr != 0 {
			row := e.getView(ptr)
			c := row.cellData()
			c.reuseID, c.supplementary = id, true
			e.setListCellFrame(row, attr.frame)
		}
		rt.CPU.X[0] = ptr
	})
	for _, sel := range []string{"supplementaryViewForElementKind:atIndexPath:", "layoutAttributesForSupplementaryElementOfKind:atIndexPath:", "visibleSupplementaryViewsOfKind:", "indexPathsForVisibleSupplementaryElementsOfKind:"} {
		rt.AddMethod(view, sel, func(rt *objc.Runtime, self uint64, sel string) {
			kind, path := rt.CPU.X[2], rt.CPU.X[3]
			v := e.getView(self)
			t := v.tableData()
			e.layoutTable(v)
			rt.CPU.X[0] = 0
			switch sel {
			case "layoutAttributesForSupplementaryElementOfKind:atIndexPath:":
				rt.CPU.X[0] = e.supplementaryAttributes(v, kind, path, true)
			case "supplementaryViewForElementKind:atIndexPath:":
				if key, ok := t.supplementaryKey(rt, kind, path); ok && t.supplementary != nil {
					rt.CPU.X[0] = t.supplementary.rows[key]
				}
			default:
				var result []uint64
				if s := t.supplementary; s != nil {
					name := rt.GoString(kind)
					for _, key := range s.order {
						if key.kind != name {
							continue
						}
						row := e.getView(s.rows[key])
						if row == nil || row.Hidden || row.Alpha <= 0 {
							continue
						}
						if sel == "visibleSupplementaryViewsOfKind:" {
							result = append(result, row.Ptr)
						} else {
							result = append(result, t.itemPath(rt, key.path))
						}
					}
				}
				rt.CPU.X[0] = e.MakeNSArray(result)
			}
		})
	}
	rt.AddMethod("UICollectionViewLayout", supplementaryAttributes, func(rt *objc.Runtime, self uint64, sel string) {
		kind, path := rt.CPU.X[2], rt.CPU.X[3]
		rt.CPU.X[0] = 0
		if v := e.getView(flow(rt, self).collection); v != nil {
			e.layoutTable(v)
			rt.CPU.X[0] = e.supplementaryAttributes(v, kind, path, false)
		}
	})
}

func (e *Env) supplementaryAttributes(v *UIViewNode, kind, path uint64, allowGuest bool) uint64 {
	t := v.table
	if t == nil || t.grid == nil {
		return 0
	}
	rt := e.RT
	key, ok := t.supplementaryKey(rt, kind, path)
	if !ok {
		return 0
	}
	if g := t.grid; g.custom != nil {
		if s := t.supplementary; s != nil {
			if item, exists := s.items[key]; exists {
				return item.ptr
			}
		}
		if allowGuest && !t.busy {
			t.busy = true
			defer func() { t.busy = false }()
			ptr := rt.CallObjC(g.ptr, supplementaryAttributes, kind, path)
			if t.grid == g {
				return ptr
			}
		}
		return 0
	}
	if a, valid := t.flowSupplementaryAttributes(rt, v, key, t.collectionViewport(v)); valid {
		return e.makeCollectionAttributes(a)
	}
	return 0
}

func (s *collectionSupplementary) start() {
	if s.scratch == nil {
		s.scratch = make(map[supplementaryKey]collectionLayoutItem)
	}
	clear(s.scratch)
	s.scratchOrder = s.scratchOrder[:0]
}

func (s *collectionSupplementary) add(key supplementaryKey, item collectionLayoutItem) {
	if _, exists := s.scratch[key]; !exists {
		s.scratchOrder = append(s.scratchOrder, key)
	}
	s.scratch[key] = item
}

func (s *collectionSupplementary) recycle(e *Env, key supplementaryKey, ptr uint64) {
	delete(s.rows, key)
	row := e.getView(ptr)
	e.endCollectionElementDisplay(row)
	row.Superview, row.Hidden, row.Alpha = 0, false, 1
	if c := row.cell; c != nil && c.reuseID != 0 {
		rt := e.RT
		reuse := supplementaryReuse{key.kind, rt.GoString(c.reuseID)}
		if c.nib == s.nibs[reuse] && (c.nib != 0 || s.classes[reuse] == rt.GetObjectClass(ptr)) {
			s.pool[reuse] = append(s.pool[reuse], ptr)
		}
	}
}

func (s *collectionSupplementary) finish(e *Env, rect [4]float64) {
	for key, ptr := range s.rows {
		if _, keep := s.scratch[key]; !keep {
			s.recycle(e, key, ptr)
		}
	}
	s.items, s.scratch = s.scratch, s.items
	s.order, s.scratchOrder = s.scratchOrder, s.order
	s.rect, s.queried = rect, true
}

func (e *Env) mountSupplementary(v *UIViewNode, key supplementaryKey, force bool) {
	t := v.table
	g := t.grid
	s := t.supplementary
	item := s.items[key]
	a := item.attributes
	ptr := s.rows[key]
	if ptr == 0 {
		rt := e.RT
		if rt.LookupMethod(rt.GetObjectClass(t.source), supplementaryViewSelector) == nil {
			return
		}
		ptr = rt.CallObjC(t.source, supplementaryViewSelector, v.Ptr, a.kind, a.path)
		if t.grid != g || !rt.IsKindOfClass(ptr, rt.Classes["UICollectionReusableView"]) || e.getView(ptr).Superview != 0 {
			return
		}
		row := e.getView(ptr)
		row.Superview = v.Ptr
		row.cellData().supplementary = true
		row.cell.kind, row.cell.displayPath = a.kind, a.path
		s.rows[key] = ptr
		force = true
	}
	v.Subviews = append(v.Subviews, ptr)
	old := s.scratch[key]
	if !force && old.attributes == a && (item.ptr == 0 || item.ptr == old.ptr) {
		return
	}
	e.applyCollectionAppearance(e.getView(ptr), item)
}

func (e *Env) applyCollectionAppearance(row *UIViewNode, item collectionLayoutItem) {
	a := item.attributes
	e.setListCellFrame(row, a.frame)
	row.Hidden, row.Alpha = a.hidden, max(0, min(1, a.alpha))
	if math.IsNaN(row.Alpha) {
		row.Alpha = 1
	}
	rt := e.RT
	base := rt.LookupMethod(rt.Classes["UICollectionReusableView"], applyCollection)
	if method := rt.LookupMethod(rt.GetObjectClass(row.Ptr), applyCollection); method != nil && method != base {
		attrs := item.ptr
		if attrs == 0 {
			attrs = e.makeCollectionAttributes(a)
		}
		rt.CallObjC(row.Ptr, applyCollection, attrs)
	}
}
