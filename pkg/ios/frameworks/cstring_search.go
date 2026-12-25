package frameworks

import (
	"bytes"
	"math"

	"github.com/felix021/wasmany/pkg/ios/mem"
	"github.com/felix021/wasmany/pkg/ios/objc"
)

func (e *Env) registerCStringSearch() {
	rt := e.RT
	for _, bounded := range []bool{false, true} {
		prefix := "_str"
		if bounded {
			prefix += "n"
		}
		lenKind, cmpKind := mem.LeafStrlen, mem.LeafStrcmp
		if bounded {
			lenKind, cmpKind = mem.LeafNone, mem.LeafStrncmp
		}
		rt.RegisterLeaf(prefix+"len", lenKind, func(rt *objc.Runtime) {
			limit := uint64(math.MaxUint64)
			if bounded {
				limit = rt.CPU.X[1]
			}
			b, _ := rt.Mem.CStringBytes(rt.CPU.X[0], limit)
			rt.CPU.X[0] = uint64(len(b))
		})
		rt.RegisterLeaf(prefix+"cmp", cmpKind, func(rt *objc.Runtime) {
			limit := uint64(math.MaxUint64)
			if bounded {
				limit = rt.CPU.X[2]
			}
			a, _ := rt.Mem.CStringBytes(rt.CPU.X[0], limit)
			b, _ := rt.Mem.CStringBytes(rt.CPU.X[1], limit)
			rt.CPU.X[0] = uint64(int64(bytes.Compare(a, b)))
		})
	}
	for _, name := range []string{"_strchr", "_strrchr", "_index", "_rindex"} {
		rt.RegisterSymbol(name, func(rt *objc.Runtime) {
			src, ch := rt.CPU.X[0], byte(rt.CPU.X[1])
			b, terminated := rt.Mem.CStringBytes(src, math.MaxUint64)
			var i int
			switch {
			case ch == 0 && terminated:
				i = len(b)
			case name == "_strrchr" || name == "_rindex":
				i = bytes.LastIndexByte(b, ch)
			default:
				i = bytes.IndexByte(b, ch)
			}
			rt.CPU.X[0] = 0
			if i >= 0 {
				rt.CPU.X[0] = src + uint64(i)
			}
		})
	}
	rt.RegisterSymbol("_strstr", func(rt *objc.Runtime) {
		src := rt.CPU.X[0]
		a, _ := rt.Mem.CStringBytes(src, math.MaxUint64)
		b, _ := rt.Mem.CStringBytes(rt.CPU.X[1], math.MaxUint64)
		rt.CPU.X[0] = 0
		if i := bytes.Index(a, b); i >= 0 {
			rt.CPU.X[0] = src + uint64(i)
		}
	})
	rt.RegisterLeaf("_memchr", mem.LeafMemchr, func(rt *objc.Runtime) {
		src, n := rt.CPU.X[0], rt.CPU.X[2]
		b, ok := rt.Mem.Slice(src, n)
		if !ok {
			b = rt.Mem.ReadBytes(src, n)
		}
		rt.CPU.X[0] = 0
		if i := bytes.IndexByte(b, byte(rt.CPU.X[1])); i >= 0 {
			rt.CPU.X[0] = src + uint64(i)
		}
	})
}
