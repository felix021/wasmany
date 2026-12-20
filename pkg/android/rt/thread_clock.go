package rt

import (
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

// A Java thread can migrate across host goroutines, and browser workers do
// not expose kernel thread CPU counters. Charge only active VM intervals to
// the logical Thread. Store its running total on the object so terminated
// threads can be collected without an environment-wide registry.
func (e *Env) clockThread() *vm.Object {
	if e.ActiveThread != nil {
		return e.ActiveThread
	}
	return e.MainThread
}

func (e *Env) setActiveThread(next *vm.Object) {
	prior := e.clockThread()
	e.ActiveThread = next
	if prior == nil || prior == e.clockThread() {
		return
	}
	now := e.VM.ExecutionTime()
	prior.SetField("_executionNs", vm.LongVal(prior.GetField("_executionNs").Long()+int64(now-e.threadSince)))
	e.threadSince = now
}

func (e *Env) threadExecutionTime() time.Duration {
	return time.Duration(e.clockThread().GetField("_executionNs").Long()) + (e.VM.ExecutionTime() - e.threadSince)
}

func (e *Env) registerThreadClock() {
	v := e.VM
	v.RegisterNative("Landroid/os/SystemClock;", "currentThreadTimeMillis", "()J", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(e.threadExecutionTime().Milliseconds()), nil
	})
	v.RegisterNative("Landroid/os/Debug;", "threadCpuTimeNanos", "()J", func(*vm.VM, *vm.Object, []vm.Val) (vm.Val, *vm.Object) {
		return vm.LongVal(e.threadExecutionTime().Nanoseconds()), nil
	})
}
