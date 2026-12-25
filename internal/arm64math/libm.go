// Package arm64math implements scalar C math calls using the AArch64 ABI.
package arm64math

import (
	"math"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

// Register installs single and double precision entry points in a stable
// order. FP_ILOGB0 and FP_ILOGBNAN are defined by the guest SDK.
func Register(put func(string, func(*arm64.CPU)), ilogb0, ilogbNaN int32) {
	unary := func(name string, fn func(float64) float64) {
		put(name, func(c *arm64.CPU) { c.SetD(0, fn(c.GetD(0))) })
		put(name+"f", func(c *arm64.CPU) { c.SetS(0, float32(fn(float64(c.GetS(0))))) })
	}
	binary := func(name string, fn func(float64, float64) float64) {
		put(name, func(c *arm64.CPU) { c.SetD(0, fn(c.GetD(0), c.GetD(1))) })
		put(name+"f", func(c *arm64.CPU) { c.SetS(0, float32(fn(float64(c.GetS(0)), float64(c.GetS(1))))) })
	}
	unary("sin", math.Sin)
	unary("cos", math.Cos)
	unary("tan", math.Tan)
	unary("asin", math.Asin)
	unary("acos", math.Acos)
	unary("atan", math.Atan)
	unary("sinh", math.Sinh)
	unary("cosh", math.Cosh)
	unary("tanh", math.Tanh)
	unary("sqrt", math.Sqrt)
	unary("cbrt", math.Cbrt)
	unary("exp", math.Exp)
	unary("exp2", math.Exp2)
	unary("expm1", math.Expm1)
	unary("log", math.Log)
	unary("log2", math.Log2)
	unary("log10", math.Log10)
	unary("log1p", math.Log1p)
	unary("floor", math.Floor)
	unary("ceil", math.Ceil)
	unary("round", math.Round)
	unary("trunc", math.Trunc)
	for _, name := range []string{"rint", "nearbyint"} {
		put(name, func(c *arm64.CPU) { c.SetD(0, roundCurrent(c, c.GetD(0))) })
		put(name+"f", func(c *arm64.CPU) { c.SetS(0, float32(roundCurrent(c, float64(c.GetS(0))))) })
	}
	for _, name := range []string{"lrint", "llrint"} {
		put(name, func(c *arm64.CPU) { c.X[0] = toInt64(roundCurrent(c, c.GetD(0))) })
		put(name+"f", func(c *arm64.CPU) { c.X[0] = toInt64(roundCurrent(c, float64(c.GetS(0)))) })
	}
	for _, name := range []string{"lround", "llround"} {
		put(name, func(c *arm64.CPU) { c.X[0] = toInt64(math.Round(c.GetD(0))) })
		put(name+"f", func(c *arm64.CPU) { c.X[0] = toInt64(math.Round(float64(c.GetS(0)))) })
	}
	unary("fabs", math.Abs)
	unary("erf", math.Erf)
	unary("erfc", math.Erfc)
	unary("tgamma", math.Gamma)
	unary("asinh", math.Asinh)
	unary("acosh", math.Acosh)
	unary("atanh", math.Atanh)
	binary("atan2", math.Atan2)
	binary("pow", math.Pow)
	binary("fmod", math.Mod)
	binary("remainder", math.Remainder)
	binary("hypot", math.Hypot)
	binary("fmin", fmin)
	binary("fmax", fmax)
	binary("copysign", math.Copysign)
	// nextafterf must step by a float32 ULP, not a float64 ULP.
	put("nextafterf", func(c *arm64.CPU) {
		x, y := c.GetS(0), c.GetS(1)
		if x != y {
			y = math.Nextafter32(x, y)
		}
		c.SetS(0, y)
	})
	put("nextafter", func(c *arm64.CPU) {
		x, y := c.GetD(0), c.GetD(1)
		if x != y {
			y = math.Nextafter(x, y)
		}
		c.SetD(0, y)
	})
	put("nan", func(c *arm64.CPU) { c.SetD(0, math.NaN()) })
	put("nanf", func(c *arm64.CPU) { c.SetS(0, float32(math.NaN())) })
	for _, name := range []string{"scalbn", "ldexp"} {
		put(name, func(c *arm64.CPU) { c.SetD(0, math.Ldexp(c.GetD(0), int(int32(c.X[0])))) })
		put(name+"f", func(c *arm64.CPU) { c.SetS(0, float32(math.Ldexp(float64(c.GetS(0)), int(int32(c.X[0]))))) })
	}
	ilogb := func(x float64) uint64 {
		switch {
		case x == 0:
			return uint64(uint32(ilogb0))
		case math.IsNaN(x):
			return uint64(uint32(ilogbNaN))
		case math.IsInf(x, 0):
			return math.MaxInt32
		default:
			return uint64(uint32(math.Ilogb(x)))
		}
	}
	put("ilogb", func(c *arm64.CPU) { c.X[0] = ilogb(c.GetD(0)) })
	put("ilogbf", func(c *arm64.CPU) { c.X[0] = ilogb(float64(c.GetS(0))) })
	put("frexp", func(c *arm64.CPU) { c.SetD(0, frexp(c, c.GetD(0))) })
	put("frexpf", func(c *arm64.CPU) { c.SetS(0, float32(frexp(c, float64(c.GetS(0))))) })
	put("modf", func(c *arm64.CPU) {
		i, f := modf(c.GetD(0))
		if c.X[0] != 0 {
			c.Mem.Write64(c.X[0], math.Float64bits(i))
		}
		c.SetD(0, f)
	})
	put("modff", func(c *arm64.CPU) {
		i, f := modf(float64(c.GetS(0)))
		if c.X[0] != 0 {
			c.Mem.Write32(c.X[0], math.Float32bits(float32(i)))
		}
		c.SetS(0, float32(f))
	})
}

func frexp(c *arm64.CPU, x float64) float64 {
	f, exp := math.Frexp(x)
	if c.X[0] != 0 {
		c.Mem.Write32(c.X[0], uint32(exp))
	}
	return f
}

func modf(x float64) (float64, float64) {
	if math.IsInf(x, 0) {
		return x, math.Copysign(0, x)
	}
	return math.Modf(x)
}

// C fmin and fmax prefer the numeric operand when exactly one is NaN.
func fmin(x, y float64) float64 {
	if math.IsNaN(x) {
		return y
	}
	if math.IsNaN(y) {
		return x
	}
	return math.Min(x, y)
}

func fmax(x, y float64) float64 {
	if math.IsNaN(x) {
		return y
	}
	if math.IsNaN(y) {
		return x
	}
	return math.Max(x, y)
}
