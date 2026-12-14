//go:build js && wasm

package arm64cpp

import (
	"runtime"
	"syscall/js"
	"unsafe"

	"github.com/felix021/wasmany/pkg/ios/mem"
)

// Dedicated 64 KB stack slice in Go linear memory for arm64_core.wasm shadow stack.
// Pinned at package scope so Go GC never collects it while arm64_core.wasm is live.
var cppShadowStack [65536]byte

var (
	jsEngine    js.Value
	jsRunFn     js.Value
	jsInitDone  bool
	jsAvailable bool
)

func ensureJSInit() bool {
	if jsInitDone {
		return jsAvailable
	}
	jsInitDone = true
	eng := js.Global().Get("__wasmanyArm64")
	if eng.IsUndefined() || eng.IsNull() {
		return false
	}
	if eng.Get("disabled").Truthy() {
		return false
	}
	runFn := eng.Get("run")
	if runFn.Type() != js.TypeFunction {
		return false
	}
	// Configure arm64_core.wasm __stack_pointer to top of our Go-owned shadow stack.
	setSP := eng.Get("setStackTop")
	if setSP.Type() == js.TypeFunction {
		spTop := (uintptr(unsafe.Pointer(&cppShadowStack[0])) + uintptr(len(cppShadowStack))) &^ 15
		setSP.Invoke(uint32(spTop))
	}
	jsEngine = eng
	jsRunFn = runFn
	jsAvailable = true
	return true
}

// Available reports whether arm64_core.wasm is loaded in the JS Worker host.
func Available() bool {
	return ensureJSInit()
}

// Run executes up to maxSteps ARM64 instructions using arm64_core.wasm (Tier-1 + Tier-2 DBT)
// sharing Go's WebAssembly.Memory with zero memory copy.
func Run(ctx *ExecContext, m *mem.Memory, maxSteps uint64) uint32 {
	if !ensureJSInit() {
		return ExitUnhandledIns
	}
	ctx.SyncMemMap(m)

	cpuPtr := uint32(uintptr(unsafe.Pointer(&ctx.State)))
	memPtr := uint32(uintptr(unsafe.Pointer(&ctx.Mem)))
	profPtr := uint32(uintptr(unsafe.Pointer(&ctx.Profile[0])))
	arenaPtr := uint32(uintptr(unsafe.Pointer(&ctx.Arena[0])))

	res := jsRunFn.Invoke(cpuPtr, memPtr, profPtr, arenaPtr, uint32(ScratchArenaCap), float64(maxSteps))
	runtime.KeepAlive(m)
	runtime.KeepAlive(ctx)
	return uint32(res.Int())
}
