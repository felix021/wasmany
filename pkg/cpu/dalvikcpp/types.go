package dalvikcpp

import (
	"fmt"
	"unsafe"
)

const (
	ExitStepBudget uint32 = 0
	ExitUnhandled  uint32 = 1
	ExitRetVoid    uint32 = 2
	ExitRetPrim    uint32 = 3
	ExitRetObj     uint32 = 4
	ExitHotPC      uint32 = 5
	ExitCompiledPC uint32 = 6
	ExitContinue   uint32 = 7
	ExitFault      uint32 = 8

	ArrKindByte uint32 = 0
	ArrKindInt  uint32 = 1

	MaxRegs         = 256
	MaxArrs         = 32
	ProfileSlots    = 2048
	ScratchArenaCap = 256 * 1024 // 256 KB scratch arena for Tier-2 Wasm DBT emission
)

// ArrSlot mirrors WasmAnyDalvikArrSlot in dalvik_abi.h (24 bytes).
type ArrSlot struct {
	ObjID   uint64
	DataPtr uint64
	ArrLen  uint32
	Kind    uint32
}

// State mirrors WasmAnyDalvikState in dalvik_abi.h byte-for-byte.
// Contains zero Go pointer fields so it is safe to share with cgo and wasm32 linear memory.
type State struct {
	Num        [MaxRegs]int64
	RefID      [MaxRegs]uint64
	CodePtr    uint64
	CodeLen    uint32
	NumRegs    uint32
	PC         uint32
	ExitReason uint32
	RetReg     uint32
	ArrCount   uint32
	Steps      uint64
	MethodKey  uint64
	Arrs       [MaxArrs]ArrSlot
}

// ProfileSlot mirrors WasmAnyDalvikProfileSlot in dalvik_abi.h (16 bytes).
type ProfileSlot struct {
	Key   uint64
	Count uint32
	Flags uint32
}

// ProfileTable is a fixed-size 32 KB open-addressed hotness hash table.
type ProfileTable [ProfileSlots]ProfileSlot

// ExecContext holds reusable pinned state, profile table, and DBT scratch arena for a Dalvik VM.
type ExecContext struct {
	State   State
	Profile ProfileTable
	Arena   [ScratchArenaCap]byte
}

func init() {
	var st State
	if unsafe.Sizeof(st) != 0x1330 {
		panic(fmt.Sprintf("dalvikcpp.State size=0x%x want 0x1330", unsafe.Sizeof(st)))
	}
	if unsafe.Offsetof(st.RefID) != 0x0800 ||
		unsafe.Offsetof(st.CodePtr) != 0x1000 ||
		unsafe.Offsetof(st.CodeLen) != 0x1008 ||
		unsafe.Offsetof(st.NumRegs) != 0x100C ||
		unsafe.Offsetof(st.PC) != 0x1010 ||
		unsafe.Offsetof(st.ExitReason) != 0x1014 ||
		unsafe.Offsetof(st.RetReg) != 0x1018 ||
		unsafe.Offsetof(st.ArrCount) != 0x101C ||
		unsafe.Offsetof(st.Steps) != 0x1020 ||
		unsafe.Offsetof(st.MethodKey) != 0x1028 ||
		unsafe.Offsetof(st.Arrs) != 0x1030 {
		panic("dalvikcpp.State field offset mismatch with dalvik_abi.h")
	}
	var as ArrSlot
	if unsafe.Sizeof(as) != 24 {
		panic("dalvikcpp.ArrSlot size mismatch with dalvik_abi.h")
	}
	var ps ProfileSlot
	if unsafe.Sizeof(ps) != 16 {
		panic("dalvikcpp.ProfileSlot size mismatch with dalvik_abi.h")
	}
}
