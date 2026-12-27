package vm

import (
	"fmt"
	"math"
	"strings"
	"sync/atomic"

	"github.com/felix021/wasmany/pkg/android/dex"
	"github.com/felix021/wasmany/pkg/cpu/dalvikcpp"
)

func isWideType(t string) bool {
	return t == "J" || t == "D"
}

func isZeroVal(v Val) bool {
	return v.Ref == nil && v.I == 0
}

func eqVal(a, b Val) bool {
	if a.Ref != nil || b.Ref != nil {
		return a.Ref == b.Ref
	}
	return int32(a.I) == int32(b.I)
}

func (v *VM) ExecMethod(m *Method, self *Object, args []Val) (Val, *Object) {
	if m == nil {
		return NullVal(), nil
	}
	fa := v.acquireArena()
	res, exc := v.execMethodArena(m, self, args, fa)
	v.releaseArena(fa)
	return res, exc
}

func (v *VM) execMethodArena(m *Method, self *Object, args []Val, fa *frameArena) (Val, *Object) {
	if m == nil {
		return NullVal(), nil
	}
	okDepth, gilSlot, extGid := v.enterHostCall()
	if !okDepth {
		desc := m.Name
		if m.Class != nil {
			desc = m.Class.Descriptor + "." + m.Name
		}
		return NullVal(), v.NewThrowable("Ljava/lang/StackOverflowError;", desc)
	}
	defer v.leaveHostCall(gilSlot, extGid)
	if (m.AccessFlags & (dex.AccSynchronized | 0x20000)) != 0 {
		var syncObj *Object
		if m.IsStatic() {
			syncObj = v.ClassObject(m.Class)
		} else {
			syncObj = self
		}
		if syncObj != nil {
			v.MonitorEnter(syncObj)
			defer v.MonitorExit(syncObj)
		}
	}
	if m.Native != nil {
		if v.TraceMethods {
			v.Log("[vm-nat] %s.%s%s", m.Class.Descriptor, m.Name, m.Descriptor)
		}
		return m.Native(v, self, args)
	}
	code := m.Code
	if code == nil {
		if (m.AccessFlags&dex.AccNative) != 0 && v.NativeFallback != nil {
			return v.NativeFallback(m, self, args)
		}
		return m.DefaultRet, nil
	}
	hasLiveBacking := m.Dex != nil && len(m.Dex.LiveBacking) > 0
	if hasLiveBacking {
		m.Dex.RefreshCodeItem(code)
	}

	nRegs := int(code.RegistersSize)
	hasTracing := v.TraceMethods || v.TraceFilter != "" || v.Profile != nil
	if nRegs <= fastRegCap && !hasLiveBacking && !hasTracing && !v.ForceCpp {
		cm := m.compiled.Load()
		if cm == nil {
			cm = ensureCompiled(m)
		}
		useCpp := !v.DisableCpp && dalvikcpp.Available() && !v.dalvikCtxBusy && cm.hasPureCppLoop
		if !useCpp {
			return v.execDexFastTop(m, cm, self, args, fa)
		}
	}

	argReg := nRegs - int(code.InsSize)
	if argReg < 0 {
		argReg = 0
	}
	regs, savedTop, onHeap := fa.pushRegs(nRegs, argReg)
	curArg := argReg
	if !m.IsStatic() {
		if curArg < nRegs {
			regs[curArg] = RefVal(self)
		}
		curArg++
	}
	for i, p := range m.Params {
		var av Val
		if i < len(args) {
			av = args[i]
		}
		if curArg < nRegs {
			regs[curArg] = av
		}
		if isWideType(p) {
			if curArg+1 < nRegs {
				regs[curArg+1] = Val{}
			}
			curArg += 2
		} else {
			curArg++
		}
	}
	if curArg < nRegs {
		clear(regs[curArg:])
	}

	// Recursive interpreter frames consume the host Go stack. Report
	// guest overflow before the runtime reaches its fatal stack limit.
	if fa.depth >= 1024 {
		fa.popRegs(regs, savedTop, onHeap)
		return NullVal(), v.NewThrowable("Ljava/lang/StackOverflowError;", m.Class.Descriptor+"."+m.Name)
	}
	fa.depth++
	fa.methods = append(fa.methods, m)
	res, exc := v.execDexFrame(m, regs, args, fa)
	fa.depth--
	fa.methods[fa.depth] = nil
	fa.methods = fa.methods[:fa.depth]
	fa.popRegs(regs, savedTop, onHeap)
	return res, exc
}

func (v *VM) exitMonitors(list []*Object) {
	for i := len(list) - 1; i >= 0; i-- {
		v.MonitorExit(list[i])
	}
}

func (v *VM) execDexFrame(m *Method, regs []Val, traceArgs []Val, fa *frameArena) (Val, *Object) {
	code := m.Code
	if v.Profile != nil {
		startSteps := v.Steps
		key := m.Class.Descriptor + "." + m.Name
		defer func() { v.Profile[key] += v.Steps - startSteps }()
	}
	if v.TraceMethods || (v.TraceFilter != "" && strings.Contains(m.Class.Descriptor, v.TraceFilter)) {
		if v.TraceFilter != "" && !v.TraceMethods && strings.Contains(m.Class.Descriptor, v.TraceFilter) {
			v.TraceMethods = true
			defer func() { v.TraceMethods = false }()
		}
		if v.TraceFilter != "" && len(traceArgs) > 0 {
			var sa []string
			for _, a := range traceArgs {
				if a.Ref != nil {
					if s, ok := a.Ref.Data.(string); ok {
						if len(s) > 48 {
							s = s[:48] + "..."
						}
						sa = append(sa, fmt.Sprintf("%q", s))
					}
				}
			}
			if len(sa) > 0 {
				v.Log("[vm] %s.%s%s [%s]", m.Class.Descriptor, m.Name, m.Descriptor, strings.Join(sa, ", "))
			} else {
				v.Log("[vm] %s.%s%s", m.Class.Descriptor, m.Name, m.Descriptor)
			}
		} else {
			v.Log("[vm] %s.%s%s", m.Class.Descriptor, m.Name, m.Descriptor)
		}
	}

	insns := code.Insns
	dFile := m.Dex
	dc := m.fastDexCache(v)
	pc := uint32(0)
	var lastRes Val
	var lastExc *Object
	var enteredMonitors []*Object

	handleExc := func(throwPC uint32, exc *Object) bool {
		if exc == nil {
			return false
		}
		if !exc.GetField("_vmFatal").Bool() {
			for _, ti := range code.Tries {
				if throwPC >= ti.StartAddr && throwPC < ti.StartAddr+uint32(ti.InsnCount) {
					for _, h := range ti.Handlers {
						catchCls := v.ResolveClassInScope(dc.classScope(), h.Type)
						if exc.Class != nil && v.IsAssignableFrom(exc.Class, catchCls) {
							if v.TraceExceptions && (exc.Class == nil || exc.Class.Descriptor != "Lwasmany/internal/ParkYield;") {
								v.Log("[caught] %s in %s.%s@%d", v.FormatException(exc), m.Class.Descriptor, m.Name, throwPC)
							}
							lastExc = exc
							pc = h.Addr
							return true
						}
					}
					if ti.CatchAll >= 0 {
						if v.TraceExceptions && (exc.Class == nil || exc.Class.Descriptor != "Lwasmany/internal/ParkYield;") {
							v.Log("[caught-all] %s in %s.%s@%d", v.FormatException(exc), m.Class.Descriptor, m.Name, throwPC)
						}
						lastExc = exc
						pc = uint32(ti.CatchAll)
						return true
					}
				}
			}
		}
		frame := fmt.Sprintf("%s.%s@%d", m.Class.Descriptor, m.Name, throwPC)
		if trace, ok := exc.Data.([]string); ok {
			if len(trace) < 32 {
				exc.Data = append(trace, frame)
			}
		} else {
			exc.Data = []string{frame}
		}
		return false
	}

	cppAvail := !v.DisableCpp && dalvikcpp.Available()
	hasTracing := v.TraceMethods || v.TraceFilter != "" || v.Profile != nil

	for int(pc) < len(insns) {
		if cppAvail && !v.dalvikCtxBusy && shouldEnterDalvikCpp(insns, pc, len(regs), v.ForceCpp) {
			nextPC, retVal, returned, hitBudget := v.runDalvikCpp(m, insns, regs, pc)
			pc = nextPC
			if returned {
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return retVal, nil
			}
			if hitBudget {
				if v.Steps >= v.nextYieldStep || atomic.LoadInt32(&v.gilWaiters) > 0 {
					v.maybeYieldInterpreter()
				}
				if v.IsClosed() || (v.MaxSteps > 0 && v.Steps >= v.MaxSteps) {
					if len(enteredMonitors) > 0 {
						v.exitMonitors(enteredMonitors)
					}
					frame := fmt.Sprintf("%s.%s@%d", m.Class.Descriptor, m.Name, pc)
					exc := v.NewThrowable("Ljava/lang/RuntimeException;", fmt.Sprintf("VM step limit exceeded (%d) at %s", v.MaxSteps, frame))
					exc.SetField("_vmFatal", BoolVal(true))
					exc.Data = []string{frame}
					return NullVal(), exc
				}
				continue
			}
			if int(pc) >= len(insns) {
				break
			}
		}
		v.Steps++
		if v.Steps >= v.nextYieldStep {
			v.maybeYieldInterpreter()
		}
		if v.IsClosed() || (v.MaxSteps > 0 && v.Steps > v.MaxSteps) {
			if len(enteredMonitors) > 0 {
				v.exitMonitors(enteredMonitors)
			}
			frame := fmt.Sprintf("%s.%s@%d", m.Class.Descriptor, m.Name, pc)
			exc := v.NewThrowable("Ljava/lang/RuntimeException;", fmt.Sprintf("VM step limit exceeded (%d) at %s", v.MaxSteps, frame))
			exc.SetField("_vmFatal", BoolVal(true))
			exc.Data = []string{frame}
			return NullVal(), exc
		}
		curPC := pc
		w0 := insns[pc]
		op := byte(w0 & 0xff)

		switch op {
		case 0x00: // nop
			pc++

		// --- move ---
		case 0x01, 0x04, 0x07:
			regs[(w0>>8)&0xf] = regs[(w0>>12)&0xf]
			pc++
		case 0x02, 0x05, 0x08:
			regs[(w0>>8)&0xff] = regs[insns[pc+1]]
			pc += 2
		case 0x03, 0x06, 0x09:
			regs[insns[pc+1]] = regs[insns[pc+2]]
			pc += 3

		case 0x0a, 0x0b, 0x0c:
			regs[(w0>>8)&0xff] = lastRes
			pc++
		case 0x0d:
			regs[(w0>>8)&0xff] = RefVal(lastExc)
			lastExc = nil
			pc++

		// --- return ---
		case 0x0e:
			if len(enteredMonitors) > 0 {
				v.exitMonitors(enteredMonitors)
			}
			return NullVal(), nil
		case 0x0f, 0x10, 0x11:
			if len(enteredMonitors) > 0 {
				v.exitMonitors(enteredMonitors)
			}
			return regs[(w0>>8)&0xff], nil

		// --- const ---
		case 0x12:
			regs[(w0>>8)&0xf] = IntVal(int32(int16(w0) >> 12))
			pc++
		case 0x13:
			regs[(w0>>8)&0xff] = IntVal(int32(int16(insns[pc+1])))
			pc += 2
		case 0x14:
			regs[(w0>>8)&0xff] = IntVal(int32(uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16)))
			pc += 3
		case 0x15:
			regs[(w0>>8)&0xff] = IntVal(int32(uint32(insns[pc+1]) << 16))
			pc += 2
		case 0x16:
			regs[(w0>>8)&0xff] = LongVal(int64(int16(insns[pc+1])))
			pc += 2
		case 0x17:
			regs[(w0>>8)&0xff] = LongVal(int64(int32(uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16))))
			pc += 3
		case 0x18:
			lo := uint64(insns[pc+1]) | (uint64(insns[pc+2]) << 16)
			hi := uint64(insns[pc+3]) | (uint64(insns[pc+4]) << 16)
			regs[(w0>>8)&0xff] = LongVal(int64(lo | (hi << 32)))
			pc += 5
		case 0x19:
			regs[(w0>>8)&0xff] = LongVal(int64(uint64(insns[pc+1]) << 48))
			pc += 2
		case 0x1a: // const-string
			dst := (w0 >> 8) & 0xff
			idx := uint32(insns[pc+1])
			regs[dst] = RefVal(v.resolveDexString(dFile, dc, idx))
			pc += 2
		case 0x1b: // const-string/jumbo
			dst := (w0 >> 8) & 0xff
			idx := uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16)
			regs[dst] = RefVal(v.resolveDexString(dFile, dc, idx))
			pc += 3
		case 0x1c: // const-class
			dst := (w0 >> 8) & 0xff
			cls := v.resolveDexType(dFile, dc, insns[pc+1])
			regs[dst] = RefVal(v.ClassObject(cls))
			pc += 2

		// --- monitors ---
		case 0x1d:
			reg := (w0 >> 8) & 0xff
			if obj := regs[reg].Ref; obj != nil {
				v.MonitorEnter(obj)
				enteredMonitors = append(enteredMonitors, obj)
			}
			pc++
		case 0x1e:
			reg := (w0 >> 8) & 0xff
			if obj := regs[reg].Ref; obj != nil {
				v.MonitorExit(obj)
				for i := len(enteredMonitors) - 1; i >= 0; i-- {
					if enteredMonitors[i] == obj {
						enteredMonitors = append(enteredMonitors[:i], enteredMonitors[i+1:]...)
						break
					}
				}
			}
			pc++

		// --- type & object ops ---
		case 0x1f: // check-cast
			reg := (w0 >> 8) & 0xff
			obj := regs[reg].Ref
			if obj != nil {
				target := v.resolveDexType(dFile, dc, insns[pc+1])
				if obj.Class != target && !v.IsAssignableFrom(obj.Class, target) {
					exc := v.NewThrowable("Ljava/lang/ClassCastException;",
						fmt.Sprintf("%s cannot be cast to %s", obj.Class.Descriptor, target.Descriptor))
					if handleExc(curPC, exc) {
						continue
					}
					if len(enteredMonitors) > 0 {
						v.exitMonitors(enteredMonitors)
					}
					return NullVal(), exc
				}
			}
			pc += 2
		case 0x20: // instance-of
			dst := (w0 >> 8) & 0xf
			src := (w0 >> 12) & 0xf
			obj := regs[src].Ref
			var ok bool
			if obj != nil {
				target := v.resolveDexType(dFile, dc, insns[pc+1])
				ok = obj.Class == target || v.IsAssignableFrom(obj.Class, target)
			}
			regs[dst] = BoolVal(ok)
			pc += 2
		case 0x21: // array-length
			dst := (w0 >> 8) & 0xf
			src := (w0 >> 12) & 0xf
			arr := regs[src].Ref
			if arr == nil {
				exc := v.NewThrowable("Ljava/lang/NullPointerException;", "array-length on null")
				if handleExc(curPC, exc) {
					continue
				}
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return NullVal(), exc
			}
			regs[dst] = IntVal(arr.arrLen)
			pc++
		case 0x22: // new-instance
			dst := (w0 >> 8) & 0xff
			cls := v.resolveDexType(dFile, dc, insns[pc+1])
			if atomic.LoadInt32(&cls.InitState) != classInitialized {
				if exc := v.EnsureInit(cls); exc != nil {
					if handleExc(curPC, exc) {
						continue
					}
					if len(enteredMonitors) > 0 {
						v.exitMonitors(enteredMonitors)
					}
					return NullVal(), exc
				}
			}
			regs[dst] = RefVal(v.allocObject(cls))
			pc += 2
		case 0x23: // new-array
			dst := (w0 >> 8) & 0xf
			sizeReg := (w0 >> 12) & 0xf
			length := int(regs[sizeReg].Int())
			if length < 0 {
				exc := v.NewThrowable("Ljava/lang/NegativeArraySizeException;", fmt.Sprintf("%d", length))
				if handleExc(curPC, exc) {
					continue
				}
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return NullVal(), exc
			}
			cls := v.resolveDexType(dFile, dc, insns[pc+1])
			regs[dst] = RefVal(v.newArrayWithClass(cls, length))
			pc += 2
		case 0x24: // filled-new-array (35c)
			cnt := int((w0 >> 12) & 0xf)
			cls := v.resolveDexType(dFile, dc, insns[pc+1])
			argW := insns[pc+2]
			var argRegs [5]uint16
			argRegs[0] = argW & 0xf
			argRegs[1] = (argW >> 4) & 0xf
			argRegs[2] = (argW >> 8) & 0xf
			argRegs[3] = (argW >> 12) & 0xf
			argRegs[4] = (w0 >> 8) & 0xf
			arr := v.newArrayWithClass(cls, cnt)
			switch cls.ElemType {
			case "B":
				bs := arr.Bytes()
				for i := 0; i < cnt; i++ {
					bs[i] = byte(regs[argRegs[i]].I)
				}
			case "Z", "S", "C", "I", "J", "F", "D":
				is := arr.Ints()
				for i := 0; i < cnt; i++ {
					is[i] = regs[argRegs[i]].I
				}
			default:
				rs := arr.Refs()
				for i := 0; i < cnt; i++ {
					rs[i] = regs[argRegs[i]].Ref
				}
			}
			lastRes = RefVal(arr)
			pc += 3
		case 0x25: // filled-new-array/range (3rc)
			cnt := int((w0 >> 8) & 0xff)
			cls := v.resolveDexType(dFile, dc, insns[pc+1])
			first := int(insns[pc+2])
			arr := v.newArrayWithClass(cls, cnt)
			switch cls.ElemType {
			case "B":
				bs := arr.Bytes()
				for i := 0; i < cnt; i++ {
					bs[i] = byte(regs[first+i].I)
				}
			case "Z", "S", "C", "I", "J", "F", "D":
				is := arr.Ints()
				for i := 0; i < cnt; i++ {
					is[i] = regs[first+i].I
				}
			default:
				rs := arr.Refs()
				for i := 0; i < cnt; i++ {
					rs[i] = regs[first+i].Ref
				}
			}
			lastRes = RefVal(arr)
			pc += 3
		case 0x26: // fill-array-data (31t)
			reg := (w0 >> 8) & 0xff
			rel := int32(uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16))
			arr := regs[reg].Ref
			if arr == nil {
				exc := v.NewThrowable("Ljava/lang/NullPointerException;", "fill-array-data on null")
				if handleExc(curPC, exc) {
					continue
				}
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return NullVal(), exc
			}
			tabPC := uint32(int64(curPC) + int64(rel))
			fillArrayPayload(arr, insns, tabPC)
			pc += 3

		case 0x27: // throw
			reg := (w0 >> 8) & 0xff
			exc := regs[reg].Ref
			if exc == nil {
				exc = v.NewThrowable("Ljava/lang/NullPointerException;", "throw null")
			}
			if handleExc(curPC, exc) {
				continue
			}
			if len(enteredMonitors) > 0 {
				v.exitMonitors(enteredMonitors)
			}
			return NullVal(), exc

		// --- branches & switches ---
		case 0x28:
			pc = uint32(int64(curPC) + int64(int8(w0>>8)))
		case 0x29:
			pc = uint32(int64(curPC) + int64(int16(insns[pc+1])))
		case 0x2a:
			pc = uint32(int64(curPC) + int64(int32(uint32(insns[pc+1])|(uint32(insns[pc+2])<<16))))
		case 0x2b:
			reg := (w0 >> 8) & 0xff
			rel := int32(uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16))
			val := regs[reg].Int()
			tabPC := uint32(int64(curPC) + int64(rel))
			size := int32(insns[tabPC+1])
			firstKey := int32(uint32(insns[tabPC+2]) | (uint32(insns[tabPC+3]) << 16))
			idx := val - firstKey
			if idx >= 0 && idx < size {
				offPC := tabPC + 4 + uint32(idx)*2
				targetRel := int32(uint32(insns[offPC]) | (uint32(insns[offPC+1]) << 16))
				pc = uint32(int64(curPC) + int64(targetRel))
			} else {
				pc += 3
			}
		case 0x2c:
			reg := (w0 >> 8) & 0xff
			rel := int32(uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16))
			val := regs[reg].Int()
			tabPC := uint32(int64(curPC) + int64(rel))
			size := uint32(insns[tabPC+1])
			keysBase := tabPC + 2
			targetsBase := keysBase + size*2
			jumped := false
			for i := uint32(0); i < size; i++ {
				k := int32(uint32(insns[keysBase+i*2]) | (uint32(insns[keysBase+i*2+1]) << 16))
				if k == val {
					targetRel := int32(uint32(insns[targetsBase+i*2]) | (uint32(insns[targetsBase+i*2+1]) << 16))
					pc = uint32(int64(curPC) + int64(targetRel))
					jumped = true
					break
				}
			}
			if !jumped {
				pc += 3
			}

		// --- comparisons (23x) ---
		case 0x2d, 0x2e:
			dst := (w0 >> 8) & 0xff
			b := insns[pc+1] & 0xff
			c := insns[pc+1] >> 8
			fb, fc := regs[b].Float(), regs[c].Float()
			if math.IsNaN(float64(fb)) || math.IsNaN(float64(fc)) {
				if op == 0x2d {
					regs[dst] = IntVal(-1)
				} else {
					regs[dst] = IntVal(1)
				}
			} else if fb < fc {
				regs[dst] = IntVal(-1)
			} else if fb > fc {
				regs[dst] = IntVal(1)
			} else {
				regs[dst] = IntVal(0)
			}
			pc += 2
		case 0x2f, 0x30:
			dst := (w0 >> 8) & 0xff
			b := insns[pc+1] & 0xff
			c := insns[pc+1] >> 8
			db, dcVal := regs[b].Double(), regs[c].Double()
			if math.IsNaN(db) || math.IsNaN(dcVal) {
				if op == 0x2f {
					regs[dst] = IntVal(-1)
				} else {
					regs[dst] = IntVal(1)
				}
			} else if db < dcVal {
				regs[dst] = IntVal(-1)
			} else if db > dcVal {
				regs[dst] = IntVal(1)
			} else {
				regs[dst] = IntVal(0)
			}
			pc += 2
		case 0x31:
			dst := (w0 >> 8) & 0xff
			b := insns[pc+1] & 0xff
			c := insns[pc+1] >> 8
			lb, lc := regs[b].Long(), regs[c].Long()
			if lb < lc {
				regs[dst] = IntVal(-1)
			} else if lb > lc {
				regs[dst] = IntVal(1)
			} else {
				regs[dst] = IntVal(0)
			}
			pc += 2

		// --- conditional branches (22t) ---
		case 0x32, 0x33, 0x34, 0x35, 0x36, 0x37:
			a := regs[(w0>>8)&0xf]
			b := regs[(w0>>12)&0xf]
			off := int32(int16(insns[pc+1]))
			take := false
			switch op {
			case 0x32:
				take = eqVal(a, b)
			case 0x33:
				take = !eqVal(a, b)
			case 0x34:
				take = a.Int() < b.Int()
			case 0x35:
				take = a.Int() >= b.Int()
			case 0x36:
				take = a.Int() > b.Int()
			case 0x37:
				take = a.Int() <= b.Int()
			}
			if take {
				pc = uint32(int64(curPC) + int64(off))
			} else {
				pc += 2
			}

		// --- conditional zero branches (21t) ---
		case 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d:
			a := regs[(w0>>8)&0xff]
			off := int32(int16(insns[pc+1]))
			take := false
			switch op {
			case 0x38:
				take = isZeroVal(a)
			case 0x39:
				take = !isZeroVal(a)
			case 0x3a:
				take = a.Int() < 0
			case 0x3b:
				take = a.Int() >= 0
			case 0x3c:
				take = a.Int() > 0
			case 0x3d:
				take = a.Int() <= 0
			}
			if take {
				pc = uint32(int64(curPC) + int64(off))
			} else {
				pc += 2
			}

		// --- array get/put (23x) ---
		case 0x44, 0x45, 0x46, 0x47, 0x48, 0x49, 0x4a: // aget*
			dst := (w0 >> 8) & 0xff
			arr := regs[insns[pc+1]&0xff].Ref
			idx := int(regs[insns[pc+1]>>8].Int())
			if arr == nil {
				exc := v.NewThrowable("Ljava/lang/NullPointerException;", "aget on null")
				if handleExc(curPC, exc) {
					continue
				}
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return NullVal(), exc
			}
			alen := int(arr.arrLen)
			if idx < 0 || idx >= alen {
				exc := v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", fmt.Sprintf("idx=%d len=%d", idx, alen))
				if handleExc(curPC, exc) {
					continue
				}
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return NullVal(), exc
			}
			regs[dst] = arrayGetElem(arr, op, idx)
			pc += 2

		case 0x4b, 0x4c, 0x4d, 0x4e, 0x4f, 0x50, 0x51: // aput*
			src := (w0 >> 8) & 0xff
			arr := regs[insns[pc+1]&0xff].Ref
			idx := int(regs[insns[pc+1]>>8].Int())
			if arr == nil {
				exc := v.NewThrowable("Ljava/lang/NullPointerException;", "aput on null")
				if handleExc(curPC, exc) {
					continue
				}
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return NullVal(), exc
			}
			alen := int(arr.arrLen)
			if idx < 0 || idx >= alen {
				exc := v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", fmt.Sprintf("idx=%d len=%d", idx, alen))
				if handleExc(curPC, exc) {
					continue
				}
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return NullVal(), exc
			}
			arrayPutElem(arr, op, idx, alen, regs[src])
			pc += 2

		// --- instance field get/put ---
		case 0x52, 0x53, 0x54, 0x55, 0x56, 0x57, 0x58: // iget*
			dst := (w0 >> 8) & 0xf
			obj := regs[(w0>>12)&0xf].Ref
			fIdx := insns[pc+1]
			if obj == nil {
				exc := v.NewThrowable("Ljava/lang/NullPointerException;", "iget "+dFile.Fields[fIdx].Name+" on null")
				if handleExc(curPC, exc) {
					continue
				}
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return NullVal(), exc
			}
			rf := &dc.fields[fIdx]
			if rf.primSlot == -2 {
				v.resolveDexInstanceFieldInScope(dFile, dc, fIdx, rf)
			}
			if op == 0x54 {
				if rf.refSlot >= 0 {
					if uint16(rf.refSlot) < obj.refCap {
						regs[dst] = Val{Ref: *obj.refPtr(rf.refSlot)}
					} else {
						regs[dst] = NullVal()
					}
				} else {
					regs[dst] = obj.GetField(rf.name)
				}
			} else if rf.primSlot >= 0 {
				if uint16(rf.primSlot) < obj.primTotalCap() {
					regs[dst] = Val{I: *obj.primPtr(rf.primSlot)}
				} else {
					regs[dst] = NullVal()
				}
			} else {
				regs[dst] = obj.GetField(rf.name)
			}
			pc += 2

		case 0x59, 0x5a, 0x5b, 0x5c, 0x5d, 0x5e, 0x5f: // iput*
			src := (w0 >> 8) & 0xf
			obj := regs[(w0>>12)&0xf].Ref
			fIdx := insns[pc+1]
			if obj == nil {
				exc := v.NewThrowable("Ljava/lang/NullPointerException;", "iput "+dFile.Fields[fIdx].Name+" on null")
				if handleExc(curPC, exc) {
					continue
				}
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return NullVal(), exc
			}
			rf := &dc.fields[fIdx]
			if rf.primSlot == -2 {
				v.resolveDexInstanceFieldInScope(dFile, dc, fIdx, rf)
			}
			if op == 0x5b {
				if rf.refSlot >= 0 {
					obj.growAndSetRef(rf.refSlot, regs[src].Ref)
				} else {
					obj.SetField(rf.name, regs[src])
				}
			} else if rf.primSlot >= 0 {
				obj.growAndSetPrim(rf.primSlot, regs[src].I)
			} else {
				obj.SetField(rf.name, regs[src])
			}
			pc += 2

		// --- static field get/put ---
		case 0x60, 0x61, 0x62, 0x63, 0x64, 0x65, 0x66: // sget*
			dst := (w0 >> 8) & 0xff
			fIdx := insns[pc+1]
			rf := &dc.fields[fIdx]
			cell := rf.staticCell
			if cell == nil {
				var exc *Object
				cell, exc = v.resolveDexStaticFieldInScope(dFile, dc, fIdx, rf)
				if exc != nil {
					if handleExc(curPC, exc) {
						continue
					}
					if len(enteredMonitors) > 0 {
						v.exitMonitors(enteredMonitors)
					}
					return NullVal(), exc
				}
			}
			regs[dst] = *cell
			if v.TraceMethods {
				fid := dFile.Fields[fIdx]
				v.Log("[vm-sget] @%d %s.%s:%s -> ref=%v i=%d", curPC, fid.Class, fid.Name, fid.Type, regs[dst].Ref != nil, regs[dst].I)
			}
			pc += 2

		case 0x67, 0x68, 0x69, 0x6a, 0x6b, 0x6c, 0x6d: // sput*
			src := (w0 >> 8) & 0xff
			fIdx := insns[pc+1]
			rf := &dc.fields[fIdx]
			cell := rf.staticCell
			if cell == nil {
				var exc *Object
				cell, exc = v.resolveDexStaticFieldInScope(dFile, dc, fIdx, rf)
				if exc != nil {
					if handleExc(curPC, exc) {
						continue
					}
					if len(enteredMonitors) > 0 {
						v.exitMonitors(enteredMonitors)
					}
					return NullVal(), exc
				}
			}
			*cell = regs[src]
			pc += 2

		// --- invoke-* ---
		case 0x6e, 0x6f, 0x70, 0x71, 0x72, 0x74, 0x75, 0x76, 0x77, 0x78:
			isRange := op >= 0x74
			mIdx := insns[pc+1]
			mid := &dFile.Methods[mIdx]
			rm := &dc.methods[mIdx]
			argW := insns[pc+2]

			kind := op
			if isRange {
				kind -= 6
			}
			var cnt int
			var argRegs [5]uint16
			if !isRange {
				cnt = int((w0 >> 12) & 0xf)
				argRegs[0] = argW & 0xf
				argRegs[1] = (argW >> 4) & 0xf
				argRegs[2] = (argW >> 8) & 0xf
				argRegs[3] = (argW >> 12) & 0xf
				argRegs[4] = (w0 >> 8) & 0xf
			} else {
				cnt = int((w0 >> 8) & 0xff)
			}

			var receiver *Object
			if kind != 0x71 && cnt > 0 {
				if !isRange {
					receiver = regs[argRegs[0]].Ref
				} else {
					receiver = regs[argW].Ref
				}
			}

			target, initExc := v.resolveInvokeTarget(m, mid, rm, kind, receiver)
			if initExc != nil {
				if handleExc(curPC, initExc) {
					continue
				}
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return NullVal(), initExc
			}

			if target == nil {
				v.logMissing(mid.Class, mid.Name, mid.Descriptor)
				var sc *ClassScope
				if m != nil && m.Class != nil {
					sc = m.Class.Scope
				}
				lastRes = v.defaultMissingRetVal(sc, mid.Class, mid.Descriptor)
				pc += 3
				continue
			}

			if target.Native == nil && target.Code != nil &&
				(target.AccessFlags&(dex.AccSynchronized|0x20000)) == 0 &&
				!hasTracing && (target.Dex == nil || len(target.Dex.LiveBacking) == 0) {
				tCode := target.Code
				tRegs := int(tCode.RegistersSize)
				argBase := tRegs - int(tCode.InsSize)
				if argBase < 0 {
					argBase = 0
				}
				calleeRegs, savedTop, onHeap := fa.pushRegs(tRegs, argBase)
				copyCnt := cnt
				if argBase+copyCnt > tRegs {
					copyCnt = tRegs - argBase
				}
				if !isRange {
					for i := 0; i < copyCnt; i++ {
						calleeRegs[argBase+i] = regs[argRegs[i]]
					}
				} else {
					first := int(argW)
					copy(calleeRegs[argBase:argBase+copyCnt], regs[first:first+copyCnt])
				}
				if argBase+copyCnt < tRegs {
					clear(calleeRegs[argBase+copyCnt:])
				}
				res, exc := v.execDexFrame(target, calleeRegs, nil, fa)
				fa.popRegs(calleeRegs, savedTop, onHeap)
				if exc != nil {
					if handleExc(curPC, exc) {
						continue
					}
					if len(enteredMonitors) > 0 {
						v.exitMonitors(enteredMonitors)
					}
					return NullVal(), exc
				}
				lastRes = res
				pc += 3
				continue
			}

			nParams := len(target.Params)
			callArgs, savedArgsTop, argsOnHeap := fa.pushRegs(nParams, 0)
			baseWord := 0
			if kind != 0x71 {
				baseWord = 1
			}
			offs := target.ParamWordOffsets
			if !isRange {
				for i := 0; i < nParams; i++ {
					wIdx := baseWord + int(offs[i])
					if wIdx < cnt {
						callArgs[i] = regs[argRegs[wIdx]]
					} else {
						callArgs[i] = NullVal()
					}
				}
			} else {
				first := int(argW)
				for i := 0; i < nParams; i++ {
					wIdx := baseWord + int(offs[i])
					if wIdx < cnt {
						callArgs[i] = regs[first+wIdx]
					} else {
						callArgs[i] = NullVal()
					}
				}
			}

			var res Val
			var exc *Object
			if target.threadTrace {
				res = v.threadStack(target, nil, nil, fa.methods)
			} else if target.callerForName {
				res, exc = v.callWithCaller(target, m, receiver, callArgs)
			} else if target.Native != nil && (target.AccessFlags&(dex.AccSynchronized|0x20000)) == 0 && !v.TraceMethods {
				res, exc = target.Native(v, receiver, callArgs)
			} else {
				res, exc = v.execMethodArena(target, receiver, callArgs, fa)
			}
			fa.popRegs(callArgs, savedArgsTop, argsOnHeap)

			if exc != nil {
				if handleExc(curPC, exc) {
					continue
				}
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return NullVal(), exc
			}
			lastRes = res
			pc += 3

		// --- unary ops (12x) ---
		case 0x7b, 0x7c, 0x7d, 0x7e, 0x7f, 0x80,
			0x81, 0x82, 0x83, 0x84, 0x85, 0x86,
			0x87, 0x88, 0x89, 0x8a, 0x8b, 0x8c,
			0x8d, 0x8e, 0x8f:
			dst := (w0 >> 8) & 0xf
			src := (w0 >> 12) & 0xf
			regs[dst] = execUnaryOp(op, regs[src])
			pc++

		// --- binary ops 3-reg (23x) ---
		case 0x90, 0x91, 0x92, 0x93, 0x94, 0x95, 0x96, 0x97, 0x98, 0x99, 0x9a,
			0x9b, 0x9c, 0x9d, 0x9e, 0x9f, 0xa0, 0xa1, 0xa2, 0xa3, 0xa4, 0xa5,
			0xa6, 0xa7, 0xa8, 0xa9, 0xaa,
			0xab, 0xac, 0xad, 0xae, 0xaf:
			dst := (w0 >> 8) & 0xff
			a := regs[insns[pc+1]&0xff]
			b := regs[insns[pc+1]>>8]
			res, exc := execBinOp(v, op-0x90, a, b)
			if exc != nil {
				if handleExc(curPC, exc) {
					continue
				}
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return NullVal(), exc
			}
			regs[dst] = res
			pc += 2

		// --- binary ops 2addr (12x) ---
		case 0xb0, 0xb1, 0xb2, 0xb3, 0xb4, 0xb5, 0xb6, 0xb7, 0xb8, 0xb9, 0xba,
			0xbb, 0xbc, 0xbd, 0xbe, 0xbf, 0xc0, 0xc1, 0xc2, 0xc3, 0xc4, 0xc5,
			0xc6, 0xc7, 0xc8, 0xc9, 0xca,
			0xcb, 0xcc, 0xcd, 0xce, 0xcf:
			dst := (w0 >> 8) & 0xf
			src := (w0 >> 12) & 0xf
			res, exc := execBinOp(v, op-0xb0, regs[dst], regs[src])
			if exc != nil {
				if handleExc(curPC, exc) {
					continue
				}
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return NullVal(), exc
			}
			regs[dst] = res
			pc++

		// --- binary ops lit16 (22s) ---
		case 0xd0, 0xd1, 0xd2, 0xd3, 0xd4, 0xd5, 0xd6, 0xd7:
			dst := (w0 >> 8) & 0xf
			src := regs[(w0>>12)&0xf].Int()
			lit := int32(int16(insns[pc+1]))
			res, exc := execIntLitOp(v, op-0xd0, src, lit)
			if exc != nil {
				if handleExc(curPC, exc) {
					continue
				}
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return NullVal(), exc
			}
			regs[dst] = IntVal(res)
			pc += 2

		// --- binary ops lit8 (22b) ---
		case 0xd8, 0xd9, 0xda, 0xdb, 0xdc, 0xdd, 0xde, 0xdf, 0xe0, 0xe1, 0xe2:
			dst := (w0 >> 8) & 0xff
			src := regs[insns[pc+1]&0xff].Int()
			lit := int32(int8(insns[pc+1] >> 8))
			res, exc := execIntLitOp(v, op-0xd8, src, lit)
			if exc != nil {
				if handleExc(curPC, exc) {
					continue
				}
				if len(enteredMonitors) > 0 {
					v.exitMonitors(enteredMonitors)
				}
				return NullVal(), exc
			}
			regs[dst] = IntVal(res)
			pc += 2

		default:
			exc := v.NewThrowable("Ljava/lang/UnsupportedOperationException;",
				fmt.Sprintf("unhandled dalvik opcode 0x%02x in %s.%s pc=%d", op, m.Class.Descriptor, m.Name, curPC))
			if handleExc(curPC, exc) {
				continue
			}
			if len(enteredMonitors) > 0 {
				v.exitMonitors(enteredMonitors)
			}
			return NullVal(), exc
		}
	}
	if len(enteredMonitors) > 0 {
		v.exitMonitors(enteredMonitors)
	}
	return NullVal(), nil
}

func (v *VM) resolveInvokeTarget(caller *Method, mid *dex.MethodID, rm *resolvedMethod, kind byte, receiver *Object) (*Method, *Object) {
	var scope *ClassScope
	var dc *dexCache
	if caller != nil {
		if caller.Class != nil {
			scope = caller.Class.Scope
		}
		dc = caller.fastDexCache(v)
	}
	switch kind {
	case 0x71: // static
		gen := atomic.LoadUint32(&v.overrideGen)
		target := rm.directTarget
		if rm.overrideGen != gen || target == nil {
			target = v.LookupDirectOrStaticInScope(scope, mid.Class, mid.Name, mid.Descriptor)
			rm.directTarget = target
			rm.overrideGen = gen
		}
		if target != nil {
			if atomic.LoadInt32(&target.Class.InitState) != classInitialized {
				if exc := v.EnsureInit(target.Class); exc != nil {
					return nil, exc
				}
			}
			return target, nil
		}
		if rm.declClass == nil {
			rm.declClass = v.ResolveClassInScope(scope, mid.Class)
		}
		return nil, v.EnsureInit(rm.declClass)

	case 0x70: // direct
		if receiver == nil {
			return nil, v.NewThrowable("Ljava/lang/NullPointerException;", "invoke-direct "+mid.Name+" on null")
		}
		gen := atomic.LoadUint32(&v.overrideGen)
		if rm.overrideGen == gen && rm.directTarget != nil {
			return rm.directTarget, nil
		}
		target := v.LookupDirectOrStaticInScope(scope, mid.Class, mid.Name, mid.Descriptor)
		rm.directTarget = target
		rm.overrideGen = gen
		return target, nil

	case 0x6f: // super
		if receiver == nil {
			return nil, v.NewThrowable("Ljava/lang/NullPointerException;", "invoke-super "+mid.Name+" on null")
		}
		// The method ID is shared by the entire DEX, but super lookup
		// starts at the caller's superclass. LookupVirtual already caches
		// by that class, so leave the method ID's direct cache untouched.
		if rm.declClass == nil {
			rm.declClass = v.ResolveClassInScope(scope, mid.Class)
		}
		var target *Method
		midCls := rm.declClass
		if midCls != nil && (midCls.AccessFlags&0x0200) != 0 {
			target = v.LookupVirtual(midCls, mid.Name, mid.Descriptor)
		}
		if target == nil {
			superCls := caller.Class.Super
			if superCls == nil {
				superCls = midCls
			}
			target = v.LookupVirtual(superCls, mid.Name, mid.Descriptor)
		}
		if target == nil && midCls != nil {
			target = v.LookupVirtual(midCls, mid.Name, mid.Descriptor)
		}
		return target, nil

	default: // 0x6e virtual, 0x72 interface
		if receiver == nil {
			return nil, v.NewThrowable("Ljava/lang/NullPointerException;", "invoke "+mid.Class+"."+mid.Name+" on null")
		}
		return v.lookupVirtualCached(dc, receiver.Class, mid, rm, kind == 0x72), nil
	}
}

func fillArrayPayload(arr *Object, insns []uint16, tabPC uint32) {
	elemWidth := int(insns[tabPC+1])
	elemCount := int(uint32(insns[tabPC+2]) | (uint32(insns[tabPC+3]) << 16))
	dataStart := tabPC + 4
	raw := make([]byte, elemWidth*elemCount)
	for bi := 0; bi < len(raw); bi++ {
		w := insns[dataStart+uint32(bi/2)]
		if bi%2 == 0 {
			raw[bi] = byte(w & 0xff)
		} else {
			raw[bi] = byte(w >> 8)
		}
	}
	n := elemCount
	if n > arr.Len() {
		n = arr.Len()
	}
	switch elemWidth {
	case 1:
		if bs := arr.Bytes(); bs != nil {
			copy(bs[:n], raw[:n])
		} else if is := arr.Ints(); is != nil {
			for i := 0; i < n; i++ {
				is[i] = int64(int8(raw[i]))
			}
		}
	case 2:
		if is := arr.Ints(); is != nil {
			isChar := arr.Class != nil && arr.Class.ElemType == "C"
			for i := 0; i < n; i++ {
				u := uint16(raw[i*2]) | (uint16(raw[i*2+1]) << 8)
				if isChar {
					is[i] = int64(u)
				} else {
					is[i] = int64(int16(u))
				}
			}
		}
	case 4:
		if is := arr.Ints(); is != nil {
			for i := 0; i < n; i++ {
				u := uint32(raw[i*4]) | (uint32(raw[i*4+1]) << 8) | (uint32(raw[i*4+2]) << 16) | (uint32(raw[i*4+3]) << 24)
				is[i] = int64(int32(u))
			}
		}
	case 8:
		if is := arr.Ints(); is != nil {
			for i := 0; i < n; i++ {
				var u uint64
				for j := 0; j < 8; j++ {
					u |= uint64(raw[i*8+j]) << (j * 8)
				}
				is[i] = int64(u)
			}
		}
	}
}

func arrayGetElem(arr *Object, op byte, idx int) Val {
	switch op {
	case 0x46:
		if rs := arr.Refs(); idx < len(rs) {
			return RefVal(rs[idx])
		}
		return NullVal()
	case 0x48:
		if bs := arr.Bytes(); idx < len(bs) {
			return IntVal(int32(int8(bs[idx])))
		} else if is := arr.Ints(); idx < len(is) {
			return IntVal(int32(int8(is[idx])))
		}
		return IntVal(0)
	case 0x47:
		if bs := arr.Bytes(); idx < len(bs) {
			return BoolVal(bs[idx] != 0)
		} else if is := arr.Ints(); idx < len(is) {
			return BoolVal(is[idx] != 0)
		}
		return BoolVal(false)
	case 0x49:
		if is := arr.Ints(); idx < len(is) {
			return IntVal(int32(uint16(is[idx])))
		}
		return IntVal(0)
	case 0x4a:
		if is := arr.Ints(); idx < len(is) {
			return IntVal(int32(int16(is[idx])))
		}
		return IntVal(0)
	case 0x45:
		if is := arr.Ints(); idx < len(is) {
			return LongVal(is[idx])
		}
		return LongVal(0)
	default:
		if is := arr.Ints(); idx < len(is) {
			return IntVal(int32(is[idx]))
		}
		return IntVal(0)
	}
}

func arrayPutElem(arr *Object, op byte, idx, alen int, val Val) {
	switch op {
	case 0x4d:
		rs := arr.Refs()
		if len(rs) < alen {
			rs = make([]*Object, alen)
			arr.Data = rs
		}
		rs[idx] = val.Ref
	case 0x4f:
		if bs := arr.Bytes(); bs != nil {
			bs[idx] = byte(val.I)
		} else if is := arr.Ints(); idx < len(is) {
			is[idx] = int64(int8(val.I))
		}
	case 0x4e:
		b := byte(0)
		if val.Bool() {
			b = 1
		}
		if bs := arr.Bytes(); bs != nil {
			bs[idx] = b
		} else if is := arr.Ints(); idx < len(is) {
			is[idx] = int64(b)
		}
	case 0x50:
		if is := arr.Ints(); idx < len(is) {
			is[idx] = int64(uint16(val.I))
		}
	case 0x51:
		if is := arr.Ints(); idx < len(is) {
			is[idx] = int64(int16(val.I))
		}
	case 0x4c:
		if is := arr.Ints(); idx < len(is) {
			is[idx] = val.Long()
		}
	default:
		if is := arr.Ints(); idx < len(is) {
			is[idx] = int64(val.Int())
		}
	}
}

func execUnaryOp(op byte, sv Val) Val {
	switch op {
	case 0x7b:
		return IntVal(-sv.Int())
	case 0x7c:
		return IntVal(^sv.Int())
	case 0x7d:
		return LongVal(-sv.Long())
	case 0x7e:
		return LongVal(^sv.Long())
	case 0x7f:
		return FloatVal(-sv.Float())
	case 0x80:
		return DoubleVal(-sv.Double())
	case 0x81:
		return LongVal(int64(sv.Int()))
	case 0x82:
		return FloatVal(float32(sv.Int()))
	case 0x83:
		return DoubleVal(float64(sv.Int()))
	case 0x84:
		return IntVal(int32(sv.Long()))
	case 0x85:
		return FloatVal(float32(sv.Long()))
	case 0x86:
		return DoubleVal(float64(sv.Long()))
	case 0x87:
		return IntVal(floatToInt32(float64(sv.Float())))
	case 0x88:
		return LongVal(floatToInt64(float64(sv.Float())))
	case 0x89:
		return DoubleVal(float64(sv.Float()))
	case 0x8a:
		return IntVal(floatToInt32(sv.Double()))
	case 0x8b:
		return LongVal(floatToInt64(sv.Double()))
	case 0x8c:
		return FloatVal(float32(sv.Double()))
	case 0x8d:
		return IntVal(int32(int8(sv.Int())))
	case 0x8e:
		return IntVal(int32(uint16(sv.Int())))
	case 0x8f:
		return IntVal(int32(int16(sv.Int())))
	}
	return NullVal()
}

func floatToInt32(f float64) int32 {
	if math.IsNaN(f) {
		return 0
	}
	if f >= math.MaxInt32 {
		return math.MaxInt32
	}
	if f <= math.MinInt32 {
		return math.MinInt32
	}
	return int32(f)
}

func floatToInt64(f float64) int64 {
	if math.IsNaN(f) {
		return 0
	}
	if f >= math.MaxInt64 {
		return math.MaxInt64
	}
	if f <= math.MinInt64 {
		return math.MinInt64
	}
	return int64(f)
}

func execBinOp(v *VM, sub byte, a, b Val) (Val, *Object) {
	switch sub {
	case 0:
		return IntVal(a.Int() + b.Int()), nil
	case 1:
		return IntVal(a.Int() - b.Int()), nil
	case 2:
		return IntVal(a.Int() * b.Int()), nil
	case 3:
		bv := b.Int()
		if bv == 0 {
			return NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "/ by zero")
		}
		if a.Int() == math.MinInt32 && bv == -1 {
			return IntVal(math.MinInt32), nil
		}
		return IntVal(a.Int() / bv), nil
	case 4:
		bv := b.Int()
		if bv == 0 {
			return NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "% by zero")
		}
		if a.Int() == math.MinInt32 && bv == -1 {
			return IntVal(0), nil
		}
		return IntVal(a.Int() % bv), nil
	case 5:
		return IntVal(a.Int() & b.Int()), nil
	case 6:
		return IntVal(a.Int() | b.Int()), nil
	case 7:
		return IntVal(a.Int() ^ b.Int()), nil
	case 8:
		return IntVal(a.Int() << (uint32(b.Int()) & 0x1f)), nil
	case 9:
		return IntVal(a.Int() >> (uint32(b.Int()) & 0x1f)), nil
	case 10:
		return IntVal(int32(uint32(a.Int()) >> (uint32(b.Int()) & 0x1f))), nil

	case 11:
		return LongVal(a.Long() + b.Long()), nil
	case 12:
		return LongVal(a.Long() - b.Long()), nil
	case 13:
		return LongVal(a.Long() * b.Long()), nil
	case 14:
		bv := b.Long()
		if bv == 0 {
			return NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "/ by zero")
		}
		if a.Long() == math.MinInt64 && bv == -1 {
			return LongVal(math.MinInt64), nil
		}
		return LongVal(a.Long() / bv), nil
	case 15:
		bv := b.Long()
		if bv == 0 {
			return NullVal(), v.NewThrowable("Ljava/lang/ArithmeticException;", "% by zero")
		}
		if a.Long() == math.MinInt64 && bv == -1 {
			return LongVal(0), nil
		}
		return LongVal(a.Long() % bv), nil
	case 16:
		return LongVal(a.Long() & b.Long()), nil
	case 17:
		return LongVal(a.Long() | b.Long()), nil
	case 18:
		return LongVal(a.Long() ^ b.Long()), nil
	case 19:
		return LongVal(a.Long() << (uint64(b.Int()) & 0x3f)), nil
	case 20:
		return LongVal(a.Long() >> (uint64(b.Int()) & 0x3f)), nil
	case 21:
		return LongVal(int64(uint64(a.Long()) >> (uint64(b.Int()) & 0x3f))), nil

	case 22:
		return FloatVal(a.Float() + b.Float()), nil
	case 23:
		return FloatVal(a.Float() - b.Float()), nil
	case 24:
		return FloatVal(a.Float() * b.Float()), nil
	case 25:
		return FloatVal(a.Float() / b.Float()), nil
	case 26:
		return FloatVal(float32(math.Mod(float64(a.Float()), float64(b.Float())))), nil

	case 27:
		return DoubleVal(a.Double() + b.Double()), nil
	case 28:
		return DoubleVal(a.Double() - b.Double()), nil
	case 29:
		return DoubleVal(a.Double() * b.Double()), nil
	case 30:
		return DoubleVal(a.Double() / b.Double()), nil
	case 31:
		return DoubleVal(math.Mod(a.Double(), b.Double())), nil
	}
	return NullVal(), nil
}

func execIntLitOp(v *VM, sub byte, src, lit int32) (int32, *Object) {
	switch sub {
	case 0:
		return src + lit, nil
	case 1:
		return lit - src, nil
	case 2:
		return src * lit, nil
	case 3:
		if lit == 0 {
			return 0, v.NewThrowable("Ljava/lang/ArithmeticException;", "/ by zero")
		}
		if src == math.MinInt32 && lit == -1 {
			return math.MinInt32, nil
		}
		return src / lit, nil
	case 4:
		if lit == 0 {
			return 0, v.NewThrowable("Ljava/lang/ArithmeticException;", "% by zero")
		}
		if src == math.MinInt32 && lit == -1 {
			return 0, nil
		}
		return src % lit, nil
	case 5:
		return src & lit, nil
	case 6:
		return src | lit, nil
	case 7:
		return src ^ lit, nil
	case 8:
		return src << (uint32(lit) & 0x1f), nil
	case 9:
		return src >> (uint32(lit) & 0x1f), nil
	case 10:
		return int32(uint32(src) >> (uint32(lit) & 0x1f)), nil
	}
	return 0, nil
}
