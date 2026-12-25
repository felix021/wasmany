package objc

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/felix021/wasmany/pkg/ios/arm64"
	"github.com/felix021/wasmany/pkg/ios/macho"
	"github.com/felix021/wasmany/pkg/ios/mem"
)

type MethodFunc func(rt *Runtime, self uint64, sel string)

type MethodEntry struct {
	Name     string
	Types    string
	GuestIMP uint64
	HostIMP  MethodFunc
	HostAddr uint64
}

type IvarEntry struct {
	Name      string
	Type      string
	Offset    uint64
	OffsetPtr uint64
}

type PropEntry struct {
	Name  string
	Attrs string
}

type Class struct {
	Name          string
	Addr          uint64
	MetaAddr      uint64
	IsMeta        bool
	IsHost        bool
	SuperName     string
	Super         *Class
	SuperRawAddr  uint64
	InstanceSize  uint64
	InstanceStart uint64
	Methods       map[string]*MethodEntry
	Ivars         map[string]*IvarEntry
	Props         map[string]*PropEntry
	Protocols     []string
	Initialized   bool
}

type HostObj struct {
	Allocated bool // backed by AllocInstance, not an adopted guest pointer
	Retains   int32
	Ptr       uint64
	Class     *Class
	Data      any
	Props     map[string]uint64
}

type DispatchTask struct {
	Due   time.Time
	Block uint64
	Fn    func()
}

type Runtime struct {
	Mem *mem.Memory
	CPU *arm64.CPU
	Img *macho.Image

	Classes     map[string]*Class
	ClassByAddr map[uint64]*Class
	MetaByClass map[*Class]*Class

	SelByName map[string]uint64
	SelByAddr map[uint64]string

	HostObjs  map[uint64]*HostObj
	CFStrings map[uint64]string
	Assoc     map[uint64]map[uint64]uint64
	WeakRefs  map[uint64]uint64

	SymbolHandlers       map[string]func(rt *Runtime)
	hostLeaves           map[string]mem.HostLeaf
	importHandlers       []func(*Runtime) // SymbolHandlers by import ID, filled on first use
	DefaultSwiftMetaFunc func(symName string) (uint64, bool)
	OnAttachImage        func()
	DataSymbols          map[string]uint64
	hostFunctions        map[uint64]func(*Runtime)
	HostImps             map[uint64]MethodFunc
	HostImpByAddr        map[uint64]*MethodEntry

	nextHostClsAddr uint64
	nextHostImpID   uint32

	// Async/Main queue & event loop
	MainQueue           []DispatchTask
	AsyncQueue          []DispatchTask
	OnMainQueueDispatch func(fn func())
	dispatchContext     dispatchContext

	// Diagnostics
	LogFunc           func(msg string)
	MissingSelLogged  map[string]bool
	MissingSymLogged  map[string]bool
	TraceObjC         bool
	TraceMissingOnly  bool
	StrictUnknownSym  bool
	NSObjectClass     *Class
	NSStringClass     *Class
	NSNumberClass     *Class
	NSArrayClass      *Class
	NSDictionaryClass *Class
	NSDataClass       *Class
	NSNullPtr         uint64
	EmptyArrayPtr     uint64
	EmptyDictPtr      uint64
	CFBoolTruePtr     uint64
	CFBoolFalsePtr    uint64
	BoxIntFunc        func(v int64) uint64
	BoxFloatFunc      func(v float64) uint64
	BoxBoolFunc       func(v bool) uint64
	GlobalBlockClass  *Class
	StackBlockClass   *Class
	MallocBlockClass  *Class
	EmptyCacheAddr    uint64
}

func New(m *mem.Memory) *Runtime {
	rt := &Runtime{
		Mem:              m,
		Classes:          make(map[string]*Class),
		ClassByAddr:      make(map[uint64]*Class),
		MetaByClass:      make(map[*Class]*Class),
		SelByName:        make(map[string]uint64),
		SelByAddr:        make(map[uint64]string),
		HostObjs:         make(map[uint64]*HostObj),
		CFStrings:        make(map[uint64]string),
		Assoc:            make(map[uint64]map[uint64]uint64),
		WeakRefs:         make(map[uint64]uint64),
		SymbolHandlers:   make(map[string]func(rt *Runtime)),
		DataSymbols:      make(map[string]uint64),
		HostImps:         make(map[uint64]MethodFunc),
		HostImpByAddr:    make(map[uint64]*MethodEntry),
		nextHostClsAddr:  mem.ObjCClsBase + 0x100,
		nextHostImpID:    1,
		MissingSelLogged: make(map[string]bool),
		MissingSymLogged: make(map[string]bool),
		TraceMissingOnly: true,
		LogFunc: func(msg string) {
			fmt.Println(msg)
		},
	}

	rt.EmptyCacheAddr = rt.allocHostRegion(64)
	rt.DataSymbols["__objc_empty_cache"] = rt.EmptyCacheAddr

	// Root classes
	rt.NSObjectClass = rt.RegisterHostClass("NSObject", "")
	rt.GlobalBlockClass = rt.RegisterHostClass("__NSGlobalBlock__", "NSObject")
	rt.StackBlockClass = rt.RegisterHostClass("__NSStackBlock__", "NSObject")
	rt.MallocBlockClass = rt.RegisterHostClass("__NSMallocBlock__", "NSObject")
	rt.DataSymbols["__NSConcreteGlobalBlock"] = rt.GlobalBlockClass.Addr
	rt.DataSymbols["__NSConcreteStackBlock"] = rt.StackBlockClass.Addr
	rt.DataSymbols["__NSConcreteMallocBlock"] = rt.MallocBlockClass.Addr

	// Stack check guard
	guardAddr := rt.allocHostRegion(16)
	m.Write64(guardAddr, 0xdeadbeefcafebabe)
	rt.DataSymbols["___stack_chk_guard"] = guardAddr

	rt.registerCoreObjCSymbols()
	rt.registerNSObjectMethods()
	return rt
}

func (rt *Runtime) Log(format string, args ...any) {
	if rt.LogFunc != nil {
		rt.LogFunc(fmt.Sprintf(format, args...))
	}
}

func (rt *Runtime) HostRegionEnd() uint64 { return rt.nextHostClsAddr }

func (rt *Runtime) allocHostRegion(size uint64) uint64 {
	aligned := (size + 15) &^ 15
	addr := rt.nextHostClsAddr
	rt.nextHostClsAddr += aligned
	return addr
}

func (rt *Runtime) AllocDataSymbol(name string, size uint64) uint64 {
	if p, ok := rt.DataSymbols[name]; ok {
		return p
	}
	p := rt.allocHostRegion(size)
	rt.DataSymbols[name] = p
	return p
}

// RegisterHostClass registers (or updates superclass of) a host Objective-C class and its metaclass.
func (rt *Runtime) RegisterHostClass(name, superName string) *Class {
	if name == "NSObject" || superName == name {
		superName = ""
	}
	if existing, ok := rt.Classes[name]; ok {
		if superName != "" && existing.SuperName == "" && existing != rt.NSObjectClass {
			existing.SuperName = superName
			if sup, ok2 := rt.Classes[superName]; ok2 {
				existing.Super = sup
				rt.Mem.Write64(existing.Addr+8, sup.Addr)
				if meta := rt.MetaByClass[existing]; meta != nil {
					if supMeta := rt.MetaByClass[sup]; supMeta != nil {
						meta.Super = supMeta
						rt.Mem.Write64(meta.Addr+8, supMeta.Addr)
					}
				}
			}
		}
		return existing
	}

	clsAddr := rt.allocHostRegion(64)
	metaAddr := rt.allocHostRegion(64)

	cls := &Class{
		Name:          name,
		Addr:          clsAddr,
		MetaAddr:      metaAddr,
		IsMeta:        false,
		IsHost:        true,
		SuperName:     superName,
		InstanceSize:  8, // Only isa in guest memory; Go fields live in HostObjs
		InstanceStart: 8,
		Methods:       make(map[string]*MethodEntry),
		Ivars:         make(map[string]*IvarEntry),
		Props:         make(map[string]*PropEntry),
	}
	meta := &Class{
		Name:      name,
		Addr:      metaAddr,
		MetaAddr:  metaAddr,
		IsMeta:    true,
		IsHost:    true,
		SuperName: superName,
		Methods:   make(map[string]*MethodEntry),
		Ivars:     make(map[string]*IvarEntry),
		Props:     make(map[string]*PropEntry),
	}

	if superName != "" {
		sup := rt.RegisterHostClass(superName, "NSObject")
		cls.Super = sup
		meta.Super = rt.MetaByClass[sup]
	} else if name == "NSObject" {
		// Root metaclass inherits from NSObject instance class so class objects respond to NSObject instance methods
		meta.Super = cls
	}

	// Write guest-visible objc_class structs
	rt.Mem.Write64(clsAddr+0, metaAddr)
	if cls.Super != nil {
		rt.Mem.Write64(clsAddr+8, cls.Super.Addr)
	}
	rt.Mem.Write64(clsAddr+16, rt.EmptyCacheAddr)

	rootMetaAddr := metaAddr
	if rt.NSObjectClass != nil {
		rootMetaAddr = rt.NSObjectClass.MetaAddr
	}
	rt.Mem.Write64(metaAddr+0, rootMetaAddr)
	if meta.Super != nil {
		rt.Mem.Write64(metaAddr+8, meta.Super.Addr)
	}
	rt.Mem.Write64(metaAddr+16, rt.EmptyCacheAddr)

	rt.Classes[name] = cls
	rt.ClassByAddr[clsAddr] = cls
	rt.ClassByAddr[metaAddr] = meta
	rt.MetaByClass[cls] = meta

	rt.DataSymbols["_OBJC_CLASS_$_"+name] = clsAddr
	rt.DataSymbols["_OBJC_METACLASS_$_"+name] = metaAddr
	return cls
}

func (rt *Runtime) AddMethod(className, sel string, fn MethodFunc) {
	cls := rt.Classes[className]
	if cls == nil {
		cls = rt.RegisterHostClass(className, "NSObject")
	}
	addr := mem.ObjCImpBase + uint64(rt.nextHostImpID)*4
	rt.nextHostImpID++
	entry := &MethodEntry{Name: sel, HostIMP: fn, HostAddr: addr}
	cls.Methods[sel] = entry
	rt.HostImps[addr] = fn
	rt.HostImpByAddr[addr] = entry
}

func (rt *Runtime) AddClassMethod(className, sel string, fn MethodFunc) {
	cls := rt.Classes[className]
	if cls == nil {
		cls = rt.RegisterHostClass(className, "NSObject")
	}
	meta := rt.MetaByClass[cls]
	addr := mem.ObjCImpBase + uint64(rt.nextHostImpID)*4
	rt.nextHostImpID++
	entry := &MethodEntry{Name: sel, HostIMP: fn, HostAddr: addr}
	meta.Methods[sel] = entry
	rt.HostImps[addr] = fn
	rt.HostImpByAddr[addr] = entry
}

// HostFunction returns a guest-callable C function pointer. Unlike an ObjC
// method, the second argument is ordinary data, never a selector.
func (rt *Runtime) HostFunction(fn func(*Runtime)) uint64 {
	if rt.hostFunctions == nil {
		rt.hostFunctions = make(map[uint64]func(*Runtime))
	}
	addr := mem.ObjCImpBase + uint64(rt.nextHostImpID)*4
	rt.nextHostImpID++
	rt.hostFunctions[addr] = fn
	return addr
}

func (rt *Runtime) RegisterSymbol(name string, fn func(rt *Runtime)) {
	rt.SymbolHandlers[name] = fn
	delete(rt.hostLeaves, name)
	if rt.importHandlers != nil {
		clear(rt.importHandlers)
		rt.Mem.ClearHostLeaves()
	}
}

// RegisterLeaf registers a handler that does the same as kind, so that the C++ core
// can take its place.
func (rt *Runtime) RegisterLeaf(name string, kind mem.HostLeaf, fn func(rt *Runtime)) {
	rt.RegisterSymbol(name, fn)
	if rt.hostLeaves == nil {
		rt.hostLeaves = make(map[string]mem.HostLeaf)
	}
	rt.hostLeaves[name] = kind
}

func (rt *Runtime) RegisterSelector(name string) uint64 {
	if p, ok := rt.SelByName[name]; ok {
		return p
	}
	p := rt.Mem.AllocCString(name)
	rt.SelByName[name] = p
	rt.SelByAddr[p] = name
	return p
}

func (rt *Runtime) SelectorName(selPtr uint64) string {
	if selPtr == 0 {
		return ""
	}
	if name, ok := rt.SelByAddr[selPtr]; ok {
		return name
	}
	name := rt.Mem.ReadCString(selPtr)
	if name != "" {
		rt.SelByAddr[selPtr] = name
	}
	return name
}

// ResolveMachODataSymbol is passed to macho.Load so data & class imports resolve to real guest addresses.
func (rt *Runtime) ResolveMachODataSymbol(sym *macho.ImportSym) (uint64, bool) {
	name := sym.Name
	if addr, ok := rt.DataSymbols[name]; ok {
		return addr, true
	}
	if strings.HasPrefix(name, "_OBJC_CLASS_$_") {
		clsName := strings.TrimPrefix(name, "_OBJC_CLASS_$_")
		cls := rt.RegisterHostClass(clsName, "NSObject")
		return cls.Addr, true
	}
	if strings.HasPrefix(name, "_OBJC_METACLASS_$_") {
		clsName := strings.TrimPrefix(name, "_OBJC_METACLASS_$_")
		cls := rt.RegisterHostClass(clsName, "NSObject")
		return cls.MetaAddr, true
	}
	if strings.HasPrefix(name, "_OBJC_EHTYPE_$_") {
		return rt.AllocDataSymbol(name, 32), true
	}
	return 0, false
}

// AttachImage wires the loaded Mach-O image, registers all guest ObjC classes/categories/selrefs,
// and attaches the ARM64 CPU trap handler.
func (rt *Runtime) AttachImage(img *macho.Image) error {
	rt.Img = img
	rt.CPU = arm64.New(rt.Mem, rt.handleTrap)

	// 1. Intern all compiled __objc_selrefs (__DATA and __DATA_CONST)
	for _, secName := range []string{"__DATA,__objc_selrefs", "__DATA_CONST,__objc_selrefs"} {
		if sec, ok := img.Sections[secName]; ok {
			for off := uint64(0); off+8 <= sec.Size; off += 8 {
				selPtr := rt.Mem.Read64(sec.Addr + off)
				if selPtr != 0 {
					name := rt.Mem.ReadCString(selPtr)
					if name != "" {
						if existing, exists := rt.SelByName[name]; exists {
							rt.Mem.Write64(sec.Addr+off, existing)
							rt.SelByAddr[selPtr] = name
						} else {
							rt.SelByName[name] = selPtr
							rt.SelByAddr[selPtr] = name
						}
					}
				}
			}
		}
	}

	// 2. Parse __objc_classlist across __DATA_CONST and __DATA
	var guestClasses []*Class
	seenClassAddr := make(map[uint64]bool)
	for _, secName := range []string{"__DATA_CONST,__objc_classlist", "__DATA,__objc_classlist"} {
		if sec, ok := img.Sections[secName]; ok {
			for off := uint64(0); off+8 <= sec.Size; off += 8 {
				clsAddr := rt.Mem.Read64(sec.Addr + off)
				if clsAddr == 0 || seenClassAddr[clsAddr] {
					continue
				}
				seenClassAddr[clsAddr] = true
				cls := rt.parseGuestClass(clsAddr)
				if cls != nil {
					guestClasses = append(guestClasses, cls)
				}
			}
		}
	}

	// 3. Link guest class & metaclass superclasses
	for _, cls := range guestClasses {
		if cls.SuperRawAddr != 0 {
			if sup, ok := rt.ClassByAddr[cls.SuperRawAddr]; ok {
				cls.Super = sup
				cls.SuperName = sup.Name
			}
		}
		if cls.Super == nil && cls.Name != "NSObject" {
			cls.Super = rt.NSObjectClass
		}
		meta := rt.MetaByClass[cls]
		if meta != nil {
			if meta.SuperRawAddr != 0 {
				if supMeta, ok := rt.ClassByAddr[meta.SuperRawAddr]; ok {
					meta.Super = supMeta
				}
			}
			if meta.Super == nil && cls.Super != nil {
				meta.Super = rt.MetaByClass[cls.Super]
			}
		}
	}

	// 3b. Reconcile non-fragile ivar offsets (superclass before subclass, matching Apple libobjc!)
	reconciled := make(map[*Class]bool)
	var reconcile func(cls *Class)
	reconcile = func(cls *Class) {
		if cls == nil || cls.IsHost || reconciled[cls] {
			return
		}
		if cls.Super != nil {
			reconcile(cls.Super)
			if cls.InstanceStart < cls.Super.InstanceSize {
				slide := (cls.Super.InstanceSize - cls.InstanceStart + 7) &^ 7
				for _, iv := range cls.Ivars {
					if iv.OffsetPtr != 0 {
						newOff := iv.Offset + slide
						iv.Offset = newOff
						rt.Mem.Write32(iv.OffsetPtr, uint32(newOff))
					}
				}
				cls.InstanceStart += slide
				cls.InstanceSize += slide
			}
			if cls.InstanceSize < cls.Super.InstanceSize {
				cls.InstanceSize = cls.Super.InstanceSize
			}
		}
		reconciled[cls] = true
	}
	for _, cls := range guestClasses {
		reconcile(cls)
	}

	// 4. Parse __objc_catlist across __DATA_CONST and __DATA
	for _, secName := range []string{"__DATA_CONST,__objc_catlist", "__DATA,__objc_catlist"} {
		if sec, ok := img.Sections[secName]; ok {
			for off := uint64(0); off+8 <= sec.Size; off += 8 {
				catAddr := rt.Mem.Read64(sec.Addr + off)
				if catAddr == 0 {
					continue
				}
				rt.parseGuestCategory(catAddr)
			}
		}
	}

	// 5. Index constant CFStrings across __DATA_CONST and __DATA
	for _, secName := range []string{"__DATA_CONST,__cfstring", "__DATA,__cfstring"} {
		if sec, ok := img.Sections[secName]; ok {
			for off := uint64(0); off+32 <= sec.Size; off += 32 {
				va := sec.Addr + off
				rt.CFStrings[va] = rt.decodeCFString(va)
			}
		}
	}

	if rt.OnAttachImage != nil {
		rt.OnAttachImage()
	}
	return nil
}

func (rt *Runtime) parseGuestClass(clsAddr uint64) *Class {
	metaAddr := rt.Mem.Read64(clsAddr + 0)
	superAddr := rt.Mem.Read64(clsAddr + 8)
	dataPtr := rt.Mem.Read64(clsAddr + 32)
	roAddr := dataPtr &^ 7
	if roAddr == 0 {
		return nil
	}
	instStart := uint64(rt.Mem.Read32(roAddr + 4))
	instSize := uint64(rt.Mem.Read32(roAddr + 8))
	namePtr := rt.Mem.Read64(roAddr + 24)
	name := rt.Mem.ReadCString(namePtr)
	if name == "" {
		return nil
	}
	baseMethods := rt.Mem.Read64(roAddr + 32)
	baseProts := rt.Mem.Read64(roAddr + 40)
	ivarsPtr := rt.Mem.Read64(roAddr + 48)
	baseProps := rt.Mem.Read64(roAddr + 64)

	cls := &Class{
		Name:          name,
		Addr:          clsAddr,
		MetaAddr:      metaAddr,
		IsMeta:        false,
		IsHost:        false,
		SuperRawAddr:  superAddr,
		InstanceStart: instStart,
		InstanceSize:  instSize,
		Methods:       make(map[string]*MethodEntry),
		Ivars:         make(map[string]*IvarEntry),
		Props:         make(map[string]*PropEntry),
	}
	if cls.InstanceSize < 8 {
		cls.InstanceSize = 8
	}
	rt.parseMethodList(baseMethods, cls.Methods)
	rt.parseIvarList(ivarsPtr, cls.Ivars)
	rt.parsePropList(baseProps, cls.Props)
	cls.Protocols = rt.parseProtocolList(baseProts)

	// Parse metaclass
	var meta *Class
	if metaAddr != 0 {
		metaSuper := rt.Mem.Read64(metaAddr + 8)
		metaRO := rt.Mem.Read64(metaAddr+32) &^ 7
		meta = &Class{
			Name:         name,
			Addr:         metaAddr,
			MetaAddr:     metaAddr,
			IsMeta:       true,
			IsHost:       false,
			SuperRawAddr: metaSuper,
			Methods:      make(map[string]*MethodEntry),
			Ivars:        make(map[string]*IvarEntry),
			Props:        make(map[string]*PropEntry),
		}
		if metaRO != 0 {
			rt.parseMethodList(rt.Mem.Read64(metaRO+32), meta.Methods)
		}
		rt.ClassByAddr[metaAddr] = meta
		rt.MetaByClass[cls] = meta
	}

	rt.Classes[name] = cls
	rt.ClassByAddr[clsAddr] = cls
	return cls
}

func (rt *Runtime) parseGuestCategory(catAddr uint64) {
	clsAddr := rt.Mem.Read64(catAddr + 8)
	instMeths := rt.Mem.Read64(catAddr + 16)
	clsMeths := rt.Mem.Read64(catAddr + 24)
	cls := rt.ClassByAddr[clsAddr]
	if cls == nil {
		return
	}
	rt.parseMethodList(instMeths, cls.Methods)
	if meta := rt.MetaByClass[cls]; meta != nil {
		rt.parseMethodList(clsMeths, meta.Methods)
	}
}

func (rt *Runtime) parseMethodList(listAddr uint64, dst map[string]*MethodEntry) {
	if listAddr == 0 {
		return
	}
	entsizeAndFlags := rt.Mem.Read32(listAddr)
	count := rt.Mem.Read32(listAddr + 4)
	isRelative := (entsizeAndFlags & 0x80000000) != 0
	isDirectSel := (entsizeAndFlags & 0x40000000) != 0
	entSize := uint64(entsizeAndFlags & 0xffff)

	for i := uint32(0); i < count; i++ {
		eAddr := listAddr + 8 + uint64(i)*entSize
		var name, types string
		var imp uint64
		if isRelative {
			nRel := int64(int32(rt.Mem.Read32(eAddr)))
			tRel := int64(int32(rt.Mem.Read32(eAddr + 4)))
			iRel := int64(int32(rt.Mem.Read32(eAddr + 8)))
			nVA := uint64(int64(eAddr) + nRel)
			if isDirectSel {
				name = rt.Mem.ReadCString(nVA)
			} else {
				selPtr := rt.Mem.Read64(nVA)
				name = rt.Mem.ReadCString(selPtr)
			}
			tVA := uint64(int64(eAddr+4) + tRel)
			types = rt.Mem.ReadCString(tVA)
			imp = uint64(int64(eAddr+8) + iRel)
		} else {
			selPtr := rt.Mem.Read64(eAddr)
			typesPtr := rt.Mem.Read64(eAddr + 8)
			imp = rt.Mem.Read64(eAddr + 16)
			name = rt.Mem.ReadCString(selPtr)
			types = rt.Mem.ReadCString(typesPtr)
		}
		if name != "" {
			dst[name] = &MethodEntry{Name: name, Types: types, GuestIMP: imp}
		}
	}
}

func (rt *Runtime) parseIvarList(listAddr uint64, dst map[string]*IvarEntry) {
	if listAddr == 0 {
		return
	}
	entSize := uint64(rt.Mem.Read32(listAddr))
	count := rt.Mem.Read32(listAddr + 4)
	if entSize == 0 {
		entSize = 32
	}
	for i := uint32(0); i < count; i++ {
		eAddr := listAddr + 8 + uint64(i)*entSize
		offPtr := rt.Mem.Read64(eAddr)
		namePtr := rt.Mem.Read64(eAddr + 8)
		typePtr := rt.Mem.Read64(eAddr + 16)
		name := rt.Mem.ReadCString(namePtr)
		if name != "" && offPtr != 0 {
			off := uint64(rt.Mem.Read32(offPtr))
			dst[name] = &IvarEntry{Name: name, Type: rt.Mem.ReadCString(typePtr), Offset: off, OffsetPtr: offPtr}
		}
	}
}

func (rt *Runtime) parsePropList(listAddr uint64, dst map[string]*PropEntry) {
	if listAddr == 0 {
		return
	}
	entSize := uint64(rt.Mem.Read32(listAddr))
	count := rt.Mem.Read32(listAddr + 4)
	if entSize == 0 {
		entSize = 16
	}
	for i := uint32(0); i < count; i++ {
		eAddr := listAddr + 8 + uint64(i)*entSize
		name := rt.Mem.ReadCString(rt.Mem.Read64(eAddr))
		attrs := rt.Mem.ReadCString(rt.Mem.Read64(eAddr + 8))
		if name != "" {
			dst[name] = &PropEntry{Name: name, Attrs: attrs}
		}
	}
}

func (rt *Runtime) parseProtocolList(listAddr uint64) []string {
	if listAddr == 0 {
		return nil
	}
	cnt := rt.Mem.Read64(listAddr)
	var out []string
	for i := uint64(0); i < cnt && i < 128; i++ {
		pAddr := rt.Mem.Read64(listAddr + 8 + i*8)
		if pAddr != 0 {
			name := rt.Mem.ReadCString(rt.Mem.Read64(pAddr + 8))
			if name != "" {
				out = append(out, name)
			}
		}
	}
	return out
}

func (rt *Runtime) decodeCFString(addr uint64) string {
	flags := rt.Mem.Read64(addr + 8)
	ptr := rt.Mem.Read64(addr + 16)
	length := rt.Mem.Read64(addr + 24)
	if ptr == 0 || length == 0 {
		return ""
	}
	if (flags & 0x10) != 0 {
		// UTF-16LE
		raw := rt.Mem.ReadBytes(ptr, length*2)
		if len(raw) < int(length*2) {
			return ""
		}
		u16 := make([]uint16, length)
		for i := uint64(0); i < length; i++ {
			u16[i] = binary.LittleEndian.Uint16(raw[i*2 : i*2+2])
		}
		return string(utf16.Decode(u16))
	}
	raw := rt.Mem.ReadBytes(ptr, length)
	return string(raw)
}

// GetObjectClass returns the runtime Class (or metaclass, if ptr is itself a Class) for any guest object pointer.
func (rt *Runtime) EnsureClassForMetadata(clsAddr uint64) *Class {
	if clsAddr == 0 {
		return nil
	}
	if cls := rt.ClassByAddr[clsAddr]; cls != nil {
		return cls
	}
	if clsAddr < 0x100000000 {
		return nil
	}
	instSize := uint64(rt.Mem.Read32(clsAddr + 0x30))
	if instSize < 128 || instSize > 4096 {
		instSize = 128
	}
	var superCls *Class
	if superAddr := rt.Mem.Read64(clsAddr + 8); superAddr != 0 {
		superCls = rt.ClassByAddr[superAddr]
	}
	if superCls == nil {
		superCls = rt.Classes["NSObject"]
	}
	cls := &Class{
		Name:         fmt.Sprintf("SwiftDynamicClass_0x%x", clsAddr),
		Addr:         clsAddr,
		Super:        superCls,
		InstanceSize: instSize,
		Methods:      make(map[string]*MethodEntry),
		Ivars:        make(map[string]*IvarEntry),
		Props:        make(map[string]*PropEntry),
	}
	rt.ClassByAddr[clsAddr] = cls
	return cls
}

func (rt *Runtime) GetObjectClass(ptr uint64) *Class {
	if ptr == 0 {
		return nil
	}
	// If ptr is a registered Class object itself, sending a message to it dispatches on its metaclass
	if cls, ok := rt.ClassByAddr[ptr]; ok {
		if cls.IsMeta {
			return cls
		}
		if meta := rt.MetaByClass[cls]; meta != nil {
			return meta
		}
	}
	if ho, ok := rt.HostObjs[ptr]; ok {
		return ho.Class
	}
	isa := rt.Mem.Read64(ptr)
	if isa == 0 {
		return nil
	}
	if cls, ok := rt.ClassByAddr[isa]; ok {
		return cls
	}
	// Check masked non-pointer isa
	masked := isa & 0x0000000ffffffff8
	if cls, ok := rt.ClassByAddr[masked]; ok {
		return cls
	}
	return nil
}

// LookupMethod walks the superclass chain for selector sel starting at cls.
func (rt *Runtime) LookupMethod(cls *Class, sel string) *MethodEntry {
	for cur := cls; cur != nil; cur = cur.Super {
		if m, ok := cur.Methods[sel]; ok {
			return m
		}
	}
	return nil
}

// AllocInstance allocates an instance of cls in guest memory and registers a HostObj if needed.
func (rt *Runtime) AllocInstance(cls *Class) uint64 {
	if cls == nil {
		return 0
	}
	size := cls.InstanceSize
	if size < 8 {
		size = 8
	}
	// If this is a guest class whose superclass is a guest class, size already covers full hierarchy.
	ptr := rt.Mem.Calloc(1, size)
	rt.Mem.Write64(ptr, cls.Addr)
	rt.HostObjs[ptr] = &HostObj{
		Allocated: true,
		Ptr:       ptr,
		Class:     cls,
		Props:     make(map[string]uint64),
	}
	return ptr
}

func (rt *Runtime) AllocHostObj(className string, data any) uint64 {
	cls := rt.Classes[className]
	if cls == nil {
		cls = rt.RegisterHostClass(className, "NSObject")
	}
	ptr := rt.AllocInstance(cls)
	rt.HostObjs[ptr].Data = data
	return ptr
}

func (rt *Runtime) GetHostObj(ptr uint64) *HostObj {
	if ptr == 0 {
		return nil
	}
	return rt.HostObjs[ptr]
}

// EnsureHostObj guarantees a HostObj entry exists for any valid guest instance (e.g. guest subclass of UIView).
func (rt *Runtime) EnsureHostObj(ptr uint64) *HostObj {
	if ptr == 0 {
		return nil
	}
	if ho, ok := rt.HostObjs[ptr]; ok {
		return ho
	}
	cls := rt.GetObjectClass(ptr)
	ho := &HostObj{Ptr: ptr, Class: cls, Props: make(map[string]uint64)}
	rt.HostObjs[ptr] = ho
	return ho
}

func (rt *Runtime) IsKindOfClass(obj uint64, targetCls *Class) bool {
	if obj == 0 || targetCls == nil {
		return false
	}
	cls := rt.GetObjectClass(obj)
	for cur := cls; cur != nil; cur = cur.Super {
		if cur == targetCls || cur.Name == targetCls.Name {
			return true
		}
	}
	return false
}

// GoString extracts a Go string from any NSString / CFConstantString / NSMutableString pointer.
func (rt *Runtime) GoString(ptr uint64) string {
	if ptr == 0 {
		return ""
	}
	if s, ok := rt.CFStrings[ptr]; ok {
		return s
	}
	if ho, ok := rt.HostObjs[ptr]; ok {
		switch v := ho.Data.(type) {
		case string:
			return v
		case *strings.Builder:
			return v.String()
		}
	}
	// Check if ptr is inside __cfstring section dynamically
	if sec, ok := rt.Img.Sections["__DATA_CONST,__cfstring"]; ok {
		if ptr >= sec.Addr && ptr < sec.Addr+sec.Size {
			s := rt.decodeCFString(ptr)
			rt.CFStrings[ptr] = s
			return s
		}
	}
	return ""
}

// MakeNSString creates a host NSString instance containing s.
func (rt *Runtime) MakeNSString(s string) uint64 {
	return rt.AllocHostObj("NSString", s)
}

// CallObjC invokes [obj sel:args...] from host Go code (supports both host & guest methods).
func (rt *Runtime) CallObjC(obj uint64, sel string, args ...uint64) uint64 {
	return rt.callObjC(obj, sel, nil, args...)
}

// CallCGFloat invokes a method returning a 64-bit CGFloat in D0.
func (rt *Runtime) CallCGFloat(obj uint64, sel string, args ...uint64) float64 {
	var result [1]float64
	rt.callObjC(obj, sel, result[:], args...)
	return result[0]
}

// CallCGSize invokes a method returning two CGFloats in D0 and D1.
func (rt *Runtime) CallCGSize(obj uint64, sel string, args ...uint64) [2]float64 {
	var result [2]float64
	rt.callObjC(obj, sel, result[:], args...)
	return result
}

func (rt *Runtime) callObjC(obj uint64, sel string, result []float64, args ...uint64) uint64 {
	if obj == 0 {
		return 0
	}
	cls := rt.GetObjectClass(obj)
	if cls == nil {
		return 0
	}
	m := rt.LookupMethod(cls, sel)
	if m == nil {
		key := cls.Name + " " + sel
		if !rt.MissingSelLogged[key] {
			rt.MissingSelLogged[key] = true
			rt.Log("[objc] CallObjC missing: [%s %s]", cls.Name, sel)
		}
		return 0
	}
	selPtr := rt.RegisterSelector(sel)
	if m.HostIMP != nil {
		// Save CPU registers, invoke host IMP, restore
		savedX := rt.CPU.X
		savedV := rt.CPU.V
		rt.CPU.X[0] = obj
		rt.CPU.X[1] = selPtr
		for i := 0; i < len(args) && i < 6; i++ {
			rt.CPU.X[2+i] = args[i]
		}
		m.HostIMP(rt, obj, sel)
		for i := range result {
			result[i] = rt.CPU.GetD(uint32(i))
		}
		ret := rt.CPU.X[0]
		rt.CPU.X = savedX
		rt.CPU.V = savedV
		return ret
	}
	if m.GuestIMP != 0 {
		callArgs := make([]uint64, 0, 2+len(args))
		callArgs = append(callArgs, obj, selPtr)
		callArgs = append(callArgs, args...)
		ret, err := rt.CPU.CallWithFloatResult(m.GuestIMP, result, callArgs...)
		if err != nil {
			rt.Log("[objc] CallObjC guest error [%s %s]: %v", cls.Name, sel, err)
		}
		return ret
	}
	return 0
}

// InvokeBlock invokes an Objective-C block pointer with arguments.
func (rt *Runtime) InvokeBlock(blockPtr uint64, args ...uint64) uint64 {
	if blockPtr == 0 {
		return 0
	}
	invoke := rt.Mem.Read64(blockPtr + 16)
	if invoke == 0 {
		return 0
	}
	callArgs := make([]uint64, 0, 1+len(args))
	callArgs = append(callArgs, blockPtr)
	callArgs = append(callArgs, args...)
	ret, err := rt.CPU.Call(invoke, callArgs...)
	if err != nil {
		rt.Log("[block] invoke error at 0x%x: %v", invoke, err)
	}
	return ret
}

// RunInitAndLoad runs Mach-O __init_offsets constructors and +load on __objc_nlclslist.
func (rt *Runtime) RunInitAndLoad() error {
	for _, fn := range rt.Img.InitFuncs {
		rt.Log("[boot] running init func 0x%x", fn)
		if _, err := rt.CPU.Call(fn); err != nil {
			return fmt.Errorf("init func 0x%x: %w", fn, err)
		}
	}
	if sec, ok := rt.Img.Sections["__DATA_CONST,__objc_nlclslist"]; ok {
		for off := uint64(0); off+8 <= sec.Size; off += 8 {
			clsAddr := rt.Mem.Read64(sec.Addr + off)
			if cls := rt.ClassByAddr[clsAddr]; cls != nil {
				rt.Log("[boot] running +[%s load]", cls.Name)
				rt.CallObjC(clsAddr, "load")
			}
		}
	}
	return nil
}

type dispatchContext uint8

const (
	dispatchOnCurrentThread dispatchContext = iota
	dispatchOnMainQueue
	dispatchOnBackgroundQueue
)

// IsMainExecution reports the guest's logical execution context. The guest
// may run a background queue on the same host goroutine as the main queue.
func (rt *Runtime) IsMainExecution() bool {
	switch rt.dispatchContext {
	case dispatchOnMainQueue:
		return true
	case dispatchOnBackgroundQueue:
		return false
	default:
		return rt.CPU == nil || rt.CPU.ThreadID == arm64.MainThreadID
	}
}

func (rt *Runtime) RunDispatchCallback(main bool, fn func()) {
	previous := rt.dispatchContext
	rt.dispatchContext = dispatchOnBackgroundQueue
	if main {
		rt.dispatchContext = dispatchOnMainQueue
	}
	defer func() { rt.dispatchContext = previous }()
	if main && rt.OnMainQueueDispatch != nil {
		rt.OnMainQueueDispatch(fn)
		return
	}
	fn()
}

// DrainQueues runs ready tasks, preserving FIFO order within each queue.
func (rt *Runtime) DrainQueues(maxTasks int) int {
	if len(rt.MainQueue)+len(rt.AsyncQueue) == 0 {
		return 0
	}
	return rt.drainQueuesAt(maxTasks, time.Now())
}

func (rt *Runtime) drainQueuesAt(maxTasks int, now time.Time) int {
	ran := 0
	popReady := func(q *[]DispatchTask) (DispatchTask, bool) {
		for i, t := range *q {
			if t.Due.After(now) {
				continue
			}
			copy((*q)[i:], (*q)[i+1:])
			last := len(*q) - 1
			(*q)[last] = DispatchTask{}
			*q = (*q)[:last]
			return t, true
		}
		return DispatchTask{}, false
	}
	for ran < maxTasks {
		task, main := popReady(&rt.MainQueue)
		if !main {
			var ok bool
			task, ok = popReady(&rt.AsyncQueue)
			if !ok {
				break
			}
		}
		rt.RunDispatchCallback(main, func() {
			if task.Fn != nil {
				task.Fn()
			} else if task.Block != 0 {
				rt.InvokeBlock(task.Block)
			}
		})
		ran++
	}
	return ran
}

func (rt *Runtime) handleTrap(cpu *arm64.CPU, pc uint64) error {
	// Host ObjC IMP trampoline?
	if pc >= mem.ObjCImpBase && pc < mem.ObjCClsBase {
		if fn, ok := rt.HostImps[pc]; ok {
			sel := rt.SelectorName(cpu.X[1])
			fn(rt, cpu.X[0], sel)
			return nil
		}
		if fn, ok := rt.hostFunctions[pc]; ok {
			fn(rt)
			return nil
		}
		return fmt.Errorf("unknown host ObjC IMP trampoline 0x%x", pc)
	}

	// Host C/dyld import trampoline?
	if pc >= mem.ImportBase && pc < mem.ObjCImpBase {
		id := uint32((pc - mem.ImportBase) / 4)
		if int(id) < len(rt.importHandlers) {
			if fn := rt.importHandlers[id]; fn != nil {
				fn(rt)
				return nil
			}
		}
		sym := rt.Img.ImportByID[id]
		if sym == nil {
			return fmt.Errorf("unknown import trap id=%d pc=0x%x", id, pc)
		}
		if fn, ok := rt.SymbolHandlers[sym.Name]; ok {
			if int(id) >= len(rt.importHandlers) {
				rt.importHandlers = append(rt.importHandlers, make([]func(*Runtime), int(id)+64-len(rt.importHandlers))...)
			}
			rt.importHandlers[id] = fn
			if kind := rt.hostLeaves[sym.Name]; kind != mem.LeafNone {
				rt.Mem.SetHostLeaf(pc, kind)
			}
			fn(rt)
			return nil
		}
		if rt.DefaultSwiftMetaFunc != nil && strings.HasPrefix(sym.Name, "_$s") {
			if meta, ok := rt.DefaultSwiftMetaFunc(sym.Name); ok {
				cpu.X[0] = meta
				cpu.X[1] = 0
				return nil
			}
		}
		if !rt.MissingSymLogged[sym.Name] {
			rt.MissingSymLogged[sym.Name] = true
			rt.Log("[UNIMPL-SYM] %s (%s) LR=0x%x X0=0x%x X1=0x%x", sym.Name, sym.LibName, cpu.X[30], cpu.X[0], cpu.X[1])
		}
		if rt.StrictUnknownSym {
			return fmt.Errorf("unimplemented symbol %s (%s)", sym.Name, sym.LibName)
		}
		cpu.X[0] = 0
		return nil
	}

	return fmt.Errorf("unexpected trap PC=0x%x", pc)
}

func (rt *Runtime) dispatchMsgSend(receiver uint64, selPtr uint64, startClass *Class) {
	if receiver == 0 {
		rt.CPU.X[0] = 0
		rt.CPU.X[1] = 0
		rt.CPU.V[0] = [2]uint64{0, 0}
		rt.CPU.V[1] = [2]uint64{0, 0}
		rt.CPU.V[2] = [2]uint64{0, 0}
		rt.CPU.V[3] = [2]uint64{0, 0}
		return
	}
	sel := rt.SelectorName(selPtr)
	cls := startClass
	if cls == nil {
		cls = rt.GetObjectClass(receiver)
	}
	if cls == nil {
		rt.Log("[objc] msgSend to unknown object 0x%x sel=%q (LR=0x%x)", receiver, sel, rt.CPU.X[30])
		rt.CPU.X[0] = 0
		return
	}

	// Ensure +initialize runs once on the non-meta class (whether first message is + or -).
	if sel != "load" && sel != "initialize" {
		targetCls := cls
		if cls.IsMeta {
			targetCls = rt.Classes[cls.Name]
		}
		if targetCls != nil && !targetCls.Initialized {
			targetCls.Initialized = true
			if meta := rt.MetaByClass[targetCls]; meta != nil {
				if m, ok := meta.Methods["initialize"]; ok && m.GuestIMP != 0 {
					savedX := rt.CPU.X
					savedV := rt.CPU.V
					rt.CallObjC(targetCls.Addr, "initialize")
					rt.CPU.X = savedX
					rt.CPU.V = savedV
				}
			}
		}
	}

	m := rt.LookupMethod(cls, sel)
	if m == nil {
		// Check dynamic property getter/setter fallback on HostObj
		if rt.tryDynamicProperty(receiver, cls, sel) {
			return
		}
		prefix := "-"
		if cls.IsMeta {
			prefix = "+"
		}
		key := fmt.Sprintf("%s[%s %s]", prefix, cls.Name, sel)
		if !rt.MissingSelLogged[key] {
			rt.MissingSelLogged[key] = true
			rt.Log("[UNIMPL-SEL] %s (LR=0x%x)", key, rt.CPU.X[30])
		}
		rt.CPU.X[0] = 0
		rt.CPU.V[0] = [2]uint64{0, 0}
		rt.CPU.V[1] = [2]uint64{0, 0}
		rt.CPU.V[2] = [2]uint64{0, 0}
		rt.CPU.V[3] = [2]uint64{0, 0}
		return
	}

	if rt.TraceObjC && !rt.TraceMissingOnly {
		prefix := "-"
		if cls.IsMeta {
			prefix = "+"
		}
		rt.Log("[objc] %s[%s %s] (self=0x%x)", prefix, cls.Name, sel, receiver)
	}

	if m.HostIMP != nil {
		m.HostIMP(rt, receiver, sel)
		return
	}
	if m.GuestIMP != 0 {
		// Tail-jump directly into guest IMP preserving ALL registers, stack, and X30!
		rt.CPU.PC = m.GuestIMP
		return
	}
	rt.CPU.X[0] = 0
}

func (rt *Runtime) tryDynamicProperty(receiver uint64, cls *Class, sel string) bool {
	if cls.IsMeta {
		return false
	}
	ho := rt.HostObjs[receiver]
	if ho == nil {
		return false
	}
	// Setter: setFoo:
	if strings.HasPrefix(sel, "set") && strings.HasSuffix(sel, ":") && strings.Count(sel, ":") == 1 && len(sel) > 4 {
		prop := strings.ToLower(sel[3:4]) + sel[4:len(sel)-1]
		if _, exists := ho.Props[prop]; exists {
			ho.Props[prop] = rt.CPU.X[2]
			return true
		}
	}
	// Getter: foo
	if !strings.Contains(sel, ":") {
		if v, exists := ho.Props[sel]; exists {
			rt.CPU.X[0] = v
			return true
		}
	}
	return false
}

func (rt *Runtime) registerCoreObjCSymbols() {
	rt.RegisterSymbol("_objc_msgSend", func(rt *Runtime) {
		rt.dispatchMsgSend(rt.CPU.X[0], rt.CPU.X[1], nil)
	})
	rt.RegisterSymbol("_objc_msgSendSuper", func(rt *Runtime) {
		superStruct := rt.CPU.X[0]
		receiver := rt.Mem.Read64(superStruct)
		superClsAddr := rt.Mem.Read64(superStruct + 8)
		rt.CPU.X[0] = receiver
		rt.dispatchMsgSend(receiver, rt.CPU.X[1], rt.ClassByAddr[superClsAddr])
	})
	rt.RegisterSymbol("_objc_msgSendSuper2", func(rt *Runtime) {
		superStruct := rt.CPU.X[0]
		receiver := rt.Mem.Read64(superStruct)
		curClsAddr := rt.Mem.Read64(superStruct + 8)
		rt.CPU.X[0] = receiver
		curCls := rt.EnsureClassForMetadata(curClsAddr)
		var start *Class
		if curCls != nil {
			start = curCls.Super
		}
		rt.dispatchMsgSend(receiver, rt.CPU.X[1], start)
	})

	// Alloc / init helpers
	rt.RegisterSymbol("_objc_alloc", func(rt *Runtime) {
		clsAddr := rt.CPU.X[0]
		if clsAddr == 0 {
			rt.CPU.X[0] = 0
			return
		}
		cls := rt.EnsureClassForMetadata(clsAddr)
		if cls == nil {
			rt.CPU.X[0] = 0
			return
		}
		// If class overrides +alloc or +allocWithZone:, honor it via host/guest dispatch?
		// Standard fast path: check if custom +alloc exists on non-NSObject
		if meta := rt.MetaByClass[cls]; meta != nil {
			if m := rt.LookupMethod(meta, "alloc"); m != nil && m.GuestIMP != 0 {
				rt.CPU.X[1] = rt.RegisterSelector("alloc")
				rt.CPU.PC = m.GuestIMP
				return
			}
		}
		rt.CPU.X[0] = rt.AllocInstance(cls)
	})
	rt.RegisterSymbol("_objc_allocWithZone", func(rt *Runtime) {
		cls := rt.EnsureClassForMetadata(rt.CPU.X[0])
		rt.CPU.X[0] = rt.AllocInstance(cls)
	})
	rt.RegisterSymbol("_objc_alloc_init", func(rt *Runtime) {
		cls := rt.EnsureClassForMetadata(rt.CPU.X[0])
		if cls == nil {
			rt.CPU.X[0] = 0
			return
		}
		inst := rt.AllocInstance(cls)
		rt.CPU.X[0] = inst
		rt.CPU.X[1] = rt.RegisterSelector("init")
		rt.dispatchMsgSend(inst, rt.CPU.X[1], cls)
	})
	rt.RegisterSymbol("_objc_opt_new", func(rt *Runtime) {
		cls := rt.EnsureClassForMetadata(rt.CPU.X[0])
		if cls == nil {
			rt.CPU.X[0] = 0
			return
		}
		inst := rt.AllocInstance(cls)
		rt.CPU.X[0] = inst
		rt.CPU.X[1] = rt.RegisterSelector("init")
		rt.dispatchMsgSend(inst, rt.CPU.X[1], cls)
	})

	// Retains pin objects during idle UIKit collection. A release alone
	// cannot prove that guest or framework references have disappeared.
	noopRetX0 := func(rt *Runtime) {}
	noopVoid := func(rt *Runtime) { rt.CPU.X[0] = 0 }
	for _, s := range []string{
		"_objc_autorelease", "_objc_autoreleaseReturnValue",
		"_objc_retainAutorelease", "_objc_retainAutoreleaseReturnValue",
		"_objc_retainAutoreleasedReturnValue", "_objc_claimAutoreleasedReturnValue", "_objc_unsafeClaimAutoreleasedReturnValue",
		"_objc_opt_self",
	} {
		rt.RegisterLeaf(s, mem.LeafReturn, noopRetX0)
	}
	for _, s := range []string{
		"_objc_autoreleasePoolPop",
		"_objc_sync_enter", "_objc_sync_exit", "_os_release",
	} {
		rt.RegisterSymbol(s, noopVoid)
	}
	for _, sym := range []string{"_objc_retain", "_CFRetain"} {
		rt.RegisterSymbol(sym, func(rt *Runtime) { rt.retain(rt.CPU.X[0]) })
	}
	for _, sym := range []string{"_objc_release", "_CFRelease"} {
		rt.RegisterSymbol(sym, func(rt *Runtime) {
			rt.release(rt.CPU.X[0])
			rt.CPU.X[0] = 0
		})
	}
	// ARM64 register-specialized ARC entry points emitted by modern Apple clang/Swift toolchains
	for reg := 0; reg <= 28; reg++ {
		rIdx := reg
		rt.RegisterSymbol(fmt.Sprintf("_objc_retain_x%d", rIdx), func(rt *Runtime) {
			rt.CPU.X[0] = rt.CPU.X[rIdx]
			rt.retain(rt.CPU.X[0])
		})
		rt.RegisterSymbol(fmt.Sprintf("_objc_release_x%d", rIdx), func(rt *Runtime) {
			rt.release(rt.CPU.X[rIdx])
			rt.CPU.X[0] = 0
		})
	}
	rt.RegisterSymbol("_objc_autoreleasePoolPush", func(rt *Runtime) { rt.CPU.X[0] = 1 })

	rt.RegisterSymbol("_objc_storeStrong", func(rt *Runtime) {
		loc := rt.CPU.X[0]
		obj := rt.CPU.X[1]
		if loc != 0 {
			rt.Mem.Write64(loc, obj)
		}
	})
	rt.RegisterSymbol("_objc_initWeak", func(rt *Runtime) {
		loc := rt.CPU.X[0]
		val := rt.CPU.X[1]
		if loc != 0 {
			rt.Mem.Write64(loc, val)
			rt.WeakRefs[loc] = val
		}
		rt.CPU.X[0] = val
	})
	rt.RegisterSymbol("_objc_storeWeak", func(rt *Runtime) {
		loc := rt.CPU.X[0]
		val := rt.CPU.X[1]
		if loc != 0 {
			rt.Mem.Write64(loc, val)
			rt.WeakRefs[loc] = val
		}
		rt.CPU.X[0] = val
	})
	rt.RegisterSymbol("_objc_loadWeakRetained", func(rt *Runtime) {
		loc := rt.CPU.X[0]
		if loc == 0 {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = rt.Mem.Read64(loc)
	})
	rt.RegisterSymbol("_objc_copyWeak", func(rt *Runtime) {
		dst, src := rt.CPU.X[0], rt.CPU.X[1]
		if dst != 0 && src != 0 {
			v := rt.Mem.Read64(src)
			rt.Mem.Write64(dst, v)
		}
	})
	rt.RegisterSymbol("_objc_destroyWeak", func(rt *Runtime) {
		loc := rt.CPU.X[0]
		if loc != 0 {
			rt.Mem.Write64(loc, 0)
			delete(rt.WeakRefs, loc)
		}
	})

	// Property helpers
	rt.RegisterSymbol("_objc_getProperty", func(rt *Runtime) {
		self := rt.CPU.X[0]
		offset := rt.CPU.X[2]
		if self == 0 {
			rt.CPU.X[0] = 0
			return
		}
		rt.CPU.X[0] = rt.Mem.Read64(self + offset)
	})
	setProp := func(rt *Runtime) {
		self := rt.CPU.X[0]
		newVal := rt.CPU.X[2]
		offset := rt.CPU.X[3]
		if self != 0 {
			rt.Mem.Write64(self+offset, newVal)
		}
	}
	setPropCopy := func(rt *Runtime) {
		self := rt.CPU.X[0]
		newVal := rt.CPU.X[2]
		offset := rt.CPU.X[3]
		if self != 0 {
			if newVal != 0 && rt.Mem.Read64(newVal) == rt.StackBlockClass.Addr {
				newVal = rt.CopyBlock(newVal)
			}
			rt.Mem.Write64(self+offset, newVal)
		}
	}
	rt.RegisterSymbol("_objc_setProperty_atomic", setProp)
	rt.RegisterSymbol("_objc_setProperty_atomic_copy", setPropCopy)
	rt.RegisterSymbol("_objc_setProperty_nonatomic_copy", setPropCopy)

	// Class / Selector / Introspection
	rt.RegisterSymbol("_objc_opt_class", func(rt *Runtime) {
		obj := rt.CPU.X[0]
		if obj == 0 {
			rt.CPU.X[0] = 0
			return
		}
		if cls, ok := rt.ClassByAddr[obj]; ok && !cls.IsMeta {
			rt.CPU.X[0] = cls.Addr
			return
		}
		cls := rt.GetObjectClass(obj)
		if cls != nil {
			if cls.IsMeta {
				if realCls := rt.Classes[cls.Name]; realCls != nil {
					rt.CPU.X[0] = realCls.Addr
					return
				}
			}
			rt.CPU.X[0] = cls.Addr
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_objc_opt_isKindOfClass", func(rt *Runtime) {
		obj := rt.CPU.X[0]
		clsAddr := rt.CPU.X[1]
		target := rt.ClassByAddr[clsAddr]
		if rt.IsKindOfClass(obj, target) {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_objc_getClass", func(rt *Runtime) {
		name := rt.Mem.ReadCString(rt.CPU.X[0])
		if cls, ok := rt.Classes[name]; ok {
			rt.CPU.X[0] = cls.Addr
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_objc_lookUpClass", func(rt *Runtime) {
		name := rt.Mem.ReadCString(rt.CPU.X[0])
		if cls, ok := rt.Classes[name]; ok {
			rt.CPU.X[0] = cls.Addr
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_class_getSuperclass", func(rt *Runtime) {
		cls := rt.ClassByAddr[rt.CPU.X[0]]
		if cls != nil && cls.Super != nil {
			rt.CPU.X[0] = cls.Super.Addr
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_sel_registerName", func(rt *Runtime) {
		name := rt.Mem.ReadCString(rt.CPU.X[0])
		rt.CPU.X[0] = rt.RegisterSelector(name)
	})
	rt.RegisterSymbol("_objc_setAssociatedObject", func(rt *Runtime) {
		obj, key, val := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		if obj == 0 {
			return
		}
		m := rt.Assoc[obj]
		if m == nil {
			m = make(map[uint64]uint64)
			rt.Assoc[obj] = m
		}
		if val == 0 {
			delete(m, key)
		} else {
			m[key] = val
		}
	})
	rt.RegisterSymbol("_objc_getAssociatedObject", func(rt *Runtime) {
		obj, key := rt.CPU.X[0], rt.CPU.X[1]
		if m := rt.Assoc[obj]; m != nil {
			rt.CPU.X[0] = m[key]
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_objc_retainBlock", func(rt *Runtime) {
		rt.CPU.X[0] = rt.CopyBlock(rt.CPU.X[0])
	})
	rt.RegisterSymbol("__Block_copy", func(rt *Runtime) {
		rt.CPU.X[0] = rt.CopyBlock(rt.CPU.X[0])
	})
	rt.RegisterSymbol("__Block_release", noopVoid)
	rt.RegisterSymbol("__Block_object_assign", func(rt *Runtime) {
		dst, src, flags := rt.CPU.X[0], rt.CPU.X[1], rt.CPU.X[2]
		if dst == 0 {
			return
		}
		// BLOCK_FIELD_IS_BLOCK = 7, BLOCK_FIELD_IS_BYREF = 8
		switch flags & 0x1f {
		case 7:
			rt.Mem.Write64(dst, rt.CopyBlock(src))
		case 8:
			// Copy __block byref struct if on stack
			rt.Mem.Write64(dst, rt.copyByref(src))
		default:
			rt.Mem.Write64(dst, src)
		}
	})
	rt.RegisterSymbol("__Block_object_dispose", noopVoid)
	rt.RegisterSymbol("_objc_enumerationMutation", func(rt *Runtime) {
		rt.Log("[objc] WARNING: collection mutated during enumeration")
	})
	rt.RegisterSymbol("_objc_exception_throw", func(rt *Runtime) {
		ex := rt.CPU.X[0]
		reason := rt.GoString(rt.CallObjC(ex, "reason"))
		name := rt.GoString(rt.CallObjC(ex, "name"))
		rt.Log("[objc] EXCEPTION THROWN: %s: %s (ptr=0x%x LR=0x%x)", name, reason, ex, rt.CPU.X[30])
	})
	rt.RegisterSymbol("_objc_begin_catch", func(rt *Runtime) {})
	rt.RegisterSymbol("_objc_end_catch", noopVoid)
	rt.RegisterSymbol("_objc_setHook_getClass", noopVoid)
	rt.RegisterSymbol("_class_copyProtocolList", func(rt *Runtime) {
		outCnt := rt.CPU.X[1]
		if outCnt != 0 {
			rt.Mem.Write32(outCnt, 0)
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_class_getProperty", func(rt *Runtime) {
		cls := rt.ClassByAddr[rt.CPU.X[0]]
		name := rt.Mem.ReadCString(rt.CPU.X[1])
		for cur := cls; cur != nil; cur = cur.Super {
			if p, ok := cur.Props[name]; ok {
				rt.CPU.X[0] = rt.Mem.AllocCString(p.Attrs)
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_property_getAttributes", func(rt *Runtime) {
		// We returned the attrs CString ptr from class_getProperty!
	})
	rt.RegisterSymbol("_protocol_getName", func(rt *Runtime) {
		p := rt.CPU.X[0]
		if p != 0 {
			rt.CPU.X[0] = rt.Mem.Read64(p + 8)
		}
	})

	// Dynamic Objective-C class creation & introspection (used by Rust objc2/tao/wry, Swift, React Native, etc.)
	ivarByHandle := map[uint64]*IvarEntry{}
	methodByHandle := map[uint64]*MethodEntry{}
	protoByName := map[string]uint64{}
	rt.RegisterSymbol("_objc_allocateClassPair", func(rt *Runtime) {
		superAddr := rt.CPU.X[0]
		name := rt.Mem.ReadCString(rt.CPU.X[1])
		if name == "" {
			rt.CPU.X[0] = 0
			return
		}
		if _, exists := rt.Classes[name]; exists {
			rt.CPU.X[0] = 0
			return
		}
		superName := "NSObject"
		if sc := rt.ClassByAddr[superAddr]; sc != nil {
			superName = sc.Name
		}
		cls := rt.RegisterHostClass(name, superName)
		cls.IsHost = false
		if sc := rt.ClassByAddr[superAddr]; sc != nil {
			cls.Super = sc
			if cls.InstanceSize < sc.InstanceSize {
				cls.InstanceSize = sc.InstanceSize
			}
		}
		if cls.InstanceSize < 16 {
			cls.InstanceSize = 16
		}
		rt.CPU.X[0] = cls.Addr
	})
	rt.RegisterSymbol("_objc_registerClassPair", func(rt *Runtime) {
		if cls := rt.ClassByAddr[rt.CPU.X[0]]; cls != nil {
			rt.Classes[cls.Name] = cls
			rt.ClassByAddr[cls.Addr] = cls
			if cls.MetaAddr != 0 {
				if mc := rt.ClassByAddr[cls.MetaAddr]; mc != nil {
					rt.ClassByAddr[cls.MetaAddr] = mc
				}
			}
		}
	})
	rt.RegisterSymbol("_objc_disposeClassPair", func(rt *Runtime) {
		if cls := rt.ClassByAddr[rt.CPU.X[0]]; cls != nil {
			delete(rt.Classes, cls.Name)
		}
	})
	rt.RegisterSymbol("_class_addMethod", func(rt *Runtime) {
		cls := rt.ClassByAddr[rt.CPU.X[0]]
		sel := rt.SelectorName(rt.CPU.X[1])
		imp := rt.CPU.X[2]
		types := rt.Mem.ReadCString(rt.CPU.X[3])
		if cls == nil || sel == "" || imp == 0 {
			rt.CPU.X[0] = 0
			return
		}
		if _, exists := cls.Methods[sel]; exists {
			rt.CPU.X[0] = 0
			return
		}
		cls.Methods[sel] = &MethodEntry{Name: sel, Types: types, GuestIMP: imp}
		rt.CPU.X[0] = 1
	})
	rt.RegisterSymbol("_class_replaceMethod", func(rt *Runtime) {
		cls := rt.ClassByAddr[rt.CPU.X[0]]
		sel := rt.SelectorName(rt.CPU.X[1])
		imp := rt.CPU.X[2]
		types := rt.Mem.ReadCString(rt.CPU.X[3])
		if cls == nil || sel == "" {
			rt.CPU.X[0] = 0
			return
		}
		var prev uint64
		if old := cls.Methods[sel]; old != nil {
			if old.GuestIMP != 0 {
				prev = old.GuestIMP
			} else {
				prev = old.HostAddr
			}
		}
		cls.Methods[sel] = &MethodEntry{Name: sel, Types: types, GuestIMP: imp}
		rt.CPU.X[0] = prev
	})
	rt.RegisterSymbol("_class_addIvar", func(rt *Runtime) {
		cls := rt.ClassByAddr[rt.CPU.X[0]]
		name := rt.Mem.ReadCString(rt.CPU.X[1])
		size := rt.CPU.X[2]
		log2Align := rt.CPU.X[3]
		typ := rt.Mem.ReadCString(rt.CPU.X[4])
		if cls == nil || name == "" {
			rt.CPU.X[0] = 0
			return
		}
		if cls.Ivars == nil {
			cls.Ivars = map[string]*IvarEntry{}
		}
		align := uint64(1)
		if log2Align < 16 {
			align = uint64(1) << log2Align
		}
		if align < 1 {
			align = 1
		}
		off := cls.InstanceSize
		if off < 8 {
			off = 8
		}
		if rem := off % align; rem != 0 {
			off += align - rem
		}
		if size == 0 {
			size = 8
		}
		cls.Ivars[name] = &IvarEntry{Name: name, Type: typ, Offset: off}
		cls.InstanceSize = off + size
		rt.CPU.X[0] = 1
	})
	rt.RegisterSymbol("_class_getInstanceVariable", func(rt *Runtime) {
		cls := rt.ClassByAddr[rt.CPU.X[0]]
		name := rt.Mem.ReadCString(rt.CPU.X[1])
		for cur := cls; cur != nil; cur = cur.Super {
			if iv, ok := cur.Ivars[name]; ok {
				h := rt.Mem.Calloc(1, 32)
				rt.Mem.Write64(h, iv.Offset)
				ivarByHandle[h] = iv
				rt.CPU.X[0] = h
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_ivar_getOffset", func(rt *Runtime) {
		if iv, ok := ivarByHandle[rt.CPU.X[0]]; ok {
			rt.CPU.X[0] = iv.Offset
			return
		}
		if rt.CPU.X[0] != 0 {
			rt.CPU.X[0] = rt.Mem.Read64(rt.CPU.X[0])
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_ivar_getName", func(rt *Runtime) {
		if iv, ok := ivarByHandle[rt.CPU.X[0]]; ok {
			rt.CPU.X[0] = rt.Mem.AllocCString(iv.Name)
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_ivar_getTypeEncoding", func(rt *Runtime) {
		if iv, ok := ivarByHandle[rt.CPU.X[0]]; ok {
			rt.CPU.X[0] = rt.Mem.AllocCString(iv.Type)
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_class_addProtocol", func(rt *Runtime) {
		cls := rt.ClassByAddr[rt.CPU.X[0]]
		proto := rt.CPU.X[1]
		if cls != nil && proto != 0 {
			pname := rt.Mem.ReadCString(rt.Mem.Read64(proto + 8))
			if pname != "" {
				cls.Protocols = append(cls.Protocols, pname)
			}
		}
		rt.CPU.X[0] = 1
	})
	rt.RegisterSymbol("_objc_getProtocol", func(rt *Runtime) {
		name := rt.Mem.ReadCString(rt.CPU.X[0])
		if name == "" {
			rt.CPU.X[0] = 0
			return
		}
		if p, ok := protoByName[name]; ok {
			rt.CPU.X[0] = p
			return
		}
		p := rt.Mem.Calloc(1, 32)
		rt.Mem.Write64(p+8, rt.Mem.AllocCString(name))
		protoByName[name] = p
		rt.CPU.X[0] = p
	})
	rt.RegisterSymbol("_class_conformsToProtocol", func(rt *Runtime) {
		cls := rt.ClassByAddr[rt.CPU.X[0]]
		proto := rt.CPU.X[1]
		if cls == nil || proto == 0 {
			rt.CPU.X[0] = 0
			return
		}
		pname := rt.Mem.ReadCString(rt.Mem.Read64(proto + 8))
		for cur := cls; cur != nil; cur = cur.Super {
			for _, pr := range cur.Protocols {
				if pr == pname {
					rt.CPU.X[0] = 1
					return
				}
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_class_respondsToSelector", func(rt *Runtime) {
		cls := rt.ClassByAddr[rt.CPU.X[0]]
		sel := rt.SelectorName(rt.CPU.X[1])
		if cls != nil && sel != "" && rt.LookupMethod(cls, sel) != nil {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_class_getInstanceSize", func(rt *Runtime) {
		if cls := rt.ClassByAddr[rt.CPU.X[0]]; cls != nil {
			rt.CPU.X[0] = cls.InstanceSize
		} else {
			rt.CPU.X[0] = 16
		}
	})
	rt.RegisterSymbol("_class_getName", func(rt *Runtime) {
		if cls := rt.ClassByAddr[rt.CPU.X[0]]; cls != nil {
			rt.CPU.X[0] = rt.Mem.AllocCString(cls.Name)
		} else {
			rt.CPU.X[0] = rt.Mem.AllocCString("nil")
		}
	})
	rt.RegisterSymbol("_sel_getName", func(rt *Runtime) {
		rt.CPU.X[0] = rt.Mem.AllocCString(rt.SelectorName(rt.CPU.X[0]))
	})
	rt.RegisterSymbol("_object_getClass", func(rt *Runtime) {
		obj := rt.CPU.X[0]
		if obj == 0 {
			rt.CPU.X[0] = 0
			return
		}
		if cls, ok := rt.ClassByAddr[obj]; ok && !cls.IsMeta && cls.MetaAddr != 0 {
			rt.CPU.X[0] = cls.MetaAddr
			return
		}
		if cls := rt.GetObjectClass(obj); cls != nil {
			rt.CPU.X[0] = cls.Addr
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_object_getClassName", func(rt *Runtime) {
		if cls := rt.GetObjectClass(rt.CPU.X[0]); cls != nil {
			rt.CPU.X[0] = rt.Mem.AllocCString(cls.Name)
		} else {
			rt.CPU.X[0] = rt.Mem.AllocCString("nil")
		}
	})
	rt.RegisterSymbol("_objc_getMetaClass", func(rt *Runtime) {
		name := rt.Mem.ReadCString(rt.CPU.X[0])
		if cls := rt.Classes[name]; cls != nil {
			rt.CPU.X[0] = cls.MetaAddr
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.RegisterSymbol("_class_getInstanceMethod", func(rt *Runtime) {
		cls := rt.ClassByAddr[rt.CPU.X[0]]
		sel := rt.SelectorName(rt.CPU.X[1])
		if cls != nil && sel != "" {
			if m := rt.LookupMethod(cls, sel); m != nil {
				h := rt.Mem.Calloc(1, 24)
				methodByHandle[h] = m
				rt.CPU.X[0] = h
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_class_getClassMethod", func(rt *Runtime) {
		cls := rt.ClassByAddr[rt.CPU.X[0]]
		sel := rt.SelectorName(rt.CPU.X[1])
		if cls != nil && sel != "" {
			if mc := rt.ClassByAddr[cls.MetaAddr]; mc != nil {
				if m := rt.LookupMethod(mc, sel); m != nil {
					h := rt.Mem.Calloc(1, 24)
					methodByHandle[h] = m
					rt.CPU.X[0] = h
					return
				}
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_method_getImplementation", func(rt *Runtime) {
		if m, ok := methodByHandle[rt.CPU.X[0]]; ok {
			if m.GuestIMP != 0 {
				rt.CPU.X[0] = m.GuestIMP
			} else {
				rt.CPU.X[0] = m.HostAddr
			}
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_method_setImplementation", func(rt *Runtime) {
		if m, ok := methodByHandle[rt.CPU.X[0]]; ok {
			old := m.GuestIMP
			if old == 0 {
				old = m.HostAddr
			}
			m.GuestIMP = rt.CPU.X[1]
			m.HostIMP = nil
			rt.CPU.X[0] = old
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.RegisterSymbol("_method_exchangeImplementations", func(rt *Runtime) {
		m1, ok1 := methodByHandle[rt.CPU.X[0]]
		m2, ok2 := methodByHandle[rt.CPU.X[1]]
		if ok1 && ok2 {
			m1.GuestIMP, m2.GuestIMP = m2.GuestIMP, m1.GuestIMP
			m1.HostIMP, m2.HostIMP = m2.HostIMP, m1.HostIMP
			m1.HostAddr, m2.HostAddr = m2.HostAddr, m1.HostAddr
		}
	})
}

func (rt *Runtime) CopyBlock(block uint64) uint64 {
	if block == 0 {
		return 0
	}
	isa := rt.Mem.Read64(block)
	if isa != rt.StackBlockClass.Addr {
		return block
	}
	flags := rt.Mem.Read32(block + 8)
	desc := rt.Mem.Read64(block + 24)
	size := uint64(32)
	if desc != 0 {
		if s := rt.Mem.Read64(desc + 8); s > 32 && s < 65536 {
			size = s
		}
	}
	nptr := rt.Mem.Malloc(size)
	if raw := rt.Mem.ReadBytes(block, size); raw != nil {
		rt.Mem.WriteBytes(nptr, raw)
	}
	rt.Mem.Write64(nptr, rt.MallocBlockClass.Addr)
	if (flags&(1<<25)) != 0 && desc != 0 {
		copyHelper := rt.Mem.Read64(desc + 16)
		if copyHelper != 0 {
			_, _ = rt.CPU.Call(copyHelper, nptr, block)
		}
	}
	return nptr
}

func (rt *Runtime) copyByref(src uint64) uint64 {
	if src == 0 {
		return 0
	}
	forwarding := rt.Mem.Read64(src + 8)
	if forwarding != 0 && forwarding != src {
		return forwarding
	}
	// If already on heap, keep it
	if src >= mem.HeapBase && src < mem.HeapBase+mem.HeapSize {
		return src
	}
	flags := rt.Mem.Read32(src + 16)
	size := uint64(rt.Mem.Read32(src + 20))
	if size < 24 || size > 65536 {
		size = 40
	}
	nptr := rt.Mem.Malloc(size)
	if raw := rt.Mem.ReadBytes(src, size); raw != nil {
		rt.Mem.WriteBytes(nptr, raw)
	}
	rt.Mem.Write64(nptr+8, nptr)
	rt.Mem.Write64(src+8, nptr)
	if (flags & (1 << 25)) != 0 {
		copyHelper := rt.Mem.Read64(src + 24)
		if copyHelper != 0 {
			_, _ = rt.CPU.Call(copyHelper, nptr, src)
		}
	}
	return nptr
}

func (rt *Runtime) registerNSObjectMethods() {
	rt.AddClassMethod("NSObject", "alloc", func(rt *Runtime, self uint64, sel string) {
		cls := rt.ClassByAddr[self]
		rt.CPU.X[0] = rt.AllocInstance(cls)
	})
	rt.AddClassMethod("NSObject", "allocWithZone:", func(rt *Runtime, self uint64, sel string) {
		cls := rt.ClassByAddr[self]
		rt.CPU.X[0] = rt.AllocInstance(cls)
	})
	rt.AddClassMethod("NSObject", "new", func(rt *Runtime, self uint64, sel string) {
		cls := rt.ClassByAddr[self]
		inst := rt.AllocInstance(cls)
		rt.CPU.X[0] = rt.CallObjC(inst, "init")
	})
	rt.AddClassMethod("NSObject", "class", func(rt *Runtime, self uint64, sel string) {
		rt.CPU.X[0] = self
	})
	rt.AddClassMethod("NSObject", "superclass", func(rt *Runtime, self uint64, sel string) {
		cls := rt.ClassByAddr[self]
		if cls != nil && cls.Super != nil {
			rt.CPU.X[0] = cls.Super.Addr
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddClassMethod("NSObject", "isSubclassOfClass:", func(rt *Runtime, self uint64, sel string) {
		cur := rt.ClassByAddr[self]
		target := rt.ClassByAddr[rt.CPU.X[2]]
		for cur != nil {
			if cur == target || (target != nil && cur.Name == target.Name) {
				rt.CPU.X[0] = 1
				return
			}
			cur = cur.Super
		}
		rt.CPU.X[0] = 0
	})
	rt.AddClassMethod("NSObject", "instancesRespondToSelector:", func(rt *Runtime, self uint64, sel string) {
		cls := rt.ClassByAddr[self]
		s := rt.SelectorName(rt.CPU.X[2])
		if cls != nil && rt.LookupMethod(cls, s) != nil {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddClassMethod("NSObject", "respondsToSelector:", func(rt *Runtime, self uint64, sel string) {
		cls := rt.GetObjectClass(self)
		s := rt.SelectorName(rt.CPU.X[2])
		if cls != nil && rt.LookupMethod(cls, s) != nil {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddClassMethod("NSObject", "instanceMethodForSelector:", func(rt *Runtime, self uint64, sel string) {
		cls := rt.EnsureClassForMetadata(self)
		sname := rt.SelectorName(rt.CPU.X[2])
		if cls != nil {
			if m := rt.LookupMethod(cls, sname); m != nil {
				if m.GuestIMP != 0 {
					rt.CPU.X[0] = m.GuestIMP
				} else {
					rt.CPU.X[0] = m.HostAddr
				}
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddClassMethod("NSObject", "methodForSelector:", func(rt *Runtime, self uint64, sel string) {
		cls := rt.GetObjectClass(self)
		sname := rt.SelectorName(rt.CPU.X[2])
		if cls != nil {
			if m := rt.LookupMethod(cls, sname); m != nil {
				if m.GuestIMP != 0 {
					rt.CPU.X[0] = m.GuestIMP
				} else {
					rt.CPU.X[0] = m.HostAddr
				}
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddClassMethod("NSObject", "load", func(rt *Runtime, self uint64, sel string) {})
	rt.AddClassMethod("NSObject", "initialize", func(rt *Runtime, self uint64, sel string) {})
	rt.AddClassMethod("NSObject", "description", func(rt *Runtime, self uint64, sel string) {
		if cls := rt.ClassByAddr[self]; cls != nil {
			rt.CPU.X[0] = rt.MakeNSString(cls.Name)
		}
	})
	rt.AddClassMethod("NSObject", "conformsToProtocol:", func(rt *Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 1
	})

	// Instance methods
	rt.AddMethod("NSObject", "init", func(rt *Runtime, self uint64, sel string) {
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSObject", "self", func(rt *Runtime, self uint64, sel string) {
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSObject", "retain", func(rt *Runtime, self uint64, sel string) {
		rt.retain(self)
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSObject", "release", func(rt *Runtime, self uint64, sel string) {
		rt.release(self)
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSObject", "autorelease", func(rt *Runtime, self uint64, sel string) {
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSObject", "dealloc", func(rt *Runtime, self uint64, sel string) {})
	rt.AddMethod("NSObject", "class", func(rt *Runtime, self uint64, sel string) {
		if cls := rt.GetObjectClass(self); cls != nil {
			if cls.IsMeta {
				if real := rt.Classes[cls.Name]; real != nil {
					rt.CPU.X[0] = real.Addr
					return
				}
			}
			rt.CPU.X[0] = cls.Addr
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSObject", "superclass", func(rt *Runtime, self uint64, sel string) {
		if cls := rt.GetObjectClass(self); cls != nil && cls.Super != nil {
			rt.CPU.X[0] = cls.Super.Addr
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("NSObject", "isKindOfClass:", func(rt *Runtime, self uint64, sel string) {
		target := rt.ClassByAddr[rt.CPU.X[2]]
		if rt.IsKindOfClass(self, target) {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("NSObject", "isMemberOfClass:", func(rt *Runtime, self uint64, sel string) {
		cls := rt.GetObjectClass(self)
		target := rt.ClassByAddr[rt.CPU.X[2]]
		if cls != nil && target != nil && cls.Name == target.Name {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("NSObject", "respondsToSelector:", func(rt *Runtime, self uint64, sel string) {
		cls := rt.GetObjectClass(self)
		s := rt.SelectorName(rt.CPU.X[2])
		if cls != nil && rt.LookupMethod(cls, s) != nil {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("NSObject", "methodForSelector:", func(rt *Runtime, self uint64, sel string) {
		cls := rt.GetObjectClass(self)
		sname := rt.SelectorName(rt.CPU.X[2])
		if cls != nil {
			if m := rt.LookupMethod(cls, sname); m != nil {
				if m.GuestIMP != 0 {
					rt.CPU.X[0] = m.GuestIMP
				} else {
					rt.CPU.X[0] = m.HostAddr
				}
				return
			}
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSObject", "conformsToProtocol:", func(rt *Runtime, self uint64, sel string) {
		rt.CPU.X[0] = 1
	})
	rt.AddMethod("NSObject", "isEqual:", func(rt *Runtime, self uint64, sel string) {
		if self == rt.CPU.X[2] {
			rt.CPU.X[0] = 1
		} else {
			rt.CPU.X[0] = 0
		}
	})
	rt.AddMethod("NSObject", "hash", func(rt *Runtime, self uint64, sel string) {
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSObject", "copy", func(rt *Runtime, self uint64, sel string) {
		// Delegate to copyWithZone: if implemented, else return self
		cls := rt.GetObjectClass(self)
		if cls != nil && rt.LookupMethod(cls, "copyWithZone:") != nil {
			rt.CPU.X[0] = rt.CallObjC(self, "copyWithZone:", 0)
			return
		}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSObject", "mutableCopy", func(rt *Runtime, self uint64, sel string) {
		cls := rt.GetObjectClass(self)
		if cls != nil && rt.LookupMethod(cls, "mutableCopyWithZone:") != nil {
			rt.CPU.X[0] = rt.CallObjC(self, "mutableCopyWithZone:", 0)
			return
		}
		rt.CPU.X[0] = self
	})
	rt.AddMethod("NSObject", "description", func(rt *Runtime, self uint64, sel string) {
		cls := rt.GetObjectClass(self)
		name := "NSObject"
		if cls != nil {
			name = cls.Name
		}
		rt.CPU.X[0] = rt.MakeNSString(fmt.Sprintf("<%s: 0x%x>", name, self))
	})
	rt.AddMethod("NSObject", "debugDescription", func(rt *Runtime, self uint64, sel string) {
		rt.CPU.X[0] = rt.CallObjC(self, "description")
	})
	rt.AddMethod("NSObject", "performSelector:", func(rt *Runtime, self uint64, sel string) {
		s := rt.SelectorName(rt.CPU.X[2])
		rt.CPU.X[0] = rt.CallObjC(self, s)
	})
	rt.AddMethod("NSObject", "performSelector:withObject:", func(rt *Runtime, self uint64, sel string) {
		s := rt.SelectorName(rt.CPU.X[2])
		arg := rt.CPU.X[3]
		rt.CPU.X[0] = rt.CallObjC(self, s, arg)
	})
	rt.AddMethod("NSObject", "performSelector:withObject:withObject:", func(rt *Runtime, self uint64, sel string) {
		s := rt.SelectorName(rt.CPU.X[2])
		rt.CPU.X[0] = rt.CallObjC(self, s, rt.CPU.X[3], rt.CPU.X[4])
	})
	rt.AddMethod("NSObject", "performSelector:withObject:afterDelay:", func(rt *Runtime, self uint64, sel string) {
		s := rt.SelectorName(rt.CPU.X[2])
		arg := rt.CPU.X[3]
		delay := rt.CPU.GetD(0)
		rt.MainQueue = append(rt.MainQueue, DispatchTask{
			Due: time.Now().Add(time.Duration(delay * float64(time.Second))),
			Fn: func() {
				rt.CallObjC(self, s, arg)
			},
		})
	})
	rt.AddMethod("NSObject", "performSelectorOnMainThread:withObject:waitUntilDone:", func(rt *Runtime, self uint64, sel string) {
		s := rt.SelectorName(rt.CPU.X[2])
		arg := rt.CPU.X[3]
		wait := rt.CPU.X[4] != 0
		if wait {
			rt.CallObjC(self, s, arg)
		} else {
			rt.MainQueue = append(rt.MainQueue, DispatchTask{
				Fn: func() { rt.CallObjC(self, s, arg) },
			})
		}
	})
	rt.AddMethod("NSObject", "valueForKey:", func(rt *Runtime, self uint64, sel string) {
		key := rt.GoString(rt.CPU.X[2])
		if key == "" {
			rt.CPU.X[0] = 0
			return
		}
		cls := rt.GetObjectClass(self)
		if cls != nil {
			if m := rt.LookupMethod(cls, key); m != nil {
				// Box primitive return types into NSNumber (Apple KVC semantics!)
				retType := byte('@')
				if len(m.Types) > 0 {
					retType = m.Types[0]
				}
				switch retType {
				case 'd', 'f':
					if m.GuestIMP != 0 {
						savedV := rt.CPU.V
						selPtr := rt.RegisterSelector(key)
						// Call preserving D0 result
						savedX := rt.CPU.X
						savedSP := rt.CPU.SP
						savedPC := rt.CPU.PC
						savedN, savedZ, savedC, savedO := rt.CPU.N, rt.CPU.Z, rt.CPU.C, rt.CPU.O
						rt.CPU.SP = (rt.CPU.SP - 16) &^ 15
						rt.CPU.X[0] = self
						rt.CPU.X[1] = selPtr
						rt.CPU.X[30] = mem.SentinelRet
						rt.CPU.PC = m.GuestIMP
						_ = rt.CPU.RunUntil(mem.SentinelRet)
						var fv float64
						if retType == 'd' {
							fv = rt.CPU.GetD(0)
						} else {
							fv = float64(rt.CPU.GetS(0))
						}
						rt.CPU.X = savedX
						rt.CPU.SP = savedSP
						rt.CPU.PC = savedPC
						rt.CPU.V = savedV
						rt.CPU.N, rt.CPU.Z, rt.CPU.C, rt.CPU.O = savedN, savedZ, savedC, savedO
						if rt.BoxFloatFunc != nil {
							rt.CPU.X[0] = rt.BoxFloatFunc(fv)
						}
						return
					}
				case 'B', 'c':
					v := rt.CallObjC(self, key)
					if rt.BoxBoolFunc != nil {
						rt.CPU.X[0] = rt.BoxBoolFunc((v & 0xff) != 0)
					}
					return
				case 'i', 's', 'l', 'q', 'I', 'S', 'L', 'Q', 'C':
					v := rt.CallObjC(self, key)
					if rt.BoxIntFunc != nil {
						rt.CPU.X[0] = rt.BoxIntFunc(int64(v))
					}
					return
				default:
					rt.CPU.X[0] = rt.CallObjC(self, key)
					return
				}
			}
		}
		// Check ivar _key or key
		for cur := cls; cur != nil; cur = cur.Super {
			if iv, ok := cur.Ivars["_"+key]; ok {
				rt.CPU.X[0] = rt.Mem.Read64(self + iv.Offset)
				return
			}
			if iv, ok := cur.Ivars[key]; ok {
				rt.CPU.X[0] = rt.Mem.Read64(self + iv.Offset)
				return
			}
		}
		if ho := rt.HostObjs[self]; ho != nil {
			rt.CPU.X[0] = ho.Props[key]
			return
		}
		rt.CPU.X[0] = 0
	})
	rt.AddMethod("NSObject", "willChangeValueForKey:", func(rt *Runtime, self uint64, sel string) {})
	rt.AddMethod("NSObject", "didChangeValueForKey:", func(rt *Runtime, self uint64, sel string) {})
	rt.AddMethod("NSObject", "setValue:forKey:", func(rt *Runtime, self uint64, sel string) {
		val := rt.CPU.X[2]
		key := rt.GoString(rt.CPU.X[3])
		if key == "" {
			return
		}
		setter := "set" + strings.ToUpper(key[:1]) + key[1:] + ":"
		cls := rt.GetObjectClass(self)
		if cls != nil && rt.LookupMethod(cls, setter) != nil {
			rt.CallObjC(self, setter, val)
			return
		}
		for cur := cls; cur != nil; cur = cur.Super {
			if iv, ok := cur.Ivars["_"+key]; ok {
				rt.Mem.Write64(self+iv.Offset, val)
				return
			}
			if iv, ok := cur.Ivars[key]; ok {
				rt.Mem.Write64(self+iv.Offset, val)
				return
			}
		}
		ho := rt.EnsureHostObj(self)
		ho.Props[key] = val
	})
	rt.AddMethod("NSObject", "valueForKeyPath:", func(rt *Runtime, self uint64, sel string) {
		path := rt.GoString(rt.CPU.X[2])
		cur := self
		for _, part := range strings.Split(path, ".") {
			if cur == 0 {
				break
			}
			cur = rt.CallObjC(cur, "valueForKey:", rt.MakeNSString(part))
		}
		rt.CPU.X[0] = cur
	})
	rt.AddMethod("NSObject", "setValue:forKeyPath:", func(rt *Runtime, self uint64, sel string) {
		val := rt.CPU.X[2]
		path := rt.GoString(rt.CPU.X[3])
		parts := strings.Split(path, ".")
		cur := self
		for i := 0; i < len(parts)-1 && cur != 0; i++ {
			cur = rt.CallObjC(cur, "valueForKey:", rt.MakeNSString(parts[i]))
		}
		if cur != 0 {
			rt.CallObjC(cur, "setValue:forKey:", val, rt.MakeNSString(parts[len(parts)-1]))
		}
	})
	rt.AddMethod("NSObject", "addObserver:forKeyPath:options:context:", func(rt *Runtime, self uint64, sel string) {})
	rt.AddMethod("NSObject", "removeObserver:forKeyPath:", func(rt *Runtime, self uint64, sel string) {})
	rt.AddMethod("NSObject", "removeObserver:forKeyPath:context:", func(rt *Runtime, self uint64, sel string) {})
	rt.AddMethod("NSObject", "setValuesForKeysWithDictionary:", func(rt *Runtime, self uint64, sel string) {
		dict := rt.CPU.X[2]
		keys := rt.CallObjC(dict, "allKeys")
		cnt := rt.CallObjC(keys, "count")
		for i := uint64(0); i < cnt; i++ {
			k := rt.CallObjC(keys, "objectAtIndex:", i)
			v := rt.CallObjC(dict, "objectForKey:", k)
			rt.CallObjC(self, "setValue:forKey:", v, k)
		}
	})
	// Block copy/invoke methods
	for _, bcls := range []string{"__NSGlobalBlock__", "__NSStackBlock__", "__NSMallocBlock__"} {
		rt.AddMethod(bcls, "copy", func(rt *Runtime, self uint64, sel string) {
			rt.CPU.X[0] = rt.CopyBlock(self)
		})
		rt.AddMethod(bcls, "copyWithZone:", func(rt *Runtime, self uint64, sel string) {
			rt.CPU.X[0] = rt.CopyBlock(self)
		})
	}
}

// Helper for reading/writing CGRect (4 float64s in D0..D3)
func (rt *Runtime) ReadRectRegs() (x, y, w, h float64) {
	return rt.CPU.GetD(0), rt.CPU.GetD(1), rt.CPU.GetD(2), rt.CPU.GetD(3)
}

func (rt *Runtime) WriteRectRegs(x, y, w, h float64) {
	rt.CPU.SetD(0, x)
	rt.CPU.SetD(1, y)
	rt.CPU.SetD(2, w)
	rt.CPU.SetD(3, h)
}

// FormatString formats an ObjC/C printf-style format string reading args from ARM64 registers or stack.
// On Apple ARM64 iOS, variadic arguments are ALWAYS passed on the stack (8-byte slots starting at SP)!
// While fixed arguments are in X0..X7 / D0..D7.
func (rt *Runtime) FormatObjCString(fmtStr string, stackArgStart uint64) string {
	var b strings.Builder
	slot := uint64(0)
	readSlot := func() uint64 {
		v := rt.Mem.Read64(stackArgStart + slot*8)
		slot++
		return v
	}
	readFloatSlot := func() float64 {
		v := rt.Mem.Read64(stackArgStart + slot*8)
		slot++
		return math.Float64frombits(v)
	}

	for i := 0; i < len(fmtStr); i++ {
		if fmtStr[i] != '%' {
			b.WriteByte(fmtStr[i])
			continue
		}
		if i+1 < len(fmtStr) && fmtStr[i+1] == '%' {
			b.WriteByte('%')
			i++
			continue
		}
		// Parse flags, width, precision, length
		start := i
		i++
		for i < len(fmtStr) && strings.ContainsRune("-+ #0", rune(fmtStr[i])) {
			i++
		}
		for i < len(fmtStr) && (fmtStr[i] >= '0' && fmtStr[i] <= '9') {
			i++
		}
		if i < len(fmtStr) && fmtStr[i] == '.' {
			i++
			for i < len(fmtStr) && (fmtStr[i] >= '0' && fmtStr[i] <= '9') {
				i++
			}
		}
		lengthMod := ""
		for i < len(fmtStr) && (fmtStr[i] == 'l' || fmtStr[i] == 'h' || fmtStr[i] == 'z' || fmtStr[i] == 't' || fmtStr[i] == 'q') {
			lengthMod += string(fmtStr[i])
			i++
		}
		if i >= len(fmtStr) {
			b.WriteString(fmtStr[start:])
			break
		}
		spec := fmtStr[i]
		goFmt := fmtStr[start : i+1]
		// Strip length modifiers for Go fmt
		cleanFmt := "%" + strings.TrimRight(strings.TrimLeft(goFmt[1:len(goFmt)-1], ""), "lhzqt") + string(spec)
		switch spec {
		case '@':
			obj := readSlot()
			if obj == 0 {
				b.WriteString("(null)")
			} else if s := rt.GoString(obj); s != "" || rt.IsKindOfClass(obj, rt.NSStringClass) {
				b.WriteString(s)
			} else {
				desc := rt.CallObjC(obj, "description")
				b.WriteString(rt.GoString(desc))
			}
		case 's':
			ptr := readSlot()
			b.WriteString(rt.Mem.ReadCString(ptr))
		case 'd', 'i':
			v := readSlot()
			if strings.Contains(lengthMod, "l") || strings.Contains(lengthMod, "z") || strings.Contains(lengthMod, "q") {
				b.WriteString(fmt.Sprintf(strings.ReplaceAll(cleanFmt, "i", "d"), int64(v)))
			} else {
				b.WriteString(fmt.Sprintf(strings.ReplaceAll(cleanFmt, "i", "d"), int32(v)))
			}
		case 'u':
			v := readSlot()
			cf := strings.ReplaceAll(cleanFmt, "u", "d")
			if strings.Contains(lengthMod, "l") || strings.Contains(lengthMod, "z") || strings.Contains(lengthMod, "q") {
				b.WriteString(fmt.Sprintf(cf, v))
			} else {
				b.WriteString(fmt.Sprintf(cf, uint32(v)))
			}
		case 'x', 'X':
			v := readSlot()
			if strings.Contains(lengthMod, "l") || strings.Contains(lengthMod, "z") {
				b.WriteString(fmt.Sprintf(cleanFmt, v))
			} else {
				b.WriteString(fmt.Sprintf(cleanFmt, uint32(v)))
			}
		case 'p':
			v := readSlot()
			b.WriteString(fmt.Sprintf("0x%x", v))
		case 'f', 'F', 'e', 'E', 'g', 'G':
			f := readFloatSlot()
			b.WriteString(fmt.Sprintf(strings.ToLower(cleanFmt), f))
		case 'c':
			v := readSlot()
			b.WriteByte(byte(v))
		case 'C':
			v := readSlot()
			b.WriteRune(rune(uint16(v)))
		default:
			b.WriteString(goFmt)
		}
	}
	return b.String()
}

func (rt *Runtime) retain(ptr uint64) {
	if obj := rt.HostObjs[ptr]; obj != nil {
		obj.Retains++
	}
}

func (rt *Runtime) release(ptr uint64) {
	if obj := rt.HostObjs[ptr]; obj != nil && obj.Retains > 0 {
		obj.Retains--
	}
}
