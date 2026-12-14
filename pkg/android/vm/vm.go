package vm

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/felix021/wasmany/pkg/android/dex"
)

type PendingTask struct {
	DelayMs int64
	Fn      func()
}

type VM struct {
	mu           sync.RWMutex
	Classes      map[string]*Class
	DexFiles     []*dex.File
	nextObjID    uint64
	Steps        uint64
	MaxSteps     uint64
	TraceMethods bool

	// Native method overrides (classDesc -> methodKey -> NativeFunc)
	// Applied to both host and DEX classes (allows hooking okhttp3, etc.)
	Overrides map[string]map[string]NativeFunc

	// Cooperative queues for Handler/Looper/Thread execution (safe for single-threaded Wasm too)
	qMu       sync.Mutex
	MainQueue []PendingTask
	BgQueue   []PendingTask

	// NativeFallback handles DEX ACC_NATIVE methods without a Go override (e.g. ARM64 ELF JNI).
	NativeFallback func(m *Method, self *Object, args []Val) (Val, *Object)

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
			Descriptor:   cd.Descriptor,
			AccessFlags:  cd.AccessFlags,
			SuperName:    cd.SuperClass,
			Interfaces:   cd.Interfaces,
			Annotations:  cd.Annotations,
			StaticFields: make(map[string]Val),
			FieldDefs:    make(map[string]*Field),
			Methods:      make(map[string]*Method),
		}
		for _, sf := range cd.StaticFields {
			fld := &Field{
				Class:       cls,
				Name:        sf.ID.Name,
				Type:        sf.ID.Type,
				AccessFlags: sf.AccessFlags,
				StaticVal:   sf.StaticVal,
			}
			cls.FieldDefs[sf.ID.Name] = fld
			cls.FieldOrder = append(cls.FieldOrder, fld)
		}
		for _, inf := range cd.InstanceFields {
			fld := &Field{
				Class:       cls,
				Name:        inf.ID.Name,
				Type:        inf.ID.Type,
				AccessFlags: inf.AccessFlags,
			}
			cls.FieldDefs[inf.ID.Name] = fld
			cls.FieldOrder = append(cls.FieldOrder, fld)
		}
		addMethods := func(list []dex.EncodedMethod) {
			for _, em := range list {
				key := em.ID.Name + em.ID.Descriptor
				m := &Method{
					Class:       cls,
					Name:        em.ID.Name,
					Descriptor:  em.ID.Descriptor,
					Params:      em.ID.Proto.Params,
					ReturnType:  em.ID.Proto.ReturnType,
					AccessFlags: em.AccessFlags,
					Code:        em.Code,
					Dex:         em.Dex,
					Annotations: em.Annotations,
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

func (v *VM) RegisterHostClass(desc, superDesc string, ifaces ...string) *Class {
	v.mu.Lock()
	defer v.mu.Unlock()
	if c, ok := v.Classes[desc]; ok {
		if superDesc != "" && c.SuperName == "" {
			c.SuperName = superDesc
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
		// Auto-stub unknown framework class inheriting from java.lang.Object
		c = &Class{
			Descriptor:   desc,
			SuperName:    "Ljava/lang/Object;",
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
	if c == nil || c.Super != nil || c.SuperName == "" || c.Descriptor == "Ljava/lang/Object;" {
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

func (v *VM) LookupVirtual(cls *Class, name, desc string) *Method {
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
	// Check interface default methods
	visited := make(map[string]bool)
	var walkIfaces func(*Class) *Method
	walkIfaces = func(c *Class) *Method {
		if c == nil || visited[c.Descriptor] {
			return nil
		}
		visited[c.Descriptor] = true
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
	return walkIfaces(cls)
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
	v.qMu.Lock()
	v.MainQueue = append(v.MainQueue, PendingTask{DelayMs: delayMs, Fn: fn})
	v.qMu.Unlock()
}

func (v *VM) PostBg(delayMs int64, fn func()) {
	v.qMu.Lock()
	v.BgQueue = append(v.BgQueue, PendingTask{DelayMs: delayMs, Fn: fn})
	v.qMu.Unlock()
}

// DrainQueues cooperatively drains immediate & short-delay tasks on MainQueue and BgQueue.
// Long keep-alive/timeout guards (> maxDelayMs) are preserved rather than fired at T=0.
func (v *VM) DrainQueues(maxDelayMs int64) {
	for iter := 0; iter < 500; iter++ {
		var task *PendingTask
		v.qMu.Lock()
		// 1. Immediate MainQueue tasks
		for i, t := range v.MainQueue {
			if t.DelayMs <= 0 {
				tk := t
				v.MainQueue = append(v.MainQueue[:i], v.MainQueue[i+1:]...)
				task = &tk
				break
			}
		}
		// 2. Immediate BgQueue tasks
		if task == nil {
			for i, t := range v.BgQueue {
				if t.DelayMs <= 0 {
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
			break
		}
		if task.Fn != nil {
			task.Fn()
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
