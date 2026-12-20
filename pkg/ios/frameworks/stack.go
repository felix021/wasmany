package frameworks

import (
	"slices"
	"unicode/utf8"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

// Arranged views are a subset of subviews. Removing an arrangement alone
// must leave the view in the hierarchy.
type stackLayout struct {
	arranged                      []uint64
	axis, distribution, alignment uint64
	spacing                       float64
	customSpacing                 map[uint64]float64
	baselineRelative              bool
}

func (v *UIViewNode) stackData() *stackLayout {
	if v.stack == nil {
		v.stack = &stackLayout{}
	}
	return v.stack
}

func (e *Env) detachChild(v *UIViewNode, child uint64) {
	for owner := v; owner != nil; owner = e.getView(owner.Superview) {
		if owner != v && owner.crossConstraints == 0 {
			continue
		}
		owner.constraints = slices.DeleteFunc(owner.constraints, func(c *layoutConstraint) bool {
			if e.inLayoutSubtree(c.first.view, child) || e.inLayoutSubtree(c.second.view, child) {
				removeConstraintOwner(c)
				owner.layout = nil
				return true
			}
			return false
		})
	}
	if i := slices.Index(v.Subviews, child); i >= 0 {
		v.Subviews = slices.Delete(v.Subviews, i, i+1)
	}
	if v.stack != nil {
		v.stack.remove(child)
	}
	e.invalidateConstraints(v)
}

func (s *stackLayout) remove(child uint64) {
	s.extract(child)
	delete(s.customSpacing, child)
}

func (s *stackLayout) extract(child uint64) {
	if i := slices.Index(s.arranged, child); i >= 0 {
		s.arranged = slices.Delete(s.arranged, i, i+1)
	}
}

func (e *Env) registerStackView() {
	e.registerStackSpacing()
	rt := e.RT
	rt.AddMethod("UIStackView", "initWithArrangedSubviews:", func(rt *objc.Runtime, self uint64, sel string) {
		for _, child := range e.ReadNSArray(rt.CPU.X[2]) {
			rt.CallObjC(self, "addArrangedSubview:", child)
		}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIStackView", "arrangedSubviews", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = e.MakeNSArray(e.getView(self).stackData().arranged)
	})
	for _, name := range []string{"addArrangedSubview:", "insertArrangedSubview:atIndex:"} {
		rt.AddMethod("UIStackView", name, func(rt *objc.Runtime, self uint64, sel string) {
			child, index := rt.CPU.X[2], rt.CPU.X[3]
			if child == 0 || child == self {
				return
			}
			rt.CallObjC(self, "addSubview:", child)
			if e.getView(child).Superview != self {
				return
			}
			st := e.getView(self).stackData()
			st.extract(child)
			i := len(st.arranged)
			if sel == "insertArrangedSubview:atIndex:" && index < uint64(i) {
				i = int(index)
			}
			st.arranged = slices.Insert(st.arranged, i, child)
		})
	}
	rt.AddMethod("UIStackView", "removeArrangedSubview:", func(rt *objc.Runtime, self uint64, sel string) { e.getView(self).stackData().remove(rt.CPU.X[2]) })
	for _, pair := range [][2]string{{"axis", "setAxis:"}, {"alignment", "setAlignment:"}, {"distribution", "setDistribution:"}} {
		for _, name := range pair {
			rt.AddMethod("UIStackView", name, func(rt *objc.Runtime, self uint64, sel string) {
				st := e.getView(self).stackData()
				field := &st.axis
				switch pair[0] {
				case "alignment":
					field = &st.alignment
				case "distribution":
					field = &st.distribution
				}
				if sel == pair[0] {
					rt.CPU.X[0] = *field
				} else {
					*field = rt.CPU.X[2]
				}
			})
		}
	}
	rt.AddMethod("UIStackView", "layoutSubviews", func(rt *objc.Runtime, self uint64, sel string) {
		v := e.getView(self)
		if v.stack != nil && e.stackNeedsDescendantBaselines(v.stack) {
			e.layoutTree(v)
		} else {
			e.layoutStack(v)
		}
	})
}

func (v *UIViewNode) preferredSize(axis int) float64 {
	if v.preferred[axis] > 0 {
		return v.preferred[axis]
	}
	if v.Text == "" {
		return 0
	}
	font := v.layoutFontSize()
	if axis == 1 {
		return font * 1.25
	}
	return font * 0.6 * float64(utf8.RuneCountInString(v.Text))
}

func (e *Env) layoutStack(v *UIViewNode) {
	st := v.stack
	if st == nil {
		return
	}
	axis := int(st.axis & 1)
	cross := 1 - axis
	length, breadth := v.Frame[2+axis], v.Frame[2+cross]
	if length <= 0 || breadth <= 0 {
		return
	}
	if e.hasVerticalStackBaselines(st) {
		e.prepareVerticalStack(st, breadth)
	} else if st.distribution == 0 {
		e.layoutStackFill(st, axis, length, breadth)
	} else {
		e.layoutStackDistributed(st, axis, length, breadth)
	}
}

func (e *Env) layoutStackDistributed(st *stackLayout, axis int, length, breadth float64) {
	cross := 1 - axis
	baseline := st.baselineAttribute() != 0
	var count int
	var total, gapTotal float64
	var previous uint64
	custom := len(st.customSpacing) != 0
	gap := stackEdgeGap(st.spacing)
	for _, id := range st.arranged {
		child := e.getView(id)
		if child.Hidden {
			continue
		}
		count++
		total += child.preferredSize(axis)
		if custom {
			if previous != 0 {
				gapTotal += stackEdgeGap(st.spacingAfter(previous))
			}
			previous = id
		}
	}
	if count == 0 {
		return
	}
	if !custom {
		gapTotal = gap * float64(count-1)
	}
	extraGap := st.extraDistributedGap(length, total+gapTotal, count)
	available := max(0, length-gapTotal-extraGap*float64(count-1))
	cursor := 0.0
	for _, id := range st.arranged {
		child := e.getView(id)
		if child.Hidden {
			continue
		}
		size := child.preferredSize(axis)
		switch {
		case st.distribution == 1 || total == 0:
			size = available / float64(count)
		case st.distribution == 2 || total > available:
			size *= available / total
		}
		crossSize := child.preferredSize(cross)
		if baseline {
			if natural := e.activeLayoutContent(child, size)[cross]; natural >= 0 {
				crossSize = natural
			}
		}
		placeStackChild(child, axis, st.alignment, cursor, size, breadth, crossSize)
		if custom {
			gap = stackEdgeGap(st.spacingAfter(id))
		}
		cursor += size + gap + extraGap
	}
}

type stackFillItem struct {
	view          *UIViewNode
	size          float64
	hug, compress float32
}

func (e *Env) layoutStackFill(st *stackLayout, axis int, length, breadth float64) {
	var small [16]stackFillItem
	items := small[:0]
	var total float64
	for _, ptr := range st.arranged {
		child := e.getView(ptr)
		if child.Hidden {
			continue
		}
		width := 0.0
		if axis == 1 {
			width = breadth
		}
		natural := e.activeLayoutContent(child, width)[axis]
		size, hug := natural, child.hugging(axis)
		if natural < 0 {
			size = child.preferredSize(axis)
			if size == 0 {
				hug = 0
			}
		}
		total += size
		items = append(items, stackFillItem{view: child, size: size, hug: hug, compress: child.compression(axis)})
	}
	if len(items) == 0 {
		return
	}
	gap := stackEdgeGap(st.spacing)
	custom := len(st.customSpacing) != 0
	gapTotal := gap * float64(len(items)-1)
	if custom {
		gapTotal = 0
		for _, item := range items[:len(items)-1] {
			gapTotal += stackEdgeGap(st.spacingAfter(item.view.Ptr))
		}
	}
	balanceStackFill(items, max(0, length-gapTotal), total)
	cursor := 0.0
	for _, item := range items {
		width := 0.0
		if axis == 0 {
			width = item.size
		}
		crossSize := e.activeLayoutContent(item.view, width)[1-axis]
		if crossSize < 0 {
			crossSize = item.view.preferredSize(1 - axis)
		}
		placeStackChild(item.view, axis, st.alignment, cursor, item.size, breadth, crossSize)
		if custom {
			gap = stackEdgeGap(st.spacingAfter(item.view.Ptr))
		}
		cursor += item.size + gap
	}
}

func (s *stackLayout) extraDistributedGap(length, total float64, count int) float64 {
	if s.distribution == 3 && count > 1 {
		return max(0, length-total) / float64(count-1)
	}
	return 0
}

func balanceStackFill(items []stackFillItem, available, total float64) {
	if available > total {
		weakest := float32(1000)
		for _, item := range items {
			weakest = min(weakest, item.hug)
		}
		count := 0
		for _, item := range items {
			if item.hug == weakest {
				count++
			}
		}
		for i := range items {
			if items[i].hug == weakest {
				items[i].size += (available - total) / float64(count)
			}
		}
	} else {
		shrinkStackFill(items, total-available)
	}
}

func shrinkStackFill(items []stackFillItem, deficit float64) {
	for deficit > layoutTolerance {
		priority, shortest, count := float32(1001), 0.0, 0
		for _, item := range items {
			if item.size <= layoutTolerance || item.compress > priority {
				continue
			}
			if item.compress < priority {
				priority, shortest, count = item.compress, item.size, 1
			} else {
				shortest = min(shortest, item.size)
				count++
			}
		}
		if count == 0 {
			return
		}
		reduction := min(deficit/float64(count), shortest)
		for i := range items {
			item := &items[i]
			if item.compress == priority && item.size > layoutTolerance {
				item.size -= reduction
			}
		}
		deficit -= reduction * float64(count)
	}
}

func placeStackChild(child *UIViewNode, axis int, alignment uint64, cursor, size, breadth, preferredCross float64) {
	width, offset := breadth, 0.0
	if alignment != 0 && preferredCross > 0 {
		width = min(preferredCross, breadth)
		switch alignment {
		case 3:
			offset = (breadth - width) / 2
		case 4:
			offset = breadth - width
		}
	}
	cross := 1 - axis
	child.Frame[axis], child.Frame[cross] = cursor, offset
	child.Frame[axis+2], child.Frame[cross+2] = size, width
	child.Bounds[2], child.Bounds[3] = child.Frame[2], child.Frame[3]
}
