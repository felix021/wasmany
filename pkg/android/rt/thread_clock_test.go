package rt

import (
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/vm"
)

func TestThreadClockIsolation(t *testing.T) {
	v := vm.New()
	e := NewEnv(v, NewVFS(""))
	v.LockGIL()
	defer v.UnlockGIL()
	ns := func() time.Duration {
		t.Helper()
		val, ex := v.CallStatic("Landroid/os/Debug;", "threadCpuTimeNanos", "()J")
		if ex != nil {
			t.Fatal(ex)
		}
		return time.Duration(val.Long())
	}
	before := ns()
	v.LockGIL()
	v.UnlockGIL()
	start := time.Now()
	for time.Since(start) < 2*time.Millisecond {
	}
	main := ns()
	if main-before < time.Millisecond {
		t.Fatal("guest work not counted", before, main)
	}
	thread := v.NewObject("Ljava/lang/Thread;")
	e.setActiveThread(thread)
	mainStored := e.MainThread.GetField("_executionNs").Long()
	v.YieldGIL(func() {
		if e.ActiveThread != nil {
			t.Fatal("yield leaked thread identity")
		}
		stopped := v.ExecutionTime()
		time.Sleep(3 * time.Millisecond)
		if v.ExecutionTime() != stopped {
			t.Fatal("sleep charged to guest")
		}
		v.LockGIL()
		_ = ns()
		v.UnlockGIL()
	})
	if e.ActiveThread != thread {
		t.Fatal("thread not resumed")
	}
	worker := ns()
	e.setActiveThread(nil)
	if thread.GetField("_executionNs").Long() < int64(worker) {
		t.Fatal("lost worker time")
	}
	if ns() < time.Duration(mainStored) {
		t.Fatal("main time regressed")
	}
	ms, ex := v.CallStatic("Landroid/os/SystemClock;", "currentThreadTimeMillis", "()J")
	if ex != nil || ms.Long() < main.Milliseconds() || ms.Long() > ns().Milliseconds() {
		t.Fatal("clock units", ms, ex)
	}
}
