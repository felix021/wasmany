package arm64cpp

import (
	"fmt"
	"unsafe"

	"github.com/felix021/wasmany/pkg/ios/mem"
)

const (
	ExitStepBudget   uint32 = 0
	ExitRetSentinel  uint32 = 1
	ExitTrampoline   uint32 = 2
	ExitSVC          uint32 = 3
	ExitUnhandledIns uint32 = 4
	ExitMemMiss      uint32 = 5
	ExitHotPC        uint32 = 6
	ExitFault        uint32 = 7
	ExitCompiledPC   uint32 = 8
	ExitContinue     uint32 = 9
	ExitICMiss       uint32 = 12
	ExitICGrow       uint32 = 13

	// CPUState.FPMode
	FPControl uint32 = 1 // FPCR is not the default
	FPExact   uint32 = 2 // the guest reads FPSR
	FPCRMask  uint32 = 0x03c80000
	FPSRMask  uint32 = 0x0800009f

	MaxExtraRegions = 256
	ProfileSlots    = 8192
	ICSlots         = 1024
	ScratchArenaCap = 256 * 1024 // 256 KB scratch arena for DBT Wasm emission
)

// CPUState mirrors WasmAnyCPUState in arm64_abi.h byte-for-byte.
// Contains zero Go pointer fields so it is safe to pass to cgo and shared Wasm memory.
type CPUState struct {
	X          [31]uint64
	SP         uint64
	PC         uint64
	TPIDR      uint64
	NZCV       uint32
	ExitReason uint32
	LastIns    uint32
	ExclValid  uint32
	Steps      uint64
	SentinelPC uint64
	V          [32][2]uint64
	ExclAddr   uint64
	ExclVal    uint64
	ExclVal2   uint64
	LastCntvct uint64
	T2Steps    uint64
	T2Calls    uint64
	TLB        [4]uint64 // base, readable limit, writable limit, host pointer
	FPCR       uint32
	FPSR       uint32
	FPMode     uint32
	_          uint32 // fp_rare
	ICSite     uint64
	_          uint64
}

// MemRegion mirrors WasmAnyMemRegion in arm64_abi.h.
type MemRegion struct {
	Base uint64
	Ptr  uint64
	Len  uint64
}

// MemMap mirrors WasmAnyMemMap in arm64_abi.h.
type MemMap struct {
	Img          MemRegion
	Heap         MemRegion
	Stack        MemRegion
	TrampBase    uint64
	ExtraCount   uint32
	MapGen       uint32
	Extra        [MaxExtraRegions]MemRegion
	ImgROEnd     uint64
	ExtraROEnd   [MaxExtraRegions]uint64
	HeapSegments [mem.HeapSegmentCount - 1]MemRegion
	SpaceID      uint32
	HostLeafLen  uint32
	HostLeaves   uint64
	FaultMode    FaultMode
	FaultInfo    uint32
	FaultAddr    uint64
	FaultTotal   uint32
	faultSiteLen uint32
	faultSites   [maxFaultSites]faultSite
}

// ProfileSlot mirrors WasmAnyProfileSlot in arm64_abi.h.
type ProfileSlot struct {
	PC  uint64
	Val uint32
	Tag uint32
}

// ICSlot mirrors WasmAnyICSlot in arm64_abi.h.
type ICSlot struct {
	Site   uint64
	Tag    uint32
	Misses uint32
	Count  [4]uint32
	Target [4]uint64
	Other  uint32
	_      uint32
}

// ProfileTable is the fixed-size 128 KB hotness profile and jump table, followed
// by the 72 KB of inline cache feedback.
type ProfileTable struct {
	Slots [ProfileSlots]ProfileSlot
	IC    [ICSlots]ICSlot
}

// ExecContext holds reusable pinned scratch buffers for a CPU instance.
type ExecContext struct {
	State         CPUState
	Mem           MemMap
	lastRegionGen uint32
	lastMemory    *mem.Memory
}

func init() {
	var st CPUState
	if unsafe.Sizeof(st) != 928 {
		panic(fmt.Sprintf("arm64cpp.CPUState size=%d want 928", unsafe.Sizeof(st)))
	}
	if unsafe.Offsetof(st.SP) != 0x0F8 || unsafe.Offsetof(st.PC) != 0x100 ||
		unsafe.Offsetof(st.NZCV) != 0x110 || unsafe.Offsetof(st.Steps) != 0x120 ||
		unsafe.Offsetof(st.V) != 0x130 || unsafe.Offsetof(st.TLB) != 0x360 ||
		unsafe.Offsetof(st.FPMode) != 0x388 {
		panic("arm64cpp.CPUState field offset mismatch with arm64_abi.h")
	}
	var mm MemMap
	if unsafe.Offsetof(mm.Heap) != 24 || unsafe.Offsetof(mm.Stack) != 48 ||
		unsafe.Offsetof(mm.TrampBase) != 72 || unsafe.Offsetof(mm.ExtraCount) != 80 ||
		unsafe.Offsetof(mm.Extra) != 88 || unsafe.Offsetof(mm.SpaceID) != 9032 || unsafe.Offsetof(mm.HostLeaves) != 9040 ||
		unsafe.Offsetof(mm.FaultMode) != 9048 || unsafe.Sizeof(mm) != 9840 {
		panic("arm64cpp.MemMap field offset mismatch with arm64_abi.h")
	}
	var ps ProfileSlot
	if unsafe.Sizeof(ps) != 16 {
		panic("arm64cpp.ProfileSlot size mismatch with arm64_abi.h")
	}
	if unsafe.Sizeof(ICSlot{}) != 72 {
		panic("arm64cpp.ICSlot size mismatch with arm64_abi.h")
	}
}

func slicePtr(b []byte) uint64 {
	if len(b) == 0 {
		return 0
	}
	return uint64(uintptr(unsafe.Pointer(&b[0])))
}

// SyncMemMap updates dst from m when regions have been added, removed, or re-protected.
func (ctx *ExecContext) SyncMemMap(m *mem.Memory) {
	if gen := m.RegionGen(); gen == ctx.lastRegionGen && ctx.lastMemory == m {
		return
	}
	gen, regions := m.SnapshotRegions()
	ctx.syncMemMap(m, gen, regions)
}

// syncMemMap pairs the address table with the exact snapshot it was built
// from. The cgo bridge keeps that snapshot live until its quantum returns.
func (ctx *ExecContext) syncMemMap(m *mem.Memory, gen uint32, regions []*mem.Region) {
	if gen == ctx.lastRegionGen && ctx.lastMemory == m {
		return
	}
	mm := &ctx.Mem
	imgBase, imgData := m.CodeRegion()
	mm.Img = MemRegion{Base: imgBase, Ptr: slicePtr(imgData), Len: uint64(len(imgData))}
	mm.ImgROEnd = m.CodeROEnd()

	heapData := m.HeapData()
	mm.Heap = MemRegion{Base: mem.HeapBase, Ptr: slicePtr(heapData), Len: uint64(len(heapData))}

	stackData := m.StackData()
	mm.Stack = MemRegion{Base: mem.StackBase, Ptr: slicePtr(stackData), Len: uint64(len(stackData))}

	mm.TrampBase = mem.ImportBase

	clear(mm.HeapSegments[:])
	extraCnt := uint32(0)
	for _, r := range regions {
		if len(r.Data) == 0 {
			continue
		}
		if (r.Start == imgBase && len(imgData) > 0) || r.Start == mem.HeapBase || r.Start == mem.StackBase {
			continue
		}
		if off := r.Start - mem.HeapBase; off < mem.HeapSize && off%mem.HeapSegmentSize == 0 &&
			r.Name == "heap" && uint64(len(r.Data)) == mem.HeapSegmentSize {
			mm.HeapSegments[off/mem.HeapSegmentSize-1] = MemRegion{Base: r.Start, Ptr: slicePtr(r.Data), Len: uint64(len(r.Data))}
			continue
		}
		if extraCnt < MaxExtraRegions {
			mm.Extra[extraCnt] = MemRegion{
				Base: r.Start,
				Ptr:  slicePtr(r.Data),
				Len:  uint64(len(r.Data)),
			}
			mm.ExtraROEnd[extraCnt] = r.ROEnd
			extraCnt++
		}
	}
	mm.ExtraCount = extraCnt
	mm.MapGen++
	mm.SpaceID = m.ID()
	leaves := m.HostLeaves()
	mm.HostLeaves, mm.HostLeafLen = slicePtr(leaves), uint32(len(leaves))
	ctx.State.TLB = [4]uint64{}
	ctx.lastRegionGen = gen
	ctx.lastMemory = m
}
