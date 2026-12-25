package arm64math

import (
	"math"

	"github.com/felix021/wasmany/pkg/ios/arm64"
)

// FenvABI is a C library's layout of <fenv.h>.
type FenvABI struct {
	EnvSize    uint64 // bytes per fenv_t field, 4 or 8
	StatusLast bool   // fenv_t is {fpcr, fpsr} instead of {fpsr, fpcr}
	FlagSize   uint64 // sizeof(fexcept_t)
	RoundShift uint32 // fegetround() << RoundShift is FPCR.RMode in place
	DefaultEnv uint64 // FE_DFL_ENV if that is an address without guest memory behind it, else 0
}

var (
	// LinuxFenv is the layout of Bionic and musl. Their FE_DFL_ENV is (fenv_t *)-1
	// in musl and &__fe_dfl_env in Bionic.
	LinuxFenv = FenvABI{EnvSize: 4, StatusLast: true, FlagSize: 4, RoundShift: 22, DefaultEnv: ^uint64(0)}
	// DarwinFenv is the layout of libSystem, whose FE_DFL_ENV is &_FE_DFL_ENV.
	DarwinFenv = FenvABI{EnvSize: 8, FlagSize: 2}
)

const (
	feAll   = 0x9f // invalid, divide by zero, overflow, underflow, inexact, input denormal
	fpcrRM  = 3 << 22
	fpcrAll = 0x03c80000
)

// RegisterFenv installs the <fenv.h> functions. A call to any that touches the
// exception flags makes the CPU track them from then on.
func RegisterFenv(put func(string, func(*arm64.CPU)), abi FenvABI) {
	ok := func(c *arm64.CPU) { c.X[0] = 0 }
	arg := func(c *arm64.CPU, i int) uint32 { return uint32(c.X[i]) & feAll }
	readField := func(c *arm64.CPU, p, i uint64) uint32 { return c.Mem.Read32(p + i*abi.EnvSize) }
	writeField := func(c *arm64.CPU, p, i uint64, v uint32) {
		if abi.EnvSize == 8 {
			c.Mem.Write64(p+i*8, uint64(v))
		} else {
			c.Mem.Write32(p+i*4, v)
		}
	}
	store := func(c *arm64.CPU, p uint64) {
		if abi.StatusLast {
			writeField(c, p, 0, c.FPCR)
			writeField(c, p, 1, c.FPSR)
		} else {
			writeField(c, p, 0, c.FPSR)
			writeField(c, p, 1, c.FPCR)
		}
	}
	load := func(c *arm64.CPU, p uint64) {
		var status, control uint32
		if p != abi.DefaultEnv || p == 0 {
			status, control = readField(c, p, 0), readField(c, p, 1)
			if abi.StatusLast {
				status, control = control, status
			}
		}
		c.FPSR, c.FPCR = status, control&fpcrAll
	}
	flags := func(name string, fn func(*arm64.CPU)) {
		put(name, func(c *arm64.CPU) { c.FPExact = true; fn(c) })
	}

	flags("feclearexcept", func(c *arm64.CPU) { c.FPSR &^= arg(c, 0); ok(c) })
	flags("feraiseexcept", func(c *arm64.CPU) { c.FPSR |= arg(c, 0); ok(c) })
	flags("fetestexcept", func(c *arm64.CPU) { c.X[0] = uint64(c.FPSR & arg(c, 0)) })
	flags("fegetexceptflag", func(c *arm64.CPU) {
		if v := c.FPSR & arg(c, 1); abi.FlagSize == 2 {
			c.Mem.Write16(c.X[0], uint16(v))
		} else {
			c.Mem.Write32(c.X[0], v)
		}
		ok(c)
	})
	flags("fesetexceptflag", func(c *arm64.CPU) {
		var v uint32
		if abi.FlagSize == 2 {
			v = uint32(c.Mem.Read16(c.X[0]))
		} else {
			v = c.Mem.Read32(c.X[0])
		}
		c.FPSR = c.FPSR&^arg(c, 1) | v&arg(c, 1)
		ok(c)
	})
	flags("fegetenv", func(c *arm64.CPU) { store(c, c.X[0]); ok(c) })
	flags("feholdexcept", func(c *arm64.CPU) { store(c, c.X[0]); c.FPSR &^= feAll; ok(c) })
	flags("feupdateenv", func(c *arm64.CPU) {
		raised := c.FPSR & feAll
		load(c, c.X[0])
		c.FPSR |= raised
		ok(c)
	})
	put("fesetenv", func(c *arm64.CPU) { load(c, c.X[0]); ok(c) })
	put("fegetround", func(c *arm64.CPU) { c.X[0] = uint64(c.FPCR & fpcrRM >> abi.RoundShift) })
	put("fesetround", func(c *arm64.CPU) {
		mode := uint32(c.X[0])
		if mode<<abi.RoundShift&^fpcrRM != 0 || mode<<abi.RoundShift>>abi.RoundShift != mode {
			c.X[0] = 1
			return
		}
		c.FPCR = c.FPCR&^fpcrRM | mode<<abi.RoundShift
		ok(c)
	})
	// Traps on exceptions are optional in the architecture, and not provided.
	put("fegetexcept", ok)
	put("fedisableexcept", ok)
	put("feenableexcept", func(c *arm64.CPU) { c.X[0] = ^uint64(0) >> 32 })
}

// roundCurrent rounds to an integer in the direction FPCR selects.
func roundCurrent(c *arm64.CPU, x float64) float64 {
	switch c.FPCR >> 22 & 3 {
	case 1:
		return math.Ceil(x)
	case 2:
		return math.Floor(x)
	case 3:
		return math.Trunc(x)
	}
	return math.RoundToEven(x)
}

// toInt64 converts like FCVTZS: NaN gives 0 and large values saturate.
func toInt64(x float64) uint64 {
	switch {
	case x != x:
		return 0
	case x >= 1<<63:
		return math.MaxInt64
	case x < -(1 << 63):
		return 1 << 63
	}
	return uint64(int64(x))
}
