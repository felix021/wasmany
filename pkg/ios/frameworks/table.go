package frameworks

import (
	"math"
	"sort"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type tableIndex struct{ section, row int }
type tableCell struct {
	displayed                             bool
	kind, displayPath                     uint64
	supplementary                         bool
	customAppearance                      bool
	needsMeasure                          bool
	reuseID, content, label, detail, path uint64
	bgView                                uint64
	nib                                   uint64
	style                                 uint64
	internalKey                           string
}
type tableView struct {
	display          collectionDisplayCallbacks
	decorations      *collectionDecorations
	reloadSections   map[int]bool
	grid             *collectionGrid
	supplementary    *collectionSupplementary
	heights          *rowHeights
	sectionBands     []tableSectionBand
	hfClasses        map[string]*objc.Class
	hfNibs           map[string]uint64
	hfPool           map[string][]uint64
	activeHeaders    map[int]uint64
	activeFooters    map[int]uint64
	style            uint64
	secHeaderHeight  float64
	secFooterHeight  float64
	estHeaderHeight  float64
	estFooterHeight  float64
	estimate         float64
	source, delegate uint64
	height, offset   float64
	dirty, busy      bool
	ends             []int // cumulative row counts, including empty sections
	classes          map[string]*objc.Class
	nibs             map[string]uint64
	pool             map[string][]uint64
	rows             map[int]uint64
	paths            map[tableIndex]uint64
	first, end       int
	width            float64
	selected         uint64
}

func (v *UIViewNode) tableData() *tableView {
	if v.table == nil {
		v.table = &tableView{
			height:          -1,
			estimate:        -1,
			secHeaderHeight: -1,
			secFooterHeight: -1,
			estHeaderHeight: -1,
			estFooterHeight: -1,
			dirty:           true,
			classes:         make(map[string]*objc.Class),
			pool:            make(map[string][]uint64),
			rows:            make(map[int]uint64),
			paths:           make(map[tableIndex]uint64),
		}
	}
	return v.table
}

func (v *UIViewNode) cellData() *tableCell {
	if v.cell == nil {
		v.cell = &tableCell{}
	}
	return v.cell
}

func (t *tableView) total() int {
	if len(t.ends) == 0 {
		return 0
	}
	return t.ends[len(t.ends)-1]
}

func (t *tableView) start(section int) int {
	if section == 0 {
		return 0
	}
	return t.ends[section-1]
}

func (t *tableView) index(rt *objc.Runtime, path uint64) int {
	if obj := rt.GetHostObj(path); obj != nil {
		if p, ok := obj.Data.(tableIndex); ok && p.section >= 0 && p.section < len(t.ends) && p.row >= 0 && p.row < t.ends[p.section]-t.start(p.section) {
			return t.start(p.section) + p.row
		}
	}
	return -1
}

func (t *tableView) path(rt *objc.Runtime, index int) uint64 {
	section := sort.SearchInts(t.ends, index+1)
	return t.itemPath(rt, tableIndex{section, index - t.start(section)})
}

func (t *tableView) itemPath(rt *objc.Runtime, key tableIndex) uint64 {
	if p := t.paths[key]; p != 0 {
		return p
	}
	p := rt.AllocHostObj("NSIndexPath", key)
	t.paths[key] = p
	return p
}

func (e *Env) registerTableView() {
	rt := e.RT
	rt.Mem.Write64(rt.AllocDataSymbol("_UITableViewAutomaticDimension", 8), math.Float64bits(-1))
	rt.RegisterHostClass("NSIndexPath", "NSObject")
	for _, sel := range []string{"indexPathForRow:inSection:", "indexPathForItem:inSection:"} {
		rt.AddClassMethod("NSIndexPath", sel, func(rt *objc.Runtime, self uint64, sel string) {
			rt.CPU.X[0] = rt.AllocHostObj("NSIndexPath", tableIndex{int(rt.CPU.X[3]), int(rt.CPU.X[2])})
		})
	}
	for _, sel := range []string{"section", "row", "item"} {
		rt.AddMethod("NSIndexPath", sel, func(rt *objc.Runtime, self uint64, sel string) {
			p, _ := rt.EnsureHostObj(self).Data.(tableIndex)
			rt.CPU.X[0] = uint64(p.row)
			if sel == "section" {
				rt.CPU.X[0] = uint64(p.section)
			}
		})
	}

	rt.AddMethod("NSIndexPath", "isEqual:", func(rt *objc.Runtime, self uint64, sel string) {
		path, ok := rt.EnsureHostObj(self).Data.(tableIndex)
		other := rt.GetHostObj(rt.CPU.X[2])
		rt.CPU.X[0] = 0
		if ok && other != nil {
			if rhs, valid := other.Data.(tableIndex); valid && rhs == path {
				rt.CPU.X[0] = 1
			}
		}
	})
	rt.AddMethod("NSIndexPath", "hash", func(rt *objc.Runtime, self uint64, sel string) {
		path, _ := rt.EnsureHostObj(self).Data.(tableIndex)
		rt.CPU.X[0] = uint64(path.section)*31 + uint64(path.row)
	})
	for _, sel := range []string{"copy", "copyWithZone:"} {
		rt.AddMethod("NSIndexPath", sel, func(rt *objc.Runtime, self uint64, sel string) {
			rt.CPU.X[0] = self
		})
	}

	e.registerUINib()
	e.registerFlowLayout()
	e.registerListMethods(false)
	e.registerListMethods(true)
	e.registerTableSectionMethods()
}

func (e *Env) registerListMethods(collection bool) {
	rt := e.RT
	table, cell := "UITableView", "UITableViewCell"
	initController, initView, getter, setter := "initWithStyle:", "initWithFrame:style:", "tableView", "setTableView:"
	register := "registerClass:forCellReuseIdentifier:"
	registerNib := "registerNib:forCellReuseIdentifier:"
	dequeue := []string{"dequeueReusableCellWithIdentifier:", "dequeueReusableCellWithIdentifier:forIndexPath:"}
	count, lookup, visible, selected := "numberOfRowsInSection:", "cellForRowAtIndexPath:", "indexPathsForVisibleRows", "indexPathForSelectedRow"
	scroll, deselect := "scrollToRowAtIndexPath:atScrollPosition:animated:", "deselectRowAtIndexPath:animated:"
	if collection {
		table, cell = "UICollectionView", "UICollectionViewCell"
		initController, initView, getter, setter = "initWithCollectionViewLayout:", "initWithFrame:collectionViewLayout:", "collectionView", "setCollectionView:"
		register = "registerClass:forCellWithReuseIdentifier:"
		registerNib = "registerNib:forCellWithReuseIdentifier:"
		dequeue = []string{"dequeueReusableCellWithReuseIdentifier:forIndexPath:"}
		count, lookup, visible, selected = "numberOfItemsInSection:", "cellForItemAtIndexPath:", "indexPathsForVisibleItems", "indexPathsForSelectedItems"
		scroll, deselect = "scrollToItemAtIndexPath:atScrollPosition:animated:", "deselectItemAtIndexPath:animated:"
	}
	controller := table + "Controller"
	rt.RegisterHostClass(controller, "UIViewController")
	rt.AddMethod(controller, initController, func(rt *objc.Runtime, self uint64, sel string) {
		rt.EnsureHostObj(self).Props["listInitArgument"] = rt.CPU.X[2]
		rt.CPU.X[0] = self
	})
	rt.AddMethod(controller, "loadView", func(rt *objc.Runtime, self uint64, sel string) {
		if e.getVC(self).View != 0 {
			return
		}
		w, h, _ := e.screenSize()
		rt.WriteRectRegs(0, 0, w, h)
		ptr := rt.CallObjC(rt.AllocHostObj(table, nil), initView, rt.EnsureHostObj(self).Props["listInitArgument"])
		rt.CallObjC(self, setter, ptr)
	})
	rt.AddMethod(controller, getter, func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = rt.CallObjC(self, "view") })
	rt.AddMethod(controller, setter, func(rt *objc.Runtime, self uint64, sel string) {
		ptr := rt.CPU.X[2]
		e.getVC(self).View = ptr
		if ptr != 0 {
			e.getView(ptr).OwnerVC = self
			rt.CallObjC(ptr, "setDataSource:", self)
			rt.CallObjC(ptr, "setDelegate:", self)
		}
	})
	if !collection {
		rt.AddMethod(table, "initWithFrame:style:", func(rt *objc.Runtime, self uint64, sel string) {
			t := e.getView(self).tableData()
			t.style = rt.CPU.X[2]
			rt.CPU.X[0] = rt.CallObjC(self, "initWithFrame:")
		})
	}
	rt.AddMethod(table, "setDataSource:", func(rt *objc.Runtime, self uint64, sel string) {
		t := e.getView(self).tableData()
		t.source = rt.CPU.X[2]
		t.dirty = true
	})
	rt.AddMethod(table, "dataSource", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = e.getView(self).tableData().source })
	rt.AddMethod(table, "setDelegate:", func(rt *objc.Runtime, self uint64, sel string) {
		t := e.getView(self).tableData()
		if t.delegate != rt.CPU.X[2] {
			t.delegate = rt.CPU.X[2]
			if collection {
				t.setCollectionDisplayCallbacks(rt)
			}
			t.width = -1
		}
	})
	rt.AddMethod(table, "delegate", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = e.getView(self).tableData().delegate })
	if !collection {
		rt.AddMethod(table, "setEstimatedRowHeight:", func(rt *objc.Runtime, self uint64, sel string) {
			t := e.getView(self).tableData()
			h := rt.CPU.GetD(0)
			if !(h == 0 || h >= 1 && h <= 1e6) {
				h = -1
			}
			if t.estimate != h {
				t.estimate = h
				t.width = -1
			}
		})
		rt.AddMethod(table, "estimatedRowHeight", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.SetD(0, e.getView(self).tableData().estimate) })
		rt.AddMethod(table, "rectForRowAtIndexPath:", func(rt *objc.Runtime, self uint64, sel string) {
			v := e.getView(self)
			t := v.tableData()
			e.layoutTable(v)
			var rect [4]float64
			if i := t.index(rt, rt.CPU.X[2]); i >= 0 {
				rect = t.itemFrame(i, v.Frame[2])
			}
			rt.WriteRectRegs(rect[0], rect[1], rect[2], rect[3])
		})
		rt.AddMethod(table, "setRowHeight:", func(rt *objc.Runtime, self uint64, sel string) {
			t := e.getView(self).tableData()
			h := rt.CPU.GetD(0)
			if !(h == -1 || h >= 1 && h <= 1e6) {
				h = 44
			}
			if t.height != h {
				t.height = h
				t.width = -1
			}
		})
		rt.AddMethod(table, "rowHeight", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.SetD(0, e.getView(self).tableData().height) })
	}
	rt.AddMethod(table, register, func(rt *objc.Runtime, self uint64, sel string) {
		t := e.getView(self).tableData()
		key := rt.GoString(rt.CPU.X[3])
		if cls := rt.ClassByAddr[rt.CPU.X[2]]; cls != nil {
			t.classes[key] = cls
		} else {
			delete(t.classes, key)
		}
		delete(t.nibs, key)
		delete(t.pool, key)
	})
	rt.AddMethod(table, registerNib, func(rt *objc.Runtime, self uint64, _ string) {
		t := e.getView(self).tableData()
		key := rt.GoString(rt.CPU.X[3])
		if p := rt.CPU.X[2]; p != 0 {
			if t.nibs == nil {
				t.nibs = make(map[string]uint64)
			}
			t.nibs[key] = p
		} else {
			delete(t.nibs, key)
		}
		delete(t.classes, key)
		delete(t.pool, key)
	})
	for _, sel := range dequeue {
		rt.AddMethod(table, sel, func(rt *objc.Runtime, self uint64, sel string) {
			t := e.getView(self).tableData()
			id := rt.CPU.X[2]
			key := rt.GoString(id)
			var frame [4]float64
			sized := false
			if g := t.grid; collection && g != nil && (g.custom != nil || g.frames != nil || g.self != nil) {
				if i := t.index(rt, rt.CPU.X[3]); i >= 0 {
					if g.custom == nil || g.measuringFlow {
						frame, sized = t.itemFrame(i, 0), true
					} else if item, ok := g.custom.items[i]; ok {
						frame, sized = item.attributes.frame, true
					}
				}
			}
			var ptr uint64
			if free := t.pool[key]; len(free) > 0 {
				ptr = free[len(free)-1]
				t.pool[key] = free[:len(free)-1]
				rt.CallObjC(ptr, "prepareForReuse")
			} else if nibObject := t.nibs[key]; nibObject != 0 {
				ptr = e.instantiateReusableNib(nibObject, cell)
				if ptr != 0 {
					c := e.getView(ptr).cellData()
					c.nib, c.reuseID = nibObject, id
				}
			} else if cls := t.classes[key]; cls != nil {
				ptr = rt.AllocInstance(cls)
				if collection && t.grid != nil {
					size := t.grid.layout.size
					if sized {
						size = [2]float64{frame[2], frame[3]}
					}
					rt.WriteRectRegs(0, 0, size[0], size[1])
					ptr = rt.CallObjC(ptr, "initWithFrame:")
					if ptr != 0 {
						e.getView(ptr).cellData().reuseID = id
					}
				} else {
					ptr = rt.CallObjC(ptr, "initWithStyle:reuseIdentifier:", 0, id)
				}
			}
			if ptr != 0 && sized {
				e.setListCellFrame(e.getView(ptr), frame)
			}
			rt.CPU.X[0] = ptr
		})
	}
	if !collection {
		rt.AddMethod(cell, "initWithStyle:reuseIdentifier:", func(rt *objc.Runtime, self uint64, sel string) {
			c := e.getView(self).cellData()
			c.style = rt.CPU.X[2]
			c.reuseID = rt.CPU.X[3]
			rt.CPU.X[0] = self
		})
	}
	rt.AddMethod(cell, "isSelected", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 0
		if e.getView(self).Selected {
			rt.CPU.X[0] = 1
		}
	})
	rt.AddMethod(cell, "setSelected:", func(rt *objc.Runtime, self uint64, sel string) { e.getView(self).Selected = rt.CPU.X[2] != 0 })
	rt.AddMethod(cell, "reuseIdentifier", func(rt *objc.Runtime, self uint64, sel string) { rt.CPU.X[0] = e.getView(self).cellData().reuseID })
	rt.AddMethod(cell, "prepareForReuse", func(rt *objc.Runtime, self uint64, sel string) { e.getView(self).Selected = false })
	rt.AddMethod(cell, "contentView", func(rt *objc.Runtime, self uint64, sel string) {
		c := e.getView(self).cellData()
		if c.content == 0 {
			c.content = rt.AllocHostObj("UIView", nil)
			content := e.getView(c.content)
			content.Frame = e.getView(self).Bounds
			content.Bounds = content.Frame
			rt.CallObjC(self, "addSubview:", c.content)
		}
		rt.CPU.X[0] = c.content
	})
	if !collection {
		for _, sel := range []string{"textLabel", "detailTextLabel"} {
			rt.AddMethod(cell, sel, func(rt *objc.Runtime, self uint64, sel string) {
				c := e.getView(self).cellData()
				label := &c.label
				if sel == "detailTextLabel" {
					if c.style == 0 {
						rt.CPU.X[0] = 0
						return
					}
					label = &c.detail
				}
				if *label == 0 {
					*label = rt.AllocHostObj("UILabel", nil)
					rt.CallObjC(rt.CallObjC(self, "contentView"), "addSubview:", *label)
				}
				rt.CPU.X[0] = *label
			})
		}
	}
	rt.AddMethod(table, "reloadData", func(rt *objc.Runtime, self uint64, sel string) {
		v := e.getView(self)
		v.tableData().dirty = true
		e.layoutTable(v)
	})
	for _, sel := range []string{"numberOfSections", count, lookup, "indexPathForCell:", "visibleCells", visible, selected, "contentSize", "contentOffset"} {
		rt.AddMethod(table, sel, func(rt *objc.Runtime, self uint64, sel string) {
			v := e.getView(self)
			t := v.tableData()
			arg := rt.CPU.X[2]
			e.layoutTable(v)
			rt.CPU.X[0] = 0
			switch sel {
			case "numberOfSections":
				rt.CPU.X[0] = uint64(len(t.ends))
			case count:
				if arg < uint64(len(t.ends)) {
					rt.CPU.X[0] = uint64(t.ends[arg] - t.start(int(arg)))
				}
			case lookup:
				rt.CPU.X[0] = t.rows[t.index(rt, arg)]
			case "indexPathForCell:":
				if obj := rt.GetHostObj(arg); obj != nil {
					if n, ok := obj.Data.(*UIViewNode); ok && n.Superview == self && n.cell != nil {
						rt.CPU.X[0] = n.cell.path
					}
				}
			case selected:
				rt.CPU.X[0] = t.selected
				if collection {
					var paths []uint64
					if t.selected != 0 {
						paths = append(paths, t.selected)
					}
					rt.CPU.X[0] = e.MakeNSArray(paths)
				}
			case "contentSize":
				size := t.contentSize(v)
				rt.CPU.SetD(0, size[0])
				rt.CPU.SetD(1, size[1])
			case "contentOffset":
				rt.CPU.SetD(uint32(1-t.axis()), 0)
				rt.CPU.SetD(uint32(t.axis()), t.offset)
			default:
				var items []uint64
				if t.grid != nil && t.grid.custom != nil {
					for _, ordered := range t.grid.custom.order {
						if ordered.category != collectionCellElement {
							continue
						}
						p := t.rows[ordered.index]
						row := e.getView(p)
						if row == nil || row.Hidden || row.Alpha <= 0 {
							continue
						}
						if sel == visible {
							p = t.path(rt, ordered.index)
						}
						items = append(items, p)
					}
					rt.CPU.X[0] = e.MakeNSArray(items)
					return
				}
				for i := t.first; i < t.end; i++ {
					p := t.rows[i]
					if p == 0 {
						continue
					}
					var r [4]float64
					if collection {
						r = e.getView(p).Frame
					} else {
						r = t.itemFrame(i, v.Frame[2])
					}
					a := t.axis()
					if r[a]+r[a+2] > t.offset && r[a] < t.offset+v.Frame[a+2] {
						if sel == visible {
							p = t.path(rt, i)
						}
						items = append(items, p)
					}
				}
				rt.CPU.X[0] = e.MakeNSArray(items)
			}
		})
	}
	for _, sel := range []string{"setContentOffset:", "setContentOffset:animated:"} {
		rt.AddMethod(table, sel, func(rt *objc.Runtime, self uint64, sel string) {
			v := e.getView(self)
			t := v.tableData()
			offset := [2]float64{rt.CPU.GetD(0), rt.CPU.GetD(1)}
			axis := 1
			if t.grid != nil {
				if !t.grid.nativeFlow {
					if !t.grid.custom.prepared || t.grid.custom.generation != t.grid.layout.generation {
						e.layoutTable(v)
					}
					axis = t.axis()
				} else if t.grid.layout.horizontal {
					axis = 0
				}
			}
			e.ScrollTable(self, offset[axis])
		})
	}
	rt.AddMethod(table, scroll, func(rt *objc.Runtime, self uint64, sel string) {
		v := e.getView(self)
		t := v.tableData()
		if collection && t.busy {
			return
		}
		grid := t.grid
		e.layoutTable(v)
		if t.grid != grid {
			return
		}
		if index := t.index(rt, rt.CPU.X[2]); index >= 0 {
			if t.heights != nil && !t.busy {
				// Alignment depends on the target and the rows directly above it.
				t.busy = true
				for i, remaining := index, v.Frame[3]; i >= 0 && index-i < 2048 && remaining > 0; i-- {
					remaining -= t.measure(e, v, i)
				}
				t.busy = false
			}
			var r [4]float64
			a := t.axis()
			if grid != nil && grid.custom != nil {
				attr := e.collectionAttributes(t.customAttributesForItem(rt, grid, index))
				if attr == nil || !validCustomCollectionFrame(attr.frame) {
					return
				}
				r = attr.frame
			} else {
				r = t.itemFrame(index, v.Frame[2])
			}
			delta := v.Frame[a+2] - r[a+2]
			pos := rt.CPU.X[3]
			if collection {
				if a == 0 {
					pos >>= 3
				}
				if pos == 4 {
					pos = 3
				}
			}
			if grid != nil && grid.self != nil {
				s := grid.self
				s.align, s.item, s.position = true, index, pos
				defer func() { s.align = false }()
			}
			e.ScrollTable(self, alignedListOffset(t.offset, r[a], delta, pos))
		}
	})
	rt.AddMethod(table, deselect, func(rt *objc.Runtime, self uint64, sel string) {
		t := e.getView(self).tableData()
		if t.index(rt, t.selected) == t.index(rt, rt.CPU.X[2]) {
			if ptr := t.rows[t.index(rt, t.selected)]; ptr != 0 {
				e.getView(ptr).Selected = false
			}
			t.selected = 0
		}
	})
}

func alignedListOffset(current, start, slack float64, position uint64) float64 {
	switch position {
	case 2:
		return start - slack/2
	case 3:
		return start - slack
	case 0:
		return max(start-slack, min(start, current))
	}
	return start
}

// ScrollTable moves a live table without allocating cells for skipped rows.
func (e *Env) ScrollTable(ptr uint64, y float64) bool {
	obj := e.RT.GetHostObj(ptr)
	if obj == nil || math.IsNaN(y) || math.IsInf(y, 0) {
		return false
	}
	v, ok := obj.Data.(*UIViewNode)
	if !ok || v.table == nil {
		return false
	}
	t := v.table
	if t.busy {
		return false
	}
	old := t.offset
	t.offset = y
	e.layoutTable(v)
	if old != t.offset && e.RT.LookupMethod(e.RT.GetObjectClass(t.delegate), "scrollViewDidScroll:") != nil {
		e.RT.CallObjC(t.delegate, "scrollViewDidScroll:", ptr)
	}
	return true
}

func (t *tableView) bindCell(e *Env, v *UIViewNode, i int, cellSel, cellClass string) uint64 {
	rt := e.RT
	ptr := t.rows[i]
	if ptr == 0 {
		path := t.path(rt, i)
		ptr = rt.CallObjC(t.source, cellSel, v.Ptr, path)
		if !rt.IsKindOfClass(ptr, rt.Classes[cellClass]) {
			return 0
		}
		row := e.getView(ptr)
		if row.Superview != 0 {
			return 0
		}
		row.Superview = v.Ptr
		cell := row.cellData()
		cell.path = path
		t.rows[i] = ptr
		if t.grid != nil && t.grid.self != nil {
			_, measured := t.grid.self.sizes[i]
			cell.needsMeasure = !measured || t.grid.self.invalid[i]
		}
		if t.heights != nil && t.heights.automatic[i] {
			t.heights.changed = true
		}
	}
	return ptr
}

func (t *tableView) recycleOutside(e *Env, first, end int) {
	for index := range t.rows {
		if index >= first && index < end && (t.heights == nil || t.heights.measured[index] > 0 || t.heights.automatic[index]) {
			continue
		}
		t.recycleCell(e, index)
	}
}

func (t *tableView) recycleCell(e *Env, index int) {
	ptr := t.rows[index]
	if ptr == 0 {
		return
	}
	delete(t.rows, index)
	row := e.getView(ptr)
	c := row.cellData()
	e.endCollectionElementDisplay(row)
	row.Superview = 0
	c.path = 0
	if c.customAppearance {
		row.Hidden, row.Alpha = false, 1
		c.customAppearance = false
	}
	if c.reuseID != 0 {
		rt := e.RT
		key := rt.GoString(c.reuseID)
		cls := t.classes[key]
		if c.nib == t.nibs[key] && (cls == nil || rt.GetObjectClass(ptr) == cls) {
			t.pool[key] = append(t.pool[key], ptr)
		}
	}
}

func (e *Env) layoutTable(v *UIViewNode) {
	t := v.table
	if t == nil || t.busy {
		return
	}
	t.busy = true
	defer func() { t.busy = false }()
	if t.display != (collectionDisplayCallbacks{}) {
		defer e.updateCollectionDisplay(v)
	}
	rt := e.RT
	sectionSel, countSel, cellSel, cellClass := "numberOfSectionsInTableView:", "tableView:numberOfRowsInSection:", "tableView:cellForRowAtIndexPath:", "UITableViewCell"
	if t.grid != nil {
		sectionSel, countSel, cellSel, cellClass = "numberOfSectionsInCollectionView:", "collectionView:numberOfItemsInSection:", "collectionView:cellForItemAtIndexPath:", "UICollectionViewCell"
	}
	reload, sections := t.dirty, t.reloadSections
	t.dirty, t.reloadSections = false, nil
	if reload {
		t.recycleOutside(e, 0, 0)
		t.recycleAllSectionViews(e, v.Ptr)
		if s := t.supplementary; s != nil {
			for key, ptr := range s.rows {
				s.recycle(e, key, ptr)
			}
			s.queried = false
		}
		if d := t.decorations; d != nil {
			var kinds map[string]decorationRegistration
			sameLayout := t.grid != nil && d.layout == t.grid.ptr
			if sameLayout && t.grid.layout.decorations != nil {
				kinds = t.grid.layout.decorations.kinds
			}
			for key, ptr := range d.rows {
				d.recycle(e, key, ptr, kinds[key.kind])
			}
			if !sameLayout {
				t.decorations = nil
			}
		}
		t.ends = t.ends[:0]
		t.selected = 0
		if t.source != 0 {
			sections := 1
			if rt.LookupMethod(rt.GetObjectClass(t.source), sectionSel) != nil {
				sections = min(65536, int(rt.CallObjC(t.source, sectionSel, v.Ptr)))
			}
			for i := 0; i < sections; i++ {
				count := int(rt.CallObjC(t.source, countSel, v.Ptr, uint64(i)))
				t.ends = append(t.ends, t.total()+max(0, min(count, 1<<30-t.total())))
			}
		}
	} else if len(sections) != 0 {
		reload = t.reloadCollectionSections(e, v, sections)
	}
	if g := t.grid; g != nil && g.custom != nil {
		if g.nativeFlow {
			e.layoutFlowSubclass(v, reload)
		} else {
			e.layoutCustomCollection(v, reload)
		}
		return
	}
	width, height := v.Frame[2], v.Frame[3]
	if t.grid == nil && (reload || width != t.width) {
		old := t.heights
		t.resetHeights(rt, v.Ptr)
		t.updateTableSectionBands(e, v)
		if !reload && old != nil && t.heights != nil && t.offset > 0 {
			// Preserve the row and the in-row offset when the viewport changes.
			anchor := min(old.count-1, old.index(t.offset))
			if t.offset+height >= old.top(old.count) {
				t.offset = t.extent() - height
			} else {
				t.offset = t.heights.top(anchor) + min(t.offset-old.top(anchor), t.heights.estimate-1)
			}
		}
	}
	grid := t.grid
	changed := t.updateGrid(rt, v, reload)
	if t.grid != grid {
		return
	}
	length := v.Frame[2+t.axis()]
	t.offset = max(0, min(t.offset, t.extent()-length))
	first, end := 0, 0
	if width > 0 && height > 0 && t.total() > 0 {
		if t.heights != nil {
			h := t.heights
			first, end = t.measuredWindow(e, v, length)
			changed = changed || h.changed
			h.changed = false
		} else if grid != nil && grid.self != nil {
			var measured bool
			first, end, measured = t.measuredCollectionWindow(e, v, length)
			changed = changed || measured
			if t.grid != grid {
				return
			}
		} else {
			first, end = t.window(length)
		}
	}
	if !reload && !changed && t.first == first && t.end == end && t.width == width {
		if grid != nil && (len(grid.sections) > 0 || t.supplementary != nil) {
			e.layoutFlowSupplementary(v, false)
		} else if grid == nil && len(t.sectionBands) > 0 {
			e.layoutTableSectionViews(v, false)
		}
		return
	}
	t.first, t.end, t.width = first, end, width
	t.recycleOutside(e, first, end)
	t.clearListSubviews(e, v)
	for i := first; i < end; i++ {
		if t.heights != nil && t.heights.measured[i] == 0 {
			continue
		}
		ptr := t.bindCell(e, v, i, cellSel, cellClass)
		if ptr == 0 {
			continue
		}
		v.Subviews = append(v.Subviews, ptr)
		row := e.getView(ptr)
		c := row.cell
		row.Selected = c.path == t.selected
		e.setListCellFrame(row, t.itemFrame(i, width))
		h := row.Bounds[3]
		if c.detail != 0 {
			h *= 0.55
			e.getView(c.detail).Frame = [4]float64{16, h, max(0, width-32), row.Bounds[3] - h}
		}
		if c.label != 0 {
			e.getView(c.label).Frame = [4]float64{16, 0, max(0, width-32), h}
		}
	}
	if grid != nil && t.grid == grid && (len(grid.sections) > 0 || t.supplementary != nil) {
		e.layoutFlowSupplementary(v, true)
	} else if grid == nil && len(t.sectionBands) > 0 {
		e.layoutTableSectionViews(v, true)
	}
}

func (t *tableView) clearListSubviews(e *Env, v *UIViewNode) {
	keep := v.Subviews[:0]
	for _, ptr := range v.Subviews {
		if e.getView(ptr).cell == nil {
			keep = append(keep, ptr)
		}
	}
	v.Subviews = keep
	v.layout = nil
}

func (e *Env) setListCellFrame(row *UIViewNode, frame [4]float64) {
	row.Frame = frame
	row.Bounds = [4]float64{0, 0, frame[2], frame[3]}
	if row.cell != nil && row.cell.content != 0 {
		content := e.getView(row.cell.content)
		content.Frame = row.Bounds
		content.Bounds = row.Bounds
	}
}

// TapTableRow ignores an event if its cell has been reused since the last snapshot.
func (e *Env) TapTableRow(ptr, path uint64) bool {
	obj := e.RT.GetHostObj(ptr)
	if obj == nil || path == 0 {
		return false
	}
	row, ok := obj.Data.(*UIViewNode)
	return ok && row.cell != nil && row.cell.path == path && e.TapView(ptr)
}
