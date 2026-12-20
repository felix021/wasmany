package frameworks

import (
	"math"
	"slices"
	"strings"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

// Attribute numbers follow NSLayoutAttribute. Leading and trailing use LTR.
type layoutAnchor struct {
	view uint64
	attr int
	safe bool
}

type layoutConstraint struct {
	ptr                  uint64
	first, second        layoutAnchor
	multiplier, constant float64
	priority             float32
	relation             int
	owner                *UIViewNode
	crossesHierarchy     bool
}

func (e *Env) anchor(item uint64, attr int) layoutAnchor {
	if ho := e.RT.GetHostObj(item); ho != nil && ho.Class != nil && ho.Class.Name == "UILayoutGuide" {
		if view, ok := ho.Data.(uint64); ok {
			return layoutAnchor{view, attr, true}
		}
	}
	return layoutAnchor{item, attr, false}
}

func (e *Env) setConstraint(c *layoutConstraint, active bool) {
	if c == nil || active == (c.owner != nil) {
		return
	}
	if !active {
		v := c.owner
		v.constraints = slices.DeleteFunc(v.constraints, func(other *layoutConstraint) bool { return other == c })
		removeConstraintOwner(c)
		e.invalidateConstraints(v)
		return
	}
	a, b := e.getView(c.first.view), e.getView(c.second.view)
	if a == nil || !validLayoutAnchor(c.first) || (b != nil && !validLayoutAnchor(c.second)) {
		return
	}
	owner := a
	if b != nil && b != a {
		owner = e.commonLayoutAncestor(a, b)
		if owner == nil {
			return
		}
		c.crossesHierarchy = (a != owner && a.Superview != owner.Ptr) ||
			(b != owner && b.Superview != owner.Ptr)
		if c.crossesHierarchy {
			owner.crossConstraints++
		}
	}
	c.owner = owner
	owner.constraints = append(owner.constraints, c)
	e.invalidateConstraints(owner)
}

func (e *Env) invalidateConstraints(v *UIViewNode) {
	if v == nil {
		return
	}
	v.layout = nil
	e.invalidateCellSize(v)
	for p := e.getView(v.Superview); p != nil; p = e.getView(p.Superview) {
		if p.Ptr == v.Superview || p.crossConstraints > 0 {
			p.layout = nil
		}
	}
}

// Constants change equation values but neither their ownership nor priority.
func (e *Env) invalidateConstraintValues(v *UIViewNode) {
	if v == nil {
		return
	}
	e.invalidateCellSize(v)
	for p := v; p != nil; p = e.getView(p.Superview) {
		if p.layout != nil && (p == v || p.Ptr == v.Superview || p.crossConstraints > 0) {
			p.layout.dirty = true
		}
	}
}

func (e *Env) registerConstraints() {
	e.registerBaselineViews()
	rt := e.RT
	rt.AddMethod("UIView", "setTranslatesAutoresizingMaskIntoConstraints:", func(rt *objc.Runtime, self uint64, sel string) {
		v := e.getView(self)
		if disabled := rt.CPU.X[2] == 0; v.disableMask != disabled {
			v.disableMask = disabled
			e.invalidateConstraintValues(v)
		}
	})
	rt.AddMethod("UIView", "translatesAutoresizingMaskIntoConstraints", func(rt *objc.Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 1
		if e.getView(self).disableMask {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("UIView", "safeAreaLayoutGuide", func(rt *objc.Runtime, self uint64, sel string) {
		v := e.getView(self)
		if v.safeGuide == 0 {
			v.safeGuide = rt.AllocHostObj("UILayoutGuide", self)
		}
		rt.CPU.X[0] = v.safeGuide
	})
	addAnchor := func(class, name string, attribute int) {
		rt.AddMethod(class, name+"Anchor", func(rt *objc.Runtime, self uint64, sel string) {
			ho := rt.EnsureHostObj(self)
			if ho.Props == nil {
				ho.Props = map[string]uint64{}
			}
			if ho.Props[sel] == 0 {
				ho.Props[sel] = rt.AllocHostObj("NSLayoutAnchor", e.anchor(self, attribute))
			}
			rt.CPU.X[0] = ho.Props[sel]
		})
	}
	for i, name := range []string{"left", "right", "top", "bottom", "leading", "trailing", "width", "height", "centerX", "centerY"} {
		addAnchor("UIView", name, i+1)
		addAnchor("UILayoutGuide", name, i+1)
	}
	addAnchor("UIView", "firstBaseline", layoutFirstBaseline)
	addAnchor("UIView", "lastBaseline", layoutLastBaseline)
	readAnchor := func(ptr uint64) layoutAnchor {
		if ho := rt.GetHostObj(ptr); ho != nil {
			a, _ := ho.Data.(layoutAnchor)
			return a
		}
		return layoutAnchor{}
	}
	create := func(c *layoutConstraint) {
		c.priority = 1000
		c.ptr = rt.AllocHostObj("NSLayoutConstraint", c)
		rt.CPU.X[0] = c.ptr
	}
	for rel, op := range []string{"LessThanOrEqual", "Equal", "GreaterThanOrEqual"} {
		for _, suffix := range []string{"Constant:", "Anchor:", "Anchor:constant:", "Anchor:multiplier:", "Anchor:multiplier:constant:"} {
			rt.AddMethod("NSLayoutAnchor", "constraint"+op+"To"+suffix, func(rt *objc.Runtime, self uint64, sel string) {
				c := &layoutConstraint{first: readAnchor(self), relation: rel - 1, multiplier: 1}
				if suffix == "Constant:" {
					c.constant = rt.CPU.GetD(0)
				} else {
					c.second = readAnchor(rt.CPU.X[2])
					var reg uint32
					if strings.Contains(suffix, "multiplier:") {
						c.multiplier = rt.CPU.GetD(0)
						reg++
					}
					if strings.HasSuffix(suffix, "constant:") {
						c.constant = rt.CPU.GetD(reg)
					}
				}
				create(c)
			})
		}
	}
	rt.AddClassMethod("NSLayoutConstraint", "constraintWithItem:attribute:relatedBy:toItem:attribute:multiplier:constant:", func(rt *objc.Runtime, self uint64, sel string) {
		x := rt.CPU.X
		create(&layoutConstraint{first: e.anchor(x[2], int(x[3])), second: e.anchor(x[5], int(x[6])), relation: int(int32(x[4])), multiplier: rt.CPU.GetD(0), constant: rt.CPU.GetD(1)})
	})
	get := func(ptr uint64) *layoutConstraint {
		if ho := rt.GetHostObj(ptr); ho != nil {
			c, _ := ho.Data.(*layoutConstraint)
			return c
		}
		return nil
	}
	for _, sel := range []string{"setActive:", "isActive", "constant", "setConstant:", "priority", "setPriority:", "multiplier"} {
		rt.AddMethod("NSLayoutConstraint", sel, func(rt *objc.Runtime, self uint64, sel string) {
			c := get(self)
			if c == nil {
				return
			}
			switch sel {
			case "setActive:":
				e.setConstraint(c, rt.CPU.X[2] != 0)
			case "isActive":
				rt.CPU.X[0] = 0
				if c.owner != nil {
					rt.CPU.X[0] = 1
				}
			case "constant":
				rt.CPU.SetD(0, c.constant)
			case "setConstant:":
				if value := rt.CPU.GetD(0); value != c.constant {
					c.constant = value
					e.invalidateConstraintValues(c.owner)
				}
			case "priority":
				rt.CPU.SetS(0, c.priority)
			case "setPriority:":
				if value := rt.CPU.GetS(0); value > 0 && value <= 1000 && c.priority != value {
					c.priority = value
					e.invalidateConstraints(c.owner)
				}
			case "multiplier":
				rt.CPU.SetD(0, c.multiplier)
			}
		})
	}
	for _, sel := range []string{"activateConstraints:", "deactivateConstraints:", "addConstraints:", "removeConstraints:", "addConstraint:", "removeConstraint:"} {
		apply := func(rt *objc.Runtime, self uint64, sel string) {
			active := strings.HasPrefix(sel, "a")
			if strings.HasSuffix(sel, "Constraints:") {
				for _, ptr := range e.ReadNSArray(rt.CPU.X[2]) {
					e.setConstraint(get(ptr), active)
				}
			} else {
				e.setConstraint(get(rt.CPU.X[2]), active)
			}
		}
		if strings.Contains(sel, "activate") {
			rt.AddClassMethod("NSLayoutConstraint", sel, apply)
		} else {
			rt.AddMethod("UIView", sel, apply)
		}
	}
	rt.AddMethod("UIView", "constraints", func(rt *objc.Runtime, self uint64, sel string) {
		var ids []uint64
		for _, c := range e.getView(self).constraints {
			ids = append(ids, c.ptr)
		}
		rt.CPU.X[0] = e.MakeNSArray(ids)
	})
}

// Each row represents sum(coeff[i]*frame[i]) = rhs. A frame uses four
// consecutive variables (x, y, width, height). Pivoting on the first free
// variable keeps sibling chains sparse and makes ties deterministic.
type layoutRow struct {
	coeff map[int]float64
	rhs   float64
}

func (r layoutRow) pivot() int {
	p := -1
	for i, n := range r.coeff {
		if math.Abs(n) > 1e-9 && (p < 0 || i < p) {
			p = i
		}
	}
	return p
}

func (r layoutRow) residual(x []float64) float64 {
	sum := -r.rhs
	for i, n := range r.coeff {
		sum += n * x[i]
	}
	return sum
}

func (basis layoutBasis) insert(row layoutRow) int {
	for {
		p := row.pivot()
		if p < 0 {
			return -1
		}
		n := row.coeff[p]
		delete(row.coeff, p)
		if b := basis[p]; b.coeff != nil {
			row.rhs -= n * b.rhs
			for i, v := range b.coeff {
				row.coeff[i] -= n * v
			}
			continue
		}
		row.rhs /= n
		for i, v := range row.coeff {
			row.coeff[i] = v / n
		}
		basis[p] = row
		return p
	}
}

type layoutBasis []layoutRow
type layoutInput struct {
	view                *UIViewNode
	frame               [4]float64
	size, content       [2]float64
	origin, preferred   [2]float64
	text, placeholder   string
	font                *UIFontVal
	lines               int64
	measuredWidth       float64
	parent, depth       int
	hasIntrinsic, wraps bool
}
type layoutCache struct {
	fittedSize         float64
	fittingAxis        int
	dirty              bool
	bounds             [4]float64
	children           []layoutInput
	rules              []*layoutConstraint
	index              map[uint64]int
	covered            map[uint64]bool
	baselines          map[uint64]layoutBaseline
	forwardedBaselines bool
}

func (e *Env) layoutTree(v *UIViewNode) {
	e.layoutSubtree(v, nil)
}

func (e *Env) layoutSubtree(v *UIViewNode, scope *layoutCache) {
	scope = e.layoutChildren(v, scope)
	if len(v.Subviews) != 0 {
		e.layoutDescendants(v, scope)
	}
}

func (e *Env) layoutDescendants(v *UIViewNode, scope *layoutCache) {
	for _, ptr := range v.Subviews {
		e.layoutSubtree(e.getView(ptr), scope)
	}
	// Widths and descendant frames are ready for baseline measurement.
	if st := v.stack; st != nil {
		if attr := st.baselineAttribute(); attr != 0 {
			e.alignStackBaselines(v, attr)
		} else if e.hasVerticalStackBaselines(st) {
			e.layoutVerticalStackBaselines(v, scope)
		}
	}
	// A forwarded baseline can move when its descendant is laid out.
	if cache := v.forwardedBaselineCache(scope); cache != nil && cache.refreshForwardedBaselines(e) {
		cache.dirty = true
		e.layoutConstraints(v, false)
	}
}

func (v *UIViewNode) forwardedBaselineCache(scope *layoutCache) *layoutCache {
	if cache := v.layout; cache != nil && cache.forwardedBaselines && (scope == nil || scope == cache) {
		return cache
	}
	return nil
}

func (e *Env) layoutChildren(v *UIViewNode, scope *layoutCache) *layoutCache {
	if v.table != nil {
		e.layoutTable(v)
	}
	e.layoutStack(v)
	if scope != nil && scope.covered[v.Ptr] {
		// Stack layout also positions unconstrained arranged children. Keep
		// the integrated geometry for views present in the equations.
		if v.stack != nil {
			for _, ptr := range v.stack.arranged {
				if i, ok := scope.index[ptr]; ok {
					ch := &scope.children[i/4]
					ch.view.Frame = ch.frame
					ch.view.Bounds[2], ch.view.Bounds[3] = ch.frame[2], ch.frame[3]
				}
			}
		}
		return scope
	}
	e.layoutConstraints(v, false)
	if v.layout != nil && v.layout.covered != nil {
		return v.layout
	}
	return nil
}

// A fitting pass fixes the cross-axis dimension and solves for the other.
func (e *Env) layoutConstraints(v *UIViewNode, fitting bool) float64 {
	axis := -1
	if fitting {
		axis = 1
	}
	return e.solveConstraints(v, axis)
}

func (e *Env) solveConstraints(v *UIViewNode, fittingAxis int) float64 {
	if len(v.Subviews) == 0 {
		return 0
	}
	cache := v.layout
	dirty := cache == nil
	if cache == nil {
		cache = e.buildLayoutCache(v)
		v.layout = cache
	}
	dirty = dirty || cache.dirty
	if len(cache.rules) == 0 {
		return 0
	}
	bounds := [4]float64{v.Bounds[0], v.Bounds[1], v.Frame[2], v.Frame[3]}
	if bounds != cache.bounds {
		dirty = true
		cache.bounds = bounds
	}
	// Compare the inputs on a cache hit. In particular, frame-based
	// UIView children don't run any intrinsic or fallback measurement.
	if !dirty && cache.fittingAxis == fittingAxis {
		crossHierarchy := cache.covered != nil
		for i := range cache.children {
			ch := &cache.children[i]
			view := ch.view
			if view.Frame != ch.frame || view.preferred != ch.preferred ||
				view.Text != ch.text || crossHierarchy && (view.Bounds[0] != ch.origin[0] || view.Bounds[1] != ch.origin[1]) {
				dirty = true
				break
			}
			if (ch.hasIntrinsic || ch.text != "") &&
				(view.Font != ch.font || view.NumLines != ch.lines || view.Placeholder != ch.placeholder ||
					ch.wraps && view.Frame[2] != ch.measuredWidth) {
				dirty = true
				break
			}
		}
		if !dirty {
			return cache.fittedSize
		}
	}
	cache.fittingAxis = fittingAxis
	cache.dirty = false
	prioritized := cache.rules[len(cache.rules)-1].priority < 1000
	for i := range cache.children {
		ch := &cache.children[i]
		view := ch.view
		width := view.Frame[2]
		ch.origin = [2]float64{view.Bounds[0], view.Bounds[1]}
		ch.preferred, ch.text, ch.placeholder = view.preferred, view.Text, view.Placeholder
		ch.font, ch.lines, ch.measuredWidth = view.Font, view.NumLines, width
		ch.wraps = view.NumLines != 1 && view.Text != "" && view.contentLayout.class == "UILabel"
		if view.Text == "" {
			ch.size = [2]float64{max(view.preferred[0], 0), max(view.preferred[1], 0)}
		} else {
			ch.size = [2]float64{view.preferredSize(0), view.preferredHeight(width)}
		}
		if ch.hasIntrinsic {
			ch.content = e.activeLayoutContent(view, width)
			prioritized = prioritized || ch.content[0] >= 0 || ch.content[1] >= 0
		}
	}
	if cache.forwardedBaselines {
		cache.refreshForwardedBaselines(e)
	}
	if cache.baselines != nil {
		cache.refreshBaselines(nil)
	}
	var size float64
	if prioritized {
		size = cache.solvePriorities(e, v.Ptr)
	} else {
		size = cache.solve(v.Ptr)
	}
	cache.fittedSize = size
	if fittingAxis >= 0 {
		cache.bounds[fittingAxis+2] = math.Ceil(size)
	}
	return size
}

func (l *layoutCache) equation(parent uint64, c *layoutConstraint) layoutRow {
	r := layoutRow{coeff: make(map[int]float64), rhs: c.constant}
	add := func(a layoutAnchor, m float64) {
		if a.view == 0 {
			return
		}
		axis := 0
		switch a.attr {
		case 3, 4, 8, 10, layoutFirstBaseline, layoutLastBaseline:
			axis = 1
		}
		pos, size := 1.0, 0.0
		switch a.attr {
		case 2, 4, 6:
			size = 1
		case 7, 8:
			pos, size = 0, 1
		case 9, 10:
			size = 0.5
		case layoutFirstBaseline, layoutLastBaseline:
			var offset float64
			size, offset = l.baselineTerm(a)
			r.rhs -= m * offset
		case 1, 3, 5:
		default:
			return
		}
		if a.view == parent {
			start, length := l.bounds[axis], l.bounds[axis+2]
			if a.safe && axis == 1 {
				start += 47
				length = max(0, length-81)
			}
			if l.fittingAxis == axis {
				r.coeff[4*len(l.children)] += m * size
				length = 0
			}
			r.rhs -= m * (pos*start + size*length)
		} else {
			i := l.index[a.view]
			r.coeff[i+axis] += m * pos
			r.coeff[i+axis+2] += m * size
			if a.safe && axis == 1 {
				r.rhs -= m * (pos*47 - size*81)
			}
			if pos != 0 && l.covered != nil {
				for p := l.children[i/4].parent; p >= 0; p = l.children[p].parent {
					r.coeff[4*p+axis] += m * pos
					r.rhs += m * pos * l.children[p].origin[axis]
				}
			}
		}
	}
	add(c.first, 1)
	add(c.second, -c.multiplier)
	return r
}

func (l *layoutCache) keepContainerOrigins(basis layoutBasis, manual bool) {
	for i, ch := range l.children {
		if !l.covered[ch.view.Ptr] {
			continue
		}
		for axis := range 2 {
			frameBased := !ch.view.disableMask && ch.view.preferred[axis] > 0
			if frameBased == manual {
				basis.insert(layoutRow{map[int]float64{4*i + axis: 1}, ch.view.Frame[axis]})
			}
		}
	}
}

func (l *layoutCache) solve(parent uint64) float64 {
	n := len(l.children) * 4
	if l.fittingAxis >= 0 {
		n++
	}
	x := make([]float64, n)
	basis := make(layoutBasis, len(x))
	// Start with equalities. Add violated bounds in priority order and
	// re-solve so that stronger bounds can displace weaker equalities.
	active := make([]bool, len(l.rules))
	wrapped := false
	for {
		clear(basis)
		manualOrigins := l.covered != nil
		for i, c := range l.rules {
			if manualOrigins && c.priority < 1000 {
				l.keepContainerOrigins(basis, true)
				manualOrigins = false
			}
			if c.relation != 0 && !active[i] {
				continue
			}
			// Repeated minimum or maximum constants on one dimension
			// collapse to the strongest applicable bound.
			if c.relation != 0 && c.second.view == 0 {
				for j, other := range l.rules {
					if active[j] && other.priority == c.priority && other.first == c.first && other.second.view == 0 && other.relation == c.relation && float64(c.relation)*(other.constant-c.constant) > 0 {
						c = other
					}
				}
			}
			basis.insert(l.equation(parent, c))
		}
		if manualOrigins {
			l.keepContainerOrigins(basis, true)
		}
		// A deep anchor mixes an item's position with its containing
		// views. Keep other free container origins before applying
		// intrinsic sizes to leaf views.
		if l.covered != nil {
			l.keepContainerOrigins(basis, false)
		}
		// Prefer measured dimensions over preserving a previous origin.
		for i, ch := range l.children {
			for axis, n := range ch.size {
				if n > 0 {
					j := 4*i + axis + 2
					basis.insert(layoutRow{map[int]float64{j: 1}, n})
				}
			}
			copy(x[4*i:], ch.view.Frame[:])
		}
		for i := len(x) - 1; i >= 0; i-- {
			if b := basis[i]; b.coeff != nil {
				x[i] = -b.residual(x)
			}
		}
		changed := false
		for i, c := range l.rules {
			if c.relation != 0 && !active[i] && float64(c.relation)*l.equation(parent, c).residual(x) < -1e-7 {
				active[i] = true
				changed = true
			}
		}
		if !changed && !wrapped {
			// Leading and trailing anchors may have changed the wrapping width.
			wrapped = true
			changed = l.refreshBaselines(x)
			for i := range l.children {
				ch := &l.children[i]
				if ch.wraps && ch.view.Frame[2] != x[4*i+2] {
					ch.measuredWidth = x[4*i+2]
					h := ch.view.preferredHeight(ch.measuredWidth)
					if h != ch.size[1] {
						ch.size[1] = h
						changed = true
					}
				}
			}
			if changed {
				clear(active)
			}
		}
		if !changed {
			break
		}
	}
	l.applyFrames(x)
	if l.fittingAxis >= 0 && basis[n-1].coeff != nil {
		return x[n-1]
	}
	return 0
}

func (l *layoutCache) applyFrames(x []float64) {
	for i := range l.children {
		ch := &l.children[i]
		for j, n := range x[4*i : 4*i+4] {
			if math.IsNaN(n) || math.IsInf(n, 0) {
				continue
			}
			if j >= 2 {
				n = max(n, 0)
				ch.view.Bounds[j] = n
			}
			ch.view.Frame[j] = n
		}
		ch.frame = ch.view.Frame
	}
}
