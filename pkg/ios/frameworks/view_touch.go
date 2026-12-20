package frameworks

import "github.com/felix021/wasmany/pkg/ios/objc"

const (
	viewPointInside = "pointInside:withEvent:"
	viewHitTest     = "hitTest:withEvent:"
)

var touchSelectors = [...]string{
	"touchesBegan:withEvent:", "touchesMoved:withEvent:",
	"touchesEnded:withEvent:", "touchesCancelled:withEvent:",
}

type activeViewTouch struct {
	view  uint64
	point [2]float64
	raw   bool
}

func (e *Env) snapshotTouchEvents(v *UIViewNode) bool {
	if v.Hidden || !v.UserInteraction || v.Alpha <= 0.01 {
		return false
	}
	rt := e.RT
	for _, ptr := range [...]uint64{v.Ptr, v.OwnerVC} {
		cls := rt.GetObjectClass(ptr)
		if cls == nil || cls.IsHost {
			continue
		}
		for _, sel := range touchSelectors {
			if rt.LookupMethod(cls, sel) != nil {
				return true
			}
		}
	}
	return false
}

func (e *Env) registerViewHitTesting() {
	rt := e.RT
	rt.AddMethod("UIView", viewPointInside, func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = boolInt(e.getView(self).pointInside(rt.CPU.GetD(0), rt.CPU.GetD(1)))
	})
	rt.AddMethod("UIView", viewHitTest, func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.hitView(e.getView(self), rt.CPU.GetD(0), rt.CPU.GetD(1), rt.CPU.X[2])
	})
}

func (v *UIViewNode) pointInside(x, y float64) bool {
	bounds := v.visualBounds()
	return x >= bounds[0] && y >= bounds[1] && x < bounds[0]+bounds[2] && y < bounds[1]+bounds[3]
}

func callViewPoint(rt *objc.Runtime, view uint64, selector string, x, y float64, event uint64) uint64 {
	v0, v1 := rt.CPU.V[0], rt.CPU.V[1]
	rt.CPU.SetD(0, x)
	rt.CPU.SetD(1, y)
	ret := rt.CallObjC(view, selector, event)
	rt.CPU.V[0], rt.CPU.V[1] = v0, v1
	return ret
}

func (e *Env) hitView(v *UIViewNode, x, y float64, event uint64) uint64 {
	if v == nil || v.Hidden || !v.UserInteraction || v.Alpha <= 0.01 {
		return 0
	}
	rt := e.RT
	cls := rt.GetObjectClass(v.Ptr)
	inside := v.pointInside(x, y)
	if cls != nil && !cls.IsHost && rt.LookupMethod(cls, viewPointInside) != rt.LookupMethod(rt.Classes["UIView"], viewPointInside) {
		inside = callViewPoint(rt, v.Ptr, viewPointInside, x, y, event) != 0
	}
	if !inside {
		return 0
	}
	for i := len(v.Subviews) - 1; i >= 0; i-- {
		child := e.getView(v.Subviews[i])
		if child == nil {
			continue
		}
		inv, ok := child.viewToParent().inverse()
		if !ok {
			continue
		}
		cx, cy := inv.point(x, y)
		if hit := e.hitTestView(child, cx, cy, event); hit != 0 {
			return hit
		}
	}
	return v.Ptr
}

func (e *Env) hitTestView(v *UIViewNode, x, y float64, event uint64) uint64 {
	rt := e.RT
	if cls := rt.GetObjectClass(v.Ptr); cls != nil && !cls.IsHost &&
		rt.LookupMethod(cls, viewHitTest) != rt.LookupMethod(rt.Classes["UIView"], viewHitTest) {
		return callViewPoint(rt, v.Ptr, viewHitTest, x, y, event)
	}
	return e.hitView(v, x, y, event)
}

func (e *Env) touchResponder(kind string, ptr uint64) uint64 {
	rt := e.RT
	for v := e.getView(ptr); v != nil; v = e.getView(v.Superview) {
		for _, candidate := range [...]uint64{v.Ptr, v.OwnerVC} {
			if candidate != 0 && rt.LookupMethod(rt.GetObjectClass(candidate), kind) != nil {
				return candidate
			}
		}
	}
	if e.RootVC != 0 && rt.LookupMethod(rt.GetObjectClass(e.RootVC), kind) != nil {
		return e.RootVC
	}
	return 0
}

// DispatchTouch delivers a logical window point and keeps the hit view for
// that pointer until it ends. Existing GPU input uses its raw surface pixels.
func (e *Env) DispatchTouch(action, pointerID int32, x, y float32) {
	var phase, index int
	switch action {
	case 0:
		phase, index = 0, 0
	case 2:
		phase, index = 1, 1
	case 1:
		phase, index = 3, 2
	case 3:
		phase, index = 4, 3
	default:
		return
	}
	sel := touchSelectors[index]
	point := [2]float64{float64(x), float64(y)}
	contact, exists := e.activeViewTouches[pointerID]
	previous := contact.point
	var event uint64
	if action == 0 || !exists {
		contact = activeViewTouch{point: point}
		previous = point
		rt := e.RT
		for _, view := range [...]uint64{e.ActiveMTKView, e.ActiveGLKView} {
			if view != 0 {
				if contact.view == 0 {
					contact.view, contact.raw = view, true
				}
				if rt.LookupMethod(rt.GetObjectClass(view), sel) != nil {
					contact.view = view
					break
				}
			}
		}
		if contact.view == 0 {
			if action != 0 {
				return
			}
			if window := e.getView(e.KeyWindow); window != nil {
				event = rt.AllocHostObj("UIEvent", uint64(0))
				contact.view = e.hitTestView(window, point[0], point[1], event)
				if contact.view == 0 {
					return
				}
			}
		}
	}
	if action == 1 || action == 3 {
		delete(e.activeViewTouches, pointerID)
	} else {
		if e.activeViewTouches == nil {
			e.activeViewTouches = make(map[int32]activeViewTouch)
		}
		contact.point = point
		e.activeViewTouches[pointerID] = contact
	}

	if target := e.touchResponder(sel, contact.view); target != 0 {
		rt := e.RT
		touch := rt.AllocHostObj("UITouch", &uiTouchData{
			point: point, previous: previous, view: contact.view,
			phase: int64(phase), timestamp: e.LastVSyncSec, raw: contact.raw,
		})
		set := rt.AllocHostObj("NSSet", &nsArrayData{Items: []uint64{touch}})
		if event == 0 {
			event = rt.AllocHostObj("UIEvent", set)
		} else {
			rt.GetHostObj(event).Data = set
		}
		rt.CallObjC(target, sel, set, event)
		if !contact.raw && e.OnUIUpdate != nil {
			e.OnUIUpdate()
		}
	}
}

type uiTouchData struct {
	point, previous [2]float64
	view            uint64
	phase           int64
	timestamp       float64
	raw             bool
}

func (e *Env) registerTouchObjects() {
	rt := e.RT
	rt.RegisterHostClass("UITouch", "NSObject")
	rt.RegisterHostClass("UIEvent", "NSObject")
	for _, sel := range []string{"locationInView:", "previousLocationInView:"} {
		rt.AddMethod("UITouch", sel, func(rt *objc.Runtime, self uint64, _ string) {
			var x, y float64
			if obj := rt.GetHostObj(self); obj != nil {
				if t, ok := obj.Data.(*uiTouchData); ok {
					p := t.point
					if sel == "previousLocationInView:" {
						p = t.previous
					}
					x, y = p[0], p[1]
					if !t.raw && rt.CPU.X[2] != 0 {
						if m, ok := e.viewConversion(0, rt.CPU.X[2]); ok {
							x, y = m.point(x, y)
						}
					}
				}
			}
			rt.CPU.SetD(0, x)
			rt.CPU.SetD(1, y)
		})
	}
	for _, name := range []string{"phase", "view", "window", "timestamp"} {
		rt.AddMethod("UITouch", name, func(rt *objc.Runtime, self uint64, _ string) {
			rt.CPU.X[0] = 0
			if obj := rt.GetHostObj(self); obj != nil {
				if t, ok := obj.Data.(*uiTouchData); ok {
					switch name {
					case "phase":
						rt.CPU.X[0] = uint64(t.phase)
					case "view":
						rt.CPU.X[0] = t.view
					case "window":
						rt.CPU.X[0] = e.KeyWindow
					case "timestamp":
						rt.CPU.SetD(0, t.timestamp)
					}
				}
			}
		})
	}
	rt.AddMethod("UITouch", "tapCount", func(rt *objc.Runtime, self uint64, _ string) { rt.CPU.X[0] = 1 })
	rt.AddMethod("UIEvent", "allTouches", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = 0
		if obj := rt.GetHostObj(self); obj != nil {
			if set, ok := obj.Data.(uint64); ok {
				rt.CPU.X[0] = set
			}
		}
	})
}
