package frameworks

import (
	"math"
	"math/bits"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

const heightSelector = "tableView:heightForRowAtIndexPath:"

// Unmeasured rows use the estimate. A sparse Fenwick tree stores only the
// corrections, so jumps never require allocating a full table of row offsets.
type rowHeights struct {
	estimate        float64
	measured, delta map[int]float64
	count           int
	delegate        bool
	automatic       map[int]bool
	changed         bool
}

func (h *rowHeights) top(i int) float64 {
	y := float64(i) * h.estimate
	for ; i > 0; i -= i & -i {
		y += h.delta[i]
	}
	return y
}

// index returns the row containing y, or count at the end.
func (h *rowHeights) index(y float64) int {
	i := 0
	for step := 1 << (bits.Len(uint(h.count)) - 1); step > 0; step >>= 1 {
		next := i + step
		if next <= h.count {
			span := float64(step)*h.estimate + h.delta[next]
			if y >= span {
				y -= span
				i = next
			}
		}
	}
	return i
}

func (h *rowHeights) update(i int, size float64) {
	old, ok := h.measured[i]
	if !ok {
		old = h.estimate
	}
	h.measured[i] = size
	if diff := size - old; diff != 0 {
		h.changed = true
		for k := i + 1; k > 0 && k <= h.count; k += k & -k {
			h.delta[k] += diff
		}
	}
}

func (t *tableView) requestedHeight(rt *objc.Runtime, ptr uint64, i int) float64 {
	h := t.heights
	if h.automatic[i] {
		return -1
	}
	size := t.height
	if h.delegate {
		size = rt.CallCGFloat(t.delegate, heightSelector, ptr, t.path(rt, i))
		if size != -1 && !(size >= 0 && size <= 1e6) {
			size = t.height
		}
	}
	if size == -1 {
		h.automatic[i] = true
	}
	return size
}

func (t *tableView) measure(e *Env, v *UIViewNode, i int) float64 {
	h := t.heights
	if size, ok := h.measured[i]; ok {
		if !h.automatic[i] {
			return size
		}
		if ptr := t.rows[i]; ptr != 0 && !e.getView(ptr).cell.needsMeasure {
			return size
		}
	}
	size := t.requestedHeight(e.RT, v.Ptr, i)
	if size == -1 {
		size = 44
		if ptr := t.bindCell(e, v, i, "tableView:cellForRowAtIndexPath:", "UITableViewCell"); ptr != 0 {
			c := e.getView(ptr).cell
			size = e.cellHeight(c, v.Frame[2])
			c.needsMeasure = false
		}
	}
	h.update(i, size)
	return size
}

func (e *Env) cellHeight(c *tableCell, width float64) float64 {
	if c.content != 0 {
		content := e.getView(c.content)
		content.Bounds[2], content.Frame[2] = width, width
		if h := e.layoutConstraints(content, true); h > 0 && h <= 1e6 {
			return math.Ceil(h)
		}
	}
	var total float64
	for _, ptr := range []uint64{c.label, c.detail} {
		if ptr != 0 {
			total += e.getView(ptr).preferredHeight(max(0, width-32))
		}
	}
	if total > 0 && total < 1e6-16 {
		return max(44, math.Ceil(total)+16)
	}
	return 44
}

func (t *tableView) resetHeights(rt *objc.Runtime, ptr uint64) {
	t.heights = nil
	delegate := t.delegate != 0 && rt.LookupMethod(rt.GetObjectClass(t.delegate), heightSelector) != nil
	if t.total() == 0 || (!delegate && t.height != -1) {
		return
	}
	estimate := t.estimate
	if estimate <= 0 {
		estimate = t.height
	}
	if estimate <= 0 {
		estimate = 44
	}
	h := &rowHeights{estimate: estimate, count: t.total(), delegate: delegate, automatic: make(map[int]bool), measured: make(map[int]float64), delta: make(map[int]float64)}
	t.heights = h
	// A delegate may mix exact heights with automatic rows. Do not build
	// offscreen cells just to compute the initial scroll extent.
	if delegate && t.estimate == 0 && t.total() <= 65536 {
		for i := 0; i < t.total(); i++ {
			if size := t.requestedHeight(rt, ptr, i); size >= 0 {
				h.update(i, size)
			}
		}
	}
}

// Keep the first visible row stationary as estimates above it are corrected.
// At the bottom, measure backwards so the last row stays flush with the edge.
func (t *tableView) measuredWindow(e *Env, v *UIViewNode, length float64) (int, int) {
	if len(t.sectionBands) > 0 {
		return t.sectionedMeasuredWindow(e, v, length)
	}
	h := t.heights
	n := h.count
	if t.offset > 0 && t.offset+length >= t.extent() {
		first := n
		for remaining := length; first > 0 && remaining > 0 && n-first < 2048; {
			first--
			remaining -= t.measure(e, v, first)
		}
		for j := 0; j < 2 && first > 0 && n-first < 2048; j++ {
			first--
			t.measure(e, v, first)
		}
		t.offset = max(0, t.extent()-length)
		return first, n
	}
	anchor := min(n-1, h.index(t.offset))
	inside := t.offset - h.top(anchor)
	first := max(0, anchor-2)
	// Release departing cells before measurement, since automatic rows
	// need the configured view to resolve the height. Keep cells already
	// prepared by scrollToRowAtIndexPath for the target window.
	if t.width == v.Frame[2] && (t.height == -1 || len(h.automatic) > 0) {
		if first > t.first {
			t.recycleOutside(e, first, n)
		} else if anchor < t.first {
			end := min(n, h.index(t.offset+length)+3)
			if end <= t.first {
				t.recycleOutside(e, first, end)
			}
		}
	}
	for i := first; i < anchor; i++ {
		t.measure(e, v, i)
	}
	end := anchor
	remaining := length + inside
	for end < n && remaining > 0 && end-first < 2048 {
		remaining -= t.measure(e, v, end)
		end++
	}
	for j := 0; j < 2 && end < n && end-first < 2048; j++ {
		t.measure(e, v, end)
		end++
	}
	t.offset = h.top(anchor) + inside
	if t.offset > 0 && t.offset+length > t.extent() {
		return t.measuredWindow(e, v, length)
	}
	return first, end
}

// A visible label can be edited without a data source reload. Leave its
// previous height in the prefix sums until the next anchored layout.
func (e *Env) invalidateCellSize(v *UIViewNode) {
	for depth := 0; v != nil && depth < 128; depth++ {
		if v.cell != nil {
			v.cell.needsMeasure = true
			return
		}
		v = e.getView(v.Superview)
	}
}
