//go:build !js && cgo

package arm64cpp

/*
#cgo CXXFLAGS: -std=c++17 -O3 -fno-exceptions -fno-rtti
#include "arm64_abi.h"
*/
import "C"

import (
	"os"
	"runtime"
	"unsafe"

	"github.com/felix021/wasmany/pkg/ios/mem"
)

func init() {
	if unsafe.Sizeof(MemMap{}) != C.sizeof_WasmAnyMemMap ||
		mem.HeapSegmentSize != 1<<C.WASMANY_HEAP_SEGMENT_SHIFT ||
		mem.HeapSegmentCount-1 != C.WASMANY_HEAP_EXTRA_SEGMENTS {
		panic("arm64cpp heap segment ABI mismatch")
	}
}

var cgoDisabled = os.Getenv("WASMANY_ENGINE") == "go"

// Available reports whether the C++ Tier-1 engine is active in this build.
func Available() bool {
	return !cgoDisabled
}

// Run executes up to maxSteps ARM64 instructions in native C++ Tier-1.
func Run(ctx *ExecContext, m *mem.Memory, maxSteps uint64) uint32 {
	m.LockHeapMap()
	gen, regions := m.SnapshotRegions()
	ctx.syncMemMap(m, gen, regions)
	ctx.Mem.FaultMode = CurrentFaultMode()
	res := C.wasmany_arm64_run(
		(*C.WasmAnyCPUState)(unsafe.Pointer(&ctx.State)),
		(*C.WasmAnyMemMap)(unsafe.Pointer(&ctx.Mem)),
		nil, // Native cgo runs directly in compiled C++ Tier-1 (no Wasm DBT needed)
		C.uint64_t(maxSteps),
	)
	m.UnlockHeapMap()
	runtime.KeepAlive(regions)
	runtime.KeepAlive(m)
	runtime.KeepAlive(ctx)
	ctx.collectFaults(m)
	return uint32(res)
}

// CompileDBT invokes the C++ Tier-2 ARM64 -> WebAssembly compiler natively (for unit/lockstep tests).
func CompileDBT(ctx *ExecContext, m *mem.Memory, startPC uint64, maxInsns uint32) []byte {
	gen, regions := m.SnapshotRegions()
	ctx.syncMemMap(m, gen, regions)
	arena := make([]byte, ScratchArenaCap)
	n := C.wasmany_dbt_compile(
		(*C.WasmAnyMemMap)(unsafe.Pointer(&ctx.Mem)),
		C.uint64_t(startPC),
		(*C.uint8_t)(unsafe.Pointer(&arena[0])),
		C.uint32_t(ScratchArenaCap),
		C.uint32_t(maxInsns),
		0, nil, 0,
	)
	runtime.KeepAlive(regions)
	runtime.KeepAlive(m)
	runtime.KeepAlive(ctx)
	if n == 0 {
		return nil
	}
	return arena[:n:n]
}
