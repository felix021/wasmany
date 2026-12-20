package frameworks

import (
	"cmp"
	"maps"
	"math"
	"slices"
)

const layoutTolerance = 1e-7

type prioritizedLayoutRow struct {
	row      layoutRow
	priority float32
	relation int
}

type priorityLayoutSolver struct {
	basis, working layoutBasis
	values, trial  []float64
	bounds         []prioritizedLayoutRow
}

func (row layoutRow) clone() layoutRow {
	return layoutRow{coeff: maps.Clone(row.coeff), rhs: row.rhs}
}

func (basis layoutBasis) backSubstitute(values []float64) {
	for i := len(values) - 1; i >= 0; i-- {
		if b := basis[i]; b.coeff != nil {
			values[i] = -b.residual(values)
		}
	}
}

func (s *priorityLayoutSolver) apply(rule prioritizedLayoutRow) {
	if rule.relation == 0 && len(s.bounds) == 0 {
		s.basis.insert(rule.row)
		s.basis.backSubstitute(s.values)
		return
	}

	residual := rule.row.residual(s.values)
	if rule.relation == 0 && math.Abs(residual) > layoutTolerance ||
		rule.relation != 0 && float64(rule.relation)*residual < -layoutTolerance {
		s.moveToward(rule.row)
	}
	// Retain the best attained value when a stronger constraint prevents
	// reaching the requested target. A satisfied inequality remains a bound.
	residual = rule.row.residual(s.values)
	if rule.relation == 0 {
		rule.row.rhs += residual
		s.basis.insert(rule.row)
	} else {
		if float64(rule.relation)*residual < -layoutTolerance {
			rule.row.rhs += residual
		}
		s.bounds = append(s.bounds, rule)
	}
}

func (s *priorityLayoutSolver) moveToward(row layoutRow) {
	copy(s.working, s.basis)
	for range min(len(s.bounds)+1, 32) {
		pivot := s.working.insert(row.clone())
		if pivot < 0 {
			return
		}
		copy(s.trial, s.values)
		s.working.backSubstitute(s.trial)

		// Move only as far as the first already-satisfied bound allows.
		// Temporarily pivot on that boundary to find a feasible direction.
		first, fraction := -1, 1.0
		for i, bound := range s.bounds {
			end := float64(bound.relation) * bound.row.residual(s.trial)
			if end >= -layoutTolerance {
				continue
			}
			start := max(0, float64(bound.relation)*bound.row.residual(s.values))
			if t := start / (start - end); t < fraction {
				first, fraction = i, t
			}
		}
		if first < 0 {
			copy(s.values, s.trial)
			return
		}
		for i := range s.values {
			s.values[i] += fraction * (s.trial[i] - s.values[i])
		}
		s.working[pivot] = layoutRow{}
		if s.working.insert(s.bounds[first].row.clone()) < 0 {
			return
		}
	}
}

// Mark dimensions determined by the required equalities. Such dimensions
// cannot be changed by content priorities, so no soft rows are needed.
func (basis layoutBasis) markLayoutConstants(fixed []bool) {
	for i := len(basis) - 1; i >= 0; i-- {
		b := basis[i]
		fixed[i] = b.coeff != nil
		for pivot, coefficient := range b.coeff {
			if math.Abs(coefficient) > 1e-9 && !fixed[pivot] {
				fixed[i] = false
				break
			}
		}
	}
}

func (l *layoutCache) solvePriorities(e *Env, parent uint64) float64 {
	n := len(l.children) * 4
	if l.fittingAxis >= 0 {
		n++
	}
	solver := priorityLayoutSolver{
		basis: make(layoutBasis, n), working: make(layoutBasis, n),
		values: make([]float64, n), trial: make([]float64, n),
	}
	rules := make([]prioritizedLayoutRow, 0, 2*len(l.children))
	fixed := make([]bool, n)
	for pass := range 2 {
		clear(solver.basis)
		clear(solver.values)
		solver.bounds = solver.bounds[:0]
		rules = rules[:0]

		for _, c := range l.rules {
			r := l.equation(parent, c)
			if c.priority >= 1000 && c.relation == 0 {
				solver.basis.insert(r)
			} else {
				rules = append(rules, prioritizedLayoutRow{r, c.priority, c.relation})
			}
		}
		if l.covered != nil {
			l.keepContainerOrigins(solver.basis, true)
			l.keepContainerOrigins(solver.basis, false)
		}
		solver.basis.markLayoutConstants(fixed)
		for i, child := range l.children {
			copy(solver.values[4*i:], child.view.Frame[:])
			for axis, size := range child.size {
				if content := child.content[axis]; content >= 0 {
					size = content
					variable := 4*i + axis + 2
					if !fixed[variable] {
						rules = append(rules,
							prioritizedLayoutRow{layoutRow{map[int]float64{variable: 1}, 0}, 1000, 1},
							prioritizedLayoutRow{layoutRow{map[int]float64{variable: 1}, content}, child.view.compression(axis), 1},
							prioritizedLayoutRow{layoutRow{map[int]float64{variable: 1}, content}, child.view.hugging(axis), -1})
					}
				}
				if size > 0 {
					solver.values[4*i+axis+2] = size
				}
			}
		}
		solver.basis.backSubstitute(solver.values)
		slices.SortStableFunc(rules, func(a, b prioritizedLayoutRow) int {
			return cmp.Compare(b.priority, a.priority)
		})
		for _, rule := range rules {
			solver.apply(rule)
		}
		if pass == 1 {
			break
		}
		wrapped := l.refreshBaselines(solver.values)
		for i := range l.children {
			ch := &l.children[i]
			width := solver.values[4*i+2]
			if !ch.wraps || width == ch.view.Frame[2] {
				continue
			}
			ch.measuredWidth = width
			if !fixed[4*i+3] {
				content := e.activeLayoutContent(ch.view, width)
				h := ch.view.preferredHeight(width)
				if content != ch.content || h != ch.size[1] {
					ch.content, ch.size[1] = content, h
					wrapped = true
				}
			}
		}
		if !wrapped {
			break
		}
	}
	l.applyFrames(solver.values)
	if l.fittingAxis >= 0 {
		return solver.values[n-1]
	}
	return 0
}
