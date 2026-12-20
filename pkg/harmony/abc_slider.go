package harmony

import (
	"math"
	"strconv"
	"strings"
)

const (
	arkSliderAction = "abc_slider_"
	sliderEnd       = 2
)

var arkSliderChangeModes = map[string]int{"Begin": 0, "Moving": 1, "End": sliderEnd, "Click": 3}

type sliderOptions struct {
	Min      float64 `json:"min"`
	Max      float64 `json:"max"`
	Step     float64 `json:"step"`
	Value    float64 `json:"value"`
	Label    string  `json:"label,omitempty"`
	Disabled bool    `json:"disabled,omitempty"`

	controlled bool
}

func (s *sliderOptions) normalize(value float64) float64 {
	ticks := math.Floor((s.Max-s.Min)/s.Step + 1e-9)
	nearest := math.Round((min(s.Max, max(s.Min, value)) - s.Min) / s.Step)
	value = s.Min + min(ticks, nearest)*s.Step
	// Avoid serializing artifacts such as 0.30000000000000004 for decimal steps.
	rounded, _ := strconv.ParseFloat(strconv.FormatFloat(value, 'g', 15, 64), 64)
	if math.Abs(rounded-value) <= s.Step*1e-9 {
		value = rounded
	}
	return min(s.Max, max(s.Min, value))
}

func (ctx *pandaExecCtx) sliderCall(method string, args []pandaVal) {
	if method == "create" {
		var props map[string]pandaVal
		if len(args) != 0 && args[0].kind == pvObj {
			props = args[0].props
		}
		number := func(name string, fallback float64) float64 {
			n, ok := props[name].asNumber()
			if ok && !math.IsNaN(n) && !math.IsInf(n, 0) && math.Abs(n) <= 1e12 {
				return n
			}
			return fallback
		}
		s := &sliderOptions{Min: number("min", 0), Max: number("max", 100)}
		if s.Min >= s.Max {
			s.Min, s.Max = 0, 100
		}
		s.Step = number("step", 1)
		span := s.Max - s.Min
		if s.Step < 0.01 || s.Step > span {
			s.Step = min(1, span)
		}
		s.Value = number("value", s.Min)
		_, s.controlled = props["value"].asNumber()
		ctx.nextAction++
		suffix := ctx.actionSuffix(ctx.nextAction)
		if ctx.rt != nil && !ctx.rt.managedRoutes && ctx.rt.activePage != nil {
			suffix = strconv.FormatUint(ctx.rt.activePage.id, 10) + "_" + suffix
		}
		action := arkSliderAction + suffix
		if !s.controlled {
			if previous, err := strconv.ParseFloat(ctx.controlValue(action, ""), 64); err == nil && !math.IsNaN(previous) && !math.IsInf(previous, 0) {
				s.Value = previous
			}
		}
		s.Value = s.normalize(s.Value)
		if ctx.sliders == nil {
			ctx.sliders = make(map[string]*sliderOptions)
		}
		ctx.sliders[action] = s
		ctx.appendLeaf(HarmonyNode{Type: "Slider", Action: action, Slider: s})
		return
	}
	node := ctx.lastCreated
	if node == nil || node.Slider == nil || len(args) == 0 {
		return
	}
	switch method {
	case "onChange":
		if args[0].kind == pvFunc && args[0].fn != nil {
			ctx.closures[node.Action] = args[0]
		}
	case "accessibilityText":
		node.Slider.Label = args[0].asString()
	case "enabled":
		node.Slider.Disabled = !args[0].truthy()
	}
}

func (rt *Runtime) dispatchSlider(action, raw string) {
	page := rt.activePage
	if page == nil || rt.renderMode != "abc" || len(raw) > 64 {
		return
	}
	options := page.sliders[action]
	if options == nil || options.Disabled {
		return
	}
	mode := sliderEnd
	if prefix, suffix, ok := strings.Cut(raw, ":"); ok {
		var err error
		mode, err = strconv.Atoi(prefix)
		if err != nil || mode < 0 || mode > 3 {
			return
		}
		raw = suffix
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	value = options.normalize(value)
	if value == options.Value {
		return
	}
	rt.actionDiagnostic, rt.Toast = "", ""
	rt.invalidateArkSnapshot()
	updated := *options
	updated.Value = value
	page.sliders[action] = &updated
	if !options.controlled {
		rt.writeArkControl(action, strconv.FormatFloat(value, 'g', -1, 64))
	}
	if closure := page.closures[action]; closure.fn != nil {
		fn := closure.fn
		c := &pandaExecCtx{env: closure.env, rt: rt, pf: fn.module, thisProps: closure.props, closures: page.closures}
		c.execPandaMethod(fn, 0, pandaFloat(value), arkInt(mode))
		rt.actionDiagnostic = c.unsupported
	}
}
