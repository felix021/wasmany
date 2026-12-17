package vm

import (
	"sync/atomic"
	"unsafe"
)

const (
	chunkObjCount  = 364  // 364 * 48B  = 17,472 B
	chunkRefCount  = 728  // 728 * 8B   =  5,824 B
	chunkPrimCount = 1182 // 1182 * 8B  =  9,456 B (trailing noscan beyond typ.PtrBytes!)
	// Total = 32,752 B (+ 8B Go 1.24 mallocHeader = 32,760 B <= 32,768 B lock-free per-P mcache class 67, 0 mallocgcLarge!)
	regArenaSize = 16384
	fastRegCap   = 2048
)

type objChunk struct {
	objs  [chunkObjCount]Object
	refs  [chunkRefCount]*Object
	prims [chunkPrimCount]int64
}

type objAllocator struct {
	chunk   *objChunk
	objIdx  int
	refIdx  int
	primIdx int
	nextID  uint32
}

func (a *objAllocator) refillChunk(v *VM) {
	a.chunk = new(objChunk)
	a.objIdx = 0
	a.refIdx = 0
	a.primIdx = 0
	end := atomic.AddUint32(&v.nextObjID, chunkObjCount)
	a.nextID = end - chunkObjCount + 1
}

// allocObject is split into an inlineable fast bump path and allocObjectSlow so callers inline bump allocation!
func (a *objAllocator) allocObject(v *VM, cls *Class) *Object {
	np := int(atomic.LoadInt32(&cls.numPrims))
	nr := int(cls.numRefs)
	ch := a.chunk
	if ch != nil && np >= 0 && a.objIdx < chunkObjCount && a.primIdx+np <= chunkPrimCount && a.refIdx+nr <= chunkRefCount {
		idx := a.objIdx
		a.objIdx = idx + 1
		o := &ch.objs[idx]
		o.Class = cls
		o.ID = a.nextID
		a.nextID++
		oAddr := uintptr(unsafe.Pointer(o))
		if np > 0 {
			o.primDelta = uint32(uintptr(unsafe.Pointer(&ch.prims[a.primIdx])) - oAddr)
			o.fastPrimCap = uint16(np)
			a.primIdx += np
		}
		if nr > 0 {
			o.refDelta = uint32(uintptr(unsafe.Pointer(&ch.refs[a.refIdx])) - oAddr)
			o.refCap = uint16(nr)
			a.refIdx += nr
		}
		return o
	}
	return a.allocObjectSlow(v, cls)
}

func (a *objAllocator) allocObjectSlow(v *VM, cls *Class) *Object {
	np := int(atomic.LoadInt32(&cls.numPrims))
	if np < 0 || (np == 0 && cls.layout.Load() == nil) {
		st := cls.ensureLayout()
		np = st.numPrims
	}
	nr := int(cls.numRefs)

	if np <= 64 && nr <= 64 {
		if a.chunk == nil || a.objIdx >= chunkObjCount || a.primIdx+np > chunkPrimCount || a.refIdx+nr > chunkRefCount {
			a.refillChunk(v)
		}
		ch := a.chunk
		idx := a.objIdx
		a.objIdx++
		o := &ch.objs[idx]
		o.Class = cls
		o.ID = a.nextID
		a.nextID++
		oAddr := uintptr(unsafe.Pointer(o))
		if np > 0 {
			o.primDelta = uint32(uintptr(unsafe.Pointer(&ch.prims[a.primIdx])) - oAddr)
			o.fastPrimCap = uint16(np)
			a.primIdx += np
		}
		if nr > 0 {
			o.refDelta = uint32(uintptr(unsafe.Pointer(&ch.refs[a.refIdx])) - oAddr)
			o.refCap = uint16(nr)
			a.refIdx += nr
		}
		return o
	}

	o := a.allocRaw(v, cls)
	if np > 0 {
		buf := make([]int64, np)
		extPrimStore.Store(o.ID, buf)
	}
	if nr > 0 {
		rb := make([]*Object, nr)
		extRefStore.Store(o.ID, rb)
		o.refCap = uint16(nr)
	}
	return o
}

func (a *objAllocator) allocRaw(v *VM, cls *Class) *Object {
	if a.chunk == nil || a.objIdx >= chunkObjCount {
		a.refillChunk(v)
	}
	idx := a.objIdx
	a.objIdx++
	o := &a.chunk.objs[idx]
	o.Class = cls
	o.ID = a.nextID
	a.nextID++
	return o
}

type frameArena struct {
	regI   [fastRegCap + 256]int64
	regR   [fastRegCap + 256]*Object
	maxRef int
	regs   []Val
	top    int
	maxTop int
	alloc  objAllocator
}

func newFrameArena() *frameArena {
	return &frameArena{
		regs: make([]Val, regArenaSize),
	}
}

func (fa *frameArena) pushRegs(n, zeroPrefix int) ([]Val, int, bool) {
	saved := fa.top
	end := saved + n
	if end > len(fa.regs) {
		return make([]Val, n), saved, true
	}
	fa.top = end
	if end > fa.maxTop {
		fa.maxTop = end
	}
	sl := fa.regs[saved:end]
	if zeroPrefix > 0 {
		clear(sl[:zeroPrefix])
	}
	return sl, saved, false
}

func (fa *frameArena) popRegs(_ []Val, saved int, heapFallback bool) {
	if !heapFallback {
		fa.top = saved
	}
}

func (v *VM) acquireArena() *frameArena {
	if ptr := v.fastArena.Swap(nil); ptr != nil {
		return ptr
	}
	if anyArena := v.arenaPool.Get(); anyArena != nil {
		return anyArena.(*frameArena)
	}
	return newFrameArena()
}

func (v *VM) releaseArena(fa *frameArena) {
	if fa == nil {
		return
	}
	if fa.maxRef > 0 {
		clear(fa.regR[:fa.maxRef])
		fa.maxRef = 0
	}
	if fa.maxTop > 0 {
		clear(fa.regs[:fa.maxTop])
		fa.maxTop = 0
	}
	fa.top = 0
	if v.fastArena.CompareAndSwap(nil, fa) {
		return
	}
	v.arenaPool.Put(fa)
}
