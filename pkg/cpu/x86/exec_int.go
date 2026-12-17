package x86

import (
	"fmt"
	"math/bits"
)

func (c *CPU) aluOp(op int, dst, src uint64, bitsSize int) (res uint64, writeBack bool) {
	cf := uint64(0)
	if (c.RFLAGS & FlagCF) != 0 {
		cf = 1
	}
	switch op & 7 {
	case 0: // ADD
		return c.updateFlagsAdd(dst, src, 0, bitsSize), true
	case 1: // OR
		return c.updateFlagsLogic(dst|src, bitsSize), true
	case 2: // ADC
		return c.updateFlagsAdd(dst, src, cf, bitsSize), true
	case 3: // SBB
		return c.updateFlagsSub(dst, src, cf, bitsSize), true
	case 4: // AND
		return c.updateFlagsLogic(dst&src, bitsSize), true
	case 5: // SUB
		return c.updateFlagsSub(dst, src, 0, bitsSize), true
	case 6: // XOR
		return c.updateFlagsLogic(dst^src, bitsSize), true
	case 7: // CMP
		c.updateFlagsSub(dst, src, 0, bitsSize)
		return dst, false
	}
	return dst, false
}

func (c *CPU) shiftOp(op int, val uint64, count uint, bitsSize int) uint64 {
	maskBits := uint(31)
	if bitsSize == 64 {
		maskBits = 63
	}
	cnt := count & maskBits
	if cnt == 0 {
		return val & maskForBits(bitsSize)
	}
	mask := maskForBits(bitsSize)
	sign := signBitForBits(bitsSize)
	val &= mask

	switch op & 7 {
	case 0: // ROL
		mod := cnt % uint(bitsSize)
		res := val
		if mod != 0 {
			res = ((val << mod) | (val >> (uint(bitsSize) - mod))) & mask
		}
		cf := (res & 1) != 0
		if cf {
			c.RFLAGS |= FlagCF
		} else {
			c.RFLAGS &^= FlagCF
		}
		if cnt == 1 {
			msb := (res & sign) != 0
			if msb != cf {
				c.RFLAGS |= FlagOF
			} else {
				c.RFLAGS &^= FlagOF
			}
		}
		return res
	case 1: // ROR
		mod := cnt % uint(bitsSize)
		res := val
		if mod != 0 {
			res = ((val >> mod) | (val << (uint(bitsSize) - mod))) & mask
		}
		msb := (res & sign) != 0
		if msb {
			c.RFLAGS |= FlagCF
		} else {
			c.RFLAGS &^= FlagCF
		}
		if cnt == 1 {
			msb2 := (res & (sign >> 1)) != 0
			if msb != msb2 {
				c.RFLAGS |= FlagOF
			} else {
				c.RFLAGS &^= FlagOF
			}
		}
		return res
	case 2: // RCL
		mod := cnt % uint(bitsSize+1)
		res := val
		cf := (c.RFLAGS & FlagCF) != 0
		for i := uint(0); i < mod; i++ {
			newCF := (res & sign) != 0
			res = (res << 1) & mask
			if cf {
				res |= 1
			}
			cf = newCF
		}
		if cf {
			c.RFLAGS |= FlagCF
		} else {
			c.RFLAGS &^= FlagCF
		}
		if cnt == 1 {
			if ((res&sign) != 0) != cf {
				c.RFLAGS |= FlagOF
			} else {
				c.RFLAGS &^= FlagOF
			}
		}
		return res
	case 3: // RCR
		mod := cnt % uint(bitsSize+1)
		res := val
		cf := (c.RFLAGS & FlagCF) != 0
		for i := uint(0); i < mod; i++ {
			newCF := (res & 1) != 0
			res = (res >> 1) & mask
			if cf {
				res |= sign
			}
			cf = newCF
		}
		if cf {
			c.RFLAGS |= FlagCF
		} else {
			c.RFLAGS &^= FlagCF
		}
		if cnt == 1 {
			msb := (res & sign) != 0
			msb2 := (res & (sign >> 1)) != 0
			if msb != msb2 {
				c.RFLAGS |= FlagOF
			} else {
				c.RFLAGS &^= FlagOF
			}
		}
		return res
	case 4, 6: // SHL / SAL
		var cf bool
		var res uint64
		if cnt <= uint(bitsSize) {
			if cnt == uint(bitsSize) {
				cf = (val & 1) != 0
				res = 0
			} else {
				cf = ((val >> (uint(bitsSize) - cnt)) & 1) != 0
				res = (val << cnt) & mask
			}
		}
		if cf {
			c.RFLAGS |= FlagCF
		} else {
			c.RFLAGS &^= FlagCF
		}
		if cnt == 1 {
			if ((res&sign) != 0) != cf {
				c.RFLAGS |= FlagOF
			} else {
				c.RFLAGS &^= FlagOF
			}
		}
		c.setSZP(res, bitsSize)
		return res
	case 5: // SHR
		var cf bool
		var res uint64
		if cnt <= uint(bitsSize) {
			cf = ((val >> (cnt - 1)) & 1) != 0
			if cnt < uint(bitsSize) {
				res = (val >> cnt) & mask
			}
		}
		if cf {
			c.RFLAGS |= FlagCF
		} else {
			c.RFLAGS &^= FlagCF
		}
		if cnt == 1 {
			if (val & sign) != 0 {
				c.RFLAGS |= FlagOF
			} else {
				c.RFLAGS &^= FlagOF
			}
		}
		c.setSZP(res, bitsSize)
		return res
	case 7: // SAR
		sval := signExtend(val, bitsSize)
		var cf bool
		if cnt >= uint(bitsSize) {
			cf = sval < 0
			if sval < 0 {
				sval = -1
			} else {
				sval = 0
			}
		} else {
			cf = ((uint64(sval) >> (cnt - 1)) & 1) != 0
			sval >>= cnt
		}
		res := uint64(sval) & mask
		if cf {
			c.RFLAGS |= FlagCF
		} else {
			c.RFLAGS &^= FlagCF
		}
		if cnt == 1 {
			c.RFLAGS &^= FlagOF
		}
		c.setSZP(res, bitsSize)
		return res
	}
	return val
}

// Step decodes and executes one x86 / x86_64 instruction at c.RIP.
func (c *CPU) Step() error {
	d := decCtx{pc: c.RIP}

	// 1. Decode legacy & REX prefixes
prefixLoop:
	for {
		b := c.Mem.Read8(d.pc)
		switch b {
		case 0x66:
			d.has66 = true
			d.pc++
		case 0x67:
			d.has67 = true
			d.pc++
		case 0xF0:
			d.lock = true
			d.pc++
		case 0xF2:
			d.repF2 = true
			d.pc++
		case 0xF3:
			d.repF3 = true
			d.pc++
		case 0x64:
			d.seg = segFS
			d.pc++
		case 0x65:
			d.seg = segGS
			d.pc++
		case 0x26, 0x2E, 0x36, 0x3E: // ES/CS/SS/DS overrides / branch hints
			d.pc++
		default:
			if c.Mode64 && b >= 0x40 && b <= 0x4F {
				d.hasREX = true
				d.rexW = (b & 8) != 0
				d.rexR = (b & 4) != 0
				d.rexX = (b & 2) != 0
				d.rexB = (b & 1) != 0
				d.pc++
				continue
			}
			break prefixLoop
		}
	}

	op := c.fetch8(&d)

	// Check 2-byte VEX (0xC5) and 3-byte VEX (0xC4)
	// In 32-bit mode, C4/C5 are LES/LDS unless mod == 3 (bits 7:6 == 11). In 64-bit mode, always VEX!
	if (op == 0xC5 || op == 0xC4) && (c.Mode64 || (c.Mem.Read8(d.pc)&0xC0) == 0xC0) {
		d.isVEX = true
		if op == 0xC5 {
			b1 := c.fetch8(&d)
			if c.Mode64 {
				d.rexR = (b1 & 0x80) == 0
			}
			d.vexVVVV = int((^b1 >> 3) & 0x0f)
			if !c.Mode64 {
				d.vexVVVV &= 7
			}
			d.vexL = (b1 & 0x04) != 0
			d.vexPP = b1 & 0x03
			d.vexMap = 1 // implied 0x0F
		} else {
			b1 := c.fetch8(&d)
			b2 := c.fetch8(&d)
			if c.Mode64 {
				d.rexR = (b1 & 0x80) == 0
				d.rexX = (b1 & 0x40) == 0
				d.rexB = (b1 & 0x20) == 0
			}
			d.vexMap = b1 & 0x1f
			d.rexW = (b2 & 0x80) != 0
			d.vexVVVV = int((^b2 >> 3) & 0x0f)
			if !c.Mode64 {
				d.vexVVVV &= 7
			}
			d.vexL = (b2 & 0x04) != 0
			d.vexPP = b2 & 0x03
		}
		switch d.vexPP {
		case 1:
			d.has66 = true
		case 2:
			d.repF3 = true
		case 3:
			d.repF2 = true
		}
		vexOp := c.fetch8(&d)
		switch d.vexMap {
		case 1:
			return c.exec0F(&d, vexOp)
		case 2:
			return c.exec0F38(&d, vexOp)
		case 3:
			return c.exec0F3A(&d, vexOp)
		default:
			return fmt.Errorf("unsupported VEX map %d at RIP=0x%x", d.vexMap, c.RIP)
		}
	}

	// Standard 1-byte opcodes
	switch {
	case op < 0x40 && (op&7) < 6:
		// Standard ALU group: 00..05 ADD, 08..0D OR, 10..15 ADC, 18..1D SBB, 20..25 AND, 28..2D SUB, 30..35 XOR, 38..3D CMP
		aluKind := int(op >> 3)
		sub := op & 7
		switch sub {
		case 0: // Eb, Gb
			m := c.decodeModRM(&d)
			afterPC := d.pc
			dst := c.readRM(&d, m, afterPC, 8)
			src := c.GetReg(m.reg, 8, d.hasREX)
			if res, wb := c.aluOp(aluKind, dst, src, 8); wb {
				c.writeRM(&d, m, afterPC, 8, res)
			}
		case 1: // Ev, Gv
			sz := c.opBits(&d, false)
			m := c.decodeModRM(&d)
			afterPC := d.pc
			dst := c.readRM(&d, m, afterPC, sz)
			src := c.GetReg(m.reg, sz, d.hasREX)
			if res, wb := c.aluOp(aluKind, dst, src, sz); wb {
				c.writeRM(&d, m, afterPC, sz, res)
			}
		case 2: // Gb, Eb
			m := c.decodeModRM(&d)
			afterPC := d.pc
			dst := c.GetReg(m.reg, 8, d.hasREX)
			src := c.readRM(&d, m, afterPC, 8)
			if res, wb := c.aluOp(aluKind, dst, src, 8); wb {
				c.SetReg(m.reg, 8, d.hasREX, res)
			}
		case 3: // Gv, Ev
			sz := c.opBits(&d, false)
			m := c.decodeModRM(&d)
			afterPC := d.pc
			dst := c.GetReg(m.reg, sz, d.hasREX)
			src := c.readRM(&d, m, afterPC, sz)
			if res, wb := c.aluOp(aluKind, dst, src, sz); wb {
				c.SetReg(m.reg, sz, d.hasREX, res)
			}
		case 4: // AL, Ib
			imm := uint64(c.fetch8(&d))
			dst := c.GetReg(RAX, 8, d.hasREX)
			if res, wb := c.aluOp(aluKind, dst, imm, 8); wb {
				c.SetReg(RAX, 8, d.hasREX, res)
			}
		case 5: // rAX, Iz
			sz := c.opBits(&d, false)
			var imm uint64
			if sz == 16 {
				imm = uint64(c.fetch16(&d))
			} else {
				imm = uint64(signExtend(uint64(c.fetch32(&d)), 32))
			}
			dst := c.GetReg(RAX, sz, d.hasREX)
			if res, wb := c.aluOp(aluKind, dst, imm, sz); wb {
				c.SetReg(RAX, sz, d.hasREX, res)
			}
		}
		c.RIP = d.pc
		return nil

	case op == 0x0F:
		op2 := c.fetch8(&d)
		return c.exec0F(&d, op2)

	case !c.Mode64 && op >= 0x40 && op <= 0x47: // 32-bit INC r32/r16
		sz := c.opBits(&d, false)
		r := int(op & 7)
		oldCF := c.RFLAGS & FlagCF
		res := c.updateFlagsAdd(c.GetReg(r, sz, false), 1, 0, sz)
		c.RFLAGS = (c.RFLAGS &^ FlagCF) | oldCF
		c.SetReg(r, sz, false, res)
		c.RIP = d.pc
		return nil

	case !c.Mode64 && op >= 0x48 && op <= 0x4F: // 32-bit DEC r32/r16
		sz := c.opBits(&d, false)
		r := int(op & 7)
		oldCF := c.RFLAGS & FlagCF
		res := c.updateFlagsSub(c.GetReg(r, sz, false), 1, 0, sz)
		c.RFLAGS = (c.RFLAGS &^ FlagCF) | oldCF
		c.SetReg(r, sz, false, res)
		c.RIP = d.pc
		return nil

	case op >= 0x50 && op <= 0x57: // PUSH r64/r32/r16
		r := int(op & 7)
		if d.rexB {
			r |= 8
		}
		sz := c.opBits(&d, true)
		val := c.GetReg(r, sz, d.hasREX)
		c.RIP = d.pc
		c.Push(val, sz)
		return nil

	case op >= 0x58 && op <= 0x5F: // POP r64/r32/r16
		r := int(op & 7)
		if d.rexB {
			r |= 8
		}
		sz := c.opBits(&d, true)
		val := c.Pop(sz)
		c.SetReg(r, sz, d.hasREX, val)
		c.RIP = d.pc
		return nil

	case !c.Mode64 && op == 0x60: // PUSHAD / PUSHA
		sz := c.opBits(&d, false)
		tmpSP := c.GetReg(RSP, sz, false)
		for _, r := range []int{RAX, RCX, RDX, RBX, -1, RBP, RSI, RDI} {
			if r == -1 {
				c.Push(tmpSP, sz)
			} else {
				c.Push(c.GetReg(r, sz, false), sz)
			}
		}
		c.RIP = d.pc
		return nil

	case !c.Mode64 && op == 0x61: // POPAD / POPA
		sz := c.opBits(&d, false)
		for _, r := range []int{RDI, RSI, RBP, -1, RBX, RDX, RCX, RAX} {
			v := c.Pop(sz)
			if r != -1 {
				c.SetReg(r, sz, false, v)
			}
		}
		c.RIP = d.pc
		return nil

	case op == 0x63: // MOVSXD r64, r/m32 (in 64-bit); ARPL in 32-bit
		if c.Mode64 {
			m := c.decodeModRM(&d)
			afterPC := d.pc
			if d.rexW {
				v := int64(int32(c.readRM(&d, m, afterPC, 32)))
				c.SetReg(m.reg, 64, d.hasREX, uint64(v))
			} else {
				sz := c.opBits(&d, false)
				v := c.readRM(&d, m, afterPC, sz)
				c.SetReg(m.reg, sz, d.hasREX, v)
			}
		} else {
			_ = c.decodeModRM(&d)
		}
		c.RIP = d.pc
		return nil

	case op == 0x68: // PUSH Iz
		sz := c.opBits(&d, true)
		var imm uint64
		if sz == 16 {
			imm = uint64(c.fetch16(&d))
		} else {
			imm = uint64(int64(int32(c.fetch32(&d))))
		}
		c.Push(imm, sz)
		c.RIP = d.pc
		return nil

	case op == 0x69 || op == 0x6B: // IMUL Gv, Ev, Iz / Ib
		sz := c.opBits(&d, false)
		m := c.decodeModRM(&d)
		afterPC := d.pc
		var imm int64
		if op == 0x6B {
			imm = int64(int8(c.fetch8(&d)))
		} else if sz == 16 {
			imm = int64(int16(c.fetch16(&d)))
		} else {
			imm = int64(int32(c.fetch32(&d)))
		}
		src := signExtend(c.readRM(&d, m, afterPC, sz), sz)
		res, of := imulSigned(src, imm, sz)
		if of {
			c.RFLAGS |= FlagCF | FlagOF
		} else {
			c.RFLAGS &^= FlagCF | FlagOF
		}
		c.SetReg(m.reg, sz, d.hasREX, res)
		c.RIP = d.pc
		return nil

	case op == 0x6A: // PUSH Ib (sign-extended)
		sz := c.opBits(&d, true)
		imm := uint64(int64(int8(c.fetch8(&d))))
		c.Push(imm, sz)
		c.RIP = d.pc
		return nil

	case op >= 0x70 && op <= 0x7F: // Jcc rel8
		rel := int64(int8(c.fetch8(&d)))
		if c.evalCC(op & 0x0f) {
			c.RIP = d.pc + uint64(rel)
			if !c.Mode64 {
				c.RIP &= 0xffffffff
			}
		} else {
			c.RIP = d.pc
		}
		return nil

	case op == 0x80 || op == 0x82: // Grp1 Eb, Ib
		m := c.decodeModRM(&d)
		afterPC := d.pc
		imm := uint64(c.fetch8(&d))
		dst := c.readRM(&d, m, afterPC, 8)
		if res, wb := c.aluOp(m.reg&7, dst, imm, 8); wb {
			c.writeRM(&d, m, afterPC, 8, res)
		}
		c.RIP = d.pc
		return nil

	case op == 0x81 || op == 0x83: // Grp1 Ev, Iz / Ib
		sz := c.opBits(&d, false)
		m := c.decodeModRM(&d)
		afterPC := d.pc
		var imm uint64
		if op == 0x83 {
			imm = uint64(int64(int8(c.fetch8(&d))))
		} else if sz == 16 {
			imm = uint64(c.fetch16(&d))
		} else {
			imm = uint64(int64(int32(c.fetch32(&d))))
		}
		dst := c.readRM(&d, m, afterPC, sz)
		if res, wb := c.aluOp(m.reg&7, dst, imm, sz); wb {
			c.writeRM(&d, m, afterPC, sz, res)
		}
		c.RIP = d.pc
		return nil

	case op == 0x84: // TEST Eb, Gb
		m := c.decodeModRM(&d)
		afterPC := d.pc
		a := c.readRM(&d, m, afterPC, 8)
		b := c.GetReg(m.reg, 8, d.hasREX)
		c.updateFlagsLogic(a&b, 8)
		c.RIP = d.pc
		return nil

	case op == 0x85: // TEST Ev, Gv
		sz := c.opBits(&d, false)
		m := c.decodeModRM(&d)
		afterPC := d.pc
		a := c.readRM(&d, m, afterPC, sz)
		b := c.GetReg(m.reg, sz, d.hasREX)
		c.updateFlagsLogic(a&b, sz)
		c.RIP = d.pc
		return nil

	case op == 0x86: // XCHG Eb, Gb
		m := c.decodeModRM(&d)
		afterPC := d.pc
		a := c.readRM(&d, m, afterPC, 8)
		b := c.GetReg(m.reg, 8, d.hasREX)
		c.writeRM(&d, m, afterPC, 8, b)
		c.SetReg(m.reg, 8, d.hasREX, a)
		c.RIP = d.pc
		return nil

	case op == 0x87: // XCHG Ev, Gv
		sz := c.opBits(&d, false)
		m := c.decodeModRM(&d)
		afterPC := d.pc
		a := c.readRM(&d, m, afterPC, sz)
		b := c.GetReg(m.reg, sz, d.hasREX)
		c.writeRM(&d, m, afterPC, sz, b)
		c.SetReg(m.reg, sz, d.hasREX, a)
		c.RIP = d.pc
		return nil

	case op == 0x88: // MOV Eb, Gb
		m := c.decodeModRM(&d)
		afterPC := d.pc
		c.writeRM(&d, m, afterPC, 8, c.GetReg(m.reg, 8, d.hasREX))
		c.RIP = d.pc
		return nil

	case op == 0x89: // MOV Ev, Gv
		sz := c.opBits(&d, false)
		m := c.decodeModRM(&d)
		afterPC := d.pc
		c.writeRM(&d, m, afterPC, sz, c.GetReg(m.reg, sz, d.hasREX))
		c.RIP = d.pc
		return nil

	case op == 0x8A: // MOV Gb, Eb
		m := c.decodeModRM(&d)
		afterPC := d.pc
		c.SetReg(m.reg, 8, d.hasREX, c.readRM(&d, m, afterPC, 8))
		c.RIP = d.pc
		return nil

	case op == 0x8B: // MOV Gv, Ev
		sz := c.opBits(&d, false)
		m := c.decodeModRM(&d)
		afterPC := d.pc
		c.SetReg(m.reg, sz, d.hasREX, c.readRM(&d, m, afterPC, sz))
		c.RIP = d.pc
		return nil

	case op == 0x8C: // MOV Ev, Sw
		m := c.decodeModRM(&d)
		afterPC := d.pc
		c.writeRM(&d, m, afterPC, 16, 0x2b)
		c.RIP = d.pc
		return nil

	case op == 0x8D: // LEA Gv, M
		sz := c.opBits(&d, false)
		savedSeg := d.seg
		d.seg = segNone // LEA ignores FS/GS segment base!
		m := c.decodeModRM(&d)
		d.seg = savedSeg
		ea := c.eaFor(&d, m, d.pc)
		c.SetReg(m.reg, sz, d.hasREX, ea)
		c.RIP = d.pc
		return nil

	case op == 0x8E: // MOV Sw, Ew
		_ = c.decodeModRM(&d)
		c.RIP = d.pc
		return nil

	case op == 0x8F: // POP Ev
		sz := c.opBits(&d, true)
		m := c.decodeModRM(&d)
		afterPC := d.pc
		v := c.Pop(sz)
		c.writeRM(&d, m, afterPC, sz, v)
		c.RIP = d.pc
		return nil

	case op == 0x90: // NOP / PAUSE (F3 90) / XCHG rAX, r8
		if d.rexB {
			sz := c.opBits(&d, false)
			a := c.GetReg(RAX, sz, d.hasREX)
			b := c.GetReg(R8, sz, d.hasREX)
			c.SetReg(RAX, sz, d.hasREX, b)
			c.SetReg(R8, sz, d.hasREX, a)
		}
		c.RIP = d.pc
		return nil

	case op >= 0x91 && op <= 0x97: // XCHG rAX, r
		sz := c.opBits(&d, false)
		r := int(op & 7)
		if d.rexB {
			r |= 8
		}
		a := c.GetReg(RAX, sz, d.hasREX)
		b := c.GetReg(r, sz, d.hasREX)
		c.SetReg(RAX, sz, d.hasREX, b)
		c.SetReg(r, sz, d.hasREX, a)
		c.RIP = d.pc
		return nil

	case op == 0x98: // CBW / CWDE / CDQE
		if c.Mode64 && d.rexW {
			c.Reg[RAX] = uint64(int64(int32(c.Reg[RAX])))
		} else if d.has66 {
			v := uint16(int16(int8(c.Reg[RAX])))
			c.SetReg(RAX, 16, d.hasREX, uint64(v))
		} else {
			v := uint32(int32(int16(c.Reg[RAX])))
			c.SetReg(RAX, 32, d.hasREX, uint64(v))
		}
		c.RIP = d.pc
		return nil

	case op == 0x99: // CWD / CDQ / CQO
		if c.Mode64 && d.rexW {
			if int64(c.Reg[RAX]) < 0 {
				c.Reg[RDX] = ^uint64(0)
			} else {
				c.Reg[RDX] = 0
			}
		} else if d.has66 {
			if int16(c.Reg[RAX]) < 0 {
				c.SetReg(RDX, 16, d.hasREX, 0xffff)
			} else {
				c.SetReg(RDX, 16, d.hasREX, 0)
			}
		} else {
			if int32(c.Reg[RAX]) < 0 {
				c.SetReg(RDX, 32, d.hasREX, 0xffffffff)
			} else {
				c.SetReg(RDX, 32, d.hasREX, 0)
			}
		}
		c.RIP = d.pc
		return nil

	case op == 0x9B: // FWAIT / WAIT
		c.RIP = d.pc
		return nil

	case op == 0x9C: // PUSHF / PUSHFD / PUSHFQ
		sz := c.opBits(&d, true)
		c.Push(c.RFLAGS|0x2, sz)
		c.RIP = d.pc
		return nil

	case op == 0x9D: // POPF / POPFD / POPFQ
		sz := c.opBits(&d, true)
		v := c.Pop(sz)
		if sz == 16 {
			c.RFLAGS = (c.RFLAGS &^ 0xffff) | (v & 0xffff) | 0x2
		} else {
			c.RFLAGS = (v & 0x003f7fd5) | 0x202
		}
		c.RIP = d.pc
		return nil

	case op == 0x9E: // SAHF
		ah := (c.Reg[RAX] >> 8) & 0xd5
		c.RFLAGS = (c.RFLAGS &^ 0xd5) | ah | 0x2
		c.RIP = d.pc
		return nil

	case op == 0x9F: // LAHF
		ah := (c.RFLAGS & 0xd5) | 0x2
		c.Reg[RAX] = (c.Reg[RAX] &^ 0xff00) | (ah << 8)
		c.RIP = d.pc
		return nil

	case op >= 0xA0 && op <= 0xA3: // MOV AL/rAX, moffs / MOV moffs, AL/rAX
		var off uint64
		if c.Mode64 && !d.has67 {
			off = c.fetch64(&d)
		} else {
			off = uint64(c.fetch32(&d))
		}
		addr := off + c.segBase(d.seg)
		switch op {
		case 0xA0:
			c.SetReg(RAX, 8, d.hasREX, c.ReadMem(addr, 8))
		case 0xA1:
			sz := c.opBits(&d, false)
			c.SetReg(RAX, sz, d.hasREX, c.ReadMem(addr, sz))
		case 0xA2:
			c.WriteMem(addr, 8, c.GetReg(RAX, 8, d.hasREX))
		case 0xA3:
			sz := c.opBits(&d, false)
			c.WriteMem(addr, sz, c.GetReg(RAX, sz, d.hasREX))
		}
		c.RIP = d.pc
		return nil

	case op == 0xA4 || op == 0xA5 || op == 0xA6 || op == 0xA7 || op == 0xAA || op == 0xAB || op == 0xAC || op == 0xAD || op == 0xAE || op == 0xAF:
		c.execStringOp(&d, op)
		c.RIP = d.pc
		return nil

	case op == 0xA8: // TEST AL, Ib
		imm := uint64(c.fetch8(&d))
		c.updateFlagsLogic(c.GetReg(RAX, 8, d.hasREX)&imm, 8)
		c.RIP = d.pc
		return nil

	case op == 0xA9: // TEST rAX, Iz
		sz := c.opBits(&d, false)
		var imm uint64
		if sz == 16 {
			imm = uint64(c.fetch16(&d))
		} else {
			imm = uint64(int64(int32(c.fetch32(&d))))
		}
		c.updateFlagsLogic(c.GetReg(RAX, sz, d.hasREX)&imm, sz)
		c.RIP = d.pc
		return nil

	case op >= 0xB0 && op <= 0xB7: // MOV r8, Ib
		r := int(op & 7)
		if d.rexB {
			r |= 8
		}
		c.SetReg(r, 8, d.hasREX, uint64(c.fetch8(&d)))
		c.RIP = d.pc
		return nil

	case op >= 0xB8 && op <= 0xBF: // MOV r16/32/64, Iv
		r := int(op & 7)
		if d.rexB {
			r |= 8
		}
		if c.Mode64 && d.rexW {
			c.SetReg(r, 64, d.hasREX, c.fetch64(&d))
		} else if d.has66 {
			c.SetReg(r, 16, d.hasREX, uint64(c.fetch16(&d)))
		} else {
			c.SetReg(r, 32, d.hasREX, uint64(c.fetch32(&d)))
		}
		c.RIP = d.pc
		return nil

	case op == 0xC0 || op == 0xC1 || op == 0xD0 || op == 0xD1 || op == 0xD2 || op == 0xD3:
		sz := 8
		if (op & 1) != 0 {
			sz = c.opBits(&d, false)
		}
		m := c.decodeModRM(&d)
		afterPC := d.pc
		var cnt uint
		switch op {
		case 0xC0, 0xC1:
			cnt = uint(c.fetch8(&d))
		case 0xD0, 0xD1:
			cnt = 1
		case 0xD2, 0xD3:
			cnt = uint(c.Reg[RCX] & 0xff)
		}
		val := c.readRM(&d, m, afterPC, sz)
		res := c.shiftOp(m.reg&7, val, cnt, sz)
		c.writeRM(&d, m, afterPC, sz, res)
		c.RIP = d.pc
		return nil

	case op == 0xC2: // RET imm16 (critical for Win32 stdcall!)
		imm := uint64(c.fetch16(&d))
		sz := 32
		if c.Mode64 {
			sz = 64
		}
		retAddr := c.Pop(sz)
		if c.Mode64 {
			c.Reg[RSP] += imm
		} else {
			c.Reg[RSP] = uint64(uint32(c.Reg[RSP]) + uint32(imm))
		}
		c.RIP = retAddr
		return nil

	case op == 0xC3: // RET
		sz := 32
		if c.Mode64 {
			sz = 64
		}
		c.RIP = c.Pop(sz)
		return nil

	case op == 0xC6: // MOV Eb, Ib
		m := c.decodeModRM(&d)
		afterPC := d.pc
		imm := uint64(c.fetch8(&d))
		c.writeRM(&d, m, afterPC, 8, imm)
		c.RIP = d.pc
		return nil

	case op == 0xC7: // MOV Ev, Iz
		sz := c.opBits(&d, false)
		m := c.decodeModRM(&d)
		afterPC := d.pc
		var imm uint64
		if sz == 16 {
			imm = uint64(c.fetch16(&d))
		} else {
			imm = uint64(int64(int32(c.fetch32(&d))))
		}
		c.writeRM(&d, m, afterPC, sz, imm)
		c.RIP = d.pc
		return nil

	case op == 0xC8: // ENTER imm16, imm8
		alloc := uint64(c.fetch16(&d))
		level := c.fetch8(&d) & 0x1f
		sz := c.opBits(&d, true)
		c.Push(c.GetReg(RBP, sz, d.hasREX), sz)
		frameTemp := c.GetReg(RSP, sz, d.hasREX)
		for i := uint8(1); i < level; i++ {
			stride := uint64(sz / 8)
			c.SetReg(RBP, sz, d.hasREX, c.GetReg(RBP, sz, d.hasREX)-stride)
			c.Push(c.ReadMem(c.GetReg(RBP, sz, d.hasREX), sz), sz)
		}
		if level > 0 {
			c.Push(frameTemp, sz)
		}
		c.SetReg(RBP, sz, d.hasREX, frameTemp)
		c.SetReg(RSP, sz, d.hasREX, c.GetReg(RSP, sz, d.hasREX)-alloc)
		c.RIP = d.pc
		return nil

	case op == 0xC9: // LEAVE
		sz := c.opBits(&d, true)
		c.SetReg(RSP, sz, d.hasREX, c.GetReg(RBP, sz, d.hasREX))
		c.SetReg(RBP, sz, d.hasREX, c.Pop(sz))
		c.RIP = d.pc
		return nil

	case op == 0xCC: // INT3
		c.RIP = d.pc
		return nil

	case op == 0xCD: // INT imm8
		vec := c.fetch8(&d)
		c.RIP = d.pc
		switch vec {
		case 0x80:
			if c.OnSyscall != nil {
				return c.OnSyscall(c, SyscallInt80)
			}
		case 0x2E:
			if c.OnSyscall != nil {
				return c.OnSyscall(c, SyscallWinInt2E)
			}
		case 0x03:
			return nil
		}
		return fmt.Errorf("unhandled INT 0x%02x at RIP=0x%x", vec, c.RIP)

	case op >= 0xD8 && op <= 0xDF: // x87 FPU escape
		return c.execX87(&d, op)

	case op >= 0xE0 && op <= 0xE3: // LOOPNE / LOOPE / LOOP / JRCXZ / JECXZ
		rel := int64(int8(c.fetch8(&d)))
		addrBits := 64
		if !c.Mode64 || d.has67 {
			addrBits = 32
		}
		cnt := c.GetReg(RCX, addrBits, true)
		take := false
		if op == 0xE3 {
			take = cnt == 0
		} else {
			cnt--
			c.SetReg(RCX, addrBits, true, cnt)
			switch op {
			case 0xE0: // LOOPNE
				take = cnt != 0 && (c.RFLAGS&FlagZF) == 0
			case 0xE1: // LOOPE
				take = cnt != 0 && (c.RFLAGS&FlagZF) != 0
			case 0xE2: // LOOP
				take = cnt != 0
			}
		}
		if take {
			c.RIP = d.pc + uint64(rel)
			if !c.Mode64 {
				c.RIP &= 0xffffffff
			}
		} else {
			c.RIP = d.pc
		}
		return nil

	case op == 0xE8: // CALL rel32
		var rel int64
		if d.has66 && !c.Mode64 {
			rel = int64(int16(c.fetch16(&d)))
		} else {
			rel = int64(int32(c.fetch32(&d)))
		}
		sz := 32
		if c.Mode64 {
			sz = 64
		}
		c.Push(d.pc, sz)
		c.RIP = d.pc + uint64(rel)
		if !c.Mode64 {
			c.RIP &= 0xffffffff
		}
		return nil

	case op == 0xE9: // JMP rel32
		var rel int64
		if d.has66 && !c.Mode64 {
			rel = int64(int16(c.fetch16(&d)))
		} else {
			rel = int64(int32(c.fetch32(&d)))
		}
		c.RIP = d.pc + uint64(rel)
		if !c.Mode64 {
			c.RIP &= 0xffffffff
		}
		return nil

	case op == 0xEB: // JMP rel8
		rel := int64(int8(c.fetch8(&d)))
		c.RIP = d.pc + uint64(rel)
		if !c.Mode64 {
			c.RIP &= 0xffffffff
		}
		return nil

	case op == 0xF4: // HLT
		c.Halted = true
		c.RIP = d.pc
		return nil

	case op == 0xF5: // CMC
		c.RFLAGS ^= FlagCF
		c.RIP = d.pc
		return nil

	case op == 0xF6 || op == 0xF7: // Grp3 Eb / Ev
		sz := 8
		if op == 0xF7 {
			sz = c.opBits(&d, false)
		}
		m := c.decodeModRM(&d)
		afterPC := d.pc
		switch m.reg & 7 {
		case 0, 1: // TEST Eb/Ev, Ib/Iz
			var imm uint64
			if sz == 8 {
				imm = uint64(c.fetch8(&d))
			} else if sz == 16 {
				imm = uint64(c.fetch16(&d))
			} else {
				imm = uint64(int64(int32(c.fetch32(&d))))
			}
			val := c.readRM(&d, m, afterPC, sz)
			c.updateFlagsLogic(val&imm, sz)
		case 2: // NOT
			val := c.readRM(&d, m, afterPC, sz)
			c.writeRM(&d, m, afterPC, sz, (^val)&maskForBits(sz))
		case 3: // NEG
			val := c.readRM(&d, m, afterPC, sz)
			res := c.updateFlagsSub(0, val, 0, sz)
			c.writeRM(&d, m, afterPC, sz, res)
		case 4: // MUL (unsigned)
			val := c.readRM(&d, m, afterPC, sz)
			c.execMulUnsigned(val, sz, d.hasREX)
		case 5: // IMUL (signed 1-op)
			val := c.readRM(&d, m, afterPC, sz)
			c.execMulSigned1(val, sz, d.hasREX)
		case 6: // DIV (unsigned)
			val := c.readRM(&d, m, afterPC, sz)
			if err := c.execDivUnsigned(val, sz, d.hasREX); err != nil {
				return err
			}
		case 7: // IDIV (signed)
			val := c.readRM(&d, m, afterPC, sz)
			if err := c.execDivSigned(val, sz, d.hasREX); err != nil {
				return err
			}
		}
		c.RIP = d.pc
		return nil

	case op == 0xF8: // CLC
		c.RFLAGS &^= FlagCF
		c.RIP = d.pc
		return nil
	case op == 0xF9: // STC
		c.RFLAGS |= FlagCF
		c.RIP = d.pc
		return nil
	case op == 0xFA: // CLI
		c.RIP = d.pc
		return nil
	case op == 0xFB: // STI
		c.RIP = d.pc
		return nil
	case op == 0xFC: // CLD
		c.RFLAGS &^= FlagDF
		c.RIP = d.pc
		return nil
	case op == 0xFD: // STD
		c.RFLAGS |= FlagDF
		c.RIP = d.pc
		return nil

	case op == 0xFE: // Grp4 INC/DEC Eb
		m := c.decodeModRM(&d)
		afterPC := d.pc
		val := c.readRM(&d, m, afterPC, 8)
		oldCF := c.RFLAGS & FlagCF
		switch m.reg & 7 {
		case 0:
			res := c.updateFlagsAdd(val, 1, 0, 8)
			c.RFLAGS = (c.RFLAGS &^ FlagCF) | oldCF
			c.writeRM(&d, m, afterPC, 8, res)
		case 1:
			res := c.updateFlagsSub(val, 1, 0, 8)
			c.RFLAGS = (c.RFLAGS &^ FlagCF) | oldCF
			c.writeRM(&d, m, afterPC, 8, res)
		default:
			return fmt.Errorf("invalid FE/%d at RIP=0x%x", m.reg&7, c.RIP)
		}
		c.RIP = d.pc
		return nil

	case op == 0xFF: // Grp5 INC/DEC/CALL/JMP/PUSH Ev
		m := c.decodeModRM(&d)
		afterPC := d.pc
		switch m.reg & 7 {
		case 0: // INC Ev
			sz := c.opBits(&d, false)
			val := c.readRM(&d, m, afterPC, sz)
			oldCF := c.RFLAGS & FlagCF
			res := c.updateFlagsAdd(val, 1, 0, sz)
			c.RFLAGS = (c.RFLAGS &^ FlagCF) | oldCF
			c.writeRM(&d, m, afterPC, sz, res)
			c.RIP = d.pc
		case 1: // DEC Ev
			sz := c.opBits(&d, false)
			val := c.readRM(&d, m, afterPC, sz)
			oldCF := c.RFLAGS & FlagCF
			res := c.updateFlagsSub(val, 1, 0, sz)
			c.RFLAGS = (c.RFLAGS &^ FlagCF) | oldCF
			c.writeRM(&d, m, afterPC, sz, res)
			c.RIP = d.pc
		case 2: // CALL near Ev
			sz := 32
			if c.Mode64 {
				sz = 64
			}
			target := c.readRM(&d, m, afterPC, sz)
			c.Push(d.pc, sz)
			c.RIP = target
		case 4: // JMP near Ev
			sz := 32
			if c.Mode64 {
				sz = 64
			}
			c.RIP = c.readRM(&d, m, afterPC, sz)
		case 6: // PUSH Ev
			sz := c.opBits(&d, true)
			val := c.readRM(&d, m, afterPC, sz)
			c.Push(val, sz)
			c.RIP = d.pc
		default:
			return fmt.Errorf("unhandled FF/%d at RIP=0x%x", m.reg&7, c.RIP)
		}
		return nil

	case !c.Mode64 && (op == 0x27 || op == 0x2F || op == 0x37 || op == 0x3F || op == 0xD4 || op == 0xD5 || op == 0xD6):
		// Legacy BCD / SALC in 32-bit mode
		if op == 0xD4 || op == 0xD5 {
			_ = c.fetch8(&d)
		} else if op == 0xD6 { // SALC
			if (c.RFLAGS & FlagCF) != 0 {
				c.SetReg(RAX, 8, false, 0xff)
			} else {
				c.SetReg(RAX, 8, false, 0)
			}
		}
		c.RIP = d.pc
		return nil

	case op == 0xD7: // XLATB
		al := c.GetReg(RAX, 8, true)
		bx := c.Reg[RBX]
		if !c.Mode64 || d.has67 {
			bx &= 0xffffffff
		}
		c.SetReg(RAX, 8, true, c.ReadMem(bx+al+c.segBase(d.seg), 8))
		c.RIP = d.pc
		return nil
	}

	return fmt.Errorf("unimplemented x86 opcode 0x%02x at RIP=0x%x (mode64=%v)", op, c.RIP, c.Mode64)
}

func imulSigned(a, b int64, bitsSize int) (res uint64, of bool) {
	switch bitsSize {
	case 8:
		p := int16(int8(a)) * int16(int8(b))
		return uint64(uint8(p)), p != int16(int8(p))
	case 16:
		p := int32(int16(a)) * int32(int16(b))
		return uint64(uint16(p)), p != int32(int16(p))
	case 32:
		p := int64(int32(a)) * int64(int32(b))
		return uint64(uint32(p)), p != int64(int32(p))
	default:
		hi, lo := imul64Full(a, b)
		signExt := int64(lo) >> 63
		return lo, hi != signExt
	}
}

func imul64Full(a, b int64) (hi int64, lo uint64) {
	neg := (a < 0) != (b < 0)
	ua := uint64(a)
	if a < 0 {
		ua = uint64(-a)
	}
	ub := uint64(b)
	if b < 0 {
		ub = uint64(-b)
	}
	uhi, ulo := bits.Mul64(ua, ub)
	if neg {
		ulo = ^ulo
		uhi = ^uhi
		var carry uint64
		ulo, carry = bits.Add64(ulo, 1, 0)
		uhi += carry
	}
	return int64(uhi), ulo
}

func (c *CPU) execMulUnsigned(src uint64, sz int, hasREX bool) {
	var of bool
	switch sz {
	case 8:
		p := uint16(c.GetReg(RAX, 8, true)) * uint16(src&0xff)
		c.SetReg(RAX, 16, hasREX, uint64(p))
		of = (p >> 8) != 0
	case 16:
		p := uint32(c.GetReg(RAX, 16, hasREX)) * uint32(src&0xffff)
		c.SetReg(RAX, 16, hasREX, uint64(p&0xffff))
		c.SetReg(RDX, 16, hasREX, uint64(p>>16))
		of = (p >> 16) != 0
	case 32:
		p := uint64(c.GetReg(RAX, 32, hasREX)) * uint64(src&0xffffffff)
		c.SetReg(RAX, 32, hasREX, p&0xffffffff)
		c.SetReg(RDX, 32, hasREX, p>>32)
		of = (p >> 32) != 0
	default:
		hi, lo := bits.Mul64(c.Reg[RAX], src)
		c.Reg[RAX] = lo
		c.Reg[RDX] = hi
		of = hi != 0
	}
	if of {
		c.RFLAGS |= FlagCF | FlagOF
	} else {
		c.RFLAGS &^= FlagCF | FlagOF
	}
}

func (c *CPU) execMulSigned1(src uint64, sz int, hasREX bool) {
	var of bool
	switch sz {
	case 8:
		p := int16(int8(c.GetReg(RAX, 8, true))) * int16(int8(src))
		c.SetReg(RAX, 16, hasREX, uint64(uint16(p)))
		of = p != int16(int8(p))
	case 16:
		p := int32(int16(c.GetReg(RAX, 16, hasREX))) * int32(int16(src))
		c.SetReg(RAX, 16, hasREX, uint64(uint16(p)))
		c.SetReg(RDX, 16, hasREX, uint64(uint16(uint32(p)>>16)))
		of = p != int32(int16(p))
	case 32:
		p := int64(int32(c.GetReg(RAX, 32, hasREX))) * int64(int32(src))
		c.SetReg(RAX, 32, hasREX, uint64(uint32(p)))
		c.SetReg(RDX, 32, hasREX, uint64(uint32(uint64(p)>>32)))
		of = p != int64(int32(p))
	default:
		hi, lo := imul64Full(int64(c.Reg[RAX]), int64(src))
		c.Reg[RAX] = lo
		c.Reg[RDX] = uint64(hi)
		of = hi != (int64(lo) >> 63)
	}
	if of {
		c.RFLAGS |= FlagCF | FlagOF
	} else {
		c.RFLAGS &^= FlagCF | FlagOF
	}
}

func (c *CPU) execDivUnsigned(div uint64, sz int, hasREX bool) error {
	if div == 0 {
		return fmt.Errorf("x86 divide by zero at RIP=0x%x", c.RIP)
	}
	switch sz {
	case 8:
		num := uint16(c.GetReg(RAX, 16, hasREX))
		q := num / uint16(div&0xff)
		r := num % uint16(div&0xff)
		c.SetReg(RAX, 16, hasREX, uint64((r<<8)|(q&0xff)))
	case 16:
		num := (uint32(c.GetReg(RDX, 16, hasREX)) << 16) | uint32(c.GetReg(RAX, 16, hasREX))
		q := num / uint32(div&0xffff)
		r := num % uint32(div&0xffff)
		c.SetReg(RAX, 16, hasREX, uint64(q&0xffff))
		c.SetReg(RDX, 16, hasREX, uint64(r&0xffff))
	case 32:
		num := (uint64(c.GetReg(RDX, 32, hasREX)) << 32) | uint64(c.GetReg(RAX, 32, hasREX))
		q := num / (div & 0xffffffff)
		r := num % (div & 0xffffffff)
		c.SetReg(RAX, 32, hasREX, q&0xffffffff)
		c.SetReg(RDX, 32, hasREX, r&0xffffffff)
	default:
		hi := c.Reg[RDX]
		lo := c.Reg[RAX]
		if hi >= div {
			return fmt.Errorf("x86 64-bit DIV overflow at RIP=0x%x", c.RIP)
		}
		q, r := bits.Div64(hi, lo, div)
		c.Reg[RAX] = q
		c.Reg[RDX] = r
	}
	return nil
}

func (c *CPU) execDivSigned(rawDiv uint64, sz int, hasREX bool) error {
	div := signExtend(rawDiv, sz)
	if div == 0 {
		return fmt.Errorf("x86 signed divide by zero at RIP=0x%x", c.RIP)
	}
	switch sz {
	case 8:
		num := int16(uint16(c.GetReg(RAX, 16, hasREX)))
		q := num / int16(div)
		r := num % int16(div)
		res := (uint16(uint8(r)) << 8) | uint16(uint8(q))
		c.SetReg(RAX, 16, hasREX, uint64(res))
	case 16:
		num := int32((uint32(c.GetReg(RDX, 16, hasREX)) << 16) | uint32(c.GetReg(RAX, 16, hasREX)))
		q := num / int32(div)
		r := num % int32(div)
		c.SetReg(RAX, 16, hasREX, uint64(uint16(q)))
		c.SetReg(RDX, 16, hasREX, uint64(uint16(r)))
	case 32:
		num := int64((uint64(c.GetReg(RDX, 32, hasREX)) << 32) | uint64(c.GetReg(RAX, 32, hasREX)))
		q := num / div
		r := num % div
		c.SetReg(RAX, 32, hasREX, uint64(uint32(q)))
		c.SetReg(RDX, 32, hasREX, uint64(uint32(r)))
	default:
		hi := int64(c.Reg[RDX])
		lo := c.Reg[RAX]
		negNum := hi < 0
		var uhi, ulo uint64 = uint64(hi), lo
		if negNum {
			ulo = ^ulo
			uhi = ^uhi
			var carry uint64
			ulo, carry = bits.Add64(ulo, 1, 0)
			uhi += carry
		}
		negDiv := div < 0
		udiv := uint64(div)
		if negDiv {
			udiv = uint64(-div)
		}
		if uhi >= udiv {
			return fmt.Errorf("x86 64-bit IDIV overflow at RIP=0x%x", c.RIP)
		}
		uq, ur := bits.Div64(uhi, ulo, udiv)
		q := int64(uq)
		if negNum != negDiv {
			q = -q
		}
		r := int64(ur)
		if negNum {
			r = -r
		}
		c.Reg[RAX] = uint64(q)
		c.Reg[RDX] = uint64(r)
	}
	return nil
}

func (c *CPU) execStringOp(d *decCtx, op uint8) {
	sz := 8
	if (op & 1) != 0 {
		sz = c.opBits(d, false)
	}
	step := int64(sz / 8)
	if (c.RFLAGS & FlagDF) != 0 {
		step = -step
	}
	addrBits := 64
	if !c.Mode64 || d.has67 {
		addrBits = 32
	}
	isRep := d.repF2 || d.repF3
	srcSegBase := c.segBase(d.seg)

	runOne := func() bool {
		si := c.GetReg(RSI, addrBits, true)
		di := c.GetReg(RDI, addrBits, true)
		switch op {
		case 0xA4, 0xA5: // MOVSB / MOVSW / MOVSD / MOVSQ
			v := c.ReadMem(si+srcSegBase, sz)
			c.WriteMem(di, sz, v)
			c.SetReg(RSI, addrBits, true, uint64(int64(si)+step))
			c.SetReg(RDI, addrBits, true, uint64(int64(di)+step))
			return true
		case 0xAA, 0xAB: // STOSB / STOSW / STOSD / STOSQ
			c.WriteMem(di, sz, c.GetReg(RAX, sz, true))
			c.SetReg(RDI, addrBits, true, uint64(int64(di)+step))
			return true
		case 0xAC, 0xAD: // LODSB / LODSW / LODSD / LODSQ
			c.SetReg(RAX, sz, true, c.ReadMem(si+srcSegBase, sz))
			c.SetReg(RSI, addrBits, true, uint64(int64(si)+step))
			return true
		case 0xAE, 0xAF: // SCASB / SCASW / SCASD / SCASQ
			a := c.GetReg(RAX, sz, true)
			b := c.ReadMem(di, sz)
			c.updateFlagsSub(a, b, 0, sz)
			c.SetReg(RDI, addrBits, true, uint64(int64(di)+step))
			if d.repF3 {
				return (c.RFLAGS & FlagZF) != 0
			}
			if d.repF2 {
				return (c.RFLAGS & FlagZF) == 0
			}
			return false
		case 0xA6, 0xA7: // CMPSB / CMPSW / CMPSD / CMPSQ
			a := c.ReadMem(si+srcSegBase, sz)
			b := c.ReadMem(di, sz)
			c.updateFlagsSub(a, b, 0, sz)
			c.SetReg(RSI, addrBits, true, uint64(int64(si)+step))
			c.SetReg(RDI, addrBits, true, uint64(int64(di)+step))
			if d.repF3 {
				return (c.RFLAGS & FlagZF) != 0
			}
			if d.repF2 {
				return (c.RFLAGS & FlagZF) == 0
			}
			return false
		}
		return false
	}

	if !isRep {
		runOne()
		return
	}
	cnt := c.GetReg(RCX, addrBits, true)
	// Fast bulk slice path for forward REP MOVSB / REP STOSB!
	if step == 1 && cnt > 0 && srcSegBase == 0 {
		if op == 0xA4 {
			si := c.GetReg(RSI, addrBits, true)
			di := c.GetReg(RDI, addrBits, true)
			if srcSl, ok1 := c.Mem.Slice(si, cnt); ok1 {
				if dstSl, ok2 := c.Mem.Slice(di, cnt); ok2 {
					copy(dstSl, srcSl)
					c.SetReg(RSI, addrBits, true, si+cnt)
					c.SetReg(RDI, addrBits, true, di+cnt)
					c.SetReg(RCX, addrBits, true, 0)
					return
				}
			}
		} else if op == 0xAA {
			di := c.GetReg(RDI, addrBits, true)
			val := byte(c.Reg[RAX])
			if dstSl, ok := c.Mem.Slice(di, cnt); ok {
				for i := range dstSl {
					dstSl[i] = val
				}
				c.SetReg(RDI, addrBits, true, di+cnt)
				c.SetReg(RCX, addrBits, true, 0)
				return
			}
		}
	}
	for cnt > 0 {
		cont := runOne()
		cnt--
		c.SetReg(RCX, addrBits, true, cnt)
		if !cont {
			break
		}
	}
}

// Also support 0xA6/0xA7 CMPSB/CMPSD in Step? Let's make sure 0xA6/0xA7 are handled too!
func (c *CPU) exec0F(d *decCtx, op2 uint8) error {
	switch op2 {
	case 0x05: // SYSCALL
		c.RIP = d.pc
		c.Reg[RCX] = c.RIP
		c.Reg[R11] = c.RFLAGS
		if c.OnSyscall != nil {
			return c.OnSyscall(c, SyscallAMD64)
		}
		return fmt.Errorf("unhandled SYSCALL at RIP=0x%x", c.RIP)

	case 0x0B: // UD2
		return fmt.Errorf("x86 UD2 trap at RIP=0x%x", c.RIP)

	case 0x0D, 0x18, 0x19, 0x1A, 0x1B, 0x1C, 0x1D, 0x1E, 0x1F: // PREFETCH / multi-byte NOP / ENDBR64 (F3 0F 1E FA)
		_ = c.decodeModRM(d)
		c.RIP = d.pc
		return nil

	case 0x31: // RDTSC
		tsc := c.Steps * 16
		c.SetReg(RAX, 32, true, tsc&0xffffffff)
		c.SetReg(RDX, 32, true, tsc>>32)
		c.RIP = d.pc
		return nil

	case 0x34: // SYSENTER
		c.RIP = d.pc
		if c.OnSyscall != nil {
			return c.OnSyscall(c, SyscallSysenter)
		}
		return fmt.Errorf("unhandled SYSENTER at RIP=0x%x", c.RIP)

	case 0x38:
		op3 := c.fetch8(d)
		return c.exec0F38(d, op3)

	case 0x3A:
		op3 := c.fetch8(d)
		return c.exec0F3A(d, op3)

	case 0xA2: // CPUID
		leaf := uint32(c.Reg[RAX])
		subleaf := uint32(c.Reg[RCX])
		switch leaf {
		case 0:
			c.SetReg(RAX, 32, true, 0x14)
			c.SetReg(RBX, 32, true, 0x756e6547) // "Genu"
			c.SetReg(RDX, 32, true, 0x49656e69) // "ineI"
			c.SetReg(RCX, 32, true, 0x6c65746e) // "ntel"
		case 1:
			c.SetReg(RAX, 32, true, 0x000806EA)
			c.SetReg(RBX, 32, true, 0x00020800)
			// SSE3, SSSE3, SSE4.1, SSE4.2, POPCNT, OSXSAVE, AVX
			c.SetReg(RCX, 32, true, (1<<0)|(1<<9)|(1<<13)|(1<<19)|(1<<20)|(1<<23)|(1<<26)|(1<<27)|(1<<28))
			// FPU, TSC, CMOV, FXSR, MMX, SSE, SSE2
			c.SetReg(RDX, 32, true, (1<<0)|(1<<4)|(1<<8)|(1<<15)|(1<<23)|(1<<24)|(1<<25)|(1<<26))
		case 7:
			if subleaf == 0 {
				// BMI1, AVX2 (basic), BMI2, ERMS
				c.SetReg(RBX, 32, true, (1<<3)|(1<<8)|(1<<9))
				c.SetReg(RCX, 32, true, 0)
				c.SetReg(RDX, 32, true, 0)
			} else {
				c.SetReg(RBX, 32, true, 0)
				c.SetReg(RCX, 32, true, 0)
				c.SetReg(RDX, 32, true, 0)
			}
			c.SetReg(RAX, 32, true, 0)
		case 0x80000000:
			c.SetReg(RAX, 32, true, 0x80000008)
			c.SetReg(RBX, 32, true, 0)
			c.SetReg(RCX, 32, true, 0)
			c.SetReg(RDX, 32, true, 0)
		case 0x80000001:
			c.SetReg(RAX, 32, true, 0)
			c.SetReg(RBX, 32, true, 0)
			c.SetReg(RCX, 32, true, (1<<0)|(1<<5)) // LAHF_LM, LZCNT
			c.SetReg(RDX, 32, true, (1<<20)|(1<<27)|(1<<29))
		default:
			c.SetReg(RAX, 32, true, 0)
			c.SetReg(RBX, 32, true, 0)
			c.SetReg(RCX, 32, true, 0)
			c.SetReg(RDX, 32, true, 0)
		}
		c.RIP = d.pc
		return nil

	case 0x01: // XGETBV (0F 01 D0) / RDTSCP (0F 01 F9)
		b := c.Mem.Read8(d.pc)
		if b == 0xD0 {
			d.pc++
			c.SetReg(RAX, 32, true, 0x7) // X87 | SSE | AVX enabled
			c.SetReg(RDX, 32, true, 0)
			c.RIP = d.pc
			return nil
		}
		if b == 0xF9 {
			d.pc++
			tsc := c.Steps * 16
			c.SetReg(RAX, 32, true, tsc&0xffffffff)
			c.SetReg(RDX, 32, true, tsc>>32)
			c.SetReg(RCX, 32, true, 0)
			c.RIP = d.pc
			return nil
		}
		_ = c.decodeModRM(d)
		c.RIP = d.pc
		return nil

	case op2 & 0xF0:
	}

	switch {
	case op2 >= 0x40 && op2 <= 0x4F: // CMOVcc Gv, Ev
		sz := c.opBits(d, false)
		m := c.decodeModRM(d)
		afterPC := d.pc
		val := c.readRM(d, m, afterPC, sz)
		if c.evalCC(op2 & 0x0f) {
			c.SetReg(m.reg, sz, d.hasREX, val)
		} else if sz == 32 && c.Mode64 {
			// In x86_64, 32-bit CMOV ALWAYS zero-extends upper 32 bits even when condition is false!
			c.SetReg(m.reg, 32, d.hasREX, c.GetReg(m.reg, 32, d.hasREX))
		}
		c.RIP = d.pc
		return nil

	case op2 >= 0x80 && op2 <= 0x8F: // Jcc rel32
		var rel int64
		if d.has66 && !c.Mode64 {
			rel = int64(int16(c.fetch16(d)))
		} else {
			rel = int64(int32(c.fetch32(d)))
		}
		if c.evalCC(op2 & 0x0f) {
			c.RIP = d.pc + uint64(rel)
			if !c.Mode64 {
				c.RIP &= 0xffffffff
			}
		} else {
			c.RIP = d.pc
		}
		return nil

	case op2 >= 0x90 && op2 <= 0x9F: // SETcc Eb
		m := c.decodeModRM(d)
		afterPC := d.pc
		v := uint64(0)
		if c.evalCC(op2 & 0x0f) {
			v = 1
		}
		c.writeRM(d, m, afterPC, 8, v)
		c.RIP = d.pc
		return nil

	case op2 == 0xA3 || op2 == 0xAB || op2 == 0xB3 || op2 == 0xBB || op2 == 0xBA: // BT / BTS / BTR / BTC
		sz := c.opBits(d, false)
		m := c.decodeModRM(d)
		afterPC := d.pc
		var kind int
		var bitIdx int64
		if op2 == 0xBA {
			kind = m.reg & 7 // 4=BT, 5=BTS, 6=BTR, 7=BTC
			bitIdx = int64(c.fetch8(d))
		} else {
			switch op2 {
			case 0xA3:
				kind = 4
			case 0xAB:
				kind = 5
			case 0xB3:
				kind = 6
			case 0xBB:
				kind = 7
			}
			bitIdx = signExtend(c.GetReg(m.reg, sz, d.hasREX), sz)
		}
		if m.isReg || op2 == 0xBA {
			bpos := uint(bitIdx) & uint(sz-1)
			val := c.readRM(d, m, afterPC, sz)
			if ((val >> bpos) & 1) != 0 {
				c.RFLAGS |= FlagCF
			} else {
				c.RFLAGS &^= FlagCF
			}
			switch kind {
			case 5:
				c.writeRM(d, m, afterPC, sz, val|(uint64(1)<<bpos))
			case 6:
				c.writeRM(d, m, afterPC, sz, val&^(uint64(1)<<bpos))
			case 7:
				c.writeRM(d, m, afterPC, sz, val^(uint64(1)<<bpos))
			}
		} else {
			ea := c.eaFor(d, m, afterPC)
			byteOff := bitIdx >> 3
			if bitIdx < 0 && (bitIdx&7) != 0 {
				byteOff--
			}
			bpos := uint(bitIdx & 7)
			addr := uint64(int64(ea) + byteOff)
			val := c.ReadMem(addr, 8)
			if ((val >> bpos) & 1) != 0 {
				c.RFLAGS |= FlagCF
			} else {
				c.RFLAGS &^= FlagCF
			}
			switch kind {
			case 5:
				c.WriteMem(addr, 8, val|(1<<bpos))
			case 6:
				c.WriteMem(addr, 8, val&^(1<<bpos))
			case 7:
				c.WriteMem(addr, 8, val^(1<<bpos))
			}
		}
		c.RIP = d.pc
		return nil

	case op2 == 0xA4 || op2 == 0xA5 || op2 == 0xAC || op2 == 0xAD: // SHLD / SHRD
		sz := c.opBits(d, false)
		m := c.decodeModRM(d)
		afterPC := d.pc
		var cnt uint
		if op2 == 0xA4 || op2 == 0xAC {
			cnt = uint(c.fetch8(d))
		} else {
			cnt = uint(c.Reg[RCX] & 0xff)
		}
		maskBits := uint(31)
		if sz == 64 {
			maskBits = 63
		}
		cnt &= maskBits
		if cnt > 0 {
			dst := c.readRM(d, m, afterPC, sz)
			src := c.GetReg(m.reg, sz, d.hasREX)
			mask := maskForBits(sz)
			var res uint64
			var cf bool
			if op2 == 0xA4 || op2 == 0xA5 { // SHLD
				if cnt <= uint(sz) {
					cf = ((dst >> (uint(sz) - cnt)) & 1) != 0
					res = ((dst << cnt) | (src >> (uint(sz) - cnt))) & mask
				}
			} else { // SHRD
				if cnt <= uint(sz) {
					cf = ((dst >> (cnt - 1)) & 1) != 0
					res = ((dst >> cnt) | (src << (uint(sz) - cnt))) & mask
				}
			}
			if cf {
				c.RFLAGS |= FlagCF
			} else {
				c.RFLAGS &^= FlagCF
			}
			c.setSZP(res, sz)
			c.writeRM(d, m, afterPC, sz, res)
		}
		c.RIP = d.pc
		return nil

	case op2 == 0xAF: // IMUL Gv, Ev
		sz := c.opBits(d, false)
		m := c.decodeModRM(d)
		afterPC := d.pc
		a := signExtend(c.GetReg(m.reg, sz, d.hasREX), sz)
		b := signExtend(c.readRM(d, m, afterPC, sz), sz)
		res, of := imulSigned(a, b, sz)
		if of {
			c.RFLAGS |= FlagCF | FlagOF
		} else {
			c.RFLAGS &^= FlagCF | FlagOF
		}
		c.SetReg(m.reg, sz, d.hasREX, res)
		c.RIP = d.pc
		return nil

	case op2 == 0xB0 || op2 == 0xB1: // CMPXCHG Eb, Gb / Ev, Gv
		sz := 8
		if op2 == 0xB1 {
			sz = c.opBits(d, false)
		}
		m := c.decodeModRM(d)
		afterPC := d.pc
		dst := c.readRM(d, m, afterPC, sz)
		acc := c.GetReg(RAX, sz, d.hasREX)
		c.updateFlagsSub(acc, dst, 0, sz)
		if (c.RFLAGS & FlagZF) != 0 {
			c.writeRM(d, m, afterPC, sz, c.GetReg(m.reg, sz, d.hasREX))
		} else {
			c.SetReg(RAX, sz, d.hasREX, dst)
		}
		c.RIP = d.pc
		return nil

	case op2 == 0xB6 || op2 == 0xB7: // MOVZX Gv, Eb / Ew
		sz := c.opBits(d, false)
		srcSz := 8
		if op2 == 0xB7 {
			srcSz = 16
		}
		m := c.decodeModRM(d)
		afterPC := d.pc
		val := c.readRM(d, m, afterPC, srcSz)
		c.SetReg(m.reg, sz, d.hasREX, val)
		c.RIP = d.pc
		return nil

	case op2 == 0xB8 && d.repF3: // POPCNT Gv, Ev
		sz := c.opBits(d, false)
		m := c.decodeModRM(d)
		afterPC := d.pc
		val := c.readRM(d, m, afterPC, sz)
		cnt := uint64(bits.OnesCount64(val & maskForBits(sz)))
		c.RFLAGS &^= arithFlagsMask
		if val == 0 {
			c.RFLAGS |= FlagZF
		}
		c.SetReg(m.reg, sz, d.hasREX, cnt)
		c.RIP = d.pc
		return nil

	case op2 == 0xBC: // BSF / TZCNT (F3 0F BC)
		sz := c.opBits(d, false)
		m := c.decodeModRM(d)
		afterPC := d.pc
		val := c.readRM(d, m, afterPC, sz) & maskForBits(sz)
		if d.repF3 { // TZCNT
			var res uint64
			if val == 0 {
				res = uint64(sz)
				c.RFLAGS |= FlagCF
				c.RFLAGS &^= FlagZF
			} else {
				res = uint64(bits.TrailingZeros64(val))
				c.RFLAGS &^= FlagCF
				if res == 0 {
					c.RFLAGS |= FlagZF
				} else {
					c.RFLAGS &^= FlagZF
				}
			}
			c.SetReg(m.reg, sz, d.hasREX, res)
		} else { // BSF
			if val == 0 {
				c.RFLAGS |= FlagZF
			} else {
				c.RFLAGS &^= FlagZF
				c.SetReg(m.reg, sz, d.hasREX, uint64(bits.TrailingZeros64(val)))
			}
		}
		c.RIP = d.pc
		return nil

	case op2 == 0xBD: // BSR / LZCNT (F3 0F BD)
		sz := c.opBits(d, false)
		m := c.decodeModRM(d)
		afterPC := d.pc
		val := c.readRM(d, m, afterPC, sz) & maskForBits(sz)
		if d.repF3 { // LZCNT
			var res uint64
			if val == 0 {
				res = uint64(sz)
				c.RFLAGS |= FlagCF
				c.RFLAGS &^= FlagZF
			} else {
				res = uint64(bits.LeadingZeros64(val) - (64 - sz))
				c.RFLAGS &^= FlagCF
				if res == 0 {
					c.RFLAGS |= FlagZF
				} else {
					c.RFLAGS &^= FlagZF
				}
			}
			c.SetReg(m.reg, sz, d.hasREX, res)
		} else { // BSR
			if val == 0 {
				c.RFLAGS |= FlagZF
			} else {
				c.RFLAGS &^= FlagZF
				c.SetReg(m.reg, sz, d.hasREX, uint64(63-bits.LeadingZeros64(val)))
			}
		}
		c.RIP = d.pc
		return nil

	case op2 == 0xBE || op2 == 0xBF: // MOVSX Gv, Eb / Ew
		sz := c.opBits(d, false)
		srcSz := 8
		if op2 == 0xBF {
			srcSz = 16
		}
		m := c.decodeModRM(d)
		afterPC := d.pc
		sval := signExtend(c.readRM(d, m, afterPC, srcSz), srcSz)
		c.SetReg(m.reg, sz, d.hasREX, uint64(sval))
		c.RIP = d.pc
		return nil

	case op2 == 0xC0 || op2 == 0xC1: // XADD Eb, Gb / Ev, Gv
		sz := 8
		if op2 == 0xC1 {
			sz = c.opBits(d, false)
		}
		m := c.decodeModRM(d)
		afterPC := d.pc
		dst := c.readRM(d, m, afterPC, sz)
		src := c.GetReg(m.reg, sz, d.hasREX)
		sum := c.updateFlagsAdd(dst, src, 0, sz)
		c.SetReg(m.reg, sz, d.hasREX, dst)
		c.writeRM(d, m, afterPC, sz, sum)
		c.RIP = d.pc
		return nil

	case op2 == 0xC7: // CMPXCHG8B / CMPXCHG16B / RDRAND / RDSEED
		m := c.decodeModRM(d)
		afterPC := d.pc
		switch m.reg & 7 {
		case 1:
			if m.isReg {
				return fmt.Errorf("invalid CMPXCHG8B/16B reg at RIP=0x%x", c.RIP)
			}
			ea := c.eaFor(d, m, afterPC)
			if c.Mode64 && d.rexW { // CMPXCHG16B
				mlo := c.Mem.Read64(ea)
				mhi := c.Mem.Read64(ea + 8)
				if mlo == c.Reg[RAX] && mhi == c.Reg[RDX] {
					c.Mem.Write64(ea, c.Reg[RBX])
					c.Mem.Write64(ea+8, c.Reg[RCX])
					c.RFLAGS |= FlagZF
				} else {
					c.Reg[RAX] = mlo
					c.Reg[RDX] = mhi
					c.RFLAGS &^= FlagZF
				}
			} else { // CMPXCHG8B
				m64 := c.Mem.Read64(ea)
				want := (uint64(uint32(c.Reg[RDX])) << 32) | uint64(uint32(c.Reg[RAX]))
				if m64 == want {
					rep := (uint64(uint32(c.Reg[RCX])) << 32) | uint64(uint32(c.Reg[RBX]))
					c.Mem.Write64(ea, rep)
					c.RFLAGS |= FlagZF
				} else {
					c.SetReg(RAX, 32, true, m64&0xffffffff)
					c.SetReg(RDX, 32, true, m64>>32)
					c.RFLAGS &^= FlagZF
				}
			}
		case 6, 7: // RDRAND / RDSEED
			sz := c.opBits(d, false)
			c.SetReg(m.rmReg, sz, d.hasREX, 0x9e3779b97f4a7c15^c.Steps)
			c.RFLAGS = (c.RFLAGS &^ arithFlagsMask) | FlagCF
		}
		c.RIP = d.pc
		return nil

	case op2 >= 0xC8 && op2 <= 0xCF: // BSWAP r16/32/64
		r := int(op2 & 7)
		if d.rexB {
			r |= 8
		}
		if c.Mode64 && d.rexW {
			c.Reg[r] = bits.ReverseBytes64(c.Reg[r])
		} else if d.has66 {
			c.SetReg(r, 16, true, 0) // BSWAP r16 undefined -> zero
		} else {
			c.SetReg(r, 32, true, uint64(bits.ReverseBytes32(uint32(c.Reg[r]))))
		}
		c.RIP = d.pc
		return nil
	}

	// Delegate SSE / SSE2 / AVX 0x0F opcodes
	return c.execSIMD0F(d, op2)
}
