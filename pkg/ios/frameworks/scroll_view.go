package frameworks

import (
	"math"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type scrollInsets [4]float64 // UIKit order: top, left, bottom, right.

const (
	scrollInsetAutomatic = iota
	scrollInsetScrollableAxes
	scrollInsetNever
	scrollInsetAlways
)

type scrollView struct {
	size         *[2]float64
	inset        scrollInsets
	lastAdjusted scrollInsets
	hasAdjusted  bool
	adjustment   uint64
	disabled     bool
	delegate     uint64
}

type scrollRange struct {
	min, max [2]float64
}

func (r scrollRange) clamp(axis int, offset float64) float64 {
	return max(r.min[axis], min(r.max[axis], offset))
}

type scrollSnapshot struct {
	Size     [2]float64 `json:"size"`
	Offset   [2]float64 `json:"offset"`
	Min      [2]float64 `json:"min"`
	Max      [2]float64 `json:"max"`
	Disabled bool       `json:"disabled,omitempty"`
}

func (v *UIViewNode) scrollData() *scrollView {
	if v.scroll == nil {
		v.scroll = &scrollView{}
	}
	return v.scroll
}

func (e *Env) isOrdinaryScrollView(ptr uint64) bool {
	rt := e.RT
	return rt.IsKindOfClass(ptr, rt.Classes["UIScrollView"]) &&
		!rt.IsKindOfClass(ptr, rt.Classes["UITableView"]) &&
		!rt.IsKindOfClass(ptr, rt.Classes["UICollectionView"]) &&
		!rt.IsKindOfClass(ptr, rt.Classes["UITextView"])
}

func (e *Env) scrollContentSize(view *UIViewNode) [2]float64 {
	if view.scroll != nil && view.scroll.size != nil {
		return *view.scroll.size
	}
	// Preserve scrolling to laid-out children when no size was set.
	var size [2]float64
	for _, id := range view.Subviews {
		child := e.getView(id)
		for axis := range size {
			end := child.Frame[axis] + child.Frame[axis+2]
			if finiteScrollValue(end) {
				size[axis] = max(size[axis], end)
			}
		}
	}
	return size
}

func (e *Env) adjustedScrollInsets(view *UIViewNode, size [2]float64) scrollInsets {
	var inset scrollInsets
	var behavior uint64
	if s := view.scroll; s != nil {
		inset, behavior = s.inset, s.adjustment
	}
	if behavior == scrollInsetNever {
		return inset
	}
	adjustV := behavior == scrollInsetAlways ||
		size[1]+inset[0]+inset[2] > view.Bounds[3] ||
		(behavior == scrollInsetAutomatic && e.isInsideNavigationOrTab(view))
	adjustH := behavior == scrollInsetAlways ||
		size[0]+inset[1]+inset[3] > view.Bounds[2]
	if !adjustV && !adjustH {
		return inset
	}
	safe := e.viewSafeAreaInsets(view)
	if adjustV {
		inset[0] += safe[0]
		inset[2] += safe[2]
	}
	if adjustH {
		inset[1] += safe[1]
		inset[3] += safe[3]
	}
	return inset
}

func scrollOffsetRange(view *UIViewNode, size [2]float64, inset scrollInsets) scrollRange {
	r := scrollRange{min: [2]float64{-inset[1], -inset[0]}}
	r.max = [2]float64{
		max(r.min[0], size[0]+inset[3]-view.Bounds[2]),
		max(r.min[1], size[1]+inset[2]-view.Bounds[3]),
	}
	return r
}

func (e *Env) scrollViewSnapshot(view *UIViewNode) *scrollSnapshot {
	size := e.scrollContentSize(view)
	r := scrollOffsetRange(view, size, e.adjustedScrollInsets(view, size))
	return &scrollSnapshot{
		Size:     size,
		Min:      r.min,
		Max:      r.max,
		Offset:   [2]float64{view.Bounds[0], view.Bounds[1]},
		Disabled: view.scroll != nil && view.scroll.disabled,
	}
}

func finiteScrollValue(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func (e *Env) setScrollViewOffset(view *UIViewNode, x, y float64) {
	if !finiteScrollValue(x) || !finiteScrollValue(y) || (view.Bounds[0] == x && view.Bounds[1] == y) {
		return
	}
	view.Bounds[0], view.Bounds[1] = x, y
	if view.scroll == nil || view.scroll.delegate == 0 {
		return
	}
	rt, delegate := e.RT, view.scroll.delegate
	if rt.LookupMethod(rt.GetObjectClass(delegate), "scrollViewDidScroll:") != nil {
		rt.CallObjC(delegate, "scrollViewDidScroll:", view.Ptr)
	}
}

func (e *Env) applyAdjustedScrollInsetTransition(view *UIViewNode, size [2]float64, old, adjusted scrollInsets) {
	state := view.scrollData()
	state.lastAdjusted = adjusted
	state.hasAdjusted = true
	if old == adjusted {
		return
	}
	before := scrollOffsetRange(view, size, old)
	after := scrollOffsetRange(view, size, adjusted)
	offset := [2]float64{view.Bounds[0], view.Bounds[1]}
	for axis := range offset {
		switch offset[axis] {
		case before.min[axis]:
			offset[axis] = after.min[axis]
		case before.max[axis]:
			offset[axis] = after.max[axis]
		}
	}
	e.setScrollViewOffset(view, offset[0], offset[1])
	if delegate := state.delegate; delegate != 0 &&
		e.RT.LookupMethod(e.RT.GetObjectClass(delegate), "scrollViewDidChangeAdjustedContentInset:") != nil {
		e.RT.CallObjC(delegate, "scrollViewDidChangeAdjustedContentInset:", view.Ptr)
	}
}

func (e *Env) reconcileScrollAdjustedInsets(view *UIViewNode) {
	if view == nil {
		return
	}
	size := e.scrollContentSize(view)
	adjusted := e.adjustedScrollInsets(view, size)
	if view.scroll == nil {
		if adjusted == (scrollInsets{}) {
			return
		}
		state := view.scrollData()
		state.hasAdjusted = true
		e.applyAdjustedScrollInsetTransition(view, size, scrollInsets{}, adjusted)
		return
	}
	state := view.scroll
	old := state.inset
	if state.hasAdjusted {
		old = state.lastAdjusted
	}
	e.applyAdjustedScrollInsetTransition(view, size, old, adjusted)
}

func (e *Env) updateScrollInsets(view *UIViewNode, inset scrollInsets, behavior uint64) {
	size := e.scrollContentSize(view)
	state := view.scrollData()
	old := e.adjustedScrollInsets(view, size)
	if state.hasAdjusted {
		old = state.lastAdjusted
	}
	state.inset, state.adjustment = inset, behavior
	adjusted := e.adjustedScrollInsets(view, size)
	e.applyAdjustedScrollInsetTransition(view, size, old, adjusted)
}

// ScrollIOSView applies a user scroll to a live, enabled UIScrollView.
func (e *Env) ScrollIOSView(ptr uint64, x, y float64) bool {
	obj := e.RT.GetHostObj(ptr)
	if obj == nil || !finiteScrollValue(x) || !finiteScrollValue(y) || !e.isOrdinaryScrollView(ptr) {
		return false
	}
	view, ok := obj.Data.(*UIViewNode)
	if !ok || (view.scroll != nil && view.scroll.disabled) {
		return false
	}
	size := e.scrollContentSize(view)
	r := scrollOffsetRange(view, size, e.adjustedScrollInsets(view, size))
	e.setScrollViewOffset(view, r.clamp(0, x), r.clamp(1, y))
	return true
}

func (e *Env) registerScrollView() {
	rt := e.RT
	add := func(selector string, fn func(*objc.Runtime, *UIViewNode)) {
		rt.AddMethod("UIScrollView", selector, func(rt *objc.Runtime, self uint64, _ string) {
			if e.isOrdinaryScrollView(self) {
				fn(rt, e.getView(self))
				return
			}
			// Keep no-op compatibility for UIKit controls with their own scroll data.
			if selector == "isScrollEnabled" {
				rt.CPU.X[0] = 1
			}
		})
	}
	add("setContentSize:", func(rt *objc.Runtime, v *UIViewNode) {
		w, h := rt.CPU.GetD(0), rt.CPU.GetD(1)
		if finiteScrollValue(w) && finiteScrollValue(h) {
			state := v.scrollData()
			old := e.adjustedScrollInsets(v, e.scrollContentSize(v))
			if state.hasAdjusted {
				old = state.lastAdjusted
			}
			next := [2]float64{max(0, w), max(0, h)}
			state.size = &next
			e.applyAdjustedScrollInsetTransition(v, next, old, e.adjustedScrollInsets(v, next))
		}
	})
	add("contentSize", func(rt *objc.Runtime, v *UIViewNode) {
		size := e.scrollContentSize(v)
		rt.CPU.SetD(0, size[0])
		rt.CPU.SetD(1, size[1])
	})
	for _, selector := range []string{"setContentOffset:", "setContentOffset:animated:"} {
		add(selector, func(rt *objc.Runtime, v *UIViewNode) {
			e.setScrollViewOffset(v, rt.CPU.GetD(0), rt.CPU.GetD(1))
		})
	}
	add("contentOffset", func(rt *objc.Runtime, v *UIViewNode) {
		rt.CPU.SetD(0, v.Bounds[0])
		rt.CPU.SetD(1, v.Bounds[1])
	})
	add("setDelegate:", func(rt *objc.Runtime, v *UIViewNode) {
		v.scrollData().delegate = rt.CPU.X[2]
	})
	add("delegate", func(rt *objc.Runtime, v *UIViewNode) {
		rt.CPU.X[0] = v.scrollData().delegate
	})
	add("setScrollEnabled:", func(rt *objc.Runtime, v *UIViewNode) {
		v.scrollData().disabled = rt.CPU.X[2] == 0
	})
	add("isScrollEnabled", func(rt *objc.Runtime, v *UIViewNode) {
		rt.CPU.X[0] = boolInt(v.scroll == nil || !v.scroll.disabled)
	})
	add("setContentInset:", func(rt *objc.Runtime, v *UIViewNode) {
		top, left, bottom, right := rt.ReadRectRegs()
		inset := scrollInsets{top, left, bottom, right}
		for _, value := range inset {
			if !finiteScrollValue(value) {
				return
			}
		}
		e.updateScrollInsets(v, inset, v.scrollData().adjustment)
	})
	add("contentInset", func(rt *objc.Runtime, v *UIViewNode) {
		i := v.scrollData().inset
		rt.WriteRectRegs(i[0], i[1], i[2], i[3])
	})
	add("adjustedContentInset", func(rt *objc.Runtime, v *UIViewNode) {
		i := e.adjustedScrollInsets(v, e.scrollContentSize(v))
		rt.WriteRectRegs(i[0], i[1], i[2], i[3])
	})
	add("setContentInsetAdjustmentBehavior:", func(rt *objc.Runtime, v *UIViewNode) {
		if behavior := rt.CPU.X[2]; behavior <= scrollInsetAlways {
			e.updateScrollInsets(v, v.scrollData().inset, behavior)
		}
	})
	add("contentInsetAdjustmentBehavior", func(rt *objc.Runtime, v *UIViewNode) {
		rt.CPU.X[0] = v.scrollData().adjustment
	})
	add("scrollRectToVisible:animated:", func(rt *objc.Runtime, v *UIViewNode) {
		x, y, w, h := rt.ReadRectRegs()
		rect := [4]float64{x, y, w, h}
		size := e.scrollContentSize(v)
		inset := e.adjustedScrollInsets(v, size)
		r := scrollOffsetRange(v, size, inset)
		leading, trailing := [2]float64{inset[1], inset[0]}, [2]float64{inset[3], inset[2]}
		var offset [2]float64
		for axis := range offset {
			near := max(0, rect[axis])
			far := min(size[axis], rect[axis]+rect[axis+2])
			if !finiteScrollValue(near) || !finiteScrollValue(far) || far <= near {
				return
			}
			viewport := max(0, v.Bounds[axis+2]-leading[axis]-trailing[axis])
			current := v.Bounds[axis] + leading[axis]
			next := current
			switch {
			case near < current && far <= current+viewport:
				next = max(near, far-viewport)
			case near >= current && far > current+viewport:
				next = min(near, far-viewport)
			}
			offset[axis] = r.clamp(axis, next-leading[axis])
		}
		e.setScrollViewOffset(v, offset[0], offset[1])
	})
}
