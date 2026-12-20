package frameworks

import "github.com/felix021/wasmany/pkg/ios/objc"

const decorationAttributes = "layoutAttributesForDecorationViewOfKind:atIndexPath:"

type decorationRegistration struct {
	class *objc.Class
	nib   uint64
}

type collectionDecorationRegistration struct {
	kinds map[string]decorationRegistration
}

func (r decorationRegistration) matches(e *Env, row *UIViewNode) bool {
	return row.cell.nib == r.nib && (r.nib != 0 || r.class == e.RT.GetObjectClass(row.Ptr))
}

type collectionDecorations struct {
	layout         uint64
	rows           map[supplementaryKey]uint64
	pool           map[string][]uint64
	items, scratch map[supplementaryKey]collectionLayoutItem
}

func (e *Env) registerCollectionDecorations() {
	rt := e.RT
	const cls = "UICollectionViewLayout"
	for _, sel := range []string{"registerClass:forDecorationViewOfKind:", "registerNib:forDecorationViewOfKind:"} {
		rt.AddMethod(cls, sel, func(rt *objc.Runtime, self uint64, sel string) {
			arg, kind := rt.CPU.X[2], rt.GoString(rt.CPU.X[3])
			if kind == "" {
				return
			}
			var registration decorationRegistration
			if sel == "registerNib:forDecorationViewOfKind:" {
				registration.nib = arg
			} else if arg != 0 {
				registration.class = rt.ClassByAddr[arg]
				base := rt.Classes["UICollectionReusableView"]
				for c := registration.class; c != base; c = c.Super {
					if c == nil {
						return
					}
				}
			}
			layout := flow(rt, self)
			if layout.decorations == nil {
				layout.decorations = &collectionDecorationRegistration{kinds: make(map[string]decorationRegistration)}
			}
			kinds := layout.decorations.kinds
			if kinds[kind] == registration {
				return
			}
			if registration == (decorationRegistration{}) {
				delete(kinds, kind)
			} else {
				kinds[kind] = registration
			}
			layout.generation++
			if view := e.getView(layout.collection); view != nil && view.table != nil {
				if d := view.table.decorations; d != nil && d.layout == self {
					delete(d.pool, kind)
				}
			}
		})
	}
	rt.AddMethod(cls, decorationAttributes, func(rt *objc.Runtime, self uint64, _ string) {
		kind, path := rt.CPU.X[2], rt.CPU.X[3]
		rt.CPU.X[0] = 0
		if v := e.getView(flow(rt, self).collection); v != nil {
			e.layoutTable(v)
			if d := v.table.decorations; d != nil && d.layout == self {
				if key, ok := collectionElementKey(rt, kind, path); ok {
					rt.CPU.X[0] = d.items[key].ptr
				}
			}
		}
	})
}

func (t *tableView) decorationData(layout uint64) *collectionDecorations {
	if t.decorations == nil {
		t.decorations = &collectionDecorations{
			layout: layout,
			rows:   make(map[supplementaryKey]uint64),
			pool:   make(map[string][]uint64),
		}
	}
	return t.decorations
}

func (d *collectionDecorations) start() {
	if d.scratch == nil {
		d.scratch = make(map[supplementaryKey]collectionLayoutItem)
	}
	clear(d.scratch)
}

func (d *collectionDecorations) recycle(e *Env, key supplementaryKey, ptr uint64, registration decorationRegistration) {
	delete(d.rows, key)
	row := e.getView(ptr)
	row.Superview, row.Hidden, row.Alpha = 0, false, 1
	if registration.matches(e, row) {
		d.pool[key.kind] = append(d.pool[key.kind], ptr)
	}
}

func (d *collectionDecorations) finish(e *Env, kinds map[string]decorationRegistration) {
	for key, ptr := range d.rows {
		registration := kinds[key.kind]
		if _, keep := d.scratch[key]; !keep || !registration.matches(e, e.getView(ptr)) {
			d.recycle(e, key, ptr, registration)
		}
	}
	d.items, d.scratch = d.scratch, d.items
}

func (e *Env) mountDecoration(v *UIViewNode, key supplementaryKey, registration decorationRegistration, force bool) {
	if registration == (decorationRegistration{}) {
		return
	}
	t := v.table
	d := t.decorations
	item := d.items[key]
	ptr := d.rows[key]
	if ptr == 0 {
		rt := e.RT
		if pool := d.pool[key.kind]; len(pool) != 0 {
			ptr = pool[len(pool)-1]
			d.pool[key.kind] = pool[:len(pool)-1]
			rt.CallObjC(ptr, "prepareForReuse")
		} else if registration.nib != 0 {
			ptr = e.instantiateReusableNib(registration.nib, "UICollectionReusableView")
		} else {
			f := item.attributes.frame
			rt.WriteRectRegs(f[0], f[1], f[2], f[3])
			ptr = rt.CallObjC(rt.AllocInstance(registration.class), "initWithFrame:")
		}
		if !rt.IsKindOfClass(ptr, rt.Classes["UICollectionReusableView"]) || e.getView(ptr).Superview != 0 {
			return
		}
		d.rows[key] = ptr
		row := e.getView(ptr)
		row.Superview = v.Ptr
		row.cellData().nib = registration.nib
		force = true
	}
	v.Subviews = append(v.Subviews, ptr)
	if force || item != d.scratch[key] {
		e.applyCollectionAppearance(e.getView(ptr), item)
	}
}
