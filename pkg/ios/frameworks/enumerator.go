package frameworks

import (
	"slices"

	"github.com/felix021/wasmany/pkg/ios/objc"
)

type nsEnumeratorData struct {
	items []uint64
	index int
}

func (e *Env) makeNSEnumerator(items []uint64) uint64 {
	return e.RT.AllocHostObj("NSEnumerator", &nsEnumeratorData{
		items: slices.Clone(items),
	})
}

func (e *Env) registerCollectionEnumerators() {
	rt := e.RT
	rt.RegisterHostClass("NSEnumerator", "NSObject")

	getEnum := func(self uint64) *nsEnumeratorData {
		ho := rt.EnsureHostObj(self)
		if d, ok := ho.Data.(*nsEnumeratorData); ok {
			return d
		}
		d := &nsEnumeratorData{}
		ho.Data = d
		return d
	}

	rt.AddMethod("NSEnumerator", "nextObject", func(rt *objc.Runtime, self uint64, _ string) {
		d := getEnum(self)
		if d.index < len(d.items) {
			rt.CPU.X[0] = d.items[d.index]
			d.index++
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSEnumerator", "allObjects", func(rt *objc.Runtime, self uint64, _ string) {
		d := getEnum(self)
		var rem []uint64
		if d.index < len(d.items) {
			rem = slices.Clone(d.items[d.index:])
			d.index = len(d.items)
		}
		rt.CPU.X[0] = e.MakeNSArray(rem)
	})
	rt.AddMethod("NSEnumerator", "countByEnumeratingWithState:objects:count:", func(rt *objc.Runtime, self uint64, _ string) {
		d := getEnum(self)
		statePtr, bufPtr, maxCnt := rt.CPU.X[2], rt.CPU.X[3], rt.CPU.X[4]
		if d.index >= len(d.items) || maxCnt == 0 {
			rt.CPU.X[0] = 0
			return
		}
		n := uint64(len(d.items) - d.index)
		if n > maxCnt {
			n = maxCnt
		}
		for i := uint64(0); i < n; i++ {
			rt.Mem.Write64(bufPtr+i*8, d.items[d.index+int(i)])
		}
		d.index += int(n)
		rt.Mem.Write64(statePtr+0, uint64(d.index))
		rt.Mem.Write64(statePtr+8, bufPtr)
		rt.Mem.Write64(statePtr+16, statePtr+24)
		rt.Mem.Write64(statePtr+24, 1)
		rt.CPU.X[0] = n
	})

	rt.AddMethod("NSArray", "objectEnumerator", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.makeNSEnumerator(e.ReadNSArray(self))
	})
	rt.AddMethod("NSArray", "reverseObjectEnumerator", func(rt *objc.Runtime, self uint64, _ string) {
		items := slices.Clone(e.ReadNSArray(self))
		slices.Reverse(items)
		rt.CPU.X[0] = e.makeNSEnumerator(items)
	})
	rt.AddMethod("NSDictionary", "keyEnumerator", func(rt *objc.Runtime, self uint64, _ string) {
		keys := rt.CallObjC(self, "allKeys")
		rt.CPU.X[0] = e.makeNSEnumerator(e.ReadNSArray(keys))
	})
	rt.AddMethod("NSDictionary", "objectEnumerator", func(rt *objc.Runtime, self uint64, _ string) {
		vals := rt.CallObjC(self, "allValues")
		rt.CPU.X[0] = e.makeNSEnumerator(e.ReadNSArray(vals))
	})

	dedupSetItems := func(raw []uint64) []uint64 {
		out := make([]uint64, 0, len(raw))
		for _, item := range raw {
			if item == 0 {
				continue
			}
			dup := false
			for _, existing := range out {
				if existing == item || rt.CallObjC(existing, "isEqual:", item) != 0 {
					dup = true
					break
				}
			}
			if !dup {
				out = append(out, item)
			}
		}
		return out
	}
	setClassFor := func(clsAddr uint64) string {
		if clsAddr == rt.Classes["NSMutableSet"].Addr {
			return "NSMutableSet"
		}
		return "NSSet"
	}

	rt.AddMethod("NSSet", "objectEnumerator", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = e.makeNSEnumerator(e.ReadNSArray(self))
	})
	rt.AddClassMethod("NSSet", "setWithArray:", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = rt.AllocHostObj(setClassFor(self), &nsArrayData{Items: dedupSetItems(e.ReadNSArray(rt.CPU.X[2]))})
	})
	rt.AddClassMethod("NSSet", "setWithObjects:", func(rt *objc.Runtime, self uint64, _ string) {
		var items []uint64
		if first := rt.CPU.X[2]; first != 0 {
			items = append(items, first)
			for slot := uint64(0); slot < 128; slot++ {
				v := rt.Mem.Read64(rt.CPU.SP + slot*8)
				if v == 0 {
					break
				}
				items = append(items, v)
			}
		}
		rt.CPU.X[0] = rt.AllocHostObj(setClassFor(self), &nsArrayData{Items: dedupSetItems(items)})
	})
	rt.AddClassMethod("NSSet", "setWithSet:", func(rt *objc.Runtime, self uint64, _ string) {
		rt.CPU.X[0] = rt.AllocHostObj(setClassFor(self), &nsArrayData{Items: dedupSetItems(e.ReadNSArray(rt.CPU.X[2]))})
	})
	rt.AddClassMethod("NSSet", "setWithObjects:count:", func(rt *objc.Runtime, self uint64, _ string) {
		ptr, cnt := rt.CPU.X[2], rt.CPU.X[3]
		raw := make([]uint64, 0, min(cnt, 65536))
		for i := uint64(0); i < cnt && i < 65536; i++ {
			raw = append(raw, rt.Mem.Read64(ptr+i*8))
		}
		rt.CPU.X[0] = rt.AllocHostObj(setClassFor(self), &nsArrayData{Items: dedupSetItems(raw)})
	})
	rt.AddMethod("NSSet", "initWithArray:", func(rt *objc.Runtime, self uint64, _ string) {
		rt.EnsureHostObj(self).Data = &nsArrayData{Items: dedupSetItems(e.ReadNSArray(rt.CPU.X[2]))}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSSet", "initWithSet:", func(rt *objc.Runtime, self uint64, _ string) {
		rt.EnsureHostObj(self).Data = &nsArrayData{Items: dedupSetItems(e.ReadNSArray(rt.CPU.X[2]))}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSSet", "initWithObjects:count:", func(rt *objc.Runtime, self uint64, _ string) {
		ptr, cnt := rt.CPU.X[2], rt.CPU.X[3]
		raw := make([]uint64, 0, min(cnt, 65536))
		for i := uint64(0); i < cnt && i < 65536; i++ {
			raw = append(raw, rt.Mem.Read64(ptr+i*8))
		}
		rt.EnsureHostObj(self).Data = &nsArrayData{Items: dedupSetItems(raw)}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSSet", "member:", func(rt *objc.Runtime, self uint64, _ string) {
		target := rt.CPU.X[2]
		if target != 0 {
			for _, it := range e.ReadNSArray(self) {
				if it == target || rt.CallObjC(it, "isEqual:", target) != 0 {
					rt.CPU.X[0] = it
					return
				}
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSSet", "isEqualToSet:", func(rt *objc.Runtime, self uint64, _ string) {
		other := rt.CPU.X[2]
		if other == 0 || !rt.IsKindOfClass(other, rt.Classes["NSSet"]) {
			rt.CPU.X[0] = 0
			return
		}
		lhs, rhs := e.ReadNSArray(self), e.ReadNSArray(other)
		if len(lhs) != len(rhs) {
			rt.CPU.X[0] = 0
			return
		}
		for _, item := range lhs {
			if rt.CallObjC(other, "containsObject:", item) == 0 {
				rt.CPU.X[0] = 0
				return
			}
		}
		rt.CPU.X[0] = 1
	})
	for _, sel := range []string{"copy", "copyWithZone:"} {
		rt.AddMethod("NSSet", sel, func(rt *objc.Runtime, self uint64, _ string) {
			rt.CPU.X[0] = rt.AllocHostObj("NSSet", &nsArrayData{Items: slices.Clone(e.ReadNSArray(self))})
		})
	}
	for _, sel := range []string{"mutableCopy", "mutableCopyWithZone:"} {
		rt.AddMethod("NSSet", sel, func(rt *objc.Runtime, self uint64, _ string) {
			rt.CPU.X[0] = rt.AllocHostObj("NSMutableSet", &nsArrayData{Items: slices.Clone(e.ReadNSArray(self))})
		})
	}
}
