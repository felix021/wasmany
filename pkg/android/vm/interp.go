package vm

import (
	"fmt"
	"math"
	"runtime"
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
		return defaultRetVal(m.Descriptor), nil
	}
	if m.Dex != nil && len(m.Dex.LiveBacking) > 0 {
		m.Dex.RefreshCodeItem(code)
	}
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
		if v.TraceFilter != "" && len(args) > 0 {
			var sa []string
			for _, a := range args {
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

	regs := make([]Val, code.RegistersSize)
	// Place incoming arguments at top of register frame: regs[RegistersSize - InsSize ..]
	argReg := int(code.RegistersSize) - int(code.InsSize)
	if !m.IsStatic() {
		if argReg >= 0 && argReg < len(regs) {
			regs[argReg] = RefVal(self)
		}
		argReg++
	}
	for i, p := range m.Params {
		var av Val
		if i < len(args) {
			av = args[i]
		}
		if argReg >= 0 && argReg < len(regs) {
			regs[argReg] = av
		}
		if isWideType(p) {
			argReg += 2
		} else {
			argReg++
		}
	}

	insns := code.Insns
	dFile := m.Dex
	pc := uint32(0)
	var lastRes Val
	var lastExc *Object
	var enteredMonitors []*Object
	defer func() {
		for i := len(enteredMonitors) - 1; i >= 0; i-- {
			v.MonitorExit(enteredMonitors[i])
		}
	}()

	handleExc := func(throwPC uint32, exc *Object) bool {
		if exc == nil {
			return false
		}
		if !exc.GetField("_vmFatal").Bool() {
			for _, ti := range code.Tries {
				if throwPC >= ti.StartAddr && throwPC < ti.StartAddr+uint32(ti.InsnCount) {
					for _, h := range ti.Handlers {
						catchCls := v.ResolveClass(h.Type)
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

	for int(pc) < len(insns) {
		if !v.DisableCpp && !v.dalvikCtxBusy && dalvikcpp.Available() && shouldEnterDalvikCpp(insns, pc, len(regs), v.ForceCpp) {
			nextPC, retVal, returned, hitBudget := v.runDalvikCpp(m, insns, regs, pc)
			pc = nextPC
			if returned {
				return retVal, nil
			}
			if hitBudget {
				if atomic.LoadInt32(&v.gilWaiters) > 0 {
					v.YieldGIL(func() { runtime.Gosched() })
				}
				if v.MaxSteps > 0 && v.Steps > v.MaxSteps {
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
		if (v.Steps&0x3fff) == 0 && atomic.LoadInt32(&v.gilWaiters) > 0 {
			v.YieldGIL(func() { runtime.Gosched() })
		}
		if v.MaxSteps > 0 && v.Steps > v.MaxSteps {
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
		case 0x01, 0x04, 0x07: // move, move-wide, move-object (12x)
			dst := (w0 >> 8) & 0xf
			src := (w0 >> 12) & 0xf
			regs[dst] = regs[src]
			pc++
		case 0x02, 0x05, 0x08: // move/from16, move-wide/from16, move-object/from16 (22x)
			dst := (w0 >> 8) & 0xff
			src := insns[pc+1]
			regs[dst] = regs[src]
			pc += 2
		case 0x03, 0x06, 0x09: // move/16, move-wide/16, move-object/16 (32x)
			dst := insns[pc+1]
			src := insns[pc+2]
			regs[dst] = regs[src]
			pc += 3

		case 0x0a, 0x0b, 0x0c: // move-result, move-result-wide, move-result-object (11x)
			dst := (w0 >> 8) & 0xff
			regs[dst] = lastRes
			pc++
		case 0x0d: // move-exception (11x)
			dst := (w0 >> 8) & 0xff
			regs[dst] = RefVal(lastExc)
			lastExc = nil
			pc++

		// --- return ---
		case 0x0e: // return-void
			return NullVal(), nil
		case 0x0f, 0x10, 0x11: // return, return-wide, return-object
			src := (w0 >> 8) & 0xff
			return regs[src], nil

		// --- const ---
		case 0x12: // const/4 vA, #+B (11n)
			dst := (w0 >> 8) & 0xf
			lit := int32(int16(w0) >> 12) // sign-extend 4-bit
			regs[dst] = IntVal(lit)
			pc++
		case 0x13: // const/16 vAA, #+BBBB (21s)
			dst := (w0 >> 8) & 0xff
			lit := int32(int16(insns[pc+1]))
			regs[dst] = IntVal(lit)
			pc += 2
		case 0x14: // const vAA, #+BBBBBBBB (31i)
			dst := (w0 >> 8) & 0xff
			lit := int32(uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16))
			regs[dst] = IntVal(lit)
			pc += 3
		case 0x15: // const/high16 vAA, #+BBBB0000 (21h)
			dst := (w0 >> 8) & 0xff
			lit := int32(uint32(insns[pc+1]) << 16)
			regs[dst] = IntVal(lit)
			pc += 2
		case 0x16: // const-wide/16 vAA, #+BBBB (21s)
			dst := (w0 >> 8) & 0xff
			lit := int64(int16(insns[pc+1]))
			regs[dst] = LongVal(lit)
			pc += 2
		case 0x17: // const-wide/32 vAA, #+BBBBBBBB (31i)
			dst := (w0 >> 8) & 0xff
			lit := int64(int32(uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16)))
			regs[dst] = LongVal(lit)
			pc += 3
		case 0x18: // const-wide vAA, #+BBBBBBBBBBBBBBBB (51l)
			dst := (w0 >> 8) & 0xff
			lo := uint64(insns[pc+1]) | (uint64(insns[pc+2]) << 16)
			hi := uint64(insns[pc+3]) | (uint64(insns[pc+4]) << 16)
			regs[dst] = LongVal(int64(lo | (hi << 32)))
			pc += 5
		case 0x19: // const-wide/high16 vAA, #+BBBB000000000000 (21h)
			dst := (w0 >> 8) & 0xff
			lit := int64(uint64(insns[pc+1]) << 48)
			regs[dst] = LongVal(lit)
			pc += 2
		case 0x1a: // const-string vAA, string@BBBB (21c)
			dst := (w0 >> 8) & 0xff
			idx := uint32(insns[pc+1])
			so := v.NewString(dFile.Strings[idx])
			if dFile.StringsUTF16 != nil {
				if u16, ok := dFile.StringsUTF16[idx]; ok {
					so.UTF16 = u16
				}
			}
			regs[dst] = RefVal(so)
			pc += 2
		case 0x1b: // const-string/jumbo vAA, string@BBBBBBBB (31c)
			dst := (w0 >> 8) & 0xff
			idx := uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16)
			so := v.NewString(dFile.Strings[idx])
			if dFile.StringsUTF16 != nil {
				if u16, ok := dFile.StringsUTF16[idx]; ok {
					so.UTF16 = u16
				}
			}
			regs[dst] = RefVal(so)
			pc += 3
		case 0x1c: // const-class vAA, type@BBBB (21c)
			dst := (w0 >> 8) & 0xff
			tDesc := dFile.Types[insns[pc+1]]
			regs[dst] = RefVal(v.ClassObject(v.ResolveClass(tDesc)))
			pc += 2

		// --- monitors ---
		case 0x1d: // monitor-enter (11x)
			reg := (w0 >> 8) & 0xff
			if obj := regs[reg].Ref; obj != nil {
				v.MonitorEnter(obj)
				enteredMonitors = append(enteredMonitors, obj)
			}
			pc++
		case 0x1e: // monitor-exit (11x)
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
		case 0x1f: // check-cast vAA, type@BBBB (21c)
			reg := (w0 >> 8) & 0xff
			tDesc := dFile.Types[insns[pc+1]]
			obj := regs[reg].Ref
			if obj != nil {
				target := v.ResolveClass(tDesc)
				if !v.IsAssignableFrom(obj.Class, target) {
					exc := v.NewThrowable("Ljava/lang/ClassCastException;",
						fmt.Sprintf("%s cannot be cast to %s", obj.Class.Descriptor, tDesc))
					if handleExc(curPC, exc) {
						continue
					}
					return NullVal(), exc
				}
			}
			pc += 2
		case 0x20: // instance-of vA, vB, type@CCCC (22c)
			dst := (w0 >> 8) & 0xf
			src := (w0 >> 12) & 0xf
			tDesc := dFile.Types[insns[pc+1]]
			obj := regs[src].Ref
			ok := obj != nil && v.IsAssignableFrom(obj.Class, v.ResolveClass(tDesc))
			regs[dst] = BoolVal(ok)
			pc += 2
		case 0x21: // array-length vA, vB (12x)
			dst := (w0 >> 8) & 0xf
			src := (w0 >> 12) & 0xf
			arr := regs[src].Ref
			if arr == nil {
				exc := v.NewThrowable("Ljava/lang/NullPointerException;", "array-length on null")
				if handleExc(curPC, exc) {
					continue
				}
				return NullVal(), exc
			}
			regs[dst] = IntVal(int32(arr.ArrLen))
			pc++
		case 0x22: // new-instance vAA, type@BBBB (21c)
			dst := (w0 >> 8) & 0xff
			tDesc := dFile.Types[insns[pc+1]]
			cls := v.ResolveClass(tDesc)
			if exc := v.EnsureInit(cls); exc != nil {
				if handleExc(curPC, exc) {
					continue
				}
				return NullVal(), exc
			}
			regs[dst] = RefVal(&Object{ID: v.NextID(), Class: cls, Fields: make(map[string]Val)})
			pc += 2
		case 0x23: // new-array vA, vB, type@CCCC (22c)
			dst := (w0 >> 8) & 0xf
			sizeReg := (w0 >> 12) & 0xf
			tDesc := dFile.Types[insns[pc+1]]
			length := int(regs[sizeReg].Int())
			if length < 0 {
				exc := v.NewThrowable("Ljava/lang/NegativeArraySizeException;", fmt.Sprintf("%d", length))
				if handleExc(curPC, exc) {
					continue
				}
				return NullVal(), exc
			}
			regs[dst] = RefVal(v.NewArray(tDesc, length))
			pc += 2
		case 0x24: // filled-new-array {vC..vG}, type@BBBB (35c)
			cnt := int((w0 >> 12) & 0xf)
			tDesc := dFile.Types[insns[pc+1]]
			argW := insns[pc+2]
			var argRegs [5]uint16
			argRegs[0] = argW & 0xf
			argRegs[1] = (argW >> 4) & 0xf
			argRegs[2] = (argW >> 8) & 0xf
			argRegs[3] = (argW >> 12) & 0xf
			argRegs[4] = (w0 >> 8) & 0xf
			arr := v.NewArray(tDesc, cnt)
			for i := 0; i < cnt; i++ {
				val := regs[argRegs[i]]
				switch arr.Class.ElemType {
				case "B":
					arr.ArrByte[i] = byte(val.I)
				case "Z", "S", "C", "I", "J", "F", "D":
					arr.ArrInt[i] = val.I
				default:
					arr.ArrRef[i] = val.Ref
				}
			}
			lastRes = RefVal(arr)
			pc += 3
		case 0x25: // filled-new-array/range {vCCCC..vNNNN}, type@BBBB (3rc)
			cnt := int((w0 >> 8) & 0xff)
			tDesc := dFile.Types[insns[pc+1]]
			first := insns[pc+2]
			arr := v.NewArray(tDesc, cnt)
			for i := 0; i < cnt; i++ {
				val := regs[int(first)+i]
				switch arr.Class.ElemType {
				case "B":
					arr.ArrByte[i] = byte(val.I)
				case "Z", "S", "C", "I", "J", "F", "D":
					arr.ArrInt[i] = val.I
				default:
					arr.ArrRef[i] = val.Ref
				}
			}
			lastRes = RefVal(arr)
			pc += 3
		case 0x26: // fill-array-data vAA, +BBBBBBBB (31t)
			reg := (w0 >> 8) & 0xff
			rel := int32(uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16))
			arr := regs[reg].Ref
			if arr == nil {
				exc := v.NewThrowable("Ljava/lang/NullPointerException;", "fill-array-data on null")
				if handleExc(curPC, exc) {
					continue
				}
				return NullVal(), exc
			}
			tabPC := uint32(int64(curPC) + int64(rel))
			// ident = insns[tabPC] (0x0300)
			elemWidth := int(insns[tabPC+1])
			elemCount := int(uint32(insns[tabPC+2]) | (uint32(insns[tabPC+3]) << 16))
			dataStart := tabPC + 4
			// Read raw bytes from insns[dataStart..]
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
			if n > arr.ArrLen {
				n = arr.ArrLen
			}
			switch elemWidth {
			case 1:
				if arr.ArrByte != nil {
					copy(arr.ArrByte[:n], raw[:n])
				} else {
					for i := 0; i < n; i++ {
						arr.ArrInt[i] = int64(int8(raw[i]))
					}
				}
			case 2:
				for i := 0; i < n; i++ {
					u := uint16(raw[i*2]) | (uint16(raw[i*2+1]) << 8)
					if arr.Class.ElemType == "C" {
						arr.ArrInt[i] = int64(u)
					} else {
						arr.ArrInt[i] = int64(int16(u))
					}
				}
			case 4:
				for i := 0; i < n; i++ {
					u := uint32(raw[i*4]) | (uint32(raw[i*4+1]) << 8) | (uint32(raw[i*4+2]) << 16) | (uint32(raw[i*4+3]) << 24)
					arr.ArrInt[i] = int64(int32(u))
				}
			case 8:
				for i := 0; i < n; i++ {
					var u uint64
					for j := 0; j < 8; j++ {
						u |= uint64(raw[i*8+j]) << (j * 8)
					}
					arr.ArrInt[i] = int64(u)
				}
			}
			pc += 3

		case 0x27: // throw vAA (11x)
			reg := (w0 >> 8) & 0xff
			exc := regs[reg].Ref
			if exc == nil {
				exc = v.NewThrowable("Ljava/lang/NullPointerException;", "throw null")
			}
			if handleExc(curPC, exc) {
				continue
			}
			return NullVal(), exc

		// --- branches & switches ---
		case 0x28: // goto +AA (10t)
			off := int32(int8(w0 >> 8))
			pc = uint32(int64(curPC) + int64(off))
		case 0x29: // goto/16 +AAAA (20t)
			off := int32(int16(insns[pc+1]))
			pc = uint32(int64(curPC) + int64(off))
		case 0x2a: // goto/32 +AAAAAAAA (30t)
			off := int32(uint32(insns[pc+1]) | (uint32(insns[pc+2]) << 16))
			pc = uint32(int64(curPC) + int64(off))
		case 0x2b: // packed-switch vAA, +BBBBBBBB (31t)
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
		case 0x2c: // sparse-switch vAA, +BBBBBBBB (31t)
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
		case 0x2d, 0x2e: // cmpl-float, cmpg-float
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
		case 0x2f, 0x30: // cmpl-double, cmpg-double
			dst := (w0 >> 8) & 0xff
			b := insns[pc+1] & 0xff
			c := insns[pc+1] >> 8
			db, dc := regs[b].Double(), regs[c].Double()
			if math.IsNaN(db) || math.IsNaN(dc) {
				if op == 0x2f {
					regs[dst] = IntVal(-1)
				} else {
					regs[dst] = IntVal(1)
				}
			} else if db < dc {
				regs[dst] = IntVal(-1)
			} else if db > dc {
				regs[dst] = IntVal(1)
			} else {
				regs[dst] = IntVal(0)
			}
			pc += 2
		case 0x31: // cmp-long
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
				return NullVal(), exc
			}
			if idx < 0 || idx >= arr.ArrLen {
				exc := v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", fmt.Sprintf("idx=%d len=%d", idx, arr.ArrLen))
				if handleExc(curPC, exc) {
					continue
				}
				return NullVal(), exc
			}
			switch op {
			case 0x46: // aget-object
				if idx < len(arr.ArrRef) {
					regs[dst] = RefVal(arr.ArrRef[idx])
				} else {
					regs[dst] = NullVal()
				}
			case 0x48: // aget-byte
				if idx < len(arr.ArrByte) {
					regs[dst] = IntVal(int32(int8(arr.ArrByte[idx])))
				} else if idx < len(arr.ArrInt) {
					regs[dst] = IntVal(int32(int8(arr.ArrInt[idx])))
				} else {
					regs[dst] = IntVal(0)
				}
			case 0x47: // aget-boolean
				if idx < len(arr.ArrByte) {
					regs[dst] = BoolVal(arr.ArrByte[idx] != 0)
				} else if idx < len(arr.ArrInt) {
					regs[dst] = BoolVal(arr.ArrInt[idx] != 0)
				} else {
					regs[dst] = BoolVal(false)
				}
			case 0x49: // aget-char
				if idx < len(arr.ArrInt) {
					regs[dst] = IntVal(int32(uint16(arr.ArrInt[idx])))
				} else {
					regs[dst] = IntVal(0)
				}
			case 0x4a: // aget-short
				if idx < len(arr.ArrInt) {
					regs[dst] = IntVal(int32(int16(arr.ArrInt[idx])))
				} else {
					regs[dst] = IntVal(0)
				}
			case 0x45: // aget-wide
				if idx < len(arr.ArrInt) {
					regs[dst] = LongVal(arr.ArrInt[idx])
				} else {
					regs[dst] = LongVal(0)
				}
			default: // 0x44 aget
				if idx < len(arr.ArrInt) {
					regs[dst] = IntVal(int32(arr.ArrInt[idx]))
				} else {
					regs[dst] = IntVal(0)
				}
			}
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
				return NullVal(), exc
			}
			if idx < 0 || idx >= arr.ArrLen {
				exc := v.NewThrowable("Ljava/lang/ArrayIndexOutOfBoundsException;", fmt.Sprintf("idx=%d len=%d", idx, arr.ArrLen))
				if handleExc(curPC, exc) {
					continue
				}
				return NullVal(), exc
			}
			val := regs[src]
			switch op {
			case 0x4d: // aput-object
				if len(arr.ArrRef) < arr.ArrLen {
					arr.ArrRef = make([]*Object, arr.ArrLen)
				}
				arr.ArrRef[idx] = val.Ref
			case 0x4f: // aput-byte
				if arr.ArrByte != nil {
					arr.ArrByte[idx] = byte(val.I)
				} else if idx < len(arr.ArrInt) {
					arr.ArrInt[idx] = int64(int8(val.I))
				}
			case 0x4e: // aput-boolean
				b := byte(0)
				if val.Bool() {
					b = 1
				}
				if arr.ArrByte != nil {
					arr.ArrByte[idx] = b
				} else if idx < len(arr.ArrInt) {
					arr.ArrInt[idx] = int64(b)
				}
			case 0x50: // aput-char
				if idx < len(arr.ArrInt) {
					arr.ArrInt[idx] = int64(uint16(val.I))
				}
			case 0x51: // aput-short
				if idx < len(arr.ArrInt) {
					arr.ArrInt[idx] = int64(int16(val.I))
				}
			case 0x4c: // aput-wide
				if idx < len(arr.ArrInt) {
					arr.ArrInt[idx] = val.Long()
				}
			default: // 0x4b aput
				if idx < len(arr.ArrInt) {
					arr.ArrInt[idx] = int64(val.Int())
				}
			}
			pc += 2

		// --- instance field get/put (22c) ---
		case 0x52, 0x53, 0x54, 0x55, 0x56, 0x57, 0x58: // iget*
			dst := (w0 >> 8) & 0xf
			obj := regs[(w0>>12)&0xf].Ref
			fid := &dFile.Fields[insns[pc+1]]
			if obj == nil {
				exc := v.NewThrowable("Ljava/lang/NullPointerException;", "iget "+fid.Name+" on null")
				if handleExc(curPC, exc) {
					continue
				}
				return NullVal(), exc
			}
			key := fid.ResolvedKey
			if key == "" {
				key = v.ResolveInstanceFieldKey(fid.Class, fid.Name)
				fid.ResolvedKey = key
			}
			regs[dst] = obj.GetField(key)
			pc += 2
		case 0x59, 0x5a, 0x5b, 0x5c, 0x5d, 0x5e, 0x5f: // iput*
			src := (w0 >> 8) & 0xf
			obj := regs[(w0>>12)&0xf].Ref
			fid := &dFile.Fields[insns[pc+1]]
			if obj == nil {
				exc := v.NewThrowable("Ljava/lang/NullPointerException;", "iput "+fid.Name+" on null")
				if handleExc(curPC, exc) {
					continue
				}
				return NullVal(), exc
			}
			key := fid.ResolvedKey
			if key == "" {
				key = v.ResolveInstanceFieldKey(fid.Class, fid.Name)
				fid.ResolvedKey = key
			}
			obj.SetField(key, regs[src])
			pc += 2

		// --- static field get/put (21c) ---
		case 0x60, 0x61, 0x62, 0x63, 0x64, 0x65, 0x66: // sget*
			dst := (w0 >> 8) & 0xff
			fid := dFile.Fields[insns[pc+1]]
			regs[dst] = v.GetStaticField(fid.Class, fid.Name)
			pc += 2
		case 0x67, 0x68, 0x69, 0x6a, 0x6b, 0x6c, 0x6d: // sput*
			src := (w0 >> 8) & 0xff
			fid := dFile.Fields[insns[pc+1]]
			v.SetStaticField(fid.Class, fid.Name, regs[src])
			pc += 2

		// --- invoke-* (35c and 3rc) ---
		case 0x6e, 0x6f, 0x70, 0x71, 0x72, 0x74, 0x75, 0x76, 0x77, 0x78:
			isRange := op >= 0x74
			mid := dFile.Methods[insns[pc+1]]
			var rawSlots []Val
			if !isRange {
				cnt := int((w0 >> 12) & 0xf)
				argW := insns[pc+2]
				var argRegs [5]uint16
				argRegs[0] = argW & 0xf
				argRegs[1] = (argW >> 4) & 0xf
				argRegs[2] = (argW >> 8) & 0xf
				argRegs[3] = (argW >> 12) & 0xf
				argRegs[4] = (w0 >> 8) & 0xf
				rawSlots = make([]Val, cnt)
				for i := 0; i < cnt; i++ {
					rawSlots[i] = regs[argRegs[i]]
				}
			} else {
				cnt := int((w0 >> 8) & 0xff)
				first := int(insns[pc+2])
				rawSlots = make([]Val, cnt)
				for i := 0; i < cnt; i++ {
					rawSlots[i] = regs[first+i]
				}
			}

			kind := op
			if isRange {
				kind -= 6
			}
			// kind: 0x6e=virtual, 0x6f=super, 0x70=direct, 0x71=static, 0x72=interface
			var receiver *Object
			slotIdx := 0
			if kind != 0x71 { // non-static has `this`
				if len(rawSlots) > 0 {
					receiver = rawSlots[0].Ref
				}
				slotIdx = 1
			}
			callArgs := make([]Val, len(mid.Proto.Params))
			for i, pt := range mid.Proto.Params {
				if slotIdx < len(rawSlots) {
					callArgs[i] = rawSlots[slotIdx]
				}
				if isWideType(pt) {
					slotIdx += 2
				} else {
					slotIdx++
				}
			}

			var target *Method
			switch kind {
			case 0x71: // static
				cls := v.ResolveClass(mid.Class)
				if exc := v.EnsureInit(cls); exc != nil {
					if handleExc(curPC, exc) {
						continue
					}
					return NullVal(), exc
				}
				target = v.LookupDirectOrStatic(mid.Class, mid.Name, mid.Descriptor)
			case 0x70: // direct
				if receiver == nil {
					exc := v.NewThrowable("Ljava/lang/NullPointerException;", "invoke-direct "+mid.Name+" on null")
					if handleExc(curPC, exc) {
						continue
					}
					return NullVal(), exc
				}
				target = v.LookupDirectOrStatic(mid.Class, mid.Name, mid.Descriptor)
			case 0x6f: // super (supports both superclass & Java 8/Kotlin interface default methods)
				if receiver == nil {
					exc := v.NewThrowable("Ljava/lang/NullPointerException;", "invoke-super "+mid.Name+" on null")
					if handleExc(curPC, exc) {
						continue
					}
					return NullVal(), exc
				}
				midCls := v.ResolveClass(mid.Class)
				if midCls != nil && (midCls.AccessFlags&0x0200) != 0 {
					target = v.LookupVirtual(midCls, mid.Name, mid.Descriptor)
				}
				if target == nil {
					superCls := m.Class.Super
					if superCls == nil {
						superCls = midCls
					}
					target = v.LookupVirtual(superCls, mid.Name, mid.Descriptor)
				}
				if target == nil && midCls != nil {
					target = v.LookupVirtual(midCls, mid.Name, mid.Descriptor)
				}
			default: // 0x6e virtual, 0x72 interface
				if receiver == nil {
					exc := v.NewThrowable("Ljava/lang/NullPointerException;", "invoke "+mid.Class+"."+mid.Name+" on null")
					if handleExc(curPC, exc) {
						continue
					}
					return NullVal(), exc
				}
				target = v.LookupVirtual(receiver.Class, mid.Name, mid.Descriptor)
				if target == nil && kind == 0x72 {
					if midCls := v.ResolveClass(mid.Class); midCls != nil {
						target = v.LookupVirtual(midCls, mid.Name, mid.Descriptor)
					}
				}
			}

			if target == nil {
				v.logMissing(mid.Class, mid.Name, mid.Descriptor)
				lastRes = defaultRetVal(mid.Descriptor)
				pc += 3
				continue
			}

			res, exc := v.ExecMethod(target, receiver, callArgs)
			if exc != nil {
				if handleExc(curPC, exc) {
					continue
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
			sv := regs[src]
			switch op {
			case 0x7b:
				regs[dst] = IntVal(-sv.Int())
			case 0x7c:
				regs[dst] = IntVal(^sv.Int())
			case 0x7d:
				regs[dst] = LongVal(-sv.Long())
			case 0x7e:
				regs[dst] = LongVal(^sv.Long())
			case 0x7f:
				regs[dst] = FloatVal(-sv.Float())
			case 0x80:
				regs[dst] = DoubleVal(-sv.Double())
			case 0x81:
				regs[dst] = LongVal(int64(sv.Int()))
			case 0x82:
				regs[dst] = FloatVal(float32(sv.Int()))
			case 0x83:
				regs[dst] = DoubleVal(float64(sv.Int()))
			case 0x84:
				regs[dst] = IntVal(int32(sv.Long()))
			case 0x85:
				regs[dst] = FloatVal(float32(sv.Long()))
			case 0x86:
				regs[dst] = DoubleVal(float64(sv.Long()))
			case 0x87: // float-to-int
				regs[dst] = IntVal(floatToInt32(float64(sv.Float())))
			case 0x88: // float-to-long
				regs[dst] = LongVal(floatToInt64(float64(sv.Float())))
			case 0x89:
				regs[dst] = DoubleVal(float64(sv.Float()))
			case 0x8a: // double-to-int
				regs[dst] = IntVal(floatToInt32(sv.Double()))
			case 0x8b: // double-to-long
				regs[dst] = LongVal(floatToInt64(sv.Double()))
			case 0x8c:
				regs[dst] = FloatVal(float32(sv.Double()))
			case 0x8d:
				regs[dst] = IntVal(int32(int8(sv.Int())))
			case 0x8e:
				regs[dst] = IntVal(int32(uint16(sv.Int())))
			case 0x8f:
				regs[dst] = IntVal(int32(int16(sv.Int())))
			}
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
			return NullVal(), exc
		}
	}
	return NullVal(), nil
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
	// int (0..10)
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

	// long (11..21)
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

	// float (22..26)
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

	// double (27..31)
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
	case 0: // add
		return src + lit, nil
	case 1: // rsub (lit - src)
		return lit - src, nil
	case 2: // mul
		return src * lit, nil
	case 3: // div
		if lit == 0 {
			return 0, v.NewThrowable("Ljava/lang/ArithmeticException;", "/ by zero")
		}
		if src == math.MinInt32 && lit == -1 {
			return math.MinInt32, nil
		}
		return src / lit, nil
	case 4: // rem
		if lit == 0 {
			return 0, v.NewThrowable("Ljava/lang/ArithmeticException;", "% by zero")
		}
		if src == math.MinInt32 && lit == -1 {
			return 0, nil
		}
		return src % lit, nil
	case 5: // and
		return src & lit, nil
	case 6: // or
		return src | lit, nil
	case 7: // xor
		return src ^ lit, nil
	case 8: // shl
		return src << (uint32(lit) & 0x1f), nil
	case 9: // shr
		return src >> (uint32(lit) & 0x1f), nil
	case 10: // ushr
		return int32(uint32(src) >> (uint32(lit) & 0x1f)), nil
	}
	return 0, nil
}
