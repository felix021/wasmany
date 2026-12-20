package frameworks

import (
	"testing"
	"time"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

func TestTimerDeadlinesAndIdle(t *testing.T) {
	e, root, _, _ := layoutScene()
	now := time.Now()
	updates, fires := 0, 0
	e.OnUIUpdate = func() { updates++ }
	e.RT.AddMethod("UIWindow", "fired:", func(*objc.Runtime, uint64, string) { fires++ })
	repeat := &NSTimerData{Interval: 1, Valid: true, Repeats: true, Target: root, Selector: "fired:"}
	once := &NSTimerData{Interval: 12, Valid: true, Target: root, Selector: "fired:"}
	e.scheduleTimer(repeat, now)
	e.scheduleTimer(once, now)
	e.scheduleTimer(once, now)
	for i := 0; i < 30; i++ {
		e.tickTimers(now.Add(time.Duration(i) * 30 * time.Millisecond))
	}
	if updates != 0 || fires != 0 {
		t.Fatal("idle activity", updates, fires)
	}
	e.tickTimers(now.Add(3500 * time.Millisecond))
	if updates != 1 || fires != 1 || !repeat.due.Equal(now.Add(4*time.Second)) {
		t.Fatal("missed deadlines", updates, fires, repeat.due)
	}
	e.tickTimers(now.Add(4 * time.Second))
	repeat.Valid = false
	e.tickTimers(now.Add(12 * time.Second))
	if updates != 3 || fires != 3 || once.Valid || len(e.Timers) != 0 {
		t.Fatal("invalid or long timers", updates, fires)
	}
	e.RT.AsyncQueue = append(e.RT.AsyncQueue, objc.DispatchTask{Fn: func() { fires++ }})
	e.TickTimers()
	e.TickTimers()
	if updates != 4 || fires != 4 {
		t.Fatal("queue update", updates, fires)
	}
	if n := testing.AllocsPerRun(100, e.TickTimers); n != 0 {
		t.Fatal("idle allocations", n)
	}
}

func TestRunLoopAddsTimerOnce(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	timer := rt.CallObjC(rt.Classes["NSTimer"].Addr, "timerWithTimeInterval:target:selector:userInfo:repeats:", 0, 0, 0, 0)
	loop := rt.CallObjC(rt.Classes["NSRunLoop"].Addr, "currentRunLoop")
	if len(e.Timers) != 0 {
		t.Fatal("timer scheduled before addTimer")
	}
	for i := 0; i < 2; i++ {
		rt.CallObjC(loop, "addTimer:forMode:", timer, 0)
	}
	if len(e.Timers) != 1 {
		t.Fatal("scheduled", len(e.Timers))
	}
	rt.CallObjC(timer, "invalidate")
	e.TickTimers()
	if len(e.Timers) != 0 {
		t.Fatal("invalidated timer retained")
	}
}
