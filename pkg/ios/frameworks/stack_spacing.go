package frameworks

import (
	"math"
	"slices"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

const (
	stackSpacingDefault = float64(math.MaxFloat32)
	stackSpacingSystem  = float64(0x1p-126) // C FLT_MIN, the smallest positive normal float.
	stackSystemGap      = 8.0
)

func (e *Env) registerStackSpacing() {
	rt := e.RT
	rt.AddMethod("UIStackView", "setSpacing:", func(rt *objc.Runtime, self uint64, _ string) {
		spacing := rt.CPU.GetD(0)
		if math.IsNaN(spacing) || math.IsInf(spacing, 0) {
			return
		}
		if spacing == stackSpacingDefault {
			spacing = 0
		}
		e.getView(self).stackData().spacing = spacing
	})
	rt.AddMethod("UIStackView", "spacing", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.SetD(0, e.getView(self).stackData().spacing)
	})
	rt.AddMethod("UIStackView", "setCustomSpacing:afterView:", func(rt *objc.Runtime, self uint64, _ string) {
		st := e.getView(self).stackData()
		child, spacing := rt.CPU.X[2], rt.CPU.GetD(0)
		if !slices.Contains(st.arranged, child) || math.IsNaN(spacing) || math.IsInf(spacing, 0) {
			return
		}
		if spacing == stackSpacingDefault {
			delete(st.customSpacing, child)
		} else {
			if st.customSpacing == nil {
				st.customSpacing = make(map[uint64]float64)
			}
			st.customSpacing[child] = spacing
		}
	})
	rt.AddMethod("UIStackView", "customSpacingAfterView:", func(rt *objc.Runtime, self uint64, _ string) {
		if spacing, ok := e.getView(self).stackData().customSpacing[rt.CPU.X[2]]; ok {
			rt.CPU.SetD(0, spacing)
		} else {
			rt.CPU.SetD(0, stackSpacingDefault)
		}
	})
	rt.AddMethod("UIStackView", "isBaselineRelativeArrangement", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = 0
		if e.getView(self).stackData().baselineRelative {
			rt.CPU.X[0] = 1
		}
	})
	rt.AddMethod("UIStackView", "setBaselineRelativeArrangement:", func(rt *objc.Runtime, self uint64, _ string) {
		e.getView(self).stackData().baselineRelative = rt.CPU.X[2] != 0
	})
}

func (s *stackLayout) spacingAfter(child uint64) float64 {
	if value, ok := s.customSpacing[child]; ok {
		return value
	}
	return s.spacing
}

func stackEdgeGap(spacing float64) float64 {
	switch spacing {
	case stackSpacingSystem:
		// The guest has no platform system-spacing engine. Use the common
		// 8-point edge spacing while keeping numeric spacings exact.
		return stackSystemGap
	case stackSpacingDefault:
		return 0
	default:
		return spacing
	}
}

func (e *Env) hasVerticalStackBaselines(s *stackLayout) bool {
	if !s.baselineRelative || s.axis&1 == 0 {
		return false
	}
	if s.spacing != stackSpacingSystem {
		return true
	}
	if len(s.customSpacing) == 0 {
		return false
	}
	pending := false
	for _, ptr := range s.arranged {
		if e.getView(ptr).Hidden {
			continue
		}
		if pending {
			return true
		}
		pending = s.spacingAfter(ptr) != stackSpacingSystem
	}
	return false
}

func (e *Env) stackNeedsDescendantBaselines(s *stackLayout) bool {
	return s.baselineAttribute() != 0 || e.hasVerticalStackBaselines(s)
}
