package guesttime

import (
	"syscall/js"
	"testing"
	"time"
)

func TestSleepServicesHostEvents(t *testing.T) {
	turn := false
	event := js.FuncOf(func(js.Value, []js.Value) any { turn = true; return nil })
	defer event.Release()
	timer := js.Global().Call("setTimeout", event, 0)
	defer js.Global().Call("clearTimeout", timer)
	// Keep another goroutine runnable until a Go timer would already be due.
	done := make(chan struct{})
	go func() {
		until := time.Now().Add(15 * time.Millisecond)
		for time.Now().Before(until) {
		}
		close(done)
	}()
	Sleep(time.Millisecond, nil)
	<-done
	if !turn {
		t.Fatal("resumed before pending Worker event")
	}
}
