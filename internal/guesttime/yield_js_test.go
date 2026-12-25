package guesttime

import (
	"syscall/js"
	"testing"
	"time"
)

func TestYieldLetsHostRunWithoutTimerDelay(t *testing.T) {
	fired := false
	cb := js.FuncOf(func(js.Value, []js.Value) any { fired = true; return nil })
	defer cb.Release()
	js.Global().Call("setTimeout", cb, 1)
	for start := time.Now(); !fired; Yield() {
		if time.Since(start) > 5*time.Second {
			t.Fatal("a due host timer never ran while guest code kept yielding")
		}
	}

	// Within a slice Yield must stay in Go; a host turn itself must be cheap.
	start, n := time.Now(), 0
	for ; time.Since(start) < 100*time.Millisecond; n++ {
		Yield()
	}
	if n < 1000 {
		t.Errorf("only %d yields in 100 ms", n)
	}
	start = time.Now()
	for range 100 {
		hostTurn()
	}
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Errorf("100 host turns took %v", d)
	}
}

// A callback that JS is waiting on cannot also wait for the event loop.
func TestYieldInsideSyncDoesNotWaitForHost(t *testing.T) {
	lastHostTurn = time.Time{}
	yielded := false
	cb := js.FuncOf(func(js.Value, []js.Value) any {
		Sync(Yield)
		yielded = true
		return nil
	})
	defer cb.Release()
	cb.Invoke()
	if !yielded || syncDepth != 0 {
		t.Fatalf("callback finished: %v, depth %d", yielded, syncDepth)
	}
}
