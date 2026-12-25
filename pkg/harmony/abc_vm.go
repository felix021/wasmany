package harmony

import (
	"encoding/binary"
	"fmt"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/felix021/wasmany/internal/guesttime"
)

type pandaValKind uint8

const (
	pvUndef pandaValKind = iota
	pvNull
	pvBool
	pvInt
	pvFloat
	pvBigInt
	pvStr
	pvObj
	pvFunc
	pvArkComp
	pvComponent
	pvClass
	pvHole
	pvNamespace
	pvBuiltin
	pvApply
	pvAccessor
	pvPromise
	pvBind
	pvNative
	pvNativeXComponent
)

type pandaVal struct {
	kind    pandaValKind
	reused  bool
	i       int64 // integer or IEEE 754 bits for pvFloat
	s       string
	props   map[string]pandaVal
	members map[string]pandaVal // own properties of a callable, separate from its receiver
	fn      *PandaMethod
	env     *lexicalEnv
	object  *arkObjectIdentity
}

func pandaFloat(x float64) pandaVal    { return pandaVal{kind: pvFloat, i: int64(math.Float64bits(x))} }
func (v pandaVal) floatValue() float64 { return math.Float64frombits(uint64(v.i)) }

func (v pandaVal) asString() string {
	switch v.kind {
	case pvStr:
		return v.s
	case pvInt:
		return strconv.FormatInt(v.i, 10)
	case pvFloat:
		return formatNumber(v.floatValue())
	case pvBigInt:
		return v.bigIntString()
	case pvBool:
		if v.i != 0 {
			return "true"
		}
		return "false"
	case pvNull:
		return "null"
	default:
		return ""
	}
}

func (v pandaVal) asNumber() (float64, bool) {
	switch v.kind {
	case pvInt:
		return float64(v.i), true
	case pvFloat:
		return v.floatValue(), true
	case pvBool:
		return float64(v.i), true
	case pvStr:
		if f, err := strconv.ParseFloat(strings.TrimSpace(v.s), 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

type arkBuildFrame struct {
	hideNavTitle bool
	comp         string
	node         HarmonyNode
	list         *arkListBuild
	listKey      arkRenderKey
}

type arkRegisterFrame struct {
	regs [256]pandaVal
	argv [3]pandaVal
}

// Returning cleared interpreter frames between calls keeps guest objects
// out of the pool and lets Go reclaim idle frames during GC.
var arkRegisterPool = sync.Pool{New: func() any { return &arkRegisterFrame{} }}

type pandaExecCtx struct {
	navigation         *arkNavigation
	destination        *arkDestination
	navHooks           arkDestinationHooks
	hasNavDestination  bool
	seenNativeSurfaces map[uint64]bool
	newNativeSurfaces  []uint64
	xcomponentLayouts  map[uint64]*xcomponentLayout
	xcomponentOrder    []*arkNativeSurface
	registers          []*arkRegisterFrame
	activeCalls        int
	nativeSteps        uint64
	byteBufferBytes    int
	jobs               []*arkContinuation
	running            bool
	children           []arkChild
	previous           []arkChild
	previousIndex      map[arkChildKey]int
	repeatItem         *arkRepeatItem
	nextRepeat         int
	reusedChildren     map[int]bool
	callSite           arkConstructSite
	listOccurrences    map[arkRenderKey]int
	actionOccurrences  map[arkRenderKey]int
	itemActions        map[arkRenderKey]string
	liveLists          map[string]bool
	liveDataSources    map[string]bool
	newDataSources     []string
	newListPositions   []string
	viewControlActions map[string]string
	viewControlValues  map[string]string
	resetListWindow    bool
	constructor        *PandaMethod
	constructSite      arkConstructSite
	childOccurrences   map[arkChildKey]int
	viewOwner          int64
	viewAction         int
	branchScope        string
	building           bool
	paint              *arkPaintCapture
	trackViewWrites    bool
	viewDirty          bool
	routeFactory       pandaVal
	routeOwner         *PandaMethod
	moduleDepth        int
	superClass         pandaVal
	unsupported        string
	env                *lexicalEnv
	steps              int
	elements           int
	rt                 *Runtime
	pf                 *PandaFile
	thisProps          map[string]pandaVal
	stack              []arkBuildFrame
	rootKids           []HarmonyNode
	closures           map[string]pandaVal
	sliders            map[string]*sliderOptions
	nextAction         int
	gestureID          int
	loopSymbols        map[*PandaMethod]map[int]string
	lastCreated        *HarmonyNode
	watchDepth int
}

func (ctx *pandaExecCtx) pushContainer(comp string, nodeType string) {
	ctx.stack = append(ctx.stack, arkBuildFrame{
		comp: comp,
		node: HarmonyNode{Type: nodeType},
	})
	ctx.lastCreated = &ctx.stack[len(ctx.stack)-1].node
}

func (ctx *pandaExecCtx) popContainer() {
	if len(ctx.stack) == 0 {
		return
	}
	top := ctx.stack[len(ctx.stack)-1]
	if top.list != nil {
		top.list.position.total = top.node.TotalItems
		top.list.position.materializedAt = top.node.ScrollIndex
		if top.node.ScrollIndex >= top.node.TotalItems && top.node.ScrollIndex > 0 {
			top.list.position.index = 0
			ctx.resetListWindow = true
		} else if top.node.FirstIndex != arkListFirst(top.node.ScrollIndex, top.node.TotalItems, top.node.Height) {
			ctx.resetListWindow = true
		}
	}
	ctx.stack = ctx.stack[:len(ctx.stack)-1]
	if (top.comp == "Navigation" || top.comp == "NavDestination") && top.node.Text != "" && !top.hideNavTitle {
		title := HarmonyNode{Type: "Text", Text: top.node.Text, FontSize: 20, Bold: true}
		top.node.Children = append([]HarmonyNode{title}, top.node.Children...)
		top.node.Text = ""
	}
	ctx.appendLeaf(top.node)
	if len(ctx.stack) > 0 {
		ctx.lastCreated = &ctx.stack[len(ctx.stack)-1].node
	}
}

func (ctx *pandaExecCtx) appendLeaf(n HarmonyNode) *HarmonyNode {
	if len(ctx.stack) > 0 {
		frame := &ctx.stack[len(ctx.stack)-1]
		parent := &frame.node
		if frame.list != nil && !frame.list.repeated {
			index := parent.TotalItems
			parent.TotalItems++
			if index < parent.FirstIndex || index >= parent.FirstIndex+arkWindowSize(parent.Height) {
				ctx.lastCreated = &n
				return ctx.lastCreated
			}
		}
		parent.Children = append(parent.Children, n)
		ctx.lastCreated = &parent.Children[len(parent.Children)-1]
		return ctx.lastCreated
	}
	ctx.rootKids = append(ctx.rootKids, n)
	ctx.lastCreated = &ctx.rootKids[len(ctx.rootKids)-1]
	return ctx.lastCreated
}

func (pf *PandaFile) resolveStringByID(callerOff uint32, id16 uint16) string {
	if pf == nil || len(pf.RawData) == 0 {
		return ""
	}
	off := pf.resolveEntity(callerOff, id16)
	if off > 0 && int(off) < len(pf.RawData) {
		s, _ := readPandaString(pf.RawData, int(off))
		if isPrintableUTF8(s) {
			return s
		}
	}
	return ""
}

func (pf *PandaFile) findMethodByOffset(off uint32) *PandaMethod {
	if pf == nil || off == 0 {
		return nil
	}
	if pf.methodsByOffset == nil {
		pf.methodsByOffset = make(map[uint32]*PandaMethod)
		for ci := range pf.Classes {
			for mi := range pf.Classes[ci].Methods {
				m := &pf.Classes[ci].Methods[mi]
				if m.module == nil || m.module == pf {
					pf.methodsByOffset[m.MethodOff] = m
				}
			}
		}
	}
	return pf.methodsByOffset[off]
}

const (
	// Module entry points and decorators nest within normal calls, on top of
	// the guest's own recursion.
	maxArkCallDepth = 128
	// maxArkSteps stops runaway guest code. It bounds one event or build, which
	// blocks the Worker, to a fraction of a second.
	maxArkSteps = 2_000_000
)

// execPandaMethod interprets ArkCompiler Panda EcmaScript/ArkTS bytecode instructions
// to evaluate @State initializers, declarative ArkUI initialRender() trees, and onClick closures.
func (ctx *pandaExecCtx) execPandaMethod(pm *PandaMethod, depth int, args ...pandaVal) pandaVal {
	if ctx.running {
		return ctx.runPandaMethod(pm, depth, nil, args...)
	}
	ctx.running = true
	result := ctx.runPandaMethod(pm, depth, nil, args...)
	if len(ctx.jobs) > 0 {
		ctx.drainJobs()
	}
	ctx.running = false
	for _, frame := range ctx.registers {
		arkRegisterPool.Put(frame)
	}
	clear(ctx.registers)
	ctx.registers = ctx.registers[:0]
	return result
}

func (ctx *pandaExecCtx) runPandaMethod(pm *PandaMethod, depth int, resume *arkContinuation, args ...pandaVal) pandaVal {
	if depth > maxArkCallDepth {
		ctx.unsupported = "ArkTS call depth limit"
		return pandaVal{}
	}
	if pm == nil || len(pm.Code) == 0 || pm.NumVRegs < 0 || pm.NumVRegs > 253 {
		ctx.unsupported = "ArkTS method or register limit"
		return pandaVal{}
	}
	if pm.module != nil && pm.module != ctx.pf {
		prev := ctx.pf
		ctx.pf = pm.module
		defer func() { ctx.pf = prev }()
	}
	// A synchronous nested call borrows the next frame. Only an actual
	// suspension needs its own copy of the register file.
	slot := ctx.activeCalls
	if slot == len(ctx.registers) {
		ctx.registers = append(ctx.registers, arkRegisterPool.Get().(*arkRegisterFrame))
	}
	frame := ctx.registers[slot]
	ctx.activeCalls++
	// Registers at and above used are still zero: every write below raises it,
	// so returning clears what the call wrote and not all 256 registers.
	// Operands are unchecked guest bytes and may name any register.
	used := min(pm.NumVRegs+3+len(args), len(frame.regs))
	defer func() {
		clear(frame.regs[:used])
		clear(frame.argv[:])
		ctx.activeCalls--
	}()
	regs := &frame.regs
	superCalled := false
	self := pandaVal{kind: pvObj, props: ctx.thisProps, s: "this"}
	regs[pm.NumVRegs+2] = self
	copy(regs[pm.NumVRegs+3:], args)
	env := ctx.env
	var acc, awaited pandaVal
	start := 0
	if resume != nil {
		env, awaited, start = resume.env, resume.awaited, resume.pc
		used = max(used, copy(regs[:], resume.regs))
	}
	for pc := start; pc >= 0 && pc < len(pm.Code) && ctx.unsupported == ""; {
		ins := pm.Code[pc:]
		op := ins[0]
		width := arkWidth(ins)
		ctx.steps++
		if ctx.steps&4095 == 0 {
			guesttime.Yield()
		}
		fail := func() { ctx.unsupported = fmt.Sprintf("%s +%d (0x%02x)", pm.Name, pc, op) }
		if ctx.steps > maxArkSteps {
			ctx.unsupported = fmt.Sprintf("%s +%d (ArkTS instruction limit)", pm.Name, pc)
			break
		}
		if width == 0 || width > len(ins) {
			fail()
			break
		}
		next := pc + width
		if paint := ctx.paint; paint != nil && !paint.excluded && !safePaintOpcode(op) {
			paint.excluded = true
		}
		id := func(i int) uint16 { return binary.LittleEndian.Uint16(ins[i:]) }
		symbol := func(i int) string {
			if ctx.loopSymbols == nil {
				return ctx.pf.resolveStringByID(pm.MethodOff, id(i))
			}
			cache := ctx.loopSymbols[pm]
			if cache == nil {
				cache = make(map[int]string)
				ctx.loopSymbols[pm] = cache
			}
			if sym, ok := cache[pc]; ok {
				return sym
			}
			sym := ctx.pf.resolveStringByID(pm.MethodOff, id(i))
			cache[pc] = sym
			return sym
		}
		switch op {
		case 0xae:
			acc = newPromise()
		case 0xc4:
			if regs[ins[1]].kind != pvPromise {
				fail()
				break
			}
			awaited = acc
		case 0xc3:
			promise := regs[ins[1]]
			if promise.kind != pvPromise || len(ctx.jobs) >= 256 {
				fail()
				break
			}
			ctx.jobs = append(ctx.jobs, &arkContinuation{method: pm, pc: next, moduleDepth: ctx.moduleDepth, regs: slices.Clone(regs[:used]), env: env, args: append([]pandaVal(nil), args...), receiver: self, awaited: awaited})
			return promise
		case 0xbf, 0xc0:
			if resume == nil || acc.kind != pvPromise {
				fail()
				break
			}
			if op == 0xbf {
				acc = awaited
				if awaited.kind == pvPromise {
					acc = awaited.props["result"]
				}
			} else {
				mode := int64(0)
				if awaited.kind == pvPromise && awaited.props["status"].i == 2 {
					mode = 1
				}
				acc = pandaVal{kind: pvInt, i: mode}
			}
		case 0xcd, 0xce:
			promise := regs[ins[1]]
			if promise.kind != pvPromise || promise.props["status"].i != 0 {
				fail()
				break
			}
			ctx.settlePromise(promise, acc, op == 0xce)
			acc = promise
		case 0xd5:
		case 0x70:
			acc = pandaVal{kind: pvHole}
		case 0x6f:
			acc = self
		case 0:
			acc = pandaVal{}
		case 1:
			acc = pandaVal{kind: pvNull}
		case 2, 3:
			acc = pandaBool(op == 2)
		case 4:
			acc = ctx.trackNapiReference(pandaVal{kind: pvObj, props: map[string]pandaVal{}})
		case 5, 0x80:
			acc = ctx.trackNapiReference(emptyArray())
		case 0x3a, 0x88:
			if acc.kind == pvStr {
				acc = ctx.stringProperty(acc.s, strconv.Itoa(int(id(width-2))))
				break
			}
			if acc.kind != pvObj {
				fail()
				break
			}
			index := int(id(width - 2))
			if acc.isTypedArray() {
				acc = acc.loadTypedElement(index)
			} else {
				acc = acc.props[strconv.Itoa(index)]
			}
		case 0x37, 0x85:
			obj := regs[ins[width-1]]
			if obj.kind == pvStr {
				acc = ctx.stringProperty(obj.s, acc.asString())
				break
			}
			if obj.kind != pvObj {
				fail()
				break
			}
			key := acc.asString()
			if obj.isTypedArray() {
				if index, ok := arkByteIndex(key); ok {
					acc = obj.loadTypedElement(index)
					break
				}
			}
			acc = ctx.readProperty(obj, obj.props[key], depth)
		case 0x38, 0x78, 0x86, 0xc8:
			obj, key := regs[ins[width-2]], regs[ins[width-1]]
			if obj.kind == pvFunc {
				obj.props = obj.members
			}
			if obj.props == nil || key.kind > pvStr {
				fail()
				break
			}
			name := key.asString()
			ctx.viewDirty = ctx.viewDirty || ctx.trackViewWrites
			if obj.isTypedArray() {
				if i, ok := arkByteIndex(name); ok {
					obj.storeIndex(i, acc)
					break
				}
			}
			if obj.s == "array" {
				if i, err := strconv.ParseUint(name, 10, 32); err == nil && i < 1<<32-1 && strconv.FormatUint(i, 10) == name {
					obj.storeIndex(int(i), acc)
					break
				}
			}
			if op != 0x38 && op != 0x86 || !ctx.setAccessor(obj, name, acc, depth) {
				obj.props[name] = acc
			}
		case 0x79, 0xcb, 0x3b, 0x89:
			ctx.viewDirty = ctx.viewDirty || ctx.trackViewWrites
			if !regs[ins[width-3]].storeIndex(int(id(width-2)), acc) {
				fail()
			}
		case 6, 0x81, 7:
			var ok bool
			acc, ok = ctx.pf.literal(ctx.pf.resolveEntity(pm.MethodOff, id(width-2)), op != 7)
			if !ok {
				fail()
			} else {
				acc = ctx.trackNapiReference(acc)
			}
		case 9, 0xb6:
			env = &lexicalEnv{parent: env, slots: make([]pandaVal, int(ins[1]))}
			acc = pandaVal{kind: pvObj}
		case 0x69:
			if env == nil {
				fail()
				break
			}
			env = env.parent
		case 0x3c, 0x3d, 0x8a, 0x8b:
			level, slot := ins[1]&15, ins[1]>>4
			if width == 3 {
				level, slot = ins[1], ins[2]
			}
			scope := env
			for ; level > 0 && scope != nil; level-- {
				scope = scope.parent
			}
			if scope == nil || int(slot) >= len(scope.slots) {
				fail()
				break
			}
			if op == 0x3c || op == 0x8a {
				acc = scope.slots[slot]
			} else {
				scope.slots[slot] = acc
			}
		case 0xa:
			acc = pandaAdd(regs[ins[2]], acc)
		case 0xb:
			acc = pandaSub(regs[ins[2]], acc)
		case 0xc:
			acc = pandaMul(regs[ins[2]], acc)
		case 0xd, 0xe, 0x1b:
			a, ok := regs[ins[2]].toNumber()
			b, ok2 := acc.toNumber()
			if !ok || !ok2 {
				fail()
				break
			}
			switch op {
			case 0xd:
				acc = pandaFloat(a / b)
			case 0xe:
				acc = pandaFloat(math.Mod(a, b))
			case 0x1b:
				acc = pandaNumber(pandaPow(a, b))
			}
		case 0x11, 0x12, 0x13, 0x14:
			result, ok := pandaCompare(op, regs[ins[2]], acc)
			if !ok {
				fail()
				break
			}
			acc = pandaBool(result)
		case 0x6a:
			acc = pandaFloat(math.NaN())
		case 0x6b:
			acc = pandaFloat(math.Inf(1))
		case 0xf, 0x10:
			lhs := regs[ins[2]]
			if lhs.kind == pvNull || lhs.kind == pvUndef || acc.kind == pvNull || acc.kind == pvUndef {
				eq := (lhs.kind == pvNull || lhs.kind == pvUndef) && (acc.kind == pvNull || acc.kind == pvUndef)
				acc = pandaBool(eq == (op == 0xf))
			} else if lhs.kind == pvStr && acc.kind == pvStr {
				acc = pandaBool((lhs.s == acc.s) == (op == 0xf))
			} else if lhs.kind == acc.kind && lhs.identity() != 0 && acc.identity() != 0 {
				acc = pandaBool((lhs.identity() == acc.identity()) == (op == 0xf))
			} else {
				a, ok := lhs.toNumber()
				b, ok2 := acc.toNumber()
				if !ok || !ok2 {
					fail()
					break
				}
				acc = pandaBool((a == b) == (op == 0xf))
			}
		case 0x25:
			key := regs[ins[2]]
			props := acc.props
			if acc.kind == pvFunc {
				props = acc.members
			}
			if props == nil || key.kind > pvStr {
				fail()
				break
			}
			_, ok := props[key.asString()]
			acc = pandaBool(ok)
		case 0x26:
			obj := regs[ins[2]]
			switch acc.kind {
			case pvClass, pvFunc:
				found := false
				if obj.kind == pvObj {
					for level := 0; obj.fn != nil && level < maxArkCallDepth; level++ {
						if obj.fn == acc.fn {
							found = true
							break
						}
						obj = obj.members["super"]
					}
				}
				acc = pandaBool(found)
			case pvArkComp:
				switch acc.s {
				case "Array":
					acc = pandaBool(obj.s == "array")
				case "ArrayBuffer":
					acc = pandaBool(obj.isArrayBuffer())
				case "DataView":
					acc = pandaBool(obj.isDataView())
				case "Int8Array", "Uint8Array", "Uint8ClampedArray", "Int16Array", "Uint16Array", "Int32Array", "Uint32Array",
					"Float32Array", "Float64Array", "BigInt64Array", "BigUint64Array":
					acc = pandaBool(obj.isTypedArray() && obj.s == acc.s)
				case "Object":
					acc = pandaBool(obj.kind == pvObj || obj.kind == pvClass || obj.kind == pvFunc || obj.kind == pvPromise)
				case "Promise":
					acc = pandaBool(obj.kind == pvPromise)
				case "Map", "Set", "HashMap", "List", "ArrayList":
					acc = pandaBool(obj.s == acc.s)
				default:
					fail()
				}
			default:
				fail()
			}
		case 0x27, 0x28:
			lhs := regs[ins[2]]
			eq := false
			if lhs.kind == acc.kind {
				if lhs.kind == pvBigInt {
					eq = lhs.i == acc.i && lhs.s == acc.s
				} else {
					eq = lhs.asString() == acc.asString()
				}
			}
			if eq && (lhs.kind == pvObj || lhs.kind == pvNative || lhs.kind == pvPromise || lhs.kind == pvFunc || lhs.kind == pvClass) {
				eq = lhs.identity() != 0 && lhs.identity() == acc.identity()
			}
			if (lhs.kind == pvInt || lhs.kind == pvFloat) && (acc.kind == pvInt || acc.kind == pvFloat) {
				a, _ := lhs.asNumber()
				b, _ := acc.asNumber()
				eq = a == b
			}
			acc = pandaBool(eq == (op == 0x28))
		case 0x1c, 0x84:
			acc = pandaVal{kind: pvStr, s: acc.typeName()}
		case 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a:
			a, ok := regs[ins[2]].toNumber()
			b, ok2 := acc.toNumber()
			if !ok || !ok2 {
				fail()
				break
			}
			x, y := toInt32(a), toInt32(b)
			switch op {
			case 0x15:
				x <<= uint32(y) & 31
			case 0x16: // >>> yields an unsigned result
				acc = pandaVal{kind: pvInt, i: int64(uint32(x) >> (uint32(y) & 31))}
			case 0x17:
				x >>= uint32(y) & 31
			case 0x18:
				x &= y
			case 0x19:
				x |= y
			case 0x1a:
				x ^= y
			}
			if op != 0x16 {
				acc = pandaVal{kind: pvInt, i: int64(x)}
			}
		case 0x1d, 0x1e:
			if acc.kind == pvInt || acc.kind == pvFloat {
				break
			}
			value, ok := acc.toNumber()
			if !ok {
				fail()
				break
			}
			acc = pandaFloat(value)
		case 0x1f, 0x20, 0x21, 0x22:
			x, ok := acc.toNumber()
			if !ok {
				fail()
				break
			}
			switch op {
			case 0x1f:
				x = -x
			case 0x20:
				x = float64(^toInt32(x))
			case 0x21:
				x++
			case 0x22:
				x--
			}
			acc = pandaFloat(x)
		case 0x23, 0x24, 0xfb:
			if op == 0xfb && ins[1] >= 0x15 {
				index := int(ins[2])
				if width == 4 {
					index = int(id(2))
				}
				acc = ctx.moduleValue(pm, index, depth, true)
				if ctx.unsupported != "" {
					ctx.unsupported = fmt.Sprintf("%s +%d (lazy import %d, %s)", pm.Name, pc, index, ctx.unsupported)
				}
				break
			}
			acc = pandaBool(acc.truthy() == (op == 0x23 || op == 0xfb && ins[1] == 0x13))
		case 0x3f, 0x8c, 0x41:
			name := symbol(width - 2)
			acc = pandaVal{kind: pvArkComp, s: name}
		case 0x35, 0x75:
			base := regs[ins[width-1]]
			if base.kind != pvHole && base.kind != pvClass && !(base.kind == pvArkComp && (base.s == "ViewPU" || base.s == "XComponentController" || base.s == "NodeController" || base.s == "ChildProcess" || base.s == "UIAbility")) {
				fail()
				break
			}
			var ok bool
			acc, ok = ctx.pf.defineClass(ctx.pf.resolveEntity(pm.MethodOff, id(width-7)), ctx.pf.resolveEntity(pm.MethodOff, id(width-5)), env, base)
			if !ok {
				fail()
				break
			}
			if base.kind != pvHole && ctx.rt != nil {
				if ctx.rt.abcBases == nil {
					ctx.rt.abcBases = make(map[*PandaMethod]pandaVal)
				}
				for _, method := range acc.props["prototype"].props {
					if method.fn != nil {
						if _, exists := ctx.rt.abcBases[method.fn]; !exists {
							ctx.rt.abcBases[method.fn] = base
						}
					}
				}
			}
		case 0x46, 0x92:
			if ctx.rt == nil {
				fail()
				break
			}
			base, ok := ctx.rt.abcBases[pm]
			if !ok {
				fail()
				break
			}
			key := symbol(width - 2)
			if base.kind == pvArkComp {
				acc = pandaVal{kind: pvArkComp, s: base.s + "." + key}
			} else {
				acc = base.props["prototype"].props[key]
				if acc.kind == pvFunc {
					acc.props = self.props
				}
			}
		case 0xbc:
			target, key, get, set := regs[ins[1]], regs[ins[2]], regs[ins[3]], regs[ins[4]]
			if key.kind != pvStr || !defineAccessor(target, key.s, get, set) {
				fail()
				break
			}
			acc = target
		case 0x34:
			if acc.kind != pvClass && acc.kind != pvObj {
				fail()
				break
			}
			acc = ctx.trackNapiReference(pandaVal{kind: pvFunc, s: "method", fn: ctx.pf.findMethodByOffset(ctx.pf.resolveEntity(pm.MethodOff, id(2))), env: env, props: acc.props, members: map[string]pandaVal{}})
			if acc.fn == nil {
				fail()
			}
		case 0x33, 0x74:
			off := ctx.pf.resolveEntity(pm.MethodOff, id(width-3))
			acc = ctx.trackNapiReference(pandaVal{kind: pvFunc, fn: ctx.pf.findMethodByOffset(off), env: env, props: ctx.thisProps, members: map[string]pandaVal{}})
			if acc.fn == nil {
				fail()
			}
		case 0x3e:
			acc = pandaVal{kind: pvStr, s: symbol(1)}
		case 0x42, 0x49, 0x90, 0x93:
			if op == 0x49 || op == 0x93 {
				acc = self
			}
			prop := symbol(width - 2)
			if ctx.paint != nil && !(acc.kind == pvObj && acc.s == "this" && viewFrameworkMethod(prop)) {
				ctx.paint.observeProperty(acc, prop)
			}
			switch {
			case acc.kind == pvArkComp && (prop == "apply" || prop == "call"):
				acc = pandaVal{kind: pvApply, s: prop}
			case acc.kind == pvArkComp && acc.s == "ViewPU" && prop == "prototype":
				acc = pandaVal{kind: pvObj, props: map[string]pandaVal{"finalizeConstruction": {kind: pvArkComp, s: "ViewPU.finalizeConstruction"}}}
			case acc.kind == pvArkComp:
				if acc.s == "hilog.LogLevel" {
					level, ok := hiLogLevels[prop]
					if !ok {
						fail()
						break
					}
					acc = pandaVal{kind: pvInt, i: level}
				} else if acc.s == "preferences" && prop == "MAX_KEY_LENGTH" {
					acc = pandaVal{kind: pvInt, i: maxPreferenceKey}
				} else if acc.s == "preferences" && prop == "MAX_VALUE_LENGTH" {
					acc = pandaVal{kind: pvInt, i: maxPreferenceValue}
				} else if acc.s == "fileIo.OpenMode" || acc.s == "fileIo.WhenceType" {
					constants := arkFileModes
					if acc.s == "fileIo.WhenceType" {
						constants = arkFileWhence
					}
					value, ok := constants[prop]
					acc = pandaVal{}
					if ok {
						acc = arkInt(value)
					}
				} else if acc.s == "SliderChangeMode" || acc.s == "Axis" || acc.s == "SliderStyle" {
					constants := arkSliderChangeModes
					if acc.s == "Axis" {
						constants = arkAxisValues
					} else if acc.s == "SliderStyle" {
						constants = arkSliderStyles
					}
					if val, ok := constants[prop]; ok {
						acc = arkInt(val)
					} else {
						acc = pandaVal{}
					}
				} else if acc.s == "Color" {
					if c, ok := arkNamedColors[prop]; ok {
						acc = pandaVal{kind: pvStr, s: c}
					} else {
						acc = pandaVal{}
					}
				} else if acc.s == "PanDirection" || acc.s == "SourceType" || acc.s == "SourceTool" {
					constants := panDirections
					switch acc.s {
					case "SourceType":
						constants = gestureSourceTypes
					case "SourceTool":
						constants = gestureSourceTools
					}
					value, ok := constants[prop]
					if !ok {
						fail()
						break
					}
					acc = pandaVal{kind: pvInt, i: value}
				} else {
					acc = pandaVal{kind: pvArkComp, s: acc.s + "." + prop}
				}
			case acc.kind == pvObj && acc.s == "this" && viewFrameworkMethod(prop):
				acc = pandaVal{kind: pvArkComp, s: "ViewPU." + prop}
			case acc.kind == pvStr:
				acc = ctx.stringProperty(acc.s, prop)
			case prop == "toString" && (acc.kind == pvInt || acc.kind == pvFloat || acc.kind == pvBool || acc.kind == pvBigInt):
				acc = pandaVal{kind: pvBuiltin, s: prop}
			case acc.kind == pvPromise:
				acc = pandaVal{kind: pvBuiltin, s: prop}
			case acc.isDataView() && (strings.HasPrefix(prop, "get") || strings.HasPrefix(prop, "set")):
				acc = pandaVal{kind: pvBuiltin, s: prop}
			case acc.kind == pvObj && acc.s == "property" && (prop == "getUnmonitored" || prop == "set" || prop == "reset" || prop == "setObject" || prop == "declareWatch" || prop == "aboutToBeDeleted" || prop == "info"):
				acc = pandaVal{kind: pvBuiltin, s: "prop:" + prop}
			case acc.kind == pvNamespace:
				if ctx.rt == nil {
					fail()
					break
				}
				binding, name := ctx.pf.resolveExport(moduleLink{acc.s, prop})
				if binding == nil {
					ctx.unsupported = "unresolved namespace export " + name
					break
				}
				acc = ctx.readExport(binding, depth)
			case (acc.kind == pvNative || acc.kind == pvFunc || acc.kind == pvBuiltin) && (prop == "apply" || prop == "call"):
				acc = pandaVal{kind: pvApply, s: prop}
			case acc.kind == pvFunc && prop == "bind":
				acc.kind = pvBind
			case acc.kind == pvFunc:
				if prop == "prototype" && acc.members != nil && acc.members[prop].kind == pvUndef {
					acc.members[prop] = pandaVal{kind: pvObj, props: map[string]pandaVal{}}
				}
				acc = acc.members[prop]
			case acc.kind == pvObj && acc.s == "PanGestureOptions":
				switch prop {
				case "setFingers", "setDirection", "setDistance":
					acc = pandaVal{kind: pvArkComp, s: acc.s + "." + prop}
				default:
					acc = acc.props[prop]
				}
			case acc.kind == pvObj && (acc.s == "Scroller" || acc.s == "ArkPreferences" || acc.s == "NavPathStack" || acc.s == "ArkWindow" || acc.s == "XComponentController" || acc.s == "ArkPixelMap"):
				acc = pandaVal{kind: pvArkComp, s: acc.s + "." + prop}
			case acc.kind == pvObj && acc.isTypedArray():
				if index, ok := arkByteIndex(prop); ok {
					acc = acc.loadTypedElement(index)
				} else if prop == "set" && acc.s == "Uint8Array" {
					acc = pandaVal{kind: pvArkComp, s: "Uint8Array.set"}
				} else {
					acc = acc.props[prop]
				}
			case acc.kind == pvObj || acc.kind == pvClass:
				recv := acc
				var found bool
				acc, found = recv.props[prop]
				if recv.kind == pvClass {
					for parent := recv.members["super"]; !found && parent.kind == pvClass; parent = parent.members["super"] {
						acc, found = parent.props[prop]
					}
					if acc.kind == pvFunc {
						acc.props = recv.props
					}
				}
				if found {
					acc = ctx.readProperty(recv, acc, depth)
				}
				if !found && (recv.s == "array" || recv.s == "Set" || recv.s == "Map" || recv.s == "HashMap" || recv.s == "List" || recv.s == "ArrayList") {
					acc = pandaVal{kind: pvBuiltin, s: prop}
				}
				if !found && recv.s == "this" && ctx.moduleDepth == 0 && ctx.pf != nil && pm.classIndex >= 0 && pm.classIndex < len(ctx.pf.Classes) {
					methods := ctx.pf.Classes[pm.classIndex].Methods
					for i := range methods {
						name := methods[i].Name
						if name == prop || strings.HasSuffix(name, "#"+prop) {
							acc = pandaVal{kind: pvFunc, fn: &methods[i], props: recv.props, members: map[string]pandaVal{}}
							if recv.props != nil {
								recv.props[prop] = acc
							}
							break
						}
					}
				}
			default:
				kind := acc.typeName()
				if acc.kind == pvNull {
					kind = "null"
				}
				ctx.unsupported = fmt.Sprintf("%s +%d (read %s on %s)", pm.Name, pc, prop, kind)
			}
		case 0x43, 0x4a, 0x7a, 0x91, 0x94, 0xdb, 0xdc:
			recv := self
			pos := width - 2
			if op != 0x4a && op != 0x94 {
				recv = regs[ins[width-1]]
				pos--
			}
			key := symbol(pos)
			if recv.kind == pvFunc {
				recv.props = recv.members
			}
			if recv.props == nil || key == "" {
				fail()
				break
			}
			if recv.isTypedArray() {
				if index, ok := arkByteIndex(key); ok {
					recv.storeIndex(index, acc)
					break
				}
			}
			if (op == 0x43 || op == 0x4a || op == 0x91 || op == 0x94) && ctx.setAccessor(recv, key, acc, depth) {
				break
			}
			recv.props[key] = acc
			ctx.viewDirty = ctx.viewDirty || ctx.trackViewWrites
			if recv.kind == pvObj && recv.s == "this" {
				ctx.publishPageState(recv.props, key, acc)
			} else if recv.kind == pvObj {
				ctx.notifyObservedObjectMutated(recv, key, depth)
			}
		case 0x44:
			regs[ins[1]&15] = regs[ins[1]>>4]
			used = max(used, int(ins[1]&15)+1)
		case 0x45:
			regs[ins[1]] = regs[ins[2]]
			used = max(used, int(ins[1])+1)
		case 0x60:
			acc = regs[ins[1]]
		case 0x61:
			regs[ins[1]] = acc
			used = max(used, int(ins[1])+1)
		case 0x62:
			acc = pandaVal{kind: pvInt, i: int64(int32(binary.LittleEndian.Uint32(ins[1:])))}
		case 0x63:
			acc = pandaFloat(math.Float64frombits(binary.LittleEndian.Uint64(ins[1:])))
		case 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f, 0x30:
			start, recv := 2, self
			if op >= 0x2d {
				start, recv = 3, regs[ins[2]]
			}
			for i, r := range ins[start:width] {
				frame.argv[i] = regs[r]
			}
			ctx.callSite = arkConstructSite{method: pm, pc: pc}
			acc = ctx.dispatchArkCall(acc, recv, frame.argv[:width-start], depth)
		case 0x31, 0x73:
			first, count := int(ins[3]), int(ins[2])
			recv := self
			if op == 0x31 {
				recv = regs[first]
				first++
			}
			if first+count > len(regs) {
				fail()
				break
			}
			ctx.callSite = arkConstructSite{method: pm, pc: pc}
			acc = ctx.dispatchArkCall(acc, recv, regs[first:first+count], depth)
		case 0x64:
			return acc
		case 0x65:
			return pandaVal{}
		case 0x4d, 0x4e, 0x98, 0x4f, 0x50, 0x9a, 0x51, 0x9b, 0x9c, 0x58, 0x59:
			take := true
			switch op {
			case 0x4f, 0x50, 0x9a:
				take = !acc.truthy()
			case 0x51, 0x9b, 0x9c:
				take = acc.truthy()
			case 0x58:
				take = acc.kind == pvUndef
			case 0x59:
				take = acc.kind != pvUndef
			}
			if take {
				off := int(int8(ins[1]))
				if width == 3 {
					off = int(int16(id(1)))
				} else if width == 5 {
					off = int(int32(binary.LittleEndian.Uint32(ins[1:])))
				}
				next = pc + off
				if next < 0 || next >= len(pm.Code) {
					fail()
				}
			}
		case 0xba:
			ctx.callSite = arkConstructSite{method: pm, pc: pc}
			acc = ctx.dispatchArkCall(pandaVal{kind: pvApply, s: "apply"}, acc, []pandaVal{regs[ins[2]], regs[ins[3]]}, depth)
		case 0x6c, 0xcf, 0x7b, 0x7c, 0x7d, 0x7e, 0xfd:
			if op == 0x6c || op == 0xcf || op == 0xfd && ins[1] == 0xb {
				first := 0
				if op == 0xcf {
					first = int(ins[1])
				} else if op == 0xfd {
					first = int(id(2))
				}
				acc = ctx.trackNapiReference(emptyArray())
				for i := first; i < len(args); i++ {
					acc.storeIndex(i-first, args[i])
				}
				break
			}

			index := int(ins[1])
			code := op
			if op == 0xfd {
				index = int(id(2))
				code = ins[1] - 0xe + 0x7b
			}
			if code == 0x7b {
				if ctx.pf == nil || pm.classIndex < 0 || pm.classIndex >= len(ctx.pf.Classes) {
					fail()
					break
				}
				rec := ctx.pf.readModule(ctx.pf.Classes[pm.classIndex].moduleRecord)
				source := ctx.pf.request(rec, []byte{byte(index), byte(index >> 8)}, "").source
				if _, ok := ctx.pf.classesByName[source]; !ok {
					ctx.unsupported = "unresolved namespace " + source
					break
				}
				acc = pandaVal{kind: pvNamespace, s: source}
			} else if code == 0x7c {
				if ctx.rt == nil || ctx.pf == nil || pm.classIndex < 0 || pm.classIndex >= len(ctx.pf.Classes) {
					fail()
					break
				}
				m := ctx.module(&ctx.pf.Classes[pm.classIndex])
				m.started = true
				m.slots[index] = acc
			} else {
				acc = ctx.moduleValue(pm, index, depth, code == 0x7e)
				if ctx.unsupported != "" {
					ctx.unsupported = fmt.Sprintf("%s +%d (0x%02x, %s)", pm.Name, pc, op, ctx.unsupported)
				}
			}
		case 0xb9:
			array := regs[ins[2]]
			n := array.props["length"]
			if ctx.constructor != pm || superCalled || array.s != "array" || n.i < 0 || n.i > 253 {
				fail()
				break
			}
			superCalled = true
			if ctx.superClass.kind == pvClass {
				argv := make([]pandaVal, int(n.i))
				for i := range argv {
					argv[i] = array.props[strconv.Itoa(i)]
				}
				ctx.callConstructor(ctx.superClass, self.props, argv, depth)
			}
			acc = self
		case 0x32: // supercallthisrange
			if ctx.constructor != pm || superCalled || int(ins[2])+int(ins[3]) > len(regs) {
				fail()
				break
			}
			superCalled = true
			if ctx.superClass.kind == pvClass {
				first := int(ins[3])
				ctx.callConstructor(ctx.superClass, self.props, regs[first:first+int(ins[2])], depth)
			}
			acc = self
		case 0xfe:
			if ins[1] == 0 {
				name, message := acc.typeName(), acc.asString()
				if acc.kind == pvObj && acc.s == "error" {
					name = acc.props["name"].s
					message = acc.props["message"].s
				}
				owner := ""
				if ctx.pf != nil && pm.classIndex >= 0 && pm.classIndex < len(ctx.pf.Classes) {
					owner = ctx.pf.Classes[pm.classIndex].CleanName + " "
				}
				ctx.unsupported = fmt.Sprintf("%s%s +%d (throw %s: %.180s)", owner, pm.Name, pc, name, message)
			} else if ins[1] == 9 {
				if acc.kind == pvHole {
					fail()
				}
			} else if ctx.constructor != pm || !superCalled {
				fail()
			}
		case 8, 0x83:
			first, count := int(ins[width-1]), int(ins[width-2])
			if count < 1 || first+count > len(regs) {
				fail()
				break
			}
			previous := ctx.constructSite
			ctx.constructSite = arkConstructSite{method: pm, pc: pc}
			acc = ctx.construct(regs[first], regs[first+1:first+count], depth)
			ctx.constructSite = previous
		default:
			fail()
		}
		pc = next
	}
	return pandaVal{}
}

func (ctx *pandaExecCtx) invoke(fn pandaVal, depth int, args ...pandaVal) pandaVal {
	prev, owner := ctx.env, ctx.thisProps
	ctx.env, ctx.thisProps = fn.env, fn.props
	if fn.s == "method" {
		ctx.moduleDepth++
	}
	result := ctx.execPandaMethod(fn.fn, depth+1, args...)
	if fn.s == "method" {
		ctx.moduleDepth--
	}
	ctx.env, ctx.thisProps = prev, owner
	return result
}

func (ctx *pandaExecCtx) dispatchArkCall(callee pandaVal, recv pandaVal, args []pandaVal, depth int) pandaVal {
	if paint := ctx.paint; paint != nil && !paint.excluded &&
		(!paint.safeCall(callee, recv, args) || !ctx.paintOwnsLast(callee, paint)) {
		paint.excluded = true
	}
	if callee.kind == pvApply {
		if depth >= maxArkCallDepth || (recv.kind != pvNative && recv.kind != pvFunc && recv.kind != pvBuiltin && recv.kind != pvArkComp) {
			ctx.unsupported = "invalid Function." + callee.s
			return pandaVal{}
		}
		var receiver pandaVal
		if len(args) > 0 {
			receiver, args = args[0], args[1:]
		}
		if callee.s == "apply" && len(args) > 0 {
			array := args[0]
			args = nil
			if array.kind != pvNull && array.kind != pvUndef {
				length := array.props["length"]
				if length.kind != pvInt || length.i < 0 || length.i > 253 {
					ctx.unsupported = "invalid apply arguments"
					return pandaVal{}
				}
				args = make([]pandaVal, int(length.i))
				for i := range args {
					args[i] = array.props[strconv.Itoa(i)]
				}
			}
		}
		if recv.kind == pvFunc {
			recv.props = receiver.props
		}
		return ctx.dispatchArkCall(recv, receiver, args, depth+1)
	}
	if callee.kind == pvNative {
		return ctx.callNative(callee, recv, args, depth)
	}
	if callee.kind == pvBuiltin {
		if recv.s == "DataChangeListener" && ctx.rt != nil {
			ctx.rt.invalidateArkSnapshot()
			return pandaVal{}
		}
		if callee.props != nil && (callee.s == "resolvePromise" || callee.s == "rejectPromise") {
			var result pandaVal
			if len(args) > 0 {
				result = args[0]
			}
			ctx.settlePromise(pandaVal{kind: pvPromise, props: callee.props}, result, callee.s == "rejectPromise")
			return pandaVal{}
		}
		if recv.kind == pvPromise {
			return ctx.promiseChain(recv, callee.s, args)
		}
		if recv.isDataView() {
			return ctx.dataViewCall(recv, callee.s, args)
		}
		if recv.kind == pvObj && recv.s == "property" && strings.HasPrefix(callee.s, "prop:") {
			return ctx.propertyWrapperCall(recv, strings.TrimPrefix(callee.s, "prop:"), args, depth)
		}
		if recv.kind == pvStr {
			return ctx.stringCall(recv.s, callee.s, args)
		}
		if callee.s == "toString" && recv.kind >= pvBool && recv.kind <= pvStr {
			if len(args) == 0 {
				return pandaVal{kind: pvStr, s: recv.asString()}
			}
			if recv.kind == pvInt && args[0].kind == pvInt && args[0].i >= 2 && args[0].i <= 36 {
				return pandaVal{kind: pvStr, s: strconv.FormatInt(recv.i, int(args[0].i))}
			}
			ctx.unsupported = "unsupported toString radix"
			return pandaVal{}
		}

		if recv.s == "Set" && callee.s == "forEach" {
			return ctx.setForEach(recv, args, depth)
		}
		if (recv.s == "List" || recv.s == "ArrayList") && callee.s == "forEach" {
			return ctx.arrayCallback(recv, callee.s, args, depth)
		}
		if recv.s == "array" {
			switch callee.s {
			case "filter", "map", "some", "every", "find", "findIndex", "forEach", "reduce":
				return ctx.arrayCallback(recv, callee.s, args, depth)
			}
		}
		return ctx.collectionCall(recv, callee.s, args)
	}
	if callee.kind == pvBind && len(args) > 0 && args[0].kind == pvObj {
		callee.kind = pvFunc
		callee.props = args[0].props
		return callee
	}
	if callee.kind == pvFunc && callee.fn != nil {
		if recv.kind == pvFunc && recv.members != nil {
			callee.props = recv.members
		}
		return ctx.invoke(callee, depth, args...)
	}
	if callee.kind != pvArkComp {
		// ObservedPropertySimplePU.get() / .set(v) on @State wrapper objects
		if recv.kind == pvObj && recv.props != nil && recv.s == "property" {
			if len(args) == 1 {
				return ctx.propertyWrapperCall(recv, "set", args, depth)
			}
			return ctx.propertyWrapperCall(recv, "get", nil, depth)
		}
		return pandaVal{kind: pvUndef}
	}

	comp, meth, _ := strings.Cut(callee.s, ".")
	arg0Str := ""
	if len(args) > 0 {
		arg0Str = args[0].asString()
	}

	if meth == "onClick" && (comp != "Button" || ctx.lastCreated == nil || ctx.lastCreated.Type != "Button") {
		ctx.bindGesture("tap", args)
		return pandaVal{}
	}
	switch comp {
	case "Promise":
		if meth != "resolve" && meth != "reject" {
			ctx.unsupported = "unsupported Promise." + meth
			return pandaVal{}
		}
		var result pandaVal
		if len(args) > 0 {
			result = args[0]
		}
		if meth == "resolve" && result.kind == pvPromise {
			return result
		}
		promise := newPromise()
		ctx.settlePromise(promise, result, meth == "reject")
		return promise
	case "inputMethod", "InputMethodController":
		return ctx.inputMethod(comp, meth, args)
	case "fileIo":
		return ctx.fileIO(meth, args)
	case "ArkFile":
		if meth == "getParent" && recv.s == "ArkFile" && len(args) == 0 {
			return pandaVal{kind: pvStr, s: path.Dir(recv.props["path"].s)}
		}
	case "ArkFileStat":
		if recv.s == "ArkFileStat" && len(args) == 0 && (meth == "isFile" || meth == "isDirectory") {
			return pandaBool((recv.i != 0) == (meth == "isDirectory"))
		}
	case "preferences":
		return ctx.preferencesModule(meth, args)
	case "ArkPreferences":
		return ctx.preferencesCall(recv, meth, args)
	case "getContext":
		if ctx.rt != nil && len(args) <= 1 {
			return ctx.rt.applicationContext()
		}
		ctx.unsupported = "invalid getContext arguments"
		return pandaVal{}
	case "Uint8Array":
		if meth == "set" {
			return ctx.setByteView(recv, args)
		}
	case "PersistentStorage":
		return ctx.persistentStorage(meth, args)
	case "AppStorage":
		return ctx.appStorage(meth, args)
	case "hilog":
		switch meth {
		case "isLoggable":
			return pandaBool(ctx.rt != nil && ctx.rt.OnHiLog != nil)
		case "debug", "info", "warn", "error", "fatal":
			if len(args) < 3 {
				ctx.unsupported = "invalid hilog." + meth
				break
			}
			if ctx.rt != nil && ctx.rt.OnHiLog != nil {
				ctx.rt.OnHiLog(meth, args[1].asString(), args[2].asString())
			}
		default:
			ctx.unsupported = "unsupported hilog." + meth
		}
		return pandaVal{}
	case "UIContext":
		if meth == "getHostContext" && ctx.rt != nil && len(args) == 0 {
			return ctx.rt.applicationContext()
		}
		if meth == "getRouter" {
			return pandaVal{kind: pvArkComp, s: "router"}
		}
	case "WindowStage":
		return ctx.windowStageCall(meth, args)
	case "ArkWindow":
		return ctx.windowCall(meth, args)
	case "registerNamedRoute":
		if len(args) == 0 || args[0].kind != pvFunc {
			ctx.unsupported = "invalid route factory"
			break
		}
		if owner := ctx.routeOwner; owner != nil && args[0].fn.module == owner.module && args[0].fn.classIndex == owner.classIndex {
			ctx.routeFactory = args[0]
		}
	case "Reflect":
		switch meth {
		case "defineMetadata", "getMetadata", "getOwnMetadata", "hasMetadata", "hasOwnMetadata", "deleteMetadata":
			return ctx.metadata(meth, args)
		default:
			ctx.unsupported = "unsupported Reflect." + meth
		}
	case "Object":
		if meth == "assign" && len(args) > 0 && args[0].props != nil {
			for _, src := range args[1:] {
				if src.kind == pvNull || src.kind == pvUndef {
					continue
				}
				if src.kind != pvObj {
					ctx.unsupported = "unsupported Object.assign source"
					return pandaVal{}
				}
				for k, v := range src.props {
					if src.s == "array" && k == "length" {
						continue
					}
					args[0].props[k] = v
				}
			}
			return args[0]
		}
		if meth == "defineProperty" || meth == "getOwnPropertyDescriptor" {
			return ctx.objectProperty(meth, args)
		}
		ctx.unsupported = "unsupported Object." + meth
	case "LazyForEach":
		if meth == "create" {
			ctx.lazyEach(args, depth)
		}
		return pandaVal{}
	case "Gesture", "ForEach":
		return pandaVal{} // No extra layout node for modifiers or item builders.
	case "TapGesture", "LongPressGesture", "PanGesture":
		ctx.gesture(comp, meth, args)
	case "PanGestureOptions":
		if recv.s != comp || recv.props == nil || len(args) != 1 {
			ctx.unsupported = "invalid PanGestureOptions." + meth
			break
		}
		switch meth {
		case "setFingers":
			recv.props["fingers"] = args[0]
		case "setDirection":
			recv.props["direction"] = args[0]
		case "setDistance":
			recv.props["distance"] = args[0]
		}
	case "If":
		// The branch body is invoked by ifElseBranchUpdateFunction.
	case "SubscriberManager":
		if meth == "Get" {
			return pandaVal{kind: pvArkComp, s: "SubscriberManager"}
		}
		if meth == "delete" && len(args) == 1 && args[0].kind == pvInt && ctx.rt != nil {
			found := ctx.rt.abcSubscribers[args[0].i]
			delete(ctx.rt.abcSubscribers, args[0].i)
			return pandaBool(found)
		}
	case "ViewPU":
		switch meth {
		case "id__":
			return ctx.subscriberID(ctx.thisProps)
		case "finalizeConstruction":
			ctx.subscriberID(ctx.thisProps)
			return pandaVal{}
		case "aboutToBeDeletedInternal":
			ctx.releaseSubscriber(ctx.thisProps)
			return pandaVal{}
		case "getUIContext":
			return pandaVal{kind: pvArkComp, s: "UIContext"}
		case "createLocalStorageLink", "createLocalStorageProp", "createStorageLink", "createStorageProp":
			return ctx.storageProperty(meth, args)
		case "declareWatch":
			return ctx.declareWatch(ctx.thisProps, args)
		case "notifyPropertyHasChangedPU":
			if len(args) >= 1 && args[0].kind == pvStr {
				ctx.fireOwnerWatch(ctx.thisProps, strings.TrimPrefix(args[0].s, "__"), depth)
			}
			return pandaVal{}
		}
		if meth == "forEachUpdateFunction" {
			ctx.renderEach(args, depth)
			return pandaVal{}
		}
		if meth == "ifElseBranchUpdateFunction" && len(args) > 1 && args[1].kind == pvFunc && args[1].fn != nil {
			previous := ctx.branchScope
			ctx.branchScope = fmt.Sprintf("%s/%p:%s", previous, args[1].fn, args[0].asString())
			result := ctx.invoke(args[1], depth)
			ctx.branchScope = previous
			return result
		}
		if meth == "create" && len(args) > 0 && args[0].kind == pvComponent {
			child := args[0]
			previous, scope, owner, actions := ctx.thisProps, ctx.env, ctx.viewOwner, ctx.viewAction
			id := ctx.subscriberID(child.props).i
			if id == 0 {
				id = int64(child.identity())
			}
			ctx.thisProps, ctx.env, ctx.viewOwner, ctx.viewAction = child.props, child.env, id, 0
			index := ctx.markComponentMounted(child)
			if !child.reused {
				ctx.componentMethod(child, "aboutToAppear", depth)
			}
			if ctx.unsupported == "" {
				ctx.paintComponent(child, index, depth)
				if !child.reused {
					ctx.componentMethod(child, "onDidBuild", depth)
				}
			}
			ctx.thisProps, ctx.env, ctx.viewOwner, ctx.viewAction = previous, scope, owner, actions
			return pandaVal{}
		}
		if (meth == "observeComponentCreation2" || meth == "observeComponentCreation") && len(args) > 0 && args[0].kind == pvFunc {
			ctx.elements++
			return ctx.invoke(args[0], depth, pandaVal{kind: pvInt, i: int64(ctx.elements)}, pandaBool(true))
		}
	case "Scroller":
		return ctx.scrollerCall(meth, recv, args)
	case "NavPathStack":
		return ctx.navStackCall(meth, recv, args, depth)
	case "Navigation", "NavDestination":
		ctx.navigationComponent(comp, meth, args, depth)
	case "XComponent":
		ctx.xcomponentCall(meth, args, depth)
	case "XComponentController":
		return ctx.xcomponentControllerCall(meth, recv, args)
	case "ArkPixelMap":
		return ctx.arkPixelMapCall(meth, recv, args)
	case "List":
		switch meth {
		case "create":
			ctx.createList(args)
		case "height":
			ctx.setListHeight(args)
		case "pop":
			ctx.popContainer()
		}
	case "Column", "Scroll", "ListItem", "Stack", "Flex":
		switch meth {
		case "create":
			nodeType := "Column"
			if comp == "ListItem" {
				nodeType = "Card"
			}
			ctx.pushContainer(comp, nodeType)
		case "pop":
			ctx.popContainer()
		}
	case "Row":
		switch meth {
		case "create":
			ctx.pushContainer("Row", "Row")
		case "pop":
			ctx.popContainer()
		}
	case "Divider":
		if meth == "create" {
			ctx.appendLeaf(HarmonyNode{Type: "Divider"})
		}
	case "Text", "Span":
		switch meth {
		case "create":
			ctx.appendLeaf(HarmonyNode{Type: "Text", Text: arg0Str, FontSize: 15})
		case "fontSize":
			if ctx.lastCreated != nil && len(args) > 0 {
				if n, ok := args[0].asNumber(); ok && n > 0 {
					ctx.lastCreated.FontSize = int(n)
				}
			}
		case "fontWeight":
			if ctx.lastCreated != nil {
				ctx.lastCreated.Bold = true
			}
		case "fontColor":
			if ctx.lastCreated != nil && arg0Str != "" {
				ctx.lastCreated.Color = arg0Str
			}
		}
	case "Button":
		switch meth {
		case "createWithLabel":
			ctx.nextAction++
			actID := "abc_btn_" + ctx.actionSuffix(ctx.nextAction)
			ctx.appendLeaf(HarmonyNode{
				Type:    "Button",
				Text:    arg0Str,
				Action:  actID,
				BgColor: ctx.rt.ThemePrimary,
				Color:   "#FFFFFF",
			})
		case "createWithChild":
			ctx.pushContainer("Button", "Row")
		case "backgroundColor":
			if ctx.lastCreated != nil && arg0Str != "" {
				ctx.lastCreated.BgColor = arg0Str
			}
		case "onClick":
			if ctx.lastCreated != nil && len(args) > 0 && args[0].kind == pvFunc && args[0].fn != nil {
				ctx.closures[ctx.lastCreated.Action] = args[0]
			}
		case "pop":
			if len(ctx.stack) > 0 && ctx.stack[len(ctx.stack)-1].comp == "Button" {
				ctx.popContainer()
			}
		}
	case "TextInput", "Search", "TextArea":
		switch meth {
		case "create":
			ph := "请输入..."
			val := ""
			ctx.nextAction++
			stateKey := "input_" + ctx.actionSuffix(ctx.nextAction)
			if len(args) > 0 && args[0].kind == pvObj && args[0].props != nil {
				if p, ok := args[0].props["placeholder"]; ok && p.asString() != "" {
					ph = p.asString()
				}
				if t, ok := args[0].props["text"]; ok {
					val = t.asString()
				}
			}
			val = ctx.controlValue("input:"+stateKey, val)
			ctx.closures["input:"+stateKey] = pandaVal{}
			ctx.appendLeaf(HarmonyNode{
				Type:        "TextInput",
				Placeholder: ph,
				Value:       val,
				Action:      "input:" + stateKey,
			})
		case "onChange":
			if ctx.lastCreated != nil && len(args) > 0 && args[0].kind == pvFunc && args[0].fn != nil {
				ctx.closures[ctx.lastCreated.Action] = args[0]
			}
		}
	case "Slider":
		ctx.sliderCall(meth, args)
	case "Toggle":
		if meth == "onChange" && ctx.lastCreated != nil && len(args) > 0 && args[0].kind == pvFunc {
			ctx.closures[ctx.lastCreated.Action] = args[0]
		}
		if meth == "create" {
			ctx.nextAction++
			actID := "abc_toggle_" + ctx.actionSuffix(ctx.nextAction)
			ctx.closures[actID] = pandaVal{}
			isOn := ctx.controlValue(actID, "") == "true"
			ctx.appendLeaf(HarmonyNode{
				Type:   "Toggle",
				Text:   "开关",
				Active: isOn,
				Action: actID,
			})
		}
	case "Image":
		if meth == "create" && arg0Str != "" {
			ctx.appendLeaf(HarmonyNode{
				Type: "Image",
				Src:  arg0Str,
			})
		}
	case "router":
		return ctx.route(meth, args)
	case "promptAction":
		if meth == "showToast" && len(args) > 0 {
			msg := arg0Str
			if args[0].kind == pvObj && args[0].props != nil {
				if m, ok := args[0].props["message"]; ok {
					msg = m.asString()
				}
			}
			if msg != "" {
				ctx.rt.Toast = msg
			}
		}
	default:
		if meth == "create" || meth == "createWithChild" {
			ctx.unsupported = fmt.Sprintf("ArkUI %s.%s", comp, meth)
		}
	}
	return pandaVal{kind: pvUndef}
}

func (rt *Runtime) ensurePandaPageExec(entry *arkPage) *pandaExecCtx {
	if rt.ABC == nil || entry == nil {
		return nil
	}
	entry.closures, entry.sliders = nil, nil
	page := entry.name
	if entry.method != nil {
		return rt.renderPandaPage(entry)
	}
	var renderM, ctorM *PandaMethod
	best := 0
	for i := range rt.ABC.Classes {
		cls := &rt.ABC.Classes[i]
		score := 0
		if cls.CleanName == page || strings.HasSuffix(cls.CleanName, "/"+page) {
			score = 2
		} else if page != "" && path.Base(cls.CleanName) == path.Base(page) {
			score = 1
		}
		if score <= best {
			continue
		}
		var render, ctor *PandaMethod
		for j := range cls.Methods {
			m := &cls.Methods[j]
			if len(m.Code) == 0 {
				continue
			}
			name := m.Name[strings.LastIndexByte(m.Name, '#')+1:]
			switch name {
			case "initialRender":
				render = m
			case "build", "render":
				if render == nil {
					render = m
				}
			default:
				if ctor == nil && (strings.Contains(m.Name, "constructor") || m.Name == "func_main_0" || m.Name == "<ctor>") {
					ctor = m
				}
			}
		}
		if render != nil {
			best, renderM, ctorM = score, render, ctor
		}
	}
	if renderM == nil || len(renderM.Code) == 0 {
		return nil
	}

	props := map[string]pandaVal{}
	{
		if ctorM != nil && len(ctorM.Code) > 0 {
			initCtx := &pandaExecCtx{
				rt:        rt,
				pf:        ctorM.module,
				thisProps: props,
				closures:  map[string]pandaVal{},
			}
			initCtx.routeOwner = ctorM
			initCtx.execPandaMethod(ctorM, 0)
			if initCtx.unsupported == "" && initCtx.routeFactory.fn != nil {
				root := initCtx.invoke(initCtx.routeFactory, 0)
				if initCtx.unsupported == "" {
					render := root.props["initialRender"]
					if root.kind != pvObj || render.kind != pvFunc || render.fn == nil || root.fn == nil ||
						root.fn.module != ctorM.module || root.fn.classIndex != ctorM.classIndex {
						initCtx.unsupported = "route did not create the requested page"
					} else {
						props = root.props
						renderM, entry.env = render.fn, render.env
						entry.boundView = true
					}
				}
			}
			if initCtx.unsupported != "" {
				rt.renderDiagnostic = "page initialization: " + initCtx.unsupported
				return nil
			}
		}
	}
	entry.method, entry.props = renderM, props
	initCtx := &pandaExecCtx{rt: rt}
	initCtx.pageHook(entry, "aboutToAppear")
	if initCtx.unsupported != "" {
		entry.method = nil
		rt.renderDiagnostic = "page initialization: " + initCtx.unsupported
		return nil
	}
	return rt.renderPandaPage(entry)
}

func (rt *Runtime) renderPandaPage(entry *arkPage) *pandaExecCtx {
	if ctx, handled := rt.renderNavigation(entry); handled {
		return ctx
	}
	ctx := rt.renderPandaSurface(entry, nil, pandaVal{})
	if ctx != nil {
		if entry.navigation != nil && ctx.navigation == nil {
			rt.discardNavigation(entry.navigation)
			entry.navigation = nil
		}
		if dest, handled := rt.renderNavigation(entry); handled {
			return dest
		}
	}
	return ctx
}

func (rt *Runtime) renderPandaSurface(entry *arkPage, destination *arkDestination, builder pandaVal, args ...pandaVal) *pandaExecCtx {
	method, props := entry.method, entry.props
	if destination != nil {
		method = builder.fn
	}
	// Sync string edits from the active page into its properties.
	for k, sv := range rt.State {
		if existing, ok := props[k]; !ok || existing.kind == pvStr {
			props[k] = pandaVal{kind: pvStr, s: sv}
		}
	}
	newContext := func() *pandaExecCtx {
		return &pandaExecCtx{rt: rt, pf: method.module, thisProps: props, env: entry.env, closures: map[string]pandaVal{}, destination: destination}
	}
	ctx := newContext()
	if destination == nil && entry.built && !entry.shown && !rt.backgrounded {
		entry.shown = true
		ctx.pageHook(entry, "onPageShow")
	}
	build := func() {
		entry.renderID++
		ctx.previous = entry.children
		ctx.building = true
		if destination == nil {
			ctx.execPandaMethod(method, 0)
		} else {
			ctx.invoke(builder, 0, args...)
			if ctx.unsupported == "" && !ctx.hasNavDestination {
				ctx.unsupported = "missing NavDestination for " + args[0].asString()
			}
		}
		if ctx.unsupported == "" {
			ctx.finishXComponents()
		}
		ctx.building = false
		if ctx.unsupported != "" {
			ctx.discardFailedChildren()
			ctx.discardFailedLists(entry)
			for _, id := range ctx.newNativeSurfaces {
				rt.closeNativeSurface(entry, id)
			}
			return
		}
		for len(ctx.stack) > 0 {
			ctx.popContainer()
		}
		ctx.disappearPreviousChildren()
		ctx.collectMountedChildren()
		entry.children = ctx.children
		for id := range entry.nativeSurfaces {
			if !ctx.seenNativeSurfaces[id] && rt.closeNativeSurface(entry, id) {
				ctx.viewDirty = true
			}
		}
	}
	build()
	if ctx.unsupported == "" && ctx.resetListWindow {
		ctx = newContext()
		build()
	}
	if (destination != nil || entry.built) && ctx.unsupported == "" && ctx.viewDirty && rt.pendingRoute == nil {
		ctx = newContext()
		build()
	}
	if destination == nil && ctx.unsupported == "" && !entry.built {
		entry.built = true
		ctx.trackViewWrites = true
		ctx.pageHook(entry, "onDidBuild")
		if !rt.backgrounded && rt.pendingRoute == nil {
			entry.shown = true
			ctx.pageHook(entry, "onPageShow")
		}
		ctx.trackViewWrites = false
		if ctx.viewDirty && ctx.unsupported == "" && rt.pendingRoute == nil {
			ctx = newContext()
			build()
		}
	}
	if ctx.unsupported != "" {
		rt.renderDiagnostic = ctx.unsupported
		return nil
	}
	for action := range entry.lists {
		if !ctx.liveLists[action] {
			entry.removeList(action)
		}
	}
	for group := range entry.dataSources {
		if !ctx.liveDataSources[group] {
			ctx.removeListSource(entry, group, 0)
		}
	}
	if ctx.unsupported != "" {
		rt.renderDiagnostic = ctx.unsupported
		return nil
	}
	if len(ctx.seenNativeSurfaces) > 0 {
		if err := rt.paintNativeSurfaces(ctx.rootKids); err != nil {
			rt.renderDiagnostic = err.Error()
			return nil
		}
	}
	entry.closures, entry.itemActions, entry.sliders = ctx.closures, ctx.itemActions, ctx.sliders
	entry.viewControlActions, entry.viewControlValues = ctx.viewControlActions, ctx.viewControlValues
	return ctx
}

var hiLogLevels = map[string]int64{"DEBUG": 3, "INFO": 4, "WARN": 5, "ERROR": 6, "FATAL": 7}
