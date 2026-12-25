package harmony

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
)

const maxSafeInteger = 1<<53 - 1

// pandaNumber stores x as an integer where that loses nothing. Negative zero,
// NaN, infinities and values past 2^53 stay floating point.
func pandaNumber(x float64) pandaVal {
	if x == math.Trunc(x) && math.Abs(x) <= maxSafeInteger && !(x == 0 && math.Signbit(x)) {
		return pandaVal{kind: pvInt, i: int64(x)}
	}
	return pandaFloat(x)
}

// toNumber is ECMAScript ToNumber for primitives. It reports false for BigInt
// and for objects, whose conversion runs guest code.
func (v pandaVal) toNumber() (float64, bool) {
	switch v.kind {
	case pvInt, pvBool:
		return float64(v.i), true
	case pvFloat:
		return v.floatValue(), true
	case pvNull:
		return 0, true
	case pvUndef:
		return math.NaN(), true
	case pvStr:
		return stringToNumber(v.s), true
	}
	return 0, false
}

func stringToNumber(s string) float64 {
	s = strings.TrimSpace(s)
	switch s {
	case "":
		return 0
	case "Infinity", "+Infinity":
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	if len(s) > 2 && s[0] == '0' {
		base := map[byte]int{'x': 16, 'X': 16, 'o': 8, 'O': 8, 'b': 2, 'B': 2}[s[1]]
		if base != 0 {
			n, err := strconv.ParseUint(s[2:], base, 64)
			if err != nil {
				return math.NaN()
			}
			return float64(n)
		}
	}
	// ParseFloat also accepts "inf", "nan", hex floats and underscores.
	if strings.IndexFunc(s, func(r rune) bool { return !strings.ContainsRune("0123456789+-.eE", r) }) >= 0 {
		return math.NaN()
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil && !math.IsInf(f, 0) {
		return math.NaN()
	}
	return f
}

// formatNumber is ECMAScript Number::toString for radix 10.
func formatNumber(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	}
	if a := math.Abs(f); a >= 1e-6 && a < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(f, 'e', -1, 64), "e")
	return mantissa + "e" + exponent[:1] + strings.TrimLeft(exponent[1:], "0")
}

func toInt32(f float64) int32 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return int32(uint32(int64(math.Mod(math.Trunc(f), 1<<32))))
}

// pandaPow is the ** operator. Go's Pow follows C where 1 and NaN are concerned.
func pandaPow(base, exponent float64) float64 {
	if math.IsNaN(exponent) || math.Abs(base) == 1 && math.IsInf(exponent, 0) {
		return math.NaN()
	}
	return math.Pow(base, exponent)
}

// pandaCompare evaluates a relational operator (0x11 <, 0x12 <=, 0x13 >, 0x14 >=).
func pandaCompare(op byte, a, b pandaVal) (result, ok bool) {
	var order int
	if a.kind == pvStr && b.kind == pvStr {
		order = slices.Compare(utf16.Encode([]rune(a.s)), utf16.Encode([]rune(b.s)))
	} else {
		x, okX := a.toNumber()
		y, okY := b.toNumber()
		if !okX || !okY {
			return false, false
		}
		switch {
		case x < y:
			order = -1
		case x > y:
			order = 1
		case x != y: // NaN
			return false, true
		}
	}
	switch op {
	case 0x11:
		return order < 0, true
	case 0x12:
		return order <= 0, true
	case 0x13:
		return order > 0, true
	}
	return order >= 0, true
}

func pandaAdd(a, b pandaVal) pandaVal {
	if a.kind == pvStr || b.kind == pvStr {
		text := func(v pandaVal) string {
			if v.kind == pvUndef {
				return "undefined"
			}
			return v.asString()
		}
		return pandaVal{kind: pvStr, s: text(a) + text(b)}
	}
	return pandaArith(a, b, func(x, y float64) float64 { return x + y })
}

func pandaSub(a, b pandaVal) pandaVal {
	return pandaArith(a, b, func(x, y float64) float64 { return x - y })
}

func pandaMul(a, b pandaVal) pandaVal {
	return pandaArith(a, b, func(x, y float64) float64 { return x * y })
}

func pandaArith(a, b pandaVal, op func(x, y float64) float64) pandaVal {
	x, okX := a.toNumber()
	y, okY := b.toNumber()
	if !okX || !okY {
		return pandaFloat(math.NaN())
	}
	return pandaNumber(op(x, y))
}
