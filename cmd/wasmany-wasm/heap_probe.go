//go:build js && wasm && wasmany_memstats

package main

import (
	"runtime"
	"syscall/js"
)

// Only diagnostic builds install the probe. Sampling occurs between batches,
// outside the timed interaction. A second cycle drops old sync.Pool entries.
func init() {
	js.Global().Set("__wasmanyReadHeap", js.FuncOf(func(js.Value, []js.Value) any {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return map[string]any{
			"liveBytes":      float64(m.HeapAlloc),
			"liveObjects":    float64(m.HeapObjects),
			"totalAllocated": float64(m.TotalAlloc),
			"goroutines":     runtime.NumGoroutine(),
		}
	}))
}
