package vm

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/cpu/dalvikcpp"
)

type PendingTask struct {
	DelayMs int64
	DueAt   time.Time
	Fn      func()
}

type clsCacheItem struct {
	ptr    *byte
	keyLen int
	pin    string
	cls    *Class
}

type classFlatEntry struct {
	fastPtr atomic.Pointer[byte]
	key     string
	altPin  atomic.Pointer[string]
	cls     *Class
}

type classSnapshot struct {
	flat []classFlatEntry
	m    map[string]*Class
}

func buildClassSnapshot(classes map[string]*Class) *classSnapshot {
	cp := make(map[string]*Class, len(classes)+16)
	for k, c := range classes {
		cp[k] = c
	}
	capSize := 64
	for capSize < len(cp)*4 {
		capSize <<= 1
	}
	flat := make([]classFlatEntry, capSize)
	mask := uint32(capSize - 1)
	for k, c := range cp {
		if len(k) == 0 {
			continue
		}
		for idx := fastTailHash(k) & mask; ; idx = (idx + 1) & mask {
			if flat[idx].cls == nil {
				flat[idx].key = k
				flat[idx].cls = c
				flat[idx].fastPtr.Store(unsafe.StringData(k))
				break
			}
		}
	}
	return &classSnapshot{flat: flat, m: cp}
}

func (s *classSnapshot) lookup(desc string) *Class {
	n := len(desc)
	if n >= 2 {
		flat := s.flat
		mask := uint32(len(flat) - 1)
		h := (uint32(n) * 0x9e3779b1) ^ (uint32(desc[0]) << 8) ^ (uint32(desc[n-2]) << 16) ^ (uint32(desc[n-1]) << 24)
		p := unsafe.StringData(desc)
		e := &flat[h&mask]
		if e.fastPtr.Load() == p && len(e.key) == n {
			return e.cls
		}
		if e.cls == nil {
			return nil
		}
		return s.lookupSlow(desc, h, mask, p)
	}
	return s.m[desc]
}

func (s *classSnapshot) lookupEntry(desc string) *classFlatEntry {
	n := len(desc)
	if n == 0 {
		return nil
	}
	flat := s.flat
	mask := uint32(len(flat) - 1)
	h := fastTailHash(desc)
	p := unsafe.StringData(desc)
	for idx := h & mask; ; idx = (idx + 1) & mask {
		e := &flat[idx]
		if e.cls == nil {
			return nil
		}
		if len(e.key) == n {
			if e.fastPtr.Load() == p {
				return e
			}
			if e.key == desc {
				cp := desc
				e.altPin.Store(&cp)
				e.fastPtr.Store(p)
				return e
			}
		}
	}
}

func (s *classSnapshot) lookupSlow(desc string, h, mask uint32, p *byte) *Class {
	n := len(desc)
	flat := s.flat
	for idx := h & mask; ; idx = (idx + 1) & mask {
		e := &flat[idx]
		if e.cls == nil {
			return nil
		}
		if len(e.key) == n {
			if e.fastPtr.Load() == p || unsafe.StringData(e.key) == p {
				return e.cls
			}
			if e.key == desc {
				cp := desc
				e.altPin.Store(&cp)
				e.fastPtr.Store(p)
				return e.cls
			}
		}
	}
}

type VM struct {
	mu            sync.RWMutex
	Classes       map[string]*Class
	classSnap     atomic.Pointer[classSnapshot]
	clsPtrCache   [64]atomic.Pointer[clsCacheItem]
	multiThreaded atomic.Bool
	DexFiles      []*dex.File
	nextObjID     uint32
	overrideGen   uint32

	// Pre-resolved core bootstrap classes for zero-lookup allocation
	objClass     *Class
	clsClass     *Class
	strClass     *Class
	byteArrClass *Class

	// Inlined spin-free TryLock primary slab allocator + fallback sync.Pool (zero atomicwb!)
	allocLock atomic.Uint32
	mainAlloc objAllocator
	allocPool sync.Pool
	fastArena atomic.Pointer[frameArena]
	arenaPool sync.Pool

	// Per-DEX resolved literal/type/field/method caches
	dexCacheMu sync.RWMutex
	dexCaches  map[*dex.File]*dexCache

	Steps           uint64
	CppSteps        uint64
	MaxSteps        uint64
	DisableCpp      bool
	ForceCpp        bool
	TraceMethods    bool
	TraceFilter     string
	TraceExceptions bool
	Profile         map[string]uint64

	nextMethodID  uint32
	dalvikCtx     *dalvikcpp.ExecContext
	dalvikCtxBusy bool

	// Native method overrides (classDesc -> methodKey -> NativeFunc)
	Overrides map[string]map[string]NativeFunc

	// Cooperative queues for Handler/Looper/Thread execution
	qMu        sync.Mutex
	MainQueue  []PendingTask
	BgQueue    []PendingTask
	drainDepth int

	// Reentrant VM GIL & real Java monitor/thread synchronization
	gilMu          sync.Mutex
	gilOwner       int64
	gilDepth       int32
	gilWaiters     int32
	runnableBg     int32
	activeBg       int32
	bgGids         sync.Map
	OnYieldSave    func() any
	OnYieldRestore func(any)
	Done           chan struct{}
	doneOnce       sync.Once
	monMu          sync.Mutex
	monitors       map[uint64]*objMonitor

	NativeFallback func(m *Method, self *Object, args []Val) (Val, *Object)
	OnMainTask     func(fn func())

	LogFunc       func(msg string)
	MissingLogged map[string]bool
	missMu        sync.Mutex
}

func New() *VM {
	v := &VM{
		Classes:       make(map[string]*Class, 256),
		Overrides:     make(map[string]map[string]NativeFunc, 64),
		MissingLogged: make(map[string]bool),
		MaxSteps:      200_000_000,
		Done:          make(chan struct{}),
		monitors:      make(map[uint64]*objMonitor),
		dexCaches:     make(map[*dex.File]*dexCache, 4),
		overrideGen:   1,
	}
	v.arenaPool.New = func() any { return newFrameArena() }
	v.allocPool.New = func() any { return &objAllocator{} }

	for _, p := range []string{"Z", "B", "S", "C", "I", "J", "F", "D", "V"} {
		pc := &Class{
			Descriptor:  p,
			IsHost:      true,
			IsPrimitive: true,
			InitState:   2,
			numPrims:    -1,
			FieldDefs:   make(map[string]*Field),
			Methods:     make(map[string]*Method),
		}
		pc.Supers = []*Class{pc}
		pc.ensureLayout()
		v.Classes[p] = pc
	}
	v.objClass = v.RegisterHostClass("Ljava/lang/Object;", "")
	v.clsClass = v.RegisterHostClass("Ljava/lang/Class;", "Ljava/lang/Object;")
	v.strClass = v.RegisterHostClass("Ljava/lang/String;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/lang/Throwable;", "Ljava/lang/Object;")
	v.publishClassSnapshotLocked()
	v.byteArrClass = v.ResolveClass("[B")
	return v
}

func (v *VM) publishClassSnapshotLocked() {
	v.classSnap.Store(buildClassSnapshot(v.Classes))
	for i := range v.clsPtrCache {
		v.clsPtrCache[i].Store(nil)
	}
}

func (v *VM) Log(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if v.LogFunc != nil {
		v.LogFunc(msg)
	} else {
		fmt.Println(msg)
	}
}

func (v *VM) NextID() uint32 {
	return atomic.AddUint32(&v.nextObjID, 1)
}

func (v *VM) LoadDex(f *dex.File) {
	v.mu.Lock()
	v.DexFiles = append(v.DexFiles, f)
	loaded := make([]*Class, 0, len(f.Classes))
	upgraded := make(map[*Class]bool)
	for _, cd := range f.Classes {
		cls := &Class{
			Descriptor:        cd.Descriptor,
			AccessFlags:       cd.AccessFlags,
			SuperName:         cd.SuperClass,
			Interfaces:        cd.Interfaces,
			Annotations:       cd.Annotations,
			ParsedAnnotations: cd.ParsedAnnotations,
			numPrims:          -1,
			FieldDefs:         make(map[string]*Field, len(cd.StaticFields)+len(cd.InstanceFields)),
			Methods:           make(map[string]*Method, len(cd.DirectMethods)+len(cd.VirtualMethods)),
		}
		for _, sf := range cd.StaticFields {
			fld := &Field{
				Class:             cls,
				Name:              sf.ID.Name,
				Type:              sf.ID.Type,
				AccessFlags:       sf.AccessFlags,
				StaticVal:         sf.StaticVal,
				ParsedAnnotations: sf.ParsedAnnotations,
			}
			cls.FieldDefs[sf.ID.Name] = fld
			cls.FieldOrder = append(cls.FieldOrder, fld)
		}
		for _, inf := range cd.InstanceFields {
			fld := &Field{
				Class:             cls,
				Name:              inf.ID.Name,
				Type:              inf.ID.Type,
				AccessFlags:       inf.AccessFlags,
				ParsedAnnotations: inf.ParsedAnnotations,
			}
			cls.FieldDefs[inf.ID.Name] = fld
			cls.FieldOrder = append(cls.FieldOrder, fld)
		}
		addMethods := func(list []dex.EncodedMethod) {
			for _, em := range list {
				key := em.ID.Name + em.ID.Descriptor
				m := &Method{
					Class:             cls,
					Name:              em.ID.Name,
					Descriptor:        em.ID.Descriptor,
					Params:            em.ID.Proto.Params,
					ReturnType:        em.ID.Proto.ReturnType,
					AccessFlags:       em.AccessFlags,
					Code:              em.Code,
					Dex:               em.Dex,
					Annotations:       em.Annotations,
					ParsedAnnotations: em.ParsedAnnotations,
					ParamAnnotations:  em.ParamAnnotations,
				}
				m.initFastMeta()
				cls.Methods[key] = m
				cls.MethodList = append(cls.MethodList, m)
			}
		}
		addMethods(cd.DirectMethods)
		addMethods(cd.VirtualMethods)
		if existing, ok := v.Classes[cd.Descriptor]; ok {
			if existing.IsHost && !existing.IsStub {
				continue
			}
			if existing.IsStub {
				// Upgrade an auto-stubbed placeholder created before this DEX was loaded
				existing.AccessFlags = cls.AccessFlags
				existing.SuperName = cls.SuperName
				existing.Super = nil
				existing.Supers = nil
				existing.Interfaces = cls.Interfaces
				existing.Annotations = cls.Annotations
				existing.ParsedAnnotations = cls.ParsedAnnotations
				existing.IsHost = false
				existing.IsStub = false
				existing.InitState = 0
				existing.numPrims = -1
				existing.numRefs = 0
				existing.FieldDefs = cls.FieldDefs
				existing.FieldOrder = cls.FieldOrder
				existing.Methods = cls.Methods
				existing.MethodList = cls.MethodList
				existing.layout.Store(nil)
				existing.clearPtrCache()
				for _, m := range existing.MethodList {
					m.Class = existing
				}
				upgraded[existing] = true
				cls = existing
				loaded = append(loaded, cls)
				continue
			}
		}
		v.Classes[cd.Descriptor] = cls
		loaded = append(loaded, cls)
	}
	v.publishClassSnapshotLocked()
	atomic.AddUint32(&v.overrideGen, 1)
	v.mu.Unlock()

	// If placeholders were upgraded in-place, invalidate any class whose Supers chain included them.
	if len(upgraded) > 0 {
		v.mu.RLock()
		all := make([]*Class, 0, len(v.Classes))
		for _, c := range v.Classes {
			all = append(all, c)
		}
		v.mu.RUnlock()
		for _, c := range all {
			if c.IsHost || len(c.Supers) == 0 {
				continue
			}
			stale := false
			for _, sup := range c.Supers {
				if upgraded[sup] {
					stale = true
					break
				}
			}
			if stale {
				c.Super = nil
				c.Supers = nil
				c.layout.Store(nil)
				c.clearPtrCache()
				loaded = append(loaded, c)
			}
		}
	}

	for _, cls := range loaded {
		// Avoid auto-stubbing superclasses that may be defined in a later DEX file;
		// defer linking/layout until ResolveClass when the full classpath is loaded.
		if cls.IsHost {
			v.linkSuper(cls)
			cls.ensureLayout()
			continue
		}
		if cls.SuperName != "" && cls.SuperName != cls.Descriptor && cls.SuperName != "Ljava/lang/Object;" {
			v.mu.RLock()
			_, superLoaded := v.Classes[cls.SuperName]
			v.mu.RUnlock()
			if !superLoaded {
				continue
			}
		}
		v.linkSuper(cls)
		cls.ensureLayout()
	}
}

func (v *VM) RegisterHostInterface(desc string, superIfaces ...string) *Class {
	c := v.RegisterHostClass(desc, "Ljava/lang/Object;", superIfaces...)
	c.AccessFlags |= 0x0601 // ACC_PUBLIC | ACC_INTERFACE | ACC_ABSTRACT
	return c
}

func (v *VM) RegisterHostClass(desc, superDesc string, ifaces ...string) *Class {
	v.mu.Lock()
	if c, ok := v.Classes[desc]; ok {
		if superDesc == "" || superDesc == "Ljava/lang/Object;" {
			if eff := androidFrameworkSuper(desc); eff != "" && eff != desc {
				superDesc = eff
			}
		}
		if superDesc != "" && (c.SuperName == "" || (c.SuperName == "Ljava/lang/Object;" && superDesc != "Ljava/lang/Object;")) {
			c.SuperName = superDesc
			c.Super = nil
			c.Supers = nil
		}
		if len(ifaces) > 0 {
			c.Interfaces = append(c.Interfaces, ifaces...)
		}
		c.IsHost = true
		v.publishClassSnapshotLocked()
		v.mu.Unlock()
		return c
	}
	effSuper := superDesc
	if effSuper == "" || effSuper == "Ljava/lang/Object;" {
		if eff := androidFrameworkSuper(desc); eff != "" && eff != desc {
			effSuper = eff
		}
	}
	c := &Class{
		Descriptor: desc,
		SuperName:  effSuper,
		Interfaces: ifaces,
		IsHost:     true,
		InitState:  2,
		numPrims:   -1,
		FieldDefs:  make(map[string]*Field),
		Methods:    make(map[string]*Method),
	}
	v.Classes[desc] = c
	v.publishClassSnapshotLocked()
	v.mu.Unlock()
	return c
}

func (v *VM) RegisterNative(classDesc, name, methodDesc string, fn NativeFunc) {
	v.mu.Lock()
	cls, ok := v.Classes[classDesc]
	addedClass := false
	if !ok {
		cls = &Class{
			Descriptor: classDesc,
			SuperName:  "Ljava/lang/Object;",
			IsHost:     true,
			InitState:  2,
			numPrims:   -1,
			FieldDefs:  make(map[string]*Field),
			Methods:    make(map[string]*Method),
		}
		v.Classes[classDesc] = cls
		addedClass = true
	}
	key := name + methodDesc
	params, ret := ParseMethodParams(methodDesc)
	m := &Method{
		Class:      cls,
		Name:       name,
		Descriptor: methodDesc,
		Params:     params,
		ReturnType: ret,
		Native:     fn,
	}
	m.initFastMeta()
	cls.Methods[key] = m
	cls.MethodList = append(cls.MethodList, m)
	if v.Overrides[classDesc] == nil {
		v.Overrides[classDesc] = make(map[string]NativeFunc)
	}
	v.Overrides[classDesc][key] = fn
	if addedClass {
		v.publishClassSnapshotLocked()
	}
	atomic.AddUint32(&v.overrideGen, 1)
	v.mu.Unlock()
}

func (v *VM) RegisterOverride(classDesc, name, methodDesc string, fn NativeFunc) {
	v.mu.Lock()
	key := name + methodDesc
	if v.Overrides[classDesc] == nil {
		v.Overrides[classDesc] = make(map[string]NativeFunc)
	}
	v.Overrides[classDesc][key] = fn
	atomic.AddUint32(&v.overrideGen, 1)
	v.mu.Unlock()
}

func (v *VM) RegisterStaticField(classDesc, fieldName, fieldType string, val Val) {
	cls := v.ResolveClass(classDesc)
	v.mu.Lock()
	if _, ok := cls.FieldDefs[fieldName]; !ok {
		f := &Field{Class: cls, Name: fieldName, Type: fieldType, AccessFlags: dex.AccPublic | dex.AccStatic}
		cls.FieldDefs[fieldName] = f
		cls.FieldOrder = append(cls.FieldOrder, f)
	}
	v.mu.Unlock()
	cell := cls.ensureStaticCell(fieldName)
	*cell = val
}

func (v *VM) HasClass(desc string) bool {
	if len(desc) == 1 || (len(desc) > 0 && desc[0] == '[') {
		return true
	}
	if snap := v.classSnap.Load(); snap != nil {
		if snap.lookup(desc) != nil {
			return true
		}
	}
	v.mu.RLock()
	_, ok := v.Classes[desc]
	v.mu.RUnlock()
	return ok
}

func (v *VM) ResolveClass(desc string) *Class {
	p := unsafe.StringData(desc)
	cIdx := ptrHash32(p)
	if it := v.clsPtrCache[cIdx].Load(); it != nil && it.ptr == p && it.keyLen == len(desc) {
		return it.cls
	}
	if snap := v.classSnap.Load(); snap != nil {
		if e := snap.lookupEntry(desc); e != nil {
			if len(e.cls.Supers) == 0 {
				v.linkSuper(e.cls)
			}
			if e.cls.InitState == 2 {
				if e.cls.numPrims < 0 {
					e.cls.ensureLayout()
				}
				v.clsPtrCache[cIdx].Store(&clsCacheItem{
					ptr:    p,
					keyLen: len(desc),
					pin:    desc,
					cls:    e.cls,
				})
			}
			return e.cls
		}
	}
	return v.resolveClassSlow(desc)
}

func (v *VM) resolveClassSlow(desc string) *Class {
	v.mu.RLock()
	c, ok := v.Classes[desc]
	v.mu.RUnlock()
	if ok {
		v.linkSuper(c)
		return c
	}
	v.mu.Lock()
	if c, ok = v.Classes[desc]; ok {
		v.mu.Unlock()
		v.linkSuper(c)
		return c
	}
	if strings.HasPrefix(desc, "[") {
		c = &Class{
			Descriptor: desc,
			SuperName:  "Ljava/lang/Object;",
			IsHost:     true,
			IsStub:     true,
			IsArray:    true,
			ElemType:   desc[1:],
			InitState:  2,
			numPrims:   -1,
			FieldDefs:  make(map[string]*Field),
			Methods:    make(map[string]*Method),
		}
	} else {
		superName := "Ljava/lang/Object;"
		if desc == "Ljava/lang/Exception;" || desc == "Ljava/lang/Error;" {
			superName = "Ljava/lang/Throwable;"
		} else if desc == "Ljava/lang/RuntimeException;" {
			superName = "Ljava/lang/Exception;"
		} else if strings.HasSuffix(desc, "Exception;") {
			superName = "Ljava/lang/RuntimeException;"
		} else if strings.HasSuffix(desc, "Error;") {
			superName = "Ljava/lang/Error;"
		} else if eff := androidFrameworkSuper(desc); eff != "" && eff != desc {
			superName = eff
		}
		c = &Class{
			Descriptor: desc,
			SuperName:  superName,
			IsHost:     true,
			IsStub:     true,
			InitState:  2,
			numPrims:   -1,
			FieldDefs:  make(map[string]*Field),
			Methods:    make(map[string]*Method),
		}
	}
	v.Classes[desc] = c
	// Do NOT rebuild the whole class snapshot here: auto-stubbed framework/optional
	// classes can be created in large numbers at runtime, and each rebuild copies
	// the entire 50k+ class table (~12 MB), causing massive GC pressure/OOM.
	// ResolveClass/HasClass fall back to v.Classes for classes not in the snapshot.
	v.mu.Unlock()
	v.linkSuper(c)
	c.ensureLayout()
	return c
}

func (v *VM) linkSuper(c *Class) {
	if c == nil || len(c.Supers) > 0 {
		return
	}
	if c.SuperName == "" || c.SuperName == c.Descriptor || c.Descriptor == "Ljava/lang/Object;" {
		c.Supers = []*Class{c}
		return
	}
	if c.Super == nil {
		sup := v.ResolveClass(c.SuperName)
		if sup != c {
			c.Super = sup
		}
	}
	if c.Super != nil && c.Super != c {
		v.linkSuper(c.Super)
		for _, anc := range c.Super.Supers {
			if anc == c {
				c.Super = nil
				c.Supers = []*Class{c}
				return
			}
		}
		chain := make([]*Class, len(c.Super.Supers)+1)
		copy(chain, c.Super.Supers)
		chain[len(c.Super.Supers)] = c
		c.Supers = chain
	} else {
		c.Supers = []*Class{c}
	}
}

func (v *VM) EnsureInit(c *Class) *Object {
	if c == nil || atomic.LoadInt32(&c.InitState) >= 1 {
		return nil
	}
	v.linkSuper(c)
	c.ensureLayout()
	if !atomic.CompareAndSwapInt32(&c.InitState, 0, 1) {
		return nil
	}
	if c.Super != nil {
		if exc := v.EnsureInit(c.Super); exc != nil {
			atomic.StoreInt32(&c.InitState, 2)
			return exc
		}
	}
	for _, f := range c.FieldOrder {
		if (f.AccessFlags & dex.AccStatic) != 0 {
			cell := c.ensureStaticCell(f.Name)
			if f.StaticVal != nil {
				var initVal Val
				hasVal := true
				switch sv := f.StaticVal.(type) {
				case int64:
					initVal = Val{I: sv}
				case float64:
					if f.Type == "F" {
						initVal = FloatVal(float32(sv))
					} else {
						initVal = DoubleVal(sv)
					}
				case string:
					initVal = RefVal(v.NewString(sv))
				case dex.TypeRef:
					initVal = RefVal(v.ClassObject(v.ResolveClass(string(sv))))
				default:
					hasVal = false
				}
				if hasVal {
					*cell = initVal
				}
			}
		}
	}
	if clinit, ok := c.Methods["<clinit>()V"]; ok {
		_, exc := v.ExecMethod(clinit, nil, nil)
		atomic.StoreInt32(&c.InitState, 2)
		if exc != nil {
			v.Log("[clinit-exc] %s.<clinit>: %s", c.Descriptor, v.GoString(exc))
		}
		return exc
	}
	atomic.StoreInt32(&c.InitState, 2)
	return nil
}

func (v *VM) allocObjectShared(c *Class) *Object {
	if !v.multiThreaded.Load() {
		return v.mainAlloc.allocObject(v, c)
	}
	if v.allocLock.CompareAndSwap(0, 1) {
		o := v.mainAlloc.allocObject(v, c)
		v.allocLock.Store(0)
		return o
	}
	a := v.allocPool.Get().(*objAllocator)
	o := a.allocObject(v, c)
	v.allocPool.Put(a)
	return o
}

func (v *VM) allocRawShared(c *Class) *Object {
	if !v.multiThreaded.Load() {
		return v.mainAlloc.allocRaw(v, c)
	}
	if v.allocLock.CompareAndSwap(0, 1) {
		o := v.mainAlloc.allocRaw(v, c)
		v.allocLock.Store(0)
		return o
	}
	a := v.allocPool.Get().(*objAllocator)
	o := a.allocRaw(v, c)
	v.allocPool.Put(a)
	return o
}

func (v *VM) ClassObject(c *Class) *Object {
	if c == nil {
		return nil
	}
	if c.ClassObj != nil {
		return c.ClassObj
	}
	clsCls := v.clsClass
	if clsCls == nil {
		clsCls = v.ResolveClass("Ljava/lang/Class;")
	}
	obj := v.allocObjectShared(clsCls)
	obj.Data = c
	c.ClassObj = obj
	return obj
}

func (v *VM) NewObject(classDesc string) *Object {
	p := unsafe.StringData(classDesc)
	it := v.clsPtrCache[(uint64(uintptr(unsafe.Pointer(p)))*0x9e3779b97f4a7c15)>>58].Load()
	if it != nil && it.ptr == p && it.keyLen == len(classDesc) && !v.multiThreaded.Load() {
		cls := it.cls
		a := &v.mainAlloc
		ch := a.chunk
		np := int(cls.numPrims)
		nr := int(cls.numRefs)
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
	return v.newObjectSlow(classDesc)
}

func (v *VM) newObjectSlow(classDesc string) *Object {
	c := v.ResolveClass(classDesc)
	if c.InitState == 0 {
		v.EnsureInit(c)
		// Re-resolve once initialized so clsPtrCache caches it!
		_ = v.ResolveClass(classDesc)
	}
	return v.allocObjectShared(c)
}

func (v *VM) NewObjectWithData(classDesc string, data any) *Object {
	o := v.NewObject(classDesc)
	o.Data = data
	return o
}

// CloneObject performs a shallow field-and-array copy for java.lang.Object.clone().
func (v *VM) CloneObject(self *Object) *Object {
	if self == nil {
		return nil
	}
	var cp *Object
	if self.primTotalCap() > 0 || self.refCap > 0 {
		cp = v.allocObjectShared(self.Class)
		cp.CopyFieldsFrom(self)
	} else {
		cp = v.allocRawShared(self.Class)
	}
	cp.arrLen = self.arrLen
	switch d := self.Data.(type) {
	case []byte:
		cp.Data = append([]byte(nil), d...)
	case []int64:
		cp.Data = append([]int64(nil), d...)
	case []*Object:
		cp.Data = append([]*Object(nil), d...)
	default:
		cp.Data = self.Data
	}
	if u := self.GetUTF16(); len(u) > 0 {
		cp.SetUTF16(append([]uint16(nil), u...))
	}
	return cp
}

func (v *VM) NewString(s string) *Object {
	sc := v.strClass
	if sc == nil {
		sc = v.ResolveClass("Ljava/lang/String;")
	}
	o := v.allocRawShared(sc)
	o.Data = s
	return o
}

func (v *VM) GoString(o *Object) string {
	if o == nil {
		return ""
	}
	if s, ok := o.Data.(string); ok {
		return s
	}
	if o.Class != nil && o.Class.Descriptor == "Ljava/lang/StringBuilder;" {
		if sb, ok := o.Data.(*strings.Builder); ok {
			return sb.String()
		}
	}
	if o.Class != nil {
		if m := v.LookupVirtual(o.Class, "toString", "()Ljava/lang/String;"); m != nil {
			res, exc := v.ExecMethod(m, o, nil)
			if exc == nil && res.Ref != nil {
				if s, ok := res.Ref.Data.(string); ok {
					return s
				}
			}
		}
	}
	return o.String()
}

func (v *VM) NewByteArray(b []byte) *Object {
	cp := make([]byte, len(b))
	copy(cp, b)
	bc := v.byteArrClass
	if bc == nil {
		bc = v.ResolveClass("[B")
	}
	o := v.allocRawShared(bc)
	o.arrLen = int32(len(cp))
	o.Data = cp
	return o
}

func (v *VM) NewArray(arrDesc string, length int) *Object {
	if length < 0 {
		length = 0
	}
	c := v.ResolveClass(arrDesc)
	return v.newArrayWithClass(c, length, nil)
}

func (v *VM) newArrayWithClass(c *Class, length int, fa *frameArena) *Object {
	if length < 0 {
		length = 0
	}
	var o *Object
	if fa != nil {
		o = fa.alloc.allocRaw(v, c)
	} else {
		o = v.allocRawShared(c)
	}
	o.arrLen = int32(length)
	switch c.ElemType {
	case "B":
		o.Data = make([]byte, length)
	case "Z", "S", "C", "I", "J", "F", "D":
		o.Data = make([]int64, length)
	default:
		o.Data = make([]*Object, length)
	}
	return o
}

func (v *VM) NewThrowable(classDesc, msg string) *Object {
	o := v.NewObject(classDesc)
	o.SetField("detailMessage", RefVal(v.NewString(msg)))
	return o
}

func (v *VM) FormatException(exc *Object) string {
	if exc == nil {
		return ""
	}
	clsName := "Throwable"
	if exc.Class != nil && exc.Class.Descriptor != "" {
		clsName = DescriptorToClassName(exc.Class.Descriptor)
	}
	msg := ""
	if dm := exc.GetField("detailMessage").Ref; dm != nil {
		msg = v.GoString(dm)
	} else if s, ok := exc.Data.(string); ok {
		msg = s
	}
	var sb strings.Builder
	sb.WriteString(clsName)
	if msg != "" {
		sb.WriteString(": ")
		sb.WriteString(msg)
	}
	if cause := exc.GetField("cause").Ref; cause != nil && cause != exc {
		cName := "Throwable"
		if cause.Class != nil && cause.Class.Descriptor != "" {
			cName = DescriptorToClassName(cause.Class.Descriptor)
		}
		cMsg := ""
		if cdm := cause.GetField("detailMessage").Ref; cdm != nil {
			cMsg = v.GoString(cdm)
		}
		sb.WriteString(" | cause: ")
		sb.WriteString(cName)
		if cMsg != "" {
			sb.WriteString(": ")
			sb.WriteString(cMsg)
		}
	}
	if trace, ok := exc.Data.([]string); ok && len(trace) > 0 {
		limit := len(trace)
		if limit > 8 {
			limit = 8
		}
		sb.WriteString(" | at ")
		sb.WriteString(strings.Join(trace[:limit], " <- "))
		if len(trace) > limit {
			sb.WriteString(fmt.Sprintf(" (+%d more)", len(trace)-limit))
		}
	}
	return sb.String()
}

func (v *VM) IsAssignableFrom(sub, super *Class) bool {
	if sub == nil || super == nil {
		return false
	}
	if sub == super || sub.Descriptor == super.Descriptor || super.Descriptor == "Ljava/lang/Object;" {
		return true
	}
	if sub.IsArray {
		if super.IsArray {
			return v.IsAssignableFrom(v.ResolveClass(sub.ElemType), v.ResolveClass(super.ElemType))
		}
		return super.Descriptor == "Ljava/lang/Cloneable;" || super.Descriptor == "Ljava/io/Serializable;"
	}
	if super.IsArray {
		return false
	}
	if len(sub.Supers) == 0 {
		v.linkSuper(sub)
	}
	if (super.AccessFlags&dex.AccInterface) == 0 && len(sub.Interfaces) == 0 {
		if len(super.Supers) == 0 {
			v.linkSuper(super)
		}
		d := len(super.Supers) - 1
		return d >= 0 && d < len(sub.Supers) && sub.Supers[d] == super
	}
	if (super.AccessFlags & dex.AccInterface) == 0 {
		if len(super.Supers) == 0 {
			v.linkSuper(super)
		}
		d := len(super.Supers) - 1
		if d >= 0 && d < len(sub.Supers) && sub.Supers[d] == super {
			return true
		}
	}
	if cached, ok := sub.ifaceCache.Load(super); ok {
		return cached.(bool)
	}
	var visited [16]*Class
	vlen := 0
	var walk func(c *Class) bool
	walk = func(c *Class) bool {
		if c == nil {
			return false
		}
		for i := 0; i < vlen; i++ {
			if visited[i] == c {
				return false
			}
		}
		if vlen < len(visited) {
			visited[vlen] = c
			vlen++
		}
		if c == super || c.Descriptor == super.Descriptor {
			return true
		}
		if len(c.Supers) == 0 {
			v.linkSuper(c)
		}
		if c.Super != nil && walk(c.Super) {
			return true
		}
		for _, iface := range c.Interfaces {
			if walk(v.ResolveClass(iface)) {
				return true
			}
		}
		return false
	}
	ok := walk(sub)
	sub.ifaceCache.Store(super, ok)
	return ok
}

func (v *VM) NewAnnotationObject(ann dex.Annotation) *Object {
	proxyDesc := "L$Ann$" + strings.TrimSuffix(strings.TrimPrefix(ann.Type, "L"), ";") + ";"
	cls := v.RegisterHostClass(proxyDesc, "Ljava/lang/Object;", ann.Type, "Ljava/lang/annotation/Annotation;")
	cls.IsAnnotationProxy = true
	return v.NewObjectWithData(proxyDesc, ann)
}

func (v *VM) annotationValToVM(raw any, retType string) Val {
	switch retType {
	case "Ljava/lang/String;":
		if s, ok := raw.(string); ok {
			return RefVal(v.NewString(s))
		}
		return RefVal(v.NewString(""))
	case "Z":
		if iv, ok := raw.(int64); ok {
			return BoolVal(iv != 0)
		}
		return BoolVal(false)
	case "I", "S", "B", "C":
		if iv, ok := raw.(int64); ok {
			return IntVal(int32(iv))
		}
		return IntVal(0)
	case "J":
		if iv, ok := raw.(int64); ok {
			return LongVal(iv)
		}
		return LongVal(0)
	case "F":
		if fv, ok := raw.(float64); ok {
			return FloatVal(float32(fv))
		}
		return FloatVal(0)
	case "D":
		if fv, ok := raw.(float64); ok {
			return DoubleVal(fv)
		}
		return DoubleVal(0)
	case "Ljava/lang/Class;":
		if tr, ok := raw.(dex.TypeRef); ok {
			return RefVal(v.ClassObject(v.ResolveClass(string(tr))))
		}
		return NullVal()
	case "[Ljava/lang/String;":
		if sl, ok := raw.([]any); ok {
			arr := v.NewArray("[Ljava/lang/String;", len(sl))
			refs := arr.Refs()
			for i, it := range sl {
				s, _ := it.(string)
				refs[i] = v.NewString(s)
			}
			return RefVal(arr)
		}
		return RefVal(v.NewArray("[Ljava/lang/String;", 0))
	}
	if strings.HasPrefix(retType, "[") {
		if sl, ok := raw.([]any); ok {
			arr := v.NewArray(retType, len(sl))
			elemType := retType[1:]
			for i, it := range sl {
				ev := v.annotationValToVM(it, elemType)
				if elemType == "B" {
					arr.Bytes()[i] = byte(ev.I)
				} else if len(elemType) == 1 {
					arr.Ints()[i] = ev.I
				} else {
					arr.Refs()[i] = ev.Ref
				}
			}
			return RefVal(arr)
		}
		return RefVal(v.NewArray(retType, 0))
	}
	if er, ok := raw.(dex.EnumRef); ok {
		return v.GetStaticField(er.Type, er.Name)
	}
	return NullVal()
}

func (v *VM) LookupVirtual(cls *Class, name, desc string) *Method {
	if cls == nil {
		return nil
	}
	key := name + desc
	if cls.IsAnnotationProxy && name != "<init>" && name != "getClass" {
		params, ret := ParseMethodParams(desc)
		m := &Method{
			Class:      cls,
			Name:       name,
			Descriptor: desc,
			Params:     params,
			ReturnType: ret,
			Native: func(v *VM, self *Object, args []Val) (Val, *Object) {
				ann, _ := self.Data.(dex.Annotation)
				switch name {
				case "annotationType":
					return RefVal(v.ClassObject(v.ResolveClass(ann.Type))), nil
				case "toString":
					return RefVal(v.NewString("@" + DescriptorToClassName(ann.Type))), nil
				case "hashCode":
					return IntVal(int32(self.ID)), nil
				case "equals":
					return BoolVal(len(args) > 0 && args[0].Ref == self), nil
				}
				if ann.Elements != nil {
					if raw, ok := ann.Elements[name]; ok {
						return v.annotationValToVM(raw, ret), nil
					}
				}
				return v.annotationValToVM(nil, ret), nil
			},
		}
		m.initFastMeta()
		return m
	}
	if cls.SuperName == "Ljava/lang/reflect/Proxy;" && name != "<init>" && name != "getClass" && name != "notify" && name != "notifyAll" && name != "wait" {
		params, ret := ParseMethodParams(desc)
		var ifaceMethod *Method
		for _, iname := range cls.Interfaces {
			ic := v.ResolveClass(iname)
			if m, ok := ic.Methods[key]; ok {
				ifaceMethod = m
				break
			}
		}
		if ifaceMethod == nil {
			ifaceMethod = &Method{Class: cls, Name: name, Descriptor: desc, Params: params, ReturnType: ret}
		}
		m := &Method{
			Class:      cls,
			Name:       name,
			Descriptor: desc,
			Params:     params,
			ReturnType: ret,
			Native: func(v *VM, self *Object, args []Val) (Val, *Object) {
				handler := self.GetField("h").Ref
				if handler == nil {
					handler, _ = self.Data.(*Object)
				}
				if handler == nil {
					return defaultRetVal(desc), nil
				}
				mObj := v.NewObjectWithData("Ljava/lang/reflect/Method;", ifaceMethod)
				var argsArrVal Val
				if len(args) > 0 {
					arr := v.NewArray("[Ljava/lang/Object;", len(args))
					refs := arr.Refs()
					for i, a := range args {
						pt := "Ljava/lang/Object;"
						if i < len(params) {
							pt = params[i]
						}
						refs[i] = BoxValue(v, pt, a)
					}
					argsArrVal = RefVal(arr)
				}
				res, exc := v.CallVirtual(handler, "invoke", "(Ljava/lang/Object;Ljava/lang/reflect/Method;[Ljava/lang/Object;)Ljava/lang/Object;", RefVal(self), RefVal(mObj), argsArrVal)
				if exc != nil {
					return NullVal(), exc
				}
				if ret == "V" {
					return NullVal(), nil
				}
				if len(ret) == 1 {
					return UnboxValue(ret, res.Ref), nil
				}
				return res, nil
			},
		}
		m.initFastMeta()
		return m
	}

	gen := atomic.LoadUint32(&v.overrideGen)
	cls.vtableMu.RLock()
	if cls.vtableGen == gen && cls.vtable != nil {
		if m, ok := cls.vtable[key]; ok {
			cls.vtableMu.RUnlock()
			return m
		}
	}
	cls.vtableMu.RUnlock()

	m := v.lookupVirtualUncached(cls, name, desc, key)
	cls.vtableMu.Lock()
	if cls.vtableGen != gen || cls.vtable == nil {
		cls.vtable = make(map[string]*Method, 16)
		cls.vtableGen = gen
	}
	cls.vtable[key] = m
	cls.vtableMu.Unlock()
	return m
}

func (v *VM) lookupVirtualUncached(cls *Class, name, desc, key string) *Method {
	var abstractFallback *Method
	for cur := cls; cur != nil; cur = cur.Super {
		if len(cur.Supers) == 0 {
			v.linkSuper(cur)
		}
		if ov, ok := v.Overrides[cur.Descriptor]; ok {
			if fn, ok2 := ov[key]; ok2 {
				params, ret := ParseMethodParams(desc)
				m := &Method{Class: cur, Name: name, Descriptor: desc, Params: params, ReturnType: ret, Native: fn}
				m.initFastMeta()
				return m
			}
			if fn, ok2 := ov[name]; ok2 {
				params, ret := ParseMethodParams(desc)
				m := &Method{Class: cur, Name: name, Descriptor: desc, Params: params, ReturnType: ret, Native: fn}
				m.initFastMeta()
				return m
			}
		}
		if m, ok := cur.Methods[key]; ok {
			if m.Code != nil || m.Native != nil || m.AccessFlags&0x0400 == 0 {
				return m
			}
			if abstractFallback == nil {
				abstractFallback = m
			}
		}
		if m, ok := cur.Methods[name]; ok && m.Native != nil {
			return m
		}
	}
	visited := make(map[string]bool)
	var walkIfaces func(*Class) *Method
	walkIfaces = func(c *Class) *Method {
		if c == nil || visited[c.Descriptor] {
			return nil
		}
		visited[c.Descriptor] = true
		if len(c.Supers) == 0 {
			v.linkSuper(c)
		}
		for _, iname := range c.Interfaces {
			ic := v.ResolveClass(iname)
			if m, ok := ic.Methods[key]; ok && (m.Code != nil || m.Native != nil) {
				return m
			}
			if m := walkIfaces(ic); m != nil {
				return m
			}
		}
		if c.Super != nil {
			return walkIfaces(c.Super)
		}
		return nil
	}
	if m := walkIfaces(cls); m != nil {
		return m
	}
	return abstractFallback
}

func (v *VM) LookupDirectOrStatic(classDesc, name, desc string) *Method {
	cls := v.ResolveClass(classDesc)
	key := name + desc
	for cur := cls; cur != nil; cur = cur.Super {
		if len(cur.Supers) == 0 {
			v.linkSuper(cur)
		}
		if ov, ok := v.Overrides[cur.Descriptor]; ok {
			if fn, ok2 := ov[key]; ok2 {
				params, ret := ParseMethodParams(desc)
				m := &Method{Class: cur, Name: name, Descriptor: desc, Params: params, ReturnType: ret, Native: fn}
				m.initFastMeta()
				return m
			}
			if fn, ok2 := ov[name]; ok2 {
				params, ret := ParseMethodParams(desc)
				m := &Method{Class: cur, Name: name, Descriptor: desc, Params: params, ReturnType: ret, Native: fn}
				m.initFastMeta()
				return m
			}
		}
		if m, ok := cur.Methods[key]; ok {
			return m
		}
		if m, ok := cur.Methods[name]; ok && m.Native != nil {
			return m
		}
	}
	return nil
}

func (v *VM) ResolveInstanceFieldKey(classDesc, name string) string {
	for c := v.ResolveClass(classDesc); c != nil; c = c.Super {
		if f, ok := c.FieldDefs[name]; ok && (f.AccessFlags&dex.AccStatic) == 0 {
			if !c.IsHost {
				return c.Descriptor + "." + name
			}
			return name
		}
	}
	return name
}

func (v *VM) GetStaticField(classDesc, name string) Val {
	cls := v.ResolveClass(classDesc)
	if atomic.LoadInt32(&cls.InitState) == 0 {
		v.EnsureInit(cls)
	}
	for cur := cls; cur != nil; cur = cur.Super {
		if len(cur.Supers) == 0 {
			v.linkSuper(cur)
		}
		if cell, ok := cur.lookupStaticCell(name); ok {
			return *cell
		}
		if _, ok := cur.FieldDefs[name]; ok {
			return NullVal()
		}
	}
	return NullVal()
}

func (v *VM) SetStaticField(classDesc, name string, val Val) {
	cls := v.ResolveClass(classDesc)
	if atomic.LoadInt32(&cls.InitState) == 0 {
		v.EnsureInit(cls)
	}
	for cur := cls; cur != nil; cur = cur.Super {
		if len(cur.Supers) == 0 {
			v.linkSuper(cur)
		}
		if _, ok := cur.FieldDefs[name]; ok {
			cell := cur.ensureStaticCell(name)
			*cell = val
			return
		}
	}
	cell := cls.ensureStaticCell(name)
	*cell = val
}

func (v *VM) PostMain(delayMs int64, fn func()) {
	var due time.Time
	if delayMs > 0 {
		due = time.Now().Add(time.Duration(delayMs) * time.Millisecond)
	}
	v.qMu.Lock()
	v.MainQueue = append(v.MainQueue, PendingTask{DelayMs: delayMs, DueAt: due, Fn: fn})
	v.qMu.Unlock()
}

func (v *VM) PostBg(delayMs int64, fn func()) {
	var due time.Time
	if delayMs > 0 {
		due = time.Now().Add(time.Duration(delayMs) * time.Millisecond)
	}
	v.qMu.Lock()
	v.BgQueue = append(v.BgQueue, PendingTask{DelayMs: delayMs, DueAt: due, Fn: fn})
	v.qMu.Unlock()
}

func (v *VM) DrainQueues(maxDelayMs int64) {
	v.LockGIL()
	defer v.UnlockGIL()
	if v.drainDepth >= 2 {
		return
	}
	v.drainDepth++
	defer func() { v.drainDepth-- }()
	yields := 0
	for iter := 0; iter < 500; iter++ {
		now := time.Now()
		var task *PendingTask
		isMain := false
		v.qMu.Lock()
		for i, t := range v.MainQueue {
			if t.DelayMs <= 0 || (!t.DueAt.IsZero() && !now.Before(t.DueAt)) {
				tk := t
				v.MainQueue = append(v.MainQueue[:i], v.MainQueue[i+1:]...)
				task = &tk
				isMain = true
				break
			}
		}
		if task == nil {
			for i, t := range v.BgQueue {
				if t.DelayMs <= 0 || (!t.DueAt.IsZero() && !now.Before(t.DueAt)) {
					tk := t
					v.BgQueue = append(v.BgQueue[:i], v.BgQueue[i+1:]...)
					task = &tk
					break
				}
			}
		}
		if task == nil && maxDelayMs > 0 {
			for i, t := range v.MainQueue {
				if t.DelayMs <= maxDelayMs {
					tk := t
					v.MainQueue = append(v.MainQueue[:i], v.MainQueue[i+1:]...)
					task = &tk
					isMain = true
					break
				}
			}
		}
		if task == nil && maxDelayMs > 0 {
			for i, t := range v.BgQueue {
				if t.DelayMs <= maxDelayMs {
					tk := t
					v.BgQueue = append(v.BgQueue[:i], v.BgQueue[i+1:]...)
					task = &tk
					break
				}
			}
		}
		v.qMu.Unlock()
		if task == nil {
			if atomic.LoadInt32(&v.runnableBg) > 0 && yields < 120 {
				yields++
				v.YieldGIL(func() { time.Sleep(2 * time.Millisecond) })
				continue
			}
			break
		}
		if task.Fn != nil {
			if isMain && v.OnMainTask != nil {
				v.OnMainTask(task.Fn)
			} else {
				task.Fn()
			}
		}
	}
}

func (v *VM) CallVirtual(self *Object, name, desc string, args ...Val) (Val, *Object) {
	if self == nil {
		return NullVal(), v.NewThrowable("Ljava/lang/NullPointerException;", "invoke "+name+" on null")
	}
	m := v.LookupVirtual(self.Class, name, desc)
	if m == nil {
		v.logMissing(self.Class.Descriptor, name, desc)
		return defaultRetVal(desc), nil
	}
	return v.ExecMethod(m, self, args)
}

func (v *VM) CallStatic(classDesc, name, desc string, args ...Val) (Val, *Object) {
	cls := v.ResolveClass(classDesc)
	if exc := v.EnsureInit(cls); exc != nil {
		return NullVal(), exc
	}
	m := v.LookupDirectOrStatic(classDesc, name, desc)
	if m == nil {
		v.logMissing(classDesc, name, desc)
		return defaultRetVal(desc), nil
	}
	return v.ExecMethod(m, nil, args)
}

func (v *VM) logMissing(classDesc, name, desc string) {
	key := classDesc + "." + name + desc
	v.missMu.Lock()
	seen := v.MissingLogged[key]
	if !seen {
		v.MissingLogged[key] = true
	}
	v.missMu.Unlock()
	if !seen && name != "<init>" {
		v.Log("[UNIMPL] %s", key)
	}
}

func defaultRetVal(desc string) Val {
	_, ret := ParseMethodParams(desc)
	switch ret {
	case "D":
		return DoubleVal(0)
	case "F":
		return FloatVal(0)
	default:
		return NullVal()
	}
}

func boxPrimitive(v *VM, typ string, val Val) *Object {
	switch typ {
	case "Z":
		o := v.NewObject("Ljava/lang/Boolean;")
		o.SetField("value", BoolVal(val.Bool()))
		o.Data = val.Bool()
		return o
	case "B":
		o := v.NewObject("Ljava/lang/Byte;")
		o.SetField("value", IntVal(int32(int8(val.I))))
		o.Data = int64(int8(val.I))
		return o
	case "S":
		o := v.NewObject("Ljava/lang/Short;")
		o.SetField("value", IntVal(int32(int16(val.I))))
		o.Data = int64(int16(val.I))
		return o
	case "C":
		o := v.NewObject("Ljava/lang/Character;")
		o.SetField("value", IntVal(int32(uint16(val.I))))
		o.Data = int64(uint16(val.I))
		return o
	case "I":
		o := v.NewObject("Ljava/lang/Integer;")
		o.SetField("value", IntVal(val.Int()))
		o.Data = int64(val.Int())
		return o
	case "J":
		o := v.NewObject("Ljava/lang/Long;")
		o.SetField("value", LongVal(val.Long()))
		o.Data = val.Long()
		return o
	case "F":
		o := v.NewObject("Ljava/lang/Float;")
		o.SetField("value", val)
		o.Data = float64(val.Float())
		return o
	case "D":
		o := v.NewObject("Ljava/lang/Double;")
		o.SetField("value", val)
		o.Data = val.Double()
		return o
	default:
		return val.Ref
	}
}

func BoxValue(v *VM, typ string, val Val) *Object {
	return boxPrimitive(v, typ, val)
}

func UnboxValue(typ string, obj *Object) Val {
	if obj == nil {
		return NullVal()
	}
	switch typ {
	case "Z":
		if b, ok := obj.Data.(bool); ok {
			return BoolVal(b)
		}
		return BoolVal(obj.GetField("value").Bool())
	case "B", "S", "C", "I":
		if n, ok := obj.Data.(int64); ok {
			return IntVal(int32(n))
		}
		if f, ok := obj.Data.(float64); ok {
			return IntVal(int32(f))
		}
		return IntVal(obj.GetField("value").Int())
	case "J":
		if n, ok := obj.Data.(int64); ok {
			return LongVal(n)
		}
		if f, ok := obj.Data.(float64); ok {
			return LongVal(int64(f))
		}
		return LongVal(obj.GetField("value").Long())
	case "F":
		if f, ok := obj.Data.(float64); ok {
			return FloatVal(float32(f))
		}
		if n, ok := obj.Data.(int64); ok {
			return FloatVal(float32(n))
		}
		return FloatVal(math.Float32frombits(uint32(obj.GetField("value").I)))
	case "D":
		if f, ok := obj.Data.(float64); ok {
			return DoubleVal(f)
		}
		if n, ok := obj.Data.(int64); ok {
			return DoubleVal(float64(n))
		}
		return DoubleVal(obj.GetField("value").Double())
	default:
		return RefVal(obj)
	}
}
