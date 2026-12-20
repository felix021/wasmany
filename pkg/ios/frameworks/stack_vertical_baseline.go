package frameworks

import "math"

type verticalStackItem struct {
	view        *UIViewNode
	first, last baselineMetric
	gap, weight float64
	natural     float64
	relative    bool
}

func (e *Env) verticalBaselineMetric(view *UIViewNode, attr int) baselineMetric {
	source := e.baselineSource(view, attr)
	e.layoutContentClass(source)
	index := attr - layoutLastBaseline
	if source.contentLayout.class == "" {
		if attr == layoutLastBaseline {
			return baselineMetric{scale: 1}
		}
		return baselineMetric{} // A non-text view contributes its adjacent edge.
	}
	if source != view {
		return baselineMetric{offset: e.forwardedBaselineOffset(view, source, index)}
	}
	return view.baselineMetrics(view.Frame[2])[index]
}

// Give descendants their actual widths and natural heights before resolving
// baseline views. Axial distribution happens once the baselines are known.
func (e *Env) prepareVerticalStack(st *stackLayout, breadth float64) {
	for _, ptr := range st.arranged {
		child := e.getView(ptr)
		if child.Hidden {
			continue
		}
		content := e.activeLayoutContent(child, breadth)
		cross, height := content[0], content[1]
		if cross < 0 {
			cross = child.preferredSize(0)
		}
		width := breadth
		if st.alignment != 0 && cross > 0 {
			width = min(width, cross)
			if width != breadth {
				height = e.activeLayoutContent(child, width)[1]
			}
		}
		if height < 0 {
			height = child.preferredSize(1)
		}
		placeStackChild(child, 1, st.alignment, child.Frame[1], height, breadth, cross)
	}
}

func (e *Env) layoutVerticalStackBaselines(stack *UIViewNode, scope *layoutCache) {
	length := stack.Frame[3]
	if length <= 0 || stack.Frame[2] <= 0 {
		return
	}
	st := stack.stack
	var small [16]verticalStackItem
	items := small[:0]
	if count := len(st.arranged); count > cap(items) {
		items = make([]verticalStackItem, 0, count)
	}
	for _, ptr := range st.arranged {
		child := e.getView(ptr)
		if child.Hidden {
			continue
		}
		spacing := st.spacingAfter(ptr)
		items = append(items, verticalStackItem{
			view: child, natural: child.Frame[3], gap: stackEdgeGap(spacing), relative: spacing != stackSpacingSystem,
		})
	}
	if len(items) == 0 {
		return
	}

	for i := range items {
		item := &items[i]
		if i > 0 && items[i-1].relative {
			item.first = e.verticalBaselineMetric(item.view, layoutFirstBaseline)
		}
		if i+1 < len(items) && item.relative {
			item.last = e.verticalBaselineMetric(item.view, layoutLastBaseline)
		}
	}

	extra, available, total, weights := verticalStackSpace(items, st, length)
	if e.fitVerticalStack(items, st.distribution, available, total, weights, scope, true) {
		extra, available, total, weights = verticalStackSpace(items, st, length)
		e.fitVerticalStack(items, st.distribution, available, total, weights, scope, false)
	}

	cursor := stack.Bounds[1]
	for i, item := range items {
		child := item.view
		if i > 0 && items[i-1].relative {
			cursor -= item.first.scale*child.Frame[3] + item.first.offset
		}
		child.Frame[1] = cursor
		if i+1 == len(items) {
			break
		}
		if item.relative {
			cursor += item.last.scale*child.Frame[3] + item.last.offset
		} else {
			cursor += child.Frame[3]
		}
		cursor += item.gap + extra
	}
}

func verticalStackSpace(items []verticalStackItem, st *stackLayout, length float64) (extra, available, total, weights float64) {
	// Express occupied height as fixed baseline offsets plus a weighted
	// sum of item heights. For adjacent text, the first-to-last span of
	// an interior item stays constant as that item's bounds grow.
	var fixed float64
	for i := range items {
		item := &items[i]
		weight := 1.0
		if i > 0 && items[i-1].relative {
			fixed -= item.first.offset
			weight -= item.first.scale
		}
		if i+1 < len(items) {
			fixed += item.gap
			if item.relative {
				fixed += item.last.offset
				weight += item.last.scale - 1
			}
		}
		// A custom descendant can expose a fixed last-baseline coordinate
		// above the first baseline of its parent. Don't grow such an item
		// as a way to reduce the occupied space.
		if weight < 0 {
			fixed += weight * item.natural
			weight = 0
		}
		item.weight = weight
		total += weight * item.natural
		weights += weight
	}

	extra = st.extraDistributedGap(length, fixed+total, len(items))
	available = max(0, length-fixed-extra*float64(len(items)-1))
	return extra, available, total, weights
}

func (e *Env) fitVerticalStack(items []verticalStackItem, distribution uint64, available, total, weights float64, scope *layoutCache, measure bool) bool {
	var changed bool
	var small [16]stackFillItem
	fit := small[:0]
	if distribution == 0 {
		if count := len(items); count > cap(fit) {
			fit = make([]stackFillItem, 0, count)
		}
		for _, item := range items {
			view := item.view
			hug := view.hugging(1)
			if item.weight == 0 {
				hug = 1001 // Growing this item cannot fill spare stack space.
			} else if item.natural == 0 {
				hug = 0
			}
			fit = append(fit, stackFillItem{view: view, size: item.natural * item.weight, hug: hug, compress: view.compression(1)})
		}
		balanceStackFill(fit, available, total)
	}
	for i, item := range items {
		height := item.natural
		switch {
		case distribution == 0 && item.weight > 0:
			height = fit[i].size / item.weight
		case distribution == 1 || distribution != 0 && total == 0:
			if weights > 0 {
				height = available / weights
			}
		case distribution != 0 && (distribution == 2 || total > available):
			height *= available / total
		}
		view := item.view
		previousHeight := view.Frame[3]
		if previousHeight != height {
			view.Frame[3], view.Bounds[3] = height, height
			if len(view.Subviews) != 0 {
				e.layoutSubtree(view, scope)
				if i > 0 && items[i-1].relative {
					next := e.verticalBaselineMetric(view, layoutFirstBaseline)
					var moved bool
					items[i].first, moved = fittedVerticalBaseline(item.first, next, previousHeight, height, measure)
					changed = changed || moved
				}
				if i+1 < len(items) && item.relative {
					next := e.verticalBaselineMetric(view, layoutLastBaseline)
					var moved bool
					items[i].last, moved = fittedVerticalBaseline(item.last, next, previousHeight, height, measure)
					changed = changed || moved
				}
			}
		}
	}
	return changed
}

func fittedVerticalBaseline(previous, next baselineMetric, oldHeight, height float64, measure bool) (baselineMetric, bool) {
	if !measure {
		return next, false
	}
	movement := next.offset + next.scale*height - previous.offset - previous.scale*oldHeight
	if previous != next && math.Abs(movement) > 1e-7 && math.Abs(height-oldHeight) > 1e-7 {
		// A forwarded baseline can follow a descendant constrained to the
		// container's center or bottom. Measure its movement during the
		// first fit so its offset participates in the second fit.
		slope := movement / (height - oldHeight)
		return baselineMetric{scale: slope, offset: next.offset + (next.scale-slope)*height}, true
	}
	return next, false
}
