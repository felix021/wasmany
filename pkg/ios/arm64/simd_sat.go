package arm64

import "math"

// Saturating, rounding and narrowing SIMD, fixed-point conversions, TBX and the
// by-element float forms. execFPSIMD falls back to these.

const fpsrQC = 1 << 27

func elemMask(e uint) uint64 { return ^uint64(0) >> (64 - e) }

func (c *CPU) elem(r uint32, i, e uint) uint64 {
	return c.V[r][i*e/64] >> (i * e % 64) & elemMask(e)
}

func (c *CPU) elemS(r uint32, i, e uint) int64 { return sext(c.elem(r, i, e), e) }

func putElem(v *[2]uint64, i, e uint, x uint64) {
	w, s, m := i*e/64, i*e%64, elemMask(e)
	v[w] = v[w]&^(m<<s) | x&m<<s
}

// clampS and clampU saturate to e bits and record it in FPSR.QC.
func (c *CPU) clampS(x int64, e uint) uint64 {
	r := satSigned(x, e)
	if sext(r, e) != x {
		c.FPSR |= fpsrQC
	}
	return r
}

func (c *CPU) clampU(x int64, e uint) uint64 {
	if x < 0 {
		c.FPSR |= fpsrQC
		return 0
	}
	if uint64(x) > elemMask(e) {
		c.FPSR |= fpsrQC
		return elemMask(e)
	}
	return uint64(x)
}

// shiftReg implements the [SU][Q][R]SHL family: left by sh, or right if negative.
func (c *CPU) shiftReg(v uint64, sh int, e uint, unsigned, round, sat bool) uint64 {
	x := sext(v, e)
	if sh >= 0 {
		if v == 0 {
			return 0
		}
		n := uint(sh)
		if !sat {
			return v << n & elemMask(e) // Go shifts by 64 or more to 0
		}
		if unsigned {
			if n >= e || v<<n&elemMask(e)>>n != v {
				c.FPSR |= fpsrQC
				return elemMask(e)
			}
			return v << n
		}
		if n >= e || sext(v<<n&elemMask(e), e)>>n != x {
			c.FPSR |= fpsrQC
			if x < 0 {
				return 1 << (e - 1)
			}
			return elemMask(e) >> 1
		}
		return v << n & elemMask(e)
	}
	n := uint(-sh)
	if unsigned {
		r := v >> n
		if round {
			r += v >> (n - 1) & 1
		}
		return r
	}
	r := x >> n
	if round {
		if n >= e {
			return 0
		}
		r += x >> (n - 1) & 1
	}
	return uint64(r) & elemMask(e)
}

// dmulh is SQDMULH, SQRDMULH, and with acc SQRDMLAH and SQRDMLSH.
func (c *CPU) dmulh(acc, a, b int64, e uint, round bool) uint64 {
	p := acc<<(e-1) + a*b
	if round {
		p += 1 << (e - 2)
	}
	return c.clampS(p>>(e-1), e)
}

// dmull doubles a*b into 2e bits; op 0 returns it, 1 adds it to acc and 2 subtracts it.
func (c *CPU) dmull(acc, a, b int64, e uint, op int) uint64 {
	p := a * b
	if p == 1<<(2*e-2) {
		c.FPSR |= fpsrQC
		p = math.MaxInt64 >> (64 - 2*e)
	} else {
		p *= 2
	}
	if op == 0 {
		return uint64(p)
	}
	r := acc + p
	over := (acc^r)&(p^r) < 0
	if op == 2 {
		r = acc - p
		over = (acc^p)&(acc^r) < 0
	}
	if e == 16 {
		return c.clampS(r, 32)
	}
	if over {
		c.FPSR |= fpsrQC
		return uint64(acc>>63 ^ math.MaxInt64)
	}
	return uint64(r)
}

func (c *CPU) execSIMDSat(ins uint32) bool {
	rd, rn, rm := ins&31, ins>>5&31, ins>>16&31
	u := ins>>29&1 != 0
	q := uint(ins >> 30 & 1)
	scalar := ins>>28&1 != 0
	if ins>>31 != 0 || ins>>25&7 != 7 || scalar && q == 0 {
		return false
	}
	size := ins >> 22 & 3
	e := uint(8) << size
	lanes := (64 << q) / e
	if scalar {
		lanes = 1
	}
	var out [2]uint64

	switch {
	case ins&0xbfe09c00 == 0x0e001000: // TBX
		n := (ins>>13&3 + 1) * 16
		out = c.V[rd]
		for i := uint(0); i < 8<<q; i++ {
			if x := uint32(c.elem(rm, i, 8)); x < n {
				putElem(&out, i, 8, c.elem((rn+x/16)&31, uint(x%16), 8))
			}
		}
		if q == 0 {
			out[1] = 0
		}

	case ins>>24&15 == 15 && ins>>10&1 == 1 && ins>>23&1 == 0: // shift by immediate
		immh := ins >> 19 & 15
		if immh == 0 {
			return false
		}
		size = 0
		for immh>>(size+1) != 0 {
			size++
		}
		e = 8 << size
		sh := int(ins>>16&127) - int(e)
		lanes = (64 << q) / e
		if scalar {
			lanes = 1
		}
		switch op := ins >> 11 & 31; op {
		case 0b01100, 0b01110: // SQSHLU, SQSHL, UQSHL
			if !scalar && lanes == 1 || op == 0b01100 && !u {
				return false
			}
			for i := range lanes {
				v := c.elem(rn, i, e)
				if op == 0b01100 && sext(v, e) < 0 {
					c.FPSR |= fpsrQC
					v = 0
				}
				putElem(&out, i, e, c.shiftReg(v, sh, e, u, false, true))
			}
		case 0b10000, 0b10001, 0b10010, 0b10011: // [R]SHRN, SQ[R]SHRUN, [SU]Q[R]SHRN
			if e == 64 || scalar && op < 0b10010 && !u {
				return false
			}
			n := uint(int(e) - sh)
			if scalar {
				q = 0
			} else {
				lanes = 64 / e
			}
			if q == 1 {
				out[0] = c.V[rd][0]
			}
			for i := range lanes {
				v := c.elem(rn, i, 2*e)
				var r uint64
				if op >= 0b10010 && u { // unsigned source
					r = v >> n
					if op&1 != 0 {
						r += v >> (n - 1) & 1
					}
					if r > elemMask(e) {
						c.FPSR |= fpsrQC
						r = elemMask(e)
					}
				} else {
					x := sext(v, 2*e)
					s := x >> n
					if op&1 != 0 {
						s += x >> (n - 1) & 1
					}
					switch {
					case op >= 0b10010:
						r = c.clampS(s, e)
					case u:
						r = c.clampU(s, e)
					default:
						r = uint64(s)
					}
				}
				putElem(&out, i+q*lanes, e, r)
			}
		case 0b11100, 0b11111: // [SU]CVTF, FCVTZ[SU] with fraction bits
			if e < 32 || !scalar && lanes == 1 {
				return false
			}
			fbits := int(e) - sh
			ftype := uint32(0)
			if e == 64 {
				ftype = 1
			}
			for i := range lanes {
				v := c.elem(rn, i, e)
				if op == 0b11100 {
					f := math.Ldexp(intToFP(v, !u, e == 64, ftype), -fbits)
					if e == 64 {
						v = math.Float64bits(f)
					} else {
						v = uint64(math.Float32bits(float32(f)))
					}
				} else {
					f := math.Float64frombits(v)
					if e == 32 {
						f = float64(math.Float32frombits(uint32(v)))
					}
					f = math.Trunc(math.Ldexp(f, fbits))
					switch {
					case e == 64 && u:
						v = fpSatU64(f)
					case e == 64:
						v = fpSatI64(f)
					case u:
						v = fpSatU32(f)
					default:
						v = fpSatI32(f)
					}
				}
				putElem(&out, i, e, v)
			}
		default:
			return false
		}

	case ins>>24&15 == 14 && ins>>21&1 == 1 && ins>>10&1 == 1: // three registers, same type
		if !scalar && size == 3 && q == 0 {
			return false
		}
		switch op := ins >> 11 & 31; op {
		case 0b01000, 0b01001, 0b01010, 0b01011:
			if scalar && op&1 == 0 && size != 3 {
				return false
			}
			for i := range lanes {
				sh := int(int8(c.elem(rm, i, e)))
				putElem(&out, i, e, c.shiftReg(c.elem(rn, i, e), sh, e, u, op&2 != 0, op&1 != 0))
			}
		case 0b10110: // SQDMULH, SQRDMULH
			if size != 1 && size != 2 {
				return false
			}
			for i := range lanes {
				putElem(&out, i, e, c.dmulh(0, c.elemS(rn, i, e), c.elemS(rm, i, e), e, u))
			}
		default:
			return false
		}

	case u && ins>>24&15 == 14 && ins>>21&1 == 0 && ins>>12&15 == 8 && ins>>10&1 == 1: // SQRDMLAH, SQRDMLSH
		if size != 1 && size != 2 {
			return false
		}
		for i := range lanes {
			a := c.elemS(rn, i, e)
			if ins>>11&1 != 0 {
				a = -a
			}
			putElem(&out, i, e, c.dmulh(c.elemS(rd, i, e), a, c.elemS(rm, i, e), e, true))
		}

	case ins>>24&15 == 14 && ins>>21&1 == 1 && ins>>10&3 == 0: // three registers, different types
		op := ins >> 12 & 15
		switch op {
		case 0b0100, 0b0110: // [R]ADDHN, [R]SUBHN
			if scalar || size == 3 {
				return false
			}
			if q == 1 {
				out[0] = c.V[rd][0]
			}
			for i := range 64 / e {
				a, b := c.elem(rn, i, 2*e), c.elem(rm, i, 2*e)
				if op == 0b0110 {
					b = -b
				}
				a += b
				if u {
					a += 1 << (e - 1)
				}
				putElem(&out, i+q*(64/e), e, a>>e)
			}
		case 0b1001, 0b1011, 0b1101:
			if u || size != 1 && size != 2 {
				return false
			}
			return c.dmullLanes(rd, rn, rm, e, scalar, q, map[uint32]int{0b1001: 1, 0b1011: 2, 0b1101: 0}[op], -1)
		default:
			return false
		}

	case ins>>24&15 == 15 && ins>>10&1 == 0: // by element
		op := ins >> 12 & 15
		idx := uint(ins>>11&1<<1 | ins>>21&1)
		if size == 1 {
			idx, rm = idx<<1|uint(ins>>20&1), rm&15
		}
		if op == 1 && !u || op == 5 && !u || op == 9 { // FMLA, FMLS, FMUL, FMULX
			if size < 2 || size == 3 && (idx&1 != 0 || !scalar && q == 0) {
				return false
			}
			if size == 3 {
				idx >>= 1
			}
			for i := range lanes {
				a, b, d := c.elem(rn, i, e), c.elem(rm, idx, e), c.elem(rd, i, e)
				if op == 5 {
					a ^= 1 << (e - 1)
				}
				putElem(&out, i, e, fpMulElem(d, a, b, e, op == 9, u))
			}
			break
		}
		if op == 14 && size == 2 && !scalar { // SDOT, UDOT
			for i := range lanes {
				sum := uint32(c.elem(rd, i, 32))
				for k := range uint(4) {
					if u {
						sum += uint32(c.elem(rn, i*4+k, 8) * c.elem(rm, idx*4+k, 8))
					} else {
						sum += uint32(c.elemS(rn, i*4+k, 8) * c.elemS(rm, idx*4+k, 8))
					}
				}
				putElem(&out, i, 32, uint64(sum))
			}
			break
		}
		if size != 1 && size != 2 {
			return false
		}
		switch {
		case !u && op == 3:
			return c.dmullLanes(rd, rn, rm, e, scalar, q, 1, int(idx))
		case !u && op == 7:
			return c.dmullLanes(rd, rn, rm, e, scalar, q, 2, int(idx))
		case !u && op == 11:
			return c.dmullLanes(rd, rn, rm, e, scalar, q, 0, int(idx))
		case !u && (op == 12 || op == 13) || u && (op == 13 || op == 15): // SQ[R]DMULH, SQRDML[AS]H
			for i := range lanes {
				a, acc := c.elemS(rn, i, e), int64(0)
				if u {
					acc = c.elemS(rd, i, e)
					if op == 15 {
						a = -a
					}
				}
				putElem(&out, i, e, c.dmulh(acc, a, c.elemS(rm, idx, e), e, op != 12))
			}
		default:
			return false
		}

	default:
		return false
	}
	c.V[rd] = out
	return true
}

// dmullLanes runs dmull over the low or, for the "2" forms, high half of Vn.
// idx picks one element of Vm, or pairs lanes if negative.
func (c *CPU) dmullLanes(rd, rn, rm uint32, e uint, scalar bool, q uint, op, idx int) bool {
	var out [2]uint64
	lanes, base := 64/e, q*(64/e)
	if scalar {
		lanes, base = 1, 0
	}
	for i := range lanes {
		j := base + i
		if idx >= 0 {
			j = uint(idx)
		}
		putElem(&out, i, 2*e, c.dmull(c.elemS(rd, i, 2*e), c.elemS(rn, base+i, e), c.elemS(rm, j, e), e, op))
	}
	c.V[rd] = out
	return true
}

// fpMulElem returns a*b, or d + a*b unless mul. extended selects FMULX.
func fpMulElem(d, a, b uint64, e uint, mul, extended bool) uint64 {
	if e == 64 {
		x, y := math.Float64frombits(a), math.Float64frombits(b)
		switch {
		case !mul:
			return math.Float64bits(fma64(x, y, math.Float64frombits(d)))
		case extended:
			return math.Float64bits(mulx(x, y))
		}
		return math.Float64bits(x * y)
	}
	x, y := math.Float32frombits(uint32(a)), math.Float32frombits(uint32(b))
	switch {
	case !mul:
		return uint64(math.Float32bits(fma32(x, y, math.Float32frombits(uint32(d)))))
	case extended:
		return uint64(math.Float32bits(float32(mulx(float64(x), float64(y)))))
	}
	return uint64(math.Float32bits(x * y))
}
