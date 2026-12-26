package frameworks

import (
	"math"
	"testing"

	"github.com/felix021/wasmany/pkg/ios/macho"
)

func TestDataConstants(t *testing.T) {
	e, _, _, _ := layoutScene()
	rt := e.RT
	word := func(name string) uint64 {
		p, ok := rt.ResolveMachODataSymbol(&macho.ImportSym{Name: "_" + name})
		if !ok {
			t.Fatalf("%s is not a data symbol", name)
		}
		return rt.Mem.Read64(p)
	}
	for _, c := range stringDataConstants {
		if got := rt.GoString(word(c[0])); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
	for _, c := range float64DataConstants {
		if got := math.Float64frombits(word(c.name)); got != c.value {
			t.Errorf("%s = %v, want %v", c.name, got, c.value)
		}
	}
	for _, c := range uint64DataConstants {
		if got := word(c.name); got != c.value {
			t.Errorf("%s = %#x, want %#x", c.name, got, c.value)
		}
	}
	streams := map[uint64]string{}
	for _, name := range []string{"__stdinp", "__stdoutp", "__stderrp"} {
		file := word(name)
		if other, dup := streams[file]; dup || rt.Mem.ReadBytes(file, 128) == nil {
			t.Errorf("%s = %#x: unmapped or the same as %q", name, file, other)
		}
		streams[file] = name
	}
}
