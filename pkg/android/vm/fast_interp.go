package vm

import (
	"fmt"
	"math"
	"runtime"
	"sync/atomic"
	"unsafe"

	"github.com/felix021/wasmany/pkg/android/dex"
)

// Tier-2 internal quickened & inlined opcodes (0xf0 .. 0xff)
const (
	opNewInstanceFast   uint8 = 0xee // resolved & initialized new-instance
	opIGetPrimQuick2    uint8 = 0xef // fused pair of opIGetPrimQuick on same obj (counts 2 steps)
	opInlineDirectEnter uint8 = 0xf0 // null-check receiver + zero locals + copy 0..5 args (counts 1 step)
	opInlineStaticEnter uint8 = 0xf1 // zero locals + copy 0..5 args (counts 1 step)
	opInlineRetVoid     uint8 = 0xf2 // inlined return-void -> jump to imm (counts 1 step)
	opInlineRetPrim     uint8 = 0xf3 // inlined return/return-wide regA -> lastRes, jump to imm (counts 1 step)
	opInlineRetObj      uint8 = 0xf4 // inlined return-object regA -> lastResR, jump to imm (counts 1 step)
	opInlineVirtGuard   uint8 = 0xf5 // guard + copy fallback for param-mutating virtual callee
	opInlineJumpNoStep  uint8 = 0xf6 // unconditional jump to imm without counting a step
	opIGetPrimQuick     uint8 = 0xf7 // iget* primitive with resolved primSlot in aux
	opIGetRefQuick      uint8 = 0xf8 // iget-object with resolved refSlot in aux
	opIPutPrimQuick     uint8 = 0xf9 // iput* primitive with resolved primSlot in aux
	opIPutRefQuick      uint8 = 0xfa // iput-object with resolved refSlot in aux
	opNullCheckOnly     uint8 = 0xfb // zero-copy invoke-direct null-check (counts 1 step + regC extra)
	opVirtGuardSubst    uint8 = 0xfc // zero-copy invoke-virtual 2-compare class guard (counts 1 step + regC extra)
	opIPutPrimQuick2    uint8 = 0xfd // fused pair of opIPutPrimQuick on same obj (counts 2 steps)
	opIPutRefQuick2     uint8 = 0xfe // fused pair of opIPutRefQuick on same obj (counts 2 steps)
	opSentinelEnd       uint8 = 0xff // implicit end-of-method return-void (0 step)
)

type inlineMeta struct {
	guardCls    *Class
	scratchBase uint8
	argBase     uint8
	nRegs       uint8
	copyCnt     uint8
	args        [5]uint8
	fallbackIP  int32
}

// fastInsn is a 16-byte pointer-free (`noscan`) pre-decoded Dalvik instruction.
type fastInsn struct {
	op   uint8
	regA uint8
	regB uint8
	regC uint8
	idx  uint16
	aux  uint16
	imm  int32
	pc   uint32
}

type compiledMethod struct {
	ins            []fastInsn
	pcToIP         []int32
	inlines        []inlineMeta
	ownerVM        *VM
	compiledGen    uint32
	maxLinearSteps uint32
	nRegs          uint16
	argBase        uint16
	hasPureCppLoop bool
	noTier2        atomic.Bool
}

type dexCallFrame struct {
	m       *Method
	cm      *compiledMethod
	dc      *dexCache
	ip      int32
	regBase int16
	monBase int16
}

func ensureCompiled(m *Method) *compiledMethod {
	if cm := m.compiled.Load(); cm != nil {
		return cm
	}
	cm := compileDexCode(m.Code)
	if m.compiled.CompareAndSwap(nil, cm) {
		return cm
	}
	return m.compiled.Load()
}

func dalvikInsnWidth(insns []uint16, pc int) (width int, isPayload bool) {
	w0 := insns[pc]
	op := byte(w0 & 0xff)
	if op == 0x00 {
		switch w0 {
		case 0x0100:
			if pc+1 < len(insns) {
				return 4 + int(insns[pc+1])*2, true
			}
		case 0x0200:
			if pc+1 < len(insns) {
				return 2 + int(insns[pc+1])*4, true
			}
		case 0x0300:
			if pc+3 < len(insns) {
				elemW := int(insns[pc+1])
				cnt := int(uint32(insns[pc+2]) | (uint32(insns[pc+3]) << 16))
				return 4 + (elemW*cnt+1)/2, true
			}
		}
		return 1, false
	}
	switch {
	case op == 0x01 || op == 0x04 || op == 0x07,
		op >= 0x0a && op <= 0x12,
		op == 0x1d || op == 0x1e || op == 0x21 || op == 0x27 || op == 0x28,
		op >= 0x7b && op <= 0x8f,
		op >= 0xb0 && op <= 0xcf:
		return 1, false
	case op == 0x02 || op == 0x05 || op == 0x08,
		op == 0x13 || op == 0x15 || op == 0x16 || op == 0x19 || op == 0x1a || op == 0x1c,
		op == 0x1f || op == 0x20 || op == 0x22 || op == 0x23 || op == 0x29,
		op >= 0x2d && op <= 0x3d,
		op >= 0x44 && op <= 0x6d,
		op >= 0x90 && op <= 0xaf,
		op >= 0xd0 && op <= 0xe2:
		return 2, false
	case op == 0x03 || op == 0x06 || op == 0x09,
		op == 0x14 || op == 0x17 || op == 0x1b,
		op >= 0x24 && op <= 0x26,
		op >= 0x2a && op <= 0x2c,
		(op >= 0x6e && op <= 0x72) || (op >= 0x74 && op <= 0x78):
		return 3, false
	case op == 0x18:
		return 5, false
	default:
		return 1, false
	}
}

func compileDexCode(code *dex.CodeItem) *compiledMethod {
	insns := code.Insns
	n := len(insns)
	pcToIP := make([]int32, n+1)
	for i := range pcToIP {
		pcToIP[i] = -1
	}
	decoded := make([]fastInsn, 0, n/2+3)

	for pc := 0; pc < n; {
		w, isPayload := dalvikInsnWidth(insns, pc)
		if isPayload || pc+w > n {
			if w <= 0 {
				w = 1
			}
			pc += w
			continue
		}
		ip := len(decoded)
		pcToIP[pc] = int32(ip)
		w0 := insns[pc]
		op := uint8(w0 & 0xff)
		in := fastInsn{op: op, pc: uint32(pc)}

		switch {
		case op == 0x01 || op == 0x04:
			in.op = 0x01
			in.regA = uint8((w0 >> 8) & 0xf)
			in.regB = uint8((w0 >> 12) & 0xf)
		case op == 0x07:
			in.regA = uint8((w0 >> 8) & 0xf)
			in.regB = uint8((w0 >> 12) & 0xf)
		case op == 0x02 || op == 0x05 || op == 0x08:
			in.op = 0x02
			in.regA = uint8(w0 >> 8)
			in.idx = insns[pc+1]
		case op == 0x03 || op == 0x06 || op == 0x09:
			in.op = 0x03
			in.idx = insns[pc+1]
			in.aux = insns[pc+2]
		case op == 0x0a || op == 0x0b:
			in.op = 0x0a
			in.regA = uint8(w0 >> 8)
		case op == 0x0c:
			in.regA = uint8(w0 >> 8)
		case op == 0x0d, op == 0x0f, op == 0x10, op == 0x11, op == 0x1d, op == 0x1e, op == 0x27:
			if op == 0x10 {
				in.op = 0x0f
			}
			in.regA = uint8(w0 >> 8)

		case op == 0x12:
			in.regA = uint8((w0 >> 8) & 0xf)
			in.imm = int32(int16(w0) >> 12)
		case op == 0x13:
			in.op = 0x12
			in.regA = uint8(w0 >> 8)
			in.imm = int32(int16(insns[pc+1]))
		case op == 0x14:
			in.op = 0x12
			in.regA = uint8(w0 >> 8)
			in.imm = int32(uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16))
		case op == 0x15:
			in.op = 0x12
			in.regA = uint8(w0 >> 8)
			in.imm = int32(uint32(insns[pc+1]) << 16)
		case op == 0x16:
			in.op = 0x12
			in.regA = uint8(w0 >> 8)
			in.imm = int32(int16(insns[pc+1]))
		case op == 0x17:
			in.op = 0x12
			in.regA = uint8(w0 >> 8)
			in.imm = int32(uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16))
		case op == 0x18:
			in.regA = uint8(w0 >> 8)
			in.imm = int32(uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16))
			in.idx = insns[pc+3]
			in.aux = insns[pc+4]
		case op == 0x19:
			in.regA = uint8(w0 >> 8)
			in.idx = insns[pc+1]
		case op == 0x1a:
			in.regA = uint8(w0 >> 8)
			in.imm = int32(insns[pc+1])
		case op == 0x1b:
			in.op = 0x1a
			in.regA = uint8(w0 >> 8)
			in.imm = int32(uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16))
		case op == 0x1c || op == 0x1f || op == 0x22:
			in.regA = uint8(w0 >> 8)
			in.idx = insns[pc+1]
		case op == 0x20 || op == 0x23:
			in.regA = uint8((w0 >> 8) & 0xf)
			in.regB = uint8((w0 >> 12) & 0xf)
			in.idx = insns[pc+1]
		case op == 0x21:
			in.regA = uint8((w0 >> 8) & 0xf)
			in.regB = uint8((w0 >> 12) & 0xf)
		case op == 0x24:
			argW := insns[pc+2]
			in.regA = uint8(argW & 0xf)
			in.regB = uint8((w0 >> 12) & 0xf)
			in.regC = uint8((argW >> 4) & 0xf)
			in.idx = insns[pc+1]
			in.aux = ((argW >> 8) & 0xf) | (((argW >> 12) & 0xf) << 8)
			in.imm = int32((w0 >> 8) & 0xf)
		case op == 0x25:
			in.regB = uint8(w0 >> 8)
			in.idx = insns[pc+1]
			in.aux = insns[pc+2]
		case op == 0x26 || op == 0x2b || op == 0x2c:
			in.regA = uint8(w0 >> 8)
			rel := int32(uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16))
			in.imm = int32(pc) + rel

		case op == 0x28:
			in.imm = int32(pc) + int32(int8(w0>>8))
		case op == 0x29:
			in.op = 0x28
			in.imm = int32(pc) + int32(int16(insns[pc+1]))
		case op == 0x2a:
			in.op = 0x28
			in.imm = int32(pc) + int32(uint32(insns[pc+1])|(uint32(insns[pc+2])<<16))

		case (op >= 0x2d && op <= 0x31) || (op >= 0x44 && op <= 0x51) || (op >= 0x90 && op <= 0xaf):
			in.regA = uint8(w0 >> 8)
			w1 := insns[pc+1]
			in.regB = uint8(w1 & 0xff)
			in.regC = uint8(w1 >> 8)

		case op >= 0x32 && op <= 0x37:
			in.regA = uint8((w0 >> 8) & 0xf)
			in.regB = uint8((w0 >> 12) & 0xf)
			in.imm = int32(pc) + int32(int16(insns[pc+1]))

		case op >= 0x38 && op <= 0x3d:
			in.regA = uint8(w0 >> 8)
			in.imm = int32(pc) + int32(int16(insns[pc+1]))

		case op >= 0x52 && op <= 0x58:
			if op != 0x54 {
				in.op = 0x52
			}
			in.regA = uint8((w0 >> 8) & 0xf)
			in.regB = uint8((w0 >> 12) & 0xf)
			in.idx = insns[pc+1]

		case op >= 0x59 && op <= 0x5f:
			if op != 0x5b {
				in.op = 0x59
			}
			in.regA = uint8((w0 >> 8) & 0xf)
			in.regB = uint8((w0 >> 12) & 0xf)
			in.idx = insns[pc+1]

		case op >= 0x60 && op <= 0x66:
			in.op = 0x60
			in.regA = uint8(w0 >> 8)
			in.idx = insns[pc+1]
		case op >= 0x67 && op <= 0x6d:
			in.op = 0x67
			in.regA = uint8(w0 >> 8)
			in.idx = insns[pc+1]

		case op >= 0x6e && op <= 0x72:
			argW := insns[pc+2]
			in.regA = uint8(argW & 0xf)
			in.regB = uint8((w0 >> 12) & 0xf)
			in.regC = uint8((argW >> 4) & 0xf)
			in.idx = insns[pc+1]
			in.aux = ((argW >> 8) & 0xf) | (((argW >> 12) & 0xf) << 8)
			in.imm = int32((w0 >> 8) & 0xf)

		case op >= 0x74 && op <= 0x78:
			in.regB = uint8(w0 >> 8)
			in.idx = insns[pc+1]
			in.aux = insns[pc+2]

		case (op >= 0x7b && op <= 0x8f) || (op >= 0xb0 && op <= 0xcf):
			in.regA = uint8((w0 >> 8) & 0xf)
			in.regB = uint8((w0 >> 12) & 0xf)

		case op >= 0xd0 && op <= 0xd7:
			in.regA = uint8((w0 >> 8) & 0xf)
			in.regB = uint8((w0 >> 12) & 0xf)
			in.imm = int32(int16(insns[pc+1]))

		case op >= 0xd8 && op <= 0xe2:
			in.regA = uint8(w0 >> 8)
			w1 := insns[pc+1]
			in.regB = uint8(w1 & 0xff)
			in.imm = int32(int8(w1 >> 8))
		}

		decoded = append(decoded, in)
		pc += w
	}

	sentinelIP := len(decoded)
	decoded = append(decoded, fastInsn{op: opSentinelEnd, pc: uint32(n)})
	pcToIP[n] = int32(sentinelIP)

	hasPureCppLoop := false
	for i := 0; i < sentinelIP; i++ {
		op := decoded[i].op
		if op == 0x28 || (op >= 0x32 && op <= 0x3d) {
			targetPC := int(decoded[i].imm)
			targetIP := sentinelIP
			if targetPC >= 0 && targetPC <= n && pcToIP[targetPC] >= 0 {
				targetIP = int(pcToIP[targetPC])
			}
			decoded[i].imm = int32(targetIP)
			if targetIP <= i && int(code.RegistersSize) <= 64 {
				pure := true
				for k := targetIP; k <= i; k++ {
					rawOp := byte(insns[decoded[k].pc] & 0xff)
					if cppOpWidth[rawOp] == 0 {
						pure = false
						break
					}
				}
				if pure {
					hasPureCppLoop = true
				}
			}
		}
	}

	argBase := int(code.RegistersSize) - int(code.InsSize)
	if argBase < 0 {
		argBase = 0
	}
	return &compiledMethod{
		ins:            decoded,
		pcToIP:         pcToIP,
		nRegs:          code.RegistersSize,
		argBase:        uint16(argBase),
		hasPureCppLoop: hasPureCppLoop,
	}
}

func isInlineSafeInsn(op uint8) bool {
	switch {
	case op == 0x00 || op == 0x01 || op == 0x07 || op == 0x0a || op == 0x0c:
		return true
	case op == 0x0e || op == 0x0f || op == 0x11 || op == opSentinelEnd:
		return true
	case op == 0x12 || op == 0x18 || op == 0x19 || op == 0x1a || op == 0x1c:
		return true
	case op >= 0x1f && op <= 0x23:
		return true
	case op == 0x28 || (op >= 0x2d && op <= 0x3d):
		return true
	case op == 0x52 || op == 0x54 || op == 0x59 || op == 0x5b || op == 0x60 || op == 0x67:
		return true
	case op == 0x6e || op == 0x70 || op == 0x71:
		return true
	case op >= 0x7b && op <= 0xe2:
		return true
	}
	return false
}

func isInlineEligible(callee *Method, callerDex *dex.File) (*compiledMethod, bool) {
	if callee == nil || !callee.canFastCall || callee.Dex != callerDex || callee.Dex == nil {
		return nil, false
	}
	if callee.Class == nil || atomic.LoadInt32(&callee.Class.InitState) != 2 {
		return nil, false
	}
	if callee.Code == nil || len(callee.Code.Tries) > 0 {
		return nil, false
	}
	cm := ensureCompiled(callee)
	if len(cm.ins) > 20 || cm.nRegs > 32 {
		return nil, false
	}
	for _, in := range cm.ins {
		if !isInlineSafeInsn(in.op) {
			return nil, false
		}
	}
	return cm, true
}

// insnWrittenReg returns (reg, true) if in writes to a destination register.
func insnWrittenReg(in fastInsn) (uint8, bool) {
	op := in.op
	switch {
	case op == 0x00 || op == 0x0e || op == 0x0f || op == 0x11 || op == opSentinelEnd ||
		op == 0x1f || op == 0x28 || (op >= 0x32 && op <= 0x3d) ||
		op == 0x59 || op == 0x5b || op == 0x67 ||
		op == 0x6e || op == 0x70 || op == 0x71 ||
		op == opVirtGuardSubst || op == opInlineVirtGuard || op == opInlineJumpNoStep ||
		op == opInlineRetVoid || op == opInlineRetPrim || op == opInlineRetObj ||
		op == opNullCheckOnly:
		return 0, false
	default:
		return in.regA, true
	}
}

// canZeroCopySubst checks whether a straight-line (branch-free) callee never mutates its
// incoming parameter registers [argBase..nRegs) and defines every local [0..argBase) before reading it.
func canZeroCopySubst(cm *compiledMethod, copyCnt uint8) bool {
	if int(cm.argBase)+int(copyCnt) < int(cm.nRegs) {
		return false
	}
	bodyLen := len(cm.ins) - 1
	var defined uint32
	checkRead := func(r uint8) bool {
		if r < uint8(cm.argBase) {
			return (defined & (1 << r)) != 0
		}
		return true
	}
	for i := 0; i < bodyLen; i++ {
		in := cm.ins[i]
		op := in.op
		// Disallow internal branches so single-exit fallthrough & def-before-use are trivial
		if op == 0x28 || (op >= 0x32 && op <= 0x3d) {
			return false
		}
		if (op == 0x0e || op == 0x0f || op == 0x11) && i != bodyLen-1 {
			return false
		}
		// Check read operands before marking written register
		switch {
		case op == 0x01 || op == 0x07 || op == 0x20 || op == 0x21 || op == 0x23 ||
			(op >= 0x7b && op <= 0x8f) || (op >= 0xd0 && op <= 0xe2) || op == 0x52 || op == 0x54:
			if !checkRead(in.regB) {
				return false
			}
		case op >= 0xb0 && op <= 0xcf:
			if !checkRead(in.regA) || !checkRead(in.regB) {
				return false
			}
		case (op >= 0x2d && op <= 0x31) || (op >= 0x90 && op <= 0xaf):
			if !checkRead(in.regB) || !checkRead(in.regC) {
				return false
			}
		case op == 0x59 || op == 0x5b:
			if !checkRead(in.regA) || !checkRead(in.regB) {
				return false
			}
		case op == 0x0f || op == 0x11 || op == 0x1f || op == 0x67:
			if !checkRead(in.regA) {
				return false
			}
		case op == 0x6e || op == 0x70 || op == 0x71:
			cnt := in.regB
			if cnt >= 1 && !checkRead(in.regA) {
				return false
			}
			if cnt >= 2 && !checkRead(in.regC) {
				return false
			}
			if cnt >= 3 && !checkRead(uint8(in.aux&0xff)) {
				return false
			}
			if cnt >= 4 && !checkRead(uint8(in.aux>>8)) {
				return false
			}
			if cnt >= 5 && !checkRead(uint8(in.imm)) {
				return false
			}
		}
		if w, ok := insnWrittenReg(in); ok {
			if w >= uint8(cm.argBase) {
				return false // mutates parameter register!
			}
			defined |= 1 << w
		}
	}
	return true
}

func remapInsnRegs(in fastInsn, rmap []uint8) fastInsn {
	op := in.op
	switch {
	case op == 0x00 || op == 0x0e || op == opSentinelEnd || op == 0x28:
		return in
	case op == 0x01 || op == 0x07 || op == 0x20 || op == 0x21 || op == 0x23 ||
		(op >= 0x32 && op <= 0x37) || op == 0x52 || op == 0x54 || op == 0x59 || op == 0x5b ||
		op == opIGetPrimQuick || op == opIGetRefQuick || op == opIPutPrimQuick || op == opIPutRefQuick ||
		(op >= 0x7b && op <= 0x8f) || (op >= 0xb0 && op <= 0xe2):
		in.regA = rmap[in.regA]
		in.regB = rmap[in.regB]
	case op == 0x0a || op == 0x0c || op == 0x0f || op == 0x11 || op == 0x12 || op == 0x18 || op == 0x19 ||
		op == 0x1a || op == 0x1c || op == 0x1f || op == 0x22 || (op >= 0x38 && op <= 0x3d) ||
		op == 0x60 || op == 0x67 || op == opNullCheckOnly || op == opVirtGuardSubst:
		in.regA = rmap[in.regA]
	case (op >= 0x2d && op <= 0x31) || (op >= 0x90 && op <= 0xaf):
		in.regA = rmap[in.regA]
		in.regB = rmap[in.regB]
		in.regC = rmap[in.regC]
	case op == 0x6e || op == 0x70 || op == 0x71:
		cnt := in.regB
		if cnt >= 1 {
			in.regA = rmap[in.regA]
		}
		if cnt >= 2 {
			in.regC = rmap[in.regC]
		}
		a2 := uint8(in.aux & 0xff)
		a3 := uint8(in.aux >> 8)
		if cnt >= 3 {
			a2 = rmap[a2]
		}
		if cnt >= 4 {
			a3 = rmap[a3]
		}
		in.aux = uint16(a2) | (uint16(a3) << 8)
		if cnt >= 5 {
			in.imm = int32(rmap[uint8(in.imm)])
		}
	}
	return in
}

func buildIdentityRegMap(n int) []uint8 {
	m := make([]uint8, n)
	for i := range m {
		m[i] = uint8(i)
	}
	return m
}

func quickenFieldOp(in fastInsn, dc *dexCache) fastInsn {
	if dc == nil || int(in.idx) >= len(dc.fields) {
		return in
	}
	rf := &dc.fields[in.idx]
	switch in.op {
	case 0x52:
		if rf.primSlot >= 0 {
			in.op = opIGetPrimQuick
			in.aux = uint16(rf.primSlot)
		}
	case 0x54:
		if rf.refSlot >= 0 {
			in.op = opIGetRefQuick
			in.aux = uint16(rf.refSlot)
		}
	case 0x59:
		if rf.primSlot >= 0 {
			in.op = opIPutPrimQuick
			in.aux = uint16(rf.primSlot)
		}
	case 0x5b:
		if rf.refSlot >= 0 {
			in.op = opIPutRefQuick
			in.aux = uint16(rf.refSlot)
		}
	}
	return in
}

// compileTier2 produces a profile-guided Tier-2 instruction stream featuring:
//   - Direct slot-quickened field ops (`opIGetPrimQuick`..`opIPutRefQuick`)
//   - Zero-copy parameter-substituted 2-level method inlining
//   - Intra-block `new-instance` non-null provenance elimination
//   - `return` + `move-result` register fusion
//   - Zero-overhead basic-block step accounting (`in.regC` on block terminators)
func (v *VM) compileTier2(m *Method, t1 *compiledMethod, dc *dexCache) *compiledMethod {
	if (m.Dex != nil && dc == nil) || m.Code == nil || len(m.Code.Tries) > 0 || t1.nRegs > 160 {
		return nil
	}
	gen := atomic.LoadUint32(&v.overrideGen)
	var inlines []inlineMeta

	var emitStream func(src []fastInsn, rmap []uint8, depth int, curScratch int, initNonNull *[256]bool) (out []fastInsn, oldToNew []int32, peakRegs int, extraSteps uint8)
	emitStream = func(src []fastInsn, rmap []uint8, depth int, curScratch int, initNonNull *[256]bool) ([]fastInsn, []int32, int, uint8) {
		n := len(src)
		bodyLen := n - 1
		out := make([]fastInsn, 0, n*2)
		oldToNew := make([]int32, n+1)

		// Mark branch targets in src so basic-block non-null tracking and move-result fusion stay sound
		isTarget := make([]bool, n+1)
		for i := 0; i < bodyLen; i++ {
			op := src[i].op
			if op == 0x28 || (op >= 0x32 && op <= 0x3d) {
				t := int(src[i].imm)
				if t >= 0 && t <= n {
					isTarget[t] = true
				}
			}
		}

		type patch struct {
			outIdx  int
			oldTarg int
		}
		var branchPatches []patch
		peak := curScratch
		var nonNull [256]bool
		if initNonNull != nil {
			nonNull = *initNonNull
		}
		var pendingSteps uint8
		bbStart := 0

		flushStepsOntoTerminator := func(in *fastInsn) {
			if pendingSteps > 0 {
				sum := uint16(in.regC) + uint16(pendingSteps)
				if sum <= 255 {
					in.regC = uint8(sum)
					pendingSteps = 0
				}
			}
		}

		for i := 0; i < bodyLen; i++ {
			if isTarget[i] {
				clear(nonNull[:])
				bbStart = len(out)
			}
			oldToNew[i] = int32(len(out))
			in := remapInsnRegs(src[i], rmap)
			in = quickenFieldOp(in, dc)

			// Attempt profile-guided inlining up to depth 2
			if depth < 2 && dc != nil && m.Dex != nil && (in.op == 0x70 || in.op == 0x71 || in.op == 0x6e) && int(in.idx) < len(dc.methods) {
				rm := &dc.methods[in.idx]
				var callee *Method
				var guardCls *Class
				isVirt := false
				if in.op == 0x70 || in.op == 0x71 {
					if rm.overrideGen == gen && rm.directTarget != nil {
						callee = rm.directTarget
					} else {
						mid := &m.Dex.Methods[in.idx]
						callee = v.LookupDirectOrStatic(mid.Class, mid.Name, mid.Descriptor)
					}
				} else if in.op == 0x6e && rm.icGen == gen && rm.icCls0 != nil && rm.icCls1 == nil && rm.icMeth0 != nil {
					callee = rm.icMeth0
					guardCls = rm.icCls0
					isVirt = true
				}

				if ccm, ok := isInlineEligible(callee, m.Dex); ok && callee != m {
					callerArgs := [5]uint8{
						in.regA,
						in.regC,
						uint8(in.aux & 0xff),
						uint8(in.aux >> 8),
						uint8(in.imm),
					}

					// Fast Path A: Zero-copy parameter-substituted straight-line callee!
					if canZeroCopySubst(ccm, in.regB) && curScratch+int(ccm.argBase) <= 248 {
						childMap := make([]uint8, ccm.nRegs)
						for r := uint16(0); r < ccm.argBase; r++ {
							childMap[r] = uint8(curScratch) + uint8(r)
						}
						for r := ccm.argBase; r < ccm.nRegs; r++ {
							childMap[r] = callerArgs[r-ccm.argBase]
						}
						nextScratch := curScratch + int(ccm.argBase)
						if nextScratch > peak {
							peak = nextScratch
						}

						var guardMetaIdx uint16
						var hoistedGuards []fastInsn
						var hoistedConsts []fastInsn
						if isVirt {
							// Speculative Type-Guard Hoisting: fold immediately preceding check-cast / instance-of
							// on the same receiver register into opVirtGuardSubst, preserving originals in fallback!
							willFuseMoveRes := false
							var moveResDst uint8
							if len(ccm.ins) >= 2 {
								tailOp := ccm.ins[len(ccm.ins)-2].op
								if (tailOp == 0x0f || tailOp == 0x11) && i+1 < bodyLen && !isTarget[i+1] && (src[i+1].op == 0x0a || src[i+1].op == 0x0c) {
									willFuseMoveRes = true
									moveResDst = rmap[src[i+1].regA]
								}
							}
							resolveTypeIdx := func(tIdx uint16) *Class {
								var tc *Class
								if int(tIdx) < len(dc.types) {
									tc = dc.types[tIdx]
								}
								if tc == nil && int(tIdx) < len(m.Dex.Types) {
									tc = v.ResolveClassInScope(dc.classScope(), m.Dex.Types[tIdx])
									if int(tIdx) < len(dc.types) {
										dc.types[tIdx] = tc
									}
								}
								return tc
							}
							isCallArg := func(r uint8) bool {
								for ai := uint8(0); ai < in.regB && ai < 5; ai++ {
									if callerArgs[ai] == r {
										return true
									}
								}
								return false
							}
							var fastSkipped uint16
							for len(out) > bbStart && len(hoistedGuards) < 4 {
								prev := out[len(out)-1]
								if prev.op == 0x1f && prev.regA == in.regA {
									tc := resolveTypeIdx(prev.idx)
									if tc != nil && v.IsAssignableFrom(guardCls, tc) {
										hoistedGuards = append(hoistedGuards, prev)
										out = out[:len(out)-1]
										fastSkipped++
										continue
									}
								} else if prev.op == 0x20 && prev.regB == in.regA && prev.regA != in.regA && !isCallArg(prev.regA) {
									tc := resolveTypeIdx(prev.idx)
									if tc != nil {
										hoistedGuards = append(hoistedGuards, prev)
										out = out[:len(out)-1]
										if willFuseMoveRes && moveResDst == prev.regA {
											fastSkipped++
										} else {
											bit := int32(0)
											if v.IsAssignableFrom(guardCls, tc) {
												bit = 1
											}
											hoistedConsts = append(hoistedConsts, fastInsn{op: 0x12, regA: prev.regA, imm: bit, pc: prev.pc})
										}
										continue
									}
								}
								break
							}
							// Reverse hoistedGuards & hoistedConsts back to program order and clamp oldToNew
							for l, r := 0, len(hoistedGuards)-1; l < r; l, r = l+1, r-1 {
								hoistedGuards[l], hoistedGuards[r] = hoistedGuards[r], hoistedGuards[l]
							}
							for l, r := 0, len(hoistedConsts)-1; l < r; l, r = l+1, r-1 {
								hoistedConsts[l], hoistedConsts[r] = hoistedConsts[r], hoistedConsts[l]
							}
							if len(hoistedGuards) > 0 {
								clampVal := int32(len(out))
								for oi := 0; oi <= i; oi++ {
									if oldToNew[oi] > clampVal {
										oldToNew[oi] = clampVal
									}
								}
							}

							guardMetaIdx = uint16(len(inlines))
							inlines = append(inlines, inlineMeta{guardCls: guardCls})
							gPC := in.pc
							if len(hoistedGuards) > 0 {
								gPC = hoistedGuards[0].pc
							}
							gInsn := fastInsn{op: opVirtGuardSubst, regA: in.regA, idx: guardMetaIdx, aux: fastSkipped, pc: gPC}
							flushStepsOntoTerminator(&gInsn)
							out = append(out, gInsn)
							out = append(out, hoistedConsts...)
							nonNull[in.regA] = true
						} else if in.op == 0x70 {
							if nonNull[in.regA] && v.MaxSteps == 0 {
								pendingSteps++ // invoke-direct step batched!
							} else {
								nc := fastInsn{op: opNullCheckOnly, regA: in.regA, aux: in.idx, pc: in.pc}
								flushStepsOntoTerminator(&nc)
								out = append(out, nc)
								nonNull[in.regA] = true
							}
						} else {
							if v.MaxSteps == 0 {
								pendingSteps++
							} else {
								out = append(out, fastInsn{op: 0x00, pc: in.pc})
							}
						}

						childOut, _, childPeak, childExtra := emitStream(ccm.ins, childMap, depth+1, nextScratch, &nonNull)
						if childPeak > peak {
							peak = childPeak
						}
						pendingSteps += childExtra

						// Inspect sole trailing return of straight-line childOut
						nChild := len(childOut)
						fusedMoveResult := false
						if nChild > 0 {
							last := childOut[nChild-1]
							switch last.op {
							case 0x0e: // return-void -> drop completely when MaxSteps == 0!
								if v.MaxSteps == 0 {
									childOut = childOut[:nChild-1]
									pendingSteps++
								} else {
									childOut[nChild-1] = fastInsn{op: 0x00, pc: last.pc}
								}
							case 0x0f, 0x11: // return vRet -> fuse with following move-result if present!
								if i+1 < bodyLen && !isTarget[i+1] && (src[i+1].op == 0x0a || src[i+1].op == 0x0c) {
									dstReg := rmap[src[i+1].regA]
									retReg := last.regA
									// If preceding ALU/iget instruction wrote retReg, redirect it straight into dstReg!
									// On the virtual-guard fast path, childOut[0] is opVirtGuardSubst (not a real write), so never redirect on isVirt.
									// Nested virtual inlining introduces guard/skip/fallback blocks, making
									// childOut[nChild-2] live on only one path; restrict redirect to straight-line childOut.
									straight := true
									for ci := 0; ci < nChild-1; ci++ {
										cop := childOut[ci].op
										if cop == 0x28 || (cop >= 0x32 && cop <= 0x3d) ||
											cop == opVirtGuardSubst || cop == opInlineVirtGuard ||
											cop == opInlineJumpNoStep || cop == opInlineRetVoid ||
											cop == opInlineRetPrim || cop == opInlineRetObj {
											straight = false
											break
										}
									}
									if straight && nChild >= 2 && dstReg != retReg && !isVirt {
										if wPrev, okPrev := insnWrittenReg(childOut[nChild-2]); okPrev && wPrev == retReg &&
											!(childOut[nChild-2].op >= 0xb0 && childOut[nChild-2].op <= 0xcf) {
											childOut[nChild-2].regA = dstReg
											if v.MaxSteps == 0 {
												childOut = childOut[:nChild-1]
												pendingSteps += 2 // return + move-result!
											} else {
												childOut[nChild-1] = fastInsn{op: 0x00, pc: last.pc}
												childOut = append(childOut, fastInsn{op: 0x00, pc: src[i+1].pc})
											}
											fusedMoveResult = true
											nonNull[dstReg] = false
										}
									}
									if !fusedMoveResult {
										mvOp := uint8(0x01)
										if last.op == 0x11 {
											mvOp = 0x07
										}
										childOut[nChild-1] = fastInsn{op: mvOp, regA: dstReg, regB: retReg, pc: last.pc}
										if v.MaxSteps == 0 {
											pendingSteps++ // 1 move replaced return + move-result (2 steps -> 1 + 1)
										} else {
											childOut = append(childOut, fastInsn{op: 0x00, pc: src[i+1].pc})
										}
										fusedMoveResult = true
										nonNull[dstReg] = false
									}
								} else {
									retOp := opInlineRetPrim
									if last.op == 0x11 {
										retOp = opInlineRetObj
									}
									childOut[nChild-1] = fastInsn{op: retOp, regA: last.regA, imm: int32(nChild), pc: last.pc}
								}
							}
						}

						childBaseIP := len(out)
						for ci := range childOut {
							cop := childOut[ci].op
							if cop == opVirtGuardSubst || cop == opInlineVirtGuard {
								inlines[childOut[ci].idx].fallbackIP += int32(childBaseIP)
							} else if cop == 0x28 || (cop >= 0x32 && cop <= 0x3d) || cop == opInlineJumpNoStep || cop == opInlineRetVoid ||
								cop == opInlineRetPrim || cop == opInlineRetObj {
								childOut[ci].imm += int32(childBaseIP)
							}
						}
						out = append(out, childOut...)

						if isVirt {
							// Flush pendingSteps BEFORE jumping over fallback so inline path and fallback path agree!
							skipInsn := fastInsn{op: opInlineJumpNoStep, pc: in.pc}
							flushStepsOntoTerminator(&skipInsn)
							skipIdx := len(out)
							out = append(out, skipInsn)

							inlines[guardMetaIdx].fallbackIP = int32(len(out))
							out = append(out, hoistedGuards...)
							out = append(out, in)
							if fusedMoveResult {
								mvRes := remapInsnRegs(src[i+1], rmap)
								out = append(out, mvRes)
							}
							out[skipIdx].imm = int32(len(out))
						}
						if fusedMoveResult {
							oldToNew[i+1] = int32(len(out) - 1)
							i++ // skip consumed move-result!
						}
						bbStart = len(out)
						continue
					}

					// Fallback Path B: General copy-based inlining for branching/param-mutating callees
					if curScratch+int(ccm.nRegs) <= 248 {
						sb := uint8(curScratch)
						nextScratch := curScratch + int(ccm.nRegs)
						if nextScratch > peak {
							peak = nextScratch
						}
						copyCnt := in.regB
						if int(ccm.argBase)+int(copyCnt) > int(ccm.nRegs) {
							copyCnt = uint8(int(ccm.nRegs) - int(ccm.argBase))
						}
						meta := inlineMeta{
							guardCls:    guardCls,
							scratchBase: sb,
							argBase:     uint8(ccm.argBase),
							nRegs:       uint8(ccm.nRegs),
							copyCnt:     copyCnt,
							args:        callerArgs,
						}
						metaIdx := uint16(len(inlines))
						inlines = append(inlines, meta)

						if isVirt {
							out = append(out, fastInsn{op: opInlineVirtGuard, regA: in.regA, idx: metaIdx, pc: in.pc})
						} else if in.op == 0x70 {
							out = append(out, fastInsn{op: opInlineDirectEnter, regA: in.regA, idx: metaIdx, aux: in.idx, pc: in.pc})
						} else {
							out = append(out, fastInsn{op: opInlineStaticEnter, idx: metaIdx, pc: in.pc})
						}

						childMap := make([]uint8, ccm.nRegs)
						for r := uint16(0); r < ccm.nRegs; r++ {
							childMap[r] = sb + uint8(r)
						}
						childOut, _, childPeak, childExtra := emitStream(ccm.ins, childMap, depth+1, nextScratch, nil)
						if childPeak > peak {
							peak = childPeak
						}
						pendingSteps += childExtra

						childBaseIP := len(out)
						var retFixups []int
						for ci := range childOut {
							cop := childOut[ci].op
							switch {
							case cop == 0x28 || (cop >= 0x32 && cop <= 0x3d) ||
								cop == opInlineRetVoid || cop == opInlineRetPrim || cop == opInlineRetObj || cop == opInlineJumpNoStep:
								childOut[ci].imm += int32(childBaseIP)
							case cop == opInlineVirtGuard || cop == opVirtGuardSubst:
								inlines[childOut[ci].idx].fallbackIP += int32(childBaseIP)
							case cop == 0x0e:
								childOut[ci].op = opInlineRetVoid
								retFixups = append(retFixups, childBaseIP+ci)
							case cop == 0x0f:
								childOut[ci].op = opInlineRetPrim
								retFixups = append(retFixups, childBaseIP+ci)
							case cop == 0x11:
								childOut[ci].op = opInlineRetObj
								retFixups = append(retFixups, childBaseIP+ci)
							case cop == opSentinelEnd:
								childOut[ci].op = opInlineJumpNoStep
								retFixups = append(retFixups, childBaseIP+ci)
							}
						}
						out = append(out, childOut...)

						if isVirt {
							skipIdx := len(out)
							out = append(out, fastInsn{op: opInlineJumpNoStep, pc: in.pc})
							inlines[metaIdx].fallbackIP = int32(len(out))
							out = append(out, in)
							endIP := int32(len(out))
							out[skipIdx].imm = endIP
							for _, rfi := range retFixups {
								out[rfi].imm = endIP
							}
						} else {
							endIP := int32(len(out))
							for _, rfi := range retFixups {
								out[rfi].imm = endIP
							}
						}
						clear(nonNull[:])
						bbStart = len(out)
						continue
					}
				}
			}

			// Track intra-block non-null provenance
			if w, ok := insnWrittenReg(in); ok {
				nonNull[w] = (in.op == 0x22 || in.op == 0x23 || in.op == 0x1a || in.op == 0x1c)
			} else if in.op == opIGetPrimQuick || in.op == opIGetRefQuick || in.op == opIPutPrimQuick || in.op == opIPutRefQuick ||
				in.op == 0x52 || in.op == 0x54 || in.op == 0x59 || in.op == 0x5b {
				nonNull[in.regB] = true
			}

			isBr := in.op == 0x28 || (in.op >= 0x32 && in.op <= 0x3d)
			if isBr {
				flushStepsOntoTerminator(&in)
				branchPatches = append(branchPatches, patch{outIdx: len(out), oldTarg: int(in.imm)})
			} else if in.op == 0x0e || in.op == 0x0f || in.op == 0x11 {
				flushStepsOntoTerminator(&in)
			}
			out = append(out, in)
			if isBr {
				bbStart = len(out)
			}
		}

		oldToNew[bodyLen] = int32(len(out))
		if depth == 0 {
			sent := src[bodyLen]
			flushStepsOntoTerminator(&sent)
			out = append(out, sent)
		}
		oldToNew[n] = int32(len(out))

		for _, bp := range branchPatches {
			ot := bp.oldTarg
			if ot < 0 {
				ot = 0
			} else if ot > bodyLen {
				ot = bodyLen
			}
			out[bp.outIdx].imm = oldToNew[ot]
		}
		return out, oldToNew, peak, pendingSteps
	}

	outIns, oldToNew, peakRegs, _ := emitStream(t1.ins, buildIdentityRegMap(int(t1.nRegs)), 0, int(t1.nRegs), nil)
	outIns, oldToNew = fuseTier2Peepholes(outIns, oldToNew, dc, inlines)
	newPCToIP := make([]int32, len(t1.pcToIP))
	for pc, oldIP := range t1.pcToIP {
		if oldIP >= 0 && int(oldIP) < len(oldToNew) {
			newPCToIP[pc] = oldToNew[oldIP]
		} else {
			newPCToIP[pc] = -1
		}
	}

	var maxLin uint32 = 16
	for _, fi := range outIns {
		maxLin += 2 + uint32(fi.regC)
		if fi.op == opVirtGuardSubst {
			maxLin += uint32(fi.aux)
		}
	}
	return &compiledMethod{
		ins:            outIns,
		pcToIP:         newPCToIP,
		inlines:        inlines,
		ownerVM:        v,
		compiledGen:    gen,
		maxLinearSteps: maxLin,
		nRegs:          uint16(peakRegs),
		argBase:        t1.argBase,
		hasPureCppLoop: t1.hasPureCppLoop,
	}
}

func fuseTier2Peepholes(ins []fastInsn, oldToNew []int32, dc *dexCache, inlines []inlineMeta) ([]fastInsn, []int32) {
	n := len(ins)
	if n <= 2 {
		return ins, oldToNew
	}
	isTarg := make([]bool, n+1)
	for i := range ins {
		op := ins[i].op
		if op == 0x28 || (op >= 0x32 && op <= 0x3d) ||
			op == opInlineRetVoid || op == opInlineRetPrim || op == opInlineRetObj || op == opInlineJumpNoStep {
			t := int(ins[i].imm)
			if t >= 0 && t <= n {
				isTarg[t] = true
			}
		} else if op == opVirtGuardSubst || op == opInlineVirtGuard {
			fb := int(inlines[ins[i].idx].fallbackIP)
			if fb >= 0 && fb <= n {
				isTarg[fb] = true
			}
		}
	}
	for _, mapped := range oldToNew {
		if mapped >= 0 && int(mapped) <= n {
			isTarg[mapped] = true
		}
	}

	remapIP := make([]int32, n+1)
	fused := make([]fastInsn, 0, n)
	for i := 0; i < n; i++ {
		remapIP[i] = int32(len(fused))
		cur := ins[i]
		// Quicken new-instance when type is resolved & initialized
		if cur.op == 0x22 && dc != nil && int(cur.idx) < len(dc.types) {
			if cls := dc.types[cur.idx]; cls != nil && atomic.LoadInt32(&cls.InitState) == classInitialized {
				cur.op = opNewInstanceFast
			}
		}
		if i+1 < n && !isTarg[i+1] {
			nxt := ins[i+1]
			if cur.op == opIPutPrimQuick && nxt.op == opIPutPrimQuick &&
				cur.regB == nxt.regB && cur.aux < 256 && nxt.aux < 256 {
				fused = append(fused, fastInsn{
					op:   opIPutPrimQuick2,
					regA: cur.regA,
					regB: cur.regB,
					regC: nxt.regA,
					idx:  cur.idx,
					aux:  cur.aux | (nxt.aux << 8),
					pc:   cur.pc,
				})
				remapIP[i+1] = int32(len(fused) - 1)
				i++
				continue
			}
			if cur.op == opIPutRefQuick && nxt.op == opIPutRefQuick &&
				cur.regB == nxt.regB && cur.aux < 256 && nxt.aux < 256 {
				fused = append(fused, fastInsn{
					op:   opIPutRefQuick2,
					regA: cur.regA,
					regB: cur.regB,
					regC: nxt.regA,
					idx:  cur.idx,
					aux:  cur.aux | (nxt.aux << 8),
					pc:   cur.pc,
				})
				remapIP[i+1] = int32(len(fused) - 1)
				i++
				continue
			}
			if cur.op == opIGetPrimQuick && nxt.op == opIGetPrimQuick &&
				cur.regB == nxt.regB && cur.regA != cur.regB && cur.regA != nxt.regA &&
				cur.aux < 256 && nxt.aux < 256 {
				fused = append(fused, fastInsn{
					op:   opIGetPrimQuick2,
					regA: cur.regA,
					regB: cur.regB,
					regC: nxt.regA,
					idx:  cur.idx,
					aux:  cur.aux | (nxt.aux << 8),
					pc:   cur.pc,
				})
				remapIP[i+1] = int32(len(fused) - 1)
				i++
				continue
			}
		}
		fused = append(fused, cur)
	}
	remapIP[n] = int32(len(fused))

	for i := range fused {
		op := fused[i].op
		if op == 0x28 || (op >= 0x32 && op <= 0x3d) ||
			op == opInlineRetVoid || op == opInlineRetPrim || op == opInlineRetObj || op == opInlineJumpNoStep {
			ot := int(fused[i].imm)
			if ot >= 0 && ot <= n {
				fused[i].imm = remapIP[ot]
			}
		} else if op == opVirtGuardSubst || op == opInlineVirtGuard {
			fb := int(inlines[fused[i].idx].fallbackIP)
			if fb >= 0 && fb <= n {
				inlines[fused[i].idx].fallbackIP = remapIP[fb]
			}
		}
	}
	newOldToNew := make([]int32, len(oldToNew))
	for k, v := range oldToNew {
		if v >= 0 && int(v) <= n {
			newOldToNew[k] = remapIP[v]
		} else {
			newOldToNew[k] = v
		}
	}
	return fused, newOldToNew
}

// runTier2Hot executes pure Tier-2 bytecode in a zero-call leaf function (regBase == 0)
// so Go's SSA compiler allocates zero call-clobbered stack spills in hot loops.
func runTier2Hot(
	cm *compiledMethod,
	dc *dexCache,
	regIPtr *[fastRegCap + 256]int64,
	regRPtr *[fastRegCap + 256]*Object,
	gilWaiters *int32,
	startIP int,
	initResI int64,
	initResR *Object,
	remSteps uint64,
) (outIP int, resI int64, resR *Object, steps uint64, status uint8) {
	var ri [32]int64
	var rr [32]*Object
	nLocs := int(cm.nRegs)
	copy(ri[:nLocs], regIPtr[:nLocs])
	copy(rr[:nLocs], regRPtr[:nLocs])
	insPtr := unsafe.Pointer(&cm.ins[0])
	inlines := cm.inlines
	var dcStrings []*Object
	var dcTypes []*Class
	var dcFields []resolvedField
	if dc != nil {
		dcStrings = dc.strings
		dcTypes = dc.types
		dcFields = dc.fields
	}
	ip := startIP
	resI = initResI
	resR = initResR
	safeLimit := remSteps - uint64(cm.maxLinearSteps)

	for {
		in := *(*fastInsn)(unsafe.Add(insPtr, uintptr(ip)*16))
		steps++

		switch in.op {
		case 0x00:
			ip++
		case 0x01:
			ri[in.regA&31] = ri[in.regB&31]
			if rr[in.regA&31] != rr[in.regB&31] {
				rr[in.regA&31] = rr[in.regB&31]
			}
			ip++
		case 0x07:
			rr[in.regA&31] = rr[in.regB&31]
			ri[in.regA&31] = 0
			ip++
		case 0x0a:
			ri[in.regA&31] = resI
			if rr[in.regA&31] != resR {
				rr[in.regA&31] = resR
			}
			ip++
		case 0x0c:
			rr[in.regA&31] = resR
			ri[in.regA&31] = 0
			ip++

		case 0x0e:
			steps += uint64(in.regC)
			return ip, 0, nil, steps, 1
		case 0x0f:
			steps += uint64(in.regC)
			return ip, ri[in.regA&31], rr[in.regA&31], steps, 2
		case 0x11:
			steps += uint64(in.regC)
			return ip, 0, rr[in.regA&31], steps, 2
		case opSentinelEnd:
			steps += uint64(in.regC) - 1
			return ip, 0, nil, steps, 1

		case 0x12:
			ri[in.regA&31] = int64(in.imm)
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			ip++
		case 0x1a:
			if uint32(in.imm) >= uint32(len(dcStrings)) {
				steps--
				copy(regIPtr[:nLocs], ri[:nLocs])
				copy(regRPtr[:nLocs], rr[:nLocs])
				return ip, resI, resR, steps, 0
			}
			so := dcStrings[in.imm]
			if so == nil {
				steps--
				copy(regIPtr[:nLocs], ri[:nLocs])
				copy(regRPtr[:nLocs], rr[:nLocs])
				return ip, resI, resR, steps, 0
			}
			if rr[in.regA&31] != so {
				rr[in.regA&31] = so
			}
			ri[in.regA&31] = 0
			ip++

		case 0x1f: // check-cast (inline O(1) Supers array check!)
			obj := rr[in.regA&31]
			if obj != nil {
				if int(in.idx) >= len(dcTypes) {
					steps--
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return ip, resI, resR, steps, 0
				}
				target := dcTypes[in.idx]
				if target == nil {
					steps--
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return ip, resI, resR, steps, 0
				}
				if obj.Class != target {
					tSups := target.SupersSlice()
					oSups := obj.Class.SupersSlice()
					d := len(tSups) - 1
					if (target.AccessFlags&0x0200) != 0 || d < 0 || d >= len(oSups) || oSups[d] != target {
						steps--
						copy(regIPtr[:nLocs], ri[:nLocs])
						copy(regRPtr[:nLocs], rr[:nLocs])
						return ip, resI, resR, steps, 0
					}
				}
			}
			ip++

		case 0x20: // instance-of (inline O(1) Supers array check!)
			obj := rr[in.regB&31]
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			if obj == nil {
				ri[in.regA&31] = 0
			} else {
				if int(in.idx) >= len(dcTypes) {
					steps--
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return ip, resI, resR, steps, 0
				}
				target := dcTypes[in.idx]
				if target == nil {
					steps--
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return ip, resI, resR, steps, 0
				}
				if obj.Class == target {
					ri[in.regA&31] = 1
				} else if (target.AccessFlags & 0x0200) == 0 {
					tSups := target.SupersSlice()
					oSups := obj.Class.SupersSlice()
					d := len(tSups) - 1
					if d >= 0 && d < len(oSups) && oSups[d] == target {
						ri[in.regA&31] = 1
					} else {
						ri[in.regA&31] = 0
					}
				} else {
					steps--
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return ip, resI, resR, steps, 0
				}
			}
			ip++

		case opNullCheckOnly:
			if rr[in.regA&31] == nil {
				steps--
				copy(regIPtr[:nLocs], ri[:nLocs])
				copy(regRPtr[:nLocs], rr[:nLocs])
				return ip, resI, resR, steps, 0
			}
			steps += uint64(in.regC)
			ip++

		case opVirtGuardSubst:
			{
				rcv := rr[in.regA&31]
				meta := &inlines[in.idx]
				if rcv == nil || rcv.Class != meta.guardCls {
					steps += uint64(in.regC) - 1
					ip = int(meta.fallbackIP)
					continue
				}
				steps += uint64(in.regC) + uint64(in.aux)
				ip++
			}

		case opInlineRetVoid:
			ip = int(in.imm)
		case opInlineRetPrim:
			resI = ri[in.regA&31]
			resR = rr[in.regA&31]
			ip = int(in.imm)
		case opInlineRetObj:
			resR = rr[in.regA&31]
			resI = 0
			ip = int(in.imm)
		case opInlineJumpNoStep:
			steps += uint64(in.regC) - 1
			ip = int(in.imm)

		case opIGetPrimQuick:
			obj := rr[in.regB&31]
			if obj == nil || in.aux >= obj.fastPrimCap {
				steps--
				copy(regIPtr[:nLocs], ri[:nLocs])
				copy(regRPtr[:nLocs], rr[:nLocs])
				return ip, resI, resR, steps, 0
			}
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			ri[in.regA&31] = *(*int64)(unsafe.Add(unsafe.Pointer(obj), uintptr(obj.primDelta)+uintptr(in.aux)*8))
			ip++

		case opIGetPrimQuick2:
			obj := rr[in.regB&31]
			s0 := in.aux & 0xff
			s1 := in.aux >> 8
			if obj == nil || s0 >= obj.fastPrimCap || s1 >= obj.fastPrimCap {
				steps--
				copy(regIPtr[:nLocs], ri[:nLocs])
				copy(regRPtr[:nLocs], rr[:nLocs])
				return ip, resI, resR, steps, 0
			}
			steps++
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			if rr[in.regC&31] != nil {
				rr[in.regC&31] = nil
			}
			{
				pBase := unsafe.Add(unsafe.Pointer(obj), uintptr(obj.primDelta))
				ri[in.regA&31] = *(*int64)(unsafe.Add(pBase, uintptr(s0)*8))
				ri[in.regC&31] = *(*int64)(unsafe.Add(pBase, uintptr(s1)*8))
			}
			ip++

		case opIGetRefQuick:
			obj := rr[in.regB&31]
			if obj == nil || in.aux >= obj.refCap || obj.refDelta == 0 {
				steps--
				copy(regIPtr[:nLocs], ri[:nLocs])
				copy(regRPtr[:nLocs], rr[:nLocs])
				return ip, resI, resR, steps, 0
			}
			ri[in.regA&31] = 0
			rr[in.regA&31] = *(**Object)(unsafe.Add(unsafe.Pointer(obj), uintptr(obj.refDelta)+uintptr(in.aux)*ptrBytes))
			ip++

		case opIPutPrimQuick:
			obj := rr[in.regB&31]
			if obj == nil || in.aux >= obj.fastPrimCap {
				steps--
				copy(regIPtr[:nLocs], ri[:nLocs])
				copy(regRPtr[:nLocs], rr[:nLocs])
				return ip, resI, resR, steps, 0
			}
			*(*int64)(unsafe.Add(unsafe.Pointer(obj), uintptr(obj.primDelta)+uintptr(in.aux)*8)) = ri[in.regA&31]
			ip++

		case opIPutPrimQuick2:
			obj := rr[in.regB&31]
			s0 := in.aux & 0xff
			s1 := in.aux >> 8
			if obj == nil || s0 >= obj.fastPrimCap || s1 >= obj.fastPrimCap {
				steps--
				copy(regIPtr[:nLocs], ri[:nLocs])
				copy(regRPtr[:nLocs], rr[:nLocs])
				return ip, resI, resR, steps, 0
			}
			steps++
			{
				pBase := unsafe.Add(unsafe.Pointer(obj), uintptr(obj.primDelta))
				*(*int64)(unsafe.Add(pBase, uintptr(s0)*8)) = ri[in.regA&31]
				*(*int64)(unsafe.Add(pBase, uintptr(s1)*8)) = ri[in.regC&31]
			}
			ip++

		case opIPutRefQuick:
			obj := rr[in.regB&31]
			if obj == nil || in.aux >= obj.refCap || obj.refDelta == 0 {
				steps--
				copy(regIPtr[:nLocs], ri[:nLocs])
				copy(regRPtr[:nLocs], rr[:nLocs])
				return ip, resI, resR, steps, 0
			}
			*(**Object)(unsafe.Add(unsafe.Pointer(obj), uintptr(obj.refDelta)+uintptr(in.aux)*ptrBytes)) = rr[in.regA&31]
			ip++

		case opIPutRefQuick2:
			obj := rr[in.regB&31]
			s0 := in.aux & 0xff
			s1 := in.aux >> 8
			if obj == nil || s0 >= obj.refCap || s1 >= obj.refCap || obj.refDelta == 0 {
				steps--
				copy(regIPtr[:nLocs], ri[:nLocs])
				copy(regRPtr[:nLocs], rr[:nLocs])
				return ip, resI, resR, steps, 0
			}
			steps++
			{
				rBase := unsafe.Add(unsafe.Pointer(obj), uintptr(obj.refDelta))
				*(**Object)(unsafe.Add(rBase, uintptr(s0)*ptrBytes)) = rr[in.regA&31]
				*(**Object)(unsafe.Add(rBase, uintptr(s1)*ptrBytes)) = rr[in.regC&31]
			}
			ip++

		case 0x60: // sget*
			cell := dcFields[in.idx].staticCell
			if cell == nil {
				steps--
				copy(regIPtr[:nLocs], ri[:nLocs])
				copy(regRPtr[:nLocs], rr[:nLocs])
				return ip, resI, resR, steps, 0
			}
			{
				sv := *cell
				ri[in.regA&31] = sv.I
				if rr[in.regA&31] != sv.Ref {
					rr[in.regA&31] = sv.Ref
				}
			}
			ip++

		case 0x67: // sput*
			cell := dcFields[in.idx].staticCell
			if cell == nil {
				steps--
				copy(regIPtr[:nLocs], ri[:nLocs])
				copy(regRPtr[:nLocs], rr[:nLocs])
				return ip, resI, resR, steps, 0
			}
			cell.I = ri[in.regA&31]
			if cell.Ref != rr[in.regA&31] {
				cell.Ref = rr[in.regA&31]
			}
			ip++

		case 0x28:
			steps += uint64(in.regC)
			t := int(in.imm)
			if t <= ip && (steps >= safeLimit || atomic.LoadInt32(gilWaiters) > 0) {
				copy(regIPtr[:nLocs], ri[:nLocs])
				copy(regRPtr[:nLocs], rr[:nLocs])
				return t, resI, resR, steps, 0
			}
			ip = t

		case 0x32:
			steps += uint64(in.regC)
			var eq bool
			if rr[in.regA&31] != nil || rr[in.regB&31] != nil {
				eq = rr[in.regA&31] == rr[in.regB&31]
			} else {
				eq = int32(ri[in.regA&31]) == int32(ri[in.regB&31])
			}
			if eq {
				t := int(in.imm)
				if t <= ip && (steps >= safeLimit || atomic.LoadInt32(gilWaiters) > 0) {
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return t, resI, resR, steps, 0
				}
				ip = t
			} else {
				ip++
			}
		case 0x33:
			steps += uint64(in.regC)
			var eq bool
			if rr[in.regA&31] != nil || rr[in.regB&31] != nil {
				eq = rr[in.regA&31] == rr[in.regB&31]
			} else {
				eq = int32(ri[in.regA&31]) == int32(ri[in.regB&31])
			}
			if !eq {
				t := int(in.imm)
				if t <= ip && (steps >= safeLimit || atomic.LoadInt32(gilWaiters) > 0) {
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return t, resI, resR, steps, 0
				}
				ip = t
			} else {
				ip++
			}
		case 0x34:
			steps += uint64(in.regC)
			if int32(ri[in.regA&31]) < int32(ri[in.regB&31]) {
				t := int(in.imm)
				if t <= ip && (steps >= safeLimit || atomic.LoadInt32(gilWaiters) > 0) {
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return t, resI, resR, steps, 0
				}
				ip = t
			} else {
				ip++
			}
		case 0x35:
			steps += uint64(in.regC)
			if int32(ri[in.regA&31]) >= int32(ri[in.regB&31]) {
				t := int(in.imm)
				if t <= ip && (steps >= safeLimit || atomic.LoadInt32(gilWaiters) > 0) {
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return t, resI, resR, steps, 0
				}
				ip = t
			} else {
				ip++
			}
		case 0x36:
			steps += uint64(in.regC)
			if int32(ri[in.regA&31]) > int32(ri[in.regB&31]) {
				t := int(in.imm)
				if t <= ip && (steps >= safeLimit || atomic.LoadInt32(gilWaiters) > 0) {
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return t, resI, resR, steps, 0
				}
				ip = t
			} else {
				ip++
			}
		case 0x37:
			steps += uint64(in.regC)
			if int32(ri[in.regA&31]) <= int32(ri[in.regB&31]) {
				t := int(in.imm)
				if t <= ip && (steps >= safeLimit || atomic.LoadInt32(gilWaiters) > 0) {
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return t, resI, resR, steps, 0
				}
				ip = t
			} else {
				ip++
			}
		case 0x38:
			steps += uint64(in.regC)
			if rr[in.regA&31] == nil && ri[in.regA&31] == 0 {
				t := int(in.imm)
				if t <= ip && (steps >= safeLimit || atomic.LoadInt32(gilWaiters) > 0) {
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return t, resI, resR, steps, 0
				}
				ip = t
			} else {
				ip++
			}
		case 0x39:
			steps += uint64(in.regC)
			if rr[in.regA&31] != nil || ri[in.regA&31] != 0 {
				t := int(in.imm)
				if t <= ip && (steps >= safeLimit || atomic.LoadInt32(gilWaiters) > 0) {
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return t, resI, resR, steps, 0
				}
				ip = t
			} else {
				ip++
			}
		case 0x3a:
			steps += uint64(in.regC)
			if int32(ri[in.regA&31]) < 0 {
				t := int(in.imm)
				if t <= ip && (steps >= safeLimit || atomic.LoadInt32(gilWaiters) > 0) {
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return t, resI, resR, steps, 0
				}
				ip = t
			} else {
				ip++
			}
		case 0x3b:
			steps += uint64(in.regC)
			if int32(ri[in.regA&31]) >= 0 {
				t := int(in.imm)
				if t <= ip && (steps >= safeLimit || atomic.LoadInt32(gilWaiters) > 0) {
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return t, resI, resR, steps, 0
				}
				ip = t
			} else {
				ip++
			}
		case 0x3c:
			steps += uint64(in.regC)
			if int32(ri[in.regA&31]) > 0 {
				t := int(in.imm)
				if t <= ip && (steps >= safeLimit || atomic.LoadInt32(gilWaiters) > 0) {
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return t, resI, resR, steps, 0
				}
				ip = t
			} else {
				ip++
			}
		case 0x3d:
			steps += uint64(in.regC)
			if int32(ri[in.regA&31]) <= 0 {
				t := int(in.imm)
				if t <= ip && (steps >= safeLimit || atomic.LoadInt32(gilWaiters) > 0) {
					copy(regIPtr[:nLocs], ri[:nLocs])
					copy(regRPtr[:nLocs], rr[:nLocs])
					return t, resI, resR, steps, 0
				}
				ip = t
			} else {
				ip++
			}

		case 0x81, 0x84:
			ri[in.regA&31] = int64(int32(ri[in.regB&31]))
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			ip++
		case 0x90:
			ri[in.regA&31] = int64(int32(ri[in.regB&31]) + int32(ri[in.regC&31]))
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			ip++
		case 0x91:
			ri[in.regA&31] = int64(int32(ri[in.regB&31]) - int32(ri[in.regC&31]))
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			ip++
		case 0x92:
			ri[in.regA&31] = int64(int32(ri[in.regB&31]) * int32(ri[in.regC&31]))
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			ip++
		case 0xb0:
			ri[in.regA&31] = int64(int32(ri[in.regA&31]) + int32(ri[in.regB&31]))
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			ip++
		case 0xb1:
			ri[in.regA&31] = int64(int32(ri[in.regA&31]) - int32(ri[in.regB&31]))
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			ip++
		case 0xb2:
			ri[in.regA&31] = int64(int32(ri[in.regA&31]) * int32(ri[in.regB&31]))
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			ip++
		case 0xb7:
			ri[in.regA&31] = int64(int32(ri[in.regA&31]) ^ int32(ri[in.regB&31]))
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			ip++
		case 0xd0:
			ri[in.regA&31] = int64(int32(ri[in.regB&31]) + in.imm)
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			ip++
		case 0xd2:
			ri[in.regA&31] = int64(int32(ri[in.regB&31]) * in.imm)
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			ip++
		case 0xd8:
			ri[in.regA&31] = int64(int32(ri[in.regB&31]) + in.imm)
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			ip++
		case 0xe2:
			ri[in.regA&31] = int64(int32(uint32(int32(ri[in.regB&31])) >> (uint32(in.imm) & 0x1f)))
			if rr[in.regA&31] != nil {
				rr[in.regA&31] = nil
			}
			ip++

		default:
			steps--
			copy(regIPtr[:nLocs], ri[:nLocs])
			copy(regRPtr[:nLocs], rr[:nLocs])
			return ip, resI, resR, steps, 0
		}
	}
}

func (v *VM) execDexFastTop(m *Method, cm *compiledMethod, self *Object, args []Val, fa *frameArena) (Val, *Object) {
	dc := m.fastDexCache(v)
	gen := v.overrideGen
	if t2 := m.tier2.Load(); t2 != nil && t2.ownerVM == v && t2.compiledGen == gen {
		cm = t2
	} else if !cm.noTier2.Load() && (dc != nil || m.Dex == nil) {
		if t2 != nil || atomic.AddUint32(&m.execCount, 1) >= 2 {
			if nt2 := v.compileTier2(m, cm, dc); nt2 != nil {
				m.tier2.Store(nt2)
				cm = nt2
			} else {
				cm.noTier2.Store(true)
			}
		}
	}

	regI := &fa.regI
	regR := &fa.regR
	var stack [64]dexCallFrame

	nRegs := int(cm.nRegs)
	if nRegs > fa.maxRef {
		fa.maxRef = nRegs
	}
	argBaseTop := int(m.Code.RegistersSize) - int(m.Code.InsSize)
	if argBaseTop < 0 {
		argBaseTop = 0
	}
	if argBaseTop > 0 {
		clear(regI[:argBaseTop])
		clear(regR[:argBaseTop])
	}
	curArg := argBaseTop
	if !m.IsStatic() {
		if curArg < nRegs {
			regR[curArg] = self
			regI[curArg] = 0
		}
		curArg++
	}
	for i, p := range m.Params {
		if i < len(args) && curArg < nRegs {
			regI[curArg] = args[i].I
			regR[curArg] = args[i].Ref
		} else if curArg < nRegs {
			regI[curArg] = 0
			regR[curArg] = nil
		}
		if p == "J" || p == "D" {
			if curArg+1 < nRegs {
				regI[curArg+1] = 0
				regR[curArg+1] = nil
			}
			curArg += 2
		} else {
			curArg++
		}
	}

	regBase := 0
	insPtr := unsafe.Pointer(&cm.ins[0])
	dFile := m.Dex
	ip := 0
	monBase := 0
	sp := 0

	var enteredMonitors []*Object
	var lastResI int64
	var lastResR *Object
	var lastExc *Object
	var localSteps uint64
	maxSteps := v.MaxSteps
	stepLimit := uint64(math.MaxUint64)
	recomputeStepLimit := func() {
		if v.closed.Load() {
			stepLimit = 1
			return
		}
		maxSteps = v.MaxSteps
		if maxSteps > 0 {
			if v.Steps >= maxSteps {
				stepLimit = 1
			} else {
				stepLimit = maxSteps - v.Steps + 1
			}
		} else {
			stepLimit = math.MaxUint64
		}
	}
	recomputeStepLimit()

	isTier2 := cm.ownerVM == v
	for {
		if isTier2 && cm.nRegs <= 32 && sp == 0 && len(enteredMonitors) == 0 && cm.maxLinearSteps > 0 && localSteps+uint64(cm.maxLinearSteps) < stepLimit {
			hotBudget := stepLimit - localSteps
			if runtime.GOOS == "js" {
				jsCap := uint64(65536) + uint64(cm.maxLinearSteps)
				if hotBudget > jsCap {
					hotBudget = jsCap
				}
			}
			nextIP, rI, rR, hSteps, st := runTier2Hot(cm, dc, regI, regR, &v.gilWaiters, ip, lastResI, lastResR, hotBudget)
			localSteps += hSteps
			if st == 1 {
				v.Steps += localSteps
				return Val{}, nil
			}
			if st == 2 {
				v.Steps += localSteps
				return Val{I: rI, Ref: rR}, nil
			}
			ip = nextIP
			lastResI = rI
			lastResR = rR
			v.Steps += localSteps
			localSteps = 0
			if v.closed.Load() {
				in := *(*fastInsn)(unsafe.Add(insPtr, uintptr(ip)*16))
				_ = in
				stepLimit = 1
			} else if v.Steps >= v.nextYieldStep || atomic.LoadInt32(&v.gilWaiters) > 0 {
				v.maybeYieldInterpreter()
				recomputeStepLimit()
			} else {
				recomputeStepLimit()
			}
		}
		in := *(*fastInsn)(unsafe.Add(insPtr, uintptr(ip)*16))
		localSteps++
		if localSteps >= stepLimit && in.op != opSentinelEnd && in.op != opInlineJumpNoStep {
			v.Steps += localSteps
			localSteps = 0
			goto stepLimitExceeded
		}

		switch in.op {
		case 0x00:
			ip++
		case 0x01:
			dst := regBase + int(in.regA)
			src := regBase + int(in.regB)
			regI[dst] = regI[src]
			if regR[dst] != regR[src] {
				regR[dst] = regR[src]
			}
			ip++
		case 0x07:
			dst := regBase + int(in.regA)
			src := regBase + int(in.regB)
			regR[dst] = regR[src]
			regI[dst] = 0
			ip++
		case 0x02:
			dst := regBase + int(in.regA)
			src := regBase + int(in.idx)
			regI[dst] = regI[src]
			regR[dst] = regR[src]
			ip++
		case 0x03:
			dst := regBase + int(in.idx)
			src := regBase + int(in.aux)
			regI[dst] = regI[src]
			regR[dst] = regR[src]
			ip++
		case 0x0a:
			dst := regBase + int(in.regA)
			regI[dst] = lastResI
			if regR[dst] != lastResR {
				regR[dst] = lastResR
			}
			ip++
		case 0x0c:
			dst := regBase + int(in.regA)
			regR[dst] = lastResR
			regI[dst] = 0
			ip++
		case 0x0d:
			dst := regBase + int(in.regA)
			regR[dst] = lastExc
			regI[dst] = 0
			lastExc = nil
			ip++

		// --- Tier-2 Zero-Copy Guards & Quickened Field Ops ---
		case opNullCheckOnly:
			localSteps += uint64(in.regC)
			if regR[regBase+int(in.regA)] == nil {
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "invoke-direct "+dFile.Methods[in.aux].Name+" on null")
				goto handleLastExc
			}
			ip++

		case opVirtGuardSubst:
			localSteps += uint64(in.regC)
			{
				rcv := regR[regBase+int(in.regA)]
				meta := &cm.inlines[in.idx]
				if rcv == nil || rcv.Class != meta.guardCls {
					localSteps--
					ip = int(meta.fallbackIP)
					continue
				}
				localSteps += uint64(in.aux)
				ip++
			}

		case opInlineDirectEnter:
			if regR[regBase+int(in.regA)] == nil {
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "invoke-direct "+dFile.Methods[in.aux].Name+" on null")
				goto handleLastExc
			}
			fallthrough
		case opInlineStaticEnter:
			{
				meta := &cm.inlines[in.idx]
				sb := regBase + int(meta.scratchBase)
				ab := int(meta.argBase)
				for z := 0; z < ab; z++ {
					regI[sb+z] = 0
					if regR[sb+z] != nil {
						regR[sb+z] = nil
					}
				}
				dst := sb + ab
				switch meta.copyCnt {
				case 5:
					s4 := regBase + int(meta.args[4])
					regI[dst+4] = regI[s4]
					if regR[dst+4] != regR[s4] {
						regR[dst+4] = regR[s4]
					}
					fallthrough
				case 4:
					s3 := regBase + int(meta.args[3])
					regI[dst+3] = regI[s3]
					if regR[dst+3] != regR[s3] {
						regR[dst+3] = regR[s3]
					}
					fallthrough
				case 3:
					s2 := regBase + int(meta.args[2])
					regI[dst+2] = regI[s2]
					if regR[dst+2] != regR[s2] {
						regR[dst+2] = regR[s2]
					}
					fallthrough
				case 2:
					s1 := regBase + int(meta.args[1])
					regI[dst+1] = regI[s1]
					if regR[dst+1] != regR[s1] {
						regR[dst+1] = regR[s1]
					}
					fallthrough
				case 1:
					s0 := regBase + int(meta.args[0])
					regI[dst] = regI[s0]
					if regR[dst] != regR[s0] {
						regR[dst] = regR[s0]
					}
				}
				ip++
			}

		case opInlineVirtGuard:
			{
				meta := &cm.inlines[in.idx]
				rcv := regR[regBase+int(in.regA)]
				if rcv == nil || rcv.Class != meta.guardCls {
					localSteps--
					ip = int(meta.fallbackIP)
					continue
				}
				sb := regBase + int(meta.scratchBase)
				ab := int(meta.argBase)
				for z := 0; z < ab; z++ {
					regI[sb+z] = 0
					if regR[sb+z] != nil {
						regR[sb+z] = nil
					}
				}
				dst := sb + ab
				switch meta.copyCnt {
				case 5:
					s4 := regBase + int(meta.args[4])
					regI[dst+4] = regI[s4]
					if regR[dst+4] != regR[s4] {
						regR[dst+4] = regR[s4]
					}
					fallthrough
				case 4:
					s3 := regBase + int(meta.args[3])
					regI[dst+3] = regI[s3]
					if regR[dst+3] != regR[s3] {
						regR[dst+3] = regR[s3]
					}
					fallthrough
				case 3:
					s2 := regBase + int(meta.args[2])
					regI[dst+2] = regI[s2]
					if regR[dst+2] != regR[s2] {
						regR[dst+2] = regR[s2]
					}
					fallthrough
				case 2:
					s1 := regBase + int(meta.args[1])
					regI[dst+1] = regI[s1]
					if regR[dst+1] != regR[s1] {
						regR[dst+1] = regR[s1]
					}
					fallthrough
				case 1:
					s0 := regBase + int(meta.args[0])
					regI[dst] = regI[s0]
					if regR[dst] != regR[s0] {
						regR[dst] = regR[s0]
					}
				}
				ip++
			}

		case opInlineRetVoid:
			ip = int(in.imm)
		case opInlineRetPrim:
			r := regBase + int(in.regA)
			lastResI = regI[r]
			lastResR = regR[r]
			ip = int(in.imm)
		case opInlineRetObj:
			lastResR = regR[regBase+int(in.regA)]
			lastResI = 0
			ip = int(in.imm)
		case opInlineJumpNoStep:
			localSteps += uint64(in.regC) - 1
			ip = int(in.imm)

		case opNewInstanceFast:
			dst := regBase + int(in.regA)
			regR[dst] = v.allocObject(dc.types[in.idx])
			regI[dst] = 0
			ip++

		case opIGetPrimQuick2:
			localSteps++
			obj := regR[regBase+int(in.regB)]
			if obj == nil {
				localSteps--
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "iget "+dFile.Fields[in.idx].Name+" on null")
				goto handleLastExc
			}
			{
				s0 := in.aux & 0xff
				s1 := in.aux >> 8
				d0 := regBase + int(in.regA)
				d1 := regBase + int(in.regC)
				if regR[d0] != nil {
					regR[d0] = nil
				}
				if regR[d1] != nil {
					regR[d1] = nil
				}
				if s0 < obj.fastPrimCap && s1 < obj.fastPrimCap {
					pBase := unsafe.Add(unsafe.Pointer(obj), uintptr(obj.primDelta))
					regI[d0] = *(*int64)(unsafe.Add(pBase, uintptr(s0)*8))
					regI[d1] = *(*int64)(unsafe.Add(pBase, uintptr(s1)*8))
				} else {
					regI[d0] = *obj.primPtr(int16(s0))
					regI[d1] = *obj.primPtr(int16(s1))
				}
			}
			ip++

		case opIPutPrimQuick2:
			localSteps++
			obj := regR[regBase+int(in.regB)]
			if obj == nil {
				localSteps--
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "iput "+dFile.Fields[in.idx].Name+" on null")
				goto handleLastExc
			}
			{
				s0 := in.aux & 0xff
				s1 := in.aux >> 8
				v0 := regI[regBase+int(in.regA)]
				v1 := regI[regBase+int(in.regC)]
				if s0 < obj.fastPrimCap && s1 < obj.fastPrimCap {
					pBase := unsafe.Add(unsafe.Pointer(obj), uintptr(obj.primDelta))
					*(*int64)(unsafe.Add(pBase, uintptr(s0)*8)) = v0
					*(*int64)(unsafe.Add(pBase, uintptr(s1)*8)) = v1
				} else {
					obj.growAndSetPrim(int16(s0), v0)
					obj.growAndSetPrim(int16(s1), v1)
				}
			}
			ip++

		case opIPutRefQuick2:
			localSteps++
			obj := regR[regBase+int(in.regB)]
			if obj == nil {
				localSteps--
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "iput "+dFile.Fields[in.idx].Name+" on null")
				goto handleLastExc
			}
			{
				s0 := in.aux & 0xff
				s1 := in.aux >> 8
				r0 := regR[regBase+int(in.regA)]
				r1 := regR[regBase+int(in.regC)]
				if s0 < obj.refCap && s1 < obj.refCap && obj.refDelta != 0 {
					rBase := unsafe.Add(unsafe.Pointer(obj), uintptr(obj.refDelta))
					*(**Object)(unsafe.Add(rBase, uintptr(s0)*ptrBytes)) = r0
					*(**Object)(unsafe.Add(rBase, uintptr(s1)*ptrBytes)) = r1
				} else {
					obj.growAndSetRef(int16(s0), r0)
					obj.growAndSetRef(int16(s1), r1)
				}
			}
			ip++

		case opIGetPrimQuick:
			obj := regR[regBase+int(in.regB)]
			if obj == nil {
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "iget "+dFile.Fields[in.idx].Name+" on null")
				goto handleLastExc
			}
			dst := regBase + int(in.regA)
			if regR[dst] != nil {
				regR[dst] = nil
			}
			if in.aux < obj.fastPrimCap && obj.primDelta != 0 {
				regI[dst] = *(*int64)(unsafe.Add(unsafe.Pointer(obj), uintptr(obj.primDelta)+uintptr(in.aux)*8))
			} else if obj.primDelta == 0 && uint16(in.aux) < obj.primTotalCap() {
				regI[dst] = *obj.extPrimPtr(int16(in.aux))
			} else {
				regI[dst] = 0
			}
			ip++

		case opIGetRefQuick:
			obj := regR[regBase+int(in.regB)]
			if obj == nil {
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "iget "+dFile.Fields[in.idx].Name+" on null")
				goto handleLastExc
			}
			dst := regBase + int(in.regA)
			regI[dst] = 0
			if in.aux < obj.refCap {
				if obj.refDelta != 0 {
					regR[dst] = *(**Object)(unsafe.Add(unsafe.Pointer(obj), uintptr(obj.refDelta)+uintptr(in.aux)*ptrBytes))
				} else {
					regR[dst] = *obj.extRefPtr(int16(in.aux))
				}
			} else {
				regR[dst] = nil
			}
			ip++

		case opIPutPrimQuick:
			obj := regR[regBase+int(in.regB)]
			if obj == nil {
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "iput "+dFile.Fields[in.idx].Name+" on null")
				goto handleLastExc
			}
			val := regI[regBase+int(in.regA)]
			if in.aux < obj.fastPrimCap && obj.primDelta != 0 {
				*(*int64)(unsafe.Add(unsafe.Pointer(obj), uintptr(obj.primDelta)+uintptr(in.aux)*8)) = val
			} else {
				obj.growAndSetPrim(int16(in.aux), val)
			}
			ip++

		case opIPutRefQuick:
			obj := regR[regBase+int(in.regB)]
			if obj == nil {
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "iput "+dFile.Fields[in.idx].Name+" on null")
				goto handleLastExc
			}
			ref := regR[regBase+int(in.regA)]
			if in.aux < obj.refCap && obj.refDelta != 0 {
				*(**Object)(unsafe.Add(unsafe.Pointer(obj), uintptr(obj.refDelta)+uintptr(in.aux)*ptrBytes)) = ref
			} else {
				obj.growAndSetRef(int16(in.aux), ref)
			}
			ip++

		case 0x0e:
			localSteps += uint64(in.regC)
			if len(enteredMonitors) > monBase {
				v.exitMonitors(enteredMonitors[monBase:])
				enteredMonitors = enteredMonitors[:monBase]
			}
			if sp == 0 {
				v.Steps += localSteps
				return Val{}, nil
			}
			sp--
			caller := stack[sp]
			m = caller.m
			cm = caller.cm
			insPtr = unsafe.Pointer(&cm.ins[0])
			dFile = m.Dex
			dc = caller.dc
			ip = int(caller.ip)
			regBase = int(caller.regBase)
			monBase = int(caller.monBase)
			isTier2 = cm.ownerVM == v

		case 0x0f:
			localSteps += uint64(in.regC)
			r := regBase + int(in.regA)
			ri, rr := regI[r], regR[r]
			if len(enteredMonitors) > monBase {
				v.exitMonitors(enteredMonitors[monBase:])
				enteredMonitors = enteredMonitors[:monBase]
			}
			if sp == 0 {
				v.Steps += localSteps
				return Val{I: ri, Ref: rr}, nil
			}
			lastResI = ri
			lastResR = rr
			sp--
			caller := stack[sp]
			m = caller.m
			cm = caller.cm
			insPtr = unsafe.Pointer(&cm.ins[0])
			dFile = m.Dex
			dc = caller.dc
			ip = int(caller.ip)
			regBase = int(caller.regBase)
			monBase = int(caller.monBase)
			isTier2 = cm.ownerVM == v

		case 0x11:
			localSteps += uint64(in.regC)
			rr := regR[regBase+int(in.regA)]
			if len(enteredMonitors) > monBase {
				v.exitMonitors(enteredMonitors[monBase:])
				enteredMonitors = enteredMonitors[:monBase]
			}
			if sp == 0 {
				v.Steps += localSteps
				return Val{Ref: rr}, nil
			}
			lastResI = 0
			lastResR = rr
			sp--
			caller := stack[sp]
			m = caller.m
			cm = caller.cm
			insPtr = unsafe.Pointer(&cm.ins[0])
			dFile = m.Dex
			dc = caller.dc
			ip = int(caller.ip)
			regBase = int(caller.regBase)
			monBase = int(caller.monBase)
			isTier2 = cm.ownerVM == v

		case opSentinelEnd:
			localSteps += uint64(in.regC) - 1
			if len(enteredMonitors) > monBase {
				v.exitMonitors(enteredMonitors[monBase:])
				enteredMonitors = enteredMonitors[:monBase]
			}
			if sp == 0 {
				v.Steps += localSteps
				return Val{}, nil
			}
			lastResI = 0
			lastResR = nil
			sp--
			caller := stack[sp]
			m = caller.m
			cm = caller.cm
			insPtr = unsafe.Pointer(&cm.ins[0])
			dFile = m.Dex
			dc = caller.dc
			ip = int(caller.ip)
			regBase = int(caller.regBase)
			monBase = int(caller.monBase)
			isTier2 = cm.ownerVM == v

		case 0x12:
			dst := regBase + int(in.regA)
			regI[dst] = int64(in.imm)
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++
		case 0x18:
			dst := regBase + int(in.regA)
			lo := uint64(uint32(in.imm))
			hi := uint64(in.idx) | (uint64(in.aux) << 16)
			regI[dst] = int64(lo | (hi << 32))
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++
		case 0x19:
			dst := regBase + int(in.regA)
			regI[dst] = int64(uint64(in.idx) << 48)
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++
		case 0x1a:
			var so *Object
			if uint32(in.imm) < uint32(len(dc.strings)) {
				so = dc.strings[in.imm]
			}
			if so == nil {
				so = v.resolveDexString(dFile, dc, uint32(in.imm))
			}
			dst := regBase + int(in.regA)
			regR[dst] = so
			regI[dst] = 0
			ip++
		case 0x1c:
			cls := dc.types[in.idx]
			if cls == nil {
				cls = v.resolveDexType(dFile, dc, in.idx)
			}
			dst := regBase + int(in.regA)
			regR[dst] = v.ClassObject(cls)
			regI[dst] = 0
			ip++

		case 0x1d:
			if obj := regR[regBase+int(in.regA)]; obj != nil {
				v.MonitorEnter(obj)
				enteredMonitors = append(enteredMonitors, obj)
			}
			ip++
		case 0x1e:
			if obj := regR[regBase+int(in.regA)]; obj != nil {
				v.MonitorExit(obj)
				for i := len(enteredMonitors) - 1; i >= monBase; i-- {
					if enteredMonitors[i] == obj {
						enteredMonitors = append(enteredMonitors[:i], enteredMonitors[i+1:]...)
						break
					}
				}
			}
			ip++

		case 0x1f:
			obj := regR[regBase+int(in.regA)]
			if obj != nil {
				target := dc.types[in.idx]
				if target == nil {
					target = v.resolveDexType(dFile, dc, in.idx)
				}
				if obj.Class != target && !v.IsAssignableFrom(obj.Class, target) {
					lastExc = v.NewThrowable("Ljava/lang/ClassCastException;",
						fmt.Sprintf("%s cannot be cast to %s", obj.Class.Descriptor, target.Descriptor))
					goto handleLastExc
				}
			}
			ip++

		case 0x20:
			obj := regR[regBase+int(in.regB)]
			dst := regBase + int(in.regA)
			if regR[dst] != nil {
				regR[dst] = nil
			}
			if obj == nil {
				regI[dst] = 0
			} else {
				target := dc.types[in.idx]
				if target == nil {
					target = v.resolveDexType(dFile, dc, in.idx)
				}
				if obj.Class == target || v.IsAssignableFrom(obj.Class, target) {
					regI[dst] = 1
				} else {
					regI[dst] = 0
				}
			}
			ip++

		case 0x21:
			arr := regR[regBase+int(in.regB)]
			if arr == nil {
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "array-length on null")
				goto handleLastExc
			}
			dst := regBase + int(in.regA)
			regI[dst] = int64(arr.arrLen)
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++

		case 0x22:
			cls := dc.types[in.idx]
			if cls == nil {
				cls = v.resolveDexType(dFile, dc, in.idx)
			}
			if atomic.LoadInt32(&cls.InitState) != classInitialized {
				if exc := v.EnsureInit(cls); exc != nil {
					lastExc = exc
					goto handleLastExc
				}
			}
			dst := regBase + int(in.regA)
			regR[dst] = v.allocObject(cls)
			regI[dst] = 0
			ip++

		case 0x23:
			length := int(int32(regI[regBase+int(in.regB)]))
			if length < 0 {
				lastExc = v.NewThrowable("Ljava/lang/NegativeArraySizeException;", fmt.Sprintf("%d", length))
				goto handleLastExc
			}
			cls := dc.types[in.idx]
			if cls == nil {
				cls = v.resolveDexType(dFile, dc, in.idx)
			}
			dst := regBase + int(in.regA)
			regR[dst] = v.newArrayWithClass(cls, length)
			regI[dst] = 0
			ip++

		case 0x24:
			cnt := int(in.regB)
			cls := dc.types[in.idx]
			if cls == nil {
				cls = v.resolveDexType(dFile, dc, in.idx)
			}
			var argRegs [5]int
			argRegs[0] = regBase + int(in.regA)
			argRegs[1] = regBase + int(in.regC)
			argRegs[2] = regBase + int(in.aux&0xff)
			argRegs[3] = regBase + int(in.aux>>8)
			argRegs[4] = regBase + int(in.imm)
			arr := v.newArrayWithClass(cls, cnt)
			switch cls.ElemType {
			case "B":
				bs := arr.Bytes()
				for i := 0; i < cnt; i++ {
					bs[i] = byte(regI[argRegs[i]])
				}
			case "Z", "S", "C", "I", "J", "F", "D":
				is := arr.Ints()
				for i := 0; i < cnt; i++ {
					is[i] = regI[argRegs[i]]
				}
			default:
				rs := arr.Refs()
				for i := 0; i < cnt; i++ {
					rs[i] = regR[argRegs[i]]
				}
			}
			lastResR = arr
			lastResI = 0
			ip++

		case 0x25:
			cnt := int(in.regB)
			cls := dc.types[in.idx]
			if cls == nil {
				cls = v.resolveDexType(dFile, dc, in.idx)
			}
			first := regBase + int(in.aux)
			arr := v.newArrayWithClass(cls, cnt)
			switch cls.ElemType {
			case "B":
				bs := arr.Bytes()
				for i := 0; i < cnt; i++ {
					bs[i] = byte(regI[first+i])
				}
			case "Z", "S", "C", "I", "J", "F", "D":
				is := arr.Ints()
				for i := 0; i < cnt; i++ {
					is[i] = regI[first+i]
				}
			default:
				rs := arr.Refs()
				for i := 0; i < cnt; i++ {
					rs[i] = regR[first+i]
				}
			}
			lastResR = arr
			lastResI = 0
			ip++

		case 0x26:
			arr := regR[regBase+int(in.regA)]
			if arr == nil {
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "fill-array-data on null")
				goto handleLastExc
			}
			fillArrayPayload(arr, m.Code.Insns, uint32(in.imm))
			ip++

		case 0x27:
			exc := regR[regBase+int(in.regA)]
			if exc == nil {
				exc = v.NewThrowable("Ljava/lang/NullPointerException;", "throw null")
			}
			lastExc = exc
			goto handleLastExc

		case 0x28:
			localSteps += uint64(in.regC)
			targetIP := int(in.imm)
			if targetIP <= ip {
				v.Steps += localSteps
				localSteps = 0
				if v.closed.Load() {
					goto stepLimitExceeded
				}
				if v.Steps >= v.nextYieldStep || atomic.LoadInt32(&v.gilWaiters) > 0 {
					v.maybeYieldInterpreter()
					if v.closed.Load() {
						goto stepLimitExceeded
					}
				}
				recomputeStepLimit()
				if stepLimit <= 1 && maxSteps > 0 && v.Steps >= maxSteps {
					goto stepLimitExceeded
				}
			}
			ip = targetIP

		case 0x2b:
			val := int32(regI[regBase+int(in.regA)])
			rawInsns := m.Code.Insns
			tabPC := uint32(in.imm)
			size := int32(rawInsns[tabPC+1])
			firstKey := int32(uint32(rawInsns[tabPC+2]) | (uint32(rawInsns[tabPC+3]) << 16))
			idx := val - firstKey
			if idx >= 0 && idx < size {
				offPC := tabPC + 4 + uint32(idx)*2
				targetRel := int32(uint32(rawInsns[offPC]) | (uint32(rawInsns[offPC+1]) << 16))
				targetPC := int(int64(in.pc) + int64(targetRel))
				if uint(targetPC) < uint(len(cm.pcToIP)) && cm.pcToIP[targetPC] >= 0 {
					ip = int(cm.pcToIP[targetPC])
				} else {
					ip = len(cm.ins) - 1
				}
			} else {
				ip++
			}

		case 0x2c:
			val := int32(regI[regBase+int(in.regA)])
			rawInsns := m.Code.Insns
			tabPC := uint32(in.imm)
			size := uint32(rawInsns[tabPC+1])
			keysBase := tabPC + 2
			targetsBase := keysBase + size*2
			jumped := false
			for i := uint32(0); i < size; i++ {
				k := int32(uint32(rawInsns[keysBase+i*2]) | (uint32(rawInsns[keysBase+i*2+1]) << 16))
				if k == val {
					targetRel := int32(uint32(rawInsns[targetsBase+i*2]) | (uint32(rawInsns[targetsBase+i*2+1]) << 16))
					targetPC := int(int64(in.pc) + int64(targetRel))
					if uint(targetPC) < uint(len(cm.pcToIP)) && cm.pcToIP[targetPC] >= 0 {
						ip = int(cm.pcToIP[targetPC])
					} else {
						ip = len(cm.ins) - 1
					}
					jumped = true
					break
				}
			}
			if !jumped {
				ip++
			}

		case 0x2d, 0x2e:
			fb := math.Float32frombits(uint32(regI[regBase+int(in.regB)]))
			fc := math.Float32frombits(uint32(regI[regBase+int(in.regC)]))
			dst := regBase + int(in.regA)
			if regR[dst] != nil {
				regR[dst] = nil
			}
			if math.IsNaN(float64(fb)) || math.IsNaN(float64(fc)) {
				if in.op == 0x2d {
					regI[dst] = -1
				} else {
					regI[dst] = 1
				}
			} else if fb < fc {
				regI[dst] = -1
			} else if fb > fc {
				regI[dst] = 1
			} else {
				regI[dst] = 0
			}
			ip++

		case 0x2f, 0x30:
			db := math.Float64frombits(uint64(regI[regBase+int(in.regB)]))
			dcVal := math.Float64frombits(uint64(regI[regBase+int(in.regC)]))
			dst := regBase + int(in.regA)
			if regR[dst] != nil {
				regR[dst] = nil
			}
			if math.IsNaN(db) || math.IsNaN(dcVal) {
				if in.op == 0x2f {
					regI[dst] = -1
				} else {
					regI[dst] = 1
				}
			} else if db < dcVal {
				regI[dst] = -1
			} else if db > dcVal {
				regI[dst] = 1
			} else {
				regI[dst] = 0
			}
			ip++

		case 0x31:
			lb := regI[regBase+int(in.regB)]
			lc := regI[regBase+int(in.regC)]
			dst := regBase + int(in.regA)
			if regR[dst] != nil {
				regR[dst] = nil
			}
			if lb < lc {
				regI[dst] = -1
			} else if lb > lc {
				regI[dst] = 1
			} else {
				regI[dst] = 0
			}
			ip++

		case 0x32:
			localSteps += uint64(in.regC)
			ra, rb := regBase+int(in.regA), regBase+int(in.regB)
			var eq bool
			if regR[ra] != nil || regR[rb] != nil {
				eq = regR[ra] == regR[rb]
			} else {
				eq = int32(regI[ra]) == int32(regI[rb])
			}
			if eq {
				goto takeBranch
			}
			ip++
		case 0x33:
			localSteps += uint64(in.regC)
			ra, rb := regBase+int(in.regA), regBase+int(in.regB)
			var eq bool
			if regR[ra] != nil || regR[rb] != nil {
				eq = regR[ra] == regR[rb]
			} else {
				eq = int32(regI[ra]) == int32(regI[rb])
			}
			if !eq {
				goto takeBranch
			}
			ip++
		case 0x34:
			localSteps += uint64(in.regC)
			if int32(regI[regBase+int(in.regA)]) < int32(regI[regBase+int(in.regB)]) {
				goto takeBranch
			}
			ip++
		case 0x35:
			localSteps += uint64(in.regC)
			if int32(regI[regBase+int(in.regA)]) >= int32(regI[regBase+int(in.regB)]) {
				goto takeBranch
			}
			ip++
		case 0x36:
			localSteps += uint64(in.regC)
			if int32(regI[regBase+int(in.regA)]) > int32(regI[regBase+int(in.regB)]) {
				goto takeBranch
			}
			ip++
		case 0x37:
			localSteps += uint64(in.regC)
			if int32(regI[regBase+int(in.regA)]) <= int32(regI[regBase+int(in.regB)]) {
				goto takeBranch
			}
			ip++
		case 0x38:
			localSteps += uint64(in.regC)
			ra := regBase + int(in.regA)
			if regR[ra] == nil && regI[ra] == 0 {
				goto takeBranch
			}
			ip++
		case 0x39:
			localSteps += uint64(in.regC)
			ra := regBase + int(in.regA)
			if regR[ra] != nil || regI[ra] != 0 {
				goto takeBranch
			}
			ip++
		case 0x3a:
			localSteps += uint64(in.regC)
			if int32(regI[regBase+int(in.regA)]) < 0 {
				goto takeBranch
			}
			ip++
		case 0x3b:
			localSteps += uint64(in.regC)
			if int32(regI[regBase+int(in.regA)]) >= 0 {
				goto takeBranch
			}
			ip++
		case 0x3c:
			localSteps += uint64(in.regC)
			if int32(regI[regBase+int(in.regA)]) > 0 {
				goto takeBranch
			}
			ip++
		case 0x3d:
			localSteps += uint64(in.regC)
			if int32(regI[regBase+int(in.regA)]) <= 0 {
				goto takeBranch
			}
			ip++

		case 0x44, 0x45, 0x46, 0x47, 0x48, 0x49, 0x4a:
			arr := regR[regBase+int(in.regB)]
			if arr == nil {
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "aget on null")
				goto handleLastExc
			}
			idx := int(int32(regI[regBase+int(in.regC)]))
			alen := int(arr.arrLen)
			if uint(idx) >= uint(alen) {
				lastExc = v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", fmt.Sprintf("idx=%d len=%d", idx, alen))
				goto handleLastExc
			}
			ev := arrayGetElem(arr, in.op, idx)
			dst := regBase + int(in.regA)
			regI[dst] = ev.I
			if regR[dst] != ev.Ref {
				regR[dst] = ev.Ref
			}
			ip++

		case 0x4b, 0x4c, 0x4d, 0x4e, 0x4f, 0x50, 0x51:
			arr := regR[regBase+int(in.regB)]
			if arr == nil {
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "aput on null")
				goto handleLastExc
			}
			idx := int(int32(regI[regBase+int(in.regC)]))
			alen := int(arr.arrLen)
			if uint(idx) >= uint(alen) {
				lastExc = v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", fmt.Sprintf("idx=%d len=%d", idx, alen))
				goto handleLastExc
			}
			src := regBase + int(in.regA)
			arrayPutElem(arr, in.op, idx, alen, Val{I: regI[src], Ref: regR[src]})
			ip++

		case 0x52:
			obj := regR[regBase+int(in.regB)]
			if obj == nil {
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "iget "+dFile.Fields[in.idx].Name+" on null")
				goto handleLastExc
			}
			dst := regBase + int(in.regA)
			slot := dc.fields[in.idx].primSlot
			if slot >= 0 {
				if regR[dst] != nil {
					regR[dst] = nil
				}
				if uint16(slot) < obj.fastPrimCap && obj.primDelta != 0 {
					regI[dst] = *(*int64)(unsafe.Add(unsafe.Pointer(obj), uintptr(obj.primDelta)+uintptr(uint16(slot))*8))
				} else if obj.primDelta == 0 && uint16(slot) < obj.primTotalCap() {
					regI[dst] = *obj.extPrimPtr(slot)
				} else {
					regI[dst] = 0
				}
			} else {
				rf := &dc.fields[in.idx]
				if rf.primSlot == -2 {
					v.resolveDexInstanceFieldInScope(dFile, dc, in.idx, rf)
				}
				if rf.primSlot >= 0 {
					if regR[dst] != nil {
						regR[dst] = nil
					}
					if uint16(rf.primSlot) < obj.fastPrimCap && obj.primDelta != 0 {
						regI[dst] = *obj.primPtr(rf.primSlot)
					} else if obj.primDelta == 0 && uint16(rf.primSlot) < obj.primTotalCap() {
						regI[dst] = *obj.extPrimPtr(rf.primSlot)
					} else {
						regI[dst] = 0
					}
				} else {
					fv := obj.GetField(rf.name)
					regI[dst] = fv.I
					regR[dst] = fv.Ref
				}
			}
			ip++

		case 0x54:
			obj := regR[regBase+int(in.regB)]
			if obj == nil {
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "iget "+dFile.Fields[in.idx].Name+" on null")
				goto handleLastExc
			}
			dst := regBase + int(in.regA)
			slot := dc.fields[in.idx].refSlot
			if slot >= 0 {
				regI[dst] = 0
				if uint16(slot) < obj.refCap {
					regR[dst] = *obj.refPtr(slot)
				} else {
					regR[dst] = nil
				}
			} else {
				rf := &dc.fields[in.idx]
				if rf.refSlot == -2 {
					v.resolveDexInstanceFieldInScope(dFile, dc, in.idx, rf)
				}
				if rf.refSlot >= 0 {
					regI[dst] = 0
					if uint16(rf.refSlot) < obj.refCap {
						regR[dst] = *obj.refPtr(rf.refSlot)
					} else {
						regR[dst] = nil
					}
				} else {
					fv := obj.GetField(rf.name)
					regI[dst] = fv.I
					regR[dst] = fv.Ref
				}
			}
			ip++

		case 0x59:
			obj := regR[regBase+int(in.regB)]
			if obj == nil {
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "iput "+dFile.Fields[in.idx].Name+" on null")
				goto handleLastExc
			}
			src := regBase + int(in.regA)
			slot := dc.fields[in.idx].primSlot
			if slot >= 0 && uint16(slot) < obj.fastPrimCap {
				if obj.primDelta != 0 {
					*(*int64)(unsafe.Add(unsafe.Pointer(obj), uintptr(obj.primDelta)+uintptr(uint16(slot))*8)) = regI[src]
				} else {
					*obj.extPrimPtr(slot) = regI[src]
				}
			} else {
				rf := &dc.fields[in.idx]
				if rf.primSlot == -2 {
					v.resolveDexInstanceFieldInScope(dFile, dc, in.idx, rf)
				}
				if rf.primSlot >= 0 {
					obj.growAndSetPrim(rf.primSlot, regI[src])
				} else {
					obj.SetField(rf.name, Val{I: regI[src], Ref: regR[src]})
				}
			}
			ip++

		case 0x5b:
			obj := regR[regBase+int(in.regB)]
			if obj == nil {
				lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "iput "+dFile.Fields[in.idx].Name+" on null")
				goto handleLastExc
			}
			src := regBase + int(in.regA)
			slot := dc.fields[in.idx].refSlot
			if slot >= 0 && uint16(slot) < obj.refCap {
				*obj.refPtr(slot) = regR[src]
			} else {
				rf := &dc.fields[in.idx]
				if rf.refSlot == -2 {
					v.resolveDexInstanceFieldInScope(dFile, dc, in.idx, rf)
				}
				if rf.refSlot >= 0 {
					obj.growAndSetRef(rf.refSlot, regR[src])
				} else {
					obj.SetField(rf.name, Val{I: regI[src], Ref: regR[src]})
				}
			}
			ip++

		case 0x60:
			cell := dc.fields[in.idx].staticCell
			if cell == nil {
				var exc *Object
				cell, exc = v.resolveDexStaticFieldInScope(dFile, dc, in.idx, &dc.fields[in.idx])
				if exc != nil {
					lastExc = exc
					goto handleLastExc
				}
			}
			dst := regBase + int(in.regA)
			sv := *cell
			regI[dst] = sv.I
			if regR[dst] != sv.Ref {
				regR[dst] = sv.Ref
			}
			ip++

		case 0x67:
			cell := dc.fields[in.idx].staticCell
			if cell == nil {
				var exc *Object
				cell, exc = v.resolveDexStaticFieldInScope(dFile, dc, in.idx, &dc.fields[in.idx])
				if exc != nil {
					lastExc = exc
					goto handleLastExc
				}
			}
			src := regBase + int(in.regA)
			*cell = Val{I: regI[src], Ref: regR[src]}
			ip++

		case 0x6e, 0x6f, 0x70, 0x71, 0x72, 0x74, 0x75, 0x76, 0x77, 0x78:
			isRange := in.op >= 0x74
			kind := in.op
			if isRange {
				kind -= 6
			}
			cnt := int(in.regB)
			var receiver *Object
			if kind != 0x71 && cnt > 0 {
				if !isRange {
					receiver = regR[regBase+int(in.regA)]
				} else {
					receiver = regR[regBase+int(in.aux)]
				}
			}

			rm := &dc.methods[in.idx]
			var target *Method
			curGen := v.overrideGen
			if kind == 0x70 {
				if receiver == nil {
					lastExc = v.NewThrowable("Ljava/lang/NullPointerException;", "invoke-direct "+dFile.Methods[in.idx].Name+" on null")
					goto handleLastExc
				}
				if rm.overrideGen == curGen && rm.directTarget != nil {
					target = rm.directTarget
				} else {
					mid := &dFile.Methods[in.idx]
					target = v.LookupDirectOrStaticInScope(dc.classScope(), mid.Class, mid.Name, mid.Descriptor)
					rm.directTarget = target
					rm.overrideGen = curGen
				}
			} else if (kind == 0x6e || kind == 0x72) && receiver != nil && rm.icGen == curGen && receiver.Class == rm.icCls0 {
				target = rm.icMeth0
			} else {
				var initExc *Object
				target, initExc = v.resolveInvokeTarget(m, &dFile.Methods[in.idx], rm, kind, receiver)
				if initExc != nil {
					lastExc = initExc
					goto handleLastExc
				}
			}

			if target == nil {
				mid := &dFile.Methods[in.idx]
				v.logMissing(mid.Class, mid.Name, mid.Descriptor)
				dv := v.defaultMissingRetVal(dc.classScope(), mid.Class, mid.Descriptor)
				lastResI = dv.I
				lastResR = dv.Ref
				ip++
				continue
			}

			newBase := regBase + int(cm.nRegs)
			if target.canFastCall && sp < len(stack) {
				var tcm *compiledMethod
				if t2 := target.tier2.Load(); t2 != nil && t2.ownerVM == v && t2.compiledGen == curGen {
					tcm = t2
				} else {
					tcm = target.compiled.Load()
					if tcm == nil {
						tcm = ensureCompiled(target)
					}
					if cCnt := atomic.AddUint32(&target.execCount, 1); cCnt == 2 {
						tdc := dc
						if target.Dex != dFile {
							tdc = target.fastDexCache(v)
						}
						if tdc != nil {
							if built := v.compileTier2(target, tcm, tdc); built != nil {
								target.tier2.Store(built)
								tcm = built
							}
						}
					}
				}

				tRegs := int(tcm.nRegs)
				end := newBase + tRegs
				if end <= fastRegCap {
					if end > fa.maxRef {
						fa.maxRef = end
					}
					argBase := int(target.Code.RegistersSize) - int(target.Code.InsSize)
					if argBase < 0 {
						argBase = 0
					}
					for z := 0; z < argBase; z++ {
						regI[newBase+z] = 0
						if regR[newBase+z] != nil {
							regR[newBase+z] = nil
						}
					}

					copyCnt := cnt
					origRegs := int(target.Code.RegistersSize)
					if argBase+copyCnt > origRegs {
						copyCnt = origRegs - argBase
					}
					dstBase := newBase + argBase
					if !isRange {
						switch copyCnt {
						case 5:
							s4 := regBase + int(in.imm)
							regI[dstBase+4] = regI[s4]
							if regR[dstBase+4] != regR[s4] {
								regR[dstBase+4] = regR[s4]
							}
							fallthrough
						case 4:
							s3 := regBase + int(in.aux>>8)
							regI[dstBase+3] = regI[s3]
							if regR[dstBase+3] != regR[s3] {
								regR[dstBase+3] = regR[s3]
							}
							fallthrough
						case 3:
							s2 := regBase + int(in.aux&0xff)
							regI[dstBase+2] = regI[s2]
							if regR[dstBase+2] != regR[s2] {
								regR[dstBase+2] = regR[s2]
							}
							fallthrough
						case 2:
							s1 := regBase + int(in.regC)
							regI[dstBase+1] = regI[s1]
							if regR[dstBase+1] != regR[s1] {
								regR[dstBase+1] = regR[s1]
							}
							fallthrough
						case 1:
							s0 := regBase + int(in.regA)
							regI[dstBase] = regI[s0]
							if regR[dstBase] != regR[s0] {
								regR[dstBase] = regR[s0]
							}
						}
					} else {
						first := regBase + int(in.aux)
						copy(regI[dstBase:dstBase+copyCnt], regI[first:first+copyCnt])
						copy(regR[dstBase:dstBase+copyCnt], regR[first:first+copyCnt])
					}
					if argBase+copyCnt < origRegs {
						clear(regI[dstBase+copyCnt : newBase+origRegs])
						clear(regR[dstBase+copyCnt : newBase+origRegs])
					}

					stack[sp] = dexCallFrame{
						m:       m,
						cm:      cm,
						dc:      dc,
						ip:      int32(ip + 1),
						regBase: int16(regBase),
						monBase: int16(monBase),
					}
					sp++
					if target.Dex != dFile {
						dFile = target.Dex
						dc = target.fastDexCache(v)
					}
					m = target
					cm = tcm
					insPtr = unsafe.Pointer(&tcm.ins[0])
					regBase = newBase
					monBase = len(enteredMonitors)
					ip = 0
					continue
				}
			}

			v.Steps += localSteps
			localSteps = 0
			nParams := len(target.Params)
			callArgs, savedArgsTop, argsOnHeap := fa.pushRegs(nParams, 0)
			baseWord := 0
			if kind != 0x71 {
				baseWord = 1
			}
			offs := target.ParamWordOffsets
			if !isRange {
				var argRegs [5]int
				argRegs[0] = regBase + int(in.regA)
				argRegs[1] = regBase + int(in.regC)
				argRegs[2] = regBase + int(in.aux&0xff)
				argRegs[3] = regBase + int(in.aux>>8)
				argRegs[4] = regBase + int(in.imm)
				for i := 0; i < nParams; i++ {
					wIdx := baseWord + int(offs[i])
					if wIdx < cnt {
						r := argRegs[wIdx]
						callArgs[i] = Val{I: regI[r], Ref: regR[r]}
					} else {
						callArgs[i] = Val{}
					}
				}
			} else {
				first := regBase + int(in.aux)
				for i := 0; i < nParams; i++ {
					wIdx := baseWord + int(offs[i])
					if wIdx < cnt {
						r := first + wIdx
						callArgs[i] = Val{I: regI[r], Ref: regR[r]}
					} else {
						callArgs[i] = Val{}
					}
				}
			}
			var res Val
			var exc *Object
			if target.threadTrace {
				res = v.threadStack(target, m, stack[:sp], fa.methods)
			} else if target.callerForName {
				res, exc = v.callWithCaller(target, m, receiver, callArgs)
			} else if target.Native != nil && (target.AccessFlags&(dex.AccSynchronized|0x20000)) == 0 {
				res, exc = target.Native(v, receiver, callArgs)
			} else if target.Native != nil {
				res, exc = v.execMethodArena(target, receiver, callArgs, fa)
			} else {
				// Non-fastcall DEX target must run on a fresh arena so nested execDexFastTop
				// never overwrites our live regI/regR slots (which start at index 0).
				res, exc = v.ExecMethod(target, receiver, callArgs)
			}
			fa.popRegs(callArgs, savedArgsTop, argsOnHeap)
			recomputeStepLimit()
			if exc != nil {
				lastExc = exc
				goto handleLastExc
			}
			lastResI = res.I
			lastResR = res.Ref
			ip++

		case 0x81, 0x84:
			dst := regBase + int(in.regA)
			regI[dst] = int64(int32(regI[regBase+int(in.regB)]))
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++
		case 0x7b, 0x7c, 0x7d, 0x7e, 0x7f, 0x80,
			0x82, 0x83, 0x85, 0x86,
			0x87, 0x88, 0x89, 0x8a, 0x8b, 0x8c,
			0x8d, 0x8e, 0x8f:
			src := regBase + int(in.regB)
			rv := execUnaryOp(in.op, Val{I: regI[src]})
			dst := regBase + int(in.regA)
			regI[dst] = rv.I
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++

		case 0x90:
			dst := regBase + int(in.regA)
			regI[dst] = int64(int32(regI[regBase+int(in.regB)]) + int32(regI[regBase+int(in.regC)]))
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++
		case 0x91:
			dst := regBase + int(in.regA)
			regI[dst] = int64(int32(regI[regBase+int(in.regB)]) - int32(regI[regBase+int(in.regC)]))
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++
		case 0x92:
			dst := regBase + int(in.regA)
			regI[dst] = int64(int32(regI[regBase+int(in.regB)]) * int32(regI[regBase+int(in.regC)]))
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++
		case 0x93, 0x94, 0x95, 0x96, 0x97, 0x98, 0x99, 0x9a,
			0x9b, 0x9c, 0x9d, 0x9e, 0x9f, 0xa0, 0xa1, 0xa2, 0xa3, 0xa4, 0xa5,
			0xa6, 0xa7, 0xa8, 0xa9, 0xaa, 0xab, 0xac, 0xad, 0xae, 0xaf:
			res, exc := execBinOp(v, in.op-0x90, Val{I: regI[regBase+int(in.regB)]}, Val{I: regI[regBase+int(in.regC)]})
			if exc != nil {
				lastExc = exc
				goto handleLastExc
			}
			dst := regBase + int(in.regA)
			regI[dst] = res.I
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++

		case 0xb0:
			dst := regBase + int(in.regA)
			regI[dst] = int64(int32(regI[dst]) + int32(regI[regBase+int(in.regB)]))
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++
		case 0xb1:
			dst := regBase + int(in.regA)
			regI[dst] = int64(int32(regI[dst]) - int32(regI[regBase+int(in.regB)]))
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++
		case 0xb2:
			dst := regBase + int(in.regA)
			regI[dst] = int64(int32(regI[dst]) * int32(regI[regBase+int(in.regB)]))
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++
		case 0xb7:
			dst := regBase + int(in.regA)
			regI[dst] = int64(int32(regI[dst]) ^ int32(regI[regBase+int(in.regB)]))
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++
		case 0xb3, 0xb4, 0xb5, 0xb6, 0xb8, 0xb9, 0xba,
			0xbb, 0xbc, 0xbd, 0xbe, 0xbf, 0xc0, 0xc1, 0xc2, 0xc3, 0xc4, 0xc5,
			0xc6, 0xc7, 0xc8, 0xc9, 0xca, 0xcb, 0xcc, 0xcd, 0xce, 0xcf:
			dst := regBase + int(in.regA)
			res, exc := execBinOp(v, in.op-0xb0, Val{I: regI[dst]}, Val{I: regI[regBase+int(in.regB)]})
			if exc != nil {
				lastExc = exc
				goto handleLastExc
			}
			regI[dst] = res.I
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++

		case 0xd0:
			dst := regBase + int(in.regA)
			regI[dst] = int64(int32(regI[regBase+int(in.regB)]) + in.imm)
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++
		case 0xd2:
			dst := regBase + int(in.regA)
			regI[dst] = int64(int32(regI[regBase+int(in.regB)]) * in.imm)
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++
		case 0xd1, 0xd3, 0xd4, 0xd5, 0xd6, 0xd7:
			res, exc := execIntLitOp(v, in.op-0xd0, int32(regI[regBase+int(in.regB)]), in.imm)
			if exc != nil {
				lastExc = exc
				goto handleLastExc
			}
			dst := regBase + int(in.regA)
			regI[dst] = int64(res)
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++

		case 0xd8:
			dst := regBase + int(in.regA)
			regI[dst] = int64(int32(regI[regBase+int(in.regB)]) + in.imm)
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++
		case 0xe2:
			dst := regBase + int(in.regA)
			regI[dst] = int64(int32(uint32(int32(regI[regBase+int(in.regB)])) >> (uint32(in.imm) & 0x1f)))
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++
		case 0xd9, 0xda, 0xdb, 0xdc, 0xdd, 0xde, 0xdf, 0xe0, 0xe1:
			res, exc := execIntLitOp(v, in.op-0xd8, int32(regI[regBase+int(in.regB)]), in.imm)
			if exc != nil {
				lastExc = exc
				goto handleLastExc
			}
			dst := regBase + int(in.regA)
			regI[dst] = int64(res)
			if regR[dst] != nil {
				regR[dst] = nil
			}
			ip++

		default:
			lastExc = v.NewThrowable("Ljava/lang/UnsupportedOperationException;",
				fmt.Sprintf("unhandled dalvik opcode 0x%02x in %s.%s pc=%d", in.op, m.Class.Descriptor, m.Name, in.pc))
			goto handleLastExc
		}
		continue

	takeBranch:
		{
			targetIP := int(in.imm)
			if targetIP <= ip {
				v.Steps += localSteps
				localSteps = 0
				if v.closed.Load() {
					goto stepLimitExceeded
				}
				if v.Steps >= v.nextYieldStep || atomic.LoadInt32(&v.gilWaiters) > 0 {
					v.maybeYieldInterpreter()
					if v.closed.Load() {
						goto stepLimitExceeded
					}
				}
				recomputeStepLimit()
				if stepLimit <= 1 && maxSteps > 0 && v.Steps >= maxSteps {
					goto stepLimitExceeded
				}
			}
			ip = targetIP
			continue
		}

	stepLimitExceeded:
		{
			frame := fmt.Sprintf("%s.%s@%d", m.Class.Descriptor, m.Name, in.pc)
			exc := v.NewThrowable("Ljava/lang/RuntimeException;", fmt.Sprintf("VM step limit exceeded (%d) at %s", maxSteps, frame))
			exc.SetField("_vmFatal", BoolVal(true))
			exc.Data = []string{frame}
			lastExc = exc
			goto handleLastExc
		}

	handleLastExc:
		{
			exc := lastExc
			lastExc = nil
			curPC := in.pc
			for {
				if exc != nil && !exc.GetField("_vmFatal").Bool() && m.Code != nil && len(m.Code.Tries) > 0 {
					caught := false
					for _, ti := range m.Code.Tries {
						if curPC >= ti.StartAddr && curPC < ti.StartAddr+uint32(ti.InsnCount) {
							for _, h := range ti.Handlers {
								catchCls := v.ResolveClassInScope(dc.classScope(), h.Type)
								if exc.Class != nil && v.IsAssignableFrom(exc.Class, catchCls) {
									if v.TraceExceptions && (exc.Class == nil || exc.Class.Descriptor != "Lwasmany/internal/ParkYield;") {
										v.Log("[caught] %s in %s.%s@%d", v.FormatException(exc), m.Class.Descriptor, m.Name, curPC)
									}
									lastExc = exc
									ip = int(cm.pcToIP[h.Addr])
									caught = true
									break
								}
							}
							if caught {
								break
							}
							if ti.CatchAll >= 0 {
								if v.TraceExceptions && (exc.Class == nil || exc.Class.Descriptor != "Lwasmany/internal/ParkYield;") {
									v.Log("[caught-all] %s in %s.%s@%d", v.FormatException(exc), m.Class.Descriptor, m.Name, curPC)
								}
								lastExc = exc
								ip = int(cm.pcToIP[ti.CatchAll])
								caught = true
								break
							}
						}
					}
					if caught {
						break
					}
				}
				if len(enteredMonitors) > monBase {
					v.exitMonitors(enteredMonitors[monBase:])
					enteredMonitors = enteredMonitors[:monBase]
				}
				frameStr := fmt.Sprintf("%s.%s@%d", m.Class.Descriptor, m.Name, curPC)
				if trace, ok := exc.Data.([]string); ok {
					if len(trace) < 32 {
						exc.Data = append(trace, frameStr)
					}
				} else {
					exc.Data = []string{frameStr}
				}
				if sp == 0 {
					v.Steps += localSteps
					return Val{}, exc
				}
				sp--
				caller := stack[sp]
				m = caller.m
				cm = caller.cm
				insPtr = unsafe.Pointer(&cm.ins[0])
				dFile = m.Dex
				dc = caller.dc
				regBase = int(caller.regBase)
				monBase = int(caller.monBase)
				isTier2 = cm.ownerVM == v
				curPC = cm.ins[caller.ip-1].pc
			}
		}
	}
}
