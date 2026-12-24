package vm

import (
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/felix021/wasmany/pkg/android/dex"
)

const ptrBytes = unsafe.Sizeof((*Object)(nil))

const (
	slotEmpty uint8 = 0
	slotPrim  uint8 = 1
	slotRef   uint8 = 2
	slotBoth  uint8 = 3
)

func isRefTypeDesc(t string) bool {
	return len(t) > 0 && (t[0] == 'L' || t[0] == '[')
}

type Val struct {
	I   int64
	Ref *Object
}

func IntVal(v int32) Val  { return Val{I: int64(v)} }
func LongVal(v int64) Val { return Val{I: v} }
func BoolVal(b bool) Val {
	if b {
		return Val{I: 1}
	}
	return Val{I: 0}
}
func FloatVal(f float32) Val  { return Val{I: int64(int32(math.Float32bits(f)))} }
func DoubleVal(d float64) Val { return Val{I: int64(math.Float64bits(d))} }
func RefVal(o *Object) Val    { return Val{Ref: o} }
func NullVal() Val            { return Val{} }

func (v Val) Int() int32      { return int32(v.I) }
func (v Val) Long() int64     { return v.I }
func (v Val) Bool() bool      { return v.I != 0 }
func (v Val) Float() float32  { return math.Float32frombits(uint32(v.I)) }
func (v Val) Double() float64 { return math.Float64frombits(uint64(v.I)) }

type NativeFunc func(v *VM, self *Object, args []Val) (Val, *Object)

type Field struct {
	Class             *Class
	Name              string
	Type              string
	AccessFlags       uint32
	Slot              int32
	IsRef             bool
	StaticVal         any
	ParsedAnnotations []dex.Annotation
}

type Method struct {
	ID                uint32
	Class             *Class
	Name              string
	Descriptor        string
	Params            []string
	ParamWordOffsets  []uint8
	DefaultRet        Val
	ReturnType        string
	AccessFlags       uint32
	Code              *dex.CodeItem
	Dex               *dex.File
	Native            NativeFunc
	Annotations       []string
	ParsedAnnotations []dex.Annotation
	ParamAnnotations  [][]dex.Annotation

	canFastCall   bool
	threadTrace   bool
	callerForName bool
	execCount     uint32
	compiled    atomic.Pointer[compiledMethod]
	tier2       atomic.Pointer[compiledMethod]
	cachedVM    atomic.Pointer[VM]
	cachedDC    atomic.Pointer[dexCache]
}

func (m *Method) initFastMeta() {
	m.threadTrace = m.Native != nil && m.Name == "getStackTrace" && m.Class != nil && m.Class.Descriptor == "Ljava/lang/Thread;" && m.Descriptor == "()[Ljava/lang/StackTraceElement;"
	m.callerForName = m.Native != nil && m.Name == "forName" && m.Class != nil && m.Class.Descriptor == "Ljava/lang/Class;" && m.Descriptor == "(Ljava/lang/String;)Ljava/lang/Class;"
	if len(m.Params) > 0 && m.ParamWordOffsets == nil {
		offs := make([]uint8, len(m.Params))
		w := uint8(0)
		for i, pt := range m.Params {
			offs[i] = w
			if pt == "J" || pt == "D" {
				w += 2
			} else {
				w++
			}
		}
		m.ParamWordOffsets = offs
	}
	switch m.ReturnType {
	case "D":
		m.DefaultRet = DoubleVal(0)
	case "F":
		m.DefaultRet = FloatVal(0)
	default:
		m.DefaultRet = NullVal()
	}
	m.canFastCall = m.Native == nil && m.Code != nil &&
		(m.AccessFlags&(dex.AccSynchronized|0x20000)) == 0 &&
		(m.Dex == nil || len(m.Dex.LiveBacking) == 0)
}

func (m *Method) IsStatic() bool {
	return (m.AccessFlags & dex.AccStatic) != 0
}

func (m *Method) fastDexCache(v *VM) *dexCache {
	if m.Dex == nil {
		return nil
	}
	if m.cachedVM.Load() == v {
		if dc := m.cachedDC.Load(); dc != nil {
			return dc
		}
	}
	var dc *dexCache
	if m.Class != nil && m.Class.Scope != nil {
		dc = m.Class.Scope.getDexCache(m.Dex)
	} else {
		dc = v.getDexCache(m.Dex)
	}
	if m.cachedVM.Load() == nil && m.cachedVM.CompareAndSwap(nil, v) {
		m.cachedDC.Store(dc)
	}
	return dc
}

func fastTailHash(s string) uint32 {
	n := len(s)
	if n >= 2 {
		return (uint32(n) * 0x9e3779b1) ^ (uint32(s[0]) << 8) ^ (uint32(s[n-2]) << 16) ^ (uint32(s[n-1]) << 24)
	}
	if n == 1 {
		return uint32(s[0]) * 0x9e3779b1
	}
	return 0
}

func ptrHash32(p *byte) uint32 {
	return uint32((uint64(uintptr(unsafe.Pointer(p))) * 0x9e3779b97f4a7c15) >> 58)
}

type slotSpec struct {
	name     string
	kind     uint8
	primSlot int16
	refSlot  int16
}

// The interpreter encodes field slots as signed 16-bit indices.
const maxObjectFieldSlots = 1 << 15

func objectFieldSlot(index int) int16 {
	if index >= maxObjectFieldSlots {
		return -1
	}
	return int16(index)
}

type ptrCacheItem struct {
	ptr      *byte
	keyLen   int
	pin      string
	fastPrim uint16 // uint16(primSlot) when kind == slotPrim; 0xffff othertransfer_app!
	kind     uint8
	primSlot int16
	refSlot  int16
}

func newPtrCacheItem(p *byte, name string, kind uint8, primSlot, refSlot int16) *ptrCacheItem {
	fp := uint16(0xffff)
	if kind == slotPrim && primSlot >= 0 {
		fp = uint16(primSlot)
	}
	return &ptrCacheItem{
		ptr:      p,
		keyLen:   len(name),
		pin:      name,
		fastPrim: fp,
		kind:     kind,
		primSlot: primSlot,
		refSlot:  refSlot,
	}
}

type flatSlotEntry struct {
	fastPtr  atomic.Pointer[byte]
	key      string
	altPin   atomic.Pointer[string]
	kind     uint8
	primSlot int16
	refSlot  int16
}

type slotTable struct {
	flat     []flatSlotEntry
	byKey    map[string]slotSpec
	entries  []slotSpec
	dexPrims int
	dexRefs  int
	numPrims int
	numRefs  int
}

func buildSlotTable(byKey map[string]slotSpec, entries []slotSpec, dexPrims, dexRefs, numPrims, numRefs int) *slotTable {
	capSize := 8
	for capSize < len(byKey)*4 {
		capSize <<= 1
	}
	flat := make([]flatSlotEntry, capSize)
	mask := uint32(capSize - 1)
	for k, sp := range byKey {
		if len(k) == 0 {
			continue
		}
		for idx := fastTailHash(k) & mask; ; idx = (idx + 1) & mask {
			if flat[idx].kind == slotEmpty {
				flat[idx].key = k
				flat[idx].kind = sp.kind
				flat[idx].primSlot = sp.primSlot
				flat[idx].refSlot = sp.refSlot
				flat[idx].fastPtr.Store(unsafe.StringData(k))
				break
			}
		}
	}
	return &slotTable{
		flat:     flat,
		byKey:    byKey,
		entries:  entries,
		dexPrims: dexPrims,
		dexRefs:  dexRefs,
		numPrims: numPrims,
		numRefs:  numRefs,
	}
}

func (st *slotTable) lookupSlow(name string) *flatSlotEntry {
	n := len(name)
	if n == 0 {
		return nil
	}
	flat := st.flat
	mask := uint32(len(flat) - 1)
	p := unsafe.StringData(name)
	for idx := fastTailHash(name) & mask; ; idx = (idx + 1) & mask {
		e := &flat[idx]
		if e.kind == slotEmpty {
			return nil
		}
		if len(e.key) == n {
			if e.fastPtr.Load() == p {
				return e
			}
			if e.key == name {
				cp := name
				e.altPin.Store(&cp)
				e.fastPtr.Store(p)
				return e
			}
		}
	}
}

type Class struct {
	Descriptor        string
	AccessFlags       uint32
	SuperName         string
	Super             *Class
	supersPtr         atomic.Pointer[[]*Class]
	Interfaces        []string
	Annotations       []string
	ParsedAnnotations []dex.Annotation
	IsHost            bool
	IsStub            bool
	IsAnnotationProxy bool
	IsArray           bool
	IsPrimitive       bool
	ElemType          string
	InitState         int32
	initAttempt       atomic.Pointer[classInitAttempt]

	ptrCache [64]atomic.Pointer[ptrCacheItem]

	layout   atomic.Pointer[slotTable]
	layoutMu sync.Mutex

	staticMu    sync.RWMutex
	StaticCells map[string]*Val

	vtableMu  sync.RWMutex
	vtableGen uint32
	vtable    map[string]*Method

	ifaceCache sync.Map

	FieldDefs  map[string]*Field
	FieldOrder []*Field
	Methods    map[string]*Method
	MethodList []*Method
	ClassObj   *Object
	classObjAt atomic.Pointer[Object]

	Scope     *ClassScope
	loaderMu  sync.RWMutex
	loaderObj *Object
	loaderSet bool
}

func (c *Class) SetLoader(loader *Object) {
	if c == nil {
		return
	}
	c.loaderMu.Lock()
	c.loaderObj = loader
	c.loaderSet = true
	c.loaderMu.Unlock()
}

func (c *Class) HasLoader() bool {
	if c == nil {
		return false
	}
	c.loaderMu.RLock()
	ok := c.loaderSet
	c.loaderMu.RUnlock()
	return ok
}

func (c *Class) LoaderObject() *Object {
	if c == nil {
		return nil
	}
	c.loaderMu.RLock()
	o := c.loaderObj
	c.loaderMu.RUnlock()
	return o
}

func (c *Class) clearPtrCache() {
	for i := range c.ptrCache {
		c.ptrCache[i].Store(nil)
	}
}

func (c *Class) ensureLayout() *slotTable {
	if st := c.layout.Load(); st != nil {
		return st
	}
	var parentST *slotTable
	if c.Super != nil && c.Super != c {
		parentST = c.Super.ensureLayout()
	}
	c.layoutMu.Lock()
	defer c.layoutMu.Unlock()
	if st := c.layout.Load(); st != nil {
		return st
	}
	primIdx := 0
	refIdx := 0
	if parentST != nil {
		primIdx = parentST.dexPrims
		refIdx = parentST.dexRefs
	}
	ownCount := 0
	for _, f := range c.FieldOrder {
		if (f.AccessFlags & dex.AccStatic) == 0 {
			ownCount++
		}
	}
	byKey := make(map[string]slotSpec, (primIdx+refIdx+ownCount)*2+4)
	entries := make([]slotSpec, 0, primIdx+refIdx+ownCount)
	if parentST != nil {
		for _, pe := range parentST.entries {
			if (pe.kind == slotPrim && pe.primSlot >= 0 && int(pe.primSlot) < parentST.dexPrims) ||
				(pe.kind == slotRef && pe.refSlot >= 0 && int(pe.refSlot) < parentST.dexRefs) {
				entries = append(entries, pe)
			}
		}
		for k, sp := range parentST.byKey {
			if (sp.kind == slotPrim && sp.primSlot >= 0 && int(sp.primSlot) < parentST.dexPrims) ||
				(sp.kind == slotRef && sp.refSlot >= 0 && int(sp.refSlot) < parentST.dexRefs) {
				byKey[k] = sp
			}
		}
	}
	for _, f := range c.FieldOrder {
		if (f.AccessFlags & dex.AccStatic) != 0 {
			continue
		}
		canon := f.Name
		if !c.IsHost {
			canon = c.Descriptor + "." + f.Name
		}
		var sp slotSpec
		if f.Type == "" {
			sp = slotSpec{name: canon, kind: slotBoth, primSlot: objectFieldSlot(primIdx), refSlot: objectFieldSlot(refIdx)}
			f.Slot = int32(sp.primSlot)
			primIdx++
			refIdx++
		} else if isRefTypeDesc(f.Type) {
			f.IsRef = true
			sp = slotSpec{name: canon, kind: slotRef, primSlot: -1, refSlot: objectFieldSlot(refIdx)}
			f.Slot = int32(sp.refSlot)
			refIdx++
		} else {
			f.IsRef = false
			sp = slotSpec{name: canon, kind: slotPrim, primSlot: objectFieldSlot(primIdx), refSlot: -1}
			f.Slot = int32(sp.primSlot)
			primIdx++
		}
		entries = append(entries, sp)
		byKey[canon] = sp
		byKey[f.Name] = sp
	}
	st := buildSlotTable(byKey, entries, primIdx, refIdx, primIdx, refIdx)
	c.layout.Store(st)
	c.clearPtrCache()
	return st
}

func (c *Class) assignDynamicSlot(name string) *flatSlotEntry {
	c.ensureLayout()
	c.layoutMu.Lock()
	defer c.layoutMu.Unlock()
	st := c.layout.Load()
	if e := st.lookupSlow(name); e != nil {
		return e
	}
	sp := slotSpec{
		name:     name,
		kind:     slotBoth,
		primSlot: objectFieldSlot(st.numPrims),
		refSlot:  objectFieldSlot(st.numRefs),
	}
	newByKey := make(map[string]slotSpec, len(st.byKey)+2)
	for k, v := range st.byKey {
		newByKey[k] = v
	}
	newByKey[name] = sp
	newEntries := make([]slotSpec, len(st.entries)+1)
	copy(newEntries, st.entries)
	newEntries[len(st.entries)] = sp
	next := buildSlotTable(newByKey, newEntries, st.dexPrims, st.dexRefs, st.numPrims+1, st.numRefs+1)
	c.layout.Store(next)
	c.clearPtrCache()
	return next.lookupSlow(name)
}

func (c *Class) ensureStaticCell(fieldName string) *Val {
	c.staticMu.RLock()
	if c.StaticCells != nil {
		if cell := c.StaticCells[fieldName]; cell != nil {
			c.staticMu.RUnlock()
			return cell
		}
	}
	c.staticMu.RUnlock()

	c.staticMu.Lock()
	defer c.staticMu.Unlock()
	if c.StaticCells == nil {
		c.StaticCells = make(map[string]*Val, len(c.FieldOrder)+2)
	}
	if cell := c.StaticCells[fieldName]; cell != nil {
		return cell
	}
	cell := new(Val)
	c.StaticCells[fieldName] = cell
	return cell
}

func (c *Class) lookupStaticCell(fieldName string) (*Val, bool) {
	c.staticMu.RLock()
	var cell *Val
	if c.StaticCells != nil {
		cell = c.StaticCells[fieldName]
	}
	c.staticMu.RUnlock()
	return cell, cell != nil
}

// Overflow fields belong to the object. Its numeric ID is only unique
// inside a VM, and a global store would retain references after VM teardown.
type objectExtra struct {
	prim  []int64
	refs  []*Object
	utf16 []uint16
}

func (o *Object) overflow() *objectExtra {
	if o.extra == nil {
		o.extra = &objectExtra{}
	}
	return o.extra
}

// Object is a 48-byte (64-bit) / 32-byte (wasm32) compact Java heap object header.
// `fastPrimCap` equals `primCap` when inline `primDelta != 0` (0 when external), allowing
// `it.fastPrim < o.fastPrimCap` to verify kind, bounds, and inline storage in 1 comparison!
type Object struct {
	Class  *Class
	Data   any
	ID     uint32
	arrLen int32
	// Nonzero offsets point to field storage inside this object's allocation.
	primDelta   uint16
	refDelta    uint16
	fastPrimCap uint16
	refCap      uint16
	extra       *objectExtra
}

func (o *Object) primTotalCap() uint16 {
	if o.fastPrimCap != 0 {
		return o.fastPrimCap
	}
	if o.extra != nil {
		return uint16(len(o.extra.prim))
	}
	return 0
}

func (o *Object) primPtr(slot int16) *int64 {
	if o.primDelta != 0 {
		return (*int64)(unsafe.Add(unsafe.Pointer(o), uintptr(o.primDelta)+uintptr(uint16(slot))*8))
	}
	return o.extPrimPtr(slot)
}

func (o *Object) extPrimPtr(slot int16) *int64 {
	return &o.extra.prim[slot]
}

func (o *Object) primSlice() []int64 {
	if o.fastPrimCap > 0 && o.primDelta != 0 {
		p0 := (*int64)(unsafe.Add(unsafe.Pointer(o), uintptr(o.primDelta)))
		return unsafe.Slice(p0, int(o.fastPrimCap))
	}
	if o.extra != nil {
		return o.extra.prim
	}
	return nil
}

func (o *Object) refPtr(slot int16) **Object {
	if o.refDelta != 0 {
		return (**Object)(unsafe.Add(unsafe.Pointer(o), uintptr(o.refDelta)+uintptr(uint16(slot))*ptrBytes))
	}
	return o.extRefPtr(slot)
}

func (o *Object) extRefPtr(slot int16) **Object {
	return &o.extra.refs[slot]
}

func (o *Object) refSlice() []*Object {
	if o.refCap == 0 {
		return nil
	}
	if o.refDelta != 0 {
		r0 := (**Object)(unsafe.Add(unsafe.Pointer(o), uintptr(o.refDelta)))
		return unsafe.Slice(r0, int(o.refCap))
	}
	if o.extra != nil {
		return o.extra.refs
	}
	return nil
}

func (o *Object) Len() int {
	if o == nil || o.arrLen <= 0 {
		return 0
	}
	return int(o.arrLen)
}

func (o *Object) Bytes() []byte {
	if o == nil {
		return nil
	}
	b, _ := o.Data.([]byte)
	return b
}

func (o *Object) Ints() []int64 {
	if o == nil {
		return nil
	}
	s, _ := o.Data.([]int64)
	return s
}

func (o *Object) Refs() []*Object {
	if o == nil {
		return nil
	}
	s, _ := o.Data.([]*Object)
	return s
}

func (o *Object) SetUTF16(u []uint16) {
	if o == nil || len(u) == 0 {
		return
	}
	o.arrLen = -1
	o.overflow().utf16 = u
}

func (o *Object) GetUTF16() []uint16 {
	if o == nil || o.arrLen >= 0 {
		return nil
	}
	if o.extra != nil {
		return o.extra.utf16
	}
	return nil
}

func (o *Object) GetField(name string) Val {
	if o != nil && o.Class != nil {
		p := unsafe.StringData(name)
		it := o.Class.ptrCache[(uint64(uintptr(unsafe.Pointer(p)))*0x9e3779b97f4a7c15)>>58].Load()
		if it != nil && it.ptr == p && it.keyLen == len(name) && it.fastPrim < o.fastPrimCap {
			return Val{I: *(*int64)(unsafe.Add(unsafe.Pointer(o), uintptr(o.primDelta)+uintptr(it.fastPrim)*8))}
		}
	}
	return o.getFieldOther(name)
}

func (o *Object) getFieldOther(name string) Val {
	if o == nil || o.Class == nil {
		return Val{}
	}
	p := unsafe.StringData(name)
	cIdx := ptrHash32(p)
	if it := o.Class.ptrCache[cIdx].Load(); it != nil && it.ptr == p && it.keyLen == len(name) {
		return o.readCacheItem(it)
	}
	st := o.Class.layout.Load()
	if st == nil {
		return Val{}
	}
	e := st.lookupSlow(name)
	if e == nil {
		return Val{}
	}
	it := newPtrCacheItem(p, name, e.kind, e.primSlot, e.refSlot)
	o.Class.ptrCache[cIdx].Store(it)
	return o.readCacheItem(it)
}

func (o *Object) readCacheItem(it *ptrCacheItem) Val {
	pCap := o.primTotalCap()
	switch it.kind {
	case slotPrim:
		if uint16(it.primSlot) < pCap {
			return Val{I: *o.primPtr(it.primSlot)}
		}
	case slotRef:
		if uint16(it.refSlot) < o.refCap {
			return Val{Ref: *o.refPtr(it.refSlot)}
		}
	case slotBoth:
		var out Val
		if uint16(it.primSlot) < pCap {
			out.I = *o.primPtr(it.primSlot)
		}
		if uint16(it.refSlot) < o.refCap {
			out.Ref = *o.refPtr(it.refSlot)
		}
		return out
	}
	return Val{}
}

func (o *Object) readSpec(sp slotSpec) Val {
	pCap := o.primTotalCap()
	switch sp.kind {
	case slotPrim:
		if uint16(sp.primSlot) < pCap {
			return Val{I: *o.primPtr(sp.primSlot)}
		}
	case slotRef:
		if uint16(sp.refSlot) < o.refCap {
			return Val{Ref: *o.refPtr(sp.refSlot)}
		}
	case slotBoth:
		var out Val
		if uint16(sp.primSlot) < pCap {
			out.I = *o.primPtr(sp.primSlot)
		}
		if uint16(sp.refSlot) < o.refCap {
			out.Ref = *o.refPtr(sp.refSlot)
		}
		return out
	}
	return Val{}
}

func (o *Object) SetField(name string, v Val) {
	if o != nil && o.Class != nil {
		p := unsafe.StringData(name)
		it := o.Class.ptrCache[(uint64(uintptr(unsafe.Pointer(p)))*0x9e3779b97f4a7c15)>>58].Load()
		if it != nil && it.ptr == p && it.keyLen == len(name) && it.fastPrim < o.fastPrimCap {
			*(*int64)(unsafe.Add(unsafe.Pointer(o), uintptr(o.primDelta)+uintptr(it.fastPrim)*8)) = v.I
			return
		}
	}
	o.setFieldOther(name, v)
}

func (o *Object) setFieldOther(name string, v Val) {
	if o == nil || o.Class == nil {
		return
	}
	p := unsafe.StringData(name)
	cIdx := ptrHash32(p)
	if it := o.Class.ptrCache[cIdx].Load(); it != nil && it.ptr == p && it.keyLen == len(name) {
		switch it.kind {
		case slotPrim:
			o.growAndSetPrim(it.primSlot, v.I)
			return
		case slotRef:
			if uint16(it.refSlot) < o.refCap && o.refDelta != 0 {
				*(**Object)(unsafe.Add(unsafe.Pointer(o), uintptr(o.refDelta)+uintptr(uint16(it.refSlot))*ptrBytes)) = v.Ref
				return
			}
			o.growAndSetRef(it.refSlot, v.Ref)
			return
		case slotBoth:
			o.growAndSetPrim(it.primSlot, v.I)
			o.growAndSetRef(it.refSlot, v.Ref)
			return
		}
	}
	st := o.Class.layout.Load()
	var e *flatSlotEntry
	if st != nil {
		e = st.lookupSlow(name)
	}
	if e == nil {
		e = o.Class.assignDynamicSlot(name)
	}
	it := newPtrCacheItem(p, name, e.kind, e.primSlot, e.refSlot)
	o.Class.ptrCache[cIdx].Store(it)
	switch e.kind {
	case slotPrim:
		o.growAndSetPrim(e.primSlot, v.I)
	case slotRef:
		o.growAndSetRef(e.refSlot, v.Ref)
	case slotBoth:
		o.growAndSetPrim(e.primSlot, v.I)
		o.growAndSetRef(e.refSlot, v.Ref)
	}
}

func (o *Object) growAndSetPrim(slot int16, val int64) {
	if slot < 0 {
		return
	}
	pCap := o.primTotalCap()
	if uint16(slot) >= pCap {
		n := int(slot) + 1
		if layout := o.Class.layout.Load(); layout != nil {
			n = max(n, min(layout.numPrims, maxObjectFieldSlots))
		}
		buf := make([]int64, n)
		if old := o.primSlice(); len(old) > 0 {
			copy(buf, old)
		}
		o.overflow().prim = buf
		o.primDelta = 0
		o.fastPrimCap = 0
		buf[slot] = val
		return
	}
	*o.primPtr(slot) = val
}

func (o *Object) growAndSetRef(slot int16, ref *Object) {
	if slot < 0 {
		return
	}
	if uint16(slot) >= o.refCap {
		n := int(slot) + 1
		if layout := o.Class.layout.Load(); layout != nil {
			n = max(n, min(layout.numRefs, maxObjectFieldSlots))
		}
		buf := make([]*Object, n)
		if old := o.refSlice(); len(old) > 0 {
			copy(buf, old)
			if o.refDelta != 0 {
				clear(old)
			}
		}
		o.overflow().refs = buf
		o.refDelta = 0
		o.refCap = uint16(n)
		buf[slot] = ref
		return
	}
	*o.refPtr(slot) = ref
}

func (o *Object) CopyFieldsFrom(src *Object) {
	if o == nil || src == nil {
		return
	}
	srcPCap := src.primTotalCap()
	if srcPCap == 0 && src.refCap == 0 {
		return
	}
	if o.Class == src.Class {
		if srcPCap > 0 {
			srcSl := src.primSlice()
			if o.primTotalCap() < srcPCap {
				buf := make([]int64, srcPCap)
				copy(buf, srcSl)
				o.overflow().prim = buf
				o.primDelta = 0
				o.fastPrimCap = 0
			} else {
				copy(o.primSlice(), srcSl)
			}
		}
		if src.refCap > 0 {
			srcRefs := src.refSlice()
			if o.refCap < src.refCap {
				buf := make([]*Object, src.refCap)
				copy(buf, srcRefs)
				if o.refDelta != 0 {
					clear(o.refSlice())
				}
				o.overflow().refs = buf
				o.refDelta = 0
				o.refCap = src.refCap
			} else {
				copy(o.refSlice(), srcRefs)
			}
		}
		return
	}
	if src.Class == nil {
		return
	}
	st := src.Class.layout.Load()
	if st == nil {
		return
	}
	for _, sp := range st.entries {
		val := src.readSpec(sp)
		if !isZeroVal(val) {
			o.SetField(sp.name, val)
		}
	}
}

func (o *Object) String() string {
	if o == nil {
		return "null"
	}
	if s, ok := o.Data.(string); ok && o.Class != nil && o.Class.Descriptor == "Ljava/lang/String;" {
		return s
	}
	if o.Class != nil {
		return fmt.Sprintf("%s@%x", DescriptorToClassName(o.Class.Descriptor), o.ID)
	}
	return fmt.Sprintf("Object@%x", o.ID)
}

func DescriptorToClassName(desc string) string {
	if len(desc) >= 2 && desc[0] == 'L' && desc[len(desc)-1] == ';' {
		out := make([]byte, len(desc)-2)
		for i := 1; i < len(desc)-1; i++ {
			if desc[i] == '/' {
				out[i-1] = '.'
			} else {
				out[i-1] = desc[i]
			}
		}
		return string(out)
	}
	switch desc {
	case "Z":
		return "boolean"
	case "B":
		return "byte"
	case "S":
		return "short"
	case "C":
		return "char"
	case "I":
		return "int"
	case "J":
		return "long"
	case "F":
		return "float"
	case "D":
		return "double"
	case "V":
		return "void"
	}
	out := make([]byte, len(desc))
	for i := 0; i < len(desc); i++ {
		if desc[i] == '/' {
			out[i] = '.'
		} else {
			out[i] = desc[i]
		}
	}
	return string(out)
}

func ClassNameToDescriptor(name string) string {
	switch name {
	case "boolean":
		return "Z"
	case "byte":
		return "B"
	case "short":
		return "S"
	case "char":
		return "C"
	case "int":
		return "I"
	case "long":
		return "J"
	case "float":
		return "F"
	case "double":
		return "D"
	case "void":
		return "V"
	}
	if len(name) > 0 && name[0] == '[' {
		out := make([]byte, len(name))
		for i := 0; i < len(name); i++ {
			if name[i] == '.' {
				out[i] = '/'
			} else {
				out[i] = name[i]
			}
		}
		return string(out)
	}
	if len(name) >= 2 && name[0] == 'L' && name[len(name)-1] == ';' {
		return name
	}
	out := make([]byte, len(name)+2)
	out[0] = 'L'
	for i := 0; i < len(name); i++ {
		if name[i] == '.' {
			out[i+1] = '/'
		} else {
			out[i+1] = name[i]
		}
	}
	out[len(out)-1] = ';'
	return string(out)
}

func ParseMethodParams(desc string) ([]string, string) {
	if len(desc) < 2 || desc[0] != '(' {
		return nil, "V"
	}
	var params []string
	i := 1
	for i < len(desc) && desc[i] != ')' {
		start := i
		for i < len(desc) && desc[i] == '[' {
			i++
		}
		if i < len(desc) && desc[i] == 'L' {
			for i < len(desc) && desc[i] != ';' {
				i++
			}
			if i < len(desc) {
				i++
			}
		} else if i < len(desc) {
			i++
		}
		params = append(params, desc[start:i])
	}
	ret := "V"
	if i+1 < len(desc) {
		ret = desc[i+1:]
	}
	return params, ret
}

func (c *Class) SupersSlice() []*Class {
	if c == nil {
		return nil
	}
	if p := c.supersPtr.Load(); p != nil {
		return *p
	}
	return nil
}

func (c *Class) setSupers(s []*Class) {
	if c == nil {
		return
	}
	if len(s) == 0 {
		c.supersPtr.Store(nil)
		return
	}
	cp := s
	c.supersPtr.Store(&cp)
}
