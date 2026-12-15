//go:build !js && cgo

package dalvikcpp

/*
#cgo CXXFLAGS: -std=c++17 -O3 -fno-exceptions -fno-rtti
#include "dalvik_abi.h"
*/
import "C"

import (
	"os"
	"runtime"
	"unsafe"
)

var cgoDisabled = os.Getenv("WASMANY_DALVIK_ENGINE") == "go" || os.Getenv("WASMANY_ENGINE") == "go"

// Available reports whether the C++ Dalvik Tier-1 engine is active in this build.
func Available() bool {
	return !cgoDisabled
}

// Run executes up to maxSteps Dalvik instructions in native C++ Tier-1.
func Run(ctx *ExecContext, insns []uint16, maxSteps uint64) uint32 {
	if len(insns) == 0 {
		return ExitFault
	}
	ctx.State.CodePtr = uint64(uintptr(unsafe.Pointer(&insns[0])))
	ctx.State.CodeLen = uint32(len(insns))
	res := C.wasmany_dalvik_run(
		(*C.WasmAnyDalvikState)(unsafe.Pointer(&ctx.State)),
		nil, // Native cgo runs directly in compiled C++ Tier-1
		C.uint64_t(maxSteps),
	)
	runtime.KeepAlive(insns)
	runtime.KeepAlive(ctx)
	return uint32(res)
}

// CompileDBT invokes the C++ Tier-2 Dalvik -> WebAssembly 1.0 compiler natively
// (used by lockstep differential tests & V8 benchmarks).
func CompileDBT(ctx *ExecContext, insns []uint16, startPC uint32, maxInsns uint32) []byte {
	if len(insns) == 0 {
		return nil
	}
	ctx.State.CodePtr = uint64(uintptr(unsafe.Pointer(&insns[0])))
	ctx.State.CodeLen = uint32(len(insns))
	n := C.wasmany_dalvik_dbt_compile(
		(*C.WasmAnyDalvikState)(unsafe.Pointer(&ctx.State)),
		C.uint32_t(startPC),
		(*C.uint8_t)(unsafe.Pointer(&ctx.Arena[0])),
		C.uint32_t(ScratchArenaCap),
		C.uint32_t(maxInsns),
	)
	runtime.KeepAlive(insns)
	runtime.KeepAlive(ctx)
	if n == 0 {
		return nil
	}
	out := make([]byte, int(n))
	copy(out, ctx.Arena[:n])
	return out
}
