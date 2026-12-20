package rt

import (
	"slices"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

const (
	choreographerClass = "Landroid/view/Choreographer;"
	frameDataClass     = "Landroid/view/Choreographer$FrameData;"
	timelineClass      = "Landroid/view/Choreographer$FrameTimeline;"
	frameBudget        = int64(time.Second / 60)
)

type frameRequest struct {
	target *vm.Object
	due    time.Time
	vsync  bool
}

// All registrations go through one queue. Only wake the host when the
// earliest deadline changes. A negative delay disarms the browser timer.
func (e *Env) scheduleJavaFrame() {
	if e.OnJavaFrame == nil {
		if len(e.frameRequests) > 0 && e.OnNeedVSync != nil {
			e.OnNeedVSync()
		}
		return
	}
	if len(e.frameRequests) == 0 {
		e.OnJavaFrame(-1)
		return
	}
	delay := time.Until(e.frameRequests[0].due)
	ms := max(0, delay.Milliseconds())
	if delay%time.Millisecond > 0 {
		ms++
	}
	e.OnJavaFrame(ms)
}

func (e *Env) registerFrameCallbacks() {
	v := e.VM
	for _, kind := range []string{"FrameCallback", "VsyncCallback"} {
		desc := "Landroid/view/Choreographer$" + kind + ";"
		v.RegisterHostClass(desc, "Ljava/lang/Object;")
		for _, suffix := range []string{"", "Delayed"} {
			args := desc
			if suffix != "" {
				if kind == "VsyncCallback" {
					continue
				}
				args += "J"
			}
			v.RegisterNative(choreographerClass, "post"+kind+suffix, "("+args+")V", func(v *vm.VM, _ *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
				if a[0].Ref == nil {
					return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "null callback")
				}
				req := frameRequest{target: a[0].Ref, vsync: kind == "VsyncCallback"}
				if len(a) > 1 && a[1].Long() > 0 {
					ms := min(a[1].Long(), int64((1<<63-1)/time.Millisecond))
					req.due = time.Now().Add(time.Duration(ms) * time.Millisecond)
				}
				index := len(e.frameRequests)
				for index > 0 && req.due.Before(e.frameRequests[index-1].due) {
					index--
				}
				e.frameRequests = slices.Insert(e.frameRequests, index, req)
				if index == 0 {
					e.scheduleJavaFrame()
				}
				return vm.NullVal(), nil
			})
		}
		v.RegisterNative(choreographerClass, "remove"+kind, "("+desc+")V", func(v *vm.VM, _ *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
			if a[0].Ref == nil {
				return vm.NullVal(), v.NewThrowable("Ljava/lang/IllegalArgumentException;", "null callback")
			}
			match := func(r frameRequest) bool { return r.target == a[0].Ref && r.vsync == (kind == "VsyncCallback") }
			if len(e.frameRequests) > 0 {
				first := match(e.frameRequests[0])
				e.frameRequests = slices.DeleteFunc(e.frameRequests, match)
				if first {
					e.scheduleJavaFrame()
				}
			}
			return vm.NullVal(), nil
		})
	}
	v.RegisterHostClass(frameDataClass, "Ljava/lang/Object;")
	v.RegisterHostClass(timelineClass, "Ljava/lang/Object;")
	v.RegisterNative(frameDataClass, "getFrameTimeNanos", "()J", func(_ *vm.VM, o *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) { return o.GetField("_time"), nil })
	v.RegisterNative(frameDataClass, "getPreferredFrameTimeline", "()"+timelineClass, func(_ *vm.VM, o *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) { return o.GetField("_timeline"), nil })
	v.RegisterNative(frameDataClass, "getFrameTimelines", "()["+timelineClass, func(v *vm.VM, o *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) {
		values := v.NewArray("["+timelineClass, 1)
		values.Refs()[0] = o.GetField("_timeline").Ref
		return vm.RefVal(values), nil
	})
	for name, key := range map[string]string{"getVsyncId": "_id", "getDeadlineNanos": "_deadline", "getExpectedPresentationTimeNanos": "_deadline"} {
		v.RegisterNative(timelineClass, name, "()J", func(_ *vm.VM, o *vm.Object, _ []vm.Val) (vm.Val, *vm.Object) { return o.GetField(key), nil })
	}
	e.registerFrameMetrics()
}

func (e *Env) runFrameCallbacks(now time.Time) bool {
	n := 0
	for n < len(e.frameRequests) && !e.frameRequests[n].due.After(now) {
		n++
	}
	if n == 0 {
		return false
	}
	// Detach this batch. A doFrame that posts itself targets the next frame.
	batch := append(e.frameScratch[:0], e.frameRequests[:n]...)
	e.frameScratch = nil
	e.frameRequests = slices.Delete(e.frameRequests, 0, n)
	if len(e.frameRequests) > 0 {
		e.scheduleJavaFrame()
	}
	e.frameNumber++
	var data *vm.Object
	for _, req := range batch {
		var ex *vm.Object
		if req.vsync {
			if data == nil {
				data = e.VM.NewObject(frameDataClass)
				timeline := e.VM.NewObject(timelineClass)
				timeline.SetField("_id", vm.LongVal(e.frameNumber))
				timeline.SetField("_deadline", vm.LongVal(now.UnixNano()+frameBudget))
				data.SetField("_time", vm.LongVal(now.UnixNano()))
				data.SetField("_timeline", vm.RefVal(timeline))
			}
			_, ex = e.VM.CallVirtual(req.target, "onVsync", "("+frameDataClass+")V", vm.RefVal(data))
		} else {
			_, ex = e.VM.CallVirtual(req.target, "doFrame", "(J)V", vm.LongVal(now.UnixNano()))
		}
		if ex != nil {
			e.VM.Log("[frame] %s", e.VM.FormatException(ex))
		}
	}
	clear(batch)
	if cap(batch) <= 256 {
		e.frameScratch = batch[:0]
	}
	return true
}
