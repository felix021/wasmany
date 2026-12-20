package frameworks

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

const (
	contentHuggingDefault     = float32(250)
	contentCompressionDefault = float32(750)
	noIntrinsicMetric         = -1.0
)

type viewLayoutContent struct {
	hugging, compression [2]float32
	customSize           [2]float64
	class                string
	checked, override    bool
	measured             bool
	baselineChecked      bool
	baselineOverrides    uint8
}

func (v *UIViewNode) hugging(axis int) float32 {
	if priority := v.contentLayout.hugging[axis]; priority != 0 {
		return priority
	}
	return contentHuggingDefault
}

func (v *UIViewNode) compression(axis int) float32 {
	if priority := v.contentLayout.compression[axis]; priority != 0 {
		return priority
	}
	return contentCompressionDefault
}

func (e *Env) registerLayoutContent() {
	rt := e.RT
	for _, selector := range []string{
		"contentHuggingPriorityForAxis:", "contentCompressionResistancePriorityForAxis:",
		"setContentHuggingPriority:forAxis:", "setContentCompressionResistancePriority:forAxis:",
	} {
		rt.AddMethod("UIView", selector, func(rt *objc.Runtime, self uint64, selector string) {
			v := e.getView(self)
			axis := rt.CPU.X[2]
			if axis > 1 {
				return
			}
			compression := strings.Contains(selector, "Compression")
			if !strings.HasPrefix(selector, "set") {
				if compression {
					rt.CPU.SetS(0, v.compression(int(axis)))
				} else {
					rt.CPU.SetS(0, v.hugging(int(axis)))
				}
				return
			}
			priority := rt.CPU.GetS(0)
			if !(priority > 0 && priority <= 1000) {
				return
			}
			field := &v.contentLayout.hugging[axis]
			if compression {
				field = &v.contentLayout.compression[axis]
			}
			if *field != priority {
				*field = priority
				e.invalidateConstraintValues(v)
			}
		})
	}
	rt.AddMethod("UIView", "intrinsicContentSize", func(rt *objc.Runtime, self uint64, _ string) {
		size := e.defaultLayoutContentSize(e.getView(self), 0)
		rt.CPU.SetD(0, size[0])
		rt.CPU.SetD(1, size[1])
	})
	rt.AddMethod("UIView", "invalidateIntrinsicContentSize", func(rt *objc.Runtime, self uint64, _ string) {
		e.invalidateLayoutContent(e.getView(self))
	})
}

func (e *Env) invalidateLayoutContent(v *UIViewNode) {
	v.contentLayout.measured = false
	e.invalidateConstraintValues(v)
}

func (e *Env) layoutContentClass(v *UIViewNode) string {
	state := &v.contentLayout
	if !state.checked {
		state.checked = true
		rt := e.RT
		cls := rt.GetObjectClass(v.Ptr)
		base := rt.LookupMethod(rt.Classes["UIView"], "intrinsicContentSize")
		state.override = cls != nil && rt.LookupMethod(cls, "intrinsicContentSize") != base
		for cur := cls; cur != nil; cur = cur.Super {
			switch cur.Name {
			case "UILabel", "UITextField", "UIButton":
				state.class = cur.Name
				return state.class
			}
		}
	}
	return state.class
}

func (v *UIViewNode) layoutFontSize() float64 {
	if v.Font != nil && v.Font.Size > 0 {
		return v.Font.Size
	}
	return 17
}

func (e *Env) defaultLayoutContentSize(v *UIViewNode, width float64) [2]float64 {
	if e.layoutContentClass(v) == "" {
		return [2]float64{noIntrinsicMetric, noIntrinsicMetric}
	}
	font := v.layoutFontSize()
	text := v.Text
	if text == "" && v.contentLayout.class == "UITextField" {
		text = v.Placeholder
	}
	if text == "" && v.contentLayout.class == "UILabel" {
		return [2]float64{}
	}
	height := font * 1.25
	if v.contentLayout.class == "UILabel" && v.NumLines != 1 {
		height = v.wrappedTextHeight(height, width)
	}
	return [2]float64{font * 0.6 * float64(utf8.RuneCountInString(text)), height}
}

func (e *Env) layoutContentSize(v *UIViewNode, width float64) [2]float64 {
	state := &v.contentLayout
	if !state.checked {
		e.layoutContentClass(v)
	}
	if state.class == "" && !state.override {
		return [2]float64{noIntrinsicMetric, noIntrinsicMetric}
	}
	if !state.override {
		return e.defaultLayoutContentSize(v, width)
	}
	if !state.measured {
		state.measured = true
		state.customSize = [2]float64{noIntrinsicMetric, noIntrinsicMetric}
		size := e.RT.CallCGSize(v.Ptr, "intrinsicContentSize")
		for i, dim := range size {
			if dim >= 0 && !math.IsInf(dim, 1) {
				state.customSize[i] = dim
			}
		}
	}
	return state.customSize
}

func (e *Env) activeLayoutContent(v *UIViewNode, width float64) [2]float64 {
	size := e.layoutContentSize(v, width)
	if (size[0] >= 0 || size[1] >= 0) && !v.disableMask && !v.contentLayout.override {
		// Preserve frame-based sizing for views that translate their masks.
		for axis := range size {
			if v.preferred[axis] > 0 && v.contentLayout.hugging[axis] == 0 && v.contentLayout.compression[axis] == 0 {
				size[axis] = noIntrinsicMetric
			}
		}
	}
	return size
}
