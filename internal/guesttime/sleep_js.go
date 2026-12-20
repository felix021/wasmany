package guesttime

import (
	"syscall/js"
	"time"
)

// Sleep waits for a host timer or shutdown, returning true on shutdown.
// A Go timer may become runnable while another guest thread is executing.
// Waiting for the browser to wake us lets the Worker process input and RPCs
// even when several guest threads continually take turns doing short sleeps.
func Sleep(d time.Duration, stop <-chan struct{}) bool {
	const maxDelay = (1<<31 - 1) * time.Millisecond
	for {
		select {
		case <-stop:
			return true
		default:
		}
		delay := min(d, maxDelay)
		ready := make(chan struct{})
		callback := js.FuncOf(func(js.Value, []js.Value) any { close(ready); return nil })
		timer := js.Global().Call("setTimeout", callback, max(0, (delay+time.Millisecond-1).Milliseconds()))
		select {
		case <-stop:
			js.Global().Call("clearTimeout", timer)
			callback.Release()
			return true
		case <-ready:
			callback.Release()
			d -= delay
			if d <= 0 {
				return false
			}
		}
	}
}
