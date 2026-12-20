package vm

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestVMGILAndMonitors(t *testing.T) {
	v := New()
	defer v.Close()

	// Verify YieldGIL allows another goroutine to acquire the GIL cleanly.
	var entered atomic.Bool
	v.LockGIL()
	done := make(chan struct{})
	v.YieldGIL(func() {
		go func() {
			v.LockGIL()
			entered.Store(true)
			v.UnlockGIL()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Errorf("goroutine blocked while GIL was yielded")
		}
	})
	v.UnlockGIL()
	if !entered.Load() {
		t.Fatalf("expected goroutine to enter GIL during YieldGIL")
	}

	// Verify WaitMonitor / NotifyMonitor producer-consumer handoff across goroutines.
	lockObj := v.NewObject("Ljava/lang/Object;")
	var ready atomic.Bool
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		v.LockGIL()
		defer v.UnlockGIL()
		v.MonitorEnter(lockObj)
		for !ready.Load() {
			v.WaitMonitor(lockObj, 2000)
		}
		v.MonitorExit(lockObj)
	}()

	time.Sleep(30 * time.Millisecond)
	v.LockGIL()
	v.MonitorEnter(lockObj)
	ready.Store(true)
	v.NotifyMonitor(lockObj, true)
	v.MonitorExit(lockObj)
	v.UnlockGIL()

	wg.Wait()
	if !ready.Load() {
		t.Fatalf("expected ready flag to be true after NotifyMonitor")
	}
}

func TestDrainBackgroundQueueDoesNotDispatchMain(t *testing.T) {
	v := New()
	var ran []string
	v.PostMain(0, func() { ran = append(ran, "first main task") })
	v.PostBg(0, func() {
		ran = append(ran, "background work")
		v.PostMain(0, func() { ran = append(ran, "second main task") })
	})
	v.DrainBackgroundQueue()
	if len(ran) != 1 || ran[0] != "background work" {
		t.Fatalf("cooperative wait executed %v", ran)
	}
	v.DrainQueues(0)
	if len(ran) != 3 || ran[1] != "first main task" || ran[2] != "second main task" {
		t.Fatalf("main queue changed order: %v", ran)
	}
}
