package frameworks

import (
	"math"
	"sort"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type flowLayout struct {
	decorations *collectionDecorationRegistration
	size        [2]float64
	estimate    [2]float64
	bands       [2][2]float64
	pins        [2]bool
	inset       [4]float64
	line, gap   float64
	horizontal  bool
	generation  uint64
	collection  uint64
}

type flowSectionLayout struct {
	inset [4]float64
	line  float64
	gap   float64
	lanes int
	pitch float64
}

func flow(rt *objc.Runtime, ptr uint64) *flowLayout {
	obj := rt.EnsureHostObj(ptr)
	if f, ok := obj.Data.(*flowLayout); ok {
		return f
	}
	f := &flowLayout{size: [2]float64{50, 50}, line: 10, gap: 10}
	obj.Data = f
	return f
}

func (e *Env) registerFlowLayout() {
	rt := e.RT
	const cls = "UICollectionViewFlowLayout"
	e.registerCollectionFitting()
	e.registerCollectionLayout()
	e.registerCollectionSupplementary()
	e.registerCollectionDecorations()
	e.registerCollectionSectionReload()
	e.registerFlowSupplementary()
	e.registerFlowGeometryMethods()
	for _, sel := range []string{"itemSize", "setItemSize:", "estimatedItemSize", "setEstimatedItemSize:", "sectionInset", "setSectionInset:", "minimumLineSpacing", "setMinimumLineSpacing:", "minimumInteritemSpacing", "setMinimumInteritemSpacing:", "scrollDirection", "setScrollDirection:"} {
		rt.AddMethod(cls, sel, func(rt *objc.Runtime, self uint64, sel string) {
			f := flow(rt, self)
			cpu := rt.CPU
			valid := func(x float64) bool { return x >= 0 && x <= 1e6 }
			switch sel {
			case "itemSize":
				cpu.SetD(0, f.size[0])
				cpu.SetD(1, f.size[1])
			case "setItemSize:":
				w, h := cpu.GetD(0), cpu.GetD(1)
				if valid(w) && valid(h) && w >= 1 && h >= 1 {
					f.size = [2]float64{w, h}
				}
			case "estimatedItemSize":
				cpu.SetD(0, f.estimate[0])
				cpu.SetD(1, f.estimate[1])
			case "setEstimatedItemSize:":
				w, h := cpu.GetD(0), cpu.GetD(1)
				if (valid(w) && valid(h)) || (w == -1 && h == -1) {
					f.estimate = [2]float64{w, h}
				}
			case "sectionInset":
				for i, x := range f.inset {
					cpu.SetD(uint32(i), x)
				}
			case "setSectionInset:":
				for i := range f.inset {
					if x := cpu.GetD(uint32(i)); valid(x) {
						f.inset[i] = x
					}
				}
			case "minimumLineSpacing":
				cpu.SetD(0, f.line)
			case "setMinimumLineSpacing:":
				if x := cpu.GetD(0); valid(x) {
					f.line = x
				}
			case "minimumInteritemSpacing":
				cpu.SetD(0, f.gap)
			case "setMinimumInteritemSpacing:":
				if x := cpu.GetD(0); valid(x) {
					f.gap = x
				}
			case "scrollDirection":
				cpu.X[0] = 0
				if f.horizontal {
					cpu.X[0] = 1
				}
			case "setScrollDirection:":
				f.horizontal = cpu.X[2] == 1
			}
		})
	}
	const view = "UICollectionView"
	rt.AddMethod(view, "initWithFrame:collectionViewLayout:", func(rt *objc.Runtime, self uint64, sel string) {
		layout := rt.CPU.X[2]
		self = rt.CallObjC(self, "initWithFrame:")
		rt.CallObjC(self, "setCollectionViewLayout:", layout)
		rt.CPU.X[0] = self
	})
	for _, sel := range []string{"setCollectionViewLayout:", "setCollectionViewLayout:animated:"} {
		rt.AddMethod(view, sel, func(rt *objc.Runtime, self uint64, sel string) {
			t := e.getView(self).tableData()
			ptr := rt.CPU.X[2]
			if ptr == 0 {
				ptr = rt.AllocHostObj(cls, nil)
			}
			if old := t.grid; old != nil && old.layout.collection == self {
				old.layout.collection = 0
			}
			state := flow(rt, ptr)
			state.collection = self
			grid := &collectionGrid{ptr: ptr, layout: state, nativeFlow: rt.IsKindOfClass(ptr, rt.Classes[cls])}
			if !grid.nativeFlow || flowOverridesGeometry(rt, ptr) {
				grid.custom = &customCollectionLayout{}
			}
			t.grid = grid
			t.dirty = true
		})
	}
	rt.AddMethod(view, "collectionViewLayout", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 0
		if g := e.getView(self).tableData().grid; g != nil {
			rt.CPU.X[0] = g.ptr
		}
	})
}

const sizeForItemSelector = "collectionView:layout:sizeForItemAtIndexPath:"

type collectionLine struct {
	first      int
	start, end float64
}

type collectionGrid struct {
	nativeFlow, reloadFlow, buildingFlow, measuringFlow bool
	attributesClass                                     *objc.Class
	flowVersion                                         uint64
	ptr, delegate                                       uint64
	layout                                              *flowLayout
	flowLayout
	viewport      [2]float64
	cellSize      [2]float64
	self          *collectionSizing
	custom        *customCollectionLayout
	length        float64
	// Fixed sizes need only one origin per section.
	pitch         float64
	lanes         int
	origins       []float64
	sections      []flowSectionBands
	sectionLayout []flowSectionLayout
	// Delegate sizes need exact frames and a line index for scroll lookups.
	frames [][4]float64
	lines  []collectionLine
}

func (g *collectionGrid) sectionMetrics(section int) flowSectionLayout {
	if section >= 0 && section < len(g.sectionLayout) {
		return g.sectionLayout[section]
	}
	return flowSectionLayout{
		inset: g.inset,
		line:  g.line,
		gap:   g.gap,
		lanes: g.lanes,
		pitch: g.pitch,
	}
}

func (t *tableView) axis() int {
	if t.grid != nil && t.grid.horizontal {
		return 0
	}
	return 1
}

func (t *tableView) extent() float64 {
	if g := t.grid; g != nil {
		if g.custom != nil && g.custom.prepared && !g.measuringFlow {
			return g.custom.size[t.axis()]
		}
		return g.length
	}
	var rowsExtent float64
	if t.heights != nil {
		rowsExtent = t.heights.top(t.total())
	} else {
		rowsExtent = float64(t.total()) * t.height
	}
	if n := len(t.sectionBands); n > 0 {
		rowsExtent += t.sectionBands[n-1].totalAfter
	}
	return rowsExtent
}

func computeFlowLanes(available, itemCross, gap float64) (int, float64) {
	lanes := max(1, min(2048, int((available+gap)/(itemCross+gap))))
	pitch := itemCross + gap
	if lanes > 1 {
		pitch = (available - itemCross) / float64(lanes-1)
	}
	return lanes, pitch
}

func (t *tableView) updateGrid(rt *objc.Runtime, v *UIViewNode, reload bool) bool {
	g := t.grid
	if g == nil {
		return false
	}
	a := 1
	if g.layout.horizontal {
		a = 0
	}
	viewport := [2]float64{v.Frame[2], v.Frame[3]}
	cross := viewport[1-a]
	if !reload && g.delegate == t.delegate && g.viewport[1-a] == cross && g.flowLayout == *g.layout &&
		(g.frames == nil || g.viewport == viewport) {
		return false
	}
	if !reload && g.self != nil && t.offset > 0 && t.total() > 0 {
		oldAxis := t.axis()
		atBottom := t.offset+g.viewport[oldAxis] >= t.extent()
		item := t.firstVisibleCollectionItem()
		inside := t.offset - t.itemFrame(item, 0)[oldAxis]
		defer func() {
			if t.grid != g {
				return
			}
			if atBottom {
				t.offset = t.extent() - viewport[a]
			} else {
				t.offset = t.itemFrame(item, 0)[a] + inside
			}
		}()
	}
	g.flowLayout = *g.layout
	g.viewport, g.delegate = viewport, t.delegate
	t.updateFlowBands(rt, v, a)
	if t.grid != g {
		return false
	}
	available := cross - g.inset[a] - g.inset[a+2]
	g.self = nil
	g.cellSize = g.size
	if g.estimate != [2]float64{} {
		if validCollectionSize(g.estimate) {
			g.cellSize = g.estimate
		}
		g.cellSize[1-a] = min(g.cellSize[1-a], max(1, available))
	}
	t.updateFlowSectionLayouts(rt, v, a, cross)
	if t.grid != g {
		return false
	}
	if rt.LookupMethod(rt.GetObjectClass(g.delegate), sizeForItemSelector) != nil {
		g.cellSize = g.size
		t.reflowGrid(a, available, func(section, row, i int) [2]float64 {
			path := t.itemPath(rt, tableIndex{section, row})
			size := rt.CallCGSize(g.delegate, sizeForItemSelector, v.Ptr, g.ptr, path)
			if !validCollectionSize(size) {
				return g.cellSize
			}
			return size
		})
		return true
	}
	g.frames, g.lines = nil, nil
	g.lanes, g.pitch = computeFlowLanes(available, g.cellSize[1-a], g.gap)
	g.length = 0
	g.origins = g.origins[:0]
	for s, end := range t.ends {
		sec := g.sectionMetrics(s)
		if len(g.sections) != 0 {
			band := &g.sections[s]
			band.start = g.length
			g.length += band.span[0]
		}
		g.length += sec.inset[1-a]
		g.origins = append(g.origins, g.length)
		lines := (end - t.start(s) + sec.lanes - 1) / sec.lanes
		if lines > 0 {
			g.length += float64(lines)*(g.cellSize[a]+sec.line) - sec.line
		}
		g.length += sec.inset[3-a]
		if len(g.sections) != 0 {
			band := &g.sections[s]
			g.length += band.span[1]
			band.end = g.length
		}
	}
	if g.estimate != [2]float64{} {
		t.resetCollectionSizing(a)
	}
	return true
}

func validCollectionSize(size [2]float64) bool {
	return size[0] > 0 && size[0] <= 1e6 && size[1] > 0 && size[1] <= 1e6
}

func (t *tableView) reflowGrid(axis int, available float64, sizeForItem func(section, row, index int) [2]float64) {
	g := t.grid
	cross := 1 - axis
	frames, lines := g.frames[:0], g.lines[:0]
	var length float64
	for section, end := range t.ends {
		sec := g.sectionMetrics(section)
		secAvail := available
		if len(g.sectionLayout) != 0 {
			secAvail = g.viewport[cross] - sec.inset[axis] - sec.inset[axis+2]
		}
		if len(g.sections) != 0 {
			band := &g.sections[section]
			band.start = length
			length += band.span[0]
		}
		length += sec.inset[cross]
		start := t.start(section)
		first := start
		var breadth, depth float64
		finishLine := func(end int) {
			lines = append(lines, collectionLine{first: first, start: length, end: length + depth})
			x, spacing := sec.inset[axis], sec.gap
			if count := end - first; count > 1 {
				spacing = max(sec.gap, (secAvail-breadth)/float64(count-1))
			}
			for i := first; i < end; i++ {
				r := &frames[i]
				r[axis] = length + (depth-r[axis+2])/2
				r[cross] = x
				x += r[cross+2] + spacing
			}
			length += depth
		}
		for i := first; i < end; i++ {
			size := sizeForItem(section, i-start, i)
			if i > first && breadth+float64(i-first)*sec.gap+size[cross] > secAvail {
				finishLine(i)
				length += sec.line
				first, breadth, depth = i, 0, 0
			}
			frames = append(frames, [4]float64{0, 0, size[0], size[1]})
			breadth += size[cross]
			depth = max(depth, size[axis])
		}
		if first < end {
			finishLine(end)
		}
		length += sec.inset[cross+2]
		if len(g.sections) != 0 {
			band := &g.sections[section]
			length += band.span[1]
			band.end = length
		}
	}
	g.frames, g.lines, g.length = frames, lines, length
}

func (g *collectionGrid) sizedLines(minimum, maximum float64) (int, int) {
	// Items of different heights are centered in a line, so the individual
	// frames' leading and trailing edges aren't necessarily ordered.
	start := sort.Search(len(g.lines), func(i int) bool { return g.lines[i].end > minimum })
	end := sort.Search(len(g.lines), func(i int) bool { return g.lines[i].start >= maximum })
	return start, end
}

func (g *collectionGrid) firstInSizedLine(line int) int {
	if line >= len(g.lines) {
		return len(g.frames)
	}
	return g.lines[line].first
}

func (g *collectionGrid) sizedWindow(offset, length float64) (int, int) {
	start, end := g.sizedLines(offset, offset+length)
	visibleStart, visibleEnd := g.firstInSizedLine(start), g.firstInSizedLine(end)
	extra := max(0, (2048-(visibleEnd-visibleStart))/2)
	first := max(g.firstInSizedLine(max(0, start-2)), visibleStart-extra)
	return first, min(g.firstInSizedLine(end+2), first+2048)
}

func (t *tableView) itemFrame(i int, width float64) [4]float64 {
	if h := t.heights; h != nil {
		size, ok := h.measured[i]
		if !ok {
			size = h.estimate
		}
		y := h.top(i)
		if len(t.sectionBands) > 0 {
			s := sort.SearchInts(t.ends, i+1)
			if s < len(t.sectionBands) {
				y += t.sectionBands[s].prefixBeforeRows
			}
		}
		return [4]float64{0, y, width, size}
	}
	g := t.grid
	if g == nil {
		y := float64(i) * t.height
		if len(t.sectionBands) > 0 {
			s := sort.SearchInts(t.ends, i+1)
			if s < len(t.sectionBands) {
				y += t.sectionBands[s].prefixBeforeRows
			}
		}
		return [4]float64{0, y, width, t.height}
	}
	if g.frames != nil {
		return g.frames[i]
	}
	s := sort.SearchInts(t.ends, i+1)
	sec := g.sectionMetrics(s)
	local := i - t.start(s)
	a := t.axis()
	size := g.cellSize
	top := g.origins[s] + float64(local/sec.lanes)*(size[a]+sec.line)
	if g.self != nil {
		extent := g.self.extentOfLine(g.self.lineInSection(s, local/sec.lanes))
		size = g.self.size(i, size)
		top += extent[0] + (extent[1]-extent[0]-g.line-size[a])/2
	}
	r := [4]float64{0, 0, size[0], size[1]}
	r[a] = top
	r[1-a] = sec.inset[a] + float64(local%sec.lanes)*sec.pitch
	return r
}

func (t *tableView) window(length float64) (int, int) {
	if t.grid == nil {
		if len(t.sectionBands) > 0 {
			return t.sectionedFixedWindow(length)
		}
		first := max(0, int(math.Floor(t.offset/t.height))-2)
		return first, min(t.total(), first+2048, int(math.Ceil((t.offset+length)/t.height))+2)
	}
	if t.grid.frames != nil {
		return t.grid.sizedWindow(t.offset, length)
	}
	if t.grid.self != nil {
		return t.selfSizedWindow(length)
	}
	// Always prioritize visible items when the overscan would exhaust the cell budget.
	start, end := t.fixedFlowItems(t.offset, t.offset+length)
	maxLanes := t.grid.lanes
	for _, sl := range t.grid.sectionLayout {
		maxLanes = max(maxLanes, sl.lanes)
	}
	extra := min(2*maxLanes, max(0, (2048-(end-start))/2))
	first := max(0, start-extra)
	return first, min(t.total(), first+2048, end+extra)
}

func (t *tableView) fixedFlowItems(minimum, maximum float64) (int, int) {
	a := t.axis()
	start := sort.Search(t.total(), func(i int) bool { return t.itemFrame(i, 0)[a]+t.grid.cellSize[a] > minimum })
	end := sort.Search(t.total(), func(i int) bool { return t.itemFrame(i, 0)[a] >= maximum })
	return start, end
}
