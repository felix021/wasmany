package arm64math

import (
	"testing"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

func TestFenv(t *testing.T) {
	for name, abi := range map[string]FenvABI{"linux": LinuxFenv, "darwin": DarwinFenv} {
		t.Run(name, func(t *testing.T) {
			fns := map[string]func(*arm64.CPU){}
			RegisterFenv(func(n string, fn func(*arm64.CPU)) { fns[n] = fn }, abi)
			Register(func(n string, fn func(*arm64.CPU)) { fns[n] = fn }, 0, 0)
			m := mem.New()
			c := arm64.New(m, nil)
			env := m.Calloc(1, 16)
			call := func(fn string, args ...uint64) uint64 {
				copy(c.X[:], args)
				fns[fn](c)
				return c.X[0]
			}
			want := func(what string, got, want uint64) {
				t.Helper()
				if got != want {
					t.Errorf("%s = %#x, want %#x", what, got, want)
				}
			}

			up := uint64(1<<22) >> abi.RoundShift
			want("fesetround", call("fesetround", up), 0)
			want("fegetround", call("fegetround"), up)
			want("FPCR", uint64(c.FPCR), 1<<22)
			c.SetD(0, 2.25)
			want("lrint", call("lrint"), 3)
			want("fesetround of nonsense", call("fesetround", 5), 1)
			if c.FPExact {
				t.Error("the rounding mode does not need the flags")
			}

			call("feraiseexcept", 0x11)
			want("fetestexcept", call("fetestexcept", 0x9f), 0x11)
			call("fegetexceptflag", env, 0x10)
			call("feclearexcept", 0x9f)
			call("fesetexceptflag", env, 0x1f)
			want("restored flags", call("fetestexcept", 0x9f), 0x10)

			call("feholdexcept", env)
			want("held flags", uint64(c.FPSR), 0)
			call("fesetround", 0)
			call("feraiseexcept", 2)
			call("feupdateenv", env)
			want("merged flags", uint64(c.FPSR), 0x12)
			want("restored FPCR", uint64(c.FPCR), 1<<22)
			if abi.DefaultEnv != 0 {
				call("fesetenv", abi.DefaultEnv)
				want("default FPCR", uint64(c.FPCR|c.FPSR), 0)
			}
		})
	}
}
