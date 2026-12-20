package rt

import (
	"math"
	"slices"

	"github.com/felix021/wasmany/pkg/gpu"
)

const (
	pathWinding = iota
	pathEvenOdd
	pathInverseWinding
	pathInverseEvenOdd
)

const (
	pathDifference = iota
	pathIntersect
	pathUnion
	pathXor
	pathReverseDifference
)

// Bound the pairwise intersections and winding tests, including for paths
// provided by guest code. These limits apply to one boolean operation.
const (
	pathOpMaxVerbs       = 4096
	pathOpMaxFlatEdges   = 640
	pathOpMaxCuts        = 2048
	pathOpMaxPieces      = 768
	pathOpCurveTolerance = 0.125
)

type pathFloatPoint struct{ x, y float64 }

func (p pathFloatPoint) midpoint(q pathFloatPoint) pathFloatPoint {
	return pathFloatPoint{(p.x + q.x) / 2, (p.y + q.y) / 2}
}

type pathFloatEdge struct {
	a, b  pathFloatPoint
	input int
}

// The distance is to the segment rather than its supporting line. This also
// subdivides collinear curves that double back past either endpoint.
func pathControlDistance(p, a, b pathFloatPoint) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	qx, qy := p.x-a.x, p.y-a.y
	span := dx*dx + dy*dy
	if span > 0 {
		t := max(0, min(1, (qx*dx+qy*dy)/span))
		qx -= t * dx
		qy -= t * dy
	}
	return qx*qx + qy*qy
}

func appendFlatPath(edges []pathFloatEdge, p *pathData, input int) ([]pathFloatEdge, bool) {
	if p == nil || len(p.Verbs) > pathOpMaxVerbs {
		return nil, false
	}
	const tolerance = pathOpCurveTolerance * pathOpCurveTolerance
	var first, previous pathFloatPoint
	haveContour := false
	line := func(a, b pathFloatPoint) bool {
		if a != b {
			if len(edges) >= pathOpMaxFlatEdges {
				return false
			}
			edges = append(edges, pathFloatEdge{a, b, input})
		}
		return true
	}
	var curve func(a, b, c, d pathFloatPoint, cubic bool, depth int) bool
	curve = func(a, b, c, d pathFloatPoint, cubic bool, depth int) bool {
		if cubic {
			if max(pathControlDistance(b, a, d), pathControlDistance(c, a, d)) <= tolerance {
				return line(a, d)
			}
		} else if pathControlDistance(b, a, c) <= tolerance {
			return line(a, c)
		}
		if depth == 16 {
			return false
		}
		ab, bc := a.midpoint(b), b.midpoint(c)
		abc := ab.midpoint(bc)
		if !cubic {
			return curve(a, ab, abc, pathFloatPoint{}, false, depth+1) &&
				curve(abc, bc, c, pathFloatPoint{}, false, depth+1)
		}
		cd := c.midpoint(d)
		bcd := bc.midpoint(cd)
		middle := abc.midpoint(bcd)
		return curve(a, ab, abc, middle, true, depth+1) && curve(middle, bcd, cd, d, true, depth+1)
	}
	for _, verb := range p.Verbs {
		if verb.Op > 4 {
			return nil, false
		}
		var points [3]pathFloatPoint
		for i := 0; i < pathCoordCount(verb.Op); i += 2 {
			x, y := float64(verb.Args[i]), float64(verb.Args[i+1])
			if math.IsNaN(x) || math.IsNaN(y) || math.IsInf(x, 0) || math.IsInf(y, 0) {
				return nil, false
			}
			points[i/2] = pathFloatPoint{x, y}
		}
		switch verb.Op {
		case 0:
			if haveContour && !line(previous, first) {
				return nil, false
			}
			first, previous, haveContour = points[0], points[0], true
		case 1:
			if !line(previous, points[0]) {
				return nil, false
			}
			previous, haveContour = points[0], true
		case 2:
			if !curve(previous, points[0], points[1], pathFloatPoint{}, false, 0) {
				return nil, false
			}
			previous, haveContour = points[1], true
		case 3:
			if !curve(previous, points[0], points[1], points[2], true, 0) {
				return nil, false
			}
			previous, haveContour = points[2], true
		case 4:
			if haveContour && !line(previous, first) {
				return nil, false
			}
			previous = first
		}
	}
	if haveContour && !line(previous, first) {
		return nil, false
	}
	return edges, true
}

// Translate and quantize to a local integer grid. The span uses 24 bits so
// orientation products fit exactly in int64 and midpoint tests in float64.
type pathVertex struct{ x, y int64 }

func (p pathVertex) sub(q pathVertex) pathVertex { return pathVertex{p.x - q.x, p.y - q.y} }
func (p pathVertex) cross(q pathVertex) int64    { return p.x*q.y - p.y*q.x }
func (p pathVertex) dot(q pathVertex) int64      { return p.x*q.x + p.y*q.y }
func (p pathVertex) before(q pathVertex) bool    { return p.x < q.x || p.x == q.x && p.y < q.y }

type pathSegment struct{ a, b pathVertex }

type pathSplitEdge struct {
	pathSegment
	input int
	cuts  []pathVertex
}

func pathOnSegment(a, b, p pathVertex) bool {
	return p.x >= min(a.x, b.x) && p.x <= max(a.x, b.x) &&
		p.y >= min(a.y, b.y) && p.y <= max(a.y, b.y) && b.sub(a).cross(p.sub(a)) == 0
}

func splitPathSegments(a, b *pathSplitEdge) int {
	if min(a.a.x, a.b.x) > max(b.a.x, b.b.x) || min(b.a.x, b.b.x) > max(a.a.x, a.b.x) ||
		min(a.a.y, a.b.y) > max(b.a.y, b.b.y) || min(b.a.y, b.b.y) > max(a.a.y, a.b.y) {
		return 0
	}
	ad, bd := a.b.sub(a.a), b.b.sub(b.a)
	delta := b.a.sub(a.a)
	denom := ad.cross(bd)
	add := func(e *pathSplitEdge, p pathVertex) int {
		if p == e.a || p == e.b {
			return 0
		}
		e.cuts = append(e.cuts, p)
		return 1
	}
	if denom == 0 {
		if delta.cross(ad) != 0 {
			return 0
		}
		added := 0
		for _, point := range [...]pathVertex{b.a, b.b} {
			if pathOnSegment(a.a, a.b, point) {
				added += add(a, point)
			}
		}
		for _, point := range [...]pathVertex{a.a, a.b} {
			if pathOnSegment(b.a, b.b, point) {
				added += add(b, point)
			}
		}
		return added
	}
	at, bt := delta.cross(bd), delta.cross(ad)
	if denom < 0 {
		denom, at, bt = -denom, -at, -bt
	}
	if at < 0 || at > denom || bt < 0 || bt > denom {
		return 0
	}
	var point pathVertex
	switch {
	case at == 0:
		point = a.a
	case at == denom:
		point = a.b
	case bt == 0:
		point = b.a
	case bt == denom:
		point = b.b
	default:
		fraction := float64(at) / float64(denom)
		point = pathVertex{
			int64(math.Round(float64(a.a.x) + fraction*float64(ad.x))),
			int64(math.Round(float64(a.a.y) + fraction*float64(ad.y))),
		}
	}
	return add(a, point) + add(b, point)
}

type pathBoundaryPiece struct {
	pathSegment
	winding [2]int
}

func pathPieces(edges []pathSplitEdge) ([]pathBoundaryPiece, bool) {
	cuts := 0
	for i := range edges {
		for j := i + 1; j < len(edges); j++ {
			cuts += splitPathSegments(&edges[i], &edges[j])
			if cuts > pathOpMaxCuts {
				return nil, false
			}
		}
	}
	merged := make(map[pathSegment][2]int, len(edges))
	for _, e := range edges {
		if len(e.cuts) > 1 {
			d := e.b.sub(e.a)
			slices.SortFunc(e.cuts, func(a, b pathVertex) int {
				diff := a.sub(b).dot(d)
				switch {
				case diff < 0:
					return -1
				case diff > 0:
					return 1
				}
				return 0
			})
		}
		previous := e.a
		for i := 0; i <= len(e.cuts); i++ {
			end := e.b
			if i < len(e.cuts) {
				end = e.cuts[i]
			}
			if previous == end {
				continue
			}
			a, b, sign := previous, end, 1
			if b.before(a) {
				a, b, sign = b, a, -1
			}
			edge := pathSegment{a, b}
			weights := merged[edge]
			weights[e.input] += sign
			merged[edge] = weights
			previous = end
		}
	}
	pieces := make([]pathBoundaryPiece, 0, min(len(merged), pathOpMaxPieces))
	for e, w := range merged {
		if w != [2]int{} {
			if len(pieces) == pathOpMaxPieces {
				return nil, false
			}
			pieces = append(pieces, pathBoundaryPiece{e, w})
		}
	}
	return pieces, true
}

// Cast a ray from the midpoint toward +X (or +Y for horizontal pieces).
// The ray starts just to one side of the target. Its winding on the other
// side differs by exactly the target's grouped edge weights.
func pathSides(target pathBoundaryPiece, pieces []pathBoundaryPiece) (left, right [2]int, ok bool) {
	verticalRay := target.a.y == target.b.y
	mx, my := target.a.x+target.b.x, target.a.y+target.b.y // Twice the midpoint.
	if verticalRay {
		mx, my = my, mx
	}
	var positive [2]int
	for _, p := range pieces {
		if p.pathSegment == target.pathSegment {
			continue
		}
		ax, ay, bx, by := p.a.x, p.a.y, p.b.x, p.b.y
		if verticalRay {
			ax, ay, bx, by = ay, ax, by, bx
		}
		if my < 2*min(ay, by) || my >= 2*max(ay, by) {
			continue
		}
		cross := (bx-ax)*(my-2*ay) - (mx-2*ax)*(by-ay)
		if cross == 0 {
			// A separate piece crosses the midpoint after snapping. There
			// is no reliable side classification on this grid.
			return left, right, false
		}
		sign := 1
		if by < ay {
			cross, sign = -cross, -1
		}
		if cross > 0 {
			positive[0] += sign * p.winding[0]
			positive[1] += sign * p.winding[1]
		}
	}
	negative := positive
	if !verticalRay && target.a.y > target.b.y {
		negative[0] -= target.winding[0]
		negative[1] -= target.winding[1]
		return positive, negative, true
	}
	negative[0] += target.winding[0]
	negative[1] += target.winding[1]
	if verticalRay {
		return positive, negative, true
	}
	return negative, positive, true
}

func pathOpInside(op int, fillA, fillB uint8, winding [2]int) bool {
	a, b := winding[0] != 0, winding[1] != 0
	if fillA == pathEvenOdd {
		a = winding[0]&1 != 0
	}
	if fillB == pathEvenOdd {
		b = winding[1]&1 != 0
	}
	switch op {
	case pathDifference:
		return a && !b
	case pathIntersect:
		return a && b
	case pathUnion:
		return a || b
	case pathXor:
		return a != b
	case pathReverseDifference:
		return b && !a
	}
	return false
}

func pathOutline(edges []pathSegment, origin pathFloatPoint, unit float64) ([]gpu.PathVerb, bool) {
	outgoing := make(map[pathVertex]int, len(edges))
	links := make([]int, len(edges))
	for i := len(edges) - 1; i >= 0; i-- {
		from := edges[i].a
		links[i] = outgoing[from]
		outgoing[from] = i + 1
	}
	used := make([]bool, len(edges))
	result := make([]gpu.PathVerb, 0, len(edges)+4)
	appendPoint := func(op uint8, p pathVertex) {
		result = append(result, gpu.PathVerb{Op: op, Args: [6]float32{
			float32(origin.x + float64(p.x)*unit), float32(origin.y + float64(p.y)*unit),
		}})
	}
	for i, start := range edges {
		if used[i] {
			continue
		}
		appendPoint(0, start.a)
		for next := i; ; {
			if used[next] {
				if next != i {
					return nil, false
				}
				result = append(result, gpu.PathVerb{Op: 4})
				break
			}
			edge := edges[next]
			used[next] = true
			candidate := outgoing[edge.b]
			if candidate == 0 {
				return nil, false
			}
			next = candidate - 1
			if links[next] != 0 {
				// At shared vertices use the next clockwise edge from
				// the reverse incoming direction to follow the same face.
				reverse := edge.a.sub(edge.b)
				best := 2 * math.Pi
				for ; candidate != 0; candidate = links[candidate-1] {
					index := candidate - 1
					d := edges[index].b.sub(edge.b)
					a := math.Atan2(float64(d.cross(reverse)), float64(d.dot(reverse)))
					if a < 0 {
						a += 2 * math.Pi
					}
					if a < best {
						next, best = index, a
					}
				}
			}
			if next != i {
				appendPoint(1, edge.b)
			}
		}
	}
	return result, true
}

func booleanPath(a, b *pathData, op int) ([]gpu.PathVerb, bool) {
	if a == nil || b == nil || a.fillType > pathEvenOdd || b.fillType > pathEvenOdd ||
		op < pathDifference || op > pathReverseDifference {
		return nil, false
	}
	flat, ok := appendFlatPath(nil, a, 0)
	if !ok {
		return nil, false
	}
	flat, ok = appendFlatPath(flat, b, 1)
	if !ok || len(flat) == 0 {
		return nil, ok
	}
	low, high := flat[0].a, flat[0].a
	for _, e := range flat {
		low.x, low.y = min(low.x, e.a.x, e.b.x), min(low.y, e.a.y, e.b.y)
		high.x, high.y = max(high.x, e.a.x, e.b.x), max(high.y, e.a.y, e.b.y)
	}
	unit := max(high.x-low.x, high.y-low.y) / (1 << 24)
	snap := func(p pathFloatPoint) pathVertex {
		return pathVertex{int64(math.Round((p.x - low.x) / unit)), int64(math.Round((p.y - low.y) / unit))}
	}
	edges := make([]pathSplitEdge, len(flat))
	for i, e := range flat {
		start, end := snap(e.a), snap(e.b)
		if start == end {
			return nil, false
		}
		edges[i] = pathSplitEdge{pathSegment: pathSegment{start, end}, input: e.input}
	}
	pieces, ok := pathPieces(edges)
	if !ok {
		return nil, false
	}
	outline := make([]pathSegment, 0, len(pieces))
	for _, p := range pieces {
		left, right, ok := pathSides(p, pieces)
		if !ok {
			return nil, false
		}
		inLeft := pathOpInside(op, a.fillType, b.fillType, left)
		inRight := pathOpInside(op, a.fillType, b.fillType, right)
		if inLeft && !inRight {
			outline = append(outline, p.pathSegment)
		} else if inRight && !inLeft {
			outline = append(outline, pathSegment{p.b, p.a})
		}
	}
	// Make the serialized path deterministic even when several contours are present.
	slices.SortFunc(outline, func(a, b pathSegment) int {
		if a.a.before(b.a) || a.a == b.a && a.b.before(b.b) {
			return -1
		}
		if a == b {
			return 0
		}
		return 1
	})
	return pathOutline(outline, low, unit)
}
