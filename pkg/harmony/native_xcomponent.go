package harmony

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

var nativeXComponentCalls = map[string]bool{
	"OH_NativeXComponent_GetXComponentId":       true,
	"OH_NativeXComponent_GetXComponentSize":     true,
	"OH_NativeXComponent_RegisterCallback":      true,
	"OH_NativeXComponent_GetTouchEvent":         true,
	"OH_NativeXComponent_GetTouchPointToolType": true,
}

const (
	xcomponentCreated = iota
	xcomponentChanged
	xcomponentDestroyed
	xcomponentTouch

	xcomponentDown         = 0
	xcomponentUp           = 1
	xcomponentMove         = 2
	xcomponentCancel       = 3
	xcomponentBadParameter = 0xfffffffe
	xcomponentFailed       = 0xffffffff
	xcomponentTouchSize    = 624 // AArch64 OH_NativeXComponent_TouchEvent.
)

type xcomponentLayout struct {
	width, height int
	load          pandaVal
}

type nativeXComponent struct {
	name, library string
	module        *nativeModule
	handle        uint64
	width, height int
	callbacks     [4]uint64
	exports       pandaVal
	created       bool
	touch         *xcomponentTouchEvent
	pressed       *xcomponentTouchEvent
}

type xcomponentTouchEvent struct {
	id                               int32
	kind                             uint32
	x, y, screenX, screenY, pressure float32
	device, timestamp                int64
	tool                             uint32
}

func (ctx *pandaExecCtx) finishXComponents() {
	for _, surface := range ctx.xcomponentOrder {
		layout := ctx.xcomponentLayouts[surface.id]
		component := surface.component
		if layout.width > 0 && layout.height > 0 && layout.width > windowMaxBytes/4/layout.height {
			ctx.unsupported = "XComponent surface size exceeds software window limit"
			return
		}
		resized := component.width != layout.width || component.height != layout.height
		component.width, component.height = layout.width, layout.height
		if component.module == nil {
			if !ctx.bindXComponent(surface) {
				return
			}
		} else if resized && surface.producer != nil {
			surface.producer.config.width, surface.producer.config.height = layout.width, layout.height
			surface.callXComponent(ctx, xcomponentChanged)
		}
		if ctx.unsupported != "" {
			return
		}
		if !surface.loaded && layout.load.fn != nil {
			surface.loaded = true
			tracking := ctx.trackViewWrites
			ctx.trackViewWrites = true
			ctx.invoke(layout.load, 0, component.exports)
			ctx.trackViewWrites = tracking
			if ctx.unsupported != "" {
				return
			}
		}
	}
}

func (ctx *pandaExecCtx) bindXComponent(surface *arkNativeSurface) bool {
	component := surface.component
	m := ctx.loadNative("lib" + component.library + ".so")
	if m == nil {
		return false
	}
	handle := m.window.newHandle()
	component.module, component.handle = m, handle
	if m.xcomponents == nil {
		m.xcomponents = make(map[uint64]*arkNativeSurface)
	}
	m.xcomponents[handle] = surface
	rollback := func() {
		delete(m.xcomponents, handle)
		component.module = nil
		component.handle = 0
		component.callbacks = [4]uint64{}
		component.exports = pandaVal{}
	}
	props := map[string]pandaVal{
		"__NATIVE_XCOMPONENT_OBJ__": {kind: pvNativeXComponent, s: m.name, i: int64(handle)},
	}
	exports, err := m.initialize(ctx, pandaVal{kind: pvObj, props: props})
	if err != nil {
		rollback()
		if !m.initialized && len(m.xcomponents) == 0 {
			m.failure = err
			m.releaseFailedStart()
		}
		ctx.unsupported = fmt.Sprintf("XComponent %s module %s: %v", component.name, m.name, err)
		return false
	}
	component.exports = exports
	win := surface.producer
	if win == nil {
		var out [8]byte
		if status := m.createWindow(surface.id, out[:]); status != 0 {
			rollback()
			ctx.unsupported = fmt.Sprintf("XComponent %s native window: %d", component.name, status)
			return false
		}
		win = surface.producer
	} else if win.module != m {
		rollback()
		ctx.unsupported = "XComponent surface already has a producer"
		return false
	} else {
		win.refs++
	}
	win.componentOwned = true
	win.config.width, win.config.height = component.width, component.height
	component.created = true
	surface.callXComponent(ctx, xcomponentCreated)
	return ctx.unsupported == ""
}

func (surface *arkNativeSurface) callXComponent(ctx *pandaExecCtx, event int) {
	component, win := surface.component, surface.producer
	if !component.created || win == nil || component.callbacks[event] == 0 {
		return
	}
	if ctx.nativeSteps >= maxNativeSteps {
		ctx.unsupported = "native execution limit"
		return
	}
	m := component.module
	defer m.enterCall(ctx, 0)()
	if _, err := m.callGuest(component.callbacks[event], component.handle, win.handle); err != nil {
		ctx.unsupported = fmt.Sprintf("XComponent %s callback: %v", component.name, err)
	}
}

func (surface *arkNativeSurface) closeXComponent(ctx *pandaExecCtx) {
	component := surface.component
	if component.module == nil {
		return
	}
	surface.cancelXComponentTouch(ctx)
	surface.callXComponent(ctx, xcomponentDestroyed)
	delete(component.module.xcomponents, component.handle)
	component.created = false
	component.exports = pandaVal{}
}

func (m *nativeModule) xcomponentNativeCall(name string, c *arm64.CPU) {
	x := &c.X
	surface := m.xcomponents[x[0]]
	x[0] = xcomponentBadParameter
	if surface == nil {
		return
	}
	component := surface.component
	le := binary.LittleEndian
	switch name {
	case "OH_NativeXComponent_GetXComponentId":
		length, ok := c.Mem.WritableSlice(x[2], 8)
		required := uint64(len(component.name) + 1)
		if !ok || le.Uint64(length) < required {
			return
		}
		out, ok := c.Mem.WritableSlice(x[1], required)
		if !ok {
			return
		}
		copy(out, component.name)
		out[required-1] = 0
		le.PutUint64(length, required-1)
	case "OH_NativeXComponent_RegisterCallback":
		table, ok := c.Mem.Slice(x[1], 32)
		if !ok {
			return
		}
		var callbacks [4]uint64
		for i := range callbacks {
			pc := le.Uint64(table[i*8:])
			if pc != 0 && !m.image.callable(pc) {
				return
			}
			callbacks[i] = pc
		}
		component.callbacks = callbacks
	case "OH_NativeXComponent_GetXComponentSize":
		w, wok := c.Mem.WritableSlice(x[2], 8)
		h, hok := c.Mem.WritableSlice(x[3], 8)
		if surface.producer == nil || x[1] != surface.producer.handle || !wok || !hok {
			return
		}
		le.PutUint64(w, uint64(component.width))
		le.PutUint64(h, uint64(component.height))
	case "OH_NativeXComponent_GetTouchEvent":
		out, ok := c.Mem.WritableSlice(x[2], xcomponentTouchSize)
		if surface.producer == nil || x[1] != surface.producer.handle || !ok {
			return
		}
		if component.touch == nil {
			x[0] = xcomponentFailed
			return
		}
		component.touch.encode(out)
	case "OH_NativeXComponent_GetTouchPointToolType":
		out, ok := c.Mem.WritableSlice(x[2], 4)
		if !ok || uint32(x[1]) != 0 {
			return
		}
		if component.touch == nil {
			x[0] = xcomponentFailed
			return
		}
		le.PutUint32(out, component.touch.tool)
	}
	x[0] = 0
}

func (event *xcomponentTouchEvent) encode(out []byte) {
	clear(out)
	le := binary.LittleEndian
	point := out[56:]
	for _, data := range [][]byte{out, point} {
		le.PutUint32(data, uint32(event.id))
		le.PutUint32(data[4:], math.Float32bits(event.screenX))
		le.PutUint32(data[8:], math.Float32bits(event.screenY))
		le.PutUint32(data[12:], math.Float32bits(event.x))
		le.PutUint32(data[16:], math.Float32bits(event.y))
		le.PutUint32(data[20:], event.kind)
		le.PutUint32(data[32:], math.Float32bits(event.pressure))
	}
	le.PutUint64(out[40:], uint64(event.device))
	le.PutUint64(out[48:], uint64(event.timestamp))
	le.PutUint64(point[40:], uint64(event.timestamp))
	if event.kind == xcomponentDown || event.kind == xcomponentMove {
		point[48] = 1
	}
	le.PutUint32(out[616:], 1)
}

func (surface *arkNativeSurface) fireXComponentTouch(ctx *pandaExecCtx, event xcomponentTouchEvent) {
	component := surface.component
	component.touch = &event
	if event.kind == xcomponentDown || event.kind == xcomponentMove {
		component.pressed = &event
	} else {
		component.pressed = nil
	}
	surface.callXComponent(ctx, xcomponentTouch)
	component.touch = nil
}

func (surface *arkNativeSurface) cancelXComponentTouch(ctx *pandaExecCtx) {
	if component := surface.component; component != nil && component.pressed != nil {
		event := *component.pressed
		event.kind = xcomponentCancel
		surface.fireXComponentTouch(ctx, event)
	}
}

func (rt *Runtime) cancelXComponentTouches(page *arkPage) {
	ctx := &pandaExecCtx{rt: rt, trackViewWrites: true}
	for _, surface := range page.nativeSurfaces {
		surface.cancelXComponentTouch(ctx)
	}
	if ctx.viewDirty {
		rt.invalidateArkSnapshot()
	}
	if ctx.unsupported != "" {
		rt.actionDiagnostic = ctx.unsupported
	}
}

func (rt *Runtime) dispatchXComponentTouch(action, value string) {
	page := rt.activePage
	if page == nil {
		return
	}
	id, phase, ok := strings.Cut(strings.TrimPrefix(action, "abc_xcomponent:"), ":")
	if !ok {
		return
	}
	n, err := strconv.ParseUint(id, 10, 64)
	surface := page.nativeSurfaces[n]
	if err != nil || surface == nil || surface.component == nil || surface.component.callbacks[xcomponentTouch] == 0 {
		return
	}
	ctx := &pandaExecCtx{rt: rt, trackViewWrites: true}
	switch phase {
	case "tap":
		event, ok := readXComponentTouch(value)
		if !ok || surface.component.pressed != nil {
			return
		}
		surface.fireXComponentTouch(ctx, event)
		if ctx.unsupported == "" {
			event.kind = xcomponentUp
			surface.fireXComponentTouch(ctx, event)
		} else {
			surface.component.pressed = nil
		}
	case "cancel":
		surface.cancelXComponentTouch(ctx)
	case "down", "move", "up":
		event, ok := readXComponentTouch(value)
		pressed := surface.component.pressed
		if !ok || phase == "down" && pressed != nil || phase != "down" && (pressed == nil || event.id != pressed.id) {
			return
		}
		if phase == "move" {
			event.kind = xcomponentMove
		} else if phase == "up" {
			event.kind = xcomponentUp
		}
		surface.fireXComponentTouch(ctx, event)
	default:
		return
	}
	if ctx.viewDirty || rt.actionDiagnostic != ctx.unsupported {
		rt.actionDiagnostic = ctx.unsupported
		rt.invalidateArkSnapshot()
	}
}

func readXComponentTouch(value string) (xcomponentTouchEvent, bool) {
	var input gestureWireEvent
	if len(value) > 8192 || json.Unmarshal([]byte(value), &input) != nil || len(input.FingerList) != 1 {
		return xcomponentTouchEvent{}, false
	}
	p := input.FingerList[0]
	if p.ID < 0 || int64(p.ID) > math.MaxInt32 || input.Timestamp < 0 || input.Timestamp >= math.MaxInt64 ||
		math.Abs(p.LocalX) > math.MaxInt32 || math.Abs(p.LocalY) > math.MaxInt32 ||
		math.Abs(p.GlobalX) > math.MaxInt32 || math.Abs(p.GlobalY) > math.MaxInt32 ||
		input.Pressure < 0 || input.Pressure > 1 {
		return xcomponentTouchEvent{}, false
	}
	return xcomponentTouchEvent{id: int32(p.ID), x: float32(p.LocalX), y: float32(p.LocalY),
		screenX: float32(p.GlobalX), screenY: float32(p.GlobalY), pressure: float32(input.Pressure),
		device: int64(input.DeviceID), timestamp: int64(input.Timestamp), tool: uint32(input.SourceTool)}, true
}
