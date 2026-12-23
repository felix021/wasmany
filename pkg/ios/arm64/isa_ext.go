package arm64

import (
	"math"
	"math/bits"
)

func nextCntvct(prev uint64) uint64 {
	if prev == 0 {
		prev = 1_000_000_000
	}
	z := prev + 0x9E3779B97F4A7C15
	z = (z ^ (z >> 30)) * 0xBF58476D1CE4E5B9
	z = (z ^ (z >> 27)) * 0x94D049BB133111EB
	z = z ^ (z >> 31)
	return prev + 17 + (z & 0x3FF)
}

func fpSatI64(f float64) uint64 {
	if math.IsNaN(f) {
		return 0
	}
	if f >= 9223372036854775808.0 {
		return 0x7fffffffffffffff
	}
	if f <= -9223372036854775808.0 {
		return 0x8000000000000000
	}
	return uint64(int64(f))
}

func fpSatU64(f float64) uint64 {
	if math.IsNaN(f) || f <= 0.0 {
		return 0
	}
	if f >= 18446744073709551616.0 {
		return 0xffffffffffffffff
	}
	return uint64(f)
}

func fpSatI32(f float64) uint64 {
	if math.IsNaN(f) {
		return 0
	}
	if f >= 2147483647.0 {
		return 0x7fffffff
	}
	if f <= -2147483648.0 {
		return 0x80000000
	}
	return uint64(uint32(int32(f)))
}

func fpSatU32(f float64) uint64 {
	if math.IsNaN(f) || f <= 0.0 {
		return 0
	}
	if f >= 4294967295.0 {
		return 0xffffffff
	}
	return uint64(uint32(f))
}

func crc32Step(crc uint32, val uint64, nbytes int, poly uint32) uint32 {
	c := crc
	for i := 0; i < nbytes; i++ {
		c ^= uint32(byte(val >> (i * 8)))
		for b := 0; b < 8; b++ {
			if (c & 1) != 0 {
				c = (c >> 1) ^ poly
			} else {
				c >>= 1
			}
		}
	}
	return c
}

func fp16ToFp32Bits(h uint16) uint32 {
	sign := uint32(h>>15) & 1
	exp := uint32(h>>10) & 0x1f
	frac := uint32(h) & 0x3ff
	if exp == 0 {
		if frac == 0 {
			return sign << 31
		}
		e := uint32(127 - 14)
		for (frac & 0x400) == 0 {
			frac <<= 1
			e--
		}
		frac &= 0x3ff
		return (sign << 31) | (e << 23) | (frac << 13)
	}
	if exp == 0x1f {
		if frac == 0 {
			return (sign << 31) | 0x7f800000
		}
		return (sign << 31) | 0x7fc00000 | (frac << 13)
	}
	return (sign << 31) | ((exp + 112) << 23) | (frac << 13)
}

func fp16ToFp64Bits(h uint16) uint64 {
	s := fp16ToFp32Bits(h)
	if ((h>>10)&0x1f) == 0x1f && (h&0x3ff) != 0 {
		sign := uint64(h>>15) & 1
		frac := uint64(h) & 0x3ff
		return (sign << 63) | 0x7ff8000000000000 | (frac << 42)
	}
	return math.Float64bits(float64(math.Float32frombits(s)))
}

func fp64ToFp16Bits(d uint64) uint16 {
	sign := uint16((d >> 63) & 1)
	exp := int((d >> 52) & 0x7ff)
	frac := d & 0x000fffffffffffff
	if exp == 0x7ff {
		if frac == 0 {
			return (sign << 15) | 0x7c00
		}
		return (sign << 15) | 0x7e00 | uint16(frac>>42)
	}
	if exp == 0 {
		return sign << 15
	}
	unbiased := exp - 1023
	sig := frac | (1 << 52)
	hExp := unbiased + 15
	if hExp >= 31 {
		return (sign << 15) | 0x7c00
	}
	if hExp <= 0 {
		sh := uint(42 + (1 - hExp))
		if sh > 63 {
			return sign << 15
		}
		q := sig >> sh
		rem := sig & ((uint64(1) << sh) - 1)
		half := uint64(1) << (sh - 1)
		if rem > half || (rem == half && (q&1) != 0) {
			q++
		}
		return (sign << 15) | uint16(q)
	}
	q := sig >> 42
	rem := sig & ((uint64(1) << 42) - 1)
	const half = uint64(1) << 41
	if rem > half || (rem == half && (q&1) != 0) {
		q++
		if q >= (1 << 11) {
			q >>= 1
			hExp++
			if hExp >= 31 {
				return (sign << 15) | 0x7c00
			}
		}
	}
	return (sign << 15) | (uint16(hExp) << 10) | uint16(q&0x3ff)
}

func fp32ToFp16Bits(s uint32) uint16 {
	sign := uint16((s >> 31) & 1)
	exp := (s >> 23) & 0xff
	frac := s & 0x7fffff
	if exp == 0xff {
		if frac == 0 {
			return (sign << 15) | 0x7c00
		}
		return (sign << 15) | 0x7e00 | uint16(frac>>13)
	}
	return fp64ToFp16Bits(math.Float64bits(float64(math.Float32frombits(s))))
}

func fp64ToFp32RoundOddBits(d uint64) uint32 {
	sign := uint32((d >> 63) & 1)
	exp := int((d >> 52) & 0x7ff)
	frac := d & 0x000fffffffffffff
	if exp == 0x7ff {
		if frac == 0 {
			return (sign << 31) | 0x7f800000
		}
		return (sign << 31) | 0x7fc00000 | uint32(frac>>29)
	}
	if exp == 0 && frac == 0 {
		return sign << 31
	}
	var unbiased int
	var sig uint64
	if exp == 0 {
		unbiased = -1022
		sig = frac
		for (sig & (1 << 52)) == 0 {
			sig <<= 1
			unbiased--
		}
	} else {
		unbiased = exp - 1023
		sig = frac | (1 << 52)
	}
	sExp := unbiased + 127
	if sExp >= 255 {
		return (sign << 31) | 0x7f7fffff
	}
	if sExp <= 0 {
		sh := uint(29 + (1 - sExp))
		if sh >= 64 {
			if sig != 0 {
				return (sign << 31) | 1
			}
			return sign << 31
		}
		q := sig >> sh
		rem := sig & ((uint64(1) << sh) - 1)
		if rem != 0 {
			q |= 1
		}
		return (sign << 31) | uint32(q)
	}
	q := sig >> 29
	rem := sig & ((uint64(1) << 29) - 1)
	if rem != 0 {
		q |= 1
	}
	return (sign << 31) | (uint32(sExp) << 23) | uint32(q&0x7fffff)
}

func fjcvtzs(d uint64) (uint32, bool) {
	neg := (d >> 63) != 0
	biased := int((d >> 52) & 0x7ff)
	frac := d & ((uint64(1) << 52) - 1)
	if biased == 0x7ff {
		return 0, false
	}
	if biased < 1023 {
		return 0, biased == 0 && frac == 0 && !neg
	}
	mant := frac | (uint64(1) << 52)
	shift := biased - 1075
	var mag uint64
	inexact := false
	if shift >= 0 {
		if shift < 64 {
			mag = mant << uint(shift)
		}
	} else {
		rsh := uint(-shift)
		mag = mant >> rsh
		inexact = (mant & ((uint64(1) << rsh) - 1)) != 0
	}
	val := uint32(mag)
	if neg {
		val = -val
	}
	unbiased := biased - 1023
	inRange := unbiased < 31 || (unbiased == 31 && neg && frac == 0)
	exact := inRange && !inexact && !(neg && val == 0)
	return val, exact
}

func sha512CapSigma0(x uint64) uint64 {
	return bits.RotateLeft64(x, -28) ^ bits.RotateLeft64(x, -34) ^ bits.RotateLeft64(x, -39)
}

func sha512CapSigma1(x uint64) uint64 {
	return bits.RotateLeft64(x, -14) ^ bits.RotateLeft64(x, -18) ^ bits.RotateLeft64(x, -41)
}

func sha512Sigma0(x uint64) uint64 {
	return bits.RotateLeft64(x, -1) ^ bits.RotateLeft64(x, -8) ^ (x >> 7)
}

func sha512Sigma1(x uint64) uint64 {
	return bits.RotateLeft64(x, -19) ^ bits.RotateLeft64(x, -61) ^ (x >> 6)
}

func satSigned(val int64, esize uint) uint64 {
	maxV := int64((uint64(1) << (esize - 1)) - 1)
	minV := -maxV - 1
	if val > maxV {
		val = maxV
	} else if val < minV {
		val = minV
	}
	if esize == 64 {
		return uint64(val)
	}
	return uint64(val) & ((uint64(1) << esize) - 1)
}

func satUnsigned(val uint64, underflow bool, esize uint) uint64 {
	if underflow {
		return 0
	}
	if esize == 64 {
		return val
	}
	maxV := (uint64(1) << esize) - 1
	if val > maxV {
		return maxV
	}
	return val
}

func (c *CPU) execScalarAndExtSIMD(ins uint32) bool {
	rd := ins & 31
	rn := (ins >> 5) & 31
	rm := (ins >> 16) & 31

	// ARMv8.2 DotProd vector: SDOT (U=0) / UDOT (U=1) Vd.2S/4S, Vn.8B/16B, Vm.8B/16B
	if (ins & 0x9fe0fc00) == 0x0e809400 {
		q := (ins >> 30) & 1
		u := (ins >> 29) & 1
		words := 1
		if q == 1 {
			words = 2
		}
		var out [2]uint64
		for w := 0; w < words; w++ {
			var res uint64
			for l := uint(0); l < 2; l++ {
				acc := uint32(c.V[rd][w] >> (l * 32))
				for k := uint(0); k < 4; k++ {
					ab := byte(c.V[rn][w] >> ((l*4 + k) * 8))
					bb := byte(c.V[rm][w] >> ((l*4 + k) * 8))
					if u == 0 {
						acc = uint32(int32(acc) + int32(int8(ab))*int32(int8(bb)))
					} else {
						acc += uint32(ab) * uint32(bb)
					}
				}
				res |= uint64(acc) << (l * 32)
			}
			out[w] = res
		}
		c.V[rd] = out
		return true
	}

	// ARMv8.2 DotProd by element: SDOT (U=0) / UDOT (U=1) Vd.2S/4S, Vn.8B/16B, Vm.4B[idx]
	if (ins & 0x9f80fc00) == 0x0f80e000 {
		q := (ins >> 30) & 1
		u := (ins >> 29) & 1
		lBit := (ins >> 21) & 1
		mBit := (ins >> 20) & 1
		rmLow := (ins >> 16) & 0xf
		hBit := (ins >> 11) & 1
		vrm := (mBit << 4) | rmLow
		idx := (hBit << 1) | lBit
		elem32 := uint32(c.V[vrm][idx>>1] >> ((idx & 1) * 32))
		words := 1
		if q == 1 {
			words = 2
		}
		var out [2]uint64
		for w := 0; w < words; w++ {
			var res uint64
			for l := uint(0); l < 2; l++ {
				acc := uint32(c.V[rd][w] >> (l * 32))
				for k := uint(0); k < 4; k++ {
					ab := byte(c.V[rn][w] >> ((l*4 + k) * 8))
					bb := byte(elem32 >> (k * 8))
					if u == 0 {
						acc = uint32(int32(acc) + int32(int8(ab))*int32(int8(bb)))
					} else {
						acc += uint32(ab) * uint32(bb)
					}
				}
				res |= uint64(acc) << (l * 32)
			}
			out[w] = res
		}
		c.V[rd] = out
		return true
	}

	// Vector SABA / UABA (opcode == 0x0f in 3-same)
	if (ins & 0x9f20fc00) == 0x0e207c00 {
		q := (ins >> 30) & 1
		u := (ins >> 29) & 1
		size := (ins >> 22) & 3
		if size <= 2 {
			esize := uint(8 << size)
			lanes := uint(64) / esize
			mask := (uint64(1) << esize) - 1
			words := 1
			if q == 1 {
				words = 2
			}
			var out [2]uint64
			for w := 0; w < words; w++ {
				var res uint64
				for l := uint(0); l < lanes; l++ {
					sh := l * esize
					a := (c.V[rn][w] >> sh) & mask
					b := (c.V[rm][w] >> sh) & mask
					d := (c.V[rd][w] >> sh) & mask
					var diff uint64
					if u == 0 {
						sa := int64(a<<(64-esize)) >> (64 - esize)
						sb := int64(b<<(64-esize)) >> (64 - esize)
						if sa >= sb {
							diff = uint64(sa - sb)
						} else {
							diff = uint64(sb - sa)
						}
					} else {
						if a >= b {
							diff = a - b
						} else {
							diff = b - a
						}
					}
					res |= ((d + diff) & mask) << sh
				}
				out[w] = res
			}
			c.V[rd] = out
			return true
		}
	}

	// Scalar 64-bit / saturating AdvSIMD 2-reg misc: 0 1 U 11110 size(2) 10000 op(5) 10 Rn Rd
	if (ins & 0xdf3e0c00) == 0x5e200800 {
		u := (ins >> 29) & 1
		size := (ins >> 22) & 3
		op := (ins >> 12) & 0x1f
		esize := uint(8 << size)
		var mask uint64 = ^uint64(0)
		if esize < 64 {
			mask = (uint64(1) << esize) - 1
		}
		a := c.V[rn][0] & mask
		sa := int64(a<<(64-esize)) >> (64 - esize)
		switch {
		case size == 3 && u == 0 && op == 0x08: // CMGT Dd, Dn, #0
			if sa > 0 {
				c.V[rd] = [2]uint64{^uint64(0), 0}
			} else {
				c.V[rd] = [2]uint64{0, 0}
			}
			return true
		case size == 3 && u == 1 && op == 0x08: // CMGE Dd, Dn, #0
			if sa >= 0 {
				c.V[rd] = [2]uint64{^uint64(0), 0}
			} else {
				c.V[rd] = [2]uint64{0, 0}
			}
			return true
		case size == 3 && u == 0 && op == 0x09: // CMEQ Dd, Dn, #0
			if a == 0 {
				c.V[rd] = [2]uint64{^uint64(0), 0}
			} else {
				c.V[rd] = [2]uint64{0, 0}
			}
			return true
		case size == 3 && u == 1 && op == 0x09: // CMLE Dd, Dn, #0
			if sa <= 0 {
				c.V[rd] = [2]uint64{^uint64(0), 0}
			} else {
				c.V[rd] = [2]uint64{0, 0}
			}
			return true
		case size == 3 && u == 0 && op == 0x0a: // CMLT Dd, Dn, #0
			if sa < 0 {
				c.V[rd] = [2]uint64{^uint64(0), 0}
			} else {
				c.V[rd] = [2]uint64{0, 0}
			}
			return true
		case size == 3 && u == 0 && op == 0x0b: // ABS Dd, Dn
			if sa < 0 {
				c.V[rd] = [2]uint64{uint64(-sa), 0}
			} else {
				c.V[rd] = [2]uint64{a, 0}
			}
			return true
		case size == 3 && u == 1 && op == 0x0b: // NEG Dd, Dn
			c.V[rd] = [2]uint64{uint64(-sa), 0}
			return true
		case u == 0 && op == 0x07: // SQABS scalar
			if esize == 64 && sa == math.MinInt64 {
				c.V[rd] = [2]uint64{0x7fffffffffffffff, 0}
			} else if sa < 0 {
				c.V[rd] = [2]uint64{satSigned(-sa, esize), 0}
			} else {
				c.V[rd] = [2]uint64{a, 0}
			}
			return true
		case u == 1 && op == 0x07: // SQNEG scalar
			if esize == 64 && sa == math.MinInt64 {
				c.V[rd] = [2]uint64{0x7fffffffffffffff, 0}
			} else {
				c.V[rd] = [2]uint64{satSigned(-sa, esize), 0}
			}
			return true
		case size <= 2 && op == 0x14: // SQXTN (u=0) / UQXTN (u=1) scalar
			srcBits := uint(16 << size)
			var srcMask uint64 = ^uint64(0)
			if srcBits < 64 {
				srcMask = (uint64(1) << srcBits) - 1
			}
			sv := c.V[rn][0] & srcMask
			if u == 0 {
				ssa := int64(sv<<(64-srcBits)) >> (64 - srcBits)
				c.V[rd] = [2]uint64{satSigned(ssa, esize), 0}
			} else {
				c.V[rd] = [2]uint64{satUnsigned(sv, false, esize), 0}
			}
			return true
		case size <= 2 && u == 1 && op == 0x12: // SQXTUN scalar
			srcBits := uint(16 << size)
			var srcMask uint64 = ^uint64(0)
			if srcBits < 64 {
				srcMask = (uint64(1) << srcBits) - 1
			}
			sv := c.V[rn][0] & srcMask
			ssa := int64(sv<<(64-srcBits)) >> (64 - srcBits)
			if ssa < 0 {
				c.V[rd] = [2]uint64{0, 0}
			} else {
				c.V[rd] = [2]uint64{satUnsigned(uint64(ssa), false, esize), 0}
			}
			return true
		}
	}

	// Scalar AdvSIMD integer 3-same: 0 1 U 11110 size(2) 1 Rm opcode(5) 1 Rn Rd
	if (ins & 0xdf200400) == 0x5e200400 {
		u := (ins >> 29) & 1
		size := (ins >> 22) & 3
		opcode := (ins >> 11) & 0x1f
		esize := uint(8 << size)
		var mask uint64 = ^uint64(0)
		if esize < 64 {
			mask = (uint64(1) << esize) - 1
		}
		a := c.V[rn][0] & mask
		b := c.V[rm][0] & mask
		sa := int64(a<<(64-esize)) >> (64 - esize)
		sb := int64(b<<(64-esize)) >> (64 - esize)
		switch {
		case size == 3 && opcode == 0x10: // ADD Dd, Dn, Dm (u=0) / SUB Dd, Dn, Dm (u=1)
			if u == 0 {
				c.V[rd] = [2]uint64{a + b, 0}
			} else {
				c.V[rd] = [2]uint64{a - b, 0}
			}
			return true
		case size == 3 && opcode == 0x11: // CMTST (u=0) / CMEQ (u=1) Dd, Dn, Dm
			cond := (a & b) != 0
			if u == 1 {
				cond = a == b
			}
			if cond {
				c.V[rd] = [2]uint64{^uint64(0), 0}
			} else {
				c.V[rd] = [2]uint64{0, 0}
			}
			return true
		case size == 3 && opcode == 0x06: // CMGT (u=0) / CMHI (u=1) Dd, Dn, Dm
			cond := sa > sb
			if u == 1 {
				cond = a > b
			}
			if cond {
				c.V[rd] = [2]uint64{^uint64(0), 0}
			} else {
				c.V[rd] = [2]uint64{0, 0}
			}
			return true
		case size == 3 && opcode == 0x07: // CMGE (u=0) / CMHS (u=1) Dd, Dn, Dm
			cond := sa >= sb
			if u == 1 {
				cond = a >= b
			}
			if cond {
				c.V[rd] = [2]uint64{^uint64(0), 0}
			} else {
				c.V[rd] = [2]uint64{0, 0}
			}
			return true
		case size == 3 && opcode == 0x08: // SSHL (u=0) / USHL (u=1) Dd, Dn, Dm
			sh := int8(b & 0xff)
			var r uint64
			if sh >= 0 {
				if uint(sh) < 64 {
					r = a << uint(sh)
				}
			} else {
				rsh := uint(-int(sh))
				if rsh >= 64 {
					if u == 0 && sa < 0 {
						r = ^uint64(0)
					}
				} else if u == 0 {
					r = uint64(sa >> rsh)
				} else {
					r = a >> rsh
				}
			}
			c.V[rd] = [2]uint64{r, 0}
			return true
		case opcode == 0x01: // SQADD (u=0) / UQADD (u=1) scalar
			if u == 0 {
				if esize == 64 {
					s := sa + sb
					if (sa^s)&(sb^s) < 0 {
						if sa < 0 {
							c.V[rd] = [2]uint64{0x8000000000000000, 0}
						} else {
							c.V[rd] = [2]uint64{0x7fffffffffffffff, 0}
						}
					} else {
						c.V[rd] = [2]uint64{uint64(s), 0}
					}
				} else {
					c.V[rd] = [2]uint64{satSigned(sa+sb, esize), 0}
				}
			} else {
				if esize == 64 {
					s, carry := bits.Add64(a, b, 0)
					if carry != 0 {
						c.V[rd] = [2]uint64{^uint64(0), 0}
					} else {
						c.V[rd] = [2]uint64{s, 0}
					}
				} else {
					c.V[rd] = [2]uint64{satUnsigned(a+b, false, esize), 0}
				}
			}
			return true
		case opcode == 0x05: // SQSUB (u=0) / UQSUB (u=1) scalar
			if u == 0 {
				if esize == 64 {
					d := sa - sb
					if (sa^sb)&(sa^d) < 0 {
						if sa < 0 {
							c.V[rd] = [2]uint64{0x8000000000000000, 0}
						} else {
							c.V[rd] = [2]uint64{0x7fffffffffffffff, 0}
						}
					} else {
						c.V[rd] = [2]uint64{uint64(d), 0}
					}
				} else {
					c.V[rd] = [2]uint64{satSigned(sa-sb, esize), 0}
				}
			} else {
				if a < b {
					c.V[rd] = [2]uint64{0, 0}
				} else {
					c.V[rd] = [2]uint64{(a - b) & mask, 0}
				}
			}
			return true
		}
	}

	return false
}
