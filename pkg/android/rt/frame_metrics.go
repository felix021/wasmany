package rt

import (
	"slices"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	frameMetricsClass  = "Landroid/view/FrameMetrics;"
	frameListenerClass = "Landroid/view/Window$OnFrameMetricsAvailableListener;"
	frameDeliveryClass = "Landroid/view/WasmAnyFrameDelivery;"
	metricsWindowClass = "Landroid/view/Window;"
)

type frameMetrics [14]int64
type frameObserver struct {
	listener, handler *vm.Object
	pending           bool
	missed            int32
}
type windowFrames struct {
	observers         []*frameObserver
	seen, laidOut     bool
	layout, animation time.Duration
	drawStart         time.Time
}
type frameDelivery struct {
	observer *frameObserver
	window   *vm.Object
	metrics  frameMetrics
}

func (e *Env) beginWindowFrame() *windowFrames {
	if e.TopAct == nil {
		return nil
	}
	w := e.TopAct.GetField("_window").Ref
	if w == nil {
		return nil
	}
	state, _ := w.Data.(*windowFrames)
	if state == nil || len(state.observers) == 0 {
		return nil
	}
	return state
}

func (e *Env) registerFrameMetrics() {
	v := e.VM
	v.RegisterHostClass(frameMetricsClass, "Ljava/lang/Object;")
	v.RegisterHostClass(frameListenerClass, "Ljava/lang/Object;")
	v.RegisterHostClass(frameDeliveryClass, "Ljava/lang/Object;", "Ljava/lang/Runnable;")
	v.RegisterNative(frameMetricsClass, "<init>", "("+frameMetricsClass+")V", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "null metrics")
		}
		self.Data = a[0].Ref.Data
		return vm.NullVal(), nil
	})
	v.RegisterNative(frameMetricsClass, "getMetric", "(I)J", func(v *vm.VM, self *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		i := a[0].Int()
		if m, ok := self.Data.(frameMetrics); ok && i >= 0 && int(i) < len(m) {
			return vm.LongVal(m[i]), nil
		}
		return vm.LongVal(-1), nil
	})
	v.RegisterNative(metricsWindowClass, "addOnFrameMetricsAvailableListener", "("+frameListenerClass+"Landroid/os/Handler;)V", func(v *vm.VM, w *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if a[0].Ref == nil || a[1].Ref == nil {
			return vm.NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "missing frame listener or handler")
		}
		state, _ := w.Data.(*windowFrames)
		if state == nil {
			state = &windowFrames{}
			w.Data = state
		}
		state.observers = append(state.observers, &frameObserver{listener: a[0].Ref, handler: a[1].Ref})
		return vm.NullVal(), nil
	})
	v.RegisterNative(metricsWindowClass, "removeOnFrameMetricsAvailableListener", "("+frameListenerClass+")V", func(v *vm.VM, w *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		if state, ok := w.Data.(*windowFrames); ok {
			state.observers = slices.DeleteFunc(state.observers, func(o *frameObserver) bool {
				if o.listener != a[0].Ref {
					return false
				}
				o.listener, o.handler = nil, nil
				return true
			})
			if len(state.observers) == 0 {
				state.laidOut = false
				state.layout = 0
			}
		}
		return vm.NullVal(), nil
	})
	v.RegisterNative(frameDeliveryClass, "run", "()V", func(v *vm.VM, self *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		d, ok := self.Data.(*frameDelivery)
		if !ok {
			return vm.NullVal(), nil
		}
		self.Data = nil
		o := d.observer
		o.pending = false
		if o.listener == nil {
			return vm.NullVal(), nil
		}
		missed := o.missed
		o.missed = 0
		metrics := v.NewObjectWithData(frameMetricsClass, d.metrics)
		return v.CallVirtual(o.listener, "onFrameMetricsAvailable", "("+metricsWindowClass+frameMetricsClass+"I)V", vm.RefVal(d.window), vm.RefVal(metrics), vm.IntVal(missed))
	})
}

// Retain at most one outstanding delivery per handler registration. Metrics
// cover guest work only. Unobservable compositor stages have value -1.
func (e *Env) finishWindowFrame(f *windowFrames, start time.Time, draw bool) bool {
	if f != e.beginWindowFrame() || (!draw && !f.laidOut) {
		return false
	}
	w := e.TopAct.GetField("_window").Ref
	now := time.Now()
	m := frameMetrics{-1, -1, int64(f.animation), int64(f.layout), int64(now.Sub(f.drawStart)), -1, -1, -1, int64(now.Sub(start)), 0, start.UnixNano(), start.UnixNano(), -1, frameBudget}
	m[8] = max(m[8], m[2]+m[3]+m[4])
	if !f.seen {
		m[9] = 1
		f.seen = true
	}
	f.layout, f.laidOut = 0, false
	// A guest Handler override can unregister a listener during post.
	for _, o := range slices.Clone(f.observers) {
		if o.handler == nil {
			continue
		}
		if o.pending {
			o.missed++
			continue
		}
		o.pending = true
		task := e.VM.NewObjectWithData(frameDeliveryClass, &frameDelivery{o, w, m})
		if posted, ex := e.VM.CallVirtual(o.handler, "post", "(Ljava/lang/Runnable;)Z", vm.RefVal(task)); ex != nil || !posted.Bool() {
			o.pending = false
			o.missed++
		}
	}
	return true
}
