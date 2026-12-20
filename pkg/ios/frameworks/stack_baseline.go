package frameworks

const (
	stackFirstBaseline = 2
	stackLastBaseline  = 5
)

func (s *stackLayout) baselineAttribute() int {
	if s.axis&1 != 0 {
		return 0
	}
	switch s.alignment {
	case stackFirstBaseline:
		return layoutFirstBaseline
	case stackLastBaseline:
		return layoutLastBaseline
	default:
		return 0
	}
}

type stackBaselineItem struct {
	view   *UIViewNode
	offset float64
}

func (e *Env) alignStackBaselines(stack *UIViewNode, attr int) {
	var small [16]stackBaselineItem
	items := small[:0]
	if count := len(stack.stack.arranged); count > cap(items) {
		items = make([]stackBaselineItem, 0, count)
	}
	index := attr - layoutLastBaseline
	var line float64
	for _, ptr := range stack.stack.arranged {
		view := e.getView(ptr)
		if view == nil || view.Hidden {
			continue
		}
		e.layoutContentClass(view)
		source := e.baselineSource(view, attr)
		metric := view.baselineMetrics(view.Frame[2])[index]
		offset := metric.offset + metric.scale*view.Frame[3]
		if source != view {
			offset = e.forwardedBaselineOffset(view, source, index)
		}
		if len(items) == 0 || offset > line {
			line = offset
		}
		items = append(items, stackBaselineItem{view, offset})
	}
	for _, item := range items {
		item.view.Frame[1] = stack.Bounds[1] + line - item.offset
	}
}
