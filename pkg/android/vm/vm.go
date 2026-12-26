package vm

import (
	"fmt"
	"math"
	"slices"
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

	fastArena atomic.Pointer[frameArena]
	arenaPool sync.Pool

	// Per-DEX resolved literal/type/field/method caches
	dexCacheMu sync.RWMutex
	dexCaches  map[*dex.File]*dexCache

	callerMu      sync.RWMutex
	callerClasses map[int64]*Class

	Steps           uint64
	CppSteps        uint64
	MaxSteps        uint64
	nextYieldStep   uint64
	closed          atomic.Bool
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
	qMu              sync.Mutex
	MainQueue        []PendingTask
	BgQueue          []PendingTask
	drainDepth       int
	mainHead, bgHead int

	// Reentrant VM GIL & real Java monitor/thread synchronization
	gilMu          sync.Mutex
	gilOwner       int64
	gilDepth       int32
	hostCallDepth  int32
	extCallDepth   sync.Map
	gilStart       time.Time
	gilElapsed     time.Duration
	gilWaiters     int32
	runnableBg     int32
	lastJSEventLoop  time.Time
	activeBg       int32
	bgGids         sync.Map
	OnYieldSave    func() any
	OnYieldRestore func(any)
	Done           chan struct{}
	doneOnce       sync.Once
	monMu          sync.Mutex
	monitors       map[uint64]*objMonitor

	NativeFallback      func(m *Method, self *Object, args []Val) (Val, *Object)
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
		nextYieldStep: 16384,
		Done:          make(chan struct{}),
		monitors:      make(map[uint64]*objMonitor),
		dexCaches:     make(map[*dex.File]*dexCache, 4),
		overrideGen:   1,
	}
	v.arenaPool.New = func() any { return newFrameArena() }

	for _, p := range []string{"Z", "B", "S", "C", "I", "J", "F", "D", "V"} {
		pc := &Class{
			Descriptor:  p,
			IsHost:      true,
			IsPrimitive: true,
			InitState:   2,
			FieldDefs:   make(map[string]*Field),
			Methods:     make(map[string]*Method),
		}
		pc.setSupers([]*Class{pc})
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
	v.clearClassPointerCache()
}

// Snapshot misses fall through to Classes under the read lock. Reindex
// geometrically between DEX loads so individual registrations stay cheap.
func (v *VM) growClassSnapshotLocked() {
	if snap := v.classSnap.Load(); snap != nil && len(v.Classes) >= 2*len(snap.m) {
		v.publishClassSnapshotLocked()
	}
}

func (v *VM) clearClassPointerCache() {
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
	if f == nil {
		return
	}
	v.BatchLoadDex([]*dex.File{f})
}

func (v *VM) BatchLoadDex(files []*dex.File) {
	v.batchLoadDex(files, false)
}

// LoadDexClasspath registers a classpath in search order without replacing
// existing definitions in the VM's shared type namespace.
func (v *VM) LoadDexClasspath(files []*dex.File) []*Class {
	return v.batchLoadDex(files, true)
}

func (v *VM) batchLoadDex(files []*dex.File, keepExisting bool) []*Class {
	if len(files) == 0 {
		return nil
	}
	v.mu.Lock()
	totalClasses := 0
	for _, f := range files {
		if f != nil {
			totalClasses += len(f.Classes)
		}
	}
	loaded := make([]*Class, 0, totalClasses)
	upgraded := make(map[*Class]bool)
	for _, f := range files {
		if f == nil {
			continue
		}
		v.DexFiles = append(v.DexFiles, f)
		for _, cd := range f.Classes {
			if existing := v.Classes[cd.Descriptor]; existing != nil && !existing.IsStub && keepExisting {
				continue
			}
			nFields := len(cd.StaticFields) + len(cd.InstanceFields)
			nMethods := len(cd.DirectMethods) + len(cd.VirtualMethods)
			var fMap map[string]*Field
			if nFields > 0 {
				fMap = make(map[string]*Field, nFields)
			}
			var mMap map[string]*Method
			if nMethods > 0 {
				mMap = make(map[string]*Method, nMethods)
			}
			cls := &Class{
				Descriptor:        cd.Descriptor,
				AccessFlags:       cd.AccessFlags,
				SuperName:         cd.SuperClass,
				Interfaces:        cd.Interfaces,
				Annotations:       cd.Annotations,
				ParsedAnnotations: cd.ParsedAnnotations,
				FieldDefs:         fMap,
				Methods:           mMap,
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
				existing.setSupers(nil)
				existing.Interfaces = cls.Interfaces
				existing.Annotations = cls.Annotations
				existing.ParsedAnnotations = cls.ParsedAnnotations
				existing.IsHost = false
				existing.IsStub = false
				atomic.StoreInt32(&existing.InitState, 0)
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
		// Release parsed ClassDef array and non-live raw DEX byte slice once registered in VM
		f.Classes = nil
		if f.LiveBacking == nil {
			f.Data = nil
		}
	}
	v.publishClassSnapshotLocked()
	atomic.AddUint32(&v.overrideGen, 1)
	v.mu.Unlock()
	defined := loaded[:len(loaded):len(loaded)]

	// If placeholders were upgraded in-place, invalidate any class whose Supers chain included them.
	if len(upgraded) > 0 {
		v.mu.RLock()
		all := make([]*Class, 0, len(v.Classes))
		for _, c := range v.Classes {
			all = append(all, c)
		}
		v.mu.RUnlock()
		for _, c := range all {
			sups := c.SupersSlice()
			if c.IsHost || len(sups) == 0 {
				continue
			}
			stale := false
			for _, sup := range sups {
				if upgraded[sup] {
					stale = true
					break
				}
			}
			if stale {
				v.mu.Lock()
				c.Super = nil
				c.setSupers(nil)
				v.mu.Unlock()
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
	return defined
}

func (v *VM) RegisterHostInterface(desc string, superIfaces ...string) *Class {
	c := v.RegisterHostClass(desc, "Ljava/lang/Object;", superIfaces...)
	c.AccessFlags |= 0x0601 // ACC_PUBLIC | ACC_INTERFACE | ACC_ABSTRACT
	return c
}

func (v *VM) RegisterHostClass(desc, superDesc string, ifaces ...string) *Class {
	v.mu.Lock()
	c := v.registerHostClassLocked(desc, superDesc, ifaces...)
	v.growClassSnapshotLocked()
	v.mu.Unlock()
	return c
}

func (v *VM) registerHostClassLocked(desc, superDesc string, ifaces ...string) *Class {
	if c, ok := v.Classes[desc]; ok {
		if superDesc == "" || superDesc == "Ljava/lang/Object;" {
			if eff := androidFrameworkSuper(desc); eff != "" && eff != desc {
				superDesc = eff
			}
		}
		if superDesc != "" && (c.SuperName == "" || (c.SuperName == "Ljava/lang/Object;" && superDesc != "Ljava/lang/Object;")) {
			c.SuperName = superDesc
			c.Super = nil
			c.setSupers(nil)
			v.clearClassPointerCache()
		}
		if len(ifaces) > 0 {
			c.Interfaces = append(c.Interfaces, ifaces...)
			for _, ifc := range ifaces {
				ic := v.registerHostClassLocked(ifc, "Ljava/lang/Object;")
				ic.AccessFlags |= dex.AccInterface
			}
		}
		c.IsHost = true
		c.IsStub = false
		return c
	}
	for _, ifc := range ifaces {
		ic := v.registerHostClassLocked(ifc, "Ljava/lang/Object;")
		ic.AccessFlags |= dex.AccInterface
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
		FieldDefs:  make(map[string]*Field),
		Methods:    make(map[string]*Method),
	}
	v.Classes[desc] = c
	return c
}

func (v *VM) RegisterNative(classDesc, name, methodDesc string, fn NativeFunc) {
	v.mu.Lock()
	cls, ok := v.Classes[classDesc]
	addedClass := false
	if !ok {
		superName := "Ljava/lang/Object;"
		if eff := androidFrameworkSuper(classDesc); eff != "" && eff != classDesc {
			superName = eff
		}
		cls = &Class{
			Descriptor: classDesc,
			SuperName:  superName,
			IsHost:     true,
			InitState:  2,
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
	if cls.Methods == nil {
		cls.Methods = make(map[string]*Method)
	}
	cls.Methods[key] = m
	cls.MethodList = append(cls.MethodList, m)
	if v.Overrides[classDesc] == nil {
		v.Overrides[classDesc] = make(map[string]NativeFunc)
	}
	v.Overrides[classDesc][key] = fn
	if addedClass {
		v.growClassSnapshotLocked()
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
	if cls.FieldDefs == nil {
		cls.FieldDefs = make(map[string]*Field)
	}
	if _, ok := cls.FieldDefs[fieldName]; !ok {
		f := &Field{Class: cls, Name: fieldName, Type: fieldType, AccessFlags: dex.AccPublic | dex.AccStatic}
		cls.FieldDefs[fieldName] = f
		cls.FieldOrder = append(cls.FieldOrder, f)
	}
	v.mu.Unlock()
	cell := cls.ensureStaticCell(fieldName)
	*cell = val
}

// FindDefinedClass is the strict lookup used by guest class loading APIs.
// The interpreter's ResolveClass can create placeholders for optional types;
// loading a class by name must not treat such a placeholder as a definition.
func (v *VM) FindDefinedClass(desc string) *Class {
	element := strings.TrimLeft(desc, "[")
	if len(desc)-len(element) > 255 || element == "" {
		return nil
	}
	if len(element) == 1 {
		if !strings.Contains("BCDFIJSZV", element) || element == "V" && element != desc {
			return nil
		}
	} else {
		v.mu.RLock()
		c := v.Classes[element]
		defined := c != nil && (!c.IsStub || len(c.Methods) != 0 || len(c.FieldDefs) != 0)
		v.mu.RUnlock()
		if !defined {
			return nil
		}
	}
	return v.ResolveClass(desc)
}

func (v *VM) HasClass(desc string) bool {
	return v.FindDefinedClass(desc) != nil
}

func (v *VM) ResolveClass(desc string) *Class {
	p := unsafe.StringData(desc)
	cIdx := ptrHash32(p)
	if it := v.clsPtrCache[cIdx].Load(); it != nil && it.ptr == p && it.keyLen == len(desc) {
		return it.cls
	}
	if snap := v.classSnap.Load(); snap != nil {
		if e := snap.lookupEntry(desc); e != nil {
			if len(e.cls.SupersSlice()) == 0 {
				v.linkSuper(e.cls)
			}
			if atomic.LoadInt32(&e.cls.InitState) == classInitialized {
				if e.cls.layout.Load() == nil {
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
	if c == nil || len(c.SupersSlice()) > 0 {
		return
	}
	v.mu.RLock()
	supName := c.SuperName
	curSup := c.Super
	scope := c.Scope
	v.mu.RUnlock()
	if supName == "" || supName == c.Descriptor || c.Descriptor == "Ljava/lang/Object;" {
		v.mu.Lock()
		if len(c.SupersSlice()) == 0 {
			c.setSupers([]*Class{c})
		}
		v.mu.Unlock()
		return
	}
	if curSup == nil {
		resolved := v.ResolveClassInScope(scope, supName)
		if resolved != c {
			curSup = resolved
		}
	}
	if curSup != nil && curSup != c {
		v.linkSuper(curSup)
	}
	v.mu.Lock()
	if len(c.SupersSlice()) > 0 {
		v.mu.Unlock()
		return
	}
	if c.Super == nil && curSup != nil && curSup != c {
		c.Super = curSup
	}
	sup := c.Super
	if sup != nil && sup != c {
		supChain := sup.SupersSlice()
		for _, anc := range supChain {
			if anc == c {
				c.Super = nil
				c.setSupers([]*Class{c})
				v.mu.Unlock()
				return
			}
		}
		chain := make([]*Class, len(supChain)+1)
		copy(chain, supChain)
		chain[len(supChain)] = c
		c.setSupers(chain)
	} else {
		c.setSupers([]*Class{c})
	}
	v.mu.Unlock()
}

const (
	classInitializing = 1
	classInitialized  = 2
	classInitFailed   = 3
)

type classInitAttempt struct {
	owner   int64
	done    chan struct{}
	failure *Object
}

func (v *VM) EnsureInit(c *Class) *Object {
	if c == nil {
		return nil
	}
	for {
		switch atomic.LoadInt32(&c.InitState) {
		case classInitialized:
			return nil
		case classInitFailed:
			exc := v.NewThrowable("Ljava/lang/NoClassDefFoundError;", "Could not initialize class "+DescriptorToClassName(c.Descriptor))
			if attempt := c.initAttempt.Load(); attempt != nil {
				exc.SetField("cause", RefVal(attempt.failure))
			}
			return exc
		}
		if attempt := c.initAttempt.Load(); attempt != nil {
			if attempt.owner == curGoroutineID() && atomic.LoadInt32(&c.InitState) == classInitializing {
				return nil
			}
			v.YieldGIL(func() { <-attempt.done })
			continue
		}
		attempt := &classInitAttempt{owner: curGoroutineID(), done: make(chan struct{})}
		if !c.initAttempt.CompareAndSwap(nil, attempt) {
			continue
		}
		// A previous successful attempt may have completed and cleared its
		// record between our state load and the CAS.
		if !atomic.CompareAndSwapInt32(&c.InitState, 0, classInitializing) {
			c.initAttempt.Store(nil)
			close(attempt.done)
			continue
		}
		return v.initializeClass(c, attempt)
	}
}

func (v *VM) materializeStaticVal(scope *ClassScope, fieldType string, raw any) (Val, bool) {
	if raw == nil {
		return NullVal(), true
	}
	switch sv := raw.(type) {
	case bool:
		return BoolVal(sv), true
	case int64:
		return Val{I: sv}, true
	case float64:
		if fieldType == "F" {
			return FloatVal(float32(sv)), true
		}
		return DoubleVal(sv), true
	case string:
		return RefVal(v.NewString(sv)), true
	case dex.TypeRef:
		return RefVal(v.ClassObject(v.ResolveClassInScope(scope, string(sv)))), true
	case dex.EnumRef:
		ec := v.ResolveClassInScope(scope, sv.Type)
		if ec != nil {
			_ = v.EnsureInit(ec)
			return *ec.ensureStaticCell(sv.Name), true
		}
		return NullVal(), false
	case []any:
		arrDesc := fieldType
		if !strings.HasPrefix(arrDesc, "[") {
			arrDesc = "[Ljava/lang/Object;"
		}
		elemDesc := arrDesc[1:]
		arr := v.NewArray(arrDesc, len(sv))
		switch elemDesc {
		case "Z", "B":
			bs := arr.Bytes()
			for i, item := range sv {
				if iv, ok := item.(int64); ok {
					bs[i] = byte(iv)
				} else if bv, ok := item.(bool); ok && bv {
					bs[i] = 1
				}
			}
		case "S", "C", "I":
			is := arr.Ints()
			for i, item := range sv {
				if iv, ok := item.(int64); ok {
					is[i] = int64(int32(iv))
				}
			}
		case "J":
			ls := arr.Ints()
			for i, item := range sv {
				if iv, ok := item.(int64); ok {
					ls[i] = iv
				}
			}
		case "F":
			is := arr.Ints()
			for i, item := range sv {
				switch fv := item.(type) {
				case float64:
					is[i] = int64(int32(math.Float32bits(float32(fv))))
				case int64:
					is[i] = int64(int32(fv))
				}
			}
		case "D":
			ls := arr.Ints()
			for i, item := range sv {
				switch fv := item.(type) {
				case float64:
					ls[i] = int64(math.Float64bits(fv))
				case int64:
					ls[i] = fv
				}
			}
		default:
			rs := arr.Refs()
			for i, item := range sv {
				if ev, ok := v.materializeStaticVal(scope, elemDesc, item); ok {
					rs[i] = ev.Ref
				}
			}
		}
		return RefVal(arr), true
	default:
		return NullVal(), false
	}
}

func (v *VM) initializeClass(c *Class, attempt *classInitAttempt) *Object {
	defer func() {
		if atomic.LoadInt32(&c.InitState) == classInitializing {
			// Unblock other threads if a host panic interrupts the initializer.
			atomic.StoreInt32(&c.InitState, classInitFailed)
		}
		close(attempt.done)
	}()
	v.linkSuper(c)
	c.ensureLayout()
	if c.Super != nil {
		if exc := v.EnsureInit(c.Super); exc != nil {
			attempt.failure = exc
			atomic.StoreInt32(&c.InitState, classInitFailed)
			return exc
		}
	}
	for _, f := range c.FieldOrder {
		if (f.AccessFlags & dex.AccStatic) != 0 {
			cell := c.ensureStaticCell(f.Name)
			if f.StaticVal != nil {
				if initVal, ok := v.materializeStaticVal(c.Scope, f.Type, f.StaticVal); ok {
					*cell = initVal
				}
			}
		}
	}
	isBuildConfig := strings.HasSuffix(c.Descriptor, "/BuildConfig;") || c.Descriptor == "LBuildConfig;"
	hydrateBuildConfigDefaults := func() {
		if !isBuildConfig {
			return
		}
		for _, f := range c.FieldOrder {
			if (f.AccessFlags & dex.AccStatic) == 0 {
				continue
			}
			cell := c.ensureStaticCell(f.Name)
			if cell.Ref != nil {
				continue
			}
			if f.Type == "Ljava/lang/String;" {
				*cell = RefVal(v.NewString(""))
			} else if strings.HasPrefix(f.Type, "[") {
				*cell = RefVal(v.NewArray(f.Type, 0))
			}
		}
	}
	if clinit, ok := c.Methods["<clinit>()V"]; ok {
		_, exc := v.ExecMethod(clinit, nil, nil)
		if exc != nil {
			v.Log("[clinit-exc] %s.<clinit>: %s", c.Descriptor, v.FormatException(exc))
			if !v.IsAssignableFrom(exc.Class, v.ResolveClass("Ljava/lang/Error;")) {
				wrapped := v.NewThrowable("Ljava/lang/ExceptionInInitializerError;", "")
				wrapped.SetField("cause", RefVal(exc))
				exc = wrapped
			}
			attempt.failure = exc
			atomic.StoreInt32(&c.InitState, classInitFailed)
			return exc
		}
	}
	hydrateBuildConfigDefaults()
	atomic.StoreInt32(&c.InitState, classInitialized)
	c.initAttempt.Store(nil)
	return nil
}

func (v *VM) ClassObject(c *Class) *Object {
	if c == nil {
		return nil
	}
	if obj := c.classObjAt.Load(); obj != nil {
		return obj
	}
	c.layoutMu.Lock()
	if obj := c.classObjAt.Load(); obj != nil {
		c.layoutMu.Unlock()
		return obj
	}
	if c.ClassObj != nil {
		c.classObjAt.Store(c.ClassObj)
		obj := c.ClassObj
		c.layoutMu.Unlock()
		return obj
	}
	clsCls := v.clsClass
	if clsCls == nil {
		clsCls = v.ResolveClass("Ljava/lang/Class;")
	}
	obj := v.allocObject(clsCls)
	obj.Data = c
	c.ClassObj = obj
	c.classObjAt.Store(obj)
	c.layoutMu.Unlock()
	return obj
}

// NewInstance allocates a Java object after initialization, preserving any
// exception from the initializer for guest-facing reflection.
func (v *VM) NewInstance(c *Class) (*Object, *Object) {
	if exc := v.EnsureInit(c); exc != nil {
		return nil, exc
	}
	return v.allocObject(c), nil
}

func (v *VM) NewObject(classDesc string) *Object {
	p := unsafe.StringData(classDesc)
	it := v.clsPtrCache[(uint64(uintptr(unsafe.Pointer(p)))*0x9e3779b97f4a7c15)>>58].Load()
	if it != nil && it.ptr == p && it.keyLen == len(classDesc) {
		return v.allocObject(it.cls)
	}
	return v.newObjectSlow(classDesc)
}

func (v *VM) newObjectSlow(classDesc string) *Object {
	c := v.ResolveClass(classDesc)
	if atomic.LoadInt32(&c.InitState) == 0 {
		v.EnsureInit(c)
		// Re-resolve once initialized so clsPtrCache caches it!
		_ = v.ResolveClass(classDesc)
	}
	return v.allocObject(c)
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
		cp = v.allocObject(self.Class)
		cp.CopyFieldsFrom(self)
	} else {
		cp = v.allocRaw(self.Class)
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
	o := v.allocRaw(sc)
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
	o := v.allocRaw(bc)
	o.arrLen = int32(len(cp))
	o.Data = cp
	return o
}

func (v *VM) NewArray(arrDesc string, length int) *Object {
	if length < 0 {
		length = 0
	}
	c := v.ResolveClass(arrDesc)
	return v.newArrayWithClass(c, length)
}

func (v *VM) newArrayWithClass(c *Class, length int) *Object {
	if length < 0 {
		length = 0
	}
	o := v.allocRaw(c)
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

func sameRuntimeType(a, b *Class) bool {
	return a == b || (a.Scope == b.Scope && a.LoaderObject() == b.LoaderObject() && a.Descriptor == b.Descriptor)
}

// EnsureStubClassExtends links an unresolved non-system stub class (or stub ancestor)
// to target strictly at class-link time before any instance layout is cached.
func (v *VM) EnsureStubClassExtends(sub, target *Class) bool {
	if sub == nil || target == nil || v.IsAssignableFrom(sub, target) {
		return sub != nil && target != nil
	}
	if (sub.IsHost && !sub.IsStub) || sub.IsArray || target.IsArray {
		return false
	}
	if isSystemFrameworkDescriptor(sub.Descriptor) {
		return false
	}
	if (target.AccessFlags & (dex.AccInterface | dex.AccFinal)) != 0 {
		return false
	}
	if target.Descriptor == "Ljava/lang/String;" || target.Descriptor == "Ljava/lang/Class;" {
		return false
	}
	v.mu.Lock()
	// Never mutate Super/layout once object slot layouts have been published for non-stub classes.
	if !sub.IsStub && sub.layout.Load() != nil {
		v.mu.Unlock()
		return false
	}
	var stubAnc *Class
	var path []*Class
	for cur := sub; cur != nil; cur = cur.Super {
		path = append(path, cur)
		if cur.IsStub && !isSystemFrameworkDescriptor(cur.Descriptor) && (cur.Super == nil || cur.Super.Descriptor == "Ljava/lang/Object;") {
			stubAnc = cur
			break
		}
	}
	if stubAnc == nil {
		v.mu.Unlock()
		return false
	}
	for cur := target; cur != nil; cur = cur.Super {
		if cur == stubAnc || cur == sub {
			v.mu.Unlock()
			return false
		}
	}
	stubAnc.Super = target
	stubAnc.SuperName = target.Descriptor
	for i := len(path) - 1; i >= 0; i-- {
		path[i].setSupers(nil)
		path[i].layout.Store(nil)
		path[i].clearPtrCache()
		path[i].ifaceCache.Clear()
	}
	atomic.AddUint32(&v.overrideGen, 1)
	v.mu.Unlock()
	v.linkSuper(sub)
	return v.IsAssignableFrom(sub, target)
}

func (v *VM) IsAssignableFrom(sub, super *Class) bool {
	if sub == nil || super == nil {
		return false
	}
	if sameRuntimeType(sub, super) {
		return true
	}
	if len(sub.Descriptor) == 1 || len(super.Descriptor) == 1 {
		return false
	}
	if super.Descriptor == "Ljava/lang/Object;" {
		return true
	}
	if sub.IsArray {
		if super.IsArray {
			return v.IsAssignableFrom(v.ResolveClassInScope(sub.Scope, sub.ElemType), v.ResolveClassInScope(super.Scope, super.ElemType))
		}
		return super.Descriptor == "Ljava/lang/Cloneable;" || super.Descriptor == "Ljava/io/Serializable;"
	}
	if super.IsArray {
		return false
	}
	subSups := sub.SupersSlice()
	if len(subSups) == 0 {
		v.linkSuper(sub)
		subSups = sub.SupersSlice()
	}
	if (super.AccessFlags&dex.AccInterface) == 0 && !super.IsHost && len(sub.Interfaces) == 0 {
		superSups := super.SupersSlice()
		if len(superSups) == 0 {
			v.linkSuper(super)
			superSups = super.SupersSlice()
		}
		d := len(superSups) - 1
		return d >= 0 && d < len(subSups) && subSups[d] == super
	}
	if (super.AccessFlags & dex.AccInterface) == 0 {
		superSups := super.SupersSlice()
		if len(superSups) == 0 {
			v.linkSuper(super)
			superSups = super.SupersSlice()
		}
		d := len(superSups) - 1
		if d >= 0 && d < len(subSups) && subSups[d] == super {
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
		if sameRuntimeType(c, super) {
			return true
		}
		cSups := c.SupersSlice()
		if len(cSups) == 0 {
			v.linkSuper(c)
			cSups = c.SupersSlice()
		}
		if len(cSups) >= 2 && walk(cSups[len(cSups)-2]) {
			return true
		}
		for _, iface := range c.Interfaces {
			if walk(v.ResolveClassInScope(c.Scope, iface)) {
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
	// Proxy classes are created on demand, like array classes. The locked
	// class map handles snapshot misses until the next bulk DEX load.
	v.mu.Lock()
	if cls := v.Classes[proxyDesc]; cls == nil || !cls.IsAnnotationProxy {
		cls = v.registerHostClassLocked(proxyDesc, "Ljava/lang/Object;", ann.Type, "Ljava/lang/annotation/Annotation;")
		cls.IsAnnotationProxy = true
	}
	v.mu.Unlock()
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
	if subAnn, ok := raw.(dex.Annotation); ok {
		return RefVal(v.NewAnnotationObject(subAnn))
	}
	return NullVal()
}

// LookupAnnotationDefault resolves the @dalvik.annotation.AnnotationDefault element value on an annotation interface.
func (v *VM) LookupAnnotationDefault(annType, elemName string) (any, bool) {
	if annType == "" || elemName == "" {
		return nil, false
	}
	annCls := v.ResolveClass(annType)
	if annCls == nil {
		return nil, false
	}
	for _, ca := range annCls.ParsedAnnotations {
		if ca.Type == "Ldalvik/annotation/AnnotationDefault;" && ca.Elements != nil {
			if defAnn, ok := ca.Elements["value"].(dex.Annotation); ok && defAnn.Elements != nil {
				if raw, exists := defAnn.Elements[elemName]; exists {
					return raw, true
				}
			}
		}
	}
	return nil, false
}

func (v *VM) LookupVirtual(cls *Class, name, desc string) *Method {
	if cls == nil {
		return nil
	}
	key := name + desc
	gen := atomic.LoadUint32(&v.overrideGen)
	cls.vtableMu.RLock()
	if cls.vtableGen == gen && cls.vtable != nil {
		if m, ok := cls.vtable[key]; ok {
			cls.vtableMu.RUnlock()
			return m
		}
	}
	cls.vtableMu.RUnlock()

	cacheAndReturn := func(m *Method) *Method {
		cls.vtableMu.Lock()
		if cls.vtableGen != gen || cls.vtable == nil {
			cls.vtable = make(map[string]*Method, 16)
			cls.vtableGen = gen
		}
		cls.vtable[key] = m
		cls.vtableMu.Unlock()
		return m
	}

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
				if defRaw, ok := v.LookupAnnotationDefault(ann.Type, name); ok {
					return v.annotationValToVM(defRaw, ret), nil
				}
				// Built-in Kotlin @Metadata standard defaults when R8 strips AnnotationDefault from kotlin.Metadata
				if ann.Type == "Lkotlin/Metadata;" && name == "k" && ret == "I" {
					return IntVal(1), nil
				}
				return v.annotationValToVM(nil, ret), nil
			},
		}
		m.initFastMeta()
		return cacheAndReturn(m)
	}
	if cls.SuperName == "Ljava/lang/reflect/Proxy;" && name != "<init>" && name != "getClass" && name != "notify" && name != "notifyAll" && name != "wait" {
		params, ret := ParseMethodParams(desc)
		var ifaceMethod *Method
		for _, iname := range cls.Interfaces {
			ic := v.ResolveClassInScope(cls.Scope, iname)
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
		return cacheAndReturn(m)
	}

	m := v.lookupVirtualUncached(cls, name, desc, key)
	return cacheAndReturn(m)
}

func (v *VM) lookupVirtualUncached(cls *Class, name, desc, key string) *Method {
	var abstractFallback *Method
	for cur := cls; cur != nil; cur = cur.Super {
		if len(cur.SupersSlice()) == 0 {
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
		if len(c.SupersSlice()) == 0 {
			v.linkSuper(c)
		}
		for _, iname := range c.Interfaces {
			ic := v.ResolveClassInScope(c.Scope, iname)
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
	return v.LookupDirectOrStaticInScope(nil, classDesc, name, desc)
}

func (v *VM) LookupDirectOrStaticInScope(scope *ClassScope, classDesc, name, desc string) *Method {
	return v.LookupDirectOrStaticOfClass(v.ResolveClassInScope(scope, classDesc), name, desc)
}

func (v *VM) LookupDirectOrStaticOfClass(cls *Class, name, desc string) *Method {
	if cls == nil {
		return nil
	}
	key := name + desc
	dKey := "\x00" + key
	gen := atomic.LoadUint32(&v.overrideGen)
	cls.vtableMu.RLock()
	if cls.vtableGen == gen && cls.vtable != nil {
		if m, ok := cls.vtable[dKey]; ok {
			cls.vtableMu.RUnlock()
			return m
		}
	}
	cls.vtableMu.RUnlock()
	m := v.lookupDirectOrStaticUncached(cls, name, desc, key)
	cls.vtableMu.Lock()
	if cls.vtableGen != gen || cls.vtable == nil {
		cls.vtable = make(map[string]*Method, 16)
		cls.vtableGen = gen
	}
	cls.vtable[dKey] = m
	cls.vtableMu.Unlock()
	return m
}

func (v *VM) lookupDirectOrStaticUncached(cls *Class, name, desc, key string) *Method {
	for cur := cls; cur != nil; cur = cur.Super {
		if len(cur.SupersSlice()) == 0 {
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
	return v.ResolveInstanceFieldKeyOfClass(v.ResolveClass(classDesc), name)
}

func (v *VM) ResolveInstanceFieldKeyOfClass(cls *Class, name string) string {
	for c := cls; c != nil; c = c.Super {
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
	return v.GetStaticFieldOfClass(v.ResolveClass(classDesc), name)
}

func (v *VM) GetStaticFieldOfClass(cls *Class, name string) Val {
	if cls == nil {
		return NullVal()
	}
	if atomic.LoadInt32(&cls.InitState) != classInitialized && v.EnsureInit(cls) != nil {
		return NullVal()
	}
	for cur := cls; cur != nil; cur = cur.Super {
		if len(cur.SupersSlice()) == 0 {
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
	v.SetStaticFieldOfClass(v.ResolveClass(classDesc), name, val)
}

func (v *VM) SetStaticFieldOfClass(cls *Class, name string, val Val) {
	if cls == nil {
		return
	}
	if atomic.LoadInt32(&cls.InitState) != classInitialized && v.EnsureInit(cls) != nil {
		return
	}
	for cur := cls; cur != nil; cur = cur.Super {
		if len(cur.SupersSlice()) == 0 {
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
	v.drainQueues(maxDelayMs, true)
}

// DrainBackgroundQueue lets a blocking guest call advance cooperative work
// without entering the main Looper in the middle of a Java callback.
func (v *VM) DrainBackgroundQueue() {
	v.drainQueues(0, false)
}

// Clear completed callbacks immediately. A burst of ready tasks can
// advance the head without copying the remaining queue on every pop.
func takeTask(q *[]PendingTask, head *int, now *time.Time, early int64) (func(), bool) {
	for i := *head; i < len(*q); i++ {
		t := (*q)[i]
		if t.DelayMs > early {
			if t.DueAt.IsZero() {
				continue
			}
			// No clock call for immediate tasks. Timers share one reading
			// per selection, refreshed after each guest callback.
			if now.IsZero() {
				*now = time.Now()
			}
			if t.DueAt.After(*now) {
				continue
			}
		}
		if i == *head {
			(*q)[i] = PendingTask{}
			*head = i + 1
			if *head == len(*q) {
				*q = (*q)[:0]
				*head = 0
			}
		} else {
			*q = slices.Delete(*q, i, i+1)
		}
		return t.Fn, true
	}
	return nil, false
}

func (v *VM) finishDrain() {
	v.drainDepth--
	if v.drainDepth != 0 {
		return
	}
	v.qMu.Lock()
	v.MainQueue = slices.Delete(v.MainQueue, 0, v.mainHead)
	v.mainHead = 0
	v.BgQueue = slices.Delete(v.BgQueue, 0, v.bgHead)
	v.bgHead = 0
	v.qMu.Unlock()
}

func (v *VM) drainQueues(maxDelayMs int64, includeMain bool) {
	v.LockGIL()
	defer v.UnlockGIL()
	if v.drainDepth >= 2 {
		return
	}
	v.drainDepth++
	defer v.finishDrain()
	yields := 0
	for iter := 0; iter < 500; iter++ {
		var now time.Time
		var task func()
		var found, isMain bool
		v.qMu.Lock()
		if includeMain {
			task, found = takeTask(&v.MainQueue, &v.mainHead, &now, 0)
			isMain = found
		}
		if !found {
			task, found = takeTask(&v.BgQueue, &v.bgHead, &now, 0)
		}
		if !found && maxDelayMs > 0 {
			if includeMain {
				task, found = takeTask(&v.MainQueue, &v.mainHead, &now, maxDelayMs)
				isMain = found
			}
			if !found {
				task, found = takeTask(&v.BgQueue, &v.bgHead, &now, maxDelayMs)
			}
		}
		v.qMu.Unlock()
		if !found {
			if atomic.LoadInt32(&v.runnableBg) > 0 && yields < 120 {
				yields++
				v.YieldGIL(func() { time.Sleep(2 * time.Millisecond) })
				continue
			}
			break
		}
		if task != nil {
			if isMain && v.OnMainTask != nil {
				v.OnMainTask(task)
			} else {
				task()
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
	m := v.LookupDirectOrStatic(classDesc, name, desc)
	if m == nil {
		if exc := v.EnsureInit(v.ResolveClass(classDesc)); exc != nil {
			return NullVal(), exc
		}
		v.logMissing(classDesc, name, desc)
		return defaultRetVal(desc), nil
	}
	if exc := v.EnsureInit(m.Class); exc != nil {
		return NullVal(), exc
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

// defaultMissingRetVal provides safe empty values ("" / T[0] / empty JSONObject) strictly when an
// unimplemented method target belongs to a non-host guest class (e.g. an unbundled Play dynamic
// feature split or missing codegen stub), while preserving NullVal() for all host framework classes.
func isSystemFrameworkDescriptor(desc string) bool {
	for _, pfx := range []string{
		"Ljava/", "Ljavax/", "Landroid/", "Ldalvik/", "Lsun/", "Ljdk/",
		"Lorg/json/", "Lorg/xml/", "Lorg/w3c/", "Lorg/apache/http/",
	} {
		if strings.HasPrefix(desc, pfx) {
			return true
		}
	}
	return false
}

func (v *VM) DefaultMissingMethodRet(m *Method) Val {
	if m == nil || m.Class == nil {
		return NullVal()
	}
	return v.defaultMissingRetVal(m.Class.Scope, m.Class.Descriptor, m.Descriptor)
}

func (v *VM) defaultMissingRetVal(scope *ClassScope, classDesc, methodDesc string) Val {
	cls := v.ResolveClassInScope(scope, classDesc)
	if cls == nil || isSystemFrameworkDescriptor(classDesc) || (cls.IsHost && !cls.IsStub) {
		return defaultRetVal(methodDesc)
	}
	_, ret := ParseMethodParams(methodDesc)
	switch {
	case ret == "D":
		return DoubleVal(0)
	case ret == "F":
		return FloatVal(0)
	case ret == "Ljava/lang/String;" || ret == "Ljava/lang/CharSequence;":
		return RefVal(v.NewString(""))
	case strings.HasPrefix(ret, "["):
		return RefVal(v.NewArray(ret, 0))
	case ret == "Lorg/json/JSONObject;":
		obj := v.NewObject("Lorg/json/JSONObject;")
		_, _ = v.CallVirtual(obj, "<init>", "()V")
		return RefVal(obj)
	case ret == "Ljava/util/Set;" || ret == "Landroid/util/ArraySet;":
		obj := v.NewObject(ret)
		if ret == "Ljava/util/Set;" {
			obj = v.NewObject("Ljava/util/HashSet;")
		}
		_, _ = v.CallVirtual(obj, "<init>", "()V")
		return RefVal(obj)
	case ret == "Landroid/util/ArrayMap;":
		obj := v.NewObject("Landroid/util/ArrayMap;")
		_, _ = v.CallVirtual(obj, "<init>", "()V")
		return RefVal(obj)
	case ret == "Ljava/util/List;" || ret == "Ljava/util/Collection;" || ret == "Ljava/lang/Iterable;":
		obj := v.NewObject("Ljava/util/ArrayList;")
		_, _ = v.CallVirtual(obj, "<init>", "()V")
		return RefVal(obj)
	case ret == "Ljava/util/Map;":
		obj := v.NewObject("Ljava/util/HashMap;")
		_, _ = v.CallVirtual(obj, "<init>", "()V")
		return RefVal(obj)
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
