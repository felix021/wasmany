//go:build js && wasm

package arm64cpp

import (
	"log"
	"math"
	"runtime"
	"syscall/js"
	"unsafe"

	"github.com/felix021/wasmany/pkg/ios/mem"
)

// Dedicated 64 KB stack slice in Go linear memory for arm64_core.wasm shadow stack.
// Pinned at package scope so Go GC never collects it while arm64_core.wasm is live.
var cppShadowStack [65536]byte

// The profile and jump table and the DBT emit buffer are shared by all guest
// threads: js/wasm runs one at a time, and threads then share each other's warm-up.
var (
	profileTable ProfileTable
	emitArena    [ScratchArenaCap]byte
)

var (
	jsEngine    js.Value
	jsRunFn     js.Value
	jsRunArgs   [6]uint32
	jsDropFn    js.Value
	jsInitDone  bool
	jsAvailable bool
)

func ensureJSInit() bool {
	if jsInitDone {
		return jsAvailable
	}
	jsInitDone = true
	if v := js.Global().Get("__wasmanyFaultMode"); v.Type() == js.TypeString {
		if mode, err := ParseFaultMode(v.String()); err != nil {
			log.Print(err)
		} else {
			SetFaultMode(mode)
		}
	}
	eng := js.Global().Get("__wasmanyArm64")
	if eng.IsUndefined() || eng.IsNull() {
		return false
	}
	if eng.Get("disabled").Truthy() {
		return false
	}
	if eng.Get("bindRun").Type() != js.TypeFunction {
		return false
	}
	runFn := eng.Call("bindRun", uint32(uintptr(unsafe.Pointer(&jsRunArgs[0]))))
	// Configure arm64_core.wasm __stack_pointer to top of our Go-owned shadow stack.
	setSP := eng.Get("setStackTop")
	if setSP.Type() == js.TypeFunction {
		spTop := (uintptr(unsafe.Pointer(&cppShadowStack[0])) + uintptr(len(cppShadowStack))) &^ 15
		setSP.Invoke(uint32(spTop))
	}
	jsEngine = eng
	jsRunFn = runFn
	jsDropFn = eng.Get("invalidate")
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
	for _, r := range m.TakeUnmapped() {
		if jsDropFn.Type() == js.TypeFunction {
			jsDropFn.Invoke(m.ID(), float64(r.Start), float64(r.End))
		}
	}
	ctx.SyncMemMap(m)
	ctx.Mem.FaultMode = CurrentFaultMode()

	cpuPtr := uint32(uintptr(unsafe.Pointer(&ctx.State)))
	memPtr := uint32(uintptr(unsafe.Pointer(&ctx.Mem)))
	profPtr := uint32(uintptr(unsafe.Pointer(&profileTable)))
	arenaPtr := uint32(uintptr(unsafe.Pointer(&emitArena[0])))

	jsRunArgs = [6]uint32{cpuPtr, memPtr, profPtr, arenaPtr, ScratchArenaCap, uint32(min(maxSteps, math.MaxUint32))}
	res := jsRunFn.Invoke()
	runtime.KeepAlive(m)
	runtime.KeepAlive(ctx)
	ctx.collectFaults(m)
	return uint32(res.Int())
}
