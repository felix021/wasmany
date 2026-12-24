package vm

import (
	"strings"
	"sync/atomic"

	"github.com/felix021/wasmany/pkg/android/dex"
)

type resolvedField struct {
	primSlot   int16 // >= 0: fixed DEX primitive slot; -1: not primitive; -2: unresolved
	refSlot    int16 // >= 0: fixed DEX reference slot; -1: not reference; -2: unresolved
	staticCell *Val  // permanent *Val cell for static field (zero lock & zero map access!)
	name       string
}

type resolvedMethod struct {
	declClass    *Class
	directTarget *Method // cached target for invoke-direct / invoke-static
	overrideGen  uint32

	// 2-way polymorphic inline cache for invoke-virtual / invoke-interface
	icGen   uint32
	icCls0  *Class
	icMeth0 *Method
	icCls1  *Class
	icMeth1 *Method
}

// dexCache holds pre-resolved runtime pointers for a single *dex.File inside a VM instance.
type dexCache struct {
	scope   *ClassScope
	strings []*Object
	types   []*Class
	fields  []resolvedField
	methods []resolvedMethod
}

func newDexCache(f *dex.File) *dexCache {
	return newScopedDexCache(f, nil)
}

func newScopedDexCache(f *dex.File, scope *ClassScope) *dexCache {
	dc := &dexCache{
		scope:   scope,
		strings: make([]*Object, len(f.Strings)),
		types:   make([]*Class, len(f.Types)),
		fields:  make([]resolvedField, len(f.Fields)),
		methods: make([]resolvedMethod, len(f.Methods)),
	}
	for i := range dc.fields {
		dc.fields[i].primSlot = -2
		dc.fields[i].refSlot = -2
	}
	return dc
}

func (v *VM) getDexCache(f *dex.File) *dexCache {
	if f == nil {
		return nil
	}
	v.dexCacheMu.RLock()
	dc := v.dexCaches[f]
	v.dexCacheMu.RUnlock()
	if dc != nil {
		return dc
	}
	v.dexCacheMu.Lock()
	if dc = v.dexCaches[f]; dc == nil {
		dc = newDexCache(f)
		if v.dexCaches == nil {
			v.dexCaches = make(map[*dex.File]*dexCache, 4)
		}
		v.dexCaches[f] = dc
	}
	v.dexCacheMu.Unlock()
	return dc
}

func (v *VM) resolveDexString(f *dex.File, dc *dexCache, idx uint32) *Object {
	if int(idx) < len(dc.strings) {
		if so := dc.strings[idx]; so != nil {
			return so
		}
	}
	so := v.NewString(f.Strings[idx])
	if f.StringsUTF16 != nil {
		if u16, ok := f.StringsUTF16[idx]; ok {
			so.SetUTF16(u16)
		}
	}
	if int(idx) < len(dc.strings) {
		dc.strings[idx] = so
	}
	return so
}

func (dc *dexCache) classScope() *ClassScope {
	if dc == nil {
		return nil
	}
	return dc.scope
}

func (v *VM) resolveDexType(f *dex.File, dc *dexCache, idx uint16) *Class {
	if int(idx) < len(dc.types) {
		if c := dc.types[idx]; c != nil {
			return c
		}
	}
	c := v.ResolveClassInScope(dc.classScope(), f.Types[idx])
	c.ensureLayout()
	if int(idx) < len(dc.types) {
		dc.types[idx] = c
	}
	return c
}

func (v *VM) resolveDexInstanceField(f *dex.File, idx uint16, rf *resolvedField) {
	v.resolveDexInstanceFieldInScope(f, nil, idx, rf)
}

func (v *VM) resolveDexInstanceFieldInScope(f *dex.File, dc *dexCache, idx uint16, rf *resolvedField) {
	fid := &f.Fields[idx]
	rf.name = fid.Name
	cls := v.ResolveClassInScope(dc.classScope(), fid.Class)
	cls.ensureLayout()
	for cur := cls; cur != nil; cur = cur.Super {
		if fld, ok := cur.FieldDefs[fid.Name]; ok && (fld.AccessFlags&dex.AccStatic) == 0 {
			cur.ensureLayout()
			if fld.IsRef {
				rf.refSlot = int16(fld.Slot)
				rf.primSlot = -1
			} else if fld.Type != "" {
				rf.primSlot = int16(fld.Slot)
				rf.refSlot = -1
			} else {
				rf.primSlot = -1
				rf.refSlot = -1
			}
			return
		}
	}
	rf.primSlot = -1
	rf.refSlot = -1
}

func (v *VM) resolveDexStaticField(f *dex.File, idx uint16, rf *resolvedField) (*Val, *Object) {
	return v.resolveDexStaticFieldInScope(f, nil, idx, rf)
}

func (v *VM) resolveDexStaticFieldInScope(f *dex.File, dc *dexCache, idx uint16, rf *resolvedField) (*Val, *Object) {
	fid := &f.Fields[idx]
	rf.name = fid.Name
	cls := v.ResolveClassInScope(dc.classScope(), fid.Class)
	var owner *Class
	for cur := cls; cur != nil; cur = cur.Super {
		if fld, ok := cur.FieldDefs[fid.Name]; ok && (fld.AccessFlags&dex.AccStatic) != 0 {
			owner = cur
			break
		}
	}
	if owner == nil {
		// Host shims may create static cells without field metadata.
		owner = cls
		for cur := cls; cur != nil; cur = cur.Super {
			if _, has := cur.lookupStaticCell(fid.Name); has {
				owner = cur
				break
			}
		}
	}
	if exc := v.EnsureInit(owner); exc != nil {
		return nil, exc
	}
	cell := owner.ensureStaticCell(fid.Name)
	if cell.Ref == nil && (strings.HasSuffix(owner.Descriptor, "/BuildConfig;") || owner.Descriptor == "LBuildConfig;") {
		if fid.Type == "Ljava/lang/String;" {
			*cell = RefVal(v.NewString(""))
		} else if strings.HasPrefix(fid.Type, "[") {
			*cell = RefVal(v.NewArray(fid.Type, 0))
		}
	}
	// A recursive read or write in <clinit> can use the cell, but must
	// not publish it to the fast path until initialization succeeds.
	if atomic.LoadInt32(&owner.InitState) == classInitialized {
		rf.staticCell = cell
	}
	return cell, nil
}

func (v *VM) lookupVirtualCached(dc *dexCache, rcvCls *Class, mid *dex.MethodID, rm *resolvedMethod, isIface bool) *Method {
	gen := atomic.LoadUint32(&v.overrideGen)
	if rm.icGen == gen {
		if rcvCls == rm.icCls0 {
			return rm.icMeth0
		}
		if rcvCls == rm.icCls1 {
			return rm.icMeth1
		}
	} else {
		rm.icGen = gen
		rm.icCls0, rm.icMeth0 = nil, nil
		rm.icCls1, rm.icMeth1 = nil, nil
	}
	target := v.LookupVirtual(rcvCls, mid.Name, mid.Descriptor)
	if target == nil && isIface {
		if rm.declClass == nil {
			rm.declClass = v.ResolveClassInScope(dc.classScope(), mid.Class)
		}
		if rm.declClass != nil {
			target = v.LookupVirtual(rm.declClass, mid.Name, mid.Descriptor)
		}
	}
	rm.icCls1, rm.icMeth1 = rm.icCls0, rm.icMeth0
	rm.icCls0, rm.icMeth0 = rcvCls, target
	return target
}
