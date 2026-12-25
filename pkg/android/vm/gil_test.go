package vm

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/android/dex"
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

func TestVMCloseHaltsTightDexLoopWithZeroMaxSteps(t *testing.T) {
	// Build a 70-instruction tight loop (stride >= 64 per iteration, which previously
	// skipped (v.Steps&0x3fff) < 64 yield windows) with MaxSteps == 0.
	insns := make([]uint16, 71)
	for i := 0; i < 70; i++ {
		// add-int/lit8 v0, v0, #1 -> opcode 0xd8, regA=0, lit=1, regB=0
		insns[i] = 0x00d8
		// second 16-bit word for 22b format: CC|BB -> lit=1, regB=0 => 0x0100
	}
	// Use 1-word nop (0x0000) x 70 followed by goto/16 -70 (0x0029, uint16(-70))
	for i := 0; i < 70; i++ {
		insns[i] = 0x0000 // nop (1 code unit, 1 step)
	}
	insns = append([]uint16(nil), insns[:70]...)
	neg70 := int16(-70)
	insns = append(insns, 0x0029, uint16(neg70))

	for _, tc := range []struct {
		name string
		slow bool
	}{
		{"fast_tier2", false},
		{"slow_trace", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := New()
			v.MaxSteps = 0 // browser unlimited mode
			v.TraceMethods = tc.slow
			v.LogFunc = func(string) {}

			m := &Method{
				Class:      v.ResolveClass("Ljava/lang/Object;"),
				Name:       "spinForever",
				Descriptor: "()V",
				ReturnType: "V",
				Dex:        &dex.File{},
				Code: &dex.CodeItem{
					RegistersSize: 1,
					Insns:         insns,
				},
			}

			started := make(chan struct{})
			exited := make(chan struct{})
			go func() {
				v.LockGIL()
				close(started)
				_, _ = v.ExecMethod(m, nil, nil)
				v.UnlockGIL()
				close(exited)
			}()

			<-started
			// Let the tight loop warm up well into Tier-2 / multi-thousand steps while holding GIL.
			time.Sleep(15 * time.Millisecond)

			closeDone := make(chan struct{})
			go func() {
				v.Close()
				close(closeDone)
			}()

			select {
			case <-closeDone:
			case <-time.After(1 * time.Second):
				t.Fatalf("VM.Close() deadlocked waiting on tight loop holding GIL")
			}

			select {
			case <-exited:
			case <-time.After(1 * time.Second):
				t.Fatalf("tight Dalvik loop with MaxSteps=0 did not halt after VM.Close()")
			}
			if !v.IsClosed() {
				t.Fatalf("expected v.IsClosed() == true after Close()")
			}
		})
	}
}

func TestVMMaxStepsUnderflowGuardAndSleepGILZero(t *testing.T) {
	v := New()
	v.LogFunc = func(string) {}
	v.MaxSteps = 100
	v.Steps = 500 // Simulate concurrent thread pushing Steps past MaxSteps

	neg1 := int16(-1)
	m := &Method{
		Class:      v.ResolveClass("Ljava/lang/Object;"),
		Name:       "spinShort",
		Descriptor: "()V",
		ReturnType: "V",
		Dex:        &dex.File{},
		Code: &dex.CodeItem{
			RegistersSize: 1,
			Insns:         []uint16{0x0029, uint16(neg1)}, // goto/16 0 (self-branch would loop; -1 jumps to start if at +1)
		},
	}
	m.Code.Insns = []uint16{0x0000, 0x0029, uint16(neg1)}

	done := make(chan struct{})
	go func() {
		v.LockGIL()
		_, _ = v.ExecMethod(m, nil, nil)
		v.UnlockGIL()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(1 * time.Second):
		t.Fatalf("interpreter underflowed uint64 stepLimit when v.Steps > v.MaxSteps")
	}

	v2 := New()
	v2.LockGIL()
	if aborted := v2.SleepGIL(0); aborted {
		v2.UnlockGIL()
		t.Fatalf("expected SleepGIL(0) == false while VM is open")
	}
	v2.Close()
	abortedAfter := v2.SleepGIL(0)
	v2.UnlockGIL()
	if !abortedAfter {
		t.Fatalf("expected SleepGIL(0) == true after VM.Close()")
	}

	// R1: Exact equality v.Steps == v.MaxSteps must terminate immediately without livelocking.
	v3 := New()
	v3.MaxSteps = 100
	v3.Steps = 100
	doneEq := make(chan struct{})
	go func() {
		v3.LockGIL()
		_, _ = v3.ExecMethod(m, nil, nil)
		v3.UnlockGIL()
		close(doneEq)
	}()
	select {
	case <-doneEq:
	case <-time.After(1 * time.Second):
		t.Fatalf("interpreter livelocked when v.Steps == v.MaxSteps")
	}
}
