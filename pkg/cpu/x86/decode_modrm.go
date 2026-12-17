package x86

import "encoding/binary"

type segOverride uint8

const (
	segNone segOverride = 0
	segFS   segOverride = 1
	segGS   segOverride = 2
)

type decCtx struct {
	pc       uint64
	has66    bool
	has67    bool
	repF2    bool // REPNE / XACQUIRE / scalar double prefix
	repF3    bool // REP / REPE / scalar float prefix
	lock     bool
	seg      segOverride
	hasREX   bool
	rexW     bool
	rexR     bool
	rexX     bool
	rexB     bool
	isVEX    bool
	vexL     bool // 256-bit YMM when true
	vexVVVV  int  // non-destructive source reg (0..15)
	vexPP    uint8
	vexMap   uint8
}

func (c *CPU) fetch8(d *decCtx) uint8 {
	v := c.Mem.Read8(d.pc)
	d.pc++
	return v
}

func (c *CPU) fetch16(d *decCtx) uint16 {
	v := c.Mem.Read16(d.pc)
	d.pc += 2
	return v
}

func (c *CPU) fetch32(d *decCtx) uint32 {
	v := c.Mem.Read32(d.pc)
	d.pc += 4
	return v
}

func (c *CPU) fetch64(d *decCtx) uint64 {
	v := c.Mem.Read64(d.pc)
	d.pc += 8
	return v
}

func (c *CPU) opBits(d *decCtx, default64 bool) int {
	if c.Mode64 && d.rexW {
		return 64
	}
	if d.has66 {
		return 16
	}
	if c.Mode64 && default64 {
		return 64
	}
	return 32
}

func (c *CPU) segBase(s segOverride) uint64 {
	switch s {
	case segFS:
		return c.FSBase
	case segGS:
		return c.GSBase
	default:
		return 0
	}
}

// modRM holds a decoded ModR/M operand (register + r/m register or effective memory address).
type modRM struct {
	mod   uint8
	reg   int  // 0..15 (includes REX.R)
	rmReg int  // 0..15 (includes REX.B when mod == 3)
	isReg bool // mod == 3
	addr  uint64
}

func (c *CPU) decodeModRM(d *decCtx) modRM {
	b := c.fetch8(d)
	mod := (b >> 6) & 3
	reg := int((b >> 3) & 7)
	rm := int(b & 7)
	if d.rexR {
		reg |= 8
	}
	if mod == 3 {
		rmFull := rm
		if d.rexB {
			rmFull |= 8
		}
		return modRM{mod: 3, reg: reg, rmReg: rmFull, isReg: true}
	}

	addr32 := !c.Mode64 || d.has67
	var ea uint64

	if !c.Mode64 && d.has67 {
		// 16-bit addressing mode (rare in 32-bit protected mode, included for completeness)
		switch rm {
		case 0:
			ea = (c.Reg[RBX] + c.Reg[RSI]) & 0xffff
		case 1:
			ea = (c.Reg[RBX] + c.Reg[RDI]) & 0xffff
		case 2:
			ea = (c.Reg[RBP] + c.Reg[RSI]) & 0xffff
		case 3:
			ea = (c.Reg[RBP] + c.Reg[RDI]) & 0xffff
		case 4:
			ea = c.Reg[RSI] & 0xffff
		case 5:
			ea = c.Reg[RDI] & 0xffff
		case 6:
			if mod == 0 {
				ea = uint64(c.fetch16(d))
			} else {
				ea = c.Reg[RBP] & 0xffff
			}
		case 7:
			ea = c.Reg[RBX] & 0xffff
		}
		if mod == 1 {
			ea = (ea + uint64(int64(int8(c.fetch8(d))))) & 0xffff
		} else if mod == 2 {
			ea = (ea + uint64(c.fetch16(d))) & 0xffff
		}
		ea = (ea + c.segBase(d.seg)) & 0xffffffff
		return modRM{mod: mod, reg: reg, addr: ea}
	}

	if rm == 4 {
		// SIB byte follows
		sib := c.fetch8(d)
		scale := uint((sib >> 6) & 3)
		idx := int((sib >> 3) & 7)
		base := int(sib & 7)
		if d.rexX {
			idx |= 8
		}
		if d.rexB {
			base |= 8
		}

		var baseVal uint64
		hasDisp32NoBase := false
		if (base&7) == 5 && mod == 0 {
			hasDisp32NoBase = true
		} else {
			baseVal = c.Reg[base]
		}

		var idxVal uint64
		if idx != RSP { // index == 4 (RSP, without REX.X -> R12 IS allowed as index!)
			idxVal = c.Reg[idx] << scale
		}

		ea = baseVal + idxVal
		if hasDisp32NoBase {
			disp := int64(int32(c.fetch32(d)))
			ea += uint64(disp)
		} else if mod == 1 {
			disp := int64(int8(c.fetch8(d)))
			ea += uint64(disp)
		} else if mod == 2 {
			disp := int64(int32(c.fetch32(d)))
			ea += uint64(disp)
		}
	} else if rm == 5 && mod == 0 {
		disp := int64(int32(c.fetch32(d)))
		if c.Mode64 {
			// RIP-relative addressing: d.pc is updated AFTER any trailing immediate bytes!
			// Wait: in x86_64, RIP-relative uses the RIP of the NEXT instruction!
			// Because trailing immediate bytes haven't been fetched yet when decodeModRM runs,
			// we mark ripRel and adjust if an immediate is fetched, OR add trailingImm bytes!
			// Even simpler: store disp in ea and handle RIP adjustment via helper or adjustAddr!
			ea = d.pc + uint64(disp)
			// Return with mod=0, rmReg=-1 sentinel so callers with trailing immediates adjust by (finalPC - afterModRM_PC)!
			if addr32 {
				ea &= 0xffffffff
			}
			return modRM{mod: 0, reg: reg, rmReg: -1, addr: ea + c.segBase(d.seg)}
		}
		ea = uint64(disp)
	} else {
		base := rm
		if d.rexB {
			base |= 8
		}
		ea = c.Reg[base]
		if mod == 1 {
			disp := int64(int8(c.fetch8(d)))
			ea += uint64(disp)
		} else if mod == 2 {
			disp := int64(int32(c.fetch32(d)))
			ea += uint64(disp)
		}
	}

	if addr32 {
		ea &= 0xffffffff
	}
	ea += c.segBase(d.seg)
	if !c.Mode64 {
		ea &= 0xffffffff
	}
	return modRM{mod: mod, reg: reg, addr: ea}
}

// eaFor returns the final effective address of m, properly accounting for any trailing
// immediate bytes fetched after decodeModRM in x86_64 RIP-relative mode!
func (c *CPU) eaFor(d *decCtx, m modRM, afterModRMPC uint64) uint64 {
	addr := m.addr
	if m.rmReg == -1 {
		// Add bytes consumed between end of ModR/M displacement and end of instruction
		addr += d.pc - afterModRMPC
		if d.has67 {
			addr &= 0xffffffff
		}
	}
	return addr
}

func (c *CPU) readRM(d *decCtx, m modRM, afterModRMPC uint64, bitsSize int) uint64 {
	if m.isReg {
		return c.GetReg(m.rmReg, bitsSize, d.hasREX)
	}
	return c.ReadMem(c.eaFor(d, m, afterModRMPC), bitsSize)
}

func (c *CPU) writeRM(d *decCtx, m modRM, afterModRMPC uint64, bitsSize int, val uint64) {
	if m.isReg {
		c.SetReg(m.rmReg, bitsSize, d.hasREX, val)
		return
	}
	c.WriteMem(c.eaFor(d, m, afterModRMPC), bitsSize, val)
}

func (c *CPU) readXMM128(d *decCtx, m modRM, afterModRMPC uint64) [16]byte {
	var out [16]byte
	if m.isReg {
		copy(out[:], c.XMM[m.rmReg&15][:16])
		return out
	}
	ea := c.eaFor(d, m, afterModRMPC)
	if sl, ok := c.Mem.Slice(ea, 16); ok {
		copy(out[:], sl)
	} else {
		binary.LittleEndian.PutUint64(out[0:8], c.Mem.Read64(ea))
		binary.LittleEndian.PutUint64(out[8:16], c.Mem.Read64(ea+8))
	}
	return out
}

func (c *CPU) writeXMM128(d *decCtx, m modRM, afterModRMPC uint64, val [16]byte) {
	if m.isReg {
		copy(c.XMM[m.rmReg&15][:16], val[:])
		if d.isVEX {
			c.ClearUpperYMM(m.rmReg)
		}
		return
	}
	ea := c.eaFor(d, m, afterModRMPC)
	if !c.Mem.WriteBytes(ea, val[:]) {
		c.Mem.Write64(ea, binary.LittleEndian.Uint64(val[0:8]))
		c.Mem.Write64(ea+8, binary.LittleEndian.Uint64(val[8:16]))
	}
}

func (c *CPU) readYMM256(d *decCtx, m modRM, afterModRMPC uint64) [32]byte {
	var out [32]byte
	if m.isReg {
		copy(out[:], c.XMM[m.rmReg&15][:32])
		return out
	}
	ea := c.eaFor(d, m, afterModRMPC)
	if sl, ok := c.Mem.Slice(ea, 32); ok {
		copy(out[:], sl)
	} else {
		for i := 0; i < 4; i++ {
			binary.LittleEndian.PutUint64(out[i*8:(i+1)*8], c.Mem.Read64(ea+uint64(i*8)))
		}
	}
	return out
}
