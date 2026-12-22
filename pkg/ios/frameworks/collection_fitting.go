package frameworks

import (
	"math"
	"sort"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type collectionElementCategory uint8

const (
	collectionCellElement collectionElementCategory = iota
	collectionSupplementaryElement
	collectionDecorationElement
)

const preferredAttributes = "preferredLayoutAttributesFittingAttributes:"

type collectionAttributes struct {
	category collectionElementCategory
	frame    [4]float64
	path     uint64
	kind     uint64
	axis     int
	alpha    float64
	zIndex   int64
	hidden   bool
}

func (e *Env) registerCollectionFitting() {
	rt := e.RT
	auto := rt.AllocDataSymbol("_UICollectionViewFlowLayoutAutomaticSize", 16)
	rt.Mem.Write64(auto, math.Float64bits(-1))
	rt.Mem.Write64(auto+8, math.Float64bits(-1))
	rt.AllocDataSymbol("_UILayoutFittingCompressedSize", 16)
	rt.AddMethod("UICollectionReusableView", "setNeedsLayout", func(rt *objc.Runtime, self uint64, sel string) {
		e.invalidateConstraints(e.getView(self))
	})
	for _, selector := range []string{"systemLayoutSizeFittingSize:", "systemLayoutSizeFittingSize:withHorizontalFittingPriority:verticalFittingPriority:"} {
		rt.AddMethod("UIView", selector, func(rt *objc.Runtime, self uint64, sel string) {
			v := e.getView(self)
			target := [2]float64{rt.CPU.GetD(0), rt.CPU.GetD(1)}
			required := [2]bool{}
			if sel != "systemLayoutSizeFittingSize:" {
				required = [2]bool{rt.CPU.GetS(2) >= 1000, rt.CPU.GetS(3) >= 1000}
			}
			frame, bounds := v.Frame, v.Bounds
			var result [2]float64
			for axis := range target {
				if (required[axis] || v.Frame[axis+2] <= 0) && target[axis] >= 0 && target[axis] <= 1e6 {
					v.Frame[axis+2], v.Bounds[axis+2] = target[axis], target[axis]
				}
			}
			for axis := range target {
				result[axis] = v.Frame[axis+2]
				if !required[axis] {
					if size := e.fittedCollectionDimension(v, axis, v.Frame); size > 0 {
						result[axis] = size
					}
					v.Frame[axis+2], v.Bounds[axis+2] = result[axis], result[axis]
				}
			}
			v.Frame, v.Bounds = frame, bounds
			rt.CPU.SetD(0, result[0])
			rt.CPU.SetD(1, result[1])
		})
	}

	const cls = "UICollectionViewLayoutAttributes"
	rt.RegisterHostClass(cls, "NSObject")
	for category, selector := range []string{
		"layoutAttributesForCellWithIndexPath:",
		"layoutAttributesForSupplementaryViewOfKind:withIndexPath:",
		"layoutAttributesForDecorationViewOfKind:withIndexPath:",
	} {
		rt.AddClassMethod(cls, selector, func(rt *objc.Runtime, self uint64, sel string) {
			a := &collectionAttributes{category: collectionElementCategory(category), path: rt.CPU.X[2], axis: 1, alpha: 1}
			if a.category != collectionCellElement {
				a.kind, a.path = rt.CPU.X[2], rt.CPU.X[3]
			}
			ptr := rt.AllocInstance(rt.ClassByAddr[self])
			rt.EnsureHostObj(ptr).Data = a
			rt.CPU.X[0] = ptr
		})
	}
	for _, sel := range []string{"frame", "setFrame:", "size", "setSize:", "center", "setCenter:", "indexPath", "setIndexPath:", "alpha", "setAlpha:", "zIndex", "setZIndex:", "isHidden", "setHidden:", "representedElementKind", "representedElementCategory", "copy", "copyWithZone:"} {
		rt.AddMethod(cls, sel, func(rt *objc.Runtime, self uint64, sel string) {
			obj := rt.EnsureHostObj(self)
			a, ok := obj.Data.(*collectionAttributes)
			if !ok {
				a = &collectionAttributes{axis: 1, alpha: 1}
				obj.Data = a
			}
			f := &a.frame
			switch sel {
			case "frame":
				rt.WriteRectRegs(f[0], f[1], f[2], f[3])
			case "setFrame:":
				f[0], f[1], f[2], f[3] = rt.ReadRectRegs()
			case "size":
				rt.CPU.SetD(0, f[2])
				rt.CPU.SetD(1, f[3])
			case "setSize:":
				w, h := rt.CPU.GetD(0), rt.CPU.GetD(1)
				f[0] += (f[2] - w) / 2
				f[1] += (f[3] - h) / 2
				f[2], f[3] = w, h
			case "center":
				rt.CPU.SetD(0, f[0]+f[2]/2)
				rt.CPU.SetD(1, f[1]+f[3]/2)
			case "setCenter:":
				f[0], f[1] = rt.CPU.GetD(0)-f[2]/2, rt.CPU.GetD(1)-f[3]/2
			case "indexPath":
				rt.CPU.X[0] = a.path
			case "setIndexPath:":
				a.path = rt.CPU.X[2]
			case "alpha":
				rt.CPU.SetD(0, a.alpha)
			case "setAlpha:":
				a.alpha = rt.CPU.GetD(0)
			case "zIndex":
				rt.CPU.X[0] = uint64(a.zIndex)
			case "setZIndex:":
				a.zIndex = int64(rt.CPU.X[2])
			case "isHidden":
				rt.CPU.X[0] = boolInt(a.hidden)
			case "setHidden:":
				a.hidden = rt.CPU.X[2] != 0
			case "representedElementKind":
				rt.CPU.X[0] = a.kind
			case "representedElementCategory":
				rt.CPU.X[0] = uint64(a.category)
			default:
				ptr := rt.AllocInstance(rt.GetObjectClass(self))
				copy := *a
				rt.EnsureHostObj(ptr).Data = &copy
				rt.CPU.X[0] = ptr
			}
		})
	}
	rt.AddMethod("UICollectionReusableView", preferredAttributes, func(rt *objc.Runtime, self uint64, sel string) {
		ptr := rt.CPU.X[2]
		if a := e.collectionAttributes(ptr); a != nil {
			a.frame = e.fitCollectionContent(e.getView(self), *a)
		}
		rt.CPU.X[0] = ptr
	})
	rt.AddMethod("UICollectionView", "layoutAttributesForItemAtIndexPath:", func(rt *objc.Runtime, self uint64, sel string) {
		path := rt.CPU.X[2]
		v := e.getView(self)
		t := v.tableData()
		grid := t.grid
		e.layoutTable(v)
		rt.CPU.X[0] = 0
		if grid != nil && t.grid == grid && !t.busy {
			if i := t.index(rt, path); i >= 0 {
				if grid.custom != nil {
					rt.CPU.X[0] = t.customAttributesForItem(rt, grid, i)
				} else {
					rt.CPU.X[0] = e.makeCollectionAttributes(collectionAttributes{frame: t.itemFrame(i, v.Frame[2]), path: path, axis: t.axis(), alpha: 1})
				}
			}
		}
	})
	rt.AddMethod("UICollectionView", "reloadItemsAtIndexPaths:", func(rt *objc.Runtime, self uint64, sel string) {
		v := e.getView(self)
		t := v.tableData()
		paths := e.ReadNSArray(rt.CPU.X[2])
		if t.busy {
			t.dirty = true
			return
		}
		e.layoutTable(v)
		g := t.grid
		if g == nil {
			return
		}
		t.busy = true
		for _, path := range paths {
			i := t.index(rt, path)
			if i < 0 {
				continue
			}
			if s := g.self; s != nil {
				if _, measured := s.sizes[i]; measured {
					if s.invalid == nil {
						s.invalid = make(map[int]bool)
					}
					s.invalid[i] = true
				}
			} else if g.frames != nil || g.custom != nil {
				g.layout.generation++
			}
			if t.rows[i] != 0 {
				t.recycleCell(e, i)
				t.width = -1
				if t.grid != g {
					break
				}
			}
		}
		t.busy = false
		e.layoutTable(v)
	})
}

func (e *Env) makeCollectionAttributes(a collectionAttributes) uint64 {
	return e.RT.AllocHostObj("UICollectionViewLayoutAttributes", &a)
}

func (e *Env) collectionAttributes(ptr uint64) *collectionAttributes {
	if obj := e.RT.GetHostObj(ptr); obj != nil {
		a, _ := obj.Data.(*collectionAttributes)
		return a
	}
	return nil
}

func (e *Env) fitCollectionContent(row *UIViewNode, attrs collectionAttributes) [4]float64 {
	f := attrs.frame
	axis := attrs.axis
	content := row
	if c := row.cell; c != nil && c.content != 0 {
		content = e.getView(c.content)
	}
	if size := e.fittedCollectionDimension(content, axis, f); size > 0 {
		f[axis+2] = size
	}
	return f
}

func (e *Env) fittedCollectionDimension(content *UIViewNode, axis int, f [4]float64) float64 {
	if size := e.solveConstraints(content, axis); size > 0 && size <= 1e6 {
		return math.Ceil(size)
	}
	// Content with an explicit frame or intrinsic size can fit without a
	// chain of constraints tying it to both edges of the cell.
	var end float64
	for _, p := range content.Subviews {
		sub := e.getView(p)
		if sub.Hidden {
			continue
		}
		size := sub.preferredSize(axis)
		if axis == 1 {
			width := sub.Frame[2]
			if width <= 0 {
				width = f[2] - sub.Frame[0]
			}
			size = sub.preferredHeight(width)
		}
		end = max(end, sub.Frame[axis]+max(sub.Frame[axis+2], size))
	}
	if end > 0 && end <= 1e6 {
		return math.Ceil(end)
	}
	return 0
}

// collectionSizing caches fitted items and sparse line corrections. A custom
// fitting callback that changes a cross-axis dimension activates wrapping
// geometry, since its item may no longer fit in the estimated lane count.
type collectionSizing struct {
	sizes    map[int][2]float64
	invalid  map[int]bool
	lineEnds []int
	offsets  rowHeights
	wrap     bool
	align    bool
	item     int
	position uint64
}

func (s *collectionSizing) size(i int, estimate [2]float64) [2]float64 {
	if size, ok := s.sizes[i]; ok {
		return size
	}
	return estimate
}

func (s *collectionSizing) lineInSection(section, line int) int {
	if section == 0 {
		return line
	}
	return s.lineEnds[section-1] + line
}

// extentOfLine yields the line's leading correction and trailing extent
// relative to its original estimated origin.
func (s *collectionSizing) extentOfLine(line int) [2]float64 {
	h := &s.offsets
	correction := h.top(line) - float64(line)*h.estimate
	pitch, ok := h.measured[line]
	if !ok {
		pitch = h.estimate
	}
	return [2]float64{correction, correction + pitch}
}

func (t *tableView) resetCollectionSizing(axis int) {
	g := t.grid
	s := &collectionSizing{sizes: make(map[int][2]float64), lineEnds: make([]int, 0, len(t.ends))}
	s.offsets = rowHeights{
		estimate: g.cellSize[axis] + g.line,
		measured: make(map[int]float64),
		delta:    make(map[int]float64),
	}
	for section, end := range t.ends {
		sec := g.sectionMetrics(section)
		s.offsets.count += (end - t.start(section) + sec.lanes - 1) / sec.lanes
		s.lineEnds = append(s.lineEnds, s.offsets.count)
	}
	g.self = s
}

func (t *tableView) firstInEstimatedLine(line int) int {
	g := t.grid
	s := g.self
	if line >= s.offsets.count {
		return t.total()
	}
	section := sort.SearchInts(s.lineEnds, line+1)
	sec := g.sectionMetrics(section)
	return min(t.ends[section], t.start(section)+(line-s.lineInSection(section, 0))*sec.lanes)
}

func (t *tableView) estimatedLineBounds(line int) (float64, float64) {
	g := t.grid
	s := g.self
	axis := t.axis()
	section := sort.SearchInts(s.lineEnds, line+1)
	sec := g.sectionMetrics(section)
	origin := g.origins[section] + float64(line-s.lineInSection(section, 0))*(g.cellSize[axis]+sec.line)
	e := s.extentOfLine(line)
	return origin + e[0], origin + e[1] - g.line
}

func (t *tableView) estimatedLines(minimum, maximum float64) (int, int) {
	count := t.grid.self.offsets.count
	start := sort.Search(count, func(i int) bool {
		_, end := t.estimatedLineBounds(i)
		return end > minimum
	})
	end := sort.Search(count, func(i int) bool {
		start, _ := t.estimatedLineBounds(i)
		return start >= maximum
	})
	return start, end
}

func (t *tableView) selfSizedWindow(length float64) (int, int) {
	start, end := t.estimatedLines(t.offset, t.offset+length)
	visibleStart, visibleEnd := t.firstInEstimatedLine(start), t.firstInEstimatedLine(end)
	extra := max(0, (2048-(visibleEnd-visibleStart))/2)
	first := max(t.firstInEstimatedLine(max(0, start-2)), visibleStart-extra)
	return first, min(t.firstInEstimatedLine(end+2), first+2048)
}

func (t *tableView) firstVisibleCollectionItem() int {
	g := t.grid
	if g.frames != nil {
		line := sort.Search(len(g.lines), func(i int) bool { return g.lines[i].end > t.offset })
		if line < len(g.lines) {
			return g.lines[line].first
		}
		return max(0, t.total()-1)
	}
	line := sort.Search(g.self.offsets.count, func(i int) bool {
		_, end := t.estimatedLineBounds(i)
		return end > t.offset
	})
	return min(t.firstInEstimatedLine(line), max(0, t.total()-1))
}

func (t *tableView) needsCollectionFit(e *Env, s *collectionSizing, index int) bool {
	if _, measured := s.sizes[index]; !measured || s.invalid[index] {
		return true
	}
	ptr := t.rows[index]
	return ptr != 0 && e.getView(ptr).cell.needsMeasure
}

func (t *tableView) measureCollectionItems(e *Env, v *UIViewNode, first, end int) bool {
	g := t.grid
	s := g.self
	axis := t.axis()
	base := e.RT.LookupMethod(e.RT.Classes["UICollectionReusableView"], preferredAttributes)
	var dirtyLines []int
	changed := false
	for i := first; i < end; i++ {
		if !t.needsCollectionFit(e, s, i) {
			continue
		}
		section := sort.SearchInts(t.ends, i+1)
		sec := g.sectionMetrics(section)
		itemEstimate := g.cellSize
		if len(g.sectionLayout) != 0 {
			secAvail := max(1, g.viewport[1-axis]-sec.inset[axis]-sec.inset[axis+2])
			baseEst := g.size[1-axis]
			if validCollectionSize(g.estimate) {
				baseEst = g.estimate[1-axis]
			}
			itemEstimate[1-axis] = min(baseEst, secAvail)
		}
		previous := s.size(i, itemEstimate)
		ptr := t.bindCell(e, v, i, "collectionView:cellForItemAtIndexPath:", "UICollectionViewCell")
		if t.grid != g {
			return false
		}
		if ptr == 0 {
			continue
		}
		row := e.getView(ptr)
		original := t.itemFrame(i, v.Frame[2])
		frame := original
		frame[2], frame[3] = itemEstimate[0], itemEstimate[1]
		e.setListCellFrame(row, frame)
		attrs := collectionAttributes{frame: frame, path: row.cell.path, axis: axis, alpha: 1}
		method := e.RT.LookupMethod(e.RT.GetObjectClass(ptr), preferredAttributes)
		if method == base {
			frame = e.fitCollectionContent(row, attrs)
		} else if method != nil {
			arg := e.makeCollectionAttributes(attrs)
			if fit := e.collectionAttributes(e.RT.CallObjC(ptr, preferredAttributes, arg)); fit != nil {
				frame = fit.frame
			}
		}
		if t.grid != g {
			return false
		}
		e.setListCellFrame(row, original)
		row.cell.needsMeasure = false
		size := [2]float64{frame[2], frame[3]}
		if !validCollectionSize(size) {
			size = itemEstimate
		}
		size[1-axis] = min(size[1-axis], max(1, g.viewport[1-axis]-sec.inset[axis]-sec.inset[axis+2]))
		s.sizes[i] = size
		delete(s.invalid, i)
		if size == previous {
			continue
		}
		changed = true
		if size[1-axis] != itemEstimate[1-axis] {
			s.wrap = true
		}
		if !s.wrap {
			line := s.lineInSection(section, (i-t.start(section))/sec.lanes)
			if n := len(dirtyLines); n == 0 || dirtyLines[n-1] != line {
				dirtyLines = append(dirtyLines, line)
			}
		}
	}
	if !changed {
		return false
	}
	if s.wrap {
		available := g.viewport[1-axis] - g.inset[axis] - g.inset[axis+2]
		t.reflowGrid(axis, available, func(_, _, index int) [2]float64 { return s.size(index, g.cellSize) })
		return true
	}
	old := s.offsets.top(s.offsets.count)
	for _, line := range dirtyLines {
		var depth float64
		for i, end := t.firstInEstimatedLine(line), t.firstInEstimatedLine(line+1); i < end; i++ {
			depth = max(depth, s.size(i, g.cellSize)[axis])
		}
		s.offsets.update(line, depth+g.line)
	}
	g.length += s.offsets.top(s.offsets.count) - old
	return true
}

func (t *tableView) measuredCollectionWindow(e *Env, v *UIViewNode, length float64) (first, end int, changed bool) {
	g := t.grid
	s := g.self
	axis := t.axis()
	first, end = t.window(length)
	i := first
	for i < end && !t.needsCollectionFit(e, s, i) {
		i++
	}
	if i == end {
		return first, end, false
	}
	atBottom := t.offset > 0 && t.offset+length >= t.extent()
	anchor := t.firstVisibleCollectionItem()
	inside := t.offset - t.itemFrame(anchor, 0)[axis]
	atTop := t.offset == 0
	for pass := 0; pass < 2048; pass++ {
		t.recycleOutside(e, first, end)
		if !t.measureCollectionItems(e, v, first, end) || t.grid != g {
			break
		}
		changed = true
		switch {
		case s.align:
			frame := t.itemFrame(s.item, 0)
			t.offset = alignedListOffset(t.offset, frame[axis], length-frame[axis+2], s.position)
		case atBottom:
			t.offset = t.extent() - length
		case !atTop:
			t.offset = t.itemFrame(anchor, 0)[axis] + inside
		}
		t.offset = max(0, min(t.offset, t.extent()-length))
		nextFirst, nextEnd := t.window(length)
		if nextFirst == first && nextEnd == end {
			break
		}
		first, end = nextFirst, nextEnd
	}
	return
}
