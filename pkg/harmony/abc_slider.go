package harmony

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	arkSliderAction = "abc_slider_"
	sliderBegin     = 0
	sliderMoving    = 1
	sliderEnd       = 2
	sliderClick     = 3
)

var (
	arkSliderChangeModes = map[string]int{"Begin": sliderBegin, "Moving": sliderMoving, "End": sliderEnd, "Click": sliderClick}
	arkAxisValues        = map[string]int{"Vertical": 0, "Horizontal": 1}
	arkSliderStyles      = map[string]int{"OutSet": 0, "InSet": 1, "NONE": 2}
	arkNamedColors       = map[string]string{
		"White": "#ffffff", "Black": "#000000", "Blue": "#007dff", "Red": "#ff0000",
		"Green": "#00ff00", "Gray": "#808080", "Grey": "#808080", "Orange": "#ffa500",
		"Yellow": "#ffff00", "Pink": "#ffc0cb", "Transparent": "transparent",
	}
)

type sliderOptions struct {
	Min            float64 `json:"min"`
	Max            float64 `json:"max"`
	Step           float64 `json:"step"`
	Value          float64 `json:"value"`
	Label          string  `json:"label,omitempty"`
	Disabled       bool    `json:"disabled,omitempty"`
	Vertical       bool    `json:"vertical,omitempty"`
	Reverse        bool    `json:"reverse,omitempty"`
	Style          string  `json:"style,omitempty"`
	BlockColor     string  `json:"blockColor,omitempty"`
	TrackColor     string  `json:"trackColor,omitempty"`
	SelectedColor  string  `json:"selectedColor,omitempty"`
	ShowSteps      bool    `json:"showSteps,omitempty"`
	ShowTips       bool    `json:"showTips,omitempty"`
	TipText        string  `json:"tipText,omitempty"`
	TrackThickness float64 `json:"trackThickness,omitempty"`

	controlled bool
	dragging   bool
}

func parseArkColorValue(v pandaVal) string {
	switch v.kind {
	case pvStr:
		s := strings.TrimSpace(v.s)
		if len(s) > 0 && len(s) <= 64 {
			return s
		}
	case pvInt, pvFloat:
		n, ok := v.asNumber()
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			return ""
		}
		u := uint32(int64(n))
		if n > 0xFFFFFF || u > 0xFFFFFF {
			a := (u >> 24) & 0xFF
			r := (u >> 16) & 0xFF
			g := (u >> 8) & 0xFF
			b := u & 0xFF
			if a == 0xFF {
				return fmt.Sprintf("#%02x%02x%02x", r, g, b)
			}
			return fmt.Sprintf("rgba(%d,%d,%d,%.3f)", r, g, b, float64(a)/255.0)
		}
		return fmt.Sprintf("#%06x", u&0xFFFFFF)
	}
	return ""
}

func parseArkLengthPx(v pandaVal) float64 {
	if n, ok := v.asNumber(); ok && !math.IsNaN(n) && !math.IsInf(n, 0) {
		if n > 0 && n <= 256 {
			return n
		}
		return 0
	}
	if v.kind == pvStr {
		s := strings.TrimSpace(strings.ToLower(v.s))
		for _, unit := range []string{"vp", "px", "fp", "lpx"} {
			s = strings.TrimSuffix(s, unit)
		}
		if n, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil && n > 0 && n <= 256 {
			return n
		}
	}
	return 0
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
		if dirVal, ok := props["direction"]; ok {
			if dirNum, isNum := dirVal.asNumber(); isNum && int(dirNum) == 0 {
				s.Vertical = true
			} else if dirVal.kind == pvStr && strings.EqualFold(dirVal.s, "vertical") {
				s.Vertical = true
			}
		}
		if revVal, ok := props["reverse"]; ok {
			s.Reverse = revVal.truthy()
		}
		if styleVal, ok := props["style"]; ok {
			if styleNum, isNum := styleVal.asNumber(); isNum {
				switch int(styleNum) {
				case 1:
					s.Style = "inset"
				case 2:
					s.Style = "none"
				}
			} else if styleVal.kind == pvStr {
				switch strings.ToLower(styleVal.s) {
				case "inset":
					s.Style = "inset"
				case "none":
					s.Style = "none"
				}
			}
		}
		ctx.nextAction++
		suffix := ctx.actionSuffix(ctx.nextAction)
		if ctx.rt != nil && !ctx.rt.managedRoutes && ctx.rt.activePage != nil {
			suffix = strconv.FormatUint(ctx.rt.activePage.id, 10) + "_" + suffix
		}
		action := arkSliderAction + suffix
		if ctx.rt != nil && ctx.rt.activePage != nil {
			if prev := ctx.rt.activePage.sliders[action]; prev != nil {
				s.dragging = prev.dragging
			}
		}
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
	case "blockColor":
		if c := parseArkColorValue(args[0]); c != "" {
			node.Slider.BlockColor = c
		}
	case "trackColor":
		if c := parseArkColorValue(args[0]); c != "" {
			node.Slider.TrackColor = c
		}
	case "selectedColor":
		if c := parseArkColorValue(args[0]); c != "" {
			node.Slider.SelectedColor = c
		}
	case "showSteps":
		node.Slider.ShowSteps = args[0].truthy()
	case "showTips":
		node.Slider.ShowTips = args[0].truthy()
		if len(args) > 1 && args[1].kind != pvUndef && args[1].kind != pvNull {
			node.Slider.TipText = args[1].asString()
		}
	case "trackThickness":
		if px := parseArkLengthPx(args[0]); px > 0 {
			node.Slider.TrackThickness = px
		}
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
		if err != nil || mode < sliderBegin || mode > sliderClick {
			return
		}
		raw = suffix
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	value = options.normalize(value)
	switch mode {
	case sliderBegin:
		if options.dragging && value == options.Value {
			return
		}
	case sliderMoving:
		if value == options.Value {
			return
		}
	case sliderEnd:
		// An End completing an active Begin/Moving gesture delivers even when
		// the thumb rests on the same step as the last Moving preview.
		if !options.dragging && value == options.Value {
			return
		}
	case sliderClick:
		if value == options.Value {
			return
		}
	}
	rt.actionDiagnostic, rt.Toast = "", ""
	rt.invalidateArkSnapshot()
	updated := *options
	updated.Value = value
	updated.dragging = mode == sliderBegin || mode == sliderMoving
	page.sliders[action] = &updated
	if !options.controlled {
		rt.writeArkControl(action, strconv.FormatFloat(value, 'g', -1, 64))
	}
	if closure := page.closures[action]; closure.fn != nil {
		fn := closure.fn
		c := &pandaExecCtx{env: closure.env, rt: rt, pf: fn.module, thisProps: closure.props, closures: page.closures, trackViewWrites: true}
		c.execPandaMethod(fn, 0, pandaFloat(value), arkInt(mode))
		rt.actionDiagnostic = c.unsupported
	}
}
