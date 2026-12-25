//go:build !js

package guesttime

// Yield gives other goroutines a turn.
func Yield() { yieldGoroutine() }
