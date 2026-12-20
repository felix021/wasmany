package frameworks

import (
	"slices"
	"sort"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

func (e *Env) registerCollectionSectionReload() {
	rt := e.RT
	rt.AddMethod("UICollectionView", "reloadSections:", func(rt *objc.Runtime, self uint64, _ string) {
		set := rt.CPU.X[2]
		if set == 0 {
			return
		}
		v := e.getView(self)
		t := v.tableData()
		if t.dirty {
			e.layoutTable(v)
			return
		}
		indexes := readIndexSet(rt, set)
		for _, span := range indexes {
			for section, end := min(uint64(len(t.ends)), span[0]), min(uint64(len(t.ends)), span[1]); section < end; section++ {
				if t.reloadSections == nil {
					t.reloadSections = make(map[int]bool)
				}
				t.reloadSections[int(section)] = true
			}
		}
		e.layoutTable(v)
	})
}

func (t *tableView) reloadCollectionSections(e *Env, v *UIViewNode, sections map[int]bool) bool {
	rt := e.RT
	g := t.grid
	oldEnds := t.ends
	ends := slices.Clone(oldEnds)
	for i, end := range oldEnds {
		count := end - t.start(i)
		if sections[i] {
			count = int(rt.CallObjC(t.source, "collectionView:numberOfItemsInSection:", v.Ptr, uint64(i)))
			if t.grid != g {
				return false
			}
		}
		var previous int
		if i > 0 {
			previous = ends[i-1]
		}
		ends[i] = previous + max(0, min(count, 1<<30-previous))
	}
	for i := range t.rows {
		section := sort.SearchInts(oldEnds, i+1)
		if sections[section] || (section < len(ends) && i-t.start(section) >= ends[section]-sectionStart(ends, section)) {
			t.recycleCell(e, i)
			if t.grid != g {
				return false
			}
		}
	}
	if s := t.supplementary; s != nil {
		for key, ptr := range s.rows {
			if sections[key.path.section] {
				s.recycle(e, key, ptr)
				if t.grid != g {
					return false
				}
			}
		}
		s.queried = false
	}
	if d := t.decorations; d != nil && g.layout.decorations != nil {
		for key, ptr := range d.rows {
			if sections[key.path.section] {
				d.recycle(e, key, ptr, g.layout.decorations.kinds[key.kind])
			}
		}
	}
	selectedIndex := t.index(rt, t.selected)
	if selectedIndex >= 0 {
		path := rt.GetHostObj(t.selected).Data.(tableIndex)
		if sections[path.section] {
			t.selected = 0
		}
	}
	t.ends = ends
	if !slices.Equal(oldEnds, ends) {
		rows := make(map[int]uint64, len(t.rows))
		for _, ptr := range t.rows {
			rows[t.index(rt, e.getView(ptr).cell.path)] = ptr
		}
		t.rows = rows
	}
	return true
}

func sectionStart(ends []int, section int) int {
	if section == 0 {
		return 0
	}
	return ends[section-1]
}
