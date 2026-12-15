//go:build js && wasm

package dalvikcpp

import (
	"runtime"
	"syscall/js"
	"unsafe"
)

// Dedicated 64 KB stack slice in Go linear memory for dalvik_core.wasm shadow stack.
var dalvikShadowStack [65536]byte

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
	eng := js.Global().Get("__wasmanyDalvik")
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
	setSP := eng.Get("setStackTop")
	if setSP.Type() == js.TypeFunction {
		spTop := (uintptr(unsafe.Pointer(&dalvikShadowStack[0])) + uintptr(len(dalvikShadowStack))) &^ 15
		setSP.Invoke(uint32(spTop))
	}
	jsEngine = eng
	jsRunFn = runFn
	jsAvailable = true
	return true
}

// Available reports whether dalvik_core.wasm is loaded in the JS Worker host.
func Available() bool {
	return ensureJSInit()
}

// Run executes up to maxSteps Dalvik instructions using dalvik_core.wasm (Tier-1 + Tier-2 DBT)
// sharing Go's WebAssembly.Memory with zero memory copy.
func Run(ctx *ExecContext, insns []uint16, maxSteps uint64) uint32 {
	if !ensureJSInit() || len(insns) == 0 {
		return ExitUnhandled
	}
	ctx.State.CodePtr = uint64(uintptr(unsafe.Pointer(&insns[0])))
	ctx.State.CodeLen = uint32(len(insns))

	stPtr := uint32(uintptr(unsafe.Pointer(&ctx.State)))
	profPtr := uint32(uintptr(unsafe.Pointer(&ctx.Profile[0])))
	arenaPtr := uint32(uintptr(unsafe.Pointer(&ctx.Arena[0])))

	res := jsRunFn.Invoke(stPtr, profPtr, arenaPtr, uint32(ScratchArenaCap), float64(maxSteps))
	runtime.KeepAlive(insns)
	runtime.KeepAlive(ctx)
	return uint32(res.Int())
}
