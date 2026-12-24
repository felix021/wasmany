package vm

import (
	"strings"
	"sync"
	"sync/atomic"

	"github.com/felix021/wasmany/pkg/android/dex"
)

// ClassScope isolates dynamically loaded classes for a non-bootstrap ClassLoader
// while delegating unresolved types up its parent hierarchy to the VM's shared
// bootstrap/app namespace (represented by a nil *ClassScope).
type ClassScope struct {
	mu          sync.RWMutex
	parent      *ClassScope
	owner       *Object
	delegateApp bool
	customLoad  bool
	defined     map[string]*Class
	loaded      map[string]*Class
	dexCaches   map[*dex.File]*dexCache

	resolvingMu sync.Mutex
	resolving   map[scopedResolveKey]bool
}

type scopedResolveKey struct {
	gid  int64
	desc string
}

func NewClassScope(owner *Object, parent *ClassScope, delegateApp, customLoad bool) *ClassScope {
	return &ClassScope{
		parent:      parent,
		owner:       owner,
		delegateApp: delegateApp,
		customLoad:  customLoad,
		defined:     make(map[string]*Class),
		loaded:      make(map[string]*Class),
		dexCaches:   make(map[*dex.File]*dexCache),
	}
}

func (s *ClassScope) Owner() *Object {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	o := s.owner
	s.mu.RUnlock()
	return o
}

func (s *ClassScope) BindOwner(owner *Object, parent *ClassScope, delegateApp, customLoad bool) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.owner == nil && owner != nil {
		s.owner = owner
		s.parent = parent
		s.delegateApp = delegateApp
		s.customLoad = customLoad
		for _, c := range s.defined {
			if !c.HasLoader() {
				c.SetLoader(owner)
			} else if c.LoaderObject() == nil {
				c.SetLoader(owner)
			}
		}
	}
	s.mu.Unlock()
}

func (s *ClassScope) RecordLoaded(c *Class) {
	if s == nil || c == nil || c.Descriptor == "" {
		return
	}
	s.mu.Lock()
	s.loaded[c.Descriptor] = c
	s.mu.Unlock()
}

func (s *ClassScope) LookupDefined(desc string) *Class {
	if s == nil || desc == "" {
		return nil
	}
	s.mu.RLock()
	c := s.defined[desc]
	s.mu.RUnlock()
	if c != nil && c.IsStub {
		return nil
	}
	return c
}

func (s *ClassScope) getDexCache(f *dex.File) *dexCache {
	if f == nil {
		return nil
	}
	s.mu.RLock()
	dc := s.dexCaches[f]
	s.mu.RUnlock()
	if dc != nil {
		return dc
	}
	s.mu.Lock()
	if dc = s.dexCaches[f]; dc == nil {
		dc = newScopedDexCache(f, s)
		if s.dexCaches == nil {
			s.dexCaches = make(map[*dex.File]*dexCache, 2)
		}
		s.dexCaches[f] = dc
	}
	s.mu.Unlock()
	return dc
}

func (s *ClassScope) enterCustomResolve(desc string) bool {
	key := scopedResolveKey{gid: curGoroutineID(), desc: desc}
	s.resolvingMu.Lock()
	defer s.resolvingMu.Unlock()
	if s.resolving[key] {
		return false
	}
	if s.resolving == nil {
		s.resolving = make(map[scopedResolveKey]bool, 2)
	}
	s.resolving[key] = true
	return true
}

func (s *ClassScope) leaveCustomResolve(desc string) {
	key := scopedResolveKey{gid: curGoroutineID(), desc: desc}
	s.resolvingMu.Lock()
	delete(s.resolving, key)
	s.resolvingMu.Unlock()
}

// LoadDexInScope registers DEX files inside scope without touching the VM's
// global class table or rebuilding the global class snapshot. When scope is nil,
// it behaves identically to LoadDexClasspath / BatchLoadDex.
func (v *VM) LoadDexInScope(scope *ClassScope, files []*dex.File, keepExisting bool) []*Class {
	if len(files) == 0 {
		return nil
	}
	if scope == nil {
		return v.batchLoadDex(files, keepExisting)
	}

	scope.mu.Lock()
	owner := scope.owner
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
		for _, cd := range f.Classes {
			if existing := scope.defined[cd.Descriptor]; existing != nil && !existing.IsStub && keepExisting {
				continue
			}
			cls := buildClassFromDef(cd)
			cls.Scope = scope
			cls.SetLoader(owner)
			if existing, ok := scope.defined[cd.Descriptor]; ok && existing.IsStub {
				upgradeStubClass(existing, cls)
				existing.Scope = scope
				existing.SetLoader(owner)
				upgraded[existing] = true
				cls = existing
				loaded = append(loaded, cls)
				continue
			}
			if globalStub := v.claimGlobalPlaceholder(cd.Descriptor); globalStub != nil {
				upgradeStubClass(globalStub, cls)
				globalStub.Scope = scope
				globalStub.SetLoader(owner)
				scope.defined[cd.Descriptor] = globalStub
				upgraded[globalStub] = true
				loaded = append(loaded, globalStub)
				continue
			}
			scope.defined[cd.Descriptor] = cls
			loaded = append(loaded, cls)
		}
		f.Classes = nil
		if f.LiveBacking == nil {
			f.Data = nil
		}
	}
	var all []*Class
	if len(upgraded) > 0 {
		all = make([]*Class, 0, len(scope.defined))
		for _, c := range scope.defined {
			all = append(all, c)
		}
	}
	scope.mu.Unlock()
	atomic.AddUint32(&v.overrideGen, 1)

	defined := loaded[:len(loaded):len(loaded)]
	for _, c := range all {
		sups := c.SupersSlice()
		if c.IsHost || len(sups) == 0 {
			continue
		}
		for _, sup := range sups {
			if upgraded[sup] {
				v.mu.Lock()
				c.Super = nil
				c.setSupers(nil)
				v.mu.Unlock()
				c.layout.Store(nil)
				c.clearPtrCache()
				loaded = append(loaded, c)
				break
			}
		}
	}

	for _, cls := range loaded {
		if cls.SuperName != "" && cls.SuperName != cls.Descriptor && cls.SuperName != "Ljava/lang/Object;" {
			if v.findDefinedClassNoCustom(scope, cls.SuperName) == nil {
				continue
			}
		}
		v.linkSuper(cls)
		cls.ensureLayout()
	}
	return defined
}

func buildClassFromDef(cd *dex.ClassDef) *Class {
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
	return cls
}

func upgradeStubClass(existing, cls *Class) {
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
}

// FindBootstrapClass looks up only host/framework classes (never app DEX classes).
func (v *VM) FindBootstrapClass(desc string) *Class {
	element := strings.TrimLeft(desc, "[")
	if len(desc)-len(element) > 255 || element == "" {
		return nil
	}
	if len(element) == 1 {
		if !strings.Contains("BCDFIJSZV", element) || element == "V" && element != desc {
			return nil
		}
		return v.ResolveClass(desc)
	}
	v.mu.RLock()
	c := v.Classes[element]
	ok := c != nil && c.IsHost && (!c.IsStub || len(c.Methods) != 0 || len(c.FieldDefs) != 0)
	v.mu.RUnlock()
	if !ok {
		return nil
	}
	return v.ResolveClass(desc)
}

func (v *VM) findDefinedClassNoCustom(scope *ClassScope, desc string) *Class {
	if scope == nil {
		return v.FindDefinedClass(desc)
	}
	element := strings.TrimLeft(desc, "[")
	if len(desc)-len(element) > 255 || element == "" {
		return nil
	}
	if len(element) == 1 {
		if !strings.Contains("BCDFIJSZV", element) || element == "V" && element != desc {
			return nil
		}
		return v.ResolveClass(desc)
	}
	if element != desc {
		elemCls := v.findDefinedClassNoCustom(scope, element)
		if elemCls == nil {
			return nil
		}
		return v.resolveScopedArrayClass(elemCls, desc)
	}

	scope.mu.RLock()
	if c := scope.loaded[desc]; c != nil {
		scope.mu.RUnlock()
		return c
	}
	parent := scope.parent
	delegateApp := scope.delegateApp
	own := scope.defined[desc]
	scope.mu.RUnlock()

	var found *Class
	if parent != nil {
		found = v.findDefinedClassNoCustom(parent, desc)
	} else if delegateApp {
		found = v.FindDefinedClass(desc)
	} else {
		found = v.FindBootstrapClass(desc)
	}
	if found == nil && own != nil && !own.IsStub {
		found = own
	}
	if found != nil {
		scope.RecordLoaded(found)
		v.linkSuper(found)
	}
	return found
}

// FindDefinedClassInScope performs strict class resolution within scope without
// creating auto-stubbed placeholders.
func (v *VM) FindDefinedClassInScope(scope *ClassScope, desc string) *Class {
	if scope == nil {
		return v.FindDefinedClass(desc)
	}
	element := strings.TrimLeft(desc, "[")
	if len(desc)-len(element) > 255 || element == "" {
		return nil
	}
	if len(element) == 1 {
		if !strings.Contains("BCDFIJSZV", element) || element == "V" && element != desc {
			return nil
		}
		return v.ResolveClass(desc)
	}
	if element != desc {
		elemCls := v.FindDefinedClassInScope(scope, element)
		if elemCls == nil {
			return nil
		}
		return v.resolveScopedArrayClass(elemCls, desc)
	}

	scope.mu.RLock()
	if c := scope.loaded[desc]; c != nil {
		scope.mu.RUnlock()
		return c
	}
	customLoad := scope.customLoad
	owner := scope.owner
	scope.mu.RUnlock()

	if customLoad && owner != nil && scope.enterCustomResolve(desc) {
		res, exc := v.CallVirtual(owner, "loadClass", "(Ljava/lang/String;)Ljava/lang/Class;", RefVal(v.NewString(DescriptorToClassName(desc))))
		scope.leaveCustomResolve(desc)
		if exc == nil && res.Ref != nil {
			if loaded, _ := res.Ref.Data.(*Class); loaded != nil && loaded.Descriptor == desc {
				scope.RecordLoaded(loaded)
				v.linkSuper(loaded)
				return loaded
			}
		}
	}
	return v.findDefinedClassNoCustom(scope, desc)
}

func (v *VM) resolveScopedArrayClass(elemCls *Class, arrDesc string) *Class {
	if elemCls == nil || elemCls.Scope == nil {
		return v.ResolveClass(arrDesc)
	}
	s := elemCls.Scope
	s.mu.RLock()
	c := s.loaded[arrDesc]
	s.mu.RUnlock()
	if c != nil {
		return c
	}
	s.mu.Lock()
	if c = s.loaded[arrDesc]; c == nil {
		c = &Class{
			Descriptor: arrDesc,
			SuperName:  "Ljava/lang/Object;",
			Scope:      s,
			IsHost:     true,
			IsStub:     true,
			IsArray:    true,
			ElemType:   arrDesc[1:],
			InitState:  classInitialized,
			FieldDefs:  make(map[string]*Field),
			Methods:    make(map[string]*Method),
		}
		if elemCls.HasLoader() {
			c.SetLoader(elemCls.LoaderObject())
		}
		s.loaded[arrDesc] = c
	}
	s.mu.Unlock()
	v.linkSuper(c)
	c.ensureLayout()
	return c
}

// ResolveClassInScope resolves desc using scope's loader namespace, falling back
// to shared host/framework stubs only when undefined in both scope and ancestors.
func (v *VM) ResolveClassInScope(scope *ClassScope, desc string) *Class {
	if scope == nil {
		return v.ResolveClass(desc)
	}
	scope.mu.RLock()
	cached := scope.loaded[desc]
	scope.mu.RUnlock()
	if cached != nil {
		if len(cached.SupersSlice()) == 0 {
			v.linkSuper(cached)
		}
		return cached
	}
	if strings.HasPrefix(desc, "[") {
		element := strings.TrimLeft(desc, "[")
		if len(element) == 1 {
			return v.ResolveClass(desc)
		}
		elemCls := v.ResolveClassInScope(scope, element)
		return v.resolveScopedArrayClass(elemCls, desc)
	}
	if defined := v.FindDefinedClassInScope(scope, desc); defined != nil {
		return defined
	}
	return v.ResolveClass(desc)
}

func (v *VM) claimGlobalPlaceholder(desc string) *Class {
	v.mu.Lock()
	defer v.mu.Unlock()
	c := v.Classes[desc]
	if c != nil && c.IsStub && len(c.Methods) == 0 && len(c.FieldDefs) == 0 {
		delete(v.Classes, desc)
		v.clearClassPointerCache()
		if snap := v.classSnap.Load(); snap != nil && snap.lookup(desc) != nil {
			v.publishClassSnapshotLocked()
		}
		return c
	}
	return nil
}

func (v *VM) CallerClass() *Class {
	gid := curGoroutineID()
	v.callerMu.RLock()
	c := v.callerClasses[gid]
	v.callerMu.RUnlock()
	return c
}

func (v *VM) callWithCaller(target, caller *Method, receiver *Object, args []Val) (Val, *Object) {
	if caller == nil || caller.Class == nil {
		return target.Native(v, receiver, args)
	}
	gid := curGoroutineID()
	v.callerMu.Lock()
	if v.callerClasses == nil {
		v.callerClasses = make(map[int64]*Class, 4)
	}
	prev, had := v.callerClasses[gid]
	v.callerClasses[gid] = caller.Class
	v.callerMu.Unlock()
	defer func() {
		v.callerMu.Lock()
		if had {
			v.callerClasses[gid] = prev
		} else {
			delete(v.callerClasses, gid)
		}
		v.callerMu.Unlock()
	}()
	return target.Native(v, receiver, args)
}

// FindDeclaredMemberClasses returns all direct member classes declared inside c
// when Dalvik MemberClasses metadata is absent.
func (v *VM) FindDeclaredMemberClasses(c *Class) []*Class {
	if c == nil || !strings.HasPrefix(c.Descriptor, "L") || !strings.HasSuffix(c.Descriptor, ";") {
		return nil
	}
	prefix := c.Descriptor[:len(c.Descriptor)-1] + "$"
	seen := make(map[string]bool)
	var out []*Class
	check := func(cand *Class) {
		if cand == nil || (cand.IsStub && len(cand.Methods) == 0 && len(cand.FieldDefs) == 0) {
			return
		}
		if !strings.HasPrefix(cand.Descriptor, prefix) || !strings.HasSuffix(cand.Descriptor, ";") {
			return
		}
		rem := cand.Descriptor[len(prefix) : len(cand.Descriptor)-1]
		if rem == "" || strings.IndexByte(rem, '$') >= 0 {
			return
		}
		if rem[0] >= '0' && rem[0] <= '9' {
			return
		}
		if !seen[cand.Descriptor] {
			seen[cand.Descriptor] = true
			v.linkSuper(cand)
			out = append(out, cand)
		}
	}
	for s := c.Scope; s != nil; s = s.parent {
		s.mu.RLock()
		var cands []*Class
		for desc, cand := range s.defined {
			if strings.HasPrefix(desc, prefix) {
				cands = append(cands, cand)
			}
		}
		s.mu.RUnlock()
		for _, cand := range cands {
			check(cand)
		}
	}
	v.mu.RLock()
	var globalCands []*Class
	for desc, cand := range v.Classes {
		if strings.HasPrefix(desc, prefix) {
			globalCands = append(globalCands, cand)
		}
	}
	v.mu.RUnlock()
	for _, cand := range globalCands {
		check(cand)
	}
	return out
}
