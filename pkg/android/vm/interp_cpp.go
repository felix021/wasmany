package vm

import (
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/felix021/wasmany/pkg/cpu/dalvikcpp"
)

// cppOpWidth maps Dalvik opcodes supported by dalvik_core.wasm (Tier-1 + Tier-2 DBT)
// to their instruction width in 16-bit code units (0 = unsupported -> handled in Go).
var cppOpWidth [256]uint8

func init() {
	cppOpWidth[0x00] = 1 // nop
	// move / move-wide / move-object
	cppOpWidth[0x01], cppOpWidth[0x04], cppOpWidth[0x07] = 1, 1, 1
	cppOpWidth[0x02], cppOpWidth[0x05], cppOpWidth[0x08] = 2, 2, 2
	cppOpWidth[0x03], cppOpWidth[0x06], cppOpWidth[0x09] = 3, 3, 3
	// return*
	cppOpWidth[0x0e], cppOpWidth[0x0f], cppOpWidth[0x10], cppOpWidth[0x11] = 1, 1, 1, 1
	// const*
	cppOpWidth[0x12] = 1
	cppOpWidth[0x13], cppOpWidth[0x15], cppOpWidth[0x16], cppOpWidth[0x19] = 2, 2, 2, 2
	cppOpWidth[0x14], cppOpWidth[0x17] = 3, 3
	cppOpWidth[0x18] = 5
	// array-length
	cppOpWidth[0x21] = 1
	// goto / switches
	cppOpWidth[0x28] = 1
	cppOpWidth[0x29] = 2
	cppOpWidth[0x2a], cppOpWidth[0x2b], cppOpWidth[0x2c] = 3, 3, 3
	// cmp* & if-*
	for op := 0x2d; op <= 0x3d; op++ {
		cppOpWidth[op] = 2
	}
	// primitive aget* & aput*
	for _, op := range []byte{0x44, 0x45, 0x47, 0x48, 0x49, 0x4a, 0x4b, 0x4c, 0x4e, 0x4f, 0x50, 0x51} {
		cppOpWidth[op] = 2
	}
	// unary ops
	for op := 0x7b; op <= 0x8f; op++ {
		cppOpWidth[op] = 1
	}
	// 3-reg binary ops (except rem-float 0xaa, rem-double 0xaf)
	for op := 0x90; op <= 0xaf; op++ {
		if op != 0xaa && op != 0xaf {
			cppOpWidth[op] = 2
		}
	}
	// 2addr binary ops (except rem-float 0xca, rem-double 0xcf)
	for op := 0xb0; op <= 0xcf; op++ {
		if op != 0xca && op != 0xcf {
			cppOpWidth[op] = 1
		}
	}
	// lit16 & lit8
	for op := 0xd0; op <= 0xe2; op++ {
		cppOpWidth[op] = 2
	}
}

func shouldEnterDalvikCpp(insns []uint16, pc uint32, numRegs int, force bool) bool {
	if numRegs > dalvikcpp.MaxRegs || int(pc) >= len(insns) {
		return false
	}
	op := byte(insns[pc] & 0xff)
	w := cppOpWidth[op]
	if w == 0 {
		return false
	}
	if force {
		return true
	}
	// Always accelerate branches / switches (may jump into hot loops).
	if op >= 0x28 && op <= 0x3d {
		return true
	}
	// Avoid boundary crossing for isolated 1-insn glue (e.g. single `const/4; invoke` or trailing `return`).
	nextPC := int(pc) + int(w)
	if nextPC >= len(insns) {
		return false
	}
	return cppOpWidth[byte(insns[nextPC]&0xff)] != 0
}

func (v *VM) runDalvikCpp(m *Method, insns []uint16, regs []Val, pc uint32) (nextPC uint32, retVal Val, returned bool, hitBudget bool) {
	ctx := v.dalvikCtx
	if ctx == nil {
		ctx = &dalvikcpp.ExecContext{}
		v.dalvikCtx = ctx
	}
	v.dalvikCtxBusy = true
	defer func() { v.dalvikCtxBusy = false }()

	if m.ID == 0 {
		m.ID = atomic.AddUint32(&v.nextMethodID, 1)
	}

	st := &ctx.State
	nRegs := len(regs)
	st.NumRegs = uint32(nRegs)
	st.PC = pc
	st.Steps = 0
	st.ExitReason = 0
	st.RetReg = 0
	st.MethodKey = uint64(m.ID)

	var refList [64]*Object
	refLen := 0
	var refMap map[uint64]*Object
	arrCnt := uint32(0)

	for r := 0; r < nRegs; r++ {
		rv := regs[r]
		st.Num[r] = rv.I
		obj := rv.Ref
		if obj == nil {
			st.RefID[r] = 0
			continue
		}
		if obj.ID == 0 {
			obj.ID = v.NextID()
		}
		st.RefID[r] = obj.ID

		// Record ref for fast zero-alloc reverse lookup on exit.
		if refMap != nil {
			refMap[obj.ID] = obj
		} else {
			seen := false
			for i := 0; i < refLen; i++ {
				if refList[i].ID == obj.ID {
					seen = true
					break
				}
			}
			if !seen {
				if refLen < len(refList) {
					refList[refLen] = obj
					refLen++
				} else {
					refMap = make(map[uint64]*Object, refLen+8)
					for i := 0; i < refLen; i++ {
						refMap[refList[i].ID] = refList[i]
					}
					refMap[obj.ID] = obj
				}
			}
		}

		// Pin primitive arrays (ArrByte or ArrInt) for zero-copy C++/DBT aget*/aput*/array-length.
		if arrCnt < dalvikcpp.MaxArrs && (obj.ArrByte != nil || obj.ArrInt != nil) {
			dup := false
			for i := uint32(0); i < arrCnt; i++ {
				if st.Arrs[i].ObjID == obj.ID {
					dup = true
					break
				}
			}
			if !dup {
				if obj.ArrByte != nil {
					var ptr uint64
					if len(obj.ArrByte) > 0 {
						ptr = uint64(uintptr(unsafe.Pointer(&obj.ArrByte[0])))
					}
					st.Arrs[arrCnt] = dalvikcpp.ArrSlot{
						ObjID:   obj.ID,
						DataPtr: ptr,
						ArrLen:  uint32(obj.ArrLen),
						Kind:    dalvikcpp.ArrKindByte,
					}
					arrCnt++
				} else if obj.ArrInt != nil {
					var ptr uint64
					if len(obj.ArrInt) > 0 {
						ptr = uint64(uintptr(unsafe.Pointer(&obj.ArrInt[0])))
					}
					st.Arrs[arrCnt] = dalvikcpp.ArrSlot{
						ObjID:   obj.ID,
						DataPtr: ptr,
						ArrLen:  uint32(obj.ArrLen),
						Kind:    dalvikcpp.ArrKindInt,
					}
					arrCnt++
				}
			}
		}
	}
	st.ArrCount = arrCnt

	budget := uint64(65536)
	if atomic.LoadInt32(&v.gilWaiters) > 0 {
		budget = 16384
	}
	if v.MaxSteps > 0 {
		if v.Steps >= v.MaxSteps {
			return pc, NullVal(), false, true
		}
		rem := v.MaxSteps - v.Steps + 1
		if budget > rem {
			budget = rem
		}
	}

	reason := dalvikcpp.Run(ctx, insns, budget)
	runtime.KeepAlive(regs)

	v.Steps += st.Steps
	v.CppSteps += st.Steps

	// Sync registers back to Go frame.
	lookupRef := func(id uint64) *Object {
		if refMap != nil {
			return refMap[id]
		}
		for i := 0; i < refLen; i++ {
			if refList[i].ID == id {
				return refList[i]
			}
		}
		return nil
	}
	for r := 0; r < nRegs; r++ {
		rid := st.RefID[r]
		if rid == 0 {
			regs[r] = Val{I: st.Num[r]}
		} else if cur := regs[r].Ref; cur != nil && cur.ID == rid {
			regs[r].I = st.Num[r]
		} else {
			regs[r] = Val{I: st.Num[r], Ref: lookupRef(rid)}
		}
	}

	switch reason {
	case dalvikcpp.ExitRetVoid:
		return st.PC, NullVal(), true, false
	case dalvikcpp.ExitRetPrim:
		if int(st.RetReg) < nRegs {
			return st.PC, Val{I: st.Num[st.RetReg]}, true, false
		}
		return st.PC, NullVal(), true, false
	case dalvikcpp.ExitRetObj:
		if int(st.RetReg) < nRegs {
			return st.PC, regs[st.RetReg], true, false
		}
		return st.PC, NullVal(), true, false
	case dalvikcpp.ExitStepBudget:
		return st.PC, NullVal(), false, true
	default:
		return st.PC, NullVal(), false, false
	}
}
