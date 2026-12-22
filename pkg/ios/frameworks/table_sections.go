package frameworks

import (
	"math"
	"sort"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

const (
	tableTitleHeaderSel       = "tableView:titleForHeaderInSection:"
	tableTitleFooterSel       = "tableView:titleForFooterInSection:"
	tableViewHeaderSel        = "tableView:viewForHeaderInSection:"
	tableViewFooterSel        = "tableView:viewForFooterInSection:"
	tableHeightHeaderSel      = "tableView:heightForHeaderInSection:"
	tableHeightFooterSel      = "tableView:heightForFooterInSection:"
	tableWillDisplayHeaderSel = "tableView:willDisplayHeaderView:forSection:"
	tableDidEndHeaderSel      = "tableView:didEndDisplayingHeaderView:forSection:"
	tableWillDisplayFooterSel = "tableView:willDisplayFooterView:forSection:"
	tableDidEndFooterSel      = "tableView:didEndDisplayingFooterView:forSection:"
	defaultTableSectionBandH  = 28.0
	titleHeaderReuseKey       = "\x00__uikit_title_header"
	titleFooterReuseKey       = "\x00__uikit_title_footer"
)

type tableSectionBand struct {
	headerHeight     float64
	footerHeight     float64
	headerTitle      string
	footerTitle      string
	hasHeader        bool
	hasFooter        bool
	prefixBeforeRows float64
	totalAfter       float64
}

func (e *Env) registerTableSectionMethods() {
	rt := e.RT
	const hfCls = "UITableViewHeaderFooterView"
	rt.RegisterHostClass(hfCls, "UIView")

	rt.AddMethod(hfCls, "initWithReuseIdentifier:", func(rt *objc.Runtime, self uint64, _ string) {
		id := rt.CPU.X[2]
		rt.WriteRectRegs(0, 0, 320, defaultTableSectionBandH)
		self = rt.CallObjC(self, "initWithFrame:")
		if self != 0 {
			c := e.getView(self).cellData()
			c.reuseID = id
			c.supplementary = true
		}
		rt.CPU.X[0] = self
	})
	rt.AddMethod(hfCls, "reuseIdentifier", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.getView(self).cellData().reuseID
	})
	rt.AddMethod(hfCls, "prepareForReuse", func(rt *objc.Runtime, self uint64, _ string) {})
	rt.AddMethod(hfCls, "contentView", func(rt *objc.Runtime, self uint64, _ string) {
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
	for _, sel := range []string{"textLabel", "detailTextLabel"} {
		rt.AddMethod(hfCls, sel, func(rt *objc.Runtime, self uint64, sel string) {
			c := e.getView(self).cellData()
			slot := &c.label
			if sel == "detailTextLabel" {
				slot = &c.detail
			}
			if *slot == 0 {
				*slot = rt.AllocHostObj("UILabel", nil)
				rt.CallObjC(rt.CallObjC(self, "contentView"), "addSubview:", *slot)
			}
			rt.CPU.X[0] = *slot
		})
	}
	rt.AddMethod(hfCls, "backgroundView", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.getView(self).cellData().bgView
	})
	rt.AddMethod(hfCls, "setBackgroundView:", func(rt *objc.Runtime, self uint64, _ string) {
		bg := rt.CPU.X[2]
		c := e.getView(self).cellData()
		if c.bgView != 0 && c.bgView != bg {
			rt.CallObjC(c.bgView, "removeFromSuperview")
		}
		c.bgView = bg
		if bg != 0 && rt.IsKindOfClass(bg, rt.Classes["UIView"]) {
			rt.CallObjC(self, "insertSubview:atIndex:", bg, 0)
		}
	})

	const tbl = "UITableView"
	rt.AddMethod(tbl, "style", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.getView(self).tableData().style
	})
	for _, prop := range []struct {
		get, set string
		field    func(*tableView) *float64
	}{
		{"sectionHeaderHeight", "setSectionHeaderHeight:", func(t *tableView) *float64 { return &t.secHeaderHeight }},
		{"sectionFooterHeight", "setSectionFooterHeight:", func(t *tableView) *float64 { return &t.secFooterHeight }},
		{"estimatedSectionHeaderHeight", "setEstimatedSectionHeaderHeight:", func(t *tableView) *float64 { return &t.estHeaderHeight }},
		{"estimatedSectionFooterHeight", "setEstimatedSectionFooterHeight:", func(t *tableView) *float64 { return &t.estFooterHeight }},
	} {
		getter, setter, field := prop.get, prop.set, prop.field
		rt.AddMethod(tbl, getter, func(rt *objc.Runtime, self uint64, _ string) {
			rt.CPU.SetD(0, *field(e.getView(self).tableData()))
		})
		rt.AddMethod(tbl, setter, func(rt *objc.Runtime, self uint64, _ string) {
			t := e.getView(self).tableData()
			h := rt.CPU.GetD(0)
			if !(h == -1 || (h >= 0 && h <= 1e6)) {
				h = -1
			}
			slot := field(t)
			if *slot != h {
				*slot = h
				t.dirty = true
			}
		})
	}

	rt.AddMethod(tbl, "registerClass:forHeaderFooterViewReuseIdentifier:", func(rt *objc.Runtime, self uint64, _ string) {
		t := e.getView(self).tableData()
		key := rt.GoString(rt.CPU.X[3])
		if key == "" {
			return
		}
		if cls := rt.ClassByAddr[rt.CPU.X[2]]; cls != nil {
			if t.hfClasses == nil {
				t.hfClasses = make(map[string]*objc.Class)
			}
			t.hfClasses[key] = cls
		} else {
			delete(t.hfClasses, key)
		}
		delete(t.hfNibs, key)
		delete(t.hfPool, key)
	})
	rt.AddMethod(tbl, "registerNib:forHeaderFooterViewReuseIdentifier:", func(rt *objc.Runtime, self uint64, _ string) {
		t := e.getView(self).tableData()
		key := rt.GoString(rt.CPU.X[3])
		if key == "" {
			return
		}
		if p := rt.CPU.X[2]; p != 0 {
			if t.hfNibs == nil {
				t.hfNibs = make(map[string]uint64)
			}
			t.hfNibs[key] = p
		} else {
			delete(t.hfNibs, key)
		}
		delete(t.hfClasses, key)
		delete(t.hfPool, key)
	})
	rt.AddMethod(tbl, "dequeueReusableHeaderFooterViewWithIdentifier:", func(rt *objc.Runtime, self uint64, _ string) {
		t := e.getView(self).tableData()
		id := rt.CPU.X[2]
		key := rt.GoString(id)
		rt.CPU.X[0] = e.dequeueHeaderFooterView(t, id, key)
	})
	rt.AddMethod(tbl, "headerViewForSection:", func(rt *objc.Runtime, self uint64, _ string) {
		v := e.getView(self)
		t := v.tableData()
		sec := int(rt.CPU.X[2])
		e.layoutTable(v)
		ptr := t.activeHeaders[sec]
		if ptr != 0 && rt.IsKindOfClass(ptr, rt.Classes[hfCls]) {
			rt.CPU.X[0] = ptr
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod(tbl, "footerViewForSection:", func(rt *objc.Runtime, self uint64, _ string) {
		v := e.getView(self)
		t := v.tableData()
		sec := int(rt.CPU.X[2])
		e.layoutTable(v)
		ptr := t.activeFooters[sec]
		if ptr != 0 && rt.IsKindOfClass(ptr, rt.Classes[hfCls]) {
			rt.CPU.X[0] = ptr
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod(tbl, "rectForHeaderInSection:", func(rt *objc.Runtime, self uint64, _ string) {
		v := e.getView(self)
		t := v.tableData()
		sec := int(rt.CPU.X[2])
		e.layoutTable(v)
		r := t.headerLayoutRect(sec, v.Frame[2])
		rt.WriteRectRegs(r[0], r[1], r[2], r[3])
	})
	rt.AddMethod(tbl, "rectForFooterInSection:", func(rt *objc.Runtime, self uint64, _ string) {
		v := e.getView(self)
		t := v.tableData()
		sec := int(rt.CPU.X[2])
		e.layoutTable(v)
		r := t.footerLayoutRect(sec, v.Frame[2])
		rt.WriteRectRegs(r[0], r[1], r[2], r[3])
	})
	rt.AddMethod(tbl, "rectForSection:", func(rt *objc.Runtime, self uint64, _ string) {
		v := e.getView(self)
		t := v.tableData()
		sec := int(rt.CPU.X[2])
		e.layoutTable(v)
		r := t.sectionLayoutRect(sec, v.Frame[2])
		rt.WriteRectRegs(r[0], r[1], r[2], r[3])
	})
}

func (e *Env) dequeueHeaderFooterView(t *tableView, idPtr uint64, key string) uint64 {
	rt := e.RT
	if key == "" {
		return 0
	}
	if free := t.hfPool[key]; len(free) > 0 {
		ptr := free[len(free)-1]
		t.hfPool[key] = free[:len(free)-1]
		rt.CallObjC(ptr, "prepareForReuse")
		return ptr
	}
	if nibObj := t.hfNibs[key]; nibObj != 0 {
		ptr := e.instantiateReusableNib(nibObj, "UITableViewHeaderFooterView")
		if ptr != 0 {
			c := e.getView(ptr).cellData()
			c.nib = nibObj
			c.reuseID = idPtr
			c.supplementary = true
		}
		return ptr
	}
	if cls := t.hfClasses[key]; cls != nil {
		ptr := rt.AllocInstance(cls)
		ptr = rt.CallObjC(ptr, "initWithReuseIdentifier:", idPtr)
		if ptr != 0 {
			c := e.getView(ptr).cellData()
			c.reuseID = idPtr
			c.supplementary = true
		}
		return ptr
	}
	return 0
}

func (t *tableView) recycleAllSectionViews(e *Env, tablePtr uint64) {
	for sec, ptr := range t.activeHeaders {
		t.recycleSectionView(e, tablePtr, sec, ptr, true)
	}
	for sec, ptr := range t.activeFooters {
		t.recycleSectionView(e, tablePtr, sec, ptr, false)
	}
}

func (t *tableView) recycleSectionView(e *Env, tablePtr uint64, sec int, ptr uint64, isHeader bool) {
	if ptr == 0 {
		return
	}
	if isHeader {
		delete(t.activeHeaders, sec)
	} else {
		delete(t.activeFooters, sec)
	}
	rt := e.RT
	endSel := tableDidEndFooterSel
	if isHeader {
		endSel = tableDidEndHeaderSel
	}
	if t.delegate != 0 && rt.LookupMethod(rt.GetObjectClass(t.delegate), endSel) != nil {
		rt.CallObjC(t.delegate, endSel, tablePtr, ptr, uint64(sec))
	}
	node := e.getView(ptr)
	if node == nil {
		return
	}
	node.Superview = 0
	c := node.cell
	if c == nil {
		return
	}
	c.displayed = false
	var poolKey string
	if c.internalKey != "" {
		poolKey = c.internalKey
	} else if c.reuseID != 0 && rt.IsKindOfClass(ptr, rt.Classes["UITableViewHeaderFooterView"]) {
		k := rt.GoString(c.reuseID)
		cls := t.hfClasses[k]
		if k != "" && c.nib == t.hfNibs[k] && (cls == nil || rt.GetObjectClass(ptr) == cls) {
			poolKey = k
		}
	}
	if poolKey != "" {
		if t.hfPool == nil {
			t.hfPool = make(map[string][]uint64)
		}
		t.hfPool[poolKey] = append(t.hfPool[poolKey], ptr)
	}
}

func (t *tableView) rowsOffsetAt(row int) float64 {
	if t.heights != nil {
		return t.heights.top(row)
	}
	return float64(row) * t.height
}

func (t *tableView) headerLayoutRect(sec int, width float64) [4]float64 {
	if sec < 0 || sec >= len(t.ends) {
		return [4]float64{}
	}
	var h, before float64
	if sec < len(t.sectionBands) {
		b := t.sectionBands[sec]
		h = b.headerHeight
		before = b.prefixBeforeRows - h
	}
	y := t.rowsOffsetAt(t.start(sec)) + before
	return [4]float64{0, y, width, h}
}

func (t *tableView) footerLayoutRect(sec int, width float64) [4]float64 {
	if sec < 0 || sec >= len(t.ends) {
		return [4]float64{}
	}
	var h, prefix float64
	if sec < len(t.sectionBands) {
		b := t.sectionBands[sec]
		h = b.footerHeight
		prefix = b.prefixBeforeRows
	}
	y := t.rowsOffsetAt(t.ends[sec]) + prefix
	return [4]float64{0, y, width, h}
}

func (t *tableView) sectionLayoutRect(sec int, width float64) [4]float64 {
	if sec < 0 || sec >= len(t.ends) {
		return [4]float64{}
	}
	hr := t.headerLayoutRect(sec, width)
	fr := t.footerLayoutRect(sec, width)
	return [4]float64{0, hr[1], width, (fr[1] + fr[3]) - hr[1]}
}

func (e *Env) measureHeaderFooterView(ptr uint64, width float64) float64 {
	v := e.getView(ptr)
	if v == nil {
		return defaultTableSectionBandH
	}
	if v.cell != nil && v.cell.content != 0 {
		content := e.getView(v.cell.content)
		content.Bounds[2], content.Frame[2] = width, width
		if h := e.layoutConstraints(content, true); h > 0 && h <= 1e6 {
			return math.Ceil(h)
		}
	}
	v.Bounds[2], v.Frame[2] = width, width
	if h := e.layoutConstraints(v, true); h > 0 && h <= 1e6 {
		return math.Ceil(h)
	}
	if v.cell != nil && (v.cell.label != 0 || v.cell.detail != 0) {
		var total float64
		for _, lp := range []uint64{v.cell.label, v.cell.detail} {
			if lp != 0 {
				total += e.getView(lp).preferredHeight(max(0, width-32))
			}
		}
		if total > 0 && total < 1e6-12 {
			return max(defaultTableSectionBandH, math.Ceil(total)+12)
		}
	}
	if v.preferred[1] > 0 && v.preferred[1] <= 1e6 {
		return v.preferred[1]
	}
	if v.Frame[3] > 0 && v.Frame[3] <= 1e6 {
		return v.Frame[3]
	}
	return defaultTableSectionBandH
}

func (t *tableView) updateTableSectionBands(e *Env, v *UIViewNode) {
	t.sectionBands = t.sectionBands[:0]
	if t.grid != nil || len(t.ends) == 0 {
		return
	}
	rt := e.RT
	var srcCls, delCls *objc.Class
	if t.source != 0 {
		srcCls = rt.GetObjectClass(t.source)
	}
	if t.delegate != 0 {
		delCls = rt.GetObjectClass(t.delegate)
	}
	hasTitleH := srcCls != nil && rt.LookupMethod(srcCls, tableTitleHeaderSel) != nil
	hasTitleF := srcCls != nil && rt.LookupMethod(srcCls, tableTitleFooterSel) != nil
	hasViewH := delCls != nil && rt.LookupMethod(delCls, tableViewHeaderSel) != nil
	hasViewF := delCls != nil && rt.LookupMethod(delCls, tableViewFooterSel) != nil
	hasHeightH := delCls != nil && rt.LookupMethod(delCls, tableHeightHeaderSel) != nil
	hasHeightF := delCls != nil && rt.LookupMethod(delCls, tableHeightFooterSel) != nil

	if !hasTitleH && !hasTitleF && !hasViewH && !hasViewF && !hasHeightH && !hasHeightF {
		return
	}

	width := v.Frame[2]
	if width <= 0 {
		width = 320
	}
	bands := make([]tableSectionBand, len(t.ends))
	anyBand := false
	var running float64

	resolveSide := func(sec int, isHeader bool) (height float64, title string, present bool) {
		hasTitle, titleSel := hasTitleF, tableTitleFooterSel
		hasView, viewSel := hasViewF, tableViewFooterSel
		hasHeight, heightSel := hasHeightF, tableHeightFooterSel
		propH := t.secFooterHeight
		if isHeader {
			hasTitle, titleSel = hasTitleH, tableTitleHeaderSel
			hasView, viewSel = hasViewH, tableViewHeaderSel
			hasHeight, heightSel = hasHeightH, tableHeightHeaderSel
			propH = t.secHeaderHeight
		}
		if hasTitle {
			if strPtr := rt.CallObjC(t.source, titleSel, v.Ptr, uint64(sec)); strPtr != 0 {
				title = rt.GoString(strPtr)
			}
		}
		explicitH := -2.0 // sentinel: delegate did not implement heightFor...
		if hasHeight {
			h := rt.CallCGFloat(t.delegate, heightSel, v.Ptr, uint64(sec))
			if h == -1 || (h >= 0 && h <= 1e6) {
				explicitH = h
			}
		}
		if explicitH == 0 {
			return 0, title, false
		}
		if !hasView && title == "" {
			if explicitH > 0 {
				return explicitH, "", true
			}
			return 0, "", false
		}
		if explicitH > 0 {
			return explicitH, title, true
		}
		if explicitH == -2 && propH >= 0 {
			return propH, title, propH > 0
		}
		// Automatic height (-1 or unset property):
		if hasView {
			viewPtr := rt.CallObjC(t.delegate, viewSel, v.Ptr, uint64(sec))
			if viewPtr != 0 && rt.IsKindOfClass(viewPtr, rt.Classes["UIView"]) {
				h := e.measureHeaderFooterView(viewPtr, width)
				t.stashPrebuiltSectionView(e, v.Ptr, sec, viewPtr, isHeader)
				return h, title, h > 0
			}
			if title == "" {
				return 0, "", false
			}
		}
		// Title-backed automatic height:
		lblH := (&UIViewNode{ClassName: "UILabel", Text: title, Font: &UIFontVal{Size: 13}, NumLines: 0}).preferredHeight(max(0, width-32))
		return max(defaultTableSectionBandH, math.Ceil(lblH)+10), title, true
	}

	for s := range t.ends {
		hh, ht, hp := resolveSide(s, true)
		fh, ft, fp := resolveSide(s, false)
		running += hh
		bands[s] = tableSectionBand{
			headerHeight:     hh,
			footerHeight:     fh,
			headerTitle:      ht,
			footerTitle:      ft,
			hasHeader:        hp && hh > 0,
			hasFooter:        fp && fh > 0,
			prefixBeforeRows: running,
		}
		running += fh
		bands[s].totalAfter = running
		if bands[s].hasHeader || bands[s].hasFooter {
			anyBand = true
		}
	}
	if anyBand {
		t.sectionBands = bands
	} else {
		t.recycleAllSectionViews(e, v.Ptr)
	}
}

func (t *tableView) stashPrebuiltSectionView(e *Env, tablePtr uint64, sec int, viewPtr uint64, isHeader bool) {
	node := e.getView(viewPtr)
	if node == nil {
		return
	}
	c := node.cellData()
	c.supplementary = true
	node.Superview = tablePtr
	if isHeader {
		if t.activeHeaders == nil {
			t.activeHeaders = make(map[int]uint64)
		}
		if old := t.activeHeaders[sec]; old != 0 && old != viewPtr {
			t.recycleSectionView(e, tablePtr, sec, old, true)
		}
		t.activeHeaders[sec] = viewPtr
	} else {
		if t.activeFooters == nil {
			t.activeFooters = make(map[int]uint64)
		}
		if old := t.activeFooters[sec]; old != 0 && old != viewPtr {
			t.recycleSectionView(e, tablePtr, sec, old, false)
		}
		t.activeFooters[sec] = viewPtr
	}
}

func (e *Env) obtainTableSectionView(v *UIViewNode, sec int, isHeader bool) uint64 {
	t := v.table
	rt := e.RT
	band := t.sectionBands[sec]
	var active map[int]uint64
	viewSel := tableViewFooterSel
	internalKey := titleFooterReuseKey
	title := band.footerTitle
	if isHeader {
		active = t.activeHeaders
		viewSel = tableViewHeaderSel
		internalKey = titleHeaderReuseKey
		title = band.headerTitle
	} else {
		active = t.activeFooters
	}
	if ptr := active[sec]; ptr != 0 {
		return ptr
	}
	var ptr uint64
	if t.delegate != 0 && rt.LookupMethod(rt.GetObjectClass(t.delegate), viewSel) != nil {
		ptr = rt.CallObjC(t.delegate, viewSel, v.Ptr, uint64(sec))
		if ptr != 0 && !rt.IsKindOfClass(ptr, rt.Classes["UIView"]) {
			ptr = 0
		}
	}
	if ptr == 0 && title != "" {
		if free := t.hfPool[internalKey]; len(free) > 0 {
			ptr = free[len(free)-1]
			t.hfPool[internalKey] = free[:len(free)-1]
			rt.CallObjC(ptr, "prepareForReuse")
		} else {
			ptr = rt.CallObjC(rt.AllocHostObj("UITableViewHeaderFooterView", nil), "initWithReuseIdentifier:", 0)
			e.getView(ptr).cellData().internalKey = internalKey
		}
		lbl := rt.CallObjC(ptr, "textLabel")
		rt.CallObjC(lbl, "setText:", rt.MakeNSString(title))
	}
	if ptr == 0 {
		// Explicit non-zero height without view or title: mount a blank container view.
		ptr = rt.CallObjC(rt.AllocHostObj("UIView", nil), "init")
	}
	node := e.getView(ptr)
	node.Superview = v.Ptr
	c := node.cellData()
	c.supplementary = true
	if isHeader {
		if t.activeHeaders == nil {
			t.activeHeaders = make(map[int]uint64)
		}
		t.activeHeaders[sec] = ptr
	} else {
		if t.activeFooters == nil {
			t.activeFooters = make(map[int]uint64)
		}
		t.activeFooters[sec] = ptr
	}
	willSel := tableWillDisplayFooterSel
	if isHeader {
		willSel = tableWillDisplayHeaderSel
	}
	if !c.displayed {
		c.displayed = true
		if t.delegate != 0 && rt.LookupMethod(rt.GetObjectClass(t.delegate), willSel) != nil {
			rt.CallObjC(t.delegate, willSel, v.Ptr, ptr, uint64(sec))
		}
	}
	return ptr
}

func (e *Env) setSectionViewFrame(view *UIViewNode, frame [4]float64) {
	e.setListCellFrame(view, frame)
	if view.cell != nil {
		if view.cell.bgView != 0 {
			bg := e.getView(view.cell.bgView)
			bg.Frame = view.Bounds
			bg.Bounds = view.Bounds
		}
		h := view.Bounds[3]
		w := max(0, frame[2]-32)
		if view.cell.detail != 0 {
			half := h * 0.55
			e.getView(view.cell.detail).Frame = [4]float64{16, half, w, h - half}
			h = half
		}
		if view.cell.label != 0 {
			e.getView(view.cell.label).Frame = [4]float64{16, 0, w, h}
		}
	}
}

func (e *Env) layoutTableSectionViews(v *UIViewNode, force bool) {
	t := v.table
	if t == nil || t.grid != nil || len(t.sectionBands) == 0 {
		return
	}
	width, height := v.Frame[2], v.Frame[3]
	if !force {
		keep := v.Subviews[:0]
		for _, ptr := range v.Subviews {
			node := e.getView(ptr)
			if node.cell == nil || !node.cell.supplementary {
				keep = append(keep, ptr)
			}
		}
		v.Subviews = keep
	}
	if width <= 0 || height <= 0 {
		t.recycleAllSectionViews(e, v.Ptr)
		return
	}
	topVis, botVis := t.offset, t.offset+height
	plainSticky := t.style == 0

	var keepH, keepF [64]bool
	var keepHMap, keepFMap map[int]bool
	markKeep := func(isH bool, s int) {
		if s < 64 {
			if isH {
				keepH[s] = true
			} else {
				keepF[s] = true
			}
			return
		}
		if isH {
			if keepHMap == nil {
				keepHMap = make(map[int]bool)
			}
			keepHMap[s] = true
		} else {
			if keepFMap == nil {
				keepFMap = make(map[int]bool)
			}
			keepFMap[s] = true
		}
	}
	isKept := func(isH bool, s int) bool {
		if s < 64 {
			if isH {
				return keepH[s]
			}
			return keepF[s]
		}
		if isH {
			return keepHMap[s]
		}
		return keepFMap[s]
	}

	firstSec := sort.Search(len(t.sectionBands), func(s int) bool {
		sr := t.sectionLayoutRect(s, width)
		return sr[1]+sr[3] > topVis
	})

	type pendingBand struct {
		sec      int
		isHeader bool
		frame    [4]float64
	}
	var visibleBands []pendingBand
	for s := firstSec; s < len(t.sectionBands); s++ {
		sr := t.sectionLayoutRect(s, width)
		if sr[1] >= botVis {
			break
		}
		band := t.sectionBands[s]
		if band.hasHeader {
			hr := t.headerLayoutRect(s, width)
			if plainSticky {
				fr := t.footerLayoutRect(s, width)
				maxHeaderY := max(hr[1], fr[1]-hr[3])
				hr[1] = min(max(topVis, hr[1]), maxHeaderY)
			}
			if hr[1]+hr[3] > topVis && hr[1] < botVis {
				markKeep(true, s)
				visibleBands = append(visibleBands, pendingBand{sec: s, isHeader: true, frame: hr})
			}
		}
		if band.hasFooter {
			fr := t.footerLayoutRect(s, width)
			if fr[1]+fr[3] > topVis && fr[1] < botVis {
				markKeep(false, s)
				visibleBands = append(visibleBands, pendingBand{sec: s, isHeader: false, frame: fr})
			}
		}
	}

	// Recycle offscreen headers/footers BEFORE obtaining new visible ones so reuse pools serve incoming sections.
	for s, ptr := range t.activeHeaders {
		if !isKept(true, s) {
			t.recycleSectionView(e, v.Ptr, s, ptr, true)
		}
	}
	for s, ptr := range t.activeFooters {
		if !isKept(false, s) {
			t.recycleSectionView(e, v.Ptr, s, ptr, false)
		}
	}

	for _, pb := range visibleBands {
		ptr := e.obtainTableSectionView(v, pb.sec, pb.isHeader)
		if ptr != 0 {
			e.setSectionViewFrame(e.getView(ptr), pb.frame)
			v.Subviews = append(v.Subviews, ptr)
		}
	}
}

func (t *tableView) sectionedFixedWindow(length float64) (int, int) {
	n := t.total()
	if n == 0 {
		return 0, 0
	}
	start := sort.Search(n, func(i int) bool {
		r := t.itemFrame(i, 0)
		return r[1]+r[3] > t.offset
	})
	end := sort.Search(n, func(i int) bool {
		r := t.itemFrame(i, 0)
		return r[1] >= t.offset+length
	})
	first := max(0, start-2)
	return first, min(n, first+2048, end+2)
}

func (t *tableView) sectionedMeasuredWindow(e *Env, v *UIViewNode, length float64) (int, int) {
	n := t.heights.count
	if n == 0 {
		return 0, 0
	}
	start := sort.Search(n, func(i int) bool {
		r := t.itemFrame(i, v.Frame[2])
		return r[1]+r[3] > t.offset
	})
	anchor := min(n-1, start)
	first := max(0, anchor-2)
	for i := first; i < anchor; i++ {
		t.measure(e, v, i)
	}
	end := anchor
	for end < n && end-first < 2048 {
		t.measure(e, v, end)
		r := t.itemFrame(end, v.Frame[2])
		end++
		if r[1] >= t.offset+length {
			break
		}
	}
	for j := 0; j < 2 && end < n && end-first < 2048; j++ {
		t.measure(e, v, end)
		end++
	}
	t.offset = max(0, min(t.offset, t.extent()-length))
	return first, end
}
