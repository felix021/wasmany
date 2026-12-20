package frameworks

import "github.com/felix021/wasmany/pkg/ios/objc"

const (
	layoutLastBaseline  = 11 // Includes the legacy NSLayoutAttributeBaseline alias.
	layoutFirstBaseline = 12
)

const (
	baselineLast  = "viewForLastBaselineLayout"
	baselineFirst = "viewForFirstBaselineLayout"
)

type baselineMetric struct {
	scale, offset float64
}

type layoutBaseline struct {
	view    *UIViewNode
	used    uint8
	dynamic bool
	metrics [2]baselineMetric
	sources [2]*UIViewNode
}

func baselineAttribute(attr int) bool {
	return attr == layoutFirstBaseline || attr == layoutLastBaseline
}

func validLayoutAnchor(anchor layoutAnchor) bool {
	return anchor.attr >= 1 && anchor.attr <= layoutFirstBaseline &&
		(!anchor.safe || !baselineAttribute(anchor.attr))
}

func (e *Env) registerBaselineViews() {
	rt := e.RT
	rt.AddMethod("UIView", "viewForBaselineLayout", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIView", baselineLast, func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = self
	})
	rt.AddMethod("UIView", baselineFirst, func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = rt.CallObjC(self, baselineLast)
	})
	for _, selector := range []string{baselineLast, baselineFirst} {
		rt.AddMethod("UIStackView", selector, func(rt *objc.Runtime, self uint64, _ string) {
			view := e.getView(self)
			child := e.stackBaselineView(view, selector == baselineFirst)
			if child != view && child.stack != nil {
				rt.CPU.X[0] = rt.CallObjC(child.Ptr, selector)
			} else {
				rt.CPU.X[0] = child.Ptr
			}
		})
	}
}

// Cache which selectors a view overrides. Values returned by these methods
// depend on the current view hierarchy and are resolved on each layout.
func (e *Env) baselineOverrides(v *UIViewNode) uint8 {
	state := &v.contentLayout
	if !state.baselineChecked {
		state.baselineChecked = true
		rt := e.RT
		class := rt.GetObjectClass(v.Ptr)
		for i, sel := range [...]string{baselineLast, baselineFirst} {
			method := rt.LookupMethod(class, sel)
			if method != nil && method != rt.LookupMethod(rt.Classes["UIView"], sel) &&
				method != rt.LookupMethod(rt.Classes["UIStackView"], sel) {
				state.baselineOverrides |= 1 << i
			}
		}
	}
	return state.baselineOverrides
}

func (e *Env) stackBaselineView(v *UIViewNode, first bool) *UIViewNode {
	selected := v
	if v.stack != nil {
		for _, ptr := range v.stack.arranged {
			child := e.getView(ptr)
			if child == nil || child.Hidden {
				continue
			}
			if v.stack.axis&1 == 0 {
				if selected == v || child.Frame[3] > selected.Frame[3] {
					selected = child
				}
			} else if first {
				return child
			} else {
				selected = child
			}
		}
	}
	return selected
}

func (e *Env) baselineSource(view *UIViewNode, attr int) *UIViewNode {
	for {
		index := attr - layoutLastBaseline
		override := e.baselineOverrides(view)
		next := view
		switch {
		case override&(1<<index) != 0 || attr == layoutFirstBaseline && override&1 != 0 && view.stack == nil:
			sel := baselineLast
			if attr == layoutFirstBaseline {
				sel = baselineFirst
			}
			ptr := e.RT.CallObjC(view.Ptr, sel)
			if obj := e.RT.GetHostObj(ptr); obj != nil {
				next, _ = obj.Data.(*UIViewNode)
			}
		case view.stack != nil:
			next = e.stackBaselineView(view, attr == layoutFirstBaseline)
		}
		if next == nil || next == view || !e.inLayoutSubtree(next.Ptr, view.Ptr) {
			return view
		}
		view = next
	}
}

func (e *Env) captureBaseline(cache *layoutCache, anchor layoutAnchor) {
	if anchor.view == 0 || !baselineAttribute(anchor.attr) {
		return
	}
	entry := cache.baselines[anchor.view]
	if entry.view == nil {
		view := e.getView(anchor.view)
		if view == nil {
			return
		}
		entry.view = view
		entry.dynamic = view.stack != nil || view.ClassName == "UIStackView" || e.baselineOverrides(view) != 0
		cache.forwardedBaselines = cache.forwardedBaselines || entry.dynamic
		e.layoutContentClass(view)
	}
	entry.used |= 1 << (anchor.attr - layoutLastBaseline)
	if cache.baselines == nil {
		cache.baselines = make(map[uint64]layoutBaseline)
	}
	cache.baselines[anchor.view] = entry
}

func (l *layoutCache) baselineTerm(anchor layoutAnchor) (scale, offset float64) {
	if entry, ok := l.baselines[anchor.view]; ok {
		metric := entry.metrics[anchor.attr-layoutLastBaseline]
		return metric.scale, metric.offset
	}
	return 1, 0
}

// Text baselines are relative to the vertical center of the bounds. Estimate
// their offset using the same line advances as intrinsic text measurement.
func (v *UIViewNode) baselineMetrics(width float64) [2]baselineMetric {
	if v.contentLayout.class == "" {
		// A view with no text baseline aligns by its bottom edge.
		return [2]baselineMetric{{scale: 1}, {scale: 1}}
	}
	font := v.layoutFontSize()
	span := 0.0
	if v.contentLayout.class == "UILabel" && v.NumLines != 1 && v.Text != "" && width > 0 {
		lines := v.wrappedTextLines(font, width)
		span = float64(lines-1) * font * 1.25 / 2
	}
	center := 0.35 * font
	return [2]baselineMetric{{0.5, center + span}, {0.5, center - span}}
}

// Measure a descendant's baseline from the top of the container's frame.
func (e *Env) forwardedBaselineOffset(view, source *UIViewNode, index int) float64 {
	e.layoutContentClass(source)
	metric := source.baselineMetrics(source.Frame[2])[index]
	y := metric.offset + metric.scale*source.Frame[3]
	for child := source; child != view; {
		parent := e.getView(child.Superview)
		y += child.Frame[1] - parent.Bounds[1]
		child = parent
	}
	return y
}

func (l *layoutCache) refreshForwardedBaselines(e *Env) bool {
	changed := false
	for ptr, entry := range l.baselines {
		if !entry.dynamic {
			continue
		}
		previous := entry
		for i := range entry.metrics {
			if entry.used&(1<<i) == 0 {
				continue
			}
			view := entry.view
			source := e.baselineSource(view, layoutLastBaseline+i)
			entry.sources[i] = source
			if source == view {
				entry.metrics[i] = view.baselineMetrics(view.Frame[2])[i]
			} else {
				entry.metrics[i] = baselineMetric{offset: e.forwardedBaselineOffset(view, source, i)}
			}
		}
		if previous != entry {
			l.baselines[ptr] = entry
			changed = true
		}
	}
	return changed
}

func (l *layoutCache) refreshBaselines(solution []float64) bool {
	changed := false
	for ptr, entry := range l.baselines {
		view := entry.view
		width := view.Frame[2]
		if solution != nil {
			if child, ok := l.index[ptr]; ok {
				width = solution[child+2]
			} else if l.fittingAxis == 0 {
				width = solution[len(solution)-1]
			}
		}
		current := view.baselineMetrics(width)
		for i := range current {
			if entry.used&(1<<i) == 0 || entry.sources[i] != nil && entry.sources[i] != view {
				current[i] = entry.metrics[i]
			}
		}
		if current != entry.metrics {
			entry.metrics = current
			l.baselines[ptr] = entry
			changed = true
		}
	}
	return changed
}
