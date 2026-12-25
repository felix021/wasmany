package arm64

import "math"

// Go may fuse a*b + c on some targets and never does on js/wasm, so FMADD and
// FMLA spell out the single rounding, and other code converts to stop fusing.

func fma64(a, b, c float64) float64 {
	// Without an FMA instruction math.FMA computes a*b + 0 here, which turns a
	// negative product that underflows into +0.
	if c == 0 && a != 0 && b != 0 {
		return a * b
	}
	return math.FMA(a, b, c)
}

// fmaNarrow computes a*b + c for widened singles or halves. The product is exact;
// an inexact sum moves to its odd neighbour, so narrowing rounds only once.
func fmaNarrow(a, b, c float64) float64 {
	p := float64(a * b)
	r := float64(p + c)
	t := float64(r - p)
	err := float64(p-float64(r-t)) + float64(c-t)
	bits := math.Float64bits(r)
	if math.Abs(err) > 0 && bits&1 == 0 {
		if math.Signbit(err) == math.Signbit(r) {
			bits++
		} else {
			bits--
		}
	}
	return math.Float64frombits(bits)
}

func fma32(a, b, c float32) float32 {
	return float32(fmaNarrow(float64(a), float64(b), float64(c)))
}

// fpMax and fpMin implement FMAX and FMIN, where a NaN always wins. For math.Max
// and math.Min an infinity beats it.
func fpMax(a, b float64) float64 {
	if a != a || b != b {
		return a + b
	}
	return math.Max(a, b)
}

func fpMin(a, b float64) float64 {
	if a != a || b != b {
		return a + b
	}
	return math.Min(a, b)
}

// maxNum and minNum implement FMAXNM and FMINNM: a quiet NaN loses to a number.
func maxNum(a, b float64) float64 {
	switch {
	case math.IsNaN(a):
		return b
	case math.IsNaN(b):
		return a
	}
	return fpMax(a, b)
}

func minNum(a, b float64) float64 {
	switch {
	case math.IsNaN(a):
		return b
	case math.IsNaN(b):
		return a
	}
	return fpMin(a, b)
}

// getFP reads a scalar register as ftype 0 (single), 1 (double) or 3 (half), widened exactly.
func (c *CPU) getFP(r, ftype uint32) float64 {
	switch ftype {
	case 1:
		return c.GetD(r)
	case 3:
		return math.Float64frombits(fp16ToFp64Bits(uint16(c.V[r][0])))
	}
	return float64(c.GetS(r))
}

func (c *CPU) setFP(r, ftype uint32, v float64) {
	switch ftype {
	case 1:
		c.SetD(r, v)
	case 3:
		c.V[r] = [2]uint64{uint64(fp64ToFp16Bits(math.Float64bits(v)))}
	default:
		c.SetS(r, float32(v))
	}
}

// intToFP converts an integer register. For singles and halves the bits a double
// cannot hold are folded into its last one, so that narrowing rounds only once.
func intToFP(raw uint64, signed, sf bool, ftype uint32) float64 {
	if !sf {
		raw = uint64(uint32(raw))
		if signed {
			raw = uint64(int64(int32(raw)))
		}
	}
	neg := signed && int64(raw) < 0
	if neg {
		raw = -raw
	}
	if ftype != 1 && raw>>53 != 0 {
		sticky := raw & 0x7ff
		raw &^= 0x7ff
		if sticky != 0 {
			raw |= 0x800
		}
	}
	if neg {
		return -float64(raw)
	}
	return float64(raw)
}

func infTimesZero(a, b float64) bool {
	return math.IsInf(a, 0) && b == 0 || math.IsInf(b, 0) && a == 0
}

// mulx is FMULX: a*b, but 2 with the sign of the product for infinity times zero.
func mulx(a, b float64) float64 {
	if infTimesZero(a, b) {
		if math.Signbit(a) != math.Signbit(b) {
			return -2
		}
		return 2
	}
	return a * b
}

// recipStep is FRECPS, 2 - a*b, and rsqrtStep FRSQRTS, (3 - a*b) / 2, each with one
// rounding: halving the larger factor is exact.
func recipStep(a, b float64, double bool) float64 {
	if infTimesZero(a, b) {
		return 2
	}
	if double {
		return fma64(-a, b, 2)
	}
	return fmaNarrow(-a, b, 2)
}

func rsqrtStep(a, b float64, double bool) float64 {
	if infTimesZero(a, b) {
		return 1.5
	}
	if math.Abs(a) >= math.Abs(b) {
		a /= 2
	} else {
		b /= 2
	}
	if double {
		return fma64(-a, b, 1.5)
	}
	return fmaNarrow(-a, b, 1.5)
}

// fpEstimate returns the 8-bit estimate the architecture defines for FRECPE and
// FRSQRTE. bits holds a double or, if !double, a single.
func fpEstimate(bits uint64, double, rsqrt bool) uint64 {
	fb, emax := uint(52), int64(2047)
	if !double {
		fb, emax = 23, 255
	}
	bias := emax >> 1
	signBit := (uint64(emax) + 1) << fb
	sign, inf := bits&signBit, uint64(emax)<<fb
	e := int64(bits>>fb) & emax
	f := (bits & (1<<fb - 1)) << (52 - fb)
	const top, all = uint64(1) << 51, uint64(1)<<52 - 1
	switch {
	case e == emax && f != 0:
		return bits | 1<<(fb-1)
	case e == 0 && f == 0:
		return sign | inf
	}
	if rsqrt {
		if sign != 0 {
			return inf | 1<<(fb-1)
		}
		if e == emax {
			return 0
		}
		if e == 0 {
			for ; f&top == 0; e-- {
				f = f << 1 & all
			}
			f = f << 1 & all
		}
		a := 256 | f>>44
		if e&1 != 0 {
			a = 128 | f>>45
		}
		if a < 256 {
			a = a*2 + 1
		} else {
			a = (a | 1) * 2
		}
		b := uint64(512)
		for a*(b+1)*(b+1) < 1<<28 {
			b++
		}
		return uint64((3*bias-1-e)>>1)<<fb | ((b+1)/2&0xff)<<(fb-8)
	}
	if e == emax {
		return sign
	}
	if e == 0 {
		switch {
		case f>>50 == 0:
			return sign | inf // overflows
		case f&top == 0:
			e, f = -1, f<<2&all
		default:
			f = f << 1 & all
		}
	}
	a := (256|f>>44)*2 + 1
	r := ((1<<19/a + 1) / 2 & 0xff) << 44
	re := 2*bias - 1 - e
	switch re {
	case 0:
		r = top | r>>1
	case -1:
		r, re = top>>1|r>>2, 0
	}
	return sign | uint64(re)<<fb | r>>(52-fb)
}
