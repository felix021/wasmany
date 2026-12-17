package x86

import (
	"encoding/binary"
	"fmt"
	"math"
)

func (c *CPU) src1XMM(d *decCtx, dstReg int) [16]byte {
	var out [16]byte
	reg := dstReg
	if d.isVEX {
		reg = d.vexVVVV
	}
	copy(out[:], c.XMM[reg&15][:16])
	return out
}

func (c *CPU) setDstXMM(d *decCtx, dstReg int, val [16]byte) {
	copy(c.XMM[dstReg&15][:16], val[:])
	if d.isVEX {
		c.ClearUpperYMM(dstReg)
	}
}

func (c *CPU) execSIMD0F(d *decCtx, op2 uint8) error {
	switch op2 {
	case 0x10: // MOVUPS / MOVUPD (66) / MOVSS (F3) / MOVSD (F2) xmm, xmm/m
		m := c.decodeModRM(d)
		afterPC := d.pc
		if d.repF3 { // MOVSS
			if m.isReg {
				dst := c.src1XMM(d, m.reg)
				copy(dst[0:4], c.XMM[m.rmReg&15][0:4])
				c.setDstXMM(d, m.reg, dst)
			} else {
				var dst [16]byte
				binary.LittleEndian.PutUint32(dst[0:4], c.Mem.Read32(c.eaFor(d, m, afterPC)))
				c.setDstXMM(d, m.reg, dst)
			}
		} else if d.repF2 { // MOVSD
			if m.isReg {
				dst := c.src1XMM(d, m.reg)
				copy(dst[0:8], c.XMM[m.rmReg&15][0:8])
				c.setDstXMM(d, m.reg, dst)
			} else {
				var dst [16]byte
				binary.LittleEndian.PutUint64(dst[0:8], c.Mem.Read64(c.eaFor(d, m, afterPC)))
				c.setDstXMM(d, m.reg, dst)
			}
		} else if d.isVEX && d.vexL {
			y := c.readYMM256(d, m, afterPC)
			copy(c.XMM[m.reg&15][:32], y[:])
		} else {
			c.setDstXMM(d, m.reg, c.readXMM128(d, m, afterPC))
		}
		c.RIP = d.pc
		return nil

	case 0x11: // MOVUPS / MOVUPD / MOVSS / MOVSD xmm/m, xmm
		m := c.decodeModRM(d)
		afterPC := d.pc
		if d.repF3 {
			if m.isReg {
				dst := c.src1XMM(d, m.rmReg)
				copy(dst[0:4], c.XMM[m.reg&15][0:4])
				c.setDstXMM(d, m.rmReg, dst)
			} else {
				c.Mem.Write32(c.eaFor(d, m, afterPC), c.XMMGetU32(m.reg, 0))
			}
		} else if d.repF2 {
			if m.isReg {
				dst := c.src1XMM(d, m.rmReg)
				copy(dst[0:8], c.XMM[m.reg&15][0:8])
				c.setDstXMM(d, m.rmReg, dst)
			} else {
				c.Mem.Write64(c.eaFor(d, m, afterPC), c.XMMGetU64(m.reg, 0))
			}
		} else if d.isVEX && d.vexL {
			if m.isReg {
				copy(c.XMM[m.rmReg&15][:32], c.XMM[m.reg&15][:32])
			} else {
				c.Mem.WriteBytes(c.eaFor(d, m, afterPC), c.XMM[m.reg&15][:32])
			}
		} else {
			var src [16]byte
			copy(src[:], c.XMM[m.reg&15][:16])
			c.writeXMM128(d, m, afterPC, src)
		}
		c.RIP = d.pc
		return nil

	case 0x12: // MOVLPS / MOVLPD / MOVHLPS / MOVDDUP (F2) / MOVSLDUP (F3)
		m := c.decodeModRM(d)
		afterPC := d.pc
		if d.repF2 { // MOVDDUP
			var lo uint64
			if m.isReg {
				lo = c.XMMGetU64(m.rmReg, 0)
			} else {
				lo = c.Mem.Read64(c.eaFor(d, m, afterPC))
			}
			var dst [16]byte
			binary.LittleEndian.PutUint64(dst[0:8], lo)
			binary.LittleEndian.PutUint64(dst[8:16], lo)
			c.setDstXMM(d, m.reg, dst)
		} else if m.isReg { // MOVHLPS
			dst := c.src1XMM(d, m.reg)
			copy(dst[0:8], c.XMM[m.rmReg&15][8:16])
			c.setDstXMM(d, m.reg, dst)
		} else { // MOVLPS / MOVLPD
			dst := c.src1XMM(d, m.reg)
			binary.LittleEndian.PutUint64(dst[0:8], c.Mem.Read64(c.eaFor(d, m, afterPC)))
			c.setDstXMM(d, m.reg, dst)
		}
		c.RIP = d.pc
		return nil

	case 0x13: // MOVLPS / MOVLPD m64, xmm
		m := c.decodeModRM(d)
		afterPC := d.pc
		if !m.isReg {
			c.Mem.Write64(c.eaFor(d, m, afterPC), c.XMMGetU64(m.reg, 0))
		}
		c.RIP = d.pc
		return nil

	case 0x14, 0x15: // UNPCKLPS/PD (14), UNPCKHPS/PD (15)
		m := c.decodeModRM(d)
		afterPC := d.pc
		a := c.src1XMM(d, m.reg)
		b := c.readXMM128(d, m, afterPC)
		var dst [16]byte
		if d.has66 { // 64-bit elements
			if op2 == 0x14 {
				copy(dst[0:8], a[0:8])
				copy(dst[8:16], b[0:8])
			} else {
				copy(dst[0:8], a[8:16])
				copy(dst[8:16], b[8:16])
			}
		} else { // 32-bit elements
			off := 0
			if op2 == 0x15 {
				off = 8
			}
			copy(dst[0:4], a[off:off+4])
			copy(dst[4:8], b[off:off+4])
			copy(dst[8:12], a[off+4:off+8])
			copy(dst[12:16], b[off+4:off+8])
		}
		c.setDstXMM(d, m.reg, dst)
		c.RIP = d.pc
		return nil

	case 0x16: // MOVHPS / MOVHPD / MOVLHPS / MOVSHDUP (F3)
		m := c.decodeModRM(d)
		afterPC := d.pc
		if m.isReg { // MOVLHPS
			dst := c.src1XMM(d, m.reg)
			copy(dst[8:16], c.XMM[m.rmReg&15][0:8])
			c.setDstXMM(d, m.reg, dst)
		} else {
			dst := c.src1XMM(d, m.reg)
			binary.LittleEndian.PutUint64(dst[8:16], c.Mem.Read64(c.eaFor(d, m, afterPC)))
			c.setDstXMM(d, m.reg, dst)
		}
		c.RIP = d.pc
		return nil

	case 0x17: // MOVHPS / MOVHPD m64, xmm
		m := c.decodeModRM(d)
		afterPC := d.pc
		if !m.isReg {
			c.Mem.Write64(c.eaFor(d, m, afterPC), c.XMMGetU64(m.reg, 1))
		}
		c.RIP = d.pc
		return nil

	case 0x28, 0x6F, 0xF0: // MOVAPS / MOVAPD / MOVDQA (66 0F 6F) / MOVDQU (F3 0F 6F) / LDDQU (F2 0F F0)
		m := c.decodeModRM(d)
		afterPC := d.pc
		if d.isVEX && d.vexL {
			y := c.readYMM256(d, m, afterPC)
			copy(c.XMM[m.reg&15][:32], y[:])
		} else {
			c.setDstXMM(d, m.reg, c.readXMM128(d, m, afterPC))
		}
		c.RIP = d.pc
		return nil

	case 0x29, 0x2B, 0x7F, 0xE7: // MOVAPS / MOVAPD / MOVNTPS / MOVDQA / MOVDQU / MOVNTDQ xmm/m, xmm
		m := c.decodeModRM(d)
		afterPC := d.pc
		if d.isVEX && d.vexL {
			if m.isReg {
				copy(c.XMM[m.rmReg&15][:32], c.XMM[m.reg&15][:32])
			} else {
				c.Mem.WriteBytes(c.eaFor(d, m, afterPC), c.XMM[m.reg&15][:32])
			}
		} else {
			var src [16]byte
			copy(src[:], c.XMM[m.reg&15][:16])
			c.writeXMM128(d, m, afterPC, src)
		}
		c.RIP = d.pc
		return nil

	case 0x2A: // CVTSI2SS (F3) / CVTSI2SD (F2)
		m := c.decodeModRM(d)
		afterPC := d.pc
		sz := 32
		if c.Mode64 && d.rexW {
			sz = 64
		}
		ival := signExtend(c.readRM(d, m, afterPC, sz), sz)
		dst := c.src1XMM(d, m.reg)
		if d.repF3 {
			binary.LittleEndian.PutUint32(dst[0:4], math.Float32bits(float32(ival)))
		} else if d.repF2 {
			binary.LittleEndian.PutUint64(dst[0:8], math.Float64bits(float64(ival)))
		}
		c.setDstXMM(d, m.reg, dst)
		c.RIP = d.pc
		return nil

	case 0x2C, 0x2D: // CVTTSS2SI / CVTSS2SI (F3), CVTTSD2SI / CVTSD2SI (F2)
		m := c.decodeModRM(d)
		afterPC := d.pc
		outSz := 32
		if c.Mode64 && d.rexW {
			outSz = 64
		}
		var fval float64
		if d.repF3 {
			var bits32 uint32
			if m.isReg {
				bits32 = c.XMMGetU32(m.rmReg, 0)
			} else {
				bits32 = c.Mem.Read32(c.eaFor(d, m, afterPC))
			}
			fval = float64(math.Float32frombits(bits32))
		} else {
			var bits64 uint64
			if m.isReg {
				bits64 = c.XMMGetU64(m.rmReg, 0)
			} else {
				bits64 = c.Mem.Read64(c.eaFor(d, m, afterPC))
			}
			fval = math.Float64frombits(bits64)
		}
		if op2 == 0x2D {
			fval = math.RoundToEven(fval)
		}
		if outSz == 64 {
			c.SetReg(m.reg, 64, d.hasREX, uint64(int64(fval)))
		} else {
			c.SetReg(m.reg, 32, d.hasREX, uint64(uint32(int32(fval))))
		}
		c.RIP = d.pc
		return nil

	case 0x2E, 0x2F: // UCOMISS / UCOMISD / COMISS / COMISD
		m := c.decodeModRM(d)
		afterPC := d.pc
		var a, b float64
		if d.has66 {
			a = c.XMMGetF64(m.reg, 0)
			if m.isReg {
				b = c.XMMGetF64(m.rmReg, 0)
			} else {
				b = c.Mem.ReadF64(c.eaFor(d, m, afterPC))
			}
		} else {
			a = float64(c.XMMGetF32(m.reg, 0))
			if m.isReg {
				b = float64(c.XMMGetF32(m.rmReg, 0))
			} else {
				b = float64(c.Mem.ReadF32(c.eaFor(d, m, afterPC)))
			}
		}
		c.RFLAGS &^= arithFlagsMask
		if math.IsNaN(a) || math.IsNaN(b) {
			c.RFLAGS |= FlagZF | FlagPF | FlagCF
		} else if a > b {
			// ZF=0, PF=0, CF=0
		} else if a < b {
			c.RFLAGS |= FlagCF
		} else {
			c.RFLAGS |= FlagZF
		}
		c.RIP = d.pc
		return nil

	case 0x50: // MOVMSKPS / MOVMSKPD (66)
		m := c.decodeModRM(d)
		src := c.XMM[m.rmReg&15]
		var mask uint64
		if d.has66 {
			if (src[7] & 0x80) != 0 {
				mask |= 1
			}
			if (src[15] & 0x80) != 0 {
				mask |= 2
			}
		} else {
			for i := 0; i < 4; i++ {
				if (src[i*4+3] & 0x80) != 0 {
					mask |= 1 << i
				}
			}
		}
		c.SetReg(m.reg, 32, d.hasREX, mask)
		c.RIP = d.pc
		return nil

	case 0x51, 0x58, 0x59, 0x5C, 0x5D, 0x5E, 0x5F: // SQRT, ADD, MUL, SUB, MIN, DIV, MAX (SS/SD/PS/PD)
		m := c.decodeModRM(d)
		afterPC := d.pc
		a := c.src1XMM(d, m.reg)
		if d.repF3 { // Scalar F32
			af := math.Float32frombits(binary.LittleEndian.Uint32(a[0:4]))
			var bf float32
			if m.isReg {
				bf = c.XMMGetF32(m.rmReg, 0)
			} else {
				bf = c.Mem.ReadF32(c.eaFor(d, m, afterPC))
			}
			rf := floatOp32(op2, af, bf)
			binary.LittleEndian.PutUint32(a[0:4], math.Float32bits(rf))
			c.setDstXMM(d, m.reg, a)
		} else if d.repF2 { // Scalar F64
			af := math.Float64frombits(binary.LittleEndian.Uint64(a[0:8]))
			var bf float64
			if m.isReg {
				bf = c.XMMGetF64(m.rmReg, 0)
			} else {
				bf = c.Mem.ReadF64(c.eaFor(d, m, afterPC))
			}
			rf := floatOp64(op2, af, bf)
			binary.LittleEndian.PutUint64(a[0:8], math.Float64bits(rf))
			c.setDstXMM(d, m.reg, a)
		} else if d.has66 { // Packed F64
			b := c.readXMM128(d, m, afterPC)
			for i := 0; i < 2; i++ {
				af := math.Float64frombits(binary.LittleEndian.Uint64(a[i*8 : (i+1)*8]))
				bf := math.Float64frombits(binary.LittleEndian.Uint64(b[i*8 : (i+1)*8]))
				binary.LittleEndian.PutUint64(a[i*8:(i+1)*8], math.Float64bits(floatOp64(op2, af, bf)))
			}
			c.setDstXMM(d, m.reg, a)
		} else { // Packed F32
			b := c.readXMM128(d, m, afterPC)
			for i := 0; i < 4; i++ {
				af := math.Float32frombits(binary.LittleEndian.Uint32(a[i*4 : (i+1)*4]))
				bf := math.Float32frombits(binary.LittleEndian.Uint32(b[i*4 : (i+1)*4]))
				binary.LittleEndian.PutUint32(a[i*4:(i+1)*4], math.Float32bits(floatOp32(op2, af, bf)))
			}
			c.setDstXMM(d, m.reg, a)
		}
		c.RIP = d.pc
		return nil

	case 0x54, 0x55, 0x56, 0x57, 0xDB, 0xDF, 0xEB, 0xEF: // ANDPS/PD/PAND, ANDNPS/PANDN, ORPS/POR, XORPS/PXOR
		m := c.decodeModRM(d)
		afterPC := d.pc
		lanes := 16
		if d.isVEX && d.vexL {
			lanes = 32
		}
		var a, b [32]byte
		srcReg := m.reg
		if d.isVEX {
			srcReg = d.vexVVVV
		}
		copy(a[:lanes], c.XMM[srcReg&15][:lanes])
		if lanes == 32 {
			b = c.readYMM256(d, m, afterPC)
		} else {
			b16 := c.readXMM128(d, m, afterPC)
			copy(b[:16], b16[:])
		}
		var out [32]byte
		for i := 0; i < lanes; i++ {
			switch op2 {
			case 0x54, 0xDB:
				out[i] = a[i] & b[i]
			case 0x55, 0xDF:
				out[i] = (^a[i]) & b[i]
			case 0x56, 0xEB:
				out[i] = a[i] | b[i]
			case 0x57, 0xEF:
				out[i] = a[i] ^ b[i]
			}
		}
		copy(c.XMM[m.reg&15][:32], out[:])
		c.RIP = d.pc
		return nil

	case 0x5A: // CVTSS2SD (F3) / CVTSD2SS (F2) / CVTPS2PD / CVTPD2PS (66)
		m := c.decodeModRM(d)
		afterPC := d.pc
		dst := c.src1XMM(d, m.reg)
		if d.repF3 { // CVTSS2SD
			var f float32
			if m.isReg {
				f = c.XMMGetF32(m.rmReg, 0)
			} else {
				f = c.Mem.ReadF32(c.eaFor(d, m, afterPC))
			}
			binary.LittleEndian.PutUint64(dst[0:8], math.Float64bits(float64(f)))
		} else if d.repF2 { // CVTSD2SS
			var f float64
			if m.isReg {
				f = c.XMMGetF64(m.rmReg, 0)
			} else {
				f = c.Mem.ReadF64(c.eaFor(d, m, afterPC))
			}
			binary.LittleEndian.PutUint32(dst[0:4], math.Float32bits(float32(f)))
		} else if d.has66 { // CVTPD2PS
			b := c.readXMM128(d, m, afterPC)
			clear(dst[:])
			for i := 0; i < 2; i++ {
				f := math.Float64frombits(binary.LittleEndian.Uint64(b[i*8 : (i+1)*8]))
				binary.LittleEndian.PutUint32(dst[i*4:(i+1)*4], math.Float32bits(float32(f)))
			}
		} else { // CVTPS2PD
			var b [8]byte
			if m.isReg {
				copy(b[:], c.XMM[m.rmReg&15][0:8])
			} else {
				binary.LittleEndian.PutUint64(b[:], c.Mem.Read64(c.eaFor(d, m, afterPC)))
			}
			for i := 0; i < 2; i++ {
				f := math.Float32frombits(binary.LittleEndian.Uint32(b[i*4 : (i+1)*4]))
				binary.LittleEndian.PutUint64(dst[i*8:(i+1)*8], math.Float64bits(float64(f)))
			}
		}
		c.setDstXMM(d, m.reg, dst)
		c.RIP = d.pc
		return nil

	case 0x5B: // CVTDQ2PS / CVTPS2DQ (66) / CVTTPS2DQ (F3)
		m := c.decodeModRM(d)
		afterPC := d.pc
		b := c.readXMM128(d, m, afterPC)
		var dst [16]byte
		for i := 0; i < 4; i++ {
			if d.has66 {
				f := math.RoundToEven(float64(math.Float32frombits(binary.LittleEndian.Uint32(b[i*4 : (i+1)*4]))))
				binary.LittleEndian.PutUint32(dst[i*4:(i+1)*4], uint32(int32(f)))
			} else if d.repF3 {
				f := math.Float32frombits(binary.LittleEndian.Uint32(b[i*4 : (i+1)*4]))
				binary.LittleEndian.PutUint32(dst[i*4:(i+1)*4], uint32(int32(f)))
			} else {
				iv := int32(binary.LittleEndian.Uint32(b[i*4 : (i+1)*4]))
				binary.LittleEndian.PutUint32(dst[i*4:(i+1)*4], math.Float32bits(float32(iv)))
			}
		}
		c.setDstXMM(d, m.reg, dst)
		c.RIP = d.pc
		return nil

	case 0x60, 0x61, 0x62, 0x68, 0x69, 0x6A, 0x6C, 0x6D: // PUNPCKLBW/WD/DQ/QDQ & PUNPCKHBW/WD/DQ/QDQ
		m := c.decodeModRM(d)
		afterPC := d.pc
		a := c.src1XMM(d, m.reg)
		b := c.readXMM128(d, m, afterPC)
		var dst [16]byte
		elem := 1
		switch op2 {
		case 0x61, 0x69:
			elem = 2
		case 0x62, 0x6A:
			elem = 4
		case 0x6C, 0x6D:
			elem = 8
		}
		base := 0
		if op2 == 0x68 || op2 == 0x69 || op2 == 0x6A || op2 == 0x6D {
			base = 8
		}
		n := 8 / elem
		for i := 0; i < n; i++ {
			copy(dst[i*2*elem:(i*2+1)*elem], a[base+i*elem:base+(i+1)*elem])
			copy(dst[(i*2+1)*elem:(i*2+2)*elem], b[base+i*elem:base+(i+1)*elem])
		}
		c.setDstXMM(d, m.reg, dst)
		c.RIP = d.pc
		return nil

	case 0x63, 0x67, 0x6B: // PACKSSWB (63), PACKUSWB (67), PACKSSDW (6B)
		m := c.decodeModRM(d)
		afterPC := d.pc
		a := c.src1XMM(d, m.reg)
		b := c.readXMM128(d, m, afterPC)
		var dst [16]byte
		if op2 == 0x6B {
			for i := 0; i < 8; i++ {
				var v int32
				if i < 4 {
					v = int32(binary.LittleEndian.Uint32(a[i*4 : (i+1)*4]))
				} else {
					v = int32(binary.LittleEndian.Uint32(b[(i-4)*4 : (i-3)*4]))
				}
				if v > 32767 {
					v = 32767
				} else if v < -32768 {
					v = -32768
				}
				binary.LittleEndian.PutUint16(dst[i*2:(i+1)*2], uint16(int16(v)))
			}
		} else {
			for i := 0; i < 16; i++ {
				var v int16
				if i < 8 {
					v = int16(binary.LittleEndian.Uint16(a[i*2 : (i+1)*2]))
				} else {
					v = int16(binary.LittleEndian.Uint16(b[(i-8)*2 : (i-7)*2]))
				}
				if op2 == 0x67 {
					if v < 0 {
						dst[i] = 0
					} else if v > 255 {
						dst[i] = 255
					} else {
						dst[i] = byte(v)
					}
				} else {
					if v < -128 {
						dst[i] = 0x80
					} else if v > 127 {
						dst[i] = 0x7f
					} else {
						dst[i] = byte(int8(v))
					}
				}
			}
		}
		c.setDstXMM(d, m.reg, dst)
		c.RIP = d.pc
		return nil

	case 0x64, 0x65, 0x66, 0x74, 0x75, 0x76: // PCMPGTB/W/D (64..66), PCMPEQB/W/D (74..76)
		m := c.decodeModRM(d)
		afterPC := d.pc
		a := c.src1XMM(d, m.reg)
		b := c.readXMM128(d, m, afterPC)
		var dst [16]byte
		switch op2 {
		case 0x74, 0x64:
			for i := 0; i < 16; i++ {
				cond := false
				if op2 == 0x74 {
					cond = a[i] == b[i]
				} else {
					cond = int8(a[i]) > int8(b[i])
				}
				if cond {
					dst[i] = 0xff
				}
			}
		case 0x75, 0x65:
			for i := 0; i < 8; i++ {
				av := int16(binary.LittleEndian.Uint16(a[i*2 : (i+1)*2]))
				bv := int16(binary.LittleEndian.Uint16(b[i*2 : (i+1)*2]))
				if (op2 == 0x75 && av == bv) || (op2 == 0x65 && av > bv) {
					binary.LittleEndian.PutUint16(dst[i*2:(i+1)*2], 0xffff)
				}
			}
		case 0x76, 0x66:
			for i := 0; i < 4; i++ {
				av := int32(binary.LittleEndian.Uint32(a[i*4 : (i+1)*4]))
				bv := int32(binary.LittleEndian.Uint32(b[i*4 : (i+1)*4]))
				if (op2 == 0x76 && av == bv) || (op2 == 0x66 && av > bv) {
					binary.LittleEndian.PutUint32(dst[i*4:(i+1)*4], 0xffffffff)
				}
			}
		}
		c.setDstXMM(d, m.reg, dst)
		c.RIP = d.pc
		return nil

	case 0x6E: // MOVD / MOVQ xmm, r/m32/64
		m := c.decodeModRM(d)
		afterPC := d.pc
		var dst [16]byte
		if c.Mode64 && d.rexW {
			binary.LittleEndian.PutUint64(dst[0:8], c.readRM(d, m, afterPC, 64))
		} else {
			binary.LittleEndian.PutUint32(dst[0:4], uint32(c.readRM(d, m, afterPC, 32)))
		}
		c.setDstXMM(d, m.reg, dst)
		c.RIP = d.pc
		return nil

	case 0x7E: // MOVD / MOVQ r/m32/64, xmm (66) OR MOVQ xmm, xmm/m64 (F3)
		m := c.decodeModRM(d)
		afterPC := d.pc
		if d.repF3 { // MOVQ xmm, xmm/m64
			var dst [16]byte
			if m.isReg {
				copy(dst[0:8], c.XMM[m.rmReg&15][0:8])
			} else {
				binary.LittleEndian.PutUint64(dst[0:8], c.Mem.Read64(c.eaFor(d, m, afterPC)))
			}
			c.setDstXMM(d, m.reg, dst)
		} else {
			if c.Mode64 && d.rexW {
				c.writeRM(d, m, afterPC, 64, c.XMMGetU64(m.reg, 0))
			} else {
				c.writeRM(d, m, afterPC, 32, uint64(c.XMMGetU32(m.reg, 0)))
			}
		}
		c.RIP = d.pc
		return nil

	case 0xD6: // MOVQ xmm/m64, xmm (66 0F D6)
		m := c.decodeModRM(d)
		afterPC := d.pc
		if m.isReg {
			var dst [16]byte
			copy(dst[0:8], c.XMM[m.reg&15][0:8])
			c.setDstXMM(d, m.rmReg, dst)
		} else {
			c.Mem.Write64(c.eaFor(d, m, afterPC), c.XMMGetU64(m.reg, 0))
		}
		c.RIP = d.pc
		return nil

	case 0x70: // PSHUFD (66) / PSHUFHW (F3) / PSHUFLW (F2)
		m := c.decodeModRM(d)
		afterPC := d.pc
		imm := c.fetch8(d)
		src := c.readXMM128(d, m, afterPC)
		var dst [16]byte
		if d.repF3 { // PSHUFHW
			copy(dst[0:8], src[0:8])
			for i := 0; i < 4; i++ {
				sel := int((imm >> (i * 2)) & 3)
				copy(dst[8+i*2:10+i*2], src[8+sel*2:10+sel*2])
			}
		} else if d.repF2 { // PSHUFLW
			copy(dst[8:16], src[8:16])
			for i := 0; i < 4; i++ {
				sel := int((imm >> (i * 2)) & 3)
				copy(dst[i*2:2+i*2], src[sel*2:2+sel*2])
			}
		} else { // PSHUFD
			for i := 0; i < 4; i++ {
				sel := int((imm >> (i * 2)) & 3)
				copy(dst[i*4:4+i*4], src[sel*4:4+sel*4])
			}
		}
		c.setDstXMM(d, m.reg, dst)
		c.RIP = d.pc
		return nil

	case 0x71, 0x72, 0x73: // Immediate XMM shifts PSRLW/D/Q/DQ, PSRAW/D, PSLLW/D/Q/DQ
		m := c.decodeModRM(d)
		imm := uint(c.fetch8(d))
		dstReg := m.rmReg
		if d.isVEX {
			dstReg = d.vexVVVV
		}
		var v [16]byte
		copy(v[:], c.XMM[m.rmReg&15][:16])
		switch op2 {
		case 0x71: // words
			for i := 0; i < 8; i++ {
				w := binary.LittleEndian.Uint16(v[i*2 : i*2+2])
				switch m.reg & 7 {
				case 2: // PSRLW
					if imm > 15 {
						w = 0
					} else {
						w >>= imm
					}
				case 4: // PSRAW
					if imm > 15 {
						w = uint16(int16(w) >> 15)
					} else {
						w = uint16(int16(w) >> imm)
					}
				case 6: // PSLLW
					if imm > 15 {
						w = 0
					} else {
						w <<= imm
					}
				}
				binary.LittleEndian.PutUint16(v[i*2:i*2+2], w)
			}
		case 0x72: // dwords
			for i := 0; i < 4; i++ {
				dw := binary.LittleEndian.Uint32(v[i*4 : i*4+4])
				switch m.reg & 7 {
				case 2:
					if imm > 31 {
						dw = 0
					} else {
						dw >>= imm
					}
				case 4:
					if imm > 31 {
						dw = uint32(int32(dw) >> 31)
					} else {
						dw = uint32(int32(dw) >> imm)
					}
				case 6:
					if imm > 31 {
						dw = 0
					} else {
						dw <<= imm
					}
				}
				binary.LittleEndian.PutUint32(v[i*4:i*4+4], dw)
			}
		case 0x73: // qwords & DQ byte shifts
			switch m.reg & 7 {
			case 2: // PSRLQ
				for i := 0; i < 2; i++ {
					qw := binary.LittleEndian.Uint64(v[i*8 : i*8+8])
					if imm > 63 {
						qw = 0
					} else {
						qw >>= imm
					}
					binary.LittleEndian.PutUint64(v[i*8:i*8+8], qw)
				}
			case 3: // PSRLDQ (byte shift right)
				var tmp [16]byte
				if imm < 16 {
					copy(tmp[:16-imm], v[imm:])
				}
				v = tmp
			case 6: // PSLLQ
				for i := 0; i < 2; i++ {
					qw := binary.LittleEndian.Uint64(v[i*8 : i*8+8])
					if imm > 63 {
						qw = 0
					} else {
						qw <<= imm
					}
					binary.LittleEndian.PutUint64(v[i*8:i*8+8], qw)
				}
			case 7: // PSLLDQ (byte shift left)
				var tmp [16]byte
				if imm < 16 {
					copy(tmp[imm:], v[:16-imm])
				}
				v = tmp
			}
		}
		c.setDstXMM(d, dstReg, v)
		c.RIP = d.pc
		return nil

	case 0x77: // EMMS / VZEROUPPER / VZEROALL
		if d.isVEX {
			for i := 0; i < 16; i++ {
				if d.vexL {
					clear(c.XMM[i][:32])
				} else {
					clear(c.XMM[i][16:32])
				}
			}
		}
		c.RIP = d.pc
		return nil

	case 0xAE: // LDMXCSR / STMXCSR / SFENCE / LFENCE / MFENCE
		m := c.decodeModRM(d)
		afterPC := d.pc
		if !m.isReg {
			ea := c.eaFor(d, m, afterPC)
			switch m.reg & 7 {
			case 2: // LDMXCSR
				c.MXCSR = c.Mem.Read32(ea)
			case 3: // STMXCSR
				c.Mem.Write32(ea, c.MXCSR)
			}
		}
		c.RIP = d.pc
		return nil

	case 0xC2: // CMPPS / CMPPD / CMPSS / CMPSD
		m := c.decodeModRM(d)
		afterPC := d.pc
		b := c.readXMM128(d, m, afterPC)
		imm := c.fetch8(d)
		a := c.src1XMM(d, m.reg)
		if d.repF3 {
			if cmpFloatPred(float64(math.Float32frombits(binary.LittleEndian.Uint32(a[0:4]))), float64(math.Float32frombits(binary.LittleEndian.Uint32(b[0:4]))), imm) {
				binary.LittleEndian.PutUint32(a[0:4], 0xffffffff)
			} else {
				binary.LittleEndian.PutUint32(a[0:4], 0)
			}
		} else if d.repF2 {
			if cmpFloatPred(math.Float64frombits(binary.LittleEndian.Uint64(a[0:8])), math.Float64frombits(binary.LittleEndian.Uint64(b[0:8])), imm) {
				binary.LittleEndian.PutUint64(a[0:8], 0xffffffffffffffff)
			} else {
				binary.LittleEndian.PutUint64(a[0:8], 0)
			}
		} else if d.has66 {
			for i := 0; i < 2; i++ {
				if cmpFloatPred(math.Float64frombits(binary.LittleEndian.Uint64(a[i*8:(i+1)*8])), math.Float64frombits(binary.LittleEndian.Uint64(b[i*8:(i+1)*8])), imm) {
					binary.LittleEndian.PutUint64(a[i*8:(i+1)*8], 0xffffffffffffffff)
				} else {
					binary.LittleEndian.PutUint64(a[i*8:(i+1)*8], 0)
				}
			}
		} else {
			for i := 0; i < 4; i++ {
				if cmpFloatPred(float64(math.Float32frombits(binary.LittleEndian.Uint32(a[i*4:(i+1)*4]))), float64(math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:(i+1)*4]))), imm) {
					binary.LittleEndian.PutUint32(a[i*4:(i+1)*4], 0xffffffff)
				} else {
					binary.LittleEndian.PutUint32(a[i*4:(i+1)*4], 0)
				}
			}
		}
		c.setDstXMM(d, m.reg, a)
		c.RIP = d.pc
		return nil

	case 0xC4: // PINSRW xmm, r/m16, imm8
		m := c.decodeModRM(d)
		afterPC := d.pc
		var w uint16
		if m.isReg {
			w = uint16(c.GetReg(m.rmReg, 16, true))
		} else {
			w = c.Mem.Read16(c.eaFor(d, m, afterPC))
		}
		imm := int(c.fetch8(d) & 7)
		dst := c.src1XMM(d, m.reg)
		binary.LittleEndian.PutUint16(dst[imm*2:imm*2+2], w)
		c.setDstXMM(d, m.reg, dst)
		c.RIP = d.pc
		return nil

	case 0xC5: // PEXTRW r32, xmm, imm8
		m := c.decodeModRM(d)
		imm := int(c.fetch8(d) & 7)
		w := binary.LittleEndian.Uint16(c.XMM[m.rmReg&15][imm*2 : imm*2+2])
		c.SetReg(m.reg, 32, d.hasREX, uint64(w))
		c.RIP = d.pc
		return nil

	case 0xC6: // SHUFPS / SHUFPD
		m := c.decodeModRM(d)
		afterPC := d.pc
		b := c.readXMM128(d, m, afterPC)
		imm := c.fetch8(d)
		a := c.src1XMM(d, m.reg)
		var dst [16]byte
		if d.has66 { // SHUFPD
			s0 := int(imm & 1)
			s1 := int((imm >> 1) & 1)
			copy(dst[0:8], a[s0*8:s0*8+8])
			copy(dst[8:16], b[s1*8:s1*8+8])
		} else { // SHUFPS
			for i := 0; i < 2; i++ {
				sel := int((imm >> (i * 2)) & 3)
				copy(dst[i*4:i*4+4], a[sel*4:sel*4+4])
			}
			for i := 2; i < 4; i++ {
				sel := int((imm >> (i * 2)) & 3)
				copy(dst[i*4:i*4+4], b[sel*4:sel*4+4])
			}
		}
		c.setDstXMM(d, m.reg, dst)
		c.RIP = d.pc
		return nil

	case 0xD4, 0xFB, 0xFC, 0xFD, 0xFE, 0xF8, 0xF9, 0xFA: // PADDQ(D4), PSUBQ(FB), PADDB/W/D(FC..FE), PSUBB/W/D(F8..FA)
		m := c.decodeModRM(d)
		afterPC := d.pc
		a := c.src1XMM(d, m.reg)
		b := c.readXMM128(d, m, afterPC)
		var dst [16]byte
		switch op2 {
		case 0xFC, 0xF8:
			for i := 0; i < 16; i++ {
				if op2 == 0xFC {
					dst[i] = a[i] + b[i]
				} else {
					dst[i] = a[i] - b[i]
				}
			}
		case 0xFD, 0xF9:
			for i := 0; i < 8; i++ {
				av := binary.LittleEndian.Uint16(a[i*2 : i*2+2])
				bv := binary.LittleEndian.Uint16(b[i*2 : i*2+2])
				if op2 == 0xFD {
					binary.LittleEndian.PutUint16(dst[i*2:i*2+2], av+bv)
				} else {
					binary.LittleEndian.PutUint16(dst[i*2:i*2+2], av-bv)
				}
			}
		case 0xFE, 0xFA:
			for i := 0; i < 4; i++ {
				av := binary.LittleEndian.Uint32(a[i*4 : i*4+4])
				bv := binary.LittleEndian.Uint32(b[i*4 : i*4+4])
				if op2 == 0xFE {
					binary.LittleEndian.PutUint32(dst[i*4:i*4+4], av+bv)
				} else {
					binary.LittleEndian.PutUint32(dst[i*4:i*4+4], av-bv)
				}
			}
		case 0xD4, 0xFB:
			for i := 0; i < 2; i++ {
				av := binary.LittleEndian.Uint64(a[i*8 : i*8+8])
				bv := binary.LittleEndian.Uint64(b[i*8 : i*8+8])
				if op2 == 0xD4 {
					binary.LittleEndian.PutUint64(dst[i*8:i*8+8], av+bv)
				} else {
					binary.LittleEndian.PutUint64(dst[i*8:i*8+8], av-bv)
				}
			}
		}
		c.setDstXMM(d, m.reg, dst)
		c.RIP = d.pc
		return nil

	case 0xD5, 0xF4: // PMULLW (D5), PMULUDQ (F4)
		m := c.decodeModRM(d)
		afterPC := d.pc
		a := c.src1XMM(d, m.reg)
		b := c.readXMM128(d, m, afterPC)
		var dst [16]byte
		if op2 == 0xD5 {
			for i := 0; i < 8; i++ {
				av := int16(binary.LittleEndian.Uint16(a[i*2 : i*2+2]))
				bv := int16(binary.LittleEndian.Uint16(b[i*2 : i*2+2]))
				binary.LittleEndian.PutUint16(dst[i*2:i*2+2], uint16(av*bv))
			}
		} else {
			for i := 0; i < 2; i++ {
				av := uint64(binary.LittleEndian.Uint32(a[i*8 : i*8+4]))
				bv := uint64(binary.LittleEndian.Uint32(b[i*8 : i*8+4]))
				binary.LittleEndian.PutUint64(dst[i*8:i*8+8], av*bv)
			}
		}
		c.setDstXMM(d, m.reg, dst)
		c.RIP = d.pc
		return nil

	case 0xD7: // PMOVMSKB r32, xmm (super critical for glibc/musl strlen/memchr/strcmp!)
		m := c.decodeModRM(d)
		var mask uint32
		if d.isVEX && d.vexL {
			src := c.XMM[m.rmReg&15]
			for i := 0; i < 32; i++ {
				if (src[i] & 0x80) != 0 {
					mask |= 1 << i
				}
			}
		} else {
			src := c.XMM[m.rmReg&15]
			for i := 0; i < 16; i++ {
				if (src[i] & 0x80) != 0 {
					mask |= 1 << i
				}
			}
		}
		c.SetReg(m.reg, 32, d.hasREX, uint64(mask))
		c.RIP = d.pc
		return nil

	case 0xD8, 0xD9, 0xDA, 0xDC, 0xDD, 0xDE, 0xEA, 0xEE: // PSUBUSB/W, PMINUB(DA), PADDUSB/W, PMAXUB(DE), PMINSW(EA), PMAXSW(EE)
		m := c.decodeModRM(d)
		afterPC := d.pc
		a := c.src1XMM(d, m.reg)
		b := c.readXMM128(d, m, afterPC)
		var dst [16]byte
		switch op2 {
		case 0xDA: // PMINUB
			for i := 0; i < 16; i++ {
				if a[i] < b[i] {
					dst[i] = a[i]
				} else {
					dst[i] = b[i]
				}
			}
		case 0xDE: // PMAXUB
			for i := 0; i < 16; i++ {
				if a[i] > b[i] {
					dst[i] = a[i]
				} else {
					dst[i] = b[i]
				}
			}
		case 0xD8: // PSUBUSB
			for i := 0; i < 16; i++ {
				if a[i] > b[i] {
					dst[i] = a[i] - b[i]
				}
			}
		case 0xDC: // PADDUSB
			for i := 0; i < 16; i++ {
				s := uint16(a[i]) + uint16(b[i])
				if s > 255 {
					s = 255
				}
				dst[i] = byte(s)
			}
		case 0xEA, 0xEE: // PMINSW / PMAXSW
			for i := 0; i < 8; i++ {
				av := int16(binary.LittleEndian.Uint16(a[i*2 : i*2+2]))
				bv := int16(binary.LittleEndian.Uint16(b[i*2 : i*2+2]))
				r := av
				if (op2 == 0xEA && bv < av) || (op2 == 0xEE && bv > av) {
					r = bv
				}
				binary.LittleEndian.PutUint16(dst[i*2:i*2+2], uint16(r))
			}
		default:
			dst = a
		}
		c.setDstXMM(d, m.reg, dst)
		c.RIP = d.pc
		return nil

	case 0xD1, 0xD2, 0xD3, 0xE1, 0xE2, 0xF1, 0xF2, 0xF3: // Vector-count shifts PSRLW/D/Q, PSRAW/D, PSLLW/D/Q
		m := c.decodeModRM(d)
		afterPC := d.pc
		a := c.src1XMM(d, m.reg)
		b := c.readXMM128(d, m, afterPC)
		cnt := binary.LittleEndian.Uint64(b[0:8])
		var dst [16]byte
		switch op2 {
		case 0xD1, 0xE1, 0xF1:
			for i := 0; i < 8; i++ {
				w := binary.LittleEndian.Uint16(a[i*2 : i*2+2])
				if op2 == 0xD1 {
					if cnt <= 15 {
						binary.LittleEndian.PutUint16(dst[i*2:i*2+2], w>>cnt)
					}
				} else if op2 == 0xE1 {
					s := cnt
					if s > 15 {
						s = 15
					}
					binary.LittleEndian.PutUint16(dst[i*2:i*2+2], uint16(int16(w)>>s))
				} else if cnt <= 15 {
					binary.LittleEndian.PutUint16(dst[i*2:i*2+2], w<<cnt)
				}
			}
		case 0xD2, 0xE2, 0xF2:
			for i := 0; i < 4; i++ {
				dw := binary.LittleEndian.Uint32(a[i*4 : i*4+4])
				if op2 == 0xD2 {
					if cnt <= 31 {
						binary.LittleEndian.PutUint32(dst[i*4:i*4+4], dw>>cnt)
					}
				} else if op2 == 0xE2 {
					s := cnt
					if s > 31 {
						s = 31
					}
					binary.LittleEndian.PutUint32(dst[i*4:i*4+4], uint32(int32(dw)>>s))
				} else if cnt <= 31 {
					binary.LittleEndian.PutUint32(dst[i*4:i*4+4], dw<<cnt)
				}
			}
		case 0xD3, 0xF3:
			for i := 0; i < 2; i++ {
				qw := binary.LittleEndian.Uint64(a[i*8 : i*8+8])
				if op2 == 0xD3 && cnt <= 63 {
					binary.LittleEndian.PutUint64(dst[i*8:i*8+8], qw>>cnt)
				} else if op2 == 0xF3 && cnt <= 63 {
					binary.LittleEndian.PutUint64(dst[i*8:i*8+8], qw<<cnt)
				}
			}
		}
		c.setDstXMM(d, m.reg, dst)
		c.RIP = d.pc
		return nil
	}

	return fmt.Errorf("unimplemented 0x0F opcode 0x%02x at RIP=0x%x", op2, c.RIP)
}

func (c *CPU) exec0F38(d *decCtx, op3 uint8) error {
	m := c.decodeModRM(d)
	afterPC := d.pc
	switch op3 {
	case 0x00: // PSHUFB
		a := c.src1XMM(d, m.reg)
		b := c.readXMM128(d, m, afterPC)
		var dst [16]byte
		for i := 0; i < 16; i++ {
			if (b[i] & 0x80) != 0 {
				dst[i] = 0
			} else {
				dst[i] = a[b[i]&0x0f]
			}
		}
		c.setDstXMM(d, m.reg, dst)
	case 0x17: // PTEST
		a := c.XMM[m.reg&15]
		b := c.readXMM128(d, m, afterPC)
		var andAcc, andnAcc byte
		for i := 0; i < 16; i++ {
			andAcc |= a[i] & b[i]
			andnAcc |= (^a[i]) & b[i]
		}
		c.RFLAGS &^= arithFlagsMask
		if andAcc == 0 {
			c.RFLAGS |= FlagZF
		}
		if andnAcc == 0 {
			c.RFLAGS |= FlagCF
		}
	case 0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x30, 0x31, 0x32, 0x33, 0x34, 0x35: // PMOVSX* / PMOVZX*
		b := c.readXMM128(d, m, afterPC)
		var dst [16]byte
		switch op3 {
		case 0x30, 0x20: // BW
			for i := 0; i < 8; i++ {
				var v uint16
				if op3 == 0x30 {
					v = uint16(b[i])
				} else {
					v = uint16(int16(int8(b[i])))
				}
				binary.LittleEndian.PutUint16(dst[i*2:i*2+2], v)
			}
		case 0x31, 0x21: // BD
			for i := 0; i < 4; i++ {
				var v uint32
				if op3 == 0x31 {
					v = uint32(b[i])
				} else {
					v = uint32(int32(int8(b[i])))
				}
				binary.LittleEndian.PutUint32(dst[i*4:i*4+4], v)
			}
		case 0x33, 0x23: // WD
			for i := 0; i < 4; i++ {
				w := binary.LittleEndian.Uint16(b[i*2 : i*2+2])
				var v uint32
				if op3 == 0x33 {
					v = uint32(w)
				} else {
					v = uint32(int32(int16(w)))
				}
				binary.LittleEndian.PutUint32(dst[i*4:i*4+4], v)
			}
		case 0x35, 0x25: // DQ
			for i := 0; i < 2; i++ {
				dw := binary.LittleEndian.Uint32(b[i*4 : i*4+4])
				var v uint64
				if op3 == 0x35 {
					v = uint64(dw)
				} else {
					v = uint64(int64(int32(dw)))
				}
				binary.LittleEndian.PutUint64(dst[i*8:i*8+8], v)
			}
		default:
			dst = b
		}
		c.setDstXMM(d, m.reg, dst)
	case 0x29: // PCMPEQQ
		a := c.src1XMM(d, m.reg)
		b := c.readXMM128(d, m, afterPC)
		var dst [16]byte
		for i := 0; i < 2; i++ {
			if binary.LittleEndian.Uint64(a[i*8:i*8+8]) == binary.LittleEndian.Uint64(b[i*8:i*8+8]) {
				binary.LittleEndian.PutUint64(dst[i*8:i*8+8], ^uint64(0))
			}
		}
		c.setDstXMM(d, m.reg, dst)
	case 0x38, 0x39, 0x3A, 0x3B, 0x3C, 0x3D, 0x3E, 0x3F: // PMINSB/SD/UW/UD, PMAXSB/SD/UW/UD
		a := c.src1XMM(d, m.reg)
		b := c.readXMM128(d, m, afterPC)
		var dst [16]byte
		for i := 0; i < 4; i++ {
			av := binary.LittleEndian.Uint32(a[i*4 : i*4+4])
			bv := binary.LittleEndian.Uint32(b[i*4 : i*4+4])
			r := av
			switch op3 {
			case 0x39: // PMINSD
				if int32(bv) < int32(av) {
					r = bv
				}
			case 0x3B: // PMINUD
				if bv < av {
					r = bv
				}
			case 0x3D: // PMAXSD
				if int32(bv) > int32(av) {
					r = bv
				}
			case 0x3F: // PMAXUD
				if bv > av {
					r = bv
				}
			}
			binary.LittleEndian.PutUint32(dst[i*4:i*4+4], r)
		}
		c.setDstXMM(d, m.reg, dst)
	case 0x40: // PMULLD
		a := c.src1XMM(d, m.reg)
		b := c.readXMM128(d, m, afterPC)
		var dst [16]byte
		for i := 0; i < 4; i++ {
			av := int32(binary.LittleEndian.Uint32(a[i*4 : i*4+4]))
			bv := int32(binary.LittleEndian.Uint32(b[i*4 : i*4+4]))
			binary.LittleEndian.PutUint32(dst[i*4:i*4+4], uint32(av*bv))
		}
		c.setDstXMM(d, m.reg, dst)
	case 0xF2, 0xF5, 0xF6, 0xF7: // BMI1/BMI2: ANDN (F2), BZHI (F5), MULX/ADCX/ADOX (F6), BEXTR/SHLX/SARX/SHRX (F7)
		sz := 32
		if c.Mode64 && d.rexW {
			sz = 64
		}
		v1 := c.GetReg(d.vexVVVV, sz, true)
		v2 := c.readRM(d, m, afterPC, sz)
		switch op3 {
		case 0xF2: // ANDN
			res := c.updateFlagsLogic((^v1)&v2, sz)
			c.SetReg(m.reg, sz, true, res)
		case 0xF5: // BZHI
			idx := uint(v1 & 0xff)
			var res uint64
			if idx >= uint(sz) {
				res = v2
				c.RFLAGS |= FlagCF
			} else {
				res = v2 & ((uint64(1) << idx) - 1)
				c.RFLAGS &^= FlagCF
			}
			c.setSZP(res, sz)
			c.SetReg(m.reg, sz, true, res)
		case 0xF7: // SHLX (66) / SARX (F3) / SHRX (F2) / BEXTR (none)
			maskBits := uint(31)
			if sz == 64 {
				maskBits = 63
			}
			// Note: in SHLX/SARX/SHRX, v2 is first source (r/m), v1 (vex.vvvv) is count!
			cnt := uint(v1) & maskBits
			var res uint64
			if d.has66 { // SHLX
				res = (v2 << cnt) & maskForBits(sz)
			} else if d.repF2 { // SHRX
				res = (v2 >> cnt) & maskForBits(sz)
			} else if d.repF3 { // SARX
				res = uint64(signExtend(v2, sz)>>cnt) & maskForBits(sz)
			} else { // BEXTR
				start := uint(v1 & 0xff)
				length := uint((v1 >> 8) & 0xff)
				if start < uint(sz) && length > 0 {
					shifted := v2 >> start
					if length < uint(sz) {
						res = shifted & ((uint64(1) << length) - 1)
					} else {
						res = shifted
					}
				}
				c.setSZP(res, sz)
			}
			c.SetReg(m.reg, sz, true, res)
		}
	default:
		return fmt.Errorf("unimplemented 0F 38 0x%02x at RIP=0x%x", op3, c.RIP)
	}
	c.RIP = d.pc
	return nil
}

func (c *CPU) exec0F3A(d *decCtx, op3 uint8) error {
	m := c.decodeModRM(d)
	afterPC := d.pc
	switch op3 {
	case 0x08, 0x09, 0x0A, 0x0B: // ROUNDPS, ROUNDPD, ROUNDSS, ROUNDSD
		b := c.readXMM128(d, m, afterPC)
		imm := c.fetch8(d)
		a := c.src1XMM(d, m.reg)
		roundFn := func(f float64) float64 {
			switch imm & 3 {
			case 0:
				return math.RoundToEven(f)
			case 1:
				return math.Floor(f)
			case 2:
				return math.Ceil(f)
			default:
				return math.Trunc(f)
			}
		}
		switch op3 {
		case 0x0A: // ROUNDSS
			f := float64(math.Float32frombits(binary.LittleEndian.Uint32(b[0:4])))
			binary.LittleEndian.PutUint32(a[0:4], math.Float32bits(float32(roundFn(f))))
		case 0x0B: // ROUNDSD
			f := math.Float64frombits(binary.LittleEndian.Uint64(b[0:8]))
			binary.LittleEndian.PutUint64(a[0:8], math.Float64bits(roundFn(f)))
		case 0x08: // ROUNDPS
			for i := 0; i < 4; i++ {
				f := float64(math.Float32frombits(binary.LittleEndian.Uint32(b[i*4 : i*4+4])))
				binary.LittleEndian.PutUint32(a[i*4:i*4+4], math.Float32bits(float32(roundFn(f))))
			}
		case 0x09: // ROUNDPD
			for i := 0; i < 2; i++ {
				f := math.Float64frombits(binary.LittleEndian.Uint64(b[i*8 : i*8+8]))
				binary.LittleEndian.PutUint64(a[i*8:i*8+8], math.Float64bits(roundFn(f)))
			}
		}
		c.setDstXMM(d, m.reg, a)

	case 0x0F: // PALIGNR
		b := c.readXMM128(d, m, afterPC)
		imm := int(c.fetch8(d))
		a := c.src1XMM(d, m.reg)
		var cat [32]byte
		copy(cat[0:16], b[:])
		copy(cat[16:32], a[:])
		var dst [16]byte
		if imm < 32 {
			end := imm + 16
			if end > 32 {
				end = 32
			}
			copy(dst[:end-imm], cat[imm:end])
		}
		c.setDstXMM(d, m.reg, dst)

	case 0x14: // PEXTRB r/m8, xmm, imm8
		imm := int(c.fetch8(d) & 15)
		val := uint64(c.XMM[m.reg&15][imm])
		if m.isReg {
			c.SetReg(m.rmReg, 32, d.hasREX, val)
		} else {
			c.Mem.Write8(c.eaFor(d, m, afterPC), uint8(val))
		}

	case 0x16: // PEXTRD / PEXTRQ r/m32/64, xmm, imm8
		imm := c.fetch8(d)
		if c.Mode64 && d.rexW {
			v := c.XMMGetU64(m.reg, int(imm&1))
			c.writeRM(d, m, afterPC, 64, v)
		} else {
			v := uint64(c.XMMGetU32(m.reg, int(imm&3)))
			c.writeRM(d, m, afterPC, 32, v)
		}

	case 0x20: // PINSRB xmm, r32/m8, imm8
		var v uint8
		if m.isReg {
			v = uint8(c.GetReg(m.rmReg, 32, d.hasREX))
			imm := int(c.fetch8(d) & 15)
			dst := c.src1XMM(d, m.reg)
			dst[imm] = v
			c.setDstXMM(d, m.reg, dst)
		} else {
			imm := int(c.fetch8(d) & 15)
			v = c.Mem.Read8(c.eaFor(d, m, afterPC))
			dst := c.src1XMM(d, m.reg)
			dst[imm] = v
			c.setDstXMM(d, m.reg, dst)
		}

	case 0x22: // PINSRD / PINSRQ
		if c.Mode64 && d.rexW {
			imm := int(c.fetch8(d) & 1)
			v := c.readRM(d, m, afterPC, 64)
			dst := c.src1XMM(d, m.reg)
			binary.LittleEndian.PutUint64(dst[imm*8:imm*8+8], v)
			c.setDstXMM(d, m.reg, dst)
		} else {
			imm := int(c.fetch8(d) & 3)
			v := uint32(c.readRM(d, m, afterPC, 32))
			dst := c.src1XMM(d, m.reg)
			binary.LittleEndian.PutUint32(dst[imm*4:imm*4+4], v)
			c.setDstXMM(d, m.reg, dst)
		}

	default:
		return fmt.Errorf("unimplemented 0F 3A 0x%02x at RIP=0x%x", op3, c.RIP)
	}
	c.RIP = d.pc
	return nil
}

func floatOp32(op uint8, a, b float32) float32 {
	switch op {
	case 0x51:
		return float32(math.Sqrt(float64(b)))
	case 0x58:
		return a + b
	case 0x59:
		return a * b
	case 0x5C:
		return a - b
	case 0x5D:
		if a < b {
			return a
		}
		return b
	case 0x5E:
		return a / b
	case 0x5F:
		if a > b {
			return a
		}
		return b
	}
	return a
}

func floatOp64(op uint8, a, b float64) float64 {
	switch op {
	case 0x51:
		return math.Sqrt(b)
	case 0x58:
		return a + b
	case 0x59:
		return a * b
	case 0x5C:
		return a - b
	case 0x5D:
		if a < b {
			return a
		}
		return b
	case 0x5E:
		return a / b
	case 0x5F:
		if a > b {
			return a
		}
		return b
	}
	return a
}

func cmpFloatPred(a, b float64, imm uint8) bool {
	unord := math.IsNaN(a) || math.IsNaN(b)
	switch imm & 7 {
	case 0: // EQ
		return !unord && a == b
	case 1: // LT
		return !unord && a < b
	case 2: // LE
		return !unord && a <= b
	case 3: // UNORD
		return unord
	case 4: // NEQ
		return unord || a != b
	case 5: // NLT
		return unord || !(a < b)
	case 6: // NLE
		return unord || !(a <= b)
	case 7: // ORD
		return !unord
	}
	return false
}

// ==================== x87 FPU Stack Engine (0xD8..0xDF) ====================

func (c *CPU) fpuGet(i int) float64 {
	return c.FPU[(c.FPUTop+i)&7]
}

func (c *CPU) fpuSet(i int, v float64) {
	c.FPU[(c.FPUTop+i)&7] = v
}

func (c *CPU) fpuPush(v float64) {
	c.FPUTop = (c.FPUTop - 1) & 7
	c.FPU[c.FPUTop] = v
}

func (c *CPU) fpuPop() float64 {
	v := c.FPU[c.FPUTop]
	c.FPUTop = (c.FPUTop + 1) & 7
	return v
}

func (c *CPU) fpuCompare(a, b float64, toEFLAGS bool) {
	if toEFLAGS {
		c.RFLAGS &^= FlagZF | FlagPF | FlagCF
		if math.IsNaN(a) || math.IsNaN(b) {
			c.RFLAGS |= FlagZF | FlagPF | FlagCF
		} else if a < b {
			c.RFLAGS |= FlagCF
		} else if a == b {
			c.RFLAGS |= FlagZF
		}
		return
	}
	// C0=0x0100, C2=0x0400, C3=0x4000
	c.FPUSW &^= 0x4500
	if math.IsNaN(a) || math.IsNaN(b) {
		c.FPUSW |= 0x4500
	} else if a < b {
		c.FPUSW |= 0x0100
	} else if a == b {
		c.FPUSW |= 0x4000
	}
}

func readFloat80(b []byte) float64 {
	if len(b) < 10 {
		return 0
	}
	mant := binary.LittleEndian.Uint64(b[0:8])
	se := binary.LittleEndian.Uint16(b[8:10])
	sign := (se & 0x8000) != 0
	exp := int(se & 0x7fff)
	var v float64
	if exp == 0 && mant == 0 {
		v = 0
	} else if exp == 0x7fff {
		if (mant & 0x7fffffffffffffff) == 0 {
			v = math.Inf(1)
		} else {
			v = math.NaN()
		}
	} else {
		v = math.Ldexp(float64(mant), exp-16383-63)
	}
	if sign {
		v = -v
	}
	return v
}

func writeFloat80(v float64) [10]byte {
	var out [10]byte
	if v == 0 {
		if math.Signbit(v) {
			out[9] = 0x80
		}
		return out
	}
	var se uint16
	if math.Signbit(v) {
		se = 0x8000
		v = -v
	}
	if math.IsNaN(v) {
		se |= 0x7fff
		binary.LittleEndian.PutUint64(out[0:8], 0xC000000000000000)
		binary.LittleEndian.PutUint16(out[8:10], se)
		return out
	}
	if math.IsInf(v, 0) {
		se |= 0x7fff
		binary.LittleEndian.PutUint64(out[0:8], 0x8000000000000000)
		binary.LittleEndian.PutUint16(out[8:10], se)
		return out
	}
	frac, exp := math.Frexp(v) // v = frac * 2^exp, 0.5 <= frac < 1.0
	mant := uint64(math.Ldexp(frac, 64))
	biasedExp := exp - 1 + 16383
	if biasedExp <= 0 {
		return out
	}
	if biasedExp >= 0x7fff {
		se |= 0x7fff
		binary.LittleEndian.PutUint64(out[0:8], 0x8000000000000000)
		binary.LittleEndian.PutUint16(out[8:10], se)
		return out
	}
	se |= uint16(biasedExp)
	binary.LittleEndian.PutUint64(out[0:8], mant)
	binary.LittleEndian.PutUint16(out[8:10], se)
	return out
}

func (c *CPU) execX87(d *decCtx, op uint8) error {
	rawModRM := c.Mem.Read8(d.pc)
	m := c.decodeModRM(d)
	afterPC := d.pc
	subOp := m.reg & 7
	idx := m.rmReg & 7

	fpuArith := func(kind int, a, b float64) float64 {
		switch kind {
		case 0:
			return a + b
		case 1:
			return a * b
		case 4:
			return a - b
		case 5:
			return b - a
		case 6:
			return a / b
		case 7:
			return b / a
		}
		return a
	}

	switch op {
	case 0xD8:
		var val float64
		if m.isReg {
			val = c.fpuGet(idx)
		} else {
			val = float64(c.Mem.ReadF32(c.eaFor(d, m, afterPC)))
		}
		switch subOp {
		case 2: // FCOM
			c.fpuCompare(c.fpuGet(0), val, false)
		case 3: // FCOMP
			c.fpuCompare(c.fpuGet(0), val, false)
			c.fpuPop()
		default:
			c.fpuSet(0, fpuArith(subOp, c.fpuGet(0), val))
		}

	case 0xD9:
		if !m.isReg {
			ea := c.eaFor(d, m, afterPC)
			switch subOp {
			case 0: // FLD m32fp
				c.fpuPush(float64(c.Mem.ReadF32(ea)))
			case 2: // FST m32fp
				c.Mem.Write32(ea, math.Float32bits(float32(c.fpuGet(0))))
			case 3: // FSTP m32fp
				c.Mem.Write32(ea, math.Float32bits(float32(c.fpuPop())))
			case 5: // FLDCW m16
				c.FPUCW = c.Mem.Read16(ea)
			case 7: // FNSTCW m16
				c.Mem.Write16(ea, c.FPUCW)
			}
		} else {
			switch {
			case rawModRM >= 0xC0 && rawModRM <= 0xC7: // FLD ST(i)
				c.fpuPush(c.fpuGet(idx))
			case rawModRM >= 0xC8 && rawModRM <= 0xCF: // FXCH ST(i)
				t0 := c.fpuGet(0)
				c.fpuSet(0, c.fpuGet(idx))
				c.fpuSet(idx, t0)
			case rawModRM == 0xE0: // FCHS
				c.fpuSet(0, -c.fpuGet(0))
			case rawModRM == 0xE1: // FABS
				c.fpuSet(0, math.Abs(c.fpuGet(0)))
			case rawModRM == 0xE4: // FTST
				c.fpuCompare(c.fpuGet(0), 0, false)
			case rawModRM == 0xE8: // FLD1
				c.fpuPush(1.0)
			case rawModRM == 0xE9: // FLDL2T
				c.fpuPush(math.Log2(10))
			case rawModRM == 0xEA: // FLDL2E
				c.fpuPush(math.Log2E)
			case rawModRM == 0xEB: // FLDPI
				c.fpuPush(math.Pi)
			case rawModRM == 0xEC: // FLDLG2
				c.fpuPush(math.Log10(2))
			case rawModRM == 0xED: // FLDLN2
				c.fpuPush(math.Ln2)
			case rawModRM == 0xEE: // FLDZ
				c.fpuPush(0.0)
			case rawModRM == 0xF0: // F2XM1
				c.fpuSet(0, math.Exp2(c.fpuGet(0))-1.0)
			case rawModRM == 0xF1: // FYL2X
				x := c.fpuPop()
				c.fpuSet(0, c.fpuGet(0)*math.Log2(x))
			case rawModRM == 0xF2: // FPTAN
				c.fpuSet(0, math.Tan(c.fpuGet(0)))
				c.fpuPush(1.0)
			case rawModRM == 0xF3: // FPATAN
				x := c.fpuPop()
				c.fpuSet(0, math.Atan2(c.fpuGet(0), x))
			case rawModRM == 0xFA: // FSQRT
				c.fpuSet(0, math.Sqrt(c.fpuGet(0)))
			case rawModRM == 0xFB: // FSINCOS
				v := c.fpuGet(0)
				c.fpuSet(0, math.Sin(v))
				c.fpuPush(math.Cos(v))
			case rawModRM == 0xFC: // FRNDINT
				c.fpuSet(0, math.RoundToEven(c.fpuGet(0)))
			case rawModRM == 0xFD: // FSCALE
				c.fpuSet(0, math.Ldexp(c.fpuGet(0), int(math.Trunc(c.fpuGet(1)))))
			case rawModRM == 0xFE: // FSIN
				c.fpuSet(0, math.Sin(c.fpuGet(0)))
			case rawModRM == 0xFF: // FCOS
				c.fpuSet(0, math.Cos(c.fpuGet(0)))
			}
		}

	case 0xDA:
		if !m.isReg {
			val := float64(int32(c.Mem.Read32(c.eaFor(d, m, afterPC))))
			switch subOp {
			case 2:
				c.fpuCompare(c.fpuGet(0), val, false)
			case 3:
				c.fpuCompare(c.fpuGet(0), val, false)
				c.fpuPop()
			default:
				c.fpuSet(0, fpuArith(subOp, c.fpuGet(0), val))
			}
		} else if rawModRM == 0xE9 { // FUCOMPP
			c.fpuCompare(c.fpuGet(0), c.fpuGet(1), false)
			c.fpuPop()
			c.fpuPop()
		}

	case 0xDB:
		if !m.isReg {
			ea := c.eaFor(d, m, afterPC)
			switch subOp {
			case 0: // FILD m32int
				c.fpuPush(float64(int32(c.Mem.Read32(ea))))
			case 1: // FISTTP m32int
				c.Mem.Write32(ea, uint32(int32(math.Trunc(c.fpuPop()))))
			case 2: // FIST m32int
				c.Mem.Write32(ea, uint32(int32(math.RoundToEven(c.fpuGet(0)))))
			case 3: // FISTP m32int
				c.Mem.Write32(ea, uint32(int32(math.RoundToEven(c.fpuPop()))))
			case 5: // FLD m80fp
				b := c.Mem.ReadBytes(ea, 10)
				c.fpuPush(readFloat80(b))
			case 7: // FSTP m80fp
				b80 := writeFloat80(c.fpuPop())
				c.Mem.WriteBytes(ea, b80[:])
			}
		} else {
			switch {
			case rawModRM == 0xE2: // FNCLEX
				c.FPUSW &^= 0x80ff
			case rawModRM == 0xE3: // FNINIT
				c.FPUTop = 0
				c.FPUSW = 0
				c.FPUCW = 0x037F
			case rawModRM >= 0xE8 && rawModRM <= 0xF7: // FUCOMI / FCOMI
				c.fpuCompare(c.fpuGet(0), c.fpuGet(idx), true)
			}
		}

	case 0xDC:
		if !m.isReg {
			val := c.Mem.ReadF64(c.eaFor(d, m, afterPC))
			switch subOp {
			case 2:
				c.fpuCompare(c.fpuGet(0), val, false)
			case 3:
				c.fpuCompare(c.fpuGet(0), val, false)
				c.fpuPop()
			default:
				c.fpuSet(0, fpuArith(subOp, c.fpuGet(0), val))
			}
		} else {
			// Register DC: destination is ST(i), operands ST(i) op ST(0) (note R-swap in Intel DC encoding: E0=FSUBR, E8=FSUB, F0=FDIVR, F8=FDIV!)
			st0 := c.fpuGet(0)
			sti := c.fpuGet(idx)
			switch subOp {
			case 0:
				c.fpuSet(idx, sti+st0)
			case 1:
				c.fpuSet(idx, sti*st0)
			case 4: // DC E0..E7 = FSUBR ST(i), ST(0) -> ST(0) - ST(i)
				c.fpuSet(idx, st0-sti)
			case 5: // DC E8..EF = FSUB ST(i), ST(0) -> ST(i) - ST(0)
				c.fpuSet(idx, sti-st0)
			case 6: // DC F0..F7 = FDIVR ST(i), ST(0) -> ST(0) / ST(i)
				c.fpuSet(idx, st0/sti)
			case 7: // DC F8..FF = FDIV ST(i), ST(0) -> ST(i) / ST(0)
				c.fpuSet(idx, sti/st0)
			}
		}

	case 0xDD:
		if !m.isReg {
			ea := c.eaFor(d, m, afterPC)
			switch subOp {
			case 0: // FLD m64fp
				c.fpuPush(c.Mem.ReadF64(ea))
			case 1: // FISTTP m64int
				c.Mem.Write64(ea, uint64(int64(math.Trunc(c.fpuPop()))))
			case 2: // FST m64fp
				c.Mem.Write64(ea, math.Float64bits(c.fpuGet(0)))
			case 3: // FSTP m64fp
				c.Mem.Write64(ea, math.Float64bits(c.fpuPop()))
			case 7: // FNSTSW m16
				sw := (c.FPUSW &^ 0x3800) | (uint16(c.FPUTop&7) << 11)
				c.Mem.Write16(ea, sw)
			}
		} else {
			switch subOp {
			case 2: // FST ST(i)
				c.fpuSet(idx, c.fpuGet(0))
			case 3: // FSTP ST(i)
				c.fpuSet(idx, c.fpuGet(0))
				c.fpuPop()
			case 4: // FUCOM ST(i)
				c.fpuCompare(c.fpuGet(0), c.fpuGet(idx), false)
			case 5: // FUCOMP ST(i)
				c.fpuCompare(c.fpuGet(0), c.fpuGet(idx), false)
				c.fpuPop()
			}
		}

	case 0xDE:
		if !m.isReg {
			val := float64(int16(c.Mem.Read16(c.eaFor(d, m, afterPC))))
			switch subOp {
			case 2:
				c.fpuCompare(c.fpuGet(0), val, false)
			case 3:
				c.fpuCompare(c.fpuGet(0), val, false)
				c.fpuPop()
			default:
				c.fpuSet(0, fpuArith(subOp, c.fpuGet(0), val))
			}
		} else {
			if rawModRM == 0xD9 { // FCOMPP
				c.fpuCompare(c.fpuGet(0), c.fpuGet(1), false)
				c.fpuPop()
				c.fpuPop()
			} else {
				st0 := c.fpuGet(0)
				sti := c.fpuGet(idx)
				switch subOp {
				case 0: // FADDP
					c.fpuSet(idx, sti+st0)
				case 1: // FMULP
					c.fpuSet(idx, sti*st0)
				case 4: // FSUBRP -> ST(0) - ST(i)
					c.fpuSet(idx, st0-sti)
				case 5: // FSUBP -> ST(i) - ST(0)
					c.fpuSet(idx, sti-st0)
				case 6: // FDIVRP -> ST(0) / ST(i)
					c.fpuSet(idx, st0/sti)
				case 7: // FDIVP -> ST(i) / ST(0)
					c.fpuSet(idx, sti/st0)
				}
				c.fpuPop()
			}
		}

	case 0xDF:
		if !m.isReg {
			ea := c.eaFor(d, m, afterPC)
			switch subOp {
			case 0: // FILD m16int
				c.fpuPush(float64(int16(c.Mem.Read16(ea))))
			case 1: // FISTTP m16int
				c.Mem.Write16(ea, uint16(int16(math.Trunc(c.fpuPop()))))
			case 2: // FIST m16int
				c.Mem.Write16(ea, uint16(int16(math.RoundToEven(c.fpuGet(0)))))
			case 3: // FISTP m16int
				c.Mem.Write16(ea, uint16(int16(math.RoundToEven(c.fpuPop()))))
			case 5: // FILD m64int
				c.fpuPush(float64(int64(c.Mem.Read64(ea))))
			case 7: // FISTP m64int
				c.Mem.Write64(ea, uint64(int64(math.RoundToEven(c.fpuPop()))))
			}
		} else {
			if rawModRM == 0xE0 { // FNSTSW AX
				sw := (c.FPUSW &^ 0x3800) | (uint16(c.FPUTop&7) << 11)
				c.SetReg(RAX, 16, true, uint64(sw))
			} else if rawModRM >= 0xE8 && rawModRM <= 0xF7 { // FUCOMIP / FCOMIP
				c.fpuCompare(c.fpuGet(0), c.fpuGet(idx), true)
				c.fpuPop()
			}
		}
	}

	c.RIP = d.pc
	return nil
}
