package guesttime

import "runtime"

func yieldGoroutine() { runtime.Gosched() }
