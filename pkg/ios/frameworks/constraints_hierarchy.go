package frameworks

import (
	"cmp"
	"slices"
)

func (e *Env) layoutDepth(v, root *UIViewNode) int {
	var depth int
	for ; v != nil && v != root; v = e.getView(v.Superview) {
		depth++
	}
	return depth
}

func (e *Env) commonLayoutAncestor(a, b *UIViewNode) *UIViewNode {
	// Immediate parents and siblings cover the normal per-container case.
	switch {
	case a.Superview == b.Ptr:
		return b
	case b.Superview == a.Ptr:
		return a
	case a.Superview == b.Superview:
		return e.getView(a.Superview)
	}
	da, db := e.layoutDepth(a, nil), e.layoutDepth(b, nil)
	for ; da > db; da-- {
		a = e.getView(a.Superview)
	}
	for ; db > da; db-- {
		b = e.getView(b.Superview)
	}
	for a != b {
		a, b = e.getView(a.Superview), e.getView(b.Superview)
	}
	return a
}

func removeConstraintOwner(c *layoutConstraint) {
	if c.crossesHierarchy {
		c.owner.crossConstraints--
		c.crossesHierarchy = false
	}
	c.owner = nil
}

func (e *Env) inLayoutSubtree(view, root uint64) bool {
	for v := e.getView(view); v != nil; v = e.getView(v.Superview) {
		if v.Ptr == root {
			return true
		}
	}
	return false
}

func (e *Env) buildLayoutCache(root *UIViewNode) *layoutCache {
	cache := &layoutCache{}
	owners := []*UIViewNode{root}
	if root.crossConstraints > 0 {
		cache.covered = map[uint64]bool{root.Ptr: true}
	}
	add := func(c *layoutConstraint) {
		cache.rules = append(cache.rules, c)
		e.captureBaseline(cache, c.first)
		e.captureBaseline(cache, c.second)
		for _, id := range []uint64{c.first.view, c.second.view} {
			for v := e.getView(id); v != nil && v != root; v = e.getView(v.Superview) {
				if _, known := cache.index[v.Ptr]; known {
					break
				}
				if cache.index == nil {
					cache.index = make(map[uint64]int)
				}
				input := layoutInput{
					view: v, parent: -1,
					hasIntrinsic: e.layoutContentClass(v) != "" || v.contentLayout.override,
					content:      [2]float64{noIntrinsicMetric, noIntrinsicMetric},
				}
				cache.index[v.Ptr] = 4 * len(cache.children)
				if cache.covered != nil {
					input.depth = e.layoutDepth(v, root)
					p := v.Superview
					if p != 0 && !cache.covered[p] {
						cache.covered[p] = true
						owners = append(owners, e.getView(p))
					}
				}
				cache.children = append(cache.children, input)
				if cache.covered == nil {
					break
				}
			}
		}
	}
	// Include local equations only for containers along participating paths.
	// Other subtrees keep their own caches and layout passes.
	for i := 0; i < len(owners); i++ {
		owner := owners[i]
		for _, c := range owner.constraints {
			if c.first.view != owner.Ptr || (c.second.view != 0 && c.second.view != owner.Ptr) {
				add(c)
			}
		}
		for _, id := range owner.Subviews {
			for _, c := range e.getView(id).constraints {
				if c.first.view == id && (c.second.view == 0 || c.second.view == id) {
					add(c)
				}
			}
		}
	}
	slices.SortStableFunc(cache.rules, func(a, b *layoutConstraint) int {
		return cmp.Compare(b.priority, a.priority)
	})
	if cache.covered != nil {
		// With a free position, move the deepest view before shifting an
		// otherwise unconstrained containing view.
		slices.SortStableFunc(cache.children, func(a, b layoutInput) int {
			return cmp.Compare(b.depth, a.depth)
		})
		for i, ch := range cache.children {
			cache.index[ch.view.Ptr] = 4 * i
		}
		for i := range cache.children {
			ch := &cache.children[i]
			if parent, ok := cache.index[ch.view.Superview]; ok {
				ch.parent = parent / 4
			}
		}
	}
	return cache
}

// layoutRequestRoot handles layoutIfNeeded on a view participating in
// equations an ancestor owns. Ordinary per-container requests stay local.
func (e *Env) layoutRequestRoot(v *UIViewNode) *UIViewNode {
	root := v
	for p := e.getView(v.Superview); p != nil; p = e.getView(p.Superview) {
		if p.crossConstraints > 0 {
			root = p
		}
	}
	return root
}
