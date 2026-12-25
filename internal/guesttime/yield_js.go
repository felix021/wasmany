package guesttime

import (
	"syscall/js"
	"time"
)

// hostSlice bounds how long guest code keeps the Worker from its event loop.
const hostSlice = 12 * time.Millisecond

var (
	lastHostTurn time.Time
	postTurn     func() // asks the host to call endTurn from a new event-loop task
	turnWaiters  []chan struct{}
	turnPending  bool
	syncDepth    int
)

// Sync runs fn inside a synchronous JS callback. The event loop is stuck behind
// that callback, so Yield must not wait for a host turn until fn returns.
func Sync(fn func()) {
	syncDepth++
	defer func() { syncDepth-- }()
	fn()
}

// Yield gives other goroutines a turn and, once per hostSlice, lets the Worker
// handle input, timers and RPCs. Guest interpreters call it after every quantum;
// how many instructions a quantum takes says little about the time it took.
func Yield() {
	if syncDepth > 0 || time.Since(lastHostTurn) < hostSlice {
		yieldGoroutine()
		return
	}
	hostTurn()
	lastHostTurn = time.Now()
}

// hostTurn waits for one trip through the host event loop. Browsers delay nested
// setTimeout(0) calls by 4 ms or more; a message to ourselves has no such floor.
// Node handles many port messages per turn, which starves timers, but has setImmediate.
func hostTurn() {
	if postTurn == nil {
		endTurn := js.FuncOf(func(js.Value, []js.Value) any {
			turnPending = false
			waiters := turnWaiters
			turnWaiters = nil
			for i, ch := range waiters {
				close(ch)
				waiters[i] = nil
			}
			return nil
		})
		global := js.Global()
		if immediate := global.Get("setImmediate"); immediate.Type() == js.TypeFunction {
			postTurn = func() { immediate.Invoke(endTurn) }
		} else if channel := global.Get("MessageChannel"); channel.Type() == js.TypeFunction {
			ports := channel.New()
			ports.Get("port1").Set("onmessage", endTurn)
			sender := ports.Get("port2")
			postTurn = func() { sender.Call("postMessage", 0) }
		} else {
			postTurn = func() { global.Call("setTimeout", endTurn, 0) }
		}
	}
	ready := make(chan struct{})
	turnWaiters = append(turnWaiters, ready)
	if !turnPending {
		turnPending = true
		postTurn()
	}
	<-ready
}
