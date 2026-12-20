package rt

import (
	"os"
	"slices"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestFrameCallbacksAPK(t *testing.T) {
	path := os.Getenv("WASMANY_FRAME_CALLBACKS_APK")
	if path == "" {
		t.Skip("build mobile/tests/frame-callbacks and set WASMANY_FRAME_CALLBACKS_APK")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	e := NewEnv(vm.New(), NewVFS(""))
	if err = e.MountAPK(data); err != nil {
		t.Fatal(err)
	}
	if err = e.Boot(); err != nil {
		t.Fatal(err)
	}
	root := e.ExportUI().Root
	if root == nil || len(root.Children) != 2 || root.Children[1].Text != "Schedule" || !e.TapView(root.Children[1].ID) {
		t.Fatal("missing Schedule")
	}
	e.TickVSync(0)
	if got := e.ExportUI().Root.Children[0].Text; got != "First frame" {
		t.Fatal(got)
	}
	time.Sleep(190 * time.Millisecond)
	e.TickVSync(190)
	if got := e.ExportUI().Root.Children[0].Text; got != "Frames passed" {
		t.Fatal(got)
	}
	if len(e.frameRequests) != 0 || e.beginWindowFrame() != nil {
		t.Fatal("callbacks retained after removal")
	}
}

func TestFrameCallbackOrderAndCancellation(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	const cb = "Landroid/view/Choreographer$FrameCallback;"
	const post = "(" + cb + ")V"
	var called []*vm.Object
	var wakes []int64
	e.OnJavaFrame = func(ms int64) { wakes = append(wakes, ms) }
	choreo, _ := v.CallStatic(choreographerClass, "getInstance", "()"+choreographerClass)
	first, second := v.NewObject(cb), v.NewObject(cb)
	v.RegisterNative(cb, "doFrame", "(J)V", func(v *vm.VM, o *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		called = append(called, o)
		if len(called) == 1 {
			v.CallVirtual(choreo.Ref, "postFrameCallback", post, vm.RefVal(o))
		}
		return vm.NullVal(), nil
	})
	later := func(o *vm.Object) {
		v.CallVirtual(choreo.Ref, "postFrameCallbackDelayed", "("+cb+"J)V", vm.RefVal(o), vm.LongVal(60000))
	}
	later(second)
	v.CallVirtual(choreo.Ref, "postFrameCallback", post, vm.RefVal(first))
	v.CallVirtual(choreo.Ref, "postFrameCallback", post, vm.RefVal(second))
	if len(wakes) != 2 || wakes[0] <= 0 || wakes[1] != 0 {
		t.Fatal(wakes)
	}
	e.TickVSync(0)
	if !slices.Equal(called, []*vm.Object{first, second}) {
		t.Fatal(called)
	}
	v.CallVirtual(choreo.Ref, "removeFrameCallback", post, vm.RefVal(second))
	e.TickVSync(1)
	if !slices.Equal(called, []*vm.Object{first, second, first}) {
		t.Fatal(called)
	}
	later(second)
	later(second)
	v.CallVirtual(choreo.Ref, "removeFrameCallback", post, vm.RefVal(second))
	if wakes[len(wakes)-1] != -1 || len(e.frameRequests) != 0 {
		t.Fatal(wakes)
	}
	for _, req := range e.frameRequests[:cap(e.frameRequests)] {
		if req.target != nil {
			t.Fatal("canceled callback retained")
		}
	}
}

func TestFrameMetricsBackpressure(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	e.TopAct = v.NewObject("Landroid/app/Activity;")
	window, _ := v.CallVirtual(e.TopAct, "getWindow", "()"+metricsWindowClass)
	const handler = "Ltest/FrameHandler;"
	v.RegisterHostClass(handler, "Landroid/os/Handler;")
	var tasks []*vm.Object
	v.RegisterNative(handler, "post", "(Ljava/lang/Runnable;)Z", func(v *vm.VM, _ *vm.Object, args []vm.Val) (vm.Val, *vm.Object) {
		tasks = append(tasks, args[0].Ref)
		return vm.BoolVal(true), nil
	})
	listener := v.NewObject(frameListenerClass)
	received := 0
	v.RegisterNative(frameListenerClass, "onFrameMetricsAvailable", "("+metricsWindowClass+frameMetricsClass+"I)V", func(v *vm.VM, _ *vm.Object, a []vm.Val) (vm.Val, *vm.Object) {
		received++
		if a[0].Ref != window.Ref || a[2].Int() != 2 {
			t.Fatal("wrong missed count or window", a)
		}
		for metric, want := range map[int32]int64{9: 1, 12: -1, 13: frameBudget, 99: -1} {
			got, ex := v.CallVirtual(a[1].Ref, "getMetric", "(I)J", vm.IntVal(metric))
			if ex != nil || got.Long() != want {
				t.Fatal(metric, got.Long(), ex)
			}
		}
		return vm.NullVal(), nil
	})
	v.CallVirtual(window.Ref, "addOnFrameMetricsAvailableListener", "("+frameListenerClass+"Landroid/os/Handler;)V", vm.RefVal(listener), vm.RefVal(v.NewObject(handler)))
	e.TickVSync(0)
	if len(tasks) != 0 {
		t.Fatal("reported idle tick")
	}
	for i := 0; i < 3; i++ {
		e.beginWindowFrame().laidOut = true
		e.TickVSync(float64(i))
	}
	if len(tasks) != 1 {
		t.Fatal("unbounded deliveries", len(tasks))
	}
	v.CallVirtual(tasks[0], "run", "()V")
	e.beginWindowFrame().laidOut = true
	e.TickVSync(4)
	if len(tasks) != 2 {
		t.Fatal("next delivery missing")
	}
	v.CallVirtual(window.Ref, "removeOnFrameMetricsAvailableListener", "("+frameListenerClass+")V", vm.RefVal(listener))
	v.CallVirtual(tasks[1], "run", "()V")
	if received != 1 {
		t.Fatal("callback after removal", received)
	}
}

func BenchmarkFrameCallbacks(b *testing.B) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	const cb = "Landroid/view/Choreographer$FrameCallback;"
	v.RegisterNative(cb, "doFrame", "(J)V", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) { return vm.NullVal(), nil })
	req := frameRequest{target: v.NewObject(cb)}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.frameRequests = append(e.frameRequests, req)
		e.runFrameCallbacks(time.Now())
	}
}
