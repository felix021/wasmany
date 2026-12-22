package frameworks

import (
	"sort"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type flowSectionBands struct {
	start, end float64
	span       [2]float64
}

var flowBandKinds = [2]string{sectionHeaderKind, sectionFooterKind}

const (
	flowInsetForSectionSel       = "collectionView:layout:insetForSectionAtIndex:"
	flowLineSpacingForSectionSel = "collectionView:layout:minimumLineSpacingForSectionAtIndex:"
	flowInteritemForSectionSel   = "collectionView:layout:minimumInteritemSpacingForSectionAtIndex:"
)

func (e *Env) registerFlowSupplementary() {
	const cls = "UICollectionViewFlowLayout"
	for i, name := range []string{"Header", "Footer"} {
		e.RT.AddMethod(cls, []string{"headerReferenceSize", "footerReferenceSize"}[i], func(rt *objc.Runtime, self uint64, _ string) {
			s := flow(rt, self).bands[i]
			rt.CPU.SetD(0, s[0])
			rt.CPU.SetD(1, s[1])
		})
		e.RT.AddMethod(cls, "set"+name+"ReferenceSize:", func(rt *objc.Runtime, self uint64, _ string) {
			size := [2]float64{rt.CPU.GetD(0), rt.CPU.GetD(1)}
			if size[0] >= 0 && size[0] <= 1e6 && size[1] >= 0 && size[1] <= 1e6 {
				flow(rt, self).bands[i] = size
			}
		})
		e.RT.AddMethod(cls, "section"+name+"sPinToVisibleBounds", func(rt *objc.Runtime, self uint64, _ string) {
			rt.CPU.X[0] = 0
			if flow(rt, self).pins[i] {
				rt.CPU.X[0] = 1
			}
		})
		e.RT.AddMethod(cls, "setSection"+name+"sPinToVisibleBounds:", func(rt *objc.Runtime, self uint64, _ string) {
			flow(rt, self).pins[i] = rt.CPU.X[2] != 0
		})
	}
}

func (t *tableView) updateFlowSectionLayouts(rt *objc.Runtime, v *UIViewNode, axis int, cross float64) {
	g := t.grid
	g.sectionLayout = g.sectionLayout[:0]
	if g.delegate == 0 || len(t.ends) == 0 {
		return
	}
	class := rt.GetObjectClass(g.delegate)
	hasInset := rt.LookupMethod(class, flowInsetForSectionSel) != nil
	hasLine := rt.LookupMethod(class, flowLineSpacingForSectionSel) != nil
	hasGap := rt.LookupMethod(class, flowInteritemForSectionSel) != nil
	if !hasInset && !hasLine && !hasGap {
		return
	}
	valid := func(x float64) bool { return x >= 0 && x <= 1e6 }
	for section := range t.ends {
		sec := flowSectionLayout{
			inset: g.inset,
			line:  g.line,
			gap:   g.gap,
		}
		if hasInset {
			insets := rt.CallUIEdgeInsets(g.delegate, flowInsetForSectionSel, v.Ptr, g.ptr, uint64(section))
			if t.grid != g {
				return
			}
			for k, x := range insets {
				if valid(x) {
					sec.inset[k] = x
				}
			}
		}
		if hasLine {
			line := rt.CallCGFloat(g.delegate, flowLineSpacingForSectionSel, v.Ptr, g.ptr, uint64(section))
			if t.grid != g {
				return
			}
			if valid(line) {
				sec.line = line
			}
		}
		if hasGap {
			gap := rt.CallCGFloat(g.delegate, flowInteritemForSectionSel, v.Ptr, g.ptr, uint64(section))
			if t.grid != g {
				return
			}
			if valid(gap) {
				sec.gap = gap
			}
		}
		secAvail := cross - sec.inset[axis] - sec.inset[axis+2]
		itemCross := g.cellSize[1-axis]
		if g.estimate != [2]float64{} {
			itemCross = min(itemCross, max(1, secAvail))
		}
		sec.lanes, sec.pitch = computeFlowLanes(secAvail, itemCross, sec.gap)
		g.sectionLayout = append(g.sectionLayout, sec)
	}
}

func (t *tableView) updateFlowBands(rt *objc.Runtime, v *UIViewNode, axis int) {
	g := t.grid
	g.sections = g.sections[:0]
	var callbacks [2]string
	if g.delegate != 0 {
		class := rt.GetObjectClass(g.delegate)
		for i, sel := range []string{"collectionView:layout:referenceSizeForHeaderInSection:", "collectionView:layout:referenceSizeForFooterInSection:"} {
			if rt.LookupMethod(class, sel) != nil {
				callbacks[i] = sel
			}
		}
	}
	if callbacks == [2]string{} && g.bands[0][axis] == 0 && g.bands[1][axis] == 0 {
		return
	}
	for section := range t.ends {
		var band flowSectionBands
		for i, sel := range callbacks {
			band.span[i] = g.bands[i][axis]
			if sel != "" {
				size := rt.CallCGSize(g.delegate, sel, v.Ptr, g.ptr, uint64(section))[axis]
				if t.grid != g {
					return
				}
				if size >= 0 && size <= 1e6 {
					band.span[i] = size
				}
			}
		}
		g.sections = append(g.sections, band)
	}
}

func (g *collectionGrid) sectionBounds(section int) (start, end float64) {
	band := g.sections[section]
	start, end = band.start, band.end
	if s := g.self; s != nil && !s.wrap {
		start += s.extentOfLine(s.lineInSection(section, 0))[0]
		end += s.extentOfLine(s.lineEnds[section])[0]
	}
	return
}

func (t *tableView) flowSupplementaryAttributes(rt *objc.Runtime, v *UIViewNode, key supplementaryKey, rect [4]float64) (collectionAttributes, bool) {
	g, section := t.grid, key.path.section
	if g == nil || !g.nativeFlow || key.path.row != 0 || section >= len(g.sections) {
		return collectionAttributes{}, false
	}
	i, symbol := 0, "_"+sectionHeaderKind
	switch key.kind {
	case sectionHeaderKind:
	case sectionFooterKind:
		i, symbol = 1, "_"+sectionFooterKind
	default:
		return collectionAttributes{}, false
	}
	band := g.sections[section]
	depth := band.span[i]
	if depth <= 0 {
		return collectionAttributes{}, false
	}
	axis := t.axis()
	start, end := g.sectionBounds(section)
	frame := [4]float64{0, 0, v.Frame[2], v.Frame[3]}
	frame[axis], frame[axis+2] = start, depth
	if i == 1 {
		frame[axis] = end - depth
	}
	var z int64
	if g.pins[i] {
		z = 1024
		if i == 0 {
			frame[axis] = min(max(rect[axis], start), end-band.span[1]-depth)
		} else {
			frame[axis] = max(min(rect[axis]+rect[axis+2]-depth, end-depth), start+band.span[0])
		}
	}
	return collectionAttributes{
		category: collectionSupplementaryElement,
		frame:    frame, alpha: 1, zIndex: z, path: t.itemPath(rt, key.path),
		kind: rt.Mem.Read64(rt.DataSymbols[symbol]),
	}, true
}

func (e *Env) layoutFlowSupplementary(v *UIViewNode, force bool) {
	t := v.table
	g := t.grid
	rect := t.collectionViewport(v)
	s := t.supplementary
	if !force && s != nil && s.queried && s.rect == rect {
		return
	}
	if !force {
		// The item window is unchanged, but attachment visibility and pinned
		// positions can change at every scroll offset.
		keep := v.Subviews[:0]
		for _, ptr := range v.Subviews {
			row := e.getView(ptr)
			if row.cell == nil || !row.cell.supplementary {
				keep = append(keep, ptr)
			}
		}
		v.Subviews = keep
	}
	visible := rect[2] > 0 && rect[3] > 0
	if visible && len(g.sections) != 0 {
		s = t.supplementaryData()
	}
	if s == nil {
		return
	}
	s.start()
	axis := t.axis()
	first := sort.Search(len(g.sections), func(section int) bool {
		_, end := g.sectionBounds(section)
		return end > rect[axis]
	})
	for section := first; visible && section < len(g.sections); section++ {
		start, _ := g.sectionBounds(section)
		if start >= rect[axis]+rect[axis+2] || len(s.scratchOrder) >= 2048 {
			break
		}
		for _, kind := range flowBandKinds {
			if len(s.scratchOrder) == 2048 {
				break
			}
			key := supplementaryKey{kind, tableIndex{section, 0}}
			if a, ok := t.flowSupplementaryAttributes(e.RT, v, key, rect); ok && collectionIntersects(a.frame, rect) {
				s.add(key, collectionLayoutItem{attributes: a})
			}
		}
	}
	s.finish(e, rect)
	if t.grid != g {
		return
	}
	for _, key := range s.order {
		e.mountSupplementary(v, key, false)
		if t.grid != g {
			return
		}
	}
}
