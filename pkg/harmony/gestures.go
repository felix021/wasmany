package harmony

import (
	"encoding/json"
	"math"
	"strings"
)

const maxGestureFingers = 10

// A gesture modifies the current view and keeps the owner of the next attribute.
func (ctx *pandaExecCtx) bindGesture(event string, args []pandaVal) {
	n := ctx.lastCreated
	if n == nil || len(args) == 0 || args[0].kind != pvFunc || args[0].fn == nil {
		ctx.unsupported = "invalid ArkUI gesture callback: " + event
		return
	}
	if n.Gestures == nil {
		n.Gestures = make(map[string]string)
	}
	ctx.gestureID++
	var suffix string
	item := ctx.repeatItem
	if ctx.rt != nil && ctx.rt.activePage != nil && ctx.callSite.method != nil &&
		(item == nil && ctx.enclosingWindow() == nil || item != nil && item.stable) {
		key := arkRenderKey{site: ctx.callSite, branch: ctx.branchScope + "/gesture:" + event, owner: ctx.viewOwner}
		if item != nil {
			key.item = item.path()
		}
		suffix = ctx.retainArkAction(ctx.rt.activePage, key)
	} else {
		suffix = ctx.actionSuffix(ctx.gestureID)
	}
	action := "abc_gesture_" + suffix + "_" + event
	if previous := n.Gestures[event]; previous != "" {
		delete(ctx.closures, previous)
	}
	n.Gestures[event] = action
	ctx.closures[action] = args[0]
}

func (ctx *pandaExecCtx) gesture(comp, method string, args []pandaVal) {
	if method == "create" {
		if ctx.lastCreated == nil {
			ctx.unsupported = "invalid ArkUI gesture target: " + comp
			return
		}
		var options pandaVal
		if len(args) > 0 {
			options = args[0]
		}
		switch comp {
		case "TapGesture":
			ctx.lastCreated.Tap = tapConfig(options)
		case "LongPressGesture":
			ctx.lastCreated.LongPress = longPressConfig(options)
		case "PanGesture":
			ctx.lastCreated.Pan = panConfig(options)
		}
		return
	}
	var event string
	switch comp {
	case "TapGesture":
		if method == "onAction" {
			event = "tap"
		}
	case "LongPressGesture":
		switch method {
		case "onAction":
			event = "longPress"
		case "onActionEnd":
			event = "longPressEnd"
		case "onActionCancel":
			event = "longPressCancel"
		}
	case "PanGesture":
		switch method {
		case "onActionStart":
			event = "start"
		case "onActionUpdate":
			event = "update"
		case "onActionEnd":
			event = "end"
		case "onActionCancel":
			event = "cancel"
		}
	}
	if event != "" {
		ctx.bindGesture(event, args)
	}
}

type gestureFinger struct {
	ID                 int
	LocalX, LocalY     float64
	GlobalX, GlobalY   float64
	DisplayX, DisplayY float64
}

type gestureWireEvent struct {
	OffsetX, OffsetY, VelocityX, VelocityY, X, Y, Timestamp float64
	WindowX, WindowY, DisplayX, DisplayY, Velocity          *float64
	Source, SourceTool, DeviceID                            int
	Pressure                                                float64
	Repeat                                                  bool
	FingerList                                              []gestureFinger
}

func optionalGestureNumber(value *float64, fallback float64) float64 {
	if value != nil {
		return *value
	}
	return fallback
}

func gestureArgument(value string) (pandaVal, bool) {
	var event gestureWireEvent
	if len(value) > 8192 || !strings.HasPrefix(strings.TrimSpace(value), "{") ||
		json.Unmarshal([]byte(value), &event) != nil || len(event.FingerList) > maxGestureFingers {
		return pandaVal{}, false
	}
	windowX, windowY := optionalGestureNumber(event.WindowX, event.X), optionalGestureNumber(event.WindowY, event.Y)
	fingers := emptyArray()
	for i, finger := range event.FingerList {
		fingers.storeIndex(i, pandaVal{kind: pvObj, props: map[string]pandaVal{
			"id": arkInt(finger.ID), "localX": pandaFloat(finger.LocalX), "localY": pandaFloat(finger.LocalY),
			"globalX": pandaFloat(finger.GlobalX), "globalY": pandaFloat(finger.GlobalY),
			"displayX": pandaFloat(finger.DisplayX), "displayY": pandaFloat(finger.DisplayY),
			"windowX": pandaFloat(finger.GlobalX), "windowY": pandaFloat(finger.GlobalY),
		}})
	}
	return pandaVal{kind: pvObj, props: map[string]pandaVal{
		"offsetX": pandaFloat(event.OffsetX), "offsetY": pandaFloat(event.OffsetY),
		"velocityX": pandaFloat(event.VelocityX), "velocityY": pandaFloat(event.VelocityY),
		"velocity": pandaFloat(optionalGestureNumber(event.Velocity, math.Hypot(event.VelocityX, event.VelocityY))),
		"x":        pandaFloat(event.X), "y": pandaFloat(event.Y), "timestamp": pandaFloat(event.Timestamp),
		"localX": pandaFloat(event.X), "localY": pandaFloat(event.Y),
		"globalX": pandaFloat(windowX), "globalY": pandaFloat(windowY),
		"windowX": pandaFloat(windowX), "windowY": pandaFloat(windowY),
		"displayX": pandaFloat(optionalGestureNumber(event.DisplayX, windowX)),
		"displayY": pandaFloat(optionalGestureNumber(event.DisplayY, windowY)),
		"source":   arkInt(event.Source), "sourceTool": arkInt(event.SourceTool), "deviceId": arkInt(event.DeviceID),
		"pressure": pandaFloat(event.Pressure), "repeat": pandaBool(event.Repeat),
		"fingerList": fingers, "fingerInfos": fingers,
	}}, true
}

func (rt *Runtime) dispatchGesture(action, value string) {
	if rt.activePage == nil || rt.backgrounded {
		return
	}
	closure := rt.activePage.closures[action]
	if closure.fn == nil {
		return
	}
	cancel := strings.HasSuffix(action, "_cancel") || strings.HasSuffix(action, "_longPressCancel")
	var args []pandaVal
	if !cancel || closure.fn.NumArgs > 3 && (rt.APITarget == 0 || rt.APITarget >= 18) && value != "" {
		event, ok := gestureArgument(value)
		if !ok {
			return
		}
		args = []pandaVal{event}
	} else if value != "" {
		// Even parameterless cancellation rejects malformed messages.
		if _, ok := gestureArgument(value); !ok {
			return
		}
	}
	rt.invalidateArkSnapshot()
	rt.Toast = ""
	ctx := &pandaExecCtx{env: closure.env, rt: rt, pf: closure.fn.module, thisProps: closure.props, closures: rt.activePage.closures}
	ctx.execPandaMethod(closure.fn, 0, args...)
	rt.actionDiagnostic = ctx.unsupported
}

var gestureSourceTypes = map[string]int64{"Unknown": 0, "Mouse": 1, "TouchScreen": 2, "KEY": 4, "JOYSTICK": 5}
var gestureSourceTools = map[string]int64{"Unknown": 0, "FINGER": 1, "Finger": 1, "PEN": 2, "Pen": 2, "MOUSE": 7, "TOUCHPAD": 9, "JOYSTICK": 10}

var panDirections = map[string]int64{"None": 0, "Left": 1, "Right": 2, "Horizontal": 3, "Up": 4, "Down": 8, "Vertical": 12, "All": 15}

type tapOptions struct {
	Count             int     `json:"count"`
	Fingers           int     `json:"fingers"`
	DistanceThreshold float64 `json:"distanceThreshold,omitempty"`
}

type longPressOptions struct {
	Duration int  `json:"duration"`
	Fingers  int  `json:"fingers"`
	Repeat   bool `json:"repeat"`
}

type panOptions struct {
	Direction int64   `json:"direction"`
	Distance  float64 `json:"distance"`
	Fingers   int     `json:"fingers"`
}

func gesturePositiveInt(v pandaVal, fallback, limit int) int {
	if n, ok := arkNumber(v, limit); ok && n > 0 {
		return n
	}
	return fallback
}

func gestureDistance(v pandaVal, fallback float64, allowZero bool) float64 {
	if v.kind != pvInt && v.kind != pvFloat {
		return fallback
	}
	if n, ok := v.asNumber(); ok && (n > 0 || allowZero && n == 0) && n <= math.MaxInt32 {
		return n
	}
	return fallback
}

func tapConfig(v pandaVal) *tapOptions {
	return &tapOptions{
		Count:             gesturePositiveInt(v.props["count"], 1, math.MaxInt32),
		Fingers:           gesturePositiveInt(v.props["fingers"], 1, maxGestureFingers),
		DistanceThreshold: gestureDistance(v.props["distanceThreshold"], 0, false),
	}
}

func longPressConfig(v pandaVal) *longPressOptions {
	repeat := v.props["repeat"]
	return &longPressOptions{
		Duration: gesturePositiveInt(v.props["duration"], 500, math.MaxInt32),
		Fingers:  gesturePositiveInt(v.props["fingers"], 1, maxGestureFingers),
		Repeat:   repeat.kind == pvBool && repeat.truthy(),
	}
}

func panConfig(v pandaVal) *panOptions {
	opt := &panOptions{
		Direction: 15, Distance: gestureDistance(v.props["distance"], 5, true),
		Fingers: gesturePositiveInt(v.props["fingers"], 1, maxGestureFingers),
	}
	if d, ok := arkNumber(v.props["direction"], 15); ok {
		opt.Direction = int64(d)
	}
	return opt
}
