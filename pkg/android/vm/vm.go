package vm

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/cpu/dalvikcpp"
)

type PendingTask struct {
	DelayMs int64
	DueAt   time.Time
	Fn      func()
}

type VM struct {
	mu           sync.RWMutex
	Classes      map[string]*Class
	DexFiles     []*dex.File
	nextObjID    uint64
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
	// Applied to both host and DEX classes (allows hooking okhttp3, etc.)
	Overrides map[string]map[string]NativeFunc

	// Cooperative queues for Handler/Looper/Thread execution (safe for single-threaded Wasm too)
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

	// NativeFallback handles DEX ACC_NATIVE methods without a Go override (e.g. ARM64 ELF JNI).
	NativeFallback func(m *Method, self *Object, args []Val) (Val, *Object)
	// OnMainTask wraps every MainQueue task execution so the runtime can ensure main-thread identity.
	OnMainTask func(fn func())

	LogFunc       func(msg string)
	MissingLogged map[string]bool
	missMu        sync.Mutex
}

func New() *VM {
	v := &VM{
		Classes:       make(map[string]*Class),
		Overrides:     make(map[string]map[string]NativeFunc),
		MissingLogged: make(map[string]bool),
		MaxSteps:      200_000_000,
		Done:          make(chan struct{}),
		monitors:      make(map[uint64]*objMonitor),
	}
	// Register primitive pseudo-classes
	for _, p := range []string{"Z", "B", "S", "C", "I", "J", "F", "D", "V"} {
		v.Classes[p] = &Class{
			Descriptor:   p,
			IsHost:       true,
			IsPrimitive:  true,
			InitState:    2,
			StaticFields: make(map[string]Val),
			FieldDefs:    make(map[string]*Field),
			Methods:      make(map[string]*Method),
		}
	}
	// Ensure java/lang/Object & java/lang/Class & java/lang/String exist early
	v.RegisterHostClass("Ljava/lang/Object;", "")
	v.RegisterHostClass("Ljava/lang/Class;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/lang/String;", "Ljava/lang/Object;")
	v.RegisterHostClass("Ljava/lang/Throwable;", "Ljava/lang/Object;")
	return v
}

func (v *VM) Log(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if v.LogFunc != nil {
		v.LogFunc(msg)
	} else {
		fmt.Println(msg)
	}
}

func (v *VM) NextID() uint64 {
	return atomic.AddUint64(&v.nextObjID, 1)
}

func (v *VM) LoadDex(f *dex.File) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.DexFiles = append(v.DexFiles, f)
	for _, cd := range f.Classes {
		cls := &Class{
			Descriptor:        cd.Descriptor,
			AccessFlags:       cd.AccessFlags,
			SuperName:         cd.SuperClass,
			Interfaces:        cd.Interfaces,
			Annotations:       cd.Annotations,
			ParsedAnnotations: cd.ParsedAnnotations,
			StaticFields:      make(map[string]Val),
			FieldDefs:         make(map[string]*Field),
			Methods:           make(map[string]*Method),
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
				cls.Methods[key] = m
				cls.MethodList = append(cls.MethodList, m)
			}
		}
		addMethods(cd.DirectMethods)
		addMethods(cd.VirtualMethods)
		// Don't overwrite an explicitly registered host class unless it's a DEX class
		if existing, ok := v.Classes[cd.Descriptor]; ok && existing.IsHost {
			// Merge DEX methods that aren't host-overridden (rare, e.g. androidx/okhttp)
			continue
		}
		v.Classes[cd.Descriptor] = cls
	}
}

func (v *VM) RegisterHostInterface(desc string, superIfaces ...string) *Class {
	c := v.RegisterHostClass(desc, "Ljava/lang/Object;", superIfaces...)
	c.AccessFlags |= 0x0601 // ACC_PUBLIC | ACC_INTERFACE | ACC_ABSTRACT
	return c
}

func (v *VM) RegisterHostClass(desc, superDesc string, ifaces ...string) *Class {
	v.mu.Lock()
	defer v.mu.Unlock()
	if c, ok := v.Classes[desc]; ok {
		if superDesc != "" && (c.SuperName == "" || (c.SuperName == "Ljava/lang/Object;" && superDesc != "Ljava/lang/Object;")) {
			c.SuperName = superDesc
			c.Super = nil
		}
		if len(ifaces) > 0 {
			c.Interfaces = append(c.Interfaces, ifaces...)
		}
		c.IsHost = true
		return c
	}
	c := &Class{
		Descriptor:   desc,
		SuperName:    superDesc,
		Interfaces:   ifaces,
		IsHost:       true,
		InitState:    2,
		StaticFields: make(map[string]Val),
		FieldDefs:    make(map[string]*Field),
		Methods:      make(map[string]*Method),
	}
	v.Classes[desc] = c
	return c
}

// RegisterNative registers a Go implementation for a method on a host class or as an override on a DEX class.
// If desc is empty (""), matches ANY signature for that method name on the class!
func (v *VM) RegisterNative(classDesc, name, methodDesc string, fn NativeFunc) {
	v.mu.Lock()
	defer v.mu.Unlock()
	cls, ok := v.Classes[classDesc]
	if !ok {
		cls = &Class{
			Descriptor:   classDesc,
			SuperName:    "Ljava/lang/Object;",
			IsHost:       true,
			InitState:    2,
			StaticFields: make(map[string]Val),
			FieldDefs:    make(map[string]*Field),
			Methods:      make(map[string]*Method),
		}
		v.Classes[classDesc] = cls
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
	cls.Methods[key] = m
	cls.MethodList = append(cls.MethodList, m)
	if v.Overrides[classDesc] == nil {
		v.Overrides[classDesc] = make(map[string]NativeFunc)
	}
	v.Overrides[classDesc][key] = fn
}

// RegisterOverride hooks a single method on a DEX class without preventing LoadDex from loading the class.
func (v *VM) RegisterOverride(classDesc, name, methodDesc string, fn NativeFunc) {
	v.mu.Lock()
	defer v.mu.Unlock()
	key := name + methodDesc
	if v.Overrides[classDesc] == nil {
		v.Overrides[classDesc] = make(map[string]NativeFunc)
	}
	v.Overrides[classDesc][key] = fn
}

// RegisterStaticField sets a static field value on a host class.
func (v *VM) RegisterStaticField(classDesc, fieldName, fieldType string, val Val) {
	cls := v.ResolveClass(classDesc)
	v.mu.Lock()
	defer v.mu.Unlock()
	cls.StaticFields[fieldName] = val
	if _, ok := cls.FieldDefs[fieldName]; !ok {
		f := &Field{Class: cls, Name: fieldName, Type: fieldType, AccessFlags: dex.AccPublic | dex.AccStatic}
		cls.FieldDefs[fieldName] = f
		cls.FieldOrder = append(cls.FieldOrder, f)
	}
}

func (v *VM) HasClass(desc string) bool {
	if strings.HasPrefix(desc, "[") || len(desc) == 1 {
		return true
	}
	v.mu.RLock()
	_, ok := v.Classes[desc]
	v.mu.RUnlock()
	return ok
}

func (v *VM) ResolveClass(desc string) *Class {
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
			Descriptor:   desc,
			SuperName:    "Ljava/lang/Object;",
			IsHost:       true,
			IsArray:      true,
			ElemType:     desc[1:],
			InitState:    2,
			StaticFields: make(map[string]Val),
			FieldDefs:    make(map[string]*Field),
			Methods:      make(map[string]*Method),
		}
	} else {
		// Auto-stub unknown framework class; infer standard Throwable superclasses for *Exception / *Error
		superName := "Ljava/lang/Object;"
		if desc == "Ljava/lang/Exception;" || desc == "Ljava/lang/Error;" {
			superName = "Ljava/lang/Throwable;"
		} else if desc == "Ljava/lang/RuntimeException;" {
			superName = "Ljava/lang/Exception;"
		} else if strings.HasSuffix(desc, "Exception;") {
			superName = "Ljava/lang/RuntimeException;"
		} else if strings.HasSuffix(desc, "Error;") {
			superName = "Ljava/lang/Error;"
		}
		c = &Class{
			Descriptor:   desc,
			SuperName:    superName,
			IsHost:       true,
			InitState:    2,
			StaticFields: make(map[string]Val),
			FieldDefs:    make(map[string]*Field),
			Methods:      make(map[string]*Method),
		}
	}
	v.Classes[desc] = c
	v.mu.Unlock()
	v.linkSuper(c)
	return c
}

func (v *VM) linkSuper(c *Class) {
	if c == nil || c.Super != nil || c.SuperName == "" || c.SuperName == c.Descriptor || c.Descriptor == "Ljava/lang/Object;" {
		return
	}
	c.Super = v.ResolveClass(c.SuperName)
}

func (v *VM) EnsureInit(c *Class) *Object {
	if c == nil || c.InitState >= 1 {
		return nil
	}
	v.linkSuper(c)
	c.InitState = 1
	if c.Super != nil {
		if exc := v.EnsureInit(c.Super); exc != nil {
			c.InitState = 2
			return exc
		}
	}
	// Populate static field initializers from DEX encoded_array
	for _, f := range c.FieldOrder {
		if (f.AccessFlags&dex.AccStatic) != 0 && f.StaticVal != nil {
			switch sv := f.StaticVal.(type) {
			case int64:
				c.StaticFields[f.Name] = Val{I: sv}
			case float64:
				if f.Type == "F" {
					c.StaticFields[f.Name] = FloatVal(float32(sv))
				} else {
					c.StaticFields[f.Name] = DoubleVal(sv)
				}
			case string:
				c.StaticFields[f.Name] = RefVal(v.NewString(sv))
			case dex.TypeRef:
				c.StaticFields[f.Name] = RefVal(v.ClassObject(v.ResolveClass(string(sv))))
			}
		}
	}
	if clinit, ok := c.Methods["<clinit>()V"]; ok {
		_, exc := v.ExecMethod(clinit, nil, nil)
		c.InitState = 2
		if exc != nil {
			v.Log("[clinit-exc] %s.<clinit>: %s", c.Descriptor, v.GoString(exc))
		}
		return exc
	}
	c.InitState = 2
	return nil
}

func (v *VM) ClassObject(c *Class) *Object {
	if c == nil {
		return nil
	}
	if c.ClassObj != nil {
		return c.ClassObj
	}
	obj := &Object{
		ID:     v.NextID(),
		Class:  v.ResolveClass("Ljava/lang/Class;"),
		Fields: make(map[string]Val),
		Data:   c,
	}
	c.ClassObj = obj
	return obj
}

func (v *VM) NewObject(classDesc string) *Object {
	c := v.ResolveClass(classDesc)
	v.EnsureInit(c)
	return &Object{
		ID:     v.NextID(),
		Class:  c,
		Fields: make(map[string]Val),
	}
}

func (v *VM) NewObjectWithData(classDesc string, data any) *Object {
	o := v.NewObject(classDesc)
	o.Data = data
	return o
}

func (v *VM) NewString(s string) *Object {
	return &Object{
		ID:    v.NextID(),
		Class: v.ResolveClass("Ljava/lang/String;"),
		Data:  s,
	}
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
	// Call Java toString() if available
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
	return &Object{
		ID:      v.NextID(),
		Class:   v.ResolveClass("[B"),
		ArrLen:  len(cp),
		ArrByte: cp,
	}
}

func (v *VM) NewArray(arrDesc string, length int) *Object {
	if length < 0 {
		length = 0
	}
	c := v.ResolveClass(arrDesc)
	o := &Object{
		ID:     v.NextID(),
		Class:  c,
		ArrLen: length,
	}
	switch c.ElemType {
	case "B":
		o.ArrByte = make([]byte, length)
	case "Z", "S", "C", "I", "J", "F", "D":
		o.ArrInt = make([]int64, length)
	default:
		o.ArrRef = make([]*Object, length)
	}
	return o
}

func (v *VM) NewThrowable(classDesc, msg string) *Object {
	o := v.NewObject(classDesc)
	o.SetField("detailMessage", RefVal(v.NewString(msg)))
	return o
}

// FormatException returns a human-readable diagnostic summary including exception
// class, detail message, cause (if any), and top Dalvik stack trace frames.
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
	if sub.Descriptor == super.Descriptor || super.Descriptor == "Ljava/lang/Object;" {
		return true
	}
	if sub.IsArray && super.IsArray {
		return v.IsAssignableFrom(v.ResolveClass(sub.ElemType), v.ResolveClass(super.ElemType))
	}
	visited := make(map[string]bool)
	var walk func(c *Class) bool
	walk = func(c *Class) bool {
		if c == nil || visited[c.Descriptor] {
			return false
		}
		visited[c.Descriptor] = true
		if c.Descriptor == super.Descriptor {
			return true
		}
		v.linkSuper(c)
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
	return walk(sub)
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
			for i, it := range sl {
				s, _ := it.(string)
				arr.ArrRef[i] = v.NewString(s)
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
				if len(elemType) == 1 {
					arr.ArrInt[i] = ev.I
				} else {
					arr.ArrRef[i] = ev.Ref
				}
			}
			return RefVal(arr)
		}
		return RefVal(v.NewArray(retType, 0))
	}
	return NullVal()
}

func (v *VM) LookupVirtual(cls *Class, name, desc string) *Method {
	key := name + desc
	if cls != nil && cls.IsAnnotationProxy && name != "<init>" && name != "getClass" {
		params, ret := ParseMethodParams(desc)
		return &Method{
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
	}
	if cls != nil && cls.SuperName == "Ljava/lang/reflect/Proxy;" && name != "<init>" && name != "getClass" && name != "notify" && name != "notifyAll" && name != "wait" {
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
		return &Method{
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
					for i, a := range args {
						pt := "Ljava/lang/Object;"
						if i < len(params) {
							pt = params[i]
						}
						arr.ArrRef[i] = BoxValue(v, pt, a)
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
	}
	var abstractFallback *Method
	for cur := cls; cur != nil; cur = cur.Super {
		v.linkSuper(cur)
		if ov, ok := v.Overrides[cur.Descriptor]; ok {
			if fn, ok2 := ov[key]; ok2 {
				params, ret := ParseMethodParams(desc)
				return &Method{Class: cur, Name: name, Descriptor: desc, Params: params, ReturnType: ret, Native: fn}
			}
			if fn, ok2 := ov[name]; ok2 {
				params, ret := ParseMethodParams(desc)
				return &Method{Class: cur, Name: name, Descriptor: desc, Params: params, ReturnType: ret, Native: fn}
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
	// Check interface default methods
	visited := make(map[string]bool)
	var walkIfaces func(*Class) *Method
	walkIfaces = func(c *Class) *Method {
		if c == nil || visited[c.Descriptor] {
			return nil
		}
		visited[c.Descriptor] = true
		v.linkSuper(c)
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
		v.linkSuper(cur)
		if ov, ok := v.Overrides[cur.Descriptor]; ok {
			if fn, ok2 := ov[key]; ok2 {
				params, ret := ParseMethodParams(desc)
				return &Method{Class: cur, Name: name, Descriptor: desc, Params: params, ReturnType: ret, Native: fn}
			}
			if fn, ok2 := ov[name]; ok2 {
				params, ret := ParseMethodParams(desc)
				return &Method{Class: cur, Name: name, Descriptor: desc, Params: params, ReturnType: ret, Native: fn}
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

// ResolveInstanceFieldKey resolves the storage key for an instance field referenced via (classDesc, name).
// DEX-declared fields are qualified by their actual declaring class descriptor so private/shadowed fields
// in subclasses never overwrite superclass fields with the same obfuscated name.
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
	v.EnsureInit(cls)
	for cur := cls; cur != nil; cur = cur.Super {
		v.linkSuper(cur)
		if val, ok := cur.StaticFields[name]; ok {
			return val
		}
		if _, ok := cur.FieldDefs[name]; ok {
			return cur.StaticFields[name]
		}
	}
	return NullVal()
}

func (v *VM) SetStaticField(classDesc, name string, val Val) {
	cls := v.ResolveClass(classDesc)
	v.EnsureInit(cls)
	for cur := cls; cur != nil; cur = cur.Super {
		v.linkSuper(cur)
		if _, ok := cur.FieldDefs[name]; ok {
			cur.StaticFields[name] = val
			return
		}
	}
	cls.StaticFields[name] = val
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

// DrainQueues cooperatively drains immediate, wall-clock-due, and short-delay tasks on MainQueue and BgQueue,
// and yields the GIL so any runnable background Java threads can make progress until they complete or block.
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
		// 1. Immediate or wall-clock-due MainQueue tasks
		for i, t := range v.MainQueue {
			if t.DelayMs <= 0 || (!t.DueAt.IsZero() && !now.Before(t.DueAt)) {
				tk := t
				v.MainQueue = append(v.MainQueue[:i], v.MainQueue[i+1:]...)
				task = &tk
				isMain = true
				break
			}
		}
		// 2. Immediate or wall-clock-due BgQueue tasks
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
		// 3. Short-delay tasks (<= maxDelayMs)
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
