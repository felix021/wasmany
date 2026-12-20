package frameworks

import "github.com/felix021/wasmany/pkg/ios/objc"

// One default zone per runtime. The 64-bit malloc_zone_t layout through
// version 6 includes memalign and free_definite_size at offsets 112 and 120.
func (e *Env) registerMallocZone() {
	rt := e.RT
	zone := rt.AllocDataSymbol("_wasmany_default_malloc_zone", 128)
	name := rt.Mem.AllocCString("DefaultMallocZone")
	rt.Mem.Write64(zone+72, name)
	rt.Mem.Write32(zone+104, 6)
	rt.RegisterSymbol("_malloc_default_zone", func(rt *objc.Runtime) { rt.CPU.X[0] = zone })
	rt.RegisterSymbol("_malloc_zone_from_ptr", func(rt *objc.Runtime) {
		if rt.Mem.IsAlloc(rt.CPU.X[0]) {
			rt.CPU.X[0] = zone
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_malloc_get_zone_name", func(rt *objc.Runtime) {
		if rt.CPU.X[0] == zone {
			rt.CPU.X[0] = name
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_malloc_size", func(rt *objc.Runtime) { rt.CPU.X[0], _ = rt.Mem.AllocInfo(rt.CPU.X[0]) })
	rt.RegisterSymbol("_malloc_good_size", func(rt *objc.Runtime) {
		size := rt.CPU.X[0]
		if size <= 256<<20 {
			rt.CPU.X[0] = (max(size, 16) + 15) &^ 15
		}
	})
	rt.RegisterSymbol("_posix_memalign", func(rt *objc.Runtime) {
		out, align, size := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		if out == 0 || align < 8 || align&(align-1) != 0 {
			rt.CPU.X[0] = darwinEINVAL
			return
		}
		p := rt.Mem.MallocAlign(size, align)
		if p == 0 {
			rt.CPU.X[0] = 12
			return
		} // ENOMEM
		rt.Mem.Write64(out, p)
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_valloc", func(rt *objc.Runtime) { rt.CPU.X[0] = rt.Mem.MallocAlign(rt.CPU.X[0], 16384) })
	register := func(offset uint64, symbol string, fn func(*objc.Runtime)) {
		handler := func(rt *objc.Runtime) {
			if rt.CPU.X[0] != zone {
				rt.CPU.X[0] = 0
				return
			}
			fn(rt)
		}
		rt.Mem.Write64(zone+offset, rt.HostFunction(handler))
		rt.RegisterSymbol("_malloc_zone_"+symbol, handler)
	}
	register(16, "size", func(rt *objc.Runtime) { rt.CPU.X[0], _ = rt.Mem.AllocInfo(rt.CPU.X[1]) })
	register(24, "malloc", func(rt *objc.Runtime) { rt.CPU.X[0] = rt.Mem.Malloc(rt.CPU.X[1]) })
	register(32, "calloc", func(rt *objc.Runtime) { rt.CPU.X[0] = rt.Mem.Calloc(rt.CPU.X[1], rt.CPU.X[2]) })
	register(40, "valloc", func(rt *objc.Runtime) { rt.CPU.X[0] = rt.Mem.MallocAlign(rt.CPU.X[1], 16384) })
	free := func(rt *objc.Runtime) { rt.Mem.Free(rt.CPU.X[1]); rt.CPU.X[0] = 0 }
	register(48, "free", free)
	register(56, "realloc", func(rt *objc.Runtime) { rt.CPU.X[0] = rt.Mem.Realloc(rt.CPU.X[1], rt.CPU.X[2]) })
	register(112, "memalign", func(rt *objc.Runtime) {
		align := rt.CPU.X[1]
		if align < 8 || align&(align-1) != 0 {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = rt.Mem.MallocAlign(rt.CPU.X[2], align)
	})
	register(120, "free_definite_size", free)
}
